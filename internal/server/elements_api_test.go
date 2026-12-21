package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

const startPage = `# comment on top
type: page
title: Start   # title
fields:
  body: Hello   # text
  elements:
    - {type: text, body: one}
    - type: columns
      layout: "1:1"
      columns:
        - elements:
            - {type: text, body: left}
        - elements: []
  related: ["ref:/news/a"]   # after
`

// elementsCall posts one change to the elements endpoint as an editor.
func elementsCall(t *testing.T, h http.Handler, body map[string]any, opts ...any) (int, map[string]any) {
	t.Helper()
	data, _ := json.Marshal(body)
	args := append([]any{string(data), asEditor}, opts...)
	w := do(h, "POST", "/_camus/api/elements", args...)
	return w.Code, jsonBody(t, w)
}

func start(extra map[string]any) map[string]any {
	body := map[string]any{"path": "/sites/demo/start.yaml", "list": "fields.elements"}
	for k, v := range extra {
		body[k] = v
	}
	return body
}

func TestElementsEndpointChangesTheListAndKeepsTheRestOfThePage(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")

	code, res := elementsCall(t, editorial, start(map[string]any{"op": "insert", "index": 0, "element": map[string]any{"type": "article-list", "source": "/news", "limit": 3, "layout": "cards"}}))
	if code != 200 || res["comments_preserved"] != true {
		t.Fatalf("insert: %d %v", code, res)
	}
	page := env.read("sites/demo/start.yaml")
	for _, kept := range []string{"# comment on top\n", "title: Start   # title\n", "  body: Hello   # text\n", `  related: ["ref:/news/a"]   # after` + "\n"} {
		if !strings.Contains(page, kept) {
			t.Errorf("everything outside the elements stays byte for byte, lost %q:\n%s", kept, page)
		}
	}
	first := strings.TrimPrefix(between(page, "  elements:\n", "    - type: text"), "  elements:\n")
	if !strings.HasPrefix(first, "    - type: article-list\n") || !strings.Contains(first, "      source: /news\n") || !strings.Contains(first, "      limit: 3\n") || !strings.Contains(first, "      layout: cards\n") {
		t.Errorf("the new element comes first, with its type on top, written in block style:\n%s", page)
	}

	// move it behind the text, then change its settings: a number, a text, and a removal
	if code, res = elementsCall(t, editorial, start(map[string]any{"op": "move", "index": 0, "to": 1})); code != 200 {
		t.Fatalf("move: %d %v", code, res)
	}
	if page = env.read("sites/demo/start.yaml"); strings.Index(page, "body: one") > strings.Index(page, "type: article-list") {
		t.Errorf("the posts element moved behind the text:\n%s", page)
	}
	if code, res = elementsCall(t, editorial, start(map[string]any{"op": "set", "index": 1, "values": map[string]any{"limit": 5, "title": "Latest", "layout": nil}})); code != 200 {
		t.Fatalf("set: %d %v", code, res)
	}
	page = env.read("sites/demo/start.yaml")
	if !strings.Contains(page, "limit: 5") || !strings.Contains(page, "title: Latest") || strings.Contains(page, "layout: cards") || !strings.Contains(page, "source: /news") {
		t.Errorf("settings changed, one removed, the others kept:\n%s", page)
	}
	if code, res = elementsCall(t, editorial, start(map[string]any{"op": "remove", "index": 1})); code != 200 || strings.Contains(env.read("sites/demo/start.yaml"), "type: article-list") {
		t.Errorf("remove: %d %v", code, res)
	}
	// the page is still the page it was: the other parts are intact after four changes
	if page = env.read("sites/demo/start.yaml"); !strings.Contains(page, "body: one") || !strings.Contains(page, "body: left") || !strings.Contains(page, "# after") {
		t.Errorf("after four changes:\n%s", page)
	}
}

