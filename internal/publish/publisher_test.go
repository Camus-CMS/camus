package publish_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

func setup(t *testing.T, files map[string][]byte) (*publish.Publisher, *resource.Mem, string) {
	t.Helper()
	reg, err := site.NewRegistry([]site.Site{{Name: "demo", Hosts: []string{"demo.test"}, Root: "/sites/demo", Default: true}}, false)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store, err := publish.NewFSStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return &publish.Publisher{Store: store, Sites: reg}, resource.NewMem(files), dir
}

func countBlobs(_ *testing.T, dir string) int {
	count := 0
	_ = filepath.WalkDir(filepath.Join(dir, "blobs"), func(_ string, d os.DirEntry, _ error) error {
		if d != nil && !d.IsDir() {
			count++
		}
		return nil
	})
	return count
}

func TestPublishRejectedWritesNothing(t *testing.T) {
	pub, src, dir := setup(t, map[string][]byte{
		"/sites/demo/index.yaml": []byte("type: page\ntitle: A\nfields: {body: 'ref:/missing'}\n"),
		"/sites/demo/logo.png":   []byte("\x89PNG-binary"),
	})
	_, err := pub.Publish(context.Background(), src, publish.Options{Author: "t", Activate: true})
	var bl *publish.BrokenLinksError
	if !errors.As(err, &bl) {
		t.Fatalf("want BrokenLinksError, got %v", err)
	}
	if n := countBlobs(t, dir); n != 0 {
		t.Errorf("rejected publish must not write blobs, found %d", n)
	}
}

func TestPublishIncludesAssetsWithoutParsingThem(t *testing.T) {
	pub, src, _ := setup(t, map[string][]byte{
		"/sites/demo/index.yaml":  []byte("type: page\ntitle: A\n"),
		"/sites/demo/logo.png":    []byte("\x89PNG-binary, no YAML: [ {"),
		"/sites/demo/.git/config": []byte("hidden"),
	})
	rel, err := pub.Publish(context.Background(), src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	rd, err := publish.NewReleaseDriver(context.Background(), pub.Store, rel.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := rd.Exists(context.Background(), "/sites/demo/logo.png"); !ok {
		t.Error("asset must be part of the release")
	}
	if ok, _ := rd.Exists(context.Background(), "/sites/demo/.git/config"); ok {
		t.Error("dot-directories must be skipped")
	}
	if rel.Files != 2 {
		t.Errorf("files: %d", rel.Files)
	}
}

func countFiles(_ *testing.T, dir, sub string) int {
	count := 0
	_ = filepath.WalkDir(filepath.Join(dir, sub), func(_ string, d os.DirEntry, _ error) error {
		if d != nil && !d.IsDir() {
			count++
		}
		return nil
	})
	return count
}

// Core idea of the per-directory manifest: a publish that changes only one file
// writes anew only the trees along that path; everything else is shared.
func TestUnchangedSubtreesAreShared(t *testing.T) {
	ctx := context.Background()
	pub, src, dir := setup(t, map[string][]byte{
		"/sites/demo/index.yaml": []byte("type: page\ntitle: A\n"),
		"/sites/demo/a/x.yaml":   []byte("type: page\ntitle: X\n"),
		"/sites/demo/b/y.yaml":   []byte("type: page\ntitle: Y\n"),
		"/sites/demo/b/z.yaml":   []byte("type: page\ntitle: Z\n"),
	})
	rel1, err := pub.Publish(ctx, src, publish.Options{Author: "t"})
	if err != nil {
		t.Fatal(err)
	}
	// Trees: /, /sites, /sites/demo, /sites/demo/a, /sites/demo/b
	if n := countFiles(t, dir, "trees"); n != 5 {
		t.Fatalf("first release: want 5 trees, got %d", n)
	}
	_ = src.Put(ctx, "/sites/demo/a/x.yaml", []byte("type: page\ntitle: X changed\n"))
	rel2, err := pub.Publish(ctx, src, publish.Options{Author: "t"})
	if err != nil {
		t.Fatal(err)
	}
	// New: a, demo, sites, root = 4. Shared: b.
	if n := countFiles(t, dir, "trees"); n != 9 {
		t.Errorf("second release: want 9 trees (4 new, /sites/demo/b shared), got %d", n)
	}
	if rel1.Root == rel2.Root {
		t.Error("roots must differ")
	}
	// Both releases stay completely readable.
	for rel, want := range map[*publish.Release]string{rel1: "title: X\n", rel2: "title: X changed\n"} {
		rd, _ := publish.NewReleaseDriver(ctx, pub.Store, rel.ID, publish.NewTreeCache(0))
		res, err := rd.Get(ctx, "/sites/demo/a/x.yaml")
		if err != nil || !strings.Contains(string(res.Data), want) {
			t.Errorf("release %s: %v %v", rel.ID, err, res)
		}
		if res, err := rd.Get(ctx, "/sites/demo/b/z.yaml"); err != nil || !strings.Contains(string(res.Data), "title: Z") {
			t.Errorf("shared subtree unreadable in %s: %v", rel.ID, err)
		}
	}
}

func TestReleaseDriverBrowsing(t *testing.T) {
	ctx := context.Background()
	pub, src, _ := setup(t, map[string][]byte{
		"/sites/demo/index.yaml":  []byte("type: page\ntitle: A\n"),
		"/sites/demo/news/a.yaml": []byte("type: page\ntitle: A\n"),
		"/sites/demo/news/b.yaml": []byte("type: page\ntitle: B\n"),
		"/sites/demo/media/x.png": []byte("png"),
	})
	rel, err := pub.Publish(ctx, src, publish.Options{})
	if err != nil {
		t.Fatal(err)
	}
	rd, _ := publish.NewReleaseDriver(ctx, pub.Store, rel.ID, publish.NewTreeCache(0))

	got, err := rd.List(ctx, "/sites/demo")
	if err != nil || len(got) != 3 || got[0].Name != "index.yaml" && got[0].Name != "media" {
		t.Errorf("list: %v %v", got, err)
	}
	if _, err := rd.List(ctx, "/sites/demo/missing"); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("missing dir: %v", err)
	}
	if _, err := rd.Get(ctx, "/sites/demo/news"); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("a directory is not a file: %v", err)
	}
	if ok, _ := rd.Exists(ctx, "/sites/demo/news/a.yaml"); !ok {
		t.Error("nested file")
	}
	if ok, _ := rd.Exists(ctx, "/../../sites/demo/index.yaml"); !ok {
		t.Error("paths are cleaned")
	}
	var n int
	if err := resource.WalkFiles(ctx, rd, "/", func(string) error { n++; return nil }); err != nil || n != 4 {
		t.Errorf("walk: %d files, err %v", n, err)
	}
}

