package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
)

// as signs a request in through the gateway headers as user with the roles.
func as(user, roles string) func(*http.Request) {
	return func(r *http.Request) {
		r.Header.Set("X-Auth-Request-User", user)
		r.Header.Set("X-Auth-Request-Groups", roles)
	}
}

var (
	asAnna = as("anna", "editor,publisher")
	asBert = as("bert", "editor,publisher")
	asEmil = as("emil", "editor")
)

type approvalList struct {
	Required bool `json:"required"`
	Open     []struct {
		ID         string   `json:"id"`
		State      string   `json:"state"`
		By         string   `json:"by"`
		Authors    []string `json:"authors"`
		MayApprove bool     `json:"may_approve"`
		Refusal    string   `json:"refusal"`
		Stale      bool     `json:"stale"`
	} `json:"open"`
	Decided []struct {
		ID    string `json:"id"`
		State string `json:"state"`
	} `json:"decided"`
}

func approvalsOf(t *testing.T, editorial http.Handler, who func(*http.Request)) approvalList {
	t.Helper()
	w := do(editorial, "GET", "/_camus/api/approvals", who)
	if w.Code != 200 {
		t.Fatalf("approvals: %d %s", w.Code, w.Body)
	}
	var list approvalList
	decodeJSON(t, w, &list)
	return list
}

