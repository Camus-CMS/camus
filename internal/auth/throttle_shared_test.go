package auth

import (
	"fmt"
	"maps"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/objectstore/s3test"
)

// sharedBuckets are the stores the shared counts are tried in: a directory and a bucket of S3.
func sharedBuckets(t *testing.T) map[string]objectstore.Bucket {
	dir, err := objectstore.NewDir(t.TempDir(), objectstore.Private)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]objectstore.Bucket{"dir": dir, "s3": s3test.New(t).Client(t, 0).Bucket("camus", "visitors")}
}

// Servers that share the counts lock together: failed attempts spread over two of them lock the pair, the address and
// the account on both, and on a third that starts afterwards; a success on one sets the pair free on the other.
func TestThrottlesThatShareCountTogether(t *testing.T) {
	for kind, bucket := range sharedBuckets(t) {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			clock := time.Now()
			now := func() time.Time { return clock }
			server := func() *Throttle {
				throttle := NewThrottle(now)
				throttle.Share(NewSharedAttempts(bucket))
				return throttle
			}
			one, two := server(), server()
			both := []*Throttle{one, two}
			locked := func(what string, check func(*Throttle) (time.Duration, bool)) {
				t.Helper()
				for name, throttle := range map[string]*Throttle{"one": one, "two": two, "a new one": server()} {
					if wait, ok := check(throttle); ok || wait != 15*time.Minute {
						t.Errorf("%s on %s: %v %v", what, name, wait, ok)
					}
				}
			}

			for i := range 4 {
				both[i%2].Fail(ctx, "anna", "10.0.0.1")
			}
			if _, ok := one.Check(ctx, "anna", "10.0.0.1"); !ok {
				t.Fatal("four failed attempts lock the pair")
			}
			two.Fail(ctx, "anna", "10.0.0.1")
			locked("the pair", func(th *Throttle) (time.Duration, bool) { return th.Check(ctx, "anna", "10.0.0.1") })
			if _, ok := server().Check(ctx, "bert", "10.0.0.1"); !ok {
				t.Error("the pair locks another name of the address")
			}

			for i := range 20 {
				both[i%2].Fail(ctx, fmt.Sprintf("name%d", i), fmt.Sprintf("2001:db8::%x", i+1))
			}
			locked("the address", func(th *Throttle) (time.Duration, bool) { return th.Check(ctx, "carla", "2001:db8::99") })

			for i := range 10 {
				both[i%2].FailAccount(ctx, "dora")
			}
			locked("the account", func(th *Throttle) (time.Duration, bool) { return th.CheckAccount(ctx, "dora") })

			for range 4 {
				one.Fail(ctx, "emil", "10.0.0.2")
			}
			two.Success(ctx, "emil", "10.0.0.2")
			one.Fail(ctx, "emil", "10.0.0.2")
			if _, ok := one.Check(ctx, "emil", "10.0.0.2"); !ok {
				t.Error("a success on another server does not set the pair free")
			}

			clock = clock.Add(15*time.Minute + time.Second)
			for name, throttle := range map[string]*Throttle{"one": one, "two": two, "a new one": server()} {
				_, pair := throttle.Check(ctx, "anna", "10.0.0.1")
				_, address := throttle.Check(ctx, "carla", "2001:db8::99")
				_, account := throttle.CheckAccount(ctx, "dora")
				if !pair || !address || !account {
					t.Errorf("still locked on %s after the lock: %v %v %v", name, pair, address, account)
				}
			}
		})
	}
}

// While the store fails, a server counts in its own memory.
func TestAThrottleCountsAloneWhileTheStoreFails(t *testing.T) {
	ctx := t.Context()
	s3 := s3test.New(t)
	throttle := NewThrottle(time.Now)
	throttle.Share(NewSharedAttempts(s3.Client(t, 0).Bucket("camus", "visitors")))
	s3.Fail(http.StatusForbidden)
	defer s3.Fail(0)
	for range 5 {
		throttle.Fail(ctx, "anna", "10.0.0.1")
	}
	if _, ok := throttle.Check(ctx, "anna", "10.0.0.1"); ok {
		t.Error("five failed attempts do not lock the pair while the store fails")
	}
}

// A stamp is spent once on all servers; the counts nobody changed for a while and the stamps of hours that have passed
// are thrown away.
func TestSharedStampsAndOldCounts(t *testing.T) {
	ctx := t.Context()
	dir, err := objectstore.NewDir(t.TempDir(), objectstore.Private)
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Now()
	one, two := NewSharedAttempts(dir), NewSharedAttempts(dir)
	spend := func(shared *SharedAttempts, stamp string, until time.Time) bool {
		t.Helper()
		fresh, err := shared.Spend(ctx, clock, stamp, until)
		if err != nil {
			t.Fatal(err)
		}
		return fresh
	}
	first := clock.Add(time.Hour)
	if !spend(one, "a", first) || spend(two, "a", first) || spend(one, "a", first) || !spend(two, "b", first) {
		t.Error("a stamp is not spent exactly once")
	}

	throttle := NewThrottle(func() time.Time { return clock })
	throttle.Share(one)
	throttle.Fail(ctx, "anna", "10.0.0.1")
	clock = clock.Add(2 * time.Hour)
	throttle.Fail(ctx, "bert", "10.0.0.2")
	if !spend(one, "c", clock.Add(time.Hour)) {
		t.Error("a new stamp counts as spent")
	}
	for dir, want := range map[string]int{"throttle/pair": 1, "throttle/ip": 1, "throttle/stamps": 1} {
		if entries, err := one.bucket.List(ctx, dir); err != nil || len(entries) != want {
			t.Errorf("%s: %+v %v", dir, entries, err)
		}
	}
}

