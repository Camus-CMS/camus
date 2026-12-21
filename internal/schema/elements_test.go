package schema

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/model"
)

// parseElements reads the YAML of an element list the way a page would hold it.
func parseElements(t *testing.T, text string) any {
	t.Helper()
	var list any
	if err := yaml.Unmarshal([]byte(text), &list); err != nil {
		t.Fatal(err)
	}
	return list
}

// coreElements returns the element definitions of the core.
func coreElements() map[string]TypeDef { return NewRegistry(Core()).Elements() }

func TestColumnWeights(t *testing.T) {
	for layout, want := range map[string][]int{"1:1": {1, 1}, "2:1": {2, 1}, "1:2:1": {1, 2, 1}, "1:1:1:1": {1, 1, 1, 1}, "3:1": {3, 1}, "": {1, 1}, "5:5": {1, 1}, "garbage": {1, 1}} {
		got := ColumnWeights(layout)
		if len(got) != len(want) {
			t.Errorf("%q: %v, want %v", layout, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%q: %v, want %v", layout, got, want)
			}
		}
	}
	for _, layout := range ColumnLayouts { // every layout offered is one the editor and the renderer can use
		if len(ColumnWeights(layout)) < 2 || len(ColumnWeights(layout)) > 4 {
			t.Errorf("%s: a layout has two to four columns", layout)
		}
	}
}

func TestTheCoreDefinesTheCoreElements(t *testing.T) {
	defs := coreElements()
	for _, name := range []string{"text", "image", "article-list", "event-list", "subscribe", "columns"} {
		if def, ok := defs[name]; !ok || def.Title == "" || len(def.Fields) == 0 {
			t.Errorf("core element %q is missing or empty: %+v", name, def)
		}
	}
	if !defs["columns"].Container || defs["text"].Container {
		t.Error("only the columns element is a container")
	}
}

func TestCheckElements(t *testing.T) {
	defs := coreElements()
	check := func(text string) []string {
		return CheckElements(parseElements(t, text), defs, time.UTC, "elements")
	}
	good := `
- {type: text, body: "## Hello"}
- {type: article-list, source: /posts, limit: 3, layout: cards}
- {type: event-list, source: /events, limit: 5, phase: past}
- {type: image, image: "ref:/media/a.png", alt: A}
- {type: image, image: "ref:/media/b.png", ratio: "16:9", ratio_narrow: "3:4"}
- type: columns
  layout: "2:1"
  columns:
    - elements: [{type: text, body: x}]
    - elements: [{type: article-list, source: /news, limit: 2}]
`
	if problems := check(good); len(problems) != 0 {
		t.Fatalf("a valid page has no problems: %v", problems)
	}
	for name, tc := range map[string]struct{ yaml, want string }{
		"unknown type":     {`[{type: slideshow}]`, `unknown element type "slideshow"`},
		"no type":          {`[{body: x}]`, "unknown element type"},
		"missing required": {`[{type: text}]`, `"Text" is required`},
		"no source":        {`[{type: article-list, limit: 3}]`, `"Folder" is required`},
		"bad source":       {`[{type: article-list, source: posts, limit: 3}]`, "folder path of the site"},
		"source with dots": {`[{type: article-list, source: /a/../b, limit: 3}]`, "folder path of the site"},
		"limit too big":    {`[{type: article-list, source: /p, limit: 51}]`, "at most 50"},
		"limit zero":       {`[{type: article-list, source: /p, limit: 0}]`, "at least 1"},
		"limit text":       {`[{type: article-list, source: /p, limit: viele}]`, "must be a number"},
		"bad choice":       {`[{type: article-list, source: /p, limit: 3, layout: carousel}]`, "must be one of cards, list"},
		"bad image":        {`[{type: image, image: "/etc/passwd"}]`, "must be a reference"},
		"bad ratio":        {`[{type: image, image: "ref:/media/a.png", ratio: "quer"}]`, "must be an aspect ratio like 16:9"},
		"ratio as address": {`[{type: image, image: "ref:/media/a.png", ratio_narrow: "16x9"}]`, "must be an aspect ratio like 16:9"},
		"not a list":       {`{type: text}`, "must be a list"},
		"not an element":   {`["text"]`, "must be an element with a type"},
		"unknown layout":   {`[{type: columns, layout: "7:1", columns: []}]`, `layout "7:1" is not one of`},
		"column count":     {`[{type: columns, layout: "1:1:1", columns: [{elements: []}, {elements: []}]}]`, "needs exactly 3 columns"},
		"missing columns":  {`[{type: columns, layout: "1:1"}]`, "needs exactly 2 columns"},
		"error inside":     {`[{type: columns, layout: "1:1", columns: [{elements: [{type: text}]}, {elements: []}]}]`, `columns[0].elements[0] (text): "Text" is required`},
		"column not a map": {`[{type: columns, layout: "1:1", columns: [1, 2]}]`, `must hold a list "elements"`},
	} {
		problems := check(tc.yaml)
		if len(problems) == 0 || !strings.Contains(strings.Join(problems, "\n"), tc.want) {
			t.Errorf("%s: want a problem containing %q, got %v", name, tc.want, problems)
		}
	}
	// Problems say where they are, down to the element.
	problems := check(`[{type: text, body: ok}, {type: article-list, source: /p, limit: 99}]`)
	if len(problems) != 1 || !strings.HasPrefix(problems[0], "elements[1] (article-list):") {
		t.Errorf("location: %v", problems)
	}
}

