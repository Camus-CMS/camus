package admin

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/translation"
)

// withEntryIDs is text, a page, with an id for every entry of its lists of entries (fields of the kind "list" of its
// type, the lists in their entries and in objects among them, and those of its content elements) that has none, which
// no other entry of its list has (see schema.EntryIDPattern). The editor gives an entry its id when it adds one; an
// agent, or a person writing the YAML, may not. Only the fields of such lists (and of the objects around them) are
// written anew, the id first in each entry; the rest of the text stays as it is. A translation keeps its text: its
// entries are those of its original, by their ids (see schema.Entries), and an id of its own would match none of them.
// So does a page that cannot be read, or whose type has no lists.
func (a *API) withEntryIDs(ctx context.Context, contentSite *site.Site, text string) string {
	root, err := orderedRoot(text)
	if err != nil {
		return text
	}
	typeName, _ := lookup(root, []any{"type"})
	link, _ := lookup(root, []any{"meta", translation.Field})
	name, _ := typeName.(string)
	if name == "" || link != nil || contentSite == nil {
		return text
	}
	setup, _, _, err := theme.LoadSetup(ctx, a.Guarded, contentSite)
	if err != nil || setup == nil || setup.Registry == nil {
		return text
	}
	def, _ := setup.Registry.Type(name)
	pageFields, _ := lookup(root, []any{"fields"})
	var lists []idlessList
	elementDefs := setup.Registry.Elements()
	for _, field := range def.Fields {
		value, has := lookup(pageFields, []any{field.Name})
		switch {
		case !has:
		case field.Type == "elements":
			lists = append(lists, elementEntryLists(elementDefs, value, []string{"fields", field.Name}, 0)...)
		case lacksIDsIn(pageFields, []schema.FieldDef{field}):
			lists = append(lists, idlessList{[]string{"fields", field.Name}, value, field})
		}
	}
	for _, list := range lists {
		given := withOrderedIDs(list.value, list.field.Fields)
		if list.field.Type == "object" {
			given = withIDsIn(list.value, list.field.Fields)
		}
		if out, err := setEntry(text, list.segs, given); err == nil {
			text = out
		} else if out, err := rewriteYAML(text, list.segs, given); err == nil {
			text = out
		}
	}
	return text
}

// idlessList is a list of entries (or an object with lists in it) of a page that lacks an id, at segs.
type idlessList struct {
	segs  []string
	value any
	field schema.FieldDef
}

// elementEntryLists are the lists of entries that lack an id in the content elements of a list of them (ordered, at
// segs: "fields.elements"), as the cards of the element "cards", and in the elements of their columns.
func elementEntryLists(defs map[string]schema.TypeDef, list any, segs []string, depth int) []idlessList {
	items, _ := list.([]any)
	if depth >= schema.MaxElementDepth {
		return nil
	}
	var out []idlessList
	for i, raw := range items {
		element, _ := raw.(yaml.MapSlice)
		kind, _ := lookup(element, []any{"type"})
		at := append(slices.Clone(segs), strconv.Itoa(i))
		if name, _ := kind.(string); name != "" {
			for _, field := range defs[name].Fields {
				value, has := lookup(element, []any{field.Name})
				if has && (field.Type == "list" || field.Type == "object") &&
					lacksIDsIn(element, []schema.FieldDef{field}) {
					out = append(out, idlessList{append(slices.Clone(at), field.Name), value, field})
				}
			}
		}
		columns, _ := lookup(element, []any{"columns"})
		for j, column := range asList(columns) {
			inner, _ := lookup(column, []any{"elements"})
			out = append(out, elementEntryLists(defs, inner,
				append(slices.Clone(at), "columns", strconv.Itoa(j), "elements"), depth+1)...)
		}
	}
	return out
}

// asList is a list of the YAML (ordered), nil for anything else.
func asList(value any) []any {
	list, _ := value.([]any)
	return list
}

// lacksEntryIDs says whether an entry of a list (ordered, see parseOrdered), or of a list in an entry of it, has no id
// of its own: none, one that is no id, or one an entry before it has.
func lacksEntryIDs(value any, fields []schema.FieldDef) bool {
	items, _ := value.([]any)
	seen := map[string]bool{}
	for _, raw := range items {
		entry, _ := raw.(yaml.MapSlice)
		id, _ := lookup(entry, []any{"id"})
		text, _ := id.(string)
		if !schema.EntryIDPattern.MatchString(text) || seen[text] {
			return true
		}
		seen[text] = true
		if lacksIDsIn(entry, fields) {
			return true
		}
	}
	return false
}

// lacksIDsIn says whether a list among the fields of a mapping (an entry, an object; ordered) lacks an id (see
// lacksEntryIDs), the lists in its objects among them.
func lacksIDsIn(values any, fields []schema.FieldDef) bool {
	for _, field := range fields {
		inner, has := lookup(values, []any{field.Name})
		switch {
		case !has:
		case field.Type == "list" && lacksEntryIDs(inner, field.Fields):
			return true
		case field.Type == "object" && lacksIDsIn(inner, field.Fields):
			return true
		}
	}
	return false
}

// withIDsIn is a mapping (an entry, an object; ordered) with an id for every entry of the lists among its fields that
// has none (see withOrderedIDs), the lists in its objects among them.
func withIDsIn(values any, fields []schema.FieldDef) any {
	mapping, ok := values.(yaml.MapSlice)
	if !ok {
		return values
	}
	out := make(yaml.MapSlice, len(mapping))
	for i, item := range mapping {
		for _, field := range fields {
			switch {
			case field.Name != fmt.Sprint(item.Key):
			case field.Type == "list":
				item.Value = withOrderedIDs(item.Value, field.Fields)
			case field.Type == "object":
				item.Value = withIDsIn(item.Value, field.Fields)
			}
		}
		out[i] = item
	}
	return out
}

// withOrderedIDs is a list of entries (ordered) with an id for every entry that has none of its own, first in the
// entry, and the same for the lists in its entries and in their objects.
func withOrderedIDs(value any, fields []schema.FieldDef) any {
	items, ok := value.([]any)
	if !ok {
		return value
	}
	taken := map[string]bool{}
	for _, raw := range items {
		entry, _ := raw.(yaml.MapSlice)
		id, _ := lookup(entry, []any{"id"})
		if text, _ := id.(string); schema.EntryIDPattern.MatchString(text) {
			taken[text] = true
		}
	}
	out := make([]any, len(items))
	kept := map[string]bool{}
	for i, raw := range items {
		entry, isEntry := raw.(yaml.MapSlice)
		if !isEntry {
			out[i] = raw
			continue
		}
		id, _ := lookup(entry, []any{"id"})
		text, _ := id.(string)
		var given yaml.MapSlice
		if !schema.EntryIDPattern.MatchString(text) || kept[text] {
			text = schema.NewEntryID(taken)
			taken[text] = true
		}
		kept[text] = true
		given = append(given, yaml.MapItem{Key: "id", Value: text})
		for _, item := range entry {
			if fmt.Sprint(item.Key) != "id" {
				given = append(given, item)
			}
		}
		out[i] = withIDsIn(given, fields)
	}
	return out
}
