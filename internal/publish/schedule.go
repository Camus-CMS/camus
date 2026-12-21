package publish

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/resource"
)

// Scheduled publishing. A request can carry a time (LiveAt): submitted with one, it goes live then once it is approved
// (an approval after its time makes it live at once); scheduled where no approval is required (BeginSchedule), it goes
// live then by itself. The editorial server makes it live when its time comes (runSchedule, started by Start), and one
// whose time passed while the server was away at once; the activation names the time it was scheduled for (Scheduled)
// beside the one it went live at. Going live at its time takes the way of an approval: if another release went live in
// the meantime, its paths are laid onto it (see rebase). If that release changed one of its paths (it is stale), or the
// result does not pass the checks, the request missed its time (ActionMissed) and has to be scheduled again.
//
// Until its time a request holds what it changes: its content is in the working tree, but nothing else takes it live
// before (holding). A publish, a submission and an emergency leave it out and keep the live state there; their dry run
// names the requests (Diff.Held), and a selection that lies in it entirely is refused (HeldError). To take it along
// anyway, a submission or a schedule replaces the request (SubmitRules.Replace); to make it live early, PublishNow. A
// stale request holds as well: its changes are not to go live before their time, even though it cannot take them live
// itself.
//
// So that it holds no more than it changes, a request with a time holds the files it changes against the release it
// was built on, not the folders or sites that were chosen (narrow): what goes live beside them in the meantime does not
// make it stale.

// Errors of scheduling.
var (
	ErrNoTime       = errors.New("a time is needed to schedule a release")
	ErrPastTime     = errors.New("the time lies in the past")
	ErrNotScheduled = errors.New("the request does not wait for its time")
)

// HeldError refuses a publish whose selection lies entirely in what requests with a time hold: none of it may go live
// before their time.
type HeldError struct{ Requests []string }

func (e *HeldError) Error() string {
	return "what was chosen is to go live at a later time, in: " + strings.Join(e.Requests, ", ")
}

// maxHeldFiles bounds how many files a request with a time holds one by one (see narrow); one that changes more holds
// the paths that were chosen.
const maxHeldFiles = 1000

var errTooManyFiles = errors.New("too many changed files")

func (p *Publisher) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// checkTime refuses a time that has passed, and a missing one where one is needed.
func (p *Publisher) checkTime(at time.Time, needed bool) error {
	switch {
	case at.IsZero() && needed:
		return ErrNoTime
	case !at.IsZero() && !at.After(p.now()):
		return ErrPastTime
	}
	return nil
}

// holds says whether the request holds what it changes at now: it waits, and its time lies ahead.
func (r *ApprovalRequest) holds(now time.Time) bool { return r.waits() && r.LiveAt.After(now) }

// BeginSchedule schedules changes to go live at a time (options.LiveAt) where they need no approval: it takes their
// content as a release, as BeginSubmit does, and records the request, which goes live at its time by itself. The rules
// of BeginSubmit apply.
func (p *Publisher) BeginSchedule(
	ctx context.Context, src resource.Driver, options Options, rules SubmitRules,
) (*ApprovalRequest, error) {
	return p.beginRequest(ctx, src, options, rules, ActionScheduled)
}

