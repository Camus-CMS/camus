package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/objectstore"
)

// Errors of the user management.
var (
	// ErrInvalidCredentials means the name or the password is wrong.
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrSelf               = errors.New("you cannot do this to your own account")
	ErrSetupDone          = errors.New("setup is already complete")
	ErrSetupToken         = errors.New("invalid setup token")
)

// ThrottledError means too many failed attempts; only after RetryAfter can the person continue.
type ThrottledError struct{ RetryAfter time.Duration }

func (e *ThrottledError) Error() string {
	return fmt.Sprintf("too many attempts, try again in %d seconds", int(e.RetryAfter.Seconds())+1)
}

// Config configures the built-in user management.
type Config struct {
	// Dir is the directory of the accounts (users.json), the list of the sessions (sessions.json) and the session key
	// (secret.key); Bucket a bucket that holds them instead (authz.local.dir s3://…, see storefile.go).
	Dir        string
	Bucket     objectstore.Remote
	SessionTTL time.Duration // default 12h
	// SessionIdle: a session ends after this time without a request (default 1h, at most SessionTTL).
	SessionIdle    time.Duration
	CookieSecure   string // auto (default) | always | never
	TrustForwarded bool   // evaluate X-Forwarded-For/-Proto (only behind a trusted proxy)
	Log            *slog.Logger
	Now            func() time.Time
	// Audit hears of every sign-in and sign-out, and of every change of an account or a group (see audit.go); nil:
	// nobody.
	Audit audit.Recorder
	// SecondFactor: whether the accounts that sign in with their password set up an app for codes (see
	// secondfactor.go): optional (default), required or off.
	SecondFactor string
	// Policy: the rule of a program about the sessions (see SignInPolicy); nil for none.
	Policy SignInPolicy
	// NoTokens: the accounts make no API tokens, and those made before count for nothing (see tokens.go); TokenTTL:
	// how long one lasts at most (default a year, at least a day).
	NoTokens bool
	TokenTTL time.Duration
}

// Service ties together the user store, sessions, throttling and the ways of signing in (providers). It is an
// authz.Authenticator and the Host of the providers.
type Service struct {
	Store    *Store
	Sessions *Sessions
	Throttle *Throttle
	// Sites are the names of the sites who sees, which an API token of theirs may be limited to (see Token.Sites); nil
	// where the server has none, and no token is limited.
	Sites func(who *authz.Principal) []string
	// Languages are the language packs of the sign-in pages and their e-mails (those of the working tree, see
	// langpack.For); nil: the built-in ones.
	Languages func() *langpack.Set

	sessions *sessionList // the sessions that are running (see sessionlist.go)
	idle     time.Duration

	// the API tokens (see tokens.go): whether they count, how long one lasts at most, and the throttle of those
	// refused, apart from the sign-ins (a script with a wrong token locks no person of its address out)
	tokens        bool
	tokenTTL      time.Duration
	tokenThrottle *Throttle

	providers []Provider // the password and the passkeys first, then those of AddProviders

	audit          audit.Recorder
	log            *slog.Logger
	now            func() time.Time
	trustForwarded bool
	secondFactor   string // see Config.SecondFactor
	policy         SignInPolicy
	spent          spentChallenges // of the passkeys

	setupMu    sync.Mutex
	setupToken string

	reset      *resetMail     // the links for a new password (see reset.go); nil: none
	background sync.WaitGroup // the e-mails of those links, made after the answer

	// OAuth for the MCP server (see oauth.go): whether it is on, the codes that were traded, and the documents of the
	// apps that were read. ClientDocuments reads those documents (nil: from the internet alone, see publicClient).
	oauth           bool
	spentCodes      spentChallenges
	documents       documents
	ClientDocuments *http.Client
}

// openData opens the accounts, the list of the sessions and the session key of cfg: in its bucket, else in its
// directory.
func openData(cfg Config) (*Store, *sessionList, []byte, error) {
	if cfg.Bucket != nil {
		store, err := OpenStoreIn(cfg.Bucket, cfg.Now)
		if err != nil {
			return nil, nil, nil, err
		}
		sessions, err := openSessionList(bucketFile(cfg.Bucket, sessionsKey, cfg.Now))
		if err != nil {
			return nil, nil, nil, err
		}
		key, err := LoadKeyFrom(context.Background(), cfg.Bucket)
		return store, sessions, key, err
	}
	store, err := OpenStore(cfg.Dir)
	if err != nil {
		return nil, nil, nil, err
	}
	file, err := dirFile(cfg.Dir, sessionsKey)
	if err != nil {
		return nil, nil, nil, err
	}
	sessions, err := openSessionList(file)
	if err != nil {
		return nil, nil, nil, err
	}
	key, err := LoadKey(cfg.Dir)
	return store, sessions, key, err
}

