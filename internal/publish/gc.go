package publish

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// GCOptions controls the garbage collection.
//
// Default (only set DryRun=false): remove orphaned blobs/trees, that is
// objects that no release reaches any more (e.g. from rejected
// or aborted publishes). Releases are never touched in the process.
//
// Releases can optionally be deleted (Prune…). That is a deliberate
// retention policy: for deleted releases there is neither audit
// nor rollback afterwards; a point in time in the activation history that points to a
// deleted release yields "release not found" in the audit server. A store that holds
// releases as evidence (a Holder, as Audited is with an audit log that holds them)
// keeps those it holds all the same.
type GCOptions struct {
	DryRun bool

	// Objects younger than Grace are never deleted. That protects
	// running publishes (objects are created before the release they belong to),
	// also from another process. Must be longer than taking the content of the
	// working tree; what a release being prepared writes afterwards (see prepare.go)
	// stays anyway. 0 = 1h.
	Grace time.Duration

	// The KeepLast newest releases and the active release always stay. 0 = 10.
	KeepLast int

	// Delete releases that were never live (publish with activate=false) or
	// were live once, and are older than the given age. 0 = do not delete.
	PruneUnactivatedOlderThan time.Duration
	PruneActivatedOlderThan   time.Duration
}

// GCReport says what a garbage collection removed (or, in a dry run, would remove).
type GCReport struct {
	DryRun         bool     `json:"dry_run"`
	ReleasesPruned []string `json:"releases_pruned"`
	ReleasesKept   int      `json:"releases_kept"`
	ReleasesHeld   []string `json:"releases_held"` // the options would prune them, but the store holds them (Holder)
	BlobsRemoved   int      `json:"blobs_removed"`
	TreesRemoved   int      `json:"trees_removed"`
	BytesFreed     int64    `json:"bytes_freed"`
	SkippedYoung   int      `json:"skipped_young"` // orphaned, but still within the grace period
}

// GC removes old releases and the objects no release needs any more, as o says (by default a dry run that only
// reports). It blocks publishes and activations of this process while it runs.
func (p *Publisher) GC(ctx context.Context, o GCOptions) (*GCReport, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return GC(ctx, p.Store, o)
}

// GC is mark-and-sweep over the root hashes of the remaining releases.
// If marking fails (e.g. a missing tree) nothing is deleted.
func GC(ctx context.Context, s Store, o GCOptions) (*GCReport, error) {
	run := &gcRun{store: s, opts: o.withDefaults(), now: time.Now()}
	run.rep = &GCReport{DryRun: o.DryRun, ReleasesPruned: []string{}, ReleasesHeld: []string{}}
	// The releases being prepared: their content is in the store already, their variants are being written, and the
	// releases they build on lend them theirs.
	preparations, err := s.Preparations(ctx)
	if err != nil {
		return nil, err
	}
	run.preparations = preparations
	// 1. Which releases stay?
	keep, prune, err := run.choose(ctx)
	if err != nil {
		return nil, err
	}
	run.rep.ReleasesKept = len(keep)
	// 2. Mark everything that the remaining releases and the preparations can reach.
	marked, err := run.mark(ctx, keep)
	if err != nil {
		return nil, err
	}
	// 3. Delete releases (first: if GC aborts here, at most orphans remain for the next run).
	if err := run.pruneReleases(ctx, prune); err != nil {
		return nil, err
	}
	// 4. Sweep: remove unmarked objects, as long as they are old enough. The pruned releases were not marked, so their
	// exclusive objects count as orphans.
	for _, kind := range []ObjectKind{KindBlob, KindTree} {
		if err := run.sweep(ctx, kind, marked[kind]); err != nil {
			return nil, err
		}
	}
	return run.rep, nil
}

// withDefaults fills in the grace period (1h) and the number of releases that always stay (10).
func (o GCOptions) withDefaults() GCOptions {
	if o.Grace == 0 {
		o.Grace = time.Hour
	}
	if o.KeepLast <= 0 {
		o.KeepLast = 10
	}
	return o
}

// prunes reports whether the options prune a release of the age it has at now: one that was live once after
// PruneActivatedOlderThan, one that never was after PruneUnactivatedOlderThan.
func (o GCOptions) prunes(ri ReleaseInfo, wasLive bool, now time.Time) bool {
	limit := o.PruneUnactivatedOlderThan
	if wasLive {
		limit = o.PruneActivatedOlderThan
	}
	return limit > 0 && now.Sub(ri.CreatedAt) > limit
}

// gcRun is one garbage collection: the store, its options, the time it started at and what it reports.
type gcRun struct {
	store        Store
	opts         GCOptions
	now          time.Time
	rep          *GCReport
	preparations []Preparation
	history      []Activation // every activation, the oldest first
	upcoming     []Upcoming   // the releases prepared ahead (see upcoming.go)
}

