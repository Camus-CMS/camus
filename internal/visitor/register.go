package visitor

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/mailhtml"
	"github.com/camus-cms/camus/internal/site"
)

// Registering (see site.Site.Registration): the form of Path+"register" asks for an address and a name and sends a
// link to the address; the account comes into being only when the link is opened and a password chosen, so an address
// that never confirms leaves nothing behind. With RegistrationApproval the account then waits until a publisher
// approves it (Approve); the addresses of RegistrationNotify hear of every registration. An address that has an
// account already gets an e-mail saying so instead, and the answer of the form is the same either way.
//
// Against programs filling the form: a field a person does not see (a program fills it), a least time between showing
// the form and sending it, and a proof of work the script of the page (web/account.js) finds before the form is sent:
// a number n for which the SHA-256 of "<form>:<n>" begins with powBits zero bits, where <form> is the sealed stamp of
// the form, which holds its time and goes once. A form that fails one of them is answered as if it had been taken.

const (
	purposeRegister = "visitor-register:"
	purposeForm     = "visitor-form:"
	registerTTL     = 24 * time.Hour
	formTTL         = time.Hour
	// minFillTime: a form sent back sooner was not filled by a person.
	minFillTime = 3 * time.Second
	// powBits: about 65,000 hashes on average, well under a second in a browser.
	powBits = 16
	// maxName is the number of characters of a name.
	maxName = 100
)

// Errors of registering.
var (
	// ErrClosed: the site takes no registrations (only invitations).
	ErrClosed = errors.New("the site takes no registrations")
	// ErrPending: the account waits for the approval of a publisher.
	ErrPending = errors.New("the account waits for approval")
	// ErrNotPending: the account to approve does not wait for approval.
	ErrNotPending = errors.New("the account does not wait for approval")
	// errBot: the form was not filled by a person; it is answered as if it had been taken.
	errBot = errors.New("the form was filled by a program")
	// errForm: the stamp of the form is missing, too old or not of this site: the form is shown afresh.
	errForm = errors.New("the form expired")
	// errScript: the proof of work is missing, the page ran no script.
	errScript = errors.New("the form was sent without its script")
)

// registration is what the link of a registration holds.
type registration struct {
	Email string `json:"m"`
	Name  string `json:"n,omitempty"`
	Next  string `json:"x,omitempty"`
}

// stamp is the sealed stamp of a form to register: when it was made, and something random so that no two are alike.
type stamp struct {
	At     int64  `json:"t"` // Unix milliseconds
	Random string `json:"r"`
}

// cleanName is a name as it is kept: without spaces around it and without control characters, at most maxName
// characters.
func cleanName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, name))
	if runes := []rune(name); len(runes) > maxName {
		name = strings.TrimSpace(string(runes[:maxName]))
	}
	return name
}

// formStamp makes the stamp of a new form to register (it is the challenge of its proof of work as well).
func (s *Service) formStamp(st *site.Site) string {
	random := make([]byte, 8)
	_, _ = rand.Read(random)
	sealed, err := s.sessions.SealValue(purposeForm+st.Name,
		stamp{At: s.cfg.Now().UnixMilli(), Random: hex.EncodeToString(random)}, formTTL)
	if err != nil {
		return ""
	}
	return sealed
}

// human checks that a person filled the form to register (see the comment at the top).
func (s *Service) human(r *http.Request, st *site.Site) error {
	if r.PostFormValue("website") != "" {
		return errBot
	}
	sealed := r.PostFormValue("form")
	var made stamp
	if !s.sessions.OpenValue(purposeForm+st.Name, sealed, &made) {
		return errForm
	}
	if s.cfg.Now().Sub(time.UnixMilli(made.At)) < minFillTime {
		return errBot
	}
	nonce := r.PostFormValue("pow")
	if nonce == "" {
		return errScript
	}
	if !proven(sealed, nonce, powBits) {
		return errBot
	}
	if !s.spend(r.Context(), sealed, time.UnixMilli(made.At).Add(formTTL)) {
		return errBot
	}
	return nil
}

// proven says whether the SHA-256 of "<challenge>:<nonce>" begins with bits zero bits.
func proven(challenge, nonce string, bits int) bool {
	if len(nonce) > 12 || strings.Trim(nonce, "0123456789") != "" {
		return false
	}
	sum := sha256.Sum256([]byte(challenge + ":" + nonce))
	for i := range bits {
		if sum[i/8]&(0x80>>(i%8)) != 0 {
			return false
		}
	}
	return true
}

