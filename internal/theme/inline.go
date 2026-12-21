package theme

import (
	"html/template"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Inline markup in the text of a block, as the block editor writes it (and as js/markup.js of the editorial UI reads
// and writes it, by the same rules): **strong**, _emphasis_ (or *emphasis*), ~~struck through~~, ==highlighted==,
// `code`, ^superscript^, ~subscript~, links with a text of their own: [text](target), [text](target){target=_blank}
// for a new window, spans with a style (see Styles): [text]{.name}, a link with one [text](target){.name}, and spans in
// another language than the page, [text]{lang=fr} (for the screen reader, which reads them with that pronunciation;
// with a style too, [text]{.name lang=fr}). A mark
// begins only in front of a word and ends only after one, never inside a word: "Künstler*innen", "snake_case", "Käpt`n"
// and "5 * 3" stay as they are. Superscript, subscript and the brackets of a span are the exception: they stand
// anywhere, inside a word too ("m^2^", "CO~2~", "Wort[teil]{.name}"); superscript and subscript hold no space. A
// backslash makes the next of the characters \ * _ ~ ` [ ] { ^ = plain text ("\*" is a star); a backslash at the end of
// a line is a line break (see blocks). Code holds no other marks, the others nest ("**bold _and italic_**"), and a link
// or a span holds marks but no other link or span.

// The kinds of mark, in the order in which they are tried at a place: "**" before "*", "~~" before "~". A tight mark
// (superscript, subscript) may begin and end inside a word and holds no space.
var inlineKinds = [...]struct {
	delim, tag string
	tight      bool
}{
	{"`", "code", false},
	{"**", "strong", false},
	{"~~", "s", false},
	{"==", "mark", false},
	{"_", "em", false},
	{"*", "em", false},
	{"^", "sup", true},
	{"~", "sub", true},
}

const (
	codeKind        = 0
	linkKind        = len(inlineKinds) // a link is a span of a kind of its own
	inlineEscapable = "\\*_~`[]{^="
)

// LinkTarget is what a link in running text may lead to: a web address, an e-mail address, a telephone number, a page
// or a file of the site (ref:/…, with an anchor on a page), a file of the library (lib:/…) or an anchor on the page
// itself (#name); no spaces, quotes, angle or square brackets. Anything else is not a link but text.
var LinkTarget = regexp.MustCompile(`^(?:` +
	`https?://[^\x00-\x20<>"\[\]]+|` +
	`mailto:[^\x00-\x20<>"\[\]]+|` +
	`tel:\+?[0-9][0-9./-]*|` +
	`ref:/[A-Za-z0-9_\-./~%]*(?:#[A-Za-z0-9_-]+)?|` +
	`lib:/[A-Za-z0-9_\-./~%]*|` +
	`#[A-Za-z0-9_-]+` +
	`)$`)

type inlineParser struct {
	s     string
	memo  map[[2]int]int      // (place, kind) → the end of the span of that kind beginning there, -1 if there is none
	dead  []uint16            // per place, a bit per kind: a search for its closing mark that gets here finds none
	links map[int]*inlineLink // place → the link beginning there, nil if there is none
	depth int                 // the searches for marks inside each other going on (see maxMarkDepth)
}

// maxMarkDepth bounds how many searches for a closing mark go on inside each other (see find): in "*_*_*_…" a mark may
// open at every character, and a search inside each of them went as deep as the text was long, until the stack of the
// server ran out, at about a megabyte of text. Real text nests a handful of marks; js/markup.js keeps the same bound.
const maxMarkDepth = 64

// inlineLink is a link, [text](target), or a span of text with a style or a language of its own, [text]{.name},
// [text]{lang=fr}; a link can have both too.
type inlineLink struct {
	textFrom, textTo, end int
	target                string // "" for a span that is no link
	blank                 bool
	style, lang           string
}

// inline TEXT: the text of a block (a paragraph, a heading, a quote, an item), escaped, with its inline markup as
// <strong>, <em>, <s>, <mark>, <code>, <sup>, <sub> and <a>, its line breaks as <br>, and every web address and e-mail
// address in it as a link (outside code and links). {{inline .Text}} in a template; the stored text stays as it is. A
// link carries the attribute data-camus-link: the page resolves it (render: a reference becomes the address of the
// page) and takes the attribute away.
func inline(value any) template.HTML {
	s, _ := value.(string)
	p := &inlineParser{s: s, memo: map[[2]int]int{}, dead: make([]uint16, len(s)), links: map[int]*inlineLink{}}
	var b strings.Builder
	p.render(&b, 0, len(s), false)
	return template.HTML(b.String()) //nolint:gosec // G203: escaped piece by piece
}

// PlainText is running text in the block syntax (see blocks) as plain text, as a search reads it: a line per block (a
// paragraph, a heading, a quote, an item of a list, a cell of a table), without the marks and with the text of each
// link, not its target; a line break is a space.
func PlainText(value any) string { return plainBlocks(blocks(value)) }

// plainBlocks: the text of blocks without its marks (see PlainText).
func plainBlocks(list []Block) string {
	var lines []string
	for _, b := range list {
		for _, t := range textsOf(b) {
			p := &inlineParser{s: t, memo: map[[2]int]int{}, dead: make([]uint16, len(t)), links: map[int]*inlineLink{}}
			var line strings.Builder
			p.plain(&line, 0, len(t))
			lines = append(lines, line.String())
		}
	}
	return strings.Join(lines, "\n")
}

// Anchors returns the anchors of running text in the block syntax ("{#name}" at the end of a block, see blocks), in
// their order.
func Anchors(text string) []string {
	var out []string
	for _, b := range blocks(text) {
		if b.ID != "" {
			out = append(out, b.ID)
		}
	}
	return out
}

// LinkTargets returns the targets of the links in running text in the block syntax ([text](target)), in their order:
// what the page links to by them. Text that only looks like a link (an escaped bracket, a target that is not allowed)
// has none.
func LinkTargets(text string) []string {
	var out []string
	for _, b := range blocks(text) {
		for _, t := range textsOf(b) {
			p := &inlineParser{s: t, memo: map[[2]int]int{}, dead: make([]uint16, len(t)), links: map[int]*inlineLink{}}
			p.collectLinks(0, len(t), &out)
		}
	}
	return out
}

// textsOf: the text of a block, the texts of the items of a list, those of the lists inside them included, or the
// caption and the texts of the cells of a table, in their order.
func textsOf(block Block) []string {
	if block.Kind == "table" {
		var out []string
		if block.Caption != "" {
			out = append(out, block.Caption)
		}
		for _, row := range block.Rows {
			out = append(out, row...)
		}
		return out
	}
	if block.Items == nil {
		return []string{block.Text}
	}
	var out []string
	for _, item := range block.Items {
		out = append(out, item.Text)
		if item.List != nil {
			out = append(out, textsOf(*item.List)...)
		}
	}
	return out
}

// list BLOCK: a list of the blocks of running text (see blocks) as HTML, <ul> or <ol> (with start="…" where it does not
// begin with 1), the text of every item with its marks (see inline), and the lists inside the items.
func listHTML(b Block) template.HTML {
	var out strings.Builder
	writeList(&out, b)
	return template.HTML(out.String()) //nolint:gosec // G203: the texts are escaped by inline
}

func writeList(out *strings.Builder, list Block) {
	tag := "ul"
	if list.Kind == "ol" {
		tag = "ol"
	}
	out.WriteString("<" + tag)
	if tag == "ol" && list.Start != 1 {
		out.WriteString(` start="` + strconv.Itoa(list.Start) + `"`)
	}
	out.WriteString(">")
	for _, item := range list.Items {
		out.WriteString("<li>" + string(inline(item.Text)))
		if item.List != nil {
			writeList(out, *item.List)
		}
		out.WriteString("</li>")
	}
	out.WriteString("</" + tag + ">")
}

func (p *inlineParser) collectLinks(from, to int, out *[]string) {
	for i := from; i < to; {
		if _, ok := p.escaped(i); ok {
			i += 2
			continue
		}
		if k, end, ok := p.span(i); ok && end <= to {
			switch k {
			case linkKind:
				if target := p.links[i].target; target != "" {
					*out = append(*out, target) // its text holds no other link
				}
			case codeKind:
			default:
				n := len(inlineKinds[k].delim)
				p.collectLinks(i+n, end-n, out)
			}
			i = end
			continue
		}
		i++
	}
}

// plain writes s[from:to] without its marks: the text of the marked spans and of the links, the escapes resolved.
func (p *inlineParser) plain(out *strings.Builder, from, to int) {
	for i := from; i < to; {
		if c, ok := p.escaped(i); ok {
			out.WriteByte(c)
			i += 2
			continue
		}
		if p.lineBreak(i) {
			out.WriteByte(' ')
			i += 2
			continue
		}
		if k, end, ok := p.span(i); ok && end <= to {
			switch k {
			case linkKind:
				p.plain(out, p.links[i].textFrom, p.links[i].textTo)
			case codeKind:
				n := len(inlineKinds[k].delim)
				out.WriteString(p.unescape(i+n, end-n))
			default:
				n := len(inlineKinds[k].delim)
				p.plain(out, i+n, end-n)
			}
			i = end
			continue
		}
		out.WriteByte(p.s[i])
		i++
	}
}

// render writes s[from:to]: plain text and the marked spans in it (in the text of a link no address becomes a link of
// its own).
func (p *inlineParser) render(out *strings.Builder, from, to int, inLink bool) {
	var text strings.Builder // plain text not written yet, with the escapes resolved
	flush := func() {
		if inLink {
			out.WriteString(template.HTMLEscapeString(text.String()))
		} else {
			linkAddresses(out, text.String())
		}
		text.Reset()
	}
	for i := from; i < to; {
		if c, ok := p.escaped(i); ok {
			text.WriteByte(c)
			i += 2
			continue
		}
		if p.lineBreak(i) {
			flush()
			out.WriteString("<br>")
			i += 2
			continue
		}
		if k, end, ok := p.span(i); ok && end <= to {
			flush()
			switch k {
			case linkKind:
				p.renderLink(out, p.links[i], inLink)
			case codeKind:
				n := len(inlineKinds[k].delim)
				out.WriteString("<code>" + template.HTMLEscapeString(p.unescape(i+n, end-n)) + "</code>")
			default:
				n := len(inlineKinds[k].delim)
				out.WriteString("<" + inlineKinds[k].tag + ">")
				p.render(out, i+n, end-n, inLink)
				out.WriteString("</" + inlineKinds[k].tag + ">")
			}
			i = end
			continue
		}
		text.WriteByte(p.s[i])
		i++
	}
	flush()
}

// renderLink writes a link as <a>, a span with a style or a language as <span>; its style is the class of either, its
// language the attribute lang.
func (p *inlineParser) renderLink(out *strings.Builder, link *inlineLink, inLink bool) {
	class := ""
	if link.style != "" {
		class = ` class="` + StyleClass(link.style) + `"`
	}
	if link.lang != "" {
		class += ` lang="` + link.lang + `"`
	}
	if link.target == "" {
		out.WriteString("<span" + class + ">")
		p.render(out, link.textFrom, link.textTo, inLink)
		out.WriteString("</span>")
		return
	}
	out.WriteString(`<a href="` + template.HTMLEscapeString(link.target) + `"` + class)
	if link.blank {
		out.WriteString(` target="_blank" rel="noopener"`)
	}
	out.WriteString(` data-camus-link>`)
	p.render(out, link.textFrom, link.textTo, true)
	out.WriteString("</a>")
}

// escaped: is there a backslash at i that makes the next character plain text, and which one.
func (p *inlineParser) escaped(i int) (byte, bool) {
	if p.s[i] == '\\' && i+1 < len(p.s) && strings.IndexByte(inlineEscapable, p.s[i+1]) >= 0 {
		return p.s[i+1], true
	}
	return 0, false
}

// lineBreak: is there a line break at i, a backslash before a newline (see blocks).
func (p *inlineParser) lineBreak(i int) bool {
	return p.s[i] == '\\' && i+1 < len(p.s) && p.s[i+1] == '\n'
}

func (p *inlineParser) unescape(from, to int) string {
	var out strings.Builder
	for i := from; i < to; i++ {
		if c, ok := p.escaped(i); ok && i+1 < to {
			out.WriteByte(c)
			i++
			continue
		}
		out.WriteByte(p.s[i])
	}
	return out.String()
}

// span finds the marked span or the link beginning at i: its kind and the place after it.
func (p *inlineParser) span(i int) (kind, end int, ok bool) {
	if p.s[i] == '[' {
		if l := p.link(i); l != nil {
			return linkKind, l.end, true
		}
		return 0, 0, false
	}
	for k, m := range inlineKinds {
		if strings.HasPrefix(p.s[i:], m.delim) {
			if e := p.find(i, k); e >= 0 {
				return k, e, true
			}
		}
	}
	return 0, 0, false
}

// link reads the link [text](target) beginning at i, perhaps followed by its attributes {target=_blank}, {.name},
// {lang=fr} or more of them, or the span [text]{.name}, [text]{lang=fr} or both. Its text ends at the first "]" outside
// code (a "[" before it means there is no link here); the target is one LinkTarget allows and may hold parentheses in
// pairs.
func (p *inlineParser) link(i int) *inlineLink {
	if l, ok := p.links[i]; ok {
		return l
	}
	p.links[i] = nil
	text := p.s
	j := i + 1
	for j < len(text) && text[j] != ']' {
		if _, ok := p.escaped(j); ok {
			j += 2
			continue
		}
		if text[j] == '[' {
			return nil
		}
		if text[j] == '`' {
			if e := p.find(j, codeKind); e >= 0 {
				j = e
				continue
			}
		}
		j++
	}
	if j == i+1 || j+1 >= len(text) {
		return nil
	}
	if text[j+1] == '{' { // a span with a style or a language
		a, end, ok := p.attrsAt(j + 1)
		if !ok || a.blank || a.style == "" && a.lang == "" {
			return nil
		}
		p.links[i] = &inlineLink{textFrom: i + 1, textTo: j, end: end, style: a.style, lang: a.lang}
		return p.links[i]
	}
	if text[j+1] != '(' {
		return nil
	}
	k, depth := j+2, 0
	for ; k < len(text) && !strings.ContainsRune(" \t\n\r<>\"[]", rune(text[k])); k++ {
		if text[k] == '(' {
			depth++
		} else if text[k] == ')' {
			if depth == 0 {
				break
			}
			depth--
		}
	}
	if k >= len(text) || text[k] != ')' || !LinkTarget.MatchString(text[j+2:k]) {
		return nil
	}
	link := &inlineLink{textFrom: i + 1, textTo: j, end: k + 1, target: text[j+2 : k]}
	if a, end, ok := p.attrsAt(link.end); ok && a.id == "" {
		link.blank, link.style, link.lang, link.end = a.blank, a.style, a.lang, end
	}
	p.links[i] = link
	return link
}

// attrsAt reads the attributes of a link or a span in braces at i (see readAttrs) and where they end.
func (p *inlineParser) attrsAt(i int) (spanAttrs, int, bool) {
	if i >= len(p.s) || p.s[i] != '{' {
		return spanAttrs{}, 0, false
	}
	end := strings.IndexAny(p.s[i+1:], "{}\n")
	if end < 0 || p.s[i+1+end] != '}' {
		return spanAttrs{}, 0, false
	}
	a, ok := readAttrs(p.s[i+1 : i+1+end])
	return a, i + end + 2, ok
}

// find looks for the closing mark of kind k for an opening one at i: the first one that may close, passing over the
// spans and links inside (their marks belong to them) and over escaped characters. Every place is looked at once per
// kind: the result is remembered, and so are the places from which the search found no closing mark (another search
// that gets there finds none either).
func (p *inlineParser) find(i, k int) int {
	key := [2]int{i, k}
	if e, ok := p.memo[key]; ok {
		return e
	}
	if p.depth >= maxMarkDepth {
		return -1
	}
	p.depth++
	defer func() { p.depth-- }()
	p.memo[key] = -1
	delim := inlineKinds[k].delim
	size := len(delim)
	if inlineKinds[k].tight {
		return p.findTight(i, k)
	}
	if !p.opens(i, size) {
		return -1
	}
	var path []int // the places looked at, after the first: none of them leads to a closing mark if the search fails
	for j := i + size; j < len(p.s); {
		if j > i+size {
			if p.dead[j]&(1<<k) != 0 {
				break
			}
			path = append(path, j)
		}
		if _, ok := p.escaped(j); ok {
			j += 2
			continue
		}
		if j > i+size && strings.HasPrefix(p.s[j:], delim) && p.closes(j, size) {
			p.memo[key] = j + size
			return j + size
		}
		if k != codeKind { // code holds no other marks
			if _, e, ok := p.span(j); ok {
				j = e
				continue
			}
		}
		j++
	}
	for _, j := range path {
		p.dead[j] |= 1 << k
	}
	return -1
}

// findTight looks for the closing mark of the tight kind k (see inlineKinds) for an opening one at i: up to the next
// space, passing over escaped characters, not over other spans (those inside are found within its text later). A tight
// mark next to another of its character is none ("~~" is no subscript), and its span holds at least one character.
func (p *inlineParser) findTight(i, k int) int {
	delim := inlineKinds[k].delim[0]
	if i > 0 && p.s[i-1] == delim || i+1 >= len(p.s) || p.s[i+1] == delim || p.spaceAt(i+1) {
		return -1
	}
	for j := i + 1; j < len(p.s); {
		if _, ok := p.escaped(j); ok {
			j += 2
			continue
		}
		if p.spaceAt(j) {
			return -1
		}
		if p.s[j] == delim {
			if j+1 < len(p.s) && p.s[j+1] == delim {
				return -1
			}
			p.memo[[2]int{i, k}] = j + 1
			return j + 1
		}
		j++
	}
	return -1
}

// spaceAt: is the character at i a space.
func (p *inlineParser) spaceAt(i int) bool {
	r, _ := utf8.DecodeRuneInString(p.s[i:])
	return unicode.IsSpace(r)
}

// A mark of n bytes at i may open a span if no letter or digit comes before it and something other than a space follows
// it, and it may close one if no space comes before it and no letter or digit follows it. The stars (underscores,
// tildes) around it count as part of it: what comes before and after is looked for beyond them, so "** text**" opens
// nothing, "**fett**er" closes nothing, and "***both***" opens and closes twice.
func (p *inlineParser) opens(i, n int) bool {
	before, after := p.around(i, n)
	return after > 0 && !unicode.IsSpace(after) && !isWordRune(before)
}

func (p *inlineParser) closes(i, n int) bool {
	before, after := p.around(i, n)
	return before > 0 && !unicode.IsSpace(before) && !isWordRune(after)
}

// around: the characters before and after the mark of n bytes at i and the stars (underscores, tildes) next to it (0 at
// the start or the end).
func (p *inlineParser) around(i, n int) (before, after rune) {
	head, tail := p.s[:i], p.s[i+n:]
	if c := p.s[i]; c != '`' {
		head, tail = strings.TrimRight(head, string(c)), strings.TrimLeft(tail, string(c))
	}
	if r, size := utf8.DecodeLastRuneInString(head); size > 0 {
		before = r
	}
	if r, size := utf8.DecodeRuneInString(tail); size > 0 {
		after = r
	}
	return before, after
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// A web address (https://…, http://… or www.…) or an e-mail address in running text. The address ends at a space, a
// quote or an angle bracket; punctuation after it is cut off in linkAddresses.
var addressInText = regexp.MustCompile(
	`(?i)\b(?:https?://|www\.)[^\s<>"“”„«»]+|\b[a-z0-9._%+-]+@[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,}\b`,
)

// linkAddresses writes s escaped, with every web address and e-mail address in it as a link: text in the block syntax
// names an address ("Tickets: https://…"), and this is how it can be clicked. Punctuation that ends a sentence after an
// address is not part of it, nor is a closing bracket without an opening one in the address. Only https, http and
// mailto links come out; www.… becomes https://www.….
func linkAddresses(out *strings.Builder, text string) {
	last := 0
	for _, m := range addressInText.FindAllStringIndex(text, -1) {
		start, end := m[0], m[1]
		// the brackets of the address, counted once: counted again for each one cut off, 80,000 of them took a tenth of
		// a second and a megabyte twenty, and an address may be as long as the text
		opened, closed := strings.Count(text[start:end], "("), strings.Count(text[start:end], ")")
		for end > start {
			r, size := utf8.DecodeLastRuneInString(text[start:end])
			if strings.ContainsRune(".,;:!?'’", r) || r == ')' && opened < closed {
				if r == ')' {
					closed--
				}
				end -= size
				continue
			}
			break
		}
		address := text[start:end]
		href := address
		switch {
		case strings.Contains(address, "@") && !strings.Contains(address, "/"):
			href = "mailto:" + address
		case strings.HasPrefix(strings.ToLower(address), "www."):
			href = "https://" + address
		}
		out.WriteString(template.HTMLEscapeString(text[last:start]))
		out.WriteString(
			`<a href="` + template.HTMLEscapeString(href) + `">` + template.HTMLEscapeString(address) + `</a>`,
		)
		last = end
	}
	out.WriteString(template.HTMLEscapeString(text[last:]))
}
