package main

import (
	"context"
	"encoding/json"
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

// fakeAPI is the API of Cloudflare as far as the plugin uses it: it keeps what it was asked to purge.
type fakeAPI struct {
	mu     sync.Mutex
	purges []map[string]any
	zones  []string
	status int // what it answers (default 200)
}

func (f *fakeAPI) serve(t *testing.T) *cloudflare {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || r.Method != http.MethodPost ||
			!strings.HasSuffix(r.URL.Path, "/purge_cache") {
			http.Error(w, `{"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}`,
				http.StatusForbidden)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.status != 0 {
			w.WriteHeader(f.status)
			_, _ = io.WriteString(w, `{"success":false,"errors":[{"code":971,"message":"Please wait"}]}`)
			return
		}
		f.purges = append(f.purges, body)
		f.zones = append(f.zones, strings.Split(r.URL.Path, "/")[2])
		_, _ = io.WriteString(w, `{"success":true,"errors":[],"result":{"id":"x"}}`)
	}))
	t.Cleanup(server.Close)
	return &cloudflare{base: server.URL, token: "tok", http: server.Client()}
}

func (f *fakeAPI) asked() ([]map[string]any, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.purges), slices.Clone(f.zones)
}

func event(t *testing.T, live plugin.ReleaseLive) plugin.Event {
	t.Helper()
	data, err := json.Marshal(live)
	if err != nil {
		t.Fatal(err)
	}
	return plugin.Event{SpecVersion: "1.0", ID: "r2@x", Type: plugin.EventReleaseLive, Data: data}
}

func strs(v any) []string {
	var out []string
	for _, s := range v.([]any) {
		out = append(out, s.(string))
	}
	return out
}

