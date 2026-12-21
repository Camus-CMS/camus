package visitor

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/site"
)

var stampField = regexp.MustCompile(`name="form" value="([^"]+)"`)

// work finds the proof of work for a stamp, as the script of the page does.
func work(challenge string) string {
	for n := 0; ; n++ {
		if nonce := strconv.Itoa(n); proven(challenge, nonce, powBits) {
			return nonce
		}
	}
}

// form is the form to register of a host as a person sends it: its stamp, after a while, with the proof of work.
func (fx *fixture) form(host, email, name string) url.Values {
	fx.t.Helper()
	page := fx.do("GET", "https://"+host+"/-/account/?register", nil)
	found := stampField.FindStringSubmatch(page.Body.String())
	if page.Code != http.StatusOK || found == nil {
		fx.t.Fatalf("the form to register: %d\n%s", page.Code, page.Body)
	}
	fx.pass(5 * time.Second)
	return url.Values{"form": {found[1]}, "pow": {work(found[1])}, "email": {email}, "name": {name}, "website": {""}}
}

func (fx *fixture) register(host string, form url.Values) *httptest.ResponseRecorder {
	fx.t.Helper()
	w := fx.act(host, "register", form)
	fx.service.Wait()
	return w
}

// A visitor registers on a site that lets everybody in: a link to confirm the address, a password, signed in. An
// address that has an account gets an e-mail saying so, with the same answer on the page; a site without
// registrations has no form.
func TestAVisitorRegisters(t *testing.T) {
	fx := newFixture(t)
	blog := fx.sites["blog.example"]
	if w := fx.do("GET", "https://blog.example/-/account/?register", nil); strings.Contains(w.Body.String(), `value="register"`) ||
		!strings.Contains(w.Body.String(), `value="signin"`) {
		t.Errorf("a site by invitation only has a form to register:\n%s", w.Body)
	}
	if w := fx.act("blog.example", "register", url.Values{"email": {"ada@example.org"}}); w.Code != http.StatusNotFound {
		t.Errorf("a site by invitation only takes a registration: %d", w.Code)
	}
	if strings.Contains(fx.do("GET", "https://blog.example/-/account/", nil).Body.String(), "register") {
		t.Error("the sign-in links to registering where the site takes no registrations")
	}
	blog.Registration, blog.Languages = site.RegistrationOpen, []string{"en"}
	page := fx.do("GET", "https://blog.example/-/account/?register&next=/news", nil)
	if body := page.Body.String(); !strings.Contains(body, `src="/-/account/account.js"`) ||
		!strings.Contains(body, `data-bits="16"`) || !strings.Contains(page.Header().Get("Content-Security-Policy"), "script-src 'self'") {
		t.Errorf("the form to register:\n%v\n%s", page.Header(), body)
	}
	if !strings.Contains(fx.do("GET", "https://blog.example/-/account/", nil).Body.String(), `href="/-/account/?register"`) {
		t.Error("the sign-in does not link to registering")
	}
	script := fx.do("GET", "https://blog.example/-/account/account.js", nil)
	if script.Code != 200 || !strings.HasPrefix(script.Header().Get("Content-Type"), "text/javascript") ||
		script.Header().Get("Cache-Control") != "no-cache" || script.Header().Get("ETag") == "" {
		t.Errorf("the script: %d %v", script.Code, script.Header())
	}
	revalidate := httptest.NewRequest("GET", "https://blog.example/-/account/account.js", nil)
	revalidate.Header.Set("If-None-Match", script.Header().Get("ETag"))
	unchanged := httptest.NewRecorder()
	fx.mux.ServeHTTP(unchanged, revalidate)
	if unchanged.Code != http.StatusNotModified {
		t.Errorf("the script again, unchanged: %d", unchanged.Code)
	}

	form := fx.form("blog.example", "Ada@Example.org", " Ada\x00 Lovelace ")
	form.Set("next", "/news")
	if w := fx.register("blog.example", form); w.Code != 200 || !strings.Contains(w.Body.String(), "A link is on its way") {
		t.Fatalf("registering: %d\n%s", w.Code, w.Body)
	}
	sent := fx.outbox.Sent()
	if len(sent) != 1 || sent[0].To != "ada@example.org" || sent[0].Subject != "Confirm your registration at Site blog" ||
		!strings.Contains(sent[0].Text, "Hello Ada  Lovelace,") {
		t.Fatalf("the e-mail: %+v", sent)
	}
	if _, err := fx.service.cfg.Store.ByEmail(t.Context(), "blog", "ada@example.org"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an account before the address is confirmed: %v", err)
	}
	confirm := fx.link("confirm")
	if !strings.HasPrefix(confirm, "https://blog.example/-/account/?confirm=") {
		t.Errorf("the link: %s", confirm)
	}
	if w := fx.do("GET", confirm, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "ada@example.org") {
		t.Errorf("the page of the link: %d\n%s", w.Code, w.Body)
	}
	token := fx.token("confirm")
	chosen := fx.act("blog.example", "confirm",
		url.Values{"token": {token}, "password": {"a good password"}, "repeat": {"a good password"}})
	session := cookie(chosen, cookieName)
	if chosen.Code != http.StatusSeeOther || chosen.Header().Get("Location") != "/news" || session == nil {
		t.Fatalf("confirming: %d %v\n%s", chosen.Code, chosen.Header(), chosen.Body)
	}
	if got := fx.principal("blog.example", session); strings.Join(got, ",") != "Ada  Lovelace" {
		t.Errorf("signed in: %v", got)
	}
	again := fx.act("blog.example", "confirm",
		url.Values{"token": {token}, "password": {"another password"}, "repeat": {"another password"}})
	if again.Code != http.StatusGone || !strings.Contains(again.Body.String(), `href="/-/account/?register"`) {
		t.Errorf("the link a second time: %d\n%s", again.Code, again.Body)
	}

	if w := fx.register("blog.example", fx.form("blog.example", "ada@example.org", "")); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "A link is on its way") {
		t.Errorf("registering an address with an account: %d\n%s", w.Code, w.Body)
	}
	sent = fx.outbox.Sent()
	if last := sent[len(sent)-1]; len(sent) != 2 || last.Subject != "Your account at Site blog" ||
		!strings.Contains(last.Text, "https://blog.example/-/account/?forgot") || strings.Contains(last.Text, "confirm=") {
		t.Errorf("the e-mail to an address with an account: %+v", last)
	}
	if w := fx.register("blog.example", fx.form("blog.example", "no address", "")); w.Code != 422 ||
		!strings.Contains(w.Body.String(), "This is not an e-mail address.") {
		t.Errorf("no address: %d\n%s", w.Code, w.Body)
	}
}

