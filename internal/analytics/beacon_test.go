package analytics

import (
	"context"
	"html"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/site"
)

// beacon is what the script in a page of the blog sends from Firefox at address, as navigator.sendBeacon does.
func beacon(address, body string, opts ...func(*http.Request)) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/-/"+BeaconFunction, strings.NewReader(body))
	r.Host = "blog.example.org"
	r.RemoteAddr = address + ":51234"
	r.Header.Set("User-Agent", firefox)
	r.Header.Set("Accept-Language", "en-GB,en;q=0.9")
	r.Header.Set("Content-Type", "text/plain;charset=UTF-8")
	r.Header.Set("Origin", "https://blog.example.org")
	r.Header.Set("Sec-Fetch-Mode", "no-cors")
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// The script of a site that has it on tells how long a page was shown, which counts instead of the time estimated
// from the next view, and the links to other sites followed from it, by their host and path. Nothing counts for a
// site without it, from a program, under Global Privacy Control, from a page of another site, or for a page this
// server counted no view of today.
func TestTheScriptTellsHowLongAPageWasShownAndTheLinksFollowed(t *testing.T) {
	bucket, _ := store(t)
	fixSalt(t, bucket, "2026-11-04")
	counter := &Counter{Store: bucket, Replica: "live-1", Now: at("2026-11-04")}
	scripted := *blog
	scripted.AnalyticsScript = site.ScriptAlways
	packs := langpack.Builtin()
	if tag := counter.Script(packs, blog, "/posts/a"); tag != "" {
		t.Errorf("a site without the script: %s", tag)
	}
	if tag := counter.Script(packs, &scripted, `/posts/"a"`); tag != `<script src="/-/analytics.js?v=`+
		scriptVersion+`" data-path="/posts/&#34;a&#34;" defer></script>` {
		t.Errorf("the element: %s", tag)
	}
	own := scripted
	own.FunctionsPrefix = "/_site/"
	if tag := counter.Script(packs, &own, "/"); !strings.HasPrefix(tag, `<script src="/_site/analytics.js?v=`) {
		t.Errorf("the element on a site with a prefix of its own: %s", tag)
	}

	counter.Page(visit("/", "203.0.113.7", firefox, ""), &scripted, "/")
	counter.Page(visit("/posts/a", "203.0.113.7", firefox, "https://blog.example.org/"), &scripted, "/posts/a")
	counter.Page(visit("/posts/a", "198.51.100.4", firefox, ""), &scripted, "/posts/a")
	tell := func(r *http.Request, to *site.Site) {
		t.Helper()
		w := httptest.NewRecorder()
		counter.Beacon(w, r, to)
		if w.Code != http.StatusNoContent {
			t.Errorf("the answer: %d", w.Code)
		}
	}
	tell(beacon("203.0.113.7", `{"path":"/posts/a","seconds":42,"first":true}`), &scripted)
	tell(beacon("203.0.113.7", `{"path":"/posts/a","seconds":8,"first":false}`), &scripted)    // shown again
	tell(beacon("198.51.100.4", `{"path":"/posts/a","seconds":7200,"first":true}`), &scripted) // at most maxShown
	tell(beacon("203.0.113.7", `{"path":"/posts/a","link":"https://www.Shop.example.org/cart/?id=7"}`), &scripted)
	tell(beacon("198.51.100.4", `{"path":"/posts/a","link":"https://shop.example.org/cart"}`), &scripted)
	tell(beacon("203.0.113.7", `{"path":"/posts/a","link":"https://blog.example.org/posts/b"}`), &scripted) // own
	tell(beacon("203.0.113.7", `{"path":"/posts/a","link":"mailto:ada@example.org"}`), &scripted)
	tell(beacon("203.0.113.7", `{"path":"/never-seen","seconds":5,"first":true}`), &scripted)
	tell(beacon("203.0.113.7", `{"path":"/never-seen","link":"https://example.net/"}`), &scripted)
	tell(beacon("203.0.113.7", `{"path":"/posts/a","seconds":5,"first":true}`), blog) // without the script
	for _, notCounted := range []func(*http.Request){
		func(r *http.Request) { r.Header.Set("User-Agent", googlebot) },
		func(r *http.Request) { r.Header.Set("Sec-GPC", "1") },
		func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		func(r *http.Request) { r.Header.Del("Origin") },
		func(r *http.Request) { r.Header.Del("Accept-Language") },
	} {
		tell(beacon("203.0.113.7", `{"path":"/posts/a","seconds":5,"first":true}`, notCounted), &scripted)
	}
	tell(beacon("203.0.113.7", `{"path":"/posts/a","link":"https://x.example/`+strings.Repeat("a", 3000)+`"}`),
		&scripted) // too large
	flush(counter)

	report, err := (&Reader{Store: bucket}).Report(context.Background(), Query{From: "2026-11-04", To: "2026-11-04"})
	if err != nil {
		t.Fatal(err)
	}
	pages := map[string]PageCount{}
	for _, page := range report.Pages {
		pages[page.Path] = page
	}
	if got := pages["/posts/a"]; got.Seconds != 925 || got.Stays != 2 || !got.Measured {
		t.Errorf("measured: %+v", got)
	}
	if got := pages["/"]; got.Seconds != 0 || got.Stays != 1 || got.Measured {
		t.Errorf("estimated: %+v", got)
	}
	if len(pages) != 2 || report.Seconds != 925 || report.Stays != 2 || !report.Measured {
		t.Errorf("the site: %d s of %d views (measured %v), the pages %v", report.Seconds, report.Stays,
			report.Measured, pages)
	}
	if len(report.Events) != 1 || report.Events[0] != (EventCount{
		Site: "blog", Kind: site.EventOutbound, Path: "shop.example.org/cart", Count: 2, Visitors: 2,
	}) {
		t.Errorf("the links: %+v", report.Events)
	}
}

