package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/workspace"
)

// registerRelocate adds the endpoints that copy and move pages, media files and folders (see relocate.go).
func (a *API) registerRelocate(mux *http.ServeMux) {
	mux.HandleFunc("POST /_camus/api/files/copy", a.need(RoleEditor, a.copyFiles))
	mux.HandleFunc("POST /_camus/api/files/move", a.need(RoleEditor, a.moveFiles))
}

// relocateBody is the JSON body of both endpoints. Booleans that default to true are pointers so that "absent" can be
// told from "false". The places are "source" and "target", not "from" and "to": a body that begins with "from" and a
// path reads as SQL to the rules of a web application firewall against SQL injection, and is refused in front of Camus.
type relocateBody struct {
	Source string `json:"source"`
	Target string `json:"target"`
	DryRun bool   `json:"dry_run"` // only plan: report what would happen, change nothing

	UpdateReferences   *bool   `json:"update_references"`    // move: default true
	LeaveRedirect      bool    `json:"leave_redirect"`       // move of a single page
	RetargetInsideCopy *bool   `json:"retarget_inside_copy"` // copy of a folder: default true
	NewTitle           *string `json:"new_title"`            // copy of a single page
}

// relocationResponse is what the endpoints answer, for a dry run as well as for the real thing.
type relocationResponse struct {
	Operation  string           `json:"operation"`
	DryRun     bool             `json:"dry_run"`
	Done       bool             `json:"done"` // the change was made
	Folder     bool             `json:"folder"`
	TotalFiles int              `json:"total_files"`
	Files      []plannedFile    `json:"files"` // at most maxListedEntries
	Conflicts  []string         `json:"conflicts"`
	Blocked    []string         `json:"blocked"`
	Rewrites   []plannedRewrite `json:"rewrites"`
	Warnings   []string         `json:"warnings"`
	Redirect   string           `json:"redirect,omitempty"`
	Folders    []string         `json:"empty_folders"` // empty folders that go along (created at the target)
	Error      string           `json:"error,omitempty"`
}

func (a *API) copyFiles(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	a.relocate(w, r, who, false)
}

func (a *API) moveFiles(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	a.relocate(w, r, who, true)
}

