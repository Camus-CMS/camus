package render

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// The structured data (schema.org, JSON-LD) Head writes for every page, so that search engines read what a page is
// without a theme having to say it: below the home page the trail to it (BreadcrumbList), for an article the article
// (Article: headline, description, when it appeared, its author, its image, who publishes it), and on the home page of
// a language the site (WebSite) and who publishes it (Organization: the name of the site, its address, its logo), for a
// venue the place (Place: its name, postal address, coordinates).
// They name absolute addresses, so they need the base_url of the site. A theme adds what is its own beside it, such as
// an event (EventLD).

// structuredData is the script of the structured data of a page at its public address, published by name with the logo
// (a reference to an image; "" for none); "" where there is nothing to say.
func (e *Env) structuredData(pageModel *model.Model, publicPath, name, logo string) string {
	address := e.absPath(publicPath)
	if address == "" {
		return ""
	}
	lang := e.Site.LanguageOf(publicPath)
	home := e.absPath("/")
	publisher := map[string]any{"@type": "Organization", "@id": home + "#organization", "name": name, "url": home}
	if sitePath, _, ok := e.mediaRef(logo); ok {
		publisher["logo"] = e.absPath(sitePath)
	}
	var graph []any
	homePage, article := publicPath == e.Site.LanguageRoot(lang), pageModel.Type == "article"
	if homePage {
		graph = append(graph, map[string]any{
			"@type": "WebSite", "@id": address + "#website", "url": address, "name": name, "inLanguage": lang,
			"publisher": map[string]any{"@id": publisher["@id"]},
		})
	} else if trail := e.trail(pageModel, address); trail != nil {
		graph = append(graph, trail)
	}
	if article {
		graph = append(graph, e.article(pageModel, address, lang, publisher["@id"]))
	}
	if pageModel.Type == venueType {
		if place := e.placeLD(pageModel); place != nil {
			graph = append(graph, place)
		}
	}
	if homePage || article {
		graph = append(graph, publisher)
	}
	if len(graph) == 0 {
		return ""
	}
	data, err := json.Marshal(map[string]any{"@context": "https://schema.org", "@graph": graph})
	if err != nil {
		return ""
	}
	return `<script type="application/ld+json">` + string(data) + `</script>` // json.Marshal escapes <, > and &
}

// trail is the BreadcrumbList of a page: the pages above it (see Ancestors), from the home page, and itself; nil for a
// page without any above it.
func (e *Env) trail(pageModel *model.Model, address string) map[string]any {
	above, err := e.Ancestors(pageModel)
	if err != nil || len(above) == 0 {
		return nil
	}
	var items []any
	add := func(title, address string) {
		items = append(items, map[string]any{
			"@type": "ListItem", "position": len(items) + 1, "name": title, "item": address,
		})
	}
	for _, page := range above {
		if publicPath, ok := e.Site.PublicPath(page.Path); ok {
			add(page.Title, e.absPath(publicPath))
		}
	}
	add(pageModel.Title, address)
	return map[string]any{"@type": "BreadcrumbList", "itemListElement": items}
}

// article is the Article of a page of that type.
func (e *Env) article(pageModel *model.Model, address, lang string, publisher any) map[string]any {
	article := map[string]any{
		"@type": "Article", "@id": address + "#article", "headline": pageModel.Title, "url": address,
		"mainEntityOfPage": address, "inLanguage": lang, "publisher": map[string]any{"@id": publisher},
	}
	if description := Description(pageModel); description != "" {
		article["description"] = description
	}
	if published, dateOnly, ok := model.ParseTime(pageModel.Meta["date"], e.Site.Location()); ok {
		if dateOnly {
			article["datePublished"] = published.Format(time.DateOnly)
		} else {
			article["datePublished"] = published.Format(time.RFC3339)
		}
	}
	if author, ok := pageModel.Meta["author"].(string); ok && strings.TrimSpace(author) != "" {
		article["author"] = map[string]any{"@type": "Person", "name": strings.TrimSpace(author)}
	}
	if image, _ := e.shareImage(pageModel.Fields["image"], false); image != "" {
		article["image"] = image
	}
	return article
}
