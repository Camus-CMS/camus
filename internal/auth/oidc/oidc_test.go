package oidc

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/auth/oidc/oidctest"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/mail"
)

// service is an OpenID Connect service for the tests: discovery, the token endpoint (which checks code, secret,
// redirect URI and the PKCE verifier), an ID token with the claims the test sets, signed with its key, and the set of
// its keys.
type service struct {
	t    *testing.T
	srv  *httptest.Server
	keys *oidctest.Keys // the set at jwks_uri

	mu          sync.Mutex
	claims      map[string]any // the ID token; nonce, iss, aud, exp are filled in unless set
	challenge   string         // of the authorization request
	nonce       string
	redirect    string
	discoveries int
	issuer      string                      // what discovery names as the issuer (default: the address of the service)
	signer      oidctest.Key                // what signs the ID token
	sign        func(map[string]any) string // instead of the signer, to make a token of its own
	noKeys      bool                        // discovery names no jwks_uri
}

func newService(t *testing.T) *service {
	key := oidctest.RSA("k1")
	fake := &service{t: t, claims: map[string]any{}, signer: key, keys: oidctest.NewKeys(key)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		fake.mu.Lock()
		fake.discoveries++
		issuer, noKeys := fake.issuer, fake.noKeys
		fake.mu.Unlock()
		if issuer == "" {
			issuer = fake.srv.URL
		}
		doc := map[string]string{
			"issuer":                 issuer,
			"authorization_endpoint": fake.srv.URL + "/authorize?tenant=1",
			"token_endpoint":         fake.srv.URL + "/token",
			"jwks_uri":               fake.srv.URL + "/keys",
		}
		if noKeys {
			delete(doc, "jwks_uri")
		}
		_ = json.NewEncoder(w).Encode(doc)
	})
	mux.Handle("GET /keys", fake.keys)
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		_ = r.ParseForm()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		switch {
		case r.PostForm.Get("grant_type") != "authorization_code", r.PostForm.Get("code") != "the-code",
			r.PostForm.Get("client_id") != "camus", r.PostForm.Get("client_secret") != "secret",
			r.PostForm.Get("redirect_uri") != fake.redirect,
			base64.RawURLEncoding.EncodeToString(sum[:]) != fake.challenge:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant", "error_description": "no"})
			return
		}
		claims := map[string]any{
			"iss":   fake.srv.URL,
			"aud":   "camus",
			"exp":   time.Now().Add(5 * time.Minute).Unix(),
			"iat":   time.Now().Unix(),
			"nonce": fake.nonce,
		}
		for k, v := range fake.claims {
			claims[k] = v
		}
		token := fake.signer.Sign(claims)
		if fake.sign != nil {
			token = fake.sign(claims)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": token, "access_token": "x", "token_type": "Bearer"})
	})
	fake.srv = httptest.NewServer(mux)
	t.Cleanup(fake.srv.Close)
	return fake
}

func (s *service) set(claims map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claims = claims
}

// rig is the user management of Camus with one provider, and its routes.
type rig struct {
	t   *testing.T
	svc *auth.Service
	mux *http.ServeMux
	idp *service
}

func newRig(t *testing.T, entry string, policy ...auth.SignInPolicy) *rig {
	t.Helper()
	idp := newService(t)
	t.Setenv("CAMUS_TEST_SECRET", "secret")
	cfg := auth.Config{
		Dir: filepath.Join(t.TempDir(), "auth"),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if len(policy) > 0 {
		cfg.Policy = policy[0]
	}
	svc, err := auth.NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	entry = strings.ReplaceAll(entry, "@ISSUER@", idp.srv.URL)
	if err := svc.AddProviders(entries(t, entry)); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	svc.Register(mux)
	return &rig{t: t, svc: svc, mux: mux, idp: idp}
}

func entries(t *testing.T, src string) []authz.ProviderConfig {
	t.Helper()
	var policy authz.Policy
	if err := yaml.UnmarshalWithOptions([]byte(src), &policy, yaml.Strict()); err != nil {
		t.Fatal(err)
	}
	return policy.Providers
}

func (g *rig) get(target string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", target, nil)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	g.mux.ServeHTTP(w, r)
	return w
}

func cookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// begin starts a sign-in and plays the service: it notes challenge, nonce and redirect URI of the request. It returns
// the cookie of the flow and the state.
func (g *rig) begin(provider, next string) (*http.Cookie, url.Values) {
	g.t.Helper()
	w := g.get("/_camus/auth/" + provider + "/start?next=" + url.QueryEscape(next))
	loc, err := url.Parse(w.Header().Get("Location"))
	if w.Code != http.StatusFound || err != nil || !strings.HasPrefix(loc.String(), g.idp.srv.URL+"/authorize?") {
		g.t.Fatalf("start: %d %s", w.Code, w.Header().Get("Location"))
	}
	params := loc.Query()
	g.idp.mu.Lock()
	g.idp.challenge, g.idp.nonce, g.idp.redirect = params.Get("code_challenge"), params.Get("nonce"), params.Get("redirect_uri")
	g.idp.mu.Unlock()
	c := cookie(w, "camus_signin_"+provider)
	if c == nil || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/_camus/auth/"+provider+"/" || c.MaxAge != 600 {
		g.t.Fatalf("cookie of the flow: %+v", c)
	}
	return c, params
}

