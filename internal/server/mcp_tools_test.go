package server_test

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An agent moves, copies and deletes pages and folders as the editorial UI does: a move rewrites the links to what it
// moves, a deletion goes into the trash, from where the agent brings it back, and what other pages refer to stays.
func TestAnAgentMovesCopiesAndDeletesWhatTheTrashBringsBack(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/old/x.yaml", "type: page\ntitle: Old X\n")
	env.write("sites/demo/old/y.yaml", "type: page\ntitle: Old Y\n")
	agent := mcpSession(t, env.handler("editorial"), asEditor, "")

	// a page other pages refer to is not deleted
	if _, text, failed := callTool(t, agent, "delete", map[string]any{"path": "/sites/demo/news/a.yaml"}); !failed ||
		!strings.Contains(text, "409") || !strings.Contains(text, "index.yaml") {
		t.Errorf("a page in use: %s", text)
	}

	// a move with a dry run changes nothing; the move rewrites the link to the page
	planned, text, failed := callTool(t, agent, "move", map[string]any{
		"from": "/sites/demo/news/a.yaml", "to": "/sites/demo/archive/a.yaml", "dry_run": true,
	})
	if failed || planned["done"] != false || !strings.Contains(asJSON(planned["rewrites"]), "index.yaml") ||
		!strings.Contains(env.read("sites/demo/index.yaml"), "ref:/news/a") {
		t.Fatalf("the plan: %v %s", planned, text)
	}
	if moved, text, failed := callTool(t, agent, "move", map[string]any{
		"from": "/sites/demo/news/a.yaml", "to": "/sites/demo/archive/a.yaml",
	}); failed || moved["done"] != true || !strings.Contains(env.read("sites/demo/index.yaml"), "ref:/archive/a") {
		t.Fatalf("moved: %v %s", moved, text)
	}
	if copied, text, failed := callTool(t, agent, "copy", map[string]any{
		"from": "/sites/demo/archive/a.yaml", "to": "/sites/demo/news/again.yaml", "new_title": "Article A again",
	}); failed || copied["done"] != true || !strings.Contains(env.read("sites/demo/news/again.yaml"), "title: Article A again") {
		t.Fatalf("copied: %v %s", copied, text)
	}

	// a page alone; then a folder, first with a dry run
	deleted, text, failed := callTool(t, agent, "delete", map[string]any{"path": "/sites/demo/news/again.yaml"})
	if failed || deleted["done"] != true || deleted["trash"] == nil || exists(env, "sites/demo/news/again.yaml") {
		t.Fatalf("deleted: %v %s", deleted, text)
	}
	plan, text, failed := callTool(t, agent, "delete", map[string]any{"path": "/sites/demo/old", "dry_run": true})
	if failed || plan["total_files"] != float64(2) || plan["done"] != false || !exists(env, "sites/demo/old/x.yaml") {
		t.Fatalf("the plan of a folder: %v %s", plan, text)
	}
	folder, text, failed := callTool(t, agent, "delete", map[string]any{"path": "/sites/demo/old"})
	if failed || folder["done"] != true || exists(env, "sites/demo/old/y.yaml") {
		t.Fatalf("the folder: %v %s", folder, text)
	}
	if _, text, failed := callTool(t, agent, "delete", map[string]any{"path": "/sites/demo"}); !failed ||
		!strings.Contains(text, "whole site") {
		t.Errorf("a whole site: %s", text)
	}

	trash, _, _ := callTool(t, agent, "list_trash", nil)
	if listed := asJSON(trash["deleted"]); !strings.Contains(listed, `"path":"/sites/demo/old"`) ||
		!strings.Contains(listed, `"kind":"folder"`) || !strings.Contains(listed, `"title":"Article A again"`) {
		t.Fatalf("the trash: %v", trash)
	}
	if back, text, failed := callTool(t, agent, "restore_deleted", map[string]any{"id": folder["trash"]}); failed ||
		!exists(env, "sites/demo/old/x.yaml") || !exists(env, "sites/demo/old/y.yaml") {
		t.Errorf("the folder is back: %v %s", back, text)
	}
}

// exists says whether the file of the working tree at rel is there.
func exists(e *env, rel string) bool {
	_, err := os.Stat(e.content + "/" + rel)
	return err == nil
}

