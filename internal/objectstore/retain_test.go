package objectstore_test

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/objectstore/aztest"
	"github.com/camus-cms/camus/internal/objectstore/gcstest"
	"github.com/camus-cms/camus/internal/objectstore/s3test"
)

// A bucket that retains objects creates one only where there is none, immutable until the time given; a bucket that
// cannot retain says so, and refuses an object with a retention. A legal hold keeps an object beyond its retention,
// until it is lifted.
func TestRetainedObjects(t *testing.T) {
	ctx := t.Context()
	until := time.Now().Add(time.Hour).Truncate(time.Second)
	s3Server, azureServer, gcsServer := s3test.New(t), aztest.New(t), gcstest.New(t)
	for kind, test := range map[string]struct {
		bucket   objectstore.Retaining
		allow    func()
		retained func(key string) (time.Time, string)
		held     func(key string) bool
		clock    *func() time.Time
		mode     string
	}{
		"s3": {
			bucket:   s3Server.Client(t, 0).Bucket("camus", "audit"),
			allow:    func() { s3Server.EnableObjectLock("camus") },
			retained: func(key string) (time.Time, string) { return s3Server.RetainedUntil("camus", "audit/"+key) },
			held:     func(key string) bool { return s3Server.Held("camus", "audit/"+key) },
			clock:    &s3Server.Now,
			mode:     "COMPLIANCE",
		},
		"azure": {
			bucket:   azureServer.Client(t, 0).Bucket("camus", "audit"),
			allow:    func() { azureServer.AllowImmutability("camus") },
			retained: func(key string) (time.Time, string) { return azureServer.RetainedUntil("camus", "audit/"+key) },
			held:     func(key string) bool { return azureServer.Held("camus", "audit/"+key) },
			clock:    &azureServer.Now,
			mode:     "Locked",
		},
		"gcs": {
			bucket:   gcsServer.Client(t, 0).Bucket("camus", "audit"),
			allow:    func() { gcsServer.EnableObjectRetention("camus") },
			retained: func(key string) (time.Time, string) { return gcsServer.RetainedUntil("camus", "audit/"+key) },
			held:     func(key string) bool { return gcsServer.Held("camus", "audit/"+key) },
			clock:    &gcsServer.Now,
			mode:     "Locked",
		},
	} {
		t.Run(kind, func(t *testing.T) {
			if err := test.bucket.CheckRetention(ctx); err == nil {
				t.Error("a bucket that cannot retain passes")
			}
			if err := test.bucket.CreateRetained(ctx, "blocks/1", []byte("one"), until, false); err == nil ||
				errors.Is(err, objectstore.ErrExists) {
				t.Errorf("retained in a bucket that cannot: %v", err)
			}
			test.allow()
			if err := test.bucket.CheckRetention(ctx); err != nil {
				t.Fatal(err)
			}
			retains(t, test.bucket, until)
			if at, mode := test.retained("blocks/1"); !at.Equal(until) || mode != test.mode {
				t.Errorf("retained until %v (%s), want %v (%s)", at, mode, until, test.mode)
			}

			// a retention is lengthened, to the second; a shorter one leaves it as it is
			later := until.Add(time.Hour)
			for _, extend := range []time.Time{later.Add(-time.Millisecond), until} {
				if err := test.bucket.ExtendRetention(ctx, "blocks/1", extend); err != nil {
					t.Fatal(err)
				}
				if at, mode := test.retained("blocks/1"); !at.Equal(later) || mode != test.mode {
					t.Errorf("after extending to %v: retained until %v (%s), want %v", extend, at, mode, later)
				}
			}
			if info, err := test.bucket.Head(ctx, "blocks/1"); err != nil || !info.RetainedUntil.Equal(later) {
				t.Errorf("head: %+v %v", info, err)
			}
			if err := test.bucket.ExtendRetention(ctx, "blocks/2", later); !errors.Is(err, objectstore.ErrNotFound) {
				t.Errorf("extending what is not there: %v", err)
			}
			if test.held("blocks/1") {
				t.Error("held without a hold")
			}
			holds(t, test.bucket, until)
			if test.held("blocks/2") {
				t.Error("held after the hold was lifted")
			}
			if err := test.bucket.Hold(ctx, "blocks/3", true); !errors.Is(err, objectstore.ErrNotFound) {
				t.Errorf("holding what is not there: %v", err)
			}

			// past its retention, a held object stays until the hold is lifted
			if err := test.bucket.CreateRetained(ctx, "blocks/4", []byte("four"), until, true); err != nil {
				t.Fatal(err)
			}
			*test.clock = func() time.Time { return later.Add(time.Minute) }
			if err := test.bucket.Delete(ctx, "blocks/4"); err == nil {
				t.Error("an object deleted under a legal hold")
			}
			if err := test.bucket.Hold(ctx, "blocks/4", false); err != nil {
				t.Fatal(err)
			}
			if err := test.bucket.Delete(ctx, "blocks/4"); err != nil {
				t.Errorf("deleting after its retention, without a hold: %v", err)
			}
		})
	}
}

