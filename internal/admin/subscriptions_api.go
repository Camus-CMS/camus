package admin

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	camusmail "github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/visitor"
)

// The subscriptions by e-mail of the overviews of a site (see visitor/subscribe.go): the overviews that have
// subscribers, with the e-mails that went to them and how those wait in the outbox, and the subscribers of each, in
// their rhythm, whom a publisher may take off (who asked for it by other means than the link of the e-mails).
// Publishers, as with the visitors: the addresses are personal data. And how the e-mails of an overview look: the
// next one with its newest entries on the live site, in the frame of the theme of the working tree (see
// visitor/letters.go), shown and sent to oneself.

func (a *API) registerSubscriptions(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/sites/{site}/subscriptions", a.needVisitors(a.listSubscriptions))
	mux.HandleFunc("GET /_camus/api/sites/{site}/subscriptions/subscribers", a.needVisitors(a.listSubscribers))
	mux.HandleFunc("DELETE /_camus/api/sites/{site}/subscriptions/subscribers", a.needVisitors(a.removeSubscriber))
	mux.HandleFunc("GET /_camus/api/sites/{site}/subscriptions/sample", a.needVisitors(a.showSample))
	mux.HandleFunc("POST /_camus/api/sites/{site}/subscriptions/sample", a.needVisitors(a.sendSample))
	a.registerNewsletters(mux)
}

type subscriptionView struct {
	Path        string `json:"path"`
	Title       string `json:"title"`
	Offered     bool   `json:"offered"`
	Subscribers int    `json:"subscribers"`
	Weekly      int    `json:"weekly"` // of them, those who get the new entries once a week
	// Waiting and WaitingWeekly are the new entries gathered for the next e-mail of each rhythm that has subscribers.
	Waiting       int            `json:"waiting"`
	WaitingWeekly int            `json:"waiting_weekly"`
	Sent          []visitor.Sent `json:"sent"` // the last e-mails, the newest first
}

func (a *API) listSubscriptions(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	lists, err := a.Visitors.Lists(r.Context(), contentSite)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	views := make([]subscriptionView, 0, len(lists))
	for _, list := range lists {
		subscribers, err := a.Visitors.Subscribers(r.Context(), contentSite, list.Path)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		if len(subscribers) == 0 && len(list.Sent) == 0 { // it offers the subscription, but nobody took it yet
			continue
		}
		view := subscriptionView{
			Path: list.Path, Title: list.Title, Offered: list.Offered, Subscribers: len(subscribers), Sent: list.Sent,
		}
		for _, subscriber := range subscribers {
			if subscriber.Weekly {
				view.Weekly++
			}
		}
		if view.Weekly < view.Subscribers {
			view.Waiting = len(list.Soon.Waiting)
		}
		if view.Weekly > 0 {
			view.WaitingWeekly = len(list.Weekly.Waiting)
		}
		if view.Sent == nil {
			view.Sent = []visitor.Sent{}
		}
		views = append(views, view)
	}
	outbox, err := a.Visitors.Outbox(r.Context(), contentSite)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	offered := a.Visitors.Overviews(r, contentSite)
	if offered == nil {
		offered = []visitor.Overview{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscriptions": views, "outbox": outbox, "offered": offered})
}

// sampleOf is the next e-mail of the overview list names, to who (to the address of their account, where they have
// one): false when it cannot be made, and the answer says why.
func (a *API) sampleOf(w http.ResponseWriter, r *http.Request, who *authz.Principal, list string,
) (msg camusmail.Message, hasAddress, ok bool) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return msg, false, false
	}
	if a.OverviewFeed == nil {
		writeErr(w, http.StatusNotFound, errors.New("this server sends no e-mails to subscribers"))
		return msg, false, false
	}
	feed, err := a.OverviewFeed(r.Context(), contentSite, list)
	switch {
	case errors.Is(err, visitor.ErrNotOffered):
		writeMessage(w, http.StatusConflict,
			"The overview offers no e-mail subscription on the live site: publish it with its field on first.")
		return msg, false, false
	case err != nil:
		writeErr(w, http.StatusInternalServerError, err)
		return msg, false, false
	case len(feed.Entries) == 0:
		writeMessage(w, http.StatusConflict, "The overview shows no entries on the live site yet.")
		return msg, false, false
	}
	to := visitor.Subscriber{Name: a.displayName(r.Context(), who.User)}
	if person, found := a.addresseeNamed(r.Context(), who.User); found {
		to.Email, hasAddress = person.email, true
	}
	fragment := ""
	if feed.Newsletter && a.LiveIssue != nil { // its newest entry, whole
		if fragment, err = a.LiveIssue(r.Context(), contentSite, feed.Entries[0].Link); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return msg, false, false
		}
	}
	msg, err = a.Visitors.SampleAnnouncement(r.Context(), contentSite, list, feed, fragment, to)
	if err != nil {
		visitorError(w, err)
		return msg, false, false
	}
	return msg, hasAddress, true
}

