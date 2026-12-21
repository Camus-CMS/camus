package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type storedSite struct {
	Name       string
	Version    string
	Root       string
	RootExists bool `json:"root_exists"`
	Theme      string
	Live       string
	Problems   []string
	Definition *struct {
		Hosts    []string
		Default  bool
		Timezone string
		Disabled bool
	}
}

// listStore returns the sites of the site store by name (and has the editorial server read the store again).
func listStore(t *testing.T, ed http.Handler) map[string]storedSite {
	t.Helper()
	w := do(ed, "GET", "/_camus/api/site-store", asAdmin)
	if w.Code != 200 {
		t.Fatalf("site store: %d %s", w.Code, w.Body)
	}
	var out struct{ Sites []storedSite }
	decodeJSON(t, w, &out)
	byName := map[string]storedSite{}
	for _, s := range out.Sites {
		byName[s.Name] = s
	}
	return byName
}

// title returns the title of the page in an answer, without the name of the site the theme adds ("Blog · blog").
func title(w *httptest.ResponseRecorder) string {
	body := w.Body.String()
	start := strings.Index(body, "<title>")
	end := strings.Index(body, "</title>")
	if start < 0 || end < start {
		return ""
	}
	pageTitle, _, _ := strings.Cut(body[start+len("<title>"):end], " · ")
	return pageTitle
}

