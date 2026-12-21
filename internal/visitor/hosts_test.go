package visitor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/webauthn/webauthntest"
)

// withLanguageHosts adds the site lindenhain (German, English) to the fixture, whose English pages are on hosts of
// their own (lindenhain-en.example), with the account pages pages; hosts: those of the languages count, as on the live server.
func (fx *fixture) withLanguageHosts(hosts bool, pages ...Page) *site.Site {
	fx.t.Helper()
	lindenhain := &site.Site{
		Name: "lindenhain", BaseURL: "https://lindenhain.example", Languages: []string{"de", "en"},
		Hosts: []string{"lindenhain.example"},
		LanguageHosts: map[string]site.LanguageHost{
			"en": {Hosts: []string{"lindenhain-en.example"}, BaseURL: "https://lindenhain-en.example"},
		},
	}
	fx.sites["lindenhain.example"], fx.sites["lindenhain-en.example"] = lindenhain, lindenhain
	cfg := fx.cfg
	if hosts {
		cfg.HostLanguage = func(r *http.Request) string {
			if r.Host == "lindenhain-en.example" {
				return "en"
			}
			return ""
		}
	}
	offer := cfg.Offer
	cfg.Offer = func(r *http.Request, st *site.Site) Offer {
		found := offer(r, st)
		if st == lindenhain {
			found.Account = pages
		}
		return found
	}
	fx.cfg = cfg
	fx.serve(cfg)
	return lindenhain
}

// visitor invites a visitor to the site and lets them choose a password, on the hosts of the site.
func (fx *fixture) visitor(st *site.Site, email string) {
	fx.t.Helper()
	admin := httptest.NewRequest("POST", "https://editorial.example/_camus/api/sites/lindenhain/visitors", nil)
	if _, err := fx.service.Invite(admin, "rosa", st, Invitation{Email: email}); err != nil {
		fx.t.Fatal(err)
	}
	fx.service.Wait()
	sent := fx.outbox.Sent()
	token := regexp.MustCompile(`welcome=(\S+)`).FindStringSubmatch(sent[len(sent)-1].Text)
	if token == nil {
		fx.t.Fatalf("no invitation: %s", sent[len(sent)-1].Text)
	}
	welcome, _ := url.QueryUnescape(token[1])
	chosen := fx.act("lindenhain.example", "welcome",
		url.Values{"token": {welcome}, "password": {"a good password"}, "repeat": {"a good password"}})
	if chosen.Code != http.StatusSeeOther {
		fx.t.Fatalf("choosing the password: %d\n%s", chosen.Code, chosen.Body)
	}
}

// follow follows the redirects of a sign-in through the hosts of a site (see carry), keeping the cookies of each
// host, to where it ends.
func (fx *fixture) follow(w *httptest.ResponseRecorder, jar map[string]*http.Cookie) string {
	fx.t.Helper()
	for range 5 {
		location := w.Header().Get("Location")
		if !strings.Contains(location, accountPath+"carry?") {
			return location
		}
		address, _ := url.Parse(location)
		w = fx.do("GET", location, nil)
		if w.Code != http.StatusSeeOther || w.Header().Get("Referrer-Policy") != "no-referrer" {
			fx.t.Fatalf("%s took no session over: %d %s", location, w.Code, w.Body)
		}
		if jar[address.Host] = cookie(w, cookieName); jar[address.Host] == nil {
			fx.t.Fatalf("%s set no session", location)
		}
		if again := fx.do("GET", location, nil); again.Code != http.StatusBadRequest {
			fx.t.Errorf("the key of %s holds twice: %d", location, again.Code)
		}
	}
	fx.t.Fatal("too many hosts")
	return ""
}

