package render

import (
	"html/template"
	"log/slog"
	"strings"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/schema"
)

// ShownPattern is what the element "pattern" shows: the content elements of its pattern, as the pattern has them now,
// with its title and its file for the editor.
type ShownPattern struct {
	HTML  template.HTML
	Title string
	Path  string // the content path of the pattern ("/sites/demo/_patterns/opening-hours.yaml")
}

// Pattern TARGET: the content elements of the pattern a reference names (ref:/_patterns/…, or a list of references with
// it alone, as the element "pattern" holds it), rendered as the elements of the page around them are, in the language
// of the page (its version in that language, where it has one), but without the marks of the editor: they are changed
// in the pattern, for every page that shows it. A pattern among the elements of a pattern shows nothing, and so does a
// reference to anything but a pattern. The render reads the pattern, so that the page is rendered again when the
// pattern changes (see package cachetag).
func (e *Env) Pattern(target any) ShownPattern {
	page := e.patternOf(target)
	if e.inPattern || page == nil {
		return ShownPattern{}
	}
	if e.once == nil {
		e.once = map[string]bool{} // shared with the copy below
	}
	inner := *e
	inner.Edit, inner.marks, inner.inPattern = false, false, true
	elements, err := inner.Elements(page.Fields["elements"], "fields.elements")
	if err != nil {
		slog.Warn("the elements of a pattern could not be shown", "site", e.Site.Name, "pattern", page.Path, "err", err)
	}
	return ShownPattern{HTML: elements, Title: page.Title, Path: page.Path}
}

// patternOf is the pattern a reference names (or a list of references with it alone, as the element "pattern" holds
// it), in the language of the render; nil where it names none.
func (e *Env) patternOf(target any) *model.Model {
	if list, ok := target.([]any); ok && len(list) == 1 {
		target = list[0]
	}
	ref, _ := target.(string)
	if !strings.HasPrefix(ref, "ref:") {
		return nil
	}
	page, err := e.resolve(ref)
	if err != nil || page == nil || page.Type != schema.PatternType {
		return nil
	}
	return page
}
