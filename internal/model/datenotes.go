package model

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// DateNotesField is the field of an event that holds notes on single dates of its series (see ParseDateNotes): "The
// hall is being renovated" beside a moved date, "With sign language interpretation" beside another. Unlike the rule
// (RepeatField), which its translations share, they are words: every language has notes of its own.
const DateNotesField = "date_notes"

// The bounds of the notes of a series.
const (
	MaxDateNotes = 500 // the most notes
	MaxDateNote  = 300 // the longest note, in characters
)

// ParseDateNotes reads the notes on single dates of a series, as its field date_notes holds them: a map from the date
// of the series a note belongs to (the day the rule gives it, also where a change moved it) to a short text. Empty
// texts are none; nothing at all is no notes.
//
//	date_notes:
//	  2027-03-06: The hall is being renovated.
//	  2027-04-03: With sign language interpretation.
func ParseDateNotes(value any) (map[time.Time]string, error) {
	if value == nil || value == "" {
		return nil, nil
	}
	entries, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("must be notes by date, like 2027-03-06: The hall is being renovated")
	}
	if len(entries) > MaxDateNotes {
		return nil, fmt.Errorf("must not be more than %d notes", MaxDateNotes)
	}
	notes := make(map[time.Time]string, len(entries))
	for key, raw := range entries {
		day, ok := parseDay(key)
		if !ok {
			return nil, fmt.Errorf("%q is no date like 2027-03-06", key)
		}
		text, ok := raw.(string)
		if !ok && raw != nil {
			return nil, fmt.Errorf("the note of %s must be a text", day.Format(time.DateOnly))
		}
		if text = strings.TrimSpace(text); utf8.RuneCountInString(text) > MaxDateNote {
			return nil, fmt.Errorf("the note of %s must not be longer than %d characters", day.Format(time.DateOnly),
				MaxDateNote)
		}
		if text != "" {
			notes[day] = text
		}
	}
	return notes, nil
}

// NotedDays are the days of notes (see ParseDateNotes), in order.
func NotedDays(notes map[time.Time]string) []time.Time {
	days := make([]time.Time, 0, len(notes))
	for day := range notes {
		days = append(days, day)
	}
	slices.SortFunc(days, time.Time.Compare)
	return days
}

// SeriesDay is the date of the series a date of it belongs to, as notes and changes name it (midnight UTC): the day
// the rule gives it, where it was before a change moved it. loc is the time zone of the site.
func SeriesDay(date Span, loc *time.Location) time.Time {
	at := date.Start
	if !date.Was.IsZero() {
		at = date.Was
	}
	if loc != nil {
		at = at.In(loc)
	}
	return civil(at)
}
