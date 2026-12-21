package render

import (
	"bytes"
	"fmt"
	"html"
	"html/template"
	"log/slog"
	"regexp"
	"strconv"
	"strings"

	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// Content elements (see package theme for the idea): a page holds lists of them in its areas ("fields.elements", and
// what its type adds, such as "fields.sidebar"; see area.go) and its template renders such a list with Env.Elements.
// Each element is rendered by the template "element-<type>.gohtml" of the theme, or of the built-in theme when the
// theme has none. Containers such as "columns" render their own list of elements by calling Env.Elements again.

// ElementData is what an element template receives as its data (as ".").
type ElementData struct {
	Env      *Env
	Element  map[string]any // the element as written in the page: .Element.type, .Element.limit, ...
	Path     string         // field path of the element in the page ("fields.elements.2"), for the editing markers
	Index    int            // position in its list
	Site     *site.Site
	Settings map[string]any
	Config   map[string]any
	Theme    *theme.Manifest
}

// ColumnSpec is one column of the element "columns": its share of the width, the width at which it wraps, and its
// elements.
type ColumnSpec struct {
	Weight   int // relative width ("2:1": 2 and 1); used as flex-grow
	Basis    int // flex-basis in rem: Weight * 11, so a column wraps below the width it needs
	Elements any // the elements inside this column (a list, or nil)
}

var (
	elementPath = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)
	elementType = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
)

// Elements renders a list of content elements. basePath is the field path of the list ("fields.elements"), from which
// each element derives its own path for the editing markers. Elements of an unknown type are left out (shown as a note
// while editing), and an element whose template fails is skipped and logged, like a broken embedded page: one bad
// element must not take the page down.
//
// list can also be an Area (see Env.Area): the elements a page shows of an area, its own and those it inherits. Its own
// get their paths in its own list; an inherited one belongs to another page, so it is rendered without editing markers,
// and while editing it is wrapped in a mark that says where it comes from (see areaElement).
func (e *Env) Elements(list any, basePath string) (template.HTML, error) {
	if e.elementDepth > schema.MaxElementDepth {
		return "", nil // columns inside columns inside ...: stop
	}
	e.elementDepth++
	defer func() { e.elementDepth-- }()

	var out bytes.Buffer
	if area, ok := list.(Area); ok {
		for _, entry := range area {
			out.WriteString(e.areaElement(entry, basePath))
		}
		//nolint:gosec // G203: the output comes from html/template, already escaped
		return template.HTML(out.String()), nil
	}
	items, _ := list.([]any)
	if len(items) > schema.MaxElementsPerList {
		items = items[:schema.MaxElementsPerList]
	}
	for index, item := range items {
		if element, ok := item.(map[string]any); ok {
			out.WriteString(e.element(element, fmt.Sprintf("%s.%d", basePath, index), index))
		}
	}
	return template.HTML(out.String()), nil //nolint:gosec // G203: the output comes from html/template, already escaped
}

// Gallery shows images that are no content element, such as the more images of an event (its field images), as the
// content element "gallery" of the theme shows its images (the view of the theme, else the built-in one): for a theme
// that has no view of its own for them, a slideshow, say. They come without the marks of direct editing, since they are
// no element of the page; the form changes them. Nothing without images.
//
//	{{.Env.Gallery .Model.Fields.images}}
func (e *Env) Gallery(images any) template.HTML {
	list, _ := images.([]any)
	if len(list) == 0 {
		return ""
	}
	plain := *e
	plain.Edit, plain.marks = false, false
	//nolint:gosec // G203: the output comes from html/template, already escaped
	return template.HTML(plain.element(map[string]any{"type": "gallery", "images": list}, "fields.images", -1))
}

