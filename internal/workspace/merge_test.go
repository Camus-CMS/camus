package workspace

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/journal"
	"github.com/camus-cms/camus/internal/resource"
)

// conflictSetup is a workspace "w" in which anna changed a.yaml, and a release that then went live with a.yaml changed
// otherwise. What the workspace writes is recorded in its journal.
func conflictSetup(t *testing.T) (*Manager, *liveState) {
	t.Helper()
	ctx := context.Background()
	manager, live := newManager(t, map[string][]byte{"/sites/demo/internal/a.yaml": []byte("title: A\nteaser: T\n")})
	manager.Wrap = func(view *View, changes *journal.Journal) (resource.ReadWriter, resource.ReadWriter) {
		writer := &journal.Writer{RW: view, Journal: changes, Hash: hashOf, User: authz.UserFrom}
		return writer, writer
	}
	if err := manager.Create(ctx, &Workspace{Name: "w", Site: "demo", Paths: []string{"/internal"}}, "admin"); err != nil {
		t.Fatal(err)
	}
	inside, err := manager.EnterWorkspace(as("anna"), "w")
	if err != nil {
		t.Fatal(err)
	}
	raw := &Switch{Default: resource.NewMem(nil), Raw: true}
	if err := raw.Put(inside, "/sites/demo/internal/a.yaml", []byte("title: A (anna)\nteaser: T\n")); err != nil {
		t.Fatal(err)
	}
	if err := live.Put(ctx, "/sites/demo/internal/a.yaml", []byte("title: A\nteaser: T (live)\n")); err != nil {
		t.Fatal(err)
	}
	live.id = "r2"
	return manager, live
}

func wsAuthors(t *testing.T, manager *Manager, before, after string) ([]string, bool) {
	t.Helper()
	users, complete, err := manager.Journal("w").Authors(context.Background(), "/sites/demo/internal/a.yaml", before, after,
		time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return users, complete
}

func TestAConflictIsMergedWithWhoWroteIt(t *testing.T) {
	manager, _ := conflictSetup(t)
	view, err := manager.View(context.Background(), "w")
	if err != nil {
		t.Fatal(err)
	}
	sides, err := view.Sides(context.Background(), "/sites/demo/internal/a.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(sides.Base) != "title: A\nteaser: T\n" || string(sides.Ours) != "title: A (anna)\nteaser: T\n" ||
		string(sides.Theirs) != "title: A\nteaser: T (live)\n" || !sides.BaseKnown {
		t.Fatalf("sides %+v", sides)
	}

	merged := "title: A (anna)\nteaser: T (live)\n"
	err = manager.Merge(as("bert"), "w", "/sites/demo/internal/a.yaml", []byte(merged), "another state")
	if !errors.Is(err, ErrStale) {
		t.Errorf("a merge of another state: %v", err)
	}
	if err := manager.Merge(as("bert"), "w", "/sites/demo/internal/a.yaml", []byte(merged), sides.State); err != nil {
		t.Fatal(err)
	}
	view, _ = manager.View(context.Background(), "w")
	if conflicts, _ := view.Conflicts(context.Background()); len(conflicts) != 0 {
		t.Errorf("still in conflict: %q", conflicts)
	}
	if got := read(t, view, "/sites/demo/internal/a.yaml"); got != merged {
		t.Errorf("the workspace has %q", got)
	}
	if _, err := view.Sides(context.Background(), "/sites/demo/internal/a.yaml"); !errors.Is(err, ErrNoConflict) {
		t.Errorf("the sides of no conflict: %v", err)
	}
	// published over what is live, it is anna's change, and bert's, who merged it
	if users, complete := wsAuthors(t, manager, sum("title: A\nteaser: T (live)\n"), sum(merged)); !complete ||
		!slices.Equal(users, []string{"anna", "bert"}) {
		t.Errorf("authors %q, %v", users, complete)
	}
}

func TestKeepingAConflictNamesWhoKeptIt(t *testing.T) {
	manager, live := conflictSetup(t)
	if err := manager.Resolve(as("carla"), "w", "/sites/demo/internal/a.yaml", true); err != nil {
		t.Fatal(err)
	}
	if users, complete := wsAuthors(t, manager, sum("title: A\nteaser: T (live)\n"), sum("title: A (anna)\nteaser: T\n")); !complete ||
		!slices.Equal(users, []string{"anna", "carla"}) {
		t.Errorf("authors %q, %v", users, complete)
	}

	// once the release that held what the workspace stood on is gone, nobody knows it any more
	if err := live.Put(context.Background(), "/sites/demo/internal/a.yaml", []byte("title: A\nteaser: T (again)\n")); err != nil {
		t.Fatal(err)
	}
	live.id = "r3"
	delete(live.blobs, sum("title: A\nteaser: T (live)\n"))
	view, _ := manager.View(context.Background(), "w")
	sides, err := view.Sides(context.Background(), "/sites/demo/internal/a.yaml")
	if err != nil || sides.BaseKnown || sides.Base != nil {
		t.Errorf("an unknown base: %+v, %v", sides, err)
	}
}
