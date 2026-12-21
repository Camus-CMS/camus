package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type historyAnswer struct {
	Path     string
	Live     string
	Working  string
	Versions []struct {
		Release string
		Kind    string
		Version string
		Live    bool
	}
}

// The history of a page lists the releases in which it came, changed or went (newest first) and marks the state that
// is live; a release that leaves the page as it was does not appear. A rollback moves the mark, and the page in the
// working tree is compared with the live one.
func TestHistoryOfAPageAndThePageInARelease(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const page = "sites/demo/news/h.yaml"
	publish := func() string { return publishEverything(t, editorial) }
	history := func() historyAnswer {
		t.Helper()
		var answer historyAnswer
		decodeJSON(t, do(editorial, "GET", "/_camus/api/history/"+page, asEditor), &answer)
		return answer
	}

	env.write(page, "type: page\ntitle: First version\n")
	first := publish()
	env.write(page, "type: page\ntitle: Second version\n")
	second := publish()
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Only A changes\n")
	publish() // leaves the page as it was
	if w := do(editorial, "DELETE", "/_camus/api/resources/"+page, asEditor); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	gone := publish()
	env.write(page, "type: page\ntitle: Third version\n")

	got := history()
	if got.Path != "/"+page || got.Live != gone || got.Working != "added" || len(got.Versions) != 3 {
		t.Fatalf("history: %+v", got)
	}
	for i, want := range []struct {
		release, kind string
		live          bool
	}{{gone, "deleted", true}, {second, "modified", false}, {first, "added", false}} {
		version := got.Versions[i]
		if version.Release != want.release || version.Kind != want.kind || version.Live != want.live {
			t.Errorf("version %d: %+v, want %+v", i, version, want)
		}
	}
	if got.Versions[0].Version != "" || got.Versions[1].Version == "" {
		t.Errorf("a version names its content, unless the page went: %+v", got.Versions)
	}

	// back to the second release: that one is live now, and the page in the working tree differs from it
	if w := do(editorial, "POST", "/_camus/api/releases/"+second+"/activate", `{}`, asEditor); w.Code != 200 {
		t.Fatalf("activate: %d %s", w.Code, w.Body)
	}
	got = history()
	if got.Live != second || got.Working != "modified" || got.Versions[0].Live || !got.Versions[1].Live {
		t.Errorf("after the rollback: %+v", got)
	}

	var doc struct {
		Release, Title, YAML string
		Data                 map[string]any
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/releases/"+second+"/models/"+page, asEditor), &doc)
	if doc.Release != second || doc.Title != "Second version" || doc.YAML != "type: page\ntitle: Second version\n" ||
		doc.Data["title"] != "Second version" {
		t.Errorf("the page in the second release: %+v", doc)
	}
	for target, want := range map[string]int{
		"/_camus/api/releases/" + gone + "/models/" + page:                  404, // the page went in this release
		"/_camus/api/releases/20200101T000000Z-deadbeef/models/" + page:     404,
		"/_camus/api/releases/" + second + "/models/sites/demo/media/x.png": 400, // not a page
		"/_camus/api/history/sites/demo/media/x.png":                        400,
		"/_camus/api/history/elsewhere/x.yaml":                              400, // in no site
	} {
		if w := do(editorial, "GET", target, asEditor); w.Code != want {
			t.Errorf("%s: %d, want %d", target, w.Code, want)
		}
	}
	if w := do(editorial, "GET", "/_camus/api/history/"+page); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}

	// a page that was never published has no versions
	var fresh historyAnswer
	env.write("sites/demo/new.yaml", "type: page\ntitle: New\n")
	w := do(editorial, "GET", "/_camus/api/history/sites/demo/new.yaml", asEditor)
	decodeJSON(t, w, &fresh)
	if fresh.Working != "added" || len(fresh.Versions) != 0 || !strings.Contains(w.Body.String(), `"versions":[]`) {
		t.Errorf("never published: an empty list (never null): %s", w.Body)
	}
}

