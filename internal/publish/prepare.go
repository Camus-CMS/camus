package publish

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/camus-cms/camus/internal/audit"
)

// Preparing a release. A publish checks the working tree and takes its content at once (see Begin): what stands in its
// way is said right away. The image variants its pages show are made afterwards, in the background (see variants.go),
// and only then is it a release, which goes live if it was asked to. Until then it is a Preparation, kept in the store:
// the garbage collection keeps what it wrote, and an editorial server that starts again takes it up (Start).
//
// Preparations run one after another, in the order they were begun. Each builds on the one before it that goes live
// (see head): a second publish while the first is being prepared does not undo it, and a partial publish lays its
// paths onto what the first makes live. A preparation goes live only onto the release it was built on; if another one
// went live in between (an emergency, a rollback, a preparation before it that failed), it fails with ErrConflict and
// has to be published again.

// The kinds of preparation (Preparation.Kind).
const (
	KindPublish    = "publish"    // a publish, live at once or not
	KindSubmission = "submission" // changes submitted for approval (see Submit)
	KindApproval   = "approval"   // an approved request going live (see Approve)
	KindScheduled  = "scheduled"  // a request going live at its time (see schedule.go)
	KindSearch     = "search"     // the content of the release before, its search read again (see RebuildSearch)
	KindHTML       = "html"       // the content of the release before, its HTML renewed (see RenewHTML)
	KindUpcoming   = "upcoming"   // a request with a time, prepared before it (see upcoming.go)
)

// Preparation is a release on its way (see the top of this file).
type Preparation struct {
	Kind    string  `json:"kind"`
	Release Release `json:"release"` // what it becomes; its variants are added by the preparation
	// Stored: the release is written already, nothing is to be made; it only waits for its turn to go live (an
	// approval that needs no rebase).
	Stored bool `json:"stored,omitempty"`
	// Activate: it goes live once prepared, recorded as Activation says (its release and its time are set then).
	Activate   bool       `json:"activate,omitempty"`
	Activation Activation `json:"activation"`
	// Record is the event of the approval log that it going live records (the approval, see Approve; that it went
	// live at its time, see schedule.go); it is appended once it is live.
	Record *ApprovalEvent `json:"record,omitempty"`
	// LiveAt: the release of a request that needs no approval, only its time (see BeginSchedule): when it goes live.
	LiveAt time.Time `json:"live_at,omitzero"`
	// After: a release prepared ahead (KindUpcoming, see upcoming.go) goes live onto this one ("": onto none).
	After string `json:"after,omitempty"`
}

// The states of a preparation (PreparationStatus.State).
const (
	StateWaiting   = "waiting"   // another one goes first
	StatePreparing = "preparing" // its variants are being made
	StateDone      = "done"
	StateFailed    = "failed"
)

// PreparationStatus is what the editorial UI shows of a preparation.
type PreparationStatus struct {
	ID       string    `json:"id"` // of the release it becomes
	Kind     string    `json:"kind"`
	Author   string    `json:"author,omitempty"`
	Message  string    `json:"message,omitempty"`
	At       time.Time `json:"at"`
	Activate bool      `json:"activate,omitempty"`
	Request  string    `json:"request,omitempty"` // an approval, or a request at its time: the request it makes live
	LiveAt   time.Time `json:"live_at,omitzero"`  // a schedule: when it goes live (see Preparation.LiveAt)
	State    string    `json:"state"`
	Progress Progress  `json:"progress"`
	Error    string    `json:"error,omitempty"`
	// Paths are those of the release where it publishes only some (see Release.Paths): the editorial API shows a
	// preparation only to who sees some of them.
	Paths []string `json:"-"`
}

// ErrPreparationNotFound says there is no preparation and no release of that ID.
var ErrPreparationNotFound = errors.New("no such preparation")

// keepFinished is how many finished preparations stay to be asked about (see Publisher.Preparation).
const keepFinished = 50

// preparationQueue holds the preparations of a publisher: waiting and running ones in their order, and the last
// finished ones.
type preparationQueue struct {
	mu       sync.Mutex
	ctx      context.Context // of the worker; nil until Start or the first preparation
	jobs     []*job
	running  bool
	finished []*job
}

