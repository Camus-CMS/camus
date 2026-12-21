package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/catalog"
)

// testCatalog is a catalog of files behind a web server, as camus package index makes it.
type testCatalog struct {
	t      *testing.T
	key    *catalog.PrivateKey
	public *catalog.PublicKey
	mu     sync.Mutex
	files  fstest.MapFS
	served map[string][]byte // what the server answers in place of a file
	srv    *httptest.Server
}

func newTestCatalog(t *testing.T) *testCatalog {
	t.Helper()
	dir := t.TempDir()
	public, err := catalog.GenerateKey(dir, "test-2026")
	if err != nil {
		t.Fatal(err)
	}
	private, err := catalog.ReadPrivateKey(filepath.Join(dir, "test-2026.key"))
	if err != nil {
		t.Fatal(err)
	}
	c := &testCatalog{t: t, key: private, public: public, files: fstest.MapFS{}, served: map[string][]byte{}}
	c.srv = httptest.NewServer(http.HandlerFunc(c.serve))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *testCatalog) serve(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	name := strings.TrimPrefix(r.URL.Path, "/")
	if data, ok := c.served[name]; ok {
		_, _ = w.Write(data)
		return
	}
	if name == "packages.json" {
		ix, _, _, err := catalog.BuildIndex(context.Background(), c.files, catalog.Folder{Keys: []*catalog.PublicKey{c.public}})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(ix)
		return
	}
	if file, ok := c.files[name]; ok {
		_, _ = w.Write(file.Data)
		return
	}
	http.NotFound(w, r)
}

// add packs the files (relative path → content) as the package name, signs it and puts it into the catalog.
func (c *testCatalog) add(name string, files map[string]string) {
	c.t.Helper()
	c.addAt(name, files, time.Now())
}

// addAt adds the package as add does, signed as published at the time.
func (c *testCatalog) addAt(name string, files map[string]string, published time.Time) {
	c.t.Helper()
	fsys := fstest.MapFS{}
	for p, content := range files {
		fsys[p] = &fstest.MapFile{Data: []byte(content)}
	}
	pkg, data, err := catalog.Pack(context.Background(), fsys, name)
	if err != nil {
		c.t.Fatal(err)
	}
	signature, err := catalog.Sign(catalog.NewStatement("catalog.example.org", pkg, data, published), c.key)
	if err != nil {
		c.t.Fatal(err)
	}
	sig, _ := json.Marshal(signature)
	file := catalog.FileName(pkg.Name, pkg.Version)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.files[file], c.files[file+".sig"] = &fstest.MapFile{Data: data}, &fstest.MapFile{Data: sig}
}

// withdraw withdraws a version of the catalog.
func (c *testCatalog) withdraw(name, version, reason string) {
	c.t.Helper()
	c.withdrawAs(name, version, reason, false)
}

// switchOff withdraws a version of the catalog and switches it off where it is installed.
func (c *testCatalog) switchOff(name, version, reason string) {
	c.t.Helper()
	c.withdrawAs(name, version, reason, true)
}

// withdrawAs withdraws a version of the catalog, switched off or not.
func (c *testCatalog) withdrawAs(name, version, reason string, switchOff bool) {
	c.t.Helper()
	signed, err := catalog.Withdraw(catalog.NewWithdrawal("catalog.example.org", name, version, reason, time.Now(),
		switchOff), c.key)
	if err != nil {
		c.t.Fatal(err)
	}
	data, _ := json.Marshal(signed)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.files[catalog.FileName(name, version)+".withdrawn"] = &fstest.MapFile{Data: data}
}

// takeBack takes the withdrawal of a version back.
func (c *testCatalog) takeBack(name, version string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.files, catalog.FileName(name, version)+".withdrawn")
}

// source is the configuration of the catalog, whose new versions are offered at once.
func (c *testCatalog) source() string { return c.sourceWith("0") }

// sourceWith is the configuration of the catalog with the minimum age of a version.
func (c *testCatalog) sourceWith(minAge string) string {
	return fmt.Sprintf("catalog:\n  sources:\n    - url: %s/packages.json\n      keys: {test-2026: %q}\n"+
		"      min_age: %s\n", c.srv.URL, c.public.Encoded(), minAge)
}

