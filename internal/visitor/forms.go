package visitor

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/site"
)

// The forms of the accounts (see "Visitor accounts" in docs/SITES.md): to sign in and out, to register and confirm the
// address, to ask for a link for a new password and to choose one through the link of an e-mail (an invitation too),
// to ask for a link that signs in (see links.go), and the account of whoever is signed in, with a new address confirmed
// through a link; with the buttons of the services the site lets visitors sign in through (see providers.go). They are
// on the account page of a site (the page type "account", see AccountPage), in its look and with its texts, else on
// the page of the server at Path. Its address shows by its query what it is asked for: nothing (the form to sign in,
// or the account of whoever is signed in), ?forgot, ?link, ?register, ?export (the data of the account), the links of
// the e-mails: ?welcome=…, ?reset=…, ?confirm=…, ?verify=…, ?enter=… (to sign in), ?through=… (to confirm the address a
// service gave, see through.go), ?connect=… (the link on to a service the account connects), and ?refused=…&via=… (why
// a service signed nobody in) or ?connected=… (the account connected a service). The forms post to the same address,
// with the field do saying what they do.

// TypeAccount is the type of an account page.
const TypeAccount = "account"

// What a form does (its field do), and what the query of the address asks for.
const (
	doSignin       = "signin"
	doLogout       = "logout"
	doForgot       = "forgot"
	doLink         = "link"  // to ask for a link that signs in (see links.go)
	doEnter        = "enter" // and to sign in with it
	doRegister     = "register"
	doWelcome      = "welcome"
	doReset        = "reset"
	doConfirm      = "confirm"
	doVerify       = "verify"
	doName         = "name"
	doEmail        = "email"
	doSubscription = "subscription"
	doPassword     = "password"
	doDelete       = "delete"
	doExport       = "export"
	doUnlink       = "unlink"
	doPasskey      = "passkey"        // a sign-in with a passkey (see passkeys.go)
	doPasskeyAdd   = "passkey-add"    // the account adds one
	doPasskeyDrop  = "passkey-remove" // and removes one
)

// accountForms answers a request to the forms of the accounts of a site.
type accountForms struct {
	s    *Service
	r    *http.Request
	st   *site.Site
	lang string // the language of the texts (a code of the site)
	// link is the address of the forms as the browser reaches it, for the links between them; action where they go.
	link, action string
	elsewhere    bool              // they are taken at the host of the site (see PageRequest.Elsewhere)
	texts        map[string]string // the texts of the account page; nil on the page of the server
}

// outcome is what a form did: the page to show and its status, or where the browser goes on.
type outcome struct {
	page     view
	status   int
	location string
}

// serverForms are the forms on the page of the server, for a site without an account page.
func (s *Service) serverForms(r *http.Request, st *site.Site) *accountForms {
	page := st.FunctionPath(Function)
	return &accountForms{s: s, r: r, st: st, lang: s.languageOf(r, st, next(r, st)), link: page, action: page}
}

// pageForms are the forms on an account page.
func (s *Service) pageForms(r *http.Request, st *site.Site, page PageRequest) *accountForms {
	return &accountForms{
		s: s, r: r, st: st, lang: page.Lang, link: cmp.Or(page.Link, page.Action), action: page.Action,
		elsewhere: page.Elsewhere, texts: textsOf(page.Fields),
	}
}

// textsOf are the texts among the fields of a page.
func textsOf(fields map[string]any) map[string]string {
	out := map[string]string{}
	for name, value := range fields {
		if text, ok := value.(string); ok {
			out[name] = text
		}
	}
	return out
}

// text is a text of the page (its field), or the text key of its language.
func (f *accountForms) text(field, key string, pairs ...string) string {
	return f.s.own(f.texts[field], f.lang, key, pairs...)
}

func (f *accountForms) view(title string) view {
	method := http.MethodPost
	if f.elsewhere {
		method = http.MethodGet
	}
	return view{
		Lang: f.lang, Title: f.s.text(f.lang, title), Action: f.action, Method: strings.ToLower(method),
		Elsewhere: f.elsewhere, Next: next(f.r, f.st),
	}
}

// to is the address of the forms asking for key ("": what they show by themselves), with the page to go to once signed
// in.
func (f *accountForms) to(key string) string {
	query := url.Values{}
	if target := next(f.r, f.st); target != "" {
		query.Set("next", target)
	}
	raw := query.Encode()
	switch {
	case key == "":
	case raw == "":
		raw = key
	default:
		raw = key + "&" + raw
	}
	if raw == "" {
		return f.link
	}
	if strings.Contains(f.link, "?") {
		return f.link + "&" + raw
	}
	return f.link + "?" + raw
}

// invalid shows that a link of an e-mail no longer holds, with the way to a new one.
func (f *accountForms) invalid(page view, err error, again, againText string) (view, int) {
	status, message := f.s.problem(f.lang, err, "failed")
	page.Error, page.Form, page.Intro = message, "invalid", ""
	if errors.Is(err, ErrLink) {
		page.Again, page.AgainText = again, againText
	}
	return page, status
}

