package server_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/webp"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/server"
)

const cfgTmpl = `
trust_forwarded_host: true
mounts:
  - {path: /sites, driver: fs, dir: %s}
  - {path: /site-store, driver: fs, dir: %s}
  - {path: /library, driver: fs, dir: %s}
  - {path: /themes, driver: fs, dir: %s}
  - {path: /extensions, driver: fs, dir: %s}
  - {path: /languages, driver: fs, dir: %s}
publish: {dir: %s, wait: 2m}
drafts: {dir: %s}
user_settings: {dir: %s}
journal: {dir: %s}
tasks: {dir: %s}
workspaces: {dir: %s}
preview_links: {dir: %s}
trash: {dir: %s}
live: {poll_interval: 20ms}
media: {max_upload_bytes: 4096}
authz: {user_header: X-Auth-Request-User, groups_header: X-Auth-Request-Groups}
`

const (
	editor  = "anna"
	groups  = "editor,publisher,auditor"
	pageFmt = "type: page\ntitle: %s\nfields:\n  related: [\"ref:/news/a\"]\n"
)

type env struct {
	t        *testing.T
	cfgPath  string
	content  string
	releases string
}

func newEnv(t *testing.T) *env {
	dir := t.TempDir()
	env := &env{t: t, content: filepath.Join(dir, "content"), releases: filepath.Join(dir, "releases")}
	env.write("sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 1"))
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A\nfields:\n  teaser: Teaser A\n")
	env.write("sites/demo/_shared/x.yaml", "type: page\ntitle: internal\n")
	env.write("sites/blog/index.yaml", "type: page\ntitle: Blog\n")
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\n")
	env.write("site-store/blog.yaml", "hosts: [blog.test]\n")
	env.cfgPath = filepath.Join(dir, "camus.yaml")
	if err := os.WriteFile(env.cfgPath, []byte(fmt.Sprintf(cfgTmpl, env.content+"/sites", env.content+"/site-store", env.content+"/library", env.content+"/themes", env.content+"/extensions", env.content+"/languages", env.releases, env.content+"/drafts", filepath.Join(dir, "user-settings"), filepath.Join(dir, "journal"), filepath.Join(dir, "tasks"), filepath.Join(dir, "workspaces"), filepath.Join(dir, "preview-links"), filepath.Join(dir, "trash"))), 0o644); err != nil {
		t.Fatal(err)
	}
	return env
}

