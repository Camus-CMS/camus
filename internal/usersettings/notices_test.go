package usersettings

import (
	"context"
	"testing"
	"time"
)

// What the editorial server has to tell somebody is kept beside their settings until they dismiss it, the newest last,
// and not for ever.
func TestNoticesStayUntilTheyAreDismissed(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		if got, err := store.Notices(ctx, "anna"); err != nil || len(got) != 0 {
			t.Fatalf("%s: nothing to tell yet: %v %v", name, got, err)
		}
		first, err := store.AddNotice(ctx, "anna", Notice{
			Kind: NoticeOverwritten, By: "bernd", Path: "/demo/a.yaml",
			Fields: []string{"/title"},
		})
		if err != nil || first.ID == "" || first.At.IsZero() {
			t.Fatalf("%s: added: %+v %v", name, first, err)
		}
		second, _ := store.AddNotice(ctx, "anna", Notice{Kind: NoticeOverwritten, By: "carla", Path: "/demo/b.yaml"})
		if _, err := store.Change(ctx, "anna", Update{Theme: str(ThemeDark)}); err != nil {
			t.Fatal(err)
		}
		got, _ := store.Notices(ctx, "anna")
		if len(got) != 2 || got[0].ID != first.ID || got[1].ID != second.ID || got[0].Fields[0] != "/title" {
			t.Fatalf("%s: both, the newest last, a change of the settings between: %+v", name, got)
		}
		if other, _ := store.Notices(ctx, "bernd"); len(other) != 0 {
			t.Errorf("%s: for anna only: %+v", name, other)
		}
		if n, err := store.DismissNotices(ctx, "anna", []string{first.ID, "unknown"}); err != nil || n != 1 {
			t.Fatalf("%s: dismissed %d %v", name, n, err)
		}
		if got, _ := store.Notices(ctx, "anna"); len(got) != 1 || got[0].ID != second.ID {
			t.Errorf("%s: the other stays: %+v", name, got)
		}
		if settings, _ := store.Get(ctx, "anna"); settings.Theme != ThemeDark {
			t.Errorf("%s: and the settings: %+v", name, settings)
		}

		// an old one is gone, and there are not more than maxNotices
		if _, err := store.AddNotice(ctx, "carla", Notice{Kind: NoticeOverwritten, At: time.Now().Add(-noticesFor - time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if got, _ := store.Notices(ctx, "carla"); len(got) != 0 {
			t.Errorf("%s: too old: %+v", name, got)
		}
		for range maxNotices + 3 {
			if _, err := store.AddNotice(ctx, "dora", Notice{Kind: NoticeOverwritten}); err != nil {
				t.Fatal(err)
			}
		}
		if got, _ := store.Notices(ctx, "dora"); len(got) != maxNotices {
			t.Errorf("%s: at most %d: %d", name, maxNotices, len(got))
		}
	}
}
