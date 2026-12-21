package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
)

// A Provider is a way of signing in to the accounts of Camus. The password is one and always there (see
// passwordProvider); the others come from packages that register their type (RegisterProvider) and are switched on in
// authz.providers, so a binary only contains the ones it imports (package app imports them all). Whatever way somebody
// signs in, the account, its roles and its session are those of Camus: an administrator grants the roles, directly or
// by groups, into which a provider may put people as well (see GroupMapper).
type Provider interface {
	// Info describes the provider for the login page.
	Info() ProviderInfo
	// Register attaches the endpoints of the provider, below <Prefix of its host><name>/.
	Register(mux *http.ServeMux)
}

// The kinds of providers on the login page.
const (
	KindPassword = "password" // a form for name and password
	KindRedirect = "redirect" // a button that leads to the service (Start) and back
	KindPasskey  = "passkey"  // a button that asks the browser for a passkey (see passkey.go)
)

// PasswordProvider is the name of the built-in way of signing in with name and password.
const PasswordProvider = "password"

// ProviderInfo is what the login page and the user management know about a provider.
type ProviderInfo struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Title string `json:"title"`           // what the person knows the service by ("Google")
	Start string `json:"start,omitempty"` // KindRedirect: where signing in begins
}

// Factory builds a provider of a type from its entry in authz.providers. It checks the entry and fails with a
// sentence that names what is wrong; it must not reach the network (the server has to start without the service).
type Factory func(cfg authz.ProviderConfig, host Host) (Provider, error)

var (
	providerTypesMu sync.Mutex
	providerTypes   = map[string]Factory{}
)

// RegisterProvider makes a type of provider known, usually in the init function of its package (like the drivers of
// database/sql). A type registered twice is a programming error.
func RegisterProvider(typ string, factory Factory) {
	providerTypesMu.Lock()
	defer providerTypesMu.Unlock()
	if _, dup := providerTypes[typ]; dup || factory == nil {
		panic("auth: RegisterProvider called twice or without a factory for " + typ)
	}
	providerTypes[typ] = factory
}

// ProviderTypes returns the registered types, sorted.
func ProviderTypes() []string {
	providerTypesMu.Lock()
	defer providerTypesMu.Unlock()
	out := make([]string, 0, len(providerTypes))
	for typ := range providerTypes {
		out = append(out, typ)
	}
	sort.Strings(out)
	return out
}

// Person is whom a provider has signed in: what the service says about them.
type Person struct {
	Provider string // the name of the provider
	Subject  string // the ID the service gives the person; it never changes, unlike the e-mail address
	Email    string
	// EmailVerified: the service confirms that the address belongs to the person. Only then does it match an
	// invitation or go into a new account.
	EmailVerified bool
	Name          string // display name
	// Groups: the groups of Camus the person is in, from a provider that maps groups (see GroupMapper). They replace
	// those it gave the account before.
	Groups []string
	// Factors: how the person proved who they are at the service, as far as it says.
	Factors authz.Factors
}

// Reasons why a sign-in through a provider ends on the login page instead of in the UI (the login page explains them).
const (
	ReasonNotInvited = "not_invited" // no account waits for the person, and the provider creates none
	ReasonNotAllowed = "not_allowed" // the service signed the person in, but the provider does not admit them
	ReasonLocked     = "locked"      // the account is locked
	ReasonCancelled  = "cancelled"   // the person cancelled at the service
	ReasonFailed     = "failed"      // anything else (the server log says what)
	// ReasonSecondFactor: the service signed the person in without a second factor, and the account or the provider
	// needs one
	ReasonSecondFactor = "second_factor"
)

