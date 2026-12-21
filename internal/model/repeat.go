package model

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// RepeatField is the field of an event that holds the rule by which it recurs (see Repeat).
const RepeatField = "repeat"

// Repeat is the rule by which an event recurs, as its field "repeat" holds it:
//
//	repeat:
//	  every: week           # day | week | month | year
//	  interval: 2           # every second week (default 1)
//	  days: [tu, th]        # week: the weekdays (mo … su); the weekday of the start is always one of them
//	  monthly: weekday      # month: date (the day of the month of the start, the default), weekday (the same weekday
//	                        # in the same week of the month: the second Tuesday) or last (the last such weekday)
//	  until: 2027-06-30     # the last day it may take place on
//	  count: 10             # or how often it takes place, the first time included
//	  except: [2026-12-29]  # days it does not take place on (they still count for count)
//	  changes:              # single dates that are cancelled, or take place at another time (see RepeatChange)
//	    - {date: 2026-12-05, cancelled: true}
//	    - {date: 2027-03-06, to: 2027-03-13}         # another day, at the time of day of the series
//	    - {date: 2027-05-01, to: 2027-05-01T15:00}   # another time
//
// The start of the event is its first date; every other one is at the same time of day on the clock of the site, so an
// event at 19:00 stays at 19:00 when the clocks change. The rule is the one of iCalendar (RFC 5545): FREQ, INTERVAL,
// BYDAY, BYMONTHDAY, UNTIL, COUNT and EXDATE, and a date that does not exist in a month (the 31st, the fifth Tuesday,
// the 29th of February) is skipped, not moved. A change is an instance of its own there (RECURRENCE-ID).
type Repeat struct {
	Every    string         // day | week | month | year
	Interval int            // at least 1
	Days     []time.Weekday // week: the weekdays chosen, Sunday first; empty: the weekday of the start
	Monthly  string         // month: date | weekday | last
	Until    time.Time      // the last day (a date at midnight UTC); zero: no last day
	Count    int            // how many dates; 0: no number
	Except   []time.Time    // the days left out (dates at midnight UTC), in order
	Changes  []RepeatChange // the single dates changed, in the order of their dates
}

// RepeatChange changes one date of a series, which still counts for count: it is cancelled, so that the lists and the
// page of the event show it as cancelled while calendars leave it out, or it takes place at another time (To), as long
// as the others, and the lists show where it was. A change names a date the rule gives the series (see Repeat.Check);
// one of any other day changes nothing.
type RepeatChange struct {
	Date      time.Time // the date of the series it changes (midnight UTC)
	Cancelled bool
	// To is the start it takes place at instead, as a field of a model holds a time (see ParseTime): a date, at the
	// time of day of the series, or a date and a time; nil where it is cancelled.
	To any
}

// The bounds of a rule: a series that runs further than this is a mistake, not a plan.
const (
	MaxRepeatInterval = 99
	MaxRepeatCount    = 1000
	MaxRepeatExcept   = 500
	MaxRepeatChanges  = 500
)

// The kinds of rule (Repeat.Every) and of monthly rule (Repeat.Monthly).
var (
	RepeatEvery   = []string{"day", "week", "month", "year"}
	RepeatMonthly = []string{"date", "weekday", "last"}
)

// weekdayCodes are the weekdays as a rule writes them, Sunday first (as time.Weekday counts), as iCalendar does in
// lower case.
var weekdayCodes = []string{"su", "mo", "tu", "we", "th", "fr", "sa"}

// WeekdayCode is how a rule writes a weekday: "mo" for Monday.
func WeekdayCode(day time.Weekday) string { return weekdayCodes[day] }

