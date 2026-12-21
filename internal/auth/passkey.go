package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/webauthn"
)

// Passkeys (WebAuthn, see internal/webauthn): a key pair that a device of the person makes for the address of Camus and
// keeps for them, in a security key, in the keychain of their phone or computer, or in their password manager; the
// device asks for their PIN, fingerprint or face before it signs. A passkey signs an account in on its own, without its
// password (PasskeyProvider), and it is a second factor of the password as an app is. It cannot be phished: the
// browser gives it only to the address it was made for, so a sign-in with one is authz.PhishingResistant, and with one
// that never leaves its device (a security key, say, not synced) authz.DeviceBound. An account adds its passkeys in its
// account page, which its password confirms, or at its sign-in where it needs a second factor and has none that counts;
// it removes them there too, and an administrator takes them away with its app (ResetSecondFactor).

// PasskeyProvider is the name of the way of signing in with a passkey alone.
const PasskeyProvider = "passkey"

const (
	// the purposes of the sealed states of the ceremonies (see Sessions.SealValue)
	purposePasskey          = "passkey"             // a sign-in with a passkey alone
	purposePasskeySecond    = "passkey-second"      // a passkey as the second factor of the password
	purposePasskeyNewSignIn = "passkey-new-sign-in" // a passkey added at a sign-in whose password was right
	purposePasskeyNew       = "passkey-new"         // a passkey added in the account page
	// maxPasskeys: how many passkeys an account has at most; maxPasskeyName: how long the name of one is at most.
	maxPasskeys    = 20
	maxPasskeyName = 64
	// rpName is what the devices show the passkeys of Camus under, with the name of the account.
	rpName = "Camus"
	// answerLimit: how large the answer of a browser to a ceremony may be.
	answerLimit = 64 << 10
)

// Errors of the passkeys.
var (
	// ErrPasskeySynced: the account needs a passkey that never leaves its device, and the new one is synced.
	ErrPasskeySynced = errors.New("the account needs a passkey that is not synced")
	// ErrNoPasskey: the account has no passkey of that ID.
	ErrNoPasskey = errors.New("no such passkey")
	// ErrTooManyPasskeys: the account has as many passkeys as it may.
	ErrTooManyPasskeys = errors.New("too many passkeys")
	// errPasskeyCopied: the counter of signatures of the passkey went back, so it may have been copied.
	errPasskeyCopied = fmt.Errorf("%w: its counter of signatures went back, so it may have been copied",
		webauthn.ErrPasskey)
)

// PasskeyRequest asks the browser for a passkey (navigator.credentials.get): the options of WebAuthn, and the sealed
// state of the ceremony its answer goes back with.
type PasskeyRequest struct {
	Token   string                  `json:"token"`
	Options webauthn.RequestOptions `json:"options"`
}

// PasskeyCreation asks the browser to make a passkey (navigator.credentials.create): the options of WebAuthn, and the
// sealed state of the ceremony its answer goes back with.
type PasskeyCreation struct {
	Token   string                   `json:"token"`
	Options webauthn.CreationOptions `json:"options"`
}

// spentChallenges keeps the challenges the browsers answered until their ceremonies expire: none counts twice.
type spentChallenges struct {
	mu    sync.Mutex
	until map[string]time.Time
}

// spend takes the challenge as answered; false where it was before.
func (c *spentChallenges) spend(challenge string, now time.Time) bool {
	return c.spendUntil(challenge, now, now.Add(webauthn.Timeout))
}

// spendUntil takes the value as used, until it would count no more anyway; false where it was used before.
func (c *spentChallenges) spendUntil(challenge string, now, until time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.until == nil {
		c.until = map[string]time.Time{}
	}
	for spent, until := range c.until {
		if now.After(until) {
			delete(c.until, spent)
		}
	}
	if _, spent := c.until[challenge]; spent {
		return false
	}
	c.until[challenge] = until
	return true
}

