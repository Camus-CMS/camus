// Package leader lets several replicas of the editorial server run on the same storage, of which one works: active and
// passive. A Lease of Kubernetes (coordination.k8s.io/v1) decides which one (New), or an object in a bucket where the
// storage lies in one (InBucket). The leader renews it every few seconds and, in Kubernetes, points the Service of the
// editorial server at itself (Announce); the others stand by and take the lease over when it runs out, or at once when
// the leader hands it on (Release).
//
// On a platform that starts a replica where it likes (Cloud Run, Container Apps, Fly.io), a new one comes on every
// deploy while the old one still runs, and the platform, not a Service, sends the requests to either. There the
// replica that gets them asks for the lease (Want, which the lease shows as waiting), and the leader hands it on once
// it has had no request for a while (HandOver): the replica the editors reach is the one that works. A leader that has
// had none for longer rests (RestAfter): it writes the lease seldom, as a bucket bills every write.
//
// The editorial server keeps its locks in the process (saving, publishing, see "Active/passive" in
// docs/OPERATIONS.md), so two must never work on the same storage at once. Hence the times: a leader that could
// not renew the lease for Deadline gives up and stops at once (Lost); a standby takes the lease only when it saw it
// unchanged for Duration, which is longer. A leader cut off from the API server is gone before another one begins. As
// in client-go, with which Kubernetes' own controllers elect their leaders, a replica goes by its own clock (when it
// saw the lease change), not by the times in the lease: the clocks of the nodes need not agree.
package leader

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/telemetry"
)

// The times of the election, those of client-go.
const (
	Duration = 15 * time.Second // a standby takes the lease when it saw it unchanged this long
	Deadline = 10 * time.Second // a leader gives up when it could not renew the lease this long
	Retry    = 2 * time.Second  // how often a leader renews the lease, and a standby looks at it
)

// The times of a lease in a bucket, longer, as each look is a request the bucket bills: a standby waits longer for a
// leader that stopped without handing the lease on.
const (
	BucketDuration = 45 * time.Second
	BucketDeadline = 30 * time.Second
	BucketRetry    = 10 * time.Second
)

// IdleBeforeHandOver is how long a leader in a bucket must have had no request before it hands the lease on to a
// replica that waits for it (see HandOver).
const IdleBeforeHandOver = 15 * time.Second

// The times of a lease in a bucket that rests: a leader that has had no request for RestAfter still looks at the lease
// every BucketRetry, for a replica that waits for it, but writes it only every RestRetry, marked as resting, as a
// bucket bills a write ten times as much as a read; every replica then gives it RestDuration, and the leader itself
// RestDeadline (see renew). The first request ends the rest at the next look.
const (
	RestAfter    = time.Minute
	RestDuration = 6 * time.Minute
	RestDeadline = 4 * time.Minute
	RestRetry    = 2 * time.Minute
)

// Whether a replica leads, for the dashboard and the alert that none does (see deploy/monitoring/alerts.yaml).
var (
	meter   = otel.Meter("github.com/camus-cms/camus/internal/leader")
	leading = telemetry.Must(meter.Int64ObservableGauge("camus.editorial.leader",
		metric.WithUnit("{replica}"),
		metric.WithDescription("1 while this replica of the editorial server works, 0 while it stands by "+
			"(editorial.leader).")))
)

// Config names the Lease and the Service, and this replica.
type Config struct {
	Lease    string // the Lease in the namespace of the pod
	Service  string // the Service without a selector that leads to the leader (see Announce)
	Identity string // this replica: the name of its pod
	Address  string // the IP address of the pod
	Port     int    // where it serves
	Times    Times  // a zero one: those of the kind of lease (Duration, BucketDuration and so on)
}

// Times are the times of an election; what is zero keeps its value of the kind of lease. Shorter ones are for tests.
type Times struct {
	Duration, Deadline, Retry time.Duration
	Idle                      time.Duration // IdleBeforeHandOver
	// Rest is RestAfter; RestDuration, RestDeadline and RestRetry are those of a lease that rests.
	Rest, RestDuration, RestDeadline, RestRetry time.Duration
}

