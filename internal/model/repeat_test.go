package model

import (
	"strings"
	"testing"
	"time"
)

func rule(t *testing.T, value map[string]any) *Repeat {
	t.Helper()
	r, err := ParseRepeat(value)
	if err != nil || r == nil {
		t.Fatalf("ParseRepeat(%v) = %v, %v", value, r, err)
	}
	return r
}

func span(t *testing.T, start, end any) Span {
	t.Helper()
	sp, ok := EventSpan(map[string]any{"start": start, "end": end}, "start", "end", berlin)
	if !ok {
		t.Fatalf("no span for %v", start)
	}
	return sp
}

// days writes the starts of spans as the clock of Berlin shows them.
func days(spans []Span) string {
	var out []string
	for _, sp := range spans {
		out = append(out, sp.Start.In(berlin).Format("2006-01-02 15:04 Mon"))
	}
	return strings.Join(out, ", ")
}

func TestParseRepeat(t *testing.T) {
	for _, value := range []any{nil, "", map[string]any{}} {
		if r, err := ParseRepeat(value); r != nil || err != nil {
			t.Errorf("ParseRepeat(%v) = %v, %v; want no rule", value, r, err)
		}
	}
	series := rule(t, map[string]any{
		"every": "Week", "interval": 2, "days": []any{"th", "TU", "tu"}, "until": "2027-06-30",
		"except": []any{"2026-12-29", time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)},
	})
	if series.Every != "week" || series.Interval != 2 || len(series.Days) != 2 || series.Days[0] != time.Tuesday ||
		series.Until.Format("2006-01-02") != "2027-06-30" || len(series.Except) != 2 || series.Except[0].Day() != 24 {
		t.Errorf("rule = %+v", series)
	}
	if m := rule(t, map[string]any{"every": "month"}); m.Monthly != "date" || m.Interval != 1 {
		t.Errorf("monthly default = %+v", m)
	}
	for _, bad := range []map[string]any{
		{"every": "hour"},
		{"interval": 2},
		{"every": "day", "interval": 0},
		{"every": "day", "interval": 1.5},
		{"every": "day", "count": 1001},
		{"every": "day", "days": []any{"mo"}},
		{"every": "week", "days": []any{"monday"}},
		{"every": "week", "monthly": "last"},
		{"every": "month", "monthly": "first"},
		{"every": "day", "until": "next year"},
		{"every": "day", "until": "2027-01-01", "count": 3},
		{"every": "day", "except": "2026-12-24"},
		{"every": "day", "weekly": true},
		{"every": "day", "changes": map[string]any{"date": "2026-12-24", "cancelled": true}},
		{"every": "day", "changes": []any{map[string]any{"date": "2026-12-24"}}},
		{"every": "day", "changes": []any{map[string]any{"cancelled": true}}},
		{"every": "day", "changes": []any{map[string]any{"date": "2026-12-24", "cancelled": true, "to": "2026-12-25"}}},
		{"every": "day", "changes": []any{map[string]any{"date": "2026-12-24", "cancelled": "yes"}}},
		{"every": "day", "changes": []any{map[string]any{"date": "2026-12-24", "to": "soon"}}},
		{"every": "day", "changes": []any{map[string]any{"date": "2026-12-24", "moved": "2026-12-25"}}},
		{"every": "day", "changes": []any{"2026-12-24"}},
		{"every": "day", "changes": []any{
			map[string]any{"date": "2026-12-24", "cancelled": true}, map[string]any{"date": "2026-12-24", "to": "2026-12-25"},
		}},
	} {
		if _, err := ParseRepeat(bad); err == nil {
			t.Errorf("ParseRepeat(%v): no error", bad)
		}
	}
	if _, err := ParseRepeat("every week"); err == nil {
		t.Error("a text is no rule")
	}
}

func TestRepeatCheck(t *testing.T) {
	first := span(t, "2026-11-03T19:00", nil) // the first Tuesday of November
	if err := rule(t, map[string]any{"every": "day", "until": "2026-11-02"}).Check(first, berlin); err == nil {
		t.Error("until before the start")
	}
	if err := rule(t, map[string]any{"every": "month", "monthly": "last"}).Check(first, berlin); err == nil {
		t.Error("the first Tuesday is not the last one")
	}
	last := span(t, "2026-11-24T19:00", nil)
	if err := rule(t, map[string]any{"every": "month", "monthly": "last"}).Check(last, berlin); err != nil {
		t.Errorf("the last Tuesday: %v", err)
	}
	// a change names a date of the series: not another day, not one left out, not one after the last
	for day, want := range map[string]bool{
		"2026-12-01": true, "2026-12-02": false, "2026-12-08": false, "2027-01-05": true, "2027-02-02": false,
	} {
		monthly := rule(t, map[string]any{
			"every": "month", "monthly": "weekday", "count": 3, "except": []any{"2026-12-08"},
			"changes": []any{map[string]any{"date": day, "cancelled": true}},
		})
		if err := monthly.Check(first, berlin); (err == nil) != want {
			t.Errorf("a change of %s: %v", day, err)
		}
	}
}