// ---- What the address shows -----------------------------------------------------------------------------------

// shown is what the forms show to a GET by the query of the address (see the top of the file). Where they are taken
// elsewhere (the preview), they show only what needs no account and no link.
func (f *accountForms) shown() (view, int) {
	query := f.r.URL.Query()
	asks := func(key string) bool { return query.Has(key) || query.Get("do") == key }
	if !f.elsewhere {
		switch {
		case query.Get(doWelcome) != "":
			return f.choose(purposeInvite, query.Get(doWelcome))
		case query.Get(doReset) != "":
			return f.choose(purposeReset, query.Get(doReset))
		case query.Get(doConfirm) != "":
			return f.confirmation(query.Get(doConfirm))
		case query.Get(doVerify) != "":
			return f.verification(query.Get(doVerify))
		case query.Get(doEnter) != "":
			return f.entrance(query.Get(doEnter))
		case query.Get(doThrough) != "":
			return f.throughView(query.Get(doThrough))
		}
	}
	switch {
	case asks(doForgot):
		page := f.forgotView()
		page.Email = strings.TrimSpace(query.Get("email"))
		return page, http.StatusOK
	case asks(doLink):
		page := f.linkView()
		page.Email = strings.TrimSpace(query.Get("email"))
		return page, http.StatusOK
	case asks(doRegister) && f.st.Registration != "":
		page := f.registerView()
		page.Email, page.Name = strings.TrimSpace(query.Get("email")), cleanName(query.Get("name"))
		return page, http.StatusOK
	}
	if !f.elsewhere {
		if account := f.s.signedIn(f.r, f.st); account != nil {
			if name := query.Get(doConnect); name != "" && f.s.Connecting(f.r, f.st, account, name) {
				return f.connectView(name), http.StatusOK
			}
			page := f.accountView(account)
			f.serviceNotice(&page)
			return page, http.StatusOK
		}
	}
	page := f.signinView()
	page.Email = strings.TrimSpace(query.Get("email"))
	f.serviceNotice(&page)
	return page, http.StatusOK
}

// serviceNotice says what came of a sign-in through a service the site offers, or of connecting one (an address
// naming another says nothing: it is no text to show): why it signed nobody in, that a link confirms the address, or
// that the account connected it.
func (f *accountForms) serviceNotice(page *view) {
	query := f.r.URL.Query()
	via, reason := query.Get("via"), query.Get("refused")
	if reason == "" {
		via = query.Get("connected")
	}
	offered := slices.IndexFunc(f.s.servicesOf(f.st), func(p *provider) bool { return p.info.Name == via })
	if offered < 0 {
		return
	}
	title := f.s.servicesOf(f.st)[offered].info.Title
	switch reason {
	case "":
		page.Notice = f.s.text(f.lang, "account.services.connected", "title", title)
	case reasonPending:
		page.Notice = f.s.text(f.lang, "pending")
	case reasonSent:
		page.Notice = f.s.text(f.lang, "refused.sent", "title", title)
	default:
		if !slices.Contains(refusals, reason) {
			reason = auth.ReasonFailed
		}
		page.Error = f.s.text(f.lang, "refused."+reason, "title", title)
	}
}

// services are the buttons of the services the site lets visitors sign in through, to sign in and come back to next
// (""; the account), with the text of key ("signin.with": Sign in with Google).
func (f *accountForms) services(next, key string) []service {
	var out []service
	for _, offered := range f.s.servicesOf(f.st) {
		info := offered.info
		link := f.st.FunctionPath(AuthFunction + info.Name + "/start")
		if f.elsewhere { // the preview: the endpoints are those of the live server
			link = base(f.st) + link
		}
		if next != "" {
			link += "?" + url.Values{"next": {next}}.Encode()
		}
		out = append(out, service{
			Name: info.Name, Title: info.Title, Link: link, Text: f.s.text(f.lang, key, "title", info.Title),
		})
	}
	return out
}

func (f *accountForms) signinView() view {
	page := f.view("signin.title")
	page.Intro, page.Form, page.Forgot = f.text("signin", "signin.intro"), "signin", f.to(doForgot)
	page.LinkForm = f.to(doLink)
	if f.st.Registration != "" {
		page.Signup = f.to(doRegister)
	}
	page.Services = f.services(next(f.r, f.st), "signin.with")
	if !f.elsewhere {
		page.SignInPasskey = f.s.passkeyRequest(f.r, f.st, nil)
		f.passkeyScript(&page)
	}
	return page
}

// passkeyScript puts the script of the passkeys into an account page, which loads nothing from the server behind the
// site; the page of the server loads it.
func (f *accountForms) passkeyScript(page *view) {
	if f.texts != nil {
		page.PasskeyScript = template.JS(passkeyScript) //nolint:gosec // our own script
	}
}

