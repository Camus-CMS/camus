package publish_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/publish"
)

// aheadSetup is a scheduleSetup whose publisher prepares the releases with a time before it, and which notes the
// releases it tells of whenever the upcoming ones change.
func aheadSetup(t *testing.T) (*approvalSetup, *clock, func() []string) {
	t.Helper()
	setup, clk := scheduleSetup(t)
	setup.pub.Ahead = true
	var mu sync.Mutex
	var told []string
	setup.pub.UpcomingChanged = func(_ context.Context, live string) {
		mu.Lock()
		defer mu.Unlock()
		told = append(told, live)
	}
	return setup, clk, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(told)
	}
}

// ahead does what the rounds of the schedule do for the releases prepared ahead until nothing is left to prepare, and
// returns the upcoming releases.
func (s *approvalSetup) ahead() []publish.Upcoming {
	s.t.Helper()
	ctx := context.Background()
	for range 10 {
		if err := s.pub.KeepUpcoming(ctx); err != nil {
			s.t.Fatal(err)
		}
		waiting := false
		for _, preparation := range s.pub.Preparations() {
			if preparation.Kind == publish.KindUpcoming {
				if _, err := s.pub.Wait(ctx, preparation.ID); err != nil {
					s.t.Fatal(err)
				}
				waiting = true
			}
		}
		if !waiting {
			break
		}
	}
	return s.upcoming()
}

func (s *approvalSetup) upcoming() []publish.Upcoming {
	s.t.Helper()
	upcoming, err := s.pub.Store.Upcoming(context.Background())
	if err != nil {
		s.t.Fatal(err)
	}
	return upcoming
}

// contentOf reads a file from the release of an activation.
func (s *approvalSetup) contentOf(activation *publish.Activation, resourcePath string) string {
	s.t.Helper()
	release, err := s.pub.Store.GetRelease(context.Background(), activation.ReleaseID)
	if err != nil {
		s.t.Fatal(err)
	}
	return content(s.t, s.pub, release, resourcePath)
}

// A release with a time is prepared before it and kept beside the active one, which stays; from its time on it is the
// one that is live, whether the editorial server runs then or not, and the editorial server records it at its next
// round, at its time.
func TestAReleaseWithATimeIsPreparedBeforeItAndLiveAtIt(t *testing.T) {
	ctx := context.Background()
	setup, clk, told := aheadSetup(t)
	before := setup.live()
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	at := clk.now().Add(time.Hour)
	request := setup.schedule("root", at, "/sites/demo/news/a.yaml")

	upcoming := setup.ahead()
	if len(upcoming) != 1 {
		t.Fatalf("%d releases prepared ahead, want 1", len(upcoming))
	}
	entry := upcoming[0]
	if entry.Request != request.ID || entry.After != before.ID || !entry.At.Equal(at) || !entry.Scheduled.Equal(at) ||
		entry.By != "root" || entry.Times == "" {
		t.Errorf("it goes live onto what is live, at its time, with the times of its files: %+v", entry)
	}
	if setup.contentOf(&entry.Activation, "/sites/demo/news/a.yaml") != string(page("A2")) ||
		setup.live().ID != before.ID {
		t.Fatal("its release holds the change; what is live stays until its time")
	}
	if got := told(); len(got) == 0 || got[len(got)-1] != before.ID {
		t.Errorf("the live servers are told, with the release live now: %v", got)
	}
	if err := setup.pub.KeepUpcoming(ctx); err != nil {
		t.Fatal(err)
	}
	for _, preparation := range setup.pub.Preparations() {
		if preparation.Kind == publish.KindUpcoming && preparation.State != publish.StateDone {
			t.Errorf("the next round keeps it as it is, and prepares nothing again: %+v", preparation)
		}
	}

	active, _ := setup.pub.Store.Active(ctx)
	live, next := publish.Due(active, upcoming, at.Add(-time.Second))
	if live.ReleaseID != before.ID || !next.Equal(at) {
		t.Errorf("before its time the active release is live, and its time is next: %s %v", live.ReleaseID, next)
	}
	live, next = publish.Due(active, upcoming, at)
	if live.ReleaseID != entry.ReleaseID || !next.IsZero() {
		t.Errorf("from its time on it is live: %s %v", live.ReleaseID, next)
	}

	clk.advance(3 * time.Hour) // the editorial server slept past its time
	setup.due()
	recorded, _ := setup.pub.Store.Active(ctx)
	if !recorded.Is(&entry.Activation) || !recorded.At.Equal(at) || recorded.Times != entry.Times {
		t.Errorf("it is recorded as it went live, at its time: %+v", recorded)
	}
	history, _ := setup.pub.Store.History(ctx)
	if publish.ActiveAt(history, at.Add(time.Minute)).ReleaseID != entry.ReleaseID {
		t.Error("the history knows what was live after its time")
	}
	went, err := setup.pub.Request(ctx, request.ID)
	if err != nil || went.State != publish.StateLive || went.Decision.Release != entry.ReleaseID {
		t.Errorf("the request went live: %+v %v", went, err)
	}
	if len(setup.upcoming()) != 0 || len(history) != 2 {
		t.Errorf("nothing is left ahead, and nothing else went live: %d %d", len(setup.upcoming()), len(history))
	}
	for _, preparation := range setup.pub.Preparations() {
		if preparation.Kind == publish.KindScheduled {
			t.Errorf("it is not prepared again at its time: %+v", preparation)
		}
	}
}

