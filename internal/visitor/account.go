package visitor

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/mailhtml"
	"github.com/camus-cms/camus/internal/site"
)

// The visitor's own account, on the account page of the site (see forms.go), for whoever is signed in: the name, the
// address (through a link to the new one, which proves it is theirs), the subscriptions by e-mail (see subscribe.go),
// the passkeys (see passkeys.go), the password, what the site keeps of the account as a file, and deleting it. The
// subscriptions of the address go with it to a new one, and with the account when it is deleted.
// Changing the address, the password, the services and passkeys it signs in with or deleting the account asks for the
// password, throttled like a sign-in, so that a session left open is not enough to take an account over; an account
// without one, a sign-in a moment ago with a link (see links.go), through a service (see providers.go) or with a
// passkey.

const (
	purposeEmail = "visitor-email:"
	emailTTL     = time.Hour
)

// emailChange is what the link to confirm a new address holds: it holds while the account still has the old one.
type emailChange struct {
	ID  string `json:"i"`
	Old string `json:"o"`
	New string `json:"n"`
}

// opens says whether a session of the epoch signs the account in: one that took up its invitation (or signs in by
// links, through a service or with a passkey), neither locked nor waiting.
func (a *Account) opens(epoch int) bool {
	return !a.Disabled && !a.Pending && a.SignsIn() && a.Epoch == epoch
}

// signedIn is the account signed in on the site, read afresh from the store (nil: nobody).
func (s *Service) signedIn(r *http.Request, st *site.Site) *Account {
	claims, ok := s.session(r, st)
	if !ok {
		return nil
	}
	account, err := s.cfg.Store.Get(r.Context(), st.Name, claims.ID)
	if err != nil || !account.opens(claims.Epoch) {
		return nil
	}
	return account
}

// verify checks the password of an account before a change, throttled like a sign-in; for an account without one, that
// it signed in otherwise a moment ago (ErrReconfirm): with a link, through a service or with a passkey.
func (s *Service) verify(r *http.Request, st *site.Site, account *Account, password string) error {
	if account.PasswordHash == "" {
		if s.fresh(r, st) {
			return nil
		}
		return ErrReconfirm
	}
	key, ip := st.Name+"|"+account.Email, auth.ClientIP(r, s.cfg.TrustForwarded)
	// counted before the password is checked, which waits for its turn (see auth.Throttle)
	attempt, wait, _ := s.throttle.Try(r.Context(), key, ip, false)
	if attempt == nil {
		return &auth.ThrottledError{RetryAfter: wait}
	}
	if len(password) > auth.MaxPasswordLen || !auth.VerifyPassword(account.PasswordHash, password) {
		attempt.Failed(r.Context())
		s.cfg.Log.WarnContext(r.Context(), "visitor gave a wrong password", "site", st.Name, "account", account.ID)
		return ErrInvalidCredentials
	}
	attempt.Succeeded(r.Context())
	return nil
}

