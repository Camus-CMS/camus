package objectstore

import (
	"context"
	"errors"
	"io"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/telemetry"
)

// What the stores tell (see package telemetry): how long every operation on a store took, and whether it failed. A slow
// or failing bucket shows so of its own, not only in slow pages and failed publications.
var operationDuration = telemetry.Must(otel.Meter("github.com/camus-cms/camus/internal/objectstore").Float64Histogram(
	"camus.store.duration",
	metric.WithUnit("s"),
	metric.WithDescription("How long an operation on a store took, by store (releases, visitors, drafts …), service "+
		"(s3, azblob, gs, dir), operation (get, put, list …) and result (ok; failed: an error, not an answer such as "+
		"\"not found\"). Its count is the number of operations."),
	metric.WithExplicitBucketBoundaries(0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30)))

// ServiceDir is the service of a store in a directory, for camus.store.duration.
const ServiceDir = "dir"

// Observe measures the operations on a store for camus.store.duration: name is the store (its key in the configuration,
// visitors say), service where it lies (ServiceS3, ServiceAzure, ServiceGCS, ServiceDir).
func Observe(bucket Bucket, name, service string) Bucket {
	return &observed{bucket: bucket, attrs: storeAttrs(name, service)}
}

// ObserveRemote is Observe for a bucket of a service: what it can do beyond a Bucket is measured as well, and one that
// retains objects (Retaining) stays one.
func ObserveRemote(remote Remote, name, service string) Remote {
	o := observedRemote{observed: observed{bucket: remote, attrs: storeAttrs(name, service)}, remote: remote}
	if retaining, ok := remote.(Retaining); ok {
		return &observedRetaining{observedRemote: o, retaining: retaining}
	}
	return &o
}

func storeAttrs(name, service string) []attribute.KeyValue {
	return []attribute.KeyValue{attribute.String("camus.store", name), attribute.String("camus.store.service", service)}
}

// The results of an operation (camus.store.result).
const (
	resultOK     = "ok"
	resultFailed = "failed"
)

// result is the result of an operation that ended with err: the answers of a store (there is no object, there is one,
// it changed meanwhile) and a request given up by its caller are no failure of the store.
func result(err error) string {
	switch {
	case err == nil, errors.Is(err, ErrNotFound), errors.Is(err, ErrExists), errors.Is(err, ErrChanged),
		errors.Is(err, context.Canceled):
		return resultOK
	}
	return resultFailed
}

type observed struct {
	bucket Bucket
	attrs  []attribute.KeyValue
}

// measure records an operation begun at start that ended with err.
func (o *observed) measure(ctx context.Context, operation string, start time.Time, err error) {
	attrs := append(o.attrs[:len(o.attrs):len(o.attrs)],
		attribute.String("camus.store.operation", operation), attribute.String("camus.store.result", result(err)))
	operationDuration.Record(context.WithoutCancel(ctx), time.Since(start).Seconds(), metric.WithAttributes(attrs...))
}

func (o *observed) Get(ctx context.Context, key string) (*Object, error) {
	start := time.Now()
	object, err := o.bucket.Get(ctx, key)
	o.measure(ctx, "get", start, err)
	return object, err
}

func (o *observed) Put(ctx context.Context, key string, data []byte) error {
	start := time.Now()
	err := o.bucket.Put(ctx, key, data)
	o.measure(ctx, "put", start, err)
	return err
}

func (o *observed) Create(ctx context.Context, key string, data []byte) error {
	start := time.Now()
	err := o.bucket.Create(ctx, key, data)
	o.measure(ctx, "create", start, err)
	return err
}

func (o *observed) Replace(ctx context.Context, key string, data []byte, version string) error {
	start := time.Now()
	err := o.bucket.Replace(ctx, key, data, version)
	o.measure(ctx, "replace", start, err)
	return err
}

func (o *observed) Delete(ctx context.Context, key string) error {
	start := time.Now()
	err := o.bucket.Delete(ctx, key)
	o.measure(ctx, "delete", start, err)
	return err
}

