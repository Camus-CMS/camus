// Package authz answers who is signed in and what they may do. Signing in works in one or more ways: accounts of
// Camus with a session (package auth: a password or a provider such as Google), gateway headers (OIDC is then handled
// by an upstream proxy, e.g. kgateway or oauth2-proxy) or, for local development only, a fixed development user. Who
// may see a page of a site on the live server, its metadata say (package access).
package authz

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/telemetry"
)

// Errors of authentication and authorization.
var (
	// ErrUnauthenticated means nobody is signed in.
	ErrUnauthenticated = errors.New("authentication required")
	ErrForbidden       = errors.New("forbidden")
	// ErrPasswordChange means the account has to change its password first (one-time password, reset by an admin).
	ErrPasswordChange = errors.New("password change required")
	// ErrReadOnly means a request that writes was made with an API token that only reads (see Principal.ReadOnly).
	ErrReadOnly = fmt.Errorf("%w: this API token only reads", ErrForbidden)
	// ErrOutsideSites means a request wrote outside the sites its API token is limited to (see Principal.Sites).
	ErrOutsideSites = fmt.Errorf("%w: this API token writes only in its sites", ErrForbidden)
	// ErrPartPeople means a request wrote in a site where the people of the site and of its parts (folders, pages and
	// files with people of their own) keep whoever makes it from changing that (see site.Site.Changes).
	ErrPartPeople = fmt.Errorf("%w: only the people of its part change this, or those of its site", ErrForbidden)
)

// Principal is who makes a request: the signed-in account with its roles and groups.
type Principal struct {
	User  string // username
	Name  string // display name (empty: User)
	Roles []string
	// Groups: the groups they are in. An account of Camus has the roles of its groups among its Roles already; the
	// groups of the gateway header count as roles as well.
	Groups []string
	Source string // local | header | dev
	// Email: the e-mail address the gateway names (Source "header", see Policy.EmailHeader); "" for none. The accounts
	// of Camus keep theirs.
	Email string
	// Via: how the session of an account of Camus (Source "local") was signed in, the name of the provider
	// ("password", "google"), or "token" for the request of a script with an API token.
	Via string
	// Session names the session of an account of Camus, the same for every request of one sign-in (see
	// auth.SessionID); "" for the others.
	Session string
	// Token names the API token a script of an account of Camus makes the request with (Via "token"), never the token
	// itself; "" for the others.
	Token string
	// Factors: how the person proved who they are when the session of an account of Camus was signed in.
	Factors Factors
	// ReadOnly: the request is of an API token that only reads; whatever writes is refused (ErrReadOnly).
	ReadOnly bool
	// Sites: the sites the API token of the request is limited to: it sees and works in only those of them it may
	// see, and writes nothing outside every site (see Reaches); nil for every site.
	Sites []string

	// MustChangePassword: until the password is changed the account counts as not signed in (public pages and the
	// change itself only).
	MustChangePassword bool
}

// Factors are how somebody proved who they are when they signed in: the methods, in the words of RFC 8176 ("pwd" for
// a password, "otp" for a code of an app, "hwk" and "swk" for a key, "mfa" for several), as Camus or the service names
// them; the level the service names (the claim acr of OpenID Connect; for a passkey of Camus LevelPhishingResistant or
// LevelPhishingResistantHardware); and whether that counts as a sign-in with a second factor.
type Factors struct {
	Methods []string
	Level   string
	MFA     bool
}

// The levels of a sign-in that cannot be phished, in the words of OpenID Connect Extended Authentication Profile ACR
// Values 1.0: a key bound to the address of the service, such as a passkey; with "phrh" one that never leaves the
// hardware it lives in.
const (
	LevelPhishingResistant         = "phr"
	LevelPhishingResistantHardware = "phrh"
)

// Strength is how strongly a sign-in proved who somebody is, the weakest first (see Factors.Strength).
type Strength int

// The strengths of a sign-in.
const (
	// OneFactor: a single factor, such as a password alone.
	OneFactor Strength = iota
	// TwoFactors: a second factor as well, such as a code of an authenticator app.
	TwoFactors
	// PhishingResistant: several factors, of which a key that answers only the address of the service: a passkey,
	// or a sign-in the service names LevelPhishingResistant.
	PhishingResistant
	// DeviceBound: as PhishingResistant, with a key that never leaves its device: a passkey that is not synced, or a
	// sign-in the service names LevelPhishingResistantHardware.
	DeviceBound
)

