package siteimport

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/camus-cms/camus/internal/theme"
)

// The content of an item, from HTML to running text and content elements. The HTML says what a block shows; the
// classes WordPress gives the blocks of its editor Gutenberg say which block it is (wp-block-gallery,
// wp-block-buttons), the HTML of WordPress being the most common there is; what a system writes besides HTML (the
// comments of Gutenberg, the shortcodes of WordPress) its Site reads (see Expander).
//
// The result is a list of parts: blocks of running text and content elements, in their order. Text in a row is one
// text; the first becomes the text of the page (body), what follows the content elements of the page (see
// converter.fields).

// part is a block of running text or a content element.
type part struct {
	text    string
	element yaml.MapSlice
}

// converter converts the content of one item.
type converter struct {
	site    Site
	parts   []part
	flowing []*html.Node // inline nodes outside a paragraph, not written yet: they make one (see flush)
	faq     []string     // the questions and answers of the <details> in a row, not yet an element (see flushFAQ)
	depth   int          // of content inside content (a reusable block of WordPress)
	column  bool         // converting a column: columns inside it are put below each other
	budget  *budget      // of the item, shared by the converters of its parts
}

// Limits of what one item is made of: HTML converted, and content taken in from elsewhere (a reusable block of
// WordPress, a content element of TYPO3 that shows others). One that inserts itself a few times, five deep, made
// millions of conversions of a kilobyte: a reusable block ten times, 212 MB from 1 KB of export, twenty times 7 GB.
// Variables, for the tests.
var (
	maxConverted = 16 << 20
	maxInserts   = 1000
)

// budget is what the converters of one item have converted and inserted so far.
type budget struct {
	converted, inserts int
}

// insert counts content taken in from elsewhere, and names the item when it is once too many.
func (c *converter) insert() bool {
	if c.budget.inserts++; c.budget.inserts <= maxInserts {
		return true
	}
	c.note("content inserted from elsewhere more than " + strconv.Itoa(maxInserts) + " times was not taken")
	return false
}

// convert converts HTML, as its Site prepares it (see Expander); HTML beyond the limit of an item is left out.
func (c *converter) convert(content string) {
	left := maxConverted - c.budget.converted
	if len(content) > left {
		c.note("its content is larger than " + strconv.Itoa(maxConverted>>20) + " MB: the rest was left out")
		if left <= 0 {
			return
		}
		content = content[:left]
	}
	c.budget.converted += len(content)
	if expander, ok := c.site.(Expander); ok {
		content = expander.Expand(content)
	}
	context := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(content), context)
	if err != nil { // the parser of HTML takes anything; this does not happen
		c.note("its content cannot be read")
		return
	}
	c.flow(nodes)
	c.flush()
	c.flushFAQ()
}

// fields are the text and the content elements of the parts: the running text up to the first element is the text
// of the page, what follows the elements, text in a row a text element.
func (c *converter) fields() (body string, elements []any) {
	var texts []string
	started := false
	for _, piece := range c.parts {
		if piece.element == nil {
			texts = append(texts, piece.text)
			continue
		}
		if !started {
			body = strings.Join(texts, "\n\n")
		} else if len(texts) > 0 {
			elements = append(elements, textElement(texts))
		}
		texts, started = nil, true
		elements = append(elements, piece.element)
	}
	if !started {
		return strings.Join(texts, "\n\n"), nil
	}
	if len(texts) > 0 {
		elements = append(elements, textElement(texts))
	}
	return body, elements
}

// columnElements are the parts as content elements, text in a row a text element: what a column holds.
func (c *converter) columnElements() []any {
	var out []any
	var texts []string
	for _, piece := range c.parts {
		if piece.element == nil {
			texts = append(texts, piece.text)
			continue
		}
		if len(texts) > 0 {
			out = append(out, textElement(texts))
			texts = nil
		}
		out = append(out, piece.element)
	}
	if len(texts) > 0 {
		out = append(out, textElement(texts))
	}
	return out
}

