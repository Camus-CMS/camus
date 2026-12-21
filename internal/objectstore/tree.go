package objectstore

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"log/slog"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

// Tree is a bucket as the working tree of the editorial server (a mount with the driver s3, azblob or gs): the file
// /a/b.yaml is the object a/b.yaml below the prefix. The bucket stays the truth; the server keeps a listing of it in
// memory, every key with its size, time and version, and the content of small files, so that what the editorial server
// does over the whole tree (the site store, the links, the hints, the changes, the indexes) costs no request:
//   - Refresh lists the bucket (a thousand keys a request) and reads the models (YAML) that are new or changed, a few
//     at once; a request does so in the background where the last listing is TreeOptions.Rescan old (see LookIfDue),
//     so that what was written beside the server (aws s3 sync, another tool) shows. Until then the server does not
//     see it. While nobody works it lists nothing, as a bucket bills every listing; a standby that keeps the tree
//     ready to lead lists it every Rescan (see KeepReady).
//   - List, Exists and Stat answer from the listing; Get from memory where it holds the version listed, else from the
//     bucket; Open reads what memory does not hold in ranges, without keeping it.
//   - A write is conditional: over the version listed (If-Match), or where none is listed only where there is none
//     (If-None-Match). A write over what changed beside the server, or that of a leader that lost its lease while
//     another one wrote, fails with resource.ErrChanged instead of overwriting it; the listing then knows the object
//     as it is. A deletion is not conditional.
//   - It knows the SHA-256 of every file it wrote or read whole (resource.ContentHasher), and keeps those of the files
//     it does not read when it starts (all but the models) in the object .camus/hashes.json below the prefix, so that a
//     server that starts anew need not read every image again to compare or publish it. The folder .camus is the
//     tree's own, no content.
//   - A folder exists only while it holds a file, as in a database.
//
// It relies on what S3, Azure Blob Storage and Google Cloud Storage promise: a listing begun after a write includes it.
type Tree struct {
	bucket  Remote
	options TreeOptions
	cache   *treeCache

	mu         sync.RWMutex
	files      map[string]treeFile        // by key
	dirs       map[string]map[string]bool // by the key of a folder ("" the top): the names in it, true for a folder
	gen        uint64                     // counts the changes this server made
	refreshing bool                       // a Refresh lists the bucket: deletions are noted in gone
	gone       map[string]uint64          // what this server deleted while a Refresh listed, with gen at the deletion
	hashList   string                     // the version of the hash list last read or written
	dirty      bool                       // hashes are known that the hash list lacks

	refreshMu sync.Mutex     // one Refresh at a time
	lastLook  atomic.Int64   // when the last Refresh began, in Unix nanoseconds
	lookMu    sync.Mutex     // guards look
	look      bool           // LookIfDue began a Refresh that runs
	flushMu   sync.Mutex     // one write of the hash list at a time
	keys      [64]sync.Mutex // the writes of a key, one after the other (by a hash of the key)
}

// TreeOptions say how a Tree keeps the working tree.
type TreeOptions struct {
	// Rescan is how old the last listing is when a request lists the bucket anew (see LookIfDue), and how often a
	// standby does (see KeepReady); 0: never (only when the tree is opened, see OpenTree).
	Rescan time.Duration
	// CacheBytes is the memory for the content of small files; 0: DefaultTreeCache.
	CacheBytes int64
	// Parallel is how many models Refresh reads at once; 0: 32.
	Parallel int
	// Log hears of a Refresh in the background that failed; nil: slog.Default().
	Log *slog.Logger
}

// The defaults of a tree in a bucket.
const (
	DefaultTreeRescan = 5 * time.Minute
	DefaultTreeCache  = 256 << 20
)

const (
	// treeSmallFile: files up to this size are kept in memory once read whole; larger ones never.
	treeSmallFile = 1 << 20
	// treeParallel is how many models Refresh reads at once by default.
	treeParallel = 32
	// treeOwn is the folder of the tree's own objects below the prefix, which is no content.
	treeOwn = ".camus"
	// hashListKey is the hash list (see Tree).
	hashListKey = treeOwn + "/hashes.json"
	// hashFlush is how often Run writes the hash list, where it lacks hashes.
	hashFlush = 30 * time.Second
)

