// Package visitor gives the visitors of the live sites accounts of their own: a publisher invites them in the
// editorial UI, or they register on the site where it lets them (see register.go); they choose a password through the
// link of an e-mail and sign in on the site, on its account page (forms.go), where they change their account too
// (account.go); a site without one has the forms at /-/account/, among the functions of the live server below the
// prefix of the site (see site.Site.Functions).
// Their roles are those the settings of access name (see package access), never one of the editorial server: a
// visitor may see protected pages, never work on the site. Every site has its own visitors, in a store the
// live servers and the editorial server share (see ObjectStore); the sessions are cookies sealed with a key of that
// store, so every live server knows them.
package visitor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/mailhtml"
	"github.com/camus-cms/camus/internal/site"
)

// Errors of the service, besides those of the store.
var (
	// ErrInvalidCredentials: the address or the password is wrong (the same answer for an address without account).
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrLink: a link of an invitation or for a new password that is not (or no longer) valid.
	ErrLink = errors.New("the link is not valid")
	// ErrEditorialRole: a role of the editorial server, which no visitor gets.
	ErrEditorialRole = errors.New("a role of the editorial server")
	// ErrNoBaseURL: a site without base_url, whose links in an e-mail would lead nowhere.
	ErrNoBaseURL = errors.New("the site has no base_url")
	// ErrMail: the e-mail could not be sent.
	ErrMail = errors.New("the e-mail could not be sent")
)

const (
	cookieName   = "camus_visitor"
	deviceCookie = "camus_visitor_device"
	// Function is where the forms of the accounts are among the functions of the live server, below the prefix of a
	// site (/-/account/, see site.Site.FunctionPath), on every host of a site without an account page (see forms.go).
	Function = "account/"

	inviteTTL = 7 * 24 * time.Hour
	resetTTL  = time.Hour
	// cacheFor is how long a server keeps an account it read for a session: a sign-out or a lock reaches the other
	// servers within this time.
	cacheFor       = 5 * time.Second
	deviceTTL      = 365 * 24 * time.Hour
	deviceAccounts = 5
)

// editorialRoles are the roles of the editorial server; a visitor has none of them (admin would even open every
// protected page, see authz.Principal.Has).
var editorialRoles = []string{"editor", "publisher", "auditor", "admin"}

// Config configures the accounts of the visitors.
type Config struct {
	Store Store
	Key   []byte // seals sessions and links; the same for every server that shares Store (see auth.LoadKey)
	// Shared keeps the counts of the limits on sign-ins and forms, and the stamps of the forms to register that were
	// sent, where every server that shares Store sees them: then the limits hold for all of them together. nil: each
	// server counts in its own memory.
	Shared *auth.SharedAttempts
	// SessionTTL: how long a sign-in lasts (default 7 days).
	SessionTTL     time.Duration
	CookieSecure   string // auto (default) | always | never
	TrustForwarded bool
	Mail           mail.Sender
	Log            *slog.Logger
	Now            func() time.Time
	// Site is the site a request is for; nil: none, and the pages of the accounts are not there.
	Site func(r *http.Request) *site.Site
	// HostLanguage is the language whose hosts a request came on, where the hosts of the languages count (the live
	// server, see hosts.go): "" for the hosts of the site. nil: the folders count on every host (the editorial server).
	HostLanguage func(r *http.Request) string
	// Title is what a site is called in the pages and the e-mails (default: its name), for a request to it or to the
	// editorial server.
	Title func(r *http.Request, s *site.Site) string
	// Subscriptions keeps the subscribers of the overviews (see subscribe.go); nil: none can be subscribed to.
	Subscriptions Subscriptions
	// Entries keeps what visitors send with the form pages (see formpage.go); nil: no form is taken.
	Entries Entries
	// Comments keeps the comments of the visitors below the pages (see comments.go); nil: none is taken.
	Comments Comments
	// Offer is what a site offers its visitors on pages of its own: its overviews that offer a subscription by e-mail,
	// its subscribe pages and its account pages (see page.go).
	Offer func(r *http.Request, s *site.Site) Offer
	// Event is told of a form a visitor sent that was taken, for the visitor statistics (see package analytics): a
	// subscription (site.EventSubscribe), a registration (site.EventRegister), a sign-in (site.EventSignIn), a form
	// page (site.EventForm); r is the request of the form. nil: nobody is told.
	Event func(r *http.Request, s *site.Site, event string)
	// MailFrame is the frame of the e-mails of a site in a language: the template mail.gohtml of its theme and its
	// settings (see letters.go); nil: the built-in frame, without settings.
	MailFrame func(ctx context.Context, s *site.Site, lang string) mailhtml.Frame
	// Providers are the services visitors may sign in through besides their password (visitors.providers, see
	// providers.go); a site offers those its definition names. The live server starts them (StartProviders).
	Providers []authz.ProviderConfig
	// Languages are the language packs of the pages and the e-mails: those of the release the live server serves, or
	// of the working tree on the editorial server (see langpack.For); nil: the built-in ones.
	Languages func() *langpack.Set
}

