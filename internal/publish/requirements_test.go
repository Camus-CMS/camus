package publish_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/audit/audittest"
	"github.com/camus-cms/camus/internal/publish"
)

// The approvals a request needs where rules ask for more than one: compliance and the legal department.
var complianceAndLegal = []publish.Requirement{{Name: "compliance", Count: 1}, {Name: "legal", Count: 1}}

func needs(as ...string) publish.Needs {
	return publish.Needs{Requirements: complianceAndLegal, As: as}
}

func TestEachApprovalCountsForOneRequirement(t *testing.T) {
	two := []publish.Requirement{{Name: "compliance", Count: 2}, {Name: "legal", Count: 1}}
	// alice could count for either; Match moves her to legal so that both of compliance count
	assigned := publish.Match(two, [][]string{{"compliance", "legal"}, {"compliance"}, {"compliance"}})
	if !reflect.DeepEqual(assigned, [][]int{{1, 2}, {0}}) {
		t.Fatalf("every approval in a place: %v", assigned)
	}
	if assigned := publish.Match(two, [][]string{{"compliance"}, {"compliance"}, {"compliance"}}); len(assigned[0]) != 2 ||
		len(assigned[1]) != 0 {
		t.Fatalf("a third approval of compliance counts for nothing: %v", assigned)
	}

	request := &publish.ApprovalRequest{Agreements: []publish.ApprovalDecision{{By: "alice", As: []string{"compliance", "legal"}}}}
	if last, err := request.Weigh("bob", needs("compliance")); err != nil || !last {
		t.Fatalf("alice and bob give both approvals: %v %v", last, err)
	}
	if _, err := request.Weigh("alice", needs("legal")); !errors.Is(err, publish.ErrAgreedAlready) {
		t.Fatalf("nobody approves twice: %v", err)
	}
	only := &publish.ApprovalRequest{Agreements: []publish.ApprovalDecision{{By: "alice", As: []string{"compliance"}}}}
	if _, err := only.Weigh("bob", needs("compliance")); !errors.Is(err, publish.ErrApprovedFor) {
		t.Fatalf("compliance has its approval already: %v", err)
	}
	if last, err := only.Weigh("bob", publish.Needs{}); err != nil || !last {
		t.Fatalf("a request that needs one approval: %v %v", last, err)
	}
}

func TestARequestGoesLiveWithTheLastApprovalItNeeds(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	rec := &audittest.Recorder{}
	setup.pub.Store = publish.Audited(setup.pub.Store, rec)
	before := setup.live()
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	request := setup.submit("carl", "/sites/demo/news")

	if changes, err := setup.pub.Changes(ctx, request.ID); err != nil || !slices.Equal(changes, []string{"/sites/demo/news/a.yaml"}) {
		t.Fatalf("the files the request changes: %v %v", changes, err)
	}
	if _, err := setup.pub.BeginApprove(ctx, request.ID, "anna", "", publish.When{}, needs("compliance")); !errors.Is(err, publish.ErrOwnChanges) {
		t.Fatalf("the four eyes still: %v", err)
	}
	if live, err := setup.pub.BeginApprove(ctx, request.ID, "dora", "fine by compliance", publish.When{}, needs("compliance")); err != nil || live != nil {
		t.Fatalf("the first approval does not make it live: %v %v", live, err)
	}
	waiting, _ := setup.pub.Request(ctx, request.ID)
	if waiting.State != publish.StatePending || len(waiting.Agreements) != 1 || waiting.Agreements[0].By != "dora" ||
		!slices.Equal(waiting.Agreements[0].As, []string{"compliance"}) || waiting.Agreements[0].Note != "fine by compliance" ||
		setup.live().ID != before.ID {
		t.Fatalf("it waits for legal: %+v", waiting)
	}
	if _, err := setup.pub.BeginApprove(ctx, request.ID, "erik", "", publish.When{}, needs("compliance")); !errors.Is(err, publish.ErrApprovedFor) {
		t.Fatalf("a second approval of compliance adds nothing: %v", err)
	}
	if _, err := setup.pub.BeginApprove(ctx, request.ID, "dora", "", publish.When{}, needs("legal")); !errors.Is(err, publish.ErrAgreedAlready) {
		t.Fatalf("dora approved already: %v", err)
	}
	live, err := setup.pub.BeginApprove(ctx, request.ID, "erik", "", publish.When{}, needs("legal"))
	if err != nil || live == nil {
		t.Fatalf("legal gives the last approval: %v %v", live, err)
	}
	if _, err := setup.pub.Wait(ctx, live.ID); err != nil {
		t.Fatal(err)
	}
	activation, _ := setup.pub.Store.Active(ctx)
	if activation.ReleaseID != live.ID || activation.By != "erik" || !slices.Equal(activation.Approvers, []string{"dora", "erik"}) {
		t.Fatalf("the activation names everybody who approved it: %+v", activation)
	}
	approved, _ := setup.pub.Request(ctx, request.ID)
	if approved.State != publish.StateApproved || approved.Decision.By != "erik" || !slices.Equal(approved.Decision.As, []string{"legal"}) {
		t.Fatalf("approved by erik for legal: %+v", approved)
	}

	agreed := rec.Find(audit.ActionApproval + publish.ActionAgreed)
	if len(agreed) != 1 || agreed[0].Details["by"] != "dora" || !reflect.DeepEqual(agreed[0].Details["as"], []string{"compliance"}) {
		t.Errorf("the audit log has the first approval: %+v", agreed)
	}
	activated := rec.Find(audit.ActionReleaseActivate)
	if len(activated) != 1 || !reflect.DeepEqual(activated[0].Details["approvers"], []string{"dora", "erik"}) {
		t.Errorf("and who approved what went live: %+v", activated)
	}
}

