package siteimport

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/camus-cms/camus/internal/theme"
)

// Running text in the block syntax of Camus (see theme.blocks and the top of theme/inline.go), written from HTML: a
// paragraph, a heading, a list, a quote or a table at a time, with the marks of the text (bold, italic, struck
// through, highlighted, code, superscript, subscript), its links and its line breaks.
//
// Every block is checked against the parser of Camus before it is taken (see checked): read back without its marks, it
// must say what the HTML says. Where a mark would not be read as one (HTML may set one inside a word: "un<b>der</b>",
// which the block syntax leaves as it is), the block is written again without marks, so that no stars appear in the
// text.

// inlineText is the text of a block being written, with its marks, and the same without them (plain), which the check
// compares with what the parser reads.
type inlineText struct {
	marked strings.Builder
	plain  strings.Builder
	noMark bool // write no marks: the second try of a block whose marks were not read as such
	conv   *converter
	breaks bool // a <br> is a line break (paragraphs and quotes); elsewhere it is a space
}

// markOf is the mark of an element of HTML in the block syntax.
var markOf = map[atom.Atom]string{
	atom.Strong: "**", atom.B: "**",
	atom.Em: "_", atom.I: "_", atom.Cite: "_", atom.Dfn: "_", atom.Var: "_",
	atom.S: "~~", atom.Del: "~~", atom.Strike: "~~",
	atom.Mark: "==",
	atom.Code: "`", atom.Kbd: "`", atom.Samp: "`", atom.Tt: "`",
	atom.Sup: "^",
	atom.Sub: "~",
}

// write writes nodes and what is in them.
func (t *inlineText) write(nodes []*html.Node) {
	for _, node := range nodes {
		t.node(node)
	}
}

func (t *inlineText) node(node *html.Node) {
	switch node.Type {
	case html.TextNode:
		t.text(node.Data)
		return
	case html.ElementNode:
	default:
		return
	}
	switch node.DataAtom {
	case atom.Br:
		if t.breaks {
			t.marked.WriteString("\\\n")
			t.plain.WriteByte(' ')
		} else {
			t.text(" ")
		}
	case atom.A:
		t.link(node)
	case atom.Img, atom.Script, atom.Style, atom.Noscript, atom.Template, atom.Svg, atom.Iframe, atom.Video,
		atom.Audio, atom.Object, atom.Embed, atom.Canvas, atom.Input, atom.Button, atom.Select, atom.Textarea:
		// images and media in a line of text are taken by the block around it (see converter.lines); the rest says
		// nothing in running text
	default:
		mark, ok := markOf[node.DataAtom]
		if !ok || t.noMark {
			t.write(children(node))
			return
		}
		if mark == "`" {
			t.code(textOf(node))
			return
		}
		t.mark(mark, node)
	}
}

// text writes text: its spaces collapsed as HTML does, and the characters that the block syntax would read as marks
// escaped (see escape).
func (t *inlineText) text(data string) {
	collapsed := collapse(data)
	if collapsed == "" {
		return
	}
	if collapsed == " " && (t.plain.Len() == 0 || strings.HasSuffix(t.plain.String(), " ")) {
		return
	}
	if strings.HasSuffix(t.plain.String(), " ") {
		collapsed = strings.TrimLeft(collapsed, " ")
	}
	t.plain.WriteString(collapsed)
	t.marked.WriteString(escape(collapsed, t.noMark))
}

// mark writes the text of node between the two halves of a mark. A mark begins in front of a word and ends after one
// (see theme/inline.go), so the spaces at its ends go outside it; a mark around nothing but spaces is left out.
func (t *inlineText) mark(mark string, node *html.Node) {
	inner := &inlineText{conv: t.conv, breaks: t.breaks}
	if strings.HasSuffix(t.plain.String(), " ") || t.plain.Len() == 0 {
		inner.plain.WriteByte(' ') // so that it drops a space at its start, as this one would
	}
	inner.write(children(node))
	marked := strings.TrimLeft(inner.marked.String(), " ")
	plain := strings.TrimPrefix(inner.plain.String(), " ")
	if strings.TrimSpace(plain) == "" {
		t.text(plain)
		return
	}
	lead := len(plain) - len(strings.TrimLeft(plain, " "))
	trail := len(plain) - len(strings.TrimRight(plain, " "))
	if lead > 0 {
		t.text(" ")
	}
	tight := mark == "^" || mark == "~"
	body := strings.TrimRight(marked, " ")
	switch {
	case tight && strings.Contains(strings.TrimSpace(plain), " "): // superscript and subscript hold no space
		t.marked.WriteString(body)
	case !tight && (lead == 0 && endsInWord(t.plain.String()) || trail == 0 && beginsWord(node.NextSibling)):
		// a mark begins only in front of a word and ends only after one (see theme/inline.go): inside a word ("un<b>
		// der</b>line") it would stay as it is, so the text goes without it
		t.marked.WriteString(body)
	default:
		t.marked.WriteString(mark + body + mark)
	}
	t.plain.WriteString(strings.TrimSpace(plain))
	if trail > 0 {
		t.text(" ")
	}
}

