package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func browser(r *http.Request) { r.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8") }

// A browser that asks for an address the site does not have gets the site's not-found page in its theme, with the
// status 404: the site's own _404.yaml, or else the built-in one. Anything else that is missing (a script asking with
// curl, a .json, a theme file, an image) stays a plain 404.
func TestABrowserGetsTheNotFoundPageOfTheSite(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.test\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })

	// the built-in page, in the layout of the theme, for whatever kind of missing address
	for _, address := range []string{"/missing", "/news/missing", "/_shared/x", "/news/a?view=missing", "/media/missing.png"} {
		w := do(live, "GET", address, browser)
		body := w.Body.String()
		if w.Code != http.StatusNotFound || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") ||
			!strings.Contains(body, "<title>Page not found · demo</title>") || !strings.Contains(body, `<a href="/">To the home page</a>`) {
			t.Errorf("%s: %d %v\n%s", address, w.Code, w.Header(), body)
		}
		if strings.Contains(body, "canonical") {
			t.Errorf("%s: the not-found page has no address of its own:\n%s", address, body)
		}
	}
	if w := do(live, "HEAD", "/missing", browser); w.Code != http.StatusNotFound || w.Body.Len() != 0 {
		t.Errorf("HEAD: %d %q", w.Code, w.Body)
	}
	for name, request := range map[string]func() int{
		"no browser":  func() int { return codeAndPlain(t, do(live, "GET", "/missing")) },
		"a view":      func() int { return codeAndPlain(t, do(live, "GET", "/missing.json", browser)) },
		"theme file":  func() int { return codeAndPlain(t, do(live, "GET", "/assets/missing.css", browser)) },
		"not allowed": func() int { return do(live, "POST", "/missing", browser).Code },
	} {
		if code := request(); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d", name, code)
		}
	}

	// the site's own, published like every page; a not-found page that is no page leaves the plain 404
	env.write("sites/demo/_404.yaml", "type: page\ntitle: Nothing here\nfields:\n  body: \"Look in the [archive](ref:/news/a).\"\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the own page", func() bool {
		return strings.Contains(do(live, "GET", "/missing", browser).Body.String(), "Nothing here")
	})
	if w := do(live, "GET", "/missing", browser); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), `<a href="/news/a">archive</a>`) {
		t.Errorf("the own page: %d\n%s", w.Code, w.Body)
	}
	if w := do(live, "GET", "/_404", browser); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "Nothing here") {
		t.Errorf("_404.yaml has no address of its own, it is only the answer: %d", w.Code)
	}
	env.write("sites/demo/_404.yaml", "type: redirect\ntitle: Gone\nfields:\n  target: ref:/\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the redirect", func() bool {
		return !strings.Contains(do(live, "GET", "/missing", browser).Body.String(), "Nothing here")
	})
	if w := do(live, "GET", "/missing", browser); w.Code != http.StatusNotFound || codeAndPlain(t, w) != http.StatusNotFound {
		t.Errorf("a redirect is no not-found page: %d %v %q", w.Code, w.Header(), w.Body)
	}
}

// codeAndPlain is the status of a plain 404 (the text of http.Error); a page instead is an error.
func codeAndPlain(t *testing.T, w *httptest.ResponseRecorder) int {
	t.Helper()
	if contentType := w.Header().Get("Content-Type"); strings.HasPrefix(contentType, "text/html") {
		t.Errorf("want plain text, got %s", contentType)
	}
	return w.Code
}

// On the editorial server the editor sees their draft of the not-found page, in the preview of the form editor as at
// any address that is missing.
func TestTheEditorSeesTheDraftOfTheNotFoundPage(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/_404.yaml", "type: page\ntitle: Not here\n")
	editorial := env.handler("editorial")
	var doc struct{ Version string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/_404.yaml?draft=1", asEditor), &doc)
	if code, res := putDraft(t, editorial, "/sites/demo/_404.yaml", map[string]any{"version": doc.Version, "data": map[string]any{"type": "page", "title": "In the draft"}}); code != 200 {
		t.Fatalf("draft: %d %v", code, res)
	}
	preview := do(editorial, "GET", "/_camus/preview/demo/_404?camus-view=plain&camus-draft=on", asEditor, browser)
	if preview.Code != http.StatusNotFound || !strings.Contains(preview.Body.String(), "In the draft") {
		t.Errorf("the preview shows the draft: %d\n%s", preview.Code, preview.Body)
	}
	if w := do(editorial, "GET", "/missing", asEditor, browser); !strings.Contains(w.Body.String(), "In the draft") {
		t.Errorf("the real view too: %d\n%s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/missing", asBen, browser); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "Not here") {
		t.Errorf("another editor sees the saved page: %d\n%s", w.Code, w.Body)
	}

	// the editor starts the site's own page from the built-in one the API names
	var sites []struct {
		Name         string
		NotFoundPage map[string]any `json:"not_found_page"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites", asEditor), &sites)
	builtIn, _ := json.Marshal(sites[0].NotFoundPage)
	if !strings.Contains(string(builtIn), `"title":"Page not found"`) || !strings.Contains(string(builtIn), "ref:/") {
		t.Errorf("the built-in page: %s", builtIn)
	}
}
