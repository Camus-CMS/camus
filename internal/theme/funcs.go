package theme

import (
	"fmt"
	"html/template"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Template functions for all themes. They are deliberately small and free of
// side effects; outputs stay plain text and are escaped by html/template.
var funcs = template.FuncMap{
	"join":        strings.Join,
	"lower":       strings.ToLower,
	"upper":       strings.ToUpper,
	"hasprefix":   strings.HasPrefix,
	"default":     defaultValue,
	"dict":        dict,
	"toint":       toInt,
	"truncate":    Truncate,
	"readingtime": readingTime,
	"blocks":      blocks,
	"anchored":    anchored,
	"inline":      inline,
	"list":        listHTML,
	"attrs":       attrs,
	"plain":       PlainText,
	"table":       table,
	"lines":       lines,
	"videoEmbed":  videoEmbed,
	"mapEmbed":    mapEmbed,
	"aspect":      aspect,
	"faq":         faq,
	"faqLD":       faqLD,
}

// default DEF VALUE: VALUE, unless it is empty (nil, "", false), then DEF.
func defaultValue(def, value any) any {
	if value == nil || value == "" || value == false {
		return def
	}
	return value
}

// dict "a" 1 "b" 2: a map for {{ template "x" dict … }} and for calls with several values.
func dict(pairs ...any) (map[string]any, error) {
	if len(pairs)%2 != 0 {
		return nil, fmt.Errorf("dict: odd number of arguments")
	}
	dict := make(map[string]any, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		k, ok := pairs[i].(string)
		if !ok {
			return nil, fmt.Errorf("dict: key %v is not a string", pairs[i])
		}
		dict[k] = pairs[i+1] //nolint:gosec // G602: the pairs are even, as checked above
	}
	return dict, nil
}

// toint converts YAML/JSON numbers (uint64, float64, …) to int so that they can be passed as an
// argument to methods such as Env.Children.
func toInt(value any) int {
	switch value := value.(type) {
	case int:
		return value
	case int64:
		return int(value)
	case uint64:
		return int(min(value, math.MaxInt))
	case float64:
		return int(value)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(value))
		return n
	}
	return 0
}

// Truncate N TEXT (the template function truncate) shortens to at most N characters at a word boundary and appends "…".
func Truncate(length int, value any) string {
	s, _ := value.(string)
	s = collapseSpaces(s)
	if length <= 0 || utf8.RuneCountInString(s) <= length {
		return s
	}
	all := []rune(s)
	cut := string(all[:length])
	if all[length] != ' ' { // in the middle of a word: back to the last word boundary (unless that is too far)
		if i := strings.LastIndex(cut, " "); i > len(cut)/2 {
			cut = cut[:i]
		}
	}
	return strings.TrimRight(cut, " ,.;:–-") + "…"
}

// readingtime TEXT: estimated reading time in minutes (200 words/minute, at least 1).
func readingTime(value any) int {
	s, _ := value.(string)
	if m := (len(strings.Fields(s)) + 199) / 200; m > 1 {
		return m
	}
	return 1
}

// Block is a section of running text (see blocks).
type Block struct {
	Kind  string     // p | h2 | h3 | quote | ul | ol | table
	Text  string     // for p, h2, h3, quote; a line break in it is "\\" before a newline (see inline)
	Items []ListItem // for ul and ol
	Start int        // for ol: the number of its first item
	// for table: its rows, each with the text of its cells, all as many (see tables.go); the first row is the head of
	// the table where Head says so, the first column the head of each row where Side says so; Align says how each
	// column is aligned: "left", "center", "right", or "" as the theme has it; Caption is its caption, a line of text
	// with its marks (see inline), "" for none
	Rows    [][]string
	Head    bool
	Side    bool
	Align   []string
	Caption string
	// the anchor of a p, h2, h3 or quote ("{#name}" at its end), for links to "#name": the id of its element
	ID string
	// the style of a p, h2, h3 or quote ("{.name}" at its end, see Styles): the class style-<name> of its element
	Style string
	// the ID is none of the text, but made from it by anchored: the element says so (data-camus-auto-id), so that the
	// editor does not take it for an anchor and write it into the text
	Auto bool
}

// ListItem is an item of a list (see blocks): its text, and the list inside it, if there is one.
type ListItem struct {
	Text string
	List *Block
}

var (
	blankLine = regexp.MustCompile(`\n[ \t]*\n`)
	// A paragraph that itself is supposed to start with "## ", "### ", "> ", "- ", "1. " or "|" is protected with a
	// backslash: "\## not a heading". Whoever outputs the text removes exactly one backslash.
	escapedMarker = regexp.MustCompile(`^\\+(#{2,3} |> |- |[0-9]{1,9}\. |\|)`)
	// attributes in braces at the end of a block, after its text: "{#name}", "{.style}", "{#name .style}" (a backslash
	// in front of the brace makes it text)
	attrsAtEnd = regexp.MustCompile(`^(?s)(.*[^\s\\])(\s*)\{([^{}]*)\}$`)
	// the name of an anchor or of a style
	attrName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	// a line of a list: its indentation, its marker ("-" or a number with a full stop) and its text
	listLine = regexp.MustCompile(`^([ \t]*)(-|([0-9]{1,9})\.) (.*)$`)
)

