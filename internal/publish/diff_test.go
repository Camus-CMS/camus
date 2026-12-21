package publish_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// ---- Helpers ------------------------------------------------------------------------------

// agedFS: file system source; all files get an old timestamp so that the hash cache
// trusts them (freshly written files count as "racy" and are always hashed again).
type agedFS struct {
	*resource.FS
	dir string
	t   *testing.T
}

func newAgedFS(t *testing.T) *agedFS {
	dir := t.TempDir()
	fs, err := resource.NewFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	return &agedFS{FS: fs, dir: dir, t: t}
}

func (a *agedFS) write(p, content string) {
	a.t.Helper()
	if err := a.Put(context.Background(), p, []byte(content)); err != nil {
		a.t.Fatal(err)
	}
}

func (a *agedFS) remove(p string) {
	a.t.Helper()
	if err := os.Remove(filepath.Join(a.dir, filepath.FromSlash(p))); err != nil {
		a.t.Fatal(err)
	}
}

// age makes all existing files old (= "stable").
func (a *agedFS) age() {
	old := time.Now().Add(-time.Hour)
	_ = filepath.WalkDir(a.dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			_ = os.Chtimes(p, old, old)
		}
		return nil
	})
}

func newPub(t *testing.T) (*publish.Publisher, string) {
	reg, err := site.NewRegistry([]site.Site{
		{Name: "demo", Hosts: []string{"demo.test"}, Root: "/sites/demo", Default: true},
		{Name: "blog", Hosts: []string{"blog.test"}, Root: "/sites/blog"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store, err := publish.NewFSStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return &publish.Publisher{Store: store, Sites: reg, Hasher: publish.NewHasher("")}, dir
}

func sha(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func paths(d *publish.Diff, kind string) []string {
	var out []string
	for _, c := range d.Changes {
		if c.Kind == kind {
			out = append(out, c.Path)
		}
	}
	sort.Strings(out)
	return out
}

func eq(a, b []string) bool { return strings.Join(a, "|") == strings.Join(b, "|") }

// ---- Hash cache -----------------------------------------------------------------------------

func TestHasher(t *testing.T) {
	ctx := context.Background()
	src := newAgedFS(t)
	src.write("/a.txt", "content A")
	src.write("/b.txt", "content B")
	src.age()
	hasher := publish.NewHasher("")

	got, err := hasher.Hash(ctx, src, "/a.txt")
	if err != nil || got != sha("content A") {
		t.Fatalf("hash: %v %v", got, err)
	}
	if _, _ = hasher.Hash(ctx, src, "/a.txt"); hasher.Computed() != 1 {
		t.Errorf("an unchanged, stable file must be served from the cache, computed %d times", hasher.Computed())
	}

	// Content changes (different timestamp/size): hash again.
	src.write("/a.txt", "content A, now longer")
	if got, _ := hasher.Hash(ctx, src, "/a.txt"); got != sha("content A, now longer") || hasher.Computed() != 2 {
		t.Errorf("a changed file must be re-hashed: %s computed=%d", got, hasher.Computed())
	}
	// Freshly changed files count as "racy": the same timestamp could be written again.
	before := hasher.Computed()
	_, _ = hasher.Hash(ctx, src, "/a.txt")
	_, _ = hasher.Hash(ctx, src, "/a.txt")
	if hasher.Computed() != before+2 {
		t.Errorf("a file modified within the racy window must never be trusted from the cache (computed %d, want %d)", hasher.Computed(), before+2)
	}
	// Same size, different content, new timestamp: detected as well.
	src.write("/b.txt", "content X") // same length as "content B"
	if got, _ := hasher.Hash(ctx, src, "/b.txt"); got != sha("content X") {
		t.Error("same size, different content and mtime must be detected")
	}
	if _, err := hasher.Hash(ctx, src, "/missing.txt"); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("missing file: %v", err)
	}
}

func TestHasherPersistsAndPrunes(t *testing.T) {
	ctx := context.Background()
	src := newAgedFS(t)
	src.write("/a.txt", "A")
	src.write("/b.txt", "B")
	src.age()
	file := filepath.Join(t.TempDir(), "sub", "hashcache.json")

	h1 := publish.NewHasher(file)
	h1.BeginScan()
	_, _ = h1.Hash(ctx, src, "/a.txt")
	_, _ = h1.Hash(ctx, src, "/b.txt")
	h1.EndScan() // stores

	h2 := publish.NewHasher(file) // "restart"
	if got, _ := h2.Hash(ctx, src, "/a.txt"); got != sha("A") || h2.Computed() != 0 {
		t.Errorf("a restarted process must reuse the stored hashes: computed %d", h2.Computed())
	}
	// A full pass without b.txt removes its entry.
	h2.BeginScan()
	_, _ = h2.Hash(ctx, src, "/a.txt")
	h2.EndScan()
	h3 := publish.NewHasher(file)
	_, _ = h3.Hash(ctx, src, "/b.txt")
	if h3.Computed() != 1 {
		t.Errorf("entries of files not seen in the last full scan must be dropped, computed %d", h3.Computed())
	}
	// A damaged cache is ignored, not turned into an error.
	_ = os.WriteFile(file, []byte("{broken"), 0o644)
	if h4 := publish.NewHasher(file); h4 == nil {
		t.Error("a corrupt cache file must not break startup")
	}
}

// ---- Comparison working tree ↔ release -------------------------------------------------------

func seedWorkingTree(t *testing.T) *agedFS {
	src := newAgedFS(t)
	src.write("/sites/demo/index.yaml", "type: page\ntitle: Home\n")
	src.write("/sites/demo/news/a.yaml", "type: article\ntitle: A1\n")
	src.write("/sites/demo/news/b.yaml", "type: article\ntitle: B\n")
	src.write("/sites/demo/other/x.yaml", "type: page\ntitle: X\n")
	src.write("/sites/demo/media/logo.png", "png")
	src.write("/sites/demo/media/x.bin", "a file")
	src.write("/sites/blog/index.yaml", "type: page\ntitle: Blog\n")
	src.write("/themes/mini/theme.yaml", "title: Mini\nversion: 1\n")
	src.write("/themes/mini/templates/default.full.gohtml", "<h1>{{.Model.Title}}</h1>")
	src.age()
	return src
}

func TestDiffWorkingTree(t *testing.T) {
	ctx := context.Background()
	pub, _ := newPub(t)
	src := seedWorkingTree(t)
	v1, err := pub.Publish(ctx, src, publish.Options{Activate: true})
	if err != nil {
		t.Fatal(err)
	}

	diff, err := pub.Diff(ctx, src, "", 0)
	if err != nil || diff.Total.Total() != 0 || len(diff.Groups) != 0 || diff.Base != v1.ID || diff.Against != "working tree" {
		t.Fatalf("right after a publish nothing differs: %+v %v", diff, err)
	}

	// Changes across the whole tree.
	src.write("/sites/demo/news/a.yaml", "type: article\ntitle: A2\n")
	src.write("/sites/demo/news/c.yaml", "type: article\ntitle: C\n")
	src.remove("/sites/demo/other/x.yaml") // the directory "other" therefore disappears
	src.write("/sites/blog/index.yaml", "type: page\ntitle: New blog\n")
	src.write("/themes/mini/templates/default.full.gohtml", "<h2>{{.Model.Title}}</h2>")
	src.write("/notes.txt", "note")
	src.write("/sites/demo/.git/config", "hidden") // is never published, so never reported either
	_ = os.MkdirAll(filepath.Join(src.dir, "sites/demo/empty"), 0o755)
	src.remove("/sites/demo/media/x.bin") // a file becomes a directory
	src.write("/sites/demo/media/x.bin/y.txt", "now a folder")

	diff, err = pub.Diff(ctx, src, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/notes.txt", "/sites/demo/media/x.bin/y.txt", "/sites/demo/news/c.yaml"}; !eq(paths(diff, "added"), want) {
		t.Errorf("added = %v, want %v", paths(diff, "added"), want)
	}
	if want := []string{"/sites/blog/index.yaml", "/sites/demo/news/a.yaml", "/themes/mini/templates/default.full.gohtml"}; !eq(paths(diff, "modified"), want) {
		t.Errorf("modified = %v, want %v", paths(diff, "modified"), want)
	}
	if want := []string{"/sites/demo/media/x.bin", "/sites/demo/other/x.yaml"}; !eq(paths(diff, "deleted"), want) {
		t.Errorf("deleted = %v, want %v", paths(diff, "deleted"), want)
	}
	if diff.Total != (publish.Counts{Added: 3, Modified: 3, Deleted: 2}) {
		t.Errorf("total = %+v", diff.Total)
	}

	// Groups with ready-made proposals for a partial publish.
	groups := map[string]publish.Group{}
	var order []string
	for _, g := range diff.Groups {
		groups[g.Scope] = g
		order = append(order, g.Scope)
	}
	if !eq(order, []string{"other", "site:blog", "site:demo", "theme:mini"}) {
		t.Errorf("groups: %v", order)
	}
	if g := groups["site:demo"]; g.Counts != (publish.Counts{Added: 2, Modified: 1, Deleted: 2}) || len(g.Parts) != 3 ||
		g.Publish["sites"].([]string)[0] != "demo" {
		t.Errorf("site:demo: %+v", g)
	}
	if got := groups["site:demo"].Parts; got[0].Path != "/sites/demo/media" || got[1].Path != "/sites/demo/news" || got[2].Path != "/sites/demo/other" {
		t.Errorf("parts must be the first level below the site root: %+v", got)
	}
	if g := groups["theme:mini"]; g.Publish["paths"].([]string)[0] != "/themes/mini" || g.Parts != nil {
		t.Errorf("theme group: %+v", g)
	}
	if g := groups["other"]; g.Publish["paths"].([]string)[0] != "/notes.txt" {
		t.Errorf("other group: %+v", g)
	}

	// Titles and URLs of the affected pages (also for deleted ones, from the old blob).
	byPath := map[string]publish.Change{}
	for _, c := range diff.Changes {
		byPath[c.Path] = c
	}
	for resourcePath, want := range map[string][3]string{
		"/sites/demo/news/a.yaml":  {"model", "A2", "/news/a"},
		"/sites/demo/news/c.yaml":  {"model", "C", "/news/c"},
		"/sites/demo/other/x.yaml": {"model", "X", "/other/x"},
		"/sites/blog/index.yaml":   {"model", "New blog", "/"},
		"/notes.txt":               {"file", "", ""},
		"/themes/mini/theme.yaml":  {"", "", ""}, // unchanged: not included
		"/sites/demo/media/x.bin":  {"file", "", ""},
	} {
		change, ok := byPath[resourcePath]
		if want[0] == "" {
			if ok {
				t.Errorf("%s must not be reported", resourcePath)
			}
			continue
		}
		if !ok || change.Type != want[0] || change.Title != want[1] || change.URL != want[2] {
			t.Errorf("%s: %+v, want type/title/url %v", resourcePath, change, want)
		}
	}
	if byPath["/themes/mini/templates/default.full.gohtml"].Type != "theme" {
		t.Error("theme files are typed as theme")
	}

	// A short form to read.
	text := diff.Text()
	for _, want := range []string{"M  /sites/demo/news/a.yaml  (A2)", "A  /notes.txt", "D  /sites/demo/other/x.yaml  (X)", `site:blog:`} {
		if !strings.Contains(text, want) {
			t.Errorf("text format lacks %q:\n%s", want, text)
		}
	}
	// Limit only cuts the list, never the counters and groups.
	short, _ := pub.Diff(ctx, src, "", 2)
	if len(short.Changes) != 2 || !short.Truncated || short.Total != diff.Total || len(short.Groups) != len(diff.Groups) {
		t.Errorf("limit: %d changes truncated=%v total=%+v", len(short.Changes), short.Truncated, short.Total)
	}
	if _, err := pub.Diff(ctx, src, "missing", 0); !errors.Is(err, publish.ErrReleaseNotFound) {
		t.Errorf("unknown release: %v", err)
	}

	// The comparison means the same as publish: after publishing the proposals nothing is left over.
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true, Sites: []string{"blog"}}); err != nil {
		t.Fatal(err)
	}
	after, _ := pub.Diff(ctx, src, "", 0)
	for _, c := range after.Changes {
		if strings.HasPrefix(c.Path, "/sites/blog/") {
			t.Errorf("after publishing the blog group its changes must be gone, still listed: %s", c.Path)
		}
	}
	if after.Total.Total() != diff.Total.Total()-1 {
		t.Errorf("exactly the one blog change must disappear: %d vs %d", after.Total.Total(), diff.Total.Total())
	}
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true}); err != nil {
		t.Fatal(err)
	}
	if final, _ := pub.Diff(ctx, src, "", 0); final.Total.Total() != 0 {
		t.Errorf("after a full publish nothing may differ, but: %+v", final.Total)
	}
}