// Service signs visitors in and out, invites them and sets their passwords. It is an authz.Authenticator.
type Service struct {
	cfg      Config
	sessions *auth.Sessions
	throttle *auth.Throttle

	providers []*provider    // the services visitors may sign in through (see providers.go)
	through   *http.ServeMux // their endpoints, once started

	mu    sync.Mutex
	cache map[string]cached    // site and ID → the account, for cacheFor
	spent map[string]time.Time // the stamps of the forms to register that were sent, until they expire

	background sync.WaitGroup // the e-mails of "forgot the password", sent after the answer

	lists commentLists // the comments of the pages this server read (see CommentList)
}

type cached struct {
	account *Account
	until   time.Time
}

// session is what the cookie of a signed-in visitor holds, and what the link of an invitation, for a new password or
// to sign in holds: the account and its epoch, which the next password ends, and when it was made (At, Unix seconds).
// A cookie says how it signed in too (viaPassword, viaLink, viaPasskey or the name of a service).
type session struct {
	ID    string `json:"i"`
	Epoch int    `json:"e"`
	Via   string `json:"v,omitempty"`
	At    int64  `json:"a,omitempty"`
}

// New starts the service; empty settings get their defaults.
func New(cfg Config) (*Service, error) {
	if cfg.Store == nil || cfg.Mail == nil || cfg.Site == nil {
		return nil, errors.New("visitor: store, mail and site are required")
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = 7 * 24 * time.Hour
	}
	if cfg.CookieSecure == "" {
		cfg.CookieSecure = "auto"
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Title == nil {
		cfg.Title = func(_ *http.Request, s *site.Site) string { return s.Name }
	}
	sessions, err := auth.NewSessions(cfg.Key, cfg.SessionTTL, cfg.CookieSecure, cfg.TrustForwarded, cfg.Now)
	if err != nil {
		return nil, err
	}
	throttle := auth.NewThrottle(cfg.Now)
	if cfg.Shared != nil {
		throttle.Share(cfg.Shared)
	}
	providers, err := newProviders(cfg.Providers)
	if err != nil {
		return nil, err
	}
	return &Service{
		cfg: cfg, sessions: sessions, throttle: throttle, providers: providers, cache: map[string]cached{},
		spent: map[string]time.Time{},
	}, nil
}

// Wait waits for the e-mails still being sent.
func (s *Service) Wait() { s.background.Wait() }

// account reads an account, from the cache while it is fresh.
func (s *Service) account(ctx context.Context, siteName, id string) (*Account, error) {
	key := siteName + "|" + id
	now := s.cfg.Now()
	s.mu.Lock()
	hit, ok := s.cache[key]
	s.mu.Unlock()
	if ok && now.Before(hit.until) {
		return hit.account, nil
	}
	account, err := s.cfg.Store.Get(ctx, siteName, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if len(s.cache) > 10000 {
		clear(s.cache)
	}
	s.cache[key] = cached{account: account, until: now.Add(cacheFor)}
	s.mu.Unlock()
	return account, nil
}

// forget drops an account from the cache after this server changed it.
func (s *Service) forget(siteName, id string) {
	s.mu.Lock()
	delete(s.cache, siteName+"|"+id)
	s.mu.Unlock()
}

// Authenticate evaluates the session cookie of the site of the request: a cookie of another site never opens. Roles
// come from the account, so a change takes effect within cacheFor.
func (s *Service) Authenticate(r *http.Request) *authz.Principal {
	st := s.cfg.Site(r)
	if st == nil {
		return nil
	}
	claims, ok := s.session(r, st)
	if !ok {
		return nil
	}
	account, err := s.account(r.Context(), st.Name, claims.ID)
	if err != nil || !account.opens(claims.Epoch) {
		return nil
	}
	name := account.Name
	if name == "" {
		name = account.Email
	}
	return &authz.Principal{
		User:   "visitor:" + account.ID,
		Name:   name,
		Roles:  visitorRoles(account.Roles),
		Source: "visitor",
		Via:    cmp.Or(claims.Via, viaPassword),
	}
}

// session is what the session cookie of r holds for the site (false: none, or none of the site).
func (s *Service) session(r *http.Request, st *site.Site) (session, bool) {
	var claims session
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return claims, false
	}
	return claims, s.sessions.OpenValue("visitor:"+st.Name, cookie.Value, &claims)
}

// visitorRoles are the roles of an account without those of the editorial server, should a file edited by hand name
// one.
func visitorRoles(roles []string) []string {
	return slices.DeleteFunc(slices.Clone(roles), func(role string) bool {
		return slices.Contains(editorialRoles, role)
	})
}

// checkRoles refuses roles a visitor may not have, or that the settings of access cannot name.
func checkRoles(roles []string) error {
	for _, role := range roles {
		switch {
		case slices.Contains(editorialRoles, role):
			return fmt.Errorf("%w: %s", ErrEditorialRole, role)
		case role == "" || role == "public" || role == "authenticated" || strings.ContainsAny(role, ", \t\n*"):
			return fmt.Errorf("%w: role %q", ErrInvalid, role)
		}
	}
	return nil
}

// Login checks address and password, as the editorial login does (see auth.Service.Login): the same answer, taking
// equally long, for an unknown address, a locked account, one without a password yet and a wrong password; limits per
// address and per account, which spare the browsers the account signed in in before. Only who knows the password
// learns that an account waits for approval (ErrPending).
func (s *Service) Login(r *http.Request, st *site.Site, email, password string) (*Account, error) {
	email, ip := NormalizeEmail(email), auth.ClientIP(r, s.cfg.TrustForwarded)
	ctx, key := r.Context(), st.Name+"|"+email
	known := slices.Contains(s.devices(r, st), email)
	// counted before the password is checked, which waits for its turn (see auth.Throttle)
	attempt, wait, limit := s.throttle.Try(ctx, key, ip, !known)
	if attempt == nil {
		s.cfg.Log.WarnContext(ctx, "visitor sign-in throttled", "site", st.Name, "limit", limit)
		countLogin(ctx, st.Name, loginThrottled)
		return nil, &auth.ThrottledError{RetryAfter: wait}
	}
	fail := func(why string, account *Account) (*Account, error) {
		attempt.Failed(ctx)
		id := ""
		if account != nil {
			id = account.ID
		}
		s.cfg.Log.WarnContext(ctx, "visitor sign-in failed", "site", st.Name, "account", id, "reason", why)
		countLogin(ctx, st.Name, loginFailed)
		return nil, ErrInvalidCredentials
	}
	if len(password) > auth.MaxPasswordLen {
		return fail("password too long", nil)
	}
	account, err := s.cfg.Store.ByEmail(ctx, st.Name, email)
	switch {
	case errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalid):
		auth.Burn(password)
		return fail("unknown address", nil)
	case err != nil:
		attempt.Withdraw(ctx)
		return nil, err
	case account.Disabled:
		auth.Burn(password)
		return fail("account disabled", account)
	case account.PasswordHash == "":
		auth.Burn(password)
		return fail("no password (the invitation was not taken up, or it signs in otherwise)", account)
	case !auth.VerifyPassword(account.PasswordHash, password):
		return fail("wrong password", account)
	}
	attempt.Succeeded(ctx)
	if account.Pending {
		countLogin(ctx, st.Name, loginPending)
		return nil, ErrPending
	}
	updated, err := s.cfg.Store.Update(ctx, st.Name, account.ID, func(a *Account) error {
		a.LastLogin = s.cfg.Now().UTC()
		if auth.NeedsRehash(a.PasswordHash) {
			if hash, err := auth.HashPassword(password); err == nil {
				a.PasswordHash = hash
			}
		}
		return nil
	})
	if err != nil { // the sign-in succeeds anyway; only the time is missing
		s.cfg.Log.ErrorContext(ctx, "could not record the sign-in of a visitor", "site", st.Name, "err", err)
		updated = account
	}
	s.cfg.Log.InfoContext(ctx, "visitor signed in", "site", st.Name, "account", account.ID)
	countLogin(ctx, st.Name, loginSuccess)
	s.event(r, st, site.EventSignIn)
	return updated, nil
}