// job is a preparation in the queue: its record, how far it is, and once done what it gave.
type job struct {
	preparation Preparation
	status      PreparationStatus
	done        chan struct{}
	release     *Release
	err         error
	// asked links the trace of preparing to that of the request that asked for it (none for one an earlier run left).
	asked trace.Link
	// actor and request are who asked for it and in which request (see package audit): the audit events of preparing
	// name them. One an earlier run left is prepared by the server.
	actor   audit.Actor
	request string
}

func newJob(preparation Preparation) *job {
	release := preparation.Release
	status := PreparationStatus{
		ID: release.ID, Kind: preparation.Kind, Author: release.Author, Message: release.Message,
		At: release.CreatedAt, Activate: preparation.Activate, LiveAt: preparation.LiveAt, State: StateWaiting,
		Paths: release.Paths,
	}
	if preparation.Record != nil {
		status.Request, status.Author = preparation.Record.Request, preparation.Record.By
	}
	return &job{preparation: preparation, status: status, done: make(chan struct{})}
}

// Start lets the preparations run with ctx (until it ends) and takes up those an earlier run left in the store, and
// makes the requests with a time live when it comes (see schedule.go), those whose time passed while the server was
// away at once. The editorial server calls it once; without it the first preparation starts them, on a context of its
// own, and nothing goes live at its time.
func (p *Publisher) Start(ctx context.Context) error {
	preparations, err := p.Store.Preparations(ctx)
	if err != nil {
		return err
	}
	queue := &p.queue
	queue.mu.Lock()
	queue.ctx = ctx
	for _, preparation := range preparations {
		known := func(j *job) bool { return j.preparation.Release.ID == preparation.Release.ID }
		if !slices.ContainsFunc(queue.jobs, known) {
			queue.jobs = append(queue.jobs, newJob(preparation))
			preparationsQueued.Add(ctx, 1)
		}
	}
	queue.mu.Unlock()
	countFromZero(ctx)
	p.kick()
	p.background.Go(func() { p.runSchedule(ctx) })
	return nil
}

// Stopped returns once the work in the background has stopped, after the context of Start (or of the first
// preparation) ended: what was being prepared stays in the store for the next start. Another editorial server may only
// begin on the same store then (see package leader).
func (p *Publisher) Stopped() { p.background.Wait() }

// enqueue records a preparation in the store and puts it at the end of the queue.
func (p *Publisher) enqueue(ctx context.Context, preparation *Preparation) error {
	if err := p.Store.PutPreparation(ctx, preparation); err != nil {
		return err
	}
	queue := &p.queue
	queue.mu.Lock()
	id := preparation.Release.ID
	queue.finished = slices.DeleteFunc(queue.finished, func(j *job) bool { return j.status.ID == id })
	queued := newJob(*preparation)
	queued.asked = trace.LinkFromContext(ctx)
	queued.actor, queued.request = audit.ActorFrom(ctx), audit.RequestFrom(ctx)
	queue.jobs = append(queue.jobs, queued)
	queue.mu.Unlock()
	preparationsQueued.Add(ctx, 1)
	if preparation.Activate && p.Ahead { // it goes live before the upcoming releases (see upcoming.go)
		p.dropAhead(ctx)
	}
	p.kick()
	return nil
}

// kick starts the worker unless it runs.
func (p *Publisher) kick() {
	queue := &p.queue
	queue.mu.Lock()
	defer queue.mu.Unlock()
	if queue.running || len(queue.jobs) == 0 {
		return
	}
	if queue.ctx == nil {
		queue.ctx = context.Background()
	}
	queue.running = true
	ctx := queue.ctx
	p.background.Go(func() { p.work(ctx) })
}

// work runs the preparations one after another until there are none left, or ctx ends: then the rest stay in the store
// for the next start.
func (p *Publisher) work(ctx context.Context) {
	queue := &p.queue
	for {
		queue.mu.Lock()
		if len(queue.jobs) == 0 || ctx.Err() != nil {
			queue.running = false
			queue.mu.Unlock()
			return
		}
		current := queue.jobs[0]
		current.status.State = StatePreparing
		queue.mu.Unlock()

		began := time.Now()
		release, err := p.prepare(ctx, current)
		if ctx.Err() != nil {
			queue.mu.Lock()
			queue.running = false
			queue.mu.Unlock()
			return
		}
		result := "ok"
		if err != nil {
			p.failed(ctx, current, err)
			result = "failed"
		}
		preparationsQueued.Add(ctx, -1)
		attrs := metric.WithAttributes(attribute.String("camus.publish.kind", current.preparation.Kind),
			attribute.String("camus.publish.result", result))
		preparations.Add(ctx, 1, attrs)
		preparationDuration.Record(ctx, time.Since(began).Seconds(), attrs)
		queue.mu.Lock()
		queue.jobs = queue.jobs[1:]
		current.release, current.err = release, err
		current.status.State = StateDone
		if err != nil {
			current.status.State, current.status.Error = StateFailed, err.Error()
		}
		queue.finished = append(queue.finished, current)
		if len(queue.finished) > keepFinished {
			queue.finished = queue.finished[len(queue.finished)-keepFinished:]
		}
		close(current.done)
		queue.mu.Unlock()
		p.wakeSchedule() // a request whose time came may have waited for its release
	}
}