// A file as a release holds it, whatever it is: text as text, a picture with its type, and nothing in it runs in the
// editorial UI.
func TestAFileAsAReleaseHoldsIt(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const meta, drawing = "sites/demo/news/_meta/_folder.yaml", "sites/demo/media/zeichnung.svg"
	env.write(meta, "title: First version\n")
	env.write(drawing, `<svg xmlns="http://www.w3.org/2000/svg"><circle r="1"/></svg>`)
	first := publishEverything(t, editorial)
	env.write(meta, "title: Second version\n")

	file := func(release, resourcePath string) *httptest.ResponseRecorder {
		return do(editorial, "GET", "/_camus/api/releases/"+release+"/files/"+resourcePath, asEditor)
	}
	w := file(first, meta)
	if w.Code != 200 || w.Body.String() != "title: First version\n" ||
		!strings.HasPrefix(w.Header().Get("Content-Type"), "text/") {
		t.Errorf("the metadata in the release: %d %q %s", w.Code, w.Body, w.Header().Get("Content-Type"))
	}
	w = file(first, drawing)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the drawing in the release: %d %v", w.Code, w.Header())
	}
	for target, want := range map[string]int{
		"/_camus/api/releases/" + first + "/files/sites/demo/news/missing.yaml": 404,
		"/_camus/api/releases/20200101T000000Z-deadbeef/files/" + meta:          404,
	} {
		if w := do(editorial, "GET", target, asEditor); w.Code != want {
			t.Errorf("%s: %d, want %d", target, w.Code, want)
		}
	}
	if w := do(editorial, "GET", "/_camus/api/releases/"+first+"/files/"+meta); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}
}

// publishEverything publishes the working tree and returns the ID of the release.
func publishEverything(t *testing.T, editorial http.Handler) string {
	t.Helper()
	var release struct{ ID string }
	w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin)
	if w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	decodeJSON(t, w, &release)
	return release.ID
}

// The preview of a release shows a page as that release holds it, without direct editing, and every link of the page
// stays under the same prefix (theme files, media and pages of the same release). A query cannot switch to another
// release.
func TestPreviewOfAPageAsAReleaseHoldsIt(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	env.write("sites/demo/news/h.yaml", "type: page\ntitle: First version\n")
	first := publishEverything(t, editorial)
	env.write("sites/demo/news/h.yaml", "type: page\ntitle: Second version\n")
	second := publishEverything(t, editorial)
	env.write("sites/demo/news/h.yaml", "type: page\ntitle: Third version\n")

	base := "/_camus/preview-release/" + first + "/demo"
	shows := func(target, want string) string {
		t.Helper()
		w := do(editorial, "GET", target, asEditor)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, want) {
			t.Errorf("%s: %d, want %q in %s", target, w.Code, want, body)
		}
		return body
	}
	body := shows(base+"/news/h", "First version")
	if strings.Contains(body, "Second version") || strings.Contains(body, "Third version") {
		t.Errorf("the first release shows its own state: %s", body)
	}
	if !strings.Contains(body, `"`+base+`/`) {
		t.Errorf("the links of the page stay in the preview of the release: %s", body)
	}
	if strings.Contains(body, "data-camus-field") || strings.Contains(body, "inline.js") {
		t.Errorf("an old state is not editable: %s", body)
	}
	shows("/_camus/preview-release/"+second+"/demo/news/h", "Second version")
	shows(base+"/news/h?release="+second, "First version")
	shows("/_camus/preview/demo/news/h", "Third version") // the working tree

	for target, want := range map[string]int{
		"/_camus/preview-release/20200101T000000Z-deadbeef/demo/news/h": 404,
		"/_camus/preview-release/" + first + "/missing/news/h":          404, // no such site in that release
		base + "/missing": 404,
	} {
		if w := do(editorial, "GET", target, asEditor); w.Code != want {
			t.Errorf("%s: %d, want %d", target, w.Code, want)
		}
	}
	if w := do(editorial, "GET", base+"/news/h"); w.Code != 401 {
		t.Errorf("the preview needs the editor role: %d", w.Code)
	}
	if w := do(env.handler("live"), "GET", base+"/news/h"); w.Code != 404 {
		t.Errorf("live has no preview: %d", w.Code)
	}
}
