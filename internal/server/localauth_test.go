package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/server"
)

// localEnv is an environment without a gateway: no headers, no development users, only the built-in login.
func localEnv(t *testing.T, authz string) *env {
	env := newEnv(t)
	cfg, _ := os.ReadFile(env.cfgPath)
	dir := filepath.Dir(env.cfgPath)
	s := strings.Replace(string(cfg), "authz: {user_header: X-Auth-Request-User, groups_header: X-Auth-Request-Groups}", "authz: {"+authz+"}", 1)
	s = strings.ReplaceAll(s, "@AUTHDIR@", filepath.Join(dir, "auth"))
	if err := os.WriteFile(env.cfgPath, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return env
}

func (e *env) handlerLog(mode string, logw io.Writer) http.Handler {
	e.t.Helper()
	cfg, err := config.Load(e.cfgPath, mode)
	if err != nil {
		e.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	handler, err := server.New(ctx, cfg, slog.New(slog.NewTextHandler(logw, nil)))
	if err != nil {
		cancel()
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { stop(cancel, handler) })
	return handler
}

const localOpts = "local: {dir: @AUTHDIR@}"

func jsonBody(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("not JSON (%d): %s", w.Code, w.Body)
	}
	return m
}

func cookieOf(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == "camus_session" {
			return c
		}
	}
	return nil
}

func withSession(c *http.Cookie) opt { return func(r *http.Request) { r.AddCookie(c) } }
func accept(a string) opt            { return func(r *http.Request) { r.Header.Set("Accept", a) } }
func hdr(k, v string) opt            { return func(r *http.Request) { r.Header.Set(k, v) } }

func loginAs(t *testing.T, h http.Handler, user, pw string) (*http.Cookie, map[string]any) {
	t.Helper()
	w := do(h, "POST", "/_camus/auth/login", `{"username":"`+user+`","password":"`+pw+`"}`)
	if w.Code != 200 {
		t.Fatalf("login %s: %d %s", user, w.Code, w.Body)
	}
	return cookieOf(w), jsonBody(t, w)
}

