package ui

import (
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The scripts of the UI are classic scripts that share window.Camus (C). Each one takes at its top, in one
// `const { … } = C;`, what scripts before it added, and adds its own at its end (`Object.assign(C, { … })`,
// `C.views.x = …`). What a later script adds (the app's router, the cycle between the form and the content elements)
// is read as C.name when it is needed. index.html loads them in an order in which every script finds what it takes.
func TestEveryScriptTakesWhatTheScriptsBeforeItAdd(t *testing.T) {
	files, _ := fs.Sub(embedded, "web")
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, m := range regexp.MustCompile(`<script src="(js/[^"]+)"`).FindAllStringSubmatch(string(index), -1) {
		order = append(order, m[1])
	}
	if len(order) < 20 {
		t.Fatalf("index.html loads only %d scripts", len(order))
	}

	imports := regexp.MustCompile(`(?m)^  const \{([^}]*)\} = C;`) // at the top of the IIFE, not inside a function
	assigned := regexp.MustCompile(`(?m)^\s*C\.([A-Za-z][A-Za-z0-9]*) = `)
	assignedAll := regexp.MustCompile(`(?s)Object\.assign\(C, \{([^}]*)\}\)`)
	reads := regexp.MustCompile(`\bC\.([A-Za-z][A-Za-z0-9]*)\b`)
	names := func(list string) []string {
		var out []string
		for _, part := range strings.Split(list, ",") {
			name, _, _ := strings.Cut(strings.TrimSpace(part), ":")
			if name = strings.TrimSpace(name); name != "" {
				out = append(out, name)
			}
		}
		return out
	}

	sources := map[string]string{}
	addedBy := map[string]string{} // name → the script that adds it
	for _, script := range order {
		b, err := fs.ReadFile(files, script)
		if err != nil {
			t.Fatalf("%s: %v", script, err)
		}
		src := string(b)
		sources[script] = src
		for _, m := range assigned.FindAllStringSubmatch(src, -1) {
			addedBy[m[1]] = script
		}
		for _, m := range assignedAll.FindAllStringSubmatch(src, -1) {
			for _, name := range names(m[1]) {
				addedBy[name] = script
			}
		}
	}

	position := map[string]int{}
	for i, script := range order {
		position[script] = i
	}
	for i, script := range order {
		src := sources[script]
		for _, m := range imports.FindAllStringSubmatch(src, -1) {
			for _, name := range names(m[1]) {
				by, ok := addedBy[name]
				switch {
				case !ok:
					t.Errorf("%s takes %q, which no script adds", script, name)
				case position[by] >= i:
					t.Errorf("%s takes %q, which %s adds only after it: load it later, or read C.%s when needed",
						script, name, by, name)
				}
			}
		}
		for _, m := range reads.FindAllStringSubmatch(src, -1) {
			if name := m[1]; name != "views" {
				if _, ok := addedBy[name]; !ok {
					t.Errorf("%s reads C.%s, which no script adds", script, name)
				}
			}
		}
	}
}

// The editor of direct editing is made of classic scripts too, which share window.Camus.inline (E): inline/core.js
// creates it, every other one takes from it at its top what the scripts before it add, and adds its own at its end.
// render.EditorScripts injects them into the page in that order.
func TestEveryEditorScriptTakesWhatTheScriptsBeforeItAdd(t *testing.T) {
	files, _ := fs.Sub(embedded, "web")
	edit, err := os.ReadFile("../render/edit.go")
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, m := range regexp.MustCompile(`/_camus/ui/(inline[^"]*\.js)"`).FindAllStringSubmatch(string(edit), -1) {
		order = append(order, m[1])
	}
	if len(order) < 5 || order[0] != "inline/core.js" {
		t.Fatalf("render.EditorScripts loads %v", order)
	}
	imports := regexp.MustCompile(`(?m)^  const \{([^}]*)\} = E;`)
	adds := regexp.MustCompile(`(?s)(?:C\.inline = |Object\.assign\(E, )\{([^}]*)\}`)
	addedAt := map[string]int{}
	for i, script := range order {
		b, err := fs.ReadFile(files, script)
		if err != nil {
			t.Fatalf("%s: %v", script, err)
		}
		src := string(b)
		for _, m := range imports.FindAllStringSubmatch(src, -1) {
			for _, part := range strings.Split(m[1], ",") {
				name := strings.TrimSpace(part)
				if name == "" {
					continue // after the last name
				}
				if at, ok := addedAt[name]; !ok || at >= i {
					t.Errorf("%s takes %q, which no script before it adds", script, name)
				}
			}
		}
		for _, m := range adds.FindAllStringSubmatch(src, -1) {
			for _, part := range strings.Split(m[1], ",") {
				if name, _, _ := strings.Cut(strings.TrimSpace(part), ":"); name != "" {
					addedAt[strings.TrimSpace(name)] = i
				}
			}
		}
	}
}
