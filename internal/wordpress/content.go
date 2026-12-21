package wordpress

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/siteimport"
)

// The content of a post or a page. WordPress stores what the block editor Gutenberg makes as HTML with the blocks
// marked by comments (<!-- wp:image {"id":12} --> … <!-- /wp:image -->), and what the classic editor made as HTML whose
// paragraphs are blank lines (see autop). Both are converted as HTML (see package siteimport); what WordPress writes
// besides HTML is read here: the shortcodes (see shortcodes.go) and the comments of Gutenberg, which add what the
// HTML does not hold (the blocks WordPress makes when it shows a page, such as the latest posts, and the reusable
// blocks).

// pageSite is the import as the conversion of the content of one item sees it (siteimport.Site and Expander).
type pageSite struct {
	*planner
	item   *Item
	mended map[string]string // links to anchors the pages have not → what they lead to instead (see page)
}

func (s *pageSite) Target(href string) string {
	target := s.target(href)
	if mended, ok := s.mended[target]; ok {
		return mended
	}
	return target
}

func (s *pageSite) Media(src string, id int) (string, bool) { return s.mediaRef(src, id) }

func (s *pageSite) Described(ref string) (alt, caption string) {
	if file := s.fileOfRef(ref); file != nil {
		return file.Alt, file.Caption
	}
	return "", ""
}

func (s *pageSite) Own(address string) bool      { return s.own(address) }
func (s *pageSite) IsImageLink(href string) bool { return s.isImageLink(href) }
func (s *pageSite) TitleFile(ref, title string)  { s.titleFile(ref, title) }
func (s *pageSite) Note(reason string)           { s.note(s.item, reason) }

// Expand writes the shortcodes of WordPress as HTML, and makes the paragraphs of the classic editor.
func (s *pageSite) Expand(content string) string {
	content = s.expandShortcodes(content)
	if !strings.Contains(content, "<!-- wp:") {
		content = autop(content)
	}
	return content
}

// maxDepth bounds how deep reusable blocks go inside each other (one that holds itself would go on forever).
const maxDepth = 5

// blockComment is a comment of Gutenberg: <!-- wp:name {attributes} --> opens a block, <!-- /wp:name --> closes it,
// <!-- wp:name {attributes} /--> is one that holds no HTML, which WordPress makes when it shows the page.
var blockComment = regexp.MustCompile(`^\s*(/?)wp:([a-z0-9-]+(?:/[a-z0-9-]+)?)\s*(\{.*\})?\s*(/?)\s*$`)

// Comment takes in what a comment of Gutenberg says that the HTML does not (see the top of this file).
func (s *pageSite) Comment(data string, depth int) (yaml.MapSlice, string) {
	if strings.TrimSpace(data) == "nextpage" {
		s.Note("its pages (<!--nextpage-->) are one page here")
		return nil, ""
	}
	match := blockComment.FindStringSubmatch(data)
	if match == nil || match[1] == "/" {
		return nil, ""
	}
	name, selfClosing := match[2], match[4] == "/"
	var attrs map[string]any
	if match[3] != "" {
		_ = json.Unmarshal([]byte(match[3]), &attrs)
	}
	switch {
	case name == "block": // a reusable block (the post type wp_block), where it is used
		ref, _ := attrs["ref"].(float64)
		block := s.byID[int(ref)]
		if block == nil || depth >= maxDepth {
			s.Note("a reusable block that is not in the export was not taken")
			return nil, ""
		}
		return nil, block.Content
	case name == "latest-posts" || name == "query":
		limit := 5
		if n, ok := attrs["postsToShow"].(float64); ok && n >= 1 && n <= 50 {
			limit = int(n)
		}
		if query, ok := attrs["query"].(map[string]any); ok {
			if n, ok := query["perPage"].(float64); ok && n >= 1 && n <= 50 {
				limit = int(n)
			}
		}
		return yaml.MapSlice{
			{Key: "type", Value: "article-list"},
			{Key: "source", Value: "/" + s.opts.Posts},
			{Key: "limit", Value: limit},
			{Key: "layout", Value: "list"},
		}, ""
	case name == "html" && !selfClosing:
		s.Note("custom HTML was taken as text: check it")
	case strings.Contains(name, "/") && !strings.HasPrefix(name, "core/"):
		s.Note("the block " + name + " of a plugin was taken as far as its HTML goes")
	case selfClosing && !harmless[name]:
		s.Note("the block " + name + ", which WordPress makes when it shows the page, was not taken")
	}
	return nil, ""
}

// harmless are the blocks without HTML of their own whose loss changes nothing that matters.
var harmless = map[string]bool{"spacer": true, "more": true, "nextpage": true, "separator": true}

// The conversion asks the import through these.
var (
	_ siteimport.Site     = (*pageSite)(nil)
	_ siteimport.Expander = (*pageSite)(nil)
)