// Administrators manage the sites in the site store: a change applies in the editorial server at once and goes live
// with the next publish, which takes the definition of a site along with its content.
func TestTheSitesAreManagedInTheSiteStore(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")

	sites := listStore(t, editorial)
	if len(sites) != 2 || !sites["demo"].Definition.Default || sites["blog"].Root != "/sites/blog" || !sites["blog"].RootExists || sites["blog"].Live != "" {
		t.Fatalf("the store before anything is live: %+v", sites)
	}
	if w := do(editorial, "GET", "/_camus/api/site-store", asEditor); w.Code != 403 {
		t.Errorf("only administrators manage the sites: %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/api/site-store", `{"name":"shop","hosts":["shop.test"]}`, asEditor); w.Code != 403 {
		t.Errorf("an editor creates no site: %d", w.Code)
	}

	// Creating: a home page in an empty folder; names, hosts and the store are checked.
	for body, want := range map[string]int{
		`{"name":"Shop"}`:                               400,
		`{"name":"blog"}`:                               409,
		`{"name":"shop","hosts":["blog.test"]}`:         422,
		`{"name":"shop","hosts":["shop.test:8080"]}`:    422,
		`{"name":"shop","timezone":"Central Europe"}`:   422,
		`{"name":"shop","theme":"missing"}`:             404,
		`{"name":"shop","base_url":"shop.example.org"}`: 422,
		// the public address must lead to the site: www.shop.test is none of its hosts and would lead to the default site
		`{"name":"shop","hosts":["shop.test"],"base_url":"https://www.shop.test"}`: 422,
	} {
		if w := do(editorial, "POST", "/_camus/api/site-store", body, asAdmin); w.Code != want {
			t.Errorf("%s: want %d, got %d %s", body, want, w.Code, w.Body)
		}
	}
	w := do(editorial, "POST", "/_camus/api/site-store", `{"name":"shop","hosts":["Shop.test"," "],"timezone":"Europe/Berlin","title":"Our Shop"}`, asAdmin)
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"adopted":false`) {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	// the title names the site and its home page
	if got := env.read("site-store/shop.yaml"); got != "title: Our Shop\nhosts: [shop.test]\ntimezone: Europe/Berlin\n" {
		t.Errorf("the definition: %q", got)
	}
	if got := siteNames(t, editorial, asAdmin); got["shop"] != "Our Shop" {
		t.Errorf("what the selector calls it: %v", got)
	}
	if got := env.read("sites/shop/index.yaml"); !strings.Contains(got, "type: page") || !strings.Contains(got, "Our Shop") {
		t.Errorf("the home page: %q", got)
	}
	if w := do(editorial, "GET", "/", asEditor, host("shop.test")); w.Code != 200 || title(w) != "Our Shop" {
		t.Errorf("the editorial server serves the new site at once: %d %q", w.Code, title(w))
	}
	if w := do(editorial, "GET", "/_camus/api/sites", asEditor); !strings.Contains(w.Body.String(), `"name":"shop"`) {
		t.Errorf("the editors see the new site: %s", w.Body)
	}
	if w := do(env.handler("live"), "GET", "/", host("shop.test")); w.Code != 404 {
		t.Errorf("nothing is live yet: %d", w.Code)
	}

	// Publishing takes the definitions along; the live server takes its sites from the release.
	publish(t, editorial, "Start")
	if w := do(env.handler("live"), "GET", "/", host("shop.test")); w.Code != 200 || title(w) != "Our Shop" {
		t.Errorf("live after the publish: %d %q", w.Code, title(w))
	}
	if s := listStore(t, editorial)["shop"]; s.Live != "same" {
		t.Errorf("published as it is: %+v", s)
	}

	// Taking a site off the net: the editorial server still shows it, live does after the publish of the site.
	shop := listStore(t, editorial)["shop"]
	if w := do(editorial, "PUT", "/_camus/api/site-store/shop", `{"hosts":["shop.test"],"disabled":true,"version":"stale"}`, asAdmin); w.Code != 409 {
		t.Errorf("a stale version: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/site-store/shop", `{"hosts":["shop.test"],"timezone":"Europe/Berlin","disabled":true,"version":"`+shop.Version+`"}`, asAdmin); w.Code != 200 {
		t.Fatalf("disable: %d %s", w.Code, w.Body)
	}
	if s := listStore(t, editorial)["shop"]; s.Live != "changed" || !s.Definition.Disabled {
		t.Errorf("changed, not live yet: %+v", s)
	}
	if w := do(editorial, "GET", "/", asEditor, host("shop.test")); w.Code != 200 {
		t.Errorf("the editors still see a disabled site: %d", w.Code)
	}
	b, _ := getChanges(t, editorial, "/_camus/api/changes")
	if len(b.Groups) != 1 || b.Groups[0].Scope != "site:shop" || len(b.Changes) != 1 || b.Changes[0].Path != "/site-store/shop.yaml" || b.Changes[0].Type != "site" {
		t.Errorf("the change belongs to the site: %+v", b)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites":["shop"]}`, asEditor); w.Code != 201 {
		t.Fatalf("publish the site: %d %s", w.Code, w.Body)
	}
	if w := do(env.handler("live"), "GET", "/", host("shop.test")); w.Code != 404 || !strings.Contains(w.Body.String(), "site disabled") {
		t.Errorf("live answers a disabled site with 404 and does not hand its host to the default site: %d %s", w.Code, w.Body)
	}

	// The default site: making another one the default takes it from demo.
	if w := do(editorial, "PUT", "/_camus/api/site-store/shop", `{"hosts":["shop.test"],"default":true}`, asAdmin); w.Code != 200 {
		t.Fatalf("default: %d %s", w.Code, w.Body)
	}
	if got := env.read("site-store/demo.yaml"); strings.Contains(got, "default") {
		t.Errorf("demo is no longer the default site: %q", got)
	}
	if s := listStore(t, editorial)["shop"]; s.Definition == nil || !s.Definition.Default {
		t.Errorf("the shop is the default site: %+v", s)
	}
	// On the editorial server, the root of a host that no site names is the UI, default site or not.
	if w := do(editorial, "GET", "/", asEditor, host("unknown.test")); w.Code != http.StatusFound || w.Header().Get("Location") != "/_camus/ui/" {
		t.Errorf("an unknown host opens the editorial UI: %d %q", w.Code, w.Header().Get("Location"))
	}

	// Renaming moves the folder along; live keeps the old name until both are published (alone, the new one would share
	// the host).
	if w := do(editorial, "POST", "/_camus/api/site-store/shop/rename", `{"name":"blog"}`, asAdmin); w.Code != 409 {
		t.Errorf("the name is taken: %d", w.Code)
	}
	w = do(editorial, "POST", "/_camus/api/site-store/shop/rename", `{"name":"kiosk","dry_run":true}`, asAdmin)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"moves_folder":true`) || !strings.Contains(w.Body.String(), `"new_root":"/sites/kiosk"`) || !strings.Contains(w.Body.String(), `"pages":1`) {
		t.Fatalf("rename, dry run: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(env.content, "sites", "kiosk")); err == nil {
		t.Fatal("a dry run writes nothing")
	}
	if w := do(editorial, "POST", "/_camus/api/site-store/shop/rename", `{"name":"kiosk"}`, asAdmin); w.Code != 200 {
		t.Fatalf("rename: %d %s", w.Code, w.Body)
	}
	for rel, want := range map[string]bool{"sites/kiosk/index.yaml": true, "site-store/kiosk.yaml": true, "sites/shop": false, "site-store/shop.yaml": false} {
		if _, err := os.Stat(filepath.Join(env.content, rel)); (err == nil) != want {
			t.Errorf("%s exists: %v, want %v", rel, err == nil, want)
		}
	}
	if w := do(editorial, "GET", "/_camus/preview/kiosk/", asEditor); title(w) != "Our Shop" {
		t.Errorf("the renamed site: %q", title(w))
	}
	if s := listStore(t, editorial); s["shop"].Live != "deleted" || s["kiosk"].Live != "new" {
		t.Errorf("live still has the old name: %+v", s)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites":["kiosk"]}`, asEditor); w.Code != 422 || !strings.Contains(w.Body.String(), "shop.test") {
		t.Errorf("the new name alone would share its host with the old one: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites":["kiosk","shop"]}`, asEditor); w.Code != 422 || !strings.Contains(w.Body.String(), "only one default site") {
		t.Errorf("demo is still the default site in the release: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites":["kiosk","shop","demo"]}`, asEditor); w.Code != 201 {
		t.Fatalf("publish all three: %d %s", w.Code, w.Body)
	}

	// Deleting: first what goes, then the definition and the folder.
	w = do(editorial, "POST", "/_camus/api/site-store/kiosk/delete", `{"dry_run":true}`, asAdmin)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"total_files":1`) {
		t.Fatalf("delete, dry run: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/site-store/kiosk/delete", `{}`, asAdmin); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(env.content, "sites", "kiosk")); err == nil {
		t.Error("the folder goes with the site")
	}
	if w := do(editorial, "GET", "/_camus/preview/kiosk/", asEditor); w.Code != 404 {
		t.Errorf("the deleted site: %d", w.Code)
	}
	if w := do(env.handler("live"), "GET", "/", host("shop.test")); w.Code != 200 {
		t.Errorf("live keeps the site until the next publish: %d", w.Code)
	}
	// Keeping the content: only the definition goes.
	if w := do(editorial, "POST", "/_camus/api/site-store/blog/delete", `{"keep_content":true}`, asAdmin); w.Code != 200 {
		t.Fatalf("delete the definition only: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(env.content, "sites", "blog", "index.yaml")); err != nil {
		t.Error("the content stays")
	}

	// Creating a site for a folder that holds content already adopts it as it is.
	w = do(editorial, "POST", "/_camus/api/site-store", `{"name":"blog","hosts":["blog.test"]}`, asAdmin)
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"adopted":true`) || !strings.Contains(env.read("sites/blog/index.yaml"), "title: Blog") {
		t.Errorf("adopt: %d %s", w.Code, w.Body)
	}
}