// treeFile is a file as the listing knows it.
type treeFile struct {
	size    int64
	modTime time.Time
	version string
	hash    string // the SHA-256 (hex) of this version; "" unknown
	gen     uint64 // gen at the change of this server that made it; 0: as listed
}

// OpenTree opens the bucket as a working tree: it lists it and reads its models (see Tree.Refresh).
func OpenTree(ctx context.Context, bucket Remote, options TreeOptions) (*Tree, error) {
	if options.CacheBytes <= 0 {
		options.CacheBytes = DefaultTreeCache
	}
	if options.Parallel <= 0 {
		options.Parallel = treeParallel
	}
	if options.Log == nil {
		options.Log = slog.Default()
	}
	tree := &Tree{
		bucket: bucket, options: options, cache: newTreeCache(options.CacheBytes),
		files: map[string]treeFile{}, dirs: map[string]map[string]bool{"": {}},
	}
	if err := tree.Refresh(ctx); err != nil {
		return nil, err
	}
	return tree, nil
}

func (t *Tree) String() string { return t.bucket.String() }

// ownKey says whether a key is one of the tree's own objects, or one that is no file of a tree ("a//b", "a/").
func ownKey(key string) bool {
	return key == treeOwn || strings.HasPrefix(key, treeOwn+"/") || checkKey(key) != nil
}

// fileKey is the key of the file at resourcePath; the tree's own objects are not there.
func fileKey(resourcePath string) (string, error) {
	k, err := key(resourcePath)
	if err != nil {
		return "", err
	}
	if ownKey(k) {
		return "", resource.ErrNotFound
	}
	return k, nil
}

// writableKey is the key of the file at resourcePath for a write; the tree's own objects cannot be written.
func writableKey(resourcePath string) (string, error) {
	k, err := key(resourcePath)
	if err != nil {
		return "", err
	}
	if ownKey(k) {
		return "", fmt.Errorf("%w: %s belongs to the tree in the bucket", resource.ErrInvalidPath, resourcePath)
	}
	return k, nil
}

// file is the listed file of a key.
func (t *Tree) file(k string) (treeFile, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	entry, ok := t.files[k]
	return entry, ok
}

// Refresh lists the bucket anew: what was written or deleted beside the server shows, and the models that are new or
// changed are read into memory. What this server writes or deletes meanwhile stays as it made it. The hash list is read
// again where it changed.
func (t *Tree) Refresh(ctx context.Context) error {
	t.refreshMu.Lock()
	defer t.refreshMu.Unlock()
	t.lastLook.Store(time.Now().UnixNano())
	t.mu.Lock()
	start := t.gen
	t.refreshing, t.gone = true, map[string]uint64{}
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.refreshing, t.gone = false, nil
		t.mu.Unlock()
	}()
	listed := map[string]Info{}
	err := t.bucket.Walk(ctx, "", func(k string, info Info) error {
		if !ownKey(k) {
			listed[k] = info
		}
		return nil
	})
	if err != nil {
		return err
	}
	hashes := t.readHashList(ctx)

	t.mu.Lock()
	files := make(map[string]treeFile, len(listed))
	for k, info := range listed {
		if at, deleted := t.gone[k]; deleted && at > start {
			continue // deleted here after the listing began
		}
		old, known := t.files[k]
		if known && old.gen > start {
			files[k] = old // written here after the listing began
			continue
		}
		entry := treeFile{size: info.Size, modTime: info.ModTime, version: info.Version}
		if known && old.version == info.Version {
			entry.hash = old.hash
		} else if h, ok := hashes[k]; ok && h.Version == info.Version {
			entry.hash = h.Hash
		}
		files[k] = entry
	}
	for k, old := range t.files {
		if _, kept := files[k]; !kept && old.gen > start {
			files[k] = old // written here after the listing passed its key
		}
	}
	t.files = files
	t.dirs = map[string]map[string]bool{"": {}}
	for k := range files {
		t.link(k)
	}
	var models []string
	for k, entry := range files {
		if isModel(k) && entry.size <= treeSmallFile && !t.cache.holds(k, entry.version) {
			models = append(models, k)
		}
	}
	t.mu.Unlock()
	t.cache.retain(func(k, version string) bool {
		entry, ok := t.file(k)
		return ok && entry.version == version
	})
	sort.Strings(models)
	t.read(ctx, models)
	return nil
}

