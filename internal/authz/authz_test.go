package authz

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ---- Ways of signing in --------------------------------------------------------------------------------

type fakeAuth struct{ p *Principal }

func (f fakeAuth) Authenticate(*http.Request) *Principal { return f.p }

func forged() *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Auth-Request-User", "mallory")
	r.Header.Set("X-Auth-Request-Groups", "admin")
	return r
}

// Without an explicitly configured header there is no header mode: otherwise any client could claim to be an
// administrator.
func TestHeaderModeNeedsExplicitConfiguration(t *testing.T) {
	policy := &Policy{}
	if pr := policy.Authenticate(forged()); pr != nil {
		t.Fatalf("forged headers must not authenticate when no header is configured: %+v", pr)
	}
	if _, err := policy.Require(forged(), "admin"); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("%v", err)
	}
	policy = &Policy{UserHeader: "X-Auth-Request-User", GroupsHeader: "X-Auth-Request-Groups"}
	if pr := policy.Authenticate(forged()); pr == nil || pr.User != "mallory" || pr.Source != "header" || !pr.Has("admin") {
		t.Errorf("with a configured gateway the headers are trusted (that is the contract): %+v", pr)
	}
	// the groups of the gateway count as groups and as roles
	r := forged()
	r.Header.Set("X-Auth-Request-Groups", " editors, editor ,")
	if pr := policy.Authenticate(r); len(pr.Groups) != 2 || pr.Groups[0] != "editors" || !pr.Has("editor") {
		t.Errorf("groups: %+v", pr)
	}
	// the address and the name, where the gateway sends them
	policy.EmailHeader, policy.NameHeader = "X-Auth-Request-Email", "X-Auth-Request-Name"
	r = forged()
	r.Header.Set("X-Auth-Request-Email", " Mallory@Example.org ")
	r.Header.Set("X-Auth-Request-Name", "Mallory Malle")
	if pr := policy.Authenticate(r); pr.Email != "mallory@example.org" || pr.Name != "Mallory Malle" {
		t.Errorf("address and name: %+v", pr)
	}
	r.Header.Set("X-Auth-Request-Email", "no address")
	r.Header.Set("X-Auth-Request-Name", "two\nlines")
	if pr := policy.Authenticate(r); pr.Email != "" || pr.Name != "" {
		t.Errorf("what is no address, or no name: %+v", pr)
	}
	// A different header name does not count.
	r = httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Other", "x")
	if (&Policy{UserHeader: "X-Auth-Request-User"}).Authenticate(r) != nil {
		t.Error("only the configured header")
	}
}

func TestAuthenticatorsComeFirstThenHeaderThenDev(t *testing.T) {
	local := &Principal{User: "lokal", Source: "local", Roles: []string{"editor"}}
	policy := &Policy{UserHeader: "X-Auth-Request-User", DevUser: "dev", DevRoles: []string{"admin"}, DevGroups: []string{"editors"}, Authenticators: []Authenticator{fakeAuth{nil}, fakeAuth{local}}}
	if pr := policy.Authenticate(forged()); pr != local {
		t.Errorf("a session wins over a header: %+v", pr)
	}
	policy.Authenticators = []Authenticator{fakeAuth{nil}}
	if pr := policy.Authenticate(forged()); pr.User != "mallory" {
		t.Errorf("header next: %+v", pr)
	}
	if pr := policy.Authenticate(httptest.NewRequest("GET", "/", nil)); pr == nil || pr.User != "dev" || pr.Source != "dev" || pr.Groups[0] != "editors" {
		t.Errorf("dev user last: %+v", pr)
	}
	if pr := (&Policy{Authenticators: []Authenticator{fakeAuth{nil}}}).Authenticate(httptest.NewRequest("GET", "/", nil)); pr != nil {
		t.Errorf("nobody: %+v", pr)
	}
}

func TestPasswordChangeRestrictsAnAccount(t *testing.T) {
	restricted := &Principal{User: "newcomer", Roles: []string{"editor", "admin"}, MustChangePassword: true}
	pol := &Policy{Authenticators: []Authenticator{fakeAuth{restricted}}}
	if _, err := pol.Require(httptest.NewRequest("GET", "/", nil), "editor"); !errors.Is(err, ErrPasswordChange) {
		t.Errorf("even an admin role does not help before the change: %v", err)
	}
	if restricted.HasAny("editor") {
		t.Error("nor any role at all")
	}
}