func textElement(texts []string) yaml.MapSlice {
	return yaml.MapSlice{{Key: "type", Value: "text"}, {Key: "body", Value: strings.Join(texts, "\n\n")}}
}

// sub is a converter for a part of the content (a column, the answer of a question) that writes into parts of its own.
func (c *converter) sub() *converter {
	return &converter{site: c.site, depth: c.depth, column: c.column, budget: c.budget}
}

func (c *converter) addText(block string) {
	if strings.TrimSpace(block) == "" {
		return
	}
	c.flushFAQ()
	c.parts = append(c.parts, part{text: block})
}

func (c *converter) addElement(element yaml.MapSlice) {
	c.flushFAQ()
	c.parts = append(c.parts, part{element: element})
}

// flush writes the inline nodes gathered outside a paragraph as one.
func (c *converter) flush() {
	nodes := c.flowing
	c.flowing = nil
	if len(nodes) > 0 {
		c.lines(nodes, "")
	}
}

// flow converts nodes at the level of blocks.
func (c *converter) flow(nodes []*html.Node) {
	for _, node := range nodes {
		switch node.Type {
		case html.CommentNode:
			c.comment(node.Data)
		case html.TextNode:
			if strings.TrimSpace(node.Data) != "" || len(c.flowing) > 0 {
				c.flowing = append(c.flowing, node)
			}
		case html.ElementNode:
			if !isBlock(node) && !holdsMedia(node) {
				c.flowing = append(c.flowing, node)
				continue
			}
			c.flush()
			c.block(node)
		}
	}
}

// blockAtoms are the elements of HTML that stand as blocks of their own; the others go into a line of text.
var blockAtoms = map[atom.Atom]bool{
	atom.P: true, atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true,
	atom.Ul: true, atom.Ol: true, atom.Blockquote: true, atom.Figure: true, atom.Table: true, atom.Pre: true,
	atom.Hr: true, atom.Details: true, atom.Div: true, atom.Section: true, atom.Article: true, atom.Header: true,
	atom.Footer: true, atom.Main: true, atom.Aside: true, atom.Nav: true, atom.Center: true, atom.Dl: true,
	atom.Address: true, atom.Form: true, atom.Fieldset: true, atom.Iframe: true, atom.Video: true, atom.Audio: true,
	atom.Img: true, atom.Object: true, atom.Embed: true, atom.Script: true, atom.Style: true, atom.Noscript: true,
	atom.Template: true, atom.Svg: true, atom.Canvas: true, atom.Figcaption: true, atom.Li: true, atom.Summary: true,
	atom.Picture: true,
}

func isBlock(node *html.Node) bool { return node.Type == html.ElementNode && blockAtoms[node.DataAtom] }

// mediaAtoms are what a line of text cannot hold: they become content elements of their own (see media).
var mediaAtoms = map[atom.Atom]bool{
	atom.Img: true, atom.Iframe: true, atom.Video: true, atom.Audio: true, atom.Picture: true,
}

// holdsMedia says whether node is an image, a video, an audio or a frame, or holds one.
func holdsMedia(node *html.Node) bool {
	if node.Type != html.ElementNode {
		return false
	}
	if mediaAtoms[node.DataAtom] {
		return true
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if holdsMedia(child) {
			return true
		}
	}
	return false
}