// date is a day in the language of the forms, where the site is.
func (f *accountForms) date(t time.Time) string {
	return f.s.packs().Formats(f.lang).Date("medium", t.In(f.st.Location()))
}

func (f *accountForms) forgotView() view {
	page := f.view("forgot.title")
	page.Intro, page.Form, page.Signin = f.text("forgot", "forgot.intro"), "forgot", f.to("")
	return page
}

// linkView is the form to ask for a link that signs in.
func (f *accountForms) linkView() view {
	page := f.view("link.title")
	page.Intro, page.Form, page.Signin = f.s.text(f.lang, "link.intro"), "link", f.to("")
	return page
}

func (f *accountForms) registerView() view {
	page := f.view("register.title")
	page.Intro = f.s.text(f.lang, "register.intro")
	if f.st.Registration == site.RegistrationApproval {
		page.Intro += " " + f.s.text(f.lang, "register.approval")
	}
	if own := strings.TrimSpace(f.texts["register"]); own != "" {
		page.Intro = own
	}
	page.Form, page.Stamp, page.Bits, page.Signin = "register", f.s.formStamp(f.st), powBits, f.to("")
	page.Services = f.services(next(f.r, f.st), "register.with")
	if f.texts != nil { // in the page, which loads nothing from the server behind the site
		page.Script = template.JS(accountScript) //nolint:gosec // our own script
	}
	return page
}

func (f *accountForms) passwordView(purpose string) view {
	do, title := doWelcome, "welcome.title"
	if purpose == purposeReset {
		do, title = doReset, "reset.title"
	}
	page := f.view(title)
	page.Form, page.Do, page.WithoutPassword = "password", do, purpose == purposeInvite
	return page
}

// choose is the form of the link of an invitation or for a new password, to choose the password; an invitation is
// taken up with a passkey or without a password too.
func (f *accountForms) choose(purpose, token string) (view, int) {
	page := f.passwordView(purpose)
	page.Token = token
	account, err := f.s.Link(f.r.Context(), f.st, purpose, token)
	if err != nil {
		return f.invalid(page, err, f.to(doForgot), "link.ask")
	}
	page.Email, page.Intro = account.Email, f.s.text(f.lang, page.Do+".intro", "email", account.Email)
	if page.WithoutPassword {
		page.JoinPasskey = f.s.passkeyJoin(f.r, f.st, purpose, token, account)
		f.passkeyScript(&page)
	}
	return page, http.StatusOK
}

func (f *accountForms) confirmView() view {
	page := f.view("confirm.title")
	page.Form, page.Do, page.WithoutPassword = "password", doConfirm, true
	return page
}

// confirmation is the form of the link of a registration, to choose the password, or to go on with a passkey (for
// the account the registration makes, whose ID it picks) or without a password.
func (f *accountForms) confirmation(token string) (view, int) {
	page := f.confirmView()
	page.Token = token
	claims, err := f.s.registered(f.r.Context(), f.st, token)
	if err != nil {
		return f.invalid(page, err, f.to(doRegister), "register.again")
	}
	page.Email, page.Intro = claims.Email, f.s.text(f.lang, "confirm.intro", "email", claims.Email)
	page.JoinPasskey = f.s.passkeyJoin(f.r, f.st, purposeRegister, token,
		&Account{ID: newID(), Email: claims.Email, Name: claims.Name})
	f.passkeyScript(&page)
	return page, http.StatusOK
}

// verification is the button of the link to a new address.
func (f *accountForms) verification(token string) (view, int) {
	page := f.view("verify.title")
	page.Token = token
	claims, err := f.s.emailChangeOf(f.r.Context(), f.st, token)
	if err != nil {
		return f.invalid(page, err, f.to(""), "account.open")
	}
	page.Form, page.Do, page.Intro = "verify", doVerify, f.s.text(f.lang, "verify.intro", "email", claims.New)
	return page, http.StatusOK
}

// connectView leads on to the service name the account connects (see Connect): a link, which the forms of the page
// cannot be.
func (f *accountForms) connectView(name string) view {
	title := f.s.ProviderTitle(name)
	page := f.view("account.services.connect")
	page.Title = f.s.text(f.lang, "account.services.connect", "title", title)
	page.Form, page.Signin = "connect", f.link
	page.Intro = f.s.text(f.lang, "connect.intro", "title", title)
	page.Services = []service{{
		Name: name, Title: title,
		Link: f.st.FunctionPath(AuthFunction+name+"/start") + "?" + url.Values{"next": {f.link}}.Encode(),
		Text: f.s.text(f.lang, "connect.continue", "title", title),
	}}
	return page
}

// throughView is the button of the link that confirms the address a service gave (see through.go), in the browser
// that signed in through the service.
func (f *accountForms) throughView(token string) (view, int) {
	page := f.view("through.title")
	page.Token = token
	claims, err := f.s.throughOf(f.r, f.st, token)
	if err != nil {
		return f.invalid(page, err, f.to(""), "signin.submit")
	}
	page.Form, page.Do = "verify", doThrough
	page.Intro = f.s.text(f.lang, "through.intro", "email", claims.Email, "title", f.s.ProviderTitle(claims.Provider))
	return page, http.StatusOK
}

