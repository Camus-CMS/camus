package visitor

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/mailhtml"
	"github.com/camus-cms/camus/internal/site"
)

// A service that does not confirm the address of the person it signed in (no email_verified: Microsoft Entra ID sends
// none) still signs visitors in, in one of two ways:
//
//   - The address is confirmed by e-mail. The sign-in sends a link to the address the service gave (?through=…, valid
//     for 30 minutes and once), whose button finishes the sign-in as if the service had confirmed the address: the
//     account of the address signs in as the person from then on, or the site makes one where it lets visitors
//     register. The link holds only in the browser that signed in, which keeps a random value whose hash the link
//     carries: whoever gives a service somebody else's address gets a link they never see, and the owner of the
//     address who opens it finishes nothing in their browser. Every sign-in answers alike, whether the address has an
//     account or not; the links are limited per address of the network and per e-mail address, as those to sign in.
//   - The account connects the service on its page, after its password (or, without one, shortly after another
//     sign-in): the next sign-in through the service in that browser, within 10 minutes, lets the account sign in as
//     the person, whatever address the service gives, or none (see Connect).
//
// Neither applies where the person signs in to an account already: the ID the service gives counts, not the address.

const (
	purposeThrough = "visitor-through:"
	purposeConnect = "visitor-connect:"
	// throughTTL is how long the link that confirms the address of a service is valid.
	throughTTL = 30 * time.Minute
	// connectTTL is how long the next sign-in through a service connects it to the account (see Connect).
	connectTTL    = 10 * time.Minute
	throughCookie = "camus_visitor_through"
	connectCookie = "camus_visitor_connect"
	doThrough     = "through" // the link that confirms the address of a service, and its button
	doConnect     = "connect" // the account connects a service
)

// ErrBrowser means that the link that confirms the address of a service is opened in another browser than the one
// that signed in.
var ErrBrowser = errors.New("the link is for another browser")

// through is what the link that confirms the address of a service holds: the person the service signed in, the page
// to go on to, the hash of the value of the browser that signed in, and when it was sent.
type through struct {
	Provider string `json:"p"`
	Subject  string `json:"s"`
	Email    string `json:"m"`
	Name     string `json:"n,omitempty"`
	Next     string `json:"x,omitempty"`
	Browser  string `json:"b"`
	At       int64  `json:"t"`
}

// connecting is what the browser keeps while an account connects a service (see Connect).
type connecting struct {
	Account  string `json:"a"`
	Epoch    int    `json:"e"`
	Provider string `json:"p"`
}

