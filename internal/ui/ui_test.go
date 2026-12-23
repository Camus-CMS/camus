package ui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/authz"
)

// The UI runs under a strict CSP (no inline code, no unsafe-eval). jsdom
// does not enforce a CSP, so the source is checked statically for everything that would violate it
// or smuggle content in as markup.
func TestSourceFollowsTheContentSecurityPolicy(t *testing.T) {
	files, _ := fs.Sub(embedded, "web")
	forbiddenJS := map[string]*regexp.Regexp{
		"innerHTML/outerHTML":    regexp.MustCompile(`\.(inner|outer)HTML`),
		"insertAdjacentHTML":     regexp.MustCompile(`insertAdjacentHTML`),
		"document.write":         regexp.MustCompile(`document\.write`),
		"eval":                   regexp.MustCompile(`\beval\s*\(`),
		"Function constructor":   regexp.MustCompile(`new\s+Function\s*\(`),
		"string timers":          regexp.MustCompile(`set(Timeout|Interval)\s*\(\s*['"` + "`" + `]`),
		"style attribute":        regexp.MustCompile(`setAttribute\(\s*['"]style['"]`),
		"javascript: URL":        regexp.MustCompile(`javascript:`),
		"inline event attribute": regexp.MustCompile(`setAttribute\(\s*['"]on[a-z]+['"]`),
		"external URL":           regexp.MustCompile(`['"]https?://`),
	}
	count := 0
	err := fs.WalkDir(files, ".", func(filePath string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := fs.ReadFile(files, filePath)
		src := string(b)
		count++
		switch {
		case strings.HasSuffix(filePath, ".js"):
			src = strings.ReplaceAll(src, `'http://www.w3.org/2000/svg'`, "") // the SVG namespace of the icons names, it loads nothing
			for name, re := range forbiddenJS {
				if loc := re.FindStringIndex(src); loc != nil {
					t.Errorf("%s uses %s: %.60q", filePath, name, src[loc[0]:])
				}
			}
		case strings.HasSuffix(filePath, ".html"):
			for name, re := range map[string]*regexp.Regexp{
				"inline script":  regexp.MustCompile(`(?s)<script(?:\s[^>]*)?>\s*[^<\s]`),
				"event handler":  regexp.MustCompile(`\son[a-z]+\s*=`),
				"style attr":     regexp.MustCompile(`\sstyle\s*=`),
				"style element":  regexp.MustCompile(`<style`),
				"javascript URL": regexp.MustCompile(`javascript:`),
				"external ref":   regexp.MustCompile(`(src|href)\s*=\s*["']https?://`),
			} {
				if re.MatchString(src) {
					t.Errorf("%s: %s is not allowed under the CSP", filePath, name)
				}
			}
		case strings.HasSuffix(filePath, ".css"):
			if regexp.MustCompile(`@import|url\(\s*['"]?https?:`).MatchString(src) {
				t.Errorf("%s loads external resources", filePath)
			}
		}
		return nil
	})
	if err != nil || count < 14 {
		t.Fatalf("expected all UI files to be embedded, found %d: %v", count, err)
	}
}

// Every script and stylesheet included in index.html exists and is served with the right type.
func TestEveryReferencedFileIsServed(t *testing.T) {
	files, _ := fs.Sub(embedded, "web")
	idx, _ := fs.ReadFile(files, "index.html")
	refs := regexp.MustCompile(`(?:src|href)="((?:js/|app)[^"]+)"`).FindAllStringSubmatch(string(idx), -1)
	if len(refs) < 13 {
		t.Fatalf("index.html references %d files", len(refs))
	}
	handler := Handler(&authz.Policy{UserHeader: "X-User", GroupsHeader: "X-Groups", DevUser: "dev", DevRoles: []string{"editor"}}, nil)
	for _, ref := range refs {
		r := httptest.NewRequest("GET", "/_camus/ui/"+ref[1], nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		want := map[string]string{".js": "text/javascript", ".css": "text/css"}[ref[1][strings.LastIndex(ref[1], "."):]]
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), want) || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %d %q", ref[1], w.Code, w.Header().Get("Content-Type"))
		}
	}
	// The icons: the SVG, and the PNGs for browsers without SVG favicons and for the home screen of iOS.
	icons := regexp.MustCompile(`<link rel="(?:icon|apple-touch-icon)" href="([^"]+)"`).FindAllStringSubmatch(string(idx), -1)
	if len(icons) != 3 {
		t.Errorf("index.html links %d icons", len(icons))
	}
	for _, icon := range icons {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/_camus/ui/"+icon[1], nil))
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/") {
			t.Errorf("%s: %d %q", icon[1], w.Code, w.Header().Get("Content-Type"))
		}
	}
	// Editing mode is not included by index.html but by render.InjectEditor.
	for name, want := range map[string]string{"inline.js": "text/javascript", "inline.css": "text/css", "js/markup.js": "text/javascript"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/_camus/ui/"+name, nil))
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), want) || w.Body.Len() < 500 {
			t.Errorf("%s: %d %q (%d bytes)", name, w.Code, w.Header().Get("Content-Type"), w.Body.Len())
		}
	}
	// Without a role there is nothing, not even the scripts.
	denied := Handler(&authz.Policy{UserHeader: "X-User", GroupsHeader: "X-Groups"}, nil)
	w := httptest.NewRecorder()
	denied.ServeHTTP(w, httptest.NewRequest("GET", "/_camus/ui/js/app.js", nil))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", w.Code)
	}
}

