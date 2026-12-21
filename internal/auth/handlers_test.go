package auth

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

type rig struct {
	t   *testing.T
	s   *Service
	mux *http.ServeMux
}

func newRig(t *testing.T, trust bool) *rig {
	s, _, _ := newService(t, trust)
	mux := http.NewServeMux()
	s.Register(mux)
	return &rig{t: t, s: s, mux: mux}
}

func (g *rig) do(method, path, body string, mods ...func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.10:5555"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, m := range mods {
		m(r)
	}
	w := httptest.NewRecorder()
	g.mux.ServeHTTP(w, r)
	return w
}

func asJSON(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("not JSON (%d): %s", w.Code, w.Body)
	}
	return m
}

func sessionCookie(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == "camus_session" {
			return c
		}
	}
	return nil
}

func withCookie(c *http.Cookie) func(*http.Request) { return func(r *http.Request) { r.AddCookie(c) } }

func header(k, v string) func(*http.Request) { return func(r *http.Request) { r.Header.Set(k, v) } }

func fromIP(ip string) func(*http.Request) {
	return func(r *http.Request) { r.RemoteAddr = ip + ":1111" }
}

func TestPagesAreServedSafely(t *testing.T) {
	rig := newRig(t, false)
	for path, ct := range map[string]string{"/_camus/login": "text/html", "/_camus/setup": "text/html", "/_camus/auth/assets/login.js": "text/javascript", "/_camus/auth/assets/setup.js": "text/javascript", "/_camus/auth/assets/i18n.js": "text/javascript", "/_camus/auth/assets/theme.js": "text/javascript", "/_camus/auth/assets/auth.css": "text/css", "/_camus/auth/assets/favicon.svg": "image/svg+xml", "/_camus/auth/assets/favicon.png": "image/png", "/_camus/auth/assets/apple-touch-icon.png": "image/png"} {
		w := rig.do("GET", path, "")
		h := w.Header()
		if w.Code != 200 || !strings.HasPrefix(h.Get("Content-Type"), ct) || h.Get("Cache-Control") != "no-store" || h.Get("X-Frame-Options") != "DENY" ||
			!strings.Contains(h.Get("Content-Security-Policy"), "script-src 'self'") || !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
			strings.Contains(h.Get("Content-Security-Policy"), "unsafe-") || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %d %v", path, w.Code, h)
		}
	}
	// only the known files, no path tricks
	for _, p := range []string{"/_camus/auth/assets/unbekannt.js", "/_camus/auth/assets/login.html", "/_camus/auth/assets/..%2Flogin.html", "/_camus/auth/assets/%2e%2e%2fusers.json"} {
		if w := rig.do("GET", p, ""); w.Code != 404 && w.Code != 301 && w.Code != 400 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	if m := asJSON(t, rig.do("GET", "/_camus/auth/info", "")); m["local"] != true || m["setup_required"] != true {
		t.Errorf("info: %v", m)
	}
}

// The login pages show the icons of the editorial UI: copies, since every package embeds its own files.
func TestTheIconsAreTheOnesOfTheEditorialUI(t *testing.T) {
	for _, name := range []string{"favicon.svg", "favicon.png", "apple-touch-icon.png"} {
		ui, err := os.ReadFile("../ui/web/" + name)
		own, _ := fs.ReadFile(embedded, "web/"+name)
		if err != nil || string(own) != string(ui) {
			t.Errorf("web/%s differs from internal/ui/web/%s (%v)", name, name, err)
		}
	}
}

