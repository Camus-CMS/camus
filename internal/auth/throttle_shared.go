package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
)

// SharedAttempts keeps the counts of a Throttle (see Throttle.Share) where several servers see them: in a store they
// all share, as the live servers of a site share the store of its visitor accounts. Every count is an object of its
// own below throttle/, named by a hash of what it counts, so that the store does not show names and addresses at a
// glance:
//
//	throttle/pair/<hash>     a name and an address
//	throttle/ip/<hash>       an address
//	throttle/account/<hash>  a name
//
// An object holds what the memory of a Throttle holds: how many failed attempts since when, how many are being checked
// (see Throttle.Try), and until when the count is locked. It is changed under its lock (objectstore.Bucket.Lock), so
// that two servers counting at once lose nothing. What nobody changed for longer than the window and the lock together
// is thrown away now and then.
//
// It keeps the stamps of forms that may be sent only once as well (Spend), in a directory for every hour in which
// stamps expire, thrown away whole once that hour has passed:
//
//	throttle/stamps/<hour>/<hash>
type SharedAttempts struct {
	bucket objectstore.Bucket

	mu                        sync.Mutex
	lastSweep, lastStampSweep time.Time
}

// NewSharedAttempts keeps the counts and the stamps in bucket, below throttle/.
func NewSharedAttempts(bucket objectstore.Bucket) *SharedAttempts {
	return &SharedAttempts{bucket: bucket}
}

const (
	sharedDir = "throttle"
	stampsDir = sharedDir + "/stamps"
)

// sharedCount is the object of a count.
type sharedCount struct {
	N         int       `json:"n"`
	First     time.Time `json:"first"`
	Until     time.Time `json:"until"`
	Checking  int       `json:"checking,omitempty"`
	CheckedAt time.Time `json:"checked_at,omitzero"`
}