// isModel says whether a key is a model (or metadata, a navigation, a site definition): what the editorial server reads
// over the whole tree, and Refresh reads into memory.
func isModel(k string) bool {
	extension := strings.ToLower(path.Ext(k))
	return extension == ".yaml" || extension == ".yml"
}

// read reads the files of keys into memory, Parallel at once. A file that went meanwhile is left to the next Refresh.
func (t *Tree) read(ctx context.Context, keys []string) {
	work := make(chan string)
	var wg sync.WaitGroup
	for range min(t.options.Parallel, len(keys)) {
		wg.Go(func() {
			for k := range work {
				object, err := t.bucket.Get(ctx, k)
				if err != nil {
					continue
				}
				t.learn(k, object)
			}
		})
	}
	for _, k := range keys {
		if ctx.Err() != nil {
			break
		}
		work <- k
	}
	close(work)
	wg.Wait()
}

// learn takes the content of a file read whole: into memory, and into the listing with its hash, as the version read
// (which may be newer than the one listed).
func (t *Tree) learn(k string, object *Object) {
	sum := sha256.Sum256(object.Data)
	t.mu.Lock()
	entry, known := t.files[k]
	switch {
	case known && entry.version == object.Version:
		entry.hash = hex.EncodeToString(sum[:])
		t.files[k] = entry
	case known && entry.gen == 0: // changed beside the server since it was listed
		t.files[k] = treeFile{
			size: int64(len(object.Data)), modTime: object.ModTime, version: object.Version,
			hash: hex.EncodeToString(sum[:]),
		}
	default: // deleted, or written here meanwhile
		t.mu.Unlock()
		return
	}
	t.mu.Unlock()
	if len(object.Data) <= treeSmallFile {
		t.cache.put(k, object.Version, bytes.Clone(object.Data))
	}
}

// parentOf splits a key into the key of its folder ("" the top) and its name.
func parentOf(k string) (string, string) {
	if i := strings.LastIndexByte(k, '/'); i >= 0 {
		return k[:i], k[i+1:]
	}
	return "", k
}

// link enters a file into the folders above it (t.mu held). A name that is a folder stays one where a file of the same
// name comes (a bucket may hold "a" and "a/b").
func (t *Tree) link(k string) {
	dir, name := parentOf(k)
	folder := false
	for {
		names, existed := t.dirs[dir]
		if !existed {
			names = map[string]bool{}
			t.dirs[dir] = names
		}
		if folder || !names[name] {
			names[name] = folder
		}
		if dir == "" || existed {
			return
		}
		dir, name = parentOf(dir)
		folder = true
	}
}

// unlink removes a file from the folders above it, and the folders it leaves empty (t.mu held, the file already out of
// t.files).
func (t *Tree) unlink(k string) {
	if t.dirs[k] != nil {
		return // the name stays, as a folder
	}
	dir, name := parentOf(k)
	for {
		names := t.dirs[dir]
		delete(names, name)
		if len(names) > 0 || dir == "" {
			return
		}
		delete(t.dirs, dir)
		folder := dir
		dir, name = parentOf(dir)
		if _, isFile := t.files[folder]; isFile {
			t.dirs[dir][name] = false
			return
		}
	}
}

