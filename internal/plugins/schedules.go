package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/bits"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The schedules of the plugins (see plugin.Schedule): the editorial server keeps their times, and when one comes, puts
// the event of it (plugin.EventSchedule) into the queue of the plugin, which hands it on as it does the others, again
// until the plugin takes it. So a plugin needs no timer of its own, and hears of a time once, however many servers run
// it. What it heard of last lies beside its events (/<plugin>/schedules.json): a time that passed while the server was
// down comes once it is up again, the last of them alone, with how many it missed. A schedule that is new, or whose
// time changed, begins with its next time.

// schedulesFile keeps the last time of each schedule of a plugin that came.
const schedulesFile = "/schedules.json"

// scheduleState is what is kept of a schedule: when it is (its cron and its zone), and the last time of it that came.
type scheduleState struct {
	When string    `json:"when"`
	Last time.Time `json:"last"`
}

// schedulePattern is the name of a schedule.
var schedulePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// checkSchedules checks the schedules of a manifest: a name each, a cron Camus reads, a zone it knows, and a time that
// ever comes.
func checkSchedules(schedules []plugin.Schedule) error {
	seen := map[string]bool{}
	for _, schedule := range schedules {
		if !schedulePattern.MatchString(schedule.Name) || seen[schedule.Name] {
			return fmt.Errorf("the schedule %q: no name of small letters, digits, _ and -, or one of another "+
				"schedule", schedule.Name)
		}
		seen[schedule.Name] = true
		spec, loc, err := timesOf(schedule)
		if err != nil {
			return fmt.Errorf("the schedule %q: %w", schedule.Name, err)
		}
		if spec.next(time.Now(), loc).IsZero() {
			return fmt.Errorf("the schedule %q: %q never comes", schedule.Name, schedule.Cron)
		}
	}
	return nil
}

// timesOf reads the cron and the zone of a schedule.
func timesOf(schedule plugin.Schedule) (*cronSpec, *time.Location, error) {
	spec, err := parseCron(schedule.Cron)
	if err != nil {
		return nil, nil, err
	}
	loc := time.UTC
	if schedule.TimeZone != "" {
		if loc, err = time.LoadLocation(schedule.TimeZone); err != nil {
			return nil, nil, fmt.Errorf("the time zone %q is none the server knows", schedule.TimeZone)
		}
	}
	return spec, loc, nil
}

// scheduleName is the name of the schedule an event of a schedule is for.
func scheduleName(event plugin.Event) string {
	var data plugin.ScheduleEvent
	_ = json.Unmarshal(event.Data, &data)
	return data.Schedule
}

// Schedules puts the events of the times of the schedules of the plugins that came since it looked into their queues
// (see plugin.EventSchedule), with the sites of the release that is live that use each plugin, and returns the next
// time of one of them (zero: none).
func (f *Follower) Schedules(ctx context.Context, now time.Time) time.Time {
	var next time.Time
	var sites *site.Registry
	sitesRead := false
	for _, plug := range f.Host.Plugins() {
		manifest, ok := plug.Manifest()
		if !ok || len(manifest.Schedules) == 0 {
			continue
		}
		states, err := plug.queue.schedules(ctx)
		if err != nil {
			f.Log.ErrorContext(ctx, "plugins: read the times of the schedules", "plugin", plug.Name, "err", err)
			continue
		}
		kept := map[string]scheduleState{}
		for _, schedule := range manifest.Schedules {
			spec, loc, err := timesOf(schedule)
			if err != nil {
				continue // checkManifest let none such pass
			}
			when := schedule.Cron + " " + loc.String()
			state, known := states[schedule.Name]
			if !known || state.When != when || state.Last.After(now) {
				state = scheduleState{When: when, Last: now.UTC()}
			}
			due, missed := lastDue(spec, loc, state.Last, now)
			if !due.IsZero() {
				if !sitesRead {
					sites, sitesRead = f.liveSites(ctx), true
				}
				event, err := f.scheduleEvent(plug.Name, plugin.ScheduleEvent{
					Schedule: schedule.Name, At: due.UTC(), Missed: missed, Sites: usingSites(sites, plug.Name),
				})
				if err != nil {
					f.Log.ErrorContext(ctx, "plugins: the event of a schedule", "plugin", plug.Name, "err", err)
					continue
				}
				plug.Add(ctx, event, now)
				f.Log.InfoContext(ctx, "an event for a plugin", "plugin", plug.Name, "type", event.Type,
					"schedule", schedule.Name, "at", due, "missed", missed)
				state.Last = due
			}
			kept[schedule.Name] = state
			next = earliest(next, spec.next(state.Last, loc))
		}
		same := func(a, b scheduleState) bool { return a.When == b.When && a.Last.Equal(b.Last) }
		if !maps.EqualFunc(states, kept, same) {
			if err := plug.queue.setSchedules(ctx, kept); err != nil {
				f.Log.ErrorContext(ctx, "plugins: keep the times of the schedules", "plugin", plug.Name, "err", err)
			}
		}
	}
	return next
}