// endsInWord says whether text ends in a letter or a digit.
func endsInWord(text string) bool {
	r := []rune(text)
	return len(r) > 0 && (unicode.IsLetter(r[len(r)-1]) || unicode.IsDigit(r[len(r)-1]))
}

// beginsWord says whether the text after a node begins with a letter or a digit.
func beginsWord(next *html.Node) bool {
	for ; next != nil; next = next.FirstChild {
		if next.Type == html.TextNode {
			for _, r := range next.Data {
				return unicode.IsLetter(r) || unicode.IsDigit(r)
			}
			return false
		}
		if next.Type != html.ElementNode || next.DataAtom == atom.Br || next.DataAtom == atom.Img {
			return false
		}
	}
	return false
}

// code writes text as code; code holds no marks, and a backquote in it would end it, so text with one is written as
// text.
func (t *inlineText) code(text string) {
	text = collapse(text)
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.Contains(trimmed, "`") || t.noMark {
		t.text(text)
		return
	}
	if strings.HasPrefix(text, " ") {
		t.text(" ")
	}
	t.marked.WriteString("`" + trimmed + "`")
	t.plain.WriteString(trimmed)
	if strings.HasSuffix(text, " ") {
		t.text(" ")
	}
}

// link writes a link with its text, [text](target). The target is what Camus will find under the address (see
// converter.target); a link whose address it cannot take, or one without text, is written as its text.
func (t *inlineText) link(node *html.Node) {
	target := ""
	if href := addressOf(node, "href"); href != "" {
		target = t.conv.target(href)
	}
	if target == "" || t.noMark {
		t.write(children(node))
		return
	}
	inner := &inlineText{conv: t.conv, breaks: false}
	inner.write(children(node))
	marked, plain := strings.TrimSpace(inner.marked.String()), strings.TrimSpace(inner.plain.String())
	if plain == "" {
		return
	}
	if strings.HasPrefix(inner.plain.String(), " ") {
		t.text(" ")
	}
	t.marked.WriteString("[" + marked + "](" + target + ")")
	t.plain.WriteString(plain)
	if strings.HasSuffix(inner.plain.String(), " ") {
		t.text(" ")
	}
}

// result is the text written, without spaces at its ends and line breaks at its ends.
func (t *inlineText) result() (marked, plain string) {
	marked = strings.TrimSpace(t.marked.String())
	for strings.HasSuffix(marked, "\\") && !strings.HasSuffix(marked, "\\\\") {
		marked = strings.TrimSpace(strings.TrimSuffix(marked, "\\"))
	}
	for strings.HasPrefix(marked, "\\\n") {
		marked = strings.TrimSpace(strings.TrimPrefix(marked, "\\\n"))
	}
	return marked, strings.TrimSpace(t.plain.String())
}

// line writes nodes as the text of one block: with its marks where the parser reads them as such (see checked), else
// without.
func (c *converter) line(nodes []*html.Node, breaks bool, protect func(string) string) string {
	text := &inlineText{conv: c, breaks: breaks}
	text.write(nodes)
	marked, plain := text.result()
	if plain == "" {
		return ""
	}
	if checked(protect(marked), plain) {
		return protect(marked)
	}
	text = &inlineText{conv: c, breaks: breaks, noMark: true}
	text.write(nodes)
	marked, _ = text.result()
	return protect(marked)
}

