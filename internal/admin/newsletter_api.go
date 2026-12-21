package admin

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	camusmail "github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/visitor"
)

// The newsletters (see visitor.Feed.Newsletter): an article overview that sends each new article whole, in an e-mail of
// its own, once it is live. An e-mail to hundreds cannot be called back, so the dry run of a publish and of a
// submission names the e-mails the changes would send (mailingsOf), and the editor of a page that is an entry of a
// newsletter says what became of it and shows it as an e-mail, which whoever edits it sends to themselves to try.
// Editors, as with the page: the numbers of subscribers are no personal data.

func (a *API) registerNewsletters(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/sites/{site}/subscriptions/issue", a.needIssues(a.issueStates))
	mux.HandleFunc("GET /_camus/api/sites/{site}/subscriptions/issue/sample", a.needIssues(a.showIssue))
	mux.HandleFunc("POST /_camus/api/sites/{site}/subscriptions/issue/sample", a.needIssues(a.sendIssue))
}

func (a *API) needIssues(next handler) http.HandlerFunc {
	return a.need(RoleEditor, func(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
		if a.Visitors == nil || a.Newsletters == nil || a.DraftIssue == nil {
			writeErr(w, http.StatusNotFound, errors.New("this server sends no e-mails to subscribers"))
			return
		}
		next(w, r, who)
	})
}

// newsletterStatus is what the UI learns of the newsletters (in /me): nil where articles go out to nobody, else
// after how many minutes once live.
func (a *API) newsletterStatus() map[string]any {
	if a.Visitors == nil || a.Newsletters == nil || a.DraftIssue == nil {
		return nil
	}
	return map[string]any{"delay_minutes": int(math.Ceil(a.IssueDelay.Minutes()))}
}

// mailing is an e-mail a publish would send: a page that goes live as a new entry of a newsletter with subscribers.
type mailing struct {
	Site        string `json:"site"`
	Page        string `json:"page"` // its resource path
	Title       string `json:"title"`
	List        string `json:"list"` // the address of the newsletter on its site
	ListTitle   string `json:"list_title"`
	Subscribers int    `json:"subscribers"`
}

// requestMailings are the e-mails a request for an approval sends once it is live, as its release has the pages
// (see mailing): whoever approves it learns of them (none where it went live already).
func (a *API) requestMailings(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	request, err := a.Publisher.Request(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !a.seesRequest(who, *request) {
		a.fail(w, r, errUnknownRequest)
		return
	}
	out := []mailing{}
	if a.Visitors != nil && a.RequestNewsletters != nil &&
		(request.State == publish.StatePending || request.State == publish.StateScheduled) {
		diff, err := a.Publisher.DiffReleases(a.unseeing(r.Context(), who), request.ID, "", maxMailingChanges)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out = a.mailingsIn(r.Context(), diff, func(ctx context.Context, st *site.Site, pages []string) (
			map[string][]visitor.NewsletterEntry, error,
		) {
			return a.RequestNewsletters(ctx, st, request.ID, pages)
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"mailings": out})
}

// maxMailingChanges bounds the changes of a request looked through for e-mails.
const maxMailingChanges = 5000

// mailingsOf are the e-mails the changes of a publish would send (see mailing), as the working tree has the pages;
// none where the server sends none. What cannot be read is left out (the log says why): the dialog warns of what is
// known.
func (a *API) mailingsOf(ctx context.Context, diff *publish.Diff) []mailing {
	if a.Newsletters == nil {
		return []mailing{}
	}
	return a.mailingsIn(ctx, diff, a.Newsletters)
}

// mailingsIn are the e-mails the changes of diff send, with the newsletters of the pages as entriesOf has them.
func (a *API) mailingsIn(ctx context.Context, diff *publish.Diff, entriesOf func(ctx context.Context, st *site.Site,
	pages []string) (map[string][]visitor.NewsletterEntry, error),
) []mailing {
	out := []mailing{}
	if a.Visitors == nil || diff == nil {
		return out
	}
	bySite := map[string][]string{}
	for _, change := range diff.Changes {
		name, ok := strings.CutPrefix(change.Scope, "site:")
		if ok && change.Type == "model" && change.Kind != "deleted" {
			bySite[name] = append(bySite[name], change.Path)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(bySite)) {
		contentSite := a.sites().Site(name)
		if contentSite == nil {
			continue
		}
		entries, err := entriesOf(ctx, contentSite, bySite[name])
		if err != nil {
			a.Log.WarnContext(ctx, "the newsletters of a site could not be read", "site", name, "err", err)
			continue
		}
		for _, page := range bySite[name] {
			for _, entry := range entries[page] {
				state, err := a.Visitors.IssueOf(ctx, contentSite, entry.List, entry.Entry)
				if err != nil || state.State != visitor.IssueNew || state.Subscribers == 0 {
					continue
				}
				out = append(out, mailing{
					Site: name, Page: page, Title: entry.Entry.Title, List: entry.List, ListTitle: entry.Feed.Title,
					Subscribers: state.Subscribers,
				})
			}
		}
	}
	return out
}

// newslettersOf are the newsletters a page of the site of the request is an entry of (its resource path in the
// parameter page), as the working tree has them; false when the answer says why there are none to look at.
func (a *API) newslettersOf(w http.ResponseWriter, r *http.Request, page string) ([]visitor.NewsletterEntry, bool) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return nil, false
	}
	if _, ok := contentSite.PublicPath(page); !ok {
		writeErr(w, http.StatusBadRequest, errors.New(`"page" names a page of the site`))
		return nil, false
	}
	entries, err := a.Newsletters(r.Context(), contentSite, []string{page})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return nil, false
	}
	return entries[page], true
}

