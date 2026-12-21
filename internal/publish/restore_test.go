package publish_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
)

func model(title string) []byte { return []byte("type: page\ntitle: " + title + "\n") }

func restoreSetup(t *testing.T) (*publish.Publisher, *resource.Mem, string) {
	pub, src, _ := setup(t, map[string][]byte{
		"/sites/demo/index.yaml":      model("Start"),
		"/sites/demo/news/a.yaml":     model("A"),
		"/sites/demo/news/b.yaml":     model("B"),
		"/sites/demo/news/c.yaml":     model("C"),
		"/sites/demo/news/img/x.png":  []byte("\x89PNG-x"),
		"/sites/demo/newsletter.yaml": model("Newsletter"),
		"/themes/mini/theme.yaml":     []byte("title: Mini\nversion: 1\n"),
	})
	rel, err := pub.Publish(context.Background(), src, publish.Options{Author: "t", Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	return pub, src, rel.ID
}

func hasFile(t *testing.T, w resource.Driver, p string) bool {
	t.Helper()
	ok, err := w.Exists(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func readFile(t *testing.T, w resource.Driver, p string) string {
	t.Helper()
	r, err := w.Get(context.Background(), p)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return string(r.Data)
}

func TestRestoreOneDeletedFile(t *testing.T) {
	pub, work, id := restoreSetup(t)
	ctx := context.Background()
	want := readFile(t, work, "/sites/demo/news/a.yaml")
	if err := work.Delete(ctx, "/sites/demo/news/a.yaml"); err != nil {
		t.Fatal(err)
	}

	// The dry run only plans.
	res, err := pub.Restore(ctx, id, "/sites/demo/news/a.yaml", work, publish.RestoreOptions{DryRun: true})
	if err != nil || res.Files != 1 || len(res.Restore) != 1 || res.Restore[0] != "/sites/demo/news/a.yaml" || !res.DryRun {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	if hasFile(t, work, "/sites/demo/news/a.yaml") {
		t.Fatal("a dry run must not write")
	}
	// Restore: identical byte for byte.
	if res, err = pub.Restore(ctx, id, "/sites/demo/news/a.yaml", work, publish.RestoreOptions{}); err != nil || len(res.Restore) != 1 {
		t.Fatalf("restore: %+v %v", res, err)
	}
	if got := readFile(t, work, "/sites/demo/news/a.yaml"); got != want {
		t.Errorf("restored content differs: %q vs %q", got, want)
	}
	// A second time there is nothing left to do.
	if res, _ = pub.Restore(ctx, id, "/sites/demo/news/a.yaml", work, publish.RestoreOptions{}); len(res.Restore) != 0 || res.Same != 1 {
		t.Errorf("second run: %+v", res)
	}
}

func TestRestoreFolderMissingDiffersAndSame(t *testing.T) {
	pub, work, id := restoreSetup(t)
	ctx := context.Background()
	_ = work.Delete(ctx, "/sites/demo/news/a.yaml")
	_ = work.Put(ctx, "/sites/demo/news/b.yaml", model("B changed in the working tree"))
	_ = work.Put(ctx, "/sites/demo/news/new.yaml", model("Only in the working tree"))
	_ = work.Delete(ctx, "/sites/demo/news/img/x.png")

	// Default: what is missing comes back, what differs stays untouched, what is new in the working tree is never
	// touched.
	res, err := pub.Restore(ctx, id, "/sites/demo/news", work, publish.RestoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Restore, ",") != "/sites/demo/news/a.yaml,/sites/demo/news/img/x.png" ||
		strings.Join(res.Skipped, ",") != "/sites/demo/news/b.yaml" || len(res.Overwrite) != 0 || res.Same != 1 || res.Files != 4 {
		t.Fatalf("plan: %+v", res)
	}
	if got := readFile(t, work, "/sites/demo/news/b.yaml"); !strings.Contains(got, "changed in the working tree") {
		t.Errorf("a differing file is kept without overwrite: %q", got)
	}
	if !hasFile(t, work, "/sites/demo/news/new.yaml") || !hasFile(t, work, "/sites/demo/news/img/x.png") {
		t.Error("new files stay, missing ones come back")
	}
	// With Overwrite what differs is replaced too.
	res, err = pub.Restore(ctx, id, "/sites/demo/news", work, publish.RestoreOptions{Overwrite: true})
	if err != nil || strings.Join(res.Overwrite, ",") != "/sites/demo/news/b.yaml" || len(res.Skipped) != 0 {
		t.Fatalf("overwrite: %+v %v", res, err)
	}
	if got := readFile(t, work, "/sites/demo/news/b.yaml"); got != string(model("B")) {
		t.Errorf("overwritten with the release version: %q", got)
	}
	if !hasFile(t, work, "/sites/demo/news/new.yaml") {
		t.Error("overwrite must never delete files that are only in the working tree")
	}
}

func TestRestoreFromAnOlderReleaseAndWholeRoot(t *testing.T) {
	pub, work, r1 := restoreSetup(t)
	ctx := context.Background()
	_ = work.Put(ctx, "/sites/demo/index.yaml", model("Second version"))
	if _, err := pub.Publish(ctx, work, publish.Options{Author: "t", Activate: true}); err != nil {
		t.Fatal(err)
	}
	res, err := pub.Restore(ctx, r1, "/sites/demo/index.yaml", work, publish.RestoreOptions{Overwrite: true})
	if err != nil || len(res.Overwrite) != 1 || readFile(t, work, "/sites/demo/index.yaml") != string(model("Start")) {
		t.Fatalf("older version back: %+v %v", res, err)
	}
	_ = work.Delete(ctx, "/sites/demo/news/a.yaml")
	_ = work.Delete(ctx, "/themes/mini/theme.yaml")
	if res, err = pub.Restore(ctx, r1, "/", work, publish.RestoreOptions{}); err != nil || len(res.Restore) != 2 {
		t.Fatalf("whole root restores only what is missing: %+v %v", res, err)
	}
}

func TestRestorePathBoundariesAndErrors(t *testing.T) {
	pub, work, id := restoreSetup(t)
	ctx := context.Background()
	// "/sites/demo/new" is not a prefix of "/sites/demo/news/…" or "/sites/demo/newsletter.yaml".
	if _, err := pub.Restore(ctx, id, "/sites/demo/new", work, publish.RestoreOptions{DryRun: true}); !errors.Is(err, publish.ErrNotInRelease) {
		t.Errorf("a prefix must end at a path boundary: %v", err)
	}
	if res, err := pub.Restore(ctx, id, "/sites/demo/newsletter.yaml", work, publish.RestoreOptions{DryRun: true}); err != nil || res.Files != 1 {
		t.Errorf("exact file: %+v %v", res, err)
	}
	if _, err := pub.Restore(ctx, id, "/sites/demo/missing.yaml", work, publish.RestoreOptions{}); !errors.Is(err, publish.ErrNotInRelease) {
		t.Errorf("unknown path: %v", err)
	}
	if _, err := pub.Restore(ctx, "20200101T000000Z-deadbeef", "/", work, publish.RestoreOptions{}); !errors.Is(err, publish.ErrReleaseNotFound) {
		t.Errorf("unknown release: %v", err)
	}
	if _, err := pub.Restore(ctx, id, "/sites/../etc", work, publish.RestoreOptions{}); err == nil {
		t.Error("a path that escapes the root must be refused")
	}
}

func TestRestoreChecksEverythingBeforeWritingAnything(t *testing.T) {
	pub, work, id := restoreSetup(t)
	ctx := context.Background()
	for _, p := range []string{"/sites/demo/news/a.yaml", "/sites/demo/news/b.yaml", "/themes/mini/theme.yaml"} {
		_ = work.Delete(ctx, p)
	}
	// Permission: theme files are forbidden → nothing else is written either.
	forbidden := errors.New("nope")
	_, err := pub.Restore(ctx, id, "/", work, publish.RestoreOptions{Check: func(p string) error {
		if strings.HasPrefix(p, "/themes/") {
			return forbidden
		}
		return nil
	}})
	if !errors.Is(err, forbidden) || hasFile(t, work, "/sites/demo/news/a.yaml") {
		t.Fatalf("a refused file stops everything: %v", err)
	}
	// Validity: an invalid model prevents the entire restoration.
	_, err = pub.Restore(ctx, id, "/sites/demo/news", work, publish.RestoreOptions{
		NeedsValidation: func(p string) bool { return strings.HasSuffix(p, ".yaml") },
		Validate: func(p string, _ []byte) error {
			if strings.HasSuffix(p, "b.yaml") {
				return fmt.Errorf("broken")
			}
			return nil
		},
	})
	var pe *publish.RestoreProblemsError
	if !errors.As(err, &pe) || len(pe.Problems) != 1 || !strings.Contains(pe.Strings()[0], "b.yaml: broken") {
		t.Fatalf("want RestoreProblemsError, got %v", err)
	}
	if hasFile(t, work, "/sites/demo/news/a.yaml") || hasFile(t, work, "/sites/demo/news/b.yaml") {
		t.Error("nothing may be written when a file is invalid")
	}
	// The check also applies in the dry run (the preview must not say "works" when it does not).
	if _, err = pub.Restore(ctx, id, "/sites/demo/news/b.yaml", work, publish.RestoreOptions{
		DryRun:          true,
		NeedsValidation: func(string) bool { return true }, Validate: func(string, []byte) error { return errors.New("x") },
	}); !errors.As(err, &pe) {
		t.Errorf("dry run validates too: %v", err)
	}
}

func TestBrowseReleaseComparesWithTheWorkingTree(t *testing.T) {
	pub, work, id := restoreSetup(t)
	ctx := context.Background()
	_ = work.Delete(ctx, "/sites/demo/news/a.yaml")
	_ = work.Put(ctx, "/sites/demo/news/b.yaml", model("anders"))
	_ = work.Delete(ctx, "/sites/demo/news/img/x.png")

	root, err := pub.BrowseRelease(ctx, id, "/", work)
	if err != nil || len(root) != 2 || root[0].Name != "sites" || root[1].Name != "themes" || !root[0].Dir || root[0].Files != 6 || root[0].Missing != 2 || root[0].Differs != 1 || root[1].Missing != 0 {
		t.Fatalf("root: %+v %v", root, err)
	}
	news, err := pub.BrowseRelease(ctx, id, "/sites/demo/news", work)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range news {
		if e.Dir {
			got[e.Name] = fmt.Sprintf("dir files=%d missing=%d differs=%d", e.Files, e.Missing, e.Differs)
		} else {
			got[e.Name] = e.Status
		}
	}
	want := map[string]string{"a.yaml": "missing", "b.yaml": "differs", "c.yaml": "same", "img": "dir files=1 missing=1 differs=0"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: want %q, got %q (%v)", k, v, got[k], got)
		}
	}
	if _, err := pub.BrowseRelease(ctx, id, "/sites/demo/missing", work); !errors.Is(err, publish.ErrNotInRelease) {
		t.Errorf("unknown folder: %v", err)
	}
}
