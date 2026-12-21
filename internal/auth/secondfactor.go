package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
)

// The second factor of the password: an authenticator app (TOTP, see totp.go), or a passkey (see passkey.go). An
// account sets one up in its account page, or at its sign-in where it needs one and has none (see Config.SecondFactor
// and SignInPolicy); from then on a sign-in with its password needs it as well: a code of the app, or one of the
// recovery codes it got with it, or one of its passkeys. The sign-in happens in two steps: Login checks the password
// and, where a second factor is needed, answers with ErrSecondFactor (or ErrSecondFactorSetup) instead of a session;
// the page of the sign-in then sends the code (SecondFactorLogin) or the answer of the passkey (PasskeySecondFactor)
// with the sealed state of the sign-in. A policy may require a passkey (authz.PhishingResistant): then the app does not
// count. An administrator can take the second factors of an account away, for a phone or a key that was lost.
//
// A provider (Google, the identity management of an organization) asks for its own second factor; whether it did, the
// ID token says (see Person.Factors).

// The settings of the second factor of the password (Config.SecondFactor, authz.local.second_factor).
const (
	SecondFactorOptional = "optional" // whoever wants to adds a passkey or sets up an app (the default)
	SecondFactorRequired = "required" // every account that signs in with its password needs one; it adds one then
	SecondFactorOff      = "off"      // nobody adds one; those added before still count
)

// Errors of the second factor.
var (
	// ErrSecondFactor: the password is right; the sign-in needs the second factor of the account as well, a code of
	// its app or one of its passkeys.
	ErrSecondFactor = errors.New("the sign-in needs the second factor")
	// ErrSecondFactorSetup: the password is right; the account needs a second factor and has none that counts, so it
	// sets one up first.
	ErrSecondFactorSetup = errors.New("the account sets up its second factor first")
	// ErrNoSecondFactor: the account needs a second factor for a session, and the sign-in had none.
	ErrNoSecondFactor = errors.New("the account needs a second factor, and the sign-in had none")
	// ErrSignInExpired: the state of a sign-in that waits for its code is wrong, expired, or the account changed.
	ErrSignInExpired = errors.New("the sign-in took too long")
	// ErrSecondFactorOff: second factors are switched off (see SecondFactorOff).
	ErrSecondFactorOff = errors.New("second factors are switched off")
	// ErrSecondFactorNeeded: the account needs the second factor; another can be set up, but the last that counts
	// cannot be taken away.
	ErrSecondFactorNeeded = errors.New("the account needs its second factor")
)

// A SignInPolicy is the rule of a program about the sessions of the accounts of Camus (see Config.Policy), such as
// that every one needs a second factor.
type SignInPolicy interface {
	// Needs says how strong every sign-in of the account has to be, whatever the way it signs in (see authz.Strength):
	// with authz.TwoFactors its password needs a second factor (which it sets up first), and through a provider the
	// service must say that it asked for one; with authz.PhishingResistant it needs a passkey, and the service must
	// name the level authz.LevelPhishingResistant; with authz.DeviceBound a passkey that is not synced, or the level
	// authz.LevelPhishingResistantHardware.
	Needs(account SignInAccount) authz.Strength
	// TokenRole says whether an API token of the account may have the role (see Token). A token reaches the API
	// without a second factor, so a policy may keep it from the roles of the accounts that need one. A token with a
	// role the policy does not allow it is not made, and one made before counts for nothing.
	TokenRole(account SignInAccount, role string) bool
}

// SignInAccount is what a SignInPolicy knows of an account: its name, and the roles and groups it has now.
type SignInAccount struct {
	Username string
	Roles    []string
	Groups   []string
}

const (
	// codeTTL: how long a sign-in waits for the code of the app; setupTTL: how long setting one up may take.
	codeTTL  = 5 * time.Minute
	setupTTL = 15 * time.Minute
	// the purposes of the sealed states (see Sessions.SealValue)
	purposeSignIn = "second-factor"
	purposeSetup  = "second-factor-setup"
	// issuer is what the apps show the codes of Camus under, with the name of the account and the host.
	issuer = "Camus"
)

