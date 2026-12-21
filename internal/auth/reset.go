package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	camusmail "github.com/camus-cms/camus/internal/mail"
)

// A forgotten password: whoever forgot the password of their account asks on the sign-in page for a link, by the name
// of the account or by its e-mail address (ForgotPassword). The account gets the link by e-mail, valid for an hour, and
// sets a new password with it (SetPasswordByLink). The answer to the request is the same whether there is such an
// account or not, and the e-mails are sent after it, so that it takes equally long either way.
//
// Only an account that signs in with a password and has an e-mail address gets a link: one that signs in through a
// provider gets no password this way, and a locked one none at all. The link leads to the address of the editorial
// server in its configuration (editorial.url), never to the host a request names: otherwise whoever asks with a forged
// Host header could have the link to somebody else's account sent to a server of their own.
//
// The new password ends the link and the sessions of the account (its epoch rises). It does not sign in: the sign-in
// that follows asks for the second factor where the account has one, so a mailbox alone opens no account that has one.
// Requests are limited per address (5 in 15 minutes, as every request counts), and the links per account (10 in 15
// minutes), so that nobody floods a mailbox.

const (
	purposeReset = "password-reset"
	// resetTTL is how long a link for a new password is valid.
	resetTTL = time.Hour
	// ViaResetLink is how an account that set a new password with the link of an e-mail did so (audit.Actor.Via).
	ViaResetLink = "reset_link"
)

// Errors of the links for a new password.
var (
	// ErrResetOff: the accounts cannot ask for a link here (see EnablePasswordReset).
	ErrResetOff = errors.New("links for a new password are switched off")
	// ErrResetLink: a link that is not valid, or no longer (used, expired, or the account changed since).
	ErrResetLink = errors.New("the link is not valid")
)

// Mailer takes the e-mails to send, as mail.Queue does.
type Mailer interface {
	Add(ctx context.Context, msgs ...camusmail.Message)
}

// resetMail is how the links go out: through which queue, leading to which address of the editorial UI.
type resetMail struct {
	mailer Mailer
	url    string // https://host, without a slash at its end
}

// resetLink is what a link for a new password holds: the account and its epoch, which the new password ends.
type resetLink struct {
	User  string `json:"u"`
	Epoch int    `json:"e"`
}

// EnablePasswordReset lets the accounts ask for a link to set a new password, sent through mailer and leading to url,
// the address of the editorial UI (editorial.url). It is called before the server takes requests.
func (s *Service) EnablePasswordReset(mailer Mailer, url string) {
	s.reset = &resetMail{mailer: mailer, url: strings.TrimRight(url, "/")}
}

// PasswordReset says whether the accounts can ask for a link to set a new password.
func (s *Service) PasswordReset() bool { return s.reset != nil }

// ForgotPassword sends a link for a new password, after the answer, to the account named (by its name or its e-mail
// address), in the language lang (en, de) of the sign-in page.
func (s *Service) ForgotPassword(r *http.Request, name, lang string) error {
	if s.reset == nil {
		return ErrResetOff
	}
	ip := ClientIP(r, s.trustForwarded)
	if wait, ok := s.Throttle.Check(r.Context(), "forgot", ip); !ok {
		return &ThrottledError{RetryAfter: wait}
	}
	s.Throttle.Fail(r.Context(), "forgot", ip) // every request counts
	ctx := context.WithoutCancel(r.Context())
	s.background.Go(func() {
		if user := s.resettable(name); user != nil {
			key := "reset:" + user.Username
			s.sendResetLink(ctx, user, key, lang, ip)
		}
	})
	return nil
}

// sendResetLink sends the account the link, unless it got enough of them lately (key counts them).
func (s *Service) sendResetLink(ctx context.Context, user *User, key, lang, ip string) {
	if _, ok := s.Throttle.CheckAccount(ctx, key); !ok {
		s.log.WarnContext(ctx, "no link for a new password: the account got enough of them lately",
			"user", user.Username, "ip", ip)
		return
	}
	s.Throttle.FailAccount(ctx, key)
	token, err := s.Sessions.SealValue(purposeReset, resetLink{User: user.Username, Epoch: user.Epoch}, resetTTL)
	if err != nil {
		s.log.ErrorContext(ctx, "the link for a new password could not be made", "user", user.Username, "err", err)
		return
	}
	s.reset.mailer.Add(ctx, resetMessage(s.languages(), lang, user, s.reset.url, token))
	s.log.InfoContext(ctx, "a link for a new password was sent", "user", user.Username, "ip", ip)
}

