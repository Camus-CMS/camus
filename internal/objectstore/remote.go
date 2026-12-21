package objectstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"
)

// Remote is a bucket of an object storage service (S3, Azure Blob Storage, Google Cloud Storage), below a prefix.
// Beyond a Bucket it reads ranges of an object (Open), writes large ones in parts and tells the version written
// (Write), tells the age of one (Head) and resets it (Touch), and walks every object below a directory (Walk).
type Remote interface {
	Bucket
	fmt.Stringer // the location (s3://bucket/prefix, azblob://container/prefix, gs://bucket/prefix)

	// GetChanged reads an object unless it is still the version given, and then returns nil: a server that asks for the
	// same object again and again (the pointer to the live release) is told that nothing changed, without the object.
	GetChanged(ctx context.Context, key, version string) (*Object, error)
	// Head tells the size, the age and the version of an object without reading it (ErrNotFound: there is none).
	Head(ctx context.Context, key string) (*Info, error)
	// Touch makes an object new again, so that its age begins anew (ErrNotFound: it is not there). size is its size,
	// which S3 needs to know whether it can copy the object in one request; an error for one too large may be answered
	// by writing the object anew.
	Touch(ctx context.Context, key string, size int64) error
	// Write writes the content of file (size bytes) to the key, in one request up to the part size, in parts beyond
	// it, if match holds: Always writes in any case, Absent only where there is no object (ErrExists otherwise), a
	// version only over that version of the object (ErrChanged otherwise, also where there is none). It tells the size,
	// the version and the time of the object written; the time is the server's own where the service does not answer
	// with it (S3), and a listing may tell it a little differently.
	Write(ctx context.Context, key string, file io.ReaderAt, size int64, match string) (*Info, error)
	// Open opens an object for reading, with seeking (the ranges of a video): it reads on from where it was, and asks
	// for the range from a new position only after a seek, of the same version of the object.
	Open(ctx context.Context, key string) (Reader, error)
	// Walk calls fn for every object below dir ("" for every object of the store), with its key in the store, its size,
	// the time it was written and its version (as Head tells it), in the order of the keys.
	Walk(ctx context.Context, dir string, fn func(key string, info Info) error) error
}

// The conditions of Remote.Write besides a version.
const (
	Always = ""  // write in any case
	Absent = "*" // write only where there is no object
)

// Reader reads an object of a Remote (see Remote.Open).
type Reader interface {
	io.ReadSeekCloser
	Size() int64        // the length of the object
	Version() string    // the version of the object (its ETag, its generation)
	ModTime() time.Time // when the object was written
}

// Info is what Head tells of an object (Walk and Write tell no retention).
type Info struct {
	Size    int64
	ModTime time.Time
	Version string
	// RetainedUntil is the end of the retention of the object in a bucket that retains (see Retaining); zero: none.
	RetainedUntil time.Time
	// Held: the object is under a legal hold (see Retaining.Hold).
	Held bool
}

// joinKey is the key in the bucket of a key of the store below prefix.
func joinKey(prefix, key string) (string, error) {
	if err := checkKey(key); err != nil {
		return "", err
	}
	if prefix == "" {
		return key, nil
	}
	return prefix + "/" + key, nil
}

// joinDir is the prefix in the bucket of what lies below dir of the store below prefix ("" for the top of the
// store).
func joinDir(prefix, dir string) (string, error) {
	if err := checkDir(dir); err != nil {
		return "", err
	}
	switch {
	case dir == "" && prefix == "":
		return "", nil
	case dir == "":
		return prefix + "/", nil
	case prefix == "":
		return dir + "/", nil
	}
	return prefix + "/" + dir + "/", nil
}

// lockRemote takes the lock object of the key (<key>.lock) in bucket, made with Create; one older than StaleLock is
// taken over with Replace, so that of two servers that find it left behind only one takes it.
func lockRemote(ctx context.Context, bucket Remote, key string) (func(), error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	lockKey := key + ".lock"
	token := make([]byte, 8)
	_, _ = rand.Read(token)
	mine := []byte(hex.EncodeToString(token))
	unlock := func() { _ = bucket.Delete(context.WithoutCancel(ctx), lockKey) }
	deadline := time.Now().Add(lockWait)
	for {
		err := bucket.Create(ctx, lockKey, mine)
		if err == nil {
			return unlock, nil
		}
		if !errors.Is(err, ErrExists) {
			return nil, err
		}
		held, err := bucket.Head(ctx, lockKey)
		switch {
		case errors.Is(err, ErrNotFound): // given up meanwhile
			continue
		case err != nil:
			return nil, err
		case time.Since(held.ModTime) > StaleLock:
			if err := bucket.Replace(ctx, lockKey, mine, held.Version); err == nil {
				return unlock, nil
			} else if !errors.Is(err, ErrChanged) {
				return nil, err
			}
			continue
		}
		if time.Now().After(deadline) {
			return nil, ErrLocked
		}
		if err := sleep(ctx, 25*time.Millisecond); err != nil {
			return nil, err
		}
	}
}
