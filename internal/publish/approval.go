package publish

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/theme"
)

// Four-eyes approval. What is approved is a release, not the working tree: a release is immutable, so whoever approves
// sees exactly what goes live, and nobody can change it between the approval and going live. Submitting creates the
// release without making it live; approving makes it live. Nobody approves a release they submitted or whose changes
// they wrote: who wrote them, the AuthorSource tells (the journal of the working tree, see package journal).
//
// The log of the approvals (Store.AppendApproval) holds what happened to each request, one event per line; the state
// of a request is what its events add up to (requestsOf). An activation that an approval caused names the request.
// Publisher.Recorded hears of every event, such as the e-mails of the editorial server (see admin/notify.go).

// The actions of the approval log (ApprovalEvent.Action).
const (
	ActionSubmitted = "submitted" // a release was submitted for approval (LiveAt: when it is to go live, if it says)
	// ... approved, and so made live (Release: the release that went live); without Release it waits for its time
	ActionApproved  = "approved"
	ActionRejected  = "rejected"  // ... rejected (Note: why)
	ActionWithdrawn = "withdrawn" // ... withdrawn by whoever submitted it
	ActionReplaced  = "replaced"  // ... replaced by a new request of the same changes (Release: the new request)
	ActionPublished = "published" // ... went live without an approval: what it holds is live (Release: that release)
	ActionEmergency = "emergency" // a release was made live in an emergency, without an approval (Note: why)
	ActionConfirmed = "confirmed" // ... and approved afterwards
	// ActionAgreed: one of several approvals a request needs (see requirements.go), not the last (As: what it counts
	// for); the request waits for the others. The last is recorded as approved, or as confirmed for an emergency.
	ActionAgreed = "agreed"
	// Scheduled publishing (see schedule.go).
	ActionScheduled   = "scheduled"   // a release was scheduled to go live at a time (LiveAt), needing no approval
	ActionRescheduled = "rescheduled" // the time of a request changed (LiveAt; zero: once it is approved)
	ActionLive        = "live"        // ... went live at its time (Release: the release that went live)
	ActionMissed      = "missed"      // ... could not go live at its time (Note: why)
	// The deadlines of the approvals a request needs (see admin/deadlines.go), recorded by Notice: no decisions.
	ActionReminded = "reminded" // who may give the approvals As heard again that the request waits for them (To)
	ActionOverdue  = "overdue"  // the approvals As are past their deadline, which To heard of
)

// The states of a request (ApprovalRequest.State).
const (
	StatePending   = "pending"   // waits for a decision
	StateApproved  = "approved"  // approved and made live
	StateRejected  = "rejected"  // rejected
	StateWithdrawn = "withdrawn" // withdrawn
	StateReplaced  = "replaced"  // replaced by a new request (see Submit)
	StatePublished = "published" // what it holds went live without an approval (see settleLive)
	StateEmergency = "emergency" // live without an approval, waits to be confirmed
	StateConfirmed = "confirmed" // an emergency, confirmed afterwards
	StateScheduled = "scheduled" // approved, or needing no approval, it waits for its time (see schedule.go)
	StateLive      = "live"      // went live at its time
	StateMissed    = "missed"    // could not go live at its time
)

// maxExternalPaths bounds how many paths with changes from outside an event names (it counts all of them).
const maxExternalPaths = 50

// Errors of the approval.
var (
	ErrRequestNotFound = errors.New("approval request not found")
	ErrRequestDecided  = errors.New("the request has been decided already")
	ErrNotEmergency    = errors.New("the request is no emergency waiting to be confirmed")
	ErrOwnRequest      = errors.New("nobody approves what they submitted or published themselves")
	ErrOwnChanges      = errors.New("nobody approves changes they wrote themselves")
	ErrStale           = errors.New(
		"another release went live in the meantime with changes to the same paths; submit the changes again",
	)
	ErrPreparing = errors.New("the release of the request is still being prepared; it can be approved once it is ready")
	// ErrApprovalsChanged: the log of the approvals is not what the audit heard of it (see ApprovalWitness): it was
	// changed past Camus, and the approval decides nothing until it is put back.
	ErrApprovalsChanged = errors.New("the log of the approvals was changed past Camus")
	ErrApproving        = errors.New("the request is being made live already")
)

// PendingError refuses a submission of changes that wait for an approval already: a change waits in one request at a
// time (see Submit).
type PendingError struct{ Requests []string }

func (e *PendingError) Error() string {
	return "these changes wait for an approval already: " + strings.Join(e.Requests, ", ")
}

// ExternalChangesError refuses a submission whose changes the journal cannot attribute to anybody (changed from
// outside, such as by Git or on the disk), where the approval does not allow that (see Submit).
type ExternalChangesError struct {
	Paths []string // the first of them
	Total int
}

func (e *ExternalChangesError) Error() string {
	return fmt.Sprintf(
		"%d changed file(s) were changed outside of Camus, and nobody can tell who wrote them: %s",
		e.Total,
		strings.Join(e.Paths, ", "),
	)
}

// AuthorSource tells who wrote the changes of a file (see package journal).
type AuthorSource interface {
	// Authors returns who changed the file at path from the content with the hash before to the one with the hash
	// after ("" where the file is missing), up to the time until. complete is false where that cannot be told for
	// all of it: a change from outside (Git, the disk), or one older than the record.
	Authors(ctx context.Context, path, before, after string, until time.Time) (users []string, complete bool, err error)
}