// String names the strength in the words of the API: "one_factor", "two_factors", "phishing_resistant",
// "device_bound".
func (s Strength) String() string {
	switch s {
	case OneFactor:
		return "one_factor"
	case TwoFactors:
		return "two_factors"
	case PhishingResistant:
		return "phishing_resistant"
	case DeviceBound:
		return "device_bound"
	}
	return fmt.Sprintf("strength %d", int(s))
}

// Strength says how strong the sign-in of the factors is: one that does not count as one with a second factor has a
// single factor, whatever its level says.
func (f Factors) Strength() Strength {
	switch {
	case !f.MFA:
		return OneFactor
	case f.Level == LevelPhishingResistantHardware:
		return DeviceBound
	case f.Level == LevelPhishingResistant:
		return PhishingResistant
	}
	return TwoFactors
}

type principalKey struct{}

// WithPrincipal returns a context that carries who makes the request (see PrincipalFrom).
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns who makes the request, as WithPrincipal put it into the context; nil if nobody did.
func PrincipalFrom(ctx context.Context) *Principal {
	p, _ := ctx.Value(principalKey{}).(*Principal)
	return p
}

// UserFrom returns the name of who makes the request (see PrincipalFrom); "" if the context names nobody.
func UserFrom(ctx context.Context) string {
	if p := PrincipalFrom(ctx); p != nil {
		return p.User
	}
	return ""
}

// Authenticator is one way of signing in (e.g. the session cookie of the built-in users).
// It returns nil if the request contains nothing it can use.
type Authenticator interface {
	Authenticate(r *http.Request) *Principal
}

// Has reports whether the principal has the role; "admin" has every role.
func (p *Principal) Has(role string) bool {
	if p == nil {
		return false
	}
	for _, r := range p.Roles {
		if r == role || r == "admin" {
			return true
		}
	}
	return false
}

// Reaches says whether the site named so lies within the sites the principal is limited to (see Principal.Sites):
// always where it names none. Whether they may see it, the site says.
func (p *Principal) Reaches(site string) bool {
	return p == nil || p.Sites == nil || slices.Contains(p.Sites, site)
}

// Limited says whether the principal is limited to some sites (see Principal.Sites).
func (p *Principal) Limited() bool { return p != nil && p.Sites != nil }

// HasAny reports whether the principal has one of the roles (see Has). An account that has to change its password
// first has none: until then it counts as not signed in.
func (p *Principal) HasAny(roles ...string) bool {
	if p == nil || p.MustChangePassword {
		return false
	}
	for _, role := range roles {
		if p.Has(role) {
			return true
		}
	}
	return false
}

// LocalConfig configures the built-in user management (package auth): the accounts of Camus and their sessions, signed
// in with name and password or through the providers of Policy.Providers.
type LocalConfig struct {
	// Enabled: nil = automatic (on in editorial and audit mode, as long as neither user_header nor dev_user
	// are set); true/false forces it.
	Enabled *bool `yaml:"enabled"`
	// Dir: directory for the user file, the list of the sessions and the key (default ./data/auth), or a bucket that
	// holds them (s3://bucket/prefix, azblob://container/prefix, gs://bucket/prefix), which the editorial servers
	// share without a volume.
	Dir string `yaml:"dir"`
	// SessionTTL: lifetime of a session (default 12h).
	SessionTTL string `yaml:"session_ttl"`
	// SessionIdle: a session ends after this time without a request (default 1h, at most session_ttl).
	SessionIdle string `yaml:"session_idle"`
	// CookieSecure: auto (on with HTTPS), always, never.
	CookieSecure string `yaml:"cookie_secure"`
	// SecondFactor: whether the accounts that sign in with their password add a second factor (a passkey or an
	// authenticator app), which the sign-in then needs as well: optional (default: whoever wants to), required (every
	// one, at its next sign-in) or off (nobody; those added before still count).
	SecondFactor string `yaml:"second_factor"`
	// APITokens: the tokens the accounts make for their scripts, which reach the API with them.
	APITokens APITokens `yaml:"api_tokens"`
	// PasswordReset: whether an account that forgot its password asks on the sign-in page for a link by e-mail to set
	// a new one (default true). Only where the editorial server sends e-mails (mail.from) and knows its address
	// (editorial.url), which the link leads to.
	PasswordReset *bool `yaml:"password_reset"`
}