// Elector campaigns for the lease on behalf of this replica: Acquire, then Lost, HandOver or Release.
type Elector struct {
	cluster *Cluster // nil for a lease in a bucket: nothing to announce
	keeper  keeper
	cfg     Config
	log     *slog.Logger
	// Idle says how long the replica has had no request (see HandOver); nil: it never hands the lease on.
	Idle func() time.Duration
	// inBucket: a replica that waits for the lease gets it from an idle leader (see Want), and a leader renews its
	// lease after a pause as long as nobody else took it (see renew).
	inBucket bool
	wanted   atomic.Bool
	idleOnce sync.Once
	idled    chan struct{} // closed when the leader is to hand the lease on
	idle     time.Duration // IdleBeforeHandOver
	// duration, deadline and retry are Duration, Deadline and Retry (shorter in the tests), the others the times of
	// a lease that rests (RestAfter and so on).
	duration, deadline, retry                        time.Duration
	restAfter, restDuration, restDeadline, restRetry time.Duration

	seen   lease     // the lease as it was last read or written
	seenAt time.Time // when it last changed, by this clock
	leads  atomic.Bool
	// validUntil is when the lease written last runs out for this leader, its deadline after the request began that
	// wrote it, as the time since started: a monotonic clock, which a change of the time of day does not move (see
	// Valid).
	validUntil atomic.Int64
	started    time.Time

	lost     chan struct{}      // closed when the leader gave up
	stop     context.CancelFunc // ends the renewing
	renewing chan struct{}      // closed when the renewing ended
}

// New is the election of this replica by a Lease of Kubernetes; it reports whether it leads (camus.editorial.leader)
// from now on.
func New(cluster *Cluster, cfg Config, log *slog.Logger) *Elector {
	return newElector(cluster, clusterKeeper{cluster: cluster, name: cfg.Lease}, cfg, log)
}

// InBucket is the election of this replica by a lease in a bucket (see bucketKeeper), with its times (BucketDuration
// and so on), and handing the lease on to the replica that gets the requests (see HandOver). cfg needs no Service and
// no address: there is nothing to announce.
func InBucket(bucket objectstore.Bucket, cfg Config, log *slog.Logger) *Elector {
	elector := newElector(nil, bucketKeeper{bucket: bucket}, cfg, log)
	elector.duration, elector.deadline, elector.retry = BucketDuration, BucketDeadline, BucketRetry
	elector.inBucket = true
	elector.setTimes(cfg.Times)
	return elector
}

// setTimes takes over the times that times holds.
func (e *Elector) setTimes(times Times) {
	if times.Duration > 0 {
		e.duration = times.Duration
	}
	if times.Deadline > 0 {
		e.deadline = times.Deadline
	}
	if times.Retry > 0 {
		e.retry = times.Retry
	}
	if times.Idle > 0 {
		e.idle = times.Idle
	}
	for _, setting := range []struct {
		to    *time.Duration
		value time.Duration
	}{
		{&e.restAfter, times.Rest}, {&e.restDuration, times.RestDuration}, {&e.restDeadline, times.RestDeadline},
		{&e.restRetry, times.RestRetry},
	} {
		if setting.value > 0 {
			*setting.to = setting.value
		}
	}
}

func newElector(cluster *Cluster, keeper keeper, cfg Config, log *slog.Logger) *Elector {
	elector := &Elector{
		cluster: cluster, keeper: keeper, cfg: cfg, log: log, duration: Duration, deadline: Deadline, retry: Retry,
		lost: make(chan struct{}), idled: make(chan struct{}), started: time.Now(), idle: IdleBeforeHandOver,
		restAfter: RestAfter, restDuration: RestDuration, restDeadline: RestDeadline, restRetry: RestRetry,
	}
	elector.setTimes(cfg.Times)
	_, err := meter.RegisterCallback(func(_ context.Context, observer metric.Observer) error {
		var value int64
		if elector.leads.Load() {
			value = 1
		}
		observer.ObserveInt64(leading, value)
		return nil
	}, leading)
	if err != nil {
		log.Warn("opentelemetry", "err", err)
	}
	return elector
}

// lease is the part of a Lease (coordination.k8s.io/v1) the election reads and writes.
type lease struct {
	APIVersion string    `json:"apiVersion"`
	Kind       string    `json:"kind"`
	Metadata   metadata  `json:"metadata"`
	Spec       leaseSpec `json:"spec"`
}