func TestSetupFlowOverHTTP(t *testing.T) {
	rig := newRig(t, false)
	tok := rig.s.SetupToken()
	body := func(token, user, pw string) string {
		b, _ := json.Marshal(map[string]string{"token": token, "username": user, "display_name": "Rosa", "password": pw})
		return string(b)
	}
	if w := rig.do("POST", "/_camus/auth/setup", body("wrong", "root", "a good password")); w.Code != 403 || !strings.Contains(asJSON(t, w)["error"].(string), "log of the server") {
		t.Errorf("wrong token: %d %s", w.Code, w.Body)
	}
	if w := rig.do("POST", "/_camus/auth/setup", body(tok, "root", "short")); w.Code != 422 || asJSON(t, w)["error"] != "The password needs at least 10 characters." {
		t.Errorf("weak: %d %s", w.Code, w.Body)
	}
	if w := rig.do("POST", "/_camus/auth/setup", body(tok, "x", "a good password")); w.Code != 422 || !strings.Contains(asJSON(t, w)["error"].(string), "3 to 40") {
		t.Errorf("bad name: %d %s", w.Code, w.Body)
	}
	w := rig.do("POST", "/_camus/auth/setup", body(tok, "Root", "a good password"))
	ck := sessionCookie(w)
	if w.Code != 200 || ck == nil || asJSON(t, w)["redirect"] != "/_camus/ui/" {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	if p := rig.s.Authenticate(func() *http.Request { r := httptest.NewRequest("GET", "/", nil); r.AddCookie(ck); return r }()); p == nil || p.User != "root" || p.Name != "Rosa" {
		t.Errorf("the setup logs the new administrator in: %+v", p)
	}
	if w := rig.do("POST", "/_camus/auth/setup", body(tok, "second", "a good password")); w.Code != 409 {
		t.Errorf("only once: %d", w.Code)
	}
	if m := asJSON(t, rig.do("GET", "/_camus/auth/info", "")); m["setup_required"] != false {
		t.Errorf("info after setup: %v", m)
	}
}

func TestLoginLogoutOverHTTP(t *testing.T) {
	rig := newRig(t, false)
	_, _, _ = rig.s.CreateUser(context.Background(), "t", NewUser{Username: "anna", Roles: []string{"editor"}, Password: "a good password"})
	login := func(user, pw, next string, mods ...func(*http.Request)) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]string{"username": user, "password": pw, "next": next})
		return rig.do("POST", "/_camus/auth/login", string(b), mods...)
	}
	// wrong and unknown: identical answer
	a, b := login("anna", "wrong", ""), login("nobody", "wrong", "")
	if a.Code != 401 || b.Code != 401 || a.Body.String() != b.Body.String() || sessionCookie(a) != nil {
		t.Errorf("must not reveal which names exist: %d %s / %d %s", a.Code, a.Body, b.Code, b.Body)
	}
	w := login("ANNA", "a good password", "/posts/x?a=1#b")
	ck := sessionCookie(w)
	if w.Code != 200 || ck == nil || !ck.HttpOnly || asJSON(t, w)["redirect"] != "/posts/x?a=1#b" || asJSON(t, w)["must_change_password"] != false {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	// Return address: only local targets, never the login pages themselves
	for next, want := range map[string]string{
		"": "/_camus/ui/", "/_camus/ui/#/media": "/_camus/ui/#/media", "//evil.example/x": "/_camus/ui/", "https://evil.example": "/_camus/ui/",
		"javascript:alert(1)": "/_camus/ui/", "/a\\b": "/_camus/ui/", "/a\r\nSet-Cookie: x=1": "/_camus/ui/", "/_camus/login?next=/x": "/_camus/ui/", "/_camus/auth/logout": "/_camus/ui/",
		"/" + strings.Repeat("a", 3000): "/_camus/ui/",
	} {
		if got := asJSON(t, login("anna", "a good password", next))["redirect"]; got != want {
			t.Errorf("next %q → %v, want %v", next[:min(len(next), 30)], got, want)
		}
	}
	// Logging out deletes the cookie.
	out := rig.do("POST", "/_camus/auth/logout", "", withCookie(ck))
	if c := sessionCookie(out); out.Code != 204 || c == nil || c.MaxAge >= 0 || c.Value != "" {
		t.Errorf("logout: %d %+v", out.Code, c)
	}
	if rig.s.Authenticate(func() *http.Request { r := httptest.NewRequest("GET", "/", nil); r.AddCookie(ck); return r }()) != nil {
		t.Error("the old cookie must not work after the logout, not even when somebody kept a copy")
	}
	// Incomplete and invalid requests
	if w := rig.do("POST", "/_camus/auth/login", "{broken"); w.Code != 400 {
		t.Errorf("bad json: %d", w.Code)
	}
	if w := rig.do("POST", "/_camus/auth/login", strings.Repeat("x", 20000)); w.Code != 400 {
		t.Errorf("oversized: %d", w.Code)
	}
	if w := rig.do("GET", "/_camus/auth/login", ""); w.Code != 405 {
		t.Errorf("login is POST only: %d", w.Code)
	}
}