func hashed(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func (s *SharedAttempts) name(kind, key string) string {
	return sharedDir + "/" + kind + "/" + hashed(key)
}

func (s *SharedAttempts) read(ctx context.Context, name string) (attempts, error) {
	object, err := s.bucket.Get(ctx, name)
	if errors.Is(err, objectstore.ErrNotFound) {
		return attempts{}, nil
	}
	if err != nil {
		return attempts{}, err
	}
	var count sharedCount
	if err := json.Unmarshal(object.Data, &count); err != nil {
		return attempts{}, fmt.Errorf("%s: %w", name, err)
	}
	return attempts{
		n: count.N, first: count.First, until: count.Until, checking: count.Checking, checkedAt: count.CheckedAt,
	}, nil
}

// until says until when a count is locked (before now, or zero: it is not).
func (s *SharedAttempts) until(ctx context.Context, kind, key string) (time.Time, error) {
	tries, err := s.read(ctx, s.name(kind, key))
	return tries.until, err
}

// fail counts a failed attempt as the memory of a Throttle does (attempts.bump), and says until when the count is
// locked.
func (s *SharedAttempts) fail(
	ctx context.Context, now time.Time, window, lockFor time.Duration, kind, key string, limit int,
) (time.Time, error) {
	s.sweep(ctx, now, window+lockFor)
	tries, err := s.change(ctx, kind, key, func(tries *attempts) bool {
		tries.bump(now, window, lockFor, limit)
		return true
	})
	return tries.until, err
}

// take takes room for an attempt before it is checked, as the memory of a Throttle does (attempts.take): the count,
// and how long to wait where there is none.
func (s *SharedAttempts) take(
	ctx context.Context, now time.Time, window, lockFor time.Duration, kind, key string, limit int,
) (attempts, time.Duration, error) {
	s.sweep(ctx, now, window+lockFor)
	var wait time.Duration
	tries, err := s.change(ctx, kind, key, func(tries *attempts) bool {
		wait = tries.take(now, window, limit)
		return wait == 0
	})
	return tries, wait, err
}

// end ends an attempt that took room at when, as the memory of a Throttle does (attempts.end).
func (s *SharedAttempts) end(
	ctx context.Context, now, at time.Time, window, lockFor time.Duration, kind, key string, limit int, failed bool,
) (attempts, error) {
	return s.change(ctx, kind, key, func(tries *attempts) bool {
		tries.end(now, at, window, lockFor, limit, failed)
		return true
	})
}

// change changes a count under its lock, so that two servers counting at once lose nothing, and writes it where
// change says so.
func (s *SharedAttempts) change(ctx context.Context, kind, key string, change func(*attempts) bool) (attempts, error) {
	name := s.name(kind, key)
	unlock, err := s.bucket.Lock(ctx, name)
	if err != nil {
		return attempts{}, err
	}
	defer unlock()
	tries, err := s.read(ctx, name)
	if err != nil || !change(&tries) {
		return tries, err
	}
	data, err := json.Marshal(sharedCount{
		N: tries.n, First: tries.first, Until: tries.until, Checking: tries.checking, CheckedAt: tries.checkedAt,
	})
	if err != nil {
		return attempts{}, err
	}
	return tries, s.bucket.Put(ctx, name, data)
}

// forget throws a count away.
func (s *SharedAttempts) forget(ctx context.Context, kind, key string) error {
	return s.bucket.Delete(ctx, s.name(kind, key))
}

// sweep throws away the counts nobody changed for longer than age, at most once in age (and at the start).
func (s *SharedAttempts) sweep(ctx context.Context, now time.Time, age time.Duration) {
	s.mu.Lock()
	if now.Sub(s.lastSweep) < age {
		s.mu.Unlock()
		return
	}
	s.lastSweep = now
	s.mu.Unlock()
	for _, kind := range []string{countPair, countIP, countAccount} {
		dir := sharedDir + "/" + kind
		entries, err := s.bucket.List(ctx, dir)
		if err != nil {
			slog.Default().Warn("the old counts of the sign-in limits could not be listed", "dir", dir, "err", err)
			return
		}
		for _, entry := range entries {
			if entry.Dir || now.Sub(entry.ModTime) <= age {
				continue
			}
			if err := s.bucket.Delete(ctx, dir+"/"+entry.Name); err != nil {
				slog.Default().Warn("an old count of the sign-in limits could not be removed",
					"key", dir+"/"+entry.Name, "err", err)
				return
			}
		}
	}
}

// Spend marks a stamp as used until it expires, for every server that shares the store: false, it was used before.
// After until the stamp must count as expired wherever it is checked; Spend forgets it then.
func (s *SharedAttempts) Spend(ctx context.Context, now time.Time, stamp string, until time.Time) (bool, error) {
	s.sweepStamps(ctx, now)
	hour := until.Unix() / 3600
	err := s.bucket.Create(ctx, fmt.Sprintf("%s/%d/%s", stampsDir, hour, hashed(stamp)),
		[]byte(until.UTC().Format(time.RFC3339)))
	if errors.Is(err, objectstore.ErrExists) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// sweepStamps throws away the directories of the hours that have passed, at most once an hour (and at the start).
func (s *SharedAttempts) sweepStamps(ctx context.Context, now time.Time) {
	s.mu.Lock()
	if now.Sub(s.lastStampSweep) < time.Hour {
		s.mu.Unlock()
		return
	}
	s.lastStampSweep = now
	s.mu.Unlock()
	entries, err := s.bucket.List(ctx, stampsDir)
	if err != nil {
		slog.Default().Warn("the old stamps of the forms could not be listed", "err", err)
		return
	}
	for _, entry := range entries {
		hour, err := strconv.ParseInt(entry.Name, 10, 64)
		if !entry.Dir || err != nil || now.Unix() < (hour+1)*3600 {
			continue
		}
		if err := s.bucket.DeleteAll(ctx, stampsDir+"/"+entry.Name); err != nil {
			slog.Default().Warn("old stamps of the forms could not be removed", "hour", entry.Name, "err", err)
			return
		}
	}
}