// On the hosts of a language with hosts of its own, the forms of the accounts stay there: the account page of the
// language at its path there, its e-mails in the language and with links back to it; a sign-in on one host goes
// through the others, each of which takes the session over once, and ends where it began.
func TestTheAccountsKeepToTheHostsOfALanguage(t *testing.T) {
	fx := newFixture(t)
	lindenhain := fx.withLanguageHosts(true, Page{Path: "/en/account", Lang: "en"}, Page{Path: "/konto", Lang: "de"})
	fx.visitor(lindenhain, "ada@example.org")

	for address, want := range map[string]string{
		"https://lindenhain-en.example/members": "/account", "https://lindenhain.example/intern": "/konto",
	} {
		if got := fx.service.SignInAt(httptest.NewRequest("GET", address, nil)); got != want {
			t.Errorf("%s signs in at %q, want %q", address, got, want)
		}
	}
	if w := fx.do("GET", "https://lindenhain-en.example"+accountPath, nil); w.Code != http.StatusSeeOther ||
		w.Header().Get("Location") != "/account" {
		t.Errorf("the page of the server sends on to %d %q", w.Code, w.Header().Get("Location"))
	}

	// the form of the account page at /account on lindenhain-en.example is that of /en/account
	pages := fx.service.Pages(http.NotFoundHandler(), nil)
	form := url.Values{
		"do": {doSignin}, "email": {"ada@example.org"}, "password": {"a good password"},
		"next": {"/members"},
	}
	r := httptest.NewRequest("POST", "https://lindenhain-en.example/account", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	w := httptest.NewRecorder()
	pages.ServeHTTP(w, r)
	signedIn := cookie(w, cookieName)
	if w.Code != http.StatusSeeOther || signedIn == nil ||
		!strings.HasPrefix(w.Header().Get("Location"), "https://lindenhain.example"+accountPath+"carry?key=") {
		t.Fatalf("the sign-in on lindenhain-en.example: %d %q\n%s", w.Code, w.Header().Get("Location"), w.Body)
	}
	jar := map[string]*http.Cookie{}
	if end := fx.follow(w, jar); end != "https://lindenhain-en.example/members" {
		t.Errorf("the sign-in ends at %q", end)
	}
	if jar["lindenhain.example"] == nil || fx.principal("lindenhain.example", jar["lindenhain.example"]) == nil {
		t.Errorf("signed in on lindenhain.example: %v", fx.principal("lindenhain.example", jar["lindenhain.example"]))
	}
	if key := regexp.MustCompile(`key=[^&]+`).FindString(w.Header().Get("Location")); key != "" {
		if wrong := fx.do("GET", "https://lindenhain-en.example"+accountPath+"carry?"+key, nil); wrong.Code != http.StatusBadRequest {
			t.Errorf("the key on another host: %d", wrong.Code)
		}
		used, err := url.ParseQuery(key)
		if err != nil {
			t.Fatal(err)
		}
		for _, other := range respellings(t, used.Get("key")) {
			again := fx.do("GET", "https://lindenhain.example"+accountPath+"carry?"+url.Values{"key": {other}}.Encode(), nil)
			if again.Code != http.StatusBadRequest || cookie(again, cookieName) != nil {
				t.Errorf("the key once more in another spelling, %q: %d", other, again.Code)
			}
		}
	}

	// a link asked for on lindenhain-en.example is in English and leads back there
	fx.act("lindenhain-en.example", doLink, url.Values{"email": {"ada@example.org"}, "next": {"/members"}})
	fx.service.Wait()
	sent := fx.outbox.Sent()
	asked := sent[len(sent)-1]
	if asked.Subject != "Your link to sign in to Site lindenhain" ||
		!strings.Contains(asked.Text, "https://lindenhain-en.example/account?enter=") ||
		!strings.Contains(asked.Text, "next=%2Fmembers") {
		t.Errorf("the link asked for on lindenhain-en.example: %s\n%s", asked.Subject, asked.Text)
	}
	fx.act("lindenhain.example", doLink, url.Values{"email": {"ada@example.org"}})
	fx.service.Wait()
	sent = fx.outbox.Sent()
	if asked := sent[len(sent)-1]; !strings.HasPrefix(asked.Subject, "Ihr Link") ||
		!strings.Contains(asked.Text, "https://lindenhain.example/konto?enter=") {
		t.Errorf("the link asked for on lindenhain.example: %s\n%s", asked.Subject, asked.Text)
	}
}

// Where the language has no account page on its hosts, the page of the server there has the forms; where the hosts of
// the languages do not count (the editorial server), the folders do, and a sign-in stays where it is.
func TestTheAccountsWithoutAPageOnTheHostsOfALanguage(t *testing.T) {
	fx := newFixture(t)
	lindenhain := fx.withLanguageHosts(true, Page{Path: "/konto", Lang: "de"})
	fx.visitor(lindenhain, "ada@example.org")
	if got := fx.service.SignInAt(httptest.NewRequest("GET", "https://lindenhain-en.example/members", nil)); got != accountPath {
		t.Errorf("signs in at %q", got)
	}
	if w := fx.do("GET", "https://lindenhain-en.example"+accountPath+"?next=/members", nil); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `lang="en"`) {
		t.Errorf("the page of the server on lindenhain-en.example: %d\n%s", w.Code, w.Body)
	}
	signedIn := fx.act("lindenhain-en.example", doSignin, url.Values{
		"email": {"ada@example.org"}, "password": {"a good password"}, "next": {"/members"},
	})
	jar := map[string]*http.Cookie{}
	if end := fx.follow(signedIn, jar); end != "https://lindenhain-en.example/members" || jar["lindenhain.example"] == nil {
		t.Errorf("the sign-in ends at %q, %v", end, jar)
	}
	fx.act("lindenhain-en.example", doForgot, url.Values{"email": {"ada@example.org"}})
	fx.service.Wait()
	sent := fx.outbox.Sent()
	if !strings.Contains(sent[len(sent)-1].Text, "https://lindenhain-en.example/-/account/?reset=") {
		t.Errorf("the link for a new password: %s", sent[len(sent)-1].Text)
	}

	editorial := newFixture(t)
	lindenhain = editorial.withLanguageHosts(false, Page{Path: "/en/account", Lang: "en"})
	editorial.visitor(lindenhain, "ada@example.org")
	if got := editorial.service.SignInAt(httptest.NewRequest("GET", "https://lindenhain-en.example/en/members", nil)); got != "/en/account" {
		t.Errorf("the editorial server signs in at %q", got)
	}
	stays := editorial.act("lindenhain-en.example", doSignin, url.Values{
		"email": {"ada@example.org"}, "password": {"a good password"}, "next": {"/en/members"},
	})
	if stays.Header().Get("Location") != "/en/members" {
		t.Errorf("the sign-in on the editorial server goes on to %q", stays.Header().Get("Location"))
	}
}

