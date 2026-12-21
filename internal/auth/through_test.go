package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/langpack"
)

var throughLinkPattern = regexp.MustCompile(`(https://\S+)\?through=(\S+)`)

// A provider that does not confirm the address takes up an invitation by a link to it, which holds only in the browser
// that signed in: whoever opens it elsewhere finishes nothing. Once the link linked the account, the provider alone
// signs it in; without the e-mails of the login page such a sign-in finds no account, as before.
func TestAProviderThatDoesNotConfirmTheAddressSignsInByALink(t *testing.T) {
	svc, clk, _ := newService(t, false)
	rig := &rig{t: t, s: svc, mux: http.NewServeMux()}
	if err := svc.AddProviders(providers(t, "providers: [{name: club, type: fake, title: Club, create: false}]")); err != nil {
		t.Fatal(err)
	}
	svc.Register(rig.mux)
	_, _, _ = svc.CreateUser(context.Background(), "t", NewUser{Email: "anna@example.org", Roles: []string{"editor"}, Provider: "club"})
	call := func(sub, email string) *httptest.ResponseRecorder {
		q := url.Values{"sub": {sub}, "email": {email}, "verified": {"no"}, "next": {"/_camus/ui/#/media"}}
		return rig.do("GET", "/_camus/auth/club/callback?"+q.Encode(), "", func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: langpack.Cookie, Value: "de"})
		})
	}
	browserOf := func(w *httptest.ResponseRecorder) *http.Cookie {
		for _, c := range w.Result().Cookies() {
			if c.Name == throughCookie && c.Value != "" {
				return c
			}
		}
		return nil
	}

	if w := call("v-1", "anna@example.org"); w.Code != http.StatusSeeOther || sessionCookie(w) != nil ||
		w.Header().Get("Location") != "/_camus/login?error=not_invited&next=%2F_camus%2Fui%2F%23%2Fmedia&provider=club" {
		t.Fatalf("without the e-mails of the login page: %d %s", w.Code, w.Header().Get("Location"))
	}

	mails := &outbox{}
	svc.EnablePasswordReset(mails, "https://editorial.example")
	w := call("v-1", "anna@example.org")
	browser := browserOf(w)
	if w.Code != http.StatusSeeOther || sessionCookie(w) != nil || browser == nil || browser.Path != "/_camus/" ||
		w.Header().Get("Location") != "/_camus/login?error=sent&next=%2F_camus%2Fui%2F%23%2Fmedia&provider=club" {
		t.Fatalf("an address the provider does not confirm: %d %s %+v", w.Code, w.Header().Get("Location"), browser)
	}
	sent := mails.messages()
	if len(sent) != 1 || sent[0].To != "<anna@example.org>" || sent[0].Kind != "through" ||
		sent[0].Subject != "Bestätige deine Adresse für editorial.example" || !strings.Contains(sent[0].Text, "mit Club") {
		t.Fatalf("the e-mail: %+v", sent)
	}
	match := throughLinkPattern.FindStringSubmatch(sent[0].Text)
	if match == nil || match[1] != "https://editorial.example/_camus/login" {
		t.Fatalf("no link in the e-mail:\n%s", sent[0].Text)
	}
	token, _ := url.QueryUnescape(match[2])
	body := `{"token":"` + token + `"}`
	if anna, _ := svc.Store.Get("anna"); anna.Identities[0].Subject != "" {
		t.Fatalf("linked before the link: %+v", anna.Identities)
	}
	// A person who has no invitation gets the same answer, and an e-mail that leads nowhere.
	if w := call("v-2", "emil@example.org"); !strings.Contains(w.Header().Get("Location"), "error=sent") || len(mails.messages()) != 2 {
		t.Errorf("nobody invited emil: %s", w.Header().Get("Location"))
	}

	for _, path := range []string{"/_camus/auth/through/check", "/_camus/auth/through"} {
		if w := rig.do("POST", path, body); w.Code != http.StatusForbidden || sessionCookie(w) != nil ||
			!strings.Contains(w.Body.String(), "in the browser in which you signed in") {
			t.Errorf("%s in another browser: %d %s", path, w.Code, w.Body)
		}
	}
	if got := asJSON(t, rig.do("POST", "/_camus/auth/through/check", body, withCookie(browser))); got["email"] != "anna@example.org" ||
		got["provider"] != "Club" {
		t.Errorf("check: %v", got)
	}
	w = rig.do("POST", "/_camus/auth/through", body, withCookie(browser))
	session := sessionCookie(w)
	if got := asJSON(t, w); w.Code != http.StatusOK || got["redirect"] != "/_camus/ui/#/media" || session == nil {
		t.Fatalf("confirming the address: %d %v", w.Code, got)
	}
	if set := strings.Join(w.Header().Values("Set-Cookie"), "\n"); !strings.Contains(set, throughCookie+"=;") {
		t.Errorf("the value of the browser stays:\n%s", set)
	}
	if anna, _ := svc.Store.Get("anna"); anna.Identities[0].Subject != "v-1" {
		t.Errorf("the invitation is not linked: %+v", anna.Identities)
	}
	if p := svc.Authenticate(func() *http.Request { r := httptest.NewRequest("GET", "/", nil); r.AddCookie(session); return r }()); p == nil ||
		p.User != "anna" || p.Via != "club" {
		t.Errorf("principal: %+v", p)
	}
	// From now on the subject signs in, without another e-mail.
	if w := call("v-1", "anna@example.org"); sessionCookie(w) == nil || len(mails.messages()) != 2 {
		t.Errorf("signing in through the provider later: %d %s", w.Code, w.Header().Get("Location"))
	}

	browser = browserOf(call("v-2", "emil@example.org"))
	token, _ = url.QueryUnescape(throughLinkPattern.FindStringSubmatch(mails.messages()[2].Text)[2])
	clk.advance(throughTTL + time.Second)
	if w := rig.do("POST", "/_camus/auth/through", `{"token":"`+token+`"}`, withCookie(browser)); w.Code != http.StatusGone ||
		sessionCookie(w) != nil {
		t.Errorf("a link after 30 minutes: %d", w.Code)
	}
}
