package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
)

// oauthRig is a sessionRig with OAuth on.
type oauthRig struct{ *sessionRig }

func newOAuthRig(t *testing.T) oauthRig {
	t.Helper()
	rig := newSessionRig(t)
	rig.s.RegisterOAuth(rig.mux)
	return oauthRig{rig}
}

// pkce returns a code_verifier and its code_challenge (S256).
func pkce(seed string) (verifier, challenge string) {
	verifier = strings.Repeat(seed, 43/len(seed)+1)[:43]
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

// call makes a request without a session, as an app makes it.
func (rig oauthRig) call(method, target, contentType, body string, mods ...func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.RemoteAddr = "203.0.113.5:4711"
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	for _, mod := range mods {
		mod(r)
	}
	w := httptest.NewRecorder()
	rig.mux.ServeHTTP(w, r)
	return w
}

func decoded(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %s: %v", w.Code, w.Body, err)
	}
	return out
}

// register registers an app and returns the answer.
func (rig oauthRig) register(body string) map[string]any {
	rig.t.Helper()
	w := rig.call("POST", "/_camus/oauth/register", "application/json", body)
	if w.Code != http.StatusCreated {
		rig.t.Fatalf("register: %d %s", w.Code, w.Body)
	}
	return decoded(rig.t, w)
}

// authorize sends the browser with the request of the app to the authorize endpoint; it returns the answer and the
// cookie that keeps the request.
func (rig oauthRig) authorize(query url.Values) (*httptest.ResponseRecorder, *http.Cookie) {
	rig.t.Helper()
	w := rig.call("GET", "/_camus/oauth/authorize?"+query.Encode(), "", "")
	for _, c := range w.Result().Cookies() {
		if c.Name == connectCookie {
			return w, c
		}
	}
	return w, nil
}

// connecting makes a request of the page /_camus/connect in the session, with the request of the app.
func (rig oauthRig) connecting(method, path, body string, session, request *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Origin", "http://example.com")
	r.RemoteAddr = "10.0.0.9:4711"
	for _, c := range []*http.Cookie{session, request} {
		if c != nil {
			r.AddCookie(c)
		}
	}
	w := httptest.NewRecorder()
	rig.mux.ServeHTTP(w, r)
	return w
}

// shown is the ID of the request the page shows to the account of the session, which it names in its answer.
func (rig oauthRig) shown(session, request *http.Cookie) string {
	rig.t.Helper()
	w := rig.connecting("GET", "/_camus/auth/oauth/request", "", session, request)
	id, _ := decoded(rig.t, w)["request"].(string)
	if w.Code != http.StatusOK || id == "" {
		rig.t.Fatalf("the request shown: %d %s", w.Code, w.Body)
	}
	return id
}

// naming is the body of an answer (a JSON object) that names the request shown (id), as the page sends it.
func naming(id, body string) string {
	rest := strings.TrimPrefix(body, "{")
	if rest != "}" {
		rest = "," + rest
	}
	return `{"request":"` + id + `"` + rest
}

