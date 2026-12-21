package leader

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/camus-cms/camus/internal/objectstore"
)

// What keeping the lease can find.
var (
	errNoLease = errors.New("there is no lease yet")
	// errTaken: another replica wrote the lease since it was read (or made it first).
	errTaken = errors.New("another replica wrote the lease meanwhile")
)

// keeper keeps the lease: in Kubernetes as a Lease, in a bucket as an object. Each write names the version it read
// (Metadata.ResourceVersion), so that of two replicas writing at once one gets errTaken. create and write return the
// lease as written; its version may be missing (see bucketKeeper), as every write reads the lease first (see
// Elector.try) and none takes the version of one written.
type keeper interface {
	read(ctx context.Context) (lease, error)
	create(ctx context.Context, created lease) (lease, error)
	write(ctx context.Context, next lease) (lease, error)
}

// clusterKeeper keeps the lease as a Lease of Kubernetes.
type clusterKeeper struct {
	cluster *Cluster
	name    string
}

func (k clusterKeeper) read(ctx context.Context) (lease, error) {
	var current lease
	err := k.cluster.do(ctx, http.MethodGet, k.cluster.path("coordination.k8s.io/v1", "leases", k.name), nil, &current)
	if isStatus(err, http.StatusNotFound) {
		return lease{}, errNoLease
	}
	return current, err
}

func (k clusterKeeper) create(ctx context.Context, created lease) (lease, error) {
	var current lease
	err := k.cluster.do(ctx, http.MethodPost, k.cluster.path("coordination.k8s.io/v1", "leases", ""), created, &current)
	if isStatus(err, http.StatusConflict) {
		return lease{}, errTaken
	}
	return current, err
}

func (k clusterKeeper) write(ctx context.Context, next lease) (lease, error) {
	var current lease
	err := k.cluster.do(ctx, http.MethodPut, k.cluster.path("coordination.k8s.io/v1", "leases", k.name), next, &current)
	if isStatus(err, http.StatusConflict) {
		return lease{}, errTaken
	}
	return current, err
}

// leaseKey is the object of the lease below the place of editorial.leader.lease.
const leaseKey = "lease.json"

// bucketKeeper keeps the lease as an object in a bucket, written with the conditional writes of the bucket (see
// objectstore.Bucket): Create where there is none, Replace with the version read. A write returns the lease as
// written, without the version the bucket gave it: nothing needs it, and reading it once more would double the reads of
// a leader, which renews the lease every few seconds while it leads, idle or not, and a bucket bills every read.
type bucketKeeper struct {
	bucket objectstore.Bucket
}

func (k bucketKeeper) read(ctx context.Context) (lease, error) {
	object, err := k.bucket.Get(ctx, leaseKey)
	if errors.Is(err, objectstore.ErrNotFound) {
		return lease{}, errNoLease
	}
	if err != nil {
		return lease{}, err
	}
	var current lease
	if err := json.Unmarshal(object.Data, &current); err != nil {
		return lease{}, err
	}
	current.Metadata.ResourceVersion = object.Version
	return current, nil
}

func (k bucketKeeper) create(ctx context.Context, created lease) (lease, error) {
	data, err := json.Marshal(created)
	if err != nil {
		return lease{}, err
	}
	if err := k.bucket.Create(ctx, leaseKey, data); errors.Is(err, objectstore.ErrExists) {
		return lease{}, errTaken
	} else if err != nil {
		return lease{}, err
	}
	return created, nil
}

func (k bucketKeeper) write(ctx context.Context, next lease) (lease, error) {
	version := next.Metadata.ResourceVersion
	next.Metadata.ResourceVersion = ""
	data, err := json.Marshal(next)
	if err != nil {
		return lease{}, err
	}
	err = k.bucket.Replace(ctx, leaseKey, data, version)
	if errors.Is(err, objectstore.ErrChanged) || errors.Is(err, objectstore.ErrNotFound) {
		return lease{}, errTaken
	}
	if err != nil {
		return lease{}, err
	}
	return next, nil
}