// A change cancels a date, which stays in the series, or moves it to another day or time, as long as the others; the
// moved one is found wherever it lies, and counts where it was.
func TestRepeatChanges(t *testing.T) {
	first := span(t, "2026-10-03T10:00", "2026-10-03T13:00") // the first Saturday of the month
	series := rule(t, map[string]any{
		"every": "month", "monthly": "weekday", "except": []any{"2027-01-02"},
		"changes": []any{
			map[string]any{"date": "2027-02-06", "cancelled": true},
			map[string]any{"date": "2027-04-03", "to": "2027-04-10"},
			map[string]any{"date": "2027-05-01", "to": "2027-05-01T15:00"},
			map[string]any{"date": "2027-06-05", "to": time.Date(2026, 12, 19, 18, 0, 0, 0, berlin)},
			map[string]any{"date": "2027-07-03", "to": "2027-07-03T10:00"}, // no move at all
			map[string]any{"date": "2027-08-01", "cancelled": true},        // a Sunday: no date of the series
		},
	})
	at := func(day string) time.Time {
		t.Helper()
		parsed, _, ok := ParseTime(day, berlin)
		if !ok {
			t.Fatal(day)
		}
		return parsed
	}
	spans := series.Spans(first, berlin, at("2026-12-01"), at("2027-08-01"), 0)
	if got, want := days(spans), "2026-12-05 10:00 Sat, 2026-12-19 18:00 Sat, 2027-02-06 10:00 Sat, "+
		"2027-03-06 10:00 Sat, 2027-04-10 10:00 Sat, 2027-05-01 15:00 Sat, 2027-07-03 10:00 Sat"; got != want {
		t.Fatalf("spans\n%s\nwant\n%s", got, want)
	}
	for i, want := range []string{"", "2027-06-05 10:00", "", "", "2027-04-03 10:00", "2027-05-01 10:00", ""} {
		got := ""
		if !spans[i].Was.IsZero() {
			got = spans[i].Was.In(berlin).Format("2006-01-02 15:04")
		}
		if got != want || spans[i].Cancelled != (i == 2) {
			t.Errorf("%d: was %q, cancelled %v", i, got, spans[i].Cancelled)
		}
		if length := spans[i].End.Sub(spans[i].Start); length != 3*time.Hour {
			t.Errorf("%d lasts %s", i, length)
		}
	}
	if got := days(series.Spans(first, berlin, at("2026-12-10"), at("2027-01-01"), 0)); got != "2026-12-19 18:00 Sat" {
		t.Errorf("a date moved into the window: %s", got)
	}
	if got := days(series.Spans(first, berlin, at("2026-12-01"), time.Time{}, 2)); got !=
		"2026-12-05 10:00 Sat, 2026-12-19 18:00 Sat" {
		t.Errorf("the first two: %s", got)
	}

	// a cancelled date counts; the last one moved is the last
	counted := rule(t, map[string]any{
		"every": "month", "monthly": "weekday", "count": 3,
		"changes": []any{
			map[string]any{"date": "2026-11-07", "cancelled": true},
			map[string]any{"date": "2026-12-05", "to": "2027-01-09"},
		},
	})
	if got := days(counted.Spans(first, berlin, time.Time{}, time.Time{}, 0)); got !=
		"2026-10-03 10:00 Sat, 2026-11-07 10:00 Sat, 2027-01-09 10:00 Sat" {
		t.Errorf("counted: %s", got)
	}
	if last, ok := counted.Last(first, berlin); !ok || !last.Start.Equal(at("2027-01-09T10:00")) {
		t.Errorf("the last: %v, %v", last.Start, ok)
	}
}