// Issue signs the account in with its password: the session cookie, and the browser marked as one it signed in in,
// for the address of r, where it signs in again (the account page, or the page of the server, see Function).
func (s *Service) Issue(w http.ResponseWriter, r *http.Request, st *site.Site, account *Account) {
	if !s.issueSession(w, r, st, account, viaPassword) {
		return
	}
	names := []string{account.Email}
	for _, known := range s.devices(r, st) {
		if known != account.Email && len(names) < deviceAccounts {
			names = append(names, known)
		}
	}
	if device, err := s.sessions.SealValue("visitor-device:"+st.Name, names, deviceTTL); err == nil {
		http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
			Name: deviceCookie, Value: device, Path: (&url.URL{Path: site.PublicPath(r)}).EscapedPath(),
			MaxAge:  int(deviceTTL.Seconds()),
			Expires: s.cfg.Now().Add(deviceTTL), HttpOnly: true, SameSite: http.SameSiteStrictMode,
			Secure: s.sessions.Secure(r),
		})
	}
}

// issueSession sets the session cookie of the account, signed in via the password or a service.
func (s *Service) issueSession(w http.ResponseWriter, r *http.Request, st *site.Site, account *Account, via string,
) bool {
	now := s.cfg.Now()
	sealed, err := s.sessions.SealValue("visitor:"+st.Name,
		session{ID: account.ID, Epoch: account.Epoch, Via: via, At: now.Unix()}, s.cfg.SessionTTL)
	if err != nil {
		return false
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name: cookieName, Value: sealed, Path: "/", MaxAge: int(s.cfg.SessionTTL.Seconds()),
		Expires: now.Add(s.cfg.SessionTTL), HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: s.sessions.Secure(r),
	})
	return true
}

