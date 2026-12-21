package schema

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/semver"
)

// Changes of types and elements. An extension (or a theme) that changes one of its types or elements so that the pages
// made with an earlier version no longer fit it (a field renamed or removed, the options of a choice renamed, a field
// that is now required, an element replaced by another) writes the change down in the definition, under "changes", in
// the order it made them:
//
//	elements:
//	  speaker-card:
//	    fields: [...]
//	    changes:
//	      - {since: 2.0.0, rename: {photo: image}, remove: [twitter]}
//	      - {since: 3.0.0, values: {size: {big: large}}, fill: {layout: cards}}
//
// Camus brings the pages into the shape of the definition (migrates them, see Registry.Migrate) when the extension is
// updated, and when somebody asks for it (the hint of a page in an older shape). Within a step the fields are renamed
// first, then the values of choices replaced, then fields removed and empty required fields filled, and last an
// element becomes another ("become", which only an element that is retired does).
//
// A page records no version: a migration takes every step, and a step a page has taken already changes nothing in it.
// That holds because a name a step gives up never comes back: a field renamed or removed is no field of the definition
// any more, an option replaced no option of it, and only a required field is filled (a page that passes has it). The
// Registry checks that (see changeProblems), so that a migration can run as often as it is asked for.
//
// Retired (TypeDef.Retired): an element or a type that is no longer to be used. No new ones are offered; a page that
// has one keeps it, shown and edited as before, until a change of it makes it another element.

// ChangeDef is one step of the changes of a type or an element (see above).
type ChangeDef struct {
	// Since is the version of the extension that made the change ("2.0.0"); it only shows in the messages.
	Since string `yaml:"since" json:"since,omitempty"`
	// Rename gives fields new names: old name → new name. Where a page has a value under both, the one under the new
	// name stays.
	Rename map[string]string `yaml:"rename" json:"rename,omitempty"`
	// Values gives options of a choice (a field "select") new values: field → old value → new value.
	Values map[string]map[string]string `yaml:"values" json:"values,omitempty"`
	// Remove takes fields out of the pages, with their values.
	Remove []string `yaml:"remove" json:"remove,omitempty"`
	// Fill gives a required field a value where a page has none: field → value.
	Fill map[string]any `yaml:"fill" json:"fill,omitempty"`
	// Become makes an element of a retired element type one of this element type, the last step of its changes; its
	// renames give its fields the names of the other.
	Become string `yaml:"become" json:"become,omitempty"`
}

// The kinds of edits a migration makes (Edit.Change).
const (
	ChangeRename = "rename"
	ChangeRemove = "remove"
	ChangeValue  = "value"
	ChangeFill   = "fill"
	ChangeBecome = "become"
)

// Edit is one edit a migration makes in the YAML of a page: an entry renamed, removed or given a value. Path leads to
// the entry from the top of the page: "fields", "speaker", or "fields", "elements", "3", "photo" for a field of its
// fourth element. The rest says what it is for, to tell the editors.
type Edit struct {
	Path   []string `json:"path"`
	Rename string   `json:"rename,omitempty"` // its new key
	Remove bool     `json:"remove,omitempty"`
	Set    bool     `json:"set,omitempty"` // Value is its new value
	Value  any      `json:"value,omitempty"`
	// Element is the element type the edit is about ("" for a field of the page itself), Field the field (as named
	// before the edit), Change the kind of change (ChangeRename …), To the new name, value or element type, Since the
	// version that made the change.
	Element string `json:"element,omitempty"`
	Field   string `json:"field"`
	Change  string `json:"change"`
	To      string `json:"to,omitempty"`
	Since   string `json:"since,omitempty"`
}