// block converts an element at the level of blocks.
func (c *converter) block(node *html.Node) {
	switch node.DataAtom {
	case atom.P, atom.Address:
		c.lines(children(node), blockAttrs(node))
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		c.mediaIn(children(node), "a heading")
		c.addText(c.heading(node))
	case atom.Ul, atom.Ol:
		c.addText(c.list(node))
	case atom.Blockquote:
		c.mediaIn(children(node), "a quote")
		c.addText(c.quote(node))
	case atom.Figure:
		c.figure(node)
	case atom.Table:
		c.addText(c.table(node, ""))
	case atom.Pre:
		code := hasClass(node, "wp-block-code") || firstChild(node, atom.Code) != nil
		if code && indented.MatchString(rawText(node)) {
			c.note("a block of code lost its indentation")
		}
		c.addText(c.preformatted(node, code))
	case atom.Hr:
		look := "line"
		if hasClass(node, "is-style-dots") {
			look = "dots"
		}
		c.addElement(yaml.MapSlice{{Key: "type", Value: "divider"}, {Key: "look", Value: look}})
	case atom.Details:
		c.details(node)
	case atom.Dl:
		c.definitions(node)
	case atom.Img, atom.Picture, atom.Iframe, atom.Video, atom.Audio:
		c.media(node, "")
	case atom.Form, atom.Fieldset:
		c.note("a form was not taken: build it again as a page of the type Form")
	case atom.Object, atom.Embed, atom.Canvas, atom.Svg:
		c.note("an embedded object (" + node.Data + ") was not taken")
	case atom.Script, atom.Style, atom.Noscript, atom.Template:
		if node.DataAtom == atom.Script {
			c.note("a script was not taken")
		}
	case atom.Li, atom.Summary, atom.Figcaption: // outside the element they belong to
		c.lines(children(node), "")
	default:
		c.division(node)
	}
}

// division converts a <div> (and its kin) by the block of Gutenberg it is; one that is none passes on what it holds.
func (c *converter) division(node *html.Node) {
	switch {
	case hasClass(node, "wp-block-buttons", "wp-block-button"):
		c.buttons(node)
	case hasClass(node, "wp-block-columns"):
		c.columns(node)
	case hasClass(node, "wp-block-media-text"):
		c.mediaText(node)
	case hasClass(node, "wp-block-file"):
		c.file(node)
	case hasClass(node, "wp-block-spacer"):
	case hasClass(node, "wp-block-cover"):
		for _, img := range findAll(node, atom.Img) {
			if hasClass(img, "wp-block-cover__image-background") {
				c.media(img, "")
			}
		}
		for _, inner := range findAll(node, atom.Div) {
			if hasClass(inner, "wp-block-cover__inner-container") {
				c.flow(children(inner))
				return
			}
		}
	case hasClass(node, "wp-block-embed__wrapper"):
		c.flow(children(node))
	default:
		c.flow(children(node))
	}
}

// lines converts the content of a paragraph: its text, and the images and videos in it, each a content element of its
// own, in their order (the classic editor puts images into paragraphs). A paragraph that is nothing but the address of
// a video on YouTube or Vimeo is the video, as WordPress shows it. attrs are those of the block ("#name .center", see
// blockAttrs); the anchor goes to the first text only.
func (c *converter) lines(nodes []*html.Node, attrs string) {
	var run []*html.Node
	write := func() {
		if len(run) == 0 {
			return
		}
		if text := strings.TrimSpace(textFromNodes(run)); theme.VideoLink(text) != "" && !strings.Contains(text, " ") {
			c.addElement(yaml.MapSlice{{Key: "type", Value: "embed"}, {Key: "url", Value: theme.VideoLink(text)}})
			run = nil
			return
		}
		text := c.line(run, true, paragraph)
		if text != "" && attrs != "" {
			text += " {" + attrs + "}"
			if _, style, ok := strings.Cut(attrs, " "); ok {
				attrs = style
			} else if strings.HasPrefix(attrs, "#") {
				attrs = ""
			}
		}
		c.addText(text)
		run = nil
	}
	var split func(nodes []*html.Node)
	split = func(nodes []*html.Node) {
		for _, node := range nodes {
			switch {
			case node.Type == html.ElementNode && mediaAtoms[node.DataAtom]:
				write()
				c.media(node, "")
			case node.Type == html.ElementNode && node.DataAtom == atom.A && holdsMedia(node):
				write()
				c.linkedMedia(node)
			case node.Type == html.ElementNode && holdsMedia(node):
				// a mark or a span around an image: what it holds, without it
				split(children(node))
			case node.Type == html.ElementNode && isBlock(node):
				write()
				c.block(node)
			default:
				run = append(run, node)
			}
		}
	}
	split(nodes)
	write()
}

