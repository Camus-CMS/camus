package server_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/server"
)

// A replica that stands by (editorial.leader) is alive and ready, so that a rollout goes on, but serves nothing until it
// leads.
func TestStandbyServesOnceItLeads(t *testing.T) {
	env := newEnv(t)
	standby := &server.Standby{}
	for path, want := range map[string]int{
		"/_camus/healthz": http.StatusOK, "/_camus/readyz": http.StatusOK,
		"/_camus/api/releases": http.StatusServiceUnavailable, "/": http.StatusServiceUnavailable,
	} {
		if w := do(standby, "GET", path, asAdmin); w.Code != want {
			t.Errorf("standing by, %s: %d, want %d", path, w.Code, want)
		}
	}
	valid := true
	standby.Valid = func() bool { return valid }
	standby.Serve(env.handler("editorial"))
	if w := do(standby, "GET", "/_camus/api/releases", asAdmin); w.Code != http.StatusOK {
		t.Errorf("leading, the API: %d %s", w.Code, w.Body)
	}
	// Woken from a freeze, its lease run out: it answers nothing more, before it stops.
	valid = false
	if w := do(standby, "GET", "/_camus/api/releases", asAdmin); w.Code != http.StatusServiceUnavailable {
		t.Errorf("with the lease run out, the API: %d %s", w.Code, w.Body)
	}
}

// Before a leader hands the lease on, the work of its editorial server in the background has stopped: what it was
// preparing waits in the store for the next leader.
func TestTheEditorialServerStopsItsWork(t *testing.T) {
	env := newEnv(t)
	cfg, err := config.Load(env.cfgPath, "editorial")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	editorial, err := server.New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != http.StatusCreated {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	cancel()
	stopped := make(chan struct{})
	go func() {
		editorial.Wait()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the work of the editorial server goes on after its context ended")
	}
}

// With a lease in a bucket, a request to a replica that stands by says that it is wanted and waits for it to lead,
// Hold at most; the probes do neither, and they and the wakes do not count for how long it has been idle.
func TestAStandbyHoldsTheRequestsUntilItLeads(t *testing.T) {
	standby := server.NewStandby()
	wanted := make(chan struct{}, 10)
	standby.Wanted = func() { wanted <- struct{}{} }
	standby.Hold = 10 * time.Second
	if w := do(standby, "GET", "/_camus/readyz"); w.Code != http.StatusOK || len(wanted) != 0 {
		t.Fatalf("a probe: %d, wanted %d times", w.Code, len(wanted))
	}
	answered := make(chan int, 1)
	go func() { answered <- do(standby, "GET", "/_camus/api/releases").Code }()
	<-wanted
	select {
	case code := <-answered:
		t.Fatalf("answered %d while standing by", code)
	case <-time.After(50 * time.Millisecond):
	}
	standby.Serve(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	if code := <-answered; code != http.StatusNoContent {
		t.Errorf("the request that waited: %d", code)
	}
	if idle := standby.Idle(); idle > time.Second {
		t.Errorf("idle for %s after a request", idle)
	}
	// a wake from outside is served, but is no sign that somebody works: the leader rests all the same
	time.Sleep(20 * time.Millisecond)
	before := standby.Idle()
	if w := do(standby, "POST", server.WakePath); w.Code != http.StatusNoContent {
		t.Errorf("a wake: %d", w.Code)
	}
	if idle := standby.Idle(); idle < before {
		t.Errorf("a wake counts as a request: idle for %s, before it %s", idle, before)
	}

	// a leader woken after a pause: the request waits for the lease to be renewed
	var valid atomic.Bool
	standby.Valid = valid.Load
	answered = make(chan int, 1)
	go func() { answered <- do(standby, "GET", "/_camus/api/releases").Code }()
	time.Sleep(50 * time.Millisecond)
	valid.Store(true)
	if code := <-answered; code != http.StatusNoContent {
		t.Errorf("the request that waited for the lease to be renewed: %d", code)
	}

	inVain := server.NewStandby()
	inVain.Hold = 10 * time.Millisecond
	if w := do(inVain, "GET", "/_camus/api/releases"); w.Code != http.StatusServiceUnavailable {
		t.Errorf("a request that waited in vain: %d", w.Code)
	}
}