// catalogSHA is the hash of the ZIP of the version of the package the catalog of the server offers.
func catalogSHA(t *testing.T, editorial http.Handler, name, version string) string {
	t.Helper()
	var view struct {
		Sources []struct {
			Packages []struct {
				Name     string `json:"name"`
				Versions []struct {
					Version string `json:"version"`
					SHA256  string `json:"sha256"`
				} `json:"versions"`
			} `json:"packages"`
		} `json:"sources"`
	}
	w := do(editorial, "GET", "/_camus/api/catalog", asAdmin)
	if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil {
		t.Fatalf("the catalog: %d %s", w.Code, w.Body)
	}
	for _, source := range view.Sources {
		for _, pkg := range source.Packages {
			for _, v := range pkg.Versions {
				if pkg.Name == name && v.Version == version {
					return v.SHA256
				}
			}
		}
	}
	t.Fatalf("the catalog offers no %s %s", name, version)
	return ""
}

// tickets is the extension tickets in a version, with changes to its files ("" removes one).
func tickets(version string, changes map[string]string) map[string]string {
	files := map[string]string{
		"extension.yaml":               "title: Tickets\nversion: " + version + "\nlicense: MIT\n",
		"types.yaml":                   "types:\n  ticket:\n    title: Ticket\n    fields:\n      - {name: price, label: Price, type: text}\n",
		"templates/ticket.full.gohtml": `<p class="ticket">{{ .Model.Title }}</p>`,
	}
	for p, content := range changes {
		if content == "" {
			delete(files, p)
		} else {
			files[p] = content
		}
	}
	return files
}

