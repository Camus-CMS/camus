package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/server"
)

// lockedBuffer is a log that the server writes from several goroutines.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// auditLine is an event as Camus writes it into its log (see audit.Log).
type auditLine struct {
	Msg     string
	Action  string
	Actor   audit.Actor
	Target  map[string]string
	Before  string
	After   string
	Result  string
	Request string
	Details map[string]any
}

func (b *lockedBuffer) events(t *testing.T) []auditLine {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var events []auditLine
	for _, line := range strings.Split(strings.TrimSpace(b.buf.String()), "\n") {
		var event auditLine
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		if event.Msg == "audit" {
			events = append(events, event)
		}
	}
	return events
}

func TestTheEditorialServerRecordsWhatChanges(t *testing.T) {
	env := newEnv(t)
	cfg, err := config.Load(env.cfgPath, "editorial")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := &lockedBuffer{}
	ed, err := server.New(ctx, cfg, slog.New(slog.NewJSONHandler(log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if w := do(ed, "PUT", "/_camus/api/resources/sites/demo/news/b.yaml", "type: article\ntitle: B\n", asEditor); w.Code >= 300 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if w := do(ed, "GET", "/_camus/api/resources/sites/demo/news/b.yaml", asEditor); w.Code != 200 {
		t.Fatalf("read: %d", w.Code)
	}
	if w := do(ed, "PUT", "/_camus/api/resources/sites/demo/news/c.yaml", "type: article\ntitle: C\n"); w.Code != 401 {
		t.Fatalf("nobody signed in: %d", w.Code)
	}
	publish(t, ed, "first")
	stop(cancel, ed)
	ed.Stop()

	var actions []string
	for _, event := range log.events(t) {
		actions = append(actions, event.Action)
	}
	want := []string{
		audit.ActionServerStart,
		audit.ActionRequestStart, audit.ActionContentWrite, audit.ActionRequestEnd, // the save; the read is none
		audit.ActionRequestStart, // refused
		audit.ActionRequestStart, audit.ActionReleaseCreate, audit.ActionReleaseActivate, audit.ActionRequestEnd,
		audit.ActionServerStop,
	}
	if strings.Join(actions, " ") != strings.Join(want, " ") {
		t.Fatalf("actions:\n%v\nwant\n%v", actions, want)
	}
	events := log.events(t)
	recorded, _ := events[0].Details["config"].(map[string]any)
	sections, _ := recorded["sections"].(map[string]any)
	overrides, _ := recorded["overrides"].(map[string]any)
	if recorded["file"] != cfg.Record().File || sections["mounts"] == nil || overrides["mode"] != "editorial" {
		t.Errorf("the record of the configuration in the start: %v", recorded)
	}
	start, write, end := events[1], events[2], events[3]
	if start.Target["route"] != "PUT /_camus/api/resources/{path...}" || start.Target["path"] != "sites/demo/news/b.yaml" ||
		start.Actor.User != editor || start.Actor.Via != "header" || start.Request == "" {
		t.Fatalf("the start of the save: %+v", start)
	}
	if write.Target["path"] != "/sites/demo/news/b.yaml" || write.Before != "" ||
		!strings.HasPrefix(write.After, "sha256:") || write.Request != start.Request || write.Actor.User != editor {
		t.Fatalf("the write: %+v", write)
	}
	if end.Result != audit.ResultOK || end.Request != start.Request {
		t.Fatalf("the end of the save: %+v", end)
	}
	if refused := events[4]; refused.Result != audit.ResultDenied || refused.Details["reason"] != "unauthenticated" ||
		refused.Target["path"] != "sites/demo/news/c.yaml" {
		t.Fatalf("the refused save: %+v", refused)
	}
	if created, activated := events[6], events[7]; created.Target["release"] == "" ||
		activated.Target["release"] != created.Target["release"] || created.Request != events[5].Request {
		t.Fatalf("the release of the publish: %+v %+v", created, activated)
	}
}
