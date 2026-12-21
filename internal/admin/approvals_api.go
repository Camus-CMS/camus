package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// The four-eyes approval (see publish/approval.go): changes are submitted as a release that is not live yet, and
// somebody who neither submitted them nor wrote any of them approves them, which makes the release live. A request can
// have a time (see publish/schedule.go): approved before it, it goes live then; where no approval is required, a
// publisher schedules changes for a time directly (POST /_camus/api/publish with "live_at"), and they wait here too.
//
//	GET  /_camus/api/approvals                   the requests: those waiting first, then the decided ones (?limit=)
//	GET  /_camus/api/approvals/{id}              one request, as the list describes it (its review in the UI)
//	POST /_camus/api/approvals                   submit: {"message", "sites", "paths", "live_at", "replace",
//	                                             "replace_held", "dry_run", "rescan"}
//	POST /_camus/api/approvals/{id}/approve      approve, and make live now or at its time (role "publisher", or
//	                                             a reviewer of its workspace, see reviewers.go; where it needs
//	                                             several approvals, see approval_rules.go, one of them):
//	                                             {"note", "live_at", "now"}
//	POST /_camus/api/approvals/{id}/reject       reject (as approve): {"note"}, required
//	POST /_camus/api/approvals/{id}/withdraw     withdraw (whoever submitted it, or an administrator)
//	POST /_camus/api/approvals/{id}/confirm      confirm an emergency afterwards (as approve): {"note"}
//	POST /_camus/api/approvals/{id}/reschedule   another time: {"live_at"}; {"now": true} makes a scheduled request
//	                                             live at once (and takes the time off a pending one)

// ApprovalPolicy is how the editorial server handles approvals (see config.Approval).
type ApprovalPolicy struct {
	// Required: a release goes live only through an approval (or in an emergency); a publish that makes it live
	// directly is refused, and so is making a release live that never was.
	Required bool
	// DenyExternal: a submission with changes nobody can be told for is refused.
	DenyExternal bool
	// EmergencyRoles: who may make a release live without an approval beforehand (see publishInEmergency).
	EmergencyRoles []string
	// Rules say which approvals a request needs, where it needs more than one (see approval_rules.go); nil: one.
	Rules ApprovalRules
}

// errApprovalRequired: making a release live directly was refused, because it needs an approval.
var errApprovalRequired = errors.New("publishing needs an approval: submit the changes for approval")

// errNeverLive: making a release live that never was is refused, because it needs an approval.
var errNeverLive = errors.New("a release that was never live goes live only through an approval")

// errNoEmergency: an emergency publish by somebody whose roles do not allow it.
var errNoEmergency = errors.New("your roles do not allow publishing in an emergency")

// errNotYours: a request withdrawn by somebody else than who submitted it.
var errNotYours = errors.New("only whoever submitted a request withdraws it")

// errReplaceNotYours: a submission that would replace a request somebody else submitted.
var errReplaceNotYours = errors.New(
	"these changes wait for an approval in a request somebody else submitted; it has to be decided first",
)

// errNoteRequired: a rejection without a reason.
var errNoteRequired = errors.New("say why the request is rejected")

// errNotYourTime: the time of a request changed by somebody who may not (see mayReschedule).
var errNotYourTime = errors.New(
	"the time of an approved request is changed by somebody who may approve it, that of another one by whoever " +
		"submitted it, or an administrator",
)

// errTimeAndEmergency: an emergency with a time.
var errTimeAndEmergency = errors.New("an emergency goes live at once; it has no time")

func (a *API) registerApprovals(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/approvals", a.needDeciderTree(a.approvals))
	mux.HandleFunc("GET /_camus/api/approvals/{id}", a.needDeciderTree(a.approval))
	mux.HandleFunc("GET /_camus/api/approvals/{id}/mailings", a.needDeciderTree(a.requestMailings))
	mux.HandleFunc("POST /_camus/api/approvals", a.need(RoleEditor, a.submit))
	// who decides about a request: a publisher, or a reviewer of its workspace (see mayJudge)
	mux.HandleFunc("POST /_camus/api/approvals/{id}/approve", a.needDecider(a.approve))
	mux.HandleFunc("POST /_camus/api/approvals/{id}/reject", a.needDecider(a.reject))
	mux.HandleFunc("POST /_camus/api/approvals/{id}/withdraw", a.need(RoleEditor, a.withdraw))
	mux.HandleFunc("POST /_camus/api/approvals/{id}/confirm", a.needDecider(a.confirm))
	mux.HandleFunc("POST /_camus/api/approvals/{id}/reschedule", a.needDecider(a.reschedule))
}