func TestEmptyReleaseAndEmptyDirs(t *testing.T) {
	ctx := context.Background()
	rd := publish.EmptyReleaseDriver(nil)
	if l, err := rd.List(ctx, "/"); err != nil || len(l) != 0 {
		t.Errorf("empty release root: %v %v", l, err)
	}
	if _, err := rd.Get(ctx, "/x.yaml"); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("empty release get: %v", err)
	}

	pub, src, _ := setup(t, map[string][]byte{"/sites/demo/index.yaml": []byte("type: page\ntitle: A\n")})
	_ = src.Put(ctx, "/sites/demo/.hidden/x", []byte("x")) // only a hidden file ⇒ the directory disappears
	rel, err := pub.Publish(ctx, src, publish.Options{})
	if err != nil || rel.Files != 1 {
		t.Fatalf("publish: %v %+v", err, rel)
	}
}

func TestReleaseDriverOpenStreams(t *testing.T) {
	ctx := context.Background()
	data := []byte(strings.Repeat("0123456789", 100))
	pub, src, _ := setup(t, map[string][]byte{
		"/sites/demo/index.yaml":     []byte("type: page\ntitle: A\n"),
		"/sites/demo/media/clip.mp4": data,
	})
	rel, err := pub.Publish(ctx, src, publish.Options{})
	if err != nil {
		t.Fatal(err)
	}
	rd, _ := publish.NewReleaseDriver(ctx, pub.Store, rel.ID, nil)
	file, err := resource.Open(ctx, rd, "/sites/demo/media/clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if file.Size != 1000 {
		t.Errorf("size = %d", file.Size)
	}
	if _, err := file.Seek(995, 0); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 10)
	n, _ := file.Read(buf)
	if string(buf[:n]) != "56789" {
		t.Errorf("tail read after seek: %q", buf[:n])
	}
	if v, err := rd.Version(ctx, "/sites/demo/media/clip.mp4"); err != nil || v != file.Version {
		t.Errorf("Version() and Open() must agree: %q vs %q (%v)", v, file.Version, err)
	}
	if _, err := resource.Open(ctx, rd, "/sites/demo/media"); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("directory: %v", err)
	}
}
