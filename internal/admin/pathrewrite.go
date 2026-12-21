package admin

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/model"
)

// This file rewrites the content paths inside a model's YAML text when a page, a media file or a folder is moved or
// copied.
//
// Two kinds of values hold a content path:
//
//   - explicit references, "ref:/news/a", anywhere inside a string (fields, navigation items, running text). The link
//     check knows these, so it can also tell which pages point at a moved file.
//   - plain path values such as "source: /posts" or "events: /events". Templates resolve them directly; the link check
//     does not see them. When a folder is renamed they must move along, otherwise a list on the home page silently
//     becomes empty.
//
// The text is edited in place, so comments, key order and indentation survive. Afterwards the result is parsed again
// and compared with what the old document should look like after applying the same mapping to its parsed values. If the
// two differ (for example because a multi-line text contained a line that looks like a path) nothing is written: a
// wrong guess is worse than a page that has to be fixed by hand.

// pathMapping says how a content path changes. Content paths are site-relative public paths ("/news/a",
// "/media/logo.png").
type pathMapping struct {
	from, to string
	// wholeTree: from is a folder, so everything below it ("/news/a" below "/news") changes too. For a single page or
	// file only the exact path changes.
	wholeTree bool
}

// apply returns the new path for a content path, or false if the mapping does not concern it.
func (m pathMapping) apply(contentPath string) (string, bool) {
	if contentPath == m.from {
		return m.to, true
	}
	if m.wholeTree && strings.HasPrefix(contentPath, m.from+"/") {
		return m.to + strings.TrimPrefix(contentPath, m.from), true
	}
	return "", false
}

// applyToValue maps a value that is a content path, tolerating one trailing slash ("/news/" is a path too).
func (m pathMapping) applyToValue(value string) (string, bool) {
	trimmed := strings.TrimSuffix(value, "/")
	if trimmed == "" {
		return "", false // "/" is the home page; the home page never moves
	}
	mapped, ok := m.apply(trimmed)
	if !ok {
		return "", false
	}
	return mapped + value[len(trimmed):], true
}

// valueChange describes one rewritten value, for the preview shown to the editor.
type valueChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

const contentPathChars = `[A-Za-z0-9_\-./~%]*`

var (
	// A block-style line whose value is exactly a content path: "source: /posts", "- /posts", "- label: x", "key:
	// \"/posts\"".
	blockPathLine = regexp.MustCompile(
		`^(\s*(?:-\s+)*(?:[A-Za-z0-9_\-."']+:\s+)?)(["']?)(/` + contentPathChars + `)(["']?)((?:\s+#.*)?\s*)$`,
	)
	// A flow-style item on one line whose value is exactly a content path: "[/a, /b]", "{source: /a}".
	flowPathItem = regexp.MustCompile(`([\[,{:]\s*)(["']?)(/` + contentPathChars + `)(["']?)(\s*[,\]}])`)
)

// rewriteContentPaths applies the mapping to the YAML text of one model and reports what changed. rewritten == text and
// no changes if the mapping does not concern this model. An error means "not safe to rewrite automatically".
func rewriteContentPaths(text string, mapping pathMapping) (rewritten string, changes []valueChange, err error) {
	seen := map[valueChange]bool{}
	record := func(from, target string) {
		change := valueChange{From: from, To: target}
		if !seen[change] {
			seen[change] = true
			changes = append(changes, change)
		}
	}

	// Explicit references first (everywhere in the text) ...
	rewritten, _ = model.ReplaceRefs(text, func(contentPath string) (string, bool) {
		mapped, ok := mapping.apply(contentPath)
		if ok {
			record("ref:"+contentPath, "ref:"+mapped)
		}
		return mapped, ok
	})

	// ... then plain path values, line by line (never inside comment lines).
	lines := strings.Split(rewritten, "\n")
	for index, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if parts := blockPathLine.FindStringSubmatch(line); parts != nil && parts[2] == parts[4] {
			if mapped, ok := mapping.applyToValue(parts[3]); ok {
				record(parts[3], mapped)
				lines[index] = parts[1] + parts[2] + mapped + parts[4] + parts[5]
				continue
			}
		}
		if strings.ContainsAny(line, "[{") {
			lines[index] = rewriteFlowItems(line, mapping, record)
		}
	}
	rewritten = strings.Join(lines, "\n")

	// A page that does not mention the old address at all has nothing to rewrite (and is not even parsed).
	if !strings.Contains(text, mapping.from) {
		return text, nil, nil
	}
	// Verify even when the passes above changed nothing: the old address may sit in a place they cannot reach (a path
	// value in a multi-line list, say), and the editor must hear about that instead of getting a silently half-updated
	// page.
	if err := verifyRewrite(text, rewritten, mapping); err != nil {
		return text, nil, err
	}
	if rewritten == text {
		return text, nil, nil
	}
	return rewritten, changes, nil
}

