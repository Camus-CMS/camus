package server_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/site"
)

// visitor makes a request one of a browser at address, as a person's: its User-Agent, Accept for a page, and the
// languages of its reader.
func visitor(agent, address string) opt {
	return func(r *http.Request) {
		r.Header.Set("User-Agent", agent)
		r.Header.Set("Accept", "text/html,application/xhtml+xml")
		r.Header.Set("Accept-Language", "en-GB,en;q=0.9,de;q=0.8")
		r.RemoteAddr = address + ":51234"
	}
}

func referrer(from string) opt { return func(r *http.Request) { r.Header.Set("Referer", from) } }

// opening is what a browser says of a file it opens itself (a link to it), not for a page.
func opening(r *http.Request) {
	r.Header.Set("Sec-Fetch-Dest", "document")
	r.Header.Set("Sec-Fetch-Mode", "navigate")
}

// The live servers count the visits: a page a browser got in its full view, with its visitor, where they came from and
// their device, whether it began a visit, a file somebody opened, and an address the site does not have; not a
// program, not the JSON of a page, not a redirect, not an address that is gone (410) and not a protected page shown
// to nobody signed in. The editorial server sums them up, with the file of each page, tells the views of a page day by
// day, gives each list as CSV, and counts the goals a publisher sets. Nothing of a visitor is written down.
func TestTheLiveServersCountTheVisits(t *testing.T) {
	const (
		firefox = "Mozilla/5.0 (Macintosh; Intel Mac OS X 14.6; rv:132.0) Gecko/20100101 Firefox/132.0"
		iphone  = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) " +
			"Version/18.0 Mobile/15E148 Safari/604.1"
	)
	env := searchSite(t)
	dir := filepath.Join(t.TempDir(), "analytics")
	env.configure("analytics: {dir: " + dir + "}\n")
	env.write("sites/demo/files/program.pdf", "%PDF-1.4\n% the program of the year\n")
	env.write("sites/demo/old-offer.yaml", "type: redirect\ntitle: Old offer\nfields: {status: 410}\n")
	// a salt of today that is the same in every run: how the two visitors fall into the sketch then never changes
	if err := os.MkdirAll(filepath.Join(dir, "salts"), 0o750); err != nil {
		t.Fatal(err)
	}
	salt := filepath.Join(dir, "salts", time.Now().UTC().Format(time.DateOnly)) // the demo site is in UTC
	if err := os.WriteFile(salt, []byte("a salt that is the same in every run"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	var off struct {
		Analytics bool `json:"analytics"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asEditor), &off)
	if !off.Analytics {
		t.Error("the UI does not learn that the visits are counted")
	}

	ctx, stop := context.WithCancel(context.Background())
	live := handlerUntil(ctx, t, env, "live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })
	do(live, "GET", "/news/versammlung", visitor(firefox, "203.0.113.7"), referrer("https://www.google.com/"))
	do(live, "GET", "/news/versammlung?utm_source=Newsletter", visitor(iphone, "203.0.113.8"))
	do(live, "GET", "/", visitor(firefox, "203.0.113.7"), referrer("http://demo.test/news/versammlung"))
	do(live, "GET", "/files/program.pdf", visitor(firefox, "203.0.113.7"), referrer("http://demo.test/"), opening)
	do(live, "GET", "/files/program.pdf", visitor(firefox, "203.0.113.9"), // a part of it, after its beginning
		opening, func(r *http.Request) { r.Header.Set("Range", "bytes=4-") })
	if w := do(live, "GET", "/missing", visitor(firefox, "203.0.113.7")); w.Code != http.StatusNotFound {
		t.Errorf("an address the site does not have: %d", w.Code)
	}
	do(live, "GET", "/news/versammlung")                                       // a program (no browser)
	do(live, "GET", "/news/versammlung.json", visitor(firefox, "203.0.113.9")) // not the page to look at
	do(live, "GET", "/news/versammlung/", visitor(firefox, "203.0.113.9"))     // sent to its address
	do(live, "GET", "/intern/protokoll", visitor(firefox, "203.0.113.9"))      // protected
	do(live, "HEAD", "/news/versammlung", visitor(firefox, "203.0.113.9"))     // not a view
	do(live, "GET", "/also-missing.json", visitor(firefox, "203.0.113.9"))     // not a page
	if w := do(live, "GET", "/old-offer", visitor(firefox, "203.0.113.9")); w.Code != http.StatusGone {
		t.Errorf("an address that is gone for good is no address that does not exist: %d", w.Code)
	}
	stop() // the counts are written when the server stops, and every minute
	eventually(t, "the counts are written", func() bool {
		files, _ := filepath.Glob(filepath.Join(dir, "*", "*.json"))
		return len(files) == 1
	})
	files, _ := filepath.Glob(filepath.Join(dir, "*", "*.json"))
	data, _ := os.ReadFile(files[0])
	for _, personal := range []string{"203.0.113", "Firefox", "iPhone", "google.com/"} {
		if strings.Contains(string(data), personal) {
			t.Errorf("%q is written down: %s", personal, data)
		}
	}

	var report struct {
		Enabled  bool `json:"enabled"`
		Days     int  `json:"days"`
		Views    int  `json:"views"`
		Visits   int  `json:"visits"`
		Visitors int  `json:"visitors"`
		Bounced  int  `json:"bounced"`
		Pages    []struct {
			Site     string `json:"site"`
			Path     string `json:"path"`
			Views    int    `json:"views"`
			Visitors int    `json:"visitors"`
			Entries  int    `json:"entries"`
			Exits    int    `json:"exits"`
			File     string `json:"file"`
		} `json:"pages"`
		Events []struct {
			Kind     string `json:"kind"`
			Path     string `json:"path"`
			Count    int    `json:"count"`
			Visitors int    `json:"visitors"`
		} `json:"events"`
		NotFound []struct {
			Path  string `json:"path"`
			Views int    `json:"views"`
			File  string `json:"file"`
		} `json:"not_found"`
		Sources []struct {
			Name  string `json:"name"`
			Views int    `json:"views"`
		} `json:"sources"`
		Devices map[string]int `json:"devices"`
		ByDay   []struct {
			Views int `json:"views"`
		} `json:"by_day"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/analytics?days=7", asEditor), &report)
	if !report.Enabled || report.Days != 7 || len(report.ByDay) != 7 || report.Views != 3 || report.Visitors != 2 ||
		report.Visits != 2 || report.Bounced != 1 {
		t.Fatalf("the report: %+v", report)
	}
	// two visits began with the meeting; one went on to the home page, and ended there
	if len(report.Pages) != 2 || report.Pages[0].Path != "/news/versammlung" || report.Pages[0].Views != 2 ||
		report.Pages[0].Visitors != 2 || report.Pages[0].Entries != 2 || report.Pages[0].Exits != 1 ||
		report.Pages[1].Exits != 1 || report.Pages[1].Entries != 0 ||
		report.Pages[0].Site != "demo" || report.Pages[0].File != "/sites/demo/news/versammlung.yaml" {
		t.Errorf("the pages: %+v", report.Pages)
	}
	if len(report.Events) != 1 || report.Events[0].Kind != "download" || report.Events[0].Path != "/files/program.pdf" ||
		report.Events[0].Count != 1 || report.Events[0].Visitors != 1 {
		t.Errorf("the events: %+v", report.Events)
	}
	if len(report.NotFound) != 1 || report.NotFound[0].Path != "/missing" || report.NotFound[0].File != "" {
		t.Errorf("the addresses that do not exist: %+v", report.NotFound)
	}
	if len(report.Sources) != 2 || report.Sources[0].Name != "google.com" || report.Sources[1].Name != "newsletter" {
		t.Errorf("the sources: %+v", report.Sources)
	}
	if report.Devices["desktop"] != 2 || report.Devices["mobile"] != 1 {
		t.Errorf("the devices: %v", report.Devices)
	}
	// a list as CSV, whole: the meeting began two visits, one of which went on (from it, after a moment)
	exported := do(editorial, "GET", "/_camus/api/analytics?days=7&format=csv&list=pages", asEditor)
	if body := exported.Body.String(); exported.Code != http.StatusOK ||
		exported.Header().Get("Content-Type") != "text/csv; charset=utf-8" ||
		!strings.HasPrefix(body, "\ufeffsite,path,views,visitors,entries,exits,entry_visitors,bounced,seconds,stays,measured\n") ||
		!strings.Contains(body, "\ndemo,/news/versammlung,2,2,2,1,2,1,") ||
		!strings.Contains(exported.Header().Get("Content-Disposition"), `filename="statistics-pages-`) {
		t.Errorf("the pages as CSV: %d %v\n%s", exported.Code, exported.Header(), body)
	}
	if w := do(editorial, "GET", "/_camus/api/analytics?format=csv&list=visitors", asEditor); w.Code != http.StatusBadRequest {
		t.Errorf("a list that is none: %d", w.Code)
	}

	var page struct {
		Page struct {
			Path  string `json:"path"`
			Views int    `json:"views"`
			ByDay []struct {
				Views int `json:"views"`
			} `json:"by_day"`
		} `json:"page"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/analytics?site=demo&path=/sites/demo/news/versammlung.yaml",
		asEditor), &page)
	if page.Page.Path != "/news/versammlung" || page.Page.Views != 2 || len(page.Page.ByDay) != 30 ||
		page.Page.ByDay[29].Views != 2 {
		t.Errorf("the views of a page: %+v", page.Page)
	}
	if w := do(editorial, "GET", "/_camus/api/analytics?path=/sites/demo/news/versammlung.yaml", asEditor); w.Code !=
		http.StatusBadRequest {
		t.Errorf("a page without its site: %d", w.Code)
	}

	// the goals: a publisher sets them in the definition of the site, and they count the days before as well
	var mine struct {
		MaySetGoals bool   `json:"may_set_goals"`
		Version     string `json:"version"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/analytics?site=demo", asBen), &mine)
	if mine.MaySetGoals || mine.Version == "" {
		t.Errorf("an editor who does not publish sets the goals: %+v", mine)
	}
	goals := `{"goals": [{"name": "News", "page": "/news/"}, {"name": "Program", "event": "download", "path": "/files/*"},` +
		` {"name": "Newsletter", "event": "subscribe"}], "version": "` + mine.Version + `"}`
	if w := do(editorial, "PUT", "/_camus/api/analytics/goals?site=demo", goals, asBen); w.Code != http.StatusForbidden {
		t.Errorf("an editor who does not publish sets the goals: %d", w.Code)
	}
	if w := do(editorial, "PUT", "/_camus/api/analytics/goals?site=demo", `{"goals": [{"name": "X", "page": "news"}]}`,
		asAdmin); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), `invalid path \"news\"`) {
		t.Errorf("a goal without a path of the site: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/analytics/goals?site=demo", goals, asEditor); w.Code != http.StatusOK {
		t.Fatalf("a publisher sets the goals: %d %s", w.Code, w.Body)
	}
	if definition := env.read("site-store/demo.yaml"); !strings.Contains(definition, "name: News") ||
		!strings.Contains(definition, "page: /news\n") {
		t.Errorf("the definition of the site: %s", definition)
	}
	if w := do(editorial, "PUT", "/_camus/api/analytics/goals?site=demo", goals, asAdmin); w.Code != http.StatusConflict {
		t.Errorf("goals on a definition changed since: %d", w.Code)
	}
	var reached struct {
		Goals []struct {
			Name     string `json:"name"`
			Visitors int    `json:"visitors"`
			Count    int    `json:"count"`
		} `json:"goals"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/analytics?site=demo", asEditor), &reached)
	if fmt.Sprint(reached.Goals) != "[{News 0 0} {Program 1 1} {Newsletter 0 0}]" {
		t.Errorf("the goals: %+v", reached.Goals)
	}
}

// A publisher gives a site the script of the statistics, asking for a yes first, which goes live with the next
// publish: the live pages load it then (in the page the ETag is made of), with the question in the language of the
// page and a link to the privacy page, the live server serves it and takes what it tells, and the editorial server
// shows the time it measured and the links to other sites followed. Before, the pages have none.
func TestTheScriptOfTheStatisticsMeasuresInTheBrowser(t *testing.T) {
	const firefox = "Mozilla/5.0 (Macintosh; Intel Mac OS X 14.6; rv:132.0) Gecko/20100101 Firefox/132.0"
	env := searchSite(t)
	dir := filepath.Join(t.TempDir(), "analytics")
	env.configure("analytics: {dir: " + dir + "}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	live := handlerUntil(ctx, t, env, "live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })
	if page := do(live, "GET", "/news/versammlung").Body.String(); strings.Contains(page, "/-/analytics.js") {
		t.Errorf("a site without the script loads it: %s", page)
	}

	var setting struct {
		Script    string                  `json:"script"`
		Consent   map[string]site.Consent `json:"consent"`
		Pending   bool                    `json:"script_pending"`
		Languages []string                `json:"languages"`
		Version   string                  `json:"version"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/analytics?site=demo", asEditor), &setting)
	if setting.Script != "" || setting.Consent != nil || setting.Pending || fmt.Sprint(setting.Languages) != "[de]" {
		t.Errorf("the script before: %+v", setting)
	}
	set := func(body string, as opt) *httptest.ResponseRecorder {
		return do(editorial, "PUT", "/_camus/api/analytics/script?site=demo",
			strings.Replace(body, "}", `, "version": "`+setting.Version+`"}`, 1), as)
	}
	asking := `{"script": "consent", "consent": {"de": {"privacy": "/datenschutz/", "question": "Dürfen wir?"}}}`
	if w := set(asking, asBen); w.Code != http.StatusForbidden {
		t.Errorf("an editor who does not publish turns it on: %d", w.Code)
	}
	for _, wrong := range []string{`{"script": "on"}`, `{"script": "consent", "consent": {"en": {"privacy": "/x"}}}`} {
		if w := set(wrong, asEditor); w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", wrong, w.Code, w.Body)
		}
	}
	if w := set(asking, asEditor); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"script":"consent"`) ||
		!strings.Contains(w.Body.String(), `"privacy":"/datenschutz"`) {
		t.Fatalf("a publisher turns it on: %d %s", w.Code, w.Body)
	}
	if definition := env.read("site-store/demo.yaml"); !strings.Contains(definition, "analytics_script: consent") ||
		!strings.Contains(definition, "privacy: /datenschutz") {
		t.Errorf("the definition of the site: %s", definition)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/analytics?site=demo", asEditor), &setting)
	if setting.Script != "consent" || setting.Consent["de"].Question != "Dürfen wir?" || !setting.Pending {
		t.Errorf("the script before the publish: %+v", setting)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the script in the live pages", func() bool {
		return strings.Contains(do(live, "GET", "/news/versammlung").Body.String(), "/-/analytics.js")
	})
	setting.Pending = false // left out where false
	decodeJSON(t, do(editorial, "GET", "/_camus/api/analytics?site=demo", asEditor), &setting)
	if setting.Pending {
		t.Errorf("the script after the publish: %+v", setting)
	}

	page := do(live, "GET", "/news/versammlung", visitor(firefox, "203.0.113.7"))
	tag := regexp.MustCompile(`<script src="(/-/analytics\.js\?v=[0-9a-f]+)" data-path="/news/versammlung" ` +
		`data-consent="ask" data-label="Besucherstatistik" data-question="Dürfen wir\?" data-accept="Zustimmen" ` +
		`data-decline="Ablehnen" data-privacy="Datenschutzerklärung" data-privacy-href="/datenschutz" ` +
		`defer></script></head>`).FindStringSubmatch(page.Body.String())
	if tag == nil {
		t.Fatalf("the page: %s", page.Body)
	}
	if again := do(live, "GET", "/news/versammlung", func(r *http.Request) {
		r.Header.Set("If-None-Match", page.Header().Get("ETag"))
	}); again.Code != http.StatusNotModified {
		t.Errorf("the page asked again with its ETag: %d", again.Code)
	}
	if script := do(live, "GET", tag[1]); script.Code != http.StatusOK ||
		!strings.Contains(script.Body.String(), "sendBeacon") {
		t.Errorf("the script: %d", script.Code)
	}
	fromPage := func(r *http.Request) { r.Header.Set("Origin", "http://demo.test") }
	for _, told := range []string{
		`{"path": "/news/versammlung", "seconds": 30, "first": true}`,
		`{"path": "/news/versammlung", "link": "https://example.org/tickets"}`,
	} {
		if w := do(live, "POST", "/-/analytics", told, visitor(firefox, "203.0.113.7"), fromPage); w.Code !=
			http.StatusNoContent {
			t.Errorf("%s: %d", told, w.Code)
		}
	}
	stop()
	eventually(t, "the counts are written", func() bool {
		files, _ := filepath.Glob(filepath.Join(dir, "*", "*.json"))
		return len(files) == 1
	})

	var report struct {
		Seconds  int  `json:"seconds"`
		Measured bool `json:"measured"`
		Pages    []struct {
			Path     string `json:"path"`
			Seconds  int    `json:"seconds"`
			Stays    int    `json:"stays"`
			Measured bool   `json:"measured"`
		} `json:"pages"`
		Events []struct {
			Kind string `json:"kind"`
			Path string `json:"path"`
		} `json:"events"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/analytics?site=demo", asEditor), &report)
	if report.Seconds != 30 || !report.Measured || len(report.Pages) != 1 ||
		fmt.Sprint(report.Pages[0]) != "{/news/versammlung 30 1 true}" {
		t.Errorf("the time measured: %+v", report)
	}
	if fmt.Sprint(report.Events) != "[{outbound example.org/tickets}]" {
		t.Errorf("the links followed: %+v", report.Events)
	}
}

// Without analytics.dir nothing is counted, and the editorial server says so.
func TestWithoutADirectoryNoVisitIsCounted(t *testing.T) {
	env := searchSite(t)
	editorial := env.handler("editorial")
	var report struct {
		Enabled bool `json:"enabled"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/analytics", asEditor), &report)
	var me struct {
		Analytics bool `json:"analytics"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asEditor), &me)
	if report.Enabled || me.Analytics {
		t.Errorf("without a directory: %+v, %+v", report, me)
	}
}
