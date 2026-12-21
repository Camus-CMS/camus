package publish_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore/aztest"
	"github.com/camus-cms/camus/internal/objectstore/gcstest"
	"github.com/camus-cms/camus/internal/objectstore/s3test"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// service is a fake service the release store is tried on, with what a test does behind its back.
type service struct {
	store      func(t *testing.T) *publish.BucketStore // a store on its bucket, as another process would open it
	requests   func(method string) int                 // how many requests of the method it answered
	keys       func() []string                         // the keys of its bucket
	object     func(key string) []byte                 // the content of an object (nil: none)
	setObject  func(key string, data []byte)
	setModTime func(key string, at time.Time)
	inParts    func() bool // whether a large object went up in parts
}

// services are a bucket of S3, a container of Azure and a bucket of Google, in memory, each on a server of its own; the
// store lies below a prefix, and writes parts of 512 KiB. The requests are counted by what they do: PUT writes, HEAD
// asks, GET reads.
func services(t *testing.T) map[string]service {
	s3Server, azureServer, gcsServer := s3test.New(t), aztest.New(t), gcstest.New(t)
	return map[string]service{
		"s3": {
			store: func(t *testing.T) *publish.BucketStore {
				return publish.NewBucketStore(s3Server.Client(t, 512<<10).Bucket("camus", "prod/releases"), 0)
			},
			requests:   s3Server.Requests,
			keys:       func() []string { return s3Server.Keys("camus") },
			object:     func(key string) []byte { return s3Server.Object("camus", key) },
			setObject:  func(key string, data []byte) { s3Server.SetObject("camus", key, data) },
			setModTime: func(key string, at time.Time) { s3Server.SetModTime("camus", key, at) },
			inParts:    func() bool { return s3Server.Requests("POST") >= 2 },
		},
		"azure": {
			store: func(t *testing.T) *publish.BucketStore {
				return publish.NewBucketStore(azureServer.Client(t, 512<<10).Bucket("camus", "prod/releases"), 0)
			},
			requests:   azureServer.Requests,
			keys:       func() []string { return azureServer.Names("camus") },
			object:     func(key string) []byte { return azureServer.Blob("camus", key) },
			setObject:  func(key string, data []byte) { azureServer.SetBlob("camus", key, data) },
			setModTime: func(key string, at time.Time) { azureServer.SetModTime("camus", key, at) },
			inParts:    func() bool { return azureServer.Requests("PUT?comp=block") >= 2 },
		},
		"gcs": {
			store: func(t *testing.T) *publish.BucketStore {
				return publish.NewBucketStore(gcsServer.Client(t, 512<<10).Bucket("camus", "prod/releases"), 0)
			},
			requests: func(method string) int {
				return gcsServer.Requests(map[string]string{
					"PUT": "POST", "HEAD": "GET?metadata", "GET": "GET?alt=media",
				}[method])
			},
			keys:       func() []string { return gcsServer.Names("camus") },
			object:     func(key string) []byte { return gcsServer.Object("camus", key) },
			setObject:  func(key string, data []byte) { gcsServer.SetObject("camus", key, data) },
			setModTime: func(key string, at time.Time) { gcsServer.SetModTime("camus", key, at) },
			inParts:    func() bool { return gcsServer.Requests("PUT") >= 2 },
		},
	}
}

