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
	"time"

	"github.com/camus-cms/camus/plugin"
)

// livePlugin is a plugin with a function and routes, at an url.
type livePlugin struct {
	mu     sync.Mutex
	calls  int
	fail   bool
	maxAge int
}

func (lp *livePlugin) called() int {
	lp.mu.Lock()
	defer lp.mu.Unlock()
	return lp.calls
}

func (lp *livePlugin) failing(fail bool) {
	lp.mu.Lock()
	defer lp.mu.Unlock()
	lp.fail = fail
}

func (lp *livePlugin) serve(t *testing.T) string {
	t.Helper()
	served := &plugin.Plugin{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "weather", Version: "1.0.0", Title: "Weather",
			Functions: []plugin.Function{{Name: "forecast", MaxAge: 60, Stale: 60}},
			Routes: []plugin.Route{
				{Path: "/reserve", Methods: []string{"POST"}, Headers: []string{"x-hub-signature-256"}},
				{Path: "/seats"},
			},
		},
		Functions: map[string]func(context.Context, plugin.FunctionRequest) (plugin.FunctionResult, error){
			"forecast": func(_ context.Context, req plugin.FunctionRequest) (plugin.FunctionResult, error) {
				lp.mu.Lock()
				defer lp.mu.Unlock()
				lp.calls++
				if lp.fail {
					return plugin.FunctionResult{}, errors.New("the weather service does not answer")
				}
				return plugin.FunctionResult{Value: map[string]any{
					"place": req.Arg("place"), "temperature": 21, "unit": req.Site.Settings["unit"],
					"language": req.Language,
				}, MaxAge: lp.maxAge}, nil
			},
		},
		OnRoute: func(_ context.Context, req plugin.RouteRequest) (plugin.RouteResponse, error) {
			echo, _ := json.Marshal(map[string]any{
				"site": req.Site.Name, "unit": req.Site.Settings["unit"], "method": req.Method, "path": req.Path,
				"query": req.Query, "headers": req.Headers, "body": string(req.Body),
			})
			if strings.HasSuffix(req.Path, "/page") {
				return plugin.RouteResponse{Body: []byte("<script>alert(1)</script>"), Headers: map[string]string{
					"Content-Type": "text/html; charset=utf-8",
				}}, nil
			}
			if strings.HasSuffix(req.Path, "/style") { // XSLT, which a browser shows as a document too
				return plugin.RouteResponse{Body: []byte("<xsl:stylesheet/>"), Headers: map[string]string{
					"Content-Type": "text/xsl",
				}}, nil
			}
			if strings.HasSuffix(req.Path, "/parts") {
				return plugin.RouteResponse{Body: []byte("--x\r\nContent-Type: text/html\r\n\r\n<script>"),
					Headers: map[string]string{"content-type": "multipart/x-mixed-replace; boundary=x"}}, nil
			}
			return plugin.RouteResponse{Status: 201, Body: echo, Headers: map[string]string{
				"Content-Type": "application/json", "Set-Cookie": "taken=yes", "Location": "javascript:alert(1)",
				"Cache-Control": "max-age=30",
			}}, nil
		},
	}
	server := httptest.NewServer(served.Handler(""))
	t.Cleanup(server.Close)
	return server.URL
}

// liveEnv is a site whose theme calls the function of the plugin on its pages of the type page, and which uses the
// plugin; the blog does not.
func liveEnv(t *testing.T, lp *livePlugin, extra string) *env {
	t.Helper()
	env := newEnv(t)
	env.write("themes/mini/theme.yaml", "title: Mini\nversion: 1.0.0\n")
	env.write("themes/mini/templates/default.full.gohtml", "<h1>{{.Model.Title}}</h1>")
	env.write("themes/mini/templates/page.full.gohtml", `<h1>{{.Model.Title}}</h1>`+
		`{{ with .Env.Plugin "weather" "forecast" (dict "place" "Münster") }}`+
		`<p class="weather">{{ .place }} {{ .temperature }} {{ .unit }} {{ .language }}</p>{{ else }}<p>no weather</p>{{ end }}`)
	env.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  theme: mini\n")
	env.write("sites/blog/_site.yaml", "type: site\ntitle: blog\nfields:\n  theme: mini\n")
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.test\n"+
		"plugins: {weather: {unit: C}}\n")
	env.configure(fmt.Sprintf("plugins: {weather: {url: %q, rights: [functions, routes], live: true%s}}\n"+
		"plugin_data: {dir: %s}\n", lp.serve(t),
		extra, t.TempDir()))
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	return env
}

