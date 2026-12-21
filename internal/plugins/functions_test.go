package plugins

import (
	"context"
	"errors"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// functionHost is a host with one plugin at an url whose function "now" answers the number of its call, slow and
// failing when told to.
type functionHost struct {
	host  *Host
	calls atomic.Int64
	fail  atomic.Bool
	delay atomic.Int64 // nanoseconds
}

func newFunctionHost(t *testing.T, fn plugin.Function) *functionHost {
	t.Helper()
	fh := &functionHost{}
	served := &plugin.Plugin{
		Log: quiet,
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "clock", Title: "Clock", Functions: []plugin.Function{fn},
		},
		Functions: map[string]func(context.Context, plugin.FunctionRequest) (plugin.FunctionResult, error){
			fn.Name: func(ctx context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
				count := fh.calls.Add(1)
				select {
				case <-time.After(time.Duration(fh.delay.Load())):
				case <-ctx.Done():
					return plugin.FunctionResult{}, ctx.Err()
				}
				if fh.fail.Load() {
					return plugin.FunctionResult{}, errors.New("broken")
				}
				if req.Arg("who") == "nobody" {
					return plugin.FunctionResult{}, plugin.Permanent(errors.New("who is nobody?"))
				}
				return plugin.FunctionResult{Value: map[string]any{"n": count, "who": req.Arg("who")}}, nil
			},
		},
	}
	server := httptest.NewServer(served.Handler(""))
	t.Cleanup(server.Close)
	host, err := New(map[string]config.Plugin{"clock": {
		URL: server.URL, Live: true, FunctionTimeout: "300ms", Rights: plugin.RightNames,
	}}, nil, quiet)
	if err != nil {
		t.Fatal(err)
	}
	host.NoEvents = true
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go host.Run(ctx)
	host.Ready(ctx, 5*time.Second)
	fh.host = host
	return fh
}

var clockSite = &site.Site{Name: "demo", Plugins: site.Plugins{"clock": {"zone": "Europe/Berlin"}}}

func (fh *functionHost) call(who string) (any, time.Time) {
	return fh.host.Call(context.Background(), clockSite, "clock", "now", "en", map[string]any{"who": who})
}

func number(t *testing.T, value any) float64 {
	t.Helper()
	answer, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("answer: %#v", value)
	}
	return answer["n"].(float64)
}

// An answer holds for its max_age, for the calls with the same arguments; other arguments ask anew.
func TestAnAnswerIsKeptForItsMaxAge(t *testing.T) {
	fh := newFunctionHost(t, plugin.Function{Name: "now", MaxAge: 60})
	value, until := fh.call("ada")
	if number(t, value) != 1 || time.Until(until) < 59*time.Second {
		t.Fatalf("first: %v until %s", value, until)
	}
	if value, _ := fh.call("ada"); number(t, value) != 1 {
		t.Errorf("the same call again asked the plugin: %v", value)
	}
	if value, _ := fh.call("bob"); number(t, value) != 2 {
		t.Errorf("another argument: %v", value)
	}
}

// Calls that ask the same at once wait for one call of the plugin.
func TestCallsOfTheSameShareOneCall(t *testing.T) {
	fh := newFunctionHost(t, plugin.Function{Name: "now"})
	fh.delay.Store(int64(100 * time.Millisecond))
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if value, _ := fh.call("ada"); number(t, value) != 1 {
				t.Errorf("answer: %v", value)
			}
		})
	}
	wg.Wait()
	if got := fh.calls.Load(); got != 1 {
		t.Errorf("calls of the plugin: %d", got)
	}
}

