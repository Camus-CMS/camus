package app

import (
	"context"
	"os"
	"testing"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/audit/audittest"
)

// registered registers a command for the test and forgets it afterwards, so that the test can run again in the same
// process (go test -count).
func registered(t *testing.T, name string, run func(args []string) int) {
	t.Helper()
	RegisterCommand(name, run)
	t.Cleanup(func() {
		commandsMu.Lock()
		defer commandsMu.Unlock()
		delete(commands, name)
	})
}

func TestARegisteredCommandRunsInsteadOfTheServer(t *testing.T) {
	var got []string
	registered(t, "test-command", func(args []string) int {
		got = args
		return 7
	})
	saved := os.Args
	defer func() { os.Args = saved }()
	os.Args = []string{"camus", "test-command", "verify", "-from", "1"}
	if code := Main(); code != 7 || len(got) != 3 || got[0] != "verify" {
		t.Fatalf("exit code %d, arguments %q", code, got)
	}
}

func TestTheCommandsOfCamusCannotBeReplaced(t *testing.T) {
	for _, name := range []string{"gc", "user", "wake", "test-twice"} {
		if name == "test-twice" {
			registered(t, name, func([]string) int { return 0 })
		}
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("registering %q again panics", name)
				}
			}()
			RegisterCommand(name, func([]string) int { return 0 })
		}()
	}
}

func TestACommandIsRecordedBeforeAndAfter(t *testing.T) {
	rec := &audittest.Recorder{}
	var inside audit.Actor
	code := audited(context.Background(), rec, map[string]any{"command": "user roles"},
		map[string]string{"user": "anna"}, func(ctx context.Context) int {
			inside = audit.ActorFrom(ctx)
			return 0
		})
	events := rec.Events()
	if code != 0 || len(events) != 2 || inside.Via != audit.ViaCommand || inside.User == "" {
		t.Fatalf("exit code %d, actor %+v, events %+v", code, inside, events)
	}
	start, end := events[0], events[1]
	if start.Action != audit.ActionCommandStart || start.Target["user"] != "anna" ||
		start.Details["command"] != "user roles" || end.Action != audit.ActionCommandEnd ||
		end.Result != audit.ResultOK || end.Request != start.Request || start.Request == "" {
		t.Fatalf("events %+v", events)
	}
}

func TestACommandThatCannotBeRecordedDoesNotRun(t *testing.T) {
	rec := &audittest.Recorder{}
	rec.Fail(func(audit.Event) bool { return true })
	ran := false
	code := audited(context.Background(), rec, nil, nil, func(context.Context) int {
		ran = true
		return 0
	})
	if code == 0 || ran {
		t.Fatalf("exit code %d, ran %v", code, ran)
	}
}
