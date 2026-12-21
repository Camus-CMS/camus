package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/workspace"
	"github.com/camus-cms/camus/internal/yamlmerge"
)

// The drafts of a page (see package draft), made by editing it in the page and in the form. PATCH /models, PUT /models
// and POST /elements change the user's draft of a page instead of the page when the request says "draft": true (the
// first such change begins the draft, and a change that brings it back to the page ends it); two endpoints end a draft:
//
//	POST /_camus/api/drafts/save     {"path", "version", "force"}  the draft becomes the page
//	POST /_camus/api/drafts/discard  {"path"}                      the draft is thrown away
//	GET  /_camus/api/drafts/merge    ?path=                        how the draft merges with what was saved since it
//	                                                               began (see drafts_merge.go)
//	POST /_camus/api/drafts/merge    {"path", "state", "choices"}  the merge becomes the page
//
// Every change of a draft is a step that can be undone and done again (see draft.Steps), until the draft is saved or
// thrown away:
//
//	POST /_camus/api/drafts/undo     {"path", "version"}           the last change is undone
//	POST /_camus/api/drafts/redo     {"path", "version"}           the change undone last is done again
//
// GET /models/{path}?draft=1 returns the draft instead of the page, when there is one, and GET /_camus/api/drafts lists
// the user's drafts. Deleting a page drops every user's draft of it; moving it takes the drafts along.

var errNoDrafts = errors.New("drafts are not available")

func (a *API) registerDrafts(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/drafts", a.need(RoleEditor, a.listDrafts))
	mux.HandleFunc("POST /_camus/api/drafts/save", a.need(RoleEditor, a.saveDraft))
	mux.HandleFunc("POST /_camus/api/drafts/discard", a.need(RoleEditor, a.discardDraft))
	mux.HandleFunc("GET /_camus/api/drafts/merge", a.need(RoleEditor, a.draftMergeProposal))
	mux.HandleFunc("POST /_camus/api/drafts/merge", a.need(RoleEditor, a.mergeDraft))
	mux.HandleFunc("POST /_camus/api/drafts/undo", a.need(RoleEditor, func(w http.ResponseWriter, r *http.Request,
		who *authz.Principal,
	) {
		a.stepDraft(w, r, who, true)
	}))
	mux.HandleFunc("POST /_camus/api/drafts/redo", a.need(RoleEditor, func(w http.ResponseWriter, r *http.Request,
		who *authz.Principal,
	) {
		a.stepDraft(w, r, who, false)
	}))
}

// editTarget is what an editing request changes: the page, or the user's draft of it.
type editTarget struct {
	text    string       // its content now
	version string       // the version the editor must have seen
	draft   *draft.Draft // nil: the page itself
	fresh   bool         // the draft begins with this change (it is a copy of the page so far)
	// undoing: the change undoes a step or does it again (see stepDraft), and is no step of its own
	undoing bool
}

// openTarget loads what an editing request changes. With useDraft that is the user's draft of the page, begun from the
// page when there is none yet. The caller holds modelMu.
func (a *API) openTarget(
	ctx context.Context,
	who *authz.Principal,
	resourcePath string,
	useDraft bool,
) (*editTarget, error) {
	if useDraft {
		if a.Drafts == nil || who.User == "" {
			return nil, errNoDrafts
		}
		d, err := a.Drafts.Get(ctx, who.User, resourcePath)
		if err != nil {
			return nil, err
		}
		if d != nil {
			return &editTarget{text: d.Data, version: d.Version(), draft: d}, nil
		}
	}
	cur, err := resource.StatOf(ctx, a.Guarded, resourcePath)
	if err != nil {
		return nil, err
	}
	loaded, err := a.Guarded.Get(ctx, resourcePath)
	if err != nil {
		return nil, err
	}
	t := &editTarget{text: string(loaded.Data), version: cur.Version}
	if useDraft {
		t.draft = &draft.Draft{User: who.User, Path: resourcePath, Base: cur.Version, Origin: t.text}
		t.fresh = true
	}
	return t, nil
}

