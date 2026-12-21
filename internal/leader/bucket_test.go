package leader

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
)

// memoryBucket keeps objects in memory with the conditional writes of a bucket: a version that changes with every
// write, Create only where there is none, Replace only of the version read.
type memoryBucket struct {
	objectstore.Bucket
	mu      sync.Mutex
	objects map[string]objectstore.Object
	written int
	read    int // how often Get was called
	// lostAnswers: a write is done, but its answer is lost on the way (an error), as when the network fails then.
	lostAnswers bool
}

func (b *memoryBucket) Get(_ context.Context, key string) (*objectstore.Object, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.read++
	object, ok := b.objects[key]
	if !ok {
		return nil, objectstore.ErrNotFound
	}
	return &object, nil
}

func (b *memoryBucket) put(key string, data []byte) {
	b.written++
	b.objects[key] = objectstore.Object{Data: data, Version: strconv.Itoa(b.written)}
}

func (b *memoryBucket) Create(_ context.Context, key string, data []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.objects[key]; ok {
		return objectstore.ErrExists
	}
	b.put(key, data)
	return nil
}

func (b *memoryBucket) Replace(_ context.Context, key string, data []byte, version string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.objects[key].Version != version {
		return objectstore.ErrChanged
	}
	b.put(key, data)
	if b.lostAnswers {
		return errors.New("the answer of the bucket was lost")
	}
	return nil
}

// lease is the lease as it lies in the bucket.
func (b *memoryBucket) lease(t *testing.T) leaseSpec {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var current lease
	if err := json.Unmarshal(b.objects[leaseKey].Data, &current); err != nil {
		t.Fatal(err)
	}
	return current.Spec
}

func (b *memoryBucket) writes() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.written
}

func (b *memoryBucket) loseAnswers() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lostAnswers = true
}

// idleness is how long a replica has had no request, as a test sets it.
type idleness struct {
	mu   sync.Mutex
	idle time.Duration
}

func (i *idleness) set(idle time.Duration) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.idle = idle
}

func (i *idleness) get() time.Duration {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.idle
}

// inBucket is a replica that campaigns for the lease in bucket, with short times, idle for as long as idle says.
func inBucket(bucket *memoryBucket, name string, idle *idleness) *Elector {
	elector := InBucket(bucket, Config{Lease: "memory://leader", Identity: name},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	elector.duration, elector.deadline, elector.retry = 400*time.Millisecond, 250*time.Millisecond, 20*time.Millisecond
	elector.Idle = idle.get
	return elector
}

// resting gives the elector short times of a lease that rests (RestAfter and so on), though longer than its others.
func resting(elector *Elector) *Elector {
	elector.restAfter, elector.restRetry = 100*time.Millisecond, 200*time.Millisecond
	elector.restDeadline, elector.restDuration = time.Second, 1500*time.Millisecond
	return elector
}

// eventually waits until done says so, five seconds at most.
func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited in vain: %s", what)
		}
	}
}

func campaign(ctx context.Context, elector *Elector) <-chan error {
	done := make(chan error, 1)
	go func() { done <- elector.Acquire(ctx) }()
	return done
}

// A lease in a bucket: one replica leads, the other stands by until it hands the lease on.
func TestALeaseInABucket(t *testing.T) {
	bucket := &memoryBucket{objects: map[string]objectstore.Object{}}
	busy := &idleness{}
	one, two := inBucket(bucket, "replica-1", busy), inBucket(bucket, "replica-2", busy)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := one.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	second := campaign(ctx, two)
	select {
	case err := <-second:
		t.Fatalf("a second replica took the lease the first renews (%v)", err)
	case <-time.After(3 * one.duration):
	}
	if err := one.Release(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-second:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(one.duration):
		t.Fatal("the lease handed on was not taken")
	}
	if !two.Valid() || one.Valid() {
		t.Errorf("valid: one %v, two %v", one.Valid(), two.Valid())
	}
	_ = two.Release(ctx)
}

