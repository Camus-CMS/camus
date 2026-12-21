package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// The instruments of the package report to the providers set first, so the tests set them once for all.
var (
	spans   = tracetest.NewSpanRecorder()
	metrics = sdkmetric.NewManualReader()
)

func TestMain(m *testing.M) {
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(metrics)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	os.Exit(m.Run())
}

// lines is a log the tests read back, line by line.
type lines struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lines) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(b)
}

// all returns the lines of JSON logged so far.
func (l *lines) all(t *testing.T) []map[string]any {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(l.buf.String()), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("not JSON: %s", line)
		}
		out = append(out, entry)
	}
	return out
}

func jsonLogger(t *testing.T) (*slog.Logger, *lines) {
	t.Helper()
	out := &lines{}
	log, err := NewLogger(out, "info", FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	return log, out
}

// served runs a request through Observe, with the handler inside.
func served(log *slog.Logger, access bool, inner http.HandlerFunc, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	Observe(log, Options{Access: access}, inner).ServeHTTP(w, r)
	return w
}

func TestAccessLogTellsWhatTheHandlersFoundOut(t *testing.T) {
	log, out := jsonLogger(t)
	r := httptest.NewRequest(http.MethodGet, "/news/a?utm=x", nil)
	r.Host = "demo.test"
	r.Header.Set("Referer", "https://www.Google.com/search?q=camus")
	r.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh) Firefox/140.0")
	served(log, true, func(w http.ResponseWriter, r *http.Request) {
		info := From(r.Context())
		info.Site, info.Cache, info.User = "demo", CacheHit, "anna"
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "nothing here")
	}, r)

	entries := out.all(t)
	if len(entries) != 1 {
		t.Fatalf("one line per request, got %v", entries)
	}
	line := entries[0]
	want := map[string]any{
		"msg": "request", "method": "GET", "host": "demo.test", "path": "/news/a", "status": float64(404),
		"bytes": float64(12), "kind": KindPage, "site": "demo", "cache": CacheHit, "user": "anna",
		"referer": "www.google.com",
	}
	for key, value := range want {
		if line[key] != value {
			t.Errorf("%s = %v, want %v (%v)", key, line[key], value, line)
		}
	}
	if _, ok := line["bot"]; ok {
		t.Errorf("a browser is no bot: %v", line)
	}
	if _, ok := line["agent"]; ok {
		t.Errorf("of a browser nothing is kept: %v", line)
	}
	if id, _ := line["trace_id"].(string); len(id) != 32 {
		t.Errorf("the line names the trace of the request: %v", line)
	}
	if _, ok := line["ms"].(float64); !ok {
		t.Errorf("the line says how long it took: %v", line)
	}
}

func TestAccessLogLeavesOutWhatSaysNothing(t *testing.T) {
	log, out := jsonLogger(t)
	r := httptest.NewRequest(http.MethodGet, "/assets/site.css", nil)
	r.Host = "demo.test"
	r.Header.Set("Referer", "http://demo.test/news")
	r.Header.Set("User-Agent", "curl/8.7.1")
	served(log, true, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "body{}") }, r)
	line := out.all(t)[0]
	for _, key := range []string{"site", "cache", "user", "referer"} {
		if _, ok := line[key]; ok {
			t.Errorf("%s is left out when nobody set it or it is the site itself: %v", key, line)
		}
	}
	if line["bot"] != true || line["agent"] != "curl" || line["status"] != float64(200) {
		t.Errorf("curl is a program and named, and a body without a status is 200: %v", line)
	}
}

func TestProbesAndASwitchedOffAccessLogLogNothing(t *testing.T) {
	log, out := jsonLogger(t)
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	before := len(spans.Ended())
	served(log, true, ok, httptest.NewRequest(http.MethodGet, HealthPath, nil))
	served(log, true, ok, httptest.NewRequest(http.MethodGet, ReadyPath, nil))
	if len(spans.Ended()) != before {
		t.Error("the probes are not traced")
	}
	served(log, false, ok, httptest.NewRequest(http.MethodGet, "/", nil))
	if entries := out.all(t); len(entries) != 0 {
		t.Errorf("nothing logged: %v", entries)
	}
	if len(spans.Ended()) != before+1 {
		t.Error("a request without a line in the log is still traced")
	}
}

