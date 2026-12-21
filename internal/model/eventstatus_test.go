package model

import (
	"testing"
	"time"
)

// The status of an event is cancelled, postponed or none; the start it moved from counts only for an event that takes
// place and does not recur, and only where it is another than the start; the note on the date is of an event that does
// not recur.
func TestTheStatusOfAnEvent(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		fields map[string]any
		want   string
	}{
		{map[string]any{StatusField: "cancelled"}, StatusCancelled},
		{map[string]any{StatusField: "postponed"}, StatusPostponed},
		{map[string]any{StatusField: "moved"}, ""},
		{map[string]any{StatusField: true}, ""},
		{map[string]any{}, ""},
	} {
		if got := EventStatus(tc.fields); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.fields, got, tc.want)
		}
	}

	moved := map[string]any{"start": "2026-12-10T19:00", MovedFromField: "2026-12-03T19:00", DateNoteField: " Valid. "}
	if was, ok := MovedFrom(moved, berlin); !ok || !was.Equal(time.Date(2026, 12, 3, 19, 0, 0, 0, berlin)) {
		t.Errorf("moved from %v %v", was, ok)
	}
	if note := DateNote(moved); note != "Valid." {
		t.Errorf("note %q", note)
	}
	weekly := map[string]any{"every": "week"}
	for name, fields := range map[string]map[string]any{
		"cancelled":  {MovedFromField: "2026-12-03T19:00", StatusField: "cancelled"},
		"recurring":  {MovedFromField: "2026-12-03", RepeatField: weekly},
		"bad rule":   {MovedFromField: "2026-12-03", RepeatField: "weekly"},
		"the start":  {MovedFromField: "2026-12-10T19:00"},
		"no time":    {MovedFromField: "soon"},
		"none given": {},
	} {
		fields["start"] = "2026-12-10T19:00"
		if was, ok := MovedFrom(fields, berlin); ok {
			t.Errorf("%s: moved from %v", name, was)
		}
	}
	if note := DateNote(map[string]any{DateNoteField: "x", RepeatField: map[string]any{"every": "day"}}); note != "" {
		t.Errorf("a recurring event has notes per date, not %q", note)
	}
}
