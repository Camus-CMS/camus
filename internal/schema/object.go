package schema

import "time"

// An object is a field of the kind "object": a few fields that belong together, such as the parts of an address, which
// the type defines under "fields" beside it, as a list does those of its entries:
//
//	- name: office
//	  label: Office
//	  type: object
//	  fields:
//	    - {name: street, label: Street, type: text}
//	    - {name: town, label: Town, type: text}
//	    - {name: hours, label: Opening hours, type: text}
//
// A page holds it as one mapping of their values:
//
//	office: {street: 12 Linden Road, town: Lindenhain, hours: "Tuesdays, 5 to 7 pm"}
//
// Unlike a list it holds one set of values, without an id. Its fields are of the kinds an entry can have, a list and
// an object among them (down to MaxNesting), and the condition of one of them (when) names another of the same object.
// An object none of whose fields has a value is empty, so that "required" asks for one. A translation has an object of
// its own as a whole, as it has a text, where one of its fields is translated (see FieldDef.Translated); one without
// such a field is the original's.

// HasFields says whether the field holds fields of its own, defined under "fields": a list of entries or an object.
func (f FieldDef) HasFields() bool { return f.Type == "list" || f.Type == "object" }

// checkObject checks the value of an object against its fields, as an entry of a list is checked (see checkEntry):
// each problem names the field it is about.
func checkObject(field FieldDef, value any, loc *time.Location) []string {
	values, ok := value.(map[string]any)
	if !ok {
		return []string{"must be a mapping of the values of its fields"}
	}
	return checkEntry(field.Fields, values, loc)
}