// An extension or a theme is installed from a catalog into the working tree, with its provenance, and updated, asking
// first where that replaces an older version, files changed by hand or a package installed by hand; a version that is
// withdrawn, that a site cannot use or that is not the file the catalog signed is refused. An extension or a theme no
// site uses is removed.
func TestPackagesAreInstalledFromACatalog(t *testing.T) {
	env := newEnv(t)
	shop := newTestCatalog(t)
	shop.add("tickets", tickets("1.0.0", nil))
	shop.add("tickets", tickets("1.1.0", map[string]string{"templates/ticket.teaser.gohtml": `<p>{{ .Model.Title }}</p>`}))
	shop.add("tickets", tickets("0.9.0", nil))
	shop.withdraw("tickets", "0.9.0", "the prices were lost")
	shop.add("stage", map[string]string{
		"theme.yaml":                    "title: Stage\nversion: 1.0.0\n",
		"templates/default.full.gohtml": "<h1>{{ .Model.Title }}</h1>",
	})
	env.configure(shop.source())
	editorial := env.handler("editorial")
	source := shop.srv.URL + "/packages.json"
	install := func(name, version string, confirm bool) *httptest.ResponseRecorder {
		sha := ""
		if confirm { // a confirmation names the package it agrees to
			sha = catalogSHA(t, editorial, name, version)
		}
		body := fmt.Sprintf(`{"source":%q,"name":%q,"version":%q,"sha256":%q,"confirm":%v}`, source, name, version,
			sha, confirm)
		return do(editorial, "POST", "/_camus/api/catalog/install", body, asAdmin)
	}
	view := func() map[string]any {
		t.Helper()
		w := do(editorial, "GET", "/_camus/api/catalog", asAdmin)
		var out struct {
			Sources []struct {
				Catalog  string           `json:"catalog"`
				Error    string           `json:"error"`
				Problems []string         `json:"problems"`
				Packages []map[string]any `json:"packages"`
			} `json:"sources"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 || len(out.Sources) != 1 {
			t.Fatalf("the catalog: %d %s", w.Code, w.Body)
		}
		s := out.Sources[0]
		if s.Catalog != "catalog.example.org" || s.Error != "" || len(s.Problems) != 0 {
			t.Fatalf("the source: %+v", s)
		}
		packages := map[string]any{}
		for _, p := range s.Packages {
			packages[p["name"].(string)] = p
		}
		return packages
	}

	if w := do(editorial, "GET", "/_camus/api/catalog", asEditor); w.Code != 403 {
		t.Errorf("the catalog is for administrators: %d", w.Code)
	}
	ticketsOffer := view()["tickets"].(map[string]any)
	if ticketsOffer["newest"] != "1.1.0" || ticketsOffer["installed"] != nil || len(ticketsOffer["versions"].([]any)) != 2 {
		t.Errorf("tickets in the catalog: %v", ticketsOffer)
	}
	if w := do(editorial, "POST", "/_camus/api/catalog/install", `{"source":"`+source+`","name":"tickets"}`, asEditor); w.Code != 403 {
		t.Errorf("installing is for administrators: %d", w.Code)
	}
	for what, tc := range map[string]struct {
		w    *httptest.ResponseRecorder
		code int
	}{
		"an unknown source":   {do(editorial, "POST", "/_camus/api/catalog/install", `{"source":"https://other.example.org/p.json","name":"tickets"}`, asAdmin), 404},
		"an unknown package":  {install("nothing", "", false), 404},
		"an unknown version":  {install("tickets", "2.0.0", false), 404},
		"a version withdrawn": {install("tickets", "0.9.0", false), 422},
	} {
		if tc.w.Code != tc.code {
			t.Errorf("%s: want %d, got %d %s", what, tc.code, tc.w.Code, tc.w.Body)
		}
	}

	// The first installation: the files with package.yaml, in the working tree.
	if w := install("tickets", "1.0.0", false); w.Code != 201 || !strings.Contains(w.Body.String(), `"catalog":"catalog.example.org"`) {
		t.Fatalf("install: %d %s", w.Code, w.Body)
	}
	provenance := env.read("extensions/tickets/package.yaml")
	for _, want := range []string{
		"catalog: catalog.example.org", "version: 1.0.0", "key: test-2026", "installed_by: root",
		"templates/ticket.full.gohtml: ",
	} {
		if !strings.Contains(provenance, want) {
			t.Errorf("package.yaml lacks %q:\n%s", want, provenance)
		}
	}
	if list := do(editorial, "GET", "/_camus/api/extensions", asEditor).Body.String(); !strings.Contains(list, `"origin":{"catalog":"catalog.example.org"`) {
		t.Errorf("the list names where the extension came from: %s", list)
	}
	if w := install("tickets", "1.0.0", false); w.Code != 200 || !strings.Contains(w.Body.String(), `"unchanged":true`) {
		t.Errorf("the same version again: %d %s", w.Code, w.Body)
	}
	installed := view()["tickets"].(map[string]any)["installed"].(map[string]any)
	if installed["version"] != "1.0.0" || installed["update"] != "1.1.0" {
		t.Errorf("the update: %v", installed)
	}

	// The newest version, by default; an older one, and one over files changed by hand, ask first.
	if w := install("tickets", "", false); w.Code != 201 || !strings.Contains(w.Body.String(), `"previous":"1.0.0"`) ||
		!strings.Contains(w.Body.String(), `"version":"1.1.0"`) {
		t.Fatalf("the update: %d %s", w.Code, w.Body)
	}
	if w := install("tickets", "1.0.0", false); w.Code != 409 || !strings.Contains(w.Body.String(), "older than the version installed") {
		t.Errorf("an older version: %d %s", w.Code, w.Body)
	}
	env.write("extensions/tickets/templates/ticket.full.gohtml", "<p>changed by hand</p>")
	if list := do(editorial, "GET", "/_camus/api/extensions", asEditor).Body.String(); !strings.Contains(list, `"changed":["templates/ticket.full.gohtml"]`) {
		t.Errorf("the list names the files changed by hand: %s", list)
	}
	if w := install("tickets", "1.1.0", false); w.Code != 409 || !strings.Contains(w.Body.String(), "changed by hand") {
		t.Errorf("over files changed by hand: %d %s", w.Code, w.Body)
	}
	if w := install("tickets", "1.0.0", true); w.Code != 201 {
		t.Fatalf("confirmed: %d %s", w.Code, w.Body)
	}
	if got := env.read("extensions/tickets/templates/ticket.full.gohtml"); strings.Contains(got, "by hand") {
		t.Errorf("the version of the catalog replaces the files changed: %s", got)
	}
	if _, err := os.Stat(filepath.Join(env.content, "extensions/tickets/templates/ticket.teaser.gohtml")); !os.IsNotExist(err) {
		t.Errorf("a file of the newer version stays: %v", err)
	}

	// A version the blog cannot use is refused, with the problems.
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/extensions", `{"extensions":["tickets"]}`, asAdmin); w.Code != 200 {
		t.Fatalf("the blog takes the extension: %d %s", w.Code, w.Body)
	}
	shop.add("tickets", tickets("1.2.0", map[string]string{
		"types.yaml":                   "types:\n  article:\n    fields:\n      - {name: seats, label: Seats, type: text, required: true}\n",
		"templates/ticket.full.gohtml": "",
	}))
	editorial = env.handler("editorial") // a new server fetches the index anew
	if w := install("tickets", "1.2.0", false); w.Code != 422 || !strings.Contains(w.Body.String(), `"problems":["blog: `) {
		t.Errorf("a version the blog cannot use: %d %s", w.Code, w.Body)
	}

	// The catalog serves another file than it signed.
	shop.add("tickets", tickets("1.3.0", nil))
	shop.served["tickets-1.3.0.zip"] = []byte("not the file signed")
	editorial = env.handler("editorial")
	if w := install("tickets", "1.3.0", true); w.Code != 502 || !strings.Contains(w.Body.String(), "not the file the catalog signed") {
		t.Errorf("another file: %d %s", w.Code, w.Body)
	}

	// A version for other versions of Camus is offered, but not installed.
	shop.add("tickets", tickets("1.4.0", map[string]string{"extension.yaml": "title: Tickets\nversion: 1.4.0\ncamus: \">=99\"\n"}))
	editorial = env.handler("editorial")
	if w := install("tickets", "1.4.0", true); w.Code != 422 || !strings.Contains(w.Body.String(), `is for Camus \u003e=99, this is 0.`) {
		t.Errorf("a version for another Camus: %d %s", w.Code, w.Body)
	}

	// The version installed is withdrawn: the catalog says so.
	shop.withdraw("tickets", "1.0.0", "a hole in the form")
	editorial = env.handler("editorial")
	installed = view()["tickets"].(map[string]any)["installed"].(map[string]any)
	if installed["withdrawn"] != "a hole in the form" || installed["update"] != "1.3.0" {
		t.Errorf("withdrawn: %v", installed)
	}

	// An upload by hand is local: installing from the catalog over it asks first.
	if w := do(editorial, "PUT", "/_camus/api/extensions/tickets", zipOf(tickets("1.1.0", nil)), asAdmin); w.Code != 201 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(env.content, "extensions/tickets/package.yaml")); !os.IsNotExist(err) {
		t.Errorf("an upload has no provenance: %v", err)
	}
	if w := install("tickets", "1.1.0", false); w.Code != 409 || !strings.Contains(w.Body.String(), "installed by hand") {
		t.Errorf("over an upload: %d %s", w.Code, w.Body)
	}

	// A theme alone, under /themes.
	if w := install("stage", "", false); w.Code != 201 || !strings.Contains(w.Body.String(), `"kind":"theme"`) {
		t.Fatalf("the theme: %d %s", w.Code, w.Body)
	}
	if list := do(editorial, "GET", "/_camus/api/themes", asEditor).Body.String(); !strings.Contains(list, `"origin":{"catalog":"catalog.example.org"`) {
		t.Errorf("the themes name where one came from: %s", list)
	}

	// Removing: not while a site uses it.
	if w := do(editorial, "DELETE", "/_camus/api/extensions/tickets", asAdmin); w.Code != 409 || !strings.Contains(w.Body.String(), `"used_by":["blog"]`) {
		t.Errorf("an extension the blog uses: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/extensions", `{"extensions":[]}`, asAdmin); w.Code != 200 {
		t.Fatalf("the blog leaves the extension: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/api/extensions/tickets", asEditor); w.Code != 403 {
		t.Errorf("removing is for administrators: %d", w.Code)
	}
	if w := do(editorial, "DELETE", "/_camus/api/extensions/tickets", asAdmin); w.Code != 200 {
		t.Errorf("remove: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(env.content, "extensions/tickets")); !os.IsNotExist(err) {
		t.Errorf("the extension stays, or its empty folders: %v", err)
	}
	if w := do(editorial, "DELETE", "/_camus/api/extensions/tickets", asAdmin); w.Code != 404 {
		t.Errorf("again: %d", w.Code)
	}
	if w := do(editorial, "DELETE", "/_camus/api/themes/stage", asAdmin); w.Code != 200 {
		t.Errorf("remove the theme: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/api/themes/camus-default", asAdmin); w.Code != 400 {
		t.Errorf("the built-in theme: %d %s", w.Code, w.Body)
	}
}

// Without a catalog, the view is empty and nothing is installed.
// A version new in a catalog is neither offered as an update nor installed as the newest before the minimum age of the
// catalog, counted from when this installation first saw it, however early it says it was published, and a restart
// does not start the waiting again; what the catalog offered when it was first looked at counts from when it was
// published. Installing a version that waits asks first, and a confirmation names the package it agrees to by the hash
// of its ZIP: one the catalog no longer offers so is refused.
func TestANewVersionWaitsForTheMinimumAgeOfItsCatalog(t *testing.T) {
	env := newEnv(t)
	shop := newTestCatalog(t)
	shop.addAt("tickets", tickets("1.0.0", nil), time.Now().Add(-10*24*time.Hour))
	shop.addAt("tickets", tickets("1.1.0", nil), time.Now().Add(-time.Hour))
	env.configure(shop.sourceWith("72h"))
	editorial := env.handler("editorial")
	source := shop.srv.URL + "/packages.json"
	type version struct {
		Version   string `json:"version"`
		SHA256    string `json:"sha256"`
		Available string `json:"available"`
	}
	type offer struct {
		Newest    string         `json:"newest"`
		Next      map[string]any `json:"next"`
		Versions  []version      `json:"versions"`
		Installed map[string]any `json:"installed"`
	}
	view := func() offer {
		t.Helper()
		var out struct {
			Sources []struct {
				Packages []offer `json:"packages"`
			} `json:"sources"`
		}
		w := do(editorial, "GET", "/_camus/api/catalog", asAdmin)
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out.Sources) != 1 ||
			len(out.Sources[0].Packages) != 1 {
			t.Fatalf("the catalog: %d %s", w.Code, w.Body)
		}
		return out.Sources[0].Packages[0]
	}
	waits := func(seen offer, number string) time.Time {
		t.Helper()
		for _, v := range seen.Versions {
			if v.Version == number {
				at, err := time.Parse(time.RFC3339, v.Available)
				if err != nil {
					t.Fatalf("%s does not wait: %+v", number, v)
				}
				return at
			}
		}
		t.Fatalf("no version %s: %+v", number, seen)
		return time.Time{}
	}
	install := func(body string) *httptest.ResponseRecorder {
		return do(editorial, "POST", "/_camus/api/catalog/install", `{"source":"`+source+`",`+body+`}`, asAdmin)
	}

	// At the first look, a version long there is offered, and one published an hour ago waits for the rest of it.
	first := view()
	if first.Newest != "1.0.0" || first.Next["version"] != "1.1.0" {
		t.Errorf("the first look: newest %q, next %v", first.Newest, first.Next)
	}
	if at := waits(first, "1.1.0"); at.Before(time.Now().Add(70*time.Hour)) || at.After(time.Now().Add(72*time.Hour)) {
		t.Errorf("1.1.0 waits until %v", at)
	}
	if w := install(`"name":"tickets"`); w.Code != 201 || !strings.Contains(w.Body.String(), `"version":"1.0.0"`) {
		t.Fatalf("the newest is the one offered: %d %s", w.Code, w.Body)
	}

	// A version that comes later waits from when it was first seen, not from the time it was signed with; a new
	// server keeps that time.
	shop.addAt("tickets", tickets("1.2.0", nil), time.Now().Add(-10*24*time.Hour))
	editorial = env.handler("editorial")
	later := view()
	seen := waits(later, "1.2.0")
	if seen.Before(time.Now().Add(71*time.Hour)) || later.Installed["update"] != nil || later.Next["version"] != "1.2.0" {
		t.Errorf("a later version: %v until %v", later, seen)
	}
	editorial = env.handler("editorial")
	if again := waits(view(), "1.2.0"); !again.Equal(seen) {
		t.Errorf("a restart starts the waiting again: %v, before %v", again, seen)
	}

	// Installing it by its number asks first, with the hash of what it would install.
	sha := later.Versions[0].SHA256
	w := install(`"name":"tickets","version":"1.2.0"`)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "1.2.0 is new in the catalog catalog.example.org") ||
		!strings.Contains(w.Body.String(), `"sha256":"`+sha+`"`) {
		t.Fatalf("a version that waits: %d %s", w.Code, w.Body)
	}
	if w := install(`"name":"tickets","version":"1.2.0","confirm":true`); w.Code != 400 {
		t.Errorf("a confirmation without the hash: %d %s", w.Code, w.Body)
	}
	other := `"name":"tickets","version":"1.2.0","confirm":true,"sha256":"` + strings.Repeat("0", 64) + `"`
	if w := install(other); w.Code != 409 || !strings.Contains(w.Body.String(), `"code":"changed"`) {
		t.Errorf("a confirmation of another package: %d %s", w.Code, w.Body)
	}
	if w := install(`"name":"tickets","version":"1.2.0","confirm":true,"sha256":"` + sha + `"`); w.Code != 201 {
		t.Errorf("confirmed: %d %s", w.Code, w.Body)
	}
}

func TestWithoutACatalogNothingIsInstalled(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	if w := do(editorial, "GET", "/_camus/api/catalog", asAdmin); w.Code != 200 || !strings.Contains(w.Body.String(), `"sources":[]`) {
		t.Errorf("the view: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/catalog/install", `{"source":"https://catalog.example.org/packages.json","name":"x"}`, asAdmin); w.Code != 404 {
		t.Errorf("install: %d %s", w.Code, w.Body)
	}
}

// A folder of ZIPs without signatures is a catalog for the development of packages: its packages are installed as they
// are, and package.yaml and the list say that they are unsigned. The pictures of a catalog come through the editorial
// server, for administrators, and only those its index names.
func TestPackagesAreInstalledFromAnUnsignedFolder(t *testing.T) {
	env := newEnv(t)
	dir := t.TempDir()
	files := tickets("1.0.0", map[string]string{
		"extension.yaml": "title: Tickets\nversion: 1.0.0\nicon: icon.svg\n",
		"icon.svg":       "<svg/>",
	})
	fsys := fstest.MapFS{}
	for p, content := range files {
		fsys[p] = &fstest.MapFile{Data: []byte(content)}
	}
	pkg, data, err := catalog.Pack(context.Background(), fsys, "tickets")
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{
		catalog.FileName(pkg.Name, pkg.Version): data,
		"tickets.yaml":                          []byte("pictures: [tickets-hall.webp]\ntags: [events]\n"),
		"tickets-hall.webp":                     []byte("RIFF-hall"),
		"secret.webp":                           []byte("not offered"),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env.configure(fmt.Sprintf("catalog:\n  sources:\n    - dir: %s\n      unsigned: true\n", dir))
	editorial := env.handler("editorial")

	w := do(editorial, "GET", "/_camus/api/catalog", asAdmin)
	var view struct {
		Sources []struct {
			Address  string           `json:"address"`
			Unsigned bool             `json:"unsigned"`
			Catalog  string           `json:"catalog"`
			Problems []string         `json:"problems"`
			Packages []map[string]any `json:"packages"`
		} `json:"sources"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || len(view.Sources) != 1 {
		t.Fatalf("the catalog: %d %s", w.Code, w.Body)
	}
	if s := view.Sources[0]; s.Address != dir || !s.Unsigned || s.Catalog != catalog.UnsignedCatalog ||
		len(s.Problems) != 0 || len(s.Packages) != 1 || s.Packages[0]["newest"] != "1.0.0" ||
		s.Packages[0]["icon"] != "tickets-1.0.0-icon.svg" || s.Packages[0]["pictures"].([]any)[0] != "tickets-hall.webp" {
		t.Fatalf("the folder: %+v", s)
	}

	body := fmt.Sprintf(`{"source":%q,"name":"tickets"}`, dir)
	if w := do(editorial, "POST", "/_camus/api/catalog/install", body, asAdmin); w.Code != 201 ||
		!strings.Contains(w.Body.String(), `"unsigned":true`) || strings.Contains(w.Body.String(), `"key"`) {
		t.Fatalf("install: %d %s", w.Code, w.Body)
	}
	provenance := env.read("extensions/tickets/package.yaml")
	for _, want := range []string{"catalog: localhost", "source: " + dir, "unsigned: true"} {
		if !strings.Contains(provenance, want) {
			t.Errorf("package.yaml lacks %q:\n%s", want, provenance)
		}
	}
	if strings.Contains(provenance, "key:") || strings.Contains(provenance, "signature:") {
		t.Errorf("package.yaml names a key:\n%s", provenance)
	}
	if list := do(editorial, "GET", "/_camus/api/extensions", asEditor).Body.String(); !strings.Contains(list, `"unsigned":true`) {
		t.Errorf("the list says that it is unsigned: %s", list)
	}

	image := func(address string, who func(*http.Request)) *httptest.ResponseRecorder {
		return do(editorial, "GET", "/_camus/api/catalog/image?source="+url.QueryEscape(dir)+"&url="+url.QueryEscape(address), who)
	}
	if w := image("tickets-1.0.0-icon.svg", asAdmin); w.Code != 200 || w.Body.String() != "<svg/>" ||
		w.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the icon: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := image("tickets-hall.webp", asAdmin); w.Code != 200 || w.Body.String() != "RIFF-hall" {
		t.Errorf("a picture: %d %s", w.Code, w.Body)
	}
	if w := image("tickets-hall.webp", asEditor); w.Code != 403 {
		t.Errorf("the pictures are for administrators: %d", w.Code)
	}
	for _, address := range []string{"secret.webp", "../" + filepath.Base(dir) + "/secret.webp", catalog.FileName("tickets", "1.0.0")} {
		if w := image(address, asAdmin); w.Code != 404 {
			t.Errorf("%s: %d %s", address, w.Code, w.Body)
		}
	}
	if w := do(editorial, "GET", "/_camus/api/catalog/image?source=/elsewhere&url=x.png", asAdmin); w.Code != 404 {
		t.Errorf("another source: %d", w.Code)
	}
}

// A version its catalog switches off is out of service where it is installed as soon as the editorial server looks at
// the catalog: the preview and the live servers serve the sites that use it without it, a live server that starts
// then too, without a publish and whatever HTML the release keeps. An administrator switches it on again with a reason,
// and off again; a newer version is not switched off, though a release that still has the old one stays covered until
// it is published; a catalog that takes the switch-off back lifts it. The audit records each step.
func TestACatalogSwitchesOffAVersionInstalled(t *testing.T) {
	env := newEnv(t)
	keeper := env.keepSaves()
	shop := newTestCatalog(t)
	stage := func(version string) map[string]string {
		return map[string]string{
			"theme.yaml":                    "title: Stage\nversion: " + version + "\n",
			"templates/default.full.gohtml": `<h1 class="stage">{{ .Model.Title }}</h1>`,
		}
	}
	shop.add("stage", stage("1.0.0"))
	env.configure(shop.source() + "  check: 20ms\n") // the editorial server looks at the catalog all the time
	editorial := env.handler("editorial")
	source := shop.srv.URL + "/packages.json"
	install := func(version string) {
		t.Helper()
		body := fmt.Sprintf(`{"source":%q,"name":"stage","version":%q,"sha256":%q,"confirm":true}`, source, version,
			catalogSHA(t, editorial, "stage", version))
		if w := do(editorial, "POST", "/_camus/api/catalog/install", body, asAdmin); w.Code != 201 {
			t.Fatalf("install %s: %d %s", version, w.Code, w.Body)
		}
	}
	blog := func(r *http.Request) { r.Host = "blog.test"; r.Header.Set("Accept", "text/html") }
	staged := func(server http.Handler, opts ...any) bool {
		w := do(server, "GET", "/", append(opts, blog)...)
		return w.Code == 200 && strings.Contains(w.Body.String(), `class="stage"`)
	}
	// published by the same editorial server: another would look at the catalog too
	publishAll := func() {
		t.Helper()
		if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
			t.Fatalf("publish: %d %s", w.Code, w.Body)
		}
	}
	install("1.0.0")
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/theme", `{"theme":"stage"}`, asAdmin); w.Code != 200 {
		t.Fatalf("select the theme: %d %s", w.Code, w.Body)
	}
	publishAll()
	live := env.handler("live")
	eventually(t, "live serves the theme", func() bool { return staged(live) })

	shop.switchOff("stage", "1.0.0", "Steals passwords")
	eventually(t, "the preview serves the site without the theme", func() bool { return !staged(editorial, asEditor) })
	installed := func() map[string]any {
		t.Helper()
		var view struct {
			Sources []struct {
				Packages []struct {
					Name      string         `json:"name"`
					Installed map[string]any `json:"installed"`
					Withdrawn []struct {
						Version   string `json:"version"`
						SwitchOff bool   `json:"switch_off"`
					} `json:"withdrawn"`
				} `json:"packages"`
			} `json:"sources"`
		}
		w := do(editorial, "GET", "/_camus/api/catalog", asAdmin)
		if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || len(view.Sources) != 1 {
			t.Fatalf("the catalog: %d %s", w.Code, w.Body)
		}
		for _, pkg := range view.Sources[0].Packages {
			if pkg.Name == "stage" {
				if len(pkg.Withdrawn) > 0 && (pkg.Withdrawn[0].Version != "1.0.0" || !pkg.Withdrawn[0].SwitchOff) {
					t.Errorf("the catalog says the version is switched off: %+v", pkg.Withdrawn)
				}
				return pkg.Installed
			}
		}
		t.Fatal("the catalog lacks stage")
		return nil
	}
	switchedOff, _ := installed()["switched_off"].(map[string]any)
	if switchedOff == nil || switchedOff["reason"] != "Steals passwords" || switchedOff["version"] != "1.0.0" ||
		switchedOff["on"] != nil {
		t.Fatalf("the version installed is switched off: %v", installed())
	}
	eventually(t, "live serves the site without the theme", func() bool {
		w := do(live, "GET", "/", blog)
		return w.Code == 200 && !strings.Contains(w.Body.String(), `class="stage"`) &&
			strings.Contains(w.Body.String(), "Blog")
	})
	if staged(env.handler("live")) {
		t.Error("a live server that starts now must serve the site without the theme switched off")
	}
	if events := keeper.Find(audit.ActionPackageSwitchOff); len(events) != 1 || events[0].Actor.User != "" ||
		events[0].Details["installed"] != true || events[0].Details["reason"] != "Steals passwords" {
		t.Errorf("the audit of the switch-off: %+v", events)
	}

	switchBody := func(version string, on bool, reason string) string {
		return fmt.Sprintf(`{"kind":"theme","name":"stage","version":%q,"catalog":"catalog.example.org","on":%v,`+
			`"reason":%q}`, version, on, reason)
	}
	for what, tc := range map[string]struct {
		body string
		as   opt
		code int
	}{
		"an editor":         {switchBody("1.0.0", true, "We checked it"), asEditor, 403},
		"without a reason":  {switchBody("1.0.0", true, " "), asAdmin, 400},
		"another version":   {switchBody("0.9.0", true, "We checked it"), asAdmin, 404},
		"a body not a JSON": {"{", asAdmin, 400},
	} {
		if w := do(editorial, "PUT", "/_camus/api/catalog/switched-off", tc.body, tc.as); w.Code != tc.code {
			t.Errorf("%s: want %d, got %d %s", what, tc.code, w.Code, w.Body)
		}
	}
	if w := do(editorial, "PUT", "/_camus/api/catalog/switched-off", switchBody("1.0.0", true, "We checked it"),
		asAdmin); w.Code != 200 || !strings.Contains(w.Body.String(), `"reason":"We checked it"`) {
		t.Fatalf("switch on again: %d %s", w.Code, w.Body)
	}
	if !staged(editorial, asEditor) {
		t.Error("switched on again, the preview serves the theme")
	}
	eventually(t, "live serves the theme switched on again", func() bool { return staged(live) })
	if on, _ := installed()["switched_off"].(map[string]any)["on"].(map[string]any); on == nil || on["by"] != "root" {
		t.Errorf("who switched it on again: %v", installed())
	}
	if events := keeper.Find(audit.ActionPackageSwitchOn); len(events) != 1 || events[0].Actor.User != "root" ||
		events[0].Details["reason"] != "We checked it" {
		t.Errorf("the audit of switching on again: %+v", events)
	}
	if w := do(editorial, "PUT", "/_camus/api/catalog/switched-off", switchBody("1.0.0", false, ""),
		asAdmin); w.Code != 200 {
		t.Fatalf("switch off again: %d %s", w.Code, w.Body)
	}
	eventually(t, "live serves the site without the theme again", func() bool { return !staged(live) })

	// A newer version is not switched off; the release with the old one stays covered until the new one goes live.
	shop.add("stage", stage("1.1.0"))
	eventually(t, "the catalog offers the newer version", func() bool {
		return strings.Contains(do(editorial, "GET", "/_camus/api/catalog", asAdmin).Body.String(), `"version":"1.1.0"`)
	})
	install("1.1.0")
	if !staged(editorial, asEditor) {
		t.Error("the preview serves the version installed now")
	}
	if staged(live) {
		t.Error("the release with the version switched off stays covered")
	}
	publishAll()
	eventually(t, "live serves the newer version", func() bool { return staged(live) })

	// The catalog takes the switch-off back: the list forgets it.
	shop.takeBack("stage", "1.0.0")
	eventually(t, "the switch-off lifted", func() bool {
		lifted := keeper.Find(audit.ActionPackageSwitchOn)
		return len(lifted) == 2 && lifted[1].Details["lifted"] == true && lifted[1].Actor.User == ""
	})
}
