package render

import (
	"maps"
	"strconv"
	"strings"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/schema"
)

// What schema.org says of a page beyond what the core knows by itself: a field of a type may name the property it gives
// (FieldDef.Schema, "offers.url"), so that the structured data of the page and what the channels hear of it (see
// Describe) carry it, whatever the theme or the extension calls the field.

// schemaTypes are the types of schema.org of the objects a path of properties passes through (FieldDef.Schema), so that
// "offers.url" makes an Offer.
var schemaTypes = map[string]string{
	"offers": "Offer", "organizer": "Organization", "performer": "Person", "location": "Place",
	"address": "PostalAddress", "geo": "GeoCoordinates", "image": "ImageObject", "funder": "Organization",
	"sponsor": "Organization", "member": "Person", "employee": "Person", "founder": "Person",
	"contactPoint": "ContactPoint", "openingHoursSpecification": "OpeningHoursSpecification", "subEvent": "Event",
}

// schemaFields puts into ld what the fields of the type of the page map to schema.org: each where its path names it,
// the objects on the way made where they are missing. A field without a value, or with one its schema_values does not
// name, adds nothing; a path through something that is no object (an image given as an address, say) is left out.
func (e *Env) schemaFields(ld map[string]any, pageModel *model.Model) {
	def, ok := e.registry().Type(pageModel.Type)
	if !ok {
		return
	}
	for _, field := range def.Fields {
		if field.Schema == "" {
			continue
		}
		value, ok := e.schemaValue(field, pageModel.Fields[field.Name])
		if !ok {
			continue
		}
		setPath(ld, strings.Split(field.Schema, "."), value)
	}
}

// setPath sets the property at the path of ld to value, making the objects on the way.
func setPath(ld map[string]any, keys []string, value any) {
	for _, key := range keys[:len(keys)-1] {
		inner, ok := ld[key].(map[string]any)
		if !ok {
			if _, taken := ld[key]; taken {
				return // something else is there: an address, a text
			}
			inner = map[string]any{}
			if typ, known := schemaTypes[key]; known {
				inner["@type"] = typ
			}
			ld[key] = inner
		}
		ld = inner
	}
	ld[keys[len(keys)-1]] = value
}

// schemaValue is the value of a field as schema.org takes it (see FieldDef.Schema); false for none.
func (e *Env) schemaValue(field schema.FieldDef, value any) (any, bool) {
	if value == nil {
		return nil, false
	}
	if field.Type == "select" && field.Multiple { // a choice of several: a list of what each option is
		var out []any
		for _, option := range references(value) {
			if mapped, ok := e.schemaValue(schema.FieldDef{Type: "select", SchemaValues: field.SchemaValues},
				option); ok {
				out = append(out, mapped)
			}
		}
		return out, len(out) > 0
	}
	if len(field.SchemaValues) > 0 {
		key := strings.TrimSpace(textOf(value))
		if b, ok := value.(bool); ok {
			key = strconv.FormatBool(b)
		}
		mapped, ok := field.SchemaValues[key]
		return mapped, ok && mapped != ""
	}
	switch field.Type {
	case "boolean":
		b, ok := value.(bool)
		return b, ok
	case "number", "range":
		switch value.(type) {
		case int, int64, uint64, float64:
			return value, true
		}
		return nil, false
	case "url", "image":
		address := e.wholeAddress(strings.TrimSpace(textOf(value)))
		return address, address != ""
	case "list":
		return e.schemaEntries(field, value)
	case "object": // one thing of schema.org, from the fields of the object that name a property of it
		if things, ok := e.schemaEntries(field, []any{value}); ok {
			return things.([]any)[0], true
		}
		return nil, false
	case "references":
		var out []any
		for _, ref := range references(value) {
			if address := e.wholeAddress(ref); address != "" {
				out = append(out, address)
			}
		}
		return out, len(out) > 0
	case "tags":
		var out []any
		for _, tag := range references(value) {
			if tag = strings.TrimSpace(tag); tag != "" {
				out = append(out, tag)
			}
		}
		return out, len(out) > 0
	case "date", "datetime":
		t, dateOnly, ok := model.ParseTime(value, e.Site.Location())
		if !ok {
			return nil, false
		}
		return isoOf(t, dateOnly, e.Site.Location()), true
	case "blocks", "elements", "repeat", "date-notes", "focus", "ratio", "directory":
		return nil, false
	}
	text := strings.TrimSpace(textOf(value))
	return text, text != ""
}

