package server_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/server"
)

// A site with a search page, pages the search finds, one it leaves out (meta.noindex) and a protected one. It is a
// German site: the search takes the words by German rules, and the visitor texts are German.
func searchSite(t *testing.T) *env {
	t.Helper()
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de]\n")
	env.write("sites/demo/suche.yaml", "type: search\ntitle: Suche\nfields: {intro: Alles auf der Site., per_page: 2}\n")
	env.write("sites/demo/news/versammlung.yaml", "type: article\ntitle: Mitgliederversammlung 2026\n"+
		"fields:\n  teaser: Alle Mitglieder sind eingeladen.\n  body: Die Versammlung beschließt den Beitrag für das nächste Jahr.\n")
	env.write("sites/demo/news/fest.yaml", "type: article\ntitle: Sommerfest\nfields: {body: Nach der Versammlung feiern wir.}\n")
	env.write("sites/demo/news/einladung.yaml", "type: article\ntitle: Einladung\nfields: {teaser: Zur Versammlung im Mai.}\n")
	env.write("sites/demo/alt.yaml", "type: page\ntitle: Alte Versammlung\nmeta: {noindex: true}\n")
	env.write("sites/demo/intern/_meta/_folder.yaml", "access: [authenticated]\n")
	env.write("sites/demo/intern/protokoll.yaml", "type: page\ntitle: Protokoll der Versammlung\n")
	return env
}

func TestTheLiveSiteSearchesItsPages(t *testing.T) {
	env := searchSite(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })

	w := do(live, "GET", "/suche?q=versammlung")
	page := w.Body.String()
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("the results: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	for _, want := range []string{
		`<h1`, "Alles auf der Site.", `value="versammlung"`, "3 Seiten gefunden", // the count, though a page shows two
		`<mark>Mitgliederversammlung</mark> 2026`, `rel="next" href="/suche?page=2&amp;q=versammlung"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the search page lacks %q:\n%s", want, page)
		}
	}
	for _, unwanted := range []string{"Alte Versammlung", "Protokoll"} {
		if strings.Contains(page, unwanted) {
			t.Errorf("the search shows %q to everybody", unwanted)
		}
	}
	// signed in, the protected page is among them; and the results of one visitor are never served to another
	if member := do(live, "GET", "/suche?q=protokoll", asMember).Body.String(); !strings.Contains(member, "<mark>Protokoll</mark> der Versammlung") {
		t.Errorf("a member finds the protected page:\n%s", member)
	}
	if anonymous := do(live, "GET", "/suche?q=protokoll").Body.String(); strings.Contains(anonymous, "der Versammlung") ||
		!strings.Contains(anonymous, "Nichts gefunden für „protokoll“.") {
		t.Errorf("then somebody else searches the same:\n%s", anonymous)
	}
	if second := do(live, "GET", "/suche?q=versammlung&page=2").Body.String(); !strings.Contains(second, `rel="prev"`) ||
		!strings.Contains(second, "Seite 2 von 2") {
		t.Errorf("the second page of the results:\n%s", second)
	}
	if typo := do(live, "GET", "/suche?q=mitgliderversamlung").Body.String(); !strings.Contains(typo, "Eine Seite gefunden") {
		t.Errorf("a query with typos:\n%s", typo)
	}

	// the suggestions while a query is typed
	w = do(live, "GET", "/suche.json?q=versam&limit=1")
	var suggest struct {
		Query     string `json:"query"`
		Total     int    `json:"total"`
		Available bool   `json:"available"`
		More      string `json:"more"`
		Hits      []struct{ URL, Title, Snippet string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &suggest); err != nil || w.Header().Get("X-Robots-Tag") != "noindex" {
		t.Fatalf("suggestions: %v %s", err, w.Body)
	}
	if suggest.Total != 3 || len(suggest.Hits) != 1 || !suggest.Available || suggest.More != "/suche?q=versam" ||
		!strings.HasPrefix(suggest.Hits[0].URL, "/news/") || !strings.Contains(suggest.Hits[0].Snippet, "<mark>Versammlung</mark>") {
		t.Errorf("suggestions: %+v", suggest)
	}

	// every page has the form, the script is there
	article := do(live, "GET", "/news/fest").Body.String()
	for _, want := range []string{`<form class="search" role="search" action="/suche" data-search-suggest="/suche.json"`, `<script src="/suche.js?v=`} {
		if !strings.Contains(article, want) {
			t.Errorf("a page lacks %q", want)
		}
	}
	// the search page delivers it, at an address of the site; no other page has the view
	if w := do(live, "GET", "/suche.js"); w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "javascript") ||
		!strings.Contains(w.Body.String(), "search-suggest") || w.Header().Get("ETag") == "" {
		t.Errorf("the script: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	for _, other := range []string{"/news/fest.js", "/_camus/search.js"} {
		if w := do(live, "GET", other); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", other, w.Code)
		}
	}
	// a site without a search page has no form
	if blog := do(live, "GET", "/", host("blog.test")).Body.String(); strings.Contains(blog, `role="search"`) {
		t.Error("the blog has no search page, and no form")
	}
}

