package server_test

import (
	"strings"
	"testing"
)

// teamTypes is a type "team club" as the type editor sends it: a list of teams, each with content elements of its own
// (more, of the elements text and button), an object "office" with notes of every element, and the content elements
// of the page.
const teamTypes = `{"types": {"teamclub": {"title": "Club", "fields": [
  {"name": "teams", "label": "Teams", "type": "list", "fields": [
    {"name": "name", "label": "Team", "type": "text", "required": true},
    {"name": "more", "label": "More", "type": "elements", "types": ["text", "button"]}]},
  {"name": "office", "label": "Office", "type": "object", "fields": [
    {"name": "street", "label": "Street", "type": "text"},
    {"name": "notes", "label": "Notes", "type": "elements"}]},
  {"name": "elements", "label": "Content elements", "type": "elements"}]}}, "version": ""}`

const teamPage = `type: teamclub
title: Club
fields:
  teams:
    - id: juniors
      name: Juniors
      more:
        - {type: text, body: Training on Mondays}
        - {type: button, label: Write to the juniors, link: "mailto:juniors@example.org"}
    - id: seniors
      name: Seniors
  elements:
    - {type: text, body: Welcome to the club}
`

func teamEnv(t *testing.T) *env {
	t.Helper()
	site := newEnv(t)
	editorial := site.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/extensions", `{"name": "club", "title": "Club", "sites": ["demo"]}`,
		asAdmin); w.Code != 201 {
		t.Fatalf("make the extension: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/extensions/club/types", teamTypes, asAdmin); w.Code != 200 {
		t.Fatalf("save the types: %d %s", w.Code, w.Body)
	}
	site.write("sites/demo/club.yaml", teamPage)
	return site
}

// The type editor keeps content elements in an entry and in an object, with the elements their field holds; the page
// shows them in the entry, each with its mark, and the list of each entry and object with its own, also while empty.
func TestAnEntryShowsItsContentElements(t *testing.T) {
	site := teamEnv(t)
	if written := site.read("extensions/club/types.yaml"); !strings.Contains(written,
		"          - {name: more, label: More, type: elements, types: [text, button]}\n") ||
		!strings.Contains(written, "          - {name: notes, label: Notes, type: elements}\n") {
		t.Errorf("types.yaml:\n%s", written)
	}
	editorial := site.handler("editorial")
	edited := do(editorial, "GET", "/club", asEditor).Body.String()
	for _, want := range []string{
		`data-camus-elements="fields.teams.0.more"`, `data-camus-elements="fields.teams.1.more"`,
		`data-camus-elements="fields.office.notes"`,
		`data-camus-element="fields.teams.0.more.1" data-camus-element-type="button"`,
		`data-camus-field="fields.teams.0.more.0.body"`,
	} {
		if !strings.Contains(edited, want) {
			t.Errorf("the edited page misses %q:\n%s", want, edited)
		}
	}
	if strings.Contains(edited, `data-camus-elements="fields.teams"`) {
		t.Error("the list of entries holds no elements itself")
	}
	viewed := do(editorial, "GET", "/club", asEditor, viewing).Body.String()
	if !strings.Contains(viewed, "Training on Mondays") || !strings.Contains(viewed, "Write to the juniors") ||
		strings.Contains(viewed, "data-camus-element") || strings.Contains(viewed, `class="camus-elements"></div>`) {
		t.Errorf("a visitor sees the elements of the entry, and no empty list:\n%s", viewed)
	}
}

