package app

import (
	"context"
	"crypto/tls"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/certs/certstest"
	"github.com/camus-cms/camus/internal/config"
)

// besideTheEditorialServer writes the configuration of an editorial server with a live server beside it on
// liveListen, development user and all, and a site demo.test with a protected folder, and loads it; extra lines of
// YAML go at its end.
func besideTheEditorialServer(t *testing.T, liveListen string, extra ...string) (string, *config.Config) {
	t.Helper()
	dir := t.TempDir()
	for rel, text := range map[string]string{
		"content/site-store/demo.yaml":                   "hosts: [demo.test]\n",
		"content/sites/demo/index.yaml":                  "type: page\ntitle: Version one\n",
		"content/sites/demo/internal/_meta/_folder.yaml": "access: [authenticated]\n",
		"content/sites/demo/internal/plan.yaml":          "type: page\ntitle: Plan\n",
		"content/themes/.keep":                           "",
	} {
		file := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfgPath := filepath.Join(dir, "camus.yaml")
	text := strings.ReplaceAll(`mode: editorial
listen: 127.0.0.1:0
mounts:
  - {path: /sites, driver: fs, dir: DIR/content/sites}
  - {path: /site-store, driver: fs, dir: DIR/content/site-store}
  - {path: /themes, driver: fs, dir: DIR/content/themes}
publish: {dir: DIR/releases, variants: false, wait: 2m}
drafts: {dir: DIR/drafts}
user_settings: {dir: DIR/user-settings}
journal: {dir: DIR/journal}
tasks: {dir: DIR/tasks}
workspaces: {dir: DIR/workspaces}
preview_links: {dir: DIR/preview-links}
trash: {dir: DIR/trash}
mail: {queue: {dir: DIR/mail-queue}}
plugin_data: {dir: DIR/plugin-data}
live: {listen: "LIVE", poll_interval: 20ms}
authz: {dev_user: dev, dev_roles: [editor, publisher, admin]}
`, "DIR", dir)
	text = strings.ReplaceAll(text, "LIVE", liveListen) + strings.Join(extra, "")
	if err := os.WriteFile(cfgPath, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath, "")
	if err != nil {
		t.Fatal(err)
	}
	return cfgPath, cfg
}

// An editorial server with live.listen starts, as serve does, a live server beside it in the same process: it serves
// nothing until the first publish, then the release, as visitors see it, whatever the editorial server lets its
// development user see.
func TestTheLiveServerBesideTheEditorialServer(t *testing.T) {
	cfgPath, cfg := besideTheEditorialServer(t, "127.0.0.1:0")
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	servers, err := start(ctx, cfgPath, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 2 || servers[0].cfg.Mode != config.ModeEditorial || servers[1].cfg.Mode != config.ModeLive {
		t.Fatalf("servers: %d", len(servers))
	}
	ran := make(chan int)
	go func() { ran <- run(ctx, stop, servers, slog.New(slog.DiscardHandler)) }()
	editorial, live := "http://"+servers[0].listener.Addr().String(), "http://"+servers[1].listener.Addr().String()

	request := func(method, base, path, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "demo.test"
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	get := func(base, path string) (int, string, http.Header) {
		t.Helper()
		resp := request("GET", base, path, "")
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body), resp.Header
	}

	if code, _, _ := get(live, "/"); code != http.StatusNotFound {
		t.Errorf("the live server before the first publish: %d", code)
	}
	if code, body, _ := get(editorial, "/"); code != 200 || !strings.Contains(body, "Version one") {
		t.Fatalf("the editorial server shows its working tree: %d", code)
	}
	resp := request("POST", editorial, "/_camus/api/publish", `{"message":"first"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("publish: %d", resp.StatusCode)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		code, body, header := get(live, "/")
		if code == 200 && strings.Contains(body, "Version one") {
			if header.Get("X-Robots-Tag") != "" {
				t.Errorf("the live server keeps search engines away: %q", header.Get("X-Robots-Tag"))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the live server does not serve the release: %d", code)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code, _, _ := get(live, "/-/readyz"); code != 200 {
		t.Errorf("the live server with a release: ready %d", code)
	}
	// The development user is the editorial server's: on the live server nobody is signed in.
	if code, _, _ := get(editorial, "/internal/plan"); code != 200 {
		t.Errorf("the editorial server, a protected page: %d", code)
	}
	if code, _, _ := get(live, "/internal/plan"); code != http.StatusUnauthorized {
		t.Errorf("the live server, a protected page: %d", code)
	}
	if code, _, _ := get(live, "/_camus/ui/"); code == 200 {
		t.Error("the live server has no editorial UI")
	}

	stop()
	select {
	case code := <-ran:
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the servers do not stop")
	}
}

// Where the live server cannot listen, the process does not start, and the editorial server, which listens already,
// lets go of its address again.
func TestTheLiveServerBesideTheEditorialServerNeedsItsAddress(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	_ = free.Close()
	cfgPath, cfg := besideTheEditorialServer(t, taken.Addr().String())
	cfg.Listen = address
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	if _, err := start(ctx, cfgPath, cfg, slog.New(slog.DiscardHandler)); err == nil ||
		!strings.HasPrefix(err.Error(), "live server: ") {
		t.Fatalf("the live server on a taken address: %v", err)
	}
	again, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatalf("the editorial server keeps its address: %v", err)
	}
	_ = again.Close()
}

// With live.listen the address of listen itself, the editorial server and the live server beside it share one port:
// the host of editorial.url reaches the editorial server, every other host the live server, as on a machine with
// nothing in front of it.
func TestTheLiveServerBesideTheEditorialServerSharesItsAddress(t *testing.T) {
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	_ = free.Close()
	cfgPath, cfg := besideTheEditorialServer(t, address,
		"editorial: {own_host: true, url: \"http://editorial.test:"+address[strings.LastIndex(address, ":")+1:]+"\"}\n")
	cfg.Override("listen", address)
	if err := cfg.CheckLiveListen(); err != nil || !cfg.SharesListen() {
		t.Fatalf("one address for both: %v", err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	servers, err := start(ctx, cfgPath, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 2 || servers[1].cfg.Mode != config.ModeLive || servers[1].listener != nil {
		t.Fatalf("servers: %d, the live server without a listener of its own", len(servers))
	}
	ran := make(chan int)
	go func() { ran <- run(ctx, stop, servers, slog.New(slog.DiscardHandler)) }()

	request := func(method, host, path, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(method, "http://"+address+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		text, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(text)
	}
	if code, _ := request("GET", "Editorial.Test.", "/_camus/ui/", ""); code != 200 {
		t.Errorf("the host of editorial.url reaches the editorial UI: %d", code)
	}
	if code, _ := request("GET", "demo.test", "/_camus/ui/", ""); code == 200 {
		t.Error("the host of a site reaches the live server, which has no editorial UI")
	}
	if code, _ := request("GET", "demo.test", "/", ""); code != http.StatusNotFound {
		t.Errorf("the live server before the first publish: %d", code)
	}
	if code, _ := request("POST", "editorial.test", "/_camus/api/publish", `{"message":"first"}`); code !=
		http.StatusCreated {
		t.Fatalf("publish on the editorial server: %d", code)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		code, body := request("GET", "demo.test", "/", "")
		if code == 200 && strings.Contains(body, "Version one") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the live server does not serve the release: %d", code)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code, _ := request("GET", "demo.test", "/internal/plan", ""); code != http.StatusUnauthorized {
		t.Errorf("on the host of the site nobody is signed in, the development user is the editorial server's: %d",
			code)
	}

	stop()
	select {
	case code := <-ran:
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the servers do not stop")
	}
}

// Without a host of its own for the editorial server, the two share the address by the path: what lies below /_camus/
// is the editorial server's on every host, every other path the live server's, its probes included, and a page of the
// working tree opens in the preview, below /_camus/ as well. Until the first publish the root leads to the editorial
// server.
func TestTheLiveServerBesideTheEditorialServerSharesItsAddressByThePath(t *testing.T) {
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	_ = free.Close()
	cfgPath, cfg := besideTheEditorialServer(t, address)
	cfg.Override("listen", address)
	if err := cfg.CheckLiveListen(); err != nil || !cfg.SplitsByPath() {
		t.Fatalf("one address, split by the path: %v", err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	servers, err := start(ctx, cfgPath, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ran := make(chan int)
	go func() { ran <- run(ctx, stop, servers, slog.New(slog.DiscardHandler)) }()

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request := func(method, path, body string) (int, string, string) {
		t.Helper()
		req, err := http.NewRequest(method, "http://"+address+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "demo.test"
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		text, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(text), resp.Header.Get("Location")
	}
	if code, _, _ := request("GET", "/_camus/ui/", ""); code != http.StatusOK {
		t.Errorf("the editorial UI on the host of the site: %d", code)
	}
	if code, _, to := request("GET", "/_camus/", ""); code != http.StatusFound || to != "/_camus/ui/" {
		t.Errorf("/_camus/ leads to the editorial UI: %d %q", code, to)
	}
	for _, probe := range []string{"/_camus/readyz", "/-/readyz"} {
		if code, _, _ := request("GET", probe, ""); code != http.StatusOK {
			t.Errorf("%s: %d", probe, code)
		}
	}
	if code, _, to := request("GET", "/", ""); code != http.StatusFound || to != "/_camus/" {
		t.Errorf("before the first publish the root leads to the editorial server: %d %q", code, to)
	}
	if code, _, _ := request("GET", "/internal/plan", ""); code != http.StatusNotFound {
		t.Errorf("another path of the live server before the first publish: %d", code)
	}
	if code, _, to := request("GET", "/_camus/open/demo/internal/plan", ""); code != http.StatusSeeOther ||
		to != "/_camus/preview/demo/internal/plan" {
		t.Errorf("a page opens in the preview: %d %q", code, to)
	}
	if code, body, _ := request("GET", "/_camus/preview/demo/", ""); code != http.StatusOK ||
		!strings.Contains(body, "Version one") {
		t.Errorf("the preview of the working tree: %d", code)
	}
	if code, _, _ := request("POST", "/_camus/api/publish", `{"message":"first"}`); code != http.StatusCreated {
		t.Fatalf("publish on the editorial server: %d", code)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		code, body, _ := request("GET", "/", "")
		if code == http.StatusOK && strings.Contains(body, "Version one") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the live server does not serve the release: %d", code)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code, _, _ := request("GET", "/internal/plan", ""); code != http.StatusUnauthorized {
		t.Errorf("outside /_camus/ nobody is signed in, the development user is the editorial server's: %d", code)
	}

	stop()
	select {
	case code := <-ran:
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the servers do not stop")
	}
}

// The plugins are the editorial server's: the live server beside it reads the same file and passes them by.
func TestTheLiveServerBesideTheEditorialServerPassesThePluginsBy(t *testing.T) {
	cfgPath, _ := besideTheEditorialServer(t, "127.0.0.1:0")
	text, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	text = append(text, "plugins: {jobs: {url: \"http://127.0.0.1:9301\", token_env: CAMUS_TEST_JOBS_TOKEN}}\n"...)
	if err := os.WriteFile(cfgPath, text, 0o644); err != nil {
		t.Fatal(err)
	}
	editorial, err := config.Load(cfgPath, "")
	if err != nil || len(editorial.Plugins) != 1 {
		t.Fatalf("the editorial server with a plugin: %v", err)
	}
	live, err := liveBeside(cfgPath, editorial)
	if err != nil || live.Mode != config.ModeLive || len(live.Plugins) != 0 {
		t.Fatalf("the live server beside it: %v", err)
	}
}

// With tls.certs the editorial server and the live server beside it speak HTTPS, HTTP/2 included; a request of plain
// HTTP to their ports gets no page. Without its certificate the process does not start.
func TestTheServersSpeakHTTPS(t *testing.T) {
	cfgPath, _ := besideTheEditorialServer(t, "127.0.0.1:0")
	ca := certstest.NewCA(t, "Camus Test CA")
	certFile, keyFile := ca.Issue(t, filepath.Dir(cfgPath), "127.0.0.1")
	text, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	text = append(text, "tls: {certs: [{cert: "+certFile+", key: "+keyFile+"}]}\n"...)
	if err := os.WriteFile(cfgPath, text, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	servers, err := start(ctx, cfgPath, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ran := make(chan int)
	go func() { ran <- run(ctx, stop, servers, slog.New(slog.DiscardHandler)) }()

	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: ca.Pool}, ForceAttemptHTTP2: true,
	}}
	defer client.CloseIdleConnections()
	for _, srv := range servers {
		address, probe := srv.listener.Addr().String(), "/_camus/healthz"
		if srv.cfg.Mode == config.ModeLive { // among the functions for the visitors
			probe = "/-/healthz"
		}
		resp, err := client.Get("https://" + address + probe)
		if err != nil {
			t.Fatalf("%s server: %v", srv.cfg.Mode, err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 || resp.ProtoMajor != 2 {
			t.Errorf("%s server over HTTPS: %d, HTTP/%d", srv.cfg.Mode, resp.StatusCode, resp.ProtoMajor)
		}
		if resp, err := http.Get("http://" + address + probe); err == nil {
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("%s server over HTTP: %d", srv.cfg.Mode, resp.StatusCode)
			}
		}
	}
	stop()
	select {
	case code := <-ran:
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the servers do not stop")
	}

	cfg.TLS.Certs[0].Key = filepath.Join(t.TempDir(), "missing.key")
	again, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := start(again, cfgPath, cfg, slog.New(slog.DiscardHandler)); err == nil ||
		!strings.Contains(err.Error(), "tls.certs") {
		t.Fatalf("without the key: %v", err)
	}
}
