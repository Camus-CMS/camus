package render

import (
	"html/template"
	"net/url"
	"strings"
	"time"
)

// EventFilter is what an overview of events is narrowed to, as a visitor asks for it with the form of the overview
// (see FilterForm and Events with "filter" true): the events at one venue (the field location, in any case), and those
// in a period of days. In the address it is ?place=, ?from= and ?to=.
type EventFilter struct {
	Place    string // empty: every venue
	From, To string // the first and the last day of the period (2026-12-01), both included; empty: open
}

// EventFilterParams are the parameters of a request that filter an overview of events. The answer to a request with
// one of them is made for it alone: the cache does not keep a copy for every venue and day somebody types in.
var EventFilterParams = []string{"place", "from", "to"}

// maxFilterPlace bounds the venue a filter takes: no venue has a longer name.
const maxFilterPlace = 200

// ParseEventFilter reads the filter of a request. A day that is no date like 2026-12-01 is left out, and a period given
// backwards is turned round.
func ParseEventFilter(query url.Values) EventFilter {
	filter := EventFilter{
		Place: strings.TrimSpace(query.Get("place")),
		From:  filterDay(query.Get("from")),
		To:    filterDay(query.Get("to")),
	}
	if len(filter.Place) > maxFilterPlace {
		filter.Place = ""
	}
	if filter.From != "" && filter.To != "" && filter.To < filter.From {
		filter.From, filter.To = filter.To, filter.From
	}
	return filter
}

// filterDay is a day of a filter as it is written (2026-12-01), or "" where value is none.
func filterDay(value string) string {
	day, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	if err != nil {
		return ""
	}
	return day.Format("2006-01-02")
}

// Active says whether the filter narrows the list at all.
func (f EventFilter) Active() bool { return f != EventFilter{} }

// Values are the parameters of the address that ask for the filter.
func (f EventFilter) Values() url.Values {
	values := url.Values{}
	if f.Place != "" {
		values.Set("place", f.Place)
	}
	if f.From != "" {
		values.Set("from", f.From)
	}
	if f.To != "" {
		values.Set("to", f.To)
	}
	return values
}

// period is the period of the filter in the time zone of the site: from the start of its first day to the start of the
// day after its last; zero where it is open.
func (f EventFilter) period(loc *time.Location) (from, to time.Time) {
	if day, err := time.ParseInLocation("2006-01-02", f.From, loc); err == nil {
		from = day
	}
	if day, err := time.ParseInLocation("2006-01-02", f.To, loc); err == nil {
		to = day.AddDate(0, 0, 1)
	}
	return from, to
}

// SetEventFilter tells the render what the request filters overviews of events by (see ParseEventFilter).
func (e *Env) SetEventFilter(filter EventFilter) { e.eventFilter = filter }

// filterOf is what a list of events is narrowed to: what the request asks for where its options say "filter" true, then
// the options place, from and to.
func (e *Env) filterOf(opts map[string]any) EventFilter {
	var filter EventFilter
	if opts["filter"] == true {
		filter = e.eventFilter
	}
	if place := optText(opts, "place", ""); place != "" {
		filter.Place = place
	}
	if from := filterDay(optText(opts, "from", "")); from != "" {
		filter.From = from
	}
	if to := filterDay(optText(opts, "to", "")); to != "" {
		filter.To = to
	}
	return filter
}

// FilterForm is the form with which visitors narrow an overview of events (see Events with "filter" true): a choice of
// the venue, where its events have more than one, the first and the last day, and a button; once a filter is set, a
// link that shows all of them again. Its class is "event-filter"; the texts are in the language of the page:
//
//	{{.Env.FilterForm $p}}
//
// It is empty for a list that does not follow the filter of the request (see EventPage.Filterable): an overview whose
// editors left its field filter off shows none. A theme that wants other markup builds it from the Filter and the
// Places of the page of the list, with the fields place, from and to.
func (e *Env) FilterForm(pg *EventPage) template.HTML {
	if pg == nil || !pg.Filterable {
		return ""
	}
	esc := template.HTMLEscapeString
	var out strings.Builder
	out.WriteString(`<form class="event-filter" method="get" action="` + esc(e.based(e.pagePath())) +
		`" role="search" aria-label="` + esc(e.T("Filter the events")) + `">`)
	if len(pg.Places) > 1 || pg.Filter.Place != "" {
		out.WriteString(`<label>` + esc(e.T("Venue")) + ` <select name="place"><option value="">` +
			esc(e.T("All venues")) + `</option>`)
		for _, place := range pg.Places {
			selected := ""
			if strings.EqualFold(place, pg.Filter.Place) {
				selected = " selected"
			}
			out.WriteString(`<option value="` + esc(place) + `"` + selected + `>` + esc(place) + `</option>`)
		}
		out.WriteString(`</select></label> `)
	}
	out.WriteString(`<label>` + esc(e.T("From")) + ` <input type="date" name="from" value="` + esc(pg.Filter.From) +
		`"></label> <label>` + esc(e.T("To")) + ` <input type="date" name="to" value="` + esc(pg.Filter.To) +
		`"></label> `)
	query, _ := url.ParseQuery(e.linkQuery) // the audit server: the release, which a form sends as a field
	for key, values := range query {
		for _, value := range values {
			out.WriteString(`<input type="hidden" name="` + esc(key) + `" value="` + esc(value) + `">`)
		}
	}
	out.WriteString(`<button type="submit">` + esc(e.T("Filter")) + `</button>`)
	if pg.Filter.Active() {
		all := e.based(e.pagePath())
		if e.linkQuery != "" {
			all += "?" + e.linkQuery
		}
		out.WriteString(` <a class="event-filter-reset" href="` + esc(all) + `">` + esc(e.T("Show all")) + `</a>`)
	}
	out.WriteString(`</form>`)
	return template.HTML(out.String()) //nolint:gosec // G203: every value is escaped
}

// pagePath is the public path of the page being rendered ("/" for none).
func (e *Env) pagePath() string {
	if e.Path == "" {
		return "/"
	}
	return e.Path
}
