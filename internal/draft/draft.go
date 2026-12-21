// Package draft keeps the drafts of direct editing. Whoever changes a page in its real view changes a draft of it: a
// copy of the page per user that collects the changes until the user saves it into the page or throws it away. The
// drafts live in a store of their own (configured like a mount, but not mounted into the virtual file system), so
// nothing else sees a draft: not the overview of changes, not publishing, not the preview of the editorial UI, not
// other editors. A draft belongs to the working tree or to a workspace (see package workspace): the one the request
// that made it works in, and only requests in the same one see it.
package draft

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/workspace"
)

// Draft is one user's draft of one page.
type Draft struct {
	User string `json:"user"`
	Path string `json:"path"` // resource path of the page
	// Workspace: the workspace of the page ("": the working tree)
	Workspace string `json:"workspace,omitempty"`
	// Base is the version of the page when the draft began. Saving compares it with the page, so that a save somebody
	// made in the meantime is not overwritten unasked.
	Base string `json:"base"`
	// Origin is the page as it was when the draft began (its content at Base): what the draft and a save made in the
	// meantime are merged from.
	Origin  string    `json:"origin,omitempty"`
	Data    string    `json:"data"` // the page as the draft has it (YAML)
	Updated time.Time `json:"updated"`
}

// Version identifies the content of the draft: two windows of the same user notice when the other one changed it.
func (d *Draft) Version() string {
	sum := sha256.Sum256([]byte(d.Data))
	return "draft-" + hex.EncodeToString(sum[:8])
}

// Store keeps the drafts, one JSON file each at the top of its storage (a directory, memory or a table: the drivers of
// the mounts).
type Store struct {
	rw resource.ReadWriter
	mu sync.Mutex
}

// NewStore keeps the drafts in rw.
func NewStore(rw resource.ReadWriter) *Store { return &Store{rw: rw} }

// file names the file of a draft. User names, paths and workspaces can hold anything, so the name is a hash of them.
func file(user, space, resourcePath string) string {
	key := user + "\x00" + resourcePath
	if space != "" {
		key += "\x00" + space
	}
	sum := sha256.Sum256([]byte(key))
	return "/" + hex.EncodeToString(sum[:]) + ".json"
}

