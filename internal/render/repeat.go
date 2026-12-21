package render

import (
	"html/template"
	"maps"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/model"
)

// Recurring events (see model.Repeat): a list shows each date of one (see Events), its page the date that comes now
// (Date), what rule it follows (Repeats) and the dates after it (Dates), each marked where a change cancelled or moved
// it (DateNote), and a calendar carries the rule itself, with the changes (see ical.go).

const (
	// seriesAhead is how far ahead a list shows the dates of a recurring event, where its filter sets no end.
	seriesAhead = 366 * 24 * time.Hour
	// maxSeriesDates bounds the dates of one recurring event in a list (in the archive the newest of them).
	maxSeriesDates = 1000
	// maxDates bounds the dates Dates returns.
	maxDates = 100
)

// ruleOf is the rule of a recurring event: nil for one that does not recur, for one date of a series (it is that date
// alone), and for a rule that cannot be read (the check of the schema reports that; the event is then its first date).
func ruleOf(pageModel *model.Model) *model.Repeat {
	if pageModel.Series != nil {
		return nil
	}
	rule, err := model.ParseRepeat(pageModel.Fields[model.RepeatField])
	if err != nil {
		return nil
	}
	return rule
}

// UpcomingDates is how many dates of the page a list of upcoming events counts (Events, phase "upcoming", by start
// and end): one for an event that is not over, those of the year ahead of a recurring one (at most maxSeriesDates),
// none for one that is over or a page without a start. The content list of the editorial UI adds them up per folder.
func UpcomingDates(pageModel *model.Model, loc *time.Location, now time.Time) int {
	first, ok := model.EventSpan(pageModel.Fields, "start", "end", loc)
	switch rule := ruleOf(pageModel); {
	case !ok:
		return 0
	case rule != nil:
		return len(rule.Spans(first, loc, now, now.Add(seriesAhead), maxSeriesDates))
	case now.After(first.End):
		return 0
	}
	return 1
}

// currentDate is the date of a series that runs at now, else the next one, else the last one.
func currentDate(rule *model.Repeat, first model.Span, loc *time.Location, now time.Time) model.Span {
	if next := rule.Spans(first, loc, now, time.Time{}, 1); len(next) > 0 {
		return next[0]
	}
	if last, ok := rule.Last(first, loc); ok {
		return last
	}
	return first
}

// seriesDates are the dates of a recurring event a list of the phase shows, as events of their own: those in the period
// from–to (zero: open), the upcoming ones up to seriesAhead where it has no end.
func (e *Env) seriesDates(
	series *Event, phase string, from, to, now time.Time, startField, endField string,
) []*Event {
	loc := e.Site.Location()
	switch phase {
	case "upcoming":
		if from.Before(now) {
			from = now
		}
	case "past":
		if to.IsZero() || to.After(now) {
			to = now
		}
	}
	if to.IsZero() {
		to = now.Add(seriesAhead)
	}
	limit := maxSeriesDates
	if phase == "past" {
		limit = 0 // the newest of them are taken below
	}
	spans := series.Rule.Spans(series.First, loc, from, to, limit)
	if len(spans) > maxSeriesDates {
		spans = spans[len(spans)-maxSeriesDates:]
	}
	out := make([]*Event, 0, len(spans))
	for _, sp := range spans {
		if date, ok := e.eventOf(seriesDate(series.Model, sp, loc, startField, endField), startField, endField); ok {
			out = append(out, date)
		}
	}
	return out
}

// seriesDate is one date of a recurring event: a copy of it with the start and the end of the date in its fields, as
// written in the time zone of the site (a date alone for a whole day), Series the event itself and Occurrence the date.
func seriesDate(series *model.Model, sp model.Span, loc *time.Location, startField, endField string) *model.Model {
	date := *series
	date.Fields = maps.Clone(series.Fields)
	date.Fields[startField] = fieldTime(sp.Start, sp.AllDay, loc)
	if sp.EndSet {
		date.Fields[endField] = fieldTime(sp.End, sp.EndDateOnly, loc)
	} else {
		delete(date.Fields, endField)
	}
	date.Series, date.Occurrence = series, &sp
	return &date
}