// bucketSetup is setupTwoSites with the release store in the bucket of the service.
func bucketSetup(t *testing.T, server service, files map[string][]byte) (*publish.Publisher, *resource.Mem) {
	t.Helper()
	reg, err := site.NewRegistry([]site.Site{
		{Name: "demo", Hosts: []string{"demo.test"}, Root: "/sites/demo", Default: true},
		{Name: "blog", Hosts: []string{"blog.test"}, Root: "/sites/blog"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	return &publish.Publisher{Store: server.store(t), Sites: reg}, resource.NewMem(files)
}

// eachService runs test on each fake service.
func eachService(t *testing.T, test func(t *testing.T, server service)) {
	for kind, server := range services(t) {
		t.Run(kind, func(t *testing.T) { test(t, server) })
	}
}

// A release in a bucket is published, made live and served as from a directory; the next publish of one changed file
// writes that file and the trees along its path, and asks the service nothing about the rest.
func TestBucketStorePublishesAndServes(t *testing.T) { eachService(t, publishesAndServes) }

func publishesAndServes(t *testing.T, server service) {
	ctx := context.Background()
	files := baseFiles()
	for i := range 20 {
		files[fmt.Sprintf("/sites/demo/media/%02d.txt", i)] = []byte(fmt.Sprintf("file %d", i))
	}
	pub, src := bucketSetup(t, server, files)
	at := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	pub.Now = func() time.Time { return at }
	v1, err := pub.Publish(ctx, src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	if active, err := pub.Store.Active(ctx); err != nil || active.ReleaseID != v1.ID {
		t.Fatalf("active: %+v %v", active, err)
	}
	if !strings.Contains(content(t, pub, v1, "/sites/demo/news/a.yaml"), "A1") {
		t.Fatal("the release is readable")
	}
	for _, key := range []string{
		"prod/releases/ACTIVE", "prod/releases/activations.jsonl",
		"prod/releases/releases/" + v1.ID + ".json",
	} {
		if server.object(key) == nil {
			t.Errorf("%s is missing in the bucket", key)
		}
	}

	_ = src.Put(ctx, "/sites/demo/news/a.yaml", page("A2"))
	at = at.Add(time.Minute)
	puts, heads := server.requests("PUT"), server.requests("HEAD")
	v2, err := pub.Publish(ctx, src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	// the blob of a.yaml, the trees of /sites/demo/news, /sites/demo, /sites and /, the trees of their times (see
	// times.go; the clock moved on, so a.yaml went live at a time of its own), the preparation, the release, the log,
	// ACTIVE
	if wrote, asked := server.requests("PUT")-puts, server.requests("HEAD")-heads; wrote > 13 || asked > 9 {
		t.Errorf("an unchanged file costs no request: %d writes, %d questions", wrote, asked)
	}
	if !strings.Contains(content(t, pub, v2, "/sites/demo/news/a.yaml"), "A2") ||
		!strings.Contains(content(t, pub, v2, "/sites/demo/media/07.txt"), "file 7") {
		t.Fatal("the second release holds the change and the rest")
	}
	history, err := pub.Store.History(ctx)
	if err != nil || len(history) != 2 || history[1].ReleaseID != v2.ID {
		t.Fatalf("history: %+v %v", history, err)
	}

	// another process (a live server) reads the same: the metadata, and each blob once
	live := server.store(t)
	if infos, err := live.ListReleases(ctx); err != nil || len(infos) != 2 || infos[0].ID != v2.ID {
		t.Fatalf("releases: %+v %v", infos, err)
	}
	driver, err := publish.NewReleaseDriver(ctx, live, v2.ID, publish.NewTreeCache(0))
	if err != nil {
		t.Fatal(err)
	}
	gets := server.requests("GET")
	for range 3 {
		if loaded, err := driver.Get(ctx, "/sites/demo/media/03.txt"); err != nil || string(loaded.Data) != "file 3" {
			t.Fatalf("get: %v %v", loaded, err)
		}
	}
	if asked := server.requests("GET") - gets; asked > 6 { // the trees along the path, and the blob once
		t.Errorf("%d requests for a file read three times", asked)
	}
}

// The logs lose no line when two processes add to them at the same time, and a release is written only once.
func TestBucketStoreLogsTakeEveryLine(t *testing.T) { eachService(t, logsTakeEveryLine) }

func logsTakeEveryLine(t *testing.T, server service) {
	ctx := context.Background()
	stores := []*publish.BucketStore{server.store(t), server.store(t)}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			event := publish.ApprovalEvent{Request: fmt.Sprintf("r%02d", i), Action: "submitted", At: time.Now()}
			if err := stores[i%2].AppendApproval(ctx, event); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for _, store := range stores {
		events, err := store.Approvals(ctx)
		if err != nil || len(events) != 16 {
			t.Fatalf("%d events of 16: %v", len(events), err)
		}
	}
	release := &publish.Release{ID: "20261102T120000000000Z-abcdef12", CreatedAt: time.Now()}
	if err := stores[0].PutRelease(ctx, release); err != nil {
		t.Fatal(err)
	}
	if err := stores[1].PutRelease(ctx, release); err == nil {
		t.Error("a release is written once")
	}
	if _, err := stores[1].GetRelease(ctx, "none"); !errors.Is(err, publish.ErrReleaseNotFound) {
		t.Errorf("missing: %v", err)
	}
	if _, err := stores[0].Active(ctx); !errors.Is(err, publish.ErrNoActive) {
		t.Errorf("nothing live yet: %v", err)
	}
	if err := stores[0].Activate(ctx, publish.Activation{ReleaseID: release.ID, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second time the service answers that nothing changed
		if active, err := stores[1].Active(ctx); err != nil || active.ReleaseID != release.ID {
			t.Fatalf("active: %+v %v", active, err)
		}
	}
	if err := stores[1].DeleteRelease(ctx, release.ID); err != nil {
		t.Fatal(err)
	}
	if err := stores[1].DeleteRelease(ctx, release.ID); !errors.Is(err, publish.ErrReleaseNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
}

// The garbage collection works on a bucket as on a directory: an old orphan goes, a young one stays, and an old one that
// a publish reuses is made young again.
func TestBucketStoreGarbageCollection(t *testing.T) { eachService(t, garbageCollection) }

func garbageCollection(t *testing.T, server service) {
	ctx := context.Background()
	pub, src := bucketSetup(t, server, baseFiles())
	v1, err := pub.Publish(ctx, src, publish.Options{Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	keyOf := func(hash string) string { return "prod/releases/blobs/" + hash[:2] + "/" + hash }
	old := time.Now().Add(-48 * time.Hour)
	for _, key := range server.keys() {
		server.setModTime(key, old) // everything published long ago
	}
	oldOrphan, _ := pub.Store.PutBlob(ctx, []byte("orphaned and old"))
	server.setModTime(keyOf(oldOrphan), old)
	youngOrphan, _ := pub.Store.PutBlob(ctx, []byte("orphaned, but fresh"))
	reused, _ := pub.Store.PutBlob(ctx, []byte("reused"))
	server.setModTime(keyOf(reused), old)
	if _, err := server.store(t).PutBlob(ctx, []byte("reused")); err != nil { // another process
		t.Fatal(err)
	}

	report, err := publish.GC(ctx, server.store(t), publish.GCOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.BlobsRemoved != 1 || report.SkippedYoung != 2 || report.TreesRemoved != 0 {
		t.Errorf("report: %+v", report)
	}
	if server.object(keyOf(oldOrphan)) != nil || server.object(keyOf(youngOrphan)) == nil ||
		server.object(keyOf(reused)) == nil {
		t.Error("the old orphan goes, the young one and the reused one stay")
	}
	if !strings.Contains(content(t, pub, v1, "/sites/demo/news/a.yaml"), "A1") {
		t.Error("the release stays readable")
	}
}

// A large file goes up in parts and is served in ranges; a damaged blob is an error, not wrong content, a large one
// changed in the bucket as well.
func TestBucketStoreStreamsAndChecks(t *testing.T) { eachService(t, streamsAndChecks) }

func streamsAndChecks(t *testing.T, server service) {
	ctx := context.Background()
	store := server.store(t)
	video := bytes.Repeat([]byte("0123456789"), 200_000) // 2 MB, above the size kept in memory
	hash, err := store.PutBlobStream(ctx, bytes.NewReader(video))
	if err != nil {
		t.Fatal(err)
	}
	if !server.inParts() { // in parts (of 512 KiB in this test)
		t.Error("a large blob goes up in parts")
	}
	reader, size, err := store.OpenBlob(ctx, hash)
	if err != nil || size != int64(len(video)) {
		t.Fatalf("open: %d %v", size, err)
	}
	defer reader.Close()
	if _, err := reader.Seek(1_999_990, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if tail, err := io.ReadAll(reader); err != nil || string(tail) != "0123456789" {
		t.Fatalf("tail %q %v", tail, err)
	}
	changed := bytes.Clone(video) // changed in the bucket: one byte, the size the same
	changed[1_000_000] = 'x'
	server.setObject("prod/releases/blobs/"+hash[:2]+"/"+hash, changed)
	for name, opened := range map[string]publish.Store{"a store that streamed it": store, "another": server.store(t)} {
		reader, _, err := opened.OpenBlob(ctx, hash)
		if err == nil {
			reader.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "corrupt") {
			t.Errorf("%s streams a changed blob: %v", name, err)
		}
	}

	small, err := store.PutBlob(ctx, []byte("type: page\ntitle: Hello\n"))
	if err != nil {
		t.Fatal(err)
	}
	server.setObject("prod/releases/blobs/"+small[:2]+"/"+small, []byte("type: page\ntitle: Hellx\n"))
	if _, err := server.store(t).GetBlob(ctx, small); err == nil || !strings.Contains(err.Error(), "corrupt") {
		t.Errorf("a damaged blob: %v", err)
	}
}
