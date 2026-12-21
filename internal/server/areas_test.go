package server_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// An extension with a type whose sidebar the pages below inherit (an area: a field of type "elements" with inherit),
// and a home page, a section and pages below it, each taking something else of it.
func areasEnv(t *testing.T) *env {
	t.Helper()
	site := newEnv(t)
	site.write("extensions/margin/extension.yaml", "title: Margin\nversion: 1.0.0\ndescription: A page with a sidebar.\n")
	site.write("extensions/margin/types.yaml", `types:
  margined:
    title: Page with a margin
    fields:
      - {name: body, label: Text, type: blocks}
      - {name: sidebar, label: Sidebar, type: elements, inherit: true}
`)
	site.write("extensions/margin/templates/margined.full.gohtml", `<h1>{{.Model.Title}}</h1>
{{$sidebar := .Env.Area "sidebar"}}{{if or $sidebar .Env.Editing}}<aside class="margin"{{.Env.ElementList "fields.sidebar"}}>{{.Env.Elements $sidebar "fields.sidebar"}}</aside>{{end}}
{{if or .Model.Fields.elements .Env.Editing}}<div class="main"{{.Env.ElementList "fields.elements"}}>{{.Env.Elements .Model.Fields.elements "fields.elements"}}</div>{{end}}
`)
	site.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  extensions: [margin]\n")
	site.write("sites/demo/index.yaml", `type: margined
title: Start
fields:
  sidebar:
    - {type: text, id: aaaa1, body: From the start}
    - {type: text, id: bbbb2, body: Second from the start}
`)
	site.write("sites/demo/section/index.yaml", `type: margined
title: Section
meta:
  inherit: {sidebar: {hide: [bbbb2]}}
fields:
  sidebar:
    - {type: text, id: cccc3, body: From the section}
`)
	site.write("sites/demo/section/page.yaml", `type: margined
title: Page   # stays
fields:
  sidebar:
    - {type: text, id: dddd4, body: Its own}
  elements:
    - {type: text, body: In the main area}
`)
	site.write("sites/demo/section/alone.yaml", "type: margined\ntitle: Alone\nmeta:\n  inherit: {sidebar: false}\nfields:\n  sidebar:\n    - {type: text, id: eeee5, body: Only here}\n")
	site.write("sites/demo/section/hiding.yaml", "type: margined\ntitle: Hiding\nmeta:\n  inherit: {sidebar: {hide: [aaaa1]}}\n")
	return site
}

// the texts of the sidebar of a page, in order
var sidebarTexts = regexp.MustCompile(`(From the start|Second from the start|From the section|Its own|Only here)`)

func sidebarOf(body string) []string {
	start := strings.Index(body, `<aside class="margin"`)
	if start < 0 {
		return nil
	}
	end := strings.Index(body[start:], "</aside>")
	return sidebarTexts.FindAllString(body[start:start+end], -1)
}

func TestAPageInheritsTheSidebarOfThePagesAbove(t *testing.T) {
	e := areasEnv(t)
	editorial := e.handler("editorial")
	view := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_edit", Value: "0"}) }
	for path, want := range map[string][]string{
		"/":               {"From the start", "Second from the start"},
		"/section":        {"From the start", "From the section"},            // hides the home page's second, adds its own
		"/section/page":   {"From the start", "From the section", "Its own"}, // what the section shows, then its own
		"/section/alone":  {"Only here"},                                     // takes nothing
		"/section/hiding": {"From the section"},                              // hides one, has none of its own
	} {
		body := do(editorial, "GET", path, asEditor, view).Body.String()
		if got := sidebarOf(body); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%s shows %v, want %v", path, got, want)
		}
		if strings.Contains(body, "data-camus") {
			t.Errorf("%s: no marks outside editing", path)
		}
	}

	// While editing: the inherited elements say where they come from and carry no marks of their own; the hidden ones
	// are there, marked, so that they can come back; the page's own are elements of its list.
	edited := do(editorial, "GET", "/section/hiding", asEditor).Body.String()
	for _, want := range []string{
		`<aside class="margin" data-camus-elements="fields.sidebar" data-camus-inherits="on">`,
		`data-camus-inherited="aaaa1" data-camus-list="fields.sidebar" data-camus-from="/" data-camus-from-title="Start" data-camus-from-path="/sites/demo/index.yaml" data-camus-hidden=""`,
		`data-camus-inherited="cccc3" data-camus-list="fields.sidebar" data-camus-from="/section" data-camus-from-title="Section" data-camus-from-path="/sites/demo/section/index.yaml">`,
	} {
		if !strings.Contains(edited, want) {
			t.Errorf("the edited page lacks %s:\n%s", want, edited)
		}
	}
	if strings.Contains(edited, "Second from the start") {
		t.Error("what the section hides is gone below it, also while editing")
	}
	if inherited := edited[strings.Index(edited, `data-camus-inherited="cccc3"`):]; strings.Contains(inherited[:strings.Index(inherited, "</div>")], "data-camus-element=") {
		t.Error("an inherited element has no marks of its own: it belongs to another page")
	}
	own := do(editorial, "GET", "/section/page", asEditor).Body.String()
	if !strings.Contains(own, `data-camus-element="fields.sidebar.0"`) || !strings.Contains(own, `data-camus-elements="fields.elements"`) {
		t.Errorf("the own elements and the other area are marked:\n%s", own)
	}
	if off := do(editorial, "GET", "/section/alone", asEditor).Body.String(); !strings.Contains(off, `data-camus-inherits="off"`) {
		t.Error("a page that takes nothing says so")
	}
}

