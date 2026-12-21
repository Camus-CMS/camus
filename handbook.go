// Package camus holds what belongs to Camus as a whole rather than to one of its parts: its documents (the README, and
// in docs/ SETUP, SITES, EDITORIAL, AI, API, CONCEPTS, OPERATIONS, the editorial handbook, PLUGINS, DAM and ROADMAP,
// and those a program of its own adds, see RegisterGuide), which the help assistant of the editorial UI answers from
// (see package ai/help).
package camus

import (
	"embed"
	"sync"
)

//go:embed README.md README.de.md docs/SETUP.md docs/SETUP.de.md docs/SITES.md docs/SITES.de.md
//go:embed docs/EDITORIAL.md docs/EDITORIAL.de.md docs/AI.md docs/AI.de.md docs/API.md docs/API.de.md
//go:embed docs/CONCEPTS.md docs/CONCEPTS.de.md docs/OPERATIONS.md docs/OPERATIONS.de.md
//go:embed docs/HANDBOOK.md docs/HANDBOOK.de.md docs/PLUGINS.md docs/PLUGINS.de.md docs/DAM.md docs/DAM.de.md
//go:embed docs/ROADMAP.md docs/ROADMAP.de.md
var documents embed.FS

// Doc is a document of Camus in one language: its name, its Markdown, and how much a match in it counts for the
// questions of administrators (see Guides).
type Doc struct {
	Name     string
	Markdown string
	Weight   float64
}

// Guide is a document for whoever sets up, runs and extends Camus, as a program of its own adds it (see
// RegisterGuide): its name, how much a match in it counts (1 as the handbook; less for a document that describes plans
// as well, which an answer must not take for what there is), and its Markdown in a language of the editorial UI ("de",
// or "en" for any other).
type Guide struct {
	Name     string
	Weight   float64
	Markdown func(lang string) string
}

var (
	guidesMu sync.Mutex
	guides   []Guide
)

// RegisterGuide adds a document to those the help assistant answers the questions of administrators from, usually in
// the init function of the package of a program of its own that describes what it brings. A name twice is a
// programming error.
func RegisterGuide(guide Guide) {
	guidesMu.Lock()
	defer guidesMu.Unlock()
	for _, known := range append(builtIn(), guides...) {
		if known.Name == guide.Name || guide.Markdown == nil {
			panic("camus: RegisterGuide called twice for " + guide.Name + " or without its Markdown")
		}
	}
	guides = append(guides, guide)
}

// read is a document in a language: the German file for "de", the English one for any other; all but the README lie
// in docs/.
func read(name, lang string) string {
	file := name + ".md"
	if lang == "de" {
		file = name + ".de.md"
	}
	if name != "README" {
		file = "docs/" + file
	}
	data, err := documents.ReadFile(file)
	if err != nil {
		panic(err) // embedded: it is there
	}
	return string(data)
}

// Handbook is the editorial handbook in a language of the editorial UI.
func Handbook(lang string) string { return read("HANDBOOK", lang) }

// builtIn are the documents of Camus itself: the README says what Camus does and how to try it, SETUP how it is set
// up, SITES what the sites give their visitors, EDITORIAL and AI the editorial UI and its AI assistance, API its calls
// by example, CONCEPTS how it works inside, OPERATIONS how it is run, and these count most; the handbook is for the
// editors, PLUGINS how to set up and write a plugin, ROADMAP what is missing yet; DAM describes plans as well.
func builtIn() []Guide {
	of := func(name string) func(string) string { return func(lang string) string { return read(name, lang) } }
	return []Guide{
		{Name: "README", Weight: 1.3, Markdown: of("README")},
		{Name: "SETUP", Weight: 1.3, Markdown: of("SETUP")},
		{Name: "SITES", Weight: 1.3, Markdown: of("SITES")},
		{Name: "EDITORIAL", Weight: 1.3, Markdown: of("EDITORIAL")},
		{Name: "AI", Weight: 1.3, Markdown: of("AI")},
		{Name: "API", Weight: 1.3, Markdown: of("API")},
		{Name: "CONCEPTS", Weight: 1.3, Markdown: of("CONCEPTS")},
		{Name: "OPERATIONS", Weight: 1.3, Markdown: of("OPERATIONS")},
		{Name: "HANDBOOK", Weight: 1, Markdown: of("HANDBOOK")},
		{Name: "PLUGINS", Weight: 1, Markdown: of("PLUGINS")},
		{Name: "ROADMAP", Weight: 1, Markdown: of("ROADMAP")},
		{Name: "DAM", Weight: 0.8, Markdown: of("DAM")},
	}
}

// Guides are the documents for whoever sets up, runs and extends Camus, the handbook among them and those a program of
// its own added (see RegisterGuide), in a language of the editorial UI.
func Guides(lang string) []Doc {
	guidesMu.Lock()
	all := append(builtIn(), guides...)
	guidesMu.Unlock()
	out := make([]Doc, 0, len(all))
	for _, guide := range all {
		out = append(out, Doc{Name: guide.Name, Markdown: guide.Markdown(lang), Weight: guide.Weight})
	}
	return out
}
