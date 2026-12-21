package auth

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
)

// passwordProvider is the built-in way of signing in: name and password, checked against the hash in the account, and
// a second factor where the account has one or needs one, a code of its app or one of its passkeys (see
// secondfactor.go). It is always there when the user management is active; an account without a password (one that
// signs in through Google, say) cannot use it.
type passwordProvider struct{ s *Service }

func (p passwordProvider) Info() ProviderInfo {
	return ProviderInfo{Name: PasswordProvider, Kind: KindPassword, Title: "Password"}
}

func (p passwordProvider) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /_camus/auth/login", p.s.guarded(p.login))
	mux.HandleFunc("POST /_camus/auth/login/code", p.s.guarded(p.code))
	mux.HandleFunc("POST /_camus/auth/password", p.s.guarded(p.password))
	mux.HandleFunc("GET /_camus/auth/second-factor", p.secondFactor)
	mux.HandleFunc("POST /_camus/auth/second-factor/begin", p.s.guarded(p.beginSecondFactor))
	mux.HandleFunc("POST /_camus/auth/second-factor", p.s.guarded(p.confirmSecondFactor))
	mux.HandleFunc("POST /_camus/auth/second-factor/remove", p.s.guarded(p.removeSecondFactor))
	mux.HandleFunc("POST /_camus/auth/forgot", p.s.guarded(p.forgot))
	mux.HandleFunc("POST /_camus/auth/reset/check", p.s.guarded(p.checkReset))
	mux.HandleFunc("POST /_camus/auth/reset", p.s.guarded(p.resetPassword))
}

// login checks name and password. Where the account has a second factor, the answer asks for it (second_factor:
// verify, see verifyStep); where it needs one and has none that counts, it brings what it may set up (second_factor:
// setup, see setupStep).
func (p passwordProvider) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password, Next string }
	if !decode(w, r, &in) {
		return
	}
	user, err := p.s.Login(r, in.Username, in.Password)
	switch {
	case throttled(w, err):
		return
	case errors.Is(err, ErrSecondFactor), errors.Is(err, ErrSecondFactorSetup):
		step := p.s.verifyStep
		if errors.Is(err, ErrSecondFactorSetup) {
			step = p.s.setupStep
		}
		answer, err := step(r, user)
		if err != nil {
			p.s.log.ErrorContext(r.Context(), "second factor failed", "err", err)
			fail(w, http.StatusInternalServerError, "That did not work.")
			return
		}
		writeJSON(w, http.StatusOK, answer)
		return
	case err != nil:
		fail(w, http.StatusUnauthorized, "Name or password is wrong.")
		return
	}
	p.s.answerSignIn(w, r, user, PasswordProvider, passwordOnly(), in.Next, nil)
}

// verifyStep is the answer to a sign-in whose password was right and that needs the second factor of the account: the
// code of its app (code), where that counts, and its passkeys (passkey), each with the sealed state of the sign-in its
// answer goes back with (to /_camus/auth/login/code, /_camus/auth/passkey/second).
func (s *Service) verifyStep(r *http.Request, user *User) (map[string]any, error) {
	need := s.needs(user, PasswordProvider)
	answer := map[string]any{"second_factor": "verify"}
	if user.SecondFactor != nil && need < authz.PhishingResistant {
		token, err := s.pendingCode(user)
		if err != nil {
			return nil, err
		}
		answer["code"] = map[string]string{"token": token}
	}
	if keys := passkeysFor(user, need); len(keys) > 0 {
		request, err := s.passkeyRequest(r, purposePasskeySecond, user, keys)
		if err != nil {
			return nil, err
		}
		answer["passkey"] = request
	}
	return answer, nil
}

// setupStep is the answer to a sign-in whose password was right and whose account needs a second factor it does not
// have: a new app to set up (app), where that counts, and a new passkey (passkey; with device_bound one that never
// leaves its device), each with the sealed state its first answer signs in with (to /_camus/auth/login/code,
// /_camus/auth/passkey/second/new).
func (s *Service) setupStep(r *http.Request, user *User) (map[string]any, error) {
	need := s.needs(user, PasswordProvider)
	answer := map[string]any{"second_factor": "setup", "device_bound": need >= authz.DeviceBound}
	if need < authz.PhishingResistant {
		setup, err := s.beginSetup(r, user, purposeSignIn)
		if err != nil {
			return nil, err
		}
		answer["app"] = setup
	}
	creation, err := s.passkeyCreation(r, purposePasskeyNewSignIn, user, need >= authz.DeviceBound)
	if err != nil {
		return nil, err
	}
	answer["passkey"] = creation
	return answer, nil
}