type countingStore struct {
	publish.Store
	trees atomic.Int64
}

func (c *countingStore) GetTree(ctx context.Context, h string) (*publish.Tree, error) {
	c.trees.Add(1)
	return c.Store.GetTree(ctx, h)
}

// The core idea: equal hashes skip whole subtrees; only directories with changes are
// loaded, and unchanged files are not read again.
func TestDiffTouchesOnlyWhatChanged(t *testing.T) {
	ctx := context.Background()
	pub, _ := newPub(t)
	cs := &countingStore{Store: pub.Store}
	pub.Store = cs
	src := newAgedFS(t)
	for d := 0; d < 200; d++ {
		for f := 0; f < 5; f++ {
			src.write("/sites/demo/d"+itoa(d)+"/f"+itoa(f)+".yaml", "type: page\ntitle: T"+itoa(d)+"-"+itoa(f)+"\n")
		}
	}
	src.age()
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true}); err != nil {
		t.Fatal(err)
	}

	src.write("/sites/demo/d117/f3.yaml", "type: page\ntitle: changed and longer\n")
	cs.trees.Store(0)
	hashedBefore := pub.Hasher.Computed()
	d, err := pub.Diff(ctx, src, "", 0)
	if err != nil || !eq(paths(d, "modified"), []string{"/sites/demo/d117/f3.yaml"}) || d.Total.Total() != 1 {
		t.Fatalf("exactly one change expected: %+v %v", d.Total, err)
	}
	if n := cs.trees.Load(); n > 6 {
		t.Errorf("1000 files, one change: the diff loaded %d trees from the store (want only those along the path)", n)
	}
	if n := pub.Hasher.Computed() - hashedBefore; n != 1 {
		t.Errorf("only the changed file may be read and hashed, got %d", n)
	}
}

