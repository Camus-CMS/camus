package publish_test

import (
	"context"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/publish"
)

// Each activation knows since when the files it makes live are as they are: from the activation that changed them,
// also when a rollback did.
func TestTheTimesOfWhatIsLive(t *testing.T) {
	ctx := context.Background()
	pub, src, _ := setupTwoSites(t, baseFiles())
	at := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	pub.Now = func() time.Time { return at }
	since := func(t *testing.T, resourcePath string) time.Time {
		t.Helper()
		active, err := pub.Store.Active(ctx)
		if err != nil {
			t.Fatal(err)
		}
		driver, err := publish.NewReleaseDriver(ctx, pub.Store, active.ReleaseID, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, known := driver.LiveSince(ctx, resourcePath); known {
			t.Error("a release alone does not know when it went live")
		}
		live, _ := driver.LiveTimes(active.Times).LiveSince(ctx, resourcePath)
		return live
	}

	v1, err := pub.Publish(ctx, src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	first := at
	if got := since(t, "/sites/demo/news/a.yaml"); !got.Equal(first) {
		t.Errorf("the first activation: %v", got)
	}

	at = at.Add(24 * time.Hour)
	_ = src.Put(ctx, "/sites/demo/news/a.yaml", page("A2"))
	_ = src.Put(ctx, "/sites/demo/news/c.yaml", page("C"))
	if _, err := pub.Publish(ctx, src, publish.Options{Author: "t", Activate: true}); err != nil {
		t.Fatal(err)
	}
	for resourcePath, want := range map[string]time.Time{
		"/sites/demo/news/a.yaml":  at,    // changed
		"/sites/demo/news/c.yaml":  at,    // new
		"/sites/demo/other/b.yaml": first, // as it was
		"/sites/blog/index.yaml":   first,
	} {
		if got := since(t, resourcePath); !got.Equal(want) {
			t.Errorf("%s: %v, want %v", resourcePath, got, want)
		}
	}
	if _, ok := publish.EmptyReleaseDriver(pub.Store).LiveTimes("x").LiveSince(ctx, "/sites/demo/news/d.yaml"); ok {
		t.Error("a file nobody knows")
	}

	// a rollback is a change at its own time, for what it changes
	at = at.Add(time.Hour)
	if err := pub.Activate(ctx, v1.ID, "t", "back"); err != nil {
		t.Fatal(err)
	}
	if got := since(t, "/sites/demo/news/a.yaml"); !got.Equal(at) {
		t.Errorf("rolled back: %v", got)
	}
	if got := since(t, "/sites/demo/other/b.yaml"); !got.Equal(first) {
		t.Errorf("not changed by the rollback: %v", got)
	}
}