type metadata struct {
	Name            string            `json:"name"`
	ResourceVersion string            `json:"resourceVersion,omitempty"` // changes with every write
	Labels          map[string]string `json:"labels,omitempty"`
}

type leaseSpec struct {
	Holder      string `json:"holderIdentity,omitempty"`
	Seconds     int    `json:"leaseDurationSeconds,omitempty"`
	AcquireTime string `json:"acquireTime,omitempty"`
	RenewTime   string `json:"renewTime,omitempty"`
	Transitions int    `json:"leaseTransitions,omitempty"`
	// Waiting: a replica that got requests while it stood by, and waits for the lease (only in a bucket, see Want).
	Waiting string `json:"waiting,omitempty"`
	// Resting: the leader has had no request for a while and renews the lease seldom (only in a bucket, see
	// RestAfter): the others give it RestDuration.
	Resting bool `json:"resting,omitempty"`
}

// microTime is how Kubernetes writes the times of a lease.
const microTime = "2006-01-02T15:04:05.000000Z07:00"

// Acquire stands by until this replica holds the lease, then renews it in the background (see Lost and Release). It
// returns the error of ctx when ctx ends first.
func (e *Elector) Acquire(ctx context.Context) error {
	var standingBy, failing string // what was logged last
	for {
		began := time.Now()
		attempt, cancel := context.WithTimeout(ctx, e.deadline)
		leads, err := e.try(attempt, false)
		cancel()
		switch {
		case leads:
			e.log.Info("leading: this replica works as the editorial server",
				"lease", e.cfg.Lease, "replica", e.cfg.Identity)
			e.leads.Store(true)
			e.validUntil.Store(int64(began.Sub(e.started) + e.deadline))
			renewing, stop := context.WithCancel(context.Background())
			e.stop, e.renewing = stop, make(chan struct{})
			go e.renew(renewing, began)
			return nil
		case errors.Is(err, errTaken): // another replica wrote it meanwhile: the next try reads it
		case err != nil && ctx.Err() == nil && err.Error() != failing:
			failing = err.Error()
			e.log.Warn("leader election: cannot take the lease", "lease", e.cfg.Lease, "err", err)
		case err == nil && e.seen.Spec.Holder != standingBy:
			standingBy, failing = e.seen.Spec.Holder, ""
			e.log.Info("standing by: another replica works as the editorial server",
				"lease", e.cfg.Lease, "leader", standingBy)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(e.retry):
		}
	}
}

// Lost is closed when the leader gave up the lease: it could not renew it in time, or another replica holds it. The
// replica must stop working at once.
func (e *Elector) Lost() <-chan struct{} { return e.lost }

// HandOver is closed when the leader is to hand the lease on: a replica waits for it (it got requests, see Want) and
// this one has had none for IdleBeforeHandOver. The replica stops its work as when it is told to stop, then calls
// Release; it renews the lease meanwhile. Only for a lease in a bucket.
func (e *Elector) HandOver() <-chan struct{} { return e.idled }

// Want says that a request came to this replica while it stood by: it asks for the lease at its next look (the lease
// names it as waiting), and the leader hands it on once it is idle. Only for a lease in a bucket; elsewhere nothing.
func (e *Elector) Want() { e.wanted.Store(true) }

// Valid says whether the leader renewed the lease within the deadline (RestDeadline for a lease that rests), and so may
// still act. A process that was frozen for longer (a paused container, a stalled machine) gets false at once when it
// wakes, before its renewing gives up: the editorial server refuses the requests it finds waiting then (see
// server.Standby).
func (e *Elector) Valid() bool {
	return e.leads.Load() && time.Since(e.started) < time.Duration(e.validUntil.Load())
}

// validTill is when the lease runs out for this leader (see validUntil).
func (e *Elector) validTill() time.Time { return e.started.Add(time.Duration(e.validUntil.Load())) }

// validAtMost lets the lease run out for this leader at until, where it would later.
func (e *Elector) validAtMost(until time.Time) {
	if until.Before(e.validTill()) {
		e.validUntil.Store(int64(until.Sub(e.started)))
	}
}

