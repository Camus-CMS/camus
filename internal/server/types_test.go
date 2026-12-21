package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// typesState is what GET /_camus/api/types answers, as far as the tests look at it.
type typesState struct {
	Sources []struct {
		Name     string `json:"name"`
		Editable bool   `json:"editable"`
		Version  string `json:"version"`
		Types    map[string]struct {
			Title  string `json:"title"`
			Fields []struct {
				Name, Label, Type string
				Required          bool
			} `json:"fields"`
		} `json:"types"`
		Extend map[string]struct {
			Fields []struct{ Name, Label, Type string } `json:"fields"`
		} `json:"extend"`
		UsedBy []string `json:"used_by"`
	} `json:"sources"`
	Pages map[string]int `json:"pages"`
}

func loadTypes(t *testing.T, handler http.Handler) typesState {
	t.Helper()
	w := do(handler, "GET", "/_camus/api/types", asEditor)
	var state typesState
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil {
		t.Fatalf("GET types: %d %s", w.Code, w.Body)
	}
	return state
}

// typesVersionOf is the version of the types of the extension name.
func typesVersionOf(t *testing.T, handler http.Handler, name string) string {
	t.Helper()
	for _, source := range loadTypes(t, handler).Sources {
		if source.Name == name {
			return source.Version
		}
	}
	t.Fatalf("no source %s", name)
	return ""
}

const openingTypes = `{"types": {"contact": {"title": "Contact", "fields": [
  {"name": "openings", "label": "Openings", "type": "references", "only": "page", "types": ["opening"]}]},
 "opening": {"title": "Opening", "description": "An open position.",
 "groups": [{"name": "offer", "label": "Offer"}, {"name": "apply", "label": "Applying", "help": "How  to\napply."}],
 "fields": [
  {"name": "location", "label": "Price: \"from\" 5 €", "type": "text", "width": "1/2", "placeholder": "e.g. Town hall"},
  {"name": "employment", "label": "Kind of work", "type": "select", "options": ["part-time", "full-time"],
   "labels": {"full-time": "Full-time", "part-time": "Part-time"}, "width": "1/2"},
  {"name": "hours", "label": "Hours", "type": "number", "min": 1, "max": 60,
   "when": {"employment": ["part-time", "full-time"]}},
  {"name": "teaser", "label": "Short description", "type": "textarea", "help": "Below the title.\nOn cards too.",
   "min_length": 10, "max_length": 160},
  {"name": "reference", "label": "Reference", "type": "text", "group": "apply", "pattern": "[A-Z]{2}-[0-9]{4}",
   "when": {"employment": {"not": ["part-time"]}, "hours": {"more": "10", "less": 40}}},
  {"name": "body", "label": "Text", "type": "blocks"},
  {"name": "contacts", "label": "Contacts", "type": "referring", "of": "contact.openings", "required": true},
  {"name": "elements", "label": "Content elements", "type": "elements"}]}},
 "translations": {"de": {"Kind of work": "Art der Stelle", "yes": "ja"}}, "version": ""}`

const openingYAML = `# Made in the editorial UI (Extensions → Types), which writes this file anew on every change.
types:
  contact:
    title: Contact
    fields:
      - {name: openings, label: Openings, type: references, only: page, types: [opening]}
  opening:
    title: Opening
    description: An open position.
    groups:
      - {name: offer, label: Offer}
      - {name: apply, label: Applying, help: How to apply.}
    fields:
      - {name: location, label: "Price: \"from\" 5 €", type: text, width: 1/2, placeholder: e.g. Town hall}
      - {name: employment, label: Kind of work, type: select, options: [part-time, full-time], labels: {part-time: Part-time, full-time: Full-time}, width: 1/2}
      - {name: hours, label: Hours, type: number, min: 1, max: 60, when: {employment: [part-time, full-time]}}
      - {name: teaser, label: Short description, type: textarea, help: Below the title. On cards too., min_length: 10, max_length: 160}
      - {name: reference, label: Reference, type: text, group: apply, pattern: "[A-Z]{2}-[0-9]{4}", when: {employment: {not: part-time}, hours: {more: 10, less: 40}}}
      - {name: body, label: Text, type: blocks}
      - {name: contacts, label: Contacts, type: referring, of: contact.openings}
      - {name: elements, label: Content elements, type: elements}
translations:
  de:
    "Kind of work": Art der Stelle
    "yes": ja
`