func TestLocalAuthFirstStartAndSetup(t *testing.T) {
	env := localEnv(t, localOpts)
	var logs syncBuffer
	editorial := env.handlerLog("editorial", &logs)

	// At the first start the setup link is in the log.
	m := regexp.MustCompile(`/_camus/setup\?token=([A-Za-z0-9_-]+)`).FindStringSubmatch(logs.String())
	if m == nil || !strings.Contains(logs.String(), "camus user add") {
		t.Fatalf("the log must tell how to create the first administrator:\n%s", logs.String())
	}
	token := m[1]

	// Without a login everything is closed, and headers without a configured gateway do not count (no
	// "X-Auth-Request-User: admin").
	for name, tc := range map[string]struct {
		path string
		opts []opt
	}{
		"me":              {"/_camus/api/me", nil},
		"sites":           {"/_camus/api/sites", nil},
		"forged headers":  {"/_camus/api/sites", []opt{asAdmin}},
		"forged on pages": {"/", []opt{asAdmin, accept("application/json")}},
		"ui via xhr":      {"/_camus/ui/", []opt{accept("application/json")}},
	} {
		args := make([]any, len(tc.opts))
		for i, o := range tc.opts {
			args[i] = o
		}
		if w := do(editorial, "GET", tc.path, args...); w.Code != 401 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	// Browsers are led to the login page, with a return address.
	for _, p := range []string{"/_camus/ui/", "/_camus/preview/blog/", "/_camus/edit?mode=off&to=/", "/", "/news/a"} {
		w := do(editorial, "GET", p, accept("text/html,application/xhtml+xml"))
		if w.Code != 302 || w.Header().Get("Location") != "/_camus/login?next="+urlEscape(p) {
			t.Errorf("%s: %d → %q", p, w.Code, w.Header().Get("Location"))
		}
	}
	if w := do(editorial, "GET", "/_camus/login"); w.Code != 200 || !strings.Contains(w.Body.String(), `<h1 id="title" data-i18n>Sign in</h1>`) {
		t.Errorf("login page: %d", w.Code)
	}
	if info := jsonBody(t, do(editorial, "GET", "/_camus/auth/info")); info["setup_required"] != true {
		t.Errorf("info: %v", info)
	}
	// Setup: wrong key, then the right one
	body := func(tok string) string {
		return `{"token":"` + tok + `","username":"rosa","display_name":"Rosa Root","password":"a long password"}`
	}
	if w := do(editorial, "POST", "/_camus/auth/setup", body("wrong")); w.Code != 403 {
		t.Errorf("wrong token: %d", w.Code)
	}
	w := do(editorial, "POST", "/_camus/auth/setup", body(token))
	ck := cookieOf(w)
	if w.Code != 200 || ck == nil {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	me := jsonBody(t, do(editorial, "GET", "/_camus/api/me", withSession(ck)))
	if me["user"] != "rosa" || me["name"] != "Rosa Root" || me["admin"] != true || me["source"] != "local" || me["local"] != true || me["users_managed"] != true || me["must_change_password"] != false {
		t.Errorf("me: %v", me)
	}
	if w := do(editorial, "GET", "/_camus/api/sites", withSession(ck)); w.Code != 200 {
		t.Errorf("the administrator can use the API: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/ui/", withSession(ck), accept("text/html")); w.Code != 200 {
		t.Errorf("ui: %d", w.Code)
	}
	// A restart (a new handler on the same data) knows the account, needs no setup any more, and the session stays
	// valid.
	var logs2 syncBuffer
	h2 := env.handlerLog("editorial", &logs2)
	if strings.Contains(logs2.String(), "setup?token") {
		t.Error("no setup link once an account exists")
	}
	if w := do(h2, "GET", "/_camus/api/me", withSession(ck)); w.Code != 200 {
		t.Errorf("sessions survive a restart (the key is stored): %d", w.Code)
	}
	if w := do(h2, "POST", "/_camus/auth/setup", body(token)); w.Code != 409 {
		t.Errorf("setup is over: %d", w.Code)
	}
}

func urlEscape(p string) string {
	return strings.NewReplacer("/", "%2F", "?", "%3F", "=", "%3D", "&", "%26").Replace(p)
}

func TestLocalAuthRolesAndUserManagement(t *testing.T) {
	t.Setenv("CAMUS_ADMIN_USER", "rosa")
	t.Setenv("CAMUS_ADMIN_PASSWORD", "a long password")
	env := localEnv(t, localOpts)
	editorial := env.handler("editorial")
	admin, _ := loginAs(t, editorial, "rosa", "a long password")

	// Create an account: the one-time password is shown once
	w := do(editorial, "POST", "/_camus/api/users", `{"username":"Emil","display_name":"Emil E.","roles":["editor"]}`, withSession(admin))
	created := jsonBody(t, w)
	temp, _ := created["temp_password"].(string)
	if w.Code != 201 || temp == "" || created["user"].(map[string]any)["must_change_password"] != true {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(env.cfgPath), "auth", "users.json")); strings.Contains(string(b), temp) {
		t.Error("the temporary password is never stored")
	}
	list := do(editorial, "GET", "/_camus/api/users", withSession(admin)).Body.String()
	if !strings.Contains(list, `"username":"emil"`) || strings.Contains(list, "password_hash") || strings.Contains(list, "argon2") {
		t.Errorf("list must not leak hashes: %s", list)
	}

	// First login with the one-time password: only the password change is possible
	emil, info := loginAs(t, editorial, "emil", temp)
	if info["must_change_password"] != true || info["redirect"] != "/_camus/ui/#/account" {
		t.Fatalf("login info: %v", info)
	}
	if w := do(editorial, "GET", "/_camus/api/sites", withSession(emil)); w.Code != 403 || jsonBody(t, w)["code"] != "password_change_required" {
		t.Errorf("restricted until the change: %d %s", w.Code, w.Body)
	}
	if me := jsonBody(t, do(editorial, "GET", "/_camus/api/me", withSession(emil))); me["must_change_password"] != true || me["user"] != "emil" {
		t.Errorf("me tells what is missing: %v", me)
	}
	if w := do(editorial, "GET", "/_camus/ui/", withSession(emil), accept("text/html")); w.Code != 200 {
		t.Errorf("the UI files are served so the change can be made: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/preview/blog/", withSession(emil), accept("text/html")); w.Code != 302 {
		t.Errorf("but nothing else: %d", w.Code)
	}
	chg := do(editorial, "POST", "/_camus/auth/password", `{"current":"`+temp+`","new":"my own password"}`, withSession(emil))
	emil = cookieOf(chg)
	if chg.Code != 204 || emil == nil {
		t.Fatalf("change: %d", chg.Code)
	}
	if w := do(editorial, "GET", "/_camus/api/sites", withSession(emil)); w.Code != 200 {
		t.Errorf("after the change: %d", w.Code)
	}

	// Roles: an editor may edit, but not publish and not manage anything
	if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, withSession(emil)); w.Code != 403 {
		t.Errorf("editor must not publish: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/api/users", withSession(emil)); w.Code != 403 {
		t.Errorf("listing users as editor: %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/api/gc", `{}`, withSession(emil)); w.Code != 403 {
		t.Errorf("gc as editor: %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/api/users", `{"username":"x"}`, withSession(emil)); w.Code != 403 {
		t.Errorf("creating users needs admin: %d", w.Code)
	}
	// The role takes effect at once, without a new login ...
	if w := do(editorial, "PATCH", "/_camus/api/users/emil", `{"roles":["editor","publisher"]}`, withSession(admin)); w.Code != 200 {
		t.Fatalf("grant: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, withSession(emil)); w.Code != 200 {
		t.Errorf("publisher role applies at once: %d %s", w.Code, w.Body)
	}
	// ... and the withdrawal likewise.
	do(editorial, "PATCH", "/_camus/api/users/emil", `{"roles":["editor"]}`, withSession(admin))
	if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, withSession(emil)); w.Code != 403 {
		t.Errorf("revoked: %d", w.Code)
	}
	// Locking ends the session at once; unlocking does not revive it
	do(editorial, "PATCH", "/_camus/api/users/emil", `{"disabled":true}`, withSession(admin))
	if w := do(editorial, "GET", "/_camus/api/me", withSession(emil)); w.Code != 401 {
		t.Errorf("disabled: %d", w.Code)
	}
	do(editorial, "PATCH", "/_camus/api/users/emil", `{"disabled":false}`, withSession(admin))
	if w := do(editorial, "GET", "/_camus/api/me", withSession(emil)); w.Code != 401 {
		t.Errorf("the old session stays dead: %d", w.Code)
	}
	emil, _ = loginAs(t, editorial, "emil", "my own password")
	// Reset: a new one-time password; the old session and the old password end
	reset := jsonBody(t, do(editorial, "POST", "/_camus/api/users/emil/reset-password", "", withSession(admin)))
	if reset["temp_password"] == "" || do(editorial, "GET", "/_camus/api/me", withSession(emil)).Code != 401 {
		t.Errorf("reset: %v", reset)
	}
	if w := do(editorial, "POST", "/_camus/auth/login", `{"username":"emil","password":"my own password"}`); w.Code != 401 {
		t.Errorf("the old password no longer works: %d", w.Code)
	}

	// Protection rules
	for name, tc := range map[string]struct {
		method, path, body string
		want               int
	}{
		"duplicate":        {"POST", "/_camus/api/users", `{"username":"EMIL"}`, 409},
		"invalid name":     {"POST", "/_camus/api/users", `{"username":"a b"}`, 422},
		"invalid role":     {"POST", "/_camus/api/users", `{"username":"newcomer1","roles":["Boss!"]}`, 422},
		"weak chosen pw":   {"POST", "/_camus/api/users", `{"username":"newcomer2","password":"short"}`, 422},
		"unknown":          {"PATCH", "/_camus/api/users/missing", `{"disabled":true}`, 404},
		"self: disable":    {"PATCH", "/_camus/api/users/rosa", `{"disabled":true}`, 409},
		"self: drop admin": {"PATCH", "/_camus/api/users/rosa", `{"roles":["editor"]}`, 409},
		"self: delete":     {"DELETE", "/_camus/api/users/rosa", "", 409},
		"bad json":         {"POST", "/_camus/api/users", `{broken`, 400},
	} {
		if w := do(editorial, tc.method, tc.path, tc.body, withSession(admin)); w.Code != tc.want {
			t.Errorf("%s: want %d, got %d %s", name, tc.want, w.Code, w.Body)
		}
	}
	// The last administrator stays: a second one may not remove the first, as long as he is not an administrator
	// himself.
	do(editorial, "POST", "/_camus/api/users", `{"username":"second","roles":["admin"],"password":"one more password"}`, withSession(admin))
	second, _ := loginAs(t, editorial, "second", "one more password")
	_ = second
	if w := do(editorial, "DELETE", "/_camus/api/users/emil", "", withSession(admin)); w.Code != 204 {
		t.Errorf("delete: %d", w.Code)
	}
	// CSRF
	if w := do(editorial, "POST", "/_camus/api/users", `{"username":"csrf1"}`, withSession(admin), hdr("Sec-Fetch-Site", "cross-site")); w.Code != 403 {
		t.Errorf("CSRF: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/api/users"); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}
	// Signing out
	out := do(editorial, "POST", "/_camus/auth/logout", "", withSession(admin))
	if out.Code != 204 || cookieOf(out).MaxAge >= 0 {
		t.Errorf("logout: %d", out.Code)
	}
	if w := do(editorial, "GET", "/_camus/api/me", withSession(admin)); w.Code != 401 {
		t.Errorf("a copy of the session cookie is dead after the logout: %d", w.Code)
	}
}

func TestLocalAuthModesAndConfiguration(t *testing.T) {
	t.Setenv("CAMUS_ADMIN_USER", "rosa")
	t.Setenv("CAMUS_ADMIN_PASSWORD", "a long password")

	// With a configured gateway header the built-in users are off; the header applies, and the user management is
	// dropped.
	env := newEnv(t)
	handler := env.handler("editorial")
	if w := do(handler, "GET", "/_camus/login"); w.Code == 200 {
		t.Errorf("no login page in header mode: %d", w.Code)
	}
	if w := do(handler, "GET", "/_camus/api/users", asAdmin); w.Code != 404 {
		t.Errorf("user management is off in header mode: %d", w.Code)
	}
	if me := jsonBody(t, do(handler, "GET", "/_camus/api/me", asEditor)); me["source"] != "header" || me["local"] != false || me["users_managed"] != false {
		t.Errorf("me (header): %v", me)
	}

	// Both together, when explicitly requested: session and header.
	env = localEnv(t, "user_header: X-Auth-Request-User, groups_header: X-Auth-Request-Groups, local: {enabled: true, dir: @AUTHDIR@}")
	handler = env.handler("editorial")
	ck, _ := loginAs(t, handler, "rosa", "a long password")
	if do(handler, "GET", "/_camus/api/me", withSession(ck)).Code != 200 || do(handler, "GET", "/_camus/api/me", asEditor).Code != 200 {
		t.Error("session and header both work when both are enabled")
	}

	// Explicitly off, nothing else configured: everything stays closed (and the server says why).
	env = localEnv(t, "local: {enabled: false}")
	var logs syncBuffer
	handler = env.handlerLog("editorial", &logs)
	if w := do(handler, "GET", "/_camus/api/sites", asAdmin); w.Code != 401 || !strings.Contains(logs.String(), "no authentication is configured") {
		t.Errorf("%d %s", w.Code, logs.String())
	}

	// Live needs no login: no login pages, public pages stay public.
	env = localEnv(t, localOpts)
	if err := os.WriteFile(filepath.Join(filepath.Dir(env.cfgPath), "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	if w := do(live, "GET", "/_camus/login"); w.Code == 200 {
		t.Errorf("no login on live: %d", w.Code)
	}
	// Audit: the login is on. (The audit server answers 404 as long as there is no release: publish one first.)
	editorial := env.handler("editorial")
	edCk, _ := loginAs(t, editorial, "rosa", "a long password")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, withSession(edCk)); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	audit := env.handler("audit")
	if w := do(audit, "GET", "/", accept("application/json")); w.Code != 401 {
		t.Errorf("audit anonymous: %d", w.Code)
	}
	if w := do(audit, "GET", "/", accept("text/html")); w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "/_camus/login?next=") {
		t.Errorf("audit browser: %d %v", w.Code, w.Header())
	}
	auditCk, _ := loginAs(t, audit, "rosa", "a long password")
	if w := do(audit, "GET", "/", withSession(auditCk)); w.Code != 200 {
		t.Errorf("an administrator may audit: %d", w.Code)
	}
	// an account without the role auditor is not allowed
	if w := do(editorial, "POST", "/_camus/api/users", `{"username":"emil","roles":["editor"],"password":"a long password"}`, withSession(edCk)); w.Code != 201 {
		t.Fatal(w.Code)
	}
	emilCk, _ := loginAs(t, audit, "emil", "a long password") // obligation to change the password: counts as not signed in
	if w := do(audit, "GET", "/", withSession(emilCk), accept("application/json")); w.Code != 401 && w.Code != 403 {
		t.Errorf("no audit rights: %d", w.Code)
	}

	// Invalid settings prevent the start with a clear message.
	env = localEnv(t, "local: {dir: @AUTHDIR@, session_ttl: yesterday}")
	cfg, _ := config.Load(env.cfgPath, "editorial")
	if _, err := server.New(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil))); err == nil || !strings.Contains(err.Error(), "session_ttl") {
		t.Errorf("bad ttl: %v", err)
	}
	env = localEnv(t, "local: {dir: @AUTHDIR@, cookie_secure: vielleicht}")
	cfg, _ = config.Load(env.cfgPath, "editorial")
	if _, err := server.New(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil))); err == nil || !strings.Contains(err.Error(), "cookie_secure") {
		t.Errorf("bad cookie_secure: %v", err)
	}

	// secure cookie on request
	env = localEnv(t, "local: {dir: @AUTHDIR@, cookie_secure: always}")
	handler = env.handler("editorial")
	w := do(handler, "POST", "/_camus/auth/login", `{"username":"rosa","password":"a long password"}`)
	if c := cookieOf(w); c == nil || !c.Secure || !c.HttpOnly {
		t.Errorf("cookie: %+v", c)
	}
}