// pendingFactor is a sign-in whose password was right and that waits for a code, or an app being set up, sealed in
// the page until the code comes.
type pendingFactor struct {
	User   string `json:"u"` // the ID of the account
	Epoch  int    `json:"v"` // of the account then: a new password or a lock ends the wait
	Secret string `json:"s,omitempty"`
}

// Setup is an app being set up: the secret to type into it, the address it reads from the QR code, the QR code (an
// image in a data URL), and the sealed state that the first code of the app confirms.
type Setup struct {
	Token  string `json:"token"`
	Secret string `json:"secret"`
	URI    string `json:"uri"`
	QR     string `json:"qr"`
}

// SecondFactorStatus is what the account page shows of the second factors of an account.
type SecondFactorStatus struct {
	Setting string `json:"setting"` // see SecondFactorOptional
	// Needs: how strong a sign-in of the account with its password has to be, by the setting or by the policy (see
	// authz.Strength.String).
	Needs    string `json:"needs"`
	Password bool   `json:"password"` // the account signs in with a password, which these are the second factor of
	SetUp    bool   `json:"set_up"`   // the account has an app
	// Since: when the app was set up; RecoveryCodes: how many recovery codes are left.
	Since         *time.Time `json:"since,omitempty"`
	RecoveryCodes int        `json:"recovery_codes"`
	// Passkeys: the passkeys of the account.
	Passkeys []PasskeyStatus `json:"passkeys"`
}

// PasskeyStatus is what the account page shows of a passkey.
type PasskeyStatus struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Synced   bool       `json:"synced"`
	Created  time.Time  `json:"created"`
	LastUsed *time.Time `json:"last_used,omitempty"`
}

// needs says how strong a sign-in of the account through via has to be: with the password, two factors where the
// setting requires them or the account has a second factor (an app, a passkey); through any way, what the policy
// requires.
func (s *Service) needs(user *User, via string) authz.Strength {
	if via != PasswordProvider {
		return s.policyNeeds(user)
	}
	need := s.PasswordNeeds(user)
	if user.SecondFactor != nil || len(user.Passkeys) > 0 {
		need = max(need, authz.TwoFactors)
	}
	return need
}

// PasswordNeeds says how strong a sign-in of the account with its password has to be, whatever second factors it
// has: by the setting and by the policy.
func (s *Service) PasswordNeeds(user *User) authz.Strength {
	need := s.policyNeeds(user)
	if s.secondFactor == SecondFactorRequired {
		need = max(need, authz.TwoFactors)
	}
	return need
}

// policyNeeds says how strong the policy requires every sign-in of the account to be.
func (s *Service) policyNeeds(user *User) authz.Strength {
	if s.policy == nil {
		return authz.OneFactor
	}
	return s.policy.Needs(s.signInAccount(user))
}

// signInAccount is what the policy of the sign-in knows of the account.
func (s *Service) signInAccount(user *User) SignInAccount {
	groups, roles := s.Memberships(user)
	return SignInAccount{Username: user.Username, Roles: roles, Groups: groups}
}

// verifiable says whether the account has a second factor that makes a sign-in with its password as strong as need: a
// passkey that counts (see passkeysFor), or, below authz.PhishingResistant, its app.
func verifiable(user *User, need authz.Strength) bool {
	return len(passkeysFor(user, need)) > 0 || need < authz.PhishingResistant && user.SecondFactor != nil
}

// keepsSecondFactor refuses a change of the second factors of an account that needs a sign-in as strong as need, from
// before to after, that leaves it without one that counts where it had one.
func keepsSecondFactor(need authz.Strength, before, after *User) error {
	if need > authz.OneFactor && verifiable(before, need) && !verifiable(after, need) {
		return ErrSecondFactorNeeded
	}
	return nil
}

