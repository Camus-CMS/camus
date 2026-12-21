package visitor

import (
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/webauthn"
	"github.com/camus-cms/camus/internal/webauthn/webauthntest"
)

// device is a passkey for the demo site.
func device(t *testing.T, synced bool) *webauthntest.Authenticator {
	key := webauthntest.New(t, synced)
	key.Origin, key.RPID = "https://demo.example", "demo.example"
	return key
}

var (
	optionsIn = regexp.MustCompile(`data-passkey="(get|create)" data-options="([^"]*)"`)
	tokenIn   = regexp.MustCompile(`name="token" value="([^"]*)"`)
)

// offer is the first form of the passkeys of a page that does kind (get, create): its sealed state and its options.
func offer(t *testing.T, page, kind string) webauthntest.Offer {
	t.Helper()
	for _, found := range optionsIn.FindAllStringSubmatchIndex(page, -1) {
		if page[found[2]:found[3]] != kind {
			continue
		}
		var out webauthntest.Offer
		if err := json.Unmarshal([]byte(html.UnescapeString(page[found[4]:found[5]])), &out.Options); err != nil {
			t.Fatal(err)
		}
		token := tokenIn.FindStringSubmatch(page[found[1]:])
		if token == nil {
			t.Fatalf("the form of the passkey has no token:\n%s", page)
		}
		out.Token = html.UnescapeString(token[1])
		return out
	}
	t.Fatalf("the page offers no passkey to %s:\n%s", kind, page)
	return webauthntest.Offer{}
}

