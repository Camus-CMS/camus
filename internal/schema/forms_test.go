package schema

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// A field of a form names another field of the same form by its label, an input or a choice; it shows while that field
// shows and its value meets the condition: one of some values (any value where it names none), none of them, filled in,
// empty, more or less than a number or a date.
func TestAFieldOfAFormShowsByAnotherFieldOfTheSameForm(t *testing.T) {
	inputs := []any{
		map[string]any{"type": "form-input", "label": "Name"},
		map[string]any{"type": "form-choice", "label": "Member?", "options": "Yes\nNo"},
		map[string]any{"type": "form-input", "label": "Number", "when_field": " Member? ", "when_values": "yes\n"},
		map[string]any{"type": "form-choice", "label": "Guests", "options": "Partner\nChildren", "multiple": true},
		map[string]any{"type": "form-input", "label": "Names of the children", "when_field": "Guests",
			"when_values": "Children"},
		map[string]any{"type": "form-input", "label": "Any guest", "when_field": "Guests"},
		map[string]any{"type": "form-input", "label": "Nobody", "when_field": "Shoe size"}, // no such field
		map[string]any{"type": "form-input", "label": "Chained", "when_field": "Nickname"},
		map[string]any{"type": "form-choice", "label": "Nickname", "options": "Yes", "when_field": "Member?",
			"when_values": "Yes"},
		map[string]any{"type": "form-input", "label": "Persons", "kind": "number"},
		map[string]any{"type": "form-input", "label": "Who comes along", "when_field": "Persons", "when_is": "more",
			"when_values": "1"},
		map[string]any{"type": "form-input", "label": "Why not?", "when_field": "Member?", "when_is": "none-of",
			"when_values": "Yes"},
		map[string]any{"type": "form-input", "label": "Name missing", "when_field": "Name", "when_is": "empty"},
		map[string]any{"type": "form-consent", "text": "I agree", "when_field": "Name", "when_is": "filled"},
	}
	conditions := FormConditions(inputs)
	if got := fmt.Sprint(conditions[2:12]); got != "[{1 one-of [yes]} {-1  []} {3 one-of [Children]} {3 one-of []} "+
		"{-1  []} {8 one-of []} {1 one-of [Yes]} {-1  []} {9 more [1]} {1 none-of [Yes]}]" {
		t.Fatalf("the conditions: %s", got)
	}
	shownWith := func(sent map[int][]string) string {
		shown := FormShown(conditions, func(i int) []string { return sent[i] })
		var out []int
		for i, is := range shown {
			if is {
				out = append(out, i)
			}
		}
		return fmt.Sprint(out)
	}
	for _, tc := range []struct {
		sent map[int][]string
		want string
	}{
		{map[int][]string{}, "[0 1 3 6 9 11 12]"},
		{map[int][]string{0: {"Ada"}, 1: {"Yes"}}, "[0 1 2 3 6 8 9 13]"},
		{map[int][]string{0: {"Ada"}, 1: {"No"}}, "[0 1 3 6 9 11 13]"},
		{map[int][]string{3: {"Partner"}}, "[0 1 3 5 6 9 11 12]"},
		{map[int][]string{3: {"Partner", "Children"}}, "[0 1 3 4 5 6 9 11 12]"},
		// a field by a choice that shows by another: the nickname is asked of members only
		{map[int][]string{1: {"Yes"}, 8: {"Yes"}}, "[0 1 2 3 6 7 8 9 12]"},
		{map[int][]string{1: {"No"}, 8: {"Yes"}}, "[0 1 3 6 9 11 12]"},
		// more than a number, as visitors write it
		{map[int][]string{9: {"2"}}, "[0 1 3 6 9 10 11 12]"},
		{map[int][]string{9: {"1"}}, "[0 1 3 6 9 11 12]"},
		{map[int][]string{9: {"1,5"}}, "[0 1 3 6 9 10 11 12]"},
		{map[int][]string{9: {"many"}}, "[0 1 3 6 9 11 12]"},
	} {
		if got := shownWith(tc.sent); got != tc.want {
			t.Errorf("sent %v: shown %s, want %s", tc.sent, got, tc.want)
		}
	}
}

// More and less than compare numbers, or dates written 2026-12-24; none of holds for an empty field.
func TestAConditionComparesNumbersAndDates(t *testing.T) {
	for _, tc := range []struct {
		condition FormCondition
		values    []string
		want      bool
	}{
		{FormCondition{Is: "less", Values: []string{"18"}}, []string{"17.5"}, true},
		{FormCondition{Is: "less", Values: []string{"18"}}, []string{"18"}, false},
		{FormCondition{Is: "less", Values: []string{"18"}}, nil, false},
		{FormCondition{Is: "more", Values: []string{"2026-12-24"}}, []string{"2026-12-31"}, true},
		{FormCondition{Is: "more", Values: []string{"2026-12-24"}}, []string{"2026-01-31"}, false},
		{FormCondition{Is: "more", Values: []string{"2026-12-24"}}, []string{"tomorrow"}, false},
		{FormCondition{Is: "none-of", Values: []string{"Yes"}}, nil, true},
		{FormCondition{Is: "one-of", Values: []string{"Tickets"}}, []string{"tickets"}, true},
		{FormCondition{Is: "filled"}, []string{"x"}, true},
		{FormCondition{Is: "empty"}, []string{"x"}, false},
	} {
		if got := tc.condition.Holds(tc.values); got != tc.want {
			t.Errorf("%v with %v: %v", tc.condition, tc.values, got)
		}
	}
}