// choose splits the releases into those that stay and those to prune. The newest KeepLast, the active one and those
// waiting for an approval always stay, and so do the ones another process wrote in the meantime, and those the store
// holds as evidence (Holder).
func (g *gcRun) choose(ctx context.Context) (keep, prune []ReleaseInfo, err error) {
	activeID, history, err := activationsOf(ctx, g.store)
	if err != nil {
		return nil, nil, err
	}
	g.history = history
	activated := map[string]bool{}
	for _, activation := range history {
		activated[activation.ReleaseID] = true
	}
	infos, err := g.store.ListReleases(ctx) // newest first
	if err != nil {
		return nil, nil, err
	}
	// The releases that are not listed: written by another process since (they are kept), or unreadable, which stops
	// the GC.
	unlisted, err := unlistedReleases(ctx, g.store, infos, activeID)
	if err != nil {
		return nil, nil, err
	}
	pending, err := waitingRequests(ctx, g.store)
	if err != nil {
		return nil, nil, err
	}
	for _, preparation := range g.preparations { // a release being prepared builds on its parent
		pending[preparation.Release.Parent] = true
	}
	// a release prepared ahead goes live at its time without the editorial server, onto the one before it
	if g.upcoming, err = g.store.Upcoming(ctx); err != nil {
		return nil, nil, err
	}
	for _, entry := range g.upcoming {
		pending[entry.ReleaseID], pending[entry.After] = true, true
	}
	holder, _ := g.store.(Holder)
	for i, ri := range infos {
		if i < g.opts.KeepLast || ri.ID == activeID || pending[ri.ID] || !g.opts.prunes(ri, activated[ri.ID], g.now) {
			keep = append(keep, ri)
			continue
		}
		if holder != nil {
			held, err := holder.Holds(ctx, ri)
			if err != nil {
				return nil, nil, fmt.Errorf("GC aborted, nothing deleted: whether release %s is held: %w", ri.ID, err)
			}
			if held {
				g.rep.ReleasesHeld = append(g.rep.ReleasesHeld, ri.ID)
				keep = append(keep, ri)
				continue
			}
		}
		prune = append(prune, ri)
	}
	return append(keep, unlisted...), prune, nil
}

// activationsOf returns the release that is live now ("" if none is) and every activation.
func activationsOf(ctx context.Context, store Store) (string, []Activation, error) {
	activeID := ""
	if act, err := store.Active(ctx); err == nil {
		activeID = act.ReleaseID
	} else if !errors.Is(err, ErrNoActive) {
		return "", nil, err
	}
	history, err := store.History(ctx)
	if err != nil {
		return "", nil, err
	}
	return activeID, history, nil
}

// waitingRequests returns the releases that wait for an approval or for their time (see approval.go): they are never
// live yet, but must not go before they are decided.
func waitingRequests(ctx context.Context, store Store) (map[string]bool, error) {
	events, err := store.Approvals(ctx)
	if err != nil {
		return nil, err
	}
	waiting := map[string]bool{}
	for _, r := range requestsOf(events) {
		if r.waits() {
			waiting[r.ID] = true
		}
	}
	return waiting, nil
}

// mark returns, per kind, the hashes of every object the releases reach, the times of their activations and the
// releases being prepared.
func (g *gcRun) mark(ctx context.Context, releases []ReleaseInfo) (map[ObjectKind]map[string]struct{}, error) {
	marks := &marking{store: g.store, blobs: map[string]struct{}{}, trees: map[string]struct{}{}}
	for _, ri := range releases {
		release, err := g.store.GetRelease(ctx, ri.ID)
		if err != nil {
			return nil, fmt.Errorf("release %s: %w", ri.ID, err)
		}
		for _, root := range release.Roots() {
			if err := marks.walk(ctx, root); err != nil {
				return nil, fmt.Errorf("GC aborted, nothing deleted: release %s is incomplete: %w", ri.ID, err)
			}
		}
	}
	if err := g.markTimes(ctx, marks, releases); err != nil {
		return nil, err
	}
	for _, preparation := range g.preparations {
		if root := preparation.Release.Root; root != "" {
			if err := marks.walk(ctx, root); err != nil {
				return nil, fmt.Errorf("GC aborted, nothing deleted: the release %s being prepared is incomplete: %w",
					preparation.Release.ID, err)
			}
		}
	}
	return map[ObjectKind]map[string]struct{}{KindBlob: marks.blobs, KindTree: marks.trees}, nil
}

