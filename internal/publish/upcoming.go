package publish

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"time"
)

// Releases prepared before their time. Where the editorial server may sleep (a platform that stops it while nobody
// uses it, see alarm), a request with a time would go live only at the next wake after its time. So the editorial
// server prepares the release of the next requests with a time (keepUpcoming) as it would at their time: laid onto
// what is live, checked, its HTML, search and variants made. It keeps it in the store as Upcoming, beside the release
// it builds on, and the live servers make it live at its time themselves (Due): the first request after it gets it.
// The checks of the plugins run while it is prepared, not at its time.
//
// The editorial server records it afterwards (confirmDue), at its next round, at the time it went live: then the
// activation is in the history, and what follows an activation happens (the notices, the plugins, the announcements to
// the subscribers, the purge of a CDN by a plugin). Before it makes another release live, it records the ones whose
// time came, so the history keeps its order and nothing goes live onto a release the live servers left.
//
// An upcoming release goes live only onto the one it was built on (After): one that went live in the meantime leaves
// it behind, and the editorial server prepares it anew. A publish that goes live while it is on its way takes the
// upcoming ones whose time has not come off (dropAhead): at their time the editorial server, which runs then, makes
// them live onto it, as without them. What happens to its request (withdrawn, given another time) takes it off at once
// (dropRequest), before the editorial server may sleep; once its time came, the request is live and stays so. Where a
// program seals the activations (see Sealer), nothing is prepared ahead: the seal names an activation the editorial
// server makes.

// Upcoming is a release prepared to go live at a time (see the top of this file).
type Upcoming struct {
	// Activation is the activation as it goes live: At is its time, which Scheduled names as well, and Times holds the
	// times of its files as of then.
	Activation
	// After is the release it goes live onto: while another is live, it does not go live.
	After string `json:"after"`
	// Request is the request with a time whose release it makes live.
	Request string `json:"request"`
}

// aheadFor is how long before its time a request is prepared: a day, so that one scheduled for later is not prepared
// anew whenever something else goes live before it, and an editorial server woken once an hour has it ready in time.
const aheadFor = 24 * time.Hour

// queueWait is how long a round of the schedule waits at most for the releases being prepared (see runSchedule): a
// platform that gives a server its CPU only while it answers (Cloud Run) gives it to them while the wake lasts, which
// ends after 2 minutes.
const queueWait = 100 * time.Second

// ErrSealedAhead refuses releases prepared ahead where the activations are sealed (see Sealer).
var ErrSealedAhead = errors.New("where the activations are sealed, no release is prepared before its time")

// Due returns the activation that is live at now: of the upcoming releases in the chain that begins at active (see
// chainOf), the last one whose time came, else active (nil: nothing is live). next is the time of the first one of the
// chain still to come (zero: none).
func Due(active *Activation, upcoming []Upcoming, now time.Time) (live *Activation, next time.Time) {
	live = active
	for _, entry := range chainOf(active, upcoming) {
		if entry.At.After(now) {
			return live, entry.At
		}
		live = &entry.Activation
	}
	return live, time.Time{}
}

// chainOf returns the upcoming releases that go live one onto the other from active (nil: nothing is live), in their
// order: one that is the active one already (recorded meanwhile) is passed over, and the first that goes live onto
// another release ends the chain.
func chainOf(active *Activation, upcoming []Upcoming) []Upcoming {
	var chain []Upcoming
	current := idOf(active)
	for _, entry := range upcoming {
		if active != nil && len(chain) == 0 && entry.ReleaseID == active.ReleaseID && entry.At.Equal(active.At) {
			continue
		}
		if entry.After != current {
			break
		}
		chain = append(chain, entry)
		current = entry.ReleaseID
	}
	return chain
}

// dueChain splits the chain of the upcoming releases from active (see chainOf) at now: those whose time came, which are
// live, and the rest.
func dueChain(active *Activation, upcoming []Upcoming, now time.Time) (due, rest []Upcoming) {
	chain := chainOf(active, upcoming)
	for i, entry := range chain {
		if entry.At.After(now) {
			return chain[:i], chain[i:]
		}
	}
	return chain, nil
}

