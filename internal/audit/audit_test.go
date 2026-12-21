package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

type kept struct{ events []Event }

func (k *kept) Record(_ context.Context, event Event) error {
	k.events = append(k.events, event)
	return nil
}

func TestRecordTakesActorRequestAndTimeFromTheContext(t *testing.T) {
	rec := &kept{}
	alice := Actor{User: "alice", Roles: []string{"editor"}, Via: "password", IP: "10.0.0.1"}
	ctx := WithRequest(WithActor(context.Background(), alice), "r-1")
	if err := Record(ctx, rec, Event{Action: ActionContentWrite}); err != nil {
		t.Fatal(err)
	}
	got := rec.events[0]
	if got.Actor.User != "alice" || got.Request != "r-1" || got.Time.IsZero() {
		t.Fatalf("event = %+v", got)
	}
	// An event that names its own actor and time keeps them.
	at := time.Date(2026, 3, 3, 14, 0, 0, 0, time.UTC)
	if err := Record(ctx, rec, Event{Action: ActionLogin, Actor: Actor{User: "bob"}, Time: at}); err != nil {
		t.Fatal(err)
	}
	if got := rec.events[1]; got.Actor.User != "bob" || !got.Time.Equal(at) || got.Request != "r-1" {
		t.Fatalf("event = %+v", got)
	}
}

func TestOutsideOfARequestTheServerActs(t *testing.T) {
	rec := &kept{}
	if err := Record(context.Background(), rec, Event{Action: ActionReleaseActivate}); err != nil {
		t.Fatal(err)
	}
	if got := rec.events[0]; got.Actor.Via != ViaServer || got.Actor.User != "" || got.Request != "" {
		t.Fatalf("event = %+v", got)
	}
	if err := Record(context.Background(), nil, Event{Action: ActionLogin}); err != nil {
		t.Fatalf("a nil recorder records nothing, got %v", err)
	}
}

func TestWithoutARegisteredRecorderTheEventsGoIntoTheLog(t *testing.T) {
	var out bytes.Buffer
	rec, err := Open(context.Background(), nil, slog.New(slog.NewJSONHandler(&out, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithActor(context.Background(), Actor{User: "alice", Via: "password"})
	err = Record(ctx, rec, Event{
		Action: ActionContentWrite, Target: map[string]string{"path": "/sites/demo/index.yaml"},
		Before: SHA256("aa"), After: SHA256("bb"), Details: map[string]any{"size": 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	var line struct {
		Msg, Action, Before, After string
		Actor                      Actor
		Target                     map[string]string
		Details                    map[string]any
	}
	if err := json.Unmarshal(out.Bytes(), &line); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	if line.Msg != "audit" || line.Action != ActionContentWrite || line.Actor.User != "alice" ||
		line.Target["path"] != "/sites/demo/index.yaml" || line.Before != "sha256:aa" || line.After != "sha256:bb" ||
		line.Details["size"] != float64(3) {
		t.Fatalf("log line = %s", out.String())
	}
}

func TestNewIDsDiffer(t *testing.T) {
	a, b := NewID(), NewID()
	if len(a) != 32 || a == b {
		t.Fatalf("ids %q and %q", a, b)
	}
}

// starter is a Recorder with work of its own.
type starter struct {
	Log
	started context.Context
	err     error
}

func (s *starter) Start(ctx context.Context) error {
	s.started = ctx
	return s.err
}

func TestStartStartsTheWorkOfARecorder(t *testing.T) {
	ctx := context.Background()
	rec := &starter{}
	if err := Start(ctx, rec); err != nil || rec.started != ctx {
		t.Fatalf("Start: %v, started with %v", err, rec.started)
	}
	rec.err = errors.New("no key")
	if err := Start(ctx, rec); !errors.Is(err, rec.err) {
		t.Fatalf("Start of a recorder that cannot start: %v", err)
	}
	if err := Start(ctx, Log{}); err != nil {
		t.Fatalf("Start of a recorder without work of its own: %v", err)
	}
	if err := Start(ctx, nil); err != nil {
		t.Fatalf("Start without a recorder: %v", err)
	}
}

// watching is a Recorder that watches the working tree.
type watching struct {
	kept
	tree resource.Driver
}

func (w *watching) WatchTree(tree resource.Driver) { w.tree = tree }

// A Recorder that watches the working tree is handed it; one that does not is left alone.
func TestTheWorkingTreeGoesToAWatcher(t *testing.T) {
	tree := resource.NewMem(nil)
	rec := &watching{}
	WatchTree(rec, tree)
	if rec.tree != tree {
		t.Errorf("the watcher has %v", rec.tree)
	}
	WatchTree(&kept{}, tree)
	WatchTree(nil, tree)
}