// schemaEntries is a list of entries as schema.org takes it: an object for each entry, of the type of schema.org the
// property of the list makes ("member": a Person, see schemaTypes), with what the fields of the entry map to in it
// (their FieldDef.Schema, a path in the object: "name", "jobTitle", "image"). An entry none of whose fields maps to
// anything is left out.
func (e *Env) schemaEntries(field schema.FieldDef, value any) (any, bool) {
	items, _ := value.([]any)
	keys := strings.Split(field.Schema, ".")
	var out []any
	for _, item := range items {
		entry, _ := item.(map[string]any)
		object := map[string]any{}
		for _, entryField := range field.Fields {
			if entryField.Schema == "" {
				continue
			}
			if value, ok := e.schemaValue(entryField, entry[entryField.Name]); ok {
				setPath(object, strings.Split(entryField.Schema, "."), value)
			}
		}
		if len(object) == 0 {
			continue
		}
		if typ, known := schemaTypes[keys[len(keys)-1]]; known {
			object["@type"] = typ
		}
		out = append(out, object)
	}
	return out, len(out) > 0
}

// wholeAddress is the whole address of a reference to a page or a file of the site ("ref:/…"), or a web address as it
// is; "" for anything else, and without base_url.
func (e *Env) wholeAddress(ref string) string {
	switch {
	case ref == "":
		return ""
	case strings.HasPrefix(ref, "https://") || strings.HasPrefix(ref, "http://"):
		return ref
	}
	if sitePath, _, ok := e.mediaRef(ref); ok {
		return e.Abs(sitePath)
	}
	if public := e.PublicPath(ref); public != "" && !e.Record(ref) { // a record has no page
		return e.Abs(public)
	}
	return ""
}

// Describe is a page as schema.org describes it, for the plugins (plugin.Page.JSONLD): an Event for an event, with what
// the channels need beyond what the page shows (see eventLD), a Place for a venue, an Article for an article; nil for
// the other types. The time of the render is its now: the next date of a series is that of the moment.
func (e *Env) Describe(pageModel *model.Model) map[string]any {
	var ld map[string]any
	switch pageModel.Type {
	case "event":
		ld = e.eventLD(pageModel, true)
	case venueType:
		ld = e.place(pageModel)
		if ld == nil {
			return nil
		}
		if d := strings.TrimSpace(textOf(pageModel.Fields["teaser"])); d != "" {
			ld["description"] = d
		}
		if image := e.imageLD(pageModel.Fields["image"], true); image != nil {
			ld["image"] = image
		}
		e.schemaFields(ld, pageModel)
	case "article":
		address := e.absPath(e.pathOf(pageModel))
		lang := e.Site.LanguageOf(e.pathOf(pageModel))
		ld = e.article(pageModel, address, lang, nil)
		if address == "" {
			delete(ld, "@id")
			delete(ld, "url")
			delete(ld, "mainEntityOfPage")
		}
		delete(ld, "publisher")
		if organizer := e.organizer(); organizer != nil {
			ld["publisher"] = organizer
		}
		if image := e.imageLD(pageModel.Fields["image"], true); image != nil {
			ld["image"] = image
		}
		e.schemaFields(ld, pageModel)
	default:
		return nil
	}
	if ld == nil {
		return nil
	}
	out := maps.Clone(ld)
	out["@context"] = "https://schema.org"
	return out
}

// placeLD is the Place of a page of a venue for the structured data of its page (see structuredData); nil where it
// has no name.
func (e *Env) placeLD(pageModel *model.Model) map[string]any {
	place := e.place(pageModel)
	if place == nil {
		return nil
	}
	if image := e.imageLD(pageModel.Fields["image"], false); image != nil {
		place["image"] = image
	}
	e.schemaFields(place, pageModel)
	return place
}