// linkedMedia converts a link around an image: the image, as an image links to itself in a theme of Camus where it
// does. A link to somewhere else than the image is lost, and named.
func (c *converter) linkedMedia(link *html.Node) {
	href := addressOf(link, "href")
	images := findAll(link, atom.Img)
	if len(images) == 1 && !c.site.IsImageLink(href) {
		c.note("the link of an image was not taken (" + href + ")")
	}
	for _, child := range children(link) {
		if holdsMedia(child) {
			c.lines([]*html.Node{child}, "")
		}
	}
}

// mediaIn names images and videos inside a block that holds none (a heading, a list, a quote): they are left out.
func (c *converter) mediaIn(nodes []*html.Node, where string) {
	for _, node := range nodes {
		if holdsMedia(node) {
			c.note("an image or video in " + where + " was not taken")
			return
		}
	}
}

// media converts an image, a video, an audio or a frame into a content element; caption is the caption the block
// around it gives it.
func (c *converter) media(node *html.Node, caption string) {
	switch node.DataAtom {
	case atom.Picture:
		if img := firstDescendant(node, atom.Img); img != nil {
			c.image(img, caption)
		}
	case atom.Img:
		c.image(node, caption)
	case atom.Iframe:
		src := addressOf(node, "src")
		if link := theme.VideoLink(src); link != "" {
			c.addElement(embedElement(link, caption))
			return
		}
		c.external(src, "", "a frame"+ofHost(src))
	case atom.Video:
		c.video(node, caption)
	case atom.Audio:
		src := mediaSource(node)
		ref, ok := c.site.Media(src, 0)
		if !ok {
			c.external(src, "", "an audio"+ofHost(src))
			return
		}
		c.addText("[" + escape(FileTitle(src), false) + "](" + ref + ")")
		c.note("an audio became a link to its file: Camus plays audio in episodes of a podcast only")
	}
}

// image converts an image into the element image: its file, and the description and caption where they differ from
// those of the file (which the element takes when it has none of its own).
func (c *converter) image(img *html.Node, caption string) {
	src := imageSource(img)
	ref, ok := c.site.Media(src, mediaID(img))
	alt, _ := attr(img, "alt")
	alt = strings.TrimSpace(collapse(alt))
	if !ok {
		c.externalImage(src, alt)
		return
	}
	element := yaml.MapSlice{{Key: "type", Value: "image"}, {Key: "image", Value: ref}}
	fileAlt, fileCaption := c.site.Described(ref)
	if alt != "" && alt != fileAlt {
		element = append(element, yaml.MapItem{Key: "alt", Value: alt})
	}
	if caption != "" && caption != fileCaption {
		element = append(element, yaml.MapItem{Key: "caption", Value: caption})
	}
	c.addElement(element)
}

// externalImage writes an image of another site (or one that could not be fetched) as a link to it: Camus shows the
// images it holds.
func (c *converter) externalImage(src, alt string) {
	if src == "" {
		return
	}
	if strings.HasPrefix(src, "data:") {
		c.note("an image written into the page (data:) was not taken")
		return
	}
	subject := "an image" + ofHost(src)
	if c.site.Own(src) {
		subject = "an image that could not be fetched (" + src + ")"
	}
	c.external(src, alt, subject)
}

// external writes a link to an address in place of what it shows (named by text, else by the name of its file), and
// notes what became of it (subject: "a frame of example.org"). The UI translates these notes (view-sites.js).
func (c *converter) external(src, text, subject string) {
	target := c.target(src)
	if target == "" {
		c.note(subject + " was not taken")
		return
	}
	if text == "" {
		text = FileTitle(src)
	}
	c.addText("[" + escape(text, false) + "](" + target + ")")
	if c.site.Own(src) {
		c.note(subject + " became a link to its old address")
	} else {
		c.note(subject + " became a link to it")
	}
}