// The script is kept by browsers for a year at the address of its version, and asked again as it changes.
func TestTheScriptIsKeptAtTheAddressOfItsVersion(t *testing.T) {
	w := httptest.NewRecorder()
	ServeScript(w, httptest.NewRequest(http.MethodGet, "/-/"+ScriptFunction+"?v="+scriptVersion, nil))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "text/javascript; charset=utf-8" ||
		w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" ||
		!strings.Contains(w.Body.String(), "navigator.sendBeacon") {
		t.Errorf("the script: %d %v", w.Code, w.Header())
	}
	r := httptest.NewRequest(http.MethodGet, "/-/"+ScriptFunction, nil)
	r.Header.Set("If-None-Match", `"`+scriptVersion+`"`)
	w = httptest.NewRecorder()
	ServeScript(w, r)
	if w.Code != http.StatusNotModified || w.Header().Get("Cache-Control") != "public, max-age=300" {
		t.Errorf("asked again: %d %v", w.Code, w.Header())
	}
}

// Where the site wants a yes first, the element carries the question in the language of the page: the site's own words
// for it, else those of the language packs, with a link to the privacy page of the language, else to that of the
// default language, on the hosts that serve it. Where a consent tool of the site asks, it carries no words.
func TestTheScriptAsksInTheLanguageOfThePage(t *testing.T) {
	counter := &Counter{}
	packs := langpack.Builtin()
	english := questionWords(packs, "en")
	lindenhain := &site.Site{
		Name: "lindenhain", Hosts: []string{"lindenhain.example"}, BaseURL: "https://lindenhain.example",
		Languages: []string{"de", "en", "fr"}, AnalyticsScript: site.ScriptConsent,
		LanguageHosts: map[string]site.LanguageHost{
			"en": {Hosts: []string{"lindenhain-en.example"}, BaseURL: "https://lindenhain-en.example"},
		},
		AnalyticsConsent: map[string]site.Consent{
			"de": {Privacy: "/datenschutz#statistik", Question: `Dürfen wir messen, wie lange Sie „lesen“ & <wo>?`},
			"en": {Privacy: "/en/privacy"},
		},
	}
	attrs := func(tag string) map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, match := range regexp.MustCompile(`(data-[a-z-]+)="([^"]*)"`).FindAllStringSubmatch(tag, -1) {
			out[match[1]] = html.UnescapeString(match[2])
		}
		if !strings.HasSuffix(tag, ` defer></script>`) {
			t.Errorf("the element: %s", tag)
		}
		return out
	}
	for _, test := range []struct {
		page string
		want map[string]string
	}{
		{"/verein", map[string]string{
			"data-path": "/verein", "data-consent": "ask", "data-label": "Besucherstatistik",
			"data-question": `Dürfen wir messen, wie lange Sie „lesen“ & <wo>?`, "data-accept": "Zustimmen",
			"data-decline": "Ablehnen", "data-privacy": "Datenschutzerklärung",
			"data-privacy-href": "/datenschutz#statistik",
		}},
		{"/en/club", map[string]string{ // on its own hosts
			"data-path": "/en/club", "data-consent": "ask", "data-label": "Visitor statistics",
			"data-question": english.question, "data-accept": "Accept", "data-decline": "Decline",
			"data-privacy": "Privacy policy", "data-privacy-href": "/privacy",
		}},
		{"/fr/club", map[string]string{ // without a pack and words of its own: English, the privacy page of German
			"data-path": "/fr/club", "data-consent": "ask", "data-label": "Visitor statistics",
			"data-question": english.question, "data-accept": "Accept", "data-decline": "Decline",
			"data-privacy": "Privacy policy", "data-privacy-href": "/datenschutz#statistik",
		}},
	} {
		if got := attrs(counter.Script(packs, lindenhain, test.page)); !maps.Equal(got, test.want) {
			t.Errorf("%s: %v", test.page, got)
		}
	}
	german := questionWords(packs, "de").question
	if german == english.question || german == "" {
		t.Errorf("the question is not translated: %q", german)
	}
	lindenhain.AnalyticsConsent = map[string]site.Consent{"de": {Privacy: "/datenschutz"}}
	if got := attrs(counter.Script(packs, lindenhain, "/en/club")); got["data-privacy-href"] !=
		"https://lindenhain.example/datenschutz" || got["data-question"] != english.question {
		t.Errorf("on the hosts of English, the German privacy page: %v", got)
	}
	lindenhain.AnalyticsConsent = nil
	if got := attrs(counter.Script(packs, lindenhain, "/verein")); got["data-privacy"] != "" ||
		got["data-privacy-href"] != "" || got["data-question"] != german {
		t.Errorf("without a privacy page: %v", got)
	}
	lindenhain.AnalyticsScript = site.ScriptTool
	if got := attrs(counter.Script(packs, lindenhain, "/verein")); !maps.Equal(got, map[string]string{
		"data-path": "/verein", "data-consent": "tool",
	}) {
		t.Errorf("with a consent tool: %v", got)
	}
}
