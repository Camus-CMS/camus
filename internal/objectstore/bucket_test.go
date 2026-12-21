package objectstore_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/objectstore/aztest"
	"github.com/camus-cms/camus/internal/objectstore/gcstest"
	"github.com/camus-cms/camus/internal/objectstore/s3test"
)

// buckets are the kinds of Bucket every test runs on: a directory, a bucket of S3, a container of Azure and a bucket of
// Google Cloud Storage (each with a prefix, on a fake service), and the real services of the environment (see
// services).
func buckets(t *testing.T) map[string]objectstore.Bucket {
	dir, err := objectstore.NewDir(t.TempDir(), objectstore.Private)
	if err != nil {
		t.Fatal(err)
	}
	s3Server := s3test.New(t)
	s3Server.PageSize = 2 // the lists go over pages
	azureServer := aztest.New(t)
	azureServer.PageSize = 2
	gcsServer := gcstest.New(t)
	gcsServer.PageSize = 2
	kinds := map[string]objectstore.Bucket{
		"dir": dir, "s3": s3Server.Client(t, 0).Bucket("camus", "live/one"),
		"azure": azureServer.Client(t, 0).Bucket("camus", "live/one"),
		"gcs":   gcsServer.Client(t, 0).Bucket("camus", "live/one"),
	}
	for kind, service := range services(t, 0) {
		kinds[kind] = service
	}
	return kinds
}

// services are the real services the tests run on as well, each below a prefix of its own that they remove afterwards,
// with parts of partSize (0: the default):
//
//   - CAMUS_TEST_S3=s3://bucket/prefix: the credentials and the region from the environment (AWS_ACCESS_KEY_ID,
//     AWS_REGION …), CAMUS_TEST_S3_ENDPOINT for a service other than AWS (with the bucket in the path);
//   - CAMUS_TEST_AZURE=azblob://container/prefix: the account in AZURE_STORAGE_ACCOUNT, its key in AZURE_STORAGE_KEY,
//     CAMUS_TEST_AZURE_ENDPOINT for another endpoint than the one of the account (Azurite);
//   - CAMUS_TEST_GCS=gs://bucket/prefix: the credentials of Google (Application Default Credentials), or
//     STORAGE_EMULATOR_HOST for an emulator without them.
func services(t *testing.T, partSize int64) map[string]objectstore.Remote {
	kinds := map[string]objectstore.Remote{}
	unique := fmt.Sprintf("test-%d", time.Now().UnixNano())
	if location, err := objectstore.ParseLocation(os.Getenv("CAMUS_TEST_S3")); err == nil &&
		location.Service == objectstore.ServiceS3 {
		endpoint := os.Getenv("CAMUS_TEST_S3_ENDPOINT")
		client, err := objectstore.NewS3Client(t.Context(), objectstore.S3Options{
			Region: os.Getenv("AWS_REGION"), Endpoint: endpoint, PathStyle: endpoint != "", PartSize: partSize,
		})
		if err != nil {
			t.Fatal(err)
		}
		kinds["s3 service"] = client.Bucket(location.Bucket, strings.TrimPrefix(location.Prefix+"/", "/")+unique)
	}
	if location, err := objectstore.ParseLocation(os.Getenv("CAMUS_TEST_AZURE")); err == nil &&
		location.Service == objectstore.ServiceAzure {
		client, err := objectstore.NewAzureClient(objectstore.AzureOptions{
			Account: os.Getenv("AZURE_STORAGE_ACCOUNT"), Endpoint: os.Getenv("CAMUS_TEST_AZURE_ENDPOINT"),
			PartSize: partSize,
		})
		if err != nil {
			t.Fatal(err)
		}
		kinds["azure service"] = client.Bucket(location.Bucket, strings.TrimPrefix(location.Prefix+"/", "/")+unique)
	}
	if location, err := objectstore.ParseLocation(os.Getenv("CAMUS_TEST_GCS")); err == nil &&
		location.Service == objectstore.ServiceGCS {
		client, err := objectstore.NewGCSClient(t.Context(), objectstore.GCSOptions{PartSize: partSize})
		if err != nil {
			t.Fatal(err)
		}
		kinds["gcs service"] = client.Bucket(location.Bucket, strings.TrimPrefix(location.Prefix+"/", "/")+unique)
	}
	for kind, bucket := range kinds {
		t.Cleanup(func() {
			if err := bucket.DeleteAll(context.Background(), ""); err != nil {
				t.Errorf("cleaning up %s: %v", kind, err)
			}
		})
	}
	return kinds
}