// checked says whether the parser of Camus reads block as plain: the same text, with nothing in it taken for a mark
// that was none, and every mark read as one. Spaces count as one, of whatever kind (a no-break space between two
// links is one too).
func checked(block, plain string) bool {
	return strings.Join(strings.Fields(theme.PlainText(block)), " ") == strings.Join(strings.Fields(plain), " ")
}

// paragraph protects text that would begin another kind of block (a heading, a quote, a list, a table) with a
// backslash, which the parser takes away.
func paragraph(text string) string {
	if blockMarker.MatchString(text) {
		return "\\" + text
	}
	return text
}

var blockMarker = regexp.MustCompile(`^(#{2,3} |> |- |[0-9]{1,9}\. |\|)`)

// escape writes text so that the block syntax reads it as it is: a backslash, a backquote, square brackets, a brace and
// a caret always get one before them (they begin a link, a span, the attributes of a block, code or superscript
// anywhere), the stars, underscores, tildes and equals signs of a mark only where all is true: in the second try of a
// block (see converter.line), as they begin a mark only in front of a word and are mostly what they seem otherwise.
func escape(text string, all bool) string {
	var out strings.Builder
	for _, char := range text {
		switch char {
		case '\\', '`', '[', ']', '{', '^':
			out.WriteByte('\\')
		case '*', '_', '~', '=':
			if all {
				out.WriteByte('\\')
			}
		}
		out.WriteRune(char)
	}
	return out.String()
}