// code ends a sign-in whose password was right with the code of the app, a recovery code, or the first code of an
// app set up now (whose recovery codes the answer brings, to be shown once).
func (p passwordProvider) code(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token, Code, Next string }
	if !decode(w, r, &in) {
		return
	}
	user, factors, codes, err := p.s.SecondFactorLogin(r, in.Token, in.Code)
	switch {
	case throttled(w, err):
		return
	case errors.Is(err, ErrSignInExpired):
		fail(w, http.StatusUnauthorized, "The sign-in took too long. Please start again.")
		return
	case errors.Is(err, ErrInvalidCredentials):
		fail(w, http.StatusUnauthorized, "The code is wrong.")
		return
	case err != nil:
		p.s.log.ErrorContext(r.Context(), "second factor failed", "err", err)
		fail(w, http.StatusInternalServerError, "That did not work.")
		return
	}
	p.s.answerSignIn(w, r, user, PasswordProvider, factors, in.Next, codes)
}

// answerSignIn starts the session of an account whose sign-in through via was right with the factors, and sends the
// browser on: to next, or to the account page where the password has to be changed first; codes are the recovery codes
// of an app set up now. A sign-in not as strong as the account needs (see Service.needs) is refused.
func (s *Service) answerSignIn(
	w http.ResponseWriter, r *http.Request, user *User, via string, factors authz.Factors, next string, codes []string,
) {
	switch err := s.startSession(w, r, user, via, factors, ""); {
	case errors.Is(err, ErrNoSecondFactor):
		s.refused(r, via, audit.ResultDenied, refusedNoSecondFactor, user.Username)
		switch need := s.needs(user, via); {
		case need >= authz.DeviceBound:
			fail(w, http.StatusForbidden, "Your account needs a passkey that stays on its device.")
		case need >= authz.PhishingResistant:
			fail(w, http.StatusForbidden, "Your account needs a passkey.")
		default:
			fail(w, http.StatusForbidden, "Your account needs a second factor.")
		}
		return
	case err != nil:
		failUnrecorded(w)
		return
	}
	target := SafeNext(next, defaultAfterLogin)
	if user.MustChangePassword {
		target = defaultAfterLogin + "#/account"
	}
	answer := map[string]any{"redirect": target, "must_change_password": user.MustChangePassword}
	if codes != nil {
		answer["recovery_codes"] = codes
	}
	writeJSON(w, http.StatusOK, answer)
}