func TestObserveContinuesTheTraceOfAProxy(t *testing.T) {
	const parent = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	log, out := jsonLogger(t)
	r := httptest.NewRequest(http.MethodPost, "/_camus/api/publish", nil)
	r.Header.Set("Traceparent", parent)
	served(log, true, func(w http.ResponseWriter, r *http.Request) {
		log.ErrorContext(r.Context(), "it broke")
		w.WriteHeader(http.StatusInternalServerError)
	}, r)

	ended := spans.Ended()
	span := ended[len(ended)-1]
	if span.SpanContext().TraceID().String() != "0af7651916cd43dd8448eb211c80319c" ||
		span.Parent().SpanID().String() != "b7ad6b7169203331" {
		t.Errorf("the span continues the trace of the proxy: %v, parent %v", span.SpanContext(), span.Parent())
	}
	if span.Name() != "POST api" || span.Status().Code != codes.Error {
		t.Errorf("span %q, status %v", span.Name(), span.Status())
	}
	entries := out.all(t)
	if len(entries) != 2 || entries[0]["trace_id"] != entries[1]["trace_id"] ||
		entries[0]["trace_id"] != "0af7651916cd43dd8448eb211c80319c" {
		t.Errorf("the error and the request share the trace: %v", entries)
	}
}

// measuredRuns counts the runs of TestObserveMeasuresTheRequest: the counts of the provider outlast a test, so each run
// (go test -count) measures a site of its own.
var measuredRuns atomic.Int64

func TestObserveMeasuresTheRequest(t *testing.T) {
	log, _ := jsonLogger(t)
	measured := "measured-" + strconv.FormatInt(measuredRuns.Add(1), 10)
	r := httptest.NewRequest("BREW", "/", nil)
	served(log, false, func(w http.ResponseWriter, r *http.Request) {
		From(r.Context()).Site = measured
		w.WriteHeader(http.StatusTeapot)
	}, r)
	var data metricdata.ResourceMetrics
	if err := metrics.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			histogram, ok := m.Data.(metricdata.Histogram[float64])
			if m.Name != "http.server.request.duration" || !ok {
				continue
			}
			for _, point := range histogram.DataPoints {
				site, _ := point.Attributes.Value(siteKey)
				if site.AsString() != measured {
					continue
				}
				method, _ := point.Attributes.Value("http.request.method")
				status, _ := point.Attributes.Value("http.response.status_code")
				if method.AsString() != "_OTHER" || status.AsInt64() != http.StatusTeapot || point.Count != 1 {
					t.Errorf("a made-up method counts as _OTHER: %v", point.Attributes.ToSlice())
				}
				return
			}
		}
	}
	t.Error("no http.server.request.duration for the site")
}

func TestKindByAddress(t *testing.T) {
	for path, want := range map[string]string{
		"/": KindPage, "/news/a": KindPage, "/_camus/api/publish": KindAPI, "/_camus/ui": KindUI,
		"/_camus/ui/app.js": KindUI, "/_camus/login": KindAuth, "/_camus/auth/logout": KindAuth,
		"/_camus/preview/demo/": KindOther, "/_camus/uix": KindOther,
	} {
		if got := kindOf(path); got != want {
			t.Errorf("kindOf(%q) = %q, want %q", path, got, want)
		}
	}
}

// A program is known by a mark in its User-Agent, or by one that does not begin with Mozilla/ as that of every browser,
// and is named by its product, without the version; of a browser nothing is kept.
func TestPrograms(t *testing.T) {
	for agent, want := range map[string]string{
		"":                       "-",
		"(+http://example.org/)": "-",
		"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)": "Googlebot",
		"Mozilla/5.0 (Linux; Android 6.0.1; Nexus 5X Build/MMB29P) AppleWebKit/537.36 (KHTML, like Gecko) " +
			"Chrome/141.0 Mobile Safari/537.36 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)": "Googlebot",
		"Mozilla/5.0 (compatible; YandexImages/3.0; +http://yandex.com/bots)":                                       "YandexImages",
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/141.0 Safari/537.36": "HeadlessChrome",
		"facebookexternalhit/1.1 (+http://www.facebook.com/externalhit_uatext.php)":                                 "facebookexternalhit",
		"python-requests/2.32": "python-requests",
		"Grafana k6/1.2.0":     "k6",
		"curl/8.7.1":           "curl",
		// Known by not being a browser.
		"ELB-HealthChecker/2.0": "ELB-HealthChecker",
		"Amazon-Route53-Health-Check-Service (ref 2b7f6a19-4c1e-4a7b-9f3e-0d5c8e1a2b3c; report http://amzn.to/1vsZADi)": "Amazon-Route53-Health-Check-Service",
		"WhatsApp/2.24.21.6 A": "WhatsApp",
		// Browsers.
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Safari": "",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/141.0 Safari/537.36 Edg/141.0":     "",
	} {
		name, ok := Program(agent)
		if name != want || ok != (want != "") {
			t.Errorf("Program(%q) = %q, %v; want %q", agent, name, ok, want)
		}
	}
	if name, _ := Program("Bot" + strings.Repeat("x", 100)); len(name) != 64 {
		t.Errorf("a name is at most 64 bytes: %q", name)
	}
}