// An original with translations asks the agent what becomes of them, as the UI asks the editor: they go with it, or one
// of them becomes the original.
func TestAnAgentSaysWhatBecomesOfTheTranslationsOfAnOriginalItDeletes(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [en, de]\n")
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\n")
	agent := mcpSession(t, env.handler("editorial"), asEditor, "")
	if _, text, failed := callTool(t, agent, "create_translation", map[string]any{
		"path": "/sites/demo/news/b.yaml", "language": "de",
	}); failed {
		t.Fatal(text)
	}
	if _, text, failed := callTool(t, agent, "delete", map[string]any{"path": "/sites/demo/news/b.yaml"}); !failed ||
		!strings.Contains(text, "keep") || !strings.Contains(text, "de") || !exists(env, "sites/demo/news/b.yaml") {
		t.Fatalf("it asks: %s", text)
	}
	kept, text, failed := callTool(t, agent, "delete", map[string]any{"path": "/sites/demo/news/b.yaml", "keep": "de"})
	if failed || kept["done"] != true || exists(env, "sites/demo/news/b.yaml") || !exists(env, "sites/demo/de/news/b.yaml") {
		t.Fatalf("the German version stays: %v %s", kept, text)
	}
}

// An agent uploads a file sent in base64, or fetched from an address, with its metadata; it replaces a file only where
// it says so, and fetches from the server's own network only where the configuration allows it.
func TestAnAgentUploadsAFileWithItsMetadata(t *testing.T) {
	env := newEnv(t)
	picture := tinyPNG()
	agent := mcpSession(t, env.handler("editorial"), asEditor, "")
	uploaded, text, failed := callTool(t, agent, "upload_file", map[string]any{
		"site": "demo", "path": "/media/dot.png", "content": base64.StdEncoding.EncodeToString(picture),
		"meta": map[string]any{"alt": "A grey square", "credit": "The test"},
	})
	if failed || uploaded["ref"] != "ref:/media/dot.png" || env.read("sites/demo/media/dot.png") != string(picture) {
		t.Fatalf("uploaded: %v %s", uploaded, text)
	}
	if w := do(env.handler("editorial"), "GET", "/_camus/api/sites/demo/meta/media/dot.png", asEditor); !strings.Contains(w.Body.String(), `"alt":"A grey square"`) {
		t.Errorf("its metadata: %d %s", w.Code, w.Body)
	}
	if _, text, failed := callTool(t, agent, "upload_file", map[string]any{
		"site": "demo", "path": "/media/dot.png", "content": base64.StdEncoding.EncodeToString(picture),
	}); !failed || !strings.Contains(text, "already") {
		t.Errorf("a file that is there: %s", text)
	}
	if _, text, failed := callTool(t, agent, "upload_file", map[string]any{
		"site": "demo", "path": "/media/dot.png", "content": base64.StdEncoding.EncodeToString(picture), "replace": true,
	}); failed {
		t.Errorf("replaced: %s", text)
	}
	if described, text, failed := callTool(t, agent, "set_file_meta", map[string]any{
		"site": "demo", "paths": []string{"/media/dot.png"}, "set": map[string]any{"alt": "A small grey square"},
	}); failed {
		t.Errorf("described: %v %s", described, text)
	}
	if w := do(env.handler("editorial"), "GET", "/_camus/api/sites/demo/meta/media/dot.png", asEditor); !strings.Contains(w.Body.String(), `"alt":"A small grey square"`) {
		t.Errorf("its new metadata: %d %s", w.Code, w.Body)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(picture)
	}))
	defer server.Close()
	if _, text, failed := callTool(t, agent, "upload_file", map[string]any{
		"site": "demo", "path": "/media/fetched.png", "url": server.URL + "/dot.png",
	}); !failed || !strings.Contains(text, "no address on the internet") {
		t.Errorf("an address of the server's own network: %s", text)
	}
	cfg, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	allowed := strings.Replace(string(cfg), "media: {max_upload_bytes: 4096}", "media: {max_upload_bytes: 4096, import_private_addresses: true}", 1)
	if err := os.WriteFile(env.cfgPath, []byte(allowed), 0o644); err != nil {
		t.Fatal(err)
	}
	agent = mcpSession(t, env.handler("editorial"), asEditor, "")
	if fetched, text, failed := callTool(t, agent, "upload_file", map[string]any{
		"site": "demo", "path": "/media/fetched.png", "url": server.URL + "/dot.png",
	}); failed || env.read("sites/demo/media/fetched.png") != string(picture) {
		t.Errorf("fetched: %v %s", fetched, text)
	}
}

