package admin

import (
	"errors"
	"strings"
	"testing"
)

// listOf reads a YAML list into the ordered representation, the way the endpoint holds it.
func listOf(t *testing.T, text string) []any {
	t.Helper()
	value, err := parseOrdered(text)
	if err != nil {
		t.Fatal(err)
	}
	list, ok := value.([]any)
	if !ok {
		t.Fatalf("not a list: %T", value)
	}
	return list
}

func TestReplaceElementsBlock(t *testing.T) {
	newList := listOf(t, "- {type: text, body: new}\n- {type: article-list, source: /posts, limit: 3}\n")
	for name, tc := range map[string]struct {
		in, want string
	}{
		"replaces the entry and keeps everything around it": {
			in:   "# Header\ntype: page   # Type\ntitle: Start\nfields:\n  body: Hello   # Text\n  elements:\n    - {type: text, body: old}\n  related: [a]   # after it\n# End\n",
			want: "# Header\ntype: page   # Type\ntitle: Start\nfields:\n  body: Hello   # Text\n  elements:\n    - type: text\n      body: new\n    - type: article-list\n      source: /posts\n      limit: 3\n  related: [a]   # after it\n# End\n",
		},
		"four-space indentation is respected": {
			in:   "type: page\ntitle: S\nfields:\n    body: x\n    elements:\n        - {type: text, body: old}\n",
			want: "type: page\ntitle: S\nfields:\n    body: x\n    elements:\n      - type: text\n        body: new\n      - type: article-list\n        source: /posts\n        limit: 3\n",
		},
		"a flow-style list on one line": {
			in:   "type: page\ntitle: S\nfields:\n  elements: [{type: text, body: old}]\n  body: x\n",
			want: "type: page\ntitle: S\nfields:\n  elements:\n    - type: text\n      body: new\n    - type: article-list\n      source: /posts\n      limit: 3\n  body: x\n",
		},
		"fields without elements: added at the end, indented like the others": {
			in:   "type: page\ntitle: S\nfields:\n    body: x\n# End\n",
			want: "type: page\ntitle: S\nfields:\n    body: x\n    elements:\n      - type: text\n        body: new\n      - type: article-list\n        source: /posts\n        limit: 3\n# End\n",
		},
		"no fields at all: the section is created": {
			in:   "type: page\ntitle: S\n",
			want: "type: page\ntitle: S\nfields:\n  elements:\n    - type: text\n      body: new\n    - type: article-list\n      source: /posts\n      limit: 3\n",
		},
		"the entry sits between others and the next top-level key survives": {
			in:   "type: page\nfields:\n  elements:\n    - {type: text, body: a}\n    - {type: text, body: b}\ntitle: S\n",
			want: "type: page\nfields:\n  elements:\n    - type: text\n      body: new\n    - type: article-list\n      source: /posts\n      limit: 3\ntitle: S\n",
		},
	} {
		got, err := replaceListBlock(tc.in, "fields", "elements", newList)
		if err != nil || got != tc.want {
			t.Errorf("%s:\nerr=%v\ngot:\n%s\nwant:\n%s", name, err, got, tc.want)
		}
	}
}

func TestReplaceElementsBlockWithAnEmptyListAndMultilineText(t *testing.T) {
	got, err := replaceListBlock("type: page\nfields:\n  elements:\n    - {type: text, body: x}\n  body: y\n", "fields", "elements", []any{})
	if err != nil || got != "type: page\nfields:\n  elements: []\n  body: y\n" {
		t.Errorf("empty: %v %q", err, got)
	}
	multi := listOf(t, "- type: text\n  body: |\n    ## Title\n\n    Paragraph with: colon\n- type: article-list\n  title: \"2026-10-24\"\n  source: /p\n")
	out, err := replaceListBlock("type: page\nfields:\n  elements: []\n", "fields", "elements", multi)
	if err != nil {
		t.Fatal(err)
	}
	// what was written reads back as exactly what was asked for (the check inside already ensures it; this makes the
	// test say it)
	if !strings.Contains(out, "## Title") || !strings.Contains(out, "Paragraph with: colon") || !strings.Contains(out, `"2026-10-24"`) {
		t.Errorf("multi-line text and a date-like string survive:\n%s", out)
	}
}

// When the file is laid out in a way the block replacement cannot handle with certainty, it says so instead of
// guessing.
func TestReplaceElementsBlockRefusesWhatItCannotDoSafely(t *testing.T) {
	list := listOf(t, "- {type: text, body: new}\n")
	for name, in := range map[string]string{
		"windows line endings":             "type: page\r\nfields:\r\n  elements: []\r\n",
		"two documents":                    "type: page\n---\ntype: other\n",
		"a sequence without indentation":   "type: page\nfields:\n  elements:\n  - {type: text, body: old}\n  body: x\n",
		"fields written as a flow mapping": "type: page\nfields: {body: x}\n",
		"not a mapping":                    "- a\n- b\n",
	} {
		if out, err := replaceListBlock(in, "fields", "elements", list); !errors.Is(err, ErrPatchUnsafe) {
			t.Errorf("%s: want ErrPatchUnsafe, got %v (%q)", name, err, out)
		}
	}
}

// The tags of an article are a list in brackets in most files: changed in the page, they stay in brackets, with the
// comment behind them, as when the form saves them.
func TestReplaceAListOfPlainValuesKeepsItsBrackets(t *testing.T) {
	const page = "type: article\nmeta:\n  author: Ada\n  tags: [Party, Summer]   # at most five\nfields:\n  body: x\n"
	for name, tc := range map[string]struct {
		list []any
		want string
	}{
		"other values":          {[]any{"Party", "Autumn, late"}, `  tags: [Party, "Autumn, late"]   # at most five`},
		"none":                  {[]any{}, "  tags: []   # at most five"},
		"a value of two lines":  {[]any{"a\nb"}, "  tags:   # at most five\n    - |-\n      a\n      b"},
		"no list, an empty one": {nil, "  tags: []   # at most five"},
	} {
		var list any
		if tc.list != nil {
			list = tc.list
		}
		got, err := replaceListBlock(page, "meta", "tags", list)
		want := strings.Replace(page, "  tags: [Party, Summer]   # at most five", tc.want, 1)
		if err != nil || got != want {
			t.Errorf("%s:\nerr=%v\ngot:\n%s\nwant:\n%s", name, err, got, want)
		}
	}
}