// changesProblems checks the changes of a definition by themselves (kind is "type" or "element"): every step does
// something, with names of fields, and only a retired element becomes another, in its last step. Whether the names fit
// the definition the Registry checks (see Registry.changeProblems), with what other sources add to it.
func changesProblems(kind, name string, def TypeDef) []string {
	var out []string
	where := fmt.Sprintf("%s %q", kind, name)
	for i, step := range def.Changes {
		at := fmt.Sprintf("%s: change %d", where, i+1)
		if step.Since != "" {
			if _, err := semver.Parse(step.Since); err != nil {
				out = append(out, fmt.Sprintf("%s: since %q is not a version like 2.0.0", at, step.Since))
			}
		}
		if len(step.Rename)+len(step.Values)+len(step.Remove)+len(step.Fill) == 0 && step.Become == "" {
			out = append(out, at+": changes nothing (rename, values, remove, fill or become)")
		}
		out = append(out, renameProblems(at, step.Rename)...)
		for _, field := range sortedKeys(step.Values) {
			if !fieldNameRe.MatchString(field) || len(step.Values[field]) == 0 {
				out = append(out, fmt.Sprintf("%s: values of %q must name a field and its old and new values", at,
					field))
			}
			for old, value := range step.Values[field] {
				if old == "" || value == "" || old == value {
					out = append(out, fmt.Sprintf("%s: values of %q: %q to %q replaces nothing", at, field, old, value))
				}
			}
		}
		for _, field := range append(slices.Clone(step.Remove), sortedKeys(step.Fill)...) {
			if !fieldNameRe.MatchString(field) {
				out = append(out, fmt.Sprintf("%s: %q is no name of a field", at, field))
			}
		}
		switch {
		case step.Become == "":
		case kind != "element":
			out = append(out, at+": only an element becomes another")
		case !def.Retired:
			out = append(out, at+": only a retired element becomes another (retired: true)")
		case i != len(def.Changes)-1:
			out = append(out, at+": becoming another element is its last change")
		case step.Become == name:
			out = append(out, at+": it cannot become itself")
		}
	}
	return out
}

// renameProblems checks the renames of a step: names of fields, each new one given to one old field only.
func renameProblems(at string, rename map[string]string) []string {
	var out []string
	taken := map[string]string{}
	for _, old := range sortedKeys(rename) {
		target := rename[old]
		switch {
		case !fieldNameRe.MatchString(old) || !fieldNameRe.MatchString(target):
			out = append(out, fmt.Sprintf("%s: rename %q to %q needs names of fields", at, old, target))
		case old == target:
			out = append(out, fmt.Sprintf("%s: rename %q to itself", at, old))
		case taken[target] != "":
			out = append(out, fmt.Sprintf("%s: %q and %q are both renamed to %q", at, taken[target], old, target))
		}
		taken[target] = old
	}
	return out
}

// changeProblems checks the changes of every type and element against its definition as the sources make it, so that
// a migration can run again and again (see above): a name given up (renamed, removed, an option replaced) is not one of
// the definition, and what a step names (a new name, a field filled, a new value) is, by the time of the last step.
// The definition an element becomes is that other element's.
func (r *Registry) changeProblems() []string {
	var out []string
	for _, kind := range []string{"type", "element"} {
		defs := r.types
		if kind == "element" {
			defs = r.elements
		}
		for _, name := range sortedKeys(defs) {
			def := defs[name]
			if len(def.Changes) == 0 {
				continue
			}
			final := def
			if become := def.Changes[len(def.Changes)-1].Become; become != "" {
				target, ok := r.elements[become]
				switch {
				case !ok:
					out = append(out, fmt.Sprintf("element %q: becomes the element %q, which no source defines",
						name, become))
					continue
				case target.Retired:
					out = append(out, fmt.Sprintf("element %q: becomes the element %q, which is retired as well",
						name, become))
					continue
				}
				final = target
			}
			out = append(out, stepsProblems(fmt.Sprintf("%s %q", kind, name), kind, def.Changes, final)...)
		}
	}
	return out
}