// configure adds lines to the configuration. The e-mails of the editorial server wait in a directory of the test (not in
// ./data), so extra writes "mail: {" at the start of a line.
func (e *env) configure(extra string) {
	e.t.Helper()
	cfg, err := os.ReadFile(e.cfgPath)
	if err != nil {
		e.t.Fatal(err)
	}
	extra = strings.Replace(extra, "mail: {", "mail: {queue: {dir: "+e.t.TempDir()+"}, ", 1)
	if err := os.WriteFile(e.cfgPath, append(cfg, extra...), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) write(rel, data string) {
	p := filepath.Join(e.content, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) read(rel string) string {
	b, err := os.ReadFile(filepath.Join(e.content, rel))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

// publishAll publishes the entire working tree through the editorial API, with an editorial server of its own that it
// stops once it has published: two that work on the same data at once are what active/passive rules out (a standby
// builds its server only when it leads), and the background work of a second one races that of the test's own. Both
// told a plugin of the pages of the release, and the second noted a page again after the test had dropped the note. A
// test whose own editorial server is to tell the plugins of the release publishes through that server instead: the
// events this one queued wait for its next start.
func (e *env) publishAll() error {
	e.t.Helper()
	editorial, cancel := e.start("editorial")
	defer stop(cancel, editorial)
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		return fmt.Errorf("publish: %d %s", w.Code, w.Body)
	}
	return nil
}

// handler is a server of the mode that runs until the test ends.
func (e *env) handler(mode string) http.Handler {
	e.t.Helper()
	handler, cancel := e.start(mode)
	e.t.Cleanup(func() { stop(cancel, handler) })
	return handler
}

// start begins a server of the mode, which stop(cancel, server) ends.
func (e *env) start(mode string) (*server.Server, context.CancelFunc) {
	e.t.Helper()
	cfg, err := config.Load(e.cfgPath, mode)
	if err != nil {
		e.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	handler, err := server.New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		cancel()
		e.t.Fatal(err)
	}
	return handler, cancel
}

// stop ends a server of a test and waits for its work in the background, which may still write to the directory of
// the test (the sweep of the sessions writes sessions.json): only then can the test remove that directory.
func stop(cancel context.CancelFunc, h *server.Server) {
	cancel()
	h.Wait()
}

type opt func(*http.Request)

func asEditor(r *http.Request) {
	r.Header.Set("X-Auth-Request-User", editor)
	r.Header.Set("X-Auth-Request-Groups", groups)
}

func asAdmin(r *http.Request) {
	r.Header.Set("X-Auth-Request-User", "root")
	r.Header.Set("X-Auth-Request-Groups", "admin")
}
func host(h string) opt { return func(r *http.Request) { r.Host = h } }

// referredBy sends the request as a link of the page at address on the same host does: with its Referer. It comes after
// an opt that sets the host.
func referredBy(address string) opt {
	return func(r *http.Request) { r.Header.Set("Referer", "http://"+r.Host+address) }
}

// pinnedTo is where the audit server sends a request for target that a link of its page at page made, which names no
// pin (see AuditSource.toPinned): to target with the pin of the page. opts are those of the request, as its host.
func pinnedTo(t *testing.T, audit http.Handler, target, page string, opts ...any) string {
	t.Helper()
	w := do(audit, "GET", target, append(opts, referredBy(page))...)
	if w.Code != http.StatusFound {
		t.Fatalf("GET %s from %s: %d %s", target, page, w.Code, w.Body)
	}
	return w.Header().Get("Location")
}

// do accepts an optional body (string) and any number of opts.
func do(handler http.Handler, method, target string, args ...any) *httptest.ResponseRecorder {
	body := ""
	var opts []opt
	for _, arg := range args {
		switch typed := arg.(type) {
		case string:
			body = typed
		case func(*http.Request):
			opts = append(opts, typed)
		case opt:
			opts = append(opts, typed)
		}
	}
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.Host = "demo.test"
	for _, o := range opts {
		o(r)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

// isCleanPathRedirect: net/http's ServeMux answers a path with "." or ".." elements by redirecting to the cleaned path,
// with 301 in older Go releases and 307 in newer ones. Either way nothing is served from outside.
func isCleanPathRedirect(status int) bool {
	return status == http.StatusMovedPermanently || status == http.StatusTemporaryRedirect || status == http.StatusPermanentRedirect
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	eventuallyWithin(t, 3*time.Second, what, f)
}

// eventuallyWithin waits for f as eventually does, at most limit: for what converts images, which takes much longer
// with the race detector.
func eventuallyWithin(t *testing.T, limit time.Duration, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for: %s", what)
}

func publish(t *testing.T, ed http.Handler, msg string) string {
	t.Helper()
	w := do(ed, "POST", "/_camus/api/publish", `{"message":"`+msg+`"}`, asEditor)
	if w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	var out struct{ ID string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out.ID
}

func TestEndToEnd(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")

	// Authz: the editorial UI is only reachable with a role.
	if w := do(editorial, "GET", "/"); w.Code != 401 {
		t.Fatalf("anonymous editorial: want 401, got %d", w.Code)
	}
	if w := do(editorial, "GET", "/", asEditor); w.Code != 200 || !strings.Contains(w.Body.String(), "Version 1") {
		t.Fatalf("preview: %d", w.Code)
	}

	// Link protection when saving and publishing.
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/bad.yaml", "title: without a type", asEditor); w.Code != 422 {
		t.Fatalf("invalid model: want 422, got %d", w.Code)
	}
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Broken")+"  body: \"see ref:/news/missing.\"\n", asEditor)
	w := do(editorial, "POST", "/_camus/api/publish", "", asEditor)
	if w.Code != 422 || !strings.Contains(w.Body.String(), "/news/missing") {
		t.Fatalf("publish with broken link: want 422 + report, got %d %s", w.Code, w.Body)
	}
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 1"), asEditor)
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/news/a.yaml", "", asEditor); w.Code != 409 || !strings.Contains(w.Body.String(), "sites/demo/index.yaml") {
		t.Fatalf("delete referenced model: want 409, got %d %s", w.Code, w.Body)
	}

	// Publish → live (a separate instance, connected only through the shared store).
	rel1 := publish(t, editorial, "first version")
	live := env.handler("live")
	eventually(t, "live serves release 1", func() bool {
		return do(live, "GET", "/").Header().Get("X-Camus-Release") == rel1
	})
	w = do(live, "GET", "/")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Version 1") || !strings.Contains(w.Body.String(), "Teaser A") {
		t.Fatalf("live page: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "release=") || !strings.Contains(w.Body.String(), `href="/news/a"`) {
		t.Errorf("live links must stay clean: %s", w.Body)
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "public") {
		t.Errorf("live public page should be publicly cacheable, got %q", w.Header().Get("Cache-Control"))
	}
	if w2 := do(live, "GET", "/", func(r *http.Request) { r.Header.Set("If-None-Match", w.Header().Get("ETag")) }); w2.Code != 304 {
		t.Errorf("conditional GET: want 304, got %d", w2.Code)
	}

	// Multisite (host and X-Forwarded-Host), blocker, views.
	if w := do(live, "GET", "/", host("blog.test")); !strings.Contains(w.Body.String(), "Blog") {
		t.Errorf("blog site by Host: %s", w.Body)
	}
	if w := do(live, "GET", "/", host("internal"), func(r *http.Request) { r.Header.Set("X-Forwarded-Host", "blog.test:443") }); !strings.Contains(w.Body.String(), "Blog") {
		t.Errorf("blog site by X-Forwarded-Host: %s", w.Body)
	}
	if w := do(live, "GET", "/_shared/x"); w.Code != 404 {
		t.Errorf("hidden path: want 404, got %d", w.Code)
	}
	if w := do(live, "POST", "/"); w.Code != 405 {
		t.Errorf("POST on live: want 405, got %d", w.Code)
	}
	if w := do(live, "GET", "/_camus/api/publish"); w.Code != 404 {
		t.Errorf("admin API must not exist on live: got %d", w.Code)
	}
	if w := do(live, "GET", "/news/a.json"); w.Code != 200 || !strings.Contains(w.Body.String(), `"title":"Article A"`) {
		t.Errorf("api view: %d %s", w.Code, w.Body)
	}
	if w := do(live, "GET", "/news/a?view=teaser"); w.Code != 200 || strings.Contains(w.Body.String(), "<html") {
		t.Errorf("teaser view: %d %s", w.Code, w.Body)
	}

	// Staging: the editorial UI changes things, live stays on release 1 until the publish.
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 2"), asEditor)
	time.Sleep(60 * time.Millisecond)
	if w := do(live, "GET", "/"); !strings.Contains(w.Body.String(), "Version 1") {
		t.Fatalf("live must not see unpublished changes")
	}
	rel2 := publish(t, editorial, "second version")
	eventually(t, "live serves release 2", func() bool { return strings.Contains(do(live, "GET", "/").Body.String(), "Version 2") })

	// Rollback to release 1.
	if w := do(editorial, "POST", "/_camus/api/releases/"+rel1+"/activate", `{"reason":"Rollback"}`, asEditor); w.Code != 200 {
		t.Fatalf("activate: %d %s", w.Code, w.Body)
	}
	eventually(t, "live rolled back", func() bool { return strings.Contains(do(live, "GET", "/").Body.String(), "Version 1") })

	// Traceability: history and audit server.
	var hist []struct {
		ReleaseID string    `json:"release_id"`
		At        time.Time `json:"at"`
		By        string    `json:"by"`
	}
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/activations", "", asEditor).Body.Bytes(), &hist)
	if len(hist) != 3 || hist[0].ReleaseID != rel1 || hist[1].ReleaseID != rel2 || hist[2].ReleaseID != rel1 || hist[2].By != editor {
		t.Fatalf("unexpected history: %+v", hist)
	}
	audit := env.handler("audit")
	if w := do(audit, "GET", "/"); w.Code != 401 {
		t.Errorf("audit needs auditor role, got %d", w.Code)
	}
	// Whoever is no auditor learns nothing of the releases, not even whether one is there.
	for _, address := range []string{
		"/?release=" + rel2, "/?release=nothing", "/?at=1900-01-01T00:00:00Z", "/?at=yesterday",
		"/-/subscribe?release=" + rel2,
	} {
		if w := do(audit, "GET", address); w.Code != 401 || w.Header().Get("X-Camus-Release") != "" {
			t.Errorf("audit %s without the role: %d %v", address, w.Code, w.Header())
		}
	}
	if w := do(audit, "GET", "/?release="+rel2, asEditor); !strings.Contains(w.Body.String(), "Version 2") {
		t.Errorf("audit release 2: %s", w.Body)
	}
	at := hist[1].At.Format(time.RFC3339Nano)
	w = do(audit, "GET", "/?at="+at, asEditor)
	if w.Header().Get("X-Camus-Release") != rel2 {
		t.Errorf("audit at %s: want release %s, got %q", at, rel2, w.Header().Get("X-Camus-Release"))
	}

	// The audit shows a page as the release keeps its HTML, the bytes the live site sent: its links name no state, and
	// a link of a page with one (?release=…, ?at=…) is sent to the same state; the JSON carries the release.
	if a, l := do(audit, "GET", "/?release="+rel1, asEditor), do(live, "GET", "/"); a.Body.String() != l.Body.String() ||
		a.Header().Get("X-Camus-HTML") == "" || a.Header().Get("X-Camus-HTML-SHA256") != l.Header().Get("X-Camus-HTML-SHA256") {
		t.Errorf("audit and live differ: %v %v\n%s\n%s", a.Header(), l.Header(), a.Body, l.Body)
	}
	for page, want := range map[string]string{
		"/?release=" + rel2:           "/news/a?release=" + rel2,
		"/?at=" + url.QueryEscape(at): "/news/a?at=" + url.QueryEscape(at),
	} {
		if body := do(audit, "GET", page, asEditor).Body.String(); !strings.Contains(body, `href="/news/a"`) {
			t.Errorf("audit %s: the teaser as the live site showed it: %s", page, body)
		}
		if loc := pinnedTo(t, audit, "/news/a", page, asEditor); loc != want {
			t.Errorf("audit %s: the teaser leads to %s, want %s", page, loc, want)
		}
		if w := do(audit, "GET", want, asEditor); w.Code != 200 || w.Header().Get("X-Camus-Release") != rel2 {
			t.Errorf("audit %s: %d %s", want, w.Code, w.Header().Get("X-Camus-Release"))
		}
	}
	if w := do(audit, "GET", "/news/a.json?release="+rel1, asEditor); !strings.Contains(w.Body.String(), `"url":"/news/a?release=`+rel1+`"`) {
		t.Errorf("audit api url must carry the release: %s", w.Body)
	}
	before := hist[0].At.Add(-time.Second).Format(time.RFC3339Nano)
	if w := do(audit, "GET", "/?at="+before, asEditor); w.Code != 404 {
		t.Errorf("audit before first publish: want 404, got %d", w.Code)
	}

	// Restoring a release in the editorial system.
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 3 (draft)"), asEditor)
	if w := do(editorial, "POST", "/_camus/api/releases/"+rel1+"/checkout", "", asEditor); w.Code != 200 {
		t.Fatalf("checkout: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/", asEditor); !strings.Contains(w.Body.String(), "Version 1") {
		t.Errorf("checkout should restore release 1 in the working tree: %s", w.Body)
	}
}

func TestPartialPublishAndGCAPI(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	publish(t, editorial, "everything")
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Code == 200 })

	// Drafts in both sites.
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Demo new"), asEditor)
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog new\n", asEditor)

	// Publish only the site "blog".
	w := do(editorial, "POST", "/_camus/api/publish", `{"message":"only the blog","sites":["blog"]}`, asEditor)
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"partial":true`) || !strings.Contains(w.Body.String(), "/sites/blog") {
		t.Fatalf("partial publish: %d %s", w.Code, w.Body)
	}
	eventually(t, "blog updated on live", func() bool {
		return strings.Contains(do(live, "GET", "/", host("blog.test")).Body.String(), "Blog new")
	})
	if w := do(live, "GET", "/"); !strings.Contains(w.Body.String(), "Version 1") {
		t.Errorf("demo must stay unpublished: %s", w.Body)
	}

	// Afterwards only one file of the demo site.
	if w := do(editorial, "POST", "/_camus/api/publish", `{"paths":["/sites/demo/index.yaml"]}`, asEditor); w.Code != 201 {
		t.Fatalf("file publish: %d %s", w.Code, w.Body)
	}
	eventually(t, "demo updated on live", func() bool { return strings.Contains(do(live, "GET", "/").Body.String(), "Demo new") })

	// Error cases.
	for body, want := range map[string]int{
		`{"sites":["missing"]}`:          400,
		`{"paths":["/sites/demo/.git"]}`: 400,
		`{"paths":["/sites/demo/nope"]}`: 404,
		`{"paths":["/sites/blog"]}`:      409, // nothing to publish
	} {
		if w := do(editorial, "POST", "/_camus/api/publish", body, asEditor); w.Code != want {
			t.Errorf("publish %s: want %d, got %d %s", body, want, w.Code, w.Body)
		}
	}

	// GC: only with the role admin; the default is a dry run.
	if w := do(editorial, "POST", "/_camus/api/gc", "", asEditor); w.Code != 403 {
		t.Errorf("gc without admin role: want 403, got %d", w.Code)
	}
	w = do(editorial, "POST", "/_camus/api/gc", "", asAdmin)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"dry_run":true`) {
		t.Errorf("gc default must be a dry run: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/gc", `{"dry_run":false,"grace":"nonsense"}`, asAdmin); w.Code != 400 {
		t.Errorf("invalid duration: want 400, got %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/api/gc", `{"dry_run":false}`, asAdmin); w.Code != 200 || !strings.Contains(w.Body.String(), `"dry_run":false`) {
		t.Errorf("gc apply: %d %s", w.Code, w.Body)
	}
	if w := do(live, "GET", "/"); w.Code != 200 || !strings.Contains(w.Body.String(), "Demo new") {
		t.Errorf("live must be unaffected by GC: %d", w.Code)
	}
}

func zipOf(files map[string]string) string {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range files {
		w, _ := zw.Create(n)
		_, _ = w.Write([]byte(c))
	}
	_ = zw.Close()
	return buf.String()
}

var paperTheme = map[string]string{
	"paper-main/theme.yaml": "title: Paper\nversion: 2.0.0\nsettings:\n  accent: {type: color, default: '#112233'}\n  mood: {type: select, options: [calm, loud], default: calm}\n",
	"paper-main/templates/layout.gohtml": `<html><head><link rel="stylesheet" href="{{.Env.Asset "css/p.css"}}"></head>` +
		`<body class="paper"><a href="{{.Env.Href "/"}}">home</a>{{.Content}}</body></html>`,
	"paper-main/templates/default.full.gohtml":   `<h1>{{.Model.Title}}</h1><p class="acc">{{.Settings.accent}}/{{.Settings.mood}}</p>`,
	"paper-main/templates/default.teaser.gohtml": `<p>{{.Model.Title}}</p>`,
	"paper-main/assets/css/p.css":                "body{color:#112233}",
}

func TestThemesEndToEnd(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	blog := host("blog.test")

	baseline := publish(t, editorial, "without a theme")
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") == baseline })

	// Upload: admin only; broken themes are rejected before saving.
	if w := do(editorial, "PUT", "/_camus/api/themes/paper", zipOf(paperTheme), asEditor); w.Code != 403 {
		t.Fatalf("upload needs the admin role, got %d", w.Code)
	}
	bad := map[string]string{"theme.yaml": "title: x\nversion: 1\n", "templates/default.full.gohtml": "{{ if }}"}
	if w := do(editorial, "PUT", "/_camus/api/themes/broken", zipOf(bad), asAdmin); w.Code != 422 {
		t.Errorf("template syntax error: want 422, got %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/themes/camus-default", zipOf(paperTheme), asAdmin); w.Code != 400 {
		t.Errorf("built-in name is reserved: got %d", w.Code)
	}
	if w := do(editorial, "PUT", "/_camus/api/themes/paper", zipOf(paperTheme), asAdmin); w.Code != 201 || !strings.Contains(w.Body.String(), `"version":"2.0.0"`) {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "GET", "/_camus/api/themes", asEditor)
	if !strings.Contains(w.Body.String(), `"name":"paper"`) || !strings.Contains(w.Body.String(), `"name":"camus-default"`) {
		t.Errorf("theme list: %s", w.Body)
	}

	// Choose + settings; the preview shows it at once, live (still) does not.
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/theme", `{"theme":"missing"}`, asAdmin); w.Code != 404 {
		t.Errorf("unknown theme: want 404, got %d", w.Code)
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/theme", `{"theme":"paper"}`, asAdmin); w.Code != 200 {
		t.Fatalf("select theme: %d %s", w.Code, w.Body)
	}
	for body, want := range map[string]int{
		`{"settings":{"accent":"reddish"}}`:               422, // no color
		`{"settings":{"mood":"hysterical"}}`:              422, // not in options
		`{"settings":{"nope":1}}`:                         422, // not offered by the theme
		`{"settings":{"accent":"#ff0000","mood":"loud"}}`: 200,
	} {
		if w := do(editorial, "PUT", "/_camus/api/sites/blog/theme/settings", body, asEditor); w.Code != want {
			t.Errorf("settings %s: want %d, got %d %s", body, want, w.Code, w.Body)
		}
	}
	if w := do(editorial, "GET", "/", asEditor, blog); !strings.Contains(w.Body.String(), `class="paper"`) || !strings.Contains(w.Body.String(), "#ff0000/loud") {
		t.Fatalf("editorial preview: %s", w.Body)
	}
	if w := do(live, "GET", "/", blog); strings.Contains(w.Body.String(), `class="paper"`) {
		t.Fatal("live must not see the unpublished theme")
	}

	// Publish theme + selection together as a partial publish; the demo site stays untouched.
	w = do(editorial, "POST", "/_camus/api/publish", `{"message":"Theme paper","paths":["/themes/paper","/sites/blog/_site.yaml"]}`, asEditor)
	if w.Code != 201 {
		t.Fatalf("publish theme: %d %s", w.Code, w.Body)
	}
	var out struct{ ID string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	themed := out.ID
	eventually(t, "live serves theme release", func() bool {
		return do(live, "GET", "/", blog).Header().Get("X-Camus-Release") == themed
	})
	pg := do(live, "GET", "/", blog)
	if !strings.Contains(pg.Body.String(), `class="paper"`) || !strings.Contains(pg.Body.String(), "#ff0000/loud") {
		t.Fatalf("live blog: %s", pg.Body)
	}
	if strings.Contains(do(live, "GET", "/").Body.String(), `class="paper"`) {
		t.Error("the demo site keeps the built-in theme")
	}

	// Assets: cache-busting URL, cacheable without limit, conditional requests without reading.
	match := regexp.MustCompile(`href="(/assets/css/p\.css\?v=[0-9a-f]+)"`).FindStringSubmatch(pg.Body.String())
	if match == nil {
		t.Fatalf("asset URL with version expected: %s", pg.Body)
	}
	a := do(live, "GET", match[1], blog)
	if a.Code != 200 || a.Body.String() != "body{color:#112233}" || !strings.HasPrefix(a.Header().Get("Content-Type"), "text/css") ||
		!strings.Contains(a.Header().Get("Cache-Control"), "immutable") || a.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("asset: %d %q %v", a.Code, a.Body, a.Header())
	}
	if c := do(live, "GET", match[1], blog, func(r *http.Request) { r.Header.Set("If-None-Match", a.Header().Get("ETag")) }); c.Code != 304 {
		t.Errorf("conditional asset request: want 304, got %d", c.Code)
	}
	if o := do(live, "GET", "/assets/css/p.css?v=outdated", blog); strings.Contains(o.Header().Get("Cache-Control"), "immutable") {
		t.Error("a stale version parameter must not be cached as immutable")
	}
	for _, u := range []string{"/assets/theme.yaml", "/assets/nope.css", "/assets/templates/layout.gohtml", "/assets/.x"} {
		if w := do(live, "GET", u, blog); w.Code != 404 {
			t.Errorf("%s: want 404, got %d", u, w.Code)
		}
	}
	if w := do(live, "GET", "/assets/css/screen.css"); w.Code != 200 { // built-in theme of the demo site
		t.Errorf("built-in theme assets: %d", w.Code)
	}

	// A draft of the theme stays out until it is published.
	do(editorial, "PUT", "/_camus/api/sites/blog/theme/settings", `{"settings":{"accent":"#00ff00"}}`, asEditor)
	time.Sleep(60 * time.Millisecond)
	if !strings.Contains(do(live, "GET", "/", blog).Body.String(), "#ff0000/loud") {
		t.Error("unpublished settings must not leak to live")
	}

	// Audit: the assets of a page stay within its release (its Referer names release=…).
	audit := env.handler("audit")
	ap := do(audit, "GET", "/?release="+themed, asEditor, blog)
	am := regexp.MustCompile(`href="(/assets/css/p\.css\?v=[0-9a-f]+)"`).FindStringSubmatch(ap.Body.String())
	if am == nil {
		t.Fatalf("the audit page links its style as the live site does: %s", ap.Body)
	}
	asset := pinnedTo(t, audit, am[1], "/?release="+themed, asEditor, blog)
	if aa := do(audit, "GET", asset, asEditor, blog); !strings.Contains(asset, "release="+themed) || aa.Code != 200 ||
		aa.Body.String() != "body{color:#112233}" {
		t.Errorf("audit asset %s: %d %q", asset, aa.Code, aa.Body)
	}

	// Rollback restores the theme too (it is part of the release) …
	if w := do(editorial, "POST", "/_camus/api/releases/"+baseline+"/activate", `{}`, asEditor); w.Code != 200 {
		t.Fatalf("rollback: %d", w.Code)
	}
	eventually(t, "live rolled back", func() bool { return !strings.Contains(do(live, "GET", "/", blog).Body.String(), `class="paper"`) })
	if w := do(live, "GET", "/assets/css/p.css", blog); w.Code != 404 {
		t.Errorf("assets of the rolled-back theme are gone: %d", w.Code)
	}
	// … and roll-forward brings it back.
	do(editorial, "POST", "/_camus/api/releases/"+themed+"/activate", `{}`, asEditor)
	eventually(t, "live rolled forward", func() bool { return strings.Contains(do(live, "GET", "/", blog).Body.String(), `class="paper"`) })

	// Publish checks themes: a missing theme or invalid settings prevent the release. (Only an administrator may write
	// _site.yaml directly.)
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/_site.yaml", "type: site\nfields:\n  theme: gone\n", asAdmin)
	w = do(editorial, "POST", "/_camus/api/publish", `{"paths":["/sites/blog/_site.yaml"]}`, asEditor)
	if w.Code != 422 || !strings.Contains(w.Body.String(), "gone") || !strings.Contains(w.Body.String(), `"problems"`) {
		t.Errorf("missing theme must reject the publish: %d %s", w.Code, w.Body)
	}
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/_site.yaml", "type: site\nfields:\n  theme: paper\n  settings: {accent: reddish}\n", asAdmin)
	if w := do(editorial, "POST", "/_camus/api/publish", "", asEditor); w.Code != 422 || !strings.Contains(w.Body.String(), "accent") {
		t.Errorf("invalid settings must reject a full publish: %d %s", w.Code, w.Body)
	}
	// _site.yaml is never public.
	if w := do(live, "GET", "/_site", blog); w.Code != 404 {
		t.Errorf("_site.yaml must stay private: %d", w.Code)
	}
}

func tinyPNG() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	return b.Bytes()
}

func TestMedia(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	pic := string(tinyPNG())
	var clip strings.Builder // 1000 bytes with a recognizable pattern
	for i := 0; i < 1000; i++ {
		clip.WriteByte(byte('a' + i%26))
	}
	up := func(site, p, body string, opts ...any) *httptest.ResponseRecorder {
		args := append([]any{body}, opts...)
		return do(editorial, "PUT", "/_camus/api/sites/"+site+"/media/"+p, args...)
	}

	// --- Upload: permissions, types, content, size -------------------------------------
	if w := up("demo", "media/pic.png", pic); w.Code != 401 {
		t.Errorf("anonymous upload: want 401, got %d", w.Code)
	}
	for p, body := range map[string]string{"media/pic.png": pic, "media/logo.svg": `<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`, "media/clip.mp4": clip.String()} {
		if w := up("demo", p, body, asEditor); w.Code != 201 {
			t.Fatalf("upload %s: %d %s", p, w.Code, w.Body)
		}
	}
	for name, tc := range map[string]struct {
		site, path, body string
		want             int
	}{
		"html disguised as png": {"demo", "media/x.png", "<html><script>alert(1)</script></html>", 422},
		"png bytes as jpg":      {"demo", "media/x.jpg", pic, 422},
		"svg with script":       {"demo", "media/x.svg", "<svg><script>alert(1)</script></svg>", 422},
		"script file":           {"demo", "media/app.js", "alert(1)", 400},
		"html file":             {"demo", "media/page.html", "<p>x</p>", 400},
		"no extension":          {"demo", "media/readme", "x", 400},
		"dot file":              {"demo", "media/.hidden.png", pic, 400},
		"underscore dir":        {"demo", "_private/x.png", pic, 400},
		"too large":             {"demo", "media/big.mp4", strings.Repeat("x", 5000), 413},
		"empty":                 {"demo", "media/empty.png", "", 400},
		"unknown site":          {"missing", "media/x.png", pic, 404},
	} {
		if w := up(tc.site, tc.path, tc.body, asEditor); w.Code != tc.want {
			t.Errorf("%s: want %d, got %d %s", name, tc.want, w.Code, w.Body)
		}
	}

	// --- Use in the model; preview; link protection --------------------------------
	article := func(extra string) string {
		return "type: article\ntitle: Article A\nfields:\n  teaser: Teaser A\n" + extra
	}
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml", article("  image: ref:/media/pic.png\n"), asEditor)
	if w := do(editorial, "GET", "/news/a", asEditor); !strings.Contains(w.Body.String(), `<img class="cover" src="/media/pic.png"`) {
		t.Errorf("editorial preview must show the image: %s", w.Body)
	}
	if w := do(editorial, "GET", "/media/pic.png", asEditor); w.Code != 200 || w.Body.String() != pic || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("editorial media: %d %q", w.Code, w.Header())
	}
	w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/media/pic.png", asEditor)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "sites/demo/news/a.yaml") {
		t.Errorf("referenced media must not be deletable: %d %s", w.Code, w.Body)
	}
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml", article("  image: ref:/media/missing.png\n"), asEditor)
	if w := do(editorial, "POST", "/_camus/api/publish", "", asEditor); w.Code != 422 || !strings.Contains(w.Body.String(), "/media/missing.png") {
		t.Errorf("a reference to missing media must reject the publish: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/news/a", asEditor); strings.Contains(w.Body.String(), "<img") {
		t.Errorf("missing media must not render a dead image: %s", w.Body)
	}
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml", article("  image: ref:/media/pic.png\n"), asEditor)

	// Files that are never served: a type that is not allowed, a hidden folder.
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/media/page.html", "<h1>do not serve</h1>", asEditor)
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/_private/secret.png", pic, asEditor)
	rel := publish(t, editorial, "with media")
	live := env.handler("live")
	eventually(t, "live serves release", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") == rel })

	// --- Live: Cache-Busting, 304, HEAD, Range --------------------------------------
	pg := do(live, "GET", "/news/a")
	m := regexp.MustCompile(`src="(/media/pic\.png\?v=[0-9a-f]+)"`).FindStringSubmatch(pg.Body.String())
	if m == nil {
		t.Fatalf("image URL with version expected: %s", pg.Body)
	}
	img := do(live, "GET", m[1])
	if img.Code != 200 || img.Body.String() != pic || img.Header().Get("Content-Type") != "image/png" ||
		!strings.Contains(img.Header().Get("Cache-Control"), "immutable") || img.Header().Get("ETag") == "" ||
		img.Header().Get("X-Content-Type-Options") != "nosniff" || img.Header().Get("Last-Modified") != "" {
		t.Errorf("media: %d %v", img.Code, img.Header())
	}
	if c := do(live, "GET", "/media/pic.png", func(r *http.Request) { r.Header.Set("If-None-Match", img.Header().Get("ETag")) }); c.Code != 304 {
		t.Errorf("conditional request: want 304, got %d", c.Code)
	}
	if o := do(live, "GET", "/media/pic.png?v=outdated"); strings.Contains(o.Header().Get("Cache-Control"), "immutable") || o.Code != 200 {
		t.Errorf("stale ?v must not be immutable: %v", o.Header())
	}
	if h := do(live, "HEAD", "/media/pic.png"); h.Code != 200 || h.Body.Len() != 0 || h.Header().Get("Content-Length") != fmt.Sprint(len(pic)) {
		t.Errorf("HEAD: %d len=%d %v", h.Code, h.Body.Len(), h.Header())
	}
	rg := do(live, "GET", "/media/clip.mp4", func(r *http.Request) { r.Header.Set("Range", "bytes=100-199") })
	if rg.Code != 206 || rg.Body.String() != clip.String()[100:200] || rg.Header().Get("Content-Range") != "bytes 100-199/1000" ||
		rg.Header().Get("Content-Type") != "video/mp4" {
		t.Errorf("range request: %d %q %v", rg.Code, rg.Body, rg.Header())
	}
	if rg := do(live, "GET", "/media/clip.mp4", func(r *http.Request) { r.Header.Set("Range", "bytes=-10") }); rg.Code != 206 || rg.Body.String() != clip.String()[990:] {
		t.Errorf("suffix range: %d %q", rg.Code, rg.Body)
	}
	if rg := do(live, "GET", "/media/clip.mp4", func(r *http.Request) { r.Header.Set("Range", "bytes=5000-6000") }); rg.Code != 416 {
		t.Errorf("unsatisfiable range: want 416, got %d", rg.Code)
	}
	if sv := do(live, "GET", "/media/logo.svg"); sv.Code != 200 || sv.Header().Get("Content-Type") != "image/svg+xml" ||
		!strings.Contains(sv.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("svg must be delivered sandboxed: %v", sv.Header())
	}

	// --- What is never served ----------------------------------------------------
	for _, u := range []string{
		"/news/a.yaml", "/index.yaml", "/_site.yaml", "/media/page.html", "/_private/secret.png",
		"/media/missing.png", "/media", "/media/", "/media/../../../etc/passwd", "/media/pic.png.yaml",
	} {
		if w := do(live, "GET", u); w.Code != 404 && !isCleanPathRedirect(w.Code) {
			t.Errorf("%s must not be served: %d", u, w.Code)
		}
	}
	if w := do(live, "GET", "/media/pic.png", host("blog.test")); w.Code != 404 {
		t.Errorf("media belongs to its own site: %d", w.Code)
	}
	if w := do(live, "POST", "/media/pic.png", "x"); w.Code != 405 {
		t.Errorf("POST: want 405, got %d", w.Code)
	}

	// --- Audit: links stay within the release ----------------------------------------------
	audit := env.handler("audit")
	ap := do(audit, "GET", "/news/a?release="+rel, asEditor)
	am := regexp.MustCompile(`src="(/media/pic\.png\?v=[0-9a-f]+)"`).FindStringSubmatch(ap.Body.String())
	if am == nil {
		t.Fatalf("the audit page shows its image as the live site does: %s", ap.Body)
	}
	image := pinnedTo(t, audit, am[1], "/news/a?release="+rel, asEditor)
	if w := do(audit, "GET", image, asEditor); !strings.Contains(image, "release="+rel) || w.Code != 200 || w.Body.String() != pic {
		t.Errorf("audit media %s: %d", image, w.Code)
	}
}

// ---- The shipped theme "aurora" and the demo content --------------------------

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(filePath string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, filePath)
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// assertClean looks for typical template mistakes: values suppressed by html/template,
// missing values, unresolved placeholders.
func assertClean(t *testing.T, what, body string) {
	t.Helper()
	for _, bad := range []string{"ZgotmplZ", "no value", "&lt;nil&gt;", "<nil>", "%!", "{{"} {
		if strings.Contains(body, bad) {
			i := strings.Index(body, bad)
			t.Errorf("%s contains %q near: %.80q", what, bad, body[max(0, i-30):])
		}
	}
}

func TestShippedAuroraTheme(t *testing.T) {
	// Every demo site: this is the test that publishes the demo content as a whole.
	env, sites := shippedSites(t, everySite(t)...)
	// A rotated photo (stored portrait, displayed landscape) on a page of its own, to check that image sizes follow the
	// EXIF orientation. It is created here so that this check does not depend on what the demo posts happen to show.
	blogRoot := filepath.Join(sites, "blog")
	if err := os.WriteFile(filepath.Join(blogRoot, "media", "rotated.jpg"), jpegWithOrientation(t, 900, 1600, 6), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blogRoot, "rotated-demo.yaml"), []byte("type: article\ntitle: Rotated\nfields:\n  teaser: A photo that is stored portrait\n  image: ref:/media/rotated.jpg\n  image_alt: Test\n  body: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	blog := host("blog.localtest.me")

	// The demo content must pass the link check, the theme check and the settings schema.
	editorial := env.handler("editorial")
	rel := publish(t, editorial, "Demo")
	live := env.handler("live")
	eventually(t, "live serves release", func() bool { return do(live, "GET", "/", blog).Header().Get("X-Camus-Release") == rel })

	var posts []string
	entries, _ := os.ReadDir(filepath.Join(blogRoot, "posts"))
	for _, en := range entries {
		if n := strings.TrimSuffix(en.Name(), ".yaml"); n != "index" {
			posts = append(posts, "/posts/"+n)
		}
	}
	if len(posts) != 137 {
		t.Fatalf("expected 137 demo posts, found %v", posts)
	}
	// Every post has its German translation, and the German pages render like the English ones.
	var german []string
	entries, _ = os.ReadDir(filepath.Join(blogRoot, "de", "posts"))
	for _, de := range entries {
		if n := strings.TrimSuffix(de.Name(), ".yaml"); n != "index" {
			german = append(german, "/de/posts/"+n)
		}
	}
	if len(german) != len(posts) {
		t.Fatalf("expected a German translation of every post, found %v", german)
	}

	// Every page, all views.
	for _, pagePath := range append(append([]string{"/", "/posts", "/about", "/building-blocks", "/de", "/de/posts", "/de/about", "/de/bausteine"}, posts...), german...) {
		w := do(live, "GET", pagePath, blog)
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			t.Errorf("%s: %d %s", pagePath, w.Code, w.Header().Get("Content-Type"))
			continue
		}
		b := w.Body.String()
		assertClean(t, pagePath, b)
		if !strings.Contains(b, "</html>") || !strings.Contains(b, "/assets/css/aurora.css?v=") || !strings.Contains(b, `<nav class="nav"`) {
			t.Errorf("%s: layout, versioned asset and navigation expected", pagePath)
		}
	}
	for _, pagePath := range posts {
		for _, view := range []string{"card", "teaser"} {
			w := do(live, "GET", pagePath+"?view="+view, blog)
			// a view of its own, in no list: headed h3, as below the heading of a section
			if w.Code != 200 || strings.Contains(w.Body.String(), "<html") || !strings.Contains(w.Body.String(), "<h3 class=") {
				t.Errorf("%s view=%s: %d %s", pagePath, view, w.Code, w.Body)
			}
			assertClean(t, pagePath+" "+view, w.Body.String())
		}
		var doc struct {
			Title string `json:"title"`
		}
		if w := do(live, "GET", pagePath+".json", blog); json.Unmarshal(w.Body.Bytes(), &doc) != nil || doc.Title == "" {
			t.Errorf("%s.json: %d %s", pagePath, w.Code, w.Body)
		}
	}

	// Home page: hero with an image from the settings, three cards (limit: 3), active navigation.
	home := do(live, "GET", "/", blog).Body.String()
	if !strings.Contains(home, `class="hero has-media"`) || !strings.Contains(home, `class="hero-media" src="/media/hero.jpg?w=1920`) &&
		!strings.Contains(home, `class="hero-media" src="/media/hero.jpg?w=`) {
		t.Errorf("hero with the image from the settings expected: %.900s", home)
	}
	if n := strings.Count(home, `<article class="card">`); n != 3 {
		t.Errorf("home: want 3 cards, got %d", n)
	}
	if strings.Count(home, `aria-current="page"`) != 1 || !strings.Contains(home, `aria-current="page">Home</a>`) {
		t.Error("exactly the current navigation item must be marked")
	}
	if !strings.Contains(home, "<title>Camus Journal</title>") {
		t.Error("the home page title must not repeat the site name")
	}
	list := do(live, "GET", "/posts", blog).Body.String()
	// Twelve posts on a page (per_page), the newest first; the older ones on the next pages, which the pager leads to.
	if n := strings.Count(list, `<article class="card">`); n != 12 {
		t.Errorf("posts: want 12 cards, got %d", n)
	}
	if i := strings.Index(list, "More pictures for an event"); i < 0 || i > strings.Index(list, "Ready before its time") ||
		strings.Contains(list, "A dialog to add elements") {
		t.Error("newest post must come first")
	}
	if !strings.Contains(list, `<a class="pager-link" rel="next" href="/posts?page=2">← Older</a>`) || !strings.Contains(list, "Page 1 of 12") {
		t.Errorf("the pager leads to the older posts: %s", between(list, `<nav class="pager"`, "</nav>"))
	}
	older := do(live, "GET", "/posts?page=2", blog).Body.String()
	dialogPost := strings.Index(older, "A dialog to add elements")
	if n := strings.Count(older, `<article class="card">`); n != 12 || dialogPost < 0 ||
		dialogPost > strings.Index(older, "Forms that confirm and take files") ||
		strings.Contains(older, "Ready before its time") || strings.Contains(older, "Nine more elements") {
		t.Errorf("page 2: the next twelve posts, the newest first: %d cards", n)
	}
	if !strings.Contains(older, `<a class="pager-link" rel="prev" href="/posts">Newer →</a>`) || !strings.Contains(older, "Page 2 of 12") {
		t.Errorf("page 2 leads back to the newer posts: %s", between(older, `<nav class="pager"`, "</nav>"))
	}
	third := do(live, "GET", "/posts?page=3", blog).Body.String()
	elementsPost := strings.Index(third, "Nine more elements")
	if n := strings.Count(third, `<article class="card">`); n != 12 || elementsPost < 0 ||
		elementsPost > strings.Index(third, "A chat app signs in as a person") ||
		strings.Contains(third, "Forms that confirm and take files") || strings.Contains(third, "A list of pages in the order you choose") ||
		!strings.Contains(third, "Page 3 of 12") || !strings.Contains(third, `rel="next" href="/posts?page=4"`) {
		t.Errorf("page 3: twelve more posts, and the way on: %d cards", n)
	}
	oldest := do(live, "GET", "/posts?page=12", blog).Body.String()
	if n := strings.Count(oldest, `<article class="card">`); n != 5 || strings.Index(oldest, "Releases like in Git") > strings.Index(oldest, "Hello Camus") ||
		!strings.Contains(oldest, "Page 12 of 12") || strings.Contains(oldest, `rel="next"`) {
		t.Errorf("page 12: the five oldest posts, Hello Camus last: %d cards", n)
	}
	var listJSON struct {
		Items              []struct{ URL string }
		Page, Pages, Total int
	}
	if w := do(live, "GET", "/posts.json?page=12", blog); json.Unmarshal(w.Body.Bytes(), &listJSON) != nil || len(listJSON.Items) != 5 ||
		listJSON.Page != 12 || listJSON.Pages != 12 || listJSON.Total != 137 {
		t.Errorf("the JSON of the overview gives the posts of its page: %d %.300s", w.Code, w.Body)
	}
	if de := do(live, "GET", "/de/posts?page=12", blog).Body.String(); strings.Count(de, `<article class="card">`) != 5 || !strings.Contains(de, "Hallo Camus") ||
		!strings.Contains(de, `rel="prev" href="/de/posts?page=11">Neuere →</a>`) || strings.Contains(de, "Hello Camus") {
		t.Errorf("the German list shows the German posts, page by page: %.900s", de)
	}
	art := do(live, "GET", "/posts/models-as-yaml", blog).Body.String() // with a quote, headings and related posts
	for _, want := range []string{`aria-current="page">Posts</a>`, "min read", "<time datetime=", "<blockquote>", "<h2>", "Read on", `class="wrap cover"`} {
		if !strings.Contains(art, want) {
			t.Errorf("article page lacks %q", want)
		}
	}
	// A navigation item with children opens them as a dropdown; on the page of a child it and its parent are marked.
	archive := do(live, "GET", "/events/archive", blog).Body.String()
	for _, want := range []string{
		`<div class="nav-group" data-nav-group>`, `<a href="/events" aria-current="page">Events</a><button class="nav-toggle" type="button" aria-expanded="false" aria-controls="nav-sub-2" aria-label="Submenu Events">`,
		`<ul class="nav-sub" id="nav-sub-2">`, `<li><a href="/events/archive" aria-current="page">Archive</a></li>`,
	} {
		if !strings.Contains(archive, want) {
			t.Errorf("archive page lacks %q in the navigation", want)
		}
	}
	if !strings.Contains(home, `<li><a href="/events/archive">Archive</a></li>`) {
		t.Error("the dropdown is in the navigation of every page")
	}

	// Responsive images: <picture> with the sources that help (a PNG: lossless WebP; a photo: AVIF and lossy WebP);
	// dimensions take the EXIF rotation into account.
	about := do(live, "GET", "/about", blog).Body.String()
	if !strings.Contains(about, `<picture><source type="image/webp" srcset="/media/about.png?w=320&amp;fmt=webp&amp;v=`) ||
		strings.Contains(about, `srcset="/media/about.png?w=320&amp;fmt=avif`) {
		t.Errorf("a PNG cover must offer a WebP source and no AVIF: %.1500s", about)
	}
	phone := do(live, "GET", "/rotated-demo", blog).Body.String()
	if !strings.Contains(phone, `width="1600" height="900"`) ||
		!strings.Contains(phone, `<picture><source type="image/avif" srcset="/media/rotated.jpg?w=320&amp;fmt=avif&amp;v=`) ||
		!strings.Contains(phone, `<source type="image/webp" srcset="/media/rotated.jpg?w=320&amp;fmt=webp&amp;v=`) {
		t.Errorf("a rotated JPEG is 1600x900 as displayed and offers AVIF and WebP: %.1500s", phone)
	}
	srcset := regexp.MustCompile(`(?s)<figure class="wrap cover">.*?<img src="[^"]*" srcset="([^"]+)"`).FindStringSubmatch(phone)
	if len(srcset) < 2 || !strings.Contains(srcset[1], " 1600w") || strings.Contains(srcset[1], " 1920w") {
		t.Errorf("srcset must offer every allowed width up to the original, never more: %v", srcset)
	}
	var first string
	for _, entry := range strings.Split(srcset[1], ", ") {
		if strings.HasSuffix(entry, " 640w") {
			first = strings.ReplaceAll(strings.TrimSuffix(entry, " 640w"), "&amp;", "&")
		}
	}
	if w := do(live, "GET", first, blog); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("%s: %d", first, w.Code)
	} else if cfg, _, err := image.DecodeConfig(bytes.NewReader(w.Body.Bytes())); err != nil || cfg.Width != 640 || cfg.Height != 360 {
		t.Errorf("the 640px variant of a rotated photo must be 640x360 landscape, got %v %v", cfg, err)
	}
	hello := do(live, "GET", "/posts/hello-camus", blog).Body.String()
	figure := regexp.MustCompile(`(?s)<figure class="wrap cover">.*?</figure>`).FindString(hello)
	if !strings.Contains(figure, `src="/media/cover-hello.svg?v=`) || strings.Contains(figure, "srcset") || strings.Contains(figure, "<picture>") {
		t.Errorf("an SVG cover gets a plain <img> without variants: %s", figure)
	}

	// Assets and media come with cache busting from the release.
	css := regexp.MustCompile(`href="(/assets/css/aurora\.css\?v=[0-9a-f]+)"`).FindStringSubmatch(home)
	js := regexp.MustCompile(`src="(/assets/js/aurora\.js\?v=[0-9a-f]+)"`).FindStringSubmatch(home)
	if css == nil || js == nil {
		t.Fatal("versioned css and js expected")
	}
	for _, u := range [][]string{css, js} {
		if w := do(live, "GET", u[1], blog); w.Code != 200 || w.Body.Len() < 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("%s: %d %v", u[1], w.Code, w.Header())
		}
	}
	if w := do(live, "GET", "/media/cover-hello.svg", blog); w.Code != 200 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("cover: %d %v", w.Code, w.Header())
	}
	// The demo site keeps using the built-in theme, with an image from its own site root.
	if w := do(live, "GET", "/news/hello-camus", host("demo.localtest.me")); w.Code != 200 || !strings.Contains(w.Body.String(), "/media/camus.svg?v=") || strings.Contains(w.Body.String(), "aurora") {
		t.Errorf("demo site: %d", w.Code)
	}

	// Settings: every combination must render cleanly and show up in the HTML.
	set := func(body string) *httptest.ResponseRecorder {
		return do(editorial, "PUT", "/_camus/api/sites/blog/theme/settings", body, blog)
	}
	all := `{"settings":{"site_title":"My Magazine","tagline":"New","accent":"#e11d48","font_pairing":"modern","color_scheme":"dark",` +
		`"columns":"2","measure":60,"hero_image":"","show_hero":false,"show_dates":false,"show_reading_time":false,"footer_text":"Legal notice"}}`
	if w := set(all); w.Code != 200 {
		t.Fatalf("settings: %d %s", w.Code, w.Body)
	}
	pv := do(editorial, "GET", "/", blog).Body.String()
	for _, want := range []string{`data-font="modern"`, `data-scheme="dark"`, "--cols:2", "--accent:#e11d48", "--measure:60ch", "<title>My Magazine</title>", "Legal notice", `content="#e11d48"`} {
		if !strings.Contains(pv, want) {
			t.Errorf("preview lacks %q", want)
		}
	}
	if strings.Contains(pv, `class="hero`) || strings.Contains(do(editorial, "GET", posts[0], blog).Body.String(), "<time") ||
		strings.Contains(do(editorial, "GET", posts[0], blog).Body.String(), "min read") {
		t.Error("show_hero/show_dates/show_reading_time=false must hide hero, date and reading time")
	}
	assertClean(t, "preview with changed settings", pv)
	for _, font := range []string{"editorial", "modern", "classic"} {
		for _, scheme := range []string{"auto", "light", "dark"} {
			for _, cols := range []string{"2", "3", "4"} {
				body := fmt.Sprintf(`{"settings":{"font_pairing":%q,"color_scheme":%q,"columns":%q}}`, font, scheme, cols)
				if w := set(body); w.Code != 200 {
					t.Fatalf("%s: %d %s", body, w.Code, w.Body)
				}
				pg := do(editorial, "GET", "/posts", blog).Body.String()
				if !strings.Contains(pg, `data-font="`+font+`"`) || !strings.Contains(pg, `data-scheme="`+scheme+`"`) || !strings.Contains(pg, "--cols:"+cols) {
					t.Errorf("combination %s/%s/%s not reflected", font, scheme, cols)
				}
				assertClean(t, body, pg)
			}
		}
	}
	for _, bad := range []string{
		`{"settings":{"columns":"7"}}`, `{"settings":{"accent":"red"}}`, `{"settings":{"measure":"much"}}`,
		`{"settings":{"color_scheme":"sepia"}}`, `{"settings":{"show_hero":"maybe"}}`, `{"settings":{"nope":1}}`,
	} {
		if w := set(bad); w.Code != 422 {
			t.Errorf("%s: want 422, got %d", bad, w.Code)
		}
	}

	// Content controls the presentation: list layout, missing navigation, a broken linked model.
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/posts/index.yaml", "type: article-list\ntitle: Posts\nfields:\n  source: /posts\n  layout: list\n  per_page: 12\n", blog)
	if lp := do(editorial, "GET", "/posts", blog).Body.String(); strings.Count(lp, `<article class="row">`) != 12 || strings.Contains(lp, `class="card"`) {
		t.Errorf("layout: list must render rows, not cards: %.400s", lp)
	}
	do(editorial, "DELETE", "/_camus/api/resources/sites/blog/de/_navigation.yaml", "", blog) // it names the English one
	do(editorial, "DELETE", "/_camus/api/resources/sites/blog/_navigation.yaml", "", blog)
	if w := do(editorial, "GET", "/", blog); w.Code != 200 || strings.Contains(w.Body.String(), `<nav class="nav"`) {
		t.Errorf("without a navigation model the page must still render: %d", w.Code)
	}
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/posts/broken.yaml", "type: article\ntitle: [broken", blog)
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/posts/hello-camus.yaml", "type: article\ntitle: Hello\nfields:\n  related: [\"ref:/posts/broken\"]\n", blog)
	if w := do(editorial, "GET", "/posts/hello-camus", blog); w.Code != 200 {
		t.Errorf("an invalid embedded model must not break the page: %d", w.Code)
	}
}

