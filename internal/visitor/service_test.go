package visitor

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/site"
)

type fixture struct {
	t       *testing.T
	service *Service
	outbox  *mail.Outbox
	mux     http.Handler // the live server: its functions below the prefix of a site, and the rest of a host
	sites   map[string]*site.Site
	clock   *atomic.Int64 // the time of the service, in Unix nanoseconds
	store   *ObjectStore
	cfg     Config
	lists   map[string]Overview // "site|/path" → an overview that offers a subscription
	events  *[]string           // "site event path", as Config.Event was told of them
	logs    *logBuffer          // what the service logged
}

// logBuffer is the log of a fixture, written by the service and its goroutines.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// addressless checks that the log tells what was done, without the address of the visitor's client (192.0.2.1, that of
// httptest): what visitors do is logged without their IP address.
func (fx *fixture) addressless(want ...string) {
	fx.t.Helper()
	log := fx.logs.String()
	if strings.Contains(log, "192.0.2.1") || strings.Contains(log, " ip=") {
		fx.t.Errorf("the log names the address of a visitor:\n%s", log)
	}
	for _, message := range want {
		if !strings.Contains(log, message) {
			fx.t.Errorf("the log lacks %q:\n%s", message, log)
		}
	}
}

// newFixture serves two sites, demo (German and English) and blog (the default language, English), with their accounts
// in a fresh store.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	store := newStore(t)
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	sites := map[string]*site.Site{
		"demo.example": {Name: "demo", BaseURL: "https://demo.example", Languages: []string{"de", "en"}},
		"blog.example": {Name: "blog", BaseURL: "https://blog.example"},
	}
	outbox := &mail.Outbox{}
	clock := &atomic.Int64{}
	clock.Store(time.Now().UnixNano())
	lists, logs := map[string]Overview{}, &logBuffer{}
	var (
		eventsMu sync.Mutex
		events   []string
	)
	cfg := Config{
		Store: store, Key: key, Shared: auth.NewSharedAttempts(store.bucket), Mail: outbox,
		Log:           slog.New(slog.NewTextHandler(logs, nil)),
		Now:           func() time.Time { return time.Unix(0, clock.Load()) },
		Site:          func(r *http.Request) *site.Site { return sites[r.Host] },
		Title:         func(_ *http.Request, s *site.Site) string { return "Site " + s.Name },
		Subscriptions: store,
		Event: func(r *http.Request, s *site.Site, event string) {
			eventsMu.Lock()
			defer eventsMu.Unlock()
			events = append(events, s.Name+" "+event+" "+site.PublicPath(r))
		},
		Offer: func(_ *http.Request, s *site.Site) Offer {
			var offered Offer
			for key, overview := range lists {
				if strings.HasPrefix(key, s.Name+"|") {
					offered.Overviews = append(offered.Overviews, overview)
				}
			}
			slices.SortFunc(offered.Overviews, func(a, b Overview) int { return strings.Compare(a.Path, b.Path) })
			return offered
		},
	}
	fx := &fixture{
		t: t, outbox: outbox, sites: sites, clock: clock, store: store, cfg: cfg, lists: lists, events: &events,
		logs: logs,
	}
	fx.serve(cfg)
	return fx
}

// serve starts the service of the fixture with cfg.
func (fx *fixture) serve(cfg Config) {
	fx.t.Helper()
	service, err := New(cfg)
	if err != nil {
		fx.t.Fatal(err)
	}
	if err := service.StartProviders(); err != nil {
		fx.t.Fatal(err)
	}
	functions, root := http.NewServeMux(), http.NewServeMux()
	service.Register(functions, root)
	fx.service, fx.mux = service, functionsFirst(cfg.Site, functions, root)
}

// functionsFirst is what the live server puts in front of its functions (see server.functionsFirst): a request below
// the prefix of the functions of its site goes to them, at its address below the prefix; every other to root.
func functionsFirst(siteOf func(*http.Request) *site.Site, functions, root http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prefix := siteOf(r).Functions()
		if strings.HasPrefix(r.URL.Path, prefix) {
			functions.ServeHTTP(w, site.ForFunction(r, prefix))
			return
		}
		root.ServeHTTP(w, r)
	})
}

// The addresses of the functions of the accounts and the subscriptions on a site with the default prefix.
const (
	accountPath   = "/-/" + Function
	authPath      = "/-/" + AuthFunction
	subscribePath = "/-/" + SubscribeFunction
)

