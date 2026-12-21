package schema

import (
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
)

// TypeDef describes a page type (section "types") or a content element type (section "elements").
type TypeDef struct {
	Title       string     `yaml:"title"       json:"title"`
	Description string     `yaml:"description" json:"description,omitempty"`
	Fields      []FieldDef `yaml:"fields"      json:"fields"`
	// Groups, of a type, are the tabs of its form, in their order (see layout.go): a field names the one it is in
	// (FieldDef.Group); a field without one is in the first. Without groups the form has none.
	Groups []GroupDef `yaml:"groups" json:"groups,omitempty"`
	// Container: the element holds other elements (only "columns" does). The structure of a container is defined by
	// Camus, not by a theme; a theme only decides how it looks.
	Container bool `yaml:"container" json:"container,omitempty"`
	// Meta describes the fields of the page's "meta" section that this type has besides the shared ones (see
	// Source.Meta). A field with the name of a shared one replaces it. InheritMeta: false leaves the shared fields out
	// for this type.
	Meta        []FieldDef `yaml:"meta"         json:"meta,omitempty"`
	InheritMeta *bool      `yaml:"inherit_meta" json:"-"`
	// MetaGroups, of a type, are tabs of the form of its metadata, after those of the shared metadata
	// (Source.MetaGroups): a field of its metadata names the one it is in (FieldDef.Group).
	MetaGroups []GroupDef `yaml:"meta_groups" json:"meta_groups,omitempty"`
	// Feed makes a page of the type an overview with a feed (RSS, "…/podcast.rss"), as an article overview has one: the
	// pages of the types it names in the folder of the field "source" of the page (in its own folder without one), the
	// newest first. Entries with a field "audio" make the feed a podcast (see render/feed.go). Only a type has a feed.
	Feed *FeedDef `yaml:"feed" json:"feed,omitempty"`
	// NamedOnly, for an element: it is offered and allowed only in an area of elements that names it in its types (see
	// FieldDef.Types), as the fields of a form are, never on a page beside the text blocks and images.
	NamedOnly bool `yaml:"named_only" json:"named_only,omitempty"`
	// Category, of an element, is the one of the element categories of the site (Source.ElementCategories) under which
	// the dialog that adds an element shows it; without one it comes after them all.
	Category string `yaml:"category" json:"category,omitempty"`
	// Retired: the type or element is no longer to be used; no new ones are offered, the pages that have one keep it.
	// Changes are what its source changed about it, in their order, so that the pages made before are migrated (see
	// changes.go).
	Retired bool        `yaml:"retired" json:"retired,omitempty"`
	Changes []ChangeDef `yaml:"changes" json:"changes,omitempty"`
	// Origin names the source that defined the type or element ("core", "extension club"); set by the Registry.
	Origin string `yaml:"-" json:"origin,omitempty"`
}

// FeedDef says what the feed of an overview lists (see TypeDef.Feed).
type FeedDef struct {
	// Types are the types of the pages it lists: those of an episode of a podcast, for instance.
	Types []string `yaml:"types" json:"types"`
}

