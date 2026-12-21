package publish_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/media"
	pagemodel "github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// fakeHTML stands in for the renderer of the HTML: a page shows "<title>" as its HTML, and from the time in its field
// changes on "<title>, changed"; a page with the field changing renders ErrChanging. It notes from when it rendered
// which page.
type fakeHTML struct {
	profile  string
	mu       sync.Mutex
	rendered []string // "<resource path>@<from>"
	covers   bool     // the pages it rendered are covered (see publish.SiteHTML.Covered)
}

func (f *fakeHTML) HTMLProfile() string { return f.profile }

func (f *fakeHTML) SiteHTML(
	ctx context.Context, src resource.Driver, contentSite *site.Site, _ func(string, string, media.Spec),
) (publish.SiteHTML, error) {
	return &fakeSiteHTML{f: f, ctx: ctx, src: src, site: contentSite}, nil
}

// renders returns the renders since it was last asked, sorted.
func (f *fakeHTML) renders() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.rendered)
	f.rendered = nil
	slices.Sort(out)
	return out
}

type fakeSiteHTML struct {
	f    *fakeHTML
	ctx  context.Context
	src  resource.Driver
	site *site.Site
}

func (s *fakeSiteHTML) Pages(page func(resourcePath string) bool) error {
	var paths []string
	err := resource.WalkFiles(s.ctx, s.src, s.site.Root, func(full string) error {
		if strings.HasSuffix(full, ".yaml") {
			paths = append(paths, full)
		}
		return nil
	})
	for _, resourcePath := range paths {
		if !page(resourcePath) {
			break
		}
	}
	return err
}

// Covered: a page it rendered, where the fake says it covers them.
func (s *fakeSiteHTML) Covered(resourcePath string) bool {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	return s.f.covers && slices.ContainsFunc(s.f.rendered, func(render string) bool {
		return strings.HasPrefix(render, resourcePath+"@")
	})
}

func (s *fakeSiteHTML) Page(resourcePath string, from, until time.Time) (*render.HTMLPage, error) {
	s.f.mu.Lock()
	s.f.rendered = append(s.f.rendered, resourcePath+"@"+from.UTC().Format(time.RFC3339))
	s.f.mu.Unlock()
	loaded, err := s.src.Get(s.ctx, resourcePath)
	if err != nil {
		return nil, err
	}
	pageModel, err := pagemodel.Parse(loaded.Path, loaded.Data)
	if err != nil {
		return nil, err
	}
	if pageModel.Fields["changing"] == true {
		return nil, render.ErrChanging
	}
	reads := &cachetag.Reads{}
	reads.File(resourcePath)
	title := pageModel.Title
	changes, _ := pageModel.Fields["changes"].(string)
	at, _ := time.Parse(time.RFC3339, changes)
	switch {
	case at.IsZero():
		return &render.HTMLPage{Versions: []render.HTMLVersion{{Page: 1, From: from, Body: []byte(title)}}, Reads: reads}, nil
	case !at.After(from):
		return &render.HTMLPage{
			Versions: []render.HTMLVersion{{Page: 1, From: from, Body: []byte(title + ", changed")}}, Reads: reads,
		}, nil
	case !at.Before(until): // it changes after the horizon: its version ends there
		return &render.HTMLPage{
			Versions: []render.HTMLVersion{{Page: 1, From: from, Until: at, Body: []byte(title)}}, Reads: reads,
		}, nil
	}
	return &render.HTMLPage{Versions: []render.HTMLVersion{
		{Page: 1, From: from, Until: at, Body: []byte(title)},
		{Page: 1, From: at, Body: []byte(title + ", changed")},
	}, Reads: reads}, nil
}

// htmlSetup is a publisher of two sites, whose releases keep the HTML of their pages for a horizon of a day, on a
// clock of the test.
type htmlSetup struct {
	t    *testing.T
	pub  *publish.Publisher
	src  *resource.Mem
	html *fakeHTML
	now  time.Time
}