// element renders one element with the template of its type; path is its field path, index its position in its list.
// An element is left out while it is not shown (see schema.ElementShown), but where the page is edited, and the page is
// to be rendered again when that changes. The first element with a background or an anchor brings the rules of its
// display (see ElementAttrs).
func (e *Env) element(element map[string]any, path string, index int) string {
	typ, _ := element["type"].(string)
	shown, next := schema.ElementShown(element, e.clock(), e.Site.Location())
	if !next.IsZero() {
		e.bound(next)
	}
	if !shown && !e.Edit {
		return ""
	}
	tpl := theme.ElementView(e.Theme, e.Extensions, typ)
	if tpl == nil {
		if !e.Edit {
			return ""
		}
		return fmt.Sprintf(
			`<div class="el el-unknown"%s>%s</div>`,
			e.ElementAttrs(path, "unknown"),
			html.EscapeString(e.T("Unknown element “{type}”", "type", typ)),
		)
	}
	data := ElementData{
		Env:      e,
		Element:  element,
		Path:     path,
		Index:    index,
		Site:     e.Site,
		Settings: e.Settings,
		Config:   e.Theme.Manifest.Config,
		Theme:    e.Theme.Manifest,
	}
	if e.rendering == nil {
		e.rendering = map[string]map[string]any{}
	}
	e.rendering[path] = element
	defer delete(e.rendering, path)
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		slog.Warn(
			"element could not be rendered and was left out",
			"site", e.Site.Name,
			"path", path,
			"type", typ,
			"err", err,
		)
		return ""
	}
	if (displayBackgrounds[fmt.Sprint(element["background"])] || anchorOf(element, typ) != "") && e.Once("display") {
		return displayStyle + buf.String()
	}
	return buf.String()
}

// The settings of the display of an element (see schema.ElementDisplay): an anchor becomes its id, a background the
// attribute data-el-background, whose rules (displayStyle) the page gets with the first element that has one. They
// are of the lowest weight (:where), so that a theme sets them otherwise with rules of its own.
var (
	anchorPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	displayBackgrounds = map[string]bool{"muted": true, "accent": true, "framed": true}
)

const displayStyle = `<style>:where([data-el-background]){padding:1.25rem 1.5rem;border-radius:8px}` +
	`:where([data-el-background])>:last-child{margin-bottom:0}` +
	`:where([data-el-background=muted]){background:rgb(127 127 127 / .1)}` +
	`:where([data-el-background=accent]){background:color-mix(in srgb,var(--accent-text,#1d5fa8) 12%,transparent)}` +
	`:where([data-el-background=framed]){border:1px solid color-mix(in srgb,currentColor 30%,transparent)}` +
	`:where(.el[id]){scroll-margin-top:5rem}</style>`

// anchorOf is the anchor of an element, where it has one that is right and its type has none of its own.
func anchorOf(element map[string]any, typ string) string {
	anchor, _ := element["anchor"].(string)
	if !anchorPattern.MatchString(anchor) || schema.ElementHasAnchor(typ) {
		return ""
	}
	return anchor
}

// displayAttrs are the attributes of the settings of the display of the element being rendered at path (see
// ElementAttrs): its anchor as its id, its background, and where the page is edited, the times it is shown at, and
// whether it is not now.
func (e *Env) displayAttrs(path, typ string) string {
	element := e.rendering[path]
	if element == nil {
		return ""
	}
	var out strings.Builder
	if anchor := anchorOf(element, typ); anchor != "" {
		out.WriteString(` id="` + anchor + `"`)
	}
	if background := fmt.Sprint(element["background"]); displayBackgrounds[background] {
		out.WriteString(` data-el-background="` + background + `"`)
	}
	if e.Edit && schema.ElementTimed(element) {
		out.WriteString(` data-camus-timed="` + html.EscapeString(e.shownTimes(element)) + `"`)
		if shown, _ := schema.ElementShown(element, e.clock(), e.Site.Location()); !shown {
			out.WriteString(` data-camus-off=""`)
		}
	}
	return out.String()
}

// shownTimes says in the language of the page when an element is shown (see schema.ElementShown), for the editor.
func (e *Env) shownTimes(element map[string]any) string {
	when := func(value any) string { return e.Fmt("medium", value) + ", " + e.Fmt("time", value) }
	from, until := element["shown_from"], element["shown_until"]
	switch {
	case !isEmptyValue(from) && !isEmptyValue(until):
		return e.T("Shown from {from} until {until}", "from", when(from), "until", when(until))
	case !isEmptyValue(from):
		return e.T("Shown from {from}", "from", when(from))
	}
	return e.T("Shown until {until}", "until", when(until))
}