// collapse collapses the white space of text as HTML shows it: a run of it is one space.
func collapse(text string) string {
	var out strings.Builder
	space := false
	for _, char := range text {
		if char == ' ' || char == '\t' || char == '\n' || char == '\r' || char == '\f' {
			if !space {
				out.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		out.WriteRune(char)
	}
	return out.String()
}

// textOf is the text in node, as it reads, its spaces collapsed.
func textOf(node *html.Node) string {
	var out strings.Builder
	var walk func(*html.Node)
	walk = func(visited *html.Node) {
		switch {
		case visited.Type == html.TextNode:
			out.WriteString(visited.Data)
		case visited.Type == html.ElementNode && visited.DataAtom == atom.Br:
			out.WriteByte(' ')
		case visited.Type == html.ElementNode && (visited.DataAtom == atom.Script || visited.DataAtom == atom.Style):
		default:
			for child := visited.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
	}
	walk(node)
	return strings.TrimSpace(collapse(out.String()))
}

// children are the nodes inside node.
func children(node *html.Node) []*html.Node {
	var out []*html.Node
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		out = append(out, child)
	}
	return out
}

// attr is the value of an attribute of node.
func attr(node *html.Node, name string) (string, bool) {
	for _, a := range node.Attr {
		if a.Key == name {
			return a.Val, true
		}
	}
	return "", false
}

// hasClass says whether node has one of the classes.
func hasClass(node *html.Node, classes ...string) bool {
	value, _ := attr(node, "class")
	for _, class := range strings.Fields(value) {
		for _, wanted := range classes {
			if class == wanted {
				return true
			}
		}
	}
	return false
}

// classWith is the first class of node that begins with prefix, without it ("" if none).
func classWith(node *html.Node, prefix string) string {
	value, _ := attr(node, "class")
	for _, class := range strings.Fields(value) {
		if rest, ok := strings.CutPrefix(class, prefix); ok {
			return rest
		}
	}
	return ""
}

// anchorName is an anchor of a heading as the block syntax takes one ("{#name}"): letters, digits, "-" and "_".
var anchorName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// IsAnchorName says whether a name can be an anchor in the block syntax ("{#name}"), as a link to it names it.
func IsAnchorName(name string) bool { return anchorName.MatchString(name) }

// heading writes a heading: "##" for h1 and h2 (the title of the page is the only h1), "###" for the levels below,
// which the block syntax has no others for; with its anchor where it has one.
func (c *converter) heading(node *html.Node) string {
	text := c.line(children(node), false, func(s string) string { return s })
	if text == "" {
		return ""
	}
	prefix := "### "
	if node.DataAtom == atom.H1 || node.DataAtom == atom.H2 {
		prefix = "## "
	}
	if id, ok := attr(node, "id"); ok && anchorName.MatchString(id) {
		text += " {#" + id + "}"
	} else if style := blockStyle(node); style != "" {
		text += " {." + style + "}"
	}
	return prefix + text
}

// blockAttrs are the attributes of a paragraph in the block syntax, without the braces: its id as its anchor, so
// that a link to it finds it ("#footnote"), and its style ("#footnote .small", ".center", "").
func blockAttrs(node *html.Node) string {
	var attrs []string
	if id, ok := attr(node, "id"); ok && anchorName.MatchString(id) {
		attrs = append(attrs, "#"+id)
	}
	if style := blockStyle(node); style != "" {
		attrs = append(attrs, "."+style)
	}
	return strings.Join(attrs, " ")
}

// blockStyle is the style of Camus for the way a block of Gutenberg is set: centered, or in small type.
func blockStyle(node *html.Node) string {
	switch {
	case hasClass(node, "has-text-align-center", "aligncenter"):
		return "center"
	case hasClass(node, "has-small-font-size"):
		return "small"
	}
	if style, _ := attr(node, "style"); strings.Contains(strings.ReplaceAll(style, " ", ""), "text-align:center") {
		return "center"
	}
	return ""
}

// list writes a list, its items one a line ("- " or "1. "), the lists inside them indented below them. The block
// syntax holds a line of text an item: what an item says in several paragraphs is joined into one.
func (c *converter) list(node *html.Node) string {
	var lines []string
	c.listLines(node, 0, &lines)
	return strings.Join(lines, "\n")
}

func (c *converter) listLines(node *html.Node, depth int, lines *[]string) {
	number := 1
	if start, ok := attr(node, "start"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(start)); err == nil && n >= 0 {
			number = n
		}
	}
	indent := strings.Repeat("  ", depth)
	for _, item := range children(node) {
		if item.Type != html.ElementNode || item.DataAtom != atom.Li {
			continue
		}
		var inline, nested []*html.Node
		for _, child := range children(item) {
			if child.Type == html.ElementNode && (child.DataAtom == atom.Ul || child.DataAtom == atom.Ol) {
				nested = append(nested, child)
			} else {
				inline = append(inline, child)
			}
		}
		marker := "- "
		if node.DataAtom == atom.Ol {
			marker = strconv.Itoa(number) + ". "
			number++
		}
		text := c.line(inline, false, func(s string) string { return s })
		c.mediaIn(inline, "a list")
		*lines = append(*lines, indent+marker+text)
		for _, list := range nested {
			c.listLines(list, depth+1, lines)
		}
	}
}

// quote writes a quote: its paragraphs as lines of it, joined by line breaks, and who said it (cite, figcaption) as its
// last line.
func (c *converter) quote(node *html.Node) string {
	var lines []string
	var flow []*html.Node
	add := func(nodes []*html.Node) {
		text := c.line(nodes, true, func(s string) string { return s })
		if text != "" {
			lines = append(lines, strings.Split(text, "\\\n")...)
		}
	}
	var source string
	for _, child := range children(node) {
		switch {
		case child.Type == html.ElementNode && (child.DataAtom == atom.Cite || child.DataAtom == atom.Figcaption ||
			child.DataAtom == atom.Footer):
			source = c.line(children(child), false, func(s string) string { return s })
		case child.Type == html.ElementNode && child.DataAtom == atom.Blockquote:
			add(children(child)) // a pull quote holds its quote in a blockquote of its own
		case child.Type == html.ElementNode && isBlock(child):
			add(flow)
			flow = nil
			add(children(child))
		default:
			flow = append(flow, child)
		}
	}
	add(flow)
	if source != "" {
		lines = append(lines, "— "+source)
	}
	var out []string
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if i < len(lines)-1 {
			line += "\\"
		}
		out = append(out, "> "+line)
	}
	if len(out) > 0 {
		out[len(out)-1] = strings.TrimSuffix(out[len(out)-1], "\\")
	}
	return strings.Join(out, "\n")
}

