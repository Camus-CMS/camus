package draft

import (
	"context"
	"errors"
	"maps"
	"sync"
	"testing"

	"github.com/camus-cms/camus/internal/resource"
)

// counted is a store that counts its reads, as "Get /path", "List /dir" and "Exists /path".
type counted struct {
	*resource.Mem
	mu    sync.Mutex
	reads map[string]int
}

func newCounted(files map[string][]byte) *counted {
	return &counted{Mem: resource.NewMem(files), reads: map[string]int{}}
}

func (c *counted) note(read string) {
	c.mu.Lock()
	c.reads[read]++
	c.mu.Unlock()
}

func (c *counted) Get(ctx context.Context, p string) (*resource.Resource, error) {
	c.note("Get " + p)
	return c.Mem.Get(ctx, p)
}

func (c *counted) List(ctx context.Context, dir string) ([]resource.Entry, error) {
	c.note("List " + dir)
	return c.Mem.List(ctx, dir)
}

func (c *counted) Exists(ctx context.Context, p string) (bool, error) {
	c.note("Exists " + p)
	return c.Mem.Exists(ctx, p)
}

// counts are the reads so far, and none from then on.
func (c *counted) counts() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := maps.Clone(c.reads)
	clear(c.reads)
	return out
}

// A render reads a page, a folder and a file many times: the overlay it reads through reads each once, a page that is
// not there too, and gives every caller a copy of its own. The next render, through an overlay of its own, reads anew.
func TestAnOverlayReadsWhatItHasReadOnce(t *testing.T) {
	ctx := t.Context()
	saved := newCounted(map[string][]byte{
		"/sites/demo/a.yaml":   []byte("title: A\n"),
		"/sites/demo/logo.png": {1, 2, 3},
	})
	drafts := NewStore(resource.NewMem(nil))
	render := func() {
		overlay := &Overlay{Driver: saved, Drafts: drafts, User: "anna"}
		for range 3 {
			loaded, err := overlay.Get(ctx, "/sites/demo/a.yaml")
			if err != nil || string(loaded.Data) != "title: A\n" {
				t.Fatalf("the page: %v %v", loaded, err)
			}
			loaded.Data[0] = 'X' // what a caller changes is its own
			if _, err := overlay.Get(ctx, "/sites/demo/missing.yaml"); !errors.Is(err, resource.ErrNotFound) {
				t.Fatalf("a page that is not there: %v", err)
			}
			entries, err := overlay.List(ctx, "/sites/demo")
			if err != nil || len(entries) != 2 || entries[0].Name != "a.yaml" {
				t.Fatalf("the folder: %v %v", entries, err)
			}
			entries[0].Name = "changed.yaml"
			if there, err := overlay.Exists(ctx, "/sites/demo/logo.png"); !there || err != nil {
				t.Fatalf("the file: %v %v", there, err)
			}
		}
	}
	want := map[string]int{
		"Get /sites/demo/a.yaml": 1, "Get /sites/demo/missing.yaml": 1, "List /sites/demo": 1,
		"Exists /sites/demo/logo.png": 1,
	}
	for round := range 2 {
		render()
		if got := saved.counts(); !maps.Equal(got, want) {
			t.Fatalf("render %d read\n %v\nwant\n %v", round, got, want)
		}
	}
}

// An overlay asks the store of the drafts once which there are, and reads only the user's: the pages without one cost
// no lookup each.
func TestAnOverlayReadsOnlyTheDraftsThereAre(t *testing.T) {
	ctx := t.Context()
	store := newCounted(nil)
	drafts := NewStore(store)
	for _, d := range []*Draft{
		{User: "anna", Path: "/sites/demo/a.yaml", Data: "title: A as Anna's draft has it\n"},
		{User: "ben", Path: "/sites/demo/b.yaml", Data: "title: B as Ben's draft has it\n"},
	} {
		if err := drafts.Put(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	saved := resource.NewMem(map[string][]byte{
		"/sites/demo/a.yaml": []byte("title: A\n"),
		"/sites/demo/b.yaml": []byte("title: B\n"),
		"/sites/demo/c.yaml": []byte("title: C\n"),
		"/sites/demo/d.yaml": []byte("title: D\n"),
	})
	store.counts()
	overlay := &Overlay{Driver: saved, Drafts: drafts, User: "anna"}
	for page, want := range map[string]string{
		"/sites/demo/a.yaml": "title: A as Anna's draft has it\n",
		"/sites/demo/b.yaml": "title: B\n", // Ben's draft is his
		"/sites/demo/c.yaml": "title: C\n",
		"/sites/demo/d.yaml": "title: D\n",
	} {
		if loaded, err := overlay.Get(ctx, page); err != nil || string(loaded.Data) != want {
			t.Fatalf("%s: %v %v", page, loaded, err)
		}
	}
	want := map[string]int{"List /": 1, "Get " + file("anna", "", "/sites/demo/a.yaml"): 1}
	if got := store.counts(); !maps.Equal(got, want) {
		t.Fatalf("the store of the drafts read\n %v\nwant\n %v", got, want)
	}
}
