package server_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// The library (docs/DAM.md, 4.2.1): files every site can use, referenced as lib:/…, delivered under /lib/… of every
// site, and kept whole across the sites by the link check, the protection against deletion, the uses and moving.

// librarySite is the demo of relocationSite with a picture and a PDF in the library, used by a page of the demo site
// (a field, a link in running text) and by the blog.
func librarySite(t *testing.T) *env {
	t.Helper()
	env := relocationSite(t)
	picture := env.read("sites/demo/news/img/pic.png")
	env.write("library/media/logo.png", picture)
	env.write("library/media/_meta/logo.png.yaml", "alt: The logo of the club\ncredit: \"Graphic: Anna Berg\"\n")
	env.write("library/media/bylaws.pdf", "%PDF-1.4\n")
	env.write("library/media/free.png", picture)
	env.write("sites/demo/club.yaml", `type: page
title: Club
fields:
  image: lib:/media/logo.png
  body: The [bylaws](lib:/media/bylaws.pdf) apply to everyone.
`)
	env.write("sites/blog/partner.yaml", "type: page\ntitle: Partner\nfields:\n  elements:\n    - {type: image, image: \"lib:/media/logo.png\"}\n")
	return env
}

func TestTheLibraryServesEverySite(t *testing.T) {
	env := librarySite(t)
	editorial := env.handler("editorial")

	// In the preview of a site: the address under /lib/, the description and the credit of the library's file.
	body := do(editorial, "GET", "/_camus/preview/demo/club", asEditor).Body.String()
	for _, part := range []string{
		`src="/_camus/preview/demo/lib/media/logo.png"`,
		`alt="The logo of the club"`,
		`<p class="credit">Graphic: Anna Berg</p>`,
		`<a href="/_camus/preview/demo/lib/media/bylaws.pdf"`,
	} {
		if !strings.Contains(body, part) {
			t.Errorf("missing %s in\n%s", part, body)
		}
	}
	if w := do(editorial, "GET", "/_camus/preview/library/media/logo.png", asEditor); w.Code != 200 {
		t.Errorf("the editorial UI previews the files of the library: %d", w.Code)
	}

	release := publish(t, editorial, "Library")
	live := env.handler("live")
	eventually(t, "live serves the release", func() bool {
		return do(live, "GET", "/").Header().Get("X-Camus-Release") == release
	})
	for _, h := range []string{"demo.test", "blog.test"} {
		if w := do(live, "GET", "/lib/media/logo.png", host(h)); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
			t.Errorf("%s delivers the file of the library: %d %q", h, w.Code, w.Header().Get("Content-Type"))
		}
	}
	for _, address := range []string{"/lib/media/_meta/logo.png.yaml", "/lib/media/_meta/logo.png", "/lib/media/missing.png", "/lib/../sites/demo/club.yaml"} {
		if w := do(live, "GET", address); w.Code == 200 {
			t.Errorf("%s: %d %s", address, w.Code, w.Body)
		}
	}
	if w := do(live, "GET", "/club"); !strings.Contains(w.Body.String(), `src="/lib/media/logo.png?v=`) ||
		!strings.Contains(w.Body.String(), `<a href="/lib/media/bylaws.pdf?v=`) {
		t.Errorf("live page: %s", w.Body)
	}
}