// requireApproval switches the four-eyes approval on, after everything was published once without it.
func requireApproval(t *testing.T, env *env, extra string) {
	t.Helper()
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	cfg, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(env.cfgPath, append(cfg, []byte("approval: {required: true"+extra+"}\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFourEyesApproval(t *testing.T) {
	env := newEnv(t)
	requireApproval(t, env, "")
	editorial := env.handler("editorial")
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Code == 200 })

	var me struct {
		Approval struct{ Required, Emergency bool } `json:"approval"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asAnna), &me)
	if !me.Approval.Required || me.Approval.Emergency {
		t.Fatalf("anna: an approval is required, and she may not publish in an emergency: %+v", me.Approval)
	}

	// Emil (an editor) writes, and submits: he cannot publish himself.
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 2"), asEmil)
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAnna); w.Code != 403 || !strings.Contains(w.Body.String(), "approval_required") {
		t.Fatalf("publishing directly is refused: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["demo"],"dry_run":true}`, asEmil); w.Code != 200 || !strings.Contains(w.Body.String(), `"dry_run":true`) {
		t.Fatalf("an editor checks what he would submit: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["demo"],"message":"new home page"}`, asEmil)
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	var submitted struct {
		ID      string   `json:"id"`
		Authors []string `json:"authors"`
		Refusal string   `json:"refusal"`
	}
	decodeJSON(t, w, &submitted)
	if len(submitted.Authors) != 1 || submitted.Authors[0] != "emil" || submitted.Refusal != "own_request" {
		t.Fatalf("emil wrote it and asked for it: %+v", submitted)
	}

	// Anna sees it and may approve it; Emil may not (and has not the role either).
	if list := approvalsOf(t, editorial, asAnna); !list.Required || len(list.Open) != 1 || !list.Open[0].MayApprove {
		t.Fatalf("anna may approve: %+v", list)
	}
	var one struct {
		ID         string   `json:"id"`
		State      string   `json:"state"`
		Authors    []string `json:"authors"`
		MayApprove bool     `json:"may_approve"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/approvals/"+submitted.ID, asAnna), &one)
	if one.ID != submitted.ID || one.State != "pending" || !one.MayApprove || len(one.Authors) != 1 {
		t.Fatalf("the request on its own, as the list describes it to anna: %+v", one)
	}
	if w := do(editorial, "GET", "/_camus/api/approvals/20200101T000000Z-deadbeef", asAnna); w.Code != 404 {
		t.Fatalf("a request that is not there: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/approve", "", asEmil); w.Code != 403 {
		t.Fatalf("emil cannot approve: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/reject", `{"note":" "}`, asAnna); w.Code != 400 {
		t.Fatalf("a rejection says why: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/approve", `{"note":"ok"}`, asAnna); w.Code != 200 {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	eventually(t, "the approved release is live", func() bool {
		return strings.Contains(do(live, "GET", "/").Body.String(), "Version 2")
	})
	var activations []struct {
		ReleaseID string `json:"release_id"`
		By        string `json:"by"`
		Approval  string `json:"approval"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/activations", asAnna), &activations)
	if last := activations[len(activations)-1]; last.ReleaseID != submitted.ID || last.By != "anna" || last.Approval != submitted.ID {
		t.Fatalf("the activation names the approval: %+v", last)
	}

	// Anna writes and submits herself: Bert approves, Anna may not.
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 2\n", asAnna)
	w = do(editorial, "POST", "/_camus/api/approvals", `{"sites":["blog"]}`, asBert)
	decodeJSON(t, w, &submitted)
	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/approve", "", asAnna); w.Code != 403 {
		t.Fatalf("anna wrote the change Bert submitted: %d %s", w.Code, w.Body)
	}
	if list := approvalsOf(t, editorial, asAnna); list.Open[0].Refusal != "own_changes" {
		t.Fatalf("the list says why: %+v", list.Open[0])
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/withdraw", "", asAnna); w.Code != 403 {
		t.Fatalf("only who submitted it withdraws it: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/withdraw", "", asBert); w.Code != 200 {
		t.Fatalf("withdraw: %d %s", w.Code, w.Body)
	}
	if list := approvalsOf(t, editorial, asAnna); len(list.Open) != 0 || len(list.Decided) != 2 || list.Decided[0].State != "withdrawn" {
		t.Fatalf("decided, the newest first: %+v", list)
	}
	if decodeJSON(t, do(editorial, "GET", "/_camus/api/approvals/"+submitted.ID, asAnna), &one); one.State != "withdrawn" {
		t.Fatalf("a decided request on its own: %+v", one)
	}

	// A release that never was live goes live only through an approval; one that was, can go back.
	if w := do(editorial, "POST", "/_camus/api/releases/"+submitted.ID+"/activate", "", asAnna); w.Code != 403 {
		t.Fatalf("the withdrawn release never was live: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/releases/"+activations[0].ReleaseID+"/activate", "", asAnna); w.Code != 200 {
		t.Fatalf("rollback to the first release: %d %s", w.Code, w.Body)
	}
}

func TestEmergencyPublish(t *testing.T) {
	env := newEnv(t)
	requireApproval(t, env, ", emergency_roles: [publisher]")
	editorial := env.handler("editorial")
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Fixed"), asEmil)

	if w := do(editorial, "POST", "/_camus/api/publish", `{"emergency":"wrong rate","paths":["/sites/demo/index.yaml"]}`, asEmil); w.Code != 403 {
		t.Fatalf("an editor cannot publish at all: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "POST", "/_camus/api/publish", `{"emergency":"wrong rate","paths":["/sites/demo/index.yaml"]}`, asAnna)
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"emergency":true`) {
		t.Fatalf("anna has an emergency role: %d %s", w.Code, w.Body)
	}
	var published struct{ ID string }
	decodeJSON(t, w, &published)
	list := approvalsOf(t, editorial, asBert)
	if len(list.Open) != 1 || list.Open[0].State != "emergency" || list.Open[0].ID != published.ID || !list.Open[0].MayApprove {
		t.Fatalf("the emergency waits for bert to confirm it: %+v", list)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+published.ID+"/confirm", "", asAnna); w.Code != 403 {
		t.Fatalf("anna made it live: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+published.ID+"/confirm", "", asEmil); w.Code != 403 {
		t.Fatalf("emil wrote it, and is no publisher: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+published.ID+"/confirm", `{"note":"seen"}`, asBert); w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"confirmed"`) {
		t.Fatalf("bert confirms: %d %s", w.Code, w.Body)
	}
}

func TestWithoutARequiredApprovalEditorsCanStillSubmit(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 2\n", asEmil)
	w := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["blog"]}`, asEmil)
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	var submitted struct{ ID string }
	_ = json.Unmarshal(w.Body.Bytes(), &submitted)
	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/approve", "", asAnna); w.Code != 200 {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "POST", "/_camus/api/publish", `{"emergency":"ignored without a required approval"}`, asAnna)
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"emergency":false`) {
		t.Fatalf("a publisher publishes directly, no emergency needed: %d %s", w.Code, w.Body)
	}
}

func TestAChangeWaitsInOneRequestAtATime(t *testing.T) {
	env := newEnv(t)
	requireApproval(t, env, "")
	editorial := env.handler("editorial")
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 2\n", asEmil)
	w := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["blog"]}`, asEmil)
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	var first struct{ ID string }
	decodeJSON(t, w, &first)

	// The overview of changes says that it waits.
	var changes struct {
		Total   struct{ Waiting int } `json:"total"`
		Changes []struct {
			Path           string `json:"path"`
			Pending        string `json:"pending"`
			PendingChanged bool   `json:"pending_changed"`
		} `json:"changes"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes", asEmil), &changes)
	if changes.Total.Waiting != 1 || changes.Changes[0].Pending != first.ID || changes.Changes[0].PendingChanged {
		t.Fatalf("the change waits: %+v", changes)
	}

	// Submitting it again is refused; the dry run says which request holds it.
	if w := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["blog"]}`, asEmil); w.Code != 409 || !strings.Contains(w.Body.String(), first.ID) {
		t.Fatalf("it waits already: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "POST", "/_camus/api/approvals", `{"sites":["blog"],"dry_run":true}`, asAnna)
	if !strings.Contains(w.Body.String(), `"replaces":[{"id":"`+first.ID+`","by":"emil"`) || !strings.Contains(w.Body.String(), `"may_replace":false`) {
		t.Fatalf("anna would replace emil's request, which she may not: %s", w.Body)
	}

	// Emil changes it again: it can be submitted anew, which replaces his request; Anna may not replace it.
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 3\n", asEmil)
	changes.Total.Waiting = 0 // left out of the answer when it is 0
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes", asEmil), &changes)
	if changes.Total.Waiting != 0 || !changes.Changes[0].PendingChanged {
		t.Fatalf("changed since it was submitted: %+v", changes)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["blog"],"replace":true}`, asAnna); w.Code != 403 {
		t.Fatalf("anna cannot replace emil's request: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals", `{"sites":["blog"],"replace":true}`, asEmil); w.Code != 201 {
		t.Fatalf("emil replaces his request: %d %s", w.Code, w.Body)
	}
	list := approvalsOf(t, editorial, asAnna)
	if len(list.Open) != 1 || list.Open[0].ID == first.ID || list.Decided[0].ID != first.ID || list.Decided[0].State != "replaced" {
		t.Fatalf("one request waits, the first was replaced: %+v", list)
	}
}

// The history of a page shows a state that waits for an approval above the live ones, and says that the working state
// is the one submitted; a rejected release is no state of the page.
func TestTheHistoryShowsWhatWaitsForApproval(t *testing.T) {
	env := newEnv(t)
	requireApproval(t, env, "")
	editorial := env.handler("editorial")
	const page = "/_camus/api/history/sites/blog/index.yaml"
	type history struct {
		Working   string
		Submitted bool
		Versions  []struct {
			Release       string
			Kind          string
			Live, Pending bool
		}
	}
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 2\n", asEmil)
	var submitted struct{ ID string }
	decodeJSON(t, do(editorial, "POST", "/_camus/api/approvals", `{"sites":["blog"]}`, asEmil), &submitted)

	var got history
	decodeJSON(t, do(editorial, "GET", page, asAnna), &got)
	if got.Working != "modified" || !got.Submitted || len(got.Versions) != 2 {
		t.Fatalf("the working state is changed since it was published, as it was submitted: %+v", got)
	}
	if first := got.Versions[0]; first.Release != submitted.ID || !first.Pending || first.Live || first.Kind != "modified" {
		t.Fatalf("what waits comes first: %+v", first)
	}
	if !got.Versions[1].Live {
		t.Fatalf("then the live state: %+v", got.Versions[1])
	}

	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/reject", `{"note":"no"}`, asAnna); w.Code != 200 {
		t.Fatalf("reject: %d %s", w.Code, w.Body)
	}
	got = history{}
	decodeJSON(t, do(editorial, "GET", page, asAnna), &got)
	if got.Submitted || len(got.Versions) != 1 || !got.Versions[0].Live {
		t.Fatalf("the rejected release is no state of the page: %+v", got)
	}
}

// Taking a submitted change back in the working tree leaves the request as it is: the restore names it, and the request
// says that its file diverged.
func TestTakingBackASubmittedChange(t *testing.T) {
	env := newEnv(t)
	requireApproval(t, env, "")
	editorial := env.handler("editorial")
	var live []struct {
		ReleaseID string `json:"release_id"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/activations", asEmil), &live)
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 2\n", asEmil)
	var submitted struct{ ID string }
	decodeJSON(t, do(editorial, "POST", "/_camus/api/approvals", `{"sites":["blog"],"message":"new"}`, asEmil), &submitted)

	restore := "/_camus/api/releases/" + live[0].ReleaseID + "/restore"
	w := do(editorial, "POST", restore, `{"path":"/sites/blog/index.yaml","overwrite":true,"dry_run":true}`, asEmil)
	if !strings.Contains(w.Body.String(), `"pending":[{"by":"emil","id":"`+submitted.ID+`","may_withdraw":true,"message":"new"}]`) {
		t.Fatalf("the dry run names the request emil may withdraw: %s", w.Body)
	}
	if w := do(editorial, "POST", restore, `{"path":"/sites/blog/index.yaml","dry_run":true}`, asAnna); !strings.Contains(w.Body.String(), `"may_withdraw":false`) {
		t.Fatalf("anna may not withdraw it: %s", w.Body)
	}
	if w := do(editorial, "POST", restore, `{"path":"/sites/blog/index.yaml","overwrite":true}`, asEmil); w.Code != 200 {
		t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	var list struct {
		Open []struct {
			ID            string   `json:"id"`
			Diverged      []string `json:"diverged"`
			DivergedCount int      `json:"diverged_count"`
		} `json:"open"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/approvals", asAnna), &list)
	if len(list.Open) != 1 || list.Open[0].DivergedCount != 1 || list.Open[0].Diverged[0] != "/sites/blog/index.yaml" {
		t.Fatalf("the request still waits, and says its page was taken back: %+v", list)
	}
}
