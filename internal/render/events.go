package render

import (
	"errors"
	"fmt"
	"math"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
)

// Event is a model with a time range and a state at the time of rendering.
type Event struct {
	Model  *model.Model
	Start  time.Time
	End    time.Time
	AllDay bool
	State  string // upcoming (not started yet) | running | past
	// EndSet: the end was given explicitly (otherwise the start day counts as the end); EndDateOnly: as a date only.
	EndSet, EndDateOnly bool
	// Rule is the rule of a recurring event (see model.Repeat), nil for one that does not recur and for one date of a
	// series as a list shows it. Start, End and State are then those of the date that runs now, else of the next one,
	// else of the last one; First is its first date, as its fields have it.
	Rule  *model.Repeat
	First model.Span
	// Cancelled and Was: of a date of a series (that date, or the one of a recurring event its Start is), what a change
	// made of it (see model.RepeatChange): it does not take place, or it was moved from the start Was. An event the
	// status of which is cancelled has every date cancelled, and one that does not recur and moved has Was from its
	// field moved_from (see model.EventStatus, model.MovedFrom). Postponed: its status says that it does not take place
	// at this date, and that the new one is still to come.
	Cancelled bool
	Postponed bool
	Was       time.Time
}

// span is the start and end of the event as model.EventSpan reads them.
func (ev *Event) span() model.Span {
	return model.Span{
		Start: ev.Start, End: ev.End, AllDay: ev.AllDay, EndSet: ev.EndSet, EndDateOnly: ev.EndDateOnly,
		Cancelled: ev.Cancelled, Was: ev.Was,
	}
}

// EventPage is one page of the result list of events. Its Paging counts the events of the phase; the archive runs
// back in time (NewestFirst).
type EventPage struct {
	Paging
	Items   []*Event
	Phase   string // upcoming | past | all
	Skipped int    // events without a valid start: they are missing from the list
	// Filter is what the list is narrowed to (see EventFilter), Places the venues of its events in the period of the
	// filter, sorted, for the choice of a venue (the one chosen among them).
	Filter EventFilter
	Places []string
	// Filterable says whether the list follows the filter of the request (the option "filter" true): only then does
	// FilterForm show a form for it.
	Filterable bool
}

func stateAt(now time.Time, sp model.Span) string {
	switch {
	case now.Before(sp.Start):
		return "upcoming"
	case !now.After(sp.End):
		return "running"
	}
	return "past"
}

// eventOf is a model as an event, at the time of rendering: a recurring one at the date that runs now, else at the next
// one, else at its last one (see Event.Rule).
func (e *Env) eventOf(pageModel *model.Model, startField, endField string) (*Event, bool) {
	loc := e.Site.Location()
	sp, ok := model.EventSpan(pageModel.Fields, startField, endField, loc)
	if !ok {
		return nil, false
	}
	now := e.clock()
	event := &Event{Model: pageModel}
	if rule := ruleOf(pageModel); rule != nil {
		event.Rule, event.First = rule, sp
		sp = currentDate(rule, sp, loc, now)
	} else if date := pageModel.Occurrence; date != nil {
		sp.Cancelled, sp.Was = date.Cancelled, date.Was
	}
	switch model.EventStatus(pageModel.Fields) {
	case model.StatusCancelled:
		sp.Cancelled = true
	case model.StatusPostponed:
		event.Postponed = !sp.Cancelled
	default:
		if was, moved := model.MovedFrom(pageModel.Fields, loc); moved {
			sp.Was = was
		}
	}
	event.Start, event.End, event.AllDay, event.EndSet, event.EndDateOnly =
		sp.Start, sp.End, sp.AllDay, sp.EndSet, sp.EndDateOnly
	event.Cancelled, event.Was = sp.Cancelled, sp.Was
	event.State = stateAt(now, sp)
	// When the state changes: at the start (upcoming → running) and at the end (running → past).
	if event.State == "upcoming" {
		e.bound(sp.Start)
	}
	if event.State != "past" {
		e.bound(sp.End)
	}
	return event, true
}

