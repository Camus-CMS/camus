package model

import (
	"regexp"
	"strings"
	"time"
)

// Times in models: a field is a string or (depending on the YAML notation) a time value. Allowed are
//
//	2026-10-24T20:00:00+02:00   with an offset: applies exactly as written
//	2026-10-24T20:00            without offset: applies in the time zone of the site
//	2026-10-24 20:00            as above, with a space instead of T
//	2026-10-24                  a date only (all day)
var (
	layoutsWithZone = []string{
		time.RFC3339,
		"2006-01-02T15:04Z07:00",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02 15:04Z07:00",
	}
	layoutsLocal = []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"}
)

// ParseTime reads a point in time. dateOnly reports that only a date was given (all day).
// loc is the time zone for values without an offset (nil = UTC).
func ParseTime(value any, loc *time.Location) (t time.Time, dateOnly, ok bool) {
	if loc == nil {
		loc = time.UTC
	}
	switch x := value.(type) {
	case time.Time:
		return x.In(loc), false, true
	case string:
		text := strings.TrimSpace(x)
		if text == "" {
			return time.Time{}, false, false
		}
		for _, l := range layoutsWithZone {
			if t, err := time.Parse(l, text); err == nil {
				return t.In(loc), false, true
			}
		}
		for _, l := range layoutsLocal {
			if t, err := time.ParseInLocation(l, text, loc); err == nil {
				return t, false, true
			}
		}
		if t, err := time.ParseInLocation("2006-01-02", text, loc); err == nil {
			return t, true, true
		}
	}
	return time.Time{}, false, false
}

// DateOf is the point in time a page is about: the start of an event (fields.start), else its date (meta.date), read
// as ParseTime reads them in loc; ok is false for a page that has neither.
func (m *Model) DateOf(loc *time.Location) (when time.Time, dateOnly, ok bool) {
	for _, value := range []any{m.Fields["start"], m.Meta["date"]} {
		if when, dateOnly, ok = ParseTime(value, loc); ok {
			return when, dateOnly, true
		}
	}
	return time.Time{}, false, false
}

// clockPattern is a time of day as a field "time" holds it: hours and minutes of 24 hours, both with two digits.
var clockPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// ParseClock reads a time of day ("19:30", a field "time"), as that time on the first of January of the year 1 in UTC:
// the day is none, only the hours and the minutes count.
func ParseClock(value any) (time.Time, bool) {
	text, ok := value.(string)
	if !ok || !clockPattern.MatchString(strings.TrimSpace(text)) {
		return time.Time{}, false
	}
	clock, err := time.Parse("15:04", strings.TrimSpace(text))
	return clock, err == nil
}

// Span is the time range of an event.
type Span struct {
	Start, End time.Time
	AllDay     bool // only a date was given as the start
	// EndSet: a valid end was given explicitly (otherwise End is just "the end of the start day").
	// EndDateOnly: that end consisted of a date only (applies until the end of the day).
	EndSet, EndDateOnly bool
	// Of one date of a series (see Repeat.Spans): Cancelled, it does not take place; Was, where a change moved it, the
	// start the rule gives it (zero otherwise).
	Cancelled bool
	Was       time.Time
}

// EventSpan reads start and end from a model (fields under "fields"). Rules:
//   - without a valid start there is no time range (ok=false)
//   - an end with a date only applies until the end of that day
//   - without an end the event lasts until the end of the start day
//   - if the end is before the start, it is set equal to the start (the schema check reports that)
func EventSpan(fields map[string]any, startField, endField string, loc *time.Location) (Span, bool) {
	if loc == nil {
		loc = time.UTC
	}
	start, dateOnly, ok := ParseTime(fields[startField], loc)
	if !ok {
		return Span{}, false
	}
	sp := Span{Start: start, AllDay: dateOnly}
	if raw, has := fields[endField]; has && raw != nil && raw != "" {
		if end, endDateOnly, ok := ParseTime(raw, loc); ok {
			sp.End, sp.EndSet, sp.EndDateOnly = end, true, endDateOnly
			if endDateOnly {
				sp.End = endOfDay(end)
			}
		}
	}
	if sp.End.IsZero() {
		sp.End = endOfDay(start)
	}
	if sp.End.Before(sp.Start) {
		sp.End = sp.Start
	}
	return sp, true
}

// OfflineField is the field of the metadata of a page that says from when it is off the net: a date with or without a
// time (see ParseTime), as in "meta: {offline_at: 2026-12-24T18:00}". From that moment the live server no longer shows
// the page, without a publish (see pipeline.Offline): its address answers 410 Gone, and no list, link, feed, sitemap or
// search names it. The editorial server still shows it, so that its time can be moved or taken off. A translation
// shares the field with its original.
const OfflineField = "offline_at"

// OfflineAt reads from when a page with these metadata is off the net, in loc where the value has no offset; a date
// alone is the start of its day. False for a page without such a time (or one that cannot be read: the check of the
// schema reports that).
func OfflineAt(meta map[string]any, loc *time.Location) (time.Time, bool) {
	raw, has := meta[OfflineField]
	if !has || raw == nil || raw == "" {
		return time.Time{}, false
	}
	at, _, ok := ParseTime(raw, loc)
	return at, ok
}
