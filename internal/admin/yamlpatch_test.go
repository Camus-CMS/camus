package admin

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/goccy/go-yaml"
)

const commented = `# Header comment of the file
type: article   # Type of the model
title: Hello    # Title comment
meta:
  date: "2026-10-01"
  tags: [a, b]   # Keywords
  author: 'Ada'  # Author
fields:
  teaser: Short
  # Comment before the text
  body: |
    First line

    Second line
  # Comment after the text
  list:
    - label: One    # first entry
      url: ref:/a
    - label: Two
      url: ref:/b
  later:
    Value on the next line
other: x
# Closing comment
`

func mustPatch(t *testing.T, text, path, value string) string {
	t.Helper()
	segs, err := splitPath(path)
	if err != nil {
		t.Fatal(err)
	}
	out, err := patchYAML(text, segs, value)
	if err != nil {
		t.Fatalf("patch %s = %q: %v", path, value, err)
	}
	return out
}

func lineSet(s string) []string { return strings.Split(s, "\n") }

func TestPatchKeepsEverythingElseByteForByte(t *testing.T) {
	cases := []struct {
		name, path, value string
		wantLine          string // expected line (or several, with
		// ) in the result
	}{
		{"scalar with trailing comment", "title", "New title", "title: New title    # Title comment"},
		{"value needing quotes", "title", "With: colon", `title: "With: colon"    # Title comment`},
		{"quoted scalar with comment", "meta.author", "Bob", `author: Bob  # Author`},
		{"block scalar to block scalar", "fields.body", "New one\n\nNew two\n\n## Heading", "body: |-\n    New one\n\n    New two\n\n    ## Heading"},
		{"block scalar to single line", "fields.body", "Just one line", "  body: Just one line"},
		{"single line to block", "fields.teaser", "a\nb", "  teaser: |-\n    a\n    b"},
		{"list item key with comment", "fields.list.0.label", "One new", "    - label: One new    # first entry"},
		{"second list item", "fields.list.1.label", "Second", "    - label: Second"},
		{"value on the next line", "fields.later", "Now on one line", "  later: Now on one line"},
		{"top level key", "other", "value", "other: value"},
	}
	for _, tc := range cases {
		out := mustPatch(t, commented, tc.path, tc.value)
		if !strings.Contains(out, tc.wantLine) {
			t.Errorf("%s: missing %q in\n%s", tc.name, tc.wantLine, out)
		}
		for _, keep := range []string{"# Header comment of the file", "# Type of the model", "# Keywords", "# Comment before the text", "# Comment after the text", "# Closing comment", "tags: [a, b]"} {
			if !strings.Contains(out, keep) {
				t.Errorf("%s: %q was lost", tc.name, keep)
			}
		}
		// Outside the range every line stays the same: a common beginning and end cover everything except the value.
		before, after := lineSet(commented), lineSet(out)
		common := 0
		for common < len(before) && common < len(after) && before[common] == after[common] {
			common++
		}
		s := 0
		for s < len(before)-common && s < len(after)-common && before[len(before)-1-s] == after[len(after)-1-s] {
			s++
		}
		if changed := len(before) - common - s; changed > 6 {
			t.Errorf("%s: %d original lines changed; the edit must stay local", tc.name, changed)
		}
	}
	// An unchanged line stays exactly the same (the indentation of the comment too).
	out := mustPatch(t, commented, "fields.teaser", "new")
	if !strings.Contains(out, "  # Comment before the text\n  body: |\n    First line\n\n    Second line\n") {
		t.Errorf("the neighboring block scalar must be untouched:\n%s", out)
	}
}