func TestTheElementsOfAnAreaAndWhatAPageTakesOfIt(t *testing.T) {
	site := areasEnv(t)
	editorial := site.handler("editorial")
	const file = "sites/demo/section/page.yaml"
	call := func(body map[string]any) (int, map[string]any) {
		body["path"] = "/" + file
		return elementsCall(t, editorial, body)
	}
	idAfterType := regexp.MustCompile(`- type: text\n {6}id: ([a-z0-9]{6})\n`)

	// a new element of the sidebar gets an id; one moved there from the main area too
	if code, res := call(map[string]any{"list": "fields.sidebar", "op": "insert", "index": 1, "element": map[string]any{"type": "text", "body": "New"}}); code != 200 {
		t.Fatalf("insert: %d %v", code, res)
	}
	if code, res := call(map[string]any{"list": "fields.elements", "op": "move", "index": 0, "to_list": "fields.sidebar", "to": 0}); code != 200 {
		t.Fatalf("move into another area: %d %v", code, res)
	}
	page := site.read(file)
	if ids := idAfterType.FindAllStringSubmatch(page, -1); len(ids) != 2 || !strings.Contains(page, "id: dddd4") || !strings.Contains(page, "title: Page   # stays") {
		t.Errorf("new and moved elements of the sidebar get an id, the rest stays:\n%s", page)
	}
	if strings.Index(page, "In the main area") > strings.Index(page, "Its own") ||
		!strings.Contains(page, "elements: []") {
		t.Errorf("the element moved to the top of the sidebar:\n%s", page)
	}

	// hide, show, inherit nothing, everything again: the metadata "inherit"
	for _, step := range []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"list": "fields.sidebar", "op": "hide", "id": "aaaa1"}, "meta:\n  inherit:\n    sidebar:\n      hide:\n        - aaaa1\n"},
		{map[string]any{"list": "fields.sidebar", "op": "hide", "id": "cccc3"}, "        - aaaa1\n        - cccc3\n"},
		{map[string]any{"list": "fields.sidebar", "op": "show", "id": "aaaa1"}, "      hide:\n        - cccc3\n"},
		{map[string]any{"list": "fields.sidebar", "op": "inherit", "inherit": false}, "  inherit:\n    sidebar: false\n"},
	} {
		if code, res := call(step.body); code != 200 || !strings.Contains(site.read(file), step.want) {
			t.Fatalf("%v: %d %v\n%s", step.body, code, res, site.read(file))
		}
	}
	if code, _ := call(map[string]any{"list": "fields.sidebar", "op": "hide", "id": "aaaa1"}); code != 400 {
		t.Error("nothing to hide where nothing is inherited")
	}
	if code, res := call(map[string]any{"list": "fields.sidebar", "op": "inherit", "inherit": true}); code != 200 || strings.Contains(site.read(file), "inherit") {
		t.Errorf("everything again: the metadata goes: %d %v\n%s", code, res, site.read(file))
	}

	// only an area that is inherited has these; only an area of the type is one
	for name, body := range map[string]map[string]any{
		"not inherited": {"list": "fields.elements", "op": "hide", "id": "aaaa1"},
		"no area":       {"list": "fields.body", "op": "insert", "index": 0, "element": map[string]any{"type": "text"}},
		"bad id":        {"list": "fields.sidebar", "op": "hide", "id": "X"},
		"no inherit":    {"list": "fields.sidebar", "op": "inherit"},
	} {
		if code, _ := call(body); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
}

// The form asks what the pages above pass on, with the page each element belongs to, and what the page hides.
func TestTheFormLearnsWhatThePagesAbovePassOn(t *testing.T) {
	e := areasEnv(t)
	editorial := e.handler("editorial")
	var res struct {
		Inherit bool `json:"inherit"`
		Entries []struct {
			ID     string `json:"id"`
			Hidden bool   `json:"hidden"`
			From   struct{ Title, Path, URL string }
		} `json:"entries"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/areas/sites/demo/section/hiding.yaml?area=sidebar", asEditor), &res)
	var got []string
	for _, entry := range res.Entries {
		got = append(got, entry.ID+":"+entry.From.Title+":"+map[bool]string{true: "hidden", false: "shown"}[entry.Hidden])
	}
	if !res.Inherit || strings.Join(got, " ") != "aaaa1:Start:hidden cccc3:Section:shown" {
		t.Errorf("what the pages above pass on: %v %v", res.Inherit, got)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/areas/sites/demo/section/alone.yaml?area=sidebar", asEditor), &res)
	if res.Inherit || len(res.Entries) != 2 {
		t.Errorf("a page that takes nothing still learns what it could take: %+v", res)
	}
}
