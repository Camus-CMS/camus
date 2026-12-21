package server_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/objectstore/aztest"
	"github.com/camus-cms/camus/internal/objectstore/gcstest"
	"github.com/camus-cms/camus/internal/objectstore/s3test"
	"github.com/camus-cms/camus/internal/server"
)

// editorialBucket is where the test puts the storages of the editorial server, with the configuration of its service:
// a fake service of the kind (s3, azure, gcs), or a real one below a prefix of its own that is removed afterwards: for
// s3 with CAMUS_TEST_S3=s3://bucket/prefix and CAMUS_TEST_S3_ENDPOINT (credentials and region from the environment),
// for gcs with CAMUS_TEST_GCS=gs://bucket/prefix (the credentials of Google, or STORAGE_EMULATOR_HOST). keys lists the
// keys of the fake service (nil for a real one).
func editorialBucket(t *testing.T, kind string) (location, cfg string, keys func() []string) {
	service, err := objectstore.ParseLocation(os.Getenv("CAMUS_TEST_S3"))
	endpoint := os.Getenv("CAMUS_TEST_S3_ENDPOINT")
	google, googleErr := objectstore.ParseLocation(os.Getenv("CAMUS_TEST_GCS"))
	switch {
	case kind == "gcs" && googleErr == nil && google.Service == objectstore.ServiceGCS:
		client, err := objectstore.NewGCSClient(t.Context(), objectstore.GCSOptions{})
		if err != nil {
			t.Fatal(err)
		}
		prefix := strings.TrimPrefix(google.Prefix+"/", "/") + fmt.Sprintf("editorial-%d", time.Now().UnixNano())
		t.Cleanup(func() {
			if err := client.Bucket(google.Bucket, prefix).DeleteAll(context.Background(), ""); err != nil {
				t.Errorf("cleaning up %s: %v", prefix, err)
			}
		})
		return "gs://" + google.Bucket + "/" + prefix, "gcs: {}", nil
	case kind == "gcs": // reached as an emulator
		server := gcstest.New(t)
		server.Anonymous = true
		t.Setenv("STORAGE_EMULATOR_HOST", server.Listener.Addr().String())
		return "gs://camus/editorial", "gcs: {}", func() []string { return server.Names("camus") }
	case kind == "azure":
		server := aztest.New(t)
		t.Setenv("AZURE_STORAGE_KEY", aztest.Key)
		return "azblob://camus/editorial", fmt.Sprintf("azure: {account: %s, endpoint: %q}", aztest.Account,
			server.URL+"/"+aztest.Account), func() []string { return server.Names("camus") }
	case err == nil && service.Service == objectstore.ServiceS3 && endpoint != "":
		client, err := objectstore.NewS3Client(t.Context(), objectstore.S3Options{
			Region: os.Getenv("AWS_REGION"), Endpoint: endpoint, PathStyle: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		prefix := strings.TrimPrefix(service.Prefix+"/", "/") + fmt.Sprintf("editorial-%d", time.Now().UnixNano())
		t.Cleanup(func() {
			if err := client.Bucket(service.Bucket, prefix).DeleteAll(context.Background(), ""); err != nil {
				t.Errorf("cleaning up %s: %v", prefix, err)
			}
		})
		return "s3://" + service.Bucket + "/" + prefix, fmt.Sprintf("s3: {endpoint: %q, path_style: true}", endpoint),
			nil
	}
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_REGION", "us-east-1")
	server := s3test.New(t)
	return "s3://camus/editorial", fmt.Sprintf("s3: {endpoint: %q, path_style: true}", server.URL),
		func() []string { return server.Keys("camus") }
}

// The storages of the editorial server (drafts, user settings, journal, tasks, workspaces) lie in a bucket of S3, a
// container of Azure or a bucket of Google, so that it needs no volume beside the working tree: what is written there
// is found again after a restart.
func TestTheStoragesOfTheEditorialServerLieInABucket(t *testing.T) {
	for _, kind := range []string{"s3", "azure", "gcs"} {
		t.Run(kind, func(t *testing.T) { storagesInABucket(t, kind) })
	}
}

func storagesInABucket(t *testing.T, kind string) {
	location, service, keysOf := editorialBucket(t, kind)
	env := newEnv(t)
	env.write("sites/demo/start.yaml", startPage)
	cfg, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(cfg), "\n") {
		key, _, _ := strings.Cut(line, ":")
		switch key {
		case "drafts", "user_settings", "journal", "tasks", "workspaces":
			line = key + ": {dir: " + location + "/" + key + "}"
		}
		lines = append(lines, line)
	}
	lines = append(lines, service)
	if err := os.WriteFile(env.cfgPath, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/news/a").Code == 200 })

	// a workspace, worked in, with a change
	w := do(editorial, "POST", "/_camus/api/workspaces", `{"name": "news", "title": "News", "site": "demo",
		"paths": ["/news"], "roles": ["newsroom"]}`, asPetra)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asNina); w.Code != 200 {
		t.Fatalf("enter: %d %s", w.Code, w.Body)
	}
	savePage(t, editorial, "a", "Article A (from the bucket)", asNina)
	// a change of the working tree, in its journal; a task; a draft
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 2\n",
		asEditor); w.Code != 204 {
		t.Fatalf("save in the working tree: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/tasks", `{"title":"Read the blog","subject":"/sites/blog/index.yaml"}`,
		asEditor); w.Code != 201 {
		t.Fatalf("task: %d %s", w.Code, w.Body)
	}
	before := editInfoOf(t, do(editorial, "GET", "/start", asEditor).Body.String())
	code, res := elementsCall(t, editorial, start(map[string]any{
		"op": "insert", "index": 0, "draft": true,
		"version": before.Version, "element": map[string]any{"type": "text", "body": "from the draft"},
	}))
	if code != 200 || res["draft"] != true {
		t.Fatalf("draft: %d %v", code, res)
	}
	var keys []string
	if keysOf != nil {
		keys = keysOf()
	}
	for _, prefix := range []string{
		"editorial/workspaces/news/workspace.yaml", "editorial/workspaces/news/index.json",
		"editorial/workspaces/news/objects/", "editorial/workspaces/news/journal/", "editorial/journal/",
		"editorial/tasks/", "editorial/drafts/", "editorial/user_settings/",
	} {
		if keysOf != nil && !slices.ContainsFunc(keys, func(k string) bool { return strings.HasPrefix(k, prefix) }) {
			t.Errorf("nothing at %s: %q", prefix, keys)
		}
	}
	if _, err := os.Stat(env.content + "/drafts"); err == nil {
		t.Error("a draft in the directory")
	}

	// another server finds it all, and publishes from the workspace
	again := env.handler("editorial")
	var spaces struct {
		Current string `json:"current"`
	}
	decodeJSON(t, do(again, "GET", "/_camus/api/workspaces", asNina), &spaces)
	if spaces.Current != "news" {
		t.Errorf("the workspace nina works in: %+v", spaces)
	}
	if w := do(again, "GET", "/_camus/api/tasks", asEditor); !strings.Contains(w.Body.String(), "Read the blog") {
		t.Errorf("the task: %d %s", w.Code, w.Body)
	}
	if w := do(again, "PUT", "/_camus/api/workspace", `{"name": "news"}`, asPetra); w.Code != 200 {
		t.Fatalf("petra enters: %d %s", w.Code, w.Body)
	}
	if w := do(again, "POST", "/_camus/api/publish", `{"sites": ["demo"]}`, asPetra); w.Code != 201 {
		t.Fatalf("publish from the workspace: %d %s", w.Code, w.Body)
	}
	eventually(t, "the change of the workspace live", func() bool {
		return strings.Contains(do(live, "GET", "/news/a").Body.String(), "Article A (from the bucket)")
	})
}

// The accounts of the built-in login lie in a bucket too (authz.local.dir s3://…), with the list of the sessions and
// the key: the first administrator, a sign-in and its session are there, and a server started anew finds them, so the
// editorial server needs no volume for them.
func TestTheAccountsOfTheBuiltInLoginLieInABucket(t *testing.T) {
	for _, kind := range []string{"s3", "azure", "gcs"} {
		t.Run(kind, func(t *testing.T) {
			location, service, keysOf := editorialBucket(t, kind)
			env := localEnv(t, "local: {dir: "+location+"/auth}")
			cfg, err := os.ReadFile(env.cfgPath)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(env.cfgPath, append(cfg, []byte("\n"+service+"\n")...), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CAMUS_ADMIN_USER", "rosa")
			t.Setenv("CAMUS_ADMIN_PASSWORD", "a good password")
			session, _ := loginAs(t, env.handler("editorial"), "rosa", "a good password")
			if w := do(env.handler("editorial"), "GET", "/_camus/api/me", withSession(session)); w.Code != 200 ||
				!strings.Contains(w.Body.String(), `"rosa"`) {
				t.Errorf("the session at a server started anew: %d %s", w.Code, w.Body)
			}
			if keysOf != nil {
				keys := keysOf()
				for _, key := range []string{"editorial/auth/users.json", "editorial/auth/sessions.json", "editorial/auth/secret.key"} {
					if !slices.Contains(keys, key) {
						t.Errorf("%s is not in the bucket: %v", key, keys)
					}
				}
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(env.cfgPath), "auth")); err == nil {
				t.Error("a directory of the accounts beside the bucket")
			}
		})
	}
}

// The working tree lies in a bucket (mounts with dir s3://…, azblob://…, gs://…) beside mounts in directories: the
// editorial server reads and writes it there, publishes from it, and another server finds what it wrote. A file changed
// beside the server is not overwritten unseen: the first save over it fails with 409, the next one knows it.
func TestTheWorkingTreeLiesInABucket(t *testing.T) {
	for _, kind := range []string{"s3", "azure", "gcs"} {
		t.Run(kind, func(t *testing.T) { workingTreeInABucket(t, kind) })
	}
}

func workingTreeInABucket(t *testing.T, kind string) {
	ctx := t.Context()
	location, service, keysOf := editorialBucket(t, kind)
	env := newEnv(t)
	env.write("sites/demo/img/photo.png", "not quite a picture")
	cfg, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(cfg), "\n") {
		for _, mount := range []string{"/sites", "/site-store"} {
			if strings.HasPrefix(line, "  - {path: "+mount+",") {
				line = "  - {path: " + mount + ", dir: " + location + mount + "}"
			}
		}
		lines = append(lines, line)
	}
	lines = append(lines, service)
	if err := os.WriteFile(env.cfgPath, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	// the content goes up through a working tree of its own, as a command would write it
	loaded, err := config.Load(env.cfgPath, "editorial")
	if err != nil {
		t.Fatal(err)
	}
	upload, err := server.WorkingTree(ctx, loaded)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"sites", "site-store"} {
		err := filepath.WalkDir(filepath.Join(env.content, dir), func(name string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			data, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(env.content, name)
			return upload.Put(ctx, "/"+filepath.ToSlash(rel), data)
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(env.content, dir)); err != nil {
			t.Fatal(err)
		}
	}

	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/news/a").Code == 200 })
	if w := do(live, "GET", "/img/photo.png"); w.Code != 200 || w.Body.String() != "not quite a picture" {
		t.Errorf("a file of the bucket, live: %d %q", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 2\n",
		asEditor); w.Code != 204 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if keysOf != nil && !slices.Contains(keysOf(), "editorial/sites/blog/index.yaml") {
		t.Errorf("the page is not in the bucket: %v", keysOf())
	}
	if _, err := os.Stat(filepath.Join(env.content, "sites")); err == nil {
		t.Error("a directory of the working tree beside the bucket")
	}

	// beside the server, through a working tree listed after its save
	beside, err := server.WorkingTree(ctx, loaded)
	if err != nil {
		t.Fatal(err)
	}
	if err := beside.Put(ctx, "/sites/blog/index.yaml", []byte("type: page\ntitle: Blog next door\n")); err != nil {
		t.Fatal(err)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 3\n",
		asEditor); w.Code != 409 || !strings.Contains(w.Body.String(), "changed elsewhere") {
		t.Fatalf("over what changed beside: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/resources/sites/blog/index.yaml", asEditor); !strings.Contains(
		w.Body.String(), "Blog next door") {
		t.Fatalf("what changed beside: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 3\n",
		asEditor); w.Code != 204 {
		t.Fatalf("save once more: %d %s", w.Code, w.Body)
	}

	// another server finds it, and publishes it
	again := env.handler("editorial")
	if w := do(again, "GET", "/_camus/api/resources/sites/blog/index.yaml", asEditor); !strings.Contains(
		w.Body.String(), "Blog 3") {
		t.Fatalf("at another server: %d %s", w.Code, w.Body)
	}
	if w := do(again, "POST", "/_camus/api/publish", `{"sites": ["blog"]}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	eventually(t, "the change live", func() bool {
		return strings.Contains(do(live, "GET", "/", host("blog.test")).Body.String(), "Blog 3")
	})
}

// A server that nobody asks reads nothing from the bucket of the releases: neither the release to serve nor the
// versions its catalogs switched off, which it reads anew at the next request (see catalog.SwitchOffWatch). A platform
// that stops what is idle needs it, and a bucket bills every request.
func TestAServerNobodyAsksReadsNothingFromTheBucketOfTheReleases(t *testing.T) {
	bucket := gcstest.New(t)
	bucket.Anonymous = true
	t.Setenv("STORAGE_EMULATOR_HOST", bucket.Listener.Addr().String())
	env := newEnv(t)
	cfg, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(cfg), "\n") {
		if strings.HasPrefix(line, "publish: {dir: ") {
			line = "publish: {dir: gs://camus/releases, wait: 2m}"
		}
		lines = append(lines, line)
	}
	lines = append(lines, "gcs: {}")
	if err := os.WriteFile(env.cfgPath, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/", host("blog.test")).Code == 200 })

	requests := func() int {
		total := 0
		for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
			total += bucket.Requests(method)
		}
		return total
	}
	before := requests()
	time.Sleep(15 * 20 * time.Millisecond) // fifteen times live.poll_interval of the tests
	if after := requests(); after != before {
		t.Errorf("idle, the servers asked the bucket %d times", after-before)
	}
	do(live, "GET", "/", host("blog.test"))
	eventually(t, "the next request reads anew", func() bool { return requests() > before })
}
