package server_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// relocationSite builds a small site in which pages point at each other in every way a real site does: explicit
// references (in lists, in running text, in an image field), and plain path values such as "source: /news".
func relocationSite(t *testing.T) *env {
	t.Helper()
	env := newEnv(t)
	env.write("sites/demo/index.yaml", "type: page\ntitle: Start   # the home page\nfields:\n  source: /news\n  related: [\"ref:/news/a\"]\n  hero: ref:/news/img/pic.png\n")
	env.write("sites/demo/news/index.yaml", "type: page\ntitle: News\n")
	env.write("sites/demo/news/a.yaml", "type: article\n# keep this comment\ntitle: Article A\nfields:\n  teaser: Teaser A\n  related: [\"ref:/news/b\"]\n")
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\nfields:\n  teaser: See ref:/news/a and ref:/news.\n  image: ref:/news/img/pic.png\n")
	env.write("sites/demo/about.yaml", "type: page\ntitle: About\nfields:\n  next: ref:/news/b\n")
	var picture bytes.Buffer
	canvas := image.NewRGBA(image.Rect(0, 0, 2, 2))
	canvas.Set(0, 0, color.RGBA{R: 200, A: 255})
	_ = png.Encode(&picture, canvas)
	env.write("sites/demo/news/img/pic.png", picture.String())
	return env
}

// move and copy call the endpoints as an editor.
func moveFiles(t *testing.T, h http.Handler, body string) (int, map[string]any) {
	t.Helper()
	w := do(h, "POST", "/_camus/api/files/move", body, asEditor)
	return w.Code, jsonBody(t, w)
}

func copyFiles(t *testing.T, h http.Handler, body string) (int, map[string]any) {
	t.Helper()
	w := do(h, "POST", "/_camus/api/files/copy", body, asEditor)
	return w.Code, jsonBody(t, w)
}

func fileExists(e *env, rel string) bool {
	_, err := os.Stat(filepath.Join(e.content, rel))
	return err == nil
}

// linksAreFine asserts that the working tree can be published: no broken link, no invalid page.
func linksAreFine(t *testing.T, _ *env, h http.Handler) {
	t.Helper()
	w := do(h, "GET", "/_camus/api/linkcheck", asEditor)
	report := jsonBody(t, w)
	if w.Code != 200 || len(list(report["broken"])) != 0 || len(list(report["invalid"])) != 0 {
		t.Fatalf("the link check must pass after the operation: %d %s", w.Code, w.Body)
	}
}

func list(v any) []any { l, _ := v.([]any); return l }

func TestDuplicateAPageKeepsTheOriginalAndTheFormatting(t *testing.T) {
	env := relocationSite(t)
	editorial := env.handler("editorial")
	body := `{"source":"/sites/demo/news/a.yaml","target":"/sites/demo/news/a-copy.yaml","new_title":"Article A (copy)"`

	// A dry run changes nothing and says what would happen.
	code, plan := copyFiles(t, editorial, body+`,"dry_run":true}`)
	if code != 200 || plan["dry_run"] != true || plan["done"] != false || fileExists(env, "sites/demo/news/a-copy.yaml") {
		t.Fatalf("dry run: %d %v", code, plan)
	}
	if files := list(plan["files"]); len(files) != 1 || files[0].(map[string]any)["to"] != "/sites/demo/news/a-copy.yaml" || files[0].(map[string]any)["kind"] != "page" {
		t.Errorf("files: %v", plan["files"])
	}

	code, plan = copyFiles(t, editorial, body+`}`)
	if code != 200 || plan["done"] != true {
		t.Fatalf("copy: %d %v", code, plan)
	}
	copied, original := env.read("sites/demo/news/a-copy.yaml"), env.read("sites/demo/news/a.yaml")
	if !strings.Contains(copied, "# keep this comment") || !strings.Contains(copied, "Article A (copy)") || strings.Contains(copied, "title: Article A\n") {
		t.Errorf("the copy has its own title and keeps everything else, comments included:\n%s", copied)
	}
	if !strings.Contains(original, "title: Article A\n") || !strings.Contains(original, "ref:/news/b") {
		t.Errorf("the original is untouched:\n%s", original)
	}
	// References to the original keep pointing at it (a copy is a new page, not a replacement).
	if !strings.Contains(env.read("sites/demo/index.yaml"), "ref:/news/a\"") {
		t.Error("other pages still point at the original")
	}
	linksAreFine(t, env, editorial)

	// Copying again collides: nothing is overwritten.
	code, plan = copyFiles(t, editorial, body+`}`)
	if code != 409 || len(list(plan["conflicts"])) != 1 || !strings.Contains(list(plan["conflicts"])[0].(string), "already exists") {
		t.Errorf("second copy: %d %v", code, plan)
	}
}

