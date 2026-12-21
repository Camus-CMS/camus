package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/sandbox"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The example plugin of docs/PLUGINS.md, in Go and in Python, as the server starts it: each tells the same manifest,
// which the server takes, and answers its function, its route, its action and its events alike. The Python one is tried
// where python3 is at hand.
func TestTheExamplePlugins(t *testing.T) {
	programs := map[string]string{}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go to build the example with")
	}
	built := filepath.Join(t.TempDir(), "countdown")
	build := exec.Command(goTool, "build", "-o", built, "./examples/countdown")
	build.Dir = "../../plugin" // in the module of the package, as the author of a plugin builds it
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	programs["go"] = built
	if _, err := exec.LookPath("python3"); err == nil {
		programs["python"], _ = filepath.Abs("../../plugin/examples/python/countdown.py")
	} else {
		t.Log("no python3: the example in Python is not tried")
	}
	manifests := map[string]*plugin.Manifest{}
	for language, program := range programs {
		t.Run(language, func(t *testing.T) { manifests[language] = tryTheExample(t, program) })
	}
	if manifests["python"] != nil && !reflect.DeepEqual(manifests["go"], manifests["python"]) {
		t.Errorf("the manifests differ:\ngo:     %+v\npython: %+v", manifests["go"], manifests["python"])
	}
}

// tryTheExample starts the program as the server does, asks it what the test asks of either, and returns its manifest.
func tryTheExample(t *testing.T, program string) *plugin.Manifest {
	t.Helper()
	var logged lockedBuffer
	configured := map[string]config.Plugin{"countdown": {Exec: program, Live: true, Rights: plugin.RightNames}}
	host, err := New(configured, resource.NewMem(nil), slog.New(slog.NewTextHandler(&logged, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	running.Go(func() { host.Run(ctx) })
	t.Cleanup(func() {
		cancel()
		running.Wait()
	})
	host.Ready(ctx, 15*time.Second)
	countdown := host.Plugin("countdown")
	manifest, ok := countdown.Manifest()
	if !ok {
		t.Fatalf("no manifest: %s\n%s", countdown.Status().Error, logged.String())
	}
	// in its sandbox, where the system can hold it: the runtime and its libraries are what the sandbox lets it read
	if holds, _ := sandbox.Probe().Holds(); !slices.Equal(countdown.Sandbox().Holds, holds) {
		t.Errorf("the sandbox holds %v, the system %v", countdown.Sandbox().Holds, holds)
	}

	demo := &site.Site{Name: "demo", Plugins: site.Plugins{"countdown": {"time_zone": "UTC"}}}
	day := func(days int) string { return time.Now().UTC().AddDate(0, 0, days).Format(time.DateOnly) }

	// the function, in the language of the page; its answer holds until the day ends
	for _, tc := range []struct {
		date, language, text string
		days                 float64
	}{
		{day(3) + "T19:00", "de", "in 3 Tagen", 3}, {day(1), "en", "tomorrow", 1}, {day(-2), "en", "2 days ago", -2},
	} {
		value, until := host.Call(ctx, demo, "countdown", "until", tc.language, map[string]any{"date": tc.date})
		got, _ := value.(map[string]any)
		if got["days"] != tc.days || got["text"] != tc.text {
			t.Errorf("until %s (%s): %#v", tc.date, tc.language, value)
		}
		midnight := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
		if until.IsZero() || until.After(midnight.Add(time.Minute)) {
			t.Errorf("until %s: the answer holds until %s, the day ends %s", tc.date, until, midnight)
		}
	}
	// a date it cannot read gives the page nothing
	if value, _ := host.Call(ctx, demo, "countdown", "until", "en", map[string]any{"date": "soon"}); value != nil {
		t.Errorf("until soon: %#v", value)
	}

	// the route, for a visitor, in the language of the browser: below the prefix of the functions of the site, which
	// the live server takes off (see site.ForFunction)
	routes := host.Routes(func(*http.Request) *site.Site { return demo })
	ask := func(method, target, language string) *httptest.ResponseRecorder {
		r := site.ForFunction(httptest.NewRequest(method, target, nil), demo.Functions())
		r.Header.Set("Accept-Language", language)
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		return w
	}
	w := ask("GET", "/-/plugins/countdown/until?date="+day(2), "de-DE,de;q=0.9")
	var routed map[string]any
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &routed) != nil || routed["text"] != "in 2 Tagen" ||
		w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "max-age=300" {
		t.Errorf("GET until: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := ask("GET", "/-/plugins/countdown/until?date=soon", "en"); w.Code != http.StatusBadRequest ||
		!strings.Contains(w.Body.String(), "no date") {
		t.Errorf("GET until soon: %d %s", w.Code, w.Body)
	}
	if w := ask("POST", "/-/plugins/countdown/until", "en"); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST until: %d", w.Code)
	}

	// the action, and what the person sees when it cannot be done
	req := plugin.ActionRequest{
		Action: "count", Site: SiteOf(demo, demo.Plugins["countdown"]),
		User: plugin.User{ID: "ada"}, Params: map[string]string{"date": day(0)},
	}
	if result, err := countdown.Act(ctx, req); err != nil || result.Message != day(0)+": today." {
		t.Errorf("count: %+v %v", result, err)
	}
	req.Params["date"] = "soon"
	var refused *callError
	if _, err := countdown.Act(ctx, req); !errors.As(err, &refused) || refused.Status != 422 ||
		!strings.Contains(refused.Message, `"soon" is no date`) {
		t.Errorf("count soon: %v", err)
	}

	// an event, which the program logs into the log of the server
	data, _ := json.Marshal(plugin.ReleaseLive{Release: "r-1", Sites: []plugin.SiteChanges{{Site: plugin.Site{Name: "demo"}}}})
	countdown.Add(ctx, plugin.Event{SpecVersion: "1.0", ID: "e1", Type: plugin.EventReleaseLive, Data: data}, time.Time{})
	eventually(t, "the event in the log", func() bool {
		return strings.Contains(logged.String(), "a release went live") && strings.Contains(logged.String(), "release=r-1")
	})
	eventually(t, "the event taken", func() bool {
		waiting, failed := countdown.Counts()
		return waiting+failed == 0
	})
	return manifest
}
