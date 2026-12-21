package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// metaCall reads (body "") or writes the metadata of a file or folder of the demo site.
func metaCall(t *testing.T, handler http.Handler, rel string, body any) (int, map[string]any) {
	t.Helper()
	if body == nil {
		w := do(handler, "GET", "/_camus/api/sites/demo/meta"+rel, asEditor)
		return w.Code, jsonBody(t, w)
	}
	data, _ := json.Marshal(body)
	w := do(handler, "PUT", "/_camus/api/sites/demo/meta"+rel, string(data), asEditor)
	return w.Code, jsonBody(t, w)
}

func tagsOf(v any) []string {
	m, _ := v.(map[string]any)
	var out []string
	for _, x := range list(m["tags"]) {
		out = append(out, x.(string))
	}
	return out
}

// mediaByPath lists the media of the demo site with their metadata.
func mediaByPath(t *testing.T, h http.Handler) map[string]map[string]any {
	t.Helper()
	var items []map[string]any
	decodeJSON(t, do(h, "GET", "/_camus/api/sites/demo/media", asEditor), &items)
	out := map[string]map[string]any{}
	for _, item := range items {
		out[item["path"].(string)] = item
	}
	return out
}

// The metadata of a file or folder lie beside it in "_meta"; they are read and written as a whole, with a check of the
// version and of the schema, and the lists of media and folders carry them.
func TestTheMetadataOfFilesAndFolders(t *testing.T) {
	env := relocationSite(t)
	env.write("sites/demo/media/program.pdf", "%PDF-1.4\n")
	env.write("sites/demo/media/plan.pdf", "%PDF-1.4\n")
	env.write("sites/demo/news/c.yaml", "type: article\ntitle: C\nmeta:\n  tags: [festival, Concert]\n")
	editorial := env.handler("editorial")

	code, res := metaCall(t, editorial, "/news/img/pic.png", nil)
	if code != 200 || res["version"] != "" || res["folder"] != false || len(res["meta"].(map[string]any)) != 0 {
		t.Fatalf("no metadata yet: %d %v", code, res)
	}
	// written tidied: trimmed, without repeats that differ only in case, without empty values
	code, res = metaCall(t, editorial, "/news/img/pic.png", map[string]any{"meta": map[string]any{"tags": []any{" Festival ", "festival", "Café", ""}, "note": ""}, "version": ""})
	if code != 200 || !reflect.DeepEqual(tagsOf(res["meta"]), []string{"Festival", "Café"}) || res["version"] == "" {
		t.Fatalf("write: %d %v", code, res)
	}
	version := res["version"].(string)
	if got := env.read("sites/demo/news/img/_meta/pic.png.yaml"); got != "tags:\n- Festival\n- Café\n" {
		t.Errorf("the file beside the picture: %q", got)
	}
	// someone who read them before gets told, and gets what is there now
	if code, res = metaCall(t, editorial, "/news/img/pic.png", map[string]any{"meta": map[string]any{"tags": []any{"x"}}, "version": ""}); code != 409 || !reflect.DeepEqual(tagsOf(res["meta"]), []string{"Festival", "Café"}) {
		t.Errorf("a stale version: %d %v", code, res)
	}
	if code, res = metaCall(t, editorial, "/news/img/pic.png", map[string]any{"meta": map[string]any{"tags": "Festival"}, "version": version}); code != 422 || !strings.Contains(res["error"].(string), "Tags") {
		t.Errorf("tags that are no list: %d %v", code, res)
	}
	// the folder itself
	if code, res = metaCall(t, editorial, "/news/img", map[string]any{"meta": map[string]any{"tags": []any{"Photos"}}, "version": ""}); code != 200 || res["folder"] != true {
		t.Fatalf("the folder: %d %v", code, res)
	}
	if !strings.Contains(env.read("sites/demo/news/img/_meta/_folder.yaml"), "Photos") {
		t.Error("the folder's own metadata lie in its _meta")
	}
	for name, tc := range map[string]struct {
		path string
		code int
	}{
		"a page":       {"/news/a.yaml", 400},
		"hidden":       {"/_shared/x.yaml", 400},
		"the metadata": {"/news/img/_meta/pic.png.yaml", 400},
		"missing":      {"/media/missing.png", 404},
		"the root":     {"/", 400},
	} {
		if code, res := metaCall(t, editorial, tc.path, nil); code != tc.code {
			t.Errorf("%s: want %d, got %d %v", name, tc.code, code, res)
		}
	}

	// The lists carry them; the metadata are neither media nor pages nor folders.
	media := mediaByPath(t, editorial)
	if !reflect.DeepEqual(tagsOf(media["/news/img/pic.png"]["meta"]), []string{"Festival", "Café"}) || media["/media/program.pdf"]["meta"] != nil || len(media) != 3 {
		t.Errorf("media: %v", media)
	}
	folders := do(editorial, "GET", "/_camus/api/sites/demo/folders", asEditor).Body.String()
	if !strings.Contains(folders, `{"path":"/news/img","pages":0,"media":1,"meta":{"tags":["Photos"]}}`) || strings.Contains(folders, "_meta") {
		t.Errorf("folders: %s", folders)
	}
	if pages := do(editorial, "GET", "/_camus/api/sites/demo/pages", asEditor).Body.String(); strings.Contains(pages, "_meta") {
		t.Errorf("pages: %s", pages)
	}

	// Many at once: added, removed without regard to case; nothing is written while one of them cannot be changed.
	bulk := func(body string) (int, map[string]any) {
		w := do(editorial, "POST", "/_camus/api/sites/demo/tags", body, asEditor)
		return w.Code, jsonBody(t, w)
	}
	if code, res := bulk(`{"paths":["/media/program.pdf","/news/a.yaml"],"add":["Summer"]}`); code != 400 || fileExists(env, "sites/demo/media/_meta/program.pdf.yaml") {
		t.Errorf("with a page among them: %d %v", code, res)
	}
	code, res = bulk(`{"paths":["/news/img/pic.png","/media/program.pdf","/news/img","/media/program.pdf"],"add":["Summer"],"remove":["café"]}`)
	changed, _ := res["changed"].(map[string]any)
	if code != 200 || len(changed) != 3 || !reflect.DeepEqual(tagsOf(changed["/news/img/pic.png"]), []string{"Festival", "Summer"}) ||
		!reflect.DeepEqual(tagsOf(changed["/media/program.pdf"]), []string{"Summer"}) || !reflect.DeepEqual(tagsOf(changed["/news/img"]), []string{"Photos", "Summer"}) {
		t.Fatalf("bulk: %d %v", code, res)
	}
	if code, res = bulk(`{"paths":["/media/program.pdf"],"remove":["Summer"]}`); code != 200 || fileExists(env, "sites/demo/media/_meta/program.pdf.yaml") {
		t.Errorf("without tags the file goes: %d %v", code, res)
	}

	// The tags of the site: pages, files and folders together, one entry for spellings that differ only in case.
	if got := strings.TrimSpace(do(editorial, "GET", "/_camus/api/sites/demo/tags", asEditor).Body.String()); got != `[{"tag":"Concert","pages":1,"files":0,"folders":0},{"tag":"Festival","pages":1,"files":1,"folders":0},{"tag":"Photos","pages":0,"files":0,"folders":1},{"tag":"Summer","pages":0,"files":1,"folders":1}]` {
		t.Errorf("tags: %s", got)
	}

	// They are not written as a file of their own (see TestTheMetadataGoOnlyWithWhatTheyDescribe), and publishing checks
	// them like a page.
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/media/_meta/plan.pdf.yaml", "- a\n- b\n", asEditor); w.Code != 400 {
		t.Errorf("metadata written as a file: %d %s", w.Code, w.Body)
	}
	linksAreFine(t, env, editorial)
	env.write("sites/demo/media/_meta/plan.pdf.yaml", "tags: Festival\n")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asEditor); w.Code != 422 || !strings.Contains(w.Body.String(), "plan.pdf.yaml") {
		t.Errorf("publishing checks the metadata: %d %s", w.Code, w.Body)
	}
	env.write("sites/demo/media/_meta/plan.pdf.yaml", "tags: [Festival]\n")
	publish(t, editorial, "with metadata")

	// A file that is deleted takes its metadata along.
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/media/plan.pdf", asEditor); w.Code != 200 || fileExists(env, "sites/demo/media/_meta/plan.pdf.yaml") || !fileExists(env, "sites/demo/media/program.pdf") {
		t.Errorf("delete: %d %s", w.Code, w.Body)
	}
	if fileExists(env, "sites/demo/media/_meta") {
		t.Error("the empty _meta of a folder that holds something else is tidied away")
	}
}