// Get reads a file: from memory where it holds the version listed, else from the bucket.
func (t *Tree) Get(ctx context.Context, resourcePath string) (*resource.Resource, error) {
	k, err := fileKey(resourcePath)
	if err != nil {
		return nil, err
	}
	entry, ok := t.file(k)
	if !ok {
		return nil, resource.ErrNotFound
	}
	if data, ok := t.cache.get(k, entry.version); ok {
		return &resource.Resource{Path: "/" + k, Data: data, Version: entry.version, ModTime: entry.modTime}, nil
	}
	object, err := t.bucket.Get(ctx, k)
	if errors.Is(err, ErrNotFound) {
		t.forget(k, entry.version)
		return nil, resource.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.learn(k, object)
	modTime := object.ModTime
	if object.Version == entry.version {
		modTime = entry.modTime
	}
	return &resource.Resource{Path: "/" + k, Data: object.Data, Version: object.Version, ModTime: modTime}, nil
}

// forget takes a file out of the listing that went beside the server, unless it is another version by now.
func (t *Tree) forget(k, version string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if entry, ok := t.files[k]; ok && entry.version == version {
		delete(t.files, k)
		t.unlink(k)
	}
	t.cache.drop(k)
}

// Exists says whether the listing holds the file.
func (t *Tree) Exists(_ context.Context, resourcePath string) (bool, error) {
	k, err := fileKey(resourcePath)
	if errors.Is(err, resource.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, ok := t.file(k)
	return ok, nil
}

// Stat tells size, time and version of a file, as listed.
func (t *Tree) Stat(_ context.Context, resourcePath string) (*resource.Stat, error) {
	k, err := fileKey(resourcePath)
	if err != nil {
		return nil, err
	}
	entry, ok := t.file(k)
	if !ok {
		return nil, resource.ErrNotFound
	}
	return &resource.Stat{Size: entry.size, ModTime: entry.modTime, Version: entry.version}, nil
}

// List lists a folder; one that holds no file is not there (resource.ErrNotFound), except the top.
func (t *Tree) List(_ context.Context, dir string) ([]resource.Entry, error) {
	cleaned, err := resource.Clean(dir)
	if err != nil {
		return nil, err
	}
	k := strings.TrimPrefix(cleaned, "/")
	if k != "" && ownKey(k) {
		return nil, resource.ErrNotFound
	}
	t.mu.RLock()
	names, ok := t.dirs[k]
	out := make([]resource.Entry, 0, len(names))
	for name, folder := range names {
		out = append(out, resource.Entry{Name: name, IsDir: folder})
	}
	t.mu.RUnlock()
	if !ok {
		return nil, resource.ErrNotFound
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Open opens a file for reading: from memory where it holds it, else in ranges from the bucket.
func (t *Tree) Open(ctx context.Context, resourcePath string) (*resource.File, error) {
	k, err := fileKey(resourcePath)
	if err != nil {
		return nil, err
	}
	entry, ok := t.file(k)
	if !ok {
		return nil, resource.ErrNotFound
	}
	if data, ok := t.cache.get(k, entry.version); ok {
		return &resource.File{
			ReadSeeker: bytes.NewReader(data), Size: int64(len(data)), ModTime: entry.modTime, Version: entry.version,
		}, nil
	}
	reader, err := t.bucket.Open(ctx, k)
	if errors.Is(err, ErrNotFound) {
		t.forget(k, entry.version)
		return nil, resource.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	modTime := entry.modTime
	if reader.Version() != entry.version { // changed beside the server since it was listed
		modTime = reader.ModTime()
		t.changed(k, entry.version, Info{Size: reader.Size(), ModTime: modTime, Version: reader.Version()})
	}
	return &resource.File{
		ReadSeeker: reader, Size: reader.Size(), ModTime: modTime, Version: reader.Version(), Closer: reader,
	}, nil
}

// changed takes another version of a file, found beside the server, into the listing in place of version.
func (t *Tree) changed(k, version string, info Info) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if entry, ok := t.files[k]; ok && entry.version == version {
		t.files[k] = treeFile{size: info.Size, modTime: info.ModTime, version: info.Version}
	}
}

// keyLock is the lock of the writes of a key: those of this server to one file go one after the other, so that one of
// them does not fail over the version another one just wrote.
func (t *Tree) keyLock(k string) *sync.Mutex {
	h := fnv.New32a()
	_, _ = h.Write([]byte(k))
	return &t.keys[h.Sum32()%uint32(len(t.keys))]
}

// match is the condition of a write of a key: over the version listed, or where none is only where there is none.
func (t *Tree) match(k string) string {
	if entry, ok := t.file(k); ok {
		return entry.version
	}
	return Absent
}

// conflicted handles a write that found another version than the listing (or one where it lists none): the listing
// takes the object as it is, and the write fails with resource.ErrChanged.
func (t *Tree) conflicted(ctx context.Context, k, resourcePath string) error {
	info, err := t.bucket.Head(ctx, k)
	t.mu.Lock()
	switch {
	case errors.Is(err, ErrNotFound):
		if _, ok := t.files[k]; ok {
			delete(t.files, k)
			t.unlink(k)
		}
	case err == nil:
		if _, ok := t.files[k]; !ok {
			t.link(k)
		}
		t.files[k] = treeFile{size: info.Size, modTime: info.ModTime, version: info.Version}
	}
	t.mu.Unlock()
	t.cache.drop(k)
	return fmt.Errorf("%s: %w", resourcePath, resource.ErrChanged)
}

// wrote takes a file this server wrote into the listing, with its hash.
func (t *Tree) wrote(k string, info *Info, hash string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.gen++
	if _, ok := t.files[k]; !ok {
		t.link(k)
	}
	t.files[k] = treeFile{size: info.Size, modTime: info.ModTime, version: info.Version, hash: hash, gen: t.gen}
	t.dirty = t.dirty || listsHash(k, info.Size)
}

// listsHash says whether the hash list keeps the hash of a file: of every one but the models Refresh reads anyway.
func listsHash(k string, size int64) bool { return !isModel(k) || size > treeSmallFile }

// Put writes a file, over the version listed (see Tree).
func (t *Tree) Put(ctx context.Context, resourcePath string, data []byte) error {
	k, err := writableKey(resourcePath)
	if err != nil {
		return err
	}
	lock := t.keyLock(k)
	lock.Lock()
	defer lock.Unlock()
	info, err := t.bucket.Write(ctx, k, bytes.NewReader(data), int64(len(data)), t.match(k))
	if errors.Is(err, ErrExists) || errors.Is(err, ErrChanged) {
		return t.conflicted(ctx, k, resourcePath)
	}
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	t.wrote(k, info, hex.EncodeToString(sum[:]))
	if len(data) <= treeSmallFile {
		t.cache.put(k, info.Version, bytes.Clone(data))
	}
	return nil
}

// PutStream writes a large file from content without holding it in memory: through a temporary file, from which it
// goes up in parts, with the hash of what went up (the sum given is not trusted).
func (t *Tree) PutStream(ctx context.Context, resourcePath string, content io.Reader, _ string) error {
	k, err := writableKey(resourcePath)
	if err != nil {
		return err
	}
	spool, err := os.CreateTemp("", "camus-upload-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = spool.Close()
		_ = os.Remove(spool.Name())
	}()
	sum := sha256.New()
	size, err := io.Copy(io.MultiWriter(spool, sum), content)
	if err != nil {
		return err
	}
	lock := t.keyLock(k)
	lock.Lock()
	defer lock.Unlock()
	info, err := t.bucket.Write(ctx, k, spool, size, t.match(k))
	if errors.Is(err, ErrExists) || errors.Is(err, ErrChanged) {
		return t.conflicted(ctx, k, resourcePath)
	}
	if err != nil {
		return err
	}
	t.wrote(k, info, hex.EncodeToString(sum.Sum(nil)))
	t.cache.drop(k)
	return nil
}

// Delete deletes a file (resource.ErrNotFound: there is none). One the listing does not hold yet, written beside the
// server, is deleted as well.
func (t *Tree) Delete(ctx context.Context, resourcePath string) error {
	k, err := writableKey(resourcePath)
	if err != nil {
		return err
	}
	lock := t.keyLock(k)
	lock.Lock()
	defer lock.Unlock()
	if _, ok := t.file(k); !ok {
		if _, err := t.bucket.Head(ctx, k); errors.Is(err, ErrNotFound) {
			return resource.ErrNotFound
		} else if err != nil {
			return err
		}
	}
	if err := t.bucket.Delete(ctx, k); err != nil {
		return err
	}
	t.mu.Lock()
	t.gen++
	if t.refreshing {
		t.gone[k] = t.gen
	}
	if _, ok := t.files[k]; ok {
		delete(t.files, k)
		t.unlink(k)
	}
	t.mu.Unlock()
	t.cache.drop(k)
	return nil
}

// ContentHash returns the SHA-256 of a file (see resource.ContentHasher): as it is known, else read from memory or
// from the bucket, and then known for the hash list.
func (t *Tree) ContentHash(ctx context.Context, resourcePath string) (string, bool, error) {
	k, err := fileKey(resourcePath)
	if err != nil {
		return "", false, err
	}
	entry, ok := t.file(k)
	if !ok {
		return "", false, resource.ErrNotFound
	}
	if entry.hash != "" {
		return entry.hash, true, nil
	}
	sum := sha256.New()
	version := entry.version
	if data, ok := t.cache.get(k, entry.version); ok {
		sum.Write(data)
	} else {
		reader, err := t.bucket.Open(ctx, k)
		if errors.Is(err, ErrNotFound) {
			t.forget(k, entry.version)
			return "", false, resource.ErrNotFound
		}
		if err != nil {
			return "", false, err
		}
		defer reader.Close()
		if _, err := io.Copy(sum, reader); err != nil {
			return "", false, err
		}
		if version = reader.Version(); version != entry.version {
			t.changed(k, entry.version, Info{Size: reader.Size(), ModTime: reader.ModTime(), Version: version})
		}
	}
	hash := hex.EncodeToString(sum.Sum(nil))
	t.mu.Lock()
	if known, ok := t.files[k]; ok && known.version == version {
		known.hash = hash
		t.files[k] = known
		t.dirty = t.dirty || listsHash(k, known.size)
	}
	t.mu.Unlock()
	return hash, true, nil
}

// listedHash is the hash of a version of a file in the hash list.
type listedHash struct {
	Version string `json:"v"`
	Hash    string `json:"h"`
}

// readHashList reads the hash list where it changed since it was last read or written; nil where it did not, or there
// is none, or it cannot be read (the hashes are then read from the files again, as needed).
func (t *Tree) readHashList(ctx context.Context) map[string]listedHash {
	t.mu.RLock()
	last := t.hashList
	t.mu.RUnlock()
	object, err := t.bucket.GetChanged(ctx, hashListKey, last)
	if err != nil || object == nil {
		return nil
	}
	var hashes map[string]listedHash
	if json.Unmarshal(object.Data, &hashes) != nil {
		return nil
	}
	t.mu.Lock()
	t.hashList = object.Version
	t.mu.Unlock()
	return hashes
}

// FlushHashes writes the hash list where hashes are known that it lacks.
func (t *Tree) FlushHashes(ctx context.Context) error {
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	t.mu.Lock()
	if !t.dirty {
		t.mu.Unlock()
		return nil
	}
	hashes := make(map[string]listedHash, len(t.files))
	for k, entry := range t.files {
		if entry.hash != "" && listsHash(k, entry.size) {
			hashes[k] = listedHash{Version: entry.version, Hash: entry.hash}
		}
	}
	t.dirty = false
	t.mu.Unlock()
	data, err := json.Marshal(hashes)
	if err == nil {
		var info *Info
		info, err = t.bucket.Write(ctx, hashListKey, bytes.NewReader(data), int64(len(data)), Always)
		if err == nil {
			t.mu.Lock()
			t.hashList = info.Version
			t.mu.Unlock()
			return nil
		}
	}
	t.mu.Lock()
	t.dirty = true
	t.mu.Unlock()
	return fmt.Errorf("the hash list of %s: %w", t, err)
}

// LookIfDue lists the bucket anew in the background where the last listing began Rescan ago or longer (or the clock
// went back), unless one runs already. The editorial server calls it for the requests of the editors (see
// resource.VFS.LookIfDue), not by a timer: while nobody works, the tree lists nothing. The request does not wait for
// it: the listing it knows stays true for what the server wrote, and what was written beside it shows a moment later.
func (t *Tree) LookIfDue() {
	if t.options.Rescan <= 0 {
		return
	}
	if since := time.Duration(time.Now().UnixNano() - t.lastLook.Load()); since >= 0 && since < t.options.Rescan {
		return
	}
	t.lookMu.Lock()
	defer t.lookMu.Unlock()
	if t.look {
		return
	}
	t.look = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := t.Refresh(ctx); err != nil {
			t.options.Log.Warn("working tree in a bucket: listing it anew failed", "bucket", t.String(), "err", err)
		}
		t.lookMu.Lock()
		t.look = false
		t.lookMu.Unlock()
	}()
}

// Run keeps the tree until ctx ends: it writes the hash list where it lacks hashes, and once more at the end. The
// requests list the bucket anew (see LookIfDue).
func (t *Tree) Run(ctx context.Context) { t.run(ctx, false) }

// KeepReady keeps the tree as Run does, and lists the bucket anew every Rescan besides, for a standby that gets no
// requests and is to begin at once when it leads, with the models read that changed meanwhile.
func (t *Tree) KeepReady(ctx context.Context) { t.run(ctx, true) }

func (t *Tree) run(ctx context.Context, rescanning bool) {
	flush := time.NewTicker(hashFlush)
	defer flush.Stop()
	var rescan <-chan time.Time
	if rescanning && t.options.Rescan > 0 {
		ticker := time.NewTicker(t.options.Rescan)
		defer ticker.Stop()
		rescan = ticker.C
	}
	for {
		select {
		case <-ctx.Done():
			last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			if err := t.FlushHashes(last); err != nil {
				t.options.Log.Warn("working tree in a bucket", "err", err)
			}
			cancel()
			return
		case <-rescan:
			if err := t.Refresh(ctx); err != nil && ctx.Err() == nil {
				t.options.Log.Warn("working tree in a bucket: listing it anew failed", "bucket", t.String(), "err", err)
			}
		case <-flush.C:
			if err := t.FlushHashes(ctx); err != nil && ctx.Err() == nil {
				t.options.Log.Warn("working tree in a bucket", "err", err)
			}
		}
	}
}

// treeCache keeps the content of small files in memory, each in one version, up to a number of bytes; what was used
// least recently goes first.
type treeCache struct {
	mu    sync.Mutex
	limit int64
	used  int64
	items map[string]*list.Element
	order *list.List // of *treeCached, the most recently used in front
}

type treeCached struct {
	key, version string
	data         []byte
}

func newTreeCache(limit int64) *treeCache {
	return &treeCache{limit: limit, items: map[string]*list.Element{}, order: list.New()}
}

// get returns a copy of the content of the version of a file, where it is held.
func (c *treeCache) get(k, version string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	element, ok := c.items[k]
	if !ok || element.Value.(*treeCached).version != version {
		return nil, false
	}
	c.order.MoveToFront(element)
	return bytes.Clone(element.Value.(*treeCached).data), true
}

// holds says whether the version of a file is held.
func (c *treeCache) holds(k, version string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	element, ok := c.items[k]
	return ok && element.Value.(*treeCached).version == version
}

// put keeps the content of a version of a file (which no one may change afterwards), in place of another version.
func (c *treeCache) put(k, version string, data []byte) {
	if int64(len(data)) > c.limit {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.remove(k)
	c.items[k] = c.order.PushFront(&treeCached{key: k, version: version, data: data})
	c.used += int64(len(data))
	for c.used > c.limit {
		c.remove(c.order.Back().Value.(*treeCached).key)
	}
}

// drop forgets a file.
func (c *treeCache) drop(k string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.remove(k)
}

// retain forgets every file whose version keep does not want any more.
func (c *treeCache) retain(keep func(k, version string) bool) {
	c.mu.Lock()
	var held []*treeCached
	for _, element := range c.items {
		held = append(held, element.Value.(*treeCached))
	}
	c.mu.Unlock()
	for _, item := range held {
		if !keep(item.key, item.version) {
			c.mu.Lock()
			if element, ok := c.items[item.key]; ok && element.Value.(*treeCached).version == item.version {
				c.remove(item.key)
			}
			c.mu.Unlock()
		}
	}
}

func (c *treeCache) remove(k string) {
	if element, ok := c.items[k]; ok {
		c.used -= int64(len(element.Value.(*treeCached).data))
		c.order.Remove(element)
		delete(c.items, k)
	}
}

var (
	_ resource.ReadWriter    = (*Tree)(nil)
	_ resource.StreamWriter  = (*Tree)(nil)
	_ resource.Opener        = (*Tree)(nil)
	_ resource.Stater        = (*Tree)(nil)
	_ resource.ContentHasher = (*Tree)(nil)
)
