package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

var (
	asNina  = as("nina", "editor,newsroom")   // a member of the workspace "news", through her role
	asPetra = as("petra", "editor,publisher") // publishes, and may look into every workspace
)

type workspaceChanges struct {
	Changes []struct {
		Path     string `json:"path"`
		Kind     string `json:"kind"`
		Conflict bool   `json:"conflict"`
		Title    string `json:"title"`
		By       string `json:"by"`
	} `json:"changes"`
	Conflicts int `json:"conflicts"`
}

func changesOfWorkspace(t *testing.T, editorial http.Handler, name string, who func(*http.Request)) workspaceChanges {
	t.Helper()
	w := do(editorial, "GET", "/_camus/api/workspaces/"+name+"/changes", who)
	if w.Code != 200 {
		t.Fatalf("changes of %s: %d %s", name, w.Code, w.Body)
	}
	var out workspaceChanges
	decodeJSON(t, w, &out)
	return out
}

func resourceOf(t *testing.T, editorial http.Handler, p string, who func(*http.Request)) string {
	t.Helper()
	w := do(editorial, "GET", "/_camus/api/resources"+p, who)
	if w.Code != 200 {
		t.Fatalf("read %s: %d %s", p, w.Code, w.Body)
	}
	return w.Body.String()
}

func TestWorkspaceKeepsChangesApartUntilPublished(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/news/a").Code == 200 })

	// a publisher defines the workspace: the news of the site demo, for the role newsroom
	w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "news", "title": "News", "site": "demo", "paths": ["/news"], "roles": ["newsroom"]}`, asPetra)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces", `{"name": "x", "site": "demo", "paths": ["/"]}`,
		asNina); w.Code != 403 {
		t.Errorf("an editor defines a workspace: %d", w.Code)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asEmil); w.Code != 403 {
		t.Errorf("a stranger enters it: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asNina); w.Code != 200 {
		t.Fatalf("nina enters it: %d %s", w.Code, w.Body)
	}
	var list struct {
		Current    string `json:"current"`
		Workspaces []struct {
			Name   string `json:"name"`
			Member bool   `json:"member"`
		} `json:"workspaces"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/workspaces", asNina), &list)
	if list.Current != "news" || len(list.Workspaces) != 1 || !list.Workspaces[0].Member {
		t.Errorf("nina's workspaces: %+v", list)
	}

	// what nina saves stays in the workspace
	article := "type: article\ntitle: Article A (Workspace)\nfields:\n  teaser: new\n"
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml", article, asNina); w.Code != 204 {
		t.Fatalf("save in the workspace: %d %s", w.Code, w.Body)
	}
	if got := env.read("sites/demo/news/a.yaml"); strings.Contains(got, "Workspace") {
		t.Error("the working tree got the change of the workspace")
	}
	if got := resourceOf(t, editorial, "/sites/demo/news/a.yaml", asNina); got != article {
		t.Errorf("nina reads %q", got)
	}
	if got := resourceOf(t, editorial, "/sites/demo/news/a.yaml", asAnna); strings.Contains(got, "Workspace") {
		t.Error("somebody outside the workspace sees its change")
	}
	w = do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", "type: page\ntitle: New\n", asNina)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "outside_workspace") {
		t.Errorf("a write outside the workspace: %d %s", w.Code, w.Body)
	}
	// the preview shows the workspace to its members
	if body := do(editorial, "GET", "/news/a", asNina).Body.String(); !strings.Contains(body, "Article A (Workspace)") {
		t.Errorf("nina's preview does not show the workspace:\n%s", body)
	}
	if body := do(editorial, "GET", "/news/a", asAnna).Body.String(); strings.Contains(body, "(Workspace)") {
		t.Error("the preview of the working tree shows the workspace")
	}
	// the overview of changes in the workspace is what the workspace changed
	var changes struct {
		Changes []struct{ Path, Kind string } `json:"changes"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes", asNina), &changes)
	if len(changes.Changes) != 1 || changes.Changes[0].Path != "/sites/demo/news/a.yaml" {
		t.Errorf("the changes nina sees: %+v", changes.Changes)
	}
	got := changesOfWorkspace(t, editorial, "news", asNina)
	if len(got.Changes) != 1 || got.Changes[0].Kind != "modified" || got.Changes[0].By != "nina" ||
		got.Changes[0].Title != "Article A (Workspace)" {
		t.Errorf("the changes of the workspace: %+v", got)
	}

	// meanwhile the same article goes live from the working tree: a conflict
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A (live)\nfields:\n  teaser: live\n")
	if w := do(editorial, "POST", "/_camus/api/publish", `{"paths": ["/sites/demo/news"]}`, asAnna); w.Code != 201 {
		t.Fatalf("publish from the working tree: %d %s", w.Code, w.Body)
	}
	if got := changesOfWorkspace(t, editorial, "news", asNina); got.Conflicts != 1 {
		t.Fatalf("no conflict: %+v", got)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asPetra); w.Code != 200 {
		t.Fatalf("petra enters it: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "POST", "/_camus/api/publish", `{"sites": ["demo"]}`, asPetra)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "workspace_conflicts") {
		t.Fatalf("publishing over a conflict: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/resolve", `{"path": "/sites/demo/news/a.yaml",
		"keep": true}`, asNina); w.Code != 200 {
		t.Fatalf("keep: %d %s", w.Code, w.Body)
	}

	// published from the workspace, the change goes live; the working tree follows, the workspace is empty again
	w = do(editorial, "POST", "/_camus/api/publish", `{"sites": ["demo"], "message": "News"}`, asPetra)
	if w.Code != 201 {
		t.Fatalf("publish the workspace: %d %s", w.Code, w.Body)
	}
	eventually(t, "the workspace's change live", func() bool {
		return strings.Contains(do(live, "GET", "/news/a").Body.String(), "Article A (Workspace)")
	})
	if body := do(live, "GET", "/").Body.String(); !strings.Contains(body, "Version 1") {
		t.Errorf("the rest of the site changed:\n%s", body)
	}
	if got := changesOfWorkspace(t, editorial, "news", asNina); len(got.Changes) != 0 {
		t.Errorf("the workspace keeps what went live: %+v", got)
	}
	// the working tree held what was live before (it published it), so it follows
	if got := env.read("sites/demo/news/a.yaml"); !strings.Contains(got, "(Workspace)") {
		t.Errorf("the working tree: %q", got)
	}
	var releases []struct {
		ID        string `json:"id"`
		Workspace string `json:"workspace"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/releases", asPetra), &releases)
	if len(releases) == 0 || releases[0].Workspace != "news" {
		t.Errorf("the release does not name its workspace: %+v", releases)
	}
}

