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
	"strings"
	"sync"
	"testing"

	"github.com/camus-cms/camus/plugin"
)

// boardPlugin is a plugin with views: a board for everybody who works in a site, with a card, and rules for the
// administrators. The board lists two pages and offers two buttons; it fails while fail is set. asked are the requests
// of its views.
type boardPlugin struct {
	mu    sync.Mutex
	asked []plugin.ViewRequest
	fail  bool
}

func (b *boardPlugin) last() plugin.ViewRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.asked[len(b.asked)-1]
}

func (b *boardPlugin) serve(t *testing.T) string {
	t.Helper()
	answer := func(_ context.Context, req plugin.ViewRequest) (plugin.ViewResult, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.asked = append(b.asked, req)
		if b.fail {
			return plugin.ViewResult{}, errors.New("the board is down")
		}
		return plugin.ViewResult{Count: 2, Blocks: []plugin.Block{
			{Kind: plugin.BlockText, Text: fmt.Sprintf("%s %s %s", req.Language, req.User.ID, req.Params["part"])},
			{Kind: plugin.BlockList, Items: []plugin.Item{
				{Text: "Article A", Link: &plugin.Target{Page: "/news/a"}},
				{Text: "Gone", Link: &plugin.Target{Page: "/news/gone"}},
			}},
			{Kind: plugin.BlockButtons, Buttons: []plugin.Button{
				{Action: "release", Params: map[string]string{"key": "a"}}, {Action: "reset"},
			}},
		}}, nil
	}
	served := &plugin.Plugin{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "board", Version: "1.0.0", Title: "Board",
			Views: []plugin.View{
				{Name: "board", Label: "Board", Card: true},
				{Name: "rules", Label: "Rules", Role: plugin.RoleAdmin},
			},
			Actions: []plugin.Action{
				{ID: "release", Context: plugin.ContextView, Label: "Release", Role: plugin.RoleEditor,
					Params: []plugin.Field{{Name: "key", Label: "Key", Required: true}}},
				{ID: "reset", Context: plugin.ContextSite, Label: "Reset", Role: plugin.RoleAdmin},
			},
		},
		Views: map[string]func(context.Context, plugin.ViewRequest) (plugin.ViewResult, error){
			"board": answer, "rules": answer,
		},
		Actions: map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
			"release": func(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
				return plugin.ActionResult{Message: "released " + req.Params["key"]}, nil
			},
		},
	}
	server := httptest.NewServer(served.Handler(""))
	t.Cleanup(server.Close)
	return server.URL
}

// The views of a plugin open for whom they name, for a site that uses it: the plugin hears who asks, in the language
// of their UI, with the parameters of the address; the answer holds the links to the pages they may see, by their
// resource paths, and the buttons of the actions they may start, which they start as any other. A card is asked for
// as such, of a view that has one; what the plugin says when it fails reaches them.
func TestThePluginShowsItsViews(t *testing.T) {
	board := &boardPlugin{}
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nplugins: {board: {}}\n")
	env.configure(fmt.Sprintf("plugins: {board: {url: %q, rights: [views, actions]}}\nplugin_data: {dir: %s}\n",
		board.serve(t), t.TempDir()))
	ed := env.handler("editorial")
	german := func(r *http.Request) { r.Header.Set("Accept-Language", "de") }

	w := do(ed, "GET", "/_camus/api/plugins", asBen)
	if !strings.Contains(w.Body.String(), `"views":[{"name":"board","label":"Board","card":true}`) {
		t.Fatalf("the views of the plugin: %d %s", w.Code, w.Body)
	}

	w = do(ed, "GET", "/_camus/api/sites/demo/plugins/board/views/board?part=2&part=3", asBen, german)
	if w.Code != http.StatusOK {
		t.Fatalf("the board: %d %s", w.Code, w.Body)
	}
	asked := board.last()
	if asked.Language != "de" || asked.User.ID != "ben" || asked.Params["part"] != "2" || asked.Card ||
		asked.Site.Name != "demo" {
		t.Errorf("the plugin was asked %+v", asked)
	}
	var shown plugin.ViewResult
	if err := json.Unmarshal(w.Body.Bytes(), &shown); err != nil {
		t.Fatal(err)
	}
	list := shown.Blocks[1].Items
	if len(shown.Blocks) != 3 || shown.Blocks[0].Text != "de ben 2" || list[0].Link == nil ||
		list[0].Link.Page != "/sites/demo/news/a.yaml" || list[1].Link != nil {
		t.Errorf("the board: %s", w.Body)
	}
	if buttons := shown.Blocks[2].Buttons; len(buttons) != 1 || buttons[0].Action != "release" {
		t.Errorf("an editor sees the buttons %+v", buttons)
	}
	w = do(ed, "GET", "/_camus/api/sites/demo/plugins/board/views/board", asAdmin)
	if !strings.Contains(w.Body.String(), `"action":"reset"`) || board.last().Language != "en" {
		t.Errorf("an administrator sees: %d %s, asked in %q", w.Code, w.Body, board.last().Language)
	}
	// the button of the view starts its action
	w = do(ed, "POST", "/_camus/api/sites/demo/plugins/board/actions/release", `{"params":{"key":"a"}}`, asBen)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "released a") {
		t.Errorf("the action of the view: %d %s", w.Code, w.Body)
	}

	w = do(ed, "GET", "/_camus/api/sites/demo/plugins/board/views/board/card", asBen)
	if w.Code != http.StatusOK || !board.last().Card || !strings.Contains(w.Body.String(), `"count":2`) {
		t.Errorf("the card: %d %s", w.Code, w.Body)
	}

	for _, refused := range []struct {
		target string
		as     func(*http.Request)
		code   int
	}{
		{"/_camus/api/sites/demo/plugins/board/views/rules", asBen, http.StatusForbidden},
		{"/_camus/api/sites/demo/plugins/board/views/rules/card", asAdmin, http.StatusNotFound},
		{"/_camus/api/sites/demo/plugins/board/views/missing", asBen, http.StatusNotFound},
		{"/_camus/api/sites/blog/plugins/board/views/board", asEditor, http.StatusNotFound},
		{"/_camus/api/sites/demo/plugins/other/views/board", asEditor, http.StatusNotFound},
	} {
		if w := do(ed, "GET", refused.target, refused.as); w.Code != refused.code {
			t.Errorf("%s: %d %s", refused.target, w.Code, w.Body)
		}
	}
	if w := do(ed, "GET", "/_camus/api/sites/demo/plugins/board/views/rules", asAdmin); w.Code != http.StatusOK {
		t.Errorf("the rules for an administrator: %d %s", w.Code, w.Body)
	}

	board.mu.Lock()
	board.fail = true
	board.mu.Unlock()
	w = do(ed, "GET", "/_camus/api/sites/demo/plugins/board/views/board", asBen)
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "the board is down") {
		t.Errorf("a view that failed: %d %s", w.Code, w.Body)
	}
}