// mayPublishInEmergency says whether who may make a release live without an approval beforehand: only where an
// approval is required (see approvalRequired), and only with one of the emergency roles.
func (a *API) mayPublishInEmergency(required bool, who *authz.Principal) bool {
	if !required || !a.sites().PublishesAny(who) {
		return false
	}
	for _, role := range a.Approval.EmergencyRoles {
		if who.Has(role) {
			return true
		}
	}
	return false
}

// approvalRequest is a request as the UI shows it to who asks: what they may do with it.
type approvalRequest struct {
	publish.ApprovalRequest
	// MayApprove: who asks may approve it (a pending one) or confirm it (an emergency); Refusal says why not
	// (own_request, own_changes, role, reviewer; where it needs several approvals, rules: none is theirs to give,
	// agreed: they approved it already, approved_for: what they approve for has its approvals) where they may not.
	MayApprove bool   `json:"may_approve"`
	Refusal    string `json:"refusal,omitempty"`
	// Required: where it needs several approvals (see approval_rules.go), each with who gave it so far. Last: the
	// approval of who asks is the last it needs (always, where it needs one): it goes live then.
	Required []requiredApproval `json:"required,omitempty"`
	Last     bool               `json:"last,omitempty"`
	// MayReject: who asks may reject it (a pending one): a publisher, or a reviewer of its workspace (see mayJudge)
	MayReject   bool `json:"may_reject"`
	MayWithdraw bool `json:"may_withdraw"`
	// MayReschedule: who asks may change the time of a waiting request, or make a scheduled one live at once (see
	// mayReschedule).
	MayReschedule bool `json:"may_reschedule"`
	// Diverged: a pending request's files whose state in the working tree is no longer the one submitted (changed
	// again, or taken back), the first of them; DivergedCount counts all.
	Diverged      []string `json:"diverged,omitempty"`
	DivergedCount int      `json:"diverged_count,omitempty"`
	// WorkspaceTitle: the title of the workspace it comes from, while there is one; Reviewed: its reviewers decide
	// about it, not the publishers (see reviewers.go).
	WorkspaceTitle string `json:"workspace_title,omitempty"`
	Reviewed       bool   `json:"reviewed,omitempty"`
	// Unseen counts its paths in hidden parts who asks does not see, left out of Paths (see seesRequest); the
	// comparison of its release counts its changes there (see publish.Diff.Unseen).
	Unseen int `json:"unseen,omitempty"`
}

// seenOnly are the paths who sees (see site.Registry.Hides), and how many it left out.
func (a *API) seenOnly(who *authz.Principal, paths []string) ([]string, int) {
	reg := a.sites()
	var out []string
	for _, p := range paths {
		if !reg.Hides(who, p) {
			out = append(out, p)
		}
	}
	return out, len(paths) - len(out)
}

// maxDiverged bounds how many diverged files a request names (it counts all of them).
const maxDiverged = 50