// A form that a program filled is answered as if it had been taken, and nothing is sent: the hidden field filled,
// sent back too soon, without the proof of work or with a wrong one, a stamp sent twice. A form without its stamp, or
// with that of another site, is shown afresh.
func TestProgramsCannotRegister(t *testing.T) {
	fx := newFixture(t)
	fx.sites["blog.example"].Registration, fx.sites["blog.example"].Languages = site.RegistrationOpen, []string{"en"}
	fx.sites["demo.example"].Registration = site.RegistrationOpen
	taken := func(name string, form url.Values) {
		t.Helper()
		if w := fx.register("blog.example", form); w.Code != 200 || !strings.Contains(w.Body.String(), "A link is on its way") {
			t.Errorf("%s: %d\n%s", name, w.Code, w.Body)
		}
	}
	refused := func(name string, form url.Values, says string) {
		t.Helper()
		if w := fx.register("blog.example", form); w.Code != 422 || !strings.Contains(w.Body.String(), says) {
			t.Errorf("%s: %d\n%s", name, w.Code, w.Body)
		}
	}

	form := fx.form("blog.example", "bot1@example.org", "")
	form.Set("website", "https://spam.example")
	taken("the hidden field", form)

	page := fx.do("GET", "https://blog.example/-/account/?register", nil)
	stamp := stampField.FindStringSubmatch(page.Body.String())[1]
	taken("too soon", url.Values{"form": {stamp}, "pow": {work(stamp)}, "email": {"bot2@example.org"}})

	form = fx.form("blog.example", "bot3@example.org", "")
	form.Del("pow")
	refused("without the script", form, "allow JavaScript")
	form.Set("pow", "1")
	if proven(form.Get("form"), "1", powBits) {
		t.Fatal("1 proves the work, by chance")
	}
	taken("a wrong proof", form)
	form.Set("pow", "1e3")
	taken("not a number", form)

	form = fx.form("blog.example", "bot4@example.org", "")
	refused("without the stamp", url.Values{"pow": form["pow"], "email": form["email"]}, "The form has expired")
	other := fx.form("demo.example", "bot5@example.org", "")
	refused("the stamp of another site", other, "The form has expired")
	fx.pass(2 * time.Hour)
	refused("an old stamp", form, "The form has expired")

	if sent := fx.outbox.Sent(); len(sent) != 0 {
		t.Errorf("e-mails for programs: %+v", sent)
	}
	form = fx.form("blog.example", "ada@example.org", "")
	taken("a person", form)
	form.Set("email", "bot6@example.org")
	taken("the stamp a second time", form)
	if sent := fx.outbox.Sent(); len(sent) != 1 || sent[0].To != "ada@example.org" {
		t.Errorf("the e-mails: %+v", sent)
	}
}

