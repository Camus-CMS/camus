package admin

import (
	"context"
	"errors"
	"slices"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/workspace"
)

// The managers of a workspace (see workspace.Workspace.Managed): members who decide who else works in it (its members,
// its title and description; what it covers and who reviews it stays with the publishers), and who alone take its
// changes into the working tree. Where it has no reviewers, they publish it, also without the role publisher, and
// decide about what its members submit, unless an approval is required everywhere. A member discards only the changes
// they alone wrote; whatever others wrote too, a manager discards.

// errNotManager: something only a manager of the workspace (or a publisher) does, by somebody who is none.
var errNotManager = errors.New("only a manager of the workspace does this")

// errDiscardOthers: a member who discards changes somebody else wrote too.
var errDiscardOthers = errors.New(
	"somebody else wrote some of these changes too: a manager of the workspace discards them",
)

// managerPublishes says whether who publishes from the workspace space as one of its managers: it has no reviewers,
// and no approval is required everywhere.
func (a *API) managerPublishes(space *workspace.Workspace, who *authz.Principal) bool {
	return space != nil && !space.Reviewed() && !a.Approval.Required && space.Manager(who)
}

// mayPublish says whether who publishes something of what the request works in: a publisher, a manager of a site with
// people of its own (what they publish, see narrow), or a manager of its workspace where it has no reviewers (the
// approval, where one is required, comes on top, see approvalRequired).
func (a *API) mayPublish(ctx context.Context, who *authz.Principal) bool {
	space := workspace.From(ctx)
	return a.sites().PublishesAny(who) || space != nil && !space.Reviewed() && space.Manager(who)
}

// managedUpdate returns the definition next of the workspace current as who may change it: who publishes its site
// (publisher) all of it, a manager only who works in it, its title and description (errNotManager for anybody else).
func managedUpdate(
	current, next *workspace.Workspace, who *authz.Principal, publisher bool,
) (*workspace.Workspace, error) {
	switch {
	case publisher:
		return next, nil
	case !current.Manager(who):
		return nil, errNotManager
	}
	kept := *current
	kept.Title, kept.Description = next.Title, next.Description
	kept.Users, kept.Groups, kept.Roles = next.Users, next.Groups, next.Roles
	return &kept, nil
}

// takeRule says whether who may take changes of the workspace space into the working tree (nil), and whether only those
// they wrote none of (notOwn, a reviewer: nobody else would look at them before they go live). A manager takes any,
// where it has no reviewers or the working tree itself requires an approval; where it has reviewers, else only one of
// them; where it has managers, only one of them or a publisher; else every member.
func (a *API) takeRule(space *workspace.Workspace, who *authz.Principal) (notOwn bool, err error) {
	switch {
	case space.Manager(who) && (!space.Reviewed() || a.Approval.Required):
		return false, nil
	case space.Reviewed() && !space.Reviewer(who):
		return false, errNotReviewer
	case space.Reviewed():
		return true, nil
	case space.Managed() && !a.publishesWorkspace(space, who):
		return false, errNotManager
	}
	return false, nil
}

// mayTake refuses to take changes of the workspace space (those in paths; none: all of them) into the working tree
// unless who may (see takeRule).
func (a *API) mayTake(ctx context.Context, space *workspace.Workspace, paths []string, who *authz.Principal) error {
	notOwn, err := a.takeRule(space, who)
	if err != nil || !notOwn {
		return err
	}
	authors, _, err := a.Workspaces.Authors(ctx, space.Name, paths)
	if err != nil {
		return err
	}
	if slices.Contains(authors, who.User) {
		return errTakeOwnChanges
	}
	return nil
}

// discardsAny says whether who discards changes of the workspace space whoever wrote them: anybody where it has no
// managers, else a manager or who publishes its site.
func (a *API) discardsAny(space *workspace.Workspace, who *authz.Principal) bool {
	return !space.Managed() || space.Manager(who) || a.publishesWorkspace(space, who)
}

// wroteAlone says whether who alone wrote a change, as its journal tells completely.
func wroteAlone(authorship workspace.Authorship, who *authz.Principal) bool {
	return authorship.Complete && slices.Equal(authorship.Users, []string{who.User})
}

// mayDiscard refuses to discard changes of the workspace space (those in paths; none: all of them) unless who may: a
// member of a workspace with managers only those they alone wrote (see discardsAny).
func (a *API) mayDiscard(ctx context.Context, space *workspace.Workspace, paths []string, who *authz.Principal) error {
	if a.discardsAny(space, who) {
		return nil
	}
	byPath, err := a.Workspaces.ChangeAuthors(ctx, space.Name, paths)
	if err != nil {
		return err
	}
	for _, authorship := range byPath {
		if !wroteAlone(authorship, who) {
			return errDiscardOthers
		}
	}
	return nil
}

// managesAny says whether who manages some workspace.
func (a *API) managesAny(ctx context.Context, who *authz.Principal) (bool, error) {
	if a.Workspaces == nil {
		return false, nil
	}
	spaces, err := a.Workspaces.List(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(spaces, func(space *workspace.Workspace) bool { return space.Manager(who) }), nil
}
