package render

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"strings"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/schema"
)

// APIHandler delivers the model as JSON (headless).
type APIHandler struct{}

// Name names the handler in logs.
func (APIHandler) Name() string { return "api" }

// Match takes the view "api" of every model.
func (APIHandler) Match(_ *Env, view string, _ *model.Model) bool {
	return view == "api"
}

// Handle writes the model as JSON, without the content elements that are not shown now (see Env.withoutHidden) and the
// fields kept on the server (see Env.withoutPrivate). An
// overview delivers its entries right away, as its page shows them and as the query of the pages delivers pages (see
// queryItem): an article overview the articles of the page of ?page=, an event overview its events, each date of a
// recurring one on its own, also narrowed as visitors narrow it where it offers them that (see EventFilter); with them
// which page that is, how many pages there are, and how many entries in all.
func (APIHandler) Handle(env *Env, _ string, pageModel *model.Model) (*Output, error) {
	pub, _ := env.Site.PublicPath(pageModel.Path)
	doc := map[string]any{
		"url":    env.href(pub),
		"type":   pageModel.Type,
		"title":  pageModel.Title,
		"meta":   pageModel.Meta,
		"fields": env.withoutHidden(env.withoutPrivate(pageModel.Type, pageModel.Fields)),
	}
	if err := env.overviewItems(pageModel, doc); err != nil {
		return nil, err
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("marshal %s: %w", pageModel.Path, err)
	}
	return &Output{Status: 200, ContentType: "application/json; charset=utf-8", Body: b}, nil
}

// overviewItems adds the entries of an overview to its JSON (see APIHandler.Handle), with the same options its
// templates give the lists (see the views event-list.full and article-list.full of the built-in theme).
func (e *Env) overviewItems(pageModel *model.Model, doc map[string]any) error {
	items := []queryItem{}
	var paging Paging
	switch pageModel.Type {
	case "article-list":
		source, ok := pageModel.Fields["source"].(string)
		if !ok {
			return nil
		}
		pg, err := e.ArticlePage(map[string]any{"source": source, "per_page": pageModel.Fields["per_page"]})
		if err != nil {
			return err
		}
		for _, article := range pg.Items {
			items = append(items, e.itemOf(article, nil))
		}
		paging = pg.Paging
	case "event-list":
		pg, err := e.Events(map[string]any{
			"source":   optText(pageModel.Fields, "source", "/events"),
			"phase":    optText(pageModel.Fields, "phase", "upcoming"),
			"per_page": optInt(pageModel.Fields, "per_page", 10),
			"filter":   pageModel.Fields["filter"] == true,
		})
		if err != nil {
			return err
		}
		for _, event := range pg.Items {
			items = append(items, e.itemOf(event.Model, event))
		}
		paging = pg.Paging
	default:
		return nil
	}
	doc["items"] = items
	doc["page"], doc["pages"], doc["total"] = paging.Page, paging.Pages, paging.Total
	return nil
}

// RedirectType is the type of the pages that send whoever opens them on to another address (fields.target, with the
// status fields.status), or say that what was there is gone (status 410, see Gone); with fields.below, every address
// below theirs that leads to nothing does the same (see Env.SetBelow).
const RedirectType = "redirect"

// Gone says whether a page is a redirect that says what was at its address is gone for good (status 410): the
// pipeline answers it with the not-found page of the site, with 410.
func Gone(pageModel *model.Model) bool {
	return pageModel.Type == RedirectType && toInt(pageModel.Fields["status"]) == http.StatusGone
}

// RedirectHandler renders models of the type "redirect" (fields.target, fields.status).
type RedirectHandler struct{}

// Name names the handler in logs.
func (RedirectHandler) Name() string { return "redirect" }

// Match takes the view "full" of models of the type "redirect".
func (RedirectHandler) Match(_ *Env, view string, pageModel *model.Model) bool {
	return view == "full" && pageModel.Type == RedirectType
}

