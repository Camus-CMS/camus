// Package wordpress takes a site from WordPress into Camus. It reads what WordPress exports (ReadWXR: the export file
// of its menu Tools → Export, in the format WXR), or asks a site that is still online through its REST API (ReadREST,
// see rest.go), and plans the pages, files, navigation and redirects of a site from it (Convert): posts become
// articles, pages pages in the folders of their parents, attachments files with their descriptions, and the blocks of
// Gutenberg, the HTML of the classic editor and the shortcodes in it running text in the block syntax of Camus and
// content elements (the HTML through package siteimport, which the import from TYPO3 shares). What it cannot take, it
// names (Plan.Notes).
//
// The package writes nothing and fetches no file: the editorial API carries a plan out (internal/admin,
// wordpress_api.go), fetching the files from the archive uploaded with the export or from their addresses, and then
// asks for the pages again with the files it could not get (Options.Missing), so that no page points at a file that is
// not there.
package wordpress

import (
	"bufio"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html/charset"

	"github.com/camus-cms/camus/internal/siteimport"
)

// Export is what an export of WordPress holds.
type Export struct {
	Title       string
	Description string            // the tagline of the site
	Link        string            // its address, as WordPress knew it (base_blog_url, else the link of the channel)
	Language    string            // as WordPress names it: "en-US", "de-DE"
	Authors     map[string]string // the login of every author and the name shown for it
	Items       []Item
	// Comments are the comments of the whole site, where the source counts them only so (the REST API), which does
	// not give their addresses; an export holds them by item (Item.Replies).
	Comments int
}

// Item is a post, a page, an attachment, an entry of a menu or another post type of WordPress.
type Item struct {
	ID       int
	Type     string // post, page, attachment, nav_menu_item, wp_block (a reusable block), or another post type
	Status   string // publish, draft, pending, private, future, inherit (an attachment), trash
	Title    string
	Slug     string // post_name, decoded ("über-uns", not "%c3%bcber-uns")
	Link     string // the address WordPress showed it at
	Date     string // post_date, the time of the site: "2024-05-12 14:30:00"
	Author   string // the login of its author
	Content  string // the HTML of its content, with the comments of the blocks of Gutenberg
	Excerpt  string
	Parent   int
	Order    int // menu_order
	Password bool
	Terms    []Term
	Meta     map[string]string // postmeta: _thumbnail_id, _wp_attachment_image_alt, _menu_item_…
	URL      string            // the address of the file of an attachment
	// Replies are its approved comments, the oldest first; Pings the approved pingbacks and trackbacks, which are no
	// comments of people.
	Replies []Reply
	Pings   int
}

// Reply is an approved comment of a visitor on a post or a page, as WordPress keeps it.
type Reply struct {
	ID     int
	Parent int // the comment it answers (0: none), in threads of any depth
	Author string
	Email  string
	At     time.Time // when it was written (UTC)
	// Content is what WordPress keeps of its text: plain text, with what HTML its comments allow (<a>, <strong>, …).
	Content string
}

// Term is a category, a tag, a menu or another taxonomy an item belongs to.
type Term struct {
	Domain string // category, post_tag, nav_menu, post_format, …
	Slug   string
	Name   string
}

// The elements of WXR, matched by their local names: WordPress has written the namespace of its own (wp:) with the
// versions 1.0, 1.1 and 1.2, and the reader takes any.
type wxrItem struct {
	Title    string     `xml:"title"`
	Link     string     `xml:"link"`
	Creator  string     `xml:"creator"`
	Encoded  []wxrText  `xml:"encoded"` // content:encoded and excerpt:encoded, told apart by their namespaces
	ID       string     `xml:"post_id"`
	Date     string     `xml:"post_date"`
	Name     string     `xml:"post_name"`
	Status   string     `xml:"status"`
	Parent   string     `xml:"post_parent"`
	Order    string     `xml:"menu_order"`
	Type     string     `xml:"post_type"`
	Password string     `xml:"post_password"`
	URL      string     `xml:"attachment_url"`
	Terms    []wxrTerm  `xml:"category"`
	Meta     []wxrMeta  `xml:"postmeta"`
	Comments []wxrReply `xml:"comment"`
}

type wxrText struct {
	XMLName xml.Name
	Text    string `xml:",chardata"`
}

type wxrTerm struct {
	Domain   string `xml:"domain,attr"`
	Nicename string `xml:"nicename,attr"`
	Name     string `xml:",chardata"`
}

type wxrMeta struct {
	Key   string `xml:"meta_key"`
	Value string `xml:"meta_value"`
}

type wxrReply struct {
	ID       string `xml:"comment_id"`
	Author   string `xml:"comment_author"`
	Email    string `xml:"comment_author_email"`
	Date     string `xml:"comment_date"`     // the time of the site
	DateGMT  string `xml:"comment_date_gmt"` // UTC; "0000-00-00 00:00:00" in old exports
	Content  string `xml:"comment_content"`
	Approved string `xml:"comment_approved"`
	Type     string `xml:"comment_type"` // "" or "comment"; pingback, trackback
	Parent   string `xml:"comment_parent"`
}

type wxrAuthor struct {
	Login   string `xml:"author_login"`
	Display string `xml:"author_display_name"`
	First   string `xml:"author_first_name"`
	Last    string `xml:"author_last_name"`
}

// ErrNotWXR says that a file is no export of WordPress.
var ErrNotWXR = errors.New("this is no export file of WordPress (WXR)")