// The page does not show the line break a block in the YAML ends with, so a text changed there comes without it: the
// text in the file keeps it, and with it the line of its key.
func TestAChangedTextKeepsTheLineBreakAtItsEnd(t *testing.T) {
	change := func(text, path, value string) string {
		t.Helper()
		segs, err := splitPath(path)
		if err != nil {
			t.Fatal(err)
		}
		out, _, err := patchChange{Path: path, Value: value}.apply(text, segs)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return out
	}
	want := strings.Replace(commented, "First line\n", "First line, changed\n", 1)
	if out := change(commented, "fields.body", "First line, changed\n\nSecond line"); out != want {
		t.Errorf("only the line that changed is another one:\n%s", out)
	}
	if out := change(commented, "fields.body", "First line, changed\n\nSecond line\n"); out != want {
		t.Errorf("a text that comes with its line break gets no second one:\n%s", out)
	}
	if out := change(commented, "fields.body", "One line"); !strings.Contains(out, "  body: |\n    One line\n  # Comment") {
		t.Errorf("a single line stays a block:\n%s", out)
	}
	if out := change(commented, "fields.body", ""); !strings.Contains(out, "  body: \"\"\n") {
		t.Errorf("an emptied text is empty:\n%s", out)
	}
	if out := change(commented, "fields.teaser", "Longer"); !strings.Contains(out, "  teaser: Longer\n") {
		t.Errorf("a text without a line break at its end gets none:\n%s", out)
	}
	if out := change(commented, "fields.subtitle", "New"); !strings.Contains(out, "  subtitle: New\n") {
		t.Errorf("nor does a new one:\n%s", out)
	}
	element := "fields:\n  elements:\n    - type: text\n      body: |\n        Old\n"
	if out := change(element, "fields.elements.0.body", "New"); out != strings.Replace(element, "Old", "New", 1) {
		t.Errorf("the text of an element:\n%s", out)
	}
	// where the file has to be written anew, the text keeps it all the same
	out := change("fields: {body: \"Old\\n\"}\n", "fields.body", "New")
	if data, err := parseOrdered(out); err != nil || valueAt(data, []string{"fields", "body"}) != "New\n" {
		t.Errorf("rewritten: %v\n%s", err, out)
	}
}

func TestPatchInsertsMissingKeys(t *testing.T) {
	out := mustPatch(t, commented, "fields.subtitle", "Newly added")
	if !strings.Contains(out, "  later:\n    Value on the next line\n  subtitle: Newly added\nother: x") {
		t.Errorf("a missing key goes after the last entry of its mapping, with the same indentation:\n%s", out)
	}
	out = mustPatch(t, commented, "meta.subheading", "x")
	if !strings.Contains(out, "  author: 'Ada'  # Author\n  subheading: x\nfields:") {
		t.Errorf("insert into meta:\n%s", out)
	}
	out = mustPatch(t, commented, "new", "top")
	if !strings.Contains(out, "other: x\nnew: top\n# Closing comment") {
		t.Errorf("top level key:\n%s", out)
	}
	// missing section: it is created together with the sub-key
	doc := "type: page\ntitle: A\n"
	out = mustPatch(t, doc, "fields.body", "Text\n\ntwo")
	if out != "type: page\ntitle: A\nfields:\n  body: |-\n    Text\n\n    two\n" {
		t.Errorf("missing section:\n%q", out)
	}
	out = mustPatch(t, "type: page\ntitle: A", "fields.x.y", "v") // without a line break at the end
	if out != "type: page\ntitle: A\nfields:\n  x:\n    y: v" {
		t.Errorf("missing chain without trailing newline:\n%q", out)
	}
}

func TestPatchRefusesWhatItCannotDoSafely(t *testing.T) {
	for name, tc := range map[string]struct{ text, path string }{
		"container":       {commented, "fields"},
		"list":            {commented, "fields.list"},
		"flow mapping":    {"a:\n  b: {c: 1}\n", "a.b.c"},
		"flow sequence":   {commented, "meta.tags.0"},
		"list item value": {"items:\n  - one\n  - two\n", "items.0"},
		"bad index":       {commented, "fields.list.9.label"},
		"crlf":            {"a: 1\r\nb: 2\r\n", "a"},
		"list creation":   {commented, "fields.list.5.label"},
		"empty":           {"", "a"},
		"multi document":  {"a: 1\n---\na: 2\n", "a"},
	} {
		segs, _ := splitPath(tc.path)
		if _, err := patchYAML(tc.text, segs, "x"); !errors.Is(err, ErrPatchUnsafe) {
			t.Errorf("%s: want ErrPatchUnsafe, got %v", name, err)
		}
	}
	for _, bad := range []string{"", "a..b", "a b", "a/b", strings.Repeat("a.", 150)} {
		if _, err := splitPath(bad); err == nil {
			t.Errorf("path %q must be rejected", bad)
		}
	}
}

// The fallback rewrite preserves order and content; only comments are lost.
func TestRewriteFallbackKeepsDataButLosesComments(t *testing.T) {
	out, err := rewriteYAML(commented, []string{"title"}, "New")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "#") {
		t.Errorf("a rewrite drops comments (that is why it is only the fallback):\n%s", out)
	}
	if strings.Index(out, "type:") > strings.Index(out, "title: New") || !strings.Contains(out, "Second line") {
		t.Errorf("order and content stay:\n%s", out)
	}
	for _, segs := range [][]string{{"fields", "list", "9", "label"}, {"fields", "notthere", "3", "x"}, {"3"}} {
		if _, err := rewriteYAML(commented, segs, "x"); err == nil {
			t.Errorf("%v: a list index must never be created (or turned into a key)", segs)
		}
	}
}

