package publish_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/publish"
)

// clock is a time of day that a test moves on.
type clock struct {
	mu sync.Mutex
	at time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// scheduleSetup is an approvalSetup whose publisher runs on a clock.
func scheduleSetup(t *testing.T) (*approvalSetup, *clock) {
	t.Helper()
	setup := newApprovalSetup(t)
	clk := &clock{at: time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)}
	setup.pub.Now = clk.now
	return setup, clk
}

// schedule schedules paths to go live at at, needing no approval, and waits until its release is prepared.
func (s *approvalSetup) schedule(user string, at time.Time, paths ...string) *publish.ApprovalRequest {
	s.t.Helper()
	options := publish.Options{Author: user, Message: "m", Paths: paths, LiveAt: at}
	request, err := s.pub.BeginSchedule(as(user), s.work, options, publish.SubmitRules{})
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.pub.Wait(context.Background(), request.ID); err != nil {
		s.t.Fatal(err)
	}
	request, err = s.pub.Request(context.Background(), request.ID)
	if err != nil {
		s.t.Fatal(err)
	}
	return request
}

// due makes live what is due and waits until it is.
func (s *approvalSetup) due() {
	s.t.Helper()
	ctx := context.Background()
	if _, err := s.pub.GoLiveDue(ctx); err != nil {
		s.t.Fatal(err)
	}
	for _, preparation := range s.pub.Preparations() {
		if _, err := s.pub.Wait(ctx, preparation.ID); err != nil {
			s.t.Fatal(err)
		}
	}
}

func (s *approvalSetup) liveContent(resourcePath string) string {
	s.t.Helper()
	return content(s.t, s.pub, s.live(), resourcePath)
}

func TestAScheduledReleaseGoesLiveAtItsTime(t *testing.T) {
	ctx := context.Background()
	setup, clk := scheduleSetup(t)
	before := setup.live()
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	at := clk.now().Add(time.Hour)
	request := setup.schedule("root", at, "/sites/demo")
	if request.State != publish.StateScheduled || !request.LiveAt.Equal(at) {
		t.Fatalf("it waits for its time: %+v", request)
	}
	if !reflect.DeepEqual(request.Paths, []string{"/sites/demo/news/a.yaml"}) {
		t.Errorf("it holds the file it changes, not the site that was chosen: %v", request.Paths)
	}
	next, err := setup.pub.GoLiveDue(ctx)
	if err != nil || !next.Equal(at) || setup.live().ID != before.ID {
		t.Fatalf("nothing goes live before its time, which is next: %v %v", next, err)
	}

	clk.advance(time.Hour + time.Second)
	setup.due()
	if setup.liveContent("/sites/demo/news/a.yaml") != string(page("A2")) {
		t.Fatal("at its time it is live")
	}
	activation, _ := setup.pub.Store.Active(ctx)
	if activation.By != "root" || !activation.Scheduled.Equal(at) || activation.Approval != "" ||
		!strings.HasPrefix(activation.Reason, "scheduled for 2026-11-02T09:00:00Z") {
		t.Errorf("the activation says what it was scheduled for: %+v", activation)
	}
	went, err := setup.pub.Request(ctx, request.ID)
	if err != nil || went.State != publish.StateLive || went.WentLive.IsZero() || went.Decision.Release != activation.ReleaseID {
		t.Errorf("the request went live: %+v %v", went, err)
	}
	if next, err := setup.pub.GoLiveDue(ctx); err != nil || !next.IsZero() {
		t.Errorf("nothing is left to go live: %v %v", next, err)
	}
}

