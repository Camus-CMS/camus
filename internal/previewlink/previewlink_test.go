package previewlink

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

// stores are a store in memory and one in a directory, at a time the test moves.
func stores(t *testing.T, now *time.Time) map[string]*Store {
	t.Helper()
	fs, err := resource.NewFS(filepath.Join(t.TempDir(), "links"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*Store{"mem": NewStore(resource.NewMem(nil)), "fs": NewStore(fs)}
	for _, s := range out {
		s.Now = func() time.Time { return *now }
	}
	return out
}

// A link is found by its token alone, until it expires or is withdrawn; its ID tells nothing of the token, and a token
// that only looks like one, or that names the file of another, opens nothing.
func TestALinkOpensUntilItExpires(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	for name, store := range stores(t, &now) {
		t.Run(name, func(t *testing.T) {
			link, err := store.Create(ctx, Link{
				Site: "demo", Pages: []string{"/sites/demo/a.yaml", "/sites/demo/a.yaml"},
				Folders: []string{"/sites/demo/tour"}, Note: "  for Bob ", CreatedBy: "anna",
				Expires: now.Add(48 * time.Hour),
			})
			if err != nil {
				t.Fatal(err)
			}
			if !ValidToken(link.Token) || link.ID != IDOf(link.Token) || strings.Contains(link.Token, link.ID) ||
				len(link.Pages) != 1 || link.Note != "for Bob" || link.Base() != Prefix+link.Token {
				t.Fatalf("the link: %+v", link)
			}
			if opened, err := store.Open(ctx, link.Token); err != nil || opened.ID != link.ID {
				t.Fatalf("open: %v %+v", err, opened)
			}
			for _, token := range []string{"", link.ID, strings.Repeat("A", 43), link.Token + "x"} {
				if _, err := store.Open(ctx, token); !errors.Is(err, ErrNotFound) {
					t.Errorf("token %q: %v", token, err)
				}
			}
			if !link.Within("/sites/demo/a.yaml") || !link.Within("/sites/demo/tour/stage.yaml") ||
				link.Within("/sites/demo/tour") || link.Within("/sites/demo/tourist.yaml") {
				t.Error("what the link holds")
			}

			first, err := store.Touch(ctx, link)
			if err != nil || !first {
				t.Fatalf("the first opening: %v %v", first, err)
			}
			opened, _ := store.Open(ctx, link.Token)
			if again, _ := store.Touch(ctx, opened); again || !opened.LastUsed.Equal(now) {
				t.Errorf("a second opening right after: %v %v", again, opened.LastUsed)
			}

			now = now.Add(48 * time.Hour)
			if _, err := store.Open(ctx, link.Token); !errors.Is(err, ErrNotFound) {
				t.Errorf("an expired link opens: %v", err)
			}
			if list, _ := store.List(ctx); len(list) != 0 {
				t.Errorf("an expired link is listed: %+v", list)
			}
			if n, err := store.Prune(ctx); err != nil || n != 1 {
				t.Errorf("prune: %d %v", n, err)
			}
			if _, err := store.Get(ctx, link.ID); !errors.Is(err, ErrNotFound) {
				t.Errorf("a pruned link: %v", err)
			}
			now = now.Add(-48 * time.Hour)
		})
	}
}

// A link is made of pages and folders that are paths, for a time ahead, with a short note; it can be withdrawn.
func TestWhatALinkCannotBe(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	store := stores(t, &now)["mem"]
	good := Link{Site: "demo", Pages: []string{"/sites/demo/a.yaml"}, CreatedBy: "anna", Expires: now.Add(time.Hour)}
	for name, change := range map[string]func(*Link){
		"no site":     func(l *Link) { l.Site = "" },
		"nobody":      func(l *Link) { l.CreatedBy = "" },
		"no pages":    func(l *Link) { l.Pages = nil },
		"the root":    func(l *Link) { l.Pages = []string{"/"} },
		"no path":     func(l *Link) { l.Pages = []string{"sites/demo/a.yaml"} },
		"dots":        func(l *Link) { l.Folders = []string{"/sites/demo/../x"} },
		"past":        func(l *Link) { l.Expires = now },
		"a long note": func(l *Link) { l.Note = strings.Repeat("x", MaxNote+1) },
		"many":        func(l *Link) { l.Pages = make([]string, MaxPaths+1); fill(l.Pages) },
	} {
		link := good
		link.Pages = append([]string{}, good.Pages...)
		change(&link)
		if _, err := store.Create(ctx, link); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	link, err := store.Create(ctx, good)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, link.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(ctx, link.Token); !errors.Is(err, ErrNotFound) {
		t.Errorf("a withdrawn link opens: %v", err)
	}
	if err := store.Delete(ctx, link.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("withdrawn twice: %v", err)
	}
}

func fill(paths []string) {
	for i := range paths {
		paths[i] = "/sites/demo/p" + strings.Repeat("x", i) + ".yaml"
	}
}

// A link follows its pages and folders when they move, and its site when the site is renamed.
func TestALinkFollowsWhatItShows(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	store := stores(t, &now)["fs"]
	link, err := store.Create(ctx, Link{
		Site: "demo", Pages: []string{"/sites/demo/news/a.yaml", "/sites/demo/about.yaml"},
		Folders: []string{"/sites/demo/news/2026"}, CreatedBy: "anna", Expires: now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := store.Move(ctx, "", "", "/sites/demo/news", "/sites/demo/articles"); err != nil || n != 1 {
		t.Fatalf("move: %d %v", n, err)
	}
	if n, _ := store.Move(ctx, "", "", "/sites/demo/new", "/sites/demo/x"); n != 0 {
		t.Error("a folder whose name begins the same moved the link")
	}
	if n, err := store.Move(ctx, "demo", "association", "/sites/demo", "/sites/association"); err != nil || n != 1 {
		t.Fatalf("rename the site: %d %v", n, err)
	}
	moved, _ := store.Get(ctx, link.ID)
	if moved.Site != "association" || moved.Pages[0] != "/sites/association/articles/a.yaml" ||
		moved.Pages[1] != "/sites/association/about.yaml" || moved.Folders[0] != "/sites/association/articles/2026" {
		t.Errorf("the moved link: %+v", moved)
	}
	if n, _ := store.Move(ctx, "association", "club", "", ""); n != 1 {
		t.Error("a site renamed without its folder")
	}
}
