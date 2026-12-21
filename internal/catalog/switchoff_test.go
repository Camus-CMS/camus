package catalog

import (
	"context"
	"testing"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/theme"
)

// The list of the versions switched off, as every server reads it: a version is off only from its catalog and only
// until an administrator switches it on again; the generation names what is off, the same on every server, and is
// empty while nothing is; a list that cannot be read leaves the one read before.
func TestTheVersionsSwitchedOffAsEveryServerReadsThem(t *testing.T) {
	ctx := context.Background()
	store, err := objectstore.NewDir(t.TempDir(), objectstore.Group)
	if err != nil {
		t.Fatal(err)
	}
	paper := SwitchedOff{Kind: theme.KindTheme, Name: "paper", Version: "1.2.0", Catalog: "shop", Reason: "Steals"}
	club := SwitchedOff{Kind: theme.KindExtension, Name: "club", Version: "2.0.0", Catalog: "shop", Reason: "Mines"}
	if err := WriteSwitchOffs(ctx, store, SwitchOffs{paper, club}); err != nil {
		t.Fatal(err)
	}
	editorial, live := &SwitchOffWatch{Store: store}, &SwitchOffWatch{Store: store}
	for _, watch := range []*SwitchOffWatch{editorial, live} {
		if err := watch.Load(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if !live.Off(theme.KindTheme, "paper", "1.2.0", "shop") || !live.Off(theme.KindExtension, "club", "2.0.0", "shop") {
		t.Error("the versions switched off must be off")
	}
	for _, other := range [][3]string{{"paper", "1.3.0", "shop"}, {"paper", "1.2.0", "elsewhere"}, {"club", "2.0.0", ""}} {
		if live.Off(theme.KindTheme, other[0], other[1], other[2]) {
			t.Errorf("only the version from its catalog is off, not %v", other)
		}
	}
	if live.Off(theme.KindExtension, "paper", "1.2.0", "shop") {
		t.Error("the kind counts too")
	}
	before := live.Generation()
	if before == "" || before != editorial.Generation() {
		t.Errorf("every server names the same generation: %q %q", before, editorial.Generation())
	}

	paper.On = &SwitchedOn{By: "admin", At: "2026-12-15T10:00:00Z", Reason: "We checked it"}
	if err := WriteSwitchOffs(ctx, store, SwitchOffs{club, paper}); err != nil {
		t.Fatal(err)
	}
	if err := live.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if live.Off(theme.KindTheme, "paper", "1.2.0", "shop") {
		t.Error("a version switched on again is not off")
	}
	if generation := live.Generation(); generation == "" || generation == before {
		t.Errorf("the generation must change with what is off: %q, before %q", generation, before)
	}

	if err := store.Put(ctx, SwitchedOffKey, []byte("{broken")); err != nil {
		t.Fatal(err)
	}
	if err := live.Load(ctx); err == nil {
		t.Error("a broken list must be an error")
	}
	if !live.Off(theme.KindExtension, "club", "2.0.0", "shop") {
		t.Error("a list that cannot be read leaves the one read before")
	}

	live.Set(SwitchOffs{paper})
	if live.Generation() != "" {
		t.Errorf("nothing is off: the generation is empty, not %q", live.Generation())
	}
	var none *SwitchOffWatch
	if none.Off(theme.KindTheme, "paper", "1.2.0", "shop") || none.Generation() != "" {
		t.Error("no watch switches nothing off")
	}
}

// slowStore holds a read of the list until it is let go, so that a list can be written meanwhile.
type slowStore struct {
	objectstore.Bucket
	reading, letGo chan struct{}
}

func (s *slowStore) Get(ctx context.Context, key string) (*objectstore.Object, error) {
	object, err := s.Bucket.Get(ctx, key)
	s.reading <- struct{}{}
	<-s.letGo
	return object, err
}

// A list read before the server wrote one does not replace the one it wrote: switched on again by an administrator,
// a version does not come off again when a look of the watch that began before ends after.
func TestAListReadBeforeOneWrittenDoesNotReplaceIt(t *testing.T) {
	ctx := context.Background()
	dir, err := objectstore.NewDir(t.TempDir(), objectstore.Group)
	if err != nil {
		t.Fatal(err)
	}
	paper := SwitchedOff{Kind: theme.KindTheme, Name: "paper", Version: "1.2.0", Catalog: "shop", Reason: "Steals"}
	if err := WriteSwitchOffs(ctx, dir, SwitchOffs{paper}); err != nil {
		t.Fatal(err)
	}
	store := &slowStore{Bucket: dir, reading: make(chan struct{}), letGo: make(chan struct{})}
	watch := &SwitchOffWatch{Store: store}
	loaded := make(chan error)
	go func() { loaded <- watch.Load(ctx) }()
	<-store.reading // the watch has read the list with paper off

	paper.On = &SwitchedOn{By: "admin", At: "2026-12-15T10:00:00Z", Reason: "We checked it"}
	if err := WriteSwitchOffs(ctx, dir, SwitchOffs{paper}); err != nil {
		t.Fatal(err)
	}
	watch.Set(SwitchOffs{paper})
	close(store.letGo)
	if err := <-loaded; err != nil {
		t.Fatal(err)
	}
	if watch.Off(theme.KindTheme, "paper", "1.2.0", "shop") {
		t.Error("the list read before the one written replaced it: paper is off again")
	}
	go func() { loaded <- watch.Load(ctx) }() // the next look reads what was written
	<-store.reading
	if err := <-loaded; err != nil || watch.Off(theme.KindTheme, "paper", "1.2.0", "shop") {
		t.Errorf("the next look: %v", err)
	}
}
