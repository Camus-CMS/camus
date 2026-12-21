package render

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/site"
)

// Alt returns the address of a model in another format ("…/concert.ics", "….json"); empty if it has no
// public address. In audit mode the release stays in the address.
func (e *Env) Alt(target any, ext string) string {
	pageModel, err := e.resolve(target)
	if err != nil {
		return ""
	}
	resourcePath, ok := e.Site.PublicPath(pageModel.Path)
	if !ok || resourcePath == "/" {
		return ""
	}
	return e.href(resourcePath + ext)
}

// Abs turns a path of the site into an absolute address (BaseURL of the site, or that of the language whose hosts serve
// it, see site.Site.URL); empty if none is configured.
func (e *Env) Abs(resourcePath string) string {
	if resourcePath == "" {
		return ""
	}
	return e.Site.URL(resourcePath)
}

// ICalHandler delivers events as a calendar (RFC 5545): one event as .ics, an overview ("event-list") as a
// calendar feed of all events of its phase (without paging, at most 500). If a theme has its own
// template for the view "ics", that one takes precedence.
type ICalHandler struct{}

// Name names the handler in logs.
func (ICalHandler) Name() string { return "ical" }

// Match takes the view "ics" of events and event lists.
func (ICalHandler) Match(_ *Env, view string, pageModel *model.Model) bool {
	return view == "ics" && (pageModel.Type == "event" || pageModel.Type == "event-list")
}

const icalFeedMax = 500

// Handle writes the event, or the events of the list, as a calendar.
func (ICalHandler) Handle(env *Env, _ string, pageModel *model.Model) (*Output, error) {
	var events []*Event
	if pageModel.Type == "event" {
		event, ok := env.eventOf(pageModel, "start", "end")
		if !ok {
			return &Output{
				Status:      404,
				ContentType: "text/plain; charset=utf-8",
				Body:        []byte("this event has no valid start\n"),
			}, nil
		}
		events = []*Event{event}
	} else {
		pg, err := env.events(map[string]any{
			"source":   pageModel.Fields["source"],
			"phase":    pageModel.Fields["phase"],
			"per_page": icalFeedMax,
			"page":     1,
		}, icalFeedMax, false)
		if err != nil {
			return nil, err
		}
		events = pg.Items
	}
	pub, _ := env.Site.PublicPath(pageModel.Path)
	return &Output{
		Status:      200,
		ContentType: "text/calendar; charset=utf-8",
		Headers:     map[string]string{"Content-Disposition": `inline; filename="` + icsName(pub) + `.ics"`},
		Body:        buildICS(env, pageModel.Title, events),
	}, nil
}

func icsName(publicPath string) string {
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return -1
	}, strings.ToLower(path.Base(publicPath)))
	if name == "" {
		return "events"
	}
	return name
}

var icsEscaper = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", "")

func icsText(s string) string { return icsEscaper.Replace(s) }

// icsFold wraps a line after at most 75 octets (never in the middle of a character); continuations start with a space.
func icsFold(line string) string {
	const limit = 75
	if len(line) <= limit {
		return line
	}
	var out strings.Builder
	cur := 0
	for _, char := range line {
		size := utf8.RuneLen(char)
		if cur+size > limit {
			out.WriteString("\r\n ")
			cur = 1
		}
		out.WriteRune(char)
		cur += size
	}
	return out.String()
}

const (
	icsStamp = "20060102T150405Z"
	icsDate  = "20060102"
)