// Releases with times one after the other are prepared one onto the other, each holding what goes live before it.
func TestReleasesWithTimesArePreparedOneOntoTheOther(t *testing.T) {
	ctx := context.Background()
	setup, clk, _ := aheadSetup(t)
	before := setup.live()
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	first := setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo/news/a.yaml")
	setup.write("anna", "/sites/demo/other/b.yaml", "B2")
	second := setup.schedule("root", clk.now().Add(2*time.Hour), "/sites/demo/other/b.yaml")
	setup.write("anna", "/sites/demo/index.yaml", "Home2")
	late := setup.schedule("root", clk.now().Add(30*time.Hour), "/sites/demo/index.yaml")

	upcoming := setup.ahead()
	if len(upcoming) != 2 || upcoming[0].Request != first.ID || upcoming[1].Request != second.ID {
		t.Fatalf("the two within a day are prepared in the order of their times: %+v", upcoming)
	}
	if upcoming[0].After != before.ID || upcoming[1].After != upcoming[0].ReleaseID {
		t.Errorf("each goes live onto the one before it: %+v", upcoming)
	}
	if setup.contentOf(&upcoming[1].Activation, "/sites/demo/news/a.yaml") != string(page("A2")) ||
		setup.contentOf(&upcoming[1].Activation, "/sites/demo/other/b.yaml") != string(page("B2")) ||
		setup.contentOf(&upcoming[1].Activation, "/sites/demo/index.yaml") != string(page("Home1")) {
		t.Error("the second holds the first, and not what goes live later")
	}

	clk.advance(150 * time.Minute)
	setup.due()
	history, _ := setup.pub.Store.History(ctx)
	if len(history) != 3 || history[1].ReleaseID != upcoming[0].ReleaseID ||
		history[2].ReleaseID != upcoming[1].ReleaseID || !history[1].At.Equal(upcoming[0].At) {
		t.Fatalf("both are recorded, in their order and at their times: %+v", history)
	}
	if again := setup.ahead(); len(again) != 0 {
		t.Errorf("the last is more than a day away: %+v", again)
	}
	clk.advance(4 * time.Hour)
	if again := setup.ahead(); len(again) != 1 || again[0].Request != late.ID {
		t.Errorf("the last is prepared once it is within a day: %+v", again)
	}
}