// prepare makes the variants of the release of a job, writes it and makes it live if it was asked to.
func (p *Publisher) prepare(ctx context.Context, current *job) (_ *Release, err error) {
	preparation := current.preparation
	if current.request != "" {
		ctx = audit.WithRequest(audit.WithActor(ctx, current.actor), current.request)
	}
	ctx, span := tracer.Start(ctx, "prepare release", trace.WithLinks(current.asked), trace.WithAttributes(
		attribute.String("camus.release", preparation.Release.ID),
		attribute.String("camus.publish.kind", preparation.Kind),
	))
	defer func() {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		span.End()
	}()
	release := preparation.Release
	if stored, err := p.Store.GetRelease(ctx, release.ID); err == nil {
		release = *stored // written already: an approval that waited for its turn, or one another run finished
	} else if !errors.Is(err, ErrReleaseNotFound) {
		return nil, err
	} else {
		base := p.parentOf(ctx, release.Parent)
		progress := func(progress Progress) {
			p.queue.mu.Lock()
			current.status.Progress = progress
			p.queue.mu.Unlock()
		}
		searchBase := base
		if preparation.Kind == KindSearch {
			searchBase = nil // every site is read again
		}
		if err := p.makeSearch(ctx, &release, searchBase, progress); err != nil {
			return nil, fmt.Errorf("making the search index: %w", err)
		}
		shown, err := p.makeHTML(ctx, &release, base, progress) // after the search: the pages show its form
		if err != nil {
			return nil, fmt.Errorf("rendering the HTML of the pages: %w", err)
		}
		if err := p.makeVariants(ctx, &release, base, shown, progress); err != nil {
			return nil, fmt.Errorf("making the image variants: %w", err)
		}
		if err := p.Store.PutRelease(ctx, &release); err != nil {
			return nil, err
		}
	}
	if preparation.Activate {
		if err := p.activatePrepared(ctx, preparation, &release); err != nil {
			return nil, err
		}
	}
	if preparation.Kind == KindUpcoming {
		if err := p.addUpcoming(ctx, preparation, &release); err != nil {
			return nil, err
		}
	}
	return &release, p.Store.DeletePreparation(ctx, release.ID)
}

// activatePrepared makes a prepared release live, if the release it was built on is live still, and records the
// approval (or the time) that made it live; a direct publish closes the requests whose content it made live (see
// settleLive).
func (p *Publisher) activatePrepared(ctx context.Context, preparation Preparation, release *Release) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.confirmDue(ctx, p.now()); err != nil {
		return err
	}
	activeID, err := p.activeID(ctx)
	if err != nil {
		return err
	}
	if activeID != release.ID { // live already: another run of the editorial server finished it
		if baseID, err := p.baseID(ctx); err != nil {
			return err
		} else if baseID != release.Parent {
			return ErrConflict
		}
		activation := preparation.Activation
		activation.ReleaseID, activation.At = release.ID, p.now().UTC()
		if err := p.stampTimes(ctx, &activation, release); err != nil {
			return err
		}
		if err := p.Store.Activate(ctx, activation); err != nil {
			return err
		}
		p.activated(ctx, activation)
		p.observeLive(ctx, preparation, activation)
		p.wentLive(ctx, release)
	}
	if preparation.Record == nil {
		p.settle(ctx, release, preparation.Activation.By)
		return nil
	}
	request, err := p.request(ctx, preparation.Record.Request)
	if err != nil || !request.waits() {
		return err // recorded already
	}
	event := *preparation.Record
	event.At, event.Release = p.now().UTC(), release.ID
	return p.record(ctx, event)
}

