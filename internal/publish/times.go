package publish

import (
	"context"
	"errors"
	"time"
)

// When the files of what is live went live as they are. Each activation keeps a tree of its own (Activation.Times),
// shaped as the root tree of its release, whose files carry, instead of a hash, the time since which they are live with
// the content they have (TreeEntry.At): the time of the activation for a file that is new or changed against the
// release live before it, else the time the activation before kept. So it is the time a change went live, also after
// an approval or at a scheduled time, and a rollback is a change at its own time. A directory that is the same as
// before keeps its tree of times whole: an activation writes as many trees as directories changed. Where the activation
// before keeps no times (the first one), every file counts from this one. The sitemap names it as the lastmod of a page
// (see ReleaseDriver.LiveSince).

// stampTimes sets the times of the activation, which makes release live, against the activation live now.
func (p *Publisher) stampTimes(ctx context.Context, activation *Activation, release *Release) error {
	active, err := p.Store.Active(ctx)
	switch {
	case errors.Is(err, ErrNoActive):
		active = nil
	case err != nil:
		return err
	}
	return p.stampTimesOn(ctx, activation, release, active)
}

// stampTimesOn sets the times of the activation, which makes release live, against the activation it follows (nil:
// none), which a release prepared ahead names (see upcoming.go).
func (p *Publisher) stampTimesOn(
	ctx context.Context, activation *Activation, release *Release, active *Activation,
) error {
	var before, beforeTimes string
	if active != nil && active.Times != "" {
		// with a sealer, only the times of an activation whose seal checks, which names them; where it does not, every
		// file counts from this one
		live, err := ReleaseOf(ctx, p.Store, p.Sealer, *active)
		switch {
		case errors.Is(err, ErrUnsealed):
		case err != nil:
			return err
		default:
			before, beforeTimes = live.Root, active.Times
		}
	}
	var err error
	times := &timesWriter{store: p.Store, cache: NewTreeCache(0), at: activation.At.Unix()}
	activation.Times, err = times.tree(ctx, release.Root, before, beforeTimes)
	return err
}

// timesWriter writes the trees of the times of an activation at the time at (in seconds).
type timesWriter struct {
	store Store
	cache *TreeCache
	at    int64
}

// tree writes the times of the directory root, built on the directory before (its hash in the release live before;
// "": none) and its times there; it returns the hash of the tree of times ("" for no directory).
func (w *timesWriter) tree(ctx context.Context, root, before, beforeTimes string) (string, error) {
	switch {
	case root == "":
		return "", nil
	case root == before && beforeTimes != "":
		return beforeTimes, nil // the same directory: the same times
	}
	current, err := w.get(ctx, root)
	if err != nil {
		return "", err
	}
	var was, kept *Tree
	if before != "" && beforeTimes != "" {
		if was, err = w.get(ctx, before); err != nil {
			return "", err
		}
		if kept, err = w.get(ctx, beforeTimes); err != nil {
			return "", err
		}
	}
	out := &Tree{Entries: make([]TreeEntry, 0, len(current.Entries))}
	for _, entry := range current.Entries {
		if entry.Dir {
			sub, err := w.tree(ctx, entry.Hash, was.entryHash(entry.Name, true), kept.entryHash(entry.Name, true))
			if err != nil {
				return "", err
			}
			out.Entries = append(out.Entries, TreeEntry{Name: entry.Name, Dir: true, Hash: sub})
			continue
		}
		at := w.at
		if kept != nil && was.entryHash(entry.Name, false) == entry.Hash {
			if stamp, ok := kept.find(entry.Name, false); ok && stamp.At > 0 {
				at = stamp.At
			}
		}
		out.Entries = append(out.Entries, TreeEntry{Name: entry.Name, At: at})
	}
	return w.store.PutTree(ctx, out)
}

func (w *timesWriter) get(ctx context.Context, hash string) (*Tree, error) {
	if tree, ok := w.cache.get(hash); ok {
		return tree, nil
	}
	tree, err := w.store.GetTree(ctx, hash)
	if err != nil {
		return nil, err
	}
	w.cache.put(hash, tree)
	return tree, nil
}

// LiveTimes is the release with the times of the activation it is live by (Activation.Times; see LiveSince).
func (d *ReleaseDriver) LiveTimes(times string) *ReleaseDriver {
	with := *d
	with.times = times
	return &with
}

// LiveSince says since when a file of the release is live with the content it has (see stampTimes): false without the
// times of its activation (see LiveTimes), and for a file they do not know.
func (d *ReleaseDriver) LiveSince(ctx context.Context, resourcePath string) (time.Time, bool) {
	if d.times == "" {
		return time.Time{}, false
	}
	times := &ReleaseDriver{store: d.store, cache: d.cache, root: d.times}
	entry, err := times.file(ctx, resourcePath)
	if err != nil || entry.At <= 0 {
		return time.Time{}, false
	}
	return time.Unix(entry.At, 0).UTC(), true
}
