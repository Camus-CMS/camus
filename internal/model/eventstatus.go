package model

import (
	"strings"
	"time"
)

// What became of an event, as its editors say it: it takes place as planned, it is cancelled, or it is postponed and
// its new date is still to come (EventStatus); where it moved to another date, the start it had before (MovedFrom);
// and a short note beside its date (DateNote), such as why, or that the tickets stay valid. A recurring event changes
// single dates in its rule instead (see RepeatChange, ParseDateNotes); its status concerns every date.

const (
	// StatusField is the field of an event that says what became of it (see EventStatus). Its translations share it.
	StatusField = "status"
	// MovedFromField is the field of an event that does not recur with the start it had before it moved to the one
	// in its field start (see MovedFrom). Its translations share it.
	MovedFromField = "moved_from"
	// DateNoteField is the field of an event that does not recur with a short note beside its date (see DateNote), at
	// most MaxDateNote characters. Every language has its own.
	DateNoteField = "date_note"
)

// The states of an event besides the one in which it takes place (see EventStatus).
const (
	StatusCancelled = "cancelled" // it does not take place
	StatusPostponed = "postponed" // it does not take place at its date, and the new one is still to come
)

// EventStatus is what became of an event, as its field status says: StatusCancelled, StatusPostponed, or "" for one
// that takes place (any other value too, which the check of the schema reports).
func EventStatus(fields map[string]any) string {
	switch value, _ := fields[StatusField].(string); value {
	case StatusCancelled, StatusPostponed:
		return value
	}
	return ""
}

// MovedFrom is the start an event had before it moved to the one in its field start (its field moved_from), in loc
// where it is written without an offset; a date alone is the start of its day. Only of an event that takes place and
// does not recur, as the form shows the field: a cancelled or postponed one says that instead, and a recurring one
// moves single dates in its rule. False for any other, for a value that cannot be read, and for the start itself.
func MovedFrom(fields map[string]any, loc *time.Location) (time.Time, bool) {
	if EventStatus(fields) != "" || recurs(fields) {
		return time.Time{}, false
	}
	was, _, ok := ParseTime(fields[MovedFromField], loc)
	if !ok {
		return time.Time{}, false
	}
	if start, _, hasStart := ParseTime(fields["start"], loc); hasStart && start.Equal(was) {
		return time.Time{}, false
	}
	return was, true
}

// DateNote is the note beside the date of an event that does not recur (its field date_note), without the spaces
// around it; "" for none, and for a recurring event, whose notes are per date (see ParseDateNotes).
func DateNote(fields map[string]any) string {
	if recurs(fields) {
		return ""
	}
	note, _ := fields[DateNoteField].(string)
	return strings.TrimSpace(note)
}

// recurs says whether the fields of an event have a rule by which it recurs, even one that cannot be read (the form
// shows the fields of a series then, and the check of the schema reports the rule).
func recurs(fields map[string]any) bool {
	rule, err := ParseRepeat(fields[RepeatField])
	return rule != nil || err != nil
}
