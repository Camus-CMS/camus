package admin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/publish"
)

// Rules for several approvals (see publish/requirements.go). A request needs one approval, by whoever may decide about
// it (see mayJudge). Rules (ApprovalRules, which a program of its own brings, see server.RegisterApprovalRules) can ask
// for more, by the files it changes: approvals by people with certain roles or groups, so many of each, and by when
// (see deadlines.go). Every approval still follows the four-eyes rule (not who submitted it, not who wrote any of it),
// and who approves must see all of it. The request goes live (or an emergency is confirmed) with the approval that
// gives the last one it needs.

// ApprovalRules say which approvals a request needs by the files it changes.
type ApprovalRules interface {
	// Requirements returns the approvals a request that changes files needs; nil: one, by whoever may decide about it
	// without rules.
	Requirements(files []ChangedFile) []Requirement
	// Roles returns the roles and groups any of the requirements may name: whoever has one of them decides about
	// requests, also without the role editor (see Decides).
	Roles() []string
}

// ChangedFile is a file a request changes: its path in the working tree, and the site it belongs to ("" for none).
type ChangedFile struct {
	Path string
	Site string
}

// Requirement is approvals a request needs: Count of them, by different people who each have one of Roles, a role or
// a group of theirs (an administrator only where they have one of them as well); without Roles, by whoever may decide
// about the request without rules (a publisher of what it changes, or a reviewer of its workspace, see mayJudge).
// Name names it, unique among the requirements of a request.
//
// Its deadlines count from when the request began: it was submitted, or made live in an emergency (see deadlines.go).
// Remind: so long after, who may give it hears again that the request waits for it; 0: never. Deadline: so long
// after, it is due; 0: it has none. Past it, the request is overdue for it: who may give it hears so, and so does
// whoever has one of Escalate, a role or a group.
type Requirement struct {
	Name     string
	Count    int
	Roles    []string
	Remind   time.Duration
	Deadline time.Duration
	Escalate []string
}

// due is when the requirement is due for the request; zero where it has no deadline.
func (r Requirement) due(request publish.ApprovalRequest) time.Time {
	if r.Deadline <= 0 {
		return time.Time{}
	}
	return request.At.Add(r.Deadline)
}

// DefaultRequirement names the approval a request needs, by the rules, for the files no rule names: one by whoever
// may decide about it without rules.
const DefaultRequirement = "default"

// errNoRequirement: a decision by somebody who meets none of the approvals a request needs.
var errNoRequirement = errors.New("none of the approvals this request needs is yours to give")

// judging is what who may do about a request for their part: the approvals it needs (Required, by the rules; nil:
// one), which of them who meets (Needs.As), and why they may not decide about it (Err, see mayJudge) where they meet
// none.
type judging struct {
	Required []Requirement
	Needs    publish.Needs
	Err      error
}