// Handle answers with a redirect to fields.target, with the status fields.status; for an address below that of the
// redirect (see Env.SetBelow), to the same place below the target.
func (RedirectHandler) Handle(env *Env, _ string, pageModel *model.Model) (*Output, error) {
	target, _ := pageModel.Fields["target"].(string)
	if target == "" {
		return nil, fmt.Errorf("redirect %s: fields.target missing", pageModel.Path)
	}
	loc := target
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		loc = env.URL(target)
		if loc == "" {
			return nil, fmt.Errorf("redirect %s: target %q does not exist", pageModel.Path, target)
		}
	}
	if env.below != "" {
		loc = withBelow(loc, env.below)
	}
	status := toInt(pageModel.Fields["status"])
	if status < 300 || status > 399 {
		status = 302
	}
	return &Output{
		Status:      status,
		ContentType: "text/plain; charset=utf-8",
		Headers:     map[string]string{"Location": loc},
	}, nil
}

// withBelow is the address loc with the rest of an address below that of a redirect after its path, before a query
// and an anchor it has: /new?x=1 and /a/b give /new/a/b?x=1.
func withBelow(loc, rest string) string {
	cut := len(loc)
	if i := strings.IndexAny(loc, "?#"); i >= 0 {
		cut = i
	}
	return strings.TrimSuffix(loc[:cut], "/") + rest + loc[cut:]
}

func toInt(value any) int {
	switch value := value.(type) {
	case int:
		return value
	case int64:
		return int(value)
	case uint64:
		return int(min(value, math.MaxInt))
	case float64:
		return int(value)
	}
	return 0
}

// withoutHidden is a copy of value without the content elements that are not shown now (see schema.ElementShown),
// wherever they lie: in an area, a column, an entry of a list or an object. What it shows is to be rendered again when
// that changes, as a page is.
func (e *Env) withoutHidden(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, inner := range typed {
			out[key] = e.withoutHidden(inner)
		}
		return out
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			if element, ok := item.(map[string]any); ok && schema.ElementTimed(element) {
				shown, next := schema.ElementShown(element, e.clock(), e.Site.Location())
				if !next.IsZero() {
					e.bound(next)
				}
				if !shown {
					continue
				}
			}
			out = append(out, e.withoutHidden(item))
		}
		return out
	}
	return value
}

// withoutPrivate is a copy of the fields of a page of a type without those that stay on the server (see
// schema.FieldDef.Private), in its lists, objects and content elements too: what the JSON of a page and the query of
// the pages give of it.
func (e *Env) withoutPrivate(typeName string, fields map[string]any) map[string]any {
	registry := e.registry()
	def, ok := registry.Type(typeName)
	if !ok {
		return fields
	}
	return withoutPrivate(def.Fields, fields, registry.Elements())
}

func withoutPrivate(defs []schema.FieldDef, values map[string]any, elements map[string]schema.TypeDef) map[string]any {
	if values == nil {
		return nil
	}
	out := maps.Clone(values)
	each := func(value any, defsOf func(entry map[string]any) []schema.FieldDef) any {
		items, ok := value.([]any)
		if !ok {
			return value
		}
		kept := make([]any, len(items))
		for i, item := range items {
			kept[i] = item
			if entry, ok := item.(map[string]any); ok {
				kept[i] = withoutPrivate(defsOf(entry), entry, elements)
			}
		}
		return kept
	}
	for _, field := range defs {
		value, has := out[field.Name]
		switch {
		case !has:
		case field.Private:
			delete(out, field.Name)
		case field.Type == "object":
			if inner, ok := value.(map[string]any); ok {
				out[field.Name] = withoutPrivate(field.Fields, inner, elements)
			}
		case field.Type == "list":
			out[field.Name] = each(value, func(map[string]any) []schema.FieldDef { return field.Fields })
		case field.Type == "elements":
			out[field.Name] = each(value, func(element map[string]any) []schema.FieldDef {
				kind, _ := element["type"].(string)
				return elements[kind].Fields
			})
		}
	}
	return out
}
