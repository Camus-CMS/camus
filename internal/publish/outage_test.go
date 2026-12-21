package publish_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/audit/audittest"
	"github.com/camus-cms/camus/internal/publish"
)

// failingSealer seals every activation, and none while fail is set, as a key in a key management service out of reach.
type failingSealer struct{ fail atomic.Bool }

func (s *failingSealer) Seal(context.Context, publish.Activation, *publish.Release) (string, error) {
	if s.fail.Load() {
		return "", errors.New("the key management service is out of reach")
	}
	return "sealed", nil
}

func (s *failingSealer) Check(context.Context, publish.Activation, *publish.Release) error {
	return nil
}

// prepared waits until every preparation is done, whatever came of it.
func (s *approvalSetup) prepared() {
	s.t.Helper()
	for _, preparation := range s.pub.Preparations() {
		_, _ = s.pub.Wait(context.Background(), preparation.ID)
	}
}

// What fails when a scheduled request comes due decides whether it waits. While the audit log takes no entry, it
// neither goes live nor is recorded as missed: it stays scheduled, and goes live late once the log takes entries again.
// While its activation cannot be sealed (the key out of reach), it misses its time, which is recorded: it has to be
// scheduled again.
func TestAScheduleWaitsForTheLogAndMissesWithoutASeal(t *testing.T) {
	ctx := context.Background()
	setup, clk := scheduleSetup(t)
	recorder, sealer := &audittest.Recorder{}, &failingSealer{}
	setup.pub.Store = publish.Audited(publish.Sealed(setup.pub.Store, sealer), recorder)
	first := setup.live()

	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	request := setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo/news")
	recorder.Fail(func(audit.Event) bool { return true })
	clk.advance(time.Hour)
	if _, err := setup.pub.GoLiveDue(ctx); err != nil {
		t.Logf("due while the log takes no entry: %v", err)
	}
	setup.prepared()
	if waiting, err := setup.pub.Request(ctx, request.ID); err != nil || waiting.State != publish.StateScheduled ||
		setup.live().ID != first.ID {
		t.Fatalf("while the log takes no entry: %+v %v, live %s", waiting, err, setup.live().ID)
	}
	recorder.Fail(nil)
	clk.advance(10 * time.Minute)
	setup.due()
	if done, err := setup.pub.Request(ctx, request.ID); err != nil || done.State == publish.StateScheduled ||
		!strings.Contains(setup.liveContent("/sites/demo/news/a.yaml"), "A2") {
		t.Fatalf("once the log takes entries again: %+v %v", done, err)
	}

	before := setup.live()
	setup.write("anna", "/sites/demo/news/a.yaml", "A3")
	request = setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo/news")
	sealer.fail.Store(true)
	clk.advance(time.Hour)
	if _, err := setup.pub.GoLiveDue(ctx); err != nil {
		t.Fatal(err)
	}
	setup.prepared()
	missed, err := setup.pub.Request(ctx, request.ID)
	if err != nil || missed.State != publish.StateMissed || !strings.Contains(missed.Decision.Note, "out of reach") ||
		setup.live().ID != before.ID {
		t.Fatalf("without a seal: %+v %v", missed, err)
	}
}