// SecondFactorStatus describes the second factors of the account.
func (s *Service) SecondFactorStatus(username string) (SecondFactorStatus, error) {
	user, ok := s.Store.Get(username)
	if !ok {
		return SecondFactorStatus{}, ErrNotFound
	}
	status := SecondFactorStatus{
		Setting: s.secondFactor, Needs: s.PasswordNeeds(user).String(), Password: user.HasPassword(),
		SetUp: user.SecondFactor != nil, Passkeys: []PasskeyStatus{},
	}
	if second := user.SecondFactor; second != nil {
		since := second.Since
		status.Since, status.RecoveryCodes = &since, len(second.RecoveryCodes)
	}
	for _, key := range user.Passkeys {
		view := PasskeyStatus{ID: key.ID, Name: key.Name, Synced: key.Synced, Created: key.Created}
		if !key.LastUsed.IsZero() {
			used := key.LastUsed
			view.LastUsed = &used
		}
		status.Passkeys = append(status.Passkeys, view)
	}
	return status, nil
}

// pendingCode seals the state of a sign-in whose password was right and that waits for a code of the app.
func (s *Service) pendingCode(user *User) (string, error) {
	return s.Sessions.SealValue(purposeSignIn, pendingFactor{User: user.ID, Epoch: user.Epoch}, codeTTL)
}

// beginSetup makes a new secret for an app of the account and seals it for the purpose: at a sign-in (purposeSignIn,
// whose first code then signs in) or in the account page (purposeSetup).
func (s *Service) beginSetup(r *http.Request, user *User, purpose string) (Setup, error) {
	secret := newTOTPSecret()
	encoded := encoding.EncodeToString(secret)
	ttl := setupTTL
	token, err := s.Sessions.SealValue(purpose, pendingFactor{User: user.ID, Epoch: user.Epoch, Secret: encoded}, ttl)
	if err != nil {
		return Setup{}, err
	}
	host := strings.TrimPrefix(strings.TrimPrefix(s.Origin(r), "https://"), "http://")
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	uri := otpauthURI(issuer, user.Username+"@"+host, secret)
	image, err := qrImage(uri)
	if err != nil {
		return Setup{}, err
	}
	return Setup{Token: token, Secret: encoded, URI: uri, QR: image}, nil
}

// SecondFactorLogin ends a sign-in whose password was right (see Login) with the code: of the app or a recovery code,
// or, where the account sets up its app now, the first code of the new one. It returns the account, the factors of the
// sign-in and, for an app set up now, its recovery codes, which are shown this once.
func (s *Service) SecondFactorLogin(r *http.Request, token, code string) (*User, authz.Factors, []string, error) {
	var pending pendingFactor
	if !s.Sessions.OpenValue(purposeSignIn, token, &pending) {
		return nil, authz.Factors{}, nil, ErrSignInExpired
	}
	user, ok := s.Store.GetByID(pending.User)
	if !ok || user.Disabled || user.Epoch != pending.Epoch {
		return nil, authz.Factors{}, nil, ErrSignInExpired
	}
	ctx := audit.WithActor(r.Context(), s.actorOf(r, nil, PasswordProvider))
	r = r.WithContext(ctx)
	attempt, err := s.tryCode(r, user.Username)
	if err != nil {
		return nil, authz.Factors{}, nil, err
	}
	factors, codes, err := s.useCode(ctx, user.Username, pending.Secret, code, true)
	if err != nil {
		return nil, authz.Factors{}, nil, s.failedCode(r, user.Username, attempt, err)
	}
	attempt.Succeeded(ctx)
	s.log.InfoContext(ctx, "login", "user", user.Username, "via", PasswordProvider, "ip",
		ClientIP(r, s.trustForwarded), "amr", factors.Methods)
	countLogin(ctx, PasswordProvider, loginSucceeded)
	updated, _ := s.Store.GetByID(user.ID)
	if updated == nil {
		updated = user
	}
	return updated, factors, codes, nil
}

// BeginSecondFactor begins to set up an app for the account in its account page, which its current password confirms.
func (s *Service) BeginSecondFactor(r *http.Request, username, current string) (Setup, error) {
	if s.secondFactor == SecondFactorOff {
		return Setup{}, ErrSecondFactorOff
	}
	user, err := s.checkCurrentPassword(r, username, current)
	if err != nil {
		return Setup{}, err
	}
	return s.beginSetup(r, user, purposeSetup)
}

