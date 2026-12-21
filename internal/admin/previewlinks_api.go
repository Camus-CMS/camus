package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/previewlink"
	"github.com/camus-cms/camus/internal/workspace"
)

// The preview links (see package previewlink): an editor makes an address that shows pages or folders of a site, as
// the working tree or the workspace they work in holds them, to whoever has the address, without signing in, for some
// days. Whoever made a link, or an administrator, withdraws it; it ends by itself when it expires, and when whoever
// made it may no longer edit the site (see server/previewlinks.go). A link follows its pages and folders when they
// move (relocate_api.go), or their site is renamed (sites_api.go).
//
//	GET    /_camus/api/preview-links        the links that last, the user's own (an administrator's: all);
//	                                        ?path=<path> only those that show it
//	POST   /_camus/api/preview-links        make one: {"paths": [pages and folders of one site], "days", "note"}
//	DELETE /_camus/api/preview-links/{id}   withdraw one (who made it, or an administrator)
func (a *API) registerPreviewLinks(mux *http.ServeMux) {
	if a.PreviewLinks == nil {
		return
	}
	mux.HandleFunc("GET /_camus/api/preview-links", a.need(RoleEditor, a.listPreviewLinks))
	mux.HandleFunc("POST /_camus/api/preview-links", a.need(RoleEditor, a.createPreviewLink))
	mux.HandleFunc("DELETE /_camus/api/preview-links/{id}", a.need(RoleEditor, a.deletePreviewLink))
}

// previewLinkDays is how many days a link lasts at most; 0 where there are none.
func (a *API) previewLinkDays() int {
	if a.PreviewLinks == nil {
		return 0
	}
	return a.PreviewLinkDays
}

// errNotYourLink: somebody who neither made a link nor is an administrator tried to withdraw it.
var errNotYourLink = errors.New("only who made a preview link, or an administrator, may withdraw it")

// previewLinkView is a link as the API shows it: with the address it opens first, the name of whoever made it, and
// whether the user made it.
type previewLinkView struct {
	*previewlink.Link
	Path   string `json:"path"` // the address it opens first, on this server
	Author string `json:"author"`
	Mine   bool   `json:"mine"`
}

func (a *API) previewLinkView(ctx context.Context, who *authz.Principal, link *previewlink.Link) previewLinkView {
	view := previewLinkView{
		Link: link, Path: link.Base() + "/", Author: a.displayName(ctx, link.CreatedBy),
		Mine: link.CreatedBy == who.User,
	}
	if contentSite := a.sites().Site(link.Site); contentSite != nil {
		switch {
		case len(link.Pages) > 0:
			if publicPath, ok := contentSite.PublicPath(link.Pages[0]); ok {
				view.Path = link.Base() + publicPath
			}
		case len(link.Folders) > 0:
			if rel, ok := contentSite.Rel(link.Folders[0]); ok {
				view.Path = link.Base() + strings.TrimSuffix(rel, "/") + "/"
			}
		}
	}
	return view
}

func (a *API) listPreviewLinks(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	links, err := a.PreviewLinks.List(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	shown := r.URL.Query().Get("path")
	out := []previewLinkView{}
	for _, link := range links {
		if link.CreatedBy != who.User && !who.Has(RoleAdmin) {
			continue
		}
		if shown != "" && !slices.Contains(link.Paths(), shown) && !link.Within(shown) {
			continue
		}
		out = append(out, a.previewLinkView(r.Context(), who, link))
	}
	writeJSON(w, http.StatusOK, out)
}

// newPreviewLink is what makes a link.
type newPreviewLink struct {
	Paths []string `json:"paths"`
	Days  int      `json:"days"`
	Note  string   `json:"note"`
}

func (a *API) createPreviewLink(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in newPreviewLink
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	ctx := r.Context()
	link := previewlink.Link{
		Note: in.Note, CreatedBy: who.User, Roles: who.Roles, Groups: who.Groups,
		Workspace: workspace.NameFrom(ctx),
	}
	if in.Days < 1 || in.Days > a.PreviewLinkDays {
		writeErr(w, http.StatusUnprocessableEntity,
			fmt.Errorf("%w: a link lasts at least a day and at most %d days",
				previewlink.ErrInvalid, a.PreviewLinkDays))
		return
	}
	link.Expires = time.Now().Add(time.Duration(in.Days) * 24 * time.Hour)
	for _, resourcePath := range in.Paths {
		if err := a.addToPreviewLink(ctx, who, &link, resourcePath); err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err)
			return
		}
		// a folder that holds a hidden part they do not see is refused, as what works on all of it is: the link
		// would leave the part out, and they would share a folder they do not see all of
		if a.refuseConcealed(w, who, resourcePath) {
			return
		}
	}
	created, err := a.PreviewLinks.Create(ctx, link)
	if errors.Is(err, previewlink.ErrInvalid) {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	event := audit.Event{
		Action: audit.ActionPreviewLinkCreate, Target: previewLinkTarget(created), Result: audit.ResultOK,
		Details: map[string]any{
			"pages": created.Pages, "folders": created.Folders, "expires": created.Expires.Format(time.RFC3339),
			"note": created.Note,
		},
	}
	if err := audit.Record(ctx, a.Audit, event); err != nil {
		a.Log.ErrorContext(ctx, "audit: a preview link was made", "link", created.ID, "err", err)
	}
	a.Log.InfoContext(ctx, "preview link made", "link", created.ID, "site", created.Site, "user", who.User,
		"expires", created.Expires)
	writeJSON(w, http.StatusCreated, a.previewLinkView(ctx, who, created))
}

