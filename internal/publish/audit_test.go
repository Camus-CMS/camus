package publish_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/audit/audittest"
	"github.com/camus-cms/camus/internal/publish"
)

func TestTheAuditedStoreTellsOfReleasesActivationsAndApprovals(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	rec := &audittest.Recorder{}
	setup.pub.Store = publish.Audited(setup.pub.Store, rec)

	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	request := setup.submit("carl", "/sites/demo/news")
	if _, err := setup.pub.Approve(audit.WithRequest(ctx, "r-approve"), request.ID, "dora", "looks good"); err != nil {
		t.Fatal(err)
	}
	created := rec.Find(audit.ActionReleaseCreate)
	if len(created) != 1 || created[0].Target["release"] != request.ID || created[0].Details["author"] != "carl" ||
		created[0].Details["message"] != "m" {
		t.Fatalf("the release of the request is written once: %+v", created)
	}
	submitted := rec.Find(audit.ActionApproval + publish.ActionSubmitted)
	if len(submitted) != 1 || submitted[0].Target["request"] != request.ID || submitted[0].Details["by"] != "carl" {
		t.Fatalf("the submission: %+v", submitted)
	}
	approved := rec.Find(audit.ActionApproval + publish.ActionApproved)
	if len(approved) != 1 || approved[0].Details["note"] != "looks good" || approved[0].Request != "r-approve" {
		t.Fatalf("the approval: %+v", approved)
	}
	activated := rec.Find(audit.ActionReleaseActivate)
	if len(activated) != 1 || activated[0].Target["release"] != request.ID ||
		activated[0].Details["approval"] != request.ID || activated[0].Details["by"] != "dora" {
		t.Fatalf("the activation: %+v", activated)
	}
}

func TestWhatTheAuditRefusesDoesNotGoLive(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	before := setup.live()
	rec := &audittest.Recorder{}
	rec.Fail(func(event audit.Event) bool { return event.Action == audit.ActionReleaseActivate })
	setup.pub.Store = publish.Audited(setup.pub.Store, rec)

	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	_, err := setup.pub.Publish(ctx, setup.work, publish.Options{Author: "anna", Activate: true})
	if !errors.Is(err, audittest.ErrRefused) {
		t.Fatalf("want the recorder's error, got %v", err)
	}
	if setup.live().ID != before.ID {
		t.Fatal("a release the audit cannot record as going live does not go live")
	}
	if err := setup.pub.Store.DeleteRelease(ctx, before.ID); err != nil {
		t.Fatal(err)
	}
	if deleted := rec.Find(audit.ActionReleaseDelete); len(deleted) != 1 || deleted[0].Target["release"] != before.ID {
		t.Fatalf("the deletion: %+v", deleted)
	}
}

// sealer seals what the recorder recorded before: an activation the log does not name it refuses.
type sealer struct {
	rec    *audittest.Recorder
	refuse bool
}

func (s *sealer) Seal(_ context.Context, activation publish.Activation, release *publish.Release) (string, error) {
	recorded := s.rec.Find(audit.ActionReleaseActivate)
	if s.refuse || len(recorded) == 0 || recorded[len(recorded)-1].Details["at"] != activation.At.Format(time.RFC3339Nano) {
		return "", errors.New("the log does not name the activation")
	}
	return "sealed " + release.ID + " " + release.Root, nil
}

func (s *sealer) Check(_ context.Context, activation publish.Activation, release *publish.Release) error {
	if activation.Seal != "sealed "+release.ID+" "+release.Root {
		return errors.New("not sealed")
	}
	return nil
}

