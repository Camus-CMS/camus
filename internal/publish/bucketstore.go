package publish

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/cache"
	"github.com/camus-cms/camus/internal/objectstore"
)

// BucketStore keeps the releases in a bucket of S3 or a container of Azure (objectstore.Remote), laid out as FSStore
// lays out its directory:
//
//	blobs/ab/abcdef…      content-addressed file contents (immutable)
//	trees/ab/abcdef…      content-addressed directories (immutable)
//	releases/<id>.json    release metadata + hash of the root tree (immutable, created only where there is none)
//	preparing/<id>.json   the releases being prepared
//	activations.jsonl     the log of every switch of what is live
//	approvals.jsonl       the log of the requests for approval and what became of them
//	ACTIVE                the current pointer
//
// The live servers read it and the editorial server writes it, each through the network: no volume that several
// machines mount. A line is added to a log by writing the log anew on the condition that nobody wrote it in the
// meantime (If-Match), so two writers lose nothing. What never changes under its key (blobs, trees, the metadata of a
// release) is kept in memory within a budget, so that a live server asks the service once for a file it renders again
// after a switch; the pointer and the logs are asked for with their last version (If-None-Match), and the service sends
// them only when they changed.
type BucketStore struct {
	bucket objectstore.Remote
	// objects keeps blobs up to maxCached bytes and trees ("b/<hash>", "t/<hash>"), as they are stored.
	objects *cache.LRU[[]byte]

	mu       sync.Mutex
	releases map[string]Release             // the metadata of the releases read, by ID
	fresh    map[string]time.Time           // key → when this process wrote or touched the object (see stored)
	missing  map[string]time.Time           // key → when TouchBlob found the blob missing (see needed)
	versions map[string]*objectstore.Object // ACTIVE and the logs, as last read
	checked  checked                        // the blobs streamed, checked once for each version (see OpenBlob)
}

// maxCached is the size up to which a blob is kept in memory: pages, templates, pictures of a page; not videos.
const maxCached = 1 << 20

// freshFor is how long an object written or touched counts as young: the garbage collection deletes no object
// younger than its grace period (an hour, by default), so one that is reused within freshFor of its last write is
// neither asked for nor touched again. The grace period must be longer than freshFor plus the longest publish.
const freshFor = 5 * time.Minute

// NewBucketStore keeps the releases in bucket, with up to cacheBytes of its objects in memory (64 MiB if it is not
// positive).
func NewBucketStore(bucket objectstore.Remote, cacheBytes int64) *BucketStore {
	if cacheBytes <= 0 {
		cacheBytes = 64 << 20
	}
	return &BucketStore{
		bucket: bucket, objects: cache.NewBytes("releases", cacheBytes),
		releases: map[string]Release{}, fresh: map[string]time.Time{}, missing: map[string]time.Time{},
		versions: map[string]*objectstore.Object{},
	}
}

func objectKey(kind ObjectKind, hash string) (string, error) {
	if !hashRe.MatchString(hash) {
		return "", fmt.Errorf("invalid object hash %q", hash)
	}
	if kind != KindBlob && kind != KindTree {
		return "", fmt.Errorf("unknown object kind %q", kind)
	}
	return string(kind) + "/" + hash[:2] + "/" + hash, nil
}

// cacheKey is the key of an object in the memory.
func cacheKey(kind ObjectKind, hash string) string { return string(kind[:1]) + "/" + hash }

func hashOf(data []byte) string {
	checksum := sha256.Sum256(data)
	return hex.EncodeToString(checksum[:])
}