// FieldDef describes a field under "fields" of a model.
type FieldDef struct {
	Name  string `yaml:"name"  json:"name"`
	Label string `yaml:"label" json:"label,omitempty"`
	// text | textarea | blocks | datetime | date | time | url | email | phone | color | image | number | boolean |
	// select | directory | elements | tags | references | referring | focus | ratio | repeat | date-notes | list |
	// object
	Type     string   `yaml:"type"     json:"type"`
	Required bool     `yaml:"required" json:"required,omitempty"`
	Help     string   `yaml:"help"     json:"help,omitempty"`
	Options  []string `yaml:"options"  json:"options,omitempty"` // select
	// select: the text shown for each option
	Labels map[string]string `yaml:"labels" json:"labels,omitempty"`
	// Multiple, for a field "select": it holds some of its options, as a list in the order of the options (boxes to
	// tick in the form), not one; required asks for one at least.
	Multiple bool `yaml:"multiple" json:"multiple,omitempty"`
	// Colors, for a field "select" of one option: the color each option stands for, as #rgb or #rrggbb ({red:
	// "#b3202c"}), where the choice is the color a theme gives the page. The form shows it beside the choice, and the
	// content list colors the badge of the page, and of the folder whose page it is, with it (see PageColor).
	Colors map[string]string `yaml:"colors" json:"colors,omitempty"`
	// datetime/date: must not be before this field; repeat: the field of the first date the rule repeats
	NotBefore string `yaml:"not_before" json:"not_before,omitempty"`
	// preset for new pages ("today" for a date, "now" for a date with a time, "here" for a folder: see isPresetDefault)
	Default any `yaml:"default" json:"default,omitempty"`
	// number and range: the smallest and the largest allowed value (a range has 0 and 100 without them, see
	// numbers.go), and Step the steps between them; references and list: the fewest and the most entries (the fewest
	// only count once there are entries: "required" asks for at least one)
	Min  *float64 `yaml:"min"  json:"min,omitempty"`
	Max  *float64 `yaml:"max"  json:"max,omitempty"`
	Step *float64 `yaml:"step" json:"step,omitempty"`
	// Only limits a field "references" to pages ("page") or to files of the site and of the library ("media"). Empty:
	// both.
	Only string `yaml:"only" json:"only,omitempty"`
	// Types limits the pages a field "references" names to pages of these types: the pickers of the editor offer only
	// them (the offices of a service: pages of the type office). Files are left to Only. For a field "elements" it
	// names the elements the area holds (the fields of a form): the editor offers only them, and publishing allows no
	// other; without it the area holds every element but those that are NamedOnly.
	Types []string `yaml:"types" json:"types,omitempty"`
	// Inherit makes an area of content elements (a field "elements", say a sidebar) one the pages below inherit: a page
	// shows the elements of the nearest page above that has the area, less those it hides, then its own (see
	// render.Env.Area and the metadata "inherit"). Every element of such an area has an id (see ElementIDPattern).
	Inherit bool `yaml:"inherit" json:"inherit,omitempty"`
	// Kinds limits a field of the metadata of files (files.meta) to kinds of file: image, video, audio, document (see
	// media.KindOf). Empty: every file. A PDF does not ask for an image description.
	Kinds []string `yaml:"kinds" json:"kinds,omitempty"`
	// Translate says whether a translation of a page (see package translation) has a value of its own for the field
	// (true) or shows the one of its original (false). Unset: by the type of the field, see Translated.
	Translate *bool `yaml:"translate" json:"translate,omitempty"`
	// Private keeps the value of the field on the server: the templates of a theme read it, but the JSON of a page, the
	// query of the pages (its fields, filters and order) and the search leave it out, as if the page had none (the
	// addresses a form page sends its entries to). In a list, an object or a content element too.
	Private bool `yaml:"private" json:"private,omitempty"`
	// Schema names the property of schema.org the field gives in the structured data of a page of its type, where the
	// core does not know the field by itself: "keywords", "offers.url", "offers.availability" (a path of properties,
	// at most three deep; see render.Env.EventLD). The value goes there as the type of the field makes it: a text as
	// it is, a reference as a whole address, a number as a number, a boolean as true or false, tags as a list.
	Schema string `yaml:"schema" json:"schema,omitempty"`
	// SchemaValues, with Schema, turns the values of the field into those of schema.org (by the value as text, a
	// boolean "true" or "false"): {true: https://schema.org/SoldOut}. A value it does not name is left out.
	SchemaValues map[string]string `yaml:"schema_values" json:"schema_values,omitempty"`
	// Of, for a field "referring", names the field "references" of another type whose pages name this page:
	// "session.speakers" (see referring.go). The field holds no value of its own: it is the other end of those
	// references, which the editor of this page shows and changes in the pages that name it.
	Of string `yaml:"of" json:"of,omitempty"`
	// Fill, for a field "references" of pages, names a text field of the same type that takes the title of the page
	// chosen while it is empty, in the editor: the venue page of an event gives the event the name of its venue.
	Fill string `yaml:"fill" json:"fill,omitempty"`
	// Suggest, for a field "text" that holds a name, has the editor offer names while it is typed: "types" the page
	// types of the site, "fields" the fields of a type and "date-fields" its fields with a date (date, datetime).
	// Which type: the one the field named after a colon holds ("fields:page_type"), one of the same type or element
	// that suggests types; without it, every type of the site. The element "page-list" suggests so. "form-fields", for
	// a field of an element of a form, offers the labels of the inputs and choices of the same form (see
	// FormConditions). For a field "blocks", "barriers" has the editor offer what the check of accessibility finds on
	// the site, as a list to take in (the statement on accessibility).
	Suggest string `yaml:"suggest" json:"suggest,omitempty"`
	// ByKind: an extension made in the editorial UI added the field to a type of another source (see Source.Editable).
	// No view of the type knows it, so the view of a page shows it by its kind (see render.Env.AddedFields); set by the
	// Registry.
	ByKind bool `yaml:"-" json:"-"`
	// Fields, for a field "list", are the fields of each of its entries (see list.go), for a field "object" the fields
	// it holds (see object.go): of the kinds an entry can have, a list and an object among them. Groups are the tabs of
	// the form of an entry, as those of a type (TypeDef.Groups): a field of the entry names the one it is in.
	Fields []FieldDef `yaml:"fields" json:"fields,omitempty"`
	Groups []GroupDef `yaml:"groups" json:"groups,omitempty"`
	// The layout of the field in the form and the rules of its text (see layout.go). Group names the group of the type
	// the field is in (a tab of the form); Width how much of the width of the form it takes beside the others ("1/2";
	// empty: all of it); When what other fields beside it are to have for it to show ({kind: [concert, reading]},
	// {seats: {more: 0}}, see Condition); Placeholder what its empty input shows; MinLength and MaxLength the fewest
	// and the most characters of a text; Pattern a regular expression the whole of a line of text is to match.
	Group       string               `yaml:"group"       json:"group,omitempty"`
	Width       string               `yaml:"width"       json:"width,omitempty"`
	When        map[string]Condition `yaml:"when"        json:"when,omitempty"`
	Placeholder string               `yaml:"placeholder" json:"placeholder,omitempty"`
	MinLength   *int                 `yaml:"min_length"  json:"min_length,omitempty"`
	MaxLength   *int                 `yaml:"max_length"  json:"max_length,omitempty"`
	Pattern     string               `yaml:"pattern"     json:"pattern,omitempty"`
	// After and Before place a field a source adds to a type of another one (Addition) in the form of the type: right
	// after the field named (after those added there before it), or right before it, not at the end ({name: doors,
	// after: start}). A type's own fields stand where its list has them, and have neither.
	After  string `yaml:"after"  json:"after,omitempty"`
	Before string `yaml:"before" json:"before,omitempty"`
}

