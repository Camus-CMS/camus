package publish_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/audit/audittest"
	"github.com/camus-cms/camus/internal/publish"
)

func objPath(dir string, kind publish.ObjectKind, hash string) string {
	return filepath.Join(dir, string(kind), hash[:2], hash)
}

func backdate(t *testing.T, p string) {
	t.Helper()
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestGCRemovesOrphansOnly(t *testing.T) {
	ctx := context.Background()
	pub, src, dir := setupTwoSites(t, baseFiles())
	v1, err := pub.Publish(ctx, src, publish.Options{Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	blobsBefore := countFiles(t, dir, "blobs")
	treesBefore := countFiles(t, dir, "trees")

	oldOrphan, _ := pub.Store.PutBlob(ctx, []byte("orphaned and old"))
	youngOrphan, _ := pub.Store.PutBlob(ctx, []byte("orphaned, but fresh"))
	backdate(t, objPath(dir, publish.KindBlob, oldOrphan))

	// Dry run: reports, deletes nothing.
	rep, err := pub.GC(ctx, publish.GCOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.BlobsRemoved != 1 || rep.SkippedYoung != 1 || rep.TreesRemoved != 0 || !rep.DryRun {
		t.Errorf("dry run report: %+v", rep)
	}
	if !exists(objPath(dir, publish.KindBlob, oldOrphan)) {
		t.Fatal("dry run must not delete")
	}

	// Apply: only the old orphan disappears; grace protects the fresh one.
	rep, err = pub.GC(ctx, publish.GCOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.BlobsRemoved != 1 || rep.BytesFreed == 0 {
		t.Errorf("apply report: %+v", rep)
	}
	if exists(objPath(dir, publish.KindBlob, oldOrphan)) || !exists(objPath(dir, publish.KindBlob, youngOrphan)) {
		t.Error("old orphan must be gone, young orphan must survive (grace)")
	}
	if countFiles(t, dir, "blobs") != blobsBefore+1 || countFiles(t, dir, "trees") != treesBefore {
		t.Error("everything reachable must survive")
	}
	if !strings.Contains(content(t, pub, v1, "/sites/demo/news/a.yaml"), "A1") {
		t.Error("release must remain fully readable")
	}
}

func TestGCDedupHitRefreshesAge(t *testing.T) {
	ctx := context.Background()
	pub, _, dir := setupTwoSites(t, nil)
	h, _ := pub.Store.PutBlob(ctx, []byte("reused"))
	backdate(t, objPath(dir, publish.KindBlob, h))
	_, _ = pub.Store.PutBlob(ctx, []byte("reused")) // a dedup hit, from a running publish for example
	rep, err := pub.GC(ctx, publish.GCOptions{})
	if err != nil || rep.BlobsRemoved != 0 {
		t.Errorf("a blob reused by a running publish must not be collected: %+v %v", rep, err)
	}
}

func TestGCPrunesReleasesByPolicy(t *testing.T) {
	ctx := context.Background()
	pub, src, _ := setupTwoSites(t, baseFiles())
	pubAt := func(title string, activate bool) *publish.Release {
		_ = src.Put(ctx, "/sites/demo/news/a.yaml", page(title))
		rel, err := pub.Publish(ctx, src, publish.Options{Activate: activate})
		if err != nil {
			t.Fatal(err)
		}
		return rel
	}
	v1 := pubAt("V1", true)
	v2 := pubAt("V2", true) // active
	v3 := pubAt("V3", false)
	v4 := pubAt("V4", false) // newest
	time.Sleep(5 * time.Millisecond)

	opts := publish.GCOptions{KeepLast: 1, Grace: time.Nanosecond, PruneUnactivatedOlderThan: time.Nanosecond}

	// Dry run: the plan is visible, nothing is deleted.
	opts.DryRun = true
	rep, err := pub.GC(ctx, opts)
	if err != nil || len(rep.ReleasesPruned) != 1 || rep.ReleasesPruned[0] != v3.ID {
		t.Fatalf("dry run: %+v %v", rep, err)
	}
	if _, err := pub.Store.GetRelease(ctx, v3.ID); err != nil {
		t.Fatal("dry run must keep the release")
	}
	if rep.BlobsRemoved < 1 || rep.TreesRemoved < 1 {
		t.Errorf("v3-exclusive objects should be reported: %+v", rep)
	}

	// Apply: only v3 (never live, not among the newest) is deleted.
	// v1 was live (prune-activated off), v2 is active, v4 is the newest.
	opts.DryRun = false
	if _, err = pub.GC(ctx, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := pub.Store.GetRelease(ctx, v3.ID); !errors.Is(err, publish.ErrReleaseNotFound) {
		t.Errorf("v3 must be gone, got %v", err)
	}
	for rel, want := range map[*publish.Release]string{v1: "V1", v2: "V2", v4: "V4"} {
		if !strings.Contains(content(t, pub, rel, "/sites/demo/news/a.yaml"), "title: "+want+"\n") {
			t.Errorf("retained release %s must stay fully readable", rel.ID)
		}
	}
	// A second run finds nothing more.
	if rep, _ = pub.GC(ctx, opts); rep.BlobsRemoved+rep.TreesRemoved != 0 || len(rep.ReleasesPruned) != 0 {
		t.Errorf("second run should be a no-op: %+v", rep)
	}

	// The active release is never deleted, not even with an aggressive policy.
	_, err = pub.GC(ctx, publish.GCOptions{
		KeepLast: 1, Grace: time.Nanosecond,
		PruneUnactivatedOlderThan: time.Nanosecond, PruneActivatedOlderThan: time.Nanosecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pub.Store.GetRelease(ctx, v2.ID); err != nil {
		t.Error("active release must never be pruned")
	}
	if _, err := pub.Store.GetRelease(ctx, v1.ID); !errors.Is(err, publish.ErrReleaseNotFound) {
		t.Errorf("old activated release is pruned by PruneActivatedOlderThan: %v", err)
	}
}

// The times of an activation (see times.go) stay as long as its release, also where another release is live now.
func TestGCKeepsTheTimesOfTheReleasesThatStay(t *testing.T) {
	ctx := context.Background()
	pub, src, dir := setupTwoSites(t, baseFiles())
	at := time.Now().Add(-48 * time.Hour)
	pub.Now = func() time.Time { return at }
	activate := func(title string) publish.Activation {
		t.Helper()
		at = at.Add(time.Hour)
		_ = src.Put(ctx, "/sites/demo/news/a.yaml", page(title))
		if _, err := pub.Publish(ctx, src, publish.Options{Author: "t", Activate: true}); err != nil {
			t.Fatal(err)
		}
		active, err := pub.Store.Active(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return *active
	}
	first, second := activate("V1"), activate("V2")
	time.Sleep(5 * time.Millisecond)

	opts := publish.GCOptions{Grace: time.Nanosecond}
	if _, err := pub.GC(ctx, opts); err != nil {
		t.Fatal(err)
	}
	if !exists(objPath(dir, publish.KindTree, first.Times)) {
		t.Error("the times of an activation whose release stays were removed")
	}
	opts.KeepLast, opts.PruneActivatedOlderThan = 1, time.Nanosecond
	if rep, err := pub.GC(ctx, opts); err != nil || len(rep.ReleasesPruned) != 1 {
		t.Fatalf("pruning the first release: %+v %v", rep, err)
	}
	if exists(objPath(dir, publish.KindTree, first.Times)) {
		t.Error("the times of an activation go with its release")
	}
	if !exists(objPath(dir, publish.KindTree, second.Times)) {
		t.Error("the times of the live activation were removed")
	}
}

func TestGCAbortsIfAReleaseIsIncomplete(t *testing.T) {
	ctx := context.Background()
	pub, src, dir := setupTwoSites(t, baseFiles())
	v1, err := pub.Publish(ctx, src, publish.Options{Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	orphan, _ := pub.Store.PutBlob(ctx, []byte("waise"))
	backdate(t, objPath(dir, publish.KindBlob, orphan))
	if err := pub.Store.DeleteObject(ctx, publish.KindTree, v1.Root); err != nil { // simulate damage
		t.Fatal(err)
	}
	if _, err := pub.GC(ctx, publish.GCOptions{}); err == nil || !strings.Contains(err.Error(), "nothing deleted") {
		t.Fatalf("GC must abort on an incomplete release, got %v", err)
	}
	if !exists(objPath(dir, publish.KindBlob, orphan)) {
		t.Error("an aborted GC must not delete anything")
	}
}

// backdateObjects makes every blob and tree old enough for the GC to delete it if nothing reaches it.
func backdateObjects(t *testing.T, dir string) {
	t.Helper()
	for _, kind := range []string{"blobs", "trees"} {
		_ = filepath.WalkDir(filepath.Join(dir, kind), func(p string, d os.DirEntry, _ error) error {
			if d != nil && !d.IsDir() {
				backdate(t, p)
			}
			return nil
		})
	}
}

// A release file that cannot be read (cut short by a crash, a disk or NFS error) is left out of the release list. The
// GC must not take its objects for orphans: for the active release that would delete what the live site serves.
func TestGCAbortsIfAReleaseCannotBeRead(t *testing.T) {
	ctx := context.Background()
	for _, broken := range []string{"active", "older"} {
		t.Run(broken, func(t *testing.T) {
			pub, src, dir := setupTwoSites(t, baseFiles())
			v1, err := pub.Publish(ctx, src, publish.Options{Activate: true})
			if err != nil {
				t.Fatal(err)
			}
			if err := src.Put(ctx, "/sites/demo/new.yaml", []byte("type: page\ntitle: New\n")); err != nil {
				t.Fatal(err)
			}
			v2, err := pub.Publish(ctx, src, publish.Options{Activate: true})
			if err != nil {
				t.Fatal(err)
			}
			backdateObjects(t, dir)
			blobs, trees := countFiles(t, dir, "blobs"), countFiles(t, dir, "trees")
			damaged := v2.ID
			if broken == "older" {
				damaged = v1.ID
			}
			if err := os.WriteFile(filepath.Join(dir, "releases", damaged+".json"), nil, 0o644); err != nil { // cut short
				t.Fatal(err)
			}
			// KeepLast 1 would otherwise let the older release go; it must stay all the same while it cannot be read.
			_, err = pub.GC(ctx, publish.GCOptions{KeepLast: 1, PruneActivatedOlderThan: time.Nanosecond})
			if err == nil || !strings.Contains(err.Error(), "nothing deleted") || !strings.Contains(err.Error(), damaged) {
				t.Fatalf("GC must stop and name the release, got %v", err)
			}
			if b, tr := countFiles(t, dir, "blobs"), countFiles(t, dir, "trees"); b != blobs || tr != trees {
				t.Errorf("nothing may be deleted: blobs %d → %d, trees %d → %d", blobs, b, trees, tr)
			}
			if !exists(filepath.Join(dir, "releases", v1.ID+".json")) {
				t.Error("no release may be pruned")
			}
		})
	}
}

// The active release must never lose its objects, also when its file is gone altogether.
func TestGCAbortsIfTheActiveReleaseIsMissing(t *testing.T) {
	ctx := context.Background()
	pub, src, dir := setupTwoSites(t, baseFiles())
	v1, err := pub.Publish(ctx, src, publish.Options{Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	backdateObjects(t, dir)
	blobs := countFiles(t, dir, "blobs")
	if err := os.Remove(filepath.Join(dir, "releases", v1.ID+".json")); err != nil {
		t.Fatal(err)
	}
	if _, err := pub.GC(ctx, publish.GCOptions{}); err == nil || !strings.Contains(err.Error(), v1.ID) {
		t.Fatalf("GC must stop when the active release is missing, got %v", err)
	}
	if b := countFiles(t, dir, "blobs"); b != blobs {
		t.Errorf("nothing may be deleted: blobs %d → %d", blobs, b)
	}
}

// A release that another process writes while the GC runs is not in the list the GC read first: it is kept, not stopped
// on.
func TestGCKeepsAReleaseWrittenInTheMeantime(t *testing.T) {
	ctx := context.Background()
	pub, src, dir := setupTwoSites(t, baseFiles())
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true}); err != nil {
		t.Fatal(err)
	}
	if err := src.Put(ctx, "/sites/demo/new.yaml", []byte("type: page\ntitle: New\n")); err != nil {
		t.Fatal(err)
	}
	v2, err := pub.Publish(ctx, src, publish.Options{Activate: false})
	if err != nil {
		t.Fatal(err)
	}
	backdateObjects(t, dir)
	late := &lateListing{Store: pub.Store, hide: v2.ID}
	if _, err := publish.GC(ctx, late, publish.GCOptions{}); err != nil {
		t.Fatalf("a release that appears in the meantime is no reason to stop: %v", err)
	}
	if err := complete(ctx, pub.Store, v2.Root); err != nil {
		t.Errorf("its objects stay: %v", err)
	}
}

// complete reads every tree and blob below root.
func complete(ctx context.Context, store publish.Store, root string) error {
	tree, err := store.GetTree(ctx, root)
	if err != nil {
		return err
	}
	for _, entry := range tree.Entries {
		if entry.Dir {
			err = complete(ctx, store, entry.Hash)
		} else {
			_, err = store.GetBlob(ctx, entry.Hash)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// lateListing hides one release from ListReleases, as if it had been written just after the list was read.
type lateListing struct {
	publish.Store
	hide string
}

func (l *lateListing) ListReleases(ctx context.Context) ([]publish.ReleaseInfo, error) {
	all, err := l.Store.ListReleases(ctx)
	var out []publish.ReleaseInfo
	for _, ri := range all {
		if ri.ID != l.hide {
			out = append(out, ri)
		}
	}
	return out, err
}

// holding is an audit recorder that holds the releases it names as evidence (publish.Holder).
type holding struct {
	audittest.Recorder
	held map[string]bool
	err  error
}

func (h *holding) Holds(_ context.Context, release publish.ReleaseInfo) (bool, error) {
	return h.held[release.ID], h.err
}

func TestGCKeepsTheReleasesTheAuditHolds(t *testing.T) {
	ctx := context.Background()
	pub, src, _ := setupTwoSites(t, baseFiles())
	rec := &holding{held: map[string]bool{}}
	pub.Store = publish.Audited(pub.Store, rec)
	var ids []string
	for _, title := range []string{"V1", "V2", "V3"} {
		_ = src.Put(ctx, "/sites/demo/news/a.yaml", page(title))
		release, err := pub.Publish(ctx, src, publish.Options{Activate: title == "V3"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, release.ID)
	}
	time.Sleep(5 * time.Millisecond)
	opts := publish.GCOptions{KeepLast: 1, Grace: time.Nanosecond, PruneUnactivatedOlderThan: time.Nanosecond}
	rec.held[ids[0]] = true // V1 is evidence, V2 is not

	opts.DryRun = true
	rep, err := pub.GC(ctx, opts)
	if err != nil || len(rep.ReleasesPruned) != 1 || rep.ReleasesPruned[0] != ids[1] ||
		len(rep.ReleasesHeld) != 1 || rep.ReleasesHeld[0] != ids[0] {
		t.Fatalf("dry run: %+v %v", rep, err)
	}
	opts.DryRun = false
	if rep, err = pub.GC(ctx, opts); err != nil || len(rep.ReleasesHeld) != 1 {
		t.Fatalf("apply: %+v %v", rep, err)
	}
	if _, err := pub.Store.GetRelease(ctx, ids[0]); err != nil {
		t.Fatalf("the release held stays, with what it holds: %v", err)
	}
	if !strings.Contains(content(t, pub, &publish.Release{ID: ids[0]}, "/sites/demo/news/a.yaml"), "title: V1\n") {
		t.Fatal("the release held must stay readable")
	}
	if deleted := rec.Find(audit.ActionReleaseDelete); len(deleted) != 1 || deleted[0].Target["release"] != ids[1] {
		t.Fatalf("only the release not held is deleted: %+v", deleted)
	}

	// An audit that cannot tell what it holds stops the GC before it deletes anything.
	rec.held, rec.err = map[string]bool{}, errors.New("the WORM cannot be reached")
	if _, err := pub.GC(ctx, opts); err == nil || !strings.Contains(err.Error(), "nothing deleted") {
		t.Fatalf("want the GC stopped, got %v", err)
	}
	if _, err := pub.Store.GetRelease(ctx, ids[0]); err != nil {
		t.Fatalf("the release must stay: %v", err)
	}
	// Once the audit holds it no longer, it goes.
	rec.err = nil
	if rep, err = pub.GC(ctx, opts); err != nil || len(rep.ReleasesPruned) != 1 || rep.ReleasesPruned[0] != ids[0] {
		t.Fatalf("no longer held: %+v %v", rep, err)
	}
}