func (a *API) describeRequest(
	ctx context.Context, request publish.ApprovalRequest, who *authz.Principal,
) approvalRequest {
	out := approvalRequest{ApprovalRequest: request}
	out.Paths, out.Unseen = a.seenOnly(who, request.Paths)
	out.ExternalPaths, _ = a.seenOnly(who, request.ExternalPaths)
	if request.Workspace != "" && a.Workspaces != nil {
		if space, err := a.Workspaces.Get(ctx, request.Workspace); err == nil {
			out.WorkspaceTitle, out.Reviewed = space.Title, space.Reviewed()
		}
	}
	if request.State == publish.StateScheduled {
		out.MayWithdraw = request.By == who.User || who.Has(RoleAdmin)
		out.MayReschedule = a.mayReschedule(ctx, request, who) && !request.Stale && !request.Approving
		return out
	}
	if request.State != publish.StatePending && request.State != publish.StateEmergency {
		return out
	}
	judged, err := a.judge(ctx, request, who)
	if err != nil {
		a.Log.ErrorContext(ctx, "the approvals a request needs", "request", request.ID, "err", err)
		judged = judging{Err: err}
	}
	if judged.Required != nil {
		out.Required = describeRequired(request, judged)
	}
	last, weighed := request.Weigh(who.User, judged.Needs)
	switch err := request.MayDecide(who.User); {
	case errors.Is(err, publish.ErrOwnRequest):
		out.Refusal = "own_request"
	case errors.Is(err, publish.ErrOwnChanges):
		out.Refusal = "own_changes"
	case errors.Is(judged.Err, errUnseenChanges):
		out.Refusal = "unseen"
	case errors.Is(judged.Err, errNotReviewer):
		out.Refusal = "reviewer"
	case errors.Is(judged.Err, errNoRequirement):
		out.Refusal = "rules"
	case judged.Err != nil:
		out.Refusal = "role"
	case errors.Is(weighed, publish.ErrAgreedAlready):
		out.Refusal = "agreed"
	case errors.Is(weighed, publish.ErrApprovedFor):
		out.Refusal = "approved_for"
	case request.Preparing:
		out.Refusal = "preparing"
	case request.Approving:
		out.Refusal = "approving"
	default:
		out.MayApprove, out.Last = !request.Stale, last
	}
	out.MayReject = request.State == publish.StatePending && judged.Err == nil
	out.MayWithdraw = request.State == publish.StatePending && (request.By == who.User || who.Has(RoleAdmin))
	out.MayReschedule = request.State == publish.StatePending && a.mayReschedule(ctx, request, who)
	return out
}

// mayReschedule says whether who may change when a waiting request goes live: the time of an approved one belongs to
// its approval, so somebody who may approve it changes it; that of any other one whoever submitted (or scheduled) it,
// or an administrator.
func (a *API) mayReschedule(ctx context.Context, request publish.ApprovalRequest, who *authz.Principal) bool {
	if request.Decision != nil && request.Decision.Action == publish.ActionApproved {
		judged, err := a.judge(ctx, request, who)
		return err == nil && judged.Err == nil && request.MayDecide(who.User) == nil
	}
	return a.seesRequest(who, request) && (request.By == who.User || who.Has(RoleAdmin))
}

// liveAt reads the time of a request from a body ("" for none): RFC 3339, with its offset.
func liveAt(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, nil
	}
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(raw))
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %q is no time as in 2026-11-02T09:00:00+01:00", errBadTime, raw)
	}
	return at, nil
}

// errBadTime: a time that cannot be read.
var errBadTime = errors.New("invalid time")

// approvals lists the requests: every one waiting for a decision (pending, or an emergency to confirm), then the
// decided ones, the newest first and at most limit of them (default 50).
func (a *API) approvals(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	requests, err := a.Publisher.Requests(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	limit := 50
	if r.URL.Query().Get("limit") != "" {
		limit = queryLimit(r)
	}
	open, decided := []approvalRequest{}, []approvalRequest{}
	for _, request := range requests {
		if !a.seesRequest(who, request) {
			continue
		}
		switch {
		case request.State == publish.StatePending || request.State == publish.StateEmergency ||
			request.State == publish.StateScheduled:
			described, err := a.describeOpen(r.Context(), request, who)
			if err != nil {
				a.fail(w, r, err)
				return
			}
			open = append(open, described)
		case len(decided) < limit:
			decided = append(decided, a.describeRequest(r.Context(), request, who))
		}
	}
	reviewed, err := a.anyReviewed(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"required": a.Approval.Required, "reviewed": reviewed, "rules": a.Approval.Rules != nil, "open": open,
		"decided": decided,
	})
}

// approval: one request, as the list describes it (see approvals); one whoever asks may not see is not there for them.
func (a *API) approval(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	request, err := a.Publisher.Request(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !a.seesRequest(who, *request) {
		a.fail(w, r, errUnknownRequest)
		return
	}
	described, err := a.describeOpen(r.Context(), *request, who)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, described)
}

