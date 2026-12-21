package admin

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/visitor"
	"github.com/camus-cms/camus/plugin"
)

// The comments of the visitors below the pages of a site (see visitor/comments.go), for the people who moderate them:
// the publishers of the site, the administrators, and those with the role moderator whom the site admits (see
// site.Site.Moderates), since what visitors write is personal data, as with the entries of the forms. A page in a
// hidden part of the site who asks does not see (see site.Site.SeesAddress) has no comments for them. What they decide
// shows on the live servers within a minute, and the plugins of the site that hear of comments hear of it (see
// comments_plugins.go).
//
//	GET    /_camus/api/sites/{site}/comments?state=&page=&by=  the comments (waiting, shown, refused or reported; of a
//	                                                           writer)
//	PATCH  /_camus/api/sites/{site}/comments/{id}              {"page", "state", "reason"}: approve or refuse one
//	DELETE /_camus/api/sites/{site}/comments/{id}?page=        delete one
//	POST   /_camus/api/sites/{site}/comments/{id}/replies      {"page", "text"}: a reply of the editorial team
//	GET    /_camus/api/sites/{site}/comments/blocked           the block list
//	PUT    /_camus/api/sites/{site}/comments/blocked           {"writers": [{"writer", "name"}]}: the block list anew

func (a *API) registerComments(mux *http.ServeMux) {
	base := "/_camus/api/sites/{site}/comments"
	mux.HandleFunc("GET "+base, a.needModerator(a.listComments))
	mux.HandleFunc("PATCH "+base+"/{id}", a.needModerator(a.moderateComment))
	mux.HandleFunc("DELETE "+base+"/{id}", a.needModerator(a.deleteVisitorComment))
	mux.HandleFunc("POST "+base+"/{id}/replies", a.needModerator(a.replyToComment))
	mux.HandleFunc("GET "+base+"/blocked", a.needModerator(a.blockedWriters))
	mux.HandleFunc("PUT "+base+"/blocked", a.needModerator(a.blockWriters))
}

// errCommentPage: a comment is found by its page as well.
var errCommentPage = errors.New("the comment of which page (page: /address)")

// errNeedsModerator: who asks does not moderate the comments of the site.
var errNeedsModerator = errors.New("you do not moderate the comments of this site (the role publisher or moderator)")

// needModerator serves a request about the comments of the site of its address of whoever moderates them (see
// site.Site.Moderates), where there are accounts of visitors.
func (a *API) needModerator(next handler) http.HandlerFunc {
	return a.need(roleModerates, func(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
		if a.Visitors == nil {
			writeErr(w, http.StatusNotFound, errors.New("there are no visitor accounts (visitors.dir is not set)"))
			return
		}
		contentSite := a.siteOf(w, r)
		if contentSite == nil {
			return
		}
		if !contentSite.Moderates(who) {
			a.denied(r, who, "not_moderator")
			writeErr(w, http.StatusForbidden, errNeedsModerator)
			return
		}
		next(w, r, who)
	})
}

func (a *API) listComments(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	query := r.URL.Query()
	state := query.Get("state")
	if state != "" && state != visitor.CommentWaiting && state != visitor.CommentShown &&
		state != visitor.CommentRefused && state != visitor.CommentReported {
		writeErr(w, http.StatusBadRequest, visitor.ErrCommentState)
		return
	}
	comments, err := a.Visitors.ModerationList(r, contentSite, state, query.Get("page"), query.Get("by"))
	if err != nil {
		visitorError(w, err)
		return
	}
	comments = slices.DeleteFunc(comments, func(comment visitor.ModeratedComment) bool {
		return !contentSite.SeesAddress(who, comment.Page)
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"comments": comments, "moderation": contentSite.CommentModeration(),
		"check": a.commentCheck(contentSite),
	})
}

