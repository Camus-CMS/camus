package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/server"
	"github.com/camus-cms/camus/internal/telemetry"
)

// accessLog is the log of a server, as lines of JSON.
type accessLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *accessLog) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(b)
}

// requests returns the lines of the access log so far, and forgets them.
func (l *accessLog) requests(t *testing.T) []map[string]any {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []map[string]any
	for _, line := range strings.Split(l.buf.String(), "\n") {
		var entry map[string]any
		if json.Unmarshal([]byte(line), &entry) == nil && entry["msg"] == "request" {
			out = append(out, entry)
		}
	}
	l.buf.Reset()
	return out
}

func (e *env) observedHandler(mode string) (http.Handler, *accessLog) {
	e.t.Helper()
	cfg, err := config.Load(e.cfgPath, mode)
	if err != nil {
		e.t.Fatal(err)
	}
	out := &accessLog{}
	log, err := telemetry.NewLogger(out, cfg.Log.Level, cfg.Log.Format)
	if err != nil {
		e.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	handler, err := server.New(ctx, cfg, log)
	if err != nil {
		cancel()
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { stop(cancel, handler) })
	return handler, out
}

// The access log names the site, the kind and what the cache did; the editorial server names who asked.
func TestAccessLog(t *testing.T) {
	env := newEnv(t)
	editorial, editorialLog := env.observedHandler("editorial")
	if w := do(editorial, "GET", "/_camus/api/sites", asEditor); w.Code != 200 {
		t.Fatalf("sites: %d %s", w.Code, w.Body)
	}
	lines := editorialLog.requests(t)
	if len(lines) != 1 || lines[0]["user"] != editor || lines[0]["kind"] != telemetry.KindAPI {
		t.Errorf("the editorial API names who asked: %v", lines)
	}

	rel := publish(t, editorial, "for the log")
	live, liveLog := env.observedHandler("live")
	eventually(t, "live serves the release", func() bool {
		return do(live, "GET", "/").Header().Get("X-Camus-Release") == rel
	})
	liveLog.requests(t)
	browser := func(r *http.Request) {
		r.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) Firefox/140.0")
		r.Header.Set("Accept", "text/html")
		r.Header.Set("Referer", "https://duckduckgo.com/")
	}
	do(live, "GET", "/healthz", browser) // not a probe: the probes are under /-/
	do(live, "GET", "/-/readyz")
	do(live, "GET", "/news/a", browser)
	do(live, "GET", "/news/a", browser)
	do(live, "GET", "/", host("blog.test"))

	lines = liveLog.requests(t)
	if len(lines) != 4 {
		t.Fatalf("one line per request, none for the probe: %v", lines)
	}
	if lines[0]["kind"] != telemetry.KindNotFound || lines[0]["status"] != float64(404) {
		t.Errorf("an address the site does not have: %v", lines[0])
	}
	first, second := lines[1], lines[2]
	if first["site"] != "demo" || first["kind"] != telemetry.KindPage || first["cache"] != telemetry.CacheMiss ||
		first["referer"] != "duckduckgo.com" || first["bot"] != nil || first["user"] != nil {
		t.Errorf("first request of a page: %v", first)
	}
	if second["cache"] != telemetry.CacheHit {
		t.Errorf("the second comes from the cache: %v", second)
	}
	if lines[3]["site"] != "blog" {
		t.Errorf("the site by the host: %v", lines[3])
	}
}

// log.access: false leaves the requests to the proxy.
func TestAccessLogCanBeSwitchedOff(t *testing.T) {
	env := newEnv(t)
	env.appendConfig("log: {access: false, level: warn}\n")
	editorial, out := env.observedHandler("editorial")
	do(editorial, "GET", "/", asEditor)
	if lines := out.requests(t); len(lines) != 0 {
		t.Errorf("no access log: %v", lines)
	}
}

// log.server_timing: true has every answer tell in Server-Timing how long it took and what the cache did; a page
// rendered for the request also how long rendering took. Without it there is no such header.
func TestServerTimingTellsWhatTookHowLong(t *testing.T) {
	env := newEnv(t)
	rel := publish(t, env.handler("editorial"), "for the timing")
	plain, _ := env.observedHandler("live")
	eventually(t, "live serves the release", func() bool {
		return do(plain, "GET", "/").Header().Get("X-Camus-Release") == rel
	})
	if timing := do(plain, "GET", "/news/a").Header().Get("Server-Timing"); timing != "" {
		t.Errorf("off by default: %q", timing)
	}

	env.appendConfig("log: {server_timing: true}\n")
	live, _ := env.observedHandler("live")
	eventually(t, "live serves the release", func() bool {
		return do(live, "GET", "/").Header().Get("X-Camus-Release") == rel
	})
	rendered := do(live, "GET", "/news/a").Header().Get("Server-Timing")
	if !regexp.MustCompile(`^total;dur=\d+\.\d, render;dur=\d+\.\d, cache;desc=miss$`).MatchString(rendered) {
		t.Errorf("rendered for the request: %q", rendered)
	}
	cached := do(live, "GET", "/news/a").Header().Get("Server-Timing")
	if !regexp.MustCompile(`^total;dur=\d+\.\d, cache;desc=hit$`).MatchString(cached) {
		t.Errorf("from the cache: %q", cached)
	}
}

// appendConfig adds settings to the configuration of the environment.
func (e *env) appendConfig(settings string) {
	e.t.Helper()
	cfg, err := os.ReadFile(e.cfgPath)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(e.cfgPath, append(cfg, settings...), 0o644); err != nil {
		e.t.Fatal(err)
	}
}