// describeOpen describes a request for who (see describeRequest); one that waits for an approval or for its time also
// with the files changed again or taken back since it was submitted, in the workspace it came from or the working tree.
func (a *API) describeOpen(
	ctx context.Context, request publish.ApprovalRequest, who *authz.Principal,
) (approvalRequest, error) {
	described := a.describeRequest(ctx, request, who)
	if request.State != publish.StatePending && request.State != publish.StateScheduled {
		return described, nil
	}
	var src resource.Driver = a.Raw
	if request.Workspace != "" {
		var err error
		if src, err = a.workspaceSource(ctx, request.Workspace); err != nil {
			return described, err
		}
	}
	if src == nil {
		return described, nil
	}
	diverged, err := a.Publisher.Diverged(ctx, src, request.ID)
	if err != nil {
		return described, err
	}
	diverged, _ = a.seenOnly(who, diverged)
	described.DivergedCount = len(diverged)
	described.Diverged = diverged[:min(len(diverged), maxDiverged)]
	return described, nil
}

// replacedRequest is a pending request that a submission would replace (see publish.Replacing), and whether who
// submits may replace it: their own, or any as an administrator.
type replacedRequest struct {
	ID         string    `json:"id"`
	By         string    `json:"by"`
	Message    string    `json:"message,omitempty"`
	MayReplace bool      `json:"may_replace"`
	State      string    `json:"state"`            // pending or scheduled
	LiveAt     time.Time `json:"live_at,omitzero"` // when it is to go live, if it has a time
	// Holds: its time lies ahead: what it holds is left out, unless it is replaced ("replace_held")
	Holds bool `json:"holds,omitempty"`
	// Unseen: who submits does not see it (see seesRequest): By and Message are left out.
	Unseen bool `json:"unseen,omitempty"`
}

// replacedOf describes a waiting request that a new one of who meets. Of one they do not see (see seesRequest) it says
// only that it is there, its state and its time: who made it and what it says would tell them of a site or a hidden
// part they do not see.
func (a *API) replacedOf(who *authz.Principal, request publish.ApprovalRequest) replacedRequest {
	out := replacedRequest{
		ID: request.ID, MayReplace: request.By == who.User || who.Has(RoleAdmin),
		State: request.State, LiveAt: request.LiveAt, Holds: request.Holds,
	}
	if a.seesRequest(who, request) {
		out.By, out.Message = request.By, request.Message
	} else {
		out.Unseen = true
	}
	return out
}

// maskHeld leaves out who made and what says each request of a check (diff.Held) that who does not see (see
// seesRequest): the check says only that such a request holds some of the changes back, and until when. met are the
// waiting requests the check met; one that is not among them is looked up, and where it cannot be, it is masked.
func (a *API) maskHeld(ctx context.Context, who *authz.Principal, diff *publish.Diff, met []publish.ApprovalRequest) {
	if diff == nil {
		return
	}
	for i := range diff.Held {
		held := &diff.Held[i]
		var request *publish.ApprovalRequest
		if k := slices.IndexFunc(met, func(m publish.ApprovalRequest) bool { return m.ID == held.ID }); k >= 0 {
			request = &met[k]
		} else if found, err := a.Publisher.Request(ctx, held.ID); err == nil {
			request = found
		}
		if request == nil || !a.seesRequest(who, *request) {
			held.By, held.Message, held.Unseen = "", "", true
		}
	}
}

// submit creates a release of the chosen changes (or all of them) without making it live and submits it for approval.
// A change waits in one request at a time: where pending requests hold some of them already, "replace" lets the new
// request replace them (it takes their paths along); without it the submission is refused. "dry_run" only checks and
// shows what the request would hold, and which requests it would replace.
func (a *API) submit(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	a.allowPublish(w)
	var in struct {
		Message string   `json:"message"`
		Sites   []string `json:"sites"`
		Paths   []string `json:"paths"`
		LiveAt  string   `json:"live_at"`
		Replace bool     `json:"replace"`
		// ReplaceHeld: replace the requests with a time ahead as well, instead of leaving out what they hold
		ReplaceHeld bool `json:"replace_held"`
		DryRun      bool `json:"dry_run"`
		Rescan      bool `json:"rescan"`
		WithFiles   bool `json:"with_files"` // the files the chosen pages show go along (see withFiles)
	}
	if !readBody(w, r, &in) {
		return
	}
	at, err := liveAt(in.LiveAt)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if in.WithFiles {
		in.Paths = a.withFiles(r.Context(), in.Paths)
	}
	if in.Rescan {
		a.Publisher.ResetHashes()
	}
	options := publish.Options{
		Author: who.User, Message: strings.TrimSpace(in.Message), Sites: in.Sites, Paths: in.Paths, LiveAt: at,
	}
	a.beginRequest(w, r, who, options, replacing{all: in.Replace, held: in.ReplaceHeld}, in.DryRun,
		a.Publisher.BeginSubmit)
}

