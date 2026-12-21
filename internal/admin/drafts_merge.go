package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/yamlmerge"
)

// Merging a draft with what somebody saved since it began (see merge.go): instead of replacing that save, saving the
// draft can merge the two from the page as the draft began (draft.Draft.Origin), field by field, a text of more than
// one line line by line, and the merge becomes the page. The draft holds our version: its formatting is kept where it
// can be.

var (
	// errNotSavedMeanwhile: nobody saved the page since the draft began, so there is nothing to merge.
	errNotSavedMeanwhile = errors.New("the page was not saved since your draft began: save the draft")
	// errDraftStale: the draft or the page changed since the merge was proposed.
	errDraftStale = errors.New("your draft or the page changed since the merge was proposed")
	// errNoDraft: the user has no draft of the page.
	errNoDraft = fmt.Errorf("%w: there is no draft of this page", resource.ErrNotFound)
)

// draftMerge is the merge of a user's draft of a page with the page as it is saved now.
type draftMerge struct {
	draft  *draft.Draft
	page   []byte // the page as it is saved now
	state  string // names the draft and the page as they were merged
	result yamlmerge.Result
}

// mergeDraftOf merges the user's draft of a page with what was saved since it began, by the choices.
func (a *API) mergeDraftOf(
	ctx context.Context, who *authz.Principal, resourcePath string, choices map[string]yamlmerge.Choice,
) (*draftMerge, error) {
	if err := a.mayWrite(ctx, who, resourcePath); err != nil {
		return nil, err
	}
	own, err := a.Drafts.Get(ctx, who.User, resourcePath)
	if err != nil {
		return nil, err
	}
	if own == nil {
		return nil, errNoDraft
	}
	cur, err := resource.StatOf(ctx, a.Guarded, resourcePath)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, errNotMergeable // the page is gone: saving the draft makes it again
	}
	if err != nil {
		return nil, err
	}
	if cur.Version == own.Base {
		return nil, errNotSavedMeanwhile
	}
	loaded, err := a.Guarded.Get(ctx, resourcePath)
	if err != nil {
		return nil, err
	}
	var origin []byte
	if own.Origin != "" {
		origin = []byte(own.Origin)
	}
	result, err := mergeVersions(origin, []byte(own.Data), loaded.Data, choices)
	if err != nil {
		return nil, err
	}
	return &draftMerge{draft: own, page: loaded.Data, state: cur.Version + ":" + own.Version(), result: result}, nil
}

// draftMergeProposal shows how the user's draft of a page (?path=) merges with what was saved since it began: what
// is taken from the saved version, the texts put together line by line, and the fields both changed (see merge.go).
func (a *API) draftMergeProposal(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	resourcePath, ok := a.draftPage(w, who, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	merge, err := a.mergeDraftOf(r.Context(), who, resourcePath, nil)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	proposal := proposalOf(merge.result)
	proposal["path"], proposal["state"], proposal["base_known"] = resourcePath, merge.state, merge.draft.Origin != ""
	writeJSON(w, http.StatusOK, proposal)
}

// mergeDraft saves the merge of the user's draft of a page with what was saved since it began into the page, and
// drops the draft ({"path", "state" of the proposal, "choices"} as for a workspace, see workspace_merge.go). It
// answers as saving the draft does.
func (a *API) mergeDraft(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	in, resourcePath, ok := a.draftCall(w, r, who)
	if !ok {
		return
	}
	ctx := r.Context()
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	merge, err := a.mergeDraftOf(ctx, who, resourcePath, in.Choices)
	if err == nil && merge.state != in.State {
		err = errDraftStale
	}
	if err == nil {
		err = decided(merge.result, in.Choices)
	}
	var text []byte
	if err == nil {
		text, err = mergedText([]byte(merge.draft.Data), merge.result)
	}
	if err == nil {
		if _, parseErr := model.Parse(resourcePath, text); parseErr != nil {
			err = fmt.Errorf("%w: %w", linkcheck.ErrInvalidModel, parseErr)
		}
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	changed := string(text) != string(merge.page)
	if changed {
		if err := a.Guarded.Put(ctx, resourcePath, text); err != nil {
			a.fail(w, r, err)
			return
		}
		// where the merge kept our version of a field they changed too, whoever saved theirs is told
		a.tellOverwritten(ctx, who.User, overwrite{
			path: resourcePath, origin: []byte(merge.draft.Origin), before: merge.page, after: text, merged: true,
		})
	}
	if err := a.endDraft(ctx, who.User, resourcePath); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(ctx, "draft merged and saved", "path", resourcePath, "conflicts", len(merge.result.Conflicts),
		"taken", len(merge.result.Taken), "combined", len(merge.result.Combined), "user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{
		"path":         resourcePath,
		"version":      a.versionOf(ctx, resourcePath),
		"url":          publicURL(a.sites().ForResource(resourcePath), resourcePath),
		"changed":      changed,
		"yaml":         string(text),
		"has_comments": hasComments(string(text)),
	})
}
