package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sync"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/plugin"
)

// notes keeps what a plugin noted on the pages of the sites (see plugin.Note): a file per site in the storage of the
// plugins, /<plugin>/notes/<site>.json, which maps the address of a page to its note. A plugin answers an event or an
// action of a page with a note, or with Forget; the note goes along with every later event and action of the page, and
// the editor of the page shows it. Without a storage the notes live in memory alone.
type notes struct {
	store resource.ReadWriter // nil: memory alone
	dir   string              // "/<plugin>/notes"

	mu     sync.Mutex
	memory map[string]map[string]plugin.Note // site → address → note, without a storage
}

// maxNotes is how many pages of a site a plugin may note something on; a note beyond is not kept (and logged).
const maxNotes = 10000

var errTooManyNotes = errors.New("the plugin noted something on too many pages of the site")

func newNotes(store resource.ReadWriter, name string) *notes {
	return &notes{store: store, dir: "/" + name + "/notes", memory: map[string]map[string]plugin.Note{}}
}

// of are the notes on the pages of a site.
func (n *notes) of(ctx context.Context, siteName string) (map[string]plugin.Note, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.read(ctx, siteName)
}

// on is the note on the page at address of the site, nil when there is none.
func (n *notes) on(ctx context.Context, siteName, address string) (*plugin.Note, error) {
	all, err := n.of(ctx, siteName)
	if err != nil {
		return nil, err
	}
	if note, ok := all[address]; ok {
		return &note, nil
	}
	return nil, nil //nolint:nilnil // no note is no error
}

// update keeps what change makes of the note on the page at address of the site (nil: none), one change at a time,
// and returns the note before.
func (n *notes) update(
	ctx context.Context, siteName, address string, change func(current *plugin.Note) (*plugin.Note, error),
) (*plugin.Note, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	all, err := n.read(ctx, siteName)
	if err != nil {
		return nil, err
	}
	var before *plugin.Note
	if note, ok := all[address]; ok {
		before = &note
	}
	note, err := change(before)
	if err != nil {
		return nil, err
	}
	if note == nil {
		if before == nil {
			return nil, nil //nolint:nilnil // nothing was there, and nothing is
		}
		delete(all, address)
		return before, n.write(ctx, siteName, all)
	}
	data, err := json.Marshal(note)
	if err != nil {
		return nil, err
	}
	if len(data) > plugin.MaxNote {
		return nil, fmt.Errorf("the note on %s is larger than %d bytes", address, plugin.MaxNote)
	}
	if before == nil && len(all) >= maxNotes {
		return nil, errTooManyNotes
	}
	all[address] = *note
	return before, n.write(ctx, siteName, all)
}

func (n *notes) read(ctx context.Context, siteName string) (map[string]plugin.Note, error) {
	if n.store == nil {
		if all := maps.Clone(n.memory[siteName]); all != nil {
			return all, nil
		}
		return map[string]plugin.Note{}, nil
	}
	file := n.dir + "/" + siteName + ".json"
	got, err := n.store.Get(ctx, file)
	if errors.Is(err, resource.ErrNotFound) {
		return map[string]plugin.Note{}, nil
	}
	if err != nil {
		return nil, err
	}
	all := map[string]plugin.Note{}
	if err := json.Unmarshal(got.Data, &all); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return all, nil
}

func (n *notes) write(ctx context.Context, siteName string, all map[string]plugin.Note) error {
	if n.store == nil {
		n.memory[siteName] = all
		return nil
	}
	file := n.dir + "/" + siteName + ".json"
	if len(all) == 0 {
		err := n.store.Delete(ctx, file)
		if errors.Is(err, resource.ErrNotFound) {
			return nil
		}
		return err
	}
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return n.store.Put(ctx, file, data)
}
