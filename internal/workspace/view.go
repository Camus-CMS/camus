package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// Base is the live state a workspace stands on: the active release (publish.ReleaseDriver).
type Base interface {
	resource.Driver
	// Revision is the ID of the release ("" while nothing is live).
	Revision() string
	// Hash returns the SHA-256 (hex) of a file without reading it; resource.ErrNotFound where there is none.
	Hash(ctx context.Context, p string) (string, error)
	// Blob returns a content by its SHA-256, as this or an earlier release holds it: what a file was when a workspace
	// first changed it (see View.Sides). It is gone with the releases that held it.
	Blob(ctx context.Context, hash string) ([]byte, error)
}

// change is what a workspace did to one file.
type change struct {
	// Base: the SHA-256 of the file as it was live when the workspace first changed it ("" where there was none).
	Base string `json:"base,omitempty"`
	// Hash: the SHA-256 of its content in the workspace ("" where the workspace deleted it).
	Hash string    `json:"hash,omitempty"`
	Size int64     `json:"size,omitempty"`
	At   time.Time `json:"at"`
	By   string    `json:"by,omitempty"` // who changed it last
}

// index is the file of a layer that lists its changes.
type index struct {
	Files map[string]change `json:"files"`
	// Settled: the release the changes were last compared with; those that went live then were dropped (see settle).
	Settled string `json:"settled,omitempty"`
}

// The files of a layer in the storage of its workspace. The content of a file lies under its hash: the index names it,
// so a file and its entry never disagree, whatever a crash interrupts.
const (
	indexFile  = "/index.json"
	objectsDir = "/objects"
)

func objectPath(hash string) string { return objectsDir + "/" + hash[:2] + "/" + hash }

// layer is what a workspace changed: its index, and the content of its files.
type layer struct {
	store resource.ReadWriter // the storage of the workspace
	mu    sync.Mutex
	index *index // nil until it is read
	// writing counts the contents being written that are not recorded yet, by hash: forget keeps them.
	writing map[string]int
}

// load reads the index once. The caller holds mu.
func (l *layer) load(ctx context.Context) error {
	if l.index != nil {
		return nil
	}
	loaded := &index{Files: map[string]change{}}
	switch stored, err := l.store.Get(ctx, indexFile); {
	case errors.Is(err, resource.ErrNotFound):
	case err != nil:
		return err
	default:
		if err := json.Unmarshal(stored.Data, loaded); err != nil {
			return fmt.Errorf("the index of the workspace cannot be read: %w", err)
		}
		if loaded.Files == nil {
			loaded.Files = map[string]change{}
		}
	}
	l.index = loaded
	return nil
}

// save writes the index. The caller holds mu.
func (l *layer) save(ctx context.Context) error {
	data, err := json.Marshal(l.index)
	if err != nil {
		return err
	}
	return l.store.Put(ctx, indexFile, data)
}

// get returns the change of a file, if the workspace made one.
func (l *layer) get(ctx context.Context, resourcePath string) (change, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.load(ctx); err != nil {
		return change{}, false, err
	}
	c, ok := l.index.Files[resourcePath]
	return c, ok, nil
}

// snapshot returns a copy of the changes.
func (l *layer) snapshot(ctx context.Context) (map[string]change, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.load(ctx); err != nil {
		return nil, err
	}
	out := make(map[string]change, len(l.index.Files))
	for p, c := range l.index.Files {
		out[p] = c
	}
	return out, nil
}

// forget drops the content of hash unless a change still names it, or it is being written. The caller holds mu.
func (l *layer) forget(ctx context.Context, hash string) {
	if hash == "" || l.writing[hash] > 0 {
		return
	}
	for _, c := range l.index.Files {
		if c.Hash == hash {
			return
		}
	}
	_ = l.store.Delete(ctx, objectPath(hash)) // what is left over takes room, nothing else
}