func TestLoginRedirect(t *testing.T) {
	policy := &Policy{Login: func(*http.Request) string { return "/_camus/login" }}
	nav := func(method, target string, h map[string]string) *http.Request {
		r := httptest.NewRequest(method, target, nil)
		for k, v := range h {
			r.Header.Set(k, v)
		}
		return r
	}
	for name, tc := range map[string]struct {
		r    *http.Request
		want string
	}{
		"browser":        {nav("GET", "/_camus/ui/?x=1", map[string]string{"Accept": "text/html,application/xhtml+xml"}), "/_camus/login?next=%2F_camus%2Fui%2F%3Fx%3D1"},
		"fetch metadata": {nav("GET", "/a", map[string]string{"Sec-Fetch-Mode": "navigate"}), "/_camus/login?next=%2Fa"},
		"head":           {nav("HEAD", "/a", map[string]string{"Accept": "text/html"}), "/_camus/login?next=%2Fa"},
		"api call":       {nav("GET", "/_camus/api/me", map[string]string{"Accept": "application/json"}), ""},
		"fetch default":  {nav("GET", "/_camus/api/me", map[string]string{"Accept": "*/*"}), ""},
		"post":           {nav("POST", "/a", map[string]string{"Accept": "text/html"}), ""},
	} {
		got, ok := policy.LoginRedirect(tc.r)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("%s: %q %v, want %q", name, got, ok, tc.want)
		}
	}
	if _, ok := (&Policy{}).LoginRedirect(nav("GET", "/a", map[string]string{"Accept": "text/html"})); ok {
		t.Error("no login page configured: no redirect")
	}
}

func TestASessionLastsAndEndsWithoutARequestAsTheSettingsSay(t *testing.T) {
	for _, tc := range []struct {
		ttl, idle   string
		lasts, ends time.Duration
		err         string
	}{
		{lasts: 12 * time.Hour, ends: time.Hour},
		{ttl: "30m", lasts: 30 * time.Minute, ends: 30 * time.Minute},
		{ttl: "8h", idle: "15m", lasts: 8 * time.Hour, ends: 15 * time.Minute},
		{ttl: "1h", idle: "2h", err: "session_idle: 2h0m0s is longer than a session lasts"},
		{idle: "30s", err: "session_idle: \"30s\" is not a duration of at least a minute"},
		{ttl: "long", err: "session_ttl"},
	} {
		lasts, ends, err := LocalConfig{SessionTTL: tc.ttl, SessionIdle: tc.idle}.Sessions()
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s/%s: %v, want %q", tc.ttl, tc.idle, err, tc.err)
			}
			continue
		}
		if err != nil || lasts != tc.lasts || ends != tc.ends {
			t.Errorf("%s/%s: %v %v %v", tc.ttl, tc.idle, lasts, ends, err)
		}
	}
}

func TestTheAPITokensAreOnAndLastAYearUnlessTheSettingsSayOtherwise(t *testing.T) {
	off := false
	for _, tc := range []struct {
		tokens  APITokens
		enabled bool
		lasts   time.Duration
		err     string
	}{
		{enabled: true, lasts: 365 * 24 * time.Hour},
		{tokens: APITokens{Enabled: &off}, lasts: 365 * 24 * time.Hour},
		{tokens: APITokens{MaxTTL: "720h"}, enabled: true, lasts: 30 * 24 * time.Hour},
		{tokens: APITokens{MaxTTL: "1h"}, err: "max_ttl: \"1h\" is not a duration of at least a day"},
		{tokens: APITokens{MaxTTL: "a year"}, err: "max_ttl"},
	} {
		enabled, lasts, err := LocalConfig{APITokens: tc.tokens}.Tokens()
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%+v: %v, want %q", tc.tokens, err, tc.err)
			}
			continue
		}
		if err != nil || enabled != tc.enabled || lasts != tc.lasts {
			t.Errorf("%+v: %v %v %v", tc.tokens, enabled, lasts, err)
		}
	}
}
