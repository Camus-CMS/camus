package visitor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/mailhtml"
	"github.com/camus-cms/camus/internal/site"
)

// Subscribing by e-mail to an overview (an event or an article overview whose page offers it, see Config.Offer): the
// form asks for an address and a name, with the protection of the form to register (see register.go), and sends a
// link to the address; the subscription is made only when the link is opened there and confirmed, and the moment of
// it is kept as the consent. The form is on a subscribe page of the site (see page.go), and the links of the e-mails
// lead there; a site without one has the form of SubscribePath. The announcements (announce.go) carry a link that
// ends the subscription with one click, also straight from the mail program (RFC 8058). A subscription needs no
// account; a visitor who is signed in subscribes with the address of the account, which is confirmed, with one click
// (on the form of SubscribePath, and on the page of the account, see account.go); a subscribe page fills it in for
// them. Each subscriber chooses the rhythm: an e-mail soon after something new appears, or one a week (see
// announce.go); whoever subscribes again with the other gets a link again, which changes it.

const (
	// SubscribeFunction is the form to subscribe to an overview (?list=/programm) of a site without a subscribe page,
	// among the functions of the live server below the prefix of the site (/-/subscribe, see site.Site.FunctionPath).
	SubscribeFunction  = "subscribe"
	purposeSubscribe   = "visitor-subscribe:"
	purposeUnsubscribe = "visitor-unsubscribe:"
	subscribeTTL       = 24 * time.Hour
	// unsubscribeTTL: the link to unsubscribe works as long as an e-mail is kept.
	unsubscribeTTL = 10 * 365 * 24 * time.Hour
)

// ErrNotOffered says that the overview offers no subscription (or that there is none at the address).
var ErrNotOffered = errors.New("the overview offers no subscription")

// Overview is an overview of a site that offers the subscription by e-mail.
type Overview struct {
	Path  string `json:"path"` // its public address
	Title string `json:"title"`
	// Newsletter: it sends its new entries whole, right away (see Feed.Newsletter): there is no rhythm to choose.
	Newsletter bool   `json:"newsletter,omitempty"`
	Footer     string `json:"-"` // see Feed
}

// subscription is what the links to confirm and to end a subscription hold.
type subscription struct {
	List   string `json:"l"`
	Email  string `json:"m"`
	Name   string `json:"n,omitempty"`
	Weekly bool   `json:"w,omitempty"`
}

// The rhythms of a subscription, in the forms (the field rhythm).
const (
	rhythmSoon   = "soon"
	rhythmWeekly = "weekly"
	rhythmOff    = "off" // the page of the account: no e-mails
)

// doneText is the text that says what a subscription now brings.
func doneText(weekly bool) string {
	if weekly {
		return "subscribe.done.weekly"
	}
	return "subscribe.done"
}

// offer is what a site offers its visitors on pages of its own (see Config.Offer): its form pages, and the others only
// with base_url, which the links of its e-mails need; no subscriptions where the server keeps none, no form pages where
// it keeps no entries.
func (s *Service) offer(r *http.Request, st *site.Site) Offer {
	if s.cfg.Offer == nil {
		return Offer{}
	}
	found := s.cfg.Offer(r, st)
	if s.cfg.Entries == nil {
		found.Forms, found.Uploads = nil, nil
	}
	if st.BaseURL == "" {
		return Offer{Forms: found.Forms, Uploads: found.Uploads}
	}
	if s.cfg.Subscriptions == nil {
		found.Overviews, found.Subscribe = nil, nil
	}
	return found
}

// overviews are the overviews of a site that offer a subscription.
func (s *Service) overviews(r *http.Request, st *site.Site) []Overview {
	return s.offer(r, st).Overviews
}

// offered is the overview at list, when it offers a subscription.
func (s *Service) offered(r *http.Request, st *site.Site, list string) (Overview, bool) {
	for _, overview := range s.overviews(r, st) {
		if overview.Path == list {
			return overview, true
		}
	}
	return Overview{}, false
}

// confirmMail is the e-mail with the link to confirm a subscription: the address of the link, which the token ends,
// and its subject and text with the placeholders of mail.subscribe.subj and mail.subscribe.text ("": those).
type confirmMail struct {
	Link, Subject, Text string
}

// serverMail is the e-mail of the form of SubscribePath: its link leads there, and it says what the texts say.
func serverMail(st *site.Site) confirmMail {
	return confirmMail{Link: base(st) + st.FunctionPath(SubscribeFunction) + "/confirm?token="}
}