var nastyValues = []string{
	"", "x", "  leading spaces", "trailing  ", "colon: in the text", "# hash", "- dash", "'single'", `"double"`, "a #b",
	"true", "null", "123", "2026-10-01", "~", "{a: b}", "[x]", "multi\nline", "multi\nline\n", "with\n\nblank line", "\nstarts with a line break",
	"ends\n\n\n", " indented\nsecond", "tab\tin the middle", "Ümläute äöü € 日本語", "emoji 😀", `backslash \ n`, "key: value\nmore: one",
	"---", "...", "|", ">", "%", "@at", "`tick", "<b>html</b> & co", "\u2028", "\x00", "line1\r\nline2", "ref:/posts/x", "## Heading\n\n> Quote\n\n- a\n- b",
	"\\## escaped", "a\n# in the text\nb", strings.Repeat("long ", 200), "Line\n   \nwith a line of spaces",
}

// stringPaths returns all paths to string values that sit under a key (not directly in lists).
func stringPaths(v any, prefix []string, out *[][]string) {
	switch typed := v.(type) {
	case yaml.MapSlice:
		for _, it := range typed {
			p := append(append([]string{}, prefix...), fmt.Sprint(it.Key))
			if _, ok := it.Value.(string); ok {
				*out = append(*out, p)
			} else {
				stringPaths(it.Value, p, out)
			}
		}
	case []any:
		for i, it := range typed {
			stringPaths(it, append(append([]string{}, prefix...), fmt.Sprint(i)), out)
		}
	}
}

// corpusSpread: TestPatchCorpus patches a string of the demo content with every corpusSpread-th of the nasty values.
const corpusSpread = 8

func TestPatchCorpus(t *testing.T) {
	docs := map[string]string{"synthetic": commented}
	_ = filepath.WalkDir("../../content", func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".yaml") {
			b, _ := os.ReadFile(p)
			docs[p] = string(b)
		}
		return nil
	})
	if len(docs) < 15 {
		t.Fatalf("expected the demo models, found %d", len(docs))
	}
	// The documents are checked side by side, as many at a time as there are processors: every one costs the same work
	// again for each of its strings, and the demo content grows. A string of the demo content takes every corpusSpread-th
	// value, by turns, so that every value meets every kind of string many times over: all of them at all of its strings
	// came to 350,000 patches, which with the race detector outlast the half hour of the CI on its two processors. The
	// synthetic document, made for the hard cases, takes every value at every string.
	var checked, refused atomic.Int64
	var group sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	for name, text := range docs {
		slots <- struct{}{}
		group.Go(func() {
			defer func() { <-slots }()
			parsed, err := parseOrdered(text)
			if err != nil {
				t.Errorf("%s: %v", name, err) // not Fatalf: this is not the goroutine of the test
				return
			}
			var paths [][]string
			stringPaths(parsed, nil, &paths)
			for pathIndex, segs := range paths {
				if strings.Contains(strings.Join(segs, "."), ".tags.") { // Scalars directly in lists are not supported
					continue
				}
				// Skip values under a key inside a list of scalars (e.g. tags.0)
				if _, err := patchYAML(text, segs, "probe"); errors.Is(err, ErrPatchUnsafe) && isListScalar(parsed, segs) {
					continue
				}
				// the lines of the text the patch replaces: one that begins with "#" is content, not a comment
				replaced := map[string]bool{}
				if old, ok := valueAt(parsed, segs).(string); ok {
					for _, line := range strings.Split(old, "\n") {
						replaced[strings.TrimSpace(line)] = true
					}
				}
				for valueIndex, val := range nastyValues {
					if name != "synthetic" && (pathIndex+valueIndex)%corpusSpread != 0 {
						continue
					}
					out, err := patchYAML(text, segs, val)
					if errors.Is(err, ErrPatchUnsafe) && strings.Contains(err.Error(), "not a block mapping") {
						refused.Add(1) // Flow mapping ({a: 1}): deliberately refused, the caller rewrites instead
						continue
					}
					if err != nil {
						t.Errorf("%s %v = %q: %v", name, segs, val, err)
						continue
					}
					checked.Add(1)
					// independent check of the result
					got, perr := parseOrdered(out)
					want, _ := setPath(parsed, segs, val)
					if perr != nil || !reflect.DeepEqual(got, want) {
						t.Errorf("%s %v = %q: result is not the expected data:\n%s", name, segs, val, out)
					}
					// Comments and lines outside stay: the changed original lines contain no pure comment lines.
					before, after := lineSet(text), lineSet(out)
					common := 0
					for common < len(before) && common < len(after) && before[common] == after[common] {
						common++
					}
					s := 0
					for s < len(before)-common && s < len(after)-common && before[len(before)-1-s] == after[len(after)-1-s] {
						s++
					}
					for _, l := range before[common : len(before)-s] {
						if tl := strings.TrimSpace(l); strings.HasPrefix(tl, "#") && !replaced[tl] && name != "synthetic" {
							t.Errorf("%s %v = %q: the comment line %q was swallowed", name, segs, val, l)
						}
					}
				}
			}
		})
	}
	group.Wait()
	if checked.Load() < 2000 {
		t.Errorf("only %d combinations checked", checked.Load())
	}
	if refused.Load() > checked.Load()/8 {
		t.Errorf("too many refusals (%d of %d): flow style should be the exception", refused.Load(), checked.Load()+refused.Load())
	}
	t.Logf("%d combinations of file, path and value checked, %d refused for their flow style", checked.Load(), refused.Load())
}

