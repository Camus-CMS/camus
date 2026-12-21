package publish_test

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/search"
	"github.com/camus-cms/camus/internal/site"
)

// fakeSearch stands in for the renderer: a document per page of a site, titled by its name; old.yaml is unlisted, a
// page named search.yaml a search page. It notes which sites it read; version is the version of Camus it plays.
type fakeSearch struct {
	mu      sync.Mutex
	read    []string
	version string
}

func (f *fakeSearch) DocumentsVersion() string { return f.version }

func (f *fakeSearch) Documents(ctx context.Context, src resource.Driver, contentSite *site.Site) ([]search.Document, error) {
	f.mu.Lock()
	f.read = append(f.read, contentSite.Name)
	f.mu.Unlock()
	var docs []search.Document
	err := resource.WalkFiles(ctx, src, contentSite.Root, func(full string) error {
		name := strings.TrimSuffix(path.Base(full), ".yaml")
		doc := search.Document{Path: full, URL: "/" + name, Title: name, Type: "page", Unlisted: name == "old"}
		if name == "search" {
			doc.Type, doc.Unlisted = search.TypeSearch, true
		}
		docs = append(docs, doc)
		return nil
	})
	return docs, err
}

func (f *fakeSearch) sites() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.read)
	f.read = nil
	slices.Sort(out)
	return out
}