// settle closes the requests whose content the release made live without an approval (see settleLive). The release is
// live already: a failure only leaves them waiting, stale, and is logged.
func (p *Publisher) settle(ctx context.Context, live *Release, by string) {
	if err := p.settleLive(ctx, live, by); err != nil {
		slog.Error("closing the requests a release made live", "release", live.ID, "err", err)
	}
}

// failed ends a preparation that failed: its record goes (the garbage collection takes what it wrote), a request for
// approval whose release cannot be made is withdrawn, and a request whose time came missed it (see schedule.go).
func (p *Publisher) failed(ctx context.Context, current *job, cause error) {
	preparation := current.preparation
	id := preparation.Release.ID
	slog.Error("preparing a release failed", "release", id, "kind", preparation.Kind, "err", cause)
	if err := p.Store.DeletePreparation(ctx, id); err != nil {
		slog.Error("removing a preparation", "release", id, "err", err)
	}
	if preparation.Kind == KindScheduled && preparation.Record != nil {
		p.miss(ctx, preparation.Record.Request, cause)
		return
	}
	if preparation.Kind != KindSubmission {
		return
	}
	if _, err := p.Store.GetRelease(ctx, id); err == nil {
		return // the release is there: the request can be decided
	}
	if request, err := p.request(ctx, id); err == nil && request.State == StatePending {
		event := ApprovalEvent{
			Request: id, Action: ActionWithdrawn, At: p.now().UTC(), By: "camus",
			Note: "the release could not be prepared: " + cause.Error(),
		}
		if err := p.record(ctx, event); err != nil {
			slog.Error("withdrawing a request", "request", id, "err", err)
		}
	}
}