// While the plugin fails the answer before stands in, for as long as stale says; then nothing. A function that failed
// is not called again for a while, and a page that shows what stood in is rendered again soon.
func TestAnAnswerStandsInForAWhile(t *testing.T) {
	fh := newFunctionHost(t, plugin.Function{Name: "now", MaxAge: 1, Stale: 1})
	if value, _ := fh.call("ada"); number(t, value) != 1 {
		t.Fatal(value)
	}
	fh.fail.Store(true)
	time.Sleep(1100 * time.Millisecond)
	value, until := fh.call("ada")
	if number(t, value) != 1 || time.Until(until) > pauseAfterFailure {
		t.Fatalf("while it fails: %v until %s", value, until)
	}
	calls := fh.calls.Load()
	fh.call("ada") // paused: the plugin is not asked
	if got := fh.calls.Load(); got != calls {
		t.Errorf("a function that failed was asked again at once: %d calls", got)
	}
	time.Sleep(time.Second) // stale is over
	if value, _ := fh.call("ada"); value != nil {
		t.Errorf("after stale: %v", value)
	}
}

// A call whose arguments the plugin refuses gets nothing for the max_age, without asking again; the calls that ask
// something else go on.
func TestACallThePluginRefuses(t *testing.T) {
	fh := newFunctionHost(t, plugin.Function{Name: "now", MaxAge: 60})
	value, until := fh.call("nobody")
	if value != nil || time.Until(until) < 59*time.Second {
		t.Fatalf("refused: %v until %s", value, until)
	}
	if value, _ := fh.call("nobody"); value != nil || fh.calls.Load() != 1 {
		t.Errorf("refused again: %v, %d calls", value, fh.calls.Load())
	}
	if value, _ := fh.call("ada"); number(t, value) != 2 {
		t.Errorf("another call after a refusal: %v", value)
	}
}

// A slow plugin keeps a page waiting no longer than function_timeout.
func TestAPageWaitsNoLongerThanTheTimeout(t *testing.T) {
	fh := newFunctionHost(t, plugin.Function{Name: "now"})
	fh.delay.Store(int64(5 * time.Second))
	start := time.Now()
	if value, _ := fh.call("ada"); value != nil {
		t.Errorf("answer: %v", value)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the call took %s", took)
	}
}

// A site that does not use the plugin, a function it does not offer and a plugin the server does not run give
// nothing, and no bound to the page.
func TestCallsThatCannotBeMade(t *testing.T) {
	fh := newFunctionHost(t, plugin.Function{Name: "now"})
	ctx := context.Background()
	other := &site.Site{Name: "blog"}
	for name, call := range map[string]func() (any, time.Time){
		"site":     func() (any, time.Time) { return fh.host.Call(ctx, other, "clock", "now", "en", nil) },
		"function": func() (any, time.Time) { return fh.host.Call(ctx, clockSite, "clock", "then", "en", nil) },
		"plugin":   func() (any, time.Time) { return fh.host.Call(ctx, clockSite, "weather", "now", "en", nil) },
	} {
		if value, until := call(); value != nil || !until.IsZero() {
			t.Errorf("%s: %v until %s", name, value, until)
		}
	}
	if fh.calls.Load() != 0 {
		t.Error("the plugin was called")
	}
}

func TestLifetime(t *testing.T) {
	for _, test := range []struct {
		fn            plugin.Function
		answered      int
		maxAge, stale time.Duration
	}{
		{plugin.Function{}, 0, time.Minute, time.Minute},
		{plugin.Function{MaxAge: 600}, 0, 10 * time.Minute, 10 * time.Minute},
		{plugin.Function{MaxAge: 600, Stale: -1}, 30, 30 * time.Second, 0},
		{plugin.Function{Stale: 3600}, 100000, maxMaxAge, time.Hour},
	} {
		if maxAge, stale := lifetime(test.fn, test.answered); maxAge != test.maxAge || stale != test.stale {
			t.Errorf("%+v, %d: %s, %s", test.fn, test.answered, maxAge, stale)
		}
	}
}