func TestRenameAPageUpdatesEveryReference(t *testing.T) {
	env := relocationSite(t)
	editorial := env.handler("editorial")
	move := `{"source":"/sites/demo/news/a.yaml","target":"/sites/demo/news/alpha.yaml"`

	code, plan := moveFiles(t, editorial, move+`,"dry_run":true}`)
	rewrites := list(plan["rewrites"])
	if code != 200 || len(rewrites) != 2 || fileExists(env, "sites/demo/news/alpha.yaml") {
		t.Fatalf("dry run lists the pages that will be updated and writes nothing: %d %v", code, plan)
	}
	changed := map[string]bool{}
	for _, rewrite := range rewrites {
		changed[rewrite.(map[string]any)["path"].(string)] = true
	}
	if !changed["/sites/demo/index.yaml"] || !changed["/sites/demo/news/b.yaml"] || changed["/sites/demo/about.yaml"] {
		t.Errorf("exactly the pages that point at news/a: %v", changed)
	}

	if code, plan = moveFiles(t, editorial, move+`}`); code != 200 || plan["done"] != true {
		t.Fatalf("move: %d %v", code, plan)
	}
	if fileExists(env, "sites/demo/news/a.yaml") || !fileExists(env, "sites/demo/news/alpha.yaml") {
		t.Error("the page moved")
	}
	index, b, alpha := env.read("sites/demo/index.yaml"), env.read("sites/demo/news/b.yaml"), env.read("sites/demo/news/alpha.yaml")
	if !strings.Contains(index, `related: ["ref:/news/alpha"]`) || !strings.Contains(index, "# the home page") || !strings.Contains(index, "source: /news\n") {
		t.Errorf("the home page now points at the new address, keeps its comment, and its unrelated path value:\n%s", index)
	}
	if !strings.Contains(b, "See ref:/news/alpha and ref:/news.") {
		t.Errorf("running text is updated, the sentence's dot stays:\n%s", b)
	}
	if !strings.Contains(alpha, "# keep this comment") {
		t.Errorf("the moved page is unchanged:\n%s", alpha)
	}
	linksAreFine(t, env, editorial)

	// The site can be published and the page is served at its new address.
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "the new address is live", func() bool { return do(live, "GET", "/news/alpha").Code == 200 })
	if w := do(live, "GET", "/news/a"); w.Code != 404 {
		t.Errorf("the old address is gone: %d", w.Code)
	}
}

func TestMoveWithoutUpdatingReferencesWarnsAndTheLinkCheckAgrees(t *testing.T) {
	env := relocationSite(t)
	editorial := env.handler("editorial")
	code, plan := moveFiles(t, editorial, `{"source":"/sites/demo/news/a.yaml","target":"/sites/demo/news/alpha.yaml","update_references":false}`)
	if code != 200 || plan["done"] != true || len(list(plan["rewrites"])) != 0 {
		t.Fatalf("%d %v", code, plan)
	}
	warnings := list(plan["warnings"])
	if len(warnings) != 1 || !strings.Contains(warnings[0].(string), "2 page(s) will still point at the old address") {
		t.Errorf("the editor is told what will break: %v", warnings)
	}
	if !strings.Contains(env.read("sites/demo/index.yaml"), "ref:/news/a\"") {
		t.Error("nothing was rewritten")
	}
	w := do(editorial, "GET", "/_camus/api/linkcheck", asEditor)
	if len(list(jsonBody(t, w)["broken"])) != 2 {
		t.Error("the link check now reports the broken references (publishing is blocked until they are fixed)")
	}
}

