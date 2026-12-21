package admin

import (
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"

	"github.com/camus-cms/camus/internal/schema"
)

// migrateText makes the edits of a migration (see schema.Registry.Migrate) in the YAML text of a page, so that its
// comments and its layout stay wherever an edit does not reach: a key is renamed where it stands, a value replaced
// where it stands, an entry removed with its lines or, in a mapping in flow style ({type: card, …}), with its comma, a
// field filled after the others of its mapping. Where an edit cannot be made so (a value that spans lines, a list
// replaced as a whole), the page is written anew from its content, which loses its comments, as a save from the form
// does where it cannot patch. Either way the result holds what the edits make of the content, or nothing is changed.
func migrateText(text string, edits []schema.Edit) (string, error) {
	if len(edits) == 0 {
		return text, nil
	}
	want, err := parseOrdered(text)
	if err != nil {
		return "", err
	}
	for _, edit := range edits {
		var ok bool
		if want, ok = editTree(want, edit); !ok {
			return "", fmt.Errorf("the page has no %s to change", strings.Join(edit.Path, "."))
		}
	}
	out, inPlace := text, true
	for _, edit := range edits {
		next, err := editText(out, edit)
		if err != nil {
			inPlace = false
			break
		}
		out = next
	}
	if inPlace {
		if got, err := parseOrdered(out); err == nil && reflect.DeepEqual(got, want) {
			return out, nil
		}
	}
	data, err := marshalYAML(want)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// editTree makes an edit in the content of a page as parseOrdered reads it.
func editTree(tree any, edit schema.Edit) (any, bool) {
	switch {
	case edit.Rename != "":
		return renamePath(tree, edit.Path, edit.Rename)
	case edit.Remove:
		return removePath(tree, edit.Path)
	case edit.Set:
		return setPath(tree, edit.Path, edit.Value)
	}
	return tree, false
}

// renamePath gives the entry under segs the key name, where it stands.
func renamePath(tree any, segs []string, name string) (any, bool) {
	switch node := tree.(type) {
	case yaml.MapSlice:
		for i, item := range node {
			if fmt.Sprint(item.Key) != segs[0] {
				continue
			}
			out := append(yaml.MapSlice{}, node...)
			if len(segs) == 1 {
				out[i].Key = name
				return out, true
			}
			value, ok := renamePath(item.Value, segs[1:], name)
			out[i].Value = value
			return out, ok
		}
	case []any:
		index, err := strconv.Atoi(segs[0])
		if len(segs) == 1 || err != nil || index < 0 || index >= len(node) {
			return tree, false
		}
		out := append([]any{}, node...)
		value, ok := renamePath(node[index], segs[1:], name)
		out[index] = value
		return out, ok
	}
	return tree, false
}

// editText makes an edit in the text where the edit can be made in place (see migrateText), or says it cannot.
func editText(text string, edit schema.Edit) (string, error) {
	lines, found, err := yamlEntry(text, edit.Path)
	if err != nil {
		return "", err
	}
	switch {
	case edit.Rename != "":
		if found.key == nil {
			return "", unsafef("no key")
		}
		start, end, err := tokenSpan(lines, found.key.GetToken())
		if err != nil {
			return "", err
		}
		line := lines[found.key.GetToken().Position.Line-1]
		lines[found.key.GetToken().Position.Line-1] = line[:start] + edit.Rename + line[end:]
		return strings.Join(lines, "\n"), nil
	case edit.Remove:
		if found.flow == nil {
			return removeYAML(text, edit.Path)
		}
		return removeFlowEntry(lines, found)
	case edit.Set && found.value == nil:
		return insertEntry(text, lines, found, edit)
	case edit.Set:
		written, ok := inPlaceScalar(edit.Value)
		if !ok {
			return "", unsafef("not a single value")
		}
		at := found.value.GetToken()
		start, end, err := tokenSpan(lines, at)
		if err != nil {
			return "", err
		}
		line := lines[at.Position.Line-1]
		lines[at.Position.Line-1] = line[:start] + written + line[end:]
		return strings.Join(lines, "\n"), nil
	}
	return "", unsafef("no edit")
}

// yamlFound is an entry of the YAML of a page as yamlEntry finds it: its key (nil for an item of a list) and its value
// (nil where the key is missing), and the mapping in flow style it is in (nil for one in block style). For an entry
// that is missing, parent is the mapping it goes into.
type yamlFound struct {
	key, value ast.Node
	flow       *ast.MappingNode
	parent     ast.Node
}

// yamlEntry parses the text and finds the entry under segs (numbers are indexes of lists), in block or in flow style.
func yamlEntry(text string, segs []string) ([]string, yamlFound, error) {
	var found yamlFound
	if len(segs) == 0 || strings.ContainsRune(text, '\r') || !utf8.ValidString(text) {
		return nil, found, unsafef("unsupported text")
	}
	file, err := parser.ParseBytes([]byte(text), parser.ParseComments)
	if err != nil || len(file.Docs) != 1 || file.Docs[0].Body == nil {
		return nil, found, unsafef("cannot parse")
	}
	current := file.Docs[0].Body
	for i, segment := range segs {
		last := i == len(segs)-1
		switch node := current.(type) {
		case *ast.SequenceNode:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(node.Values) {
				return nil, found, unsafef("no item %q", segment)
			}
			current = node.Values[index]
			if last {
				found.value = current
			}
		case *ast.MappingNode, *ast.MappingValueNode:
			entries, flow, _ := entries(node)
			var hit *ast.MappingValueNode
			for _, entry := range entries {
				if keyOf(entry) == segment {
					hit = entry
				}
			}
			if !last && hit == nil {
				return nil, found, unsafef("no entry %q", segment)
			}
			if last {
				found.parent = node
				if mapping, isMapping := node.(*ast.MappingNode); isMapping && flow {
					found.flow = mapping
				}
				if hit != nil {
					found.key, found.value = hit.Key, hit.Value
				}
				break
			}
			current = hit.Value
		default:
			return nil, found, unsafef("%q is neither a mapping nor a list", strings.Join(segs[:i], "."))
		}
	}
	return strings.Split(text, "\n"), found, nil
}

// tokenSpan is where a token stands in its line, in bytes, as written: a key or a value on one line, quoted or not.
func tokenSpan(lines []string, at *token.Token) (int, int, error) {
	if at == nil || at.Position == nil || at.Position.Line < 1 || at.Position.Line > len(lines) {
		return 0, 0, unsafef("no position")
	}
	raw := strings.TrimSpace(at.Origin)
	if raw == "" || strings.Contains(raw, "\n") {
		return 0, 0, unsafef("not on one line")
	}
	line := lines[at.Position.Line-1]
	// the column counts characters; the line is cut in bytes
	if column := at.Position.Column - 1; column >= 0 && column <= utf8.RuneCountInString(line) {
		start := len(string([]rune(line)[:column]))
		if strings.HasPrefix(line[start:], raw) {
			return start, start + len(raw), nil
		}
	}
	if strings.Count(line, raw) == 1 {
		start := strings.Index(line, raw)
		return start, start + len(raw), nil
	}
	return 0, 0, unsafef("not found in its line")
}

// plainValue is a value that is written without quotes wherever it stands, in flow style too.
var plainValue = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// inPlaceScalar is how a single value is written in place: text plain where that is safe, else quoted.
func inPlaceScalar(value any) (string, bool) {
	switch value := value.(type) {
	case string:
		if plainValue.MatchString(value) && safePlain(value) {
			return value, true
		}
		return jsonString(value), true
	case bool:
		return strconv.FormatBool(value), true
	case int, int64, uint64, float64:
		return fmt.Sprint(value), true
	}
	return "", false
}

// removeFlowEntry removes an entry of a mapping in flow style on one line ({type: card, twitter: "@ada"}), with the
// comma before it, or after it where it is the first.
func removeFlowEntry(lines []string, found yamlFound) (string, error) {
	if found.key == nil || found.value == nil {
		return "", unsafef("no entry")
	}
	keyAt, valueAt := found.key.GetToken(), found.value.GetToken()
	if keyAt.Position.Line != valueAt.Position.Line {
		return "", unsafef("not on one line")
	}
	switch found.value.(type) {
	case *ast.MappingNode, *ast.SequenceNode:
		return "", unsafef("not a single value")
	}
	start, _, err := tokenSpan(lines, keyAt)
	if err != nil {
		return "", err
	}
	_, end, err := tokenSpan(lines, valueAt)
	if err != nil || end < start {
		return "", unsafef("value not found")
	}
	index := keyAt.Position.Line - 1
	line := lines[index]
	before := strings.TrimRight(line[:start], " ")
	switch {
	case strings.HasSuffix(before, ","):
		line = strings.TrimSuffix(before, ",") + line[end:]
	case strings.HasPrefix(strings.TrimLeft(line[end:], " "), ","):
		line = line[:start] + strings.TrimLeft(strings.TrimPrefix(strings.TrimLeft(line[end:], " "), ","), " ")
	default:
		line = line[:start] + line[end:]
	}
	lines[index] = line
	return strings.Join(lines, "\n"), nil
}

// insertEntry adds an entry that is not there: after the others of a mapping in flow style on one line, before its
// closing brace; in a block mapping as a patch of a single value does (see patchYAML).
func insertEntry(text string, lines []string, found yamlFound, edit schema.Edit) (string, error) {
	written, ok := inPlaceScalar(edit.Value)
	if !ok {
		return "", unsafef("not a single value")
	}
	name := edit.Path[len(edit.Path)-1]
	if found.flow == nil {
		value, isText := edit.Value.(string)
		if !isText {
			return "", unsafef("not a text")
		}
		return patchYAML(text, edit.Path, value)
	}
	end := found.flow.End
	if end == nil || end.Position == nil || found.flow.Start == nil ||
		found.flow.Start.Position.Line != end.Position.Line {
		return "", unsafef("not on one line")
	}
	start, _, err := tokenSpan(lines, end)
	if err != nil {
		return "", err
	}
	index := end.Position.Line - 1
	line := lines[index]
	entry := name + ": " + written
	if len(found.flow.Values) > 0 {
		entry = ", " + entry
	}
	lines[index] = strings.TrimRight(line[:start], " ") + entry + line[start:]
	return strings.Join(lines, "\n"), nil
}