// stepsProblems checks the names of the steps of where against final, the definition its pages have after them.
func stepsProblems(where, kind string, steps []ChangeDef, final TypeDef) []string {
	var out []string
	fields := map[string]FieldDef{}
	for _, field := range final.Fields {
		fields[field.Name] = field
	}
	reserved := func(name string) bool { return kind == "element" && (name == "type" || name == "id") }
	for i, step := range steps {
		at := fmt.Sprintf("%s: change %d", where, i+1)
		later := steps[i+1:]
		for _, old := range sortedKeys(step.Rename) {
			if _, kept := fields[old]; kept || reserved(old) {
				out = append(out, fmt.Sprintf("%s: %q is renamed but is still a field: a name given up is not "+
					"used again", at, old))
			}
			if target := renamedLater(later, step.Rename[old]); fields[target].Name == "" {
				out = append(out, fmt.Sprintf("%s: renames %q to %q, which is no field", at, old, target))
			}
		}
		for _, name := range step.Remove {
			if _, kept := fields[name]; kept || reserved(name) {
				out = append(out, fmt.Sprintf("%s: %q is removed but is still a field: a name given up is not "+
					"used again", at, name))
			}
		}
		for _, name := range sortedKeys(step.Values) {
			field := fields[renamedLater(later, name)]
			if field.Type != "select" {
				out = append(out, fmt.Sprintf("%s: values of %q, which is no choice (select)", at, name))
				continue
			}
			for _, old := range sortedKeys(step.Values[name]) {
				if slices.Contains(field.Options, old) {
					out = append(out, fmt.Sprintf("%s: the value %q of %q is replaced but is still an option: a "+
						"value given up is not used again", at, old, name))
				}
				if value := valuedLater(later, name, step.Values[name][old]); !slices.Contains(field.Options, value) {
					out = append(out, fmt.Sprintf("%s: replaces %q of %q by %q, which is no option", at, old, name,
						value))
				}
			}
		}
		for _, name := range sortedKeys(step.Fill) {
			field := fields[renamedLater(later, name)]
			switch {
			case field.Name == "":
				out = append(out, fmt.Sprintf("%s: fills %q, which is no field", at, name))
			case !field.Required:
				out = append(out, fmt.Sprintf("%s: fills %q, which is not required: only a required field is "+
					"filled, as a page may leave another empty", at, name))
			default:
				if err := field.CheckValue(step.Fill[name]); err != nil {
					out = append(out, fmt.Sprintf("%s: fills %q with a value it does not take: %v", at, name, err))
				}
			}
		}
	}
	return out
}

// renamedLater is the name a field of a name has after the steps (later renames).
func renamedLater(steps []ChangeDef, name string) string {
	for _, step := range steps {
		if target, ok := step.Rename[name]; ok {
			name = target
		}
	}
	return name
}

// valuedLater is the value an option of a field has after the steps (later renames of the field, later values).
func valuedLater(steps []ChangeDef, field, value string) string {
	for _, step := range steps {
		if target, ok := step.Rename[field]; ok {
			field = target
		}
		if target, ok := step.Values[field][value]; ok {
			value = target
		}
	}
	return value
}

// Migrate brings a page into the shape of the definitions (see above): its fields by the changes of its type, and its
// content elements by those of theirs, in its areas, in their columns and in the entries of its lists and its objects.
// It returns the page as migrated (a copy; the page passed is not changed) and the edits that make the YAML of the page
// so, in their order; none for a page in shape.
func (r *Registry) Migrate(page *model.Model) (*model.Model, []Edit) {
	migrated := *page
	fields, _ := copyValue(page.Fields).(map[string]any)
	if fields == nil {
		fields = map[string]any{}
	}
	migrated.Fields = fields
	run := &migration{registry: r}
	root := []string{"fields"}
	def := r.types[page.Type]
	run.apply(def.Changes, fields, root, "")
	for _, area := range r.Areas(page.Type) {
		run.elements(fields[area.Name], append(slices.Clone(root), area.Name), 1)
	}
	run.nested(def.Fields, fields, root, true)
	return &migrated, run.edits
}

// migration gathers the edits of a page as Migrate makes them.
type migration struct {
	registry *Registry
	edits    []Edit
}

// apply takes the steps on values, the fields of a page or of an element (element: its type, "" for a page) at path.
func (m *migration) apply(steps []ChangeDef, values map[string]any, path []string, element string) {
	at := func(name string) []string { return append(slices.Clone(path), name) }
	for _, step := range steps {
		edit := func(edit Edit) {
			edit.Element, edit.Since = element, step.Since
			m.edits = append(m.edits, edit)
		}
		for _, old := range sortedKeys(step.Rename) {
			value, has := values[old]
			if !has {
				continue
			}
			target := step.Rename[old]
			if current, exists := values[target]; exists && isEmpty(current) {
				edit(Edit{Path: at(target), Remove: true, Field: target, Change: ChangeRemove})
				delete(values, target)
			}
			if _, exists := values[target]; exists {
				edit(Edit{Path: at(old), Remove: true, Field: old, Change: ChangeRemove})
			} else {
				edit(Edit{Path: at(old), Rename: target, Field: old, Change: ChangeRename, To: target})
				values[target] = value
			}
			delete(values, old)
		}
		for _, name := range sortedKeys(step.Values) {
			m.replaceValues(values, name, step.Values[name], at, edit)
		}
		for _, name := range step.Remove {
			if _, has := values[name]; has {
				edit(Edit{Path: at(name), Remove: true, Field: name, Change: ChangeRemove})
				delete(values, name)
			}
		}
		for _, name := range sortedKeys(step.Fill) {
			if isEmpty(values[name]) {
				value := copyValue(step.Fill[name])
				edit(Edit{Path: at(name), Set: true, Value: value, Field: name, Change: ChangeFill,
					To: fmt.Sprint(value)})
				values[name] = value
			}
		}
		if step.Become != "" {
			edit(Edit{Path: at("type"), Set: true, Value: step.Become, Field: "type", Change: ChangeBecome,
				To: step.Become})
			values["type"] = step.Become
		}
	}
}