func TestColumnsNestOnceAndAListHoldsAtMostAHundred(t *testing.T) {
	defs := coreElements()
	nested := func(depth int) any {
		inner := `[{type: text, body: x}]`
		for i := 0; i < depth; i++ {
			inner = `[{type: columns, layout: "1:1", columns: [{elements: ` + inner + `}, {elements: []}]}]`
		}
		return parseElements(t, inner)
	}
	if problems := CheckElements(nested(MaxElementDepth-1), defs, time.UTC, "elements"); len(problems) != 0 {
		t.Errorf("columns inside columns are fine: %v", problems)
	}
	if problems := CheckElements(nested(MaxElementDepth), defs, time.UTC, "elements"); len(problems) == 0 || !strings.Contains(strings.Join(problems, " "), "nested one level deep") {
		t.Errorf("one level too deep must be refused: %v", problems)
	}
	many := make([]any, MaxElementsPerList+1)
	for i := range many {
		many[i] = map[string]any{"type": "text", "body": "x"}
	}
	if problems := CheckElements(many, defs, time.UTC, "elements"); len(problems) != 1 || !strings.Contains(problems[0], "at most 100") {
		t.Errorf("too many: %v", problems)
	}
	if problems := CheckElements(many[:MaxElementsPerList], defs, time.UTC, "elements"); len(problems) != 0 {
		t.Errorf("exactly the maximum is fine: %v", problems)
	}
}

// A later source (an extension) defines elements of its own and adds optional settings to the core's under
// extend_elements; it cannot redefine them.
func TestALaterSourceCanOnlyAddToElements(t *testing.T) {
	ext := &Source{
		Name: "extension x",
		Elements: map[string]TypeDef{
			"banner": {Title: "Banner", Fields: []FieldDef{{Name: "text", Type: "text", Required: true}}},
			"text":   {Title: "My text", Fields: []FieldDef{{Name: "body", Type: "textarea"}}},
		},
		ExtendElements: map[string]Addition{
			"article-list": {Fields: []FieldDef{{Name: "limit", Type: "text"}, {Name: "badge", Type: "text"}}},
		},
	}
	reg := NewRegistry(Core(), ext)
	defs := reg.Elements()
	named := func(name string) func(FieldDef) bool { return func(field FieldDef) bool { return field.Name == name } }
	list := defs["article-list"]
	if list.Title != "List of articles" || list.Origin != "core" ||
		slices.IndexFunc(list.Fields, named("badge")) != slices.IndexFunc(list.Fields, named("layout"))+1 {
		t.Errorf("an optional setting is added after its own, the rest stays: %+v", list)
	}
	if defs["banner"].Title != "Banner" || defs["banner"].Origin != "extension x" || defs["columns"].Title == "" {
		t.Errorf("own elements are added and the core ones stay: %v", sortedKeys(defs))
	}
	if defs["text"].Title != "Text" || defs["text"].Fields[0].Type != "blocks" {
		t.Errorf("an element cannot be redefined: %+v", defs["text"])
	}
	problems := strings.Join(reg.Problems(), "\n")
	for _, want := range []string{
		`extension x: element "text" is defined by core already (to add fields to it, name it under extend_elements)`,
		`extension x: element "article-list" of core: field "limit" exists already`,
	} {
		if !strings.Contains(problems, want) {
			t.Errorf("missing %q in\n%s", want, problems)
		}
	}
	// the check of a source finds mistakes in element definitions just like in page types
	bad := &Source{Elements: map[string]TypeDef{"Bad Name": {Title: "x"}, "ok": {Fields: []FieldDef{{Name: "a", Type: "nope"}}}, "text2": {Container: true}}}
	joined := strings.Join(bad.Problems(), "\n")
	for _, want := range []string{`element "Bad Name": invalid name`, `unknown type "nope"`, "only the element \"columns\" can be a container"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in\n%s", want, joined)
		}
	}
}

