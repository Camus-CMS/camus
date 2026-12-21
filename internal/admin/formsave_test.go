package admin

import (
	"errors"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// formData turns YAML into the data the form sends: through JSON, as the browser has it.
func formData(t *testing.T, text string) yaml.MapSlice {
	t.Helper()
	value, err := parseOrdered(text)
	if err != nil {
		t.Fatal(err)
	}
	js, err := encodeJSON(value)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeJSON(js)
	if err != nil {
		t.Fatal(err)
	}
	return decoded.(yaml.MapSlice)
}

const formPage = `# Conditions, kept by hand
type: article
title: "Savings"   # Title
meta:
  date: "2026-10-02"
  tags: [Saving, Interest]
  count: 3   # Number
  show: true
fields:
  teaser: In short
  body: |
    First paragraph.

    ## Second part
  elements:
    - type: text
      title: One
      body: Text one
    - {type: image, image: "ref:/media/a.png"}
# End
`

// Saving from the form writes only what changed: every other line stays as it was, comments, quotes, lists in brackets
// and blocks of text included.
func TestTheFormKeepsTheFormattingOfWhatItDidNotChange(t *testing.T) {
	for name, tc := range map[string]struct{ from, to string }{
		"the title": {
			`title: "Savings"   # Title`,
			`title: Savings plus   # Title`,
		},
		"a block of text stays a block": {
			"  body: |\n    First paragraph.\n\n    ## Second part\n",
			"  body: |\n    First paragraph, changed.\n\n    ## Second part\n",
		},
		"a list in brackets stays in brackets": {
			`  tags: [Saving, Interest]`,
			`  tags: [Saving, Interest, "New: Bonus"]`,
		},
		"a number and true or false keep their comments": {
			"  count: 3   # Number\n  show: true\n",
			"  count: 4   # Number\n  show: false\n",
		},
		"a field inside a content element": {
			"      title: One\n",
			"      title: One new\n",
		},
		"a field that came goes after the last one of its section": {
			"      body: Text one\n    - {type: image, image: \"ref:/media/a.png\"}\n",
			"      body: Text one\n    - {type: image, image: \"ref:/media/a.png\"}\n  image_alt: A picture\n",
		},
		"a field that went": {
			"  teaser: In short\n",
			"",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(formPage, tc.from) {
				t.Fatalf("the case does not fit the page: %q", tc.from)
			}
			want := strings.Replace(formPage, tc.from, tc.to, 1)
			got, err := keepFormatting(formPage, formData(t, want))
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// What cannot be changed in its place is changed with the entry around it; only that entry is written anew.
func TestTheFormWritesAnEntryAnewOnlyWhereItHasTo(t *testing.T) {
	// an element written in braces cannot be changed field by field: the list of elements is written anew
	to := strings.Replace(formPage, `image: "ref:/media/a.png"`, `image: "ref:/media/b.png"`, 1)
	got, err := keepFormatting(formPage, formData(t, to))
	if err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{"# Conditions, kept by hand\n", `title: "Savings"   # Title`, "tags: [Saving, Interest]", "  body: |\n", "# End\n"} {
		if !strings.Contains(got, kept) {
			t.Errorf("%q is gone:\n%s", kept, got)
		}
	}
	if !strings.Contains(got, "      image: ref:/media/b.png\n") || strings.Contains(got, "a.png") {
		t.Errorf("the elements:\n%s", got)
	}
	if parsed, _ := parseOrdered(got); !sameData(parsed, formData(t, to)) {
		t.Errorf("the result does not hold the data:\n%s", got)
	}

	// a section that came is added at the end of the page
	withMeta := "type: page\ntitle: New\n"
	got, err = keepFormatting(withMeta, formData(t, withMeta+"meta:\n  tags: [a]\n"))
	if err != nil || got != "type: page\ntitle: New\nmeta:\n  tags:\n    - a\n" {
		t.Errorf("a new section: %v\n%s", err, got)
	}

	// unchanged data leaves the text as it is
	if got, err := keepFormatting(formPage, formData(t, formPage)); err != nil || got != formPage {
		t.Errorf("unchanged: %v\n%s", err, got)
	}
}

// A page in a form the patch cannot handle is left to the caller, which writes the data as a whole.
func TestTheFormGivesUpWhereItCannotBeSure(t *testing.T) {
	for name, text := range map[string]string{
		"a page in braces":      "{type: page, title: Old}\n",
		"two documents":         "type: page\ntitle: Old\n---\ntype: page\n",
		"a page that is broken": "type: page\ntitle: [Old\n",
	} {
		_, err := keepFormatting(text, formData(t, "type: page\ntitle: New\n"))
		if !errors.Is(err, ErrPatchUnsafe) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
