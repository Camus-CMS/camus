package visitor

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/webauthn"
)

//go:embed web
var web embed.FS

var pageTemplate = template.Must(template.ParseFS(web, "web/account.html", "web/account-forms.html"))

// The pages load nothing from elsewhere and run no code but the script of their own (the proof of work of the form to
// register); the links of the e-mails carry a key in their address, so the pages give no referrer away, and nothing
// may embed them.
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; base-uri 'none'; " +
	"form-action 'self'; frame-ancestors 'none'"

// Register attaches the page of the server with the forms of the accounts (live server) to the functions of the live
// server (see site.ForFunction), for a site without an account page (see forms.go): Function, which sends to the
// account page of a site that has one. Function + "info" says who is signed in, for a script of a theme (see info).
// AuthFunction has the endpoints of the services visitors sign in through, once started (see StartProviders). On the
// hosts themselves (root), RelatedOriginsPath names the hosts of a site whose languages have hosts of their own, for
// its passkeys (see relatedOrigins).
func (s *Service) Register(functions, root *http.ServeMux) {
	account := "/" + Function
	functions.HandleFunc("GET "+account+"{$}", s.onSite(s.serverPage))
	functions.HandleFunc("POST "+account+"{$}", s.onSite(s.posted("signin.title", s.serverForm)))
	functions.HandleFunc("GET "+account+"info", s.onSite(func(w http.ResponseWriter, r *http.Request, st *site.Site) {
		s.info(w, r, st, st.FunctionPath(Function))
	}))
	functions.HandleFunc("GET "+account+"carry", s.onSite(s.takeOver))
	root.HandleFunc("GET "+RelatedOriginsPath, s.onSite(s.relatedOrigins))
	functions.HandleFunc("GET "+account+"account.css", s.css)
	functions.HandleFunc("GET "+account+"account.js", s.script)
	functions.HandleFunc("GET "+account+"passkey.js", func(w http.ResponseWriter, r *http.Request) {
		asset(w, r, "passkey.js", "text/javascript; charset=utf-8")
	})
	if s.through != nil {
		functions.HandleFunc("GET /"+AuthFunction, s.onSite(s.throughService))
	}
	if s.cfg.Subscriptions != nil {
		s.registerSubscriptions(functions, func(h http.Handler) http.Handler { return h })
	}
}

// serverPage shows the forms of the accounts, as the query asks (see accountForms.shown), or the data of the account
// (?export); a site with an account page has them there.
func (s *Service) serverPage(w http.ResponseWriter, r *http.Request, st *site.Site) {
	if page, ok := s.accountFor(r, st, s.languageOf(r, st, next(r, st))); ok {
		target := url.URL{Path: s.address(r, st, page.Path), RawQuery: r.URL.RawQuery}
		http.Redirect(w, r, target.String(), http.StatusSeeOther)
		return
	}
	if r.URL.Query().Has(doExport) {
		if account := s.signedIn(r, st); account != nil {
			s.export(w, r, st, account)
			return
		}
	}
	page, status := s.serverForms(r, st).shown()
	s.render(w, r, st, status, page)
}

// serverForm does what a form of the page of the server asks for.
func (s *Service) serverForm(w http.ResponseWriter, r *http.Request, st *site.Site) {
	done := s.serverForms(r, st).act(w)
	if done.location != "" {
		s.redirect(w, r, st, done.location)
		return
	}
	s.render(w, r, st, done.status, done.page)
}

type siteHandler func(w http.ResponseWriter, r *http.Request, st *site.Site)

// onSite finds the site of the request; a host without one, or a site taken off the net, has no accounts. It bounds
// the body before anything reads it (see bounded).
func (s *Service) onSite(next siteHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		bounded(w, r)
		st := s.cfg.Site(r)
		if st == nil || st.Disabled {
			http.NotFound(w, r)
			return
		}
		next(w, r, st)
	}
}

// maxForm is the most a form of the visitors may send, but a form page, which takes files (see formRequest).
const maxForm = 16 << 10

// bounded bounds the body of a request to what a form of the visitors may send, before anything reads it: a GET has
// none (its form is in its address), a POST at most maxForm. Else a value read early (r.FormValue, which reads a form
// of parts whole, of up to 32 MB in memory and every file beyond that on the disk, where it stays) would take a body
// as large as anybody sends.
func bounded(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		r.Body, r.ContentLength = http.NoBody, 0
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
}

// posted checks that a form comes from a page of this host (see auth.SameOrigin) and reads it; title is the key of the
// title of the page that refuses it, that of the form.
func (s *Service) posted(title string, next siteHandler) siteHandler {
	return func(w http.ResponseWriter, r *http.Request, st *site.Site) {
		lang := s.languageOf(r, st, next0(r))
		if !auth.SameOrigin(r, s.cfg.TrustForwarded) {
			s.render(w, r, st, http.StatusForbidden, view{
				Lang: lang, Title: s.text(lang, title),
				Error: s.text(lang, "foreign"),
			})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxForm)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		next(w, r, st)
	}
}