func TestAnEmergencyIsConfirmedByEveryApprovalItNeeds(t *testing.T) {
	ctx := context.Background()
	setup := newApprovalSetup(t)
	setup.write("anna", "/sites/demo/index.yaml", "Wrong rate fixed")
	release, err := setup.pub.EmergencyPublish(
		as("root"), setup.work, publish.Options{Author: "root", Paths: []string{"/sites/demo/index.yaml"}}, "wrong interest rate",
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := setup.pub.Confirm(ctx, release.ID, "bert", "", needs("legal")); err != nil {
		t.Fatal(err)
	}
	if request, _ := setup.pub.Request(ctx, release.ID); request.State != publish.StateEmergency || len(request.Agreements) != 1 {
		t.Fatalf("it waits for compliance: %+v", request)
	}
	if err := setup.pub.Confirm(ctx, release.ID, "dora", "ok", needs("compliance")); err != nil {
		t.Fatal(err)
	}
	if request, _ := setup.pub.Request(ctx, release.ID); request.State != publish.StateConfirmed || request.Decision.By != "dora" {
		t.Fatalf("confirmed: %+v", request)
	}
}

func TestAScheduledRequestNamesEverybodyWhoApprovedIt(t *testing.T) {
	ctx := context.Background()
	setup, clk := scheduleSetup(t)
	setup.write("anna", "/sites/demo/news/a.yaml", "A2")
	submitted, err := setup.pub.Submit(as("anna"), setup.work, publish.Options{
		Author: "anna", Message: "m", Paths: []string{"/sites/demo/news"}, LiveAt: clk.now().Add(time.Hour),
	}, publish.SubmitRules{})
	if err != nil {
		t.Fatal(err)
	}
	for _, approval := range []struct{ by, as string }{{"bert", "legal"}, {"dora", "compliance"}} {
		if live, err := setup.pub.BeginApprove(ctx, submitted.ID, approval.by, "", publish.When{}, needs(approval.as)); err != nil || live != nil {
			t.Fatalf("%s: it waits, for legal or for its time: %v %v", approval.by, live, err)
		}
	}
	if scheduled, _ := setup.pub.Request(ctx, submitted.ID); scheduled.State != publish.StateScheduled {
		t.Fatalf("approved, it waits for its time: %+v", scheduled)
	}
	clk.advance(time.Hour)
	setup.due()
	activation, _ := setup.pub.Store.Active(ctx)
	if activation.By != "dora" || !slices.Equal(activation.Approvers, []string{"bert", "dora"}) {
		t.Errorf("the activation at its time names both: %+v", activation)
	}
}
