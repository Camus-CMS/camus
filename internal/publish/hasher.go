package publish

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

// Hasher computes the SHA-256 of files of the working tree and remembers it per path
// as long as (modification time, size) do not change. A comparison or a
// publish then costs only a stat for unchanged files, not reading the content any more.
//
// As with Git the "racy timestamp" caveat applies: if a file was hashed less than racyWindow
// after its last change, it may have been changed again afterwards within the same timestamp.
// Such entries do not count as hits.
// Hashing is streamed (never the whole file in memory).
type Hasher struct {
	mu    sync.Mutex
	m     map[string]hashEntry
	gen   int64
	dirty bool
	path  string // optional: file in which the cache survives restarts

	computed atomicCounter // files actually read (tests, metrics)
}

type hashEntry struct {
	Version string `json:"v"`
	Size    int64  `json:"s"`
	Hash    string `json:"h"`
	At      int64  `json:"at"` // wann gehasht (UnixNano)
	Seen    int64  `json:"-"`
}

const (
	racyWindow     = 2 * time.Second
	maxHashEntries = 500_000
)

type atomicCounter struct {
	mu sync.Mutex
	n  int64
}

func (c *atomicCounter) add() { c.mu.Lock(); c.n++; c.mu.Unlock() }
func (c *atomicCounter) get() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// NewHasher creates a cache; with path it is loaded and saved on flush.
func NewHasher(path string) *Hasher {
	hasher := &Hasher{m: map[string]hashEntry{}, path: path}
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(b, &hasher.m) // a broken cache is simply rebuilt
		}
	}
	return hasher
}

// Computed returns how many files were really read and hashed.
func (h *Hasher) Computed() int64 { return h.computed.get() }

func (h *Hasher) trusted(e hashEntry, st *resource.Stat) bool {
	if st.ModTime.IsZero() {
		return false // without a timestamp "racy" cannot be ruled out
	}
	return time.Duration(e.At-st.ModTime.UnixNano()) > racyWindow
}

// Hash returns the SHA-256 (hex) of the file p in src. What src knows itself (resource.ContentHasher, a workspace) is
// neither read nor remembered: the cache is the working tree's.
func (h *Hasher) Hash(ctx context.Context, src resource.Driver, resourcePath string) (string, error) {
	if hasher, ok := src.(resource.ContentHasher); ok {
		if hash, known, err := hasher.ContentHash(ctx, resourcePath); err != nil || known {
			return hash, err
		}
	}
	st, err := resource.StatOf(ctx, src, resourcePath)
	if err != nil {
		return "", err
	}
	h.mu.Lock()
	e, ok := h.m[resourcePath]
	if ok && e.Version == st.Version && e.Size == st.Size && h.trusted(e, st) {
		e.Seen = h.gen
		h.m[resourcePath] = e
		h.mu.Unlock()
		return e.Hash, nil
	}
	h.mu.Unlock()

	file, err := resource.Open(ctx, src, resourcePath)
	if err != nil {
		return "", err
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", err
	}
	hash := hex.EncodeToString(sum.Sum(nil))
	h.computed.add()

	h.mu.Lock()
	if len(h.m) >= maxHashEntries {
		h.m = map[string]hashEntry{}
	}
	// The metadata is from before the read: if the file changed in the meantime,
	// the version does not match the next time and it is hashed again.
	h.m[resourcePath] = hashEntry{
		Version: st.Version,
		Size:    st.Size,
		Hash:    hash,
		At:      time.Now().UnixNano(),
		Seen:    h.gen,
	}
	h.dirty = true
	h.mu.Unlock()
	return hash, nil
}

// Remember remembers a hash that the caller has computed anyway (e.g. publish when
// reading a model). st must have been taken before reading: if the file changed
// in the meantime, the version does not match the next time, and it is hashed again.
func (h *Hasher) Remember(resourcePath string, st *resource.Stat, hash string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.m) >= maxHashEntries {
		h.m = map[string]hashEntry{}
	}
	h.m[resourcePath] = hashEntry{
		Version: st.Version,
		Size:    st.Size,
		Hash:    hash,
		At:      time.Now().UnixNano(),
		Seen:    h.gen,
	}
	h.dirty = true
}

// Reset discards all remembered hashes: the next pass reads every file again. It is
// the escape hatch for the one case that (modification time, size) cannot detect: tools
// that preserve the timestamp (rsync -t, cp -p, restoring from backups) and replace a file
// by one of the same size with different content.
func (h *Hasher) Reset() {
	h.mu.Lock()
	h.m = map[string]hashEntry{}
	h.dirty = true
	h.mu.Unlock()
}

// BeginScan starts a full pass; EndScan afterwards removes entries of
// deleted files and saves. Simultaneous passes can in the process
// cost each other hits, never correctness.
func (h *Hasher) BeginScan() {
	h.mu.Lock()
	h.gen++
	h.mu.Unlock()
}

// EndScan ends a full pass (see BeginScan): it forgets the files the pass did not see and saves.
func (h *Hasher) EndScan() {
	h.mu.Lock()
	for k, e := range h.m {
		if e.Seen < h.gen {
			delete(h.m, k)
			h.dirty = true
		}
	}
	h.mu.Unlock()
	_ = h.Flush()
}

// Flush saves the cache atomically (only if something changed).
func (h *Hasher) Flush() error {
	h.mu.Lock()
	if h.path == "" || !h.dirty {
		h.mu.Unlock()
		return nil
	}
	data, err := json.Marshal(h.m)
	h.dirty = false
	h.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0o755); err != nil {
		return err
	}
	return writeAtomic(h.path, data)
}
