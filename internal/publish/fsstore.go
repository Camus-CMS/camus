package publish

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

var (
	hashRe = regexp.MustCompile(`^[0-9a-f]{64}$`)
	idRe   = regexp.MustCompile(`^[0-9A-Za-z_-]{1,80}$`)
)

// FSStore keeps the releases in a directory:
//
//	blobs/ab/abcdef…      content-addressed file contents (immutable)
//	trees/ab/abcdef…      content-addressed directories (immutable)
//	releases/<id>.json    release metadata + hash of the root tree (immutable)
//	activations.jsonl     append-only log of every switch of what is live
//	approvals.jsonl       append-only log of the requests for approval and what became of them
//	ACTIVE                the current pointer (replaced atomically)
//
// Note: O_APPEND on NFS is not strictly atomic between several clients. But activations only happen through the
// (single) editorial server.
type FSStore struct {
	dir     string
	mu      sync.Mutex
	checked checked // the blobs streamed, checked once for each state of their file (see OpenBlob)
}

// NewFSStore opens the store in dir and creates its directories if they are missing.
func NewFSStore(dir string) (*FSStore, error) {
	for _, sub := range []string{"blobs", "trees", "releases"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return nil, err
		}
	}
	return &FSStore{dir: dir}, nil
}

// writeAtomic writes a file so that it is either there completely or not at all, also after a crash or a power loss:
// the content goes into a temporary file and is flushed to the disk, only then does it take the name, and finally the
// directory that holds the name is flushed too. Without the flushes a file system with delayed allocation can leave an
// empty file under the final name.
func writeAtomic(path string, data []byte) error {
	tmp, err := prepareAtomic(path, data)
	if err != nil {
		return err
	}
	return commitAtomic(tmp, path)
}

// prepareAtomic is the first half of writeAtomic: data in a temporary file beside path, flushed to the disk.
func prepareAtomic(path string, data []byte) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return "", err
	}
	done := false
	defer func() {
		if !done {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return "", err
	}
	if err := tmp.Chmod(0o644); err != nil {
		return "", err
	}
	if err := resource.Flush(tmp); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	done = true
	return tmp.Name(), nil
}

// commitAtomic is the second half of writeAtomic: the prepared file takes its name, and the directory is flushed.
func commitAtomic(tmp, path string) error {
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	resource.FlushDir(filepath.Dir(path))
	return nil
}

func touch(resourcePath string) {
	now := time.Now()
	_ = os.Chtimes(resourcePath, now, now)
}

func (s *FSStore) objectPath(kind ObjectKind, hash string) (string, error) {
	if !hashRe.MatchString(hash) {
		return "", fmt.Errorf("invalid object hash %q", hash)
	}
	switch kind {
	case KindBlob:
		return s.blobPath(hash), nil
	case KindTree:
		return s.treePath(hash), nil
	}
	return "", fmt.Errorf("unknown object kind %q", kind)
}

// ListObjects calls fn for every object of the kind.
func (s *FSStore) ListObjects(_ context.Context, kind ObjectKind, fn func(Object) error) error {
	if kind != KindBlob && kind != KindTree {
		return fmt.Errorf("unknown object kind %q", kind)
	}
	return filepath.WalkDir(filepath.Join(s.dir, string(kind)), func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !hashRe.MatchString(entry.Name()) { // temp files (.tmp-*) are ignored
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return fn(Object{Hash: entry.Name(), Size: info.Size(), ModTime: info.ModTime()})
	})
}