// twin is a second server of the same sites, as another replica of the live server: the same store, key, clock and
// mail, a service of its own that shares the counts and stamps of the store as a server of its own does.
func (fx *fixture) twin() *fixture {
	twin := *fx
	cfg := fx.cfg
	cfg.Shared = auth.NewSharedAttempts(fx.store.bucket)
	twin.serve(cfg)
	return &twin
}

// pass lets time pass for the service.
func (fx *fixture) pass(d time.Duration) { fx.clock.Add(int64(d)) }

// do sends a request to a host; a form is posted from a page of that host, as a browser does.
func (fx *fixture) do(method, address string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	r := httptest.NewRequest(method, address, body)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	fx.mux.ServeHTTP(w, r)
	return w
}

// act posts a form of the accounts to the page of the server of a host, as a browser does: do says what it does (see
// forms.go).
func (fx *fixture) act(host, do string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	values := url.Values{"do": {do}}
	for name, value := range form {
		values[name] = value
	}
	return fx.do("POST", "https://"+host+accountPath, values, cookies...)
}

// link is the address of the last e-mail's link of the accounts (key: welcome, reset, confirm, verify), on its site.
func (fx *fixture) link(key string) string {
	fx.t.Helper()
	fx.service.Wait()
	sent := fx.outbox.Sent()
	if len(sent) == 0 {
		fx.t.Fatal("no e-mail was sent")
	}
	found := regexp.MustCompile(`https://\S+/-/account/\?` + key + `=\S+`).FindString(sent[len(sent)-1].Text)
	if found == "" {
		fx.t.Fatalf("no link to %s in:\n%s", key, sent[len(sent)-1].Text)
	}
	return found
}

// token is the token of the last e-mail's link of the accounts (see link).
func (fx *fixture) token(key string) string {
	fx.t.Helper()
	address, err := url.Parse(fx.link(key))
	if err != nil {
		fx.t.Fatal(err)
	}
	return address.Query().Get(key)
}

func cookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name && c.MaxAge >= 0 {
			return c
		}
	}
	return nil
}

func (fx *fixture) principal(host string, session *http.Cookie) []string {
	r := httptest.NewRequest("GET", "https://"+host+"/intern", nil)
	if session != nil {
		r.AddCookie(session)
	}
	if p := fx.service.Authenticate(r); p != nil {
		return append([]string{p.Name}, p.Roles...)
	}
	return nil
}

// An invited visitor chooses a password through the link of the e-mail, is signed in, signs in again with it and
// signs out; the session holds for its own site only.
func TestAnInvitedVisitorSignsIn(t *testing.T) {
	fx := newFixture(t)
	demo := fx.sites["demo.example"]
	admin := httptest.NewRequest("POST", "https://editorial.example/_camus/api/sites/demo/visitors", nil)
	if _, err := fx.service.Invite(admin, "rosa", demo, Invitation{Email: "Ada@Example.org", Roles: []string{"admin"}}); !errors.Is(err, ErrEditorialRole) {
		t.Errorf("an editorial role: %v", err)
	}
	if _, err := fx.service.Invite(admin, "rosa", demo, Invitation{Email: "Ada@Example.org", Name: "Ada", Roles: []string{"member"}}); err != nil {
		t.Fatal(err)
	}
	invitation := fx.outbox.Sent()[0]
	if invitation.To != "ada@example.org" || invitation.Subject != "Ihre Einladung zu Site demo" {
		t.Errorf("the invitation: %+v", invitation)
	}
	welcome := fx.link("welcome")
	if page := fx.do("GET", welcome, nil); page.Code != 200 || !strings.Contains(page.Body.String(), "ada@example.org") ||
		page.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("the page of the invitation: %d %v\n%s", page.Code, page.Header(), page.Body)
	}
	token := fx.token("welcome")
	if w := fx.act("demo.example", "welcome", url.Values{"token": {token}, "password": {"short"}, "repeat": {"short"}}); w.Code != 422 ||
		!strings.Contains(w.Body.String(), "mindestens 10 Zeichen") {
		t.Errorf("a short password: %d\n%s", w.Code, w.Body)
	}
	chosen := fx.act("demo.example", "welcome",
		url.Values{"token": {token}, "password": {"a good password"}, "repeat": {"a good password"}})
	session := cookie(chosen, cookieName)
	if chosen.Code != http.StatusSeeOther || session == nil {
		t.Fatalf("choosing the password: %d %v", chosen.Code, chosen.Header())
	}
	if got := fx.principal("demo.example", session); strings.Join(got, ",") != "Ada,member" {
		t.Errorf("signed in: %v", got)
	}
	if got := fx.principal("blog.example", session); got != nil {
		t.Errorf("the session of demo opens blog: %v", got)
	}
	if again := fx.act("demo.example", "welcome",
		url.Values{"token": {token}, "password": {"another password"}, "repeat": {"another password"}}); again.Code != http.StatusGone {
		t.Errorf("the link a second time: %d", again.Code)
	}

	wrong := fx.act("demo.example", "signin", url.Values{"email": {"ada@example.org"}, "password": {"wrong guess"}})
	unknown := fx.act("demo.example", "signin", url.Values{"email": {"bob@example.org"}, "password": {"wrong guess"}})
	if wrong.Code != 401 || unknown.Code != 401 || !strings.Contains(wrong.Body.String(), "stimmen nicht") {
		t.Errorf("a wrong password %d, an unknown address %d", wrong.Code, unknown.Code)
	}
	signin := fx.act("demo.example", "signin",
		url.Values{"email": {" ADA@example.org"}, "password": {"a good password"}, "next": {"/en/intern"}})
	again := cookie(signin, cookieName)
	if signin.Code != http.StatusSeeOther || signin.Header().Get("Location") != "/en/intern" || again == nil {
		t.Fatalf("signing in: %d %v", signin.Code, signin.Header())
	}
	// the sign-in is an event of the visitor statistics; the wrong ones are not
	if got := strings.Join(*fx.events, ","); got != "demo sign-in /-/account/" {
		t.Errorf("the events: %s", got)
	}
	if w := fx.act("demo.example", "logout", url.Values{}, again); w.Code != http.StatusSeeOther {
		t.Errorf("signing out: %d", w.Code)
	}
	if got := fx.principal("demo.example", session); got != nil {
		t.Errorf("a sign-out ends every session: %v", got)
	}
	fx.addressless("visitor sign-in failed", "visitor signed in")
}

