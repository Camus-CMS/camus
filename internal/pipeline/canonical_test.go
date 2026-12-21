package pipeline

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// filesSource serves fixed files with fixed sites.
type filesSource struct {
	files *resource.Mem
	sites *site.Registry
}

func (s filesSource) For(*http.Request) (resource.Driver, *site.Registry, error) {
	return s.files, s.sites, nil
}

// produced stands in for Cache and Render: it answers every model with the view it was asked for.
var produced = phase{"render", func(Handler) Handler {
	return func(reqCtx *Context) error {
		reqCtx.Out = &render.Output{Status: http.StatusOK, ContentType: "text/plain", Body: []byte(reqCtx.View)}
		return nil
	}
}}

func canonicalEngine(t *testing.T, sites []site.Site, canonicalHost bool) *Engine {
	t.Helper()
	blocker, err := NewBlocker([]string{"GET", "HEAD", "POST"}, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	files := resource.NewMem(map[string][]byte{
		"/sites/a/index.yaml":         []byte("type: page\ntitle: Start\n"),
		"/sites/a/posts/index.yaml":   []byte("type: page\ntitle: Posts\n"),
		"/sites/a/posts/one.yaml":     []byte("type: page\ntitle: One\n"),
		"/sites/a/_intern/index.yaml": []byte("type: page\ntitle: Intern\n"),
		"/sites/a/media/logo.png":     []byte("png"),
		"/sites/b/posts.yaml":         []byte("type: page\ntitle: B\n"),
		"/sites/b/robots.txt":         []byte("User-agent: *\nDisallow: /private\n"),
	})
	return &Engine{
		Sources: filesSource{files, site.Build(sites, false)},
		Phases: []Phase{
			Translate{Media: media.NewPolicy(nil)}, blocker, &Dispatcher{}, produced,
		},
		CanonicalHost: canonicalHost,
	}
}

// Every page has one address: the slash at the end, ".html" and "/index" lead there for good, the views chosen by an
// ending keep it (the home page's own is /index.json), and the query comes along. Nothing hidden is given away by a
// redirect.
func TestEveryPageHasOneAddress(t *testing.T) {
	engine := canonicalEngine(t, []site.Site{{Name: "a", Root: "/sites/a", Default: true}}, false)
	for request, want := range map[string]string{
		"/posts/":            "/posts",
		"/posts.html":        "/posts",
		"/posts/index":       "/posts",
		"/posts/index.html":  "/posts",
		"/posts/index.json":  "/posts.json",
		"/posts/index.ics":   "/posts.ics",
		"/posts/one/?page=2": "/posts/one?page=2",
		"/index":             "/",
		"/index.html":        "/",
		"/media/logo.png/":   "/media/logo.png",
		"/posts":             "",
		"/posts.json":        "",
		"/index.json":        "",
		"/":                  "",
		"/media/logo.png":    "",
	} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, request, nil))
		switch {
		case want == "" && w.Code != http.StatusOK:
			t.Errorf("%s is the address itself: %d %s", request, w.Code, w.Header().Get("Location"))
		case want != "" && (w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != want):
			t.Errorf("%s: want 301 to %s, got %d %q", request, want, w.Code, w.Header().Get("Location"))
		}
	}
	for _, hidden := range []string{"/_intern/index", "/_intern/"} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, hidden, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("%s must stay hidden: %d %s", hidden, w.Code, w.Header().Get("Location"))
		}
	}
	// a request that changes something is answered where it was sent
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/posts/", nil))
	if w.Code != http.StatusOK {
		t.Errorf("POST is never redirected: %d", w.Code)
	}
	// in a preview the address stays under its prefix
	r := httptest.NewRequest(http.MethodGet, "/posts/", nil)
	r = r.WithContext(WithLinkBase(r.Context(), "/_camus/preview/a"))
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, r)
	if w.Header().Get("Location") != "/_camus/preview/a/posts" {
		t.Errorf("preview: %d %q", w.Code, w.Header().Get("Location"))
	}
}