// next0 is the return address a request names, before it is checked (see next).
func next0(r *http.Request) string {
	if value := r.FormValue("next"); value != "" {
		return value
	}
	return r.URL.Query().Get("next")
}

// next is where a visitor goes once signed in: a page of the site or the account, never the other functions of the
// site or another host.
func next(r *http.Request, st *site.Site) string {
	if target := next0(r); onward(st, target) {
		return target
	}
	return ""
}

// onward says whether a visitor may be sent on to target (see next): an address of the site, not of the editorial
// server, and none of its functions but the page of the accounts.
func onward(st *site.Site, target string) bool {
	return auth.IsLocalPath(target) && !strings.HasPrefix(target, "/_camus/") &&
		(!st.UnderFunctions(target) || target == st.FunctionPath(Function))
}

// view is what a page shows: the page of the server (web/account.html), or the forms of an account page (the template
// "page" of web/account-forms.html).
type view struct {
	Lang, Site, Home, Base string
	Title, Intro           string
	Heading                string // an account page: the title of what it shows, below its own
	Notice, Error          string
	// Form: signin | forgot | link | password | register | account | verify | subscribe | button | connect | invalid;
	// "": only the texts
	Form   string
	Action string // where the forms go
	Method string // of the forms: post, or get where they are taken elsewhere (see PageRequest.Elsewhere)
	// Elsewhere: the forms are taken at the host of the site (the preview): a password goes nowhere from here.
	Elsewhere bool
	// Do: what the form of a password does, welcome, reset or confirm; what the button of the form verify does,
	// verify or enter.
	Do string
	// WithoutPassword: the form of a password offers to go on without one, signing in by links (see links.go).
	WithoutPassword    bool
	Next, Token, Email string
	Name               string
	// LinkForm is the address of the form to ask for a link that signs in.
	LinkForm string
	// Forgot, Signup, Signin and Export are the addresses of the forms for a new password, to register (where the
	// site lets visitors), to sign in, and of the data of the account.
	Forgot, Signup, Signin, Export string
	Stamp                          string // the form to register: its stamp, the challenge of its proof of work
	Bits                           int    // and the zero bits the proof needs
	Again, AgainText               string // an invalid link: where to get a new one, and the text of the way there
	List                           string // the overview to subscribe to
	Weekly                         bool   // the form to subscribe: once a week is chosen
	Newsletter                     bool   // the overview sends its entries right away: no rhythm to choose
	// Mine: the form of the server to subscribe, with the address of the account signed in and no other.
	Mine  bool
	Lists []*held // the account: the overviews to subscribe to and those subscribed to
	// Services: the buttons of the services the site lets visitors sign in through (see providers.go), on the forms to
	// sign in and to register.
	Services []service
	// The account: Password, it has one; Fresh, it signed in otherwise a moment ago (see freshFor), so it
	// changes without the password what asks for it; Linked, the services it signs in through, Renew their buttons to
	// sign in anew, Unlinked the buttons of those the site offers besides; Choose, without a password, the address that
	// sends a link to choose one.
	Password, Fresh bool
	Linked          []linked
	Renew, Unlinked []service
	Choose          string
	// SignInPasskey: the form to sign in with a passkey, on the form to sign in, and on the account where it signs in
	// anew (see passkeys.go); AddPasskey: the form to add one to the account, whose passkeys are Passkeys, shown
	// where PasskeysShown (not where the forms are taken elsewhere).
	SignInPasskey, AddPasskey *passkeyOffer
	// JoinPasskey: the form of the link of an invitation or a registration to go on with a passkey (see
	// JoinWithPasskey).
	JoinPasskey   *passkeyOffer
	Passkeys      []passkeyRow
	PasskeysShown bool
	Button        string      // the form "button": its button
	Script        template.JS // an account page: the script of the proof of work, in the page
	PasskeyScript template.JS // an account page: the script of the passkeys, in the page
	T             map[string]string
}

// service is the button of a service to sign in through: its name and title, where it leads, what it says, and on the
// account a line about it.
type service struct {
	Name, Title, Link, Text, Hint string
}

// linked is a service an account signs in through: the line that says so, the button that ends it, and whether it may
// end (it is not the last way the account signs in).
type linked struct {
	Name, Title, Text, Remove string
	Removable                 bool
}

