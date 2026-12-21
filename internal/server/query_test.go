package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// queried is the answer of the query of the pages: the titles of its pages, and the page itself.
func queried(t *testing.T, response *http.Response, body []byte) (titles string, items []map[string]any) {
	t.Helper()
	var answer struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		t.Fatalf("%d %s: %v", response.StatusCode, body, err)
	}
	var names []string
	for _, item := range answer.Items {
		names = append(names, item["title"].(string))
	}
	return strings.Join(names, ","), answer.Items
}

// The live server answers the query of the pages of a site below the prefix of its functions: as JSON that a frontend
// on another origin may read and a CDN may keep a while, with the pages a visitor may see; a member who sees more gets
// an answer of their own. A query written wrong gets 400 and what is wrong, and an event overview holds its events in
// its JSON. What the editorial server answers stays for its own UI.
func TestTheLiveServerAnswersTheQueryOfThePages(t *testing.T) {
	env := protectedSite(t)
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\nmeta: {date: \"2026-10-01\", tags: [Choir]}\n")
	env.write("sites/demo/events/index.yaml",
		"type: event-list\ntitle: Events\nfields: {source: /events, phase: upcoming}\n")
	env.write("sites/demo/events/concert.yaml",
		"type: event\ntitle: Concert\nfields: {start: \"2030-12-07T19:30\", location: Town hall}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })

	w := do(live, "GET", "/-/pages.json?below=/news")
	titles, items := queried(t, w.Result(), w.Body.Bytes())
	if w.Code != http.StatusOK || titles != "Article B,Article A" || items[0]["url"] != "/news/b" ||
		!strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") ||
		w.Header().Get("Access-Control-Allow-Origin") != "*" || w.Header().Get("Cache-Control") != "public, max-age=60" ||
		w.Header().Get("X-Camus-Release") == "" {
		t.Fatalf("the news: %d %v %s", w.Code, w.Header(), w.Body)
	}
	etag := w.Header().Get("ETag")
	if again := do(live, "GET", "/-/pages.json?below=/news", func(r *http.Request) {
		r.Header.Set("If-None-Match", etag)
	}); etag == "" || again.Code != http.StatusNotModified {
		t.Errorf("asked again with its ETag: %d", again.Code)
	}
	if w = do(live, "GET", "/-/pages.json?tag=choir"); w.Code != http.StatusOK {
		t.Errorf("by a tag: %d %s", w.Code, w.Body)
	} else if titles, _ = queried(t, w.Result(), w.Body.Bytes()); titles != "Article B" {
		t.Errorf("by a tag: %s", titles)
	}

	w = do(live, "GET", "/-/pages.json?below=/intern")
	if titles, _ = queried(t, w.Result(), w.Body.Bytes()); titles != "Notice" {
		t.Errorf("a visitor below /intern: %s", titles)
	}
	w = do(live, "GET", "/-/pages.json?below=/intern", asMember)
	if titles, _ = queried(t, w.Result(), w.Body.Bytes()); titles != "Minutes,Notice" ||
		w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("a member below /intern: %s %v", titles, w.Header())
	}

	if w = do(live, "GET", "/-/pages.json?types=article"); w.Code != http.StatusBadRequest ||
		!strings.Contains(w.Body.String(), `unknown parameter "types"`) ||
		w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("a query written wrong: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w = do(live, "POST", "/-/pages.json"); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("a POST: %d", w.Code)
	}

	w = do(live, "GET", "/events.json")
	if titles, items = queried(t, w.Result(), w.Body.Bytes()); titles != "Concert" ||
		items[0]["start"] != "2030-12-07T19:30:00Z" || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("the JSON of the event overview: %v %s", w.Header(), w.Body)
	}
	if w = do(live, "GET", "/intern/minutes.json", asMember); w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("a protected page as JSON is for no other origin: %v", w.Header())
	}
	if w = do(env.handler("editorial"), "GET", "/news/b.json", asEditor); w.Code != http.StatusOK ||
		w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("the editorial server gives its pages to no other origin: %d %v", w.Code, w.Header())
	}
}

// On the hosts of a further language, the query asks for the pages of that language, a folder by its address there.
func TestTheQueryOnTheHostsOfALanguage(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.example]\nbase_url: https://demo.example\nlanguages: [de, en]\n"+
		"language_hosts:\n  en: {hosts: [demo-en.example], base_url: https://demo-en.example}\n")
	env.write("sites/demo/news/index.yaml", "type: article-list\ntitle: Meldungen\nfields: {source: /news}\n")
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Artikel A\n")
	env.write("sites/demo/en/index.yaml", "type: page\ntitle: Welcome\nmeta: {translation_of: ref:/}\n")
	env.write("sites/demo/en/news/index.yaml",
		"type: article-list\ntitle: News\nmeta: {translation_of: ref:/news}\nfields: {source: /news}\n")
	env.write("sites/demo/en/news/a.yaml",
		"type: article\ntitle: Article A in English\nmeta: {translation_of: ref:/news/a}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	german, english := host("demo.example"), host("demo-en.example")
	eventually(t, "live up", func() bool { return do(live, "GET", "/", german).Header().Get("X-Camus-Release") != "" })

	for _, tc := range []struct {
		host        opt
		query, want string
	}{
		{german, "type=article", "Artikel A"},
		{english, "type=article", "Article A in English"},
		{english, "below=/news", "Article A in English"},
		{german, "below=/news&lang=en", "Article A in English"},
	} {
		w := do(live, "GET", "/-/pages.json?"+tc.query, tc.host)
		if titles, _ := queried(t, w.Result(), w.Body.Bytes()); titles != tc.want {
			t.Errorf("%s: %s, want %s", tc.query, titles, tc.want)
		}
	}
	w := do(live, "GET", "/-/pages.json?type=article", english)
	if _, items := queried(t, w.Result(), w.Body.Bytes()); items[0]["url"] != "/news/a" {
		t.Errorf("an address on the English host: %v", items[0]["url"])
	}
	if w := do(live, "GET", "/-/pages.json?lang=de", english); w.Code != http.StatusBadRequest {
		t.Errorf("another language on the English host: %d %s", w.Code, w.Body)
	}
}

