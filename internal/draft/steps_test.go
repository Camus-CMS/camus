package draft

import (
	"context"
	"strings"
	"testing"
)

// The steps of a draft keep the last hundred changes and no more than 4 MB of text; a draft's list leaves them out,
// steps with nothing in them are no file, and they go with the drafts of pages that are gone.
func TestTheStepsOfADraftAreKeptWithinTheirLimits(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		const page = "/sites/demo/a.yaml"
		for i := range 105 {
			if err := store.Record(ctx, "anna", page, strings.Repeat("x", i)); err != nil {
				t.Fatal(err)
			}
		}
		steps, err := store.StepsOf(ctx, "anna", page)
		if err != nil || len(steps.Undo) != 100 || len(steps.Undo[0]) != 5 || len(steps.Undo[99]) != 104 {
			t.Fatalf("%s: the last hundred: %d %v", name, len(steps.Undo), err)
		}
		if other, _ := store.StepsOf(ctx, "ben", page); len(other.Undo) != 0 {
			t.Errorf("%s: the steps are anna's alone", name)
		}
		big := strings.Repeat("y", 1<<20)
		for range 5 {
			if err := store.Record(ctx, "anna", page, big); err != nil {
				t.Fatal(err)
			}
		}
		steps, _ = store.StepsOf(ctx, "anna", page)
		if size(steps.Undo) > maxStepBytes || steps.Undo[len(steps.Undo)-1] != big {
			t.Errorf("%s: no more than 4 MB, the oldest go first: %d", name, size(steps.Undo))
		}
		if drafts, _ := store.List(ctx, nil); len(drafts) != 0 {
			t.Errorf("%s: steps are no draft: %v", name, drafts)
		}
		steps.Undo, steps.Redo = nil, nil
		if err := store.PutSteps(ctx, steps); err != nil {
			t.Fatal(err)
		}
		if entries, _ := store.rw.List(ctx, "/"); len(entries) != 0 {
			t.Errorf("%s: nothing to undo, no file: %v", name, entries)
		}
		_ = store.Record(ctx, "anna", page, "title: A\n")
		_ = store.Record(ctx, "anna", "/sites/demo/kept.yaml", "title: K\n")
		if _, err := store.Prune(ctx, func(d *Draft) bool { return d.Path != page }); err != nil {
			t.Fatal(err)
		}
		gone, _ := store.StepsOf(ctx, "anna", page)
		kept, _ := store.StepsOf(ctx, "anna", "/sites/demo/kept.yaml")
		if len(gone.Undo) != 0 || len(kept.Undo) != 1 {
			t.Errorf("%s: the steps of a page that is gone go: %v %v", name, gone.Undo, kept.Undo)
		}
	}
}
