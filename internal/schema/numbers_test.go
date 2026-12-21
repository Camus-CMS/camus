package schema

import (
	"fmt"
	"strings"
	"testing"
)

// A range is a number between its bounds, 0 and 100 without them, in its steps, 1 without one; a number keeps to its
// bounds and to a step where it names one, counted from its smallest value.
func TestARangeKeepsToItsBoundsAndItsSteps(t *testing.T) {
	bound := func(n float64) *float64 { return &n }
	plain := FieldDef{Name: "level", Type: "range"}
	stars := FieldDef{Name: "stars", Type: "range", Min: bound(1), Max: bound(5), Step: bound(0.5)}
	tenths := FieldDef{Name: "share", Type: "number", Step: bound(0.1)}
	for _, tc := range []struct {
		field FieldDef
		value any
		want  string
	}{
		{plain, 0, "<nil>"},
		{plain, uint64(100), "<nil>"},
		{plain, 101.0, "must be at most 100"},
		{plain, -1, "must be at least 0"},
		{plain, 2.5, "must be in steps of 1 from 0"},
		{plain, "much", "must be a number"},
		{stars, 1.5, "<nil>"},
		{stars, 4.75, "must be in steps of 0.5 from 1"},
		{stars, 0.5, "must be at least 1"},
		{tenths, 0.3, "<nil>"}, // not exactly 3 × 0.1 in binary, still a step
		{tenths, 0.35, "must be in steps of 0.1 from 0"},
		{FieldDef{Type: "number"}, 2.5, "<nil>"}, // a number without a step has none
	} {
		if got := fmt.Sprint(tc.field.CheckValue(tc.value)); got != tc.want {
			t.Errorf("%s %v: %s, want %s", tc.field.Name, tc.value, got, tc.want)
		}
	}
	if fraction, ok := stars.Fraction(3); !ok || fraction != 0.5 {
		t.Errorf("3 of 1 to 5: %v %v", fraction, ok)
	}
	if fraction, _ := stars.Fraction(9); fraction != 1 {
		t.Errorf("beyond the largest value: %v", fraction)
	}
	if _, ok := tenths.Fraction(0.5); ok {
		t.Error("a number has no fraction")
	}
}

// How a field writes its bounds and its step is checked with its definition; a range and a number can be in an entry,
// and a condition compares a range by more and less.
func TestTheBoundsAndTheStepOfAFieldAreCheckedWithItsDefinition(t *testing.T) {
	for name, tc := range map[string]struct{ yaml, problem string }{
		"a step of a text":    {`{name: x, type: text, step: 1}`, "only a field of type number or range has a step"},
		"a step of nothing":   {`{name: x, type: range, step: 0}`, "step must be more than 0"},
		"bounds reversed":     {`{name: x, type: number, min: 5, max: 3}`, "min is more than max"},
		"a range of one":      {`{name: x, type: range, min: 5, max: 5}`, "a range needs a min below its max"},
		"a range below 0..":   {`{name: x, type: range, max: -1}`, "min is more than max"},
		"a range in an entry": {`{name: x, type: list, fields: [{name: y, type: range, step: -2}]}`, "more than 0"},
	} {
		source, err := ParseSource("extension x", []byte("types:\n  x:\n    title: X\n    fields:\n      - "+tc.yaml+"\n"))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if problems := strings.Join(source.Problems(), "\n"); !strings.Contains(problems, tc.problem) {
			t.Errorf("%s: problems %q, want %q", name, problems, tc.problem)
		}
	}
	source, err := ParseSource("extension x", []byte(`types:
  x:
    title: X
    fields:
      - {name: level, label: Level, type: range, min: 1, max: 5}
      - {name: hard, label: Hard, type: text, when: {level: {more: 3}}}
      - name: rooms
        type: list
        fields: [{name: light, type: range, step: 10}]
`))
	if err != nil {
		t.Fatal(err)
	}
	if problems := NewRegistry(Core(), source).Problems(); len(problems) > 0 {
		t.Errorf("a valid range: %v", problems)
	}
}