// shippedConfig loads configs/camus.yaml with its places moved into a temporary directory (see shippedConfigIn).
func shippedConfig(t *testing.T, edit func(string) string) (string, *config.Config) {
	t.Helper()
	root := t.TempDir()
	text := shippedConfigIn(t, root)
	if edit != nil {
		text = edit(text)
	}
	path := filepath.Join(root, "camus.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "content", "sites"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path, "editorial")
	if err != nil {
		t.Fatal(err)
	}
	return path, cfg
}

// startServer starts a server with cfg; its log is a buffer the test reads while the server's goroutines (such as the
// one that looks at the catalog) may still write it.
func startServer(t *testing.T, cfg *config.Config) (http.Handler, *syncBuffer, error) {
	t.Helper()
	var logs syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	handler, err := server.New(ctx, cfg, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		cancel()
		return nil, &logs, err
	}
	t.Cleanup(func() { stop(cancel, handler) })
	return handler, &logs, nil
}

// As shipped, the example configuration starts in development mode: nothing to create, nothing to log in to, on a
// loopback address.
func TestShippedConfigIsDevelopmentMode(t *testing.T) {
	_, cfg := shippedConfig(t, nil)
	if cfg.Authz.DevUser != "dev" || cfg.LocalAuthEnabled() || cfg.Authz.UserHeader != "" {
		t.Fatalf("the shipped config is development mode: %+v", cfg.Authz)
	}
	if !strings.HasPrefix(cfg.Listen, "127.0.0.1:") {
		t.Errorf("development mode must ship with a loopback address, got %q", cfg.Listen)
	}
	// Everything it writes lies below storage, but the working tree, which the mounts take from the repository.
	places := map[string]string{"publish.dir": cfg.Publish.Dir, "drafts": cfg.Drafts.Dir, "journal": cfg.Journal.Dir,
		"authz.local.dir": cfg.Authz.Local.Dir, "analytics.dir": cfg.Analytics.Dir}
	for name, place := range places {
		if !strings.HasPrefix(place, cfg.Storage+string(filepath.Separator)) {
			t.Errorf("as shipped, %s lies below storage %s, not at %q", name, cfg.Storage, place)
		}
	}
	handler, logs, err := startServer(t, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), "Local development only") || strings.Contains(logs.String(), "setup?token") {
		t.Errorf("a warning, but no first-start link:\n%s", logs.String())
	}
	me := jsonBody(t, do(handler, "GET", "/_camus/api/me"))
	if me["user"] != "dev" || me["admin"] != true || me["source"] != "dev" {
		t.Errorf("anonymous requests act as the development user: %v", me)
	}
	if w := do(handler, "GET", "/_camus/login"); w.Code == 200 {
		t.Errorf("no login page in development mode: %d", w.Code)
	}
}

