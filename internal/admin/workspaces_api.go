package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/workspace"
)

// The workspaces: parts of a site that a group of editors changes apart from the working tree, standing on the live
// state (see package workspace). Publishers define them, and its managers decide who works in one (see managers.go);
// whoever works in one chooses it, and from then on every request of theirs reads and writes it (see need): the
// content, the preview, the overview of changes, publishing and submitting for approval all concern the workspace.
//
//	GET            /_camus/api/workspaces                   the workspaces the caller may work in (a publisher: all),
//	                                                        with how many changes and conflicts each has, and which
//	                                                        one the caller works in (current)
//	POST           /_camus/api/workspaces                   define one (role publisher)
//	PUT|DELETE     /_camus/api/workspaces/{name}            change or delete one (role publisher; deleting drops its
//	                                                        changes, ?dry_run=true only says how many); a manager
//	                                                        changes who works in it, its title and description
//	PUT            /_camus/api/workspace                    choose the workspace to work in: {"name"} ("": the working
//	                                                        tree)
//	GET            /_camus/api/workspaces/{name}/changes    what it changed, with the conflicts
//	POST           /_camus/api/workspaces/{name}/discard    take changes back: {"paths"} (none: all of them; where it
//	                                                        has managers, a member only those they alone wrote)
//	POST           /_camus/api/workspaces/{name}/resolve    settle a conflict: {"path", "keep"}
//	POST           /_camus/api/workspaces/{name}/take       into the working tree: {"paths", "overwrite"} (where it
//	                                                        has managers or reviewers, one of them, see takeRule)
//	GET|POST       /_camus/api/workspaces/{name}/merge      merge a conflict, or (with=tree) a change the working tree
//	                                                        changed too (see workspace_merge.go)
func (a *API) registerWorkspaces(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/workspaces", a.needTree(RoleEditor, a.listWorkspaces))
	mux.HandleFunc("POST /_camus/api/workspaces", a.needTree(RoleEditor, a.createWorkspace))
	mux.HandleFunc("PUT /_camus/api/workspaces/{name}", a.needTree(RoleEditor, a.updateWorkspace))
	mux.HandleFunc("DELETE /_camus/api/workspaces/{name}", a.needTree(RoleEditor, a.deleteWorkspace))
	mux.HandleFunc("PUT /_camus/api/workspace", a.needTree(RoleEditor, a.chooseWorkspace))
	mux.HandleFunc("GET /_camus/api/workspaces/{name}/changes", a.needTree(RoleEditor, a.workspaceChanges))
	mux.HandleFunc("POST /_camus/api/workspaces/{name}/discard", a.needTree(RoleEditor, a.discardWorkspace))
	mux.HandleFunc("POST /_camus/api/workspaces/{name}/resolve", a.needTree(RoleEditor, a.resolveWorkspace))
	mux.HandleFunc("POST /_camus/api/workspaces/{name}/take", a.needTree(RoleEditor, a.takeWorkspace))
	mux.HandleFunc("GET /_camus/api/workspaces/{name}/merge", a.needTree(RoleEditor, a.mergeProposal))
	mux.HandleFunc("POST /_camus/api/workspaces/{name}/merge", a.needTree(RoleEditor, a.mergeWorkspace))
}

// errNoWorkspaces: the server keeps no workspaces.
var errNoWorkspaces = errors.New("this server has no workspaces")

// workspaceInfo is a workspace as the UI lists it.
type workspaceInfo struct {
	*workspace.Workspace
	Member    bool `json:"member"`    // named, or with one of its roles
	Manager   bool `json:"manager"`   // one of its managers (see workspace.Manager)
	Reviewer  bool `json:"reviewer"`  // one of its reviewers (see workspace.Reviewer)
	MayEnter  bool `json:"may_enter"` // may work in it (see workspace.MayEnter)
	MayTake   bool `json:"may_take"`  // may take its changes into the working tree (see takeRule)
	Changes   int  `json:"changes"`
	Conflicts int  `json:"conflicts"`
}

