package visitor

import (
	"bytes"
	"context"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/site"
)

// Subscribe pages (the page type "subscribe"): a page of the site with the form to subscribe to its overviews, in the
// look of the site and with the texts of the page (see "E-mail subscriptions" in docs/SITES.md). A page names an
// overview (its field list), or visitors choose there among those of its language. The form posts to the page itself
// (see Service.SubscribePage), and the links of the e-mails lead there as well: to confirm (?confirm=…) and to end a
// subscription (?unsubscribe=…, also with one click from the mail program). Nothing of it points at the server behind
// the site. A site without a subscribe page has the form of SubscribePath.

// TypeSubscribe is the type of a subscribe page.
const TypeSubscribe = "subscribe"

// The fields of a request to a subscribe page that carry the token of a link of an e-mail.
const (
	fieldConfirm     = "confirm"
	fieldUnsubscribe = "unsubscribe"
)

// Offer is what a site offers its visitors on pages of its own: the overviews to subscribe to by e-mail, its subscribe
// pages, its account pages (see forms.go) and its form pages (see formpage.go).
type Offer struct {
	Overviews []Overview // the overviews that offer a subscription, sorted by their address
	Subscribe []Page     // the subscribe pages that everybody may see, sorted by their address
	Account   []Page     // the account pages that everybody may see, sorted by their address
	// Forms are the addresses of the pages that take a form, protected ones too (the page itself sees to who may send
	// it), sorted: its form pages, and the pages that show the form of a form page in an element (see
	// render.Env.FormOf).
	Forms []string
	// Uploads are those of Forms whose form has a field for files (an element form-file), sorted: they take a form with
	// files (see formRequest).
	Uploads []string
	// Comments are the pages that take comments by the settings of the site and their type, by their addresses (see
	// comments.go); whether they are open now each request asks (site.Site.CommentsOn).
	Comments map[string]CommentPage
}

// Page is a subscribe page or an account page of a site.
type Page struct {
	Path string // its public address
	Lang string // its language
	List string // a subscribe page: the public address of the overview it names (see PageList); "": visitors choose
	// Texts are the texts of an account page (its fields), for what its forms did (see AccountPage).
	Texts map[string]string
}

// PageList is the public address of the overview a subscribe page names in its field list ("ref:/programm"), or ""
// where it names none.
func PageList(field any) string {
	ref, _ := field.(string)
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "ref:")
	if !strings.HasPrefix(ref, "/") || strings.ContainsAny(ref, "?#") {
		return ""
	}
	return path.Clean(ref)
}

// PageFor is the subscribe page where the overview at list, in the language lang, is subscribed to: the page that
// names it, else one in its language where visitors choose, else one in any language where they choose; false: the
// site has none, and the form of SubscribePath takes the subscription.
func (o Offer) PageFor(list, lang string) (Page, bool) {
	choose, elsewhere := -1, -1
	for i, page := range o.Subscribe {
		switch {
		case page.List == list:
			return page, true
		case page.List != "":
		case page.Lang == lang && choose < 0:
			choose = i
		case elsewhere < 0:
			elsewhere = i
		}
	}
	switch {
	case choose >= 0:
		return o.Subscribe[choose], true
	case elsewhere >= 0:
		return o.Subscribe[elsewhere], true
	}
	return Page{}, false
}

// AccountFor is the account page of the language lang, else one of any language; false: the site has none, and the
// page of the server at Path has the forms of the accounts.
func (o Offer) AccountFor(lang string) (Page, bool) {
	for _, page := range o.Account {
		if page.Lang == lang {
			return page, true
		}
	}
	if len(o.Account) > 0 {
		return o.Account[0], true
	}
	return Page{}, false
}

// isSubscribe says whether a subscribe page is at a public address.
func (o Offer) isSubscribe(address string) bool {
	return slices.ContainsFunc(o.Subscribe, func(page Page) bool { return page.Path == address })
}