// credential is the answer of the browser as the form sends it.
func credential(t *testing.T, answer webauthn.Answer) string {
	data, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// passkeyOf is the passkey of the authenticator as an account keeps it.
func passkeyOf(key *webauthntest.Authenticator) auth.Passkey {
	return auth.Passkey{ID: key.ID(), Name: "Passkey", PublicKey: key.PublicKey(), RPID: key.RPID, Synced: key.Synced}
}

// addPasskey adds the passkey in the account page of the session, with the password.
func (fx *fixture) addPasskey(key *webauthntest.Authenticator, name, password string, session *http.Cookie) (
	webauthntest.Offer, *httptest.ResponseRecorder,
) {
	fx.t.Helper()
	page := fx.do("GET", "https://demo.example/-/account/", nil, session).Body.String()
	given := offer(fx.t, page, "create")
	return given, fx.act("demo.example", doPasskeyAdd, url.Values{
		"token": {given.Token}, "credential": {credential(fx.t, key.Create(given))}, "name": {name},
		"password": {password},
	}, session)
}

// passkeySignIn signs in with the passkey from the form to sign in of the demo site (with the cookies, that of the
// account page).
func (fx *fixture) passkeySignIn(key *webauthntest.Authenticator, cookies ...*http.Cookie) (webauthntest.Offer,
	*httptest.ResponseRecorder,
) {
	fx.t.Helper()
	page := fx.do("GET", "https://demo.example/-/account/", nil, cookies...).Body.String()
	given := offer(fx.t, page, "get")
	return given, fx.act("demo.example", doPasskey, url.Values{
		"token": {given.Token}, "credential": {credential(fx.t, key.Get(given))},
	}, cookies...)
}

// A visitor adds a passkey in the account page after the password and signs in with it alone, from the button or
// the autofill of the form to sign in; neither the answer nor the page counts twice, on any server, and a passkey
// that is no account's, or of another address, signs nobody in. The passkey is in the data of the account, and goes
// after the password.
func TestAVisitorAddsAPasskeyAndSignsInWithIt(t *testing.T) {
	fx := newFixture(t)
	session := fx.signedIn("ada@example.org", "Ada")
	account := fx.account("ada@example.org")
	phone := device(t, true)
	page := fx.do("GET", "https://demo.example/-/account/", nil, session).Body.String()
	given := offer(t, page, "create")
	options := given.Options
	if options.RP.ID != "demo.example" || options.RP.Name != "Site demo" ||
		options.User.ID != webauthn.Encoding.EncodeToString([]byte(account.ID)) ||
		options.User.Name != "ada@example.org" || options.User.DisplayName != "Ada" ||
		!strings.Contains(page, `id="account-passkey-password"`) || !strings.Contains(page, "<h2>Passkeys</h2>") {
		t.Fatalf("the offer of the account page: %+v\n%s", options, page)
	}

	if _, w := fx.addPasskey(phone, "iPhone", "wrong guess", session); w.Code != http.StatusUnauthorized ||
		!strings.Contains(w.Body.String(), "Das Passwort stimmt nicht.") {
		t.Errorf("a wrong password: %d\n%s", w.Code, w.Body)
	}
	given, w := fx.addPasskey(phone, "  iPhone\n", "a good password", session)
	if body := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(body, "Der Passkey ist hinzugefügt.") ||
		!strings.Contains(body, "<strong>iPhone</strong>") || !strings.Contains(body, "noch nicht verwendet") {
		t.Fatalf("adding the passkey: %d\n%s", w.Code, body)
	}
	keys := fx.account("ada@example.org").Passkeys
	if len(keys) != 1 || keys[0].ID != phone.ID() || keys[0].Name != "iPhone" || keys[0].RPID != "demo.example" ||
		!keys[0].Synced || strings.Join(keys[0].Transports, ",") != "internal" {
		t.Fatalf("the passkeys of the account: %+v", keys)
	}
	again := fx.act("demo.example", doPasskeyAdd, url.Values{
		"token": {given.Token}, "credential": {credential(t, device(t, false).Create(given))},
		"password": {"a good password"},
	}, session)
	if again.Code != http.StatusConflict || !strings.Contains(again.Body.String(), "Das hat zu lange gedauert.") {
		t.Errorf("the offer of the account page twice: %d", again.Code)
	}

	signin := fx.do("GET", "https://demo.example/-/account/", nil).Body.String()
	if !strings.Contains(signin, `autocomplete="username webauthn"`) || !strings.Contains(signin, "data-autofill") ||
		!strings.Contains(signin, `<script src="/-/account/passkey.js"></script>`) {
		t.Errorf("the form to sign in offers no passkey:\n%s", signin)
	}
	given, w = fx.passkeySignIn(phone)
	signedIn := cookie(w, cookieName)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/-/account/" || signedIn == nil {
		t.Fatalf("signing in with the passkey: %d %v\n%s", w.Code, w.Header(), w.Body)
	}
	if who := fx.principal("demo.example", signedIn); len(who) == 0 || who[0] != "Ada" {
		t.Errorf("who the passkey signed in: %v", who)
	}
	if key := fx.account("ada@example.org").Passkeys[0]; key.LastUsed.IsZero() {
		t.Errorf("the passkey has not been used: %+v", key)
	}
	replayed := fx.act("demo.example", doPasskey, url.Values{
		"token": {given.Token}, "credential": {credential(t, phone.Get(given))},
	})
	if replayed.Code != http.StatusConflict || cookie(replayed, cookieName) != nil {
		t.Errorf("the same page twice: %d", replayed.Code)
	}
	twin := fx.twin()
	page = twin.do("GET", "https://demo.example/-/account/", nil).Body.String()
	given = offer(t, page, "get")
	answer := credential(t, phone.Get(given))
	if w := fx.act("demo.example", doPasskey, url.Values{"token": {given.Token}, "credential": {answer}}); w.Code != http.StatusSeeOther {
		t.Fatalf("signing in on the first server: %d", w.Code)
	}
	if w := twin.act("demo.example", doPasskey, url.Values{"token": {given.Token}, "credential": {answer}}); w.Code != http.StatusConflict {
		t.Errorf("the same answer on the second server: %d", w.Code)
	}
	// later, too, where the page would end in another hour than it did when it was first answered
	now := fx.service.cfg.Now()
	fx.pass(now.Truncate(time.Hour).Add(time.Hour + 20*time.Minute).Sub(now))
	given = offer(t, fx.do("GET", "https://demo.example/-/account/", nil).Body.String(), "get")
	answer = credential(t, phone.Get(given))
	if w := fx.act("demo.example", doPasskey, url.Values{"token": {given.Token}, "credential": {answer}}); w.Code != http.StatusSeeOther {
		t.Fatalf("signing in at twenty past: %d", w.Code)
	}
	fx.pass(25 * time.Minute)
	if w := twin.act("demo.example", doPasskey, url.Values{"token": {given.Token}, "credential": {answer}}); w.Code != http.StatusConflict {
		t.Errorf("the same answer 25 minutes later on the second server: %d", w.Code)
	}

	stranger := device(t, false)
	stranger.Handle = []byte(account.ID)
	if _, w := fx.passkeySignIn(stranger); w.Code != http.StatusUnauthorized ||
		!strings.Contains(w.Body.String(), "Der Passkey wurde nicht angenommen.") {
		t.Errorf("a passkey the account does not have: %d\n%s", w.Code, w.Body)
	}
	elsewhere := device(t, true)
	elsewhere.RawID, elsewhere.Handle = phone.RawID, phone.Handle
	elsewhere.Origin = "https://demo.example.net"
	if _, w := fx.passkeySignIn(elsewhere); w.Code != http.StatusUnauthorized {
		t.Errorf("an answer from another address: %d", w.Code)
	}
	nobody := device(t, false)
	nobody.Handle = []byte("0123456789abcdef0123456789abcdef")
	if _, w := fx.passkeySignIn(nobody); w.Code != http.StatusUnauthorized {
		t.Errorf("a passkey of no account: %d", w.Code)
	}
	fx.addressless("visitor added a passkey", "via=passkey")

	exported := fx.do("GET", "https://demo.example/-/account/?export", nil, session).Body.String()
	if !strings.Contains(exported, `"name": "iPhone"`) || !strings.Contains(exported, `"host": "demo.example"`) ||
		strings.Contains(exported, keys[0].PublicKey) {
		t.Errorf("the data of the account:\n%s", exported)
	}
	if w := fx.act("demo.example", doPasskeyDrop, url.Values{"id": {phone.ID()}, "password": {"wrong"}}, session); w.Code != http.StatusUnauthorized {
		t.Errorf("removing with a wrong password: %d", w.Code)
	}
	removed := fx.act("demo.example", doPasskeyDrop, url.Values{"id": {phone.ID()}, "password": {"a good password"}}, session)
	if removed.Code != http.StatusOK || !strings.Contains(removed.Body.String(), "Der Passkey ist entfernt.") ||
		len(fx.account("ada@example.org").Passkeys) != 0 {
		t.Errorf("removing the passkey: %d\n%s", removed.Code, removed.Body)
	}
	if _, w := fx.passkeySignIn(phone); w.Code != http.StatusUnauthorized {
		t.Errorf("the removed passkey: %d", w.Code)
	}
}

