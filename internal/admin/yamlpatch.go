package admin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// Direct editing changes single values of a YAML file. The file must not be
// rewritten in the process: comments, order and formatting of everything else stay byte for byte
// intact (editors also maintain files by hand). That is why only the text range of the
// one value is replaced; the AST only serves to find the line.
//
// Every change is then checked semantically: the result must be exactly the old content
// with the one new value. Otherwise patchYAML returns ErrPatchUnsafe, and the
// caller falls back to rewriting the data (which loses comments).

// ErrPatchUnsafe means the YAML text cannot be changed in place safely.
var ErrPatchUnsafe = errors.New("yaml patch not applicable")

func unsafef(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrPatchUnsafe, fmt.Sprintf(format, a...))
}

// patchYAML sets the string value under segs (e.g. ["fields","body"]; numbers are list indexes).
func patchYAML(text string, segs []string, value string) (string, error) {
	lines, loc, err := find(text, segs)
	if err != nil {
		return "", err
	}
	var out []string
	if loc.found != nil {
		out, err = replaceExisting(lines, loc, value)
	} else {
		out, err = insertMissing(lines, loc, value)
	}
	if err != nil {
		return "", err
	}
	result := strings.Join(out, "\n")
	if err := verifyPatch(text, result, segs, value); err != nil {
		return "", err
	}
	return result, nil
}

// keepLineEnd returns value with a line break at its end where the text it replaces under segs ends in one, as every
// block written by hand does ("body: |"). The page does not show it, so a text changed there comes without it, and the
// line of the key would change with it ("body: |-"): a second change in Git that nobody made. An emptied text is empty.
func keepLineEnd(text string, segs []string, value string) string {
	if value == "" || strings.HasSuffix(value, "\n") {
		return value
	}
	data, err := parseOrdered(text)
	if err != nil {
		return value
	}
	if old, ok := valueAt(data, segs).(string); ok && strings.HasSuffix(old, "\n") {
		return value + "\n"
	}
	return value
}

// valueAt is the value at a path of keys and indexes in a parsed document, nil where there is none.
func valueAt(tree any, segs []string) any {
	current := tree
	for _, segment := range segs {
		switch node := current.(type) {
		case yaml.MapSlice:
			current, _ = entryValue(node, segment)
		case []any:
			idx, err := strconv.Atoi(segment)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil
			}
			current = node[idx]
		default:
			return nil
		}
	}
	return current
}

// removeYAML removes the entry under segs: an optional field that was emptied is left out, as the form does. Only the
// lines of the entry go; an entry that is not there leaves the text as it is.
func removeYAML(text string, segs []string) (string, error) {
	lines, loc, err := find(text, segs)
	if err != nil {
		return "", err
	}
	if loc.found == nil {
		return text, nil
	}
	tok := loc.found.Key.GetToken()
	keyIdx, indent := tok.Position.Line-1, tok.Position.Column-1
	if keyIdx < 0 || keyIdx >= len(lines) {
		return "", unsafef("position out of range")
	}
	prefix, _, _, ok := splitKeyLine(lines[keyIdx], indent)
	if !ok || strings.TrimSpace(prefix) != "" {
		return "", unsafef(
			"the entry begins a list item",
		) // "- name: x": the dash belongs to the item, not to the entry
	}
	out := append([]string{}, lines[:keyIdx]...)
	result := strings.Join(append(out, lines[regionEnd(lines, keyIdx, indent):]...), "\n")
	before, err := parseOrdered(text)
	if err != nil {
		return "", unsafef("original does not parse")
	}
	after, err := parseOrdered(result)
	if err != nil {
		return "", unsafef("result does not parse: %v", err)
	}
	if want, _ := removePath(before, segs); !reflect.DeepEqual(want, after) {
		return "", unsafef("result differs from the expected content")
	}
	return result, nil
}

// ---- Finding -------------------------------------------------------------------------------