// An agent puts a text file into the media as its text, an SVG it drew above all, which a model would spoil in base64;
// an SVG with a script is refused as every upload of one, and so is text that is no file of the kind its name says.
func TestAnAgentUploadsAnSVGItDrewAsText(t *testing.T) {
	env := newEnv(t)
	agent := mcpSession(t, env.handler("editorial"), asEditor, "")
	const drawing = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="12" cy="12" r="5"/></svg>`
	uploaded, text, failed := callTool(t, agent, "upload_file", map[string]any{
		"site": "demo", "path": "/media/sun.svg", "text": drawing, "meta": map[string]any{"alt": "A sun"},
	})
	if failed || uploaded["ref"] != "ref:/media/sun.svg" || env.read("sites/demo/media/sun.svg") != drawing {
		t.Fatalf("uploaded: %v %s", uploaded, text)
	}
	for name, refused := range map[string]struct {
		arguments map[string]any
		says      string
	}{
		"a script": {map[string]any{"path": "/media/active.svg",
			"text": `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`}, "scripts"},
		"no picture": {map[string]any{"path": "/media/dot.png", "text": "a dot"}, "does not match"},
		"twice": {map[string]any{"path": "/media/twice.svg", "text": drawing,
			"content": base64.StdEncoding.EncodeToString([]byte(drawing))}, "url, content or text"},
	} {
		refused.arguments["site"] = "demo"
		if _, text, failed := callTool(t, agent, "upload_file", refused.arguments); !failed ||
			!strings.Contains(text, refused.says) {
			t.Errorf("%s: %s", name, text)
		}
	}
	for _, kept := range []string{"sites/demo/media/active.svg", "sites/demo/media/dot.png", "sites/demo/media/twice.svg"} {
		if _, err := os.Stat(filepath.Join(env.content, kept)); err == nil {
			t.Errorf("%s was written", kept)
		}
	}
}

// An agent changes an SVG of a site: it reads its text, and writes it back in its place. Only text files are read, and
// a page only with read_page.
func TestAnAgentReadsAnSVGAndWritesItBackChanged(t *testing.T) {
	env := newEnv(t)
	const drawing = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="12" cy="12" r="5" fill="gold"/></svg>`
	env.write("sites/demo/media/sun.svg", drawing)
	env.write("sites/demo/media/dot.png", string(tinyPNG()))
	env.write("sites/demo/media/huge.txt", strings.Repeat("a line of text\n", 40000))
	agent := mcpSession(t, env.handler("editorial"), asEditor, "")
	read, text, failed := callTool(t, agent, "read_file", map[string]any{"site": "demo", "path": "/media/sun.svg"})
	if failed || read["text"] != drawing || read["ref"] != "ref:/media/sun.svg" {
		t.Fatalf("read: %v %s", read, text)
	}
	changed := strings.Replace(drawing, `fill="gold"`, `fill="orange"`, 1)
	if _, text, failed := callTool(t, agent, "upload_file", map[string]any{
		"site": "demo", "path": "/media/sun.svg", "text": changed, "replace": true,
	}); failed || env.read("sites/demo/media/sun.svg") != changed {
		t.Fatalf("written back: %s", text)
	}
	for name, refused := range map[string]struct{ path, says string }{
		"a picture in pixels": {"/media/dot.png", "no text file"},
		"a page":              {"/news/hello-camus.yaml", "read_page"},
		"too large":           {"/media/huge.txt", "too large"},
		"not there":           {"/media/moon.svg", "404"},
		"no path":             {" ", "empty"},
	} {
		if _, text, failed := callTool(t, agent, "read_file", map[string]any{"site": "demo", "path": refused.path}); !failed ||
			!strings.Contains(text, refused.says) {
			t.Errorf("%s: %s", name, text)
		}
	}
}