// requirementsOf returns the approvals the request needs by the rules; nil: one, by whoever may decide about it.
func (a *API) requirementsOf(ctx context.Context, request publish.ApprovalRequest) ([]Requirement, error) {
	if a.Approval.Rules == nil {
		return nil, nil
	}
	paths, err := a.Publisher.Changes(ctx, request.ID)
	if errors.Is(err, publish.ErrReleaseNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sites := a.sites()
	files := make([]ChangedFile, 0, len(paths))
	for _, changed := range paths {
		file := ChangedFile{Path: changed}
		if found := sites.ForResource(changed); found != nil {
			file.Site = found.Name
		}
		files = append(files, file)
	}
	required := a.Approval.Rules.Requirements(files)
	if err := checkRequirements(required); err != nil {
		return nil, fmt.Errorf("the rules of the approvals: %w", err)
	}
	return required, nil
}

// checkRequirements refuses requirements the rules should not give: without a name or a count, or two of a name.
func checkRequirements(required []Requirement) error {
	for i, requirement := range required {
		switch {
		case strings.TrimSpace(requirement.Name) == "":
			return errors.New("a requirement without a name")
		case requirement.Count < 1:
			return fmt.Errorf("the requirement %q needs at least one approval", requirement.Name)
		case requirement.Name == DefaultRequirement && len(requirement.Roles) > 0:
			return fmt.Errorf("the requirement %q has no roles", DefaultRequirement)
		case slices.ContainsFunc(required[:i], func(other Requirement) bool { return other.Name == requirement.Name }):
			return fmt.Errorf("the requirement %q twice", requirement.Name)
		case requirement.Remind < 0 || requirement.Deadline < 0:
			return fmt.Errorf("the requirement %q has a deadline before the request", requirement.Name)
		case len(requirement.Escalate) > 0 && requirement.Deadline == 0:
			return fmt.Errorf("the requirement %q escalates without a deadline", requirement.Name)
		}
	}
	return nil
}

// judge says what who may do about the request for their part (see judging).
func (a *API) judge(ctx context.Context, request publish.ApprovalRequest, who *authz.Principal) (judging, error) {
	required, err := a.requirementsOf(ctx, request)
	if err != nil {
		return judging{}, err
	}
	return a.judgeBy(ctx, request, required, who), nil
}

// judgeBy says what who may do about the request for their part, where it needs required (see requirementsOf).
func (a *API) judgeBy(
	ctx context.Context, request publish.ApprovalRequest, required []Requirement, who *authz.Principal,
) judging {
	decides := a.mayJudge(ctx, request, who)
	if required == nil {
		return judging{Err: decides}
	}
	out := judging{Required: required, Needs: publish.Needs{As: []string{}}}
	for _, requirement := range required {
		out.Needs.Requirements = append(out.Needs.Requirements,
			publish.Requirement{Name: requirement.Name, Count: requirement.Count})
		if meets(requirement, who, decides) && a.seesAllOf(who, request) {
			out.Needs.As = append(out.Needs.As, requirement.Name)
		}
	}
	switch {
	case len(out.Needs.As) > 0:
	case !a.seesRequest(who, request):
		out.Err = errUnknownRequest
	case !a.seesAllOf(who, request):
		out.Err = errUnseenChanges
	default:
		out.Err = errNoRequirement
	}
	return out
}

// meets says whether who meets a requirement: they have one of its roles or groups, or, where it has none, they may
// decide about the request without rules (decides is nil, see mayJudge).
func meets(requirement Requirement, who *authz.Principal, decides error) bool {
	if len(requirement.Roles) == 0 {
		return decides == nil
	}
	return slices.ContainsFunc(requirement.Roles, func(role string) bool {
		return slices.Contains(who.Roles, role) || slices.Contains(who.Groups, role)
	})
}

// requiredApproval is a requirement of a request as the UI shows it: who approved for it so far (By), whether who
// asks meets it (Yours), when it is due (Due, where it has a deadline), and whether that has passed while it waits
// (Overdue).
type requiredApproval struct {
	Name    string    `json:"name"`
	Count   int       `json:"count"`
	Roles   []string  `json:"roles,omitempty"`
	By      []string  `json:"by"`
	Yours   bool      `json:"yours,omitempty"`
	Due     time.Time `json:"due,omitzero"`
	Overdue bool      `json:"overdue,omitempty"`
}

// describeRequired is what the request needs as the UI shows it: each requirement with the approvals that count for it
// (see publish.Match).
func describeRequired(request publish.ApprovalRequest, judged judging) []requiredApproval {
	approvals := make([][]string, 0, len(request.Agreements)+1)
	people := make([]string, 0, len(request.Agreements)+1)
	for _, agreement := range request.Agreements {
		approvals, people = append(approvals, agreement.As), append(people, agreement.By)
	}
	if decision := request.Decision; decision != nil &&
		(decision.Action == publish.ActionApproved || decision.Action == publish.ActionConfirmed) {
		approvals, people = append(approvals, decision.As), append(people, decision.By)
	}
	assigned := publish.Match(judged.Needs.Requirements, approvals)
	out := make([]requiredApproval, 0, len(judged.Required))
	for i, requirement := range judged.Required {
		shown := requiredApproval{
			Name: requirement.Name, Count: requirement.Count, Roles: requirement.Roles, By: []string{},
			Yours: slices.Contains(judged.Needs.As, requirement.Name), Due: requirement.due(request),
		}
		for _, approval := range assigned[i] {
			shown.By = append(shown.By, people[approval])
		}
		shown.Overdue = !shown.Due.IsZero() && len(shown.By) < shown.Count && !time.Now().Before(shown.Due)
		out = append(out, shown)
	}
	return out
}

// waitingFor names the requirements of a request that wait for approvals.
func waitingFor(request publish.ApprovalRequest, judged judging) []string {
	waiting := []string{}
	for _, requirement := range describeRequired(request, judged) {
		if len(requirement.By) < requirement.Count {
			waiting = append(waiting, requirement.Name)
		}
	}
	return waiting
}