// DeleteObject deletes an object.
func (s *FSStore) DeleteObject(_ context.Context, kind ObjectKind, hash string) error {
	resourcePath, err := s.objectPath(kind, hash)
	if err != nil {
		return err
	}
	if err := os.Remove(resourcePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_ = os.Remove(
		filepath.Dir(resourcePath),
	) // clean up an empty prefix directory; deliberately fails when there is content
	return nil
}

// DeleteRelease deletes the metadata of a release (its objects are left to the garbage collection).
func (s *FSStore) DeleteRelease(_ context.Context, id string) error {
	resourcePath, err := s.releasePath(id)
	if err != nil {
		return ErrReleaseNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(resourcePath); errors.Is(err, fs.ErrNotExist) {
		return ErrReleaseNotFound
	} else if err != nil {
		return err
	}
	return nil
}

func (s *FSStore) blobPath(hash string) string {
	return filepath.Join(s.dir, "blobs", hash[:2], hash)
}

// PutBlob stores data under its hash and returns the hash.
func (s *FSStore) PutBlob(_ context.Context, data []byte) (string, error) {
	checksum := sha256.Sum256(data)
	hash := hex.EncodeToString(checksum[:])
	resourcePath := s.blobPath(hash)
	if fileInfo, err := os.Stat(resourcePath); err == nil && fileInfo.Size() == int64(len(data)) {
		touch(resourcePath) // Dedup hit: reset the age so that a parallel GC does not consider the object old
		return hash, nil
	}
	// Not there, or of the wrong size (cut short by a crash): written (anew). Otherwise a damaged object would stay
	// damaged for good.
	if err := os.MkdirAll(filepath.Dir(resourcePath), 0o755); err != nil {
		return "", err
	}
	return hash, writeAtomic(resourcePath, data)
}

// PutBlobStream stores content under its hash, as a stream (see BlobStreamer): it is written to a temporary
// file beside the blobs while it is hashed, and takes its name only then.
func (s *FSStore) PutBlobStream(_ context.Context, content io.Reader) (string, error) {
	dir := filepath.Join(s.dir, "blobs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name()) // gone once it has its name; left over on an error
	hasher := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, hasher), content)
	if err == nil {
		err = tmp.Chmod(0o644)
	}
	if err == nil {
		err = resource.Flush(tmp)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	hash := hex.EncodeToString(hasher.Sum(nil))
	resourcePath := s.blobPath(hash)
	if fileInfo, err := os.Stat(resourcePath); err == nil && fileInfo.Size() == size {
		touch(resourcePath) // a dedup hit, as in PutBlob
		return hash, nil
	}
	if err := os.MkdirAll(filepath.Dir(resourcePath), 0o755); err != nil {
		return "", err
	}
	return hash, commitAtomic(tmp.Name(), resourcePath)
}

// GetBlob reads the blob with the hash.
func (s *FSStore) GetBlob(_ context.Context, hash string) ([]byte, error) {
	if !hashRe.MatchString(hash) {
		return nil, fmt.Errorf("invalid blob hash %q", hash)
	}
	data, err := os.ReadFile(s.blobPath(hash))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrBlobNotFound
	}
	if err != nil {
		return nil, err
	}
	// Like a tree, a blob is checked against its name: a damaged one is an error, not a page with wrong content.
	// (OpenBlob checks what it streams as well; PutBlob repairs a blob of the wrong size when the same content is
	// published again.)
	if checksum := sha256.Sum256(data); hex.EncodeToString(checksum[:]) != hash {
		return nil, fmt.Errorf("blob %s is corrupt (hash mismatch)", hash)
	}
	return data, nil
}

// OpenBlob opens a blob for streaming and returns its size. Like GetBlob, it checks the blob against its name: it reads
// it whole once for each state of its file (see fileState), so that a file changed or replaced after it was written is
// an error, not media with wrong content, and a range asked for again costs nothing.
func (s *FSStore) OpenBlob(_ context.Context, hash string) (io.ReadSeekCloser, int64, error) {
	if !hashRe.MatchString(hash) {
		return nil, 0, fmt.Errorf("invalid blob hash %q", hash)
	}
	file, err := os.Open(s.blobPath(hash))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, ErrBlobNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	fileInfo, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, 0, err
	}
	if state := fileState(fileInfo); !s.checked.is(hash, state) {
		if err := checkStream(hash, file); err != nil {
			file.Close()
			return nil, 0, err
		}
		if after, err := file.Stat(); err != nil || fileState(after) != state {
			file.Close()
			return nil, 0, fmt.Errorf("blob %s changed while it was checked", hash)
		}
		s.checked.note(hash, state)
	}
	return file, fileInfo.Size(), nil
}

func (s *FSStore) treePath(hash string) string {
	return filepath.Join(s.dir, "trees", hash[:2], hash)
}

// PutTree stores a directory under its hash and returns the hash.
func (s *FSStore) PutTree(_ context.Context, t *Tree) (string, error) {
	hash, data, err := t.Encode()
	if err != nil {
		return "", err
	}
	resourcePath := s.treePath(hash)
	if fileInfo, err := os.Stat(resourcePath); err == nil && fileInfo.Size() == int64(len(data)) {
		touch(resourcePath) // shared subtree: reset the age (see PutBlob)
		return hash, nil
	}
	if err := os.MkdirAll(filepath.Dir(resourcePath), 0o755); err != nil {
		return "", err
	}
	return hash, writeAtomic(resourcePath, data)
}