// ---- Image variants ---------------------------------------------------------------------

func gradientJPEG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 255 / w), uint8(y * 255 / h), 120, 255})
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 90})
	return b.Bytes()
}

// halfAndHalfPNG: left half transparent, right half blue.
func halfAndHalfPNG(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := w / 2; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{0, 0, 255, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func animatedGIF() []byte {
	f := image.NewPaletted(image.Rect(0, 0, 40, 40), color.Palette{color.Black, color.White})
	var b bytes.Buffer
	_ = gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{f, f}, Delay: []int{5, 5}})
	return b.Bytes()
}

// exifRotated stores a landscape image upright and marks it with EXIF Orientation=6.
func exifRotated(w, h int) []byte {
	raw := gradientJPEG(h, w) // stored upright: width and height swapped
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	seg := append([]byte("Exif\x00\x00"), tiff...)
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1, byte((len(seg) + 2) >> 8), byte(len(seg) + 2)}
	return append(append(out, seg...), raw[2:]...)
}

func imgInfo(t *testing.T, w *httptest.ResponseRecorder) (image.Config, string) {
	t.Helper()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatalf("response is not a decodable image (%d %s): %v", w.Code, w.Header().Get("Content-Type"), err)
	}
	return cfg, format
}

func TestImageVariants(t *testing.T) {
	env := newEnv(t)
	variantDir := filepath.Join(t.TempDir(), "variants")
	cfg, _ := os.ReadFile(env.cfgPath)
	text := strings.Replace(string(cfg), "media: {max_upload_bytes: 4096}",
		fmt.Sprintf("media: {max_upload_bytes: 8388608, variants: {dir: %q}}", variantDir), 1)
	if text == string(cfg) {
		t.Fatal("test config not patched")
	}
	_ = os.WriteFile(env.cfgPath, []byte(text), 0o644)
	editorial := env.handler("editorial")

	photo, logo, gifData := gradientJPEG(1600, 900), halfAndHalfPNG(800, 400), animatedGIF()
	for p, body := range map[string][]byte{
		"media/photo.jpg": photo, "media/logo.png": logo, "media/phone.jpg": exifRotated(1200, 600), "media/anim.gif": gifData,
		"media/flat.svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`), "media/clip.mp4": bytes.Repeat([]byte("v"), 3000),
	} {
		if w := do(editorial, "PUT", "/_camus/api/sites/demo/media/"+p, string(body), asEditor); w.Code != 201 {
			t.Fatalf("upload %s: %d %s", p, w.Code, w.Body)
		}
	}
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml", "type: article\ntitle: A\nfields:\n  image: ref:/media/photo.jpg\n", asEditor)

	// Editorial UI: variants also work without a release (the version comes from the file), never cacheable.
	if w := do(editorial, "GET", "/media/photo.jpg?w=640", asEditor); w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("editorial variant: %d %v", w.Code, w.Header())
	} else if cfg, _ := imgInfo(t, w); cfg.Width != 640 || cfg.Height != 360 {
		t.Errorf("editorial variant size: %v", cfg)
	}

	rel := publish(t, editorial, "pictures")
	live := env.handler("live")
	eventually(t, "live serves release", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") == rel })
	ver := regexp.MustCompile(`src="/media/photo\.jpg\?v=([0-9a-f]+)"`).FindStringSubmatch(do(live, "GET", "/news/a").Body.String())

	// --- Sizes, formats, caching ----------------------------------------------------------
	v640 := do(live, "GET", "/media/photo.jpg?w=640")
	if cfg, format := imgInfo(t, v640); v640.Code != 200 || format != "jpeg" || cfg.Width != 640 || cfg.Height != 360 ||
		v640.Header().Get("Content-Type") != "image/jpeg" || v640.Header().Get("ETag") == "" || v640.Header().Get("Vary") != "" {
		t.Errorf("640px jpeg: %d %v %s %v", v640.Code, cfg, format, v640.Header())
	}
	if v640.Body.Len() >= len(photo)/2 {
		t.Errorf("a 640px variant must be much smaller than the original (%d vs %d)", v640.Body.Len(), len(photo))
	}
	if ver != nil {
		if im := do(live, "GET", "/media/photo.jpg?w=640&v="+ver[1]); !strings.Contains(im.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("a matching ?v must make the variant immutable: %v", im.Header())
		}
	}
	if c := do(live, "GET", "/media/photo.jpg?w=640", func(r *http.Request) { r.Header.Set("If-None-Match", v640.Header().Get("ETag")) }); c.Code != 304 {
		t.Errorf("conditional request for a variant: want 304, got %d", c.Code)
	}
	if other := do(live, "GET", "/media/photo.jpg?w=800"); other.Header().Get("ETag") == v640.Header().Get("ETag") {
		t.Error("each variant needs its own ETag")
	}
	if rg := do(live, "GET", "/media/photo.jpg?w=640", func(r *http.Request) { r.Header.Set("Range", "bytes=0-9") }); rg.Code != 206 || rg.Body.Len() != 10 ||
		rg.Header().Get("Content-Range") != fmt.Sprintf("bytes 0-9/%d", v640.Body.Len()) {
		t.Errorf("range on a variant: %d %v", rg.Code, rg.Header())
	}
	if hd := do(live, "HEAD", "/media/photo.jpg?w=640"); hd.Code != 200 || hd.Body.Len() != 0 || hd.Header().Get("Content-Length") != fmt.Sprint(v640.Body.Len()) {
		t.Errorf("HEAD on a variant: %d %v", hd.Code, hd.Header())
	}
	// Never upscale: equal width or wider, same format = original, unchanged.
	for _, q := range []string{"?w=1600", "?w=1920", "?v=whatever&release=r1"} {
		if o := do(live, "GET", "/media/photo.jpg"+q); !bytes.Equal(o.Body.Bytes(), photo) || o.Code != 200 {
			t.Errorf("%s must deliver the original bytes (%d, %d bytes)", q, o.Code, o.Body.Len())
		}
	}
	// Explicit format: lossless WebP even from JPEG when explicitly requested.
	wp := do(live, "GET", "/media/photo.jpg?w=320&fmt=webp")
	if img, err := webp.DecodeConfig(bytes.NewReader(wp.Body.Bytes())); err != nil || img.Width != 320 || wp.Header().Get("Content-Type") != "image/webp" {
		t.Errorf("explicit webp: %v %v", err, wp.Header())
	}

	// --- PNG: WebP by negotiation, transparency is kept ------------------------------------
	pw := do(live, "GET", "/media/logo.png?w=320", func(r *http.Request) { r.Header.Set("Accept", "image/avif,image/webp,*/*") })
	pp := do(live, "GET", "/media/logo.png?w=320", func(r *http.Request) { r.Header.Set("Accept", "image/png,*/*") })
	if pw.Header().Get("Content-Type") != "image/webp" || pp.Header().Get("Content-Type") != "image/png" ||
		pw.Header().Get("Vary") != "Accept" || pp.Header().Get("Vary") != "Accept" || pw.Header().Get("ETag") == pp.Header().Get("ETag") {
		t.Errorf("negotiation: webp=%v png=%v", pw.Header(), pp.Header())
	}
	for name, w := range map[string]*httptest.ResponseRecorder{"webp": pw, "png": pp} {
		var img image.Image
		var err error
		if name == "webp" {
			img, err = webp.Decode(bytes.NewReader(w.Body.Bytes()))
		} else {
			img, err = png.Decode(bytes.NewReader(w.Body.Bytes()))
		}
		if err != nil {
			t.Fatal(name, err)
		}
		if _, _, _, a := img.At(10, 100).RGBA(); a != 0 {
			t.Errorf("%s: the transparent half must stay transparent", name)
		}
		if _, _, _, a := img.At(300, 100).RGBA(); a>>8 < 250 {
			t.Errorf("%s: the opaque half must stay opaque", name)
		}
	}
	// EXIF: a photo stored upright is delivered in landscape.
	if ph := do(live, "GET", "/media/phone.jpg?w=640"); func() bool { c, _ := imgInfo(t, ph); return c.Width != 640 || c.Height != 320 }() {
		t.Errorf("the rotated photo must come out as 640x320 landscape")
	}

	// --- Invalid and not convertible -----------------------------------------------------
	for q, want := range map[string]int{"?w=641": 400, "?w=0": 400, "?w=abc": 400, "?w=99999": 400, "?w=640&fmt=gif": 400, "?fmt=bmp": 400} {
		if w := do(live, "GET", "/media/photo.jpg"+q); w.Code != want {
			t.Errorf("photo.jpg%s: want %d, got %d", q, want, w.Code)
		}
	}
	if w := do(live, "GET", "/media/missing.jpg?w=640"); w.Code != 404 {
		t.Errorf("missing file: %d", w.Code)
	}
	if g := do(live, "GET", "/media/anim.gif?w=320"); !bytes.Equal(g.Body.Bytes(), gifData) || g.Header().Get("Content-Type") != "image/gif" {
		t.Errorf("an animated gif must come back untouched")
	}
	for _, p := range []string{"flat.svg", "clip.mp4"} { // Parameters have no effect here, invalid ones neither
		if w := do(live, "GET", "/media/"+p+"?w=641&fmt=zzz"); w.Code != 200 {
			t.Errorf("%s: parameters must be ignored, got %d", p, w.Code)
		}
	}

	// --- Persistence and audit ---------------------------------------------------------------
	if files, _ := filepath.Glob(filepath.Join(variantDir, "*", "*")); len(files) < 5 {
		t.Errorf("computed variants must be stored in the directory, found %d", len(files))
	}
	audit := env.handler("audit")
	if w := do(audit, "GET", "/media/photo.jpg?w=640&release="+rel, asEditor); w.Code != 200 || w.Header().Get("X-Camus-Release") != rel {
		t.Errorf("audit variant: %d %v", w.Code, w.Header())
	}
}

