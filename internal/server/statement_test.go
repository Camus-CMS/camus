package server_test

import (
	"strings"
	"testing"
)

// The statement on accessibility is a type of the core: every theme without a view of its own shows it in the parts
// of the model statement of the EU, the status with the standard, what is not accessible as running text, the day it
// was prepared and how, where to report a barrier and the enforcement body.
func TestEveryThemeShowsTheStatementOnAccessibility(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/accessibility.yaml", `type: accessibility-statement
title: Accessibility
fields:
  scope: demo.example.org
  issues: |
    - Some images have no description yet ([Our club](ref:/news/a)).
  prepared: 2026-11-30
  method: external
  feedback_email: access@example.org
  enforcement: |
    The enforcement body
    1 Main Street
`)
	body := do(env.handler("editorial"), "GET", "/_camus/preview/demo/accessibility?camus-view=plain", asEditor).Body.String()
	for _, want := range []string{
		`<p class="lead">This statement applies to demo.example.org.</p>`,
		"<h2>Compliance status</h2>",
		"This website is partially compliant with EN 301 549 (WCAG 2.1, level AA), owing to the non-compliances " +
			"listed below.",
		"<h2>Content that is not accessible</h2>",
		`<li>Some images have no description yet (<a href="/_camus/preview/demo/news/a"`,
		"This statement was prepared on 30 November 2026.",
		"It is based on an assessment by a third party.",
		`<a href="mailto:access@example.org">access@example.org</a>`,
		"The enforcement body<br>1 Main Street",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the statement lacks %s:\n%s", want, body)
		}
	}
}