// ApprovalEvent is a line of the approval log.
type ApprovalEvent struct {
	Request string    `json:"request"` // the request: the ID of the release that was submitted
	Action  string    `json:"action"`  // see ActionSubmitted etc.
	At      time.Time `json:"at"`
	By      string    `json:"by"`
	Note    string    `json:"note,omitempty"`    // the message of a submission, why it was rejected, an emergency
	Release string    `json:"release,omitempty"` // approved: the release that went live (another one after a rebase)
	// LiveAt: submitted, scheduled and rescheduled: when the release is to go live (see schedule.go).
	LiveAt time.Time `json:"live_at,omitzero"`
	// Submitted and emergency: who wrote the changes, and how many changed files nobody can be told for.
	Authors       []string `json:"authors,omitempty"`
	External      int      `json:"external,omitempty"`
	ExternalPaths []string `json:"external_paths,omitempty"` // the first of them
	// As: approved, agreed and confirmed, where the request needs several approvals (see requirements.go): the
	// requirements the person who approved it meets; reminded and overdue: the requirements it is about.
	As []string `json:"as,omitempty"`
	// To: reminded and overdue: who heard of it.
	To []string `json:"to,omitempty"`
}

// ApprovalRequest is a request as its events add it up, with what its release says.
type ApprovalRequest struct {
	ID      string    `json:"id"`    // the release that was submitted
	State   string    `json:"state"` // see StatePending etc.
	By      string    `json:"by"`    // who submitted it (or made it live in an emergency)
	At      time.Time `json:"at"`
	Message string    `json:"message,omitempty"` // the note of the release
	Reason  string    `json:"reason,omitempty"`  // an emergency: why
	Paths   []string  `json:"paths,omitempty"`   // a partial publish: its paths; empty: everything
	Parent  string    `json:"parent,omitempty"`  // the release that was live when it was submitted
	// Workspace: the workspace its changes come from (see package workspace); "": the working tree
	Workspace string `json:"workspace,omitempty"`
	// LiveAt: when it is to go live (see schedule.go); zero: as soon as it is approved. WentLive: when it did, at its
	// time (StateLive).
	LiveAt   time.Time `json:"live_at,omitzero"`
	WentLive time.Time `json:"went_live,omitzero"`
	// Authors wrote its changes; External changed files nobody can be told for (ExternalPaths names the first).
	Authors       []string          `json:"authors"`
	External      int               `json:"external,omitempty"`
	ExternalPaths []string          `json:"external_paths,omitempty"`
	Decision      *ApprovalDecision `json:"decision,omitempty"`
	// Agreements: where it needs several approvals (see requirements.go), those it has before the one that decides
	// it, in order.
	Agreements []ApprovalDecision `json:"agreements,omitempty"`
	// Reminded: the requirements whose people heard again that it waits for them; Overdue: those past their deadline
	// (see admin/deadlines.go).
	Reminded []string `json:"reminded,omitempty"`
	Overdue  []string `json:"overdue,omitempty"`
	// Stale: a pending or scheduled request that can no longer go live, because another release with changes to its
	// paths went live in the meantime (see Approve).
	Stale bool `json:"stale,omitempty"`
	// Holds: it waits, and its time lies ahead: until then nothing else takes what it changes live (see schedule.go).
	Holds bool `json:"holds,omitempty"`
	// Preparing: its release is still being prepared (see prepare.go); it can be approved once it is ready. Approving:
	// it was approved (or its time came) and waits to go live.
	Preparing bool `json:"preparing,omitempty"`
	Approving bool `json:"approving,omitempty"`
}