// through takes the button of the link that confirms the address a service gave: the sign-in goes on as if the
// service had confirmed it.
func (f *accountForms) through(w http.ResponseWriter) outcome {
	target, err := f.s.Through(w, f.r, f.st, f.r.PostFormValue("token"))
	if err != nil {
		shown, status := f.invalid(f.view("through.title"), err, f.to(""), "signin.submit")
		return outcome{page: shown, status: status}
	}
	return outcome{location: target}
}

// entrance is the button of a link that signs in: the link itself does not, since programs open the links of
// e-mails to check them.
func (f *accountForms) entrance(token string) (view, int) {
	page := f.view("enter.title")
	page.Token = token
	account, err := f.s.Link(f.r.Context(), f.st, purposeSignIn, token)
	if err != nil {
		return f.invalid(page, err, f.to(doLink), "link.ask")
	}
	page.Form, page.Do, page.Intro = "verify", doEnter, f.s.text(f.lang, "enter.intro", "email", account.Email)
	return page, http.StatusOK
}

func (f *accountForms) accountView(account *Account) view {
	lists, err := f.s.subscriptionsOf(f.r, f.st, account.Email)
	if err != nil {
		f.s.cfg.Log.ErrorContext(f.r.Context(), "the subscriptions of an account could not be read", "site", f.st.Name,
			"account", account.ID, "err", err)
	}
	page := f.view("account.title")
	page.Intro = f.text("intro", "account.intro", "email", account.Email)
	page.Form, page.Email, page.Name, page.Lists = "account", account.Email, account.Name, lists
	page.Export = f.to(doExport)
	page.Password, page.Fresh = account.PasswordHash != "", f.s.fresh(f.r, f.st)
	if !page.Password {
		page.Choose = f.to(doForgot) + "&" + url.Values{"email": {account.Email}}.Encode()
	}
	for _, identity := range account.Identities {
		title := f.s.ProviderTitle(identity.Provider)
		page.Linked = append(page.Linked, linked{
			Name: identity.Provider, Title: title, Text: f.s.text(f.lang, "account.services.linked", "title", title),
			Remove:    f.s.text(f.lang, "account.services.remove", "title", title),
			Removable: page.Password || account.Links || len(account.Identities)+len(account.Passkeys) > 1,
		})
	}
	f.passkeysOf(&page, account)
	for _, button := range f.services(f.link, "signin.with") {
		if _, ok := account.Identity(button.Name); ok {
			button.Text = f.s.text(f.lang, "signin.again", "title", button.Title)
			page.Renew = append(page.Renew, button)
		} else {
			button.Text = f.s.text(f.lang, "account.services.connect", "title", button.Title)
			button.Hint = f.s.text(f.lang, "account.services.offer", "title", button.Title)
			page.Unlinked = append(page.Unlinked, button)
		}
	}
	return page
}

// passkeysOf shows the passkeys of the account, and the offer to add one (up to maxPasskeys); for an account without
// password that did not sign in a moment ago, the offer to sign in again with one of them.
func (f *accountForms) passkeysOf(page *view, account *Account) {
	if f.elsewhere {
		return
	}
	page.PasskeysShown = true
	ways := len(account.Identities) + len(account.Passkeys)
	for _, key := range account.Passkeys {
		line := f.s.text(f.lang, "passkey.unused", "since", f.date(key.Created))
		if !key.LastUsed.IsZero() {
			line = f.s.text(f.lang, "passkey.used", "since", f.date(key.Created), "used", f.date(key.LastUsed))
		}
		page.Passkeys = append(page.Passkeys, passkeyRow{
			ID: key.ID, Name: key.Name, Text: line, Removable: page.Password || account.Links || ways > 1,
		})
	}
	if len(account.Passkeys) < maxPasskeys {
		page.AddPasskey = f.s.passkeyCreation(f.r, f.st, account)
	}
	if !page.Password && !page.Fresh && len(account.Passkeys) > 0 {
		page.SignInPasskey = f.s.passkeyRequest(f.r, f.st, account)
	}
	f.passkeyScript(page)
}

// ---- What the forms do ----------------------------------------------------------------------------------------