func TestMoveCanLeaveARedirect(t *testing.T) {
	env := relocationSite(t)
	editorial := env.handler("editorial")
	code, plan := moveFiles(t, editorial, `{"source":"/sites/demo/news/a.yaml","target":"/sites/demo/archive/a.yaml","leave_redirect":true}`)
	if code != 200 || plan["redirect"] != "/sites/demo/news/a.yaml" {
		t.Fatalf("%d %v", code, plan)
	}
	redirect := env.read("sites/demo/news/a.yaml")
	if !strings.Contains(redirect, "type: redirect") || !strings.Contains(redirect, `target: "ref:/archive/a"`) || !strings.Contains(redirect, "status: 301") {
		t.Errorf("the old address holds a permanent redirect:\n%s", redirect)
	}
	linksAreFine(t, env, editorial)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "redirect is live", func() bool { return do(live, "GET", "/news/a").Code == 301 })
	if w := do(live, "GET", "/news/a"); w.Header().Get("Location") != "/archive/a" {
		t.Errorf("old bookmarks keep working: %q", w.Header().Get("Location"))
	}
	if w := do(live, "GET", "/archive/a"); w.Code != 200 {
		t.Errorf("new address: %d", w.Code)
	}
	// A folder without an index page has no address to lead to.
	_, plan = moveFiles(t, editorial, `{"source":"/sites/demo/news/img","target":"/sites/demo/pictures","leave_redirect":true,"dry_run":true}`)
	if plan["redirect"] != nil && plan["redirect"] != "" || !strings.Contains(strings.Join(toStrings(plan["warnings"]), "|"), "needs its index page") {
		t.Errorf("a folder without an index page gets no redirect and a warning: %v", plan)
	}
}

// A folder that moves leaves, where asked, a redirect at its old address, beside where it was, that sends every
// address below it on as well, to the same place below its new address; an undo takes it away again.
func TestMovingAFolderCanLeaveARedirectForEverythingBelowIt(t *testing.T) {
	env := relocationSite(t)
	editorial := env.handler("editorial")
	code, plan := moveFiles(t, editorial, `{"source":"/sites/demo/news","target":"/sites/demo/journal","leave_redirect":true}`)
	if code != 200 || plan["redirect"] != "/sites/demo/news.yaml" {
		t.Fatalf("%d %v", code, plan)
	}
	redirect := env.read("sites/demo/news.yaml")
	for _, want := range []string{"type: redirect", `target: "ref:/journal"`, "status: 301", "below: true"} {
		if !strings.Contains(redirect, want) {
			t.Errorf("the old address of the folder holds %q:\n%s", want, redirect)
		}
	}
	linksAreFine(t, env, editorial)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "the redirect is live", func() bool { return do(live, "GET", "/news/a").Code == 301 })
	for address, want := range map[string]string{"/news": "/journal", "/news/a": "/journal/a", "/news/b": "/journal/b"} {
		if w := do(live, "GET", address); w.Code != 301 || w.Header().Get("Location") != want {
			t.Errorf("%s: %d %q, want %q", address, w.Code, w.Header().Get("Location"), want)
		}
	}
	if w := do(live, "GET", "/journal/a"); w.Code != 200 {
		t.Errorf("the new address: %d", w.Code)
	}
	// a page at the address of the folder already: no redirect
	env.write("sites/demo/about/index.yaml", "type: page\ntitle: About us\n")
	_, plan = moveFiles(t, editorial, `{"source":"/sites/demo/about","target":"/sites/demo/us","leave_redirect":true,"dry_run":true}`)
	if plan["redirect"] != nil && plan["redirect"] != "" ||
		!strings.Contains(strings.Join(toStrings(plan["warnings"]), "|"), "lies at the address") {
		t.Errorf("a page at the address of the folder: %v", plan)
	}
}