// newPending begins a ceremony for the browser of r, for the account (nil: a sign-in with a passkey alone).
func (s *Service) newPending(r *http.Request, user *User) (webauthn.Pending, error) {
	pending, err := webauthn.Begin(s.Origin(r))
	if err == nil && user != nil {
		pending.User, pending.Epoch = user.ID, user.Epoch
	}
	return pending, err
}

// passkeyRequest asks the browser of r for a passkey, sealed for the purpose: one of keys, or, without, any of the
// person for this host.
func (s *Service) passkeyRequest(r *http.Request, purpose string, user *User, keys []Passkey) (PasskeyRequest, error) {
	pending, err := s.newPending(r, user)
	if err != nil {
		return PasskeyRequest{}, err
	}
	token, err := s.Sessions.SealValue(purpose, pending, webauthn.Timeout)
	if err != nil {
		return PasskeyRequest{}, err
	}
	return PasskeyRequest{Token: token, Options: pending.Request(refsOf(keys))}, nil
}

// passkeyCreation asks the browser of r to make a passkey for the account, sealed for the purpose; deviceBound: one
// that never leaves its device.
func (s *Service) passkeyCreation(
	r *http.Request, purpose string, user *User, deviceBound bool,
) (PasskeyCreation, error) {
	pending, err := s.newPending(r, user)
	if err != nil {
		return PasskeyCreation{}, err
	}
	token, err := s.Sessions.SealValue(purpose, pending, webauthn.Timeout)
	if err != nil {
		return PasskeyCreation{}, err
	}
	// the handle of the account is its ID, which says nothing about the person; the passkeys of the account are made
	// once only
	options := pending.Creation(rpName, webauthn.User{
		ID: webauthn.Encoding.EncodeToString([]byte(user.ID)), Name: user.Username, DisplayName: user.Name(),
	}, refsOf(user.Passkeys))
	if deviceBound {
		options.Hints = []string{"security-key"}
	}
	return PasskeyCreation{Token: token, Options: options}, nil
}

func refsOf(keys []Passkey) []webauthn.CredentialRef {
	refs := make([]webauthn.CredentialRef, 0, len(keys))
	for _, key := range keys {
		refs = append(refs, webauthn.Ref(key.ID, key.Transports))
	}
	return refs
}

// passkeysFor returns the passkeys of the account that make a sign-in as strong as need: for authz.DeviceBound those
// that are not synced, otherwise all.
func passkeysFor(user *User, need authz.Strength) []Passkey {
	if need < authz.DeviceBound {
		return user.Passkeys
	}
	return slices.DeleteFunc(slices.Clone(user.Passkeys), func(key Passkey) bool { return key.Synced })
}

// passkeyFactors returns the factors of a sign-in with a passkey, synced or not, and, with password, the password
// before it.
func passkeyFactors(synced, password bool) authz.Factors {
	method, level := MethodHardwareKey, authz.LevelPhishingResistantHardware
	if synced {
		method, level = MethodSoftwareKey, authz.LevelPhishingResistant
	}
	methods := []string{method}
	if password {
		methods = []string{MethodPassword, method}
	}
	return authz.Factors{Methods: methods, Level: level, MFA: true}
}

// BeginPasskeySignIn begins a sign-in with a passkey alone: the browser asks the person for any passkey of theirs for
// this host.
func (s *Service) BeginPasskeySignIn(r *http.Request) (PasskeyRequest, error) {
	return s.passkeyRequest(r, purposePasskey, nil, nil)
}

