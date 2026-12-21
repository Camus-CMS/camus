// Package yamlmerge merges two versions of a YAML document that were changed apart from the same one, value by value (a
// three-way merge): what only one side changed is taken from that side, and where both changed the same value in
// different ways, there is a conflict that somebody decides. Mappings are merged key by key, lists of mappings that
// all carry an id item by item (the content elements of a page), other lists of the same length entry by entry, a text
// of more than one line line by line (see Passage); any other list, and any other value, counts as one, and so does
// one deeper than 64 levels (see maxMergeDepth).
//
// The documents are read in the ordered form of the editorial server (yaml.MapSlice, []any, scalars), so the order of
// the keys stays as it is on our side; what only their side added comes after it.
package yamlmerge

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
)

// ErrNoMapping means the document is no mapping of keys at its top, which a document to merge must be.
var ErrNoMapping = errors.New("the document is no mapping")

// Parse reads a YAML document into the ordered form the merge works on. Its top must be a mapping.
func Parse(data []byte) (yaml.MapSlice, error) {
	var value any
	if err := yaml.UnmarshalWithOptions(data, &value, yaml.UseOrderedMap()); err != nil {
		return nil, err
	}
	mapping, ok := value.(yaml.MapSlice)
	if !ok {
		return nil, ErrNoMapping
	}
	return mapping, nil
}

// Value is a value as one side has it; Exists is false where the side has none (it removed it, or never had it).
type Value struct {
	Exists bool
	Data   any
}

// Of returns a value that exists.
func Of(data any) Value { return Value{Exists: true, Data: data} }

// Conflict is a value both sides changed in different ways.
type Conflict struct {
	// Path names the value: the keys and list entries from the top, each behind a "/" (see Segments).
	Path               string
	Base, Ours, Theirs Value
	// Passages cuts a text of more than one line that both sides changed into what merges and the passages both
	// changed in different ways, which are decided one by one (see PassagePath); nil for any other value.
	Passages []Passage
}

// Choice decides a conflict: Theirs takes their value, Ours keeps ours.
type Choice string

// The choices of a conflict.
const (
	Ours   Choice = "ours"
	Theirs Choice = "theirs"
)

// Result is a merge.
type Result struct {
	// Merged is the document merged; where both sides changed a value, it holds what the choices say (ours without
	// one, in each passage of a text).
	Merged yaml.MapSlice
	// Conflicts lists the values both sides changed in different ways, in the order of the document.
	Conflicts []Conflict
	// Taken lists the paths of the values only their side changed, which the merge took from it.
	Taken []string
	// Combined lists the paths of the texts both sides changed in different lines, which the merge put together.
	Combined []string
}

// Merge merges ours and theirs, both changed apart from base, which is nil where it is not known (or there was no
// document): then every value the two hold in different ways is a conflict, and a value only one of them holds stays.
// choices decide conflicts by their paths.
func Merge(base, ours, theirs yaml.MapSlice, choices map[string]Choice) Result {
	run := &merger{choices: choices, values: newSameness()}
	baseValue := Value{}
	if base != nil {
		baseValue = Of(base)
	}
	merged := run.merge("", baseValue, Of(ours), Of(theirs))
	run.result.Merged, _ = merged.Data.(yaml.MapSlice)
	return run.result
}

type merger struct {
	choices map[string]Choice
	result  Result
	values  *sameness
}

func (m *merger) merge(path string, base, ours, theirs Value) Value {
	switch {
	case m.values.same(ours, theirs), m.values.same(base, theirs):
		return ours
	case m.values.same(base, ours):
		m.taken(path, base, theirs)
		return theirs
	}
	if ours.Exists && theirs.Exists && depthOf(path) < maxMergeDepth {
		if merged, ok := m.inside(path, base, ours.Data, theirs.Data); ok {
			return Of(merged)
		}
	}
	conflict := Conflict{Path: path, Base: base, Ours: ours, Theirs: theirs}
	if cut, ok := passages(base, ours, theirs); ok {
		if !slices.ContainsFunc(cut, func(passage Passage) bool { return passage.Conflict }) {
			m.result.Combined = append(m.result.Combined, path)
			return Conflict{Passages: cut}.chosen(nil)
		}
		conflict.Passages = cut
	}
	m.result.Conflicts = append(m.result.Conflicts, conflict)
	return conflict.chosen(m.choices)
}

