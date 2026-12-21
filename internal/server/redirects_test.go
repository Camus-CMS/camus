package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// A redirect with the status 410 says that what was at its address is gone: the live server answers with the
// not-found page of the site and 410, and it needs no target. A redirect that sends on every address below it too
// (below, as for a folder that moved) sends an address below it that leads to nothing to the same place below its
// target, keeps a page that is still there, leaves the views of an address (.json) alone, and with 410 says every
// address below it is gone.
func TestARedirectSaysGoneAndSendsOnWhatLiesBelowIt(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/news/index.yaml", "type: page\ntitle: News\n")
	env.write("sites/demo/old-offer.yaml", "type: redirect\ntitle: Old offer\nfields: {status: 410}\n")
	env.write("sites/demo/archive.yaml",
		"type: redirect\ntitle: Archive\nfields: {target: ref:/news, status: 301, below: true}\n")
	env.write("sites/demo/archive/kept.yaml", "type: page\ntitle: Kept\n")
	env.write("sites/demo/away.yaml",
		"type: redirect\ntitle: Away\nfields: {target: \"https://example.org/new?from=demo\", status: 308, below: true}\n")
	env.write("sites/demo/closed.yaml", "type: redirect\ntitle: Closed\nfields: {status: 410, below: true}\n")
	env.write("sites/demo/plain.yaml", "type: redirect\ntitle: Plain\nfields: {target: ref:/news}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })

	for address, want := range map[string]struct {
		code     int
		location string
	}{
		"/old-offer":            {http.StatusGone, ""},
		"/archive":              {http.StatusMovedPermanently, "/news"},
		"/archive/2020/meeting": {http.StatusMovedPermanently, "/news/2020/meeting"},
		"/archive/kept":         {http.StatusOK, ""},
		"/archive/report.json":  {http.StatusNotFound, ""},
		"/away/a/b":             {http.StatusPermanentRedirect, "https://example.org/new/a/b?from=demo"},
		"/closed/anything":      {http.StatusGone, ""},
		"/plain/below":          {http.StatusNotFound, ""},
		"/nowhere/below":        {http.StatusNotFound, ""},
	} {
		w := do(live, "GET", address, browser)
		if w.Code != want.code || w.Header().Get("Location") != want.location {
			t.Errorf("%s: %d %q, want %d %q", address, w.Code, w.Header().Get("Location"), want.code, want.location)
		}
		if want.code == http.StatusGone && !strings.Contains(w.Body.String(), "<title>Page not found · demo</title>") {
			t.Errorf("%s: what is gone gets the not-found page:\n%s", address, w.Body)
		}
	}
	// the answers below the redirect are its own, not those of another address below it from the cache
	if w := do(live, "GET", "/archive/2021/fair", browser); w.Header().Get("Location") != "/news/2021/fair" {
		t.Errorf("a second address below: %q", w.Header().Get("Location"))
	}
}

// From the addresses the statistics name as not found, an editor makes a redirect (a page of the type redirect at the
// address) to a page of the site, or says the address is gone (410), for it alone or for every address below it; an
// address where a page is, one of the files of the site or of a view, a status of no redirect and a target that is
// none are refused.
func TestAnEditorMakesARedirectForAnAddressNotFound(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/news/index.yaml", "type: page\ntitle: News\n")
	editorial := env.handler("editorial")
	ask := func(body string) (int, map[string]any) {
		t.Helper()
		w := do(editorial, "POST", "/_camus/api/sites/demo/redirects", body, asEditor)
		return w.Code, jsonBody(t, w)
	}
	if code, answer := ask(`{"address":"/old-news.html","target":"/news"}`); code != 201 ||
		answer["path"] != "/sites/demo/old-news.yaml" || answer["address"] != "/old-news" {
		t.Fatalf("a redirect: %d %v", code, answer)
	}
	if page := env.read("sites/demo/old-news.yaml"); page !=
		"type: redirect\ntitle: \"Redirect from /old-news\"\nfields:\n  target: \"ref:/news\"\n  status: 301\n" {
		t.Errorf("the page of the redirect:\n%s", page)
	}
	if code, answer := ask(`{"address":"/offers","status":410,"below":true}`); code != 201 {
		t.Fatalf("gone: %d %v", code, answer)
	}
	if page := env.read("sites/demo/offers.yaml"); !strings.Contains(page, "status: 410\n  below: true\n") ||
		strings.Contains(page, "target") {
		t.Errorf("the page of what is gone:\n%s", page)
	}
	for body, want := range map[string]int{
		`{"address":"/news/a","target":"/news"}`:         http.StatusConflict,
		`{"address":"/old-news","target":"/news"}`:       http.StatusConflict,
		`{"address":"/_shared/y","target":"/news"}`:      http.StatusBadRequest,
		`{"address":"/news/a.json","target":"/news"}`:    http.StatusBadRequest,
		`{"address":"/robots.txt","target":"/news"}`:     http.StatusBadRequest,
		`{"address":"/","target":"/news"}`:               http.StatusBadRequest,
		`{"address":"/x","target":"/news","status":404}`: http.StatusBadRequest,
		`{"address":"/x","target":"news"}`:               http.StatusBadRequest,
		`{"address":"/x"}`:                               http.StatusBadRequest,
	} {
		if code, answer := ask(body); code != want {
			t.Errorf("%s: %d %v, want %d", body, code, answer, want)
		}
	}
	if w := do(editorial, "POST", "/_camus/api/sites/demo/redirects", `{"address":"/x","target":"/news"}`); w.Code != 401 &&
		w.Code != 403 {
		t.Errorf("nobody signed in: %d", w.Code)
	}

	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/old-news").Code == http.StatusMovedPermanently })
	if w := do(live, "GET", "/old-news"); w.Header().Get("Location") != "/news" {
		t.Errorf("the redirect: %q", w.Header().Get("Location"))
	}
	if w := do(live, "GET", "/offers/summer", browser); w.Code != http.StatusGone {
		t.Errorf("below what is gone: %d", w.Code)
	}
}