// The copy of a pattern goes into a page as several elements at once, and a pattern detached from a page puts its
// elements in the place of the element that showed it: in their order, each with its type on top.
func TestElementsEndpointInsertsSeveralAndReplacesOneBySeveral(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	copies := []any{map[string]any{"body": "first copy", "type": "text"}, map[string]any{"type": "divider"}}
	if code, res := elementsCall(t, editorial, start(map[string]any{"op": "insert", "index": 1, "elements": copies})); code != 200 {
		t.Fatalf("insert several: %d %v", code, res)
	}
	if got := outline(t, env.read("sites/demo/start.yaml")); got != "one, first copy, <nil>, [left | ]" {
		t.Errorf("both copies after the first element, in their order: %s", got)
	}
	if page := env.read("sites/demo/start.yaml"); !strings.Contains(page, "    - type: text\n      body: first copy\n") {
		t.Errorf("each with its type on top:\n%s", page)
	}

	shown := []any{map[string]any{"type": "text", "body": "detached"}, map[string]any{"type": "text", "body": "too"}}
	if code, res := elementsCall(t, editorial, start(map[string]any{"op": "replace", "index": 2, "elements": shown})); code != 200 {
		t.Fatalf("replace: %d %v", code, res)
	}
	page := env.read("sites/demo/start.yaml")
	if got := outline(t, page); got != "one, first copy, detached, too, [left | ]" || strings.Contains(page, "divider") {
		t.Errorf("the divider gave its place to the two texts, in their order: %s\n%s", got, page)
	}
	for name, body := range map[string]map[string]any{
		"replace without elements": {"op": "replace", "index": 0},
		"replace beyond the list":  {"op": "replace", "index": 9, "elements": shown},
		"an element without type":  {"op": "insert", "index": 0, "elements": []any{map[string]any{"type": "text"}, "text"}},
	} {
		if code, _ := elementsCall(t, editorial, start(body)); code != 400 {
			t.Errorf("%s is refused: %d", name, code)
		}
	}
	if env.read("sites/demo/start.yaml") != page {
		t.Error("a refused change leaves the page as it was")
	}
}

func TestElementsInColumnsAndAChangeOfLayoutLosesNothing(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	column := func(i int) string { return "fields.elements.1.columns." + string(rune('0'+i)) + ".elements" }

	if code, res := elementsCall(t, editorial, start(map[string]any{"list": column(1), "op": "insert", "index": 0, "element": map[string]any{"type": "event-list", "source": "/events", "limit": 2}})); code != 200 {
		t.Fatalf("insert into the second column: %d %v", code, res)
	}
	page := env.read("sites/demo/start.yaml")
	if !strings.Contains(between(page, "- elements:\n", "related"), "type: event-list") || strings.Index(page, "body: left") > strings.Index(page, "type: event-list") {
		t.Errorf("the events element is in the second column:\n%s", page)
	}
	// three columns: a third appears (empty); put something in it, then go back to two: nothing may be lost
	if code, res := elementsCall(t, editorial, start(map[string]any{"op": "set", "index": 1, "values": map[string]any{"layout": "1:1:1"}})); code != 200 {
		t.Fatalf("layout: %d %v", code, res)
	}
	if got := strings.Count(env.read("sites/demo/start.yaml"), "- elements"); got != 3 {
		t.Errorf("three columns now: %d", got)
	}
	if code, res := elementsCall(t, editorial, start(map[string]any{"list": column(2), "op": "insert", "index": 0, "element": map[string]any{"type": "text", "body": "third"}})); code != 200 {
		t.Fatalf("third column: %d %v", code, res)
	}
	if code, res := elementsCall(t, editorial, start(map[string]any{"op": "set", "index": 1, "values": map[string]any{"layout": "2:1"}})); code != 200 {
		t.Fatalf("back to two: %d %v", code, res)
	}
	page = env.read("sites/demo/start.yaml")
	if strings.Count(page, "- elements") != 2 || !strings.Contains(page, "body: third") || !strings.Contains(page, "type: event-list") || !strings.Contains(page, "body: left") {
		t.Errorf("two columns, and the content of the removed third column moved into the last one:\n%s", page)
	}
	if strings.Index(page, "type: event-list") > strings.Index(page, "body: third") {
		t.Errorf("the moved element comes after what was already in that column:\n%s", page)
	}
	// a new columns element gets the matching number of columns even if the client sends none
	if code, res := elementsCall(t, editorial, start(map[string]any{"op": "insert", "index": 0, "element": map[string]any{"type": "columns", "layout": "1:2:1"}})); code != 200 {
		t.Fatalf("columns without columns: %d %v", code, res)
	}
	if got := strings.Count(env.read("sites/demo/start.yaml"), "- elements: []"); got < 3 {
		t.Errorf("a 1:2:1 element has three columns of its own: %d", got)
	}
}

// outline shows the elements of a page in short: a text by its body, columns in brackets with "|" between them
// ("one, [left | ]").
func outline(t *testing.T, page string) string {
	t.Helper()
	var doc struct {
		Fields struct {
			Elements []any `yaml:"elements"`
		} `yaml:"fields"`
	}
	if err := yaml.Unmarshal([]byte(page), &doc); err != nil {
		t.Fatalf("the page cannot be read: %v\n%s", err, page)
	}
	var list func([]any) string
	list = func(items []any) string {
		var parts []string
		for _, item := range items {
			element, _ := item.(map[string]any)
			columns, _ := element["columns"].([]any)
			if element["type"] != "columns" {
				parts = append(parts, fmt.Sprint(element["body"]))
				continue
			}
			var inner []string
			for _, column := range columns {
				elements, _ := column.(map[string]any)["elements"].([]any)
				inner = append(inner, list(elements))
			}
			parts = append(parts, "["+strings.Join(inner, " | ")+"]")
		}
		return strings.Join(parts, ", ")
	}
	return list(doc.Fields.Elements)
}