// accountAt is the account page an address is for: the page, or its view .json ("/index.json" for the home page,
// "/en/index.json" for that of a language).
func (o Offer) accountAt(address string) (Page, bool) {
	for _, page := range o.Account {
		if page.Path == address || jsonView(page.Path) == address || page.Path+"/index.json" == address {
			return page, true
		}
	}
	return Page{}, false
}

// jsonView is the address of the view .json of a page.
func jsonView(address string) string {
	if address == "/" {
		address = "/index"
	}
	return address + ".json"
}

// postedKey marks a request whose form was sent to a subscribe page (see Pages).
type postedKey struct{}

// Pages lets the pages of a site for its visitors take what is sent to them, at their own addresses: the form of a
// subscribe page, the forms of an account page (see accountRequest) and the form of a form page, or of a page that
// shows one (see formRequest). A POST to a subscribe page goes on to next, which renders the page, as a GET with the
// form it sent; SubscribePage, which the page shows, does then what the form asks (and FormPage for a form). The form
// must come from a page of the host (see auth.SameOrigin), but for the one click with which a mail program ends a
// subscription by itself (List-Unsubscribe-Post): it comes from no page, and the link is the proof.
// guard wraps what the pages take, before what the site offers is read, which reads all of its pages (the editorial
// server: its sign-in); nil: nothing. Every other request goes on as it is. Nothing reads more of a request than a form
// of the visitors may send (see bounded): a GET nothing, which a page that shows a form reads early, a POST at most
// maxForm, but the form of a form page, which takes files and bounds its body by them (see formRequest).
func (s *Service) Pages(next http.Handler, guard func(http.Handler) http.Handler) http.Handler {
	pages := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st := s.cfg.Site(r)
		if st == nil || st.Disabled {
			s.boundedNext(w, r, next)
			return
		}
		offer, address := s.offer(r, st), s.sitePath(r, st, r.URL.Path)
		if page, ok := offer.accountAt(address); ok {
			bounded(w, r)
			target := context.WithValue(r.Context(), accountKey{}, accountTarget{st, page})
			s.accountRequest(w, r.WithContext(target), next)
			return
		}
		if r.Method == http.MethodPost && offer.isSubscribe(address) {
			s.subscribeRequest(w, r, next)
			return
		}
		if page, ok := offer.Comments[address]; ok && r.Method == http.MethodPost && r.URL.Query().Has(CommentQuery) {
			s.commentRequest(w, r, st, page)
			return
		}
		if r.Method == http.MethodPost && slices.Contains(offer.Forms, address) {
			s.formRequest(w, r, next, slices.Contains(offer.Uploads, address))
			return
		}
		s.boundedNext(w, r, next)
	}))
	if guard != nil {
		pages = guard(pages)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !forPages(r) {
			s.boundedNext(w, r, next)
			return
		}
		pages.ServeHTTP(w, r)
	})
}

// boundedNext sends a request on to next with its body bounded (see bounded).
func (*Service) boundedNext(w http.ResponseWriter, r *http.Request, next http.Handler) {
	bounded(w, r)
	next.ServeHTTP(w, r)
}

// forPages says whether a request may be for Pages: a POST, a view .json, or the data of an account.
func forPages(r *http.Request) bool {
	switch r.Method {
	case http.MethodPost:
		return true
	case http.MethodGet, http.MethodHead:
		return strings.HasSuffix(r.URL.Path, ".json") || r.URL.Query().Has(doExport)
	}
	return false
}

// subscribeRequest takes the form sent to a subscribe page (see Pages).
func (s *Service) subscribeRequest(w http.ResponseWriter, r *http.Request, next http.Handler) {
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if r.FormValue(fieldUnsubscribe) == "" && !auth.SameOrigin(r, s.cfg.TrustForwarded) {
		http.Error(w, "the form comes from another site", http.StatusForbidden)
		return
	}
	get := r.Clone(context.WithValue(r.Context(), postedKey{}, true)) // with the form it read
	get.Method, get.Body, get.ContentLength = http.MethodGet, http.NoBody, 0
	next.ServeHTTP(w, get)
}