// Get returns the user's draft of a page in the working tree or the workspace the request works in, or nil when there
// is none.
func (s *Store) Get(ctx context.Context, user, resourcePath string) (*Draft, error) {
	space := workspace.NameFrom(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	draft, err := s.read(ctx, file(user, space, resourcePath))
	if draft == nil || err != nil {
		return nil, err
	}
	if draft.User != user || draft.Path != resourcePath || draft.Workspace != space {
		return nil, nil
	}
	return draft, nil
}

// Index says which drafts a store held when it was read (see Store.Index), without reading them.
type Index struct {
	files map[string]bool // the names of the files of the drafts
}

// Has says whether the user had a draft of a page in the working tree or the workspace the request works in (as Get
// would find it) when the index was read.
func (x *Index) Has(ctx context.Context, user, resourcePath string) bool {
	return x.files[file(user, workspace.NameFrom(ctx), resourcePath)]
}

// Index reads which drafts the store holds, with one listing of it: a render that loads many pages (see Overlay) reads
// the drafts there are, instead of looking for one of every page, which on slow storage costs a moment each. It does
// not wait for a draft being written: what changes meanwhile shows in the next render.
func (s *Store) Index(ctx context.Context) (*Index, error) {
	entries, err := s.rw.List(ctx, "/")
	if err != nil && !errors.Is(err, resource.ErrNotFound) {
		return nil, err
	}
	index := &Index{files: map[string]bool{}}
	for _, entry := range entries {
		if !entry.IsDir && strings.HasSuffix(entry.Name, ".json") {
			index.files["/"+entry.Name] = true
		}
	}
	return index, nil
}

// Put stores a draft (a new one, or the next state of one), of the working tree or the workspace the request works in.
func (s *Store) Put(ctx context.Context, d *Draft) error {
	d.Updated = time.Now().UTC()
	d.Workspace = workspace.NameFrom(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(ctx, d)
}

// Move gives a draft to the page at another path (the page was moved there): base is the version of the page it stands
// on now. It keeps the time of its last change.
func (s *Store) Move(ctx context.Context, draft *Draft, to, base string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	moved := *draft
	moved.Path, moved.Base = to, base
	if err := s.write(ctx, &moved); err != nil {
		return err
	}
	if err := s.rw.Delete(ctx, file(draft.User, draft.Workspace, draft.Path)); err != nil &&
		!errors.Is(err, resource.ErrNotFound) {
		return err
	}
	*draft = moved
	return nil
}

// Restore puts a draft back as it was kept (in its workspace, with the time of its last change), unless its user has
// begun another draft of that page there in the meantime: it says whether it did.
func (s *Store) Restore(ctx context.Context, kept *Draft) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	there, err := s.read(ctx, file(kept.User, kept.Workspace, kept.Path))
	if err != nil || there != nil {
		return false, err
	}
	return true, s.write(ctx, kept)
}

// List returns the drafts that match (every draft for nil), the one changed last first.
func (s *Store) List(ctx context.Context, match func(*Draft) bool) ([]*Draft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Draft
	err := s.each(ctx, func(_ string, d *Draft) error {
		if match == nil || match(d) {
			out = append(out, d)
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out, err
}

// Delete removes the user's draft of a page in the working tree or the workspace the request works in; a draft that is
// not there is no error.
func (s *Store) Delete(ctx context.Context, user, resourcePath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.rw.Delete(ctx, file(user, workspace.NameFrom(ctx), resourcePath)); err != nil &&
		!errors.Is(err, resource.ErrNotFound) {
		return err
	}
	return nil
}

// Prune removes every draft that keep refuses (the drafts of pages that no longer exist, or that were just deleted) and
// says how many it removed. The steps of such a page go with them (see Steps), also where its draft had ended.
func (s *Store) Prune(ctx context.Context, keep func(*Draft) bool) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	err := s.each(ctx, func(name string, d *Draft) error {
		if keep(d) {
			return nil
		}
		if err := s.rw.Delete(ctx, name); err != nil && !errors.Is(err, resource.ErrNotFound) {
			return err
		}
		removed++
		return nil
	})
	if err != nil {
		return removed, err
	}
	return removed, s.pruneSteps(ctx, keep)
}

// pruneSteps removes the steps of the pages keep refuses. The caller holds mu.
func (s *Store) pruneSteps(ctx context.Context, keep func(*Draft) bool) error {
	entries, err := s.rw.List(ctx, "/")
	if err != nil {
		return nil //nolint:nilerr // no store, no steps
	}
	for _, entry := range entries {
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".steps") {
			continue
		}
		loaded, err := s.rw.Get(ctx, "/"+entry.Name)
		if err != nil {
			continue
		}
		var steps Steps
		if json.Unmarshal(loaded.Data, &steps) == nil &&
			keep(&Draft{User: steps.User, Path: steps.Path, Workspace: steps.Workspace}) {
			continue
		}
		if err := s.dropSteps(ctx, "/"+entry.Name); err != nil {
			return err
		}
	}
	return nil
}

// each calls fn with every draft in the store and the name of its file; what is not a draft is left out. The caller
// holds mu.
func (s *Store) each(ctx context.Context, fn func(name string, d *Draft) error) error {
	entries, err := s.rw.List(ctx, "/")
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".json") {
			continue
		}
		d, err := s.read(ctx, "/"+entry.Name)
		if err != nil || d == nil {
			continue
		}
		if err := fn("/"+entry.Name, d); err != nil {
			return err
		}
	}
	return nil
}

// write stores a draft as it is. The caller holds mu.
func (s *Store) write(ctx context.Context, d *Draft) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return s.rw.Put(ctx, file(d.User, d.Workspace, d.Path), b)
}

// read returns the draft stored under a name, or nil when there is none (or what is there is not a draft). The caller
// holds mu.
func (s *Store) read(ctx context.Context, name string) (*Draft, error) {
	loaded, err := s.rw.Get(ctx, name)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var d Draft
	if json.Unmarshal(loaded.Data, &d) != nil {
		return nil, nil
	}
	return &d, nil
}
