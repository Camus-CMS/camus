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

// takeSetup is a manager whose working tree starts as what is live, with a journal of its own.
type takeSetup struct {
	t       *testing.T
	manager *Manager
	live    *liveState
	tree    *journal.Writer
	checked map[string]bool // the paths the checks of the working tree were asked about: with content (true) or not
}

func newTakeSetup(t *testing.T, live map[string][]byte) *takeSetup {
	t.Helper()
	manager, state := newManager(t, live)
	disk := map[string][]byte{}
	for p, data := range live {
		disk[p] = data
	}
	vfs := resource.NewVFS()
	if err := vfs.Mount("/", resource.NewMem(disk)); err != nil {
		t.Fatal(err)
	}
	setup := &takeSetup{t: t, manager: manager, live: state, checked: map[string]bool{}}
	setup.tree = &journal.Writer{RW: vfs, Journal: journal.New(resource.NewMem(nil)), Hash: hashOf, User: authz.UserFrom}
	setup.tree.Check = func(ctx context.Context, p string, data []byte, deleting bool) error {
		setup.checked[p] = data != nil
		return manager.Check(ctx, p, data, deleting)
	}
	manager.Tree = setup.tree
	return setup
}

func hashOf(ctx context.Context, src resource.Driver, p string) (string, error) {
	loaded, err := src.Get(ctx, p)
	if err != nil {
		return "", err
	}
	return sum(string(loaded.Data)), nil
}

func as(user string) context.Context {
	return authz.WithPrincipal(context.Background(), &authz.Principal{User: user, Roles: []string{"editor"}})
}

func (s *takeSetup) create(name string, exclusive bool) {
	s.t.Helper()
	err := s.manager.Create(context.Background(), &Workspace{
		Name: name, Site: "demo", Paths: []string{"/internal"}, Exclusive: exclusive,
		Users: []string{"anna", "bert"},
	}, "admin")
	if err != nil {
		s.t.Fatal(err)
	}
}

// inside writes into the workspace as a request does: recorded in its journal, with the user of the request.
func (s *takeSetup) inside(name string) *journal.Writer {
	s.t.Helper()
	view, err := s.manager.View(context.Background(), name)
	if err != nil {
		s.t.Fatal(err)
	}
	return &journal.Writer{RW: view, Journal: s.manager.Journal(name), Hash: hashOf, User: authz.UserFrom}
}

func (s *takeSetup) authors(p, before, after string) ([]string, bool) {
	s.t.Helper()
	users, complete, err := s.tree.Journal.Authors(context.Background(), p, before, after, time.Now())
	if err != nil {
		s.t.Fatal(err)
	}
	return users, complete
}

func TestTakeBringsChangesIntoTheWorkingTreeWithTheirAuthors(t *testing.T) {
	setup := newTakeSetup(t, map[string][]byte{
		"/sites/demo/internal/a.yaml": []byte("title: A"),
		"/sites/demo/internal/b.yaml": []byte("title: B"),
		"/sites/demo/index.yaml":      []byte("title: Start"),
	})
	setup.create("team", false)
	anna, bert := setup.inside("team"), setup.inside("team")
	steps := []error{
		anna.Put(as("anna"), "/sites/demo/internal/a.yaml", []byte("title: A2")),
		bert.Put(as("bert"), "/sites/demo/internal/a.yaml", []byte("title: A3")),
		anna.Delete(as("anna"), "/sites/demo/internal/b.yaml"),
		anna.Put(as("anna"), "/sites/demo/internal/d.yaml", []byte("title: D")),
		bert.Put(as("bert"), "/sites/demo/internal/picture.bin", []byte("pixels")),
	}
	for _, err := range steps {
		if err != nil {
			t.Fatal(err)
		}
	}

	taken, err := setup.manager.Take(as("carla"), "team", nil, false)
	if err != nil || taken != 4 {
		t.Fatalf("take: %d, %v", taken, err)
	}
	if got := read(t, setup.tree, "/sites/demo/internal/a.yaml"); got != "title: A3" {
		t.Errorf("the working tree has %q", got)
	}
	if got := read(t, setup.tree, "/sites/demo/internal/picture.bin"); got != "pixels" {
		t.Errorf("the streamed file is %q", got)
	}
	if ok, _ := setup.tree.Exists(context.Background(), "/sites/demo/internal/b.yaml"); ok {
		t.Error("the deletion did not reach the working tree")
	}
	view, err := setup.manager.View(context.Background(), "team")
	if err != nil {
		t.Fatal(err)
	}
	if paths, _ := view.Paths(context.Background()); len(paths) != 0 {
		t.Errorf("the workspace still has %q", paths)
	}
	if got := read(t, view, "/sites/demo/internal/a.yaml"); got != "title: A" {
		t.Errorf("the workspace shows %q, not what is live", got)
	}
	// a model goes through the checks with its content, any other file as a stream
	if !setup.checked["/sites/demo/internal/a.yaml"] || setup.checked["/sites/demo/internal/picture.bin"] {
		t.Errorf("checked %v", setup.checked)
	}

	// the four-eyes approval tells those who wrote the changes in the workspace, not who took them
	if users, complete := setup.authors("/sites/demo/internal/a.yaml", sum("title: A"), sum("title: A3")); !complete ||
		!slices.Equal(users, []string{"anna", "bert"}) {
		t.Errorf("authors of a: %q, %v", users, complete)
	}
	if users, complete := setup.authors("/sites/demo/internal/b.yaml", sum("title: B"), ""); !complete ||
		!slices.Equal(users, []string{"anna"}) {
		t.Errorf("authors of the deletion: %q, %v", users, complete)
	}
	if users, complete := setup.authors("/sites/demo/internal/d.yaml", "", sum("title: D")); !complete ||
		!slices.Equal(users, []string{"anna"}) {
		t.Errorf("authors of the new file: %q, %v", users, complete)
	}
}

