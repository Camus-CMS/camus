package publish_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/journal"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
)

// approvalSetup is a publisher whose working tree records every change in a journal, published once in full.
type approvalSetup struct {
	t    *testing.T
	pub  *publish.Publisher
	work *journal.Writer
	disk *resource.Mem // the working tree beneath the journal: a change here comes from outside
}

func newApprovalSetup(t *testing.T) *approvalSetup {
	t.Helper()
	pub, disk, _ := setupTwoSites(t, baseFiles())
	changes := journal.New(resource.NewMem(nil))
	pub.Authors = changes
	vfs := resource.NewVFS()
	if err := vfs.Mount("/", disk); err != nil {
		t.Fatal(err)
	}
	setup := &approvalSetup{
		t:    t,
		pub:  pub,
		disk: disk,
		work: &journal.Writer{RW: vfs, Journal: changes, Hash: pub.HashOf, User: authz.UserFrom},
	}
	if _, err := pub.Publish(context.Background(), setup.work, publish.Options{Author: "root", Activate: true}); err != nil {
		t.Fatal(err)
	}
	return setup
}

func as(user string) context.Context {
	return authz.WithPrincipal(context.Background(), &authz.Principal{User: user})
}

func (s *approvalSetup) write(user, resourcePath, title string) {
	s.t.Helper()
	if err := s.work.Put(as(user), resourcePath, page(title)); err != nil {
		s.t.Fatal(err)
	}
}

func (s *approvalSetup) submit(user string, paths ...string) *publish.ApprovalRequest {
	s.t.Helper()
	r, err := s.pub.Submit(as(user), s.work, publish.Options{Author: user, Message: "m", Paths: paths}, publish.SubmitRules{})
	if err != nil {
		s.t.Fatal(err)
	}
	return r
}

func (s *approvalSetup) live() *publish.Release {
	s.t.Helper()
	activation, err := s.pub.Store.Active(context.Background())
	if err != nil {
		s.t.Fatal(err)
	}
	release, err := s.pub.Store.GetRelease(context.Background(), activation.ReleaseID)
	if err != nil {
		s.t.Fatal(err)
	}
	return release
}

func TestNobodyApprovesTheirOwnChanges(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	before := setup.live()
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	setup.write("bert", "/sites/demo/news/c.yaml", "C")
	request := setup.submit("carl", "/sites/demo/news")
	if request.State != publish.StatePending || !reflect.DeepEqual(request.Authors, []string{"anna", "bert"}) || request.External != 0 {
		t.Fatalf("a pending request by carl with the changes of anna and bert: %+v", request)
	}
	if setup.live().ID != before.ID {
		t.Fatal("submitting must not make anything live")
	}
	if _, err := setup.pub.Approve(ctx, request.ID, "carl", ""); !errors.Is(err, publish.ErrOwnRequest) {
		t.Fatalf("carl submitted it: %v", err)
	}
	if _, err := setup.pub.Approve(ctx, request.ID, "anna", ""); !errors.Is(err, publish.ErrOwnChanges) {
		t.Fatalf("anna wrote a change: %v", err)
	}
	live, err := setup.pub.Approve(ctx, request.ID, "dora", "looks good")
	if err != nil {
		t.Fatal(err)
	}
	if live.ID != request.ID || setup.live().ID != request.ID || content(t, setup.pub, live, "/sites/demo/news/a.yaml") != string(page("A2")) {
		t.Fatalf("the release that was submitted goes live: %s", live.ID)
	}
	activation, _ := setup.pub.Store.Active(ctx)
	if activation.By != "dora" || activation.Approval != request.ID || activation.Emergency {
		t.Fatalf("the activation names who approved which request: %+v", activation)
	}
	approved, err := setup.pub.Request(ctx, request.ID)
	if err != nil || approved.State != publish.StateApproved || approved.Decision.By != "dora" ||
		approved.Decision.Note != "looks good" || approved.Decision.Release != request.ID {
		t.Fatalf("approved: %+v %v", approved, err)
	}
	if _, err := setup.pub.Approve(ctx, request.ID, "erik", ""); !errors.Is(err, publish.ErrRequestDecided) {
		t.Fatalf("a request is approved once: %v", err)
	}
}

