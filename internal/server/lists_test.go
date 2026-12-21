package server_test

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// boardTypes is a type "board" as the type editor sends it: a list of members, each with a name (the same in every
// language), a role, a photo and a list of links, and a list of opening hours, which has short values only.
const boardTypes = `{"types": {"board": {"title": "Board", "fields": [
  {"name": "members", "label": "Members", "type": "list", "max": 20, "fields": [
    {"name": "name", "label": "Name", "type": "text", "required": true, "translate": false},
    {"name": "role", "label": "Role", "type": "text"},
    {"name": "photo", "label": "Photo", "type": "image"},
    {"name": "links", "label": "Links", "type": "list", "fields": [
      {"name": "url", "label": "Address", "type": "url", "translate": false},
      {"name": "text", "label": "Text", "type": "text"}]}]},
  {"name": "hours", "label": "Opening hours", "type": "list", "fields": [
    {"name": "day", "label": "Day", "type": "text"},
    {"name": "time", "label": "Time", "type": "text"}]}]}}, "version": ""}`

const boardYAML = `# Made in the editorial UI (Extensions → Types), which writes this file anew on every change.
types:
  board:
    title: Board
    fields:
      - name: members
        label: Members
        type: list
        max: 20
        fields:
          - {name: name, label: Name, type: text, required: true, translate: false}
          - {name: role, label: Role, type: text}
          - {name: photo, label: Photo, type: image}
          - name: links
            label: Links
            type: list
            fields:
              - {name: url, label: Address, type: url}
              - {name: text, label: Text, type: text}
      - name: hours
        label: Opening hours
        type: list
        fields:
          - {name: day, label: Day, type: text}
          - {name: time, label: Time, type: text}
`

const boardPage = `type: board
title: Board
fields:
  members:
    - id: anna
      name: Anna Berg
      role: Chair
      photo: ref:/media/logo.svg
      links:
        - {id: home, url: "https://anna.example", text: Homepage}
    - {id: bene, name: Ben Ortiz, role: Treasurer}
  hours:
    - {id: mond, day: Monday, time: 9–12}
`

// boardEnv has the type board, made in the type editor, on the site demo in German and English, and the page /board.
func boardEnv(t *testing.T) *env {
	t.Helper()
	site := newEnv(t)
	editorial := site.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/extensions", `{"name": "club", "title": "Club", "sites": ["demo"]}`,
		asAdmin); w.Code != 201 {
		t.Fatalf("make the extension: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/extensions/club/types", boardTypes, asAdmin); w.Code != 200 {
		t.Fatalf("save the types: %d %s", w.Code, w.Body)
	}
	site.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [en, de]\n")
	site.write("sites/demo/media/logo.svg", `<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`)
	site.write("sites/demo/board.yaml", boardPage)
	return site
}

