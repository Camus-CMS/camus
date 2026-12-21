package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/plugins"
	"github.com/camus-cms/camus/plugin"
)

// testPlugin is a plugin at an url: it keeps the events it gets, and fails the first ones when told to.
type testPlugin struct {
	mu      sync.Mutex
	events  []plugin.Event
	fail    int // how many events it refuses (with 503) before it takes one
	refuse  bool
	actions []plugin.ActionRequest
}

func (tp *testPlugin) received() []plugin.Event {
	tp.mu.Lock()
	defer tp.mu.Unlock()
	return slices.Clone(tp.events)
}

func (tp *testPlugin) serve(t *testing.T, token string) string {
	t.Helper()
	served := &plugin.Plugin{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "cdn", Version: "1.0.0", Title: "CDN",
			Events:   []plugin.Subscription{{Type: plugin.EventReleaseLive}},
			Settings: []plugin.Field{{Name: "zone", Label: "Zone", Required: true}},
			Actions: []plugin.Action{
				{ID: "purge", Context: plugin.ContextSite, Label: "Purge"},
				{
					ID: "look", Context: plugin.ContextSite, Label: "Look", Role: plugin.RoleEditor,
					Params: []plugin.Field{{Name: "what", Label: "What", Required: true}},
				},
				{ID: "reset", Context: plugin.ContextSite, Label: "Reset", Role: plugin.RoleAdmin},
			},
		},
		OnEvent: func(_ context.Context, event plugin.Event) error {
			tp.mu.Lock()
			defer tp.mu.Unlock()
			if tp.refuse {
				return plugin.Permanent(fmt.Errorf("not this one"))
			}
			if tp.fail > 0 {
				tp.fail--
				return fmt.Errorf("not yet")
			}
			tp.events = append(tp.events, event)
			return nil
		},
		Actions: map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
			"purge": func(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
				tp.mu.Lock()
				defer tp.mu.Unlock()
				tp.actions = append(tp.actions, req)
				return plugin.ActionResult{Message: "purged " + req.Site.Settings["zone"]}, nil
			},
			"look": func(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
				return plugin.ActionResult{Message: "looked at " + req.Params["what"]}, nil
			},
		},
	}
	server := httptest.NewServer(served.Handler(token))
	t.Cleanup(server.Close)
	return server.URL
}

func releaseLive(t *testing.T, event plugin.Event) plugin.ReleaseLive {
	t.Helper()
	if event.Type != plugin.EventReleaseLive || event.SpecVersion != "1.0" || event.ID == "" {
		t.Fatalf("event: %+v", event)
	}
	var live plugin.ReleaseLive
	if err := event.Decode(&live); err != nil {
		t.Fatal(err)
	}
	return live
}

