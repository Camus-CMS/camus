package a11y_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/a11y"
	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/translation"
)

// countedDrafts has no drafts, and counts how often it is asked for one.
type countedDrafts struct{ asked atomic.Int32 }

func (c *countedDrafts) Get(context.Context, string, string) (*draft.Draft, error) {
	c.asked.Add(1)
	return nil, nil
}

// The check of a page as an editor's drafts have it reads the theme, the settings and the index of the translations of
// the site as they are saved, as the preview does: the drafts are asked for the pages the check shows, not for every
// page of a site with two languages, whose index it would otherwise build through them at every check.
func TestTheCheckAsksForTheDraftsOfThePagesItShowsOnly(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/index.yaml":    []byte("type: page\ntitle: Home\nfields:\n  body: Welcome.\n"),
		"/sites/demo/de/index.yaml": []byte("type: page\ntitle: Start\ntranslation_of: ref:/\n"),
	}
	for i := range 40 {
		files[fmt.Sprintf("/sites/demo/posts/post-%d.yaml", i)] = fmt.Appendf(nil, "type: page\ntitle: Post %d\n", i)
		files[fmt.Sprintf("/sites/demo/de/posts/post-%d.yaml", i)] = fmt.Appendf(nil,
			"type: page\ntitle: Beitrag %d\ntranslation_of: ref:/posts/post-%d\n", i, i)
	}
	saved := resource.NewMem(files)
	registry, err := site.NewRegistry([]site.Site{
		{Name: "demo", Root: "/sites/demo", Languages: []string{"en", "de"}, Default: true},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	themes, err := theme.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	renderer := render.New(themes, nil, nil)
	renderer.Translations = &translation.Cache{}
	pageModel, err := model.Parse("/sites/demo/index.yaml", files["/sites/demo/index.yaml"])
	if err != nil {
		t.Fatal(err)
	}
	for check := range 2 { // the second one with the index of the translations built
		drafts := &countedDrafts{}
		overlay := &draft.Overlay{Driver: saved, Drafts: drafts, User: "ann"}
		report, err := a11y.Page(t.Context(), renderer, saved, overlay, registry.Sites()[0], pageModel, time.Now(),
			a11y.Options{})
		if err != nil || report == nil {
			t.Fatalf("check %d: %v %v", check, report, err)
		}
		if asked := drafts.asked.Load(); asked > 5 {
			t.Fatalf("check %d asked for %d drafts, of a site of %d pages", check, asked, len(files))
		}
	}
}
