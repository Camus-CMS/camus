package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A pattern holds content elements that many pages show through the element "pattern": as the pattern has them when
// the site is published, in the language of the page, found by the search with the page, and changed only in the
// pattern, so that the editor marks none of its texts in a page. The pattern itself is no page of the live site, and a
// pattern that a pattern shows shows nothing.
func TestAPatternIsShownByThePagesThatShowIt(t *testing.T) {
	env, sites := shippedSites(t, "demo")
	files := map[string]string{
		"_patterns/opening-hours.yaml": `type: pattern
title: Opening hours
fields:
  synced: true
  elements:
    - {type: text, body: "Open Tuesday to Sunday, the shimmerquokka hours."}
    - {type: pattern, pattern: ["ref:/_patterns/opening-hours"]}
`,
		"de/_patterns/oeffnungszeiten.yaml": `type: pattern
title: Öffnungszeiten
meta:
  translation_of: ref:/_patterns/opening-hours
fields:
  elements:
    - {type: text, body: "Geöffnet von Dienstag bis Sonntag."}
`,
		"visit.yaml": `type: page
title: Visit us
fields:
  elements:
    - {type: text, body: "Find us by the lake."}
    - {type: pattern, pattern: ["ref:/_patterns/opening-hours"]}
`,
		"contact.yaml": `type: page
title: Contact
fields:
  elements:
    - {type: pattern, pattern: ["ref:/_patterns/opening-hours"]}
`,
		"de/besuch.yaml": `type: page
title: Besuch
meta:
  translation_of: ref:/visit
fields:
  elements:
    - {type: pattern, pattern: ["ref:/_patterns/opening-hours"]}
`,
	}
	write := func(name, text string) {
		t.Helper()
		file := filepath.Join(sites, "demo", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range files {
		write(name, text)
	}
	editorial := env.handler("editorial")
	publish(t, editorial, "Opening hours")
	live := env.handler("live")
	demo := host("demo.localtest.me")
	eventually(t, "demo", func() bool { return do(live, "GET", "/visit", demo).Code == 200 })

	visit := do(live, "GET", "/visit", demo).Body.String()
	shown := between(visit, `class="el el-pattern"`, "</div>\n</div>")
	if !strings.Contains(shown, "the shimmerquokka hours") || strings.Count(visit, "shimmerquokka") != 1 {
		t.Errorf("the page shows the elements of the pattern, the pattern in it nothing: %s", shown)
	}
	if strings.Contains(visit, "data-camus-pattern") {
		t.Errorf("visitors see no mark of the editor: %s", shown)
	}
	if contact := do(live, "GET", "/contact", demo).Body.String(); !strings.Contains(contact, "the shimmerquokka hours") {
		t.Errorf("another page shows the same pattern: %s", contact)
	}
	if german := do(live, "GET", "/de/besuch", demo).Body.String(); !strings.Contains(german, "Geöffnet von Dienstag") ||
		strings.Contains(german, "shimmerquokka") {
		t.Errorf("a German page shows the German version of the pattern: %s", german)
	}
	if code := do(live, "GET", "/_patterns/opening-hours", demo).Code; code != 404 {
		t.Errorf("the pattern is no page of the live site: %d", code)
	}
	if found := do(live, "GET", "/search?q=shimmerquokka", demo).Body.String(); !strings.Contains(found, "/visit") ||
		!strings.Contains(found, "/contact") || strings.Contains(found, "/_patterns/") {
		t.Errorf("the search finds the pages by the text of their pattern, and not the pattern: %s", found)
	}

	// While editing, the wrapper names the pattern, for the line the editor writes above it and the button that opens
	// it; its texts are no fields of the page.
	edited := do(editorial, "GET", "/visit", asEditor, demo).Body.String()
	editedPattern := between(edited, `class="el el-pattern"`, "</div>\n</div>")
	if !strings.Contains(editedPattern, `data-camus-pattern="/sites/demo/_patterns/opening-hours.yaml"`) ||
		!strings.Contains(editedPattern, `data-camus-pattern-title="Opening hours"`) {
		t.Errorf("the pattern while editing: %s", editedPattern)
	}
	if inner := editedPattern[strings.Index(editedPattern, ">"):]; !strings.Contains(inner, "the shimmerquokka hours") ||
		strings.Contains(inner, "data-camus-field") || strings.Contains(inner, "data-camus-element=") {
		t.Errorf("the elements of the pattern are changed in the pattern, not in the page: %s", inner)
	}
	// A pattern that is not there cannot be published (a broken link); while editing its wrapper is there, empty, and
	// names none (the editor says it is not there any more).
	write("gone.yaml", "type: page\ntitle: Gone\nfields:\n  elements:\n    - {type: pattern, pattern: [\"ref:/_patterns/gone\"]}\n")
	gone := do(editorial, "GET", "/gone", asEditor, demo).Body.String()
	if shown := between(gone, `class="el el-pattern"`, "</div>"); shown == "" || strings.Contains(shown, "data-camus-pattern") {
		t.Errorf("while editing, a pattern that is gone leaves an empty wrapper: %s", shown)
	}
	if err := os.Remove(filepath.Join(sites, "demo", "gone.yaml")); err != nil {
		t.Fatal(err)
	}

	// A change to the pattern shows on every page that shows it once it is published.
	write("_patterns/opening-hours.yaml", strings.Replace(files["_patterns/opening-hours.yaml"], "Tuesday to Sunday",
		"every day but Monday", 1))
	publish(t, editorial, "Opening hours changed")
	eventually(t, "the changed pattern", func() bool {
		return strings.Contains(do(live, "GET", "/contact", demo).Body.String(), "every day but Monday")
	})
	if visit := do(live, "GET", "/visit", demo).Body.String(); !strings.Contains(visit, "every day but Monday") {
		t.Errorf("every page shows the changed pattern: %s", between(visit, `class="el el-pattern"`, "</div>"))
	}
}
