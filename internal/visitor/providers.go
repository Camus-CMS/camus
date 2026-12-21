package visitor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/site"
)

// Visitors sign in through a service, such as Google, besides their password: through the services of the
// configuration (visitors.providers, written as those of authz.providers, see package oidc) that the definition of a
// site names (sign_in). Their endpoints lie at AuthFunction<name>/ among the functions of the live server, below the
// prefix of the site (/-/account/auth/<name>/), on every host of such a site: start sends the browser to the service,
// callback takes it back. The service has to know the callback of every host (its redirect URIs):
// https://<host>/-/account/auth/<name>/callback.
//
// The person the service signed in comes to an account of the site:
//   - the one that signs in as them (Account.Identities);
//   - else the one of their address, where the service confirms it (email_verified): it signs in as them from now on,
//     and an invitation not yet taken up is taken up so;
//   - else a new one without roles, where the site lets visitors register: signed in at once (registration open), or
//     waiting for a publisher (approval); a site of invitations only makes none.
//
// An address the service does not confirm is confirmed by a link to it, in the browser that signed in; an account
// connects a service on its page whatever address the service gives, or none (see through.go).
//
// The address only ever makes the link: afterwards the ID the service gives the person counts, so a changed or
// reassigned address takes over no account. Roles and groups never come from the service.
//
// An account that signs in through a service alone has no password: changing its address, removing a service and
// deleting it ask instead for a sign-in at the service within the last minutes (freshFor). It gets a password through
// the link of "Forgot your password?", as every account does.

// AuthFunction is where the endpoints of the services visitors sign in through lie among the functions of the live
// server, each below AuthFunction<name>/.
const AuthFunction = Function + "auth/"

// freshFor is how long after a sign-in with a link, through a service or with a passkey an account without password
// changes what asks for the password otherwise.
const freshFor = 10 * time.Minute

// viaPassword is how a session signed in with the password (see session.Via).
const viaPassword = "password"

// What a sign-in through a service ends in when it signs nobody in, besides the reasons of package auth (see
// refusals).
const (
	reasonUnconfirmed = "unconfirmed" // the service gave no address, or one that cannot be confirmed by e-mail here
	reasonLinked      = "linked"      // the account of the address signs in as another person at the service
	reasonTaken       = "taken"       // the person at the service signs in to another account (see Connect)
	reasonPending     = "pending"     // the account waits for approval
	reasonSent        = "sent"        // the address goes to be confirmed by a link (see through.go)
)

// refusals are the reasons the form to sign in explains.
var refusals = []string{
	auth.ReasonNotInvited, auth.ReasonNotAllowed, auth.ReasonLocked, auth.ReasonCancelled, auth.ReasonFailed,
	auth.ReasonSecondFactor, reasonUnconfirmed, reasonLinked, reasonTaken, reasonPending, reasonSent,
}

// Errors of signing in through a service.
var (
	// ErrReconfirm: an account without password changes this only shortly after a sign-in through a service.
	ErrReconfirm = errors.New("sign in through the service again first")
	// ErrLastWay: the service or the passkey is the only way the account signs in.
	ErrLastWay      = errors.New("the only way the account signs in")
	errNoAccount    = errors.New("no account for this person")
	errUnconfirmed  = errors.New("the service gave no address")
	errUnverified   = errors.New("the service did not confirm the address")
	errUnknownEntry = errors.New("unknown service")
)

// provider is a service visitors sign in through: what the pages show of it, and the provider of package auth that
// does it (nil until StartProviders, and on the editorial server, which only shows the services).
type provider struct {
	info  auth.ProviderInfo
	cfg   authz.ProviderConfig
	built auth.Provider
}