// Without a variants service (switched off) everything stays as it was: parameters are ignored.
func TestImageVariantsCanBeDisabled(t *testing.T) {
	env := newEnv(t)
	cfg, _ := os.ReadFile(env.cfgPath)
	_ = os.WriteFile(env.cfgPath, []byte(strings.Replace(string(cfg), "media: {max_upload_bytes: 4096}", "media: {max_upload_bytes: 8388608, variants: {disabled: true}}", 1)), 0o644)
	editorial := env.handler("editorial")
	photo := gradientJPEG(1600, 900)
	do(editorial, "PUT", "/_camus/api/sites/demo/media/media/photo.jpg", string(photo), asEditor) // route …/media/ + path "media/photo.jpg"
	if w := do(editorial, "GET", "/media/photo.jpg?w=640", asEditor); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), photo) {
		t.Errorf("disabled variants must serve the original: %d", w.Code)
	}
	if w := do(editorial, "GET", "/media/photo.jpg?w=641", asEditor); w.Code != 200 {
		t.Errorf("disabled variants must not validate parameters: %d", w.Code)
	}
}

// ---- Overview of changes ----------------------------------------------------------------

type changesBody struct {
	Base    string `json:"base"`
	Against string `json:"against"`
	Total   struct{ Added, Modified, Deleted int }
	Groups  []struct {
		Scope   string
		Publish map[string]any
		Added   int
		Parts   []struct{ Path string }
	}
	Changes []struct{ Path, Kind, Type, Title, URL string }
}

func getChanges(t *testing.T, h http.Handler, target string, opts ...any) (changesBody, *httptest.ResponseRecorder) {
	t.Helper()
	w := do(h, "GET", target, append([]any{asEditor}, opts...)...)
	var b changesBody
	_ = json.Unmarshal(w.Body.Bytes(), &b)
	return b, w
}

func TestChangesAPI(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	if w := do(editorial, "GET", "/_camus/api/changes"); w.Code != 401 {
		t.Errorf("anonymous: want 401, got %d", w.Code)
	}

	// Nothing published yet: everything is new (hidden "_shared" pages belong to the release too, and so do the
	// definitions of the sites).
	changes, w := getChanges(t, editorial, "/_camus/api/changes")
	if w.Code != 200 || changes.Base != "" || changes.Total.Added != 6 || changes.Total.Modified+changes.Total.Deleted != 0 {
		t.Fatalf("before the first publish: %d %+v", w.Code, changes)
	}
	rel := publish(t, editorial, "Start")
	if changes, _ = getChanges(t, editorial, "/_camus/api/changes"); changes.Base != rel || changes.Total.Added+changes.Total.Modified+changes.Total.Deleted != 0 || len(changes.Groups) != 0 {
		t.Fatalf("right after a publish nothing differs: %+v", changes)
	}
	if _, err := os.Stat(filepath.Join(env.releases, "hashcache.json")); err != nil {
		t.Errorf("the hash cache must be persisted next to the releases: %v", err)
	}

	// Changes in both sites.
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml", "type: article\ntitle: Article A new\nfields:\n  teaser: x\n", asEditor)
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog new\n", asEditor)
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/new.yaml", "type: page\ntitle: New page\n", asEditor)
	changes, _ = getChanges(t, editorial, "/_camus/api/changes")
	if changes.Total.Added != 1 || changes.Total.Modified != 2 || len(changes.Groups) != 2 || changes.Groups[0].Scope != "site:blog" || changes.Groups[1].Scope != "site:demo" {
		t.Fatalf("changes: %+v", changes)
	}
	if sites := changes.Groups[0].Publish["sites"].([]any); sites[0] != "blog" || len(changes.Groups[0].Parts) != 2 {
		t.Errorf("each group offers the body for a partial publish: %+v", changes.Groups[0])
	}
	var titles []string
	for _, c := range changes.Changes {
		titles = append(titles, c.Kind+":"+c.Title+":"+c.URL)
	}
	if got := strings.Join(titles, " | "); got != "modified:Blog new:/ | added:New page:/new | modified:Article A new:/news/a" {
		t.Errorf("titles and public URLs for the editors: %s", got)
	}
	if w := do(editorial, "GET", "/_camus/api/changes?format=text", asEditor); !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") ||
		!strings.Contains(w.Body.String(), "M  /sites/demo/news/a.yaml  (Article A new)") || !strings.Contains(w.Body.String(), `publish map[sites:[blog]]`) ||
		!strings.HasPrefix(w.Body.String(), "working tree against ") || !strings.Contains(w.Body.String(), " added, ") { // the API answers in English
		t.Errorf("text format: %s", w.Body)
	}
	if _, w := getChanges(t, editorial, "/_camus/api/changes?against=missing"); w.Code != 404 {
		t.Errorf("unknown release: %d", w.Code)
	}
	if b, w := getChanges(t, editorial, "/_camus/api/changes?rescan=true"); w.Code != 200 || b.Total.Added+b.Total.Modified != 3 {
		t.Errorf("rescan: %d %+v", w.Code, b.Total)
	}
	if b, _ := getChanges(t, editorial, "/_camus/api/changes?limit=1"); len(b.Changes) != 1 || b.Total.Added+b.Total.Modified != 3 {
		t.Errorf("limit shortens the list, not the counts: %+v", b)
	}

	// Dry run: shows what would happen, and does nothing.
	releasesBefore := do(editorial, "GET", "/_camus/api/releases", asEditor).Body.String()
	w = do(editorial, "POST", "/_camus/api/publish", `{"sites":["blog"],"dry_run":true}`, asEditor)
	var dry struct {
		DryRun bool        `json:"dry_run"`
		Valid  bool        `json:"valid"`
		Diff   changesBody `json:"diff"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &dry)
	if w.Code != 200 || !dry.DryRun || !dry.Valid || dry.Diff.Total.Added != 1 || dry.Diff.Total.Modified != 1 {
		t.Fatalf("dry run: %d %s", w.Code, w.Body)
	}
	if do(editorial, "GET", "/_camus/api/releases", asEditor).Body.String() != releasesBefore {
		t.Error("a dry run must not create a release")
	}
	if live := env.handler("live"); do(live, "GET", "/", host("blog.test")).Header().Get("X-Camus-Release") != rel {
		t.Error("a dry run must not change what is live")
	}
	// … and reports problems like the real publish.
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/new.yaml", "type: page\ntitle: New page\nfields: {body: 'ref:/missing'}\n", asEditor)
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites":["blog"],"dry_run":true}`, asEditor); w.Code != 422 || !strings.Contains(w.Body.String(), "/missing") {
		t.Errorf("dry run must report a broken link: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites":["blog"]}`, asEditor); w.Code != 422 {
		t.Errorf("…and so must the real publish: %d", w.Code)
	}
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/new.yaml", "type: page\ntitle: New page\n", asEditor)
	if w := do(editorial, "POST", "/_camus/api/publish", `{"paths":["/sites/demo/index.yaml"],"dry_run":true}`, asEditor); w.Code != 409 {
		t.Errorf("a selection without changes: want 409, got %d", w.Code)
	}

	// Use the proposal of the group. Afterwards only the demo site remains.
	w = do(editorial, "POST", "/_camus/api/publish", `{"message":"only the blog","sites":["blog"]}`, asEditor)
	var pub struct{ ID string }
	_ = json.Unmarshal(w.Body.Bytes(), &pub)
	if w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	changes, _ = getChanges(t, editorial, "/_camus/api/changes")
	if len(changes.Groups) != 1 || changes.Groups[0].Scope != "site:demo" || changes.Base != pub.ID {
		t.Errorf("after publishing the blog group only the demo changes remain: %+v", changes)
	}
	// What did this release change (audit)?
	rc, w := getChanges(t, editorial, "/_camus/api/releases/"+pub.ID+"/changes")
	if w.Code != 200 || rc.Base != rel || rc.Against != pub.ID || rc.Total.Added != 1 || rc.Total.Modified != 1 {
		t.Errorf("release changes: %d %+v", w.Code, rc)
	}
	if _, w := getChanges(t, editorial, "/_camus/api/releases/missing/changes"); w.Code != 404 {
		t.Errorf("unknown release: %d", w.Code)
	}
}

// ---- Editorial UI: backend ----------------------------------------------------------

func decodeJSON(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("not JSON (%d): %s", w.Code, w.Body)
	}
}

func TestUIModelEndpoints(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const path = "/_camus/api/models/sites/demo/news/a.yaml"

	var me struct {
		User  string
		Roles []string
		Admin bool
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asAdmin), &me)
	if me.User != "root" || !me.Admin {
		t.Errorf("me: %+v", me)
	}

	var doc struct {
		Path, Site, Version, URL, Type, Title, YAML string
		Hidden                                      bool
		Data                                        json.RawMessage
	}
	decodeJSON(t, do(editorial, "GET", path, asEditor), &doc)
	if doc.Site != "demo" || doc.Version == "" || doc.URL != "/news/a" || doc.Type != "article" || doc.Title != "Article A" || doc.Hidden ||
		!strings.Contains(doc.YAML, "Teaser A") || !strings.HasPrefix(string(doc.Data), `{"type":"article","title":"Article A","fields":{"teaser":"Teaser A"}}`) {
		t.Errorf("model document: %+v", doc)
	}
	if w := do(editorial, "GET", "/_camus/api/models/sites/demo/_shared/x.yaml", asEditor); !strings.Contains(w.Body.String(), `"hidden":true`) {
		t.Errorf("a model below an underscore directory is hidden: %s", w.Body)
	}
	for p, want := range map[string]int{"/_camus/api/models/sites/demo/news/missing.yaml": 404, "/_camus/api/models/themes/x/theme.yaml": 400, "/_camus/api/models/sites/demo/media.png": 400} {
		if w := do(editorial, "GET", p, asEditor); w.Code != want {
			t.Errorf("%s: want %d, got %d", p, want, w.Code)
		}
	}
	// A file with broken YAML can still be loaded (to repair it).
	env.write("sites/demo/news/broken.yaml", "type: article\ntitle: [open\n")
	var broken struct {
		ParseError string `json:"parse_error"`
		YAML       string
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/news/broken.yaml", asEditor), &broken)
	if broken.ParseError == "" || !strings.Contains(broken.YAML, "open") {
		t.Errorf("a broken model must still be editable: %+v", broken)
	}

	// Saving from the form (ordered JSON): order and unknown fields stay.
	body := `{"version":"` + doc.Version + `","data":{"type":"article","title":"New","extra":"stays","fields":{"zebra":1,"alpha":true,"teaser":"Teaser A"}}}`
	w := do(editorial, "PUT", path, body, asEditor)
	var saved struct{ Version, URL, YAML string }
	decodeJSON(t, w, &saved)
	if w.Code != 200 || saved.Version == "" || saved.Version == doc.Version || saved.URL != "/news/a" ||
		strings.Index(saved.YAML, "zebra") > strings.Index(saved.YAML, "alpha") || !strings.Contains(saved.YAML, "extra: stays") {
		t.Fatalf("save from the form: %d %s", w.Code, w.Body)
	}
	if on, _ := os.ReadFile(filepath.Join(env.content, "sites/demo/news/a.yaml")); !strings.Contains(string(on), "title: New") {
		t.Errorf("file on disk: %s", on)
	}

	// Conflict: the same base version once more = somebody else was faster.
	w = do(editorial, "PUT", path, `{"version":"`+doc.Version+`","yaml":"type: article\ntitle: Second\n"}`, asEditor)
	var conflict struct {
		Conflict, YAML, Version string
	}
	decodeJSON(t, w, &conflict)
	if w.Code != 409 || conflict.Conflict != "changed" || !strings.Contains(conflict.YAML, "title: New") || conflict.Version != saved.Version {
		t.Errorf("stale version must be refused with the current content: %d %s", w.Code, w.Body)
	}
	// With the current version it works, and without a version (deliberate overwriting) too.
	if w := do(editorial, "PUT", path, `{"version":"`+saved.Version+`","yaml":"type: article\ntitle: Third\n"}`, asEditor); w.Code != 200 {
		t.Errorf("current version: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", path, `{"yaml":"type: article\ntitle: Forced\n"}`, asEditor); w.Code != 200 {
		t.Errorf("overwrite without a version: %d", w.Code)
	}

	// Creating: never overwrite.
	const fresh = "/_camus/api/models/sites/demo/news/new.yaml"
	if w := do(editorial, "PUT", fresh, `{"create":true,"yaml":"type: article\ntitle: Fresh\n"}`, asEditor); w.Code != 200 {
		t.Errorf("create: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", fresh, `{"create":true,"yaml":"type: article\ntitle: Again\n"}`, asEditor); w.Code != 409 || !strings.Contains(w.Body.String(), `"conflict":"exists"`) {
		t.Errorf("create over an existing page: %d %s", w.Code, w.Body)
	}
	// Invalid and wrong.
	for name, tc := range map[string]struct {
		body string
		want int
	}{
		"no type":           {`{"yaml":"title: without a type\n"}`, 422},
		"broken yaml":       {`{"yaml":"type: [open\n"}`, 422},
		"both":              {`{"yaml":"type: a\ntitle: b\n","data":{"type":"a"}}`, 400},
		"neither":           {`{}`, 400},
		"data not object":   {`{"data":[1,2]}`, 400},
		"invalid json":      {`{"data":`, 400},
		"deleted meanwhile": {`{"version":"v-missing","yaml":"type: a\ntitle: b\n"}`, 409},
	} {
		target := path
		if name == "deleted meanwhile" {
			target = "/_camus/api/models/sites/demo/news/gone.yaml"
		}
		if w := do(editorial, "PUT", target, tc.body, asEditor); w.Code != tc.want {
			t.Errorf("%s: want %d, got %d %s", name, tc.want, w.Code, w.Body)
		}
	}
	if w := do(editorial, "PUT", "/_camus/api/models/themes/x/theme.yaml", `{"yaml":"a: b"}`, asEditor); w.Code != 400 {
		t.Errorf("only models inside sites: %d", w.Code)
	}
	if w := do(editorial, "PUT", path, `{"yaml":"type: a\ntitle: b\n"}`); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}

	// Conversion without saving.
	var conv struct {
		Data       json.RawMessage `json:"data"`
		YAML       string          `json:"yaml"`
		ParseError string          `json:"parse_error"`
	}
	decodeJSON(t, do(editorial, "POST", "/_camus/api/convert", `{"yaml":"b: 1\na: [x, y]\n"}`, asEditor), &conv)
	if string(conv.Data) != `{"b":1,"a":["x","y"]}` {
		t.Errorf("yaml → json keeps the order: %s", conv.Data)
	}
	conv.YAML = ""
	decodeJSON(t, do(editorial, "POST", "/_camus/api/convert", `{"data":{"b":1,"a":["x","y"]}}`, asEditor), &conv)
	if !strings.HasPrefix(conv.YAML, "b: 1\na:\n") {
		t.Errorf("json → yaml keeps the order: %q", conv.YAML)
	}
	conv.ParseError = ""
	decodeJSON(t, do(editorial, "POST", "/_camus/api/convert", `{"yaml":"a: [open"}`, asEditor), &conv)
	if conv.ParseError == "" {
		t.Error("a YAML error is reported, not thrown")
	}
}

func TestUILists(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	up := func(p, body string) {
		if w := do(editorial, "PUT", "/_camus/api/sites/demo/media/"+p, body, asEditor); w.Code != 201 {
			t.Fatalf("upload %s: %d %s", p, w.Code, w.Body)
		}
	}
	up("media/pic.png", string(tinyPNG()))
	up("media/clip.mp4", "video data")
	env.write("sites/demo/_private/secret.png", "x")

	var sites []struct {
		Name, Root, Theme string
		Hosts, Types      []string
		Default           bool
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites", asEditor), &sites)
	if len(sites) != 2 || sites[0].Name != "demo" || !sites[0].Default || sites[0].Theme != "camus-default" || sites[0].Hosts[0] != "demo.test" ||
		strings.Join(sites[0].Types, ",") != "accessibility-statement,account,article,article-list,event,event-list,form,page,pattern,redirect,search,subscribe,venue" {
		t.Errorf("sites: %+v", sites)
	}

	var pages []struct {
		Path, Rel, Type, Title, URL string
		Record                      bool
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/pages", asEditor), &pages)
	// a page in a folder starting with "_" is a record, which references may name; the settings of the site and its
	// navigation are none
	if len(pages) != 3 || pages[0].URL != "/" || pages[0].Record || pages[1].URL != "/_shared/x" || !pages[1].Record ||
		pages[2].URL != "/news/a" || pages[2].Title != "Article A" || pages[2].Record {
		t.Errorf("pages (hidden ones excluded, records marked): %+v", pages)
	}
	var media []struct {
		Path, Resource, Kind string
		Size                 int64
		Raster               bool
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/media", asEditor), &media)
	if len(media) != 2 || media[0].Path != "/media/clip.mp4" || media[0].Kind != "video" || media[0].Raster ||
		media[1].Path != "/media/pic.png" || media[1].Kind != "image" || !media[1].Raster || media[1].Size == 0 {
		t.Errorf("media (hidden dirs excluded): %+v", media)
	}

	// Every folder, empty ones too, with what lies directly in it.
	up("media/events/poster.png", string(tinyPNG()))
	if w := do(editorial, "POST", "/_camus/api/folders", `{"path":"/sites/demo/media/empty"}`,
		asEditor); w.Code != 201 {
		t.Fatalf("create folder: %d %s", w.Code, w.Body)
	}
	var folders []struct {
		Path         string
		Pages, Media int
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/folders", asEditor), &folders)
	if got := fmt.Sprint(folders); got != "[{/ 0 0} {/media 0 2} {/media/empty 0 0} {/media/events 0 1} {/news 1 0}]" {
		t.Errorf("folders (hidden ones excluded): %s", got)
	}
	for _, p := range []string{"/_camus/api/sites/missing/pages", "/_camus/api/sites/missing/media"} {
		if w := do(editorial, "GET", p, asEditor); w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
}

func TestUIPreview(t *testing.T) {
	env := newEnv(t)
	env.write("sites/blog/about.yaml", "type: page\ntitle: About the blog\n")
	editorial := env.handler("editorial")
	cookieOf := func(w *httptest.ResponseRecorder) string {
		for _, c := range w.Result().Cookies() {
			if c.Name == "camus_site" {
				return c.Value
			}
		}
		return ""
	}
	// The preview chooses the site explicitly, independent of the host.
	w := do(editorial, "GET", "/_camus/preview/blog/", asEditor)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Blog") || cookieOf(w) != "blog" {
		t.Fatalf("preview of the blog: %d cookie=%q %s", w.Code, cookieOf(w), w.Body)
	}
	if w := do(editorial, "GET", "/_camus/preview/demo/news/a", asEditor); !strings.Contains(w.Body.String(), "Article A") || cookieOf(w) != "demo" {
		t.Errorf("preview of the demo site: %d", w.Code)
	}
	// With the cookie, links and assets inside the preview page resolve to the same site.
	withCookie := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_site", Value: "blog"}) }
	if w := do(editorial, "GET", "/about", asEditor, withCookie, host("editor.internal")); !strings.Contains(w.Body.String(), "About the blog") { // unknown host, like localhost
		t.Errorf("the cookie selects the site for follow-up requests: %s", w.Body)
	}
	// The root of such a host is the UI, cookie or not: localhost opens the editorial UI, not the site previewed last.
	for _, method := range []string{"GET", "HEAD"} {
		if w := do(editorial, method, "/", asEditor, withCookie, host("editor.internal")); w.Code != http.StatusFound || w.Header().Get("Location") != "/_camus/ui/" {
			t.Errorf("%s of the root of an unknown host opens the UI: %d %q", method, w.Code, w.Header().Get("Location"))
		}
	}
	if w := do(editorial, "GET", "/", asEditor, withCookie, host("demo.test")); w.Code != 200 || strings.Contains(w.Body.String(), "<h1>Blog</h1>") {
		t.Errorf("a host that is explicitly assigned to a site wins over the cookie: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/news/a", asEditor, func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_site", Value: "missing"}) }); !strings.Contains(w.Body.String(), "Article A") {
		t.Errorf("an unknown cookie value is ignored: %s", w.Body)
	}
	if w := do(editorial, "GET", "/_camus/preview/blog/", asEditor, host("editor.internal")); w.Code != 200 {
		t.Errorf("the root of the preview is the site's: %d", w.Code)
	}
	if w := do(env.handler("live"), "GET", "/", host("editor.internal")); w.Code == http.StatusFound {
		t.Errorf("the live server has no UI to lead to: %d %q", w.Code, w.Header().Get("Location"))
	}
	// The cookie only comes with HTML (images from another site must not switch the page preview).
	do(editorial, "PUT", "/_camus/api/sites/blog/media/media/pic.png", string(tinyPNG()), asEditor)
	if w := do(editorial, "GET", "/_camus/preview/blog/media/pic.png", asEditor); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || cookieOf(w) != "" {
		t.Errorf("media preview: %d %v cookie=%q", w.Code, w.Header(), cookieOf(w))
	}
	if w := do(editorial, "GET", "/_camus/preview/missing/", asEditor); w.Code != 404 {
		t.Errorf("unknown site: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/preview/blog/"); w.Code != 401 {
		t.Errorf("preview needs the editor role: %d", w.Code)
	}
	// Live has neither a preview nor a UI nor any effect of the cookie.
	live := env.handler("live")
	for _, p := range []string{"/_camus/preview/blog/", "/_camus/ui/"} {
		if w := do(live, "GET", p); w.Code != 404 {
			t.Errorf("live must not serve %s: %d", p, w.Code)
		}
	}
}

// The editorial UI often runs on a host that belongs to another site (localhost → demo). The preview of the blog must
// still load the blog's stylesheet, images and pages: its links stay under /_camus/preview/blog, where the host does
// not count.
func TestUIPreviewLinksStayOnSite(t *testing.T) {
	env := newEnv(t)
	env.write("sites/blog/index.yaml", "type: article-list\ntitle: Blog\nfields:\n  source: /posts\n")
	env.write("sites/blog/posts/x.yaml", "type: article\ntitle: Post X\nfields:\n  image: ref:/media/pic.png\n")
	editorial := env.handler("editorial")
	do(editorial, "PUT", "/_camus/api/sites/blog/media/media/pic.png", string(tinyPNG()), asEditor)

	// do sends every request to demo.test, a host that is explicitly assigned to the demo site.
	page := do(editorial, "GET", "/_camus/preview/blog/?camus-view=plain", asEditor).Body.String()
	for _, want := range []string{
		`href="/_camus/preview/blog/assets/css/screen.css?`, `<a class="site" href="/_camus/preview/blog/">blog</a>`,
		`href="/_camus/preview/blog/posts/x"`, `src="/_camus/preview/blog/media/pic.png`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("preview lacks %s:\n%s", want, page)
		}
	}
	links := regexp.MustCompile(`(?:href|src)="(/[^"#]*)"`).FindAllStringSubmatch(page, -1)
	if len(links) == 0 {
		t.Fatal("no links in the preview")
	}
	for _, m := range links {
		target := html.UnescapeString(m[1])
		if !strings.HasPrefix(target, "/_camus/preview/blog/") {
			t.Errorf("link leaves the preview: %s", target)
			continue
		}
		if w := do(editorial, "GET", target, asEditor); w.Code != 200 {
			t.Errorf("%s: %d %s", target, w.Code, w.Body)
		}
	}
	if w := do(editorial, "GET", "/_camus/preview/blog/posts/x", asEditor); !strings.Contains(w.Body.String(), "Post X") {
		t.Errorf("a page linked from the preview comes from the blog: %s", w.Body)
	}
	// The site's real view keeps its plain links.
	if w := do(editorial, "GET", "/?camus-view=plain", asEditor, host("blog.test")); strings.Contains(w.Body.String(), "/_camus/preview") ||
		!strings.Contains(w.Body.String(), `href="/posts/x"`) {
		t.Errorf("the real view must not carry the preview prefix: %s", w.Body)
	}
}