// PasskeySignIn ends a sign-in with a passkey alone with the answer of the browser, whose passkey names the account. It
// returns the account and the factors of the sign-in. A passkey that is no account's, or whose answer is wrong, is
// ErrInvalidCredentials, and too many of them from an address are throttled.
func (s *Service) PasskeySignIn(r *http.Request, token string, answer webauthn.Answer) (*User, authz.Factors, error) {
	var pending webauthn.Pending
	if !s.Sessions.OpenValue(purposePasskey, token, &pending) || pending.User != "" {
		return nil, authz.Factors{}, ErrSignInExpired
	}
	ip := ClientIP(r, s.trustForwarded)
	ctx := audit.WithActor(r.Context(), s.actorOf(r, nil, PasskeyProvider))
	r = r.WithContext(ctx)
	user, found := s.Store.GetByPasskey(answer.ID)
	account := ""
	if found {
		account = user.Username
	}
	if wait, ok := s.Throttle.Check(ctx, PasskeyProvider, ip); !ok {
		s.log.WarnContext(ctx, "login throttled", "user", account, "ip", ip, "via", PasskeyProvider)
		countLogin(ctx, PasskeyProvider, loginThrottled)
		s.refused(r, PasskeyProvider, audit.ResultDenied, refusedThrottled, account)
		return nil, authz.Factors{}, &ThrottledError{RetryAfter: wait}
	}
	fail := func(why, reason string) (*User, authz.Factors, error) {
		s.Throttle.Fail(ctx, PasskeyProvider, ip)
		s.log.WarnContext(ctx, "login failed", "user", account, "ip", ip, "via", PasskeyProvider, "reason", why)
		countLogin(ctx, PasskeyProvider, loginFailed)
		s.refused(r, PasskeyProvider, audit.ResultDenied, reason, account)
		return nil, authz.Factors{}, ErrInvalidCredentials
	}
	switch {
	case !found:
		return fail("unknown passkey", refusedPasskey)
	case user.Disabled:
		return fail("account disabled", refusedLocked)
	}
	factors, err := s.usePasskey(ctx, user, pending, answer, false)
	switch {
	case errors.Is(err, errPasskeyCopied):
		return fail(err.Error(), refusedPasskeyCopied)
	case errors.Is(err, webauthn.ErrPasskey):
		return fail(err.Error(), refusedPasskey)
	case err != nil:
		return nil, authz.Factors{}, err
	}
	s.Throttle.Success(ctx, PasskeyProvider, ip)
	s.log.InfoContext(ctx, "login", "user", user.Username, "via", PasskeyProvider, "ip", ip, "amr", factors.Methods)
	countLogin(ctx, PasskeyProvider, loginSucceeded)
	updated, _ := s.Store.GetByID(user.ID)
	if updated == nil {
		updated = user
	}
	return updated, factors, nil
}

// PasskeySecondFactor ends a sign-in whose password was right (see Login) with the answer of one of the passkeys of
// the account. It returns the account and the factors of the sign-in.
func (s *Service) PasskeySecondFactor(
	r *http.Request, token string, answer webauthn.Answer,
) (*User, authz.Factors, error) {
	user, pending, err := s.pendingSignIn(purposePasskeySecond, token)
	if err != nil {
		return nil, authz.Factors{}, err
	}
	ctx := audit.WithActor(r.Context(), s.actorOf(r, nil, PasswordProvider))
	r = r.WithContext(ctx)
	attempt, err := s.tryCode(r, user.Username)
	if err != nil {
		return nil, authz.Factors{}, err
	}
	factors, err := s.usePasskey(ctx, user, pending, answer, true)
	if err != nil {
		return nil, authz.Factors{}, s.failedPasskey(r, user.Username, attempt, err)
	}
	attempt.Succeeded(ctx)
	s.log.InfoContext(ctx, "login", "user", user.Username, "via", PasswordProvider, "ip",
		ClientIP(r, s.trustForwarded), "amr", factors.Methods)
	countLogin(ctx, PasswordProvider, loginSucceeded)
	updated, _ := s.Store.GetByID(user.ID)
	if updated == nil {
		updated = user
	}
	return updated, factors, nil
}