// Somebody who forgot their password gets a link for a new one, to the base_url of the site whatever host the
// request named; the answer is the same for an address without an account.
func TestAForgottenPasswordIsSetAgain(t *testing.T) {
	fx := newFixture(t)
	blog := fx.sites["blog.example"]
	admin := httptest.NewRequest("POST", "https://editorial.example/_camus/api/sites/blog/visitors", nil)
	if _, err := fx.service.Invite(admin, "rosa", blog, Invitation{Email: "ada@example.org"}); err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"ada@example.org", "nobody@example.org"} {
		r := httptest.NewRequest("POST", "https://blog.example/-/account/",
			strings.NewReader(url.Values{"do": {"forgot"}, "email": {email}}.Encode()))
		r.Host = "blog.example"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-Forwarded-Host", "evil.example") // not trusted
		w := httptest.NewRecorder()
		fx.mux.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "a link is on its way") {
			t.Errorf("%s: %d\n%s", email, w.Code, w.Body)
		}
	}
	reset := fx.link("reset")
	if len(fx.outbox.Sent()) != 2 || !strings.HasPrefix(reset, "https://blog.example/") {
		t.Fatalf("%d e-mails, the link %s", len(fx.outbox.Sent()), reset)
	}
	token := fx.token("reset")
	if w := fx.act("blog.example", "welcome", url.Values{"token": {token}, "password": {"a good password"}, "repeat": {"a good password"}}); w.Code != http.StatusGone {
		t.Errorf("the link for a new password as an invitation: %d", w.Code)
	}
	w := fx.act("blog.example", "reset", url.Values{"token": {token}, "password": {"a good password"}, "repeat": {"a good password"}})
	if w.Code != http.StatusSeeOther || cookie(w, cookieName) == nil {
		t.Errorf("a new password: %d", w.Code)
	}
}

