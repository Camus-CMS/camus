package visitor

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/site"
)

// A service that does not confirm the address signs a visitor in by a link to it, which holds only in the browser
// that signed in: the owner of the address who opens it elsewhere finishes nothing. Once the link made the account,
// the service alone signs it in.
func TestAServiceThatDoesNotConfirmTheAddressSignsInByALink(t *testing.T) {
	fx := newFixture(t)
	idp := fx.withService(site.RegistrationOpen)
	idp.SignIn(ada(false))
	w := fx.through("demo.example", "/intern")
	browser := cookie(w, throughCookie)
	if location := w.Header().Get("Location"); w.Code != http.StatusSeeOther || cookie(w, cookieName) != nil ||
		browser == nil || !strings.Contains(location, "refused=sent") {
		t.Fatalf("an address the service does not confirm: %d %s", w.Code, location)
	}
	shown := fx.do("GET", "https://demo.example"+w.Header().Get("Location"), nil).Body.String()
	if !strings.Contains(shown, `class="account-notice" role="status">Vereinskonto bestätigt keine E-Mail-Adressen`) {
		t.Errorf("the page does not say that a link is on its way:\n%s", shown)
	}
	link, token := fx.link(doThrough), fx.token(doThrough)
	if sent := fx.outbox.Sent(); sent[len(sent)-1].To != "ada@example.org" ||
		!strings.Contains(sent[len(sent)-1].Text, "bei Site demo mit Vereinskonto und dieser Adresse") {
		t.Errorf("the e-mail: %+v", sent[len(sent)-1])
	}
	if accounts, _ := fx.service.Accounts(t.Context(), fx.sites["demo.example"]); len(accounts) != 0 {
		t.Fatalf("an account before the link: %d", len(accounts))
	}

	elsewhere := fx.do("GET", link, nil)
	if elsewhere.Code != http.StatusForbidden || !strings.Contains(elsewhere.Body.String(), "in dem Browser, in dem Sie sich") ||
		strings.Contains(elsewhere.Body.String(), `value="through"`) {
		t.Errorf("the link in another browser: %d\n%s", elsewhere.Code, elsewhere.Body)
	}
	if w := fx.act("demo.example", doThrough, url.Values{"token": {token}}); w.Code != http.StatusForbidden ||
		cookie(w, cookieName) != nil {
		t.Errorf("the button in another browser: %d", w.Code)
	}
	page := fx.do("GET", link, nil, browser).Body.String()
	if !strings.Contains(page, "Als ada@example.org mit Vereinskonto anmelden?") || !strings.Contains(page, "Bestätigen und anmelden") {
		t.Fatalf("the link in the browser that signed in:\n%s", page)
	}
	w = fx.act("demo.example", doThrough, url.Values{"token": {token}}, browser)
	session := cookie(w, cookieName)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/intern" || session == nil {
		t.Fatalf("confirming the address: %d %v\n%s", w.Code, w.Header(), w.Body)
	}
	if set := strings.Join(w.Header().Values("Set-Cookie"), "\n"); !strings.Contains(set, throughCookie+"=;") {
		t.Errorf("the value of the browser stays:\n%s", set)
	}
	account := fx.account("ada@example.org")
	if account.PasswordHash != "" || len(account.Identities) != 1 || account.Identities[0].Subject != "ada-1" ||
		account.Name != "Ada L." {
		t.Errorf("the account: %+v", account)
	}
	if again := fx.act("demo.example", doThrough, url.Values{"token": {token}}, browser); again.Code != http.StatusGone {
		t.Errorf("the link twice: %d", again.Code)
	}
	mails := len(fx.outbox.Sent())
	if w := fx.through("demo.example", ""); cookie(w, cookieName) == nil || len(fx.outbox.Sent()) != mails {
		t.Errorf("signing in through the service later: %d %v, %d e-mails", w.Code, w.Header(), len(fx.outbox.Sent()))
	}

	idp.SignIn(map[string]any{"sub": "bea-1", "email": "bea@example.org", "name": "Bea"})
	w = fx.through("demo.example", "")
	browser = cookie(w, throughCookie)
	token = fx.token(doThrough)
	fx.pass(throughTTL + time.Second)
	if late := fx.act("demo.example", doThrough, url.Values{"token": {token}}, browser); late.Code != http.StatusGone {
		t.Errorf("a link after 30 minutes: %d", late.Code)
	}
	fx.addressless("visitor confirms the address a service gave", "visitor confirmed the address a service gave")
}

// A service with domains admits an address of them it does not confirm, which a link to it then confirms.
func TestAServiceWithDomainsAdmitsAnAddressItDoesNotConfirmByALink(t *testing.T) {
	fx := newFixture(t)
	idp := fx.withService(site.RegistrationOpen, ", domains: [example.org]")
	idp.SignIn(map[string]any{"sub": "x-1", "email": "x@example.com"})
	if w := fx.through("demo.example", ""); !strings.Contains(w.Header().Get("Location"), "refused=not_allowed") {
		t.Errorf("an address of another domain: %v", w.Header())
	}
	idp.SignIn(ada(false))
	w := fx.through("demo.example", "")
	if !strings.Contains(w.Header().Get("Location"), "refused=sent") || cookie(w, throughCookie) == nil {
		t.Fatalf("an unconfirmed address of the domain: %d %v", w.Code, w.Header())
	}
	w = fx.act("demo.example", doThrough, url.Values{"token": {fx.token(doThrough)}}, cookie(w, throughCookie))
	if cookie(w, cookieName) == nil || fx.account("ada@example.org").Identities[0].Subject != "ada-1" {
		t.Errorf("confirming the address: %d %v", w.Code, w.Header())
	}
}