// AddPasskeyAtSignIn ends a sign-in whose password was right and whose account sets up its second factor now with a
// new passkey (see Login), named name: it adds the passkey, which signs in. It returns the account and the factors of
// the sign-in.
func (s *Service) AddPasskeyAtSignIn(
	r *http.Request, token string, answer webauthn.Answer, name string,
) (*User, authz.Factors, error) {
	user, pending, err := s.pendingSignIn(purposePasskeyNewSignIn, token)
	if err != nil {
		return nil, authz.Factors{}, err
	}
	ctx := audit.WithActor(r.Context(), s.actorOf(r, nil, PasswordProvider))
	r = r.WithContext(ctx)
	attempt, err := s.tryCode(r, user.Username)
	if err != nil {
		return nil, authz.Factors{}, err
	}
	updated, key, err := s.addPasskey(ctx, user, pending, answer, name, true)
	if err != nil {
		return nil, authz.Factors{}, s.failedPasskey(r, user.Username, attempt, err)
	}
	attempt.Succeeded(ctx)
	factors := passkeyFactors(key.Synced, true)
	s.log.InfoContext(ctx, "passkey added", "user", user.Username)
	s.log.InfoContext(ctx, "login", "user", user.Username, "via", PasswordProvider, "ip",
		ClientIP(r, s.trustForwarded), "amr", factors.Methods)
	countLogin(ctx, PasswordProvider, loginSucceeded)
	return updated, factors, nil
}

// pendingSignIn opens the sealed state of a sign-in whose password was right and that waits for a passkey: the account
// and the ceremony, as long as neither expired.
func (s *Service) pendingSignIn(purpose, token string) (*User, webauthn.Pending, error) {
	var pending webauthn.Pending
	if !s.Sessions.OpenValue(purpose, token, &pending) || pending.User == "" {
		return nil, webauthn.Pending{}, ErrSignInExpired
	}
	user, ok := s.Store.GetByID(pending.User)
	if !ok || user.Disabled || user.Epoch != pending.Epoch || !user.HasPassword() {
		return nil, webauthn.Pending{}, ErrSignInExpired
	}
	return user, pending, nil
}

// BeginPasskey begins to add a passkey to the account in its account page, which its current password confirms.
func (s *Service) BeginPasskey(r *http.Request, username, current string) (PasskeyCreation, error) {
	if s.secondFactor == SecondFactorOff {
		return PasskeyCreation{}, ErrSecondFactorOff
	}
	user, err := s.checkCurrentPassword(r, username, current)
	if err != nil {
		return PasskeyCreation{}, err
	}
	if len(user.Passkeys) >= maxPasskeys {
		return PasskeyCreation{}, ErrTooManyPasskeys
	}
	return s.passkeyCreation(r, purposePasskeyNew, user, s.PasswordNeeds(user) >= authz.DeviceBound)
}

// AddPasskey ends adding a passkey in the account page with the answer of the browser, named name.
func (s *Service) AddPasskey(r *http.Request, username, token string, answer webauthn.Answer, name string) error {
	var pending webauthn.Pending
	user, ok := s.Store.Get(username)
	if !s.Sessions.OpenValue(purposePasskeyNew, token, &pending) || !ok || pending.User != user.ID ||
		pending.Epoch != user.Epoch {
		return ErrSignInExpired
	}
	if _, _, err := s.addPasskey(r.Context(), user, pending, answer, name, false); err != nil {
		return err
	}
	s.log.InfoContext(r.Context(), "passkey added", "user", user.Username)
	return nil
}

// RemovePasskey takes the passkey of the ID away from the account, which its current password confirms (account page),
// unless it is the last second factor of an account that needs one.
func (s *Service) RemovePasskey(r *http.Request, username, id, current string) error {
	user, err := s.checkCurrentPassword(r, username, current)
	if err != nil {
		return err
	}
	need := s.PasswordNeeds(user) // read before the lock of the store, which it takes as well
	_, err = s.Store.Update(r.Context(), user.Username, func(x *User) error {
		before := x.clone()
		at := slices.IndexFunc(x.Passkeys, func(key Passkey) bool { return key.ID == id })
		if at < 0 {
			return ErrNoPasskey
		}
		x.Passkeys = slices.Delete(x.Passkeys, at, at+1)
		return keepsSecondFactor(need, before, x)
	})
	if err == nil {
		s.log.InfoContext(r.Context(), "passkey removed", "user", user.Username, "by", user.Username)
	}
	return err
}