// act does what a form asks for by its field do. A form of the account sends whoever is not signed in to sign in.
func (f *accountForms) act(w http.ResponseWriter) outcome {
	switch do := f.r.PostFormValue("do"); do {
	case doSignin:
		return f.signin(w)
	case doPasskey:
		return f.passkeySignIn(w)
	case doLogout:
		f.s.Logout(w, f.r)
		target := next(f.r, f.st)
		if target == "" {
			target = f.s.home(f.r, f.st, f.lang)
		}
		return outcome{location: target}
	case doForgot:
		return f.forgot()
	case doLink:
		return f.askLink()
	case doEnter:
		return f.enter(w)
	case doThrough:
		return f.through(w)
	case doWelcome:
		return f.choosePassword(w, purposeInvite)
	case doReset:
		return f.choosePassword(w, purposeReset)
	case doRegister:
		return f.register()
	case doConfirm:
		return f.confirm(w)
	case doVerify:
		return f.verify()
	case doName, doEmail, doSubscription, doPassword, doDelete, doUnlink, doConnect, doPasskeyAdd, doPasskeyDrop:
		account := f.s.signedIn(f.r, f.st)
		if account == nil {
			return outcome{location: f.to("")}
		}
		return f.change(w, do, account)
	}
	page, _ := f.shown() // no browser sends it
	return outcome{page: page, status: http.StatusBadRequest}
}

func (f *accountForms) signin(w http.ResponseWriter) outcome {
	page := f.signinView()
	page.Email = strings.TrimSpace(f.r.PostFormValue("email"))
	account, err := f.s.Login(f.r, f.st, page.Email, f.r.PostFormValue("password"))
	if err != nil {
		status, message := f.s.problem(f.lang, err, "signin.failed")
		page.Error = message
		return outcome{page: page, status: status}
	}
	f.s.Issue(w, f.r, f.st, account)
	target := page.Next
	if target == "" {
		target = f.link // the account
	}
	return outcome{location: target}
}

// passkeySignIn signs in the account whose passkey answered the form to sign in; who is signed in already signs in
// anew, so that a change asks no password for a while (see fresh).
func (f *accountForms) passkeySignIn(w http.ResponseWriter) outcome {
	account, err := f.s.PasskeySignIn(f.r, f.st, f.r.PostFormValue("token"), f.r.PostFormValue("credential"))
	if err != nil {
		page := f.signinView()
		if signedIn := f.s.signedIn(f.r, f.st); signedIn != nil {
			page = f.accountView(signedIn)
		}
		status, message := f.s.problem(f.lang, err, "passkey.failed")
		page.Error = message
		return outcome{page: page, status: status}
	}
	f.s.issueSession(w, f.r, f.st, account, viaPasskey)
	target := next(f.r, f.st)
	if target == "" {
		target = f.link // the account
	}
	return outcome{location: target}
}

func (f *accountForms) forgot() outcome {
	page := f.forgotView()
	page.Email = strings.TrimSpace(f.r.PostFormValue("email"))
	if err := f.s.Forgot(f.r, f.st, page.Email); err != nil {
		_, page.Error = f.s.problem(f.lang, err, "failed")
		return outcome{page: page, status: http.StatusTooManyRequests}
	}
	page.Form, page.Intro, page.Notice = "", "", f.s.text(f.lang, "forgot.sent")
	return outcome{page: page, status: http.StatusOK}
}

// askLink sends a link that signs in: to the address of the form, or to that of the account signed in, which signs in
// anew so (see fresh).
func (f *accountForms) askLink() outcome {
	if account := f.s.signedIn(f.r, f.st); account != nil {
		err := f.s.SendSignInLink(f.r, f.st, account.Email, "")
		return f.answer(account, err, "link.sent.account", "email", account.Email)
	}
	page := f.linkView()
	page.Email = strings.TrimSpace(f.r.PostFormValue("email"))
	if err := f.s.SendSignInLink(f.r, f.st, page.Email, page.Next); err != nil {
		_, page.Error = f.s.problem(f.lang, err, "failed")
		return outcome{page: page, status: http.StatusTooManyRequests}
	}
	page.Form, page.Intro, page.Notice = "", "", f.s.text(f.lang, "link.sent")
	return outcome{page: page, status: http.StatusOK}
}

// enter signs in with a link, and goes on to the page the link names, else to the account.
func (f *accountForms) enter(w http.ResponseWriter) outcome {
	account, err := f.s.LinkSignIn(f.r, f.st, f.r.PostFormValue("token"))
	if err != nil {
		shown, status := f.invalid(f.view("enter.title"), err, f.to(doLink), "link.ask")
		return outcome{page: shown, status: status}
	}
	f.s.issueSession(w, f.r, f.st, account, viaLink)
	return outcome{location: cmp.Or(next(f.r, f.st), f.link)}
}

