package server_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Theme files run in the origin of the editorial UI and _site.yaml chooses the theme: an editor (even one who may
// publish) must not reach them through any of the generic editing endpoints, only an administrator may. Otherwise an
// editor could plant a script in a template that acts with the session of the next administrator who opens a preview.
func TestEditorsCannotWriteThemeFilesOrSiteSettings(t *testing.T) {
	env := newEnv(t)
	env.write("sites/blog/_site.yaml", "type: site\ntitle: blog\n")
	env.write("themes/mini/theme.yaml", "title: Mini\nversion: 1\n")
	editorial := env.handler("editorial")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	var rels []struct{ ID string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/releases", asEditor), &rels)
	// Changed since the release, so that restoring them would write something.
	env.write("sites/blog/_site.yaml", "type: site\ntitle: blog 2\n")
	env.write("themes/mini/theme.yaml", "title: Mini 2\nversion: 2\n")
	onlyEditor := func(r *http.Request) {
		r.Header.Set("X-Auth-Request-User", "emil")
		r.Header.Set("X-Auth-Request-Groups", "editor")
	}
	siteFile := "type: site\ntitle: blog\nfields:\n  theme: mini\n"
	template := `<script>fetch("/_camus/api/users",{method:"POST"})</script>`

	refused := []struct {
		name, method, target, body string
	}{
		{"theme manifest", "PUT", "/_camus/api/resources/themes/evil/theme.yaml", "title: Evil\nversion: 1\n"},
		{"theme template", "PUT", "/_camus/api/resources/themes/evil/templates/layout.gohtml", template},
		{"existing theme", "PUT", "/_camus/api/resources/themes/mini/templates/layout.gohtml", template},
		{"delete theme file", "DELETE", "/_camus/api/resources/themes/mini/theme.yaml", ""},
		{"site settings", "PUT", "/_camus/api/resources/sites/blog/_site.yaml", siteFile},
		{"site settings, other case", "PUT", "/_camus/api/resources/sites/blog/_SITE.yaml", siteFile},
		{"site settings, .yml", "PUT", "/_camus/api/resources/sites/blog/_site.yml", siteFile},
		{"delete site settings", "DELETE", "/_camus/api/resources/sites/blog/_site.yaml", ""},
		{"site settings as a model", "PUT", "/_camus/api/models/sites/blog/_site.yaml", `{"yaml":"type: site\ntitle: blog\nfields:\n  theme: mini\n"}`},
		{"site settings, direct editing", "PATCH", "/_camus/api/models/sites/blog/_site.yaml", `{"set":[{"path":"title","value":"x"}]}`},
		{"copy onto the site settings", "POST", "/_camus/api/files/copy", `{"source":"/sites/blog/index.yaml","target":"/sites/blog/_site.yml"}`},
		{"restore a theme file", "POST", "/_camus/api/releases/" + rels[0].ID + "/restore", `{"path":"/themes/mini","overwrite":true}`},
		{"restore the site settings", "POST", "/_camus/api/releases/" + rels[0].ID + "/restore", `{"path":"/sites/blog/_site.yaml","overwrite":true}`},
	}
	for _, who := range []struct {
		name string
		opt  func(*http.Request)
	}{{"editor", onlyEditor}, {"editor and publisher", asEditor}} {
		for _, c := range refused {
			if w := do(editorial, c.method, c.target, c.body, who.opt); w.Code != http.StatusForbidden {
				t.Errorf("%s, %s: want 403, got %d %s", who.name, c.name, w.Code, w.Body)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(env.content, "themes", "evil")); !os.IsNotExist(err) {
		t.Errorf("nothing of the refused theme was written: %v", err)
	}
	if got := env.read("sites/blog/_site.yaml"); got != "type: site\ntitle: blog 2\n" {
		t.Errorf("the site settings are unchanged: %q", got)
	}
	if got := env.read("themes/mini/theme.yaml"); got != "title: Mini 2\nversion: 2\n" {
		t.Errorf("the theme is unchanged: %q", got)
	}

	// Content stays the editors' business, and an administrator may still write everything.
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/about.yaml", "type: page\ntitle: About\n", onlyEditor); w.Code != 204 {
		t.Errorf("an editor saves a page: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/_navigation.yaml", "type: navigation\ntitle: Navigation\n", onlyEditor); w.Code != 204 {
		t.Errorf("an editor saves the navigation: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/themes/mini/templates/x.gohtml", "<p>ok</p>", asAdmin); w.Code != 204 {
		t.Errorf("an administrator writes a theme file: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/_site.yaml", siteFile, asAdmin); w.Code != 204 {
		t.Errorf("an administrator writes the site settings: %d %s", w.Code, w.Body)
	}
	// The dedicated endpoint for the theme settings keeps its role (publisher).
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/theme/settings", `{"settings":{}}`, asEditor); w.Code == http.StatusForbidden {
		t.Errorf("a publisher changes the theme settings: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/_site.yaml", siteFile, onlyEditor); !strings.Contains(w.Body.String(), "administrator") {
		t.Errorf("the refusal says why: %s", w.Body)
	}
}

// The access of a page protects it under every address that shows it: the extensions .json, .html and .ics only
// choose another view of the same page, so "/intranet.json" must not hand out what "/intranet" refuses. That of a
// folder protects everything in it.
func TestAccessCoversEveryViewOfAPage(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/intranet.yaml",
		"type: page\ntitle: Secret\nmeta: {access: [employee]}\nfields:\n  body: internal only\n")
	env.write("sites/demo/intranet/_meta/_folder.yaml", "access: [employee]\n")
	env.write("sites/demo/intranet/plan.yaml", "type: page\ntitle: Secret plan\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })
	employee := func(r *http.Request) {
		r.Header.Set("X-Auth-Request-User", "eva")
		r.Header.Set("X-Auth-Request-Groups", "employee")
	}
	for _, address := range []string{"/intranet", "/intranet.json", "/intranet.html", "/intranet.ics", "/intranet/plan", "/intranet/plan.json"} {
		if w := do(live, "GET", address); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "Secret") {
			t.Errorf("%s without the role: want 401, got %d %s", address, w.Code, w.Body)
		}
	}
	// With the role, /intranet.html is sent to the one address of the page; without it, the redirect would already
	// tell that the page exists, so the access comes first (above).
	if w := do(live, "GET", "/intranet.html", employee); w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/intranet" {
		t.Errorf("/intranet.html with the role: want 301 to /intranet, got %d %v", w.Code, w.Header())
	}
	for _, address := range []string{"/intranet", "/intranet.json", "/intranet/plan.json"} {
		w := do(live, "GET", address, employee)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Secret") {
			t.Errorf("%s with the role: want 200, got %d %s", address, w.Code, w.Body)
		}
		if cc := w.Header().Get("Cache-Control"); strings.Contains(cc, "public") {
			t.Errorf("%s is not public and must not be cached as such: %q", address, cc)
		}
	}
}

// A list shows the pages of a folder of its own site. A source such as "../blog/posts" must not climb out of the site
// root into another site (or anywhere else in the file system). Publishing refuses it (it is no folder path of the
// site), and the renderer keeps it inside the site all the same: for pages that are only in the working tree, and for
// releases from before the check.
func TestListSourceStaysInsideItsSite(t *testing.T) {
	env := newEnv(t)
	env.write("sites/blog/posts/secret.yaml", "type: article\ntitle: Only in the blog\n")
	env.write("sites/demo/news/own.yaml", "type: article\ntitle: Own report\n")
	for i, source := range []string{"../blog/posts", "/../blog/posts", "news/../../blog/posts", "../../sites/blog/posts"} {
		env.write(fmt.Sprintf("sites/demo/list-%d.yaml", i), fmt.Sprintf("type: article-list\ntitle: List\nfields:\n  source: %q\n", source))
	}
	env.write("sites/demo/list-own.yaml", "type: article-list\ntitle: List\nfields:\n  source: /news\n")
	if err := env.publishAll(); err == nil || strings.Count(err.Error(), "must be a folder path of the site") < 4 {
		t.Fatalf("publishing refuses every source outside the site: %v", err)
	}
	editorial := env.handler("editorial")
	for i := 0; i < 4; i++ {
		if w := do(editorial, "GET", fmt.Sprintf("/list-%d.json", i), asEditor); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "Only in the blog") {
			t.Errorf("list %d shows a page of another site: %d %s", i, w.Code, w.Body)
		}
	}
	if w := do(editorial, "GET", "/list-own.json", asEditor); !strings.Contains(w.Body.String(), "Own report") {
		t.Errorf("a list of its own folder still works: %d %s", w.Code, w.Body)
	}
}