// connect lets the account of the session allow the app what body says, and returns the code of the answer.
func (rig oauthRig) connect(clientID, redirect, challenge, scope string, session *http.Cookie, body string) string {
	rig.t.Helper()
	query := url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {redirect}, "state": {"s-42"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
		"resource": {"http://example.com/_camus/api/mcp"}, "scope": {scope},
	}
	w, request := rig.authorize(query)
	if w.Code != http.StatusFound || w.Header().Get("Location") != ConnectPath || request == nil {
		rig.t.Fatalf("authorize: %d %s %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	w = rig.connecting("POST", "/_camus/auth/oauth/allow", naming(rig.shown(session, request), body), session, request)
	if w.Code != http.StatusOK {
		rig.t.Fatalf("allow: %d %s", w.Code, w.Body)
	}
	back, err := url.Parse(decoded(rig.t, w)["redirect"].(string))
	if err != nil || !strings.HasPrefix(back.String(), redirect+"?") || back.Query().Get("state") != "s-42" ||
		back.Query().Get("iss") != "http://example.com" {
		rig.t.Fatalf("the answer goes back to the app: %v", back)
	}
	return back.Query().Get("code")
}

// tokens asks the token endpoint.
func (rig oauthRig) tokens(form url.Values, mods ...func(*http.Request)) *httptest.ResponseRecorder {
	return rig.call("POST", "/_camus/oauth/token", "application/x-www-form-urlencoded", form.Encode(), mods...)
}

// agent returns who a request of the MCP server with the access token is (nil: nobody), at path, through the MCP
// server or not.
func (rig oauthRig) agent(token, host, path string, throughMCP bool) *authz.Principal {
	r := httptest.NewRequest("POST", "http://"+host+path, nil)
	r.RemoteAddr = "203.0.113.5:4711"
	r.Header.Set("Authorization", "Bearer "+token)
	if throughMCP {
		r = r.WithContext(ForAgent(r.Context()))
	}
	return rig.s.Authenticate(r)
}

func (rig oauthRig) refusedAgents(reason string) []audit.Event {
	var out []audit.Event
	for _, event := range rig.rec.Find(audit.ActionLogin) {
		if event.Actor.Via == ViaOAuth && event.Details["reason"] == reason {
			out = append(out, event)
		}
	}
	return out
}

func TestAnAgentConnectsWithTheAccountOfAPersonThroughOAuth(t *testing.T) {
	rig := newOAuthRig(t)
	ctx := context.Background()
	if _, err := rig.s.UpdateUser(ctx, "root", "anna", UserUpdate{Roles: &[]string{"editor", "publisher"}}); err != nil {
		t.Fatal(err)
	}

	// The app finds the server: the MCP server names it, the server its endpoints.
	w := rig.call("GET", "/.well-known/oauth-protected-resource/_camus/api/mcp", "", "")
	resource := decoded(t, w)
	if w.Code != http.StatusOK || resource["resource"] != "http://example.com/_camus/api/mcp" ||
		asJSONText(resource["authorization_servers"]) != `["http://example.com"]` ||
		w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("the metadata of the MCP server: %d %v", w.Code, resource)
	}
	server := decoded(t, rig.call("GET", "/.well-known/oauth-authorization-server", "", ""))
	if server["issuer"] != "http://example.com" ||
		server["token_endpoint"] != "http://example.com/_camus/oauth/token" ||
		asJSONText(server["code_challenge_methods_supported"]) != `["S256"]` ||
		server["client_id_metadata_document_supported"] != true {
		t.Fatalf("the metadata of the authorization server: %v", server)
	}
	if w := rig.call("OPTIONS", "/_camus/oauth/token", "", ""); w.Code != http.StatusNoContent ||
		!strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "POST") {
		t.Errorf("an app in a browser asks first: %d %v", w.Code, w.Header())
	}

	// It registers itself and sends the person to authorize it.
	app := rig.register(`{"client_name":"Claude","redirect_uris":["https://claude.example/callback"],` +
		`"token_endpoint_auth_method":"none","grant_types":["authorization_code","refresh_token"]}`)
	clientID := app["client_id"].(string)
	if app["client_secret"] != nil || app["token_endpoint_auth_method"] != "none" || clientID == "" {
		t.Fatalf("an app without a secret: %v", app)
	}
	verifier, challenge := pkce("v3rifier-")
	query := url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {"https://claude.example/callback"},
		"state": {"s-42"}, "code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}
	w, request := rig.authorize(query)
	if w.Code != http.StatusFound || w.Header().Get("Location") != ConnectPath || request == nil || !request.HttpOnly ||
		request.Path != "/_camus/" {
		t.Fatalf("the person goes on to the page that connects it: %d %v", w.Code, w.Header())
	}

	// The page asks them to sign in first, then shows the app and what they may give it.
	if w := rig.connecting("GET", "/_camus/auth/oauth/request", "", nil, request); w.Code != http.StatusUnauthorized {
		t.Fatalf("not signed in: %d %s", w.Code, w.Body)
	}
	if w := rig.connecting("GET", "/_camus/auth/oauth/request", "", rig.signIn("anna", "Firefox"), nil); w.Code != http.StatusGone {
		t.Fatalf("without a request: %d %s", w.Code, w.Body)
	}
	anna := rig.signIn("anna", "Firefox")
	w = rig.connecting("GET", "/_camus/auth/oauth/request", "", anna, request)
	shown := decoded(t, w)
	client, _ := shown["client"].(map[string]any)
	if w.Code != http.StatusOK || client["name"] != "Claude" || client["redirect"] != "claude.example" ||
		asJSONText(shown["roles"]) != `["editor","publisher"]` || shown["password"] != true || shown["read_only"] != false {
		t.Fatalf("the page: %d %v", w.Code, shown)
	}
	answer := func(body string) string { return naming(shown["request"].(string), body) }
	if w := rig.connecting("POST", "/_camus/auth/oauth/allow", answer(`{"roles":["editor"],"password":"wrong"}`), anna, request); w.Code != http.StatusForbidden {
		t.Fatalf("the password confirms it: %d %s", w.Code, w.Body)
	}
	if w := rig.connecting("POST", "/_camus/auth/oauth/allow", answer(`{"roles":["admin"],`+password+`}`), anna, request); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("only roles of the account: %d %s", w.Code, w.Body)
	}
	code := rig.connect(clientID, "https://claude.example/callback", challenge, "", anna, `{"roles":["editor"],`+password+`}`)

	// The app trades the code for its tokens, once, with the verifier of its challenge.
	exchange := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {"https://claude.example/callback"}, "code_verifier": {verifier},
		"resource": {"http://example.com/_camus/api/mcp"},
	}
	w = rig.tokens(exchange)
	issued := decoded(t, w)
	access, _ := issued["access_token"].(string)
	refresh, _ := issued["refresh_token"].(string)
	if w.Code != http.StatusOK || !strings.HasPrefix(access, accessPrefix) || !strings.HasPrefix(refresh, refreshPrefix) ||
		issued["token_type"] != "Bearer" || issued["expires_in"] != float64(3600) || issued["scope"] != "read write" ||
		w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("the tokens: %d %v", w.Code, issued)
	}
	if w := rig.tokens(exchange); w.Code != http.StatusBadRequest || decoded(t, w)["error"] != "invalid_grant" {
		t.Errorf("a code counts once: %d %s", w.Code, w.Body)
	}

	// The access token counts at the MCP server and in the requests of its tools, nowhere else.
	who := rig.agent(access, "example.com", MCPPath, true)
	if who == nil || who.User != "anna" || who.Via != ViaOAuth || !slices.Equal(who.Roles, []string{"editor"}) ||
		who.ReadOnly || who.Session != "" || who.Token == "" {
		t.Fatalf("the agent is anna with the roles she allowed: %+v", who)
	}
	if who := rig.agent(access, "example.com", "/_camus/api/models/sites/blog/a.yaml", true); who == nil {
		t.Error("a tool of the MCP server reaches the API with it")
	}
	if who := rig.agent(access, "example.com", "/_camus/api/changes", false); who != nil {
		t.Errorf("a script cannot use it for the API: %+v", who)
	}
	if who := rig.agent(access, "other.example", MCPPath, true); who != nil {
		t.Errorf("it is for the MCP server it was given for: %+v", who)
	}
	if len(rig.refusedAgents(refusedResource)) != 2 {
		t.Errorf("the audit hears of the refusals: %v", rig.rec.Find(audit.ActionLogin))
	}

	// My account lists the connection; the file keeps no secret of it.
	views, _ := rig.s.TokenViews("anna")
	if len(views) != 1 || views[0].Client == nil || views[0].Client.Name != "Claude" || views[0].Name != "Claude" ||
		views[0].Client.Redirect != "claude.example" || !views[0].Expires.Equal(rig.clk.now().Add(365*24*time.Hour)) {
		t.Fatalf("the connection: %+v", views)
	}
	data, _ := os.ReadFile(filepath.Join(rig.dir, "users.json"))
	_, secret, _ := parseRefresh(refresh)
	if strings.Contains(string(data), secret) || strings.Contains(string(data), access) {
		t.Error("the file keeps no token")
	}
	if created := rig.rec.Find(audit.ActionTokenCreate); len(created) != 1 || created[0].Details["client"] == nil {
		t.Errorf("the audit records the connection with its app: %v", created)
	}
	if who := rig.script("camus_"+views[0].ID+"_"+secret, "/_camus/api/changes", "10.0.0.7"); who != nil {
		t.Errorf("the refresh token is no API token: %+v", who)
	}

	// After an hour the app takes new tokens with its refresh token, which counts once.
	rig.clk.advance(time.Hour)
	if who := rig.agent(access, "example.com", MCPPath, true); who != nil {
		t.Errorf("an access token lasts an hour: %+v", who)
	}
	if len(rig.refusedAgents(refusedToken)) != 0 {
		t.Error("an access token whose hour is up is refused without a word")
	}
	renew := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {clientID}}
	w = rig.tokens(renew)
	renewed := decoded(t, w)
	if w.Code != http.StatusOK || renewed["refresh_token"] == refresh || renewed["access_token"] == access {
		t.Fatalf("new tokens: %d %v", w.Code, renewed)
	}
	if who := rig.agent(renewed["access_token"].(string), "example.com", MCPPath, true); who == nil || who.User != "anna" {
		t.Error("the new access token counts")
	}
	if w := rig.tokens(renew); w.Code != http.StatusBadRequest {
		t.Errorf("the old refresh token counts no more: %d", w.Code)
	}
	other := rig.register(`{"client_name":"Other","redirect_uris":["https://other.example/cb"],"token_endpoint_auth_method":"none"}`)
	renew.Set("refresh_token", renewed["refresh_token"].(string))
	renew.Set("client_id", other["client_id"].(string))
	if w := rig.tokens(renew); w.Code != http.StatusBadRequest {
		t.Errorf("a refresh token is of its app: %d", w.Code)
	}

	// Revoked in My account, the connection ends at once.
	if err := rig.s.RevokeToken(ctx, "anna", views[0].ID); err != nil {
		t.Fatal(err)
	}
	if who := rig.agent(renewed["access_token"].(string), "example.com", MCPPath, true); who != nil {
		t.Errorf("a revoked connection counts no more: %+v", who)
	}
	renew.Set("client_id", clientID)
	if w := rig.tokens(renew); w.Code != http.StatusBadRequest {
		t.Errorf("nor does its refresh token: %d", w.Code)
	}
}