// A leader reads the lease once for every write, before it, and not again after it: it renews the lease every few
// seconds while it leads, idle or not, and a bucket bills every read.
func TestALeaderReadsTheLeaseOnceForEveryWrite(t *testing.T) {
	bucket := &memoryBucket{objects: map[string]objectstore.Object{}}
	leader := inBucket(bucket, "replica-1", &idleness{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := leader.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * leader.retry)
	if err := leader.Release(ctx); err != nil {
		t.Fatal(err)
	}
	bucket.mu.Lock()
	defer bucket.mu.Unlock()
	if bucket.written < 5 || bucket.read != bucket.written {
		t.Errorf("%d reads for %d writes", bucket.read, bucket.written)
	}
}

// The replica that gets the requests while it stands by waits for the lease, and the leader hands it on once it is
// idle; a leader that is busy keeps it.
func TestTheReplicaThatGetsTheRequestsGetsTheLease(t *testing.T) {
	bucket := &memoryBucket{objects: map[string]objectstore.Object{}}
	oneIdle := &idleness{}
	one, two := inBucket(bucket, "replica-1", oneIdle), inBucket(bucket, "replica-2", &idleness{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := one.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	second := campaign(ctx, two)
	two.Want() // a request came to it
	select {
	case <-one.HandOver():
		t.Fatal("a busy leader hands the lease on")
	case <-time.After(3 * one.duration):
	}
	current, err := one.keeper.read(ctx)
	if err != nil || current.Spec.Waiting != "replica-2" {
		t.Fatalf("the lease names the replica that waits: %+v %v", current.Spec, err)
	}

	oneIdle.set(time.Hour)
	select {
	case <-one.HandOver():
	case <-time.After(3 * one.duration):
		t.Fatal("an idle leader does not hand the lease on to the replica that waits")
	}
	if err := one.Release(ctx); err != nil { // as the server does once it stopped its work
		t.Fatal(err)
	}
	select {
	case err := <-second:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(one.duration):
		t.Fatal("the replica that waits did not take the lease handed on")
	}
	current, err = two.keeper.read(ctx)
	if err != nil || current.Spec.Holder != "replica-2" || current.Spec.Waiting != "" {
		t.Errorf("the new leader waits no longer: %+v %v", current.Spec, err)
	}
	_ = two.Release(ctx)
}

// A replica that cannot reach the bucket gets no lease; one written by another meanwhile is errTaken.
func TestABucketThatChangedMeanwhile(t *testing.T) {
	bucket := &memoryBucket{objects: map[string]objectstore.Object{}}
	keeper := bucketKeeper{bucket: bucket}
	if _, err := keeper.read(t.Context()); !errors.Is(err, errNoLease) {
		t.Fatalf("no lease yet: %v", err)
	}
	if _, err := keeper.create(t.Context(), lease{Spec: leaseSpec{Holder: "replica-1"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := keeper.create(t.Context(), lease{}); !errors.Is(err, errTaken) {
		t.Errorf("created twice: %v", err)
	}
	current, err := keeper.read(t.Context()) // every write reads the lease first, for its version (see Elector.try)
	if err != nil || current.Spec.Holder != "replica-1" || current.Metadata.ResourceVersion == "" {
		t.Fatalf("read %+v: %v", current, err)
	}
	stale := current
	if _, err := keeper.write(t.Context(), current); err != nil {
		t.Fatal(err)
	}
	if _, err := keeper.write(t.Context(), stale); !errors.Is(err, errTaken) {
		t.Errorf("a write with a version that changed: %v", err)
	}
}

// pause stops renewing the lease of a leader, as a platform does that gives the replica no processor between requests,
// and returns what wakes it again, its lease renewed last long ago.
func pause(elector *Elector) (wake func()) {
	elector.stop()
	<-elector.renewing
	return func() {
		long := time.Minute
		elector.validUntil.Store(int64(time.Since(elector.started) - long + elector.deadline))
		renewing, stop := context.WithCancel(context.Background())
		elector.stop, elector.renewing = stop, make(chan struct{})
		go elector.renew(renewing, time.Now().Add(-long))
	}
}

// After a pause a leader in a bucket renews its lease, as nobody took it meanwhile; it gives up a lease another
// replica held meanwhile.
func TestALeaderInABucketRenewsItsLeaseAfterAPause(t *testing.T) {
	bucket := &memoryBucket{objects: map[string]objectstore.Object{}}
	one, two := inBucket(bucket, "replica-1", &idleness{}), inBucket(bucket, "replica-2", &idleness{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := one.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	pause(one)()
	deadline := time.Now().Add(one.duration)
	for !one.Valid() {
		if time.Now().After(deadline) {
			t.Fatal("the lease nobody took is not renewed after the pause")
		}
		time.Sleep(one.retry / 2)
	}
	select {
	case <-one.Lost():
		t.Fatal("gave up the lease nobody took")
	default:
	}

	wake := pause(one)
	if err := <-campaign(ctx, two); err != nil { // it takes the lease nobody renews
		t.Fatal(err)
	}
	wake()
	select {
	case <-one.Lost():
	case <-time.After(one.duration):
		t.Fatal("a leader woken after a pause keeps the lease another replica holds")
	}
	if !two.Valid() {
		t.Error("the replica that took the lease is no longer valid")
	}
	_ = two.Release(ctx)
}

// A leader in a bucket that has had no request for a while rests: it writes its lease seldom, marked as resting, and
// counts it valid for longer; every other replica gives such a lease the longer time as well before it takes it.
func TestALeaderWithoutRequestsRests(t *testing.T) {
	bucket := &memoryBucket{objects: map[string]objectstore.Object{}}
	idle := &idleness{}
	one := resting(inBucket(bucket, "replica-1", idle))
	two := resting(inBucket(bucket, "replica-2", &idleness{}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := one.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	idle.set(time.Hour)
	eventually(t, "the lease rests", func() bool { return bucket.lease(t).Resting })
	before := bucket.writes()
	time.Sleep(time.Second)
	if writes := bucket.writes() - before; writes > 7 { // every 200 ms; working, it would write every 20 ms
		t.Errorf("resting, the leader wrote its lease %d times in a second", writes)
	}

	// Frozen in its rest, it stays valid for the deadline of a rest, longer than the deadline of one that works; the
	// other replica takes the lease only after the duration of a rest, once the leader no longer counts it valid.
	one.stop()
	<-one.renewing
	second := campaign(ctx, two)
	time.Sleep(2 * one.deadline)
	if !one.Valid() {
		t.Error("a leader that rests is no longer valid after the deadline of one that works")
	}
	select {
	case err := <-second:
		t.Fatalf("the other replica took the lease that rests after the duration of one that works (%v)", err)
	case <-time.After(one.duration):
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if one.Valid() {
		t.Error("the other replica took the lease while the leader counts it valid")
	}
	_ = two.Release(ctx)
}

// The first request ends the rest: the leader writes its lease as often as before.
func TestARequestEndsTheRest(t *testing.T) {
	bucket := &memoryBucket{objects: map[string]objectstore.Object{}}
	idle := &idleness{}
	one := resting(inBucket(bucket, "replica-1", idle))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := one.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	idle.set(time.Hour)
	eventually(t, "the lease rests", func() bool { return bucket.lease(t).Resting })
	idle.set(0)
	eventually(t, "the rest ends", func() bool { return !bucket.lease(t).Resting })
	before := bucket.writes()
	time.Sleep(200 * time.Millisecond)
	if writes := bucket.writes() - before; writes < 4 {
		t.Errorf("working again, the leader wrote its lease %d times in 200 ms", writes)
	}
	_ = one.Release(ctx)
}

// A leader that ends its rest counts its lease valid for the deadline of one that works from then on, even where the
// answer of the bucket to the write is lost: the write may have reached it, and the others then give the lease the
// duration of one that works.
func TestALeaderEndingItsRestCountsItsLeaseValidForLessAtOnce(t *testing.T) {
	bucket := &memoryBucket{objects: map[string]objectstore.Object{}}
	idle := &idleness{}
	one := resting(inBucket(bucket, "replica-1", idle))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := one.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	idle.set(time.Hour)
	eventually(t, "the lease rests", func() bool { return bucket.lease(t).Resting })
	bucket.loseAnswers()
	idle.set(0)
	eventually(t, "the write that ends the rest reaches the bucket", func() bool { return !bucket.lease(t).Resting })
	if left := time.Until(one.validTill()); left > one.deadline {
		t.Errorf("valid for %s more, longer than the deadline of a leader that works", left)
	}
	select {
	case <-one.Lost():
	case <-time.After(one.deadline + 10*one.retry):
		t.Error("the leader does not give up the lease it cannot renew")
	}
}
