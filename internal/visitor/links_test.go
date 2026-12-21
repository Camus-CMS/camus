package visitor

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/site"
)

// askLink asks for a link that signs in on the form of the demo site, and is the address of the link sent.
func (fx *fixture) askLink(email, next string, cookies ...*http.Cookie) string {
	fx.t.Helper()
	before := len(fx.outbox.Sent())
	w := fx.act("demo.example", doLink, url.Values{"email": {email}, "next": {next}}, cookies...)
	if w.Code != http.StatusOK {
		fx.t.Fatalf("asking for a link: %d\n%s", w.Code, w.Body)
	}
	fx.service.Wait()
	if len(fx.outbox.Sent()) == before {
		fx.t.Fatalf("no link was sent:\n%s", w.Body)
	}
	return fx.link(doEnter)
}

// enter signs in with the link sent (its address), as its button does.
func (fx *fixture) enter(link string) *httptest.ResponseRecorder {
	fx.t.Helper()
	address, err := url.Parse(link)
	if err != nil {
		fx.t.Fatal(err)
	}
	return fx.act("demo.example", doEnter, url.Values{
		"token": {address.Query().Get(doEnter)}, "next": {address.Query().Get("next")},
	})
}

// A visitor asks for a link on the form below the sign-in, gets it by e-mail and signs in with its button, once; the
// link leads on to the page the visitor wanted. An unknown address gets nothing, with the same answer; a link ends
// after 15 minutes, with a sign-out everywhere, and counts once on every server.
func TestAVisitorSignsInWithALink(t *testing.T) {
	fx := newFixture(t)
	fx.signedIn("ada@example.org", "Ada")
	signin := fx.do("GET", "https://demo.example/-/account/?next=/intern", nil).Body.String()
	if !strings.Contains(signin, `href="/-/account/?link&amp;next=%2Fintern"`) ||
		!strings.Contains(signin, "Stattdessen mit einem Link per E-Mail anmelden") {
		t.Errorf("the sign-in does not lead to the form for a link:\n%s", signin)
	}
	form := fx.do("GET", "https://demo.example/-/account/?link&next=/intern", nil).Body.String()
	if !strings.Contains(form, `name="do" value="link"`) || !strings.Contains(form, `name="next" value="/intern"`) ||
		!strings.Contains(form, "Link senden") {
		t.Errorf("the form for a link:\n%s", form)
	}

	sentBefore := len(fx.outbox.Sent())
	unknown := fx.act("demo.example", doLink, url.Values{"email": {"nobody@example.org"}})
	fx.service.Wait()
	if unknown.Code != http.StatusOK || !strings.Contains(unknown.Body.String(), "Wenn es ein Konto mit dieser Adresse gibt") ||
		len(fx.outbox.Sent()) != sentBefore {
		t.Errorf("an unknown address: %d, %d e-mails\n%s", unknown.Code, len(fx.outbox.Sent())-sentBefore, unknown.Body)
	}

	link := fx.askLink("Ada@Example.org", "/intern")
	mail := fx.outbox.Sent()[len(fx.outbox.Sent())-1]
	if mail.To != "ada@example.org" || mail.Subject != "Ihr Link zur Anmeldung bei Site demo" || mail.Kind != mailSignIn ||
		!strings.Contains(mail.Text, "Guten Tag Ada,") || !strings.Contains(mail.Text, "15 Minuten") ||
		!strings.HasPrefix(link, "https://demo.example/-/account/?enter=") || !strings.HasSuffix(link, "&next=%2Fintern") {
		t.Errorf("the e-mail: %+v", mail)
	}
	opened := fx.do("GET", link, nil)
	if body := opened.Body.String(); opened.Code != http.StatusOK || cookie(opened, cookieName) != nil ||
		!strings.Contains(body, "Bei Ihrem Konto ada@example.org anmelden?") || !strings.Contains(body, `name="do" value="enter"`) ||
		!strings.Contains(body, `name="next" value="/intern"`) {
		t.Errorf("opening the link signs in, or shows no button: %d\n%s", opened.Code, body)
	}
	w := fx.enter(link)
	session := cookie(w, cookieName)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/intern" || session == nil {
		t.Fatalf("signing in with the link: %d %v\n%s", w.Code, w.Header(), w.Body)
	}
	if who := fx.principal("demo.example", session); len(who) == 0 || who[0] != "Ada" {
		t.Errorf("who the link signed in: %v", who)
	}
	if account := fx.account("ada@example.org"); !account.Links || account.PasswordHash == "" {
		t.Errorf("the account after the link: %+v", account)
	}
	if again := fx.enter(link); again.Code != http.StatusGone || cookie(again, cookieName) != nil ||
		!strings.Contains(again.Body.String(), "Dieser Link gilt nicht mehr.") ||
		!strings.Contains(again.Body.String(), `href="/-/account/?link&amp;next=%2Fintern"`) {
		t.Errorf("the link twice: %d\n%s", again.Code, again.Body)
	}
	used, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range respellings(t, used.Query().Get(doEnter)) {
		if again := fx.act("demo.example", doEnter, url.Values{"token": {token}}); again.Code != http.StatusGone ||
			cookie(again, cookieName) != nil {
			t.Errorf("the link once more in another spelling, %q: %d", token, again.Code)
		}
	}

	link = fx.askLink("ada@example.org", "")
	if w := fx.twin().enter(link); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/-/account/" {
		t.Fatalf("a link without a page to go to, on the second server: %d %v", w.Code, w.Header())
	}
	if w := fx.enter(link); w.Code != http.StatusGone {
		t.Errorf("the link again on the first server: %d", w.Code)
	}
	link = fx.askLink("ada@example.org", "")
	fx.pass(linkTTL + time.Second)
	if w := fx.enter(link); w.Code != http.StatusGone {
		t.Errorf("a link after 15 minutes: %d", w.Code)
	}
	link = fx.askLink("ada@example.org", "")
	signout := fx.act("demo.example", doLogout, nil, session)
	if signout.Code != http.StatusSeeOther {
		t.Fatalf("signing out: %d", signout.Code)
	}
	if w := fx.enter(link); w.Code != http.StatusGone {
		t.Errorf("a link after a sign-out everywhere: %d", w.Code)
	}
	fx.addressless("visitor asked for a link to sign in", "visitor signed in", "via=link")
}

