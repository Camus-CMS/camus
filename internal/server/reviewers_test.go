package server_test

import (
	"net/http"
	"strings"
	"testing"
)

var (
	asRita = as("rita", "editor")       // a reviewer of the workspace "news", by name
	asLena = as("lena", "editor,legal") // a reviewer too, through her group
)

func TestAWorkspaceWithReviewersGoesLiveThroughThem(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/news/a").Code == 200 })

	// no approval is required on this server, but the workspace has reviewers
	w := do(editorial, "POST", "/_camus/api/workspaces", `{"name": "news", "title": "News", "site": "demo",
		"paths": ["/news"], "roles": ["newsroom"], "reviewers": {"users": ["rita"], "groups": ["legal"]}}`, asPetra)
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"reviewers":{"users":["rita"],"groups":["legal"]`) {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	for _, who := range []func(*http.Request){asNina, asPetra} {
		if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, who); w.Code != 200 {
			t.Fatalf("enter: %d %s", w.Code, w.Body)
		}
	}
	var me struct {
		Approval struct{ Required, Reviewed bool } `json:"approval"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asNina), &me)
	if !me.Approval.Required || !me.Approval.Reviewed {
		t.Errorf("in the workspace an approval is required: %+v", me.Approval)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asAnna), &me)
	if me.Approval.Required {
		t.Errorf("in the working tree none is: %+v", me.Approval)
	}
	article := "type: article\ntitle: Article A (reviewed)\nfields:\n  teaser: new\n"
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml", article, asNina); w.Code != 204 {
		t.Fatalf("save in the workspace: %d %s", w.Code, w.Body)
	}

	// a publisher publishes it neither now nor at a time, nor makes a release of it live by hand
	for _, body := range []string{`{"sites": ["demo"]}`, `{"sites": ["demo"], "live_at": "2099-01-01T09:00:00Z"}`} {
		w := do(editorial, "POST", "/_camus/api/publish", body, asPetra)
		if w.Code != 403 || !strings.Contains(w.Body.String(), "approval_required") {
			t.Errorf("publish %s from the workspace: %d %s", body, w.Code, w.Body)
		}
	}
	w = do(editorial, "POST", "/_camus/api/publish", `{"sites": ["demo"], "activate": false}`, asPetra)
	if w.Code != 201 {
		t.Fatalf("a release that is not made live: %d %s", w.Code, w.Body)
	}
	var made struct{ ID string }
	decodeJSON(t, w, &made)
	w = do(editorial, "POST", "/_camus/api/releases/"+made.ID+"/activate", "", asAnna)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "approval_required") {
		t.Errorf("a release of the workspace made live by hand: %d %s", w.Code, w.Body)
	}

	// nina submits it; a publisher who is no reviewer does not decide about it, the reviewers do
	w = do(editorial, "POST", "/_camus/api/approvals", `{"sites": ["demo"], "message": "Reviewed"}`, asNina)
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	var submitted struct{ ID string }
	decodeJSON(t, w, &submitted)
	var list struct {
		Reviewed bool `json:"reviewed"`
		Open     []struct {
			ID             string `json:"id"`
			MayApprove     bool   `json:"may_approve"`
			Refusal        string `json:"refusal"`
			Reviewed       bool   `json:"reviewed"`
			WorkspaceTitle string `json:"workspace_title"`
		} `json:"open"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/approvals", asAnna), &list)
	if !list.Reviewed || len(list.Open) != 1 || list.Open[0].MayApprove || list.Open[0].Refusal != "reviewer" ||
		!list.Open[0].Reviewed || list.Open[0].WorkspaceTitle != "News" {
		t.Fatalf("what anna, a publisher, may do: %+v", list)
	}
	for _, action := range []string{"approve", "reject"} {
		w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/"+action, `{"note": "no"}`, asAnna)
		if w.Code != 403 || !strings.Contains(w.Body.String(), "not_reviewer") {
			t.Errorf("anna %ss it: %d %s", action, w.Code, w.Body)
		}
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/approvals", asRita), &list)
	if len(list.Open) != 1 || !list.Open[0].MayApprove {
		t.Fatalf("rita, a reviewer, may approve it: %+v", list)
	}
	// a reviewer may look into the workspace
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asRita); w.Code != 200 {
		t.Errorf("rita enters the workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/approve", "", asRita); w.Code != 200 {
		t.Fatalf("rita approves: %d %s", w.Code, w.Body)
	}
	eventually(t, "the reviewed change live", func() bool {
		return strings.Contains(do(live, "GET", "/news/a").Body.String(), "Article A (reviewed)")
	})

	// into the working tree only a reviewer takes changes, and none they wrote
	article = "type: article\ntitle: Article A (by Rita)\nfields:\n  teaser: new\n"
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml", article, asRita); w.Code != 204 {
		t.Fatalf("rita saves in the workspace: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "POST", "/_camus/api/workspaces/news/take", `{}`, asNina)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "not_reviewer") {
		t.Errorf("nina, no reviewer, takes the changes: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "POST", "/_camus/api/workspaces/news/take", `{}`, asRita)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "own_changes") {
		t.Errorf("rita takes her own change: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/take", `{}`, asLena); w.Code != 200 {
		t.Fatalf("lena, a reviewer through her group, takes it: %d %s", w.Code, w.Body)
	}
	if got := env.read("sites/demo/news/a.yaml"); !strings.Contains(got, "(by Rita)") {
		t.Errorf("the working tree: %q", got)
	}

	// without reviewers the publishers decide again
	w = do(editorial, "PUT", "/_camus/api/workspaces/news", `{"title": "News", "site": "demo",
		"paths": ["/news"], "roles": ["newsroom"]}`, asPetra)
	if w.Code != 200 || strings.Contains(w.Body.String(), "rita") {
		t.Fatalf("the reviewers taken off: %d %s", w.Code, w.Body)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asNina), &me)
	if me.Approval.Required || me.Approval.Reviewed {
		t.Errorf("without reviewers no approval is required: %+v", me.Approval)
	}
}
