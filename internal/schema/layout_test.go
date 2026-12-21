package schema

import (
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/model"
	"github.com/goccy/go-yaml"
)

// jobSource defines a type "job" whose form has two groups (tabs): the offer, and how to apply. The place and the kind
// of work stand side by side; the hours a week show only for part-time work, the deadline only while applications are
// open; the reference has a pattern, the summary a length. The form of a task has two tabs, as has the metadata.
func jobSource(t *testing.T) *Source {
	t.Helper()
	source, err := ParseSource("extension jobs", []byte(`types:
  job:
    title: Job
    groups:
      - {name: offer, label: Offer}
      - {name: apply, label: Applying, help: How and until when.}
    fields:
      - {name: place, label: Place, type: text, width: 1/2, placeholder: "e.g. Town hall"}
      - {name: kind, label: Kind of work, type: select, options: [volunteer, part-time, full-time], width: 1/2}
      - {name: hours, label: Hours a week, type: number, required: true, when: {kind: part-time}}
      - {name: summary, label: Summary, type: textarea, min_length: 10, max_length: 40}
      - {name: reference, label: Reference, type: text, pattern: "[A-Z]{2}-[0-9]{4}", group: apply}
      - {name: open, label: Open, type: boolean, group: apply}
      - {name: deadline, label: Apply by, type: date, required: true, when: {open: true}, group: apply}
      - name: tasks
        label: Tasks
        type: list
        groups: [{name: what, label: What}, {name: lead, label: Leading}]
        fields:
          - {name: task, label: Task, type: text, required: true}
          - {name: lead, label: Lead, type: boolean, group: lead}
          - {name: who, label: Who leads, type: text, required: true, when: {lead: true}, group: lead}
    meta_groups:
      - {name: general, label: General}
      - {name: search, label: Search engines}
    meta:
      - {name: keywords, label: Keywords, type: text, group: search}
`))
	if err != nil {
		t.Fatal(err)
	}
	if problems := source.Problems(); len(problems) > 0 {
		t.Fatalf("a valid definition: %v", problems)
	}
	return source
}

// A condition names a value or a list of them, read as text however YAML writes them; nothing counts as "" and false.
func TestAConditionHoldsForTheValuesItNames(t *testing.T) {
	for name, tc := range map[string]struct {
		when   string
		values map[string]any
		shown  bool
	}{
		"a choice":              {`{kind: part-time}`, map[string]any{"kind": "part-time"}, true},
		"another choice":        {`{kind: part-time}`, map[string]any{"kind": "full-time"}, false},
		"one of several":        {`{kind: [part-time, full-time]}`, map[string]any{"kind": "full-time"}, true},
		"yes":                   {`{open: true}`, map[string]any{"open": true}, true},
		"no as nothing":         {`{open: false}`, map[string]any{}, true},
		"yes but nothing":       {`{open: true}`, map[string]any{}, false},
		"a number":              {`{seats: 3}`, map[string]any{"seats": uint64(3)}, true},
		"a number as text":      {`{seats: "3"}`, map[string]any{"seats": 3.0}, true},
		"every condition holds": {`{kind: part-time, open: true}`, map[string]any{"kind": "part-time"}, false},
		"empty text":            {`{note: ""}`, map[string]any{"note": "  "}, true},
		// none of the values, filled in, more and less than a number
		"not a choice":       {`{kind: {not: [part-time, full-time]}}`, map[string]any{"kind": "volunteer"}, true},
		"not this choice":    {`{kind: {not: [part-time, full-time]}}`, map[string]any{"kind": "full-time"}, false},
		"not, and nothing":   {`{kind: {not: part-time}}`, map[string]any{}, true},
		"not yes":            {`{open: {not: true}}`, map[string]any{}, true},
		"not no":             {`{open: {not: false}}`, map[string]any{}, false},
		"filled in":          {`{note: {not: ""}}`, map[string]any{"note": "x"}, true},
		"filled with spaces": {`{note: {not: ""}}`, map[string]any{"note": "  "}, false},
		"more":               {`{seats: {more: 1}}`, map[string]any{"seats": uint64(2)}, true},
		"not more":           {`{seats: {more: 1}}`, map[string]any{"seats": 1.0}, false},
		"more of nothing":    {`{seats: {more: -1}}`, map[string]any{}, false},
		"more as text":       {`{seats: {more: "2.5"}}`, map[string]any{"seats": "3"}, true},
		"between":            {`{seats: {more: 0, less: 10}}`, map[string]any{"seats": 5}, true},
		"not between":        {`{seats: {more: 0, less: 10}}`, map[string]any{"seats": 10}, false},
		"one but not other":  {`{days: {is: [sat, sun], not: wed}}`, map[string]any{"days": []any{"sat", "wed"}}, false},
		"one and no other":   {`{days: {is: [sat, sun], not: wed}}`, map[string]any{"days": []any{"sat", "mon"}}, true},
	} {
		var field FieldDef
		if err := yaml.Unmarshal([]byte("{name: f, type: text, when: "+tc.when+"}"), &field); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := field.Shown(tc.values); got != tc.shown {
			t.Errorf("%s: shown %v, want %v (when %v)", name, got, tc.shown, field.When)
		}
	}
}