// usePasskey checks the answer of a passkey of the account to the ceremony of pending, and takes it as used: it keeps
// the counter of signatures, when the passkey was used, and the time of the last sign-in. It returns the factors of the
// sign-in; password: the password was right before. An answer that is not right is webauthn.ErrPasskey
// (errPasskeyCopied for a counter that went back), and nothing is written. The check happens under the lock of the
// store, so that two answers at the same time cannot both pass the counter.
func (s *Service) usePasskey(
	ctx context.Context, user *User, pending webauthn.Pending, answer webauthn.Answer, password bool,
) (authz.Factors, error) {
	check, ok := pending.Ceremony()
	now := s.now()
	if !ok || !s.spent.spend(pending.Challenge, now) {
		return authz.Factors{}, ErrSignInExpired
	}
	var factors authz.Factors
	_, err := s.Store.Update(ctx, user.Username, func(x *User) error {
		at := slices.IndexFunc(x.Passkeys, func(key Passkey) bool { return key.ID == answer.ID })
		if x.ID != user.ID || at < 0 {
			return webauthn.Errorf("the passkey is not one of the account")
		}
		key := &x.Passkeys[at]
		check, ok := check.Only(key.RPID)
		if !ok {
			return webauthn.Errorf("the passkey is for %q", key.RPID)
		}
		switch handle, err := webauthn.Encoding.DecodeString(answer.Response.UserHandle); {
		case err != nil || len(handle) == 0 && !password:
			return webauthn.Errorf("the passkey names no account")
		case len(handle) > 0 && string(handle) != x.ID:
			return webauthn.Errorf("the passkey names another account")
		}
		publicKey, err := webauthn.Encoding.DecodeString(key.PublicKey)
		if err != nil {
			return fmt.Errorf("the public key of the passkey %q: %w", key.ID, err)
		}
		data, err := check.VerifyAssertion(answer, publicKey)
		if err != nil {
			return err
		}
		if data.Synced != key.Synced {
			return webauthn.Errorf("the passkey says it is synced (%v), unlike at its registration", data.Synced)
		}
		if (data.SignCount != 0 || key.SignCount != 0) && data.SignCount <= key.SignCount {
			return fmt.Errorf("%w (%d after %d)", errPasskeyCopied, data.SignCount, key.SignCount)
		}
		key.SignCount, key.LastUsed = data.SignCount, now.UTC()
		x.LastLogin = now.UTC()
		factors = passkeyFactors(key.Synced, password)
		return nil
	})
	return factors, err
}

// addPasskey checks the answer of the browser with a new passkey for the account to the ceremony of pending and adds
// it, named name; signIn: it signs in, so it is the time of the last sign-in. A synced one where the account needs one
// that never leaves its device is ErrPasskeySynced. It returns the account and the passkey.
func (s *Service) addPasskey(
	ctx context.Context, user *User, pending webauthn.Pending, answer webauthn.Answer, name string, signIn bool,
) (*User, Passkey, error) {
	check, ok := pending.Ceremony()
	now := s.now()
	if !ok || !s.spent.spend(pending.Challenge, now) {
		return nil, Passkey{}, ErrSignInExpired
	}
	made, err := check.VerifyRegistration(answer)
	if err != nil {
		return nil, Passkey{}, err
	}
	if made.Synced && s.PasswordNeeds(user) >= authz.DeviceBound {
		return nil, Passkey{}, ErrPasskeySynced
	}
	if name = strings.TrimSpace(name); name == "" {
		name = "Passkey"
	}
	key := Passkey{
		ID: webauthn.Encoding.EncodeToString(made.ID), Name: name,
		PublicKey: webauthn.Encoding.EncodeToString(made.PublicKey),
		RPID:      made.RPID, SignCount: made.SignCount, Synced: made.Synced, Created: now.UTC(),
		Transports: webauthn.KnownTransports(answer.Response.Transports),
	}
	updated, err := s.Store.Update(ctx, user.Username, func(x *User) error {
		if x.ID != user.ID {
			return ErrSignInExpired
		}
		if len(x.Passkeys) >= maxPasskeys {
			return ErrTooManyPasskeys
		}
		x.Passkeys = append(x.Passkeys, key)
		if signIn {
			x.LastLogin = now.UTC()
		}
		return nil
	})
	if err != nil {
		return nil, Passkey{}, err
	}
	return updated, key, nil
}