func (a *API) describeWorkspace(ctx context.Context, space *workspace.Workspace, who *authz.Principal) (workspaceInfo,
	error,
) {
	info := workspaceInfo{
		Workspace: space, Member: space.Member(who), Manager: space.Manager(who), Reviewer: space.Reviewer(who),
		MayEnter: a.Workspaces.MayEnter(space, who),
	}
	_, refused := a.takeRule(space, who)
	info.MayTake = refused == nil
	view, err := a.Workspaces.View(ctx, space.Name)
	if err != nil {
		return info, err
	}
	changes, err := view.Changes(ctx)
	if err != nil {
		return info, err
	}
	info.Changes = len(changes)
	for _, c := range changes {
		if c.Conflict {
			info.Conflicts++
		}
	}
	return info, nil
}

func (a *API) listWorkspaces(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	out := map[string]any{"enabled": a.Workspaces != nil, "current": "", "workspaces": []workspaceInfo{}}
	if a.Workspaces == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	ctx := r.Context()
	spaces, err := a.Workspaces.List(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	list := []workspaceInfo{}
	for _, space := range spaces {
		if !a.Workspaces.MayEnter(space, who) {
			continue
		}
		info, err := a.describeWorkspace(ctx, space, who)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		list = append(list, info)
	}
	current, err := a.Workspaces.Entered(ctx, who)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if current != nil {
		out["current"] = current.Name
	}
	out["workspaces"] = list
	writeJSON(w, http.StatusOK, out)
}

// workspaceChoice is a workspace as the switch in the top bar offers it.
type workspaceChoice struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Site  string `json:"site"`
}

// workspaceStatus tells the UI what its switch offers: the workspaces who may work in, and the one they work in (null:
// the working tree), with its paths. nil when the server keeps no workspaces; a problem leaves the switch out.
func (a *API) workspaceStatus(ctx context.Context, who *authz.Principal) map[string]any {
	if a.Workspaces == nil || !who.Has(RoleEditor) {
		return nil
	}
	spaces, err := a.Workspaces.List(ctx)
	if err == nil {
		var current *workspace.Workspace
		if current, err = a.Workspaces.Entered(ctx, who); err == nil {
			choices := []workspaceChoice{}
			for _, space := range spaces {
				if a.Workspaces.MayEnter(space, who) {
					choices = append(choices, workspaceChoice{Name: space.Name, Title: space.Title, Site: space.Site})
				}
			}
			return map[string]any{"available": choices, "current": current}
		}
	}
	a.Log.ErrorContext(ctx, "the workspaces cannot be read", "err", err)
	return nil
}