// taken records what only their side changed from before to after: part by part, as far as both are mappings or
// lists that are merged part by part.
func (m *merger) taken(path string, before, after Value) {
	if before.Exists && after.Exists && depthOf(path) < maxMergeDepth {
		if parts, ok := pair(before.Data, after.Data); ok {
			for _, part := range parts {
				if !m.values.same(part.before, part.after) {
					m.taken(path+"/"+part.segment, part.before, part.after)
				}
			}
			return
		}
	}
	m.result.Taken = append(m.result.Taken, path)
}

// part is a value inside a mapping or a list, as two versions have it.
type part struct {
	segment       string
	before, after Value
}

// pair pairs the parts of two mappings, two lists of mappings with ids, or two lists of the same length.
func pair(before, after any) ([]part, bool) {
	switch after := after.(type) {
	case yaml.MapSlice:
		before, ok := before.(yaml.MapSlice)
		if !ok {
			return nil, false
		}
		var parts []part
		seen := map[string]bool{}
		beforeKeys, afterKeys := keyedOf(before), keyedOf(after)
		for _, side := range []yaml.MapSlice{after, before} {
			for _, item := range side {
				if name := fmt.Sprint(item.Key); !seen[name] {
					seen[name] = true
					parts = append(parts, part{
						segment: escape(name), before: beforeKeys.entry(name), after: afterKeys.entry(name),
					})
				}
			}
		}
		return parts, true
	case []any:
		before, ok := before.([]any)
		if !ok {
			return nil, false
		}
		beforeIDs, beforeByID, okBefore := ids(before)
		afterIDs, afterByID, okAfter := ids(after)
		if okBefore && okAfter {
			var parts []part
			seen := map[string]bool{}
			for _, id := range append(slices.Clone(afterIDs), beforeIDs...) {
				if seen[id] {
					continue
				}
				seen[id] = true
				parts = append(parts, part{
					segment: "id=" + escape(id), before: lookup(beforeByID, id), after: lookup(afterByID, id),
				})
			}
			return parts, true
		}
		if len(before) == len(after) {
			parts := make([]part, len(after))
			for k := range after {
				parts[k] = part{segment: strconv.Itoa(k), before: Of(before[k]), after: Of(after[k])}
			}
			return parts, true
		}
	}
	return nil, false
}

func lookup(byID map[string]any, id string) Value {
	if entry, ok := byID[id]; ok {
		return Of(entry)
	}
	return Value{}
}

// inside merges two mappings, or two lists, part by part, where it can (see the package).
func (m *merger) inside(path string, base Value, ours, theirs any) (any, bool) {
	switch ours := ours.(type) {
	case yaml.MapSlice:
		theirs, ok := theirs.(yaml.MapSlice)
		if !ok {
			return nil, false
		}
		baseMap, _ := base.Data.(yaml.MapSlice)
		return m.mapping(path, baseMap, ours, theirs), true
	case []any:
		theirs, ok := theirs.([]any)
		if !ok {
			return nil, false
		}
		baseList, known := base.Data.([]any)
		if merged, ok := m.byID(path, baseList, known, ours, theirs); ok {
			return merged, true
		}
		if known && len(baseList) == len(ours) && len(ours) == len(theirs) {
			out := make([]any, 0, len(ours))
			for k := range ours {
				merged := m.merge(path+"/"+strconv.Itoa(k), Of(baseList[k]), Of(ours[k]), Of(theirs[k]))
				if merged.Exists {
					out = append(out, merged.Data)
				}
			}
			return out, true
		}
	}
	return nil, false
}

// mapping merges two mappings key by key: in the order of ours, with the keys only theirs has after them.
func (m *merger) mapping(path string, base, ours, theirs yaml.MapSlice) yaml.MapSlice {
	keys := make([]any, 0, len(ours)+len(theirs))
	seen := map[string]bool{}
	for _, side := range []yaml.MapSlice{ours, theirs} {
		for _, item := range side {
			if name := fmt.Sprint(item.Key); !seen[name] {
				seen[name] = true
				keys = append(keys, item.Key)
			}
		}
	}
	out := make(yaml.MapSlice, 0, len(keys))
	baseKeys, oursKeys, theirsKeys := keyedOf(base), keyedOf(ours), keyedOf(theirs)
	for _, key := range keys {
		name := fmt.Sprint(key)
		merged := m.merge(path+"/"+escape(name), baseKeys.entry(name), oursKeys.entry(name), theirsKeys.entry(name))
		if merged.Exists {
			out = append(out, yaml.MapItem{Key: key, Value: merged.Data})
		}
	}
	return out
}

