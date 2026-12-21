package auth

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
)

// The files of the user management (users.json, sessions.json) lie in a directory (Config.Dir) or in a bucket
// (Config.Bucket: authz.local.dir s3://…, azblob://… or gs://…), beside the session key. A change made elsewhere (a
// "camus user …" in the terminal, another server) shows in a directory at once, by the time and size of the file; a
// bucket is asked at most once every bucketRefresh whether the object changed, by a request that sends nothing back
// when it did not. A file is written whole, under the lock of its key, and only if it is still the version read: in a
// bucket the conditional write keeps two servers from writing over each other, even should a lock fail them.

// bucketRefresh is how often a file in a bucket is asked whether it changed.
const bucketRefresh = time.Second

// bucketTimeout is how long a request to the bucket of a file may take.
const bucketTimeout = 10 * time.Second

// storeFile is a file of the user management in its directory or bucket (see the top of the file).
type storeFile struct {
	bucket objectstore.Bucket
	remote objectstore.Remote // the bucket, if it is one; nil: a directory
	key    string
	path   string // a directory: the file
	now    func() time.Time

	version string    // of the content read last; "": there was none
	stamp   fileStamp // a directory: time and size of the file read last
	checked time.Time // a bucket: when it was asked last
}

type fileStamp struct {
	mod  time.Time
	size int64
}

// dirFile is the file key of the directory dir, which it makes if need be (readable by the owner only).
func dirFile(dir, key string) (*storeFile, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	bucket, err := objectstore.NewDir(dir, objectstore.Private)
	if err != nil {
		return nil, err
	}
	return &storeFile{bucket: bucket, key: key, path: filepath.Join(bucket.Path(), key), now: time.Now}, nil
}

// bucketFile is the object key of the bucket; now tells when it was asked last.
func bucketFile(remote objectstore.Remote, key string, now func() time.Time) *storeFile {
	return &storeFile{bucket: remote, remote: remote, key: key, now: now}
}

// String names the file in messages: its path, or its key in the bucket.
func (f *storeFile) String() string {
	if f.remote != nil {
		return f.remote.String() + "/" + f.key
	}
	return f.path
}

// read reads the file afresh: its content, nil where there is none.
func (f *storeFile) read() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), bucketTimeout)
	defer cancel()
	object, err := f.bucket.Get(ctx, f.key)
	if errors.Is(err, objectstore.ErrNotFound) {
		f.version, f.stamp, f.checked = "", fileStamp{}, f.now()
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f, err)
	}
	f.version, f.stamp, f.checked = object.Version, fileStamp{object.ModTime, int64(len(object.Data))}, f.now()
	return object.Data, nil
}

// changed reads the file again if it changed since it was read last: changed says whether it did, data is its content
// then (nil: it is gone). A file that cannot be read now counts as unchanged: what was read last stays.
func (f *storeFile) changed() (data []byte, changed bool) {
	if f.remote == nil {
		info, err := os.Stat(f.path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			gone := f.version != ""
			f.version, f.stamp = "", fileStamp{}
			return nil, gone
		case err != nil || (info.ModTime().Equal(f.stamp.mod) && info.Size() == f.stamp.size):
			return nil, false
		}
		data, err := f.read()
		return data, err == nil
	}
	if f.now().Sub(f.checked) < bucketRefresh {
		return nil, false
	}
	f.checked = f.now()
	ctx, cancel := context.WithTimeout(context.Background(), bucketTimeout)
	defer cancel()
	object, err := f.remote.GetChanged(ctx, f.key, f.version)
	switch {
	case errors.Is(err, objectstore.ErrNotFound):
		gone := f.version != ""
		f.version = ""
		return nil, gone
	case err != nil || object == nil || object.Version == f.version:
		return nil, false
	}
	f.version = object.Version
	return object.Data, true
}

// forget makes the next changed read the file whatever it holds (it could not be understood).
func (f *storeFile) forget() { f.version, f.stamp, f.checked = "", fileStamp{}, time.Time{} }

// lock takes the lock of the file, for the changes of one process at a time; what names the file in a message.
func (f *storeFile) lock(what string) (func(), error) {
	unlock, err := f.bucket.Lock(context.Background(), f.key)
	if errors.Is(err, objectstore.ErrLocked) {
		return nil, fmt.Errorf("%s is locked by another process", what)
	}
	return unlock, err
}

// write writes data in place of the version read last (under the lock): where there was none, only if there still is
// none.
func (f *storeFile) write(data []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), bucketTimeout)
	defer cancel()
	var err error
	if f.version == "" {
		err = f.bucket.Create(ctx, f.key, data)
	} else {
		err = f.bucket.Replace(ctx, f.key, data, f.version)
	}
	if errors.Is(err, objectstore.ErrExists) || errors.Is(err, objectstore.ErrChanged) {
		return fmt.Errorf("%s: written by another process meanwhile, try again", f)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", f, err)
	}
	return nil
}
