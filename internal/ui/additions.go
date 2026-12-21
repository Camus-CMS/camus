package ui

import (
	"fmt"
	"html"
	"io/fs"
	"path"
	"strings"
	"sync"
)

// Addition is what a program built on Core adds to the editorial UI (see Register), its part of what it adds to the
// editorial API (see admin.Addition): its files, served under /_camus/ui/<Name>/, and of them the scripts and style
// sheets the UI loads. Its scripts come after those of Core and before app.js (see index.html): they take what Core's
// scripts add to window.Camus, and add a view with its address and its entry in the rail (C.addView in util.js), and
// their texts in German (C.i18n.add). The content security policy holds for them as for Core's own: no inline code,
// nothing from elsewhere.
type Addition struct {
	Name    string
	Files   fs.FS
	Scripts []string // paths in Files, loaded in this order
	Styles  []string // paths in Files
}

var (
	additionsMu sync.Mutex
	additions   []Addition
)

// Register adds a part to the editorial UI, usually in the init function of a package. Its name is that of a folder of
// its own beside those of Core (js, inline); one that is taken is a programming error.
func Register(addition Addition) {
	additionsMu.Lock()
	defer additionsMu.Unlock()
	core, _ := fs.Sub(embedded, "web")
	_, taken := fs.Stat(core, addition.Name)
	if addition.Name == "" || strings.ContainsAny(addition.Name, "/.") || taken == nil || addition.Files == nil {
		panic(fmt.Sprintf("ui: Register with the name %q, which is taken or no name of a folder, or without files",
			addition.Name))
	}
	for _, other := range additions {
		if other.Name == addition.Name {
			panic("ui: Register called twice for " + addition.Name)
		}
	}
	additions = append(additions, addition)
}

// registered are the additions to the UI.
func registered() []Addition {
	additionsMu.Lock()
	defer additionsMu.Unlock()
	return append([]Addition(nil), additions...)
}

// readFile reads a file of the UI: of Core, or of an addition under its name; index.html with the scripts and style
// sheets of the additions.
func readFile(core fs.FS, name string) ([]byte, error) {
	added := registered()
	if first, rest, ok := strings.Cut(name, "/"); ok {
		for _, addition := range added {
			if addition.Name == first {
				return fs.ReadFile(addition.Files, rest)
			}
		}
	}
	data, err := fs.ReadFile(core, name)
	if err != nil || name != "index.html" || len(added) == 0 {
		return data, err
	}
	var scripts, styles strings.Builder
	for _, addition := range added {
		for _, file := range addition.Styles {
			fmt.Fprintf(&styles, "\n    <link rel=\"stylesheet\" href=\"%s\" />",
				html.EscapeString(path.Join(addition.Name, file)))
		}
		for _, file := range addition.Scripts {
			fmt.Fprintf(&scripts, "<script src=\"%s\" defer></script>\n    ",
				html.EscapeString(path.Join(addition.Name, file)))
		}
	}
	page := string(data)
	page = strings.Replace(page, `<link rel="stylesheet" href="app.css" />`,
		`<link rel="stylesheet" href="app.css" />`+styles.String(), 1)
	page = strings.Replace(page, `<script src="js/app.js" defer></script>`,
		scripts.String()+`<script src="js/app.js" defer></script>`, 1)
	return []byte(page), nil
}