// buildICS renders events as an iCalendar document (RFC 5545). Lines end in CRLF and are folded at 75 octets. Times are
// written in UTC; all-day events are dates with an exclusive end. A recurring event is one entry with its first date
// and its rule (RRULE, and EXDATE for the days it leaves out and those cancelled), and one more for each date moved or
// with a note (RECURRENCE-ID: the start the rule gives it, see instances); one with a time of day is written in the
// time zone of the site (TZID, with a VTIMEZONE), so that its dates keep their time when the clocks change. The UID is
// the pageUID, so renaming an event's title does not create a new calendar entry, and DTSTAMP is the start, so the
// same content always produces the same bytes (which keeps ETag and cache stable).
func buildICS(env *Env, name string, events []*Event) []byte {
	var lines []string
	add := func(l string) { lines = append(lines, icsFold(l)) }
	add("BEGIN:VCALENDAR")
	add("VERSION:2.0")
	add("PRODID:-//Camus//Events//DE")
	add("CALSCALE:GREGORIAN")
	add("METHOD:PUBLISH")
	add("X-WR-CALNAME:" + icsText(name))
	loc := env.Site.Location()
	add("X-WR-TIMEZONE:" + loc.String())
	zoned := 0 // the first year of the recurring events with a time of day, which need the time zone
	for _, event := range events {
		if event.Rule != nil && !event.First.AllDay && (zoned == 0 || event.First.Start.In(loc).Year() < zoned) {
			zoned = event.First.Start.In(loc).Year()
		}
	}
	if zoned > 0 {
		for _, line := range vtimezone(loc, zoned-1) {
			add(line)
		}
	}
	for _, event := range events {
		sp := event.span()
		var changed, own []model.Span
		if event.Rule != nil {
			sp = event.First
			changed = event.Rule.Changed(sp, loc)
			own = instances(event.Rule, changed, sp, loc, event.Model.Fields)
		}
		add("BEGIN:VEVENT")
		add("UID:" + pageUID(env, event.Model))
		// The timestamp is the start: it stays the same for one content (otherwise the feed would change on every
		// request).
		add("DTSTAMP:" + sp.Start.UTC().Format(icsStamp))
		icsTimes(add, sp, loc, event.Rule != nil)
		if event.Rule != nil {
			add("RRULE:" + rrule(event.Rule, sp, loc))
			if except := exdate(event.Rule, changed, sp, loc); except != "" {
				add(except)
			}
		}
		status := model.EventStatus(event.Model.Fields)
		icsState(add, status)
		note := dateNote{state: status} // a series: its status concerns every date, its notes are per date
		if event.Rule == nil {
			note = env.noteOf(event.Model)
		}
		icsAbout(add, env, event, env.sayNote(note, false))
		add("END:VEVENT")
		for _, date := range own {
			was := date.Start
			if !date.Was.IsZero() {
				was = date.Was
			}
			add("BEGIN:VEVENT")
			add("UID:" + pageUID(env, event.Model))
			add("DTSTAMP:" + date.Start.UTC().Format(icsStamp))
			if sp.AllDay {
				add("RECURRENCE-ID;VALUE=DATE:" + was.In(loc).Format(icsDate))
			} else {
				add("RECURRENCE-ID;TZID=" + loc.String() + ":" + was.In(loc).Format(icsLocal))
			}
			icsTimes(add, date, loc, true)
			icsState(add, status) // an entry of its own says all, its state too
			icsAbout(add, env, event, env.sayNote(dateNote{
				state: status, note: noteOn(event.Model.Fields, model.SeriesDay(date, loc)),
			}, false))
			add("END:VEVENT")
		}
	}
	add("END:VCALENDAR")
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

// icsTimes writes the start and the end of an event: dates for a whole day, with an exclusive end; for a recurring
// event (zoned) on the clock of the time zone of the site, else in UTC.
func icsTimes(add func(string), sp model.Span, loc *time.Location, zoned bool) {
	switch {
	case sp.AllDay:
		add("DTSTART;VALUE=DATE:" + sp.Start.In(loc).Format(icsDate))
		end := sp.Start.In(loc).AddDate(0, 0, 1)
		if sp.EndSet {
			y, m, d := sp.End.In(loc).Date()
			end = time.Date(y, m, d+1, 0, 0, 0, 0, loc)
		}
		add("DTEND;VALUE=DATE:" + end.Format(icsDate)) // exclusive, as usual in iCalendar
	case zoned:
		zone := ";TZID=" + loc.String() + ":"
		add("DTSTART" + zone + sp.Start.In(loc).Format(icsLocal))
		if sp.EndSet && sp.End.After(sp.Start) {
			add("DTEND" + zone + sp.End.In(loc).Truncate(time.Second).Format(icsLocal))
		}
	default:
		add("DTSTART:" + sp.Start.UTC().Format(icsStamp))
		if sp.EndSet && sp.End.After(sp.Start) {
			add("DTEND:" + sp.End.UTC().Truncate(time.Second).Format(icsStamp))
		}
	}
}

// instances are the dates of a recurring event a calendar gets as entries of their own (RECURRENCE-ID), in the order
// of the dates of the series they are: each moved one (changed: see model.Repeat.Changed), and each other one with a
// note (see model.ParseDateNotes) that is not cancelled (a calendar leaves those out, see exdate).
func instances(rule *model.Repeat, changed []model.Span, first model.Span, loc *time.Location,
	fields map[string]any,
) []model.Span {
	var out []model.Span
	taken := map[time.Time]bool{}
	for _, date := range changed {
		taken[model.SeriesDay(date, loc)] = true
		if !date.Cancelled {
			out = append(out, date)
		}
	}
	notes, _ := model.ParseDateNotes(fields[model.DateNotesField])
	for _, day := range model.NotedDays(notes) {
		if date, ok := rule.On(first, loc, day); ok && !taken[day] {
			out = append(out, date)
		}
	}
	slices.SortStableFunc(out, func(a, b model.Span) int {
		return model.SeriesDay(a, loc).Compare(model.SeriesDay(b, loc))
	})
	return out
}

// icsState writes the state of an event as a calendar knows it (STATUS, RFC 5545 3.8.1.11): a cancelled one is
// CANCELLED, a postponed one TENTATIVE, as its date holds no longer; nothing for one that takes place (see
// model.EventStatus).
func icsState(add func(string), status string) {
	switch status {
	case model.StatusCancelled:
		add("STATUS:CANCELLED")
	case model.StatusPostponed:
		add("STATUS:TENTATIVE")
	}
}

// icsAbout writes what an event is: its title, where it takes place, its teaser and its address; what DateNote says of
// its date (its state, and the note on it, see Env.DateNote) comes before the teaser.
func icsAbout(add func(string), env *Env, event *Event, note string) {
	add("SUMMARY:" + icsText(event.Model.Title))
	where := strings.TrimSpace(fmt.Sprint(orEmpty(event.Model.Fields["location"])))
	if addr := env.Address(event.Model); addr != "" { // its own, else that of its venue page
		if where != "" {
			where += ", "
		}
		where += addr
	}
	if where != "" {
		add("LOCATION:" + icsText(where))
	}
	if geo := geoLine(env.Venue(event.Model)); geo != "" {
		add(geo)
	}
	about := strings.TrimSpace(fmt.Sprint(orEmpty(event.Model.Fields["teaser"])))
	if note != "" && about != "" {
		about = note + "\n\n" + about
	} else if note != "" {
		about = note
	}
	if about != "" {
		add("DESCRIPTION:" + icsText(about))
	}
	if pub, ok := env.Site.PublicPath(event.Model.Path); ok {
		if u := env.Abs(pub); u != "" {
			add("URL:" + u)
		}
	}
}

// icsLocal is a time of day on the clock of a time zone (with TZID).
const icsLocal = "20060102T150405"

// rrule writes the rule of a recurring event whose first date is first as iCalendar does (RRULE, RFC 5545 3.3.10).
func rrule(rule *model.Repeat, first model.Span, loc *time.Location) string {
	start := first.Start.In(loc)
	parts := []string{"FREQ=" + map[string]string{
		"day": "DAILY", "week": "WEEKLY", "month": "MONTHLY", "year": "YEARLY",
	}[rule.Every]}
	if rule.Interval > 1 {
		parts = append(parts, "INTERVAL="+strconv.Itoa(rule.Interval))
	}
	switch rule.Every {
	case "week":
		var days []string
		for _, day := range rule.Weekdays(start) {
			days = append(days, strings.ToUpper(model.WeekdayCode(day)))
		}
		parts = append(parts, "BYDAY="+strings.Join(days, ","), "WKST=MO")
	case "month":
		if rule.Monthly == "date" {
			parts = append(parts, "BYMONTHDAY="+strconv.Itoa(start.Day()))
		} else {
			parts = append(parts,
				"BYDAY="+strconv.Itoa(rule.Nth(start))+strings.ToUpper(model.WeekdayCode(start.Weekday())))
		}
	}
	switch {
	case rule.Count > 0:
		parts = append(parts, "COUNT="+strconv.Itoa(rule.Count))
	case first.AllDay && !rule.Until.IsZero():
		parts = append(parts, "UNTIL="+rule.Until.Format(icsDate))
	case !rule.Until.IsZero(): // the end of the last day, in UTC, as the standard asks with a TZID
		until := time.Date(rule.Until.Year(), rule.Until.Month(), rule.Until.Day(), 23, 59, 59, 0, loc)
		parts = append(parts, "UNTIL="+until.UTC().Format(icsStamp))
	}
	return strings.Join(parts, ";")
}

// exdate writes the days a recurring event leaves out (EXDATE), at its time of day: those its rule leaves out, and
// those of its changed dates that are cancelled; "" for none.
func exdate(rule *model.Repeat, changed []model.Span, first model.Span, loc *time.Location) string {
	left := slices.Clone(rule.Except)
	for _, date := range changed {
		if date.Cancelled {
			year, month, day := date.Start.In(loc).Date()
			left = append(left, time.Date(year, month, day, 0, 0, 0, 0, time.UTC))
		}
	}
	if len(left) == 0 {
		return ""
	}
	slices.SortFunc(left, time.Time.Compare)
	left = slices.CompactFunc(left, time.Time.Equal)
	start := first.Start.In(loc)
	var days []string
	for _, day := range left {
		if first.AllDay {
			days = append(days, day.Format(icsDate))
			continue
		}
		at := time.Date(day.Year(), day.Month(), day.Day(), start.Hour(), start.Minute(), start.Second(), 0, loc)
		days = append(days, at.Format(icsLocal))
	}
	if first.AllDay {
		return "EXDATE;VALUE=DATE:" + strings.Join(days, ",")
	}
	return "EXDATE;TZID=" + loc.String() + ":" + strings.Join(days, ",")
}

// pageUID names a page for good, in calendars (UID) and feeds (guid): it derives from the site and the file path, so a
// new title makes no new entry, and it carries the host of base_url ("camus" without one).
func pageUID(env *Env, pageModel *model.Model) string { return PageUID(env.Site, pageModel.Path) }

// PageUID is the lasting ID of a page of a site (its resource path) in its calendar entries and in the feeds that list
// it (their GUID).
func PageUID(st *site.Site, resourcePath string) string {
	domain := "camus"
	if st.BaseURL != "" {
		domain = strings.TrimPrefix(strings.TrimPrefix(st.BaseURL, "https://"), "http://")
	}
	checksum := sha256.Sum256([]byte(st.Name + "|" + resourcePath))
	return hex.EncodeToString(checksum[:16]) + "@" + domain
}

func orEmpty(value any) any {
	if value == nil {
		return ""
	}
	return value
}

// EventLD returns structured data (schema.org/Event as JSON-LD) for <script type="application/ld+json">;
// search engines build event results from it. Empty if the start is missing or invalid. The output
// is HTML-safe (json.Marshal escapes <, > and &). Absolute addresses (url, image) exist only with base_url. A
// recurring event names the date that runs now or comes next, as cancelled or as moved (with the start it was moved
// from) where a change made it so, and its rule as an eventSchedule. An event whose status is cancelled or postponed
// (see model.EventStatus) is EventCancelled or EventPostponed, and offers nothing; one that moved (model.MovedFrom) is
// EventRescheduled with the previousStartDate. The venue is a Place with the postal address,
// the coordinates and the address of the page of its venue (see Env.Venue); what else its type maps to schema.org
// (the field "schema" of the types: offers, keywords) comes along.
func (e *Env) EventLD(pageModel *model.Model) template.JS {
	ld := e.eventLD(pageModel, false)
	if ld == nil {
		return ""
	}
	ld["@context"] = "https://schema.org"
	b, err := json.Marshal(ld)
	if err != nil {
		return ""
	}
	return template.JS(b) //nolint:gosec // G203: json.Marshal escapes <, > and &
}

// eventLD is the Event of schema.org of a page as EventLD gives it, without "@context"; nil where its start is
// missing or invalid. editorial adds what is for the channels (see Describe) and not for the site: every date of the
// year ahead (subEvent), the organizer (the site) and the image as an ImageObject with its credit and rights of use.
func (e *Env) eventLD(pageModel *model.Model, editorial bool) map[string]any {
	loc := e.Site.Location()
	event, ok := e.eventOf(pageModel, "start", "end")
	if !ok {
		return nil
	}
	ld := map[string]any{
		"@type":               "Event",
		"name":                pageModel.Title,
		"startDate":           isoOf(event.Start, event.AllDay, loc),
		"eventStatus":         "https://schema.org/EventScheduled",
		"eventAttendanceMode": "https://schema.org/OfflineEventAttendanceMode",
	}
	if event.EndSet {
		ld["endDate"] = isoOf(event.End, event.AllDay && event.EndDateOnly, loc)
	}
	switch {
	case event.Cancelled:
		ld["eventStatus"] = "https://schema.org/EventCancelled"
	case event.Postponed:
		ld["eventStatus"] = "https://schema.org/EventPostponed"
	case !event.Was.IsZero():
		ld["eventStatus"] = "https://schema.org/EventRescheduled"
		ld["previousStartDate"] = isoOf(event.Was, event.AllDay, loc)
	}
	if event.Rule != nil {
		ld["eventSchedule"] = schedule(event, loc)
		if editorial {
			if dates := e.subEvents(event); len(dates) > 0 {
				ld["subEvent"] = dates
			}
		}
	}
	if place := e.place(pageModel); place != nil {
		ld["location"] = place
	}
	if d := strings.TrimSpace(textOf(pageModel.Fields["teaser"])); d != "" {
		ld["description"] = d
	}
	if pub, ok := e.Site.PublicPath(pageModel.Path); ok {
		if u := e.Abs(pub); u != "" {
			ld["url"] = u
		}
	}
	if image := e.imageLD(pageModel.Fields["image"], editorial); image != nil {
		ld["image"] = image
	}
	e.schemaFields(ld, pageModel)
	if event.State == "past" || event.Cancelled || event.Postponed {
		// an event that is over, cancelled or postponed sells nothing, as its page offers no tickets
		delete(ld, "offers")
	}
	if editorial {
		if _, ok := ld["organizer"]; !ok {
			if organizer := e.organizer(); organizer != nil {
				ld["organizer"] = organizer
			}
		}
		if lang := e.Site.LanguageOf(e.pathOf(pageModel)); lang != "" {
			ld["inLanguage"] = lang
		}
	}
	return ld
}

// isoOf writes a time as schema.org takes it: the day alone for a whole day, else with the time and its offset.
func isoOf(t time.Time, dateOnly bool, loc *time.Location) string {
	if dateOnly {
		return t.In(loc).Format(time.DateOnly)
	}
	return t.In(loc).Format(time.RFC3339)
}

// subEvents are the dates of a recurring event in the year ahead (at most maxSeriesDates), as Events of schema.org
// with their start, end and state: cancelled, or moved from where they were.
func (e *Env) subEvents(series *Event) []any {
	loc := e.Site.Location()
	var out []any
	for _, date := range e.seriesDates(series, "upcoming", time.Time{}, time.Time{}, e.clock(), "start", "end") {
		sub := map[string]any{
			"@type": "Event", "startDate": isoOf(date.Start, date.AllDay, loc),
			"eventStatus": "https://schema.org/EventScheduled",
		}
		if date.EndSet {
			sub["endDate"] = isoOf(date.End, date.AllDay && date.EndDateOnly, loc)
		}
		switch {
		case date.Cancelled:
			sub["eventStatus"] = "https://schema.org/EventCancelled"
		case date.Postponed:
			sub["eventStatus"] = "https://schema.org/EventPostponed"
		case !date.Was.IsZero():
			sub["eventStatus"] = "https://schema.org/EventRescheduled"
			sub["previousStartDate"] = isoOf(date.Was, date.AllDay, loc)
		}
		out = append(out, sub)
	}
	return out
}

// imageLD is an image of a page for schema.org: its whole address, or for the channels (editorial) an ImageObject with
// the address, the caption, the credit (creditText) and the rights of use (license), which the site never shows; nil
// where it has no whole address (no base_url) or may not be shown.
func (e *Env) imageLD(value any, editorial bool) any {
	ref := strings.TrimSpace(textOf(value))
	if ref == "" {
		return nil
	}
	sitePath, _, ok := e.mediaRef(ref) // the path of the site, without the link base of a preview
	if !ok {
		return nil
	}
	address := e.Abs(sitePath)
	if address == "" {
		return nil
	}
	if !editorial {
		return address
	}
	out := map[string]any{"@type": "ImageObject", "url": address, "contentUrl": address}
	meta := e.MediaMeta(ref)
	for key, field := range map[string]string{"creditText": "credit", "caption": "caption"} {
		if text := strings.TrimSpace(textOf(meta[field])); text != "" {
			out[key] = text
		}
	}
	if license := strings.TrimSpace(textOf(meta["license"])); license != "" {
		out["license"] = map[string]any{"@type": "CreativeWork", "name": license}
	}
	if size := e.ImageSize(ref); size != nil && size.Width > 0 && size.Height > 0 {
		out["width"], out["height"] = size.Width, size.Height
	}
	return out
}

// organizer is the site as the Organization of schema.org that organizes its events: its title (else its name) and
// its home page.
func (e *Env) organizer() map[string]any {
	name := strings.TrimSpace(e.Site.Title)
	if name == "" {
		name = e.Site.Name
	}
	if name == "" {
		return nil
	}
	out := map[string]any{"@type": "Organization", "name": name}
	if home := e.absPath("/"); home != "" {
		out["url"] = home
	}
	return out
}

// pathOf is the public path of a page; "" where it has none.
func (e *Env) pathOf(pageModel *model.Model) string {
	public, _ := e.Site.PublicPath(pageModel.Path)
	return public
}

// schedule is the rule of a recurring event as schema.org writes it (a Schedule).
func schedule(event *Event, loc *time.Location) map[string]any {
	rule, first := event.Rule, event.First
	start := first.Start.In(loc)
	unit := map[string]string{"day": "D", "week": "W", "month": "M", "year": "Y"}[rule.Every]
	out := map[string]any{
		"@type":            "Schedule",
		"repeatFrequency":  "P" + strconv.Itoa(rule.Interval) + unit,
		"startDate":        start.Format("2006-01-02"),
		"scheduleTimezone": loc.String(),
	}
	if !first.AllDay {
		out["startTime"] = start.Format("15:04:05")
		if first.EndSet && !first.EndDateOnly {
			out["endTime"] = first.End.In(loc).Format("15:04:05")
		}
	}
	switch rule.Every {
	case "week":
		var days []string
		for _, day := range rule.Weekdays(start) {
			days = append(days, "https://schema.org/"+day.String())
		}
		out["byDay"] = days
	case "month":
		if rule.Monthly == "date" {
			out["byMonthDay"] = start.Day()
		}
	case "year":
		out["byMonth"], out["byMonthDay"] = int(start.Month()), start.Day()
	}
	if rule.Count > 0 {
		out["repeatCount"] = rule.Count
	}
	if !rule.Until.IsZero() {
		out["endDate"] = rule.Until.Format("2006-01-02")
	}
	// when it does not take place: the days left out or cancelled, and the starts the moved dates were moved from (the
	// days, for an event of whole days)
	days := make([]string, 0, len(rule.Except))
	for _, day := range rule.Except {
		days = append(days, day.Format(time.DateOnly))
	}
	for _, date := range rule.Changed(first, loc) {
		switch {
		case date.Cancelled:
			days = append(days, date.Start.In(loc).Format(time.DateOnly))
		case first.AllDay:
			days = append(days, date.Was.In(loc).Format(time.DateOnly))
		default:
			days = append(days, date.Was.In(loc).Format(time.RFC3339))
		}
	}
	if len(days) > 0 {
		slices.Sort(days)
		out["exceptDate"] = slices.Compact(days)
	}
	return out
}