// A redirect Camus makes has its title in the language of the pages at its address, in which the editors read it among
// theirs: the one a page or a folder leaves where it was, and the one for an address visitors asked for in vain.
func TestTheTitleOfARedirectIsInTheLanguageOfItsPages(t *testing.T) {
	env := relocationSite(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [en, de]\n")
	env.write("sites/demo/de/index.yaml", "type: page\ntitle: Startseite\n")
	env.write("sites/demo/de/anmeldung.yaml", "type: page\ntitle: Anmeldung\n")
	env.write("sites/demo/de/aktuelles/index.yaml", "type: page\ntitle: Aktuelles\n")
	editorial := env.handler("editorial")
	for _, move := range []string{
		`{"source":"/sites/demo/about.yaml","target":"/sites/demo/us.yaml","leave_redirect":true}`,
		`{"source":"/sites/demo/de/anmeldung.yaml","target":"/sites/demo/de/tickets.yaml","leave_redirect":true}`,
		`{"source":"/sites/demo/de/aktuelles","target":"/sites/demo/de/neues","leave_redirect":true}`,
	} {
		if code, plan := moveFiles(t, editorial, move); code != 200 {
			t.Fatalf("%s: %d %v", move, code, plan)
		}
	}
	for _, redirect := range []string{
		`{"address":"/old-news","target":"/news"}`, `{"address":"/de/alt","target":"/de/neues"}`,
		`{"address":"/de/angebot","status":410}`,
	} {
		if w := do(editorial, "POST", "/_camus/api/sites/demo/redirects", redirect, asEditor); w.Code != 201 {
			t.Fatalf("%s: %d %s", redirect, w.Code, w.Body)
		}
	}
	for file, title := range map[string]string{
		"about.yaml":        "Moved from /about",
		"de/anmeldung.yaml": "Verschoben von /de/anmeldung",
		"de/aktuelles.yaml": "Verschoben von /de/aktuelles",
		"old-news.yaml":     "Redirect from /old-news",
		"de/alt.yaml":       "Weiterleitung von /de/alt",
		"de/angebot.yaml":   "Entfernt: /de/angebot",
	} {
		if page := env.read("sites/demo/" + file); !strings.Contains(page, `title: "`+title+"\"\n") {
			t.Errorf("the redirect %s has the title %q:\n%s", file, title, page)
		}
	}
	linksAreFine(t, env, editorial)
}

func toStrings(v any) []string {
	var out []string
	for _, item := range list(v) {
		out = append(out, item.(string))
	}
	return out
}

func TestRenameAFolder(t *testing.T) {
	env := relocationSite(t)
	editorial := env.handler("editorial")
	code, plan := moveFiles(t, editorial, `{"source":"/sites/demo/news","target":"/sites/demo/articles","dry_run":true}`)
	if code != 200 || plan["folder"] != true || plan["total_files"] != float64(4) {
		t.Fatalf("dry run: %d %v", code, plan)
	}
	if code, plan = moveFiles(t, editorial, `{"source":"/sites/demo/news","target":"/sites/demo/articles"}`); code != 200 || plan["done"] != true {
		t.Fatalf("move: %d %v", code, plan)
	}
	if fileExists(env, "sites/demo/news") {
		t.Error("the old folder is gone, not left behind empty")
	}
	for _, moved := range []string{"index.yaml", "a.yaml", "b.yaml", "img/pic.png"} {
		if !fileExists(env, "sites/demo/articles/"+moved) {
			t.Errorf("articles/%s is missing", moved)
		}
	}
	// The pages inside point at each other's new addresses; outside pages follow, including the plain path value.
	if a := env.read("sites/demo/articles/a.yaml"); !strings.Contains(a, `related: ["ref:/articles/b"]`) {
		t.Errorf("references between the moved pages:\n%s", a)
	}
	if b := env.read("sites/demo/articles/b.yaml"); !strings.Contains(b, "See ref:/articles/a and ref:/articles.") || !strings.Contains(b, "image: ref:/articles/img/pic.png") {
		t.Errorf("running text and image:\n%s", b)
	}
	index := env.read("sites/demo/index.yaml")
	if !strings.Contains(index, "source: /articles\n") || !strings.Contains(index, `related: ["ref:/articles/a"]`) || !strings.Contains(index, "hero: ref:/articles/img/pic.png") {
		t.Errorf("the home page, including the path value that the link check cannot see:\n%s", index)
	}
	if !strings.Contains(env.read("sites/demo/about.yaml"), "next: ref:/articles/b") {
		t.Error("about")
	}
	linksAreFine(t, env, editorial)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live", func() bool { return do(live, "GET", "/articles/a").Code == 200 })
	if w := do(live, "GET", "/"); !strings.Contains(w.Body.String(), "/articles/a") {
		t.Errorf("the list on the home page still finds its pages (source: /articles): %s", w.Body)
	}
}

func TestCopyAFolderPointsTheCopiedPagesAtEachOther(t *testing.T) {
	env := relocationSite(t)
	editorial := env.handler("editorial")
	if code, plan := copyFiles(t, editorial, `{"source":"/sites/demo/news","target":"/sites/demo/news-copy"}`); code != 200 || plan["done"] != true {
		t.Fatalf("%d %v", code, plan)
	}
	// The copies are self-contained: they point at each other ...
	if a := env.read("sites/demo/news-copy/a.yaml"); !strings.Contains(a, `ref:/news-copy/b`) || strings.Contains(a, "ref:/news/b") {
		t.Errorf("retargeted inside the copy:\n%s", a)
	}
	// ... while the originals and everyone else are untouched.
	if !strings.Contains(env.read("sites/demo/news/a.yaml"), "ref:/news/b") || !strings.Contains(env.read("sites/demo/index.yaml"), "source: /news\n") {
		t.Error("originals untouched")
	}
	linksAreFine(t, env, editorial)

	// Turned off, the copy keeps pointing at the originals.
	code, _ := copyFiles(t, editorial, `{"source":"/sites/demo/news","target":"/sites/demo/news-literal","retarget_inside_copy":false}`)
	if code != 200 || !strings.Contains(env.read("sites/demo/news-literal/a.yaml"), "ref:/news/b") {
		t.Errorf("retarget_inside_copy=false: %d", code)
	}
}

func TestMoveAMediaFile(t *testing.T) {
	env := relocationSite(t)
	editorial := env.handler("editorial")
	code, plan := moveFiles(t, editorial, `{"source":"/sites/demo/news/img/pic.png","target":"/sites/demo/media/picture.png"}`)
	if code != 200 || plan["done"] != true || len(list(plan["rewrites"])) != 2 {
		t.Fatalf("%d %v", code, plan)
	}
	if !strings.Contains(env.read("sites/demo/news/b.yaml"), "image: ref:/media/picture.png") || !strings.Contains(env.read("sites/demo/index.yaml"), "hero: ref:/media/picture.png") {
		t.Error("the pages that show the picture follow it")
	}
	if fileExists(env, "sites/demo/news/img") {
		t.Error("the empty folder img is cleaned up")
	}
	linksAreFine(t, env, editorial)
}

// The captions of a video go with it, named after it: moved, the video leaves none behind; copied, the copy has its
// own. The captions of another video whose name begins the same stay where they are.
func TestAVideoTakesItsCaptionsAlong(t *testing.T) {
	env := relocationSite(t)
	captions := "WEBVTT\n\n00:00.000 --> 00:02.000\nHello\n"
	env.write("sites/demo/media/talk.mp4", "\x00\x00\x00\x18ftypmp42")
	env.write("sites/demo/media/talk.en.vtt", captions)
	env.write("sites/demo/media/talk.vtt", captions)
	env.write("sites/demo/media/talks.en.vtt", captions)
	editorial := env.handler("editorial")
	code, plan := moveFiles(t, editorial, `{"source":"/sites/demo/media/talk.mp4","target":"/sites/demo/media/video/opening.mp4"}`)
	if code != 200 || plan["done"] != true {
		t.Fatalf("%d %v", code, plan)
	}
	for _, moved := range []string{"video/opening.mp4", "video/opening.en.vtt", "video/opening.vtt", "talks.en.vtt"} {
		if !fileExists(env, "sites/demo/media/"+moved) {
			t.Errorf("%s is missing after the move", moved)
		}
	}
	for _, gone := range []string{"talk.mp4", "talk.en.vtt", "talk.vtt"} {
		if fileExists(env, "sites/demo/media/"+gone) {
			t.Errorf("%s stayed behind", gone)
		}
	}
	code, plan = copyFiles(t, editorial, `{"source":"/sites/demo/media/video/opening.mp4","target":"/sites/demo/media/copy.mp4"}`)
	if code != 200 || plan["done"] != true || !fileExists(env, "sites/demo/media/copy.en.vtt") ||
		!fileExists(env, "sites/demo/media/video/opening.en.vtt") {
		t.Errorf("the copy has captions of its own: %d %v", code, plan)
	}
}

func TestRelocationIsRefusedWhenItDoesNotMakeSense(t *testing.T) {
	env := relocationSite(t)
	env.write("sites/demo/about/index.yaml", "type: page\ntitle: About folder\n")
	env.write("sites/blog/other.yaml", "type: page\ntitle: Other\n")
	editorial := env.handler("editorial")
	for name, tc := range map[string]struct {
		endpoint, body string
		status         int
		fragment       string
	}{
		"missing source":          {"move", `{"source":"/sites/demo/missing.yaml","target":"/sites/demo/x.yaml"}`, 404, "does not exist"},
		"into itself":             {"move", `{"source":"/sites/demo/news","target":"/sites/demo/news/inner"}`, 400, "inside it"},
		"onto itself":             {"copy", `{"source":"/sites/demo/about.yaml","target":"/sites/demo/about.yaml"}`, 400, "inside it"},
		"move between sites":      {"move", `{"source":"/sites/demo/about.yaml","target":"/sites/blog/about.yaml"}`, 400, "stays inside one site"},
		"outside a site":          {"copy", `{"source":"/sites/demo/about.yaml","target":"/themes/about.yaml"}`, 400, "inside a site"},
		"theme files":             {"copy", `{"source":"/themes/camus-default/theme.yaml","target":"/sites/demo/t.yaml"}`, 400, "inside a site"},
		"site root":               {"copy", `{"source":"/sites/demo","target":"/sites/blog/demo-copy"}`, 400, "root of a site"},
		"home page":               {"move", `{"source":"/sites/demo/index.yaml","target":"/sites/demo/start.yaml"}`, 400, "home page"},
		"site settings":           {"copy", `{"source":"/sites/demo/_site.yaml","target":"/sites/demo/s.yaml"}`, 400, "settings"},
		"page to a non-page name": {"move", `{"source":"/sites/demo/about.yaml","target":"/sites/demo/about.txt"}`, 400, ".yaml"},
		"media to a page name":    {"move", `{"source":"/sites/demo/news/img/pic.png","target":"/sites/demo/pic.yaml"}`, 400, "cannot become a page"},
		"media of a banned type":  {"move", `{"source":"/sites/demo/news/img/pic.png","target":"/sites/demo/pic.exe"}`, 400, "not allowed"},
		"hidden target":           {"move", `{"source":"/sites/demo/about.yaml","target":"/sites/demo/.secret/about.yaml"}`, 400, "dot"},
		"path traversal":          {"copy", `{"source":"/sites/demo/about.yaml","target":"/sites/demo/../../etc/x.yaml"}`, 400, "inside a site"},
		"bad json":                {"copy", `{broken`, 400, "invalid request"},
		"folder name taken":       {"move", `{"source":"/sites/demo/about.yaml","target":"/sites/demo/news"}`, 400, ".yaml"},
	} {
		w := do(editorial, "POST", "/_camus/api/files/"+tc.endpoint, tc.body, asEditor)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.fragment) {
			t.Errorf("%s: want %d containing %q, got %d %s", name, tc.status, tc.fragment, w.Code, w.Body)
		}
	}
	// A page cannot take an address that a folder page already answers for: "about.yaml" would collide with
	// "about/index.yaml".
	code, plan := moveFiles(t, editorial, `{"source":"/sites/demo/news/b.yaml","target":"/sites/demo/about.yaml"}`)
	if code != 409 || !strings.Contains(strings.Join(toStrings(plan["conflicts"]), "|"), "already exists") {
		t.Errorf("existing target: %d %v", code, plan)
	}
	if code, plan = moveFiles(t, editorial, `{"source":"/sites/demo/news/b.yaml","target":"/sites/demo/new.yaml"}`); code != 200 {
		t.Fatalf("moving b.yaml to new.yaml: %d %v", code, plan)
	}
	env.write("sites/demo/two/index.yaml", "type: page\ntitle: Two\n")
	code, plan = moveFiles(t, editorial, `{"source":"/sites/demo/new.yaml","target":"/sites/demo/two.yaml"}`)
	if code != 409 || !strings.Contains(strings.Join(toStrings(plan["conflicts"]), "|"), "address /two is already used") {
		t.Errorf("address collision between a file and a folder page: %d %v", code, plan)
	}
	// Nothing above changed anything it was not supposed to.
	if !fileExists(env, "sites/demo/about.yaml") || !fileExists(env, "sites/demo/news/img/pic.png") {
		t.Error("refused operations change nothing")
	}
}