// addToPreviewLink adds a page or a folder to a link: of the site of the others, which the user may see, and there in
// the working tree or the workspace they work in.
func (a *API) addToPreviewLink(
	ctx context.Context, who *authz.Principal, link *previewlink.Link, resourcePath string,
) error {
	cleaned := path.Clean("/" + resourcePath)
	info := a.subjectOf(ctx, cleaned)
	contentSite := a.sites().ForResource(cleaned)
	switch {
	case info.Site == "" || contentSite == nil || contentSite.IsLibrary() || !contentSite.Admits(who):
		return fmt.Errorf("%w: %s lies in no site", previewlink.ErrInvalid, resourcePath)
	case link.Site != "" && link.Site != contentSite.Name:
		return fmt.Errorf("%w: a link shows pages of one site", previewlink.ErrInvalid)
	case info.Missing:
		return fmt.Errorf("%w: %s does not exist", previewlink.ErrInvalid, cleaned)
	case info.Kind == "site":
		return fmt.Errorf("%w: a link shows pages and folders, not a whole site", previewlink.ErrInvalid)
	case info.Kind == "page" && strings.HasPrefix(path.Base(cleaned), "_"):
		return fmt.Errorf("%w: %s is no page visitors see", previewlink.ErrInvalid, cleaned)
	case info.Kind == "page":
		link.Pages = append(link.Pages, cleaned)
	case info.Kind == "folder":
		link.Folders = append(link.Folders, cleaned)
	default:
		return fmt.Errorf("%w: %s is no page and no folder", previewlink.ErrInvalid, cleaned)
	}
	link.Site = contentSite.Name
	return nil
}

func (a *API) deletePreviewLink(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	ctx := r.Context()
	found, err := a.PreviewLinks.Get(ctx, r.PathValue("id"))
	if err == nil && found.CreatedBy != who.User && !who.Has(RoleAdmin) {
		err = errNotYourLink
	}
	if err == nil {
		err = a.PreviewLinks.Delete(ctx, found.ID)
	}
	switch {
	case errors.Is(err, previewlink.ErrNotFound):
		writeErr(w, http.StatusNotFound, err)
		return
	case errors.Is(err, errNotYourLink):
		writeErr(w, http.StatusForbidden, err)
		return
	case err != nil:
		a.fail(w, r, err)
		return
	}
	event := audit.Event{
		Action: audit.ActionPreviewLinkDelete, Target: previewLinkTarget(found), Result: audit.ResultOK,
		Details: map[string]any{"pages": found.Pages, "folders": found.Folders},
	}
	if err := audit.Record(ctx, a.Audit, event); err != nil {
		a.Log.ErrorContext(ctx, "audit: a preview link was withdrawn", "link", found.ID, "err", err)
	}
	a.Log.InfoContext(ctx, "preview link withdrawn", "link", found.ID, "user", who.User)
	w.WriteHeader(http.StatusNoContent)
}

// previewLinkTarget names a link for the audit: its site, its ID (never the token) and its workspace.
func previewLinkTarget(l *previewlink.Link) map[string]string {
	target := map[string]string{"site": l.Site, "preview_link": l.ID}
	if l.Workspace != "" {
		target["workspace"] = l.Workspace
	}
	return target
}

// movePreviewLinks lets the links that show from, or something in it, show the same at to: a move took it there, or
// the site fromSite was renamed toSite (both "" for a move within a site). A failure is only logged; the move is done
// either way.
func (a *API) movePreviewLinks(ctx context.Context, fromSite, toSite, from, to string) {
	if a.PreviewLinks == nil {
		return
	}
	n, err := a.PreviewLinks.Move(ctx, fromSite, toSite, from, to)
	if err != nil {
		a.Log.ErrorContext(ctx, "moving the preview links along failed", "from", from, "to", to, "err", err)
	} else if n > 0 {
		a.Log.InfoContext(ctx, "preview links moved along", "from", from, "to", to, "count", n)
	}
}

// PersonOf is somebody as the editorial server knows them now, with their roles and groups: their account, the
// development user, or whom a gateway named last with an address (see seen). known says whether the server can tell:
// with the built-in user management it can, and who is nil then for an account that is gone or locked; with a
// gateway it only knows what the requests of somebody said, and nothing of somebody it has not seen.
func (a *API) PersonOf(ctx context.Context, user string) (who *authz.Principal, known bool) {
	if a.Policy != nil && a.Policy.DevUser != "" && a.Policy.DevUser == user {
		return &authz.Principal{User: user, Roles: a.Policy.DevRoles, Groups: a.Policy.DevGroups, Source: "dev"}, true
	}
	if a.Auth != nil {
		account, ok := a.Auth.Store.Get(user)
		if ok && !account.Disabled {
			groups, roles := a.Auth.Memberships(account)
			who := &authz.Principal{User: user, Name: account.Name(), Roles: roles, Groups: groups, Source: "local"}
			return who, true
		}
		if !a.gateway() {
			return nil, true
		}
	}
	if a.gateway() {
		person, err := a.UserSettings.Person(ctx, user)
		if err == nil && person.Seen != nil {
			return &authz.Principal{
				User: user, Name: person.Seen.Name, Roles: person.Seen.Roles, Groups: person.Seen.Groups,
				Source: "header",
			}, true
		}
	}
	return nil, false
}