// stored reports whether the object is in the bucket, and makes it young again where it is older than freshFor (a copy
// onto itself), as FSStore does with every hit: a publish that reuses an object no release holds keeps the garbage
// collection from taking it away meanwhile. An object too large to be copied counts as missing and is written anew.
func (s *BucketStore) stored(ctx context.Context, key string) (bool, error) {
	s.mu.Lock()
	touched, ok := s.fresh[key]
	s.mu.Unlock()
	if ok && time.Since(touched) < freshFor {
		return true, nil
	}
	info, err := s.bucket.Head(ctx, key)
	if errors.Is(err, objectstore.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if time.Since(info.ModTime) > freshFor {
		if err := s.bucket.Touch(ctx, key, info.Size); err != nil {
			return false, nil // gone meanwhile, or too large to be copied: written anew, which makes it young as well
		}
		info.ModTime = time.Now()
	}
	s.markFresh(key, info.ModTime)
	return true, nil
}

func (s *BucketStore) markFresh(key string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fresh[key] = at
	if len(s.fresh) > 100_000 { // a full publish of a large site: forget the old ones
		for key, at := range s.fresh {
			if time.Since(at) >= freshFor {
				delete(s.fresh, key)
			}
		}
	}
}

// needed says whether an object has to be written: unless it is stored (see stored). A blob that TouchBlob found
// missing a moment ago (a publish asks about a file, then writes it) is not asked for again; should another process
// have written it meanwhile, it is written twice with the same content.
func (s *BucketStore) needed(ctx context.Context, key string) (bool, error) {
	s.mu.Lock()
	asked, missing := s.missing[key]
	delete(s.missing, key)
	s.mu.Unlock()
	if missing && time.Since(asked) < freshFor {
		return true, nil
	}
	ok, err := s.stored(ctx, key)
	return !ok, err
}

// putObject writes an object under its hash unless it is stored already.
func (s *BucketStore) putObject(ctx context.Context, kind ObjectKind, hash string, data []byte) error {
	key, err := objectKey(kind, hash)
	if err != nil {
		return err
	}
	if write, err := s.needed(ctx, key); err != nil || !write {
		return err
	}
	if err := s.bucket.Put(ctx, key, data); err != nil {
		return err
	}
	s.markFresh(key, time.Now())
	s.keep(ctx, kind, hash, data)
	return nil
}

// keep keeps a small object in memory, with no room behind its end: whoever appends to what GetBlob returned gets a
// copy, never a change of the object another request reads.
func (s *BucketStore) keep(ctx context.Context, kind ObjectKind, hash string, data []byte) {
	if len(data) <= maxCached {
		_ = s.objects.Set(ctx, cacheKey(kind, hash), slices.Clip(data), 0)
	}
}

// getObject reads an object, from the memory where it is kept, and checks it against its hash.
func (s *BucketStore) getObject(ctx context.Context, kind ObjectKind, hash string, missing error) ([]byte, error) {
	key, err := objectKey(kind, hash)
	if err != nil {
		return nil, err
	}
	if data, ok, _ := s.objects.Get(ctx, cacheKey(kind, hash)); ok {
		return data, nil
	}
	read, err := s.bucket.Get(ctx, key)
	if errors.Is(err, objectstore.ErrNotFound) {
		return nil, missing
	}
	if err != nil {
		return nil, err
	}
	if hashOf(read.Data) != hash {
		return nil, fmt.Errorf("%s %s is corrupt (hash mismatch)", strings.TrimSuffix(string(kind), "s"), hash)
	}
	data := slices.Clip(read.Data)
	s.keep(ctx, kind, hash, data)
	return data, nil
}

// PutBlob stores data under its hash and returns the hash.
func (s *BucketStore) PutBlob(ctx context.Context, data []byte) (string, error) {
	hash := hashOf(data)
	return hash, s.putObject(ctx, KindBlob, hash, data)
}

// PutBlobStream stores content under its hash (see BlobStreamer): it goes to a temporary file while it is hashed, and
// from there into the bucket, in parts when it is large.
func (s *BucketStore) PutBlobStream(ctx context.Context, content io.Reader) (string, error) {
	spool, err := os.CreateTemp("", "camus-blob-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(spool.Name())
	defer spool.Close()
	hasher := sha256.New()
	size, err := io.Copy(io.MultiWriter(spool, hasher), content)
	if err != nil {
		return "", err
	}
	hash := hex.EncodeToString(hasher.Sum(nil))
	key, _ := objectKey(KindBlob, hash)
	if write, err := s.needed(ctx, key); err != nil || !write {
		return hash, err
	}
	if _, err := s.bucket.Write(ctx, key, spool, size, objectstore.Always); err != nil {
		return "", err
	}
	s.markFresh(key, time.Now())
	return hash, nil
}

// GetBlob reads the blob with the hash. What it returns may be kept in memory and handed out again: it must not be
// changed.
func (s *BucketStore) GetBlob(ctx context.Context, hash string) ([]byte, error) {
	return s.getObject(ctx, KindBlob, hash, ErrBlobNotFound)
}

// OpenBlob opens a blob for streaming. A small one is read whole (and kept), a large one is read from the bucket as it
// is asked for, ranges included, after it was read whole once for each version of its object. Either is checked
// against its name: a blob changed in the bucket is an error, not media with wrong content.
func (s *BucketStore) OpenBlob(ctx context.Context, hash string) (io.ReadSeekCloser, int64, error) {
	key, err := objectKey(KindBlob, hash)
	if err != nil {
		return nil, 0, err
	}
	if data, ok, _ := s.objects.Get(ctx, cacheKey(KindBlob, hash)); ok {
		return nopSeekCloser{bytes.NewReader(data)}, int64(len(data)), nil
	}
	reader, err := s.bucket.Open(ctx, key)
	if errors.Is(err, objectstore.ErrNotFound) {
		return nil, 0, ErrBlobNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	if reader.Size() > maxCached {
		// checked against its name as well: read whole once for each version of the object, and the ranges read
		// later are of the same version (see objectstore.Remote.Open)
		if version := reader.Version(); !s.checked.is(hash, version) {
			if err := checkStream(hash, reader); err != nil {
				reader.Close()
				return nil, 0, err
			}
			s.checked.note(hash, version)
		}
		return reader, reader.Size(), nil
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, 0, err
	}
	if hashOf(data) != hash {
		return nil, 0, fmt.Errorf("blob %s is corrupt (hash mismatch)", hash)
	}
	s.keep(ctx, KindBlob, hash, data)
	return nopSeekCloser{bytes.NewReader(data)}, int64(len(data)), nil
}

type nopSeekCloser struct{ io.ReadSeeker }

func (nopSeekCloser) Close() error { return nil }

// TouchBlob reports whether the blob exists, and makes it young again (see stored); a missing one is remembered for
// the write that follows (see needed).
func (s *BucketStore) TouchBlob(ctx context.Context, hash string) (bool, error) {
	key, err := objectKey(KindBlob, hash)
	if err != nil {
		return false, err
	}
	ok, err := s.stored(ctx, key)
	if err == nil && !ok {
		s.mu.Lock()
		if len(s.missing) > 100_000 { // asked about and never written: forget them
			clear(s.missing)
		}
		s.missing[key] = time.Now()
		s.mu.Unlock()
	}
	return ok, err
}

// PutTree stores a directory under its hash and returns the hash.
func (s *BucketStore) PutTree(ctx context.Context, t *Tree) (string, error) {
	hash, data, err := t.Encode()
	if err != nil {
		return "", err
	}
	return hash, s.putObject(ctx, KindTree, hash, data)
}

// GetTree reads the directory with the hash.
func (s *BucketStore) GetTree(ctx context.Context, hash string) (*Tree, error) {
	data, err := s.getObject(ctx, KindTree, hash, ErrTreeNotFound)
	if err != nil {
		return nil, err
	}
	var t Tree
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("tree %s: %w", hash, err)
	}
	return &t, nil
}

// ListObjects calls fn for every object of the kind.
func (s *BucketStore) ListObjects(ctx context.Context, kind ObjectKind, fn func(Object) error) error {
	if kind != KindBlob && kind != KindTree {
		return fmt.Errorf("unknown object kind %q", kind)
	}
	return s.bucket.Walk(ctx, string(kind), func(key string, info objectstore.Info) error {
		if hash := path.Base(key); hashRe.MatchString(hash) {
			return fn(Object{Hash: hash, Size: info.Size, ModTime: info.ModTime})
		}
		return nil
	})
}

// DeleteObject deletes an object.
func (s *BucketStore) DeleteObject(ctx context.Context, kind ObjectKind, hash string) error {
	key, err := objectKey(kind, hash)
	if err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.fresh, key)
	s.mu.Unlock()
	return s.bucket.Delete(ctx, key)
}

func releaseKey(id string) (string, error) {
	if !idRe.MatchString(id) {
		return "", fmt.Errorf("invalid release id %q", id)
	}
	return "releases/" + id + ".json", nil
}

// DeleteRelease deletes the metadata of a release (its objects are left to the garbage collection).
func (s *BucketStore) DeleteRelease(ctx context.Context, id string) error {
	key, err := releaseKey(id)
	if err != nil {
		return ErrReleaseNotFound
	}
	if _, err := s.bucket.Head(ctx, key); errors.Is(err, objectstore.ErrNotFound) {
		return ErrReleaseNotFound
	} else if err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.releases, id)
	s.mu.Unlock()
	return s.bucket.Delete(ctx, key)
}