func itoa(number int) string {
	if number == 0 {
		return "0"
	}
	var b []byte
	for ; number > 0; number /= 10 {
		b = append([]byte{byte('0' + number%10)}, b...)
	}
	return string(b)
}

// countingDriver counts how often file contents are actually opened or read.
type countingDriver struct {
	resource.Driver
	mu    sync.Mutex
	reads map[string]int
}

func (c *countingDriver) count(p string) { c.mu.Lock(); c.reads[p]++; c.mu.Unlock() }
func (c *countingDriver) Get(ctx context.Context, p string) (*resource.Resource, error) {
	c.count(p)
	return c.Driver.Get(ctx, p)
}

func (c *countingDriver) Open(ctx context.Context, p string) (*resource.File, error) {
	c.count(p)
	return resource.Open(ctx, c.Driver, p)
}

func (c *countingDriver) Stat(ctx context.Context, p string) (*resource.Stat, error) {
	return resource.StatOf(ctx, c.Driver, p) // metadata does not count as reading
}

func TestPublishDoesNotRereadUnchangedFiles(t *testing.T) {
	ctx := context.Background()
	pub, _ := newPub(t)
	src := newAgedFS(t)
	src.write("/sites/demo/index.yaml", "type: page\ntitle: Home\n")
	src.write("/sites/demo/media/video.bin", strings.Repeat("v", 3<<20))
	src.write("/sites/demo/media/picture.png", strings.Repeat("p", 100<<10))
	src.age()
	cd := &countingDriver{Driver: src.FS, reads: map[string]int{}}

	if _, err := pub.Publish(ctx, cd, publish.Options{Activate: true}); err != nil {
		t.Fatal(err)
	}
	if cd.reads["/sites/demo/media/video.bin"] == 0 {
		t.Fatal("the first publish must read the file")
	}
	for k := range cd.reads {
		delete(cd.reads, k)
	}
	src.write("/sites/demo/index.yaml", "type: page\ntitle: New home\n")
	rel, err := pub.Publish(ctx, cd, publish.Options{Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	if cd.reads["/sites/demo/media/video.bin"] != 0 || cd.reads["/sites/demo/media/picture.png"] != 0 {
		t.Errorf("unchanged media must not be read again: %v", cd.reads)
	}
	if cd.reads["/sites/demo/index.yaml"] == 0 {
		t.Error("the changed model must be read")
	}
	// … and the result is complete and correct all the same.
	rd, _ := publish.NewReleaseDriver(ctx, pub.Store, rel.ID, nil)
	res, err := rd.Get(ctx, "/sites/demo/media/video.bin")
	if err != nil || len(res.Data) != 3<<20 || rel.Files != 3 {
		t.Errorf("release content: %v files=%d", err, rel.Files)
	}
}

// ---- Comparison release ↔ release ---------------------------------------------------------

func TestDiffReleases(t *testing.T) {
	ctx := context.Background()
	pub, _ := newPub(t)
	src := seedWorkingTree(t)
	v1, _ := pub.Publish(ctx, src, publish.Options{Activate: true})

	src.write("/sites/demo/news/a.yaml", "type: article\ntitle: A2\n")
	src.remove("/sites/demo/other/x.yaml")
	src.write("/sites/demo/news/c.yaml", "type: article\ntitle: C\n")
	v2, _ := pub.Publish(ctx, src, publish.Options{Activate: true})

	diff, err := pub.DiffReleases(ctx, v2.ID, "", 0)
	if err != nil || diff.Base != v1.ID || diff.Against != v2.ID {
		t.Fatalf("default base is the predecessor: %+v %v", diff, err)
	}
	if !eq(paths(diff, "added"), []string{"/sites/demo/news/c.yaml"}) || !eq(paths(diff, "modified"), []string{"/sites/demo/news/a.yaml"}) ||
		!eq(paths(diff, "deleted"), []string{"/sites/demo/other/x.yaml"}) {
		t.Errorf("changes: %+v", diff.Changes)
	}
	for _, c := range diff.Changes {
		if c.Path == "/sites/demo/other/x.yaml" && c.Title != "X" {
			t.Errorf("a deleted page keeps its old title: %+v", c)
		}
		if c.Path == "/sites/demo/news/a.yaml" && c.Title != "A2" {
			t.Errorf("title from the release content: %+v", c)
		}
	}
	// The first release has no predecessor: everything is new. Compared backwards the kinds are reversed.
	first, _ := pub.DiffReleases(ctx, v1.ID, "", 0)
	if first.Base != "" || first.Total.Added != 9 || first.Total.Modified+first.Total.Deleted != 0 {
		t.Errorf("first release: %+v", first.Total)
	}
	rev, _ := pub.DiffReleases(ctx, v1.ID, v2.ID, 0)
	if rev.Total != (publish.Counts{Added: 1, Modified: 1, Deleted: 1}) || !eq(paths(rev, "deleted"), []string{"/sites/demo/news/c.yaml"}) {
		t.Errorf("reverse comparison: %+v", rev.Total)
	}
	if _, err := pub.DiffReleases(ctx, "missing", "", 0); !errors.Is(err, publish.ErrReleaseNotFound) {
		t.Errorf("unknown release: %v", err)
	}
	// A predecessor that has been deleted in the meantime (GC) is not an error.
	_ = pub.Store.DeleteRelease(ctx, v1.ID)
	if d, err := pub.DiffReleases(ctx, v2.ID, "", 0); err != nil || d.Base != "" || d.Total.Added != 9 {
		t.Errorf("a pruned predecessor must degrade gracefully: %+v %v", d, err)
	}
}

// ---- Dry run ----------------------------------------------------------------------------------

func objects(t *testing.T, dir string) int {
	return countFiles(t, dir, "blobs") + countFiles(t, dir, "trees")
}

func TestPreview(t *testing.T) {
	ctx := context.Background()
	pub, dir := newPub(t)
	src := seedWorkingTree(t)
	src.write("/sites/demo/index.yaml", "type: page\ntitle: Home\nfields: {body: 'see ref:/news/a'}\n")
	src.age()
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true}); err != nil {
		t.Fatal(err)
	}

	if _, err := pub.Preview(ctx, src, publish.Options{Sites: []string{"blog"}}, 0); !errors.Is(err, publish.ErrNothingToPublish) {
		t.Errorf("nothing changed: %v", err)
	}
	src.write("/sites/blog/index.yaml", "type: page\ntitle: New blog\n")
	src.write("/sites/demo/news/c.yaml", "type: article\ntitle: C\n")

	before := objects(t, dir)
	// Selection: the blog only. The change in the demo site is not part of it.
	d, err := pub.Preview(ctx, src, publish.Options{Sites: []string{"blog"}}, 0)
	if err != nil || d.Total != (publish.Counts{Modified: 1}) || !eq(paths(d, "modified"), []string{"/sites/blog/index.yaml"}) {
		t.Fatalf("preview of a selection: %+v %v", d, err)
	}
	// A full publish shows everything.
	if d, _ := pub.Preview(ctx, src, publish.Options{}, 0); d.Total != (publish.Counts{Added: 1, Modified: 1}) {
		t.Errorf("full preview: %+v", d.Total)
	}
	if objects(t, dir) != before {
		t.Error("a dry run must not write anything to the store")
	}

	// Errors that publish would also report, without anything being written.
	src.remove("/sites/demo/news/a.yaml") // the (unchanged) home page refers to this page
	_ = os.Remove(filepath.Join(src.dir, "sites/demo/news/c.yaml"))
	_, err = pub.Preview(ctx, src, publish.Options{Paths: []string{"/sites/demo/news"}}, 0)
	var bl *publish.BrokenLinksError
	if !errors.As(err, &bl) || bl.Report.Broken[0].Ref != "/news/a" || bl.Report.Broken[0].From != "/sites/demo/index.yaml" {
		t.Fatalf("a page outside the selection that links to a deleted page must be reported: %v", err)
	}
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true, Paths: []string{"/sites/demo/news"}}); !errors.As(err, &bl) {
		t.Fatalf("real publish must reject as well: %v", err)
	}
	if objects(t, dir) != before {
		t.Errorf("a rejected partial publish must not leave objects behind (was %d, now %d)", before, objects(t, dir))
	}
	// A missing theme.
	src.write("/sites/demo/news/a.yaml", "type: article\ntitle: A1\n")
	src.write("/sites/blog/_site.yaml", "type: site\nfields: {theme: gone}\n")
	var te *publish.ThemeError
	if _, err := pub.Preview(ctx, src, publish.Options{Sites: []string{"blog"}}, 0); !errors.As(err, &te) {
		t.Errorf("a missing theme must be reported: %v", err)
	}
	if _, err := pub.Preview(ctx, src, publish.Options{Paths: []string{"/sites/blog/_site.yaml"}}, 0); !errors.As(err, &te) {
		t.Errorf("…also when selecting only the file: %v", err)
	}
	src.remove("/sites/blog/_site.yaml")
	// Further error cases as with publish.
	for _, tc := range []struct {
		name string
		o    publish.Options
		want error
	}{
		{"unknown site", publish.Options{Sites: []string{"x"}}, publish.ErrUnknownSite},
		{"hidden path", publish.Options{Paths: []string{"/sites/demo/.git"}}, publish.ErrInvalidPath},
		{"missing everywhere", publish.Options{Paths: []string{"/sites/demo/nope"}}, publish.ErrPathNotFound},
	} {
		if _, err := pub.Preview(ctx, src, tc.o, 0); !errors.Is(err, tc.want) {
			t.Errorf("%s: want %v, got %v", tc.name, tc.want, err)
		}
	}
	empty, _ := newPub(t)
	if _, err := empty.Preview(ctx, src, publish.Options{Sites: []string{"blog"}}, 0); !errors.Is(err, publish.ErrNoBaseRelease) {
		t.Errorf("a partial preview needs an active release: %v", err)
	}
}