// blocks TEXT structures plain text into paragraphs, without a Markdown dependency: a blank line separates paragraphs;
// "## "/"### " = heading; "> " = quote; "- " = list, "1. " = numbered list, a line indented further than the one before
// an item of a list inside that one; "|" at the start of every line = table (see tables.go). A "\\" at the end of a
// line of a paragraph or a quote is a line break; any other newline in them a space. With a leading "\\" a paragraph
// can be written that starts with one of these markers.
// "{#name}" at the end of a paragraph, a heading or a quote is its anchor (Block.ID), "{.name}" its style
// (Block.Style), both "{#name .name}" (see cutAttrs). The text of a block stays as written, with its inline marks:
// templates output it with inline, a list with list, the attributes of its element with attrs.
func blocks(value any) []Block {
	if given, ok := value.([]Block); ok { // blocks read before, such as the answer of a question (see faq)
		return given
	}
	s, _ := value.(string)
	var out []Block
	for _, para := range blankLine.Split(strings.ReplaceAll(s, "\r\n", "\n"), -1) {
		para = strings.TrimSpace(para)
		lines := strings.Split(para, "\n")
		switch {
		case para == "":
		case escapedMarker.MatchString(para):
			out = append(out, Block{Kind: "p", Text: joinLines(strings.Split(para[1:], "\n"))})
		case strings.HasPrefix(para, "### "):
			out = append(out, Block{Kind: "h3", Text: strings.TrimSpace(para[4:])})
		case strings.HasPrefix(para, "## "):
			out = append(out, Block{Kind: "h2", Text: strings.TrimSpace(para[3:])})
		case allPrefixed(lines, "> "):
			out = append(out, Block{Kind: "quote", Text: joinTrimmed(lines, "> ")})
		case isTable(lines):
			out = append(out, tableBlock(lines))
		case isList(lines):
			out = append(out, *list(lines))
		default:
			out = append(out, Block{Kind: "p", Text: joinLines(lines)})
		}
		if n := len(out); n > 0 && out[n-1].Items == nil && out[n-1].Kind != "table" {
			cutAttrs(&out[n-1])
		}
	}
	return out
}

// cutAttrs takes the attributes off the end of the text of a block: "{#name}" its anchor, "{.name}" its style, each at
// most once and in any order ("{#name .name}"). Braces right after a "]" or a ")" that hold no anchor belong to a span
// or a link (see inline): "[text]{.name}"; so do braces with a language, which only a span has: "[text]{lang=fr}".
func cutAttrs(block *Block) {
	match := attrsAtEnd.FindStringSubmatch(block.Text)
	if match == nil {
		return
	}
	found, ok := readAttrs(match[3])
	spanOrLink := match[2] == "" && strings.ContainsAny(match[1][len(match[1])-1:], "])")
	if !ok || found.blank || found.lang != "" || found.id == "" && (found.style == "" || spanOrLink) {
		return
	}
	block.Text, block.ID, block.Style = match[1], found.id, found.style
}

// spanAttrs are attributes in braces, of a block or of a span (see cutAttrs and inline).
type spanAttrs struct {
	id, style string
	lang      string // lang=fr: the language of a span, another than that of the page
	blank     bool   // target=_blank
}

// langTag is a language as a span names it: a code of two or three letters, perhaps with a region or a script
// ("fr", "pt-BR", "sr-Latn").
var langTag = regexp.MustCompile(`^[a-z]{2,3}(?:-[A-Za-z0-9]{2,8})*$`)

// readAttrs reads the attributes between braces: "#name", ".name", "lang=fr" and "target=_blank", each at most once,
// separated by spaces; anything else, and nothing at all, are none.
func readAttrs(text string) (spanAttrs, bool) {
	var found spanAttrs
	fields := strings.Fields(text)
	for _, field := range fields {
		switch {
		case field == "target=_blank" && !found.blank:
			found.blank = true
		case strings.HasPrefix(field, "#") && found.id == "" && attrName.MatchString(field[1:]):
			found.id = field[1:]
		case strings.HasPrefix(field, ".") && found.style == "" && attrName.MatchString(field[1:]):
			found.style = field[1:]
		case strings.HasPrefix(field, "lang=") && found.lang == "" && langTag.MatchString(field[len("lang="):]):
			found.lang = field[len("lang="):]
		default:
			return spanAttrs{}, false
		}
	}
	return found, len(fields) > 0
}