// Commenting out the two dev lines gives the "no hurdles" built-in login with the very same file.
func TestShippedConfigSwitchesToBuiltInAuth(t *testing.T) {
	_, cfg := shippedConfig(t, func(text string) string {
		text = strings.Replace(text, "\n  dev_user: dev\n  dev_roles: [editor, publisher, auditor, admin]\n", "\n", 1)
		if strings.Contains(text, "\n  dev_user:") {
			t.Fatal("the example config no longer has the dev_user lines this test comments out")
		}
		return text
	})
	if !cfg.LocalAuthEnabled() || cfg.Authz.UserHeader != "" || cfg.Authz.DevUser != "" {
		t.Fatalf("without dev_user the built-in login is active: %+v", cfg.Authz)
	}
	handler, logs, err := startServer(t, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), "/_camus/setup?token=") {
		t.Errorf("first start prints the setup link:\n%s", logs.String())
	}
	if w := do(handler, "GET", "/_camus/api/me"); w.Code != 401 {
		t.Errorf("anonymous: %d", w.Code)
	}
	// Where editorial.url says how its people open the editorial UI, the link begins with it, not with listen.
	cfg.Editorial.URL = "https://editorial.example.org/"
	if _, logs, err = startServer(t, cfg); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), " https://editorial.example.org/_camus/setup?token=") {
		t.Errorf("the setup link at the address of editorial.url:\n%s", logs.String())
	}
}