// How a field writes its layout and the rules of its text is checked with its definition.
func TestTheLayoutOfAFieldIsCheckedWithItsDefinition(t *testing.T) {
	jobSource(t)
	for name, tc := range map[string]struct{ yaml, problem string }{
		"a width":            {`{name: x, type: text, width: half}`, "width must be one of 1/1, 1/2"},
		"a placeholder":      {`{name: x, type: date, placeholder: soon}`, "has a placeholder"},
		"a length of a date": {`{name: x, type: date, max_length: 3}`, "only a field of type text or textarea"},
		"a negative length":  {`{name: x, type: text, min_length: -1}`, "numbers of characters"},
		"lengths reversed":   {`{name: x, type: text, min_length: 5, max_length: 3}`, "min_length is more"},
		"a pattern of a box": {`{name: x, type: textarea, pattern: "a+"}`, "only a field of type text has a pattern"},
		"a broken pattern":   {`{name: x, type: text, pattern: "a("}`, "pattern: missing closing )"},
		"itself":             {`{name: x, type: text, when: {x: a}}`, "when names the field itself"},
		"no value":           {`{name: x, type: text, when: {y: []}}`, `when names no value of "y"`},
		"a bad name":         {`{name: x, type: text, when: {"y z": a}}`, "invalid field name"},
		"more than a word":   {`{name: x, type: text, when: {y: {more: many}}}`, "which need a number"},
		"never":              {`{name: x, type: text, when: {y: {more: 5, less: 3}}}`, "which never holds"},
		"nothing at all":     {`{name: x, type: text, when: {y: {not: []}}}`, `when names no value of "y"`},
		"groups of a text":   {`{name: x, type: text, groups: [{name: a, label: A}]}`, "only a field of type list has"},
		"a tab twice in a list": {`{name: x, type: list, groups: [{name: a, label: A}, {name: a, label: B}], ` +
			`fields: [{name: b, type: text}]}`, `field "x" group "a": defined twice`},
	} {
		source, err := ParseSource("extension x", []byte("types:\n  x:\n    title: X\n    fields:\n      - "+tc.yaml+"\n"))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if problems := strings.Join(source.Problems(), "\n"); !strings.Contains(problems, tc.problem) {
			t.Errorf("%s: problems %q, want %q", name, problems, tc.problem)
		}
	}
	// a word a condition does not know, or two bounds, are not read at all
	for _, when := range []string{`{y: {above: 3}}`, `{y: {more: [1, 2]}}`} {
		_, err := ParseSource("extension x", []byte("types:\n  x:\n    title: X\n    fields:\n"+
			"      - {name: x, type: text, when: "+when+"}\n"))
		if err == nil || !strings.Contains(err.Error(), "condition says is, not, more or less") &&
			!strings.Contains(err.Error(), "more names one number") {
			t.Errorf("%s: %v", when, err)
		}
	}
	for name, tc := range map[string]struct{ yaml, problem string }{
		"groups of an element": {"elements:\n  x:\n    title: X\n    groups: [{name: a, label: A}]\n    fields: []\n",
			`element "x": only a type has groups`},
		"a group twice": {"types:\n  x:\n    title: X\n    groups: [{name: a, label: A}, {name: a, label: B}]\n" +
			"    fields: []\n", `group "a": defined twice`},
		"a group without a label": {"types:\n  x:\n    title: X\n    groups: [{name: a}]\n    fields: []\n",
			"a group needs a label"},
		"meta groups of an element": {"elements:\n  x:\n    title: X\n    meta_groups: [{name: a, label: A}]\n" +
			"    fields: []\n", `element meta "x": only a type has groups`},
		"a meta group twice": {"types:\n  x:\n    title: X\n    meta_groups: [{name: a, label: A}, {name: a, " +
			"label: B}]\n    fields: []\n", `type meta "x" group "a": defined twice`},
	} {
		source, err := ParseSource("extension x", []byte(tc.yaml))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if problems := strings.Join(source.Problems(), "\n"); !strings.Contains(problems, tc.problem) {
			t.Errorf("%s: problems %q, want %q", name, problems, tc.problem)
		}
	}
}

