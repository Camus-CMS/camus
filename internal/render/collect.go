package render

import (
	"context"
	"time"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// maxListPages is how many pages of a list Collect renders at most.
const maxListPages = 1000

// Collect renders every page of the site in src, one after another, and names every image variant the pages put into
// an address to use: the variants of their srcset, of every format of their <picture> and every ratio the templates
// ask for, and for an address without a format each one a browser may get (see media.Variants.AutoFormats). That is
// what a release takes along (see publish.Release.Variants). It renders the full view of a page, every page of a list
// and the feed of an overview; the output itself is thrown away. Of a page covered says the renders of the HTML named
// already (see SiteHTML.Covered; nil: none) it renders only the feed. It returns the number of renders; it stops when
// ctx ends.
func (r *Renderer) Collect(
	ctx context.Context, src resource.Driver, contentSite *site.Site, now time.Time,
	covered func(resourcePath string) bool, use func(full, version string, spec media.Spec),
) (int, error) {
	if !r.variants.Enabled() {
		return 0, nil
	}
	walker, err := r.NewEnv(ctx, src, contentSite)
	if err != nil {
		return 0, err
	}
	rendered := 0
	render := func(pageModel *model.Model, publicPath, view string, page int) (pages int, ok bool) {
		env, err := r.NewEnv(ctx, src, contentSite)
		if err != nil {
			return 0, false
		}
		env.SetRequest(now, publicPath, page)
		env.renderForRelease()
		env.useVariant = use
		shown := env.SetPage(pageModel)
		if h := r.Lookup(env, view, shown); h != nil {
			_, _ = h.Handle(env, view, shown) // a page that cannot be rendered names no variants
			rendered++
		}
		return *env.listPages, true
	}
	err = walker.walkPages(contentSite.Root, func(pageModel *model.Model) bool {
		if ctx.Err() != nil {
			return false
		}
		publicPath, ok := contentSite.PublicPath(pageModel.Path)
		if !ok {
			return true
		}
		ok = true
		if covered == nil || !covered(pageModel.Path) {
			var pages int
			pages, ok = render(pageModel, publicPath, "full", 1)
			for page := 2; ok && page <= min(pages, maxListPages) && ctx.Err() == nil; page++ {
				_, ok = render(pageModel, publicPath, "full", page)
			}
		}
		if ok && walker.hasFeed(pageModel) {
			_, ok = render(pageModel, publicPath, "rss", 1)
		}
		return ok
	})
	if err == nil {
		err = ctx.Err()
	}
	return rendered, err
}
