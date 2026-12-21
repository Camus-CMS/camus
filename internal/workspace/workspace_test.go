package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/journal"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// liveState is a release for the tests: files in memory, with an ID that a test changes when it "publishes". It keeps
// every content it held, as the store of the releases does.
type liveState struct {
	*resource.Mem
	id    string
	blobs map[string][]byte
}

func (l *liveState) Revision() string { return l.id }

func (l *liveState) Put(ctx context.Context, p string, data []byte) error {
	l.blobs[sum(string(data))] = data
	return l.Mem.Put(ctx, p, data)
}

func (l *liveState) Blob(_ context.Context, hash string) ([]byte, error) {
	if data, ok := l.blobs[hash]; ok {
		return data, nil
	}
	return nil, resource.ErrNotFound
}

func (l *liveState) Hash(ctx context.Context, p string) (string, error) {
	loaded, err := l.Get(ctx, p)
	if err != nil {
		return "", err
	}
	return sum(string(loaded.Data)), nil
}

func sum(content string) string {
	s := sha256.Sum256([]byte(content))
	return hex.EncodeToString(s[:])
}

func newManager(t *testing.T, live map[string][]byte) (*Manager, *liveState) {
	t.Helper()
	sites, err := site.NewRegistry([]site.Site{{Name: "demo", Hosts: []string{"demo.test"}, Root: "/sites/demo"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	state := &liveState{Mem: resource.NewMem(live), id: "r1", blobs: map[string][]byte{}}
	for _, data := range live {
		state.blobs[sum(string(data))] = data
	}
	manager := &Manager{
		Store: resource.NewMem(nil),
		Sites: sites,
		Live:  func(context.Context) (Base, error) { return state, nil },
		Wrap: func(view *View, _ *journal.Journal) (resource.ReadWriter, resource.ReadWriter) {
			return view, view
		},
	}
	return manager, state
}

func read(t *testing.T, d resource.Driver, p string) string {
	t.Helper()
	loaded, err := d.Get(context.Background(), p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(loaded.Data)
}

func names(t *testing.T, d resource.Driver, dir string) string {
	t.Helper()
	entries, err := d.List(context.Background(), dir)
	if err != nil {
		t.Fatalf("list %s: %v", dir, err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir {
			out = append(out, e.Name+"/")
		} else {
			out = append(out, e.Name)
		}
	}
	return strings.Join(out, " ")
}

func TestViewLaysChangesOverLive(t *testing.T) {
	ctx := context.Background()
	manager, live := newManager(t, map[string][]byte{
		"/sites/demo/index.yaml":              []byte("title: Start"),
		"/sites/demo/internal/a.yaml":         []byte("title: A"),
		"/sites/demo/internal/b.yaml":         []byte("title: B"),
		"/sites/demo/internal/archive/x.yaml": []byte("title: X"),
		"/sites/demo/news/n.yaml":             []byte("title: N"),
		"/sites/demo/internal/media/logo.png": []byte("png"),
	})
	err := manager.Create(ctx, &Workspace{Name: "board", Site: "demo", Paths: []string{"/internal"}, Users: []string{"anna"}},
		"admin")
	if err != nil {
		t.Fatal(err)
	}
	view, err := manager.View(ctx, "board")
	if err != nil {
		t.Fatal(err)
	}
	if err := view.Put(ctx, "/sites/demo/internal/a.yaml", []byte("title: A2")); err != nil {
		t.Fatal(err)
	}
	if err := view.Put(ctx, "/sites/demo/internal/new/c.yaml", []byte("title: C")); err != nil {
		t.Fatal(err)
	}
	if err := view.Delete(ctx, "/sites/demo/internal/b.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := view.Delete(ctx, "/sites/demo/internal/archive/x.yaml"); err != nil {
		t.Fatal(err)
	}

	if got := read(t, view, "/sites/demo/internal/a.yaml"); got != "title: A2" {
		t.Errorf("the workspace's own state: %q", got)
	}
	if got := read(t, live, "/sites/demo/internal/a.yaml"); got != "title: A" {
		t.Errorf("live changed: %q", got)
	}
	if got := read(t, view, "/sites/demo/index.yaml"); got != "title: Start" {
		t.Errorf("what the workspace did not change reads through: %q", got)
	}
	if ok, _ := view.Exists(ctx, "/sites/demo/internal/b.yaml"); ok {
		t.Error("a deleted file still exists")
	}
	if got := names(t, view, "/sites/demo/internal"); got != "a.yaml media/ new/" {
		t.Errorf("the folder lists %q (the empty folder archive/ goes, new/ comes)", got)
	}
	if err := view.Put(ctx, "/sites/demo/news/n.yaml", []byte("title: N2")); !errors.Is(err, ErrOutside) {
		t.Errorf("a write outside the paths: %v", err)
	}
	if err := view.Delete(ctx, "/sites/demo/index.yaml"); !errors.Is(err, ErrOutside) {
		t.Errorf("a deletion outside the paths: %v", err)
	}
	// the metadata of a file in the paths belong to it
	if err := view.Put(ctx, "/sites/demo/internal/media/_meta/logo.png.yaml", []byte("alt: Logo")); err != nil {
		t.Errorf("the metadata of a file in the paths: %v", err)
	}

	changes, err := view.Changes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range changes {
		got = append(got, c.Kind+" "+c.Path)
	}
	want := []string{
		"modified /sites/demo/internal/a.yaml",
		"deleted /sites/demo/internal/archive/x.yaml",
		"deleted /sites/demo/internal/b.yaml",
		"added /sites/demo/internal/media/_meta/logo.png.yaml",
		"added /sites/demo/internal/new/c.yaml",
	}
	if !slices.Equal(got, want) {
		t.Errorf("changes\n got %q\nwant %q", got, want)
	}

	// back to the live state: no change any more
	if err := view.Put(ctx, "/sites/demo/internal/a.yaml", []byte("title: A")); err != nil {
		t.Fatal(err)
	}
	if err := view.Delete(ctx, "/sites/demo/internal/new/c.yaml"); err != nil {
		t.Fatal(err)
	}
	paths, _ := view.Paths(ctx)
	if slices.Contains(paths, "/sites/demo/internal/a.yaml") ||
		slices.Contains(paths, "/sites/demo/internal/new/c.yaml") {
		t.Errorf("changes taken back are still there: %q", paths)
	}
	// what is left: two deletions, which have no content, and the metadata
	if objects := countFiles(t, manager.Store, "/board/objects"); objects != 1 {
		t.Errorf("%d contents are kept, not 1", objects)
	}
}

func TestViewConflictsAndSettling(t *testing.T) {
	ctx := context.Background()
	manager, live := newManager(t, map[string][]byte{
		"/sites/demo/internal/a.yaml": []byte("title: A"),
		"/sites/demo/internal/b.yaml": []byte("title: B"),
	})
	if err := manager.Create(ctx, &Workspace{Name: "w", Site: "demo", Paths: []string{"/internal"}}, "admin"); err != nil {
		t.Fatal(err)
	}
	view, _ := manager.View(ctx, "w")
	_ = view.Put(ctx, "/sites/demo/internal/a.yaml", []byte("title: A (workspace)"))
	_ = view.Put(ctx, "/sites/demo/internal/b.yaml", []byte("title: B (workspace)"))

	// another release goes live: it changed a.yaml otherwise, and b.yaml just as the workspace did
	_ = live.Put(ctx, "/sites/demo/internal/a.yaml", []byte("title: A (live)"))
	_ = live.Put(ctx, "/sites/demo/internal/b.yaml", []byte("title: B (workspace)"))
	live.id = "r2"
	view, err := manager.View(ctx, "w")
	if err != nil {
		t.Fatal(err)
	}
	conflicts, err := view.Conflicts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(conflicts, []string{"/sites/demo/internal/a.yaml"}) {
		t.Errorf("conflicts: %q", conflicts)
	}
	if paths, _ := view.Paths(ctx); slices.Contains(paths, "/sites/demo/internal/b.yaml") {
		t.Error("a change that is live now was not dropped")
	}
	if got := read(t, view, "/sites/demo/internal/a.yaml"); got != "title: A (workspace)" {
		t.Errorf("the workspace shows %q", got)
	}

	// keeping it settles the conflict, giving it up shows live
	if err := manager.Resolve(ctx, "w", "/sites/demo/internal/a.yaml", true); err != nil {
		t.Fatal(err)
	}
	if conflicts, _ := view.Conflicts(ctx); len(conflicts) != 0 {
		t.Errorf("still in conflict: %q", conflicts)
	}
	if got := read(t, view, "/sites/demo/internal/a.yaml"); got != "title: A (workspace)" {
		t.Errorf("kept: %q", got)
	}
	if err := manager.Resolve(ctx, "w", "/sites/demo/internal/a.yaml", false); err != nil {
		t.Fatal(err)
	}
	if got := read(t, view, "/sites/demo/internal/a.yaml"); got != "title: A (live)" {
		t.Errorf("given up: %q", got)
	}
	if objects := countFiles(t, manager.Store, "/w/objects"); objects != 0 {
		t.Errorf("%d contents are left over", objects)
	}
}

func countFiles(t *testing.T, d resource.Driver, dir string) int {
	t.Helper()
	n := 0
	if err := resource.WalkFiles(context.Background(), d, dir, func(string) error { n++; return nil }); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestManagerMembersChoicesAndLocks(t *testing.T) {
	ctx := context.Background()
	manager, _ := newManager(t, map[string][]byte{"/sites/demo/internal/a.yaml": []byte("title: A")})
	choices := &memChoices{}
	manager.Choices = choices
	err := manager.Create(ctx, &Workspace{
		Name: "board", Title: "Board", Site: "demo", Paths: []string{"/internal", "/internal/sub", "x"},
		Roles: []string{"board"}, Exclusive: true,
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	w, _ := manager.Get(ctx, "board")
	if !slices.Equal(w.Paths, []string{"/internal", "/x"}) {
		t.Errorf("paths %q", w.Paths)
	}
	if err := manager.Create(ctx, &Workspace{Name: "board", Site: "demo", Paths: []string{"/"}}, "admin"); !errors.Is(err,
		ErrExists) {
		t.Errorf("a second workspace of the same name: %v", err)
	}
	if err := manager.Create(ctx, &Workspace{Name: "Gross", Site: "demo", Paths: []string{"/"}}, "admin"); !errors.Is(err,
		ErrInvalid) {
		t.Errorf("an invalid name: %v", err)
	}
	if err := manager.Create(ctx, &Workspace{Name: "empty", Site: "nowhere", Paths: []string{"/"}}, "admin"); !errors.Is(err,
		ErrInvalid) {
		t.Errorf("a missing site: %v", err)
	}

	member := &authz.Principal{User: "bert", Roles: []string{"editor", "board"}}
	stranger := &authz.Principal{User: "carla", Roles: []string{"editor"}}
	publisher := &authz.Principal{User: "dora", Roles: []string{"publisher"}}
	if err := manager.Choose(ctx, stranger, "board"); !errors.Is(err, ErrNotMember) {
		t.Errorf("a stranger enters: %v", err)
	}
	for _, who := range []*authz.Principal{member, publisher} {
		if err := manager.Choose(ctx, who, "board"); err != nil {
			t.Errorf("%s may enter: %v", who.User, err)
		}
	}
	entered, err := manager.Enter(ctx, member)
	if err != nil {
		t.Fatal(err)
	}
	if NameFrom(entered) != "board" || ViewFrom(entered) == nil {
		t.Error("the request is not inside the workspace")
	}
	sw := &Switch{Default: resource.NewMem(nil)}
	if err := sw.Put(entered, "/sites/demo/internal/a.yaml", []byte("title: A2")); err != nil {
		t.Fatal(err)
	}
	if ok, _ := sw.Exists(ctx, "/sites/demo/internal/a.yaml"); ok {
		t.Error("the working tree got the workspace's change")
	}
	view := ViewFrom(entered)
	if got := read(t, view, "/sites/demo/internal/a.yaml"); got != "title: A2" {
		t.Errorf("the workspace shows %q", got)
	}

	// the exclusive workspace holds its paths in the working tree, for people; the server itself may still write there
	asStranger := authz.WithPrincipal(ctx, stranger)
	if err := manager.Check(asStranger, "/sites/demo/internal/a.yaml", nil, false); !errors.Is(err, ErrLocked) {
		t.Errorf("a write in the working tree to a held path: %v", err)
	}
	if err := manager.Check(asStranger, "/sites/demo/index.yaml", nil, false); err != nil {
		t.Errorf("a write beside it: %v", err)
	}
	if err := manager.Check(ctx, "/sites/demo/internal/a.yaml", nil, false); err != nil {
		t.Errorf("the server is held off: %v", err)
	}

	// once it is gone, whoever worked in it works in the working tree again
	if err := manager.Delete(ctx, "board"); err != nil {
		t.Fatal(err)
	}
	if left := countFiles(t, manager.Store, "/"); left != 0 {
		t.Errorf("%d files of the workspace are left", left)
	}
	again, err := manager.Enter(ctx, member)
	if err != nil || From(again) != nil {
		t.Errorf("enter a deleted workspace: %v, %v", From(again), err)
	}
	if err := manager.Check(asStranger, "/sites/demo/internal/a.yaml", nil, false); err != nil {
		t.Errorf("the lock outlived the workspace: %v", err)
	}
}

type memChoices struct{ chosen map[string]string }

func (c *memChoices) Workspace(_ context.Context, user string) (string, error) {
	return c.chosen[user], nil
}

func (c *memChoices) SetWorkspace(_ context.Context, user, name string) error {
	if c.chosen == nil {
		c.chosen = map[string]string{}
	}
	c.chosen[user] = name
	return nil
}

func TestReviewersOfAWorkspace(t *testing.T) {
	ctx := context.Background()
	manager, _ := newManager(t, map[string][]byte{"/sites/demo/internal/a.yaml": []byte("title: A")})
	err := manager.Create(ctx, &Workspace{
		Name: "board", Site: "demo", Paths: []string{"/internal"}, Users: []string{"bert"},
		Reviewers: People{Users: []string{" rita ", "rita"}, Groups: []string{"legal"}},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Create(ctx, &Workspace{Name: "open", Site: "demo", Paths: []string{"/"}}, "admin"); err != nil {
		t.Fatal(err)
	}
	reviewed, _ := manager.Get(ctx, "board")
	open, _ := manager.Get(ctx, "open")
	if !reviewed.Reviewed() || open.Reviewed() {
		t.Errorf("reviewed: %v, %v", reviewed.Reviewed(), open.Reviewed())
	}
	if !slices.Equal(reviewed.Reviewers.Users, []string{"rita"}) {
		t.Errorf("the reviewers are not cleaned: %q", reviewed.Reviewers.Users)
	}
	stored, err := manager.Store.Get(ctx, "/board"+definitionFile)
	if err != nil || !strings.Contains(string(stored.Data), "reviewers:") {
		t.Errorf("the definition without its reviewers: %v\n%s", err, stored.Data)
	}
	if stored, err = manager.Store.Get(ctx, "/open"+definitionFile); err != nil || strings.Contains(string(stored.Data),
		"reviewers") {
		t.Errorf("a definition with reviewers it has not: %v\n%s", err, stored.Data)
	}

	rita := &authz.Principal{User: "rita", Roles: []string{"editor"}}
	lawyer := &authz.Principal{User: "lena", Roles: []string{"editor"}, Groups: []string{"legal"}}
	noEditor := &authz.Principal{User: "rita"}
	member := &authz.Principal{User: "bert", Roles: []string{"editor", "publisher"}}
	for _, who := range []*authz.Principal{rita, lawyer} {
		if !reviewed.Reviewer(who) || !reviewed.MayEnter(who, false) {
			t.Errorf("%s is a reviewer who may look at the workspace", who.User)
		}
	}
	if reviewed.Reviewer(noEditor) || reviewed.Reviewer(member) || open.Reviewer(rita) {
		t.Error("a reviewer without the role editor, or one who is not named")
	}
}

func TestManagersOfAWorkspace(t *testing.T) {
	ctx := context.Background()
	manager, _ := newManager(t, map[string][]byte{"/sites/demo/internal/a.yaml": []byte("title: A")})
	err := manager.Create(ctx, &Workspace{
		Name: "board", Site: "demo", Paths: []string{"/internal"}, Users: []string{"bert"},
		Managers: People{Users: []string{" karin ", "karin"}, Roles: []string{"chair"}},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	managed, _ := manager.Get(ctx, "board")
	if !managed.Managed() || managed.Reviewed() || !slices.Equal(managed.Managers.Users, []string{"karin"}) {
		t.Errorf("the managers: %+v", managed.Managers)
	}
	stored, err := manager.Store.Get(ctx, "/board"+definitionFile)
	if err != nil || !strings.Contains(string(stored.Data), "managers:") {
		t.Errorf("the definition without its managers: %v\n%s", err, stored.Data)
	}

	karin := &authz.Principal{User: "karin", Roles: []string{"editor"}}
	chair := &authz.Principal{User: "otto", Roles: []string{"editor", "chair"}}
	member := &authz.Principal{User: "bert", Roles: []string{"editor"}}
	for _, who := range []*authz.Principal{karin, chair} {
		if !managed.Manager(who) || !managed.MayEnter(who, false) {
			t.Errorf("%s is a manager who may work in the workspace", who.User)
		}
	}
	if managed.Manager(member) || managed.Manager(&authz.Principal{User: "karin"}) {
		t.Error("a member, or a manager without the role editor, manages it")
	}
}

func TestAWorkspaceIsNamedAfterItsTitle(t *testing.T) {
	for title, want := range map[string]string{
		"Blog Editors":          "blog-editors",
		"  Board & Treasury! ":  "board-treasury",
		"Übersetzungen 2027":    "uebersetzungen-2027",
		"!!!":                   "workspace",
		strings.Repeat("a", 70): strings.Repeat("a", 63),
	} {
		if got := NameOf(title); got != want {
			t.Errorf("NameOf(%q) = %q, want %q", title, got, want)
		}
	}
	ctx := context.Background()
	manager, _ := newManager(t, map[string][]byte{"/sites/demo/internal/a.yaml": []byte("title: A")})
	var names []string
	for range 3 {
		space := &Workspace{Title: "Board", Site: "demo", Paths: []string{"/internal"}}
		if err := manager.Create(ctx, space, "admin"); err != nil {
			t.Fatal(err)
		}
		names = append(names, space.Name)
	}
	if !slices.Equal(names, []string{"board", "board-2", "board-3"}) {
		t.Errorf("names %q", names)
	}
	long := &Workspace{Title: strings.Repeat("b", 70), Site: "demo", Paths: []string{"/internal"}}
	again := &Workspace{Title: strings.Repeat("b", 70), Site: "demo", Paths: []string{"/internal"}}
	for _, space := range []*Workspace{long, again} {
		if err := manager.Create(ctx, space, "admin"); err != nil {
			t.Fatal(err)
		}
	}
	if again.Name != strings.Repeat("b", 61)+"-2" {
		t.Errorf("a long name with a number: %q", again.Name)
	}
}