// An object is written whole, replaced only in the version read, and created only where there is none.
func TestObjectsAreWrittenAndReplaced(t *testing.T) {
	for kind, bucket := range buckets(t) {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			if _, err := bucket.Get(ctx, "a/b.json"); !errors.Is(err, objectstore.ErrNotFound) {
				t.Fatalf("missing: %v", err)
			}
			if err := bucket.Create(ctx, "a/b.json", []byte("one")); err != nil {
				t.Fatal(err)
			}
			if err := bucket.Create(ctx, "a/b.json", []byte("two")); !errors.Is(err, objectstore.ErrExists) {
				t.Fatalf("created twice: %v", err)
			}
			read, err := bucket.Get(ctx, "a/b.json")
			if err != nil || string(read.Data) != "one" || read.Version == "" || read.ModTime.IsZero() {
				t.Fatalf("get: %+v %v", read, err)
			}
			if err := bucket.Replace(ctx, "a/b.json", []byte("three"), read.Version); err != nil {
				t.Fatal(err)
			}
			err = bucket.Replace(ctx, "a/b.json", []byte("four"), read.Version)
			if !errors.Is(err, objectstore.ErrChanged) {
				t.Fatalf("replaced an old version: %v", err)
			}
			if err := bucket.Replace(ctx, "a/none", []byte("x"), read.Version); !errors.Is(err, objectstore.ErrChanged) {
				t.Fatalf("replaced what is not there: %v", err)
			}
			if err := bucket.Put(ctx, "a/b.json", []byte("five")); err != nil {
				t.Fatal(err)
			}
			if read, _ := bucket.Get(ctx, "a/b.json"); string(read.Data) != "five" {
				t.Fatalf("after put: %q", read.Data)
			}
			if err := bucket.Delete(ctx, "a/b.json"); err != nil {
				t.Fatal(err)
			}
			if err := bucket.Delete(ctx, "a/b.json"); err != nil {
				t.Fatalf("deleting what is gone: %v", err)
			}
			if _, err := bucket.Get(ctx, "a/b.json"); !errors.Is(err, objectstore.ErrNotFound) {
				t.Fatalf("deleted: %v", err)
			}
			for _, key := range []string{"", "/a", "a/", "a/../b", "a//b"} {
				if err := bucket.Put(ctx, key, nil); err == nil {
					t.Errorf("key %q taken", key)
				}
			}
		})
	}
}

// A list names what lies directly in a directory, the directories too; DeleteAll removes a directory.
func TestListsNameOneLevel(t *testing.T) {
	for kind, bucket := range buckets(t) {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			for _, key := range []string{
				"days/2026-10-01/a.json", "days/2026-10-01/b.json", "days/2026-10-02/a.json",
				"days/c.json", "days/d.json", "other.json",
			} {
				if err := bucket.Put(ctx, key, []byte(key)); err != nil {
					t.Fatal(err)
				}
			}
			entries, err := bucket.List(ctx, "days")
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, entry := range entries {
				if entry.Dir {
					names = append(names, entry.Name+"/")
					continue
				}
				names = append(names, entry.Name)
				if entry.Size != int64(len("days/"+entry.Name)) || entry.ModTime.IsZero() {
					t.Errorf("entry %+v", entry)
				}
			}
			if got := strings.Join(names, " "); got != "2026-10-01/ 2026-10-02/ c.json d.json" {
				t.Errorf("listed %q", got)
			}
			if top, _ := bucket.List(ctx, ""); len(top) != 2 || !top[0].Dir || top[1].Name != "other.json" {
				t.Errorf("top: %+v", top)
			}
			if none, err := bucket.List(ctx, "none"); err != nil || len(none) != 0 {
				t.Errorf("none: %+v %v", none, err)
			}
			if err := bucket.DeleteAll(ctx, "days/2026-10-01"); err != nil {
				t.Fatal(err)
			}
			if entries, _ := bucket.List(ctx, "days"); len(entries) != 3 || entries[0].Name != "2026-10-02" {
				t.Errorf("after deleting a day: %+v", entries)
			}
		})
	}
}