// Wait waits until the preparation id is done and returns its release (live, if it was asked to), or why it failed.
// For a release that is written already it returns that at once.
func (p *Publisher) Wait(ctx context.Context, id string) (*Release, error) {
	queue := &p.queue
	queue.mu.Lock()
	current := queue.find(id)
	queue.mu.Unlock()
	if current == nil {
		release, err := p.Store.GetRelease(ctx, id)
		if errors.Is(err, ErrReleaseNotFound) {
			return nil, ErrPreparationNotFound
		}
		return release, err
	}
	select {
	case <-current.done:
		return current.release, current.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// find returns the job of the release id: waiting, running or finished (queue.mu is held).
func (q *preparationQueue) find(id string) *job {
	for _, j := range q.jobs {
		if j.status.ID == id {
			return j
		}
	}
	for _, j := range slices.Backward(q.finished) {
		if j.status.ID == id {
			return j
		}
	}
	return nil
}

// Preparations returns the preparations that wait or run, in their order, and the finished ones since the start of the
// server, the newest last.
func (p *Publisher) Preparations() []PreparationStatus {
	queue := &p.queue
	queue.mu.Lock()
	defer queue.mu.Unlock()
	out := make([]PreparationStatus, 0, len(queue.finished)+len(queue.jobs))
	for _, j := range queue.finished {
		out = append(out, j.status)
	}
	for _, j := range queue.jobs {
		out = append(out, j.status)
	}
	return out
}

// Preparation returns the state of the preparation of the release id.
func (p *Publisher) Preparation(id string) (PreparationStatus, bool) {
	queue := &p.queue
	queue.mu.Lock()
	defer queue.mu.Unlock()
	if j := queue.find(id); j != nil {
		return j.status, true
	}
	return PreparationStatus{}, false
}

// pendingJob returns the preparation of the kind for the release id that waits or runs (queue.mu is not held).
func (p *Publisher) pendingJob(id, kind string) *Preparation {
	queue := &p.queue
	queue.mu.Lock()
	defer queue.mu.Unlock()
	for _, j := range queue.jobs {
		if j.preparation.Release.ID == id && j.preparation.Kind == kind {
			preparation := j.preparation
			return &preparation
		}
	}
	return nil
}

// approving reports whether the request id is on its way live: its approval (or its time) waits or runs. Its release
// being prepared ahead (KindUpcoming) is not: the request may still be moved, withdrawn or made live at once, which
// leaves that release behind (see addUpcoming), and its time still counts for the schedule.
func (p *Publisher) approving(id string) bool {
	queue := &p.queue
	queue.mu.Lock()
	defer queue.mu.Unlock()
	return slices.ContainsFunc(queue.jobs, func(j *job) bool {
		return j.preparation.Kind != KindUpcoming && j.preparation.Record != nil && j.preparation.Record.Request == id
	})
}

// head returns the release the next publish builds on: the last one in the queue that goes live, else the active one
// (nil while nothing is live). That of the queue may not be written yet; its content is.
func (p *Publisher) head(ctx context.Context) (*Release, error) {
	release, _, err := p.headOf(ctx)
	return release, err
}

// headOf is head, and whether that release is still being prepared.
func (p *Publisher) headOf(ctx context.Context) (release *Release, preparing bool, err error) {
	if release := p.preparing(); release != nil {
		return release, true, nil
	}
	release, err = p.liveRelease(ctx)
	return release, false, err
}

// liveRelease returns the release a new one is built on where none is being prepared: the active release (nil while
// nothing is live). With a Sealer, it is what the live servers serve (see server.ActiveSource): the release of the
// active activation where its seal checks with it (see ReleaseOf), and where that activation is earlier than the last
// of the history whose seal checks (see LastSealed, PutBack), that one's; ErrUnsealed where a later one's seal does
// not check, and nothing while none ever did. Whoever can write the release store but cannot seal would otherwise have
// the editorial server build on what they wrote, and seal the release it built as its own: the content of the sites a
// publish leaves as they are live, the HTML, the variants and the search it carries over (see prepare), the content of
// the release whose HTML it renews (see RenewHTML). The release it checked for an activation it keeps for the next
// build on the same one.
func (p *Publisher) liveRelease(ctx context.Context) (*Release, error) {
	live, _, err := p.live(ctx)
	if err != nil || live == nil {
		return nil, err
	}
	if p.Sealer == nil {
		return p.Store.GetRelease(ctx, live.ReleaseID)
	}
	p.lmu.Lock()
	defer p.lmu.Unlock()
	if p.taken != nil && p.taken.Is(live) {
		return p.takenRelease, nil
	}
	last, release, err := LastSealed(ctx, p.Store, p.Sealer)
	if err != nil {
		return nil, err
	}
	if last == nil || !live.Is(last) && !PutBack(live, last) {
		release, err = ReleaseOf(ctx, p.Store, p.Sealer, *live)
		switch {
		case errors.Is(err, ErrUnsealed) && last == nil:
			return nil, nil // none was ever sealed: the live servers serve nothing yet, and nothing is built on
		case err != nil:
			return nil, err
		}
	}
	p.taken, p.takenRelease = live, release
	return release, nil
}

// baseID returns the ID of the release a new one is built on now ("" while there is none): with a Sealer, the one
// liveRelease returns, which may be another than the active one; the active one's otherwise.
func (p *Publisher) baseID(ctx context.Context) (string, error) {
	if p.Sealer == nil {
		return p.activeID(ctx)
	}
	release, err := p.liveRelease(ctx)
	if err != nil || release == nil {
		return "", err
	}
	return release.ID, nil
}

// parentOf returns the release a preparation builds on, whose HTML, variants and search it carries over for what did
// not change (nil: it makes them all anew). With a Sealer, only the one liveRelease returns: a parent that is no longer
// live, or that the release store holds past the seals, is not taken.
func (p *Publisher) parentOf(ctx context.Context, id string) *Release {
	if id == "" {
		return nil
	}
	if p.Sealer == nil {
		parent, err := p.Store.GetRelease(ctx, id)
		if err != nil {
			return nil
		}
		return parent
	}
	live, err := p.liveRelease(ctx)
	if err != nil || live == nil || live.ID != id {
		return nil
	}
	return live
}

// preparing returns the last release in the queue that goes live (nil: none).
func (p *Publisher) preparing() *Release {
	queue := &p.queue
	queue.mu.Lock()
	defer queue.mu.Unlock()
	for _, j := range slices.Backward(queue.jobs) {
		if j.preparation.Activate {
			release := j.preparation.Release
			return &release
		}
	}
	return nil
}

// release returns the release id, written already or still being prepared.
func (p *Publisher) release(ctx context.Context, id string) (*Release, error) {
	release, err := p.Store.GetRelease(ctx, id)
	if !errors.Is(err, ErrReleaseNotFound) {
		return release, err
	}
	queue := &p.queue
	queue.mu.Lock()
	defer queue.mu.Unlock()
	for _, j := range queue.jobs {
		if j.preparation.Release.ID == id {
			release := j.preparation.Release
			return &release, nil
		}
	}
	return nil, ErrReleaseNotFound
}
