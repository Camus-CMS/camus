package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/publish"
)

// lookCounter is a release store with nothing live, which counts how often it is asked what is, and takes its time;
// while unreachable it answers with an error.
type lookCounter struct {
	publish.Store
	looks       atomic.Int32
	takes       time.Duration
	unreachable atomic.Bool
}

func (s *lookCounter) Active(context.Context) (*publish.Activation, error) {
	s.looks.Add(1)
	time.Sleep(s.takes)
	if s.unreachable.Load() {
		return nil, errors.New("the bucket is out of reach")
	}
	return nil, publish.ErrNoActive
}

func (s *lookCounter) Upcoming(context.Context) ([]publish.Upcoming, error) { return nil, nil }

// A live server asks the release store nothing while no request comes; a request looks once the last look is older
// than live.poll_interval, in the background, and one that comes after a long rest waits for its look.
func TestALiveServerLooksForAReleaseOnlyWhenRequestsCome(t *testing.T) {
	store := &lookCounter{takes: 50 * time.Millisecond}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	active := NewActiveSource(t.Context(), store, nil, false, log)
	active.LookOnRequest(time.Hour)
	if store.looks.Load() != 1 {
		t.Fatalf("%d looks at the start, want 1", store.looks.Load())
	}
	request := httptest.NewRequest("GET", "/", nil)
	for range 10 {
		_, _, _ = active.For(request)
	}
	_, _, _ = active.For(nil) // what the server asks itself is no request
	if store.looks.Load() != 1 {
		t.Errorf("%d looks within the interval, want none after the first", store.looks.Load()-1)
	}

	// older than the interval: the request goes on with what is served, the look runs behind it
	active.LookOnRequest(100 * time.Millisecond)
	active.lastLook.Store(time.Now().Add(-150 * time.Millisecond).UnixNano())
	began := time.Now()
	_, _, _ = active.For(request)
	if waited := time.Since(began); waited >= store.takes {
		t.Errorf("the request waited %s for a look after a short rest", waited)
	}
	ended := func() bool {
		active.lookMu.Lock()
		defer active.lookMu.Unlock()
		return active.look == nil
	}
	for deadline := time.Now().Add(5 * time.Second); store.looks.Load() != 2 || !ended(); {
		if time.Now().After(deadline) {
			t.Fatalf("%d looks: the request began none in the background", store.looks.Load()-1)
		}
		time.Sleep(5 * time.Millisecond)
	}

	// after a rest of two intervals, and after a long one (a machine that was suspended), the request waits for the
	// look: it serves nothing older than what was live two intervals before
	for looks, rest := range []time.Duration{250 * time.Millisecond, 2 * idleLook} {
		active.lastLook.Store(time.Now().Add(-rest).UnixNano())
		began = time.Now()
		_, _, _ = active.For(request)
		if waited := time.Since(began); waited < store.takes || int(store.looks.Load()) != 3+looks {
			t.Errorf("after %s, waited %s, %d looks: the first request after a rest waits for its look", rest, waited,
				store.looks.Load())
		}
	}
	time.Sleep(200 * time.Millisecond)
	if store.looks.Load() != 4 {
		t.Errorf("%d looks without requests", store.looks.Load())
	}
}

// A live server whose release store was out of reach when it started is not ready, and so gets no request: its probe
// looks again instead.
func TestALiveServerThatIsNotReadyLooksWhenItsProbeAsks(t *testing.T) {
	store := &lookCounter{}
	store.unreachable.Store(true)
	active := NewActiveSource(t.Context(), store, nil, false, slog.New(slog.NewTextHandler(io.Discard, nil)))
	active.LookOnRequest(time.Millisecond)
	store.unreachable.Store(false)
	for deadline := time.Now().Add(5 * time.Second); !active.Ready(); {
		if time.Now().After(deadline) {
			t.Fatalf("%d looks: the probe of a live server that is not ready does not make it look", store.looks.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// aheadStore is a release store with nothing active and a release prepared ahead for a time, which counts the looks
// and takes its time; the release itself cannot be read.
type aheadStore struct {
	lookCounter
	at time.Time
}

func (s *aheadStore) Upcoming(context.Context) ([]publish.Upcoming, error) {
	return []publish.Upcoming{{Activation: publish.Activation{ReleaseID: "b", At: s.at}}}, nil
}

func (s *aheadStore) GetRelease(context.Context, string) (*publish.Release, error) {
	return nil, publish.ErrReleaseNotFound
}

// The first request after the time of a release prepared ahead waits for a look, however recent the last one: it gets
// the release from its time on. A look that could not load it is not repeated by every request after it.
func TestTheFirstRequestAfterTheTimeOfAReleasePreparedAheadLooks(t *testing.T) {
	begun := time.Now()
	store := &aheadStore{lookCounter: lookCounter{takes: 50 * time.Millisecond}, at: begun.Add(2 * time.Second)}
	active := NewActiveSource(t.Context(), store, nil, false, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var now atomic.Int64
	now.Store(time.Now().UnixNano()) // after the first look
	active.clock = func() time.Time { return time.Unix(0, now.Load()) }
	active.LookOnRequest(time.Hour)
	if active.nextSwitch.Load() != store.at.UnixNano() {
		t.Fatalf("the look found the time of the release prepared ahead: %d", active.nextSwitch.Load())
	}
	request := httptest.NewRequest("GET", "/", nil)
	_, _, _ = active.For(request)
	if store.looks.Load() != 1 {
		t.Fatalf("%d looks before its time, want none after the first", store.looks.Load()-1)
	}

	now.Store(store.at.Add(time.Second).UnixNano())
	began := time.Now()
	_, _, _ = active.For(request)
	if waited := time.Since(began); waited < store.takes || store.looks.Load() != 2 {
		t.Errorf("waited %s, %d looks: the first request after its time waits for a look", waited,
			store.looks.Load())
	}
	began = time.Now()
	_, _, _ = active.For(request)
	if waited := time.Since(began); waited >= store.takes || store.looks.Load() != 2 {
		t.Errorf("waited %s, %d looks: the next request does not look again", waited, store.looks.Load())
	}
}
