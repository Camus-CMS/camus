package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// deletionAnswer is what POST /files/delete answers.
type deletionAnswer struct {
	Paths      []string
	Done       bool
	TotalFiles int `json:"total_files"`
	Pages      int
	Media      int
	Referrers  []struct {
		Path string
		From []string
	}
	Deleted []struct {
		Path  string
		Trash string
	}
	Error string
}

// notesOf writes a folder of pages that refer to each other, a sketch with its metadata, a subfolder and a page that
// refers to none of them.
func notesOf(t *testing.T) (*env, http.Handler, map[string]string) {
	t.Helper()
	env := newEnv(t)
	files := map[string]string{
		"sites/demo/notes/a.yaml":                "type: page\ntitle: A\nfields:\n  next: ref:/notes/b\n",
		"sites/demo/notes/b.yaml":                "type: page\ntitle: B\nfields:\n  image: ref:/notes/sketch.svg\n",
		"sites/demo/notes/sketch.svg":            `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"/>`,
		"sites/demo/notes/_meta/sketch.svg.yaml": "alt: A sketch\n",
		"sites/demo/notes/old/c.yaml":            "type: page\ntitle: C\nfields:\n  back: ref:/notes/a\n",
		"sites/demo/notes/keep.yaml":             "type: page\ntitle: Keep\n",
	}
	for file, text := range files {
		env.write(file, text)
	}
	return env, env.handler("editorial"), files
}

// What an editor chose in a list goes at once: the references among it do not hold it up, a path inside a folder
// chosen as well counts once, and every path goes into the trash as a deletion of its own, which comes back alone.
func TestDeleteWhatWasChosenAtOnce(t *testing.T) {
	env, editorial, files := notesOf(t)
	chosen := `"paths":["/sites/demo/notes/b.yaml","/sites/demo/notes/a.yaml","/sites/demo/notes/sketch.svg",` +
		`"/sites/demo/notes/old/c.yaml","/sites/demo/notes/old"]`
	var plan deletionAnswer
	w := do(editorial, "POST", "/_camus/api/files/delete", `{`+chosen+`,"dry_run":true}`, asEditor)
	decodeJSON(t, w, &plan)
	if w.Code != http.StatusOK || plan.Done || plan.TotalFiles != 5 || plan.Pages != 3 || plan.Media != 1 ||
		len(plan.Referrers) != 0 {
		t.Fatalf("the dry run: five files, the references among them do not count: %d %s", w.Code, w.Body)
	}
	if strings.Join(plan.Paths, " ") !=
		"/sites/demo/notes/a.yaml /sites/demo/notes/b.yaml /sites/demo/notes/old /sites/demo/notes/sketch.svg" {
		t.Errorf("the paths, c.yaml with its folder: %v", plan.Paths)
	}
	if !fileExists(env, "sites/demo/notes/a.yaml") {
		t.Fatal("a dry run deletes nothing")
	}

	w = do(editorial, "POST", "/_camus/api/files/delete", `{`+chosen+`}`, asEditor)
	decodeJSON(t, w, &plan)
	if w.Code != http.StatusOK || !plan.Done || len(plan.Deleted) != 4 {
		t.Fatalf("deleted: %d %s", w.Code, w.Body)
	}
	for file := range files {
		if gone := !fileExists(env, file); gone == (file == "sites/demo/notes/keep.yaml") {
			t.Errorf("%s: gone %v", file, gone)
		}
	}
	kinds := map[string]string{}
	for _, entry := range trashOf(t, editorial, asEditor) {
		kinds[entry.Path] = entry.Kind
		if entry.Path == "/sites/demo/notes/sketch.svg" && entry.FileCount != 2 {
			t.Errorf("the sketch went with its metadata: %+v", entry)
		}
	}
	if len(kinds) != 4 || kinds["/sites/demo/notes/a.yaml"] != "page" || kinds["/sites/demo/notes/old"] != "folder" ||
		kinds["/sites/demo/notes/sketch.svg"] != "file" {
		t.Fatalf("a deletion of its own for every path: %v", kinds)
	}

	var page string
	for _, part := range plan.Deleted {
		if part.Path == "/sites/demo/notes/b.yaml" {
			page = part.Trash
		}
	}
	if w := do(editorial, "POST", "/_camus/api/trash/"+page+"/restore", asEditor); w.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", w.Code, w.Body)
	}
	if !fileExists(env, "sites/demo/notes/b.yaml") || fileExists(env, "sites/demo/notes/a.yaml") {
		t.Error("a page comes back alone")
	}
}

// A page that stays and refers to one that would go keeps all of it, as it keeps a single page.
func TestWhatIsChosenStaysWhileOtherPagesReferToIt(t *testing.T) {
	env, editorial, _ := notesOf(t)
	chosen := `"paths":["/sites/demo/notes/b.yaml","/sites/demo/notes/keep.yaml"]`
	var plan deletionAnswer
	decodeJSON(t, do(editorial, "POST", "/_camus/api/files/delete", `{`+chosen+`,"dry_run":true}`, asEditor), &plan)
	if len(plan.Referrers) != 1 || plan.Referrers[0].Path != "/sites/demo/notes/b.yaml" ||
		strings.Join(plan.Referrers[0].From, " ") != "/sites/demo/notes/a.yaml" {
		t.Fatalf("a refers to b: %+v", plan)
	}
	w := do(editorial, "POST", "/_camus/api/files/delete", `{`+chosen+`}`, asEditor)
	decodeJSON(t, w, &plan)
	if w.Code != http.StatusConflict || plan.Done || !strings.Contains(plan.Error, "still refer") {
		t.Fatalf("refused: %d %s", w.Code, w.Body)
	}
	if !fileExists(env, "sites/demo/notes/b.yaml") || !fileExists(env, "sites/demo/notes/keep.yaml") {
		t.Error("nothing went")
	}
	if entries := trashOf(t, editorial, asEditor); len(entries) != 0 {
		t.Errorf("nothing in the trash: %+v", entries)
	}
}

// What cannot go refuses the whole request, and nothing of it goes.
func TestDeletingSeveralRefusesWhatCannotGo(t *testing.T) {
	env, editorial, _ := notesOf(t)
	for name, tc := range map[string]struct {
		paths string
		code  int
		want  string
	}{
		"none":          {`[]`, 400, "paths"},
		"site root":     {`["/sites/demo/notes/keep.yaml","/sites/demo"]`, 400, "root folder"},
		"outside sites": {`["/sites/demo/notes/keep.yaml","/themes/new"]`, 400, "inside a site"},
		"metadata":      {`["/sites/demo/notes/keep.yaml","/sites/demo/notes/_meta/sketch.svg.yaml"]`, 400, "metadata"},
		"missing":       {`["/sites/demo/notes/keep.yaml","/sites/demo/notes/none.yaml"]`, 404, ""},
		"invalid":       {`["/sites/demo/notes/keep.yaml","/sites/demo/../secret"]`, 400, ""},
	} {
		w := do(editorial, "POST", "/_camus/api/files/delete", `{"paths":`+tc.paths+`}`, asEditor)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
			t.Errorf("%s: want %d with %q, got %d %s", name, tc.code, tc.want, w.Code, w.Body)
		}
	}
	if !fileExists(env, "sites/demo/notes/keep.yaml") {
		t.Error("nothing went")
	}
	if w := do(editorial, "POST", "/_camus/api/files/delete", `{"paths":["/sites/demo/notes/keep.yaml"]}`, as("nora", "")); w.Code != http.StatusForbidden {
		t.Errorf("somebody without a role deletes nothing: %d %s", w.Code, w.Body)
	}
}