// Host is what Camus offers a provider. *Service is one.
type Host interface {
	// Complete ends a sign-in: it finds the account of the person (see Service.SignIn; create: a new account without
	// roles for somebody nobody invited), starts its session and sends the browser on to next, or back to the login
	// page with the reason why not.
	Complete(w http.ResponseWriter, r *http.Request, person Person, create bool, next string)
	// Refuse sends the browser back to the login page with one of the Reason… constants.
	Refuse(w http.ResponseWriter, r *http.Request, provider, reason, next string)
	// SealValue and OpenValue keep a value encrypted in the browser for a while (the state of a sign-in in progress).
	SealValue(purpose string, value any, ttl time.Duration) (string, error)
	OpenValue(purpose, sealed string, value any) bool
	// Secure reports whether cookies in answer to r get the Secure flag.
	Secure(r *http.Request) bool
	// Origin is the scheme and host the browser used for r ("https://editorial.example.org"), behind a trusted proxy as
	// the proxy says.
	Origin(r *http.Request) string
	Logger() *slog.Logger
	// Prefix is where the endpoints of the providers lie, each below <Prefix><name>/: LoginPrefix for the accounts of
	// Camus, another for those of the visitors of a site (see package visitor), where the live server hands them the
	// requests below the prefix of the functions of the site (see site.ForFunction).
	Prefix() string
	// PublicPrefix is where the browser reaches them for r: the redirect URI and the path of the cookies. LoginPrefix
	// for the accounts of Camus, the prefix of the functions of the site for its visitors.
	PublicPrefix(r *http.Request) string
}

// LoginPrefix is where the endpoints of the providers of the accounts of Camus lie (see Host).
const LoginPrefix = "/_camus/auth/"

// NewProvider builds the provider of an entry of the configuration with its registered type, for host: it checks the
// name and what the type checks of the entry.
func NewProvider(cfg authz.ProviderConfig, host Host) (Provider, error) {
	if !providerRe.MatchString(cfg.Name) {
		return nil, errors.New("name must be 1 to 32 characters (a-z, 0-9, _ -) and start with a letter")
	}
	providerTypesMu.Lock()
	factory, known := providerTypes[cfg.Type]
	providerTypesMu.Unlock()
	if !known {
		return nil, fmt.Errorf("unknown type %q (known: %s)", cfg.Type, strings.Join(ProviderTypes(), ", "))
	}
	provider, err := factory(cfg, host)
	if err != nil {
		return nil, err
	}
	if info := provider.Info(); info.Name != cfg.Name {
		return nil, fmt.Errorf("the provider calls itself %q", info.Name)
	}
	return provider, nil
}

// AddProviders switches on the providers of the configuration (authz.providers). Their endpoints come with Register.
func (s *Service) AddProviders(cfgs []authz.ProviderConfig) error {
	names := map[string]bool{ViaToken: true, ViaOAuth: true} // the requests of the scripts and of the agents
	for _, p := range s.providers {
		names[p.Info().Name] = true
	}
	var added []Provider
	for i, cfg := range cfgs {
		where := fmt.Sprintf("authz.providers[%d]", i)
		if cfg.Name != "" {
			where += " (" + cfg.Name + ")"
		}
		if names[cfg.Name] {
			return fmt.Errorf("%s: the name %q is taken (by another provider, the password, the API tokens or OAuth)",
				where, cfg.Name)
		}
		names[cfg.Name] = true
		provider, err := NewProvider(cfg, s)
		if err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		added = append(added, provider)
	}
	s.providers = append(s.providers, added...)
	return nil
}

// Providers describes the ways of signing in, the password first.
func (s *Service) Providers() []ProviderInfo {
	out := make([]ProviderInfo, len(s.providers))
	for i, p := range s.providers {
		out[i] = p.Info()
	}
	return out
}

// ProviderInfo describes the provider of that name.
func (s *Service) ProviderInfo(name string) (ProviderInfo, bool) {
	for _, p := range s.providers {
		if info := p.Info(); info.Name == name {
			return info, true
		}
	}
	return ProviderInfo{}, false
}

// Errors of signing in through a provider.
var (
	// ErrNoAccount means no account waits for the person, and none is to be created.
	ErrNoAccount = errors.New("no account for this person")
	// ErrDisabled means the account is locked.
	ErrDisabled = errors.New("account disabled")
)