// PageRequest is a subscribe page or an account page that is rendered for a request (see SubscribePage and
// AccountPage).
type PageRequest struct {
	Path   string // its public address
	Link   string // its address as the browser reaches it, for the links between its forms
	Action string // where its forms go: its address as the browser reaches it
	// Elsewhere: the form is taken at the host of the site, not where the page is shown (the preview of the editorial
	// UI): it goes there with GET, which shows it there again, filled in, to be sent from there.
	Elsewhere bool
	Lang      string         // its language
	Title     string         // its title
	Fields    map[string]any // its fields: the overview it names (list) and its texts
	// IDs, for a form page, is how the ids of the fields of its form begin (empty: "form", form-field-0 …), and which
	// form of the page it is: another page may show the forms of several form pages (see FormPage).
	IDs string
}

// SubscribePage is what a subscribe page shows to a request below its title, and the status of the answer: the form,
// and what became of it where it was sent (see Pages); for a link of an e-mail (?confirm=…, ?unsubscribe=…)
// a button that does what it says, so that a program that opens every link of an e-mail to check it changes nothing,
// and what became of that. The texts are those of the page, where it has them, else those of its language.
func (s *Service) SubscribePage(r *http.Request, st *site.Site, page PageRequest) (template.HTML, int) {
	sub := &subscribePage{s: s, r: r, st: st, page: page, lang: s.language(page.Lang), offer: s.offer(r, st)}
	posted, _ := r.Context().Value(postedKey{}).(bool)
	var (
		shown  pageView
		status int
	)
	switch {
	case posted && r.FormValue(fieldUnsubscribe) != "":
		shown, status = sub.unsubscribe()
	case posted && r.FormValue(fieldConfirm) != "":
		shown, status = sub.confirm()
	case posted:
		shown, status = sub.subscribe()
	case r.URL.Query().Get(fieldUnsubscribe) != "":
		shown, status = sub.button(purposeUnsubscribe, fieldUnsubscribe)
	case r.URL.Query().Get(fieldConfirm) != "":
		shown, status = sub.button(purposeSubscribe, fieldConfirm)
	default:
		shown, status = sub.form()
	}
	var out bytes.Buffer
	if err := subscribeTemplate.Execute(&out, shown); err != nil {
		s.cfg.Log.ErrorContext(r.Context(), "the form of a subscribe page could not be rendered", "err", err)
		return "", http.StatusInternalServerError
	}
	return template.HTML(out.String()), status //nolint:gosec // the template escaped it
}

var subscribeTemplate = template.Must(template.ParseFS(web, "web/subscribe.html"))

// subscribeScript is the script that finds the proof of work before the form is sent: in the page, which loads
// nothing from the server behind the site.
var subscribeScript, _ = web.ReadFile("web/account.js")

// conditionsScript is the script of a form page that shows a field only while its condition holds (web/form.js).
var conditionsScript, _ = web.ReadFile("web/form.js")

// pageView is what web/subscribe.html shows.
type pageView struct {
	Lang          string
	Intro         string
	Notice, Error string
	Form          string // subscribe | button | "": only the texts
	Action        string
	Method        string     // of the form: post, or get where the page is shown elsewhere (PageRequest.Elsewhere)
	Stamp         string     // the form: its stamp, the challenge of its proof of work
	Bits          int        // and the zero bits the proof needs
	List          string     // the overview: the one the page names, or the one chosen
	Choices       []Overview // the overviews to choose among, where the page names none
	Email, Name   string
	Weekly        bool
	Newsletter    bool // what is subscribed to sends its entries right away: no rhythm to choose
	Hint, Submit  string
	Field, Token  string // the button: the field with the token of the link
	Button        string
	Again         string // a link no longer holds: the form, to subscribe anew
	Script        template.JS
	T             map[string]string
}

type subscribePage struct {
	s     *Service
	r     *http.Request
	st    *site.Site
	page  PageRequest
	lang  string
	offer Offer
}

func (p *subscribePage) view() pageView {
	method := http.MethodPost
	if p.page.Elsewhere {
		method = http.MethodGet
	}
	return pageView{Lang: p.lang, Action: p.page.Action, Method: strings.ToLower(method), T: p.s.visitorTexts(p.lang)}
}