// A template shows what a function of a plugin answers, on the live servers of a plugin with live: true and in the
// preview. The answer is kept for its max_age, and stands in while the plugin fails. The release keeps no HTML of a
// page that calls a function, and the audit server, which runs no plugins, shows it without the answer.
func TestTemplatesShowWhatTheFunctionsOfPluginsAnswer(t *testing.T) {
	lp := &livePlugin{}
	env := liveEnv(t, lp, "")
	live := env.handler("live")

	w := do(live, "GET", "/", host("demo.test"))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `<p class="weather">Münster 21 C en</p>`) {
		t.Fatalf("the page on the live server: %d %s", w.Code, w.Body)
	}
	if w.Header().Get("X-Camus-HTML") != "" {
		t.Error("the release keeps the HTML of a page that calls a plugin")
	}
	if a := do(live, "GET", "/news/a", host("demo.test")); a.Code != 200 || a.Header().Get("X-Camus-HTML") == "" {
		t.Errorf("a page that calls none is kept: %d %v", a.Code, a.Header())
	}
	// the blog does not use the plugin: its page shows nothing in its place, and is kept
	if b := do(live, "GET", "/", host("blog.test")); b.Code != 200 || b.Header().Get("X-Camus-HTML") == "" ||
		!strings.Contains(b.Body.String(), "no weather") {
		t.Errorf("a page of a site without the plugin: %d %v %s", b.Code, b.Header(), b.Body)
	}
	calls := lp.called()
	if calls == 0 {
		t.Fatal("the plugin was not called")
	}
	// the answer is kept: another render asks the plugin nothing
	do(live, "GET", "/?view=full", host("demo.test"))
	if got := lp.called(); got != calls {
		t.Errorf("calls after a second render: %d, before %d", got, calls)
	}
	// the preview of the editorial server calls it as well
	if p := do(env.handler("editorial"), "GET", "/", asEditor, host("demo.test")); !strings.Contains(p.Body.String(),
		`class="weather"`) {
		t.Errorf("the preview: %d %s", p.Code, p.Body)
	}
	// the audit server runs no plugins: the page shows what it shows without the answer
	if a := do(env.handler("audit"), "GET", "/", asEditor); a.Code != 200 ||
		strings.Contains(a.Body.String(), `class="weather"`) || !strings.Contains(a.Body.String(), "no weather") {
		t.Errorf("the audit server: %d %s", a.Code, a.Body)
	}
}

// An answer whose time ran out stands in while the plugin fails; the page waits no longer than function_timeout.
func TestAnAnswerStandsInWhileThePluginFails(t *testing.T) {
	lp := &livePlugin{maxAge: 1}
	env := liveEnv(t, lp, ", function_timeout: 500ms")
	live := env.handler("live")
	if w := do(live, "GET", "/", host("demo.test")); !strings.Contains(w.Body.String(), "Münster 21") {
		t.Fatalf("the page: %d %s", w.Code, w.Body)
	}
	lp.failing(true)
	time.Sleep(2100 * time.Millisecond) // the answer and the page that shows it are older than a second
	before := lp.called()
	start := time.Now()
	w := do(live, "GET", "/", host("demo.test"))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Münster 21") || time.Since(start) > 2*time.Second {
		t.Fatalf("the page while the plugin fails: %d after %s %s", w.Code, time.Since(start), w.Body)
	}
	if lp.called() == before {
		t.Error("the plugin was not asked again")
	}
}