// SignIn finds the account of a person a provider has signed in: the one linked to them; else the invitation, an
// account that waits for this provider with the person's e-mail address (confirmed by the service), which is linked to
// them now; else, with create, a new account without roles, which an administrator then gives roles. The e-mail address
// only ever makes the link: afterwards the subject counts, so a changed or reassigned address takes over no account.
func (s *Service) SignIn(ctx context.Context, person Person, create bool) (*User, error) {
	if person.Provider == "" || person.Subject == "" {
		return nil, ErrNoAccount
	}
	email := NormalizeEmail(person.Email)
	if !person.EmailVerified {
		email = ""
	}
	user, found := s.Store.GetByIdentity(person.Provider, person.Subject)
	if !found && email != "" {
		var err error
		if user, found, err = s.acceptInvitation(ctx, person, email); err != nil {
			return nil, err
		}
	}
	if !found {
		if !create || email == "" {
			return nil, ErrNoAccount
		}
		var err error
		if user, err = s.createFor(ctx, person, email); err != nil {
			return nil, err
		}
	}
	if user.Disabled {
		return nil, ErrDisabled
	}
	return s.signedIn(ctx, user, person)
}

// signedIn records the sign-in in the account: when, and the groups of a provider that maps groups.
func (s *Service) signedIn(ctx context.Context, user *User, person Person) (*User, error) {
	maps, _ := s.mapsGroups(person.Provider)
	upd, err := s.Store.update(ctx, "", user.Username, func(x *User, st *state) error {
		x.LastLogin = s.now().UTC()
		if maps {
			if unknown := claim(x, st, person.Provider, person.Groups); len(unknown) > 0 {
				s.log.Warn("provider maps to groups that do not exist",
					"via", person.Provider, "user", x.Username, "groups", unknown)
			}
		}
		return nil
	})
	switch {
	case err != nil && maps: // the groups have to be current, or the account keeps those the service took away
		return nil, fmt.Errorf("record the groups of %s: %w", user.Username, err)
	case err != nil: // the sign-in succeeds anyway; only the timestamp is missing
		s.log.Error("could not record login", "user", user.Username, "err", err)
		return user, nil
	}
	return upd, nil
}

// acceptInvitation links the account that waits for the provider with the e-mail address to the person, if there is
// one. An account without a display name takes the one of the service.
func (s *Service) acceptInvitation(ctx context.Context, person Person, email string) (*User, bool, error) {
	invited, ok := s.Store.GetByEmail(email)
	if !ok {
		return nil, false, nil
	}
	if link, ok := invited.Identity(person.Provider); !ok || link.Subject != "" {
		return nil, false, nil
	}
	user, err := s.Store.Update(ctx, invited.Username, func(x *User) error {
		if x.DisplayName == "" {
			x.DisplayName = displayName(person)
		}
		for i := range x.Identities {
			if x.Identities[i].Provider == person.Provider && x.Identities[i].Subject == "" {
				x.Identities[i].Subject = person.Subject
				return nil
			}
		}
		return ErrNoAccount // linked meanwhile (by another sign-in)
	})
	if err != nil {
		return nil, false, err
	}
	s.log.Info("account linked", "user", user.Username, "via", person.Provider)
	return user, true, nil
}

// createFor creates the account of a person nobody invited: without roles, named after the e-mail address.
func (s *Service) createFor(ctx context.Context, person Person, email string) (*User, error) {
	user, err := s.createNamedAfter(ctx, email, User{
		DisplayName: displayName(person),
		Email:       email,
		Identities:  []Identity{{Provider: person.Provider, Subject: person.Subject}},
	})
	if err == nil {
		s.log.Info("account created at the first sign-in",
			"user", user.Username, "via", person.Provider, "email", email)
	}
	return user, err
}

// displayName is the name the service gives the person, as an account keeps it (at most 80 characters).
func displayName(person Person) string {
	name := strings.TrimSpace(person.Name)
	if runes := []rune(name); len(runes) > 80 {
		name = string(runes[:80])
	}
	return name
}