// What the layout names is checked once the definitions are merged: the group of a field among those of its type, the
// fields a condition names beside it (also those another source adds), and the values a choice offers.
func TestTheRegistryChecksWhatTheLayoutNames(t *testing.T) {
	if problems := NewRegistry(Core(), jobSource(t)).Problems(); len(problems) > 0 {
		t.Fatalf("a valid layout: %v", problems)
	}
	for name, tc := range map[string]struct{ field, problem string }{
		"an unknown group":  {`{name: x, type: text, group: other}`, `group "other" is none of the groups`},
		"an unknown field":  {`{name: x, type: text, when: {shade: red}}`, `when names "shade", which is no field`},
		"a list":            {`{name: x, type: text, when: {tasks: a}}`, "a field of type list"},
		"an unknown choice": {`{name: x, type: text, when: {kind: weekend}}`, `"weekend", which "kind" does not offer`},
		"not an unknown":    {`{name: x, type: text, when: {kind: {not: daily}}}`, `"daily", which "kind" does not`},
		"more of a choice":  {`{name: x, type: text, when: {kind: {more: 1}}}`, "with more or less (only a number is)"},
		"an entry in no tab": {`{name: x, type: list, fields: [{name: a, type: text, group: g}]}`,
			`group "g" is none of the groups of the list`},
		"an entry in a tab of the type": {`{name: x, type: list, groups: [{name: a, label: A}], ` +
			`fields: [{name: b, type: text, group: offer}]}`, `group "offer" is none of the groups of the list`},
	} {
		added, err := ParseSource("extension more", []byte("extend:\n  job:\n    fields:\n      - "+tc.field+"\n"))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		problems := strings.Join(NewRegistry(Core(), jobSource(t), added).Problems(), "\n")
		if !strings.Contains(problems, tc.problem) {
			t.Errorf("%s: problems %q, want %q", name, problems, tc.problem)
		}
	}
	// another source adds a tab of its own, with fields in it that show by fields of the type
	added, err := ParseSource("extension more", []byte(`extend:
  job:
    groups: [{name: contact, label: Contact}]
    fields:
      - {name: phone, label: Phone, type: text, group: contact, when: {open: true}}
      - {name: shifts, label: Shifts, type: text, group: contact, when: {hours: {more: 10, less: 40}, kind: {not: volunteer}}}
`))
	if err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry(Core(), jobSource(t), added)
	if problems := registry.Problems(); len(problems) > 0 {
		t.Fatalf("a tab added: %v", problems)
	}
	def, _ := registry.Type("job")
	if len(def.Groups) != 3 || def.Groups[2].Name != "contact" {
		t.Errorf("groups: %v", def.Groups)
	}
	// the metadata: a field of the shared metadata in a tab of its own, one of a type in a tab no group defines, a group
	// of a type with the name of a shared one
	metaTabs, err := ParseSource("extension meta", []byte(`meta_groups: [{name: social, label: Sharing}]
meta:
  - {name: share_text, label: Text when shared, type: text, group: social}
  - {name: share_image, label: Image when shared, type: image, group: search}
extend:
  job:
    meta_groups: [{name: social, label: Social}]
    meta:
      - {name: notes, label: Notes, type: text, group: archive}
`))
	if err != nil {
		t.Fatal(err)
	}
	problems := strings.Join(NewRegistry(Core(), jobSource(t), metaTabs).Problems(), "\n")
	for _, want := range []string{
		`shared meta: field "share_image": group "search" is none of the groups of the metadata`,
		`type "job" meta: field "notes": group "archive" is none of the groups of the metadata`,
		`type "job": meta group "social" is a group of the shared metadata already`,
	} {
		if !strings.Contains(problems, want) {
			t.Errorf("problems %q lack %q", problems, want)
		}
	}
	if strings.Contains(problems, "share_text") || strings.Contains(problems, "keywords") {
		t.Errorf("a field in a tab of the metadata: %q", problems)
	}
	if got := NewRegistry(Core(), jobSource(t), metaTabs).MetaGroups("job"); len(got) != 3 || got[0].Name != "social" ||
		got[1].Name != "general" || got[2].Name != "search" {
		t.Errorf("the tabs of the metadata of a job: the shared first, then its own: %v", got)
	}
	again, _ := ParseSource("extension again", []byte("extend:\n  job:\n    groups: [{name: offer, label: O}]\n"+
		"    fields: [{name: y, type: text}]\n"))
	if problems := strings.Join(NewRegistry(Core(), jobSource(t), again).Problems(), "\n"); !strings.Contains(
		problems, `group "offer" exists already`) {
		t.Errorf("a group of the type again: %q", problems)
	}
}

