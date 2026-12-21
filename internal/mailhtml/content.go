package mailhtml

import (
	"html/template"
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Content makes the HTML of a page as an e-mail (its view "mail", see theme.MailView) fit to be sent, and gives its
// plain text: every address becomes a full one (page is the address of the page), an image keeps a single source, and
// what mail programs do not show (a video, a frame, a form, a script) gives way to a link to the page, with the text
// web. The HTML stands in a <div class="content">.
func Content(fragment, page, web string) (template.HTML, string, error) {
	base, err := url.Parse(page)
	if err != nil {
		return "", "", err
	}
	root := &html.Node{
		Type: html.ElementNode, Data: "div", DataAtom: atom.Div,
		Attr: []html.Attribute{{Key: "class", Val: "content"}},
	}
	nodes, err := html.ParseFragment(strings.NewReader(fragment), &html.Node{
		Type: html.ElementNode, Data: "div", DataAtom: atom.Div,
	})
	if err != nil {
		return "", "", err
	}
	for _, node := range nodes {
		root.AppendChild(node)
	}
	clean(root, base, page, web)
	var out strings.Builder
	if err := html.Render(&out, root); err != nil {
		return "", "", err
	}
	return template.HTML(out.String()), PlainText(root), nil //nolint:gosec // G203: parsed and rendered as HTML
}

// dropped are the elements an e-mail leaves out; webOnly those that give way to a link to the page.
var (
	dropped = map[atom.Atom]bool{
		atom.Script: true, atom.Style: true, atom.Template: true, atom.Noscript: true, atom.Link: true,
		atom.Meta: true, atom.Source: true, atom.Track: true,
	}
	webOnly = map[atom.Atom]bool{
		atom.Video: true, atom.Audio: true, atom.Iframe: true, atom.Object: true, atom.Embed: true, atom.Form: true,
		atom.Canvas: true, atom.Input: true, atom.Button: true, atom.Select: true, atom.Textarea: true,
		atom.Dialog: true,
	}
	// the attributes an e-mail leaves out: those of scripts, of other sources and of the editor
	droppedAttr = map[string]bool{
		"srcset": true, "sizes": true, "loading": true, "decoding": true, "fetchpriority": true,
		"contenteditable": true, "draggable": true, "tabindex": true,
	}
)

// clean makes the elements below node fit for an e-mail (see Content).
func clean(node *html.Node, base *url.URL, page, web string) {
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		switch {
		case child.Type == html.CommentNode, child.Type == html.ElementNode && dropped[child.DataAtom]:
			node.RemoveChild(child)
		case child.Type == html.ElementNode && webOnly[child.DataAtom]:
			if previous := child.PrevSibling; previous != nil && isWebLink(previous) {
				node.RemoveChild(child) // one link for the things that stand together
			} else {
				node.InsertBefore(webLink(page, web), child)
				node.RemoveChild(child)
			}
		case child.Type == html.ElementNode && child.DataAtom == atom.Picture:
			// the image the picture falls back on, alone
			for inner := child.FirstChild; inner != nil; inner = inner.NextSibling {
				if inner.Type == html.ElementNode && inner.DataAtom == atom.Img {
					child.RemoveChild(inner)
					node.InsertBefore(inner, child)
					fixAttributes(inner, base)
					break
				}
			}
			node.RemoveChild(child)
		case child.Type == html.ElementNode:
			fixAttributes(child, base)
			clean(child, base, page, web)
		}
		child = next
	}
}

// fixAttributes makes the addresses of an element full ones and leaves out what an e-mail has no use for.
func fixAttributes(node *html.Node, base *url.URL) {
	kept := node.Attr[:0]
	for _, attr := range node.Attr {
		switch {
		case droppedAttr[attr.Key], strings.HasPrefix(attr.Key, "on"), strings.HasPrefix(attr.Key, "data-"):
			continue
		case attr.Key == "href" || attr.Key == "src":
			if address, err := url.Parse(strings.TrimSpace(attr.Val)); err == nil {
				attr.Val = base.ResolveReference(address).String()
			}
		}
		kept = append(kept, attr)
	}
	node.Attr = kept
}

// webLink is the link to the page that stands for what an e-mail cannot show.
func webLink(page, web string) *html.Node {
	paragraph := &html.Node{
		Type: html.ElementNode, Data: "p", DataAtom: atom.P,
		Attr: []html.Attribute{{Key: "class", Val: "web-only"}},
	}
	anchor := &html.Node{
		Type: html.ElementNode, Data: "a", DataAtom: atom.A,
		Attr: []html.Attribute{{Key: "href", Val: page}},
	}
	anchor.AppendChild(&html.Node{Type: html.TextNode, Data: web})
	paragraph.AppendChild(anchor)
	return paragraph
}