// An agent reads the history of a page, a state of it as a release holds it and as a save left it, and brings such a
// state back into its draft: the page stays as it is until the draft is saved.
func TestAnAgentBringsBackAnEarlierStateOfAPage(t *testing.T) {
	env := newEnv(t)
	env.keepSaves()
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	const page = "sites/demo/news/a.yaml"
	saved := saveAs(t, editorial, page, "type: article\ntitle: Article A\nfields:\n  teaser: Teaser saved\n", asAdmin)
	saveAs(t, editorial, page, "type: article\ntitle: Article A\nfields:\n  teaser: Teaser now\n", asAdmin)
	agent := mcpSession(t, editorial, asEditor, "")

	history, text, failed := callTool(t, agent, "page_history", map[string]any{"path": "/" + page})
	versions, _ := history["versions"].([]any)
	if failed || len(versions) != 1 || !strings.Contains(asJSON(history["saves"]), saved) || history["note"] == nil {
		t.Fatalf("the history: %v %s", history, text)
	}
	release, _ := versions[0].(map[string]any)["release"].(string)
	old, text, failed := callTool(t, agent, "read_page", map[string]any{"path": "/" + page, "release": release})
	if failed || old["shows"] != "release" || old["version"] != "" || !strings.Contains(old["yaml"].(string), "Teaser A") {
		t.Fatalf("as the release holds it: %v %s", old, text)
	}
	if state, _, failed := callTool(t, agent, "read_page", map[string]any{"path": "/" + page, "save": saved}); failed ||
		!strings.Contains(state["yaml"].(string), "Teaser saved") {
		t.Fatalf("as the save left it: %v", state)
	}

	restored, text, failed := callTool(t, agent, "restore_page", map[string]any{"path": "/" + page, "release": release})
	if failed || restored["draft"] != true || restored["from"] != "release "+release ||
		!strings.Contains(env.read(page), "Teaser now") {
		t.Fatalf("restored into the draft: %v %s", restored, text)
	}
	draft, _, _ := callTool(t, agent, "read_page", map[string]any{"path": "/" + page})
	if draft["shows"] != "draft" || !strings.Contains(draft["yaml"].(string), "Teaser A") {
		t.Errorf("the draft: %v", draft)
	}
	if _, text, failed := callTool(t, agent, "restore_page", map[string]any{"path": "/" + page, "release": release, "save": saved}); !failed ||
		!strings.Contains(text, "one state") {
		t.Errorf("two states at once: %s", text)
	}
}

// A save the agent bases on a version somebody saved over, or a page somebody deleted, is refused with who did it and
// when, and with what the agent does now: bring its changes into theirs, and ask its person.
func TestAConflictNamesWhoSavedAndTellsTheAgentToAskItsPerson(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const page = "sites/demo/news/a.yaml"
	agent := mcpSession(t, editorial, asEditor, "")
	read, _, _ := callTool(t, agent, "read_page", map[string]any{"path": "/" + page})
	saveAs(t, editorial, page, "type: article\ntitle: Article A\nfields:\n  teaser: Changed by root\n", asAdmin)
	_, text, failed := callTool(t, agent, "change_fields", map[string]any{
		"path": "/" + page, "version": read["version"], "set": []map[string]any{{"field": "teaser", "value": "Mine"}},
	})
	if !failed || !strings.Contains(text, "409") || !strings.Contains(text, "root saved the page at ") ||
		!strings.Contains(text, "ask your person") || !strings.Contains(text, "Changed by root") {
		t.Fatalf("changed meanwhile: %s", text)
	}

	read, _, _ = callTool(t, agent, "read_page", map[string]any{"path": "/" + page, "draft": false})
	env.write("sites/demo/index.yaml", "type: page\ntitle: Home\n") // which referred to it
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/news/a.yaml", asAdmin); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	_, text, failed = callTool(t, agent, "update_page", map[string]any{
		"path": "/" + page, "version": read["version"], "yaml": "type: article\ntitle: Mine\n", "draft": false,
	})
	if !failed || !strings.Contains(text, "root deleted the page at ") || !strings.Contains(text, "restore_deleted") {
		t.Fatalf("deleted meanwhile: %s", text)
	}
}

