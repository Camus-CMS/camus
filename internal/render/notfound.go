package render

import (
	"path"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/site"
)

// NotFoundFile is the page a site shows for an address it does not have, in its root: a hidden page like any other
// (type page, or any type the site has), which editors write and publish. It is never served at an address of its own.
// A further language has its own in its folder, a translation of it (see package translation).
const NotFoundFile = "_404.yaml"

// NotFoundPage is the page a site shows for an address it does not have when it has no NotFoundFile of its own: a short
// text with a link to the home page, in the language of resourcePath, the not-found page it stands in for (the one in
// the root, or that of a further language). Its texts are translated in core.yaml.
func NotFoundPage(packs *langpack.Set, contentSite *site.Site, resourcePath string) *model.Model {
	lang := contentSite.Language()
	if rel, ok := contentSite.Rel(resourcePath); ok {
		lang = contentSite.LanguageOf(rel)
	}
	return &model.Model{
		Path:  resourcePath,
		Type:  "page",
		Title: packs.String(lang, langpack.Site, "Page not found"),
		Fields: map[string]any{
			"body": packs.String(lang, langpack.Site,
				"There is no page at this address. Perhaps it has moved, or the address has a typo.") +
				"\n\n[" + packs.String(lang, langpack.Site, "To the home page") + "](ref:/)",
		},
	}
}

// NotFoundFileOf is the not-found page of the root of a site.
func NotFoundFileOf(contentSite *site.Site) string { return path.Join(contentSite.Root, NotFoundFile) }

// coreText is a text the core shows visitors, in a language: as written (in English), or as the language packs
// translate it (site.yaml).
