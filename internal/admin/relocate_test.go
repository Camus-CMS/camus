package admin

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// flakyStore is an in-memory store whose writes can be made to fail, to test that a half-finished operation is undone.
// Like the SQL driver, it can refuse to write once the request's context is cancelled (the client went away), and
// cancel it when it writes a given path.
type flakyStore struct {
	*resource.Mem
	failPut, failDelete map[string]bool
	honorContext        bool
	disconnectAt        string
	disconnect          context.CancelFunc
}

func (store *flakyStore) Put(ctx context.Context, resourcePath string, data []byte) error {
	if store.honorContext && ctx.Err() != nil {
		return ctx.Err()
	}
	if resourcePath == store.disconnectAt {
		store.disconnect()
	}
	if store.failPut[resourcePath] {
		return errors.New("disk full")
	}
	return store.Mem.Put(ctx, resourcePath, data)
}

func (store *flakyStore) Delete(ctx context.Context, resourcePath string) error {
	if store.honorContext && ctx.Err() != nil {
		return ctx.Err()
	}
	if resourcePath == store.disconnectAt {
		store.disconnect()
	}
	if store.failDelete[resourcePath] {
		return errors.New("permission denied")
	}
	return store.Mem.Delete(ctx, resourcePath)
}

// snapshotOf returns the content of every file in the store, to compare before and after.
func snapshotOf(t *testing.T, store resource.Driver) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	err := resource.WalkFiles(context.Background(), store, "/", func(p string) error {
		file, err := store.Get(context.Background(), p)
		if err != nil {
			return err
		}
		snapshot[p] = string(file.Data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func newTestRelocator(t *testing.T, files map[string]string) (*relocator, *flakyStore) {
	t.Helper()
	raw := map[string][]byte{}
	for p, content := range files {
		raw[p] = []byte(content)
	}
	store := &flakyStore{Mem: resource.NewMem(raw), failPut: map[string]bool{}, failDelete: map[string]bool{}}
	sites, err := site.NewRegistry([]site.Site{{Name: "demo", Root: "/sites/demo", Default: true}}, false)
	if err != nil {
		t.Fatal(err)
	}
	mediaPolicy := media.NewPolicy(nil)
	return &relocator{guarded: store, raw: store, sites: sites, media: mediaPolicy, packs: langpack.Builtin()}, store
}

var relocationFixture = map[string]string{
	"/sites/demo/index.yaml":       "type: page\ntitle: Home\nfields:\n  source: /news\n  first: ref:/news/a\n",
	"/sites/demo/about.yaml":       "type: page\ntitle: About\nfields:\n  next: ref:/news/b\n",
	"/sites/demo/news/a.yaml":      "type: article\ntitle: A\nfields:\n  related: [\"ref:/news/b\"]\n",
	"/sites/demo/news/b.yaml":      "type: article\ntitle: B\nfields:\n  related: [\"ref:/news/a\"]\n",
	"/sites/demo/news/img/pic.png": "not really a png",
}

func TestACarryOutThatFailsHalfwayUndoesEverything(t *testing.T) {
	moveFolder := relocation{From: "/sites/demo/news", To: "/sites/demo/articles", Move: true, UpdateReferences: true}
	for name, breakIt := range map[string]func(*flakyStore){
		"writing the second new file":  func(s *flakyStore) { s.failPut["/sites/demo/articles/b.yaml"] = true },
		"writing the last new file":    func(s *flakyStore) { s.failPut["/sites/demo/articles/img/pic.png"] = true },
		"updating the first referrer":  func(s *flakyStore) { s.failPut["/sites/demo/about.yaml"] = true },
		"updating the second referrer": func(s *flakyStore) { s.failPut["/sites/demo/index.yaml"] = true },
		"deleting the first original":  func(s *flakyStore) { s.failDelete["/sites/demo/news/a.yaml"] = true },
		"deleting the last original":   func(s *flakyStore) { s.failDelete["/sites/demo/news/img/pic.png"] = true },
	} {
		relocator, store := newTestRelocator(t, relocationFixture)
		before := snapshotOf(t, store)
		plan, err := relocator.planRelocation(context.Background(), moveFolder)
		if err != nil || len(plan.Conflicts) != 0 || len(plan.Blocked) != 0 || len(plan.Rewrites) != 2 {
			t.Fatalf("%s: planning: %v %+v", name, err, plan)
		}
		breakIt(store)
		err = relocator.carryOut(context.Background(), plan)
		if err == nil || !strings.Contains(err.Error(), "everything was undone") {
			t.Errorf("%s: want an error saying everything was undone, got %v", name, err)
		}
		// Reads and the undo must work again, then compare.
		store.failPut, store.failDelete = map[string]bool{}, map[string]bool{}
		if after := snapshotOf(t, store); !reflect.DeepEqual(before, after) {
			t.Errorf("%s: the content changed although the operation failed:\nbefore %v\nafter  %v", name, before, after)
		}
	}
}

func TestCarryOutPerformsTheWholePlan(t *testing.T) {
	relocator, store := newTestRelocator(t, relocationFixture)
	plan, err := relocator.planRelocation(context.Background(), relocation{From: "/sites/demo/news", To: "/sites/demo/articles", Move: true, UpdateReferences: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := relocator.carryOut(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	after := snapshotOf(t, store)
	want := map[string]string{
		"/sites/demo/index.yaml":           "type: page\ntitle: Home\nfields:\n  source: /articles\n  first: ref:/articles/a\n",
		"/sites/demo/about.yaml":           "type: page\ntitle: About\nfields:\n  next: ref:/articles/b\n",
		"/sites/demo/articles/a.yaml":      "type: article\ntitle: A\nfields:\n  related: [\"ref:/articles/b\"]\n",
		"/sites/demo/articles/b.yaml":      "type: article\ntitle: B\nfields:\n  related: [\"ref:/articles/a\"]\n",
		"/sites/demo/articles/img/pic.png": "not really a png",
	}
	if !reflect.DeepEqual(after, want) {
		t.Errorf("result:\n%v\nwant:\n%v", after, want)
	}
}

// Plans are computed from what is stored right now, so they never act on a stale picture; and they never write.
func TestPlanningDoesNotWrite(t *testing.T) {
	relocator, store := newTestRelocator(t, relocationFixture)
	before := snapshotOf(t, store)
	for _, request := range []relocation{
		{From: "/sites/demo/news/a.yaml", To: "/sites/demo/news/alpha.yaml", Move: true, UpdateReferences: true, LeaveRedirect: true},
		{From: "/sites/demo/news", To: "/sites/demo/copy", RetargetInsideCopy: true},
		{From: "/sites/demo/news/img/pic.png", To: "/sites/demo/pic.png", Move: true},
	} {
		store.failPut["/sites/demo/anything"] = true
		if _, err := relocator.planRelocation(context.Background(), request); err != nil {
			t.Errorf("%+v: %v", request, err)
		}
	}
	if !reflect.DeepEqual(before, snapshotOf(t, store)) {
		t.Error("planning changed the content")
	}
}

// The client can go away in the middle of a move (the browser tab is closed). A store that honors the request's context
// (the SQL driver) would then refuse every further write: the move would stop halfway, and so would its undo. Once
// begun, a move is carried through.
func TestCarryOutFinishesWhenTheClientGoesAway(t *testing.T) {
	moveFolder := relocation{From: "/sites/demo/news", To: "/sites/demo/articles", Move: true, UpdateReferences: true}

	// The client goes away while the new files are written: the move is finished all the same.
	relocator, store := newTestRelocator(t, relocationFixture)
	plan, err := relocator.planRelocation(context.Background(), moveFolder)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store.honorContext, store.disconnectAt, store.disconnect = true, "/sites/demo/articles/a.yaml", cancel
	if err := relocator.carryOut(ctx, plan); err != nil {
		t.Fatalf("the move must be finished: %v", err)
	}
	after := snapshotOf(t, store)
	if _, moved := after["/sites/demo/articles/img/pic.png"]; !moved || len(after) != 5 || after["/sites/demo/news/a.yaml"] != "" {
		t.Errorf("everything moved, nothing left behind: %v", after)
	}

	// The client goes away just as a step fails: the undo is complete all the same.
	relocator, store = newTestRelocator(t, relocationFixture)
	before := snapshotOf(t, store)
	plan, err = relocator.planRelocation(context.Background(), moveFolder)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	store.honorContext, store.disconnectAt, store.disconnect = true, "/sites/demo/news/a.yaml", cancel
	store.failDelete["/sites/demo/news/a.yaml"] = true
	if err := relocator.carryOut(ctx, plan); err == nil || !strings.Contains(err.Error(), "everything was undone") {
		t.Fatalf("want an error saying everything was undone, got %v", err)
	}
	store.failDelete = map[string]bool{}
	if after := snapshotOf(t, store); !reflect.DeepEqual(before, after) {
		t.Errorf("the undo is complete:\nbefore %v\nafter  %v", before, after)
	}
}
