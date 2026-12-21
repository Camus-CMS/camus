package server_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	releases "github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/server"
)

type scheduled struct {
	ID            string    `json:"id"`
	State         string    `json:"state"`
	LiveAt        time.Time `json:"live_at"`
	MayReschedule bool      `json:"may_reschedule"`
	MayWithdraw   bool      `json:"may_withdraw"`
}

func TestScheduledPublishing(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Code == 200 })

	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "At its time"), asAnna)
	past := time.Now().Add(-time.Minute).Format(time.RFC3339)
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites":["demo"],"live_at":"`+past+`"}`, asAnna); w.Code != 400 {
		t.Fatalf("a time that passed is refused: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites":["demo"],"live_at":"tomorrow"}`, asAnna); w.Code != 400 {
		t.Fatalf("a time is written as RFC 3339: %d %s", w.Code, w.Body)
	}
	at := time.Now().Add(2 * time.Second).Truncate(time.Second).Add(time.Second)
	w := do(editorial, "POST", "/_camus/api/publish",
		`{"sites":["demo"],"message":"at its time","live_at":"`+at.Format(time.RFC3339)+`"}`, asAnna)
	if w.Code != 201 && w.Code != 202 {
		t.Fatalf("schedule: %d %s", w.Code, w.Body)
	}
	var request scheduled
	decodeJSON(t, w, &request)
	if request.State != "scheduled" || !request.LiveAt.Equal(at) || !request.MayReschedule || !request.MayWithdraw {
		t.Fatalf("it waits for its time, and anna may move it: %+v", request)
	}
	if strings.Contains(do(live, "GET", "/").Body.String(), "At its time") {
		t.Fatal("nothing is live before its time")
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"dry_run":true}`, asBert); !strings.Contains(w.Body.String(), `"held":[{"id":"`+request.ID) {
		t.Fatalf("the dry run of everything names what it leaves out: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+request.ID+"/reschedule", `{"now":true}`, asBert); w.Code != 403 {
		t.Fatalf("bert did not schedule it: %d %s", w.Code, w.Body)
	}
	eventuallyWithin(t, 15*time.Second, "it goes live at its time", func() bool {
		return strings.Contains(do(live, "GET", "/").Body.String(), "At its time")
	})
	var activations []struct {
		By        string    `json:"by"`
		Scheduled time.Time `json:"scheduled"`
		At        time.Time `json:"at"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/activations", asAnna), &activations)
	if last := activations[len(activations)-1]; last.By != "anna" || !last.Scheduled.Equal(at) || last.At.Before(at) {
		t.Fatalf("the activation says when it was to go live, and when it did: %+v", last)
	}
}

func TestAnApprovalForATime(t *testing.T) {
	env := newEnv(t)
	requireApproval(t, env, "")
	editorial := env.handler("editorial")
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Code == 200 })

	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Approved for later"), asEmil)
	later := time.Now().Add(time.Hour).Format(time.RFC3339)
	if w := do(editorial, "POST", "/_camus/api/publish", `{"live_at":"`+later+`"}`, asAnna); w.Code != 403 {
		t.Fatalf("where an approval is required, a time is submitted with the changes: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["demo"],"live_at":"`+later+`"}`, asEmil)
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	var request scheduled
	decodeJSON(t, w, &request)
	if w := do(editorial, "POST", "/_camus/api/approvals/"+request.ID+"/approve", `{"note":"ok"}`, asAnna); w.Code != 200 || !strings.Contains(w.Body.String(), `"scheduled":true`) {
		t.Fatalf("approved before its time: %d %s", w.Code, w.Body)
	}
	list := approvalsOf(t, editorial, asAnna)
	if len(list.Open) != 1 || list.Open[0].State != "scheduled" {
		t.Fatalf("it waits for its time: %+v", list)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+request.ID+"/reschedule", `{"now":true}`, asEmil); w.Code != 403 {
		t.Fatalf("the time of an approved request is not emil's to change: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+request.ID+"/reschedule", `{"now":true}`, asBert); w.Code != 200 {
		t.Fatalf("bert, who may approve it, makes it live now: %d %s", w.Code, w.Body)
	}
	eventually(t, "it is live early", func() bool {
		return strings.Contains(do(live, "GET", "/").Body.String(), "Approved for later")
	})
}

// The editorial server prepares a release with a time before it; the live server makes it live at its time by itself,
// while the editorial server is stopped (as a platform stops one nobody uses), and the editorial server records it at
// its time once it runs again.
func TestAReleasePreparedAheadGoesLiveAtItsTimeWithoutTheEditorialServer(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(env.cfgPath, "editorial")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	editorial, err := server.New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			stop(cancel, editorial)
		}
	})
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Code == 200 })

	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Prepared ahead"), asAnna)
	at := time.Now().Add(3 * time.Second).Truncate(time.Second).Add(time.Second)
	w := do(editorial, "POST", "/_camus/api/publish",
		`{"sites":["demo"],"message":"ahead","live_at":"`+at.Format(time.RFC3339)+`"}`, asAnna)
	if w.Code != 201 && w.Code != 202 {
		t.Fatalf("schedule: %d %s", w.Code, w.Body)
	}
	store, err := releases.NewFSStore(env.releases)
	if err != nil {
		t.Fatal(err)
	}
	var upcoming []releases.Upcoming
	eventually(t, "it is prepared ahead", func() bool {
		upcoming, err = store.Upcoming(context.Background())
		return err == nil && len(upcoming) == 1
	})
	stop(cancel, editorial)
	stopped = true
	history, err := store.History(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(do(live, "GET", "/").Body.String(), "Prepared ahead") {
		t.Fatal("nothing is live before its time")
	}
	eventuallyWithin(t, 15*time.Second, "the live server makes it live at its time", func() bool {
		return strings.Contains(do(live, "GET", "/").Body.String(), "Prepared ahead")
	})
	if time.Now().Before(at) {
		t.Error("it went live before its time")
	}
	if after, err := store.History(context.Background()); err != nil || len(after) != len(history) {
		t.Fatalf("the editorial server is stopped: nothing is recorded yet (%d, %d) %v", len(history), len(after), err)
	}

	again := env.handler("editorial")
	var activations []struct {
		ReleaseID string    `json:"release_id"`
		At        time.Time `json:"at"`
	}
	eventually(t, "the editorial server records it at its time once it runs", func() bool {
		decodeJSON(t, do(again, "GET", "/_camus/api/activations", asAnna), &activations)
		last := activations[len(activations)-1]
		return last.ReleaseID == upcoming[0].ReleaseID && last.At.Equal(at)
	})
}
