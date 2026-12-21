package catalog

import (
	"context"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
)

// What a source offered at the first look counts from when it was published; a version that comes later, or one
// whose ZIP changed, from when it was first seen, which a new client reads again; what the source no longer offers
// is forgotten, and another source of the same catalog has sightings of its own. A source without a minimum age
// offers every version at once.
func TestTheAgeOfAVersion(t *testing.T) {
	ctx := context.Background()
	store, err := objectstore.NewDir(t.TempDir(), objectstore.Group)
	if err != nil {
		t.Fatal(err)
	}
	source := &Source{URL: "https://catalog.example.org/packages.json", MinAge: 72 * time.Hour}
	old := time.Now().Add(-240 * time.Hour).UTC().Format(time.RFC3339)
	ix := &Index{Catalog: "catalog.example.org", Packages: []IndexPackage{{Name: "tickets", Versions: []IndexVersion{
		{Version: "1.0.0", SHA256: "aa", Published: old},
	}}}}
	client := &Client{Seen: store}
	look := func(versions ...IndexVersion) {
		ix.Packages[0].Versions = versions
		client.noteSightings(ctx, &Offer{Source: source, Index: ix})
	}
	waitsUntil := func(c *Client, v IndexVersion) time.Time {
		at := c.AvailableAt(ctx, source, "tickets", &v)
		if !at.After(time.Now()) {
			return time.Time{}
		}
		return at
	}
	first := IndexVersion{Version: "1.0.0", SHA256: "aa", Published: old}
	look(first)
	if at := waitsUntil(client, first); !at.IsZero() {
		t.Errorf("at the first look, a version long published waits until %v", at)
	}

	later := IndexVersion{Version: "1.1.0", SHA256: "bb", Published: old}
	look(first, later)
	seen := waitsUntil(client, later)
	if seen.Before(time.Now().Add(71 * time.Hour)) {
		t.Errorf("a later version waits until %v", seen)
	}
	changed := IndexVersion{Version: "1.0.0", SHA256: "cc", Published: old}
	look(changed, later)
	if at := waitsUntil(client, changed); at.IsZero() {
		t.Error("a version whose ZIP changed does not wait")
	}

	// a new client reads the first sightings; what is no longer offered is forgotten
	again := &Client{Seen: store}
	if at := waitsUntil(again, later); !at.Equal(seen) {
		t.Errorf("a new client: %v, before %v", at, seen)
	}
	mirror := &Source{URL: "https://mirror.example.org/packages.json", MinAge: 72 * time.Hour}
	client.noteSightings(ctx, &Offer{Source: mirror, Index: &Index{Catalog: ix.Catalog}})
	if at := waitsUntil(client, later); !at.Equal(seen) {
		t.Errorf("a mirror of the catalog that offers nothing started the waiting again: %v, before %v", at, seen)
	}
	look(changed)
	if _, kept := client.seen[source.Address()][sightingKey("tickets", &later)]; kept {
		t.Error("a version no longer offered is remembered")
	}

	if at := (&Client{}).AvailableAt(ctx, &Source{Dir: "/catalog"}, "tickets", &later); !at.IsZero() {
		t.Errorf("without a minimum age: %v", at)
	}
}

// Where the sightings cannot be read, nothing counts as long there: what a source offers waits as if it were new.
func TestLostSightingsLetEveryVersionWait(t *testing.T) {
	ctx := context.Background()
	store, err := objectstore.NewDir(t.TempDir(), objectstore.Group)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, SeenKey, []byte("{not json")); err != nil {
		t.Fatal(err)
	}
	source := &Source{URL: "https://catalog.example.org/packages.json", MinAge: 72 * time.Hour}
	version := IndexVersion{Version: "1.0.0", SHA256: "aa", Published: "2020-01-01T00:00:00Z"}
	client := &Client{Seen: store}
	client.noteSightings(ctx, &Offer{Source: source, Index: &Index{
		Catalog:  "catalog.example.org",
		Packages: []IndexPackage{{Name: "tickets", Versions: []IndexVersion{version}}},
	}})
	if at := client.AvailableAt(ctx, source, "tickets", &version); at.Before(time.Now().Add(71 * time.Hour)) {
		t.Errorf("a version long published, after the sightings were lost: offered from %v", at)
	}
}