// Subscribe sends the link to confirm a subscription in the e-mail via, after the answer; an address that has
// subscribed already in the rhythm gets nothing, with the same answer. Limits per address of the request and per
// address subscribing, as with SignUp.
func (s *Service) Subscribe(
	r *http.Request, st *site.Site, list, email, name string, weekly bool, via confirmMail,
) error {
	overview, ok := s.offered(r, st, list)
	if !ok {
		return ErrNotOffered
	}
	weekly = weekly && !overview.Newsletter
	email, ip := NormalizeEmail(email), auth.ClientIP(r, s.cfg.TrustForwarded)
	if wait, ok := s.throttle.Check(r.Context(), "subscribe|"+st.Name, ip); !ok {
		countForm(r.Context(), st.Name, formSubscribe, formThrottled)
		return &auth.ThrottledError{RetryAfter: wait}
	}
	s.throttle.Fail(r.Context(), "subscribe|"+st.Name, ip) // every request counts
	if !validEmail(email) {
		countForm(r.Context(), st.Name, formSubscribe, formInvalid)
		return fmt.Errorf("%w: %q is no e-mail address", ErrInvalid, email)
	}
	key := "subscribe|" + st.Name + "|" + email
	if _, ok := s.throttle.CheckAccount(r.Context(), key); !ok {
		s.limited(r.Context(), st.Name, formSubscribe)
		return nil
	}
	s.throttle.FailAccount(r.Context(), key)
	countForm(r.Context(), st.Name, formSubscribe, formAccepted)
	s.event(r, st, site.EventSubscribe)
	claims := subscription{List: list, Email: email, Name: cleanName(name), Weekly: weekly}
	ctx, siteTitle := context.WithoutCancel(r.Context()), s.cfg.Title(r, st)
	s.background.Go(func() {
		there, err := s.cfg.Subscriptions.Subscriber(ctx, st.Name, list, email)
		if errors.Is(err, ErrNotFound) || err == nil && there.Weekly != weekly {
			err = s.sendSubscription(ctx, st, siteTitle, overview.Title, claims, via)
		}
		if err != nil {
			s.cfg.Log.ErrorContext(ctx, "the e-mail of a subscription was not sent", "site", st.Name, "err", err)
			return
		}
		s.cfg.Log.InfoContext(ctx, "visitor subscribes", "site", st.Name, "list", list)
	})
	return nil
}

func (s *Service) sendSubscription(ctx context.Context, st *site.Site, siteTitle, title string,
	claims subscription, via confirmMail,
) error {
	token, err := s.sessions.SealValue(purposeSubscribe+st.Name, claims, subscribeTTL)
	if err != nil {
		return err
	}
	lang := st.LanguageOf(claims.List)
	if strings.TrimSpace(via.Text) != "" && !strings.Contains(via.Text, "{link}") { // the e-mail is there for it
		via.Text = strings.TrimSpace(via.Text) + "\n\n{link}\n"
	}
	link := via.Link + token
	return s.send(ctx, st, letter{
		lang: lang, title: siteTitle, links: mailhtml.Links{link: s.text(lang, "mail.subscribe.button")},
	}, mail.Message{
		Kind:    mailSubscription,
		To:      claims.Email,
		Subject: s.own(via.Subject, lang, "mail.subscribe.subj", "title", title, "site", siteTitle),
		Text: s.own(via.Text, lang, "mail.subscribe.text", "title", title, "site", siteTitle,
			"name", greeting(claims.Name), "link", link),
	})
}

// subscriptionOf is the subscription a link holds while it is valid.
func (s *Service) subscriptionOf(st *site.Site, purpose, token string) (subscription, error) {
	var claims subscription
	if !s.sessions.OpenValue(purpose+st.Name, token, &claims) || !validEmail(claims.Email) {
		return claims, ErrLink
	}
	return claims, nil
}

// confirmed makes the subscription the link names, with the moment of the consent.
func (s *Service) confirmed(r *http.Request, st *site.Site, token string) (subscription, error) {
	claims, err := s.subscriptionOf(st, purposeSubscribe, token)
	if err != nil {
		return claims, err
	}
	overview, ok := s.offered(r, st, claims.List)
	if !ok {
		return claims, ErrNotOffered
	}
	claims.Weekly = claims.Weekly && !overview.Newsletter
	added, err := s.cfg.Subscriptions.AddSubscriber(r.Context(), st.Name, claims.List, Subscriber{
		Email: claims.Email, Name: claims.Name, ConfirmedAt: s.cfg.Now().UTC(), Weekly: claims.Weekly,
	})
	if err != nil {
		return claims, err
	}
	if added {
		s.cfg.Log.InfoContext(r.Context(), "visitor subscribed", "site", st.Name, "list", claims.List)
	}
	return claims, nil
}