// workspaceBody is the definition of a workspace as the UI sends it.
type workspaceBody struct {
	Name        string   `json:"name"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Site        string   `json:"site"`
	Paths       []string `json:"paths"`
	Users       []string `json:"users"`
	Groups      []string `json:"groups"`
	Roles       []string `json:"roles"`
	// Managers: who decides who works in it, takes its changes and publishes them ({"users", "groups", "roles"})
	Managers workspace.People `json:"managers"`
	// Reviewers: who approves what it publishes ({"users", "groups", "roles"}; none: the publishers)
	Reviewers workspace.People `json:"reviewers"`
	Exclusive bool             `json:"exclusive"`
}

func (body workspaceBody) definition(name string) *workspace.Workspace {
	return &workspace.Workspace{
		Name: name, Title: body.Title, Description: body.Description, Site: body.Site, Paths: body.Paths,
		Users: body.Users, Groups: body.Groups, Roles: body.Roles, Managers: body.Managers, Reviewers: body.Reviewers,
		Exclusive: body.Exclusive,
	}
}

func (a *API) createWorkspace(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if a.Workspaces == nil {
		writeErr(w, http.StatusNotImplemented, errNoWorkspaces)
		return
	}
	var in workspaceBody
	if !readBody(w, r, &in) {
		return
	}
	space := in.definition(strings.TrimSpace(in.Name))
	switch {
	case !a.admitsSite(who, space.Site):
		a.fail(w, r, errUnknownSite)
		return
	case !a.publishesNamed(who, space.Site): // who publishes the site sets up its workspaces
		a.fail(w, r, errNeedsPublisher)
		return
	}
	if err := a.Workspaces.Create(r.Context(), space, who.User); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "workspace created", "workspace", space.Name, "site", space.Site,
		"paths", space.Paths, "user", who.User)
	a.writeWorkspace(w, r, http.StatusCreated, space.Name, who)
}

func (a *API) updateWorkspace(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if a.Workspaces == nil {
		writeErr(w, http.StatusNotImplemented, errNoWorkspaces)
		return
	}
	var in workspaceBody
	if !readBody(w, r, &in) {
		return
	}
	current, err := a.Workspaces.Get(r.Context(), r.PathValue("name"))
	if err == nil && (!a.Workspaces.Sees(current, who) || !a.admitsSite(who, in.Site)) {
		err = workspace.ErrNotFound
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	publisher := a.publishesWorkspace(current, who) && (in.Site == current.Site || a.publishesNamed(who, in.Site))
	space, err := managedUpdate(current, in.definition(current.Name), who, publisher)
	if err == nil {
		err = a.Workspaces.Update(r.Context(), space)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "workspace changed", "workspace", space.Name, "site", space.Site,
		"paths", space.Paths, "user", who.User)
	a.writeWorkspace(w, r, http.StatusOK, space.Name, who)
}

func (a *API) writeWorkspace(w http.ResponseWriter, r *http.Request, status int, name string, who *authz.Principal) {
	space, err := a.Workspaces.Get(r.Context(), name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	info, err := a.describeWorkspace(r.Context(), space, who)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, status, info)
}

// deleteWorkspace deletes a workspace with its changes; ?dry_run=true only says how many it has.
func (a *API) deleteWorkspace(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if a.Workspaces == nil {
		writeErr(w, http.StatusNotImplemented, errNoWorkspaces)
		return
	}
	ctx, name := r.Context(), r.PathValue("name")
	view, err := a.Workspaces.View(ctx, name)
	switch {
	case err == nil && !a.Workspaces.Sees(view.Workspace(), who):
		err = workspace.ErrNotFound
	case err == nil && !a.publishesWorkspace(view.Workspace(), who):
		err = errNeedsPublisher
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	paths, err := view.Paths(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if r.URL.Query().Get("dry_run") == "true" {
		writeJSON(w, http.StatusOK, map[string]any{"dry_run": true, "changes": len(paths)})
		return
	}
	if err := a.Workspaces.Delete(ctx, name); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(ctx, "workspace deleted", "workspace", name, "changes", len(paths), "user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": name, "changes": len(paths)})
}

// chooseWorkspace makes the caller work in a workspace from now on ({"name"}; "": in the working tree).
func (a *API) chooseWorkspace(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if a.Workspaces == nil {
		writeErr(w, http.StatusNotImplemented, errNoWorkspaces)
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !readBody(w, r, &in) {
		return
	}
	if err := a.Workspaces.Choose(r.Context(), who, strings.TrimSpace(in.Name)); err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"current": strings.TrimSpace(in.Name)})
}

// enterable returns the view of the workspace of the request's path, if who may work in it.
func (a *API) enterable(w http.ResponseWriter, r *http.Request, who *authz.Principal) (*workspace.View, bool) {
	if a.Workspaces == nil {
		writeErr(w, http.StatusNotImplemented, errNoWorkspaces)
		return nil, false
	}
	space, err := a.Workspaces.Get(r.Context(), r.PathValue("name"))
	if err == nil && !a.Workspaces.MayEnter(space, who) {
		err = workspace.ErrNotMember
	}
	if err != nil {
		a.fail(w, r, err)
		return nil, false
	}
	view, err := a.Workspaces.View(r.Context(), space.Name)
	if err != nil {
		a.fail(w, r, err)
		return nil, false
	}
	return view, true
}

// seesChangesOf refuses to work on the changes of the workspace of view in paths (none: all of them) unless who sees
// all of them: a path in a hidden part they do not see, or in a site they may not see, is not there for them
// (resource.ErrNotFound); a change in such a part among those it takes in refuses all of it (errHoldsUnseen), as it
// would discard, take or settle what they never saw (see site.Site.Sees).
func (a *API) seesChangesOf(ctx context.Context, view *workspace.View, paths []string, who *authz.Principal) error {
	reg := a.sites()
	roots := make([]string, 0, len(paths))
	for _, p := range paths {
		cleaned, err := resource.Clean(p)
		if err != nil {
			return err
		}
		if reg.Hides(who, cleaned) || reg.Unseen(who, cleaned) {
			return fmt.Errorf("%w: %s", resource.ErrNotFound, cleaned)
		}
		roots = append(roots, cleaned)
	}
	changes, err := view.Changes(ctx)
	if err != nil {
		return err
	}
	for _, ch := range changes {
		if (len(roots) == 0 || under(ch.Path, roots)) && a.conceals(who, ch.Path) {
			return errHoldsUnseen
		}
	}
	return nil
}

// workspaceChange is a change of a workspace as the UI lists it: with the title and the address of a page, and whether
// who asks may discard it (see mayDiscard).
type workspaceChange struct {
	workspace.Change
	Title      string `json:"title,omitempty"`
	URL        string `json:"url,omitempty"`
	MayDiscard bool   `json:"may_discard"`
}

func (a *API) workspaceChanges(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	view, ok := a.enterable(w, r, who)
	if !ok {
		return
	}
	ctx := r.Context()
	changes, err := view.Changes(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	// where who discards only what they alone wrote, who wrote each change
	var authors map[string]workspace.Authorship
	if !a.discardsAny(view.Workspace(), who) {
		if authors, err = a.Workspaces.ChangeAuthors(ctx, view.Workspace().Name, nil); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	out := make([]workspaceChange, 0, len(changes))
	conflicts, unseen := 0, 0
	for _, ch := range changes {
		if a.conceals(who, ch.Path) { // in a hidden part they do not see: counted, not named
			unseen++
			continue
		}
		described := workspaceChange{Change: ch, MayDiscard: authors == nil || wroteAlone(authors[ch.Path], who)}
		if ch.Conflict {
			conflicts++
		}
		if model.IsModelFile(ch.Path) {
			var from resource.Driver = view
			if ch.Kind == "deleted" {
				from = view.Live()
			}
			if loaded, err := from.Get(ctx, ch.Path); err == nil {
				if page, err := model.Parse(ch.Path, loaded.Data); err == nil {
					described.Title = page.Title
				}
			}
			if contentSite := a.sites().ForResource(ch.Path); contentSite != nil && ch.Kind != "deleted" {
				described.URL = publicURL(contentSite, ch.Path)
			}
		}
		out = append(out, described)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace": view.Workspace().Name, "release": view.Live().Revision(), "changes": out, "conflicts": conflicts,
		"unseen": unseen,
	})
}

func (a *API) discardWorkspace(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	view, ok := a.enterable(w, r, who)
	if !ok {
		return
	}
	var in struct {
		Paths []string `json:"paths"`
	}
	if !readBody(w, r, &in) {
		return
	}
	if err := a.seesChangesOf(r.Context(), view, in.Paths, who); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.mayDiscard(r.Context(), view.Workspace(), in.Paths, who); err != nil {
		a.fail(w, r, err)
		return
	}
	discarded, err := view.Discard(r.Context(), in.Paths)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "workspace changes discarded", "workspace", view.Workspace().Name,
		"paths", in.Paths, "changes", discarded, "user", who.User)
	writeJSON(w, http.StatusOK, map[string]int{"discarded": discarded})
}

// takeWorkspace brings changes of a workspace into the working tree without publishing them ({"paths"}, none:
// everything; "overwrite": also where the working tree changed the file since, see workspace.Manager.Take).
func (a *API) takeWorkspace(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	view, ok := a.enterable(w, r, who)
	if !ok {
		return
	}
	var in struct {
		Paths     []string `json:"paths"`
		Overwrite bool     `json:"overwrite"`
	}
	if !readBody(w, r, &in) {
		return
	}
	if err := a.seesChangesOf(r.Context(), view, in.Paths, who); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.mayTake(r.Context(), view.Workspace(), in.Paths, who); err != nil {
		a.fail(w, r, err)
		return
	}
	name := view.Workspace().Name
	taken, err := a.Workspaces.Take(r.Context(), name, in.Paths, in.Overwrite)
	if taken > 0 {
		a.Log.InfoContext(r.Context(), "workspace changes taken into the working tree", "workspace", name,
			"paths", in.Paths, "overwrite", in.Overwrite, "changes", taken, "user", who.User)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"taken": taken})
}

func (a *API) resolveWorkspace(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	view, ok := a.enterable(w, r, who)
	if !ok {
		return
	}
	var in struct {
		Path string `json:"path"`
		Keep bool   `json:"keep"`
	}
	if !readBody(w, r, &in) {
		return
	}
	if err := a.seesChangesOf(r.Context(), view, []string{in.Path}, who); err != nil {
		a.fail(w, r, err)
		return
	}
	// giving a change up discards it
	if !in.Keep {
		if err := a.mayDiscard(r.Context(), view.Workspace(), []string{in.Path}, who); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if err := a.Workspaces.Resolve(r.Context(), view.Workspace().Name, in.Path, in.Keep); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "workspace conflict settled", "workspace", view.Workspace().Name,
		"path", in.Path, "keep", in.Keep, "user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{"path": in.Path, "keep": in.Keep})
}

// conflictsError refuses to publish or submit changes of a workspace that went live in another state since the
// workspace first changed them: they are kept or given up first (see resolveWorkspace).
type conflictsError struct{ Paths []string }

func (e *conflictsError) Error() string {
	return fmt.Sprintf("%d change(s) of the workspace went live in another state since; "+
		"keep them or give them up first", len(e.Paths))
}

// fromWorkspace adds to options what a release from the workspace the request works in records: the workspace, and
// its journal, which tells who wrote the changes. It refuses (conflictsError) while a change it takes is in conflict.
// Outside a workspace it does nothing.
func (a *API) fromWorkspace(ctx context.Context, options *publish.Options) error {
	view := workspace.ViewFrom(ctx)
	if view == nil {
		return nil
	}
	conflicts, err := view.Conflicts(ctx)
	if err != nil {
		return err
	}
	var roots []string
	for _, name := range options.Sites {
		if contentSite := a.sites().Site(name); contentSite != nil {
			roots = append(roots, contentSite.Root)
		}
	}
	for _, p := range options.Paths {
		if cleaned, err := resource.Clean(p); err == nil {
			roots = append(roots, cleaned)
		}
	}
	var taken []string
	for _, p := range conflicts {
		if len(options.Sites) == 0 && len(options.Paths) == 0 || under(p, roots) {
			taken = append(taken, p)
		}
	}
	if len(taken) > 0 {
		return &conflictsError{Paths: taken}
	}
	options.Workspace = view.Workspace().Name
	options.Authors = a.Workspaces.Journal(options.Workspace)
	return nil
}

func under(p string, roots []string) bool {
	for _, root := range roots {
		if root == "/" || p == root || strings.HasPrefix(p, root+"/") {
			return true
		}
	}
	return false
}

// workspaceSource returns what a request of the workspace name reads (nil: the working tree, or the workspace is gone):
// what an approval compares a request of that workspace with.
func (a *API) workspaceSource(ctx context.Context, name string) (resource.Driver, error) {
	if name == "" || a.Workspaces == nil {
		return nil, nil
	}
	view, err := a.Workspaces.View(ctx, name)
	if errors.Is(err, workspace.ErrNotFound) {
		return nil, nil
	}
	return view, err
}