func TestUIStaticAndCSRF(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	if w := do(editorial, "GET", "/_camus/ui/"); w.Code != 401 {
		t.Errorf("the UI needs login: %d", w.Code)
	}
	w := do(editorial, "GET", "/_camus/ui/", asEditor)
	csp := w.Header().Get("Content-Security-Policy")
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || !strings.Contains(w.Body.String(), "<title>") ||
		!strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
		t.Errorf("index: %d csp=%q", w.Code, csp)
	}
	if c := do(editorial, "GET", "/_camus/ui/", asEditor, func(r *http.Request) { r.Header.Set("If-None-Match", w.Header().Get("ETag")) }); c.Code != 304 {
		t.Errorf("conditional: %d", c.Code)
	}
	if w := do(editorial, "GET", "/_camus/ui", asEditor); w.Code != 302 || w.Header().Get("Location") != "/_camus/ui/" {
		t.Errorf("redirect: %d %v", w.Code, w.Header())
	}
	for p, want := range map[string]int{"/_camus/ui/missing.js": 404, "/_camus/ui/../../etc/passwd": 404} {
		if w := do(editorial, "GET", p, asEditor); w.Code != want && !isCleanPathRedirect(w.Code) && w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}

	// CSRF: writing requests from a foreign origin are rejected; curl and the UI work.
	put := func(opts ...any) int {
		args := append([]any{`{"yaml":"type: article\ntitle: CSRF\n"}`, asEditor}, opts...)
		return do(editorial, "PUT", "/_camus/api/models/sites/demo/news/a.yaml", args...).Code
	}
	hdr := func(k, v string) func(*http.Request) { return func(r *http.Request) { r.Header.Set(k, v) } }
	for name, tc := range map[string]struct {
		opts []any
		want int
	}{
		"curl (no browser headers)":       {nil, 200},
		"same-origin fetch":               {[]any{hdr("Sec-Fetch-Site", "same-origin")}, 200},
		"cross-site fetch":                {[]any{hdr("Sec-Fetch-Site", "cross-site")}, 403},
		"same-site (other subdomain)":     {[]any{hdr("Sec-Fetch-Site", "same-site")}, 403},
		"old browser, foreign Origin":     {[]any{hdr("Origin", "https://evil.example")}, 403},
		"old browser, own Origin":         {[]any{hdr("Origin", "http://demo.test")}, 200},
		"Origin null":                     {[]any{hdr("Origin", "null")}, 403},
		"behind a proxy (fetch metadata)": {[]any{hdr("Sec-Fetch-Site", "same-origin"), hdr("Origin", "https://editor.example")}, 200},
	} {
		if got := put(tc.opts...); got != tc.want {
			t.Errorf("%s: want %d, got %d", name, tc.want, got)
		}
	}
	// Reading requests are never affected; writing media/publish routes are not either.
	if w := do(editorial, "GET", "/_camus/api/me", asEditor, hdr("Sec-Fetch-Site", "cross-site")); w.Code != 200 {
		t.Errorf("reads are not restricted: %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, asEditor, hdr("Sec-Fetch-Site", "cross-site")); w.Code != 403 {
		t.Errorf("publish from another site: %d", w.Code)
	}
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/news/a.yaml", "", asEditor, hdr("Origin", "https://evil.example")); w.Code != 403 {
		t.Errorf("delete from another origin: %d", w.Code)
	}
}

func TestListsAreNeverNull(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	for _, p := range []string{"/_camus/api/releases", "/_camus/api/activations"} {
		if w := do(editorial, "GET", p, asEditor); strings.TrimSpace(w.Body.String()) != "[]" {
			t.Errorf("%s without any release must be [], got %s", p, w.Body)
		}
	}
}

// ---- Direct editing: backend ------------------------------------------------------------------

func TestPatchModelEndpoint(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const file = "sites/demo/news/commented.yaml"
	const path = "/_camus/api/models/sites/demo/news/commented.yaml"
	env.write(file, "# Head comment\ntype: article   # Type\ntitle: Old  # Title\nmeta:\n  tags: [a, b]  # Keywords\nfields:\n  teaser: Short\n  # before the text\n  body: |\n    one\n\n    two\n  cta: {label: A, url: \"ref:/\"}\n")

	var before struct{ Version string }
	decodeJSON(t, do(editorial, "GET", path, asEditor), &before)

	w := do(editorial, "PATCH", path, `{"version":"`+before.Version+`","set":[{"path":"title","value":"New: with a colon"},{"path":"fields.body","value":"Paragraph\n\n## Heading\n\n- a\n- b"}]}`, asEditor)
	var res struct {
		Version, YAML string
		Preserved     bool `json:"comments_preserved"`
	}
	decodeJSON(t, w, &res)
	if w.Code != 200 || !res.Preserved || res.Version == before.Version {
		t.Fatalf("patch: %d %s", w.Code, w.Body)
	}
	on := env.read(file)
	for _, keep := range []string{"# Head comment", "type: article   # Type", `title: "New: with a colon"  # Title`, "tags: [a, b]  # Keywords", "# before the text", `cta: {label: A, url: "ref:/"}`, "  teaser: Short\n"} {
		if !strings.Contains(on, keep) {
			t.Errorf("must stay untouched: %q in\n%s", keep, on)
		}
	}
	if !strings.Contains(on, "  body: |\n    Paragraph\n\n    ## Heading\n\n    - a\n    - b\n") {
		t.Errorf("the new block text, with the line break at its end as before:\n%s", on)
	}

	// Conflict: the same base version once more.
	w = do(editorial, "PATCH", path, `{"version":"`+before.Version+`","set":[{"path":"title","value":"Too late"}]}`, asEditor)
	if w.Code != 409 || !strings.Contains(w.Body.String(), `"conflict":"changed"`) || strings.Contains(env.read(file), "Too late") {
		t.Errorf("stale version: %d %s", w.Code, w.Body)
	}

	// A value in {…} notation cannot be replaced without loss: fallback, reported.
	w = do(editorial, "PATCH", path, `{"set":[{"path":"fields.cta.label","value":"B"}]}`, asEditor)
	decodeJSON(t, w, &res)
	if w.Code != 200 || res.Preserved || !strings.Contains(env.read(file), "label: B") || strings.Contains(env.read(file), "# Head comment") {
		t.Errorf("fallback rewrite must be reported (comments are gone): %d preserved=%v\n%s", w.Code, res.Preserved, env.read(file))
	}
	if !strings.Contains(env.read(file), "Paragraph") || strings.Index(env.read(file), "type:") > strings.Index(env.read(file), "title:") {
		t.Errorf("content and order survive the rewrite:\n%s", env.read(file))
	}

	// Invalid, wrong, missing.
	env.write(file, "type: page\ntitle: A\n")
	before2 := env.read(file)
	for name, tc := range map[string]struct {
		body string
		want int
	}{
		"model becomes invalid": {`{"set":[{"path":"type","value":""}]}`, 422},
		"unreachable path":      {`{"set":[{"path":"fields.list.3.x","value":"v"}]}`, 422},
		"bad path":              {`{"set":[{"path":"a..b","value":"v"}]}`, 400},
		"no value":              {`{"set":[{"path":"title"}]}`, 400},
		"empty set":             {`{"set":[]}`, 400},
		"not json":              {`{"set":`, 400},
	} {
		if w := do(editorial, "PATCH", path, tc.body, asEditor); w.Code != tc.want {
			t.Errorf("%s: want %d, got %d %s", name, tc.want, w.Code, w.Body)
		}
		if env.read(file) != before2 {
			t.Errorf("%s: a refused change must not touch the file", name)
		}
	}
	// A missing section is created.
	if w := do(editorial, "PATCH", path, `{"set":[{"path":"fields.body","value":"new"}]}`, asEditor); w.Code != 200 || env.read(file) != "type: page\ntitle: A\nfields:\n  body: new\n" {
		t.Errorf("missing section: %d\n%q", w.Code, env.read(file))
	}
	if w := do(editorial, "PATCH", "/_camus/api/models/sites/demo/news/missing.yaml", `{"set":[{"path":"title","value":"x"}]}`, asEditor); w.Code != 404 {
		t.Errorf("unknown page: %d", w.Code)
	}
	if w := do(editorial, "PATCH", path, `{"set":[{"path":"title","value":"x"}]}`, asEditor, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }); w.Code != 403 {
		t.Errorf("CSRF: %d", w.Code)
	}
	if w := do(editorial, "PATCH", path, `{"set":[{"path":"title","value":"x"}]}`); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}
}

// A value chosen in the page (a date, a choice, a link) that was emptied leaves its field out, as the form does: only
// its lines go.
func TestPatchModelRemovesAnEmptiedField(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const file = "sites/demo/jobs/new.yaml"
	const path = "/_camus/api/models/sites/demo/jobs/new.yaml"
	const page = "type: job   # Type\ntitle: New\nfields:\n  location: Hall\n  deadline: \"2026-11-30\"   # Deadline\n  employment: volunteer\n"
	env.write(file, page)
	w := do(editorial, "PATCH", path, `{"set":[{"path":"fields.deadline","remove":true},{"path":"fields.employment","value":"part-time"}]}`, asEditor)
	var res struct {
		Preserved bool `json:"comments_preserved"`
	}
	decodeJSON(t, w, &res)
	if w.Code != 200 || !res.Preserved || env.read(file) != "type: job   # Type\ntitle: New\nfields:\n  location: Hall\n  employment: part-time\n" {
		t.Fatalf("remove and set: %d %s\n%s", w.Code, w.Body, env.read(file))
	}
	if w := do(editorial, "PATCH", path, `{"set":[{"path":"fields.deadline","remove":true}]}`, asEditor); w.Code != 200 || env.read(file) != "type: job   # Type\ntitle: New\nfields:\n  location: Hall\n  employment: part-time\n" {
		t.Errorf("a field that is not there: %d\n%s", w.Code, env.read(file))
	}
	before := env.read(file)
	for name, body := range map[string]string{
		"the title":         `{"set":[{"path":"title","remove":true}]}`,
		"the type":          `{"set":[{"path":"type","remove":true}]}`,
		"all fields":        `{"set":[{"path":"fields","remove":true}]}`,
		"a list item":       `{"set":[{"path":"fields.related.0","remove":true}]}`,
		"value and removal": `{"set":[{"path":"fields.location","value":"x","remove":true}]}`,
	} {
		if w := do(editorial, "PATCH", path, body, asEditor); w.Code != 400 || env.read(file) != before {
			t.Errorf("%s cannot be removed: %d %s", name, w.Code, w.Body)
		}
	}
}