func (g *rig) finish(provider string, flow *http.Cookie, q url.Values) *httptest.ResponseRecorder {
	return g.get("/_camus/auth/"+provider+"/callback?"+q.Encode(), flow)
}

// refused returns the reason of a sign-in that ended on the login page.
func refused(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	loc, err := url.Parse(w.Header().Get("Location"))
	if w.Code != http.StatusSeeOther || err != nil || loc.Path != "/_camus/login" || cookie(w, "camus_session") != nil {
		t.Fatalf("not refused: %d %s", w.Code, w.Header().Get("Location"))
	}
	return loc.Query().Get("error")
}

const sso = `providers:
  - name: sso
    type: oidc
    title: Vereins-SSO
    issuer: "@ISSUER@"
    client_id: camus
    client_secret_env: CAMUS_TEST_SECRET
`

func TestSignInThroughTheServiceLinksTheInvitation(t *testing.T) {
	env := newRig(t, sso)
	if info, ok := env.svc.ProviderInfo("sso"); !ok || info.Title != "Vereins-SSO" || info.Kind != auth.KindRedirect {
		t.Fatalf("info: %+v", info)
	}
	if _, _, err := env.svc.CreateUser(context.Background(), "rosa", auth.NewUser{Email: "anna@example.org", Roles: []string{"editor"}, Provider: "sso"}); err != nil {
		t.Fatal(err)
	}
	flow, params := env.begin("sso", "/_camus/ui/#/media")
	for k, want := range map[string]string{
		"response_type": "code", "client_id": "camus", "scope": "openid email profile", "code_challenge_method": "S256",
		"redirect_uri": "http://example.com/_camus/auth/sso/callback", "tenant": "1",
	} {
		if params.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, params.Get(k), want)
		}
	}
	if len(params.Get("state")) < 40 || len(params.Get("nonce")) < 40 || len(params.Get("code_challenge")) != 43 || params.Has("prompt") || params.Has("hd") {
		t.Errorf("request: %v", params)
	}
	if strings.Contains(flow.Value, params.Get("state")) {
		t.Error("the cookie of the flow is sealed")
	}
	env.idp.set(map[string]any{"sub": "kc-17", "email": "Anna@Example.org", "email_verified": "true", "name": "Anna Berg"})
	w := env.finish("sso", flow, url.Values{"code": {"the-code"}, "state": {params.Get("state")}})
	session := cookie(w, "camus_session")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/_camus/ui/#/media" || session == nil {
		t.Fatalf("callback: %d %s", w.Code, w.Header().Get("Location"))
	}
	if c := cookie(w, "camus_signin_sso"); c == nil || c.MaxAge >= 0 {
		t.Errorf("the cookie of the flow is deleted: %+v", c)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(session)
	if p := env.svc.Authenticate(r); p == nil || p.User != "anna" || p.Via != "sso" || len(p.Roles) != 1 {
		t.Errorf("principal: %+v", p)
	}
	if u, _ := env.svc.Store.Get("anna"); u.Identities[0].Subject != "kc-17" {
		t.Errorf("linked: %+v", u)
	}
	// the cookie of the flow is used up: the same answer once more does not sign in again
	if reason := refused(t, env.finish("sso", &http.Cookie{Name: "camus_signin_sso", Value: "x"}, url.Values{"code": {"the-code"}, "state": {params.Get("state")}})); reason != auth.ReasonFailed {
		t.Errorf("replay: %s", reason)
	}
	if env.idp.discoveries != 1 {
		t.Errorf("the endpoints are read once: %d", env.idp.discoveries)
	}
}

