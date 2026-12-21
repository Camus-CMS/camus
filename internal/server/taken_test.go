package server_test

import (
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/audit/audittest"
)

// writesOf returns the writes and deletions of the working tree the audit heard of at path (those without a workspace).
func writesOf(keeper *audittest.Keeper, path string) []audit.Event {
	var writes []audit.Event
	for _, event := range keeper.Events() {
		if (event.Action == audit.ActionContentWrite || event.Action == audit.ActionContentDelete) &&
			event.Target["path"] == path && event.Target["workspace"] == "" {
			writes = append(writes, event)
		}
	}
	return writes
}

// What is taken from a workspace into the working tree is a write of the working tree like any other: the audit hears
// of it, by whoever takes it, and keeps its content, also where it was merged with the working tree on the way; and
// the history of the page shows it.
func TestWhatIsTakenFromAWorkspaceIsRecordedAndKept(t *testing.T) {
	env := newEnv(t)
	keeper := env.keepSaves()
	env.write("sites/demo/news/d.yaml", "type: article\ntitle: Article D\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/workspaces",
		`{"name": "news", "site": "demo", "paths": ["/news"], "roles": ["newsroom"]}`, asPetra); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asNina); w.Code != 200 {
		t.Fatalf("enter: %d %s", w.Code, w.Body)
	}
	const mergedPage, newPage, deletedPage = "sites/demo/news/a.yaml", "sites/demo/news/c.yaml", "sites/demo/news/d.yaml"
	article := saveAs(t, editorial, newPage, "type: article\ntitle: Article C\n", asNina)
	if w := do(editorial, "DELETE", "/_camus/api/resources/"+deletedPage, asNina); w.Code != 200 {
		t.Fatalf("delete in the workspace: %d %s", w.Code, w.Body)
	}
	saveAs(t, editorial, mergedPage, "type: article\ntitle: Article A (Nina)\nfields:\n  teaser: Teaser A\n", asNina)
	// meanwhile Emil changes the teaser in the working tree
	emils := saveAs(t, editorial, mergedPage, "type: article\ntitle: Article A\nfields:\n  teaser: Teaser A (Emil)\n", asEmil)

	// taken as it is: a new page and a deletion
	w := do(editorial, "POST", "/_camus/api/workspaces/news/take", `{"paths": ["/`+newPage+`", "/`+deletedPage+`"]}`, asNina)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"taken":2`) {
		t.Fatalf("take: %d %s", w.Code, w.Body)
	}
	if writes := writesOf(keeper, "/"+newPage); len(writes) != 1 || writes[0].After != audit.SHA256(article) ||
		writes[0].Before != "" || writes[0].Actor.User != "nina" {
		t.Errorf("the audit hears of what is taken, by whoever takes it: %+v", writes)
	}
	if writes := writesOf(keeper, "/"+deletedPage); len(writes) != 1 || writes[0].Action != audit.ActionContentDelete ||
		writes[0].After != "" || writes[0].Actor.User != "nina" {
		t.Errorf("the audit hears of the deletion taken: %+v", writes)
	}
	var taken savesAnswer
	decodeJSON(t, do(editorial, "GET", "/_camus/api/history/"+newPage, asEmil), &taken)
	if len(taken.Saves) != 1 || taken.Saves[0].State != article || taken.Saves[0].User != "nina" {
		t.Errorf("the history of the page in the working tree shows the save in the workspace: %+v", taken.Saves)
	}
	if w := do(editorial, "GET", "/_camus/api/saves/"+article+"/models/"+newPage, asEmil); w.Code != 200 {
		t.Errorf("and reads it: %d %s", w.Code, w.Body)
	}

	// taken merged with the working tree
	var proposal struct{ State string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/workspaces/news/merge?path=/"+mergedPage+"&with=tree", asNina), &proposal)
	if w := do(editorial, "POST", "/_camus/api/workspaces/news/merge",
		`{"path": "/`+mergedPage+`", "with": "tree", "state": "`+proposal.State+`", "choices": {}}`, asNina); w.Code != 200 {
		t.Fatalf("merge: %d %s", w.Code, w.Body)
	}
	merged := saveSum("type: article\ntitle: Article A (Nina)\nfields:\n  teaser: Teaser A (Emil)\n")
	if got := env.read(mergedPage); saveSum(got) != merged {
		t.Fatalf("the working tree has %q", got)
	}
	writes := writesOf(keeper, "/"+mergedPage)
	if last := writes[len(writes)-1]; last.Before != audit.SHA256(emils) || last.After != audit.SHA256(merged) ||
		last.Actor.User != "nina" {
		t.Errorf("the audit hears of the merge, by whoever takes it: %+v", writes)
	}
	if kept, ok := keeper.Content(merged); !ok || !strings.Contains(string(kept), "Teaser A (Emil)") {
		t.Error("the audit keeps what the merge wrote")
	}
	var history savesAnswer
	decodeJSON(t, do(editorial, "GET", "/_camus/api/history/"+mergedPage, asEmil), &history)
	if len(history.Saves) == 0 || history.Saves[0].State != merged || history.Saves[0].User != "nina" {
		t.Errorf("the history of the page shows the merge: %+v", history.Saves)
	}
}