func (s *Service) render(w http.ResponseWriter, r *http.Request, st *site.Site, status int, page view) {
	if page.Lang == "" {
		page.Lang = st.Language()
	}
	page.Lang = s.language(page.Lang)
	page.Site, page.Base, page.T = s.cfg.Title(r, st), st.FunctionPath(Function), s.visitorTexts(page.Lang)
	if page.Home == "" {
		page.Home = s.home(r, st, s.languageOf(r, st, page.Next))
	}
	headers := w.Header()
	headers.Set("Content-Type", "text/html; charset=utf-8")
	headers.Set("Content-Security-Policy", csp)
	headers.Set("Cache-Control", "no-store")
	headers.Set("Referrer-Policy", "no-referrer")
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("X-Frame-Options", "DENY")
	headers.Set("X-Robots-Tag", "noindex, nofollow")
	w.WriteHeader(status)
	if err := pageTemplate.Execute(w, page); err != nil {
		s.cfg.Log.ErrorContext(r.Context(), "the page of the accounts could not be rendered", "err", err)
	}
}

func (s *Service) css(w http.ResponseWriter, r *http.Request) {
	asset(w, r, "account.css", "text/css; charset=utf-8")
}

// asset sends a file of web/, which the browser asks for again at each use (no-cache, by its ETag: mostly a 304), so
// that a new version of Camus shows at once.
func asset(w http.ResponseWriter, r *http.Request, name, contentType string) {
	data, _ := web.ReadFile("web/" + name)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", `"`+hashOf(string(data), 16)+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

// info says who is signed in, for a script of a theme (the pages of a site are the same for everybody and may come
// from a cache, so they cannot say it themselves), and where the forms of the accounts are: account, which signs in
// whoever is not signed in and to which a form posts do=logout to sign out, and register, where the site lets visitors
// register.
func (s *Service) info(w http.ResponseWriter, r *http.Request, st *site.Site, account string) {
	answer := map[string]any{"signed_in": false, "account": account}
	if st.Registration != "" {
		answer["register"] = account + "?" + doRegister
	}
	if principal := s.Authenticate(r); principal != nil {
		answer["signed_in"], answer["name"], answer["roles"] = true, principal.Name, principal.Roles
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(answer)
}

// problem is the status and the message for an error of a form; fallback names the text of a refusal.
func (s *Service) problem(lang string, err error, fallback string) (int, string) {
	var throttled *auth.ThrottledError
	switch {
	case errors.As(err, &throttled):
		minutes := (int(throttled.RetryAfter.Seconds()) + 60) / 60
		return http.StatusTooManyRequests, s.text(lang, "throttled", "minutes", strconv.Itoa(minutes))
	case errors.Is(err, ErrInvalidCredentials):
		return http.StatusUnauthorized, s.text(lang, fallback)
	case errors.Is(err, auth.ErrWeakPassword):
		return http.StatusUnprocessableEntity, s.text(lang, weakness(err))
	case errors.Is(err, ErrLink):
		return http.StatusGone, s.text(lang, "link.invalid")
	case errors.Is(err, ErrBrowser):
		return http.StatusForbidden, s.text(lang, "through.browser")
	case errors.Is(err, ErrPending):
		return http.StatusForbidden, s.text(lang, "pending")
	case errors.Is(err, ErrInvalid):
		return http.StatusUnprocessableEntity, s.text(lang, "email.invalid")
	case errors.Is(err, ErrNotOffered):
		return http.StatusNotFound, s.text(lang, "subscribe.unknown")
	case errors.Is(err, ErrReconfirm):
		return http.StatusForbidden, s.text(lang, "reconfirm")
	case errors.Is(err, ErrLastWay):
		return http.StatusConflict, s.text(lang, "account.services.last")
	case errors.Is(err, ErrPasskeyExpired):
		return http.StatusConflict, s.text(lang, "passkey.expired")
	case errors.Is(err, ErrTooManyPasskeys):
		return http.StatusConflict, s.text(lang, "passkey.many", "count", strconv.Itoa(maxPasskeys))
	case errors.Is(err, webauthn.ErrPasskey):
		return http.StatusUnprocessableEntity, s.text(lang, "passkey.refused")
	case errors.Is(err, ErrMail):
		s.cfg.Log.Error("an e-mail of the visitor accounts was not sent", "err", err)
		return http.StatusServiceUnavailable, s.text(lang, "mail.failed")
	}
	s.cfg.Log.Error("a form of the visitor accounts failed", "err", err)
	return http.StatusInternalServerError, s.text(lang, "failed")
}

// weakness names the text for what auth.CheckPassword found.
func weakness(err error) string {
	message := err.Error()
	for part, key := range map[string]string{
		"at least": "weak.short", "at most": "weak.long", "must not equal": "weak.name", "too common": "weak.common",
		"one repeated character": "weak.repeated", "invalid characters": "weak.invalid",
	} {
		if strings.Contains(message, part) {
			return key
		}
	}
	return "weak.other"
}