// ResetByMail says whether an account that forgot its password may ask for a link by e-mail (password_reset).
func (c LocalConfig) ResetByMail() bool { return c.PasswordReset == nil || *c.PasswordReset }

// APITokens configures the API tokens of the accounts of Camus.
type APITokens struct {
	// Enabled: whether the accounts make API tokens (default true); those made before do not count while it is off.
	Enabled *bool `yaml:"enabled"`
	// MaxTTL: how long a token lasts at most (default 8760h, a year).
	MaxTTL string `yaml:"max_ttl"`
}

// Tokens returns whether the accounts make API tokens (api_tokens.enabled) and how long one lasts at most
// (api_tokens.max_ttl, at least a day; default a year).
func (c LocalConfig) Tokens() (enabled bool, lasts time.Duration, err error) {
	enabled, lasts = c.APITokens.Enabled == nil || *c.APITokens.Enabled, 365*24*time.Hour
	if c.APITokens.MaxTTL != "" {
		if lasts, err = time.ParseDuration(c.APITokens.MaxTTL); err != nil || lasts < 24*time.Hour {
			return false, 0, fmt.Errorf("authz.local.api_tokens.max_ttl: %q is not a duration of at least a day",
				c.APITokens.MaxTTL)
		}
	}
	return enabled, lasts, nil
}

// Sessions returns how long a session lasts (session_ttl) and after what time without a request it ends
// (session_idle), each at least a minute, the second no longer than the first; empty ones get their defaults, 12 hours
// and 1 hour.
func (c LocalConfig) Sessions() (lasts, idle time.Duration, err error) {
	lasts, idle = 12*time.Hour, time.Hour
	for _, setting := range []struct {
		key, value string
		into       *time.Duration
	}{{"session_ttl", c.SessionTTL, &lasts}, {"session_idle", c.SessionIdle, &idle}} {
		if setting.value == "" {
			continue
		}
		d, err := time.ParseDuration(setting.value)
		if err != nil || d < time.Minute {
			return 0, 0, fmt.Errorf("authz.local.%s: %q is not a duration of at least a minute", setting.key,
				setting.value)
		}
		*setting.into = d
	}
	if c.SessionIdle == "" {
		idle = min(idle, lasts)
	}
	if idle > lasts {
		return 0, 0, fmt.Errorf("authz.local.session_idle: %s is longer than a session lasts (session_ttl %s), so it "+
			"would end none", idle, lasts)
	}
	return lasts, idle, nil
}

// ProviderConfig configures a further way of signing in to the accounts of Camus (authz.providers), such as Google:
// its name, its type and whatever else the type needs, which the type reads itself (Decode). The types come from
// packages that register themselves (see auth.RegisterProvider).
type ProviderConfig struct {
	// Name: what the provider is called in the addresses of its endpoints and in the accounts it is linked to.
	Name string
	// Type: which registered kind of provider it is (google, oidc).
	Type string
	raw  []byte
}

// UnmarshalYAML keeps the whole entry for Decode and reads its name and type.
func (p *ProviderConfig) UnmarshalYAML(data []byte) error {
	var head struct {
		Name string `yaml:"name"`
		Type string `yaml:"type"`
	}
	if err := yaml.Unmarshal(data, &head); err != nil {
		return err
	}
	p.Name, p.Type, p.raw = head.Name, head.Type, append([]byte(nil), data...)
	return nil
}

// Decode reads the entry into v, a struct with yaml tags that also has the fields name and type. As everywhere in the
// configuration a key v does not know is an error.
func (p ProviderConfig) Decode(v any) error {
	return yaml.UnmarshalWithOptions(p.raw, v, yaml.Strict())
}