// wordDocument is a Word document of a paragraph.
func wordDocument(t *testing.T, text string) string {
	t.Helper()
	var file bytes.Buffer
	archive := zip.NewWriter(&file)
	w, err := archive.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, `<w:document xmlns:w="w"><w:body><w:p><w:r><w:t>`+text+
		`</w:t></w:r></w:p></w:body></w:document>`); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return file.String()
}

// The search finds the documents a site offers as files by their text, and by the title their metadata give them: on
// the live site with their format, a protected one only for whom may see it, words in quotes as a phrase; a document
// that changed with its new text once it is published. The editorial search finds them too, for the media view.
func TestTheSearchFindsDocumentsByTheirText(t *testing.T) {
	env := searchSite(t)
	env.write("sites/demo/media/satzung.docx", wordDocument(t, "Der Mitgliedsbeitrag beträgt 30 Euro im Jahr."))
	env.write("sites/demo/media/_meta/satzung.docx.yaml", "title: Satzung des Vereins\n")
	env.write("sites/demo/intern/kasse.docx", wordDocument(t, "Der Kassenplan für 2027."))
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })
	search := func(query string, opts ...any) string {
		return do(live, "GET", "/suche?q="+url.QueryEscape(query), opts...).Body.String()
	}

	page := search(`"30 Euro im Jahr"`)
	for _, want := range []string{
		`href="/media/satzung.docx">Satzung des Vereins</a> <span class="search-format">DOCX</span>`,
		"<mark>30</mark> <mark>Euro</mark> im <mark>Jahr</mark>", "Eine Seite gefunden", // a stopword is not marked
	} {
		if !strings.Contains(page, want) {
			t.Errorf("a phrase from the document lacks %q:\n%s", want, page)
		}
	}
	if page := search(`"Jahr im Euro"`); !strings.Contains(page, "Nichts gefunden") {
		t.Errorf("the words of a phrase in another order:\n%s", page)
	}
	if page := search("satzung"); !strings.Contains(page, "<mark>Satzung</mark> des Vereins") {
		t.Errorf("the title of the metadata:\n%s", page)
	}
	if page := search("kassenplan"); !strings.Contains(page, "Nichts gefunden") {
		t.Errorf("a protected document for everybody:\n%s", page)
	}
	if page := search("kassenplan", asMember); !strings.Contains(page, `href="/intern/kasse.docx">kasse.docx</a>`) {
		t.Errorf("a protected document for a member:\n%s", page)
	}

	env.write("sites/demo/media/satzung.docx", wordDocument(t, "Der Mitgliedsbeitrag beträgt 40 Euro im Jahr."))
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "live finds the new text", func() bool {
		return strings.Contains(search(`"40 Euro"`), "Satzung des Vereins")
	})
	if page := search(`"30 Euro"`); !strings.Contains(page, "Nichts gefunden") {
		t.Errorf("the old text:\n%s", page)
	}

	var found struct {
		Hits []struct{ Site, Path, URL, Format string }
	}
	decodeJSON(t, do(env.handler("editorial"), "GET", "/_camus/api/search?q=mitgliedsbeitrag", asEditor), &found)
	if len(found.Hits) != 1 || found.Hits[0].Format != "docx" || found.Hits[0].URL != "/media/satzung.docx" ||
		found.Hits[0].Site != "demo" {
		t.Errorf("the editorial search: %+v", found.Hits)
	}
}