// lastOf returns the activation the chain ends with, active where it is empty.
func lastOf(active *Activation, chain []Upcoming) *Activation {
	if len(chain) == 0 {
		return active
	}
	return &chain[len(chain)-1].Activation
}

// idOf returns the release of an activation, "" for none.
func idOf(activation *Activation) string {
	if activation == nil {
		return ""
	}
	return activation.ReleaseID
}

// stored returns the activation the store holds as the active one (nil: none) and the upcoming releases.
func (p *Publisher) stored(ctx context.Context) (*Activation, []Upcoming, error) {
	active, err := p.Store.Active(ctx)
	switch {
	case errors.Is(err, ErrNoActive):
		active = nil
	case err != nil:
		return nil, nil, err
	}
	upcoming, err := p.Store.Upcoming(ctx)
	if err != nil {
		return nil, nil, err
	}
	return active, upcoming, nil
}

// live returns the activation that is live now, the upcoming releases included (see Due; nil: nothing is), and the
// upcoming releases.
func (p *Publisher) live(ctx context.Context) (*Activation, []Upcoming, error) {
	active, upcoming, err := p.stored(ctx)
	if err != nil {
		return nil, nil, err
	}
	live, _ := Due(active, upcoming, p.now())
	return live, upcoming, nil
}

// setUpcoming writes the upcoming releases where they changed and tells UpcomingChanged of it, with the release live
// now by them and the active one (active). p.amu is held.
func (p *Publisher) setUpcoming(ctx context.Context, active *Activation, before, after []Upcoming) error {
	if slices.EqualFunc(before, after, func(a, b Upcoming) bool {
		return a.Activation.Is(&b.Activation) && a.After == b.After && a.Request == b.Request
	}) {
		return nil
	}
	if err := p.Store.SetUpcoming(ctx, after); err != nil {
		return err
	}
	if p.UpcomingChanged != nil {
		live, _ := Due(active, after, p.now())
		p.UpcomingChanged(ctx, idOf(live))
	}
	return nil
}

// confirmDue records the upcoming releases whose time came by now (see the top of this file): each goes into the
// history at its time, its request is live, and what follows an activation happens. p.mu is held.
func (p *Publisher) confirmDue(ctx context.Context, now time.Time) error {
	p.amu.Lock()
	defer p.amu.Unlock()
	active, upcoming, err := p.stored(ctx)
	if err != nil || len(upcoming) == 0 {
		return err
	}
	due, rest := dueChain(active, upcoming, now)
	if !p.Ahead { // prepared before, where nothing is any more: the rest go live at their times as without
		rest = nil
	}
	for _, entry := range due {
		release, err := p.Store.GetRelease(ctx, entry.ReleaseID)
		if err != nil {
			return err
		}
		if err := p.Store.Activate(ctx, entry.Activation); err != nil {
			return err
		}
		p.activated(ctx, entry.Activation)
		p.observeLive(ctx, Preparation{Kind: KindUpcoming, Release: *release}, entry.Activation)
		p.wentLive(ctx, release)
		if request, err := p.request(ctx, entry.Request); err == nil && request.waits() {
			event := ApprovalEvent{
				Request: entry.Request, Action: ActionLive, By: entry.By, At: p.now().UTC(), Release: release.ID,
			}
			if err := p.record(ctx, event); err != nil {
				slog.Error("recording a release that went live at its time", "request", entry.Request, "err", err)
			}
		}
	}
	return p.setUpcoming(ctx, lastOf(active, due), upcoming, rest)
}