// An account that signs in through a service adds a passkey without a password shortly after its sign-in, and may then
// stop the service: the passkey alone signs it in, is the last way in, and signs it in anew where a change asks for
// it.
func TestAPasskeyCanBeTheOnlyWayIn(t *testing.T) {
	fx := newFixture(t)
	idp := fx.withService(site.RegistrationOpen)
	idp.SignIn(ada(true))
	session := cookie(fx.through("demo.example", ""), cookieName)
	key := device(t, false)
	if _, w := fx.addPasskey(key, "YubiKey", "", session); w.Code != http.StatusOK ||
		strings.Contains(w.Body.String(), `id="account-passkey-password"`) {
		t.Fatalf("adding a passkey after the sign-in through the service: %d\n%s", w.Code, w.Body)
	}
	if w := fx.act("demo.example", "unlink", url.Values{"provider": {"sso"}}, session); w.Code != http.StatusOK {
		t.Fatalf("stopping the service, with a passkey left: %d\n%s", w.Code, w.Body)
	}
	account := fx.account("ada@example.org")
	if len(account.Identities) != 0 || account.PasswordHash != "" || !account.SignsIn() {
		t.Fatalf("the account: %+v", account)
	}
	if fx.principal("demo.example", session) == nil {
		t.Error("the session ends with the service, though the passkey signs the account in")
	}
	last := fx.act("demo.example", doPasskeyDrop, url.Values{"id": {key.ID()}}, session)
	if last.Code != http.StatusConflict || !strings.Contains(last.Body.String(), "Das ist Ihr einziger Weg") {
		t.Errorf("removing the last way in: %d\n%s", last.Code, last.Body)
	}

	fx.pass(freshFor + time.Minute)
	page := fx.do("GET", "https://demo.example/-/account/", nil, session).Body.String()
	if !strings.Contains(page, "Noch einmal mit einem Passkey anmelden") || strings.Contains(page, `data-passkey="create"`) {
		t.Errorf("long after the sign-in the account offers no sign-in anew with the passkey:\n%s", page)
	}
	if w := fx.act("demo.example", "delete", url.Values{}, session); w.Code != http.StatusForbidden {
		t.Errorf("deleting long after the sign-in: %d", w.Code)
	}
	_, signedIn := fx.passkeySignIn(key, session)
	session = cookie(signedIn, cookieName)
	if signedIn.Code != http.StatusSeeOther || session == nil {
		t.Fatalf("signing in anew from the account: %d\n%s", signedIn.Code, signedIn.Body)
	}
	if w := fx.act("demo.example", "delete", url.Values{}, session); w.Code != http.StatusOK {
		t.Errorf("deleting after a sign-in with the passkey: %d\n%s", w.Code, w.Body)
	}
	if _, err := fx.store.ByEmail(t.Context(), "demo", "ada@example.org"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the account is still there: %v", err)
	}
}