// devices are the addresses that signed in in the browser of r on the site (see auth.Throttle).
func (s *Service) devices(r *http.Request, st *site.Site) []string {
	c, err := r.Cookie(deviceCookie)
	if err != nil {
		return nil
	}
	var names []string
	if !s.sessions.OpenValue("visitor-device:"+st.Name, c.Value, &names) {
		return nil
	}
	return names
}

// Logout ends every session of the account (its epoch rises) and the cookie of the browser.
func (s *Service) Logout(w http.ResponseWriter, r *http.Request) {
	st := s.cfg.Site(r)
	if st != nil {
		if principal := s.Authenticate(r); principal != nil {
			id := strings.TrimPrefix(principal.User, "visitor:")
			if _, err := s.cfg.Store.Update(r.Context(), st.Name, id, func(a *Account) error {
				a.Epoch++
				return nil
			}); err != nil {
				s.cfg.Log.ErrorContext(r.Context(), "visitor sign-out could not end the sessions", "err", err)
			}
			s.forget(st.Name, id)
		}
	}
	s.clearCookie(w, r)
}

// ---- Links by e-mail ---------------------------------------------------------------------------------------

// The purposes of the links: what was sealed for one cannot be used for the other.
const (
	purposeInvite = "visitor-invite:"
	purposeReset  = "visitor-reset:"
	purposeSignIn = "visitor-signin:" // a link that signs in (see links.go)
)