// dropRequest takes the upcoming release of a request off, and those after it, whose time has not come: something
// happened to the request (see record), which the next round of the schedule prepares anew if it still waits for its
// time. p.amu is not held.
func (p *Publisher) dropRequest(ctx context.Context, request string) {
	p.amu.Lock()
	defer p.amu.Unlock()
	active, upcoming, err := p.stored(ctx)
	if err != nil {
		slog.Error("reading the releases prepared ahead", "err", err)
		return
	}
	due, rest := dueChain(active, upcoming, p.now())
	keep := slices.Clone(due)
	for _, entry := range rest {
		if entry.Request == request {
			break
		}
		keep = append(keep, entry)
	}
	if err := p.setUpcoming(ctx, active, upcoming, keep); err != nil {
		slog.Error("taking off a release prepared ahead", "request", request, "err", err)
	}
}

// dropAhead takes the upcoming releases whose time has not come off, as a release goes live before them (see the top
// of this file); those whose time came stay, as they are live.
func (p *Publisher) dropAhead(ctx context.Context) {
	p.amu.Lock()
	defer p.amu.Unlock()
	active, upcoming, err := p.stored(ctx)
	if err != nil {
		slog.Error("reading the releases prepared ahead", "err", err)
		return
	}
	due, _ := dueChain(active, upcoming, p.now())
	if err := p.setUpcoming(ctx, active, upcoming, due); err != nil {
		slog.Error("taking off the releases prepared ahead", "err", err)
	}
}

// keepUpcoming keeps the releases of the requests with a time within aheadFor prepared (see the top of this file), in
// the order of their times, each onto the one before it. The upcoming ones that still fit stay; the first request
// without one gets its release prepared, and the next follows once it is (see addUpcoming). Nothing is prepared while a
// release that goes live is (see dropAhead), nor where the Publisher does not prepare ahead.
func (p *Publisher) keepUpcoming(ctx context.Context) error {
	if !p.Ahead || p.queuedKind(KindUpcoming) {
		return nil
	}
	events, err := p.Store.Approvals(ctx)
	if err != nil {
		return err
	}
	now := p.now()
	var requests []*ApprovalRequest
	for _, request := range requestsOf(events) {
		if request.State == StateScheduled && request.LiveAt.After(now) && !request.LiveAt.After(now.Add(aheadFor)) &&
			!p.approving(request.ID) && p.pendingJob(request.ID, KindSubmission) == nil {
			requests = append(requests, request)
		}
	}
	slices.SortStableFunc(requests, func(a, b *ApprovalRequest) int { return a.LiveAt.Compare(b.LiveAt) })

	p.amu.Lock()
	defer p.amu.Unlock()
	if p.preparing() != nil { // under amu: a release that goes live takes them off after it is queued (see enqueue)
		return nil
	}
	active, upcoming, err := p.stored(ctx)
	if err != nil {
		return err
	}
	due, rest := dueChain(active, upcoming, now)
	keep := slices.Clone(due)
	waiting := map[string]bool{}
	for _, request := range requests {
		waiting[request.ID] = true
	}
	maps.DeleteFunc(p.aheadFailed, func(id, _ string) bool { return !waiting[id] })
	for _, request := range requests {
		base := lastOf(active, keep)
		if onto, failed := p.aheadFailed[request.ID]; failed && onto == idOf(base) {
			continue // it could not go live onto it (see prepareAhead); at its time it tries again
		}
		if len(rest) > 0 && rest[0].Request == request.ID && rest[0].After == idOf(base) &&
			rest[0].At.Equal(request.LiveAt) {
			keep, rest = append(keep, rest[0]), rest[1:]
			continue
		}
		if err := p.setUpcoming(ctx, active, upcoming, keep); err != nil {
			return err
		}
		return p.prepareAhead(ctx, request, base)
	}
	return p.setUpcoming(ctx, active, upcoming, keep)
}