// relocate serves both endpoints. It plans the operation under the same lock that saves a page, so nothing changes
// between planning and doing. A dry run answers with the plan; otherwise conflicts and pages that cannot be rewritten
// safely refuse the request (409), and everything else is carried out, with a full undo if a step fails.
func (a *API) relocate(w http.ResponseWriter, r *http.Request, who *authz.Principal, isMove bool) {
	var body relocateBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	request := relocation{
		From: body.Source, To: body.Target, Move: isMove,
		UpdateReferences:   body.UpdateReferences == nil || *body.UpdateReferences,
		LeaveRedirect:      body.LeaveRedirect,
		RetargetInsideCopy: body.RetargetInsideCopy == nil || *body.RetargetInsideCopy,
		NewTitle:           body.NewTitle,
	}
	reg := a.sites()
	worker := &relocator{
		guarded: a.Guarded, raw: a.Raw, sites: reg, media: a.Media, packs: a.languages(),
		unseen: func(p string) bool { return reg.Hides(who, p) },
	}
	// a folder that holds what who does not see, they would move only in part
	if isMove && a.admits(who, request.From) && a.refuseConcealed(w, who, request.From) {
		return
	}

	// Planning and carrying out happen under the same lock as saving a page, so no page changes in between.
	a.modelMu.Lock()
	defer a.modelMu.Unlock()

	plan, err := worker.planRelocation(r.Context(), request)
	if err != nil {
		var problem *relocateError
		if errors.As(err, &problem) {
			writeErr(w, problem.Status, problem)
			return
		}
		a.fail(w, r, err)
		return
	}
	for _, file := range plan.Files { // a move removes the source and may leave a redirect there; both ends are written
		if isMove {
			if err := a.mayWrite(r.Context(), who, file.From); err != nil {
				a.fail(w, r, err)
				return
			}
		}
		if err := a.mayWrite(r.Context(), who, file.To); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	for _, folder := range plan.EmptyFolders {
		if err := a.mayWrite(r.Context(), who, folder); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	// the pages that point at what moves are changed by whoever moves it: where they may not change one, it stays
	for _, rewrite := range plan.Rewrites {
		if err := a.mayWrite(r.Context(), who, rewrite.Path); errors.Is(err, authz.ErrForbidden) { // its people's
			plan.Blocked = append(plan.Blocked, rewrite.Path+": "+err.Error())
		}
	}
	// inside a workspace, the pages that point at what moves and the redirect it leaves must lie in it as well
	if inside := workspace.From(r.Context()); inside != nil && isMove {
		for _, rewrite := range plan.Rewrites {
			if !inside.Covers(a.sites(), rewrite.Path) {
				plan.Blocked = append(plan.Blocked, rewrite.Path)
			}
		}
		if plan.RedirectPath != "" && !inside.Covers(a.sites(), plan.RedirectPath) {
			plan.Blocked = append(plan.Blocked, plan.RedirectPath)
		}
	}
	// what would be visible to more people than now: a publisher is told, anybody else may not do it
	if err := a.relocationAccess(r.Context(), plan, who); err != nil {
		a.fail(w, r, err)
		return
	}
	// the parts with people of their own take them along (see partsMoving)
	var parts []partMove
	if isMove {
		if parts, err = a.partsMoving(r.Context(), who, plan.request.From, plan.request.To); err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
	}
	response := relocationResponse{
		Operation:  plan.Operation,
		DryRun:     body.DryRun,
		Folder:     plan.Folder,
		TotalFiles: plan.TotalFiles,
		Files:      plan.listedFiles(),
		Conflicts:  plan.Conflicts,
		Blocked:    plan.Blocked,
		Rewrites:   plan.Rewrites,
		Warnings:   plan.Warnings,
		Redirect:   plan.RedirectPath,
		Folders:    plan.EmptyFolders,
	}
	if body.DryRun {
		writeJSON(w, http.StatusOK, response)
		return
	}
	if len(plan.Conflicts) > 0 || len(plan.Blocked) > 0 {
		response.Error = "this cannot be done as requested; see conflicts and blocked pages"
		writeJSON(w, http.StatusConflict, response)
		return
	}
	var drafts []movingDraft
	if isMove {
		drafts = a.movingDrafts(r.Context(), plan.Files)
	}
	// the pages, files and folders take their settings of access along (see relocationAccess)
	if err := worker.carryOut(access.Carry(r.Context()), plan); err != nil {
		a.Log.ErrorContext(r.Context(),
			"relocation failed",
			"operation", plan.Operation,
			"from", request.From,
			"to", request.To,
			"err", err,
		)
		response.Error = err.Error()
		writeJSON(w, http.StatusInternalServerError, response)
		return
	}
	a.moveDrafts(r.Context(), drafts)
	if err := a.moveParts(r.Context(), parts); err != nil {
		a.Log.ErrorContext(r.Context(), "the people of the parts did not go along", "from", request.From,
			"to", request.To, "err", err)
		response.Error = err.Error()
		writeJSON(w, http.StatusInternalServerError, response)
		return
	}
	if isMove {
		a.moveTasks(r.Context(), who.User, plan.request.From, plan.request.To)
		a.movePreviewLinks(r.Context(), "", "", plan.request.From, plan.request.To)
		a.moveComments(r.Context(), reg, plan.Files)
	}
	a.Log.InfoContext(r.Context(),
		"relocated",
		"operation", plan.Operation,
		"from", request.From,
		"to", request.To,
		"files", plan.TotalFiles,
		"updated_pages", len(plan.Rewrites),
		"user", who.User,
	)
	response.Done = true
	writeJSON(w, http.StatusOK, response)
}

// moveComments takes the comments of the visitors below the pages that moved along to their new addresses, on the
// sites with comments: they are kept by the public address of their page (see visitor.Comments).
func (a *API) moveComments(ctx context.Context, reg *site.Registry, files []plannedFile) {
	if a.Visitors == nil {
		return
	}
	for _, file := range files {
		from, to := reg.ForResource(file.From), reg.ForResource(file.To)
		if file.Kind != "page" || from == nil || from != to || from.Comments == nil {
			continue
		}
		before, ok := from.PublicPath(file.From)
		after, moved := from.PublicPath(file.To)
		if !ok || !moved || before == after {
			continue
		}
		if err := a.Visitors.MoveComments(ctx, from, before, after); err != nil {
			a.Log.WarnContext(ctx, "the comments of a page that moved stay at its old address", "from", before,
				"to", after, "err", err)
		}
	}
}