// Preview, comparison and publish must mean the same thing.
func TestPreviewEqualsWhatPublishDoes(t *testing.T) {
	ctx := context.Background()
	pub, _ := newPub(t)
	src := seedWorkingTree(t)
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true}); err != nil {
		t.Fatal(err)
	}
	src.write("/sites/demo/news/a.yaml", "type: article\ntitle: A2\n")
	src.write("/sites/demo/media/new.png", "new")
	src.remove("/sites/demo/other/x.yaml")
	src.write("/sites/blog/index.yaml", "type: page\ntitle: New blog\n") // not in the selection

	o := publish.Options{Activate: true, Paths: []string{"/sites/demo/news", "/sites/demo/media", "/sites/demo/other"}}
	preview, err := pub.Preview(ctx, src, o, 0)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := pub.Publish(ctx, src, o)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := pub.DiffReleases(ctx, rel.ID, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"added", "modified", "deleted"} {
		if !eq(paths(preview, kind), paths(actual, kind)) {
			t.Errorf("%s: preview %v, actual release %v", kind, paths(preview, kind), paths(actual, kind))
		}
	}
	if preview.Total != actual.Total {
		t.Errorf("totals differ: %+v vs %+v", preview.Total, actual.Total)
	}
	if !bytes.Contains([]byte(strings.Join(paths(actual, "modified"), ",")), []byte("news/a.yaml")) || strings.Contains(strings.Join(paths(actual, "modified"), ","), "blog") {
		t.Errorf("the selection decides what ends up in the release: %v", paths(actual, "modified"))
	}
}