// sendLink sends an account the link of an invitation, for a new password or to sign in, in the language lang, to the
// public address of the site (never to the host of a request, which anybody can set): to its account page (see
// Service.accountLink), with the key of the link appended, and next, the page a link to sign in leads to ("": the
// account). The link holds the moment it was made (session.At).
func (s *Service) sendLink(ctx context.Context, st *site.Site, title string, account *Account,
	purpose, lang, page, next string,
) error {
	if st.BaseURL == "" {
		return ErrNoBaseURL
	}
	kind, key, ttl, counted := "invite", doWelcome, inviteTTL, mailInvitation
	switch purpose {
	case purposeReset:
		kind, key, ttl, counted = "reset", doReset, resetTTL, mailPassword
	case purposeSignIn:
		kind, key, ttl, counted = "signin", doEnter, linkTTL, mailSignIn
	}
	claims := session{ID: account.ID, Epoch: account.Epoch, At: s.cfg.Now().Unix()}
	token, err := s.sessions.SealValue(purpose+st.Name, claims, ttl)
	if err != nil {
		return err
	}
	link := page + "?" + key + "=" + url.QueryEscape(token)
	if next != "" {
		link += "&" + url.Values{"next": {next}}.Encode()
	}
	return s.send(ctx, st, letter{
		lang: lang, title: title, links: mailhtml.Links{link: s.text(lang, "mail."+kind+".button")},
	}, mail.Message{
		Kind:    counted,
		To:      account.Email,
		Subject: s.text(lang, "mail."+kind+".subj", "title", title),
		Text: s.text(lang, "mail."+kind+".text", "title", title, "link", link, "email", account.Email,
			"name", greeting(account.Name)),
	})
}