// sendThrough sends the link that confirms the address the service gave the person (see the top of the file), and is
// where the browser goes on to: the form to sign in, saying that the link is on its way, or why it is not.
func (s *Service) sendThrough(w http.ResponseWriter, r *http.Request, st *site.Site, person auth.Person, next string,
) string {
	ctx := r.Context()
	refused := func(reason string) string {
		countLogin(ctx, st.Name, loginFailed)
		return s.refusal(r, st, person.Provider, reason, next)
	}
	if st.BaseURL == "" { // no address for the link
		s.cfg.Log.WarnContext(ctx, "visitor sign-in through a service refused", "site", st.Name,
			"via", person.Provider, "reason", reasonUnconfirmed, "err", ErrNoBaseURL)
		return refused(reasonUnconfirmed)
	}
	ip := auth.ClientIP(r, s.cfg.TrustForwarded)
	if _, ok := s.throttle.Check(ctx, doThrough+"|"+st.Name, ip); !ok {
		countForm(ctx, st.Name, formThrough, formThrottled)
		return refused(auth.ReasonFailed)
	}
	s.throttle.Fail(ctx, doThrough+"|"+st.Name, ip) // every link counts
	browser := make([]byte, 32)
	if _, err := rand.Read(browser); err != nil {
		return refused(auth.ReasonFailed)
	}
	value := base64.RawURLEncoding.EncodeToString(browser)
	email, now := NormalizeEmail(person.Email), s.cfg.Now()
	claims := through{
		Provider: person.Provider, Subject: person.Subject, Email: email, Name: cleanName(person.Name),
		Browser: hashOf(value, 64), At: now.Unix(),
	}
	if onward(st, next) {
		claims.Next = next
	}
	token, err := s.sessions.SealValue(purposeThrough+st.Name, claims, throughTTL)
	if err != nil {
		return refused(auth.ReasonFailed)
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name: throughCookie, Value: value, Path: "/", MaxAge: int(throughTTL.Seconds()), Expires: now.Add(throughTTL),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.sessions.Secure(r),
	})
	key := formThrough + "|" + st.Name + "|" + email
	if _, ok := s.throttle.CheckAccount(ctx, key); ok {
		s.throttle.FailAccount(ctx, key)
		countForm(ctx, st.Name, formThrough, formAccepted)
		ctx, title := context.WithoutCancel(ctx), s.cfg.Title(r, st)
		link, service := s.accountLink(r, st, doThrough, token), s.ProviderTitle(person.Provider)
		lang := s.hostsLanguage(r, st)
		s.background.Go(func() {
			err := s.send(ctx, st, letter{
				lang: lang, title: title, links: mailhtml.Links{link: s.text(lang, "mail.through.button")},
			}, mail.Message{
				Kind:    mailThrough,
				To:      email,
				Subject: s.text(lang, "mail.through.subj", "title", title),
				Text: s.text(lang, "mail.through.text", "title", title, "link", link, "service", service,
					"name", greeting(claims.Name)),
			})
			if err != nil {
				s.cfg.Log.ErrorContext(ctx, "the link to confirm the address of a service was not sent", "site",
					st.Name, "via", person.Provider, "err", err)
			}
		})
	} else {
		s.limited(ctx, st.Name, formThrough)
	}
	s.cfg.Log.InfoContext(ctx, "visitor confirms the address a service gave", "site", st.Name, "via", person.Provider)
	return s.refusal(r, st, person.Provider, reasonSent, next)
}

// throughOf is what the link that confirms the address of a service holds, while it is valid and for the browser of
// r (ErrBrowser), and the service is one the site offers.
func (s *Service) throughOf(r *http.Request, st *site.Site, token string) (through, error) {
	var claims through
	if !s.sessions.OpenValue(purposeThrough+st.Name, token, &claims) || claims.Subject == "" ||
		!slices.ContainsFunc(s.servicesOf(st), func(p *provider) bool { return p.info.Name == claims.Provider }) {
		return claims, ErrLink
	}
	cookie, err := r.Cookie(throughCookie)
	if err != nil || subtle.ConstantTimeCompare([]byte(hashOf(cookie.Value, 64)), []byte(claims.Browser)) != 1 {
		return claims, ErrBrowser
	}
	return claims, nil
}

// Through finishes the sign-in through a service whose address the link confirms (see the top of the file), once,
// and is where the browser goes on to (see finish).
func (s *Service) Through(w http.ResponseWriter, r *http.Request, st *site.Site, token string) (string, error) {
	claims, err := s.throughOf(r, st, token)
	if err != nil {
		return "", err
	}
	// until the link has expired, on every server alike: a minute beyond its time, as At counts whole seconds
	if !s.spend(r.Context(), purposeThrough+token, time.Unix(claims.At, 0).Add(throughTTL+time.Minute)) {
		return "", ErrLink
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name: throughCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: s.sessions.Secure(r),
	})
	s.cfg.Log.InfoContext(r.Context(), "visitor confirmed the address a service gave", "site", st.Name,
		"via", claims.Provider)
	person := auth.Person{
		Provider: claims.Provider, Subject: claims.Subject, Email: claims.Email, EmailVerified: true, Name: claims.Name,
	}
	return s.finish(w, r, st, person, claims.Next), nil
}