// newProviders reads the services of the configuration, without building them (see StartProviders): a name once,
// a known type, neither groups (visitors are in none) nor accounts (the registration of each site says who gets one).
func newProviders(cfgs []authz.ProviderConfig) ([]*provider, error) {
	var out []*provider
	for i, cfg := range cfgs {
		where := fmt.Sprintf("visitors.providers[%d]", i)
		if cfg.Name != "" {
			where += " (" + cfg.Name + ")"
		}
		var entry map[string]any
		if err := cfg.Decode(&entry); err != nil {
			return nil, fmt.Errorf("%s: %w", where, err)
		}
		switch {
		case slices.ContainsFunc(out, func(p *provider) bool { return p.info.Name == cfg.Name }):
			return nil, fmt.Errorf("%s: the name %q is taken by another service", where, cfg.Name)
		case !slices.Contains(auth.ProviderTypes(), cfg.Type):
			return nil, fmt.Errorf("%s: unknown type %q (known: %s)", where, cfg.Type,
				strings.Join(auth.ProviderTypes(), ", "))
		case entry["groups"] != nil:
			return nil, fmt.Errorf("%s: groups: visitors are in no groups; a publisher gives them roles", where)
		case entry["accounts"] != nil:
			return nil, fmt.Errorf("%s: accounts: who gets an account, the registration of each site says", where)
		}
		title, _ := entry["title"].(string)
		if title = strings.TrimSpace(title); title == "" {
			title = cfg.Name
			if cfg.Type == "google" {
				title = "Google"
			}
		}
		info := auth.ProviderInfo{Name: cfg.Name, Kind: auth.KindRedirect, Title: title}
		out = append(out, &provider{info: info, cfg: cfg})
	}
	return out, nil
}

// StartProviders builds the services visitors sign in through (the live server): their endpoints come with Register.
// It does not reach the services; a setting a service does not take fails it.
func (s *Service) StartProviders() error {
	mux := http.NewServeMux()
	for i, service := range s.providers {
		built, err := auth.NewProvider(service.cfg, host{s})
		if err != nil {
			return fmt.Errorf("visitors.providers[%d] (%s): %w", i, service.cfg.Name, err)
		}
		info := built.Info()
		if !strings.HasPrefix(info.Start, "/"+AuthFunction+info.Name+"/") {
			return fmt.Errorf("visitors.providers[%d] (%s): type %s signs no visitors in", i, service.cfg.Name,
				service.cfg.Type)
		}
		built.Register(mux)
		service.built, service.info.Title, service.info.Start = built, info.Title, info.Start
	}
	s.through = mux
	return nil
}

// Providers are the services visitors may sign in through, in the order of the configuration.
func (s *Service) Providers() []auth.ProviderInfo {
	out := make([]auth.ProviderInfo, len(s.providers))
	for i, p := range s.providers {
		out[i] = p.info
	}
	return out
}

// ProviderTitle is what visitors know the service of that name by (its name, where it is none of the configuration).
func (s *Service) ProviderTitle(name string) string {
	for _, p := range s.providers {
		if p.info.Name == name {
			return p.info.Title
		}
	}
	return name
}

// servicesOf are the services the site offers its visitors, in the order of the configuration.
func (s *Service) servicesOf(st *site.Site) []*provider {
	var out []*provider
	for _, p := range s.providers {
		if slices.Contains(st.SignIn, p.info.Name) {
			out = append(out, p)
		}
	}
	return out
}

// throughService takes a request to the endpoints of a service the site offers (see StartProviders).
func (s *Service) throughService(w http.ResponseWriter, r *http.Request, st *site.Site) {
	name, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"+AuthFunction), "/")
	offered := slices.ContainsFunc(s.servicesOf(st), func(p *provider) bool {
		return p.info.Name == name && p.built != nil
	})
	if !offered || s.through == nil {
		http.NotFound(w, r)
		return
	}
	s.through.ServeHTTP(w, r)
}

// host is what the services get of Camus (see auth.Host): their sign-ins end in the accounts of the visitors of the
// site of the request.
type host struct{ s *Service }

func (h host) Complete(w http.ResponseWriter, r *http.Request, person auth.Person, _ bool, next string) {
	h.s.complete(w, r, person, next)
}

func (h host) Refuse(w http.ResponseWriter, r *http.Request, provider, reason, next string) {
	if st := h.s.cfg.Site(r); st != nil && reason != auth.ReasonCancelled {
		countLogin(r.Context(), st.Name, loginFailed)
	}
	h.s.refuse(w, r, provider, reason, next)
}

func (h host) SealValue(purpose string, value any, ttl time.Duration) (string, error) {
	return h.s.sessions.SealValue("visitor-"+purpose, value, ttl)
}

func (h host) OpenValue(purpose, sealed string, value any) bool {
	return h.s.sessions.OpenValue("visitor-"+purpose, sealed, value)
}

func (h host) Secure(r *http.Request) bool   { return h.s.sessions.Secure(r) }
func (h host) Origin(r *http.Request) string { return auth.Origin(r, h.s.cfg.TrustForwarded) }
func (h host) Logger() *slog.Logger          { return h.s.cfg.Log }
func (h host) Prefix() string                { return "/" + AuthFunction }