// spend marks the stamp of a form as used until it expires; false: it was used before (on any server that shares
// Config.Shared, or on this one). Where the shared store fails, this server remembers the stamp alone.
func (s *Service) spend(ctx context.Context, sealed string, until time.Time) bool {
	now := s.cfg.Now()
	if s.cfg.Shared != nil {
		fresh, err := s.cfg.Shared.Spend(ctx, now, sealed, until)
		if err == nil {
			return fresh
		}
		s.cfg.Log.WarnContext(ctx, "the shared stamps of the forms failed: this server remembers alone", "err", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, expires := range s.spent {
		if now.After(expires) {
			delete(s.spent, key)
		}
	}
	if _, used := s.spent[sealed]; used {
		return false
	}
	s.spent[sealed] = until
	return true
}

// Registration is what a visitor sends to register.
type Registration struct {
	Email, Name string
	Next        string // the page of the site to go to once signed in
}

// SignUp sends the link to confirm the address, after the answer; an address with an account gets an e-mail
// saying so instead. Limits per address of the request and per address registering keep anybody from flooding a
// mailbox, as with Forgot.
func (s *Service) SignUp(r *http.Request, st *site.Site, in Registration) error {
	if st.Registration == "" {
		return ErrClosed
	}
	email, ip := NormalizeEmail(in.Email), auth.ClientIP(r, s.cfg.TrustForwarded)
	if wait, ok := s.throttle.Check(r.Context(), "register|"+st.Name, ip); !ok {
		countForm(r.Context(), st.Name, formRegister, formThrottled)
		return &auth.ThrottledError{RetryAfter: wait}
	}
	s.throttle.Fail(r.Context(), "register|"+st.Name, ip) // every request counts
	if !validEmail(email) {
		countForm(r.Context(), st.Name, formRegister, formInvalid)
		return fmt.Errorf("%w: %q is no e-mail address", ErrInvalid, email)
	}
	key := "register|" + st.Name + "|" + email
	if _, ok := s.throttle.CheckAccount(r.Context(), key); !ok {
		s.limited(r.Context(), st.Name, formRegister)
		return nil
	}
	s.throttle.FailAccount(r.Context(), key)
	countForm(r.Context(), st.Name, formRegister, formAccepted)
	s.event(r, st, site.EventRegister)
	claims := registration{Email: email, Name: cleanName(in.Name), Next: in.Next}
	ctx, title, page := context.WithoutCancel(r.Context()), s.cfg.Title(r, st), s.accountLink(r, st, "", "")
	lang := s.hostsLanguage(r, st)
	s.background.Go(func() {
		account, err := s.cfg.Store.ByEmail(ctx, st.Name, email)
		switch {
		case err == nil:
			if !account.Disabled {
				err = s.sendExists(ctx, st, title, lang, page, account)
			}
		case errors.Is(err, ErrNotFound):
			err = s.sendRegistration(ctx, st, title, lang, page, claims)
		}
		if err != nil {
			s.cfg.Log.ErrorContext(ctx, "the e-mail of a registration was not sent", "site", st.Name, "err", err)
			return
		}
		s.cfg.Log.InfoContext(ctx, "visitor registers", "site", st.Name)
	})
	return nil
}

// base is the public address of a site, for the links of its e-mails.
func base(st *site.Site) string { return strings.TrimSuffix(st.BaseURL, "/") }

// greeting is the name in the first line of an e-mail (" Ada", or nothing).
func greeting(name string) string {
	if name == "" {
		return ""
	}
	return " " + name
}

func (s *Service) sendRegistration(ctx context.Context, st *site.Site, title, lang, page string, claims registration,
) error {
	token, err := s.sessions.SealValue(purposeRegister+st.Name, claims, registerTTL)
	if err != nil {
		return err
	}
	link := page + "?" + doConfirm + "=" + url.QueryEscape(token)
	return s.send(ctx, st, letter{
		lang: lang, title: title, links: mailhtml.Links{link: s.text(lang, "mail.register.button")},
	}, mail.Message{
		Kind:    mailRegistration,
		To:      claims.Email,
		Subject: s.text(lang, "mail.register.subj", "title", title),
		Text:    s.text(lang, "mail.register.text", "title", title, "name", greeting(claims.Name), "link", link),
	})
}

func (s *Service) sendExists(ctx context.Context, st *site.Site, title, lang, page string, account *Account) error {
	forgot := page + "?" + doForgot
	return s.send(ctx, st, letter{lang: lang, title: title, links: mailhtml.Links{
		page: s.text(lang, "mail.exists.login"), forgot: s.text(lang, "mail.exists.forgot"),
	}}, mail.Message{
		Kind:    mailRegistration,
		To:      account.Email,
		Subject: s.text(lang, "mail.exists.subj", "title", title),
		Text: s.text(lang, "mail.exists.text", "title", title, "name", greeting(account.Name),
			"login", page, "forgot", forgot),
	})
}

// registered is the registration the link names while it is valid: not older than a day, and the address still
// without an account.
func (s *Service) registered(ctx context.Context, st *site.Site, token string) (registration, error) {
	var claims registration
	if st.Registration == "" || !s.sessions.OpenValue(purposeRegister+st.Name, token, &claims) {
		return claims, ErrLink
	}
	if _, err := s.cfg.Store.ByEmail(ctx, st.Name, claims.Email); !errors.Is(err, ErrNotFound) {
		if err == nil {
			return claims, ErrLink
		}
		return claims, err
	}
	return claims, nil
}

// Confirm makes the account the link of a registration names, with its password: signed in at once
// (RegistrationOpen), or waiting for a publisher (RegistrationApproval). The addresses of RegistrationNotify hear of
// it.
func (s *Service) Confirm(r *http.Request, st *site.Site, token, password string) (*Account, error) {
	ctx := r.Context()
	claims, err := s.registered(ctx, st, token)
	if err != nil {
		return nil, err
	}
	if err := auth.CheckPassword(claims.Email, password); err != nil {
		return nil, err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return nil, err
	}
	return s.join(r, st, claims, Account{PasswordHash: hash})
}

// join makes the account of a registration, with its password, its passkey or signing in by links (created), and
// tells of it.
func (s *Service) join(r *http.Request, st *site.Site, claims registration, created Account) (*Account, error) {
	ctx := r.Context()
	pending := st.Registration == site.RegistrationApproval
	created.Email, created.Name, created.Pending = claims.Email, claims.Name, pending
	if !pending {
		created.LastLogin = s.cfg.Now().UTC()
	}
	account, err := s.cfg.Store.Create(ctx, st.Name, created)
	if errors.Is(err, ErrExists) { // the link was used meanwhile
		return nil, ErrLink
	}
	if err != nil {
		return nil, err
	}
	with := "password"
	switch {
	case len(created.Passkeys) > 0:
		with = viaPasskey
	case created.Links:
		with = "links"
	}
	s.cfg.Log.InfoContext(ctx, "visitor registered", "site", st.Name, "account", account.ID, "pending", pending,
		"with", with)
	s.notify(r, st, account)
	return account, nil
}

// notify tells the addresses of RegistrationNotify of a new account, after the answer.
func (s *Service) notify(r *http.Request, st *site.Site, account *Account) {
	if len(st.RegistrationNotify) == 0 {
		return
	}
	kind := "joined"
	if account.Pending {
		kind = "request"
	}
	who := account.Email
	if account.Name != "" {
		who = account.Name + " <" + account.Email + ">"
	}
	ctx, title, lang := context.WithoutCancel(r.Context()), s.cfg.Title(r, st), st.Language()
	addresses := slices.Clone(st.RegistrationNotify)
	s.background.Go(func() {
		for _, address := range addresses {
			err := s.send(ctx, st, letter{lang: lang, title: title}, mail.Message{
				Kind:    mailNotification,
				To:      address,
				Subject: s.text(lang, "mail."+kind+".subj", "title", title),
				Text:    s.text(lang, "mail."+kind+".text", "title", title, "who", who),
			})
			if err != nil {
				s.cfg.Log.ErrorContext(ctx, "a registration could not be told", "site", st.Name, "err", err)
			}
		}
	})
}

// Approve lets an account that registered sign in, with the roles a publisher gives it, and tells the visitor.
func (s *Service) Approve(r *http.Request, actor string, st *site.Site, id string, roles []string) (*Account, error) {
	ctx := r.Context()
	if err := checkRoles(roles); err != nil {
		return nil, err
	}
	account, err := s.cfg.Store.Update(ctx, st.Name, id, func(stored *Account) error {
		if !stored.Pending {
			return ErrNotPending
		}
		stored.Pending, stored.Roles = false, slices.Clone(roles)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.forget(st.Name, id)
	s.cfg.Log.InfoContext(ctx, "visitor approved", "site", st.Name, "account", id, "by", actor, "roles", roles)
	title, lang, link := s.cfg.Title(r, st), st.Language(), s.accountLink(r, st, "", "")
	if err := s.send(ctx, st, letter{
		lang: lang, title: title, links: mailhtml.Links{link: s.text(lang, "mail.approved.button")},
	}, mail.Message{
		Kind:    mailApproval,
		To:      account.Email,
		Subject: s.text(lang, "mail.approved.subj", "title", title),
		Text:    s.text(lang, "mail.approved.text", "title", title, "name", greeting(account.Name), "link", link),
	}); err != nil { // approved all the same: the visitor can sign in
		s.cfg.Log.ErrorContext(ctx, "the approval was not told", "site", st.Name, "account", id, "err", err)
	}
	return account, nil
}

// script is the script of the form to register (its proof of work).
func (s *Service) script(w http.ResponseWriter, r *http.Request) {
	asset(w, r, "account.js", "text/javascript; charset=utf-8")
}
