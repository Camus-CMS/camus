package draft

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
)

// Source returns a user's draft of a page, or nil (a Store is one).
type Source interface {
	Get(ctx context.Context, user, resourcePath string) (*Draft, error)
}

// Indexer is a Source that says at once which drafts it holds (a Store, see Store.Index): an Overlay asks it once, and
// then reads only the drafts there are, not one for every page it loads.
type Indexer interface {
	Index(ctx context.Context) (*Index, error)
}

// Overlay shows an editor's drafts in place of the pages they belong to, wherever a page is loaded through it: a render
// of the editorial server, and what a page inherits of the areas of the pages above (see admin/areas_api.go). A draft
// only stands in for a page that exists; a draft that cannot be read is left out (the saved page shows).
//
// An Overlay is made for one render, and remembers what it read: a render loads the same folder or page many times
// (the lists of a start page, the navigation, the teasers, the index of the translations), and on slow storage (a share
// in the network, a bucket) every one costs a moment. What changes while it renders shows in the next render. Files
// larger than memoLimit are read every time, so that it does not keep them.
type Overlay struct {
	resource.Driver
	Drafts Source
	User   string

	mu     sync.Mutex
	got    map[string]gotten
	lists  map[string]listed
	exists map[string]bool

	indexing sync.Mutex
	indexed  bool
	index    *Index // which drafts there are; nil: unknown, every page is looked up
}

// memoLimit is the size of the largest file an Overlay keeps: a page or the metadata of a file is far smaller.
const memoLimit = 1 << 20

// gotten is what Get found: a resource, or that there is none.
type gotten struct {
	loaded *resource.Resource
	err    error
}

// listed is what List found: the entries of a folder, or that there is none.
type listed struct {
	entries []resource.Entry
	err     error
}

// Get loads a resource, a page as the user's draft has it where there is one.
func (o *Overlay) Get(ctx context.Context, resourcePath string) (*resource.Resource, error) {
	o.mu.Lock()
	hit, ok := o.got[resourcePath]
	o.mu.Unlock()
	if !ok {
		hit.loaded, hit.err = o.get(ctx, resourcePath)
		if (hit.err == nil && len(hit.loaded.Data) <= memoLimit) || errors.Is(hit.err, resource.ErrNotFound) {
			o.mu.Lock()
			if o.got == nil {
				o.got = map[string]gotten{}
			}
			o.got[resourcePath] = hit
			o.mu.Unlock()
		}
	}
	if hit.loaded == nil {
		return nil, hit.err
	}
	copied := *hit.loaded // whoever gets it may change it; the next one gets it as read
	copied.Data = bytes.Clone(hit.loaded.Data)
	return &copied, hit.err
}

// get loads a resource from the store, with the user's draft of a page.
func (o *Overlay) get(ctx context.Context, resourcePath string) (*resource.Resource, error) {
	loaded, err := o.Driver.Get(ctx, resourcePath)
	if err != nil || !model.IsModelFile(loaded.Path) || !o.mayHaveDraft(ctx, loaded.Path) {
		return loaded, err
	}
	if d, err := o.Drafts.Get(ctx, o.User, loaded.Path); err == nil && d != nil {
		return &resource.Resource{
			Path:    loaded.Path,
			Data:    []byte(d.Data),
			Version: d.Version(),
			ModTime: d.Updated,
		}, nil
	}
	return loaded, nil
}

// mayHaveDraft says whether the user may have a draft of a page: false only where the drafts say at once which there
// are (Indexer), and this is not one of them.
func (o *Overlay) mayHaveDraft(ctx context.Context, resourcePath string) bool {
	indexer, ok := o.Drafts.(Indexer)
	if !ok {
		return true
	}
	o.indexing.Lock()
	defer o.indexing.Unlock()
	if !o.indexed {
		o.index, _ = indexer.Index(ctx) // without it, every page is looked up
		o.indexed = true
	}
	return o.index == nil || o.index.Has(ctx, o.User, resourcePath)
}

// List lists a folder of the store, once per Overlay.
func (o *Overlay) List(ctx context.Context, dir string) ([]resource.Entry, error) {
	o.mu.Lock()
	hit, ok := o.lists[dir]
	o.mu.Unlock()
	if !ok {
		hit.entries, hit.err = o.Driver.List(ctx, dir)
		if hit.err == nil || errors.Is(hit.err, resource.ErrNotFound) {
			o.mu.Lock()
			if o.lists == nil {
				o.lists = map[string]listed{}
			}
			o.lists[dir] = hit
			o.mu.Unlock()
		}
	}
	return slices.Clone(hit.entries), hit.err
}

// Exists says whether a file is in the store, once per Overlay.
func (o *Overlay) Exists(ctx context.Context, resourcePath string) (bool, error) {
	o.mu.Lock()
	there, ok := o.exists[resourcePath]
	o.mu.Unlock()
	if ok {
		return there, nil
	}
	there, err := o.Driver.Exists(ctx, resourcePath)
	if err != nil {
		return false, err
	}
	o.mu.Lock()
	if o.exists == nil {
		o.exists = map[string]bool{}
	}
	o.exists[resourcePath] = there
	o.mu.Unlock()
	return there, nil
}