// video converts a <video> into the element video, or a video of YouTube or Vimeo into the element embed.
func (c *converter) video(node *html.Node, caption string) {
	src := mediaSource(node)
	if link := theme.VideoLink(src); link != "" {
		c.addElement(embedElement(link, caption))
		return
	}
	ref, ok := c.site.Media(src, 0)
	if !ok {
		c.external(src, "", "a video"+ofHost(src))
		return
	}
	element := yaml.MapSlice{{Key: "type", Value: "video"}, {Key: "video", Value: ref}}
	if poster, _ := attr(node, "poster"); poster != "" {
		if posterRef, ok := c.site.Media(poster, 0); ok {
			element = append(element, yaml.MapItem{Key: "poster", Value: posterRef})
		}
	}
	if caption != "" {
		element = append(element, yaml.MapItem{Key: "caption", Value: caption})
	}
	c.addElement(element)
}

func embedElement(link, caption string) yaml.MapSlice {
	element := yaml.MapSlice{{Key: "type", Value: "embed"}, {Key: "url", Value: link}}
	if caption != "" {
		element = append(element, yaml.MapItem{Key: "caption", Value: caption})
	}
	return element
}

// figure converts a <figure>: an image, a gallery, an embedded video, a table or a quote of Gutenberg, with its
// caption.
func (c *converter) figure(node *html.Node) {
	caption := ""
	if figcaption := firstChild(node, atom.Figcaption); figcaption != nil {
		caption = textOf(figcaption)
	}
	switch {
	case hasClass(node, "wp-block-gallery", "gallery"):
		c.gallery(node, caption)
	case hasClass(node, "wp-block-embed"):
		url := ""
		if wrapper := firstChild(node, atom.Div); wrapper != nil {
			url = textOf(wrapper)
		}
		if url == "" {
			if iframe := firstDescendant(node, atom.Iframe); iframe != nil {
				url = addressOf(iframe, "src")
			}
		}
		if link := theme.VideoLink(url); link != "" {
			c.addElement(embedElement(link, caption))
			return
		}
		subject := "an embedded post" + ofHost(url)
		if provider := classWith(node, "is-provider-"); provider != "" {
			subject = "an embedded post of " + provider
		}
		c.external(url, "", subject)
	case hasClass(node, "wp-block-table") || firstChild(node, atom.Table) != nil:
		if table := firstDescendant(node, atom.Table); table != nil {
			c.addText(c.table(table, escape(caption, false)))
		}
	case hasClass(node, "wp-block-pullquote") || firstChild(node, atom.Blockquote) != nil:
		c.addText(c.quote(node))
	case firstDescendant(node, atom.Video) != nil:
		c.video(firstDescendant(node, atom.Video), caption)
	case firstDescendant(node, atom.Audio) != nil:
		c.media(firstDescendant(node, atom.Audio), caption)
	case firstDescendant(node, atom.Iframe) != nil:
		c.media(firstDescendant(node, atom.Iframe), caption)
	case firstDescendant(node, atom.Img) != nil:
		images := findAll(node, atom.Img)
		if len(images) > 1 {
			c.gallery(node, caption)
			return
		}
		if link := firstChild(node, atom.A); link != nil {
			href := addressOf(link, "href")
			if !c.site.IsImageLink(href) {
				c.note("the link of an image was not taken (" + href + ")")
			}
		}
		c.image(images[0], caption)
	default:
		for _, child := range children(node) {
			if child.Type == html.ElementNode && child.DataAtom == atom.Figcaption {
				continue
			}
			c.flow([]*html.Node{child})
		}
		c.flush()
		if caption != "" {
			c.addText(paragraph(escape(caption, false)))
		}
	}
}