func TestWhatIsScheduledStaysOutOfOtherPublishes(t *testing.T) {
	ctx := context.Background()
	setup, clk := scheduleSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	request := setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo/news/a.yaml")
	setup.write("anna", "/sites/demo/other/b.yaml", "B2")

	preview, err := setup.pub.Preview(ctx, setup.work, publish.Options{}, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Held) != 1 || preview.Held[0].ID != request.ID || preview.Held[0].Changes != 1 ||
		preview.Total.Total() != 1 || preview.Changes[0].Path != "/sites/demo/other/b.yaml" {
		t.Fatalf("the dry run leaves the scheduled change out, and names it: %+v", preview)
	}
	var held *publish.HeldError
	if _, err := setup.pub.Publish(ctx, setup.work, publish.Options{
		Author: "root", Activate: true, Paths: []string{"/sites/demo/news/a.yaml"},
	}); !errors.As(err, &held) || !reflect.DeepEqual(held.Requests, []string{request.ID}) {
		t.Fatalf("publishing only what is scheduled is refused: %v", err)
	}
	if _, err := setup.pub.Publish(ctx, setup.work, publish.Options{Author: "root", Activate: true}); err != nil {
		t.Fatal(err)
	}
	if setup.liveContent("/sites/demo/news/a.yaml") != string(page("A1")) ||
		setup.liveContent("/sites/demo/other/b.yaml") != string(page("B2")) {
		t.Fatal("a full publish takes everything but what is scheduled")
	}
	setup.write("anna", "/sites/demo/other/b.yaml", "B3")
	if _, err := setup.pub.EmergencyPublish(ctx, setup.work, publish.Options{Author: "root"}, "now"); err != nil {
		t.Fatal(err)
	}
	if setup.liveContent("/sites/demo/news/a.yaml") != string(page("A1")) {
		t.Fatal("an emergency leaves it out as well")
	}
	if _, err := setup.pub.Submit(as("anna"), setup.work, publish.Options{
		Author: "anna", Message: "m", Paths: []string{"/sites/demo/news/a.yaml"},
	}, publish.SubmitRules{}); !errors.As(err, &held) {
		t.Fatalf("a submission of only what is scheduled is refused: %v", err)
	}
	setup.write("anna", "/sites/demo/news/c.yaml", "C")
	submitted := setup.submit("anna", "/sites/demo/news")
	if release, _ := setup.pub.Store.GetRelease(ctx, submitted.ID); content(t, setup.pub, release, "/sites/demo/news/a.yaml") != string(page("A1")) ||
		content(t, setup.pub, release, "/sites/demo/news/c.yaml") != string(page("C")) {
		t.Fatal("a submission takes what lies beside it, and keeps what is scheduled as it is live")
	}
	if err := setup.pub.Withdraw(ctx, submitted.ID, "anna"); err != nil {
		t.Fatal(err)
	}

	clk.advance(2 * time.Hour)
	setup.due()
	if setup.liveContent("/sites/demo/news/a.yaml") != string(page("A2")) ||
		setup.liveContent("/sites/demo/other/b.yaml") != string(page("B3")) {
		t.Fatal("at its time it goes live on top of what went live in the meantime")
	}
	if _, err := setup.pub.Preview(ctx, setup.work, publish.Options{}, 100); err != nil {
		t.Fatalf("its time passed: nothing is held any more: %v", err)
	}
}

func TestAScheduleHoldsTheFilesItChangesOnly(t *testing.T) {
	ctx := context.Background()
	setup, clk := scheduleSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	request := setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo")
	setup.write("anna", "/sites/demo/news/c.yaml", "C")
	if _, err := setup.pub.Publish(ctx, setup.work, publish.Options{
		Author: "root", Activate: true, Paths: []string{"/sites/demo/news"},
	}); err != nil {
		t.Fatal(err)
	}
	if setup.liveContent("/sites/demo/news/c.yaml") != string(page("C")) {
		t.Fatal("what lies beside a scheduled file goes live")
	}
	if waiting, _ := setup.pub.Request(ctx, request.ID); waiting.Stale {
		t.Fatal("and does not make the schedule stale")
	}
	clk.advance(time.Hour)
	setup.due()
	if setup.liveContent("/sites/demo/news/a.yaml") != string(page("A2")) {
		t.Fatal("it goes live at its time")
	}
}