func (p *subscribePage) field(name string) string {
	value, _ := p.page.Fields[name].(string)
	return value
}

// text is a text of the page (its field), or the text key of its language.
func (p *subscribePage) text(field, key string, pairs ...string) string {
	return p.s.own(p.field(field), p.lang, key, pairs...)
}

// overview is the overview at list, when it offers a subscription.
func (p *subscribePage) overview(list string) (Overview, bool) {
	for _, overview := range p.offer.Overviews {
		if overview.Path == list {
			return overview, true
		}
	}
	return Overview{}, false
}

// titleOf is the title of the overview at list, for the texts.
func (p *subscribePage) titleOf(list string) string {
	if overview, ok := p.overview(list); ok {
		return overview.Title
	}
	return list
}

// form is the form of the page, with a new stamp, or that there is nothing to subscribe to (the page is there all
// the same, and its editors edit it).
func (p *subscribePage) form() (pageView, int) {
	shown, ok := p.formView()
	if !ok {
		return shown, http.StatusOK
	}
	query := p.r.URL.Query()
	shown.Email, shown.Name = strings.TrimSpace(query.Get("email")), cleanName(query.Get("name"))
	if account := p.s.signedIn(p.r, p.st); account != nil && shown.Email == "" {
		shown.Email = account.Email
	}
	return shown, http.StatusOK
}

func (p *subscribePage) formView() (pageView, bool) {
	shown := p.view()
	if list := PageList(p.page.Fields["list"]); list != "" {
		shown.Choices = nil
		overview, ok := p.overview(list)
		if !ok {
			shown.Error = p.s.text(p.lang, "subscribe.unknown")
			return shown, false
		}
		shown.List, shown.Intro = list, p.text("intro", "subscribe.intro", "title", overview.Title)
		shown.Newsletter = overview.Newsletter
	} else {
		asked := listOf(p.r, p.st)
		for _, overview := range p.offer.Overviews {
			if p.st.LanguageOf(overview.Path) == p.page.Lang || overview.Path == asked {
				shown.Choices = append(shown.Choices, overview)
			}
		}
		switch len(shown.Choices) {
		case 0:
			shown.Error = p.s.text(p.lang, "subscribe.unknown")
			return shown, false
		case 1:
			only := shown.Choices[0]
			shown.List, shown.Intro = only.Path, p.text("intro", "subscribe.intro", "title", only.Title)
			shown.Choices, shown.Newsletter = nil, only.Newsletter
		default:
			if _, ok := p.overview(asked); ok {
				shown.List = asked
			}
			shown.Intro = p.text("intro", "subscribe.choose")
		}
	}
	shown.Form, shown.Stamp, shown.Bits = "subscribe", p.s.formStamp(p.st), powBits
	shown.Hint, shown.Submit = p.text("hint", "subscribe.hint"), p.text("submit", "subscribe.submit")
	if shown.Choices != nil { // a rhythm to choose where any of them has one
		shown.Newsletter = !slices.ContainsFunc(shown.Choices, func(o Overview) bool { return !o.Newsletter })
	}
	shown.Weekly = p.r.FormValue("rhythm") == rhythmWeekly && !shown.Newsletter
	shown.Script = template.JS(subscribeScript) //nolint:gosec // our own script
	return shown, true
}

// mail is the e-mail with the link to confirm: the link leads to the page, and the page says what it says.
func (p *subscribePage) mail() confirmMail {
	address := (&url.URL{Path: p.page.Path}).EscapedPath()
	return confirmMail{
		Link:    p.st.URL(address) + "?" + fieldConfirm + "=",
		Subject: p.field("mail_subject"), Text: p.field("mail_text"),
	}
}