func TestTheLibraryKeepsItsReferencesWhole(t *testing.T) {
	env := librarySite(t)
	editorial := env.handler("editorial")

	// What the UI learns about it; no site can take its name.
	info := jsonBody(t, do(editorial, "GET", "/_camus/api/library", asEditor))
	if info["name"] != "library" || info["root"] != "/library" || len(list(info["file_meta"])) == 0 {
		t.Errorf("library info: %v", info)
	}
	if w := do(editorial, "POST", "/_camus/api/site-store", `{"name":"library"}`, asAdmin); w.Code != 400 || !strings.Contains(w.Body.String(), "reserved for the library") {
		t.Errorf("a site called library: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/sites/library/theme", asEditor); w.Code != 404 {
		t.Errorf("the library has no theme: %d", w.Code)
	}

	// Where its files are used: on the pages of every site.
	var items []map[string]any
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/library/media", asEditor), &items)
	byPath := map[string]map[string]any{}
	for _, item := range items {
		byPath[item["path"].(string)] = item
	}
	if got := byPath["/media/logo.png"]["used_by"]; !reflect.DeepEqual(got, []any{"/sites/blog/partner.yaml", "/sites/demo/club.yaml"}) {
		t.Errorf("used by: %v", got)
	}
	if !reflect.DeepEqual(byPath["/media/bylaws.pdf"]["used_by"], []any{"/sites/demo/club.yaml"}) || len(list(byPath["/media/free.png"]["used_by"])) != 0 {
		t.Errorf("uses: %v", byPath)
	}
	if byPath["/media/logo.png"]["undescribed"] == true || len(items) != 3 {
		t.Errorf("described in the library: %v", items)
	}

	// Uploaded into the library, with what the file says; its metadata are read and written like those of a site.
	if w := do(editorial, "PUT", "/_camus/api/sites/library/media/media/new.jpg", string(jpegWithXMP(t, damXMP)), asEditor); w.Code != 201 || !fileExists(env, "library/media/new.jpg") || !strings.Contains(env.read("library/media/_meta/new.jpg.yaml"), "Five musicians") {
		t.Errorf("upload: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "PUT", "/_camus/api/sites/library/meta/media/free.png", `{"meta":{"alt":"Free"},"version":""}`, asEditor)
	if w.Code != 200 || env.read("library/media/_meta/free.png.yaml") != "alt: Free\n" {
		t.Errorf("metadata: %d %s", w.Code, w.Body)
	}

	// A reference to nothing in the library is a broken link, and a file of it in use cannot be deleted.
	env.write("sites/blog/broken.yaml", "type: page\ntitle: Broken\nfields:\n  image: lib:/media/missing.png\n")
	if report := jsonBody(t, do(editorial, "GET", "/_camus/api/linkcheck", asEditor)); !strings.Contains(fmtJSON(report["broken"]), `"ref":"lib:/media/missing.png"`) {
		t.Errorf("link check: %v", report)
	}
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/blog/broken.yaml", asEditor); w.Code != 200 {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := do(editorial, "DELETE", "/_camus/api/resources/library/media/logo.png", asEditor); w.Code != 409 || !strings.Contains(w.Body.String(), "/sites/blog/partner.yaml") {
		t.Errorf("a file in use: %d %s", w.Code, w.Body)
	}

	// Moved inside the library, the references of every site follow (with its metadata).
	code, plan := moveFiles(t, editorial, `{"source":"/library/media/logo.png","target":"/library/media/brand/logo.png"}`)
	if code != 200 || !fileExists(env, "library/media/brand/_meta/logo.png.yaml") {
		t.Fatalf("move: %d %v", code, plan)
	}
	if !strings.Contains(env.read("sites/demo/club.yaml"), "image: lib:/media/brand/logo.png") || !strings.Contains(env.read("sites/blog/partner.yaml"), `image: "lib:/media/brand/logo.png"`) {
		t.Errorf("rewritten: %s\n%s", env.read("sites/demo/club.yaml"), env.read("sites/blog/partner.yaml"))
	}
	linksAreFine(t, env, editorial)
	// A move between a site and the library is none (copying is).
	if code, plan := moveFiles(t, editorial, `{"source":"/library/media/free.png","target":"/sites/demo/media/free.png"}`); code != 400 {
		t.Errorf("move out of the library: %d %v", code, plan)
	}
	if code, plan := copyFiles(t, editorial, `{"source":"/sites/demo/news/img/pic.png","target":"/library/media/pic.png"}`); code != 200 || !fileExists(env, "library/media/pic.png") {
		t.Errorf("copy into the library: %d %v", code, plan)
	}

	// The changes of the library are a group of their own, published by its paths.
	changes := jsonBody(t, do(editorial, "GET", "/_camus/api/changes", asEditor))
	found := false
	for _, g := range list(changes["groups"]) {
		group := g.(map[string]any)
		if group["scope"] == "library" {
			found = fmtJSON(group["publish"]) == `{"paths":["/library/media"]}` && group["label"] == "library"
		}
	}
	if !found {
		t.Errorf("no group of the library: %v", fmtJSON(changes["groups"]))
	}
}

func fmtJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