func TestAScheduleThatCannotGoLiveMissesItsTime(t *testing.T) {
	ctx := context.Background()
	setup, clk := scheduleSetup(t)
	first := setup.live()
	setup.write("root", "/sites/demo/news/a.yaml", "A2")
	if _, err := setup.pub.Publish(ctx, setup.work, publish.Options{Author: "root", Activate: true}); err != nil {
		t.Fatal(err)
	}
	setup.write("anna", "/sites/demo/news/a.yaml", "A3")
	request := setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo/news")
	if err := setup.pub.Activate(ctx, first.ID, "root", "rollback"); err != nil { // A1 again: it changed a.yaml
		t.Fatal(err)
	}
	if waiting, _ := setup.pub.Request(ctx, request.ID); !waiting.Stale || waiting.State != publish.StateScheduled {
		t.Fatalf("it says early that it cannot go live: %+v", waiting)
	}
	if preview, err := setup.pub.Preview(ctx, setup.work, publish.Options{}, 100); err != nil || len(preview.Held) != 1 {
		t.Fatalf("its changes stay held until their time all the same: %+v %v", preview, err)
	}
	clk.advance(time.Hour)
	setup.due()
	missed, err := setup.pub.Request(ctx, request.ID)
	if err != nil || missed.State != publish.StateMissed || missed.Decision.Note == "" || setup.live().ID != first.ID {
		t.Fatalf("it missed its time, and says why: %+v %v", missed, err)
	}
}

func TestAnApprovalBeforeTheTimeSchedulesTheRequest(t *testing.T) {
	ctx := context.Background()
	setup, clk := scheduleSetup(t)
	before := setup.live()
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	at := clk.now().Add(time.Hour)
	submitted, err := setup.pub.Submit(as("anna"), setup.work, publish.Options{
		Author: "anna", Message: "m", Paths: []string{"/sites/demo/news"}, LiveAt: at,
	}, publish.SubmitRules{})
	if err != nil {
		t.Fatal(err)
	}
	if submitted.State != publish.StatePending || !submitted.LiveAt.Equal(at) {
		t.Fatalf("it waits for an approval, with its time: %+v", submitted)
	}
	if preview, err := setup.pub.Preview(ctx, setup.work, publish.Options{}, 100); err != nil ||
		len(preview.Held) != 1 || preview.Held[0].State != publish.StatePending {
		t.Fatalf("what waits for an approval and a time is held: %+v %v", preview, err)
	}
	if live, err := setup.pub.Approve(ctx, submitted.ID, "bert", "ok"); err != nil || live != nil {
		t.Fatalf("approved before its time, it waits for it: %v %v", live, err)
	}
	approved, _ := setup.pub.Request(ctx, submitted.ID)
	if approved.State != publish.StateScheduled || approved.Decision.By != "bert" || setup.live().ID != before.ID {
		t.Fatalf("it is scheduled, approved by bert: %+v", approved)
	}
	clk.advance(time.Hour)
	setup.due()
	activation, _ := setup.pub.Store.Active(ctx)
	if activation.By != "bert" || activation.Approval != submitted.ID || !activation.Scheduled.Equal(at) {
		t.Errorf("the activation names who approved it and when it was to go live: %+v", activation)
	}
	went, _ := setup.pub.Request(ctx, submitted.ID)
	if went.State != publish.StateLive || went.Decision.Action != publish.ActionApproved ||
		went.Decision.By != "bert" || went.Decision.Release != activation.ReleaseID {
		t.Errorf("it went live, and the approval stays its decision: %+v", went)
	}
}

func TestALateApprovalMakesTheRequestLiveAtOnce(t *testing.T) {
	ctx := context.Background()
	setup, clk := scheduleSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	submitted, err := setup.pub.Submit(as("anna"), setup.work, publish.Options{
		Author: "anna", Message: "m", Paths: []string{"/sites/demo/news"}, LiveAt: clk.now().Add(time.Hour),
	}, publish.SubmitRules{})
	if err != nil {
		t.Fatal(err)
	}
	clk.advance(2 * time.Hour)
	live, err := setup.pub.Approve(ctx, submitted.ID, "bert", "")
	if err != nil || live == nil || setup.live().ID != live.ID {
		t.Fatalf("its time passed: it goes live at once: %v %v", live, err)
	}
	if approved, _ := setup.pub.Request(ctx, submitted.ID); approved.State != publish.StateApproved {
		t.Errorf("approved: %+v", approved)
	}
}