// conflictWith answers an editing request whose version is not the one of its target: somebody saved the page, or (for
// a draft that already exists) another window of the same user changed the draft. With the text as it is now, and who
// saved it.
func (a *API) conflictWith(ctx context.Context, w http.ResponseWriter, resourcePath string, target *editTarget) {
	if target.draft != nil && !target.fresh {
		writeJSON(
			w,
			http.StatusConflict,
			map[string]any{
				"error":    "your draft of the page was changed in another window",
				"conflict": "draft",
				"version":  target.version,
				"yaml":     target.text,
			},
		)
		return
	}
	writeJSON(
		w,
		http.StatusConflict,
		map[string]any{
			"error":    "the page was changed by someone else in the meantime",
			"conflict": "changed",
			"version":  target.version,
			"yaml":     target.text,
			"by":       a.lastChange(ctx, resourcePath, []byte(target.text)),
		},
	)
}

// store writes the changed text where it belongs. It returns the new version and whether the user keeps a draft of the
// page now: a draft that has come back to the page as it is saved (its changes undone) is dropped, since saving it
// would change nothing. For a change from the form (byMeaning), which cannot write comments or choose a layout, a draft
// that says what the page says counts as that.
func (a *API) store(
	ctx context.Context,
	resourcePath string,
	target *editTarget,
	text string,
	byMeaning bool,
) (string, bool, error) {
	if target.draft == nil {
		if err := a.Guarded.Put(ctx, resourcePath, []byte(text)); err != nil {
			return "", false, err
		}
		return a.versionOf(ctx, resourcePath), false, nil
	}
	// A draft stays a page: what cannot be read would neither render nor save later.
	if _, err := model.Parse(resourcePath, []byte(text)); err != nil {
		return "", false, fmt.Errorf("%w: %w", linkcheck.ErrInvalidModel, err)
	}
	// every change of a draft is a step, which can be undone (see stepDraft)
	if !target.undoing && text != target.text {
		if err := a.Drafts.Record(ctx, target.draft.User, resourcePath, target.text); err != nil {
			return "", false, err
		}
	}
	// a draft that equals the page is no draft: it goes
	page, err := a.Guarded.Get(ctx, resourcePath)
	if err == nil && (string(page.Data) == text || byMeaning && sameMeaning(string(page.Data), text)) {
		if err := a.Drafts.Delete(ctx, target.draft.User, resourcePath); err != nil {
			return "", false, err
		}
		return a.versionOf(ctx, resourcePath), false, nil
	}
	target.draft.Data = text
	if err := a.Drafts.Put(ctx, target.draft); err != nil {
		return "", false, err
	}
	return target.draft.Version(), true, nil
}

// versionOf returns the version of a saved page ("" when the storage cannot say).
func (a *API) versionOf(ctx context.Context, resourcePath string) string {
	if s, err := resource.StatOf(ctx, a.Guarded, resourcePath); err == nil {
		return s.Version
	}
	return ""
}

type draftRequest struct {
	Path string `json:"path"`
	// save: the version of the draft the editor saw (another window may have changed it)
	Version string `json:"version"`
	Force   bool   `json:"force"` // save: even though the page was saved since the draft began
	// merge: the state of the proposal, and the choices (see drafts_merge.go)
	State   string                      `json:"state"`
	Choices map[string]yamlmerge.Choice `json:"choices"`
}

// draftCall reads the request of a draft endpoint and the page it names.
func (a *API) draftCall(w http.ResponseWriter, r *http.Request, who *authz.Principal) (draftRequest, string, bool) {
	var in draftRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return in, "", false
	}
	resourcePath, ok := a.draftPage(w, who, in.Path)
	return in, resourcePath, ok
}

