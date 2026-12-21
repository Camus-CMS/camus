package schema

import (
	"crypto/rand"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// Content elements are the building blocks of a page: a block of text, an image, a list of articles or events, or a
// container that arranges other elements in columns. A page holds them as a list in "fields.elements":
//
//	fields:
//	  elements:
//	    - {type: text, body: "## Hello ..."}
//	    - {type: article-list, source: /posts, limit: 3, layout: cards}
//	    - type: columns
//	      layout: "2:1"
//	      columns:
//	        - elements: [{type: text, body: "..."}]
//	        - elements: [{type: event-list, source: /events, limit: 3}]
//
// Which element types exist and which settings they have is described in the section "elements" of a source (the core,
// a theme), in the same notation as the page types; a theme renders each one with a template "element-<type>.gohtml".
// The core elements are defined in core.yaml, so every theme supports them. The structure of the container "columns" is
// defined here, not by a theme: a theme only decides how it looks.

const (
	// MaxElementsPerList bounds how many elements one list (a page, or one column) may hold.
	MaxElementsPerList = 100
	// MaxElementDepth bounds how many lists of elements may enclose each other: the page's own list, the list of one
	// column, and the list of a column of columns nested in that column. So columns can be nested once (columns inside
	// columns), no further.
	MaxElementDepth = 3

	// PatternType is the type of a pattern: content elements saved to be used again, on many pages. The element of
	// the same name shows those of one, as the pattern has them (synced); a page that took a copy of them has them as
	// its own. A site keeps its patterns in PatternFolder, which, as a hidden folder, is never delivered as pages.
	PatternType   = "pattern"
	PatternFolder = "_patterns"
)

// ColumnLayouts lists the allowed arrangements of the element "columns". The numbers are the relative widths of the
// columns: "2:1" is two columns, the first twice as wide as the second.
var ColumnLayouts = []string{"1:1", "1:1:1", "1:1:1:1", "2:1", "1:2", "3:1", "1:3", "1:2:1"}

// ColumnWeights returns the relative widths of a layout ("2:1" → [2 1]); an unknown layout gives two equal columns.
func ColumnWeights(layout string) []int {
	for _, known := range ColumnLayouts {
		if known == layout {
			parts := strings.Split(layout, ":")
			weights := make([]int, len(parts))
			for i, part := range parts {
				weights[i] = int(part[0] - '0')
			}
			return weights
		}
	}
	return []int{1, 1}
}

// CheckElements validates a list of content elements (the value of "fields.elements") against the element definitions
// and returns every problem it finds, each starting with where it is ("elements[2] (posts): limit must be at most 50").
func CheckElements(list any, defs map[string]TypeDef, loc *time.Location, where string) []string {
	return checkElementList(list, defs, loc, where, 1, false)
}

// ElementShown says whether an element is on the page at the time now, by its settings shown_from and shown_until
// (see ElementDisplay; times without a zone are in loc), and from when that may change (zero: never again). An
// element with neither is always shown.
func ElementShown(element map[string]any, now time.Time, loc *time.Location) (bool, time.Time) {
	from, hasFrom := elementTime(element["shown_from"], loc)
	until, hasUntil := elementTime(element["shown_until"], loc)
	switch {
	case hasFrom && now.Before(from):
		return false, from
	case hasUntil && !now.Before(until):
		return false, time.Time{}
	case hasUntil:
		return true, until
	}
	return true, time.Time{}
}

// ElementTimed says whether an element is shown at some times only (see ElementShown): the search leaves its text out,
// as it would find it before or after its time.
func ElementTimed(element map[string]any) bool {
	return !isEmpty(element["shown_from"]) || !isEmpty(element["shown_until"])
}

// elementTime is the time of a setting shown_from or shown_until, and whether there is one.
func elementTime(value any, loc *time.Location) (time.Time, bool) {
	if isEmpty(value) {
		return time.Time{}, false
	}
	at, _, ok := model.ParseTime(value, loc)
	return at, ok
}

// ElementIDPattern is what the id of an element in an area that is inherited looks like (see FieldDef.Inherit): the
// pages below name the elements they hide by it, so it stays when the element moves or changes.
var ElementIDPattern = regexp.MustCompile(`^[a-z0-9]{4,16}$`)

// NewElementID makes an id for an element (see ElementIDPattern) that none of taken has.
func NewElementID(taken map[string]bool) string {
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	for {
		random := make([]byte, 6)
		if _, err := rand.Read(random); err != nil {
			panic(err) // crypto/rand does not fail on the systems Camus runs on
		}
		for i := range random {
			random[i] = letters[int(random[i])%len(letters)]
		}
		if id := string(random); !taken[id] {
			return id
		}
	}
}

// checkElementIDs: every element of an area that is inherited has an id of its own (see ElementIDPattern); the
// elements inside its columns need none.
func checkElementIDs(list any, where string) []string {
	items, _ := list.([]any)
	var out []string
	seen := map[string]bool{}
	for index, item := range items {
		element, _ := item.(map[string]any)
		id, _ := element["id"].(string)
		switch {
		case !ElementIDPattern.MatchString(id):
			out = append(out, fmt.Sprintf("%s[%d]: needs an id (4 to 16 small letters and digits)", where, index))
		case seen[id]:
			out = append(out, fmt.Sprintf("%s[%d]: the id %q is there twice", where, index, id))
		}
		seen[id] = true
	}
	return out
}

// CheckElementStructure checks only the structure of a list of elements: known types, a layout and the matching number
// of columns for every container, and the limits for nesting and length. It does not check the settings (a new element
// may still be empty while somebody is editing the page); CheckElements, which runs when publishing, does.
func CheckElementStructure(list any, defs map[string]TypeDef) []string {
	return checkElementList(list, defs, time.UTC, "elements", 1, true)
}

func checkElementList(
	list any,
	defs map[string]TypeDef,
	loc *time.Location,
	where string,
	depth int,
	structureOnly bool,
) []string {
	items, ok := list.([]any)
	if !ok {
		return []string{where + ": must be a list of elements"}
	}
	if len(items) > MaxElementsPerList {
		return []string{
			fmt.Sprintf(
				"%s: at most %d elements are allowed in one list, found %d",
				where,
				MaxElementsPerList,
				len(items),
			),
		}
	}
	var problems []string
	for index, item := range items {
		position := fmt.Sprintf("%s[%d]", where, index)
		element, ok := item.(map[string]any)
		if !ok {
			problems = append(problems, position+": must be an element with a type")
			continue
		}
		typ, _ := element["type"].(string)
		def, known := defs[typ]
		if !known {
			problems = append(
				problems,
				fmt.Sprintf(
					"%s: unknown element type %q (known: %s)",
					position,
					typ,
					strings.Join(sortedKeys(defs), ", "),
				),
			)
			continue
		}
		position = fmt.Sprintf("%s (%s)", position, typ)
		for _, field := range def.Fields {
			if structureOnly {
				break
			}
			value := element[field.Name]
			if isEmpty(value) {
				if field.Required {
					problems = append(problems, fmt.Sprintf("%s: %q is required", position, field.label()))
				}
				continue
			}
			if err := checkFieldValue(field, value, loc); err != nil {
				problems = append(problems, fmt.Sprintf("%s: %q %v", position, field.label(), err))
			}
		}
		from, hasFrom := elementTime(element["shown_from"], loc)
		until, hasUntil := elementTime(element["shown_until"], loc)
		if !structureOnly && hasFrom && hasUntil && !until.After(from) {
			problems = append(problems, position+`: "Shown until" is not after "Shown from": it would never be shown`)
		}
		if def.Container {
			problems = append(problems, checkColumns(element, defs, loc, position, depth, structureOnly)...)
		}
	}
	return problems
}

// checkColumns validates the container "columns": the layout, one column per number in it, and the elements inside each
// column.
func checkColumns(
	element map[string]any,
	defs map[string]TypeDef,
	loc *time.Location,
	position string,
	depth int,
	structureOnly bool,
) []string {
	layout, _ := element["layout"].(string)
	known := false
	for _, l := range ColumnLayouts {
		known = known || l == layout
	}
	if !known {
		return []string{
			fmt.Sprintf("%s: layout %q is not one of %s", position, layout, strings.Join(ColumnLayouts, ", ")),
		}
	}
	if depth >= MaxElementDepth {
		return []string{fmt.Sprintf("%s: columns can only be nested one level deep (columns inside columns)", position)}
	}
	columns, ok := element["columns"].([]any)
	if !ok || len(columns) != len(ColumnWeights(layout)) {
		return []string{
			fmt.Sprintf("%s: layout %s needs exactly %d columns", position, layout, len(ColumnWeights(layout))),
		}
	}
	var problems []string
	for index, raw := range columns {
		column, ok := raw.(map[string]any)
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: column %d must hold a list \"elements\"", position, index+1))
			continue
		}
		if inner, has := column["elements"]; has && inner != nil {
			problems = append(
				problems,
				checkElementList(
					inner,
					defs,
					loc,
					fmt.Sprintf("%s.columns[%d].elements", position, index),
					depth+1,
					structureOnly,
				)...)
		}
	}
	sort.Strings(problems)
	return problems
}
