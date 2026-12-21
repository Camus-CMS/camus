package access

import (
	"context"
	"errors"
	"path"
	"strings"
	"sync"

	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// Build reads the settings of a site from a store: every page, the site settings and every metadata file in its root,
// and the names of its files. The library has none (nil): what is in it is there for every site.
func Build(ctx context.Context, src resource.Driver, contentSite *site.Site) (*Index, error) {
	if contentSite == nil || contentSite.IsLibrary() {
		return nil, nil
	}
	builder := NewBuilder(contentSite)
	err := walk(ctx, src, contentSite.Root, contentSite.Root, func(resourcePath string, read bool) error {
		if !read {
			builder.Add(resourcePath, nil)
			return nil
		}
		loaded, err := src.Get(ctx, resourcePath)
		if errors.Is(err, resource.ErrNotFound) { // removed while being read
			return nil
		}
		if err != nil {
			return err
		}
		builder.Add(resourcePath, loaded.Data)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return builder.Index(), nil
}

// walk calls file for every file below dir that is served or holds a setting; read says whether it is to be read (a
// page, the site settings, metadata). Files and folders whose name starts with "." or "_" are left out, but for the
// folders "_meta" and the site settings in the root.
func walk(
	ctx context.Context, src resource.Driver, root, dir string, file func(resourcePath string, read bool) error,
) error {
	entries, err := src.List(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, en := range entries {
		full := path.Join(dir, en.Name)
		switch {
		case strings.HasPrefix(en.Name, "."):
		case en.IsDir && en.Name == model.MetaDir:
			if err := walkMeta(ctx, src, full, file); err != nil {
				return err
			}
		case strings.HasPrefix(en.Name, "_"):
			if !en.IsDir && dir == root && en.Name == theme.SiteFile {
				if err := file(full, true); err != nil {
					return err
				}
			}
		case en.IsDir:
			if err := walk(ctx, src, root, full, file); err != nil {
				return err
			}
		default:
			if err := file(full, model.IsModelFile(en.Name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// walkMeta calls file for every metadata file in a folder "_meta".
func walkMeta(
	ctx context.Context, src resource.Driver, dir string, file func(resourcePath string, read bool) error,
) error {
	entries, err := src.List(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, en := range entries {
		full := path.Join(dir, en.Name)
		if en.IsDir || strings.HasPrefix(en.Name, ".") || !model.IsMetaFile(full) {
			continue
		}
		if err := file(full, true); err != nil {
			return err
		}
	}
	return nil
}

// Cache keeps the indexes of the sites. That of a release is built once (a release never changes); that of the working
// tree again whenever one of its pages or metadata files has another version than the last time, or a file came or
// went, which is found by looking at the files without reading them. A nil Cache builds the index every time.
type Cache struct {
	mu      sync.Mutex
	entries map[string]cached // site and release → its index
}

type cached struct {
	stamp string
	index *Index
}

// maxCached bounds the indexes kept: the live server keeps those of the releases it served lately, the editorial
// server those of the working tree and of the releases it compares it with.
const maxCached = 64

// Index returns the index of a site in a store; nil for the library.
func (c *Cache) Index(ctx context.Context, src resource.Driver, contentSite *site.Site) (*Index, error) {
	src = cachetag.Unrecorded(src) // built once for many renders (see package cachetag)
	if contentSite == nil || contentSite.IsLibrary() {
		return nil, nil
	}
	if c == nil {
		return Build(ctx, src, contentSite)
	}
	revision := ""
	if rv, ok := src.(resource.Revisioned); ok {
		revision = rv.Revision()
	}
	stamp, err := stampOf(ctx, src, contentSite, revision)
	if err != nil || stamp == "" {
		return Build(ctx, src, contentSite)
	}
	key := contentSite.Name + "|" + contentSite.Root + "|" + revision
	c.mu.Lock()
	hit, ok := c.entries[key]
	c.mu.Unlock()
	if ok && hit.stamp == stamp {
		return hit.index, nil
	}
	index, err := Build(ctx, src, contentSite)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]cached{}
	}
	if _, known := c.entries[key]; !known && len(c.entries) >= maxCached {
		for other := range c.entries { // make room: any one will do, the next request builds it again
			delete(c.entries, other)
			break
		}
	}
	c.entries[key] = cached{stamp: stamp, index: index}
	c.mu.Unlock()
	return index, nil
}

// stampOf sums up what the index of a site is built from: the release, or else its files, with the versions of those
// that are read. "" for a store without versions.
func stampOf(ctx context.Context, src resource.Driver, contentSite *site.Site, revision string) (string, error) {
	if revision != "" {
		return "release " + revision, nil
	}
	var parts []string
	err := walk(ctx, src, contentSite.Root, contentSite.Root, func(resourcePath string, read bool) error {
		if !read {
			parts = append(parts, resourcePath)
			return nil
		}
		stat, err := resource.StatOf(ctx, src, resourcePath)
		switch {
		case errors.Is(err, resource.ErrNotFound):
			return nil
		case err != nil:
			return err
		case stat.Version == "":
			return errNoVersion
		}
		parts = append(parts, resourcePath+"@"+stat.Version)
		return nil
	})
	if errors.Is(err, errNoVersion) {
		return "", nil // a store without versions: build the index every time (see Index)
	}
	return strings.Join(parts, "|"), err
}

var errNoVersion = errors.New("the store has no versions")
