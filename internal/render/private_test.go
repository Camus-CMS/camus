package render

import (
	"reflect"
	"testing"

	"github.com/camus-cms/camus/internal/schema"
)

// A field kept on the server is left out wherever it is: among the fields of the page, in the entries of a list, in an
// object and in a content element, also one in an element of an element; everything else stays as it was, and the
// page itself is not changed.
func TestAPrivateFieldIsLeftOutWhereverItIs(t *testing.T) {
	note := schema.FieldDef{Name: "note", Type: "text", Private: true}
	title := schema.FieldDef{Name: "title", Type: "text"}
	elements := map[string]schema.TypeDef{
		"contact":  {Fields: []schema.FieldDef{title, note}},
		"columns":  {Fields: []schema.FieldDef{{Name: "left", Type: "elements"}}},
		"no-notes": {Fields: []schema.FieldDef{title}},
	}
	defs := []schema.FieldDef{
		title, note,
		{Name: "people", Type: "list", Fields: []schema.FieldDef{title, note}},
		{Name: "office", Type: "object", Fields: []schema.FieldDef{title, note}},
		{Name: "elements", Type: "elements"},
	}
	page := map[string]any{
		"title": "Contact", "note": "office@example.org", "other": "kept",
		"people": []any{map[string]any{"id": "a1", "title": "Ann", "note": "ann@example.org"}, "not an entry"},
		"office": map[string]any{"title": "Office", "note": "desk@example.org"},
		"elements": []any{
			map[string]any{"type": "contact", "title": "Write", "note": "write@example.org"},
			map[string]any{"type": "columns", "left": []any{
				map[string]any{"type": "contact", "title": "Inner", "note": "inner@example.org"},
			}},
			map[string]any{"type": "no-notes", "note": "an element whose type has no such field keeps it"},
		},
	}
	want := map[string]any{
		"title": "Contact", "other": "kept",
		"people": []any{map[string]any{"id": "a1", "title": "Ann"}, "not an entry"},
		"office": map[string]any{"title": "Office"},
		"elements": []any{
			map[string]any{"type": "contact", "title": "Write"},
			map[string]any{"type": "columns", "left": []any{map[string]any{"type": "contact", "title": "Inner"}}},
			map[string]any{"type": "no-notes", "note": "an element whose type has no such field keeps it"},
		},
	}
	if got := withoutPrivate(defs, page, elements); !reflect.DeepEqual(got, want) {
		t.Errorf("without the private fields:\n%#v\nwant\n%#v", got, want)
	}
	if page["note"] != "office@example.org" || page["office"].(map[string]any)["note"] != "desk@example.org" {
		t.Errorf("the page itself was changed: %#v", page)
	}
}
