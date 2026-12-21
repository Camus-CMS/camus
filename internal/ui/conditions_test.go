package ui

import (
	"encoding/json"
	"os/exec"
	"testing"

	"github.com/camus-cms/camus/internal/schema"
	"github.com/goccy/go-yaml"
)

// The form of a page shows a field by its condition (js/field-rules.js) as the check at publish does
// (schema.FieldDef.Shown): one of the values, none of them, filled in, empty, more and less than a number, on a text,
// a choice of one or several, a yes or no and a number, and on a field without a value. The conditions reach the
// script as the server sends them, as JSON.
func TestTheFormShowsAFieldByItsConditionAsThePublishCheckDoes(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	conditions := []string{
		`a`, `[a, b]`, `{not: a}`, `{not: ""}`, `""`, `true`, `false`, `{not: true}`, `3`, `{more: 1}`,
		`{less: 2.5}`, `{more: 0, less: 10}`, `{more: -1}`, `{is: [a, b], not: c}`, `{is: "", not: false}`,
	}
	values := []any{
		nil, "", "  ", "a", "b", "c", "x", true, false, 0, 1, 2, 2.5, 3, "3", " 10 ", "ten",
		[]any{"a", "c"}, []any{"b"}, []any{},
	}
	type check struct {
		When  map[string]schema.Condition `json:"when"`
		Value any                         `json:"value"`
	}
	var checks []check
	var want []bool
	for _, condition := range conditions {
		var field schema.FieldDef
		if err := yaml.Unmarshal([]byte("{name: f, type: text, when: {k: "+condition+"}}"), &field); err != nil {
			t.Fatalf("%s: %v", condition, err)
		}
		for _, value := range values {
			checks = append(checks, check{field.When, value})
			want = append(want, field.Shown(map[string]any{"k": value}))
		}
	}
	cases, err := json.Marshal(checks)
	if err != nil {
		t.Fatal(err)
	}
	program := `global.window = {Camus: {t: (text) => text}};
require("./web/js/field-rules.js");
const checks = ` + string(cases) + `;
console.log(JSON.stringify(checks.map((c) => window.Camus.fieldRules.shownWith({when: c.when}, {k: c.value}))));`
	out, err := exec.Command(node, "-e", program).Output()
	if err != nil {
		t.Fatal(err)
	}
	var got []bool
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err, string(out))
	}
	for i, c := range checks {
		if i >= len(got) || got[i] != want[i] {
			when, _ := json.Marshal(c.When)
			t.Errorf("%s with %#v: the form says otherwise than the check (%v)", when, c.Value, want[i])
		}
	}
}
