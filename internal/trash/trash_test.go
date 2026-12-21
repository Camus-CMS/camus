package trash

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

// tree is a working tree with a page and an image.
func tree(t *testing.T) resource.ReadWriter {
	t.Helper()
	return resource.NewMem(map[string][]byte{
		"/sites/demo/a.yaml":    []byte("title: A\n"),
		"/sites/demo/media.jpg": []byte(strings.Repeat("x", 100)),
	})
}

func stores(t *testing.T, maxSize int64) map[string]*Store {
	t.Helper()
	fs, err := resource.NewFS(filepath.Join(t.TempDir(), "trash"))
	if err != nil {
		t.Fatal(err)
	}
	return map[string]*Store{
		"mem": New(resource.NewMem(nil), 30*24*time.Hour, maxSize),
		"fs":  New(fs, 30*24*time.Hour, maxSize),
	}
}

func read(t *testing.T, store *Store, id string, index int) (string, error) {
	t.Helper()
	r, err := store.Open(context.Background(), id, index)
	if err != nil {
		return "", err
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	return string(data), err
}

func TestADeletionIsKeptWithItsFilesAndComesBackAsItWas(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t, 1<<20) {
		src := tree(t)
		item, err := store.Put(ctx, Item{
			Path: "/sites/demo", Kind: KindFolder, User: "anna",
			Files: []File{{Path: "/sites/demo/a.yaml"}, {Path: "/sites/demo/media.jpg"}},
		}, src)
		if err != nil {
			t.Fatal(name, err)
		}
		if len(item.ID) != 32 || item.Size != 109 || item.Files[0].Size != 9 || len(item.Files[1].Sum) != 64 ||
			item.Deleted.IsZero() {
			t.Fatalf("%s: kept with its sizes and sums: %+v", name, item)
		}
		if text, err := read(t, store, item.ID, 0); err != nil || text != "title: A\n" {
			t.Errorf("%s: the page as it was: %q %v", name, text, err)
		}
		if list, _ := store.List(ctx, func(*Item) bool { return true }); len(list) != 1 || list[0].ID != item.ID {
			t.Errorf("%s: listed: %+v", name, list)
		}
		// another Store on the same storage (a restart) finds it
		again := New(store.rw, store.keep, store.maxSize)
		if found, err := again.Get(ctx, item.ID); err != nil || found.Path != "/sites/demo" || len(found.Files) != 2 {
			t.Errorf("%s: read again from the storage: %+v %v", name, found, err)
		}
		if err := store.Remove(ctx, item.ID); err != nil {
			t.Fatal(name, err)
		}
		if _, err := store.Get(ctx, item.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: removed: %v", name, err)
		}
		if entries, _ := store.rw.List(ctx, "/"); len(entries) != 0 {
			t.Errorf("%s: nothing is left of it: %+v", name, entries)
		}
	}
}

func TestTheOldestGoFirstAndWhatIsLargerThanTheTrashIsNotKept(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	store := New(resource.NewMem(nil), 30*24*time.Hour, 150)
	store.Now = func() time.Time { return now }
	src := tree(t)
	image := []File{{Path: "/sites/demo/media.jpg"}}
	first, err := store.Put(ctx, Item{Path: "/sites/demo/media.jpg", Kind: KindFile, User: "anna", Files: image}, src)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	page := []File{{Path: "/sites/demo/a.yaml"}}
	second, err := store.Put(ctx, Item{Path: "/sites/demo/a.yaml", Kind: KindPage, User: "anna", Files: page}, src)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	if _, err := store.Put(ctx, Item{Path: "/sites/demo/media.jpg", Kind: KindFile, Files: image}, src); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the oldest made room: %v", err)
	}
	if _, err := store.Get(ctx, second.ID); err != nil {
		t.Errorf("the page still fits: %v", err)
	}
	store.maxSize = 50
	if _, err := store.Put(ctx, Item{Path: "/sites/demo/media.jpg", Kind: KindFile, Files: image}, src); !errors.Is(
		err, ErrTooLarge) {
		t.Errorf("larger than the whole trash: %v", err)
	}
	if list, _ := store.List(ctx, func(*Item) bool { return true }); len(list) != 2 {
		t.Errorf("a deletion that does not fit takes nothing away: %+v", list)
	}
}

func TestADeletionGoesAfterTheDaysTheTrashKeepsIt(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	store := New(resource.NewMem(nil), 30*24*time.Hour, 1<<20)
	store.Now = func() time.Time { return now }
	page := []File{{Path: "/sites/demo/a.yaml"}}
	item, err := store.Put(ctx, Item{Path: "/sites/demo/a.yaml", Kind: KindPage, Files: page}, tree(t))
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(30 * 24 * time.Hour)
	if _, err := store.Get(ctx, item.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired: %v", err)
	}
	var gone []string
	if n, err := store.Prune(ctx, func(_ context.Context, item *Item) { gone = append(gone, item.Path) }); n != 1 ||
		err != nil || len(gone) != 1 || gone[0] != "/sites/demo/a.yaml" {
		t.Errorf("pruned: %d %v, heard of %v", n, err, gone)
	}
	if entries, _ := store.rw.List(ctx, "/"); len(entries) != 0 {
		t.Errorf("nothing is left of it: %+v", entries)
	}
}

func TestAContentThatChangedInTheTrashDoesNotComeBack(t *testing.T) {
	ctx := context.Background()
	store := New(resource.NewMem(nil), time.Hour, 1<<20)
	page := []File{{Path: "/sites/demo/a.yaml"}}
	item, err := store.Put(ctx, Item{Path: "/sites/demo/a.yaml", Kind: KindPage, Files: page}, tree(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.rw.Put(ctx, contentOf(item.ID, 0), []byte("title: B\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := read(t, store, item.ID, 0); err == nil {
		t.Error("a content that is not the one deleted ends in an error")
	}
	if _, err := store.Open(ctx, item.ID, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such file: %v", err)
	}
	if _, err := store.Get(ctx, "../etc"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no ID: %v", err)
	}
}

func TestWhatIsLeftOfADeletionThatWasNotKeptWholeGoes(t *testing.T) {
	ctx := context.Background()
	rw := resource.NewMem(nil)
	id := strings.Repeat("ab", 16)
	if err := rw.Put(ctx, contentOf(id, 0), []byte("half")); err != nil {
		t.Fatal(err)
	}
	store := New(rw, time.Hour, 1<<20)
	if list, err := store.List(ctx, func(*Item) bool { return true }); err != nil || len(list) != 0 {
		t.Fatalf("no deletion: %+v %v", list, err)
	}
	if ok, _ := rw.Exists(ctx, contentOf(id, 0)); ok {
		t.Error("the content without its JSON file went")
	}
}