func (o *observed) DeleteAll(ctx context.Context, dir string) error {
	start := time.Now()
	err := o.bucket.DeleteAll(ctx, dir)
	o.measure(ctx, "delete_all", start, err)
	return err
}

func (o *observed) List(ctx context.Context, dir string) ([]Entry, error) {
	start := time.Now()
	entries, err := o.bucket.List(ctx, dir)
	o.measure(ctx, "list", start, err)
	return entries, err
}

// Lock counts the wait for a lock another process holds as well.
func (o *observed) Lock(ctx context.Context, key string) (func(), error) {
	start := time.Now()
	unlock, err := o.bucket.Lock(ctx, key)
	o.measure(ctx, "lock", start, err)
	return unlock, err
}

type observedRemote struct {
	observed
	remote Remote
}

func (o *observedRemote) String() string { return o.remote.String() }

func (o *observedRemote) GetChanged(ctx context.Context, key, version string) (*Object, error) {
	start := time.Now()
	object, err := o.remote.GetChanged(ctx, key, version)
	o.measure(ctx, "get_changed", start, err)
	return object, err
}

func (o *observedRemote) Head(ctx context.Context, key string) (*Info, error) {
	start := time.Now()
	info, err := o.remote.Head(ctx, key)
	o.measure(ctx, "head", start, err)
	return info, err
}

func (o *observedRemote) Touch(ctx context.Context, key string, size int64) error {
	start := time.Now()
	err := o.remote.Touch(ctx, key, size)
	o.measure(ctx, "touch", start, err)
	return err
}

func (o *observedRemote) Write(
	ctx context.Context, key string, file io.ReaderAt, size int64, match string,
) (*Info, error) {
	start := time.Now()
	info, err := o.remote.Write(ctx, key, file, size, match)
	o.measure(ctx, "write", start, err)
	return info, err
}

// Open counts until the object is open; what is read of it later is not measured.
func (o *observedRemote) Open(ctx context.Context, key string) (Reader, error) {
	start := time.Now()
	reader, err := o.remote.Open(ctx, key)
	o.measure(ctx, "open", start, err)
	return reader, err
}

// Walk counts the whole walk, what fn does included; an error of fn is none of the store.
func (o *observedRemote) Walk(ctx context.Context, dir string, fn func(string, Info) error) error {
	start := time.Now()
	var stopped error
	err := o.remote.Walk(ctx, dir, func(key string, info Info) error {
		stopped = fn(key, info)
		return stopped
	})
	measured := err
	if stopped != nil && errors.Is(err, stopped) {
		measured = nil
	}
	o.measure(ctx, "walk", start, measured)
	return err
}

type observedRetaining struct {
	observedRemote
	retaining Retaining
}

func (o *observedRetaining) CheckRetention(ctx context.Context) error {
	start := time.Now()
	err := o.retaining.CheckRetention(ctx)
	o.measure(ctx, "check_retention", start, err)
	return err
}

func (o *observedRetaining) CreateRetained(
	ctx context.Context, key string, data []byte, until time.Time, held bool,
) error {
	start := time.Now()
	err := o.retaining.CreateRetained(ctx, key, data, until, held)
	o.measure(ctx, "create_retained", start, err)
	return err
}

func (o *observedRetaining) ExtendRetention(ctx context.Context, key string, until time.Time) error {
	start := time.Now()
	err := o.retaining.ExtendRetention(ctx, key, until)
	o.measure(ctx, "extend_retention", start, err)
	return err
}

func (o *observedRetaining) Hold(ctx context.Context, key string, held bool) error {
	start := time.Now()
	err := o.retaining.Hold(ctx, key, held)
	o.measure(ctx, "hold", start, err)
	return err
}

var (
	_ Bucket    = (*observed)(nil)
	_ Remote    = (*observedRemote)(nil)
	_ Retaining = (*observedRetaining)(nil)
)