// UnsubscribeLink is the address that ends a subscription, for the announcements: it holds as long as they are kept.
// It leads to the subscribe page at page (its public address), or to the form of SubscribePath ("").
func (s *Service) UnsubscribeLink(st *site.Site, page, list, email string) (string, error) {
	token, err := s.sessions.SealValue(purposeUnsubscribe+st.Name, subscription{List: list, Email: email},
		unsubscribeTTL)
	if err != nil {
		return "", err
	}
	if page != "" {
		return st.URL(page) + "?" + fieldUnsubscribe + "=" + token, nil
	}
	return base(st) + st.FunctionPath(SubscribeFunction) + "/unsubscribe?token=" + token, nil
}

// unsubscribed ends the subscription the link names; one that ended before is fine.
func (s *Service) unsubscribed(ctx context.Context, st *site.Site, token string) (subscription, error) {
	claims, err := s.subscriptionOf(st, purposeUnsubscribe, token)
	if err != nil {
		return claims, err
	}
	removed, err := s.cfg.Subscriptions.RemoveSubscriber(ctx, st.Name, claims.List, claims.Email)
	if err != nil {
		return claims, err
	}
	if removed {
		s.cfg.Log.InfoContext(ctx, "visitor unsubscribed", "site", st.Name, "list", claims.List)
	}
	return claims, nil
}

// ---- The pages -------------------------------------------------------------------------------------------------

// RegisterSubscriptions registers the pages of the subscriptions alone (Register does with all the others), each behind
// wrap: the editorial server offers them to its people on the hosts of the sites, behind its sign-in, so that the
// link of an overview works there as on the live site.
func (s *Service) RegisterSubscriptions(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	if s.cfg.Subscriptions == nil {
		return
	}
	s.registerSubscriptions(mux, wrap)
	// what the pages load: their look, and the script that finds the proof of work before the form is sent
	mux.HandleFunc("GET /"+Function+"account.css", s.css)
	mux.HandleFunc("GET /"+Function+"account.js", s.script)
}

func (s *Service) registerSubscriptions(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	handle := func(pattern string, h siteHandler) { mux.Handle(pattern, wrap(s.onSite(h))) }
	form := "/" + SubscribeFunction
	handle("GET "+form, s.subscribePage)
	handle("POST "+form, s.posted("subscribe.title", s.subscribe))
	handle("GET "+form+"/confirm", s.confirmSubscriptionPage)
	handle("POST "+form+"/confirm", s.posted("subscribe.confirm.title", s.confirmSubscription))
	handle("GET "+form+"/unsubscribe", s.unsubscribePage)
	// not posted: a mail program sends it by itself (List-Unsubscribe-Post), from no page; the link is the proof
	handle("POST "+form+"/unsubscribe", s.unsubscribe)
}

// listOf is the overview of the site a request names (?list= or the field list), or "".
func listOf(r *http.Request, st *site.Site) string {
	list := r.FormValue("list")
	if !auth.IsLocalPath(list) || strings.HasPrefix(list, "/_camus/") || st.UnderFunctions(list) ||
		strings.ContainsAny(list, "?#") {
		return ""
	}
	return path.Clean(list)
}

func (s *Service) subscribeView(r *http.Request, st *site.Site) (view, bool) {
	list := listOf(r, st)
	lang := st.LanguageOf(list)
	overview, ok := s.offered(r, st, list)
	page := view{Lang: lang, Title: s.text(lang, "subscribe.title"), Home: list, List: list}
	if !ok {
		page.Home, page.Error = "", s.text(lang, "subscribe.unknown")
		return page, false
	}
	page.Intro = s.text(lang, "subscribe.intro", "title", overview.Title)
	page.Form, page.Action, page.Stamp = "subscribe", st.FunctionPath(SubscribeFunction), s.formStamp(st)
	page.Bits = powBits
	page.Newsletter = overview.Newsletter
	page.Weekly = r.FormValue("rhythm") == rhythmWeekly && !overview.Newsletter
	return page, true
}

