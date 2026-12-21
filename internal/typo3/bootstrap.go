package typo3

import (
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/siteimport"
)

// The content elements of the Bootstrap Package (bk2k/bootstrap_package), which most sites of TYPO3 are built with:
// texts with an icon or a teaser, panels, quotes, lists, media, and elements made of items (an accordion, tabs, a
// timeline, groups of icons or cards, a carousel), whose items are records of tables of their own that name the
// element in their field tt_content.

// bootstrapElement converts an element of the Bootstrap Package; it is false for an element of another type.
func (p *planner) bootstrapElement(
	conv *siteimport.Converter,
	site *pageSite,
	element *Record,
	header string,
	_, _ int,
) bool {
	text := anchored(element, rte(element.Field("bodytext")), header == "", p.linked)
	switch element.Field("CType") {
	case "texticon", "textcolumn":
		conv.HTML(header + text)
	case "textteaser":
		if teaser := strings.TrimSpace(element.Field("teaser")); teaser != "" {
			text = "<p><strong>" + html.EscapeString(teaser) + "</strong></p>" + text
		}
		conv.HTML(header + text)
	case "panel":
		p.panel(conv, element, header, text)
	case "quote":
		conv.HTML(header + quoteHTML(element))
	case "listgroup":
		var items strings.Builder
		for _, line := range lines(element.Field("bodytext")) {
			items.WriteString("<li>" + html.EscapeString(line) + "</li>")
		}
		conv.HTML(header + "<ul>" + items.String() + "</ul>")
	case "external_media":
		conv.HTML(header + `<iframe src="` + html.EscapeString(element.Field("external_media_source")) + `"></iframe>`)
	case "media", "gallery", "audio":
		p.textMedia(conv, site, element, header)
	case "accordion":
		conv.HTML(header + text)
		p.accordion(conv, site, element)
	case "card_group":
		conv.HTML(header + text)
		p.addItems(conv, site, element, true)
	case "tab", "timeline", "icon_group":
		conv.HTML(header + text)
		p.addItems(conv, site, element, false)
	case "carousel", "carousel_small", "carousel_fullscreen":
		conv.HTML(header + text)
		p.carousel(conv, site, element)
	default:
		return false
	}
	return true
}

// panel converts a panel (a box around a text) into the element note, its heading the heading of the note. A panel
// with more than text stays text.
func (p *planner) panel(conv *siteimport.Converter, element *Record, header, text string) {
	inner := conv.Column()
	inner.HTML(text)
	held := inner.Elements()
	body := ""
	if len(held) == 1 {
		if textElement, ok := held[0].(yaml.MapSlice); ok && len(textElement) == 2 && textElement[0].Value == "text" {
			body, _ = textElement[1].Value.(string)
		}
	}
	if body == "" {
		conv.HTML(header + text)
		return
	}
	note := yaml.MapSlice{{Key: "type", Value: "note"}, {Key: "tone", Value: "note"}}
	if title := strings.TrimSpace(element.Field("header")); title != "" && element.Field("header_layout") != "100" {
		note = append(note, yaml.MapItem{Key: "title", Value: title})
	}
	conv.Element(append(note, yaml.MapItem{Key: "body", Value: body}))
}

// quoteHTML is a quote with its source below it, linked where it has a link.
func quoteHTML(element *Record) string {
	out := "<blockquote>" + rte(element.Field("bodytext")) + "</blockquote>"
	source := html.EscapeString(strings.TrimSpace(element.Field("quote_source")))
	if link := strings.TrimSpace(element.Field("quote_link")); source != "" && link != "" {
		source = `<a href="` + html.EscapeString(link) + `">` + source + "</a>"
	}
	if source != "" {
		out += "<p>— " + source + "</p>"
	}
	return out
}

// itemsOf are the items of an element that are shown: those of its translation, else those of its original.
func (p *planner) itemsOf(element *Record) []*Record {
	items := p.items[element.UID]
	if parent := element.Int("l18n_parent"); len(items) == 0 && parent != 0 {
		items = p.items[parent]
	}
	var out []*Record
	for _, item := range items {
		if count, _ := p.unseen(item); count == "" {
			out = append(out, item)
		}
	}
	return out
}

