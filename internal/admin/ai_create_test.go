package admin

import (
	"fmt"
	"testing"

	"github.com/camus-cms/camus/internal/schema"
)

// What a model proposes for the new kinds is taken only where it is a value of the kind, and a choice of several takes
// the options it names, by their values or their labels, in the order of the options.
func TestAProposedValueOfTheNewKindsIsTakenWhereItFits(t *testing.T) {
	registry := schema.NewRegistry(schema.Core())
	for _, tc := range []struct {
		field schema.FieldDef
		raw   any
		want  string // the value taken, as fmt writes it; "" for none
	}{
		{schema.FieldDef{Type: "email"}, " ada@example.org ", "ada@example.org"},
		{schema.FieldDef{Type: "email"}, "Ada Lovelace", ""},
		{schema.FieldDef{Type: "phone"}, "+49 30 1234567", "+49 30 1234567"},
		{schema.FieldDef{Type: "phone"}, "call us", ""},
		{schema.FieldDef{Type: "color"}, "#1d5fa8", "#1d5fa8"},
		{schema.FieldDef{Type: "color"}, "blue", ""},
		{schema.FieldDef{Type: "time"}, "19:30", "19:30"},
		{schema.FieldDef{Type: "time"}, "7:30 pm", ""},
	} {
		value, _, ok := fieldValue(registry, "en", tc.field, tc.raw)
		if got := fmt.Sprint(value); ok != (tc.want != "") || ok && got != tc.want {
			t.Errorf("%s %q: %v %v, want %q", tc.field.Type, tc.raw, value, ok, tc.want)
		}
	}
	days := schema.FieldDef{
		Type: "select", Multiple: true, Options: []string{"mon", "tue", "sat"},
		Labels: map[string]string{"mon": "Monday", "sat": "Saturday"},
	}
	value, text, ok := fieldValue(registry, "en", days, "Saturday, mon, Sunday")
	if !ok || fmt.Sprint(value) != "[mon sat]" || text != "Monday, Saturday" {
		t.Errorf("a choice of several: %v %q %v", value, text, ok)
	}
	if _, _, ok := fieldValue(registry, "en", days, []any{"Sunday"}); ok {
		t.Error("no option it offers: no value")
	}
}