// replacing says which of the waiting requests a new one meets it replaces: those without a time ahead (all; else
// they refuse it), and those with one (held; else what they hold is left out).
type replacing struct{ all, held bool }

// beginRequest submits a request, or schedules it (begin says which), with the waiting requests it meets: a dry run
// names them (replaces) and what it would leave out (diff.held); the request replaces them as replace says, which only
// one's own may be (an administrator's: any).
func (a *API) beginRequest(
	w http.ResponseWriter,
	r *http.Request,
	who *authz.Principal,
	options publish.Options,
	replace replacing,
	dryRun bool,
	begin func(
		context.Context, resource.Driver, publish.Options, publish.SubmitRules,
	) (*publish.ApprovalRequest, error),
) {
	if err := a.splitWhole(r.Context(), who, &options); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.narrow(r.Context(), who, &options, false); err != nil { // a request: what who sees
		a.fail(w, r, err)
		return
	}
	if err := a.fromWorkspace(r.Context(), &options); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := site.WithAllSites(r.Context()) // the publisher reads every site; narrow kept the request to what who sees
	_, waiting, err := a.Publisher.Replacing(ctx, options, nil)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	replaces := make([]replacedRequest, 0, len(waiting))
	rules := publish.SubmitRules{DenyExternal: a.Approval.DenyExternal}
	var held []string // the requests with a time it replaces
	for _, request := range waiting {
		described := a.replacedOf(who, request)
		mayReplace := described.MayReplace
		replaces = append(replaces, described)
		if !(request.Holds && replace.held || !request.Holds && (replace.all || dryRun)) {
			continue
		}
		if !mayReplace && !dryRun {
			a.fail(w, r, errReplaceNotYours)
			return
		}
		rules.Replace = append(rules.Replace, request.ID)
		if request.Holds {
			held = append(held, request.ID)
		}
	}
	if dryRun { // as it would be when it replaces what it meets (those with a time where it says so)
		preview, _, err := a.Publisher.Replacing(ctx, options, held)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		diff, err := a.Publisher.PreviewReplacing(a.unseeing(ctx, who), a.Guarded, preview, queryLimit(r), held)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		a.narrowDiff(who, diff)
		a.maskHeld(ctx, who, diff, waiting)
		writeJSON(w, http.StatusOK, map[string]any{
			"dry_run": true, "valid": true, "diff": diff, "replaces": replaces, "mailings": a.mailingsOf(ctx, diff),
			"missing_packs": a.packsOfPublish(who, diff), "accessibility": a.accessibilityOfPublish(ctx, diff),
		})
		return
	}
	request, err := begin(ctx, a.Guarded, options, rules)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	_, prepared, err := a.waitPrepared(r, request.ID)
	if err == nil && prepared {
		request, err = a.Publisher.Request(r.Context(), request.ID)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "request begun", "release", request.ID, "state", request.State,
		"live_at", request.LiveAt, "user", who.User, "authors", request.Authors, "prepared", prepared)
	status := http.StatusCreated
	if !prepared { // the request is there; it can be approved (or go live) once its image variants are made
		status = http.StatusAccepted
	}
	writeJSON(w, status, a.describeRequest(r.Context(), *request, who))
}