// PublicPrefix is where the browser reaches the endpoints: below the prefix of the functions of the site of r.
func (h host) PublicPrefix(r *http.Request) string { return h.s.cfg.Site(r).FunctionPath(AuthFunction) }

// complete ends a sign-in through a service: it finds the account of the person (see the top of the file), signs it
// in and sends the browser on to next, or to the account; or back to the form to sign in, which says why not.
func (s *Service) complete(w http.ResponseWriter, r *http.Request, person auth.Person, next string) {
	st := s.cfg.Site(r)
	if st == nil || st.Disabled {
		http.NotFound(w, r)
		return
	}
	s.redirect(w, r, st, s.finish(w, r, st, person, next))
}

// finish signs in the person a service signed in (see complete), and is where the browser goes on to: next, the
// account, or the form to sign in with why not. A person whose address the service does not confirm gets a link to it
// (see through.go); an account that connects the service gets the person (see Connect).
func (s *Service) finish(w http.ResponseWriter, r *http.Request, st *site.Site, person auth.Person, next string,
) string {
	if target, ok := s.connected(w, r, st, person, next); ok {
		return target
	}
	ctx := r.Context()
	account, err := s.accountOf(r, st, person)
	reason := ""
	switch {
	case errors.Is(err, errNoAccount):
		reason = auth.ReasonNotInvited
	case errors.Is(err, errUnverified):
		return s.sendThrough(w, r, st, person, next)
	case errors.Is(err, errUnconfirmed):
		reason = reasonUnconfirmed
	case errors.Is(err, ErrLinked):
		reason = reasonLinked
	case err != nil:
		s.cfg.Log.ErrorContext(ctx, "visitor sign-in through a service failed", "site", st.Name,
			"via", person.Provider, "err", err)
		reason = auth.ReasonFailed
	case account.Disabled:
		reason = auth.ReasonLocked
	case account.Pending:
		reason = reasonPending
	}
	if reason != "" {
		s.cfg.Log.WarnContext(ctx, "visitor sign-in through a service refused", "site", st.Name,
			"via", person.Provider, "reason", reason)
		result := loginFailed
		if reason == reasonPending {
			result = loginPending
		}
		countLogin(ctx, st.Name, result)
		return s.refusal(r, st, person.Provider, reason, next)
	}
	updated, err := s.cfg.Store.Update(ctx, st.Name, account.ID, func(a *Account) error {
		a.LastLogin = s.cfg.Now().UTC()
		return nil
	})
	if err != nil { // the sign-in succeeds anyway; only the time is missing
		s.cfg.Log.ErrorContext(ctx, "could not record the sign-in of a visitor", "site", st.Name, "err", err)
		updated = account
	}
	s.forget(st.Name, account.ID)
	s.issueSession(w, r, st, updated, person.Provider)
	s.cfg.Log.InfoContext(ctx, "visitor signed in", "site", st.Name, "account", account.ID, "via", person.Provider)
	countLogin(ctx, st.Name, loginSuccess)
	page := s.accountPage(r, st, s.languageOf(r, st, next))
	at := r.Clone(ctx) // counted at the account page, where the visitor signs in with the password too
	at.URL.Path = page
	s.event(at, st, site.EventSignIn)
	if onward(st, next) {
		return next
	}
	return page
}

