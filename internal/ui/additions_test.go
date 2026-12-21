package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/camus-cms/camus/internal/authz"
)

// the part a program adds to the UI in these tests
func init() {
	Register(Addition{
		Name: "notes",
		Files: fstest.MapFS{
			"notes.js":  {Data: []byte("window.Camus.addView({ id: 'notes' });\n")},
			"notes.css": {Data: []byte(".notes { color: red; }\n")},
		},
		Scripts: []string{"notes.js"},
		Styles:  []string{"notes.css"},
	})
}

// A program adds a part to the UI: its files are served under its name, and index.html loads its scripts after those
// of Core and before app.js, its style sheets after app.css.
func TestAProgramAddsAPartToTheUI(t *testing.T) {
	handler := Handler(&authz.Policy{DevUser: "dev", DevRoles: []string{"editor"}}, nil)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	index := get("/_camus/ui/").Body.String()
	script := strings.Index(index, `<script src="notes/notes.js" defer></script>`)
	if script < 0 || script < strings.Index(index, `<script src="js/view-sites.js"`) ||
		script > strings.Index(index, `<script src="js/app.js"`) {
		t.Errorf("the script of the addition is not between Core's views and app.js:\n%s", index)
	}
	if style := strings.Index(index, `<link rel="stylesheet" href="notes/notes.css" />`); style <
		strings.Index(index, `href="app.css"`) {
		t.Errorf("the style sheet of the addition is not after app.css:\n%s", index)
	}
	w := get("/_camus/ui/notes/notes.js")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "addView") ||
		!strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") ||
		w.Header().Get("Content-Security-Policy") != csp {
		t.Errorf("the script: %d %q %v", w.Code, w.Body, w.Header())
	}
	if w := get("/_camus/ui/notes/other.js"); w.Code != http.StatusNotFound {
		t.Errorf("a file the addition does not have: %d", w.Code)
	}
	for _, name := range []string{"js", "notes", "", "a/b"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Register with the name %q did not panic", name)
				}
			}()
			Register(Addition{Name: name, Files: fstest.MapFS{}})
		}()
	}
}