func TestRelocationRefusesToRewriteWhatItCannotRewriteSafely(t *testing.T) {
	env := relocationSite(t)
	// A text that merely contains lines looking like path values.
	env.write("sites/demo/tips.yaml", "type: page\ntitle: Tips\nfields:\n  body: |\n    Favorites:\n    - /news\n    - /news/a\n")
	editorial := env.handler("editorial")
	code, plan := moveFiles(t, editorial, `{"source":"/sites/demo/news","target":"/sites/demo/articles"}`)
	if code != 409 || len(toStrings(plan["blocked"])) != 1 || !strings.Contains(toStrings(plan["blocked"])[0], "tips.yaml") {
		t.Fatalf("a page that cannot be rewritten safely blocks the move and is named: %d %v", code, plan)
	}
	if fileExists(env, "sites/demo/articles") || !fileExists(env, "sites/demo/news/a.yaml") {
		t.Error("a blocked move changes nothing")
	}
	// The editor can still move without updating references (and is told what will be stale).
	code, plan = moveFiles(t, editorial, `{"source":"/sites/demo/news","target":"/sites/demo/articles","update_references":false}`)
	if code != 200 || plan["done"] != true || len(toStrings(plan["warnings"])) == 0 {
		t.Errorf("without updating references the move goes ahead: %d %v", code, plan)
	}
}

