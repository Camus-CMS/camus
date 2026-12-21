// Package trash keeps for some days what the editors delete from the working tree or a workspace: a page, a file, a
// folder with all that was in it, or a whole site with its definition, as it was when it went, together with the drafts
// of its pages and what the deletion changed elsewhere (the translations that name a new original). Whoever may change
// that place again brings it back from there (see admin/trash_api.go). That matters most for what was never published,
// which no release holds; what a release holds comes back from it too (see publish.Restore), but as it was published,
// not as it was deleted.
//
// The trash lives in a storage of its own (configured like the drafts, not mounted into the virtual file system): one
// folder per deletion, with the contents of its files and a JSON file that tells what they were, written last, so
// that a deletion is in the trash whole or not at all. What is older than the days the trash keeps goes; when it would
// hold more than its size, the oldest deletions go first; a deletion larger than the whole size is not kept (the
// deletion happens all the same, and says so).
package trash

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/resource"
)

// What was deleted.
const (
	KindPage   = "page"
	KindFile   = "file"
	KindFolder = "folder"
	KindSite   = "site"
)

// Errors of the trash.
var (
	ErrNotFound = errors.New("not in the trash")
	ErrTooLarge = errors.New("too large for the trash")
)

// itemFile is the name of the JSON file of a deletion in its folder.
const itemFile = "item.json"

var idPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// File is a file of a deletion: where it was, how large it was, and the SHA-256 (hex) of its content.
type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	Sum  string `json:"sum"`
}

// Draft is a draft of a deleted page, kept with it. Current: it stood on the page as it was deleted, and so it stands
// on the page brought back.
type Draft struct {
	draft.Draft
	Current bool `json:"current,omitempty"`
}

// Relink is a page that the deletion of its original gave another original, or made an original itself: the fields of
// its metadata that link it as a translation, as they were (Meta), and the original the deletion gave it (Now, as
// translation_of says it; "" where it made the page an original).
type Relink struct {
	Path string            `json:"path"`
	Meta map[string]string `json:"meta"`
	Now  string            `json:"now,omitempty"`
}

// Item is a deletion: what the editor deleted (Path, Kind) with all its files.
type Item struct {
	ID   string `json:"id"`
	Path string `json:"path"` // the page, the file, the folder, or the folder of the site
	Kind string `json:"kind"` // page | file | folder | site
	Site string `json:"site,omitempty"`
	// Title: the title of a page or a site, as it was.
	Title string `json:"title,omitempty"`
	// Workspace: the workspace it was deleted from ("": the working tree), and where it comes back.
	Workspace string    `json:"workspace,omitempty"`
	User      string    `json:"user"`
	Deleted   time.Time `json:"deleted"`
	Files     []File    `json:"files"`
	// Drafts: every user's drafts of its pages, which went with them.
	Drafts []Draft `json:"drafts,omitempty"`
	// Relinks: the pages whose links as translations the deletion changed.
	Relinks []Relink `json:"relinks,omitempty"`
	Size    int64    `json:"size"` // of all its files and drafts
}

// draftsSize is what the drafts of a deletion take of the trash.
func draftsSize(drafts []Draft) int64 {
	var size int64
	for _, kept := range drafts {
		size += int64(len(kept.Data) + len(kept.Origin))
	}
	return size
}

// Expires is when the trash lets the deletion go.
func (it *Item) Expires(keep time.Duration) time.Time { return it.Deleted.Add(keep) }

// Store is the trash: a storage (a directory, memory, a table or a bucket: the drivers of the mounts) that keeps the
// deletions for Keep, together at most MaxSize bytes.
type Store struct {
	rw      resource.ReadWriter
	keep    time.Duration
	maxSize int64
	// Now returns the time of day (default time.Now); tests fix it.
	Now func() time.Time

	mu sync.Mutex
	// items are the deletions in the trash by ID, read from the storage once (nil until then): one editorial server
	// works at a time, and it changes the trash only through the Store.
	items map[string]*Item
}

// New keeps the deletions in rw, each for keep, together at most maxSize bytes.
func New(rw resource.ReadWriter, keep time.Duration, maxSize int64) *Store {
	return &Store{rw: rw, keep: keep, maxSize: maxSize}
}

// Keep is how long the trash keeps a deletion.
func (s *Store) Keep() time.Duration { return s.keep }

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func contentOf(id string, index int) string { return "/" + id + "/" + strconv.Itoa(index) }