// find parses the text and locates segs in it (see locate), with the text split into lines.
func find(text string, segs []string) ([]string, location, error) {
	if len(segs) == 0 {
		return nil, location{}, unsafef("empty path")
	}
	if strings.ContainsRune(text, '\r') || !utf8.ValidString(text) || strings.HasPrefix(text, "\ufeff") {
		return nil, location{}, unsafef("unsupported line endings or encoding")
	}
	file, err := parser.ParseBytes([]byte(text), parser.ParseComments)
	if err != nil || len(file.Docs) == 0 || file.Docs[0].Body == nil {
		return nil, location{}, unsafef("cannot parse")
	}
	if len(file.Docs) > 1 {
		return nil, location{}, unsafef("multiple documents")
	}
	loc, err := locate(file.Docs[0].Body, segs)
	return strings.Split(text, "\n"), loc, err
}

type location struct {
	found *ast.MappingValueNode // existing entry (nil: missing)
	// For a missing entry: the deepest existing section and the missing keys below it.
	anchor  []*ast.MappingValueNode // entries of the deepest existing mapping
	missing []string
	root    bool // anchor is the top-level mapping of the document
}

func entries(n ast.Node) ([]*ast.MappingValueNode, bool, bool) {
	switch t := n.(type) {
	case *ast.MappingNode:
		return t.Values, t.IsFlowStyle, true
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{t}, false, true
	}
	return nil, false, false
}

func keyOf(mv *ast.MappingValueNode) string {
	if mv.Key == nil || mv.Key.GetToken() == nil {
		return ""
	}
	return mv.Key.GetToken().Value
}

// locate finds the entry that segs address in the parsed document. If it exists, the result holds that value; if not,
// it holds the deepest section that does exist and the keys still missing below it, so the caller can create them.
func locate(body ast.Node, segs []string) (location, error) {
	var loc location
	cur := body
	for i, segment := range segs {
		last := i == len(segs)-1
		if seq, ok := cur.(*ast.SequenceNode); ok {
			idx, err := strconv.Atoi(segment)
			if err != nil || idx < 0 || idx >= len(seq.Values) {
				return loc, unsafef("no list item %q", segment)
			}
			if seq.IsFlowStyle {
				return loc, unsafef("flow style")
			}
			if last {
				return loc, unsafef("list items without a key are not supported")
			}
			cur = seq.Values[idx]
			continue
		}
		list, flow, ok := entries(cur)
		if !ok || flow {
			return loc, unsafef("%q is not a block mapping", strings.Join(segs[:i], "."))
		}
		var hit *ast.MappingValueNode
		for _, mv := range list {
			if keyOf(mv) == segment {
				hit = mv
			}
		}
		if hit == nil {
			loc.anchor, loc.missing, loc.root = list, segs[i:], i == 0
			return loc, nil
		}
		if last {
			switch hit.Value.(type) {
			case *ast.MappingNode,
				*ast.MappingValueNode,
				*ast.SequenceNode,
				*ast.AnchorNode,
				*ast.AliasNode,
				*ast.TagNode:
				return loc, unsafef("%q is not a plain value", strings.Join(segs, "."))
			}
			loc.found = hit
			return loc, nil
		}
		cur = hit.Value
	}
	return loc, unsafef("path not resolved")
}

// ---- Lines and ranges -------------------------------------------------------------------