// subscribe takes the form: it sends the link to confirm.
func (p *subscribePage) subscribe() (pageView, int) {
	shown, ok := p.formView()
	if !ok {
		return shown, http.StatusNotFound
	}
	shown.Email, shown.Name = strings.TrimSpace(p.r.PostFormValue("email")), cleanName(p.r.PostFormValue("name"))
	if shown.Choices != nil {
		chosen := p.r.PostFormValue("list")
		if !slices.ContainsFunc(shown.Choices, func(o Overview) bool { return o.Path == chosen }) {
			shown.Error = p.s.text(p.lang, "subscribe.which")
			return shown, http.StatusUnprocessableEntity
		}
		shown.List = chosen
	}
	err := p.s.human(p.r, p.st)
	if err != nil {
		countTurnedAway(p.r.Context(), p.st.Name, formSubscribe, err)
	}
	switch {
	case errors.Is(err, errForm):
		shown.Error = p.s.text(p.lang, "register.expired")
		return shown, http.StatusUnprocessableEntity
	case errors.Is(err, errScript):
		shown.Error = p.s.text(p.lang, "register.script")
		return shown, http.StatusUnprocessableEntity
	case errors.Is(err, errBot): // answered as if it had been taken
		p.s.cfg.Log.WarnContext(p.r.Context(), "a subscription looks automated", "site", p.st.Name)
	default:
		if err := p.s.Subscribe(p.r, p.st, shown.List, shown.Email, shown.Name, shown.Weekly, p.mail()); err != nil {
			var status int
			status, shown.Error = p.s.problem(p.lang, err, "failed")
			return shown, status
		}
	}
	sent := p.view()
	sent.Notice = p.text("sent", "subscribe.sent")
	return sent, http.StatusOK
}

// button is the page of a link of an e-mail: what it does, and a button that does it.
func (p *subscribePage) button(purpose, field string) (pageView, int) {
	token := p.r.URL.Query().Get(field)
	claims, err := p.s.subscriptionOf(p.st, purpose, token)
	if err != nil {
		return p.invalid("", err)
	}
	pairs := []string{"email", claims.Email, "title", p.titleOf(claims.List)}
	shown := p.view()
	shown.Form, shown.Field, shown.Token = "button", field, token
	if purpose == purposeUnsubscribe {
		shown.Intro = p.text("unsubscribe", "unsubscribe.intro", pairs...)
		shown.Button = p.text("unsubscribe_button", "unsubscribe.button")
		return shown, http.StatusOK
	}
	intro := "subscribe.confirm.intro"
	if claims.Weekly {
		intro = "subscribe.confirm.weekly"
	}
	shown.Intro = p.text("confirm", intro, pairs...)
	shown.Button = p.text("confirm_button", "subscribe.confirm.button")
	return shown, http.StatusOK
}

// confirm makes the subscription the link names.
func (p *subscribePage) confirm() (pageView, int) {
	claims, err := p.s.confirmed(p.r, p.st, p.r.FormValue(fieldConfirm))
	if err != nil {
		return p.invalid(claims.List, err)
	}
	shown := p.view()
	shown.Notice = p.text("done", doneText(claims.Weekly), "email", claims.Email, "title", p.titleOf(claims.List))
	return shown, http.StatusOK
}

// unsubscribe ends the subscription the link names.
func (p *subscribePage) unsubscribe() (pageView, int) {
	claims, err := p.s.unsubscribed(p.r.Context(), p.st, p.r.FormValue(fieldUnsubscribe))
	if err != nil {
		return p.invalid("", err)
	}
	shown := p.view()
	shown.Notice = p.text("unsubscribed", "unsubscribe.done", "email", claims.Email, "title", p.titleOf(claims.List))
	return shown, http.StatusOK
}

// invalid shows that a link no longer holds, with the way to subscribe anew.
func (p *subscribePage) invalid(list string, err error) (pageView, int) {
	shown := p.view()
	status, message := p.s.problem(p.lang, err, "failed")
	shown.Error = message
	if errors.Is(err, ErrLink) {
		shown.Again = p.page.Action
		if list != "" && PageList(p.page.Fields["list"]) == "" {
			separator := "?"
			if strings.Contains(shown.Again, "?") {
				separator = "&"
			}
			shown.Again += separator + "list=" + url.QueryEscape(list)
		}
	}
	return shown, status
}