// A field that names only itself has no condition, and conditions that lead back to where they began never hold.
func TestAFormConditionThatLeadsBackToItselfNeverHolds(t *testing.T) {
	inputs := []any{
		map[string]any{"type": "form-choice", "label": "A", "options": "x", "when_field": "B"},
		map[string]any{"type": "form-choice", "label": "B", "options": "x", "when_field": "A"},
		map[string]any{"type": "form-choice", "label": "C", "options": "x", "when_field": "C"},
	}
	conditions := FormConditions(inputs)
	if conditions[2].Field != -1 {
		t.Errorf("a field that names only itself has no condition: %v", conditions[2])
	}
	shown := FormShown(conditions, func(int) []string { return []string{"x"} })
	if fmt.Sprint(shown) != "[false false true]" {
		t.Errorf("shown: %v", shown)
	}
}

// Publishing names a condition that cannot work: a field renamed since, an option misspelled, a bound of more or less
// that is no number or date, none of without values, and conditions that lead back to where they began.
func TestPublishingNamesAConditionThatCannotWork(t *testing.T) {
	inputs := []any{
		map[string]any{"type": "form-choice", "label": "Topic", "options": "Tickets\nProgram"},
		map[string]any{"type": "form-input", "label": "Event", "when_field": "Subject"},
		map[string]any{"type": "form-input", "label": "Date", "when_field": "Topic", "when_values": "Tikets"},
		map[string]any{"type": "form-input", "label": "Age"},
		map[string]any{"type": "form-input", "label": "Parents", "when_field": "Age", "when_is": "less",
			"when_values": "eighteen"},
		map[string]any{"type": "form-input", "label": "Other", "when_field": "Topic", "when_is": "none-of"},
		map[string]any{"type": "form-input", "label": "A", "when_field": "B", "when_is": "filled"},
		map[string]any{"type": "form-input", "label": "B", "when_field": "A", "when_is": "filled"},
		// what works: an option in another case, a text typed, a date
		map[string]any{"type": "form-input", "label": "Fine", "when_field": "Topic", "when_values": "tickets"},
		map[string]any{"type": "form-input", "label": "Fine too", "when_field": "Age", "when_values": "twelve"},
		map[string]any{"type": "form-input", "label": "Later", "when_field": "Date", "when_is": "more",
			"when_values": "2026-12-24"},
	}
	want := `[inputs[1]: shows only by the field "Subject", which the form does not have ` +
		`inputs[2]: "Topic" has no option "Tikets" ` +
		`inputs[4]: more than and less than need a number or a date like 2026-12-24 ` +
		`inputs[5]: none of needs the values it excludes ` +
		`inputs[6]: its condition leads back to itself inputs[7]: its condition leads back to itself]`
	if got := fmt.Sprint(FormConditionProblems(inputs, "inputs")); got != want {
		t.Errorf("problems:\n%s\nwant:\n%s", got, want)
	}
}

// The check of a form page names the conditions of its fields that cannot work, so that it is not published so.
func TestTheCheckOfAFormPageNamesItsConditionsThatCannotWork(t *testing.T) {
	registry := NewRegistry(Core())
	page := &model.Model{Type: "form", Title: "Contact", Fields: map[string]any{"inputs": []any{
		map[string]any{"type": "form-input", "label": "Name"},
		map[string]any{"type": "form-input", "label": "Event", "when_field": "Topic"},
	}}}
	problems := registry.CheckModel(page, time.UTC)
	if !slices.Contains(problems, `inputs[1]: shows only by the field "Topic", which the form does not have`) {
		t.Errorf("problems: %q", problems)
	}
}

// A form page that asks the address of an entry to confirm it needs a field for an e-mail address, where the link
// goes: without one it is not published.
func TestAFormThatConfirmsTheAddressNeedsAFieldForIt(t *testing.T) {
	registry := NewRegistry(Core())
	page := &model.Model{Type: "form", Title: "Course", Fields: map[string]any{"confirm": true, "inputs": []any{
		map[string]any{"type": "form-input", "label": "Name"},
		map[string]any{"type": "form-input", "label": "Phone", "kind": "tel"},
	}}}
	want := "inputs: the address of an entry is to be confirmed, but the form has no field for an e-mail address, " +
		"where the link goes"
	if problems := registry.CheckModel(page, time.UTC); !slices.Contains(problems, want) {
		t.Errorf("problems: %q", problems)
	}
	page.Fields["inputs"] = append(page.Fields["inputs"].([]any),
		map[string]any{"type": "form-input", "label": "E-mail", "kind": "email"})
	if problems := registry.CheckModel(page, time.UTC); len(problems) != 0 {
		t.Errorf("a form with a field for an address: %q", problems)
	}
	page.Fields["confirm"] = false
	page.Fields["inputs"] = page.Fields["inputs"].([]any)[:1]
	if problems := registry.CheckModel(page, time.UTC); len(problems) != 0 {
		t.Errorf("a form that confirms nothing: %q", problems)
	}
}
