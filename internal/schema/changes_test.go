package schema

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// talksSource is an extension whose type and elements changed over its versions: the talk calls its room the hall, the
// card of a speaker took the image of the photo and lost the account, its size "big" is "large" and its layout is
// required now; the banner is retired and becomes a stage.
func talksSource() *Source {
	return &Source{Name: "extension talks", Types: map[string]TypeDef{
		"talk": {Title: "Talk", Fields: []FieldDef{
			{Name: "hall", Type: "text"},
			{Name: "slots", Type: "list", Fields: []FieldDef{
				{Name: "label", Type: "text"}, {Name: "blocks", Type: "elements"},
			}},
		}, Changes: []ChangeDef{{Since: "2.0.0", Rename: map[string]string{"room": "hall"}}}},
	}, Elements: map[string]TypeDef{
		"speaker-card": {Title: "Speaker card", Fields: []FieldDef{
			{Name: "name", Type: "text"},
			{Name: "image", Type: "image"},
			{Name: "size", Type: "select", Options: []string{"small", "large"}},
			{Name: "topics", Type: "select", Multiple: true, Options: []string{"web", "data", "ai"}},
			{Name: "layout", Type: "select", Required: true, Options: []string{"cards", "list"}},
		}, Changes: []ChangeDef{
			{Since: "2.0.0", Rename: map[string]string{"photo": "image"}, Remove: []string{"twitter"}},
			{
				Since:  "3.0.0",
				Values: map[string]map[string]string{"size": {"big": "large"}, "topics": {"ml": "ai", "llm": "ai"}},
				Fill:   map[string]any{"layout": "cards"},
			},
		}},
		"banner": {Title: "Banner", Retired: true, Fields: []FieldDef{{Name: "heading", Type: "text"}},
			Changes: []ChangeDef{{
				Since: "3.0.0", Rename: map[string]string{"heading": "title", "picture": "image"},
				Remove: []string{"color"}, Fill: map[string]any{"height": "medium"}, Become: "hero",
			}}},
	}}
}

const oldTalk = `type: talk
title: Opening
fields:
  room: Hall A
  elements:
    - {type: speaker-card, name: Ada, photo: ref:/media/ada.jpg, twitter: "@ada", size: big}
    - type: banner
      heading: Welcome
      picture: ref:/media/hall.jpg
      color: red
    - type: columns
      layout: "1:1"
      columns:
        - elements: [{type: speaker-card, name: Bo, size: small, topics: [web, ml, llm], layout: list}]
        - elements: []
  slots:
    - id: morning
      label: Morning
      blocks:
        - {type: speaker-card, name: Cy, photo: ref:/media/cy.jpg, image: ref:/media/cy2.jpg, layout: list}
`

