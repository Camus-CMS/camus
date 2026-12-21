package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every content element has the settings of its display: an anchor that a link leads to, a background, and the times
// it is shown from and until. The live site leaves out an element outside its times, in the page, in its JSON and in
// the search; the editor shows it with its times, marked where it is not shown now. An anchor that is none is refused
// at publish (see the schema).
func TestTheDisplayOfAnElement(t *testing.T) {
	env, sites := shippedSites(t, "demo")
	const page = `type: page
title: Opening hours
fields:
  elements:
    - {type: note, tone: tip, body: "Doors open at seven.", anchor: doors, background: accent}
    - {type: button, label: Buy tickets, link: "ref:/", shown_from: "2999-01-01T10:00"}
    - {type: text, body: "Closed for the holidays, wintersleep.", shown_until: "2001-01-07T00:00"}
    - {type: text, body: "Open all year.", shown_from: "2001-01-01T00:00", shown_until: "2999-01-01T00:00"}
    - {type: divider, look: line, background: framed}
`
	if err := os.WriteFile(filepath.Join(sites, "demo", "opening-hours.yaml"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	publish(t, env.handler("editorial"), "Opening hours")
	live := env.handler("live")
	eventually(t, "demo", func() bool { return do(live, "GET", "/opening-hours", host("demo.localtest.me")).Code == 200 })

	shown := do(live, "GET", "/opening-hours", host("demo.localtest.me")).Body.String()
	if note := between(shown, `class="el el-note is-tip"`, "</aside>"); !strings.Contains(note, ` id="doors"`) ||
		!strings.Contains(note, ` data-el-background="accent"`) {
		t.Errorf("the note has its anchor and its background: %s", note)
	}
	if strings.Count(shown, "<style>:where([data-el-background])") != 1 {
		t.Errorf("the rules of the display come once")
	}
	if divider := between(shown, `class="el el-divider`, ">"); strings.Contains(divider, " id=") ||
		!strings.Contains(divider, `data-el-background="framed"`) {
		t.Errorf("a background without an anchor: %s", divider)
	}
	if strings.Contains(shown, "Buy tickets") || strings.Contains(shown, "wintersleep") ||
		!strings.Contains(shown, "Open all year.") || strings.Contains(shown, "data-camus-timed") {
		t.Errorf("only the element within its times shows, without the marks of the editor")
	}
	api := do(live, "GET", "/opening-hours.json", host("demo.localtest.me")).Body.String()
	if strings.Contains(api, "Buy tickets") || strings.Contains(api, "wintersleep") ||
		!strings.Contains(api, "Open all year.") {
		t.Errorf("the JSON of the page leaves out what it does not show: %s", api)
	}
	if found := do(live, "GET", "/search?q=wintersleep", host("demo.localtest.me")).Body.String(); strings.Contains(
		found, "/opening-hours") {
		t.Errorf("the search finds no text of a timed element")
	}

	// The editor shows every element, a timed one with its times, marked where it is not shown now.
	edited := do(env.handler("editorial"), "GET", "/opening-hours", asEditor, host("demo.localtest.me")).Body.String()
	button := between(edited, `class="el el-button`, ">")
	if !strings.Contains(button, `data-camus-timed="Shown from 1 Jan 2999, 10 am"`) ||
		!strings.Contains(button, "data-camus-off") {
		t.Errorf("the button not shown yet, while editing: %s", button)
	}
	const times = `data-camus-timed="Shown from 1 Jan 2001, 12 am until 1 Jan 2999, 12 am"`
	if open := between(edited, times, "Open all year."); !strings.Contains(edited, times) ||
		strings.Contains(open, "data-camus-off") {
		t.Errorf("the text shown now is marked with its times, not as hidden: %s", open)
	}
}