func isListScalar(v any, segs []string) bool {
	_, isList := valueAt(v, segs[:len(segs)-1]).([]any)
	return isList
}

// An emptied optional field is left out: only the lines of its entry go, everything else stays byte for byte.
func TestRemoveTakesOnlyTheLinesOfTheEntry(t *testing.T) {
	remove := func(text, path string) string {
		t.Helper()
		segs, _ := splitPath(path)
		out, err := removeYAML(text, segs)
		if err != nil {
			t.Fatalf("remove %s: %v", path, err)
		}
		return out
	}
	if out := remove(commented, "fields.teaser"); out != strings.Replace(commented, "  teaser: Short\n", "", 1) {
		t.Errorf("a single line:\n%s", out)
	}
	if out := remove(commented, "meta.author"); out != strings.Replace(commented, "  author: 'Ada'  # Author\n", "", 1) {
		t.Errorf("with its comment:\n%s", out)
	}
	if out := remove(commented, "fields.body"); out != strings.Replace(commented, "  body: |\n    First line\n\n    Second line\n", "", 1) {
		t.Errorf("a block scalar goes with all its lines, the comments around it stay:\n%s", out)
	}
	if out := remove(commented, "fields.later"); out != strings.Replace(commented, "  later:\n    Value on the next line\n", "", 1) {
		t.Errorf("a value on the next line:\n%s", out)
	}
	if out := remove(commented, "fields.list.1.url"); out != strings.Replace(commented, "      url: ref:/b\n", "", 1) {
		t.Errorf("inside a list item:\n%s", out)
	}
	for _, path := range []string{"fields.notthere", "meta.notthere.deeper", "notthere"} {
		if out := remove(commented, path); out != commented {
			t.Errorf("%s: what is not there leaves the text as it is:\n%s", path, out)
		}
	}
	for name, tc := range map[string]struct{ text, path string }{
		"first key of a list item": {commented, "fields.list.0.label"},
		"inside a flow mapping":    {"a:\n  b: {c: 1, d: 2}\n", "a.b.c"},
		"a container":              {commented, "fields.list"},
		"crlf":                     {"a: 1\r\nb: 2\r\n", "a"},
	} {
		segs, _ := splitPath(tc.path)
		if _, err := removeYAML(tc.text, segs); !errors.Is(err, ErrPatchUnsafe) {
			t.Errorf("%s: want ErrPatchUnsafe, got %v", name, err)
		}
	}
	// the fallback removes it from the data (comments are lost); without the entry it changes nothing
	out, err := rewriteRemoval("a:\n  b: {c: 1, d: 2}  # comment\n", []string{"a", "b", "c"})
	if err != nil || out != "a:\n  b:\n    d: 2\n" {
		t.Errorf("rewrite: %v\n%q", err, out)
	}
	if out, err := rewriteRemoval(commented, []string{"fields", "list", "9", "url"}); err != nil || out != commented {
		t.Errorf("rewrite without the entry: %v\n%s", err, out)
	}
}
