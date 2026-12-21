package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/authz"
)

// fakeProvider signs in whoever its endpoint names (?sub=…&email=…), as a service would after its own checks.
type fakeProvider struct {
	name, title string
	create      bool
	host        Host
}

func (f *fakeProvider) Info() ProviderInfo {
	return ProviderInfo{Name: f.name, Kind: KindRedirect, Title: f.title, Start: "/_camus/auth/" + f.name + "/start"}
}

func (f *fakeProvider) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/auth/"+f.name+"/callback", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		f.host.Complete(w, r, Person{
			Provider:      f.name,
			Subject:       query.Get("sub"),
			Email:         query.Get("email"),
			EmailVerified: query.Get("verified") != "no",
			Name:          query.Get("name"),
		}, f.create, query.Get("next"))
	})
}

func init() {
	RegisterProvider("fake", func(cfg authz.ProviderConfig, host Host) (Provider, error) {
		var entry struct {
			Name   string `yaml:"name"`
			Type   string `yaml:"type"`
			Title  string `yaml:"title"`
			Create bool   `yaml:"create"`
		}
		if err := cfg.Decode(&entry); err != nil {
			return nil, err
		}
		if entry.Title == "" {
			return nil, errors.New("title is required")
		}
		return &fakeProvider{name: entry.Name, title: entry.Title, create: entry.Create, host: host}, nil
	})
}

// providers reads authz.providers from YAML, as the configuration does.
func providers(t *testing.T, src string) []authz.ProviderConfig {
	t.Helper()
	var policy authz.Policy
	if err := yaml.UnmarshalWithOptions([]byte(src), &policy, yaml.Strict()); err != nil {
		t.Fatal(err)
	}
	return policy.Providers
}

func TestProvidersAreConfiguredByTypeAndName(t *testing.T) {
	svc, _, _ := newService(t, false)
	for src, want := range map[string]string{
		"providers: [{name: x, type: nope}]":                                            `unknown type "nope" (known: fake)`,
		"providers: [{name: Google, type: fake, title: G}]":                             "name must be",
		"providers: [{type: fake, title: G}]":                                           "authz.providers[0]: name must be",
		"providers: [{name: password, type: fake, title: G}]":                           `the name "password" is taken`,
		"providers: [{name: passkey, type: fake, title: G}]":                            `the name "passkey" is taken`,
		"providers: [{name: g, type: fake, title: G}, {name: g, type: fake, title: H}]": `authz.providers[1] (g): the name "g" is taken`,
		"providers: [{name: g, type: fake}]":                                            "authz.providers[0] (g): title is required",
		"providers: [{name: g, type: fake, title: G, color: red}]":                      "color",
	} {
		if err := svc.AddProviders(providers(t, src)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", src, err, want)
		}
	}
	if len(svc.Providers()) != 2 {
		t.Fatal("a provider that fails is not added")
	}
	if err := svc.AddProviders(providers(t, "providers:\n  - name: club\n    type: fake\n    title: Club\n")); err != nil {
		t.Fatal(err)
	}
	got := svc.Providers()
	if len(got) != 3 || got[0] != (ProviderInfo{Name: "password", Kind: KindPassword, Title: "Password"}) ||
		got[1] != (ProviderInfo{Name: "passkey", Kind: KindPasskey, Title: "Passkey"}) ||
		got[2] != (ProviderInfo{Name: "club", Kind: KindRedirect, Title: "Club", Start: "/_camus/auth/club/start"}) {
		t.Errorf("providers: %+v", got)
	}
	if info, ok := svc.ProviderInfo("club"); !ok || info.Title != "Club" {
		t.Errorf("ProviderInfo: %+v %v", info, ok)
	}
	defer func() {
		if recover() == nil {
			t.Error("a type registered twice is a programming error")
		}
	}()
	RegisterProvider("fake", func(authz.ProviderConfig, Host) (Provider, error) { return nil, nil })
}

