package server_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// pagePlugin is a plugin that follows the events of the pages of type event: it keeps them, and notes on each page
// which event it heard last.
type pagePlugin struct {
	mu      sync.Mutex
	pages   []plugin.PageEvent
	types   []string // of the events
	actions []plugin.ActionRequest
}

func (pp *pagePlugin) heard() ([]string, []plugin.PageEvent) {
	pp.mu.Lock()
	defer pp.mu.Unlock()
	return slices.Clone(pp.types), slices.Clone(pp.pages)
}

func (pp *pagePlugin) serve(t *testing.T) string {
	t.Helper()
	types := []string{"event"}
	served := &plugin.Plugin{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "board", Version: "1.0.0", Title: "Board",
			Events: []plugin.Subscription{
				{Type: plugin.EventPagePublished, PageTypes: types},
				{Type: plugin.EventPageChanged, PageTypes: types},
				{Type: plugin.EventPageWithdrawn, PageTypes: types},
			},
			Actions: []plugin.Action{
				{ID: "post", Context: plugin.ContextPage, Label: "Post", Role: plugin.RoleEditor, PageTypes: types},
				{ID: "unpost", Context: plugin.ContextPage, Label: "Unpost", PageTypes: types, ByNote: true},
				{ID: "purge", Context: plugin.ContextSite, Label: "Purge"},
			},
		},
		OnPage: func(_ context.Context, event plugin.Event, page plugin.PageEvent) (plugin.EventReply, error) {
			pp.mu.Lock()
			defer pp.mu.Unlock()
			pp.types, pp.pages = append(pp.types, event.Type), append(pp.pages, page)
			if event.Type == plugin.EventPageWithdrawn {
				return plugin.EventReply{Forget: true}, nil
			}
			return plugin.EventReply{Note: &plugin.Note{
				Text: "heard " + event.Type, Link: "https://board.example" + page.Page.URL,
				Data: map[string]string{"id": page.Site.Name + page.Page.URL},
			}}, nil
		},
		Actions: map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
			"post": func(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
				pp.mu.Lock()
				defer pp.mu.Unlock()
				pp.actions = append(pp.actions, req)
				return plugin.ActionResult{
					Message: "posted", Note: &plugin.Note{Text: "posted by hand", Actions: []string{"unpost", "Bad id"}},
				}, nil
			},
			"unpost": func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error) {
				return plugin.ActionResult{Message: "unposted", Forget: true}, nil
			},
		},
	}
	server := httptest.NewServer(served.Handler(""))
	t.Cleanup(server.Close)
	return server.URL
}

// pagePlugins is what the editor of a page shows of the plugins.
type pagePlugins struct {
	Plugins []struct {
		Name    string
		Note    *plugin.Note
		Actions []plugin.Action
	}
	Live bool
}