// schemaPathRe is a path of properties of schema.org (FieldDef.Schema): names of letters, one to three deep.
var schemaPathRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9]*(\.[a-zA-Z][a-zA-Z0-9]*){0,2}$`)

// translatedTypes are the types of field a translation has values of its own for: what is written in words. The others
// (a date, a number, an image, a choice, a folder, a link) are the same in every language, and a translation shows them
// as its original has them, so that a concert does not begin at another time in English.
var translatedTypes = map[string]bool{
	"text": true, "textarea": true, "blocks": true, "elements": true, "tags": true, "date-notes": true, "list": true,
}

// Translated says whether a translation has a value of its own for the field (see Translate). For a list it has the
// values of the fields of the entries that are translated, entry by entry (see Entries); an object it has of its own as
// a whole where one of its fields is translated.
func (f FieldDef) Translated() bool {
	if f.Translate != nil {
		return *f.Translate
	}
	if f.Type == "object" {
		return slices.ContainsFunc(f.Fields, FieldDef.Translated)
	}
	return translatedTypes[f.Type]
}

// For reports whether a field of the metadata of files applies to a file of the given kind (see Kinds).
func (f FieldDef) For(kind string) bool {
	return len(f.Kinds) == 0 || slices.Contains(f.Kinds, kind)
}

// fileKinds are the kinds of file a field can be limited to (see FieldDef.Kinds; the same as media.Kinds).
var fileKinds = map[string]bool{"image": true, "video": true, "audio": true, "document": true}

var (
	fieldNameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)
	typeNameRe  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	fieldTypes  = map[string]bool{
		"text":       true,
		"textarea":   true,
		"blocks":     true,
		"datetime":   true,
		"date":       true,
		"time":       true,
		"url":        true,
		"email":      true,
		"phone":      true,
		"color":      true,
		"image":      true,
		"number":     true,
		"range":      true,
		"boolean":    true,
		"select":     true,
		"directory":  true,
		"elements":   true,
		"tags":       true,
		"references": true,
		"referring":  true,
		"focus":      true,
		"ratio":      true,
		"repeat":     true,
		"date-notes": true,
		"list":       true,
		"object":     true,
	}
	timeTypes = map[string]bool{"datetime": true, "date": true}
	// ratioPattern: an aspect ratio as a field holds it ("16:9"); which ones the server cuts is its configuration
	ratioPattern = regexp.MustCompile(`^[1-9][0-9]{0,2}:[1-9][0-9]{0,2}$`)
)

const fieldTypeList = "text|textarea|blocks|datetime|date|time|url|email|phone|color|image|number|range|boolean|" +
	"select|directory|elements|tags|references|referring|focus|ratio|repeat|date-notes|list|object"

func (f FieldDef) label() string {
	if f.Label != "" {
		return f.Label
	}
	return f.Name
}

// defsProblems checks a set of definitions; kind is "type" or "element" and only appears in the messages.
func defsProblems(kind string, defs map[string]TypeDef) []string {
	var out []string
	for _, tn := range sortedKeys(defs) {
		td := defs[tn]
		if !typeNameRe.MatchString(tn) {
			out = append(out, fmt.Sprintf("%s %q: invalid name", kind, tn))
		}
		if td.Container && tn != "columns" {
			out = append(out, fmt.Sprintf("%s %q: only the element \"columns\" can be a container", kind, tn))
		}
		out = append(out, feedProblems(kind, tn, td.Feed)...)
		if td.Category != "" && kind != "element" {
			out = append(out, fmt.Sprintf("%s %q: only an element has a category", kind, tn))
		}
		out = append(out, groupsProblems(kind, tn, td.Groups)...)
		out = append(out, groupsProblems(kind+" meta", tn, td.MetaGroups)...)
		out = append(out, fieldsProblems(fmt.Sprintf("%s %q", kind, tn), td.Fields)...)
		out = append(out, fieldsProblems(fmt.Sprintf("%s %q meta", kind, tn), td.Meta)...)
		out = append(out, placedProblems(fmt.Sprintf("%s %q", kind, tn), slices.Concat(td.Fields, td.Meta))...)
		out = append(out, changesProblems(kind, tn, td)...)
	}
	return out
}

// feedProblems checks the feed of a definition: only a type has one, and it names the types it lists.
func feedProblems(kind, name string, feed *FeedDef) []string {
	switch {
	case feed == nil:
		return nil
	case kind != "type":
		return []string{fmt.Sprintf("%s %q: only a type has a feed", kind, name)}
	case len(feed.Types) == 0:
		return []string{fmt.Sprintf("%s %q: its feed names no types to list", kind, name)}
	case slices.Contains(feed.Types, ""):
		return []string{fmt.Sprintf("%s %q: its feed names a type without a name", kind, name)}
	}
	return nil
}

// additionsProblems checks what a source adds to the types or the elements of others (section is "extend" or
// "extend_elements", kind "type" or "element"); own are the source's own definitions of that kind.
func additionsProblems(section, kind string, additions map[string]Addition, own map[string]TypeDef) []string {
	var out []string
	for _, name := range sortedKeys(additions) {
		addition := additions[name]
		where := fmt.Sprintf("%s: %s %q", section, kind, name)
		switch _, isOwn := own[name]; {
		case !typeNameRe.MatchString(name):
			out = append(out, where+": invalid name")
		case isOwn:
			out = append(out, where+": it is defined in this file, so its fields belong in its definition")
		case len(addition.Fields)+len(addition.Meta) == 0:
			out = append(out, where+": adds no fields")
		}
		if kind == "element" && len(addition.Meta) > 0 {
			out = append(out, where+": an element has no meta fields")
		}
		out = append(out, fieldsProblems(where, addition.Fields)...)
		out = append(out, fieldsProblems(where+" meta", addition.Meta)...)
		for _, field := range slices.Concat(addition.Fields, addition.Meta) {
			if field.After != "" && field.Before != "" {
				out = append(out, fmt.Sprintf("%s field %q: stands after one field or before one, not both", where,
					field.Name))
			}
			out = append(out, placedProblems(fmt.Sprintf("%s field %q", where, field.Name), field.Fields)...)
		}
		out = append(out, groupsProblems(kind, name, addition.Groups)...)
		out = append(out, groupsProblems(kind+" meta", name, addition.MetaGroups)...)
	}
	return out
}

// placedProblems names the fields that say where they stand (FieldDef.After, Before) though they are no fields added to
// a type of another source, among fields and the fields of their entries: a list has them where it lists them.
func placedProblems(where string, fields []FieldDef) []string {
	var out []string
	for _, field := range fields {
		if field.After != "" || field.Before != "" {
			out = append(out, fmt.Sprintf("%s field %q: after and before are for a field added to a type of another "+
				"source (extend); here it stands where the list has it", where, field.Name))
		}
		out = append(out, placedProblems(fmt.Sprintf("%s field %q", where, field.Name), field.Fields)...)
	}
	return out
}

// fieldsProblems checks one list of field definitions; prefix names where it is ("type \"event\"", "type \"article\"
// meta").
func fieldsProblems(prefix string, fields []FieldDef) []string {
	return fieldsProblemsAt(prefix, fields, 1)
}

// fieldsProblemsAt is fieldsProblems for the fields of the entries of a list and of an object as well: depth is how
// many lists and objects enclose a list or an object among them (1 for one of a type).
func fieldsProblemsAt(prefix string, fields []FieldDef, depth int) []string {
	var out []string
	seen := map[string]FieldDef{}
	for _, f := range fields {
		seen[f.Name] = f
	}
	names := map[string]bool{}
	for _, field := range fields {
		where := fmt.Sprintf("%s field %q", prefix, field.Name)
		switch {
		case !fieldNameRe.MatchString(field.Name):
			out = append(out,
				fmt.Sprintf("%s: invalid field name %q (letters, digits, underscore)", prefix, field.Name))
			continue
		case names[field.Name]:
			out = append(out, where+": defined twice")
			continue
		}
		names[field.Name] = true
		if !fieldTypes[field.Type] {
			out = append(out, fmt.Sprintf("%s: unknown type %q (%s)", where, field.Type, fieldTypeList))
			continue
		}
		if field.Type == "select" && len(field.Options) == 0 {
			out = append(out, where+": type select needs options")
		}
		if field.Multiple && field.Type != "select" {
			out = append(out, where+": only a field of type select has \"multiple\"")
		}
		out = append(out, colorsProblems(where, field)...)
		out = append(out, referencesProblems(where, field)...)
		out = append(out, referringProblems(where, field, depth)...)
		out = append(out, nestedProblems(where, field, depth)...)
		switch {
		case field.Schema != "" && !schemaPathRe.MatchString(field.Schema):
			out = append(out, fmt.Sprintf("%s: schema must name properties of schema.org, at most three deep "+
				"(offers.url), got %q", where, field.Schema))
		case field.Schema == "" && len(field.SchemaValues) > 0:
			out = append(out, where+": schema_values without schema")
		}
		if field.Fill != "" {
			other, ok := seen[field.Fill]
			if field.Type != "references" || !ok || (other.Type != "" && other.Type != "text") {
				out = append(out, fmt.Sprintf("%s: fill names a text field of the type (for a field of references), "+
					"got %q", where, field.Fill))
			}
		}
		out = append(out, suggestProblems(where, field, seen)...)
		out = append(out, layoutProblems(where, field)...)
		out = append(out, numberProblems(where, field)...)
		if field.Inherit && field.Type != "elements" {
			out = append(out, where+": only a field of type elements (an area) can be inherited")
		}
		for _, kind := range field.Kinds {
			if !fileKinds[kind] {
				out = append(out, fmt.Sprintf("%s: unknown kind of file %q (image|video|audio|document)", where, kind))
			}
		}
		if field.NotBefore != "" {
			other, ok := seen[field.NotBefore]
			if !ok || !timeTypes[other.Type] || !timeTypes[field.Type] && field.Type != "repeat" {
				out = append(
					out,
					fmt.Sprintf(
						"%s: not_before must name another date/datetime field of this type, got %q",
						where,
						field.NotBefore,
					),
				)
			}
		}
		if field.Default != nil && field.HasFields() {
			out = append(out, where+": a list or an object has no default")
		} else if field.Default != nil && !isPresetDefault(field) {
			if err := checkFieldValue(field, field.Default, nil); err != nil {
				out = append(out, fmt.Sprintf("%s: invalid default: %v", where, err))
			}
		}
	}
	return out
}

// suggestProblems checks what a field suggests (see FieldDef.Suggest): names, for a field of text, and the field that
// holds the type of fields after a colon, one that suggests types; barriers, for a field of blocks.
func suggestProblems(where string, field FieldDef, fields map[string]FieldDef) []string {
	if field.Suggest == "" {
		return nil
	}
	kind, typeField, named := strings.Cut(field.Suggest, ":")
	switch {
	case field.Suggest == "barriers" && field.Type == "blocks":
		return nil
	case field.Suggest == "barriers":
		return []string{where + ": only a field of type blocks suggests barriers"}
	case field.Type != "text":
		return []string{where + ": only a field of type text has \"suggest\""}
	case kind == "types" && !named, field.Suggest == "form-fields":
		return nil
	case kind != "fields" && kind != "date-fields":
		return []string{fmt.Sprintf("%s: suggest must be types, fields, date-fields or form-fields, got %q", where,
			field.Suggest)}
	case named && fields[typeField].Suggest != "types":
		return []string{fmt.Sprintf("%s: suggest names a field that suggests types after the colon, got %q", where,
			typeField)}
	}
	return nil
}

// referenceTargets are what a field "references" can be limited to (see FieldDef.Only).
var referenceTargets = map[string]bool{"page": true, "media": true}

// referencesProblems checks what only a field "references" has: "only", "types" (which a field "elements" has too),
// and "min" and "max" as numbers of entries. Whether the types of "types" are defined is for the Registry to say (see
// unknownTypes).
func referencesProblems(where string, field FieldDef) []string {
	if field.Type != "references" {
		var out []string
		if field.Only != "" {
			out = append(out, where+": only a field of type references has \"only\"")
		}
		if len(field.Types) > 0 && field.Type != "elements" {
			out = append(out, where+": only a field of type references or elements has \"types\"")
		}
		return out
	}
	var out []string
	if field.Only != "" && !referenceTargets[field.Only] {
		out = append(out, fmt.Sprintf("%s: only must be page or media, got %q", where, field.Only))
	}
	if len(field.Types) > 0 && field.Only == "media" {
		out = append(out, where+": types limits the pages, which only: media leaves out")
	}
	if slices.Contains(field.Types, "") {
		out = append(out, where+": types names a type without a name")
	}
	whole := func(n *float64, least float64) bool {
		return n == nil || *n == float64(int(*n)) && *n >= least && *n <= maxReferences
	}
	if !whole(field.Min, 0) || !whole(field.Max, 1) {
		out = append(out,
			fmt.Sprintf("%s: min and max are numbers of entries, whole and at most %d", where, maxReferences))
	} else if field.Min != nil && field.Max != nil && *field.Min > *field.Max {
		out = append(out, where+": min is more than max")
	}
	return out
}

// isPresetDefault: a default the editor fills in when it creates a page, not a value of its own: "today" for a date
// field (the day the page is created), "now" for a field of a date with a time (the minute it is created) and "here"
// for a folder field (the folder the page is created in, which a list page usually shows).
func isPresetDefault(f FieldDef) bool {
	return timeTypes[f.Type] && f.Default == "today" || f.Type == "datetime" && f.Default == "now" ||
		f.Type == "directory" && f.Default == "here"
}

// mergeFields returns base with the fields of over added; a field of over with the name of one in base replaces it in
// place.
func mergeFields(base, over []FieldDef) []FieldDef {
	out := append([]FieldDef{}, base...)
	for _, field := range over {
		replaced := false
		for i := range out {
			if out[i].Name == field.Name {
				out[i], replaced = field, true
				break
			}
		}
		if !replaced {
			out = append(out, field)
		}
	}
	return out
}

// Limits of the kinds "tags" and "references".
const (
	maxTags       = 50
	maxTagLength  = 80
	maxReferences = 100
	// maxPhone is the most characters of a phone number.
	maxPhone = 40
)

// directoryRe matches a folder path inside a site: "/" or "/posts" or "/news/2026" (no dots, no empty segments).
var directoryRe = regexp.MustCompile(`^/([A-Za-z0-9_-]+(/[A-Za-z0-9_-]+)*)?$`)

// numberOf reads a number from the kinds of value YAML and JSON produce (and from text such as "3").
func numberOf(value any) (float64, bool) {
	switch x := value.(type) {
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float64:
		return x, true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return n, err == nil
	}
	return 0, false
}

// isEmpty: nothing, blank text or an empty list.
func isEmpty(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(typed) == ""
	case []any:
		return len(typed) == 0
	case map[string]any:
		for _, inner := range typed {
			if !isEmpty(inner) {
				return false
			}
		}
		return true
	}
	return false
}

// isLink reports whether u is a web address with a host, or a mailto: or tel: address.
func isLink(u *url.URL) bool {
	web := (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
	other := (u.Scheme == "mailto" || u.Scheme == "tel") && u.Opaque != ""
	return web || other
}

// CheckValue says what is wrong with a value that is not empty for the kind of the field, as publishing checks it; nil
// where nothing is. A time without an offset is read in UTC.
func (f FieldDef) CheckValue(value any) error { return checkFieldValue(f, value, nil) }

// checkFieldValue checks a non-empty value against the kind of the field.
func checkFieldValue(field FieldDef, value any, loc *time.Location) error {
	switch field.Type {
	case "text", "textarea", "blocks":
		text, ok := value.(string)
		if !ok {
			return fmt.Errorf("must be text")
		}
		return checkText(field, text)
	case "image":
		return checkImage(value)
	case "url":
		return checkURL(value)
	case "email":
		return checkEmail(value)
	case "phone":
		return checkPhone(value)
	case "color":
		if text, ok := value.(string); !ok || !colorPattern.MatchString(text) {
			return fmt.Errorf("must be a color like #1d5fa8 (# and six hexadecimal digits)")
		}
	case "time":
		if _, ok := model.ParseClock(value); !ok {
			return fmt.Errorf("must be a time of day like 19:30 (hours and minutes of 24 hours)")
		}
	case "number", "range":
		return checkNumber(field, value)
	case "directory":
		if s, ok := value.(string); !ok || !directoryRe.MatchString(s) {
			return fmt.Errorf("must be a folder path of the site like /posts")
		}
	case "elements":
		// the content elements are checked as a whole by CheckElements
	case "tags":
		return checkTags(value)
	case "references":
		return checkReferences(field, value)
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("must be true or false")
		}
	case "select":
		return checkSelect(field, value)
	case "datetime", "date":
		return checkTime(field, value, loc)
	case "focus":
		if _, ok := media.ParseFocus(value); !ok {
			return fmt.Errorf("must be a point of the image like 40%% 30%% (from the left, from the top)")
		}
	case "ratio":
		if text, ok := value.(string); !ok || !ratioPattern.MatchString(text) {
			return fmt.Errorf("must be an aspect ratio like 16:9")
		}
	case "repeat":
		_, err := model.ParseRepeat(value)
		return err
	case "date-notes":
		_, err := model.ParseDateNotes(value)
		return err
	case "list":
		if problems := checkList(field, value, loc); len(problems) > 0 {
			return errors.New(problems[0])
		}
	case "object":
		if problems := checkObject(field, value, loc); len(problems) > 0 {
			return errors.New(problems[0])
		}
	}
	return nil
}

// checkImage: a reference to a medium of the site or of the library, or a web address.
func checkImage(value any) error {
	s, ok := value.(string)
	if !ok || !(strings.HasPrefix(s, "ref:/") || strings.HasPrefix(s, model.LibPrefix+"/") ||
		strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")) {
		return fmt.Errorf("must be a reference like ref:/media/bild.jpg or lib:/media/bild.jpg, or a web address")
	}
	return nil
}

// checkURL: a reference to a page or a file of the site, a file of the library, a web address, an e-mail address or a
// telephone number.
func checkURL(value any) error {
	text, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be a link")
	}
	if strings.HasPrefix(text, "ref:/") || strings.HasPrefix(text, model.LibPrefix+"/") {
		return nil
	}
	if u, err := url.Parse(text); err != nil || !isLink(u) {
		return fmt.Errorf("must be a link (https://…, mailto:…, tel:…, ref:/… or lib:/…)")
	}
	return nil
}

// checkEmail: an e-mail address alone (ada@example.org), without a name and without "mailto:", which a page adds where
// it links to it.
func checkEmail(value any) error {
	text, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be an e-mail address")
	}
	address, err := mail.ParseAddress(text)
	if err != nil || address.Name != "" || address.Address != text || !strings.Contains(text, ".") {
		return fmt.Errorf("must be an e-mail address like ada@example.org")
	}
	return nil
}

// phonePattern is a phone number as people write it: digits, spaces and + ( ) - / ., a + only at its beginning.
var phonePattern = regexp.MustCompile(`^\+?[0-9 ()./-]+$`)

// checkPhone: a phone number of at least three digits and at most maxPhone characters, without "tel:", which a page
// adds where it links to it.
func checkPhone(value any) error {
	text, ok := value.(string)
	digits := 0
	for _, char := range text {
		if char >= '0' && char <= '9' {
			digits++
		}
	}
	if !ok || !phonePattern.MatchString(text) || digits < 3 || len(text) > maxPhone {
		return fmt.Errorf("must be a phone number like +49 30 1234567 (digits, spaces and + ( ) - / .)")
	}
	return nil
}

// colorPattern is a color as a field "color" holds it: # and six hexadecimal digits, as the color input of a browser
// gives it.
var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// checkTags: a list of at most maxTags short texts.
func checkTags(value any) error {
	list, ok := value.([]any)
	if !ok {
		return fmt.Errorf("must be a list of short texts (tags)")
	}
	if len(list) > maxTags {
		return fmt.Errorf("may have at most %d entries", maxTags)
	}
	for _, item := range list {
		if tag, isText := item.(string); !isText || strings.TrimSpace(tag) == "" || len(tag) > maxTagLength {
			return fmt.Errorf("must be a list of short texts (up to %d characters each)", maxTagLength)
		}
	}
	return nil
}

// checkReferences: a list of references to pages of the site (ref:/posts/a) and to files of the site
// (ref:/media/a.jpg) or of the library (lib:/media/a.jpg), each once, as many as the field allows (never more than
// maxReferences), and only pages or only files where the field says so (see FieldDef.Only). Whether they lead anywhere
// is for the link check to say.
func checkReferences(field FieldDef, value any) error {
	list, ok := value.([]any)
	if !ok {
		return fmt.Errorf("must be a list of references (ref:/…)")
	}
	most := maxReferences
	if field.Max != nil {
		most = int(*field.Max)
	}
	switch {
	case len(list) > most:
		return fmt.Errorf("may have at most %d entries", most)
	case field.Min != nil && len(list) < int(*field.Min):
		return fmt.Errorf("must have at least %d entries", int(*field.Min))
	}
	seen := map[string]bool{}
	for _, item := range list {
		ref, _ := item.(string)
		kind := referenceKind(ref)
		switch {
		case kind == "":
			return fmt.Errorf("must be a list of references to pages or files (ref:/…, lib:/…)")
		case field.Only == "page" && kind != "page":
			return fmt.Errorf("may only name pages (like ref:/posts/hello), not %s", ref)
		case field.Only == "media" && kind != "media":
			return fmt.Errorf("may only name files (like ref:/media/photo.jpg), not %s", ref)
		case seen[ref]:
			return fmt.Errorf("names %s twice", ref)
		}
		seen[ref] = true
	}
	return nil
}

// referenceKind says what a reference leads to: "page" for a page of the site (ref:/posts/a, also with an anchor),
// "media" for a file of the site (ref:/media/a.jpg) or of the library (lib:/media/a.jpg), "" for anything else. A page
// is named without an extension, a file with one.
func referenceKind(ref string) string {
	switch {
	case strings.HasPrefix(ref, model.LibPrefix+"/") && path.Ext(ref) != "":
		return "media"
	case strings.HasPrefix(ref, "ref:/"):
		target, _, _ := strings.Cut(strings.TrimPrefix(ref, "ref:"), "#")
		if path.Ext(target) != "" {
			return "media"
		}
		return "page"
	}
	return ""
}

// checkSelect: one of the options of the field; for a field of several (Multiple) a list of some of them, each once.
func checkSelect(field FieldDef, value any) error {
	if field.Multiple {
		list, ok := value.([]any)
		if !ok {
			return fmt.Errorf("must be a list of some of %s", strings.Join(field.Options, ", "))
		}
		seen := map[string]bool{}
		for _, item := range list {
			option, _ := item.(string)
			switch {
			case !slices.Contains(field.Options, option):
				return fmt.Errorf("must be a list of some of %s", strings.Join(field.Options, ", "))
			case seen[option]:
				return fmt.Errorf("names %s twice", option)
			}
			seen[option] = true
		}
		return nil
	}
	s, ok := value.(string)
	if !ok {
		return fmt.Errorf("must be text")
	}
	if !slices.Contains(field.Options, s) {
		return fmt.Errorf("must be one of %s", strings.Join(field.Options, ", "))
	}
	return nil
}

// checkTime: a date (type "date"), or a date with or without a time (type "datetime"), read in loc.
func checkTime(field FieldDef, value any, loc *time.Location) error {
	_, dateOnly, ok := model.ParseTime(value, loc)
	switch {
	case !ok && field.Type == "date":
		return fmt.Errorf("must be a date like 2026-10-24")
	case !ok:
		return fmt.Errorf("must be a date and time like 2026-10-24T20:00 (or just a date like 2026-10-24)")
	case field.Type == "date" && !dateOnly:
		return fmt.Errorf("must be a date like 2026-10-24 (without a time)")
	}
	return nil
}

// Lines are the lines of a text field that lists something one per line (the options of a choice in a form, see the
// element form-choice): without the spaces around each, without the empty ones and without repeats.
func Lines(value any) []string {
	text, _ := value.(string)
	var out []string
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line != "" && !slices.Contains(out, line) {
			out = append(out, line)
		}
	}
	return out
}
