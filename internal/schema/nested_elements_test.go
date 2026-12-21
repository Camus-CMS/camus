package schema

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// clubSource defines a type "club" with a list of teams, each with content elements of its own (more) of the elements
// it names, and an object "office" with notes of every element.
func clubSource(t *testing.T) *Source {
	t.Helper()
	source, err := ParseSource("extension club", []byte(`types:
  club:
    title: Club
    fields:
      - name: teams
        label: Teams
        type: list
        fields:
          - {name: name, label: Team, type: text}
          - {name: more, label: More, type: elements, types: [text]}
      - name: office
        label: Office
        type: object
        fields:
          - {name: street, label: Street, type: text}
          - {name: notes, label: Notes, type: elements, required: true}
`))
	if err != nil {
		t.Fatal(err)
	}
	if problems := source.Problems(); len(problems) > 0 {
		t.Fatalf("a valid definition: %v", problems)
	}
	return source
}

// Publishing checks the content elements of an entry and of an object as those of an area: the elements their field
// holds, the settings of each; every problem names the entry or the object and the field.
func TestPublishingChecksTheElementsOfAnEntryAndOfAnObject(t *testing.T) {
	registry := NewRegistry(Core(), clubSource(t))
	if problems := registry.Problems(); len(problems) > 0 {
		t.Fatalf("the elements the field names are known: %v", problems)
	}
	check := func(fields map[string]any) string {
		page := &model.Model{Type: "club", Title: "Club", Fields: fields}
		return strings.Join(registry.CheckModel(page, time.UTC), "\n")
	}
	team := func(more any) map[string]any {
		return map[string]any{"teams": []any{map[string]any{"id": "juniors", "name": "Juniors", "more": more}}}
	}
	text := map[string]any{"type": "text", "body": "Training on Mondays"}
	button := map[string]any{"type": "button", "label": "Write to us", "link": "mailto:club@example.org"}
	valid := team([]any{text})
	valid["office"] = map[string]any{"notes": []any{button}}
	if got := check(valid); got != "" {
		t.Errorf("valid elements: %s", got)
	}
	for name, tc := range map[string]struct {
		fields  map[string]any
		problem string
	}{
		"one the field does not hold": {team([]any{button}),
			`"Teams" entry 1: "More"[0]: unknown element type "button" (known: text)`},
		"a setting": {map[string]any{"office": map[string]any{"notes": []any{map[string]any{"type": "text"}}}},
			`"Office": "Notes"[0] (text): "Text" is required`},
		"no list":  {team("Training"), `"Teams" entry 1: "More": must be a list of elements`},
		"required": {map[string]any{"office": map[string]any{"street": "Main"}}, `"Office": "Notes" is required`},
	} {
		if got := check(tc.fields); !strings.Contains(got, tc.problem) {
			t.Errorf("%s: want %q, got %q", name, tc.problem, got)
		}
	}
}

// The elements of an entry are among the texts a translation has of its own, entry by entry; an element the field
// names must be one there is.
func TestTheElementsOfAnEntryAreTranslatedWithIt(t *testing.T) {
	registry := NewRegistry(Core(), clubSource(t))
	if own := registry.Shared("club").Lists["teams"].Own; !slices.Contains(own, "more") {
		t.Errorf("the elements of a team are the translation's own: %v", own)
	}
	source, err := ParseSource("extension club", []byte("types:\n  club:\n    title: Club\n    fields:\n"+
		"      - {name: teams, type: list, fields: [{name: more, type: elements, types: [slideshow]}]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(NewRegistry(Core(), source).Problems(), "\n"); !strings.Contains(got,
		`types names the element "slideshow"`) {
		t.Errorf("an unknown element is named: %q", got)
	}
}
