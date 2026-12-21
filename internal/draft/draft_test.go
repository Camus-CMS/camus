package draft

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/camus-cms/camus/internal/resource"
)

func stores(t *testing.T) map[string]*Store {
	fs, err := resource.NewFS(filepath.Join(t.TempDir(), "drafts"))
	if err != nil {
		t.Fatal(err)
	}
	return map[string]*Store{"mem": NewStore(resource.NewMem(nil)), "fs": NewStore(fs)}
}

func TestADraftBelongsToOneUserAndOnePage(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		if d, err := store.Get(ctx, "anna", "/sites/demo/a.yaml"); d != nil || err != nil {
			t.Fatalf("%s: no draft yet: %v %v", name, d, err)
		}
		if err := store.Put(ctx, &Draft{User: "anna", Path: "/sites/demo/a.yaml", Base: "v1", Data: "title: A\n"}); err != nil {
			t.Fatal(err)
		}
		draft, err := store.Get(ctx, "anna", "/sites/demo/a.yaml")
		if err != nil || draft == nil || draft.Data != "title: A\n" || draft.Base != "v1" || draft.Updated.IsZero() {
			t.Fatalf("%s: the draft comes back as it was stored: %+v %v", name, draft, err)
		}
		for _, other := range [][2]string{{"ben", "/sites/demo/a.yaml"}, {"anna", "/sites/demo/b.yaml"}} {
			if d, _ := store.Get(ctx, other[0], other[1]); d != nil {
				t.Errorf("%s: %s/%s sees a draft that is not theirs", name, other[0], other[1])
			}
		}
		v := draft.Version()
		draft.Data = "title: B\n"
		if err := store.Put(ctx, draft); err != nil {
			t.Fatal(err)
		}
		if again, _ := store.Get(ctx, "anna", "/sites/demo/a.yaml"); again.Version() == v || again.Base != "v1" {
			t.Errorf("%s: a changed draft has a new version and keeps its base: %+v", name, again)
		}
		if err := store.Delete(ctx, "anna", "/sites/demo/a.yaml"); err != nil {
			t.Fatal(err)
		}
		if d, _ := store.Get(ctx, "anna", "/sites/demo/a.yaml"); d != nil {
			t.Errorf("%s: deleted", name)
		}
		if err := store.Delete(ctx, "anna", "/sites/demo/a.yaml"); err != nil {
			t.Errorf("%s: deleting what is not there is no error: %v", name, err)
		}
	}
}

func TestPruneDropsWhatIsRefusedAndLeavesOtherFilesAlone(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		for _, p := range []string{"/sites/demo/a.yaml", "/sites/demo/gone.yaml"} {
			if err := store.Put(ctx, &Draft{User: "anna", Path: p, Data: "x"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.rw.Put(ctx, "/notes.json", []byte("not a draft")); err != nil {
			t.Fatal(err)
		}
		n, err := store.Prune(ctx, func(d *Draft) bool { return d.Path != "/sites/demo/gone.yaml" })
		if err != nil || n != 1 {
			t.Fatalf("%s: one removed: %d %v", name, n, err)
		}
		if d, _ := store.Get(ctx, "anna", "/sites/demo/a.yaml"); d == nil {
			t.Errorf("%s: the other one stays", name)
		}
		if d, _ := store.Get(ctx, "anna", "/sites/demo/gone.yaml"); d != nil {
			t.Errorf("%s: the refused one is gone", name)
		}
		if ok, _ := store.rw.Exists(ctx, "/notes.json"); !ok {
			t.Errorf("%s: a file that is not a draft is not touched", name)
		}
	}
}

func TestListFindsTheDraftsAndMoveTakesOneToAnotherPage(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		for _, d := range []*Draft{
			{User: "anna", Path: "/sites/demo/a.yaml", Base: "v1", Data: "a"},
			{User: "ben", Path: "/sites/demo/a.yaml", Base: "v1", Data: "b"},
			{User: "anna", Path: "/sites/demo/c.yaml", Base: "v3", Data: "c"},
		} {
			if err := store.Put(ctx, d); err != nil {
				t.Fatal(err)
			}
		}
		annas, err := store.List(ctx, func(d *Draft) bool { return d.User == "anna" })
		if err != nil || len(annas) != 2 || annas[0].Path != "/sites/demo/c.yaml" {
			t.Fatalf("%s: anna's drafts, the last changed first: %+v %v", name, annas, err)
		}
		if all, _ := store.List(ctx, nil); len(all) != 3 {
			t.Errorf("%s: all drafts: %d", name, len(all))
		}
		draft := annas[1]
		updated := draft.Updated
		if err := store.Move(ctx, draft, "/sites/demo/new/a.yaml", "v2"); err != nil {
			t.Fatal(err)
		}
		if old, _ := store.Get(ctx, "anna", "/sites/demo/a.yaml"); old != nil {
			t.Errorf("%s: nothing left at the old path", name)
		}
		moved, _ := store.Get(ctx, "anna", "/sites/demo/new/a.yaml")
		if moved == nil || moved.Data != "a" || moved.Base != "v2" || !moved.Updated.Equal(updated) || draft.Path != "/sites/demo/new/a.yaml" {
			t.Errorf("%s: the draft at the new path, on the new base, changed when it was: %+v", name, moved)
		}
		if b, _ := store.Get(ctx, "ben", "/sites/demo/a.yaml"); b == nil {
			t.Errorf("%s: another user's draft is not moved along by this", name)
		}
	}
}

// A draft that comes back from the trash takes its place only where its user has no other draft of that page by now.
func TestRestoreLeavesANewerDraftAlone(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		kept := &Draft{User: "anna", Path: "/sites/demo/a.yaml", Base: "v1", Data: "title: Kept\n"}
		if back, err := store.Restore(ctx, kept); !back || err != nil {
			t.Fatalf("%s: comes back: %v %v", name, back, err)
		}
		if d, _ := store.Get(ctx, "anna", "/sites/demo/a.yaml"); d == nil || d.Data != "title: Kept\n" || d.Base != "v1" {
			t.Fatalf("%s: as it was: %+v", name, d)
		}
		if err := store.Put(ctx, &Draft{User: "anna", Path: "/sites/demo/a.yaml", Base: "v2", Data: "title: New\n"}); err != nil {
			t.Fatal(err)
		}
		if back, err := store.Restore(ctx, kept); back || err != nil {
			t.Fatalf("%s: not over the newer one: %v %v", name, back, err)
		}
		if d, _ := store.Get(ctx, "anna", "/sites/demo/a.yaml"); d.Data != "title: New\n" {
			t.Errorf("%s: the newer draft stays: %+v", name, d)
		}
	}
}