// A plugin that asks for the events of the pages of a type hears when one goes live, changes (a translation also when
// its original does) and is withdrawn, with its fields as visitors see them; what it notes on a page comes along with
// the later events and actions of the page, and the editor shows it.
func TestPluginsFollowThePagesOfAType(t *testing.T) {
	pp := &pagePlugin{}
	data := t.TempDir()
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.test\n"+
		"languages: [de, en]\nplugins: {board: {}}\n")
	env.write("sites/demo/events/konzert.yaml",
		"type: event\ntitle: Konzert\nfields: {start: \"2026-11-07T20:00\", location: Saal}\n")
	env.write("sites/demo/en/events/concert.yaml",
		"type: event\ntitle: Concert\nmeta: {translation_of: ref:/events/konzert}\nfields: {location: Hall}\n")
	env.configure(fmt.Sprintf("plugins: {board: {url: %q, rights: [pages, actions]}}\n"+
		"plugin_data: {dir: %s}\n", pp.serve(t), data))
	ed := env.handler("editorial")
	ofPage := func(resourcePath string, who func(*http.Request)) pagePlugins {
		t.Helper()
		var shown pagePlugins
		decodeJSON(t, do(ed, "GET", "/_camus/api/sites/demo/plugins/page?path="+resourcePath, who), &shown)
		return shown
	}
	publish := func() {
		t.Helper()
		if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
			t.Fatalf("publish: %d %s", w.Code, w.Body)
		}
	}

	// The first release: both events are new; the other pages are of other types.
	publish()
	eventually(t, "the events of the first release", func() bool { types, _ := pp.heard(); return len(types) == 2 })
	types, pages := pp.heard()
	if !slices.Equal(types, []string{plugin.EventPagePublished, plugin.EventPagePublished}) {
		t.Fatalf("types: %v", types)
	}
	en, de := pages[0].Page, pages[1].Page
	if en.URL != "/en/events/concert" || en.Link != "https://demo.test/en/events/concert" || en.Language != "en" ||
		en.Title != "Concert" || en.Fields["location"] != "Hall" || !en.Live || en.Note != nil ||
		pages[0].Site.Name != "demo" || pages[0].Site.BaseURL != "https://demo.test" {
		t.Fatalf("the translation: %+v", pages[0])
	}
	// the translation shows the start of its original
	if en.Fields["start"] != "2026-11-07T20:00" {
		t.Fatalf("the fields of the translation: %v", en.Fields)
	}
	if de.URL != "/events/konzert" || de.Language != "de" || de.Fields["location"] != "Saal" {
		t.Fatalf("the original: %+v", de)
	}

	// The editor of the page shows the note and the actions for the page (not those of the site), of those that go by
	// the note only what it names: unpost not before the page is posted.
	var shown pagePlugins
	eventually(t, "the note on the page", func() bool {
		shown = ofPage("/sites/demo/events/konzert.yaml", asEditor)
		return len(shown.Plugins) == 1 && shown.Plugins[0].Note != nil
	})
	if got := shown.Plugins[0]; !shown.Live || got.Name != "board" || got.Note.Text != "heard camus.page.published" ||
		got.Note.Link != "https://board.example/events/konzert" || len(got.Actions) != 1 || got.Actions[0].ID != "post" {
		t.Fatalf("the plugins of the page: %+v", shown)
	}
	if w := do(ed, "POST", "/_camus/api/sites/demo/plugins/board/actions/unpost",
		`{"page":"/sites/demo/events/konzert.yaml"}`, asEditor); w.Code != 409 ||
		!strings.Contains(w.Body.String(), `"conflict":"note"`) {
		t.Fatalf("unpost before the page is posted: %d %s", w.Code, w.Body)
	}
	// a writer may start the action of an editor alone
	shown = ofPage("/sites/demo/events/konzert.yaml", asBen)
	if len(shown.Plugins) != 1 || len(shown.Plugins[0].Actions) != 1 || shown.Plugins[0].Actions[0].ID != "post" {
		t.Fatalf("the plugins of the page for a writer: %+v", shown)
	}
	// a page of another type: nothing
	shown = ofPage("/sites/demo/news/a.yaml", asEditor)
	if len(shown.Plugins) != 0 {
		t.Fatalf("the plugins of an article: %+v", shown)
	}

	// The original changes a field it shares: both change, each with what the plugin noted on it.
	env.write("sites/demo/events/konzert.yaml",
		"type: event\ntitle: Konzert\nfields: {start: \"2026-11-08T20:00\", location: Saal}\n")
	publish()
	eventually(t, "the events of the second release", func() bool { types, _ := pp.heard(); return len(types) == 4 })
	types, pages = pp.heard()
	if !slices.Equal(types[2:], []string{plugin.EventPageChanged, plugin.EventPageChanged}) {
		t.Fatalf("types: %v", types)
	}
	for _, changed := range pages[2:] {
		if changed.Page.Fields["start"] != "2026-11-08T20:00" || changed.Page.Note == nil ||
			changed.Page.Note.Text != "heard camus.page.published" ||
			changed.Page.Note.Data["id"] != "demo"+changed.Page.URL {
			t.Fatalf("changed: %+v", changed.Page)
		}
	}

	// An action of the page: the page as it is live, with its note; what the plugin answers is noted.
	if w := do(ed, "POST", "/_camus/api/sites/demo/plugins/board/actions/post",
		`{"page":"/sites/demo/events/konzert.yaml"}`, asBen); w.Code != 200 || !strings.Contains(w.Body.String(),
		"posted") {
		t.Fatalf("post: %d %s", w.Code, w.Body)
	}
	pp.mu.Lock()
	acted := pp.actions[0]
	pp.mu.Unlock()
	if acted.Page == nil || !acted.Page.Live || acted.Page.URL != "/events/konzert" ||
		acted.Page.Fields["start"] != "2026-11-08T20:00" || acted.Page.Note == nil ||
		acted.Page.Note.Text != "heard camus.page.changed" {
		t.Fatalf("the page of the action: %+v", acted.Page)
	}
	shown = ofPage("/sites/demo/events/konzert.yaml", asEditor)
	if len(shown.Plugins) != 1 || shown.Plugins[0].Note == nil || shown.Plugins[0].Note.Text != "posted by hand" ||
		!slices.Equal(shown.Plugins[0].Note.Actions, []string{"unpost"}) || len(shown.Plugins[0].Actions) != 2 {
		t.Fatalf("the note after the action, which names unpost: %+v", shown)
	}
	if w := do(ed, "POST", "/_camus/api/sites/demo/plugins/board/actions/unpost",
		`{"page":"/sites/demo/events/konzert.yaml"}`, asEditor); w.Code != 200 {
		t.Fatalf("unpost: %d %s", w.Code, w.Body)
	}
	shown = ofPage("/sites/demo/events/konzert.yaml", asEditor)
	if len(shown.Plugins) != 1 || shown.Plugins[0].Note != nil {
		t.Fatalf("the note after unpost: %+v", shown)
	}
	// a page that is not live yet: its address, type and title alone
	env.write("sites/demo/events/neu.yaml", "type: event\ntitle: Neu\nfields: {start: \"2019-12-01T20:00\", location: Hof}\n")
	if w := do(ed, "POST", "/_camus/api/sites/demo/plugins/board/actions/post",
		`{"page":"/sites/demo/events/neu.yaml"}`, asEditor); w.Code != 200 {
		t.Fatalf("post a draft: %d %s", w.Code, w.Body)
	}
	pp.mu.Lock()
	acted = pp.actions[1]
	pp.mu.Unlock()
	if acted.Page.Live || acted.Page.Title != "Neu" || acted.Page.Fields != nil || acted.Page.URL != "/events/neu" {
		t.Fatalf("the page of the action, not live: %+v", acted.Page)
	}
	// the action is not one for an article, nor for a page of another site
	if w := do(ed, "POST", "/_camus/api/sites/demo/plugins/board/actions/post", `{"page":"/sites/demo/news/a.yaml"}`,
		asEditor); w.Code != 400 {
		t.Fatalf("post an article: %d %s", w.Code, w.Body)
	}
	if w := do(ed, "POST", "/_camus/api/sites/demo/plugins/board/actions/post", `{"page":"/sites/blog/index.yaml"}`,
		asEditor); w.Code != 404 {
		t.Fatalf("post a page of the blog: %d %s", w.Code, w.Body)
	}
	if err := os.Remove(filepath.Join(env.content, "sites/demo/events/neu.yaml")); err != nil {
		t.Fatal(err)
	}

	// The translation is deleted: it is withdrawn, and its note forgotten.
	if err := os.Remove(filepath.Join(env.content, "sites/demo/en/events/concert.yaml")); err != nil {
		t.Fatal(err)
	}
	publish()
	eventually(t, "the event of the third release", func() bool { types, _ := pp.heard(); return len(types) == 5 })
	types, pages = pp.heard()
	if types[4] != plugin.EventPageWithdrawn || pages[4].Page.URL != "/en/events/concert" ||
		pages[4].Page.Live || pages[4].Page.Note == nil || pages[4].Page.Title != "Concert" {
		t.Fatalf("withdrawn: %s %+v", types[4], pages[4].Page)
	}
	eventually(t, "the note forgotten", func() bool {
		notes, err := os.ReadFile(filepath.Join(data, "board", "notes", "demo.json"))
		return err == nil && !strings.Contains(string(notes), "/en/events/concert")
	})

	// The site no longer uses the plugin: what changes on it is nobody's news.
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\n")
	if err := os.Remove(filepath.Join(env.content, "sites/demo/events/konzert.yaml")); err != nil {
		t.Fatal(err)
	}
	publish()
	time.Sleep(300 * time.Millisecond)
	if types, _ := pp.heard(); len(types) != 5 {
		t.Fatalf("events after the site left the plugin: %v", types[5:])
	}
}