// Where the site asks for approval, a confirmed registration waits: the addresses to tell hear of it, the visitor
// cannot sign in (and learns why only with the right password) until a publisher approves the account, with roles.
func TestARegistrationWaitsForApproval(t *testing.T) {
	fx := newFixture(t)
	demo := fx.sites["demo.example"]
	demo.Registration, demo.RegistrationNotify = site.RegistrationApproval, []string{"board@example.org"}
	if w := fx.do("GET", "https://demo.example/-/account/?register", nil); !strings.Contains(w.Body.String(),
		"sobald es freigegeben ist") {
		t.Errorf("the form does not say that the account waits:\n%s", w.Body)
	}
	fx.register("demo.example", fx.form("demo.example", "ada@example.org", "Ada"))
	token := fx.token("confirm")
	confirmed := fx.act("demo.example", "confirm",
		url.Values{"token": {token}, "password": {"a good password"}, "repeat": {"a good password"}})
	if confirmed.Code != 200 || cookie(confirmed, cookieName) != nil || !strings.Contains(confirmed.Body.String(), "wartet jetzt auf Freigabe") {
		t.Fatalf("confirming: %d %v\n%s", confirmed.Code, confirmed.Header(), confirmed.Body)
	}
	fx.service.Wait()
	sent := fx.outbox.Sent()
	if told := sent[len(sent)-1]; told.To != "board@example.org" || told.Subject != "Ein Konto bei Site demo wartet auf Freigabe" ||
		!strings.Contains(told.Text, "Ada <ada@example.org>") {
		t.Errorf("the e-mail to the addresses to tell: %+v", told)
	}

	login := func(password string) *httptest.ResponseRecorder {
		return fx.act("demo.example", "signin", url.Values{"email": {"ada@example.org"}, "password": {password}})
	}
	if w := login("wrong guess"); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "Freigabe") {
		t.Errorf("a wrong password: %d\n%s", w.Code, w.Body)
	}
	if w := login("a good password"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "wartet auf Freigabe") {
		t.Errorf("before the approval: %d\n%s", w.Code, w.Body)
	}

	account, err := fx.service.cfg.Store.ByEmail(t.Context(), "demo", "ada@example.org")
	if err != nil || !account.Pending {
		t.Fatalf("the account: %+v %v", account, err)
	}
	admin := httptest.NewRequest("POST", "https://editorial.example/_camus/api/sites/demo/visitors", nil)
	if _, err := fx.service.Approve(admin, "rosa", demo, account.ID, []string{"publisher"}); !errors.Is(err, ErrEditorialRole) {
		t.Errorf("approved with an editorial role: %v", err)
	}
	if _, err := fx.service.Approve(admin, "rosa", demo, account.ID, []string{"member"}); err != nil {
		t.Fatal(err)
	}
	sent = fx.outbox.Sent()
	if approved := sent[len(sent)-1]; approved.To != "ada@example.org" || approved.Subject != "Ihr Konto bei Site demo ist freigegeben" ||
		!strings.Contains(approved.Text, "https://demo.example/-/account/") {
		t.Errorf("the e-mail of the approval: %+v", approved)
	}
	if _, err := fx.service.Approve(admin, "rosa", demo, account.ID, nil); !errors.Is(err, ErrNotPending) {
		t.Errorf("approved twice: %v", err)
	}
	signin := login("a good password")
	if got := fx.principal("demo.example", cookie(signin, cookieName)); strings.Join(got, ",") != "Ada,member" {
		t.Errorf("after the approval: %d %v", signin.Code, got)
	}
}