func TestPurgeWhatChanged(t *testing.T) {
	api := &fakeAPI{}
	plug := newPlugin(api.serve(t))
	plug.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	demo := plugin.Site{Name: "demo", BaseURL: "https://www.example.org", Hosts: []string{
		"www.example.org",
		"example.org",
	}, Settings: map[string]string{"zone_id": "z1"}}
	err := plug.OnEvent(context.Background(), event(t, plugin.ReleaseLive{Release: "r2", Sites: []plugin.SiteChanges{
		{Site: demo, Paths: []string{"/", "/news", "/news/a", "/news-archive", "/über uns"}},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	purges, zones := api.asked()
	if len(purges) != 2 || !slices.Equal(zones, []string{"z1", "z1"}) {
		t.Fatalf("purges: %v %v", purges, zones)
	}
	// /news takes /news/a and /news-archive along; the home page goes by its address
	if got := strs(purges[0]["prefixes"]); !slices.Equal(got, []string{
		"www.example.org/news",
		"www.example.org/%C3%BCber%20uns",
	}) {
		t.Fatalf("prefixes: %v", got)
	}
	if got := strs(purges[1]["files"]); !slices.Equal(got, []string{"https://www.example.org/"}) {
		t.Fatalf("files: %v", got)
	}
}

// A path in the folder of a language with hosts of its own is purged on them, without the folder; the whole site takes
// them along.
func TestPurgeOnTheHostsOfALanguage(t *testing.T) {
	api := &fakeAPI{}
	plug := newPlugin(api.serve(t))
	plug.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	demo := plugin.Site{
		Name: "demo", BaseURL: "https://example.de", Hosts: []string{"example.de"},
		LanguageHosts: map[string]plugin.LanguageHost{
			"en": {BaseURL: "https://example.com", Hosts: []string{"example.com", "www.example.com"}},
		},
		Settings: map[string]string{"zone_id": "z1"},
	}
	err := plug.OnEvent(context.Background(), event(t, plugin.ReleaseLive{Release: "r2", Sites: []plugin.SiteChanges{
		{Site: demo, Paths: []string{"/news", "/en", "/en/news/a", "/fr/actualites"}},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	purges, _ := api.asked()
	if len(purges) != 2 ||
		!slices.Equal(strs(purges[0]["prefixes"]), []string{"example.de/fr/actualites", "example.de/news", "example.com/news/a"}) ||
		!slices.Equal(strs(purges[1]["files"]), []string{"https://example.com/"}) {
		t.Fatalf("purges: %v", purges)
	}
	if got := demo.URL("/en/news/a"); got != "https://example.com/news/a" {
		t.Errorf("the address of an English page: %s", got)
	}
	if got := demo.Resolve("ref:/news"); got != "https://example.de/news" {
		t.Errorf("the address of a German page: %s", got)
	}

	api = &fakeAPI{}
	plug = newPlugin(api.serve(t))
	plug.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	err = plug.OnEvent(context.Background(), event(t, plugin.ReleaseLive{Sites: []plugin.SiteChanges{
		{Site: demo, Everything: true},
	}}))
	if purges, _ := api.asked(); err != nil || len(purges) != 1 ||
		!slices.Equal(strs(purges[0]["hosts"]), []string{"example.de", "example.com"}) {
		t.Fatalf("the whole site: %v %v", err, purges)
	}
}

func TestPurgeTheSiteWhenMuchChanged(t *testing.T) {
	api := &fakeAPI{}
	plug := newPlugin(api.serve(t))
	plug.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	sites := []plugin.SiteChanges{
		{Site: plugin.Site{
			Name: "a", Hosts: []string{"a.example.org", "*.a.example.org"},
			Settings: map[string]string{"zone_id": "za"},
		}, Everything: true},
		{Site: plugin.Site{
			Name: "b", Hosts: []string{"b.example.org"},
			Settings: map[string]string{"zone_id": "zb", "whole_zone": "true"},
		}, Everything: true},
	}
	if err := plug.OnEvent(context.Background(), event(t, plugin.ReleaseLive{Sites: sites})); err != nil {
		t.Fatal(err)
	}
	purges, zones := api.asked()
	if len(purges) != 2 || !slices.Equal(strs(purges[0]["hosts"]), []string{"a.example.org"}) ||
		purges[1]["purge_everything"] != true || !slices.Equal(zones, []string{"za", "zb"}) {
		t.Fatalf("purges: %v %v", purges, zones)
	}
}

func TestPurgeByTag(t *testing.T) {
	api := &fakeAPI{}
	plug := newPlugin(api.serve(t))
	plug.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	demo := plugin.Site{
		Name: "demo", BaseURL: "https://www.example.org", Tag: "camus-site-demo",
		Settings: map[string]string{"zone_id": "z1", "purge_by": "tags"},
	}
	many := make([]string, 0, 150)
	for i := range 150 {
		many = append(many, fmt.Sprintf("camus-%012x", i))
	}
	err := plug.OnEvent(context.Background(), event(t, plugin.ReleaseLive{Release: "r2", Sites: []plugin.SiteChanges{
		{Site: demo, Everything: true, Tags: many}, // a shared part: by tag no longer all of it
	}}))
	if err != nil {
		t.Fatal(err)
	}
	purges, _ := api.asked()
	if len(purges) != 2 || !slices.Equal(strs(purges[0]["tags"]), many[:100]) ||
		!slices.Equal(strs(purges[1]["tags"]), many[100:]) {
		t.Fatalf("purges: %v", purges)
	}
	// the tag of the site alone: all of it, by its host
	err = plug.OnEvent(context.Background(), event(t, plugin.ReleaseLive{Release: "r3", Sites: []plugin.SiteChanges{
		{Site: demo, Everything: true, Tags: []string{"camus-site-demo"}},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	if purges, _ = api.asked(); len(purges) != 3 || !slices.Equal(strs(purges[2]["hosts"]), []string{"www.example.org"}) {
		t.Fatalf("purges: %v", purges)
	}
}

func TestErrorsThatGoAwayAndThoseThatDoNot(t *testing.T) {
	api := &fakeAPI{status: http.StatusTooManyRequests}
	plug := newPlugin(api.serve(t))
	plug.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	ok := plugin.Site{Name: "demo", Hosts: []string{"demo.test"}, Settings: map[string]string{"zone_id": "z1"}}
	err := plug.OnEvent(context.Background(), event(t, plugin.ReleaseLive{Sites: []plugin.SiteChanges{
		{Site: ok, Paths: []string{"/a"}},
	}}))
	if err == nil || plugin.IsPermanent(err) || !strings.Contains(err.Error(), "Please wait") {
		t.Fatalf("too many requests: %v", err)
	}
	noZone := plugin.Site{Name: "demo", Hosts: []string{"demo.test"}, Settings: map[string]string{}}
	err = plug.OnEvent(context.Background(), event(t, plugin.ReleaseLive{Sites: []plugin.SiteChanges{
		{Site: noZone, Paths: []string{"/a"}},
	}}))
	if !plugin.IsPermanent(err) {
		t.Fatalf("no zone: %v", err)
	}
}

func TestActions(t *testing.T) {
	api := &fakeAPI{}
	plug := newPlugin(api.serve(t))
	plug.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := plug.Handler("")
	demo := plugin.Site{Name: "demo", BaseURL: "http://demo.test:8080", Settings: map[string]string{"zone_id": "z1"}}
	call := func(action string, params map[string]string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(plugin.ActionRequest{Action: action, Site: demo, Params: params})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, plugin.PathActions+action,
			strings.NewReader(string(body))))
		return w
	}
	if w := call("purge-site", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "fetches the site") {
		t.Fatalf("purge-site: %d %s", w.Code, w.Body)
	}
	w := call("purge-paths", map[string]string{"paths": "/events\nhttp://demo.test:8080/news/a\n\n"})
	if w.Code != 200 {
		t.Fatalf("purge-paths: %d %s", w.Code, w.Body)
	}
	if w := call("purge-paths", map[string]string{"paths": "events"}); w.Code != 422 {
		t.Fatalf("purge-paths without a path: %d %s", w.Code, w.Body)
	}
	purges, _ := api.asked()
	if len(purges) != 2 || !slices.Equal(strs(purges[0]["hosts"]), []string{"demo.test:8080"}) ||
		!slices.Equal(strs(purges[1]["prefixes"]), []string{"demo.test:8080/events", "demo.test:8080/news/a"}) {
		t.Fatalf("purges: %v", purges)
	}
	// every text of the manifest has its German translation
	for _, text := range manifestTexts() {
		if manifest.Translations["de"][text] == "" {
			t.Errorf("no German for %q", text)
		}
	}
}

func manifestTexts() []string {
	texts := []string{manifest.Description, "Cloudflare fetches the site again.", "Cloudflare fetches the pages again."}
	for _, field := range manifest.Settings {
		texts = append(texts, field.Label, field.Help)
		texts = append(texts, field.Options...)
	}
	for _, action := range manifest.Actions {
		texts = append(texts, action.Label, action.Description, action.Confirm)
		for _, field := range action.Params {
			texts = append(texts, field.Label, field.Help)
		}
	}
	return slices.DeleteFunc(texts, func(s string) bool { return s == "" || s == "Cloudflare" })
}
