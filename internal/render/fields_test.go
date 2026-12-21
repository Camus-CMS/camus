package render

import (
	"fmt"
	"html/template"
	"testing"

	"github.com/camus-cms/camus/internal/schema"
)

// A field links only to the site, the web, an e-mail address or a phone: a tel: link reaches the template as it is,
// which html/template would refuse of its own, and an address of another scheme gives no link at all.
func TestALinkOfAFieldLeadsToTheSiteTheWebAnEmailAddressOrAPhone(t *testing.T) {
	for address, want := range map[string]template.URL{
		"/events/concert":          "/events/concert",
		"https://example.org/a?b":  "https://example.org/a?b",
		"mailto:ada@example.org":   "mailto:ada@example.org",
		"tel:+493012345":           "tel:+493012345",
		"TEL:+493012345":           "TEL:+493012345",
		"javascript:alert(1)":      "",
		"data:text/html,<b>x</b>":  "",
		"//evil.example/":          "",
		"mailto:a@example.org\"x":  "",
		"https://example.org/a b":  "",
		"ftp://files.example.org/": "",
		"":                         "",
	} {
		if got := linkable(address); got != want {
			t.Errorf("linkable(%q) = %q, want %q", address, got, want)
		}
	}
	if got := dialed("+49 (30) 123-45/67"); got != "+49301234567" {
		t.Errorf("the number dialed: %q", got)
	}
	if got := dialed("+49 (0)30 123 45"); got != "+493012345" {
		t.Errorf("the (0) of a number with the code of its country is not dialed: %q", got)
	}
	if got := dialed("(0)30 123"); got != "030123" {
		t.Errorf("a (0) without the code of a country is: %q", got)
	}
	if got := dialed("030 + 12"); got != "03012" {
		t.Errorf("a + only at the beginning: %q", got)
	}
}

// A choice of several gives schema.org a list: of its options, or of what schema_values makes of each.
func TestAChoiceOfSeveralGivesSchemaOrgAList(t *testing.T) {
	env := &Env{}
	days := schema.FieldDef{Name: "days", Type: "select", Multiple: true, Schema: "dayOfWeek"}
	got, ok := env.schemaValue(days, []any{"mon", "sat"})
	if !ok || fmt.Sprint(got) != "[mon sat]" {
		t.Errorf("the options: %v %v", got, ok)
	}
	days.SchemaValues = map[string]string{"mon": "https://schema.org/Monday"}
	got, ok = env.schemaValue(days, []any{"mon", "sat"})
	if !ok || fmt.Sprint(got) != "[https://schema.org/Monday]" {
		t.Errorf("what schema_values makes of them, and nothing of an option it does not name: %v %v", got, ok)
	}
	if _, ok := env.schemaValue(days, []any{"sat"}); ok {
		t.Error("none of the options maps to anything: no value")
	}
}