// The page changes the elements of an entry and of an object as those of an area: added, moved from one entry into
// another, from the page into an entry; an object that has none gets them. What the field does not hold, and what is
// no list of elements, is refused. Publishing checks them, and the search finds their words.
func TestTheElementsOfAnEntryAreChangedInThePage(t *testing.T) {
	site := teamEnv(t)
	editorial := site.handler("editorial")
	call := func(body map[string]any) (int, map[string]any) {
		body["path"] = "/sites/demo/club.yaml"
		return elementsCall(t, editorial, body)
	}
	steps := []struct {
		what string
		body map[string]any
		want []string
	}{
		{"into the empty list of an entry",
			map[string]any{"list": "fields.teams.1.more", "op": "insert", "index": 0,
				"element": map[string]any{"type": "text", "body": "Training on Thursdays"}},
			[]string{"      name: Seniors\n      more:\n        - type: text\n          body: Training on Thursdays\n"}},
		{"from one entry into another",
			map[string]any{"list": "fields.teams.0.more", "op": "move", "index": 1, "to_list": "fields.teams.1.more",
				"to": 1},
			[]string{"      name: Juniors\n      more:\n        - type: text\n          body: Training on Mondays\n" +
				"    - id: seniors\n", "body: Training on Thursdays\n        - type: button\n"}},
		{"from the page into an entry",
			map[string]any{"list": "fields.elements", "op": "move", "index": 0, "to_list": "fields.teams.0.more",
				"to": 0},
			[]string{"  elements: []\n", "      more:\n        - type: text\n          body: Welcome to the club\n"}},
		{"into an object the page does not have yet",
			map[string]any{"list": "fields.office.notes", "op": "insert", "index": 0,
				"element": map[string]any{"type": "text", "body": "Open on Tuesdays"}},
			[]string{"  office:\n    notes:\n      - type: text\n        body: Open on Tuesdays\n"}},
	}
	for _, step := range steps {
		code, res := call(step.body)
		page := site.read("sites/demo/club.yaml")
		if code != 200 {
			t.Fatalf("%s: %d %v", step.what, code, res)
		}
		for _, want := range step.want {
			if !strings.Contains(page, want) {
				t.Errorf("%s: the page lacks %q:\n%s", step.what, want, page)
			}
		}
	}

	before := site.read("sites/demo/club.yaml")
	for name, tc := range map[string]struct {
		body map[string]any
		code int
		want string
	}{
		"an element the field does not hold": {map[string]any{"list": "fields.teams.0.more", "op": "insert",
			"index": 0, "element": map[string]any{"type": "divider"}}, 422, "unknown element type"},
		"no such entry": {map[string]any{"list": "fields.teams.5.more", "op": "remove", "index": 0}, 400,
			"no entry 5"},
		"a text of an entry": {map[string]any{"list": "fields.teams.0.name", "op": "remove", "index": 0}, 400,
			"no list of content elements"},
		"the list of entries": {map[string]any{"list": "fields.teams", "op": "remove", "index": 0}, 400,
			"no list of content elements"},
		"an entry by its id": {map[string]any{"list": "fields.teams.juniors.more", "op": "remove", "index": 0}, 400,
			"no list of content elements"},
	} {
		code, res := call(tc.body)
		if code != tc.code || !strings.Contains(string(mustJSON(res)), tc.want) {
			t.Errorf("%s: want %d containing %q, got %d %v", name, tc.code, tc.want, code, res)
		}
	}
	if site.read("sites/demo/club.yaml") != before {
		t.Error("a refused change leaves the page as it was")
	}

	site.write("sites/demo/club.yaml", strings.Replace(before, "body: Open on Tuesdays", "title: x", 1))
	if err := site.publishAll(); err == nil || !strings.Contains(err.Error(), `Notes\"[0] (text): \"Text\" is required`) {
		t.Errorf("publishing checks the elements of an object: %v", err)
	}
	site.write("sites/demo/club.yaml", before)
	site.write("sites/demo/suche.yaml", "type: search\ntitle: Search\n")
	if err := site.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := site.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })
	if found := do(live, "GET", "/suche?q=thursdays").Body.String(); !strings.Contains(found, `href="/club"`) {
		t.Errorf("the search finds the words of the elements of an entry:\n%s", found)
	}
}

// A translation has the elements of an entry of its own, entry by entry: the page marks them, and their list, at
// their place in its file, where the entries may stand in another order. An entry whose elements the translation does
// not have yet shows those of the original, without marks: they are not in its file.
func TestATranslationHasTheElementsOfAnEntryOfItsOwn(t *testing.T) {
	site := teamEnv(t)
	site.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [en, de]\n")
	translation := "type: teamclub\ntitle: Verein\nmeta:\n  translation_of: ref:/club\nfields:\n  teams:\n" +
		"    - id: seniors\n      name: Senioren\n    - id: juniors\n      name: Junioren\n      more:\n" +
		"        - {type: text, body: Training montags}\n"
	site.write("sites/demo/de/verein.yaml", translation)
	editorial := site.handler("editorial")
	body := do(editorial, "GET", "/de/verein", asEditor).Body.String()
	for _, want := range []string{
		"Training montags",
		// the juniors are the first team of the page and the second of the translation
		`data-camus-elements="fields.teams.1.more"`, `data-camus-element="fields.teams.1.more.0"`,
		`data-camus-field="fields.teams.1.more.0.body"`, `data-camus-elements="fields.teams.0.more"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the translation misses %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Training on Mondays") {
		t.Error("the translation shows its own elements")
	}

	site.write("sites/demo/de/verein.yaml", strings.Replace(translation,
		"      more:\n        - {type: text, body: Training montags}\n", "", 1))
	body = do(editorial, "GET", "/de/verein", asEditor).Body.String()
	if !strings.Contains(body, "Training on Mondays") {
		t.Errorf("without elements of its own the translation shows the original's:\n%s", body)
	}
	for _, unwanted := range []string{`data-camus-elements="fields.teams.1.more"`, `data-camus-element="fields.teams.`,
		`data-camus-field="fields.teams.1.more`, `data-camus-field="fields.teams.0.more`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("the elements of the original carry no mark %q:\n%s", unwanted, body)
		}
	}
}
