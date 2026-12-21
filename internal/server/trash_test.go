package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type trashAnswer struct {
	Trash    string `json:"trash"`
	TooLarge bool   `json:"too_large_for_trash"`
}

type trashEntry struct {
	ID, Path, Kind, Site, Title, User string
	Files                             []struct {
		Path string
		Size int64
	}
	FileCount  int  `json:"file_count"`
	DraftCount int  `json:"draft_count"`
	MayRestore bool `json:"may_restore"`
	MayRemove  bool `json:"may_remove"`
}

func trashOf(t *testing.T, editorial http.Handler, as func(*http.Request)) []trashEntry {
	t.Helper()
	var entries []trashEntry
	decodeJSON(t, do(editorial, "GET", "/_camus/api/trash", as), &entries)
	return entries
}

// A page that was never published is not lost when it is deleted: it waits in the trash, and comes back as it was.
// Where its place is taken meanwhile, it does not; whoever deleted it, or an administrator, lets it go for good.
func TestADeletedPageWaitsInTheTrashAndComesBack(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const page = "sites/demo/news/fresh.yaml"
	const text = "type: article\ntitle: Brand new\nfields:\n  teaser: Never published\n"
	env.write(page, text)

	w := do(editorial, "DELETE", "/_camus/api/resources/"+page, asEditor)
	var deleted trashAnswer
	decodeJSON(t, w, &deleted)
	if w.Code != http.StatusOK || deleted.Trash == "" || deleted.TooLarge || fileExists(env, page) {
		t.Fatalf("deleted into the trash: %d %s", w.Code, w.Body)
	}
	entries := trashOf(t, editorial, asEditor)
	if len(entries) != 1 || entries[0].ID != deleted.Trash || entries[0].Path != "/"+page || entries[0].Kind != "page" ||
		entries[0].Title != "Brand new" || entries[0].Site != "demo" || entries[0].User != editor ||
		entries[0].FileCount != 1 || !entries[0].MayRestore || !entries[0].MayRemove {
		t.Fatalf("the trash names it: %+v", entries)
	}
	if others := trashOf(t, editorial, asBen); len(others) != 1 || !others[0].MayRestore || others[0].MayRemove {
		t.Errorf("another editor brings it back, but does not remove it for good: %+v", others)
	}

	if w := do(editorial, "POST", "/_camus/api/trash/"+deleted.Trash+"/restore", asBen); w.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	if env.read(page) != text || len(trashOf(t, editorial, asEditor)) != 0 {
		t.Fatalf("back as it was, and out of the trash: %q", env.read(page))
	}

	// deleted again, and another page took its place meanwhile
	decodeJSON(t, do(editorial, "DELETE", "/_camus/api/resources/"+page, asEditor), &deleted)
	env.write(page, "type: article\ntitle: Another one\n")
	w = do(editorial, "POST", "/_camus/api/trash/"+deleted.Trash+"/restore", asEditor)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"taken":["/`+page+`"]`) ||
		!strings.Contains(env.read(page), "Another one") {
		t.Fatalf("its place is taken: %d %s", w.Code, w.Body)
	}

	if w := do(editorial, "DELETE", "/_camus/api/trash/"+deleted.Trash, asBen); w.Code != http.StatusForbidden {
		t.Errorf("not whoever deleted it: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/api/trash/"+deleted.Trash, asAdmin); w.Code != http.StatusNoContent {
		t.Fatalf("an administrator removes it for good: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/trash/"+deleted.Trash+"/restore", asEditor); w.Code != http.StatusNotFound {
		t.Errorf("gone for good: %d %s", w.Code, w.Body)
	}
}

// A folder comes back whole: its pages, its files and their metadata. A file that is deleted alone takes its metadata
// into the trash.
func TestADeletedFolderComesBackWithItsFilesAndTheirMetadata(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	files := map[string]string{
		"sites/demo/events/index.yaml":                  "type: page\ntitle: Events\n",
		"sites/demo/events/summer.yaml":                 "type: page\ntitle: Summer\nfields:\n  flyer: ref:/events/flyer.pdf\n",
		"sites/demo/events/flyer.pdf":                   "%PDF-1.4 flyer",
		"sites/demo/events/_meta/flyer.pdf.yaml":        "alt: The flyer\n",
		"sites/demo/events/photos/stage.jpg":            "not really a photo",
		"sites/demo/events/photos/_meta/stage.jpg.yaml": "alt: The stage\n",
	}
	for file, text := range files {
		env.write(file, text)
	}
	var plan struct {
		trashAnswer
		TotalFiles int `json:"total_files"`
	}
	decodeJSON(t, do(editorial, "POST", "/_camus/api/folders/delete", `{"path":"/sites/demo/events","dry_run":true}`, asEditor), &plan)
	if plan.TotalFiles != len(files) || plan.TooLarge || plan.Trash != "" {
		t.Fatalf("the dry run: the folder fits into the trash: %+v", plan)
	}
	w := do(editorial, "POST", "/_camus/api/folders/delete", `{"path":"/sites/demo/events"}`, asEditor)
	decodeJSON(t, w, &plan)
	if w.Code != http.StatusOK || plan.Trash == "" || fileExists(env, "sites/demo/events/summer.yaml") {
		t.Fatalf("deleted into the trash: %d %s", w.Code, w.Body)
	}
	if entries := trashOf(t, editorial, asEditor); len(entries) != 1 || entries[0].Kind != "folder" ||
		entries[0].Path != "/sites/demo/events" || entries[0].FileCount != len(files) {
		t.Fatalf("one deletion with all its files: %+v", entries)
	}
	if w := do(editorial, "POST", "/_camus/api/trash/"+plan.Trash+"/restore", asEditor); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"files":6`) {
		t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	for file, text := range files {
		if !fileExists(env, file) || env.read(file) != text {
			t.Errorf("%s comes back as it was", file)
		}
	}

	var deleted trashAnswer
	decodeJSON(t, do(editorial, "DELETE", "/_camus/api/resources/sites/demo/events/photos/stage.jpg", asEditor), &deleted)
	if fileExists(env, "sites/demo/events/photos/_meta/stage.jpg.yaml") {
		t.Fatal("a file takes its metadata along")
	}
	entries := trashOf(t, editorial, asEditor)
	if len(entries) != 1 || entries[0].Kind != "file" || entries[0].FileCount != 2 {
		t.Fatalf("the file with its metadata: %+v", entries)
	}
	if w := do(editorial, "POST", "/_camus/api/trash/"+deleted.Trash+"/restore", asEditor); w.Code != http.StatusOK ||
		env.read("sites/demo/events/photos/_meta/stage.jpg.yaml") != "alt: The stage\n" {
		t.Fatalf("the file comes back with its metadata: %d %s", w.Code, w.Body)
	}
}