// failedPasskey counts a wrong answer of a passkey against the account as a wrong code and records it; any other error
// was no attempt, which is withdrawn, and is passed on.
func (s *Service) failedPasskey(r *http.Request, username string, attempt *Attempt, err error) error {
	switch {
	case errors.Is(err, errPasskeyCopied):
		s.failedSecond(r, username, attempt, err.Error(), refusedPasskeyCopied)
	case errors.Is(err, webauthn.ErrPasskey):
		s.failedSecond(r, username, attempt, err.Error(), refusedPasskey)
	default:
		attempt.Withdraw(r.Context())
	}
	return err
}

// passkeyProvider is the way of signing in with a passkey alone, and the endpoints of the passkeys: as the second
// factor of the password, and in the account page.
type passkeyProvider struct{ s *Service }

func (p passkeyProvider) Info() ProviderInfo {
	return ProviderInfo{Name: PasskeyProvider, Kind: KindPasskey, Title: "Passkey"}
}

func (p passkeyProvider) Register(mux *http.ServeMux) {
	answers := func(next http.HandlerFunc) http.HandlerFunc { return p.s.guardedUpTo(answerLimit, next) }
	mux.HandleFunc("POST /_camus/auth/passkey/begin", p.s.guarded(p.begin))
	mux.HandleFunc("POST /_camus/auth/passkey/login", answers(p.login))
	mux.HandleFunc("POST /_camus/auth/passkey/second", answers(p.second))
	mux.HandleFunc("POST /_camus/auth/passkey/second/new", answers(p.secondNew))
	mux.HandleFunc("POST /_camus/auth/passkey/add/begin", p.s.guarded(p.beginAdd))
	mux.HandleFunc("POST /_camus/auth/passkey/add", answers(p.add))
	mux.HandleFunc("POST /_camus/auth/passkey/remove", p.s.guarded(p.remove))
}

// begin begins a sign-in with a passkey alone.
func (p passkeyProvider) begin(w http.ResponseWriter, r *http.Request) {
	request, err := p.s.BeginPasskeySignIn(r)
	if err != nil {
		p.s.log.ErrorContext(r.Context(), "passkey: beginning a sign-in failed", "err", err)
		fail(w, http.StatusInternalServerError, "That did not work.")
		return
	}
	writeJSON(w, http.StatusOK, request)
}

// passkeySignIn is what the page of the sign-in sends with the answer of a passkey.
type passkeySignIn struct {
	Token      string          `json:"token"`
	Credential webauthn.Answer `json:"credential"`
	Name       string          `json:"name"` // of a passkey added now
	Next       string          `json:"next"`
}

// login ends a sign-in with a passkey alone.
func (p passkeyProvider) login(w http.ResponseWriter, r *http.Request) {
	var in passkeySignIn
	if !decode(w, r, &in) {
		return
	}
	user, factors, err := p.s.PasskeySignIn(r, in.Token, in.Credential)
	if !p.signInFailed(w, r, err) {
		p.s.answerSignIn(w, r, user, PasskeyProvider, factors, in.Next, nil)
	}
}

// second ends a sign-in whose password was right with one of the passkeys of the account.
func (p passkeyProvider) second(w http.ResponseWriter, r *http.Request) {
	var in passkeySignIn
	if !decode(w, r, &in) {
		return
	}
	user, factors, err := p.s.PasskeySecondFactor(r, in.Token, in.Credential)
	if !p.signInFailed(w, r, err) {
		p.s.answerSignIn(w, r, user, PasswordProvider, factors, in.Next, nil)
	}
}

