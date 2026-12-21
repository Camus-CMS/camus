package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// previewLink is a link as the API shows it.
type previewLink struct {
	ID        string   `json:"id"`
	Token     string   `json:"token"`
	Site      string   `json:"site"`
	Pages     []string `json:"pages"`
	Folders   []string `json:"folders"`
	Workspace string   `json:"workspace"`
	Path      string   `json:"path"`
	Mine      bool     `json:"mine"`
}

// makeLink makes a preview link through the API.
func makeLink(t *testing.T, editorial http.Handler, body string, who func(*http.Request)) previewLink {
	t.Helper()
	w := do(editorial, "POST", "/_camus/api/preview-links", body, who)
	if w.Code != http.StatusCreated {
		t.Fatalf("make a preview link: %d %s", w.Code, w.Body)
	}
	var link previewLink
	if err := json.Unmarshal(w.Body.Bytes(), &link); err != nil {
		t.Fatal(err)
	}
	return link
}

// A site with a published state and changes since: a new article and a changed list, a folder that only signed-in
// visitors see with a plan the new article shows and a file nobody shows, and another new article nobody shares.
func previewSite(t *testing.T) (*env, http.Handler) {
	t.Helper()
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/news/index.yaml", "type: article-list\ntitle: Reports\nfields: {source: /news}\n")
	env.write("sites/demo/intern/_meta/_folder.yaml", "access: [authenticated]\n")
	env.write("sites/demo/intern/plan.pdf", "%PDF-1.4 plan")
	env.write("sites/demo/intern/secret.pdf", "%PDF-1.4 secret")
	env.write("sites/demo/intern/board.yaml", "type: page\ntitle: Board only\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	env.write("sites/demo/news/new.yaml", "type: article\ntitle: Summer festival\nfields:\n  teaser: Coming soon.\n"+
		"  body: \"The plan: [here](ref:/intern/plan.pdf)\"\n")
	env.write("sites/demo/news/secret.yaml", "type: article\ntitle: Embargo\nfields:\n  teaser: Still secret.\n")
	return env, env.handler("editorial")
}

