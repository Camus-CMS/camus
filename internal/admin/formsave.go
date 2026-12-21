package admin

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// Saving from the form sends the whole page as data. Writing that data as a new file would change the formatting of
// every field the editor did not touch (a list in brackets becomes a list of lines, quotes come and go) and lose every
// comment. keepFormatting therefore writes only what changed into the text as it is: a text with patchYAML (which
// keeps a block of running text a block), any other value by replacing the lines of its entry, a field that came after
// the last entry of its section, a field that went with removeYAML. Every other line stays byte for byte. Where a
// change cannot be made safely in its place (a list item in brackets, say), the entry around it is replaced as a whole;
// at the top the caller writes the data as a whole page, as before.

// keepFormatting returns text, the page as it is now, changed to hold data; ErrPatchUnsafe when that cannot be done
// safely.
func keepFormatting(text string, data yaml.MapSlice) (string, error) {
	before, err := parseOrdered(text)
	if err != nil {
		return "", unsafef("the page does not parse")
	}
	out, err := writeChanges(text, nil, before, data)
	if err != nil {
		return "", err
	}
	if parsed, err := parseOrdered(out); err != nil || !sameData(parsed, data) {
		return "", unsafef("the result differs from the data")
	}
	return out, nil
}

// writeChanges changes text where the value under segs went from before to after: entry by entry inside it where it
// can, else the entry as a whole.
func writeChanges(text string, segs []string, before, after any) (string, error) {
	if sameData(before, after) {
		return text, nil
	}
	out, err := writeInside(text, segs, before, after)
	if err == nil || len(segs) == 0 {
		return out, err
	}
	return setEntry(text, segs, after)
}

// writeInside changes what lies inside two mappings, or inside two lists of mappings of the same length, one entry at
// a time.
func writeInside(text string, segs []string, before, after any) (string, error) {
	switch after := after.(type) {
	case yaml.MapSlice:
		old, ok := before.(yaml.MapSlice)
		if !ok {
			return "", unsafef("%q was no mapping", strings.Join(segs, "."))
		}
		return writeMapping(text, segs, old, after)
	case []any:
		old, ok := before.([]any)
		if !ok || len(old) != len(after) || !allMappings(old) || !allMappings(after) {
			return "", unsafef("%q is not the same list of mappings", strings.Join(segs, "."))
		}
		for i := range after {
			var err error
			if text, err = writeChanges(text, withSeg(segs, strconv.Itoa(i)), old[i], after[i]); err != nil {
				return "", err
			}
		}
		return text, nil
	}
	return "", unsafef("%q is a single value", strings.Join(segs, "."))
}

// writeMapping changes the entries of a mapping: those that changed or came, then those that went.
func writeMapping(text string, segs []string, before, after yaml.MapSlice) (string, error) {
	var err error
	for _, item := range after {
		key := fmt.Sprint(item.Key)
		if old, had := entryValue(before, key); had {
			text, err = writeChanges(text, withSeg(segs, key), old, item.Value)
		} else {
			text, err = setEntry(text, withSeg(segs, key), item.Value)
		}
		if err != nil {
			return "", err
		}
	}
	for _, item := range before {
		key := fmt.Sprint(item.Key)
		if _, kept := entryValue(after, key); !kept {
			if text, err = removeYAML(text, withSeg(segs, key)); err != nil {
				return "", err
			}
		}
	}
	return text, nil
}

// setEntry writes value as the entry under segs: a text with patchYAML, anything else (or a text where patchYAML
// cannot) in place of the lines of the entry, or after the last entry of its mapping when there is none.
func setEntry(text string, segs []string, value any) (string, error) {
	if str, ok := value.(string); ok {
		if out, err := patchYAML(text, segs, str); err == nil {
			return out, nil
		}
	}
	file, err := parser.ParseBytes([]byte(text), parser.ParseComments)
	if err != nil || len(file.Docs) != 1 || file.Docs[0].Body == nil || strings.ContainsRune(text, '\r') {
		return "", unsafef("cannot parse")
	}
	entry, siblings, err := entryAt(file.Docs[0].Body, segs)
	if err != nil {
		return "", err
	}
	lines := strings.Split(text, "\n")
	var out []string
	if entry != nil {
		out, err = replaceEntryLines(lines, entry, value)
	} else {
		out, err = appendEntryLines(lines, siblings, segs[len(segs)-1], value)
	}
	if err != nil {
		return "", err
	}
	result := strings.Join(out, "\n")
	before, err := parseOrdered(text)
	if err != nil {
		return "", unsafef("the original does not parse")
	}
	parsed, err := parseOrdered(result)
	if err != nil {
		return "", unsafef("the result does not parse: %v", err)
	}
	if want, ok := withValue(before, segs, value); !ok || !sameData(want, parsed) {
		return "", unsafef("the result differs from the expected content")
	}
	return result, nil
}

