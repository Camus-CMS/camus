package task

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A comment on a page is a task with an anchor: the field of the page it is on and, in the text of that field, the
// passage it is on. The passage is kept as its words with some of what stands before and after it, not as a place
// counted in characters: a place would be wrong after the first change above it, and the YAML of the page, which an
// editor or an agent may change too, knows no places in the form. So the passage is found again by its words wherever
// they are now (see Locate), also in another field when content elements were moved, and the comment knows when its
// passage is gone. A comment on a field of an entry of a list of entries keeps the id of the entry too, and follows it
// when the entries move (see FollowEntry).
//
// Who is named with an @ in the text of a task or in a comment (see Mentions) hears of it by e-mail; the API sends it.

// Limits of what an anchor holds.
const (
	MaxQuote   = 1000 // characters of the passage
	MaxContext = 200  // characters of what stands before it, and of what stands after it
	maxField   = 500  // characters of the path of the field
	titleWords = 80   // characters of the title a comment takes from its text
)

// Anchor is the place in a page that a task is about.
type Anchor struct {
	// Field is the path of the field in the page as the form and the preview name it: "title", "fields.body",
	// "meta.summary", the field of a content element or of an entry of a list "fields.elements.2.text",
	// "fields.team.1.role".
	Field string `json:"field"`
	// Entry is the id of the entry of a list of entries that the field lies in (the innermost), which the API takes
	// from the page: the comment follows the entry when the entries move, and its place is lost with it. "" for a
	// field of no entry.
	Entry string `json:"entry,omitempty"`
	// Label is how the form named the field when the comment was written ("Text", "Text block › Text"), so that the
	// list of tasks can say where the comment is without the form.
	Label string `json:"label,omitempty"`
	// Quote is the passage, as the editor shows it (without the marks of the text); "" for the whole field.
	Quote string `json:"quote,omitempty"`
	// Before and After are some of what stands before and after the passage, which tell it from the same words
	// elsewhere.
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

var (
	fieldPathPattern = regexp.MustCompile(`^(title|(fields|meta)(\.[A-Za-z0-9_-]+)+)$`)
	entryIDPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// validate checks an anchor: a path of a field, and a passage with words in it, or none.
func (a Anchor) validate() error {
	switch {
	case len(a.Field) > maxField || !fieldPathPattern.MatchString(a.Field):
		return fmt.Errorf("%w: %q names no field of a page, such as fields.body", ErrInvalid, a.Field)
	case a.Entry != "" && (!entryIDPattern.MatchString(a.Entry) || !slices.ContainsFunc(segmentsOf(a.Field), isIndex)):
		return fmt.Errorf("%w: %q names no entry of a list that the field lies in", ErrInvalid, a.Entry)
	case utf8.RuneCountInString(a.Label) > MaxTitle:
		return fmt.Errorf("%w: the label of the field is longer than %d characters", ErrInvalid, MaxTitle)
	case utf8.RuneCountInString(a.Quote) > MaxQuote:
		return fmt.Errorf("%w: the passage is longer than %d characters", ErrInvalid, MaxQuote)
	case utf8.RuneCountInString(a.Before) > MaxContext || utf8.RuneCountInString(a.After) > MaxContext:
		return fmt.Errorf("%w: what stands around the passage is longer than %d characters", ErrInvalid, MaxContext)
	case a.Quote != "" && squeeze(a.Quote) == "":
		return fmt.Errorf("%w: the passage is empty", ErrInvalid)
	case a.Quote == "" && (a.Before != "" || a.After != ""):
		return fmt.Errorf("%w: what stands around a passage needs the passage", ErrInvalid)
	}
	return nil
}

// FieldText is the text of a field of a page, as Locate searches it: its path (see Anchor.Field) and the ways its
// value reads (as it is stored, and as the editor shows it, without the marks of running text).
type FieldText struct {
	Path  string
	Texts []string
}

// Locate finds the passage of the anchor in the fields of a page (fields, in the order of the page): the path of the
// field it is in now, and whether it is there at all. Where its words stand more than once, the place with the most of
// what stood around it wins, and of equals the field it was in. Spaces and line breaks do not count: the editor shows
// a paragraph where the text has a line break, and a change may add or take away a space. An anchor without a passage
// is on its field, wherever that is.
func (a Anchor) Locate(fields []FieldText) (string, bool) {
	quote := squeeze(a.Quote)
	if quote == "" {
		return a.Field, true
	}
	before, after := squeeze(a.Before), squeeze(a.After)
	best, bestScore := "", -1
	for _, field := range fields {
		for _, text := range field.Texts {
			text = squeeze(text)
			for from := 0; ; {
				at := strings.Index(text[from:], quote)
				if at < 0 {
					break
				}
				at += from
				// twice what stood around it, and one more in the field it was in: a tie keeps it there
				score := 2 * (commonSuffix(before, text[:at]) + commonPrefix(after, text[at+len(quote):]))
				if field.Path == a.Field {
					score++
				}
				if score > bestScore {
					best, bestScore = field.Path, score
				}
				from = at + 1
			}
		}
	}
	if bestScore < 0 {
		return a.Field, false
	}
	return best, true
}

// EntryKey is how an index of the entries of a page names one (see FollowEntry): the path of its list, with the places
// in lists on the way to it counted as * ("fields.team", "fields.elements.*.links"), # and its id. The places on the
// way do not count: the entry is found again when what holds it moved as well.
func EntryKey(listPath, id string) string {
	segments := segmentsOf(listPath)
	for i, segment := range segments {
		if isIndex(segment) {
			segments[i] = "*"
		}
	}
	return strings.Join(segments, ".") + "#" + id
}

// FollowEntry is the path of the field of the anchor where its entry lies now (entries: the path of every entry of the
// page by EntryKey), and true; for an anchor in no entry, its field. Where the entry is gone it is false, with the path
// of the list the entry was in.
func (a Anchor) FollowEntry(entries map[string]string) (string, bool) {
	if a.Entry == "" {
		return a.Field, true
	}
	segments := segmentsOf(a.Field)
	list := -1 // the place of the deepest index: of the entry, where the entry is gone
	for k := len(segments) - 1; k > 0; k-- {
		if !isIndex(segments[k]) {
			continue
		}
		if list < 0 {
			list = k
		}
		if at, ok := entries[EntryKey(strings.Join(segments[:k], "."), a.Entry)]; ok {
			return strings.Join(append([]string{at}, segments[k+1:]...), "."), true
		}
	}
	if list < 0 {
		return a.Field, false
	}
	return strings.Join(segments[:list], "."), false
}

func segmentsOf(fieldPath string) []string { return strings.Split(fieldPath, ".") }

// isIndex says whether a segment of a path is a place in a list.
func isIndex(segment string) bool {
	_, err := strconv.Atoi(segment)
	return err == nil
}

// squeeze is text without its spaces, tabs and line breaks.
func squeeze(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text)
}

// commonPrefix is how many bytes x and y have in common at their beginnings, commonSuffix at their ends.
func commonPrefix(x, y string) int {
	n := 0
	for n < len(x) && n < len(y) && x[n] == y[n] {
		n++
	}
	return n
}

func commonSuffix(x, y string) int {
	n := 0
	for n < len(x) && n < len(y) && x[len(x)-1-n] == y[len(y)-1-n] {
		n++
	}
	return n
}

// TitleOf is the title a comment takes from its text, which says what the comment is about where it is listed among
// the tasks: its first line, cut at a space after at most 80 characters.
func TitleOf(text string) string {
	line := strings.TrimSpace(text)
	if first, _, ok := strings.Cut(line, "\n"); ok {
		line = strings.TrimSpace(first)
	}
	line = strings.Join(strings.Fields(line), " ")
	if utf8.RuneCountInString(line) <= titleWords {
		return line
	}
	runes := []rune(line)[:titleWords]
	cut := string(runes)
	if space := strings.LastIndex(cut, " "); space > len(cut)/2 {
		cut = cut[:space]
	}
	return strings.TrimRight(cut, " ,;:.-") + "…"
}

// mentionPattern finds a name after an @ that begins a word: "@anna", "@anna.berg", "@anna@example.org", but not the
// part of an e-mail address after its @.
var mentionPattern = regexp.MustCompile(`(?:^|[^\p{L}\p{N}_@.+-])@([\p{L}\p{N}_][\p{L}\p{N}_.@+-]*)`)

// Mentions returns the names that text mentions with an @ ("thanks, @anna!"), each once, in their order. What ends a
// sentence after a name is no part of it.
func Mentions(text string) []string {
	var names []string
	for _, match := range mentionPattern.FindAllStringSubmatch(text, -1) {
		name := strings.TrimRight(match[1], ".@+-")
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}