func TestAnAdministratorMakesATypeInTheEditorialUI(t *testing.T) {
	site := newEnv(t)
	editorial := site.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/extensions", `{"name": "jobs", "title": "Jobs"}`, asEditor); w.Code != 403 {
		t.Fatalf("an editor makes an extension: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "POST", "/_camus/api/extensions",
		`{"name": "jobs", "title": "Jobs", "description": "Open  positions\nof the club.", "sites": ["demo"]}`, asAdmin)
	if w.Code != 201 {
		t.Fatalf("make the extension: %d %s", w.Code, w.Body)
	}
	// made for a site, it is one of its extensions at once
	if got := site.read("sites/demo/_site.yaml"); !strings.Contains(got, "extensions:\n  - jobs") {
		t.Errorf("_site.yaml of the site it was made for:\n%s", got)
	}
	if got := site.read("extensions/jobs/extension.yaml"); !strings.Contains(got,
		"title: Jobs\nversion: 1.0.0\ndescription: Open positions of the club.\neditable: true\n") {
		t.Errorf("extension.yaml:\n%s", got)
	}
	state := loadTypes(t, editorial)
	if len(state.Sources) != 2 || state.Sources[0].Name != "core" || state.Sources[0].Types["event"].Title == "" ||
		state.Sources[1].Name != "jobs" || !state.Sources[1].Editable || state.Sources[1].Version != "" ||
		!slices.Equal(state.Sources[1].UsedBy, []string{"demo"}) {
		t.Fatalf("the sources of the types: %+v", state.Sources)
	}

	w = do(editorial, "PUT", "/_camus/api/extensions/jobs/types", openingTypes, asAdmin)
	if w.Code != 200 {
		t.Fatalf("save the types: %d %s", w.Code, w.Body)
	}
	if got := site.read("extensions/jobs/types.yaml"); got != openingYAML {
		t.Errorf("types.yaml:\n%s\nwant:\n%s", got, openingYAML)
	}
	state = loadTypes(t, editorial)
	opening := state.Sources[1].Types["opening"]
	if state.Sources[1].Version == "" || len(opening.Fields) != 8 || opening.Fields[0].Label != `Price: "from" 5 €` {
		t.Errorf("the type as it is listed: %+v", state.Sources[1])
	}

	// its pages are made and shown without a view of their own
	site.write("sites/demo/jobs/cook.yaml", "type: opening\ntitle: Cook\nfields:\n  employment: part-time\n  hours: 20\n")
	body := do(editorial, "GET", "/jobs/cook", asEditor, viewing).Body.String()
	if !strings.Contains(body, `>Kind of work</dt><dd style="margin:0">Part-time</dd>`) {
		t.Errorf("the page of the new type:\n%s", body)
	}
	if got := loadTypes(t, editorial).Pages["opening"]; got != 1 {
		t.Errorf("pages of the type: %d", got)
	}
	if err := site.publishAll(); err != nil {
		t.Fatal(err)
	}
}