// liveHash returns the hash of a file live ("" where there is none).
func liveHash(ctx context.Context, base Base, resourcePath string) (string, error) {
	hash, err := base.Hash(ctx, resourcePath)
	if errors.Is(err, resource.ErrNotFound) {
		return "", nil
	}
	return hash, err
}

// settle drops the changes that are live now, as they are in the workspace (published, or made the same way
// elsewhere): once per release.
func (l *layer) settle(ctx context.Context, base Base) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.load(ctx); err != nil {
		return err
	}
	if l.index.Settled == base.Revision() {
		return nil
	}
	var gone []string
	for resourcePath, ch := range l.index.Files {
		live, err := liveHash(ctx, base, resourcePath)
		if err != nil {
			return err
		}
		if live == ch.Hash {
			delete(l.index.Files, resourcePath)
			gone = append(gone, ch.Hash)
		}
	}
	l.index.Settled = base.Revision()
	if err := l.save(ctx); err != nil {
		return err
	}
	for _, hash := range gone {
		l.forget(ctx, hash)
	}
	return nil
}

// View is a workspace as its members see it: the live state with its changes laid over it. It is made for one request
// (see Manager.Enter), with the release that is live then. Writing changes the workspace, within its paths only.
type View struct {
	workspace *Workspace
	layer     *layer
	base      Base
	sites     *site.Registry
}

// Workspace returns the workspace the view shows.
func (v *View) Workspace() *Workspace { return v.workspace }

// Live returns the live state under the view.
func (v *View) Live() Base { return v.base }

func version(c change) string { return "ws-" + c.Hash[:16] }

// Get reads a file: the workspace's, or the live one.
func (v *View) Get(ctx context.Context, p string) (*resource.Resource, error) {
	cleaned, err := resource.Clean(p)
	if err != nil {
		return nil, err
	}
	ch, ok, err := v.layer.get(ctx, cleaned)
	if err != nil {
		return nil, err
	}
	if !ok {
		return v.base.Get(ctx, cleaned)
	}
	if ch.Hash == "" {
		return nil, resource.ErrNotFound
	}
	stored, err := v.layer.store.Get(ctx, objectPath(ch.Hash))
	if err != nil {
		return nil, fmt.Errorf("the workspace lacks the content of %s: %w", cleaned, err)
	}
	return &resource.Resource{Path: cleaned, Data: stored.Data, Version: version(ch), ModTime: ch.At}, nil
}

// Exists reports whether the file exists in the workspace.
func (v *View) Exists(ctx context.Context, p string) (bool, error) {
	cleaned, err := resource.Clean(p)
	if err != nil {
		return false, err
	}
	c, ok, err := v.layer.get(ctx, cleaned)
	if err != nil || ok {
		return ok && c.Hash != "", err
	}
	return v.base.Exists(ctx, cleaned)
}

// Open opens a file for streaming.
func (v *View) Open(ctx context.Context, p string) (*resource.File, error) {
	cleaned, err := resource.Clean(p)
	if err != nil {
		return nil, err
	}
	ch, ok, err := v.layer.get(ctx, cleaned)
	if err != nil {
		return nil, err
	}
	if !ok {
		return resource.Open(ctx, v.base, cleaned)
	}
	if ch.Hash == "" {
		return nil, resource.ErrNotFound
	}
	file, err := resource.Open(ctx, v.layer.store, objectPath(ch.Hash))
	if err != nil {
		return nil, fmt.Errorf("the workspace lacks the content of %s: %w", cleaned, err)
	}
	file.ModTime, file.Version = ch.At, version(ch)
	return file, nil
}

// Stat returns size, time and version of a file without reading it.
func (v *View) Stat(ctx context.Context, p string) (*resource.Stat, error) {
	cleaned, err := resource.Clean(p)
	if err != nil {
		return nil, err
	}
	ch, ok, err := v.layer.get(ctx, cleaned)
	if err != nil {
		return nil, err
	}
	if !ok {
		return resource.StatOf(ctx, v.base, cleaned)
	}
	if ch.Hash == "" {
		return nil, resource.ErrNotFound
	}
	return &resource.Stat{Size: ch.Size, ModTime: ch.At, Version: version(ch)}, nil
}