// subscribePage asks for the address and the rhythm; a visitor signed in with it (or with no other in the address of
// the page) chooses only the rhythm and subscribes with one click, on the page of the account.
func (s *Service) subscribePage(w http.ResponseWriter, r *http.Request, st *site.Site) {
	page, ok := s.subscribeView(r, st)
	if !ok {
		s.render(w, r, st, http.StatusNotFound, page)
		return
	}
	page.Email = strings.TrimSpace(r.URL.Query().Get("email"))
	account := s.signedIn(r, st)
	if account != nil && (page.Email == "" || NormalizeEmail(page.Email) == account.Email) {
		page.Intro += " " + s.text(page.Lang, "subscribe.as", "email", account.Email)
		page.Mine, page.Action = true, st.FunctionPath(Function)
	}
	s.render(w, r, st, http.StatusOK, page)
}

func (s *Service) subscribe(w http.ResponseWriter, r *http.Request, st *site.Site) {
	page, ok := s.subscribeView(r, st)
	if !ok {
		s.render(w, r, st, http.StatusNotFound, page)
		return
	}
	page.Email, page.Name = strings.TrimSpace(r.PostFormValue("email")), cleanName(r.PostFormValue("name"))
	err := s.human(r, st)
	if err != nil {
		countTurnedAway(r.Context(), st.Name, formSubscribe, err)
	}
	switch {
	case errors.Is(err, errForm):
		page.Error = s.text(page.Lang, "register.expired")
		s.render(w, r, st, http.StatusUnprocessableEntity, page)
		return
	case errors.Is(err, errScript):
		page.Error = s.text(page.Lang, "register.script")
		s.render(w, r, st, http.StatusUnprocessableEntity, page)
		return
	case errors.Is(err, errBot): // answered as if it had been taken
		s.cfg.Log.WarnContext(r.Context(), "a subscription looks automated", "site", st.Name)
	default:
		if err := s.Subscribe(r, st, page.List, page.Email, page.Name, page.Weekly, serverMail(st)); err != nil {
			var status int
			status, page.Error = s.problem(page.Lang, err, "failed")
			s.render(w, r, st, status, page)
			return
		}
	}
	page.Form, page.Intro, page.Notice = "", "", s.text(page.Lang, "subscribe.sent")
	s.render(w, r, st, http.StatusOK, page)
}

// linkView is a page of a link of a subscription: a button that does what the link says, so that a program that
// opens every link of an e-mail to check it changes nothing.
func (s *Service) linkView(
	r *http.Request, st *site.Site, claims subscription, action, title, intro, button string,
) view {
	lang := st.LanguageOf(claims.List)
	listTitle := claims.List
	if overview, ok := s.offered(r, st, claims.List); ok {
		listTitle = overview.Title
	}
	return view{
		Lang: lang, Title: s.text(lang, title), Intro: s.text(lang, intro, "email", claims.Email, "title", listTitle),
		Form: "button", Action: st.FunctionPath(SubscribeFunction + "/" + action), Button: s.text(lang, button),
		Home: claims.List,
		List: claims.List,
	}
}

// invalidLink shows that a link of a subscription no longer holds.
func (s *Service) invalidLink(w http.ResponseWriter, r *http.Request, st *site.Site, list string, err error) {
	lang := st.LanguageOf(list)
	status, message := s.problem(lang, err, "failed")
	page := view{Lang: lang, Title: s.text(lang, "subscribe.title"), Error: message, Home: list}
	if errors.Is(err, ErrLink) && list != "" {
		page.Form, page.AgainText = "invalid", "subscribe.again"
		page.Again = st.FunctionPath(SubscribeFunction) + "?list=" + url.QueryEscape(list)
	}
	s.render(w, r, st, status, page)
}

func (s *Service) confirmSubscriptionPage(w http.ResponseWriter, r *http.Request, st *site.Site) {
	token := r.URL.Query().Get("token")
	claims, err := s.subscriptionOf(st, purposeSubscribe, token)
	if err != nil {
		s.invalidLink(w, r, st, "", err)
		return
	}
	intro := "subscribe.confirm.intro"
	if claims.Weekly {
		intro = "subscribe.confirm.weekly"
	}
	page := s.linkView(r, st, claims, "confirm", "subscribe.confirm.title", intro, "subscribe.confirm.button")
	page.Token = token
	s.render(w, r, st, http.StatusOK, page)
}

