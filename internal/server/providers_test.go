package server_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/camus-cms/camus/internal/auth/oidc" // the types google and oidc, as in package app
	"github.com/camus-cms/camus/internal/auth/oidc/oidctest"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/server"
)

// idp is a small OpenID Connect service: it signs in whoever the test names next (it checks nothing the oidc package's
// own tests check).
type idp struct {
	srv   *httptest.Server
	key   oidctest.Key
	mu    sync.Mutex
	nonce string
	who   map[string]any
}

func newIDP(t *testing.T) *idp {
	i := &idp{key: oidctest.EC("idp", "ES256")}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": i.srv.URL, "authorization_endpoint": i.srv.URL + "/authorize", "token_endpoint": i.srv.URL + "/token",
			"jwks_uri": i.srv.URL + "/keys",
		})
	})
	mux.Handle("GET /keys", oidctest.NewKeys(i.key))
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, _ *http.Request) {
		i.mu.Lock()
		defer i.mu.Unlock()
		claims := map[string]any{"iss": i.srv.URL, "aud": "camus", "exp": time.Now().Add(time.Minute).Unix(), "nonce": i.nonce}
		for k, v := range i.who {
			claims[k] = v
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": i.key.Sign(claims)})
	})
	i.srv = httptest.NewServer(mux)
	t.Cleanup(i.srv.Close)
	return i
}

// signIn goes through the whole sign-in as the person, and returns the answer of the callback.
func (i *idp) signIn(t *testing.T, handler http.Handler, who map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	start := do(handler, "GET", "/_camus/auth/club/start?next=%2F_camus%2Fui%2F")
	loc, err := url.Parse(start.Header().Get("Location"))
	if start.Code != http.StatusFound || err != nil {
		t.Fatalf("start: %d %s", start.Code, start.Body)
	}
	i.mu.Lock()
	i.nonce, i.who = loc.Query().Get("nonce"), who
	i.mu.Unlock()
	var flow *http.Cookie
	for _, c := range start.Result().Cookies() {
		if c.Name == "camus_signin_club" {
			flow = c
		}
	}
	if redirect := loc.Query().Get("redirect_uri"); redirect != "http://demo.test/_camus/auth/club/callback" {
		t.Errorf("redirect URI: %s", redirect)
	}
	return do(handler, "GET", "/_camus/auth/club/callback?code=c&state="+url.QueryEscape(loc.Query().Get("state")), withSession(flow))
}