// secondNew ends a sign-in whose password was right with a passkey the account adds now.
func (p passkeyProvider) secondNew(w http.ResponseWriter, r *http.Request) {
	var in passkeySignIn
	if !decode(w, r, &in) {
		return
	}
	user, factors, err := p.s.AddPasskeyAtSignIn(r, in.Token, in.Credential, in.Name)
	if !p.signInFailed(w, r, err) {
		p.s.answerSignIn(w, r, user, PasswordProvider, factors, in.Next, nil)
	}
}

// signInFailed answers an error of a sign-in with a passkey; false for none.
func (p passkeyProvider) signInFailed(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case throttled(w, err):
	case errors.Is(err, ErrSignInExpired):
		fail(w, http.StatusUnauthorized, "The sign-in took too long. Please start again.")
	case errors.Is(err, ErrInvalidCredentials), errors.Is(err, webauthn.ErrPasskey):
		fail(w, http.StatusUnauthorized, "The passkey was not accepted.")
	default:
		if !p.passkeyFailed(w, err) {
			p.s.log.ErrorContext(r.Context(), "passkey: the sign-in failed", "err", err)
			fail(w, http.StatusInternalServerError, "That did not work.")
		}
	}
	return true
}

// beginAdd begins to add a passkey in the account page, which the current password confirms.
func (p passkeyProvider) beginAdd(w http.ResponseWriter, r *http.Request) {
	principal, r := passwordProvider(p).signedIn(w, r)
	if principal == nil {
		return
	}
	var in struct{ Password string }
	if !decode(w, r, &in) {
		return
	}
	creation, err := p.s.BeginPasskey(r, principal.User, in.Password)
	if !p.changeFailed(w, r, err) {
		writeJSON(w, http.StatusOK, creation)
	}
}

// add ends adding a passkey in the account page.
func (p passkeyProvider) add(w http.ResponseWriter, r *http.Request) {
	principal, r := passwordProvider(p).signedIn(w, r)
	if principal == nil {
		return
	}
	var in passkeySignIn
	if !decode(w, r, &in) {
		return
	}
	if err := p.s.AddPasskey(r, principal.User, in.Token, in.Credential, in.Name); !p.changeFailed(w, r, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// remove takes a passkey away in the account page, which the current password confirms.
func (p passkeyProvider) remove(w http.ResponseWriter, r *http.Request) {
	principal, r := passwordProvider(p).signedIn(w, r)
	if principal == nil {
		return
	}
	var in struct{ ID, Password string }
	if !decode(w, r, &in) {
		return
	}
	if err := p.s.RemovePasskey(r, principal.User, in.ID, in.Password); !p.changeFailed(w, r, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// changeFailed answers an error of adding or taking away a passkey in the account page; false for none.
func (p passkeyProvider) changeFailed(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrSignInExpired):
		fail(w, http.StatusConflict, "Adding the passkey took too long. Please start again.")
	case errors.Is(err, webauthn.ErrPasskey):
		p.s.log.WarnContext(r.Context(), "passkey: not added", "err", err)
		fail(w, http.StatusUnprocessableEntity, "The passkey was not accepted.")
	case p.passkeyFailed(w, err):
	default:
		passwordProvider(p).secondFactorFailed(w, err)
	}
	return true
}

// passkeyFailed answers the errors only passkeys have; false for another one.
func (p passkeyProvider) passkeyFailed(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, ErrPasskeySynced):
		fail(w, http.StatusUnprocessableEntity,
			"This passkey is synced to other devices. Your account needs one that stays on its device.")
	case errors.Is(err, ErrPasskeyTaken):
		fail(w, http.StatusConflict, "This passkey is added already.")
	case errors.Is(err, ErrTooManyPasskeys):
		fail(w, http.StatusConflict, "An account has at most 20 passkeys.")
	case errors.Is(err, ErrNoPasskey):
		fail(w, http.StatusNotFound, "There is no such passkey.")
	default:
		return false
	}
	return true
}
