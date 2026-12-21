package server_test

import (
	"encoding/json"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// editInfoOf reads what the page tells the editing script (render.EditInfo).
type editInfo struct {
	Path, Site, Type, Version   string
	Active, Draft, Saved, Stale bool
	Locked, Partial             bool
	Undo, Redo                  int
}

func editInfoOf(t *testing.T, body string) editInfo {
	t.Helper()
	m := regexp.MustCompile(`<meta name="camus-edit" content="([^"]*)">`).FindStringSubmatch(body)
	var info editInfo
	if m == nil || json.Unmarshal([]byte(html.UnescapeString(m[1])), &info) != nil {
		t.Fatalf("no edit info in the page:\n%s", body)
	}
	return info
}

func asBen(r *http.Request) {
	r.Header.Set("X-Auth-Request-User", "ben")
	r.Header.Set("X-Auth-Request-Groups", "editor")
}

func draftCall(t *testing.T, h http.Handler, endpoint string, body map[string]any, opts ...any) (int, map[string]any) {
	t.Helper()
	data, _ := json.Marshal(body)
	w := do(h, "POST", "/_camus/api/drafts/"+endpoint, append([]any{string(data), asEditor}, opts...)...)
	return w.Code, jsonBody(t, w)
}

func TestChangesInThePageGoIntoADraftThatOnlyItsEditorSees(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	before := editInfoOf(t, do(editorial, "GET", "/start", asEditor).Body.String())
	if before.Draft || before.Saved || before.Stale {
		t.Fatalf("no draft yet: %+v", before)
	}

	code, res := elementsCall(t, editorial, start(map[string]any{"op": "insert", "index": 0, "draft": true, "version": before.Version, "element": map[string]any{"type": "text", "body": "from the draft"}}))
	if code != 200 || res["draft"] != true || !strings.HasPrefix(res["version"].(string), "draft-") {
		t.Fatalf("insert into the draft: %d %v", code, res)
	}
	if env.read("sites/demo/start.yaml") != startPage {
		t.Fatal("the page itself is untouched")
	}
	// the text goes into the same draft, on the draft's version
	patch, _ := json.Marshal(map[string]any{"version": res["version"], "draft": true, "set": []map[string]any{{"path": "title", "value": "New title"}}})
	w := do(editorial, "PATCH", "/_camus/api/models/sites/demo/start.yaml", string(patch), asEditor)
	var patched struct {
		Version string
		Draft   bool
	}
	decodeJSON(t, w, &patched)
	if w.Code != 200 || !patched.Draft || env.read("sites/demo/start.yaml") != startPage {
		t.Fatalf("text into the draft: %d %s", w.Code, w.Body)
	}

	// the editor sees the draft, at the page's own address
	page := do(editorial, "GET", "/start", asEditor).Body.String()
	info := editInfoOf(t, page)
	if !info.Draft || info.Saved || info.Stale || info.Version != patched.Version || !strings.Contains(page, "from the draft") || !strings.Contains(page, "New title") {
		t.Errorf("the editor's view shows the draft: %+v", info)
	}
	if !strings.Contains(page, `data-camus-field="title"`) {
		t.Error("and it is editable")
	}
	// the API gives the draft when asked for it, and says there is one otherwise
	var doc struct {
		Version, YAML string
		Draft         bool
		HasDraft      bool `json:"has_draft"`
		Data          map[string]any
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/start.yaml?draft=1", asEditor), &doc)
	if !doc.Draft || doc.Version != info.Version || !strings.Contains(doc.YAML, "from the draft") || doc.Data["title"] != "New title" {
		t.Errorf("?draft=1: %+v", doc)
	}
	doc = struct {
		Version, YAML string
		Draft         bool
		HasDraft      bool `json:"has_draft"`
		Data          map[string]any
	}{}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/start.yaml", asEditor), &doc)
	if doc.Draft || !doc.HasDraft || doc.YAML != startPage {
		t.Errorf("without ?draft=1 the page, with a note about the draft: %+v", doc)
	}

	// the saved page, to compare: nothing in it is editable, but the bar is there
	saved := do(editorial, "GET", "/start?camus-draft=off", asEditor).Body.String()
	if si := editInfoOf(t, saved); !si.Draft || !si.Saved || si.Version == info.Version {
		t.Errorf("?camus-draft=off: %+v", si)
	}
	if strings.Contains(saved, "from the draft") || strings.Contains(saved, "data-camus-field") || strings.Contains(saved, "data-camus-element") || !strings.Contains(saved, "inline.js") {
		t.Errorf("the saved page, without markers, with the editing script:\n%s", saved)
	}
	// without editing the editor sees their draft too (nothing marked), and the saved page beside it when asked
	viewOnly := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_edit", Value: "0"}) }
	plain := do(editorial, "GET", "/start", asEditor, viewOnly).Body.String()
	if vi := editInfoOf(t, plain); !vi.Draft || vi.Saved || vi.Active || !strings.Contains(plain, "from the draft") || strings.Contains(plain, "data-camus-field") {
		t.Errorf("without editing: the draft, unmarked: %+v", vi)
	}
	plain = do(editorial, "GET", "/start?camus-draft=off", asEditor, viewOnly).Body.String()
	if vi := editInfoOf(t, plain); !vi.Draft || !vi.Saved || strings.Contains(plain, "from the draft") {
		t.Errorf("without editing, ?camus-draft=off: the saved page: %+v", vi)
	}
	// everybody else sees the page: another editor and the preview of the UI
	for name, target := range map[string]string{"another editor": "/start", "the plain preview": "/start?camus-view=plain"} {
		opt := asEditor
		if name == "another editor" {
			opt = asBen
		}
		if body := do(editorial, "GET", target, opt).Body.String(); strings.Contains(body, "from the draft") || strings.Contains(body, "New title") {
			t.Errorf("%s sees the draft", name)
		}
	}
	if code, res := elementsCall(t, editorial, start(map[string]any{"op": "remove", "index": 0, "draft": true}), asBen); code != 200 || env.read("sites/demo/start.yaml") != startPage {
		t.Errorf("another editor's draft is their own: %d %v", code, res)
	}

	// saving: the draft becomes the page and is gone
	code, res = draftCall(t, editorial, "save", map[string]any{"path": "/sites/demo/start.yaml", "version": info.Version})
	if code != 200 || res["changed"] != true {
		t.Fatalf("save: %d %v", code, res)
	}
	got := env.read("sites/demo/start.yaml")
	if !strings.Contains(got, "from the draft") || !strings.Contains(got, "title: New title   # title") || !strings.Contains(got, "# comment on top") {
		t.Errorf("the page is the draft now, comments and all:\n%s", got)
	}
	if after := editInfoOf(t, do(editorial, "GET", "/start", asEditor).Body.String()); after.Draft || after.Version != res["version"] {
		t.Errorf("no draft any more, the page's version: %+v %v", after, res)
	}
	if code, _ := draftCall(t, editorial, "save", map[string]any{"path": "/sites/demo/start.yaml"}); code != 404 {
		t.Errorf("nothing left to save: %d", code)
	}
}

func TestAPageSavedSinceTheDraftBeganIsNotOverwrittenUnasked(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	if code, res := elementsCall(t, editorial, start(map[string]any{"op": "remove", "index": 0, "draft": true})); code != 200 {
		t.Fatalf("draft: %d %v", code, res)
	}
	other := strings.Replace(startPage, "title: Start", "title: By Ben", 1)
	env.write("sites/demo/start.yaml", other)

	if info := editInfoOf(t, do(editorial, "GET", "/start", asEditor).Body.String()); !info.Draft || !info.Stale {
		t.Errorf("the page says the draft is behind: %+v", info)
	}
	code, res := draftCall(t, editorial, "save", map[string]any{"path": "/sites/demo/start.yaml"})
	if code != 409 || res["conflict"] != "changed" || env.read("sites/demo/start.yaml") != other {
		t.Fatalf("refused, nothing written: %d %v", code, res)
	}
	if code, res = draftCall(t, editorial, "save", map[string]any{"path": "/sites/demo/start.yaml", "force": true}); code != 200 {
		t.Fatalf("forced: %d %v", code, res)
	}
	if got := env.read("sites/demo/start.yaml"); strings.Contains(got, "By Ben") || strings.Contains(got, "body: one") {
		t.Errorf("forced, the draft replaces the page:\n%s", got)
	}
}

func TestTwoWindowsOfOneEditorShareTheDraftAndNoticeEachOther(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	pageVersion := editInfoOf(t, do(editorial, "GET", "/start", asEditor).Body.String()).Version
	if code, res := elementsCall(t, editorial, start(map[string]any{"op": "remove", "index": 0, "draft": true, "version": pageVersion})); code != 200 {
		t.Fatalf("first window: %d %v", code, res)
	}
	// the second window still has the page's version: the draft moved on since
	code, res := elementsCall(t, editorial, start(map[string]any{"op": "remove", "index": 0, "draft": true, "version": pageVersion}))
	if code != 409 || res["conflict"] != "draft" {
		t.Errorf("second window: %d %v", code, res)
	}
	code, res = draftCall(t, editorial, "save", map[string]any{"path": "/sites/demo/start.yaml", "version": "draft-0000000000000000"})
	if code != 409 || res["conflict"] != "draft" || env.read("sites/demo/start.yaml") != startPage {
		t.Errorf("saving a draft that changed in another window: %d %v", code, res)
	}
}

func TestADraftCanBeThrownAway(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	if code, res := elementsCall(t, editorial, start(map[string]any{"op": "remove", "index": 0, "draft": true})); code != 200 {
		t.Fatalf("draft: %d %v", code, res)
	}
	if code, res := draftCall(t, editorial, "discard", map[string]any{"path": "/sites/demo/start.yaml"}); code != 200 || res["discarded"] != true {
		t.Fatalf("discard: %d %v", code, res)
	}
	if info := editInfoOf(t, do(editorial, "GET", "/start", asEditor).Body.String()); info.Draft || env.read("sites/demo/start.yaml") != startPage {
		t.Errorf("the page as it was, without a draft: %+v", info)
	}
	if code, res := draftCall(t, editorial, "discard", map[string]any{"path": "/sites/demo/start.yaml"}); code != 200 || res["discarded"] != false {
		t.Errorf("nothing to discard is no error: %d %v", code, res)
	}
	if code, _ := draftCall(t, editorial, "discard", map[string]any{"path": "/themes/x/theme.yaml"}); code != 400 {
		t.Errorf("only pages of a site have drafts: %d", code)
	}
}

func TestADraftMustStayAReadablePageAndRespectsWritePermissions(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	// the site settings stay with administrators, also as a draft
	env.write("sites/demo/_site.yaml", "type: site\ntitle: Demo\n")
	patch := `{"draft": true, "set": [{"path": "title", "value": "x"}]}`
	if w := do(editorial, "PATCH", "/_camus/api/models/sites/demo/_site.yaml", patch, func(r *http.Request) {
		r.Header.Set("X-Auth-Request-User", "ben")
		r.Header.Set("X-Auth-Request-Groups", "editor")
	}); w.Code != 403 {
		t.Errorf("an editor's draft of the site settings: %d %s", w.Code, w.Body)
	}
	// a draft is only begun from a page that exists
	if w := do(editorial, "PATCH", "/_camus/api/models/sites/demo/nope.yaml", patch, asEditor); w.Code != 404 {
		t.Errorf("draft of a missing page: %d %s", w.Code, w.Body)
	}
}

func TestDraftsOfPagesThatAreGoneAreDroppedWhenTheServerStarts(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	if code, res := elementsCall(t, editorial, start(map[string]any{"op": "remove", "index": 0, "draft": true})); code != 200 {
		t.Fatalf("draft: %d %v", code, res)
	}
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/start.yaml", asEditor); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	editorial = env.handler("editorial")          // a restart
	env.write("sites/demo/start.yaml", startPage) // and later a new page at the same address
	if info := editInfoOf(t, do(editorial, "GET", "/start", asEditor).Body.String()); info.Draft {
		t.Error("the old draft did not come back with the new page")
	}
}

func TestDraftsNeverReachARelease(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	if code, res := elementsCall(t, editorial, start(map[string]any{"op": "insert", "index": 0, "draft": true, "element": map[string]any{"type": "text", "body": "only in the draft"}})); code != 200 {
		t.Fatalf("draft: %d %v", code, res)
	}
	// the draft (and its steps) lies where the configuration says (beside the sites), not in the release store
	drafts, err := filepath.Glob(filepath.Join(env.content, "drafts", "*.json"))
	if err != nil || len(drafts) != 1 {
		t.Fatalf("one draft in drafts.dir: %v %v", drafts, err)
	}
	if _, err := os.Stat(filepath.Join(env.releases, "drafts")); !os.IsNotExist(err) {
		t.Errorf("nothing of the drafts in publish.dir: %v", err)
	}
	// the overview of changes and the resource API do not know it
	for _, target := range []string{"/_camus/api/changes", "/_camus/api/resources/"} {
		if body := do(editorial, "GET", target, asEditor).Body.String(); strings.Contains(body, "draft") || strings.Contains(body, "only in the draft") {
			t.Errorf("%s shows the draft: %s", target, body)
		}
	}
	// a full publish takes the page as it is saved; the live server never sees the draft
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "the release is live", func() bool { return do(live, "GET", "/start").Code == 200 })
	if body := do(live, "GET", "/start").Body.String(); strings.Contains(body, "only in the draft") {
		t.Error("the draft went live")
	}
	// bringing a release back into the working tree leaves the drafts alone
	var rels []struct{ ID string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/releases", asEditor), &rels)
	if len(rels) == 0 {
		t.Fatal("no release")
	}
	if w := do(editorial, "POST", "/_camus/api/releases/"+rels[0].ID+"/checkout", "", asAdmin); w.Code != 200 {
		t.Fatalf("checkout: %d %s", w.Code, w.Body)
	}
	if info := editInfoOf(t, do(editorial, "GET", "/start", asEditor).Body.String()); !info.Draft {
		t.Error("the draft survived the checkout")
	}
}

// putDraft sends the whole page into the editor's draft, as the form editor does.
func putDraft(t *testing.T, h http.Handler, page string, body map[string]any, opts ...any) (int, map[string]any) {
	t.Helper()
	body["draft"] = true
	data, _ := json.Marshal(body)
	w := do(h, "PUT", "/_camus/api/models"+page, append([]any{string(data), asEditor}, opts...)...)
	return w.Code, jsonBody(t, w)
}

func TestTheFormPutsTheWholePageIntoTheDraft(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	var doc struct {
		Version, YAML string
		Draft, Stale  bool
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/start.yaml?draft=1", asEditor), &doc)
	if doc.Draft {
		t.Fatalf("no draft yet: %+v", doc)
	}
	pageVersion := doc.Version

	// the form sends its data: the draft begins with it, the page stays
	code, res := putDraft(t, editorial, "/sites/demo/start.yaml", map[string]any{"version": pageVersion, "data": map[string]any{"type": "page", "title": "From the form", "fields": map[string]any{"body": "Hello"}}})
	if code != 200 || res["draft"] != true || !strings.HasPrefix(res["version"].(string), "draft-") || !strings.Contains(res["yaml"].(string), "title: From the form") {
		t.Fatalf("data into the draft: %d %v", code, res)
	}
	if env.read("sites/demo/start.yaml") != startPage {
		t.Fatal("the page itself is untouched")
	}
	// the YAML mode sends its text, comments and all, on the draft's version
	code, res = putDraft(t, editorial, "/sites/demo/start.yaml", map[string]any{"version": res["version"], "yaml": "# from the YAML\ntype: page\ntitle: From the YAML\n"})
	if code != 200 || res["draft"] != true || res["has_comments"] != true {
		t.Fatalf("yaml into the draft: %d %v", code, res)
	}
	draftVersion := res["version"]
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/start.yaml?draft=1", asEditor), &doc)
	if !doc.Draft || doc.Stale || doc.Version != draftVersion || doc.YAML != "# from the YAML\ntype: page\ntitle: From the YAML\n" {
		t.Errorf("?draft=1 gives the draft: %+v", doc)
	}
	// another window that still has the page's version is told the draft moved on; text that is no page stays out
	if code, res := putDraft(t, editorial, "/sites/demo/start.yaml", map[string]any{"version": pageVersion, "yaml": "type: page\ntitle: x\n"}); code != 409 || res["conflict"] != "draft" {
		t.Errorf("an old version: %d %v", code, res)
	}
	if code, res := putDraft(t, editorial, "/sites/demo/start.yaml", map[string]any{"version": draftVersion, "yaml": "title: no type\n"}); code != 422 {
		t.Errorf("invalid page: %d %v", code, res)
	}
	// a page saved since the draft began: the draft says so
	env.write("sites/demo/start.yaml", strings.Replace(startPage, "title: Start", "title: By Ben", 1))
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/start.yaml?draft=1", asEditor), &doc)
	if !doc.Draft || !doc.Stale {
		t.Errorf("a draft behind the page: %+v", doc)
	}
	// saving returns the page as it is now
	code, res = draftCall(t, editorial, "save", map[string]any{"path": "/sites/demo/start.yaml", "version": draftVersion, "force": true})
	if code != 200 || res["yaml"] != "# from the YAML\ntype: page\ntitle: From the YAML\n" || res["has_comments"] != true || env.read("sites/demo/start.yaml") != res["yaml"] {
		t.Errorf("save: %d %v", code, res)
	}

	// no draft of a page that does not exist, and none for creating one
	if code, _ := putDraft(t, editorial, "/sites/demo/nope.yaml", map[string]any{"yaml": "type: page\ntitle: x\n"}); code != 404 {
		t.Errorf("missing page: %d", code)
	}
	if code, _ := putDraft(t, editorial, "/sites/demo/new.yaml", map[string]any{"yaml": "type: page\ntitle: x\n", "create": true}); code != 400 {
		t.Errorf("create as a draft: %d", code)
	}
}

func TestADraftThatComesBackToThePageEnds(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	patch := func(version any, title string) map[string]any {
		body, _ := json.Marshal(map[string]any{"version": version, "draft": true, "set": []map[string]any{{"path": "title", "value": title}}})
		w := do(editorial, "PATCH", "/_camus/api/models/sites/demo/start.yaml", string(body), asEditor)
		if w.Code != 200 {
			t.Fatalf("patch %q: %d %s", title, w.Code, w.Body)
		}
		return jsonBody(t, w)
	}
	pageVersion := editInfoOf(t, do(editorial, "GET", "/start", asEditor).Body.String()).Version
	res := patch(pageVersion, "Different")
	if res["draft"] != true {
		t.Fatalf("a change begins the draft: %v", res)
	}
	res = patch(res["version"], "Start")
	if res["draft"] != false || res["version"] != pageVersion {
		t.Errorf("undone, the draft is gone and the page's version is back: %v", res)
	}
	if info := editInfoOf(t, do(editorial, "GET", "/start", asEditor).Body.String()); info.Draft {
		t.Errorf("no draft any more: %+v", info)
	}
	// the form sending the page as it is begins no draft and changes nothing, its comments included; the YAML mode, which
	// can change a comment, does
	if code, res := putDraft(t, editorial, "/sites/demo/start.yaml", map[string]any{"version": pageVersion, "yaml": startPage}); code != 200 || res["draft"] != false {
		t.Errorf("the page unchanged: %d %v", code, res)
	}
	var doc struct{ Data json.RawMessage }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/start.yaml", asEditor), &doc)
	if code, res := putDraft(t, editorial, "/sites/demo/start.yaml", map[string]any{"version": pageVersion, "data": doc.Data}); code != 200 || res["draft"] != false || res["yaml"] != startPage {
		t.Errorf("the form's data of the unchanged page: %d %v", code, res)
	}
	if code, res := putDraft(t, editorial, "/sites/demo/start.yaml", map[string]any{"version": pageVersion, "yaml": strings.Replace(startPage, "# comment on top", "# another comment", 1)}); code != 200 || res["draft"] != true {
		t.Errorf("a changed comment: %d %v", code, res)
	}
	draftCall(t, editorial, "discard", map[string]any{"path": "/sites/demo/start.yaml"})
	if entries, _ := os.ReadDir(filepath.Join(env.content, "drafts")); len(entries) != 0 {
		t.Errorf("nothing left in the drafts: %v", entries)
	}
}

// Every change of a draft is a step: undone one after the other back to the page as it is saved (which ends the draft),
// and done again, until a new change; saving the draft ends its steps.
func TestTheChangesOfADraftAreUndoneAndDoneAgainStepByStep(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	const page = "/sites/demo/start.yaml"
	patch := func(version any, title string) map[string]any {
		body, _ := json.Marshal(map[string]any{"version": version, "draft": true, "set": []map[string]any{{"path": "title", "value": title}}})
		w := do(editorial, "PATCH", "/_camus/api/models"+page, string(body), asEditor)
		if w.Code != 200 {
			t.Fatalf("patch %q: %d %s", title, w.Code, w.Body)
		}
		return jsonBody(t, w)
	}
	shown := func() (editInfo, string) {
		body := do(editorial, "GET", "/start", asEditor).Body.String()
		return editInfoOf(t, body), body
	}
	step := func(endpoint string, version any, undo, redo float64, draft bool) map[string]any {
		t.Helper()
		code, res := draftCall(t, editorial, endpoint, map[string]any{"path": page, "version": version})
		if code != 200 || res["undo"] != undo || res["redo"] != redo || res["draft"] != draft {
			t.Fatalf("%s: %d %v, want undo %v, redo %v, draft %v", endpoint, code, res, undo, redo, draft)
		}
		return res
	}
	pageVersion, _ := shown()
	res := patch(pageVersion.Version, "One")
	res = patch(res["version"], "Two")
	if code, inserted := elementsCall(t, editorial, start(map[string]any{"op": "insert", "index": 0, "draft": true, "version": res["version"], "element": map[string]any{"type": "text", "body": "inserted"}})); code != 200 {
		t.Fatalf("insert: %d %v", code, inserted)
	}
	info, body := shown()
	if info.Undo != 3 || info.Redo != 0 || !strings.Contains(body, "inserted") {
		t.Fatalf("three steps to undo: %+v", info)
	}

	res = step("undo", info.Version, 2, 1, true)
	if info, body = shown(); strings.Contains(body, "inserted") || !strings.Contains(body, "Two") || info.Version != res["version"] || info.Undo != 2 || info.Redo != 1 {
		t.Errorf("the element is gone again, the title stays: %+v", info)
	}
	res = step("undo", res["version"], 1, 2, true)
	res = step("undo", res["version"], 0, 3, false)
	if res["version"] != pageVersion.Version || env.read("sites/demo/start.yaml") != startPage {
		t.Errorf("back to the page as it is saved, which ends the draft: %v", res)
	}
	if info, _ = shown(); info.Draft || info.Undo != 0 || info.Redo != 3 {
		t.Errorf("no draft, but three steps to do again: %+v", info)
	}
	if code, res := draftCall(t, editorial, "undo", map[string]any{"path": page, "version": pageVersion.Version}); code != 409 || res["nothing"] != true {
		t.Errorf("nothing more to undo: %d %v", code, res)
	}

	res = step("redo", pageVersion.Version, 1, 2, true)
	if _, body = shown(); !strings.Contains(body, "One") {
		t.Error("done again, the draft begins again")
	}
	res = step("redo", res["version"], 2, 1, true)
	if code, stale := draftCall(t, editorial, "redo", map[string]any{"path": page, "version": "draft-old"}); code != 409 || stale["conflict"] != "draft" {
		t.Errorf("a draft changed in another window is not stepped unseen: %d %v", code, stale)
	}
	res = patch(res["version"], "Three")
	var doc struct{ Undo, Redo int }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models"+page+"?draft=1", asEditor), &doc)
	if doc.Undo != 3 || doc.Redo != 0 {
		t.Errorf("a new change cannot be followed by what was undone: %+v", doc)
	}

	if code, saved := draftCall(t, editorial, "save", map[string]any{"path": page, "version": res["version"]}); code != 200 {
		t.Fatalf("save: %d %v", code, saved)
	}
	if info, _ = shown(); info.Undo != 0 || info.Redo != 0 || !strings.Contains(env.read("sites/demo/start.yaml"), "Three") {
		t.Errorf("saved, the steps end: %+v", info)
	}
	if entries, _ := os.ReadDir(filepath.Join(env.content, "drafts")); len(entries) != 0 {
		t.Errorf("nothing left in the drafts: %v", entries)
	}
}

func TestThePreviewOfTheFormShowsTheEditorsDrafts(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	if code, res := putDraft(t, editorial, "/sites/demo/start.yaml", map[string]any{"yaml": strings.Replace(startPage, "title: Start", "title: Page in the draft", 1)}); code != 200 {
		t.Fatalf("draft of the page: %d %v", code, res)
	}
	// the page shows the teaser of news/a (related): its draft is shown there as well
	if code, res := putDraft(t, editorial, "/sites/demo/news/a.yaml", map[string]any{"yaml": "type: article\ntitle: Article A\nfields:\n  teaser: Teaser in the draft\n"}); code != 200 {
		t.Fatalf("draft of the article: %d %v", code, res)
	}
	preview := "/_camus/preview/demo/start?camus-view=plain"
	got := do(editorial, "GET", preview+"&camus-draft=on", asEditor).Body.String()
	if !strings.Contains(got, "Page in the draft") || !strings.Contains(got, "Teaser in the draft") {
		t.Errorf("the preview of the form shows the drafts:\n%s", got)
	}
	if strings.Contains(got, "camus-edit") || strings.Contains(got, "data-camus-field") {
		t.Errorf("and stays a plain preview:\n%s", got)
	}
	// the real view shows them too; the saved page beside it shows none
	if got := do(editorial, "GET", "/start", asEditor).Body.String(); !strings.Contains(got, "Page in the draft") || !strings.Contains(got, "Teaser in the draft") {
		t.Errorf("the real view shows the drafts:\n%s", got)
	}
	if got := do(editorial, "GET", "/start?camus-draft=off", asEditor).Body.String(); strings.Contains(got, "Page in the draft") || strings.Contains(got, "Teaser in the draft") || !strings.Contains(got, "Teaser A") {
		t.Errorf("the saved page shows none:\n%s", got)
	}
	// nobody else sees them: the preview without asking, another editor asking
	for name, opt := range map[string]func(*http.Request){"the preview without camus-draft=on": asEditor, "another editor": asBen} {
		target := preview
		if name == "another editor" {
			target += "&camus-draft=on"
		}
		if got := do(editorial, "GET", target, opt).Body.String(); strings.Contains(got, "in the draft") || !strings.Contains(got, "Teaser A") {
			t.Errorf("%s sees a draft:\n%s", name, got)
		}
	}
}

// The form editor asks its preview for the marks of the fields and content elements (camus-marks=on): by them the
// preview follows the form as it scrolls, and a click in the preview leads to the place in the form.
func TestThePreviewOfTheFormMarksTheFieldsWhenItAsks(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	editorial := env.handler("editorial")
	preview := "/_camus/preview/demo/start?camus-view=plain&camus-draft=on"
	got := do(editorial, "GET", preview+"&camus-marks=on", asEditor).Body.String()
	for _, mark := range []string{
		`data-camus-element="fields.elements.0"`,
		`data-camus-element="fields.elements.1.columns.0.elements.0"`,
		`data-camus-field="fields.elements.1.columns.0.elements.0.body"`,
	} {
		if !strings.Contains(got, mark) {
			t.Errorf("the preview carries %s:\n%s", mark, got)
		}
	}
	if strings.Contains(got, "camus-edit") || strings.Contains(got, "data-camus-placeholder") {
		t.Errorf("and nothing else of the editor:\n%s", got)
	}
	if got := do(editorial, "GET", preview, asEditor).Body.String(); strings.Contains(got, "data-camus-") {
		t.Errorf("without asking, no marks:\n%s", got)
	}
}

// draftsOf lists the drafts of a user as GET /_camus/api/drafts gives them.
type listedDraft struct {
	Path, Site, Title, Type, URL, Version string
	Stale, Gone                           bool
}

func draftsOf(t *testing.T, h http.Handler, as func(*http.Request)) []listedDraft {
	t.Helper()
	var out []listedDraft
	decodeJSON(t, do(h, "GET", "/_camus/api/drafts", as), &out)
	return out
}

func TestTheEditorListsTheirOwnDraftsWithWhatHappenedToThePages(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	env.write("sites/demo/docs/gone.yaml", "type: page\ntitle: Gone\n")
	editorial := env.handler("editorial")
	if got := draftsOf(t, editorial, asEditor); len(got) != 0 {
		t.Fatalf("no drafts yet: %+v", got)
	}
	for _, page := range []string{"/sites/demo/docs/gone.yaml", "/sites/demo/news/a.yaml", "/sites/demo/start.yaml"} {
		if code, res := putDraft(t, editorial, page, map[string]any{"yaml": "type: page\ntitle: Draft of " + page + "\n"}); code != 200 {
			t.Fatalf("draft of %s: %d %v", page, code, res)
		}
	}
	if code, res := putDraft(t, editorial, "/sites/demo/start.yaml", map[string]any{"yaml": "type: page\ntitle: Ben's draft\n"}, asBen); code != 200 {
		t.Fatalf("ben's draft: %d %v", code, res)
	}
	// somebody saves news/a, and docs/gone disappears outside of Camus (a checkout, the file system)
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A, saved anew\n")
	if err := os.Remove(filepath.Join(env.content, "sites/demo/docs/gone.yaml")); err != nil {
		t.Fatal(err)
	}
	got := draftsOf(t, editorial, asEditor)
	if len(got) != 3 || got[0].Path != "/sites/demo/start.yaml" {
		t.Fatalf("the editor's three drafts, the last changed first: %+v", got)
	}
	byPath := map[string]listedDraft{}
	for _, d := range got {
		byPath[d.Path] = d
	}
	if d := byPath["/sites/demo/start.yaml"]; d.Site != "demo" || d.Title != "Draft of /sites/demo/start.yaml" || d.Type != "page" || d.URL != "/start" || d.Stale || d.Gone || !strings.HasPrefix(d.Version, "draft-") {
		t.Errorf("a draft of a page as it is: %+v", d)
	}
	if d := byPath["/sites/demo/news/a.yaml"]; !d.Stale || d.Gone {
		t.Errorf("a page saved since the draft began: %+v", d)
	}
	if d := byPath["/sites/demo/docs/gone.yaml"]; !d.Gone || d.URL != "" {
		t.Errorf("a page that is gone: %+v", d)
	}
	if theirs := draftsOf(t, editorial, asBen); len(theirs) != 1 || theirs[0].Title != "Ben's draft" {
		t.Errorf("ben sees his own only: %+v", theirs)
	}
}

func TestDeletingAPageDropsItsDraftsAndMovingItTakesThemAlong(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	env.write("sites/demo/docs/x.yaml", "type: page\ntitle: X\n")
	env.write("sites/demo/docs/y.yaml", "type: page\ntitle: Y\n")
	editorial := env.handler("editorial")
	draftOf := func(page string, as func(*http.Request)) {
		t.Helper()
		if code, res := putDraft(t, editorial, page, map[string]any{"yaml": "type: page\ntitle: Draft\n"}, as); code != 200 {
			t.Fatalf("draft of %s: %d %v", page, code, res)
		}
	}
	paths := func(as func(*http.Request)) []string {
		var out []string
		for _, d := range draftsOf(t, editorial, as) {
			out = append(out, d.Path)
		}
		sort.Strings(out)
		return out
	}

	// a single page: the drafts of every user go with it
	draftOf("/sites/demo/docs/x.yaml", asEditor)
	draftOf("/sites/demo/docs/x.yaml", asBen)
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/docs/x.yaml", asEditor); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if len(paths(asEditor)) != 0 || len(paths(asBen)) != 0 {
		t.Errorf("no drafts of the deleted page left: %v %v", paths(asEditor), paths(asBen))
	}

	// a move takes the drafts along; a draft whose page the move left as it was still stands on it, one whose page it
	// rewrote does not
	draftOf("/sites/demo/news/a.yaml", asEditor)
	draftOf("/sites/demo/start.yaml", asEditor) // start refers to news/a: the move rewrites that reference
	if code, res := moveFiles(t, editorial, `{"source": "/sites/demo/news/a.yaml", "target": "/sites/demo/news/b.yaml"}`); code != 200 {
		t.Fatalf("move: %d %v", code, res)
	}
	got := map[string]listedDraft{}
	for _, d := range draftsOf(t, editorial, asEditor) {
		got[d.Path] = d
	}
	if d, ok := got["/sites/demo/news/b.yaml"]; !ok || d.Stale || d.Gone || d.URL != "/news/b" {
		t.Errorf("the draft moved with its page and still stands on it: %+v", got)
	}
	if _, ok := got["/sites/demo/news/a.yaml"]; ok {
		t.Error("nothing left at the old place")
	}
	if d := got["/sites/demo/start.yaml"]; !d.Stale {
		t.Errorf("the page that refers to it was rewritten: its draft is behind it now: %+v", d)
	}

	// a folder: the drafts of everything in it go
	draftOf("/sites/demo/docs/y.yaml", asBen)
	if code, res := folderCall(t, editorial, "folders/delete", map[string]any{"path": "/sites/demo/docs"}); code != 200 || res["done"] != true {
		t.Fatalf("delete folder: %d %v", code, res)
	}
	if len(paths(asBen)) != 0 {
		t.Errorf("no drafts of the deleted folder left: %v", paths(asBen))
	}
	if left := paths(asEditor); len(left) != 2 {
		t.Errorf("the drafts elsewhere stay: %v", left)
	}
}

func TestADraftIsMergedWithWhatWasSavedSinceItBegan(t *testing.T) {
	env := newEnv(t)
	page := "type: page\ntitle: Start\nfields:\n  teaser: Short\n  body: |\n    One.\n\n    Two.\n"
	env.write("sites/demo/start.yaml", page)
	editorial := env.handler("editorial")
	var doc struct{ Version string }
	decodeJSON(t, do(editorial, "GET", "/_camus/api/models/sites/demo/start.yaml?draft=1", asEditor), &doc)
	mine := strings.NewReplacer("title: Start", "title: My start", "One.", "One (mine).").Replace(page)
	if code, res := putDraft(t, editorial, "/sites/demo/start.yaml", map[string]any{"version": doc.Version, "yaml": mine}); code != 200 {
		t.Fatalf("draft: %d %v", code, res)
	}
	merge := func(query string) (int, map[string]any) {
		w := do(editorial, "GET", "/_camus/api/drafts/merge?path=/sites/demo/start.yaml"+query, asEditor)
		return w.Code, jsonBody(t, w)
	}
	if code, res := merge(""); code != 409 || res["code"] != "no_conflict" {
		t.Errorf("nothing saved meanwhile: %d %v", code, res)
	}
	// meanwhile Ben saves the teaser and the second paragraph, and the title
	env.write("sites/demo/start.yaml", strings.NewReplacer("teaser: Short", "teaser: Short (Ben)", "Two.", "Two (Ben).",
		"title: Start", "title: Ben's start").Replace(page))

	code, proposal := merge("")
	if code != 200 || proposal["base_known"] != true {
		t.Fatalf("proposal: %d %v", code, proposal)
	}
	if got, _ := json.Marshal([]any{proposal["conflicts"], proposal["taken"], proposal["combined"]}); !strings.Contains(string(got),
		`"path":"/title"`) || !strings.Contains(string(got), `[{"field":"teaser","path":"/fields/teaser"}],[{"field":"body","path":"/fields/body"}]`) {
		t.Fatalf("proposal %s", got)
	}
	body := map[string]any{"path": "/sites/demo/start.yaml", "state": proposal["state"], "choices": map[string]any{}}
	if code, res := draftCall(t, editorial, "merge", body); code != 422 || res["code"] != "merge_choices" {
		t.Errorf("a merge without the choice of the title: %d %v", code, res)
	}
	body["choices"] = map[string]any{"/title": "ours"}
	stale := map[string]any{"path": "/sites/demo/start.yaml", "state": "old", "choices": body["choices"]}
	if code, res := draftCall(t, editorial, "merge", stale); code != 409 || res["code"] != "merge_stale" {
		t.Errorf("a merge of another state: %d %v", code, res)
	}
	code, res := draftCall(t, editorial, "merge", body)
	if code != 200 || res["changed"] != true {
		t.Fatalf("merge: %d %v", code, res)
	}
	want := "type: page\ntitle: My start\nfields:\n  teaser: Short (Ben)\n  body: |\n    One (mine).\n\n    Two (Ben).\n"
	if got := env.read("sites/demo/start.yaml"); got != want || res["yaml"] != want {
		t.Errorf("merged:\n%s", got)
	}
	if code, res := merge(""); code != 404 {
		t.Errorf("the draft is gone: %d %v", code, res)
	}
}