// entryAt finds the entry under segs in a block mapping (list items of block lists on the way). A missing last entry
// gives nil and the entries of the mapping it would belong to.
func entryAt(body ast.Node, segs []string) (*ast.MappingValueNode, []*ast.MappingValueNode, error) {
	node := body
	for i, segment := range segs {
		if seq, ok := node.(*ast.SequenceNode); ok {
			idx, err := strconv.Atoi(segment)
			if err != nil || idx < 0 || idx >= len(seq.Values) || seq.IsFlowStyle || i == len(segs)-1 {
				return nil, nil, unsafef("no block list item %q", segment)
			}
			node = seq.Values[idx]
			continue
		}
		list, flow, ok := entries(node)
		if !ok || flow {
			return nil, nil, unsafef("%q is not a block mapping", strings.Join(segs[:i], "."))
		}
		var hit *ast.MappingValueNode
		for _, mv := range list {
			if keyOf(mv) == segment {
				hit = mv
			}
		}
		if i == len(segs)-1 {
			return hit, list, nil
		}
		if hit == nil {
			return nil, nil, unsafef("no entry %q", strings.Join(segs[:i+1], "."))
		}
		node = hit.Value
	}
	return nil, nil, unsafef("empty path")
}

// replaceEntryLines puts the lines of value in place of the lines of entry: its key line and everything below it. A
// comment at the end of the key line stays; a list written in brackets stays in brackets.
func replaceEntryLines(lines []string, entry *ast.MappingValueNode, value any) ([]string, error) {
	keyIdx, indent := entryLine(entry), entryIndent(entry)
	if keyIdx < 0 || keyIdx >= len(lines) {
		return nil, unsafef("position out of range")
	}
	prefix, keyRaw, rest, ok := splitKeyLine(lines[keyIdx], indent)
	if !ok {
		return nil, unsafef("cannot read the key line")
	}
	seq, isList := entry.Value.(*ast.SequenceNode)
	repl, err := entryLines(prefix, keyRaw, indent, value, isList && seq.IsFlowStyle, trailingComment(rest))
	if err != nil {
		return nil, err
	}
	out := append(append([]string{}, lines[:keyIdx]...), repl...)
	return append(out, lines[regionEnd(lines, keyIdx, indent):]...), nil
}

// appendEntryLines adds the entry key: value after the last of siblings, indented like them.
func appendEntryLines(lines []string, siblings []*ast.MappingValueNode, key string, value any) ([]string, error) {
	if len(siblings) == 0 {
		return nil, unsafef("an empty mapping")
	}
	if key == "" || strings.ContainsAny(key, ":#'\"{}[]&*!|>%@`,") || strings.TrimSpace(key) != key {
		return nil, unsafef("unusual key %q", key)
	}
	last := siblings[len(siblings)-1]
	keyIdx, indent := entryLine(last), entryIndent(last)
	if keyIdx < 0 || keyIdx >= len(lines) {
		return nil, unsafef("position out of range")
	}
	end := regionEnd(lines, keyIdx, indent)
	add, err := entryLines(strings.Repeat(" ", indent), key, indent, value, false, "")
	if err != nil {
		return nil, err
	}
	out := append(append([]string{}, lines[:end]...), add...)
	return append(out, lines[end:]...), nil
}

// entryLines writes the entry keyRaw: value with the key at column indent (prefix holds what comes before the key on
// its line, the dash of a list item for example). A text as patchYAML writes it, a list of plain values in brackets
// when flow says so, an empty list or mapping as [] or {}, other single values on the key line, lists and mappings
// below it.
func entryLines(prefix, keyRaw string, indent int, value any, flow bool, comment string) ([]string, error) {
	head := prefix + keyRaw + ":"
	switch value := value.(type) {
	case string:
		return valueLines(prefix, keyRaw, comment, indent, value), nil
	case []any:
		if len(value) == 0 {
			return []string{head + " []" + comment}, nil
		}
		if items, ok := flowItems(value); ok && flow {
			return []string{head + " [" + strings.Join(items, ", ") + "]" + comment}, nil
		}
	case yaml.MapSlice:
		if len(value) == 0 {
			return []string{head + " {}" + comment}, nil
		}
	default: // a number, true or false, null
		single, err := marshalYAML(value)
		if err != nil || strings.Contains(strings.TrimSpace(string(single)), "\n") {
			return nil, unsafef("cannot write the value")
		}
		return []string{head + " " + strings.TrimSpace(string(single)) + comment}, nil
	}
	block, err := blockLines(strings.Repeat(" ", indent+2), value)
	if err != nil {
		return nil, err
	}
	return append([]string{head + comment}, block...), nil
}

