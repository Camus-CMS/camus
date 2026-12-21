package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
)

// API tokens: an account makes them for its scripts, which reach the API of the editorial server with one
// (Authorization: Bearer camus_<id>_<secret>, only under APIPath), with the roles the token names as far as the account
// has them at the time of the request. The user file keeps only the SHA-256 of the secret, which has 256 bits: the
// token is shown once, when it is made. It counts until it expires or somebody revokes it: a new password does not end
// it, a locked account makes it count for nothing while it is locked, and a deleted one takes it along.
//
// Only a session makes a token, and the current password confirms it (an account without one: a sign-in of the last
// freshSignIn), so that a script cannot make itself another one and a stolen cookie alone makes none. What the account
// may do in a site or a workspace by its name or its groups (as one of the managers, a member, a reviewer), its tokens
// may do there as well, as far as their roles reach. A token can do less still: only read (Token.ReadOnly), or work in
// some of the sites of its account only (Token.Sites).

// ViaToken is the way of signing in of the requests of the scripts (authz.Principal.Via, audit.Actor.Via).
const ViaToken = "token"

// APIPath is where a token counts: the API of the editorial server, not the UI or the pages.
const APIPath = "/_camus/api/"

const (
	tokenPrefix = "camus_"
	// maxTokens: how many tokens an account has at most, the expired ones too.
	maxTokens = 20
	// maxTokenName: how long the name of a token is at most (in characters).
	maxTokenName = 64
	// freshSignIn: how recent the sign-in of an account without a password is that makes a token.
	freshSignIn = 15 * time.Minute
)

var (
	// tokenID is the ID of a token, 16 hex digits; tokenSecret its secret, 32 bytes in base64url.
	tokenID     = regexp.MustCompile(`^[0-9a-f]{16}$`)
	tokenSecret = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
)

// Errors of the API tokens.
var (
	ErrTokensOff     = errors.New("API tokens are switched off")
	ErrNoToken       = errors.New("there is no such token")
	ErrTooManyTokens = errors.New("an account has at most 20 API tokens")
	// ErrTokenRoles means a token was to have a role its account does not have.
	ErrTokenRoles = errors.New("a token has only roles its account has")
	// ErrTokenPolicy means a token was to have a role the policy of the sign-in does not allow the tokens of its
	// account (see SignInPolicy.TokenRole).
	ErrTokenPolicy = errors.New("the policy of the sign-in does not allow a token of the account this role")
	// ErrSignInAgain means the session is not fit to make a token: its sign-in is too old (an account without a
	// password), or weaker than the sign-ins of the account need to be now.
	ErrSignInAgain = errors.New("sign in again first")
)