// replaceValues replaces the old values of the choice name in values by their new ones (mapping): one value, or those
// of a choice of several, where one new value is chosen once.
func (m *migration) replaceValues(
	values map[string]any, name string, mapping map[string]string, at func(string) []string, edit func(Edit),
) {
	switch value := values[name].(type) {
	case string:
		if target, ok := mapping[value]; ok {
			edit(Edit{Path: at(name), Set: true, Value: target, Field: name, Change: ChangeValue, To: target})
			values[name] = target
		}
	case []any:
		replaced, changed := []any{}, false
		for _, item := range value {
			text, isText := item.(string)
			if target, ok := mapping[text]; isText && ok {
				item, changed = target, true
			}
			if !slices.Contains(replaced, item) {
				replaced = append(replaced, item)
			}
		}
		if !changed {
			return
		}
		if len(replaced) == len(value) {
			for i := range value {
				if replaced[i] != value[i] {
					edit(Edit{Path: append(at(name), strconv.Itoa(i)), Set: true, Value: replaced[i], Field: name,
						Change: ChangeValue, To: fmt.Sprint(replaced[i])})
				}
			}
		} else {
			texts := make([]string, len(replaced))
			for i, item := range replaced {
				texts[i] = fmt.Sprint(item)
			}
			edit(Edit{Path: at(name), Set: true, Value: replaced, Field: name, Change: ChangeValue,
				To: strings.Join(texts, ", ")})
		}
		values[name] = replaced
	}
}

// elements migrates the content elements of a list at path, those in its columns too (depth: of the list, see
// MaxElementDepth).
func (m *migration) elements(list any, path []string, depth int) {
	items, _ := list.([]any)
	if depth > MaxElementDepth {
		return
	}
	for index, item := range items {
		element, ok := item.(map[string]any)
		if !ok {
			continue
		}
		at := append(slices.Clone(path), strconv.Itoa(index))
		typeName, _ := element["type"].(string)
		m.apply(m.registry.elements[typeName].Changes, element, at, typeName)
		typeName, _ = element["type"].(string)
		if !m.registry.elements[typeName].Container {
			continue
		}
		columns, _ := element["columns"].([]any)
		for column, entry := range columns {
			if inner, ok := entry.(map[string]any); ok {
				m.elements(inner["elements"], append(slices.Clone(at), "columns", strconv.Itoa(column), "elements"),
					depth+1)
			}
		}
	}
}

// nested migrates the content elements in the entries of the lists and in the objects of values (at path), as the
// check of a page finds them (see Registry.nestedElementProblems); top: values are the fields of the page, whose areas
// Migrate takes itself.
func (m *migration) nested(fields []FieldDef, values map[string]any, path []string, top bool) {
	for _, field := range fields {
		at := append(slices.Clone(path), field.Name)
		switch field.Type {
		case "elements":
			if !top {
				m.elements(values[field.Name], at, 1)
			}
		case "list":
			items, _ := values[field.Name].([]any)
			for index, item := range items {
				if entry, ok := item.(map[string]any); ok {
					m.nested(field.Fields, entry, append(slices.Clone(at), strconv.Itoa(index)), false)
				}
			}
		case "object":
			if object, ok := values[field.Name].(map[string]any); ok {
				m.nested(field.Fields, object, at, false)
			}
		}
	}
}

// copyValue copies the maps and lists of a value as YAML reads it, so that a migration leaves the page it reads alone.
func copyValue(value any) any {
	switch value := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, item := range value {
			out[key] = copyValue(item)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = copyValue(item)
		}
		return out
	}
	return value
}