// blockLines writes a list or a mapping as block YAML, every line behind pad.
func blockLines(pad string, value any) ([]string, error) {
	data, err := yaml.MarshalWithOptions(quoteTimes(value), yaml.Indent(2), yaml.IndentSequence(true))
	if err != nil {
		return nil, unsafef("cannot write the value")
	}
	// The writer may indent a list at the top itself; take away what all lines share, so the value sits exactly at pad.
	written := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	common := -1
	for _, line := range written {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if indent := leadingSpaces(line); common < 0 || indent < common {
			common = indent
		}
	}
	lines := make([]string, 0, len(written))
	for _, line := range written {
		if strings.TrimSpace(line) == "" {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, pad+line[common:])
	}
	return lines, nil
}

// flowItems writes the items of a list of single-line texts, numbers and true/false as they stand between brackets;
// false when the list holds anything else.
func flowItems(list []any) ([]string, bool) {
	items := make([]string, 0, len(list))
	for _, item := range list {
		switch item := item.(type) {
		case string:
			if strings.Contains(item, "\n") {
				return nil, false
			}
			if safePlain(item) && !strings.ContainsAny(item, ",[]{}") {
				items = append(items, item)
			} else {
				items = append(items, jsonString(item))
			}
		case bool, int64, uint64, float64:
			single, err := marshalYAML(item)
			if err != nil {
				return nil, false
			}
			items = append(items, strings.TrimSpace(string(single)))
		default:
			return nil, false
		}
	}
	return items, true
}

// withValue returns tree with value under segs (a missing last key is added at the end of its mapping); false when
// segs lead nowhere.
func withValue(tree any, segs []string, value any) (any, bool) {
	if len(segs) == 0 {
		return value, true
	}
	switch node := tree.(type) {
	case yaml.MapSlice:
		out := append(yaml.MapSlice{}, node...)
		for i, item := range out {
			if fmt.Sprint(item.Key) == segs[0] {
				inner, ok := withValue(item.Value, segs[1:], value)
				out[i].Value = inner
				return out, ok
			}
		}
		if len(segs) > 1 {
			return tree, false
		}
		return append(out, yaml.MapItem{Key: segs[0], Value: value}), true
	case []any:
		idx, err := strconv.Atoi(segs[0])
		if err != nil || idx < 0 || idx >= len(node) {
			return tree, false
		}
		out := append([]any{}, node...)
		inner, ok := withValue(out[idx], segs[1:], value)
		out[idx] = inner
		return out, ok
	}
	return tree, false
}

// sameData compares two values as data: mappings regardless of the order of their keys, numbers regardless of how
// they were read (a whole number from JSON and from YAML).
func sameData(a, b any) bool { return reflect.DeepEqual(plainData(a), plainData(b)) }

type number string

func plainData(value any) any {
	switch value := value.(type) {
	case yaml.MapSlice:
		out := make(map[string]any, len(value))
		for _, item := range value {
			out[fmt.Sprint(item.Key)] = plainData(item.Value)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = plainData(item)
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
		return plainData(numberOf(value))
	}
	return value
}

// numberOf reads a JSON number as a whole number where it is one.
func numberOf(value json.Number) any {
	if whole, err := value.Int64(); err == nil {
		return whole
	}
	float, _ := value.Float64()
	return float
}

func entryValue(mapping yaml.MapSlice, key string) (any, bool) {
	for _, item := range mapping {
		if fmt.Sprint(item.Key) == key {
			return item.Value, true
		}
	}
	return nil, false
}

func allMappings(list []any) bool {
	for _, item := range list {
		if _, ok := item.(yaml.MapSlice); !ok {
			return false
		}
	}
	return true
}

func withSeg(segs []string, segment string) []string {
	return append(append(make([]string, 0, len(segs)+1), segs...), segment)
}
