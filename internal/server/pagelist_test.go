package server_test

import (
	"strings"
	"testing"
)

// The element "page-list" on the overview of the openings of an extension: those whose deadline has passed are not
// listed, the others in the order of their deadline; the site publishes with it.
func TestAListOfPagesShowsTheOpeningsUntilTheirDeadline(t *testing.T) {
	jobs := newEnv(t)
	jobs.write("extensions/jobs/extension.yaml", "title: Jobs\nversion: 1.0.0\neditable: true\n")
	jobs.write("extensions/jobs/types.yaml", "types:\n  opening:\n    title: Opening\n    fields:\n"+
		"      - {name: deadline, label: Apply by, type: date}\n"+
		"      - {name: teaser, label: Short description, type: textarea}\n")
	jobs.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  extensions: [jobs]\n")
	jobs.write("sites/demo/jobs/index.yaml", `type: page
title: Jobs
fields:
  elements:
    - {type: page-list, title: Open positions, page_type: opening, sort: field, sort_field: deadline, limit: 6,
       until: deadline, layout: list, empty_text: Nothing open right now.}
    - {type: page-list, page_type: event, sort: date, limit: 3}
`)
	jobs.write("sites/demo/jobs/cook.yaml", "type: opening\ntitle: Cook\nfields:\n  deadline: \"2999-12-31\"\n")
	jobs.write("sites/demo/jobs/waiter.yaml", "type: opening\ntitle: Waiter\nfields:\n  deadline: \"2999-06-30\"\n")
	jobs.write("sites/demo/jobs/baker.yaml", "type: opening\ntitle: Baker\nfields:\n  deadline: \"2000-01-31\"\n")
	jobs.write("sites/demo/jobs/driver.yaml", "type: opening\ntitle: Driver\n")

	body := do(jobs.handler("editorial"), "GET", "/jobs", asEditor, viewing).Body.String()
	if !strings.Contains(body, `<section class="el el-page-list"`) || !strings.Contains(body, "<h2>Open positions</h2>") {
		t.Fatalf("no list of pages:\n%s", body)
	}
	if !inOrder(body, "Waiter", "Cook", "Driver") || strings.Contains(body, "Baker") {
		t.Errorf("not the open positions by their deadline, the one without last, the one past left out:\n%s", body)
	}
	// a list with nothing in it says nothing to visitors, and what to do while the page is edited
	if strings.Contains(body, "Nothing to list yet.") {
		t.Errorf("an empty list speaks to visitors:\n%s", body)
	}
	edited := do(jobs.handler("editorial"), "GET", "/jobs", asEditor).Body.String()
	if !strings.Contains(edited, "Nothing to list yet.") {
		t.Errorf("an empty list says nothing while the page is edited:\n%s", edited)
	}

	jobs.write("sites/demo/jobs/cook.yaml", "type: opening\ntitle: Cook\nfields:\n  deadline: \"2000-01-01\"\n")
	jobs.write("sites/demo/jobs/waiter.yaml", "type: opening\ntitle: Waiter\nfields:\n  deadline: \"2000-01-01\"\n")
	jobs.write("sites/demo/jobs/driver.yaml", "type: opening\ntitle: Driver\nfields:\n  deadline: \"2000-01-01\"\n")
	body = do(jobs.handler("editorial"), "GET", "/jobs", asEditor, viewing).Body.String()
	if !strings.Contains(body, `<p class="empty">Nothing open right now.</p>`) {
		t.Errorf("no text when nothing is open:\n%s", body)
	}
	if err := jobs.publishAll(); err != nil {
		t.Fatal(err)
	}
}