// choosePassword takes the form of the link of an invitation or for a new password: the password, or for an invitation
// a passkey (the field credential) or none (links).
func (f *accountForms) choosePassword(w http.ResponseWriter, purpose string) outcome {
	r, token := f.r, f.r.PostFormValue("token")
	again := func(status int, message string) outcome { // the page of the link again, with what went wrong
		shown, _ := f.choose(purpose, token)
		shown.Error = message
		return outcome{page: shown, status: status}
	}
	var (
		account *Account
		err     error
		via     = viaPassword
	)
	without := purpose == purposeInvite
	switch {
	case without && r.PostFormValue("credential") != "":
		via = viaPasskey
		account, err = f.s.JoinWithPasskey(r, f.st, purpose, token, r.PostFormValue("ceremony"),
			r.PostFormValue("credential"))
	case without && r.PostFormValue("links") != "":
		via = viaLink
		account, err = f.s.TakeUp(r.Context(), f.st, token)
	case r.PostFormValue("password") != r.PostFormValue("repeat"):
		if _, err = f.s.Link(r.Context(), f.st, purpose, token); err == nil {
			return again(http.StatusUnprocessableEntity, f.s.text(f.lang, "password.differ"))
		}
	default:
		account, err = f.s.Redeem(r.Context(), f.st, purpose, token, r.PostFormValue("password"))
	}
	if errors.Is(err, ErrLink) {
		page := f.passwordView(purpose)
		shown, status := f.invalid(page, err, f.to(doForgot), "link.ask")
		return outcome{page: shown, status: status}
	}
	if err != nil {
		return again(f.s.problem(f.lang, err, "failed"))
	}
	f.signIn(w, account, via)
	return outcome{location: f.s.home(f.r, f.st, f.lang)}
}

// signIn signs the account in as it came: with its password (see Service.Issue), else via a link or a passkey.
func (f *accountForms) signIn(w http.ResponseWriter, account *Account, via string) {
	if via == viaPassword {
		f.s.Issue(w, f.r, f.st, account)
		return
	}
	f.s.issueSession(w, f.r, f.st, account, via)
}

func (f *accountForms) register() outcome {
	if f.st.Registration == "" {
		return outcome{page: f.signinView(), status: http.StatusNotFound}
	}
	page := f.registerView()
	page.Email, page.Name = strings.TrimSpace(f.r.PostFormValue("email")), cleanName(f.r.PostFormValue("name"))
	err := f.s.human(f.r, f.st)
	if err != nil {
		countTurnedAway(f.r.Context(), f.st.Name, formRegister, err)
	}
	switch {
	case errors.Is(err, errForm):
		page.Error = f.s.text(f.lang, "register.expired")
		return outcome{page: page, status: http.StatusUnprocessableEntity}
	case errors.Is(err, errScript):
		page.Error = f.s.text(f.lang, "register.script")
		return outcome{page: page, status: http.StatusUnprocessableEntity}
	case errors.Is(err, errBot): // answered as if it had been taken
		f.s.cfg.Log.WarnContext(f.r.Context(), "a registration looks automated", "site", f.st.Name)
	default:
		in := Registration{Email: page.Email, Name: page.Name, Next: page.Next}
		if err := f.s.SignUp(f.r, f.st, in); err != nil {
			var status int
			status, page.Error = f.s.problem(f.lang, err, "failed")
			return outcome{page: page, status: status}
		}
	}
	page.Form, page.Intro, page.Script = "", "", ""
	page.Notice = f.text("registered", "register.sent")
	return outcome{page: page, status: http.StatusOK}
}

// confirm takes the form of the link of a registration: the password, a passkey (the field credential) or none
// (links).
func (f *accountForms) confirm(w http.ResponseWriter) outcome {
	r, page := f.r, f.confirmView()
	page.Token = r.PostFormValue("token")
	invalid := func(err error) outcome {
		shown, status := f.invalid(page, err, f.to(doRegister), "register.again")
		return outcome{page: shown, status: status}
	}
	again := func(status int, message string) outcome { // the page of the link again, with what went wrong
		shown, _ := f.confirmation(page.Token)
		shown.Error = message
		return outcome{page: shown, status: status}
	}
	claims, err := f.s.registered(r.Context(), f.st, page.Token)
	if err != nil {
		return invalid(err)
	}
	var account *Account
	via := viaPassword
	switch {
	case r.PostFormValue("credential") != "":
		via = viaPasskey
		account, err = f.s.JoinWithPasskey(r, f.st, purposeRegister, page.Token, r.PostFormValue("ceremony"),
			r.PostFormValue("credential"))
	case r.PostFormValue("links") != "":
		via = viaLink
		account, err = f.s.ConfirmByLinks(r, f.st, page.Token)
	case r.PostFormValue("password") != r.PostFormValue("repeat"):
		return again(http.StatusUnprocessableEntity, f.s.text(f.lang, "password.differ"))
	default:
		account, err = f.s.Confirm(r, f.st, page.Token, r.PostFormValue("password"))
	}
	switch {
	case errors.Is(err, ErrLink):
		return invalid(err)
	case err != nil:
		return again(f.s.problem(f.lang, err, "failed"))
	case account.Pending:
		page.Form, page.Intro, page.Notice = "", "", f.s.text(f.lang, "confirm.pending")
		return outcome{page: page, status: http.StatusOK}
	}
	f.signIn(w, account, via)
	target := claims.Next
	if !onward(f.st, target) {
		target = f.s.home(f.r, f.st, f.lang)
	}
	return outcome{location: target}
}