// createNamedAfter creates the account with a login name made of the e-mail address: anna.berg from
// anna.berg@example.org, anna.berg-2 if that is taken, and so on.
func (s *Service) createNamedAfter(ctx context.Context, email string, user User) (*User, error) {
	base := usernameFrom(email)
	for n := 1; n <= 100; n++ {
		user.Username = base
		if n > 1 {
			suffix := fmt.Sprintf("-%d", n)
			user.Username = strings.TrimRight(base[:min(len(base), 40-len(suffix))], "._-") + suffix
		}
		created, err := s.Store.Create(ctx, user)
		if !errors.Is(err, ErrExists) {
			return created, err
		}
	}
	return nil, ErrExists
}

// usernameFrom makes a login name of the part of an e-mail address before the @.
func usernameFrom(email string) string {
	local, _, _ := strings.Cut(email, "@")
	var built strings.Builder
	for _, char := range strings.ToLower(local) {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9', char == '.', char == '_', char == '-':
			built.WriteRune(char)
		case char == 'ä':
			built.WriteString("ae")
		case char == 'ö':
			built.WriteString("oe")
		case char == 'ü':
			built.WriteString("ue")
		case char == 'ß':
			built.WriteString("ss")
		case unicode.IsSpace(char) || char == '+':
			built.WriteByte('-')
		}
	}
	name := strings.TrimLeft(built.String(), "._-")
	if len(name) > 40 {
		name = name[:40]
	}
	switch name = strings.TrimRight(name, "._-"); {
	case name == "":
		name = "user"
	case len(name) < 3:
		name += "-user"
	}
	return name
}

// Complete ends a sign-in through a provider (see Host).
func (s *Service) Complete(w http.ResponseWriter, r *http.Request, person Person, create bool, next string) {
	//nolint:gosec // G710: a local path (SafeNext) or the login page
	http.Redirect(w, r, s.finish(w, r, person, create, next), http.StatusSeeOther)
}

// finish signs in the person a provider signed in (see Complete), and is where the browser goes on to: next, or the
// login page with the reason why not. A person whose address the provider does not confirm, and who has no account
// yet, gets a link to the address (see through.go).
func (s *Service) finish(w http.ResponseWriter, r *http.Request, person Person, create bool, next string) string {
	// what the sign-in changes in the account (a link, the groups of the provider) is done by the person signing in
	ctx := audit.WithActor(r.Context(), s.actorOf(r, nil, person.Provider))
	r = r.WithContext(audit.WithRequest(ctx, audit.NewID()))
	user, err := s.SignIn(r.Context(), person, create)
	ip, ctx := ClientIP(r, s.trustForwarded), r.Context()
	who := []any{"via", person.Provider, "email", person.Email, "ip", ip}
	switch {
	case errors.Is(err, ErrNoAccount) && s.confirmable(person):
		return s.sendThrough(w, r, person, create, next)
	case errors.Is(err, ErrNoAccount):
		s.log.WarnContext(ctx, "login refused", append(who, "reason", "no account")...)
		countLogin(ctx, person.Provider, loginRefused)
		s.refused(r, person.Provider, audit.ResultDenied, refusedNotInvited, "")
		return backTo(person.Provider, ReasonNotInvited, next)
	case errors.Is(err, ErrDisabled):
		s.log.WarnContext(ctx, "login refused", append(who, "reason", "account disabled")...)
		countLogin(ctx, person.Provider, loginRefused)
		account := ""
		if found, ok := s.Store.GetByIdentity(person.Provider, person.Subject); ok {
			account = found.Username
		}
		s.refused(r, person.Provider, audit.ResultDenied, refusedLocked, account)
		return backTo(person.Provider, ReasonLocked, next)
	case err != nil:
		s.log.ErrorContext(ctx, "login failed", append(who, "err", err)...)
		countLogin(ctx, person.Provider, loginFailed)
		s.refused(r, person.Provider, audit.ResultFailed, "error", "")
		return backTo(person.Provider, ReasonFailed, next)
	}
	switch err := s.startSession(w, r, user, person.Provider, person.Factors, ""); {
	case errors.Is(err, ErrNoSecondFactor):
		s.log.WarnContext(ctx, "login refused", append(who, "reason", "no second factor")...)
		countLogin(ctx, person.Provider, loginRefused)
		s.refused(r, person.Provider, audit.ResultDenied, refusedNoSecondFactor, user.Username)
		return backTo(person.Provider, ReasonSecondFactor, next)
	case err != nil:
		countLogin(ctx, person.Provider, loginFailed)
		return backTo(person.Provider, ReasonFailed, next)
	}
	s.log.InfoContext(ctx, "login", "user", user.Username, "via", person.Provider, "ip", ip)
	countLogin(ctx, person.Provider, loginSucceeded)
	if user.MustChangePassword {
		return defaultAfterLogin + "#/account"
	}
	return SafeNext(next, defaultAfterLogin)
}

