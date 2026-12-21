package model

import (
	"testing"
	"time"
)

var berlin = mustLoc("Europe/Berlin")

func mustLoc(n string) *time.Location {
	l, err := time.LoadLocation(n)
	if err != nil {
		panic(err)
	}
	return l
}

func TestParseTime(t *testing.T) {
	for _, tc := range []struct {
		in       any
		want     string // in UTC, RFC3339
		dateOnly bool
	}{
		// without offset: the time zone of the site (summer time, +02:00)
		{"2026-10-24T20:00", "2026-10-24T18:00:00Z", false},
		{"2026-10-24 20:00", "2026-10-24T18:00:00Z", false},    // a space instead of T
		{"2026-10-24T20:00:30", "2026-10-24T18:00:30Z", false}, // with seconds
		{"2026-12-24T20:00", "2026-12-24T19:00:00Z", false},    // Winterzeit (+01:00)
		// with an offset it applies exactly
		{"2026-10-24T20:00:00+09:00", "2026-10-24T11:00:00Z", false},
		{"2026-10-24T20:00:00Z", "2026-10-24T20:00:00Z", false}, // UTC
		// date only: midnight in the zone of the site
		{"2026-10-24", "2026-10-23T22:00:00Z", true},
		{"  2026-10-24T20:00  ", "2026-10-24T18:00:00Z", false},                         // whitespace is tolerated
		{time.Date(2026, 10, 24, 18, 0, 0, 0, time.UTC), "2026-10-24T18:00:00Z", false}, // already a time value
	} {
		got, dateOnly, ok := ParseTime(tc.in, berlin)
		if !ok || got.UTC().Format(time.RFC3339) != tc.want || dateOnly != tc.dateOnly {
			t.Errorf("ParseTime(%v) = %v dateOnly=%v ok=%v, want %s dateOnly=%v", tc.in, got.UTC(), dateOnly, ok, tc.want, tc.dateOnly)
		}
		if got.Location() != berlin && !tc.dateOnly {
			t.Errorf("%v: the result is in the site's zone, got %v", tc.in, got.Location())
		}
	}
	for _, bad := range []any{"", "   ", "bald", "24.10.2026", "2026-13-01", "2026-10-24T25:00", "2026-10-32", 20261024, nil, true, 3.5} {
		if _, _, ok := ParseTime(bad, berlin); ok {
			t.Errorf("%#v must not parse", bad)
		}
	}
	// Without a zone, UTC applies.
	if got, _, _ := ParseTime("2026-10-24T20:00", nil); got.UTC().Format(time.RFC3339) != "2026-10-24T20:00:00Z" {
		t.Errorf("default zone is UTC: %v", got)
	}
	// Summer-time jump: 02:30 on 29.03.2026 does not exist, the value is shifted but stays valid.
	if _, _, ok := ParseTime("2026-03-29T02:30", berlin); !ok {
		t.Error("a nonexistent local time must still parse")
	}
}

// A field "time" holds a time of day: hours and minutes of 24 hours, with two digits each.
func TestParseClock(t *testing.T) {
	for in, want := range map[string]string{"19:30": "19:30", "00:00": "00:00", "23:59": "23:59", " 09:05 ": "09:05"} {
		if got, ok := ParseClock(in); !ok || got.Format("15:04") != want {
			t.Errorf("ParseClock(%q) = %v %v, want %s", in, got, ok, want)
		}
	}
	for _, bad := range []any{"", "9:30", "24:00", "19:60", "19.30", "19:30:00", "7:30 pm", 1930, nil} {
		if _, ok := ParseClock(bad); ok {
			t.Errorf("%#v must not parse", bad)
		}
	}
}

func TestEventSpan(t *testing.T) {
	at := func(s string) time.Time { v, _, _ := ParseTime(s, berlin); return v }
	endOfDay := func(s string) time.Time { return at(s).AddDate(0, 0, 1).Add(-time.Nanosecond) }
	for name, tc := range map[string]struct {
		fields     map[string]any
		start, end time.Time
		allDay     bool
		ok         bool
	}{
		"start and end":            {map[string]any{"start": "2026-10-24T20:00", "end": "2026-10-24T23:00"}, at("2026-10-24T20:00"), at("2026-10-24T23:00"), false, true},
		"no end: until end of day": {map[string]any{"start": "2026-10-24T20:00"}, at("2026-10-24T20:00"), endOfDay("2026-10-24"), false, true},
		"empty end counts as none": {map[string]any{"start": "2026-10-24T20:00", "end": ""}, at("2026-10-24T20:00"), endOfDay("2026-10-24"), false, true},
		"all day":                  {map[string]any{"start": "2026-10-24"}, at("2026-10-24"), endOfDay("2026-10-24"), true, true},
		"multi day, dates only":    {map[string]any{"start": "2026-10-24", "end": "2026-10-26"}, at("2026-10-24"), endOfDay("2026-10-26"), true, true},
		"over midnight":            {map[string]any{"start": "2026-10-24T22:00", "end": "2026-10-25T02:00"}, at("2026-10-24T22:00"), at("2026-10-25T02:00"), false, true},
		"end before start":         {map[string]any{"start": "2026-10-24T20:00", "end": "2026-10-24T18:00"}, at("2026-10-24T20:00"), at("2026-10-24T20:00"), false, true},
		"garbage end is ignored":   {map[string]any{"start": "2026-10-24T20:00", "end": "later"}, at("2026-10-24T20:00"), endOfDay("2026-10-24"), false, true},
		"no start":                 {map[string]any{"end": "2026-10-24T20:00"}, time.Time{}, time.Time{}, false, false},
		"invalid start":            {map[string]any{"start": "bald"}, time.Time{}, time.Time{}, false, false},
		"nil fields":               {nil, time.Time{}, time.Time{}, false, false},
	} {
		sp, ok := EventSpan(tc.fields, "start", "end", berlin)
		if ok != tc.ok || (ok && (!sp.Start.Equal(tc.start) || !sp.End.Equal(tc.end) || sp.AllDay != tc.allDay)) {
			t.Errorf("%s: got %+v ok=%v, want %v..%v allDay=%v ok=%v", name, sp, ok, tc.start, tc.end, tc.allDay, tc.ok)
		}
	}
	// Custom field names for other types.
	if sp, ok := EventSpan(map[string]any{"from": "2026-10-24T20:00", "to": "2026-10-24T21:00"}, "from", "to", berlin); !ok || sp.End.Sub(sp.Start) != time.Hour {
		t.Errorf("custom field names: %+v %v", sp, ok)
	}
}
