package schema

import (
	"crypto/rand"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A list of entries is a field of the kind "list": entries of the same few fields of their own, which the type defines
// under "fields" beside it, as the members of a board each have a name, a role and a photo:
//
//	- name: members
//	  label: Members
//	  type: list
//	  max: 30
//	  fields:
//	    - {name: name, label: Name, type: text, required: true, translate: false}
//	    - {name: role, label: Role, type: text}
//	    - {name: photo, label: Photo, type: image}
//
// A page holds it as a list of mappings, each with an id of its own (see EntryIDPattern) beside its values:
//
//	members:
//	  - {id: k3x9a, name: Anna Berg, role: Chair, photo: "ref:/media/anna.jpg"}
//	  - {id: p2m7q, name: Ben Ortiz, role: Treasurer}
//
// Unlike a content element an entry has no type, needs no template and no definition outside the type, and a type made
// in the editorial UI can have one. The ids keep an entry the same one when the entries move: a draft is merged entry
// by entry (see package yamlmerge), and a translation holds only the texts of the entries, by their ids, while which
// entries there are, their order and their other values come from the original (see Entries). An entry can hold a list
// of its own and an object (see object.go), down to MaxNesting of them, and content elements, as an area of the page
// holds them (see Registry.CheckModel).

const (
	// MaxEntries bounds how many entries a list may hold, whatever its "max" says.
	MaxEntries = 100
	// MaxNesting bounds how many lists of entries and objects may enclose each other: a list, a list or an object in
	// its entries, and one in theirs.
	MaxNesting = 3
)

// EntryIDPattern is what the id of an entry looks like: 4 to 16 small letters and digits, beginning with a letter, so
// that a path that names it ("fields.members.k3x9a.role") cannot be mistaken for one that counts.
var EntryIDPattern = regexp.MustCompile(`^[a-z][a-z0-9]{3,15}$`)

// NewEntryID makes an id for an entry (see EntryIDPattern) that none of taken has.
func NewEntryID(taken map[string]bool) string {
	const letters, alphanumerics = "abcdefghijklmnopqrstuvwxyz", "abcdefghijklmnopqrstuvwxyz0123456789"
	for {
		random := make([]byte, 5)
		if _, err := rand.Read(random); err != nil {
			panic(err) // crypto/rand does not fail on the systems Camus runs on
		}
		id := []byte{letters[int(random[0])%len(letters)]}
		for _, b := range random[1:] {
			id = append(id, alphanumerics[int(b)%len(alphanumerics)])
		}
		if !taken[string(id)] {
			return string(id)
		}
	}
}

// entryKinds are the kinds of field an entry can have: no folder, nothing of an image's own (focus, ratio) and
// nothing of an event's (repeat, date-notes).
var entryKinds = map[string]bool{
	"text": true, "textarea": true, "blocks": true, "date": true, "datetime": true, "time": true, "url": true,
	"email": true, "phone": true, "color": true, "image": true, "number": true, "range": true, "boolean": true,
	"select": true, "tags": true, "references": true, "list": true, "object": true, "elements": true,
}

const entryKindList = "text|textarea|blocks|date|datetime|time|url|email|phone|color|image|number|range|boolean|" +
	"select|tags|references|list|object|elements"

// nestedProblems checks what only a field that holds fields of its own has (see FieldDef.HasFields): those fields, of
// the kinds an entry can have, and for a list min and max as numbers of entries; depth is how many lists and objects
// enclose it.
func nestedProblems(where string, field FieldDef, depth int) []string {
	if !field.HasFields() {
		if len(field.Fields) > 0 {
			return []string{where + ": only a field of type list or object has \"fields\""}
		}
		return nil
	}
	var out []string
	switch {
	case depth > MaxNesting:
		return []string{fmt.Sprintf("%s: lists and objects can be nested at most %d deep", where, MaxNesting)}
	case len(field.Fields) == 0 && field.Type == "object":
		out = append(out, where+": an object needs its fields")
	case len(field.Fields) == 0:
		out = append(out, where+": a list needs the fields of its entries")
	}
	if field.Type == "list" {
		out = append(out, entryCountProblems(where, field)...)
	} else if field.Min != nil || field.Max != nil {
		out = append(out, where+": an object has no min and max")
	}
	whose := map[string]string{"list": "an entry", "object": "an object"}[field.Type]
	for _, inner := range field.Fields {
		switch {
		case inner.Name == "id" && field.Type == "list":
			out = append(out, where+": \"id\" is the id of an entry, no field of it")
		case fieldTypes[inner.Type] && !entryKinds[inner.Type]:
			out = append(out, fmt.Sprintf("%s: %s has no field of type %s (%s)", where, whose, inner.Type,
				entryKindList))
		case inner.Inherit:
			out = append(out, fmt.Sprintf("%s: field %q: %s inherits nothing", where, inner.Name, whose))
		}
	}
	return append(out, fieldsProblemsAt(where, field.Fields, depth+1)...)
}

// entryCountProblems checks min and max of a list as numbers of entries: whole, and at most MaxEntries.
func entryCountProblems(where string, field FieldDef) []string {
	whole := func(n *float64, least float64) bool {
		return n == nil || *n == float64(int(*n)) && *n >= least && *n <= MaxEntries
	}
	switch {
	case !whole(field.Min, 0) || !whole(field.Max, 1):
		return []string{fmt.Sprintf("%s: min and max are numbers of entries, whole and at most %d", where, MaxEntries)}
	case field.Min != nil && field.Max != nil && *field.Min > *field.Max:
		return []string{where + ": min is more than max"}
	}
	return nil
}

// entries reads a list of entries: its items, each a mapping; ok is false for anything else.
func entries(value any) (items []map[string]any, ok bool) {
	list, isList := value.([]any)
	if !isList {
		return nil, false
	}
	items = make([]map[string]any, len(list))
	for i, item := range list {
		if items[i], ok = item.(map[string]any); !ok {
			return nil, false
		}
	}
	return items, true
}

// checkList checks a list of entries against its field: as many as it allows, each with an id of its own, and the
// values of each against the fields of the entries, in the order of the entries. Each problem begins with the entry
// ("entry 2: \"Name\" is required"). Fewer entries than min count once there are entries: "required" asks for one.
func checkList(field FieldDef, value any, loc *time.Location) []string {
	items, ok := entries(value)
	if !ok {
		return []string{"must be a list of entries, each with its fields"}
	}
	most := MaxEntries
	if field.Max != nil {
		most = int(*field.Max)
	}
	switch {
	case len(items) > most:
		return []string{fmt.Sprintf("may have at most %d entries", most)}
	case field.Min != nil && len(items) < int(*field.Min):
		return []string{fmt.Sprintf("must have at least %d entries", int(*field.Min))}
	}
	var out []string
	seen := map[string]bool{}
	for index, item := range items {
		where := fmt.Sprintf("entry %d", index+1)
		out = append(out, entryIDProblem(where, item, seen)...)
		for _, problem := range checkEntry(field.Fields, item, loc) {
			out = append(out, where+": "+problem)
		}
	}
	return out
}

// entryIDProblem says what is wrong with the id of an entry (see EntryIDPattern): none, or one an entry before it in
// the list has (seen, which it adds to).
func entryIDProblem(where string, item map[string]any, seen map[string]bool) []string {
	id, _ := item["id"].(string)
	switch {
	case !EntryIDPattern.MatchString(id):
		return []string{where + ": needs an id (4 to 16 small letters and digits, beginning with a letter)"}
	case seen[id]:
		return []string{fmt.Sprintf("%s: the id %q is there twice", where, id)}
	}
	seen[id] = true
	return nil
}

// checkEntry checks the values of one entry against the fields of its list: required ones are there, each fits its
// kind, and none lies before the one it must not be before. A field whose condition the entry does not meet is left
// alone (see FieldDef.Shown).
func checkEntry(fields []FieldDef, item map[string]any, loc *time.Location) []string {
	var out []string
	for _, field := range fields {
		if !field.Shown(item) {
			continue
		}
		value := item[field.Name]
		if isEmpty(value) {
			if field.Required {
				out = append(out, fmt.Sprintf("%q is required", field.label()))
			}
			continue
		}
		if problems := valueProblems(field, value, loc); len(problems) > 0 {
			out = append(out, problems...)
			continue
		}
		if problem := notBefore(TypeDef{Fields: fields}, field, item, loc); problem != "" {
			out = append(out, problem)
		}
	}
	return out
}

// valueProblems is what is wrong with a value that is not empty for its field, each problem beginning with the label
// of the field: one at most, but for a list, which names each of its entries that has one, and for an object, which
// names each of its fields that has one.
func valueProblems(field FieldDef, value any, loc *time.Location) []string {
	if _, isMapping := value.(map[string]any); isMapping && field.Type == "object" {
		var out []string
		for _, problem := range checkObject(field, value, loc) {
			out = append(out, fmt.Sprintf("%q: %s", field.label(), problem))
		}
		return out
	}
	if field.Type == "list" {
		var out []string
		for _, problem := range checkList(field, value, loc) {
			out = append(out, fmt.Sprintf("%q %s", field.label(), problem))
		}
		return out
	}
	if err := checkFieldValue(field, value, loc); err != nil {
		return []string{fmt.Sprintf("%q %v", field.label(), err)}
	}
	return nil
}

// checkTranslatedList checks what a translation holds of a list of entries (see Entries): entries with ids, each once,
// with values of the fields it has of its own that fit their kinds. Whether an entry of the original has one, and the
// fields it shares, are for the original to say.
func checkTranslatedList(field FieldDef, own Entries, value any, loc *time.Location) []string {
	items, ok := entries(value)
	if !ok {
		return []string{"must be a list of entries, each with its id and its texts"}
	}
	var out []string
	seen := map[string]bool{}
	for index, item := range items {
		where := fmt.Sprintf("entry %d", index+1)
		out = append(out, entryIDProblem(where, item, seen)...)
		for _, entryField := range field.Fields {
			value := item[entryField.Name]
			nested, isList := own.Lists[entryField.Name]
			switch {
			case isEmpty(value):
			case isList:
				for _, problem := range checkTranslatedList(entryField, nested, value, loc) {
					out = append(out, fmt.Sprintf("%s: %q %s", where, entryField.label(), problem))
				}
			case slices.Contains(own.Own, entryField.Name):
				if err := checkFieldValue(entryField, value, loc); err != nil {
					out = append(out, fmt.Sprintf("%s: %q %v", where, entryField.label(), err))
				}
			}
		}
	}
	return out
}

// Entries says what a translation has of its own in the entries of a list (a field "list" that is translated, see
// FieldDef.Translated): the values of the fields Own names, and the same of the lists in its entries that Lists names,
// entry by entry by their ids. Which entries there are, their order and their other values come from the original.
type Entries struct {
	Own   []string           `json:"own,omitempty"`
	Lists map[string]Entries `json:"lists,omitempty"`
}

// entriesOf is what a translation has of its own in the entries of a list field, and whether that is anything: a list
// none of whose fields is translated is shared as a whole.
func entriesOf(field FieldDef) (Entries, bool) {
	var out Entries
	for _, entryField := range field.Fields {
		if !entryField.Translated() {
			continue
		}
		if entryField.Type != "list" {
			out.Own = append(out.Own, entryField.Name)
			continue
		}
		if nested, translated := entriesOf(entryField); translated {
			if out.Lists == nil {
				out.Lists = map[string]Entries{}
			}
			out.Lists[entryField.Name] = nested
		}
	}
	return out, len(out.Own)+len(out.Lists) > 0
}

// Merge is a list of entries as a translation shows it: the entries of the original, in its order, each with the
// values the translation has of its own for it (by its id) in place of those of the original. A text the translation
// does not have yet, or an entry it does not have at all, shows the original's. own is what the translation holds,
// original the list of the original.
func (e Entries) Merge(own, original any) any {
	originals, ok := entries(original)
	if !ok {
		return original
	}
	translated := byID(own)
	out := make([]any, len(originals))
	for i, item := range originals {
		merged := maps.Clone(item)
		id, _ := item["id"].(string)
		theirs := translated[id]
		for _, name := range e.Own {
			if value, has := theirs[name]; has && !isEmpty(value) {
				merged[name] = value
			}
		}
		for name, nested := range e.Lists {
			if value, has := item[name]; has {
				merged[name] = nested.Merge(theirs[name], value)
			}
		}
		out[i] = merged
	}
	return out
}

// Texts is what a translation holds of a list of entries of its original: for each entry its id and the values it has
// of its own (the texts), the same of the lists in it, and nothing else. A translation begins with them, and the words
// of an original (see translation.Base) are them.
func (e Entries) Texts(value any) any {
	items, ok := entries(value)
	if !ok {
		return value
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		text := map[string]any{"id": item["id"]}
		for _, name := range e.Own {
			if value, has := item[name]; has {
				text[name] = value
			}
		}
		for name, nested := range e.Lists {
			if value, has := item[name]; has {
				text[name] = nested.Texts(value)
			}
		}
		out = append(out, text)
	}
	return out
}

// Missing counts the entries of the original whose texts the translation does not have, the lists in the entries
// included: each text of the original (a value Own names that is not empty) the translation has no value for.
func (e Entries) Missing(own, original any) int {
	originals, ok := entries(original)
	if !ok {
		return 0
	}
	translated := byID(own)
	count := 0
	for _, item := range originals {
		id, _ := item["id"].(string)
		theirs := translated[id]
		missing := false
		for _, name := range e.Own {
			missing = missing || !isEmpty(item[name]) && isEmpty(theirs[name])
		}
		if missing {
			count++
		}
		for name, nested := range e.Lists {
			count += nested.Missing(theirs[name], item[name])
		}
	}
	return count
}

// byID is the entries of a list by their ids; those without one are left out.
func byID(value any) map[string]map[string]any {
	items, _ := entries(value)
	out := make(map[string]map[string]any, len(items))
	for _, item := range items {
		if id, _ := item["id"].(string); id != "" {
			out[id] = item
		}
	}
	return out
}

// WithEntryIDs gives every entry of the lists of a page (fields of the kind "list" of its type, the lists in their
// entries and in objects included) that has no id one, which no other entry of its list has; it says whether it gave
// any. values are the fields of the page, which it changes in place. The editor gives an entry its id when it adds it;
// this is for pages written otherwise (by an agent, by hand).
func WithEntryIDs(fields []FieldDef, values map[string]any) bool {
	given := false
	for _, field := range fields {
		if inner, isObject := values[field.Name].(map[string]any); isObject && field.Type == "object" {
			given = WithEntryIDs(field.Fields, inner) || given
		}
		if field.Type != "list" {
			continue
		}
		items, ok := entries(values[field.Name])
		if !ok {
			continue
		}
		taken := map[string]bool{}
		for _, item := range items {
			if id, _ := item["id"].(string); EntryIDPattern.MatchString(id) {
				taken[id] = true
			}
		}
		for _, item := range items {
			if id, _ := item["id"].(string); !EntryIDPattern.MatchString(id) {
				item["id"] = NewEntryID(taken)
				taken[item["id"].(string)], given = true, true
			}
			given = WithEntryIDs(field.Fields, item) || given
		}
	}
	return given
}

// EntryFields are the fields of the entries of the list a path of a page leads into, and the field of that list:
// "fields.members.2" leads into an entry of the list field members of the type, "fields.members.2.links.0" into one of
// the list links in it. ok is false where the path leads into no entry of a list.
func EntryFields(fields []FieldDef, path string) (list FieldDef, ok bool) {
	steps := strings.Split(path, ".")
	if len(steps) < 3 || steps[0] != "fields" || len(steps)%2 == 0 {
		return FieldDef{}, false
	}
	for i := 1; i+1 < len(steps); i += 2 {
		index := slices.IndexFunc(fields, func(f FieldDef) bool { return f.Name == steps[i] })
		if index < 0 || fields[index].Type != "list" {
			return FieldDef{}, false
		}
		list, fields = fields[index], fields[index].Fields
	}
	return list, true
}