// byID merges two lists whose entries are all mappings with an id of their own (and so is the base, if known), entry
// by entry: an entry is named by its id ("id=…"). The order is that of the side that changed it (ours, if both did);
// an entry only the other side added comes after the one it follows there.
func (m *merger) byID(path string, base []any, known bool, ours, theirs []any) ([]any, bool) {
	oursIDs, oursByID, ok := ids(ours)
	if !ok {
		return nil, false
	}
	theirsIDs, theirsByID, ok := ids(theirs)
	if !ok {
		return nil, false
	}
	baseIDs, baseByID, ok := ids(base)
	if known && !ok {
		return nil, false
	}
	frame, other := oursIDs, theirsIDs
	if known && slices.Equal(oursIDs, baseIDs) {
		frame, other = theirsIDs, oursIDs
	}
	order := orderOf(frame, other)
	out := make([]any, 0, len(order))
	for _, id := range order {
		merged := m.merge(path+"/id="+escape(id), lookup(baseByID, id), lookup(oursByID, id), lookup(theirsByID, id))
		if merged.Exists {
			out = append(out, merged.Data)
		}
	}
	return out, true
}

// orderOf is the order of the ids of frame, with each id only other has right after the id it follows there (at the
// start for its first): in one pass, for a list of thousands of entries. An id only other has follows either one frame
// has or another only other has, and no two follow the same.
func orderOf(frame, other []string) []string {
	inFrame := make(map[string]bool, len(frame))
	for _, id := range frame {
		inFrame[id] = true
	}
	following := map[string]string{} // an id ("" the start) → the id only other has that comes right after it
	for k, id := range other {
		if inFrame[id] {
			continue
		}
		before := ""
		if k > 0 {
			before = other[k-1]
		}
		following[before] = id
	}
	order := make([]string, 0, len(frame)+len(following))
	chain := func(id string) {
		for next, ok := following[id]; ok; next, ok = following[next] {
			order = append(order, next)
		}
	}
	chain("")
	for _, id := range frame {
		order = append(order, id)
		chain(id)
	}
	return order
}

// ids returns the ids of the entries of a list, in order, if every entry is a mapping with an id of its own.
func ids(list []any) ([]string, map[string]any, bool) {
	order := make([]string, 0, len(list))
	byID := make(map[string]any, len(list))
	for _, item := range list {
		mapping, ok := item.(yaml.MapSlice)
		if !ok {
			return nil, nil, false
		}
		id, _ := entry(mapping, "id").Data.(string)
		if id == "" || byID[id] != nil {
			return nil, nil, false
		}
		order = append(order, id)
		byID[id] = item
	}
	return order, byID, true
}

func entry(mapping yaml.MapSlice, key string) Value {
	for _, item := range mapping {
		if fmt.Sprint(item.Key) == key {
			return Of(item.Value)
		}
	}
	return Value{}
}

// escape writes a key as a segment of a path (as a JSON pointer does: "~" as "~0", "/" as "~1").
func escape(key string) string { return escaping.Replace(key) }

var escaping = strings.NewReplacer("~", "~0", "/", "~1")

// Segments splits a path into the keys and list entries it names: a key as it is, an entry by its index ("2") or its
// id ("id=intro").
func Segments(path string) []string {
	if path == "" {
		return nil
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for k, part := range parts {
		parts[k] = unescape(part)
	}
	return parts
}

// same compares two values as data: mappings regardless of the order of their keys, numbers regardless of how they
// were read.
func same(a, b Value) bool {
	return a.Exists == b.Exists && (!a.Exists || reflect.DeepEqual(plain(a.Data), plain(b.Data)))
}

type number string

func plain(value any) any {
	switch value := value.(type) {
	case yaml.MapSlice:
		out := make(map[string]any, len(value))
		for _, item := range value {
			out[fmt.Sprint(item.Key)] = plain(item.Value)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for k, item := range value {
			out[k] = plain(item)
		}
		return out
	case int:
		return number(strconv.Itoa(value))
	case int64:
		return number(strconv.FormatInt(value, 10))
	case uint64:
		return number(strconv.FormatUint(value, 10))
	case float64:
		if value == float64(int64(value)) {
			return number(strconv.FormatInt(int64(value), 10))
		}
		return number(strconv.FormatFloat(value, 'g', -1, 64))
	case json.Number:
		return number(value.String())
	}
	return value
}