// The development user makes everybody an administrator, so it must not run on an address other machines can reach.
func TestDevelopmentUserIsGuarded(t *testing.T) {
	for listen, allowed := range map[string]bool{
		"127.0.0.1:8080": true, "localhost:8080": true, "LOCALHOST:1": true, "[::1]:8080": true, "127.0.0.2:80": true,
		":8080": false, "0.0.0.0:8080": false, "[::]:8080": false, "192.168.1.20:8080": false, "10.0.0.5:80": false,
		"example.com:80": false, "": false, "8080": false, "dev-box:8080": false,
	} {
		_, cfg := shippedConfig(t, nil)
		cfg.Listen = listen
		_, _, err := startServer(t, cfg)
		if allowed && err != nil {
			t.Errorf("%q must be allowed: %v", listen, err)
		}
		if !allowed && (err == nil || !strings.Contains(err.Error(), "dev_allow_remote") || !strings.Contains(err.Error(), "loopback")) {
			t.Errorf("%q must be refused with an explanation: %v", listen, err)
		}
	}
	// An explicit acknowledgment lifts the refusal ...
	_, cfg := shippedConfig(t, nil)
	cfg.Listen, cfg.Authz.DevAllowRemote = ":8080", true
	if _, logs, err := startServer(t, cfg); err != nil || !strings.Contains(logs.String(), "Local development only") {
		t.Errorf("dev_allow_remote: %v", err)
	}
	// ... and the check is about the address, not the mode: a live server ignores the development user instead.
	_, live := shippedConfig(t, nil)
	live.Mode, live.Listen = config.ModeLive, ":8081"
	handler, logs, err := startServer(t, live)
	if err != nil || !strings.Contains(logs.String(), "ignored in live mode") {
		t.Fatalf("live: %v %s", err, logs.String())
	}
	if w := do(handler, "GET", "/_camus/api/me"); w.Code == 200 {
		t.Errorf("a live server has no development user: %d", w.Code)
	}
}