// accountOf is the account of the person a service signed in (see the top of the file). errNoAccount: there is none,
// and the site makes none; errUnverified: the service did not confirm the address that would find or make one, and
// errUnconfirmed: it gave none; ErrLinked: the account of the address signs in as another person at the service.
func (s *Service) accountOf(r *http.Request, st *site.Site, person auth.Person) (*Account, error) {
	ctx := r.Context()
	if person.Provider == "" || person.Subject == "" {
		return nil, errUnknownEntry
	}
	account, err := s.cfg.Store.ByIdentity(ctx, st.Name, person.Provider, person.Subject)
	if !errors.Is(err, ErrNotFound) {
		return account, err
	}
	email := NormalizeEmail(person.Email)
	switch {
	case !validEmail(email):
		return nil, errUnconfirmed
	case !person.EmailVerified:
		return nil, errUnverified
	}
	identity := Identity{Provider: person.Provider, Subject: person.Subject, Since: s.cfg.Now().UTC()}
	for range 2 {
		account, err = s.cfg.Store.ByEmail(ctx, st.Name, email)
		switch {
		case err == nil:
			return s.link(ctx, st, account, identity, person.Name)
		case !errors.Is(err, ErrNotFound):
			return nil, err
		case st.Registration == "":
			return nil, errNoAccount
		}
		pending := st.Registration == site.RegistrationApproval
		created, err := s.cfg.Store.Create(ctx, st.Name, Account{
			Email: email, Name: cleanName(person.Name), Pending: pending, Identities: []Identity{identity},
		})
		if errors.Is(err, ErrExists) { // the address got an account meanwhile: it is linked to the person
			continue
		}
		if err != nil {
			return nil, err
		}
		s.cfg.Log.InfoContext(ctx, "visitor registered through a service", "site", st.Name, "account", created.ID,
			"via", person.Provider, "pending", pending)
		s.notify(r, st, created)
		return created, nil
	}
	return nil, ErrExists
}

// link lets the account of the address sign in as the person at the service from now on; an account without a name
// takes the one of the service. A locked account stays as it is.
func (s *Service) link(ctx context.Context, st *site.Site, account *Account, identity Identity, name string) (
	*Account, error,
) {
	if account.Disabled {
		return account, nil
	}
	updated, err := s.cfg.Store.Update(ctx, st.Name, account.ID, func(stored *Account) error {
		if _, ok := stored.Identity(identity.Provider); ok {
			return ErrLinked
		}
		stored.Identities = append(stored.Identities, identity)
		if stored.Name == "" {
			stored.Name = cleanName(name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.forget(st.Name, account.ID)
	s.cfg.Log.InfoContext(ctx, "visitor signs in through a service", "site", st.Name, "account", account.ID,
		"via", identity.Provider)
	return updated, nil
}

// refuse sends the browser back to the form to sign in of the site, which says why the service did not sign it in.
func (s *Service) refuse(w http.ResponseWriter, r *http.Request, provider, reason, next string) {
	st := s.cfg.Site(r)
	if st == nil {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, s.refusal(r, st, provider, reason, next), http.StatusSeeOther) //nolint:gosec // G710: the page
}

// refusal is the address of the form to sign in of the site saying why the service did not sign the browser in.
func (s *Service) refusal(r *http.Request, st *site.Site, provider, reason, next string) string {
	query := url.Values{"refused": {reason}, "via": {provider}}
	if onward(st, next) {
		query.Set("next", next)
	}
	return s.accountPage(r, st, s.languageOf(r, st, next)) + "?" + query.Encode()
}

// accountPage is the address of the account page of the site in the language for the request (see accountFor), else
// of the page of the server.
func (s *Service) accountPage(r *http.Request, st *site.Site, lang string) string {
	if page, ok := s.accountFor(r, st, lang); ok {
		return (&url.URL{Path: s.address(r, st, page.Path)}).EscapedPath()
	}
	return st.FunctionPath(Function)
}

// fresh says whether the session of r signed in with a link, through a service or with a passkey within freshFor.
func (s *Service) fresh(r *http.Request, st *site.Site) bool {
	claims, ok := s.session(r, st)
	return ok && claims.Via != "" && claims.Via != viaPassword &&
		s.cfg.Now().Sub(time.Unix(claims.At, 0)) < freshFor
}

// Unlink ends signing in through the service after the password, or for an account without one, shortly after a
// sign-in through a service (ErrReconfirm); never the last way the account signs in (ErrLastWay).
func (s *Service) Unlink(r *http.Request, st *site.Site, account *Account, provider, password string) (*Account,
	error,
) {
	if _, ok := account.Identity(provider); !ok {
		return account, nil
	}
	if err := s.verify(r, st, account, password); err != nil {
		return nil, err
	}
	updated, err := s.cfg.Store.Update(r.Context(), st.Name, account.ID, func(stored *Account) error {
		gone := func(identity Identity) bool { return identity.Provider == provider }
		stored.Identities = slices.DeleteFunc(stored.Identities, gone)
		if !stored.SignsIn() {
			return ErrLastWay
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.forget(st.Name, account.ID)
	s.cfg.Log.InfoContext(r.Context(), "visitor no longer signs in through a service", "site", st.Name,
		"account", account.ID, "via", provider)
	return updated, nil
}
