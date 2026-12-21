package admin

import (
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/schema"
)

// talkRegistry is the core with a talk whose room is its hall now, and a card of a speaker and a retired banner that
// changed as in the tests of package schema.
func talkRegistry(t *testing.T) *schema.Registry {
	t.Helper()
	source := &schema.Source{Name: "extension talks", Types: map[string]schema.TypeDef{
		"talk": {Title: "Talk", Fields: []schema.FieldDef{{Name: "hall", Type: "text"}},
			Changes: []schema.ChangeDef{{Since: "2.0.0", Rename: map[string]string{"room": "hall"}}}},
	}, Elements: map[string]schema.TypeDef{
		"speaker-card": {Title: "Speaker card", Fields: []schema.FieldDef{
			{Name: "name", Type: "text"},
			{Name: "image", Type: "image"},
			{Name: "size", Type: "select", Options: []string{"small", "large"}},
			{Name: "topics", Type: "select", Multiple: true, Options: []string{"web", "data", "ai"}},
			{Name: "layout", Type: "select", Required: true, Options: []string{"cards", "list"}},
		}, Changes: []schema.ChangeDef{
			{Since: "2.0.0", Rename: map[string]string{"photo": "image"}, Remove: []string{"twitter"}},
			{
				Since:  "3.0.0",
				Values: map[string]map[string]string{"size": {"big": "large"}, "topics": {"ml": "ai", "llm": "ai"}},
				Fill:   map[string]any{"layout": "cards"},
			},
		}},
		"banner": {Title: "Banner", Retired: true, Fields: []schema.FieldDef{{Name: "heading", Type: "text"}},
			Changes: []schema.ChangeDef{{
				Rename: map[string]string{"heading": "title", "picture": "image"}, Remove: []string{"color"},
				Fill: map[string]any{"height": "medium"}, Become: "hero",
			}}},
	}}
	registry := schema.NewRegistry(schema.Core(), source)
	if problems := append(source.Problems(), registry.Problems()...); len(problems) > 0 {
		t.Fatal(problems)
	}
	return registry
}

// migrated is the text of a page after its migration by the registry.
func migrated(t *testing.T, registry *schema.Registry, text string) string {
	t.Helper()
	page, err := model.Parse("/sites/demo/talks/opening.yaml", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	_, edits := registry.Migrate(page)
	out, err := migrateText(text, edits)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A migration renames, replaces, removes and adds where the text has it, in block and in flow style, and keeps the
// comments and the layout of everything else.
func TestAMigrationEditsThePageWhereItStands(t *testing.T) {
	registry := talkRegistry(t)
	got := migrated(t, registry, `# The opening of the day
type: talk
title: Opening
fields:
  room: Hall A # the big one
  elements:
    - {type: speaker-card, name: Ada, photo: ref:/media/ada.jpg, twitter: "@ada", size: big}
    - {type: speaker-card, twitter: "@bo", name: Bo, topics: [web, ml], layout: list}
    - type: banner
      heading: Welcome
      picture: ref:/media/hall.jpg
      color: red
`)
	want := `# The opening of the day
type: talk
title: Opening
fields:
  hall: Hall A # the big one
  elements:
    - {type: speaker-card, name: Ada, image: ref:/media/ada.jpg, size: large, layout: cards}
    - {type: speaker-card, name: Bo, topics: [web, ai], layout: list}
    - type: hero
      title: Welcome
      image: ref:/media/hall.jpg
      height: medium
`
	if got != want {
		t.Errorf("migrated:\n%s\nwant:\n%s", got, want)
	}
	if again := migrated(t, registry, got); again != got {
		t.Errorf("migrated again:\n%s", again)
	}
}

// Where an edit cannot be made in place (a choice of several that loses an entry), the page is written anew from its
// content: what it holds is the same as an edit in place would have made.
func TestAMigrationThatCannotEditInPlaceWritesThePageAnew(t *testing.T) {
	registry := talkRegistry(t)
	got := migrated(t, registry, "type: talk # a comment\ntitle: Opening\nfields:\n  elements:\n"+
		"    - {type: speaker-card, name: Cy, topics: [ml, llm, web], layout: list}\n")
	if strings.Contains(got, "comment") || !strings.Contains(got, "ai") || strings.Contains(got, "llm") {
		t.Errorf("written anew:\n%s", got)
	}
	page, err := model.Parse("/sites/demo/talks/opening.yaml", []byte(got))
	if err != nil {
		t.Fatal(err)
	}
	if _, edits := registry.Migrate(page); len(edits) > 0 || page.Title != "Opening" {
		t.Errorf("written anew, the page is in shape: %+v", edits)
	}
	elements, _ := page.Fields["elements"].([]any)
	card, _ := elements[0].(map[string]any)
	if topics, _ := card["topics"].([]any); len(topics) != 2 || topics[0] != "ai" || topics[1] != "web" {
		t.Errorf("the topics: %v", card["topics"])
	}
}