// Visitors reach the routes of a plugin with live: true on a site that uses it: without their cookies, with the
// headers of the answer a page may have, within the limit of their address.
func TestVisitorsReachTheRoutesOfAPlugin(t *testing.T) {
	lp := &livePlugin{}
	env := liveEnv(t, lp, ", requests_per_minute: 3")
	live := env.handler("live")

	w := do(live, "POST", "/-/plugins/weather/reserve?event=7", "name=Ada", host("demo.test"),
		func(r *http.Request) {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Cookie", "camus_visitor=secret")
			r.Header.Set("Authorization", "Bearer secret")
			r.Header.Set("X-Hub-Signature-256", "sha256=signed")
		})
	var echo struct {
		Site, Unit, Method, Path, Query, Body string
		Headers                               map[string]string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &echo); err != nil || w.Code != 201 {
		t.Fatalf("POST to the route: %d %s", w.Code, w.Body)
	}
	if echo.Site != "demo" || echo.Unit != "C" || echo.Method != "POST" || echo.Path != "/reserve" ||
		echo.Query != "event=7" || echo.Body != "name=Ada" ||
		echo.Headers["Content-Type"] != "application/x-www-form-urlencoded" ||
		echo.Headers["X-Hub-Signature-256"] != "sha256=signed" {
		t.Errorf("what the plugin got: %+v", echo)
	}
	if strings.Contains(w.Body.String(), "secret") {
		t.Errorf("the plugin got the cookies or the credentials of the visitor: %s", w.Body)
	}
	if w.Header().Get("Set-Cookie") != "" || w.Header().Get("Location") != "" ||
		w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "max-age=30" ||
		w.Header().Get("Content-Security-Policy") != "" {
		t.Errorf("the headers of the answer: %v", w.Header())
	}
	// a document of the plugin runs no script at the address of the site
	if w := do(live, "GET", "/-/plugins/weather/seats/page", host("demo.test"), func(r *http.Request) {
		r.RemoteAddr = "192.0.2.99:4711" // another visitor: the limit below is that of the first
	}); w.Code != 200 ||
		w.Header().Get("Content-Security-Policy") != "sandbox allow-forms" {
		t.Errorf("an HTML answer: %d %v", w.Code, w.Header())
	}
	if w := do(live, "GET", "/-/plugins/weather/seats/style", host("demo.test"), func(r *http.Request) {
		r.RemoteAddr = "192.0.2.97:4711"
	}); w.Code != 200 || w.Header().Get("Content-Security-Policy") != "sandbox allow-forms" {
		t.Errorf("an answer of XSLT: %d %v", w.Code, w.Header())
	}
	// a body of parts, each of which a browser would show as a document of its own, does not reach the visitor
	if w := do(live, "GET", "/-/plugins/weather/seats/parts", host("demo.test"), func(r *http.Request) {
		r.RemoteAddr = "192.0.2.96:4711"
	}); w.Code != http.StatusBadGateway || strings.Contains(w.Body.String(), "<script>") {
		t.Errorf("an answer of parts: %d %v %s", w.Code, w.Header(), w.Body)
	}
	// a route that names no further header gets none
	if w := do(live, "GET", "/-/plugins/weather/seats/7", host("demo.test"), func(r *http.Request) {
		r.RemoteAddr = "192.0.2.98:4711"
		r.Header.Set("X-Hub-Signature-256", "sha256=signed")
	}); w.Code != 201 || strings.Contains(w.Body.String(), "signed") {
		t.Errorf("a route without headers of its own: %d %s", w.Code, w.Body)
	}

	if w := do(live, "GET", "/-/plugins/weather/reserve", host("demo.test")); w.Code != 405 ||
		w.Header().Get("Allow") != "POST" {
		t.Errorf("GET of a route for POST: %d %v", w.Code, w.Header())
	}
	if w := do(live, "GET", "/-/plugins/weather/elsewhere", host("demo.test")); w.Code != 404 {
		t.Errorf("an address of no route: %d", w.Code)
	}
	if w := do(live, "GET", "/-/plugins/weather/seats", host("blog.test")); w.Code != 404 {
		t.Errorf("a site that does not use the plugin: %d", w.Code)
	}
	// three requests a minute from one address: the second and the third here, then no more
	for i := range 3 {
		w := do(live, "GET", "/-/plugins/weather/seats/12", host("demo.test"))
		want := 201
		if i == 2 {
			want = 429
		}
		if w.Code != want {
			t.Fatalf("request %d: %d, want %d", i+2, w.Code, want)
		}
	}

	// without live: true the live servers do not run it
	plain := newEnv(t)
	plain.configure(fmt.Sprintf("plugins: {weather: {url: %q, rights: [functions, routes]}}\n"+
		"plugin_data: {dir: %s}\n", lp.serve(t), t.TempDir()))
	plain.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nplugins: {weather: {}}\n")
	if err := plain.publishAll(); err != nil {
		t.Fatal(err)
	}
	if w := do(plain.handler("live"), "GET", "/-/plugins/weather/seats", host("demo.test")); w.Code != 404 {
		t.Errorf("a plugin without live: true on a live server: %d %s", w.Code, w.Body)
	}
}
