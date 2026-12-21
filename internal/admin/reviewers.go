package admin

import (
	"context"
	"errors"
	"slices"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/workspace"
)

// The reviewers of a workspace (see workspace.Workspace.Reviewed): what it changes goes live only through an approval,
// even where none is required otherwise, and one of its reviewers decides about it in place of the publishers, under
// the same rule (not who submitted it, not who wrote any of it). Its changes leave it for the working tree only
// through a reviewer too, and none that the reviewer wrote: there, nobody would look at them before they go live.

// errNotReviewer: a decision about the changes of a workspace with reviewers by somebody who is none of them.
var errNotReviewer = errors.New("only a reviewer of the workspace decides about its changes")

// errNeedsPublisher: a decision about a request whose workspace has no reviewers by somebody without the role
// publisher.
var errNeedsPublisher = errors.New("you need the role publisher for this")

// errTakeOwnChanges: a reviewer who takes changes they wrote into the working tree.
var errTakeOwnChanges = errors.New(
	"you wrote some of these changes: another reviewer of the workspace takes them into the working tree",
)

// reviewedWorkspace returns the workspace the request works in, if it has reviewers.
func reviewedWorkspace(ctx context.Context) *workspace.Workspace {
	if view := workspace.ViewFrom(ctx); view != nil && view.Workspace().Reviewed() {
		return view.Workspace()
	}
	return nil
}

// approvalRequired says whether what the request publishes goes live only through an approval: everywhere where one is
// required, and from a workspace with reviewers.
func (a *API) approvalRequired(ctx context.Context) bool {
	return a.Approval.Required || reviewedWorkspace(ctx) != nil
}

// activationNeedsApproval says whether making the release id live by hand is only for one that was live before: where
// an approval is required, and for a release from a workspace with reviewers.
func (a *API) activationNeedsApproval(ctx context.Context, id string) (bool, error) {
	if a.Approval.Required || a.Workspaces == nil {
		return a.Approval.Required, nil
	}
	release, err := a.Publisher.Store.GetRelease(ctx, id)
	if err != nil {
		return false, err
	}
	space, err := a.reviewersOf(ctx, release.Workspace)
	return space != nil, err
}

// approvalStatus tells the UI whether what who publishes where they work needs an approval (required; reviewed: because
// the workspace has reviewers), whether they may publish there (publish: a publisher, or a manager of the workspace,
// see mayPublish) and whether in an emergency.
func (a *API) approvalStatus(ctx context.Context, who *authz.Principal) map[string]bool {
	var space *workspace.Workspace
	if a.Workspaces != nil {
		if entered, err := a.Workspaces.Entered(ctx, who); err == nil {
			space = entered
		}
	}
	reviewed := space != nil && space.Reviewed()
	required := a.Approval.Required || reviewed
	return map[string]bool{
		"required": required, "reviewed": reviewed, "emergency": a.mayPublishInEmergency(required, who),
		"publish": a.sites().PublishesAny(who) || space != nil && !reviewed && space.Manager(who),
	}
}

// workspaceNamed returns the workspace a release or request from the workspace name comes from (nil: the working tree,
// or the workspace is gone).
func (a *API) workspaceNamed(ctx context.Context, name string) (*workspace.Workspace, error) {
	if name == "" || a.Workspaces == nil {
		return nil, nil
	}
	space, err := a.Workspaces.Get(ctx, name)
	if errors.Is(err, workspace.ErrNotFound) {
		return nil, nil
	}
	return space, err
}

// reviewersOf returns the workspace whose reviewers decide about what a release or request from the workspace name
// makes live, if it has reviewers (nil: the publishers decide, as they do once the workspace is gone).
func (a *API) reviewersOf(ctx context.Context, name string) (*workspace.Workspace, error) {
	space, err := a.workspaceNamed(ctx, name)
	if err != nil || space == nil || !space.Reviewed() {
		return nil, err
	}
	return space, nil
}

// mayJudge says whether who may decide about request (approve, reject or confirm it, or change the time of an
// approved one) for their part: one of the reviewers of the workspace it comes from, where that has any, else a
// publisher, or a manager of that workspace where they publish it (see managerPublishes); never somebody who does not
// see all of it (see seesAllOf). Whether they submitted it or wrote any of it, publish.ApprovalRequest.MayDecide tells.
func (a *API) mayJudge(ctx context.Context, request publish.ApprovalRequest, who *authz.Principal) error {
	switch {
	case !a.seesRequest(who, request):
		return errUnknownRequest
	case !a.seesAllOf(who, request):
		return errUnseenChanges
	}
	space, err := a.workspaceNamed(ctx, request.Workspace)
	switch {
	case err != nil:
		return err
	case space != nil && space.Reviewed() && !space.Reviewer(who):
		return errNotReviewer
	case space != nil && space.Reviewed(), a.publishesRequest(who, request), a.managerPublishes(space, who):
		return nil
	}
	return errNeedsPublisher
}

// anyReviewed says whether some workspace has reviewers.
func (a *API) anyReviewed(ctx context.Context) (bool, error) {
	if a.Workspaces == nil {
		return false, nil
	}
	spaces, err := a.Workspaces.List(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(spaces, (*workspace.Workspace).Reviewed), nil
}

// judged says what who may do about the request id for their part, and refuses unless they may decide about it (see
// judge).
func (a *API) judged(ctx context.Context, id string, who *authz.Principal) (judging, error) {
	request, err := a.Publisher.Request(ctx, id)
	if err != nil {
		return judging{}, err
	}
	judged, err := a.judge(ctx, *request, who)
	if err != nil {
		return judging{}, err
	}
	return judged, judged.Err
}