// draftPage checks the page a draft endpoint names: a page inside a site, of a user who can have drafts.
func (a *API) draftPage(w http.ResponseWriter, who *authz.Principal, p string) (string, bool) {
	resourcePath, err := resource.Clean(p)
	if err != nil || !model.IsModelFile(resourcePath) || a.sites().ForResource(resourcePath) == nil {
		writeErr(w, http.StatusBadRequest, errors.New("path must be a .yaml page inside a site"))
		return "", false
	}
	if a.Drafts == nil || who.User == "" {
		writeErr(w, http.StatusNotImplemented, errNoDrafts)
		return "", false
	}
	return resourcePath, true
}

// saveDraft makes the user's draft of a page the page. When the page was saved since the draft began, the draft would
// replace that save: the answer is then 409 ("conflict": "changed", or "gone" when the page was deleted), and "force"
// saves it nevertheless.
func (a *API) saveDraft(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	in, resourcePath, ok := a.draftCall(w, r, who)
	if !ok {
		return
	}
	if err := a.mayWrite(r.Context(), who, resourcePath); err != nil {
		a.fail(w, r, err)
		return
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	draft, err := a.Drafts.Get(r.Context(), who.User, resourcePath)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if draft == nil {
		writeErr(w, http.StatusNotFound, errors.New("there is no draft of this page"))
		return
	}
	if in.Version != "" && in.Version != draft.Version() {
		writeJSON(
			w,
			http.StatusConflict,
			map[string]any{
				"error":    "your draft of the page was changed in another window",
				"conflict": "draft",
				"version":  draft.Version(),
			},
		)
		return
	}
	var current []byte
	cur, err := resource.StatOf(r.Context(), a.Guarded, resourcePath)
	switch {
	case errors.Is(err, resource.ErrNotFound):
		if !in.Force {
			writeJSON(
				w,
				http.StatusConflict,
				map[string]any{
					"error":    "the page was deleted since your draft began",
					"conflict": "gone",
					"by":       a.lastChange(r.Context(), resourcePath, nil),
				},
			)
			return
		}
	case err != nil:
		a.fail(w, r, err)
		return
	default:
		loaded, err := a.Guarded.Get(r.Context(), resourcePath)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		current = loaded.Data
		if cur.Version != draft.Base && !in.Force {
			// what the page was when the draft began, what it is now, and who saved it: what the other person changed
			writeJSON(
				w,
				http.StatusConflict,
				map[string]any{
					"error":    "the page was saved since your draft began",
					"conflict": "changed",
					"version":  cur.Version,
					"origin":   draft.Origin,
					"yaml":     string(current),
					"by":       a.lastChange(r.Context(), resourcePath, current),
				},
			)
			return
		}
	}
	changed := current == nil || string(current) != draft.Data
	if changed {
		if err := a.Guarded.Put(r.Context(), resourcePath, []byte(draft.Data)); err != nil {
			a.fail(w, r, err)
			return
		}
		// the draft began from another page than it replaced: who saved that is told what of it is lost
		a.tellOverwritten(r.Context(), who.User, overwrite{
			path: resourcePath, origin: []byte(draft.Origin), before: current, after: []byte(draft.Data),
		})
	}
	if err := a.endDraft(r.Context(), who.User, resourcePath); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "draft saved", "path", resourcePath, "changed", changed, "forced", in.Force,
		"user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{
		"path":         resourcePath,
		"version":      a.versionOf(r.Context(), resourcePath),
		"url":          publicURL(a.sites().ForResource(resourcePath), resourcePath),
		"changed":      changed,
		"yaml":         draft.Data,
		"has_comments": hasComments(draft.Data),
	})
}

// draftInfo describes one of the user's drafts for the list of them and the status in the content list.
type draftInfo struct {
	Path    string    `json:"path"`
	Site    string    `json:"site"`
	Title   string    `json:"title"`
	Type    string    `json:"type"`
	URL     string    `json:"url,omitempty"` // the public address of the page, "" for one that has none
	Updated time.Time `json:"updated"`       // the last change of the draft
	Version string    `json:"version"`
	// the page was saved since the draft began: saving the draft would replace that
	Stale bool `json:"stale,omitempty"`
	Gone  bool `json:"gone,omitempty"` // the page does not exist any more (saving the draft creates it again)
}