// ContentHash returns the SHA-256 of a file without reading it (see resource.ContentHasher): the workspace knows that
// of its own files, the release that of the others.
func (v *View) ContentHash(ctx context.Context, p string) (string, bool, error) {
	cleaned, err := resource.Clean(p)
	if err != nil {
		return "", false, err
	}
	ch, ok, err := v.layer.get(ctx, cleaned)
	switch {
	case err != nil:
		return "", false, err
	case !ok:
		hash, err := v.base.Hash(ctx, cleaned)
		return hash, true, err
	case ch.Hash == "":
		return "", false, resource.ErrNotFound
	}
	return ch.Hash, true, nil
}

// List lists a directory: what is live in it, with what the workspace added and without what it deleted. A folder
// shows as long as a file is left in it.
func (v *View) List(ctx context.Context, dir string) ([]resource.Entry, error) {
	cleaned, err := resource.Clean(dir)
	if err != nil {
		return nil, err
	}
	live, err := v.base.List(ctx, cleaned)
	if err != nil && !errors.Is(err, resource.ErrNotFound) {
		return nil, err
	}
	found := err == nil
	key := func(e resource.Entry) string {
		if e.IsDir {
			return e.Name + "/"
		}
		return e.Name
	}
	merged := map[string]resource.Entry{}
	for _, e := range live {
		merged[key(e)] = e
	}
	files, err := v.layer.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimSuffix(cleaned, "/") + "/"
	thinned := map[string]bool{} // live folders something was deleted in
	given := map[string]bool{}   // folders the workspace put a file in
	for p, ch := range files {
		rest, ok := strings.CutPrefix(p, prefix)
		if !ok {
			continue
		}
		name, _, deeper := strings.Cut(rest, "/")
		switch {
		case ch.Hash == "" && deeper:
			thinned[name] = true
		case ch.Hash == "":
			delete(merged, name)
		case deeper:
			merged[name+"/"] = resource.Entry{Name: name, IsDir: true}
			given[name] = true
			found = true
		default:
			merged[name] = resource.Entry{Name: name}
			found = true
		}
	}
	for name := range thinned {
		if given[name] {
			continue
		}
		if _, ok := merged[name+"/"]; !ok {
			continue
		}
		left, err := v.holdsFiles(ctx, path.Join(cleaned, name))
		if err != nil {
			return nil, err
		}
		if !left {
			delete(merged, name+"/")
		}
	}
	if !found && len(merged) == 0 {
		return nil, resource.ErrNotFound
	}
	out := make([]resource.Entry, 0, len(merged))
	for _, e := range merged {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// holdsFiles says whether a file is left in dir or below.
func (v *View) holdsFiles(ctx context.Context, dir string) (bool, error) {
	entries, err := v.List(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if !e.IsDir {
			return true, nil
		}
		if left, err := v.holdsFiles(ctx, path.Join(dir, e.Name)); err != nil || left {
			return left, err
		}
	}
	return false, nil
}

// writable cleans a path the workspace is to change, and refuses one outside its paths.
func (v *View) writable(p string) (string, error) {
	cleaned, err := resource.Clean(p)
	if err != nil {
		return "", err
	}
	if !v.workspace.Covers(v.sites, cleaned) {
		return "", fmt.Errorf("%w: %s", ErrOutside, cleaned)
	}
	return cleaned, nil
}

// Put writes a file into the workspace.
func (v *View) Put(ctx context.Context, p string, data []byte) error {
	cleaned, err := v.writable(p)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	return v.write(ctx, cleaned, hash, func() (int64, error) {
		return int64(len(data)), v.layer.store.Put(ctx, objectPath(hash), data)
	})
}

// PutStream writes a large file into the workspace as a stream; sum is the SHA-256 of its content.
func (v *View) PutStream(ctx context.Context, p string, reader io.Reader, sum string) error {
	cleaned, err := v.writable(p)
	if err != nil {
		return err
	}
	if len(sum) != sha256.Size*2 {
		return fmt.Errorf("the hash of %s is missing", cleaned)
	}
	return v.write(ctx, cleaned, sum, func() (int64, error) {
		counted := &counter{r: reader}
		err := resource.PutStream(ctx, v.layer.store, objectPath(sum), counted, sum)
		return counted.n, err
	})
}

// counter counts what is read through it: the size of a file written as a stream.
type counter struct {
	r io.Reader
	n int64
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// write stores the content of a file under its hash (store, which returns its size) and then records the change. The
// content is written before the index is locked, so a large upload holds up nobody; until it is recorded, nothing
// drops it (see forget). A file that is back to its live state is no change any more.
func (v *View) write(ctx context.Context, cleaned, hash string, store func() (int64, error)) error {
	lay := v.layer
	lay.mu.Lock()
	if lay.writing == nil {
		lay.writing = map[string]int{}
	}
	lay.writing[hash]++
	lay.mu.Unlock()
	unneeded := false // the content stored is no change: dropped once nothing writes it any more
	defer func() {
		lay.mu.Lock()
		if lay.writing[hash]--; lay.writing[hash] == 0 {
			delete(lay.writing, hash)
		}
		if unneeded {
			lay.forget(ctx, hash)
		}
		lay.mu.Unlock()
	}()
	size, err := store()
	if err != nil {
		return err
	}
	lay.mu.Lock()
	defer lay.mu.Unlock()
	if err := lay.load(ctx); err != nil {
		return err
	}
	before, had := lay.index.Files[cleaned]
	base := before.Base
	if !had {
		if base, err = liveHash(ctx, v.base, cleaned); err != nil {
			return err
		}
	}
	if hash == base {
		if had {
			delete(lay.index.Files, cleaned)
			if err := lay.save(ctx); err != nil {
				return err
			}
		}
		unneeded = true
		lay.forget(ctx, before.Hash)
		return nil
	}
	lay.index.Files[cleaned] = change{Base: base, Hash: hash, Size: size, At: time.Now().UTC(), By: authz.UserFrom(ctx)}
	if err := lay.save(ctx); err != nil {
		return err
	}
	if had {
		lay.forget(ctx, before.Hash)
	}
	return nil
}

// Delete deletes a file in the workspace.
func (v *View) Delete(ctx context.Context, p string) error {
	cleaned, err := v.writable(p)
	if err != nil {
		return err
	}
	lay := v.layer
	lay.mu.Lock()
	defer lay.mu.Unlock()
	if err := lay.load(ctx); err != nil {
		return err
	}
	before, had := lay.index.Files[cleaned]
	base := before.Base
	switch {
	case had && before.Hash == "":
		return resource.ErrNotFound
	case !had:
		live, err := liveHash(ctx, v.base, cleaned)
		if err != nil {
			return err
		}
		if live == "" {
			return resource.ErrNotFound
		}
		base = live
	}
	if base == "" { // a file the workspace added: as if it had never been
		delete(lay.index.Files, cleaned)
	} else {
		lay.index.Files[cleaned] = change{Base: base, At: time.Now().UTC(), By: authz.UserFrom(ctx)}
	}
	if err := lay.save(ctx); err != nil {
		return err
	}
	lay.forget(ctx, before.Hash)
	return nil
}

// MakeDir refuses: a workspace has no empty folders, as a release has none; a folder comes into being with its
// first file.
func (v *View) MakeDir(context.Context, string) error { return resource.ErrNoEmptyFolders }

// PruneEmptyDirs has nothing to do: a folder of the workspace is gone with its last file.
func (v *View) PruneEmptyDirs(context.Context, string) error { return nil }