// The recorder keeps the first status that answers (not an informational one, which httptest cannot take) and counts
// what a file sends through ReadFrom.
func TestRecorderKeepsTheFirstStatus(t *testing.T) {
	rec := &recorder{ResponseWriter: httptest.NewRecorder()}
	rec.WriteHeader(http.StatusCreated)
	rec.WriteHeader(http.StatusInternalServerError)
	n, err := rec.ReadFrom(strings.NewReader("abc"))
	if err != nil || n != 3 || rec.statusCode() != http.StatusCreated || rec.bytes != 3 {
		t.Errorf("status %d, bytes %d", rec.statusCode(), rec.bytes)
	}
}

func TestNewLogger(t *testing.T) {
	var buf bytes.Buffer
	log, err := NewLogger(&buf, "warn", FormatText)
	if err != nil {
		t.Fatal(err)
	}
	log.Info("left out")
	log.With("site", "demo").Warn("kept")
	if got := buf.String(); strings.Contains(got, "left out") || !strings.Contains(got, "msg=kept site=demo") {
		t.Errorf("text from warn on: %q", got)
	}
	if _, err := NewLogger(&buf, "info", "xml"); err == nil {
		t.Error("an unknown format is an error")
	}
	if _, err := NewLogger(&buf, "loud", FormatJSON); err == nil {
		t.Error("an unknown level is an error")
	}
}

// Where it is asked for, the answer tells in Server-Timing how long the server took before it began to send it, how
// long rendering took of that, and what the cache did; without, and for a probe, there is no such header.
func TestServerTimingTellsTheTimesOfTheAnswer(t *testing.T) {
	log, _ := jsonLogger(t)
	inner := func(w http.ResponseWriter, r *http.Request) {
		info := From(r.Context())
		info.Cache, info.Render = CacheMiss, 12300*time.Microsecond
		time.Sleep(15 * time.Millisecond)
		_, _ = io.WriteString(w, "page")
	}
	w := httptest.NewRecorder()
	Observe(log, Options{ServerTiming: true}, http.HandlerFunc(inner)).
		ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/a", nil))
	timing := w.Header().Get("Server-Timing")
	parts := regexp.MustCompile(`^total;dur=(\d+\.\d), render;dur=12\.3, cache;desc=miss$`).FindStringSubmatch(timing)
	if parts == nil {
		t.Fatalf("Server-Timing: %q", timing)
	}
	if total, _ := strconv.ParseFloat(parts[1], 64); total < 15 {
		t.Errorf("the total is the time until the answer began: %s", parts[1])
	}

	// what came from the cache was not rendered; a status written first carries the header too
	w = httptest.NewRecorder()
	Observe(log, Options{ServerTiming: true}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		From(r.Context()).Cache = CacheHit
		w.WriteHeader(http.StatusNotModified)
	})).ServeHTTP(w, httptest.NewRequest("GET", "/a", nil))
	fromCache := regexp.MustCompile(`^total;dur=\d+\.\d, cache;desc=hit$`)
	if timing := w.Header().Get("Server-Timing"); !fromCache.MatchString(timing) {
		t.Errorf("from the cache: %q", timing)
	}
	for name, observed := range map[string]http.Handler{
		"off":     Observe(log, Options{}, http.HandlerFunc(inner)),
		"a probe": Observe(log, Options{ServerTiming: true}, http.HandlerFunc(inner)),
	} {
		w := httptest.NewRecorder()
		address := "/a"
		if name == "a probe" {
			address = HealthPath
		}
		observed.ServeHTTP(w, httptest.NewRequest("GET", address, nil))
		if timing := w.Header().Get("Server-Timing"); timing != "" {
			t.Errorf("%s: %q", name, timing)
		}
	}
}