type issueView struct {
	List  string `json:"list"`
	Title string `json:"title"`
	visitor.IssueState
}

// issueStates says, for each newsletter a page is an entry of, what became of it: whether it goes out once it is live,
// waits to go out, went out (to how many, and how many the mail server refused), or goes to nobody (the newsletter
// showed it before it sent its entries).
func (a *API) issueStates(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	entries, ok := a.newslettersOf(w, r, r.URL.Query().Get("page"))
	if !ok {
		return
	}
	contentSite := a.sites().Site(r.PathValue("site"))
	views := make([]issueView, 0, len(entries))
	for _, entry := range entries {
		state, err := a.Visitors.IssueOf(r.Context(), contentSite, entry.List, entry.Entry)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		views = append(views, issueView{List: entry.List, Title: entry.Feed.Title, IssueState: state})
	}
	writeJSON(w, http.StatusOK, map[string]any{"newsletters": views})
}

// issueSample is the e-mail of a page as an entry of a newsletter, as the working tree has it, to who (to the address
// of their account, where they have one): false when it cannot be made, and the answer says why.
func (a *API) issueSample(w http.ResponseWriter, r *http.Request, who *authz.Principal, page, list string,
) (msg camusmail.Message, hasAddress, ok bool) {
	entries, ok := a.newslettersOf(w, r, page)
	if !ok {
		return msg, false, false
	}
	at := slices.IndexFunc(entries, func(e visitor.NewsletterEntry) bool { return list == "" || e.List == list })
	if at < 0 {
		writeMessage(w, http.StatusConflict, "The page is no entry of a newsletter: "+
			"an article in the folder of an article overview that sends its articles whole.")
		return msg, false, false
	}
	contentSite := a.sites().Site(r.PathValue("site"))
	fragment, err := a.DraftIssue(r.Context(), contentSite, entries[at].Entry.Link)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return msg, false, false
	}
	to := visitor.Subscriber{Name: a.displayName(r.Context(), who.User)}
	if person, found := a.addresseeNamed(r.Context(), who.User); found {
		to.Email, hasAddress = person.email, true
	}
	msg, err = a.Visitors.SampleIssue(r.Context(), contentSite, entries[at], fragment, to)
	if err != nil {
		visitorError(w, err)
		return msg, false, false
	}
	return msg, hasAddress, true
}

func (a *API) showIssue(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	query := r.URL.Query()
	msg, _, ok := a.issueSample(w, r, who, query.Get("page"), query.Get("list"))
	if !ok {
		return
	}
	writeSample(w, r, msg)
}

func (a *API) sendIssue(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		Page string `json:"page"`
		List string `json:"list"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || in.Page == "" {
		writeErr(w, http.StatusBadRequest, errors.New(`"page" names the page`))
		return
	}
	msg, hasAddress, ok := a.issueSample(w, r, who, in.Page, in.List)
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