// markTimes marks the times of the activations of the releases that stay (see times.go): the next activation goes on
// from those of the one live now, and a program may keep each beside its activation, as an audit log does.
func (g *gcRun) markTimes(ctx context.Context, marks *marking, releases []ReleaseInfo) error {
	staying := make(map[string]bool, len(releases))
	for _, ri := range releases {
		staying[ri.ID] = true
	}
	activations := slices.Clone(g.history)
	for _, entry := range g.upcoming {
		activations = append(activations, entry.Activation)
	}
	for _, activation := range activations {
		if activation.Times == "" || !staying[activation.ReleaseID] {
			continue
		}
		if err := marks.walk(ctx, activation.Times); err != nil {
			return fmt.Errorf("GC aborted, nothing deleted: the times of the activation of %s at %s are incomplete: %w",
				activation.ReleaseID, activation.At.UTC().Format(time.RFC3339Nano), err)
		}
	}
	return nil
}

// marking is what a garbage collection marks: the hashes of the blobs and of the trees.
type marking struct {
	store        Store
	blobs, trees map[string]struct{}
}

// walk marks a tree and what it reaches; a tree marked already (shared between releases) is not walked again.
func (m *marking) walk(ctx context.Context, hash string) error {
	if _, ok := m.trees[hash]; ok {
		return nil
	}
	tree, err := m.store.GetTree(ctx, hash)
	if err != nil {
		return fmt.Errorf("tree %s: %w", hash, err)
	}
	m.trees[hash] = struct{}{}
	for _, entry := range tree.Entries {
		switch {
		case entry.Dir:
			if err := m.walk(ctx, entry.Hash); err != nil {
				return err
			}
		case entry.Hash != "": // a file of a tree of times has none
			m.blobs[entry.Hash] = struct{}{}
		}
	}
	return nil
}

// pruneReleases deletes the releases (in a dry run it only reports them).
func (g *gcRun) pruneReleases(ctx context.Context, prune []ReleaseInfo) error {
	for _, ri := range prune {
		g.rep.ReleasesPruned = append(g.rep.ReleasesPruned, ri.ID)
		if g.opts.DryRun {
			continue
		}
		if err := g.store.DeleteRelease(ctx, ri.ID); err != nil && !errors.Is(err, ErrReleaseNotFound) {
			return err
		}
	}
	return nil
}

// sweep removes the objects of the kind that are not marked, unless they are younger than the grace period, or were
// written while a release is being prepared (in a dry run it only counts them).
func (g *gcRun) sweep(ctx context.Context, kind ObjectKind, marked map[string]struct{}) error {
	young := g.now.Add(-g.opts.Grace)
	for _, preparation := range g.preparations {
		if since := preparation.Release.CreatedAt.Add(-g.opts.Grace); since.Before(young) {
			young = since
		}
	}
	var victims []Object
	err := g.store.ListObjects(ctx, kind, func(ob Object) error {
		if _, ok := marked[ob.Hash]; ok {
			return nil
		}
		if ob.ModTime.After(young) {
			g.rep.SkippedYoung++
			return nil
		}
		victims = append(victims, ob)
		return nil
	})
	if err != nil {
		return err
	}
	for _, ob := range victims {
		if !g.opts.DryRun {
			if err := g.store.DeleteObject(ctx, kind, ob.Hash); err != nil {
				return err
			}
		}
		g.rep.BytesFreed += ob.Size
		if kind == KindBlob {
			g.rep.BlobsRemoved++
		} else {
			g.rep.TreesRemoved++
		}
	}
	return nil
}

// unlistedReleases looks at the releases the store holds but ListReleases did not return. One that can be read now was
// written in the meantime (by a publish in another process) and is returned, to be kept like the others. One that
// cannot be read (a file cut short by a crash, a disk or NFS error) stops the GC: its objects would look orphaned and
// be deleted, and if it is the active release, that would take the live site down. The same holds when the active
// release is missing altogether.
func unlistedReleases(ctx context.Context, store Store, listed []ReleaseInfo, activeID string) ([]ReleaseInfo, error) {
	ids, err := store.ReleaseIDs(ctx)
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(listed))
	for _, ri := range listed {
		known[ri.ID] = true
	}
	if activeID != "" && !known[activeID] && !slices.Contains(ids, activeID) {
		ids = append(ids, activeID)
	}
	var fresh []ReleaseInfo
	var unreadable []string
	for _, id := range ids {
		if known[id] {
			continue
		}
		release, err := store.GetRelease(ctx, id)
		if err != nil {
			unreadable = append(unreadable, fmt.Sprintf("%s (%v)", id, err))
			continue
		}
		fresh = append(fresh, ReleaseInfo{ID: release.ID, CreatedAt: release.CreatedAt})
	}
	if len(unreadable) > 0 {
		return nil, fmt.Errorf(
			"GC aborted, nothing deleted: these releases cannot be read, repair or remove them first: %s",
			strings.Join(unreadable, "; "),
		)
	}
	return fresh, nil
}