func (f *accountForms) verify() outcome {
	page := f.view("verify.title")
	account, err := f.s.ConfirmEmail(f.r, f.st, f.r.PostFormValue("token"))
	switch {
	case errors.Is(err, ErrExists):
		page.Error = f.s.text(f.lang, "verify.taken")
		return outcome{page: page, status: http.StatusConflict}
	case err != nil:
		shown, status := f.invalid(page, err, f.to(""), "account.open")
		return outcome{page: shown, status: status}
	}
	page.Notice = f.s.text(f.lang, "verify.done", "email", account.Email)
	return outcome{page: page, status: http.StatusOK}
}

// change does what a form of the account asks for.
func (f *accountForms) change(w http.ResponseWriter, do string, account *Account) outcome {
	r, st := f.r, f.st
	switch do {
	case doName:
		updated, err := f.s.Rename(r.Context(), st, account, r.PostFormValue("name"))
		if err != nil {
			return f.answer(account, err, "")
		}
		return f.answer(updated, nil, "account.name.saved")
	case doEmail:
		email := NormalizeEmail(r.PostFormValue("email"))
		err := f.s.RequestEmail(r, st, account, email, r.PostFormValue("password"))
		return f.answer(account, err, "account.email.sent", "email", email)
	case doSubscription:
		return f.subscription(account)
	case doConnect:
		name := r.PostFormValue("provider")
		if err := f.s.Connect(w, r, st, account, name, r.PostFormValue("password")); err != nil {
			return f.answer(account, err, "")
		}
		target := f.link + "?"
		if strings.Contains(f.link, "?") {
			target = f.link + "&"
		}
		return outcome{location: target + url.Values{doConnect: {name}}.Encode()}
	case doUnlink:
		name := r.PostFormValue("provider")
		updated, err := f.s.Unlink(r, st, account, name, r.PostFormValue("password"))
		if err != nil {
			return f.answer(account, err, "")
		}
		return f.answer(updated, nil, "account.services.removed", "title", f.s.ProviderTitle(name))
	case doPasskeyAdd:
		updated, err := f.s.AddPasskey(r, st, account, r.PostFormValue("token"), r.PostFormValue("credential"),
			r.PostFormValue("name"), r.PostFormValue("password"))
		if err != nil {
			return f.answer(account, err, "")
		}
		return f.answer(updated, nil, "passkey.added")
	case doPasskeyDrop:
		updated, err := f.s.RemovePasskey(r, st, account, r.PostFormValue("id"), r.PostFormValue("password"))
		if err != nil {
			return f.answer(account, err, "")
		}
		return f.answer(updated, nil, "passkey.removed")
	case doPassword:
		if r.PostFormValue("password") != r.PostFormValue("repeat") {
			page := f.accountView(account)
			page.Error = f.s.text(f.lang, "password.differ")
			return outcome{page: page, status: http.StatusUnprocessableEntity}
		}
		updated, err := f.s.ChangePassword(r, st, account, r.PostFormValue("current"), r.PostFormValue("password"))
		if err != nil {
			return f.answer(account, err, "")
		}
		f.s.Issue(w, r, st, updated)
		return f.answer(updated, nil, "account.password.saved")
	}
	if err := f.s.Remove(r, st, account, r.PostFormValue("password")); err != nil {
		return f.answer(account, err, "")
	}
	f.s.clearCookie(w, r)
	page := f.view("deleted.title")
	page.Notice = f.s.text(f.lang, "deleted.text")
	return outcome{page: page, status: http.StatusOK}
}

// answer shows the account again, with what came of a change.
func (f *accountForms) answer(account *Account, err error, notice string, pairs ...string) outcome {
	page := f.accountView(account)
	status := http.StatusOK
	if err != nil {
		status, page.Error = f.s.problem(f.lang, err, "account.wrong")
	} else {
		page.Notice = f.s.text(f.lang, notice, pairs...)
	}
	return outcome{page: page, status: status}
}

// subscription sets how the account gets the e-mails of an overview, by the field rhythm: soon, weekly or off (from
// the account, or from the form of the server to subscribe).
func (f *accountForms) subscription(account *Account) outcome {
	r, st := f.r, f.st
	list := listOf(r, st)
	switch rhythm := r.PostFormValue("rhythm"); rhythm {
	case rhythmSoon, rhythmWeekly:
		overview, err := f.s.subscribeAccount(r, st, account, list, rhythm == rhythmWeekly)
		return f.answer(account, err, doneText(rhythm == rhythmWeekly), "email", account.Email,
			"title", overview.Title)
	case rhythmOff:
		title := list
		if overview, ok := f.s.offered(r, st, list); ok {
			title = overview.Title
		}
		var err error
		subscriptions := f.s.cfg.Subscriptions
		if list == "" || subscriptions == nil {
			err = ErrNotOffered
		} else if _, err = subscriptions.RemoveSubscriber(r.Context(), st.Name, list, account.Email); err == nil {
			f.s.cfg.Log.InfoContext(r.Context(), "visitor unsubscribed", "site", st.Name, "list", list,
				"account", account.ID)
		}
		return f.answer(account, err, "unsubscribe.done", "email", account.Email, "title", title)
	}
	page := f.accountView(account) // no browser sends it
	return outcome{page: page, status: http.StatusBadRequest}
}