func TestLoginIsProtectedAgainstCSRFAndBruteForce(t *testing.T) {
	rig := newRig(t, false)
	_, _, _ = rig.s.CreateUser(context.Background(), "t", NewUser{Username: "anna", Roles: []string{"editor"}, Password: "a good password"})
	good := `{"username":"anna","password":"a good password"}`
	// Login CSRF: a foreign page must not be able to log anybody into an account
	for name, mod := range map[string]func(*http.Request){
		"cross-site":     header("Sec-Fetch-Site", "cross-site"),
		"same-site":      header("Sec-Fetch-Site", "same-site"),
		"foreign Origin": header("Origin", "https://boese.example"),
		"null Origin":    header("Origin", "null"),
	} {
		if w := rig.do("POST", "/_camus/auth/login", good, mod); w.Code != 403 || sessionCookie(w) != nil {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	for name, mod := range map[string]func(*http.Request){"same-origin": header("Sec-Fetch-Site", "same-origin"), "own Origin": func(r *http.Request) { r.Header.Set("Origin", "http://"+r.Host) }, "curl": func(*http.Request) {}} {
		if w := rig.do("POST", "/_camus/auth/login", good, mod, fromIP("192.0.2.77")); w.Code != 200 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	// Brute force: after five failed attempts 429 with Retry-After, even for the right password
	bad := `{"username":"anna","password":"wrong"}`
	for i := 0; i < 5; i++ {
		rig.do("POST", "/_camus/auth/login", bad, fromIP("192.0.2.50"))
	}
	w := rig.do("POST", "/_camus/auth/login", good, fromIP("192.0.2.50"))
	if ra := w.Header().Get("Retry-After"); w.Code != 429 || ra == "" || !strings.Contains(asJSON(t, w)["error"].(string), "Too many attempts") || sessionCookie(w) != nil {
		t.Errorf("throttled: %d %v %s", w.Code, w.Header(), w.Body)
	}
	// Behind a proxy X-Forwarded-For counts (last entry), only when it is trusted.
	g2 := newRig(t, true)
	_, _, _ = g2.s.CreateUser(context.Background(), "t", NewUser{Username: "anna", Roles: []string{"editor"}, Password: "a good password"})
	for i := 0; i < 5; i++ {
		g2.do("POST", "/_camus/auth/login", bad, header("X-Forwarded-For", "6.6.6.6, 203.0.113.9"))
	}
	if w := g2.do("POST", "/_camus/auth/login", good, header("X-Forwarded-For", "1.1.1.1, 203.0.113.9")); w.Code != 429 {
		t.Errorf("the client cannot dodge the limit by forging the first entry: %d", w.Code)
	}
	if w := g2.do("POST", "/_camus/auth/login", good, header("X-Forwarded-For", "6.6.6.6, 203.0.113.10")); w.Code != 200 {
		t.Errorf("another real address is not affected: %d", w.Code)
	}
	// secure cookie behind a proxy with https
	if ck := sessionCookie(g2.do("POST", "/_camus/auth/login", good, header("X-Forwarded-Proto", "https"), header("X-Forwarded-For", "203.0.113.55"))); ck == nil || !ck.Secure {
		t.Errorf("secure cookie behind https: %+v", ck)
	}
}

func TestChangePasswordOverHTTP(t *testing.T) {
	rig := newRig(t, false)
	u, temp, _ := rig.s.CreateUser(context.Background(), "t", NewUser{Username: "newcomer", Roles: []string{"editor"}})
	if !u.MustChangePassword {
		t.Fatal("setup")
	}
	w := rig.do("POST", "/_camus/auth/login", `{"username":"newcomer","password":"`+temp+`"}`)
	ck := sessionCookie(w)
	if m := asJSON(t, w); m["must_change_password"] != true || m["redirect"] != "/_camus/ui/#/account" {
		t.Fatalf("a temporary password leads to the account page: %v", m)
	}
	change := func(cur, next string, mods ...func(*http.Request)) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]string{"current": cur, "new": next})
		return rig.do("POST", "/_camus/auth/password", string(b), mods...)
	}
	if w := change(temp, "a new long password"); w.Code != 401 {
		t.Errorf("needs a session: %d", w.Code)
	}
	if w := change("wrong", "a new long password", withCookie(ck)); w.Code != 403 || asJSON(t, w)["error"] != "The current password is wrong." {
		t.Errorf("wrong current: %d %s", w.Code, w.Body)
	}
	if w := change(temp, "short", withCookie(ck)); w.Code != 422 {
		t.Errorf("weak: %d", w.Code)
	}
	if w := change(temp, temp, withCookie(ck)); w.Code != 422 || !strings.Contains(asJSON(t, w)["error"].(string), "must differ") {
		t.Errorf("same: %d %s", w.Code, w.Body)
	}
	if w := change(temp, "a new long password", withCookie(ck), header("Sec-Fetch-Site", "cross-site")); w.Code != 403 {
		t.Errorf("CSRF: %d", w.Code)
	}
	ok := change(temp, "a new long password", withCookie(ck))
	fresh := sessionCookie(ok)
	if ok.Code != 204 || fresh == nil {
		t.Fatalf("change: %d", ok.Code)
	}
	requestWith := func(c *http.Cookie) *http.Request {
		x := httptest.NewRequest("GET", "/", nil)
		x.AddCookie(c)
		return x
	}
	if rig.s.Authenticate(requestWith(ck)) != nil {
		t.Error("the old session ended")
	}
	if p := rig.s.Authenticate(requestWith(fresh)); p == nil || p.MustChangePassword {
		t.Errorf("the user stays logged in with the new session and without restrictions: %+v", p)
	}
}

