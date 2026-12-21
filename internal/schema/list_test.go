package schema

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// boardSource defines a type "board" with a list of members, each with a name (the same in every language), a role, a
// photo, a time in office (from, until) and a list of links of its own.
func boardSource(t *testing.T) *Source {
	t.Helper()
	source, err := ParseSource("extension board", []byte(`types:
  board:
    title: Board
    fields:
      - name: members
        label: Members
        type: list
        required: true
        max: 3
        fields:
          - {name: name, label: Name, type: text, required: true, translate: false}
          - {name: role, label: Role, type: text}
          - {name: photo, label: Photo, type: image}
          - {name: from, label: From, type: date}
          - {name: until, label: Until, type: date, not_before: from}
          - name: links
            label: Links
            type: list
            fields:
              - {name: url, label: Address, type: url, required: true}
              - {name: text, label: Text, type: text}
`))
	if err != nil {
		t.Fatal(err)
	}
	if problems := source.Problems(); len(problems) > 0 {
		t.Fatalf("a valid definition: %v", problems)
	}
	return source
}

// A list names the fields of its entries, of the kinds an entry can have, and numbers of entries as min and max.
func TestAListIsDefinedByTheFieldsOfItsEntries(t *testing.T) {
	boardSource(t)
	for name, tc := range map[string]struct{ yaml, problem string }{
		"no fields":        {`{name: x, type: list}`, "needs the fields of its entries"},
		"an inherited one": {`{name: x, type: list, fields: [{name: e, type: elements, inherit: true}]}`, "inherits nothing"},
		"a folder":         {`{name: x, type: list, fields: [{name: d, type: directory}]}`, "no field of type directory"},
		"an id":            {`{name: x, type: list, fields: [{name: id, type: text}]}`, `"id" is the id of an entry`},
		"too many":         {`{name: x, type: list, max: 101, fields: [{name: a, type: text}]}`, "at most 100"},
		"min above max":    {`{name: x, type: list, min: 3, max: 2, fields: [{name: a, type: text}]}`, "min is more"},
		"a default":        {`{name: x, type: list, default: [], fields: [{name: a, type: text}]}`, "has no default"},
		"fields of text":   {`{name: x, type: text, fields: [{name: a, type: text}]}`, `type list or object has`},
		"an unknown kind":  {`{name: x, type: list, fields: [{name: a, type: shade}]}`, `unknown type "shade"`},
		"too deep": {`{name: x, type: list, fields: [{name: a, type: list, fields: [{name: b, type: list, ` +
			`fields: [{name: c, type: list, fields: [{name: d, type: text}]}]}]}]}`, "at most 3 deep"},
	} {
		source, err := ParseSource("x", []byte("types:\n  t:\n    title: T\n    fields:\n      - "+tc.yaml+"\n"))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := strings.Join(source.Problems(), "\n"); !strings.Contains(got, tc.problem) {
			t.Errorf("%s: want %q, got %q", name, tc.problem, got)
		}
	}
}

// Publishing checks every entry: an id of its own, the values of its fields by their kinds, and the lists in it; each
// problem names the entry.
func TestPublishingChecksEveryEntry(t *testing.T) {
	registry := NewRegistry(Core(), boardSource(t))
	check := func(members any) string {
		page := &model.Model{Type: "board", Title: "Board", Fields: map[string]any{"members": members}}
		return strings.Join(registry.CheckModel(page, time.UTC), "\n")
	}
	member := func(id, name string, more ...any) map[string]any {
		entry := map[string]any{"id": id, "name": name}
		for i := 0; i+1 < len(more); i += 2 {
			entry[more[i].(string)] = more[i+1]
		}
		return entry
	}
	if got := check([]any{
		member("anna", "Anna", "role", "Chair", "photo", "ref:/media/anna.jpg", "from", "2026-01-01"),
		member("bene", "Ben", "links", []any{map[string]any{"id": "home", "url": "https://ben.example"}}),
	}); got != "" {
		t.Errorf("valid entries: %s", got)
	}
	for name, tc := range map[string]struct {
		members any
		problem string
	}{
		"none":            {[]any{}, `"Members" is required`},
		"too many":        {[]any{member("a1aa", "A"), member("b1bb", "B"), member("c1cc", "C"), member("d1dd", "D")}, `"Members" may have at most 3 entries`},
		"no mapping":      {[]any{"Anna"}, `"Members" must be a list of entries`},
		"no id":           {[]any{map[string]any{"name": "Anna"}}, `"Members" entry 1: needs an id`},
		"an id of digits": {[]any{member("1234", "Anna")}, `"Members" entry 1: needs an id`},
		"an id twice":     {[]any{member("anna", "Anna"), member("anna", "Ann")}, `"Members" entry 2: the id "anna" is there twice`},
		"a required one":  {[]any{member("anna", "Anna"), member("bene", "")}, `"Members" entry 2: "Name" is required`},
		"a kind":          {[]any{member("anna", "Anna", "photo", "anna.jpg")}, `"Members" entry 1: "Photo" must be a reference`},
		"not before":      {[]any{member("anna", "Anna", "from", "2026-02-01", "until", "2026-01-01")}, `"Members" entry 1: "Until" must not be before "From"`},
		"in a list": {[]any{member("anna", "Anna", "links", []any{map[string]any{"id": "home"}})},
			`"Members" entry 1: "Links" entry 1: "Address" is required`},
	} {
		if got := check(tc.members); !strings.Contains(got, tc.problem) {
			t.Errorf("%s: want %q, got %q", name, tc.problem, got)
		}
	}
	if got := check([]any{member("anna", ""), member("bene", "")}); strings.Count(got, "is required") != 2 {
		t.Errorf("every entry with a problem is named: %s", got)
	}
}