// titles reads the documents of a site from the search of a release.
func titles(t *testing.T, pub *publish.Publisher, release *publish.Release, siteName string) []string {
	t.Helper()
	ctx := context.Background()
	driver, err := publish.NewReleaseDriver(ctx, pub.Store, release.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := driver.SearchDocuments(ctx, siteName)
	if err != nil {
		t.Fatalf("the search of %s: %v", siteName, err)
	}
	docs, err := search.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, doc := range docs {
		out = append(out, doc.Title)
	}
	slices.Sort(out)
	return out
}

func TestAReleaseHoldsWhatTheSearchKnowsOfItsPages(t *testing.T) {
	pub, src, _ := setupTwoSites(t, map[string][]byte{
		"/site-store/demo.yaml":   []byte("hosts: [demo.test]\ndefault: true\n"),
		"/site-store/blog.yaml":   []byte("hosts: [blog.test]\n"),
		"/sites/demo/index.yaml":  page("Demo"),
		"/sites/demo/old.yaml":    page("Old"),
		"/sites/demo/search.yaml": []byte("type: search\ntitle: Search\n"),
		"/sites/blog/index.yaml":  page("Blog"),
	})
	finder := &fakeSearch{}
	pub.Search = finder
	ctx := context.Background()
	first, err := pub.Publish(ctx, src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	if first.Search == "" {
		t.Fatalf("the release holds its search: %+v", first)
	}
	// the search of a site leaves the unlisted page out, but keeps the search page (where a search goes)
	if got := titles(t, pub, first, "demo"); !slices.Equal(got, []string{"index", "search"}) {
		t.Errorf("the documents of the demo: %v", got)
	}
	if got := finder.sites(); !slices.Equal(got, []string{"blog", "demo"}) {
		t.Errorf("the first release reads every site: %v", got)
	}

	// a change of the blog reads the blog again; the demo keeps its documents from the release before
	if err := src.Put(ctx, "/sites/blog/new.yaml", page("New")); err != nil {
		t.Fatal(err)
	}
	second, err := pub.Publish(ctx, src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := finder.sites(); !slices.Equal(got, []string{"blog"}) {
		t.Errorf("only the site that changed is read: %v", got)
	}
	if got := titles(t, pub, second, "blog"); !slices.Equal(got, []string{"index", "new"}) {
		t.Errorf("the blog after the change: %v", got)
	}
	if got := titles(t, pub, second, "demo"); !slices.Equal(got, []string{"index", "search"}) {
		t.Errorf("the demo, taken over: %v", got)
	}

	// the collection of garbage keeps what a release's search holds
	if report, err := pub.GC(ctx, publish.GCOptions{
		KeepLast: 1, Grace: time.Nanosecond, PruneActivatedOlderThan: time.Nanosecond,
	}); err != nil || report.BlobsRemoved == 0 {
		t.Fatalf("the collection: %+v %v", report, err) // the search of the blog in the first release is gone
	}
	if got := titles(t, pub, second, "blog"); len(got) != 2 {
		t.Errorf("after the collection of garbage: %v", got)
	}

	// without a search there is none
	pub.Search = nil
	if err := src.Put(ctx, "/sites/blog/index.yaml", page("Blog, new")); err != nil {
		t.Fatal(err)
	}
	third, err := pub.Publish(ctx, src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	driver, err := publish.NewReleaseDriver(ctx, pub.Store, third.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := driver.SearchDocuments(ctx, "blog"); third.Search != "" || !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("a release without a search: %q %v", third.Search, err)
	}
}

// The search of every site is read again by a new version of Camus, at the next publish, and by RebuildSearch at once,
// as a release of what is live; the state of the live search says which it needs.
func TestTheSearchIsReadAgain(t *testing.T) {
	pub, src, _ := setupTwoSites(t, map[string][]byte{
		"/site-store/demo.yaml":  []byte("hosts: [demo.test]\ndefault: true\n"),
		"/site-store/blog.yaml":  []byte("hosts: [blog.test]\n"),
		"/sites/demo/index.yaml": page("Demo"),
		"/sites/blog/index.yaml": page("Blog"),
	})
	ctx := context.Background()
	if _, err := pub.RebuildSearch(ctx, "t", "anew"); !errors.Is(err, publish.ErrNoSearch) {
		t.Errorf("without a search: %v", err)
	}
	finder := &fakeSearch{version: "1"}
	pub.Search = finder
	if _, err := pub.RebuildSearch(ctx, "t", "anew"); !errors.Is(err, publish.ErrNoBaseRelease) {
		t.Errorf("nothing to build on: %v", err)
	}
	liveSearch := func(want string) *publish.Release {
		t.Helper()
		release, state, err := pub.LiveSearch(ctx)
		if err != nil || state != want {
			t.Fatalf("the live search is %q, not %q: %v", state, want, err)
		}
		return release
	}

	// a release made without a search has none
	pub.Search = nil
	if _, err := pub.Publish(ctx, src, publish.Options{Author: "t", Activate: true}); err != nil {
		t.Fatal(err)
	}
	pub.Search = finder
	before := liveSearch(publish.SearchMissing)

	// read again: a release of the same content, built on the live one, live at once
	begun, err := pub.RebuildSearch(ctx, "ida", "Search rebuilt")
	if err != nil {
		t.Fatal(err)
	}
	rebuilt, err := pub.Wait(ctx, begun.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rebuilt.Root != before.Root || rebuilt.Parent != before.ID || rebuilt.Message != "Search rebuilt" ||
		rebuilt.SearchVersion != "1" {
		t.Errorf("the release of the search: %+v", rebuilt)
	}
	if got := finder.sites(); !slices.Equal(got, []string{"blog", "demo"}) {
		t.Errorf("every site is read: %v", got)
	}
	if activation, _ := pub.Store.Active(ctx); activation.ReleaseID != rebuilt.ID || activation.By != "ida" {
		t.Errorf("it is live: %+v", activation)
	}
	liveSearch(publish.SearchCurrent)

	// with nothing changed, reading again reads every site again, all the same
	if begun, err = pub.RebuildSearch(ctx, "ida", "once more"); err != nil {
		t.Fatal(err)
	}
	if _, err := pub.Wait(ctx, begun.ID); err != nil {
		t.Fatal(err)
	}
	if got := finder.sites(); !slices.Equal(got, []string{"blog", "demo"}) {
		t.Errorf("every site is read again: %v", got)
	}

	// another version of Camus: the next publish reads every site, not only the one that changed
	finder.version = "2"
	liveSearch(publish.SearchOutdated)
	if err := src.Put(ctx, "/sites/blog/new.yaml", page("New")); err != nil {
		t.Fatal(err)
	}
	if _, err := pub.Publish(ctx, src, publish.Options{Author: "t", Activate: true}); err != nil {
		t.Fatal(err)
	}
	if got := finder.sites(); !slices.Equal(got, []string{"blog", "demo"}) {
		t.Errorf("a new version reads every site: %v", got)
	}
	if got := titles(t, pub, liveSearch(publish.SearchCurrent), "demo"); !slices.Equal(got, []string{"index"}) {
		t.Errorf("the demo: %v", got)
	}
}