// CheckModel checks the elements of every page, also for types that have no schema of their own.
func TestCheckModelChecksElements(t *testing.T) {
	registry := NewRegistry(Core())
	page := modelWith(t, "page", map[string]any{"elements": []any{map[string]any{"type": "article-list", "source": "nope", "limit": 3}}})
	problems := registry.CheckModel(page, time.UTC)
	if len(problems) != 1 || !strings.Contains(problems[0], "elements[0] (article-list)") {
		t.Errorf("%v", problems)
	}
	if problems := registry.CheckModel(modelWith(t, "page", map[string]any{"body": "text without elements"}), time.UTC); len(problems) != 0 {
		t.Errorf("a page without elements is fine: %v", problems)
	}
}

// modelWith builds a model of the given type with the given fields.
func modelWith(t *testing.T, typ string, fields map[string]any) *model.Model {
	t.Helper()
	return &model.Model{Type: typ, Title: "T", Fields: fields}
}

// Every element but the fields of a form has the settings of its display, on a tab of their own after its own fields:
// an anchor (but a form, which has its own), a background and the times it is shown from and until. An element with a
// setting of the name keeps its own.
func TestEveryElementHasTheSettingsOfItsDisplay(t *testing.T) {
	ext := &Source{
		Name: "extension x",
		Elements: map[string]TypeDef{
			"banner": {Title: "Banner", Fields: []FieldDef{
				{Name: "text", Type: "text"}, {Name: "background", Type: "image"},
			}},
		},
	}
	reg := NewRegistry(Core(), ext)
	if problems := reg.Problems(); len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	defs := reg.Elements()
	display := func(def TypeDef) (names []string) {
		for _, field := range def.Fields {
			if field.Group == "display" {
				names = append(names, field.Name)
			}
		}
		return names
	}
	for name, want := range map[string]string{
		"text":       "anchor background shown_from shown_until",
		"columns":    "anchor background shown_from shown_until",
		"form":       "background shown_from shown_until",
		"banner":     "anchor shown_from shown_until",
		"form-input": "",
		"form-step":  "",
	} {
		if got := strings.Join(display(defs[name]), " "); got != want {
			t.Errorf("%s: the settings of its display are %q, want %q", name, got, want)
		}
	}
	if groups := defs["text"].Groups; len(groups) != 2 || groups[0].Name != "content" || groups[1].Name != "display" {
		t.Errorf("the tabs of an element: %+v", groups)
	}
	if defs["banner"].Fields[1].Type != "image" || len(defs["form-input"].Groups) != 0 {
		t.Errorf("its own setting stays, a field of a form has no tabs: %+v", defs["banner"].Fields)
	}
}

// An element is shown from its time shown_from on and up to its time shown_until, and the page is to be rendered
// again when that changes; a time without a zone is in that of the site. One that would never show is a problem.
func TestAnElementIsShownWithinItsTimes(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	at := func(text string) time.Time {
		parsed, _ := time.ParseInLocation("2006-01-02T15:04", text, berlin)
		return parsed
	}
	element := map[string]any{"type": "button", "shown_from": "2026-12-24T18:00", "shown_until": "2026-12-26T00:00"}
	for _, tc := range []struct {
		now   string
		shown bool
		next  string
	}{
		{"2026-12-24T17:59", false, "2026-12-24T18:00"},
		{"2026-12-24T18:00", true, "2026-12-26T00:00"},
		{"2026-12-26T00:00", false, ""},
	} {
		shown, next := ElementShown(element, at(tc.now), berlin)
		if shown != tc.shown || (tc.next == "") != next.IsZero() || (tc.next != "" && !next.Equal(at(tc.next))) {
			t.Errorf("at %s: shown %v until %v, want %v until %s", tc.now, shown, next, tc.shown, tc.next)
		}
	}
	if shown, next := ElementShown(map[string]any{"type": "text"}, at("2026-12-24T18:00"), berlin); !shown ||
		!next.IsZero() || ElementTimed(map[string]any{"type": "text"}) || !ElementTimed(element) {
		t.Errorf("an element without times is always shown: %v %v", shown, next)
	}
	never := []any{map[string]any{"type": "text", "body": "Closed", "shown_from": "2026-12-26T00:00",
		"shown_until": "2026-12-24T18:00"}}
	problems := CheckElements(never, Core().Elements, berlin, "elements")
	if len(problems) != 1 || !strings.Contains(problems[0], `"Shown until" is not after "Shown from"`) {
		t.Errorf("problems: %v", problems)
	}
}
