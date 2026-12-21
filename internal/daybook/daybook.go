// Package daybook keeps what a live server counts of its sites day by day for the statistics of the editors (the
// visitors, see package analytics; the searches, see package search): the counts of each site and day in memory, and
// in an object of the server's own per day (<day>/<replica>.json in a directory or a bucket, see package objectstore),
// which the editorial server reads together with those of the other replicas.
//
// A day is one of the time zone of its site (site.Site.Location, UTC where it has none): the counts of a site in
// Europe/Berlin go on to a new day at midnight in Berlin, those of a site in America/New_York at midnight there. A
// server thus has up to three days open at once (the time zones of the earth are 26 hours apart). A day stays open,
// in memory, until it is over in every time zone (in UTC−12, where a day ends last); a day that opens takes up what
// this server wrote of it before (a restart).
package daybook

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/site"
)

// LastZone is the time zone in which a day ends last (UTC−12): a day over there is over everywhere.
var LastZone = time.FixedZone("UTC-12", -12*60*60)

// timeout is how long reading the object of a day that opens may take.
const timeout = 10 * time.Second

// Book keeps the counts T of the sites, day by day (see the top of this file). It is not safe for concurrent use: its
// owner holds a lock of its own around it.
type Book[T any] struct {
	Store   objectstore.Bucket
	Replica string // the name of the object of this server (its host name)
	Keep    int    // days to keep (0: 90)
	Now     func() time.Time
	New     func() *T           // the counts of a site on a day before anything is counted
	Merge   func(into, from *T) // adds counts that were read (from is never nil)
	What    string              // what is counted, for the log ("the visitor statistics")

	open map[string]*day[T]
}

// day is a day that is open: the counts of its sites, and whether they changed since they were written.
type day[T any] struct {
	sites   map[string]*T
	changed bool
}

func (b *Book[T]) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

func (b *Book[T]) key(name string) string { return name + "/" + b.Replica + ".json" }

// Today returns the day it is now for a site in its time zone (2026-11-30) and the counts of the site on it, to count
// in: Flush writes them. A day that is not open yet opens.
func (b *Book[T]) Today(contentSite *site.Site) (string, *T) {
	name := contentSite.Day(b.now())
	open := b.day(name)
	open.changed = true
	counts := open.sites[contentSite.Name]
	if counts == nil {
		counts = b.New()
		open.sites[contentSite.Name] = counts
	}
	return name, counts
}

// day returns the open day of that name, which it opens with what this server wrote of it before, if anything.
func (b *Book[T]) day(name string) *day[T] {
	if open := b.open[name]; open != nil {
		return open
	}
	if b.open == nil {
		b.open = map[string]*day[T]{}
	}
	open := &day[T]{sites: map[string]*T{}}
	b.open[name] = open
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	stored, err := b.Store.Get(ctx, b.key(name))
	if errors.Is(err, objectstore.ErrNotFound) {
		return open
	}
	var before map[string]*T
	if err == nil {
		err = json.Unmarshal(stored.Data, &before)
	}
	if err != nil {
		slog.Warn(b.What+" of a day this server wrote before cannot be read, they begin anew", "day", name,
			"err", err)
		return open
	}
	for siteName, counts := range before {
		if counts != nil {
			into := b.New()
			b.Merge(into, counts)
			open.sites[siteName] = into
		}
	}
	return open
}

// Flush writes the days that changed, whole (a reader never sees half of one), and closes those that are over
// everywhere. A day that cannot be written stays open, to be written at the next Flush.
func (b *Book[T]) Flush() {
	over := b.now().In(LastZone).Format(time.DateOnly)
	for name, open := range b.open {
		if open.changed {
			data, err := json.Marshal(open.sites)
			if err == nil {
				err = b.Store.Put(context.Background(), b.key(name), data)
			}
			if err != nil {
				slog.Warn("writing "+b.What, "day", name, "err", err)
				continue
			}
			open.changed = false
		}
		if name < over {
			delete(b.open, name)
		}
	}
}

// PruneEvery is how often the owners of a Book prune it (see Prune) besides at their start: a list of the store, which
// is to cost little while nobody counts anything.
const PruneEvery = time.Hour

// Prune deletes the days past Keep. It reads nothing of the Book but Store, Keep and Now: its owner calls it without
// its lock.
func (b *Book[T]) Prune(ctx context.Context) {
	keep := b.Keep
	if keep <= 0 {
		keep = 90
	}
	oldest := b.now().In(LastZone).AddDate(0, 0, -keep).Format(time.DateOnly)
	days, err := b.Store.List(ctx, "")
	if err != nil {
		return
	}
	for _, day := range days {
		if day.Dir && IsDay(day.Name) && day.Name < oldest {
			if err := b.Store.DeleteAll(ctx, day.Name); err != nil {
				slog.Warn("deleting "+b.What+" of an old day", "day", day.Name, "err", err)
			}
		}
	}
}

// IsDay says whether a name is that of a day (2026-11-30).
func IsDay(name string) bool {
	_, err := time.Parse(time.DateOnly, name)
	return err == nil
}