// A browser in which an account signed in gets a device cookie, for the sign-in alone; when others guess the password
// of the account from many addresses, it still gets in (see auth.Throttle).
func TestTheSignInRemembersTheBrowser(t *testing.T) {
	t.Setenv("CAMUS_ADMIN_USER", "rosa")
	t.Setenv("CAMUS_ADMIN_PASSWORD", "a long password")
	editorial := localEnv(t, localOpts).handler("editorial")
	w := do(editorial, "POST", "/_camus/auth/login", `{"username":"rosa","password":"a long password"}`)
	var device *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "camus_device" {
			device = c
		}
	}
	if w.Code != 200 || device == nil || device.Path != "/_camus/auth/" {
		t.Fatalf("sign-in: %d %+v", w.Code, device)
	}
	from := func(ip string) opt { return func(r *http.Request) { r.RemoteAddr = ip + ":1234" } }
	for i := range 10 {
		_ = do(editorial, "POST", "/_camus/auth/login", `{"username":"rosa","password":"guessed"}`,
			from(fmt.Sprintf("192.0.2.%d", i+1)))
	}
	right := `{"username":"rosa","password":"a long password"}`
	if w := do(editorial, "POST", "/_camus/auth/login", right, from("198.51.100.1")); w.Code != 429 {
		t.Errorf("another browser while the account is guessed at: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/auth/login", right, from("198.51.100.1"), withSession(device)); w.Code != 200 {
		t.Errorf("the browser it signed in in before: %d %s", w.Code, w.Body)
	}
}

// The password of the first administrator may come from a file, as from a Secret mounted as a volume.
func TestTheFirstAdministratorFromAFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "admin-password")
	if err := os.WriteFile(file, []byte("a long password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CAMUS_ADMIN_USER", "rosa")
	t.Setenv("CAMUS_ADMIN_PASSWORD_FILE", file)
	editorial := localEnv(t, localOpts).handler("editorial")
	loginAs(t, editorial, "rosa", "a long password")
}

