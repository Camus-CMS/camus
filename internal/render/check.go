package render

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// PageToCheck renders a page in its full view as visitors get it at the time at, with its fields and content elements
// marked (see MarkFields), for the accessibility check (package a11y). src is what the render reads the pages and files
// from: the working tree, or the working tree with the drafts of an editor, as they see their pages while editing them.
// saved is what it reads the theme, the settings of the site and the index of the translations from, as the preview of
// the editor does (see pipeline/render.go): the store as saved, which knows the versions of its files and so reads none
// it read before, where the drafts of an editor know none (an index taken through them read every page of the site,
// and asked for its draft, at every check). Every page and file is there, as on the editorial server; a form is shown
// as a visitor opens it. The HTML is nil where the page has none of its own to check: a type that a program answers (a
// redirect, a feed), an error, an address the site does not have.
func (r *Renderer) PageToCheck(
	ctx context.Context, saved, src resource.Driver, contentSite *site.Site, pageModel *model.Model, at time.Time,
) ([]byte, error) {
	publicPath, ok := contentSite.PublicPath(pageModel.Path)
	if !ok {
		return nil, nil
	}
	env, err := r.NewEnv(ctx, saved, contentSite)
	if err != nil {
		return nil, err
	}
	env.Source = src
	index, err := r.Translations.Index(ctx, saved, contentSite)
	if err != nil {
		return nil, err
	}
	env.SetTranslations(index)
	shown := env.SetPage(pageModel)
	env.SetRequest(at, publicPath, 1)
	env.SetSearch(SearchRequest{Source: src}) // the form of the search, never what it finds
	env.SetHost("")
	env.renderForRelease() // what a plugin answers is not asked for: it is not the page's to fix
	if pageModel.Type == TypeForm {
		// the form as a visitor opens it, with its fields
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, publicPath, nil)
		if err != nil {
			return nil, err
		}
		env.SetFormRequest(request)
	}
	env.MarkFields()
	h := r.Lookup(env, "full", shown)
	if _, ok := h.(TemplateHandler); !ok {
		return nil, nil
	}
	out, err := h.Handle(env, "full", shown)
	if err != nil || out.Status != http.StatusOK || !strings.HasPrefix(out.ContentType, "text/html") {
		return nil, nil //nolint:nilerr // a page that cannot be rendered says so when it is opened
	}
	return out.Body, nil
}
