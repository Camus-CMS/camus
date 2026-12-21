package search

import (
	"context"
	"errors"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/filetext"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// Released is content that keeps the documents of its sites: a release (see publish.ReleaseDriver).
type Released interface {
	resource.Revisioned
	// SearchDocuments returns what Encode wrote for the site; resource.ErrNotFound where the release keeps none.
	SearchDocuments(ctx context.Context, siteName string) ([]byte, error)
}

// Catalog keeps the indexes of the sites. That of a release is built once from the documents it keeps (a release never
// changes); that of the working tree again whenever one of the pages of the site, or a file whose text it reads (or its
// metadata), has another version than the last time, or one came or went, which is found by looking at the files
// without reading them (at most every few seconds). A nil Catalog has no indexes.
type Catalog struct {
	// Pages reads the documents of a site from its pages (see render.Renderer.Documents): the working tree of the
	// editorial server. nil: the working tree has no search.
	Pages func(ctx context.Context, src resource.Driver, contentSite *site.Site) ([]Document, error)
	// View names the view of the working tree a request reads (a workspace, see workspace.NameFrom; "": the working
	// tree itself). The indexes of each are kept apart: their pages differ, and who may read one may not read another.
	// nil: there is one.
	View func(ctx context.Context) string

	mu      sync.Mutex
	entries map[string]*entry
}

type entry struct {
	mu      sync.Mutex // one build at a time
	built   bool
	stamp   string
	checked time.Time
	docs    []Document
	index   *Index
}

const (
	maxEntries = 64              // the releases a live server served lately, the sites of the working tree
	recheck    = 2 * time.Second // how long the index of the working tree is taken as it is, without looking
)

// Index returns the index of a site in a store; nil where there is none (a release made before there was a search, the
// library).
func (c *Catalog) Index(ctx context.Context, src resource.Driver, contentSite *site.Site) (*Index, error) {
	src = cachetag.Unrecorded(src) // built once for many renders (see package cachetag)
	if c == nil || contentSite == nil || contentSite.IsLibrary() {
		return nil, nil
	}
	if released, ok := src.(Released); ok {
		if released.Revision() == "" {
			return nil, nil // nothing published yet
		}
		current := c.entry("release|" + released.Revision() + "|" + contentSite.Name)
		current.mu.Lock()
		defer current.mu.Unlock()
		if current.built {
			return current.index, nil
		}
		data, err := released.SearchDocuments(ctx, contentSite.Name)
		if errors.Is(err, resource.ErrNotFound) {
			// not kept: a release still being prepared (its layouts rendered for the image variants) has no search yet
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		docs, err := Decode(data)
		if err != nil {
			return nil, err
		}
		current.index, current.built = Build(docs), true
		return current.index, nil
	}
	current, err := c.tree(ctx, src, contentSite)
	if err != nil || current == nil {
		return nil, err
	}
	return current.index, nil
}

// All returns the index of the pages of every site of the working tree (with Document.Site), for the editorial UI.
func (c *Catalog) All(ctx context.Context, src resource.Driver, sites []*site.Site) (*Index, error) {
	if c == nil || c.Pages == nil {
		return nil, nil
	}
	var stamps []string
	var docs []Document
	for _, contentSite := range sites {
		current, err := c.tree(ctx, src, contentSite)
		if err != nil {
			return nil, err
		}
		stamps = append(stamps, contentSite.Name+"="+current.stamp)
		for _, doc := range current.docs {
			doc.Site = contentSite.Name
			docs = append(docs, doc)
		}
	}
	all := c.entry("all|" + c.viewOf(ctx))
	all.mu.Lock()
	defer all.mu.Unlock()
	if stamp := strings.Join(stamps, "\n"); !all.built || all.stamp != stamp {
		all.index, all.stamp, all.built = Build(docs), stamp, true
	}
	return all.index, nil
}

// entry returns the entry of a key, made where there is none.
func (c *Catalog) entry(key string) *entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	if current := c.entries[key]; current != nil {
		return current
	}
	if c.entries == nil {
		c.entries = map[string]*entry{}
	}
	if len(c.entries) >= maxEntries {
		for other := range c.entries { // make room: any one will do, the next search builds it again
			delete(c.entries, other)
			break
		}
	}
	current := &entry{}
	c.entries[key] = current
	return current
}

// viewOf names the view of the working tree ctx reads (see View).
func (c *Catalog) viewOf(ctx context.Context) string {
	if c.View == nil {
		return ""
	}
	return c.View(ctx)
}

// tree returns the entry of a site of the working tree as the view of ctx shows it (see View), built again where a page
// changed; nil without Pages. It holds every page of the site, whoever asks: it is the same for everybody who reads
// that view, and what one of them may not see (a hidden part of the site, see site.Site.Sees), Query.Shows leaves out.
func (c *Catalog) tree(ctx context.Context, src resource.Driver, contentSite *site.Site) (*entry, error) {
	if c.Pages == nil {
		return nil, nil
	}
	ctx = site.WithAllSites(ctx)
	current := c.entry("tree|" + c.viewOf(ctx) + "|" + contentSite.Name + "|" + contentSite.Root)
	current.mu.Lock()
	defer current.mu.Unlock()
	if current.built && time.Since(current.checked) < recheck {
		return current, nil
	}
	stamp, err := stampOf(ctx, src, contentSite.Root)
	if err != nil {
		return nil, err
	}
	current.checked = time.Now()
	if current.built && stamp != "" && stamp == current.stamp {
		return current, nil
	}
	docs, err := c.Pages(ctx, src, contentSite)
	if err != nil {
		return nil, err
	}
	current.docs, current.index, current.stamp, current.built = docs, Build(docs), stamp, true
	return current, nil
}

// stampOf sums up the pages below dir, the files whose text the search reads and their metadata: their paths and
// versions. "" for a store without versions, whose index is then built every time.
func stampOf(ctx context.Context, src resource.Driver, dir string) (string, error) {
	var stamp strings.Builder
	add := func(full string) error {
		stat, err := resource.StatOf(ctx, src, full)
		switch {
		case errors.Is(err, resource.ErrNotFound):
			return nil
		case err != nil:
			return err
		case stat.Version == "":
			return errNoVersion
		}
		stamp.WriteString(full + "@" + stat.Version + "\n")
		return nil
	}
	var walk func(dir string, meta bool) error
	walk = func(dir string, meta bool) error {
		entries, err := src.List(ctx, dir)
		if errors.Is(err, resource.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			full := path.Join(dir, entry.Name)
			var err error
			switch {
			case meta: // the metadata of a file whose text is read
				if !entry.IsDir && filetext.Format(strings.TrimSuffix(entry.Name, ".yaml")) != "" {
					err = add(full)
				}
			case entry.IsDir && entry.Name == model.MetaDir:
				err = walk(full, true)
			case strings.HasPrefix(entry.Name, "_") || strings.HasPrefix(entry.Name, "."):
			case entry.IsDir:
				err = walk(full, false)
			case model.IsModelFile(full) || filetext.Format(full) != "":
				err = add(full)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(dir, false); errors.Is(err, errNoVersion) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	return stamp.String(), nil
}

var errNoVersion = errors.New("the store has no versions")