func isWebLink(node *html.Node) bool {
	if node.Type == html.TextNode && strings.TrimSpace(node.Data) == "" && node.PrevSibling != nil {
		return isWebLink(node.PrevSibling)
	}
	if node.Type != html.ElementNode || node.DataAtom != atom.P {
		return false
	}
	for _, attr := range node.Attr {
		if attr.Key == "class" && attr.Val == "web-only" {
			return true
		}
	}
	return false
}

// ---- The plain text --------------------------------------------------------------------------------------------

// blockElements begin and end a paragraph of the text.
var blockElements = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true,
	atom.H6: true, atom.Ul: true, atom.Ol: true, atom.Blockquote: true, atom.Figure: true, atom.Figcaption: true,
	atom.Table: true, atom.Section: true, atom.Article: true, atom.Header: true, atom.Footer: true, atom.Pre: true,
	atom.Dl: true, atom.Dd: true, atom.Dt: true, atom.Aside: true, atom.Main: true, atom.Nav: true,
	atom.Details: true, atom.Summary: true, atom.Address: true,
}

// PlainText is the text of HTML as an e-mail has it in plain text: a paragraph for each block, "- " before an item of a
// list, a link with its address in brackets after its text (where that is not the address itself); images are left
// out.
func PlainText(root *html.Node) string {
	var text plain
	text.walk(root)
	return strings.TrimSpace(text.out.String()) + "\n"
}

type plain struct {
	out    strings.Builder
	line   strings.Builder // the line being written
	prefix string          // what the next line begins with ("- " for an item of a list)
	space  bool            // a space is due before the next word
	gap    int             // the line breaks due before the next text: 1 a new line, 2 a new paragraph
	lines  bool            // anything was written yet
}

func (p *plain) walk(node *html.Node) {
	switch {
	case node.Type == html.TextNode:
		p.words(node.Data)
		return
	case node.Type != html.ElementNode && node.Type != html.DocumentNode:
		return
	}
	switch node.DataAtom {
	case atom.Img, atom.Hr:
		p.space = true
		return
	case atom.Br:
		p.breakLine(1)
		return
	case atom.Li:
		p.breakLine(1)
		p.prefix = "- "
	case atom.Tr:
		p.breakLine(1)
	case atom.Td, atom.Th:
		p.space = true
	}
	block := blockElements[node.DataAtom]
	if block {
		p.breakLine(2)
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		p.walk(child)
	}
	if node.DataAtom == atom.A {
		p.linkAddress(node)
	}
	if block {
		p.breakLine(2)
	}
}

// linkAddress writes the address of a link after its text, where the text is not the address itself.
func (p *plain) linkAddress(node *html.Node) {
	var href string
	for _, attr := range node.Attr {
		if attr.Key == "href" {
			href = attr.Val
		}
	}
	if href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(href, "mailto:") {
		return
	}
	switch text := strings.Join(strings.Fields(textOf(node)), " "); text {
	case href:
	case "": // a linked image
		p.space = true
		p.words(href)
	default:
		p.space = true
		p.words("(" + href + ")")
	}
}

func textOf(node *html.Node) string {
	if node.Type == html.TextNode {
		return node.Data
	}
	var out strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		out.WriteString(textOf(child))
	}
	return out.String()
}

// words writes text, its white space as single spaces.
func (p *plain) words(text string) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		p.space = p.space || text != ""
		return
	}
	if strings.TrimLeft(text, " \t\n\r\f") != text {
		p.space = true
	}
	for _, field := range fields {
		if p.line.Len() == 0 {
			p.flushGap()
			p.line.WriteString(p.prefix)
			p.prefix = ""
		} else if p.space {
			p.line.WriteByte(' ')
		}
		p.line.WriteString(field)
		p.space = true
	}
	p.space = strings.TrimRight(text, " \t\n\r\f") != text
}

// breakLine asks for at least breaks line breaks before the next text.
func (p *plain) breakLine(breaks int) {
	if p.line.Len() > 0 {
		p.out.WriteString(p.line.String())
		p.line.Reset()
		p.lines = true
	}
	p.gap, p.space = max(p.gap, breaks), false
}

func (p *plain) flushGap() {
	if p.lines && p.gap > 0 {
		p.out.WriteString(strings.Repeat("\n", p.gap))
	}
	p.gap = 0
}
