package server_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/camus-cms/camus/internal/config"
	camuspublish "github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/server"
	"github.com/camus-cms/camus/internal/workers"
)

// A replica standing by makes image variants for the editorial server that leads, in the release store they share:
// what it makes, the release holds. Once it leads itself, its port is closed, and the leader makes them alone.
func TestAReplicaStandingByMakesVariantsForTheLeader(t *testing.T) {
	t.Setenv("CAMUS_TEST_WORK", "a token of the work")
	env := newEnv(t)
	env.write("sites/demo/media/old.jpg", photo(t, 700, 400))
	env.write("sites/demo/old.yaml",
		"type: page\ntitle: Old\nfields:\n  elements:\n    - {type: image, image: ref:/media/old.jpg}\n")

	// the replica standing by: the configuration of the leader, with the lease and the port of the work
	base, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	standby := filepath.Join(t.TempDir(), "standby.yaml")
	if err := os.WriteFile(standby, append(base, "editorial: {leader: {lease: camus-editorial, service: camus-editorial}, "+
		"workers: {listen: \"127.0.0.1:0\", token_env: CAMUS_TEST_WORK}}\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(standby, config.ModeEditorial)
	if err != nil {
		t.Fatal(err)
	}
	working, stopWorking := context.WithCancel(context.Background())
	t.Cleanup(stopWorking)
	addr, err := server.ServeWorker(working, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	// in front of it a proxy that counts the variants it is given
	var given atomic.Int32
	target, _ := url.Parse("http://" + addr.String())
	forward := httputil.NewSingleHostReverseProxy(target)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == workers.Path {
			given.Add(1)
		}
		forward.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)

	env.configure("editorial: {workers: {servers: [\"" + proxy.URL + "\"], token_env: CAMUS_TEST_WORK}}\n")
	editorial := env.handler("editorial")
	variantsOf := func(id string) int {
		t.Helper()
		ctx := context.Background()
		store, err := server.OpenReleases(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		release, err := store.GetRelease(ctx, id)
		if err != nil || release.Variants == "" {
			t.Fatalf("the release %s holds no variants: %v", id, err)
		}
		count := 0
		tree := camuspublish.ReleaseDriverOf(store, &camuspublish.Release{Root: release.Variants}, nil)
		if err := resource.WalkFiles(ctx, tree, "/", func(string) error { count++; return nil }); err != nil {
			t.Fatal(err)
		}
		return count
	}
	first := publish(t, editorial, "a picture")
	if given.Load() == 0 || variantsOf(first) < 9 {
		t.Errorf("the replica made some of the variants of the release: %d of %d", given.Load(), variantsOf(first))
	}

	// the replica leads now: its port is closed, the leader makes the variants of the next release alone
	stopWorking()
	eventually(t, "the port of the work closes", func() bool {
		conn, err := net.Dial("tcp", addr.String())
		if err == nil {
			_ = conn.Close()
		}
		return err != nil
	})
	before := given.Load()
	env.write("sites/demo/media/new.jpg", photo(t, 640, 480))
	env.write("sites/demo/new.yaml",
		"type: page\ntitle: New\nfields:\n  elements:\n    - {type: image, image: ref:/media/new.jpg}\n")
	second := publish(t, editorial, "a new picture")
	if given.Load() != before || variantsOf(second) <= variantsOf(first) {
		t.Errorf("the leader alone: given %d after %d, %d variants after %d", given.Load(), before,
			variantsOf(second), variantsOf(first))
	}
}