// addItems converts the items of an element, each its images, its heading, its text and its link: side by side as
// the element columns where there are two to four and columns is true (a group of cards), else below each other.
func (p *planner) addItems(conv *siteimport.Converter, site *pageSite, element *Record, columns bool) {
	items := p.itemsOf(element)
	if !columns || len(items) < 2 || len(items) > 4 || conv.InColumn() {
		for _, item := range items {
			p.addItem(conv, site, item)
		}
		return
	}
	var out []any
	for _, item := range items {
		column := conv.Column()
		p.addItem(column, site, item)
		out = append(out, yaml.MapSlice{{Key: "elements", Value: nonNil(column.Elements())}})
	}
	conv.Element(yaml.MapSlice{
		{Key: "type", Value: "columns"},
		{Key: "layout", Value: strings.TrimSuffix(strings.Repeat("1:", len(items)), ":")},
		{Key: "columns", Value: out},
	})
}

// addItem converts an item: its images, its heading (linked where it has a link without a label), its subheading or
// date, its text, and its link as a button where it has a label.
func (p *planner) addItem(conv *siteimport.Converter, site *pageSite, item *Record) {
	for _, element := range p.mediaElements(site, p.itemMedia(item)) {
		conv.Element(element)
	}
	link, label := strings.TrimSpace(item.Field("link")), strings.TrimSpace(item.Field("link_title"))
	var out strings.Builder
	if header := strings.TrimSpace(item.Field("header")); header != "" {
		text := html.EscapeString(header)
		if link != "" && label == "" {
			text = `<a href="` + html.EscapeString(link) + `">` + text + "</a>"
		}
		out.WriteString("<h3>" + text + "</h3>")
	}
	for _, line := range []string{item.Field("subheader"), itemDate(item.Field("date"))} {
		if line = strings.TrimSpace(line); line != "" {
			out.WriteString("<p>" + html.EscapeString(line) + "</p>")
		}
	}
	out.WriteString(rte(item.Field("bodytext")))
	conv.HTML(out.String())
	if link != "" && label != "" {
		if target := site.Target(link); target != "" {
			conv.Element(yaml.MapSlice{
				{Key: "type", Value: "button"}, {Key: "label", Value: label}, {Key: "link", Value: target},
			})
		}
	}
}

// itemMedia are the files of an item: its image, its media, its background.
func (p *planner) itemMedia(item *Record) []*Record {
	var out []*Record
	for _, field := range []string{"image", "media", "background_image"} {
		out = append(out, p.references(item, field)...)
	}
	return out
}

// itemDate is the date of an item of a timeline ("2005-05-23 00:00:00", or seconds since 1970) as a day.
func itemDate(value string) string {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds == 0 {
			return ""
		}
		return time.Unix(seconds, 0).UTC().Format("2006-01-02")
	}
	if len(value) >= len("2006-01-02") && !strings.HasPrefix(value, "0000") {
		return value[:len("2006-01-02")]
	}
	return ""
}

// accordion converts an accordion into questions and answers (the element faq): each item a question, its text the
// answer.
func (p *planner) accordion(conv *siteimport.Converter, site *pageSite, element *Record) {
	var out strings.Builder
	for _, item := range p.itemsOf(element) {
		if len(p.itemMedia(item)) > 0 {
			site.Note("an image or element in the answer to a question was not taken")
		}
		out.WriteString("<details><summary>" + html.EscapeString(strings.TrimSpace(item.Field("header"))) +
			"</summary>" + rte(item.Field("bodytext")) + "</details>")
	}
	conv.HTML(out.String())
}

// carousel converts a carousel: the headings and texts of its slides, then their images as a gallery.
func (p *planner) carousel(conv *siteimport.Converter, site *pageSite, element *Record) {
	var images []*Record
	for _, item := range p.itemsOf(element) {
		var out strings.Builder
		if header := strings.TrimSpace(item.Field("header")); header != "" {
			out.WriteString("<h3>" + html.EscapeString(header) + "</h3>")
		}
		if subheader := strings.TrimSpace(item.Field("subheader")); subheader != "" {
			out.WriteString("<p>" + html.EscapeString(subheader) + "</p>")
		}
		out.WriteString(rte(item.Field("bodytext")))
		conv.HTML(out.String())
		images = append(images, p.itemMedia(item)...)
	}
	for _, shown := range p.mediaElements(site, images) {
		conv.Element(shown)
	}
}