// Direct editing puts the toolbar of a container above its top edge. Inside, it would lie on top of the toolbar of the
// first element of the last column (both sit at the top end, the right where lines go from left to right). jsdom lays
// nothing out, so the rule that does it is pinned here; a browser has to confirm the look.
func TestTheToolbarOfAContainerSitsAboveIt(t *testing.T) {
	data, err := fs.ReadFile(embedded, "web/inline.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(data)
	container := regexp.MustCompile(`\.camus-el\[data-camus-element-type="columns"\] > \.camus-eltools \{([^}]*)\}`).FindStringSubmatch(css)
	if container == nil || !strings.Contains(container[1], "bottom: 100%") || !strings.Contains(container[1], "top: auto") {
		t.Errorf("the toolbar of a container sits above its top edge: %v", container)
	}
	nested := regexp.MustCompile(`\.camus-el \.camus-el\[data-camus-element-type="columns"\] > \.camus-eltools \{([^}]*)\}`).FindStringSubmatch(css)
	if nested == nil || !strings.Contains(nested[1], "inset-inline-start: 0") {
		t.Errorf("columns nested in a column align at the start, so two containers do not share a corner: %v", nested)
	}
	// the toolbar is shown while the pointer is anywhere inside the element, which is what makes it reachable
	shown := regexp.MustCompile(
		`\.camus-el:hover > \.camus-eltools,\s*\.camus-el:focus-within > \.camus-eltools \{\s*display: flex;\s*\}`,
	)
	if !shown.MatchString(css) {
		t.Error("toolbars appear on hover and focus")
	}
}

// Nothing in the bar of direct editing covers anything else, whatever the width and the language: its buttons never
// shrink below their labels (they were squeezed until two labels lay on top of each other), nor does the title (once the
// bar had more buttons, the German title was squeezed to nothing in every window from 74rem on, and the switch
// Draft | Saved lay on top of it); what does not fit goes to a second row. The bar is as wide as the German labels need
// in one row, about 92rem; with less, the state and "Submit for approval" are short, below 89.5rem the switch
// Draft | Saved gives way to an item of the menu, below 76.5rem the buttons form a second row at once, and on a phone
// the long labels give way to short ones and the devices to nothing. jsdom lays nothing out, so the rules are pinned
// here; a browser has to confirm the look.
func TestNothingInTheBarOfDirectEditingCoversAnything(t *testing.T) {
	data, err := fs.ReadFile(embedded, "web/inline.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(data)
	// the declarations of the rules with the selector, alone or in a list of selectors that ends the line with it
	rule := func(src, selector string) string {
		rules := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(selector) + `(?:,\n[^{}]*)? \{([^}]*)\}`)
		var all strings.Builder
		for _, m := range rules.FindAllStringSubmatch(src, -1) {
			all.WriteString(m[1])
		}
		return all.String()
	}
	media := func(query string) string {
		m := regexp.MustCompile(`(?s)@media `+regexp.QuoteMeta(query)+` \{(.*?)\n\}`).FindAllStringSubmatch(css, -1)
		if m == nil {
			t.Fatalf("no media query %s", query)
		}
		var all strings.Builder
		for _, block := range m {
			all.WriteString(block[1])
		}
		return all.String()
	}
	for selector, want := range map[string][]string{
		".camus-actions":            {"display: flex", "flex-shrink: 0"},
		".camus-actions .camus-btn": {"flex-shrink: 0", "white-space: nowrap"},
		".camus-title":              {"white-space: nowrap"},
		".camus-head":               {"width: min-content", "max-width: max-content"},
		".camus-people":             {"overflow: hidden", "overflow-wrap: anywhere"},
		".camus-bar .camus-short":   {"display: none"},
		".camus-noswitch":           {"display: none"},
	} {
		for _, w := range want {
			if !strings.Contains(rule(css, selector), w) {
				t.Errorf("%s: %q missing", selector, w)
			}
		}
	}
	if !regexp.MustCompile(`\.camus-actions,\n\.camus-tail \{`).MatchString(css) {
		t.Error("the menu and the eye keep their size as the buttons do")
	}
	if r := rule(css, ".camus-bar"); !strings.Contains(r, "width: min(92rem,") || !strings.Contains(r, "flex-wrap: wrap") {
		t.Errorf("the bar is as wide as its one row, and wraps where that does not fit: %q", r)
	}
	if r := rule(css, ".camus-people"); strings.Contains(r, "nowrap") {
		t.Errorf("the names of the others take the room of the buttons: %q", r)
	}
	short := media("(min-width: 89.51rem) and (max-width: 97rem), (max-width: 49rem)")
	if !strings.Contains(rule(short, ".camus-bar :is(.camus-status, .camus-actions) .camus-long"), "display: none") ||
		!strings.Contains(rule(short, ".camus-bar :is(.camus-status, .camus-actions) .camus-short"), "display: inline") {
		t.Error("where the longer labels do not fit in one row, the short ones replace them")
	}
	// the saved page is always within reach: by the switch, or by the menu where that has no room
	noSwitch := media("(min-width: 76.51rem) and (max-width: 89.5rem), (max-width: 49rem)")
	if !strings.Contains(rule(noSwitch, ".camus-bar:not(.comparing) .camus-version"), "display: none") ||
		!strings.Contains(rule(noSwitch, ".camus-bar .camus-noswitch"), "display: list-item") {
		t.Error("where the switch Draft | Saved gives way, the menu offers the saved page")
	}
	narrow := media("(max-width: 76.5rem)")
	if r := rule(narrow, ".camus-bar .camus-head"); strings.Contains(r, "flex: 1;") {
		t.Errorf("below 76.5rem the title keeps its room: %q", r)
	}
	if r := rule(narrow, ".camus-bar .camus-grow"); !strings.Contains(r, "flex: 0 0 100%") {
		t.Errorf("below 76.5rem the buttons take a row of their own: %q", r)
	}
	// the taller bar must not cover the end of the page or the messages
	if r := rule(narrow, "body.camus-editing"); !strings.Contains(r, "padding-bottom: 9rem") {
		t.Errorf("below 76.5rem the page keeps room for two rows: %q", r)
	}
	if r := rule(narrow, ".camus-toast"); !strings.Contains(r, "bottom: 9rem") {
		t.Errorf("below 76.5rem messages appear above the taller bar: %q", r)
	}
	phone := media("(max-width: 40rem)")
	if !strings.Contains(rule(phone, ".camus-bar .camus-long"), "display: none") || !strings.Contains(rule(phone, ".camus-bar .camus-short"), "display: inline") {
		t.Error("on a phone the short labels replace the long ones")
	}
	// the state, the eye and the menu stay in the first row, the buttons share the second
	if r := rule(phone, ".camus-actions"); !strings.Contains(r, "order: 1") || !strings.Contains(r, "flex: 1 0 100%") {
		t.Errorf("on a phone the buttons make the second row: %q", r)
	}
	// beside the chip the names of the others who work on the page were cut to a word
	if r := rule(phone, ".camus-bar .camus-head:has(.camus-people:not([hidden]))"); !strings.Contains(r, "flex-basis: 100%") {
		t.Errorf("on a phone the state has a row of its own while it says who else works on the page: %q", r)
	}
	// a phone shows the page as on a phone already
	if !strings.Contains(rule(phone, ".camus-switch.camus-devices"), "display: none") {
		t.Error("on a phone the devices give way")
	}
}

// In the form editor the columns of a columns element are listed one below the other; side by side they were too narrow
// for their own settings, above all with three or four columns. jsdom lays nothing out, so the rule is pinned here.
func TestTheColumnsAreListedOneBelowTheOtherInTheForm(t *testing.T) {
	data, err := fs.ReadFile(embedded, "web/app.css")
	if err != nil {
		t.Fatal(err)
	}
	rule := regexp.MustCompile(`\.el-columns-editor \{([^}]*)\}`).FindStringSubmatch(string(data))
	if rule == nil || !strings.Contains(rule[1], "grid-template-columns: minmax(0, 1fr)") || strings.Contains(rule[1], "auto-fit") || strings.Contains(rule[1], "repeat(") {
		t.Errorf("one column of columns: %v", rule)
	}
}