func TestTakeAsksBeforeItOverwritesTheWorkingTree(t *testing.T) {
	setup := newTakeSetup(t, map[string][]byte{
		"/sites/demo/internal/a.yaml": []byte("title: A"),
		"/sites/demo/internal/c.yaml": []byte("title: C"),
	})
	setup.create("team", false)
	anna := setup.inside("team")
	for _, err := range []error{
		anna.Put(as("anna"), "/sites/demo/internal/a.yaml", []byte("title: A2")),
		anna.Put(as("anna"), "/sites/demo/internal/c.yaml", []byte("title: C2")),
		setup.tree.Put(as("erik"), "/sites/demo/internal/c.yaml", []byte("title: C-erik")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	var changed *TreeChangedError
	taken, err := setup.manager.Take(as("anna"), "team", nil, false)
	if !errors.As(err, &changed) || !slices.Equal(changed.Paths, []string{"/sites/demo/internal/c.yaml"}) ||
		taken != 0 {
		t.Fatalf("take over a change of the working tree: %d, %v", taken, err)
	}
	if got := read(t, setup.tree, "/sites/demo/internal/a.yaml"); got != "title: A" {
		t.Errorf("a refused take wrote %q", got)
	}

	// the others alone
	taken, err = setup.manager.Take(as("anna"), "team", []string{"/sites/demo/internal/a.yaml"}, false)
	if err != nil || taken != 1 {
		t.Fatalf("take the others: %d, %v", taken, err)
	}
	if got := read(t, setup.tree, "/sites/demo/internal/c.yaml"); got != "title: C-erik" {
		t.Errorf("the working tree lost its change: %q", got)
	}

	// overwriting: whoever takes decided it, and is recorded for what the working tree had
	taken, err = setup.manager.Take(as("bert"), "team", []string{"/sites/demo/internal"}, true)
	if err != nil || taken != 1 {
		t.Fatalf("overwrite: %d, %v", taken, err)
	}
	if got := read(t, setup.tree, "/sites/demo/internal/c.yaml"); got != "title: C2" {
		t.Errorf("the working tree has %q", got)
	}
	if users, complete := setup.authors("/sites/demo/internal/c.yaml", sum("title: C"), sum("title: C2")); !complete ||
		!slices.Equal(users, []string{"anna"}) {
		t.Errorf("authors over what was live: %q, %v", users, complete)
	}
	if users, complete := setup.authors("/sites/demo/internal/c.yaml", sum("title: C-erik"), sum("title: C2")); !complete ||
		!slices.Equal(users, []string{"anna", "bert"}) {
		t.Errorf("authors over the working tree: %q, %v", users, complete)
	}
}

func TestTakeMergedBringsInTheWorkOfBoth(t *testing.T) {
	setup := newTakeSetup(t, map[string][]byte{"/sites/demo/internal/c.yaml": []byte("title: C\nteaser: T\n")})
	setup.create("team", false)
	for _, err := range []error{
		setup.inside("team").Put(as("anna"), "/sites/demo/internal/c.yaml", []byte("title: C (anna)\nteaser: T\n")),
		setup.tree.Put(as("erik"), "/sites/demo/internal/c.yaml", []byte("title: C\nteaser: T (erik)\n")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	sides, err := setup.manager.TreeSides(context.Background(), "team", "/sites/demo/internal/c.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(sides.Base) != "title: C\nteaser: T\n" || string(sides.Ours) != "title: C (anna)\nteaser: T\n" ||
		string(sides.Theirs) != "title: C\nteaser: T (erik)\n" {
		t.Fatalf("sides %+v", sides)
	}
	merged := "title: C (anna)\nteaser: T (erik)\n"
	if err := setup.manager.TakeMerged(as("bert"), "team", "/sites/demo/internal/c.yaml", []byte(merged), "old"); !errors.Is(err, ErrStale) {
		t.Errorf("a merge of another state: %v", err)
	}
	if err := setup.manager.TakeMerged(as("bert"), "team", "/sites/demo/internal/c.yaml", []byte(merged), sides.State); err != nil {
		t.Fatal(err)
	}
	if got := read(t, setup.tree, "/sites/demo/internal/c.yaml"); got != merged {
		t.Errorf("the working tree has %q", got)
	}
	view, _ := setup.manager.View(context.Background(), "team")
	if paths, _ := view.Paths(context.Background()); len(paths) != 0 {
		t.Errorf("the workspace still has %q", paths)
	}
	if !setup.checked["/sites/demo/internal/c.yaml"] {
		t.Error("the merge passed the checks of the working tree by")
	}
	// over what was live: erik's change, anna's, and bert's, who merged them
	if users, complete := setup.authors("/sites/demo/internal/c.yaml", sum("title: C\nteaser: T\n"), sum(merged)); !complete ||
		!slices.Equal(users, []string{"anna", "bert", "erik"}) {
		t.Errorf("authors of the merge: %q, %v", users, complete)
	}
	if _, err := setup.manager.TreeSides(context.Background(), "team", "/sites/demo/internal/c.yaml"); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("the sides of a change that is gone: %v", err)
	}
}

func TestTakeKeepsToTheLocksAndMakesUpNoAuthors(t *testing.T) {
	setup := newTakeSetup(t, map[string][]byte{"/sites/demo/internal/a.yaml": []byte("title: A")})
	setup.create("team", true)
	view, err := setup.manager.View(context.Background(), "team")
	if err != nil {
		t.Fatal(err)
	}
	// written past the journal of the workspace: nobody knows who wrote it
	if err := view.Put(context.Background(), "/sites/demo/internal/a.yaml", []byte("title: A2")); err != nil {
		t.Fatal(err)
	}
	setup.create("other", true)
	if _, err := setup.manager.Take(as("anna"), "team", nil, false); !errors.Is(err, ErrLocked) {
		t.Fatalf("another exclusive workspace holds the path: %v", err)
	}
	if err := setup.manager.Delete(context.Background(), "other"); err != nil {
		t.Fatal(err)
	}
	// its own exclusivity does not hold the workspace back
	if taken, err := setup.manager.Take(as("anna"), "team", nil, false); err != nil || taken != 1 {
		t.Fatalf("take: %d, %v", taken, err)
	}
	if users, complete := setup.authors("/sites/demo/internal/a.yaml", sum("title: A"), sum("title: A2")); complete ||
		len(users) != 0 {
		t.Errorf("authors made up: %q, %v", users, complete)
	}
}

func TestAuthorsTellWhoWroteTheChangesOfAWorkspace(t *testing.T) {
	setup := newTakeSetup(t, map[string][]byte{
		"/sites/demo/internal/a.yaml": []byte("title: A"),
		"/sites/demo/internal/b.yaml": []byte("title: B"),
	})
	setup.create("board", false)
	inside := setup.inside("board")
	if err := inside.Put(as("anna"), "/sites/demo/internal/a.yaml", []byte("title: A2")); err != nil {
		t.Fatal(err)
	}
	if err := inside.Put(as("bert"), "/sites/demo/internal/b.yaml", []byte("title: B2")); err != nil {
		t.Fatal(err)
	}
	if err := inside.Put(as("anna"), "/sites/demo/internal/b.yaml", []byte("title: B3")); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	authors, complete, err := setup.manager.Authors(ctx, "board", nil)
	if err != nil || !complete || !slices.Equal(authors, []string{"anna", "bert"}) {
		t.Errorf("all of them: %q, %v, %v", authors, complete, err)
	}
	authors, _, err = setup.manager.Authors(ctx, "board", []string{"/sites/demo/internal/a.yaml"})
	if err != nil || !slices.Equal(authors, []string{"anna"}) {
		t.Errorf("one file: %q, %v", authors, err)
	}
	byPath, err := setup.manager.ChangeAuthors(ctx, "board", nil)
	if err != nil || len(byPath) != 2 || !slices.Equal(byPath["/sites/demo/internal/a.yaml"].Users, []string{"anna"}) ||
		!slices.Equal(byPath["/sites/demo/internal/b.yaml"].Users, []string{"anna", "bert"}) {
		t.Errorf("by change: %+v, %v", byPath, err)
	}
}
