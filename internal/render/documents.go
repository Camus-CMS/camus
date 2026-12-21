package render

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/buildinfo"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/search"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// DocumentsVersion names how Documents reads a page: the version of Camus, as a new one may read a page differently
// (see publish.SearchPages).
func (*Renderer) DocumentsVersion() string { return buildinfo.Version() }

// Documents returns what the search knows of the pages of a site in src (see package search): of every page with an
// address, as it shows itself (a translation with the fields it shares with its original), its title, its description
// (see Description, whole), its keywords (the fields of type tags, the author) and its running text (the fields of
// type text, textarea and blocks of its type and of its content elements, without their marks; not its inherited
// areas, which other pages show as well). What the search of the site does not show is marked Unlisted: a redirect, a
// page with meta.noindex, a search page. Hidden files and folders ("_", ".") are left out, as the not-found page is.
// After the pages come the files whose text the search reads (see fileDocuments).
func (r *Renderer) Documents(
	ctx context.Context, src resource.Driver, contentSite *site.Site,
) ([]search.Document, error) {
	env, err := r.NewEnv(ctx, src, contentSite)
	if err != nil {
		return nil, err
	}
	docs := []search.Document{}
	seen := map[string]bool{}
	err = env.walkPages(contentSite.Root, func(pageModel *model.Model) bool {
		if ctx.Err() != nil {
			return false
		}
		publicPath, ok := contentSite.PublicPath(pageModel.Path)
		if !ok || seen[publicPath] { // a folder page a page of the same name shadows is not reachable
			return true
		}
		seen[publicPath] = true
		docs = append(docs, env.document(pageModel, publicPath))
		return true
	})
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = r.fileDocuments(ctx, src, contentSite, contentSite.Root, &docs)
	}
	return docs, err
}

// document is what the search knows of a page (see Documents).
func (e *Env) document(pageModel *model.Model, publicPath string) search.Document {
	shown := e.SetPage(pageModel)
	doc := search.Document{
		Path: pageModel.Path, URL: publicPath, Lang: e.language(), Type: shown.Type, Title: shown.Title,
		Description: summary(shown), Date: dateOf(shown),
		Unlisted: shown.Type == "redirect" || shown.Type == search.TypeSearch || NoIndex(shown),
	}
	registry := e.registry()
	words := &searchWords{description: doc.Description, elementDefs: registry.Elements(), patterns: e.patternOf}
	if def, ok := registry.Type(shown.Type); ok {
		words.fields(def.Fields, shown.Fields)
	}
	for _, area := range registry.Areas(shown.Type) {
		if !area.Inherit {
			words.elements(shown.Fields[area.Name], 0)
		}
	}
	for _, field := range registry.Meta(shown.Type) {
		if field.Name == "author" || field.Type == "tags" {
			words.keyword(shown.Meta[field.Name])
		}
	}
	doc.Keywords = strings.Join(words.keywords, ", ")
	doc.Text = strings.Join(words.text, "\n")
	return doc
}

// searchWords collects the words of a page for the search.
type searchWords struct {
	description string // the description of the page, which is not taken again from the field it comes from
	elementDefs map[string]schema.TypeDef
	// patterns finds the pattern the element "pattern" shows, whose text is the page's (see Env.Pattern); inPattern
	// says that the elements of one are being read, which show no other.
	patterns  func(target any) *model.Model
	inPattern bool
	keywords  []string
	text      []string
}

// fields takes the text of the fields of a type, or of a content element, but of those whose condition the values do
// not meet, which the page does not show (see schema.FieldDef.Shown), and of those kept on the server (see
// schema.FieldDef.Private).
func (w *searchWords) fields(defs []schema.FieldDef, values map[string]any) {
	for _, field := range defs {
		if field.Private || !field.Shown(values) {
			continue
		}
		value := values[field.Name]
		switch field.Type {
		case "text", "textarea":
			if text, ok := value.(string); ok && isProse(text) && strings.TrimSpace(text) != w.description {
				w.text = append(w.text, strings.TrimSpace(text))
			}
		case "blocks":
			if text := theme.PlainText(value); text != "" && text != w.description {
				w.text = append(w.text, text)
			}
		case "tags":
			w.keyword(value)
		case "date-notes":
			notes, _ := model.ParseDateNotes(value)
			for _, day := range model.NotedDays(notes) {
				w.text = append(w.text, notes[day])
			}
		case "list": // the words of every entry
			entries, _ := value.([]any)
			for _, entry := range entries {
				if values, ok := entry.(map[string]any); ok {
					w.nested(field.Fields, values)
				}
			}
		case "object": // the words of its fields
			if values, ok := value.(map[string]any); ok {
				w.nested(field.Fields, values)
			}
		}
	}
}

// nested takes the text of the fields of an entry of a list or of an object, the content elements in it included
// (those of the areas of a page the search takes as areas, see document).
func (w *searchWords) nested(defs []schema.FieldDef, values map[string]any) {
	w.fields(defs, values)
	for _, field := range defs {
		if field.Type == "elements" && field.Shown(values) {
			w.elements(values[field.Name], 0)
		}
	}
}

// isProse says whether the value of a text field is text, not an address or a path (the folder of a list).
func isProse(text string) bool {
	text = strings.TrimSpace(text)
	return text != "" && !strings.HasPrefix(text, "/") && !strings.HasPrefix(text, "ref:") &&
		!strings.HasPrefix(text, model.LibPrefix) && !strings.Contains(text, "://")
}

// keyword takes a keyword: a text, or a list of them (tags).
func (w *searchWords) keyword(value any) {
	switch typed := value.(type) {
	case string:
		if text := strings.TrimSpace(typed); text != "" {
			w.keywords = append(w.keywords, text)
		}
	case []any:
		for _, item := range typed {
			w.keyword(item)
		}
	}
}

// elements takes the text of a list of content elements, of the elements in their columns and of those of the patterns
// they show; not that of an element shown at some times only (see schema.ElementTimed), which the search would find
// before or after its time.
func (w *searchWords) elements(list any, depth int) {
	items, _ := list.([]any)
	if depth >= schema.MaxElementDepth {
		return
	}
	for _, item := range items {
		element, ok := item.(map[string]any)
		if !ok || schema.ElementTimed(element) {
			continue
		}
		kind, _ := element["type"].(string)
		if def, ok := w.elementDefs[kind]; ok {
			// the settings of its display (an anchor) are no text of it
			w.fields(slices.DeleteFunc(slices.Clone(def.Fields), func(field schema.FieldDef) bool {
				return field.Group == "display"
			}), element)
		}
		if kind == schema.PatternType && w.patterns != nil && !w.inPattern {
			if pattern := w.patterns(element["pattern"]); pattern != nil {
				w.inPattern = true
				w.elements(pattern.Fields["elements"], depth+1)
				w.inPattern = false
			}
		}
		columns, _ := element["columns"].([]any)
		for _, column := range columns {
			if inner, ok := column.(map[string]any); ok {
				w.elements(inner["elements"], depth+1)
			}
		}
	}
}

// dateOf is the day a page is about: the start of an event, else its date ("" for none).
func dateOf(pageModel *model.Model) string {
	for _, value := range []any{pageModel.Fields["start"], pageModel.Meta["date"]} {
		switch typed := value.(type) {
		case time.Time:
			return typed.Format(time.DateOnly)
		case string:
			if day, _, _ := strings.Cut(strings.TrimSpace(typed), "T"); len(day) == len(time.DateOnly) {
				if _, err := time.Parse(time.DateOnly, day); err == nil {
					return day
				}
			}
		}
	}
	return ""
}