// commentCheck is what the AI service does with the comments of a site: site.CheckHint or site.CheckDecide; "" where
// it checks none (the site asks for no check, or the server has no AI service).
func (a *API) commentCheck(contentSite *site.Site) string {
	if !contentSite.ChecksComments() || !slices.Contains(a.aiFunctions(contentSite), ai.Comments) {
		return ""
	}
	return contentSite.CommentCheck()
}

// commentRequest is what a moderator sends about a comment.
type commentRequest struct {
	Page   string `json:"page"`
	State  string `json:"state"`
	Reason string `json:"reason"`
	Text   string `json:"text"`
}

// commentOf reads what a request says about the comment of its address, and answers where it cannot be served: 400
// for no page, 404 for one in a hidden part of the site who does not see.
func (a *API) commentOf(w http.ResponseWriter, r *http.Request, who *authz.Principal, page string) bool {
	contentSite := a.siteOf(w, r)
	switch {
	case contentSite == nil:
		return false
	case !strings.HasPrefix(page, "/"):
		writeErr(w, http.StatusBadRequest, errCommentPage)
		return false
	case !contentSite.SeesAddress(who, page):
		writeErr(w, http.StatusNotFound, resource.ErrNotFound)
		return false
	}
	return true
}

func (a *API) moderateComment(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in commentRequest
	if !readBody(w, r, &in) || !a.commentOf(w, r, who, in.Page) {
		return
	}
	contentSite := a.siteOf(w, r)
	comment, err := a.Visitors.Moderate(r, who.User, contentSite, in.Page, r.PathValue("id"), in.State, in.Reason)
	switch {
	case errors.Is(err, visitor.ErrCommentState):
		writeErr(w, http.StatusBadRequest, err)
	case err != nil:
		commentError(w, err)
	default:
		a.decided(r.Context(), contentSite, comment)
		writeJSON(w, http.StatusOK, comment)
	}
}

func (a *API) deleteVisitorComment(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	page := r.URL.Query().Get("page")
	if !a.commentOf(w, r, who, page) {
		return
	}
	contentSite := a.siteOf(w, r)
	comment, err := a.Visitors.RemoveComment(r.Context(), who.User, contentSite, page, r.PathValue("id"))
	if err != nil {
		commentError(w, err)
		return
	}
	comment.Deleted, comment.DecidedBy, comment.DecidedAt = true, who.User, time.Now().UTC()
	a.decided(r.Context(), contentSite, comment)
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) replyToComment(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in commentRequest
	if !readBody(w, r, &in) || !a.commentOf(w, r, who, in.Page) {
		return
	}
	name := a.displayName(r.Context(), who.User)
	if who.Name != "" {
		name = who.Name
	}
	contentSite := a.siteOf(w, r)
	reply, err := a.Visitors.ReplyAsSite(r, who.User, name, contentSite, in.Page, r.PathValue("id"), in.Text)
	if err != nil {
		commentError(w, err)
		return
	}
	a.tellPlugins(r.Context(), contentSite, plugin.EventCommentPosted, reply)
	writeJSON(w, http.StatusCreated, reply)
}

func (a *API) blockedWriters(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	blocked, err := a.Visitors.BlockedWriters(r.Context(), contentSite)
	if err != nil {
		visitorError(w, err)
		return
	}
	if blocked == nil {
		blocked = []visitor.BlockedWriter{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"writers": blocked})
}

func (a *API) blockWriters(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	var in struct {
		Writers []visitor.BlockedWriter `json:"writers"`
	}
	if !readBody(w, r, &in) {
		return
	}
	blocked, err := a.Visitors.SetBlockedWriters(r.Context(), who.User, contentSite, in.Writers)
	if err != nil {
		commentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"writers": blocked})
}

// commentError answers an error of the comments: 404 for a comment that is not there (any more), 400 for one asked
// wrong.
func commentError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, visitor.ErrNotFound):
		writeMessage(w, http.StatusNotFound, "The comment is not there (any more).")
	case errors.Is(err, visitor.ErrInvalidComment):
		writeErr(w, http.StatusBadRequest, err)
	default:
		visitorError(w, err)
	}
}
