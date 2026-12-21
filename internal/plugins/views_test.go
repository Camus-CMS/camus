package plugins

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The views of a manifest ask for the right "views", with the roles they are for (who works in the site where they
// name none); an action of the views alone asks for the right "actions", as any other.
func TestThePluginOfViewsAsksForTheirRight(t *testing.T) {
	manifest := plugin.Manifest{
		API: plugin.APIVersion, ID: "guard", Version: "1.0", Title: "Guard",
		Views:   []plugin.View{{Name: "spam", Label: "Spam"}, {Name: "rules", Label: "Rules", Role: plugin.RoleAdmin}},
		Actions: []plugin.Action{{ID: "release", Context: plugin.ContextView, Label: "Release"}},
	}
	want := []plugin.Right{
		{Name: plugin.RightActions, Scope: []string{plugin.RolePublisher}},
		{Name: plugin.RightViews, Scope: []string{plugin.RoleAdmin, plugin.RoleEditor}},
	}
	if got := manifest.Rights(); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	if err := checkManifest(&manifest); err != nil {
		t.Errorf("a good manifest: %v", err)
	}
	for name, views := range map[string][]plugin.View{
		"no name":     {{Label: "Spam"}},
		"a bad name":  {{Name: "Spam", Label: "Spam"}},
		"twice":       {{Name: "spam", Label: "Spam"}, {Name: "spam", Label: "Spam again"}},
		"no label":    {{Name: "spam"}},
		"an odd role": {{Name: "spam", Label: "Spam", Role: "owner"}},
		"too many":    manyViews(plugin.MaxViews + 1),
		"a long name": {{Name: strings.Repeat("s", 65), Label: "Spam"}},
	} {
		bad := manifest
		bad.Views = views
		if checkManifest(&bad) == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// manyViews are n views, each fine by itself.
func manyViews(n int) []plugin.View {
	out := make([]plugin.View, n)
	for i := range out {
		out[i] = plugin.View{Name: fmt.Sprintf("view-%d", i), Label: "A view"}
	}
	return out
}

// viewPlugin is a plugin with views, which answers each with what the test sets and keeps what it was asked.
type viewPlugin struct {
	mu     sync.Mutex
	answer plugin.ViewResult
	fail   error
	asked  []plugin.ViewRequest
}

func (v *viewPlugin) set(answer plugin.ViewResult, fail error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.answer, v.fail = answer, fail
}

func (v *viewPlugin) last() plugin.ViewRequest {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.asked[len(v.asked)-1]
}

// viewHost is a host of the plugin, which the configuration grants rights.
func viewHost(t *testing.T, views *viewPlugin, rights ...string) *Plugin {
	t.Helper()
	answer := func(_ context.Context, req plugin.ViewRequest) (plugin.ViewResult, error) {
		views.mu.Lock()
		defer views.mu.Unlock()
		views.asked = append(views.asked, req)
		return views.answer, views.fail
	}
	served := &plugin.Plugin{
		Log: quiet,
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "guard", Version: "1.0", Title: "Guard",
			Views: []plugin.View{
				{Name: "spam", Label: "Spam caught", Card: true},
				{Name: "rules", Label: "Rules", Role: plugin.RoleAdmin},
			},
			Actions: []plugin.Action{
				{ID: "release", Context: plugin.ContextView, Label: "Release", Role: plugin.RoleEditor,
					Params: []plugin.Field{{Name: "key", Label: "Key", Required: true}}},
				{ID: "purge", Context: plugin.ContextSite, Label: "Purge", Role: plugin.RoleAdmin},
				{ID: "recheck", Context: plugin.ContextPage, Label: "Check again"},
			},
		},
		Views: map[string]func(context.Context, plugin.ViewRequest) (plugin.ViewResult, error){
			"spam": answer, "rules": answer,
		},
	}
	server := httptest.NewServer(served.Handler(""))
	t.Cleanup(server.Close)
	host, err := New(map[string]config.Plugin{"guard": {URL: server.URL, Rights: rights}}, resource.NewMem(nil), quiet)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go host.Run(ctx)
	host.Ready(ctx, 5*time.Second)
	return host.Plugin("guard")
}

// editorViewer is who works in the site and is no administrator: they may open the views for everybody and start the
// actions for them, and see the page /news/hello alone.
var editorViewer = Viewer{
	MayView: func(view plugin.View) bool { return view.Role == "" || view.Role == plugin.RoleEditor },
	MayRun:  func(action plugin.Action) bool { return action.Role == plugin.RoleEditor },
	Page: func(address string) (string, bool) {
		if address == "/news/hello" {
			return "/sites/demo/news/hello.yaml", true
		}
		return "", false
	},
}

// A view shows what the plugin answers as far as it can be drawn and the viewer may follow it: blocks of the kinds
// Camus knows, within their limits, links to the views they may open, to the pages of the site they may see (by their
// resource paths) and out with https or http, and the buttons and forms of the actions they may start, with the values
// of their fields alone. The plugin hears who asks, in which language, with which parameters, for the site with its
// settings.
func TestAViewShowsWhatCanBeDrawn(t *testing.T) {
	views := &viewPlugin{}
	guard := viewHost(t, views, plugin.RightViews, plugin.RightActions)
	if _, ok := guard.View("rules"); !ok {
		t.Fatal("the view for the administrators is granted with the right")
	}
	release := plugin.Button{Action: "release", Params: map[string]string{"key": "c1", "other": "x"}}
	views.set(plugin.ViewResult{Count: 3, Alert: true, Blocks: []plugin.Block{
		{Kind: "chart", Text: "a kind Camus does not know"},
		{Kind: plugin.BlockHeading, Text: "  Caught\n today  "},
		{Kind: plugin.BlockHeading},
		{Kind: plugin.BlockNotice, Text: "Three wait.", Tone: "purple"},
		{Kind: plugin.BlockFigures, Figures: []plugin.Figure{{Label: "Caught", Value: "3"}, {Label: "Without a value"}}},
		{Kind: plugin.BlockList, Items: []plugin.Item{
			{Text: "On the page", Link: &plugin.Target{Page: "/news/hello"}, Chip: "spam", Buttons: []plugin.Button{release}},
			{Text: "A page they do not see", Link: &plugin.Target{Page: "/secret"}},
			{Text: "Elsewhere", Link: &plugin.Target{Page: "//evil.example/x"}},
			{Text: "A script", Link: &plugin.Target{URL: "javascript:alert(1)"}},
			{Text: "With a password", Link: &plugin.Target{URL: "https://user:secret@example.org/"}},
			{Text: "Two places", Link: &plugin.Target{URL: "https://example.org/", View: "spam"}},
			{Text: "The rules", Link: &plugin.Target{View: "rules"}},
			{Text: "", Detail: "no text: left out"},
		}},
		{Kind: plugin.BlockTable, Columns: []string{"Name", "Text"}, Rows: []plugin.Row{
			{Cells: []plugin.Cell{{Text: "Cheap"}}, Buttons: []plugin.Button{
				release, {Action: "purge"}, {Action: "recheck"}, {Action: "missing"},
			}},
			{Cells: []plugin.Cell{{Text: "Ada"}, {Text: "Hello"}, {Text: "one cell too many"}}},
		}},
		{Kind: plugin.BlockTable, Rows: []plugin.Row{{Cells: []plugin.Cell{{Text: "no columns: no table"}}}}},
		{Kind: plugin.BlockLinks, Links: []plugin.Link{
			{Text: "Older", Target: plugin.Target{View: "spam", Params: map[string]string{"part": "2", "bad name": "x"}}},
			{Text: "The service", Target: plugin.Target{URL: "https://guard.example/dashboard"}},
			{Text: "Nowhere", Target: plugin.Target{View: "missing"}},
		}},
		{Kind: plugin.BlockButtons, Buttons: []plugin.Button{{Action: "purge"}}},
		{Kind: plugin.BlockForm, Action: "release", Values: map[string]string{"key": "c2", "other": "x"}},
		{Kind: plugin.BlockForm, Action: "purge"},
	}}, nil)
	ctx := context.Background()
	demo := &site.Site{Name: "demo", Plugins: site.Plugins{"guard": {"strict": "yes"}}}
	req := plugin.ViewRequest{
		View: "spam", Site: SiteOf(demo, map[string]string{"strict": "yes"}),
		User: plugin.User{ID: "anna", Name: "Anna"}, Language: "de", Params: map[string]string{"part": "1"},
	}
	got, err := guard.Show(ctx, req, editorViewer)
	if err != nil {
		t.Fatal(err)
	}
	asked := views.last()
	if asked.View != "spam" || asked.User.ID != "anna" || asked.Language != "de" || asked.Params["part"] != "1" ||
		asked.Card || asked.Site.Name != "demo" || asked.Site.Settings["strict"] != "yes" {
		t.Errorf("the plugin was asked %+v", asked)
	}
	kept := plugin.Button{Action: "release", Params: map[string]string{"key": "c1"}}
	want := plugin.ViewResult{Count: 3, Alert: true, Blocks: []plugin.Block{
		{Kind: plugin.BlockHeading, Text: "Caught today"},
		{Kind: plugin.BlockNotice, Text: "Three wait.", Tone: plugin.ToneInfo},
		{Kind: plugin.BlockFigures, Figures: []plugin.Figure{{Label: "Caught", Value: "3"}}},
		{Kind: plugin.BlockList, Items: []plugin.Item{
			{Text: "On the page", Link: &plugin.Target{Page: "/sites/demo/news/hello.yaml"}, Chip: "spam",
				Buttons: []plugin.Button{kept}},
			{Text: "A page they do not see"}, {Text: "Elsewhere"}, {Text: "A script"}, {Text: "With a password"},
			{Text: "Two places"}, {Text: "The rules"},
		}},
		{Kind: plugin.BlockTable, Columns: []string{"Name", "Text"}, Rows: []plugin.Row{
			{Cells: []plugin.Cell{{Text: "Cheap"}, {}}, Buttons: []plugin.Button{kept}},
			{Cells: []plugin.Cell{{Text: "Ada"}, {Text: "Hello"}}},
		}},
		{Kind: plugin.BlockLinks, Links: []plugin.Link{
			{Text: "Older", Target: plugin.Target{View: "spam", Params: map[string]string{"part": "2"}}},
			{Text: "The service", Target: plugin.Target{URL: "https://guard.example/dashboard"}},
		}},
		{Kind: plugin.BlockForm, Action: "release", Values: map[string]string{"key": "c2"}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("shown\n%+v\nwant\n%+v", got, want)
	}

	// a card: fewer blocks, short lists, no forms
	lines := make([]plugin.Item, 9)
	for i := range lines {
		lines[i] = plugin.Item{Text: "Comment " + string(rune('a'+i))}
	}
	answer := plugin.ViewResult{Blocks: []plugin.Block{
		{Kind: plugin.BlockForm, Action: "release"},
		{Kind: plugin.BlockList, Items: lines},
	}}
	for range plugin.MaxCardBlocks + 2 {
		answer.Blocks = append(answer.Blocks, plugin.Block{Kind: plugin.BlockText, Text: "More"})
	}
	views.set(answer, nil)
	req.Card = true
	card, err := guard.Show(ctx, req, editorViewer)
	if err != nil {
		t.Fatal(err)
	}
	if !views.last().Card || len(card.Blocks) != plugin.MaxCardBlocks || card.Blocks[0].Kind != plugin.BlockList ||
		len(card.Blocks[0].Items) != plugin.MaxCardLines {
		t.Errorf("the card: %+v", card)
	}

	// long texts are cut, with an ellipsis
	views.set(plugin.ViewResult{Blocks: []plugin.Block{
		{Kind: plugin.BlockText, Text: strings.Repeat("ä", plugin.MaxText+10)},
		{Kind: plugin.BlockHeading, Text: strings.Repeat("ö", plugin.MaxShortText+10)},
	}}, nil)
	req.Card = false
	cut, err := guard.Show(ctx, req, editorViewer)
	if err != nil {
		t.Fatal(err)
	}
	if text := []rune(cut.Blocks[0].Text); len(text) != plugin.MaxText || text[len(text)-1] != '…' {
		t.Errorf("a long text: %d characters", len(text))
	}
	if heading := []rune(cut.Blocks[1].Text); len(heading) != plugin.MaxShortText {
		t.Errorf("a long heading: %d characters", len(heading))
	}

	// what the plugin says when it fails reaches who asked
	views.set(plugin.ViewResult{}, errors.New("the service of the guard is down"))
	if _, err := guard.Show(ctx, req, editorViewer); err == nil ||
		!strings.Contains(err.Error(), "the service of the guard is down") {
		t.Errorf("a view that failed: %v", err)
	}
}

// A view is shown with its right alone, and only to the roles the right covers: without it, or for another role, the
// plugin has no such view.
func TestAViewNeedsItsRight(t *testing.T) {
	guard := viewHost(t, &viewPlugin{}, plugin.RightActions)
	if _, ok := guard.View("spam"); ok {
		t.Error("a view without the right")
	}
	granted := viewHost(t, &viewPlugin{}, plugin.RightViews)
	shown, _ := granted.Manifest()
	limited := restrict(shown, []plugin.Right{{Name: plugin.RightViews, Scope: []string{plugin.RoleEditor}}})
	if len(limited.Views) != 1 || limited.Views[0].Name != "spam" {
		t.Errorf("the views for the editors alone: %+v", limited.Views)
	}
}