func TestElementsMoveFromOneListIntoAnother(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	column := func(element, i int) string { return fmt.Sprintf("fields.elements.%d.columns.%d.elements", element, i) }
	for _, step := range []struct {
		what string
		body map[string]any
		want string
	}{
		// the lists are addressed as they are before the move
		{"from one column into the other", start(map[string]any{"list": column(1, 0), "op": "move", "index": 0, "to_list": column(1, 1), "to": 0}), "one, [ | left]"},
		{"from the page into a column of a later element", start(map[string]any{"op": "move", "index": 0, "to_list": column(1, 1), "to": 1}), "[ | left, one]"},
		{"out of a column onto the page", start(map[string]any{"list": column(0, 1), "op": "move", "index": 1, "to_list": "fields.elements", "to": 1}), "[ | left], one"},
		{"into an empty column", start(map[string]any{"op": "move", "index": 1, "to_list": column(0, 0), "to": 0}), "[one | left]"},
		{"the same list named twice is a move within it", start(map[string]any{"list": column(0, 1), "op": "move", "index": 0, "to_list": column(0, 1), "to": 0}), "[one | left]"},
	} {
		code, res := elementsCall(t, editorial, step.body)
		if got := outline(t, env.read("sites/demo/start.yaml")); code != 200 || got != step.want {
			t.Fatalf("%s: %d %v\nwant %s\ngot  %s", step.what, code, res, step.want, got)
		}
	}
	if page := env.read("sites/demo/start.yaml"); !strings.Contains(page, "# comment on top\n") || !strings.Contains(page, "title: Start   # title\n") {
		t.Errorf("the rest of the page stays as it was:\n%s", page)
	}

	before := env.read("sites/demo/start.yaml")
	for name, tc := range map[string]struct {
		body map[string]any
		code int
		want string
	}{
		"into itself":     {start(map[string]any{"op": "move", "index": 0, "to_list": column(0, 1), "to": 0}), 400, "into itself"},
		"behind the end":  {start(map[string]any{"list": column(0, 0), "op": "move", "index": 0, "to_list": column(0, 1), "to": 2}), 400, "cannot move"},
		"no such element": {start(map[string]any{"list": column(0, 0), "op": "move", "index": 3, "to_list": column(0, 1), "to": 0}), 400, "no element 3"},
		"not a list":      {start(map[string]any{"op": "move", "index": 0, "to_list": "fields.body", "to": 0}), 400, `no list of content elements at \"fields.body\"`},
		"no such column":  {start(map[string]any{"list": column(0, 0), "op": "move", "index": 0, "to_list": column(0, 4), "to": 0}), 400, "no column 4"},
	} {
		code, res := elementsCall(t, editorial, tc.body)
		if code != tc.code || !strings.Contains(string(mustJSON(res)), tc.want) {
			t.Errorf("%s: want %d containing %q, got %d %v", name, tc.code, tc.want, code, res)
		}
	}
	if env.read("sites/demo/start.yaml") != before {
		t.Error("a refused move leaves the page as it was")
	}

	// Columns go into a column once: columns that hold columns stay on the page.
	nested := "type: page\ntitle: S\nfields:\n  elements:\n" +
		"    - {type: columns, layout: \"1:1\", columns: [{elements: []}, {elements: []}]}\n" +
		"    - {type: columns, layout: \"1:1\", columns: [{elements: [{type: columns, layout: \"1:1\", columns: [{elements: []}, {elements: []}]}]}, {elements: []}]}\n"
	env.write("sites/demo/start.yaml", nested)
	code, res := elementsCall(t, editorial, start(map[string]any{"op": "move", "index": 1, "to_list": column(0, 0), "to": 0}))
	if code != 422 || !strings.Contains(string(mustJSON(res)), "nested one level deep") {
		t.Errorf("columns with columns inside a column: %d %v", code, res)
	}
	code, res = elementsCall(t, editorial, start(map[string]any{"list": column(1, 0), "op": "move", "index": 0, "to_list": column(0, 1), "to": 0}))
	if got := outline(t, env.read("sites/demo/start.yaml")); code != 200 || got != "[ | [ | ]], [ | ]" {
		t.Errorf("plain columns into a column: %d %v\n%s", code, res, got)
	}
}