// ApprovalDecision is what was decided about a request: approved, rejected, withdrawn or confirmed.
type ApprovalDecision struct {
	Action  string    `json:"action"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
	Note    string    `json:"note,omitempty"`
	Release string    `json:"release,omitempty"`
	// As: the requirements the person meets, where the request needs several approvals (see requirements.go).
	As []string `json:"as,omitempty"`
}

// MayDecide says whether user may approve the request (or confirm an emergency): somebody who submitted it, made it
// live or wrote any of its changes may not.
func (r *ApprovalRequest) MayDecide(user string) error {
	switch {
	case user == r.By:
		return ErrOwnRequest
	case slices.Contains(r.Authors, user):
		return ErrOwnChanges
	}
	return nil
}

// record adds an event to the log of the approvals and tells Recorded of it.
func (p *Publisher) record(ctx context.Context, event ApprovalEvent) error {
	if err := p.Store.AppendApproval(ctx, event); err != nil {
		return err
	}
	if p.Ahead && event.Action != ActionLive { // withdrawn, given another time, ...: not as it was prepared ahead
		p.dropRequest(ctx, event.Request)
	}
	if p.Recorded != nil {
		p.Recorded(ctx, event)
	}
	return nil
}

// waits says whether the request waits to go live: for an approval, or for its time.
func (r *ApprovalRequest) waits() bool { return r.State == StatePending || r.State == StateScheduled }

// requestsOf adds the events up to the requests, in the order they began.
func requestsOf(events []ApprovalEvent) []*ApprovalRequest {
	byID := map[string]*ApprovalRequest{}
	var out []*ApprovalRequest
	for _, event := range events {
		switch event.Action {
		case ActionSubmitted, ActionEmergency, ActionScheduled:
			if byID[event.Request] != nil {
				continue
			}
			request := &ApprovalRequest{
				ID: event.Request, State: StatePending, By: event.By, At: event.At, Authors: event.Authors,
				External: event.External, ExternalPaths: event.ExternalPaths, LiveAt: event.LiveAt,
			}
			if request.Authors == nil {
				request.Authors = []string{}
			}
			switch event.Action {
			case ActionEmergency:
				request.State, request.Reason = StateEmergency, event.Note
			case ActionScheduled:
				request.State = StateScheduled
			}
			byID[event.Request] = request
			out = append(out, request)
		default:
			request := byID[event.Request]
			if request == nil {
				continue
			}
			switch event.Action {
			case ActionRescheduled: // not a decision: the time changed
				request.LiveAt = event.LiveAt
				continue
			case ActionAgreed: // not a decision: one of several approvals
				request.Agreements = append(request.Agreements, ApprovalDecision{
					Action: event.Action, By: event.By, At: event.At, Note: event.Note, As: event.As,
				})
				continue
			case ActionReminded: // not decisions: the deadlines of its approvals
				request.Reminded = append(request.Reminded, event.As...)
				continue
			case ActionOverdue:
				request.Overdue = append(request.Overdue, event.As...)
				continue
			case ActionLive: // the approval, if there was one, stays the decision
				request.State, request.WentLive = StateLive, event.At
				if request.Decision != nil && request.Decision.Action == ActionApproved {
					request.Decision.Release = event.Release
					continue
				}
			}
			request.Decision = &ApprovalDecision{
				Action: event.Action, By: event.By, At: event.At, Note: event.Note, Release: event.Release,
				As: event.As,
			}
			switch event.Action {
			case ActionApproved:
				request.State = StateApproved
				if event.Release == "" { // approved before its time: it waits for it
					request.State = StateScheduled
				}
			case ActionMissed:
				request.State = StateMissed
			case ActionRejected:
				request.State = StateRejected
			case ActionWithdrawn:
				request.State = StateWithdrawn
			case ActionReplaced:
				request.State = StateReplaced
			case ActionPublished:
				request.State = StatePublished
			case ActionConfirmed:
				request.State = StateConfirmed
			}
		}
	}
	return out
}

// Requests returns every request, the newest first, with what its release says; a pending one says whether it is
// stale.
func (p *Publisher) Requests(ctx context.Context) ([]ApprovalRequest, error) {
	events, err := p.Store.Approvals(ctx)
	if err != nil {
		return nil, err
	}
	headID, err := p.headID(ctx)
	if err != nil {
		return nil, err
	}
	requests := requestsOf(events)
	out := make([]ApprovalRequest, 0, len(requests))
	for _, request := range slices.Backward(requests) {
		if err := p.describe(ctx, request, headID); err != nil {
			return nil, err
		}
		out = append(out, *request)
	}
	return out, nil
}

// Request returns one request (ErrRequestNotFound if there is none of that ID).
func (p *Publisher) Request(ctx context.Context, id string) (*ApprovalRequest, error) {
	request, err := p.request(ctx, id)
	if err != nil {
		return nil, err
	}
	headID, err := p.headID(ctx)
	if err != nil {
		return nil, err
	}
	return request, p.describe(ctx, request, headID)
}

// request adds up the events of one request.
func (p *Publisher) request(ctx context.Context, id string) (*ApprovalRequest, error) {
	events, err := p.Store.Approvals(ctx)
	if err != nil {
		return nil, err
	}
	for _, request := range requestsOf(events) {
		if request.ID == id {
			return request, nil
		}
	}
	return nil, ErrRequestNotFound
}

// describe adds what the release of a request says (its message, paths and parent; nothing if the release is gone),
// whether it is still being prepared and, for a waiting one, whether it is stale: whether it could go live onto the
// release headID (see head).
func (p *Publisher) describe(ctx context.Context, request *ApprovalRequest, headID string) error {
	release, err := p.release(ctx, request.ID)
	if errors.Is(err, ErrReleaseNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	request.Message, request.Paths, request.Parent = release.Message, release.Paths, release.Parent
	request.Workspace = release.Workspace
	request.Preparing = p.pendingJob(request.ID, KindSubmission) != nil
	if request.waits() {
		request.Holds = request.holds(p.now())
		request.Approving = p.approving(request.ID)
		stale, err := p.stale(ctx, release, headID)
		if err != nil {
			return err
		}
		request.Stale = stale
	}
	return nil
}

// headID returns the ID of the release the next publish builds on (see head), "" while there is none.
func (p *Publisher) headID(ctx context.Context) (string, error) {
	head, err := p.head(ctx)
	if err != nil || head == nil {
		return "", err
	}
	return head.ID, nil
}

// activeID returns the ID of the release that is live, an upcoming one whose time came included (see upcoming.go), ""
// while nothing is live.
func (p *Publisher) activeID(ctx context.Context) (string, error) {
	live, _, err := p.live(ctx)
	return idOf(live), err
}

// SubmitRules say how a submission treats what it meets (see Submit).
type SubmitRules struct {
	// DenyExternal: refuse a release with changes nobody can be told for (ExternalChangesError).
	DenyExternal bool
	// Replace: the pending requests that the submission may replace (see Replacing).
	Replace []string
}

// Submit creates a release from the working tree, as Publish does but without making it live, and submits it for
// approval; it returns once the release is prepared (see BeginSubmit).
func (p *Publisher) Submit(
	ctx context.Context, src resource.Driver, options Options, rules SubmitRules,
) (*ApprovalRequest, error) {
	request, err := p.BeginSubmit(ctx, src, options, rules)
	if err != nil {
		return nil, err
	}
	if _, err := p.Wait(ctx, request.ID); err != nil {
		return nil, err
	}
	return p.Request(ctx, request.ID)
}

// BeginSubmit submits changes for approval: it takes their content as a release, as Begin does but without making it
// live, and records the request at once. Who wrote its changes is recorded with it. The image variants of the release
// are made in the background; until they are, the request is Preparing and cannot be approved. With options.LiveAt the
// request is to go live at that time, once approved (see schedule.go).
//
// A change waits in one request at a time: a selection with paths that a pending request holds is refused
// (PendingError), unless rules.Replace names that request. Then the new request replaces it: it holds the paths of the
// old one as well, in the state of the working tree now (see Replacing), and the old one is recorded as replaced. A
// stale request holds nothing any more (it cannot go live) and is left alone. What a request with a time ahead holds
// is left out instead (see holding), unless rules.Replace names it.
func (p *Publisher) BeginSubmit(
	ctx context.Context, src resource.Driver, options Options, rules SubmitRules,
) (*ApprovalRequest, error) {
	return p.beginRequest(ctx, src, options, rules, ActionSubmitted)
}

// beginRequest takes the content of a request as a release and records the request: submitted for approval, or
// scheduled to go live at its time without one (see BeginSchedule).
func (p *Publisher) beginRequest(
	ctx context.Context, src resource.Driver, options Options, rules SubmitRules, action string,
) (*ApprovalRequest, error) {
	if err := p.checkTime(options.LiveAt, action == ActionScheduled); err != nil {
		return nil, err
	}
	p.smu.Lock()
	defer p.smu.Unlock()
	grown, overlapping, err := p.Replacing(ctx, options, rules.Replace)
	if err != nil {
		return nil, err
	}
	var blocking []string
	var replaced []ApprovalRequest
	for _, request := range overlapping {
		switch {
		case slices.Contains(rules.Replace, request.ID):
			replaced = append(replaced, request)
		case !request.Holds: // one with a time ahead is left out instead (see holding)
			blocking = append(blocking, request.ID)
		}
	}
	if len(blocking) > 0 {
		return nil, &PendingError{Requests: blocking}
	}
	options = grown
	options.Activate, options.Emergency = false, ""
	holds, err := p.holding(ctx, rules.Replace)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	release, err := p.snapshot(ctx, src, options, holds)
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if !options.LiveAt.IsZero() {
		if err := p.narrow(ctx, release); err != nil {
			return nil, err
		}
	}
	for _, request := range replaced { // nothing changed since it was submitted: it waits already
		if old, err := p.release(ctx, request.ID); err == nil && old.Root == release.Root {
			return nil, &PendingError{Requests: []string{request.ID}} // its objects are left to the garbage collection
		}
	}
	event, err := p.authorship(ctx, release, options.Authors)
	if err != nil {
		return nil, err
	}
	if rules.DenyExternal && event.External > 0 {
		return nil, &ExternalChangesError{Paths: event.ExternalPaths, Total: event.External}
	}
	preparation := &Preparation{Kind: KindSubmission, Release: *release}
	if action == ActionScheduled {
		preparation.LiveAt = options.LiveAt.UTC()
	}
	if err := p.enqueue(ctx, preparation); err != nil {
		return nil, err
	}
	event.Action, event.By, event.Note, event.LiveAt = action, options.Author, options.Message, options.LiveAt.UTC()
	if err := p.record(ctx, event); err != nil {
		return nil, err
	}
	for _, request := range replaced {
		replacement := ApprovalEvent{Action: ActionReplaced, By: options.Author, Release: release.ID}
		if err := p.decide(ctx, request.ID, replacement, Needs{}); err != nil {
			return nil, err
		}
	}
	p.wakeSchedule()
	return p.Request(ctx, release.ID)
}

// Replacing returns the waiting requests that hold paths of the selection options makes (every one for a selection of
// everything, and a request of everything for any selection), and the selection that replaces them: the selection with
// their paths added, so that a change they hold is not dropped. A request with a time ahead (Holds) adds its paths only
// where take names it: else it is left out (see holding). Stale requests are left out.
func (p *Publisher) Replacing(ctx context.Context, options Options, take []string) (Options, []ApprovalRequest, error) {
	pending, err := p.waitingRequests(ctx)
	if err != nil {
		return options, nil, err
	}
	var replaced []ApprovalRequest
	taken := map[string]bool{}
	// A request taken over adds its paths, which may meet another request: until none is met any more.
	for grown := true; grown; {
		grown = false
		sel, err := p.selection(ctx, options)
		if err != nil {
			return options, nil, err
		}
		for _, request := range pending {
			if taken[request.ID] || !overlap(sel, request.Paths) {
				continue
			}
			taken[request.ID] = true
			replaced = append(replaced, request)
			if sel == nil || request.Holds && !slices.Contains(take, request.ID) {
				continue // everything holds every path already; or it is left out
			}
			grown = true
			if len(request.Paths) == 0 {
				options.Sites, options.Paths = nil, nil
			} else {
				options.Paths = append(options.Paths, request.Paths...)
			}
			break // the selection grew: look at the others again
		}
	}
	return options, replaced, nil
}

// waitingRequests returns the requests that wait for an approval or for their time and can still go live (not stale),
// with what their releases say.
func (p *Publisher) waitingRequests(ctx context.Context) ([]ApprovalRequest, error) {
	events, err := p.Store.Approvals(ctx)
	if err != nil {
		return nil, err
	}
	headID, err := p.headID(ctx)
	if err != nil {
		return nil, err
	}
	var out []ApprovalRequest
	for _, request := range requestsOf(events) {
		if !request.waits() {
			continue
		}
		if _, err := p.release(ctx, request.ID); errors.Is(err, ErrReleaseNotFound) {
			continue
		}
		if err := p.describe(ctx, request, headID); err != nil {
			return nil, err
		}
		if !request.Stale {
			out = append(out, *request)
		}
	}
	return out, nil
}

// Undecided returns the requests that wait for a decision and can still have one, with what their releases say:
// pending ones that are not stale, and emergencies that wait to be confirmed.
func (p *Publisher) Undecided(ctx context.Context) ([]ApprovalRequest, error) {
	events, err := p.Store.Approvals(ctx)
	if err != nil {
		return nil, err
	}
	headID, err := p.headID(ctx)
	if err != nil {
		return nil, err
	}
	var out []ApprovalRequest
	for _, request := range requestsOf(events) {
		if request.State != StatePending && request.State != StateEmergency {
			continue
		}
		if err := p.describe(ctx, request, headID); err != nil {
			return nil, err
		}
		if !request.Stale {
			out = append(out, *request)
		}
	}
	return out, nil
}

// PendingChanging returns the requests that wait for an approval or for their time (and can still go live) and change
// something at the path: the file, or something in the folder, differs between their release and the one it was made
// from. Changing the path in the working tree does not change them.
func (p *Publisher) PendingChanging(ctx context.Context, resourcePath string) ([]ApprovalRequest, error) {
	pending, err := p.waitingRequests(ctx)
	if err != nil {
		return nil, err
	}
	var out []ApprovalRequest
	for _, request := range pending {
		release, parentRoot, err := p.releaseAndBase(ctx, request.ID)
		if err != nil {
			return nil, err
		}
		now, err := p.entryAt(ctx, release.Root, resourcePath)
		if err != nil {
			return nil, err
		}
		was, err := p.entryAt(ctx, parentRoot, resourcePath)
		if err != nil {
			return nil, err
		}
		if now != was {
			out = append(out, request)
		}
	}
	return out, nil
}

// Diverged returns the files a request changes whose state in the working tree (src) is no longer the one the request
// holds: changed again, or taken back, since it was submitted. What is approved is the state that was submitted.
func (p *Publisher) Diverged(ctx context.Context, src resource.Driver, id string) ([]string, error) {
	release, parentRoot, err := p.releaseAndBase(ctx, id)
	if err != nil {
		return nil, err
	}
	var out []string
	err = changedFiles(ctx, p.Store, parentRoot, release.Root, "/", func(fp, _, after string) error {
		working, err := p.HashOf(ctx, src, fp)
		if errors.Is(err, resource.ErrNotFound) {
			working, err = "", nil
		}
		if err != nil {
			return err
		}
		if working != after {
			out = append(out, fp)
		}
		return nil
	})
	return out, err
}

// releaseAndBase returns a release and the root of the release it was made from ("" if there is none, or it is gone).
func (p *Publisher) releaseAndBase(ctx context.Context, id string) (*Release, string, error) {
	release, err := p.release(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if release.Parent == "" {
		return release, "", nil
	}
	parent, err := p.release(ctx, release.Parent)
	if errors.Is(err, ErrReleaseNotFound) {
		return release, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	return release, parent.Root, nil
}

// pendingOf returns what tells the overview of changes which waiting request holds a changed file, and whether it holds
// the state of the working tree (workHash, "" for a deleted file).
func (p *Publisher) pendingOf(
	ctx context.Context,
) (func(ctx context.Context, fp, workHash string) (*ApprovalRequest, bool, error), error) {
	pending, err := p.waitingRequests(ctx)
	if err != nil || len(pending) == 0 {
		return nil, err
	}
	roots := map[string]string{}
	for _, request := range pending {
		release, err := p.release(ctx, request.ID)
		if err != nil {
			return nil, err
		}
		roots[request.ID] = release.Root
	}
	return func(ctx context.Context, fp, workHash string) (*ApprovalRequest, bool, error) {
		for i, request := range pending {
			if !overlap([]string{fp}, request.Paths) {
				continue
			}
			entry, err := p.entryAt(ctx, roots[request.ID], fp)
			if err != nil {
				return nil, false, err
			}
			if entry.Dir {
				entry = TreeEntry{}
			}
			return &pending[i], entry.Hash == workHash, nil
		}
		return nil, false, nil
	}, nil
}

// overlap says whether two selections of paths share a path: one of them is everything (empty), or a path of one is
// a path of the other or lies in it.
func overlap(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return true
	}
	for _, x := range a {
		for _, y := range b {
			if x == y || strings.HasPrefix(x, y+"/") || strings.HasPrefix(y, x+"/") {
				return true
			}
		}
	}
	return false
}

// EmergencyPublish makes a release live without an approval beforehand: reason says why. It is recorded as an
// emergency in the activation and in the approval log, where it waits until somebody else confirms it (Confirm).
func (p *Publisher) EmergencyPublish(
	ctx context.Context, src resource.Driver, options Options, reason string,
) (*Release, error) {
	options.Activate, options.Emergency = true, reason
	release, err := p.Begin(ctx, src, options)
	if err != nil {
		return release, err
	}
	event, err := p.authorship(ctx, release, options.Authors)
	if err != nil {
		return release, err
	}
	event.Action, event.By, event.Note = ActionEmergency, options.Author, reason
	return release, p.record(ctx, event)
}

// authorship starts the event of a new request: the release, who wrote its changes and which changes nobody can be
// told for. authors tells it (nil: Publisher.Authors).
func (p *Publisher) authorship(ctx context.Context, release *Release, authors AuthorSource) (ApprovalEvent, error) {
	event := ApprovalEvent{Request: release.ID, At: p.now().UTC(), Authors: []string{}}
	if authors == nil {
		authors = p.Authors
	}
	baseRoot := ""
	if release.Parent != "" {
		parent, err := p.release(ctx, release.Parent)
		switch {
		case err == nil:
			baseRoot = parent.Root
		case !errors.Is(err, ErrReleaseNotFound):
			return event, err
		}
	}
	named := map[string]bool{}
	err := changedFiles(ctx, p.Store, baseRoot, release.Root, "/", func(fp, before, after string) error {
		complete := false
		if authors != nil {
			users, ok, err := authors.Authors(ctx, fp, before, after, release.CreatedAt)
			if err != nil {
				return err
			}
			for _, user := range users {
				named[user] = true
			}
			complete = ok
		}
		if !complete {
			event.External++
			if len(event.ExternalPaths) < maxExternalPaths {
				event.ExternalPaths = append(event.ExternalPaths, fp)
			}
		}
		return nil
	})
	for user := range named {
		event.Authors = append(event.Authors, user)
	}
	sort.Strings(event.Authors)
	return event, err
}

// Approve approves a pending request that needs one approval and makes its release live, or schedules it for its time
// (see BeginApprove); by is who approves it, note what they add. It returns once the release is live (nil while it
// waits for its time).
func (p *Publisher) Approve(ctx context.Context, id, by, note string) (*Release, error) {
	live, err := p.BeginApprove(ctx, id, by, note, When{}, Needs{})
	if err != nil || live == nil {
		return nil, err
	}
	return p.Wait(ctx, live.ID)
}

// When says when a request goes live: at the time it has (the zero When), at once (Now), or at another time (At).
type When struct {
	At  time.Time
	Now bool
}

// BeginApprove approves a pending request: its release goes live once the releases before it in the queue did (see
// prepare.go), and the approval is recorded then. Nobody approves a request they submitted or whose changes they wrote
// (ErrOwnRequest, ErrOwnChanges), and nobody approves one whose release is still being prepared (ErrPreparing).
//
// Where the request needs several approvals (needs, see requirements.go), one that is not the last is recorded as
// agreed, and the request waits for the others: it returns nil then. The last decides it as one approval does, at the
// time the request has or that it gives; the activation names everybody who approved it.
//
// A request with a time ahead (its own, or when.At) is approved at once and goes live at that time (see schedule.go):
// it returns nil then. One whose time has passed goes live at once, as one without a time does.
//
// If another release went live since the request was submitted (or goes live before it, see head), the paths of the
// request are laid onto it: their content stays exactly what was approved, only what lies beside them is the newer
// state. That needs a request of some paths (not of everything) none of which the other release changed; otherwise the
// request is stale (ErrStale) and has to be submitted again. The new state is checked as a whole, as a partial publish
// is, and its image variants are made before it goes live. It returns the release that goes live.
func (p *Publisher) BeginApprove(ctx context.Context, id, by, note string, when When, needs Needs) (*Release, error) {
	if err := p.checkTime(when.At, false); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	request, waits, err := p.approvable(ctx, id, by, note, needs)
	if err != nil || waits {
		return nil, err
	}
	release, err := p.Store.GetRelease(ctx, id)
	if err != nil {
		return nil, err
	}
	head, err := p.head(ctx)
	if err != nil {
		return nil, err
	}
	liveAt := request.LiveAt
	switch {
	case when.Now:
		liveAt = time.Time{}
	case !when.At.IsZero():
		liveAt = when.At.UTC()
	}
	now := p.now().UTC()
	// moved records a time the approval sets; at once, the log says when.
	moved := func(at time.Time) error {
		if at.Equal(request.LiveAt) {
			return nil
		}
		if at.IsZero() {
			at = now
		}
		return p.record(ctx, ApprovalEvent{
			Request: id, Action: ActionRescheduled, At: now, By: by, LiveAt: at,
		})
	}
	if liveAt.After(now) { // approved now, live at its time
		headID := ""
		if head != nil {
			headID = head.ID
		}
		if stale, err := p.stale(ctx, release, headID); err != nil || stale {
			if err == nil {
				err = ErrStale
			}
			return nil, err
		}
		if err := moved(liveAt); err != nil {
			return nil, err
		}
		approved := ApprovalEvent{Request: id, Action: ActionApproved, At: now, By: by, Note: note, As: needs.As}
		if err := p.record(ctx, approved); err != nil {
			return nil, err
		}
		p.wakeSchedule()
		return nil, nil
	}
	live, err := p.rebase(ctx, release, head)
	if err != nil {
		return nil, err
	}
	reason := "approved: " + release.Message
	if live.ID != release.ID {
		reason = "approved (on top of the live state): " + release.Message
	}
	if err := moved(liveAt); err != nil {
		return nil, err
	}
	preparation := &Preparation{
		Kind: KindApproval, Release: *live, Stored: live.ID == release.ID, Activate: true,
		Activation: Activation{By: by, Reason: reason, Approval: id, Approvers: approvers(request, by)},
		Record:     &ApprovalEvent{Request: id, Action: ActionApproved, By: by, Note: note, As: needs.As},
	}
	return live, p.enqueue(ctx, preparation)
}

// approvable returns the pending request id that by may approve now (see BeginApprove), unless their approval is
// one of several it needs and not the last: that is recorded, and it waits for the others. p.mu is held.
func (p *Publisher) approvable(ctx context.Context, id, by, note string, needs Needs) (*ApprovalRequest, bool, error) {
	request, err := p.request(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if request.State != StatePending {
		return nil, false, ErrRequestDecided
	}
	if err := request.MayDecide(by); err != nil {
		return nil, false, err
	}
	switch {
	case p.approving(id):
		return nil, false, ErrApproving
	case p.pendingJob(id, KindSubmission) != nil:
		return nil, false, ErrPreparing
	}
	waits, err := p.agree(ctx, request, by, note, needs)
	return request, waits, err
}

// Reject rejects a pending request; note says why.
func (p *Publisher) Reject(ctx context.Context, id, by, note string) error {
	return p.decide(ctx, id, ApprovalEvent{Action: ActionRejected, By: by, Note: note}, Needs{})
}

// Withdraw withdraws a pending request, or one that waits for its time.
func (p *Publisher) Withdraw(ctx context.Context, id, by string) error {
	return p.decide(ctx, id, ApprovalEvent{Action: ActionWithdrawn, By: by}, Needs{})
}

// Confirm approves an emergency afterwards. As for an approval, nobody confirms an emergency they made live or whose
// changes they wrote; where it needs several approvals (needs, see requirements.go), one that is not the last is
// recorded as agreed, and it waits to be confirmed by the others.
func (p *Publisher) Confirm(ctx context.Context, id, by, note string, needs Needs) error {
	return p.decide(ctx, id, ApprovalEvent{Action: ActionConfirmed, By: by, Note: note}, needs)
}

// decide records a decision about a request: a confirmation for an emergency waiting for it (needs: the approvals it
// needs, see Confirm), anything else for a pending request.
func (p *Publisher) decide(ctx context.Context, id string, event ApprovalEvent, needs Needs) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	// one that the live servers made live at its time is live, not withdrawn (see upcoming.go)
	if err := p.confirmDue(ctx, p.now()); err != nil {
		return err
	}
	request, err := p.request(ctx, id)
	if err != nil {
		return err
	}
	if event.Action == ActionConfirmed {
		if request.State != StateEmergency {
			return ErrNotEmergency
		}
		if err := request.MayDecide(event.By); err != nil {
			return err
		}
		if waits, err := p.agree(ctx, request, event.By, event.Note, needs); err != nil || waits {
			return err
		}
		event.As = needs.As
	} else if request.State != StatePending && !(request.State == StateScheduled && event.Action != ActionRejected) {
		return ErrRequestDecided // a scheduled request is withdrawn or replaced, not rejected
	} else if p.approving(id) {
		return ErrApproving
	}
	event.Request, event.At = id, p.now().UTC()
	if err := p.record(ctx, event); err != nil {
		return err
	}
	if request.State == StateScheduled {
		p.wakeSchedule()
	}
	return nil
}

// Notice records a reminder, or that approvals are past their deadline (ActionReminded, ActionOverdue, with As and To),
// for a request that waits for a decision: an approval, or the confirmation of an emergency. It decides nothing.
func (p *Publisher) Notice(ctx context.Context, event ApprovalEvent) error {
	if event.Action != ActionReminded && event.Action != ActionOverdue {
		return fmt.Errorf("publish: %q is no notice of a deadline", event.Action)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	request, err := p.request(ctx, event.Request)
	if err != nil {
		return err
	}
	if request.State != StatePending && request.State != StateEmergency {
		return ErrRequestDecided
	}
	event.At = p.now().UTC()
	return p.record(ctx, event)
}

// stale says whether a release can no longer go live as approved onto the release headID (see head): another release
// went live since it was made (or goes live before it), and it covers everything, or the other release changed one of
// its paths (see Approve).
func (p *Publisher) stale(ctx context.Context, release *Release, headID string) (bool, error) {
	if headID == release.Parent {
		return false, nil
	}
	if len(release.Paths) == 0 || release.Parent == "" || headID == "" {
		return true, nil
	}
	parent, err := p.release(ctx, release.Parent)
	if errors.Is(err, ErrReleaseNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	active, err := p.release(ctx, headID)
	if err != nil {
		return false, err
	}
	for _, sp := range release.Paths {
		was, err := p.entryAt(ctx, parent.Root, sp)
		if err != nil {
			return false, err
		}
		now, err := p.entryAt(ctx, active.Root, sp)
		if err != nil {
			return false, err
		}
		if was != now {
			return true, nil
		}
	}
	return false, nil
}

// settleLive closes the pending requests whose content the release live made live without an approval: a direct
// publish of the same changes (say after submitting them), an emergency, or a release made live by hand. What such a
// request holds at its paths (everything, for a request of everything) is what live holds there; approving it would
// change nothing. It is recorded as published, by who made live live. A request that live made stale otherwise stays
// as it is: its changes did not go live. p.mu is held.
func (p *Publisher) settleLive(ctx context.Context, live *Release, by string) error {
	events, err := p.Store.Approvals(ctx)
	if err != nil {
		return err
	}
	for _, request := range requestsOf(events) {
		if !request.waits() || p.approving(request.ID) {
			continue
		}
		release, err := p.release(ctx, request.ID)
		if errors.Is(err, ErrReleaseNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		same, err := p.holdsSame(ctx, release, live.Root)
		if err != nil {
			return err
		}
		if !same {
			continue
		}
		event := ApprovalEvent{
			Request: request.ID, Action: ActionPublished, At: p.now().UTC(), By: by, Release: live.ID,
		}
		if err := p.record(ctx, event); err != nil {
			return err
		}
	}
	return nil
}

// holdsSame says whether the tree root holds what the release holds at its paths (everything, for a release of
// everything).
func (p *Publisher) holdsSame(ctx context.Context, release *Release, root string) (bool, error) {
	if len(release.Paths) == 0 {
		return release.Root == root, nil
	}
	for _, sp := range release.Paths {
		held, err := p.entryAt(ctx, release.Root, sp)
		if err != nil {
			return false, err
		}
		there, err := p.entryAt(ctx, root, sp)
		if err != nil {
			return false, err
		}
		if held != there {
			return false, nil
		}
	}
	return true, nil
}

// rebase returns the release to make live for an approval: the release itself while what it was built on is the head
// still (see head), otherwise a new release of the head with the paths of the release laid onto it (see Approve), which
// is not written yet.
func (p *Publisher) rebase(ctx context.Context, release, head *Release) (*Release, error) {
	headID := ""
	if head != nil {
		headID = head.ID
	}
	if stale, err := p.stale(ctx, release, headID); err != nil || stale {
		if err == nil {
			err = ErrStale
		}
		return nil, err
	}
	if headID == release.Parent {
		return release, nil
	}
	active := head
	root, err := p.layEntries(ctx, active.Root, release.Root, release.Paths)
	if err != nil {
		return nil, err
	}
	if err := p.checkCandidate(ctx, root); err != nil {
		return nil, err
	}
	tree, err := p.Store.GetTree(ctx, root)
	if err != nil {
		return nil, err
	}
	now := p.now().UTC()
	return &Release{
		ID: newID(now, root), CreatedAt: now, Author: release.Author, Message: release.Message,
		Parent: active.ID, Root: root, Files: tree.Files(), Paths: release.Paths, Workspace: release.Workspace,
	}, nil
}

// layEntries returns the tree root with the entries that the tree from holds at paths laid onto it: what from holds
// there replaces what root holds, and what from does not hold is removed. Only the trees along the paths are written.
func (p *Publisher) layEntries(ctx context.Context, root, from string, paths []string) (string, error) {
	for _, sp := range paths {
		entry, err := p.entryAt(ctx, from, sp)
		if err != nil {
			return "", err
		}
		var change edit
		switch {
		case entry.Hash == "": // from does not hold the path
		case entry.Dir:
			change = edit{dir: entry.Hash, dirFiles: entry.N}
		default:
			change = edit{file: entry.Hash}
		}
		if root, _, err = p.applyEdit(ctx, root, strings.Split(strings.Trim(sp, "/"), "/"), change, true); err != nil {
			return "", err
		}
	}
	return root, nil
}

// checkCandidate checks the state of a root tree as a whole before it goes live: the site store, the references and
// the themes (see publishPartial).
func (p *Publisher) checkCandidate(ctx context.Context, root string) error {
	candidate := newReleaseDriver(p.Store, &Release{ID: "candidate", Root: root}, nil)
	if err := checkSites(ctx, candidate); err != nil {
		return err
	}
	report, err := linkcheck.Check(ctx, candidate, p.sites())
	if err != nil {
		return err
	}
	if !report.OK() {
		return &BrokenLinksError{Report: report}
	}
	if problems, err := theme.Check(ctx, candidate, p.sites()); err != nil {
		return err
	} else if len(problems) > 0 {
		return &ThemeError{Problems: problems}
	}
	return nil
}

// entryAt returns what the tree with the hash root holds at the path sp: a file, a directory, or nothing (an empty
// entry). A file goes before a directory of the same name, as in stage.
func (p *Publisher) entryAt(ctx context.Context, root, sp string) (TreeEntry, error) {
	if root == "" {
		return TreeEntry{}, nil
	}
	tree, err := p.Store.GetTree(ctx, root)
	if err != nil {
		return TreeEntry{}, err
	}
	comps := strings.Split(strings.Trim(sp, "/"), "/")
	for _, comp := range comps[:len(comps)-1] {
		entry, ok := tree.find(comp, true)
		if !ok {
			return TreeEntry{}, nil
		}
		if tree, err = p.Store.GetTree(ctx, entry.Hash); err != nil {
			return TreeEntry{}, err
		}
	}
	name := comps[len(comps)-1]
	if entry, ok := tree.find(name, false); ok {
		return entry, nil
	}
	entry, _ := tree.find(name, true)
	return entry, nil
}

// changedFiles calls fn for every file whose content differs between the trees oldRoot and newRoot (either may be ""
// for nothing), below dir: with its hash before and after ("" where it is missing). Equal subtrees are skipped.
func changedFiles(
	ctx context.Context, store Store, oldRoot, newRoot, dir string, fn func(fp, before, after string) error,
) error {
	if oldRoot == newRoot {
		return nil
	}
	read := func(hash string) (map[string]TreeEntry, error) {
		entries := map[string]TreeEntry{}
		if hash == "" {
			return entries, nil
		}
		tree, err := store.GetTree(ctx, hash)
		if err != nil {
			return nil, err
		}
		for _, entry := range tree.Entries {
			entries[entry.key()] = entry
		}
		return entries, nil
	}
	before, err := read(oldRoot)
	if err != nil {
		return err
	}
	after, err := read(newRoot)
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(before)+len(after))
	for key := range before {
		keys = append(keys, key)
	}
	for key := range after {
		if _, ok := before[key]; !ok {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		was, now := before[key], after[key]
		entry := now // both have the name and the kind of the key
		if entry.Name == "" {
			entry = was
		}
		fp := path.Join(dir, entry.Name)
		switch {
		case was.Hash == now.Hash:
		case entry.Dir:
			if err := changedFiles(ctx, store, was.Hash, now.Hash, fp, fn); err != nil {
				return err
			}
		default:
			if err := fn(fp, was.Hash, now.Hash); err != nil {
				return err
			}
		}
	}
	return nil
}