// A folder whose time to go off the net has come takes its documents out of the live search, as its pages, those of
// the folders in it too; a document elsewhere stays.
func TestTheSearchLeavesOutTheDocumentsOfAFolderOffTheNet(t *testing.T) {
	env := searchSite(t)
	env.write("sites/demo/aktion/_meta/_folder.yaml", "offline_at: \"2020-01-31T12:00\"\n")
	env.write("sites/demo/aktion/teil/plan.docx", wordDocument(t, "Der Ablaufplan der Aktion."))
	env.write("sites/demo/media/ablauf.docx", wordDocument(t, "Der Ablaufplan des Jahres."))
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })
	page := do(live, "GET", "/suche?q=ablaufplan").Body.String()
	if !strings.Contains(page, `href="/media/ablauf.docx"`) || strings.Contains(page, "plan.docx") {
		t.Errorf("the search:\n%s", page)
	}
}

// The live search knows the pages as the release holds them, not as they are now; the preview of the editorial server
// knows the working tree.
func TestTheSearchOfASiteIsPartOfItsRelease(t *testing.T) {
	env := searchSite(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })
	env.write("sites/demo/news/fest.yaml", "type: article\ntitle: Herbstfest\nfields: {body: Wir feiern im Oktober.}\n")
	if page := do(live, "GET", "/suche?q=herbstfest").Body.String(); !strings.Contains(page, "Nichts gefunden") {
		t.Errorf("live, the change is not published yet:\n%s", page)
	}
	editorial := env.handler("editorial")
	eventuallyWithin(t, 5*time.Second, "the preview finds the change", func() bool {
		return strings.Contains(do(editorial, "GET", "/suche?q=herbstfest", asEditor).Body.String(), "<mark>Herbstfest</mark>")
	})
	if page := do(editorial, "GET", "/suche?q=protokoll", asEditor).Body.String(); !strings.Contains(page, "<mark>Protokoll</mark> der Versammlung") {
		t.Errorf("an editor finds the protected page in the preview:\n%s", page)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "live finds what was published", func() bool {
		return strings.Contains(do(live, "GET", "/suche?q=herbstfest").Body.String(), "<mark>Herbstfest</mark>")
	})
}