// An editor makes a link for a new article and the list it appears in: whoever has the address sees both as the
// working tree holds them, without signing in, with a band that says what it is; the list names the new article and
// what is live, not the other article nobody published yet; the plan the article shows comes along, although only
// signed-in visitors see its folder, but not the other file there; a page outside the link answers with a note. The
// answers are kept by no cache and named to no search engine, and no page they link to learns the address. Withdrawn,
// the link opens nothing.
func TestAPreviewLinkShowsItsPagesBeforeTheyArePublished(t *testing.T) {
	env, editorial := previewSite(t)
	link := makeLink(t, editorial,
		`{"paths": ["/sites/demo/news/new.yaml", "/sites/demo/news/index.yaml"], "days": 3, "note": "for Bob"}`,
		asEditor)
	if link.Site != "demo" || len(link.Pages) != 2 || !link.Mine || link.Workspace != "" ||
		link.Path != "/_camus/preview-link/"+link.Token+"/news/new" {
		t.Fatalf("the link: %+v", link)
	}

	page := do(editorial, "GET", link.Path, browser)
	body := page.Body.String()
	if page.Code != http.StatusOK || !strings.Contains(body, "Summer festival") ||
		!strings.Contains(body, `id="camus-preview-band"`) || !strings.Contains(body, "Preview, not published") {
		t.Fatalf("the new article through the link: %d %s", page.Code, body)
	}
	if strings.Contains(body, "camus-edit") || strings.Contains(body, "/_camus/ui/inline") {
		t.Error("the page offers direct editing to whoever has the link")
	}
	if !strings.Contains(body, "/_camus/preview-link/"+link.Token+"/intern/plan.pdf") {
		t.Errorf("the links of the page stay in the preview: %s", body)
	}
	for header, want := range map[string]string{
		"Cache-Control": "private, no-store", "Referrer-Policy": "no-referrer", "X-Robots-Tag": "noindex",
	} {
		if got := page.Header().Get(header); !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", header, got, want)
		}
	}
	if page.Header().Get("Set-Cookie") != "" {
		t.Errorf("a cookie: %s", page.Header().Get("Set-Cookie"))
	}

	list := do(editorial, "GET", link.Base()+"/news", browser).Body.String()
	if !strings.Contains(list, "Summer festival") || !strings.Contains(list, "Article A") ||
		strings.Contains(list, "Embargo") {
		t.Errorf("the list names the article of the link and what is live, nothing else: %s", list)
	}

	if w := do(editorial, "GET", link.Base()+"/intern/plan.pdf"); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "plan") {
		t.Errorf("the plan the article shows: %d %s", w.Code, w.Body)
	}
	for _, address := range []string{"/intern/secret.pdf", "/intern/board", "/news/secret", "/news/a", "/"} {
		w := do(editorial, "GET", link.Base()+address, browser)
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "Not part of this preview") ||
			strings.Contains(w.Body.String(), "secret") && !strings.Contains(address, "secret") ||
			strings.Contains(w.Body.String(), "Board only") || strings.Contains(w.Body.String(), "Still secret") {
			t.Errorf("%s is outside the link: %d %s", address, w.Code, w.Body)
		}
	}
	if w := do(editorial, "GET", link.Base()+"/news/a", browser); !strings.Contains(w.Body.String(),
		`href="https://demo.example/news/a"`) || !strings.Contains(w.Body.String(), link.Path) {
		t.Errorf("the note leads back to the preview and to the live site: %s", w.Body)
	}
	if w := do(editorial, "GET", link.Base()); w.Code != http.StatusFound || w.Header().Get("Location") != link.Path {
		t.Errorf("the address without a page goes to its first page: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := do(editorial, "GET", link.Base()+"/news/new", browser, func(r *http.Request) {
		r.Header.Set("Accept-Language", "de-DE,de;q=0.9,en;q=0.5")
	}); !strings.Contains(w.Body.String(), "Vorschau, nicht veröffentlicht") {
		t.Errorf("the band speaks the language of the browser: %s", w.Body)
	}

	// the link stays on the editorial server: the live server knows nothing of it
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	if w := do(env.handler("live"), "GET", link.Path); w.Code == http.StatusOK {
		t.Errorf("the live server answers a preview link: %d", w.Code)
	}

	var mine []previewLink
	decodeJSON(t, do(editorial, "GET", "/_camus/api/preview-links", asEditor), &mine)
	if len(mine) != 1 || mine[0].ID != link.ID {
		t.Errorf("the editor's links: %+v", mine)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/preview-links?path=/sites/demo/news/index.yaml", asEditor), &mine)
	if len(mine) != 1 {
		t.Errorf("the links of the list: %+v", mine)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/preview-links?path=/sites/demo/news/a.yaml", asEditor), &mine)
	if len(mine) != 0 {
		t.Errorf("the links of another article: %+v", mine)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/preview-links", asNina), &mine)
	if len(mine) != 0 {
		t.Errorf("another editor sees the link: %+v", mine)
	}
	if w := do(editorial, "DELETE", "/_camus/api/preview-links/"+link.ID, asNina); w.Code != http.StatusForbidden {
		t.Errorf("another editor withdraws it: %d", w.Code)
	}
	if w := do(editorial, "DELETE", "/_camus/api/preview-links/"+link.ID, asEditor); w.Code != http.StatusNoContent {
		t.Fatalf("withdraw: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", link.Path, browser); w.Code != http.StatusNotFound ||
		!strings.Contains(w.Body.String(), "This preview link does not work") ||
		strings.Contains(w.Body.String(), "Summer festival") {
		t.Errorf("a withdrawn link: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/preview-link/"+strings.Repeat("A", 43)+"/news/new"); w.Code != 404 {
		t.Errorf("a made-up link: %d", w.Code)
	}
}

// Base is the prefix of the addresses of a link.
func (l previewLink) Base() string { return "/_camus/preview-link/" + l.Token }

// A link for a folder shows everything in it, also what only signed-in visitors see; a link can only be made of pages
// and folders of one site that exist, for the days the server allows, and only by an editor.
func TestAPreviewLinkOfAFolderAndWhatALinkCannotBe(t *testing.T) {
	_, editorial := previewSite(t)
	link := makeLink(t, editorial, `{"paths": ["/sites/demo/intern"], "days": 1}`, asEditor)
	if link.Path != link.Base()+"/intern/" || len(link.Folders) != 1 {
		t.Fatalf("the link: %+v", link)
	}
	for address, want := range map[string]string{
		"/intern/board": "Board only", "/intern/secret.pdf": "secret", "/intern/plan.pdf": "plan",
	} {
		if w := do(editorial, "GET", link.Base()+address, browser); w.Code != 200 ||
			!strings.Contains(w.Body.String(), want) {
			t.Errorf("%s in the folder: %d %s", address, w.Code, w.Body)
		}
	}
	if w := do(editorial, "GET", link.Base()+"/news/new", browser); w.Code != http.StatusNotFound {
		t.Errorf("a page outside the folder: %d", w.Code)
	}

	for body, want := range map[string]int{
		`{"paths": ["/sites/demo/news/new.yaml"], "days": 400}`:                         422, // longer than allowed
		`{"paths": ["/sites/demo/news/new.yaml"], "days": 0}`:                           422,
		`{"paths": [], "days": 1}`:                                                      422,
		`{"paths": ["/sites/demo/nothing.yaml"], "days": 1}`:                            422,
		`{"paths": ["/sites/demo"], "days": 1}`:                                         422, // a whole site
		`{"paths": ["/sites/demo/_navigation.yaml"], "days": 1}`:                        422,
		`{"paths": ["/sites/demo/news/new.yaml", "/sites/blog/index.yaml"], "days": 1}`: 422, // two sites
		`{"paths": ["/site-store/demo.yaml"], "days": 1}`:                               422,
		`{"paths": ["/sites/demo/news/new.yaml"], "days": 1, "token": "x"}`:             400,
	} {
		if w := do(editorial, "POST", "/_camus/api/preview-links", body, asEditor); w.Code != want {
			t.Errorf("%s: %d %s, want %d", body, w.Code, w.Body, want)
		}
	}
	if w := do(editorial, "POST", "/_camus/api/preview-links", `{"paths": ["/sites/demo/news/new.yaml"], "days": 1}`,
		as("vera", "auditor")); w.Code != http.StatusForbidden {
		t.Errorf("somebody who is no editor: %d", w.Code)
	}
}

// A link made in a workspace shows the workspace: its changes, not those of the working tree.
func TestAPreviewLinkShowsTheWorkspaceItWasMadeIn(t *testing.T) {
	_, editorial := previewSite(t)
	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "news", "title": "News", "site": "demo", "paths": ["/news"], "roles": ["newsroom"]}`,
		asPetra); w.Code != 201 {
		t.Fatalf("create the workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asNina); w.Code != 200 {
		t.Fatalf("enter it: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml",
		"type: article\ntitle: Article A, workspace draft\n", asNina); w.Code != 204 {
		t.Fatalf("save in the workspace: %d %s", w.Code, w.Body)
	}
	link := makeLink(t, editorial, `{"paths": ["/sites/demo/news/a.yaml"], "days": 2}`, asNina)
	if link.Workspace != "news" {
		t.Fatalf("the link: %+v", link)
	}
	if w := do(editorial, "GET", link.Path, browser); !strings.Contains(w.Body.String(), "Article A, workspace draft") {
		t.Errorf("the link shows the workspace: %s", w.Body)
	}
	other := makeLink(t, editorial, `{"paths": ["/sites/demo/news/a.yaml"], "days": 2}`, asEditor)
	if w := do(editorial, "GET", other.Path, browser); strings.Contains(w.Body.String(), "workspace draft") ||
		!strings.Contains(w.Body.String(), "Article A") {
		t.Errorf("a link of the working tree: %s", w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/api/workspaces/news", asPetra); w.Code != 204 && w.Code != 200 {
		t.Fatalf("delete the workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", link.Path, browser); w.Code != http.StatusNotFound ||
		!strings.Contains(w.Body.String(), "This preview link does not work") {
		t.Errorf("the link of a workspace that is gone: %d %s", w.Code, w.Body)
	}
}

// A link follows its page when the page moves.
func TestAPreviewLinkFollowsItsPage(t *testing.T) {
	_, editorial := previewSite(t)
	link := makeLink(t, editorial, `{"paths": ["/sites/demo/news/new.yaml"], "days": 2}`, asEditor)
	if w := do(editorial, "POST", "/_camus/api/files/move",
		`{"source": "/sites/demo/news/new.yaml", "target": "/sites/demo/news/summer-festival.yaml"}`,
		asEditor); w.Code != 200 {
		t.Fatalf("move: %d %s", w.Code, w.Body)
	}
	var mine []previewLink
	decodeJSON(t, do(editorial, "GET", "/_camus/api/preview-links", asEditor), &mine)
	if len(mine) != 1 || mine[0].Pages[0] != "/sites/demo/news/summer-festival.yaml" ||
		mine[0].Path != link.Base()+"/news/summer-festival" {
		t.Fatalf("the link after the move: %+v", mine)
	}
	if w := do(editorial, "GET", mine[0].Path, browser); w.Code != 200 || !strings.Contains(w.Body.String(), "Summer festival") {
		t.Errorf("the moved page: %d %s", w.Code, w.Body)
	}
}