// table writes a table, a row a line ("| a | b |"), the line of dashes below its head where it has one, and its
// caption above it (": …"). A cell holds a line of text.
func (c *converter) table(node *html.Node, caption string) string {
	var rows [][]string
	head := false
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, inHead bool) {
		for _, child := range children(n) {
			if child.Type != html.ElementNode {
				continue
			}
			switch child.DataAtom {
			case atom.Thead:
				walk(child, true)
			case atom.Tbody, atom.Tfoot:
				walk(child, false)
			case atom.Tr:
				var cells []string
				allHeads := true
				for _, cell := range children(child) {
					if cell.Type != html.ElementNode || (cell.DataAtom != atom.Td && cell.DataAtom != atom.Th) {
						continue
					}
					allHeads = allHeads && cell.DataAtom == atom.Th
					text := c.line(children(cell), false, func(s string) string { return s })
					cells = append(cells, strings.ReplaceAll(text, "|", "\\|"))
				}
				if len(cells) == 0 {
					continue
				}
				if len(rows) == 0 && (inHead || allHeads) {
					head = true
				}
				rows = append(rows, cells)
			}
		}
	}
	walk(node, false)
	if len(rows) == 0 {
		return ""
	}
	width := 0
	for _, row := range rows {
		width = max(width, len(row))
	}
	var lines []string
	if caption != "" {
		lines = append(lines, ": "+caption)
	}
	for i, row := range rows {
		for len(row) < width {
			row = append(row, "")
		}
		lines = append(lines, "| "+strings.Join(row, " | ")+" |")
		if i == 0 && head {
			lines = append(lines, "|"+strings.Repeat("---|", width))
		}
	}
	return strings.Join(lines, "\n")
}

// preformatted writes the lines of a block of code or of a poem: each a line of the paragraph, code as code. The
// block syntax collapses the spaces of a line, so an indentation is lost (see the note in converter.flow).
func (c *converter) preformatted(node *html.Node, code bool) string {
	var raw strings.Builder
	var walk func(*html.Node)
	walk = func(visited *html.Node) {
		switch {
		case visited.Type == html.TextNode:
			raw.WriteString(visited.Data)
		case visited.Type == html.ElementNode && visited.DataAtom == atom.Br:
			raw.WriteByte('\n')
		default:
			for child := visited.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
		}
	}
	walk(node)
	var lines []string
	for _, line := range strings.Split(strings.ReplaceAll(raw.String(), "\r\n", "\n"), "\n") {
		line = strings.TrimRightFunc(line, unicode.IsSpace)
		if strings.TrimSpace(line) == "" {
			continue
		}
		if code && !strings.Contains(line, "`") {
			lines = append(lines, "`"+strings.TrimSpace(line)+"`")
		} else {
			lines = append(lines, escape(strings.TrimSpace(line), true))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return paragraph(strings.Join(lines, "\\\n"))
}

// htmlText is the text that HTML says, without its tags and with its entities resolved.
func htmlText(text string) string {
	context := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(text), context)
	if err != nil {
		return text
	}
	var out []string
	for _, node := range nodes {
		if node.Type == html.TextNode {
			out = append(out, node.Data)
		} else {
			out = append(out, textOf(node))
		}
	}
	return strings.Join(out, "")
}

// PlainText is the text of a comment of an old site, which keeps it with the little HTML its comments allow: its
// lines and paragraphs as they are, a line break and the end of a paragraph or a block of HTML as such, a link whose
// text is not its address with the address after it in brackets, and the entities resolved.
func PlainText(text string) string {
	context := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(text), context)
	if err != nil {
		return text
	}
	var out strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		switch {
		case node.Type == html.TextNode:
			out.WriteString(node.Data)
			return
		case node.Type != html.ElementNode:
			return
		case node.DataAtom == atom.Br:
			out.WriteString("\n")
			return
		case node.DataAtom == atom.Script || node.DataAtom == atom.Style:
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		switch node.DataAtom {
		case atom.A:
			if href, ok := attr(node, "href"); ok && strings.HasPrefix(href, "http") && textOf(node) != href {
				out.WriteString(" (" + href + ")")
			}
		case atom.P, atom.Div, atom.Blockquote, atom.Ul, atom.Ol, atom.Pre:
			out.WriteString("\n\n")
		case atom.Li:
			out.WriteString("\n")
		}
	}
	for _, node := range nodes {
		walk(node)
	}
	return strings.TrimSpace(out.String())
}

// foldAccents takes the accents off letters ("é" → "e"), for the name of a page or a file.
func foldAccents(text string) string {
	folded, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), text)
	if err != nil {
		return text
	}
	return folded
}