// The files of the site store may be written from outside (an operator): the editorial server notices, lists what
// cannot be used, and refuses to publish it.
func TestTheSiteStoreCanBeWrittenFromOutside(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	env.write("sites/outside/index.yaml", "type: page\ntitle: From outside\n")
	env.write("site-store/outside.yaml", "hosts: [outside.test]\n")
	env.write("site-store/broken.yaml", "hosts: [broken.test\n")
	env.write("site-store/double.yaml", "hosts: [blog.test]\n")
	env.write("site-store/.hidden.yaml", "hosts: [hidden.test]\n") // like the "..data" of a mounted ConfigMap

	sites := listStore(t, editorial)
	if len(sites) != 5 || sites["broken"].Definition != nil || len(sites["broken"].Problems) != 1 || !strings.Contains(strings.Join(sites["double"].Problems, ""), "belongs to the site blog") {
		t.Fatalf("the store with its problems: %+v", sites)
	}
	if w := do(editorial, "GET", "/", asEditor, host("outside.test")); title(w) != "From outside" {
		t.Errorf("a site written from outside is served: %q", title(w))
	}
	if w := do(editorial, "GET", "/", asEditor, host("blog.test")); title(w) != "Blog" {
		t.Errorf("a host stays with the site that had it: %q", title(w))
	}
	w := do(editorial, "POST", "/_camus/api/publish", `{}`, asEditor)
	var refused struct {
		SiteProblems []string `json:"site_problems"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &refused)
	if w.Code != 422 || len(refused.SiteProblems) != 2 {
		t.Errorf("publishing is refused while the store has problems: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/site-store/broken/rename", `{"name":"whole"}`, asAdmin); w.Code != 422 {
		t.Errorf("a file that cannot be read is not renamed: %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/api/site-store/broken/delete", `{}`, asAdmin); w.Code != 422 {
		t.Errorf("its folder is not known for certain: %d", w.Code)
	}
	for _, name := range []string{"broken", "double"} {
		if w := do(editorial, "POST", "/_camus/api/site-store/"+name+"/delete", `{"keep_content":true}`, asAdmin); w.Code != 200 {
			t.Errorf("delete %s: %d %s", name, w.Code, w.Body)
		}
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/site-store/new.yaml", "hosts: [new.test\n", asAdmin); w.Code != 422 {
		t.Errorf("a definition that cannot be read is refused: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/site-store/new.yaml", "hosts: [new.test]\n", asEditor); w.Code != 403 {
		t.Errorf("only administrators write the site store: %d", w.Code)
	}
	publish(t, editorial, "With the site from outside")
	if w := do(env.handler("live"), "GET", "/", host("outside.test")); title(w) != "From outside" {
		t.Errorf("live: %q", title(w))
	}
}