func TestRelocationNeedsAnEditorAndASameOriginRequest(t *testing.T) {
	env := relocationSite(t)
	editorial := env.handler("editorial")
	body := `{"source":"/sites/demo/about.yaml","target":"/sites/demo/about2.yaml"}`
	for _, endpoint := range []string{"copy", "move"} {
		path := "/_camus/api/files/" + endpoint
		if w := do(editorial, "POST", path, body); w.Code != 401 {
			t.Errorf("%s anonymous: %d", endpoint, w.Code)
		}
		if w := do(editorial, "POST", path, body, hdr("X-Auth-Request-User", "guest"), hdr("X-Auth-Request-Groups", "auditor")); w.Code != 403 {
			t.Errorf("%s without the editor role: %d", endpoint, w.Code)
		}
		if w := do(editorial, "POST", path, body, asEditor, hdr("Sec-Fetch-Site", "cross-site")); w.Code != 403 {
			t.Errorf("%s cross-site (CSRF): %d", endpoint, w.Code)
		}
	}
	if fileExists(env, "sites/demo/about2.yaml") {
		t.Error("refused requests changed nothing")
	}
	if w := do(env.handler("live"), "POST", "/_camus/api/files/copy", body, asEditor); w.Code == 200 {
		t.Error("a live server has no editing API")
	}
}
