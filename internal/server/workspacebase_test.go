package server

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/publish"
)

// timeSealer seals an activation with its release and its time, as a key does.
type timeSealer struct{}

func (timeSealer) seal(activation publish.Activation) string {
	return "sealed " + activation.ReleaseID + " " + activation.At.UTC().Format(time.RFC3339Nano)
}

func (s timeSealer) Seal(_ context.Context, activation publish.Activation, _ *publish.Release) (string, error) {
	return s.seal(activation), nil
}

func (s timeSealer) Check(_ context.Context, activation publish.Activation, _ *publish.Release) error {
	if activation.Seal != s.seal(activation) {
		return errors.New("the seal does not fit")
	}
	return nil
}

// The workspaces stand on what is live with a seal, and never on an earlier activation put back: neither once they
// stand on a later one, nor where they stand on nothing yet, where the last activation of the history stands in for
// it. What a workspace publishes would undo what went live after it otherwise. A rollback they follow.
func TestTheWorkspacesStandOnNoActivationPutBack(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := publish.NewFSStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	activate := func(id string, at time.Time) publish.Activation {
		t.Helper()
		if _, err := store.GetRelease(ctx, id); errors.Is(err, publish.ErrReleaseNotFound) {
			if err := store.PutRelease(ctx, &publish.Release{ID: id, CreatedAt: at}); err != nil {
				t.Fatal(err)
			}
		}
		activation := publish.Activation{ReleaseID: id, At: at, By: "anna"}
		activation.Seal = timeSealer{}.seal(activation)
		if err := store.Activate(ctx, activation); err != nil {
			t.Fatal(err)
		}
		return activation
	}
	stands := func(base func(context.Context) (interface{ Revision() string }, error)) string {
		t.Helper()
		got, err := base(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return got.Revision()
	}
	open := func() func(context.Context) (interface{ Revision() string }, error) {
		base := liveBase(store, timeSealer{})
		return func(ctx context.Context) (interface{ Revision() string }, error) { return base(ctx) }
	}

	first := activate("r1", start)
	activate("r2", start.Add(time.Minute))
	running := open()
	if got := stands(running); got != "r2" {
		t.Fatalf("they stand on %q", got)
	}
	line, err := json.Marshal(first) // put back past Camus
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ACTIVE"), line, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := stands(running); got != "r2" {
		t.Errorf("they went back to %q", got)
	}
	if got := stands(open()); got != "r2" {
		t.Errorf("standing on nothing yet, they took %q", got)
	}

	activate("r1", start.Add(2*time.Minute)) // a rollback through Camus
	if got := stands(running); got != "r1" {
		t.Errorf("after a rollback they stand on %q", got)
	}
}