func (p passwordProvider) password(w http.ResponseWriter, r *http.Request) {
	principal := p.s.sessionOf(r)
	if principal == nil {
		fail(w, http.StatusUnauthorized, "Please sign in first.")
		return
	}
	var in struct{ Current, New string }
	if !decode(w, r, &in) {
		return
	}
	r = r.WithContext(audit.WithActor(r.Context(), p.s.actorOf(r, principal, "")))
	user, err := p.s.ChangePassword(r, principal.User, in.Current, in.New)
	switch {
	case throttled(w, err):
		return
	case errors.Is(err, ErrInvalidCredentials):
		fail(w, http.StatusForbidden, "The current password is wrong.")
		return
	case err != nil:
		userError(w, err)
		return
	}
	// the previous session is invalid after the change: issue the new one right here
	if err := p.s.startSession(w, r, user, principal.Via, principal.Factors, "password_change"); err != nil {
		failUnrecorded(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// signedIn returns who makes the request, signed in, with the actor of the audit in its context; nil (answered) for
// nobody.
func (p passwordProvider) signedIn(w http.ResponseWriter, r *http.Request) (*authz.Principal, *http.Request) {
	principal := p.s.sessionOf(r)
	if principal == nil {
		fail(w, http.StatusUnauthorized, "Please sign in first.")
		return nil, r
	}
	return principal, r.WithContext(audit.WithActor(r.Context(), p.s.actorOf(r, principal, "")))
}

// secondFactor tells the account page about the app of the account.
func (p passwordProvider) secondFactor(w http.ResponseWriter, r *http.Request) {
	principal, _ := p.signedIn(w, r)
	if principal == nil {
		return
	}
	status, err := p.s.SecondFactorStatus(principal.User)
	if err != nil {
		fail(w, http.StatusNotFound, "Please sign in first.")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// beginSecondFactor begins to set up an app in the account page, which the current password confirms.
func (p passwordProvider) beginSecondFactor(w http.ResponseWriter, r *http.Request) {
	principal, r := p.signedIn(w, r)
	if principal == nil {
		return
	}
	var in struct{ Password string }
	if !decode(w, r, &in) {
		return
	}
	setup, err := p.s.BeginSecondFactor(r, principal.User, in.Password)
	if !p.secondFactorFailed(w, err) {
		writeJSON(w, http.StatusOK, setup)
	}
}

// confirmSecondFactor ends setting up an app with its first code. The session goes on with the factors it has now,
// the password and the app; the answer brings the recovery codes, to be shown once.
func (p passwordProvider) confirmSecondFactor(w http.ResponseWriter, r *http.Request) {
	principal, r := p.signedIn(w, r)
	if principal == nil {
		return
	}
	var in struct{ Token, Code string }
	if !decode(w, r, &in) {
		return
	}
	user, factors, codes, err := p.s.ConfirmSecondFactor(r, principal.User, in.Token, in.Code)
	if p.secondFactorFailed(w, err) {
		return
	}
	if err := p.s.startSession(w, r, user, principal.Via, factors, "second_factor"); err != nil {
		failUnrecorded(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

// removeSecondFactor takes the app of the account away, which the current password confirms.
func (p passwordProvider) removeSecondFactor(w http.ResponseWriter, r *http.Request) {
	principal, r := p.signedIn(w, r)
	if principal == nil {
		return
	}
	var in struct{ Password string }
	if !decode(w, r, &in) {
		return
	}
	if err := p.s.RemoveSecondFactor(r, principal.User, in.Password); !p.secondFactorFailed(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// secondFactorFailed answers an error of setting up or taking away an app; false for none.
func (p passwordProvider) secondFactorFailed(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case throttled(w, err):
	case errors.Is(err, ErrInvalidCredentials) && errors.Is(err, errWrongPassword):
		fail(w, http.StatusForbidden, "The current password is wrong.")
	case errors.Is(err, ErrInvalidCredentials):
		fail(w, http.StatusUnprocessableEntity, "The code is wrong.")
	case errors.Is(err, ErrSignInExpired):
		fail(w, http.StatusConflict, "Setting up the app took too long. Please start again.")
	case errors.Is(err, ErrSecondFactorOff):
		fail(w, http.StatusConflict, "Second factors are switched off here.")
	case errors.Is(err, ErrSecondFactorNeeded):
		fail(w, http.StatusConflict,
			"Your account needs a second factor. You can set up another one, but not go without one.")
	default:
		p.s.log.Error("second factor failed", "err", err)
		fail(w, http.StatusInternalServerError, "That did not work.")
	}
	return true
}

// Login checks name and password. The error answers for "unknown", "locked", "no password" and "wrong password" are
// the same (and take equally long), so nobody can guess names. Where the sign-in needs a second factor of the account
// as well, it returns the account with ErrSecondFactor, or with ErrSecondFactorSetup where it has none that counts yet:
// then it is not signed in yet (see SecondFactorLogin, PasskeySecondFactor).
func (s *Service) Login(r *http.Request, username, password string) (*User, error) {
	name, ip := NormalizeUsername(username), ClientIP(r, s.trustForwarded)
	ctx := r.Context()
	// A browser the account signed in in before is spared the limit of the account (see Throttle).
	known := s.Sessions.KnowsDevice(r, name)
	// the account the attempt is for, where there is one: a name nobody has may be a password in the wrong field
	account := ""
	if _, found := s.Store.Get(name); found {
		account = name
	}
	attempt, wait, limit := s.Throttle.Try(ctx, name, ip, !known)
	if attempt == nil {
		s.log.WarnContext(ctx, "login throttled", "user", name, "ip", ip, "limit", limit)
		countLogin(ctx, PasswordProvider, loginThrottled)
		s.refused(r, PasswordProvider, audit.ResultDenied, refusedThrottled, account)
		return nil, &ThrottledError{RetryAfter: wait}
	}
	fail := func(why, reason string) (*User, error) {
		attempt.Failed(ctx)
		s.log.WarnContext(ctx, "login failed", "user", name, "ip", ip, "reason", why)
		countLogin(ctx, PasswordProvider, loginFailed)
		s.refused(r, PasswordProvider, audit.ResultDenied, reason, account)
		return nil, ErrInvalidCredentials
	}
	if len(password) > MaxPasswordLen {
		return fail("password too long", refusedTooLong)
	}
	user, found := s.Store.Get(name)
	switch {
	case !found:
		Burn(password)
		return fail("unknown user", refusedUnknown)
	case user.Disabled:
		Burn(password)
		return fail("account disabled", refusedLocked)
	case !user.HasPassword():
		Burn(password)
		return fail("the account has no password", refusedNoPassword)
	case !VerifyPassword(user.PasswordHash, password):
		return fail("wrong password", refusedPassword)
	}
	attempt.Succeeded(ctx)
	// what the sign-in changes in the account (a stronger hash of the password) is done by the person signing in
	ctx = audit.WithActor(ctx, s.actorOf(r, nil, PasswordProvider))
	need := s.needs(user, PasswordProvider)
	second := need > authz.OneFactor
	upd := user
	if !second || NeedsRehash(user.PasswordHash) {
		var err error
		upd, err = s.Store.Update(ctx, name, func(x *User) error {
			if !second { // with a second factor the code signs in
				x.LastLogin = s.now().UTC()
			}
			if NeedsRehash(x.PasswordHash) {
				if hash, err := HashPassword(password); err == nil {
					x.PasswordHash = hash
				}
			}
			return nil
		})
		if err != nil { // the login succeeds anyway; only the timestamp is missing
			s.log.ErrorContext(ctx, "could not record login", "user", name, "err", err)
			upd = user
		}
	}
	switch {
	case second && !verifiable(upd, need):
		return upd, ErrSecondFactorSetup
	case second:
		return upd, ErrSecondFactor
	}
	s.log.InfoContext(ctx, "login", "user", name, "via", PasswordProvider, "ip", ip)
	countLogin(ctx, PasswordProvider, loginSucceeded)
	return upd, nil
}

// ChangePassword changes the user's own password (the old one is required) and invalidates older sessions.
func (s *Service) ChangePassword(r *http.Request, username, current, next string) (*User, error) {
	user, err := s.checkCurrentPassword(r, username, current)
	if err != nil {
		return nil, err
	}
	if err := CheckPassword(user.Username, next); err != nil {
		return nil, err
	}
	if next == current {
		return nil, fmt.Errorf("%w: the new password must differ from the old one", ErrWeakPassword)
	}
	return s.setPassword(r.Context(), user.Username, next, false, "self")
}

// errWrongPassword marks the ErrInvalidCredentials of a wrong current password (see checkCurrentPassword).
var errWrongPassword = errors.New("the current password is wrong")

// checkCurrentPassword checks the current password of a signed-in account, for what it confirms (a new password, an
// app set up or taken away); too many wrong ones from an address are throttled.
func (s *Service) checkCurrentPassword(r *http.Request, username, current string) (*User, error) {
	key, ip := "pw:"+NormalizeUsername(username), ClientIP(r, s.trustForwarded)
	attempt, wait, _ := s.Throttle.Try(r.Context(), key, ip, false)
	if attempt == nil {
		return nil, &ThrottledError{RetryAfter: wait}
	}
	user, ok := s.Store.Get(username)
	valid := false
	if !ok || user.Disabled || !user.HasPassword() {
		Burn(current)
	} else if len(current) <= MaxPasswordLen {
		valid = VerifyPassword(user.PasswordHash, current)
	}
	if !valid {
		attempt.Failed(r.Context())
		return nil, errors.Join(ErrInvalidCredentials, errWrongPassword)
	}
	attempt.Succeeded(r.Context())
	return user, nil
}