// On real services that retain (CAMUS_TEST_S3_WORM=s3://bucket/prefix of a bucket with Object Lock,
// CAMUS_TEST_AZURE_WORM=azblob://container/prefix of a container with immutable storage with versioning and
// CAMUS_TEST_GCS_WORM=gs://bucket/prefix of a bucket with object retention, each reached as the services of the other
// tests, see services), an object is retained for a minute, then for a minute more, and one is held, then no more; they
// stay there, below a prefix of their own.
func TestRetainedObjectsOnAService(t *testing.T) {
	kinds := map[string]objectstore.Retaining{}
	unique := fmt.Sprintf("test-%d", time.Now().UnixNano())
	for variable, kind := range map[string]string{
		"CAMUS_TEST_S3_WORM": "s3", "CAMUS_TEST_AZURE_WORM": "azure", "CAMUS_TEST_GCS_WORM": "gcs",
	} {
		location, err := objectstore.ParseLocation(os.Getenv(variable))
		if err != nil || !location.IsBucket() {
			continue
		}
		services := &objectstore.Services{
			S3: objectstore.S3Options{
				Region: os.Getenv("AWS_REGION"), Endpoint: os.Getenv("CAMUS_TEST_S3_ENDPOINT"),
				PathStyle: os.Getenv("CAMUS_TEST_S3_ENDPOINT") != "",
			},
			Azure: objectstore.AzureOptions{
				Account: os.Getenv("AZURE_STORAGE_ACCOUNT"), Endpoint: os.Getenv("CAMUS_TEST_AZURE_ENDPOINT"),
			},
		}
		location.Prefix = strings.TrimPrefix(location.Prefix+"/", "/") + unique
		remote, err := services.Open(t.Context(), location)
		if err != nil {
			t.Fatal(err)
		}
		kinds[kind] = remote.(objectstore.Retaining)
	}
	if len(kinds) == 0 {
		t.Skip("none of CAMUS_TEST_S3_WORM, CAMUS_TEST_AZURE_WORM and CAMUS_TEST_GCS_WORM is set")
	}
	for kind, bucket := range kinds {
		t.Run(kind, func(t *testing.T) {
			if err := bucket.CheckRetention(t.Context()); err != nil {
				t.Fatal(err)
			}
			until := time.Now().Add(time.Minute)
			retains(t, bucket, until)
			later := until.Add(time.Minute).Truncate(time.Second)
			if err := bucket.ExtendRetention(t.Context(), "blocks/1", later); err != nil {
				t.Fatal(err)
			}
			if info, err := bucket.Head(t.Context(), "blocks/1"); err != nil || !info.RetainedUntil.Equal(later) {
				t.Errorf("head after extending to %v: %+v %v", later, info, err)
			}
			holds(t, bucket, until)
		})
	}
}

// retains creates an object in bucket, retained until the time given, and finds it there.
func retains(t *testing.T, bucket objectstore.Retaining, until time.Time) {
	t.Helper()
	ctx := t.Context()
	if err := bucket.CreateRetained(ctx, "blocks/1", []byte("one"), until, false); err != nil {
		t.Fatal(err)
	}
	if err := bucket.CreateRetained(ctx, "blocks/1", []byte("two"), until, false); !errors.Is(err,
		objectstore.ErrExists) {
		t.Errorf("retained twice: %v", err)
	}
	if read, err := bucket.Get(ctx, "blocks/1"); err != nil || string(read.Data) != "one" {
		t.Errorf("read: %+v %v", read, err)
	}
}

// holds creates an object in bucket under a legal hold, retained until the time given, finds it held, lifts the hold,
// and puts it on the object of retains and lifts it again.
func holds(t *testing.T, bucket objectstore.Retaining, until time.Time) {
	t.Helper()
	ctx := t.Context()
	if err := bucket.CreateRetained(ctx, "blocks/2", []byte("two"), until, true); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"blocks/2", "blocks/1"} {
		if err := bucket.Hold(ctx, key, true); err != nil {
			t.Fatal(err)
		}
		if info, err := bucket.Head(ctx, key); err != nil || !info.Held {
			t.Errorf("%s held: %+v %v", key, info, err)
		}
		if err := bucket.Hold(ctx, key, false); err != nil {
			t.Fatal(err)
		}
		if info, err := bucket.Head(ctx, key); err != nil || info.Held {
			t.Errorf("%s lifted: %+v %v", key, info, err)
		}
	}
}