// An agent creates tasks, comments them and marks them done, and follows the requests for approval it submitted, which
// it withdraws, but never decides.
func TestAnAgentWorksOnTasksAndFollowsItsRequests(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	env.configure("approval: {required: true}\n")
	agent := mcpSession(t, env.handler("editorial"), asEditor, "")

	created, text, failed := callTool(t, agent, "create_task", map[string]any{
		"title": "Check the photos", "subject": "/sites/demo/news/a.yaml", "role": "publisher", "due": "2027-01-31",
	})
	id, _ := created["id"].(string)
	if failed || id == "" || created["subject"] != "/sites/demo/news/a.yaml" {
		t.Fatalf("created: %v %s", created, text)
	}
	// a comment on a passage of the page
	comment, text, failed := callTool(t, agent, "create_task", map[string]any{
		"title": "Shorter?", "subject": "/sites/demo/news/a.yaml", "field": "fields.teaser", "quote": "Teaser A",
	})
	if failed || asJSON(comment["anchor"]) != `{"field":"fields.teaser","quote":"Teaser A"}` ||
		asJSON(comment["anchor_info"]) != `{"field":"fields.teaser"}` {
		t.Fatalf("a comment: %v %s", comment, text)
	}
	if _, text, failed := callTool(t, agent, "create_task", map[string]any{
		"title": "Shorter?", "subject": "/sites/demo/news/a.yaml", "quote": "Teaser A",
	}); !failed || !strings.Contains(text, "give the field too") {
		t.Errorf("a passage without its field: %s", text)
	}
	listed, _, _ := callTool(t, agent, "list_tasks", nil)
	if !strings.Contains(asJSON(listed["tasks"]), id) || !strings.Contains(asJSON(listed["roles"]), "publisher") {
		t.Fatalf("the open tasks: %v", listed)
	}
	commented, text, failed := callTool(t, agent, "comment_task", map[string]any{"id": id, "text": "Two are missing."})
	if failed {
		t.Fatal(text)
	}
	entries, _ := commented["log"].([]any)
	last, _ := entries[len(entries)-1].(map[string]any)
	if _, text, failed := callTool(t, agent, "change_comment", map[string]any{
		"id": id, "comment": last["id"], "text": "Three are missing.",
	}); failed || !strings.Contains(text, "Three are missing.") {
		t.Errorf("the comment changed: %s", text)
	}
	if _, text, failed := callTool(t, agent, "change_comment", map[string]any{"id": id, "comment": last["id"]}); !failed ||
		!strings.Contains(text, "delete: true") {
		t.Errorf("a change without a text: %s", text)
	}
	movedTo, text, failed := callTool(t, agent, "change_task", map[string]any{
		"id": comment["id"], "field": "fields.title", "quote": "Article",
	})
	if failed || asJSON(movedTo["anchor"]) != `{"field":"fields.title","quote":"Article"}` {
		t.Errorf("the comment moved: %v %s", movedTo, text)
	}
	if _, text, failed := callTool(t, agent, "change_task", map[string]any{"id": id}); !failed || !strings.Contains(text, "what changes") {
		t.Errorf("a change of nothing: %s", text)
	}
	if _, text, failed := callTool(t, agent, "change_task", map[string]any{"id": id, "state": "done"}); failed {
		t.Fatal(text)
	}
	if open, _, _ := callTool(t, agent, "list_tasks", nil); strings.Contains(asJSON(open["tasks"]), id) {
		t.Errorf("a done task is not open: %v", open)
	}
	if done, _, _ := callTool(t, agent, "list_tasks", map[string]any{"state": "done"}); !strings.Contains(asJSON(done["tasks"]), "Three are missing.") {
		t.Errorf("the done task with its comment: %v", done)
	}
	if deleted, text, failed := callTool(t, agent, "change_comment", map[string]any{
		"id": id, "comment": last["id"], "delete": true,
	}); failed || strings.Contains(text, "Three are missing.") {
		t.Errorf("the comment deleted: %v %s", deleted, text)
	}

	if _, text, failed := callTool(t, agent, "create_page", map[string]any{
		"path": "/sites/demo/news/c.yaml", "yaml": "type: article\ntitle: Article C\n",
	}); failed {
		t.Fatal(text)
	}
	submitted, text, failed := callTool(t, agent, "publish", map[string]any{
		"message": "Article C", "paths": []string{"/sites/demo/news/c.yaml"},
	})
	if failed || submitted["done"] != "submitted" {
		t.Fatalf("submitted: %v %s", submitted, text)
	}
	requests, _, _ := callTool(t, agent, "list_requests", nil)
	open := asJSON(requests["open"])
	if !strings.Contains(open, `"id":"`+submitted["id"].(string)+`"`) || !strings.Contains(open, `"may_withdraw":true`) ||
		strings.Contains(open, `"waits_for_you":true`) || !strings.Contains(requests["note"].(string), "no tool approves") {
		t.Fatalf("the requests: %v", requests)
	}
	if withdrawn, text, failed := callTool(t, agent, "withdraw_request", map[string]any{"id": submitted["id"]}); failed ||
		withdrawn["state"] != "withdrawn" {
		t.Fatalf("withdrawn: %v %s", withdrawn, text)
	}
	if requests, _, _ := callTool(t, agent, "list_requests", map[string]any{"decided": true}); asJSON(requests["open"]) != "[]" ||
		!strings.Contains(asJSON(requests["decided"]), `"state":"withdrawn"`) {
		t.Errorf("nothing waits: %v", requests)
	}
}

