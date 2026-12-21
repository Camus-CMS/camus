package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/camus-cms/camus/plugin"
)

// legalCheck is a plugin that checks the articles before they go live: one that promises what it may not ("free")
// holds the release, one without a teaser gets a hint. Asked while it is down, it does not answer.
type legalCheck struct {
	mu    sync.Mutex
	asked [][]string // the addresses of the pages of each request
	down  bool
}

func (lc *legalCheck) serve(t *testing.T, token string) string {
	t.Helper()
	served := &plugin.Plugin{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "example.legal", Version: "1.0", Title: "Legal check",
			Checks: []plugin.Check{{Name: "claims", Label: "Claims", PageTypes: []string{"article"}}},
			Store:  &plugin.Store{Collections: []plugin.Collection{{Name: "seen"}}},
		},
		Checks: map[string]func(context.Context, plugin.CheckRequest) (plugin.CheckResult, error){
			"claims": func(_ context.Context, req plugin.CheckRequest) (plugin.CheckResult, error) {
				lc.mu.Lock()
				defer lc.mu.Unlock()
				if lc.down {
					return plugin.CheckResult{}, errors.New("the rules are not at hand")
				}
				var addresses []string
				var result plugin.CheckResult
				for _, page := range req.Pages {
					addresses = append(addresses, page.URL)
					if strings.Contains(strings.ToLower(page.Title), "free") {
						result.Findings = append(result.Findings, plugin.Finding{
							Page: page.URL, Message: "A promise of what is free needs its conditions", Hold: true,
							Link: "https://example.org/rules#free",
						})
					}
					if page.Text("teaser") == "" {
						result.Findings = append(result.Findings, plugin.Finding{
							Page: page.URL, Message: "No teaser",
						})
					}
				}
				lc.asked = append(lc.asked, addresses)
				return result, nil
			},
		},
	}
	server := httptest.NewServer(served.Handler(token))
	t.Cleanup(server.Close)
	return server.URL
}

func (lc *legalCheck) requests() [][]string {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	return slices.Clone(lc.asked)
}

func TestAPluginHoldsAReleaseWithWhatItsCheckFinds(t *testing.T) {
	lc := &legalCheck{}
	t.Setenv("CAMUS_TEST_LEGAL_TOKEN", "legal-secret")
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nplugins: {legal: {}}\n")
	env.configure(fmt.Sprintf("plugins: {legal: {url: %q, token_env: CAMUS_TEST_LEGAL_TOKEN}}\n"+
		"plugin_data: {dir: %s}\n", lc.serve(t, "legal-secret"), t.TempDir()))
	ed := env.handler("editorial")
	if err := env.publishAll(); err != nil { // not granted yet: nobody asks it
		t.Fatal(err)
	}
	if asked := lc.requests(); len(asked) != 0 {
		t.Fatalf("asked without the right: %v", asked)
	}
	if w := do(ed, "PUT", "/_camus/api/plugins/legal/rights/checks", asAdmin); w.Code != 200 {
		t.Fatalf("grant: %d %s", w.Code, w.Body)
	}
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A, new\nfields:\n  teaser: Teaser A\n")
	env.write("sites/demo/index.yaml", "type: page\ntitle: Home, new\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	// the articles of the site that uses it that changed, not its other pages, nor the blog
	if asked := lc.requests(); len(asked) != 1 || !slices.Equal(asked[0], []string{"/news/a"}) {
		t.Fatalf("asked: %v", asked)
	}

	// A page that promises too much: the dry run and the publish name what holds it, with the page.
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Free tickets\n")
	for _, body := range []string{`{"dry_run": true}`, `{}`} {
		w := do(ed, "POST", "/_camus/api/publish", body, asAdmin)
		var held struct {
			Error  string `json:"error"`
			Checks []struct {
				Plugin, Title, Check, Site, Path, Message, Link string
				Hold                                            bool
			} `json:"plugin_checks"`
		}
		if w.Code != 422 || json.Unmarshal(w.Body.Bytes(), &held) != nil || len(held.Checks) != 1 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
		if got := held.Checks[0]; got.Plugin != "legal" || got.Title != "Legal check" || got.Check != "Claims" ||
			got.Path != "/sites/demo/news/b.yaml" || !got.Hold || got.Link != "https://example.org/rules#free" {
			t.Fatalf("%s: %+v", body, got)
		}
	}

	// Changed, it passes; what does not hold it, the dry run shows as a hint. Only what changed is asked about.
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Tickets, on sale now\n")
	w := do(ed, "POST", "/_camus/api/publish", `{"dry_run": true}`, asAdmin)
	var preview struct {
		Diff struct {
			Checks []struct{ Path, Message string } `json:"checks"`
		} `json:"diff"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &preview) != nil || len(preview.Diff.Checks) != 1 ||
		preview.Diff.Checks[0].Path != "/sites/demo/news/b.yaml" || preview.Diff.Checks[0].Message != "No teaser" {
		t.Fatalf("the dry run: %d %s", w.Code, w.Body)
	}
	if asked := lc.requests(); !slices.Equal(asked[len(asked)-1], []string{"/news/b"}) {
		t.Fatalf("asked about: %v", asked[len(asked)-1])
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}

	// A plugin that does not answer holds the release as well: what it is for must not pass unchecked.
	lc.mu.Lock()
	lc.down = true
	lc.mu.Unlock()
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Tickets, on sale now\nfields: {teaser: Soon}\n")
	w = do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin)
	if w.Code != 422 || !strings.Contains(w.Body.String(), `"failed":true`) ||
		!strings.Contains(w.Body.String(), "the rules are not at hand") {
		t.Fatalf("a plugin that fails: %d %s", w.Code, w.Body)
	}
	// An administrator takes away its right: the release passes.
	if w := do(ed, "DELETE", "/_camus/api/plugins/legal/rights/checks", asAdmin); w.Code != 200 {
		t.Fatalf("take away the right: %d %s", w.Code, w.Body)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
}

func TestAPluginElsewhereReachesItsStoreAtTheEditorialServer(t *testing.T) {
	lc := &legalCheck{}
	t.Setenv("CAMUS_TEST_LEGAL_TOKEN", "legal-secret")
	env := newEnv(t)
	env.configure(fmt.Sprintf("plugins: {legal: {url: %q, rights: [store], token_env: CAMUS_TEST_LEGAL_TOKEN}}\n"+
		"plugin_data: {dir: %s}\n", lc.serve(t, "legal-secret"), t.TempDir()))
	editorial := httptest.NewServer(env.handler("editorial"))
	defer editorial.Close()
	ctx := context.Background()

	store, err := plugin.StoreAt(editorial.URL+"/_camus/plugin-api/legal", "legal-secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(ctx, "seen", "/news/a", map[string]string{"hash": "abc"}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(ctx, "seen", "/news/a"); err != nil || !strings.Contains(string(got.Data), "abc") {
		t.Fatalf("read back: %+v %v", got, err)
	}
	// without its token, nobody reaches it, signed in or not
	req, _ := http.NewRequest(http.MethodGet, editorial.URL+"/_camus/plugin-api/legal/v1alpha1/store/seen/x", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("without a token: %d", resp.StatusCode)
	}
	// a live server answers none
	live := do(env.handler("live"), "GET", "/_camus/plugin-api/legal/v1alpha1/store/seen/x",
		func(r *http.Request) { r.Header.Set("Authorization", "Bearer legal-secret") })
	if live.Code == 200 {
		t.Fatalf("a live server: %d %s", live.Code, live.Body)
	}
}