// A lock is held by one process at a time; one left behind is taken over once it is old.
func TestLocksSerializeChanges(t *testing.T) {
	for kind, bucket := range buckets(t) {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			if err := bucket.Put(ctx, "count", []byte("0")); err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			for range 6 {
				wg.Go(func() {
					unlock, err := bucket.Lock(ctx, "count")
					if err != nil {
						t.Error(err)
						return
					}
					defer unlock()
					read, err := bucket.Get(ctx, "count")
					if err != nil {
						t.Error(err)
						return
					}
					next := []byte{read.Data[0] + 1}
					if err := bucket.Replace(ctx, "count", next, read.Version); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
			if read, _ := bucket.Get(ctx, "count"); string(read.Data) != "6" {
				t.Fatalf("count %q: changes were lost", read.Data)
			}
		})
	}
}

// A lock that a stopped process left behind is taken over after StaleLock, in a directory and in a bucket.
func TestALockLeftBehindIsTakenOver(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	directory, _ := objectstore.NewDir(dir, objectstore.Private)
	if _, err := directory.Lock(ctx, "a/count"); err != nil { // never given up
		t.Fatal(err)
	}
	old := time.Now().Add(-objectstore.StaleLock - time.Second)
	if err := os.Chtimes(filepath.Join(dir, "a", "count.lock"), old, old); err != nil {
		t.Fatal(err)
	}
	if unlock, err := directory.Lock(ctx, "a/count"); err != nil {
		t.Fatalf("directory: %v", err)
	} else {
		unlock()
	}

	for kind, fake := range fakes(t, 0) {
		if _, err := fake.bucket.Lock(ctx, "count"); err != nil {
			t.Fatal(err)
		}
		fake.setModTime("count.lock", old)
		unlock, err := fake.bucket.Lock(ctx, "count")
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		unlock()
		if fake.object("count.lock") != nil {
			t.Errorf("%s: the lock stayed", kind)
		}
	}
}

// fake is a bucket of a fake service with what a test does behind its back.
type fake struct {
	bucket     objectstore.Remote
	object     func(key string) []byte // the content of an object of the bucket (nil: none)
	setModTime func(key string, at time.Time)
	inParts    func() bool // whether a large object went up in parts
}

// fakes are a bucket of S3, a container of Azure and a bucket of Google, without a prefix, on fake services, with parts
// of partSize.
func fakes(t *testing.T, partSize int64) map[string]fake {
	s3Server, azureServer, gcsServer := s3test.New(t), aztest.New(t), gcstest.New(t)
	return map[string]fake{
		"s3": {
			bucket:     s3Server.Client(t, partSize).Bucket("camus", ""),
			object:     func(key string) []byte { return s3Server.Object("camus", key) },
			setModTime: func(key string, at time.Time) { s3Server.SetModTime("camus", key, at) },
			inParts:    func() bool { return s3Server.Requests("POST") == 2 },
		},
		"azure": {
			bucket:     azureServer.Client(t, partSize).Bucket("camus", ""),
			object:     func(key string) []byte { return azureServer.Blob("camus", key) },
			setModTime: func(key string, at time.Time) { azureServer.SetModTime("camus", key, at) },
			inParts:    func() bool { return azureServer.Requests("PUT") > 1 },
		},
		"gcs": {
			bucket:     gcsServer.Client(t, partSize).Bucket("camus", ""),
			object:     func(key string) []byte { return gcsServer.Object("camus", key) },
			setModTime: func(key string, at time.Time) { gcsServer.SetModTime("camus", key, at) },
			inParts:    func() bool { return gcsServer.Requests("PUT") > 1 },
		},
	}
}

// A write holds its condition, in one request and in parts, and tells the version that Head and Walk tell as well.
func TestWritesHoldTheirCondition(t *testing.T) {
	for kind, fake := range fakes(t, 5) {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			bucket := fake.bucket
			write := func(content, match string) (*objectstore.Info, error) {
				return bucket.Write(ctx, "a/page.yaml", strings.NewReader(content), int64(len(content)), match)
			}
			agrees := func(info *objectstore.Info) {
				t.Helper()
				head, err := bucket.Head(ctx, "a/page.yaml")
				if err != nil || head.Version != info.Version || head.Size != info.Size || info.ModTime.IsZero() {
					t.Fatalf("written %+v, head %+v %v", info, head, err)
				}
				var listed objectstore.Info
				err = bucket.Walk(ctx, "a", func(_ string, info objectstore.Info) error {
					listed = info
					return nil
				})
				if err != nil || listed.Version != info.Version || listed.Size != info.Size {
					t.Fatalf("written %+v, listed %+v %v", info, listed, err)
				}
			}
			if _, err := write("tiny", "1"); !errors.Is(err, objectstore.ErrChanged) {
				t.Fatalf("over a version of nothing: %v", err)
			}
			first, err := write("tiny", objectstore.Absent)
			if err != nil {
				t.Fatal(err)
			}
			agrees(first)
			if _, err := write("tiny", objectstore.Absent); !errors.Is(err, objectstore.ErrExists) {
				t.Fatalf("absent once more: %v", err)
			}
			if _, err := write("in several parts", objectstore.Absent); !errors.Is(err, objectstore.ErrExists) {
				t.Fatalf("absent once more, in parts: %v", err)
			}
			second, err := write("in several parts", first.Version)
			if err != nil || second.Version == first.Version {
				t.Fatalf("over the version read: %+v %v", second, err)
			}
			agrees(second)
			if _, err := write("late", first.Version); !errors.Is(err, objectstore.ErrChanged) {
				t.Fatalf("over a version gone: %v", err)
			}
			if _, err := write("late and long", first.Version); !errors.Is(err, objectstore.ErrChanged) {
				t.Fatalf("over a version gone, in parts: %v", err)
			}
			third, err := write("any", objectstore.Always)
			if err != nil || string(fake.object("a/page.yaml")) != "any" {
				t.Fatalf("always: %+v %v", third, err)
			}
			agrees(third)
		})
	}
}

