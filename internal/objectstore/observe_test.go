package objectstore_test

import (
	"context"
	"errors"
	"os"
	"strconv"
	"sync/atomic"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/objectstore/s3test"
)

// The instruments of the package report to the provider set first, so the tests set it once for all.
var metrics = sdkmetric.NewManualReader()

func TestMain(m *testing.M) {
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(metrics)))
	os.Exit(m.Run())
}

// stores counts the stores the tests name: the counts of the provider outlast a test, so a test that runs again in the
// same process (go test -count) names a store of its own.
var stores atomic.Int64

// storeName is a name of a store that no test has measured yet.
func storeName(prefix string) string { return prefix + "-" + strconv.FormatInt(stores.Add(1), 10) }

// operations is how many operations camus.store.duration counted for the store, by operation and result.
func operations(t *testing.T, store string) map[[2]string]uint64 {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := metrics.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	out := map[[2]string]uint64{}
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			histogram, ok := m.Data.(metricdata.Histogram[float64])
			if !ok || m.Name != "camus.store.duration" {
				continue
			}
			for _, point := range histogram.DataPoints {
				if name, _ := point.Attributes.Value("camus.store"); name.AsString() != store {
					continue
				}
				operation, _ := point.Attributes.Value("camus.store.operation")
				result, _ := point.Attributes.Value("camus.store.result")
				out[[2]string{operation.AsString(), result.AsString()}] += point.Count
			}
		}
	}
	return out
}

// failing is a store whose writes fail.
type failing struct{ objectstore.Bucket }

func (failing) Put(context.Context, string, []byte) error { return errors.New("disk full") }

// Every operation on a store counts, by its result: the answers of a store (no object, one there already) are no
// failure, an error is.
func TestOperationsOnAStoreAreMeasured(t *testing.T) {
	ctx := t.Context()
	dir, err := objectstore.NewDir(t.TempDir(), objectstore.Private)
	if err != nil {
		t.Fatal(err)
	}
	name := storeName("visitors")
	store := objectstore.Observe(failing{dir}, name, objectstore.ServiceDir)
	if _, err := store.Get(ctx, "a.json"); !errors.Is(err, objectstore.ErrNotFound) {
		t.Fatalf("get: %v", err)
	}
	if err := store.Create(ctx, "a.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, "a.json", []byte("{}")); !errors.Is(err, objectstore.ErrExists) {
		t.Fatalf("create again: %v", err)
	}
	if err := store.Put(ctx, "a.json", []byte("{}")); err == nil {
		t.Fatal("the put of the failing store succeeded")
	}
	got := operations(t, name)
	want := map[[2]string]uint64{{"get", "ok"}: 1, {"create", "ok"}: 2, {"put", "failed"}: 1}
	for key, n := range want {
		if got[key] != n {
			t.Errorf("%v: %d, want %d (all: %v)", key, got[key], n, got)
		}
	}

	var attrs attribute.Set
	var data metricdata.ResourceMetrics
	_ = metrics.Collect(ctx, &data)
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			if histogram, ok := m.Data.(metricdata.Histogram[float64]); ok && m.Name == "camus.store.duration" {
				attrs = histogram.DataPoints[0].Attributes
			}
		}
	}
	if service, _ := attrs.Value("camus.store.service"); service.AsString() == "" {
		t.Errorf("the service is named: %v", attrs)
	}
}

// A bucket of a service stays one that retains objects, and a walk that its function stops is no failure.
func TestABucketMeasuredStaysWhatItIs(t *testing.T) {
	ctx := t.Context()
	server := s3test.New(t)
	name := storeName("releases")
	remote := objectstore.ObserveRemote(server.Client(t, 5).Bucket("camus", "releases"), name, objectstore.ServiceS3)
	if _, ok := remote.(objectstore.Retaining); !ok {
		t.Error("the bucket no longer retains")
	}
	if remote.String() != "s3://camus/releases" {
		t.Errorf("location: %s", remote)
	}
	for _, key := range []string{"a", "b"} {
		if err := remote.Put(ctx, key, []byte(key)); err != nil {
			t.Fatal(err)
		}
	}
	stop := errors.New("enough")
	err := remote.Walk(ctx, "", func(string, objectstore.Info) error { return stop })
	if !errors.Is(err, stop) {
		t.Fatalf("walk: %v", err)
	}
	if got := operations(t, name); got[[2]string{"walk", "ok"}] != 1 || got[[2]string{"put", "ok"}] != 2 {
		t.Errorf("operations: %v", got)
	}
}