// ---- The account page -----------------------------------------------------------------------------------------

// doneKey carries what a form sent to an account page did, to the page that shows it (see accountRequest).
type doneKey struct{}

// accountTarget is the account page a request is for, with its site (see Pages).
type accountTarget struct {
	st   *site.Site
	page Page
}

type accountKey struct{}

// accountRequest takes what is sent to an account page (see Pages): its forms, which go on to next as a GET that shows
// what they did, or to another address; ?export, the data of whoever is signed in; and its view .json, which says who
// is signed in (see info).
func (s *Service) accountRequest(w http.ResponseWriter, r *http.Request, next http.Handler) {
	at, _ := r.Context().Value(accountKey{}).(accountTarget)
	if s.sitePath(r, at.st, r.URL.Path) != at.page.Path {
		s.info(w, r, at.st, (&url.URL{Path: s.address(r, at.st, at.page.Path)}).EscapedPath())
		return
	}
	if r.Method != http.MethodPost {
		if account := s.signedIn(r, at.st); account != nil {
			s.export(w, r, at.st, account)
			return
		}
		next.ServeHTTP(w, r) // to sign in first
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if !auth.SameOrigin(r, s.cfg.TrustForwarded) {
		http.Error(w, "the form comes from another site", http.StatusForbidden)
		return
	}
	link := r.URL.EscapedPath()
	posted := &accountForms{
		s: s, r: r, st: at.st, lang: at.page.Lang, link: link, action: link, texts: at.page.Texts,
	}
	if posted.texts == nil {
		posted.texts = map[string]string{}
	}
	done := posted.act(w)
	if done.location != "" {
		s.redirect(w, r, at.st, done.location)
		return
	}
	get := r.Clone(context.WithValue(r.Context(), doneKey{}, done)) // with the form it read
	get.Method, get.Body, get.ContentLength = http.MethodGet, http.NoBody, 0
	next.ServeHTTP(w, get)
}

// AccountPage is what an account page shows to a request below its title, and the status of the answer: what became
// of a form sent to it (see Pages), else what its address asks for (see the top of the file). The introductions are
// those of the page, where it has them, else those of its language.
func (s *Service) AccountPage(r *http.Request, st *site.Site, page PageRequest) (template.HTML, int) {
	shown, status := view{}, 0
	if done, ok := r.Context().Value(doneKey{}).(outcome); ok {
		shown, status = done.page, done.status
	} else {
		shown, status = s.pageForms(r, st, page).shown()
	}
	if shown.Form != "account" {
		shown.Heading = shown.Title
	}
	shown.T = s.visitorTexts(shown.Lang)
	var out bytes.Buffer
	if err := pageTemplate.ExecuteTemplate(&out, "page", shown); err != nil {
		s.cfg.Log.ErrorContext(r.Context(), "the forms of an account page could not be rendered", "err", err)
		return "", http.StatusInternalServerError
	}
	return template.HTML(out.String()), status //nolint:gosec // the template escaped it
}

// accountScript is the script that finds the proof of work before the form to register is sent: in the page, which
// loads nothing from the server behind the site.
var accountScript, _ = web.ReadFile("web/account.js")

// passkeyScript is the script of the passkeys (see passkeys.go), in an account page alike.
var passkeyScript, _ = web.ReadFile("web/passkey.js")

// SignInAt is where a browser that may not open a protected page goes to sign in (see authz.Policy): the account page
// of the site in the language of the address it asked for, else the page of the server (see accountPage).
func (s *Service) SignInAt(r *http.Request) string {
	if st := s.cfg.Site(r); st != nil {
		return s.accountPage(r, st, s.languageOf(r, st, r.URL.Path))
	}
	return site.DefaultFunctionsPrefix + Function
}

// accountLink is where the links of the e-mails of a site lead, at its public address: its account page in the
// language of the request (see hostsLanguage), else the page of the server, on the hosts of the request where those of
// the languages count; with the key of the link (welcome, reset, confirm, verify) and its token, or without.
func (s *Service) accountLink(r *http.Request, st *site.Site, key, token string) string {
	lang := s.hostsLanguage(r, st)
	link := base(st) + st.FunctionPath(Function)
	if hostLang, ok := s.hostsOf(r, st); ok {
		link = strings.TrimSuffix(st.BaseURLOf(hostLang), "/") + st.FunctionPath(Function)
	}
	if page, ok := s.accountFor(r, st, lang); ok {
		link = st.URL((&url.URL{Path: page.Path}).EscapedPath())
	}
	switch {
	case key == "":
		return link
	case token == "":
		return link + "?" + key
	}
	return link + "?" + key + "=" + url.QueryEscape(token)
}