// On the editorial server, the query asks for the pages as they are saved, published or not, and only its people may
// ask: with camus-draft=on with the drafts of the one who asks, and in a workspace with what is live and what is saved
// there.
func TestTheEditorialServerAnswersTheQueryOfThePages(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil { // Article A
		t.Fatal(err)
	}
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\nfields: {rating: 4}\n")
	editorial := env.handler("editorial")
	asked := func(query string, who opt) string {
		t.Helper()
		w := do(editorial, "GET", "/-/pages.json?"+query, who)
		titles, _ := queried(t, w.Result(), w.Body.Bytes())
		return titles
	}

	if w := do(editorial, "GET", "/-/pages.json?type=article"); w.Code == http.StatusOK ||
		strings.Contains(w.Body.String(), "Article") {
		t.Errorf("without signing in: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "GET", "/-/pages.json?type=article", asEditor)
	if titles, _ := queried(t, w.Result(), w.Body.Bytes()); titles != "Article A,Article B" ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("what is saved: %s %v", titles, w.Header())
	}
	if titles := asked("field.rating.gte=3", asEditor); titles != "Article B" {
		t.Errorf("a range: %s", titles)
	}

	patchDraft(t, editorial, asEditor, savedVersion(t, editorial), map[string]any{"title": "Article A, drafted"}, nil)
	for _, tc := range []struct {
		name, query string
		who         opt
		want        string
	}{
		{"what is saved", "type=article", asEditor, "Article A,Article B"},
		{"with the drafts", "type=article&camus-draft=on", asEditor, "Article A, drafted,Article B"},
		{"with the drafts of another", "type=article&camus-draft=on", asBen, "Article A,Article B"},
	} {
		if titles := asked(tc.query, tc.who); titles != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, titles, tc.want)
		}
	}

	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "news", "title": "News", "site": "demo", "paths": ["/news"], "roles": ["newsroom"]}`,
		asPetra); w.Code != http.StatusCreated {
		t.Fatalf("create the workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asNina); w.Code != http.StatusOK {
		t.Fatalf("enter it: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/b.yaml",
		"type: article\ntitle: Article B, in the workspace\n", asNina); w.Code != http.StatusNoContent {
		t.Fatalf("save in the workspace: %d %s", w.Code, w.Body)
	}
	if titles := asked("type=article", asNina); titles != "Article A,Article B, in the workspace" {
		t.Errorf("in the workspace: %s", titles)
	}
	if titles := asked("type=article", asEditor); titles != "Article A,Article B" {
		t.Errorf("outside the workspace: %s", titles)
	}
}

// The addresses that a form page sends its entries to stay on the server: neither its JSON nor the query of the pages
// gives them, finds a page by them or sorts by them, and the search does not find them.
func TestTheAddressesOfAFormPageStayOnTheServer(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.test\n")
	env.write("sites/demo/contact.yaml", "type: form\ntitle: Contact\nfields:\n  to: office@demo.example\n"+
		"  inputs:\n    - {type: form-input, label: Name, required: true}\n")
	env.write("sites/demo/search.yaml", "type: search\ntitle: Search\n")
	env.write("sites/demo/booking.yaml", "type: form\ntitle: Booking\nfields:\n  to: zed@demo.example\n"+
		"  inputs:\n    - {type: form-input, label: Name, required: true}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })
	for _, address := range []string{
		"/contact.json", "/contact?view=api", "/-/pages.json?type=form&fields=to",
		"/-/pages.json?type=form&fields=*",
	} {
		w := do(live, "GET", address, host("demo.test"))
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "office@demo.example") ||
			address != "/-/pages.json?type=form&fields=to" && !strings.Contains(w.Body.String(), `"inputs"`) {
			t.Errorf("%s: %d %s", address, w.Code, w.Body)
		}
	}
	if w := do(live, "GET", "/-/pages.json?type=form&field.to=office@demo.example", host("demo.test")); strings.Contains(
		w.Body.String(), "Contact") {
		t.Errorf("found by the address: %d %s", w.Code, w.Body)
	}
	// by their addresses Contact (office@) would come before Booking (zed@): the order is that of pages without them
	w := do(live, "GET", "/-/pages.json?type=form&sort=field:to", host("demo.test"))
	if titles, _ := queried(t, w.Result(), w.Body.Bytes()); titles != "Booking,Contact" {
		t.Errorf("ordered by the addresses: %s", titles)
	}
	for _, address := range []string{"/search?q=Contact", "/search?q=office", "/search?q=demo.example"} {
		w := do(live, "GET", address, host("demo.test"))
		if found := strings.Contains(w.Body.String(), `href="/contact"`); found != (address == "/search?q=Contact") {
			t.Errorf("%s: found %v: %d %s", address, found, w.Code, w.Body)
		}
	}
}