func TestRepeatSpans(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rule  map[string]any
		start any
		want  string
	}{
		{
			"every week at the same time across the change of the clocks",
			map[string]any{"every": "week", "count": 3},
			"2026-10-20T19:00",
			"2026-10-20 19:00 Tue, 2026-10-27 19:00 Tue, 2026-11-03 19:00 Tue",
		},
		{
			"every second week on two days; the weekday of the start is always one",
			map[string]any{"every": "week", "interval": 2, "days": []any{"th"}, "count": 5},
			"2026-11-03T19:00",
			"2026-11-03 19:00 Tue, 2026-11-05 19:00 Thu, 2026-11-17 19:00 Tue, 2026-11-19 19:00 Thu, " +
				"2026-12-01 19:00 Tue",
		},
		{
			"a weekday before the start in its first week is left out",
			map[string]any{"every": "week", "days": []any{"mo", "we"}, "count": 3},
			"2026-11-04",
			"2026-11-04 00:00 Wed, 2026-11-09 00:00 Mon, 2026-11-11 00:00 Wed",
		},
		{
			"the 31st of the month skips the months without one",
			map[string]any{"every": "month", "count": 3},
			"2027-01-31T10:00",
			"2027-01-31 10:00 Sun, 2027-03-31 10:00 Wed, 2027-05-31 10:00 Mon",
		},
		{
			"the second Tuesday of every month",
			map[string]any{"every": "month", "monthly": "weekday", "until": "2027-02-28"},
			"2026-11-10T18:30",
			"2026-11-10 18:30 Tue, 2026-12-08 18:30 Tue, 2027-01-12 18:30 Tue, 2027-02-09 18:30 Tue",
		},
		{
			"the last Friday of every third month",
			map[string]any{"every": "month", "monthly": "last", "interval": 3, "count": 3},
			"2026-10-30T20:00",
			"2026-10-30 20:00 Fri, 2027-01-29 20:00 Fri, 2027-04-30 20:00 Fri",
		},
		{
			"the 29th of February only in leap years",
			map[string]any{"every": "year", "count": 2},
			"2028-02-29",
			"2028-02-29 00:00 Tue, 2032-02-29 00:00 Sun",
		},
		{
			"days left out still count",
			map[string]any{"every": "day", "count": 4, "except": []any{"2026-12-25", "2026-12-26"}},
			"2026-12-24T18:00",
			"2026-12-24 18:00 Thu, 2026-12-27 18:00 Sun",
		},
		{
			"until is the last day it may take place on",
			map[string]any{"every": "day", "interval": 3, "until": "2026-12-07"},
			"2026-12-01T09:00",
			"2026-12-01 09:00 Tue, 2026-12-04 09:00 Fri, 2026-12-07 09:00 Mon",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := days(rule(t, tc.rule).Spans(span(t, tc.start, nil), berlin, time.Time{}, time.Time{}, 0))
			if got != tc.want {
				t.Errorf("\ngot  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestRepeatSpansKeepLengthAndWindow(t *testing.T) {
	weekly := rule(t, map[string]any{"every": "week"})
	first := span(t, "2026-10-20T22:00", "2026-10-21T01:30") // over midnight
	spans := weekly.Spans(first, berlin, time.Date(2026, 11, 4, 0, 0, 0, 0, berlin),
		time.Date(2026, 11, 18, 0, 0, 0, 0, berlin), 0)
	// the one of 3 November still runs at the start of the window, at 1:30 on the 4th
	if got := days(spans); got != "2026-11-03 22:00 Tue, 2026-11-10 22:00 Tue, 2026-11-17 22:00 Tue" {
		t.Fatalf("window: %s", got)
	}
	if got := spans[1].End.In(berlin).Format("2006-01-02 15:04"); got != "2026-11-11 01:30" || !spans[0].EndSet {
		t.Errorf("end = %s", got)
	}
	if over := weekly.Spans(first, berlin, time.Date(2026, 10, 28, 1, 31, 0, 0, berlin), time.Time{}, 1); days(over) !=
		"2026-11-03 22:00 Tue" {
		t.Errorf("after the end: %s", days(over))
	}
	// all day over two days
	multi := weekly.Spans(span(t, "2026-11-07", "2026-11-08"), berlin, time.Time{}, time.Time{}, 2)
	if got := multi[1].End.In(berlin).Format("2006-01-02 15:04"); got != "2026-11-15 23:59" || !multi[1].AllDay {
		t.Errorf("all day: %s %+v", got, multi[1])
	}
}

// Walking forward to a window far from the start finds what walking from the start finds.
func TestRepeatSkipFindsTheSameDates(t *testing.T) {
	from := time.Date(2031, 5, 17, 12, 0, 0, 0, berlin)
	to := from.AddDate(0, 3, 0)
	for _, value := range []map[string]any{
		{"every": "day", "interval": 3},
		{"every": "week", "interval": 2, "days": []any{"mo", "fr"}},
		{"every": "month", "monthly": "weekday", "interval": 5},
		{"every": "month", "monthly": "last"},
		{"every": "year", "interval": 2},
	} {
		series := rule(t, value)
		first := span(t, "2026-10-30T20:00", "2026-11-02T08:00")
		var walked []Span
		for _, sp := range series.Spans(first, berlin, time.Time{}, to, 0) {
			if !sp.End.Before(from) {
				walked = append(walked, sp)
			}
		}
		if got, want := days(series.Spans(first, berlin, from, to, 0)), days(walked); got != want {
			t.Errorf("%v:\nskipped %s\nwalked  %s", value, got, want)
		}
	}
}

func TestRepeatLast(t *testing.T) {
	first := span(t, "2026-11-03T19:00", nil)
	if _, ok := rule(t, map[string]any{"every": "week"}).Last(first, berlin); ok {
		t.Error("a series without an end has no last date")
	}
	for _, tc := range []struct {
		rule map[string]any
		want string
	}{
		{map[string]any{"every": "week", "count": 3}, "2026-11-17 19:00 Tue"},
		{map[string]any{"every": "week", "interval": 4, "until": "2027-01-25"}, "2026-12-29 19:00 Tue"},
		{
			map[string]any{"every": "week", "until": "2026-11-30", "except": []any{"2026-11-24", "2026-11-17"}},
			"2026-11-10 19:00 Tue",
		},
	} {
		last, ok := rule(t, tc.rule).Last(first, berlin)
		if got := days([]Span{last}); !ok || got != tc.want {
			t.Errorf("%v: last %s, want %s", tc.rule, got, tc.want)
		}
	}
}
