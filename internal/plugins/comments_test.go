package plugins

import (
	"context"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// A plugin that hears of the comments asks for the right "comments", for both of their events.
func TestThePluginOfCommentsAsksForTheirRight(t *testing.T) {
	for _, events := range [][]plugin.Subscription{
		{{Type: plugin.EventCommentPosted}},
		{{Type: plugin.EventCommentDecided}, {Type: plugin.EventCommentPosted}},
	} {
		manifest := plugin.Manifest{API: plugin.APIVersion, ID: "guard", Version: "1.0", Title: "Guard", Events: events}
		if got := manifest.Rights(); !reflect.DeepEqual(got, []plugin.Right{{Name: plugin.RightComments}}) {
			t.Errorf("%+v: %+v", events, got)
		}
	}
}

// commentGuard is a plugin that knows spam: it answers a new comment whose text says "pills" with the verdict spam,
// another with fits, a reply of the site with nothing, and keeps what it heard.
type commentGuard struct {
	mu    sync.Mutex
	heard []plugin.CommentEvent
	types []string
	ids   []string
}

func (g *commentGuard) got() ([]plugin.CommentEvent, []string, []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.heard), slices.Clone(g.types), slices.Clone(g.ids)
}

// commentHost is a host of the guard, which the configuration grants rights, with the verdicts it was given.
func commentHost(t *testing.T, guard *commentGuard, rights ...string) (*Host, func() []Verdict) {
	t.Helper()
	served := &plugin.Plugin{
		Log: quiet,
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "guard", Version: "1.0", Title: "Guard",
			Events: []plugin.Subscription{{Type: plugin.EventCommentPosted}, {Type: plugin.EventCommentDecided}},
		},
		OnComment: func(_ context.Context, event plugin.Event, data plugin.CommentEvent) (plugin.EventReply, error) {
			guard.mu.Lock()
			defer guard.mu.Unlock()
			guard.heard = append(guard.heard, data)
			guard.types = append(guard.types, event.Type)
			guard.ids = append(guard.ids, event.ID)
			switch {
			case event.Type != plugin.EventCommentPosted || data.Comment.Writer == plugin.WriterSite:
				return plugin.EventReply{}, nil
			case strings.Contains(data.Comment.Text, "pills"):
				return plugin.EventReply{Verdict: plugin.VerdictSpam, Why: "  Sells\n pills " + strings.Repeat("x", 600)}, nil
			}
			return plugin.EventReply{Verdict: plugin.VerdictFits}, nil
		},
	}
	server := httptest.NewServer(served.Handler(""))
	t.Cleanup(server.Close)
	host, err := New(map[string]config.Plugin{"guard": {URL: server.URL, Rights: rights}}, resource.NewMem(nil), quiet)
	if err != nil {
		t.Fatal(err)
	}
	host.retry = 10 * time.Millisecond
	var mu sync.Mutex
	var verdicts []Verdict
	host.OnVerdict = func(_ context.Context, verdict Verdict) {
		mu.Lock()
		defer mu.Unlock()
		verdicts = append(verdicts, verdict)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go host.Run(ctx)
	host.Ready(ctx, 5*time.Second)
	return host, func() []Verdict {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(verdicts)
	}
}