func TestAnInvitationIsLinkedAtTheFirstSignInAndOnlyTheSubjectCountsAfterwards(t *testing.T) {
	svc, clk, _ := newService(t, false)
	anna, temp, err := svc.CreateUser(context.Background(), "rosa", NewUser{Email: " Anna.Berg@Example.org ", Roles: []string{"editor"}, Provider: "google"})
	if err != nil || temp != "" || anna.Username != "anna.berg" || anna.Email != "anna.berg@example.org" || anna.HasPassword() ||
		anna.MustChangePassword || len(anna.Identities) != 1 || anna.Identities[0] != (Identity{Provider: "google"}) {
		t.Fatalf("invitation: %+v %q %v", anna, temp, err)
	}
	// An address the service does not confirm links nothing, and an unknown one is no account.
	if _, err := svc.SignIn(context.Background(), Person{Provider: "google", Subject: "g-1", Email: "anna.berg@example.org"}, false); !errors.Is(err, ErrNoAccount) {
		t.Errorf("unconfirmed address: %v", err)
	}
	if _, err := svc.SignIn(context.Background(), Person{Provider: "google", Subject: "g-2", Email: "emil@example.org", EmailVerified: true}, false); !errors.Is(err, ErrNoAccount) {
		t.Errorf("nobody invited emil: %v", err)
	}
	// The invitation is for google: another provider with the same address does not take it.
	if _, err := svc.SignIn(context.Background(), Person{Provider: "sso", Subject: "s-1", Email: "anna.berg@example.org", EmailVerified: true}, false); !errors.Is(err, ErrNoAccount) {
		t.Errorf("another provider: %v", err)
	}
	clk.advance(time.Hour)
	got, err := svc.SignIn(context.Background(), Person{Provider: "google", Subject: "g-1", Email: "ANNA.BERG@example.org", EmailVerified: true, Name: " Anna Berg "}, false)
	if err != nil || got.Username != "anna.berg" || got.Identities[0].Subject != "g-1" || !got.LastLogin.Equal(clk.now()) {
		t.Fatalf("the first sign-in links the account: %+v %v", got, err)
	}
	if got.DisplayName != "Anna Berg" {
		t.Errorf("an invitation without a display name takes the one of the service: %q", got.DisplayName)
	}
	// a display name the administrator gave stays
	_, _, _ = svc.CreateUser(context.Background(), "rosa", NewUser{Email: "emil@example.org", DisplayName: "Emil E.", Provider: "google"})
	if emil, err := svc.SignIn(context.Background(), Person{Provider: "google", Subject: "g-3", Email: "emil@example.org", EmailVerified: true, Name: "Emil Egger"}, false); err != nil || emil.DisplayName != "Emil E." {
		t.Errorf("the display name of the administrator stays: %+v %v", emil, err)
	}
	// From now on the subject counts, whatever the address says; the address alone takes over nothing.
	if got, err := svc.SignIn(context.Background(), Person{Provider: "google", Subject: "g-1", Email: "anna@elsewhere.example"}, false); err != nil || got.Username != "anna.berg" {
		t.Errorf("the subject counts: %+v %v", got, err)
	}
	if _, err := svc.SignIn(context.Background(), Person{Provider: "google", Subject: "g-other", Email: "anna.berg@example.org", EmailVerified: true}, false); !errors.Is(err, ErrNoAccount) {
		t.Errorf("another person with the address of a linked account: %v", err)
	}
	// A locked account does not sign in.
	if _, err := svc.UpdateUser(context.Background(), "rosa", "anna.berg", UserUpdate{Disabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SignIn(context.Background(), Person{Provider: "google", Subject: "g-1"}, false); !errors.Is(err, ErrDisabled) {
		t.Errorf("locked: %v", err)
	}
	// An account through a provider has no password: the password login fails like a wrong password.
	if _, err := svc.Login(req("10.0.0.9"), "anna.berg", "any password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("password login without a password: %v", err)
	}
}

func TestPeopleOfTheDomainGetAnAccountWithoutRoles(t *testing.T) {
	svc, _, _ := newService(t, false)
	if _, err := svc.SignIn(context.Background(), Person{Provider: "google", Subject: "g-9", Email: "lea@example.org"}, true); !errors.Is(err, ErrNoAccount) {
		t.Errorf("without a confirmed address no account is created: %v", err)
	}
	lea, err := svc.SignIn(context.Background(), Person{Provider: "google", Subject: "g-9", Email: "Lea.Hoffmann@example.org", EmailVerified: true, Name: " Lea Hoffmann "}, true)
	if err != nil || lea.Username != "lea.hoffmann" || lea.DisplayName != "Lea Hoffmann" || len(lea.Roles) != 0 || lea.HasPassword() ||
		lea.Email != "lea.hoffmann@example.org" || lea.Identities[0] != (Identity{Provider: "google", Subject: "g-9"}) {
		t.Fatalf("new account: %+v %v", lea, err)
	}
	// the next sign-in finds it, and a namesake gets a name of their own
	if again, err := svc.SignIn(context.Background(), Person{Provider: "google", Subject: "g-9", Email: "lea.hoffmann@example.org", EmailVerified: true}, true); err != nil || again.ID != lea.ID {
		t.Errorf("again: %+v %v", again, err)
	}
	other, err := svc.SignIn(context.Background(), Person{Provider: "sso", Subject: "s-9", Email: "lea.hoffmann@example.com", EmailVerified: true}, true)
	if err != nil || other.Username != "lea.hoffmann-2" {
		t.Errorf("namesake: %+v %v", other, err)
	}
	for email, want := range map[string]string{
		"a@x.example": "a-user", "@x.example": "user", "_x@x.example": "x-user", "Jürgen.Groß@x.example": "juergen.gross",
		"max+camus@x.example": "max-camus", strings.Repeat("z", 60) + "@x.example": strings.Repeat("z", 40), "o'neil@x.example": "oneil",
	} {
		if got := usernameFrom(email); got != want || !usernameRe.MatchString(got) {
			t.Errorf("usernameFrom(%q) = %q, want %q", email, got, want)
		}
	}
}

func TestAddressesAndLinksAreUnique(t *testing.T) {
	svc, _, _ := newService(t, false)
	if _, _, err := svc.CreateUser(context.Background(), "t", NewUser{Username: "anna", Email: "anna@example.org", Password: "a good password"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.CreateUser(context.Background(), "t", NewUser{Email: "ANNA@example.org", Provider: "google"}); !errors.Is(err, ErrEmailTaken) {
		t.Errorf("the same address twice: %v", err)
	}
	for _, in := range []NewUser{
		{Username: "emil", Provider: "google"},                         // an invitation needs the address
		{Username: "emil", Email: "emil", Password: "a good password"}, // not an address
		{Username: "emil", Email: "emil@example.org", Provider: "Google!"},
	} {
		if _, _, err := svc.CreateUser(context.Background(), "t", in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	_, _ = svc.SignIn(context.Background(), Person{Provider: "google", Subject: "g-1", Email: "x@example.org", EmailVerified: true}, true)
	_, err := svc.Store.Update(context.Background(), "anna", func(u *User) error {
		u.Identities = []Identity{{Provider: "google", Subject: "g-1"}}
		return nil
	})
	if !errors.Is(err, ErrIdentityTaken) {
		t.Errorf("one person of a provider belongs to one account: %v", err)
	}
	if u, ok := svc.Store.GetByIdentity("google", "g-1"); !ok || u.Username != "x-user" {
		t.Errorf("GetByIdentity: %+v", u)
	}
	if _, ok := svc.Store.GetByIdentity("google", ""); ok {
		t.Error("an invitation has no subject to look up")
	}
}

func TestProvidersOfAnAccountCanBeChangedAndTakingOneAwayEndsItsSessions(t *testing.T) {
	svc, _, _ := newService(t, false)
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Username: "root", Roles: []string{"admin"}, Password: "a good password"})
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Email: "anna@example.org", Roles: []string{"editor"}, Provider: "google"})
	anna, _ := svc.SignIn(context.Background(), Person{Provider: "google", Subject: "g-1", Email: "anna@example.org", EmailVerified: true}, false)
	w := httptest.NewRecorder()
	svc.issue(w, req("10.0.0.5"), anna, "google", authz.Factors{})
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(w.Result().Cookies()[0])
	if p := svc.Authenticate(r); p == nil || p.Via != "google" || p.Source != "local" {
		t.Fatalf("principal: %+v", p)
	}
	// adding a provider keeps the link of the other and invites for the new one
	user, err := svc.UpdateUser(context.Background(), "root", "anna", UserUpdate{Providers: &[]string{"google", "sso"}})
	if err != nil || len(user.Identities) != 2 || user.Identities[0].Subject != "g-1" || user.Identities[1] != (Identity{Provider: "sso"}) {
		t.Fatalf("add: %+v %v", user, err)
	}
	if svc.Authenticate(r) == nil {
		t.Error("adding a provider ends no session")
	}
	if user, err = svc.UpdateUser(context.Background(), "root", "anna", UserUpdate{Providers: &[]string{"sso"}, Email: ptr("anna.berg@example.org")}); err != nil ||
		len(user.Identities) != 1 || user.Email != "anna.berg@example.org" {
		t.Fatalf("remove: %+v %v", user, err)
	}
	if svc.Authenticate(r) != nil {
		t.Error("taking the provider away ends the session that came through it")
	}
	if _, err := svc.SignIn(context.Background(), Person{Provider: "google", Subject: "g-1", Email: "anna@example.org", EmailVerified: true}, false); !errors.Is(err, ErrNoAccount) {
		t.Errorf("no link any more: %v", err)
	}
}

func TestASignInEndsInTheUIOrOnTheLoginPageWithTheReason(t *testing.T) {
	rig := newRig(t, false)
	if err := rig.s.AddProviders(providers(t, "providers: [{name: club, type: fake, title: Club, create: false}]")); err != nil {
		t.Fatal(err)
	}
	rig.mux = http.NewServeMux()
	rig.s.Register(rig.mux)
	_, _, _ = rig.s.CreateUser(context.Background(), "t", NewUser{Email: "anna@example.org", Roles: []string{"editor"}, Provider: "club"})

	info := asJSON(t, rig.do("GET", "/_camus/auth/info", ""))
	if list, _ := info["providers"].([]any); len(list) != 3 || list[1].(map[string]any)["kind"] != KindPasskey ||
		list[2].(map[string]any)["start"] != "/_camus/auth/club/start" {
		t.Errorf("info: %v", info)
	}
	call := func(q url.Values) *httptest.ResponseRecorder {
		return rig.do("GET", "/_camus/auth/club/callback?"+q.Encode(), "")
	}
	refused := func(w *httptest.ResponseRecorder) url.Values {
		t.Helper()
		loc, err := url.Parse(w.Header().Get("Location"))
		if w.Code != http.StatusSeeOther || err != nil || loc.Path != "/_camus/login" || sessionCookie(w) != nil {
			t.Fatalf("not back on the login page: %d %s", w.Code, w.Header().Get("Location"))
		}
		return loc.Query()
	}
	if q := refused(call(url.Values{"sub": {"v-2"}, "email": {"emil@example.org"}, "next": {"/_camus/ui/#/media"}})); q.Get("error") != ReasonNotInvited ||
		q.Get("provider") != "club" || q.Get("next") != "/_camus/ui/#/media" {
		t.Errorf("not invited: %v", q)
	}
	if q := refused(call(url.Values{"sub": {"v-2"}, "next": {"https://evil.example"}})); q.Has("next") {
		t.Errorf("only local return addresses travel along: %v", q)
	}
	w := call(url.Values{"sub": {"v-1"}, "email": {"anna@example.org"}, "next": {"/_camus/ui/#/media"}})
	ck := sessionCookie(w)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/_camus/ui/#/media" || ck == nil {
		t.Fatalf("signed in: %d %s", w.Code, w.Header().Get("Location"))
	}
	if p := rig.s.Authenticate(func() *http.Request { r := httptest.NewRequest("GET", "/", nil); r.AddCookie(ck); return r }()); p == nil || p.User != "anna" || p.Via != "club" {
		t.Errorf("principal: %+v", p)
	}
	_, _ = rig.s.UpdateUser(context.Background(), "t", "anna", UserUpdate{Disabled: ptr(true)})
	if q := refused(call(url.Values{"sub": {"v-1"}})); q.Get("error") != ReasonLocked {
		t.Errorf("locked: %v", q)
	}
}

func TestSealedValuesStayWithTheirPurposeAndExpire(t *testing.T) {
	svc, clk, _ := newService(t, false)
	type state struct{ S string }
	sealed, err := svc.SealValue("signin:google", state{"abc"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	var got state
	if !svc.OpenValue("signin:google", sealed, &got) || got.S != "abc" {
		t.Errorf("open: %+v", got)
	}
	if svc.OpenValue("signin:sso", sealed, &got) {
		t.Error("another purpose cannot open it")
	}
	if _, ok := svc.Sessions.open(sealed); ok {
		t.Error("a sealed value is no session")
	}
	user := &User{ID: "x"}
	w := httptest.NewRecorder()
	svc.issue(w, req("10.0.0.1"), user, PasswordProvider, authz.Factors{})
	if svc.OpenValue("signin:google", w.Result().Cookies()[0].Value, &got) {
		t.Error("a session is no sealed value")
	}
	for _, other := range respellings(t, sealed) {
		if svc.OpenValue("signin:google", other, &got) {
			t.Errorf("another spelling of it opens: %q", other)
		}
	}
	clk.advance(time.Minute)
	if svc.OpenValue("signin:google", sealed, &got) {
		t.Error("expired")
	}
}

func TestOriginFollowsATrustedProxyOnly(t *testing.T) {
	r := httptest.NewRequest("GET", "/x", nil)
	r.Host = "camus.internal:8080"
	r.Header.Set("X-Forwarded-Host", "editorial.example.org, other")
	r.Header.Set("X-Forwarded-Proto", "https")
	direct, _, _ := newService(t, false)
	proxied, _, _ := newService(t, true)
	if got := direct.Origin(r); got != "http://camus.internal:8080" {
		t.Errorf("direct: %s", got)
	}
	if got := proxied.Origin(r); got != "https://editorial.example.org" {
		t.Errorf("behind a proxy: %s", got)
	}
}

// respellings are other spellings of a value in unpadded base64 of the URL alphabet that decode to the same bytes:
// with a line break inside, and, where its last character has bits it does not use, with one of them set.
func respellings(t *testing.T, value string) []string {
	t.Helper()
	others := []string{value[:len(value)/2] + "\n" + value[len(value)/2:]}
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	if len(value)%4 > 1 {
		last := strings.IndexByte(alphabet, value[len(value)-1])
		others = append(others, value[:len(value)-1]+string(alphabet[last|1]))
	}
	want, err := base64.RawURLEncoding.DecodeString(value)
	for _, other := range others {
		if got, otherErr := base64.RawURLEncoding.DecodeString(other); err != nil || otherErr != nil ||
			!bytes.Equal(got, want) {
			t.Fatalf("%q is no other spelling of %q: %v, %v", other, value, err, otherErr)
		}
	}
	return others
}
