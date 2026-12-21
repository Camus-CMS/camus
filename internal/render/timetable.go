package render

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Timetable is the events of a folder as a timetable: a day after another, each with the places the events take place
// at as its columns and the times at which one begins or ends as its rows. Its numbers are the lines of a CSS grid
// whose first column holds the times and whose first row the names of the places, so a template places every event
// with grid-row and grid-column and needs no arithmetic.
type Timetable struct {
	Days    []*TimetableDay
	Skipped int // events without a valid start: they are missing from the timetable
}

// TimetableDay is one day of a timetable.
type TimetableDay struct {
	Date   time.Time        // the day, at midnight in the time zone of the site
	Places []TimetablePlace // the columns, in the order asked for, then the others by their first event
	Times  []TimetableTime  // the rows: every time at which an event of the day begins or ends, in order
	// the events of the day with a time, by their start, then their column: the order in which a list reads them
	Items []*TimetableItem
	// the events of the whole day (a date without a time), on every day they last
	AllDay []*Event
}

// TimetablePlace is a column of a day: a place, and the line of the grid before its column.
type TimetablePlace struct {
	Name   string
	Column int
}

// TimetableTime is a row of a day: a time, and the line of the grid above its row.
type TimetableTime struct {
	Time time.Time
	Row  int
}

// TimetableItem is an event in the grid of its day.
type TimetableItem struct {
	*Event
	Place string // the place it takes place at (empty: none given)
	// Wide: nothing else runs at its time, so it takes the width of all places (a keynote, a break)
	Wide bool
	// the lines of the grid it lies between: from its start to its end (to the next time without an end, to the
	// last time of the day when it lasts into the next), and its place or all of them
	Row, RowEnd       int
	Column, ColumnEnd int
}

// Grid lines: the first column holds the times, the first row the names of the places.
const (
	firstTimeRow     = 2
	firstPlaceColumn = 2
	maxAllDayDays    = 31 // an event of the whole day is shown on at most so many days
)

// Timetable returns the events of a folder as a timetable, for the program of a conference or a festival:
//
//	{{ $t := .Env.Timetable (dict "source" "/program" "places" .Model.Fields.rooms) }}
//	{{ range $t.Days }}{{ range .Items }}
//	  <a style="grid-row:{{.Row}}/{{.RowEnd}};grid-column:{{.Column}}/{{.ColumnEnd}}">…</a>
//	{{ end }}{{ end }}
//
// options: source (content path, default "/"; subfolders count), type ("event"), place_field (the field that names
// the place, "location"), places (the order of the columns: a list, or a text with one place per line; places not
// named follow by their first event), start_field ("start"), end_field ("end"), from and to (the first and the last
// day of the dates of recurring events it shows, 2027-06-01, both included). An event belongs to the day it starts
// on. Events that run at the same time need a place each: one without a place gets a column without a name. Events of
// the whole day are listed apart, on each day they last. A recurring event (see model.Repeat) is in it with each of
// its dates, as in Events: from its first one (or from), up to a year ahead (or to), at most maxSeriesDates; a date a
// change cancelled stays in it, marked (see DateNote). The page is cached only until the next start or end of an
// event, as with Events, so a template can mark what is running (.State).
func (e *Env) Timetable(opts map[string]any) (*Timetable, error) {
	source := optText(opts, "source", "/")
	typ := optText(opts, "type", "event")
	placeField := optText(opts, "place_field", "location")
	startField, endField := optText(opts, "start_field", "start"), optText(opts, "end_field", "end")
	order := placeNames(opts["places"])
	from, to := EventFilter{From: optDay(opts, "from"), To: optDay(opts, "to")}.period(e.Site.Location())

	models, err := e.gather(source, e.collectFolder)
	if err != nil {
		return nil, err
	}
	timetable := &Timetable{}
	days := map[string]*TimetableDay{}
	dayOf := func(t time.Time) *TimetableDay {
		year, month, date := t.In(e.Site.Location()).Date()
		key := fmt.Sprintf("%04d-%02d-%02d", year, month, date)
		if days[key] == nil {
			days[key] = &TimetableDay{Date: time.Date(year, month, date, 0, 0, 0, 0, e.Site.Location())}
		}
		return days[key]
	}
	for _, pageModel := range models {
		if pageModel.Type != typ {
			continue
		}
		event, ok := e.eventOf(pageModel, startField, endField)
		if !ok {
			timetable.Skipped++
			continue
		}
		dates := []*Event{event}
		if event.Rule != nil {
			dates = e.seriesDates(event, "all", from, to, e.clock(), startField, endField)
		}
		for _, date := range dates {
			if date.AllDay {
				day := dayOf(date.Start).Date
				for n := 0; !day.After(date.End) && n < maxAllDayDays; n++ {
					dayOf(day).AllDay = append(dayOf(day).AllDay, date)
					day = day.AddDate(0, 0, 1)
				}
				continue
			}
			place := ""
			if value, ok := date.Model.Fields[placeField].(string); ok {
				place = strings.TrimSpace(value)
			}
			dayOf(date.Start).Items = append(dayOf(date.Start).Items, &TimetableItem{Event: date, Place: place})
		}
	}
	for _, day := range days {
		day.layout(order)
		timetable.Days = append(timetable.Days, day)
	}
	sort.Slice(timetable.Days, func(i, j int) bool { return timetable.Days[i].Date.Before(timetable.Days[j].Date) })
	return timetable, nil
}

