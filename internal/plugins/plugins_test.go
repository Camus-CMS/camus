package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/sandbox"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The test binary is a plugin itself when the server starts it with CAMUS_TEST_EXEC_PLUGIN: it writes every event it
// gets to the file that variable names, and asks for the hosts PROBE_NETWORK names, apart by commas.
func TestMain(m *testing.M) {
	if out := os.Getenv("CAMUS_TEST_EXEC_PLUGIN"); out != "" {
		var network []string
		if hosts := os.Getenv("PROBE_NETWORK"); hosts != "" {
			network = strings.Split(hosts, ",")
		}
		plugin.Serve(&plugin.Plugin{
			Manifest: plugin.Manifest{
				API: plugin.APIVersion, ID: "probe", Version: "0.1", Title: "Probe",
				Events: []plugin.Subscription{{Type: plugin.EventReleaseLive}},
				Actions: []plugin.Action{
					{ID: "hello", Context: plugin.ContextSite, Label: "Hello"},
					{ID: "read", Context: plugin.ContextSite, Label: "Read"},
					{ID: "fetch", Context: plugin.ContextSite, Label: "Fetch"},
					{ID: "dial", Context: plugin.ContextSite, Label: "Dial"},
				},
				Network: network,
			},
			OnEvent: func(_ context.Context, event plugin.Event) error {
				f, err := os.OpenFile(out, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
				if err != nil {
					return err
				}
				defer func() { _ = f.Close() }()
				_, err = f.WriteString(event.ID + "\n")
				return err
			},
			Actions: map[string]func(context.Context, plugin.ActionRequest) (plugin.ActionResult, error){
				"hello": func(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
					return plugin.ActionResult{Message: "hello " + req.User.ID + " from " + os.Getenv("PROBE_GREETING")}, nil
				},
				// read tells whether the program can read the file at path: "read", or the error
				"read": func(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
					if _, err := os.ReadFile(req.Params["path"]); err != nil {
						return plugin.ActionResult{Message: err.Error()}, nil
					}
					return plugin.ActionResult{Message: "read"}, nil
				},
				// fetch fetches the address url as a plugin does, through the proxy of the environment: the status
				// and the body, or the error
				"fetch": func(ctx context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
					request, err := http.NewRequestWithContext(ctx, http.MethodGet, req.Params["url"], nil)
					if err != nil {
						return plugin.ActionResult{}, err
					}
					resp, err := http.DefaultClient.Do(request)
					if err != nil {
						return plugin.ActionResult{Message: err.Error()}, nil
					}
					defer func() { _ = resp.Body.Close() }()
					body, _ := io.ReadAll(resp.Body)
					return plugin.ActionResult{Message: fmt.Sprintf("%d %s", resp.StatusCode, body)}, nil
				},
				// dial connects to the host:port address, round the proxy: "connected", or the error
				"dial": func(_ context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
					conn, err := net.DialTimeout("tcp", req.Params["address"], 2*time.Second)
					if err != nil {
						return plugin.ActionResult{Message: err.Error()}, nil
					}
					_ = conn.Close()
					return plugin.ActionResult{Message: "connected"}, nil
				},
			},
		})
		os.Exit(0)
	}
	os.Exit(m.Run())
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// lockedBuffer keeps what a log writes from several goroutines.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for: %s", what)
}

// In its sandbox a program reaches the network through the proxy of its plugin alone: the hosts of the configuration
// at any address, those granted it on the internet alone, and no other; round the proxy it reaches nothing where the
// system holds the ports or the network. Without a sandbox it reaches what the server reaches.
func TestAPluginReachesTheNetworkThroughItsProxy(t *testing.T) {
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	answer := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, name)
		}))
	}
	configured, granted, other := answer("configured"), answer("granted"), answer("other")
	defer configured.Close()
	defer granted.Close()
	defer other.Close()
	var logged lockedBuffer
	host, err := New(map[string]config.Plugin{"probe": {
		Exec: program, Rights: plugin.RightNames,
		Env: map[string]string{
			"CAMUS_TEST_EXEC_PLUGIN": filepath.Join(t.TempDir(), "events"),
			"PROBE_NETWORK":          plugin.HostOf(granted.URL),
			"HTTP_PROXY":             "http://proxy.invalid:3128", // the proxy of Camus takes its place in a sandbox
		},
		Sandbox: config.PluginSandbox{Network: []string{plugin.HostOf(configured.URL)}},
	}}, resource.NewMem(nil), slog.New(slog.NewTextHandler(&logged, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	running.Go(func() { host.Run(ctx) })
	defer func() {
		cancel()
		running.Wait()
	}()
	host.Ready(ctx, 10*time.Second)
	probe := host.Plugin("probe")
	if manifest, ok := probe.Manifest(); !ok || !slices.Equal(manifest.Network, []string{plugin.HostOf(granted.URL)}) {
		t.Fatalf("manifest: %+v %v (%s)", manifest, ok, probe.Status().Error)
	}
	act := func(action, key, value string) string {
		t.Helper()
		result, err := probe.Act(ctx, plugin.ActionRequest{Action: action, Params: map[string]string{key: value}})
		if err != nil {
			t.Fatalf("%s %s: %v", action, value, err)
		}
		return result.Message
	}
	state := probe.Sandbox()
	if !slices.Contains(state.Holds, sandbox.HoldFiles) {
		// no sandbox, no proxy: the program reaches what the server reaches, round the proxy of the configuration
		for _, server := range []*httptest.Server{configured, granted, other} {
			if got := act("fetch", "url", server.URL); !strings.HasPrefix(got, "200 ") && !strings.Contains(got,
				"proxy.invalid") {
				t.Errorf("without a sandbox, %s: %s", server.URL, got)
			}
		}
		t.Skipf("this system holds no sandbox (%s)", state.Reason)
	}
	if got := act("fetch", "url", configured.URL+"/x"); got != "200 configured" {
		t.Errorf("a host of the configuration: %s", got)
	}
	if got := act("fetch", "url", granted.URL); !strings.HasPrefix(got, "403 ") ||
		!strings.Contains(got, "no host on the internet") {
		t.Errorf("a granted host at a private address: %s", got)
	}
	if got := act("fetch", "url", other.URL); !strings.HasPrefix(got, "403 ") ||
		!strings.Contains(got, "no right of the plugin names it") {
		t.Errorf("a host neither granted nor configured: %s", got)
	}
	if !strings.Contains(logged.String(), "the plugin may not reach a host") {
		t.Errorf("the log does not say what the proxy refused:\n%s", logged.String())
	}
	round := act("dial", "address", strings.TrimPrefix(other.URL, "http://"))
	if held := slices.Contains(state.Holds, sandbox.HoldPorts) || slices.Contains(state.Holds, sandbox.HoldNetwork); held &&
		round == "connected" || !held && round != "connected" {
		t.Errorf("round the proxy (the sandbox holds %v): %s", state.Holds, round)
	}
}

// The server starts the program itself, gives it its socket, its token and its environment, hands it events and
// actions, and starts it again when it ends. Where the system can, the program runs in its sandbox: it writes where
// the configuration lets it, and reads no file of the server.
func TestExecPlugin(t *testing.T) {
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	written := t.TempDir()
	out := written + "/events"
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("of the server"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROBE_SECRET", "kept")
	var logged lockedBuffer
	host, err := New(map[string]config.Plugin{"probe": {
		Exec: program, Rights: plugin.RightNames,
		Env:     map[string]string{"CAMUS_TEST_EXEC_PLUGIN": out, "PROBE_GREETING": "the program"},
		Sandbox: config.PluginSandbox{Write: []string{written}},
	}}, resource.NewMem(nil), slog.New(slog.NewTextHandler(&logged, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	running.Go(func() { host.Run(ctx) })
	defer func() {
		cancel()
		running.Wait()
	}()
	host.Ready(ctx, 10*time.Second)
	probe := host.Plugin("probe")
	manifest, ok := probe.Manifest()
	if !ok || manifest.ID != "probe" || !probe.Wants(plugin.EventReleaseLive) {
		t.Fatalf("manifest: %+v %v (%s)", manifest, ok, probe.Status().Error)
	}
	result, err := probe.Act(ctx, plugin.ActionRequest{Action: "hello", User: plugin.User{ID: "ada"}})
	if err != nil || result.Message != "hello ada from the program" {
		t.Fatalf("hello: %+v %v", result, err)
	}
	probe.Add(ctx, plugin.Event{SpecVersion: "1.0", ID: "e1", Type: plugin.EventReleaseLive}, time.Time{})
	eventually(t, "the event in the program", func() bool {
		data, _ := os.ReadFile(out)
		return string(data) == "e1\n"
	})
	// a program that is starting is no plugin that does not answer
	if strings.Contains(logged.String(), "does not answer") {
		t.Errorf("the start says the plugin does not answer:\n%s", logged.String())
	}
	// in its sandbox it reads no file of the server; without, it does
	read, err := probe.Act(ctx, plugin.ActionRequest{Action: "read", Params: map[string]string{"path": secret}})
	held := slices.Contains(probe.Sandbox().Holds, sandbox.HoldFiles)
	if err != nil || held && read.Message == "read" || !held && read.Message != "read" {
		t.Errorf("reading a file of the server (sandbox %+v): %+v %v", probe.Sandbox(), read, err)
	}
	// the program sees nothing of the server's environment it was not given
	if slices.ContainsFunc(probe.proc.env, func(e string) bool { return strings.HasPrefix(e, "PROBE_SECRET=") }) {
		t.Fatal("the program sees PROBE_SECRET")
	}

	// killed, it is started again
	first := probe.proc.pid.Load()
	if err := syscall.Kill(int(first), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the program started again", func() bool {
		now := probe.proc.pid.Load()
		return now != 0 && now != first && probe.client.health(ctx) == nil
	})
}

// A plugin written with the package plugin ends by itself before the server kills it: it waits for the requests
// under way for less time than the server gives it between SIGTERM and SIGKILL.
func TestAPluginEndsBeforeTheServerKillsIt(t *testing.T) {
	if plugin.ShutdownGrace >= killAfter {
		t.Errorf("plugin.ServeContext waits %s for its requests, the server kills it after %s", plugin.ShutdownGrace,
			killAfter)
	}
}

// The events of a release wait for the live servers; once every one serves it, they go at once, and the files say so.
func TestEventsGoOnceTheLiveServersServeTheRelease(t *testing.T) {
	ctx := context.Background()
	store := resource.NewMem(nil)
	outbox := newQueue(store, "cdn", quiet)
	later := time.Now().Add(time.Hour)
	outbox.add(ctx, plugin.Event{ID: "r2@20261105T100000.000Z"}, later)
	outbox.add(ctx, plugin.Event{ID: "r2@20261105T100000.000Z:demo:/jobs/a"}, later)
	outbox.add(ctx, plugin.Event{ID: "r3@20261105T100100.000Z"}, later)
	waiting, _ := outbox.entries()
	held := waiting[0]
	select { // what the events added said
	case <-outbox.wake:
	default:
	}
	outbox.due(ctx, "r2")
	waiting, _ = outbox.entries()
	if !waiting[0].NotBefore.Before(later) || !waiting[1].NotBefore.Before(later) || !waiting[2].NotBefore.Equal(
		later.UTC()) || held.NotBefore.Before(later) {
		t.Fatalf("waiting: %+v", waiting)
	}
	select {
	case <-outbox.wake:
	default:
		t.Fatal("the delivery is not woken")
	}
	again := newQueue(store, "cdn", quiet) // after a restart
	if err := again.load(ctx); err != nil {
		t.Fatal(err)
	}
	if kept, _ := again.entries(); len(kept) != 3 || !kept[0].NotBefore.Before(later) {
		t.Fatalf("kept: %+v", kept)
	}

	// An event of r2 that comes after they answered (its round asked just before) goes at once too; one of r3 waits.
	outbox.add(ctx, plugin.Event{ID: "r2@20261105T100000.000Z:demo:/jobs/b"}, later)
	outbox.add(ctx, plugin.Event{ID: "r3@20261105T100100.000Z:demo:/jobs/c"}, later)
	waiting, _ = outbox.entries()
	if late := waiting[3]; late.NotBefore.After(time.Now()) {
		t.Fatalf("after the answer: %+v", late)
	}
	if other := waiting[4]; !other.NotBefore.Equal(later.UTC()) {
		t.Fatalf("another release: %+v", other)
	}
	reloaded := newQueue(store, "cdn", quiet)
	if err := reloaded.load(ctx); err != nil {
		t.Fatal(err)
	}
	if kept, _ := reloaded.entries(); len(kept) != 5 || kept[3].NotBefore.After(time.Now()) {
		t.Fatalf("its file: %+v", kept)
	}

	follower := &Follower{Delay: time.Hour}
	at := time.Now()
	if got := follower.notBefore(cursor{Release: "r2"}, at); !got.Equal(at.Add(time.Hour)) {
		t.Fatalf("nobody says it is served: %v", got)
	}
	follower.Served = func(release string) bool { return release == "r2" }
	if got := follower.notBefore(cursor{Release: "r2"}, at); got.After(time.Now()) {
		t.Fatalf("served: %v", got)
	}
}

func TestQueueKeepsWhatWaitsAndWhatFailed(t *testing.T) {
	ctx := context.Background()
	store := resource.NewMem(nil)
	q := newQueue(store, "cdn", quiet)
	q.add(ctx, plugin.Event{ID: "a"}, time.Time{})
	q.add(ctx, plugin.Event{ID: "b"}, time.Time{})
	first, _ := q.first()
	q.fail(ctx, first, io.ErrUnexpectedEOF)

	again := newQueue(store, "cdn", quiet) // after a restart
	if err := again.load(ctx); err != nil {
		t.Fatal(err)
	}
	waiting, failed := again.entries()
	if len(waiting) != 1 || waiting[0].Event.ID != "b" || len(failed) != 1 || failed[0].Event.ID != "a" ||
		failed[0].Error != io.ErrUnexpectedEOF.Error() {
		t.Fatalf("waiting %+v, failed %+v", waiting, failed)
	}
	if err := again.retry(ctx, failed[0].ID); err != nil {
		t.Fatal(err)
	}
	waiting, failed = again.entries()
	if len(waiting) != 2 || waiting[1].Event.ID != "a" || len(failed) != 0 {
		t.Fatalf("after retry: waiting %+v, failed %+v", waiting, failed)
	}
	if err := again.discard(ctx, "nothing"); !errors.Is(err, ErrNoEntry) {
		t.Fatalf("discard: %v", err)
	}

	// how far it heard: nothing yet, then nothing live, then a release
	if _, known, _ := again.cursor(ctx); known {
		t.Fatal("a cursor before any")
	}
	if err := again.setCursor(ctx, cursor{}); err != nil {
		t.Fatal(err)
	}
	if heard, known, _ := again.cursor(ctx); !known || heard.Release != "" {
		t.Fatalf("cursor: %+v %v", heard, known)
	}
}

func TestSiteChanges(t *testing.T) {
	sites := site.Build([]site.Site{
		{
			Name: "demo", Root: "/sites/demo", Hosts: []string{"demo.test"}, BaseURL: "https://demo.test",
			Plugins: site.Plugins{"cdn": {"zone": "z1"}},
		},
		{Name: "blog", Root: "/sites/blog", Hosts: []string{"blog.test"}},
		{Name: "shop", Root: "/sites/shop", Hosts: []string{"shop.test"}, Plugins: site.Plugins{"cdn": {}}},
	}, false)
	diff := &publish.Diff{
		Changes: []publish.Change{
			{
				Path: "/sites/demo/events/summer.yaml", Kind: "modified", Type: "model", Scope: "site:demo",
				URL: "/events/summer",
			},
			{Path: "/sites/demo/media/poster.jpg", Kind: "added", Type: "file", Scope: "site:demo"},
			{Path: "/sites/blog/index.yaml", Kind: "modified", Type: "model", Scope: "site:blog", URL: "/"},
			{Path: "/library/media/logo.svg", Kind: "modified", Type: "file", Scope: "library"},
			{Path: "/sites/shop/media/_meta/shoe.jpg.yaml", Kind: "modified", Type: "meta", Scope: "site:shop"},
		},
		Access: []publish.AccessChange{{Site: "demo", Change: access.Change{Path: "/members", From: "/club"}}},
	}
	versions := map[string][]string{"demo": {cachetag.Versions("demo", "/events/summer")}}
	got := siteChanges(diff, sites, "cdn", versions)
	if len(got) != 2 || got[0].Name != "demo" || got[1].Name != "shop" {
		t.Fatalf("sites: %+v", got)
	}
	want := []string{"/", "/club", "/events", "/events/summer", "/lib/media/logo.svg", "/media/poster.jpg", "/members"}
	if !slices.Equal(got[0].Paths, want) || got[0].Everything || got[0].Settings["zone"] != "z1" {
		t.Fatalf("demo: %+v", got[0])
	}
	if !got[1].Everything || len(got[1].Paths) != 0 ||
		!slices.Equal(got[1].Reasons, []string{"the metadata of /media/shoe.jpg"}) || got[1].Settings == nil {
		t.Fatalf("shop: %+v", got[1])
	}
	// the cache tags: of each changed file and its folder, of the files that answer an address whose access changed,
	// of the versions, and of what read too much to name it
	wantTags := cachetag.Changed("/sites/demo/events/summer.yaml", "/sites/demo/media/poster.jpg",
		"/library/media/logo.svg", "/sites/demo/members", "/sites/demo/members.yaml", "/sites/demo/members/index.yaml",
		"/sites/demo/club", "/sites/demo/club.yaml", "/sites/demo/club/index.yaml")
	wantTags = append(wantTags, cachetag.Versions("demo", "/events/summer"), cachetag.Every("demo"))
	slices.Sort(wantTags)
	if got[0].Tag != "camus-site-demo" || !slices.Equal(got[0].Tags, slices.Compact(wantTags)) {
		t.Fatalf("demo tags: %v, want %v", got[0].Tags, wantTags)
	}
	// the metadata of a file empties what read it, not all of the site
	shopTags := append(cachetag.Changed("/sites/shop/media/_meta/shoe.jpg.yaml", "/library/media/logo.svg"),
		cachetag.Every("shop"))
	slices.Sort(shopTags)
	if !slices.Equal(got[1].Tags, shopTags) {
		t.Fatalf("shop tags: %v, want %v", got[1].Tags, shopTags)
	}

	// a theme changes every site that uses the plugin
	themed := siteChanges(&publish.Diff{Changes: []publish.Change{
		{Path: "/themes/aurora/page.gohtml", Kind: "modified", Type: "theme", Scope: "theme:aurora"},
	}}, sites, "cdn", nil)
	if len(themed) != 2 || !themed[0].Everything || themed[0].Reasons[0] != "the theme aurora" ||
		!slices.Equal(themed[0].Tags, []string{"camus-site-demo"}) {
		t.Fatalf("theme: %+v", themed)
	}
	if none := siteChanges(diff, sites, "other", nil); len(none) != 0 {
		t.Fatalf("another plugin: %+v", none)
	}
}

func TestEventIDIsTheSameEachTime(t *testing.T) {
	follower := &Follower{}
	live := cursor{Release: "r1", At: time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)}
	one, err := follower.event(plugin.EventReleaseLive, live, "", map[string]int{"a": 1})
	if err != nil {
		t.Fatal(err)
	}
	two, _ := follower.event(plugin.EventReleaseLive, live, "", map[string]int{"a": 1})
	if one.ID != two.ID || one.Source != "camus" || one.DataContentType != "application/json" {
		t.Fatalf("events: %+v %+v", one, two)
	}
	var data map[string]int
	if err := json.Unmarshal(one.Data, &data); err != nil || data["a"] != 1 {
		t.Fatalf("data: %s", one.Data)
	}
}

func TestManifestsCamusCannotWorkWith(t *testing.T) {
	good := plugin.Manifest{API: plugin.APIVersion, ID: "x", Title: "X"}
	if err := checkManifest(&good); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*plugin.Manifest){
		"another version": func(m *plugin.Manifest) { m.API = "camus.plugin/v9" },
		"no title":        func(m *plugin.Manifest) { m.Title = "" },
		"unknown context": func(m *plugin.Manifest) { m.Actions = []plugin.Action{{ID: "a", Label: "A", Context: "menu"}} },
		"by the note of a site": func(m *plugin.Manifest) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", Context: "site", ByNote: true}}
		},
		"page type": func(m *plugin.Manifest) {
			m.Events = []plugin.Subscription{{Type: plugin.EventPagePublished, PageTypes: []string{"a job"}}}
		},
		"two of an action": func(m *plugin.Manifest) {
			m.Actions = []plugin.Action{{ID: "a", Label: "A", Context: "site"}, {ID: "a", Label: "B", Context: "site"}}
		},
		"select no options": func(m *plugin.Manifest) { m.Settings = []plugin.Field{{Name: "a", Label: "A", Type: "select"}} },
		"field name":        func(m *plugin.Manifest) { m.Settings = []plugin.Field{{Name: "A-b", Label: "A"}} },
		"channel page type": func(m *plugin.Manifest) { m.Channel = &plugin.Channel{PageTypes: []string{"a job"}} },
		"channel field twice": func(m *plugin.Manifest) {
			m.Channel = &plugin.Channel{Fields: []plugin.Field{{Name: "a", Label: "A"}, {Name: "a", Label: "B"}}}
		},
	} {
		bad := good
		change(&bad)
		if err := checkManifest(&bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestPermanent(t *testing.T) {
	for status, want := range map[int]bool{400: true, 404: true, 422: true, 408: false, 429: false, 500: false, 503: false} {
		if got := permanent(&callError{Status: status}); got != want {
			t.Errorf("%d: %v", status, got)
		}
	}
	if permanent(io.EOF) {
		t.Error("an error of the network is permanent")
	}
}
