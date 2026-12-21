package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	camusmail "github.com/camus-cms/camus/internal/mail"

	"github.com/camus-cms/camus/internal/langpack"
)

// A provider that does not confirm the address of the person it signed in (no email_verified: Microsoft Entra ID sends
// none) still takes up an invitation, or makes an account where the provider makes them: where the person has no
// account yet, the sign-in sends a link to the address the provider gave (sendThrough), to the login page at
// editorial.url (?through=…, valid for 30 minutes, in the language of the login page), whose button finishes the
// sign-in as if the provider had confirmed the address. The link holds only in the browser that signed in, which keeps
// a random value whose hash the link carries: whoever gives a provider somebody else's address gets a link they never
// see, and the owner of the address who opens it finishes nothing in their browser. Every such sign-in answers alike,
// whether an invitation waits or not; the links are limited per address of the network and per e-mail address, as
// those for a new password.
//
// It needs the e-mails of the login page (EnablePasswordReset); without them such a sign-in finds no account, as one
// whose address the provider does not give at all. A person who has an account signs in by it: the subject counts,
// not the address.

const (
	purposeThrough = "through"
	// throughTTL is how long the link that confirms the address of a provider is valid.
	throughTTL    = 30 * time.Minute
	throughCookie = "camus_through"
	// ReasonSent is why a sign-in through a provider ends on the login page without an account yet: a link confirms
	// the address first (see through.go).
	ReasonSent = "sent"
)

// ErrBrowser means that the link that confirms the address of a provider is opened in another browser than the one
// that signed in.
var ErrBrowser = errors.New("the link is for another browser")

// throughLink is what the link that confirms the address of a provider holds: the person, whether the provider makes
// accounts, the page to go on to, and the hash of the value of the browser that signed in.
type throughLink struct {
	Person  Person `json:"p"`
	Create  bool   `json:"c,omitempty"`
	Next    string `json:"x,omitempty"`
	Browser string `json:"b"`
}

// confirmable says whether the address the provider gave the person can be confirmed by a link (see the top of the
// file).
func (s *Service) confirmable(person Person) bool {
	email := NormalizeEmail(person.Email)
	parsed, err := mail.ParseAddress(email)
	return s.reset != nil && !person.EmailVerified && person.Subject != "" && err == nil && parsed.Address == email &&
		parsed.Name == ""
}

// sendThrough sends the link that confirms the address the provider gave the person (see the top of the file), and is
// where the browser goes on to: the login page, saying that the link is on its way.
func (s *Service) sendThrough(w http.ResponseWriter, r *http.Request, person Person, create bool, next string) string {
	ctx, ip := r.Context(), ClientIP(r, s.trustForwarded)
	email := NormalizeEmail(person.Email)
	if _, ok := s.Throttle.Check(ctx, purposeThrough, ip); !ok {
		s.log.WarnContext(ctx, "no link to confirm the address of a provider: too many", "via", person.Provider,
			"ip", ip)
		return backTo(person.Provider, ReasonFailed, next)
	}
	s.Throttle.Fail(ctx, purposeThrough, ip) // every link counts
	browser := make([]byte, 32)
	if _, err := rand.Read(browser); err != nil {
		return backTo(person.Provider, ReasonFailed, next)
	}
	value := base64.RawURLEncoding.EncodeToString(browser)
	token, err := s.Sessions.SealValue(purposeThrough, throughLink{
		Person: person, Create: create, Next: SafeNext(next, ""), Browser: browserHash(value),
	}, throughTTL)
	if err != nil {
		s.log.ErrorContext(ctx, "the link to confirm the address of a provider could not be made", "err", err)
		return backTo(person.Provider, ReasonFailed, next)
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name: throughCookie, Value: value, Path: "/_camus/", MaxAge: int(throughTTL.Seconds()),
		Expires: s.now().Add(throughTTL), HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.Secure(r),
	})
	key := purposeThrough + ":" + email
	if _, ok := s.Throttle.CheckAccount(ctx, key); ok {
		s.Throttle.FailAccount(ctx, key)
		title := person.Provider
		if info, ok := s.ProviderInfo(person.Provider); ok && info.Title != "" {
			title = info.Title
		}
		s.reset.mailer.Add(ctx, throughMessage(s.languages(), s.langOf(r), person, title, s.reset.url, token))
		s.log.InfoContext(ctx, "a link to confirm the address a provider gave was sent", "via", person.Provider,
			"email", email, "ip", ip)
	} else {
		s.log.WarnContext(ctx, "no link to confirm the address of a provider: the address got enough of them lately",
			"via", person.Provider, "email", email, "ip", ip)
	}
	return backTo(person.Provider, ReasonSent, next)
}