// A large object goes up in parts; it is read from any position, and touched it is new again.
func TestLargeObjectsAndRanges(t *testing.T) {
	for kind, fake := range fakes(t, 5) {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			bucket := fake.bucket
			content := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
			if _, err := bucket.Write(ctx, "blobs/big", bytes.NewReader(content), int64(len(content)), objectstore.Always); err != nil {
				t.Fatal(err)
			}
			if !fake.inParts() || !bytes.Equal(fake.object("blobs/big"), content) {
				t.Fatalf("in parts: %v, %q", fake.inParts(), fake.object("blobs/big"))
			}
			reader, err := bucket.Open(ctx, "blobs/big")
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			head := make([]byte, 4)
			if _, err := io.ReadFull(reader, head); err != nil || string(head) != "0123" {
				t.Fatalf("head %q %v", head, err)
			}
			if _, err := reader.Seek(-6, io.SeekEnd); err != nil {
				t.Fatal(err)
			}
			if tail, err := io.ReadAll(reader); err != nil || string(tail) != "uvwxyz" {
				t.Fatalf("tail %q %v", tail, err)
			}
			if size, _ := reader.Seek(0, io.SeekEnd); size != int64(len(content)) || reader.Size() != size {
				t.Fatalf("size %d", size)
			}
			fake.setModTime("blobs/big", time.Now().Add(-48*time.Hour))
			if err := bucket.Touch(ctx, "blobs/big", int64(len(content))); err != nil {
				t.Fatal(err)
			}
			info, err := bucket.Head(ctx, "blobs/big")
			if err != nil || time.Since(info.ModTime) > time.Minute || info.Size != int64(len(content)) {
				t.Fatalf("touched: %+v %v", info, err)
			}
			if err := bucket.Touch(ctx, "blobs/none", 1); !errors.Is(err, objectstore.ErrNotFound) {
				t.Fatalf("touched what is not there: %v", err)
			}
			if _, err := bucket.Head(ctx, "blobs/none"); !errors.Is(err, objectstore.ErrNotFound) {
				t.Fatalf("head of what is not there: %v", err)
			}
			if _, err := bucket.Open(ctx, "blobs/none"); !errors.Is(err, objectstore.ErrNotFound) {
				t.Fatalf("opened what is not there: %v", err)
			}
			var walked []string
			err = bucket.Walk(ctx, "", func(key string, _ objectstore.Info) error {
				walked = append(walked, key)
				return nil
			})
			if err != nil || strings.Join(walked, " ") != "blobs/big" {
				t.Fatalf("walked %v %v", walked, err)
			}

			if err := bucket.Put(ctx, "ACTIVE", []byte("one")); err != nil {
				t.Fatal(err)
			}
			read, err := bucket.Get(ctx, "ACTIVE")
			if err != nil {
				t.Fatal(err)
			}
			if same, err := bucket.GetChanged(ctx, "ACTIVE", read.Version); same != nil || err != nil {
				t.Fatalf("unchanged: %+v %v", same, err)
			}
			if err := bucket.Put(ctx, "ACTIVE", []byte("two")); err != nil {
				t.Fatal(err)
			}
			if changed, err := bucket.GetChanged(ctx, "ACTIVE", read.Version); err != nil || string(changed.Data) != "two" {
				t.Fatalf("changed: %+v %v", changed, err)
			}
		})
	}
}