func TestWorkspaceReleaseIsFollowedByTheWorkingTree(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "news", "site": "demo", "paths": ["/news"], "users": ["petra"]}`, asPetra); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asPetra); w.Code != 200 {
		t.Fatalf("enter: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml",
		"type: article\ntitle: Article A new\n", asPetra); w.Code != 204 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/c.yaml",
		"type: article\ntitle: Article C\n", asPetra); w.Code != 204 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/news/b.yaml", asPetra); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"paths": ["/sites/demo/news"]}`, asPetra); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	if got := env.read("sites/demo/news/a.yaml"); !strings.Contains(got, "Article A new") {
		t.Errorf("the working tree did not follow the changed article: %q", got)
	}
	if got := env.read("sites/demo/news/c.yaml"); !strings.Contains(got, "Article C") {
		t.Errorf("the working tree did not follow the new article: %q", got)
	}
	if w := do(editorial, "GET", "/_camus/api/resources/sites/demo/news/b.yaml", asAnna); w.Code != 404 {
		t.Errorf("the working tree kept the deleted article: %d", w.Code)
	}
	// so the working tree has nothing left to publish
	var changes struct {
		Changes []struct{ Path string } `json:"changes"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes", asAnna), &changes)
	if len(changes.Changes) != 0 {
		t.Errorf("the working tree differs from live: %+v", changes.Changes)
	}
}

func TestExclusiveWorkspaceLocksTheWorkingTree(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "news", "site": "demo", "paths": ["/news"], "roles": ["newsroom"], "exclusive": true}`,
		asPetra); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml", "type: article\ntitle: X\n", asAnna)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "workspace_locked") {
		t.Errorf("a write in the working tree to what the workspace holds: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", "type: page\ntitle: Start\n",
		asAnna); w.Code != 204 {
		t.Errorf("a write beside it: %d %s", w.Code, w.Body)
	}
	// a site that workspaces work on is not renamed or deleted under them
	w = do(editorial, "POST", "/_camus/api/site-store/demo/delete", `{"dry_run": true}`, asAdmin)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "site_has_workspaces") {
		t.Errorf("deleting the site of a workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/api/workspaces/news", asPetra); w.Code != 200 {
		t.Fatalf("delete the workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml", "type: article\ntitle: X\n",
		asAnna); w.Code != 204 {
		t.Errorf("the lock outlived the workspace: %d %s", w.Code, w.Body)
	}
}

func TestWorkspaceChangesAreTakenIntoTheWorkingTree(t *testing.T) {
	env := newEnv(t)
	requireApproval(t, env, "")
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "news", "site": "demo", "paths": ["/news"], "roles": ["newsroom"]}`, asPetra); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asNina); w.Code != 200 {
		t.Fatalf("enter: %d %s", w.Code, w.Body)
	}
	for p, title := range map[string]string{"a": "Article A by Nina", "c": "Article C"} {
		if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/"+p+".yaml",
			"type: article\ntitle: "+title+"\n", asNina); w.Code != 204 {
			t.Fatalf("save %s: %d %s", p, w.Code, w.Body)
		}
	}
	// meanwhile the working tree changes one of them
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml",
		"type: article\ntitle: Article A by Emil\n", asEmil); w.Code != 204 {
		t.Fatalf("save in the working tree: %d %s", w.Code, w.Body)
	}

	if w := do(editorial, "POST", "/_camus/api/workspaces/news/take", `{}`, asEmil); w.Code != 403 {
		t.Errorf("a stranger takes: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "POST", "/_camus/api/workspaces/news/take", `{}`, asNina)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "working_tree_changed") ||
		!strings.Contains(w.Body.String(), "/sites/demo/news/a.yaml") {
		t.Fatalf("take over a change of the working tree: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/take", `{"paths": ["/sites/demo/news/c.yaml"]}`,
		asNina); w.Code != 200 || !strings.Contains(w.Body.String(), `"taken":1`) {
		t.Fatalf("take the other: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/take", `{"overwrite": true}`, asNina); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"taken":1`) {
		t.Fatalf("overwrite: %d %s", w.Code, w.Body)
	}
	if got := env.read("sites/demo/news/a.yaml"); !strings.Contains(got, "by Nina") {
		t.Errorf("the working tree has %q", got)
	}
	if got := env.read("sites/demo/news/c.yaml"); !strings.Contains(got, "Article C") {
		t.Errorf("the working tree has %q", got)
	}
	if left := changesOfWorkspace(t, editorial, "news", asNina); len(left.Changes) != 0 {
		t.Errorf("the workspace kept %+v", left.Changes)
	}

	// published from the working tree, the changes are Nina's: Emil may ask for it, and is no author
	w = do(editorial, "POST", "/_camus/api/approvals", `{"sites": ["demo"], "message": "news"}`, asEmil)
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	var submitted struct {
		Authors []string `json:"authors"`
	}
	decodeJSON(t, w, &submitted)
	if len(submitted.Authors) != 1 || submitted.Authors[0] != "nina" {
		t.Errorf("authors %q", submitted.Authors)
	}
}

