package alarm

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// A ring wakes a loop that sleeps for long, waits until it did its round, and tells when it is due next; a loop in the
// middle of a round ends it first and does another; a loop that stopped is no longer waited for.
func TestARingWakesTheLoopsAndWaitsForTheirRounds(t *testing.T) {
	clock := &Clock{}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	due := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	var sleeperRounds, busyRounds atomic.Int32
	release := make(chan struct{}) // lets the busy loop end its round
	sleeper, busy := clock.Loop("sleeper"), clock.Loop("busy")
	go func() {
		for {
			sleeperRounds.Add(1)
			if !sleeper.Sleep(ctx, time.Hour, due, nil) {
				return
			}
		}
	}()
	go func() {
		for {
			if busyRounds.Add(1) == 1 {
				<-release // the first round lasts until the ring came
			}
			if !busy.Sleep(ctx, Forever, time.Time{}, nil) {
				return
			}
		}
	}()
	for sleeperRounds.Load() < 1 || busyRounds.Load() < 1 {
		time.Sleep(time.Millisecond)
	}

	rung := make(chan []Due)
	go func() {
		dues, err := clock.Ring(ctx)
		if err != nil {
			t.Error(err)
		}
		rung <- dues
	}()
	select {
	case <-rung:
		t.Fatal("the ring returned while a loop was in the middle of a round begun before it")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	dues := <-rung
	if sleeperRounds.Load() != 2 || busyRounds.Load() != 2 {
		t.Errorf("rounds %d and %d: each loop does one more after the ring", sleeperRounds.Load(), busyRounds.Load())
	}
	if len(dues) != 2 || dues[0] != (Due{Loop: "busy"}) || dues[1] != (Due{Loop: "sleeper", Next: due}) {
		t.Errorf("dues %v", dues)
	}
	if next := Next(dues); !next.Equal(due) {
		t.Errorf("next %s, want %s", next, due)
	}

	// a loop that stopped is rung no more
	stop()
	for {
		clock.mu.Lock()
		left := len(clock.loops)
		clock.mu.Unlock()
		if left == 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	dues, err := clock.Ring(context.Background())
	if err != nil || len(dues) != 0 {
		t.Errorf("after the loops stopped: %v %v", dues, err)
	}
}

// A loop woken by something else right after its round is in its next one when a ring reads it: it is due as the round
// before found, not unknown.
func TestALoopInItsNextRoundIsDueAsItsLastRoundFound(t *testing.T) {
	clock := &Clock{}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	due := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	other := make(chan struct{}, 1)
	release := make(chan struct{}) // lets the second round end
	loop := clock.Loop("eager")
	go func() {
		if !loop.Sleep(ctx, Forever, due, other) {
			return
		}
		<-release
		loop.Sleep(ctx, Forever, due, nil)
	}()
	waitFor := func(done func() bool) {
		for {
			loop.mu.Lock()
			ok := done()
			loop.mu.Unlock()
			if ok {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}
	waitFor(func() bool { return loop.ended >= 1 })
	other <- struct{}{}
	waitFor(func() bool { return loop.began >= 2 })

	ringCtx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	dues, err := clock.Ring(ringCtx)
	if err == nil {
		t.Error("the round in the middle does not end before the ring gives up")
	}
	if len(dues) != 1 || !dues[0].Next.Equal(due) {
		t.Errorf("in its next round, it is due as its last round found: %v", dues)
	}
	close(release)
}

// A ring ends with the context of its caller, with what was known by then; without a clock a loop sleeps as a timer.
func TestARingEndsWithItsContext(t *testing.T) {
	clock := &Clock{}
	stuck := clock.Loop("stuck") // begins a round it never ends
	defer stuck.Stop()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := clock.Ring(ctx); err == nil {
		t.Error("a ring waited for a loop that never ends its round, and returned no error")
	}

	var none *Clock
	loop := none.Loop("timer")
	began := time.Now()
	if !loop.Sleep(t.Context(), 10*time.Millisecond, time.Time{}, nil) || time.Since(began) < 10*time.Millisecond {
		t.Error("a loop without a clock sleeps as a timer")
	}
	woken := make(chan struct{}, 1)
	woken <- struct{}{}
	if !loop.Sleep(t.Context(), Forever, time.Time{}, woken) {
		t.Error("woken by the other channel")
	}
}
