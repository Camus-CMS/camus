package server_test

import (
	"net/http"
	"strings"
	"testing"
)

var asKarin = as("karin", "editor") // a manager of the workspace "news", by name

// managersEnv defines the workspace "news" with karin as its manager (and extra in its definition), and lets karin and
// nina work in it.
func managersEnv(t *testing.T, env *env, extra string) http.Handler {
	t.Helper()
	editorial := env.handler("editorial")
	w := do(editorial, "POST", "/_camus/api/workspaces", `{"name": "news", "title": "News", "site": "demo",
		"paths": ["/news"], "roles": ["newsroom"], "managers": {"users": ["karin"]}`+extra+`}`, asPetra)
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"managers":{"users":["karin"]`) {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	for _, who := range []func(*http.Request){asKarin, asNina} {
		if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, who); w.Code != 200 {
			t.Fatalf("enter: %d %s", w.Code, w.Body)
		}
	}
	return editorial
}

func savePage(t *testing.T, editorial http.Handler, name, title string, who func(*http.Request)) {
	t.Helper()
	page := "type: article\ntitle: " + title + "\nfields:\n  teaser: new\n"
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/"+name+".yaml", page, who); w.Code/100 != 2 {
		t.Fatalf("save %s: %d %s", name, w.Code, w.Body)
	}
}

func TestTheManagersOfAWorkspaceRunIt(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/news/a").Code == 200 })
	editorial := managersEnv(t, env, "")
	savePage(t, editorial, "a", "Article A (by Nina)", asNina)
	savePage(t, editorial, "b", "Article B (by Karin)", asKarin)

	var me struct {
		Approval struct{ Required, Publish bool } `json:"approval"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asKarin), &me)
	if me.Approval.Required || !me.Approval.Publish {
		t.Errorf("karin, a manager, publishes the workspace: %+v", me.Approval)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asNina), &me)
	if me.Approval.Publish {
		t.Errorf("nina, a member, does not: %+v", me.Approval)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites": ["demo"]}`, asNina); w.Code != 403 {
		t.Errorf("nina publishes: %d %s", w.Code, w.Body)
	}

	// a member discards only what they alone wrote
	var changes struct {
		Changes []struct {
			Path       string `json:"path"`
			MayDiscard bool   `json:"may_discard"`
		} `json:"changes"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/workspaces/news/changes", asNina), &changes)
	mayDiscard := map[string]bool{}
	for _, ch := range changes.Changes {
		mayDiscard[ch.Path] = ch.MayDiscard
	}
	if !mayDiscard["/sites/demo/news/a.yaml"] || mayDiscard["/sites/demo/news/b.yaml"] || len(mayDiscard) != 2 {
		t.Errorf("what nina may discard: %v", mayDiscard)
	}
	w := do(editorial, "POST", "/_camus/api/workspaces/news/discard", `{"paths": ["/sites/demo/news/b.yaml"]}`, asNina)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "others_changes") {
		t.Errorf("nina discards karin's change: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/discard", `{}`, asNina); w.Code != 403 {
		t.Errorf("nina discards all of them: %d %s", w.Code, w.Body)
	}
	savePage(t, editorial, "c", "Article C (discarded)", asNina)
	w = do(editorial, "POST", "/_camus/api/workspaces/news/discard", `{"paths": ["/sites/demo/news/c.yaml"]}`, asNina)
	if w.Code != 200 {
		t.Errorf("nina discards her own change: %d %s", w.Code, w.Body)
	}

	// nina submits her change; karin decides about it, as she publishes the workspace
	w = do(editorial, "POST", "/_camus/api/approvals", `{"paths": ["/sites/demo/news/a.yaml"], "message": "A"}`, asNina)
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	var submitted struct{ ID string }
	decodeJSON(t, w, &submitted)
	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/approve", "", asKarin); w.Code != 200 {
		t.Fatalf("karin approves: %d %s", w.Code, w.Body)
	}
	eventually(t, "nina's change live", func() bool {
		return strings.Contains(do(live, "GET", "/news/a").Body.String(), "Article A (by Nina)")
	})
	// and publishes her own, without the role publisher
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites": ["demo"], "message": "B"}`, asKarin); w.Code != 201 {
		t.Fatalf("karin publishes: %d %s", w.Code, w.Body)
	}
	eventually(t, "karin's change live", func() bool { return do(live, "GET", "/news/b").Code == 200 })

	// into the working tree only a manager takes changes
	savePage(t, editorial, "a", "Article A (for the working tree)", asNina)
	var spaces struct {
		Workspaces []struct {
			Manager bool `json:"manager"`
			MayTake bool `json:"may_take"`
		} `json:"workspaces"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/workspaces", asNina), &spaces)
	if len(spaces.Workspaces) != 1 || spaces.Workspaces[0].Manager || spaces.Workspaces[0].MayTake {
		t.Errorf("what nina may do: %+v", spaces)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/workspaces", asKarin), &spaces)
	if len(spaces.Workspaces) != 1 || !spaces.Workspaces[0].Manager || !spaces.Workspaces[0].MayTake {
		t.Errorf("what karin may do: %+v", spaces)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/take", `{}`, asNina); w.Code != 403 ||
		!strings.Contains(w.Body.String(), "not_manager") {
		t.Errorf("nina takes the changes: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/take", `{}`, asKarin); w.Code != 200 {
		t.Fatalf("karin takes them: %d %s", w.Code, w.Body)
	}
	if got := env.read("sites/demo/news/a.yaml"); !strings.Contains(got, "(for the working tree)") {
		t.Errorf("the working tree: %q", got)
	}

	// karin decides who works in it, not what it covers nor who manages it
	w = do(editorial, "PUT", "/_camus/api/workspaces/news", `{"title": "Latest news", "site": "demo",
		"paths": ["/"], "users": ["otto"], "roles": ["newsroom"], "managers": {"users": ["nina"]}}`, asKarin)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `"title":"Latest news"`) || !strings.Contains(body, `"users":["otto"]`) ||
		!strings.Contains(body, `"paths":["/news"]`) || !strings.Contains(body, `"managers":{"users":["karin"]`) {
		t.Errorf("karin changes the workspace: %d %s", w.Code, body)
	}
	w = do(editorial, "PUT", "/_camus/api/workspaces/news", `{"title": "Meins", "site": "demo", "paths": ["/news"]}`,
		asNina)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "not_manager") {
		t.Errorf("nina changes it: %d %s", w.Code, w.Body)
	}
	// the names of the groups, for its members
	if w := do(editorial, "GET", "/_camus/api/groups", asKarin); w.Code != 200 {
		t.Errorf("karin reads the groups: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/groups", asNina); w.Code != 403 {
		t.Errorf("nina reads the groups: %d %s", w.Code, w.Body)
	}

	// with reviewers, they decide what goes live, and what goes into the working tree
	w = do(editorial, "PUT", "/_camus/api/workspaces/news", `{"title": "News", "site": "demo",
		"paths": ["/news"], "roles": ["newsroom"], "managers": {"users": ["karin"]}, "reviewers": {"users": ["rita"]}}`,
		asPetra)
	if w.Code != 200 {
		t.Fatalf("reviewers: %d %s", w.Code, w.Body)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asKarin), &me)
	if !me.Approval.Required || me.Approval.Publish {
		t.Errorf("karin in a workspace with reviewers: %+v", me.Approval)
	}
	savePage(t, editorial, "b", "Article B (reviewed)", asKarin)
	if w := do(editorial, "POST", "/_camus/api/publish", `{"sites": ["demo"]}`, asKarin); w.Code != 403 {
		t.Errorf("karin publishes the reviewed workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/take", `{}`, asKarin); w.Code != 403 ||
		!strings.Contains(w.Body.String(), "not_reviewer") {
		t.Errorf("karin takes from the reviewed workspace: %d %s", w.Code, w.Body)
	}
}

func TestAManagerTakesFromAReviewedWorkspaceWhereTheWorkingTreeRequiresAnApproval(t *testing.T) {
	env := newEnv(t)
	requireApproval(t, env, "")
	editorial := managersEnv(t, env, `, "reviewers": {"users": ["rita"]}`)
	savePage(t, editorial, "a", "Article A (by Karin)", asKarin)
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/take", `{}`, asKarin); w.Code != 200 {
		t.Fatalf("karin takes her change: %d %s", w.Code, w.Body)
	}
	if got := env.read("sites/demo/news/a.yaml"); !strings.Contains(got, "(by Karin)") {
		t.Errorf("the working tree: %q", got)
	}
	// where an approval is required everywhere, a manager publishes nothing and decides about nothing
	w := do(editorial, "PUT", "/_camus/api/workspaces/news", `{"title": "News", "site": "demo",
		"paths": ["/news"], "roles": ["newsroom"], "managers": {"users": ["karin"]}}`, asPetra)
	if w.Code != 200 {
		t.Fatalf("no reviewers: %d %s", w.Code, w.Body)
	}
	savePage(t, editorial, "a", "Article A (by Nina)", asNina)
	w = do(editorial, "POST", "/_camus/api/publish", `{"sites": ["demo"]}`, asKarin)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "approval_required") {
		t.Errorf("karin publishes: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "POST", "/_camus/api/approvals", `{"sites": ["demo"], "message": "A"}`, asNina)
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	var submitted struct{ ID string }
	decodeJSON(t, w, &submitted)
	if w := do(editorial, "POST", "/_camus/api/approvals/"+submitted.ID+"/approve", "", asKarin); w.Code != 403 {
		t.Errorf("karin approves: %d %s", w.Code, w.Body)
	}
}