// Put keeps the files of a deletion (the paths of item.Files, with Path, Kind and who deleted it) as src holds them,
// before they are deleted, and its drafts and relinks as item has them. It returns the item as the trash keeps it: with
// an ID, the time and the sizes and sums of its files. To make room, the oldest deletions go. ErrTooLarge: the files
// and drafts together are larger than the whole trash, and nothing is kept.
func (s *Store) Put(ctx context.Context, item Item, src resource.Driver) (*Item, error) {
	paths := make([]string, 0, len(item.Files))
	for _, file := range item.Files {
		paths = append(paths, file.Path)
	}
	total, err := sizeOf(ctx, src, paths)
	if err != nil {
		return nil, err
	}
	total += draftsSize(item.Drafts)
	if total > s.maxSize {
		return nil, fmt.Errorf("%w: %d bytes, the trash holds %d", ErrTooLarge, total, s.maxSize)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(ctx); err != nil {
		return nil, err
	}
	if err := s.makeRoom(ctx, total); err != nil {
		return nil, err
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	item.ID, item.Deleted, item.Size = id, s.now().UTC().Truncate(time.Second), draftsSize(item.Drafts)
	item.Files = slices.Clone(item.Files)
	for index := range item.Files {
		file := &item.Files[index]
		file.Size, file.Sum, err = s.copyIn(ctx, src, file.Path, contentOf(id, index))
		if err != nil {
			s.drop(ctx, id, index)
			return nil, fmt.Errorf("trash: keep %s: %w", file.Path, err)
		}
		item.Size += file.Size
	}
	data, err := json.MarshalIndent(&item, "", "  ")
	if err == nil {
		err = s.rw.Put(ctx, "/"+id+"/"+itemFile, data)
	}
	if err != nil {
		s.drop(ctx, id, len(item.Files))
		return nil, fmt.Errorf("trash: keep %s: %w", item.Path, err)
	}
	s.items[id] = &item
	return &item, nil
}

// Fits says whether the files at paths in src fit into the trash together (see ErrTooLarge).
func (s *Store) Fits(ctx context.Context, src resource.Driver, paths []string) (bool, error) {
	total, err := sizeOf(ctx, src, paths)
	return total <= s.maxSize, err
}

// sizeOf is the size of the files at paths in src together.
func sizeOf(ctx context.Context, src resource.Driver, paths []string) (int64, error) {
	var total int64
	for _, p := range paths {
		stat, err := resource.StatOf(ctx, src, p)
		if err != nil {
			return 0, fmt.Errorf("trash: %s: %w", p, err)
		}
		total += stat.Size
	}
	return total, nil
}

// copyIn copies the file at from in src to the content to, and returns its size and SHA-256.
func (s *Store) copyIn(ctx context.Context, src resource.Driver, from, to string) (int64, string, error) {
	file, err := resource.Open(ctx, src, from)
	if err != nil {
		return 0, "", err
	}
	defer file.Close()
	counted := &counting{r: file, hash: sha256.New()}
	if err := resource.PutStream(ctx, s.rw, to, counted, ""); err != nil {
		return 0, "", err
	}
	return counted.n, hex.EncodeToString(counted.hash.Sum(nil)), nil
}

// counting reads r, and counts and hashes what it read.
type counting struct {
	r    io.Reader
	hash hash.Hash
	n    int64
}

func (c *counting) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	_, _ = c.hash.Write(p[:n])
	return n, err
}

// makeRoom lets the expired deletions go, and the oldest ones until size more bytes fit (s.mu held, s.items loaded).
func (s *Store) makeRoom(ctx context.Context, size int64) error {
	now := s.now()
	var used int64
	byAge := make([]*Item, 0, len(s.items))
	for _, item := range s.items {
		if !now.Before(item.Expires(s.keep)) {
			if err := s.remove(ctx, item); err != nil {
				return err
			}
			continue
		}
		used += item.Size
		byAge = append(byAge, item)
	}
	slices.SortFunc(byAge, func(a, b *Item) int { return a.Deleted.Compare(b.Deleted) })
	for _, item := range byAge {
		if used+size <= s.maxSize {
			break
		}
		if err := s.remove(ctx, item); err != nil {
			return err
		}
		used -= item.Size
	}
	return nil
}

// List returns the deletions in the trash that keep accepts, the newest first.
func (s *Store) List(ctx context.Context, keep func(*Item) bool) ([]Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(ctx); err != nil {
		return nil, err
	}
	now := s.now()
	out := []Item{}
	for _, item := range s.items {
		if now.Before(item.Expires(s.keep)) && keep(item) {
			out = append(out, *item)
		}
	}
	slices.SortFunc(out, func(a, b Item) int {
		if order := b.Deleted.Compare(a.Deleted); order != 0 {
			return order
		}
		return strings.Compare(a.Path, b.Path)
	})
	return out, nil
}

// Get returns the deletion of that ID; ErrNotFound where the trash holds none (any longer).
func (s *Store) Get(ctx context.Context, id string) (*Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, err := s.find(ctx, id)
	if err != nil {
		return nil, err
	}
	found := *item
	found.Files = slices.Clone(item.Files)
	found.Drafts = slices.Clone(item.Drafts)
	found.Relinks = slices.Clone(item.Relinks)
	return &found, nil
}

// find returns the deletion of that ID while the trash keeps it (s.mu held).
func (s *Store) find(ctx context.Context, id string) (*Item, error) {
	if !idPattern.MatchString(id) {
		return nil, ErrNotFound
	}
	if err := s.load(ctx); err != nil {
		return nil, err
	}
	item := s.items[id]
	if item == nil || !s.now().Before(item.Expires(s.keep)) {
		return nil, ErrNotFound
	}
	return item, nil
}

// Open opens the content of the file at index of the deletion of that ID, checked against its SHA-256 as it is read:
// a content that differs ends in an error instead of its end.
func (s *Store) Open(ctx context.Context, id string, index int) (io.ReadCloser, error) {
	s.mu.Lock()
	item, err := s.find(ctx, id)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(item.Files) {
		return nil, ErrNotFound
	}
	file, err := resource.Open(ctx, s.rw, contentOf(id, index))
	if err != nil {
		return nil, fmt.Errorf("trash: %s: %w", item.Files[index].Path, err)
	}
	return &checked{counting: counting{r: file, hash: sha256.New()}, closer: file, want: item.Files[index]}, nil
}

// checked reads a content of the trash, and fails at its end where it is not the one the trash kept.
type checked struct {
	counting
	closer io.Closer
	want   File
}

func (c *checked) Read(p []byte) (int, error) {
	n, err := c.counting.Read(p)
	if errors.Is(err, io.EOF) && (c.n != c.want.Size || hex.EncodeToString(c.hash.Sum(nil)) != c.want.Sum) {
		return n, fmt.Errorf("trash: the content of %s is not the one that was deleted", c.want.Path)
	}
	return n, err
}

func (c *checked) Close() error { return c.closer.Close() }

// Remove lets the deletion of that ID go: it was brought back, or is not wanted any longer. ErrNotFound where the
// trash holds none.
func (s *Store) Remove(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, err := s.find(ctx, id)
	if err != nil {
		return err
	}
	return s.remove(ctx, item)
}

// Prune lets the deletions go that the trash kept long enough, and returns how many; gone, where it is not nil, hears
// of each, to let go what goes with it (the comments of its pages, say).
func (s *Store) Prune(ctx context.Context, gone func(context.Context, *Item)) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(ctx); err != nil {
		return 0, err
	}
	now, removed := s.now(), 0
	for _, item := range s.items {
		if now.Before(item.Expires(s.keep)) {
			continue
		}
		if err := s.remove(ctx, item); err != nil {
			return removed, err
		}
		if gone != nil {
			gone(ctx, item)
		}
		removed++
	}
	return removed, nil
}