// gallery converts a gallery into the element gallery (or image, when it holds one image): the images in the HTML, or
// those of the shortcode [gallery] (see expandShortcodes). Its caption goes below it, as a paragraph.
func (c *converter) gallery(node *html.Node, caption string) {
	var refs []any
	if ids, ok := attr(node, "data-camus-ids"); ok {
		for _, id := range strings.Split(ids, ",") {
			n, _ := strconv.Atoi(strings.TrimSpace(id))
			if ref, ok := c.site.Media("", n); ok {
				refs = append(refs, ref)
			}
		}
	} else {
		for _, img := range findAll(node, atom.Img) {
			src := imageSource(img)
			if ref, ok := c.site.Media(src, mediaID(img)); ok {
				refs = append(refs, ref)
			} else {
				alt, _ := attr(img, "alt")
				c.externalImage(src, strings.TrimSpace(alt))
			}
		}
	}
	switch len(refs) {
	case 0:
	case 1:
		c.addElement(yaml.MapSlice{{Key: "type", Value: "image"}, {Key: "image", Value: refs[0]}})
	default:
		if len(refs) > 100 {
			c.note("a gallery of " + strconv.Itoa(len(refs)) + " images keeps its first 100")
			refs = refs[:100]
		}
		c.addElement(yaml.MapSlice{{Key: "type", Value: "gallery"}, {Key: "images", Value: refs}})
	}
	if caption != "" {
		c.addText(paragraph(escape(caption, false)))
	}
}

// buttons converts the buttons of Gutenberg, each into the element button.
func (c *converter) buttons(node *html.Node) {
	center := hasClass(node, "is-content-justification-center")
	for _, link := range findAll(node, atom.A) {
		label := textOf(link)
		href := addressOf(link, "href")
		target := c.target(href)
		if label == "" || target == "" {
			continue
		}
		element := yaml.MapSlice{
			{Key: "type", Value: "button"}, {Key: "label", Value: label}, {Key: "link", Value: target},
		}
		if parent := link.Parent; parent != nil && (hasClass(parent, "is-style-outline") ||
			hasClass(link, "is-style-outline")) {
			element = append(element, yaml.MapItem{Key: "look", Value: "outline"})
		}
		if center {
			element = append(element, yaml.MapItem{Key: "center", Value: true})
		}
		c.addElement(element)
	}
}

// columns converts the columns of Gutenberg into the element columns, with the arrangement nearest to their widths.
// Columns inside a column, more than four or fewer than two are put below each other.
func (c *converter) columns(node *html.Node) {
	var columns []*html.Node
	for _, child := range children(node) {
		if child.Type == html.ElementNode && hasClass(child, "wp-block-column") {
			columns = append(columns, child)
		}
	}
	if c.column || len(columns) < 2 || len(columns) > 4 {
		c.flow(children(node))
		return
	}
	var widths []float64
	var list []any
	for _, column := range columns {
		widths = append(widths, flexBasis(column))
		inner := c.sub()
		inner.column = true
		inner.flow(children(column))
		inner.flush()
		inner.flushFAQ()
		elements := inner.columnElements()
		if elements == nil {
			elements = []any{}
		}
		list = append(list, yaml.MapSlice{{Key: "elements", Value: elements}})
	}
	c.addElement(yaml.MapSlice{
		{Key: "type", Value: "columns"},
		{Key: "layout", Value: arrangement(widths)},
		{Key: "columns", Value: list},
	})
}

var flexBasisValue = regexp.MustCompile(`flex-basis:\s*([0-9.]+)%`)

// flexBasis is the width Gutenberg gave a column, in percent (0: none).
func flexBasis(column *html.Node) float64 {
	style, _ := attr(column, "style")
	if match := flexBasisValue.FindStringSubmatch(style); match != nil {
		width, _ := strconv.ParseFloat(match[1], 64)
		return width
	}
	return 0
}