// The escape hatch for the one case that timestamp and size cannot detect.
func TestResetCatchesReplacementsThatKeepSizeAndTimestamp(t *testing.T) {
	ctx := context.Background()
	pub, _ := newPub(t)
	src := newAgedFS(t)
	src.write("/sites/demo/index.yaml", "type: page\ntitle: AAAA\n")
	src.age()
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true}); err != nil {
		t.Fatal(err)
	}
	// Replace the content but keep size and timestamp (like rsync -t or a backup restore).
	p := filepath.Join(src.dir, "sites/demo/index.yaml")
	info, _ := os.Stat(p)
	_ = os.WriteFile(p, []byte("type: page\ntitle: BBBB\n"), 0o644)
	_ = os.Chtimes(p, info.ModTime(), info.ModTime())

	diff, _ := pub.Diff(ctx, src, "", 0)
	if diff.Total.Total() != 0 {
		t.Skip("this file system exposes the replacement anyway") // only the documented special case counts
	}
	pub.ResetHashes()
	diff, _ = pub.Diff(ctx, src, "", 0)
	if !eq(paths(diff, "modified"), []string{"/sites/demo/index.yaml"}) {
		t.Errorf("after a reset every file is read again and the replacement is found: %+v", diff.Changes)
	}
}

// An extension is one group of its own, like a theme: it can be published on its own, as a whole.
func TestDiffGroupsAnExtension(t *testing.T) {
	ctx := context.Background()
	pub, _ := newPub(t)
	src := seedWorkingTree(t)
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true}); err != nil {
		t.Fatal(err)
	}
	src.write("/extensions/club/extension.yaml", "title: Club\nversion: 1\n")
	src.write("/extensions/club/templates/job.full.gohtml", "<h1>{{.Model.Title}}</h1>")
	diff, err := pub.Diff(ctx, src, "", 0)
	if err != nil || len(diff.Groups) != 1 {
		t.Fatalf("one group: %+v %v", diff, err)
	}
	g := diff.Groups[0]
	if g.Scope != "extension:club" || g.Label != "club" || g.Publish["paths"].([]string)[0] != "/extensions/club" || g.Parts != nil {
		t.Errorf("extension group: %+v", g)
	}
	for _, c := range diff.Changes {
		if c.Type != "extension" {
			t.Errorf("%s is typed %q", c.Path, c.Type)
		}
	}
}