func asJSONText(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func TestAnAppThatAsksOnlyToReadGetsAConnectionThatOnlyReads(t *testing.T) {
	rig := newOAuthRig(t)
	app := rig.register(`{"client_name":"Reader","redirect_uris":["http://127.0.0.1:33418/callback"],"token_endpoint_auth_method":"none"}`)
	clientID := app["client_id"].(string)
	verifier, challenge := pkce("reader")
	anna := rig.signIn("anna", "Firefox")
	// an app on the device itself comes back on any port
	code := rig.connect(clientID, "http://127.0.0.1:51200/callback", challenge, "read", anna, `{"roles":["editor"],`+password+`}`)
	w := rig.tokens(url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {"http://127.0.0.1:51200/callback"}, "code_verifier": {verifier},
	})
	issued := decoded(t, w)
	if w.Code != http.StatusOK || issued["scope"] != "read" {
		t.Fatalf("%d %v", w.Code, issued)
	}
	if who := rig.agent(issued["access_token"].(string), "example.com", MCPPath, true); who == nil || !who.ReadOnly {
		t.Errorf("the agent only reads: %+v", who)
	}
}

// A foreign site may send the browser to the authorize endpoint for an app of its own while the page shows the request
// of another, so that the cookie holds the foreign one when the person answers. The answer names the request the page
// showed: one for another request, or for none, ends the request in the cookie and gives no app a code.
func TestAnAnswerCountsOnlyForTheRequestThePageShowed(t *testing.T) {
	rig := newOAuthRig(t)
	anna := rig.signIn("anna", "Firefox")
	request := func(name, redirect string) *http.Cookie {
		app := rig.register(`{"client_name":"` + name + `","redirect_uris":["` + redirect + `"],` +
			`"token_endpoint_auth_method":"none"}`)
		_, challenge := pkce(name)
		w, request := rig.authorize(url.Values{
			"response_type": {"code"}, "client_id": {app["client_id"].(string)}, "redirect_uri": {redirect},
			"code_challenge": {challenge}, "code_challenge_method": {"S256"},
		})
		if w.Code != http.StatusFound || request == nil {
			t.Fatalf("authorize %s: %d %s", name, w.Code, w.Body)
		}
		return request
	}
	known := request("Known app", "https://known.example/cb")
	seen := rig.shown(anna, known)
	foreign := request("Foreign app", "https://foreign.example/cb")
	if rig.shown(anna, foreign) == seen {
		t.Fatal("two requests have the same ID")
	}

	for _, answer := range []struct{ path, body string }{
		{"allow", naming(seen, `{"roles":["editor"],`+password+`}`)},
		{"allow", `{"roles":["editor"],` + password + `}`},
		{"deny", naming(seen, "{}")},
	} {
		w := rig.connecting("POST", "/_camus/auth/oauth/"+answer.path, answer.body, anna, foreign)
		ended := false
		for _, c := range w.Result().Cookies() {
			ended = ended || c.Name == connectCookie && c.MaxAge < 0
		}
		if w.Code != http.StatusConflict || strings.Contains(w.Body.String(), "redirect") || !ended {
			t.Errorf("%s %s with the foreign request in the cookie: %d %s", answer.path, answer.body, w.Code, w.Body)
		}
	}
	// the request the page showed, still in the cookie, is answered
	w := rig.connecting("POST", "/_camus/auth/oauth/allow", naming(seen, `{"roles":["editor"],`+password+`}`), anna, known)
	if back, _ := decoded(t, w)["redirect"].(string); w.Code != http.StatusOK ||
		!strings.HasPrefix(back, "https://known.example/cb?code=") {
		t.Errorf("the request shown: %d %s", w.Code, w.Body)
	}
}

