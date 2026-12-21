package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
)

// The minimum age of a version (Source.MinAge): a version new to a catalog is neither offered as an update nor
// installed as the newest until it has been there for a while, so that the catalog can withdraw it before it spreads,
// where the key of its publisher was misused or the pipeline that built it was taken over. Its age counts from the
// later of two times: when it was published, which its signature covers but whoever signs it chooses, and when this
// installation first saw it in the index of the catalog, which no signature can move back. A version whose ZIP changed
// counts as new. What the index offered when this installation first looked at the catalog counts from when it was
// published alone: a new installation does not wait for what was long there. The sightings are kept per source (its
// address), not per catalog, which two sources may share. They lie beside the releases (SeenKey), so that neither a
// restart nor the other server of an active/passive pair starts the waiting again; where they cannot be read, every
// version waits as if it were new.

// SeenKey is the key of the first sightings in the store of the releases.
const SeenKey = "catalog-seen.json"

// seenRecord is when this installation first saw each version offered by a source: its address → sightingKey → time,
// zero for what the index offered when it first looked at the source.
type seenRecord map[string]map[string]time.Time

// sightingKey names a version of a package as a sighting counts it: with the hash of its ZIP.
func sightingKey(name string, version *IndexVersion) string {
	return name + " " + version.Version + " " + version.SHA256
}

// AvailableAt is when the version of the package offered by the source has been there for the minimum age of the
// source; zero where the source has none. A version this installation has not seen yet counts as seen now.
func (c *Client) AvailableAt(ctx context.Context, source *Source, name string, version *IndexVersion) time.Time {
	if source.MinAge <= 0 {
		return time.Time{}
	}
	start := c.firstSeen(ctx, source.Address(), name, version)
	if published, err := time.Parse(time.RFC3339, version.Published); err == nil && published.After(start) {
		start = published
	}
	return start.Add(source.MinAge)
}

// firstSeen is when this installation first saw the version offered by the source at the address; now for one it has
// not seen.
func (c *Client) firstSeen(ctx context.Context, address, name string, version *IndexVersion) time.Time {
	c.loadSeen(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if at, ok := c.seen[address][sightingKey(name, version)]; ok {
		return at
	}
	return time.Now()
}

// noteSightings records the versions of the index of the offer this installation sees for the first time (at zero the
// first time it looks at the source, unless the sightings were lost), and forgets those the source no longer offers. A
// source without a minimum age is not recorded.
func (c *Client) noteSightings(ctx context.Context, offer *Offer) {
	if offer.Index == nil || offer.Source.MinAge <= 0 || !c.loadSeen(ctx) {
		return
	}
	now := time.Now().UTC().Truncate(time.Second)
	address := offer.Source.Address()
	c.mu.Lock()
	known, looked := c.seen[address]
	offered := map[string]time.Time{}
	changed := !looked
	looked = looked || c.seenLost
	for _, pkg := range offer.Index.Packages {
		for i := range pkg.Versions {
			key := sightingKey(pkg.Name, &pkg.Versions[i])
			at, ok := known[key]
			if !ok && looked {
				at, changed = now, true
			}
			offered[key] = at
		}
	}
	if len(offered) != len(known) {
		changed = true
	}
	c.seen[address] = offered
	var data []byte
	if changed && c.Seen != nil {
		data, _ = json.Marshal(c.seen)
	}
	c.mu.Unlock()
	if data != nil {
		// a sighting that is not kept only makes the version wait again after a restart
		_ = c.Seen.Put(ctx, SeenKey, data)
	}
}

// loadSeen reads the first sightings once; false where they cannot be read now (they are read again next time, and
// nothing is written over them meanwhile).
func (c *Client) loadSeen(ctx context.Context) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen != nil {
		return true
	}
	record := seenRecord{}
	if c.Seen != nil {
		object, err := c.Seen.Get(ctx, SeenKey)
		switch {
		case errors.Is(err, objectstore.ErrNotFound):
		case err != nil:
			return false
		default:
			if err := json.Unmarshal(object.Data, &record); err != nil {
				record, c.seenLost = seenRecord{}, true // unreadable: every version waits as if it were new
			}
		}
	}
	c.seen = record
	return true
}