func TestTheEditorialSearchFindsEveryPage(t *testing.T) {
	env := searchSite(t)
	env.write("sites/blog/versammlung.yaml", "type: page\ntitle: Versammlung im Blog\n")
	editorial := env.handler("editorial")
	type hit struct {
		Site, Path, URL, Type string
		Unlisted              bool
		Title                 []struct {
			Text string `json:"text"`
			Hit  bool   `json:"hit"`
		}
	}
	var found struct {
		Total int   `json:"total"`
		Hits  []hit `json:"hits"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/search?q=versammlung&limit=100", asEditor), &found)
	paths := map[string]hit{}
	for _, h := range found.Hits {
		paths[h.Path] = h
	}
	for _, want := range []string{
		"/sites/demo/news/versammlung.yaml", "/sites/demo/news/fest.yaml", "/sites/demo/news/einladung.yaml", "/sites/demo/alt.yaml",
		"/sites/demo/intern/protokoll.yaml", "/sites/blog/versammlung.yaml",
	} {
		if _, ok := paths[want]; !ok {
			t.Errorf("the editorial search lacks %s: %+v", want, found.Hits)
		}
	}
	if alt := paths["/sites/demo/alt.yaml"]; !alt.Unlisted || alt.Site != "demo" || alt.URL != "/alt" {
		t.Errorf("a page the search of the site leaves out: %+v", alt)
	}
	if blog := paths["/sites/blog/versammlung.yaml"]; blog.Site != "blog" || len(blog.Title) == 0 || !blog.Title[0].Hit {
		t.Errorf("a page of the blog, the words marked: %+v", blog)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/search?q=versammlung&site=blog", asEditor), &found)
	if found.Total != 1 || found.Hits[0].Site != "blog" {
		t.Errorf("one site: %+v", found)
	}
	if w := do(editorial, "GET", "/_camus/api/search?q=versammlung&site=nirgends", asEditor); w.Code != http.StatusNotFound {
		t.Errorf("an unknown site: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/api/search?q=versammlung"); w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
		t.Errorf("without signing in: %d", w.Code)
	}
	var stats map[string]any
	decodeJSON(t, do(editorial, "GET", "/_camus/api/search/statistics", asEditor), &stats)
	if stats["enabled"] != false || stats["from"] == "" {
		t.Errorf("without a directory there are no statistics: %v", stats)
	}
}

// A publisher reads the search of the live sites again: a release of what is live goes live, its search read from every
// page; the state of the live search says what it is.
func TestAPublisherReadsTheSearchAgain(t *testing.T) {
	env := searchSite(t)
	editorial := env.handler("editorial")
	var live map[string]any
	decodeJSON(t, do(editorial, "GET", "/_camus/api/search/live", asEditor), &live)
	if len(live) != 0 {
		t.Errorf("nothing is live: %v", live)
	}
	if w := do(editorial, "POST", "/_camus/api/search/rebuild", `{}`, asAdmin); w.Code != http.StatusConflict {
		t.Errorf("nothing to read again: %d %s", w.Code, w.Body)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/search/live", asEditor), &live)
	first := live["release"]
	if live["state"] != "current" || first == nil || live["at"] == nil {
		t.Errorf("the search of the release published: %v", live)
	}
	if w := do(editorial, "POST", "/_camus/api/search/rebuild", `{}`, as("eva", "editor")); w.Code != http.StatusForbidden {
		t.Errorf("an editor may not: %d", w.Code)
	}
	w := do(editorial, "POST", "/_camus/api/search/rebuild", `{"message": "Search rebuilt"}`, asAdmin)
	if w.Code != http.StatusCreated {
		t.Fatalf("read again: %d %s", w.Code, w.Body)
	}
	var rebuilt struct {
		ID        string `json:"id"`
		Activated bool   `json:"activated"`
	}
	decodeJSON(t, w, &rebuilt)
	decodeJSON(t, do(editorial, "GET", "/_camus/api/search/live", asEditor), &live)
	if !rebuilt.Activated || live["release"] != rebuilt.ID || rebuilt.ID == first || live["state"] != "current" {
		t.Errorf("a new release is live: %+v %v", rebuilt, live)
	}
	liveServer := env.handler("live")
	eventually(t, "live serves it", func() bool {
		return do(liveServer, "GET", "/").Header().Get("X-Camus-Release") == rebuilt.ID
	})
	if page := do(liveServer, "GET", "/suche?q=sommerfest").Body.String(); !strings.Contains(page, "<mark>Sommerfest</mark>") {
		t.Errorf("live finds the pages:\n%s", page)
	}
}

// The live servers count what visitors search for, per day and query: without anything about them, and a query that
// looks like an e-mail address or a number without its words. The editorial server sums it up.
func TestWhatVisitorsSearchForIsCounted(t *testing.T) {
	env := searchSite(t)
	dir := filepath.Join(t.TempDir(), "statistics")
	config, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	config = append(config, []byte("search: {statistics: {dir: "+dir+"}}\n")...)
	if err := os.WriteFile(env.cfgPath, config, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	live := handlerUntil(ctx, t, env, "live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })
	for _, query := range []string{"Versammlung", "versammlung ", "Sommerfest", "Parkplatz", "max@example.org", "0251 123456"} {
		do(live, "GET", "/suche?q="+strings.ReplaceAll(query, " ", "+"))
	}
	do(live, "GET", "/suche?q=versammlung&page=2") // the same search
	do(live, "GET", "/suche.json?q=versa")         // typing
	stop()                                         // the counts are written when the server stops, and every minute
	eventually(t, "the counts are written", func() bool {
		files, _ := filepath.Glob(filepath.Join(dir, "*", "*.json"))
		return len(files) == 1
	})
	files, _ := filepath.Glob(filepath.Join(dir, "*", "*.json"))
	if data, _ := os.ReadFile(files[0]); strings.Contains(string(data), "example") || strings.Contains(string(data), "123456") {
		t.Errorf("an e-mail address or a number is written down: %s", data)
	}

	var report struct {
		Enabled  bool `json:"enabled"`
		Days     int  `json:"days"`
		Searches int  `json:"searches"`
		Empty    int  `json:"empty"`
		Withheld int  `json:"withheld"`
		Top      []struct {
			Query    string `json:"query"`
			Searches int    `json:"searches"`
		} `json:"top"`
		Missing []struct {
			Query string `json:"query"`
			Empty int    `json:"empty"`
		} `json:"missing"`
		Sites map[string]int `json:"sites"`
	}
	decodeJSON(t, do(env.handler("editorial"), "GET", "/_camus/api/search/statistics?days=7", asEditor), &report)
	if !report.Enabled || report.Days != 7 || report.Searches != 6 || report.Empty != 3 || report.Withheld != 2 ||
		report.Sites["demo"] != 6 {
		t.Errorf("the report: %+v", report)
	}
	if len(report.Top) == 0 || report.Top[0].Query != "versammlung" || report.Top[0].Searches != 2 {
		t.Errorf("searched most: %+v", report.Top)
	}
	if len(report.Missing) != 1 || report.Missing[0].Query != "parkplatz" {
		t.Errorf("found nothing: %+v", report.Missing)
	}
}

// A live server that stops has written what it counted since the last minute, the searches and the visits, before Wait
// returns: the program ends then, and with it what was only in the memory.
func TestALiveServerThatStopsHasWrittenItsStatistics(t *testing.T) {
	env := searchSite(t)
	dir := t.TempDir()
	env.configure("search: {statistics: {dir: " + filepath.Join(dir, "searches") + "}}\n" +
		"analytics: {dir: " + filepath.Join(dir, "visits") + "}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live, cancel := env.start("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })
	do(live, "GET", "/suche?q=versammlung", visitor("Mozilla/5.0 (X11; Linux x86_64) Firefox/132.0", "203.0.113.7"))
	stop(cancel, live)
	for _, counted := range []string{"searches", "visits"} {
		files, err := filepath.Glob(filepath.Join(dir, counted, "*", "*.json"))
		if err != nil || len(files) != 1 {
			t.Errorf("the %s are written once the server has stopped: %v %v", counted, files, err)
		}
	}
}

// handlerUntil is env.handler, running until ctx ends.
func handlerUntil(ctx context.Context, t *testing.T, env *env, mode string) http.Handler {
	t.Helper()
	cfg, err := config.Load(env.cfgPath, mode)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := server.New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

// The words the search of a site takes for one another are part of its settings: a publisher of the site sets them, a
// line that is no rule is refused with its number, the preview finds by them at once, the live site once they are
// published.
func TestTheSearchTakesTheSynonymsOfTheSite(t *testing.T) {
	env := searchSite(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })
	const endpoint = "/_camus/api/sites/demo/synonyms"
	type answer struct {
		Languages []string            `json:"languages"`
		Synonyms  map[string][]string `json:"synonyms"`
		Version   string              `json:"version"`
		Changes   bool                `json:"changes"`
		Problems  []struct {
			Lang    string `json:"lang"`
			Line    int    `json:"line"`
			Message string `json:"message"`
		} `json:"problems"`
	}
	var read answer
	decodeJSON(t, do(editorial, "GET", endpoint, asEmil), &read)
	if read.Changes || strings.Join(read.Languages, ",") != "de" || len(read.Synonyms) != 0 {
		t.Errorf("an editor reads the synonyms, and may not change them: %+v", read)
	}
	put := func(body string, who opt) *httptest.ResponseRecorder {
		return do(editorial, "PUT", endpoint, body, who)
	}
	rules := `"de": ["# Versammlungen", "Hauptversammlung, Mitgliederversammlung", ""]`
	if w := put(`{"synonyms": {`+rules+`}, "version": "`+read.Version+`"}`, asEmil); w.Code != http.StatusForbidden {
		t.Errorf("an editor who does not publish: %d %s", w.Code, w.Body)
	}
	var refused answer
	w := put(`{"synonyms": {"de": ["Fest", "Sommerfest, Herbstfest"], "en": ["fair, fete"]}}`, asEditor)
	if err := json.Unmarshal(w.Body.Bytes(), &refused); err != nil || w.Code != http.StatusUnprocessableEntity ||
		len(refused.Problems) != 2 || refused.Problems[0].Lang != "en" || refused.Problems[1].Line != 1 {
		t.Errorf("a language the site does not have, and a line that is no rule: %d %s", w.Code, w.Body)
	}
	if w := put(`{"synonyms": {`+rules+`}, "version": "older"}`, asEditor); w.Code != http.StatusConflict {
		t.Errorf("over a newer version of the settings: %d %s", w.Code, w.Body)
	}
	if w := put(`{"synonyms": {`+rules+`}, "version": "`+read.Version+`"}`, asEditor); w.Code != http.StatusOK {
		t.Fatalf("setting the synonyms: %d %s", w.Code, w.Body)
	}
	decodeJSON(t, do(editorial, "GET", endpoint, asEditor), &read)
	if !read.Changes || strings.Join(read.Synonyms["de"], "|") != "# Versammlungen|Hauptversammlung, Mitgliederversammlung" {
		t.Errorf("the synonyms as written, without the empty line: %+v", read)
	}
	if settings := env.read("sites/demo/_site.yaml"); !strings.Contains(settings, "synonyms:") {
		t.Errorf("the settings of the site hold them:\n%s", settings)
	}

	const query = "/suche?q=hauptversammlung"
	if page := do(editorial, "GET", query, asEditor).Body.String(); !strings.Contains(page, "<mark>Mitgliederversammlung</mark> 2026") ||
		!strings.Contains(page, "Eine Seite gefunden") {
		t.Errorf("the preview finds by the synonyms at once:\n%s", page)
	}
	if page := do(live, "GET", query).Body.String(); !strings.Contains(page, "Nichts gefunden") {
		t.Errorf("live, before they are published:\n%s", page)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "live finds by the synonyms once they are published", func() bool {
		return strings.Contains(do(live, "GET", query).Body.String(), "<mark>Mitgliederversammlung</mark> 2026")
	})
}

// The search of a workspace and that of the working tree keep their indexes apart: what nina changed in her workspace,
// anna, who works in the working tree, does not find, not even in the moments right after nina searched.
func TestTheSearchOfAWorkspaceStaysInIt(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	asNina := as("nina", "editor")
	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "plans", "title": "Plans", "site": "demo", "paths": ["/"], "users": ["nina"]}`, asAdmin); w.Code != 201 {
		t.Fatalf("the workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "plans"}`, asNina); w.Code != 200 {
		t.Fatalf("nina enters: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/plans.yaml",
		"type: page\ntitle: The zebracorn plan\n", asNina); w.Code/100 != 2 {
		t.Fatalf("nina writes in the workspace: %d %s", w.Code, w.Body)
	}
	var found struct {
		Hits []struct{ Path string }
	}
	search := func(who func(*http.Request)) int {
		found.Hits = nil
		decodeJSON(t, do(editorial, "GET", "/_camus/api/search?q=zebracorn", who), &found)
		return len(found.Hits)
	}
	eventually(t, "nina finds her page", func() bool { return search(asNina) == 1 })
	if hits := search(asAnna); hits != 0 {
		t.Errorf("anna finds the page of the workspace: %+v", found.Hits)
	}
	if hits := search(asNina); hits != 1 {
		t.Errorf("nina finds her page again: %+v", found.Hits)
	}
}