// A release that goes live before the upcoming ones takes them off; the next round prepares them anew onto it.
func TestAPublishBeforeTheTimeTakesThePreparedReleasesOff(t *testing.T) {
	ctx := context.Background()
	setup, clk, _ := aheadSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	request := setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo/news/a.yaml")
	if len(setup.ahead()) != 1 {
		t.Fatal("it is prepared ahead")
	}
	setup.write("anna", "/sites/demo/other/b.yaml", "B2")
	published, err := setup.pub.Publish(ctx, setup.work, publish.Options{Author: "root", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(setup.upcoming()) != 0 {
		t.Fatal("what went live before it takes it off")
	}
	upcoming := setup.ahead()
	if len(upcoming) != 1 || upcoming[0].Request != request.ID || upcoming[0].After != published.ID {
		t.Fatalf("it is prepared anew onto what went live: %+v", upcoming)
	}
	if setup.contentOf(&upcoming[0].Activation, "/sites/demo/news/a.yaml") != string(page("A2")) ||
		setup.contentOf(&upcoming[0].Activation, "/sites/demo/other/b.yaml") != string(page("B2")) {
		t.Error("it holds what went live before it")
	}

	if err := setup.pub.Activate(ctx, published.Parent, "root", "back"); err != nil {
		t.Fatal(err)
	}
	if len(setup.upcoming()) != 0 {
		t.Error("a rollback takes it off as well")
	}
}

// What happens to a request that waits for its time (withdrawn, given another time) takes its prepared release off at
// once, and those after it: the live servers must not make it live, even if the editorial server sleeps until then.
func TestWithdrawingARequestTakesItsPreparedReleaseOffAtOnce(t *testing.T) {
	ctx := context.Background()
	setup, clk, _ := aheadSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	first := setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo/news/a.yaml")
	setup.write("anna", "/sites/demo/other/b.yaml", "B2")
	second := setup.schedule("root", clk.now().Add(2*time.Hour), "/sites/demo/other/b.yaml")
	if len(setup.ahead()) != 2 {
		t.Fatal("both are prepared ahead")
	}
	later := clk.now().Add(3 * time.Hour)
	if _, err := setup.pub.Reschedule(ctx, second.ID, "root", publish.When{At: later}); err != nil {
		t.Fatal(err)
	}
	if upcoming := setup.upcoming(); len(upcoming) != 1 || upcoming[0].Request != first.ID {
		t.Fatalf("given another time, it is taken off: %+v", upcoming)
	}
	if upcoming := setup.ahead(); len(upcoming) != 2 || !upcoming[1].At.Equal(later) {
		t.Fatalf("and prepared for its new time: %+v", upcoming)
	}
	if err := setup.pub.Withdraw(ctx, first.ID, "root"); err != nil {
		t.Fatal(err)
	}
	if upcoming := setup.upcoming(); len(upcoming) != 0 {
		t.Fatalf("withdrawn, it is taken off, and the one after it: %+v", upcoming)
	}
	upcoming := setup.ahead()
	if len(upcoming) != 1 || upcoming[0].Request != second.ID ||
		setup.contentOf(&upcoming[0].Activation, "/sites/demo/news/a.yaml") != string(page("A1")) {
		t.Errorf("the other is prepared without it: %+v", upcoming)
	}
}

// While its release waits to be prepared ahead, a request is not on its way live: it can be given another time, and
// its time still counts for the schedule; what was prepared for the old time is left once it is ready, and the next
// round prepares it for the new one.
func TestARequestCanBeMovedWhileItsReleaseIsPreparedAhead(t *testing.T) {
	ctx := context.Background()
	setup, clk, _ := aheadSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	at := clk.now().Add(time.Hour)
	request := setup.schedule("root", at, "/sites/demo/news/a.yaml")
	run := setup.pub.HoldQueue()
	if err := setup.pub.KeepUpcoming(ctx); err != nil {
		t.Fatal(err)
	}
	preparing := ""
	for _, preparation := range setup.pub.Preparations() {
		if preparation.Kind == publish.KindUpcoming && preparation.State != publish.StateDone {
			preparing = preparation.ID
		}
	}
	if preparing == "" {
		t.Fatal("its release waits to be prepared ahead")
	}
	described, err := setup.pub.Request(ctx, request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if described.Approving {
		t.Error("being prepared ahead, it is not on its way live")
	}
	if next, err := setup.pub.GoLiveDue(ctx); err != nil || !next.Equal(at) {
		t.Errorf("its time is the next one: %s %v", next, err)
	}
	later := clk.now().Add(2 * time.Hour)
	if _, err := setup.pub.Reschedule(ctx, request.ID, "root", publish.When{At: later}); err != nil {
		t.Fatalf("it is moved while it is prepared: %v", err)
	}
	run()
	if _, err := setup.pub.Wait(ctx, preparing); err != nil {
		t.Fatal(err)
	}
	if upcoming := setup.upcoming(); len(upcoming) != 0 {
		t.Fatalf("what was prepared for the old time is left: %+v", upcoming)
	}
	if upcoming := setup.ahead(); len(upcoming) != 1 || !upcoming[0].At.Equal(later) {
		t.Errorf("and prepared for its new time: %+v", upcoming)
	}
}

// The garbage collection keeps a release prepared ahead and the times of its files: the live servers make it live
// without the editorial server.
func TestTheGarbageCollectionKeepsTheReleasesPreparedAhead(t *testing.T) {
	ctx := context.Background()
	setup, clk, _ := aheadSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo/news/a.yaml")
	setup.write("anna", "/sites/demo/other/b.yaml", "B2")
	if _, err := setup.pub.Publish(ctx, setup.work, publish.Options{Author: "root", Activate: true}); err != nil {
		t.Fatal(err)
	}
	upcoming := setup.ahead()
	if len(upcoming) != 1 {
		t.Fatal("it is prepared ahead")
	}
	time.Sleep(time.Millisecond)
	if _, err := setup.pub.GC(ctx, publish.GCOptions{
		KeepLast: 1, Grace: time.Nanosecond, PruneUnactivatedOlderThan: time.Nanosecond,
		PruneActivatedOlderThan: time.Nanosecond,
	}); err != nil {
		t.Fatal(err)
	}
	if setup.contentOf(&upcoming[0].Activation, "/sites/demo/news/a.yaml") != string(page("A2")) {
		t.Error("its release stays")
	}
	if _, err := setup.pub.Store.GetTree(ctx, upcoming[0].Times); err != nil {
		t.Errorf("the times of its files stay: %v", err)
	}
}

// Nothing is prepared ahead where the activations are sealed: the seal names an activation the editorial server makes.
func TestNothingIsPreparedAheadWhereTheActivationsAreSealed(t *testing.T) {
	ctx := context.Background()
	setup, _ := scheduleSetup(t)
	sealed := publish.Sealed(setup.pub.Store, atSealer{})
	entry := publish.Upcoming{Activation: publish.Activation{ReleaseID: setup.live().ID, At: time.Now()}}
	if err := sealed.SetUpcoming(ctx, []publish.Upcoming{entry}); !errors.Is(err, publish.ErrSealedAhead) {
		t.Errorf("refused: %v", err)
	}
	if err := sealed.SetUpcoming(ctx, nil); err != nil {
		t.Errorf("none is no release ahead: %v", err)
	}
}

// Due follows the chain of the upcoming releases from the active one: one recorded already is passed over, one that
// goes live onto another release ends it, and two at the same time go live one after the other.
func TestDueFollowsTheChainOfTheUpcomingReleases(t *testing.T) {
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	active := &publish.Activation{ReleaseID: "a", At: at.Add(-time.Hour)}
	entry := func(id, after string, offset time.Duration) publish.Upcoming {
		return publish.Upcoming{Activation: publish.Activation{ReleaseID: id, At: at.Add(offset)}, After: after}
	}
	upcoming := []publish.Upcoming{entry("b", "a", 0), entry("c", "b", 0), entry("d", "c", time.Hour)}
	for _, test := range []struct {
		name     string
		active   *publish.Activation
		upcoming []publish.Upcoming
		now      time.Time
		live     string
		next     time.Time
	}{
		{"before", active, upcoming, at.Add(-time.Minute), "a", at},
		{"at the same time", active, upcoming, at, "c", at.Add(time.Hour)},
		{"all", active, upcoming, at.Add(2 * time.Hour), "d", time.Time{}},
		{"recorded", &publish.Activation{ReleaseID: "b", At: at}, upcoming, at, "c", at.Add(time.Hour)},
		{"onto another", &publish.Activation{ReleaseID: "x", At: at}, upcoming, at.Add(2 * time.Hour), "x", time.Time{}},
		{"nothing live", nil, []publish.Upcoming{entry("b", "", 0)}, at, "b", time.Time{}},
		{"none", active, nil, at, "a", time.Time{}},
	} {
		live, next := publish.Due(test.active, test.upcoming, test.now)
		if live == nil || live.ReleaseID != test.live || !next.Equal(test.next) {
			t.Errorf("%s: %+v %v, want %s %v", test.name, live, next, test.live, test.next)
		}
	}
}

// The upcoming releases are written whole and read by another process, from a directory and from a bucket; none
// removes them.
func TestTheStoresKeepTheUpcomingReleases(t *testing.T) {
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	upcoming := []publish.Upcoming{{
		Activation: publish.Activation{ReleaseID: "b", At: at, By: "root", Scheduled: at, Times: "t"},
		After:      "a", Request: "r",
	}}
	check := func(t *testing.T, write, read publish.Store) {
		ctx := context.Background()
		if got, err := read.Upcoming(ctx); err != nil || got != nil {
			t.Fatalf("none at first: %+v %v", got, err)
		}
		if err := write.SetUpcoming(ctx, upcoming); err != nil {
			t.Fatal(err)
		}
		for range 2 { // the second time a bucket answers that nothing changed
			got, err := read.Upcoming(ctx)
			if err != nil || len(got) != 1 || got[0].After != "a" || got[0].Request != "r" ||
				!got[0].Activation.Is(&upcoming[0].Activation) || got[0].Times != "t" {
				t.Fatalf("read: %+v %v", got, err)
			}
		}
		if err := write.SetUpcoming(ctx, nil); err != nil {
			t.Fatal(err)
		}
		if got, err := read.Upcoming(ctx); err != nil || got != nil {
			t.Errorf("removed: %+v %v", got, err)
		}
		if err := write.SetUpcoming(ctx, nil); err != nil {
			t.Errorf("removed twice: %v", err)
		}
	}
	t.Run("directory", func(t *testing.T) {
		dir := t.TempDir()
		write, err := publish.NewFSStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		read, err := publish.NewFSStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		check(t, write, read)
	})
	eachService(t, func(t *testing.T, server service) { check(t, server.store(t), server.store(t)) })
}

// A request whose prepared release the live servers made live at its time is live, even before the editorial server
// recorded it: it can no longer be withdrawn or moved.
func TestARequestLiveByItsPreparedReleaseCannotBeWithdrawn(t *testing.T) {
	ctx := context.Background()
	setup, clk, _ := aheadSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	request := setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo/news/a.yaml")
	upcoming := setup.ahead()
	if len(upcoming) != 1 {
		t.Fatal("it is prepared ahead")
	}
	clk.advance(time.Hour + time.Second)
	if err := setup.pub.Withdraw(ctx, request.ID, "root"); !errors.Is(err, publish.ErrRequestDecided) {
		t.Fatalf("withdrawn after it went live: %v", err)
	}
	if _, err := setup.pub.Reschedule(ctx, request.ID, "root", publish.When{At: clk.now().Add(time.Hour)}); !errors.Is(err, publish.ErrRequestDecided) {
		t.Fatalf("moved after it went live: %v", err)
	}
	went, err := setup.pub.Request(ctx, request.ID)
	if err != nil || went.State != publish.StateLive || setup.live().ID != upcoming[0].ReleaseID {
		t.Errorf("it is recorded as live: %+v %v", went, err)
	}
}

// Where nothing is prepared ahead any more (the activations are sealed now), the releases prepared before go: those
// whose time came are recorded, the others go live at their times as without them.
func TestReleasesPreparedBeforeGoWhereNothingIsPreparedAhead(t *testing.T) {
	ctx := context.Background()
	setup, clk, _ := aheadSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	first := setup.schedule("root", clk.now().Add(time.Hour), "/sites/demo/news/a.yaml")
	setup.write("anna", "/sites/demo/other/b.yaml", "B2")
	setup.schedule("root", clk.now().Add(2*time.Hour), "/sites/demo/other/b.yaml")
	if len(setup.ahead()) != 2 {
		t.Fatal("both are prepared ahead")
	}
	setup.pub.Ahead = false
	clk.advance(time.Hour + time.Second)
	setup.due()
	if went, err := setup.pub.Request(ctx, first.ID); err != nil || went.State != publish.StateLive {
		t.Errorf("the first is recorded: %+v %v", went, err)
	}
	if upcoming := setup.upcoming(); len(upcoming) != 0 {
		t.Errorf("the second is taken off: %+v", upcoming)
	}
	clk.advance(time.Hour)
	setup.due()
	if setup.liveContent("/sites/demo/other/b.yaml") != string(page("B2")) {
		t.Error("the second goes live at its time all the same")
	}
}