// ParseRepeat reads the field "repeat" of an event: nil (and no error) where it has none, or an empty one.
func ParseRepeat(value any) (*Repeat, error) {
	if value == nil || value == "" {
		return nil, nil // no rule is no mistake
	}
	fields, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("must be a rule with every: day, week, month or year")
	}
	if len(fields) == 0 {
		return nil, nil // an empty rule is none
	}
	rule := &Repeat{Interval: 1}
	for key, raw := range fields {
		if err := rule.set(key, raw); err != nil {
			return nil, err
		}
	}
	switch {
	case !slices.Contains(RepeatEvery, rule.Every):
		return nil, errors.New("every must be day, week, month or year")
	case len(rule.Days) > 0 && rule.Every != "week":
		return nil, errors.New("days are only for a rule every week")
	case rule.Monthly != "" && rule.Every != "month":
		return nil, errors.New("monthly is only for a rule every month")
	case !rule.Until.IsZero() && rule.Count > 0:
		return nil, errors.New("a rule has until or count, not both")
	}
	if rule.Monthly == "" && rule.Every == "month" {
		rule.Monthly = "date"
	}
	return rule, nil
}

// set reads one key of a rule.
func (r *Repeat) set(key string, raw any) error {
	var err error
	switch key {
	case "every":
		r.Every, _ = raw.(string)
		r.Every = strings.ToLower(strings.TrimSpace(r.Every))
	case "interval":
		r.Interval, err = boundedInt(raw, 1, MaxRepeatInterval, "interval")
	case "count":
		r.Count, err = boundedInt(raw, 1, MaxRepeatCount, "count")
	case "days":
		r.Days, err = parseWeekdays(raw)
	case "monthly":
		r.Monthly, _ = raw.(string)
		if r.Monthly = strings.ToLower(strings.TrimSpace(r.Monthly)); !slices.Contains(RepeatMonthly, r.Monthly) {
			return errors.New("monthly must be date, weekday or last")
		}
	case "until":
		var ok bool
		if r.Until, ok = parseDay(raw); !ok {
			return errors.New("until must be a date like 2027-06-30")
		}
	case "except":
		r.Except, err = parseDays(raw)
	case "changes":
		r.Changes, err = parseChanges(raw)
	default:
		return fmt.Errorf("a rule has no %q (every, interval, days, monthly, until, count, except, changes)", key)
	}
	return err
}

func boundedInt(raw any, lo, hi int, name string) (int, error) {
	var number float64
	switch x := raw.(type) {
	case int:
		number = float64(x)
	case int64:
		number = float64(x)
	case uint64:
		number = float64(min(x, math.MaxInt32))
	case float64:
		number = x
	default:
		return 0, fmt.Errorf("%s must be a whole number", name)
	}
	if number != math.Trunc(number) || number < float64(lo) || number > float64(hi) {
		return 0, fmt.Errorf("%s must be a whole number from %d to %d", name, lo, hi)
	}
	return int(number), nil
}

func parseWeekdays(raw any) ([]time.Weekday, error) {
	list, ok := raw.([]any)
	if !ok {
		return nil, errors.New("days must be a list of weekdays like [mo, we]")
	}
	var days []time.Weekday
	for _, item := range list {
		code, _ := item.(string)
		index := slices.Index(weekdayCodes, strings.ToLower(strings.TrimSpace(code)))
		if index < 0 {
			return nil, fmt.Errorf("%v is no weekday: mo, tu, we, th, fr, sa or su", item)
		}
		if !slices.Contains(days, time.Weekday(index)) {
			days = append(days, time.Weekday(index))
		}
	}
	slices.Sort(days)
	return days, nil
}

func parseDays(raw any) ([]time.Time, error) {
	list, ok := raw.([]any)
	if !ok {
		return nil, errors.New("except must be a list of dates like [2026-12-29]")
	}
	if len(list) > MaxRepeatExcept {
		return nil, fmt.Errorf("except may have at most %d dates", MaxRepeatExcept)
	}
	var days []time.Time
	for _, item := range list {
		day, ok := parseDay(item)
		if !ok {
			return nil, fmt.Errorf("%v is no date like 2026-12-29", item)
		}
		if !slices.ContainsFunc(days, day.Equal) {
			days = append(days, day)
		}
	}
	slices.SortFunc(days, time.Time.Compare)
	return days, nil
}