func TestEveryCheckOfTheAnswerAndTheTokenCounts(t *testing.T) {
	env := newRig(t, sso)
	_, _, _ = env.svc.CreateUser(context.Background(), "rosa", auth.NewUser{Email: "anna@example.org", Roles: []string{"editor"}, Provider: "sso"})
	good := map[string]any{"sub": "kc-17", "email": "anna@example.org", "email_verified": true}
	with := func(change map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range good {
			out[k] = v
		}
		for k, v := range change {
			out[k] = v
		}
		return out
	}
	for name, tc := range map[string]struct {
		claims map[string]any
		answer func(state string) url.Values
		flow   func(c *http.Cookie) *http.Cookie
		want   string
	}{
		"cancelled":       {answer: func(string) url.Values { return url.Values{"error": {"access_denied"}} }, want: auth.ReasonCancelled},
		"error":           {answer: func(string) url.Values { return url.Values{"error": {"server_error"}} }, want: auth.ReasonFailed},
		"wrong state":     {answer: func(string) url.Values { return url.Values{"code": {"the-code"}, "state": {"other"}} }, want: auth.ReasonFailed},
		"no code":         {answer: func(s string) url.Values { return url.Values{"state": {s}} }, want: auth.ReasonFailed},
		"wrong code":      {answer: func(s string) url.Values { return url.Values{"code": {"x"}, "state": {s}} }, want: auth.ReasonFailed},
		"no flow":         {flow: func(*http.Cookie) *http.Cookie { return &http.Cookie{Name: "other", Value: "x"} }, want: auth.ReasonFailed},
		"forged flow":     {flow: func(c *http.Cookie) *http.Cookie { c.Value = c.Value[:len(c.Value)-3] + "abc"; return c }, want: auth.ReasonFailed},
		"wrong issuer":    {claims: with(map[string]any{"iss": "https://evil.example"}), want: auth.ReasonFailed},
		"wrong audience":  {claims: with(map[string]any{"aud": "other"}), want: auth.ReasonFailed},
		"foreign party":   {claims: with(map[string]any{"aud": []string{"camus", "other"}, "azp": "other"}), want: auth.ReasonFailed},
		"expired":         {claims: with(map[string]any{"exp": time.Now().Add(-time.Hour).Unix()}), want: auth.ReasonFailed},
		"from the future": {claims: with(map[string]any{"iat": time.Now().Add(time.Hour).Unix()}), want: auth.ReasonFailed},
		"wrong nonce":     {claims: with(map[string]any{"nonce": "other"}), want: auth.ReasonFailed},
		"no subject":      {claims: with(map[string]any{"sub": ""}), want: auth.ReasonFailed},
		"not invited":     {claims: with(map[string]any{"sub": "kc-99", "email": "emil@example.org"}), want: auth.ReasonNotInvited},
		"unconfirmed":     {claims: with(map[string]any{"email_verified": false}), want: auth.ReasonNotInvited},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.claims == nil {
				tc.claims = good
			}
			env.idp.set(tc.claims)
			flow, params := env.begin("sso", "")
			answer := url.Values{"code": {"the-code"}, "state": {params.Get("state")}}
			if tc.answer != nil {
				answer = tc.answer(params.Get("state"))
			}
			if tc.flow != nil {
				flow = tc.flow(flow)
			}
			if reason := refused(t, env.finish("sso", flow, answer)); reason != tc.want {
				t.Errorf("reason %q, want %q", reason, tc.want)
			}
		})
	}
	// two audiences are fine when the token was made for Camus
	env.idp.set(with(map[string]any{"aud": []string{"other", "camus"}, "azp": "camus"}))
	flow, params := env.begin("sso", "")
	if w := env.finish("sso", flow, url.Values{"code": {"the-code"}, "state": {params.Get("state")}}); cookie(w, "camus_session") == nil {
		t.Errorf("two audiences: %d %s", w.Code, w.Header().Get("Location"))
	}
}

func TestADomainAdmitsOnlyItsPeopleAndMayCreateTheirAccounts(t *testing.T) {
	env := newRig(t, sso+"    domains: [Example.org]\n    accounts: domain\n")
	sign := func(claims map[string]any) *httptest.ResponseRecorder {
		env.idp.set(claims)
		flow, params := env.begin("sso", "")
		return env.finish("sso", flow, url.Values{"code": {"the-code"}, "state": {params.Get("state")}})
	}
	if reason := refused(t, sign(map[string]any{"sub": "1", "email": "x@example.com", "email_verified": true})); reason != auth.ReasonNotAllowed {
		t.Errorf("another domain: %s", reason)
	}
	if reason := refused(t, sign(map[string]any{"sub": "1", "email": "x@example.org", "email_verified": false})); reason != auth.ReasonNotInvited {
		t.Errorf("an unconfirmed address makes no account without the e-mails of the login page: %s", reason)
	}
	w := sign(map[string]any{"sub": "1", "email": "lea@example.org", "email_verified": true, "name": "Lea"})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/_camus/ui/" || cookie(w, "camus_session") == nil {
		t.Fatalf("created: %d %s", w.Code, w.Header().Get("Location"))
	}
	if u, ok := env.svc.Store.Get("lea"); !ok || len(u.Roles) != 0 || u.DisplayName != "Lea" || u.HasPassword() {
		t.Errorf("a new account has no roles: %+v", u)
	}
}

// A service that confirms no address (Microsoft Entra ID) admits by the domain of the address it gives: a link to the
// address confirms it before it makes an account; afterwards the ID signs in, with the domain of the address as given.
func TestADomainAdmitsAnAddressTheServiceDoesNotConfirmByALink(t *testing.T) {
	env := newRig(t, sso+"    domains: [example.org]\n    accounts: domain\n")
	mails := &outbox{}
	env.svc.EnablePasswordReset(mails, "https://editorial.example")
	sign := func(claims map[string]any) *httptest.ResponseRecorder {
		env.idp.set(claims)
		flow, params := env.begin("sso", "")
		return env.finish("sso", flow, url.Values{"code": {"the-code"}, "state": {params.Get("state")}})
	}
	if reason := refused(t, sign(map[string]any{"sub": "e-1", "email": "x@example.com"})); reason != auth.ReasonNotAllowed {
		t.Errorf("another domain: %s", reason)
	}
	w := sign(map[string]any{"sub": "e-1", "email": "mia@example.org", "name": "Mia"})
	browser := cookie(w, "camus_through")
	if reason := refused(t, w); reason != auth.ReasonSent || browser == nil || len(mails.sent) != 1 {
		t.Fatalf("an unconfirmed address of the domain: %s %+v %d", reason, browser, len(mails.sent))
	}
	if _, ok := env.svc.Store.Get("mia"); ok {
		t.Fatal("an account before the link")
	}
	_, token, _ := strings.Cut(mails.sent[0].Text, "?through=")
	token, _, _ = strings.Cut(token, "\n")
	token, _ = url.QueryUnescape(token)
	r := httptest.NewRequest("POST", "/_camus/auth/through", strings.NewReader(`{"token":"`+token+`"}`))
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(browser)
	w = httptest.NewRecorder()
	env.mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK || cookie(w, "camus_session") == nil {
		t.Fatalf("the link: %d %s", w.Code, w.Body)
	}
	if u, ok := env.svc.Store.Get("mia"); !ok || len(u.Roles) != 0 || u.Email != "mia@example.org" || u.Identities[0].Subject != "e-1" {
		t.Errorf("the account of the link: %+v", u)
	}
	if w := sign(map[string]any{"sub": "e-1", "email": "mia@example.org"}); cookie(w, "camus_session") == nil || len(mails.sent) != 1 {
		t.Errorf("signing in afterwards: %d %s", w.Code, w.Header().Get("Location"))
	}
	if reason := refused(t, sign(map[string]any{"sub": "e-1", "email": "mia@example.com"})); reason != auth.ReasonNotAllowed {
		t.Errorf("the account with an address of another domain: %s", reason)
	}
}