// maxMissed is how many times of a schedule that passed are counted at most (plugin.ScheduleEvent.Missed).
const maxMissed = 10000

// lastDue is the last time of the schedule after last and not after now (zero: none came), and how many came before
// it since last.
func lastDue(spec *cronSpec, loc *time.Location, last, now time.Time) (due time.Time, missed int) {
	for at := spec.next(last, loc); !at.IsZero() && !at.After(now); at = spec.next(at, loc) {
		if !due.IsZero() {
			missed++
		}
		due = at
		if missed >= maxMissed {
			// so many came that counting on would take long: the last of them is the one before now
			for later := spec.next(due, loc); !later.IsZero() && !later.After(now); later = spec.next(later, loc) {
				due = later
			}
			break
		}
	}
	return due, missed
}

// scheduleEvent builds the event of a time of a schedule. Its ID is the same however often it is built: a plugin that
// gets it twice (the server stopped before it noted that it put it into the queue) can tell.
func (f *Follower) scheduleEvent(name string, data plugin.ScheduleEvent) (plugin.Event, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return plugin.Event{}, err
	}
	source := f.Source
	if source == "" {
		source = "camus"
	}
	sum := sha256.Sum256([]byte(name + "\x00" + data.Schedule + "\x00" + data.At.Format(time.RFC3339)))
	return plugin.Event{
		SpecVersion: "1.0", ID: "schedule-" + hex.EncodeToString(sum[:12]), Source: source,
		Type: plugin.EventSchedule, Subject: data.Schedule, Time: data.At, DataContentType: "application/json",
		Data: raw,
	}, nil
}

// liveSites are the sites of the release that is live; nil where nothing is, or it cannot be read (logged).
func (f *Follower) liveSites(ctx context.Context) *site.Registry {
	activation, err := f.Store.Active(ctx)
	if errors.Is(err, publish.ErrNoActive) {
		return nil
	}
	if err == nil {
		var release *publish.Release
		if release, err = publish.ReleaseOf(ctx, f.Store, f.Sealer, *activation); err == nil {
			var sites *site.Registry
			driver := publish.ReleaseDriverOf(f.Store, release, nil)
			if sites, err = site.Load(ctx, driver, false); err == nil {
				return sites
			}
		}
	}
	f.Log.ErrorContext(ctx, "plugins: the sites of the release that is live, for the schedules", "err", err)
	return nil
}

// usingSites are the sites that use the plugin name, with their settings for it.
func usingSites(sites *site.Registry, name string) []plugin.Site {
	out := []plugin.Site{}
	if sites == nil {
		return out
	}
	for _, contentSite := range sites.Sites() {
		if settings, ok := contentSite.Plugins[name]; ok {
			out = append(out, SiteOf(contentSite, settings))
		}
	}
	return out
}

