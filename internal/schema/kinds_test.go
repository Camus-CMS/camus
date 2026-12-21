package schema

import (
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/model"
)

// contactSource defines a type "office" with the kinds of field for a contact (an e-mail address, a phone number),
// a color, a time of day and a choice of several, also in the entries of a list.
func contactSource(t *testing.T) *Source {
	t.Helper()
	source, err := ParseSource("extension offices", []byte(`types:
  office:
    title: Office
    fields:
      - {name: email, label: E-mail, type: email, placeholder: "name@example.org"}
      - {name: phone, label: Phone, type: phone}
      - {name: color, label: Color, type: color, default: "#1d5fa8"}
      - {name: opens, label: Opens at, type: time}
      - name: days
        label: Open on
        type: select
        multiple: true
        options: [mon, tue, wed]
        default: [mon, tue]
      - {name: note, label: Note, type: text, when: {days: wed}}
      - name: staff
        label: Staff
        type: list
        fields:
          - {name: name, label: Name, type: text, required: true}
          - {name: email, label: E-mail, type: email}
          - {name: phone, label: Phone, type: phone}
`))
	if err != nil {
		t.Fatal(err)
	}
	if problems := source.Problems(); len(problems) > 0 {
		t.Fatalf("a valid definition: %v", problems)
	}
	return source
}

// Publishing checks the value of each new kind: an address alone, a number as people write it, # and six hexadecimal
// digits, hours and minutes, some options of a choice of several, each once.
func TestTheNewKindsAreCheckedAtPublishing(t *testing.T) {
	registry := NewRegistry(Core(), contactSource(t))
	check := func(fields map[string]any) string {
		return strings.Join(registry.CheckModel(&model.Model{Type: "office", Title: "Office", Fields: fields}, nil),
			"\n")
	}
	good := map[string]any{
		"email": "ada@example.org", "phone": "+49 (30) 123-45/67", "color": "#1D5fa8", "opens": "09:30",
		"days": []any{"mon", "wed"}, "note": "Late on Wednesdays",
		"staff": []any{map[string]any{"id": "ada1", "name": "Ada", "email": "ada@example.org", "phone": "030 1234"}},
	}
	if problems := check(good); problems != "" {
		t.Errorf("good values: %s", problems)
	}
	for name, tc := range map[string]struct {
		field string
		value any
		want  string
	}{
		"a name with the address": {"email", "Ada <ada@example.org>", `"E-mail" must be an e-mail address`},
		"mailto: before it":       {"email", "mailto:ada@example.org", `"E-mail" must be an e-mail address`},
		"no domain":               {"email", "ada@localhost", `"E-mail" must be an e-mail address`},
		"letters in a number":     {"phone", "+49 30 CALL-ME", `"Phone" must be a phone number`},
		"tel: before it":          {"phone", "tel:+4930123", `"Phone" must be a phone number`},
		"too few digits":          {"phone", "+1", `"Phone" must be a phone number`},
		"a + in the middle":       {"phone", "030 + 123", `"Phone" must be a phone number`},
		"a name of a color":       {"color", "red", `"Color" must be a color like #1d5fa8`},
		"three digits":            {"color", "#fff", `"Color" must be a color like #1d5fa8`},
		"a time of 12 hours":      {"opens", "9:30 am", `"Opens at" must be a time of day like 19:30`},
		"a time with seconds":     {"opens", "09:30:00", `"Opens at" must be a time of day like 19:30`},
		"one option, not a list":  {"days", "mon", `"Open on" must be a list of some of mon, tue, wed`},
		"an option it lacks":      {"days", []any{"sun"}, `"Open on" must be a list of some of mon, tue, wed`},
		"an option twice":         {"days", []any{"mon", "mon"}, `"Open on" names mon twice`},
		"in an entry of the list": {
			"staff", []any{map[string]any{"id": "ada1", "name": "Ada", "email": "ada"}},
			`"Staff" entry 1: "E-mail" must be an e-mail address`,
		},
		"a number for a phone":     {"phone", 3012345, `"Phone" must be a phone number`},
		"a time of a whole number": {"opens", 930, `"Opens at" must be a time of day`},
	} {
		fields := map[string]any{tc.field: tc.value}
		if problems := check(fields); !strings.Contains(problems, tc.want) {
			t.Errorf("%s: problems %q lack %q", name, problems, tc.want)
		}
	}
	// a choice of several that is required needs one option at least
	required := NewRegistry(Core(), mustSource(t, `types:
  office:
    title: Office
    fields:
      - {name: days, label: Open on, type: select, multiple: true, required: true, options: [mon, tue]}
`))
	problems := required.CheckModel(&model.Model{Type: "office", Title: "Office", Fields: map[string]any{
		"days": []any{},
	}}, nil)
	if !strings.Contains(strings.Join(problems, "\n"), `"Open on" is required`) {
		t.Errorf("nothing chosen: %q", problems)
	}
}

// A condition on a choice of several holds while one of the options chosen is among those it names.
func TestAConditionOnAChoiceOfSeveralHoldsForEachOptionChosen(t *testing.T) {
	note := FieldDef{Name: "note", Type: "text", When: map[string]Condition{"days": {Is: Values{"wed"}}}}
	for _, tc := range []struct {
		days  any
		shown bool
	}{
		{[]any{"mon", "wed"}, true},
		{[]any{"mon", "tue"}, false},
		{[]any{}, false},
		{nil, false},
	} {
		if got := note.Shown(map[string]any{"days": tc.days}); got != tc.shown {
			t.Errorf("days %v: shown %v, want %v", tc.days, got, tc.shown)
		}
	}
}

// Only a choice has "multiple", its default is a list of its options, and the new kinds are offered where a
// placeholder is.
func TestTheDefinitionOfTheNewKindsIsChecked(t *testing.T) {
	for _, tc := range []struct {
		field, want string
	}{
		{`{name: tags, type: tags, multiple: true}`, `only a field of type select has "multiple"`},
		{`{name: days, type: select, multiple: true, options: [mon], default: mon}`, "invalid default"},
		{`{name: days, type: select, multiple: true, options: [mon], default: [sun]}`, "invalid default"},
		{`{name: color, type: color, default: blue}`, "invalid default"},
		{`{name: opens, type: time, placeholder: "e.g. 19:30"}`, "only a field of type text, textarea, url, email"},
		{`{name: opens, type: clock}`, `unknown type "clock"`},
	} {
		source, err := ParseSource("t", []byte("types:\n  office:\n    title: Office\n    fields:\n      - "+tc.field+"\n"))
		if err != nil {
			t.Fatal(err)
		}
		if problems := strings.Join(source.Problems(), "\n"); !strings.Contains(problems, tc.want) {
			t.Errorf("%s: problems %q lack %q", tc.field, problems, tc.want)
		}
	}
}

func mustSource(t *testing.T, text string) *Source {
	t.Helper()
	source, err := ParseSource("t", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if problems := source.Problems(); len(problems) > 0 {
		t.Fatalf("a valid definition: %v", problems)
	}
	return source
}
