package visitor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/langpack"
)

// signedIn invites a visitor to the demo site and lets them choose their password: the session cookie.
func (fx *fixture) signedIn(email, name string) *http.Cookie {
	fx.t.Helper()
	admin := httptest.NewRequest("POST", "https://editorial.example/_camus/api/sites/demo/visitors", nil)
	if _, err := fx.service.Invite(admin, "rosa", fx.sites["demo.example"], Invitation{Email: email, Name: name}); err != nil {
		fx.t.Fatal(err)
	}
	token := fx.token("welcome")
	chosen := fx.act("demo.example", "welcome",
		url.Values{"token": {token}, "password": {"a good password"}, "repeat": {"a good password"}})
	session := cookie(chosen, cookieName)
	if session == nil {
		fx.t.Fatalf("choosing the password: %d\n%s", chosen.Code, chosen.Body)
	}
	return session
}

// The account is there for whoever is signed in; anybody else gets the form to sign in at its address.
func TestTheAccountPageNeedsASignIn(t *testing.T) {
	fx := newFixture(t)
	w := fx.do("GET", "https://demo.example/-/account/", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `name="do" value="signin"`) ||
		!strings.Contains(w.Body.String(), `action="/-/account/"`) || !strings.Contains(w.Body.String(), `href="/-/account/?forgot"`) {
		t.Fatalf("not signed in: %d\n%s", w.Code, w.Body)
	}
	fx.signedIn("ada@example.org", "Ada")
	signin := fx.act("demo.example", "signin",
		url.Values{"email": {"ada@example.org"}, "password": {"a good password"}, "next": {"/-/account/"}})
	if signin.Header().Get("Location") != "/-/account/" {
		t.Errorf("back to the account: %v", signin.Header())
	}
	page := fx.do("GET", "https://demo.example/-/account/", nil, cookie(signin, cookieName))
	body := page.Body.String()
	for _, want := range []string{
		"Ihr Konto", "ada@example.org", `value="Ada"`, `action="/-/account/"`, `name="do" value="delete"`,
		`href="/-/account/?export"`, `name="do" value="logout"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %s:\n%s", want, body)
		}
	}
	if page.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("the page may be kept: %v", page.Header())
	}
	for _, do := range []string{"name", "email", "password", "delete"} {
		if w := fx.act("demo.example", do, url.Values{"password": {"a good password"}}); w.Code != http.StatusSeeOther ||
			w.Header().Get("Location") != accountPath {
			t.Errorf("%s without a sign-in: %d %v", do, w.Code, w.Header())
		}
	}
	if info := fx.do("GET", "https://demo.example/-/account/info", nil); !strings.Contains(info.Body.String(), `"account":"/-/account/"`) ||
		strings.Contains(info.Body.String(), "register") {
		t.Errorf("the links for a theme: %s", info.Body)
	}
}

// A visitor renames the account and changes the password, which signs out every other browser.
func TestAVisitorChangesNameAndPassword(t *testing.T) {
	fx := newFixture(t)
	session := fx.signedIn("ada@example.org", "Ada")
	other := fx.act("demo.example", "signin",
		url.Values{"email": {"ada@example.org"}, "password": {"a good password"}})
	elsewhere := cookie(other, cookieName)

	if w := fx.act("demo.example", "name", url.Values{"name": {"Ada Lovelace"}}, session); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Der Name ist gespeichert.") {
		t.Errorf("renaming: %d\n%s", w.Code, w.Body)
	}
	if got := fx.principal("demo.example", session); strings.Join(got, ",") != "Ada Lovelace" {
		t.Errorf("after renaming: %v", got)
	}

	change := func(current, password, repeat string) *httptest.ResponseRecorder {
		return fx.act("demo.example", "password",
			url.Values{"current": {current}, "password": {password}, "repeat": {repeat}}, session)
	}
	if w := change("wrong guess", "a new password", "a new password"); w.Code != http.StatusUnauthorized ||
		!strings.Contains(w.Body.String(), "Das Passwort stimmt nicht.") {
		t.Errorf("a wrong password: %d\n%s", w.Code, w.Body)
	}
	if w := change("a good password", "a new password", "another password"); w.Code != 422 {
		t.Errorf("two passwords: %d", w.Code)
	}
	if w := change("a good password", "short", "short"); w.Code != 422 {
		t.Errorf("a weak password: %d", w.Code)
	}
	changed := change("a good password", "a new password", "a new password")
	renewed := cookie(changed, cookieName)
	if changed.Code != 200 || renewed == nil || !strings.Contains(changed.Body.String(), "Das Passwort ist geändert.") {
		t.Fatalf("changing the password: %d\n%s", changed.Code, changed.Body)
	}
	fx.service.forget("demo", fx.account("ada@example.org").ID)
	if got := fx.principal("demo.example", elsewhere); got != nil {
		t.Errorf("another browser is still signed in: %v", got)
	}
	if got := fx.principal("demo.example", renewed); got == nil {
		t.Error("the browser that changed the password is signed out")
	}
	if w := fx.act("demo.example", "signin",
		url.Values{"email": {"ada@example.org"}, "password": {"a new password"}}); w.Code != http.StatusSeeOther {
		t.Errorf("signing in with the new password: %d", w.Code)
	}
}

func (fx *fixture) account(email string) *Account {
	fx.t.Helper()
	account, err := fx.service.cfg.Store.ByEmail(fx.t.Context(), "demo", email)
	if err != nil {
		fx.t.Fatal(err)
	}
	return account
}

// A new address counts once the link sent to it is opened; the old address hears of it. An address that has an
// account gets nothing, with the same answer.
func TestAVisitorChangesTheAddress(t *testing.T) {
	fx := newFixture(t)
	session := fx.signedIn("ada@example.org", "Ada")
	fx.signedIn("bob@example.org", "")
	sent := len(fx.outbox.Sent())
	request := func(email, password string) *httptest.ResponseRecorder {
		return fx.act("demo.example", "email", url.Values{"email": {email}, "password": {password}}, session)
	}
	if w := request("ada@new.example", "wrong guess"); w.Code != http.StatusUnauthorized {
		t.Errorf("a wrong password: %d", w.Code)
	}
	if w := request("bob@example.org", "a good password"); w.Code != 200 || !strings.Contains(w.Body.String(), "ist ein Link dorthin unterwegs") ||
		len(fx.outbox.Sent()) != sent {
		t.Errorf("the address of another account: %d, %d e-mails\n%s", w.Code, len(fx.outbox.Sent())-sent, w.Body)
	}
	if w := request("ADA@new.example", "a good password"); w.Code != 200 {
		t.Fatalf("a new address: %d\n%s", w.Code, w.Body)
	}
	verify := fx.link("verify")
	if to := fx.outbox.Sent()[len(fx.outbox.Sent())-1].To; to != "ada@new.example" || fx.account("ada@example.org") == nil {
		t.Errorf("the link went to %s", to)
	}
	page := fx.do("GET", verify, nil)
	if page.Code != 200 || !strings.Contains(page.Body.String(), "ada@new.example") || !strings.Contains(page.Body.String(), `name="do" value="verify"`) {
		t.Errorf("the page of the link: %d\n%s", page.Code, page.Body)
	}
	token := fx.token("verify")
	done := fx.act("demo.example", "verify", url.Values{"token": {token}})
	if done.Code != 200 || !strings.Contains(done.Body.String(), "hat jetzt die Adresse ada@new.example") {
		t.Fatalf("confirming: %d\n%s", done.Code, done.Body)
	}
	fx.service.Wait()
	if told := fx.outbox.Sent()[len(fx.outbox.Sent())-1]; told.To != "ada@example.org" || !strings.Contains(told.Text, "ada@new.example") {
		t.Errorf("the old address: %+v", told)
	}
	if again := fx.act("demo.example", "verify", url.Values{"token": {token}}); again.Code != http.StatusGone {
		t.Errorf("the link a second time: %d", again.Code)
	}
	if w := fx.act("demo.example", "signin",
		url.Values{"email": {"ada@new.example"}, "password": {"a good password"}}); w.Code != http.StatusSeeOther {
		t.Errorf("signing in with the new address: %d", w.Code)
	}
}

// A visitor downloads what the site keeps of the account, without the hash of the password, and deletes the account.
func TestAVisitorTakesTheDataAndLeaves(t *testing.T) {
	fx := newFixture(t)
	session := fx.signedIn("ada@example.org", "Ada")
	w := fx.do("GET", "https://demo.example/-/account/?export", nil, session)
	var data map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || data["email"] != "ada@example.org" || data["site"] != "demo" ||
		data["invited_by"] != "rosa" || data["last_login"] == nil {
		t.Errorf("the data: %v %s", err, w.Body)
	}
	if strings.Contains(w.Body.String(), "argon") || strings.Contains(w.Body.String(), "password") ||
		w.Header().Get("Content-Disposition") != `attachment; filename="account-demo.json"` {
		t.Errorf("the download: %v\n%s", w.Header(), w.Body)
	}

	if w := fx.act("demo.example", "delete", url.Values{"password": {"wrong guess"}}, session); w.Code != http.StatusUnauthorized {
		t.Errorf("a wrong password: %d", w.Code)
	}
	gone := fx.act("demo.example", "delete", url.Values{"password": {"a good password"}}, session)
	if gone.Code != 200 || !strings.Contains(gone.Body.String(), "Ihr Konto ist gelöscht.") {
		t.Fatalf("deleting: %d\n%s", gone.Code, gone.Body)
	}
	cleared := slices.ContainsFunc(gone.Result().Cookies(), func(c *http.Cookie) bool { return c.Name == cookieName && c.MaxAge < 0 })
	if !cleared {
		t.Errorf("the cookie stays: %v", gone.Header())
	}
	if _, err := fx.service.cfg.Store.ByEmail(t.Context(), "demo", "ada@example.org"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the account is still there: %v", err)
	}
}

// Every text is there in every built-in language, and every text the pages and the code name is there.
func TestTheTextsAreComplete(t *testing.T) {
	packs := langpack.Builtin()
	english := packs.Pack("en").Texts[langpack.Visitors]
	for _, lang := range packs.Languages() {
		own := packs.Pack(lang.Code).Texts[langpack.Visitors]
		for key := range english {
			if own[key].Empty() {
				t.Errorf("%s lacks %s", lang.Code, key)
			}
		}
	}
	// the keys in the template, in calls of text, and those the code passes on to show (answer, AgainText)
	named := regexp.MustCompile(`index \.T "([^"]+)"|\btext\([^,()]+, "([^"]+)"|"(account\.[a-z]+\.[a-z]+|account\.open|register\.again|link\.ask|(?:un)?subscribe\.[a-z.]+|form\.[a-z]+|mail\.form\.[a-z.]+)"`)
	for _, file := range []string{
		"web/account.html", "web/account-forms.html", "handlers.go", "forms.go", "register.go", "account.go", "service.go",
		"subscribe.go", "announce.go", "passkeys.go", "links.go", "formpage.go", "web/form.html",
	} {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, found := range named.FindAllStringSubmatch(string(source), -1) {
			key := found[1] + found[2] + found[3]
			if _, ok := english[key]; !ok && !strings.HasSuffix(key, ".") {
				t.Errorf("%s names the text %s, which is missing", file, key)
			}
		}
	}
}

// The script of the page finds the proof of work the server checks (it is run in Node, where there is one).
func TestTheScriptProvesTheWork(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	const challenge = "eyJ0IjoxNzAwMDAwMDAwMDAwLCJyIjoiYWJjIn0.ä"
	program := `const m = require("./web/account.js");
console.log(JSON.stringify({hash: m.sha256(process.argv[1]), nonce: m.solve(process.argv[1], 16, 0, 1e7)}));`
	out, err := exec.Command(node, "-e", program, challenge).Output()
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Hash  string
		Nonce int
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err, string(out))
	}
	if sum := sha256.Sum256([]byte(challenge)); got.Hash != hex.EncodeToString(sum[:]) {
		t.Errorf("the SHA-256 of the script: %s", got.Hash)
	}
	if !proven(challenge, strconv.Itoa(got.Nonce), powBits) {
		t.Errorf("%d does not prove the work", got.Nonce)
	}
}
