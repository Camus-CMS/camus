package camus

import (
	"strings"
	"testing"
)

// A program of its own adds a document, which the help assistant answers from as from those of Camus; a name of Camus
// cannot be taken.
func TestAProgramAddsAGuide(t *testing.T) {
	RegisterGuide(Guide{Name: "EDITION", Weight: 0.5, Markdown: func(lang string) string { return "# Edition " + lang }})
	t.Cleanup(func() { guides = nil })
	var names []string
	for _, doc := range Guides("de") {
		names = append(names, doc.Name)
		if doc.Name == "EDITION" && (doc.Markdown != "# Edition de" || doc.Weight != 0.5) {
			t.Errorf("the guide: %+v", doc)
		}
		if doc.Name == "README" && (doc.Weight != 1.3 || !strings.Contains(doc.Markdown, "Camus")) {
			t.Errorf("the README: %.80s %v", doc.Markdown, doc.Weight)
		}
	}
	if got := strings.Join(names, " "); got != "README SETUP SITES EDITORIAL AI API CONCEPTS OPERATIONS HANDBOOK PLUGINS ROADMAP DAM EDITION" {
		t.Errorf("the guides: %s", got)
	}
	defer func() {
		if recover() == nil {
			t.Error("a second README was taken")
		}
	}()
	RegisterGuide(Guide{Name: "README", Markdown: func(string) string { return "" }})
}