func (s *Service) confirmSubscription(w http.ResponseWriter, r *http.Request, st *site.Site) {
	claims, err := s.confirmed(r, st, r.PostFormValue("token"))
	if err != nil {
		s.invalidLink(w, r, st, claims.List, err)
		return
	}
	page := s.linkView(r, st, claims, "confirm", "subscribe.confirm.title", doneText(claims.Weekly), "")
	page.Form, page.Notice, page.Intro = "", page.Intro, ""
	s.render(w, r, st, http.StatusOK, page)
}

func (s *Service) unsubscribePage(w http.ResponseWriter, r *http.Request, st *site.Site) {
	token := r.URL.Query().Get("token")
	claims, err := s.subscriptionOf(st, purposeUnsubscribe, token)
	if err != nil {
		s.invalidLink(w, r, st, "", err)
		return
	}
	page := s.linkView(r, st, claims, "unsubscribe", "unsubscribe.title", "unsubscribe.intro", "unsubscribe.button")
	page.Token = token
	s.render(w, r, st, http.StatusOK, page)
}

func (s *Service) unsubscribe(w http.ResponseWriter, r *http.Request, st *site.Site) {
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	claims, err := s.unsubscribed(r.Context(), st, r.FormValue("token")) // the query when a mail program sends it
	if err != nil {
		s.invalidLink(w, r, st, "", err)
		return
	}
	page := s.linkView(r, st, claims, "unsubscribe", "unsubscribe.title", "unsubscribe.done", "")
	page.Form, page.Notice, page.Intro = "", page.Intro, ""
	s.render(w, r, st, http.StatusOK, page)
}

// ---- For the editorial UI ----------------------------------------------------------------------------------------

// Lists are the overviews of a site that have had subscribers, with what the announcements know of them.
func (s *Service) Lists(ctx context.Context, st *site.Site) ([]*ListState, error) {
	if s.cfg.Subscriptions == nil {
		return nil, nil
	}
	return s.cfg.Subscriptions.Lists(ctx, st.Name)
}

// Outbox is how the e-mails of new entries of a site wait in the outbox (see Announcer), for the editorial UI.
type Outbox struct {
	Waiting  int       `json:"waiting"`         // the e-mails not yet sent to all their subscribers
	Since    time.Time `json:"since,omitzero"`  // when the oldest of them went into the outbox
	Failures int       `json:"failures"`        // sending one of them failed so often in a row
	Error    string    `json:"error,omitempty"` // the last time with this error
	Retry    time.Time `json:"retry,omitzero"`  // and it is tried again then
}

// Outbox tells how the e-mails of new entries of a site wait. An e-mail of another site that cannot be sent holds
// them up as well, without an error of their own.
func (s *Service) Outbox(ctx context.Context, st *site.Site) (*Outbox, error) {
	outbox := &Outbox{}
	if s.cfg.Subscriptions == nil {
		return outbox, nil
	}
	names, err := s.cfg.Subscriptions.Queued(ctx)
	if err != nil {
		return nil, err
	}
	for _, name := range names { // the oldest first
		item, err := s.cfg.Subscriptions.ReadQueued(ctx, name)
		switch {
		case errors.Is(err, ErrNotFound): // sent meanwhile
			continue
		case err != nil:
			return nil, err
		case item.Site != st.Name:
			continue
		}
		if outbox.Waiting == 0 {
			outbox.Since = item.Created
		}
		outbox.Waiting++
		if item.Failures > 0 && outbox.Failures == 0 {
			outbox.Failures, outbox.Error, outbox.Retry = item.Failures, item.Error, item.Retry
		}
	}
	return outbox, nil
}

// Subscribers are the addresses that subscribed to an overview of a site.
func (s *Service) Subscribers(ctx context.Context, st *site.Site, list string) ([]Subscriber, error) {
	if s.cfg.Subscriptions == nil {
		return nil, nil
	}
	return s.cfg.Subscriptions.Subscribers(ctx, st.Name, list)
}

// RemoveSubscriber takes an address off an overview, for a publisher (ErrNotFound: it is not there).
func (s *Service) RemoveSubscriber(ctx context.Context, actor string, st *site.Site, list, email string) error {
	if s.cfg.Subscriptions == nil {
		return ErrNotFound
	}
	removed, err := s.cfg.Subscriptions.RemoveSubscriber(ctx, st.Name, list, email)
	if err != nil {
		return err
	}
	if !removed {
		return ErrNotFound
	}
	s.cfg.Log.InfoContext(ctx, "subscriber removed", "site", st.Name, "list", list, "by", actor)
	return nil
}