// ReadWXR reads an export of WordPress. It reads the file as a stream, an item at a time, so that an export of many
// thousand posts takes no more memory than what it holds; control characters that XML does not allow, which exports
// of old sites hold now and then, are left out on the way.
func ReadWXR(r io.Reader) (*Export, error) {
	decoder := xml.NewDecoder(siteimport.XMLChars(bufio.NewReader(r)))
	decoder.CharsetReader = charset.NewReaderLabel
	decoder.Strict = false
	export := &Export{Authors: map[string]string{}}
	var wxr bool // the file named a version of WXR, or an item a post type
	var blogURL string
	depth := 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrNotWXR, err)
		}
		switch element := token.(type) {
		case xml.EndElement:
			depth--
		case xml.StartElement:
			depth++
			if depth == 1 && element.Name.Local != "rss" {
				return nil, ErrNotWXR
			}
			if depth != 3 { // rss > channel > what the channel holds
				continue
			}
			var text string
			switch element.Name.Local {
			case "item":
				var raw wxrItem
				if err := decoder.DecodeElement(&raw, &element); err != nil {
					return nil, fmt.Errorf("%w: %w", ErrNotWXR, err)
				}
				item := raw.item()
				wxr = wxr || item.Type != ""
				export.Items = append(export.Items, item)
			case "author":
				var author wxrAuthor
				if err := decoder.DecodeElement(&author, &element); err != nil {
					return nil, fmt.Errorf("%w: %w", ErrNotWXR, err)
				}
				export.Authors[strings.TrimSpace(author.Login)] = author.name()
			case "title", "description", "link", "language", "base_blog_url", "wxr_version":
				if err := decoder.DecodeElement(&text, &element); err != nil {
					return nil, fmt.Errorf("%w: %w", ErrNotWXR, err)
				}
				text = strings.TrimSpace(text)
				switch element.Name.Local {
				case "title":
					export.Title = text
				case "description":
					export.Description = text
				case "link":
					export.Link = text
				case "language":
					export.Language = text
				case "base_blog_url":
					blogURL = text
				case "wxr_version":
					wxr = true
				}
			default:
				if err := decoder.Skip(); err != nil {
					return nil, fmt.Errorf("%w: %w", ErrNotWXR, err)
				}
			}
			depth-- // DecodeElement and Skip read the element to its end
		}
	}
	if !wxr {
		return nil, ErrNotWXR
	}
	if blogURL != "" {
		export.Link = blogURL
	}
	return export, nil
}

// item turns what WXR says of an item into an Item.
func (raw *wxrItem) item() Item {
	item := Item{
		ID:       number(raw.ID),
		Type:     strings.TrimSpace(raw.Type),
		Status:   strings.TrimSpace(raw.Status),
		Title:    strings.TrimSpace(raw.Title),
		Link:     strings.TrimSpace(raw.Link),
		Date:     strings.TrimSpace(raw.Date),
		Author:   strings.TrimSpace(raw.Creator),
		Parent:   number(raw.Parent),
		Order:    number(raw.Order),
		Password: strings.TrimSpace(raw.Password) != "",
		URL:      strings.TrimSpace(raw.URL),
		Meta:     map[string]string{},
	}
	item.Slug = strings.TrimSpace(raw.Name)
	if decoded, err := url.PathUnescape(item.Slug); err == nil {
		item.Slug = decoded
	}
	for _, text := range raw.Encoded {
		if strings.Contains(text.XMLName.Space, "excerpt") {
			item.Excerpt = text.Text
		} else {
			item.Content = text.Text
		}
	}
	for _, term := range raw.Terms {
		item.Terms = append(item.Terms, Term{
			Domain: strings.TrimSpace(term.Domain),
			Slug:   strings.TrimSpace(term.Nicename),
			Name:   strings.TrimSpace(term.Name),
		})
	}
	for _, meta := range raw.Meta {
		item.Meta[strings.TrimSpace(meta.Key)] = meta.Value
	}
	for _, reply := range raw.Comments {
		if strings.TrimSpace(reply.Approved) != "1" {
			continue
		}
		if kind := strings.TrimSpace(reply.Type); kind != "" && kind != "comment" {
			item.Pings++
			continue
		}
		item.Replies = append(item.Replies, reply.reply())
	}
	slices.SortStableFunc(item.Replies, func(a, b Reply) int { return a.At.Compare(b.At) })
	return item
}

// reply turns what WXR says of a comment into a Reply; its time is that of the site where the export has no time in
// UTC, which is off by the difference at most.
func (raw wxrReply) reply() Reply {
	at, err := time.Parse(time.DateTime, strings.TrimSpace(raw.DateGMT))
	if err != nil || at.Year() < 1971 {
		at, _ = time.Parse(time.DateTime, strings.TrimSpace(raw.Date))
	}
	return Reply{
		ID: number(raw.ID), Parent: number(raw.Parent), Author: strings.TrimSpace(raw.Author),
		Email: strings.TrimSpace(raw.Email), At: at.UTC(), Content: raw.Content,
	}
}

// name is the name WordPress shows for an author: the display name, else the first and the last name, else the login.
func (author wxrAuthor) name() string {
	if name := strings.TrimSpace(author.Display); name != "" {
		return name
	}
	if name := strings.TrimSpace(strings.TrimSpace(author.First) + " " + strings.TrimSpace(author.Last)); name != "" {
		return name
	}
	return strings.TrimSpace(author.Login)
}

// number reads a number of WXR; one that is not (an empty post_parent) is 0.
func number(text string) int {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		return 0
	}
	return n
}