func TestAnApproverSetsTheTime(t *testing.T) {
	ctx := context.Background()
	setup, clk := scheduleSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	submitted := setup.submit("anna", "/sites/demo/news")
	at := clk.now().Add(3 * time.Hour)
	if _, err := setup.pub.BeginApprove(ctx, submitted.ID, "bert", "", publish.When{At: clk.now().Add(-time.Minute)}, publish.Needs{}); !errors.Is(err, publish.ErrPastTime) {
		t.Fatalf("a time that passed is refused: %v", err)
	}
	if live, err := setup.pub.BeginApprove(ctx, submitted.ID, "bert", "", publish.When{At: at}, publish.Needs{}); err != nil || live != nil {
		t.Fatalf("approved for a later time: %v %v", live, err)
	}
	approved, _ := setup.pub.Request(ctx, submitted.ID)
	if approved.State != publish.StateScheduled || !approved.LiveAt.Equal(at) {
		t.Fatalf("it waits for the time the approver set: %+v", approved)
	}
}

func TestRescheduleWithdrawAndPublishNow(t *testing.T) {
	ctx := context.Background()
	setup, clk := scheduleSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	request := setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo/news/a.yaml")
	later := clk.now().Add(2 * time.Hour)
	if _, err := setup.pub.Reschedule(ctx, request.ID, "root", publish.When{At: later}); err != nil {
		t.Fatal(err)
	}
	clk.advance(90 * time.Minute)
	setup.due()
	if setup.liveContent("/sites/demo/news/a.yaml") != string(page("A1")) {
		t.Fatal("it goes live at its new time, not the old one")
	}
	live, err := setup.pub.PublishNow(ctx, request.ID, "root")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setup.pub.Wait(ctx, live.ID); err != nil {
		t.Fatal(err)
	}
	activation, _ := setup.pub.Store.Active(ctx)
	if setup.liveContent("/sites/demo/news/a.yaml") != string(page("A2")) || !activation.Scheduled.Equal(clk.now()) {
		t.Fatalf("it is live early: %+v", activation)
	}

	setup.write("anna", "/sites/demo/other/b.yaml", "B2")
	cancelled := setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo/other")
	if err := setup.pub.Withdraw(ctx, cancelled.ID, "root"); err != nil {
		t.Fatal(err)
	}
	if preview, err := setup.pub.Preview(ctx, setup.work, publish.Options{}, 100); err != nil || len(preview.Held) != 0 {
		t.Fatalf("withdrawn, it holds nothing: %+v %v", preview, err)
	}
	if _, err := setup.pub.Reschedule(ctx, cancelled.ID, "root", publish.When{Now: true}); !errors.Is(err, publish.ErrRequestDecided) {
		t.Errorf("a withdrawn request is not made live: %v", err)
	}
}

func TestAScheduleNeedsATimeAhead(t *testing.T) {
	setup, clk := scheduleSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	for _, at := range []time.Time{{}, clk.now().Add(-time.Second)} {
		options := publish.Options{Author: "root", Paths: []string{"/sites/demo/news"}, LiveAt: at}
		if _, err := setup.pub.BeginSchedule(as("root"), setup.work, options, publish.SubmitRules{}); err == nil {
			t.Errorf("%v: refused", at)
		}
	}
}

func TestATimeThatPassedMeanwhileGoesLiveOnStart(t *testing.T) {
	setup, clk := scheduleSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo/news")
	clk.advance(3 * time.Hour) // the editorial server was away

	again := &publish.Publisher{Store: setup.pub.Store, Sites: setup.pub.Sites, Now: clk.now}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	if err := again.Start(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for setup.liveContent("/sites/demo/news/a.yaml") != string(page("A2")) {
		if time.Now().After(deadline) {
			t.Fatal("the start makes it live")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