// A file is published, moved, copied and restored together with its metadata.
func TestAFileAndItsMetadataGoTogether(t *testing.T) {
	env := relocationSite(t)
	env.write("sites/demo/news/img/_meta/pic.png.yaml", "tags: [Festival]\n")
	env.write("sites/demo/news/img/_meta/_folder.yaml", "tags: [Photos]\n")
	env.write("sites/demo/media/program.pdf", "%PDF-1.4\n")
	editorial := env.handler("editorial")
	publish(t, editorial, "start")

	// Publishing only the picture brings its changed metadata along.
	if code, res := metaCall(t, editorial, "/news/img/pic.png", map[string]any{"meta": map[string]any{"tags": []any{"Festival", "New"}}, "version": versionOf(t, editorial, "/news/img/pic.png")}); code != 200 {
		t.Fatalf("change: %d %v", code, res)
	}
	if changes := do(editorial, "GET", "/_camus/api/changes", asEditor).Body.String(); !strings.Contains(changes, `"path":"/sites/demo/news/img/_meta/pic.png.yaml","kind":"modified","type":"meta"`) {
		t.Fatalf("the change is the metadata's: %s", changes)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"paths":["/sites/demo/news/img/pic.png"]}`, asEditor); w.Code != 201 || !strings.Contains(w.Body.String(), "_meta/pic.png.yaml") {
		t.Fatalf("partial publish: %d %s", w.Code, w.Body)
	}
	if changes := do(editorial, "GET", "/_camus/api/changes", asEditor).Body.String(); strings.Contains(changes, "_meta") {
		t.Errorf("nothing left: %s", changes)
	}

	// Renamed, it keeps them under its new name; a copy gets a copy of them.
	if code, plan := moveFiles(t, editorial, `{"source":"/sites/demo/media/program.pdf","target":"/sites/demo/media/booklet.pdf"}`); code != 200 {
		t.Fatalf("rename without metadata: %d %v", code, plan)
	}
	if code, plan := moveFiles(t, editorial, `{"source":"/sites/demo/news/img/pic.png","target":"/sites/demo/news/img/picture.png"}`); code != 200 || plan["total_files"] != float64(1) {
		t.Fatalf("rename: %d %v", code, plan)
	}
	if fileExists(env, "sites/demo/news/img/_meta/pic.png.yaml") || !strings.Contains(env.read("sites/demo/news/img/_meta/picture.png.yaml"), "New") {
		t.Errorf("the metadata moved along")
	}
	if code, plan := copyFiles(t, editorial, `{"source":"/sites/demo/news/img/picture.png","target":"/sites/demo/media/picture.png"}`); code != 200 || !strings.Contains(env.read("sites/demo/media/_meta/picture.png.yaml"), "New") || !fileExists(env, "sites/demo/news/img/_meta/picture.png.yaml") {
		t.Errorf("copy: %d %v", code, plan)
	}
	// A folder carries its own and those of everything in it.
	if code, plan := moveFiles(t, editorial, `{"source":"/sites/demo/news/img","target":"/sites/demo/news/pictures"}`); code != 200 || plan["total_files"] != float64(1) {
		t.Fatalf("move the folder: %d %v", code, plan)
	}
	if !strings.Contains(env.read("sites/demo/news/pictures/_meta/_folder.yaml"), "Photos") || !fileExists(env, "sites/demo/news/pictures/_meta/picture.png.yaml") || fileExists(env, "sites/demo/news/img") {
		t.Error("the folder took its _meta along")
	}
	linksAreFine(t, env, editorial)

	// Restoring a deleted file from the live state brings its metadata back too.
	live := publish(t, editorial, "moved")
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/demo/media/picture.png", asEditor); w.Code != 200 || fileExists(env, "sites/demo/media/_meta/picture.png.yaml") {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "POST", "/_camus/api/releases/"+live+"/restore", `{"path":"/sites/demo/media/picture.png"}`, asEditor)
	if w.Code != 200 || !fileExists(env, "sites/demo/media/picture.png") || !strings.Contains(env.read("sites/demo/media/_meta/picture.png.yaml"), "New") {
		t.Errorf("restore: %d %s", w.Code, w.Body)
	}
}

func versionOf(t *testing.T, h http.Handler, rel string) string {
	t.Helper()
	code, res := metaCall(t, h, rel, nil)
	if code != 200 {
		t.Fatalf("read %s: %d %v", rel, code, res)
	}
	return res["version"].(string)
}

// The metadata are never served, neither live nor in the preview.
func TestTheMetadataAreNotServed(t *testing.T) {
	env := relocationSite(t)
	env.write("sites/demo/news/img/_meta/pic.png.yaml", "tags: [internal]\n")
	editorial := env.handler("editorial")
	publish(t, editorial, "start")
	for _, target := range []string{"/news/img/_meta/pic.png.yaml", "/news/img/_meta/pic.png", "/_camus/preview/demo/news/img/_meta/pic.png.yaml"} {
		if w := do(editorial, "GET", target, asEditor); w.Code == 200 || strings.Contains(w.Body.String(), "internal") {
			t.Errorf("%s: %d %s", target, w.Code, w.Body)
		}
	}
	if _, err := os.Stat(filepath.Join(env.content, "sites/demo/news/img/_meta/pic.png.yaml")); err != nil {
		t.Fatal(err)
	}
}