// remove deletes a deletion from the storage: its JSON file first, so that what is left of it after a failure is no
// deletion and goes at the next start (s.mu held).
func (s *Store) remove(ctx context.Context, item *Item) error {
	if err := s.rw.Delete(ctx, "/"+item.ID+"/"+itemFile); err != nil && !errors.Is(err, resource.ErrNotFound) {
		return fmt.Errorf("trash: remove %s: %w", item.Path, err)
	}
	delete(s.items, item.ID)
	s.drop(ctx, item.ID, len(item.Files))
	return nil
}

// drop deletes the first n contents of a deletion and its folder, as well as it can (what stays goes at the next
// start).
func (s *Store) drop(ctx context.Context, id string, n int) {
	for index := range n {
		_ = s.rw.Delete(ctx, contentOf(id, index))
	}
	if pruner, ok := s.rw.(resource.DirPruner); ok {
		_ = pruner.PruneEmptyDirs(ctx, "/"+id)
	}
}

// load reads the deletions from the storage, once (s.mu held). A folder without its JSON file is what is left of a
// deletion that was not kept whole, or not removed whole: it goes.
func (s *Store) load(ctx context.Context) error {
	if s.items != nil {
		return nil
	}
	entries, err := s.rw.List(ctx, "/")
	if err != nil && !errors.Is(err, resource.ErrNotFound) {
		return fmt.Errorf("trash: %w", err)
	}
	items := map[string]*Item{}
	for _, entry := range entries {
		if !entry.IsDir || !idPattern.MatchString(entry.Name) {
			continue
		}
		loaded, err := s.rw.Get(ctx, "/"+entry.Name+"/"+itemFile)
		if errors.Is(err, resource.ErrNotFound) {
			s.dropAll(ctx, entry.Name)
			continue
		}
		if err != nil {
			return fmt.Errorf("trash: %w", err)
		}
		var item Item
		if err := json.Unmarshal(loaded.Data, &item); err != nil {
			return fmt.Errorf("trash: %s/%s is no deletion: %w", entry.Name, itemFile, err)
		}
		if item.ID != entry.Name {
			return fmt.Errorf("trash: %s/%s names another deletion, %s", entry.Name, itemFile, item.ID)
		}
		items[item.ID] = &item
	}
	s.items = items
	return nil
}

// dropAll deletes what is left in the folder of a deletion.
func (s *Store) dropAll(ctx context.Context, id string) {
	files, err := s.rw.List(ctx, "/"+id)
	if err != nil {
		return
	}
	for _, file := range files {
		if !file.IsDir {
			_ = s.rw.Delete(ctx, path.Join("/", id, file.Name))
		}
	}
	if pruner, ok := s.rw.(resource.DirPruner); ok {
		_ = pruner.PruneEmptyDirs(ctx, "/"+id)
	}
}

func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