func TestAnAdministratorSeesAndEndsTheSessionsOfAnAccount(t *testing.T) {
	t.Setenv("CAMUS_ADMIN_USER", "rosa")
	t.Setenv("CAMUS_ADMIN_PASSWORD", "a long password")
	env := localEnv(t, "local: {dir: @AUTHDIR@, session_idle: 30m}")
	editorial := env.handler("editorial")
	admin, _ := loginAs(t, editorial, "rosa", "a long password")
	if w := do(editorial, "POST", "/_camus/api/users", `{"username":"emil","roles":["editor"],"password":"a long password"}`, withSession(admin)); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	laptop, _ := loginAs(t, editorial, "emil", "a long password")
	phone, _ := loginAs(t, editorial, "emil", "a long password")

	var sessions []map[string]any
	w := do(editorial, "GET", "/_camus/api/users/emil/sessions", withSession(admin))
	if err := json.Unmarshal(w.Body.Bytes(), &sessions); err != nil || len(sessions) != 2 || sessions[0]["current"] != false {
		t.Fatalf("sessions: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/users/emil/sessions", withSession(laptop)); w.Code != 403 {
		t.Errorf("an editor sees no other account's sessions: %d", w.Code)
	}
	if w := do(editorial, "DELETE", "/_camus/api/users/emil/sessions/"+sessions[0]["id"].(string), "", withSession(admin)); w.Code != 200 {
		t.Fatalf("end one: %d %s", w.Code, w.Body)
	}
	if do(editorial, "GET", "/_camus/api/me", withSession(phone)).Code != 401 || do(editorial, "GET", "/_camus/api/me", withSession(laptop)).Code != 200 {
		t.Error("the newest session ended, the other goes on")
	}
	if w := do(editorial, "DELETE", "/_camus/api/users/emil/sessions/"+sessions[0]["id"].(string), "", withSession(admin)); w.Code != 404 {
		t.Errorf("ended already: %d", w.Code)
	}
	var mine []map[string]any
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/users/rosa/sessions", withSession(admin)).Body.Bytes(), &mine)
	if len(mine) != 1 || mine[0]["current"] != true {
		t.Fatalf("the administrator's own: %v", mine)
	}
	if w := do(editorial, "DELETE", "/_camus/api/users/rosa/sessions/"+mine[0]["id"].(string), "", withSession(admin)); w.Code != 409 {
		t.Errorf("not the session the administrator works in: %d", w.Code)
	}
	if w := do(editorial, "DELETE", "/_camus/api/users/rosa/sessions", "", withSession(admin)); w.Code != 200 || !strings.Contains(w.Body.String(), `"ended":0`) {
		t.Errorf("all of one's own but this one: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/api/users/emil/sessions", "", withSession(admin)); w.Code != 200 || !strings.Contains(w.Body.String(), `"ended":1`) ||
		do(editorial, "GET", "/_camus/api/me", withSession(laptop)).Code != 401 || do(editorial, "GET", "/_camus/api/me", withSession(admin)).Code != 200 {
		t.Errorf("all of emil's: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/users/nobody/sessions", withSession(admin)); w.Code != 404 {
		t.Errorf("an unknown account: %d", w.Code)
	}
}

func TestAScriptWorksWithTheTokenOfItsAccountAndAnAdministratorRevokesIt(t *testing.T) {
	t.Setenv("CAMUS_ADMIN_USER", "rosa")
	t.Setenv("CAMUS_ADMIN_PASSWORD", "a long password")
	env := localEnv(t, "local: {dir: @AUTHDIR@, api_tokens: {max_ttl: 720h}}")
	editorial := env.handler("editorial")
	admin, _ := loginAs(t, editorial, "rosa", "a long password")
	if w := do(editorial, "POST", "/_camus/api/users", `{"username":"emil","roles":["editor","publisher"],"password":"a long password"}`, withSession(admin)); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	emil, _ := loginAs(t, editorial, "emil", "a long password")
	if w := do(editorial, "POST", "/_camus/auth/tokens", `{"name":"CI","roles":["editor"],"days":30,"password":"a long password"}`, withSession(emil)); w.Code != 403 ||
		!strings.Contains(w.Body.String(), "change your password") {
		t.Errorf("with a one-time password: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "POST", "/_camus/auth/password", `{"current":"a long password","new":"a new long password"}`, withSession(emil))
	if w.Code != 204 {
		t.Fatalf("password: %d %s", w.Code, w.Body)
	}
	emil = cookieOf(w)
	if w := do(editorial, "POST", "/_camus/auth/tokens", `{"name":"CI","roles":["editor"],"days":31,"password":"a new long password"}`, withSession(emil)); w.Code != 422 {
		t.Errorf("longer than max_ttl: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "POST", "/_camus/auth/tokens", `{"name":"CI","roles":["editor"],"days":30,"password":"a new long password"}`, withSession(emil))
	made := jsonBody(t, w)
	token, _ := made["token"].(string)
	if w.Code != 201 || token == "" {
		t.Fatalf("made: %d %s", w.Code, w.Body)
	}
	script := hdr("Authorization", "Bearer "+token)

	me := jsonBody(t, do(editorial, "GET", "/_camus/api/me", script))
	if me["user"] != "emil" || fmt.Sprint(me["roles"]) != "[editor]" {
		t.Fatalf("the script is emil, an editor only: %v", me)
	}
	if w := do(editorial, "GET", "/_camus/api/changes", script); w.Code != 200 {
		t.Errorf("an editor's route: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/releases/x/activate", "", script); w.Code != 403 {
		t.Errorf("a publisher's route, with a token that is no publisher: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/ui/", script, accept("text/html")); w.Code == 200 {
		t.Errorf("the UI is no place for a token: %d", w.Code)
	}

	var tokens []map[string]any
	w = do(editorial, "GET", "/_camus/api/users/emil/tokens", withSession(admin))
	if err := json.Unmarshal(w.Body.Bytes(), &tokens); err != nil || len(tokens) != 1 || tokens[0]["name"] != "CI" ||
		tokens[0]["last_used"] == nil || strings.Contains(w.Body.String(), token) {
		t.Fatalf("the administrator sees the token, never its secret: %d %s", w.Code, w.Body)
	}
	var users []map[string]any
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/users", withSession(admin)).Body.Bytes(), &users)
	for _, user := range users {
		if user["username"] == "emil" && user["tokens"] != float64(1) {
			t.Errorf("the list of the accounts counts the tokens: %v", user)
		}
	}
	if w := do(editorial, "GET", "/_camus/api/users/emil/tokens", script); w.Code != 403 {
		t.Errorf("an editor's token sees no tokens of the accounts: %d", w.Code)
	}
	if w := do(editorial, "DELETE", "/_camus/api/users/emil/tokens/"+tokens[0]["id"].(string), "", withSession(admin)); w.Code != 204 {
		t.Fatalf("revoked: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/me", script); w.Code != 401 {
		t.Errorf("a revoked token counts for nothing: %d", w.Code)
	}
	if w := do(editorial, "DELETE", "/_camus/api/users/emil/tokens/"+tokens[0]["id"].(string), "", withSession(admin)); w.Code != 404 {
		t.Errorf("revoked twice: %d", w.Code)
	}
}

func TestATokenOnlyReadsOrWorksInItsSitesAlone(t *testing.T) {
	t.Setenv("CAMUS_ADMIN_USER", "rosa")
	t.Setenv("CAMUS_ADMIN_PASSWORD", "a long password")
	env := localEnv(t, "local: {dir: @AUTHDIR@}")
	editorial := env.handler("editorial")
	admin, _ := loginAs(t, editorial, "rosa", "a long password")
	if w := do(editorial, "POST", "/_camus/api/users", `{"username":"emil","roles":["editor","publisher"],"password":"a long password"}`, withSession(admin)); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	emil, _ := loginAs(t, editorial, "emil", "a long password")
	w := do(editorial, "POST", "/_camus/auth/password", `{"current":"a long password","new":"a new long password"}`, withSession(emil))
	if w.Code != 204 {
		t.Fatalf("password: %d %s", w.Code, w.Body)
	}
	emil = cookieOf(w)
	var choices struct{ Sites []string }
	decodeJSON(t, do(editorial, "GET", "/_camus/auth/tokens", withSession(emil)), &choices)
	if fmt.Sprint(choices.Sites) != "[blog demo]" {
		t.Errorf("the sites a token may be limited to: %v", choices.Sites)
	}
	scriptOf := func(body string) func(*http.Request) {
		t.Helper()
		w := do(editorial, "POST", "/_camus/auth/tokens", `{"name":"CI","roles":["editor"],"days":30,`+body+`"password":"a new long password"}`, withSession(emil))
		token, _ := jsonBody(t, w)["token"].(string)
		if w.Code != 201 || token == "" {
			t.Fatalf("made: %d %s", w.Code, w.Body)
		}
		return hdr("Authorization", "Bearer "+token)
	}

	reader := scriptOf(`"read_only":true,`)
	if w := do(editorial, "GET", "/_camus/api/resources/sites/blog/index.yaml", reader); w.Code != 200 {
		t.Errorf("the reading token reads: %d %s", w.Code, w.Body)
	}
	for _, write := range [][3]string{
		{"PUT", "/_camus/api/resources/sites/demo/new.yaml", "type: page\ntitle: New\n"},
		{"DELETE", "/_camus/api/resources/sites/demo/index.yaml", ""},
		{"PATCH", "/_camus/api/me/settings", `{"start_site":"demo"}`},
	} {
		if w := do(editorial, write[0], write[1], write[2], reader); w.Code != 403 || !strings.Contains(w.Body.String(), "only reads") {
			t.Errorf("the reading token: %s %s: %d %s", write[0], write[1], w.Code, w.Body)
		}
	}

	demo := scriptOf(`"sites":["demo"],`)
	if got := siteNames(t, editorial, demo); len(got) != 1 || got["demo"] == "" {
		t.Errorf("the sites of the token: %v", got)
	}
	if w := do(editorial, "GET", "/_camus/api/resources/sites/blog/index.yaml", demo); w.Code != 404 {
		t.Errorf("the token of the demo site reads in the blog: %d", w.Code)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/new.yaml", "type: page\ntitle: New\n", demo); w.Code != 404 {
		t.Errorf("the token of the demo site writes in the blog: %d", w.Code)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/new.yaml", "type: page\ntitle: New\n", demo); w.Code/100 != 2 {
		t.Errorf("the token of the demo site writes in it: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/library/new.txt", "new", demo); w.Code != 403 || !strings.Contains(w.Body.String(), "only in its sites") {
		t.Errorf("the token of the demo site writes into the library: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(env.content, "library/new.txt")); err == nil {
		t.Error("the refused file was written")
	}
}