// schedules are the times of the schedules of the plugin that came last, by their names.
func (q *queue) schedules(ctx context.Context) (map[string]scheduleState, error) {
	states := map[string]scheduleState{}
	if q.store == nil {
		q.mu.Lock()
		defer q.mu.Unlock()
		maps.Copy(states, q.times)
		return states, nil
	}
	got, err := q.store.Get(ctx, q.dir+schedulesFile)
	if errors.Is(err, resource.ErrNotFound) {
		return states, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(got.Data, &states); err != nil {
		return nil, fmt.Errorf("%s: %w", q.dir+schedulesFile, err)
	}
	return states, nil
}

func (q *queue) setSchedules(ctx context.Context, states map[string]scheduleState) error {
	if q.store == nil {
		q.mu.Lock()
		defer q.mu.Unlock()
		q.times = maps.Clone(states)
		return nil
	}
	if len(states) == 0 {
		err := q.store.Delete(ctx, q.dir+schedulesFile)
		if errors.Is(err, resource.ErrNotFound) {
			return nil
		}
		return err
	}
	data, err := json.Marshal(states)
	if err != nil {
		return err
	}
	return q.store.Put(ctx, q.dir+schedulesFile, data)
}

// cronSpec is a cron read: the minutes, hours, days of the month, months and days of the week it comes at, each a set
// of bits; anyDay and anyWeekday say that the day of the month or of the week was "*", for the rule of the two days.
type cronSpec struct {
	minutes, hours, days, months, weekdays uint64
	anyDay, anyWeekday                     bool
}

// cronMacros are the names cron has for the usual times.
var cronMacros = map[string]string{
	"@yearly": "0 0 1 1 *", "@annually": "0 0 1 1 *", "@monthly": "0 0 1 * *", "@weekly": "0 0 * * 0",
	"@daily": "0 0 * * *", "@midnight": "0 0 * * *", "@hourly": "0 * * * *",
}

var (
	monthNames   = []string{"JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}
	weekdayNames = []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}
)

// parseCron reads a cron of five fields (the minute, the hour, the day of the month, the month, the day of the week),
// each "*", a number, a range ("1-5") or a list of them ("1,15"), with a step ("*/15", "8-18/2"), the months and the
// days of the week also by their names (JAN, MON); or one of cronMacros.
func parseCron(cron string) (*cronSpec, error) {
	text := strings.TrimSpace(cron)
	if macro, ok := cronMacros[strings.ToLower(text)]; ok {
		text = macro
	}
	fields := strings.Fields(text)
	if len(fields) != 5 {
		return nil, fmt.Errorf("the cron %q has not five fields (minute, hour, day, month, day of the week)", cron)
	}
	spec := &cronSpec{anyDay: fields[2] == "*", anyWeekday: fields[4] == "*"}
	var err error
	parts := []struct {
		into     *uint64
		min, max int
		names    []string
		first    int // the number of the first name
	}{
		{&spec.minutes, 0, 59, nil, 0},
		{&spec.hours, 0, 23, nil, 0},
		{&spec.days, 1, 31, nil, 0},
		{&spec.months, 1, 12, monthNames, 1},
		{&spec.weekdays, 0, 7, weekdayNames, 0},
	}
	for i, part := range parts {
		if *part.into, err = cronField(fields[i], part.min, part.max, part.names, part.first); err != nil {
			return nil, fmt.Errorf("the cron %q: %w", cron, err)
		}
	}
	if spec.weekdays&(1<<7) != 0 { // 7 is Sunday as well as 0
		spec.weekdays |= 1
	}
	return spec, nil
}

// cronField reads a field of a cron into the set of its values between low and high.
func cronField(field string, low, high int, names []string, first int) (uint64, error) {
	number := func(text string) (int, error) {
		if i := slices.Index(names, strings.ToUpper(text)); i >= 0 {
			return i + first, nil
		}
		n, err := strconv.Atoi(text)
		if err != nil || n < low || n > high {
			return 0, fmt.Errorf("%q is no value from %d to %d", text, low, high)
		}
		return n, nil
	}
	var set uint64
	for item := range strings.SplitSeq(field, ",") {
		span, stepText, stepped := strings.Cut(item, "/")
		step := 1
		if stepped {
			var err error
			if step, err = strconv.Atoi(stepText); err != nil || step < 1 || step > high {
				return 0, fmt.Errorf("%q is no step", stepText)
			}
		}
		from, to := low, high
		switch {
		case span == "*":
		case strings.Contains(span, "-"):
			a, b, _ := strings.Cut(span, "-")
			var err error
			if from, err = number(a); err != nil {
				return 0, err
			}
			if to, err = number(b); err != nil {
				return 0, err
			}
			if from > to {
				return 0, fmt.Errorf("the range %q goes backwards", span)
			}
		default:
			single, err := number(span)
			if err != nil {
				return 0, err
			}
			from = single
			if !stepped {
				to = single
			}
		}
		for n := from; n <= to; n += step {
			set |= 1 << n
		}
	}
	return set, nil
}

// matchesDay says whether the day of t is one of the cron: of the days of the month and of the week, both where
// neither is "*", either one.
func (c *cronSpec) matchesDay(t time.Time) bool {
	day := c.days&(1<<t.Day()) != 0
	weekday := c.weekdays&(1<<int(t.Weekday())) != 0
	switch {
	case c.anyDay && c.anyWeekday:
		return true
	case c.anyDay:
		return weekday
	case c.anyWeekday:
		return day
	}
	return day || weekday
}

// cronHorizon is how far ahead next looks: a cron that does not come within it never comes (the 30th of February).
const cronHorizon = 5 * 366 * 24 * time.Hour

// next is the first time of the cron after the moment, in the zone loc; zero where none comes within cronHorizon.
func (c *cronSpec) next(after time.Time, loc *time.Location) time.Time {
	moment := after.In(loc).Truncate(time.Minute).Add(time.Minute)
	end := after.Add(cronHorizon)
	for moment.Before(end) {
		var later time.Time
		switch {
		case c.months&(1<<int(moment.Month())) == 0:
			later = time.Date(moment.Year(), moment.Month()+1, 1, 0, 0, 0, 0, loc)
		case !c.matchesDay(moment):
			later = time.Date(moment.Year(), moment.Month(), moment.Day()+1, 0, 0, 0, 0, loc)
		case c.hours&(1<<moment.Hour()) == 0:
			later = time.Date(moment.Year(), moment.Month(), moment.Day(), moment.Hour()+1, 0, 0, 0, loc)
		case c.minutes&(1<<moment.Minute()) == 0:
			// straight to the next minute of the cron in this hour, or the next hour
			rest := c.minutes >> (moment.Minute() + 1) << (moment.Minute() + 1)
			if rest == 0 {
				later = time.Date(moment.Year(), moment.Month(), moment.Day(), moment.Hour()+1, 0, 0, 0, loc)
			} else {
				later = moment.Add(time.Duration(bits.TrailingZeros64(rest)-moment.Minute()) * time.Minute)
			}
		default:
			return moment
		}
		if !later.After(moment) { // a change of the clock gave the same time back
			later = moment.Add(time.Minute)
		}
		moment = later
	}
	return time.Time{}
}
