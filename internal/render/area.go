package render

import (
	"html"
	"html/template"
	"regexp"
	"strconv"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/schema"
)

// Areas of content elements (see schema.Registry.Areas): a page holds the elements of an area in a field of type
// "elements" ("fields.elements", "fields.sidebar"), and its template shows an area with Env.Area and Env.Elements:
//
//	{{$sidebar := .Env.Area "sidebar"}}
//	{{if or $sidebar .Env.Editing}}
//	  <aside{{.Env.ElementList "fields.sidebar"}}>{{.Env.Elements $sidebar "fields.sidebar"}}</aside>
//	{{end}}
//
// An area that is inherited (schema.FieldDef.Inherit) shows what the nearest page above shows of it (see Env.Parent:
// the page of the folder, the one above, up to the home page of the language), less the elements the page hides, and
// then the page's own. What a page takes of it is in its metadata "inherit" (schema.InheritMeta): per area false
// (nothing) or {hide: [ids]}. A page above passes on what it shows itself, so a section can add to what the home page
// gives and hide some of it for everything below it.

// AreaEntry is one element of an area as a page shows it: one of its own, or one it inherits.
type AreaEntry struct {
	Element map[string]any
	Index   int          // its position in the page's own list; -1 for one it inherits
	From    *model.Model // the page an inherited element belongs to; nil for the page's own
	Hidden  bool         // an inherited element the page hides: only there while editing, so that it can come back
}

// Area is what a page shows of an area, in order (see Env.Area).
type Area []AreaEntry

// maxAreaDepth bounds how many pages above an area is looked for.
const maxAreaDepth = 20

var areaName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

// Area is what the page being rendered shows of the area name: its own elements, and for an area that is inherited
// first those it takes from the pages above. While editing the inherited elements it hides are there too (marked
// Hidden), so that the editor can bring them back.
func (e *Env) Area(name string) (Area, error) {
	if e.shownPage == nil || !areaName.MatchString(name) {
		return nil, nil
	}
	return e.area(e.shownPage, name, e.inherits(e.shownPage.Type, name), e.Edit, 0)
}

// HasArea says whether the type of the page being rendered has the area name (a field of type "elements" of its
// definition, or "elements"): a theme shows an area only where it can be filled, also while it is empty and edited.
//
//	{{if .Env.HasArea "sidebar"}}…{{end}}
func (e *Env) HasArea(name string) bool {
	if e.shownPage == nil {
		return false
	}
	for _, area := range e.registry().Areas(e.shownPage.Type) {
		if area.Name == name {
			return true
		}
	}
	return false
}

// HasField says whether the type of the page being rendered has a field name in its definition: a theme offers an
// empty field for editing only where the type has it (one that an extension gives some types, say).
//
//	{{if .Env.HasField "related"}}…{{end}}
func (e *Env) HasField(name string) bool {
	if e.shownPage == nil {
		return false
	}
	def, _ := e.registry().Type(e.shownPage.Type)
	for _, f := range def.Fields {
		if f.Name == name {
			return true
		}
	}
	return false
}

// inherits says whether the area name of a page of the type is inherited.
func (e *Env) inherits(pageType, name string) bool {
	for _, area := range e.registry().Areas(pageType) {
		if area.Name == name {
			return area.Inherit
		}
	}
	return false
}

// area is what page shows of the area name; inherit: what the pages above show of it comes first (less what page hides,
// which is there marked Hidden where withHidden).
func (e *Env) area(page *model.Model, name string, inherit, withHidden bool, depth int) (Area, error) {
	var out Area
	nothing, hidden := inheritSetting(page, name)
	if inherit && !nothing && depth < maxAreaDepth {
		above, err := e.inherited(page, name, depth)
		if err != nil {
			return nil, err
		}
		for _, entry := range above {
			id, _ := entry.Element["id"].(string)
			entry.Hidden = hidden[id]
			if !entry.Hidden || withHidden {
				out = append(out, entry)
			}
		}
	}
	own, _ := page.Fields[name].([]any)
	for index, item := range own {
		if element, ok := item.(map[string]any); ok && index < schema.MaxElementsPerList {
			out = append(out, AreaEntry{Element: element, Index: index})
		}
	}
	return out, nil
}