// arrangement is the arrangement of the element columns nearest to the widths of columns ("1:1" where they have none).
func arrangement(widths []float64) string {
	near := func(width, want float64) bool { return width > want-8 && width < want+8 }
	switch len(widths) {
	case 2:
		switch {
		case near(widths[0], 66.7):
			return "2:1"
		case near(widths[1], 66.7):
			return "1:2"
		case near(widths[0], 75):
			return "3:1"
		case near(widths[1], 75):
			return "1:3"
		}
		return "1:1"
	case 3:
		if near(widths[1], 50) {
			return "1:2:1"
		}
		return "1:1:1"
	}
	return "1:1:1:1"
}

// mediaText converts the block "media and text" into two columns: the image and the text, side by side as in
// WordPress.
func (c *converter) mediaText(node *html.Node) {
	image, text := c.sub(), c.sub()
	image.column, text.column = true, true
	for _, child := range children(node) {
		switch {
		case child.Type != html.ElementNode:
		case hasClass(child, "wp-block-media-text__media"):
			image.flow([]*html.Node{child})
		case hasClass(child, "wp-block-media-text__content"):
			text.flow(children(child))
		}
	}
	image.flush()
	text.flush()
	text.flushFAQ()
	columns := []any{
		yaml.MapSlice{{Key: "elements", Value: nonNil(image.columnElements())}},
		yaml.MapSlice{{Key: "elements", Value: nonNil(text.columnElements())}},
	}
	if hasClass(node, "has-media-on-the-right") {
		columns[0], columns[1] = columns[1], columns[0]
	}
	c.addElement(yaml.MapSlice{
		{Key: "type", Value: "columns"}, {Key: "layout", Value: "1:1"}, {Key: "columns", Value: columns},
	})
}

func nonNil(list []any) []any {
	if list == nil {
		return []any{}
	}
	return list
}

// file converts the block "file" into the element downloads.
func (c *converter) file(node *html.Node) {
	for _, link := range findAll(node, atom.A) {
		if hasClass(link, "wp-block-file__button") {
			continue
		}
		href := addressOf(link, "href")
		ref, ok := c.site.Media(href, 0)
		if !ok {
			c.external(href, "", "a file"+ofHost(href))
			return
		}
		c.site.TitleFile(ref, textOf(link))
		c.addElement(yaml.MapSlice{{Key: "type", Value: "downloads"}, {Key: "files", Value: []any{ref}}})
		return
	}
}

// details converts a <details>: its summary a question, the rest the answer. Questions in a row become one element
// faq (see flushFAQ).
func (c *converter) details(node *html.Node) {
	question := ""
	answer := c.sub()
	for _, child := range children(node) {
		if child.Type == html.ElementNode && child.DataAtom == atom.Summary {
			question = c.line(children(child), false, func(s string) string { return s })
			continue
		}
		answer.flow([]*html.Node{child})
	}
	answer.flush()
	answer.flushFAQ()
	if question == "" {
		c.parts = append(c.parts, answer.parts...)
		return
	}
	c.faq = append(c.faq, "## "+question)
	for _, p := range answer.parts {
		if p.element != nil {
			c.note("an image or element in the answer to a question was not taken")
			continue
		}
		c.faq = append(c.faq, p.text)
	}
}

// flushFAQ makes the questions gathered into an element faq.
func (c *converter) flushFAQ() {
	if len(c.faq) == 0 {
		return
	}
	body := strings.Join(c.faq, "\n\n")
	c.faq = nil
	c.parts = append(c.parts, part{element: yaml.MapSlice{{Key: "type", Value: "faq"}, {Key: "body", Value: body}}})
}

// definitions converts a list of definitions: each term in bold, followed by what it means.
func (c *converter) definitions(node *html.Node) {
	for _, child := range children(node) {
		if child.Type != html.ElementNode {
			continue
		}
		text := c.line(children(child), true, paragraph)
		if text == "" {
			continue
		}
		if child.DataAtom == atom.Dt && !strings.Contains(text, "**") {
			text = "**" + text + "**"
			if !checked(text, textOf(child)) {
				text = strings.Trim(text, "*")
			}
		}
		c.addText(text)
	}
}