// The plugins a site uses hear of its new comments and of the decisions about them, without the addresses of their
// writers; the verdict a plugin answers a new comment with reaches the host, cut to its length, and a reply of the
// site gets none. A new comment is the same event however often it is told, each decision one of its own.
func TestThePluginsOfASiteHearOfItsComments(t *testing.T) {
	guard := &commentGuard{}
	host, verdicts := commentHost(t, guard, plugin.RightComments)
	ctx := context.Background()
	demo := &site.Site{Name: "demo", Plugins: site.Plugins{"guard": {"strict": "yes"}}}
	other := &site.Site{Name: "other"}
	at := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	spam := plugin.CommentEvent{URL: "/news/hello", Link: "https://demo.example/news/hello", Language: "en",
		Comment: plugin.VisitorComment{
			ID: "20261217T090000Z-0000000a", At: at, Name: "Cheap", Text: "Buy pills", Writer: plugin.WriterGuest,
			State: plugin.CommentWaiting,
		}}
	func() {
		guard.mu.Lock() // the plugin answers nothing yet: the event still waits when it is told again, and goes once
		defer guard.mu.Unlock()
		for range 2 {
			if told, err := host.TellComment(ctx, demo, "", plugin.EventCommentPosted, spam); told != 1 || err != nil {
				t.Fatalf("told %d: %v", told, err)
			}
		}
	}()
	if host.Unknown(demo) {
		t.Error("the plugin told its manifest")
	}
	if told, _ := host.TellComment(ctx, other, "", plugin.EventCommentPosted, spam); told != 0 {
		t.Errorf("a site that does not use the plugin: told %d", told)
	}
	reply := spam
	reply.Comment.ID, reply.Comment.Writer, reply.Comment.Text = "20261217T091000Z-0000000b", plugin.WriterSite, "pills!"
	decided := spam
	decided.Comment.State, decided.Comment.Reason = plugin.CommentRefused, plugin.ReasonSpam
	for _, event := range []struct {
		eventType string
		data      plugin.CommentEvent
	}{{plugin.EventCommentPosted, reply}, {plugin.EventCommentDecided, decided}, {plugin.EventCommentDecided, decided}} {
		if _, err := host.TellComment(ctx, demo, "", event.eventType, event.data); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "the comments", func() bool { heard, _, _ := guard.got(); return len(heard) == 4 })
	heard, types, ids := guard.got()
	if want := []string{
		plugin.EventCommentPosted, plugin.EventCommentPosted, plugin.EventCommentDecided, plugin.EventCommentDecided,
	}; !slices.Equal(types, want) {
		t.Errorf("the types: %v", types)
	}
	if ids[0] != "comment:demo:20261217T090000Z-0000000a" || ids[2] == ids[3] ||
		!strings.HasPrefix(ids[2], "comment-decided:demo:20261217T090000Z-0000000a:") {
		t.Errorf("the IDs: %v", ids)
	}
	if first := heard[0]; first.Site.Name != "demo" || first.Site.Settings["strict"] != "yes" ||
		first.Comment.Text != "Buy pills" || first.Link != "https://demo.example/news/hello" {
		t.Errorf("the new comment: %+v", first)
	}
	eventually(t, "the verdict", func() bool { return len(verdicts()) == 1 })
	time.Sleep(100 * time.Millisecond) // a verdict on the reply of the site would have come meanwhile
	if got := verdicts(); len(got) != 1 || got[0].Plugin != "guard" || got[0].Site != "demo" ||
		got[0].Page != "/news/hello" || got[0].Comment != "20261217T090000Z-0000000a" ||
		got[0].Verdict != plugin.VerdictSpam || !strings.HasPrefix(got[0].Why, "Sells pills xxx") ||
		len(got[0].Why) != plugin.MaxVerdictWhy-len("  Sells\n pills ")+len("Sells pills ") {
		t.Errorf("the verdicts: %+v", got)
	}
}

// Without the right the plugin hears of no comment: it is not told.
func TestAPluginHearsOfCommentsOnlyWithTheirRight(t *testing.T) {
	guard := &commentGuard{}
	host, _ := commentHost(t, guard)
	demo := &site.Site{Name: "demo", Plugins: site.Plugins{"guard": nil}}
	if told, err := host.TellComment(context.Background(), demo, "", plugin.EventCommentPosted,
		plugin.CommentEvent{URL: "/a", Comment: plugin.VisitorComment{ID: "20261217T090000Z-0000000a"}}); told != 0 ||
		err != nil {
		t.Errorf("told %d: %v", told, err)
	}
	time.Sleep(100 * time.Millisecond)
	if heard, _, _ := guard.got(); len(heard) != 0 {
		t.Errorf("heard: %+v", heard)
	}
}