// NewService opens the user management with its data in cfg.Dir or cfg.Bucket; empty settings get their defaults.
func NewService(cfg Config) (*Service, error) {
	if cfg.Dir == "" && cfg.Bucket == nil {
		return nil, errors.New("auth: dir is required")
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = 12 * time.Hour
	}
	if cfg.SessionIdle <= 0 {
		cfg.SessionIdle = min(time.Hour, cfg.SessionTTL)
	}
	if cfg.SessionIdle > cfg.SessionTTL {
		return nil, fmt.Errorf("auth: the time without a request (%s) is longer than a session lasts (%s), so it "+
			"would end none", cfg.SessionIdle, cfg.SessionTTL)
	}
	if cfg.TokenTTL == 0 {
		cfg.TokenTTL = 365 * 24 * time.Hour
	}
	if cfg.TokenTTL < 24*time.Hour {
		return nil, fmt.Errorf("auth: an API token lasts at least a day, not %s", cfg.TokenTTL)
	}
	if cfg.CookieSecure == "" {
		cfg.CookieSecure = "auto"
	}
	if cfg.CookieSecure != "auto" && cfg.CookieSecure != "always" && cfg.CookieSecure != "never" {
		return nil, fmt.Errorf("auth: cookie_secure must be auto, always or never, got %q", cfg.CookieSecure)
	}
	switch cfg.SecondFactor {
	case "":
		cfg.SecondFactor = SecondFactorOptional
	case SecondFactorOptional, SecondFactorRequired, SecondFactorOff:
	default:
		return nil, fmt.Errorf("auth: second_factor must be optional, required or off, got %q", cfg.SecondFactor)
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	store, sessions, key, err := openData(cfg)
	if err != nil {
		return nil, err
	}
	store.Audit = cfg.Audit
	sess, err := NewSessions(key, cfg.SessionTTL, cfg.CookieSecure, cfg.TrustForwarded, cfg.Now)
	if err != nil {
		return nil, err
	}
	service := &Service{
		Store:          store,
		Sessions:       sess,
		Throttle:       NewThrottle(cfg.Now),
		sessions:       sessions,
		idle:           cfg.SessionIdle,
		tokens:         !cfg.NoTokens,
		tokenTTL:       cfg.TokenTTL,
		tokenThrottle:  NewThrottle(cfg.Now),
		audit:          cfg.Audit,
		log:            cfg.Log,
		now:            cfg.Now,
		trustForwarded: cfg.TrustForwarded,
		secondFactor:   cfg.SecondFactor,
		policy:         cfg.Policy,
	}
	service.providers = []Provider{passwordProvider{service}, passkeyProvider{service}}
	if store.Count() == 0 {
		b := make([]byte, 24)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		service.setupToken = base64.RawURLEncoding.EncodeToString(b)
	}
	return service, nil
}

// ClientIP returns the address of the client. Behind a trusted proxy the last X-Forwarded-For entry counts
// (the proxy itself appended it); the earlier ones come from the client and can be forged.
func ClientIP(r *http.Request, trustForwarded bool) string {
	if trustForwarded {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// Authenticate returns who makes the request: a script with an API token (Authorization: Bearer, under APIPath only;
// see tokens.go), an agent with an access token of OAuth (at the MCP server only, see oauth.go), or a person in a
// session (see sessionOf). Roles and groups always come from the current account and
// groups (see Memberships), so a change takes effect at once.
func (s *Service) Authenticate(r *http.Request) *authz.Principal {
	if value, ok := bearer(r); ok {
		if !strings.HasPrefix(r.URL.Path, APIPath) {
			return nil
		}
		if strings.HasPrefix(value, accessPrefix) { // an agent connected through OAuth (see oauth.go)
			return s.accessOf(r, value)
		}
		return s.tokenOf(r, value)
	}
	return s.sessionOf(r)
}

// sessionOf evaluates the session cookie: its session must be in the list of the sessions, not idle for longer than
// Config.SessionIdle, and of the account as it is now (the epoch, see User.Epoch). What the account itself changes (its
// password, its second factors, its sessions and tokens) only a session changes, never a token.
func (s *Service) sessionOf(r *http.Request) *authz.Principal {
	cookie, id, ok := s.Sessions.readCookie(r)
	if !ok {
		return nil
	}
	user, ok := s.Store.GetByID(cookie.User)
	if !ok || user.Disabled || user.Epoch != cookie.Epoch {
		return nil
	}
	session, ok := s.sessions.get(id)
	now := s.now()
	if !ok || session.User != user.ID || s.ending(session, user, now) != "" {
		return nil
	}
	if err := s.sessions.seen(session, now, ClientIP(r, s.trustForwarded)); err != nil {
		s.log.Warn("the last request of a session could not be noted", "user", user.Username, "err", err)
	}
	groups, roles := s.Memberships(user)
	return &authz.Principal{
		User:               user.Username,
		Name:               user.Name(),
		Roles:              roles,
		Groups:             groups,
		Source:             "local",
		Via:                session.Via,
		Session:            id,
		Factors:            session.Factors(),
		MustChangePassword: user.MustChangePassword,
	}
}

// The reasons a session ends without its sign-out (Details "reason" of audit.ActionSessionEnd).
const (
	EndedByPerson = "ended"   // somebody ended it: the person in another session, or an administrator
	EndedIdle     = "idle"    // no request for longer than Config.SessionIdle
	EndedExpired  = "expired" // Config.SessionTTL has passed since the sign-in
	EndedAccount  = "account" // the account was deleted or locked, or its epoch rose (a new password, say)
)

// ending says why the session of the account (nil: there is none any longer) ends at now; "" while it goes on.
func (s *Service) ending(session Session, user *User, now time.Time) string {
	switch {
	case user == nil || user.Disabled || user.Epoch != session.Epoch:
		return EndedAccount
	case !now.Before(session.Expires):
		return EndedExpired
	case now.Sub(session.Seen) >= s.idle:
		return EndedIdle
	}
	return ""
}

// Logout ends the session of the request: it is taken out of the list, so its cookie signs nobody in afterwards, even
// if somebody copied it. The other sessions of the account go on (see EndSessions).
func (s *Service) Logout(r *http.Request) {
	principal := s.sessionOf(r)
	if principal == nil {
		return
	}
	ctx := audit.WithActor(r.Context(), s.actorOf(r, principal, ""))
	if err := audit.Record(ctx, s.audit, audit.Event{
		Action: audit.ActionLogout, Target: map[string]string{"user": principal.User, "session": principal.Session},
		Result: audit.ResultOK,
	}); err != nil {
		s.log.ErrorContext(ctx, "audit: the sign-out could not be recorded", "user", principal.User, "err", err)
	}
	if _, err := s.sessions.remove(func(session Session) bool { return session.ID == principal.Session }); err != nil {
		s.log.Error("logout could not end the session", "user", principal.User, "err", err)
		return
	}
	s.log.Info("logout", "user", principal.User)
}

// ErrNoSession means the account has no session of that ID.
var ErrNoSession = errors.New("there is no such session")

// SessionsOf returns the sessions of the account that are running, the one begun last first.
func (s *Service) SessionsOf(username string) ([]Session, error) {
	user, ok := s.Store.Get(username)
	if !ok {
		return nil, ErrNotFound
	}
	now := s.now()
	return slices.DeleteFunc(s.sessions.of(user.ID), func(session Session) bool {
		return s.ending(session, user, now) != ""
	}), nil
}

// EndSessions ends sessions of the account: the one of the ID, or with id "" all of them but keep (the session the
// person makes the request in, or ""). Each end is recorded first (audit.ActionSessionEnd, reason EndedByPerson, the
// actor of ctx), and one that cannot be recorded does not happen. It returns how many it ended; ErrNoSession where
// the session of the ID is none of the account's.
func (s *Service) EndSessions(ctx context.Context, username, id, keep string) (int, error) {
	user, ok := s.Store.Get(username)
	if !ok {
		return 0, ErrNotFound
	}
	var ending []Session
	for _, session := range s.sessions.of(user.ID) {
		if id == "" && session.ID != keep || id != "" && session.ID == id {
			ending = append(ending, session)
		}
	}
	if id != "" && len(ending) == 0 {
		return 0, ErrNoSession
	}
	ended := map[string]bool{}
	for _, session := range ending {
		if err := s.recordEnd(ctx, user.Username, session, EndedByPerson); err != nil {
			return len(ended), err
		}
		ended[session.ID] = true
	}
	if _, err := s.sessions.remove(func(session Session) bool { return ended[session.ID] }); err != nil {
		return 0, err
	}
	if len(ended) > 0 {
		s.log.InfoContext(ctx, "sessions ended", "user", user.Username, "count", len(ended))
	}
	return len(ended), nil
}

// recordEnd records that the session of the account ends for the reason.
func (s *Service) recordEnd(ctx context.Context, username string, session Session, reason string) error {
	return audit.Record(ctx, s.audit, audit.Event{
		Action: audit.ActionSessionEnd, Target: map[string]string{"user": username, "session": session.ID},
		Result:  audit.ResultOK,
		Details: map[string]any{"reason": reason, "seen": session.Seen.UTC().Format(time.RFC3339)},
	})
}

// Sweep takes the sessions out of the list that have ended by themselves (see ending): idle, expired, or of an account
// that changed. Each is recorded as ended by the server; one that cannot be recorded has ended all the same, and the
// log says so.
func (s *Service) Sweep(ctx context.Context) {
	now := s.now()
	users := map[string]*User{}
	for _, user := range s.Store.List() {
		users[user.ID] = user
	}
	reasons := map[string]string{}
	removed, err := s.sessions.remove(func(session Session) bool {
		reasons[session.ID] = s.ending(session, users[session.User], now)
		return reasons[session.ID] != ""
	})
	if err != nil {
		s.log.ErrorContext(ctx, "the sessions that ended could not be taken out of the list", "err", err)
		return
	}
	ctx = audit.WithActor(ctx, audit.Server())
	for _, session := range removed {
		username := session.User
		if user := users[session.User]; user != nil {
			username = user.Username
		}
		if err := s.recordEnd(ctx, username, session, reasons[session.ID]); err != nil {
			s.log.ErrorContext(ctx, "audit: the end of a session could not be recorded", "user", username,
				"session", session.ID, "reason", reasons[session.ID], "err", err)
		}
	}
}

// Run sweeps the list of the sessions every minute (see Sweep), until ctx ends.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(seenStep)
	defer ticker.Stop()
	for {
		s.Sweep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) setPassword(
	ctx context.Context, username, password string, mustChange bool, actor string,
) (*User, error) {
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	user, err := s.Store.Update(ctx, username, func(x *User) error {
		x.PasswordHash, x.MustChangePassword = hash, mustChange
		x.Epoch++ // all previous sessions expire
		return nil
	})
	if err == nil {
		s.log.Info("password changed", "user", username, "by", actor, "must_change", mustChange)
	}
	return user, err
}

// ---- Management (UI and terminal) --------------------------------------------------------------------

// NewUser describes an account to be created (see CreateUser).
type NewUser struct {
	Username, DisplayName string
	Email                 string
	Roles                 []string
	Groups                []string // the groups an administrator puts it in
	Password              string   // empty: a one-time password is generated
	// the user has to change the password at the first login (always the case for a generated password)
	MustChange bool
	// Provider: the account signs in through this provider (its name in authz.providers) instead of with a password.
	// It is an invitation: the first sign-in with the e-mail address links the account. Without a username the name
	// comes from the address.
	Provider string
}

// CreateUser creates an account. If a one-time password was generated it is returned (and stored nowhere else).
func (s *Service) CreateUser(ctx context.Context, actor string, in NewUser) (*User, string, error) {
	user := User{
		Username:    NormalizeUsername(in.Username),
		DisplayName: strings.TrimSpace(in.DisplayName),
		Email:       NormalizeEmail(in.Email),
		Roles:       in.Roles,
		Groups:      in.Groups,
	}
	temp := ""
	if in.Provider != "" && in.Provider != PasswordProvider {
		if user.Email == "" {
			return nil, "", fmt.Errorf(
				"%w: an account that signs in through a provider needs an e-mail address",
				ErrInvalid,
			)
		}
		user.Identities = []Identity{{Provider: in.Provider}}
	} else {
		password := in.Password
		if password == "" {
			password = GeneratePassword()
			temp, in.MustChange = password, true
		} else if err := CheckPassword(user.Username, password); err != nil {
			return nil, "", err
		}
		hash, err := HashPassword(password)
		if err != nil {
			return nil, "", err
		}
		user.PasswordHash, user.MustChangePassword = hash, in.MustChange
	}
	var created *User
	var err error
	if user.Username == "" && len(user.Identities) > 0 {
		created, err = s.createNamedAfter(ctx, user.Email, user)
	} else {
		created, err = s.Store.Create(ctx, user)
	}
	if err != nil {
		return nil, "", err
	}
	s.log.Info("user created", "user", created.Username, "by", actor, "roles", in.Roles, "via", in.Provider)
	return created, temp, nil
}

// UserUpdate holds the changes to an account; nil fields stay as they are (see UpdateUser).
type UserUpdate struct {
	DisplayName *string
	Email       *string
	Roles       *[]string
	// Groups: the groups an administrator puts the account in; those of providers stay.
	Groups   *[]string
	Disabled *bool
	// Providers: the providers the account may sign in through. A new one is an invitation (see NewUser.Provider);
	// one that is left out loses its link, and the sessions of the account end.
	Providers *[]string
}

// UpdateUser changes display name, e-mail address, roles, groups, lock or the providers. One's own account can neither
// be locked nor lose its admin role.
func (s *Service) UpdateUser(ctx context.Context, actor, username string, up UserUpdate) (*User, error) {
	self := actor != "" && NormalizeUsername(actor) == NormalizeUsername(username)
	user, err := s.Store.update(ctx, actor, username, func(x *User, _ *state) error {
		if up.DisplayName != nil {
			x.DisplayName = strings.TrimSpace(*up.DisplayName)
		}
		if up.Email != nil {
			x.Email = NormalizeEmail(*up.Email)
		}
		if up.Providers != nil {
			setProviders(x, *up.Providers)
		}
		if up.Roles != nil {
			x.Roles = append([]string{}, *up.Roles...)
		}
		if up.Groups != nil {
			x.Groups = append([]string{}, *up.Groups...)
		}
		if up.Disabled != nil && *up.Disabled != x.Disabled {
			if self && *up.Disabled {
				return ErrSelf
			}
			x.Disabled = *up.Disabled
			if x.Disabled {
				x.Epoch++ // laufende Sitzungen enden sofort
			}
		}
		return nil
	})
	if err == nil {
		s.log.Info(
			"user updated",
			"user", username,
			"by", actor,
			"roles", user.Roles,
			"groups", user.Groups,
			"disabled", user.Disabled,
			"email", user.Email,
			"identities", len(user.Identities),
		)
	}
	return user, err
}

// setProviders keeps the links of the account to the providers named, invites it for the new ones and takes the others
// away, which ends its sessions and the account leaves their groups.
func setProviders(user *User, names []string) {
	user.Claimed = slices.DeleteFunc(user.Claimed, func(c Claim) bool { return !slices.Contains(names, c.Provider) })
	want := map[string]bool{}
	for _, name := range names {
		want[name] = true
	}
	var kept []Identity
	for _, id := range user.Identities {
		if want[id.Provider] {
			kept = append(kept, id)
			delete(want, id.Provider)
		} else {
			user.Epoch++ // a session through the provider that was taken away ends
		}
	}
	for _, name := range names {
		if want[name] {
			kept = append(kept, Identity{Provider: name})
			delete(want, name)
		}
	}
	user.Identities = kept
}

// ResetPassword sets a one-time password (the user has to change it at the next login) and ends running sessions.
func (s *Service) ResetPassword(ctx context.Context, actor, username string) (string, error) {
	temp := GeneratePassword()
	if _, err := s.setPassword(ctx, username, temp, true, actor); err != nil {
		return "", err
	}
	return temp, nil
}

// SetPassword sets a password chosen by the administrator (terminal: "camus user passwd").
func (s *Service) SetPassword(ctx context.Context, actor, username, password string, mustChange bool) error {
	if err := CheckPassword(NormalizeUsername(username), password); err != nil {
		return err
	}
	_, err := s.setPassword(ctx, username, password, mustChange, actor)
	return err
}

// DeleteUser deletes an account. One's own account cannot be deleted.
func (s *Service) DeleteUser(ctx context.Context, actor, username string) error {
	if actor != "" && NormalizeUsername(actor) == NormalizeUsername(username) {
		return ErrSelf
	}
	err := s.Store.Delete(ctx, username)
	if err == nil {
		s.log.Info("user deleted", "user", username, "by", actor)
	}
	return err
}

// ---- First setup -----------------------------------------------------------------------------------------

// SetupRequired reports whether there is no account yet.
func (s *Service) SetupRequired() bool { return s.Store.Count() == 0 }

// SetupToken is the one-time key for the first-time setup (empty as soon as accounts exist). The server writes it to
// the log at start: whoever operates the server can create the first administrator, nobody else.
func (s *Service) SetupToken() string {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if !s.SetupRequired() {
		s.setupToken = ""
	}
	return s.setupToken
}

// CompleteSetup creates the first administrator.
func (s *Service) CompleteSetup(r *http.Request, token, username, display, password string) (*User, error) {
	ip := ClientIP(r, s.trustForwarded)
	if wait, ok := s.Throttle.Check(r.Context(), "setup", ip); !ok {
		return nil, &ThrottledError{RetryAfter: wait}
	}
	want := s.SetupToken()
	if want == "" {
		return nil, ErrSetupDone
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(want)) != 1 {
		s.Throttle.Fail(r.Context(), "setup", ip)
		s.log.Warn("setup with a wrong token", "ip", ip)
		return nil, ErrSetupToken
	}
	user, _, err := s.CreateUser(
		audit.WithActor(r.Context(), s.actorOf(r, nil, audit.ViaSetup)),
		"setup",
		NewUser{Username: username, DisplayName: display, Roles: []string{"admin"}, Password: password},
	)
	if err != nil {
		return nil, err
	}
	s.setupMu.Lock()
	s.setupToken = ""
	s.setupMu.Unlock()
	s.log.Info("first administrator created", "user", user.Username, "ip", ip)
	return user, nil
}

// Bootstrap creates the first administrator from environment variables (containers, automation) if there is no account
// yet.
func (s *Service) Bootstrap(ctx context.Context, username, password string) error {
	if username == "" || !s.SetupRequired() {
		return nil
	}
	admin := NewUser{Username: username, Roles: []string{"admin"}, Password: password}
	_, _, err := s.CreateUser(ctx, "bootstrap", admin)
	if err != nil {
		return fmt.Errorf("CAMUS_ADMIN_USER/CAMUS_ADMIN_PASSWORD: %w", err)
	}
	s.setupMu.Lock()
	s.setupToken = ""
	s.setupMu.Unlock()
	return nil
}

// SessionView is a session as the UI shows it.
type SessionView struct {
	ID    string `json:"id"`
	Via   string `json:"via"`   // password, passkey or the name of a provider
	Title string `json:"title"` // of the way of signing in
	MFA   bool   `json:"mfa"`
	// Started: the sign-in; Seen: the last request (to the minute); Ends: when it ends unless there is a request
	// before (Seen and the time without a request, at the latest Expires).
	Started time.Time `json:"started"`
	Seen    time.Time `json:"seen"`
	Ends    time.Time `json:"ends"`
	Expires time.Time `json:"expires"`
	IP      string    `json:"ip"`      // of the sign-in
	SeenIP  string    `json:"seen_ip"` // of the last request
	Agent   string    `json:"agent"`   // the browser of the sign-in (its User-Agent)
	Current bool      `json:"current"` // the session the request was made in
}

// SessionViews returns the sessions of the account as the UI shows them; current is the session of the request.
func (s *Service) SessionViews(username, current string) ([]SessionView, error) {
	sessions, err := s.SessionsOf(username)
	if err != nil {
		return nil, err
	}
	out := make([]SessionView, 0, len(sessions))
	for _, session := range sessions {
		view := SessionView{
			ID: session.ID, Via: session.Via, Title: session.Via, MFA: session.MFA,
			Started: session.Started, Seen: session.Seen, Expires: session.Expires,
			Ends: session.Seen.Add(s.idle), IP: session.IP, SeenIP: session.SeenIP, Agent: session.Agent,
			Current: session.ID == current,
		}
		if view.Ends.After(session.Expires) {
			view.Ends = session.Expires
		}
		if info, ok := s.ProviderInfo(session.Via); ok {
			view.Title = info.Title
		}
		out = append(out, view)
	}
	return out, nil
}