// ElementAttrs returns the attributes that mark an element for direct editing (its field path and type). Outside
// editing mode it returns none of them, so the delivered HTML does not change. In a translation the path is the
// element's place in its own file, and an element of an entry the translation does not have the texts of yet, which
// shows the original's, carries no mark (see ownPath).
//
// Before them come the attributes of the settings of its display (see displayAttrs), on every page.
func (e *Env) ElementAttrs(path, typ string) template.HTMLAttr {
	display := e.displayAttrs(path, typ)
	if !(e.Edit || e.marks) || !elementPath.MatchString(path) || !elementType.MatchString(typ) {
		return template.HTMLAttr(display) //nolint:gosec // G203: an anchor that matches anchorPattern, escaped texts
	}
	own, editable := e.ownElementPath(path)
	if !editable {
		return template.HTMLAttr(display) //nolint:gosec // G203: as above
	}
	//nolint:gosec // G203: path and type match elementPath and elementType, the display as above
	return template.HTMLAttr(display + ` data-camus-element="` + own + `" data-camus-element-type="` + typ + `"`)
}

// ownElementPath is where a list of elements or an element of the page being rendered lies in its own file, and
// whether it does (see ownPath): in a translation one in an entry of a list may lie at another place, or not there
// yet, the entry showing the elements of the original, which the translation cannot change. The areas of the page and
// their columns are where they are shown.
func (e *Env) ownElementPath(path string) (string, bool) {
	parts := strings.SplitN(path, ".", 3)
	if len(parts) < 3 || parts[0] != "fields" || e.ownPage == nil || e.shownPage == nil {
		return path, true
	}
	if _, isList := e.entryLists[parts[1]]; !isList {
		return path, true
	}
	own, editable := e.ownPath(path)
	theirs := isEmptyValue(valueAt(e.shownPage.Fields, path))
	if !editable || isEmptyValue(valueAt(e.ownPage.Fields, own)) != theirs {
		return path, false
	}
	return own, true
}

// valueAt is the value at a field path ("fields.members.2.more") in the fields of a page; nil where there is none.
func valueAt(fields map[string]any, path string) any {
	var node any = fields
	for _, step := range strings.Split(strings.TrimPrefix(path, "fields."), ".") {
		switch value := node.(type) {
		case map[string]any:
			node = value[step]
		case []any:
			index, err := strconv.Atoi(step)
			if err != nil || index < 0 || index >= len(value) {
				return nil
			}
			node = value[index]
		default:
			return nil
		}
	}
	return node
}

// ElementList marks the container of a list of elements (an area of the page, or one column), so that the editor can
// insert elements into it, also when the list is empty; for an area the page inherits it says so (see areaMark).
// Outside editing mode it returns nothing.
func (e *Env) ElementList(path string) template.HTMLAttr {
	if !e.Edit || !elementPath.MatchString(path) {
		return ""
	}
	own, editable := e.ownElementPath(path)
	if !editable {
		return ""
	}
	//nolint:gosec // G203: the path matches elementPath
	return template.HTMLAttr(` data-camus-elements="`+own+`"`) + e.areaMark(path)
}

// Columns returns the columns of an element "columns": one entry per number in its layout, so a page that has too few
// columns stored still renders every column.
func (e *Env) Columns(element map[string]any) []ColumnSpec {
	layout, _ := element["layout"].(string)
	stored, _ := element["columns"].([]any)
	var specs []ColumnSpec
	for index, weight := range schema.ColumnWeights(layout) {
		spec := ColumnSpec{Weight: weight, Basis: weight * 11}
		if index < len(stored) {
			if column, ok := stored[index].(map[string]any); ok {
				spec.Elements = column["elements"]
			}
		}
		specs = append(specs, spec)
	}
	return specs
}

// RenderAny embeds a page in the first of the given views that the theme has ("card", then "teaser"). That way an
// element renders nicely in a theme with cards and still works in a theme without.
func (e *Env) RenderAny(target any, views ...string) (template.HTML, error) {
	for _, view := range views {
		out, err := e.Render(target, view)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(string(out)) != "" {
			return out, nil
		}
	}
	return "", nil
}