func TestTheEditorWritesTheTypesOfItsOwnExtensionsOnly(t *testing.T) {
	site := newEnv(t)
	editorial := site.handler("editorial")
	site.write("extensions/club/extension.yaml", "title: Club\nversion: 1.0.0\n")
	site.write("extensions/club/types.yaml", "# written by hand\ntypes:\n  member:\n    title: Member\n    fields: []\n")
	site.write("extensions/bought/extension.yaml", "title: Bought\nversion: 1.0.0\neditable: true\n")
	site.write("extensions/bought/package.yaml", "kind: extension\nname: bought\nversion: 1.0.0\n"+
		"origin: {catalog: catalog.example.org}\n")
	for name, want := range map[string]int{"club": 409, "bought": 409, "missing": 404} {
		if w := do(editorial, "PUT", "/_camus/api/extensions/"+name+"/types", `{"types": {}}`, asAdmin); w.Code != want {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if got := site.read("extensions/club/types.yaml"); !strings.HasPrefix(got, "# written by hand") {
		t.Errorf("the types written by hand changed:\n%s", got)
	}
	for body, want := range map[string]int{
		`{"name": "club", "title": "Club"}`:                       409, // taken
		`{"name": "Club!", "title": "Club"}`:                      400,
		`{"name": "core", "title": "Core"}`:                       400,
		`{"name": "other", "title": "  "}`:                        400,
		`{"name": "other", "title": "Other"}`:                     201,
		`{"name": "more", "title": "More", "sites": ["nowhere"]}`: 404,
	} {
		if w := do(editorial, "POST", "/_camus/api/extensions", body, asAdmin); w.Code != want {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
}

// jobsEnv has an extension made in the editorial UI with a type "opening", which the site demo uses, and two pages of
// it, one with a place and one without.
func jobsEnv(t *testing.T) *env {
	t.Helper()
	site := newEnv(t)
	site.write("extensions/jobs/extension.yaml", "title: Jobs\nversion: 1.0.0\neditable: true\n")
	site.write("extensions/jobs/types.yaml", "types:\n  opening:\n    title: Opening\n    fields:\n"+
		"      - {name: location, label: Place, type: text}\n")
	site.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  extensions: [jobs]\n")
	site.write("sites/demo/jobs/cook.yaml", "type: opening\ntitle: Cook\nfields:\n  location: Harbor\n")
	site.write("sites/demo/jobs/waiter.yaml", "type: opening\ntitle: Waiter\n")
	return site
}

func TestChangingATypeMindsThePagesThatHaveIt(t *testing.T) {
	site := jobsEnv(t)
	editorial := site.handler("editorial")
	save := func(body string) *httptest.ResponseRecorder {
		return do(editorial, "PUT", "/_camus/api/extensions/jobs/types", body, asAdmin)
	}
	version := typesVersionOf(t, editorial, "jobs")
	required := `{"types": {"opening": {"title": "Opening", "fields": [
	  {"name": "location", "label": "Place", "type": "text", "required": true}]}}, "version": "` + version + `"`
	w := save(required + `}`)
	var refusal struct {
		Code  string
		Count int
		Pages []struct{ Site, Path string }
	}
	if w.Code != 409 || json.Unmarshal(w.Body.Bytes(), &refusal) != nil || refusal.Code != "failing" ||
		refusal.Count != 1 || refusal.Pages[0].Path != "/sites/demo/jobs/waiter.yaml" {
		t.Fatalf("a field made required with a page without it: %d %s", w.Code, w.Body)
	}
	if got := site.read("extensions/jobs/types.yaml"); strings.Contains(got, "required") {
		t.Fatalf("saved although refused:\n%s", got)
	}
	if w := save(required + `, "force": true}`); w.Code != 200 {
		t.Fatalf("saved with force: %d %s", w.Code, w.Body)
	}
	if w := save(required + `, "force": true}`); w.Code != 409 || !strings.Contains(w.Body.String(), "stale") {
		t.Errorf("a change on an old version: %d %s", w.Code, w.Body)
	}
	version = typesVersionOf(t, editorial, "jobs")
	for body, want := range map[string]string{
		// the pages of the type would have none
		`{"types": {}, "version": "` + version + `"}`: "in_use",
		// a kind the editor does not offer, content elements in another field, a name of the core, no title
		`{"types": {"opening": {"title": "Opening", "fields": [{"name": "dir", "type": "directory"}]}}, "version": "` +
			version + `"}`: "not one the editor offers",
		`{"types": {"opening": {"title": "Opening", "fields": [{"name": "side", "type": "elements"}]}}, "version": "` +
			version + `"}`: `content elements are in the field \"elements\"`,
		`{"types": {"opening": {"title": "Opening"}, "article": {"title": "Mine"}}, "version": "` + version + `"}`: "Camus has a type of the name",
		`{"types": {"opening": {"title": " "}}, "version": "` + version + `"}`:                                     "a type needs a title",
		// a field added to another type must not be required: the sites that use the extension would fail
		`{"types": {"opening": {"title": "Opening"}}, "extend": {"event": {"fields": [{"name": "price", "type": "text",
		  "required": true}]}}, "version": "` + version + `"}`: "cannot be required",
	} {
		if w := save(body); w.Code < 400 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if got := site.read("extensions/jobs/types.yaml"); !strings.Contains(got, "required: true") {
		t.Errorf("a refused change was saved:\n%s", got)
	}
}

func TestAFieldAddedToATypeWithAViewIsShownWithIt(t *testing.T) {
	site := jobsEnv(t)
	editorial := site.handler("editorial")
	body := `{"types": {"opening": {"title": "Opening", "fields": [{"name": "location", "label": "Place",
	  "type": "text"}]}}, "extend": {"article": {"fields": [{"name": "ticket_url", "label": "Tickets", "type": "url"},
	  {"name": "price", "label": "Price", "type": "text"}]}}, "version": "` + typesVersionOf(t, editorial, "jobs") + `"}`
	if w := do(editorial, "PUT", "/_camus/api/extensions/jobs/types", body, asAdmin); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	// a field another extension adds by hand comes with its views, so it is left to them
	site.write("extensions/notes/extension.yaml", "title: Notes\nversion: 1.0.0\n")
	site.write("extensions/notes/types.yaml", "extend:\n  article:\n    fields:\n"+
		"      - {name: note, label: Note, type: text}\n")
	site.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  extensions: [jobs, notes]\n")
	site.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A\nfields:\n  teaser: Teaser A\n"+
		"  ticket_url: https://tickets.example.org/a\n  price: 12 EUR\n  note: By hand\n")
	page := do(editorial, "GET", "/news/a", asEditor, viewing).Body.String()
	for _, want := range []string{
		`<div class="camus-added-fields"`, `>Price</dt><dd style="margin:0">12 EUR</dd>`,
		`href="https://tickets.example.org/a"`, `>Tickets</a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the article misses %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, "By hand") || !inOrder(page, "Teaser A", "camus-added-fields") {
		t.Errorf("the field added by hand is shown, or the added ones are not after the view:\n%s", page)
	}

	// a view that shows them itself puts them where it wants them, and nothing comes after it
	site.write("themes/plain/theme.yaml", "title: Plain\nversion: 1.0.0\n")
	site.write("themes/plain/templates/default.full.gohtml", `<h1>{{.Model.Title}}</h1>`)
	site.write("themes/plain/templates/article.full.gohtml",
		`<header>{{.Model.Title}}{{.Env.AddedFields .Model}}</header><p>{{.Model.Fields.teaser}}</p>`)
	site.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  theme: plain\n  extensions: [jobs, notes]\n")
	page = do(editorial, "GET", "/news/a", asEditor, viewing).Body.String()
	if strings.Contains(page, "camus-added-fields") || !inOrder(page, "<header>", ">Price</dt>", "</header>",
		"Teaser A") || strings.Count(page, ">Price</dt>") != 1 {
		t.Errorf("the view's own place of the added fields:\n%s", page)
	}
}

func TestTheTypesOfAnExtensionMadeInTheEditorialUIGoLiveWithAPublish(t *testing.T) {
	site := jobsEnv(t)
	if err := site.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := do(site.handler("live"), "GET", "/jobs/cook").Body.String()
	if !strings.Contains(live, `>Place</dt><dd style="margin:0">Harbor</dd>`) {
		t.Errorf("live:\n%s", live)
	}
	if _, err := os.Stat(filepath.Join(site.content, "extensions/jobs/types.yaml")); err != nil {
		t.Fatal(err)
	}
}