// browserHash is what the link keeps of the value of the browser.
func browserHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// langOf is the language of the e-mails to the browser of r: the one its login page speaks, which keeps it in the
// cookie camus_lang (web/i18n.js), else English, as the page.
func (s *Service) langOf(r *http.Request) string {
	return s.languages().Chosen(r)
}

// languages are the language packs of the pages (see Service.Languages).
func (s *Service) languages() *langpack.Set {
	if s.Languages == nil {
		return langpack.Builtin()
	}
	return s.Languages()
}

// OpenThrough is what the link that confirms the address of a provider holds, while it is valid (ErrResetLink
// otherwise) and for the browser of r (ErrBrowser).
func (s *Service) OpenThrough(r *http.Request, token string) (Person, error) {
	link, err := s.openThrough(r, token)
	return link.Person, err
}

func (s *Service) openThrough(r *http.Request, token string) (throughLink, error) {
	var link throughLink
	if s.reset == nil || !s.Sessions.OpenValue(purposeThrough, token, &link) || link.Person.Subject == "" {
		return link, ErrResetLink
	}
	if _, ok := s.ProviderInfo(link.Person.Provider); !ok {
		return link, ErrResetLink
	}
	cookie, err := r.Cookie(throughCookie)
	if err != nil || subtle.ConstantTimeCompare([]byte(browserHash(cookie.Value)), []byte(link.Browser)) != 1 {
		return link, ErrBrowser
	}
	return link, nil
}

// Through finishes the sign-in through a provider whose address the link confirms (see the top of the file), and is
// where the browser goes on to (see finish). The link ends with the value of the browser.
func (s *Service) Through(w http.ResponseWriter, r *http.Request, token string) (string, error) {
	link, err := s.openThrough(r, token)
	if err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name: throughCookie, Value: "", Path: "/_camus/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: s.Secure(r),
	})
	s.log.InfoContext(r.Context(), "the address a provider gave is confirmed", "via", link.Person.Provider,
		"email", NormalizeEmail(link.Person.Email), "ip", ClientIP(r, s.trustForwarded))
	link.Person.EmailVerified = true
	return s.finish(w, r, link.Person, link.Create, link.Next), nil
}

// The endpoints of the login page for such a link (see Register).

// checkThrough says whose address a link confirms, before the page offers to sign in.
func (s *Service) checkThrough(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token string }
	if !decode(w, r, &in) {
		return
	}
	person, err := s.OpenThrough(r, in.Token)
	if !throughFailed(w, err) {
		title := person.Provider
		if info, ok := s.ProviderInfo(person.Provider); ok && info.Title != "" {
			title = info.Title
		}
		writeJSON(w, http.StatusOK, map[string]any{"email": NormalizeEmail(person.Email), "provider": title})
	}
}

// through finishes the sign-in of a link.
func (s *Service) through(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token string }
	if !decode(w, r, &in) {
		return
	}
	target, err := s.Through(w, r, in.Token)
	if !throughFailed(w, err) {
		writeJSON(w, http.StatusOK, map[string]any{"redirect": target})
	}
}

// throughFailed answers a link that does not hold, if it does not.
func throughFailed(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrBrowser):
		fail(w, http.StatusForbidden, "Please open the link in the browser in which you signed in.")
	default:
		fail(w, http.StatusGone, "The link is no longer valid. Please sign in again.")
	}
	return true
}

// throughMessage is the e-mail with the link that confirms the address of a provider, in lang, with the link to the
// login page at base (editorial.url).
func throughMessage(packs *langpack.Set, lang string, person Person, provider, base, token string) camusmail.Message {
	host := base
	if parsed, err := url.Parse(base); err == nil && parsed.Host != "" {
		host = parsed.Host
	}
	email, name := NormalizeEmail(person.Email), displayName(person)
	if name == "" {
		name = email
	}
	fill := strings.NewReplacer("{name}", name, "{provider}", provider, "{host}", host,
		"{link}", base+LoginPath+"?through="+url.QueryEscape(token))
	return camusmail.Message{
		To:      (&mail.Address{Name: displayName(person), Address: email}).String(),
		Subject: fill.Replace(packs.String(lang, langpack.Editors, "through.subj")),
		Text:    fill.Replace(packs.String(lang, langpack.Editors, "through.text")),
		Kind:    "through", // as the links of the visitors (camus.mail.kind)
	}
}