// The pages run under a strict CSP that jsdom does not enforce: so the source is checked statically.
func TestAuthPagesFollowTheContentSecurityPolicy(t *testing.T) {
	forbidden := map[string]*regexp.Regexp{
		"innerHTML": regexp.MustCompile(`\.(inner|outer)HTML|insertAdjacentHTML|document\.write`), "eval": regexp.MustCompile(`\beval\s*\(|new\s+Function\s*\(`),
		"inline event": regexp.MustCompile(`\son[a-z]+\s*=`), "style attribute": regexp.MustCompile(`\sstyle\s*=|setAttribute\(\s*['"]style`), "inline script": regexp.MustCompile(`(?s)<script(?:\s[^>]*)?>\s*[^<\s]`),
		"style element": regexp.MustCompile(`<style`), "javascript URL": regexp.MustCompile(`javascript:`), "external resource": regexp.MustCompile(`(src|href|url\()\s*=?\s*["']?https?://`),
	}
	count := 0
	err := fs.WalkDir(embedded, "web", func(filePath string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, _ := fs.ReadFile(embedded, filePath)
		count++
		if strings.HasSuffix(filePath, ".png") {
			return nil // an image, no source
		}
		for name, re := range forbidden {
			// The favicon is an image: its <style> only picks the colors for a dark tab bar, no style of a page.
			if name == "style element" && filePath == "web/favicon.svg" {
				continue
			}
			if re.Match(content) {
				t.Errorf("%s: %s is not allowed under the CSP", filePath, name)
			}
		}
		return nil
	})
	if err != nil || count != 12 {
		t.Errorf("expected 12 embedded files, found %d: %v", count, err)
	}
}

func TestIsLocalPath(t *testing.T) {
	for target, want := range map[string]bool{
		"/":                              true,
		"/posts/x?a=1#b":                 true,
		"/a b":                           true,
		"":                               false,
		"posts":                          false,
		"//evil.example":                 false,
		"https://evil":                   false,
		"/\\evil.example":                false,
		"/\t/evil.example":               false,
		"/\n/evil.example":               false,
		"/\r/evil.example":               false,
		"/x\x00":                         false,
		"/x\x7f":                         false,
		"/" + string(make([]byte, 2048)): false,
	} {
		if got := IsLocalPath(target); got != want {
			t.Errorf("IsLocalPath(%q) = %v, want %v", target[:min(len(target), 30)], got, want)
		}
	}
}