// A page that a plugin follows is withdrawn when its time to go off the net comes, its own or that of the folder it
// lies in, while its release stays live: the event carries that time and nobody who made it happen. A page whose time
// has passed when it goes live is never published.
func TestPluginsHearOfAPageThatGoesOffTheNet(t *testing.T) {
	pp := &pagePlugin{}
	env := newEnv(t)
	soon := time.Now().UTC().Add(3 * time.Second).Truncate(time.Second)
	later := soon.Add(time.Second)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nplugins: {board: {}}\n")
	env.write("sites/demo/events/concert.yaml", "type: event\ntitle: Concert\n"+
		"meta: {offline_at: \""+soon.Format(time.RFC3339)+"\"}\nfields: {start: \"2027-03-01T20:00\", location: Hall}\n")
	env.write("sites/demo/events/past.yaml", "type: event\ntitle: Past\n"+
		"meta: {offline_at: \"2020-01-01T00:00:00Z\"}\nfields: {start: \"2019-12-01T20:00\", location: Yard}\n")
	env.write("sites/demo/festival/_meta/_folder.yaml", "offline_at: \""+later.Format(time.RFC3339)+"\"\n")
	env.write("sites/demo/festival/dance.yaml",
		"type: event\ntitle: Dance\nfields: {start: \"2027-03-02T20:00\", location: Meadow}\n")
	env.configure(fmt.Sprintf("plugins: {board: {url: %q, rights: [pages, actions]}}\n"+
		"plugin_data: {dir: %s}\n", pp.serve(t), t.TempDir()))
	ed := env.handler("editorial")
	if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}

	eventually(t, "the pages that are on the net", func() bool { types, _ := pp.heard(); return len(types) == 2 })
	types, pages := pp.heard()
	if !slices.Equal(types, []string{plugin.EventPagePublished, plugin.EventPagePublished}) ||
		pages[0].Page.URL != "/events/concert" || pages[1].Page.URL != "/festival/dance" {
		t.Fatalf("published: %v %+v", types, pages)
	}
	release := pages[0].Release

	eventuallyWithin(t, 8*time.Second, "the pages whose time came", func() bool {
		types, _ := pp.heard()
		return len(types) == 4
	})
	types, pages = pp.heard()
	for i, want := range []struct {
		url string
		at  time.Time
	}{{"/events/concert", soon}, {"/festival/dance", later}} {
		got := pages[2+i]
		if types[2+i] != plugin.EventPageWithdrawn || got.Page.URL != want.url || !got.At.Equal(want.at) ||
			got.By != "" || got.Release != release || got.Page.Live || got.Page.Note == nil {
			t.Errorf("withdrawn at its time: %s %+v", types[2+i], got)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if types, _ := pp.heard(); len(types) != 4 {
		t.Fatalf("events after the pages went: %v", types[4:])
	}
}
