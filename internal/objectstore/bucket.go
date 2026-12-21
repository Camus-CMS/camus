// Package objectstore keeps the small files of the stores the live servers share with the editorial server (the
// accounts of the visitors and their subscriptions, the statistics of the search) under keys, in a directory or in a
// bucket of an object storage service, S3, Azure Blob Storage or Google Cloud Storage (Bucket). A key is a path of
// segments separated by "/" ("sites/demo/accounts/<id>.json"), relative to the directory or to the prefix of the
// bucket.
//
// The stores rely on a few guarantees that all keep: a write replaces an object whole, so a reader sees the old one or
// the new one; Create makes an object only where none is (the claim of an e-mail address, the first subscription); Lock
// serializes the changes of an object between every process that shares the storage. A directory keeps them with a
// rename, a hard link and a lock file (it suits a volume several servers mount, NFS included); a bucket with
// conditional writes (If-None-Match, If-Match, or the generations of Google), which AWS, the usual S3-compatible
// servers (MinIO, Ceph, Cloudflare R2), Azure and Google know.
//
// A bucket can do more than a Bucket (Remote: ranges, large objects, the age of an object); the release store of
// package publish and the storages of the editorial server use that.
package objectstore

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Errors of a Bucket.
var (
	ErrNotFound = errors.New("object not found")
	ErrExists   = errors.New("object exists")
	// ErrChanged: Replace found another version of the object than the one it was given (or none).
	ErrChanged = errors.New("object changed meanwhile")
)

// Object is an object as Get read it.
type Object struct {
	Data []byte
	// Version changes with every write that changes the object (the ETag of a bucket, a hash of the content in a
	// directory); Replace takes it.
	Version string
	ModTime time.Time
}

// Entry is an object or a "directory" (a prefix that holds objects) of a List.
type Entry struct {
	Name    string // the last segment of the key
	Dir     bool
	Size    int64
	ModTime time.Time
}

// Bucket keeps objects under keys (see the top of this file).
type Bucket interface {
	// Get reads an object (ErrNotFound: there is none).
	Get(ctx context.Context, key string) (*Object, error)
	// Put writes an object whole, in place of any there was.
	Put(ctx context.Context, key string, data []byte) error
	// Create writes an object only where there is none (ErrExists: there is one).
	Create(ctx context.Context, key string, data []byte) error
	// Replace writes an object only if it is still the version read (ErrChanged otherwise). Atomic in a bucket; in a
	// directory only under Lock, which every caller that replaces holds.
	Replace(ctx context.Context, key string, data []byte, version string) error
	// Delete removes an object; one that is not there is no error.
	Delete(ctx context.Context, key string) error
	// DeleteAll removes every object below dir.
	DeleteAll(ctx context.Context, dir string) error
	// List names what lies directly in dir (objects and directories), sorted by name; a dir that holds nothing has
	// nothing.
	List(ctx context.Context, dir string) ([]Entry, error)
	// Lock takes the lock of the object at key for the changes of one process at a time, waiting up to a few seconds;
	// a lock left behind by a process that stopped halfway is taken over once it is older than StaleLock. The function
	// returned gives it up.
	Lock(ctx context.Context, key string) (func(), error)
}

// StaleLock is how old a lock (and the claim of an address in package visitor) must be before it counts as left behind
// by a server that stopped halfway.
const StaleLock = 30 * time.Second

// lockWait is how long Lock waits for a lock another process holds.
const lockWait = 5 * time.Second

// ErrLocked says that Lock waited in vain.
var ErrLocked = errors.New("the object is locked by another process")

// checkKey refuses a key that is no relative path of plain segments.
func checkKey(key string) error {
	if key == "" || strings.HasPrefix(key, "/") || strings.HasSuffix(key, "/") || strings.Contains(key, `\`) {
		return fmt.Errorf("invalid key %q", key)
	}
	for _, segment := range strings.Split(key, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("invalid key %q", key)
		}
	}
	return nil
}

// checkDir is checkKey for a directory, where "" is the top.
func checkDir(dir string) error {
	if dir == "" {
		return nil
	}
	return checkKey(dir)
}

// The services a bucket may lie in (Location.Service), named as the scheme of its location.
const (
	// ServiceS3 is S3, or a server that speaks its protocol: s3://bucket/prefix (see S3Options).
	ServiceS3 = "s3"
	// ServiceAzure is Azure Blob Storage: azblob://container/prefix in the storage account of AzureOptions, or
	// azblob://container@account/prefix in the account it names.
	ServiceAzure = "azblob"
	// ServiceGCS is Google Cloud Storage: gs://bucket/prefix (see GCSOptions).
	ServiceGCS = "gs"
)

// Location is where a store lies: a directory, or a bucket of a service with a prefix (s3://bucket/prefix,
// azblob://container/prefix, azblob://container@account/prefix, gs://bucket/prefix).
type Location struct {
	Dir     string // the directory, when it is no bucket
	Service string // ServiceS3, ServiceAzure or ServiceGCS; "" for a directory
	Bucket  string // the bucket, or the container of Azure
	Account string // the storage account of Azure the location names; "" for that of AzureOptions
	Prefix  string // without a slash at either end; "" for the whole bucket
}

// IsBucket says whether the location is a bucket.
func (l Location) IsBucket() bool { return l.Service != "" }

func (l Location) String() string {
	if !l.IsBucket() {
		return l.Dir
	}
	bucket := l.Bucket
	if l.Account != "" {
		bucket += "@" + l.Account
	}
	if l.Prefix == "" {
		return l.Service + "://" + bucket
	}
	return l.Service + "://" + bucket + "/" + l.Prefix
}

// azureAccount is the name of a storage account of Azure: 3 to 24 small letters and digits.
var azureAccount = regexp.MustCompile(`^[a-z0-9]{3,24}$`)

// ParseLocation reads where a store lies: "s3://bucket/prefix", "azblob://container/prefix",
// "azblob://container@account/prefix" or "gs://bucket/prefix" for a bucket, anything else without "://" is a
// directory.
func ParseLocation(text string) (Location, error) {
	service, rest, ok := strings.Cut(text, "://")
	if !ok {
		return Location{Dir: text}, nil
	}
	if service != ServiceS3 && service != ServiceAzure && service != ServiceGCS {
		return Location{}, fmt.Errorf("%q: Camus knows buckets of s3://, azblob:// and gs://, and directories", text)
	}
	bucket, prefix, _ := strings.Cut(rest, "/")
	prefix = strings.Trim(prefix, "/")
	account := ""
	if service == ServiceAzure {
		var named bool
		if bucket, account, named = strings.Cut(bucket, "@"); named && !azureAccount.MatchString(account) {
			return Location{}, fmt.Errorf("%q: %q is no name of a storage account (3 to 24 small letters and digits)",
				text, account)
		}
	} else if strings.Contains(bucket, "@") {
		return Location{}, fmt.Errorf("%q: only a container of Azure names an account (azblob://container@account)",
			text)
	}
	if bucket == "" {
		return Location{}, fmt.Errorf("%q names no bucket (%s://bucket/prefix)", text, service)
	}
	if prefix != "" {
		if err := checkKey(prefix); err != nil {
			return Location{}, fmt.Errorf("%q: the prefix is no plain path", text)
		}
	}
	return Location{Service: service, Bucket: bucket, Account: account, Prefix: prefix}, nil
}

// IsBucket says whether text names a bucket (s3://…, azblob://…, gs://…) rather than a directory.
func IsBucket(text string) bool {
	location, err := ParseLocation(text)
	return err == nil && location.IsBucket()
}
