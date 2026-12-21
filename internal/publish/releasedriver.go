package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
)

// ReleaseDriver provides a release as a read-only driver. Directories
// are only loaded on access (and via the TreeCache); per release only its
// metadata is held in memory, not a directory of all files.
// It is Revisioned: the release ID makes rendered output cacheable.
type ReleaseDriver struct {
	store   Store
	cache   *TreeCache // optional, may be shared between releases
	id      string
	created time.Time
	root    string // hash of the root tree; empty = nothing published yet
	// variants is the hash of the tree of the image variants (see Release.Variants), profile their configuration.
	variants, profile string
	search            string          // the hash of the tree of the search documents (see Release.Search)
	html, htmlProfile string          // the hash of the tree of the HTML of the pages (see Release.HTML), and how
	htmlUntil         time.Time       // they were rendered; where their versions end
	reads             *cachetag.Reads // where what is read is noted (see Recording); nil: nowhere
	times             string          // the hash of the tree of the times of its activation (see LiveTimes)
}

// NewReleaseDriver reads the release id as a file system; cache keeps the directories it reads (it may be nil).
func NewReleaseDriver(ctx context.Context, s Store, id string, cache *TreeCache) (*ReleaseDriver, error) {
	release, err := s.GetRelease(ctx, id)
	if err != nil {
		return nil, err
	}
	return newReleaseDriver(s, release, cache), nil
}

// ReleaseDriverOf reads a release read before as a file system (see ReleaseOf); cache keeps the directories it reads
// (it may be nil).
func ReleaseDriverOf(s Store, release *Release, cache *TreeCache) *ReleaseDriver {
	return newReleaseDriver(s, release, cache)
}

func newReleaseDriver(s Store, release *Release, cache *TreeCache) *ReleaseDriver {
	return &ReleaseDriver{
		store: s, cache: cache, id: release.ID, created: release.CreatedAt, root: release.Root,
		variants: release.Variants, profile: release.VariantProfile, search: release.Search,
		html: release.HTML, htmlProfile: release.HTMLProfile, htmlUntil: release.HTMLUntil,
	}
}

// EmptyReleaseDriver returns a driver for the state before anything was published.
func EmptyReleaseDriver(s Store) *ReleaseDriver { return newReleaseDriver(s, &Release{}, nil) }

// Revision returns the ID of the release.
func (d *ReleaseDriver) Revision() string { return d.id }

// Recording is the release noting in reads what is read of it: the files (also those looked for and not found) and the
// folders listed, for the cache tags of a response (see package cachetag).
func (d *ReleaseDriver) Recording(reads *cachetag.Reads) resource.Driver {
	recording := *d
	recording.reads = reads
	return &recording
}

// CacheReads is where the release notes what is read of it (see Recording), nil where it notes nothing.
func (d *ReleaseDriver) CacheReads() *cachetag.Reads { return d.reads }

// Unrecorded is the release noting nothing.
func (d *ReleaseDriver) Unrecorded() resource.Driver {
	if d.reads == nil {
		return d
	}
	return d.Recording(nil)
}

// VariantProfile names the configuration the image variants of the release were made with ("" without variants).
func (d *ReleaseDriver) VariantProfile() string { return d.profile }

// OpenVariant opens an image variant the release holds (see variants.go): the one named name (media.Spec.Name) of the
// file at resourcePath in the version version, as the site siteName shows it. resource.ErrNotFound: the release has
// none of that name.
func (d *ReleaseDriver) OpenVariant(
	ctx context.Context, siteName, resourcePath, version, name string,
) (*resource.File, error) {
	if d.variants == "" || version == "" {
		return nil, resource.ErrNotFound
	}
	inTree := &ReleaseDriver{store: d.store, cache: d.cache, id: d.id, created: d.created, root: d.variants}
	return inTree.Open(ctx, variantPath(siteName, resourcePath, version, name))
}

// SearchDocuments returns what the search knows of the pages of a site of the release, as search.Encode wrote it (see
// search.go); resource.ErrNotFound where the release keeps nothing of the site.
func (d *ReleaseDriver) SearchDocuments(ctx context.Context, siteName string) ([]byte, error) {
	if d.search == "" || siteName == "" {
		return nil, resource.ErrNotFound
	}
	inTree := &ReleaseDriver{store: d.store, cache: d.cache, id: d.id, created: d.created, root: d.search}
	loaded, err := inTree.Get(ctx, searchPath(siteName))
	if err != nil {
		return nil, err
	}
	return loaded.Data, nil
}