// fieldTime writes a moment as a field of a model holds it (see model.ParseTime): a date, or a date and time of day
// without an offset, in the time zone of the site.
func fieldTime(t time.Time, dateOnly bool, loc *time.Location) string {
	if dateOnly {
		return t.In(loc).Format("2006-01-02")
	}
	return t.In(loc).Format("2006-01-02T15:04:05")
}

// seriesOf is the recurring event a target of a template stands for (a page, an event of a list, or one of its dates),
// with its rule; nil for anything else.
func (e *Env) seriesOf(target any) *Event {
	var pageModel *model.Model
	switch t := target.(type) {
	case *Event:
		pageModel = t.Model
	case *model.Model:
		pageModel = t
	}
	if pageModel == nil {
		return nil
	}
	if pageModel.Series != nil {
		pageModel = pageModel.Series
	}
	event, ok := e.eventOf(pageModel, "start", "end")
	if !ok || event.Rule == nil {
		return nil
	}
	return event
}

// Repeats says in the language of the page what rule a recurring event follows, for its page or for its dates in a
// list: "Every Tuesday and Thursday, until 30 June 2027", "Jeden Monat am zweiten Dienstag". Empty for an event that
// does not recur.
//
//	{{with .Env.Repeats .Model}}<p class="repeats">{{.}}</p>{{end}}
func (e *Env) Repeats(target any) string {
	series := e.seriesOf(target)
	if series == nil {
		return ""
	}
	formats, rule, first := e.formats(), series.Rule, series.First.Start.In(e.Site.Location())
	text := langpack.Rule{Every: rule.Every, Interval: rule.Interval, Count: rule.Count}
	switch rule.Every {
	case "week":
		text.Days = rule.Weekdays(first)
	case "month":
		text.MonthDay = first.Day()
		if rule.Monthly != "date" {
			text.Nth, text.Days = rule.Nth(first), []time.Weekday{first.Weekday()}
		}
	case "year":
		text.MonthDay, text.Month = first.Day(), first.Month()
	}
	if !rule.Until.IsZero() {
		text.Until = formats.Date("long", rule.Until)
	}
	return formats.Repeat(text)
}

// Date is the date of an event its page shows at the top, as a model: for a recurring event a copy of it with the start
// and end of the date that runs now, else of the next one, else of the last one; while the page is edited the event
// itself, whose fields hold the first date. Any other event, and one date of a series, stays as it is. The page is
// cached until that date starts or ends.
//
//	{{$at := .Env.Date .Model}}<time>{{.Env.When $at.Fields.start $at.Fields.end}}</time>
func (e *Env) Date(target *model.Model) *model.Model {
	if target == nil || target.Series != nil || e.Edit {
		return target
	}
	series := e.seriesOf(target)
	if series == nil {
		return target
	}
	return seriesDate(series.Model, series.span(), e.Site.Location(), "start", "end")
}

// Dates are the further dates of a recurring event, those after the one its page shows at the top (see Date; while the
// page is edited the upcoming ones), at most count (at most 100), as events of their own (their Model has the start
// and end of the date in its fields). Nothing for an event that does not recur; the page is cached until the first of
// them starts or ends.
//
//	{{with .Env.Dates .Model 5}}<ul>{{range .}}
//	  <li>{{$.Env.When .Model.Fields.start .Model.Fields.end}}</li>
//	{{end}}</ul>{{end}}
func (e *Env) Dates(target any, count int) []*Event {
	series := e.seriesOf(target)
	if series == nil || count < 1 {
		return nil
	}
	loc, count := e.Site.Location(), min(count, maxDates)
	spans := series.Rule.Spans(series.First, loc, e.clock(), time.Time{}, count+1)
	if !e.Edit && len(spans) > 0 && spans[0].Start.Equal(series.Start) {
		spans = spans[1:] // the one Date shows
	}
	var out []*Event
	for _, sp := range spans[:min(len(spans), count)] {
		if date, ok := e.eventOf(seriesDate(series.Model, sp, loc, "start", "end"), "start", "end"); ok {
			out = append(out, date)
		}
	}
	return out
}