// Migrating a page takes every change of its type and of its elements, in its areas, in their columns and in the
// entries of its lists, and a page migrated changes no more.
func TestChangesBringAPageIntoTheShapeOfItsDefinitions(t *testing.T) {
	source := talksSource()
	reg := NewRegistry(Core(), source)
	if problems := append(source.Problems(), reg.Problems()...); len(problems) != 0 {
		t.Fatalf("a valid definition: %v", problems)
	}
	page, err := model.Parse("/sites/demo/talks/opening.yaml", []byte(oldTalk))
	if err != nil {
		t.Fatal(err)
	}
	migrated, edits := reg.Migrate(page)
	var got []string
	for _, edit := range edits {
		line := strings.Join(edit.Path, ".") + " " + edit.Change
		switch {
		case edit.Rename != "":
			line += " → " + edit.Rename
		case edit.Set:
			line += " = " + edit.To
		}
		got = append(got, line)
	}
	want := []string{
		"fields.room rename → hall",
		"fields.elements.0.photo rename → image",
		"fields.elements.0.twitter remove",
		"fields.elements.0.size value = large",
		"fields.elements.0.layout fill = cards",
		"fields.elements.1.heading rename → title",
		"fields.elements.1.picture rename → image",
		"fields.elements.1.color remove",
		"fields.elements.1.height fill = medium",
		"fields.elements.1.type become = hero",
		"fields.elements.2.columns.0.elements.0.topics value = web, ai",
		// the image under the new name stays
		"fields.slots.0.blocks.0.photo remove",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the edits:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if edits[1].Element != "speaker-card" || edits[1].Since != "2.0.0" || edits[0].Element != "" {
		t.Errorf("what an edit is about: %+v %+v", edits[0], edits[1])
	}
	if page.Fields["room"] != "Hall A" {
		t.Errorf("the page passed was changed: %v", page.Fields)
	}
	elements, _ := migrated.Fields["elements"].([]any)
	stage, _ := elements[1].(map[string]any)
	if migrated.Fields["hall"] != "Hall A" || stage["type"] != "hero" || stage["title"] != "Welcome" {
		t.Errorf("the page migrated: %v", migrated.Fields)
	}
	if problems := reg.CheckModel(migrated, time.UTC); len(problems) != 0 {
		t.Errorf("the page migrated passes: %v", problems)
	}
	if _, again := reg.Migrate(migrated); len(again) != 0 {
		t.Errorf("a page migrated changes no more: %+v", again)
	}
	// a page without changes, and one of a type nobody defines, are left as they are
	for _, text := range []string{"type: talk\ntitle: New\nfields:\n  hall: B\n", "type: nobody\ntitle: X\n"} {
		page, _ := model.Parse("/sites/demo/x.yaml", []byte(text))
		if _, edits := reg.Migrate(page); len(edits) != 0 {
			t.Errorf("%q: %+v", text, edits)
		}
	}
}

// The changes are checked so that a migration may run again and again: a name given up is not used again, and what a
// change names is in the definition after it.
func TestChangesAreChecked(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*Source)
		want   string
	}{
		"a renamed field is a field again": {func(source *Source) {
			source.Elements["speaker-card"].Changes[0].Rename["name"] = "image"
		}, `"name" is renamed but is still a field`},
		"a removed field is a field again": {func(source *Source) {
			source.Elements["speaker-card"].Changes[0].Remove[0] = "size"
		}, `"size" is removed but is still a field`},
		"the type of an element is not removed": {func(source *Source) {
			source.Elements["speaker-card"].Changes[0].Remove[0] = "type"
		}, `"type" is removed but is still a field`},
		"a setting of every element is not removed": {func(source *Source) {
			source.Elements["speaker-card"].Changes[0].Remove[0] = "anchor"
		}, `"anchor" is removed but is still a field`},
		"renamed to no field": {func(source *Source) {
			source.Elements["speaker-card"].Changes[0].Rename["photo"] = "picture"
		}, `renames "photo" to "picture", which is no field`},
		"a replaced value is an option again": {func(source *Source) {
			source.Elements["speaker-card"].Changes[1].Values["size"]["small"] = "large"
		}, `the value "small" of "size" is replaced but is still an option`},
		"replaced by no option": {func(source *Source) {
			source.Elements["speaker-card"].Changes[1].Values["size"]["big"] = "huge"
		}, `replaces "big" of "size" by "huge", which is no option`},
		"values of no choice": {func(source *Source) {
			source.Elements["speaker-card"].Changes[1].Values["name"] = map[string]string{"x": "y"}
		}, `values of "name", which is no choice`},
		"a field not required is filled": {func(source *Source) {
			source.Elements["speaker-card"].Changes[1].Fill["size"] = "large"
		}, `fills "size", which is not required`},
		"filled with a value it does not take": {func(source *Source) {
			source.Elements["speaker-card"].Changes[1].Fill["layout"] = "grid"
		}, `fills "layout" with a value it does not take`},
		"an element not retired becomes another": {func(source *Source) {
			def := source.Elements["banner"]
			def.Retired = false
			source.Elements["banner"] = def
		}, "only a retired element becomes another"},
		"becoming another is not the last change": {func(source *Source) {
			def := source.Elements["banner"]
			def.Changes = append(def.Changes, ChangeDef{Remove: []string{"size"}})
			source.Elements["banner"] = def
		}, "becoming another element is its last change"},
		"it becomes an element nobody defines": {func(source *Source) {
			source.Elements["banner"].Changes[0].Become = "poster"
		}, `becomes the element "poster", which no source defines`},
		"it becomes a retired element": {func(source *Source) {
			def := source.Elements["speaker-card"]
			def.Retired = true
			source.Elements["speaker-card"] = def
			source.Elements["banner"].Changes[0].Become = "speaker-card"
			source.Elements["banner"].Changes[0].Rename = map[string]string{"heading": "name"}
			source.Elements["banner"].Changes[0].Fill = nil
		}, `which is retired as well`},
		"a type becomes another": {func(source *Source) {
			source.Types["talk"].Changes[0].Become = "page"
		}, "only an element becomes another"},
		"since is no version": {func(source *Source) {
			source.Types["talk"].Changes[0].Since = "two"
		}, `since "two" is not a version`},
		"a change that changes nothing": {func(source *Source) {
			def := source.Types["talk"]
			def.Changes = append(def.Changes, ChangeDef{Since: "3.0.0"})
			source.Types["talk"] = def
		}, "changes nothing"},
		"two fields renamed to one": {func(source *Source) {
			source.Types["talk"].Changes[0].Rename["location"] = "hall"
		}, `"location" and "room" are both renamed to "hall"`},
	} {
		t.Run(name, func(t *testing.T) {
			source := talksSource()
			tc.change(source)
			problems := strings.Join(append(source.Problems(), NewRegistry(Core(), source).Problems()...), "\n")
			if !strings.Contains(problems, tc.want) {
				t.Errorf("want %q in:\n%s", tc.want, problems)
			}
		})
	}
}