// HTMLUntil is where the versions of the HTML of the pages of the release end (zero: it keeps none).
func (d *ReleaseDriver) HTMLUntil() time.Time {
	if d.html == "" {
		return time.Time{}
	}
	return d.htmlUntil
}

// HTMLProfile names how the HTML of the pages of the release was rendered (see Release.HTMLProfile; "" without).
func (d *ReleaseDriver) HTMLProfile() string { return d.htmlProfile }

// HTML returns the version of the HTML of a page that holds at the time (see html.go): of the page at resourcePath of
// the site siteName, the page page of its lists. resource.ErrNotFound: the release keeps none that holds then.
func (d *ReleaseDriver) HTML(
	ctx context.Context, siteName, resourcePath string, page int, at time.Time,
) (*render.KeptHTML, error) {
	if d.html == "" || siteName == "" {
		return nil, resource.ErrNotFound
	}
	inTree := &ReleaseDriver{store: d.store, cache: d.cache, id: d.id, created: d.created, root: d.html}
	versions, err := inTree.dirTree(ctx, path.Join(htmlPagePath(siteName, resourcePath), strconv.Itoa(page)))
	if err != nil {
		return nil, err
	}
	// the names sort the versions by their start
	i := sort.Search(len(versions.Entries), func(i int) bool {
		from, _, err := render.ParseHTMLVersionName(versions.Entries[i].Name)
		return err != nil || from.After(at)
	}) - 1
	if i < 0 || versions.Entries[i].Dir {
		return nil, resource.ErrNotFound
	}
	entry := versions.Entries[i]
	from, until, err := render.ParseHTMLVersionName(entry.Name)
	kept := &render.KeptHTML{HTMLVersion: render.HTMLVersion{Page: page, From: from, Until: until}, Hash: entry.Hash}
	if err != nil || !kept.Holds(at) {
		return nil, resource.ErrNotFound
	}
	if kept.Body, err = d.store.GetBlob(ctx, entry.Hash); err != nil {
		return nil, err
	}
	return kept, nil
}

// HTMLReads returns what the renders of the HTML of a page read of the release (see HTML), for the cache tags of its
// responses.
func (d *ReleaseDriver) HTMLReads(ctx context.Context, siteName, resourcePath string) (*cachetag.Reads, error) {
	if d.html == "" || siteName == "" {
		return nil, resource.ErrNotFound
	}
	inTree := &ReleaseDriver{store: d.store, cache: d.cache, id: d.id, created: d.created, root: d.html}
	entry, err := inTree.file(ctx, path.Join(htmlPagePath(siteName, resourcePath), htmlReads))
	if err != nil {
		return nil, err
	}
	data, err := d.store.GetBlob(ctx, entry.Hash)
	if err != nil {
		return nil, err
	}
	reads := &cachetag.Reads{}
	return reads, json.Unmarshal(data, reads)
}

func (d *ReleaseDriver) tree(ctx context.Context, hash string) (*Tree, error) {
	if t, ok := d.cache.get(hash); ok {
		return t, nil
	}
	t, err := d.store.GetTree(ctx, hash)
	if err != nil {
		return nil, err
	}
	d.cache.put(hash, t)
	return t, nil
}

// dirNode resolves a directory component by component starting at the root tree
// and returns the tree together with its hash (the hash is the version of the directory).
func (d *ReleaseDriver) dirNode(ctx context.Context, dir string) (*Tree, string, error) {
	if d.root == "" {
		if dir == "/" {
			return &Tree{}, "", nil
		}
		return nil, "", resource.ErrNotFound
	}
	hash := d.root
	tree, err := d.tree(ctx, hash)
	if err != nil {
		return nil, "", err
	}
	for _, comp := range strings.Split(strings.Trim(dir, "/"), "/") {
		if comp == "" {
			continue
		}
		e, ok := tree.find(comp, true)
		if !ok {
			return nil, "", resource.ErrNotFound
		}
		hash = e.Hash
		if tree, err = d.tree(ctx, hash); err != nil {
			return nil, "", err
		}
	}
	return tree, hash, nil
}

func (d *ReleaseDriver) dirTree(ctx context.Context, dir string) (*Tree, error) {
	t, _, err := d.dirNode(ctx, dir)
	return t, err
}

// DirVersion returns the hash of the tree. Unchanged directories keep it across releases.
func (d *ReleaseDriver) DirVersion(ctx context.Context, dir string) (string, error) {
	cp, err := resource.Clean(dir)
	if err != nil {
		return "", err
	}
	_, hash, err := d.dirNode(ctx, cp)
	return hash, err
}

