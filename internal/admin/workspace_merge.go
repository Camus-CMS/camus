package admin

import (
	"context"
	"errors"
	"net/http"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/workspace"
	"github.com/camus-cms/camus/internal/yamlmerge"
)

// Merging a conflict of a workspace (see workspace.Manager.Merge): a page, or the metadata of a file, whose version in
// the workspace and the live one both changed since the workspace first changed it is merged field by field (package
// yamlmerge), a text of more than one line line by line. With "with": "tree", the workspace's version is merged with
// the working tree's instead, where that changed it too, and the result goes into the working tree (see
// workspace.Manager.TakeMerged). See merge.go for the proposal and the choices.

// errMergeWith: a merge with something else than the live version or the working tree.
var errMergeWith = errors.New(`"with" must be "live" or "tree"`)

// withTree reads what a merge is with: the live version ("live" or nothing) or the working tree ("tree").
func withTree(with string) (bool, error) {
	switch with {
	case "", "live":
		return false, nil
	case "tree":
		return true, nil
	}
	return false, errMergeWith
}

// mergeOf reads the three sides of the conflict of a file, with the live version or the working tree, and merges them.
func (a *API) mergeOf(
	ctx context.Context, view *workspace.View, resourcePath string, tree bool, choices map[string]yamlmerge.Choice,
) (*workspace.Sides, yamlmerge.Result, error) {
	if !model.IsModelFile(resourcePath) && !model.IsMetaFile(resourcePath) {
		return nil, yamlmerge.Result{}, errNotMergeable
	}
	var (
		sides *workspace.Sides
		err   error
	)
	if tree {
		sides, err = a.Workspaces.TreeSides(ctx, view.Workspace().Name, resourcePath)
	} else {
		sides, err = view.Sides(ctx, resourcePath)
	}
	if err != nil {
		return nil, yamlmerge.Result{}, err
	}
	result, err := mergeVersions(sides.Base, sides.Ours, sides.Theirs, choices)
	return sides, result, err
}

// mergeProposal shows how the conflict of a file (?path=, &with=live or tree) merges: what is taken from the other
// version, the texts put together line by line, and the fields both changed, each with what was live before and the
// two versions now; a text both changed in different lines in its passages, those in conflict with the key of their
// choice.
func (a *API) mergeProposal(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	view, ok := a.enterable(w, r, who)
	if !ok {
		return
	}
	cleaned, err := resource.Clean(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	tree, err := withTree(r.URL.Query().Get("with"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := a.seesChangesOf(r.Context(), view, []string{cleaned}, who); err != nil {
		a.fail(w, r, err)
		return
	}
	sides, result, err := a.mergeOf(r.Context(), view, cleaned, tree, nil)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	proposal := proposalOf(result)
	proposal["path"], proposal["state"], proposal["base_known"] = cleaned, sides.State, sides.BaseKnown
	writeJSON(w, http.StatusOK, proposal)
}

// mergeWorkspace settles the conflict of a file with the merge of the two versions ({"path", "with", "state" of the
// proposal, "choices": {path: "ours" | "theirs"} for every field both changed, or {key: "ours" | "theirs" | "both"}
// for every passage in conflict of a text}): with the live version, the result goes into the workspace; with the
// working tree, into the working tree, and the change leaves the workspace.
func (a *API) mergeWorkspace(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	view, ok := a.enterable(w, r, who)
	if !ok {
		return
	}
	var in struct {
		Path    string                      `json:"path"`
		With    string                      `json:"with"`
		State   string                      `json:"state"`
		Choices map[string]yamlmerge.Choice `json:"choices"`
	}
	if !readBody(w, r, &in) {
		return
	}
	ctx := r.Context()
	cleaned, err := resource.Clean(in.Path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	tree, err := withTree(in.With)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	err = a.seesChangesOf(ctx, view, []string{cleaned}, who)
	if err == nil && tree { // the change leaves the workspace for the working tree: as taking it does
		err = a.mayTake(ctx, view.Workspace(), []string{cleaned}, who)
	}
	var (
		sides  *workspace.Sides
		result yamlmerge.Result
	)
	if err == nil {
		sides, result, err = a.mergeOf(ctx, view, cleaned, tree, in.Choices)
	}
	if err == nil && sides.State != in.State {
		err = workspace.ErrStale
	}
	if err == nil {
		err = decided(result, in.Choices)
	}
	var text []byte
	if err == nil {
		text, err = mergedText(sides.Ours, result)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	name := view.Workspace().Name
	settle, message := a.Workspaces.Merge, "workspace conflict merged"
	if tree {
		settle, message = a.Workspaces.TakeMerged, "workspace change merged into the working tree"
	}
	if err := settle(ctx, name, cleaned, text, sides.State); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(ctx, message, "workspace", name, "path", cleaned,
		"conflicts", len(result.Conflicts), "taken", len(result.Taken), "combined", len(result.Combined),
		"user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{
		"path": cleaned, "conflicts": len(result.Conflicts), "taken": len(result.Taken),
		"combined": len(result.Combined),
	})
}