// ConfirmSecondFactor ends setting up an app in the account page with its first code; it replaces the app the account
// had. It returns the account, the factors a session has from now on (the password, and the app, whose code it just
// gave) and the new recovery codes.
func (s *Service) ConfirmSecondFactor(
	r *http.Request, username, token, code string,
) (*User, authz.Factors, []string, error) {
	var pending pendingFactor
	user, ok := s.Store.Get(username)
	if !s.Sessions.OpenValue(purposeSetup, token, &pending) || !ok || pending.User != user.ID ||
		pending.Epoch != user.Epoch || pending.Secret == "" {
		return nil, authz.Factors{}, nil, ErrSignInExpired
	}
	attempt, err := s.tryCode(r, user.Username)
	if err != nil {
		return nil, authz.Factors{}, nil, err
	}
	factors, codes, err := s.useCode(r.Context(), user.Username, pending.Secret, code, false)
	if err != nil {
		return nil, authz.Factors{}, nil, s.failedCode(r, user.Username, attempt, err)
	}
	attempt.Succeeded(r.Context())
	s.log.InfoContext(r.Context(), "second factor set up", "user", user.Username)
	updated, _ := s.Store.Get(user.Username)
	return updated, factors, codes, nil
}

// RemoveSecondFactor takes the app of the account away, which its current password confirms (account page), unless
// it is the last second factor of an account that needs one.
func (s *Service) RemoveSecondFactor(r *http.Request, username, current string) error {
	user, err := s.checkCurrentPassword(r, username, current)
	if err != nil {
		return err
	}
	need := s.PasswordNeeds(user) // read before the lock of the store, which it takes as well
	_, err = s.Store.Update(r.Context(), user.Username, func(x *User) error {
		before := x.clone()
		x.SecondFactor = nil
		return keepsSecondFactor(need, before, x)
	})
	if err == nil {
		s.log.InfoContext(r.Context(), "second factor removed", "user", user.Username, "by", user.Username)
	}
	return err
}

// ResetSecondFactor takes the second factors of the account away, its app and its passkeys (an administrator, for a
// phone or a key that was lost), and ends its sessions. Where the account needs one, it sets up a new one at its next
// sign-in.
func (s *Service) ResetSecondFactor(ctx context.Context, actor, username string) error {
	_, err := s.Store.update(ctx, actor, username, func(x *User, _ *state) error {
		if x.SecondFactor == nil && len(x.Passkeys) == 0 {
			return fmt.Errorf("%w: the account has no second factor", ErrInvalid)
		}
		x.SecondFactor, x.Passkeys = nil, nil
		x.Epoch++
		return nil
	})
	if err == nil {
		s.log.InfoContext(ctx, "second factors removed", "user", username, "by", actor)
	}
	return err
}

// useCode checks the code of the account and takes it as used: with secret, the first code of a new app, which
// replaces the one it had (with new recovery codes); without, a code of its app or one of its recovery codes. signIn:
// the code signs in, so it is the time of the last sign-in. A wrong code is ErrInvalidCredentials, and nothing is
// written. The check happens under the lock of the store, so that a code cannot be used twice at the same time.
func (s *Service) useCode(
	ctx context.Context, username, secret, code string, signIn bool,
) (authz.Factors, []string, error) {
	var (
		factors authz.Factors
		codes   []string
	)
	now := s.now()
	_, err := s.Store.Update(ctx, username, func(x *User) error {
		if secret != "" {
			raw, err := encoding.DecodeString(secret)
			if err != nil {
				return ErrSignInExpired
			}
			step, ok := checkTOTP(raw, code, now, 0)
			if !ok {
				return ErrInvalidCredentials
			}
			var hashes []string
			codes, hashes = newRecoveryCodes()
			x.SecondFactor = &SecondFactor{
				Secret: s.sealSecret(x, raw), Since: now.UTC(), LastStep: step, RecoveryCodes: hashes,
			}
			factors = withSecondFactor(MethodOTP)
		} else {
			var err error
			if factors, err = s.verifyCode(x, code, now); err != nil {
				return err
			}
		}
		if signIn {
			x.LastLogin = now.UTC()
		}
		return nil
	})
	return factors, codes, err
}

