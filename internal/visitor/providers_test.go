package visitor

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"

	_ "github.com/camus-cms/camus/internal/auth/oidc" // the types google and oidc
	"github.com/camus-cms/camus/internal/auth/oidc/oidctest"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/site"
)

// entries are the services of a configuration (visitors.providers).
func entries(t *testing.T, raw string) []authz.ProviderConfig {
	t.Helper()
	var out []authz.ProviderConfig
	if err := yaml.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// withService lets the visitors of the demo site sign in through a service, "Vereinskonto" (sso), as well, with
// the registration of the site as given.
func (fx *fixture) withService(registration string, settings ...string) *oidctest.Service {
	fx.t.Helper()
	idp := oidctest.NewService(fx.t)
	fx.t.Setenv("CAMUS_TEST_VISITOR_SECRET", oidctest.Secret)
	fx.cfg.Providers = entries(fx.t, `- {name: sso, type: oidc, title: Vereinskonto, issuer: "`+idp.URL+
		`", client_id: camus, client_secret_env: CAMUS_TEST_VISITOR_SECRET`+strings.Join(settings, "")+`}`)
	demo := fx.sites["demo.example"]
	demo.SignIn, demo.Registration = []string{"sso"}, registration
	fx.serve(fx.cfg)
	return idp
}

// through signs in at the service on host, to come back to next: the answer of the callback, after the browser went
// to the service and back.
func (fx *fixture) through(host, next string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	fx.t.Helper()
	start := "https://" + host + authPath + "sso/start"
	if next != "" {
		start += "?" + url.Values{"next": {next}}.Encode()
	}
	w := fx.do("GET", start, nil, cookies...)
	flow := cookie(w, "camus_signin_sso")
	if w.Code != http.StatusFound || flow == nil {
		fx.t.Fatalf("start: %d %v\n%s", w.Code, w.Header(), w.Body)
	}
	if flow.Path != authPath+"sso/" {
		fx.t.Errorf("the cookie of the flow lies at %s", flow.Path)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(w.Header().Get("Location"))
	if err != nil {
		fx.t.Fatal(err)
	}
	res.Body.Close()
	back := res.Header.Get("Location")
	if !strings.HasPrefix(back, "https://"+host+authPath+"sso/callback?") {
		fx.t.Fatalf("the service sends the browser back to %s", back)
	}
	return fx.do("GET", back, nil, append(cookies, flow)...)
}

// ada is the person the service signs in.
func ada(verified bool) map[string]any {
	return map[string]any{"sub": "ada-1", "email": "Ada@Example.org", "email_verified": verified, "name": "Ada L."}
}

// On a site that lets visitors register, the first sign-in through the service makes the account, without
// password, signed in at once and sent on; the next one finds it by the person, whatever address the service names
// then.
func TestAVisitorSignsInThroughAService(t *testing.T) {
	fx := newFixture(t)
	idp := fx.withService(site.RegistrationOpen)
	idp.SignIn(ada(true))
	page := fx.do("GET", "https://demo.example/-/account/?next=/intern", nil)
	if !strings.Contains(page.Body.String(), `href="`+authPath+`sso/start?next=%2Fintern">Mit Vereinskonto anmelden</a>`) {
		t.Errorf("the form to sign in offers no service:\n%s", page.Body)
	}
	w := fx.through("demo.example", "/intern")
	session := cookie(w, cookieName)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/intern" || session == nil {
		t.Fatalf("signing in: %d %v", w.Code, w.Header())
	}
	if got := fx.principal("demo.example", session); strings.Join(got, ",") != "Ada L." {
		t.Errorf("signed in as %v", got)
	}
	account := fx.account("ada@example.org")
	if account.PasswordHash != "" || len(account.Identities) != 1 || account.Identities[0].Subject != "ada-1" ||
		account.Pending || account.LastLogin.IsZero() {
		t.Errorf("the account: %+v", account)
	}
	idp.SignIn(map[string]any{"sub": "ada-1", "email": "ada@elsewhere.example", "email_verified": true})
	again := fx.through("demo.example", "")
	if again.Code != http.StatusSeeOther || again.Header().Get("Location") != accountPath || cookie(again, cookieName) == nil {
		t.Errorf("signing in again: %d %v", again.Code, again.Header())
	}
	if accounts, _ := fx.service.Accounts(t.Context(), fx.sites["demo.example"]); len(accounts) != 1 {
		t.Errorf("accounts: %d", len(accounts))
	}
	if blog := fx.do("GET", "https://blog.example"+authPath+"sso/start", nil); blog.Code != http.StatusNotFound {
		t.Errorf("a site that does not offer the service: %d", blog.Code)
	}
	if strings.Contains(fx.do("GET", "https://blog.example/-/account/", nil).Body.String(), "account-service") {
		t.Error("a site that does not offer the service shows it")
	}
}

// The account of the address signs in as the person from now on, where the service confirms the address: an
// invitation not taken up is taken up so. A service that gives no address finds and makes nothing.
func TestAServiceSignsInTheAccountOfTheAddress(t *testing.T) {
	fx := newFixture(t)
	idp := fx.withService("") // invitations only
	idp.SignIn(map[string]any{"sub": "ada-1", "name": "Ada L."})
	w := fx.through("demo.example", "")
	if location := w.Header().Get("Location"); w.Code != http.StatusSeeOther || cookie(w, cookieName) != nil ||
		!strings.Contains(location, "refused=unconfirmed") {
		t.Fatalf("a service that gives no address: %d %s", w.Code, location)
	}
	shown := fx.do("GET", "https://demo.example"+w.Header().Get("Location"), nil)
	if !strings.Contains(shown.Body.String(), "Vereinskonto hat uns keine bestätigte E-Mail-Adresse genannt") {
		t.Errorf("the reason is not shown:\n%s", shown.Body)
	}
	forged := fx.do("GET", "https://demo.example/-/account/?refused=failed&via=Your+Bank", nil)
	if strings.Contains(forged.Body.String(), "Bank") ||
		strings.Contains(forged.Body.String(), `class="account-error" role="alert">`) {
		t.Errorf("a service the site does not offer is named:\n%s", forged.Body)
	}
	idp.SignIn(ada(true))
	if w := fx.through("demo.example", ""); !strings.Contains(w.Header().Get("Location"), "refused=not_invited") {
		t.Errorf("nobody invited on a site of invitations only: %v", w.Header())
	}
	admin := httptest.NewRequest("POST", "https://editorial.example/_camus/api/sites/demo/visitors", nil)
	demo := fx.sites["demo.example"]
	if _, err := fx.service.Invite(admin, "rosa", demo, Invitation{Email: "ada@example.org", Roles: []string{"member"}}); err != nil {
		t.Fatal(err)
	}
	w = fx.through("demo.example", "/intern")
	session := cookie(w, cookieName)
	if session == nil || w.Header().Get("Location") != "/intern" {
		t.Fatalf("the invited account: %d %v", w.Code, w.Header())
	}
	if got := fx.principal("demo.example", session); strings.Join(got, ",") != "Ada L.,member" {
		t.Errorf("signed in as %v", got)
	}
	account := fx.account("ada@example.org")
	if _, err := fx.service.Reinvite(admin, "rosa", demo, account.ID); !errors.Is(err, ErrInvalid) {
		t.Errorf("an invitation taken up through a service is sent again: %v", err)
	}
	idp.SignIn(map[string]any{"sub": "ada-2", "email": "ada@example.org", "email_verified": true})
	if w := fx.through("demo.example", ""); !strings.Contains(w.Header().Get("Location"), "refused=linked") {
		t.Errorf("another person at the service with the address: %v", w.Header())
	}
	if _, err := fx.service.Update(t.Context(), "rosa", demo, account.ID, Change{Disabled: new(true)}); err != nil {
		t.Fatal(err)
	}
	idp.SignIn(ada(true))
	if w := fx.through("demo.example", ""); !strings.Contains(w.Header().Get("Location"), "refused=locked") {
		t.Errorf("a locked account: %v", w.Header())
	}
	if fx.principal("demo.example", session) != nil {
		t.Error("the session of a locked account holds")
	}
	idp.Cancel()
	if w := fx.through("demo.example", ""); !strings.Contains(w.Header().Get("Location"), "refused=cancelled") {
		t.Errorf("cancelled at the service: %v", w.Header())
	}
}

// Where a publisher approves the accounts, the one the service makes waits; once approved, it signs in.
func TestAnAccountOfAServiceWaitsForApproval(t *testing.T) {
	fx := newFixture(t)
	idp := fx.withService(site.RegistrationApproval)
	idp.SignIn(ada(true))
	w := fx.through("demo.example", "")
	if cookie(w, cookieName) != nil || !strings.Contains(w.Header().Get("Location"), "refused=pending") {
		t.Fatalf("a new account: %d %v", w.Code, w.Header())
	}
	shown := fx.do("GET", "https://demo.example"+w.Header().Get("Location"), nil)
	if !strings.Contains(shown.Body.String(), `class="account-notice" role="status">Ihr Konto wartet auf Freigabe`) {
		t.Errorf("waiting is not shown:\n%s", shown.Body)
	}
	account := fx.account("ada@example.org")
	admin := httptest.NewRequest("POST", "https://editorial.example/_camus/api/sites/demo/visitors", nil)
	if _, err := fx.service.Approve(admin, "rosa", fx.sites["demo.example"], account.ID, nil); err != nil {
		t.Fatal(err)
	}
	if w := fx.through("demo.example", ""); cookie(w, cookieName) == nil {
		t.Errorf("the approved account: %d %v", w.Code, w.Header())
	}
}

// An account without password changes its address, stops a service and is deleted only shortly after a sign-in
// through the service, never losing its last way in; the account page says so, and offers a password by e-mail.
func TestAnAccountWithoutPasswordAsksForAFreshSignIn(t *testing.T) {
	fx := newFixture(t)
	idp := fx.withService(site.RegistrationOpen)
	idp.SignIn(ada(true))
	session := cookie(fx.through("demo.example", ""), cookieName)
	page := fx.do("GET", "https://demo.example/-/account/", nil, session).Body.String()
	for _, want := range []string{
		"Sie melden sich mit Vereinskonto an.", "Das ist Ihr einziger Weg, sich anzumelden",
		`href="/-/account/?forgot&amp;email=ada%40example.org">Auch ein Passwort wählen</a>`,
		`name="do" value="delete"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the account page lacks %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, `id="account-delete-password"`) {
		t.Error("the account page asks for a password the account does not have")
	}
	fx.pass(freshFor + time.Minute)
	page = fx.do("GET", "https://demo.example/-/account/", nil, session).Body.String()
	if strings.Contains(page, `name="do" value="delete"`) || !strings.Contains(page, "Noch einmal mit Vereinskonto anmelden") {
		t.Errorf("long after the sign-in the account page offers no sign-in anew:\n%s", page)
	}
	if w := fx.act("demo.example", "delete", url.Values{}, session); w.Code != http.StatusForbidden {
		t.Errorf("deleting long after the sign-in: %d", w.Code)
	}
	if w := fx.act("demo.example", "unlink", url.Values{"provider": {"sso"}}, session); w.Code != http.StatusForbidden {
		t.Errorf("stopping the service long after the sign-in: %d", w.Code)
	}
	session = cookie(fx.through("demo.example", ""), cookieName)
	if w := fx.act("demo.example", "unlink", url.Values{"provider": {"sso"}}, session); w.Code != http.StatusConflict {
		t.Errorf("stopping the last way in: %d", w.Code)
	}
	if w := fx.act("demo.example", "delete", url.Values{}, session); w.Code != http.StatusOK {
		t.Errorf("deleting after a fresh sign-in: %d\n%s", w.Code, w.Body)
	}
	if _, err := fx.store.ByIdentity(t.Context(), "demo", "sso", "ada-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the person still signs in to the deleted account: %v", err)
	}
	if w := fx.through("demo.example", ""); cookie(w, cookieName) == nil {
		t.Error("the person does not get a new account")
	}
}

// An account with a password stops a service after the password; the person then makes no account of the address.
func TestAVisitorStopsSigningInThroughAService(t *testing.T) {
	fx := newFixture(t)
	idp := fx.withService(site.RegistrationOpen)
	session := fx.signedIn("ada@example.org", "Ada")
	page := fx.do("GET", "https://demo.example/-/account/", nil, session).Body.String()
	if !strings.Contains(page, "Sie können sich auch mit Vereinskonto anmelden.") ||
		!strings.Contains(page, `id="account-connect-sso"`) {
		t.Errorf("the account does not offer the service:\n%s", page)
	}
	idp.SignIn(ada(true))
	session = cookie(fx.through("demo.example", ""), cookieName)
	if account := fx.account("ada@example.org"); len(account.Identities) != 1 || account.PasswordHash == "" {
		t.Fatalf("the account of the address: %+v", account)
	}
	if w := fx.act("demo.example", "unlink", url.Values{"provider": {"sso"}, "password": {"wrong"}}, session); w.Code != http.StatusUnauthorized {
		t.Errorf("a wrong password: %d", w.Code)
	}
	w := fx.act("demo.example", "unlink", url.Values{"provider": {"sso"}, "password": {"a good password"}}, session)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Vereinskonto meldet Sie hier nicht mehr an.") {
		t.Errorf("stopping the service: %d\n%s", w.Code, w.Body)
	}
	if account := fx.account("ada@example.org"); len(account.Identities) != 0 {
		t.Errorf("the account: %+v", account)
	}
	if _, err := fx.store.ByIdentity(t.Context(), "demo", "sso", "ada-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the person still signs in: %v", err)
	}
}

// Visitors are in no groups, and who gets an account each site says: the services take neither setting.
func TestTheServicesOfTheVisitorsTakeNoGroups(t *testing.T) {
	for raw, want := range map[string]string{
		`- {name: sso, type: oidc, issuer: https://sso.example, client_id: c, groups: {claim: g, map: {a: b}}}`: "groups",
		`- {name: sso, type: oidc, issuer: https://sso.example, client_id: c, accounts: domain}`:                "accounts",
		`- {name: sso, type: ldap}`: "unknown type",
		`- {name: g, type: google, client_id: c}
- {name: g, type: google, client_id: d}`: "taken",
	} {
		_, err := newProviders(entries(t, raw))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	got, err := newProviders(entries(t, `- {name: google, type: google, client_id: c}
- {name: sso, type: oidc, title: Club, issuer: https://sso.example, client_id: c}`))
	if err != nil || got[0].info.Title != "Google" || got[1].info.Title != "Club" {
		t.Errorf("titles: %v %v", got, err)
	}
}

// A person at a service signs in to one account of a site only, and gives it up with the account.
func TestAPersonAtAServiceHoldsOneAccount(t *testing.T) {
	fx := newFixture(t)
	ctx, store := t.Context(), fx.store
	person := Identity{Provider: "sso", Subject: "ada-1", Since: time.Now()}
	first, err := store.Create(ctx, "demo", Account{Email: "ada@example.org", Identities: []Identity{person}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(ctx, "demo", Account{Email: "bob@example.org", Identities: []Identity{person}}); !errors.Is(err, ErrLinked) {
		t.Errorf("a second account of the person: %v", err)
	}
	if _, err := store.ByEmail(ctx, "demo", "bob@example.org"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the address of the refused account stays taken: %v", err)
	}
	second, err := store.Create(ctx, "demo", Account{Email: "bob@example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(ctx, "demo", second.ID, func(a *Account) error {
		a.Identities = append(a.Identities, person)
		return nil
	}); !errors.Is(err, ErrLinked) {
		t.Errorf("linking the person to a second account: %v", err)
	}
	if _, err := store.Create(ctx, "blog", Account{Email: "ada@example.org", Identities: []Identity{person}}); err != nil {
		t.Errorf("the person on another site: %v", err)
	}
	if err := store.Delete(ctx, "demo", first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(ctx, "demo", second.ID, func(a *Account) error {
		a.Identities = append(a.Identities, person)
		return nil
	}); err != nil {
		t.Errorf("the person of a deleted account: %v", err)
	}
	if found, err := store.ByIdentity(ctx, "demo", "sso", "ada-1"); err != nil || found.ID != second.ID {
		t.Errorf("by the person: %v %v", found, err)
	}
	if _, err := store.Create(ctx, "demo", Account{Email: "cleo@example.org", Identities: []Identity{
		{Provider: "sso", Subject: "c"}, {Provider: "sso", Subject: "d"},
	}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("two people at one service: %v", err)
	}
}