// What is larger than the whole trash is deleted for good, and says so; the dry run of a folder says so beforehand.
// Without a trash, what is deleted is gone at once, and the UI hears that there is none.
func TestWhatDoesNotFitIntoTheTrashIsGoneAtOnce(t *testing.T) {
	env := newEnv(t)
	env.configure("editorial: {trash: {max_size: 20B}}\n")
	editorial := env.handler("editorial")
	env.write("sites/demo/big/index.yaml", "type: page\ntitle: A page longer than twenty bytes\n")
	var plan trashAnswer
	decodeJSON(t, do(editorial, "POST", "/_camus/api/folders/delete", `{"path":"/sites/demo/big","dry_run":true}`, asEditor), &plan)
	if !plan.TooLarge {
		t.Errorf("the dry run says it does not fit: %+v", plan)
	}
	var deleted trashAnswer
	decodeJSON(t, do(editorial, "DELETE", "/_camus/api/resources/sites/demo/big/index.yaml", asEditor), &deleted)
	if deleted.Trash != "" || !deleted.TooLarge || fileExists(env, "sites/demo/big/index.yaml") {
		t.Errorf("deleted for good: %+v", deleted)
	}
	if entries := trashOf(t, editorial, asEditor); len(entries) != 0 {
		t.Errorf("nothing in the trash: %+v", entries)
	}

	off := newEnv(t)
	off.configure("editorial: {trash: {enabled: false}}\n")
	editorial = off.handler("editorial")
	var me struct {
		TrashDays int `json:"trash_days"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asEditor), &me)
	if me.TrashDays != 0 {
		t.Errorf("no trash: %+v", me)
	}
	off.write("sites/demo/news/fresh.yaml", "type: article\ntitle: Fresh\n")
	w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/news/fresh.yaml", asEditor)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "{}" {
		t.Errorf("deleted, without a trash: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/trash", asEditor); w.Code != http.StatusNotFound {
		t.Errorf("no trash to list: %d", w.Code)
	}
}

// restoreTrash brings a deletion back as who, and returns the answer.
func restoreTrash(t *testing.T, editorial http.Handler, id string, as func(*http.Request)) (int, map[string]any) {
	t.Helper()
	w := do(editorial, "POST", "/_camus/api/trash/"+id+"/restore", as)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// The drafts of a deleted page go into the trash with it, whoever's they are, and come back with it, standing on it as
// before. The trash names how many there are, not what they say.
func TestADeletedPageTakesItsDraftsAlong(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const page = "/sites/demo/news/fresh.yaml"
	env.write(page[1:], "type: article\ntitle: Fresh\n")
	for _, d := range []struct {
		title string
		as    func(*http.Request)
	}{{"Anna's draft", asEditor}, {"Ben's draft", asBen}} {
		if code, res := putDraft(t, editorial, page, map[string]any{"yaml": "type: article\ntitle: " + d.title + "\n"}, d.as); code != 200 {
			t.Fatalf("%s: %d %v", d.title, code, res)
		}
	}
	var deleted trashAnswer
	decodeJSON(t, do(editorial, "DELETE", "/_camus/api/resources"+page, asEditor), &deleted)
	if deleted.Trash == "" || len(draftsOf(t, editorial, asEditor)) != 0 || len(draftsOf(t, editorial, asBen)) != 0 {
		t.Fatalf("the page and its drafts went: %+v", deleted)
	}
	if entries := trashOf(t, editorial, asBen); len(entries) != 1 || entries[0].DraftCount != 2 {
		t.Fatalf("the trash names its drafts: %+v", entries)
	}
	if body := do(editorial, "GET", "/_camus/api/trash", asBen).Body.String(); strings.Contains(body, "Anna's draft") {
		t.Errorf("but not what they say: %s", body)
	}

	if code, res := restoreTrash(t, editorial, deleted.Trash, asEditor); code != 200 || res["drafts"] != 2.0 {
		t.Fatalf("the page and both drafts come back: %d %v", code, res)
	}
	for user, want := range map[string]func(*http.Request){"Anna's draft": asEditor, "Ben's draft": asBen} {
		if drafts := draftsOf(t, editorial, want); len(drafts) != 1 || drafts[0].Path != page || drafts[0].Title != user ||
			drafts[0].Stale {
			t.Errorf("%s stands on the page brought back: %+v", user, drafts)
		}
	}
}

// A site an administrator deletes waits in the trash with its definition, its content and the drafts of its pages, for
// administrators alone; it comes back unless the site store does not take its definition as it is now.
func TestADeletedSiteComesBackFromTheTrash(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/shop.yaml", "title: Our shop\nhosts: [shop.test]\n")
	env.write("sites/shop/index.yaml", "type: page\ntitle: Shop\n")
	env.write("sites/shop/products/lamp.yaml", "type: page\ntitle: Lamp\n")
	editorial := env.handler("editorial")
	if code, res := putDraft(t, editorial, "/sites/shop/products/lamp.yaml", map[string]any{"yaml": "type: page\ntitle: Lamp, cheaper\n"}); code != 200 {
		t.Fatalf("draft: %d %v", code, res)
	}
	if w := do(editorial, "POST", "/_camus/api/site-store/shop/delete", `{"dry_run":true}`, asAdmin); !strings.Contains(w.Body.String(), `"too_large_for_trash":false`) {
		t.Fatalf("the dry run says it fits into the trash: %d %s", w.Code, w.Body)
	}
	var deleted trashAnswer
	decodeJSON(t, do(editorial, "POST", "/_camus/api/site-store/shop/delete", `{}`, asAdmin), &deleted)
	if deleted.Trash == "" || fileExists(env, "site-store/shop.yaml") || fileExists(env, "sites/shop/index.yaml") {
		t.Fatalf("deleted into the trash: %+v", deleted)
	}
	entries := trashOf(t, editorial, asAdmin)
	if len(entries) != 1 || entries[0].Kind != "site" || entries[0].Site != "shop" || entries[0].Title != "Our shop" ||
		entries[0].Path != "/sites/shop" || entries[0].FileCount != 3 || entries[0].DraftCount != 1 || !entries[0].MayRestore {
		t.Fatalf("the trash names the site: %+v", entries)
	}
	if others := trashOf(t, editorial, asEditor); len(others) != 0 {
		t.Errorf("only administrators see a deleted site: %+v", others)
	}
	if code, _ := restoreTrash(t, editorial, deleted.Trash, asEditor); code == 200 {
		t.Error("nor bring it back")
	}

	// Another site took its host meanwhile.
	env.write("site-store/other.yaml", "hosts: [shop.test]\n")
	env.write("sites/other/index.yaml", "type: page\ntitle: Other\n")
	if code, res := restoreTrash(t, editorial, deleted.Trash, asAdmin); code != 409 || res["conflict"] != "site" ||
		!strings.Contains(res["error"].(string), "shop.test") || fileExists(env, "sites/shop/index.yaml") {
		t.Fatalf("the host is taken: %d %v", code, res)
	}
	if err := os.Remove(filepath.Join(env.content, "site-store", "other.yaml")); err != nil {
		t.Fatal(err)
	}
	if code, res := restoreTrash(t, editorial, deleted.Trash, asAdmin); code != 200 || res["files"] != 3.0 || res["drafts"] != 1.0 {
		t.Fatalf("restore: %d %v", code, res)
	}
	if env.read("site-store/shop.yaml") != "title: Our shop\nhosts: [shop.test]\n" || !fileExists(env, "sites/shop/products/lamp.yaml") {
		t.Error("the definition and the content are back as they were")
	}
	if w := do(editorial, "GET", "/_camus/preview/shop/", asEditor); title(w) != "Shop" {
		t.Errorf("the site serves again at once: %d %q", w.Code, title(w))
	}
	if anna := draftsOf(t, editorial, asEditor); len(anna) != 1 || anna[0].Path != "/sites/shop/products/lamp.yaml" || anna[0].Stale {
		t.Errorf("the draft is back: %+v", anna)
	}
}

// Deleting an original and making one of its translations the original links the others to that one. Bringing the
// original back links them to it again, and the new original becomes its translation again, with what they said of the
// original (translation_base); a page that says something else by now stays as it is.
func TestARestoredOriginalIsTranslatedAgain(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en, fr]\n")
	const de, en, fr = "sites/demo/news/b.yaml", "sites/demo/en/news/b.yaml", "sites/demo/fr/news/b.yaml"
	env.write(de, "type: article\ntitle: B\nfields: {teaser: Text}\n")
	env.write(en, "type: article\ntitle: B\nmeta:\n  translation_of: ref:/news/b\n  translation_base: v1\n")
	env.write(fr, "type: article\ntitle: B\nmeta:\n  translation_of: ref:/news/b\n  translation_base: v2\n")
	editorial := env.handler("editorial")
	deleteKeepingFr := func() string {
		t.Helper()
		var plan struct{ Trash, Original string }
		decodeJSON(t, do(editorial, "POST", "/_camus/api/translations/delete", `{"path": "/`+de+`", "keep": "fr"}`, asEditor), &plan)
		if plan.Trash == "" || plan.Original != "/"+fr || strings.Contains(env.read(fr), "translation_of") ||
			!strings.Contains(env.read(en), "translation_of: ref:/fr/news/b") {
			t.Fatalf("fr is the original, en translates it: %+v\n%s", plan, env.read(en))
		}
		return plan.Trash
	}

	if code, res := restoreTrash(t, editorial, deleteKeepingFr(), asEditor); code != 200 || res["relinked"] != 2.0 ||
		len(res["not_relinked"].([]any)) != 0 {
		t.Fatalf("restore: %d %v", code, res)
	}
	for file, base := range map[string]string{en: "v1", fr: "v2"} {
		if text := env.read(file); !strings.Contains(text, "translation_of: ref:/news/b") ||
			!strings.Contains(text, "translation_base: "+base) {
			t.Errorf("%s translates the original again, from the same base:\n%s", file, text)
		}
	}

	// en was made a page of its own meanwhile: it stays one, fr translates the original again.
	id := deleteKeepingFr()
	env.write(en, "type: article\ntitle: B, on its own\n")
	code, res := restoreTrash(t, editorial, id, asEditor)
	if code != 200 || res["relinked"] != 1.0 || fmt.Sprint(res["not_relinked"]) != "[/"+en+"]" {
		t.Fatalf("restore: %d %v", code, res)
	}
	if env.read(en) != "type: article\ntitle: B, on its own\n" || !strings.Contains(env.read(fr), "translation_of: ref:/news/b") {
		t.Errorf("en stays as it is, fr is linked again:\n%s\n%s", env.read(en), env.read(fr))
	}
}
