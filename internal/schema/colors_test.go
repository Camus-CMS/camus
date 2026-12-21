package schema

import (
	"strings"
	"testing"
)

// A choice may name the color of each option, which the editorial UI shows a page and its folder in; the colors are
// checked so that nothing but a color reaches the UI.
func TestTheColorsOfAChoice(t *testing.T) {
	source, err := ParseSource("extension circles", []byte(`types:
  circle:
    title: Circle
    fields:
      - {name: teaser, label: Teaser, type: text}
      - name: color
        type: select
        default: red
        options: [red, teal, gray]
        colors: {red: "#b3202c", teal: "#0e6b73"}
`))
	if err != nil {
		t.Fatal(err)
	}
	if problems := source.Problems(); len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	circle := NewRegistry(Core(), source)
	def, _ := circle.Type("circle")
	for _, tc := range []struct {
		fields map[string]any
		want   string
	}{
		{map[string]any{"color": "teal"}, "#0e6b73"},
		{map[string]any{}, "#b3202c"},                  // its default
		{map[string]any{"color": "gray"}, ""},          // an option without a color
		{map[string]any{"teaser": "Hello"}, "#b3202c"}, // the first field of colors, not the first field
	} {
		if got := def.PageColor(tc.fields); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.fields, got, tc.want)
		}
	}
	if page, _ := circle.Type("page"); page.PageColor(map[string]any{"color": "red"}) != "" {
		t.Error("a type without a choice of colors gives none")
	}

	for _, tc := range []struct{ field, problem string }{
		{`{name: tone, type: text, colors: {red: "#f00"}}`, "only a field of type select of one option has colors"},
		{`{name: tone, type: select, multiple: true, options: [red], colors: {red: "#f00"}}`, "of one option"},
		{`{name: tone, type: select, options: [red], colors: {blue: "#00f"}}`, `colors names "blue"`},
		{`{name: tone, type: select, options: [red], colors: {red: "red; background: url(x)"}}`, "#rgb or #rrggbb"},
		{`{name: tone, type: select, options: [red], colors: {red: "#ff00001"}}`, "#rgb or #rrggbb"},
	} {
		source, err := ParseSource("extension x", []byte("types:\n  x:\n    title: X\n    fields:\n      - "+tc.field+"\n"))
		if err != nil {
			t.Fatal(err)
		}
		if problems := strings.Join(source.Problems(), "\n"); !strings.Contains(problems, tc.problem) {
			t.Errorf("%s: %q lacks %q", tc.field, problems, tc.problem)
		}
	}
}