// The store keeps no passkey that is incomplete or twice, nor more than an account may have.
func TestTheStoreChecksThePasskeys(t *testing.T) {
	fx := newFixture(t)
	fx.signedIn("ada@example.org", "Ada")
	id := fx.account("ada@example.org").ID
	key := device(t, false)
	whole := passkeyOf(key)
	for name, keys := range map[string][]int{"twice": {0, 0}, "too many": make([]int, maxPasskeys+1)} {
		_, err := fx.store.Update(t.Context(), "demo", id, func(account *Account) error {
			for i := range keys {
				added := whole
				if name == "too many" {
					added.ID = whole.ID + strings.Repeat("A", i)
				}
				account.Passkeys = append(account.Passkeys, added)
			}
			return nil
		})
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	incomplete := whole
	incomplete.PublicKey = ""
	if _, err := fx.store.Update(t.Context(), "demo", id, func(account *Account) error {
		account.Passkeys = append(account.Passkeys, incomplete)
		return nil
	}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a passkey without its key: %v", err)
	}
	if got := passkeyName(strings.Repeat("ä", 80)); len([]rune(got)) != maxPasskeyName {
		t.Errorf("a long name: %q", got)
	}
	if got := passkeyName(" \t\n"); got != "Passkey" {
		t.Errorf("no name: %q", got)
	}
}

var ceremonyIn = regexp.MustCompile(`name="ceremony" value="([^"]*)"`)

// joinOffer is the form of the page of a link that goes on with a passkey: its options, and its sealed state in the
// field ceremony (the field token holds the link).
func joinOffer(t *testing.T, page string) webauthntest.Offer {
	t.Helper()
	found, ceremony := optionsIn.FindStringSubmatch(page), ceremonyIn.FindStringSubmatch(page)
	if found == nil || found[1] != "create" || ceremony == nil {
		t.Fatalf("the page offers no passkey to go on with:\n%s", page)
	}
	var out webauthntest.Offer
	if err := json.Unmarshal([]byte(html.UnescapeString(found[2])), &out.Options); err != nil {
		t.Fatal(err)
	}
	out.Token = html.UnescapeString(ceremony[1])
	return out
}

// join posts the form of the page of a link of the demo site (do: welcome, confirm) that goes on with the passkey.
func (fx *fixture) join(do, token string, key *webauthntest.Authenticator, given webauthntest.Offer,
) *httptest.ResponseRecorder {
	fx.t.Helper()
	return fx.act("demo.example", do, url.Values{
		"token": {token}, "ceremony": {given.Token}, "credential": {credential(fx.t, key.Create(given))},
	})
}

// An invited visitor takes up the invitation with a passkey instead of a password: signed in at once, a moment ago,
// and with the passkey from then on; the invitation is used up. The page of another invitation takes up nothing.
func TestAnInvitationIsTakenUpWithAPasskey(t *testing.T) {
	fx := newFixture(t)
	admin := httptest.NewRequest("POST", "https://editorial.example/_camus/api/sites/demo/visitors", nil)
	demo := fx.sites["demo.example"]
	if _, err := fx.service.Invite(admin, "rosa", demo, Invitation{Email: "bea@example.org"}); err != nil {
		t.Fatal(err)
	}
	other := joinOffer(t, fx.do("GET", fx.link(doWelcome), nil).Body.String())
	if _, err := fx.service.Invite(admin, "rosa", demo, Invitation{Email: "ada@example.org", Name: "Ada"}); err != nil {
		t.Fatal(err)
	}
	token, ada := fx.token(doWelcome), fx.account("ada@example.org")
	page := fx.do("GET", fx.link(doWelcome), nil).Body.String()
	given := joinOffer(t, page)
	if user := given.Options.User; user.ID != webauthn.Encoding.EncodeToString([]byte(ada.ID)) ||
		user.Name != "ada@example.org" || user.DisplayName != "Ada" || len(given.Options.ExcludeCredentials) != 0 ||
		!strings.Contains(page, "Passkey erstellen") || !strings.Contains(page, `src="/-/account/passkey.js"`) ||
		!strings.Contains(page, "Wählen Sie, wie Sie sich bei Ihrem Konto ada@example.org anmelden") {
		t.Fatalf("the offer of the invitation: %+v\n%s", given.Options, page)
	}

	phone := device(t, true)
	if w := fx.join(doWelcome, token, phone, other); w.Code != http.StatusConflict || cookie(w, cookieName) != nil ||
		!strings.Contains(w.Body.String(), "Das hat zu lange gedauert.") || !strings.Contains(w.Body.String(), `name="ceremony"`) {
		t.Errorf("the passkey of another invitation's page: %d\n%s", w.Code, w.Body)
	}
	w := fx.join(doWelcome, token, phone, given)
	session := cookie(w, cookieName)
	if w.Code != http.StatusSeeOther || session == nil {
		t.Fatalf("taking up the invitation with a passkey: %d\n%s", w.Code, w.Body)
	}
	account := fx.account("ada@example.org")
	if keys := account.Passkeys; len(keys) != 1 || keys[0].ID != phone.ID() || keys[0].Name != "Passkey" ||
		keys[0].LastUsed.IsZero() || account.Epoch != ada.Epoch+1 || account.PasswordHash != "" || account.Links ||
		account.LastLogin.IsZero() {
		t.Errorf("the account taken up with a passkey: %+v", account)
	}
	if again := fx.join(doWelcome, token, device(t, false), given); again.Code != http.StatusGone {
		t.Errorf("the invitation twice: %d", again.Code)
	}
	if bea := fx.account("bea@example.org"); bea.SignsIn() {
		t.Errorf("the other invitation is taken up: %+v", bea)
	}
	page = fx.do("GET", "https://demo.example/-/account/", nil, session).Body.String()
	if !strings.Contains(page, `name="do" value="email"`) || !strings.Contains(page, "<strong>Passkey</strong>") {
		t.Errorf("the account a moment after the passkey:\n%s", page)
	}
	if out := fx.act("demo.example", doLogout, nil, session); out.Code != http.StatusSeeOther {
		t.Fatalf("signing out: %d", out.Code)
	}
	if _, w := fx.passkeySignIn(phone); w.Code != http.StatusSeeOther || cookie(w, cookieName) == nil {
		t.Errorf("signing in with the passkey later: %d\n%s", w.Code, w.Body)
	}
	fx.addressless("visitor took up the invitation with a passkey")
}

// A visitor registers and goes on with a passkey: the account is made under the ID the page gave the passkey, so that
// the passkey signs it in later, and another page of the same link makes no second account. On a site that approves
// the registrations first, the account and its passkey wait.
func TestARegistrationWithAPasskey(t *testing.T) {
	fx := newFixture(t)
	demo := fx.sites["demo.example"]
	demo.Registration = site.RegistrationOpen
	form := fx.form("demo.example", "ada@example.org", "Ada")
	form.Set("next", "/news")
	if w := fx.register("demo.example", form); w.Code != http.StatusOK {
		t.Fatalf("registering: %d", w.Code)
	}
	token := fx.token(doConfirm)
	page := fx.do("GET", fx.link(doConfirm), nil).Body.String()
	if !strings.Contains(page, "<title>Anmeldung einrichten") || !strings.Contains(page, "mit einem Passwort oder weiter unten") {
		t.Errorf("the page of the link:\n%s", page)
	}
	first := joinOffer(t, page)
	given := joinOffer(t, fx.do("GET", fx.link(doConfirm), nil).Body.String())
	id, err := webauthn.Encoding.DecodeString(given.Options.User.ID)
	if user := given.Options.User; err != nil || !idPattern.Match(id) || user.ID == first.Options.User.ID ||
		user.Name != "ada@example.org" || user.DisplayName != "Ada" {
		t.Fatalf("the offer of the confirmation: %+v %v", user, err)
	}
	phone := device(t, true)
	w := fx.join(doConfirm, token, phone, given)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/news" || cookie(w, cookieName) == nil {
		t.Fatalf("confirming with a passkey: %d %v\n%s", w.Code, w.Header(), w.Body)
	}
	account := fx.account("ada@example.org")
	if keys := account.Passkeys; account.ID != string(id) || len(keys) != 1 || keys[0].ID != phone.ID() ||
		keys[0].LastUsed.IsZero() || account.PasswordHash != "" || account.Links || account.Pending {
		t.Errorf("the account made with a passkey: %+v", account)
	}
	if again := fx.join(doConfirm, token, device(t, false), first); again.Code != http.StatusGone ||
		cookie(again, cookieName) != nil {
		t.Errorf("another page of the link: %d\n%s", again.Code, again.Body)
	}
	if _, w := fx.passkeySignIn(phone); w.Code != http.StatusSeeOther || cookie(w, cookieName) == nil {
		t.Errorf("signing in with the passkey later: %d\n%s", w.Code, w.Body)
	}

	demo.Registration = site.RegistrationApproval
	if w := fx.register("demo.example", fx.form("demo.example", "bea@example.org", "")); w.Code != http.StatusOK {
		t.Fatalf("registering: %d", w.Code)
	}
	key := device(t, false)
	w = fx.join(doConfirm, fx.token(doConfirm), key, joinOffer(t, fx.do("GET", fx.link(doConfirm), nil).Body.String()))
	if w.Code != http.StatusOK || cookie(w, cookieName) != nil || !strings.Contains(w.Body.String(), "wartet jetzt auf Freigabe") {
		t.Fatalf("confirming a registration that waits: %d\n%s", w.Code, w.Body)
	}
	if bea := fx.account("bea@example.org"); !bea.Pending || len(bea.Passkeys) != 1 || !bea.Passkeys[0].LastUsed.IsZero() {
		t.Errorf("the account that waits: %+v", bea)
	}
	if _, w := fx.passkeySignIn(key); w.Code != http.StatusForbidden || cookie(w, cookieName) != nil {
		t.Errorf("the passkey of an account that waits: %d\n%s", w.Code, w.Body)
	}
	fx.addressless("visitor registered", "with=passkey")
}

