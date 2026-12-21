package schema

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// A field "referring" is the other end of a field "references": a page of the type speaker has the sessions whose
// field speakers name it, a venue the events whose venue it is. The references stay where they are written, in the
// pages that name the other (one place, which the translations share, as they share every reference); the field only
// says that the pages of its type have that other end, under a name and a label of its own, so that the editor of such
// a page shows the pages that name it and changes them, and a page shows them as it shows references (see
// render.Env.Fields). It holds no value: what a page of its type says under its name is ignored.

// referringPattern is what "of" names: a type and one of its fields, "session.speakers".
var referringPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}\.[A-Za-z][A-Za-z0-9_]{0,63}$`)

// OfField splits "of" of a field "referring" into the type and the field of the references it is the other end of.
func (f FieldDef) OfField() (typeName, fieldName string) {
	typeName, fieldName, _ = strings.Cut(f.Of, ".")
	return typeName, fieldName
}

// referringProblems checks a field "referring" by itself: a field of a page type that names a type and a field, with
// nothing that a field with a value of its own has. Whether that field is there and names pages of the type is for
// the Registry to say (see Registry.referringProblems). Any other field has no "of".
func referringProblems(where string, field FieldDef, depth int) []string {
	if field.Type != "referring" {
		if field.Of != "" {
			return []string{where + ": only a field of type referring has \"of\""}
		}
		return nil
	}
	var out []string
	if depth > 1 {
		out = append(out, where+": a field of type referring belongs to a page type, not to an entry or an object")
	}
	if !referringPattern.MatchString(field.Of) {
		out = append(out, fmt.Sprintf("%s: of must name a type and its field of references (session.speakers), "+
			"got %q", where, field.Of))
	}
	valued := field.Required || field.Min != nil || field.Max != nil || field.Default != nil || field.Private ||
		field.Fill != "" || field.Suggest != "" || field.Translate != nil && *field.Translate
	if valued {
		out = append(out, where+": a field of type referring holds no value of its own: it has no required, min, max, "+
			"default, private, fill, suggest or translate")
	}
	return out
}

// misplacedReferring names the fields "referring" of the source that are not fields of a page type: those of an
// element, of the metadata, of files and folders. A page has the other end of references; nothing else does.
func (s *Source) misplacedReferring() []string {
	var out []string
	check := func(where string, fields []FieldDef) {
		for _, field := range fields {
			if field.Type == "referring" {
				out = append(out, fmt.Sprintf("%s field %q: only a page type has a field of type referring", where,
					field.Name))
			}
		}
	}
	for _, name := range sortedKeys(s.Types) {
		check(fmt.Sprintf("type %q meta", name), s.Types[name].Meta)
	}
	for _, name := range sortedKeys(s.Elements) {
		check(fmt.Sprintf("element %q", name), s.Elements[name].Fields)
	}
	for _, name := range sortedKeys(s.Extend) {
		check(fmt.Sprintf("extend: type %q meta", name), s.Extend[name].Meta)
	}
	for _, name := range sortedKeys(s.ExtendElements) {
		check(fmt.Sprintf("extend_elements: element %q", name), s.ExtendElements[name].Fields)
	}
	check("shared meta", s.Meta)
	check("files meta", s.Files.Meta)
	check("folders meta", s.Folders.Meta)
	if s.ElementDisplay != nil {
		check("element display", s.ElementDisplay.Fields)
	}
	return out
}

// referringProblems names the fields "referring" whose "of" names no field "references" of pages of a type of the
// site that may name pages of their own type: the editor would show nothing there, and could add nothing.
func (r *Registry) referringProblems() []string {
	var out []string
	for _, name := range sortedKeys(r.types) {
		def := r.types[name]
		for _, field := range def.Fields {
			if field.Type != "referring" || !referringPattern.MatchString(field.Of) {
				continue
			}
			where := fmt.Sprintf("%s: type %q: field %q", def.Origin, name, field.Name)
			if problem := r.referredField(name, field); problem != "" {
				out = append(out, where+": "+problem)
			}
		}
	}
	return out
}

// referredField says what is wrong with the field "references" that the field "referring" of a type names, or "".
func (r *Registry) referredField(typeName string, field FieldDef) string {
	ofType, ofField := field.OfField()
	other, ok := r.types[ofType]
	if !ok {
		return fmt.Sprintf("of names the type %q, which is defined by none of the core and the extensions of the site",
			ofType)
	}
	i := slices.IndexFunc(other.Fields, func(f FieldDef) bool { return f.Name == ofField })
	switch {
	case i < 0:
		return fmt.Sprintf("of names the field %q of the type %q, which it does not have", ofField, ofType)
	case other.Fields[i].Type != "references" || other.Fields[i].Only == "media":
		return fmt.Sprintf("of names the field %q of the type %q, which is no field of type references of pages",
			ofField, ofType)
	case len(other.Fields[i].Types) > 0 && !slices.Contains(other.Fields[i].Types, typeName):
		return fmt.Sprintf("of names the field %q of the type %q, whose pages may not be of the type %q", ofField,
			ofType, typeName)
	}
	return ""
}

// Referred is the field "references" that the field "referring" of the type names (see FieldDef.Of), with the type
// it belongs to; false where the field is none, or names nothing that could name pages of the type.
func (r *Registry) Referred(typeName, fieldName string) (field FieldDef, of TypeDef, ok bool) {
	def, known := r.types[typeName]
	if !known {
		return FieldDef{}, TypeDef{}, false
	}
	i := slices.IndexFunc(def.Fields, func(f FieldDef) bool { return f.Name == fieldName && f.Type == "referring" })
	if i < 0 || !referringPattern.MatchString(def.Fields[i].Of) || r.referredField(typeName, def.Fields[i]) != "" {
		return FieldDef{}, TypeDef{}, false
	}
	ofType, ofField := def.Fields[i].OfField()
	of = r.types[ofType]
	j := slices.IndexFunc(of.Fields, func(f FieldDef) bool { return f.Name == ofField })
	return of.Fields[j], of, true
}
