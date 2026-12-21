package publish_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/publish"
)

// atSealer seals an activation with its release and its time, as a key does: a seal fits the activation it was made
// for alone.
type atSealer struct{}

func (atSealer) seal(activation publish.Activation) string {
	return "sealed " + activation.ReleaseID + " " + activation.At.UTC().Format(time.RFC3339Nano)
}

func (s atSealer) Seal(_ context.Context, activation publish.Activation, _ *publish.Release) (string, error) {
	return s.seal(activation), nil
}

func (s atSealer) Check(_ context.Context, activation publish.Activation, _ *publish.Release) error {
	if activation.Seal != s.seal(activation) {
		return errors.New("the seal does not fit")
	}
	return nil
}

// Whatever takes what is live and has taken nothing yet takes no activation earlier than the last of the history whose
// seal checks: an earlier one put back keeps its seal, but the history holds what went live after it. A rollback is an
// activation of its own, at its time, and is no such one.
func TestTheLastSealedActivationStandsInForWhatWasTaken(t *testing.T) {
	ctx := t.Context()
	store, err := publish.NewFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if last, _, err := publish.LastSealed(ctx, store, atSealer{}); err != nil || last != nil {
		t.Fatalf("of an empty history: %+v %v", last, err)
	}
	start := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	activate := func(activation publish.Activation, sealed bool) publish.Activation {
		t.Helper()
		if _, err := store.GetRelease(ctx, activation.ReleaseID); errors.Is(err, publish.ErrReleaseNotFound) {
			if err := store.PutRelease(ctx, &publish.Release{
				ID: activation.ReleaseID, Root: "root of " + activation.ReleaseID, CreatedAt: activation.At,
			}); err != nil {
				t.Fatal(err)
			}
		}
		if sealed {
			activation.Seal = atSealer{}.seal(activation)
		}
		if err := store.Activate(ctx, activation); err != nil {
			t.Fatal(err)
		}
		return activation
	}
	first := activate(publish.Activation{ReleaseID: "r1", At: start, By: "anna"}, true)
	second := activate(publish.Activation{ReleaseID: "r2", At: start.Add(time.Minute), By: "anna"}, true)
	activate(publish.Activation{ReleaseID: "r3", At: start.Add(2 * time.Minute), By: "mallory"}, false)
	activate(first, false) // the first one put back, past Camus: the pointer and the end of the history

	last, release, err := publish.LastSealed(ctx, store, atSealer{})
	if err != nil || last == nil || !last.Is(&second) || release == nil || release.ID != "r2" {
		t.Fatalf("the last sealed one: %+v %+v %v", last, release, err)
	}
	active, err := store.Active(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !publish.PutBack(active, last) {
		t.Error("the first one put back is taken")
	}
	if publish.PutBack(&second, last) {
		t.Error("the last one is refused")
	}
	rollback := publish.Activation{ReleaseID: "r1", At: start.Add(3 * time.Minute), By: "anna"}
	if publish.PutBack(&rollback, last) {
		t.Error("a rollback is refused")
	}
	if publish.PutBack(active, nil) {
		t.Error("where there is nothing to compare with, an activation counts as put back")
	}
	if last, _, err := publish.LastSealed(ctx, store, nil); err != nil || last != nil {
		t.Errorf("without a sealer: %+v %v", last, err)
	}
}