// Rename sets the name of an account.
func (s *Service) Rename(ctx context.Context, st *site.Site, account *Account, name string) (*Account, error) {
	updated, err := s.cfg.Store.Update(ctx, st.Name, account.ID, func(stored *Account) error {
		stored.Name = cleanName(name)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.forget(st.Name, account.ID)
	return updated, nil
}

// ChangePassword sets a new password after the current one. Every session of the account ends (the epoch rises): the
// caller signs the browser in again that asked for the change.
func (s *Service) ChangePassword(r *http.Request, st *site.Site, account *Account, current, password string) (*Account,
	error,
) {
	if err := s.verify(r, st, account, current); err != nil {
		return nil, err
	}
	if err := auth.CheckPassword(account.Email, password); err != nil {
		return nil, err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return nil, err
	}
	updated, err := s.cfg.Store.Update(r.Context(), st.Name, account.ID, func(stored *Account) error {
		stored.PasswordHash, stored.Epoch = hash, stored.Epoch+1
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.forget(st.Name, account.ID)
	s.cfg.Log.InfoContext(r.Context(), "visitor changed the password", "site", st.Name, "account", account.ID)
	return updated, nil
}

// RequestEmail sends a link to a new address after the password; the address changes once the link is opened there
// (ConfirmEmail). An address that has an account on the site gets nothing, with the same answer.
func (s *Service) RequestEmail(r *http.Request, st *site.Site, account *Account, email, password string) error {
	if err := s.verify(r, st, account, password); err != nil {
		return err
	}
	email = NormalizeEmail(email)
	if !validEmail(email) {
		return fmt.Errorf("%w: %q is no e-mail address", ErrInvalid, email)
	}
	key := "email|" + st.Name + "|" + account.ID
	if _, ok := s.throttle.CheckAccount(r.Context(), key); !ok || email == account.Email {
		return nil
	}
	s.throttle.FailAccount(r.Context(), key)
	ctx := r.Context()
	if _, err := s.cfg.Store.ByEmail(ctx, st.Name, email); !errors.Is(err, ErrNotFound) {
		return err // nil: the address has an account
	}
	token, err := s.sessions.SealValue(purposeEmail+st.Name,
		emailChange{ID: account.ID, Old: account.Email, New: email}, emailTTL)
	if err != nil {
		return err
	}
	title, lang, link := s.cfg.Title(r, st), s.hostsLanguage(r, st), s.accountLink(r, st, doVerify, token)
	return s.send(ctx, st, letter{
		lang: lang, title: title, links: mailhtml.Links{link: s.text(lang, "mail.email.button")},
	}, mail.Message{
		Kind:    mailAddress,
		To:      email,
		Subject: s.text(lang, "mail.email.subj", "title", title),
		Text:    s.text(lang, "mail.email.text", "title", title, "name", greeting(account.Name), "link", link),
	})
}

// emailChangeOf is the change of address a link names, while the account has the old address still.
func (s *Service) emailChangeOf(ctx context.Context, st *site.Site, token string) (emailChange, error) {
	var claims emailChange
	if !s.sessions.OpenValue(purposeEmail+st.Name, token, &claims) {
		return claims, ErrLink
	}
	account, err := s.cfg.Store.Get(ctx, st.Name, claims.ID)
	if errors.Is(err, ErrNotFound) {
		return claims, ErrLink
	}
	if err != nil {
		return claims, err
	}
	if account.Email != claims.Old || account.Disabled {
		return claims, ErrLink
	}
	return claims, nil
}

// ConfirmEmail gives the account the new address of the link (ErrExists: it has an account meanwhile), and tells the
// old address.
func (s *Service) ConfirmEmail(r *http.Request, st *site.Site, token string) (*Account, error) {
	ctx := r.Context()
	claims, err := s.emailChangeOf(ctx, st, token)
	if err != nil {
		return nil, err
	}
	account, err := s.cfg.Store.Update(ctx, st.Name, claims.ID, func(stored *Account) error {
		if stored.Email != claims.Old { // used meanwhile
			return ErrLink
		}
		stored.Email = claims.New
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.forget(st.Name, account.ID)
	s.cfg.Log.InfoContext(ctx, "visitor changed the e-mail address", "site", st.Name, "account", account.ID)
	moved := &Subscriber{Email: account.Email, Name: account.Name, ConfirmedAt: s.cfg.Now().UTC()}
	if err := s.moveSubscriptions(ctx, st, claims.Old, moved); err != nil {
		s.cfg.Log.ErrorContext(ctx, "the subscriptions did not move to the new address", "site", st.Name,
			"account", account.ID, "err", err)
	}
	title, lang := s.cfg.Title(r, st), s.hostsLanguage(r, st)
	if err := s.send(ctx, st, letter{lang: lang, title: title}, mail.Message{
		Kind:    mailAddress,
		To:      claims.Old,
		Subject: s.text(lang, "mail.moved.subj", "title", title),
		Text:    s.text(lang, "mail.moved.text", "title", title, "name", greeting(account.Name), "email", claims.New),
	}); err != nil {
		s.cfg.Log.ErrorContext(ctx, "the old address was not told of the new one", "site", st.Name, "err", err)
	}
	return account, nil
}

// Remove deletes an account after its password; nothing of it stays.
func (s *Service) Remove(r *http.Request, st *site.Site, account *Account, password string) error {
	if err := s.verify(r, st, account, password); err != nil {
		return err
	}
	if err := s.cfg.Store.Delete(r.Context(), st.Name, account.ID); err != nil {
		return err
	}
	s.forget(st.Name, account.ID)
	s.dropAccountComments(r.Context(), st, account.ID)
	s.cfg.Log.InfoContext(r.Context(), "visitor deleted the account", "site", st.Name, "account", account.ID)
	if err := s.moveSubscriptions(r.Context(), st, account.Email, nil); err != nil {
		s.cfg.Log.ErrorContext(r.Context(), "the subscriptions of a deleted account stay", "site", st.Name,
			"account", account.ID, "err", err)
	}
	return nil
}

// ---- Subscriptions -----------------------------------------------------------------------------------------

// held is an overview on the page of the account: one that offers a subscription, or one the address has subscribed
// to.
type held struct {
	Path, Title string
	Offered     bool
	Subscribed  time.Time // the moment of the consent; zero: not subscribed
	Weekly      bool      // subscribed once a week
	Newsletter  bool      // it sends its entries right away: no rhythm to choose
}

// subscriptionsOf are the overviews of the site that offer a subscription and those the address has subscribed to,
// sorted by their address.
func (s *Service) subscriptionsOf(r *http.Request, st *site.Site, email string) ([]*held, error) {
	if s.cfg.Subscriptions == nil {
		return nil, nil
	}
	rows := map[string]*held{}
	for _, overview := range s.overviews(r, st) {
		rows[overview.Path] = &held{
			Path: overview.Path, Title: overview.Title, Offered: true, Newsletter: overview.Newsletter,
		}
	}
	lists, err := s.cfg.Subscriptions.Lists(r.Context(), st.Name)
	if err != nil {
		return nil, err
	}
	for _, list := range lists {
		subscriber, err := s.cfg.Subscriptions.Subscriber(r.Context(), st.Name, list.Path, email)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		row := rows[list.Path]
		if row == nil {
			row = &held{Path: list.Path, Title: cmp.Or(list.Title, list.Path)}
			rows[list.Path] = row
		}
		row.Subscribed, row.Weekly = subscriber.ConfirmedAt, subscriber.Weekly
	}
	sorted := slices.Collect(maps.Values(rows))
	slices.SortFunc(sorted, func(a, b *held) int { return strings.Compare(a.Path, b.Path) })
	return sorted, nil
}

// subscribeAccount subscribes the address of an account to an overview in the rhythm, or sets the rhythm, without a
// link to confirm it: the address is confirmed.
func (s *Service) subscribeAccount(r *http.Request, st *site.Site, account *Account, list string, weekly bool) (
	Overview, error,
) {
	overview, ok := s.offered(r, st, list)
	if !ok {
		return overview, ErrNotOffered
	}
	added, err := s.cfg.Subscriptions.AddSubscriber(r.Context(), st.Name, overview.Path, Subscriber{
		Email: account.Email, Name: account.Name, ConfirmedAt: s.cfg.Now().UTC(),
		Weekly: weekly && !overview.Newsletter,
	})
	if added {
		s.cfg.Log.InfoContext(r.Context(), "visitor subscribed", "site", st.Name, "list", overview.Path,
			"account", account.ID)
	}
	return overview, err
}

// moveSubscriptions moves the subscriptions of the site from an address to another, each in its rhythm (nil: they
// end).
func (s *Service) moveSubscriptions(ctx context.Context, st *site.Site, from string, to *Subscriber) error {
	if s.cfg.Subscriptions == nil {
		return nil
	}
	lists, err := s.cfg.Subscriptions.Lists(ctx, st.Name)
	if err != nil {
		return err
	}
	for _, list := range lists {
		there, err := s.cfg.Subscriptions.Subscriber(ctx, st.Name, list.Path, from)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if to != nil {
			moved := *to
			moved.Weekly = there.Weekly
			if _, err := s.cfg.Subscriptions.AddSubscriber(ctx, st.Name, list.Path, moved); err != nil {
				return err
			}
		}
		if _, err := s.cfg.Subscriptions.RemoveSubscriber(ctx, st.Name, list.Path, from); err != nil {
			return err
		}
	}
	return nil
}

// exported is what the site keeps of an account, as the visitor downloads it: everything but the hash of the password
// and the epoch, which say nothing about the visitor.
type exported struct {
	Site      string     `json:"site"`
	Email     string     `json:"email"`
	Name      string     `json:"name"`
	Roles     []string   `json:"roles"`
	InvitedBy string     `json:"invited_by,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	LastLogin *time.Time `json:"last_login,omitempty"`
	// Links: the account signs in with links by e-mail; SignIn: the people at services it signs in through.
	Links  bool       `json:"links"`
	SignIn []Identity `json:"sign_in"`
	// Passkeys: the passkeys the account signs in with.
	Passkeys []exportedPasskey `json:"passkeys"`
	// Subscriptions are the overviews the address has subscribed to, with the moment of the consent.
	Subscriptions []exportedSubscription `json:"subscriptions"`
	// Comments are the comments the account wrote below the pages of the site, whatever their state.
	Comments []exportedComment `json:"comments"`
}

type exportedComment struct {
	Page  string    `json:"page"`
	At    time.Time `json:"at"`
	Name  string    `json:"name"`
	Text  string    `json:"text"`
	State string    `json:"state"`
}

type exportedPasskey struct {
	Name     string     `json:"name"`
	Host     string     `json:"host"`
	Synced   bool       `json:"synced"`
	Created  time.Time  `json:"created"`
	LastUsed *time.Time `json:"last_used,omitempty"`
}

type exportedSubscription struct {
	List        string    `json:"list"`
	Title       string    `json:"title"`
	ConfirmedAt time.Time `json:"confirmed_at"`
	Weekly      bool      `json:"weekly"`
}

// export sends what the site keeps of the account, as a file to download (?export).
func (s *Service) export(w http.ResponseWriter, r *http.Request, st *site.Site, account *Account) {
	out := exported{
		Site: st.Name, Email: account.Email, Name: account.Name, Roles: visitorRoles(account.Roles),
		InvitedBy: account.InvitedBy, CreatedAt: account.CreatedAt, UpdatedAt: account.UpdatedAt,
		Links: account.Links, SignIn: append([]Identity{}, account.Identities...), Passkeys: []exportedPasskey{},
		Subscriptions: []exportedSubscription{}, Comments: []exportedComment{},
	}
	for _, key := range account.Passkeys {
		passkey := exportedPasskey{Name: key.Name, Host: key.RPID, Synced: key.Synced, Created: key.Created}
		if !key.LastUsed.IsZero() {
			used := key.LastUsed
			passkey.LastUsed = &used
		}
		out.Passkeys = append(out.Passkeys, passkey)
	}
	if !account.LastLogin.IsZero() {
		out.LastLogin = &account.LastLogin
	}
	lists, err := s.subscriptionsOf(r, st, account.Email)
	if err != nil {
		http.Error(w, "the subscriptions could not be read", http.StatusInternalServerError)
		return
	}
	comments, err := s.accountComments(r.Context(), st, account.ID)
	if err != nil {
		http.Error(w, "the comments could not be read", http.StatusInternalServerError)
		return
	}
	for _, comment := range comments {
		out.Comments = append(out.Comments, exportedComment{
			Page: comment.Page, At: comment.At, Name: comment.Name, Text: comment.Text, State: comment.State,
		})
	}
	for _, list := range lists {
		if !list.Subscribed.IsZero() {
			out.Subscriptions = append(out.Subscriptions, exportedSubscription{
				List: list.Path, Title: list.Title, ConfirmedAt: list.Subscribed, Weekly: list.Weekly,
			})
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="account-`+st.Name+`.json"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(out)
}

// clearCookie ends the session cookie of the browser.
func (s *Service) clearCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: s.sessions.Secure(r),
	})
}