func TestRoutesOfAManifest(t *testing.T) {
	routes := []plugin.Route{{Path: "/"}, {Path: "/reserve"}, {Path: "/reserve/admin/"}}
	for path, want := range map[string]string{
		"/": "/", "/x": "/", "/reserve": "/reserve", "/reserve/1": "/reserve", "/reserved": "/",
		"/reserve/admin": "/reserve/admin/", "/reserve/admin/x": "/reserve/admin/",
	} {
		if got, ok := matchRoute(routes, path); !ok || got.Path != want {
			t.Errorf("%s: %q", path, got.Path)
		}
	}
	if _, ok := matchRoute([]plugin.Route{{Path: "/a"}}, "/b"); ok {
		t.Error("/b lies in /a")
	}
	for contentType, active := range map[string]bool{
		"text/html; charset=utf-8": true, "application/xhtml+xml": true, "image/svg+xml": true, "text/xml": true,
		"Text/HTML": true, "application/json": false, "text/plain": false, "image/png": false, "": false,
		"application/pdf": false, "text/html; =broken": true, "text/xsl": true,
		"multipart/x-mixed-replace; boundary=x": true, "application/x-unknown": true, "image/webp": false,
		"video/mp4": false, "font/woff2": false, "text/calendar": false, "application/octet-stream": false,
	} {
		if activeContent(contentType) != active {
			t.Errorf("%q: active %v", contentType, !active)
		}
	}
	for location, ok := range map[string]bool{
		"/thanks": true, "https://pay.example.org/x": true, "//evil.example": false, "/\\evil.example": false,
		"javascript:alert(1)": false, "data:text/html,x": false,
	} {
		if safeLocation(location) != ok {
			t.Errorf("%s: %v", location, !ok)
		}
	}
}

func TestManifestsWithFunctionsAndRoutes(t *testing.T) {
	good := plugin.Manifest{
		API: plugin.APIVersion, ID: "x", Title: "X", Functions: []plugin.Function{{Name: "seats", MaxAge: 30}},
		Routes: []plugin.Route{
			{Path: "/"}, {Path: "/reserve", Methods: []string{"POST"}, Headers: []string{"Stripe-Signature"}},
		},
	}
	if err := checkManifest(&good); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*plugin.Manifest){
		"function name":  func(m *plugin.Manifest) { m.Functions = []plugin.Function{{Name: "Seats"}} },
		"two functions":  func(m *plugin.Manifest) { m.Functions = []plugin.Function{{Name: "a"}, {Name: "a"}} },
		"max_age":        func(m *plugin.Manifest) { m.Functions = []plugin.Function{{Name: "a", MaxAge: -1}} },
		"stale":          func(m *plugin.Manifest) { m.Functions = []plugin.Function{{Name: "a", Stale: -2}} },
		"route path":     func(m *plugin.Manifest) { m.Routes = []plugin.Route{{Path: "reserve"}} },
		"route up":       func(m *plugin.Manifest) { m.Routes = []plugin.Route{{Path: "/a/../b"}} },
		"route method":   func(m *plugin.Manifest) { m.Routes = []plugin.Route{{Path: "/", Methods: []string{"TRACE"}}} },
		"route no path":  func(m *plugin.Manifest) { m.Routes = []plugin.Route{{}} },
		"route a query":  func(m *plugin.Manifest) { m.Routes = []plugin.Route{{Path: "/a?b"}} },
		"route a double": func(m *plugin.Manifest) { m.Routes = []plugin.Route{{Path: "//a"}} },
		"route cookie": func(m *plugin.Manifest) {
			m.Routes = []plugin.Route{{Path: "/", Headers: []string{"cookie"}}}
		},
		"route forwarded": func(m *plugin.Manifest) {
			m.Routes = []plugin.Route{{Path: "/", Headers: []string{"X-Forwarded-For"}}}
		},
		"route header name": func(m *plugin.Manifest) {
			m.Routes = []plugin.Route{{Path: "/", Headers: []string{"X Signature"}}}
		},
		"route many headers": func(m *plugin.Manifest) {
			m.Routes = []plugin.Route{{Path: "/", Headers: []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"}}}
		},
	} {
		bad := good
		change(&bad)
		if err := checkManifest(&bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