func TestPeopleSignInThroughAProviderAndTheAdministratorGivesThemRoles(t *testing.T) {
	t.Setenv("CAMUS_ADMIN_USER", "rosa")
	t.Setenv("CAMUS_ADMIN_PASSWORD", "a long password")
	t.Setenv("CAMUS_TEST_SECRET", "secret")
	service := newIDP(t)
	env := localEnv(t, localOpts+", providers: [{name: club, type: oidc, title: Club, issuer: '"+service.srv.URL+
		"', client_id: camus, client_secret_env: CAMUS_TEST_SECRET, domains: [culture.example], accounts: domain}]")
	editorial := env.handler("editorial")

	info := jsonBody(t, do(editorial, "GET", "/_camus/auth/info"))
	if list, _ := info["providers"].([]any); len(list) != 3 || list[2].(map[string]any)["title"] != "Club" {
		t.Fatalf("info: %v", info)
	}
	// Somebody of the domain signs in: an account without roles, which may do nothing yet.
	w := service.signIn(t, editorial, map[string]any{"sub": "v-1", "email": "lea@culture.example", "email_verified": true, "name": "Lea"})
	lea := cookieOf(w)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/_camus/ui/" || lea == nil {
		t.Fatalf("sign-in: %d %s", w.Code, w.Header().Get("Location"))
	}
	me := jsonBody(t, do(editorial, "GET", "/_camus/api/me", withSession(lea)))
	if me["user"] != "lea" || me["local"] != true || me["password"] != false || len(me["roles"].([]any)) != 0 ||
		me["sign_in"].(map[string]any)["title"] != "Club" {
		t.Errorf("me: %v", me)
	}
	if w := do(editorial, "GET", "/_camus/api/sites", withSession(lea)); w.Code != 403 {
		t.Errorf("without a role: %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/auth/password", `{"current":"x","new":"a new password"}`, withSession(lea)); w.Code != 403 {
		t.Errorf("there is no password to change: %d", w.Code)
	}
	// The administrator sees the account and gives it the role "editor": it applies at once.
	admin, _ := loginAs(t, editorial, "rosa", "a long password")
	if me := jsonBody(t, do(editorial, "GET", "/_camus/api/me", withSession(admin))); me["password"] != true || me["sign_in"].(map[string]any)["provider"] != "password" {
		t.Errorf("me of the administrator: %v", me)
	}
	var users []map[string]any
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/users", withSession(admin)).Body.Bytes(), &users)
	var found map[string]any
	for _, u := range users {
		if u["username"] == "lea" {
			found = u
		}
	}
	if found == nil || found["email"] != "lea@culture.example" || found["password"] != false ||
		found["providers"].([]any)[0].(map[string]any)["linked"] != true {
		t.Fatalf("users: %v", users)
	}
	if w := do(editorial, "PATCH", "/_camus/api/users/lea", `{"roles":["editor"]}`, withSession(admin)); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := do(editorial, "GET", "/_camus/api/sites", withSession(lea)); w.Code != 200 {
		t.Errorf("with the role: %d", w.Code)
	}
	// Somebody of another domain ends on the login page with the reason.
	w = service.signIn(t, editorial, map[string]any{"sub": "v-2", "email": "max@other.example", "email_verified": true})
	if loc := w.Header().Get("Location"); w.Code != http.StatusSeeOther || !strings.HasPrefix(loc, "/_camus/login?") || !strings.Contains(loc, "error=not_allowed") || cookieOf(w) != nil {
		t.Errorf("another domain: %d %s", w.Code, loc)
	}

	// Invitations through the API: by e-mail address, without a password; only to providers that exist.
	w = do(editorial, "POST", "/_camus/api/users", `{"email":"Anna@Culture.example","roles":["editor"],"provider":"club"}`, withSession(admin))
	created := jsonBody(t, w)
	user, _ := created["user"].(map[string]any)
	if w.Code != 201 || created["temp_password"] != nil || user["username"] != "anna" || user["password"] != false ||
		user["providers"].([]any)[0].(map[string]any)["linked"] != false {
		t.Fatalf("invitation: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/users", `{"email":"x@culture.example","provider":"facebook"}`, withSession(admin)); w.Code != 422 ||
		jsonBody(t, w)["error"] != "There is no such way of signing in." {
		t.Errorf("unknown provider: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PATCH", "/_camus/api/users/rosa", `{"providers":["facebook"]}`, withSession(admin)); w.Code != 422 {
		t.Errorf("adding an unknown provider: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/users", `{"email":"lea@culture.example","provider":"club"}`, withSession(admin)); w.Code != 409 ||
		jsonBody(t, w)["error"] != "Another account has this e-mail address already." {
		t.Errorf("the same address twice: %d %s", w.Code, w.Body)
	}
	w = service.signIn(t, editorial, map[string]any{"sub": "v-3", "email": "anna@culture.example", "email_verified": true})
	anna := cookieOf(w)
	if anna == nil || do(editorial, "GET", "/_camus/api/sites", withSession(anna)).Code != 200 {
		t.Errorf("the invited account has its roles at the first sign-in: %d %s", w.Code, w.Header().Get("Location"))
	}
}

func TestProvidersNeedTheBuiltInUserManagementAndAKnownType(t *testing.T) {
	t.Setenv("CAMUS_TEST_SECRET", "secret")
	start := func(authz string) error {
		t.Helper()
		env := localEnv(t, authz)
		cfg, err := config.Load(env.cfgPath, "editorial")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		started, err := server.New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			cancel()
			return err
		}
		t.Cleanup(func() { stop(cancel, started) })
		return nil
	}
	google := "providers: [{name: google, type: google, client_id: camus, client_secret_env: CAMUS_TEST_SECRET}]"
	if err := start("user_header: X-Auth-Request-User, " + google); err == nil || !strings.Contains(err.Error(), "built-in user management, which is off") {
		t.Errorf("header mode: %v", err)
	}
	if err := start(localOpts + ", providers: [{name: fb, type: facebook}]"); err == nil || !strings.Contains(err.Error(), `unknown type "facebook" (known: google, oidc)`) {
		t.Errorf("unknown type: %v", err)
	}
	if err := start(localOpts + ", providers: [{name: google, type: google, client_id: camus, client_secret_env: CAMUS_NOT_SET}]"); err == nil ||
		!strings.Contains(err.Error(), "authz.providers[0] (google): client_secret_env: the environment variable CAMUS_NOT_SET is empty") {
		t.Errorf("missing secret: %v", err)
	}
	if err := start(localOpts + ", " + google); err != nil {
		t.Errorf("google starts without reaching Google: %v", err)
	}
}