// Token is an API token of an account, as the user file keeps it.
type Token struct {
	ID   string `json:"id"`
	Name string `json:"name"` // what the person calls it ("Backup", "Deployment")
	// Hash: the SHA-256 of the secret, hex.
	Hash string `json:"hash"`
	// Roles: those the token has, as far as its account has them at the time of a request.
	Roles []string `json:"roles"`
	// ReadOnly: the token only reads; a request of it that writes is refused (see authz.Principal.ReadOnly).
	ReadOnly bool `json:"read_only,omitempty"`
	// Sites: the sites the token is limited to, as far as its account sees them at the time of a request; it writes
	// nothing outside them (see authz.Principal.Sites). None: every site of its account.
	Sites   []string  `json:"sites,omitempty"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
	// LastUsed: the last request (to the minute), from LastIP.
	LastUsed time.Time `json:"last_used,omitzero"`
	LastIP   string    `json:"last_ip,omitempty"`
	// Client: the app an agent connected through OAuth with (see oauth.go); nil for a token of a script. Such a token
	// is no API token: Hash is that of its refresh token, and its access tokens reach the MCP server alone.
	Client *TokenClient `json:"client,omitempty"`
}

// validTokens checks the tokens of an account: each has an ID, a hash, an end, at least one role and a name of at most
// maxTokenName characters, and there are at most maxTokens of the scripts and maxTokens of the agents.
func validTokens(tokens []Token) error {
	agents := 0
	for _, token := range tokens {
		if token.Client != nil {
			agents++
		}
	}
	if len(tokens)-agents > maxTokens || agents > maxTokens {
		return fmt.Errorf("%w: an account has at most 20 API tokens and 20 connected agents", ErrInvalid)
	}
	for _, token := range tokens {
		if !tokenID.MatchString(token.ID) || len(token.Hash) != 2*sha256.Size || token.Expires.IsZero() ||
			len(token.Roles) == 0 || (token.Client != nil && !token.Client.valid()) {
			return fmt.Errorf("%w: an API token is incomplete", ErrInvalid)
		}
		if err := validTokenSites(token.Sites, token.Roles); err != nil {
			return err
		}
		if err := validTokenName(token.Name); err != nil {
			return err
		}
		if err := validRoles(token.Roles); err != nil {
			return err
		}
	}
	return nil
}

func validTokenName(name string) error {
	if name == "" || len([]rune(name)) > maxTokenName || strings.ContainsFunc(name, unicode.IsControl) {
		return fmt.Errorf("%w: the name of a token has 1 to 64 characters", ErrInvalid)
	}
	return nil
}

// hashSecret is what the user file keeps of the secret of a token.
func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// parseToken splits a token into its ID and its secret.
func parseToken(value string) (id, secret string, ok bool) {
	rest, ok := strings.CutPrefix(value, tokenPrefix)
	if !ok {
		return "", "", false
	}
	id, secret, ok = strings.Cut(rest, "_")
	if !ok || !tokenID.MatchString(id) || !tokenSecret.MatchString(secret) {
		return "", "", false
	}
	return id, secret, true
}

// tokenSite is the name of a site a token is limited to (see site.ValidName).
var tokenSite = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// validTokenSites checks the sites a token is limited to: names of sites, each once, and no role admin, which works
// on all of them.
func validTokenSites(sites, roles []string) error {
	for i, name := range sites {
		if !tokenSite.MatchString(name) || slices.Contains(sites[:i], name) {
			return fmt.Errorf("%w: %q names no site", ErrInvalid, name)
		}
	}
	if len(sites) > 0 && slices.Contains(roles, "admin") {
		return fmt.Errorf("%w: a token limited to sites has no role admin, which works on all of them", ErrInvalid)
	}
	return nil
}

// bearer returns the token of the Authorization header ("Bearer …"), if the request has one.
func bearer(r *http.Request) (string, bool) {
	scheme, value, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	return strings.TrimSpace(value), true
}

// GetByToken returns the account with the token of the ID, and the token.
func (s *Store) GetByToken(id string) (*User, Token, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	for _, user := range s.state.users {
		for _, token := range user.Tokens {
			if token.ID == id {
				return user.clone(), token, true
			}
		}
	}
	return nil, Token{}, false
}

// The reasons a token is refused (Details "reason" of an audit.ActionLogin of Via "token").
const (
	refusedToken        = "wrong_token"   // no token of the ID, or a wrong secret
	refusedTokenExpired = "expired_token" // its time is up
	refusedTokensOff    = "tokens_off"    // authz.local.api_tokens.enabled is false
	// the policy of the sign-in does not allow the token one of its roles (see SignInPolicy.TokenRole)
	refusedTokenPolicy = "token_policy"
)

// counting are the roles of the token that count: those it names, as far as the account has them now (roles).
func counting(token Token, roles []string) []string {
	account := &authz.Principal{Roles: roles}
	return slices.DeleteFunc(slices.Clone(token.Roles), func(role string) bool { return !account.Has(role) })
}

// tokenChoices are the roles a new token of who may have: those of TokenRoles that the policy of the sign-in allows.
func (s *Service) tokenChoices(who *authz.Principal) []string {
	roles := TokenRoles(who)
	if user, ok := s.Store.Get(who.User); ok {
		account := s.signInAccount(user)
		refused := func(role string) bool { return s.policyRefuses(account, []string{role}) != "" }
		roles = slices.DeleteFunc(roles, refused)
	}
	return roles
}

// siteChoices are the sites a token of who may be limited to (see Service.Sites): none where the server has no sites.
func (s *Service) siteChoices(who *authz.Principal) []string {
	if s.Sites == nil {
		return []string{}
	}
	names := append([]string{}, s.Sites(who)...)
	slices.Sort(names)
	return names
}

// policyRefuses returns a role of roles that the policy of the sign-in allows no API token of the account; "" where it
// allows them all, or there is no policy.
func (s *Service) policyRefuses(account SignInAccount, roles []string) string {
	if s.policy == nil {
		return ""
	}
	for _, role := range roles {
		if !s.policy.TokenRole(account, role) {
			return role
		}
	}
	return ""
}

// tokenOf returns who makes the request with the token (see Authenticate); nil where it does not count, which the audit
// hears of. Every refusal counts against the address, apart from the sign-ins (Service.tokenThrottle).
func (s *Service) tokenOf(r *http.Request, value string) *authz.Principal {
	ip := ClientIP(r, s.trustForwarded)
	refuse := func(reason, account string) *authz.Principal {
		s.tokenThrottle.Fail(r.Context(), ViaToken, ip)
		s.refused(r, ViaToken, audit.ResultDenied, reason, account)
		return nil
	}
	if _, ok := s.tokenThrottle.Check(r.Context(), ViaToken, ip); !ok {
		s.refused(r, ViaToken, audit.ResultDenied, refusedThrottled, "")
		return nil
	}
	if !s.tokens {
		return refuse(refusedTokensOff, "")
	}
	id, secret, ok := parseToken(value)
	if !ok {
		return refuse(refusedToken, "")
	}
	user, token, ok := s.Store.GetByToken(id)
	if !ok || token.Client != nil || // the refresh token of an agent is no API token
		subtle.ConstantTimeCompare([]byte(hashSecret(secret)), []byte(token.Hash)) != 1 {
		account := ""
		if ok {
			account = user.Username
		}
		return refuse(refusedToken, account)
	}
	now := s.now()
	switch {
	case !now.Before(token.Expires):
		return refuse(refusedTokenExpired, user.Username)
	case user.Disabled:
		return refuse(refusedLocked, user.Username)
	}
	account := s.signInAccount(user)
	roles := counting(token, account.Roles)
	if s.policyRefuses(account, roles) != "" {
		return refuse(refusedTokenPolicy, user.Username)
	}
	s.tokenThrottle.Success(r.Context(), ViaToken, ip)
	if now.Sub(token.LastUsed) >= seenStep {
		s.tokenUsed(r.Context(), user.Username, id, now, ip)
	}
	return &authz.Principal{
		User:               user.Username,
		Name:               user.Name(),
		Roles:              roles,
		Groups:             account.Groups,
		Source:             "local",
		Via:                ViaToken,
		Token:              id,
		ReadOnly:           token.ReadOnly,
		Sites:              token.limit(),
		MustChangePassword: user.MustChangePassword,
	}
}

// limit is what the token limits the sites to (see authz.Principal.Sites): nil for every site.
func (t Token) limit() []string {
	if len(t.Sites) == 0 {
		return nil
	}
	return slices.Clone(t.Sites)
}

// tokenUsed notes the request of the token at now from ip.
func (s *Service) tokenUsed(ctx context.Context, username, id string, now time.Time, ip string) {
	_, err := s.Store.Update(ctx, username, func(user *User) error {
		for i := range user.Tokens {
			if user.Tokens[i].ID == id {
				user.Tokens[i].LastUsed, user.Tokens[i].LastIP = now.UTC().Truncate(time.Second), ip
			}
		}
		return nil
	})
	if err != nil {
		s.log.WarnContext(ctx, "the last request of an API token could not be noted", "user", username, "err", err)
	}
}

// NewToken is what a token is made of: its name, its roles, how many days it lasts, whether it only reads, and the
// sites it is limited to (none: every site).
type NewToken struct {
	Name     string   `json:"name"`
	Roles    []string `json:"roles"`
	Days     int      `json:"days"`
	ReadOnly bool     `json:"read_only"`
	Sites    []string `json:"sites"`
}

// TokenView is a token as the UI shows it, without its secret.
type TokenView struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Roles    []string  `json:"roles"`
	ReadOnly bool      `json:"read_only,omitempty"`
	Sites    []string  `json:"sites,omitempty"`
	Created  time.Time `json:"created"`
	Expires  time.Time `json:"expires"`
	Expired  bool      `json:"expired"`
	LastUsed time.Time `json:"last_used,omitzero"`
	LastIP   string    `json:"last_ip,omitempty"`
	// Refused: the policy of the sign-in does not allow it one of the roles it has now, so it counts for nothing.
	Refused bool `json:"refused,omitempty"`
	// Client: the app of the agent that connected with it through OAuth; nil for the token of a script.
	Client *ClientView `json:"client,omitempty"`
}

// TokenDays says how many days a token lasts at most (authz.local.api_tokens.max_ttl).
func (s *Service) TokenDays() int { return int(s.tokenTTL / (24 * time.Hour)) }

// CreateToken makes an API token of the account who signed in to the session of the request: its current password
// confirms it, or, for an account without one, a sign-in of the last freshSignIn. It returns the token, which nobody
// sees again, and its view.
func (s *Service) CreateToken(r *http.Request, who *authz.Principal, current string, in NewToken) (string, TokenView,
	error,
) {
	if !s.tokens {
		return "", TokenView{}, ErrTokensOff
	}
	user, err := s.confirmed(r, who, current)
	if err != nil {
		return "", TokenView{}, err
	}
	now := s.now()
	name := strings.TrimSpace(in.Name)
	if err := validTokenName(name); err != nil {
		return "", TokenView{}, err
	}
	if in.Days < 1 || in.Days > s.TokenDays() {
		return "", TokenView{}, fmt.Errorf("%w: a token lasts at least a day and at most %d days", ErrInvalid,
			s.TokenDays())
	}
	if err := s.allowed(who, user, in.Roles, in.Sites); err != nil {
		return "", TokenView{}, err
	}
	token, secret, err := newToken(name, in.Roles, in.ReadOnly, in.Sites, now)
	if err != nil {
		return "", TokenView{}, err
	}
	token.Expires = token.Created.Add(time.Duration(in.Days) * 24 * time.Hour)
	_, err = s.Store.Update(r.Context(), user.Username, func(x *User) error {
		if scripts(x.Tokens) >= maxTokens {
			return ErrTooManyTokens
		}
		x.Tokens = append(x.Tokens, token)
		return nil
	})
	if err != nil {
		return "", TokenView{}, err
	}
	s.log.InfoContext(r.Context(), "API token made", "user", user.Username, "token", token.ID)
	return tokenPrefix + token.ID + "_" + secret, s.tokenView(token, now), nil
}

// confirmed returns the account who signed in to the session of the request with, where the session is fit to make a
// token: its current password confirms it, or, for an account without one, a sign-in of the last freshSignIn, as
// strong as the sign-ins of the account need to be now.
func (s *Service) confirmed(r *http.Request, who *authz.Principal, current string) (*User, error) {
	user, ok := s.Store.Get(who.User)
	if !ok {
		return nil, ErrNotFound
	}
	session, ok := s.sessions.get(who.Session)
	switch {
	case user.MustChangePassword:
		return nil, authz.ErrPasswordChange
	case !ok || session.User != user.ID:
		return nil, ErrSignInAgain
	case session.Factors().Strength() < s.needs(user, session.Via):
		return nil, ErrSignInAgain
	case user.HasPassword():
		if _, err := s.checkCurrentPassword(r, user.Username, current); err != nil {
			return nil, err
		}
	case s.now().Sub(session.Started) > freshSignIn:
		return nil, ErrSignInAgain
	}
	return user, nil
}

// allowed checks the roles and the sites of a new token of who, whose account is user: at least one role, each one who
// has and the policy of the sign-in allows the tokens of the account, and sites who sees.
func (s *Service) allowed(who *authz.Principal, user *User, roles, sites []string) error {
	if len(roles) == 0 {
		return fmt.Errorf("%w: a token needs at least one role", ErrInvalid)
	}
	if err := validRoles(roles); err != nil {
		return err
	}
	for _, role := range roles {
		if !who.Has(role) {
			return fmt.Errorf("%w: %s", ErrTokenRoles, role)
		}
	}
	if role := s.policyRefuses(s.signInAccount(user), roles); role != "" {
		return fmt.Errorf("%w: %s", ErrTokenPolicy, role)
	}
	if err := validTokenSites(sites, roles); err != nil {
		return err
	}
	sees := s.siteChoices(who)
	for _, name := range sites {
		if !slices.Contains(sees, name) {
			return fmt.Errorf("%w: there is no site %q", ErrInvalid, name)
		}
	}
	return nil
}

// newToken makes a token with a new ID and a new secret, made at now, and returns the secret as well (base64url).
func newToken(name string, roles []string, readOnly bool, sites []string, now time.Time) (Token, string, error) {
	id, secret := make([]byte, 8), make([]byte, 32)
	if _, err := rand.Read(id); err != nil {
		return Token{}, "", err
	}
	if _, err := rand.Read(secret); err != nil {
		return Token{}, "", err
	}
	value := base64.RawURLEncoding.EncodeToString(secret)
	token := Token{
		ID: hex.EncodeToString(id), Name: name, Hash: hashSecret(value), Roles: slices.Clone(roles),
		ReadOnly: readOnly, Sites: slices.Clone(sites), Created: now.UTC().Truncate(time.Second),
	}
	if len(token.Sites) == 0 {
		token.Sites = nil
	}
	return token, value, nil
}

// scripts counts the tokens of the scripts among tokens, those of the agents left out.
func scripts(tokens []Token) int {
	count := 0
	for _, token := range tokens {
		if token.Client == nil {
			count++
		}
	}
	return count
}

// RevokeToken takes the token of the ID away from the account: it counts no more.
func (s *Service) RevokeToken(ctx context.Context, username, id string) error {
	_, err := s.Store.Update(ctx, username, func(user *User) error {
		at := slices.IndexFunc(user.Tokens, func(token Token) bool { return token.ID == id })
		if at < 0 {
			return ErrNoToken
		}
		user.Tokens = slices.Delete(user.Tokens, at, at+1)
		return nil
	})
	if err == nil {
		s.log.InfoContext(ctx, "API token revoked", "user", NormalizeUsername(username), "token", id)
	}
	return err
}

// TokenViews returns the tokens of the account as the UI shows them, the one made last first.
func (s *Service) TokenViews(username string) ([]TokenView, error) {
	user, ok := s.Store.Get(username)
	if !ok {
		return nil, ErrNotFound
	}
	now := s.now()
	account := s.signInAccount(user)
	out := make([]TokenView, 0, len(user.Tokens))
	for _, token := range slices.Backward(user.Tokens) {
		view := s.tokenView(token, now)
		view.Refused = s.policyRefuses(account, counting(token, account.Roles)) != ""
		out = append(out, view)
	}
	return out, nil
}

func (s *Service) tokenView(token Token, now time.Time) TokenView {
	view := TokenView{
		ID: token.ID, Name: token.Name, Roles: token.Roles, ReadOnly: token.ReadOnly, Sites: token.Sites,
		Created: token.Created, Expires: token.Expires, Expired: !now.Before(token.Expires), LastUsed: token.LastUsed,
		LastIP: token.LastIP,
	}
	if client := token.Client; client != nil {
		view.Client = &ClientView{
			Name: client.Name, URI: client.URI, Redirect: client.Redirect, Document: client.Document,
		}
	}
	return view
}

// TokenRoles are the roles a token of who may have: theirs, and for an administrator the standard roles as well (an
// administrator has every role).
func TokenRoles(who *authz.Principal) []string {
	roles := slices.Clone(who.Roles)
	if who.Has("admin") {
		for _, role := range []string{"admin", "editor", "publisher", "auditor"} {
			if !slices.Contains(roles, role) {
				roles = append(roles, role)
			}
		}
	}
	slices.Sort(roles)
	return roles
}