// rests says whether the leader is to rest: its lease lies in a bucket, and it has had no request for RestAfter.
func (e *Elector) rests() bool {
	return e.inBucket && e.Idle != nil && e.Idle() >= e.restAfter
}

// renew renews the lease every retry until stopped; renewed is when the request began that renewed it last. A leader
// that rests (see rests) only looks at the lease between its renewals, every RestRetry: it still sees a replica that
// waits for it, and one that took the lease, at once.
func (e *Elector) renew(ctx context.Context, renewed time.Time) {
	defer close(e.renewing)
	ticker := time.NewTicker(e.retry)
	defer ticker.Stop()
	rested := false // the lease written last rests
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		began := time.Now()
		deadline := e.validTill()
		late := e.inBucket && !began.Before(deadline)
		if late {
			// Woken after a pause: a platform that gives the replica a processor only while requests come (Cloud Run)
			// or froze it. The lease is still its own if nobody took it meanwhile (see try), and the write with the
			// version read makes sure nobody takes it while it renews.
			deadline = began.Add(e.retry)
		}
		rest := e.rests()
		write := !rest || !rested || late || began.Sub(renewed) >= e.restRetry
		if write && rested && !rest {
			// The rest ends: the others give the lease Duration from the write on, which may reach the bucket even
			// where its answer does not, so this leader gives it Deadline from now at most.
			e.validAtMost(began.Add(e.deadline))
			if until := e.validTill(); until.Before(deadline) {
				deadline = until
			}
		}
		attempt, cancel := context.WithDeadline(ctx, deadline)
		var leads bool
		var err error
		if write {
			leads, err = e.try(attempt, rest)
		} else {
			leads, err = e.look(attempt)
		}
		cancel()
		switch {
		case ctx.Err() != nil: // Release
			return
		case leads:
			if write {
				e.noteRenewal(began, renewed, late, rest, rested)
				renewed, rested = began, rest
			}
			e.handOnIfIdle()
			continue
		case err == nil:
			e.giveUp("lost the lease: another replica holds it", "leader", e.seen.Spec.Holder)
			return
		case late || !time.Now().Before(e.validTill()):
			e.giveUp("lost the lease: it could not be renewed in time", "err", err)
			return
		}
		e.log.Warn("leader election: cannot renew the lease, trying again", "lease", e.cfg.Lease, "err", err)
	}
}

// noteRenewal notes a renewal of the lease that began at began: the lease holds for this leader for its deadline from
// then. before is when the one before it began; late, rest and rested say whether it came after a pause, rests, and
// whether the one before rested.
func (e *Elector) noteRenewal(began, before time.Time, late, rest, rested bool) {
	deadline := e.deadline
	if rest {
		deadline = e.restDeadline
	}
	e.validUntil.Store(int64(began.Sub(e.started) + deadline))
	switch {
	case late:
		e.log.Info("renewed the lease after a pause", "lease", e.cfg.Lease, "pause", began.Sub(before))
	case rest && !rested:
		e.log.Info("resting: no request for a while, the lease is renewed seldom", "lease", e.cfg.Lease,
			"every", e.restRetry)
	case !rest && rested:
		e.log.Info("working again: the lease is renewed as often as before", "lease", e.cfg.Lease)
	}
}