// Inherited is what the pages above page pass on of the area name: what the nearest one shows of it, each entry with
// the page it belongs to, whatever page takes of it (the form shows them all, to choose from).
func (e *Env) Inherited(page *model.Model, name string) (Area, error) {
	if !areaName.MatchString(name) {
		return nil, nil
	}
	return e.inherited(page, name, 0)
}

func (e *Env) inherited(page *model.Model, name string, depth int) (Area, error) {
	parent, err := e.Parent(page)
	if err != nil || parent == nil {
		return nil, err
	}
	// a page above passes on what it shows, whatever its type says of the area
	above, err := e.area(parent, name, true, false, depth+1)
	if err != nil {
		return nil, err
	}
	for i := range above {
		above[i].Index = -1
		if above[i].From == nil {
			above[i].From = parent
		}
	}
	return above, nil
}

// inheritSetting reads what page takes of the area name (the metadata "inherit"): nothing, or all but the hidden.
func inheritSetting(page *model.Model, name string) (nothing bool, hidden map[string]bool) {
	hidden = map[string]bool{}
	settings, _ := page.Meta[schema.InheritMeta].(map[string]any)
	switch setting := settings[name].(type) {
	case bool:
		return !setting, hidden
	case map[string]any:
		list, _ := setting["hide"].([]any)
		for _, id := range list {
			if text, ok := id.(string); ok {
				hidden[text] = true
			}
		}
	}
	return false, hidden
}

// areaElement renders one entry of an area: one of the page's own with its path in its list (basePath.index), an
// inherited one without editing markers (its content belongs to another page). While editing an inherited one is
// wrapped in a mark the editor reads: its id, the area, where it comes from (the address, the title and the file of
// that page), and whether the page hides it.
func (e *Env) areaElement(entry AreaEntry, basePath string) string {
	if entry.From == nil {
		return e.element(entry.Element, basePath+"."+strconv.Itoa(entry.Index), entry.Index)
	}
	plain := *e
	plain.Edit, plain.marks = false, false
	rendered := plain.element(entry.Element, basePath, -1)
	if e.marks && !e.Edit {
		return `<div data-camus-from-path="` + html.EscapeString(entry.From.Path) + `">` + rendered + `</div>`
	}
	if !e.Edit {
		return rendered
	}
	id, _ := entry.Element["id"].(string)
	attrs := ` data-camus-inherited="` + html.EscapeString(id) + `"` +
		` data-camus-list="` + html.EscapeString(basePath) + `"` +
		` data-camus-from="` + html.EscapeString(e.URL(entry.From)) + `"` +
		` data-camus-from-title="` + html.EscapeString(entry.From.Title) + `"` +
		` data-camus-from-path="` + html.EscapeString(entry.From.Path) + `"`
	if entry.Hidden {
		attrs += ` data-camus-hidden=""`
	}
	return `<div class="camus-inherited"` + attrs + `>` + rendered + `</div>`
}

// areaMark is what ElementList adds to the mark of a list that is an area the page inherits: data-camus-inherits, "on",
// or "off" where the page takes nothing of it.
func (e *Env) areaMark(path string) template.HTMLAttr {
	if e.shownPage == nil || len(path) <= len("fields.") || path[:len("fields.")] != "fields." {
		return ""
	}
	name := path[len("fields."):]
	if !areaName.MatchString(name) || !e.inherits(e.shownPage.Type, name) {
		return ""
	}
	if nothing, _ := inheritSetting(e.shownPage, name); nothing {
		return ` data-camus-inherits="off"`
	}
	return ` data-camus-inherits="on"`
}