func parseChanges(raw any) ([]RepeatChange, error) {
	list, ok := raw.([]any)
	if !ok {
		return nil, errors.New("changes must be a list like [{date: 2026-12-05, cancelled: true}]")
	}
	if len(list) > MaxRepeatChanges {
		return nil, fmt.Errorf("changes may have at most %d dates", MaxRepeatChanges)
	}
	changes := make([]RepeatChange, 0, len(list))
	for _, item := range list {
		change, err := parseChange(item)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(changes, func(other RepeatChange) bool { return other.Date.Equal(change.Date) }) {
			return nil, fmt.Errorf("the date %s is changed twice", change.Date.Format(time.DateOnly))
		}
		changes = append(changes, change)
	}
	slices.SortFunc(changes, func(a, b RepeatChange) int { return a.Date.Compare(b.Date) })
	return changes, nil
}

func parseChange(item any) (RepeatChange, error) {
	fields, ok := item.(map[string]any)
	if !ok {
		return RepeatChange{}, errors.New("a change must be like {date: 2026-12-05, cancelled: true} or " +
			"{date: 2026-12-05, to: 2026-12-12}")
	}
	var change RepeatChange
	for key, value := range fields {
		switch key {
		case "date":
			if change.Date, ok = parseDay(value); !ok {
				return RepeatChange{}, fmt.Errorf("%v is no date like 2026-12-05", value)
			}
		case "cancelled":
			if change.Cancelled, ok = value.(bool); !ok {
				return RepeatChange{}, errors.New("cancelled must be true or false")
			}
		case "to":
			if _, _, ok := ParseTime(value, time.UTC); !ok {
				return RepeatChange{}, fmt.Errorf("to must be a date like 2026-12-12, or a date and a time like "+
					"2026-12-12T14:00, not %v", value)
			}
			change.To = value
		default:
			return RepeatChange{}, fmt.Errorf("a change has no %q (date, cancelled, to)", key)
		}
	}
	switch {
	case change.Date.IsZero():
		return RepeatChange{}, errors.New("a change needs the date of the series it changes")
	case change.Cancelled == (change.To != nil):
		return RepeatChange{}, fmt.Errorf("the change of %s is either cancelled: true or to: another time",
			change.Date.Format(time.DateOnly))
	}
	return change, nil
}

// parseDay reads a date alone ("2027-06-30", or the time value YAML may make of it) as midnight UTC.
func parseDay(raw any) (time.Time, bool) {
	switch x := raw.(type) {
	case time.Time:
		return civil(x), true
	case string:
		day, err := time.Parse("2006-01-02", strings.TrimSpace(x))
		return day, err == nil
	}
	return time.Time{}, false
}