// look reads the lease without writing it, as a leader that rests does between its renewals: true while it is still
// its own. A replica that waits for it may have written it (see wait), which HandOver hears of.
func (e *Elector) look(ctx context.Context) (bool, error) {
	before := e.seen.Spec
	current, err := e.keeper.read(ctx)
	if errors.Is(err, errNoLease) { // removed under the leader: it may no longer trust it
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if current.Spec.Holder != e.cfg.Identity || current.Spec.AcquireTime != before.AcquireTime {
		e.saw(current, time.Now())
		return false, nil
	}
	e.seen = current
	return true, nil
}

// handOnIfIdle closes HandOver once the lease names a replica that waits, and this one has been idle long enough.
func (e *Elector) handOnIfIdle() {
	waiting := e.seen.Spec.Waiting
	if !e.inBucket || waiting == "" || waiting == e.cfg.Identity || e.Idle == nil || e.Idle() < e.idle {
		return
	}
	e.idleOnce.Do(func() {
		e.log.Info("handing the lease on: another replica gets the requests", "lease", e.cfg.Lease,
			"waiting", waiting)
		close(e.idled)
	})
}

func (e *Elector) giveUp(msg string, args ...any) {
	e.leads.Store(false)
	e.log.Error(msg, append([]any{"lease", e.cfg.Lease}, args...)...)
	close(e.lost)
}

// try takes or renews the lease once: true when this replica holds it now, false (without an error) when another one
// does and it has not run out.
func (e *Elector) try(ctx context.Context, rest bool) (bool, error) {
	now := time.Now()
	before := e.seen.Spec
	current, err := e.keeper.read(ctx)
	if errors.Is(err, errNoLease) && e.leads.Load() { // removed under the leader: it may no longer trust it
		return false, nil
	}
	if errors.Is(err, errNoLease) {
		created := lease{
			APIVersion: "coordination.k8s.io/v1", Kind: "Lease",
			Metadata: metadata{Name: e.cfg.Lease}, Spec: e.spec(leaseSpec{}, now, false),
		}
		created.Spec.Transitions = 0
		// Another replica that created it first makes it errTaken: the next try reads it.
		if current, err = e.keeper.create(ctx, created); err != nil {
			return false, err
		}
		e.saw(current, now)
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if current.Spec.Holder != before.Holder || current.Spec.RenewTime != before.RenewTime {
		e.saw(current, now)
	} else {
		e.seen = current // only a replica that waits wrote it (see wait): the holder did not renew it
	}
	// A leader renews only the lease it took: one that another replica held meanwhile, even if it handed it on, it
	// gives up, as that one changed the store meanwhile.
	if e.leads.Load() && (current.Spec.Holder != e.cfg.Identity || current.Spec.AcquireTime != before.AcquireTime) {
		return false, nil
	}
	// Every replica runs with the same times: its own duration, not the seconds in the lease, which are for people.
	holder, duration := current.Spec.Holder, e.duration
	if current.Spec.Resting {
		duration = e.restDuration
	}
	if holder != "" && holder != e.cfg.Identity && now.Before(e.seenAt.Add(duration)) {
		return false, e.wait(ctx, current)
	}
	// Free, run out, or this replica's: written with the version read, so that of two replicas trying at once one
	// gets errTaken.
	next := current
	next.Spec = e.spec(current.Spec, now, rest)
	if current, err = e.keeper.write(ctx, next); err != nil {
		return false, err
	}
	e.saw(current, now)
	return true, nil
}

// wait names this replica in the lease as the one that waits for it, where it got requests while it stood by (see
// Want), so that the leader hands it on. A write of a replica that waits does not count as a renewal of the leader
// (see try): when the others saw the lease change stays as it was.
func (e *Elector) wait(ctx context.Context, current lease) error {
	if !e.inBucket || !e.wanted.Load() || current.Spec.Waiting == e.cfg.Identity {
		return nil
	}
	next := current
	next.Spec.Waiting = e.cfg.Identity
	written, err := e.keeper.write(ctx, next)
	if errors.Is(err, errTaken) { // the leader renewed it meanwhile: the next try asks again
		return nil
	}
	if err != nil {
		return err
	}
	e.seen = written
	e.log.Info("waiting for the lease: this replica gets requests", "lease", e.cfg.Lease, "leader", current.Spec.Holder)
	return nil
}

// spec is the lease held by this replica from now on: acquired now, unless it held it already; resting or not.
func (e *Elector) spec(before leaseSpec, now time.Time, rest bool) leaseSpec {
	at := now.UTC().Format(microTime)
	spec := before
	spec.Holder, spec.Seconds, spec.RenewTime, spec.Resting = e.cfg.Identity, int(e.duration/time.Second), at, rest
	if rest {
		spec.Seconds = int(e.restDuration / time.Second)
	}
	if before.Holder != e.cfg.Identity {
		spec.AcquireTime = at
		spec.Transitions++
	}
	if spec.Waiting == e.cfg.Identity { // it waits no longer
		spec.Waiting = ""
	}
	return spec
}

func (e *Elector) saw(current lease, now time.Time) {
	e.seen, e.seenAt = current, now
}

// Release stops renewing the lease and hands it on: a standby takes it at its next look instead of when it runs out.
// Only once the replica stopped working; nothing is done when it lost the lease already.
func (e *Elector) Release(ctx context.Context) error {
	e.stop()
	<-e.renewing
	select {
	case <-e.lost:
		return nil
	default:
	}
	e.leads.Store(false)
	current, err := e.keeper.read(ctx)
	if err != nil {
		return err
	}
	if current.Spec.Holder != e.cfg.Identity {
		return nil
	}
	at := time.Now().UTC().Format(microTime)
	current.Spec = leaseSpec{Seconds: 1, AcquireTime: at, RenewTime: at, Transitions: current.Spec.Transitions}
	if _, err := e.keeper.write(ctx, current); err != nil {
		return err
	}
	e.log.Info("handed the lease on", "lease", e.cfg.Lease)
	return nil
}

// endpointSlice is an EndpointSlice (discovery.k8s.io/v1) with the address of the leader.
type endpointSlice struct {
	APIVersion  string         `json:"apiVersion"`
	Kind        string         `json:"kind"`
	Metadata    metadata       `json:"metadata"`
	AddressType string         `json:"addressType"`
	Endpoints   []endpoint     `json:"endpoints"`
	Ports       []endpointPort `json:"ports"`
}

type endpoint struct {
	Addresses  []string `json:"addresses"`
	Conditions struct {
		Ready bool `json:"ready"`
	} `json:"conditions"`
	TargetRef struct {
		Kind      string `json:"kind"`
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"targetRef"`
}

// endpointPort has no name: it is the one port of the Service, which has none either.
type endpointPort struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

// Announce points the Service at this replica: its EndpointSlice (named like it; the Service has no selector, so
// Kubernetes makes none) holds the address of this pod alone. It tries until it succeeds or ctx ends. With a lease in
// a bucket there is nothing to announce.
func (e *Elector) Announce(ctx context.Context) error {
	if e.cluster == nil {
		return nil
	}
	var failing string
	for {
		err := e.announce(ctx)
		if err == nil {
			e.log.Info("the service leads to this replica", "service", e.cfg.Service, "address", e.cfg.Address)
			return nil
		}
		if err.Error() != failing {
			failing = err.Error()
			e.log.Error("cannot point the service at this replica", "service", e.cfg.Service, "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(e.retry):
		}
	}
}

func (e *Elector) announce(ctx context.Context) error {
	ip := net.ParseIP(e.cfg.Address)
	if ip == nil {
		return errors.New("the address of the pod is no IP address: " + e.cfg.Address)
	}
	slice := endpointSlice{
		APIVersion: "discovery.k8s.io/v1", Kind: "EndpointSlice",
		Metadata: metadata{Name: e.cfg.Service, Labels: map[string]string{
			"kubernetes.io/service-name":             e.cfg.Service,
			"endpointslice.kubernetes.io/managed-by": "camus",
		}},
		AddressType: "IPv4",
		Endpoints:   []endpoint{{Addresses: []string{e.cfg.Address}}},
		Ports:       []endpointPort{{Port: e.cfg.Port, Protocol: "TCP"}},
	}
	if ip.To4() == nil {
		slice.AddressType = "IPv6"
	}
	at := &slice.Endpoints[0]
	at.Conditions.Ready = true
	at.TargetRef.Kind, at.TargetRef.Name, at.TargetRef.Namespace = "Pod", e.cfg.Identity, e.cluster.Namespace
	path := e.cluster.path("discovery.k8s.io/v1", "endpointslices", e.cfg.Service)
	var current endpointSlice
	err := e.cluster.do(ctx, http.MethodGet, path, nil, &current)
	if isStatus(err, http.StatusNotFound) {
		slices := e.cluster.path("discovery.k8s.io/v1", "endpointslices", "")
		return e.cluster.do(ctx, http.MethodPost, slices, slice, nil)
	}
	if err != nil {
		return err
	}
	slice.Metadata.ResourceVersion = current.Metadata.ResourceVersion
	return e.cluster.do(ctx, http.MethodPut, path, slice, nil)
}