// verifyCode checks a code of the app of the account, or one of its recovery codes, and takes it as used.
func (s *Service) verifyCode(user *User, code string, now time.Time) (authz.Factors, error) {
	second := user.SecondFactor
	if second == nil {
		return authz.Factors{}, ErrInvalidCredentials
	}
	if isTOTPCode(code) {
		secret, ok := s.openSecret(user)
		if !ok {
			return authz.Factors{}, errors.New("the secret of the app cannot be opened (was the key of the sessions " +
				"replaced?); an administrator takes the app away, and the account sets up a new one")
		}
		step, ok := checkTOTP(secret, code, now, second.LastStep)
		if !ok {
			return authz.Factors{}, ErrInvalidCredentials
		}
		second.LastStep = step
		return withSecondFactor(MethodOTP), nil
	}
	hash := recoveryHash(code)
	at := slices.IndexFunc(second.RecoveryCodes, func(kept string) bool {
		return subtle.ConstantTimeCompare([]byte(kept), []byte(hash)) == 1
	})
	if at < 0 {
		return authz.Factors{}, ErrInvalidCredentials
	}
	second.RecoveryCodes = slices.Delete(second.RecoveryCodes, at, at+1)
	return withSecondFactor(MethodRecovery), nil
}

// withSecondFactor returns the factors of a sign-in with the password and the second factor method.
func withSecondFactor(method string) authz.Factors {
	return authz.Factors{Methods: []string{MethodPassword, method}, MFA: true}
}

// sealSecret seals the secret of the app of an account with the key of the sessions, for this account alone: the
// file of the accounts holds no secret in the clear.
func (s *Service) sealSecret(user *User, secret []byte) string {
	return s.Sessions.sealBytes("camus-totp-v1:"+user.ID, secret)
}

// openSecret opens the secret of the app of the account.
func (s *Service) openSecret(user *User) ([]byte, bool) {
	return s.Sessions.openBytes("camus-totp-v1:"+user.ID, user.SecondFactor.Secret)
}

// tryCode counts a code or the answer of a passkey for the account before it is checked, and refuses it while too
// many wrong ones came: from the address, or, from a browser it has not signed in in before, from anywhere (see
// Throttle).
func (s *Service) tryCode(r *http.Request, username string) (*Attempt, error) {
	key, ip := "code:"+username, ClientIP(r, s.trustForwarded)
	attempt, wait, _ := s.Throttle.Try(r.Context(), key, ip, !s.Sessions.KnowsDevice(r, username))
	if attempt != nil {
		return attempt, nil
	}
	s.log.WarnContext(r.Context(), "second factor throttled", "user", username, "ip", ip)
	countLogin(r.Context(), PasswordProvider, loginThrottled)
	s.refused(r, PasswordProvider, audit.ResultDenied, refusedThrottled, username)
	return nil, &ThrottledError{RetryAfter: wait}
}

// failedCode counts a wrong code against the account and records it; any other error was no attempt, which is
// withdrawn, and is passed on.
func (s *Service) failedCode(r *http.Request, username string, attempt *Attempt, err error) error {
	if errors.Is(err, ErrInvalidCredentials) {
		s.failedSecond(r, username, attempt, "wrong code", refusedCode)
	} else {
		attempt.Withdraw(r.Context())
	}
	return err
}

// failedSecond counts a wrong second factor (why, for the log) against the account (see tryCode) and records it for the
// reason.
func (s *Service) failedSecond(r *http.Request, username string, attempt *Attempt, why, reason string) {
	attempt.Failed(r.Context())
	ip := ClientIP(r, s.trustForwarded)
	s.log.WarnContext(r.Context(), "login failed", "user", username, "ip", ip, "reason", why)
	countLogin(r.Context(), PasswordProvider, loginFailed)
	s.refused(r, PasswordProvider, audit.ResultDenied, reason, username)
}
