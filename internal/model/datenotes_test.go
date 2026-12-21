package model

import (
	"strings"
	"testing"
	"time"
)

// Notes are read by the date of the series, as YAML writes them; empty ones are none, and a key that is no date, a
// note that is no text or too long is a mistake.
func TestParseDateNotes(t *testing.T) {
	page, err := Parse("/sites/demo/kurs.yaml", []byte("type: event\ntitle: Kurs\nfields:\n  date_notes:\n"+
		"    2027-03-06: The hall is being renovated.\n    \"2027-04-03\": \"  With sign language.  \"\n"+
		"    2027-05-01: \"\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	notes, err := ParseDateNotes(page.Fields[DateNotesField])
	if err != nil {
		t.Fatal(err)
	}
	march, april := time.Date(2027, 3, 6, 0, 0, 0, 0, time.UTC), time.Date(2027, 4, 3, 0, 0, 0, 0, time.UTC)
	if len(notes) != 2 || notes[march] != "The hall is being renovated." || notes[april] != "With sign language." {
		t.Fatalf("notes: %v", notes)
	}
	if got := NotedDays(notes); len(got) != 2 || !got[0].Equal(march) {
		t.Errorf("days: %v", got)
	}
	for _, value := range []any{nil, "", map[string]any{}} {
		if notes, err := ParseDateNotes(value); err != nil || len(notes) != 0 {
			t.Errorf("%#v: %v, %v", value, notes, err)
		}
	}
	for _, bad := range []any{
		"a text",
		[]any{"2027-03-06"},
		map[string]any{"March": "text"},
		map[string]any{"2027-03-06": 3},
		map[string]any{"2027-03-06": strings.Repeat("x", MaxDateNote+1)},
	} {
		if _, err := ParseDateNotes(bad); err == nil {
			t.Errorf("%#v is no notes", bad)
		}
	}
}

// On is the date a series has on a day of it, as a change makes it; NoDate the first day the rule gives none; SeriesDay
// the day a date belongs to, also a moved one.
func TestRepeatOnAndNoDate(t *testing.T) {
	first := span(t, "2026-10-03T10:00", "2026-10-03T13:00") // the first Saturday of the month
	series := rule(t, map[string]any{
		"every": "month", "monthly": "weekday",
		"changes": []any{
			map[string]any{"date": "2027-02-06", "cancelled": true},
			map[string]any{"date": "2027-04-03", "to": "2027-04-10"},
		},
	})
	day := func(s string) time.Time {
		parsed, err := time.Parse(time.DateOnly, s)
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	if date, ok := series.On(first, berlin, day("2027-03-06")); !ok ||
		date.Start.In(berlin).Format("2006-01-02 15:04") != "2027-03-06 10:00" || date.Cancelled {
		t.Errorf("an unchanged date: %v %v", date, ok)
	}
	if date, ok := series.On(first, berlin, day("2027-02-06")); !ok || !date.Cancelled {
		t.Errorf("a cancelled date: %v %v", date, ok)
	}
	moved, ok := series.On(first, berlin, day("2027-04-03"))
	if !ok || moved.Start.In(berlin).Format("2006-01-02") != "2027-04-10" || moved.Was.IsZero() {
		t.Errorf("a moved date: %v %v", moved, ok)
	}
	if got := SeriesDay(moved, berlin); !got.Equal(day("2027-04-03")) {
		t.Errorf("the day of a moved date: %s", got)
	}
	if _, ok := series.On(first, berlin, day("2027-03-07")); ok {
		t.Error("a Sunday is no date of the series")
	}
	if _, ok := series.On(first, berlin, day("2026-09-05")); ok {
		t.Error("a day before the first date is none")
	}
	if missing, ok := series.NoDate(first, berlin, []time.Time{day("2027-03-06"), day("2027-03-13")}); !ok ||
		!missing.Equal(day("2027-03-13")) {
		t.Errorf("no date: %s %v", missing, ok)
	}
	if _, ok := series.NoDate(first, berlin, []time.Time{day("2026-10-03"), day("2027-04-03")}); ok {
		t.Error("both are dates of the series")
	}
}