// An attempt takes room from the moment it is tried until it ends: attempts still being checked leave no room for more
// than the limit lets fail, on one server or on several that share the counts, however many are sent at once. Only
// failed ones lock; one that was right or none gives its room back, and one whose server stopped holds it for a minute.
func TestAnAttemptTakesRoomUntilItEnds(t *testing.T) {
	stores := map[string]objectstore.Bucket{"memory": nil}
	maps.Copy(stores, sharedBuckets(t))
	for kind, bucket := range stores {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			clock := time.Now()
			now := func() time.Time { return clock }
			server := func() *Throttle {
				throttle := NewThrottle(now)
				if bucket != nil {
					throttle.Share(NewSharedAttempts(bucket))
				}
				return throttle
			}
			one := server()
			two := one
			if bucket != nil {
				two = server()
			}
			both := []*Throttle{one, two}
			try := func(throttle *Throttle, user, ip string, account bool) *Attempt {
				attempt, _, _ := throttle.Try(ctx, user, ip, account)
				return attempt
			}

			// twelve sent at once: five are checked, the others wait for them
			var mu sync.Mutex
			var granted []*Attempt
			var group sync.WaitGroup
			for i := range 12 {
				group.Go(func() {
					if attempt := try(both[i%2], "anna", "10.0.0.1", false); attempt != nil {
						mu.Lock()
						granted = append(granted, attempt)
						mu.Unlock()
					}
				})
			}
			group.Wait()
			attempt, wait, limit := two.Try(ctx, "anna", "10.0.0.1", false)
			if len(granted) != 5 || attempt != nil || wait != busyWait || limit != LimitAddress {
				t.Fatalf("twelve at once: %d checked, then %v %v %q", len(granted), attempt, wait, limit)
			}
			for _, attempt := range granted[:4] {
				attempt.Failed(ctx)
			}
			if try(one, "anna", "10.0.0.1", false) != nil {
				t.Error("four failed and one being checked leave room")
			}
			granted[4].Failed(ctx)
			if _, wait, _ := one.Try(ctx, "anna", "10.0.0.1", false); wait != 15*time.Minute {
				t.Errorf("five failed lock the pair: %v", wait)
			}

			// the twentieth attempt of an address that is right leaves it open
			for i := range 19 {
				attempt := try(both[i%2], fmt.Sprintf("name%d", i), "10.0.0.2", false)
				if attempt == nil {
					t.Fatalf("attempt %d of the address", i+1)
				}
				attempt.Failed(ctx)
			}
			last := try(one, "bert", "10.0.0.2", false)
			if last == nil || try(two, "carla", "10.0.0.2", false) != nil {
				t.Fatal("the twentieth attempt of an address leaves room for another")
			}
			last.Succeeded(ctx)
			next := try(two, "dora", "10.0.0.2", false)
			if next == nil {
				t.Fatal("a right twentieth attempt leaves no room")
			}
			next.Failed(ctx)
			if _, wait, limit := one.Try(ctx, "emil", "10.0.0.2", false); wait != 15*time.Minute || limit != LimitAddress {
				t.Errorf("the twentieth that failed locks the address: %v %q", wait, limit)
			}

			// the tenth of an account from browsers it has not signed in in before gives its room back where it was none
			for i := range 9 {
				attempt := try(one, "fritz", fmt.Sprintf("192.0.2.%d", i+1), true)
				if attempt == nil {
					t.Fatalf("attempt %d of the account", i+1)
				}
				attempt.Failed(ctx)
			}
			tenth := try(two, "fritz", "192.0.2.10", true)
			if _, _, limit := one.Try(ctx, "fritz", "192.0.2.11", true); tenth == nil || limit != LimitAccount {
				t.Fatalf("the tenth attempt of an account leaves room for another: %q", limit)
			}
			tenth.Withdraw(ctx)
			if try(one, "fritz", "192.0.2.12", true) == nil {
				t.Error("an attempt withdrawn holds its room")
			}

			// one whose server stopped before it ended holds its room no longer than a minute
			for range 5 {
				if try(one, "gustav", "10.0.0.3", false) == nil {
					t.Fatal("five attempts of a new pair")
				}
			}
			clock = clock.Add(checkTime + time.Second)
			if try(two, "gustav", "10.0.0.3", false) == nil {
				t.Error("attempts that never ended hold their room")
			}
		})
	}
}