// With base_url, the live server sends every other host of the site there, path and query alike; the scheme does not
// count, and a site without base_url answers on all its hosts.
func TestASiteAnswersOnTheHostOfItsBaseURL(t *testing.T) {
	sites := []site.Site{
		{
			Name: "a", Root: "/sites/a", Default: true, BaseURL: "https://example.org",
			Hosts: []string{"example.org", "www.example.org", "*.example.org"},
		},
		{Name: "b", Root: "/sites/b", Hosts: []string{"b.test", "www.b.test"}},
	}
	engine := canonicalEngine(t, sites, true)
	for host, want := range map[string]string{
		"www.example.org":     "https://example.org/posts?page=2",
		"alt.example.org":     "https://example.org/posts?page=2",
		"10.0.0.7":            "https://example.org/posts?page=2", // the default site
		"example.org":         "",
		"EXAMPLE.org:8081":    "",
		"www.b.test":          "",
		"b.test":              "",
		"www.example.org:443": "https://example.org/posts?page=2",
	} {
		r := httptest.NewRequest(http.MethodGet, "/posts?page=2", nil)
		r.Host = host
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		switch {
		case want == "" && w.Code != http.StatusOK:
			t.Errorf("%s is the host of its site: %d %q", host, w.Code, w.Header().Get("Location"))
		case want != "" && (w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != want):
			t.Errorf("%s: want 301 to %s, got %d %q", host, want, w.Code, w.Header().Get("Location"))
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/posts", nil)
	r.Host = "www.example.org"
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Errorf("POST is never redirected: %d", w.Code)
	}
	// the editorial and the audit server leave the host alone
	engine = canonicalEngine(t, sites, false)
	r = httptest.NewRequest(http.MethodGet, "/posts", nil)
	r.Host = "www.example.org"
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Errorf("without CanonicalHost: %d %q", w.Code, w.Header().Get("Location"))
	}
}

// /robots.txt and /sitemap.xml are made by the site unless it has such a file itself.
func TestTheFilesOfASite(t *testing.T) {
	engine := canonicalEngine(t, []site.Site{
		{Name: "a", Root: "/sites/a", Default: true}, {Name: "b", Root: "/sites/b", Hosts: []string{"b.test"}},
	}, false)
	for request, want := range map[string]string{"/robots.txt": "robots.txt", "/sitemap.xml": "sitemap.xml"} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, request, nil))
		if w.Code != http.StatusOK || w.Body.String() != want {
			t.Errorf("%s: %d %q", request, w.Code, w.Body)
		}
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/feed.xml", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("no other file is made: %d", w.Code)
	}
	r := httptest.NewRequest(http.MethodGet, "/robots.txt", nil)
	r.Host = "b.test"
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Body.String() != "User-agent: *\nDisallow: /private\n" {
		t.Errorf("a robots.txt of the site's own wins: %d %q", w.Code, w.Body)
	}
}

// pinnedRelease is a release whose links carry it along (like the audit server's ?release=).
type pinnedRelease struct{ release }

func (pinnedRelease) LinkQuery() string { return "release=r1" }

// The redirect beyond the last page holds what the cache key holds: the link base, the path with the ending of its
// view, a view chosen otherwise and the link parameters, never the rest of the query of the request that made it.
func TestToLastPageKeepsWhatTheKeyHolds(t *testing.T) {
	for name, tc := range map[string]struct {
		target, base, view, hint string
		src                      resource.Driver
		last                     int
		want                     string
	}{
		"last page":      {"/events?page=9&utm=x", "", "full", "", release{revision: "r1"}, 2, "/events?page=2"},
		"no paging":      {"/a?page=9", "", "full", "", release{revision: "r1"}, 1, "/a"},
		"preview":        {"/events?page=9", "/_camus/preview/demo", "full", "", release{revision: "r1"}, 3, "/_camus/preview/demo/events?page=3"},
		"view by ending": {"/events.json?page=9", "", "api", "api", release{revision: "r1"}, 1, "/events.json"},
		"view by query":  {"/events?view=api&page=9", "", "api", "", release{revision: "r1"}, 2, "/events?page=2&view=api"},
		"pinned":         {"/events?release=r1&page=9", "", "full", "", pinnedRelease{release{revision: "r1"}}, 2, "/events?page=2&release=r1"},
	} {
		reqCtx := &Context{
			R: httptest.NewRequest(http.MethodGet, tc.target, nil), Source: tc.src, LinkBase: tc.base,
			View: tc.view, ViewHint: tc.hint,
		}
		out := toLastPage(reqCtx, tc.last)
		if out.Status != http.StatusFound || out.Headers["Location"] != tc.want {
			t.Errorf("%s: %d to %q, want 302 to %q", name, out.Status, out.Headers["Location"], tc.want)
		}
	}
}