// Connect lets the account sign in through the service (one the site offers, that does not sign the account in yet)
// at the next sign-in through it in this browser, within connectTTL: after the password, or for an account without
// one, shortly after a sign-in (ErrReconfirm). The account page then leads on to the service (see Connecting): the
// form that asks for the password does not go there itself, since an account page lets its forms go to the site alone
// (Content-Security-Policy form-action 'self', which holds for where they are sent on to as well).
func (s *Service) Connect(w http.ResponseWriter, r *http.Request, st *site.Site, account *Account, name,
	password string,
) error {
	if _, linked := account.Identity(name); !s.offers(st, name) || linked {
		return ErrLinked
	}
	if err := s.verify(r, st, account, password); err != nil {
		return err
	}
	sealed, err := s.sessions.SealValue(purposeConnect+st.Name,
		connecting{Account: account.ID, Epoch: account.Epoch, Provider: name}, connectTTL)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name: connectCookie, Value: sealed, Path: "/", MaxAge: int(connectTTL.Seconds()),
		Expires: s.cfg.Now().Add(connectTTL), HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: s.sessions.Secure(r),
	})
	s.cfg.Log.InfoContext(r.Context(), "visitor connects a service", "site", st.Name, "account", account.ID,
		"via", name)
	return nil
}

// Connecting says whether the browser of r connects the service name to the account (see Connect), whose page then
// leads on to the service.
func (s *Service) Connecting(r *http.Request, st *site.Site, account *Account, name string) bool {
	var intent connecting
	cookie, err := r.Cookie(connectCookie)
	return err == nil && s.sessions.OpenValue(purposeConnect+st.Name, cookie.Value, &intent) &&
		intent.Account == account.ID && intent.Epoch == account.Epoch && intent.Provider == name && s.offers(st, name)
}

// offers says whether the site lets visitors sign in through the service name.
func (s *Service) offers(st *site.Site, name string) bool {
	return slices.ContainsFunc(s.servicesOf(st), func(p *provider) bool { return p.info.Name == name })
}

// connected finishes connecting a service (see Connect), where the browser connects the service the person signed in
// through, and is still signed in to the account: the account signs in as the person from then on, unless the person
// signs in to another account (reasonTaken), or the account as another person at the service (reasonLinked). It is
// where the browser goes on to, the account page (next); false: the sign-in goes on as any other.
func (s *Service) connected(w http.ResponseWriter, r *http.Request, st *site.Site, person auth.Person, next string,
) (string, bool) {
	cookie, err := r.Cookie(connectCookie)
	if err != nil {
		return "", false
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name: connectCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: s.sessions.Secure(r),
	})
	var intent connecting
	if !s.sessions.OpenValue(purposeConnect+st.Name, cookie.Value, &intent) || intent.Provider != person.Provider ||
		person.Subject == "" {
		return "", false
	}
	account := s.signedIn(r, st)
	if account == nil || account.ID != intent.Account || account.Epoch != intent.Epoch {
		return "", false
	}
	ctx, page := r.Context(), next
	if !onward(st, page) {
		page = s.accountPage(r, st, s.hostsLanguage(r, st))
	}
	refused := func(reason string) (string, bool) {
		s.cfg.Log.WarnContext(ctx, "visitor could not connect a service", "site", st.Name, "account", account.ID,
			"via", person.Provider, "reason", reason)
		return page + "?" + url.Values{"refused": {reason}, "via": {person.Provider}}.Encode(), true
	}
	other, err := s.cfg.Store.ByIdentity(ctx, st.Name, person.Provider, person.Subject)
	switch {
	case err == nil && other.ID != account.ID:
		return refused(reasonTaken)
	case err == nil:
	case !errors.Is(err, ErrNotFound):
		s.cfg.Log.ErrorContext(ctx, "visitor could not connect a service", "site", st.Name, "err", err)
		return refused(auth.ReasonFailed)
	default:
		identity := Identity{Provider: person.Provider, Subject: person.Subject, Since: s.cfg.Now().UTC()}
		if account, err = s.link(ctx, st, account, identity, person.Name); err != nil {
			if errors.Is(err, ErrLinked) { // meanwhile, the account or the person
				return refused(reasonLinked)
			}
			s.cfg.Log.ErrorContext(ctx, "visitor could not connect a service", "site", st.Name, "err", err)
			return refused(auth.ReasonFailed)
		}
	}
	s.issueSession(w, r, st, account, person.Provider)
	s.cfg.Log.InfoContext(ctx, "visitor connected a service", "site", st.Name, "account", account.ID,
		"via", person.Provider)
	return page + "?" + url.Values{"connected": {person.Provider}}.Encode(), true
}