// PutRelease stores the metadata of a release, which must not exist yet.
func (s *BucketStore) PutRelease(ctx context.Context, release *Release) error {
	key, err := releaseKey(release.ID)
	if err != nil {
		return err
	}
	data, err := json.Marshal(release)
	if err != nil {
		return err
	}
	if err := s.bucket.Create(ctx, key, data); errors.Is(err, objectstore.ErrExists) {
		return fmt.Errorf("release %s already exists", release.ID)
	} else if err != nil {
		return err
	}
	s.mu.Lock()
	s.releases[release.ID] = *release
	s.mu.Unlock()
	return nil
}

// GetRelease reads the metadata of a release. A release never changes, so what was read once is kept (a release
// another process deleted since is known here until the server starts again; its objects may be gone).
func (s *BucketStore) GetRelease(ctx context.Context, id string) (*Release, error) {
	key, err := releaseKey(id)
	if err != nil {
		return nil, ErrReleaseNotFound
	}
	s.mu.Lock()
	known, ok := s.releases[id]
	s.mu.Unlock()
	if ok {
		return &known, nil
	}
	read, err := s.bucket.Get(ctx, key)
	if errors.Is(err, objectstore.ErrNotFound) {
		return nil, ErrReleaseNotFound
	}
	if err != nil {
		return nil, err
	}
	var release Release
	if err := json.Unmarshal(read.Data, &release); err != nil {
		return nil, fmt.Errorf("release %s: %w", id, err)
	}
	s.mu.Lock()
	s.releases[id] = release
	s.mu.Unlock()
	return &release, nil
}