// Redeem sets the password of the account a link names and signs it in: the link of an invitation (purposeInvite) or
// for a new password (purposeReset). The new epoch ends the link, and every session before.
func (s *Service) Redeem(ctx context.Context, st *site.Site, purpose, token, password string) (*Account, error) {
	account, err := s.Link(ctx, st, purpose, token)
	if err != nil {
		return nil, err
	}
	if err := auth.CheckPassword(account.Email, password); err != nil {
		return nil, err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return nil, err
	}
	updated, err := s.cfg.Store.Update(ctx, st.Name, account.ID, func(a *Account) error {
		if a.Epoch != account.Epoch || a.Disabled { // used up meanwhile
			return ErrLink
		}
		a.PasswordHash, a.Epoch, a.LastLogin = hash, a.Epoch+1, s.cfg.Now().UTC()
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.forget(st.Name, account.ID)
	s.cfg.Log.InfoContext(ctx, "visitor chose a password", "site", st.Name, "account", account.ID,
		"via", strings.TrimSuffix(purpose, ":"))
	return updated, nil
}

// Link is the account a link names while the link is valid.
func (s *Service) Link(ctx context.Context, st *site.Site, purpose, token string) (*Account, error) {
	account, _, err := s.linked(ctx, st, purpose, token)
	return account, err
}

// linked is the account a link names while the link is valid, with what the link holds.
func (s *Service) linked(ctx context.Context, st *site.Site, purpose, token string) (*Account, session, error) {
	var claims session
	if !s.sessions.OpenValue(purpose+st.Name, token, &claims) {
		return nil, claims, ErrLink
	}
	account, err := s.cfg.Store.Get(ctx, st.Name, claims.ID)
	if errors.Is(err, ErrNotFound) {
		return nil, claims, ErrLink
	}
	if err != nil {
		return nil, claims, err
	}
	if account.Epoch != claims.Epoch || account.Disabled {
		return nil, claims, ErrLink
	}
	return account, claims, nil
}

// Forgot sends the account of the address a link for a new password (see askLink). An account whose invitation was
// not taken up gets the link as well (it chooses its first password with it).
func (s *Service) Forgot(r *http.Request, st *site.Site, email string) error {
	return s.askLink(r, st, email, purposeReset, "")
}

// askLink sends the account of the address the link of purpose (purposeReset, purposeSignIn: leading to next), after
// the answer and only if there is such an account: the answer is the same either way. Limits per address of the
// request and per account keep anybody from flooding a mailbox.
func (s *Service) askLink(r *http.Request, st *site.Site, email, purpose, next string) error {
	form, asked := formForgot, "visitor asked for a new password"
	if purpose == purposeSignIn {
		form, asked = formLink, "visitor asked for a link to sign in"
	}
	email, ip := NormalizeEmail(email), auth.ClientIP(r, s.cfg.TrustForwarded)
	if wait, ok := s.throttle.Check(r.Context(), form+"|"+st.Name, ip); !ok {
		countForm(r.Context(), st.Name, form, formThrottled)
		return &auth.ThrottledError{RetryAfter: wait}
	}
	s.throttle.Fail(r.Context(), form+"|"+st.Name, ip) // every request counts
	key := form + "|" + st.Name + "|" + email
	if _, ok := s.throttle.CheckAccount(r.Context(), key); !ok {
		s.limited(r.Context(), st.Name, form)
		return nil
	}
	s.throttle.FailAccount(r.Context(), key)
	countForm(r.Context(), st.Name, form, formAccepted)
	ctx, title, page := context.WithoutCancel(r.Context()), s.cfg.Title(r, st), s.accountLink(r, st, "", "")
	lang := s.hostsLanguage(r, st)
	s.background.Go(func() {
		account, err := s.cfg.Store.ByEmail(ctx, st.Name, email)
		if err != nil || account.Disabled {
			return
		}
		if err := s.sendLink(ctx, st, title, account, purpose, lang, page, next); err != nil {
			s.cfg.Log.ErrorContext(ctx, "the link of a form was not sent", "site", st.Name, "form", form,
				"account", account.ID, "err", err)
			return
		}
		s.cfg.Log.InfoContext(ctx, asked, "site", st.Name, "account", account.ID)
	})
	return nil
}

// ---- Management (editorial UI) -------------------------------------------------------------------------------

// Accounts lists the visitors of a site.
func (s *Service) Accounts(ctx context.Context, st *site.Site) ([]*Account, error) {
	return s.cfg.Store.List(ctx, st.Name)
}

// Invitation describes whom an administrator invites.
type Invitation struct {
	Email, Name string
	Roles       []string
}

// Invite makes an account without a password and sends the invitation; if it cannot be sent, the account goes again,
// so that the invitation can simply be made once more.
func (s *Service) Invite(r *http.Request, actor string, st *site.Site, in Invitation) (*Account, error) {
	ctx := r.Context()
	if st.BaseURL == "" {
		return nil, ErrNoBaseURL
	}
	if err := checkRoles(in.Roles); err != nil {
		return nil, err
	}
	account, err := s.cfg.Store.Create(ctx, st.Name, Account{
		Email: in.Email, Name: cleanName(in.Name), Roles: slices.Clone(in.Roles), InvitedBy: actor,
	})
	if err != nil {
		return nil, err
	}
	title, lang, page := s.cfg.Title(r, st), s.hostsLanguage(r, st), s.accountLink(r, st, "", "")
	if err := s.sendLink(ctx, st, title, account, purposeInvite, lang, page, ""); err != nil {
		if delErr := s.cfg.Store.Delete(ctx, st.Name, account.ID); delErr != nil {
			s.cfg.Log.ErrorContext(ctx, "an invitation that was not sent left its account", "err", delErr)
		}
		return nil, err
	}
	s.cfg.Log.InfoContext(ctx, "visitor invited", "site", st.Name, "account", account.ID, "by", actor,
		"roles", account.Roles)
	return account, nil
}

// Reinvite sends a new invitation to an account that has not taken up its invitation; the old link ends.
func (s *Service) Reinvite(r *http.Request, actor string, st *site.Site, id string) (*Account, error) {
	ctx := r.Context()
	account, err := s.cfg.Store.Update(ctx, st.Name, id, func(a *Account) error {
		if a.SignsIn() {
			return fmt.Errorf("%w: the invitation was taken up", ErrInvalid)
		}
		a.Epoch++
		return nil
	})
	if err != nil {
		return nil, err
	}
	title, lang, page := s.cfg.Title(r, st), s.hostsLanguage(r, st), s.accountLink(r, st, "", "")
	if err := s.sendLink(ctx, st, title, account, purposeInvite, lang, page, ""); err != nil {
		return nil, err
	}
	s.cfg.Log.InfoContext(ctx, "visitor invited again", "site", st.Name, "account", id, "by", actor)
	return account, nil
}

// Change holds what an administrator changes in an account; nil fields stay as they are.
type Change struct {
	Name     *string
	Roles    *[]string
	Disabled *bool
}

// Update changes name, roles or lock of an account; a lock ends its sessions.
func (s *Service) Update(ctx context.Context, actor string, st *site.Site, id string, change Change) (*Account, error) {
	if change.Roles != nil {
		if err := checkRoles(*change.Roles); err != nil {
			return nil, err
		}
	}
	account, err := s.cfg.Store.Update(ctx, st.Name, id, func(stored *Account) error {
		if change.Name != nil {
			stored.Name = cleanName(*change.Name)
		}
		if change.Roles != nil {
			stored.Roles = slices.Clone(*change.Roles)
		}
		if change.Disabled != nil && *change.Disabled != stored.Disabled {
			stored.Disabled = *change.Disabled
			if stored.Disabled {
				stored.Epoch++
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.forget(st.Name, id)
	s.cfg.Log.InfoContext(ctx, "visitor changed", "site", st.Name, "account", id, "by", actor,
		"roles", account.Roles, "disabled", account.Disabled)
	return account, nil
}

// Delete deletes an account; nothing of it stays.
func (s *Service) Delete(ctx context.Context, actor string, st *site.Site, id string) error {
	if err := s.cfg.Store.Delete(ctx, st.Name, id); err != nil {
		return err
	}
	s.forget(st.Name, id)
	s.dropAccountComments(ctx, st, id)
	s.cfg.Log.InfoContext(ctx, "visitor deleted", "site", st.Name, "account", id, "by", actor)
	return nil
}

// A publisher helps a visitor in: takes away a passkey whose device is lost, or the person at a service connected by
// mistake (another account at Microsoft, say). Every session of the account ends, and every link sent to it (its epoch
// rises): whoever signed in that way signs in no more. The last way may go as well, unlike on the account page: the
// account then counts as invited again, and a new invitation (Reinvite) lets the visitor choose how to sign in; a link
// by e-mail from the form to sign in signs it in all the same.

// ErrNoWay says that the account does not sign in that way (any more).
var ErrNoWay = errors.New("the account does not sign in that way")

// TakePasskey takes the passkey of the ID away from the account.
func (s *Service) TakePasskey(ctx context.Context, actor string, st *site.Site, id, passkey string) (*Account, error) {
	return s.takeWay(ctx, actor, st, id, viaPasskey, func(stored *Account) bool {
		before := len(stored.Passkeys)
		stored.Passkeys = slices.DeleteFunc(stored.Passkeys, func(key auth.Passkey) bool { return key.ID == passkey })
		return len(stored.Passkeys) < before
	})
}

// TakeService ends signing in through the service of the name (visitors.providers).
func (s *Service) TakeService(ctx context.Context, actor string, st *site.Site, id, provider string) (*Account, error) {
	return s.takeWay(ctx, actor, st, id, provider, func(stored *Account) bool {
		before := len(stored.Identities)
		stored.Identities = slices.DeleteFunc(stored.Identities, func(identity Identity) bool {
			return identity.Provider == provider
		})
		return len(stored.Identities) < before
	})
}

// takeWay takes a way to sign in (via) away from the account, which take does (false: the account has none such).
func (s *Service) takeWay(ctx context.Context, actor string, st *site.Site, id, via string, take func(*Account) bool) (
	*Account, error,
) {
	account, err := s.cfg.Store.Update(ctx, st.Name, id, func(stored *Account) error {
		if !take(stored) {
			return ErrNoWay
		}
		stored.Epoch++
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.forget(st.Name, id)
	s.cfg.Log.InfoContext(ctx, "a publisher took a way to sign in away from a visitor", "site", st.Name,
		"account", id, "via", via, "by", actor, "signs_in", account.SignsIn())
	return account, nil
}