func TestAWrongVerifierSpendsTheCode(t *testing.T) {
	rig := newOAuthRig(t)
	app := rig.register(`{"client_name":"App","redirect_uris":["https://app.example/cb"],"token_endpoint_auth_method":"none"}`)
	clientID := app["client_id"].(string)
	verifier, challenge := pkce("right")
	code := rig.connect(clientID, "https://app.example/cb", challenge, "", rig.signIn("anna", "Firefox"),
		`{"roles":["editor"],`+password+`}`)
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {"https://app.example/cb"}, "code_verifier": {strings.Repeat("w", 43)},
	}
	if w := rig.tokens(form); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "code_verifier") {
		t.Fatalf("a wrong verifier: %d %s", w.Code, w.Body)
	}
	form.Set("code_verifier", verifier)
	if w := rig.tokens(form); w.Code != http.StatusBadRequest {
		t.Errorf("the code is spent: %d %s", w.Code, w.Body)
	}
	if len(rig.refusedAgents(refusedVerifier)) != 1 || len(rig.refusedAgents(refusedCode)) != 1 {
		t.Errorf("the audit hears of both: %v", rig.rec.Find(audit.ActionLogin))
	}
}

func TestAnAppWithASecretSignsInWithIt(t *testing.T) {
	rig := newOAuthRig(t)
	app := rig.register(`{"client_name":"Server app","redirect_uris":["https://app.example/cb"]}`)
	clientID, secret := app["client_id"].(string), app["client_secret"].(string)
	if app["token_endpoint_auth_method"] != "client_secret_basic" || secret == "" {
		t.Fatalf("the default is a secret by Basic: %v", app)
	}
	verifier, challenge := pkce("basic")
	code := rig.connect(clientID, "https://app.example/cb", challenge, "", rig.signIn("anna", "Firefox"),
		`{"roles":["editor"],`+password+`}`)
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {"https://app.example/cb"},
		"code_verifier": {verifier},
	}
	basic := func(id, secret string) func(*http.Request) {
		return func(r *http.Request) { r.SetBasicAuth(url.QueryEscape(id), url.QueryEscape(secret)) }
	}
	if w := rig.tokens(form, basic(clientID, "wrong")); w.Code != http.StatusUnauthorized ||
		decoded(t, w)["error"] != "invalid_client" {
		t.Fatalf("a wrong secret: %d %s", w.Code, w.Body)
	}
	if w := rig.tokens(form, basic(clientID, secret)); w.Code != http.StatusOK {
		t.Fatalf("with its secret: %d %s", w.Code, w.Body)
	}
	if w := rig.tokens(url.Values{"grant_type": {"refresh_token"}, "client_id": {"made-up"}}); w.Code != http.StatusUnauthorized {
		t.Errorf("an app that is not known: %d", w.Code)
	}
}