// Below the audited store, an activation is recorded, then sealed, then written; one that cannot be sealed does not go
// live. ReleaseOf takes a release that went live only with a seal that checks.
func TestAnActivationIsRecordedThenSealedThenWritten(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	rec, raw := &audittest.Recorder{}, setup.pub.Store
	seals := &sealer{rec: rec}
	setup.pub.Store = publish.Audited(publish.Sealed(raw, seals), rec)

	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	if _, err := setup.pub.Publish(ctx, setup.work, publish.Options{Author: "anna", Activate: true}); err != nil {
		t.Fatal(err)
	}
	live, err := raw.Active(ctx)
	if err != nil || !strings.HasPrefix(live.Seal, "sealed "+live.ReleaseID) {
		t.Fatalf("the activation written: %+v %v", live, err)
	}
	if release, err := publish.ReleaseOf(ctx, raw, seals, *live); err != nil || release.ID != live.ReleaseID {
		t.Fatalf("the release of a sealed activation: %v %v", release, err)
	}
	unsealed := *live
	unsealed.Seal = ""
	if _, err := publish.ReleaseOf(ctx, raw, seals, unsealed); !errors.Is(err, publish.ErrUnsealed) {
		t.Fatalf("an activation without its seal: %v", err)
	}

	seals.refuse = true
	setup.write("anna", "/sites/demo/news/a.yaml", "A3")
	if _, err := setup.pub.Publish(ctx, setup.work, publish.Options{Author: "anna", Activate: true}); err == nil {
		t.Fatal("an activation that is not sealed went live")
	}
	if after, err := raw.Active(ctx); err != nil || after.ReleaseID != live.ReleaseID {
		t.Fatalf("what is live: %+v %v", after, err)
	}
}

// witness is a recorder that vouches for the log of the approvals while it is not told otherwise.
type witness struct {
	audittest.Recorder
	refuse bool
	seen   int
}

func (w *witness) VouchApprovals(_ context.Context, events []publish.ApprovalEvent) error {
	w.seen = len(events)
	if w.refuse {
		return fmt.Errorf("%w: an event it did not hear of", publish.ErrApprovalsChanged)
	}
	return nil
}

// Where the recorder vouches for the log of the approvals, the approval decides by it only as far as it does.
func TestTheApprovalDecidesOnlyByALogItsWitnessVouchesFor(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	rec := &witness{}
	setup.pub.Store = publish.Audited(setup.pub.Store, rec)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	request := setup.submit("carl", "/sites/demo/news")
	if requests, err := setup.pub.Requests(ctx); err != nil || len(requests) != 1 || rec.seen != 1 {
		t.Fatalf("the log it vouches for: %v %v, %d events", requests, err, rec.seen)
	}
	rec.refuse = true
	if _, err := setup.pub.Requests(ctx); !errors.Is(err, publish.ErrApprovalsChanged) {
		t.Fatalf("a log it does not vouch for: %v", err)
	}
	if _, err := setup.pub.Approve(ctx, request.ID, "dora", ""); !errors.Is(err, publish.ErrApprovalsChanged) {
		t.Fatalf("nothing is decided by it: %v", err)
	}
}

// failingApprovals is a store that cannot append to the log of the approvals.
type failingApprovals struct{ publish.Store }

func (failingApprovals) AppendApproval(context.Context, publish.ApprovalEvent) error {
	return errors.New("disk full")
}

// An event of the approval its log could not take is told to the recorder once more, as failed: it knows the log
// lacks it.
func TestAnEventTheApprovalLogDoesNotTakeIsToldAsFailed(t *testing.T) {
	setup := newApprovalSetup(t)
	rec := &audittest.Recorder{}
	setup.pub.Store = publish.Audited(failingApprovals{setup.pub.Store}, rec)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	_, err := setup.pub.Submit(as("carl"), setup.work, publish.Options{Author: "carl", Paths: []string{"/sites/demo/news"}},
		publish.SubmitRules{})
	if err == nil {
		t.Fatal("the submission fails")
	}
	submitted := rec.Find(audit.ActionApproval + publish.ActionSubmitted)
	if len(submitted) != 2 || submitted[0].Result != "" || submitted[1].Result != audit.ResultFailed ||
		submitted[1].Target["request"] != submitted[0].Target["request"] {
		t.Fatalf("told before, and as failed after: %+v", submitted)
	}
}