// A field another source adds stands where it says in the form of the type: right after a field of it (after those
// added there before it), right before one, or without a place at the end; a field it names that the type does not
// have is reported, as a place where a field cannot have one: in its own type, in an entry, after and before at once.
func TestAnAddedFieldStandsWhereItSays(t *testing.T) {
	added := mustSource(t, `extend:
  job:
    groups: [{name: contact, label: Contact}]
    fields:
      - {name: badge, label: Badge, type: text, before: place}
      - {name: rate, label: Rate, type: text, after: kind}
      - {name: shift, label: Shift, type: text, after: kind}
      - {name: phone, label: Phone, type: text, group: contact}
      - {name: begins, label: Begins, type: date, group: apply, after: reference}
`)
	registry := NewRegistry(Core(), jobSource(t), added)
	if problems := registry.Problems(); len(problems) > 0 {
		t.Fatalf("fields with a place: %v", problems)
	}
	def, _ := registry.Type("job")
	var names []string
	for _, field := range def.Fields {
		names = append(names, field.Name)
	}
	want := "badge place kind rate shift hours summary reference begins open deadline tasks phone"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("the fields of a job:\n got %s\nwant %s", got, want)
	}
	for name, tc := range map[string]struct{ text, problem string }{
		"no such field": {"extend:\n  job:\n    fields: [{name: x, type: text, after: shade}]\n",
			`field "x" is to stand after "shade", which it does not have`},
		"after and before": {"extend:\n  job:\n    fields: [{name: x, type: text, after: place, before: kind}]\n",
			`field "x": stands after one field or before one, not both`},
		"its own type": {"types:\n  own:\n    title: Own\n    fields: [{name: a, type: text}, " +
			"{name: b, type: text, after: a}]\n", `field "b": after and before are for a field added to a type of another`},
		"an entry": {"extend:\n  job:\n    fields: [{name: x, type: list, fields: [{name: a, type: text}, " +
			"{name: b, type: text, before: a}]}]\n", `field "b": after and before are for a field added`},
	} {
		source, err := ParseSource("extension more", []byte(tc.text))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		problems := strings.Join(append(source.Problems(), NewRegistry(Core(), jobSource(t), source).Problems()...), "\n")
		if !strings.Contains(problems, tc.problem) {
			t.Errorf("%s: problems %q, want %q", name, problems, tc.problem)
		}
	}
}