func TestElementsEndpointRefusesWhatWouldBreakThePage(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	before := env.read("sites/demo/start.yaml")
	for name, tc := range map[string]struct {
		body map[string]any
		code int
		want string
	}{
		"unknown type":      {start(map[string]any{"op": "insert", "index": 0, "element": map[string]any{"type": "slideshow"}}), 422, "unknown element type"},
		"no type":           {start(map[string]any{"op": "insert", "index": 0, "element": map[string]any{"body": "x"}}), 422, "unknown element type"},
		"bad layout":        {start(map[string]any{"op": "set", "index": 1, "values": map[string]any{"layout": "9:9"}}), 422, "layout"},
		"columns too deep":  {start(map[string]any{"list": "fields.elements.1.columns.0.elements", "op": "insert", "index": 1, "element": map[string]any{"type": "columns", "layout": "1:1"}}), 200, ""},
		"type change":       {start(map[string]any{"op": "set", "index": 0, "values": map[string]any{"type": "image"}}), 400, "cannot be changed"},
		"empty values":      {start(map[string]any{"op": "set", "index": 0, "values": map[string]any{}}), 400, "at least one"},
		"index too big":     {start(map[string]any{"op": "remove", "index": 7}), 400, "no element 7"},
		"negative index":    {start(map[string]any{"op": "insert", "index": -1, "element": map[string]any{"type": "text"}}), 400, "outside the list"},
		"move out of range": {start(map[string]any{"op": "move", "index": 0, "to": 9}), 400, "cannot move"},
		"not an element":    {start(map[string]any{"op": "insert", "index": 0, "element": "text"}), 400, "object"},
		"unknown op":        {start(map[string]any{"op": "explode"}), 400, "insert, remove, move, set, replace, hide, show or inherit"},
		"wrong list":        {start(map[string]any{"list": "fields.body", "op": "remove", "index": 0}), 400, `no list of content elements at \"fields.body\"`},
		"no such column":    {start(map[string]any{"list": "fields.elements.1.columns.5.elements", "op": "remove", "index": 0}), 400, "no column 5"},
		"not a page":        {map[string]any{"path": "/sites/demo/media/camus.svg", "list": "fields.elements", "op": "remove", "index": 0}, 400, ".yaml page"},
		"outside the sites": {map[string]any{"path": "/themes/camus-default/theme.yaml", "list": "fields.elements", "op": "remove", "index": 0}, 400, "inside a site"},
	} {
		code, res := elementsCall(t, editorial, tc.body)
		if code != tc.code || !strings.Contains(string(mustJSON(res)), tc.want) {
			t.Errorf("%s: want %d containing %q, got %d %v", name, tc.code, tc.want, code, res)
		}
	}
	// A page that was refused is untouched. (One of the cases above is a nested columns element: one level is allowed,
	// so it went through.)
	env.write("sites/demo/start.yaml", before)
	deep := `{"path":"/sites/demo/start.yaml","list":"fields.elements.1.columns.0.elements","op":"insert","index":1,"element":{"type":"columns","layout":"1:1","columns":[{"elements":[]},{"elements":[]}]}}`
	if w := do(editorial, "POST", "/_camus/api/elements", deep, asEditor); w.Code != 200 {
		t.Fatalf("columns inside columns: %d %s", w.Code, w.Body)
	}
	tooDeep := `{"path":"/sites/demo/start.yaml","list":"fields.elements.1.columns.0.elements.1.columns.0.elements","op":"insert","index":0,"element":{"type":"columns","layout":"1:1","columns":[{"elements":[]},{"elements":[]}]}}`
	w := do(editorial, "POST", "/_camus/api/elements", tooDeep, asEditor)
	if w.Code != 422 || !strings.Contains(w.Body.String(), "nested one level deep") {
		t.Errorf("a third level is refused: %d %s", w.Code, w.Body)
	}
	env.write("sites/demo/start.yaml", before)
	for _, c := range []map[string]any{start(map[string]any{"op": "insert", "index": 0, "element": map[string]any{"type": "slideshow"}}), start(map[string]any{"op": "remove", "index": 7})} {
		elementsCall(t, editorial, c)
	}
	if env.read("sites/demo/start.yaml") != before {
		t.Error("a refused change leaves the page exactly as it was")
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestElementsEndpointDetectsConflictsAndWorksOnPagesWithoutElements(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/empty.yaml", "type: page\ntitle: Empty\n")
	env.write("sites/demo/body-only.yaml", "type: page\ntitle: B\nfields:\n  body: x   # stays\n")
	editorial := env.handler("editorial")
	for _, name := range []string{"empty", "body-only"} { // no "fields", and "fields" without "elements"
		code, res := elementsCall(t, editorial, map[string]any{"path": "/sites/demo/" + name + ".yaml", "list": "fields.elements", "op": "insert", "index": 0, "element": map[string]any{"type": "text", "body": "new"}})
		page := env.read("sites/demo/" + name + ".yaml")
		if code != 200 || !strings.Contains(page, "elements:\n") || !strings.Contains(page, "body: new") || (name == "body-only" && !strings.Contains(page, "body: x   # stays")) {
			t.Errorf("%s: %d %v\n%s", name, code, res, page)
		}
	}
	// version: the first change returns the new version; reusing the old one is a conflict (somebody else saved in
	// between)
	env.write("sites/demo/start.yaml", startPage)
	_, first := elementsCall(t, editorial, start(map[string]any{"op": "remove", "index": 0}))
	version, _ := first["version"].(string)
	if version == "" {
		t.Fatal("no version returned")
	}
	if code, _ := elementsCall(t, editorial, start(map[string]any{"op": "remove", "index": 0, "version": version})); code != 200 {
		t.Errorf("the current version is accepted: %d", code)
	}
	code, res := elementsCall(t, editorial, start(map[string]any{"op": "remove", "index": 0, "version": version}))
	if code != 409 || res["conflict"] != "changed" || res["yaml"] == nil {
		t.Errorf("a stale version is a conflict that carries the current text: %d %v", code, res)
	}
}

// A file written with an unusual layout is still changed correctly, but its comments cannot be kept, and the answer
// says so.
func TestElementsEndpointFallsBackAndSaysSo(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", "type: page   # type\ntitle: S\nfields:\n  elements:\n  - {type: text, body: old}\n  body: x\n")
	editorial := env.handler("editorial")
	code, res := elementsCall(t, editorial, start(map[string]any{"op": "insert", "index": 1, "element": map[string]any{"type": "text", "body": "new"}}))
	if code != 200 || res["comments_preserved"] != false {
		t.Fatalf("%d %v", code, res)
	}
	page := env.read("sites/demo/start.yaml")
	if !strings.Contains(page, "body: old") || !strings.Contains(page, "body: new") || !strings.Contains(page, "body: x") {
		t.Errorf("nothing is lost, only the comments:\n%s", page)
	}
}

func TestElementsEndpointNeedsAnEditorAndASameOriginRequest(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	body := `{"path":"/sites/demo/start.yaml","list":"fields.elements","op":"remove","index":0}`
	if w := do(editorial, "POST", "/_camus/api/elements", body); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/api/elements", body, hdr("X-Auth-Request-User", "g"), hdr("X-Auth-Request-Groups", "auditor")); w.Code != 403 {
		t.Errorf("without the editor role: %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/api/elements", body, asEditor, hdr("Sec-Fetch-Site", "cross-site")); w.Code != 403 {
		t.Errorf("CSRF: %d", w.Code)
	}
	if w := do(env.handler("live"), "POST", "/_camus/api/elements", body, asEditor); w.Code == 200 {
		t.Error("a live server has no editing API")
	}
	if env.read("sites/demo/start.yaml") != startPage {
		t.Error("refused requests change nothing")
	}
}

// Drafts may be incomplete (a fresh text element has no text yet); publishing is where the settings are checked.
func TestADraftElementMayBeEmptyButCannotBePublished(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", "type: page\ntitle: S\nfields:\n  body: x\n")
	editorial := env.handler("editorial")
	if code, res := elementsCall(t, editorial, start(map[string]any{"op": "insert", "index": 0, "element": map[string]any{"type": "text", "body": ""}})); code != 200 {
		t.Fatalf("an empty text element is accepted as a draft: %d %v", code, res)
	}
	w := do(editorial, "POST", "/_camus/api/publish", `{"message":"x"}`, asAdmin)
	if w.Code != 422 || !strings.Contains(w.Body.String(), "is required") {
		t.Errorf("publishing refuses it: %d %s", w.Code, w.Body)
	}
	if code, res := elementsCall(t, editorial, start(map[string]any{"op": "set", "index": 0, "values": map[string]any{"body": "Now with text"}})); code != 200 {
		t.Fatalf("set: %d %v", code, res)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"message":"x"}`, asAdmin); w.Code != 201 && w.Code != 200 {
		t.Errorf("filled in, it publishes: %d %s", w.Code, w.Body)
	}
}