// listDrafts returns the drafts of the signed-in user, the one changed last first.
func (a *API) listDrafts(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	out := []draftInfo{}
	if a.Drafts == nil || who.User == "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	space := workspace.NameFrom(r.Context())
	drafts, err := a.Drafts.List(r.Context(), func(d *draft.Draft) bool {
		return d.User == who.User && d.Workspace == space
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for _, draft := range drafts {
		contentSite := a.sites().ForResource(draft.Path)
		// a site that left the site store, or that who no longer sees, or a hidden part of it: nothing could open or
		// save it
		if contentSite == nil || !contentSite.Admits(who) || !contentSite.Sees(who, draft.Path) {
			continue
		}
		info := draftInfo{
			Path:    draft.Path,
			Site:    contentSite.Name,
			Updated: draft.Updated,
			Version: draft.Version(),
			URL:     publicURL(contentSite, draft.Path),
		}
		if pageModel, err := model.Parse(draft.Path, []byte(draft.Data)); err == nil {
			info.Title, info.Type = pageModel.Title, pageModel.Type
		}
		cur, err := resource.StatOf(r.Context(), a.Guarded, draft.Path)
		switch {
		case errors.Is(err, resource.ErrNotFound):
			info.Gone, info.URL = true, ""
		case err != nil:
			a.fail(w, r, err)
			return
		default:
			info.Stale = cur.Version != draft.Base
		}
		out = append(out, info)
	}
	writeJSON(w, http.StatusOK, out)
}

// dropDrafts throws away every user's drafts of pages that were deleted (in the working tree, or in the workspace the
// request works in): nobody could open them any more, and a page created later at the same address would show
// somebody's old draft. A failure is only logged; the pages are gone either way.
func (a *API) dropDrafts(ctx context.Context, deleted ...string) {
	if a.Drafts == nil || len(deleted) == 0 {
		return
	}
	gone := map[string]bool{}
	for _, p := range deleted {
		gone[p] = true
	}
	space := workspace.NameFrom(ctx)
	n, err := a.Drafts.Prune(ctx, func(d *draft.Draft) bool { return d.Workspace != space || !gone[d.Path] })
	if err != nil {
		a.Log.ErrorContext(ctx, "dropping the drafts of deleted pages failed", "err", err)
	} else if n > 0 {
		a.Log.InfoContext(ctx, "drafts of deleted pages dropped", "count", n)
	}
}

// movingDrafts finds every user's drafts of the pages a move takes elsewhere, before it does so, and remembers whether
// each one stands on the page as it is (then it still does once the page has moved unchanged).
func (a *API) movingDrafts(ctx context.Context, files []plannedFile) []movingDraft {
	if a.Drafts == nil {
		return nil
	}
	moving := map[string]plannedFile{}
	for _, f := range files {
		if model.IsModelFile(f.From) {
			moving[f.From] = f
		}
	}
	space := workspace.NameFrom(ctx)
	drafts, err := a.Drafts.List(ctx, func(d *draft.Draft) bool {
		_, ok := moving[d.Path]
		return ok && d.Workspace == space
	})
	if err != nil {
		a.Log.ErrorContext(ctx, "finding the drafts of moved pages failed", "err", err)
		return nil
	}
	out := make([]movingDraft, 0, len(drafts))
	for _, d := range drafts {
		current := false
		if s, err := resource.StatOf(ctx, a.Guarded, d.Path); err == nil {
			current = s.Version == d.Base
		}
		out = append(out, movingDraft{draft: d, file: moving[d.Path], current: current})
	}
	return out
}

type movingDraft struct {
	draft   *draft.Draft
	file    plannedFile
	current bool // the draft stood on the page as it was saved
}

// moveDrafts takes the drafts found by movingDrafts to the new places of their pages. A draft that stood on its page
// still does when the move left the page as it was; when the move changed it (references in it were rewritten), saving
// the draft asks first, as after any other change of the page.
func (a *API) moveDrafts(ctx context.Context, drafts []movingDraft) {
	for _, moving := range drafts {
		base := moving.draft.Base
		if moving.current {
			if loaded, err := a.Guarded.Get(ctx, moving.file.To); err == nil &&
				bytes.Equal(loaded.Data, moving.file.original) {
				base = a.versionOf(ctx, moving.file.To)
			}
		}
		if err := a.Drafts.Move(ctx, moving.draft, moving.file.To, base); err != nil {
			a.Log.ErrorContext(ctx,
				"moving a draft along with its page failed",
				"from", moving.file.From,
				"to", moving.file.To,
				"user", moving.draft.User,
				"err", err,
			)
		}
	}
}

// discardDraft throws the user's draft of a page away; the page stays as it is.
func (a *API) discardDraft(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	_, resourcePath, ok := a.draftCall(w, r, who)
	if !ok {
		return
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	draft, err := a.Drafts.Get(r.Context(), who.User, resourcePath)
	if err == nil {
		err = a.endDraft(r.Context(), who.User, resourcePath)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if draft != nil {
		a.Log.InfoContext(r.Context(), "draft discarded", "path", resourcePath, "user", who.User)
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": resourcePath, "discarded": draft != nil})
}

// endDraft removes the user's draft of a page with its steps: it was saved or thrown away.
func (a *API) endDraft(ctx context.Context, user, resourcePath string) error {
	if err := a.Drafts.Delete(ctx, user, resourcePath); err != nil {
		return err
	}
	return a.Drafts.DropSteps(ctx, user, resourcePath)
}

// stepDraft undoes the last change of the user's draft of a page (back), or does the change undone last again: the
// draft gets the text it had before that change (after it), which ends the draft where that is the page as it is
// saved, and begins it again where it was ended so. The answer is that of a change of the draft ("version", "draft"),
// with the steps there are to undo and to do again now ("undo", "redo"); 409 when there is none ("nothing": true) or
// when the draft was changed in another window since the editor saw it ("version" is the one it saw: the draft's, or
// the page's while there is no draft).
func (a *API) stepDraft(w http.ResponseWriter, r *http.Request, who *authz.Principal, back bool) {
	in, resourcePath, ok := a.draftCall(w, r, who)
	if !ok {
		return
	}
	ctx := r.Context()
	if err := a.mayWrite(ctx, who, resourcePath); err != nil {
		a.fail(w, r, err)
		return
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	steps, err := a.Drafts.StepsOf(ctx, who.User, resourcePath)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	from, to := &steps.Undo, &steps.Redo
	if !back {
		from, to = to, from
	}
	if len(*from) == 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "there is nothing to undo or to do again", "nothing": true,
		})
		return
	}
	target, err := a.openTarget(ctx, who, resourcePath, true)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if in.Version != "" && in.Version != target.version {
		a.conflictWith(ctx, w, resourcePath, target)
		return
	}
	text := (*from)[len(*from)-1]
	*from, *to = (*from)[:len(*from)-1], append(*to, target.text)
	target.undoing = true
	version, drafted, err := a.store(ctx, resourcePath, target, text, false)
	if err == nil {
		err = a.Drafts.PutSteps(ctx, steps)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(ctx, "draft step", "path", resourcePath, "undo", back, "user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{
		"path": resourcePath, "version": version, "draft": drafted, "undo": len(steps.Undo), "redo": len(steps.Redo),
	})
}

// sameMeaning says whether two YAML texts hold the same values in the same order, whatever their comments and layout.
func sameMeaning(a, b string) bool {
	va, err := parseOrdered(a)
	if err != nil {
		return false
	}
	vb, err := parseOrdered(b)
	return err == nil && reflect.DeepEqual(va, vb)
}