// DateNote marks a date of an event that does not take place as planned, in the language of the page: "Cancelled"
// (a date a change of its series cancelled, or an event whose status is cancelled), "Postponed, new date to follow"
// (status postponed), or "Moved from Sat, 3 April 2027" ("Moved from 10 am" where it stays on its day: a date a change
// moved, or an event that does not recur with its field moved_from), in a span of the class date-note with
// cancelled, postponed or moved. It adds the note beside the date, in a span of the class date-note-text, after a
// colon where both are there: of a date of a series its note in the field date_notes (see model.ParseDateNotes), of an
// event that does not recur its field date_note. Empty for a date that takes place as planned without a note, and for
// anything that is no event. The target is a date as a list or the page shows it (see Events, Date and Dates), or an
// event of a list.
//
//	<p class="when"><time …>{{.Env.When …}}</time>{{with .Env.DateNote .Model}} · {{.}}{{end}}</p>
func (e *Env) DateNote(target any) template.HTML {
	return template.HTML(e.sayNote(e.noteOf(target), true)) //nolint:gosec // G203: the texts are escaped
}

// EventStatus is what became of an event, or of a date of it, as DateNote says it: "cancelled", "postponed", "moved",
// or "" for one that takes place as planned and for anything that is no event. A theme leaves the tickets out of a
// cancelled or postponed one, as Availability does, and can mark it:
//
//	{{$status := .Env.EventStatus .Model}}{{if not (or (eq $status "cancelled") (eq $status "postponed"))}}…{{end}}
func (e *Env) EventStatus(target any) string {
	return e.noteOf(target).state
}

// dateNote is what DateNote says of a date: its state (cancelled, postponed or moved), for a moved one the start before
// (was) and the one now (start), and the note beside it.
type dateNote struct {
	state      string
	was, start time.Time
	note       string
}

// noteOf finds what DateNote says of a target: of a date of a series what a change of its rule made of it, its note,
// and the status of the event, which concerns every date; of an event that does not recur its status, the start it
// moved from and its note.
func (e *Env) noteOf(target any) dateNote {
	pageModel := modelOf(target)
	if pageModel == nil {
		return dateNote{}
	}
	loc, fields, date := e.Site.Location(), pageModel.Fields, pageModel.Occurrence
	var out dateNote
	if date != nil {
		out.note = noteOn(fields, model.SeriesDay(*date, loc))
	} else {
		out.note = model.DateNote(fields)
	}
	status := model.EventStatus(fields)
	switch {
	case status == model.StatusCancelled || date != nil && date.Cancelled:
		out.state = model.StatusCancelled
	case status == model.StatusPostponed:
		out.state = model.StatusPostponed
	case date != nil && !date.Was.IsZero():
		out.state, out.was, out.start = "moved", date.Was, date.Start
	case date == nil:
		if was, moved := model.MovedFrom(fields, loc); moved {
			start, _, _ := model.ParseTime(fields["start"], loc)
			out.state, out.was, out.start = "moved", was, start
		}
	}
	return out
}

// sayNote writes what noteOf found, as DateNote marks it up (markup), or as plain text for a calendar.
func (e *Env) sayNote(found dateNote, markup bool) string {
	formats, loc := e.formats(), e.Site.Location()
	escape := func(text string) string {
		if markup {
			return template.HTMLEscapeString(text)
		}
		return text
	}
	span := func(class, inner string) string {
		if markup {
			return `<span class="` + class + `">` + inner + `</span>`
		}
		return inner
	}
	var out strings.Builder
	switch found.state {
	case model.StatusCancelled:
		out.WriteString(span("date-note cancelled", escape(formats.Cancelled)))
	case model.StatusPostponed:
		out.WriteString(span("date-note postponed", escape(formats.Postponed)))
	case "moved":
		was, start := found.was.In(loc), found.start.In(loc)
		pattern, placeholder, text := formats.MovedDay, "{date}", formats.Date("full", was)
		if civilDay(was) == civilDay(start) {
			pattern, placeholder, text = formats.MovedTime, "{time}", formats.TimeAt(was)
		}
		before, after, _ := strings.Cut(pattern, placeholder)
		when := escape(text)
		if markup {
			when = `<time datetime="` + was.Format(time.RFC3339) + `">` + when + `</time>`
		}
		out.WriteString(span("date-note moved", escape(before)+when+escape(after)))
	}
	if found.note != "" {
		if out.Len() > 0 {
			out.WriteString(": ")
		}
		out.WriteString(span("date-note-text", escape(found.note)))
	}
	return out.String()
}