// rewriteLibRefs applies the mapping (paths in the library) to the references into the library in the YAML text of a
// page of a site ("lib:/media/logo.svg"), like rewriteContentPaths does with the references of the site. The paths of
// the site itself ("source: /media") are none of the library's and stay as they are.
func rewriteLibRefs(text string, mapping pathMapping) (rewritten string, changes []valueChange, err error) {
	if !strings.Contains(text, model.LibPrefix+mapping.from) {
		return text, nil, nil
	}
	seen := map[valueChange]bool{}
	rewritten, _ = model.ReplaceLibRefs(text, func(libraryPath string) (string, bool) {
		mapped, ok := mapping.apply(libraryPath)
		change := valueChange{From: model.LibPrefix + libraryPath, To: model.LibPrefix + mapped}
		if ok && !seen[change] {
			seen[change] = true
			changes = append(changes, change)
		}
		return mapped, ok
	})
	var beforeValue, afterValue any
	if err := yaml.Unmarshal([]byte(text), &beforeValue); err != nil {
		return text, nil, fmt.Errorf("cannot parse the page: %w", err)
	}
	if err := yaml.Unmarshal([]byte(rewritten), &afterValue); err != nil {
		return text, nil, fmt.Errorf("the rewritten page would not be valid YAML: %w", err)
	}
	expected := mapStrings(beforeValue, func(value string) string {
		replaced, _ := model.ReplaceLibRefs(value, mapping.apply)
		return replaced
	})
	if !reflect.DeepEqual(expected, afterValue) {
		return text, nil, errors.New(
			"the page contains text that looks like a path in a way that cannot be rewritten safely",
		)
	}
	if rewritten == text {
		return text, nil, nil
	}
	return rewritten, changes, nil
}

// rewriteFlowItems rewrites the path values of flow-style collections written on one line ("[/a, /b]", "{source: /a}").
// Consecutive items share their separator, so the scan resumes at the separator after each item instead of behind it.
func rewriteFlowItems(line string, mapping pathMapping, record func(from, target string)) string {
	var rewritten strings.Builder
	rest := line
	for {
		location := flowPathItem.FindStringSubmatchIndex(rest)
		if location == nil {
			rewritten.WriteString(rest)
			return rewritten.String()
		}
		// Submatch groups: 1 = introducer, 2 = opening quote, 3 = path, 4 = closing quote, 5 = terminator.
		introducer := rest[location[2]:location[3]]
		openQuote := rest[location[4]:location[5]]
		pathValue := rest[location[6]:location[7]]
		closeQuote := rest[location[8]:location[9]]
		terminatorStart := location[10]
		mapped, concerned := mapping.applyToValue(pathValue)
		if openQuote != closeQuote || !concerned {
			rewritten.WriteString(
				rest[:terminatorStart],
			) // unchanged; the terminator is scanned again as the next introducer
			rest = rest[terminatorStart:]
			continue
		}
		record(pathValue, mapped)
		rewritten.WriteString(rest[:location[0]] + introducer + openQuote + mapped + closeQuote)
		rest = rest[terminatorStart:]
	}
}

// verifyRewrite parses both documents and checks that the new one is exactly the old one with the mapping applied to
// its string values: no value changed that should not have, and no value was missed.
func verifyRewrite(before, after string, mapping pathMapping) error {
	var beforeValue, afterValue any
	if err := yaml.Unmarshal([]byte(before), &beforeValue); err != nil {
		return fmt.Errorf("cannot parse the page: %w", err)
	}
	if err := yaml.Unmarshal([]byte(after), &afterValue); err != nil {
		return fmt.Errorf("the rewritten page would not be valid YAML: %w", err)
	}
	expected := mapStrings(beforeValue, func(value string) string {
		if mapped, ok := mapping.applyToValue(value); ok && strings.HasPrefix(value, "/") {
			return mapped
		}
		replaced, _ := model.ReplaceRefs(value, mapping.apply)
		return replaced
	})
	if !reflect.DeepEqual(expected, afterValue) {
		return fmt.Errorf("the page contains text that looks like a path in a way that cannot be rewritten safely")
	}
	return nil
}

// mapStrings returns a copy of a parsed YAML value with every string value replaced by rewrite(string). Map keys stay
// as they are.
func mapStrings(value any, rewrite func(string) string) any {
	switch typed := value.(type) {
	case string:
		return rewrite(typed)
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = mapStrings(item, rewrite)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = mapStrings(item, rewrite)
		}
		return out
	default:
		return value
	}
}