// Wait waits for the e-mails of ForgotPassword that are still being made.
func (s *Service) Wait() { s.background.Wait() }

// resettable is the account a request for a link names, by its name or by its e-mail address (which no other account
// has), if it may get one: it signs in with a password, has an address and is not locked. nil: there is none.
func (s *Service) resettable(name string) *User {
	name = strings.TrimSpace(name)
	user, ok := s.Store.Get(name)
	if email := NormalizeEmail(name); !ok && strings.Contains(email, "@") {
		for _, candidate := range s.Store.List() {
			if NormalizeEmail(candidate.Email) == email {
				user, ok = candidate, true
				break
			}
		}
	}
	if !ok || !user.HasPassword() || user.Email == "" || user.Disabled {
		return nil
	}
	return user
}

// OpenResetLink returns the account of a link for a new password that is still valid (ErrResetLink otherwise).
func (s *Service) OpenResetLink(token string) (*User, error) {
	var link resetLink
	if s.reset == nil || !s.Sessions.OpenValue(purposeReset, token, &link) {
		return nil, ErrResetLink
	}
	user, ok := s.Store.Get(link.User)
	if !ok || !resetValid(user, link) {
		return nil, ErrResetLink
	}
	return user, nil
}

func resetValid(user *User, link resetLink) bool {
	return user.Epoch == link.Epoch && !user.Disabled && user.HasPassword()
}

// SetPasswordByLink sets the new password of the account of a link (ErrResetLink: it is not valid), which then has to
// sign in with it. The link counts once: the password raises the epoch of the account, which ends the link and every
// session.
func (s *Service) SetPasswordByLink(r *http.Request, token, password string) (*User, error) {
	var link resetLink
	if s.reset == nil || !s.Sessions.OpenValue(purposeReset, token, &link) {
		return nil, ErrResetLink
	}
	if err := CheckPassword(NormalizeUsername(link.User), password); err != nil {
		return nil, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	ip := ClientIP(r, s.trustForwarded)
	ctx := audit.WithActor(r.Context(), audit.Actor{User: link.User, Via: ViaResetLink, IP: ip})
	user, err := s.Store.Update(ctx, link.User, func(x *User) error {
		if !resetValid(x, link) { // checked once more where nobody else changes it: two at once set one password
			return ErrResetLink
		}
		x.PasswordHash, x.MustChangePassword = hash, false
		x.Epoch++ // the link and every session end
		return nil
	})
	if errors.Is(err, ErrNotFound) {
		return nil, ErrResetLink
	}
	if err != nil {
		return nil, err
	}
	s.log.InfoContext(ctx, "password set with a link", "user", user.Username, "ip", ip)
	return user, nil
}

// The endpoints of the sign-in page (see passwordProvider.Register).

// forgot takes the request for a link: the same answer whether there is such an account or not.
func (p passwordProvider) forgot(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Lang string }
	if !decode(w, r, &in) {
		return
	}
	switch err := p.s.ForgotPassword(r, in.Name, in.Lang); {
	case throttled(w, err):
	case errors.Is(err, ErrResetOff):
		fail(w, http.StatusNotFound, "Links for a new password are switched off here.")
	case err != nil:
		fail(w, http.StatusInternalServerError, "That did not work.")
	default:
		writeJSON(w, http.StatusAccepted, map[string]any{"sent": true})
	}
}

// checkReset says whose a link is, before the page asks for the new password.
func (p passwordProvider) checkReset(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token string }
	if !decode(w, r, &in) {
		return
	}
	user, err := p.s.OpenResetLink(in.Token)
	if err != nil {
		fail(w, http.StatusGone, "The link is no longer valid. Please ask for a new one.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"username": user.Username})
}

// resetPassword sets the new password of a link.
func (p passwordProvider) resetPassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token, Password string }
	if !decode(w, r, &in) {
		return
	}
	user, err := p.s.SetPasswordByLink(r, in.Token, in.Password)
	switch {
	case errors.Is(err, ErrResetLink):
		fail(w, http.StatusGone, "The link is no longer valid. Please ask for a new one.")
	case err != nil:
		userError(w, err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"username": user.Username})
	}
}