// An agent reads the menu of a site as a tree and changes its entries by where they lead, into its draft or the menu
// itself; every entry keeps the order of its keys.
func TestAnAgentChangesTheMenuOfASite(t *testing.T) {
	env := newEnv(t)
	const menu = "type: navigation\ntitle: Navigation\nfields:\n  items:\n" +
		"    - label: Home\n      url: ref:/\n" +
		"    - label: News\n      url: ref:/news\n      children:\n        - label: Archive\n          url: ref:/news/archive\n" +
		"    - label: Contact\n      url: ref:/contact\n"
	env.write("sites/demo/_navigation.yaml", menu)
	agent := mcpSession(t, env.handler("editorial"), asEditor, "")

	read, text, failed := callTool(t, agent, "read_menu", map[string]any{"site": "demo"})
	if failed || read["path"] != "/sites/demo/_navigation.yaml" || read["shows"] != "page" ||
		!strings.Contains(text, `{"label":"News","url":"ref:/news","children":[{"label":"Archive","url":"ref:/news/archive"}]}`) {
		t.Fatalf("the menu: %v %s", read, text)
	}
	if _, text, failed := callTool(t, agent, "read_menu", map[string]any{"site": "demo", "language": "fr"}); !failed || !strings.Contains(text, "no language") {
		t.Errorf("a language the site does not have: %s", text)
	}

	// into the draft: the menu stays as it is
	if _, text, failed := callTool(t, agent, "change_menu", map[string]any{
		"site": "demo", "version": read["version"], "changes": []map[string]any{{"action": "rename", "url": "/news", "label": "Updates"}},
	}); failed || env.read("sites/demo/_navigation.yaml") != menu {
		t.Fatalf("into the draft: %s", text)
	}
	draft, _, _ := callTool(t, agent, "read_menu", map[string]any{"site": "demo"})
	if draft["shows"] != "draft" || !strings.Contains(asJSON(draft["entries"]), `"label":"Updates"`) {
		t.Fatalf("the draft: %v", draft)
	}
	if _, text, failed := callTool(t, agent, "discard_draft", map[string]any{"path": "/sites/demo/_navigation.yaml"}); failed {
		t.Fatal(text)
	}

	if _, text, failed := callTool(t, agent, "change_menu", map[string]any{
		"site": "demo", "version": read["version"], "changes": []map[string]any{{"action": "add", "url": "ref:/news", "label": "Again"}},
	}); !failed || !strings.Contains(text, "already") {
		t.Errorf("an entry twice: %s", text)
	}
	changed, text, failed := callTool(t, agent, "change_menu", map[string]any{
		"site": "demo", "version": read["version"], "draft": false, "changes": []map[string]any{
			{"action": "add", "url": "/team", "label": "Team", "before": "ref:/contact"},
			{"action": "move", "url": "ref:/news/archive", "before": "ref:/contact"},
			{"action": "rename", "url": "ref:/news", "label": "Updates"},
			{"action": "remove", "url": "ref:/contact"},
			{"action": "add", "url": "https://example.org/shop", "label": "Shop", "under": "ref:/team"},
		},
	})
	if failed {
		t.Fatalf("changed: %s", text)
	}
	saved := env.read("sites/demo/_navigation.yaml")
	order := []string{"label: Home", "url: ref:/\n", "label: Updates", "url: ref:/news\n", "label: Team", "url: ref:/team",
		"children:", "label: Shop", "url: https://example.org/shop", "label: Archive", "url: ref:/news/archive"}
	last := -1
	for _, want := range order {
		at := strings.Index(saved, want)
		if at <= last {
			t.Fatalf("%q is not in its place:\n%s\n%v", want, saved, changed)
		}
		last = at
	}
	if strings.Contains(saved, "Contact") || strings.Count(saved, "children:") != 1 {
		t.Errorf("the menu:\n%s", saved)
	}
}
