// Package schema describes what the content of a site is made of: the page types and their fields, the content
// elements, and the metadata every page, file and folder can have. From these definitions come the input fields of the
// editor, the presets of new pages and the check at publish time. Fields outside a definition stay allowed: a new field
// is used in a template and, if it should get an input field and a check, added to the definition with one line.
//
//	types:
//	  event:
//	    title: Event
//	    fields:
//	      - {name: start, label: Start, type: datetime, required: true}
//	      - {name: end, label: End, type: datetime, not_before: start}
//	      - {name: ticket_url, label: Ticket link, type: url}
//
// The definitions come from sources: the core of Camus (core.yaml, see Core), which every site has, then the extensions
// a site uses (their types.yaml), then its theme (only translations). A Registry puts the sources of a site together.
// The types therefore belong to Camus and its extensions, not to a theme: switching the theme keeps them. A source
// says what it means: types and elements of its own (sections types and elements), or fields for those of another
// (sections extend and extend_elements):
//
//	extend:
//	  event:
//	    fields:
//	      - {name: speakers, label: Speakers, type: references, only: page}
package schema

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// Source is one contributor of definitions: the core, an extension, or a theme (translations only). All sections are
// optional.
type Source struct {
	// Name says where the definitions come from in messages ("core", "extension club").
	Name string `yaml:"-"`
	// Meta describes the fields of the "meta" section that every page can have, whatever its type (the core defines
	// "date"). A type adds its own under types.<type>.meta or turns these off with inherit_meta: false; a later source
	// can add shared fields of its own here.
	Meta []FieldDef `yaml:"meta"`
	// MetaGroups are tabs of the form of the shared metadata, as those of a type (TypeDef.Groups): a shared field names
	// the one it is in. A type adds its own (TypeDef.MetaGroups), a later source adds to them.
	MetaGroups []GroupDef `yaml:"meta_groups"`
	// Types describes the page types of the source and their fields: its own, which no other source of a site may
	// define as well.
	Types map[string]TypeDef `yaml:"types"`
	// Elements describes the content elements of the source an editor can put on a page (text, a list of posts,
	// columns, ...), likewise its own. See elements.go.
	Elements map[string]TypeDef `yaml:"elements"`
	// Extend adds fields to page types another source of a site defines, ExtendElements to its content elements.
	Extend         map[string]Addition `yaml:"extend"`
	ExtendElements map[string]Addition `yaml:"extend_elements"`
	// ElementDisplay are the settings every content element has besides its own: those of the core say where a link
	// leads to it (an anchor), the area it stands on and the time it is shown from and until (see ElementShown). The
	// Registry adds them to every element but those of a form (NamedOnly), on a tab of their own.
	ElementDisplay *ElementDisplay `yaml:"element_display"`
	// ElementCategories are the categories under which the dialog that adds an element shows the elements, in their
	// order: Text, Media, Highlights and so on in the core. An element names the one it belongs to
	// (TypeDef.Category); a later source adds categories of its own after those before it.
	ElementCategories []GroupDef `yaml:"element_categories"`
	// Files and Folders describe the metadata of the files (images, documents, ...) and of the folders of a site, which
	// lie beside them in a folder "_meta" (see model.IsMetaFile): files.meta and folders.meta. A later source adds
	// fields to them like to the shared meta.
	Files   MetaSection `yaml:"files"`
	Folders MetaSection `yaml:"folders"`
	// Translations carries the texts above (titles and descriptions of types and elements, labels and help texts of
	// fields, labels of select options), and those of the templates that go with them, in further languages: language
	// code → text as written → translation.
	Translations map[string]map[string]string `yaml:"translations"`
	// Plurals are the forms of the texts of Translations that have a number in them, where a source has them (the
	// language packs, see langpack.Set.Source): language code → text as written → plural category ("one", "few" …, or
	// "=1") → form.
	Plurals map[string]map[string]map[string]string `yaml:"-"`
	// Editable: the source is an extension made in the editorial UI, which brings no views; the fields it adds to the
	// types of other sources are marked ByKind.
	Editable bool `yaml:"-"`
}

// ElementDisplay is the section element_display of a source: the tabs of the form of an element (the first for its own
// fields, the others for these) and the fields, each in one of the others.
type ElementDisplay struct {
	Groups []GroupDef `yaml:"groups"`
	Fields []FieldDef `yaml:"fields"`
}