// ListReleases lists the releases it can read (see FSStore.ListReleases); those it has not read yet it reads several at
// a time.
func (s *BucketStore) ListReleases(ctx context.Context) ([]ReleaseInfo, error) {
	ids, err := s.ReleaseIDs(ctx)
	if err != nil {
		return nil, err
	}
	read := make([]*Release, len(ids))
	work := make(chan int)
	var wg sync.WaitGroup
	for range min(8, len(ids)) {
		wg.Go(func() {
			for i := range work {
				read[i], _ = s.GetRelease(ctx, ids[i]) // one that cannot be read is left out
			}
		})
	}
	for i := range ids {
		work <- i
	}
	close(work)
	wg.Wait()
	var out []ReleaseInfo
	for _, release := range read {
		if release == nil {
			continue
		}
		out = append(out, ReleaseInfo{
			ID: release.ID, CreatedAt: release.CreatedAt, Author: release.Author, Message: release.Message,
			Parent: release.Parent, Files: release.Files, Paths: release.Paths, Workspace: release.Workspace,
		})
	}
	sortInfos(out)
	return out, nil
}

// ReleaseIDs names every release in the bucket (see Store).
func (s *BucketStore) ReleaseIDs(ctx context.Context) ([]string, error) {
	return s.namesIn(ctx, "releases")
}