func TestAnApprovalLaysItsPathsOntoWhatWentLiveMeanwhile(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	news := setup.submit("anna", "/sites/demo/news")
	setup.write("anna", "/sites/demo/other/b.yaml", "B2")
	// submitted from a workspace: the release laid onto what went live meanwhile still names it
	other, err := setup.pub.Submit(as("anna"), setup.work, publish.Options{
		Author: "anna", Message: "m", Paths: []string{"/sites/demo/other"}, Workspace: "editors",
	}, publish.SubmitRules{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setup.pub.Approve(ctx, news.ID, "bert", ""); err != nil {
		t.Fatal(err)
	}
	setup.write("anna", "/sites/demo/news/a.yaml", "A3")
	again := setup.submit("anna", "/sites/demo/news") // news waits no more: it can be submitted again
	// and then something else goes live with news
	setup.write("root", "/sites/demo/news/a.yaml", "A4")
	direct, err := setup.pub.Publish(ctx, setup.work, publish.Options{
		Author: "root", Activate: true, Paths: []string{"/sites/demo/news"},
	})
	if err != nil {
		t.Fatal(err)
	}
	requests, err := setup.pub.Requests(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stale := map[string]bool{}
	for _, request := range requests {
		stale[request.ID] = request.Stale
	}
	if stale[other.ID] || !stale[again.ID] {
		t.Fatalf("other paths can still go live, the same paths cannot: %v", stale)
	}
	if _, err := setup.pub.Approve(ctx, again.ID, "bert", ""); !errors.Is(err, publish.ErrStale) {
		t.Fatalf("news changed since the request was made: %v", err)
	}

	live, err := setup.pub.Approve(ctx, other.ID, "bert", "")
	if err != nil {
		t.Fatal(err)
	}
	if live.ID == other.ID || live.Parent != direct.ID || !reflect.DeepEqual(live.Paths, []string{"/sites/demo/other"}) ||
		live.Workspace != "editors" {
		t.Fatalf("a new release on top of the live one: %+v", live)
	}
	if got := content(t, setup.pub, live, "/sites/demo/news/a.yaml"); got != string(page("A4")) {
		t.Fatalf("what went live meanwhile stays: %q", got)
	}
	if got := content(t, setup.pub, live, "/sites/demo/other/b.yaml"); got != string(page("B2")) {
		t.Fatalf("the approved change comes on top: %q", got)
	}
	approved, _ := setup.pub.Request(ctx, other.ID)
	if approved.Decision.Release != live.ID {
		t.Fatalf("the approval names the release that went live: %+v", approved.Decision)
	}
}

func TestRejectAndWithdraw(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	first := setup.submit("anna", "/sites/demo/news")
	setup.write("anna", "/sites/blog/index.yaml", "Blog2")
	second := setup.submit("anna", "/sites/blog")
	if err := setup.pub.Reject(ctx, first.ID, "bert", "typo in the title"); err != nil {
		t.Fatal(err)
	}
	if err := setup.pub.Withdraw(ctx, second.ID, "anna"); err != nil {
		t.Fatal(err)
	}
	for id, state := range map[string]string{first.ID: publish.StateRejected, second.ID: publish.StateWithdrawn} {
		request, err := setup.pub.Request(ctx, id)
		if err != nil || request.State != state {
			t.Fatalf("%s: want %s, got %+v %v", id, state, request, err)
		}
		if _, err := setup.pub.Approve(ctx, id, "carl", ""); !errors.Is(err, publish.ErrRequestDecided) {
			t.Fatalf("a decided request cannot be approved: %v", err)
		}
	}
	if _, err := setup.pub.Request(ctx, "nothing"); !errors.Is(err, publish.ErrRequestNotFound) {
		t.Fatalf("an unknown request: %v", err)
	}
}

func TestWhatARequestHoldsGoingLiveWithoutItClosesIt(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	// anna submits her site, and then publishes it herself (a second click in the dialog)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	submitted, err := setup.pub.Submit(
		as("anna"), setup.work, publish.Options{Author: "anna", Message: "m", Sites: []string{"demo"}}, publish.SubmitRules{},
	)
	if err != nil {
		t.Fatal(err)
	}
	setup.write("anna", "/sites/blog/index.yaml", "Blog2")
	blog := setup.submit("anna", "/sites/blog")
	direct, err := setup.pub.Publish(ctx, setup.work, publish.Options{Author: "anna", Activate: true, Sites: []string{"demo"}})
	if err != nil {
		t.Fatal(err)
	}
	closed, err := setup.pub.Request(ctx, submitted.ID)
	if err != nil || closed.State != publish.StatePublished || closed.Stale || closed.Decision.By != "anna" ||
		closed.Decision.Release != direct.ID {
		t.Fatalf("what it holds is live: published directly, by anna, with that release: %+v %v", closed, err)
	}
	if _, err := setup.pub.Approve(ctx, submitted.ID, "bert", ""); !errors.Is(err, publish.ErrRequestDecided) {
		t.Fatalf("there is nothing left to approve: %v", err)
	}
	if waiting, _ := setup.pub.Request(ctx, blog.ID); waiting.State != publish.StatePending || waiting.Stale {
		t.Fatalf("what went live is not what the blog request holds: it waits on: %+v", waiting)
	}

	// a request whose paths went live otherwise stays stale: its changes did not go live
	setup.write("anna", "/sites/demo/other/b.yaml", "B2")
	other := setup.submit("anna", "/sites/demo/other")
	setup.write("root", "/sites/demo/other/b.yaml", "B3")
	if _, err := setup.pub.Publish(ctx, setup.work, publish.Options{
		Author: "root", Activate: true, Paths: []string{"/sites/demo/other"},
	}); err != nil {
		t.Fatal(err)
	}
	if stale, _ := setup.pub.Request(ctx, other.ID); stale.State != publish.StatePending || !stale.Stale {
		t.Fatalf("B3 went live, not B2: %+v", stale)
	}

	// an emergency with the same changes closes a request as well
	emergency, err := setup.pub.EmergencyPublish(
		as("root"), setup.work, publish.Options{Author: "root", Paths: []string{"/sites/blog"}}, "urgent",
	)
	if err != nil {
		t.Fatal(err)
	}
	if closed, _ := setup.pub.Request(ctx, blog.ID); closed.State != publish.StatePublished ||
		closed.Decision.By != "root" || closed.Decision.Release != emergency.ID {
		t.Fatalf("the emergency made it live: %+v", closed)
	}

	// and so does its own release, made live by hand
	setup.write("anna", "/sites/demo/index.yaml", "Home2")
	home := setup.submit("anna", "/sites/demo/index.yaml")
	if err := setup.pub.Activate(ctx, home.ID, "root", "by hand"); err != nil {
		t.Fatal(err)
	}
	if closed, _ := setup.pub.Request(ctx, home.ID); closed.State != publish.StatePublished || closed.Decision.Release != home.ID {
		t.Fatalf("its release is live: %+v", closed)
	}
}

func TestChangesFromOutsideHaveNoAuthor(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	_ = setup.disk.Put(ctx, "/sites/demo/news/a.yaml", page("from git"))
	setup.write("anna", "/sites/demo/news/c.yaml", "C")
	request := setup.submit("anna", "/sites/demo/news")
	if request.External != 1 || !reflect.DeepEqual(request.ExternalPaths, []string{"/sites/demo/news/a.yaml"}) ||
		!reflect.DeepEqual(request.Authors, []string{"anna"}) {
		t.Fatalf("a.yaml was changed outside of Camus: %+v", request)
	}

	if err := setup.pub.Withdraw(ctx, request.ID, "anna"); err != nil {
		t.Fatal(err)
	}
	releases, _ := setup.pub.Store.ListReleases(ctx)
	_, err := setup.pub.Submit(
		as("anna"), setup.work, publish.Options{Author: "anna", Paths: []string{"/sites/demo/news"}},
		publish.SubmitRules{DenyExternal: true},
	)
	var external *publish.ExternalChangesError
	if !errors.As(err, &external) || external.Total != 1 {
		t.Fatalf("refused where external changes are denied: %v", err)
	}
	if after, _ := setup.pub.Store.ListReleases(ctx); len(after) != len(releases) {
		t.Fatal("the refused release is removed again")
	}
}

func TestAnEmergencyIsConfirmedAfterwards(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	setup.write("anna", "/sites/demo/index.yaml", "Wrong rate fixed")
	release, err := setup.pub.EmergencyPublish(
		as("root"), setup.work, publish.Options{Author: "root", Paths: []string{"/sites/demo/index.yaml"}}, "wrong interest rate",
	)
	if err != nil {
		t.Fatal(err)
	}
	activation, _ := setup.pub.Store.Active(ctx)
	if activation.ReleaseID != release.ID || !activation.Emergency || activation.Reason != "emergency: wrong interest rate" {
		t.Fatalf("live at once, as an emergency: %+v", activation)
	}
	request, err := setup.pub.Request(ctx, release.ID)
	if err != nil || request.State != publish.StateEmergency || request.Reason != "wrong interest rate" ||
		!reflect.DeepEqual(request.Authors, []string{"anna"}) {
		t.Fatalf("waits to be confirmed: %+v %v", request, err)
	}
	if _, err := setup.pub.Approve(ctx, request.ID, "bert", ""); !errors.Is(err, publish.ErrRequestDecided) {
		t.Fatalf("an emergency is confirmed, not approved: %v", err)
	}
	if err := setup.pub.Confirm(ctx, request.ID, "root", "", publish.Needs{}); !errors.Is(err, publish.ErrOwnRequest) {
		t.Fatalf("root made it live: %v", err)
	}
	if err := setup.pub.Confirm(ctx, request.ID, "anna", "", publish.Needs{}); !errors.Is(err, publish.ErrOwnChanges) {
		t.Fatalf("anna wrote it: %v", err)
	}
	if err := setup.pub.Confirm(ctx, request.ID, "bert", "ok", publish.Needs{}); err != nil {
		t.Fatal(err)
	}
	if request, _ := setup.pub.Request(ctx, release.ID); request.State != publish.StateConfirmed || request.Decision.By != "bert" {
		t.Fatalf("confirmed: %+v", request)
	}
}

func TestTheGarbageCollectionKeepsPendingRequests(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	pending := setup.submit("anna", "/sites/demo/news")
	setup.write("anna", "/sites/blog/index.yaml", "Blog2")
	rejected := setup.submit("anna", "/sites/blog")
	if err := setup.pub.Reject(ctx, rejected.ID, "bert", "no"); err != nil {
		t.Fatal(err)
	}
	setup.write("anna", "/sites/demo/other/b.yaml", "B2")
	// something else goes live (publishing everything would make the pending request live, which closes it)
	if _, err := setup.pub.Publish(ctx, setup.work, publish.Options{
		Author: "root", Activate: true, Paths: []string{"/sites/demo/other"},
	}); err != nil {
		t.Fatal(err)
	}
	report, err := setup.pub.GC(ctx, publish.GCOptions{KeepLast: 1, PruneUnactivatedOlderThan: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(report.ReleasesPruned, []string{rejected.ID}) {
		t.Fatalf("only the rejected release goes, the pending one stays: %v (pending %s)", report.ReleasesPruned, pending.ID)
	}
}

func TestAChangeWaitsInOneRequest(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	setup.write("anna", "/sites/demo/other/b.yaml", "B2")
	first := setup.submit("anna", "/sites/demo/news")
	submit := func(rules publish.SubmitRules, paths ...string) (*publish.ApprovalRequest, error) {
		return setup.pub.Submit(as("anna"), setup.work, publish.Options{Author: "anna", Paths: paths}, rules)
	}
	for _, paths := range [][]string{{"/sites/demo/news"}, {"/sites/demo"}, nil} {
		var pending *publish.PendingError
		if _, err := submit(publish.SubmitRules{}, paths...); !errors.As(err, &pending) ||
			!reflect.DeepEqual(pending.Requests, []string{first.ID}) {
			t.Fatalf("%v holds what waits already: %v", paths, err)
		}
	}
	if _, err := submit(publish.SubmitRules{Replace: []string{first.ID}}, "/sites/demo/news"); err == nil {
		t.Fatal("nothing changed since it was submitted: it waits already")
	}

	// The overview of changes says what waits, and what changed since.
	diff, err := setup.pub.Diff(ctx, setup.work, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	pending := map[string]publish.Change{}
	for _, change := range diff.Changes {
		pending[change.Path] = change
	}
	if a := pending["/sites/demo/news/a.yaml"]; a.Pending != first.ID || a.PendingChanged {
		t.Fatalf("a.yaml waits as it was submitted: %+v", a)
	}
	if b := pending["/sites/demo/other/b.yaml"]; b.Pending != "" {
		t.Fatalf("b.yaml waits nowhere: %+v", b)
	}
	if diff.Total.Waiting != 1 || diff.Groups[0].Waiting != 1 || !reflect.DeepEqual(diff.Groups[0].Pending, []string{first.ID}) {
		t.Fatalf("one change waits: %+v %+v", diff.Total, diff.Groups[0])
	}
	setup.write("anna", "/sites/demo/news/a.yaml", "A3")
	if diff, _ = setup.pub.Diff(ctx, setup.work, "", 0); diff.Total.Waiting != 0 || !diff.Changes[0].PendingChanged {
		t.Fatalf("a.yaml changed since it was submitted: %+v %+v", diff.Total, diff.Changes[0])
	}

	// Submitted anew, the new request replaces the old one.
	second, err := submit(publish.SubmitRules{Replace: []string{first.ID}}, "/sites/demo/news")
	if err != nil {
		t.Fatal(err)
	}
	if old, _ := setup.pub.Request(ctx, first.ID); old.State != publish.StateReplaced || old.Decision.Release != second.ID {
		t.Fatalf("replaced by the second request: %+v", old)
	}
}

func TestAReplacementTakesTheReplacedPathsAlong(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	setup.write("anna", "/sites/demo/other/b.yaml", "B2")
	first := setup.submit("anna", "/sites/demo/news", "/sites/demo/other")
	setup.write("anna", "/sites/demo/news/a.yaml", "A3")
	options, replaced, err := setup.pub.Replacing(ctx, publish.Options{Paths: []string{"/sites/demo/news/a.yaml"}}, nil)
	if err != nil || len(replaced) != 1 || replaced[0].ID != first.ID {
		t.Fatalf("the first request holds a.yaml: %+v %v", replaced, err)
	}
	second, err := setup.pub.Submit(as("anna"), setup.work, options, publish.SubmitRules{Replace: []string{first.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(second.Paths, []string{"/sites/demo/news", "/sites/demo/other"}) {
		t.Fatalf("b.yaml stays in a request: %v", second.Paths)
	}
	release, _ := setup.pub.Store.GetRelease(ctx, second.ID)
	if got := content(t, setup.pub, release, "/sites/demo/news/a.yaml"); got != string(page("A3")) {
		t.Fatalf("the new state of a.yaml: %q", got)
	}
}

func TestWhatARequestChangesAndWhatDivergedSince(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	setup.write("anna", "/sites/demo/news/c.yaml", "C")
	request := setup.submit("anna", "/sites/demo")
	changing := func(resourcePath string) int {
		t.Helper()
		requests, err := setup.pub.PendingChanging(ctx, resourcePath)
		if err != nil {
			t.Fatal(err)
		}
		return len(requests)
	}
	if changing("/sites/demo/news/a.yaml") != 1 || changing("/sites/demo/news") != 1 {
		t.Fatal("the request changes a.yaml and something in news")
	}
	if changing("/sites/demo/other/b.yaml") != 0 || changing("/sites/demo/other") != 0 {
		t.Fatal("it holds other, but changes nothing there")
	}
	diverged, err := setup.pub.Diverged(ctx, setup.work, request.ID)
	if err != nil || len(diverged) != 0 {
		t.Fatalf("right after submitting nothing diverged: %v %v", diverged, err)
	}
	setup.write("anna", "/sites/demo/news/a.yaml", "A1") // taken back
	if err := setup.work.Delete(as("anna"), "/sites/demo/news/c.yaml"); err != nil {
		t.Fatal(err)
	}
	diverged, err = setup.pub.Diverged(ctx, setup.work, request.ID)
	if err != nil || !reflect.DeepEqual(diverged, []string{"/sites/demo/news/a.yaml", "/sites/demo/news/c.yaml"}) {
		t.Fatalf("both changes were taken back in the working tree: %v %v", diverged, err)
	}
}