// An administrator makes a type with lists of entries in the type editor: the file of the extension writes each list
// with the fields of its entries below it, and a text that is the same in every language says so.
func TestTheTypeEditorMakesAListOfEntries(t *testing.T) {
	site := boardEnv(t)
	if got := site.read("extensions/club/types.yaml"); got != boardYAML {
		t.Errorf("types.yaml:\n%s\nwant:\n%s", got, boardYAML)
	}
	for name, body := range map[string]string{
		"a folder in an entry":  `{"name": "x", "type": "list", "fields": [{"name": "d", "type": "directory"}]}`,
		"a list without fields": `{"name": "x", "type": "list"}`,
		"elements of a page":    `{"name": "more", "type": "elements"}`,
	} {
		types := `{"types": {"board": {"title": "Board", "fields": [` + body + `]}}, "version": "` +
			typesVersionOf(t, site.handler("editorial"), "club") + `"}`
		if w := do(site.handler("editorial"), "PUT", "/_camus/api/extensions/club/types", types, asAdmin); w.Code != 422 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

// A type without a view shows a list of entries with an image as cards, the first text the heading of each, and one of
// short values as a table; a list in an entry is shown in it.
func TestAListOfEntriesIsShownAsCardsOrAsATable(t *testing.T) {
	site := boardEnv(t)
	body := do(site.handler("editorial"), "GET", "/board", asEditor, viewing).Body.String()
	for _, want := range []string{
		`<h2>Members</h2>`, `<h3 style="margin:.25em 0 0">Anna Berg</h3>`, `<h3 style="margin:.25em 0 0">Ben Ortiz</h3>`,
		`<span style="font-weight:600">Role:</span> <span>Chair</span>`, `<img`,
		`<span style="font-weight:600">Links</span>`, `<a href="https://anna.example">anna.example</a>`,
		`<h2>Opening hours</h2>`, `<th scope="col"`, `>Day</th>`, `<td `, `<span>Monday</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page misses %q:\n%s", want, body)
		}
	}
	if !inOrder(body, "Members", "Anna Berg", "Chair", "Homepage", "Ben Ortiz", "Opening hours", "Monday") {
		t.Errorf("not in the order of the definition and of the entries:\n%s", body)
	}
	if strings.Contains(body, "data-camus-") {
		t.Errorf("marks without editing:\n%s", body)
	}
	// while editing, the lists, their entries and the values in them carry their marks
	body = do(site.handler("editorial"), "GET", "/board", asEditor).Body.String()
	for _, want := range []string{
		`data-camus-field="fields.members" data-camus-kind="list" data-camus-value="[`,
		`data-camus-item="fields.members.1"`,
		`data-camus-field="fields.members.0.name" data-camus-kind="text"`,
		`data-camus-field="fields.members.0.photo" data-camus-kind="image"`,
		`data-camus-field="fields.members.0.links" data-camus-kind="list"`,
		`data-camus-item="fields.members.0.links.0"`,
		`data-camus-field="fields.members.0.links.0.text" data-camus-kind="text"`,
		`data-camus-item="fields.hours.0"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page being edited misses %q:\n%s", want, body)
		}
	}
	// the search finds the words of the entries
	var found struct {
		Hits []struct{ Path string }
	}
	eventually(t, "the search finds the role of an entry", func() bool {
		decodeJSON(t, do(site.handler("editorial"), "GET", "/_camus/api/search?q=Treasurer", asEditor), &found)
		return len(found.Hits) == 1 && found.Hits[0].Path == "/sites/demo/board.yaml"
	})
}

// A translation holds the texts of the entries of its original by their ids; it shows the entries of the original,
// in its order and with its photos and names, with its own texts. Only those are edited in the page, at their place
// in the translation; which entries there are is the original's.
func TestATranslationHasTheTextsOfTheEntriesByTheirIDs(t *testing.T) {
	site := boardEnv(t)
	editorial := site.handler("editorial")
	w := do(editorial, "POST", "/_camus/api/translations", `{"source": "/sites/demo/board.yaml", "lang": "de", "target": "/de/vorstand"}`, asEditor)
	if w.Code != 201 {
		t.Fatalf("translate: %d %s", w.Code, w.Body)
	}
	made := site.read("sites/demo/de/vorstand.yaml")
	for _, want := range []string{"- id: anna\n    role: Chair\n    links:\n    - id: home\n      text: Homepage",
		"- id: bene\n    role: Treasurer", "- id: mond\n    day: Monday"} {
		if !strings.Contains(made, want) {
			t.Errorf("the translation lacks %q:\n%s", want, made)
		}
	}
	if strings.Contains(made, "Anna Berg") || strings.Contains(made, "logo.svg") || strings.Contains(made, "anna.example") {
		t.Errorf("the names, photos and addresses are the original's:\n%s", made)
	}
	site.write("sites/demo/de/vorstand.yaml", strings.NewReplacer("role: Chair", "role: Vorsitzende",
		"- id: bene\n    role: Treasurer", "- id: gone\n    role: Ehemalig\n  - id: bene\n    role: Kassenwart").
		Replace(made))
	body := do(editorial, "GET", "/de/vorstand", asEditor).Body.String()
	for _, want := range []string{
		`Anna Berg`, `Vorsitzende`, `Kassenwart`, `<img`,
		// the role of Ben is the second entry of the page and the third of the translation
		`data-camus-field="fields.members.2.role" data-camus-kind="text"`,
		`data-camus-field="fields.members.0.role" data-camus-kind="text"`,
		`data-camus-field="fields.members.0.links.0.text" data-camus-kind="text"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the translation misses %q:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{"Ehemalig", `data-camus-field="fields.members"`, `data-camus-item=`,
		`data-camus-field="fields.members.0.name"`, `data-camus-field="fields.members.0.photo"`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("the translation shows %q:\n%s", unwanted, body)
		}
	}
	// a new photo is the same in every language; a new member brings texts to translate
	outdated := func() bool {
		var doc struct {
			Translation struct{ Original map[string]any }
		}
		_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/models/sites/demo/de/vorstand.yaml", asEditor).Body.Bytes(), &doc)
		return doc.Translation.Original["outdated"] == true
	}
	site.write("sites/demo/board.yaml", strings.Replace(boardPage, "photo: ref:/media/logo.svg", "photo: ref:/media/x.svg", 1))
	if outdated() {
		t.Error("a photo changes nothing for the translation")
	}
	site.write("sites/demo/board.yaml", boardPage+"    - {id: carl, name: Carl, role: Secretary}\n")
	if !outdated() {
		t.Error("a new entry brings a text to translate")
	}
	var doc struct {
		Translation struct {
			Original struct {
				Shared struct {
					Lists map[string]struct {
						Own   []string
						Lists map[string]struct{ Own []string }
					}
				}
			}
		}
	}
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/models/sites/demo/de/vorstand.yaml", asEditor).Body.Bytes(), &doc)
	if lists := doc.Translation.Original.Shared.Lists; strings.Join(lists["members"].Own, ",") != "role" ||
		strings.Join(lists["members"].Lists["links"].Own, ",") != "text" {
		t.Errorf("the editor learns what the translation has of its own in the entries: %+v", lists)
	}
}

// The page sends a whole list of entries when it adds, moves or removes one; an entry that comes without an id, as
// an agent or a person writing the YAML may send it, gets one on saving.
func TestEntriesAreChangedAsAListAndGetTheirIDs(t *testing.T) {
	site := boardEnv(t)
	editorial := site.handler("editorial")
	patch := `{"set": [{"path": "fields.hours", "value": [{"id": "tues", "day": "Tuesday", "time": "10–14"},` +
		`{"id": "mond", "day": "Monday", "time": "9–12"}, {"day": "Friday", "time": "8–10"}]}]}`
	if w := do(editorial, "PATCH", "/_camus/api/models/sites/demo/board.yaml", patch, asEditor); w.Code != 200 {
		t.Fatalf("patch: %d %s", w.Code, w.Body)
	}
	got := site.read("sites/demo/board.yaml")
	if !inOrder(got, "id: tues", "day: Tuesday", "id: mond", "day: Friday") ||
		!regexp.MustCompile(`- id: [a-z][a-z0-9]{3,15}\n\s+day: Friday`).MatchString(got) {
		t.Errorf("the list as sent, every entry with an id:\n%s", got)
	}
	if !strings.Contains(got, "members:\n    - id: anna\n      name: Anna Berg") {
		t.Errorf("the other list stays as it was written:\n%s", got)
	}
	page := "type: board\ntitle: Board\nfields:\n  members:\n    - name: Dora\n      role: Secretary\n"
	body, _ := json.Marshal(map[string]any{"yaml": page})
	if w := do(editorial, "PUT", "/_camus/api/models/sites/demo/board.yaml", string(body), asEditor); w.Code != 200 {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	if got := site.read("sites/demo/board.yaml"); !strings.Contains(got, "  members:\n    - id: ") ||
		!strings.Contains(got, "      name: Dora\n      role: Secretary\n") {
		t.Errorf("an entry written without an id gets one, first:\n%s", got)
	}
	if err := site.publishAll(); err != nil {
		t.Errorf("publishable with its ids: %v", err)
	}
}