// Version returns the hash of the blob, without reading it.
func (d *ReleaseDriver) Version(ctx context.Context, resourcePath string) (string, error) {
	e, err := d.file(ctx, resourcePath)
	if err != nil {
		return "", err
	}
	return e.Hash[:16], nil
}

// Hash returns the SHA-256 (hex) of a file of the release, without reading it: the hash of its blob.
func (d *ReleaseDriver) Hash(ctx context.Context, resourcePath string) (string, error) {
	e, err := d.file(ctx, resourcePath)
	if err != nil {
		return "", err
	}
	return e.Hash, nil
}

// Blob returns a content by its SHA-256, as this or another release of the store holds it (resource.ErrNotFound where
// none does any more).
func (d *ReleaseDriver) Blob(ctx context.Context, hash string) ([]byte, error) {
	data, err := d.store.GetBlob(ctx, hash)
	if errors.Is(err, ErrBlobNotFound) {
		return nil, fmt.Errorf("%w: %w", resource.ErrNotFound, err)
	}
	return data, err
}

func (d *ReleaseDriver) file(ctx context.Context, resourcePath string) (TreeEntry, error) {
	resourcePath, err := resource.Clean(resourcePath)
	if err != nil {
		return TreeEntry{}, err
	}
	if resourcePath == "/" {
		return TreeEntry{}, resource.ErrNotFound
	}
	d.reads.File(resourcePath)
	t, err := d.dirTree(ctx, path.Dir(resourcePath))
	if err != nil {
		return TreeEntry{}, err
	}
	e, ok := t.find(path.Base(resourcePath), false)
	if !ok {
		return TreeEntry{}, resource.ErrNotFound
	}
	return e, nil
}

// Get reads a file of the release.
func (d *ReleaseDriver) Get(ctx context.Context, resourcePath string) (*resource.Resource, error) {
	entry, err := d.file(ctx, resourcePath)
	if err != nil {
		return nil, err
	}
	data, err := d.store.GetBlob(ctx, entry.Hash)
	if err != nil {
		return nil, err
	}
	cp, _ := resource.Clean(resourcePath)
	return &resource.Resource{Path: cp, Data: data, Version: entry.Hash[:16], ModTime: d.created}, nil
}

// Open streams a file from the blob store (seek for range requests, no full read).
func (d *ReleaseDriver) Open(ctx context.Context, resourcePath string) (*resource.File, error) {
	entry, err := d.file(ctx, resourcePath)
	if err != nil {
		return nil, err
	}
	rc, size, err := d.store.OpenBlob(ctx, entry.Hash)
	if err != nil {
		return nil, err
	}
	return &resource.File{ReadSeeker: rc, Size: size, ModTime: d.created, Version: entry.Hash[:16], Closer: rc}, nil
}

// Exists reports whether the file is in the release.
func (d *ReleaseDriver) Exists(ctx context.Context, resourcePath string) (bool, error) {
	if _, err := d.file(ctx, resourcePath); err != nil {
		if errors.Is(err, resource.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// List lists a directory of the release.
func (d *ReleaseDriver) List(ctx context.Context, dir string) ([]resource.Entry, error) {
	dir, err := resource.Clean(dir)
	if err != nil {
		return nil, err
	}
	d.reads.Dir(dir)
	t, err := d.dirTree(ctx, dir)
	if err != nil {
		return nil, err
	}
	out := make([]resource.Entry, 0, len(t.Entries))
	for _, e := range t.Entries {
		out = append(out, resource.Entry{Name: e.Name, IsDir: e.Dir})
	}
	return out, nil
}

// Changed returns the files of the release after that before does not have with the same content: new and changed
// ones, not deleted ones. Only directories whose content changed are walked (a directory keeps its hash while nothing
// in it changes), so a small release next to a big one costs little.
func Changed(ctx context.Context, before, after *ReleaseDriver) (map[string]bool, error) {
	changed := map[string]bool{}
	var walk func(dir string) error
	walk = func(dir string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		now, err := after.DirVersion(ctx, dir)
		if err != nil {
			return err
		}
		if then, err := before.DirVersion(ctx, dir); err == nil && then == now {
			return nil
		}
		entries, err := after.List(ctx, dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			resourcePath := path.Join(dir, entry.Name)
			if entry.IsDir {
				if err := walk(resourcePath); err != nil {
					return err
				}
				continue
			}
			now, err := after.Version(ctx, resourcePath)
			if err != nil {
				return err
			}
			if then, err := before.Version(ctx, resourcePath); err != nil || then != now {
				changed[resourcePath] = true
			}
		}
		return nil
	}
	return changed, walk("/")
}