// EventState says whether an event is still ahead ("upcoming"), is running right now ("running") or is over
// ("past"); empty if the start is missing or invalid. The page then expires at the next
// change of state (not earlier).
func (e *Env) EventState(value any) string {
	pageModel, ok := value.(*model.Model)
	if event, isEv := value.(*Event); isEv {
		pageModel, ok = event.Model, true
	}
	if !ok || pageModel == nil {
		return ""
	}
	ev, ok := e.eventOf(pageModel, "start", "end")
	if !ok {
		return ""
	}
	return ev.State
}

func optText(o map[string]any, key, defaultValue string) string {
	if value, ok := o[key]; ok && value != nil {
		if s := strings.TrimSpace(fmt.Sprint(value)); s != "" {
			return s
		}
	}
	return defaultValue
}

func optInt(o map[string]any, key string, def int) int {
	switch value := o[key].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case uint64:
		return int(min(value, math.MaxInt))
	case float64:
		return int(value)
	case string:
		var n int
		if _, err := fmt.Sscan(value, &n); err == nil {
			return n
		}
	}
	return def
}

const (
	maxEventScan  = 5000
	maxEventDepth = 4
	maxPerPage    = 100
)

// collect reads all models below dir (recursively, without hidden "_"/"." entries, and without the folders of the
// further languages in the root). The index.yaml of the start folder itself (the overview page) is skipped, that of
// subfolders counts as a model.
func (e *Env) collect(dir string, depth int, out *[]*model.Model) error {
	entries, err := e.Source.List(e.Ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, en := range entries {
		if strings.HasPrefix(en.Name, "_") || strings.HasPrefix(en.Name, ".") || len(*out) >= maxEventScan ||
			dir == e.Site.Root && e.Site.IsLanguageFolder(en.Name) {
			continue
		}
		switch {
		case en.IsDir:
			if depth < maxEventDepth {
				if err := e.add(path.Join(dir, en.Name, "index.yaml"), out); err != nil {
					return err
				}
				if err := e.collect(path.Join(dir, en.Name), depth+1, out); err != nil {
					return err
				}
			}
		case model.IsModelFile(en.Name) && strings.TrimSuffix(strings.TrimSuffix(en.Name, ".yaml"), ".yml") != "index":
			if err := e.add(path.Join(dir, en.Name), out); err != nil {
				return err
			}
		}
	}
	return nil
}

// collectFolder is collect for the folder at a content path (see gather).
func (e *Env) collectFolder(contentPath string, out *[]*model.Model) error {
	return e.collect(e.siteDir(contentPath), 0, out)
}

func (e *Env) add(resourcePath string, out *[]*model.Model) error {
	loaded, err := e.Source.Get(e.Ctx, resourcePath)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// broken models are left out of the list, and those the one who asks may not see
	if pageModel, err := e.parse(loaded); err == nil {
		if shown, ok := e.inList(pageModel); ok {
			*out = append(*out, shown)
		}
	}
	return nil
}

// Events returns models of one type with a time range, sorted by time and paged:
//
//	{{ $p := .Env.Events (dict "source" "/events" "phase" "upcoming" "per_page" 10) }}
//
// options: source (content path, default "/"), type ("event"), phase ("upcoming": not finished yet,
// ascending by start; "past": finished, descending by start; "all"), per_page (10, at most 100),
// page (default: ?page= of the request), start_field ("start"), end_field ("end"). Start and end are
// under "fields"; for the interpretation see model.EventSpan.
//
// The page is only cached until the next change of state of an event (see ValidUntil), the
// archive too: a running event moves there when it ends.
//
// A recurring event (see model.Repeat) is in the list with each of its dates, as a copy of it with the start and the
// end of that date in its fields (and model.Model.Series the event itself): the upcoming ones for a year ahead, or up
// to the end of the period of the filter, at most maxSeriesDates of each.
//
// The option "filter" true narrows the list to what the request asks for (?place=, ?from=, ?to=, see EventFilter), and
// the links to its other pages keep that (PageURL); an overview passes its field filter, with which editors offer
// visitors the form (see FilterForm). The options place, from and to narrow it as they say; venue (a page of a venue,
// a model or "ref:/…") to the events that name it as their venue page (see Env.Venue):
//
//	{{ $p := .Env.Events (dict "venue" .Model "per_page" 5) }}
func (e *Env) Events(opts map[string]any) (*EventPage, error) {
	return e.events(opts, maxPerPage, true)
}

// events is Events with a selectable upper bound per page (the calendar export reads more than 100 at once); without
// dates a recurring event is in the list once, in the phase of the date eventOf takes (a calendar and a feed carry its
// rule, not its dates).
func (e *Env) events(opts map[string]any, maxPer int, dates bool) (*EventPage, error) {
	source := optText(opts, "source", "/")
	typ := optText(opts, "type", "event")
	phase := optText(opts, "phase", "upcoming")
	if phase != "upcoming" && phase != "past" && phase != "all" {
		return nil, fmt.Errorf("events: phase must be upcoming, past or all, got %q", phase)
	}
	perPage := perPageOf(opts, maxPer)
	startField, endField := optText(opts, "start_field", "start"), optText(opts, "end_field", "end")

	models, err := e.gather(source, e.collectFolder)
	if err != nil {
		return nil, err
	}
	venueAt := "" // the address of the venue the events are to name, "" for any
	if target, ok := opts["venue"]; ok && target != nil && target != "" {
		if venueAt = e.PublicPath(target); venueAt == "" {
			models = nil // a venue that is not there: none names it
		}
	}
	now, filter := e.clock(), e.filterOf(opts)
	pick := &eventPick{
		phase: phase, place: filter.Place, placeField: optText(opts, "place_field", "location"),
		places: map[string]string{},
	}
	pick.from, pick.to = filter.period(e.Site.Location())
	pg := &EventPage{Phase: phase, Filter: filter, Filterable: opts["filter"] == true}
	for _, pageModel := range models {
		if pageModel.Type != typ || venueAt != "" && !e.namesVenue(pageModel, venueAt) {
			continue
		}
		event, ok := e.eventOf(pageModel, startField, endField)
		switch {
		case !ok:
			pg.Skipped++
		case event.Rule == nil || !dates:
			pick.take(event)
		default:
			for _, date := range e.seriesDates(event, phase, pick.from, pick.to, now, startField, endField) {
				pick.take(date)
			}
		}
	}
	pg.Places = pick.placeList()
	list, desc := pick.list, phase == "past"
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if !a.Start.Equal(b.Start) {
			return a.Start.Before(b.Start) != desc
		}
		return a.Model.Title < b.Model.Title
	})

	var lo, hi int
	pg.Paging, lo, hi = e.paginate(opts, len(list), perPage)
	pg.NewestFirst = phase == "past"
	pg.Items = list[lo:hi]
	if _, explicit := opts["page"]; !explicit && opts["filter"] == true && e.listFilter != nil {
		*e.listFilter = filter // its other pages are narrowed as it is
	}
	return pg, nil
}

