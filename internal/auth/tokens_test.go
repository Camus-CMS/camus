package auth

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
)

// makeToken makes a token in the session of the cookie and returns the answer.
func (g *sessionRig) makeToken(c *http.Cookie, body string) (*httptest.ResponseRecorder, string, TokenView) {
	g.t.Helper()
	w := g.do("POST", "/_camus/auth/tokens", body, c)
	var out struct {
		Token string    `json:"token"`
		View  TokenView `json:"view"`
	}
	if w.Code == http.StatusCreated {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			g.t.Fatal(err)
		}
	}
	return w, out.Token, out.View
}

// script returns who a request of a script with the token to path is, nil for nobody.
func (g *sessionRig) script(token, path, ip string) *authz.Principal {
	r := httptest.NewRequest("GET", path, nil)
	r.RemoteAddr = ip + ":4711"
	r.Header.Set("Authorization", "Bearer "+token)
	return g.s.Authenticate(r)
}

func (g *sessionRig) refusedTokens(reason string) []audit.Event {
	var out []audit.Event
	for _, event := range g.rec.Find(audit.ActionLogin) {
		if event.Actor.Via == ViaToken && event.Details["reason"] == reason {
			out = append(out, event)
		}
	}
	return out
}

const password = `"password":"a good password"`

func TestAScriptReachesTheAPIWithItsTokenAndTheRolesItNames(t *testing.T) {
	env := newSessionRig(t)
	if _, err := env.s.UpdateUser(context.Background(), "root", "anna", UserUpdate{Roles: &[]string{"editor", "publisher"}}); err != nil {
		t.Fatal(err)
	}
	anna := env.signIn("anna", "Firefox")
	w, token, view := env.makeToken(anna, `{"name":" Backup ","roles":["editor"],"days":30,`+password+`}`)
	if w.Code != http.StatusCreated || !strings.HasPrefix(token, "camus_"+view.ID+"_") || view.Name != "Backup" ||
		!view.Expires.Equal(env.clk.now().Add(30*24*time.Hour)) {
		t.Fatalf("made: %d %s", w.Code, w.Body)
	}
	data, _ := os.ReadFile(filepath.Join(env.dir, "users.json"))
	_, secret, _ := parseToken(token)
	if strings.Contains(string(data), secret) || !strings.Contains(string(data), hashSecret(secret)) {
		t.Error("the file keeps the hash of the secret, never the secret")
	}

	env.clk.advance(time.Minute)
	who := env.script(token, "/_camus/api/changes", "10.0.0.7")
	if who == nil || who.User != "anna" || who.Via != ViaToken || who.Token != view.ID || who.Session != "" ||
		!slices.Equal(who.Roles, []string{"editor"}) {
		t.Fatalf("the script is anna with the roles of the token: %+v", who)
	}
	if user, saved, _ := env.s.Store.GetByToken(view.ID); !saved.LastUsed.Equal(env.clk.now()) || saved.LastIP != "10.0.0.7" ||
		user.Username != "anna" {
		t.Errorf("the last request is noted: %+v", saved)
	}
	if env.script(token, "/_camus/ui/", "10.0.0.7") != nil || env.script(token, "/_camus/auth/sessions", "10.0.0.7") != nil {
		t.Error("a token counts for the API only")
	}
	r := httptest.NewRequest("POST", "/_camus/auth/tokens", strings.NewReader(`{"name":"x","roles":["editor"],"days":1}`))
	r.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	env.mux.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("a script makes itself no other token: %d", w.Code)
	}

	// the roles are those of the token as far as the account has them now
	if _, err := env.s.UpdateUser(context.Background(), "root", "anna", UserUpdate{Roles: &[]string{"publisher"}}); err != nil {
		t.Fatal(err)
	}
	if who := env.script(token, "/_camus/api/changes", "10.0.0.7"); who == nil || len(who.Roles) != 0 {
		t.Errorf("a role the account lost the token lost too: %+v", who)
	}

	made := env.rec.Find(audit.ActionTokenCreate)
	if len(made) != 1 || made[0].Target["user"] != "anna" || made[0].Target["token"] != view.ID ||
		made[0].Actor.Session != SessionID(anna.Value) || made[0].Details["name"] != "Backup" ||
		!slices.Equal(made[0].Details["roles"].([]string), []string{"editor"}) {
		t.Fatalf("the token made is recorded: %+v", made)
	}
	if updated := env.rec.Find(audit.ActionUserUpdate); len(updated) != 2 {
		t.Errorf("a token is no change of the account, its last request neither: %+v", updated)
	}

	w = env.do("GET", "/_camus/auth/tokens", "", anna)
	var list struct {
		Tokens  []TokenView `json:"tokens"`
		Enabled bool        `json:"enabled"`
		Roles   []string    `json:"roles"`
		Days    int         `json:"days"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list.Tokens) != 1 || !list.Enabled ||
		!slices.Equal(list.Roles, []string{"publisher"}) || list.Days != 365 || strings.Contains(w.Body.String(), secret) {
		t.Errorf("the list: %s", w.Body)
	}
}

func TestATokenIsMadeOnlyWithThePasswordAndTheRolesOfItsAccount(t *testing.T) {
	env := newSessionRig(t)
	anna := env.signIn("anna", "Firefox")
	for body, want := range map[string]int{
		`{"name":"x","roles":["editor"],"days":30,"password":"wrong"}`: http.StatusForbidden,
		`{"name":"x","roles":["admin"],"days":30,` + password + `}`:    http.StatusUnprocessableEntity,
		`{"name":"x","roles":[],"days":30,` + password + `}`:           http.StatusUnprocessableEntity,
		`{"name":"x","roles":["editor"],"days":0,` + password + `}`:    http.StatusUnprocessableEntity,
		`{"name":"x","roles":["editor"],"days":366,` + password + `}`:  http.StatusUnprocessableEntity,
		`{"name":"  ","roles":["editor"],"days":30,` + password + `}`:  http.StatusUnprocessableEntity,
	} {
		if w, _, _ := env.makeToken(anna, body); w.Code != want {
			t.Errorf("%s: %d %s, want %d", body, w.Code, w.Body, want)
		}
	}
	for range 20 {
		if w, _, _ := env.makeToken(anna, `{"name":"x","roles":["editor"],"days":1,`+password+`}`); w.Code != http.StatusCreated {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	if w, _, _ := env.makeToken(anna, `{"name":"x","roles":["editor"],"days":1,`+password+`}`); w.Code != http.StatusConflict {
		t.Errorf("an account has at most 20: %d", w.Code)
	}

	// a session weaker than the sign-ins of the account need to be now makes none
	env.s.secondFactor = SecondFactorRequired
	ben := env.signIn("ben", "Safari")
	if w, _, _ := env.makeToken(ben, `{"name":"x","roles":["editor"],"days":1,`+password+`}`); w.Code != http.StatusForbidden ||
		!strings.Contains(w.Body.String(), "sign out and in again") {
		t.Errorf("a sign-in without a second factor: %d %s", w.Code, w.Body)
	}
}

func TestAnAccountWithoutAPasswordMakesATokenRightAfterItsSignIn(t *testing.T) {
	env := newSessionRig(t)
	if _, err := env.s.Store.Create(context.Background(), User{
		Username: "cleo", Email: "cleo@example.org", Roles: []string{"editor"},
		Identities: []Identity{{Provider: "google", Subject: "4711"}},
	}); err != nil {
		t.Fatal(err)
	}
	user, _ := env.s.Store.Get("cleo")
	r := req("10.0.0.9")
	w := httptest.NewRecorder()
	env.s.issue(w, r, user, "google", authz.Factors{})
	cleo := sessionCookie(w)
	if w, _, _ := env.makeToken(cleo, `{"name":"x","roles":["editor"],"days":1}`); w.Code != http.StatusCreated {
		t.Fatalf("a fresh sign-in: %d %s", w.Code, w.Body)
	}
	env.clk.advance(16 * time.Minute)
	if w, _, _ := env.makeToken(cleo, `{"name":"x","roles":["editor"],"days":1}`); w.Code != http.StatusForbidden {
		t.Errorf("a sign-in of more than 15 minutes ago: %d %s", w.Code, w.Body)
	}
}

func TestATokenEndsWhenItExpiresOrIsRevokedAndCountsNothingWhileItsAccountIsLocked(t *testing.T) {
	env := newSessionRig(t)
	anna := env.signIn("anna", "Firefox")
	_, token, view := env.makeToken(anna, `{"name":"Deployment","roles":["editor"],"days":2,`+password+`}`)
	_, short, _ := env.makeToken(anna, `{"name":"Kurz","roles":["editor"],"days":1,`+password+`}`)
	api := "/_camus/api/changes"

	if err := env.s.SetPassword(context.Background(), "root", "anna", "a new good password", false); err != nil {
		t.Fatal(err)
	}
	if env.script(token, api, "10.0.0.7") == nil || env.who(anna) != "" {
		t.Fatal("a new password ends the sessions, not the tokens")
	}
	locked, unlocked := true, false
	if _, err := env.s.UpdateUser(context.Background(), "root", "anna", UserUpdate{Disabled: &locked}); err != nil {
		t.Fatal(err)
	}
	if env.script(token, api, "10.0.0.7") != nil {
		t.Fatal("a locked account's token counts for nothing")
	}
	if _, err := env.s.UpdateUser(context.Background(), "root", "anna", UserUpdate{Disabled: &unlocked}); err != nil {
		t.Fatal(err)
	}
	if env.script(token, api, "10.0.0.7") == nil {
		t.Fatal("unlocked, it counts again")
	}

	env.clk.advance(24 * time.Hour)
	if env.script(short, api, "10.0.0.7") != nil {
		t.Fatal("an expired token counts for nothing")
	}
	if expired := env.refusedTokens(refusedTokenExpired); len(expired) != 1 || expired[0].Target["user"] != "anna" {
		t.Errorf("the expired token is recorded: %+v", expired)
	}
	views, _ := env.s.TokenViews("anna")
	if len(views) != 2 || !views[0].Expired || views[1].Expired {
		t.Errorf("an expired token stays in the list until it is revoked: %+v", views)
	}

	anna = env.signIn("anna", "Firefox")
	if w := env.do("DELETE", "/_camus/auth/tokens/"+view.ID, "", anna); w.Code != http.StatusNoContent ||
		env.script(token, api, "10.0.0.8") != nil {
		t.Fatalf("revoked: %d %s", w.Code, w.Body)
	}
	if w := env.do("DELETE", "/_camus/auth/tokens/"+view.ID, "", anna); w.Code != http.StatusNotFound {
		t.Errorf("revoked twice: %d", w.Code)
	}
	revoked := env.rec.Find(audit.ActionTokenRevoke)
	if len(revoked) != 1 || revoked[0].Target["token"] != view.ID || revoked[0].Actor.User != "anna" {
		t.Fatalf("the revocation is recorded: %+v", revoked)
	}
	if wrong := env.refusedTokens(refusedToken); len(wrong) != 1 || wrong[0].Target != nil {
		t.Errorf("the revoked token is refused, as one of no account: %+v", wrong)
	}
}

func TestWrongTokensAreThrottledApartFromTheSignIns(t *testing.T) {
	env := newSessionRig(t)
	anna := env.signIn("anna", "Firefox")
	_, token, _ := env.makeToken(anna, `{"name":"Backup","roles":["editor"],"days":2,`+password+`}`)
	forged := token[:len(token)-4] + "AAAA"
	if forged == token {
		forged = token[:len(token)-4] + "BBBB"
	}
	for range 5 {
		if env.script(forged, "/_camus/api/changes", "10.0.0.66") != nil {
			t.Fatal("a wrong secret counts for nothing")
		}
	}
	if env.script(token, "/_camus/api/changes", "10.0.0.66") != nil {
		t.Fatal("after five wrong ones the address waits")
	}
	if env.script(token, "/_camus/api/changes", "10.0.0.67") == nil {
		t.Fatal("another address goes on")
	}
	if _, ok := env.s.Throttle.Check(t.Context(), "anna", "10.0.0.66"); !ok {
		t.Error("a script with a wrong token locks no person of its address out of signing in")
	}
	if env.script("Mustermann", "/_camus/api/changes", "10.0.0.68") != nil {
		t.Error("something else entirely")
	}
	if wrong := env.refusedTokens(refusedToken); len(wrong) != 6 || wrong[0].Target["user"] != "anna" || wrong[5].Target != nil {
		t.Errorf("each is recorded, with the account where the ID names one: %+v", wrong)
	}
	if len(env.refusedTokens(refusedThrottled)) != 1 {
		t.Error("the one that waits as well")
	}
}

func TestNoTokenCountsWhileTheyAreSwitchedOff(t *testing.T) {
	env := newSessionRig(t)
	anna := env.signIn("anna", "Firefox")
	_, token, view := env.makeToken(anna, `{"name":"Backup","roles":["editor"],"days":2,`+password+`}`)
	off, err := NewService(Config{Dir: env.dir, Now: env.clk.now, NoTokens: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	off.audit = env.rec
	env.s = off
	env.mux = http.NewServeMux()
	off.Register(env.mux)
	if env.script(token, "/_camus/api/changes", "10.0.0.7") != nil || len(env.refusedTokens(refusedTokensOff)) != 1 {
		t.Fatal("switched off, a token counts for nothing")
	}
	if w, _, _ := env.makeToken(anna, `{"name":"x","roles":["editor"],"days":1,`+password+`}`); w.Code != http.StatusNotFound {
		t.Errorf("and none is made: %d", w.Code)
	}
	if w := env.do("GET", "/_camus/auth/tokens", "", anna); !strings.Contains(w.Body.String(), `"enabled":false`) ||
		!strings.Contains(w.Body.String(), view.ID) {
		t.Errorf("those made before are listed, to be revoked: %s", w.Body)
	}
	if _, err := NewService(Config{Dir: env.dir, TokenTTL: time.Hour}); err == nil {
		t.Error("a token lasts at least a day")
	}
}

func TestATokenIsReadOnlyInItsOwnForm(t *testing.T) {
	for value, ok := range map[string]bool{
		"camus_0123456789abcdef_" + strings.Repeat("A", 43): true,
		"camus_0123456789abcdef_" + strings.Repeat("A", 42): false,
		"camus_0123456789ABCDEF_" + strings.Repeat("A", 43): false,
		"camus_0123456789abcdef" + strings.Repeat("A", 44):  false,
		"camus_0123456789abcdef_" + strings.Repeat("+", 43): false,
		"other_0123456789abcdef_" + strings.Repeat("A", 43): false,
		"": false,
	} {
		if _, _, got := parseToken(value); got != ok {
			t.Errorf("%q: %v", value, got)
		}
	}
}

// tokenPolicy is a policy that wants no second factor and allows the tokens only the roles of allowed.
type tokenPolicy struct{ allowed []string }

func (tokenPolicy) Needs(SignInAccount) authz.Strength { return authz.OneFactor }

func (p tokenPolicy) TokenRole(_ SignInAccount, role string) bool {
	return slices.Contains(p.allowed, role)
}

func TestThePolicyOfTheSignInKeepsTokensFromRoles(t *testing.T) {
	env := newSessionRig(t)
	if _, err := env.s.UpdateUser(context.Background(), "root", "anna", UserUpdate{Roles: &[]string{"editor", "publisher"}}); err != nil {
		t.Fatal(err)
	}
	anna := env.signIn("anna", "Firefox")
	_, before, early := env.makeToken(anna, `{"name":"Both","roles":["editor","publisher"],"days":30,`+password+`}`)
	if before == "" {
		t.Fatal("without a policy a token has the roles of its account")
	}
	env.s.policy = tokenPolicy{allowed: []string{"editor"}}

	if w, _, _ := env.makeToken(anna, `{"name":"x","roles":["editor","publisher"],"days":30,`+password+`}`); w.Code != http.StatusForbidden ||
		!strings.Contains(w.Body.String(), "policy of the sign-in") {
		t.Errorf("a role the policy does not allow: %d %s", w.Code, w.Body)
	}
	w, token, view := env.makeToken(anna, `{"name":"Editor","roles":["editor"],"days":30,`+password+`}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("a role it allows: %d %s", w.Code, w.Body)
	}
	if who := env.script(token, "/_camus/api/changes", "10.0.0.7"); who == nil || !slices.Equal(who.Roles, []string{"editor"}) {
		t.Errorf("the token it allows counts: %+v", who)
	}
	if env.script(before, "/_camus/api/changes", "10.0.0.7") != nil || len(env.refusedTokens(refusedTokenPolicy)) != 1 {
		t.Error("one made before with a role the policy does not allow counts for nothing, and the audit hears of it")
	}

	// a role the account lost is no longer one of the token's, so the policy does not refuse it for that
	if _, err := env.s.UpdateUser(context.Background(), "root", "anna", UserUpdate{Roles: &[]string{"editor"}}); err != nil {
		t.Fatal(err)
	}
	if who := env.script(before, "/_camus/api/changes", "10.0.0.7"); who == nil || !slices.Equal(who.Roles, []string{"editor"}) {
		t.Errorf("the roles that count are those the policy allows: %+v", who)
	}
	if _, err := env.s.UpdateUser(context.Background(), "root", "anna", UserUpdate{Roles: &[]string{"editor", "publisher"}}); err != nil {
		t.Fatal(err)
	}

	w = env.do("GET", "/_camus/auth/tokens", "", anna)
	var list struct {
		Tokens []TokenView `json:"tokens"`
		Roles  []string    `json:"roles"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || !slices.Equal(list.Roles, []string{"editor"}) {
		t.Fatalf("the roles to choose are those the policy allows: %s", w.Body)
	}
	for _, listed := range list.Tokens {
		if listed.Refused != (listed.ID == early.ID) || listed.ID != early.ID && listed.ID != view.ID {
			t.Errorf("the list marks the token the policy refuses: %+v", listed)
		}
	}
}

func TestATokenOnlyReadsOrIsLimitedToSitesItsAccountSees(t *testing.T) {
	env := newSessionRig(t)
	if _, err := env.s.UpdateUser(context.Background(), "root", "anna", UserUpdate{Roles: &[]string{"editor", "publisher"}}); err != nil {
		t.Fatal(err)
	}
	anna := env.signIn("anna", "Firefox")
	if w, _, _ := env.makeToken(anna, `{"name":"x","roles":["editor"],"days":30,"sites":["blog"],`+password+`}`); w.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(w.Body.String(), `there is no site \"blog\"`) {
		t.Errorf("a server without sites limits no token: %d %s", w.Code, w.Body)
	}
	env.s.Sites = func(who *authz.Principal) []string {
		if who.User == "anna" {
			return []string{"blog", "demo"}
		}
		return []string{"demo"}
	}
	w := env.do("GET", "/_camus/auth/tokens", "", anna)
	var list struct{ Sites []string }
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || !slices.Equal(list.Sites, []string{"blog", "demo"}) {
		t.Errorf("the sites to choose from are those the account sees: %s", w.Body)
	}
	for sites, want := range map[string]string{
		`["internal"]`:    `there is no site \"internal\"`,
		`["blog","blog"]`: `\"blog\" names no site`,
		`["../x"]`:        `\"../x\" names no site`,
	} {
		w, _, _ := env.makeToken(anna, `{"name":"x","roles":["editor"],"days":30,"sites":`+sites+`,`+password+`}`)
		if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s", sites, w.Code, w.Body)
		}
	}
	if _, err := env.s.UpdateUser(context.Background(), "root", "ben", UserUpdate{Roles: &[]string{"admin"}}); err != nil {
		t.Fatal(err)
	}
	if w, _, _ := env.makeToken(env.signIn("ben", "Firefox"), `{"name":"x","roles":["admin"],"days":30,"sites":["demo"],`+password+`}`); w.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(w.Body.String(), "no role admin") {
		t.Errorf("an administrator's token limited to sites: %d %s", w.Code, w.Body)
	}

	w, token, view := env.makeToken(anna, `{"name":"Export","roles":["editor"],"days":30,"read_only":true,"sites":["blog"],`+password+`}`)
	if w.Code != http.StatusCreated || !view.ReadOnly || !slices.Equal(view.Sites, []string{"blog"}) {
		t.Fatalf("made: %d %s", w.Code, w.Body)
	}
	who := env.script(token, "/_camus/api/changes", "10.0.0.7")
	if who == nil || !who.ReadOnly || !slices.Equal(who.Sites, []string{"blog"}) || !who.Limited() || who.Reaches("demo") {
		t.Fatalf("the script only reads, in the blog: %+v", who)
	}
	made := env.rec.Find(audit.ActionTokenCreate)
	if len(made) != 1 || made[0].Details["read_only"] != true || !slices.Equal(made[0].Details["sites"].([]string), []string{"blog"}) {
		t.Errorf("the record names what the token is limited to: %+v", made)
	}
	_, other, _ := env.makeToken(anna, `{"name":"Deploy","roles":["editor"],"days":30,"read_only":false,"sites":[],`+password+`}`)
	if who := env.script(other, "/_camus/api/changes", "10.0.0.7"); who == nil || who.ReadOnly || who.Sites != nil || who.Limited() {
		t.Errorf("a token without limits: %+v", who)
	}
	if made := env.rec.Find(audit.ActionTokenCreate); len(made) != 2 || made[1].Details["read_only"] != nil || made[1].Details["sites"] != nil {
		t.Errorf("the record of a token without limits: %+v", made[1:])
	}
}