// outbox keeps the e-mails it is given (an auth.Mailer).
type outbox struct {
	mu   sync.Mutex
	sent []mail.Message
}

func (o *outbox) Add(_ context.Context, msgs ...mail.Message) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.sent = append(o.sent, msgs...)
}

func TestGoogleOffersTheWorkspaceAndChecksItsDomain(t *testing.T) {
	idp := newService(t)
	t.Setenv("CAMUS_TEST_SECRET", "secret")
	svc, err := auth.NewService(auth.Config{Dir: filepath.Join(t.TempDir(), "auth"), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	cfg := entries(t, `providers: [{name: google, type: google, client_id: camus, client_secret_env: CAMUS_TEST_SECRET, domains: [kultur.example], accounts: domain}]`)[0]
	prov, err := build(cfg, svc, true)
	if err != nil {
		t.Fatal(err)
	}
	if prov.Info().Title != "Google" || prov.issuer != "https://accounts.google.com" {
		t.Errorf("preset: %+v", prov.Info())
	}
	prov.issuer, prov.issuers = idp.srv.URL, []string{idp.srv.URL} // the service of the test stands in for Google
	mux := http.NewServeMux()
	prov.Register(mux)
	env := &rig{t: t, svc: svc, mux: mux, idp: idp}
	sign := func(claims map[string]any) *httptest.ResponseRecorder {
		idp.set(claims)
		flow, params := env.begin("google", "")
		if params.Get("prompt") != "select_account" || params.Get("hd") != "kultur.example" {
			t.Errorf("Google is asked for the accounts of the Workspace: %v", params)
		}
		return env.finish("google", flow, url.Values{"code": {"the-code"}, "state": {params.Get("state")}})
	}
	// a private account with an address of the domain is no account of the Workspace: the claim hd counts
	if reason := refused(t, sign(map[string]any{"sub": "1", "email": "anna@kultur.example", "email_verified": true})); reason != auth.ReasonNotAllowed {
		t.Errorf("without hd: %s", reason)
	}
	if reason := refused(t, sign(map[string]any{"sub": "1", "email": "anna@other.example", "email_verified": true, "hd": "other.example"})); reason != auth.ReasonNotAllowed {
		t.Errorf("another Workspace: %s", reason)
	}
	if w := sign(map[string]any{"sub": "1", "email": "anna@kultur.example", "email_verified": true, "hd": "kultur.example"}); cookie(w, "camus_session") == nil {
		t.Errorf("Workspace: %d %s", w.Code, w.Header().Get("Location"))
	}
}

func TestTheEndpointsAreReadOnceADayAndTheIssuerMustMatch(t *testing.T) {
	env := newRig(t, sso)
	// a provider built by hand, to move its clock
	cfg := entries(t, strings.ReplaceAll(sso, "@ISSUER@", env.idp.srv.URL))[0]
	pr, err := build(cfg, env.svc, false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	pr.now = func() time.Time { return now }
	if _, err := pr.discover(t.Context()); err != nil || env.idp.discoveries != 1 {
		t.Fatalf("discover: %v %d", err, env.idp.discoveries)
	}
	_, _ = pr.discover(t.Context())
	if env.idp.discoveries != 1 {
		t.Error("read once")
	}
	now = now.Add(25 * time.Hour)
	env.idp.mu.Lock()
	env.idp.issuer = "https://somebody.else"
	env.idp.mu.Unlock()
	if ep, err := pr.discover(t.Context()); err != nil || ep == nil || env.idp.discoveries != 2 {
		t.Errorf("after a day: read again, and on failure the old endpoints stay: %v %d", err, env.idp.discoveries)
	}
	fresh, _ := build(cfg, env.svc, false)
	if _, err := fresh.discover(t.Context()); err == nil || !strings.Contains(err.Error(), `names itself "https://somebody.else"`) {
		t.Errorf("issuer mismatch: %v", err)
	}
}

func TestTheConfigurationIsChecked(t *testing.T) {
	t.Setenv("CAMUS_TEST_SECRET", "secret")
	t.Setenv("CAMUS_EMPTY", "")
	secretFile := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secretFile, []byte(" from the file \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc, err := auth.NewService(auth.Config{Dir: filepath.Join(t.TempDir(), "auth"), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	const base = "{name: sso, type: oidc, issuer: 'https://sso.example.org/realms/club', client_id: camus, client_secret_env: CAMUS_TEST_SECRET"
	for entry, want := range map[string]string{
		"{name: g, type: google, client_id: x, client_secret_env: CAMUS_TEST_SECRET, issuer: 'https://x.example'}":          "type google always signs in at Google",
		"{name: sso, type: oidc, client_id: camus, client_secret_env: CAMUS_TEST_SECRET}":                                   "issuer is required",
		"{name: sso, type: oidc, issuer: 'http://sso.example.org', client_id: camus, client_secret_env: CAMUS_TEST_SECRET}": "must use https",
		"{name: sso, type: oidc, issuer: 'https://sso.example.org', client_secret_env: CAMUS_TEST_SECRET}":                  "client_id is required",
		"{name: sso, type: oidc, issuer: 'https://sso.example.org', client_id: camus}":                                      "client_secret: required, from a file",
		"{name: sso, type: oidc, issuer: 'https://sso.example.org', client_id: camus, client_secret_env: CAMUS_EMPTY}":      "CAMUS_EMPTY is empty or not set",
		base + ", client_secret_file: /x}":                             "exclude each other",
		base + ", accounts: domain}":                                   "accounts: domain needs the domains",
		base + ", accounts: everybody}":                                "accounts must be invite or domain",
		base + ", domains: ['anna@example.org']}":                      "is not a domain",
		base + ", redirect_url: 'https://x.example/callback'}":         "redirect_url must end in /_camus/auth/sso/callback",
		base + ", client_secret: secret}":                              "client_secret",
		base + ", groups: {map: {a: b}}}":                              "groups: claim is required",
		base + ", groups: {claim: groups}}":                            "groups: map is required",
		base + ", groups: {claim: groups, map: {a: Board}}}":           "groups: map: \"Board\" is not the name of a group",
		base + ", groups: {claim: groups, map: {a: b}, scope: 'a b'}}": "groups: scope is one scope",
		base + ", second_factor: {amr: ['one two']}}":                  "second_factor: amr: \"one two\" is no value",
		"{name: g, type: google, client_id: x, client_secret_env: CAMUS_TEST_SECRET, second_factor: {required: true}}": "Google says nothing about a second factor",
	} {
		_, err := build(entries(t, "providers: ["+entry+"]")[0], svc, strings.Contains(entry, "type: google"))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", entry, err, want)
		}
	}
	p, err := build(entries(t, "providers: [{name: sso, type: oidc, issuer: 'https://sso.example.org/realms/club', client_id: camus, client_secret_file: '"+
		secretFile+"', redirect_url: 'https://editorial.example.org/_camus/auth/sso/callback', domains: ['@Example.org']}]")[0], svc, false)
	if err != nil || p.clientSecret != "from the file" || p.title != "sso" || p.domains[0] != "example.org" || p.create {
		t.Fatalf("%+v %v", p, err)
	}
	if got := p.redirectFor(httptest.NewRequest("GET", "/", nil)); got != "https://editorial.example.org/_camus/auth/sso/callback" {
		t.Errorf("redirect_url: %s", got)
	}
}

const ssoWithGroups = sso + `    groups:
      claim: groups
      scope: groups
      map: {camus-editors: editors, camus-board: board, board-old: board, camus-gone: gone}
`

// signIn signs the person of the claims in through the provider and returns who they are then.
func (g *rig) signIn(provider string, claims map[string]any) *authz.Principal {
	g.t.Helper()
	flow, params := g.begin(provider, "")
	g.idp.set(claims)
	w := g.finish(provider, flow, url.Values{"code": {"the-code"}, "state": {params.Get("state")}})
	session := cookie(w, "camus_session")
	if session == nil {
		g.t.Fatalf("not signed in: %d %s", w.Code, w.Header().Get("Location"))
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(session)
	return g.svc.Authenticate(r)
}

func TestTheClaimPutsPeopleIntoTheGroupsItMaps(t *testing.T) {
	env := newRig(t, ssoWithGroups)
	for _, group := range []auth.NewGroup{
		{Name: "editors", Roles: []string{"editor"}},
		{Name: "board", Roles: []string{"publisher", "admin"}},
		{Name: "treasury"},
	} {
		if _, err := env.svc.CreateGroup(context.Background(), "root", group); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := env.svc.CreateUser(context.Background(), "root", auth.NewUser{Email: "anna@example.org", Provider: "sso", Roles: []string{"translator"}}); err != nil {
		t.Fatal(err)
	}
	// an administrator puts the account in a group by hand as well: the provider leaves that one alone
	if _, err := env.svc.UpdateUser(context.Background(), "root", "anna", auth.UserUpdate{Groups: &[]string{"treasury"}}); err != nil {
		t.Fatal(err)
	}
	if _, params := env.begin("sso", ""); params.Get("scope") != "openid email profile groups" {
		t.Errorf("scope: %q", params.Get("scope"))
	}
	anna := map[string]any{
		"sub": "kc-17", "email": "anna@example.org", "email_verified": true,
		"groups": []any{"camus-editors", "camus-board", "board-old", "camus-gone", "other", 7},
	}
	p := env.signIn("sso", anna)
	// gone exists in the map, not in Camus; other is not in the map: neither counts; admin does not come through sso
	if strings.Join(p.Groups, ",") != "board,editors,treasury" || strings.Join(p.Roles, ",") != "translator,editor,publisher" {
		t.Fatalf("principal: %+v", p)
	}
	user, _ := env.svc.Store.Get("anna")
	if !slices.Equal(user.Groups, []string{"treasury"}) || len(user.Claimed) != 2 ||
		user.Claimed[0] != (auth.Claim{Group: "editors", Provider: "sso"}) || user.Claimed[1] != (auth.Claim{Group: "board", Provider: "sso"}) {
		t.Fatalf("account: %+v", user)
	}
	// the next sign-in says who she is now: out of the editors
	anna["groups"] = "camus-board"
	if p := env.signIn("sso", anna); strings.Join(p.Groups, ",") != "board,treasury" {
		t.Errorf("after the next sign-in: %+v", p)
	}
	// a claim nested in another, and one whose name has dots
	anna["groups"] = nil
	anna["realm_access"] = map[string]any{"roles": []any{"camus-editors"}}
	if got := claimValues(anna, "realm_access.roles"); !slices.Equal(got, []string{"camus-editors"}) {
		t.Errorf("nested: %v", got)
	}
	if got := claimValues(map[string]any{"https://example.org/groups": []any{"a"}}, "https://example.org/groups"); !slices.Equal(got, []string{"a"}) {
		t.Errorf("with dots: %v", got)
	}
	if got := claimValues(anna, "realm_access.roles.x"); got != nil {
		t.Errorf("too deep: %v", got)
	}
	if p := env.signIn("sso", anna); strings.Join(p.Groups, ",") != "treasury" {
		t.Errorf("without the claim: %+v", p)
	}
}

func TestAGroupOfTheProviderGivesTheRoleAdminOnlyWhenItMay(t *testing.T) {
	env := newRig(t, strings.Replace(ssoWithGroups, "      scope: groups\n", "      admin: true\n", 1))
	if _, err := env.svc.CreateGroup(context.Background(), "root", auth.NewGroup{Name: "board", Roles: []string{"admin"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.svc.CreateUser(context.Background(), "root", auth.NewUser{Email: "anna@example.org", Provider: "sso"}); err != nil {
		t.Fatal(err)
	}
	p := env.signIn("sso", map[string]any{
		"sub": "kc-17", "email": "anna@example.org", "email_verified": true, "groups": []any{"camus-board"},
	})
	if !p.Has("admin") {
		t.Errorf("admin: true lets the group give admin: %+v", p)
	}
	// the provider is taken from the account: its groups go with it
	if _, err := env.svc.UpdateUser(context.Background(), "root", "anna", auth.UserUpdate{Providers: &[]string{}}); err != nil {
		t.Fatal(err)
	}
	if user, _ := env.svc.Store.Get("anna"); len(user.Claimed) != 0 {
		t.Errorf("claims stay: %+v", user.Claimed)
	}
}

// everybody is a policy that wants a second factor of every account.
type everybody struct{}

func (everybody) Needs(auth.SignInAccount) authz.Strength { return authz.TwoFactors }

func (everybody) TokenRole(auth.SignInAccount, string) bool { return true }

func TestTheIDTokenSaysWhetherThePersonSignedInWithASecondFactor(t *testing.T) {
	anna := map[string]any{"sub": "kc-17", "email": "anna@example.org", "email_verified": true}
	with := func(claims map[string]any) map[string]any {
		out := map[string]any{}
		for _, from := range []map[string]any{anna, claims} {
			for k, v := range from {
				out[k] = v
			}
		}
		return out
	}
	invite := func(env *rig) {
		t.Helper()
		if _, _, err := env.svc.CreateUser(context.Background(), "rosa",
			auth.NewUser{Email: "anna@example.org", Roles: []string{"editor"}, Provider: "sso"}); err != nil {
			t.Fatal(err)
		}
	}

	// Without settings, an amr with mfa counts; a sign-in without one admits all the same.
	env := newRig(t, sso)
	invite(env)
	if p := env.signIn("sso", with(map[string]any{"amr": []string{"pwd", "mfa"}, "acr": "1"})); !p.Factors.MFA ||
		!slices.Equal(p.Factors.Methods, []string{"pwd", "mfa"}) || p.Factors.Level != "1" {
		t.Errorf("mfa: %+v", p.Factors)
	}
	if p := env.signIn("sso", with(map[string]any{"amr": "pwd"})); p.Factors.MFA || len(p.Factors.Methods) != 1 {
		t.Errorf("the password alone: %+v", p.Factors)
	}

	// Required: Camus asks for the level, and only an ID token of it or with one of the methods admits.
	env = newRig(t, sso+"    second_factor: {required: true, acr_values: [gold, silver], acr: [gold], amr: [otp, hwk]}\n")
	invite(env)
	flow, params := env.begin("sso", "")
	if params.Get("acr_values") != "gold silver" {
		t.Errorf("acr_values: %q", params.Get("acr_values"))
	}
	env.idp.set(with(map[string]any{"amr": []string{"pwd", "mfa"}, "acr": "silver"}))
	if reason := refused(t, env.finish("sso", flow, url.Values{"code": {"the-code"}, "state": {params.Get("state")}})); reason != auth.ReasonSecondFactor {
		t.Errorf("mfa is not among the methods: %s", reason)
	}
	if p := env.signIn("sso", with(map[string]any{"amr": []string{"pwd", "otp"}})); !p.Factors.MFA {
		t.Errorf("otp: %+v", p.Factors)
	}
	if p := env.signIn("sso", with(map[string]any{"amr": []string{"pwd"}, "acr": "gold"})); !p.Factors.MFA || p.Factors.Level != "gold" {
		t.Errorf("gold: %+v", p.Factors)
	}

	// A policy that wants a second factor of the account refuses a sign-in without one, whatever the provider says.
	env = newRig(t, sso, everybody{})
	invite(env)
	flow, params = env.begin("sso", "")
	env.idp.set(with(map[string]any{"amr": []string{"pwd"}}))
	if reason := refused(t, env.finish("sso", flow, url.Values{"code": {"the-code"}, "state": {params.Get("state")}})); reason != auth.ReasonSecondFactor {
		t.Errorf("the policy: %s", reason)
	}
	if p := env.signIn("sso", with(map[string]any{"amr": []string{"mfa"}})); !p.Factors.MFA {
		t.Errorf("the policy, with mfa: %+v", p.Factors)
	}
}

// signInWith signs in once with what the service sends and reports whether a session began.
func (g *rig) signInWith(claims map[string]any) bool {
	g.t.Helper()
	g.idp.set(claims)
	flow, params := g.begin("sso", "")
	w := g.finish("sso", flow, url.Values{"code": {"the-code"}, "state": {params.Get("state")}})
	return cookie(w, "camus_session") != nil
}

func (s *service) use(signer oidctest.Key, sign func(map[string]any) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.signer, s.sign = signer, sign
}

func TestTheSignatureOfTheIDTokenIsCheckedWithTheKeysOfTheService(t *testing.T) {
	env := newRig(t, sso+"    accounts: domain\n    domains: [example.org]\n")
	anna := map[string]any{"sub": "kc-17", "email": "anna@example.org", "email_verified": true}
	rsa := oidctest.RSA("k1")
	keys := []oidctest.Key{
		rsa, oidctest.EC("e256", "ES256"), oidctest.EC("e384", "ES384"),
		oidctest.EC("e521", "ES512"), oidctest.Ed25519("ed"),
		{ID: "ps", Alg: "PS256", Private: rsa.Private},
	}
	env.idp.keys.Publish(keys...)
	for _, key := range keys {
		env.idp.use(key, nil)
		if !env.signInWith(anna) {
			t.Errorf("%s: not signed in", key.Alg)
		}
	}
	if env.idp.keys.Reads() != 1 {
		t.Errorf("the set is read once: %d", env.idp.keys.Reads())
	}

	// a token with a signature that does not hold, or of a key the service does not publish, is refused
	stranger := oidctest.EC("e256", "ES256")
	for name, sign := range map[string]func(map[string]any) string{
		"a key of somebody else, with a kid of the service": func(claims map[string]any) string { return stranger.Sign(claims) },
		"the payload changed after signing": func(claims map[string]any) string {
			parts := strings.Split(rsa.Sign(claims), ".")
			claims["email"] = "boss@example.org"
			payload, _ := json.Marshal(claims)
			return parts[0] + "." + base64.RawURLEncoding.EncodeToString(payload) + "." + parts[2]
		},
		"none": func(claims map[string]any) string {
			payload, _ := json.Marshal(claims)
			return base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`)) + "." +
				base64.RawURLEncoding.EncodeToString(payload) + "."
		},
		"HS256 with the client secret": func(claims map[string]any) string {
			return rsa.SignWith(map[string]any{"alg": "HS256", "kid": "k1"}, claims)
		},
		"an RSA key named for ECDSA": func(claims map[string]any) string {
			return rsa.SignWith(map[string]any{"alg": "ES256", "kid": "k1"}, claims)
		},
		"crit": func(claims map[string]any) string {
			return rsa.SignWith(map[string]any{"alg": "RS256", "kid": "k1", "crit": []string{"exp"}, "exp": 1}, claims)
		},
		"not a JWT": func(map[string]any) string { return "eyJhbGciOiJSUzI1NiJ9.e30" },
	} {
		env.idp.use(rsa, sign)
		if env.signInWith(anna) {
			t.Errorf("%s: signed in", name)
		}
	}
	if env.idp.keys.Reads() != 1 {
		t.Errorf("a token of an unknown key reads the set again at most once a minute: %d", env.idp.keys.Reads())
	}

	// without a kid every key of the type of the algorithm is tried
	env.idp.use(rsa, func(claims map[string]any) string {
		return rsa.SignWith(map[string]any{"alg": "RS256"}, claims)
	})
	if !env.signInWith(anna) {
		t.Error("without a kid: not signed in")
	}
}

func TestANewKeyOfTheServiceIsReadWhenATokenNamesIt(t *testing.T) {
	env := newRig(t, sso+"    accounts: domain\n    domains: [example.org]\n")
	cfg := entries(t, strings.ReplaceAll(sso, "@ISSUER@", env.idp.srv.URL))[0]
	pr, err := build(cfg, env.svc, false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	pr.now = func() time.Time { return now }
	ep, err := pr.discover(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	old, rotated := oidctest.RSA("k1"), oidctest.EC("k2", "ES256")
	claims := map[string]any{"sub": "1"}
	if _, err := pr.signedPayload(t.Context(), ep, old.Sign(claims)); err != nil || env.idp.keys.Reads() != 1 {
		t.Fatalf("the first token: %v, %d reads", err, env.idp.keys.Reads())
	}
	env.idp.keys.Publish(old, rotated)
	if _, err := pr.signedPayload(t.Context(), ep, rotated.Sign(claims)); err == nil {
		t.Error("within a minute of the last read the set is not read again")
	}
	now = now.Add(refetchKeys)
	if _, err := pr.signedPayload(t.Context(), ep, rotated.Sign(claims)); err != nil || env.idp.keys.Reads() != 2 {
		t.Errorf("a new key after a minute: %v, %d reads", err, env.idp.keys.Reads())
	}
	// the service is gone for a while: the keys read before stay
	env.idp.srv.Close()
	now = now.Add(rediscover)
	if _, err := pr.signedPayload(t.Context(), ep, rotated.Sign(claims)); err != nil {
		t.Errorf("the keys read before stay: %v", err)
	}
}

func TestADiscoveryWithoutKeysStopsTheSignIn(t *testing.T) {
	env := newRig(t, sso)
	env.idp.mu.Lock()
	env.idp.noKeys = true
	env.idp.mu.Unlock()
	cfg := entries(t, strings.ReplaceAll(sso, "@ISSUER@", env.idp.srv.URL))[0]
	pr, err := build(cfg, env.svc, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pr.discover(t.Context()); err == nil || !strings.Contains(err.Error(), "no jwks_uri") {
		t.Errorf("discover: %v", err)
	}
}

func TestTheSetOfKeysKeepsOnlyKeysForSignatures(t *testing.T) {
	rsa, ec := oidctest.RSA("r"), oidctest.EC("e", "ES256")
	jwk := func(key oidctest.Key, change map[string]any) string {
		out := key.JWK()
		for k, v := range change {
			if v == nil {
				delete(out, k)
			} else {
				out[k] = v
			}
		}
		raw, _ := json.Marshal(out)
		return string(raw)
	}
	keys, err := parseKeySet([]byte(`{"keys":[` + strings.Join([]string{
		jwk(rsa, map[string]any{"kid": "enc", "use": "enc"}),
		jwk(rsa, map[string]any{"kid": "ops", "use": nil, "key_ops": []string{"encrypt"}}),
		jwk(rsa, map[string]any{"kid": "short", "n": base64.RawURLEncoding.EncodeToString(make([]byte, 128))}),
		jwk(rsa, map[string]any{"kid": "even", "e": "AQAA"}),
		jwk(ec, map[string]any{"kid": "off", "y": base64.RawURLEncoding.EncodeToString(make([]byte, 32))}),
		jwk(ec, map[string]any{"kid": "secp256k1", "crv": "secp256k1"}),
		jwk(ec, map[string]any{"kid": "mixed", "alg": "RS256"}),
		`{"kty":"oct","kid":"hmac","k":"c2VjcmV0"}`,
		`"not an object"`,
		jwk(rsa, map[string]any{"use": nil, "alg": nil}),
		jwk(ec, nil),
	}, ",") + `]}`))
	if err != nil || len(keys) != 2 || keys[0].id != "r" || keys[0].alg != "" || keys[1].id != "e" {
		t.Fatalf("keys: %+v %v", keys, err)
	}
	if _, err := parseKeySet([]byte(`{"keys":[` + jwk(rsa, map[string]any{"use": "enc"}) + `]}`)); err == nil {
		t.Error("a set without a key for signatures")
	}
	if _, err := parseKeySet([]byte(`{"keys":[{"kty":"RSA","n":"AQAB","e":"AQAB"}]}`)); err == nil ||
		!strings.Contains(err.Error(), "shorter than 2048") {
		t.Errorf("the reason why no key was taken: %v", err)
	}
}

func TestTheSignatureNamesWhyItIsRefused(t *testing.T) {
	rsa, ec := oidctest.RSA("k1"), oidctest.EC("k2", "ES256")
	keys, err := parseKeySet(oidctest.Set(rsa, ec))
	if err != nil {
		t.Fatal(err)
	}
	claims := map[string]any{"sub": "1"}
	tampered := strings.Split(rsa.Sign(claims), ".")
	tampered[1] = base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"2"}`))
	for token, want := range map[string]string{
		oidctest.EC("k2", "ES256").Sign(claims):                                       "does not hold",
		oidctest.EC("k9", "ES256").Sign(claims):                                       "no key of the service fits",
		oidctest.EC("k2", "ES384").Sign(claims):                                       "no key of the service fits",
		strings.Join(tampered, "."):                                                   "does not hold",
		rsa.SignWith(map[string]any{"alg": "none"}, claims):                           `signed with "none"`,
		rsa.SignWith(map[string]any{"alg": "HS256", "kid": "k1"}, claims):             `signed with "HS256"`,
		rsa.SignWith(map[string]any{"alg": "ES256", "kid": "k1"}, claims):             "no key of the service fits",
		rsa.SignWith(map[string]any{"alg": "RS256", "crit": []string{"b64"}}, claims): "crit",
		"eyJhbGciOiJSUzI1NiJ9.e30":                                                    "not a JWT",
		"bm8gSlNPTg.e30.AA":                                                           "header",
		strings.Join(tampered[:2], ".") + ".!!":                                       "signature",
	} {
		if _, err := checkSignature(token, keys); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.40s…: %v, want %q", token, err, want)
		}
	}
	for _, token := range []string{rsa.Sign(claims), ec.Sign(claims), rsa.SignWith(map[string]any{"alg": "RS256", "crit": nil}, claims)} {
		if payload, err := checkSignature(token, keys); err != nil || string(payload) != `{"sub":"1"}` {
			t.Errorf("%.40s…: %s %v", token, payload, err)
		}
	}
}