// Of a field of any kind, a list or the rule of a recurring event say, a condition asks whether it is filled in or
// empty; to compare its value with others is only for text, a choice, yes or no and a number.
func TestAConditionAsksAFieldOfAnyKindWhetherItIsFilledIn(t *testing.T) {
	added := mustSource(t, `extend:
  job:
    fields:
      - {name: lead_note, label: A note on who leads, type: text, when: {tasks: {not: ""}}}
      - {name: no_tasks, label: Why there are none, type: text, when: {tasks: ""}}
`)
	if problems := NewRegistry(Core(), jobSource(t), added).Problems(); len(problems) > 0 {
		t.Fatalf("conditions on a list being filled in: %v", problems)
	}
	filled := Condition{Not: Values{""}}
	for value, want := range map[string]bool{"a rule": true, "a list": true, "an empty list": false, "nothing": false} {
		values := map[string]any{"a rule": map[string]any{"freq": "weekly"}, "a list": []any{map[string]any{"task": "a"}},
			"an empty list": []any{}, "nothing": nil}
		if got := filled.Holds(values[value]); got != want {
			t.Errorf("filled in, of %s: %v, want %v", value, got, want)
		}
	}
	// in the core, the notes on single dates of an event show once it repeats
	event, _ := NewRegistry(Core()).Type("event")
	for _, field := range event.Fields {
		if field.Name == "date_notes" && (field.Shown(map[string]any{}) ||
			!field.Shown(map[string]any{"repeat": map[string]any{"freq": "weekly"}})) {
			t.Errorf("the notes on dates show while the event does not repeat, or not once it does: %v", field.When)
		}
	}
}

// Publishing checks the length and the form of a text, and leaves out a field whose condition the page does not meet:
// it need not be filled and its value is not checked; in an entry of a list as well.
func TestAPageIsCheckedByTheRulesOfItsTextsAndItsConditions(t *testing.T) {
	registry := NewRegistry(Core(), jobSource(t))
	check := func(fields map[string]any) string {
		return strings.Join(registry.CheckModel(&model.Model{Type: "job", Title: "Job", Fields: fields}, nil), "\n")
	}
	if problems := check(map[string]any{"kind": "full-time", "open": false}); problems != "" {
		t.Errorf("hours and deadline do not show: %s", problems)
	}
	problems := check(map[string]any{"kind": "part-time", "open": true, "summary": "Short", "reference": "ab-12"})
	for _, want := range []string{
		`"Hours a week" is required`, `"Apply by" is required`,
		`"Summary" must have at least 10 characters, has 5`, `"Reference" does not have the form the field asks for`,
	} {
		if !strings.Contains(problems, want) {
			t.Errorf("problems %q lack %q", problems, want)
		}
	}
	long := strings.Repeat("ä", 41)
	if problems := check(map[string]any{"summary": long, "reference": "AB-1234"}); !strings.Contains(problems,
		`"Summary" may have at most 40 characters, has 41`) || strings.Contains(problems, "Reference") {
		t.Errorf("characters, not bytes, and a reference of the form: %s", problems)
	}
	// a value of a field that does not show stays, unchecked
	if problems := check(map[string]any{"kind": "volunteer", "hours": "many"}); problems != "" {
		t.Errorf("hours of a volunteer: %s", problems)
	}
	tasks := []any{
		map[string]any{"id": "task1", "task": "Lead the choir", "lead": true},
		map[string]any{"id": "task2", "task": "Bake"},
	}
	if problems := check(map[string]any{"tasks": tasks}); !strings.Contains(problems,
		`"Tasks" entry 1: "Who leads" is required`) || strings.Contains(problems, "entry 2") {
		t.Errorf("in an entry: %s", problems)
	}
}

// In a translation, a field that shows by a field it shares with its original is checked in the original, which has
// the value of the condition.
func TestATranslationLeavesAConditionOnASharedFieldToItsOriginal(t *testing.T) {
	registry := NewRegistry(Core(), jobSource(t))
	translation := &model.Model{
		Type: "job", Title: "Stelle", Fields: map[string]any{"summary": "Kurz"},
		Meta: map[string]any{"translation_of": "ref:/jobs/one"},
	}
	problems := strings.Join(registry.CheckModel(translation, nil), "\n")
	if strings.Contains(problems, "Hours") || strings.Contains(problems, "Apply by") {
		t.Errorf("conditions on shared fields: %s", problems)
	}
	if !strings.Contains(problems, `"Summary" must have at least 10 characters`) {
		t.Errorf("the rules of its own texts: %s", problems)
	}
}