func TestPluginsHearWhatWentLive(t *testing.T) {
	tp := &testPlugin{}
	t.Setenv("CAMUS_TEST_CDN_TOKEN", "s3cret")
	env := newEnv(t)
	env.write("site-store/demo.yaml",
		"hosts: [demo.test]\ndefault: true\nbase_url: https://demo.test\nplugins: {cdn: {zone: z1}}\n")
	env.configure(fmt.Sprintf("plugins: {cdn: {url: %q, rights: [release, actions], token_env: CAMUS_TEST_CDN_TOKEN}}\n"+
		"plugin_data: {dir: %s}\n",
		tp.serve(t, "s3cret"), t.TempDir()))
	ed := env.handler("editorial")

	// The plugin was there before anything went live: the first release is news to it from top to bottom. The blog
	// does not use it.
	if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	eventually(t, "the event of the first release", func() bool { return len(tp.received()) == 1 })
	first := releaseLive(t, tp.received()[0])
	if first.Previous != "" || len(first.Sites) != 1 || first.Sites[0].Name != "demo" ||
		first.Sites[0].Settings["zone"] != "z1" || first.Sites[0].BaseURL != "https://demo.test" {
		t.Fatalf("first: %+v", first)
	}
	// the definition of the site is new as well: all of it
	if !first.Sites[0].Everything || !slices.Contains(first.Sites[0].Reasons, "the definition of the site") {
		t.Fatalf("the first release: %+v", first.Sites[0])
	}

	// A page changes: it and the folders above it, up to the home page.
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A, new\n")
	if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	eventually(t, "the event of the second release", func() bool { return len(tp.received()) == 2 })
	second := releaseLive(t, tp.received()[1])
	if second.Previous != first.Release || second.Sites[0].Everything ||
		!slices.Equal(second.Sites[0].Paths, []string{"/", "/news", "/news/a"}) {
		t.Fatalf("second: %+v", second)
	}

	// A part many pages show: everything of the site.
	env.write("sites/demo/_shared/x.yaml", "type: page\ntitle: internal, new\n")
	if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	eventually(t, "the event of the third release", func() bool { return len(tp.received()) == 3 })
	third := releaseLive(t, tp.received()[2])
	if !third.Sites[0].Everything || len(third.Sites[0].Paths) != 0 ||
		!slices.Equal(third.Sites[0].Reasons, []string{"the shared part /_shared/x.yaml"}) {
		t.Fatalf("third: %+v", third)
	}

	// A change of the blog alone is no news to the plugin.
	env.write("sites/blog/index.yaml", "type: page\ntitle: Blog, new\n")
	if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	time.Sleep(300 * time.Millisecond)
	if got := len(tp.received()); got != 3 {
		t.Fatalf("events after a change of the blog: %d", got)
	}

	// The administrators see how it runs; it waits for nothing.
	w := do(ed, "GET", "/_camus/api/plugins", asAdmin)
	var listed struct {
		Plugins []struct {
			Name, Title, Runs, Where string
			Ready                    bool
			Sites                    []string
			Status                   *struct{ Up bool }
			Waiting, Failed          int
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil || w.Code != 200 || len(listed.Plugins) != 1 {
		t.Fatalf("plugins: %d %s", w.Code, w.Body)
	}
	if got := listed.Plugins[0]; !got.Ready || got.Title != "CDN" || got.Runs != "url" || got.Status == nil ||
		!got.Status.Up || !slices.Equal(got.Sites, []string{"demo"}) || got.Waiting != 0 {
		t.Fatalf("plugin: %+v", got)
	}
	// an editor sees what it offers, not where it runs
	if w := do(ed, "GET", "/_camus/api/plugins", asEditor); w.Code != 200 || strings.Contains(w.Body.String(), "where") {
		t.Fatalf("plugins for an editor: %d %s", w.Code, w.Body)
	}
}

func TestPluginEventsWaitWhileThePluginFails(t *testing.T) {
	tp := &testPlugin{fail: 2}
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nplugins: {cdn: {zone: z1}}\n")
	events := t.TempDir()
	env.configure(fmt.Sprintf("plugins: {cdn: {url: %q, rights: [release, actions]}}\n"+
		"plugin_data: {dir: %s}\n", tp.serve(t, ""), events))
	ed := env.handler("editorial")
	if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	// it did not take it: the event waits, with what went wrong, to be sent again in a minute
	eventually(t, "an attempt", func() bool {
		w := do(ed, "GET", "/_camus/api/plugins/cdn/events", asAdmin)
		return strings.Contains(w.Body.String(), `"attempts":1`) && strings.Contains(w.Body.String(), "not yet")
	})
	if got := len(tp.received()); got != 0 {
		t.Fatalf("events taken: %d", got)
	}
}

func TestPluginsKeepWhatTheyRefuse(t *testing.T) {
	tp := &testPlugin{refuse: true}
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nplugins: {cdn: {zone: z1}}\n")
	env.configure(fmt.Sprintf("plugins: {cdn: {url: %q, rights: [release, actions]}}\n"+
		"plugin_data: {dir: %s}\n", tp.serve(t, ""), t.TempDir()))
	ed := env.handler("editorial")
	if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	var failed struct {
		Waiting []struct{ ID string }
		Failed  []struct {
			ID    string
			Error string
		}
	}
	eventually(t, "the refused event among the failed ones", func() bool {
		w := do(ed, "GET", "/_camus/api/plugins/cdn/events", asAdmin)
		_ = json.Unmarshal(w.Body.Bytes(), &failed)
		return len(failed.Failed) == 1
	})
	if !strings.Contains(failed.Failed[0].Error, "not this one") {
		t.Fatalf("failed: %+v", failed)
	}
	if w := do(ed, "GET", "/_camus/api/plugins/cdn/events", asEditor); w.Code != 403 {
		t.Fatalf("events for an editor: %d", w.Code)
	}
	// sent again, it is taken now
	tp.mu.Lock()
	tp.refuse = false
	tp.mu.Unlock()
	if w := do(ed, "POST", "/_camus/api/plugins/cdn/events/"+failed.Failed[0].ID+"/retry", asAdmin); w.Code != 204 {
		t.Fatalf("retry: %d %s", w.Code, w.Body)
	}
	eventually(t, "the event taken", func() bool { return len(tp.received()) == 1 })
	if w := do(ed, "DELETE", "/_camus/api/plugins/cdn/events/"+failed.Failed[0].ID, asAdmin); w.Code != 404 {
		t.Fatalf("discard what is gone: %d", w.Code)
	}
}

func TestPluginActions(t *testing.T) {
	tp := &testPlugin{}
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nplugins: {cdn: {zone: z1}}\n")
	env.configure(fmt.Sprintf("plugins: {cdn: {url: %q, rights: [release, actions]}}\n"+
		"plugin_data: {dir: %s}\n", tp.serve(t, ""), t.TempDir()))
	ed := env.handler("editorial")
	// who publishes the site starts what a publisher may
	w := do(ed, "POST", "/_camus/api/sites/demo/plugins/cdn/actions/purge", `{}`, asEditor)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "purged z1") {
		t.Fatalf("purge: %d %s", w.Code, w.Body)
	}
	tp.mu.Lock()
	got := tp.actions[0]
	tp.mu.Unlock()
	if got.Action != "purge" || got.Site.Name != "demo" || got.User.ID != editor {
		t.Fatalf("the action: %+v", got)
	}
	// an editor who does not publish
	if w := do(ed, "POST", "/_camus/api/sites/demo/plugins/cdn/actions/purge", `{}`, asBen); w.Code != 403 {
		t.Fatalf("purge by a writer: %d %s", w.Code, w.Body)
	}
	if w := do(ed, "POST", "/_camus/api/sites/demo/plugins/cdn/actions/look", `{"params":{"what":" news "}}`,
		asBen); w.Code != 200 || !strings.Contains(w.Body.String(), "looked at news") {
		t.Fatalf("look by a writer: %d %s", w.Code, w.Body)
	}
	if w := do(ed, "POST", "/_camus/api/sites/demo/plugins/cdn/actions/look", `{}`, asBen); w.Code != 400 {
		t.Fatalf("look without what: %d %s", w.Code, w.Body)
	}
	if w := do(ed, "POST", "/_camus/api/sites/demo/plugins/cdn/actions/reset", `{}`, asEditor); w.Code != 403 {
		t.Fatalf("reset by a publisher: %d %s", w.Code, w.Body)
	}
	// the plugin has no answer for reset
	if w := do(ed, "POST", "/_camus/api/sites/demo/plugins/cdn/actions/reset", `{}`, asAdmin); w.Code != 502 {
		t.Fatalf("reset by an administrator: %d %s", w.Code, w.Body)
	}
	// the blog does not use the plugin
	if w := do(ed, "POST", "/_camus/api/sites/blog/plugins/cdn/actions/purge", `{}`, asEditor); w.Code != 404 {
		t.Fatalf("purge for the blog: %d %s", w.Code, w.Body)
	}
	if w := do(ed, "POST", "/_camus/api/sites/demo/plugins/other/actions/purge", `{}`, asEditor); w.Code != 404 {
		t.Fatalf("another plugin: %d %s", w.Code, w.Body)
	}
}

// An administrator grants a plugin the rights it asks for, one at a time, and withdraws them; the audit records both,
// and what the plugin may do follows at once. Nobody else may.
func TestAnAdministratorGrantsThePluginItsRights(t *testing.T) {
	tp := &testPlugin{}
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nplugins: {cdn: {zone: z1}}\n")
	env.configure(fmt.Sprintf("plugins: {cdn: {url: %q, rights: [release]}}\nplugin_data: {dir: %s}\n",
		tp.serve(t, ""), t.TempDir()))
	recorded := env.keepSaves()
	ed := env.handler("editorial")
	purge := func() int {
		return do(ed, "POST", "/_camus/api/sites/demo/plugins/cdn/actions/purge", `{}`, asEditor).Code
	}
	if code := purge(); code != 404 {
		t.Fatalf("an action without the right: %d", code)
	}
	if w := do(ed, "PUT", "/_camus/api/plugins/cdn/rights/actions", "", asEditor); w.Code != 403 {
		t.Fatalf("an editor grants: %d", w.Code)
	}
	var answer struct{ Rights []plugins.RightState }
	w := do(ed, "PUT", "/_camus/api/plugins/cdn/rights/actions", "", asAdmin)
	if err := json.Unmarshal(w.Body.Bytes(), &answer); w.Code != 200 || err != nil {
		t.Fatalf("grant: %d %s", w.Code, w.Body)
	}
	if got := answer.Rights; len(got) != 2 || !got[1].Covered || got[1].Granted.By != "root" || !got[0].Configured {
		t.Fatalf("the rights: %+v", got)
	}
	if code := purge(); code != 200 {
		t.Fatalf("an action with the right: %d", code)
	}
	if found := recorded.Find(audit.ActionPluginGrant); len(found) != 1 || found[0].Target["right"] != "actions" ||
		found[0].Details["id"] != "cdn" {
		t.Fatalf("the audit: %+v", found)
	}
	for right, want := range map[string]int{"release": 409, "nothing": 404} {
		if w := do(ed, "DELETE", "/_camus/api/plugins/cdn/rights/"+right, "", asAdmin); w.Code != want {
			t.Errorf("withdraw %s: %d %s", right, w.Code, w.Body)
		}
	}
	if w := do(ed, "PUT", "/_camus/api/plugins/cdn/rights/routes", "", asAdmin); w.Code != 404 {
		t.Errorf("a right it does not ask for: %d %s", w.Code, w.Body)
	}
	if w := do(ed, "DELETE", "/_camus/api/plugins/cdn/rights/actions", "", asAdmin); w.Code != 200 {
		t.Fatalf("withdraw: %d %s", w.Code, w.Body)
	}
	if code := purge(); code != 404 || len(recorded.Find(audit.ActionPluginWithdraw)) != 1 {
		t.Fatalf("withdrawn: %d", code)
	}
}