// An invited visitor goes on without a password and signs in by links: changes need a sign-in a moment ago, which a
// link sent from the account page gives. A link for a new password offers no way without one.
func TestAnInvitationIsTakenUpWithoutAPassword(t *testing.T) {
	fx := newFixture(t)
	admin := httptest.NewRequest("POST", "https://editorial.example/_camus/api/sites/demo/visitors", nil)
	if _, err := fx.service.Invite(admin, "rosa", fx.sites["demo.example"], Invitation{Email: "ada@example.org"}); err != nil {
		t.Fatal(err)
	}
	if fx.account("ada@example.org").SignsIn() {
		t.Error("an invitation not taken up signs in")
	}
	welcome := fx.do("GET", fx.link(doWelcome), nil).Body.String()
	if !strings.Contains(welcome, `name="links" value="1"`) || !strings.Contains(welcome, "Ohne Passwort weiter") {
		t.Errorf("the invitation offers no way without a password:\n%s", welcome)
	}
	if !strings.Contains(fx.outbox.Sent()[0].Text, "mit einem Passwort, einem Passkey oder einem Link per E-Mail") {
		t.Errorf("the invitation does not say so:\n%s", fx.outbox.Sent()[0].Text)
	}
	token := fx.token(doWelcome)
	w := fx.act("demo.example", doWelcome, url.Values{"token": {token}, "links": {"1"}})
	session := cookie(w, cookieName)
	if w.Code != http.StatusSeeOther || session == nil {
		t.Fatalf("going on without a password: %d\n%s", w.Code, w.Body)
	}
	account := fx.account("ada@example.org")
	if !account.Links || account.PasswordHash != "" || !account.SignsIn() || account.LastLogin.IsZero() {
		t.Errorf("the account taken up without a password: %+v", account)
	}
	if again := fx.act("demo.example", doWelcome, url.Values{"token": {token}, "links": {"1"}}); again.Code != http.StatusGone {
		t.Errorf("the invitation twice: %d", again.Code)
	}
	page := fx.do("GET", "https://demo.example/-/account/", nil, session).Body.String()
	if !strings.Contains(page, `name="do" value="email"`) || strings.Contains(page, `name="do" value="link"`) ||
		!strings.Contains(page, "mit einem Link per E-Mail, über einen Dienst oder mit einem Passkey") {
		t.Errorf("the account a moment after the link:\n%s", page)
	}

	fx.pass(freshFor + time.Minute)
	page = fx.do("GET", "https://demo.example/-/account/", nil, session).Body.String()
	if strings.Contains(page, `name="do" value="email"`) || !strings.Contains(page, "Link zur Anmeldung schicken") {
		t.Errorf("the account later does not ask for a sign-in anew:\n%s", page)
	}
	asked := fx.act("demo.example", doLink, url.Values{"email": {"somebody@example.org"}}, session)
	fx.service.Wait()
	if !strings.Contains(asked.Body.String(), "Ein Link zur Anmeldung ist unterwegs an ada@example.org.") {
		t.Errorf("asking for a link on the account: %d\n%s", asked.Code, asked.Body)
	}
	if to := fx.outbox.Sent()[len(fx.outbox.Sent())-1].To; to != "ada@example.org" {
		t.Errorf("the link went to %s", to)
	}
	renewed := cookie(fx.enter(fx.link(doEnter)), cookieName)
	if renewed == nil {
		t.Fatal("the link signed nobody in")
	}
	if page := fx.do("GET", "https://demo.example/-/account/", nil, renewed).Body.String(); !strings.Contains(page, `name="do" value="email"`) {
		t.Errorf("the account after the link:\n%s", page)
	}

	if err := fx.service.Forgot(httptest.NewRequest("POST", "https://demo.example/-/account/", nil),
		fx.sites["demo.example"], "ada@example.org"); err != nil {
		t.Fatal(err)
	}
	if reset := fx.do("GET", fx.link(doReset), nil).Body.String(); strings.Contains(reset, `name="links"`) ||
		strings.Contains(reset, `name="ceremony"`) {
		t.Errorf("the link for a new password offers a way without one:\n%s", reset)
	}
	fx.addressless("visitor took up the invitation without a password")
}