func leadingSpaces(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

// regionEnd: the first line after the value that begins at line keyIdx. It includes all following
// lines that are empty or indented deeper than the key (block scalars, continuation lines);
// empty lines at the end no longer belong to it.
func regionEnd(lines []string, keyIdx, indent int) int {
	j := keyIdx + 1
	for j < len(lines) {
		if strings.TrimSpace(lines[j]) != "" && leadingSpaces(lines[j]) <= indent {
			break
		}
		j++
	}
	for j > keyIdx+1 && strings.TrimSpace(lines[j-1]) == "" {
		j--
	}
	return j
}

// splitKeyLine splits "<prefix><key>:<rest>" at column indent.
func splitKeyLine(line string, indent int) (prefix, keyRaw, rest string, ok bool) {
	if indent > len(line) {
		return
	}
	prefix, tail := line[:indent], line[indent:]
	if tail == "" {
		return
	}
	if tail[0] == '"' || tail[0] == '\'' {
		quote := tail[0]
		i := 1
		for i < len(tail) {
			if quote == '"' && tail[i] == '\\' {
				i += 2
				continue
			}
			if tail[i] == quote {
				if quote == '\'' && i+1 < len(tail) && tail[i+1] == '\'' {
					i += 2
					continue
				}
				break
			}
			i++
		}
		if i >= len(tail) {
			return
		}
		keyRaw, rest = tail[:i+1], strings.TrimLeft(tail[i+1:], " ")
		if !strings.HasPrefix(rest, ":") {
			return
		}
		return prefix, keyRaw, rest[1:], true
	}
	for i := 0; i < len(tail); i++ {
		if tail[i] == ':' && (i+1 == len(tail) || tail[i+1] == ' ') {
			return prefix, tail[:i], tail[i+1:], true
		}
	}
	return
}

// trailingComment returns the comment at the end of a value line (with its leading spaces) or "".
func trailingComment(afterColon string) string {
	trimmed := strings.TrimLeft(afterColon, " ")
	lead := len(afterColon) - len(trimmed)
	end := 0
	switch {
	case strings.HasPrefix(trimmed, `"`):
		i := 1
		for i < len(trimmed) && trimmed[i] != '"' {
			if trimmed[i] == '\\' {
				i++
			}
			i++
		}
		end = i + 1
	case strings.HasPrefix(trimmed, "'"):
		i := 1
		for i < len(trimmed) {
			if trimmed[i] == '\'' {
				if i+1 < len(trimmed) && trimmed[i+1] == '\'' {
					i += 2
					continue
				}
				break
			}
			i++
		}
		end = i + 1
	default:
		if strings.HasPrefix(trimmed, "#") {
			return afterColon // only a comment (the value is in the following lines)
		}
		i := strings.Index(trimmed, " #")
		if i < 0 {
			return ""
		}
		end = len(strings.TrimRight(trimmed[:i], " ")) // the gap before the comment belongs to the comment
	}
	if end > len(trimmed) {
		end = len(trimmed)
	}
	rest := trimmed[end:]
	if tr := strings.TrimLeft(rest, " "); strings.HasPrefix(tr, "#") {
		return afterColon[lead+end:]
	}
	return ""
}

// ---- Writing values -----------------------------------------------------------------------

func jsonString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

func printable(s string) bool {
	for _, r := range s {
		if r == '\n' || r == '\t' {
			continue
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x2028 || r == 0x2029 || r == 0xfeff {
			return false
		}
	}
	return true
}

var (
	numberLike = regexp.MustCompile(
		`^[+-]?(\d[\d_]*)?(\.\d*)?([eE][+-]?\d+)?$|^0[xob][0-9a-fA-F_]+$|^[+-]?\.(inf|nan)$`,
	)
	dateLike = regexp.MustCompile(`^\d{4}-\d{1,2}-\d{1,2}|^\d+(:\d+)+`)
	keywords = map[string]bool{
		"true":  true,
		"false": true,
		"null":  true,
		"yes":   true,
		"no":    true,
		"on":    true,
		"off":   true,
		"y":     true,
		"n":     true,
		"~":     true,
	}
)

// safePlain: may value be written as an unquoted scalar? Deliberately conservative: when in doubt
// it is double-quoted. The decision of the YAML library is not enough for this ("- dash" would stay
// unquoted and would not be valid YAML).
func safePlain(text string) bool {
	if text == "" || strings.TrimSpace(text) != text || !printable(text) || strings.ContainsRune(text, '\t') {
		return false
	}
	first, _ := utf8.DecodeRuneInString(text)
	if !unicode.IsLetter(first) && !unicode.IsDigit(first) {
		return false
	}
	if strings.Contains(text, ": ") || strings.Contains(text, " #") || strings.HasSuffix(text, ":") {
		return false
	}
	low := strings.ToLower(text)
	if keywords[low] || numberLike.MatchString(low) || dateLike.MatchString(low) {
		return false
	}
	return true
}

// scalar produces the YAML notation of value: single line (text) or as a block ("|-", "|" with lines).
func scalar(value string) (inline string, header string, body []string) {
	if !strings.Contains(value, "\n") {
		if value == "" {
			return `""`, "", nil
		}
		if safePlain(value) {
			return value, "", nil
		}
		return jsonString(value), "", nil
	}
	trailing := len(value) - len(strings.TrimRight(value, "\n"))
	content := strings.TrimRight(value, "\n")
	first := strings.SplitN(content, "\n", 2)[0]
	if !printable(value) || trailing > 1 || content == "" || strings.HasPrefix(first, " ") ||
		strings.HasPrefix(first, "\t") ||
		strings.ContainsRune(value, '\t') {
		return jsonString(value), "", nil
	}
	header = "|-"
	if trailing == 1 {
		header = "|"
	}
	return "", header, strings.Split(content, "\n")
}

func valueLines(prefix, keyRaw, comment string, indent int, value string) []string {
	inline, header, body := scalar(value)
	if header == "" {
		return []string{prefix + keyRaw + ": " + inline + comment}
	}
	out := []string{prefix + keyRaw + ": " + header + comment}
	pad := strings.Repeat(" ", indent+2)
	for _, l := range body {
		if l == "" {
			out = append(out, "")
		} else {
			out = append(out, pad+l)
		}
	}
	return out
}

func replaceExisting(lines []string, loc location, value string) ([]string, error) {
	tok := loc.found.Key.GetToken()
	keyIdx, indent := tok.Position.Line-1, tok.Position.Column-1
	if keyIdx < 0 || keyIdx >= len(lines) {
		return nil, unsafef("position out of range")
	}
	prefix, keyRaw, rest, ok := splitKeyLine(lines[keyIdx], indent)
	if !ok {
		return nil, unsafef("cannot read the key line")
	}
	end := regionEnd(lines, keyIdx, indent)
	repl := valueLines(prefix, keyRaw, trailingComment(rest), indent, value)
	out := append([]string{}, lines[:keyIdx]...)
	out = append(out, repl...)
	return append(out, lines[end:]...), nil
}

// insertMissing creates a missing entry below the deepest existing mapping.
func insertMissing(lines []string, loc location, value string) ([]string, error) {
	if len(loc.anchor) == 0 || len(loc.missing) == 0 {
		return nil, unsafef("nothing to insert into")
	}
	for _, m := range loc.missing {
		if _, err := strconv.Atoi(m); err == nil {
			return nil, unsafef("cannot create list items")
		}
		if m == "" || strings.ContainsAny(m, ":#'\"{}[]&*!|>%@`,") || strings.TrimSpace(m) != m {
			return nil, unsafef("unusual key %q", m)
		}
	}
	lastEntry := loc.anchor[len(loc.anchor)-1]
	tok := lastEntry.Key.GetToken()
	keyIdx, indent := tok.Position.Line-1, tok.Position.Column-1
	if keyIdx < 0 || keyIdx >= len(lines) {
		return nil, unsafef("position out of range")
	}
	after := regionEnd(lines, keyIdx, indent)
	var add []string
	for i, m := range loc.missing {
		if i == len(loc.missing)-1 {
			add = append(add, valueLines(strings.Repeat(" ", indent+2*i), m, "", indent+2*i, value)...)
		} else {
			add = append(add, strings.Repeat(" ", indent+2*i)+m+":")
		}
	}
	out := append([]string{}, lines[:after]...)
	out = append(out, add...)
	return append(out, lines[after:]...), nil
}

// ---- Checking --------------------------------------------------------------------------

func setPath(tree any, segs []string, value any) (any, bool) {
	if len(segs) == 0 {
		return value, true
	}
	switch node := tree.(type) {
	case yaml.MapSlice:
		out := make(yaml.MapSlice, len(node))
		copy(out, node)
		for i, it := range out {
			if fmt.Sprint(it.Key) == segs[0] {
				nv, ok := setPath(it.Value, segs[1:], value)
				out[i].Value = nv
				return out, ok
			}
		}
		// missing key: create the chain anew. Numbers are list indexes and cannot be created
		// out of nothing; they would otherwise silently become field names ("3").
		for _, segment := range segs {
			if _, err := strconv.Atoi(segment); err == nil {
				return tree, false
			}
		}
		nv := value
		for i := len(segs) - 1; i >= 1; i-- {
			nv = yaml.MapSlice{{Key: segs[i], Value: nv}}
		}
		return append(out, yaml.MapItem{Key: segs[0], Value: nv}), true
	case []any:
		idx, err := strconv.Atoi(segs[0])
		if err != nil || idx < 0 || idx >= len(node) {
			return tree, false
		}
		out := append([]any{}, node...)
		nv, ok := setPath(out[idx], segs[1:], value)
		out[idx] = nv
		return out, ok
	}
	return tree, false
}

// removePath returns tree without the entry under segs; found says whether there was one. List items are not removed
// this way.
func removePath(tree any, segs []string) (any, bool) {
	switch node := tree.(type) {
	case yaml.MapSlice:
		for i, it := range node {
			if fmt.Sprint(it.Key) != segs[0] {
				continue
			}
			if len(segs) == 1 {
				return append(append(yaml.MapSlice{}, node[:i]...), node[i+1:]...), true
			}
			nv, found := removePath(it.Value, segs[1:])
			out := append(yaml.MapSlice{}, node...)
			out[i].Value = nv
			return out, found
		}
	case []any:
		idx, err := strconv.Atoi(segs[0])
		if len(segs) == 1 || err != nil || idx < 0 || idx >= len(node) {
			return tree, false
		}
		nv, found := removePath(node[idx], segs[1:])
		out := append([]any{}, node...)
		out[idx] = nv
		return out, found
	}
	return tree, false
}

// verifyPatch makes sure that after == before with exactly the one new value.
func verifyPatch(before, after string, segs []string, value string) error {
	parsedBefore, err := parseOrdered(before)
	if err != nil {
		return unsafef("original does not parse")
	}
	parsedAfter, err := parseOrdered(after)
	if err != nil {
		return unsafef("result does not parse: %v", err)
	}
	want, ok := setPath(parsedBefore, segs, value)
	if !ok || !reflect.DeepEqual(want, parsedAfter) {
		return unsafef("result differs from the expected content")
	}
	return nil
}

// ---- Rewriting as the fallback --------------------------------------------------------------

// rewriteYAML sets the value in the data and writes it again (order stays, comments are lost).
func rewriteYAML(text string, segs []string, value any) (string, error) {
	v, err := parseOrdered(text)
	if err != nil {
		return "", err
	}
	nv, ok := setPath(v, segs, value)
	if !ok {
		return "", fmt.Errorf("path %q does not exist", strings.Join(segs, "."))
	}
	out, err := marshalYAML(nv)
	return string(out), err
}

// rewriteRemoval removes the entry under segs from the data and writes it again (comments are lost). Without the entry
// the text stays as it is.
func rewriteRemoval(text string, segs []string) (string, error) {
	v, err := parseOrdered(text)
	if err != nil {
		return "", err
	}
	nv, found := removePath(v, segs)
	if !found {
		return text, nil
	}
	out, err := marshalYAML(nv)
	return string(out), err
}

// splitPath: "fields.items.0.label" → ["fields","items","0","label"]
func splitPath(resourcePath string) ([]string, error) {
	if resourcePath == "" || len(resourcePath) > 200 {
		return nil, errors.New("invalid path")
	}
	segs := strings.Split(resourcePath, ".")
	for _, s := range segs {
		if s == "" || strings.ContainsAny(s, " \t\n/\\") {
			return nil, fmt.Errorf("invalid path %q", resourcePath)
		}
	}
	return segs, nil
}
