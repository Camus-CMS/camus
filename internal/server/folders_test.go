package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func folderCall(t *testing.T, h http.Handler, route string, body map[string]any, opts ...any) (int, map[string]any) {
	t.Helper()
	data, _ := json.Marshal(body)
	args := append([]any{string(data), asEditor}, opts...)
	w := do(h, "POST", "/_camus/api/"+route, args...)
	return w.Code, jsonBody(t, w)
}

func isDir(path string) bool { info, err := os.Stat(path); return err == nil && info.IsDir() }

func TestCreateAFolder(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	editorial := env.handler("editorial")
	code, res := folderCall(t, editorial, "folders", map[string]any{"path": "/sites/blog/guides"})
	if code != 201 || res["folder"] != "/guides" || res["site"] != "blog" {
		t.Fatalf("create: %d %v", code, res)
	}
	if !isDir(filepath.Join(sites, "blog", "guides")) {
		t.Fatal("the folder exists on disk")
	}
	// it shows up in the content list as an empty folder, and publishing is unaffected by it (empty folders are not
	// content)
	list := do(editorial, "GET", "/_camus/api/resources/sites/blog/", asEditor).Body.String()
	if !strings.Contains(list, `"guides"`) {
		t.Errorf("the folder is listed: %s", list)
	}
	publish(t, editorial, "with an empty folder")
	// nested, with a missing parent
	if code, res = folderCall(t, editorial, "folders", map[string]any{"path": "/sites/blog/handbook/2026/oct"}); code != 201 || !isDir(filepath.Join(sites, "blog", "handbook", "2026", "oct")) {
		t.Errorf("a nested folder with missing parents: %d %v", code, res)
	}
	// into the folder a page can be put, and the folder then exists in a release
	if err := os.WriteFile(filepath.Join(sites, "blog", "guides", "start.yaml"), []byte("type: page\ntitle: Start\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	publish(t, editorial, "a page in it")
}

func TestCreateAFolderIsCareful(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	editorial := env.handler("editorial")
	for name, tc := range map[string]struct {
		path string
		code int
		want string
	}{
		"exists":           {"/sites/blog/posts", 409, "already exists"},
		"a file":           {"/sites/blog/about.yaml", 409, "already exists"},
		"site root":        {"/sites/blog", 400, "root folder"},
		"outside sites":    {"/themes/new", 400, "inside a site"},
		"dot":              {"/sites/blog/.hidden", 400, "not a valid folder name"},
		"space":            {"/sites/blog/my folder", 400, "not a valid folder name"},
		"umlaut":           {"/sites/blog/größe", 400, "not a valid folder name"},
		"empty":            {"", 400, ""},
		"nested bad name":  {"/sites/blog/good/bad!", 400, "not a valid folder name"},
		"root of the tree": {"/", 400, ""},
	} {
		code, res := folderCall(t, editorial, "folders", map[string]any{"path": tc.path})
		if code != tc.code || !strings.Contains(string(mustJSON(res)), tc.want) {
			t.Errorf("%s: want %d containing %q, got %d %v", name, tc.code, tc.want, code, res)
		}
	}
	if isDir(filepath.Join(sites, "blog", "good")) {
		t.Error("a refused request creates nothing, not even the valid parents")
	}
}

func TestDeleteAnEmptyFolder(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	editorial := env.handler("editorial")
	folderCall(t, editorial, "folders", map[string]any{"path": "/sites/blog/empty"})
	code, res := folderCall(t, editorial, "folders/delete", map[string]any{"path": "/sites/blog/empty", "dry_run": true})
	if code != 200 || res["total_files"] != float64(0) || res["done"] != false {
		t.Fatalf("dry run: %d %v", code, res)
	}
	if !isDir(filepath.Join(sites, "blog", "empty")) {
		t.Fatal("a dry run deletes nothing")
	}
	if code, res = folderCall(t, editorial, "folders/delete", map[string]any{"path": "/sites/blog/empty"}); code != 200 || res["done"] != true {
		t.Fatalf("delete: %d %v", code, res)
	}
	if isDir(filepath.Join(sites, "blog", "empty")) {
		t.Error("the folder is gone")
	}
}

func TestDeleteAFolderWithEverythingInIt(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	editorial := env.handler("editorial")
	write := func(name, content string) {
		full := filepath.Join(sites, "blog", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// pages in a folder that point at each other (that must not block), and a picture
	write("archive/index.yaml", "type: page\ntitle: Archive\n")
	write("archive/a.yaml", "type: page\ntitle: A\nfields:\n  body: x\n  next: ref:/archive/b\n")
	write("archive/b.yaml", "type: page\ntitle: B\nfields:\n  image: ref:/archive/picture.svg\n")
	write("archive/picture.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`)
	write("archive/2025/old.yaml", "type: page\ntitle: Old\n")
	publish(t, editorial, "with the archive")

	code, res := folderCall(t, editorial, "folders/delete", map[string]any{"path": "/sites/blog/archive", "dry_run": true})
	if code != 200 || res["total_files"] != float64(5) || res["pages"] != float64(4) || res["media"] != float64(1) {
		t.Fatalf("what would be deleted: %d %v", code, res)
	}
	files := res["files"].([]any)
	if len(files) != 5 || files[0] != "/sites/blog/archive/2025/old.yaml" || len(res["referrers"].([]any)) != 0 {
		t.Errorf("the files, and no outside referrers although the pages in the folder refer to each other: %v", res)
	}
	for _, f := range []string{"a.yaml", "b.yaml", "picture.svg"} {
		if _, err := os.Stat(filepath.Join(sites, "blog", "archive", f)); err != nil {
			t.Fatalf("a dry run deletes nothing: %v", err)
		}
	}

	code, res = folderCall(t, editorial, "folders/delete", map[string]any{"path": "/sites/blog/archive"})
	if code != 200 || res["done"] != true {
		t.Fatalf("delete: %d %v", code, res)
	}
	if isDir(filepath.Join(sites, "blog", "archive")) {
		t.Error("the folder is gone, with its subfolder")
	}
	// the site still publishes: nothing outside pointed into the folder
	publish(t, editorial, "without the archive")
	// A deletion is an ordinary change: after the publish above the folder is gone from the live site too, and it is in
	// the release before it.
	if w := do(env.handler("live"), "GET", "/archive/a", host("blog.localtest.me")); w.Code != 404 {
		eventually(t, "the live site no longer has the page", func() bool {
			return do(env.handler("live"), "GET", "/archive/a", host("blog.localtest.me")).Code == 404
		})
	}
}

func TestDeleteAFolderThatIsStillReferenced(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	editorial := env.handler("editorial")
	before := map[string]string{}
	for _, name := range []string{"posts/hello-camus.yaml", "posts/releases-like-in-git.yaml"} {
		data, err := os.ReadFile(filepath.Join(sites, "blog", filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		before[name] = string(data)
	}
	// the posts are referred to from outside the folder: the navigation, the home page, other posts of the same folder
	// (which must not count)
	code, res := folderCall(t, editorial, "folders/delete", map[string]any{"path": "/sites/blog/posts", "dry_run": true})
	if code != 200 {
		t.Fatalf("dry run: %d %v", code, res)
	}
	referrers := res["referrers"].([]any)
	if len(referrers) == 0 {
		t.Fatalf("the demo's other pages refer to posts: %v", res)
	}
	for _, r := range referrers {
		entry := r.(map[string]any)
		for _, from := range entry["from"].([]any) {
			if strings.HasPrefix(from.(string), "/sites/blog/posts/") {
				t.Errorf("a page inside the folder does not count as a referrer: %v", entry)
			}
		}
	}
	// the real thing is refused with the same answer, and nothing is deleted
	code, res = folderCall(t, editorial, "folders/delete", map[string]any{"path": "/sites/blog/posts"})
	if code != 409 || res["done"] == true || !strings.Contains(res["error"].(string), "still refer") {
		t.Fatalf("refused: %d %v", code, res)
	}
	for name, content := range before {
		data, err := os.ReadFile(filepath.Join(sites, "blog", filepath.FromSlash(name)))
		if err != nil || string(data) != content {
			t.Errorf("%s is untouched: %v", name, err)
		}
	}
}

// A list element names a folder as its source ("source: /posts"). That is no reference, so it does not block, but the
// editor hears about it.
func TestDeleteAFolderThatAListUsesAsItsSource(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	editorial := env.handler("editorial")
	folder := filepath.Join(sites, "blog", "series")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "one.yaml"), []byte("type: page\ntitle: One\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	page := "type: page\ntitle: List\nfields:\n  body: We write about /series, but only in a sentence\n  elements:\n    - {type: article-list, source: /series, limit: 3}\n"
	if err := os.WriteFile(filepath.Join(sites, "blog", "list.yaml"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	code, res := folderCall(t, editorial, "folders/delete", map[string]any{"path": "/sites/blog/series", "dry_run": true})
	uses := res["uses"].([]any)
	if code != 200 || len(uses) != 1 || uses[0] != "/sites/blog/list.yaml" {
		t.Fatalf("the list that uses the folder is named: %d %v", code, res)
	}
	if len(res["referrers"].([]any)) != 0 {
		t.Error("a path value is not a reference: it does not block")
	}
	if code, res = folderCall(t, editorial, "folders/delete", map[string]any{"path": "/sites/blog/series"}); code != 200 || res["done"] != true {
		t.Errorf("it can still be deleted: %d %v", code, res)
	}
}

func TestDeleteAFolderIsCareful(t *testing.T) {
	env, sites := shippedSites(t, "blog", "demo")
	editorial := env.handler("editorial")
	if err := os.MkdirAll(filepath.Join(sites, "blog", "repo", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sites, "blog", "repo", ".git", "HEAD"), []byte("ref"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		path string
		code int
		want string
	}{
		"site root":    {"/sites/blog", 400, "root folder"},
		"outside":      {"/themes/aurora", 400, "inside a site"},
		"missing":      {"/sites/blog/missing", 404, "not a folder"},
		"a file":       {"/sites/blog/about.yaml", 404, "not a folder"},
		"a git folder": {"/sites/blog/repo", 409, ".git"},
	} {
		code, res := folderCall(t, editorial, "folders/delete", map[string]any{"path": tc.path})
		if code != tc.code || !strings.Contains(string(mustJSON(res)), tc.want) {
			t.Errorf("%s: want %d containing %q, got %d %v", name, tc.code, tc.want, code, res)
		}
	}
	if !isDir(filepath.Join(sites, "blog", "repo", ".git")) || !isDir(filepath.Join(sites, "demo", "news")) {
		t.Error("nothing was deleted")
	}
}

// The permission checks need the configuration with a gateway (header mode): in the shipped development mode every
// request is the developer.
func TestFolderEndpointsNeedAnEditorAndASameOriginRequest(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/folder/a.yaml", "type: page\ntitle: A\n")
	editorial := env.handler("editorial")
	exists := func(rel string) bool { return isDir(filepath.Join(env.content, filepath.FromSlash(rel))) }
	for _, tc := range []struct{ route, body string }{
		{"folders", `{"path":"/sites/demo/new"}`},
		{"folders/delete", `{"path":"/sites/demo/folder"}`},
	} {
		if w := do(editorial, "POST", "/_camus/api/"+tc.route, tc.body); w.Code != 401 {
			t.Errorf("%s anonymous: %d", tc.route, w.Code)
		}
		if w := do(editorial, "POST", "/_camus/api/"+tc.route, tc.body, hdr("X-Auth-Request-User", "g"), hdr("X-Auth-Request-Groups", "auditor")); w.Code != 403 {
			t.Errorf("%s without the editor role: %d", tc.route, w.Code)
		}
		if w := do(editorial, "POST", "/_camus/api/"+tc.route, tc.body, asEditor, hdr("Sec-Fetch-Site", "cross-site")); w.Code != 403 {
			t.Errorf("%s CSRF: %d", tc.route, w.Code)
		}
		if w := do(env.handler("live"), "POST", "/_camus/api/"+tc.route, tc.body, asEditor); w.Code == 200 || w.Code == 201 {
			t.Errorf("%s: a live server has no editing API: %d", tc.route, w.Code)
		}
	}
	if exists("sites/demo/new") || !exists("sites/demo/folder") {
		t.Error("refused requests change nothing")
	}
}

// Moving a page tidies up the folders the move emptied, but an empty folder that an editor created beside it stays: it
// was made on purpose.
func TestMovingAPageKeepsEmptyFoldersBesideIt(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	editorial := env.handler("editorial")
	for _, folder := range []string{"/sites/blog/guides", "/sites/blog/posts/draft", "/sites/blog/posts/series/part-1"} {
		if code, res := folderCall(t, editorial, "folders", map[string]any{"path": folder}); code != 201 {
			t.Fatalf("create %s: %d %v", folder, code, res)
		}
	}
	// a page out of posts (which also holds the empty folders), and one in the site folder (beside guides)
	for _, move := range []string{
		`{"source":"/sites/blog/posts/hello-camus.yaml","target":"/sites/blog/hello-camus.yaml"}`,
		`{"source":"/sites/blog/about.yaml","target":"/sites/blog/about-us.yaml"}`,
	} {
		if code, plan := moveFiles(t, editorial, move); code != 200 || plan["done"] != true {
			t.Fatalf("move %s: %d %v", move, code, plan)
		}
	}
	for _, folder := range []string{"guides", "posts/draft", "posts/series/part-1"} {
		if !isDir(filepath.Join(sites, "blog", filepath.FromSlash(folder))) {
			t.Errorf("the empty folder %s stays", folder)
		}
	}
}

// Another spelling of a folder or a page finds nothing, also on a disk that ignores case (see resource.FS), so that a
// delete or a move under it cannot slip past the references, which point at "/posts/…".
func TestAnotherSpellingFindsNothing(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	editorial := env.handler("editorial")
	for _, folder := range []string{"/sites/blog/POSTS", "/sites/blog/Posts"} {
		for _, dryRun := range []bool{true, false} {
			body := map[string]any{"path": folder, "dry_run": dryRun}
			if code, res := folderCall(t, editorial, "folders/delete", body); code != 404 {
				t.Errorf("delete %s (dry run %v): %d %v", folder, dryRun, code, res)
			}
		}
	}
	if w := do(editorial, "DELETE", "/_camus/api/resources/sites/blog/POSTS/hello-camus.yaml", asEditor); w.Code != 404 {
		t.Errorf("a page under another spelling: %d %s", w.Code, w.Body)
	}
	move := `{"source":"/sites/blog/POSTS/hello-camus.yaml","target":"/sites/blog/ARCHIVE/hello-camus.yaml"}`
	if code, plan := moveFiles(t, editorial, move); code != 404 {
		t.Errorf("move: %d %v", code, plan)
	}
	if !isDir(filepath.Join(sites, "blog", "posts")) || isDir(filepath.Join(sites, "blog", "ARCHIVE")) {
		t.Error("something was deleted or moved")
	}
	linksAreFine(t, env, editorial)
}

// Empty folders inside a folder go along when it is moved or copied, and an empty folder can be renamed: they were made
// on purpose.
func TestMovingAFolderTakesItsEmptyFoldersAlong(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	editorial := env.handler("editorial")
	at := func(rel string) string { return filepath.Join(sites, "blog", filepath.FromSlash(rel)) }
	for _, folder := range []string{"/sites/blog/guides/2026/oct", "/sites/blog/guides/draft", "/sites/blog/empty"} {
		if code, res := folderCall(t, editorial, "folders", map[string]any{"path": folder}); code != 201 {
			t.Fatalf("create %s: %d %v", folder, code, res)
		}
	}
	// a folder that holds nothing but empty folders: the dry run names them, the move recreates them and removes the
	// old ones
	code, plan := moveFiles(t, editorial, `{"source":"/sites/blog/guides","target":"/sites/blog/handbook","dry_run":true}`)
	folders := list(plan["empty_folders"])
	if code != 200 || len(folders) != 2 || folders[0] != "/sites/blog/handbook/2026/oct" || folders[1] != "/sites/blog/handbook/draft" {
		t.Fatalf("dry run: %d %v", code, plan)
	}
	if code, plan = moveFiles(t, editorial, `{"source":"/sites/blog/guides","target":"/sites/blog/handbook"}`); code != 200 || plan["done"] != true {
		t.Fatalf("move: %d %v", code, plan)
	}
	if !isDir(at("handbook/2026/oct")) || !isDir(at("handbook/draft")) || isDir(at("guides")) {
		t.Error("the empty folders moved along, the old folder is gone")
	}
	// an empty folder is renamed
	if code, plan = moveFiles(t, editorial, `{"source":"/sites/blog/empty","target":"/sites/blog/still-empty"}`); code != 200 || plan["done"] != true {
		t.Fatalf("rename an empty folder: %d %v", code, plan)
	}
	if !isDir(at("still-empty")) || isDir(at("empty")) {
		t.Error("the empty folder has its new name")
	}
	// a copy brings the empty folders along too, and leaves the original as it was
	if code, res := folderCall(t, editorial, "folders", map[string]any{"path": "/sites/blog/posts/series"}); code != 201 {
		t.Fatalf("create: %d %v", code, res)
	}
	if code, plan = copyFiles(t, editorial, `{"source":"/sites/blog/posts","target":"/sites/blog/posts-copy"}`); code != 200 || plan["done"] != true {
		t.Fatalf("copy: %d %v", code, plan)
	}
	if !isDir(at("posts-copy/series")) || !isDir(at("posts/series")) {
		t.Error("the copy has the empty folder, and the original keeps it")
	}
	// a file where an empty folder would go is a conflict
	if code, res := folderCall(t, editorial, "folders", map[string]any{"path": "/sites/blog/storage/file"}); code != 201 {
		t.Fatalf("create: %d %v", code, res)
	}
	if err := os.MkdirAll(at("target"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at("target/file"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, plan = moveFiles(t, editorial, `{"source":"/sites/blog/storage","target":"/sites/blog/target"}`); code != 409 || len(list(plan["conflicts"])) == 0 {
		t.Errorf("a file in the way of an empty folder is a conflict: %d %v", code, plan)
	}
}