// eventPick collects the events of a list: those in its phase and period at the chosen place, and every place it sees.
type eventPick struct {
	phase, place, placeField string // place: the chosen one, "" for any
	from, to                 time.Time
	list                     []*Event
	places                   map[string]string // in lower case: as written
}

func (p *eventPick) take(ev *Event) {
	if p.phase != "all" && (p.phase == "past") != (ev.State == "past") ||
		!p.from.IsZero() && ev.End.Before(p.from) || !p.to.IsZero() && !ev.Start.Before(p.to) {
		return
	}
	place := strings.TrimSpace(optText(ev.Model.Fields, p.placeField, ""))
	if place != "" {
		p.places[strings.ToLower(place)] = place
	}
	if p.place == "" || strings.EqualFold(place, p.place) {
		p.list = append(p.list, ev)
	}
}

// placeList is the places seen and the chosen one, in alphabetical order regardless of case.
func (p *eventPick) placeList() []string {
	if _, known := p.places[strings.ToLower(p.place)]; p.place != "" && !known {
		p.places[strings.ToLower(p.place)] = p.place
	}
	list := make([]string, 0, len(p.places))
	for _, place := range p.places {
		list = append(list, place)
	}
	sort.Slice(list, func(i, j int) bool { return strings.ToLower(list[i]) < strings.ToLower(list[j]) })
	return list
}

// namesVenue says whether an event names the venue at the address as its venue page (in the language of the render).
func (e *Env) namesVenue(pageModel *model.Model, venueAt string) bool {
	for _, ref := range references(pageModel.Fields[venueField]) {
		if target, ok := model.ParseRef(ref); ok {
			target = path.Clean(target)
			if target == venueAt || e.version(target) == venueAt {
				return true
			}
		}
	}
	return false
}
