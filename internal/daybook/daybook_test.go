package daybook

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/site"
)

// tally is what a test counts of a site on a day.
type tally struct {
	N int `json:"n"`
}

func book(store objectstore.Bucket, replica string, now *time.Time) *Book[tally] {
	return &Book[tally]{
		Store: store, Replica: replica, Keep: 30, Now: func() time.Time { return *now },
		New: func() *tally { return &tally{} }, Merge: func(into, from *tally) { into.N += from.N }, What: "the tallies",
	}
}

// read is what an object of a day holds, by site.
func read(t *testing.T, store objectstore.Bucket, key string) map[string]tally {
	t.Helper()
	stored, err := store.Get(context.Background(), key)
	if err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	var sites map[string]tally
	if err := json.Unmarshal(stored.Data, &sites); err != nil {
		t.Fatal(err)
	}
	return sites
}

// Each site counts on the day it is in its time zone: at 11:30 UTC it is the next day on Kiritimati (UTC+14) and still
// the day before in UTC−12, three days open at once. A day stays open until it is over everywhere; a day that opens
// again after a restart goes on from what the server wrote of it; days past Keep are deleted.
func TestEverySiteCountsOnTheDayOfItsTimeZone(t *testing.T) {
	sites, err := site.NewRegistry([]site.Site{
		{Name: "east", Root: "/sites/east", Timezone: "Pacific/Kiritimati"},
		{Name: "berlin", Root: "/sites/berlin", Timezone: "Europe/Berlin"},
		{Name: "west", Root: "/sites/west", Timezone: "Etc/GMT+12"},
		{Name: "plain", Root: "/sites/plain"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	store, err := objectstore.NewDir(t.TempDir(), objectstore.Group)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 4, 11, 30, 0, 0, time.UTC)
	days := book(store, "live-1", &now)
	for name, want := range map[string]string{
		"east": "2026-11-05", "berlin": "2026-11-04", "west": "2026-11-03", "plain": "2026-11-04",
	} {
		day, counts := days.Today(sites.Site(name))
		counts.N++
		if day != want {
			t.Errorf("%s counts on %s, want %s", name, day, want)
		}
	}
	days.Flush()
	if got := read(t, store, "2026-11-04/live-1.json"); len(got) != 2 || got["berlin"].N != 1 || got["plain"].N != 1 {
		t.Errorf("the day in Berlin and UTC: %v", got)
	}
	if got := read(t, store, "2026-11-03/live-1.json"); len(got) != 1 || got["west"].N != 1 {
		t.Errorf("the day before in UTC−12: %v", got)
	}
	if len(days.open) != 3 {
		t.Errorf("open: %v", days.open)
	}

	now = time.Date(2026, 11, 4, 12, 0, 1, 0, time.UTC) // the 3rd is over in UTC−12 too
	_, counts := days.Today(sites.Site("west"))
	counts.N++
	days.Flush()
	if _, open := days.open["2026-11-03"]; open || len(days.open) != 2 {
		t.Errorf("a day over everywhere is still open: %v", days.open)
	}
	if got := read(t, store, "2026-11-04/live-1.json"); len(got) != 3 || got["west"].N != 1 {
		t.Errorf("UTC−12 on the 4th: %v", got)
	}

	again := book(store, "live-1", &now) // a restart
	_, counts = again.Today(sites.Site("berlin"))
	counts.N++
	other := book(store, "live-2", &now) // another replica begins at nothing of its own
	_, counts = other.Today(sites.Site("berlin"))
	counts.N++
	again.Flush()
	other.Flush()
	if got := read(t, store, "2026-11-04/live-1.json"); got["berlin"].N != 2 || got["plain"].N != 1 {
		t.Errorf("after a restart: %v", got)
	}
	if got := read(t, store, "2026-11-04/live-2.json"); len(got) != 1 || got["berlin"].N != 1 {
		t.Errorf("the other replica: %v", got)
	}

	if err := store.Put(context.Background(), "2026-10-01/live-1.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(context.Background(), "2026-10-05/live-1.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	days.Prune(context.Background())
	entries, err := store.List(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	if want := []string{"2026-10-05", "2026-11-03", "2026-11-04", "2026-11-05"}; !slices.Equal(names, want) {
		t.Errorf("after pruning 30 days: %v, want %v", names, want)
	}
}