// namesIn names the JSON objects of a directory, without their extension.
func (s *BucketStore) namesIn(ctx context.Context, dir string) ([]string, error) {
	entries, err := s.bucket.List(ctx, dir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, entry := range entries {
		if id, ok := strings.CutSuffix(entry.Name, ".json"); ok && !entry.Dir && idRe.MatchString(id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func preparationKey(id string) (string, error) {
	if !idRe.MatchString(id) {
		return "", fmt.Errorf("invalid release id %q", id)
	}
	return "preparing/" + id + ".json", nil
}

// PutPreparation stores a release being prepared (anew, as it goes on).
func (s *BucketStore) PutPreparation(ctx context.Context, preparation *Preparation) error {
	key, err := preparationKey(preparation.Release.ID)
	if err != nil {
		return err
	}
	data, err := json.Marshal(preparation)
	if err != nil {
		return err
	}
	return s.bucket.Put(ctx, key, data)
}

// Preparations returns the releases being prepared, the oldest first.
func (s *BucketStore) Preparations(ctx context.Context) ([]Preparation, error) {
	ids, err := s.namesIn(ctx, "preparing")
	if err != nil {
		return nil, err
	}
	var out []Preparation
	for _, id := range ids {
		read, err := s.bucket.Get(ctx, "preparing/"+id+".json")
		if errors.Is(err, objectstore.ErrNotFound) {
			continue // finished in the meantime
		}
		if err != nil {
			return nil, err
		}
		var preparation Preparation
		if err := json.Unmarshal(read.Data, &preparation); err != nil {
			return nil, fmt.Errorf("preparation %s: %w", id, err)
		}
		out = append(out, preparation)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Release.ID < out[j].Release.ID })
	return out, nil
}

// DeletePreparation removes a preparation (none of that ID: nothing happens).
func (s *BucketStore) DeletePreparation(ctx context.Context, id string) error {
	key, err := preparationKey(id)
	if err != nil {
		return err
	}
	return s.bucket.Delete(ctx, key)
}

const (
	activeKey      = "ACTIVE"
	upcomingKey    = "UPCOMING"
	activationsKey = "activations.jsonl"
	approvalsKey   = "approvals.jsonl"
)

// Activate makes a release the live one and records it in the activation log: the line first, then the pointer, so
// that the log never misses a release that was live.
func (s *BucketStore) Activate(ctx context.Context, activation Activation) error {
	if _, err := s.GetRelease(ctx, activation.ReleaseID); err != nil {
		return err
	}
	line, err := json.Marshal(activation)
	if err != nil {
		return err
	}
	if err := s.appendLine(ctx, activationsKey, line); err != nil {
		return err
	}
	return s.bucket.Put(ctx, activeKey, line)
}

// appendLine adds a line to a log: it writes the log anew with the line at its end, on the condition that it is still
// the version it read (or, for the first line, that there is none), and tries again when another writer came first. A
// line an earlier failure cut short is closed first, as FSStore does.
func (s *BucketStore) appendLine(ctx context.Context, key string, line []byte) error {
	for attempt := range 20 {
		current, err := s.read(ctx, key)
		switch {
		case errors.Is(err, objectstore.ErrNotFound):
			err = s.bucket.Create(ctx, key, append(line, '\n'))
		case err != nil:
			return err
		default:
			content := bytes.Clone(current.Data)
			if len(content) > 0 && content[len(content)-1] != '\n' {
				content = append(content, '\n')
			}
			err = s.bucket.Replace(ctx, key, append(append(content, line...), '\n'), current.Version)
		}
		if err == nil {
			return nil
		}
		if !errors.Is(err, objectstore.ErrExists) && !errors.Is(err, objectstore.ErrChanged) {
			return err
		}
		if err := sleepFor(ctx, time.Duration(attempt+1)*20*time.Millisecond); err != nil {
			return err
		}
	}
	return fmt.Errorf("%s: too many writers at once, the line was not added", key)
}

func sleepFor(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// read reads the pointer or a log, which the service sends only when it changed since the last read (see GetChanged).
func (s *BucketStore) read(ctx context.Context, key string) (*objectstore.Object, error) {
	s.mu.Lock()
	last := s.versions[key]
	s.mu.Unlock()
	version := ""
	if last != nil {
		version = last.Version
	}
	read, err := s.bucket.GetChanged(ctx, key, version)
	if err != nil {
		if errors.Is(err, objectstore.ErrNotFound) {
			s.mu.Lock()
			delete(s.versions, key)
			s.mu.Unlock()
		}
		return nil, err
	}
	if read == nil {
		return last, nil
	}
	s.mu.Lock()
	s.versions[key] = read
	s.mu.Unlock()
	return read, nil
}

// Active returns the activation that is live now, or ErrNoActive.
func (s *BucketStore) Active(ctx context.Context) (*Activation, error) {
	read, err := s.read(ctx, activeKey)
	if errors.Is(err, objectstore.ErrNotFound) {
		return nil, ErrNoActive
	}
	if err != nil {
		return nil, err
	}
	var activation Activation
	if err := json.Unmarshal(read.Data, &activation); err != nil {
		return nil, err
	}
	return &activation, nil
}

// SetUpcoming writes the upcoming releases anew (none: removes them).
func (s *BucketStore) SetUpcoming(ctx context.Context, upcoming []Upcoming) error {
	if len(upcoming) == 0 {
		if err := s.bucket.Delete(ctx, upcomingKey); err != nil && !errors.Is(err, objectstore.ErrNotFound) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(upcoming)
	if err != nil {
		return err
	}
	return s.bucket.Put(ctx, upcomingKey, data)
}

// Upcoming returns the upcoming releases, the earliest first (none: nil); the service sends them only when they
// changed since the last read (see read).
func (s *BucketStore) Upcoming(ctx context.Context) ([]Upcoming, error) {
	read, err := s.read(ctx, upcomingKey)
	if errors.Is(err, objectstore.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var upcoming []Upcoming
	if err := json.Unmarshal(read.Data, &upcoming); err != nil {
		return nil, err
	}
	return upcoming, nil
}

// History returns every activation, the oldest first.
func (s *BucketStore) History(ctx context.Context) ([]Activation, error) {
	var out []Activation
	err := s.readLines(ctx, activationsKey, func(line []byte) {
		var activation Activation
		if json.Unmarshal(line, &activation) == nil && activation.ReleaseID != "" {
			out = append(out, activation)
		}
	})
	return out, err
}

// AppendApproval adds an event to the log of the approvals.
func (s *BucketStore) AppendApproval(ctx context.Context, e ApprovalEvent) error {
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return s.appendLine(ctx, approvalsKey, line)
}

// Approvals returns every event of the approvals, the oldest first.
func (s *BucketStore) Approvals(ctx context.Context) ([]ApprovalEvent, error) {
	var out []ApprovalEvent
	err := s.readLines(ctx, approvalsKey, func(line []byte) {
		var e ApprovalEvent
		if json.Unmarshal(line, &e) == nil && e.Request != "" && e.Action != "" {
			out = append(out, e)
		}
	})
	return out, err
}

// readLines calls fn for every line of a log (a missing log has none); a line that does not decode is left out.
func (s *BucketStore) readLines(ctx context.Context, key string, fn func(line []byte)) error {
	read, err := s.read(ctx, key)
	if errors.Is(err, objectstore.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	sc := bufio.NewScanner(bytes.NewReader(read.Data))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		fn(sc.Bytes())
	}
	return sc.Err()
}
