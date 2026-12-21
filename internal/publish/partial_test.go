package publish_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

func page(title string) []byte { return []byte("type: page\ntitle: " + title + "\n") }

func setupTwoSites(t *testing.T, files map[string][]byte) (*publish.Publisher, *resource.Mem, string) {
	t.Helper()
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
	pub := &publish.Publisher{Store: store, Sites: reg}
	// A preparation can outlive the call that queued it (a submission whose request could not be recorded): the
	// folder goes once the work in the background is done.
	t.Cleanup(pub.Stopped)
	return pub, resource.NewMem(files), dir
}

// content reads a file from a release ("" if it does not exist).
func content(t *testing.T, pub *publish.Publisher, rel *publish.Release, resourcePath string) string {
	t.Helper()
	rd, err := publish.NewReleaseDriver(context.Background(), pub.Store, rel.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := rd.Get(context.Background(), resourcePath)
	if errors.Is(err, resource.ErrNotFound) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(res.Data)
}

func baseFiles() map[string][]byte {
	return map[string][]byte{
		"/sites/demo/index.yaml":   page("Home1"),
		"/sites/demo/news/a.yaml":  page("A1"),
		"/sites/demo/other/b.yaml": page("B1"),
		"/sites/blog/index.yaml":   page("Blog1"),
	}
}

func TestPartialPublishDirectory(t *testing.T) {
	ctx := context.Background()
	pub, src, dir := setupTwoSites(t, baseFiles())
	v1, err := pub.Publish(ctx, src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	// Trees: /, /sites, /sites/demo, news, other, /sites/blog, and as many of the times since when their files are live
	// (see times.go)
	if n := countFiles(t, dir, "trees"); n != 12 {
		t.Fatalf("after v1: want 12 trees, got %d", n)
	}

	// Drafts in three places; only /sites/demo/news is published.
	_ = src.Put(ctx, "/sites/demo/news/a.yaml", page("A2"))
	_ = src.Put(ctx, "/sites/demo/news/c.yaml", page("C"))
	_ = src.Put(ctx, "/sites/demo/other/b.yaml", page("B2"))
	_ = src.Put(ctx, "/sites/blog/index.yaml", page("Blog2"))

	v2, err := pub.Publish(ctx, src, publish.Options{Author: "t", Activate: true, Paths: []string{"/sites/demo/news"}})
	if err != nil {
		t.Fatal(err)
	}
	for resourcePath, want := range map[string]string{
		"/sites/demo/news/a.yaml":  "A2",
		"/sites/demo/news/c.yaml":  "C",
		"/sites/demo/other/b.yaml": "B1", // the draft stays out
		"/sites/blog/index.yaml":   "Blog1",
	} {
		if got := content(t, pub, v2, resourcePath); !strings.Contains(got, "title: "+want+"\n") {
			t.Errorf("%s: want title %s, got %q", resourcePath, want, got)
		}
	}
	if v2.Parent != v1.ID || len(v2.Paths) != 1 || v2.Paths[0] != "/sites/demo/news" {
		t.Errorf("parent/paths: %+v", v2)
	}
	if v2.Files != 5 {
		t.Errorf("files: want 5, got %d", v2.Files)
	}
	// New: news, demo, sites, root, each with its times. Shared: other, blog.
	if n := countFiles(t, dir, "trees"); n != 20 {
		t.Errorf("after partial publish: want 20 trees (8 new), got %d", n)
	}
	if act, _ := pub.Store.Active(ctx); act.ReleaseID != v2.ID {
		t.Errorf("partial release must be active")
	}
}

func TestPartialPublishSiteFileAndOverlap(t *testing.T) {
	ctx := context.Background()
	pub, src, _ := setupTwoSites(t, baseFiles())
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true}); err != nil {
		t.Fatal(err)
	}
	_ = src.Put(ctx, "/sites/blog/index.yaml", page("Blog2"))
	_ = src.Put(ctx, "/sites/demo/index.yaml", page("Home2"))
	_ = src.Put(ctx, "/sites/demo/other/b.yaml", page("B2"))

	v2, err := pub.Publish(ctx, src, publish.Options{Activate: true, Sites: []string{"blog"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content(t, pub, v2, "/sites/blog/index.yaml"), "Blog2") ||
		!strings.Contains(content(t, pub, v2, "/sites/demo/index.yaml"), "Home1") {
		t.Fatal("site publish must only touch the selected site")
	}

	// A single file; in addition an overlapping path (a descendant) is redundant.
	v3, err := pub.Publish(ctx, src, publish.Options{
		Activate: true,
		Paths:    []string{"/sites/demo/index.yaml", "/sites/demo/other", "/sites/demo/other/b.yaml"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content(t, pub, v3, "/sites/demo/index.yaml"), "Home2") ||
		!strings.Contains(content(t, pub, v3, "/sites/demo/other/b.yaml"), "B2") {
		t.Fatal("file + directory selection")
	}
	if len(v3.Paths) != 2 {
		t.Errorf("overlapping descendant must be dropped: %v", v3.Paths)
	}
}

func TestPartialPublishDeletion(t *testing.T) {
	ctx := context.Background()
	files := baseFiles()
	files["/sites/demo/index.yaml"] = []byte("type: page\ntitle: Home\nfields: {body: 'see ref:/news/a'}\n")
	pub, src, _ := setupTwoSites(t, files)
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true}); err != nil {
		t.Fatal(err)
	}

	// Deleting a target that is still referenced: the result would be broken.
	_ = src.Delete(ctx, "/sites/demo/news/a.yaml")
	_, err := pub.Publish(ctx, src, publish.Options{Activate: true, Paths: []string{"/sites/demo/news/a.yaml"}})
	var bl *publish.BrokenLinksError
	if !errors.As(err, &bl) || len(bl.Report.Broken) != 1 || bl.Report.Broken[0].Ref != "/news/a" {
		t.Fatalf("want BrokenLinksError for /news/a, got %v", err)
	}
	if act, _ := pub.Store.Active(ctx); act == nil || strings.Contains(act.Reason, "partial") {
		t.Error("rejected publish must not be activated")
	}

	// Remove the reference, then delete the directory (now empty) → partial publish removes it.
	_ = src.Put(ctx, "/sites/demo/index.yaml", page("Home"))
	_ = src.Delete(ctx, "/sites/demo/other/b.yaml") // the directory "other" disappears
	v2, err := pub.Publish(ctx, src, publish.Options{
		Activate: true,
		Paths:    []string{"/sites/demo/index.yaml", "/sites/demo/news", "/sites/demo/other"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"/sites/demo/news/a.yaml", "/sites/demo/other/b.yaml"} {
		if content(t, pub, v2, gone) != "" {
			t.Errorf("%s must be deleted from the release", gone)
		}
	}
	if v2.Files != 2 { // demo/index + blog/index
		t.Errorf("files: want 2, got %d", v2.Files)
	}
	rd, _ := publish.NewReleaseDriver(ctx, pub.Store, v2.ID, nil)
	if _, err := rd.List(ctx, "/sites/demo/news"); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("emptied directory must vanish, got %v", err)
	}
}

func TestPartialPublishErrors(t *testing.T) {
	ctx := context.Background()
	pub, src, _ := setupTwoSites(t, baseFiles())
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		o    publish.Options
		want error
	}{
		{"unknown site", publish.Options{Sites: []string{"nope"}}, publish.ErrUnknownSite},
		{"hidden path", publish.Options{Paths: []string{"/sites/demo/.git"}}, publish.ErrInvalidPath},
		{"missing everywhere", publish.Options{Paths: []string{"/sites/demo/missing"}}, publish.ErrPathNotFound},
		{"no changes", publish.Options{Paths: []string{"/sites/demo/news"}}, publish.ErrNothingToPublish},
	}
	for _, tc := range cases {
		if _, err := pub.Publish(ctx, src, tc.o); !errors.Is(err, tc.want) {
			t.Errorf("%s: want %v, got %v", tc.name, tc.want, err)
		}
	}
	// "/" means: everything → full publish, not an error.
	if _, err := pub.Publish(ctx, src, publish.Options{Paths: []string{"/"}}); err != nil {
		t.Errorf("root path means full publish: %v", err)
	}
}

func TestPartialPublishNeedsABaseRelease(t *testing.T) {
	ctx := context.Background()
	pub, src, _ := setupTwoSites(t, baseFiles())
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true, Sites: []string{"blog"}}); !errors.Is(err, publish.ErrNoBaseRelease) {
		t.Fatalf("a partial publish without an active release must be refused, got %v", err)
	}
	if _, err := pub.Store.Active(ctx); !errors.Is(err, publish.ErrNoActive) {
		t.Error("nothing may be activated")
	}
}

var _ = linkcheck.ErrReferenced
