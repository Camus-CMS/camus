package server_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// presenceAnswer is what an open editor learns with its heartbeat (see admin/presence_api.go).
type presenceAnswer struct {
	Others []struct {
		User, Name     string
		Open, Changing bool
		Since, Draft   time.Time
	}
	Elsewhere, Drafts, Gone, Behind bool
	Version                         string
	Every                           int
	By                              *struct {
		User, Name string
		At         time.Time
		You        bool
	}
}

const presencePage = "/_camus/api/presence/sites/demo/news/a.yaml"

func beat(t *testing.T, h http.Handler, as func(*http.Request), params url.Values) presenceAnswer {
	t.Helper()
	w := do(h, "GET", presencePage+"?"+params.Encode(), as)
	if w.Code != http.StatusOK {
		t.Fatalf("heartbeat %v: %d %s", params, w.Code, w.Body)
	}
	var answer presenceAnswer
	decodeJSON(t, w, &answer)
	return answer
}

func TestAnOpenEditorLearnsWhoElseWorksOnThePageAndWhoSavedIt(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	var doc struct{ Version string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/news/a.yaml", asEditor), &doc)

	// Anna opens the page: nobody else is there
	anna := beat(t, editorial, asEditor, url.Values{"window": {"a1"}, "version": {doc.Version}, "drafts": {"1"}})
	if len(anna.Others) != 0 || anna.Behind || anna.Gone || anna.Version != doc.Version || anna.Every <= 0 || !anna.Drafts {
		t.Fatalf("alone: %+v", anna)
	}
	// Ben opens it too and sees Anna; Anna, with changes now, sees Ben
	ben := beat(t, editorial, asBen, url.Values{"window": {"b1"}, "version": {doc.Version}})
	if len(ben.Others) != 1 || ben.Others[0].User != editor || !ben.Others[0].Open || ben.Others[0].Changing || ben.Others[0].Since.IsZero() {
		t.Fatalf("Ben sees Anna: %+v", ben)
	}
	anna = beat(t, editorial, asEditor, url.Values{"window": {"a1"}, "version": {doc.Version}, "changing": {"1"}})
	if len(anna.Others) != 1 || anna.Others[0].User != "ben" || anna.Others[0].Name != "ben" {
		t.Fatalf("Anna sees Ben: %+v", anna)
	}
	if ben = beat(t, editorial, asBen, url.Values{"window": {"b1"}, "version": {doc.Version}}); !ben.Others[0].Changing {
		t.Errorf("Ben sees that Anna is changing the page: %+v", ben)
	}
	// a second window of Anna is Anna once, and her first window learns of the second one
	beat(t, editorial, asEditor, url.Values{"window": {"a2"}, "version": {doc.Version}})
	if ben = beat(t, editorial, asBen, url.Values{"window": {"b1"}, "version": {doc.Version}}); len(ben.Others) != 1 || !ben.Others[0].Changing {
		t.Errorf("Anna in two windows is one person, changing in one of them: %+v", ben)
	}
	if anna = beat(t, editorial, asEditor, url.Values{"window": {"a1"}, "version": {doc.Version}, "changing": {"1"}}); !anna.Elsewhere {
		t.Errorf("Anna has the page open in another window: %+v", anna)
	}
	// the other window closes; nobody can close a window of somebody else
	if w := do(editorial, "GET", presencePage+"?window=a2&leave=1", asBen); w.Code != http.StatusNoContent {
		t.Fatalf("leave: %d %s", w.Code, w.Body)
	}
	if anna = beat(t, editorial, asEditor, url.Values{"window": {"a1"}, "version": {doc.Version}}); !anna.Elsewhere {
		t.Errorf("Ben cannot close a window of Anna: %+v", anna)
	}
	do(editorial, "GET", presencePage+"?window=a2&leave=1", asEditor)
	if anna = beat(t, editorial, asEditor, url.Values{"window": {"a1"}, "version": {doc.Version}}); anna.Elsewhere {
		t.Errorf("Anna's other window is closed: %+v", anna)
	}

	// Ben saves the page: Anna's editor, which works on the version she opened, hears who saved it
	save, _ := json.Marshal(map[string]any{"yaml": "type: article\ntitle: By Ben\n", "version": doc.Version})
	if w := do(editorial, "PUT", "/_camus/api/models/sites/demo/news/a.yaml", string(save), asBen); w.Code != http.StatusOK {
		t.Fatalf("Ben saves: %d %s", w.Code, w.Body)
	}
	anna = beat(t, editorial, asEditor, url.Values{"window": {"a1"}, "version": {doc.Version}})
	if !anna.Behind || anna.Version == doc.Version || anna.By == nil || anna.By.User != "ben" || anna.By.You || anna.By.At.IsZero() {
		t.Fatalf("Anna hears that Ben saved: %+v", anna)
	}
	if again := beat(t, editorial, asEditor, url.Values{"window": {"a1"}, "version": {anna.Version}}); again.Behind {
		t.Errorf("on the version saved now, nothing is behind: %+v", again)
	}
	// Ben's own editor knows it was him
	if ben = beat(t, editorial, asBen, url.Values{"window": {"b2"}, "version": {doc.Version}}); ben.By == nil || !ben.By.You {
		t.Errorf("a save of Ben's other window is his own: %+v", ben)
	}

	// a change written past Camus (straight to the disk) has no author in the journal: nobody is named
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: From the disk\n")
	if anna = beat(t, editorial, asEditor, url.Values{"window": {"a1"}, "version": {doc.Version}}); !anna.Behind || anna.By != nil {
		t.Errorf("a change from outside Camus names nobody: %+v", anna)
	}
}

func TestTheHeartbeatNamesTheDraftsOfOthersAndFollowsTheOwnDraft(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	var doc struct{ Version string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/news/a.yaml", asEditor), &doc)
	// Ben changes the page into his draft, and closes the editor
	patch, _ := json.Marshal(map[string]any{"version": doc.Version, "draft": true, "set": []map[string]any{{"path": "title", "value": "Draft by Ben"}}})
	if w := do(editorial, "PATCH", "/_camus/api/models/sites/demo/news/a.yaml", string(patch), asBen); w.Code != http.StatusOK {
		t.Fatalf("Ben's draft: %d %s", w.Code, w.Body)
	}
	anna := beat(t, editorial, asEditor, url.Values{"window": {"a1"}, "version": {doc.Version}, "drafts": {"1"}})
	if len(anna.Others) != 1 || anna.Others[0].User != "ben" || anna.Others[0].Open || anna.Others[0].Draft.IsZero() || !anna.Drafts {
		t.Fatalf("Anna sees Ben's draft: %+v", anna)
	}
	if anna = beat(t, editorial, asEditor, url.Values{"window": {"a1"}, "version": {doc.Version}}); len(anna.Others) != 0 || anna.Drafts {
		t.Errorf("without ?drafts=1 only who has the page open: %+v", anna)
	}
	// Anna's own draft: her editor sends the version of the draft, and hears of a save since the draft began
	patch, _ = json.Marshal(map[string]any{"version": doc.Version, "draft": true, "set": []map[string]any{{"path": "title", "value": "Draft by Anna"}}})
	var drafted struct{ Version string }
	decodeJSON(t, do(editorial, "PATCH", "/_camus/api/models/sites/demo/news/a.yaml", string(patch), asEditor), &drafted)
	if anna = beat(t, editorial, asEditor, url.Values{"window": {"a1"}, "version": {drafted.Version}}); anna.Behind {
		t.Fatalf("the draft stands on the page as saved: %+v", anna)
	}
	if code, res := draftCallAs(t, editorial, asBen, "save", map[string]any{"path": "/sites/demo/news/a.yaml"}); code != 200 {
		t.Fatalf("Ben saves his draft: %d %v", code, res)
	}
	anna = beat(t, editorial, asEditor, url.Values{"window": {"a1"}, "version": {drafted.Version}})
	if !anna.Behind || anna.By == nil || anna.By.User != "ben" {
		t.Fatalf("Anna's draft began before Ben saved: %+v", anna)
	}

	// saving her draft now says who saved, what the page was when her draft began, and what it is now
	code, res := draftCall(t, editorial, "save", map[string]any{"path": "/sites/demo/news/a.yaml"})
	by, _ := res["by"].(map[string]any)
	if code != http.StatusConflict || res["conflict"] != "changed" || by["user"] != "ben" ||
		!strings.Contains(res["origin"].(string), "Article A") || !strings.Contains(res["yaml"].(string), "Draft by Ben") {
		t.Fatalf("the conflict of saving the draft: %d %v", code, res)
	}

	// Ben deletes the page (which nothing refers to any more): Anna's editor hears that it is gone, and who deleted it
	env.write("sites/demo/index.yaml", "type: page\ntitle: Start\n")
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/news/a.yaml", asBen); w.Code != http.StatusOK {
		t.Fatalf("Ben deletes the page: %d %s", w.Code, w.Body)
	}
	anna = beat(t, editorial, asEditor, url.Values{"window": {"a1"}, "version": {drafted.Version}})
	if !anna.Gone || anna.Behind || anna.By == nil || anna.By.User != "ben" {
		t.Errorf("Anna hears that Ben deleted the page: %+v", anna)
	}
}

func TestAConflictOfSavingNamesWhoSavedInTheMeantime(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	var doc struct{ Version string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/news/a.yaml", asEditor), &doc)
	save := func(as func(*http.Request), title string) *jsonAnswer {
		body, _ := json.Marshal(map[string]any{"yaml": "type: article\ntitle: " + title + "\n", "version": doc.Version})
		w := do(editorial, "PUT", "/_camus/api/models/sites/demo/news/a.yaml", string(body), as)
		return &jsonAnswer{code: w.Code, body: jsonBody(t, w)}
	}
	if first := save(asBen, "By Ben"); first.code != http.StatusOK {
		t.Fatalf("Ben saves: %+v", first)
	}
	second := save(asEditor, "By Anna")
	by, _ := second.body["by"].(map[string]any)
	if second.code != http.StatusConflict || second.body["conflict"] != "changed" || by["user"] != "ben" || by["you"] == true ||
		!strings.Contains(second.body["yaml"].(string), "By Ben") {
		t.Fatalf("Anna's save names Ben: %+v", second)
	}
	// into a draft from the version she opened: the same
	patch, _ := json.Marshal(map[string]any{"version": doc.Version, "draft": true, "set": []map[string]any{{"path": "title", "value": "Draft"}}})
	w := do(editorial, "PATCH", "/_camus/api/models/sites/demo/news/a.yaml", string(patch), asEditor)
	res := jsonBody(t, w)
	if by, _ := res["by"].(map[string]any); w.Code != http.StatusConflict || by["user"] != "ben" {
		t.Errorf("the first change into a draft names Ben: %d %v", w.Code, res)
	}
}

func TestTheHeartbeatComesFromTheUIOnly(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	foreign := func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }
	if w := do(editorial, "GET", presencePage+"?window=x", asEditor, foreign); w.Code != http.StatusForbidden {
		t.Errorf("from another site: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", presencePage, asEditor); w.Code != http.StatusBadRequest {
		t.Errorf("without a window: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/presence/sites/demo/news/a.yaml?window=x"); w.Code != http.StatusUnauthorized {
		t.Errorf("nobody signed in: %d %s", w.Code, w.Body)
	}
}

type jsonAnswer struct {
	code int
	body map[string]any
}

// draftCallAs is draftCall as somebody else.
func draftCallAs(t *testing.T, h http.Handler, as func(*http.Request), endpoint string, body map[string]any) (int, map[string]any) {
	t.Helper()
	data, _ := json.Marshal(body)
	w := do(h, "POST", "/_camus/api/drafts/"+endpoint, string(data), as)
	return w.Code, jsonBody(t, w)
}
