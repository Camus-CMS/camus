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

// A further language with hosts of its own: its hosts serve the pages in its folder without the folder, the files the
// languages share and its own, and nothing of the other languages; a host of the site sends a page of the folder to
// the hosts of the language.
func TestALanguageWithHostsOfItsOwn(t *testing.T) {
	blocker, err := NewBlocker([]string{"GET", "HEAD"}, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	files := resource.NewMem(map[string][]byte{
		"/sites/l/index.yaml":      []byte("type: page\ntitle: Start\n"),
		"/sites/l/about.yaml":      []byte("type: page\ntitle: Über uns\n"),
		"/sites/l/media/logo.png":  []byte("png"),
		"/sites/l/en/index.yaml":   []byte("type: page\ntitle: Home\n"),
		"/sites/l/en/about.yaml":   []byte("type: page\ntitle: About\n"),
		"/sites/l/en/program.pdf":  []byte("pdf"),
		"/sites/l/en/logo.png":     []byte("own png"),
		"/sites/l/fr/index.yaml":   []byte("type: page\ntitle: Accueil\n"),
		"/sites/l/fr/apropos.yaml": []byte("type: page\ntitle: À propos\n"),
	})
	sites, err := site.NewRegistry([]site.Site{{
		Name: "l", Root: "/sites/l", Hosts: []string{"lindenhain.example", "www.lindenhain.example"},
		BaseURL: "https://lindenhain.example", Languages: []string{"de", "en", "fr"},
		LanguageHosts: map[string]site.LanguageHost{
			"en": {Hosts: []string{"lindenhain-en.example", "www.lindenhain-en.example"}, BaseURL: "https://lindenhain-en.example"},
		},
	}}, false)
	if err != nil {
		t.Fatal(err)
	}
	answered := phase{"render", func(Handler) Handler {
		return func(reqCtx *Context) error {
			body := reqCtx.ResourcePath + " " + reqCtx.HostLanguage
			reqCtx.Out = &render.Output{Status: http.StatusOK, ContentType: "text/plain", Body: []byte(body)}
			return nil
		}
	}}
	engine := &Engine{
		Sources:       filesSource{files, sites},
		Phases:        []Phase{Translate{Media: media.NewPolicy(nil)}, blocker, &Dispatcher{}, answered},
		CanonicalHost: true,
		LanguageHosts: true,
	}
	cases := []struct{ host, request, code, want string }{
		{"lindenhain-en.example", "/", "200", "/sites/l/en/index.yaml en"},
		{"lindenhain-en.example", "/about", "200", "/sites/l/en/about.yaml en"},
		{"lindenhain-en.example", "/index.json", "200", "/sites/l/en/index.yaml en"},
		{"lindenhain-en.example", "/about/?x=1", "301", "/about?x=1"},
		{"lindenhain-en.example", "/en/about", "404", ""},
		{"lindenhain-en.example", "/fr/apropos", "404", ""},
		{"lindenhain-en.example", "/media/logo.png", "200", "png"},
		{"lindenhain-en.example", "/program.pdf", "200", "pdf"},
		{"lindenhain-en.example", "/logo.png", "200", "own png"},
		{"lindenhain-en.example", "/robots.txt", "200", "/sites/l/robots.txt en"},
		{"www.lindenhain-en.example", "/about?x=1", "301", "https://lindenhain-en.example/about?x=1"},
		{"lindenhain.example", "/about", "200", "/sites/l/about.yaml "},
		{"lindenhain.example", "/fr/apropos", "200", "/sites/l/fr/apropos.yaml "},
		{"lindenhain.example", "/media/logo.png", "200", "png"},
		{"lindenhain.example", "/en/about?x=1", "301", "https://lindenhain-en.example/about?x=1"},
		{"lindenhain.example", "/en", "301", "https://lindenhain-en.example/"},
		{"lindenhain.example", "/en/program.pdf", "301", "https://lindenhain-en.example/program.pdf"},
		{"www.lindenhain.example", "/en/about", "301", "https://lindenhain-en.example/about"},
		{"www.lindenhain.example", "/about", "301", "https://lindenhain.example/about"},
	}
	for _, tc := range cases {
		r := httptest.NewRequest(http.MethodGet, tc.request, nil)
		r.Host = tc.host
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		got := w.Body.String()
		if w.Code == http.StatusMovedPermanently {
			got = w.Header().Get("Location")
		}
		if code := http.StatusText(w.Code); w.Code != map[string]int{"200": 200, "301": 301, "404": 404}[tc.code] ||
			tc.want != "" && got != tc.want {
			t.Errorf("%s%s: %d %s %q, want %s %q", tc.host, tc.request, w.Code, code, got, tc.code, tc.want)
		}
	}

	// The editorial and the audit server leave the hosts alone and keep the folders, on every host of the site.
	engine.CanonicalHost, engine.LanguageHosts = false, false
	for request, want := range map[string]string{"/about": "/sites/l/about.yaml ", "/en/about": "/sites/l/en/about.yaml "} {
		r := httptest.NewRequest(http.MethodGet, request, nil)
		r.Host = "www.lindenhain-en.example"
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		if w.Code != http.StatusOK || w.Body.String() != want {
			t.Errorf("without LanguageHosts, %s: %d %q, want %q", request, w.Code, w.Body, want)
		}
	}
}