// A translation has the texts of the entries of its original, by their ids: the roles and the texts of the links,
// not the names, which are the same in every language, and not the photos.
func TestATranslationHasTheTextsOfTheEntries(t *testing.T) {
	registry := NewRegistry(Core(), boardSource(t))
	sharing := registry.Shared("board")
	own := sharing.Lists["members"]
	if !slices.Equal(own.Own, []string{"role"}) || !slices.Equal(own.Lists["links"].Own, []string{"text"}) ||
		slices.Contains(sharing.Fields, "members") {
		t.Errorf("the roles and the texts of the links: %+v", sharing)
	}
	translation := &model.Model{
		Type: "board", Title: "Vorstand", Meta: map[string]any{"translation_of": "ref:/board"},
		Fields: map[string]any{"members": []any{
			map[string]any{"id": "anna", "role": "Vorsitzende"},
			map[string]any{"id": "bene", "links": []any{map[string]any{"id": "home", "text": "Startseite"}}},
		}},
	}
	if got := registry.CheckModel(translation, time.UTC); len(got) > 0 {
		t.Errorf("the names and the addresses are the original's to have: %v", got)
	}
	translation.Fields["members"] = []any{map[string]any{"role": "Vorsitzende"}, map[string]any{"id": "x1", "role": 3}}
	got := strings.Join(registry.CheckModel(translation, time.UTC), "\n")
	if !strings.Contains(got, `entry 1: needs an id`) || !strings.Contains(got, `entry 2: needs an id`) ||
		!strings.Contains(got, `entry 2: "Role" must be text`) {
		t.Errorf("ids and the kinds of the texts: %s", got)
	}
	// a list without a text of its own is shared as a whole
	source, _ := ParseSource("x", []byte(`types:
  gallery:
    title: Gallery
    fields:
      - {name: pictures, type: list, fields: [{name: image, type: image}, {name: width, type: number}]}
`))
	if sharing := NewRegistry(Core(), source).Shared("gallery"); !slices.Contains(sharing.Fields, "pictures") ||
		len(sharing.Lists) > 0 {
		t.Errorf("pictures without texts are the same in every language: %+v", sharing)
	}
}

// An entry written without an id gets one that no other entry of its list has, and one of a list in it too; the ids
// there are stay.
func TestEntriesWithoutAnIDGetOne(t *testing.T) {
	registry := NewRegistry(Core(), boardSource(t))
	def, _ := registry.Type("board")
	values := map[string]any{"members": []any{
		map[string]any{"id": "anna", "name": "Anna"},
		map[string]any{"name": "Ben", "links": []any{map[string]any{"url": "https://ben.example"}}},
		map[string]any{"id": "7", "name": "Carl"},
	}}
	if !WithEntryIDs(def.Fields, values) {
		t.Fatal("ids were given")
	}
	page := &model.Model{Type: "board", Title: "Board", Fields: values}
	if got := registry.CheckModel(page, time.UTC); len(got) > 0 {
		t.Errorf("every entry has an id: %v", got)
	}
	if id := values["members"].([]any)[0].(map[string]any)["id"]; id != "anna" {
		t.Errorf("an id stays: %v", id)
	}
	if WithEntryIDs(def.Fields, values) {
		t.Error("nothing more to give")
	}
	for range 200 {
		if id := NewEntryID(nil); !EntryIDPattern.MatchString(id) {
			t.Fatalf("an id begins with a letter: %q", id)
		}
	}
}
