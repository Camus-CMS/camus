package plugins

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/plugin"
)

func TestPageSubscriptions(t *testing.T) {
	manifest := &plugin.Manifest{Events: []plugin.Subscription{
		{Type: plugin.EventReleaseLive},
		{Type: plugin.EventPagePublished, PageTypes: []string{"job"}},
		{Type: plugin.EventPageChanged, PageTypes: []string{"job"}},
		{Type: plugin.EventPageChanged, PageTypes: []string{"event"}},
	}}
	subscribed, types, ok := pageSubscriptions(manifest)
	if !ok || len(subscribed) != 2 || !subscribed[plugin.EventPagePublished].has("job") ||
		subscribed[plugin.EventPagePublished].has("event") || !subscribed[plugin.EventPageChanged].has("event") ||
		types.key() != "event,job" {
		t.Fatalf("subscribed %v, types %v, ok %v", subscribed, types, ok)
	}
	// one of them for every type: every type is read
	manifest.Events = append(manifest.Events, plugin.Subscription{Type: plugin.EventPageWithdrawn})
	subscribed, types, _ = pageSubscriptions(manifest)
	if types != nil || !subscribed[plugin.EventPageWithdrawn].has("anything") || subscribed[plugin.EventPagePublished].has("x") {
		t.Fatalf("subscribed %v, types %v", subscribed, types)
	}
	if _, _, ok := pageSubscriptions(&plugin.Manifest{Events: []plugin.Subscription{{Type: plugin.EventReleaseLive}}}); ok {
		t.Fatal("events of pages without asking for them")
	}
}

func TestPageChanges(t *testing.T) {
	old, current := &publish.ReleaseDriver{}, &publish.ReleaseDriver{}
	page := func(address, hash string) livePage { return livePage{address: address, hash: hash} }
	before := map[string]livePage{"/a": page("/a", "1"), "/b": page("/b", "2"), "/c": page("/c", "3")}
	now := map[string]livePage{"/b": page("/b", "2"), "/c": page("/c", "4"), "/d": page("/d", "5"), "/0": page("/0", "6")}
	var got []string
	for _, change := range pageChanges(before, now, old, current) {
		from := "current"
		if change.from == old {
			from = "old"
		}
		got = append(got, change.eventType+" "+change.page.address+" "+from)
	}
	want := []string{
		plugin.EventPageWithdrawn + " /a old", plugin.EventPagePublished + " /0 current",
		plugin.EventPagePublished + " /d current", plugin.EventPageChanged + " /c current",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("changes:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// nothing before: all of them are published
	if changes := pageChanges(nil, now, nil, current); len(changes) != 4 || changes[0].eventType != plugin.EventPagePublished {
		t.Fatalf("without a release before: %+v", changes)
	}
}

// The pages on the net at a moment, the next time one of them goes, and when a withdrawn page went: at its time where
// it went off the net while the release was live and after the plugin looked last, else as the release went live.
func TestPagesGoOffTheNetAtTheirTime(t *testing.T) {
	noon := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	pages := map[string]livePage{
		"/a": {address: "/a"},
		"/b": {address: "/b", offline: noon.Add(time.Hour)},
		"/c": {address: "/c", offline: noon.Add(2 * time.Hour)},
	}
	if got := onlineAt(pages, noon); len(got) != 3 {
		t.Fatalf("before any time: %v", got)
	}
	got := onlineAt(pages, noon.Add(time.Hour))
	if _, gone := got["/b"]; gone || len(got) != 2 || len(pages) != 3 {
		t.Fatalf("at the time of b: %v (the pages read: %d)", got, len(pages))
	}
	for at, want := range map[time.Time]time.Time{
		noon: noon.Add(time.Hour), noon.Add(time.Hour): noon.Add(2 * time.Hour), noon.Add(2 * time.Hour): {},
	} {
		if next := nextOffline(pages, at); !next.Equal(want) {
			t.Errorf("the next time after %v: %v, want %v", at, next, want)
		}
	}

	withdrawn := func(address string) pageChange {
		return pageChange{eventType: plugin.EventPageWithdrawn, page: livePage{address: address}}
	}
	heard := cursor{Release: "r1", Seen: noon}
	live := cursor{Release: "r1", At: noon.Add(-time.Hour), Seen: noon.Add(90 * time.Minute)}
	if when := whenOf(withdrawn("/b"), pages, heard, live); when.Release != "r1" || !when.At.Equal(noon.Add(time.Hour)) {
		t.Errorf("a page that went at its time: %+v", when)
	}
	if when := whenOf(withdrawn("/gone"), pages, heard, live); when != live {
		t.Errorf("a page the release took away: %+v", when)
	}
	if when := whenOf(withdrawn("/b"), pages, cursor{Seen: noon.Add(time.Hour)}, live); when != live {
		t.Errorf("a page whose time had come when the plugin looked last: %+v", when)
	}
	published := pageChange{eventType: plugin.EventPagePublished, page: livePage{address: "/b"}}
	if when := whenOf(published, pages, heard, live); when != live {
		t.Errorf("a page published: %+v", when)
	}

	follower := &Follower{heard: map[string]heardOf{
		"cdn": {release: "r1"}, "board": {release: "r1", next: noon.Add(time.Hour)},
		"late": {release: "r1", next: noon.Add(-time.Minute)},
	}}
	if next := follower.next(noon); !next.Equal(noon.Add(time.Hour)) {
		t.Errorf("the follower wakes at %v", next)
	}
}

func TestNotesArePerSiteAndPage(t *testing.T) {
	ctx := context.Background()
	store := resource.NewMem(nil)
	for name, kept := range map[string]*notes{"stored": newNotes(store, "board"), "memory": newNotes(nil, "board")} {
		t.Run(name, func(t *testing.T) {
			set := func(siteName, address string, note *plugin.Note) error {
				_, err := kept.update(ctx, siteName, address, func(*plugin.Note) (*plugin.Note, error) { return note, nil })
				return err
			}
			if note, err := kept.on(ctx, "demo", "/jobs/a"); err != nil || note != nil {
				t.Fatalf("before: %v %v", note, err)
			}
			if err := set("demo", "/jobs/a", &plugin.Note{Text: "Posted", Data: map[string]string{"id": "1"}}); err != nil {
				t.Fatal(err)
			}
			if err := set("blog", "/jobs/a", &plugin.Note{Text: "other"}); err != nil {
				t.Fatal(err)
			}
			if note, _ := kept.on(ctx, "demo", "/jobs/a"); note == nil || note.Text != "Posted" || note.Data["id"] != "1" {
				t.Fatalf("the note: %+v", note)
			}
			big := &plugin.Note{Text: strings.Repeat("x", plugin.MaxNote)}
			if err := set("demo", "/jobs/b", big); err == nil {
				t.Fatal("a note too large was kept")
			}
			if err := set("demo", "/jobs/a", nil); err != nil {
				t.Fatal(err)
			}
			if all, _ := kept.of(ctx, "demo"); len(all) != 0 {
				t.Fatalf("after forgetting: %v", all)
			}
			if all, _ := kept.of(ctx, "blog"); len(all) != 1 {
				t.Fatalf("the other site: %v", all)
			}
		})
	}
	// the storage holds a file per site, and none for a site without notes
	if _, err := store.Get(ctx, "/board/notes/demo.json"); !errors.Is(err, resource.ErrNotFound) {
		t.Fatalf("the file of a site without notes: %v", err)
	}
	if again, _ := newNotes(store, "board").of(ctx, "blog"); again["/jobs/a"].Text != "other" {
		t.Fatalf("after a restart: %v", again)
	}
}
