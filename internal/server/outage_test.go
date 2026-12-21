package server_test

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore/s3test"
)

// A live server serves on while the release store is out of reach: the release it serves stays, it stays ready, and
// what it holds in memory (the pages it rendered, the files it read) goes on; what it would have to read fails. A live
// server that starts meanwhile is not ready. Once the store answers again, the next release goes live.
func TestALiveServerServesOnWhileTheReleaseStoreIsAway(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_REGION", "us-east-1")
	bucket := s3test.New(t)
	env := newEnv(t)
	cfg, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(cfg), "publish: {dir: "+env.releases, "publish: {dir: s3://camus/releases", 1) +
		fmt.Sprintf("s3: {endpoint: %q, path_style: true}\n", bucket.URL)
	if err := os.WriteFile(env.cfgPath, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	shows := func(want string) func() bool {
		return func() bool { return strings.Contains(textOf(do(live, "GET", "/")), want) }
	}
	eventually(t, "the live server serves the release", shows("Version 1"))

	bucket.Fail(http.StatusForbidden)
	time.Sleep(200 * time.Millisecond) // ten looks of the live server
	if !shows("Version 1")() {
		t.Errorf("the page served before: %s", textOf(do(live, "GET", "/")))
	}
	if code := do(live, "GET", "/-/readyz").Code; code != http.StatusOK {
		t.Errorf("the live server is not ready: %d", code)
	}
	if code := do(live, "GET", "/", host("blog.test")).Code; code < 500 {
		t.Errorf("a page it never read: %d", code)
	}
	if code := do(env.handler("live"), "GET", "/-/readyz").Code; code == http.StatusOK {
		t.Error("a live server that starts while the store is away is ready")
	}

	bucket.Fail(0)
	env.write("sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 2"))
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the live server serves the next release", shows("Version 2"))
}
