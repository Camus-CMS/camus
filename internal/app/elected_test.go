package app

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/leader"
	"github.com/camus-cms/camus/internal/objectstore/s3test"
)

// freeAddress is an address on which nothing listens now.
func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	return address
}

// Replicas of the editorial server that decide in a bucket which one works, as on a platform that starts a new one on
// every deploy and sends it the requests: the first works; the second serves its live server beside it at once, and
// a request to its editorial server makes the first hand the lease on once nobody asks it anything more.
func TestTheReplicaTheRequestsReachGetsTheLease(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_REGION", "us-east-1")
	bucket := s3test.New(t)
	electionTimes = leader.Times{Duration: 3 * time.Second, Deadline: 2 * time.Second, Retry: 50 * time.Millisecond,
		Idle: 300 * time.Millisecond}
	t.Cleanup(func() { electionTimes = leader.Times{} })

	addressOne, addressTwo := freeAddress(t), freeAddress(t)
	pathOne, _ := besideTheEditorialServer(t, addressOne,
		"editorial: {leader: {lease: s3://camus/leader}}\n",
		"s3: {endpoint: \""+bucket.URL+"\", path_style: true}\n")
	text, err := os.ReadFile(pathOne)
	if err != nil {
		t.Fatal(err)
	}
	replica := func(name, address string) (string, *config.Config) {
		path := filepath.Join(filepath.Dir(pathOne), name+".yaml")
		own := strings.ReplaceAll(string(text), addressOne, address) // live.listen
		own = strings.Replace(own, "listen: 127.0.0.1:0\n", "listen: "+address+"\n", 1)
		if err := os.WriteFile(path, []byte(own), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(path, "")
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.LeaseInBucket() || !cfg.SplitsByPath() {
			t.Fatalf("%s: a lease in a bucket %v, one address for both servers %v", name, cfg.LeaseInBucket(),
				cfg.SplitsByPath())
		}
		return path, cfg
	}
	get := func(address, path string) int {
		resp, err := http.Get("http://" + address + path)
		if err != nil {
			return 0
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	await := func(what, address, path string, want int) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for code := get(address, path); code != want; code = get(address, path) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %d, want %d", what, code, want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	log := slog.New(slog.DiscardHandler)

	pathOne, cfgOne := replica("one", addressOne)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	endedOne := make(chan int, 1)
	go func() { endedOne <- serveElected(ctx, pathOne, cfgOne, log) }()
	await("the first replica, as soon as it leads", addressOne, "/_camus/api/releases", http.StatusOK)

	pathTwo, cfgTwo := replica("two", addressTwo)
	endedTwo := make(chan int, 1)
	go func() { endedTwo <- serveElected(ctx, pathTwo, cfgTwo, log) }()
	await("the live server beside the replica that stands by", addressTwo, "/-/healthz", http.StatusOK)
	select {
	case code := <-endedOne:
		t.Fatalf("the first replica handed the lease on without a request to the second: %d", code)
	case <-time.After(500 * time.Millisecond):
	}
	// The request waits until the second replica leads, which the first lets it once it is idle.
	if code := get(addressTwo, "/_camus/api/releases"); code != http.StatusOK {
		t.Fatalf("the request to the second replica: %d", code)
	}
	select {
	case code := <-endedOne:
		if code != 0 {
			t.Errorf("the first replica ended with %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the first replica did not end after handing the lease on")
	}
	stop()
	if code := <-endedTwo; code != 0 {
		t.Errorf("the second replica ended with %d", code)
	}
}