// A visitor registers and goes on without a password, on a site that lets everybody in and on one that approves the
// registrations first, where the link of the account says it waits.
func TestARegistrationWithoutAPassword(t *testing.T) {
	fx := newFixture(t)
	blog := fx.sites["blog.example"]
	blog.Registration = site.RegistrationOpen
	form := fx.form("blog.example", "ada@example.org", "Ada")
	form.Set("next", "/news")
	if w := fx.register("blog.example", form); w.Code != http.StatusOK {
		t.Fatalf("registering: %d", w.Code)
	}
	if page := fx.do("GET", fx.link(doConfirm), nil).Body.String(); !strings.Contains(page, "Go on without a password") {
		t.Errorf("the confirmation offers no way without a password:\n%s", page)
	}
	w := fx.act("blog.example", doConfirm, url.Values{"token": {fx.token(doConfirm)}, "links": {"1"}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/news" || cookie(w, cookieName) == nil {
		t.Fatalf("confirming without a password: %d %v\n%s", w.Code, w.Header(), w.Body)
	}
	account, err := fx.service.cfg.Store.ByEmail(t.Context(), "blog", "ada@example.org")
	if err != nil || !account.Links || account.PasswordHash != "" || account.Pending {
		t.Errorf("the account: %+v %v", account, err)
	}

	demo := fx.sites["demo.example"]
	demo.Registration = site.RegistrationApproval
	if w := fx.register("demo.example", fx.form("demo.example", "bea@example.org", "")); w.Code != http.StatusOK {
		t.Fatalf("registering: %d", w.Code)
	}
	w = fx.act("demo.example", doConfirm, url.Values{"token": {fx.token(doConfirm)}, "links": {"1"}})
	if w.Code != http.StatusOK || cookie(w, cookieName) != nil || !strings.Contains(w.Body.String(), "wartet jetzt auf Freigabe") {
		t.Fatalf("confirming a registration that waits: %d\n%s", w.Code, w.Body)
	}
	if bea := fx.account("bea@example.org"); !bea.Pending || !bea.Links {
		t.Errorf("the account that waits: %+v", bea)
	}
	if w := fx.enter(fx.askLink("bea@example.org", "")); w.Code != http.StatusForbidden || cookie(w, cookieName) != nil ||
		!strings.Contains(w.Body.String(), "wartet auf Freigabe") {
		t.Errorf("the link of an account that waits: %d\n%s", w.Code, w.Body)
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