// Policy decides who is signed in (Authenticate) and whether they have a role (Require). Who may see a page of a site,
// its metadata say (package access).
type Policy struct {
	// Headers that an upstream gateway sets after a successful OIDC login. Header mode is only active
	// when user_header is set; there is deliberately no default, otherwise any client could claim to be an
	// administrator by sending a header where no gateway sits in front.
	// IMPORTANT: the gateway must strip these headers from requests that come from outside!
	UserHeader   string `yaml:"user_header"`
	GroupsHeader string `yaml:"groups_header"`
	// EmailHeader and NameHeader: the e-mail address and the display name of the user, where the gateway sends them,
	// for the e-mails of the editorial server (Camus keeps no account of who signs in through a gateway).
	EmailHeader string `yaml:"email_header"`
	NameHeader  string `yaml:"name_header"`

	// DevAllowRemote lets the development user (DevUser) run on a listen address that other machines can reach. It is
	// off by default because it would make everybody who can reach the port an administrator.
	DevAllowRemote bool `yaml:"dev_allow_remote"`

	// Built-in users (name/password, session).
	Local LocalConfig `yaml:"local"`
	// Providers: further ways of signing in to the accounts of the built-in user management, such as Google.
	Providers []ProviderConfig `yaml:"providers"`

	// Further ways of signing in and the address of the login page for a request (nil: none) are set by the server
	// at start.
	Authenticators []Authenticator            `yaml:"-"`
	Login          func(*http.Request) string `yaml:"-"`

	// For local development only: the principal when no user header is present.
	DevUser   string   `yaml:"dev_user"`
	DevRoles  []string `yaml:"dev_roles"`
	DevGroups []string `yaml:"dev_groups"`
}

// Authenticate returns who makes the request: the first authenticator that knows them, the user of the gateway
// headers or the development user; nil for nobody. The access log names them (see telemetry.Request).
func (p *Policy) Authenticate(r *http.Request) *Principal {
	pr := p.authenticate(r)
	if pr != nil {
		telemetry.From(r.Context()).User = pr.User
	}
	return pr
}

func (p *Policy) authenticate(r *http.Request) *Principal {
	for _, a := range p.Authenticators {
		if pr := a.Authenticate(r); pr != nil {
			return pr
		}
	}
	if p.UserHeader == "" {
		return p.dev()
	}
	if user := r.Header.Get(p.UserHeader); user != "" {
		var groups []string
		for _, g := range strings.Split(r.Header.Get(p.GroupsHeader), ",") {
			if g = strings.TrimSpace(g); g != "" {
				groups = append(groups, g)
			}
		}
		who := &Principal{User: user, Roles: groups, Groups: groups, Source: "header"}
		if p.NameHeader != "" {
			who.Name = oneLine(r.Header.Get(p.NameHeader), 200)
		}
		if p.EmailHeader != "" {
			if address, err := mail.ParseAddress(oneLine(r.Header.Get(p.EmailHeader), 254)); err == nil {
				who.Email = strings.ToLower(address.Address)
			}
		}
		return who
	}
	return p.dev()
}

// oneLine is a value of a header, trimmed, or "" where it is longer than limit or holds a control character.
func oneLine(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) > limit || strings.ContainsFunc(value, unicode.IsControl) {
		return ""
	}
	return value
}

func (p *Policy) dev() *Principal {
	if p.DevUser != "" {
		return &Principal{User: p.DevUser, Roles: p.DevRoles, Groups: p.DevGroups, Source: "dev"}
	}
	return nil
}

// LoginRedirect returns the address of the login page when a browser navigation that is not signed in (GET/HEAD,
// Accept: text/html) belongs there; the original address is passed along as "next".
func (p *Policy) LoginRedirect(r *http.Request) (string, bool) {
	if p.Login == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return "", false
	}
	if !strings.Contains(r.Header.Get("Accept"), "text/html") && r.Header.Get("Sec-Fetch-Mode") != "navigate" {
		return "", false
	}
	login := p.Login(r)
	if login == "" {
		return "", false
	}
	return login + "?next=" + url.QueryEscape(r.URL.RequestURI()), true
}

// Require is used by the admin API.
func (p *Policy) Require(r *http.Request, roles ...string) (*Principal, error) {
	pr := p.Authenticate(r)
	if pr == nil {
		return nil, ErrUnauthenticated
	}
	if pr.MustChangePassword {
		return pr, ErrPasswordChange
	}
	if !pr.HasAny(roles...) {
		return pr, ErrForbidden
	}
	return pr, nil
}