func newHTMLSetup(t *testing.T, files map[string][]byte) *htmlSetup {
	t.Helper()
	reg, err := site.NewRegistry([]site.Site{
		{Name: "demo", Hosts: []string{"demo.test"}, Root: "/sites/demo", Default: true},
		{Name: "blog", Hosts: []string{"blog.test"}, Root: "/sites/blog"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	store, err := publish.NewFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	all := map[string][]byte{
		"/site-store/demo.yaml": []byte("hosts: [demo.test]\ndefault: true\n"),
		"/site-store/blog.yaml": []byte("hosts: [blog.test]\n"),
	}
	for name, data := range files {
		all[name] = data
	}
	env := &htmlSetup{
		t: t, src: resource.NewMem(all), html: &fakeHTML{profile: "v1"},
		now: time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC),
	}
	env.pub = &publish.Publisher{
		Store: store, Sites: reg, HTML: env.html, HTMLHorizon: 24 * time.Hour,
		Now: func() time.Time { return env.now },
	}
	return env
}

func (s *htmlSetup) publish() *publish.Release {
	s.t.Helper()
	release, err := s.pub.Publish(context.Background(), s.src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		s.t.Fatal(err)
	}
	return release
}

// shown is the HTML the release keeps of the page at the time; "" for none.
func (s *htmlSetup) shown(release *publish.Release, siteName, resourcePath string, at time.Time) string {
	s.t.Helper()
	ctx := context.Background()
	driver, err := publish.NewReleaseDriver(ctx, s.pub.Store, release.ID, nil)
	if err != nil {
		s.t.Fatal(err)
	}
	kept, err := driver.HTML(ctx, siteName, resourcePath, 1, at)
	if errors.Is(err, resource.ErrNotFound) {
		return ""
	}
	if err != nil {
		s.t.Fatal(err)
	}
	if sum := sha256.Sum256(kept.Body); kept.Hash != hex.EncodeToString(sum[:]) || !kept.Holds(at) {
		s.t.Fatalf("the version %s of %s: hash %s", kept.Name(), resourcePath, kept.Hash)
	}
	return string(kept.Body)
}

func at(base time.Time, hours float64) time.Time {
	return base.Add(time.Duration(hours * float64(time.Hour)))
}

func TestAReleaseKeepsTheHTMLOfItsPagesInEachState(t *testing.T) {
	env := newHTMLSetup(t, map[string][]byte{
		"/sites/demo/index.yaml": page("Home"),
		"/sites/demo/events.yaml": []byte("type: page\ntitle: Events\nfields:\n  changes: \"" +
			at(time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC), 2).Format(time.RFC3339) + "\"\n"),
		"/sites/demo/clock.yaml": []byte("type: page\ntitle: Clock\nfields:\n  changing: true\n"),
		"/sites/blog/index.yaml": page("Blog"),
	})
	start := env.now
	release := env.publish()
	if release.HTML == "" || release.HTMLProfile != "v1" || !release.HTMLUntil.Equal(at(start, 24)) {
		t.Fatalf("the release: html %q, profile %q, until %s", release.HTML, release.HTMLProfile, release.HTMLUntil)
	}
	for _, test := range []struct {
		siteName, resourcePath string
		at                     time.Time
		want                   string
	}{
		{"demo", "/sites/demo/index.yaml", start, "Home"},
		{"demo", "/sites/demo/index.yaml", at(start, 100), "Home"}, // for good
		{"demo", "/sites/demo/events.yaml", at(start, 1.9), "Events"},
		{"demo", "/sites/demo/events.yaml", at(start, 2), "Events, changed"},
		{"demo", "/sites/demo/events.yaml", at(start, -1), ""}, // before the release was rendered
		{"demo", "/sites/demo/clock.yaml", start, ""},          // it changes too often
		{"blog", "/sites/blog/index.yaml", start, "Blog"},
		{"blog", "/sites/demo/index.yaml", start, ""}, // not of that site
	} {
		if got := env.shown(release, test.siteName, test.resourcePath, test.at); got != test.want {
			t.Errorf("%s %s at %s: %q, want %q", test.siteName, test.resourcePath, test.at, got, test.want)
		}
	}
	driver, err := publish.NewReleaseDriver(context.Background(), env.pub.Store, release.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	reads, err := driver.HTMLReads(context.Background(), "demo", "/sites/demo/events.yaml")
	if err != nil || reads == nil {
		t.Fatalf("the reads of the page: %v %v", reads, err)
	}
	if !slices.Contains(reads.Tags("demo", 100), cachetag.File("/sites/demo/events.yaml")) {
		t.Errorf("the reads name the page: %v", reads.Tags("demo", 100))
	}
}

// A site that did not change keeps the HTML of the release before: only its pages whose versions end are rendered
// again, from where the release before ended to the new end; the site that changed is rendered anew.
func TestAnUnchangedSiteKeepsItsHTMLAndGoesOnFromWhereItEnded(t *testing.T) {
	start := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	env := newHTMLSetup(t, map[string][]byte{
		"/sites/demo/index.yaml": page("Home"),
		"/sites/demo/events.yaml": []byte("type: page\ntitle: Events\nfields:\n  changes: \"" +
			at(start, 30).Format(time.RFC3339) + "\"\n"), // after the horizon of the first release
		"/sites/blog/index.yaml": page("Blog"),
	})
	first := env.publish()
	if got := env.html.renders(); len(got) != 3 {
		t.Fatalf("the first release renders every page: %v", got)
	}
	if got := env.shown(first, "demo", "/sites/demo/events.yaml", at(start, 23)); got != "Events" {
		t.Fatalf("the first release: %q", got)
	}

	env.now = at(start, 10)
	if err := env.src.Put(context.Background(), "/sites/blog/index.yaml", page("Blog, new")); err != nil {
		t.Fatal(err)
	}
	second := env.publish()
	want := []string{
		"/sites/blog/index.yaml@" + at(start, 10).Format(time.RFC3339),
		"/sites/demo/events.yaml@" + at(start, 24).Format(time.RFC3339), // from the end of the first release
	}
	if got := env.html.renders(); !slices.Equal(got, want) {
		t.Fatalf("the second release renders %v, want %v", got, want)
	}
	for _, test := range []struct {
		resourcePath string
		hours        float64
		want         string
	}{
		{"/sites/demo/index.yaml", 10, "Home"},
		{"/sites/demo/events.yaml", 10, "Events"},
		{"/sites/demo/events.yaml", 29.9, "Events"}, // the version of the first release goes on
		{"/sites/demo/events.yaml", 30, "Events, changed"},
		{"/sites/demo/events.yaml", 300, "Events, changed"},
	} {
		if got := env.shown(second, "demo", test.resourcePath, at(start, test.hours)); got != test.want {
			t.Errorf("%s at +%vh: %q, want %q", test.resourcePath, test.hours, got, test.want)
		}
	}
	if got := env.shown(second, "blog", "/sites/blog/index.yaml", at(start, 10)); got != "Blog, new" {
		t.Errorf("the changed site: %q", got)
	}

	// nothing changed, nothing ends: the trees of the release before
	env.now = at(start, 12)
	third := env.publish()
	if got := env.html.renders(); len(got) != 0 || third.HTML != second.HTML {
		t.Errorf("a release without changes renders %v, its HTML %s, before %s", got, third.HTML, second.HTML)
	}
	if got := env.shown(third, "demo", "/sites/demo/events.yaml", at(start, 31)); got != "Events, changed" {
		t.Errorf("the third release: %q", got)
	}

	// rendered otherwise (another version of Camus, other settings): every page anew
	env.html.profile = "v2"
	env.now = at(start, 13)
	if err := env.src.Put(context.Background(), "/sites/blog/index.yaml", page("Blog, again")); err != nil {
		t.Fatal(err)
	}
	fourth := env.publish()
	if got := env.html.renders(); len(got) != 3 || fourth.HTMLProfile != "v2" {
		t.Errorf("another profile renders %v (%s)", got, fourth.HTMLProfile)
	}
}

// The editorial server renews the HTML of the live release once less than a quarter of its horizon is left: a release
// of the same content, which renders only what ends, and goes live.
func TestTheHTMLOfTheLiveReleaseIsRenewed(t *testing.T) {
	start := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	env := newHTMLSetup(t, map[string][]byte{
		"/sites/demo/index.yaml": page("Home"),
		"/sites/demo/events.yaml": []byte("type: page\ntitle: Events\nfields:\n  changes: \"" +
			at(start, 40).Format(time.RFC3339) + "\"\n"),
		"/sites/blog/index.yaml": page("Blog"),
	})
	first := env.publish()
	env.html.renders()
	ctx := context.Background()
	env.now = at(start, 17) // 7 hours left of 24
	if renewed, err := env.pub.RenewHTML(ctx); err != nil || renewed != nil {
		t.Fatalf("too early: %v %v", renewed, err)
	}
	env.now = at(start, 19) // 5 hours left
	renewed, err := env.pub.RenewHTML(ctx)
	if err != nil || renewed == nil {
		t.Fatalf("renew: %v %v", renewed, err)
	}
	live, err := env.pub.Wait(ctx, renewed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if live.Parent != first.ID || live.Root != first.Root || live.Author != "camus" ||
		!live.HTMLUntil.Equal(at(start, 43)) {
		t.Errorf("the renewed release: %+v", live)
	}
	if want := []string{"/sites/demo/events.yaml@" + at(start, 24).Format(time.RFC3339)}; !slices.Equal(env.html.renders(), want) {
		t.Errorf("the renewal renders only what ends")
	}
	if active, err := env.pub.Store.Active(ctx); err != nil || active.ReleaseID != live.ID {
		t.Errorf("the renewed release is live: %v %v", active, err)
	}
	if got := env.shown(live, "demo", "/sites/demo/events.yaml", at(start, 41)); got != "Events, changed" {
		t.Errorf("after the renewal: %q", got)
	}
	if again, err := env.pub.RenewHTML(ctx); err != nil || again != nil {
		t.Errorf("renewed once: %v %v", again, err)
	}
}