func (a *API) showSample(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	msg, _, ok := a.sampleOf(w, r, who, r.URL.Query().Get("list"))
	if !ok {
		return
	}
	writeSample(w, r, msg)
}

// writeSample answers with an e-mail to look at: its subject, text and HTML; with the parameter as=html, its HTML as a
// page of its own, which the editorial UI shows in a frame. A frame the UI wrote itself (srcdoc) would have the policy
// of the UI, which refuses the styles in the e-mail and the images of the site; this page allows them, nothing else.
func writeSample(w http.ResponseWriter, r *http.Request, msg camusmail.Message) {
	if r.URL.Query().Get("as") != "html" {
		writeJSON(w, http.StatusOK, map[string]string{"subject": msg.Subject, "text": msg.Text, "html": msg.HTML})
		return
	}
	headers := w.Header()
	headers.Set("Content-Type", "text/html; charset=utf-8")
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Content-Security-Policy", sampleCSP)
	headers.Set("Referrer-Policy", "no-referrer")
	headers.Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, msg.HTML)
}

// sampleCSP is the policy of an e-mail shown as a page: its own styles, images from anywhere, no scripts, a sandbox.
const sampleCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src http: https: data:; sandbox"

func (a *API) sendSample(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		List string `json:"list"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || in.List == "" {
		writeErr(w, http.StatusBadRequest, errors.New(`"list" names the overview`))
		return
	}
	msg, hasAddress, ok := a.sampleOf(w, r, who, in.List)
	if !ok {
		return
	}
	if !hasAddress {
		writeMessage(w, http.StatusUnprocessableEntity, "Your account has no e-mail address to send the test to.")
		return
	}
	if err := a.Visitors.SendTest(r.Context(), msg); err != nil {
		visitorError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"to": msg.To})
}

type subscriberView struct {
	Email       string    `json:"email"`
	Name        string    `json:"name"`
	ConfirmedAt time.Time `json:"confirmed_at"`
	Weekly      bool      `json:"weekly"`
}

func (a *API) listSubscribers(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	subscribers, err := a.Visitors.Subscribers(r.Context(), contentSite, r.URL.Query().Get("list"))
	if err != nil {
		visitorError(w, err)
		return
	}
	views := make([]subscriberView, 0, len(subscribers))
	for _, subscriber := range subscribers {
		views = append(views, subscriberView(subscriber))
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscribers": views})
}

func (a *API) removeSubscriber(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	query := r.URL.Query()
	err := a.Visitors.RemoveSubscriber(r.Context(), who.User, contentSite, query.Get("list"), query.Get("email"))
	switch {
	case errors.Is(err, visitor.ErrNotFound):
		writeMessage(w, http.StatusNotFound, "The address has not subscribed to this overview.")
	case err != nil:
		visitorError(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
