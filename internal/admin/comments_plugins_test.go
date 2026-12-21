package admin

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/plugins"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/visitor"
	"github.com/camus-cms/camus/plugin"
)

// spamGuard is a plugin of comments that takes a comment whose text says "pills" for spam, and keeps what it heard: the
// types of the events, the states and the deciders of their comments. Until it is up, it tells no manifest.
type spamGuard struct {
	up    atomic.Bool
	mu    sync.Mutex
	heard []string
}

func (g *spamGuard) events() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.heard)
}

// guardHost serves the guard as the plugin "guard" of the API, with the right comments.
func guardHost(t *testing.T, api *API, guard *spamGuard) *plugins.Host {
	t.Helper()
	served := &plugin.Plugin{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "guard", Version: "1.0", Title: "Guard",
			Events: []plugin.Subscription{{Type: plugin.EventCommentPosted}, {Type: plugin.EventCommentDecided}},
		},
		OnComment: func(_ context.Context, event plugin.Event, data plugin.CommentEvent) (plugin.EventReply, error) {
			guard.mu.Lock()
			defer guard.mu.Unlock()
			guard.heard = append(guard.heard, strings.TrimPrefix(event.Type, "camus.comment.")+" "+
				data.Comment.Text+" "+data.Comment.State+" "+data.Comment.DecidedBy)
			if event.Type == plugin.EventCommentPosted && strings.Contains(data.Comment.Text, "pills") {
				return plugin.EventReply{Verdict: plugin.VerdictSpam, Why: "Sells pills"}, nil
			}
			return plugin.EventReply{}, nil
		},
	}
	handler := served.Handler("")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !guard.up.Load() {
			http.Error(w, "starting", http.StatusServiceUnavailable)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	host, err := plugins.New(map[string]config.Plugin{"guard": {URL: server.URL, Rights: []string{"comments"}}},
		resource.NewMem(nil), api.Log)
	if err != nil {
		t.Fatal(err)
	}
	host.OnVerdict = api.CommentVerdict
	api.Plugins = host
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go host.Run(ctx)
	return host
}

// The plugins a site uses hear of its new comments with the people who moderate, and of the decisions about them: a
// plugin that takes a comment for spam refuses it, and the plugins hear of that too. A new comment waits for a plugin
// of its site that has not told its manifest yet, and the e-mail with it, a while at most.
func TestAPluginOfTheSiteRefusesSpam(t *testing.T) {
	api, store, sent := commentsAPIOf(t, commentsSite+"plugins: {guard: {}}\n")
	guard := &spamGuard{}
	host := guardHost(t, api, guard)
	ctx := context.Background()
	spam := addComment(t, store, "/news/hello", "1", visitor.CommentWaiting, "Buy pills")
	spam.At = time.Now().UTC()
	if err := store.PutComment(ctx, "demo", spam); err != nil {
		t.Fatal(err)
	}

	api.TellOfComments(ctx)
	time.Sleep(100 * time.Millisecond)
	if len(sent.all()) != 0 || len(guard.events()) != 0 {
		t.Fatalf("a new comment does not wait for the plugin: %+v %v", sent.all(), guard.events())
	}

	guard.up.Store(true)
	host.Ready(ctx, 5*time.Second)
	api.TellOfComments(ctx)
	waitForMails(t, sent, 3)
	want := []string{"posted Buy pills waiting ", "decided Buy pills refused plugin:guard"}
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Equal(guard.events(), want) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := guard.events(); !slices.Equal(got, want) {
		t.Fatalf("the plugin heard %q", got)
	}
	refused, err := store.Comment(ctx, "demo", "/news/hello", spam.ID)
	if err != nil || refused.State != visitor.CommentRefused || refused.Reason != visitor.ReasonSpam ||
		len(refused.Verdicts) != 1 || refused.Verdicts[0].Why != "Sells pills" {
		t.Fatalf("the comment: %+v %v", refused, err)
	}

	// a person decides, and the plugins hear of it; the same comment is not told again
	request := httptest.NewRequest("PATCH", "/_camus/api/sites/demo/comments/"+spam.ID,
		strings.NewReader(`{"page": "/news/hello", "state": "shown"}`))
	request.Header.Set("X-User", "anna")
	request.Header.Set("X-Groups", "moderator")
	api.Policy.GroupsHeader = "X-Groups"
	mux := http.NewServeMux()
	api.Register(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, request)
	if w.Code != http.StatusOK {
		t.Fatalf("approving: %d %s", w.Code, w.Body)
	}
	api.TellOfComments(ctx)
	want = append(want, "decided Buy pills shown anna")
	deadline = time.Now().Add(5 * time.Second)
	for !slices.Equal(guard.events(), want) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := guard.events(); !slices.Equal(got, want) {
		t.Errorf("the plugin heard %q", got)
	}
}