// comment takes in what a comment says, as the Site reads it (see Expander): a content element, or content that
// stands in its place.
func (c *converter) comment(data string) {
	expander, ok := c.site.(Expander)
	if !ok {
		return
	}
	element, content := expander.Comment(data, c.depth)
	switch {
	case element != nil:
		c.flush()
		c.addElement(element)
	case content != "" && c.insert():
		c.flush()
		inner := c.sub()
		inner.depth = c.depth + 1
		inner.convert(content)
		c.parts = append(c.parts, inner.parts...)
	}
}

// note names something of the item that was not taken, or not as it was.
func (c *converter) note(reason string) {
	c.site.Note(reason)
}

// target is what a link to href leads to in Camus (see Site.Target).
func (c *converter) target(href string) string {
	return c.site.Target(href)
}

// imageSource is the address of the file of an image: its src, or the address a script loads it from where the src
// is a placeholder (data-src of lazy loading, data-orig-file of Jetpack).
func imageSource(img *html.Node) string {
	src := addressOf(img, "src")
	for _, name := range []string{"data-orig-file", "data-src", "data-lazy-src"} {
		if value := addressOf(img, name); value != "" && (src == "" || strings.HasPrefix(src, "data:") ||
			name == "data-orig-file") {
			return value
		}
	}
	return src
}

// mediaID is the ID the HTML gives the file of an image: by the class WordPress gives it (wp-image-12), the ID a
// gallery of WordPress gives it (data-id), or the one the editor of TYPO3 gives it (data-htmlarea-file-uid); 0 for
// none.
func mediaID(img *html.Node) int {
	value := classWith(img, "wp-image-")
	for _, name := range []string{"data-id", "data-htmlarea-file-uid"} {
		if value == "" {
			value, _ = attr(img, name)
		}
	}
	id, _ := strconv.Atoi(strings.TrimSpace(value))
	return id
}

// mediaSource is the address of the file of a video or an audio: its src, else that of its first <source>.
func mediaSource(node *html.Node) string {
	if src := addressOf(node, "src"); src != "" {
		return src
	}
	if source := firstDescendant(node, atom.Source); source != nil {
		return addressOf(source, "src")
	}
	return ""
}

// addressOf is the address in an attribute (href, src) as it is meant. Old sites hold their HTML now and then with the
// quotes of its attributes escaped, src=\"https://…\", left by a plugin that copied it, which a browser reads as part
// of the address: the address without them.
func addressOf(node *html.Node, name string) string {
	value, _ := attr(node, name)
	return strings.Trim(strings.TrimSpace(value), `\"'`)
}

// indented is a line that begins with spaces or a tab.
var indented = regexp.MustCompile(`(?m)^[ \t]+\S`)

// rawText is the text in node as it stands, its spaces and lines kept.
func rawText(node *html.Node) string {
	var out strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			out.WriteString(n.Data)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return out.String()
}

// textFromNodes is the text the nodes say.
func textFromNodes(nodes []*html.Node) string {
	var out []string
	for _, node := range nodes {
		if node.Type == html.TextNode {
			out = append(out, collapse(node.Data))
		} else {
			out = append(out, textOf(node))
		}
	}
	return strings.Join(out, "")
}

func firstChild(node *html.Node, want atom.Atom) *html.Node {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode && child.DataAtom == want {
			return child
		}
	}
	return nil
}

func firstDescendant(node *html.Node, want atom.Atom) *html.Node {
	if found := findAll(node, want); len(found) > 0 {
		return found[0]
	}
	return nil
}

// findAll are the elements of a kind below node, in their order.
func findAll(node *html.Node, want atom.Atom) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.ElementNode && child.DataAtom == want {
				out = append(out, child)
			}
			walk(child)
		}
	}
	walk(node)
	return out
}