// attrs BLOCK: the attributes of the element of a block, each with a space in front: its anchor as id (with
// data-camus-auto-id where anchored made it from the text) and its style as class: <p{{attrs .}}>.
func attrs(block Block) template.HTMLAttr {
	var out strings.Builder
	if block.ID != "" {
		out.WriteString(` id="` + template.HTMLEscapeString(block.ID) + `"`)
		if block.Auto {
			out.WriteString(" data-camus-auto-id")
		}
	}
	if block.Style != "" {
		out.WriteString(` class="` + StyleClass(block.Style) + `"`)
	}
	return template.HTMLAttr(out.String()) //nolint:gosec // G203: names of letters, digits, "-" and "_"; escaped
}

// isList: are the lines those of a list, every one an item, the first one not indented.
func isList(lines []string) bool {
	for _, l := range lines {
		if !listLine.MatchString(l) {
			return false
		}
	}
	return len(lines) > 0 && !strings.HasPrefix(lines[0], " ")
}

// list reads the lines of a list (see isList). A line indented further than the one before it is an item of a list
// inside the item before; one indented as far as an item further out, or less, goes back to that list. A list is
// numbered, or not, as its first item is; a numbered one begins with the number of its first item.
func list(lines []string) *Block {
	type level struct {
		indent int
		list   *Block
	}
	var stack []level
	for _, line := range lines {
		match := listLine.FindStringSubmatch(line)
		indent := width(match[1])
		item := ListItem{Text: collapseSpaces(match[4])}
		for len(stack) > 1 && indent < stack[len(stack)-1].indent {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			stack = append(stack, level{indent, newList(match)})
		} else if top := stack[len(stack)-1]; indent > top.indent && len(top.list.Items) > 0 {
			parent := &top.list.Items[len(top.list.Items)-1]
			if parent.List == nil {
				parent.List = newList(match)
			}
			stack = append(stack, level{indent, parent.List})
		}
		top := stack[len(stack)-1].list
		top.Items = append(top.Items, item)
	}
	return stack[0].list
}

// newList is an empty list of the kind of the list line m (see listLine).
func newList(m []string) *Block {
	if m[3] == "" {
		return &Block{Kind: "ul"}
	}
	start, _ := strconv.Atoi(m[3])
	return &Block{Kind: "ol", Start: start}
}

// width is the width of an indentation, a tab counted as four spaces.
func width(indent string) int {
	return len(indent) + 3*strings.Count(indent, "\t")
}

// joinLines joins the lines of a paragraph or a quote to its text: a line that ends in a backslash (one not escaped by
// another) ends in a line break, kept as "\\" and a newline; any other line ends in a space. The spaces are collapsed
// (see collapseSpaces), and a line break at the start, at the end or after another one is left out.
func joinLines(lines []string) string {
	var segments []string
	var segment strings.Builder
	for i, line := range lines {
		trimmed := strings.TrimRight(line, " \t")
		if i < len(lines)-1 && breaksLine(trimmed) {
			segment.WriteString(trimmed[:len(trimmed)-1])
			segments = append(segments, collapseSpaces(segment.String()))
			segment.Reset()
			continue
		}
		segment.WriteString(line)
		segment.WriteByte(' ')
	}
	segments = append(segments, collapseSpaces(segment.String()))
	kept := segments[:0]
	for _, s := range segments {
		if s != "" {
			kept = append(kept, s)
		}
	}
	return strings.Join(kept, "\\\n")
}

// breaksLine: does the line end in a backslash that is not escaped by another one.
func breaksLine(line string) bool {
	n := len(line) - len(strings.TrimRight(line, `\`))
	return n%2 == 1
}

// collapseSpaces collapses the spaces of a text to one and trims its ends. A no-break space alone between two
// characters stays one (it keeps "10 km" together); next to another space it counts as one (as collapseSpaces in
// js/markup.js).
func collapseSpaces(s string) string {
	var collapsed strings.Builder
	rs := []rune(strings.TrimSpace(s))
	for i := 0; i < len(rs); i++ {
		if !unicode.IsSpace(rs[i]) {
			collapsed.WriteRune(rs[i])
			continue
		}
		j := i
		for j < len(rs) && unicode.IsSpace(rs[j]) {
			j++
		}
		if j == i+1 && rs[i] == '\u00a0' {
			collapsed.WriteRune(rs[i])
		} else {
			collapsed.WriteByte(' ')
		}
		i = j - 1
	}
	return collapsed.String()
}

func allPrefixed(lines []string, resourcePath string) bool {
	for _, l := range lines {
		if !strings.HasPrefix(l, resourcePath) {
			return false
		}
	}
	return len(lines) > 0
}

func joinTrimmed(lines []string, resourcePath string) string {
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = strings.TrimPrefix(l, resourcePath)
	}
	return joinLines(parts)
}