// The store makes an account under the ID it is given, never over another account of that ID, and refuses one that is
// no ID; the address of an account it refuses stays free.
func TestTheStoreKeepsAGivenID(t *testing.T) {
	fx := newFixture(t)
	ctx, id := t.Context(), newID()
	if made, err := fx.store.Create(ctx, "demo", Account{ID: id, Email: "ada@example.org", Links: true}); err != nil ||
		made.ID != id {
		t.Fatalf("an account with its ID: %+v %v", made, err)
	}
	if _, err := fx.store.Create(ctx, "demo", Account{ID: id, Email: "bea@example.org", Links: true}); !errors.Is(err, ErrExists) {
		t.Errorf("an account over another: %v", err)
	}
	if _, err := fx.store.Create(ctx, "demo", Account{ID: "../" + id, Email: "bea@example.org", Links: true}); !errors.Is(err, ErrInvalid) {
		t.Errorf("an account with no ID: %v", err)
	}
	if bea, err := fx.store.Create(ctx, "demo", Account{Email: "bea@example.org", Links: true}); err != nil || bea.ID == id {
		t.Errorf("the address after the accounts refused: %+v %v", bea, err)
	}
	if ada, err := fx.store.Get(ctx, "demo", id); err != nil || ada.Email != "ada@example.org" {
		t.Errorf("the first account: %+v %v", ada, err)
	}
}