// A form posted from another site is refused, and the return address never leads away from the site.
func TestTheFormsStayOnTheSite(t *testing.T) {
	fx := newFixture(t)
	r := httptest.NewRequest("POST", "https://demo.example/-/account/",
		strings.NewReader("email=ada%40example.org&password=x"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	fx.mux.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("a form from another site: %d", w.Code)
	}
	for _, target := range []string{"//evil.example/", "https://evil.example/", "/-/account/logout", "/\\evil"} {
		page := fx.do("GET", "https://demo.example/-/account/?next="+url.QueryEscape(target), nil)
		if strings.Contains(page.Body.String(), "evil") || strings.Contains(page.Body.String(), `value="/_camus`) {
			t.Errorf("the return address %q stays in the page:\n%s", target, page.Body)
		}
	}
	if w := fx.do("GET", "https://unknown.example/-/account/", nil); w.Code != http.StatusNotFound {
		t.Errorf("a host without a site: %d", w.Code)
	}
}

// While the mail server is out of reach, an e-mail a person waits for is not sent, and the answer says so: an
// invitation is not made (the editorial UI shows the error); the sign-ins and the pages go on. Once it answers again,
// the invitation goes out.
func TestAnInvitationWaitsForTheMailServer(t *testing.T) {
	fx := newFixture(t)
	demo := fx.sites["demo.example"]
	admin := httptest.NewRequest("POST", "https://editorial.example/_camus/api/sites/demo/visitors", nil)
	invite := func() error {
		_, err := fx.service.Invite(admin, "rosa", demo, Invitation{
			Email: "ada@example.org", Name: "Ada", Roles: []string{"member"},
		})
		return err
	}
	fx.outbox.Fail(errors.New("dial tcp: connection refused"))
	if err := invite(); !errors.Is(err, ErrMail) {
		t.Errorf("an invitation without the mail server: %v", err)
	}
	if page := fx.do("GET", "https://demo.example/-/account/", nil); page.Code != http.StatusOK {
		t.Errorf("the sign-in without the mail server: %d", page.Code)
	}
	fx.outbox.Fail(nil)
	if err := invite(); err != nil {
		t.Fatal(err)
	}
	if sent := fx.outbox.Sent(); len(sent) != 1 || sent[0].To != "ada@example.org" {
		t.Errorf("sent %+v", sent)
	}
}

// Guesses sent at once, to two servers of the same sites, are counted before their passwords are checked: no more are
// checked than the limit lets fail, and the others are refused at once. Counted after the checks, which wait for their
// turn, every one would pass the look at the locks before the first failed.
func TestGuessesSentAtOnceAreCheckedNoMoreOftenThanTheLimit(t *testing.T) {
	fx := newFixture(t)
	fx.signedIn("ada@example.org", "Ada")
	servers := []*fixture{fx, fx.twin()}
	start, results := make(chan struct{}), make(chan error, 20)
	for i := range 20 {
		go func() {
			<-start
			r := httptest.NewRequest("POST", "https://demo.example"+accountPath, nil)
			_, err := servers[i%2].service.Login(r, fx.sites["demo.example"], "ada@example.org", "wrong guess")
			results <- err
		}()
	}
	close(start)
	wrong, refused := 0, 0
	for range 20 {
		var throttled *auth.ThrottledError
		switch err := <-results; {
		case errors.As(err, &throttled):
			refused++
		case errors.Is(err, ErrInvalidCredentials):
			wrong++
		default:
			t.Errorf("a guess: %v", err)
		}
	}
	if wrong != 5 || refused != 15 {
		t.Errorf("twenty guesses at once: %d checked, %d refused", wrong, refused)
	}
}

// Two servers of the same sites count together: five wrong passwords, some on each, lock the address on both and on a
// third that starts afterwards, until the lock ends. A form to register that one took, the other refuses.
func TestReplicasShareTheLimits(t *testing.T) {
	fx := newFixture(t)
	twin := fx.twin()
	wrong := url.Values{"email": {"ada@example.org"}, "password": {"wrong guess"}}
	for i := range 5 {
		if w := []*fixture{fx, twin}[i%2].act("demo.example", "signin", wrong); w.Code != http.StatusUnauthorized {
			t.Fatalf("failed sign-in %d: %d\n%s", i+1, w.Code, w.Body)
		}
	}
	for name, server := range map[string]*fixture{"the first": fx, "the second": twin, "a third": fx.twin()} {
		if w := server.act("demo.example", "signin", wrong); w.Code != http.StatusTooManyRequests {
			t.Errorf("%s server after five failed sign-ins: %d", name, w.Code)
		}
	}
	fx.pass(15*time.Minute + time.Second)
	if w := twin.act("demo.example", "signin", wrong); w.Code != http.StatusUnauthorized {
		t.Errorf("after the lock: %d", w.Code)
	}

	fx.sites["blog.example"].Registration, fx.sites["blog.example"].Languages = site.RegistrationOpen, []string{"en"}
	form := fx.form("blog.example", "ada@example.org", "")
	if w := fx.register("blog.example", form); w.Code != http.StatusOK {
		t.Fatalf("registering: %d\n%s", w.Code, w.Body)
	}
	form.Set("email", "bot@example.org")
	if w := twin.register("blog.example", form); w.Code != http.StatusOK {
		t.Errorf("the stamp on the other server: %d\n%s", w.Code, w.Body)
	}
	if sent := fx.outbox.Sent(); len(sent) != 1 || sent[0].To != "ada@example.org" {
		t.Errorf("the e-mails: %+v", sent)
	}
}