// optDay is an option that names a day (2027-06-01, or a date of a field), as written; "" where it names none.
func optDay(opts map[string]any, key string) string {
	if day, ok := opts[key].(time.Time); ok {
		return day.Format(time.DateOnly)
	}
	return filterDay(optText(opts, key, ""))
}

// placeNames reads the order of the places: a list, or a text with one place per line.
func placeNames(value any) []string {
	var names []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			names = append(names, s)
		}
	}
	switch value := value.(type) {
	case string:
		for _, line := range strings.Split(value, "\n") {
			add(line)
		}
	case []any:
		for _, item := range value {
			if s, ok := item.(string); ok {
				add(s)
			}
		}
	case []string:
		for _, s := range value {
			add(s)
		}
	}
	return names
}

// layout gives the events of a day their rows and columns.
func (d *TimetableDay) layout(order []string) {
	d.rows()
	d.widen()
	sort.SliceStable(d.Items, func(i, j int) bool {
		a, b := d.Items[i], d.Items[j]
		if !a.Start.Equal(b.Start) {
			return a.Start.Before(b.Start)
		}
		return a.Model.Title < b.Model.Title
	})
	d.columns(order)
	sort.SliceStable(d.Items, func(i, j int) bool {
		a, b := d.Items[i], d.Items[j]
		if a.Row != b.Row {
			return a.Row < b.Row
		}
		return a.Column < b.Column
	})
}

// endsHere says whether an event ends at a time of its day, after its start: a row of the grid ends there.
func (d *TimetableDay) endsHere(item *TimetableItem) bool {
	return item.EndSet && !item.EndDateOnly && item.End.After(item.Start) && item.End.Before(d.Date.AddDate(0, 0, 1))
}

// rows makes the times of the day its rows and gives every event the rows from its start to its end.
func (d *TimetableDay) rows() {
	seen := map[int64]bool{}
	var times []time.Time
	for _, item := range d.Items {
		for _, t := range []time.Time{item.Start, item.End} {
			if (t.Equal(item.Start) || d.endsHere(item)) && !seen[t.Unix()] {
				seen[t.Unix()] = true
				times = append(times, t)
			}
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	row := map[int64]int{}
	for i, t := range times {
		row[t.Unix()] = firstTimeRow + i
		d.Times = append(d.Times, TimetableTime{Time: t, Row: firstTimeRow + i})
	}
	lastRow := firstTimeRow + len(times) - 1
	for _, item := range d.Items {
		item.Row = row[item.Start.Unix()]
		switch {
		case d.endsHere(item):
			item.RowEnd = row[item.End.Unix()]
		case item.EndSet && item.End.After(item.Start): // into the next day, or until the end of this one
			item.RowEnd = max(lastRow, item.Row+1)
		default: // no end: until the next time
			item.RowEnd = item.Row + 1
		}
	}
}

// widen marks what runs alone: it takes the whole width.
func (d *TimetableDay) widen() {
	for _, item := range d.Items {
		item.Wide = true
		for _, other := range d.Items {
			if other != item && item.Row < other.RowEnd && other.Row < item.RowEnd {
				item.Wide = false
				break
			}
		}
	}
}

// columns makes the places of the events that do not run alone the columns of the day, in the order asked for, then
// by their first event, and the column of events without a place last; and gives every event its column.
func (d *TimetableDay) columns(order []string) {
	used := map[string]bool{}
	var byFirst []string
	for _, item := range d.Items {
		if !item.Wide && !used[item.Place] {
			used[item.Place] = true
			byFirst = append(byFirst, item.Place)
		}
	}
	var places []string
	for _, name := range order {
		if used[name] {
			places = append(places, name)
			delete(used, name)
		}
	}
	for _, name := range byFirst {
		if name != "" && used[name] {
			places = append(places, name)
		}
	}
	if used[""] {
		places = append(places, "")
	}
	column := map[string]int{}
	for i, name := range places {
		column[name] = firstPlaceColumn + i
		d.Places = append(d.Places, TimetablePlace{Name: name, Column: firstPlaceColumn + i})
	}
	for _, item := range d.Items {
		if item.Wide {
			item.Column, item.ColumnEnd = firstPlaceColumn, firstPlaceColumn+max(len(places), 1)
		} else {
			item.Column = column[item.Place]
			item.ColumnEnd = item.Column + 1
		}
	}
}