func TestAnAppSendsThePersonBackOnlyToItsOwnAddresses(t *testing.T) {
	rig := newOAuthRig(t)
	app := rig.register(`{"client_name":"App","redirect_uris":["https://app.example/cb"],"token_endpoint_auth_method":"none"}`)
	clientID := app["client_id"].(string)
	_, challenge := pkce("check")
	base := func() url.Values {
		return url.Values{
			"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {"https://app.example/cb"},
			"code_challenge": {challenge}, "code_challenge_method": {"S256"}, "state": {"x"},
		}
	}
	for name, change := range map[string]func(url.Values){
		"unknown_redirect": func(q url.Values) { q.Set("redirect_uri", "https://evil.example/cb") },
		"unknown_client":   func(q url.Values) { q.Set("client_id", "made-up") },
	} {
		q := base()
		change(q)
		if w, request := rig.authorize(q); w.Header().Get("Location") != ConnectPath+"?error="+name || request != nil {
			t.Errorf("%s is shown, never sent to the app: %v", name, w.Header())
		}
	}
	for name, change := range map[string]func(url.Values){
		"invalid_request":           func(q url.Values) { q.Del("code_challenge") },
		"invalid_request ":          func(q url.Values) { q.Set("code_challenge_method", "plain") },
		"unsupported_response_type": func(q url.Values) { q.Set("response_type", "token") },
		"invalid_target":            func(q url.Values) { q.Set("resource", "https://elsewhere.example/mcp") },
	} {
		q := base()
		change(q)
		w, _ := rig.authorize(q)
		back, _ := url.Parse(w.Header().Get("Location"))
		if back == nil || back.Host != "app.example" || back.Query().Get("error") != strings.TrimSpace(name) ||
			back.Query().Get("state") != "x" {
			t.Errorf("%s goes back to the app: %v", name, w.Header())
		}
	}
	for _, body := range []string{
		`{"redirect_uris":["javascript:alert(1)"]}`,
		`{"redirect_uris":["http://evil.example/cb"]}`,
		`{"redirect_uris":["https://app.example/cb#x"]}`,
		`{"redirect_uris":[]}`,
	} {
		w := rig.call("POST", "/_camus/oauth/register", "application/json", body)
		if w.Code != http.StatusBadRequest || decoded(t, w)["error"] != "invalid_redirect_uri" {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if w := rig.call("POST", "/_camus/oauth/register", "application/json",
		`{"redirect_uris":["cursor://anysphere.cursor/callback"],"token_endpoint_auth_method":"none"}`); w.Code != http.StatusCreated {
		t.Errorf("an app on the device comes back by its scheme: %d %s", w.Code, w.Body)
	}

	// An app that can do more gets what Camus does; one that cannot sign in with a code gets nothing.
	w := rig.call("POST", "/_camus/oauth/register", "application/json", `{"redirect_uris":["https://app.example/cb"],`+
		`"grant_types":["authorization_code","refresh_token","client_credentials"],"response_types":["code","token"]}`)
	if kinds, _ := json.Marshal(decoded(t, w)["grant_types"]); w.Code != http.StatusCreated ||
		string(kinds) != `["authorization_code","refresh_token"]` {
		t.Errorf("more than Camus does: %d %s", w.Code, w.Body)
	}
	for _, kinds := range []string{`"grant_types":["client_credentials"]`, `"response_types":["token"]`} {
		w := rig.call("POST", "/_camus/oauth/register", "application/json",
			`{"redirect_uris":["https://app.example/cb"],`+kinds+`}`)
		if w.Code != http.StatusBadRequest || decoded(t, w)["error"] != "invalid_client_metadata" {
			t.Errorf("%s: %d %s", kinds, w.Code, w.Body)
		}
	}

	// The person says no: the app hears access_denied.
	_, request := rig.authorize(base())
	anna := rig.signIn("anna", "Firefox")
	w = rig.connecting("POST", "/_camus/auth/oauth/deny", naming(rig.shown(anna, request), "{}"), anna, request)
	back, _ := url.Parse(decoded(t, w)["redirect"].(string))
	if w.Code != http.StatusOK || back.Query().Get("error") != "access_denied" || back.Host != "app.example" {
		t.Errorf("denied: %d %v", w.Code, back)
	}
}

func TestAnAppDescribedByADocumentIsReadWhenAPersonConnectsIt(t *testing.T) {
	rig := newOAuthRig(t)
	var document string
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(document))
	}))
	defer site.Close()
	clientID := site.URL + "/oauth/client.json"
	// as claude.ai describes itself: with a grant type Camus does not have, which it leaves aside
	document = `{"client_id":"` + clientID + `","client_name":"Docs app","client_uri":"https://docs.example",` +
		`"redirect_uris":["https://docs.example/cb"],"token_endpoint_auth_method":"none","grant_types":` +
		`["authorization_code","refresh_token","urn:ietf:params:oauth:grant-type:jwt-bearer"],"response_types":["code"]}`

	// from the internet alone: the server itself is no address the reader reaches
	if _, err := rig.s.document(context.Background(), clientID); err == nil ||
		!strings.Contains(err.Error(), "no address on the internet") {
		t.Fatalf("the reader refuses the loopback: %v", err)
	}
	rig.s.ClientDocuments = site.Client()

	verifier, challenge := pkce("docs")
	anna := rig.signIn("anna", "Firefox")
	query := url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {"https://docs.example/cb"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}
	_, request := rig.authorize(query)
	w := rig.connecting("GET", "/_camus/auth/oauth/request", "", anna, request)
	shown := decoded(t, w)
	client, _ := shown["client"].(map[string]any)
	if w.Code != http.StatusOK || client["name"] != "Docs app" || client["document"] != clientID {
		t.Fatalf("the page shows the app as its document says: %d %v", w.Code, shown)
	}
	code := rig.connect(clientID, "https://docs.example/cb", challenge, "", anna, `{"roles":["editor"],`+password+`}`)
	w = rig.tokens(url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {"https://docs.example/cb"}, "code_verifier": {verifier},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if views, _ := rig.s.TokenViews("anna"); len(views) != 1 || views[0].Client.Document != clientID {
		t.Errorf("My account names the document: %+v", views)
	}

	// an address the document does not name is never sent anything
	query.Set("redirect_uri", "https://evil.example/cb")
	_, request = rig.authorize(query)
	if w := rig.connecting("GET", "/_camus/auth/oauth/request", "", anna, request); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("an address the document does not name: %d %s", w.Code, w.Body)
	}
	// a document that names another app counts for nothing
	rig.s.documents = documents{}
	document = strings.Replace(document, `"client_id":"`+clientID, `"client_id":"https://other.example/c.json`, 1)
	query.Set("redirect_uri", "https://docs.example/cb")
	_, request = rig.authorize(query)
	if w := rig.connecting("GET", "/_camus/auth/oauth/request", "", anna, request); w.Code != http.StatusBadGateway {
		t.Errorf("another client_id: %d %s", w.Code, w.Body)
	}
}