// Reschedule changes when a waiting request goes live (by: who changes it). A pending one goes live at another time
// once it is approved, or as soon as it is (when.Now). A scheduled one goes live at another time, or at once
// (when.Now): the release that goes live is returned then (see PublishNow).
func (p *Publisher) Reschedule(ctx context.Context, id, by string, when When) (*Release, error) {
	if !when.Now {
		if err := p.checkTime(when.At, true); err != nil {
			return nil, err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	// one that the live servers made live at its time is live, not moved (see upcoming.go)
	if err := p.confirmDue(ctx, p.now()); err != nil {
		return nil, err
	}
	request, err := p.request(ctx, id)
	if err != nil {
		return nil, err
	}
	switch {
	case !request.waits():
		return nil, ErrRequestDecided
	case p.approving(id):
		return nil, ErrApproving
	}
	now := p.now().UTC()
	event := ApprovalEvent{Request: id, Action: ActionRescheduled, At: now, By: by, LiveAt: when.At.UTC()}
	if when.Now {
		event.LiveAt = now // the log says when
		if request.State == StatePending {
			event.LiveAt = time.Time{} // as soon as it is approved
		}
	}
	if err := p.record(ctx, event); err != nil {
		return nil, err
	}
	defer p.wakeSchedule()
	if !when.Now || request.State != StateScheduled {
		return nil, nil
	}
	request.LiveAt = event.LiveAt
	return p.goLive(ctx, request)
}

// PublishNow makes a request that waits for its time live at once; by is who asks. It returns the release that goes
// live.
func (p *Publisher) PublishNow(ctx context.Context, id, by string) (*Release, error) {
	return p.Reschedule(ctx, id, by, When{Now: true})
}

// scheduler wakes the loop that makes the requests with a time live (runSchedule) when one of them changed.
type scheduler struct {
	once sync.Once
	wake chan struct{}
}

func (s *scheduler) channel() chan struct{} {
	s.once.Do(func() { s.wake = make(chan struct{}, 1) })
	return s.wake
}

// wakeSchedule lets the loop look at the times again.
func (p *Publisher) wakeSchedule() {
	select {
	case p.schedule.channel() <- struct{}{}:
	default:
	}
}

// runSchedule makes the requests live whose time came, until ctx ends: at once those whose time passed, then each when
// its time comes. It looks again when a request with a time changed (wakeSchedule), and every minute at the latest, so
// that it notices a clock that jumped. Every hour it renews the HTML of the live release where that is due (see
// RenewHTML).
func (p *Publisher) runSchedule(ctx context.Context) {
	wake := p.schedule.channel()
	loop := p.Alarm.Loop("scheduled releases")
	defer loop.Stop()
	for {
		next, err := p.GoLiveDue(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("making scheduled releases live", "err", err)
		}
		p.renewHTMLDue(ctx)
		if err := p.keepUpcoming(ctx); err != nil && ctx.Err() == nil {
			slog.Error("preparing releases before their time", "err", err)
		}
		wait := time.Minute
		if !next.IsZero() {
			wait = min(wait, max(next.Sub(p.now()), 0))
		}
		// what is being prepared gets the time of the round, which a wake waits for (see queueWait), but no request
		// waits for it past its time
		limit := queueWait
		if !next.IsZero() {
			limit = min(limit, wait)
		}
		waited := p.awaitQueue(ctx, limit)
		if !loop.Sleep(ctx, max(wait-waited, 0), next, wake) {
			return
		}
	}
}

// GoLiveDue records the releases prepared ahead whose time came (see confirmDue), makes the other scheduled requests
// live whose time has come (see runSchedule), and returns the next time ahead (zero: there is none).
func (p *Publisher) GoLiveDue(ctx context.Context) (time.Time, error) {
	now := p.now() // a request confirmed is not made live again below
	p.mu.Lock()
	err := p.confirmDue(ctx, now) // live already by the live servers (see upcoming.go)
	p.mu.Unlock()
	if err != nil {
		return time.Time{}, err
	}
	events, err := p.Store.Approvals(ctx)
	if err != nil {
		return time.Time{}, err
	}
	var next time.Time
	var errs []error
	for _, request := range requestsOf(events) {
		if request.State != StateScheduled || p.approving(request.ID) {
			continue
		}
		if request.LiveAt.After(now) {
			if next.IsZero() || request.LiveAt.Before(next) {
				next = request.LiveAt
			}
			continue
		}
		if late := now.Sub(request.LiveAt); late > time.Minute { // the editorial server was away when its time came
			slog.Warn("a scheduled request goes live late", "request", request.ID, "live_at", request.LiveAt,
				"late", late.Round(time.Second))
		}
		p.mu.Lock()
		_, err := p.goLive(ctx, request)
		p.mu.Unlock()
		switch {
		case err == nil, errors.Is(err, ErrPreparing): // it goes once its release is prepared
		case refused(err): // missed (see goLive)
		default:
			errs = append(errs, fmt.Errorf("request %s: %w", request.ID, err))
		}
	}
	return next, errors.Join(errs...)
}

// goLive makes a scheduled request live, the way an approval does (see BeginApprove): laid onto what went live in the
// meantime, and checked as a whole. A request that cannot go live (stale, or refused by the checks) missed its time.
// request is as the log adds it up; p.mu is held.
func (p *Publisher) goLive(ctx context.Context, request *ApprovalRequest) (*Release, error) {
	id := request.ID
	if current, err := p.request(ctx, id); err != nil {
		return nil, err
	} else if current.State != StateScheduled {
		return nil, ErrNotScheduled
	}
	switch {
	case p.approving(id):
		return nil, ErrApproving
	case p.pendingJob(id, KindSubmission) != nil:
		return nil, ErrPreparing
	}
	release, err := p.Store.GetRelease(ctx, id)
	if err != nil {
		return nil, err
	}
	head, err := p.head(ctx)
	if err != nil {
		return nil, err
	}
	live, err := p.rebase(ctx, release, head)
	if err != nil {
		if refused(err) {
			p.miss(ctx, id, err)
		}
		return nil, err
	}
	by, approval, approvedBy := request.By, "", []string(nil)
	if request.Decision != nil && request.Decision.Action == ActionApproved {
		by, approval, approvedBy = request.Decision.By, id, approvers(request, request.Decision.By)
	}
	at := request.LiveAt.UTC().Format(time.RFC3339)
	reason := "scheduled for " + at + ": " + release.Message
	if live.ID != release.ID {
		reason = "scheduled for " + at + " (on top of the live state): " + release.Message
	}
	preparation := &Preparation{
		Kind: KindScheduled, Release: *live, Stored: live.ID == release.ID, Activate: true,
		Activation: Activation{
			By: by, Reason: reason, Approval: approval, Approvers: approvedBy, Scheduled: request.LiveAt.UTC(),
		},
		Record: &ApprovalEvent{Request: id, Action: ActionLive, By: by},
	}
	return live, p.enqueue(ctx, preparation)
}

// refused says whether an error refuses a request to go live for good: it is stale, or what would be live does not
// pass the checks.
func refused(err error) bool {
	var (
		links  *BrokenLinksError
		themes *ThemeError
		sites  *SitesError
	)
	return errors.Is(err, ErrStale) || errors.As(err, &links) || errors.As(err, &themes) || errors.As(err, &sites)
}

// miss records that a scheduled request could not go live at its time, and why.
func (p *Publisher) miss(ctx context.Context, id string, cause error) {
	if request, err := p.request(ctx, id); err != nil || request.State != StateScheduled {
		return // decided already
	}
	slog.Error("a scheduled release missed its time", "request", id, "err", cause)
	scheduledRuns.Add(ctx, 1, metric.WithAttributes(attribute.String("camus.publish.result", "missed")))
	event := ApprovalEvent{Request: id, Action: ActionMissed, At: p.now().UTC(), By: "camus", Note: cause.Error()}
	if err := p.record(ctx, event); err != nil {
		slog.Error("recording a missed time", "request", id, "err", err)
	}
}

// observeLive counts a request that went live at its time, with how late it was, and warns about the requests with a
// time that the release made stale.
func (p *Publisher) observeLive(ctx context.Context, preparation Preparation, activation Activation) {
	if !activation.Scheduled.IsZero() {
		scheduledRuns.Add(ctx, 1, metric.WithAttributes(attribute.String("camus.publish.result", "live")))
		scheduledDelay.Record(ctx, max(activation.At.Sub(activation.Scheduled), 0).Seconds())
	}
	p.warnStale(ctx, &preparation.Release)
}

// warnStale logs the requests with a time that can no longer go live since the release live went live: another release
// with changes to their paths has to be undone, or they scheduled again, before their time.
func (p *Publisher) warnStale(ctx context.Context, live *Release) {
	events, err := p.Store.Approvals(ctx)
	if err != nil {
		return
	}
	now := p.now()
	for _, request := range requestsOf(events) {
		if !request.holds(now) || request.ID == live.ID {
			continue
		}
		release, err := p.release(ctx, request.ID)
		if err != nil {
			continue
		}
		if stale, err := p.stale(ctx, release, live.ID); err == nil && stale {
			slog.Warn("a release that went live keeps a scheduled request from going live at its time",
				"request", request.ID, "live_at", request.LiveAt, "release", live.ID)
		}
	}
}

// hold is a path that a request with a time holds.
type hold struct{ path, request string }

// holding returns the paths that the requests with a time hold now, but those of the requests named in except.
func (p *Publisher) holding(ctx context.Context, except []string) ([]hold, error) {
	events, err := p.Store.Approvals(ctx)
	if err != nil {
		return nil, err
	}
	now := p.now()
	var out []hold
	for _, request := range requestsOf(events) {
		if !request.holds(now) || slices.Contains(except, request.ID) {
			continue
		}
		release, err := p.release(ctx, request.ID)
		if errors.Is(err, ErrReleaseNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		paths := release.Paths
		if len(paths) == 0 { // a request of everything holds what it changes
			if paths, err = p.changedPaths(ctx, release, 0); err != nil {
				return nil, err
			}
		}
		for _, sp := range paths {
			out = append(out, hold{path: sp, request: request.ID})
		}
	}
	return out, nil
}

// apart splits a selection (nil: everything) by what requests hold (see holding): the paths of it that go on (nil for
// everything), and the held paths that lie in them, which keep the state that is live. A selection that lies in held
// paths entirely is refused (HeldError).
func apart(sel []string, holds []hold) ([]string, []string, error) {
	if len(holds) == 0 {
		return sel, nil, nil
	}
	heldBy := func(sp string) string {
		for _, h := range holds {
			if h.path == "/" || within(sp, []string{h.path}) {
				return h.request
			}
		}
		return ""
	}
	if sel == nil {
		for _, h := range holds {
			if h.path == "/" {
				return nil, nil, &HeldError{Requests: []string{h.request}}
			}
		}
	}
	var kept, whole []string
	for _, sp := range sel {
		if by := heldBy(sp); by != "" {
			whole = addOnce(whole, by)
		} else {
			kept = append(kept, sp)
		}
	}
	if sel != nil && len(kept) == 0 {
		return nil, nil, &HeldError{Requests: whole}
	}
	var held []string
	for _, h := range holds {
		if sel == nil || within(h.path, kept) {
			held = addOnce(held, h.path)
		}
	}
	sort.Strings(held)
	return kept, held, nil
}

// narrow lets a release with a time hold no more than the files it changes against the release it was built on: those
// become its paths (see the top of this file). One that changes more than maxHeldFiles keeps the paths that were
// chosen.
func (p *Publisher) narrow(ctx context.Context, release *Release) error {
	if release.Parent == "" {
		return ErrNoBaseRelease // nothing is live that it could be laid onto at its time
	}
	files, err := p.changedPaths(ctx, release, maxHeldFiles)
	switch {
	case errors.Is(err, errTooManyFiles):
		return nil
	case err != nil:
		return err
	case len(files) == 0:
		return ErrNothingToPublish
	case len(files) == 1 && files[0] == "/":
		return ErrNoBaseRelease
	}
	release.Paths = files
	return nil
}

// changedPaths returns the files a release changes against the release it was built on ("/": everything, where that is
// gone); with limit, errTooManyFiles where there are more.
func (p *Publisher) changedPaths(ctx context.Context, release *Release, limit int) ([]string, error) {
	parentRoot := ""
	if release.Parent != "" {
		parent, err := p.release(ctx, release.Parent)
		switch {
		case err == nil:
			parentRoot = parent.Root
		case !errors.Is(err, ErrReleaseNotFound):
			return nil, err
		}
	}
	if parentRoot == "" {
		return []string{"/"}, nil
	}
	var files []string
	err := changedFiles(ctx, p.Store, parentRoot, release.Root, "/", func(fp, _, _ string) error {
		files = append(files, fp)
		if limit > 0 && len(files) > limit {
			return errTooManyFiles
		}
		return nil
	})
	return files, err
}

// heldRequests describes the requests whose changes a publish leaves out (leftOut: request → how many), the soonest
// first.
func (p *Publisher) heldRequests(ctx context.Context, leftOut map[string]int) ([]HeldRequest, error) {
	var out []HeldRequest
	for id, changes := range leftOut {
		request, err := p.request(ctx, id)
		if err != nil {
			return nil, err
		}
		held := HeldRequest{
			ID: id, State: request.State, By: request.By, LiveAt: request.LiveAt, Changes: changes,
		}
		if release, err := p.release(ctx, id); err == nil {
			held.Message = release.Message
		}
		out = append(out, held)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LiveAt.Before(out[j].LiveAt) })
	return out, nil
}