// elementsWithAnchor are the elements that have an anchor of their own, which the anchor of ElementDisplay would
// contradict: a form goes back to its own after it was sent.
var elementsWithAnchor = map[string]bool{"form": true}

// ElementHasAnchor says whether an element has an anchor of its own, and so none of its display.
func ElementHasAnchor(name string) bool { return elementsWithAnchor[name] }

// MetaSection is the section "files" or "folders" of a source.
type MetaSection struct {
	Meta []FieldDef `yaml:"meta"`
}

// Addition is what a source adds to a type or an element of another source (sections extend and extend_elements):
// fields, and for a type fields of its metadata, with new names that are not required, so that the pages written for
// the other source keep passing. Its title, description and kind stay the other source's.
type Addition struct {
	Fields []FieldDef `yaml:"fields"`
	Meta   []FieldDef `yaml:"meta"`
	// Groups are tabs it adds to the form of a type (see TypeDef.Groups), after those the type has, MetaGroups to the
	// form of its metadata; the fields it adds can be in them.
	Groups     []GroupDef `yaml:"groups"`
	MetaGroups []GroupDef `yaml:"meta_groups"`
}

var languageRe = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z]{2})?$`)

// Problems checks the definitions of the source itself (names, kinds of fields, defaults, language codes).
func (s *Source) Problems() []string {
	out := append(defsProblems("type", s.Types), defsProblems("element", s.Elements)...)
	out = append(out, additionsProblems("extend", "type", s.Extend, s.Types)...)
	out = append(out, additionsProblems("extend_elements", "element", s.ExtendElements, s.Elements)...)
	out = append(out, fieldsProblems("shared meta", s.Meta)...)
	out = append(out, fieldsProblems("files meta", s.Files.Meta)...)
	out = append(out, fieldsProblems("folders meta", s.Folders.Meta)...)
	if s.ElementDisplay != nil {
		out = append(out, fieldsProblems("element display", s.ElementDisplay.Fields)...)
	}
	out = append(out, s.misplacedReferring()...)
	out = append(out, groupListProblems("element_categories:", s.ElementCategories)...)
	for _, lang := range sortedKeys(s.Translations) {
		if !languageRe.MatchString(lang) {
			out = append(out, fmt.Sprintf("translations: %q is not a language code (like de or pt-BR)", lang))
		}
	}
	return out
}

// Registry holds the definitions that apply for a site: those of its sources, merged in order. A type or an element is
// defined by one source alone: another that defines it as well is left out and reported, naming both, so that two
// extensions that each mean a "home" of their own never silently become one. The other sources add to it under extend
// and extend_elements (see Addition), once every source has defined its own, so that the order of the extensions does
// not matter for it; an addition to what no source defines is left out and reported. Shared meta fields, and the
// metadata fields of files and folders, are added like fields. Translations are overlaid entry by entry. A Registry is
// not changed after NewRegistry.
type Registry struct {
	types        map[string]TypeDef
	elements     map[string]TypeDef
	categories   []GroupDef
	meta         []FieldDef
	metaGroups   []GroupDef
	fileMeta     []FieldDef
	folderMeta   []FieldDef
	translations map[string]map[string]string
	plurals      map[string]map[string]map[string]string
	problems     []string
}

// NewRegistry merges the sources in the given order; nil sources are skipped. For a site that is the core first, then
// its extensions.
func NewRegistry(sources ...*Source) *Registry {
	registry := &Registry{
		types:        map[string]TypeDef{},
		elements:     map[string]TypeDef{},
		translations: map[string]map[string]string{},
		plurals:      map[string]map[string]map[string]string{},
	}
	for _, source := range sources {
		if source == nil {
			continue
		}
		for _, name := range sortedKeys(source.Types) {
			registry.define("type", name, registry.types, source.Types[name], source.Name)
		}
		for _, name := range sortedKeys(source.Elements) {
			registry.define("element", name, registry.elements, source.Elements[name], source.Name)
		}
		registry.categories = registry.addGroups(
			source.Name+": element_categories", registry.categories, source.ElementCategories)
		registry.meta = registry.addFields(source.Name+": shared meta", registry.meta, nil, source.Meta)
		registry.metaGroups = registry.addGroups(source.Name+": shared meta", registry.metaGroups, source.MetaGroups)
		registry.fileMeta = registry.addFields(source.Name+": files meta", registry.fileMeta, nil, source.Files.Meta)
		registry.folderMeta = registry.addFields(
			source.Name+": folders meta", registry.folderMeta, nil, source.Folders.Meta)
		for lang, texts := range source.Translations {
			if registry.translations[lang] == nil {
				registry.translations[lang] = map[string]string{}
			}
			for text, translated := range texts {
				registry.translations[lang][text] = translated
				if forms := source.Plurals[lang][text]; forms != nil {
					if registry.plurals[lang] == nil {
						registry.plurals[lang] = map[string]map[string]string{}
					}
					registry.plurals[lang][text] = forms
				} else {
					delete(registry.plurals[lang], text) // a later source translates it without forms
				}
			}
		}
	}
	for _, source := range sources {
		if source == nil {
			continue
		}
		for _, name := range sortedKeys(source.Extend) {
			addition := source.Extend[name]
			if source.Editable {
				addition.Fields = markedByKind(addition.Fields)
			}
			registry.extend("type", name, registry.types, addition, source.Name)
		}
		for _, name := range sortedKeys(source.ExtendElements) {
			registry.extend("element", name, registry.elements, source.ExtendElements[name], source.Name)
		}
	}
	registry.addDisplay(sources)
	registry.problems = append(registry.problems, registry.unknownTypes()...)
	registry.problems = append(registry.problems, registry.referringProblems()...)
	registry.problems = append(registry.problems, registry.changeProblems()...)
	registry.problems = append(registry.problems, registry.unknownCategories()...)
	registry.problems = append(registry.problems, registry.layoutProblems()...)
	return registry
}

// addDisplay adds the settings of element_display of the sources to every element but the fields of a form
// (NamedOnly): their fields after its own, unless it has one of the name, and their tabs after its first, which holds
// its own fields.
func (r *Registry) addDisplay(sources []*Source) {
	var groups []GroupDef
	var fields []FieldDef
	for _, source := range sources {
		if source == nil || source.ElementDisplay == nil {
			continue
		}
		groups = r.addGroups(source.Name+": element display", groups, source.ElementDisplay.Groups)
		fields = r.addFields(source.Name+": element display", fields, nil, source.ElementDisplay.Fields)
	}
	if len(fields) == 0 {
		return
	}
	for _, name := range sortedKeys(r.elements) {
		def := r.elements[name]
		if def.NamedOnly {
			continue
		}
		own := slices.Clone(def.Fields)
		for _, field := range fields {
			if !hasField(own, field.Name) && !(field.Name == "anchor" && elementsWithAnchor[name]) {
				def.Fields = append(def.Fields, field)
			}
		}
		if len(def.Groups) == 0 {
			def.Groups = slices.Clone(groups)
		} else if len(groups) > 1 {
			def.Groups = append(slices.Clone(def.Groups), groups[1:]...)
		}
		r.elements[name] = def
	}
}

// unknownTypes names the types a field "references" is limited to (types), and those a feed lists, that none of the
// sources defines: the pickers of the field would offer no page, the feed would list none.
func (r *Registry) unknownTypes() []string {
	var out []string
	var check func(where string, fields []FieldDef)
	check = func(where string, fields []FieldDef) {
		for _, field := range fields {
			if field.HasFields() {
				check(fmt.Sprintf("%s: %s %q", where, field.Type, field.Name), field.Fields)
			}
			for _, name := range field.Types {
				if field.Type == "elements" {
					if _, known := r.elements[name]; !known {
						out = append(out, fmt.Sprintf("%s: field %q: types names the element %q, which is defined by "+
							"none of the core and the extensions of the site", where, field.Name, name))
					}
					continue
				}
				if _, known := r.types[name]; name != "" && !known {
					out = append(out, fmt.Sprintf("%s: field %q: types names %q, which is defined by none of the core "+
						"and the extensions of the site", where, field.Name, name))
				}
			}
		}
	}
	for _, name := range sortedKeys(r.types) {
		def := r.types[name]
		check(fmt.Sprintf("%s: type %q", def.Origin, name), append(append([]FieldDef{}, def.Fields...), def.Meta...))
		if def.Feed != nil {
			for _, listed := range def.Feed.Types {
				if _, known := r.types[listed]; listed != "" && !known {
					out = append(out, fmt.Sprintf("%s: type %q: its feed lists %q, which is defined by none of the "+
						"core and the extensions of the site", def.Origin, name, listed))
				}
			}
		}
	}
	for _, name := range sortedKeys(r.elements) {
		def := r.elements[name]
		check(fmt.Sprintf("%s: element %q", def.Origin, name), def.Fields)
	}
	check("shared meta", r.meta)
	return out
}

// unknownCategories names the categories elements belong to that none of the sources defines: the dialog that adds an
// element shows such an element after the categories, as one without a category.
func (r *Registry) unknownCategories() []string {
	var out []string
	defined := func(category string) bool {
		return slices.ContainsFunc(r.categories, func(g GroupDef) bool { return g.Name == category })
	}
	for _, name := range sortedKeys(r.elements) {
		def := r.elements[name]
		if def.Category != "" && !defined(def.Category) {
			out = append(out, fmt.Sprintf("%s: element %q: its category %q is defined by none of the core and the "+
				"extensions of the site (under element_categories)", def.Origin, name, def.Category))
		}
	}
	return out
}

// extendSection names the section in which a source adds to a type or an element of another.
var extendSection = map[string]string{"type": "extend", "element": "extend_elements"}

// define adds the definition of a type or an element, unless another source defines it already.
func (r *Registry) define(kind, name string, defs map[string]TypeDef, def TypeDef, by string) {
	if base, exists := defs[name]; exists {
		r.problems = append(r.problems, fmt.Sprintf(
			"%s: %s %q is defined by %s already (to add fields to it, name it under %s)",
			by, kind, name, base.Origin, extendSection[kind]))
		return
	}
	def.Origin = by
	defs[name] = def
}

// extend adds what a source says under extend or extend_elements to the definition of another source.
func (r *Registry) extend(kind, name string, defs map[string]TypeDef, addition Addition, by string) {
	base, exists := defs[name]
	if !exists {
		r.problems = append(r.problems, fmt.Sprintf(
			"%s: %s: %s %q is defined by none of the core and the extensions of the site",
			by, extendSection[kind], kind, name))
		return
	}
	where := fmt.Sprintf("%s: %s %q of %s", by, kind, name, base.Origin)
	var shared []FieldDef
	if kind == "type" {
		shared = r.meta
	}
	base.Fields = r.addFields(where, base.Fields, nil, addition.Fields)
	base.Groups = r.addGroups(where, base.Groups, addition.Groups)
	base.Meta = r.addFields(where+" meta", base.Meta, shared, addition.Meta)
	base.MetaGroups = r.addGroups(where+" meta", base.MetaGroups, addition.MetaGroups)
	defs[name] = base
}

// addFields adds fields with new names that are not required, at the end or where they say (see placed); others are
// reported. also lists further names that count as taken.
func (r *Registry) addFields(where string, base, also, more []FieldDef) []FieldDef {
	out := append([]FieldDef{}, base...)
	for _, field := range more {
		switch {
		case hasField(out, field.Name) || hasField(also, field.Name):
			r.problems = append(
				r.problems,
				fmt.Sprintf("%s: field %q exists already and cannot be defined again", where, field.Name),
			)
		case field.Required:
			r.problems = append(
				r.problems,
				fmt.Sprintf(
					"%s: the added field %q cannot be required (the pages written without it would fail)",
					where,
					field.Name,
				),
			)
		default:
			out = r.placed(where, out, field)
		}
	}
	return out
}

// placed puts a field added to a type where it says (FieldDef.After, Before): right after the field it names, after
// those added there before it, so that they keep their order, or right before it; at the end where it names none. A
// field it names that the type does not have is reported, and it goes at the end.
func (r *Registry) placed(where string, fields []FieldDef, field FieldDef) []FieldDef {
	name, side := field.After, "after"
	if name == "" {
		name, side = field.Before, "before"
	}
	if name == "" {
		return append(fields, field)
	}
	at := slices.IndexFunc(fields, func(other FieldDef) bool { return other.Name == name })
	if at < 0 {
		r.problems = append(r.problems, fmt.Sprintf("%s: field %q is to stand %s %q, which it does not have", where,
			field.Name, side, name))
		return append(fields, field)
	}
	if side == "after" {
		for at++; at < len(fields) && fields[at].After == name; at++ {
		}
	}
	return slices.Insert(fields, at, field)
}

// addGroups adds groups with new names after those of a type; others are reported.
func (r *Registry) addGroups(where string, base, more []GroupDef) []GroupDef {
	out := append([]GroupDef{}, base...)
	for _, group := range more {
		if slices.ContainsFunc(out, func(g GroupDef) bool { return g.Name == group.Name }) {
			r.problems = append(r.problems, fmt.Sprintf("%s: group %q exists already", where, group.Name))
			continue
		}
		out = append(out, group)
	}
	return out
}

// markedByKind is a copy of fields, each marked ByKind.
func markedByKind(fields []FieldDef) []FieldDef {
	out := make([]FieldDef, len(fields))
	for i, field := range fields {
		field.ByKind = true
		out[i] = field
	}
	return out
}

func hasField(fields []FieldDef, name string) bool {
	for _, f := range fields {
		if f.Name == name {
			return true
		}
	}
	return false
}

// Problems returns what later sources tried to change about the definitions of earlier ones (left out of the registry).
func (r *Registry) Problems() []string { return append([]string{}, r.problems...) }

// Types returns the page types (a copy: the caller may change it).
func (r *Registry) Types() map[string]TypeDef { return copyDefs(r.types) }

// TypeNames returns the names of the page types, sorted.
func (r *Registry) TypeNames() []string { return sortedKeys(r.types) }

// Type returns the definition of one page type.
func (r *Registry) Type(name string) (TypeDef, bool) {
	def, ok := r.types[name]
	return def, ok
}

// Areas returns the areas of content elements a page of the type has: every field of type "elements" of its definition,
// and "elements", which every page has whether or not its type defines it (as one that is not inherited).
func (r *Registry) Areas(typeName string) []FieldDef {
	var out []FieldDef
	for _, f := range r.types[typeName].Fields {
		if f.Type == "elements" {
			out = append(out, f)
		}
	}
	if !slices.ContainsFunc(out, func(f FieldDef) bool { return f.Name == "elements" }) {
		out = append(out, FieldDef{Name: "elements", Type: "elements"})
	}
	return out
}

// ElementsOf returns the elements an area holds (see FieldDef.Types): those it names, else every element but those that
// are NamedOnly.
func (r *Registry) ElementsOf(area FieldDef) map[string]TypeDef {
	out := map[string]TypeDef{}
	for name, def := range r.elements {
		if len(area.Types) > 0 && slices.Contains(area.Types, name) || len(area.Types) == 0 && !def.NamedOnly {
			out[name] = def
		}
	}
	return out
}

// InheritMeta is the key of the metadata in which a page says what it takes of the areas it inherits (see
// FieldDef.Inherit): per area false (nothing: only its own elements) or {hide: [ids]} (the inherited elements it does
// not show).
const InheritMeta = "inherit"

// checkInherit checks the metadata "inherit" against the areas of the type.
func checkInherit(value any, areas []FieldDef) []string {
	if value == nil {
		return nil
	}
	settings, ok := value.(map[string]any)
	if !ok {
		return []string{`meta "inherit" must name areas: {sidebar: false} or {sidebar: {hide: [id, …]}}`}
	}
	var out []string
	for _, name := range sortedKeys(settings) {
		inherited := slices.ContainsFunc(areas, func(f FieldDef) bool { return f.Name == name && f.Inherit })
		where := fmt.Sprintf("meta \"inherit\" %q", name)
		switch setting := settings[name].(type) {
		case bool:
			if setting {
				out = append(out, where+": true is the default, only false (nothing inherited) can be written")
			}
		case map[string]any:
			hide, isList := setting["hide"].([]any)
			if len(setting) != 1 || !isList {
				out = append(out, where+": must be {hide: [id, …]}")
				continue
			}
			for _, id := range hide {
				if text, isText := id.(string); !isText || !ElementIDPattern.MatchString(text) {
					out = append(out, where+": hide must list ids of elements")
					break
				}
			}
		default:
			out = append(out, where+": must be false or {hide: [id, …]}")
		}
		if !inherited {
			out = append(out, where+": the type has no area of that name that is inherited")
		}
	}
	return out
}

// Elements returns the content element types (a copy).
func (r *Registry) Elements() map[string]TypeDef { return copyDefs(r.elements) }

// ElementCategories returns the categories of the elements, those of the core first (a copy).
func (r *Registry) ElementCategories() []GroupDef { return slices.Clone(r.categories) }

// Translations returns the translations of all sources (a copy).
func (r *Registry) Translations() map[string]map[string]string {
	out := make(map[string]map[string]string, len(r.translations))
	for lang, texts := range r.translations {
		out[lang] = make(map[string]string, len(texts))
		for text, translated := range texts {
			out[lang][text] = translated
		}
	}
	return out
}

// Translate returns a text in a language: its translation from the sources, or the text as written.
func (r *Registry) Translate(lang, text string) string {
	if translated := r.translations[lang][text]; translated != "" {
		return translated
	}
	return text
}

// Plural is the forms of the translation of a text with a number in it into lang, by plural category (see
// Source.Plurals); nil where it has none.
func (r *Registry) Plural(lang, text string) map[string]string { return r.plurals[lang][text] }

// Meta returns the fields of the "meta" section a page of the given type has: the shared ones, then the ones the type
// adds (a field with the name of a shared one replaces it in place). A type with inherit_meta: false has only its own.
// Meta("") gives the shared ones.
func (r *Registry) Meta(typeName string) []FieldDef {
	shared := r.meta
	def := r.types[typeName]
	if def.InheritMeta != nil && !*def.InheritMeta {
		shared = nil
	}
	return mergeFields(shared, def.Meta)
}

// MetaGroups are the tabs of the form of the metadata of a page of a type (with "", of a page without a known type):
// those of the shared metadata, unless the type leaves it out, then its own (TypeDef.MetaGroups). One with the name of
// a shared one is left out, which the check of the layout names.
func (r *Registry) MetaGroups(typeName string) []GroupDef {
	shared := r.metaGroups
	def := r.types[typeName]
	if def.InheritMeta != nil && !*def.InheritMeta {
		shared = nil
	}
	out := append([]GroupDef{}, shared...)
	for _, group := range def.MetaGroups {
		if !slices.ContainsFunc(out, func(other GroupDef) bool { return other.Name == group.Name }) {
			out = append(out, group)
		}
	}
	return out
}

// Sharing says what a translation of a page of a type shows as its original has it (see FieldDef.Translated): the
// fields and the meta fields it shares as a whole, and, entry by entry, the lists of entries it has texts of its own
// in (see Entries). Fields outside the definition are the translation's own.
type Sharing struct {
	Fields []string
	Meta   []string
	Lists  map[string]Entries
}

// Shared is what a translation of a page of the type shares with its original (see Sharing).
func (r *Registry) Shared(typeName string) Sharing {
	var out Sharing
	for _, field := range r.types[typeName].Fields {
		if !field.Translated() {
			out.Fields = append(out.Fields, field.Name)
			continue
		}
		if field.Type != "list" {
			continue
		}
		if own, translated := entriesOf(field); !translated {
			out.Fields = append(out.Fields, field.Name)
		} else {
			if out.Lists == nil {
				out.Lists = map[string]Entries{}
			}
			out.Lists[field.Name] = own
		}
	}
	for _, f := range r.Meta(typeName) {
		if !f.Translated() {
			out.Meta = append(out.Meta, f.Name)
		}
	}
	return out
}

// FileMeta returns the fields of the metadata of a file (see Source.Files).
func (r *Registry) FileMeta() []FieldDef { return append([]FieldDef{}, r.fileMeta...) }

// FolderMeta returns the fields of the metadata of a folder (see Source.Folders).
func (r *Registry) FolderMeta() []FieldDef { return append([]FieldDef{}, r.folderMeta...) }

// CheckMeta checks the metadata of a file, or (folder=true) of a folder, against their fields. Values outside the
// fields are left alone.
func (r *Registry) CheckMeta(values map[string]any, folder bool, loc *time.Location) []string {
	if folder {
		return checkValues("", r.folderMeta, values, loc)
	}
	return append(checkValues("", r.fileMeta, values, loc), r.checkMetaTranslations(values[model.MetaTranslations])...)
}

// checkMetaTranslations checks the texts of the metadata of a file in other languages (model.MetaTranslations): a
// language code, and texts of fields a translation has of its own (alt, caption, credit; see FieldDef.Translated).
func (r *Registry) checkMetaTranslations(value any) []string {
	if value == nil {
		return nil
	}
	byLang, ok := value.(map[string]any)
	if !ok {
		return []string{`"translations" must map languages to texts`}
	}
	var out []string
	for _, lang := range sortedKeys(byLang) {
		if !languageRe.MatchString(lang) {
			out = append(out, fmt.Sprintf("translations: %q is not a language code (like de or pt-BR)", lang))
			continue
		}
		texts, ok := byLang[lang].(map[string]any)
		if !ok {
			out = append(out, fmt.Sprintf("translations.%s must map fields to texts", lang))
			continue
		}
		for _, name := range sortedKeys(texts) {
			i := slices.IndexFunc(r.fileMeta, func(f FieldDef) bool { return f.Name == name })
			switch _, isText := texts[name].(string); {
			case i < 0 || !r.fileMeta[i].Translated():
				out = append(out, fmt.Sprintf("translations.%s: %q is the same in every language", lang, name))
			case !isText:
				out = append(out, fmt.Sprintf("translations.%s: %q must be a text", lang, name))
			}
		}
	}
	return out
}

// checkValues checks values against a list of fields: required ones must be there, the others have to fit their kind if
// they are there, and a field whose condition the values do not meet is left alone (see FieldDef.Shown). prefix goes
// in front of every message ("meta ").
func checkValues(prefix string, fields []FieldDef, values map[string]any, loc *time.Location) []string {
	var out []string
	for _, field := range fields {
		if !field.Shown(values) {
			continue
		}
		value := values[field.Name]
		if isEmpty(value) {
			if field.Required {
				out = append(out, fmt.Sprintf("%s%q is required", prefix, field.label()))
			}
			continue
		}
		for _, problem := range valueProblems(field, value, loc) {
			out = append(out, prefix+problem)
		}
	}
	return out
}

// CheckModel checks a model against the definition of its type (required fields, kinds, order of times), its metadata
// against the meta fields of its type, and its content elements, with the conditions of the fields of a form, those in
// the entries of its lists and in its objects included. Types without a definition and fields outside it are left
// alone, and so are the fields a translation shares with its original (see FieldDef.Translated), which are checked in
// the original. loc is the time zone of the site.
func (r *Registry) CheckModel(mod *model.Model, loc *time.Location) []string {
	var out []string
	// The content elements of every area (see Areas); those of an area that is inherited each have an id.
	for _, area := range r.Areas(mod.Type) {
		if elements, has := mod.Fields[area.Name]; has && elements != nil {
			out = append(out, CheckElements(elements, r.ElementsOf(area), loc, area.Name)...)
			// the conditions of the fields of a form, and where the link to confirm an entry goes (see
			// FormConditionProblems, FormConfirmProblems)
			out = append(out, FormConditionProblems(elements, area.Name)...)
			out = append(out, FormConfirmProblems(mod.Fields, area.Name)...)
			if area.Inherit {
				out = append(out, checkElementIDs(elements, area.Name)...)
			}
		}
	}
	out = append(out, checkInherit(mod.Meta[InheritMeta], r.Areas(mod.Type))...)
	sharing := r.Shared(mod.Type)
	own := func(shared []string, defs []FieldDef) []FieldDef {
		if !mod.IsTranslation() {
			return defs
		}
		var kept []FieldDef
		for _, f := range defs {
			if !slices.Contains(shared, f.Name) {
				kept = append(kept, f)
			}
		}
		return kept
	}
	out = append(out, checkValues("meta ", own(sharing.Meta, r.Meta(mod.Type)), mod.Meta, loc)...)
	td, ok := r.types[mod.Type]
	if !ok {
		return out
	}
	out = append(out, r.nestedElementProblems(own(sharing.Fields, td.Fields), mod.Fields, "", loc)...)
	lists := sharing.Lists
	for _, field := range own(sharing.Fields, td.Fields) {
		if !shownIn(field, mod, sharing.Fields) {
			continue
		}
		value := mod.Fields[field.Name]
		translatedList, isTranslatedList := lists[field.Name]
		switch {
		case mod.IsTranslation() && isTranslatedList: // its texts by the ids of the entries of the original
			if !isEmpty(value) {
				for _, problem := range checkTranslatedList(field, translatedList, value, loc) {
					out = append(out, fmt.Sprintf("%q %s", field.label(), problem))
				}
			}
			continue
		case isEmpty(value):
			if field.Required {
				out = append(out, fmt.Sprintf("%q is required", field.label()))
			}
			continue
		}
		if problems := valueProblems(field, value, loc); len(problems) > 0 {
			out = append(out, problems...)
			continue
		}
		if problem := notBefore(td, field, mod.Fields, loc); problem != "" {
			out = append(out, problem)
		}
		if problem := repeatsFirst(field, mod.Fields, loc); problem != "" {
			out = append(out, problem)
		}
		if problem := notedDates(td, field, mod.Fields, loc); problem != "" {
			out = append(out, problem)
		}
	}
	return out
}

// nestedElementProblems checks the content elements in the entries of the lists and in the objects of values as those
// of an area are checked (see CheckElements), with the elements their field holds (see ElementsOf); where names the
// place of values in the page ("" for the fields of the page, whose areas CheckModel checks itself). A field whose
// condition its values do not meet is left out, as the page does not show it.
func (r *Registry) nestedElementProblems(fields []FieldDef, values map[string]any, where string, loc *time.Location,
) []string {
	var out []string
	for _, field := range fields {
		value := values[field.Name]
		if !field.Shown(values) || isEmpty(value) {
			continue
		}
		label := fmt.Sprintf("%s%q", where, field.label())
		switch field.Type {
		case "elements":
			if where != "" {
				out = append(out, CheckElements(value, r.ElementsOf(field), loc, label)...)
			}
		case "list":
			items, _ := value.([]any)
			for index, item := range items {
				if entry, ok := item.(map[string]any); ok {
					inner := fmt.Sprintf("%s entry %d: ", label, index+1)
					out = append(out, r.nestedElementProblems(field.Fields, entry, inner, loc)...)
				}
			}
		case "object":
			if object, ok := value.(map[string]any); ok {
				out = append(out, r.nestedElementProblems(field.Fields, object, label+": ", loc)...)
			}
		}
	}
	return out
}

// shownIn says whether a field of a page shows with the values of its fields (see FieldDef.Shown). In a translation, a
// condition on a field it shares with its original (shared) is the original's to meet, which the check of the
// translation does not see: the field is left to the check of the original, as the fields it shares are.
func shownIn(field FieldDef, mod *model.Model, shared []string) bool {
	if mod.IsTranslation() {
		for name := range field.When {
			if slices.Contains(shared, name) {
				return false
			}
		}
	}
	return field.Shown(mod.Fields)
}

// repeatsFirst says what is wrong with a rule of a recurring event (a field "repeat") for the first date it repeats
// (field.NotBefore): its last day before the start, say, or a change of a day that is none of its dates; "" where
// nothing is, or where the start cannot be read.
func repeatsFirst(field FieldDef, fields map[string]any, loc *time.Location) string {
	if field.Type != "repeat" || field.NotBefore == "" {
		return ""
	}
	rule, err := model.ParseRepeat(fields[field.Name])
	first, allDay, ok := model.ParseTime(fields[field.NotBefore], loc)
	if err != nil || rule == nil || !ok {
		return ""
	}
	if err := rule.Check(model.Span{Start: first, End: first, AllDay: allDay}, loc); err != nil {
		return fmt.Sprintf("%q %v", field.label(), err)
	}
	return ""
}

// notedDates says what is wrong with the notes on single dates of a series (a field "date-notes"): each must be on a
// date the rule of the event (its field "repeat") gives it. Without a rule and a first date beside them (in a
// translation, whose original has them) there is nothing to say.
func notedDates(td TypeDef, field FieldDef, fields map[string]any, loc *time.Location) string {
	if field.Type != "date-notes" {
		return ""
	}
	notes, err := model.ParseDateNotes(fields[field.Name])
	if err != nil || len(notes) == 0 {
		return ""
	}
	for _, other := range td.Fields {
		if other.Type != "repeat" || other.NotBefore == "" {
			continue
		}
		rule, err := model.ParseRepeat(fields[other.Name])
		first, allDay, ok := model.ParseTime(fields[other.NotBefore], loc)
		if err != nil || rule == nil || !ok {
			return ""
		}
		span := model.Span{Start: first, End: first, AllDay: allDay}
		if day, missing := rule.NoDate(span, loc, model.NotedDays(notes)); missing {
			return fmt.Sprintf("%q: %s is no date of the series", field.label(), day.Format(time.DateOnly))
		}
		return ""
	}
	return ""
}

// notBefore says so when the value of field lies before the field it must not be before (field.NotBefore: the end of
// an event before its start); "" when it does not, or when either cannot be read as a time.
func notBefore(td TypeDef, field FieldDef, fields map[string]any, loc *time.Location) string {
	if field.NotBefore == "" || isEmpty(fields[field.NotBefore]) {
		return ""
	}
	start, _, ok1 := model.ParseTime(fields[field.NotBefore], loc)
	end, endIsDate, ok2 := model.ParseTime(fields[field.Name], loc)
	if !ok1 || !ok2 {
		return ""
	}
	if endIsDate { // an end date applies until the end of the day
		end = end.AddDate(0, 0, 1).Add(-time.Nanosecond)
	}
	if !end.Before(start) {
		return ""
	}
	other := field.NotBefore
	for _, g := range td.Fields {
		if g.Name == field.NotBefore {
			other = g.label()
		}
	}
	return fmt.Sprintf("%q must not be before %q", field.label(), other)
}

func copyDefs(in map[string]TypeDef) map[string]TypeDef {
	out := make(map[string]TypeDef, len(in))
	for name, def := range in {
		out[name] = def
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
