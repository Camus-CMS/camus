package admin

import (
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// Changing a list or a mapping of a page (the content elements of an area: insert, move, remove; a list of references;
// what a page takes of the areas it inherits) is a structural edit: unlike a text value it has no single line to patch.
// Rather than rewriting the whole file (which would lose every comment), replaceListBlock replaces only the text of
// that one entry ("elements" under "fields", say) and leaves every other line as it is. Afterwards it parses both
// versions and checks that nothing but that one entry changed; if it cannot be sure (an unusual layout of the file),
// it says so and the caller falls back to rewriting the data, which loses comments, and tells the user.

// replaceListBlock returns text with the value of the entry key under section ("fields", "meta") replaced by list (an
// ordered YAML value: a list, or a mapping). A comment at the end of the key line stays, those further inside the old
// entry are lost; a list of plain values in brackets stays in brackets; everything outside the entry stays byte for
// byte.
func replaceListBlock(text, section, key string, list any) (string, error) {
	if strings.ContainsRune(text, '\r') || !utf8.ValidString(text) || strings.HasPrefix(text, "\ufeff") {
		return "", unsafef("unsupported line endings or encoding")
	}
	file, err := parser.ParseBytes([]byte(text), parser.ParseComments)
	if err != nil || len(file.Docs) != 1 || file.Docs[0].Body == nil {
		return "", unsafef("cannot parse")
	}
	lines := strings.Split(text, "\n")

	sectionEntry, err := childEntry(file.Docs[0].Body, section)
	if err != nil {
		return "", err
	}
	var result []string
	switch sectionEntry {
	case nil: // no section yet: append the whole section
		result = append(trimTrailingEmpty(lines), section+":")
		result = append(result, listBlock(key, 2, list)...)
		result = append(result, "")
	default:
		sectionIndent := entryIndent(sectionEntry)
		sectionLine := entryLine(sectionEntry)
		entry, err := childEntry(sectionEntry.Value, key)
		if err != nil {
			return "", err
		}
		if entry != nil { // replace the existing entry
			if list == nil {
				list = []any{}
			}
			if result, err = replaceEntryLines(lines, entry, list); err != nil {
				return "", err
			}
		} else {
			// the section exists without the entry: add it at the end of the section, indented like its other entries
			end := regionEnd(lines, sectionLine, sectionIndent)
			indent := sectionIndent + 2
			if first, ok := firstChildIndent(lines, sectionLine, end); ok {
				indent = first
			}
			result = append(
				append(append([]string{}, lines[:end]...), listBlock(key, indent, list)...),
				lines[end:]...)
		}
	}
	out := strings.Join(result, "\n")
	if err := verifyListBlock(text, out, section, key, list); err != nil {
		return "", err
	}
	return out, nil
}

// listBlock writes the entry key at the given indentation: the key and, below it, the list (or the mapping) as block
// YAML.
func listBlock(key string, indent int, list any) []string {
	pad := strings.Repeat(" ", indent)
	if empty, isEmpty := emptyValue(list); isEmpty {
		return []string{pad + key + ": " + empty}
	}
	block, err := blockLines(pad+"  ", list)
	if err != nil {
		return []string{pad + key + ": []"}
	}
	return append([]string{pad + key + ":"}, block...)
}

// emptyValue says how an empty list ("[]") or mapping ("{}") is written, and whether value is one.
func emptyValue(value any) (string, bool) {
	switch v := value.(type) {
	case []any:
		return "[]", len(v) == 0
	case yaml.MapSlice:
		return "{}", len(v) == 0
	case nil:
		return "[]", true
	}
	return "", false
}

// childEntry finds the entry called key inside a block mapping; nil (no error) if there is none. A flow-style mapping
// ({a: 1}) is not supported, so the caller falls back.
func childEntry(node ast.Node, key string) (*ast.MappingValueNode, error) {
	if node == nil {
		return nil, nil
	}
	list, flow, ok := entries(node)
	if !ok {
		if _, isNull := node.(*ast.NullNode); isNull {
			return nil, nil
		}
		return nil, unsafef("%q is not a mapping", key)
	}
	if flow {
		return nil, unsafef("flow style")
	}
	for _, mv := range list {
		if keyOf(mv) == key {
			return mv, nil
		}
	}
	return nil, nil
}

func entryLine(mv *ast.MappingValueNode) int   { return mv.Key.GetToken().Position.Line - 1 }
func entryIndent(mv *ast.MappingValueNode) int { return mv.Key.GetToken().Position.Column - 1 }

func trimTrailingEmpty(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// firstChildIndent returns the indentation of the first non-empty line below a key, which is how the section's own
// entries are indented.
func firstChildIndent(lines []string, keyLine, end int) (int, bool) {
	for i := keyLine + 1; i < end && i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != "" && !strings.HasPrefix(strings.TrimSpace(lines[i]), "#") {
			return leadingSpaces(lines[i]), true
		}
	}
	return 0, false
}

// verifyListBlock parses both texts and checks that the new one equals the old one with the entry key under section
// replaced by list, and that nothing else differs.
func verifyListBlock(before, after, section, key string, list any) error {
	var beforeValue, afterValue any
	if err := yaml.Unmarshal([]byte(before), &beforeValue); err != nil {
		return unsafef("cannot parse the original")
	}
	if err := yaml.Unmarshal([]byte(after), &afterValue); err != nil {
		return unsafef("the result would not be valid YAML")
	}
	data, err := marshalYAML(list)
	if err != nil {
		return unsafef("cannot write the list")
	}
	var wanted any
	if empty, isEmpty := emptyValue(list); isEmpty {
		wanted = []any{}
		if empty == "{}" {
			wanted = map[string]any{}
		}
	} else if err := yaml.Unmarshal(data, &wanted); err != nil {
		return unsafef("cannot read back the list")
	}
	root, ok := beforeValue.(map[string]any)
	if !ok {
		return unsafef("the page is not a mapping")
	}
	expected := map[string]any{}
	for k, v := range root {
		expected[k] = v
	}
	entries, _ := expected[section].(map[string]any)
	copied := map[string]any{}
	for k, v := range entries {
		copied[k] = v
	}
	copied[key] = wanted
	expected[section] = copied
	if !reflect.DeepEqual(expected, afterValue) {
		return unsafef("the rewritten page differs in more than the list")
	}
	return nil
}