// On a site whose languages have hosts of their own, a passkey is for the host of the public address of the site on
// every one of them, which names the others in /.well-known/webauthn: made on lindenhain-en.example, it signs in on
// lindenhain.example and back. A browser that cannot use the related origins makes one for its own host, which holds there
// only; one for a host of nobody's holds nowhere. Where the hosts of the languages do not count, nor on a site without
// them, there are no related origins, and the passkeys are for the host of the request.
func TestAPasskeyHoldsOnEveryHostOfTheLanguages(t *testing.T) {
	fx := newFixture(t)
	lindenhain := fx.withLanguageHosts(true)
	fx.visitor(lindenhain, "ada@example.org")
	stored := func() []auth.Passkey {
		account, err := fx.service.cfg.Store.ByEmail(t.Context(), "lindenhain", "ada@example.org")
		if err != nil {
			t.Fatal(err)
		}
		return account.Passkeys
	}
	session := cookie(fx.act("lindenhain-en.example", doSignin, url.Values{
		"email": {"ada@example.org"}, "password": {"a good password"},
	}), cookieName)
	add := func(key *webauthntest.Authenticator) *httptest.ResponseRecorder {
		page := fx.do("GET", "https://lindenhain-en.example"+accountPath, nil, session).Body.String()
		given := offer(t, page, "create")
		if given.Options.RP.ID != "lindenhain.example" {
			t.Errorf("the passkey made on lindenhain-en.example is for %q", given.Options.RP.ID)
		}
		return fx.act("lindenhain-en.example", doPasskeyAdd, url.Values{
			"token": {given.Token}, "credential": {credential(t, key.Create(given))},
			"password": {"a good password"},
		}, session)
	}
	signIn := func(host string, key *webauthntest.Authenticator) *httptest.ResponseRecorder {
		given := offer(t, fx.do("GET", "https://"+host+accountPath, nil).Body.String(), "get")
		if given.Options.RPID != "lindenhain.example" {
			t.Errorf("the passkeys asked for on %s are for %q", host, given.Options.RPID)
		}
		return fx.act(host, doPasskey, url.Values{"token": {given.Token}, "credential": {credential(t, key.Get(given))}})
	}

	phone := webauthntest.New(t, true)
	phone.Origin, phone.RPID = "https://lindenhain-en.example", "lindenhain.example"
	if w := add(phone); w.Code != http.StatusOK {
		t.Fatalf("adding the passkey on lindenhain-en.example: %d\n%s", w.Code, w.Body)
	}
	if keys := stored(); len(keys) != 1 || keys[0].RPID != "lindenhain.example" {
		t.Fatalf("the passkeys of the account: %+v", keys)
	}
	for _, host := range []string{"lindenhain.example", "lindenhain-en.example"} {
		phone.Origin = "https://" + host
		if w := signIn(host, phone); w.Code != http.StatusSeeOther || cookie(w, cookieName) == nil {
			t.Errorf("the passkey signs in on %s: %d\n%s", host, w.Code, w.Body)
		}
	}

	// a browser without related origins: a passkey of its own host
	firefox := webauthntest.New(t, false)
	firefox.Origin, firefox.RPID = "https://lindenhain-en.example", "lindenhain-en.example"
	if w := add(firefox); w.Code != http.StatusOK {
		t.Fatalf("adding the passkey of lindenhain-en.example: %d\n%s", w.Code, w.Body)
	}
	if keys := stored(); len(keys) != 2 || keys[1].RPID != "lindenhain-en.example" {
		t.Fatalf("the passkeys of the account: %+v", keys)
	}
	if w := signIn("lindenhain-en.example", firefox); w.Code != http.StatusSeeOther {
		t.Errorf("the passkey of lindenhain-en.example signs in there: %d\n%s", w.Code, w.Body)
	}
	firefox.Origin = "https://lindenhain.example"
	if w := signIn("lindenhain.example", firefox); w.Code != http.StatusUnauthorized {
		t.Errorf("the passkey of lindenhain-en.example on lindenhain.example: %d", w.Code)
	}
	stranger := webauthntest.New(t, false)
	stranger.Origin, stranger.RPID = "https://lindenhain-en.example", "elsewhere.example"
	if w := add(stranger); w.Code == http.StatusOK || len(stored()) != 2 {
		t.Errorf("a passkey of another host was added: %d", w.Code)
	}

	// the related origins, on the host of the passkeys only
	w := fx.do("GET", "https://lindenhain.example"+RelatedOriginsPath, nil)
	var related struct {
		Origins []string `json:"origins"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &related); err != nil || w.Code != http.StatusOK ||
		w.Header().Get("Content-Type") != "application/json" ||
		!slices.Equal(related.Origins, []string{"https://lindenhain.example", "https://lindenhain-en.example"}) {
		t.Errorf("the related origins: %d %q %v\n%s", w.Code, w.Header().Get("Content-Type"), err, w.Body)
	}
	if w := fx.do("GET", "https://lindenhain-en.example"+RelatedOriginsPath, nil); w.Code != http.StatusNotFound {
		t.Errorf("the related origins on lindenhain-en.example: %d", w.Code)
	}
	if w := fx.do("GET", "https://demo.example"+RelatedOriginsPath, nil); w.Code != http.StatusNotFound {
		t.Errorf("the related origins of a site without hosts of its languages: %d", w.Code)
	}
	editorial := newFixture(t)
	editorial.withLanguageHosts(false)
	if w := editorial.do("GET", "https://lindenhain.example"+RelatedOriginsPath, nil); w.Code != http.StatusNotFound {
		t.Errorf("the related origins of the editorial server: %d", w.Code)
	}
	page := editorial.do("GET", "https://lindenhain-en.example"+accountPath, nil).Body.String()
	if given := offer(t, page, "get"); given.Options.RPID != "lindenhain-en.example" {
		t.Errorf("the passkeys of the editorial server are for %q", given.Options.RPID)
	}
}

// The origins of a site name the hosts it names in full, with the scheme and the port of their public address.
func TestTheOriginsOfASite(t *testing.T) {
	st := &site.Site{
		BaseURL: "http://www.example.org:8080", Hosts: []string{"www.example.org", "example.org", "*.example.org", "10.0.0.1"},
		Languages: []string{"de", "en", "fr"},
		LanguageHosts: map[string]site.LanguageHost{
			"fr": {Hosts: []string{"example.fr"}, BaseURL: "https://example.fr"},
			"en": {Hosts: []string{"example.com", "www.example.com"}, BaseURL: "https://www.example.com"},
		},
	}
	want := []string{
		"http://www.example.org:8080", "http://example.org:8080", "https://www.example.com", "https://example.com",
		"https://example.fr",
	}
	if got := originsOf(st); !slices.Equal(got, want) {
		t.Errorf("the origins: %q", got)
	}
}