// Refuse sends the browser back to the login page with the reason (see Host). A provider that refused a person the
// service signed in (not of the domains, without a second factor), or whose sign-in failed, is recorded and counted
// (camus.auth.logins: refused, failed).
func (s *Service) Refuse(w http.ResponseWriter, r *http.Request, provider, reason, next string) {
	switch reason {
	case ReasonNotAllowed:
		s.refused(r, provider, audit.ResultDenied, ReasonNotAllowed, "")
		countLogin(r.Context(), provider, loginRefused)
	case ReasonSecondFactor:
		s.refused(r, provider, audit.ResultDenied, refusedNoSecondFactor, "")
		countLogin(r.Context(), provider, loginRefused)
	case ReasonFailed:
		s.refused(r, provider, audit.ResultFailed, "error", "")
		countLogin(r.Context(), provider, loginFailed)
	}
	s.back(w, r, provider, reason, next)
}

// back sends the browser back to the login page with the reason.
func (s *Service) back(w http.ResponseWriter, r *http.Request, provider, reason, next string) {
	http.Redirect(w, r, backTo(provider, reason, next), http.StatusSeeOther)
}

// backTo is the address of the login page with the reason.
func backTo(provider, reason, next string) string {
	query := url.Values{"error": {reason}, "provider": {provider}}
	if next = SafeNext(next, ""); next != "" {
		query.Set("next", next)
	}
	return LoginPath + "?" + query.Encode()
}

// SealValue keeps a value encrypted in the browser (see Host).
func (s *Service) SealValue(purpose string, value any, ttl time.Duration) (string, error) {
	return s.Sessions.SealValue(purpose, value, ttl)
}

// OpenValue reads a value of SealValue (see Host).
func (s *Service) OpenValue(purpose, sealed string, value any) bool {
	return s.Sessions.OpenValue(purpose, sealed, value)
}

// Secure reports whether cookies in answer to r get the Secure flag (see Host).
func (s *Service) Secure(r *http.Request) bool { return s.Sessions.Secure(r) }

// Origin is the scheme and host the browser used for r (see Host).
func (s *Service) Origin(r *http.Request) string { return Origin(r, s.trustForwarded) }

// Prefix is where the endpoints of the providers lie (see Host).
func (s *Service) Prefix() string { return LoginPrefix }

// PublicPrefix is where the browser reaches them: there as well (see Host).
func (s *Service) PublicPrefix(*http.Request) string { return LoginPrefix }

// Origin is the scheme and host the browser used for r ("https://editorial.example.org"), behind a trusted proxy as
// the proxy says (trustForwarded).
func Origin(r *http.Request, trustForwarded bool) string {
	scheme, host := "http", r.Host
	if r.TLS != nil || (trustForwarded && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")) {
		scheme = "https"
	}
	if trustForwarded {
		if xf := r.Header.Get("X-Forwarded-Host"); xf != "" {
			first, _, _ := strings.Cut(xf, ",")
			host = strings.TrimSpace(first)
		}
	}
	return scheme + "://" + host
}

// Logger is the log of the server (see Host).
func (s *Service) Logger() *slog.Logger { return s.log }
