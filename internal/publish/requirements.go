package publish

import (
	"context"
	"errors"
	"slices"
	"sync"
)

// Several approvals. A request needs one approval, by somebody who neither submitted it nor wrote any of it. Rules (see
// admin.ApprovalRules) can ask for more: Requirements, each Count approvals by different people who meet it. Who meets
// which, the caller tells with each approval (Needs.As), and the approval records it (ApprovalEvent.As): what it
// counted for stays what it was when the roles of the person change later. Each approval counts for one requirement,
// and each person approves once (see Match). The approvals before the last are recorded as agreed (ActionAgreed); the
// one that meets the last requirement decides the request as one approval alone does: it goes live, waits for its
// time, or confirms an emergency.

// Requirement is approvals a request needs: Count of them, by different people.
type Requirement struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Needs is what a request needs (Requirements; none: one approval) and which of the requirements the person who
// approves it meets (As).
type Needs struct {
	Requirements []Requirement
	As           []string
}

// Errors of several approvals.
var (
	ErrAgreedAlready = errors.New("you approved this request already; it waits for further approvals")
	ErrApprovedFor   = errors.New("what you approve for has its approvals already; the request waits for others")
)

// Match assigns approvals to requirements, as many as can be: each approval to one requirement it counts for (its As),
// each requirement at most Count of them. It returns, for each requirement, the approvals assigned to it, by their
// index.
func Match(requirements []Requirement, approvals [][]string) [][]int {
	var slots []int // the requirement of each place an approval can take
	for i, requirement := range requirements {
		for range requirement.Count {
			slots = append(slots, i)
		}
	}
	holder := make([]int, len(slots))
	for i := range holder {
		holder[i] = -1
	}
	// place finds a place for the approval, moving those that hold one to another they count for where needed.
	var place func(approval int, tried []bool) bool
	place = func(approval int, tried []bool) bool {
		for slot, requirement := range slots {
			if tried[slot] || !slices.Contains(approvals[approval], requirements[requirement].Name) {
				continue
			}
			tried[slot] = true
			if holder[slot] < 0 || place(holder[slot], tried) {
				holder[slot] = approval
				return true
			}
		}
		return false
	}
	for approval := range approvals {
		place(approval, make([]bool, len(slots)))
	}
	assigned := make([][]int, len(requirements))
	for slot, approval := range holder {
		if approval >= 0 {
			assigned[slots[slot]] = append(assigned[slots[slot]], approval)
		}
	}
	for i := range assigned {
		slices.Sort(assigned[i])
	}
	return assigned
}

// Weigh says what an approval of the request by user, who meets needs.As, does: it gives the last approval the request
// needs (last; always where it needs one), or it adds one and the request waits for the others. It adds nothing where
// user approved it already (ErrAgreedAlready) or what they meet has its approvals already (ErrApprovedFor).
func (r *ApprovalRequest) Weigh(user string, needs Needs) (last bool, err error) {
	if len(needs.Requirements) == 0 {
		return true, nil
	}
	approvals := make([][]string, 0, len(r.Agreements)+1)
	for _, agreement := range r.Agreements {
		if agreement.By == user {
			return false, ErrAgreedAlready
		}
		approvals = append(approvals, agreement.As)
	}
	before := assignedCount(Match(needs.Requirements, approvals))
	assigned := Match(needs.Requirements, append(approvals, needs.As))
	if assignedCount(assigned) == before {
		return false, ErrApprovedFor
	}
	for i, requirement := range needs.Requirements {
		if len(assigned[i]) < requirement.Count {
			return false, nil
		}
	}
	return true, nil
}

// assignedCount counts the approvals Match assigned.
func assignedCount(assigned [][]int) int {
	count := 0
	for _, approvals := range assigned {
		count += len(approvals)
	}
	return count
}

// agree records an approval of the request by user that does not give the last approval it needs, as agreed: true, it
// waits for the others. False where it is the last (or the request needs one approval only), which the caller records
// as the decision. p.mu is held.
func (p *Publisher) agree(ctx context.Context, request *ApprovalRequest, user, note string, needs Needs) (bool, error) {
	last, err := request.Weigh(user, needs)
	if err != nil || last {
		return false, err
	}
	event := ApprovalEvent{
		Request: request.ID, Action: ActionAgreed, At: p.now().UTC(), By: user, Note: note, As: needs.As,
	}
	return true, p.record(ctx, event)
}

// approvers names who approved a request, where it needed several approvals, in order: those who agreed, then last,
// who gave the last approval. Nil where it needed one.
func approvers(request *ApprovalRequest, last string) []string {
	if len(request.Agreements) == 0 {
		return nil
	}
	out := make([]string, 0, len(request.Agreements)+1)
	for _, agreement := range request.Agreements {
		out = append(out, agreement.By)
	}
	return append(out, last)
}

// maxChanges is how many releases Changes keeps the files of.
const maxChanges = 256

// changesCache keeps what Changes found: a release never changes.
type changesCache struct {
	mu    sync.Mutex
	files map[string][]string
}

// Changes returns the files the release id changes against the release it was made from (every file it holds, where
// that is gone), in order. The rules of several approvals go by them (see admin.ApprovalRules).
func (p *Publisher) Changes(ctx context.Context, id string) ([]string, error) {
	p.changes.mu.Lock()
	found, ok := p.changes.files[id]
	p.changes.mu.Unlock()
	if ok {
		return found, nil
	}
	release, baseRoot, err := p.releaseAndBase(ctx, id)
	if err != nil {
		return nil, err
	}
	files := []string{}
	err = changedFiles(ctx, p.Store, baseRoot, release.Root, "/", func(fp, _, _ string) error {
		files = append(files, fp)
		return nil
	})
	if err != nil {
		return nil, err
	}
	p.changes.mu.Lock()
	defer p.changes.mu.Unlock()
	if p.changes.files == nil || len(p.changes.files) >= maxChanges {
		p.changes.files = map[string][]string{}
	}
	p.changes.files[id] = files
	return files, nil
}