// DateField marks a date of a recurring event on its page for direct editing, as Field marks a field: a click opens a
// small form that cancels it, moves it to another time or lets it take place as the rule gives it (a change of the
// rule, see model.RepeatChange), and writes its note (the field of the type "date-notes"). A translation shows the
// rule of its original, so there only the note is written. Outside direct editing, and for anything that is no date
// of the series of the page, nothing.
//
//	{{range .Env.Dates .Model 5}}<li{{$.Env.DateField .}}>…</li>{{end}}
func (e *Env) DateField(target any) template.HTMLAttr {
	if !e.Edit || e.shownPage == nil {
		return ""
	}
	date, _ := occurrenceOf(target)
	pageModel := modelOf(target)
	if date == nil || pageModel == nil || pageModel.Series == nil || pageModel.Series.Path != e.shownPage.Path {
		return ""
	}
	attrs := ` data-camus-field="fields.` + model.RepeatField + `" data-camus-kind="series-date" data-camus-date="` +
		model.SeriesDay(*date, e.Site.Location()).Format(time.DateOnly) + `"`
	if !e.isShared("fields." + model.RepeatField) {
		attrs += ` data-camus-rule=""`
	}
	return template.HTMLAttr(attrs) //nolint:gosec // G203: a name and a date of digits
}

// modelOf is the model a target of a template stands for (a page, an event of a list or of a timetable); nil for
// anything else.
func modelOf(target any) *model.Model {
	switch value := target.(type) {
	case *TimetableItem:
		if value != nil && value.Event != nil {
			return value.Model
		}
	case *Event:
		if value != nil {
			return value.Model
		}
	case *model.Model:
		return value
	}
	return nil
}

// occurrenceOf is the date of a series a target of a template stands for (a date as a list or the page shows it, an
// event of a list or of a timetable), with the fields of its event; nil for anything else.
func occurrenceOf(target any) (*model.Span, map[string]any) {
	switch value := target.(type) {
	case *TimetableItem:
		if value != nil {
			return occurrenceOf(value.Event)
		}
	case *Event:
		if value != nil && value.Model != nil {
			return value.Model.Occurrence, value.Model.Fields
		}
	case *model.Model:
		if value != nil {
			return value.Occurrence, value.Fields
		}
	}
	return nil, nil
}

// noteOn is the note of the fields of an event on a date of its series (see model.ParseDateNotes); "" for none, and
// for notes that cannot be read (the check of the schema reports them).
func noteOn(fields map[string]any, day time.Time) string {
	notes, err := model.ParseDateNotes(fields[model.DateNotesField])
	if err != nil {
		return ""
	}
	return notes[day]
}

// civilDay is the day of a moment on its own clock.
func civilDay(t time.Time) string { return t.Format(time.DateOnly) }

// Webcal is the address at which a calendar subscribes to the events of an overview, or to one event: its calendar
// (the view .ics, see ICalHandler) at the public address of the site, as webcal://, which opens the calendar of the
// visitor; it fetches the calendar again by itself, so new events come in. Empty without base_url.
//
//	{{with .Env.Webcal .Model}}<a href="{{.}}">Subscribe in your calendar</a>{{end}}
func (e *Env) Webcal(target any) template.URL {
	pageModel, err := e.resolve(target)
	if err != nil {
		return ""
	}
	publicPath, ok := e.Site.PublicPath(pageModel.Path)
	if !ok || publicPath == "/" {
		return ""
	}
	address := e.Abs(publicPath + ".ics")
	if address == "" {
		return ""
	}
	address = "webcal://" + strings.TrimPrefix(strings.TrimPrefix(address, "https://"), "http://")
	return template.URL(address) //nolint:gosec // G203: the address of the site; html/template knows no webcal:
}