// An account connects a service on its page, after its password: the next sign-in through the service in that
// browser lets the account sign in as the person, who need not give an address. A person who signs in to another
// account already does not move; without the password, or long after the account page, nothing is connected.
func TestAnAccountConnectsAService(t *testing.T) {
	fx := newFixture(t)
	idp := fx.withService("") // invitations only
	session := fx.signedIn("ada@example.org", "Ada")
	page := fx.do("GET", "https://demo.example/-/account/", nil, session).Body.String()
	if !strings.Contains(page, `name="do" value="connect"`) || !strings.Contains(page, "Vereinskonto verbinden") {
		t.Fatalf("the account offers no service to connect:\n%s", page)
	}
	if w := fx.act("demo.example", doConnect, url.Values{"provider": {"sso"}, "password": {"wrong"}}, session); w.Code != http.StatusUnauthorized ||
		cookie(w, connectCookie) != nil {
		t.Errorf("a wrong password: %d", w.Code)
	}
	w := fx.act("demo.example", doConnect, url.Values{"provider": {"sso"}, "password": {"a good password"}}, session)
	intent := cookie(w, connectCookie)
	// The form goes on to the account page alone (form-action 'self'), which leads on to the service by a link.
	if w.Code != http.StatusSeeOther || intent == nil || w.Header().Get("Location") != accountPath+"?connect=sso" {
		t.Fatalf("connecting: %d %v", w.Code, w.Header())
	}
	onward := fx.do("GET", "https://demo.example"+accountPath+"?connect=sso", nil, session, intent).Body.String()
	if !strings.Contains(onward, `<a class="account-service" href="`+authPath+`sso/start?next=%2F-%2Faccount%2F">Weiter zu Vereinskonto</a>`) ||
		!strings.Contains(onward, "binnen 10 Minuten") {
		t.Fatalf("the page that leads on to the service:\n%s", onward)
	}
	if page := fx.do("GET", "https://demo.example"+accountPath+"?connect=sso", nil, session).Body.String(); strings.Contains(page, "Weiter zu") ||
		!strings.Contains(page, `name="do" value="connect"`) {
		t.Errorf("without connecting, the address shows the account:\n%s", page)
	}
	idp.SignIn(map[string]any{"sub": "ada-x", "name": "Ada X"}) // no address at all
	w = fx.through("demo.example", accountPath, session, intent)
	renewed := cookie(w, cookieName)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != accountPath+"?connected=sso" || renewed == nil {
		t.Fatalf("coming back from the service: %d %v", w.Code, w.Header())
	}
	if account := fx.account("ada@example.org"); len(account.Identities) != 1 || account.Identities[0].Subject != "ada-x" {
		t.Errorf("the account: %+v", account)
	}
	if page := fx.do("GET", "https://demo.example"+w.Header().Get("Location"), nil, renewed).Body.String(); !strings.Contains(page, "Vereinskonto meldet Sie hier ab jetzt an.") ||
		!strings.Contains(page, "Sie melden sich mit Vereinskonto an.") {
		t.Errorf("the account after connecting:\n%s", page)
	}
	if w := fx.through("demo.example", ""); cookie(w, cookieName) == nil {
		t.Errorf("signing in through the service alone: %d %v", w.Code, w.Header())
	}

	bea := fx.signedIn("bea@example.org", "Bea")
	intent = cookie(fx.act("demo.example", doConnect, url.Values{"provider": {"sso"}, "password": {"a good password"}}, bea), connectCookie)
	w = fx.through("demo.example", accountPath, bea, intent)
	if !strings.Contains(w.Header().Get("Location"), "refused=taken") {
		t.Errorf("a person who signs in to another account: %v", w.Header())
	}
	if page := fx.do("GET", "https://demo.example"+w.Header().Get("Location"), nil, bea).Body.String(); !strings.Contains(page, "meldet hier schon ein anderes Konto an") {
		t.Errorf("the account does not say why:\n%s", page)
	}
	if account := fx.account("bea@example.org"); len(account.Identities) != 0 {
		t.Errorf("the other account: %+v", account)
	}
	intent = cookie(fx.act("demo.example", doConnect, url.Values{"provider": {"sso"}, "password": {"a good password"}}, bea), connectCookie)
	fx.pass(connectTTL + time.Minute)
	idp.SignIn(map[string]any{"sub": "bea-x"})
	if w := fx.through("demo.example", accountPath, bea, intent); !strings.Contains(w.Header().Get("Location"), "refused=unconfirmed") {
		t.Errorf("connecting long after the account page: %v", w.Header())
	}
	fx.addressless("visitor connects a service", "visitor connected a service", "visitor could not connect a service")
}