// civil is the day of a moment, in its own time zone, as midnight UTC: what days are compared and counted as.
func civil(t time.Time) time.Time {
	year, month, day := t.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// Check says what is wrong with a rule for an event whose first date is first (nil: nothing): the last day may not be
// before the start, the last weekday of a month must be one, and a change must name a date the rule gives the series.
// loc is the time zone of the site.
func (r *Repeat) Check(first Span, loc *time.Location) error {
	if loc == nil {
		loc = time.UTC
	}
	start := first.Start.In(loc)
	if !r.Until.IsZero() && r.Until.Before(civil(start)) {
		return errors.New("until must not be before the start")
	}
	if r.Every == "month" && r.Monthly == "last" && start.Day()+7 <= daysIn(start.Year(), start.Month()) {
		return fmt.Errorf("the start is not the last %s of its month", start.Weekday())
	}
	days := make([]time.Time, len(r.Changes))
	for i, change := range r.Changes {
		days[i] = change.Date
	}
	if day, ok := r.NoDate(first, loc, days); ok {
		return fmt.Errorf("changes: %s is no date of the series", day.Format(time.DateOnly))
	}
	return nil
}

// NoDate is the first of days (midnight UTC) on which the rule gives no date to a series whose first date is first;
// false where it gives one on each of them. loc is the time zone of the site.
func (r *Repeat) NoDate(first Span, loc *time.Location, days []time.Time) (time.Time, bool) {
	if loc == nil {
		loc = time.UTC
	}
	dates := r.ruleDays(first, loc, days)
	for _, day := range days {
		if !dates[civil(day)] {
			return civil(day), true
		}
	}
	return time.Time{}, false
}

// On is the date of a series on a day the rule gives it one (midnight UTC), as a change makes it: cancelled, or at
// its new time; false where the rule gives the series no date on that day.
func (r *Repeat) On(first Span, loc *time.Location, day time.Time) (Span, bool) {
	if loc == nil {
		loc = time.UTC
	}
	first.Start, first.End = first.Start.In(loc), first.End.In(loc)
	day = civil(day)
	dates := r.ruleDays(first, loc, []time.Time{day})
	if !dates[day] {
		return Span{}, false
	}
	if i, found := slices.BinarySearchFunc(r.Changes, day, func(change RepeatChange, day time.Time) int {
		return change.Date.Compare(day)
	}); found {
		return r.changed(first, loc, r.Changes[i], dates)
	}
	return r.at(first, day, loc), true
}

// Weekdays are the weekdays of a rule every week: those chosen, with the weekday of the start, Sunday first.
func (r *Repeat) Weekdays(first time.Time) []time.Weekday {
	days := slices.Clone(r.Days)
	if !slices.Contains(days, first.Weekday()) {
		days = append(days, first.Weekday())
		slices.Sort(days)
	}
	return days
}

// Nth is the week of the month of a day for a rule by weekday: 1 to 5, or -1 for the last.
func (r *Repeat) Nth(first time.Time) int {
	if r.Monthly == "last" {
		return -1
	}
	return (first.Day()-1)/7 + 1
}

// Ends says whether the series has a last date.
func (r *Repeat) Ends() bool { return r.Count > 0 || !r.Until.IsZero() }

// maxSteps bounds the periods a series is walked through: a rule may find no date in most of them (the fifth Monday of
// every February), and that must not go on for ever.
const maxSteps = 100_000

// Spans returns the dates of a series whose first date is first (with its start and end, see EventSpan) that end at or
// after from and start before to, in order, at most limit of them (limit < 1: no limit). loc is the time zone of the
// site, in which the dates keep their time of day. A date a change cancelled is among them (Span.Cancelled), one it
// moved at its new time (Span.Was).
func (r *Repeat) Spans(first Span, loc *time.Location, from, to time.Time, limit int) []Span {
	if loc == nil {
		loc = time.UTC
	}
	first.Start, first.End = first.Start.In(loc), first.End.In(loc)
	out := r.walk(first, loc, from, to, limit, true)
	if len(r.Changes) == 0 {
		return out
	}
	dates := r.ruleDates(first, loc)
	for _, change := range r.Changes {
		span, ok := r.changed(first, loc, change, dates)
		if ok && (to.IsZero() || span.Start.Before(to)) && (from.IsZero() || !span.End.Before(from)) {
			out = append(out, span)
		}
	}
	slices.SortStableFunc(out, func(a, b Span) int { return a.Start.Compare(b.Start) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Changed are the dates its changes make other than the rule gives them (see RepeatChange), in the order of the dates
// they change: each one cancelled (Span.Cancelled) and each one moved (Span.Was), for a series whose first date is
// first, in the time zone loc.
func (r *Repeat) Changed(first Span, loc *time.Location) []Span {
	if len(r.Changes) == 0 {
		return nil
	}
	if loc == nil {
		loc = time.UTC
	}
	first.Start, first.End = first.Start.In(loc), first.End.In(loc)
	dates := r.ruleDates(first, loc)
	var out []Span
	for _, change := range r.Changes {
		if span, ok := r.changed(first, loc, change, dates); ok && (span.Cancelled || !span.Was.IsZero()) {
			out = append(out, span)
		}
	}
	return out
}

// walk is Spans by the rule alone, without the dates changes name where skipChanged is set (Spans adds them, as they
// may lie anywhere).
func (r *Repeat) walk(first Span, loc *time.Location, from, to time.Time, limit int, skipChanged bool) []Span {
	start := civil(first.Start)
	length := first.End.Sub(first.Start)
	step := 0
	if r.Count == 0 && !from.IsZero() {
		step = r.skip(start, civil(from.In(loc).Add(-length)).AddDate(0, 0, -2))
	}
	walk := &seriesWalk{
		rule: r, first: first, loc: loc, from: from, to: to, limit: limit,
		skipChanged: skipChanged && len(r.Changes) > 0,
	}
	for ; step < maxSteps; step++ {
		for _, day := range r.candidates(start, first.Start, step) {
			if !day.Before(start) && !walk.add(day) {
				return walk.out
			}
		}
	}
	return walk.out
}

// seriesWalk is one walk of Spans through a series.
type seriesWalk struct {
	rule           *Repeat
	first          Span
	loc            *time.Location
	from, to       time.Time
	limit, counted int
	skipChanged    bool
	out            []Span
}

// add takes the date on day (in the window, unless it is left out), false when the series or the window ends there or
// the limit is reached.
func (w *seriesWalk) add(day time.Time) bool {
	if !w.rule.Until.IsZero() && day.After(w.rule.Until) || w.rule.Count > 0 && w.counted >= w.rule.Count {
		return false
	}
	w.counted++
	if w.rule.excepted(day) || w.skipChanged && w.rule.changes(day) {
		return true
	}
	span := w.rule.at(w.first, day, w.loc)
	if !w.to.IsZero() && !span.Start.Before(w.to) {
		return false
	}
	if w.from.IsZero() || !span.End.Before(w.from) {
		w.out = append(w.out, span)
	}
	return w.limit < 1 || len(w.out) < w.limit
}

// ruleDates are the days from the first change to the last the rule gives the series a date on (midnight UTC).
func (r *Repeat) ruleDates(first Span, loc *time.Location) map[time.Time]bool {
	days := make([]time.Time, len(r.Changes))
	for i, change := range r.Changes {
		days[i] = change.Date
	}
	return r.ruleDays(first, loc, days)
}

// ruleDays are the days from the earliest of days to the latest the rule gives the series a date on (midnight UTC),
// the changes left as they are.
func (r *Repeat) ruleDays(first Span, loc *time.Location, days []time.Time) map[time.Time]bool {
	dates := map[time.Time]bool{}
	if len(days) == 0 {
		return dates
	}
	low, high := slices.MinFunc(days, time.Time.Compare), slices.MaxFunc(days, time.Time.Compare)
	from := time.Date(low.Year(), low.Month(), low.Day(), 0, 0, 0, 0, loc)
	to := time.Date(high.Year(), high.Month(), high.Day()+1, 0, 0, 0, 0, loc)
	first.Start, first.End = first.Start.In(loc), first.End.In(loc)
	for _, span := range r.walk(first, loc, from, to, 0, false) {
		dates[civil(span.Start)] = true
	}
	return dates
}

// changed is the date a change makes of a date of the series (see RepeatChange), false where the rule gives the
// series no date on its day (dates: see ruleDates).
func (r *Repeat) changed(first Span, loc *time.Location, change RepeatChange, dates map[time.Time]bool) (Span, bool) {
	if !dates[change.Date] {
		return Span{}, false
	}
	span := r.at(first, change.Date, loc)
	if change.Cancelled {
		span.Cancelled = true
		return span, true
	}
	start, dateOnly, ok := ParseTime(change.To, loc)
	if !ok {
		return Span{}, false
	}
	moved := startingAt(first, start)
	if dateOnly || first.AllDay {
		moved = r.at(first, civil(start), loc)
	}
	if !moved.Start.Equal(span.Start) {
		moved.Was = span.Start
	}
	return moved, true
}

// changes reports whether a change names the day.
func (r *Repeat) changes(day time.Time) bool {
	_, found := slices.BinarySearchFunc(r.Changes, day, func(change RepeatChange, day time.Time) int {
		return change.Date.Compare(day)
	})
	return found
}

// Last is the last date of a series that ends (false for one that does not, or one without any date).
func (r *Repeat) Last(first Span, loc *time.Location) (Span, bool) {
	if !r.Ends() {
		return Span{}, false
	}
	var spans []Span
	if r.Count == 0 { // the last period before until is enough, unless exceptions emptied it
		from := time.Date(r.Until.Year(), r.Until.Month(), r.Until.Day(), 0, 0, 0, 0, loc)
		switch r.Every {
		case "day":
			from = from.AddDate(0, 0, -r.Interval-1)
		case "week":
			from = from.AddDate(0, 0, -7*r.Interval-1)
		case "month":
			from = from.AddDate(0, -r.Interval-1, 0)
		case "year":
			from = from.AddDate(-r.Interval-1, 0, 0)
		}
		spans = r.Spans(first, loc, from, time.Time{}, 0)
	}
	if len(spans) == 0 {
		spans = r.Spans(first, loc, time.Time{}, time.Time{}, 0)
	}
	if len(spans) == 0 {
		return Span{}, false
	}
	return spans[len(spans)-1], true
}

// skip is the first period to walk through for dates that start on day or later: none before it can reach that day.
func (r *Repeat) skip(start, day time.Time) int {
	if !day.After(start) {
		return 0
	}
	var periods int
	switch r.Every {
	case "day":
		periods = int(day.Sub(start).Hours() / 24)
	case "week":
		periods = int(day.Sub(start).Hours()/24) / 7
	case "month":
		periods = (day.Year()-start.Year())*12 + int(day.Month()-start.Month())
	case "year":
		periods = day.Year() - start.Year()
	}
	return max(0, periods/r.Interval-1)
}

// candidates are the days of a period of the series (the step-th, counted in intervals from the start), in order;
// those before the start are left out by the caller.
func (r *Repeat) candidates(start, first time.Time, step int) []time.Time {
	periods := step * r.Interval
	switch r.Every {
	case "day":
		return []time.Time{start.AddDate(0, 0, periods)}
	case "week":
		monday := start.AddDate(0, 0, -((int(start.Weekday())+6)%7)+7*periods)
		var days []time.Time
		for _, weekday := range r.Weekdays(first) {
			days = append(days, monday.AddDate(0, 0, (int(weekday)+6)%7))
		}
		slices.SortFunc(days, time.Time.Compare)
		return days
	case "month":
		year, month := start.Year(), start.Month()+time.Month(periods)
		for month > 12 {
			year, month = year+1, month-12
		}
		if day, ok := r.inMonth(first, year, month); ok {
			return []time.Time{day}
		}
	case "year":
		year := start.Year() + periods
		if start.Day() <= daysIn(year, start.Month()) {
			return []time.Time{time.Date(year, start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)}
		}
	}
	return nil
}

// inMonth is the day of a month a rule every month falls on, if the month has it.
func (r *Repeat) inMonth(first time.Time, year int, month time.Month) (time.Time, bool) {
	last := daysIn(year, month)
	switch r.Monthly {
	case "weekday", "last":
		firstDay := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
		day := 1 + (int(first.Weekday())-int(firstDay.Weekday())+7)%7 // the first such weekday
		if nth := r.Nth(first); nth > 0 {
			day += 7 * (nth - 1)
		} else {
			day += 7 * ((last - day) / 7)
		}
		if day > last {
			return time.Time{}, false
		}
		return time.Date(year, month, day, 0, 0, 0, 0, time.UTC), true
	}
	if first.Day() > last {
		return time.Time{}, false
	}
	return time.Date(year, month, first.Day(), 0, 0, 0, 0, time.UTC), true
}

func daysIn(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func (r *Repeat) excepted(day time.Time) bool {
	_, found := slices.BinarySearchFunc(r.Except, day, time.Time.Compare)
	return found
}

// at is the date of a series on a day: at the time of day of the first one, as long as it, or over as many days.
func (r *Repeat) at(first Span, day time.Time, loc *time.Location) Span {
	hour, minute, second := first.Start.Clock()
	return startingAt(first, time.Date(day.Year(), day.Month(), day.Day(), hour, minute, second,
		first.Start.Nanosecond(), loc))
}

// startingAt is a date of a series that starts at start: as long as the first one, or over as many days.
func startingAt(first Span, start time.Time) Span {
	span := first
	span.Start = start
	switch {
	case !first.EndSet:
		span.End = endOfDay(span.Start)
	case first.EndDateOnly:
		days := int(civil(first.End).Sub(civil(first.Start)).Hours() / 24)
		span.End = endOfDay(span.Start.AddDate(0, 0, days))
	default:
		span.End = span.Start.Add(first.End.Sub(first.Start))
	}
	return span
}

func endOfDay(t time.Time) time.Time {
	year, month, day := t.Date()
	return time.Date(year, month, day+1, 0, 0, 0, 0, t.Location()).Add(-time.Nanosecond)
}