// approve approves a request and makes it live, now or at its time: the one it was submitted with, or "live_at"; "now"
// makes it live at once, whatever its time. Where it needs several approvals and this is not the last, it waits for
// the others ("agreed", "waiting": the requirements without their approvals), and the time stays what it is.
func (a *API) approve(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	a.allowPublish(w)
	var in struct {
		Note   string `json:"note"`
		LiveAt string `json:"live_at"`
		Now    bool   `json:"now"`
	}
	if !readBody(w, r, &in) {
		return
	}
	at, err := liveAt(in.LiveAt)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	judged, err := a.judged(r.Context(), id, who)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	live, err := a.Publisher.BeginApprove(
		r.Context(), id, who.User, strings.TrimSpace(in.Note), publish.When{At: at, Now: in.Now}, judged.Needs,
	)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if live == nil { // it goes live at its time, or waits for further approvals
		request, err := a.Publisher.Request(r.Context(), id)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if request.State == publish.StatePending {
			a.Log.InfoContext(r.Context(), "agreed", "request", id, "as", judged.Needs.As, "user", who.User)
			writeJSON(w, http.StatusOK, map[string]any{
				"request": id, "agreed": true, "waiting": waitingFor(*request, judged),
			})
			return
		}
		a.Log.InfoContext(r.Context(), "approved", "request", id, "live_at", request.LiveAt, "user", who.User)
		writeJSON(w, http.StatusOK, map[string]any{"request": id, "scheduled": true, "live_at": request.LiveAt})
		return
	}
	_, prepared, err := a.waitPrepared(r, live.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "approved", "request", id, "release", live.ID, "user", who.User,
		"prepared", prepared)
	if !prepared { // it goes live once the image variants of the release are made
		writeJSON(w, http.StatusAccepted, map[string]any{
			"request": id, "release": live.ID, "rebased": live.ID != id, "preparing": true,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"request": id, "active": live.ID, "rebased": live.ID != id})
}

// reject rejects a request; the note says why.
func (a *API) reject(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		Note string `json:"note"`
	}
	if !readBody(w, r, &in) {
		return
	}
	note := strings.TrimSpace(in.Note)
	if note == "" {
		writeErr(w, http.StatusBadRequest, errNoteRequired)
		return
	}
	id := r.PathValue("id")
	if _, err := a.judged(r.Context(), id, who); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Publisher.Reject(r.Context(), id, who.User, note); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "rejected", "request", id, "user", who.User)
	a.writeRequest(w, r, id, who)
}

// withdraw withdraws a request: whoever submitted it may, and an administrator.
func (a *API) withdraw(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	id := r.PathValue("id")
	request, err := a.Publisher.Request(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if request.By != who.User && !who.Has(RoleAdmin) {
		writeErr(w, http.StatusForbidden, errNotYours)
		return
	}
	if err := a.Publisher.Withdraw(r.Context(), id, who.User); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "withdrawn", "request", id, "user", who.User)
	a.writeRequest(w, r, id, who)
}

// confirm approves an emergency afterwards; where it needs several approvals and this is not the last, it waits for
// the others (it is still an emergency then).
func (a *API) confirm(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		Note string `json:"note"`
	}
	if !readBody(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	judged, err := a.judged(r.Context(), id, who)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Publisher.Confirm(r.Context(), id, who.User, strings.TrimSpace(in.Note), judged.Needs); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "emergency confirmed", "request", id, "user", who.User)
	a.writeRequest(w, r, id, who)
}

// reschedule changes when a waiting request goes live ("live_at"), or makes a scheduled one live at once ("now"; a
// pending one then goes live as soon as it is approved). Who may, see mayReschedule.
func (a *API) reschedule(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	a.allowPublish(w)
	var in struct {
		LiveAt string `json:"live_at"`
		Now    bool   `json:"now"`
	}
	if !readBody(w, r, &in) {
		return
	}
	at, err := liveAt(in.LiveAt)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	request, err := a.Publisher.Request(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !a.mayReschedule(r.Context(), *request, who) {
		writeErr(w, http.StatusForbidden, errNotYourTime)
		return
	}
	live, err := a.Publisher.Reschedule(r.Context(), id, who.User, publish.When{At: at, Now: in.Now})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "rescheduled", "request", id, "live_at", at, "now", in.Now, "user", who.User)
	if live == nil {
		a.writeRequest(w, r, id, who)
		return
	}
	_, prepared, err := a.waitPrepared(r, live.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !prepared { // it goes live once the image variants of the release are made
		writeJSON(w, http.StatusAccepted, map[string]any{"request": id, "release": live.ID, "preparing": true})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"request": id, "active": live.ID})
}

// writeRequest answers with a request as it is now.
func (a *API) writeRequest(w http.ResponseWriter, r *http.Request, id string, who *authz.Principal) {
	request, err := a.Publisher.Request(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.describeRequest(r.Context(), *request, who))
}

// readBody decodes a JSON body into v; an empty body leaves v as it is. False when it answered with an error.
func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.ContentLength == 0 {
		return true
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return false
	}
	return true
}
