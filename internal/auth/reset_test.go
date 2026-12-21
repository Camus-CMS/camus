package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	camusmail "github.com/camus-cms/camus/internal/mail"
)

// outbox keeps the e-mails it is given (a Mailer).
type outbox struct {
	mu   sync.Mutex
	sent []camusmail.Message
}

func (o *outbox) Add(_ context.Context, msgs ...camusmail.Message) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.sent = append(o.sent, msgs...)
}

func (o *outbox) messages() []camusmail.Message {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]camusmail.Message{}, o.sent...)
}

var resetLinkPattern = regexp.MustCompile(`https://\S+\?reset=(\S+)`)

// tokenOf is the token of the link in an e-mail for a new password.
func tokenOf(t *testing.T, msg camusmail.Message) string {
	t.Helper()
	m := resetLinkPattern.FindStringSubmatch(msg.Text)
	if m == nil {
		t.Fatalf("no link in the e-mail:\n%s", msg.Text)
	}
	token, err := url.QueryUnescape(m[1])
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// Whoever forgot the password of their account asks for a link by its name or address, gets it by e-mail at the
// address of the editorial UI (not at the host the request named), and sets a new password with it once: that ends
// the sessions of the account, and the account signs in with the new password, without having to change it. The
// answer is the same for every name; only accounts with a password, an address and no lock get a link.
func TestAForgottenPasswordIsSetWithALink(t *testing.T) {
	svc, clk, _ := newService(t, false)
	mux := http.NewServeMux()
	svc.Register(mux)
	ip := 0
	do := func(path string, body any, mods ...func(*http.Request)) *httptest.ResponseRecorder {
		t.Helper()
		data, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", path, strings.NewReader(string(data)))
		ip++ // each from an address of its own, below the limit of an address
		r.RemoteAddr = fmt.Sprintf("192.0.2.%d:5555", ip)
		r.Header.Set("Content-Type", "application/json")
		for _, mod := range mods {
			mod(r)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		svc.Wait()
		return w
	}
	ctx := context.Background()
	anna, temp, err := svc.CreateUser(ctx, "admin", NewUser{
		Username: "anna", DisplayName: "Anna Adler", Email: "Anna@Example.org", Roles: []string{"editor"},
	})
	if err != nil || !anna.MustChangePassword {
		t.Fatal(err)
	}
	for _, user := range []NewUser{
		{Username: "bert", Email: "bert@example.org", Provider: "google"}, // signs in through a provider
		{Username: "carla", Password: "a long password"},                  // has no address
		{Username: "dora", Email: "dora@example.org", Password: "a long password"},
	} {
		if _, _, err := svc.CreateUser(ctx, "admin", user); err != nil {
			t.Fatal(user.Username, err)
		}
	}
	if _, err := svc.UpdateUser(ctx, "admin", "dora", UserUpdate{Disabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	signIn := func(password string) *httptest.ResponseRecorder {
		return do("/_camus/auth/login", map[string]string{"username": "anna", "password": password})
	}
	session := sessionCookie(signIn(temp))
	if session == nil {
		t.Fatal("anna does not sign in")
	}

	if w := do("/_camus/auth/forgot", map[string]string{"name": "anna"}); w.Code != http.StatusNotFound {
		t.Errorf("without e-mails: %d %s", w.Code, w.Body)
	}
	info := httptest.NewRecorder()
	mux.ServeHTTP(info, httptest.NewRequest("GET", "/_camus/auth/info", nil))
	if asJSON(t, info)["password_reset"] != false {
		t.Errorf("the info offers links without e-mails: %s", info.Body)
	}
	mails := &outbox{}
	svc.EnablePasswordReset(mails, "https://editorial.example/")
	info = httptest.NewRecorder()
	mux.ServeHTTP(info, httptest.NewRequest("GET", "/_camus/auth/info", nil))
	if asJSON(t, info)["password_reset"] != true {
		t.Errorf("the info: %s", info.Body)
	}

	for _, name := range []string{"nobody", "nobody@example.org", "bert@example.org", "carla", "dora", "dora@example.org"} {
		if w := do("/_camus/auth/forgot", map[string]string{"name": name}); w.Code != http.StatusAccepted ||
			asJSON(t, w)["sent"] != true {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if sent := mails.messages(); len(sent) != 0 {
		t.Fatalf("links for accounts that get none: %+v", sent)
	}
	forged := func(r *http.Request) { r.Host = "evil.example" }
	if w := do("/_camus/auth/forgot", map[string]string{"name": " ANNA@example.org ", "lang": "de"}, forged); w.Code != 202 {
		t.Fatalf("anna: %d %s", w.Code, w.Body)
	}
	sent := mails.messages()
	if len(sent) != 1 || sent[0].To != `"Anna Adler" <anna@example.org>` || sent[0].Kind != "password" ||
		sent[0].Subject != "Ein neues Passwort für editorial.example" ||
		!strings.Contains(sent[0].Text, "Hallo Anna Adler,") || !strings.Contains(sent[0].Text, "„anna“") ||
		!strings.Contains(sent[0].Text, "https://editorial.example/_camus/login?reset=") ||
		strings.Contains(sent[0].Text, "evil.example") {
		t.Fatalf("the e-mail: %+v", sent)
	}
	token := tokenOf(t, sent[0])

	if w := do("/_camus/auth/reset/check", map[string]string{"token": token + "x"}); w.Code != http.StatusGone {
		t.Errorf("a forged link: %d", w.Code)
	}
	if w := do("/_camus/auth/reset/check", map[string]string{"token": token}); w.Code != 200 ||
		asJSON(t, w)["username"] != "anna" {
		t.Errorf("the link: %d %s", w.Code, w.Body)
	}
	if w := do("/_camus/auth/reset", map[string]string{"token": token, "password": "short"}); w.Code != 422 {
		t.Errorf("a weak password: %d %s", w.Code, w.Body)
	}
	cross := func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }
	if w := do("/_camus/auth/reset", map[string]string{"token": token, "password": "a new password"}, cross); w.Code != 403 {
		t.Errorf("from a foreign page: %d", w.Code)
	}
	done := do("/_camus/auth/reset", map[string]string{"token": token, "password": "a new password"})
	if done.Code != 200 || asJSON(t, done)["username"] != "anna" {
		t.Fatalf("the new password: %d %s", done.Code, done.Body)
	}
	if sessionCookie(done) != nil {
		t.Error("the new password signs in")
	}
	old := httptest.NewRequest("GET", "/", nil)
	old.AddCookie(session)
	if svc.Authenticate(old) != nil {
		t.Error("the session from before the new password goes on")
	}
	if w := do("/_camus/auth/reset", map[string]string{"token": token, "password": "yet another new password"}); w.Code != http.StatusGone {
		t.Errorf("the link a second time: %d %s", w.Code, w.Body)
	}
	if w := signIn(temp); w.Code != 401 {
		t.Errorf("the old password: %d", w.Code)
	}
	if w := signIn("a new password"); w.Code != 200 || asJSON(t, w)["must_change_password"] != false {
		t.Errorf("the new password: %d %s", w.Code, w.Body)
	}

	do("/_camus/auth/forgot", map[string]string{"name": "anna", "lang": "fr"})
	sent = mails.messages()
	if len(sent) != 2 || sent[1].Subject != "A new password for editorial.example" ||
		!strings.Contains(sent[1].Text, `account "anna"`) {
		t.Fatalf("in English: %+v", sent[1:])
	}
	clk.advance(resetTTL)
	if w := do("/_camus/auth/reset/check", map[string]string{"token": tokenOf(t, sent[1])}); w.Code != http.StatusGone {
		t.Errorf("a link after an hour: %d", w.Code)
	}
}

// Every request counts against the address it comes from, and the links against the account they go to, so that
// nobody floods a mailbox.
func TestTheLinksForANewPasswordAreLimited(t *testing.T) {
	svc, clk, _ := newService(t, false)
	mails := &outbox{}
	svc.EnablePasswordReset(mails, "https://editorial.example")
	anna := NewUser{Username: "anna", Email: "anna@example.org", Password: "a long password"}
	if _, _, err := svc.CreateUser(context.Background(), "admin", anna); err != nil {
		t.Fatal(err)
	}
	forgot := func(ip string) error {
		err := svc.ForgotPassword(req(ip), "anna", "en")
		svc.Wait()
		return err
	}
	for i := range 5 {
		if err := forgot("192.0.2.1"); err != nil {
			t.Fatalf("request %d: %v", i+1, err)
		}
	}
	var throttled *ThrottledError
	if err := forgot("192.0.2.1"); !errors.As(err, &throttled) {
		t.Errorf("a sixth request from the address: %v", err)
	}
	for i := range 10 {
		if err := forgot(fmt.Sprintf("198.51.100.%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if sent := len(mails.messages()); sent != 10 {
		t.Errorf("links to the account in 15 minutes: %d", sent)
	}
	clk.advance(15*time.Minute + time.Second)
	if err := forgot("192.0.2.1"); err != nil || len(mails.messages()) != 11 {
		t.Errorf("after 15 minutes: %v, %d links", err, len(mails.messages()))
	}
}
