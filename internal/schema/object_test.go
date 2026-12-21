package schema

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// officeSource defines a type "club" with an object "office": a street, a town (the same in every language), opening
// hours on a condition, and a list of rooms; and an object "size" of numbers only.
func officeSource(t *testing.T) *Source {
	t.Helper()
	source, err := ParseSource("extension club", []byte(`types:
  club:
    title: Club
    fields:
      - name: office
        label: Office
        type: object
        fields:
          - {name: street, label: Street, type: text, required: true}
          - {name: town, label: Town, type: text, translate: false}
          - {name: open, label: Open, type: boolean}
          - {name: hours, label: Opening hours, type: text, required: true, when: {open: true}}
          - name: rooms
            label: Rooms
            type: list
            fields:
              - {name: name, label: Name, type: text, required: true}
      - name: size
        label: Size
        type: object
        fields:
          - {name: width, label: Width, type: number, min: 0}
          - {name: height, label: Height, type: number}
`))
	if err != nil {
		t.Fatal(err)
	}
	if problems := source.Problems(); len(problems) > 0 {
		t.Fatalf("a valid definition: %v", problems)
	}
	return source
}

// An object names its fields, of the kinds an entry can have, and counts among the lists that may enclose each other.
func TestAnObjectIsDefinedByItsFields(t *testing.T) {
	officeSource(t)
	for name, tc := range map[string]struct{ yaml, problem string }{
		"no fields":      {`{name: x, type: object}`, "an object needs its fields"},
		"a rule":         {`{name: x, type: object, fields: [{name: r, type: repeat}]}`, "no field of type repeat"},
		"min and max":    {`{name: x, type: object, max: 2, fields: [{name: a, type: text}]}`, "has no min and max"},
		"a default":      {`{name: x, type: object, default: {a: b}, fields: [{name: a, type: text}]}`, "no default"},
		"twice the name": {`{name: x, type: object, fields: [{name: a, type: text}, {name: a, type: date}]}`, "twice"},
		"a condition": {`{name: x, type: object, fields: [{name: a, type: text, when: {b: "y"}}]}`,
			`when names "b", which is no field beside it`},
		"too deep": {`{name: x, type: object, fields: [{name: a, type: list, fields: [{name: b, type: object, ` +
			`fields: [{name: c, type: object, fields: [{name: d, type: text}]}]}]}]}`, "at most 3 deep"},
	} {
		source, err := ParseSource("x", []byte("types:\n  t:\n    title: T\n    fields:\n      - "+tc.yaml+"\n"))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		problems := source.Problems()
		if registry := NewRegistry(Core(), source); len(problems) == 0 {
			problems = registry.Problems()
		}
		if got := strings.Join(problems, "\n"); !strings.Contains(got, tc.problem) {
			t.Errorf("%s: want %q, got %q", name, tc.problem, got)
		}
	}
}

// Publishing checks the values of an object as those of an entry, each problem naming the object and its field; the
// condition of a field names another of the same object, and an object without a value is empty.
func TestPublishingChecksTheFieldsOfAnObject(t *testing.T) {
	registry := NewRegistry(Core(), officeSource(t))
	check := func(fields map[string]any) string {
		page := &model.Model{Type: "club", Title: "Club", Fields: fields}
		return strings.Join(registry.CheckModel(page, time.UTC), "\n")
	}
	office := map[string]any{"street": "12 Linden Road", "town": "Lindenhain", "open": true, "hours": "Tuesdays",
		"rooms": []any{map[string]any{"id": "hall1", "name": "Hall"}}}
	if got := check(map[string]any{"office": office, "size": map[string]any{"width": 3}}); got != "" {
		t.Errorf("valid values: %s", got)
	}
	if got := check(map[string]any{"office": map[string]any{"street": " ", "hours": ""}}); got != "" {
		t.Errorf("an object without a value is empty, its fields not asked for: %s", got)
	}
	for name, tc := range map[string]struct {
		office  any
		problem string
	}{
		"no mapping":         {"12 Linden Road", `"Office" must be a mapping of the values of its fields`},
		"a required one":     {map[string]any{"town": "Lindenhain"}, `"Office": "Street" is required`},
		"on a condition":     {map[string]any{"street": "Main", "open": true}, `"Office": "Opening hours" is required`},
		"a kind":             {map[string]any{"street": "Main", "open": "yes"}, `"Office": "Open" must be true or false`},
		"an entry of a list": {map[string]any{"street": "Main", "rooms": []any{map[string]any{"name": "Hall"}}}, `"Office": "Rooms" entry 1: needs an id`},
	} {
		if got := check(map[string]any{"office": tc.office}); !strings.Contains(got, tc.problem) {
			t.Errorf("%s: want %q, got %q", name, tc.problem, got)
		}
	}
	if got := check(map[string]any{"office": map[string]any{"street": "Main", "open": false}}); got != "" {
		t.Errorf("the hours of an office that is not open are not asked for: %s", got)
	}
	if got := check(map[string]any{"size": map[string]any{"width": -1}}); !strings.Contains(got, `"Size": "Width"`) {
		t.Errorf("a number of an object keeps to its bounds: %s", got)
	}
}

// A translation has an object of its own as a whole where one of its fields is translated; one of numbers only is
// the original's. The lists in an object get their ids as those of a page do.
func TestATranslationHasAnObjectOfItsOwnWhereItHoldsTexts(t *testing.T) {
	registry := NewRegistry(Core(), officeSource(t))
	sharing := registry.Shared("club")
	if slices.Contains(sharing.Fields, "office") || !slices.Contains(sharing.Fields, "size") {
		t.Errorf("the office is the translation's own, the size the original's: %+v", sharing)
	}
	if _, isList := sharing.Lists["office"]; isList {
		t.Error("an object is no list of entries")
	}
	def, _ := registry.Type("club")
	fields := map[string]any{"office": map[string]any{"rooms": []any{map[string]any{"name": "Hall"}}}}
	if !WithEntryIDs(def.Fields, fields) {
		t.Fatal("an entry of a list in an object without an id gets one")
	}
	room := fields["office"].(map[string]any)["rooms"].([]any)[0].(map[string]any)
	if id, _ := room["id"].(string); !EntryIDPattern.MatchString(id) {
		t.Errorf("the id of the room: %v", room)
	}
}