func TestWorkspaceConflictIsMergedFieldByField(t *testing.T) {
	env := newEnv(t)
	requireApproval(t, env, "")
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "news", "site": "demo", "paths": ["/news"], "roles": ["newsroom"]}`, asPetra); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asNina); w.Code != 200 {
		t.Fatalf("enter: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml",
		"type: article\ntitle: Article A (Nina)\nfields:\n  teaser: Teaser A (Nina)\n", asNina); w.Code != 204 {
		t.Fatalf("save in the workspace: %d %s", w.Code, w.Body)
	}
	// meanwhile Emil changes the article in the working tree, and it goes live
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml",
		"type: article\ntitle: Article A\nfields:\n  teaser: Teaser A (Emil)\n  body: Text by Emil\n", asEmil); w.Code != 204 {
		t.Fatalf("save in the working tree: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "POST", "/_camus/api/approvals", `{"sites": ["demo"], "message": "Emil"}`, asEmil)
	var request struct {
		ID string `json:"id"`
	}
	decodeJSON(t, w, &request)
	if w := do(editorial, "POST", "/_camus/api/approvals/"+request.ID+"/approve", `{"note": "ok"}`, asAnna); w.Code != 200 {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	if changes := changesOfWorkspace(t, editorial, "news", asNina); changes.Conflicts != 1 {
		t.Fatalf("the conflict: %+v", changes)
	}

	var proposal struct {
		State     string `json:"state"`
		BaseKnown bool   `json:"base_known"`
		Conflicts []struct {
			Path   string `json:"path"`
			Field  string `json:"field"`
			Ours   struct{ Text string }
			Theirs struct{ Text string }
		} `json:"conflicts"`
		Taken []struct {
			Path string `json:"path"`
		} `json:"taken"`
	}
	w = do(editorial, "GET", "/_camus/api/workspaces/news/merge?path=/sites/demo/news/a.yaml", asNina)
	if w.Code != 200 {
		t.Fatalf("proposal: %d %s", w.Code, w.Body)
	}
	decodeJSON(t, w, &proposal)
	if !proposal.BaseKnown || len(proposal.Conflicts) != 1 || proposal.Conflicts[0].Path != "/fields/teaser" ||
		proposal.Conflicts[0].Field != "teaser" || proposal.Conflicts[0].Theirs.Text != "Teaser A (Emil)" ||
		len(proposal.Taken) != 1 || proposal.Taken[0].Path != "/fields/body" {
		t.Fatalf("proposal %+v", proposal)
	}
	body := `{"path": "/sites/demo/news/a.yaml", "state": "` + proposal.State + `", "choices": %s}`
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/merge", fmt.Sprintf(body, `{}`), asNina); w.Code != 422 ||
		!strings.Contains(w.Body.String(), "merge_choices") {
		t.Errorf("a merge without a choice: %d %s", w.Code, w.Body)
	}
	// Petra, a publisher, merges it: the teaser as Emil wrote it
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/merge",
		fmt.Sprintf(body, `{"/fields/teaser": "theirs"}`), asPetra); w.Code != 200 {
		t.Fatalf("merge: %d %s", w.Code, w.Body)
	}
	got := resourceOf(t, editorial, "/sites/demo/news/a.yaml", asNina)
	if got != "type: article\ntitle: Article A (Nina)\nfields:\n  teaser: Teaser A (Emil)\n  body: Text by Emil\n" {
		t.Errorf("merged: %q", got)
	}
	if changes := changesOfWorkspace(t, editorial, "news", asNina); changes.Conflicts != 0 || len(changes.Changes) != 1 {
		t.Errorf("after the merge: %+v", changes)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/merge", fmt.Sprintf(body, `{"/fields/teaser": "ours"}`),
		asPetra); w.Code != 409 {
		t.Errorf("a second merge: %d %s", w.Code, w.Body)
	}

	// what goes live over Emil's version is Nina's title, merged by Petra
	w = do(editorial, "POST", "/_camus/api/approvals", `{"sites": ["demo"], "message": "Nina"}`, asNina)
	var submitted struct {
		Authors []string `json:"authors"`
	}
	decodeJSON(t, w, &submitted)
	if w.Code != 201 || strings.Join(submitted.Authors, ",") != "nina,petra" {
		t.Errorf("submit: %d %s", w.Code, w.Body)
	}
}

func TestWorkspaceTextIsMergedLineByLine(t *testing.T) {
	env := newEnv(t)
	requireApproval(t, env, "")
	editorial := env.handler("editorial")
	golive := func(message string) {
		t.Helper()
		w := do(editorial, "POST", "/_camus/api/approvals", `{"sites": ["demo"], "message": "`+message+`"}`, asEmil)
		var request struct {
			ID string `json:"id"`
		}
		decodeJSON(t, w, &request)
		if w := do(editorial, "POST", "/_camus/api/approvals/"+request.ID+"/approve", `{"note": "ok"}`, asAnna); w.Code != 200 {
			t.Fatalf("approve: %d %s", w.Code, w.Body)
		}
	}
	article := "type: article\ntitle: Article A\nfields:\n  body: |\n    One.\n\n    Two.\n\n    Three.\n"
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml", article, asEmil); w.Code != 204 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	golive("Text")
	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "news", "site": "demo", "paths": ["/news"], "roles": ["newsroom"]}`, asPetra); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asNina); w.Code != 200 {
		t.Fatalf("enter: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml",
		strings.NewReplacer("One.", "One (Nina).", "Three.", "Three (Nina).").Replace(article), asNina); w.Code != 204 {
		t.Fatalf("save in the workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml",
		strings.Replace(article, "Three.\n", "Three (Emil).\n\n    Four.\n", 1), asEmil); w.Code != 204 {
		t.Fatalf("save in the working tree: %d %s", w.Code, w.Body)
	}
	golive("Emil")

	var proposal struct {
		State     string `json:"state"`
		Conflicts []struct {
			Path     string `json:"path"`
			Passages []struct {
				Text   string `json:"text"`
				Key    string `json:"key"`
				Ours   string `json:"ours"`
				Theirs string `json:"theirs"`
			} `json:"passages"`
		} `json:"conflicts"`
	}
	w := do(editorial, "GET", "/_camus/api/workspaces/news/merge?path=/sites/demo/news/a.yaml", asNina)
	if w.Code != 200 {
		t.Fatalf("proposal: %d %s", w.Code, w.Body)
	}
	decodeJSON(t, w, &proposal)
	if len(proposal.Conflicts) != 1 || proposal.Conflicts[0].Path != "/fields/body" ||
		len(proposal.Conflicts[0].Passages) != 2 {
		t.Fatalf("proposal %s", w.Body)
	}
	passages := proposal.Conflicts[0].Passages
	if passages[0].Text != "One (Nina).\n\nTwo.\n\n" || passages[1].Key != "/fields/body/#1" ||
		passages[1].Ours != "Three (Nina).\n" || passages[1].Theirs != "Three (Emil).\n\nFour.\n" {
		t.Errorf("passages %+v", passages)
	}
	body := `{"path": "/sites/demo/news/a.yaml", "state": "` + proposal.State + `", "choices": %s}`
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/merge", fmt.Sprintf(body, `{"/fields/body/#2": "both"}`),
		asNina); w.Code != 422 {
		t.Errorf("a merge without the choice of the passage: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/merge", fmt.Sprintf(body, `{"/fields/body/#1": "both"}`),
		asNina); w.Code != 200 {
		t.Fatalf("merge: %d %s", w.Code, w.Body)
	}
	got := resourceOf(t, editorial, "/sites/demo/news/a.yaml", asNina)
	if got != "type: article\ntitle: Article A\nfields:\n  body: |\n    One (Nina).\n\n    Two.\n\n    Three (Nina).\n"+
		"    Three (Emil).\n\n    Four.\n" {
		t.Errorf("merged: %q", got)
	}
}

func TestWorkspaceChangeIsMergedIntoTheWorkingTree(t *testing.T) {
	env := newEnv(t)
	requireApproval(t, env, "")
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "news", "site": "demo", "paths": ["/news"], "roles": ["newsroom"]}`, asPetra); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asNina); w.Code != 200 {
		t.Fatalf("enter: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml",
		"type: article\ntitle: Article A (Nina)\nfields:\n  teaser: Teaser A\n", asNina); w.Code != 204 {
		t.Fatalf("save in the workspace: %d %s", w.Code, w.Body)
	}
	// meanwhile Emil changes the teaser in the working tree
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/news/a.yaml",
		"type: article\ntitle: Article A\nfields:\n  teaser: Teaser A (Emil)\n", asEmil); w.Code != 204 {
		t.Fatalf("save in the working tree: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/workspaces/news/merge?path=/sites/demo/news/a.yaml", asNina); w.Code != 409 {
		t.Errorf("no conflict with what is live: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/workspaces/news/merge?path=/sites/demo/news/a.yaml&with=else", asNina); w.Code != 400 {
		t.Errorf("a merge with something else: %d %s", w.Code, w.Body)
	}
	var proposal struct {
		State     string `json:"state"`
		Conflicts []any  `json:"conflicts"`
		Taken     []struct {
			Path string `json:"path"`
		} `json:"taken"`
	}
	w := do(editorial, "GET", "/_camus/api/workspaces/news/merge?path=/sites/demo/news/a.yaml&with=tree", asNina)
	if w.Code != 200 {
		t.Fatalf("proposal: %d %s", w.Code, w.Body)
	}
	decodeJSON(t, w, &proposal)
	if len(proposal.Conflicts) != 0 || len(proposal.Taken) != 1 || proposal.Taken[0].Path != "/fields/teaser" {
		t.Fatalf("proposal %s", w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/merge",
		`{"path": "/sites/demo/news/a.yaml", "with": "tree", "state": "`+proposal.State+`", "choices": {}}`,
		asNina); w.Code != 200 {
		t.Fatalf("merge: %d %s", w.Code, w.Body)
	}
	if got := env.read("sites/demo/news/a.yaml"); got != "type: article\ntitle: Article A (Nina)\nfields:\n  teaser: Teaser A (Emil)\n" {
		t.Errorf("the working tree has %q", got)
	}
	if left := changesOfWorkspace(t, editorial, "news", asNina); len(left.Changes) != 0 {
		t.Errorf("the workspace kept %+v", left.Changes)
	}
	// published from the working tree, the change is Emil's and Nina's, who wrote it in the workspace and merged it
	w = do(editorial, "POST", "/_camus/api/approvals", `{"sites": ["demo"], "message": "news"}`, asEmil)
	var submitted struct {
		Authors []string `json:"authors"`
	}
	decodeJSON(t, w, &submitted)
	if w.Code != 201 || strings.Join(submitted.Authors, ",") != "emil,nina" {
		t.Errorf("submit: %d %s", w.Code, w.Body)
	}
}