// A number and yes or no chosen in the page (the number of an episode, whether it is explicit) go into the file as a
// number and as true or false, on the line of their entry, the comments around them kept; only a field of the page or
// of its metadata takes one.
func TestPatchModelSetsANumberAndYesOrNo(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const file = "sites/demo/news/number.yaml"
	const path = "/_camus/api/models/sites/demo/news/number.yaml"
	env.write(file, "type: article   # Type\ntitle: Number\nfields:\n  episode: 1   # Number\n  body: Text\n")
	w := do(editorial, "PATCH", path, `{"set":[{"path":"fields.episode","value":3},{"path":"fields.explicit","value":true},{"path":"fields.ratio","value":1.5}]}`, asEditor)
	var res struct {
		Preserved bool `json:"comments_preserved"`
	}
	decodeJSON(t, w, &res)
	if want := "type: article   # Type\ntitle: Number\nfields:\n  episode: 3   # Number\n  body: Text\n  explicit: true\n  ratio: 1.5\n"; w.Code != 200 || !res.Preserved || env.read(file) != want {
		t.Fatalf("a number, true and a fraction: %d %s\n%s", w.Code, w.Body, env.read(file))
	}
	if w := do(editorial, "PATCH", path, `{"set":[{"path":"fields.explicit","value":false}]}`, asEditor); w.Code != 200 || !strings.Contains(env.read(file), "  explicit: false\n") {
		t.Errorf("false: %d %s\n%s", w.Code, w.Body, env.read(file))
	}
	before := env.read(file)
	for name, body := range map[string]string{
		"a number as the title":  `{"set":[{"path":"title","value":3}]}`,
		"true as the type":       `{"set":[{"path":"type","value":true}]}`,
		"a list item":            `{"set":[{"path":"fields.tags.0","value":3}]}`,
		"an object as the title": `{"set":[{"path":"title","value":{"a":1}}]}`,
		"a list as a value":      `{"set":[{"path":"fields.episode","value":[1]}]}`,
		"entries and a number":   `{"set":[{"path":"fields.episode","value":[{"id":"abcd1"},1]}]}`,
		"no entries":             `{"set":[{"path":"fields.episode","value":[]}]}`,
	} {
		if w := do(editorial, "PATCH", path, body, asEditor); w.Code != 400 || env.read(file) != before {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

// A mapping (the rule of a recurring event, its notes on dates, changed in the page) replaces its entry, its keys in the
// order they come, numbers whole; the other fields stay.
func TestPatchModelSetsAMapping(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const file = "sites/demo/events/course.yaml"
	const path = "/_camus/api/models/sites/demo/events/course.yaml"
	env.write(file, "type: event   # Course\ntitle: Course\nfields:\n  start: \"2030-05-04T10:00\"\n  repeat: {every: week}\n"+
		"  location: Hall\n")
	w := do(editorial, "PATCH", path, `{"set":[{"path":"fields.repeat","value":{"every":"week","interval":2,`+
		`"changes":[{"date":"2030-05-18","cancelled":true}]}},{"path":"fields.date_notes","value":{"2030-05-18":"Closed."}}]}`,
		asEditor)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	saved := env.read(file)
	page, err := model.Parse("/"+file, []byte(saved))
	if err != nil {
		t.Fatal(err)
	}
	rule, err := model.ParseRepeat(page.Fields["repeat"])
	notes, _ := model.ParseDateNotes(page.Fields["date_notes"])
	if err != nil || rule.Interval != 2 || len(rule.Changes) != 1 || !rule.Changes[0].Cancelled || len(notes) != 1 ||
		!strings.Contains(saved, "every: week\n    interval: 2\n") ||
		!strings.Contains(saved, "  location: Hall\n") {
		t.Errorf("%v %v\n%s", rule, err, saved)
	}
}

// A list of texts (a list of references, edited in the page) replaces only the lines of its entry; the comments around
// it stay. Only a field of the page or of its metadata, or of one of its elements, takes a list.
func TestPatchModelSetsAList(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const file = "sites/demo/news/list.yaml"
	const path = "/_camus/api/models/sites/demo/news/list.yaml"
	env.write(file, "type: article   # Type\ntitle: List\nfields:\n  related: [ref:/a, ref:/b]   # old\n  body: Text   # stays\n")
	w := do(editorial, "PATCH", path, `{"set":[{"path":"fields.related","list":["ref:/b","ref:/news/a"]},{"path":"title","value":"New"}]}`, asEditor)
	var res struct {
		Preserved bool `json:"comments_preserved"`
	}
	decodeJSON(t, w, &res)
	if want := "type: article   # Type\ntitle: New\nfields:\n  related: [ref:/b, ref:/news/a]   # old\n  body: Text   # stays\n"; w.Code != 200 || !res.Preserved || env.read(file) != want {
		t.Fatalf("a list replaces its entry: %d %s\n%s", w.Code, w.Body, env.read(file))
	}
	if w := do(editorial, "PATCH", path, `{"set":[{"path":"meta.see","list":["ref:/news/a"]}]}`, asEditor); w.Code != 200 || !strings.HasSuffix(env.read(file), "  body: Text   # stays\nmeta:\n  see:\n    - ref:/news/a\n") {
		t.Errorf("a list in the metadata, with the section: %d %s\n%s", w.Code, w.Body, env.read(file))
	}
	before := env.read(file)
	for name, body := range map[string]string{
		"the title":         `{"set":[{"path":"title","list":["a"]}]}`,
		"a list item":       `{"set":[{"path":"fields.related.0","list":["a"]}]}`,
		"value and list":    `{"set":[{"path":"fields.related","value":"x","list":["a"]}]}`,
		"list and removal":  `{"set":[{"path":"fields.related","list":["a"],"remove":true}]}`,
		"more than 100":     `{"set":[{"path":"fields.related","list":[` + strings.TrimSuffix(strings.Repeat(`"a",`, 101), ",") + `]}]}`,
		"a list of numbers": `{"set":[{"path":"fields.related","list":[1]}]}`,
	} {
		if w := do(editorial, "PATCH", path, body, asEditor); w.Code != 400 || env.read(file) != before {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

// The images of a gallery (a list of references in an element) are set in place, the other elements and comments stay.
func TestPatchModelSetsAListOfAnElement(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const file = "sites/demo/news/gallery.yaml"
	const path = "/_camus/api/models/sites/demo/news/gallery.yaml"
	env.write(file, "type: article\ntitle: Gallery\nfields:\n  elements:\n    - type: text   # stays\n      body: Hello\n    - type: gallery\n      images:\n        - ref:/media/a.jpg\n        - ref:/media/b.jpg\n      ratio: \"4:3\"\n")
	w := do(editorial, "PATCH", path, `{"set":[{"path":"fields.elements.1.images","list":["ref:/media/b.jpg","ref:/media/a.jpg"]}]}`, asEditor)
	var res struct {
		Preserved bool `json:"comments_preserved"`
	}
	decodeJSON(t, w, &res)
	if want := "type: article\ntitle: Gallery\nfields:\n  elements:\n    - type: text   # stays\n      body: Hello\n    - type: gallery\n      images:\n        - ref:/media/b.jpg\n        - ref:/media/a.jpg\n      ratio: \"4:3\"\n"; w.Code != 200 || !res.Preserved || env.read(file) != want {
		t.Fatalf("the list of the element replaces its entry: %d %s\n%s", w.Code, w.Body, env.read(file))
	}
	before := env.read(file)
	if w := do(editorial, "PATCH", path, `{"set":[{"path":"fields.elements.7.images","list":["ref:/media/a.jpg"]}]}`, asEditor); w.Code == 200 || env.read(file) != before {
		t.Errorf("an element that is not there: %d %s\n%s", w.Code, w.Body, env.read(file))
	}
}

func TestDirectEditingIsTheDefaultOnTheEditorialAndNeverLive(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	off := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_edit", Value: "0"}) }

	// Default: at the normal address, without a switch and without a cookie, the page is editable.
	w := do(editorial, "GET", "/news/a", asEditor)
	body := w.Body.String()
	for _, want := range []string{
		`<h1 data-camus-field="title" data-camus-kind="text">Article A</h1>`,
		`data-camus-field="fields.body" data-camus-kind="blocks" data-camus-placeholder="Write text …"`,
		`<link rel="stylesheet" href="/_camus/ui/inline.css"></head>`,
		render.EditorScripts + `</body>`,
		`<meta name="camus-edit" content="`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("edit page misses %q:\n%s", want, body)
		}
	}
	match := regexp.MustCompile(`<meta name="camus-edit" content="([^"]*)">`).FindStringSubmatch(body)
	var info struct {
		Path, Site, Type, Version string
		Active                    bool
	}
	if match == nil || json.Unmarshal([]byte(html.UnescapeString(match[1])), &info) != nil || info.Path != "/sites/demo/news/a.yaml" || info.Site != "demo" || info.Type != "article" || info.Version == "" || !info.Active {
		t.Errorf("edit info: %v %+v", match, info)
	}
	var doc struct{ Version string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/news/a.yaml", asEditor), &doc)
	if info.Version != doc.Version {
		t.Errorf("the version in the page (%q) must match the API version (%q): that is what conflict detection compares", info.Version, doc.Version)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("cache: %q", w.Header().Get("Cache-Control"))
	}

	// Switched off (cookie): no field markers, only the script for the button to switch it on.
	switchedOff := do(editorial, "GET", "/news/a", asEditor, off).Body.String()
	if strings.Contains(switchedOff, "data-camus-field") || !strings.Contains(switchedOff, "inline.js") || !strings.Contains(switchedOff, "&#34;active&#34;:false") {
		t.Errorf("with editing switched off the fields are unmarked and only the toggle script remains:\n%s", switchedOff)
	}
	// Apart from what is injected, it is the same page as live.
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := do(env.handler("live"), "GET", "/news/a").Body.String()
	strip := regexp.MustCompile(`<link rel="stylesheet" href="/_camus/ui/inline.css">|<meta name="camus-edit"[^>]*>` + regexp.QuoteMeta(render.EditorScripts))
	if got := strip.ReplaceAllString(switchedOff, ""); got != live {
		t.Errorf("the switched-off page must equal the live page apart from the editor assets:\n%s\n---\n%s", got, live)
	}

	// The plain preview (camus-view=plain, which is how the editorial UI loads it) is exactly the live page.
	if plain := do(editorial, "GET", "/news/a?camus-view=plain", asEditor).Body.String(); plain != live {
		t.Errorf("the plain preview must equal the live page:\n%s\n---\n%s", plain, live)
	}

	// Live: never, not even with a cookie.
	for _, ck := range []string{"0", "1"} {
		lw := do(env.handler("live"), "GET", "/news/a", func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_edit", Value: ck}) })
		if strings.Contains(lw.Body.String(), "data-camus") || strings.Contains(lw.Body.String(), "inline.js") || strings.Contains(lw.Body.String(), "camus-edit") {
			t.Errorf("live must never expose editor markers: %s", lw.Body)
		}
	}

	// Embedded teasers of other pages are never editable (their fields belong to other files).
	idx := do(editorial, "GET", "/", asEditor).Body.String()
	if !strings.Contains(idx, `class="teaser"`) {
		t.Fatalf("the index page should embed teasers:\n%s", idx)
	}
	if strings.Contains(idx[strings.Index(idx, `class="teaser"`):], "data-camus-field") {
		t.Errorf("embedded teasers must not be marked:\n%s", idx)
	}
	if n := strings.Count(idx, "data-camus-field="); n != 3 { // title, short description and text field of the main page
		t.Errorf("only the main page's fields are marked, got %d:\n%s", n, idx)
	}
	// Only full views of pages: assets, JSON and other views stay untouched.
	if w := do(editorial, "GET", "/news/a.json", asEditor); strings.Contains(w.Body.String(), "inline.js") || strings.Contains(w.Body.String(), "data-camus") {
		t.Errorf("JSON must stay untouched: %s", w.Body)
	}
	// Permission unchanged: nothing without a login.
	if w := do(editorial, "GET", "/news/a"); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}
}

// The editorial server shows its pages to the editors only: whoever is signed in without the role "editor" sees none
// of them, with markers, script and button or without; protected pages make no difference.
func TestTheEditorialServerShowsItsPagesToEditorsOnly(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/news/_meta/_folder.yaml", "access: [public]\n")
	editorial := env.handler("editorial")
	member := func(r *http.Request) {
		r.Header.Set("X-Auth-Request-User", "mia")
		r.Header.Set("X-Auth-Request-Groups", "member,publisher")
	}
	w := do(editorial, "GET", "/news/a", member)
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "Article A") {
		t.Fatalf("without the role editor: want 403, got %d", w.Code)
	}
	for _, s := range []string{"data-camus", "inline.js", "inline.css", "camus-edit"} {
		if strings.Contains(w.Body.String(), s) {
			t.Errorf("a visitor without the editor role must not get %q", s)
		}
	}
	if w := do(editorial, "GET", "/news/a", asEditor); !strings.Contains(w.Body.String(), "data-camus-field") {
		t.Error("an editor still does")
	}
}

func TestEditSwitch(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	cookie := func(w *httptest.ResponseRecorder) *http.Cookie {
		for _, k := range w.Result().Cookies() {
			if k.Name == "camus_edit" {
				return k
			}
		}
		return nil
	}
	// Switching off is remembered by a cookie, switching on (the default) only deletes it.
	w := do(editorial, "GET", "/_camus/edit?mode=off&to=/posts/x?a=1", asEditor)
	if c := cookie(w); w.Code != 303 || w.Header().Get("Location") != "/posts/x?a=1" || c == nil || c.Value != "0" || c.MaxAge <= 0 || !c.HttpOnly {
		t.Errorf("off: %d %v %+v", w.Code, w.Header(), c)
	}
	w = do(editorial, "GET", "/_camus/edit?mode=on&to=/posts/x", asEditor)
	if c := cookie(w); w.Code != 303 || c == nil || c.Value != "" || c.MaxAge >= 0 {
		t.Errorf("on must clear the cookie (editing is the default): %d %+v", w.Code, c)
	}
	// Browsers drop tabs and line breaks from an address: "/\t/evil.example" would become "//evil.example".
	for _, to := range []string{"//evil.example/x", "https://evil.example", "javascript:alert(1)", "/a\\b", "", "http:/evil", "/\t/evil.example", "/\r\n/evil.example", "/\x7f"} {
		w := do(editorial, "GET", "/_camus/edit?mode=off&to="+url.QueryEscape(to), asEditor)
		if loc := w.Header().Get("Location"); loc != "/" {
			t.Errorf("target %q must fall back to /, got %q", to, loc)
		}
	}
	if w := do(editorial, "GET", "/_camus/edit?mode=off"); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}
	if w := do(env.handler("live"), "GET", "/_camus/edit?mode=off"); w.Code != 404 {
		t.Errorf("live has no edit switch: %d", w.Code)
	}
}

func TestOpenInTheRealView(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	locationOf := func(path string, opts ...any) string {
		args := append([]any{asEditor}, opts...)
		w := do(editorial, "GET", path, args...)
		if w.Code != http.StatusSeeOther {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w.Header().Get("Location")
	}
	// The editor arrives on the demo site's host (the test requests use Host: demo.test) and wants the blog page:
	// the real address of that page is on the blog's own host.
	if got := locationOf("/_camus/open/blog/posts/x"); got != "http://blog.test/posts/x" {
		t.Errorf("the link carries the host of the site: %q", got)
	}
	// A tab in the path would turn "/\t/evil.example" into "//evil.example" in the browser.
	if got := locationOf("/_camus/open/demo/%09/evil.example"); strings.ContainsAny(got, "\t") || strings.Contains(got, "evil.example") {
		t.Errorf("a control character in the path must not reach the redirect: %q", got)
	}
	// The port of the current request is kept (the usual local setup: *.localtest.me:8080) ...
	if got := locationOf("/_camus/open/blog/posts/x", host("demo.test:8080")); got != "http://blog.test:8080/posts/x" {
		t.Errorf("port: %q", got)
	}
	// ... and so is https, but only when we trust the proxy that says so (trust_forwarded_host is on in the test
	// config).
	if got := locationOf("/_camus/open/blog/posts/x", hdr("X-Forwarded-Proto", "https"), host("demo.test")); got != "https://blog.test/posts/x" {
		t.Errorf("https behind a trusted proxy: %q", got)
	}
	// On the right host already: the plain path (the host selects the site, no cookie is needed).
	w := do(editorial, "GET", "/_camus/open/blog/posts/x", asEditor, host("blog.test"))
	if w.Header().Get("Location") != "/posts/x" || len(w.Result().Cookies()) != 0 {
		t.Errorf("same host: %q %v", w.Header().Get("Location"), w.Result().Cookies())
	}
	// The page is really served there, editable.
	if w := do(editorial, "GET", "/", asEditor, host("blog.test")); !strings.Contains(w.Body.String(), `data-camus-field="title"`) {
		t.Errorf("the real address shows the blog, editable: %s", w.Body)
	}
	// A site without a concrete host (here: only a wildcard) cannot be addressed by host: the cookie selects it on this
	// host.
	env.write("site-store/blog.yaml", `hosts: ["*.blogs.test"]`+"\n")
	editorial = env.handler("editorial")
	w = do(editorial, "GET", "/_camus/open/blog/posts/x", asEditor, host("editor.internal"))
	var siteCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "camus_site" {
			siteCookie = c
		}
	}
	if w.Header().Get("Location") != "/posts/x" || siteCookie == nil || siteCookie.Value != "blog" || !siteCookie.HttpOnly {
		t.Errorf("fallback to the cookie: %q %+v", w.Header().Get("Location"), siteCookie)
	}
	// Paths are cleaned and never lead away from the site; unknown sites, anonymous visitors and live servers are
	// refused.
	for _, p := range []string{"/_camus/open/blog/..//evil.example", "/_camus/open/blog/", "/_camus/open/blog/a/../../b", "/_camus/open/blog//evil.example/x"} {
		loc := do(editorial, "GET", p, asEditor, host("editor.internal")).Header().Get("Location")
		if !strings.HasPrefix(loc, "/") || strings.HasPrefix(loc, "//") {
			t.Errorf("%s → %q must stay on this site", p, loc)
		}
	}
	// An editorial server with an address of its own (editorial.own_host) stays on it: the hosts of the sites lead to
	// the live servers.
	cfg, _ := os.ReadFile(env.cfgPath)
	if err := os.WriteFile(env.cfgPath, append(cfg, []byte("editorial: {own_host: true}\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	env.write("site-store/blog.yaml", "hosts: [blog.test]\n")
	env.write("site-store/demo.yaml", "hosts: [demo.test]\n") // no default site
	ownEditorial := env.handler("editorial")
	own := do(ownEditorial, "GET", "/_camus/open/blog/posts/x", asEditor, host("editorial.test"))
	if own.Header().Get("Location") != "/posts/x" || !strings.Contains(own.Header().Get("Set-Cookie"), "camus_site=blog") {
		t.Errorf("own host: %q %q", own.Header().Get("Location"), own.Header().Get("Set-Cookie"))
	}
	// There, the root shows the site chosen last rather than the UI; the UI only when no site is chosen.
	if w := do(ownEditorial, "GET", "/", asEditor, host("editorial.test"), func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_site", Value: "blog"}) }); w.Code != 200 || title(w) != "Blog" {
		t.Errorf("own host, root: %d %q", w.Code, title(w))
	}
	if w := do(ownEditorial, "GET", "/", asEditor, host("editorial.test")); w.Code != http.StatusFound || w.Header().Get("Location") != "/_camus/ui/" {
		t.Errorf("own host, root without a site: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := do(ownEditorial, "GET", "/x", asEditor, host("editorial.test")); w.Code != 404 {
		t.Errorf("own host, another path without a site: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/open/missing/x", asEditor); w.Code != 404 {
		t.Errorf("unknown site: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/open/blog/x"); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}
	if w := do(env.handler("live"), "GET", "/_camus/open/blog/x"); w.Code != 404 {
		t.Errorf("live: %d", w.Code)
	}
}

// ---- Restore single files/folders from a release -------------------------------------

func TestRestoreEndpoint(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\nfields:\n  teaser: Teaser B\n")
	env.write("sites/demo/news/img/x.png", "PNGDATA")
	env.write("themes/mini/theme.yaml", "title: Mini\nversion: 1\n")
	editorial := env.handler("editorial")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	var rels []struct{ ID string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/releases", asEditor), &rels)
	id := rels[0].ID
	restoreURL := "/_camus/api/releases/" + id + "/restore"
	onlyEditor := func(r *http.Request) { // role "editor" without publisher/admin
		r.Header.Set("X-Auth-Request-User", "emil")
		r.Header.Set("X-Auth-Request-Groups", "editor")
	}
	type plan struct {
		DryRun    bool `json:"dry_run"`
		Files     int
		Same      int
		Restore   []string
		Overwrite []string
		Skipped   []string
		Counts    map[string]int
	}

	// Deleted by accident (the normal case): the page is gone from the working tree, still there live.
	original := env.read("sites/demo/news/b.yaml")
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/news/b.yaml", asEditor); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/news/b", asEditor); w.Code != 404 {
		t.Fatalf("the deleted page is gone in the working tree: %d", w.Code)
	}
	var restorePlan plan
	w := do(editorial, "POST", restoreURL, `{"path":"/sites/demo/news/b.yaml","dry_run":true}`, onlyEditor)
	decodeJSON(t, w, &restorePlan)
	if w.Code != 200 || !restorePlan.DryRun || restorePlan.Files != 1 || len(restorePlan.Restore) != 1 || restorePlan.Counts["restore"] != 1 {
		t.Fatalf("dry run: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(env.content, "sites/demo/news/b.yaml")); err == nil {
		t.Fatal("a dry run must not write")
	}
	w = do(editorial, "POST", restoreURL, `{"path":"/sites/demo/news/b.yaml"}`, onlyEditor)
	if w.Code != 200 || env.read("sites/demo/news/b.yaml") != original {
		t.Fatalf("restore (a plain editor may do it): %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/news/b", asEditor); w.Code != 200 || !strings.Contains(w.Body.String(), "Article B") {
		t.Errorf("the page is back: %d", w.Code)
	}
	// The restoration is only a working state: it creates nothing new to publish.
	var ch struct {
		Total struct{ Added, Modified, Deleted int }
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes", asEditor), &ch)
	if ch.Total.Added+ch.Total.Modified+ch.Total.Deleted != 0 {
		t.Errorf("a restored file equals the live one: %+v", ch.Total)
	}

	// Folder: what is missing comes back, what differs stays until it is explicitly overwritten.
	do(editorial, "DELETE", "/_camus/api/resources/sites/demo/news/img/x.png", asEditor)
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: B changed in the working tree\n")
	env.write("sites/demo/news/only-here.yaml", "type: page\ntitle: Only in the working tree\n")
	w = do(editorial, "POST", restoreURL, `{"path":"/sites/demo/news","dry_run":true}`, onlyEditor)
	decodeJSON(t, w, &restorePlan)
	if restorePlan.Counts["restore"] != 1 || restorePlan.Counts["skipped"] != 1 || restorePlan.Counts["overwrite"] != 0 || restorePlan.Same != 1 || len(restorePlan.Skipped) != 1 || restorePlan.Skipped[0] != "/sites/demo/news/b.yaml" {
		t.Errorf("folder plan: %s", w.Body)
	}
	do(editorial, "POST", restoreURL, `{"path":"/sites/demo/news"}`, onlyEditor)
	if !strings.Contains(env.read("sites/demo/news/b.yaml"), "changed") || env.read("sites/demo/news/img/x.png") != "PNGDATA" {
		t.Error("without overwrite the changed file stays, the missing one is back")
	}
	w = do(editorial, "POST", restoreURL, `{"path":"/sites/demo/news","overwrite":true}`, onlyEditor)
	decodeJSON(t, w, &restorePlan)
	if w.Code != 200 || len(restorePlan.Overwrite) != 1 || env.read("sites/demo/news/b.yaml") != original {
		t.Errorf("overwrite: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(env.content, "sites/demo/news/only-here.yaml")); err != nil {
		t.Error("files that exist only in the working tree are never touched")
	}

	// Theme files are served from the editorial origin: only admin may bring them back, and then nothing else is
	// written either.
	os.Remove(filepath.Join(env.content, "themes/mini/theme.yaml"))
	os.Remove(filepath.Join(env.content, "sites/demo/news/img/x.png"))
	if w := do(editorial, "POST", restoreURL, `{"path":"/"}`, onlyEditor); w.Code != 403 || !strings.Contains(w.Body.String(), "admin") {
		t.Errorf("theme files need admin: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(env.content, "sites/demo/news/img/x.png")); err == nil {
		t.Error("a refused restore writes nothing at all")
	}
	if w := do(editorial, "POST", restoreURL, `{"path":"/"}`, asAdmin); w.Code != 200 || env.read("themes/mini/theme.yaml") == "" || env.read("sites/demo/news/img/x.png") != "PNGDATA" {
		t.Errorf("admin: %d %s", w.Code, w.Body)
	}

	// Errors
	for name, tc := range map[string]struct {
		url, body string
		want      int
	}{
		"unknown release": {"/_camus/api/releases/20200101T000000Z-deadbeef/restore", `{"path":"/"}`, 404},
		"path not in it":  {restoreURL, `{"path":"/sites/demo/missing"}`, 404},
		"no path":         {restoreURL, `{}`, 400},
		"not json":        {restoreURL, `{"path":`, 400},
		"path traversal":  {restoreURL, `{"path":"/sites/../../etc"}`, 404}, // is cleaned to /etc: not in the release
		"prefix boundary": {restoreURL, `{"path":"/sites/demo/new"}`, 404},
	} {
		if w := do(editorial, "POST", tc.url, tc.body, asAdmin); w.Code != tc.want {
			t.Errorf("%s: want %d, got %d %s", name, tc.want, w.Code, w.Body)
		}
	}
	if w := do(editorial, "POST", restoreURL, `{"path":"/"}`, asAdmin, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }); w.Code != 403 {
		t.Errorf("CSRF: %d", w.Code)
	}
	if w := do(editorial, "POST", restoreURL, `{"path":"/"}`); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}
	if w := do(env.handler("live"), "POST", restoreURL, `{"path":"/"}`); w.Code != 404 && w.Code != 405 {
		t.Errorf("live has no admin API: %d", w.Code)
	}
}

func TestReleaseTreeEndpoint(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/news/b.yaml", "type: page\ntitle: B\n")
	editorial := env.handler("editorial")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	var rels []struct{ ID string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/releases", asEditor), &rels)
	id := rels[0].ID
	do(editorial, "DELETE", "/_camus/api/resources/sites/demo/news/b.yaml", asEditor)
	env.write("sites/demo/index.yaml", "type: page\ntitle: changed\n")

	var tree struct {
		Path    string
		Entries []struct {
			Name           string
			Dir            bool
			Status         string
			Files, Missing int
			Differs        int
		}
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/releases/"+id+"/tree?path=/sites/demo", asEditor), &tree)
	got := map[string]string{}
	for _, en := range tree.Entries {
		if en.Dir {
			got[en.Name] = fmt.Sprintf("dir %d/%d/%d", en.Files, en.Missing, en.Differs)
		} else {
			got[en.Name] = en.Status
		}
	}
	if got["index.yaml"] != "differs" || got["news"] != "dir 2/1/0" || got["_shared"] != "dir 1/0/0" {
		t.Errorf("tree: %v", got)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/releases/"+id+"/tree", asEditor), &tree)
	if tree.Path != "/" || len(tree.Entries) != 2 || tree.Entries[0].Name != "site-store" || tree.Entries[1].Name != "sites" || !tree.Entries[1].Dir {
		t.Errorf("default path is the root: %+v", tree)
	}
	for url, want := range map[string]int{"/_camus/api/releases/" + id + "/tree?path=/missing": 404, "/_camus/api/releases/20200101T000000Z-deadbeef/tree": 404} {
		if w := do(editorial, "GET", url, asEditor); w.Code != want {
			t.Errorf("%s: %d", url, w.Code)
		}
	}
	if w := do(editorial, "GET", "/_camus/api/releases/"+id+"/tree"); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}
}

// ---- Events: overview, archive, paging, time-aware cache, schema check -----------------------------

func eventYAML(title string, start, end time.Time) string {
	s := "type: event\ntitle: " + title + "\nfields:\n  start: \"" + start.Format(time.RFC3339) + "\"\n  location: Hall\n"
	if !end.IsZero() {
		s += "  end: \"" + end.Format(time.RFC3339) + "\"\n"
	}
	return s
}

func textOf(w *httptest.ResponseRecorder) string {
	s := regexp.MustCompile(`(?s)<(script|style)[^>]*>.*?</(script|style)>`).ReplaceAllString(w.Body.String(), "")
	return regexp.MustCompile(`\s+`).ReplaceAllString(html.UnescapeString(regexp.MustCompile(`<[^>]+>`).ReplaceAllString(s, " ")), " ")
}

func TestEventOverviewArchiveAndPaging(t *testing.T) {
	env := newEnv(t)
	now := time.Now()
	hours := func(n int) time.Duration { return time.Duration(n) * time.Hour }
	// Upcoming: 5 (two pages at 3 per page); past: 4 (two pages at 3 per page)
	for i := 1; i <= 5; i++ {
		env.write(fmt.Sprintf("sites/demo/events/upcoming-%d.yaml", i), eventYAML(fmt.Sprintf("Coming %d", i), now.Add(hours(24*i)), time.Time{}))
	}
	for i := 1; i <= 4; i++ {
		env.write(fmt.Sprintf("sites/demo/events/past-%d.yaml", i), eventYAML(fmt.Sprintf("Held %d", i), now.Add(-hours(48*i)), time.Time{}))
	}
	env.write("sites/demo/events/index.yaml", "type: event-list\ntitle: Events\nfields:\n  phase: upcoming\n  per_page: 3\n")
	env.write("sites/demo/events/archive.yaml", "type: event-list\ntitle: Archive\nfields:\n  phase: past\n  per_page: 3\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	get := func(p string) string {
		w := do(live, "GET", p)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", p, w.Code, w.Body)
		}
		return textOf(w)
	}
	order := func(s string, titles ...string) bool {
		last := -1
		for _, t := range titles {
			i := strings.Index(s, t)
			if i <= last {
				return false
			}
			last = i
		}
		return true
	}
	p1, p2 := get("/events"), get("/events?page=2")
	if !order(p1, "Coming 1", "Coming 2", "Coming 3") || strings.Contains(p1, "Coming 4") || !strings.Contains(p1, "Page 1 of 2") {
		t.Errorf("upcoming, page 1 (ascending, 3 per page): %s", p1)
	}
	if !order(p2, "Coming 4", "Coming 5") || strings.Contains(p2, "Coming 3") || !strings.Contains(p2, "Page 2 of 2") {
		t.Errorf("upcoming, page 2: %s", p2)
	}
	if strings.Contains(p1, "Held ") || strings.Contains(p2, "Held ") {
		t.Error("past events do not belong in the overview")
	}
	a1, a2 := get("/events/archive"), get("/events/archive?page=2")
	if !order(a1, "Held 1", "Held 2", "Held 3") || strings.Contains(a1, "Held 4") || strings.Contains(a1, "Coming") {
		t.Errorf("archive, page 1 (newest first): %s", a1)
	}
	if !strings.Contains(a2, "Held 4") || strings.Contains(a2, "Held 3") {
		t.Errorf("archive, page 2: %s", a2)
	}
	// Paging links point to the right addresses. Left goes back in time, right forward: in the archive (newest first)
	// the older events are on the following page.
	html1, html2 := do(live, "GET", "/events").Body.String(), do(live, "GET", "/events?page=2").Body.String()
	if !strings.Contains(html1, `rel="next" href="/events?page=2">Later →</a>`) || strings.Contains(html1, `rel="prev" href`) {
		t.Errorf("pager links: %s", html1)
	}
	if !strings.Contains(html2, `rel="prev" href="/events">← Earlier</a>`) || strings.Contains(html2, `rel="next" href`) {
		t.Errorf("upcoming, page 2: back to the earlier events: %s", html2)
	}
	arch1, arch2 := do(live, "GET", "/events/archive").Body.String(), do(live, "GET", "/events/archive?page=2").Body.String()
	if !strings.Contains(arch1, `rel="next" href="/events/archive?page=2">← Older</a>`) || strings.Contains(arch1, `rel="prev" href`) {
		t.Errorf("archive, page 1: the older events are on page 2: %s", arch1)
	}
	if !strings.Contains(arch2, `rel="prev" href="/events/archive">Newer →</a>`) || strings.Contains(arch2, `rel="next" href`) {
		t.Errorf("archive, page 2: back to the newer events, page 1 has no ?page parameter: %s", arch2)
	}
	// Invalid page numbers: no error, but the nearest page.
	for _, q := range []string{"?page=0", "?page=-3", "?page=abc", "?page=99999999999999999999"} {
		if w := do(live, "GET", "/events"+q); w.Code != 200 {
			t.Errorf("%s: %d", q, w.Code)
		}
	}
	// Beyond the last page: a redirect to the last one, or to the page itself where nothing pages, instead of a copy of
	// the page in the cache for every number. The second request gets it from the cache.
	for _, tc := range []struct{ path, want string }{
		{"/events?page=99", "/events?page=2"},
		{"/events?page=99", "/events?page=2"},
		{"/events/upcoming-1?page=3", "/events/upcoming-1"},
	} {
		if w := do(live, "GET", tc.path); w.Code != http.StatusFound || w.Header().Get("Location") != tc.want {
			t.Errorf("%s: %d to %q, want 302 to %q", tc.path, w.Code, w.Header().Get("Location"), tc.want)
		}
	}
	// A single event shows its start (with the time of day) and state.
	if s := get("/events/upcoming-1"); !strings.Contains(s, "Coming 1") || !strings.Contains(s, "Hall") || !regexp.MustCompile(`\d [ap]m\b`).MatchString(s) ||
		strings.Contains(s, "already over") {
		t.Errorf("event page: %s", s)
	}
	if s := get("/events/past-1"); !strings.Contains(s, "already over") {
		t.Errorf("a past event says so: %s", s)
	}
	// The header "Events" of the pages is also available as JSON (headless).
	if w := do(live, "GET", "/events/upcoming-1.json"); w.Code != 200 || !strings.Contains(w.Body.String(), `"type":"event"`) || !strings.Contains(w.Body.String(), `"location":"Hall"`) {
		t.Errorf("json: %d %s", w.Code, w.Body)
	}
}

// Core of the time awareness: a page with upcoming events may only be cached until the next change of state,
// but not shorter. Here an event ends in a few seconds.
func TestUpcomingPageExpiresWhenAnEventEnds(t *testing.T) {
	env := newEnv(t)
	now := time.Now()
	env.write("sites/demo/events/short.yaml", eventYAML("Over soon", now.Add(-time.Hour), now.Add(3*time.Second)))
	env.write("sites/demo/events/later.yaml", eventYAML("In two days", now.Add(48*time.Hour), time.Time{}))
	env.write("sites/demo/events/index.yaml", "type: event-list\ntitle: Events\nfields:\n  phase: upcoming\n")
	env.write("sites/demo/events/archive.yaml", "type: event-list\ntitle: Archive\nfields:\n  phase: past\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	first := do(live, "GET", "/events")
	age := regexp.MustCompile(`max-age=(\d+)`).FindStringSubmatch(first.Header().Get("Cache-Control"))
	if first.Code != 200 || age == nil {
		t.Fatalf("first request: %d %v", first.Code, first.Header())
	}
	if n, _ := strconv.Atoi(age[1]); n > 3 {
		t.Errorf("max-age must not outlast the event (ends in 3s), got %s", age[1])
	}
	if !strings.Contains(textOf(first), "Over soon") || !strings.Contains(textOf(first), "In two days") {
		t.Errorf("both are upcoming now: %s", textOf(first))
	}
	if again := do(live, "GET", "/events"); again.Body.String() != first.Body.String() {
		t.Error("within the validity the cached page is served unchanged")
	}
	if arch := do(live, "GET", "/events/archive"); strings.Contains(textOf(arch), "Over soon") {
		t.Error("it is not in the archive yet")
	}
	time.Sleep(4 * time.Second) // the event is over, although the server cache (10 min) would still hold it
	up := textOf(do(live, "GET", "/events"))
	if strings.Contains(up, "Over soon") || !strings.Contains(up, "In two days") {
		t.Errorf("after its end the event must be gone from the overview: %s", up)
	}
	if arch := textOf(do(live, "GET", "/events/archive")); !strings.Contains(arch, "Over soon") {
		t.Errorf("... and be in the archive: %s", arch)
	}
	// After the change only "Later" is open: the next boundary is 2 days away, the default applies again.
	w := do(live, "GET", "/events")
	if m := regexp.MustCompile(`max-age=(\d+)`).FindStringSubmatch(w.Header().Get("Cache-Control")); m == nil || m[1] != "60" {
		t.Errorf("far from any boundary the normal max-age applies: %v", w.Header().Get("Cache-Control"))
	}
}

func TestPagesWithoutTimeStayCachedAsBefore(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	w := do(env.handler("live"), "GET", "/news/a")
	if w.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Errorf("a page without time dependence keeps the configured max-age: %q", w.Header().Get("Cache-Control"))
	}
}

func TestPublishRejectsEventsThatBreakTheSchema(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/events/good.yaml", "type: event\ntitle: Good\nfields:\n  start: \"2030-05-01T20:00\"\n  end: \"2030-05-01T22:00\"\n  location: Hall\n")
	env.write("sites/demo/events/no-venue.yaml", "type: event\ntitle: Without a venue\nfields:\n  start: \"2030-05-01T20:00\"\n")
	env.write("sites/demo/events/backwards.yaml", "type: event\ntitle: Backwards\nfields:\n  start: \"2030-05-01T20:00\"\n  end: \"2030-05-01T18:00\"\n  location: Hall\n")
	editorial := env.handler("editorial")
	w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, asAdmin)
	var res struct {
		Error    string
		Problems []struct{ Site, Theme, Path, Message string }
	}
	decodeJSON(t, w, &res)
	if w.Code != 422 || len(res.Problems) != 2 {
		t.Fatalf("two events break the schema: %d %s", w.Code, w.Body)
	}
	got := map[string]string{}
	for _, p := range res.Problems {
		got[p.Path] = p.Message
		if p.Site != "demo" || p.Theme != "camus-default" {
			t.Errorf("problem: %+v", p)
		}
	}
	if !strings.Contains(got["/sites/demo/events/no-venue.yaml"], `"Venue" is required`) || !strings.Contains(got["/sites/demo/events/backwards.yaml"], `"End" must not be before "Start"`) {
		t.Errorf("messages: %v", got)
	}
	if _, bad := got["/sites/demo/events/good.yaml"]; bad {
		t.Error("a valid event is not reported")
	}
	// With corrected events the publish goes through.
	env.write("sites/demo/events/no-venue.yaml", "type: event\ntitle: Without a venue\nfields:\n  start: \"2030-05-01T20:00\"\n  location: There\n")
	env.write("sites/demo/events/backwards.yaml", "type: event\ntitle: Backwards\nfields:\n  start: \"2030-05-01T20:00\"\n  end: \"2030-05-01T23:00\"\n  location: Hall\n")
	if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, asAdmin); w.Code != 200 {
		t.Errorf("fixed: %d %s", w.Code, w.Body)
	}
}

func TestSitesExposeSchemasAndTimezone(t *testing.T) {
	env := newEnv(t)
	var sites []struct {
		Name     string
		Timezone string
		Types    []string
		Schemas  map[string]struct {
			Title  string
			Fields []struct {
				Name, Label, Type string
				Required          bool
				Options           []string
				NotBefore         string `json:"not_before"`
				Default           any
			}
		}
		Translations map[string]map[string]string
	}
	decodeJSON(t, do(env.handler("editorial"), "GET", "/_camus/api/sites", asEditor), &sites)
	demo := sites[0]
	if demo.Timezone != "UTC" || !strings.Contains(strings.Join(demo.Types, ","), "event") || !strings.Contains(strings.Join(demo.Types, ","), "event-list") {
		t.Errorf("site: %+v", demo)
	}
	ev := demo.Schemas["event"]
	if ev.Title != "Event" || len(ev.Fields) < 5 || ev.Fields[0].Name != "start" || ev.Fields[0].Type != "datetime" || !ev.Fields[0].Required || ev.Fields[1].NotBefore != "start" {
		t.Errorf("event schema: %+v", ev)
	}
	phase := demo.Schemas["event-list"].Fields[0]
	if phase.Name != "phase" || phase.Type != "select" || strings.Join(phase.Options, ",") != "upcoming,past" || phase.Default != "upcoming" {
		t.Errorf("events schema: %+v", phase)
	}
	// The texts are English; the translations of the theme come along for the editorial UI in another language.
	if de := demo.Translations["de"]; de["Event"] != "Veranstaltung" || de["Start"] != "Beginn" || de["Write text …"] != "Text schreiben …" {
		t.Errorf("translations: %v", demo.Translations)
	}
}

// The types belong to Camus and its extensions, not to the theme: a theme with nothing but a default view still offers
// every core type for a new page, with its schema; a type the theme only has a view for comes along without one; an
// extension the site lists adds its types, with their views; and an extension whose definitions disagree with the core
// is refused, with the reason.
func TestTheTypesOfASiteAreTheCoresAndThoseOfItsExtensions(t *testing.T) {
	env := newEnv(t)
	env.write("themes/mini/theme.yaml", "title: Mini\nversion: 1.0.0\n")
	env.write("themes/mini/templates/default.full.gohtml", "<h1>{{.Model.Title}}</h1>")
	env.write("themes/mini/templates/gallery.full.gohtml", "<h1>{{.Model.Title}}</h1>")
	env.write("extensions/cookbook/extension.yaml", "title: Cookbook\nversion: 1.0.0\n")
	env.write("extensions/cookbook/types.yaml", "types:\n  recipe:\n    title: Recipe\n    fields:\n      - {name: serves, label: Serves, type: number}\n")
	env.write("extensions/cookbook/templates/recipe.full.gohtml", `<h1 class="recipe">{{.Model.Title}}</h1><p>for {{.Model.Fields.serves}}</p>`)
	env.write("sites/blog/_site.yaml", "type: site\ntitle: blog\nfields:\n  theme: mini\n  extensions: [cookbook]\n")
	type siteInfo struct {
		Name, Theme string
		Extensions  []string
		Types       []string
		Problems    []string
		Schemas     map[string]struct {
			Title, Origin string
			Fields        []struct{ Name, Type string }
		}
	}
	editorial := env.handler("editorial")
	var sites []siteInfo
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites", asEditor), &sites)
	blog := sites[1]
	if blog.Theme != "mini" || strings.Join(blog.Extensions, ",") != "cookbook" || strings.Join(blog.Types, ",") != "accessibility-statement,account,article,article-list,event,event-list,form,gallery,page,pattern,recipe,redirect,search,subscribe,venue" {
		t.Fatalf("types of a site with a theme and an extension: %+v", blog)
	}
	for _, name := range []string{"article", "article-list", "event", "event-list", "page", "redirect", "recipe"} {
		if len(blog.Schemas[name].Fields) == 0 {
			t.Errorf("%s has a schema: %+v", name, blog.Schemas[name])
		}
	}
	if blog.Schemas["recipe"].Origin != "extension cookbook" || blog.Schemas["article"].Origin != "core" {
		t.Errorf("each type says where it comes from: %+v", blog.Schemas)
	}
	if _, ok := blog.Schemas["gallery"]; ok {
		t.Error("a type the theme only has a view for has no schema")
	}
	// the extension's view shows its type, inside the theme
	env.write("sites/blog/soup.yaml", "type: recipe\ntitle: Soup\nfields:\n  serves: 4\n")
	if w := do(editorial, "GET", "/soup", asEditor, host("blog.test")); !strings.Contains(w.Body.String(), `<h1 class="recipe">Soup</h1><p>for 4</p>`) {
		t.Errorf("the extension's view: %d %s", w.Code, w.Body)
	}
	// the core types are checked when publishing whatever the theme: a redirect needs a target
	env.write("sites/blog/gone.yaml", "type: redirect\ntitle: Gone\nfields:\n  status: 301\n")
	if err := env.publishAll(); err == nil || !strings.Contains(err.Error(), `\"Target\" is required`) {
		t.Errorf("a redirect without a target is refused under any theme: %v", err)
	}
	env.write("sites/blog/gone.yaml", "type: redirect\ntitle: Gone\nfields:\n  target: ref:/soup\n")
	// An extension may add optional fields to a core type under extend, but not make one required or define the type
	// again.
	env.write("extensions/cookbook/types.yaml", "types:\n  recipe:\n    title: Recipe\n    fields:\n      - {name: serves, type: number}\n"+
		"  event:\n    title: My event\n"+
		"extend:\n  article:\n    fields:\n      - {name: body, type: text}\n      - {name: dish, type: text, required: true}\n      - {name: wine, type: text}\n")
	sites = nil
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites", asEditor), &sites)
	problems := strings.Join(sites[1].Problems, "\n")
	for _, want := range []string{
		`extension cookbook: type "event" is defined by core already (to add fields to it, name it under extend)`,
		`extension cookbook: type "article" of core: field "body" exists already`, `the added field "dish" cannot be required`,
	} {
		if !strings.Contains(problems, want) {
			t.Errorf("missing %q in\n%s", want, problems)
		}
	}
	if fields := sites[1].Schemas["article"].Fields; fields[len(fields)-1].Name != "wine" || sites[1].Schemas["article"].Title != "Article" {
		t.Errorf("what may be added is added, the rest stays as the core defines it: %+v", sites[1].Schemas["article"])
	}
	if sites[1].Schemas["event"].Title != "Event" {
		t.Errorf("a type defined again stays as the core defines it: %+v", sites[1].Schemas["event"])
	}
	if err := env.publishAll(); err == nil || !strings.Contains(err.Error(), "is defined by core already") {
		t.Errorf("publishing refuses extensions that disagree: %v", err)
	}
	// The choice of extensions: only an administrator, only installed ones, and only ones that agree.
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/extensions", `{"extensions":["cookbook"]}`, asEditor); w.Code != 403 {
		t.Errorf("an editor cannot choose extensions: %d", w.Code)
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/extensions", `{"extensions":["cookbook"]}`, asAdmin); w.Code != 422 || !strings.Contains(w.Body.String(), "cannot be used together") {
		t.Errorf("an extension that disagrees is not chosen: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/demo/extensions", `{"extensions":["missing"]}`, asAdmin); w.Code != 422 || !strings.Contains(w.Body.String(), "not found") {
		t.Errorf("an extension that is not installed: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/extensions", `{"extensions":[]}`, asAdmin); w.Code != 200 || strings.Contains(env.read("sites/blog/_site.yaml"), "cookbook") {
		t.Errorf("no extensions: %d %s\n%s", w.Code, w.Body, env.read("sites/blog/_site.yaml"))
	}
	var installed []struct {
		Name, Title string
		Types       []string
		Extends     []string
		UsedBy      []string `json:"used_by"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/extensions", asEditor), &installed)
	if len(installed) != 1 || installed[0].Name != "cookbook" || strings.Join(installed[0].Types, ",") != "event,recipe" ||
		strings.Join(installed[0].Extends, ",") != "article" || len(installed[0].UsedBy) != 0 {
		t.Errorf("installed extensions: %+v", installed)
	}
}

// Proves the flexibility: adding a field later (here a ticket link) needs only one line in the
// types.yaml of an extension and one in the template, no Go code.
func TestAddingAFieldLaterNeedsNoCode(t *testing.T) {
	env := newEnv(t)
	const types = "extend:\n  event:\n    fields:\n"
	const tmpl = `<h1>{{.Model.Title}}</h1><p class="when">{{.Env.When .Model.Fields.start .Model.Fields.end}}</p><p>{{.Model.Fields.location}}</p>`
	env.write("themes/tix/theme.yaml", "title: Tix\nversion: 1.0.0\n")
	env.write("themes/tix/templates/default.full.gohtml", `<h1>{{.Model.Title}}</h1>`)
	env.write("themes/tix/templates/event.full.gohtml", tmpl)
	env.write("extensions/tickets/extension.yaml", "title: Tickets\nversion: 1.0.0\n")
	env.write("sites/demo/_site.yaml", "type: site\ntitle: Site\nfields:\n  theme: tix\n  extensions: [tickets]\n")
	env.write("sites/demo/events/concert.yaml", "type: event\ntitle: Concert\nfields:\n  start: \"2030-05-01T20:00\"\n  location: Hall\n  ticket_url: https://tickets.example/concert\n")
	editorial := env.handler("editorial")
	fieldNames := func() string {
		var sites []struct {
			Schemas map[string]struct{ Fields []struct{ Name, Type string } }
		}
		decodeJSON(t, do(editorial, "GET", "/_camus/api/sites", asEditor), &sites)
		var out []string
		for _, f := range sites[0].Schemas["event"].Fields {
			out = append(out, f.Name+":"+f.Type)
		}
		return strings.Join(out, ",")
	}
	const core = "start:datetime,end:datetime,repeat:repeat,date_notes:date-notes,status:select,moved_from:datetime," +
		"date_note:text,venue:references,location:text,address:text,teaser:textarea,image:image,image_alt:text," +
		"images:references,body:blocks"

	// Before: the field is in the model, but neither in the schema nor in the template: it is allowed and invisible.
	if fieldNames() != core {
		t.Fatalf("schema before: %v", fieldNames())
	}
	if w := do(editorial, "GET", "/events/concert", asEditor); strings.Contains(w.Body.String(), "tickets.example") {
		t.Fatal("not rendered yet")
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, asAdmin); w.Code != 200 {
		t.Fatalf("an unknown extra field is not a problem: %d %s", w.Code, w.Body)
	}

	// Adding: one line in the types.yaml of the extension (an optional field for the core type, under extend), one in
	// the template.
	env.write("extensions/tickets/types.yaml", types+"      - {name: ticket_url, label: Ticket-Link, type: url}\n")
	env.write("themes/tix/templates/event.full.gohtml", tmpl+`{{with .Model.Fields.ticket_url}}<p><a class="tickets" href="{{.}}">Tickets</a></p>{{end}}`)

	if fieldNames() != core+",ticket_url:url" {
		t.Errorf("the editor learns the new field from the schema: %v", fieldNames())
	}
	if w := do(editorial, "GET", "/events/concert", asEditor); !strings.Contains(w.Body.String(), `<a class="tickets" href="https://tickets.example/concert">Tickets</a>`) {
		t.Errorf("rendered: %s", w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, asAdmin); w.Code != 200 {
		t.Errorf("a valid link publishes: %d %s", w.Code, w.Body)
	}
	// The check applies at once to the new field: an invalid link prevents publishing ...
	for _, bad := range []string{"tickets.example/concert", "javascript:alert(1)", "ftp://x.example/y"} {
		env.write("sites/demo/events/concert.yaml", "type: event\ntitle: Concert\nfields:\n  start: \"2030-05-01T20:00\"\n  location: Hall\n  ticket_url: "+strconv.Quote(bad)+"\n")
		w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, asAdmin)
		if w.Code != 422 || !strings.Contains(w.Body.String(), `\"Ticket-Link\" must be a link`) {
			t.Errorf("%q must be refused: %d %s", bad, w.Code, w.Body)
		}
	}
	// ... and even if such a value slipped through (it is saved in the working tree after all), it is neutralized
	// by html/template when rendering.
	env.write("sites/demo/events/concert.yaml", "type: event\ntitle: Concert\nfields:\n  start: \"2030-05-01T20:00\"\n  location: Hall\n  ticket_url: \"javascript:alert(1)\"\n")
	if w := do(editorial, "GET", "/events/concert", asEditor); w.Code != 200 || strings.Contains(w.Body.String(), `href="javascript:`) || !strings.Contains(w.Body.String(), "#ZgotmplZ") {
		t.Errorf("a javascript: link must never reach the page: %d %s", w.Code, w.Body)
	}
}

// Every shipped theme must really be able to render events (templates compile, schema valid).
func TestShippedThemesRenderEvents(t *testing.T) {
	for name, dir := range map[string]string{"aurora": "../../extensions/aurora/themes/aurora", "stage": "../../extensions/culture/themes/stage", "paper": "../../themes/paper", "camus-default": ""} {
		t.Run(name, func(t *testing.T) {
			env := newEnv(t)
			if dir != "" { // the built-in theme comes with Camus
				src := filepath.FromSlash(dir)
				err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
					if err != nil || d.IsDir() {
						return err
					}
					b, _ := os.ReadFile(p)
					rel, _ := filepath.Rel(src, p)
					env.write(filepath.Join("themes", name, rel), string(b))
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			env.write("sites/demo/_site.yaml", "type: site\ntitle: Site\nfields:\n  theme: "+name+"\n")
			now := time.Now()
			for i := 1; i <= 3; i++ {
				env.write(fmt.Sprintf("sites/demo/events/e%d.yaml", i), eventYAML(fmt.Sprintf("Date %d", i), now.Add(time.Duration(i)*24*time.Hour), time.Time{}))
			}
			env.write("sites/demo/events/index.yaml", "type: event-list\ntitle: Events\nfields:\n  phase: upcoming\n  per_page: 2\n")
			editorial := env.handler("editorial")
			if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, asAdmin); w.Code != 200 {
				t.Fatalf("the theme and its schema are valid: %d %s", w.Code, w.Body)
			}
			plain := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_edit", Value: "0"}) }
			w := do(editorial, "GET", "/events", asEditor, plain)
			s := textOf(w)
			if w.Code != 200 || !strings.Contains(s, "Date 1") || !strings.Contains(s, "Date 2") || strings.Contains(s, "Date 3") {
				t.Errorf("overview (2 per page): %d %s", w.Code, s)
			}
			if !strings.Contains(w.Body.String(), `rel="next" href="/events?page=2"`) {
				t.Errorf("pager: %s", w.Body)
			}
			if s := textOf(do(editorial, "GET", "/events?page=2", asEditor, plain)); !strings.Contains(s, "Date 3") || strings.Contains(s, "Date 1") {
				t.Errorf("page 2: %s", s)
			}
			if w := do(editorial, "GET", "/events/e1", asEditor, plain); w.Code != 200 || !strings.Contains(textOf(w), "Hall") || !strings.Contains(w.Body.String(), `<time datetime="`) {
				t.Errorf("event page: %d %s", w.Code, w.Body)
			}
			// In editing mode the title is marked (directly editable).
			if w := do(editorial, "GET", "/events/e1", asEditor); !strings.Contains(w.Body.String(), `data-camus-field="title"`) {
				t.Errorf("editable: %s", w.Body)
			}
			// The more images of an event follow its image: as a slideshow in Stage, as a gallery in a theme without
			// one; without the image they show all the same.
			for _, file := range []string{"a", "b", "c"} {
				env.write("sites/demo/media/"+file+".jpg", string(gradientJPEG(400, 300)))
			}
			pictures := eventYAML("Pictures", now.Add(24*time.Hour), time.Time{}) + "  image: ref:/media/a.jpg\n  images: [ref:/media/b.jpg, ref:/media/c.jpg]\n"
			env.write("sites/demo/shows/pictures.yaml", pictures)
			env.write("sites/demo/shows/alone.yaml", eventYAML("Alone", now.Add(24*time.Hour), time.Time{})+"  images: [ref:/media/b.jpg]\n")
			page := do(editorial, "GET", "/shows/pictures", asEditor, plain).Body.String()
			shown := `data-gallery`
			if name == "stage" {
				shown = `data-slideshow`
			}
			if !strings.Contains(page, shown) || !strings.Contains(page, "/media/b.jpg?") || !strings.Contains(page, "/media/c.jpg?") {
				t.Errorf("the more images (%s): %s", shown, page)
			}
			if alone := do(editorial, "GET", "/shows/alone", asEditor, plain).Body.String(); !strings.Contains(alone, "/media/b.jpg?") {
				t.Errorf("more images without an image: %s", alone)
			}
			if edited := do(editorial, "GET", "/shows/pictures", asEditor).Body.String(); name != "stage" && strings.Contains(edited, `data-camus-element-type="gallery"`) {
				t.Errorf("the gallery of the more images is no element to edit in place: %s", edited)
			}
		})
	}
}

func TestICalOverHTTP(t *testing.T) {
	env := newEnv(t)
	now := time.Now().UTC().Truncate(time.Second)
	env.write("sites/demo/events/concert.yaml", eventYAML("Concert, loud", now.Add(48*time.Hour), now.Add(50*time.Hour)))
	env.write("sites/demo/events/index.yaml", "type: event-list\ntitle: Events\nfields:\n  phase: upcoming\n")
	env.write("sites/demo/events/archive.yaml", "type: event-list\ntitle: Archive\nfields:\n  phase: past\n")
	env.write("sites/demo/events/old.yaml", eventYAML("Old", now.Add(-72*time.Hour), time.Time{}))
	env.write("sites/demo/news/a-without-ics.yaml", "type: article\ntitle: Article\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")

	w := do(live, "GET", "/events/concert.ics")
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/calendar") || w.Header().Get("Content-Disposition") != `inline; filename="concert.ics"` ||
		w.Header().Get("Cache-Control") == "" || w.Header().Get("ETag") == "" {
		t.Fatalf("single event: %d %v", w.Code, w.Header())
	}
	b := w.Body.String()
	for _, want := range []string{"BEGIN:VCALENDAR\r\n", "SUMMARY:Concert\\, loud\r\n", "DTSTART:" + now.Add(48*time.Hour).Format("20060102T150405Z") + "\r\n", "END:VCALENDAR\r\n"} {
		if !strings.Contains(b, want) {
			t.Errorf("missing %q in %q", want, b)
		}
	}
	// Feeds: overview = upcoming, archive = past
	if f := do(live, "GET", "/events.ics").Body.String(); !strings.Contains(f, "SUMMARY:Concert") || strings.Contains(f, "SUMMARY:Old") {
		t.Errorf("overview feed: %s", f)
	}
	if f := do(live, "GET", "/events/archive.ics").Body.String(); !strings.Contains(f, "SUMMARY:Old") || strings.Contains(f, "SUMMARY:Concert") {
		t.Errorf("archive feed: %s", f)
	}
	// Conditional requests and HEAD work as with every page.
	if c := do(live, "GET", "/events/concert.ics", func(r *http.Request) { r.Header.Set("If-None-Match", w.Header().Get("ETag")) }); c.Code != 304 {
		t.Errorf("conditional: %d", c.Code)
	}
	if h := do(live, "HEAD", "/events/concert.ics"); h.Code != 200 || h.Body.Len() != 0 {
		t.Errorf("HEAD: %d %d", h.Code, h.Body.Len())
	}
	// Not every page has a calendar; neither does an event without a valid start.
	for p, want := range map[string]int{"/news/a-without-ics.ics": 404, "/events/missing.ics": 404, "/index.ics": 404} {
		if c := do(live, "GET", p); c.Code != want {
			t.Errorf("%s: want %d, got %d", p, want, c.Code)
		}
	}
	// A draft without a valid start (it never goes live that way) has no calendar entry in the editorial UI.
	env.write("sites/demo/events/broken.yaml", "type: event\ntitle: Broken\nfields:\n  start: soon\n  location: x\n")
	if c := do(env.handler("editorial"), "GET", "/events/broken.ics", asEditor); c.Code != 404 {
		t.Errorf("an event without a valid start: %d", c.Code)
	}
	if f := do(env.handler("editorial"), "GET", "/events.ics", asEditor).Body.String(); strings.Contains(f, "Broken") {
		t.Error("the feed leaves it out")
	}
	// The event pages link the calendar, in audit mode with the release.
	page := do(live, "GET", "/events/concert").Body.String()
	if !strings.Contains(page, `href="/events/concert.ics"`) || !strings.Contains(page, `<script type="application/ld+json">`) {
		t.Errorf("event page: %s", page)
	}
	m := regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`).FindStringSubmatch(page)
	var ld map[string]any
	if m == nil || json.Unmarshal([]byte(m[1]), &ld) != nil || ld["@type"] != "Event" || ld["name"] != "Concert, loud" || ld["location"].(map[string]any)["name"] != "Hall" {
		t.Errorf("JSON-LD: %v %v", m, ld)
	}
	if !strings.Contains(do(live, "GET", "/events").Body.String(), `href="/events.ics"`) {
		t.Error("the overview links its calendar feed")
	}
	audit := env.handler("audit")
	var rels []struct{ ID string }
	decodeJSON(t, do(env.handler("editorial"), "GET", "/_camus/api/releases", asEditor), &rels)
	audited := "/events/concert?release=" + rels[0].ID
	if a := do(audit, "GET", audited, asEditor).Body.String(); !strings.Contains(a, `href="/events/concert.ics"`) {
		t.Errorf("the audit page links its calendar as the live site does: %s", a)
	}
	if loc := pinnedTo(t, audit, "/events/concert.ics", audited, asEditor); loc != "/events/concert.ics?release="+rels[0].ID {
		t.Errorf("audit keeps the release in the calendar link: %s", loc)
	}
	// Without editing bar and without markers: the calendar is not HTML.
	if ed := do(env.handler("editorial"), "GET", "/events/concert.ics", asEditor); strings.Contains(ed.Body.String(), "camus-edit") || strings.Contains(ed.Body.String(), "inline.js") {
		t.Error("an .ics response never contains editor assets")
	}
}

func TestICalFeedExpiresWithTheNextEvent(t *testing.T) {
	env := newEnv(t)
	now := time.Now()
	env.write("sites/demo/events/soon.yaml", eventYAML("Over soon", now.Add(-time.Hour), now.Add(3*time.Second)))
	env.write("sites/demo/events/index.yaml", "type: event-list\ntitle: Events\nfields:\n  phase: upcoming\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	first := do(live, "GET", "/events.ics")
	age := regexp.MustCompile(`max-age=(\d+)`).FindStringSubmatch(first.Header().Get("Cache-Control"))
	if !strings.Contains(first.Body.String(), "Over soon") || age == nil {
		t.Fatalf("feed: %v %s", first.Header(), first.Body)
	}
	if n, _ := strconv.Atoi(age[1]); n > 3 {
		t.Errorf("a calendar feed must not be cached beyond the end of its next event: max-age=%d", n)
	}
	time.Sleep(4 * time.Second)
	if strings.Contains(do(live, "GET", "/events.ics").Body.String(), "Over soon") {
		t.Error("after the event ended the feed no longer lists it")
	}
}

func TestBaseURLMakesAddressesAbsolute(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: \"https://events.example\"\n")
	env.write("sites/demo/events/concert.yaml", eventYAML("Concert", time.Now().Add(48*time.Hour), time.Time{}))
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	site := host("events.example")
	eventually(t, "live up", func() bool { return do(live, "GET", "/", site).Header().Get("X-Camus-Release") != "" })
	if b := do(live, "GET", "/events/concert.ics", site).Body.String(); !strings.Contains(b, "URL:https://events.example/events/concert\r\n") || !strings.Contains(b, "@events.example\r\n") {
		t.Errorf("ics with base_url: %s", b)
	}
	if p := do(live, "GET", "/events/concert", site).Body.String(); !strings.Contains(p, `"url":"https://events.example/events/concert"`) {
		t.Errorf("JSON-LD with base_url: %s", p)
	}
}

// The editorial UI tells an error answer of Camus from one of a proxy, a load balancer or a web application firewall in
// front of it by its kind (see foreign in js/api.js): Camus answers a request of its API as JSON or as plain text,
// never with a page of HTML, which those send. A path that is none, a request without sign-in, one without the right
// and one that is not well-formed are answered so.
func TestTheAPIAnswersNoErrorWithAPageOfHTML(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	for _, probe := range []struct {
		name, method, target, body string
		as                         opt
	}{
		{"no such path", "GET", "/_camus/api/no-such-thing", "", asEditor},
		{"no sign-in", "GET", "/_camus/api/me", "", func(*http.Request) {}},
		{"no right", "POST", "/_camus/api/sites", `{"name":"other"}`, asEditor},
		{"not well-formed", "POST", "/_camus/api/ai/help", "{", asEditor},
		{"an SVG in the body", "POST", "/_camus/api/ai/help", `{"question":"<svg></svg>"}`, asEditor},
	} {
		w := do(editorial, probe.method, probe.target, probe.body, probe.as)
		if w.Code < http.StatusBadRequest || strings.Contains(w.Header().Get("Content-Type"), "text/html") {
			t.Errorf("%s: %d %s %q", probe.name, w.Code, w.Header().Get("Content-Type"), w.Body)
		}
	}
}