// On a real service (see services) a large object goes up in parts and is read in ranges, touched it is new again, and
// asking for a version that did not change gets no content.
func TestLargeObjectsOnAService(t *testing.T) {
	kinds := services(t, 5<<20) // the smallest part S3 takes
	if len(kinds) == 0 {
		t.Skip("neither CAMUS_TEST_S3 nor CAMUS_TEST_AZURE is set")
	}
	for kind, bucket := range kinds {
		t.Run(kind, func(t *testing.T) { largeObjectsOn(t, bucket) })
	}
}

func largeObjectsOn(t *testing.T, bucket objectstore.Remote) {
	ctx := t.Context()
	content := bytes.Repeat([]byte("0123456789abcdef"), 11<<16) // 11 MiB: three parts
	if _, err := bucket.Write(ctx, "blobs/big", bytes.NewReader(content), int64(len(content)), objectstore.Always); err != nil {
		t.Fatal(err)
	}
	before, err := bucket.Head(ctx, "blobs/big")
	if err != nil || before.Size != int64(len(content)) {
		t.Fatalf("head: %+v %v", before, err)
	}
	reader, err := bucket.Open(ctx, "blobs/big")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if _, err := reader.Seek(-20, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	if tail, err := io.ReadAll(reader); err != nil || !bytes.Equal(tail, content[len(content)-20:]) {
		t.Fatalf("tail %q %v", tail, err)
	}
	time.Sleep(1100 * time.Millisecond) // the times of S3 and Azure are in seconds
	if err := bucket.Touch(ctx, "blobs/big", before.Size); err != nil {
		t.Fatal(err)
	}
	after, err := bucket.Head(ctx, "blobs/big")
	if err != nil || !after.ModTime.After(before.ModTime) || after.Size != before.Size {
		t.Fatalf("touched: %+v → %+v %v", before, after, err)
	}
	// in parts under a condition, which holds when they are put together
	write := func(match string) (*objectstore.Info, error) {
		return bucket.Write(ctx, "blobs/big", bytes.NewReader(content), int64(len(content)), match)
	}
	if _, err := write(objectstore.Absent); !errors.Is(err, objectstore.ErrExists) {
		t.Fatalf("in parts where there is one: %v", err)
	}
	if _, err := write(before.Version); !errors.Is(err, objectstore.ErrChanged) {
		t.Fatalf("in parts over a version gone: %v", err)
	}
	written, err := write(after.Version)
	if err != nil {
		t.Fatalf("in parts over the version read: %v", err)
	}
	if head, err := bucket.Head(ctx, "blobs/big"); err != nil || head.Version != written.Version {
		t.Fatalf("written %+v, head %+v %v", written, head, err)
	}

	if err := bucket.Put(ctx, "ACTIVE", []byte("one")); err != nil {
		t.Fatal(err)
	}
	read, err := bucket.Get(ctx, "ACTIVE")
	if err != nil {
		t.Fatal(err)
	}
	if same, err := bucket.GetChanged(ctx, "ACTIVE", read.Version); same != nil || err != nil {
		t.Fatalf("unchanged: %+v %v", same, err)
	}
	if err := bucket.Put(ctx, "ACTIVE", []byte("two")); err != nil {
		t.Fatal(err)
	}
	if changed, err := bucket.GetChanged(ctx, "ACTIVE", read.Version); err != nil || string(changed.Data) != "two" {
		t.Fatalf("changed: %+v %v", changed, err)
	}
}

// A location is a directory, or a bucket with a prefix.
func TestLocations(t *testing.T) {
	for text, want := range map[string]objectstore.Location{
		"./data/visitors":                {Dir: "./data/visitors"},
		"s3://camus":                     {Service: "s3", Bucket: "camus"},
		"s3://camus/live/releases/":      {Service: "s3", Bucket: "camus", Prefix: "live/releases"},
		"azblob://camus/live/releases/":  {Service: "azblob", Bucket: "camus", Prefix: "live/releases"},
		"azblob://worm@auditstore/camus": {Service: "azblob", Bucket: "worm", Account: "auditstore", Prefix: "camus"},
		"gs://camus/live/releases":       {Service: "gs", Bucket: "camus", Prefix: "live/releases"},
	} {
		got, err := objectstore.ParseLocation(text)
		if err != nil || got != want || objectstore.IsBucket(text) != want.IsBucket() {
			t.Errorf("%s: %+v %v", text, got, err)
		}
		if want.IsBucket() && got.String() != strings.TrimSuffix(text, "/") {
			t.Errorf("%s written as %s", text, got)
		}
	}
	for _, text := range []string{
		"s3://", "s3:///prefix", "s3://camus/a/../b", "azblob://", "gs://", "gcs://camus/x",
		"azblob://worm@Audit/x", "azblob://worm@ab/x", "azblob://@auditstore/x", "s3://camus@auditstore/x",
	} {
		if _, err := objectstore.ParseLocation(text); err == nil {
			t.Errorf("%s taken", text)
		}
	}
}

// A location of Azure may name a storage account of its own, which lies at the endpoint of the account of the options
// with its name in place of that one; the server reaches it with its identity, since the key is that of the other.
func TestAnAccountOfAzureOfItsOwn(t *testing.T) {
	for _, test := range []struct{ account, endpoint, want string }{
		{"camus", "", ""},
		{"camus", "https://camus.blob.core.chinacloudapi.cn", "https://auditstore.blob.core.chinacloudapi.cn"},
		{"camus", "https://camus.privatelink.blob.core.windows.net/", "https://auditstore.privatelink.blob.core.windows.net/"},
		{aztest.Account, "http://127.0.0.1:10000/" + aztest.Account, "http://127.0.0.1:10000/auditstore"},
	} {
		options := objectstore.AzureOptions{Account: test.account, Endpoint: test.endpoint, Key: aztest.Key}
		if same, err := options.ForAccount(""); err != nil || same != options {
			t.Errorf("%s: the account of the options: %+v %v", test.endpoint, same, err)
		}
		got, err := options.ForAccount("auditstore")
		if err != nil || got.Account != "auditstore" || got.Endpoint != test.want || got.Key != "" {
			t.Errorf("%s: %+v %v, want the endpoint %q", test.endpoint, got, err, test.want)
		}
	}
	for _, options := range []objectstore.AzureOptions{
		{Account: "camus", Endpoint: "https://blobs.example.org"},
		{Endpoint: "http://127.0.0.1:10000/devstoreaccount1"},
	} {
		if _, err := options.ForAccount("auditstore"); err == nil || !strings.Contains(err.Error(), "azure.endpoint") {
			t.Errorf("%+v: %v", options, err)
		}
	}

	server := aztest.New(t)
	services := &objectstore.Services{Azure: server.Options()}
	location, _ := objectstore.ParseLocation("azblob://worm@auditstore/camus")
	other, err := services.Open(context.Background(), location)
	if err != nil || other.String() != "azblob://worm@auditstore/camus" {
		t.Fatalf("the other account: %v %v", other, err)
	}
	location, _ = objectstore.ParseLocation("azblob://camus/releases")
	own, err := services.Open(context.Background(), location)
	if err != nil || own.String() != "azblob://camus/releases" {
		t.Fatalf("the account of the options: %v %v", own, err)
	}
	if err := own.(objectstore.Bucket).Put(context.Background(), "a", []byte("a")); err != nil ||
		string(server.Blob("camus", "releases/a")) != "a" {
		t.Errorf("the account of the options, with its key: %v", err)
	}
}
