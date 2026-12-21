// Package siteimport holds what the imports of a site from another CMS have in common (WordPress, TYPO3): the plan of
// an import (the pages, the files, the navigation, and what was not taken), and the conversion of the HTML those
// systems keep their texts in into the running text and the content elements of Camus.
//
// An import of a system plans its pages and files from what it reads (see the packages wordpress and typo3), and
// converts the HTML of each of them here. What only the import knows (where a link to the old site leads, which file
// of the import an image shows) the conversion asks it through Site.
package siteimport

import (
	"github.com/goccy/go-yaml"
)

// Site is what the conversion of the HTML of one item (a post, a content element) asks the import it serves.
type Site interface {
	// Target is what a link to href leads to in Camus: a reference ("ref:/about"), an address, an anchor ("#name");
	// "" where Camus takes no link (the link becomes its text).
	Target(href string) string
	// Media is the reference to the file of the import that an image, a video, an audio or a document shows, by its
	// address and the ID the HTML gives its file (0: none); ok is false for a file of another site and one that could
	// not be fetched.
	Media(src string, id int) (ref string, ok bool)
	// Described are the description and the caption a file of the import has of its own, which an element that shows
	// it takes where it has none (an element repeats neither).
	Described(ref string) (alt, caption string)
	// Own says whether an address is one of the old site.
	Own(address string) bool
	// IsImageLink says whether a link around an image leads to the image itself (a size of it, its page, its file): a
	// theme of Camus shows the image large without it.
	IsImageLink(href string) bool
	// TitleFile gives a document the title a link to it shows, where it has none of its own.
	TitleFile(ref, title string)
	// Note names something of the item that was not taken, or not as it was.
	Note(reason string)
}

// Expander is what a Site implements whose HTML holds more than HTML.
type Expander interface {
	// Expand prepares the HTML before it is read (WordPress: its shortcodes, and the paragraphs of its classic editor).
	Expand(content string) string
	// Comment reads a comment in the HTML (WordPress: the blocks of Gutenberg), at a depth of content inside content:
	// a content element in its place, or HTML that stands there (a reusable block); neither for one that says nothing.
	Comment(data string, depth int) (element yaml.MapSlice, content string)
}

// Converter converts the content of one item: HTML, running text and content elements, in their order. The running
// text up to the first element is the text of the page (body), what follows it its content elements (see Fields).
type Converter struct {
	conv *converter
}

// NewConverter begins the conversion of an item of site.
func NewConverter(site Site) *Converter {
	return &Converter{conv: &converter{site: site, budget: &budget{}}}
}

// Convert converts the HTML of an item: the running text up to the first content element, and the elements.
func Convert(content string, site Site) (body string, elements []any) {
	converting := NewConverter(site)
	converting.HTML(content)
	return converting.Fields()
}

// Column begins the conversion of a column of an element columns: what it holds is converted the same way, but
// columns inside it are put below each other (Camus puts no columns into columns).
func (c *Converter) Column() *Converter {
	return &Converter{conv: &converter{site: c.conv.site, depth: c.conv.depth, column: true, budget: c.conv.budget}}
}

// Insert says whether content from elsewhere (a content element of TYPO3 that another one shows) may still go into the
// item, and counts it; it names the item where not (see budget).
func (c *Converter) Insert() bool {
	return c.conv.insert()
}

// InColumn says whether this converts a column (see Column).
func (c *Converter) InColumn() bool { return c.conv.column }

// HTML adds what HTML holds.
func (c *Converter) HTML(content string) {
	c.conv.convert(content)
}

// Text adds a block of running text, written in the block syntax already (see Escape).
func (c *Converter) Text(block string) {
	c.conv.flush()
	c.conv.addText(block)
}

// Element adds a content element.
func (c *Converter) Element(element yaml.MapSlice) {
	c.conv.flush()
	c.conv.addElement(element)
}

// Fields are the running text up to the first content element (the text of the page) and the elements after it,
// text in a row a text element.
func (c *Converter) Fields() (body string, elements []any) {
	c.conv.flush()
	c.conv.flushFAQ()
	return c.conv.fields()
}

// Elements are all that was added as content elements, text in a row a text element: what a column holds.
func (c *Converter) Elements() []any {
	c.conv.flush()
	c.conv.flushFAQ()
	return c.conv.columnElements()
}