// prepareAhead begins the preparation of the release of a request with a time onto the release of base (nil: nothing
// is live), as it would go live at its time (see goLive). A request that cannot go live onto it (stale, refused by the
// checks, or a check that failed) is left until another release is live, and the next one is prepared: at its time it
// goes live as without being prepared ahead, or misses it. p.amu is held.
func (p *Publisher) prepareAhead(ctx context.Context, request *ApprovalRequest, base *Activation) error {
	release, err := p.Store.GetRelease(ctx, request.ID)
	if err != nil {
		return err
	}
	var onto *Release
	if base != nil {
		if onto, err = p.Store.GetRelease(ctx, base.ReleaseID); err != nil {
			return err
		}
	}
	live, err := p.rebase(ctx, release, onto)
	if err != nil {
		if p.aheadFailed == nil {
			p.aheadFailed = map[string]string{}
		}
		p.aheadFailed[request.ID] = idOf(base)
		slog.Warn("a release with a time cannot be prepared before it", "request", request.ID, "err", err)
		return nil
	}
	by, approval, approvedBy := request.By, "", []string(nil)
	if request.Decision != nil && request.Decision.Action == ActionApproved {
		by, approval, approvedBy = request.Decision.By, request.ID, approvers(request, request.Decision.By)
	}
	at := request.LiveAt.UTC()
	reason := "scheduled for " + at.Format(time.RFC3339) + ": " + release.Message
	if live.ID != release.ID {
		reason = "scheduled for " + at.Format(time.RFC3339) + " (on top of the live state): " + release.Message
	}
	preparation := &Preparation{
		Kind: KindUpcoming, Release: *live, Stored: live.ID == release.ID, After: idOf(base),
		Activation: Activation{
			At: at, By: by, Reason: reason, Approval: approval, Approvers: approvedBy, Scheduled: at,
		},
		Record: &ApprovalEvent{Request: request.ID, Action: ActionLive, By: by},
	}
	return p.enqueue(ctx, preparation)
}

// addUpcoming adds a release prepared ahead to the upcoming ones, if its request still waits for the time it was
// prepared for, what it builds on is still the end of their chain and no release goes live before it; otherwise it is
// left, and the next round prepares it anew. The times of its files are those of its time, against the release it goes
// live onto.
func (p *Publisher) addUpcoming(ctx context.Context, preparation Preparation, release *Release) error {
	if preparation.Record == nil {
		return nil
	}
	p.amu.Lock()
	defer p.amu.Unlock()
	if p.preparing() != nil { // under amu: a release that goes live takes them off after it is queued (see enqueue)
		return nil
	}
	// moved or withdrawn while it was prepared: under amu, as what happens to a request takes its release off under it
	// after it is recorded (see record)
	request, err := p.request(ctx, preparation.Record.Request)
	if errors.Is(err, ErrRequestNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if request.State != StateScheduled || !request.LiveAt.Equal(preparation.Activation.Scheduled) {
		return nil
	}
	active, upcoming, err := p.stored(ctx)
	if err != nil {
		return err
	}
	chain := chainOf(active, upcoming)
	base := lastOf(active, chain)
	if idOf(base) != preparation.After {
		return nil
	}
	activation := preparation.Activation
	activation.ReleaseID = release.ID
	if err := p.stampTimesOn(ctx, &activation, release, base); err != nil {
		return err
	}
	entry := Upcoming{Activation: activation, After: preparation.After, Request: preparation.Record.Request}
	return p.setUpcoming(ctx, active, upcoming, append(slices.Clone(chain), entry))
}

// queuedKind reports whether a preparation of the kind waits or runs.
func (p *Publisher) queuedKind(kind string) bool {
	queue := &p.queue
	queue.mu.Lock()
	defer queue.mu.Unlock()
	return slices.ContainsFunc(queue.jobs, func(j *job) bool { return j.preparation.Kind == kind })
}

// awaitQueue waits while releases are being prepared, limit at most, and returns how long it waited.
func (p *Publisher) awaitQueue(ctx context.Context, limit time.Duration) time.Duration {
	began := time.Now()
	for {
		queue := &p.queue
		queue.mu.Lock()
		busy := len(queue.jobs) > 0
		queue.mu.Unlock()
		waited := time.Since(began)
		if !busy || waited >= limit {
			return waited
		}
		timer := time.NewTimer(min(250*time.Millisecond, limit-waited))
		select {
		case <-ctx.Done():
			timer.Stop()
			return time.Since(began)
		case <-timer.C:
		}
	}
}