// TouchBlob reports whether the blob exists and then resets its age (protection against
// a parallel GC); this way an unchanged file does not have to be read again.
func (s *FSStore) TouchBlob(_ context.Context, hash string) (bool, error) {
	if !hashRe.MatchString(hash) {
		return false, fmt.Errorf("invalid blob hash %q", hash)
	}
	resourcePath := s.blobPath(hash)
	if _, err := os.Stat(resourcePath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	touch(resourcePath)
	return true, nil
}

// GetTree reads the directory with the hash.
func (s *FSStore) GetTree(_ context.Context, hash string) (*Tree, error) {
	if !hashRe.MatchString(hash) {
		return nil, fmt.Errorf("invalid tree hash %q", hash)
	}
	data, err := os.ReadFile(s.treePath(hash))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrTreeNotFound
	}
	if err != nil {
		return nil, err
	}
	if checksum := sha256.Sum256(data); hex.EncodeToString(checksum[:]) != hash {
		return nil, fmt.Errorf("tree %s is corrupt (hash mismatch)", hash)
	}
	var t Tree
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("tree %s: %w", hash, err)
	}
	return &t, nil
}

func (s *FSStore) releasePath(id string) (string, error) {
	if !idRe.MatchString(id) {
		return "", fmt.Errorf("invalid release id %q", id)
	}
	return filepath.Join(s.dir, "releases", id+".json"), nil
}

// PutRelease stores the metadata of a release.
func (s *FSStore) PutRelease(_ context.Context, release *Release) error {
	resourcePath, err := s.releasePath(release.ID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(resourcePath); err == nil {
		return fmt.Errorf("release %s already exists", release.ID)
	}
	b, err := json.Marshal(release)
	if err != nil {
		return err
	}
	return writeAtomic(resourcePath, b)
}

// GetRelease reads the metadata of a release.
func (s *FSStore) GetRelease(_ context.Context, id string) (*Release, error) {
	resourcePath, err := s.releasePath(id)
	if err != nil {
		return nil, ErrReleaseNotFound
	}
	data, err := os.ReadFile(resourcePath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrReleaseNotFound
	}
	if err != nil {
		return nil, err
	}
	var r Release
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("release %s: %w", id, err)
	}
	return &r, nil
}

// ListReleases lists the releases it can read; a release file that cannot be read is left out, so that one broken file
// does not hide the history (ReleaseIDs names it).
func (s *FSStore) ListReleases(ctx context.Context) ([]ReleaseInfo, error) {
	ids, err := s.ReleaseIDs(ctx)
	if err != nil {
		return nil, err
	}
	var out []ReleaseInfo
	for _, id := range ids {
		release, err := s.GetRelease(ctx, id)
		if err != nil {
			continue
		}
		out = append(
			out,
			ReleaseInfo{
				ID:        release.ID,
				CreatedAt: release.CreatedAt,
				Author:    release.Author,
				Message:   release.Message,
				Parent:    release.Parent,
				Files:     release.Files,
				Paths:     release.Paths,
				Workspace: release.Workspace,
			},
		)
	}
	sortInfos(out)
	return out, nil
}

