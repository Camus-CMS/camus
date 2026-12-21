package admin

import (
	"errors"
	"net/http"
	"slices"

	"github.com/camus-cms/camus/internal/authz"
)

// Who decides without writing. The editorial server is for the editors: every route asks a role, most of them the role
// editor. Whoever decides about the requests of the four-eyes approval needs less: the approvals, what a request
// changes and how the website looks with it, and the decision itself. Whoever publishes something, and whoever has a
// role or group the rules of the approvals name (see ApprovalRules.Roles), get that without the role editor (see
// Decides, needDecider): they look at the releases and decide about requests, and change nothing else. The reviewers of
// a workspace have the role editor anyway (see workspace.People.Include).

// roleDecider stands for a role in need and needTree: the role editor, or deciding about requests (see Decides).
const roleDecider = "editor or decider"

// roleModerates stands for a role in need: the role editor, or the role moderator (see comments_api.go).
const roleModerates = "editor or moderator"

// roleSites stands for a role in need: the role editor, deciding about requests or the role moderator, who all see the
// sites (see sitesList).
const roleSites = "editor, decider or moderator"

// Decides says whether who may decide about requests of the four-eyes approval also without the role editor: they
// publish something (see site.Registry.PublishesAny), or have a role or group the rules of the approvals name. Which
// requests they decide about, and how, mayJudge and judge say.
func (a *API) Decides(who *authz.Principal) bool {
	switch {
	case who == nil || who.MustChangePassword:
		return false
	case a.sites().PublishesAny(who):
		return true
	case a.Approval.Rules == nil:
		return false
	}
	return slices.ContainsFunc(a.Approval.Rules.Roles(), func(role string) bool {
		return slices.Contains(who.Roles, role) || slices.Contains(who.Groups, role)
	})
}

// needDecider serves a request of an editor, or of whoever decides about requests (see Decides), as need does.
func (a *API) needDecider(next handler) http.HandlerFunc { return a.need(roleDecider, next) }

// needDeciderTree serves a request of an editor, or of whoever decides about requests (see Decides), as needTree does.
func (a *API) needDeciderTree(next handler) http.HandlerFunc { return a.needTree(roleDecider, next) }

// require returns who makes the request, and why they may not where they may not (see authz.Policy.Require): without
// role, or, for roleDecider, neither with the role editor nor deciding about requests (roleSignedIn asks no role); with
// an API token that only reads (see authz.Principal.ReadOnly), a request that writes.
func (a *API) require(r *http.Request, role string) (*authz.Principal, error) {
	who, err := a.requireRole(r, role)
	if err == nil && who.ReadOnly && !safeMethod(r.Method) {
		return who, authz.ErrReadOnly
	}
	return who, err
}

// requireRole is require without what a token that only reads may not.
func (a *API) requireRole(r *http.Request, role string) (*authz.Principal, error) {
	switch role {
	case roleDecider:
		who, err := a.Policy.Require(r, RoleEditor)
		if errors.Is(err, authz.ErrForbidden) && a.Decides(who) {
			return who, nil
		}
		return who, err
	case roleLanguages: // an editor, or whoever translates a language (see languagetexts_api.go)
		who, err := a.Policy.Require(r, RoleEditor)
		if errors.Is(err, authz.ErrForbidden) {
			if all, codes := translates(who); all || len(codes) > 0 {
				return who, nil
			}
		}
		return who, err
	case roleModerates, roleSites:
		who, err := a.Policy.Require(r, RoleEditor)
		if errors.Is(err, authz.ErrForbidden) && (who.Has(RoleModerator) || role == roleSites && a.Decides(who)) {
			return who, nil
		}
		return who, err
	case roleSignedIn: // whoever is signed in: no role is missing
		who, err := a.Policy.Require(r, RoleEditor)
		if errors.Is(err, authz.ErrForbidden) {
			return who, nil
		}
		return who, err
	}
	return a.Policy.Require(r, role)
}