// ReleaseIDs names every release in the store (see Store).
func (s *FSStore) ReleaseIDs(context.Context) ([]string, error) {
	des, err := os.ReadDir(filepath.Join(s.dir, "releases"))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, de := range des {
		id, ok := strings.CutSuffix(de.Name(), ".json")
		if !ok || strings.HasPrefix(de.Name(), ".") {
			continue
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// preparationPath is the file of a preparation. The folder is made by the first one, not by NewFSStore: a live server
// opens the store read-only.
func (s *FSStore) preparationPath(id string) (string, error) {
	if !idRe.MatchString(id) {
		return "", fmt.Errorf("invalid release id %q", id)
	}
	return filepath.Join(s.dir, "preparing", id+".json"), nil
}

// PutPreparation stores a release being prepared (anew, as it goes on).
func (s *FSStore) PutPreparation(_ context.Context, preparation *Preparation) error {
	resourcePath, err := s.preparationPath(preparation.Release.ID)
	if err != nil {
		return err
	}
	data, err := json.Marshal(preparation)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(resourcePath), 0o755); err != nil {
		return err
	}
	return writeAtomic(resourcePath, data)
}

// Preparations returns the releases being prepared, the oldest first.
func (s *FSStore) Preparations(context.Context) ([]Preparation, error) {
	des, err := os.ReadDir(filepath.Join(s.dir, "preparing"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Preparation
	for _, de := range des {
		if !strings.HasSuffix(de.Name(), ".json") || strings.HasPrefix(de.Name(), ".") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, "preparing", de.Name()))
		if errors.Is(err, fs.ErrNotExist) {
			continue // finished in the meantime
		}
		if err != nil {
			return nil, err
		}
		var preparation Preparation
		if err := json.Unmarshal(data, &preparation); err != nil {
			return nil, fmt.Errorf("preparation %s: %w", de.Name(), err)
		}
		out = append(out, preparation)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Release.ID < out[j].Release.ID })
	return out, nil
}

// DeletePreparation removes a preparation (none of that ID: nothing happens).
func (s *FSStore) DeletePreparation(_ context.Context, id string) error {
	resourcePath, err := s.preparationPath(id)
	if err != nil {
		return err
	}
	if err := os.Remove(resourcePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Activate makes a release the live one and records it in the activation log. The order keeps the two in step after a
// failure: the new ACTIVE is prepared first (if writing it fails, nothing is recorded), then the log line is written
// and flushed, and only then does ACTIVE take its name, which is a rename and hardly fails.
func (s *FSStore) Activate(ctx context.Context, activation Activation) error {
	if _, err := s.GetRelease(ctx, activation.ReleaseID); err != nil {
		return err
	}
	line, err := json.Marshal(activation)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	activePath := filepath.Join(s.dir, "ACTIVE")
	tmp, err := prepareAtomic(activePath, line)
	if err != nil {
		return err
	}
	if err := s.appendLine("activations.jsonl", line); err != nil {
		os.Remove(tmp)
		return err
	}
	return commitAtomic(tmp, activePath)
}

// appendLine adds a line to a log (activations.jsonl, approvals.jsonl) and flushes it. A line that an earlier crash cut
// short (no line break at the end) is closed first, so that the new line stays a line of its own and both can be read
// (readLines skips the broken one).
func (s *FSStore) appendLine(name string, line []byte) error {
	file, err := os.OpenFile(filepath.Join(s.dir, name), os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	if fileInfo, err := file.Stat(); err == nil && fileInfo.Size() > 0 {
		last := make([]byte, 1)
		if _, err := file.ReadAt(last, fileInfo.Size()-1); err == nil && last[0] != '\n' {
			line = append([]byte{'\n'}, line...)
		}
	}
	if _, err := file.Write(append(line, '\n')); err != nil {
		file.Close()
		return err
	}
	if err := resource.Flush(file); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// Active returns the activation that is live now, or ErrNoActive.
func (s *FSStore) Active(context.Context) (*Activation, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, "ACTIVE"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoActive
	}
	if err != nil {
		return nil, err
	}
	var activation Activation
	if err := json.Unmarshal(data, &activation); err != nil {
		return nil, err
	}
	return &activation, nil
}

// SetUpcoming writes the upcoming releases anew (none: removes them).
func (s *FSStore) SetUpcoming(_ context.Context, upcoming []Upcoming) error {
	upcomingPath := filepath.Join(s.dir, "UPCOMING")
	if len(upcoming) == 0 {
		if err := os.Remove(upcomingPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(upcoming)
	if err != nil {
		return err
	}
	return writeAtomic(upcomingPath, data)
}

// Upcoming returns the upcoming releases, the earliest first (none: nil).
func (s *FSStore) Upcoming(context.Context) ([]Upcoming, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, "UPCOMING"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var upcoming []Upcoming
	if err := json.Unmarshal(data, &upcoming); err != nil {
		return nil, err
	}
	return upcoming, nil
}

// History returns every activation, the oldest first.
func (s *FSStore) History(context.Context) ([]Activation, error) {
	var out []Activation
	err := s.readLines("activations.jsonl", func(line []byte) {
		var activation Activation
		if json.Unmarshal(line, &activation) == nil && activation.ReleaseID != "" {
			out = append(out, activation)
		}
	})
	return out, err
}

// AppendApproval adds an event to the log of the approvals.
func (s *FSStore) AppendApproval(_ context.Context, e ApprovalEvent) error {
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appendLine("approvals.jsonl", line)
}

// Approvals returns every event of the approvals, the oldest first.
func (s *FSStore) Approvals(context.Context) ([]ApprovalEvent, error) {
	var out []ApprovalEvent
	err := s.readLines("approvals.jsonl", func(line []byte) {
		var e ApprovalEvent
		if json.Unmarshal(line, &e) == nil && e.Request != "" && e.Action != "" {
			out = append(out, e)
		}
	})
	return out, err
}

// readLines calls fn for every line of a log (a missing log has none). A line cut short by a crash (see appendLine)
// does not decode, and fn leaves it out: the rest of the log stays readable.
func (s *FSStore) readLines(name string, fn func(line []byte)) error {
	file, err := os.Open(filepath.Join(s.dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	sc := bufio.NewScanner(file)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		fn(sc.Bytes())
	}
	return sc.Err()
}
