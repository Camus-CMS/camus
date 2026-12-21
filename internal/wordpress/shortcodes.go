package wordpress

import (
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Shortcodes are what plugins and WordPress itself put into the text in square brackets ([gallery ids="1,2"],
// [caption]…[/caption]), and WordPress replaces when it shows the page. Those of WordPress become the HTML its blocks
// would make (see expandShortcodes), so that the rest of the conversion takes them as it takes the blocks. Those of
// plugins Camus cannot run: their brackets are taken away, their text stays, and they are named.

// shortcodeTag is the opening or closing tag of a shortcode: [name attributes], [name attributes /] or [/name]. A tag
// in double brackets ([[name]]) is written as text, as WordPress does.
var shortcodeTag = regexp.MustCompile(`(\[?)\[(/?)([A-Za-z][\w-]*)((?:\s[^\[\]]*?)?)(/?)\](\]?)`)

// shortcodeAttr is an attribute of a shortcode: name="value", name='value', name=value or a value alone.
var shortcodeAttr = regexp.MustCompile(`([\w-]+)\s*=\s*"([^"]*)"|([\w-]+)\s*=\s*'([^']*)'|([\w-]+)\s*=\s*([^\s'"]+)`)

// pageBuilders are the beginnings of the shortcodes of page builders (WPBakery, Divi, Avada, Enfold, Cornerstone,
// Themify), which wrap the whole content of a page into rows and columns.
var pageBuilders = []string{"vc_", "et_pb_", "fusion_", "av_", "cs_", "themify_", "mk_", "tatsu_"}

// Limits of the shortcodes of one content: how many are read, and how deep those of plugins and page builders are
// taken inside each other (a page builder goes five deep). The rest stays as it is written, and is named.
const (
	maxShortcodes     = 100_000
	maxShortcodeDepth = 32
)

// expandShortcodes replaces the shortcodes of WordPress in content by HTML and takes those of plugins away (see the
// top of this file). A bracket that only looks like a shortcode ("[sic]", "[1]") stays: one counts as a shortcode with
// attributes, with a closing tag, or with "_" or "-" in its name.
func (s *pageSite) expandShortcodes(content string) string {
	if !strings.Contains(content, "[") {
		return content
	}
	found := s.readShortcodes(content)
	if len(found.tags) == 0 {
		return content
	}
	var out strings.Builder
	s.expandTags(&out, found, 0, len(found.tags), 0, len(content), 0)
	return out.String()
}

// shortcodes are the tags of the shortcodes of a content, read once: each with the tag that closes it. The content
// inside a shortcode is expanded by the range of its tags, not searched again, so that N shortcodes inside each other
// take N steps; searched again, they took N² steps and held N² tags (3 GB from 36 KB).
type shortcodes struct {
	content string
	tags    []shortcode
	closers map[string][]int // a name → the indexes of its closing tags, in their order
}

// shortcode is a tag of a shortcode: [name attributes], [name attributes /] or [/name], in a content.
type shortcode struct {
	start, end           int // of the tag, with the brackets around it in [[name]]
	outer, outerEnd      int // the length of those brackets, before and after (0 or 1)
	closing, selfClosing bool
	name, attrs          string
	partner              int // the index of the tag that closes it, -1 for none
}

// readShortcodes finds the tags of the shortcodes of a content, and which tag closes which: the first closing tag of
// its name after it, the tags of that name inside counted (a stack of each name).
func (s *pageSite) readShortcodes(content string) *shortcodes {
	matches := shortcodeTag.FindAllStringSubmatchIndex(content, maxShortcodes+1)
	if len(matches) > maxShortcodes {
		s.Note("more than " + strconv.Itoa(maxShortcodes) + " shortcodes: the rest stays as it is written")
		matches = matches[:maxShortcodes]
	}
	found := &shortcodes{content: content, tags: make([]shortcode, len(matches)), closers: map[string][]int{}}
	open := map[string][]int{} // a name → the indexes of its tags not closed yet
	for i, match := range matches {
		tag := shortcode{
			start: match[0], end: match[1], outer: match[3] - match[2], outerEnd: match[13] - match[12],
			closing: match[5] > match[4], selfClosing: match[11] > match[10],
			name: strings.ToLower(content[match[6]:match[7]]), attrs: content[match[8]:match[9]], partner: -1,
		}
		found.tags[i] = tag
		switch {
		case tag.closing:
			found.closers[tag.name] = append(found.closers[tag.name], i)
			if stack := open[tag.name]; len(stack) > 0 {
				found.tags[stack[len(stack)-1]].partner = i
				open[tag.name] = stack[:len(stack)-1]
			}
		case !tag.selfClosing:
			open[tag.name] = append(open[tag.name], i)
		}
	}
	return found
}

// expandTags writes the content from start to end, the tags from first to last (not included) in it expanded, at a
// depth of shortcodes inside shortcodes.
func (s *pageSite) expandTags(out *strings.Builder, found *shortcodes, first, last, start, end, depth int) {
	content := found.content
	var paired map[string]int              // a name → its closing tags taken here
	closingLeft := func(name string) int { // the closing tags of a name in the range not taken here
		closers := found.closers[name]
		return sort.SearchInts(closers, last) - sort.SearchInts(closers, first) - paired[name]
	}
	at := start
	for i := first; i < last; i++ {
		tag := found.tags[i]
		if tag.outer == 1 && tag.outerEnd == 1 { // [[name]]: the tag as text
			out.WriteString(content[at:tag.start] + content[tag.start+1:tag.end-1])
			at = tag.end
			continue
		}
		known := shortcodeHTML[tag.name] != nil
		builder := pageBuilder(tag.name)
		looksLike := known || builder || strings.TrimSpace(tag.attrs) != "" || closingLeft(tag.name) > 0 ||
			strings.ContainsAny(tag.name, "_-")
		if !looksLike {
			continue
		}
		out.WriteString(content[at : tag.start+tag.outer])
		at = tag.end - tag.outerEnd
		if tag.closing { // a closing tag left over: its shortcode was taken
			continue
		}
		innerStart, innerEnd, innerFirst := at, at, i+1
		if !tag.selfClosing && tag.partner >= 0 && tag.partner < last {
			innerEnd, at = found.tags[tag.partner].start, found.tags[tag.partner].end
			if paired == nil {
				paired = map[string]int{}
			}
			paired[tag.name]++
			i = tag.partner
		}
		switch {
		case known:
			out.WriteString(shortcodeHTML[tag.name](s, parseAttrs(tag.attrs), content[innerStart:innerEnd]))
		case depth >= maxShortcodeDepth:
			s.Note("shortcodes inside each other more than " + strconv.Itoa(maxShortcodeDepth) +
				" deep stay as they are written")
			out.WriteString(content[innerStart:innerEnd])
		case builder:
			s.Note("the shortcodes of a page builder were taken away, their text kept")
			s.expandTags(out, found, innerFirst, i, innerStart, innerEnd, depth+1)
		default:
			s.Note("the shortcode [" + tag.name + "] of a plugin was not taken")
			s.expandTags(out, found, innerFirst, i, innerStart, innerEnd, depth+1)
		}
	}
	out.WriteString(content[at:end])
}

func pageBuilder(name string) bool {
	for _, prefix := range pageBuilders {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// parseAttrs reads the attributes of a shortcode.
func parseAttrs(text string) map[string]string {
	out := map[string]string{}
	for _, found := range shortcodeAttr.FindAllStringSubmatch(text, -1) {
		switch {
		case found[1] != "":
			out[strings.ToLower(found[1])] = html.UnescapeString(found[2])
		case found[3] != "":
			out[strings.ToLower(found[3])] = html.UnescapeString(found[4])
		case found[5] != "":
			out[strings.ToLower(found[5])] = html.UnescapeString(found[6])
		}
	}
	return out
}

// shortcodeHTML writes the shortcodes of WordPress as the HTML of the blocks that do the same.
var shortcodeHTML = map[string]func(c *pageSite, attrs map[string]string, inner string) string{
	"caption":    captionHTML,
	"wp_caption": captionHTML,
	"gallery":    galleryHTML,
	"embed": func(_ *pageSite, attrs map[string]string, inner string) string {
		address := strings.TrimSpace(inner)
		if address == "" {
			address = attrs["src"]
		}
		return `<figure class="wp-block-embed"><div class="wp-block-embed__wrapper">` + html.EscapeString(address) +
			`</div></figure>`
	},
	"video": func(_ *pageSite, attrs map[string]string, _ string) string {
		return `<video src="` + html.EscapeString(firstOf(attrs, "src", "mp4", "m4v", "webm", "ogv", "mov")) +
			`" poster="` + html.EscapeString(attrs["poster"]) + `"></video>`
	},
	"audio": func(_ *pageSite, attrs map[string]string, _ string) string {
		return `<audio src="` + html.EscapeString(firstOf(attrs, "src", "mp3", "m4a", "ogg", "wav", "flac")) +
			`"></audio>`
	},
	"playlist": func(converting *pageSite, _ map[string]string, _ string) string {
		converting.Note("a playlist ([playlist]) was not taken")
		return ""
	},
}

func firstOf(attrs map[string]string, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(attrs[name]); value != "" {
			return value
		}
	}
	return ""
}

// captionImage is the image at the beginning of a caption, perhaps inside a link; what follows it is the caption.
var captionImage = regexp.MustCompile(`(?is)^\s*((?:<a\s[^>]*>\s*)?<img\s[^>]*>(?:\s*</a>)?)(.*)$`)

// captionHTML writes [caption]<img …> The caption[/caption] as a figure with its caption (an old version of WordPress
// kept the caption in the attribute caption).
func captionHTML(_ *pageSite, attrs map[string]string, inner string) string {
	match := captionImage.FindStringSubmatch(inner)
	if match == nil {
		return inner
	}
	caption := strings.TrimSpace(match[2])
	if caption == "" {
		caption = html.EscapeString(attrs["caption"])
	}
	return `<figure class="wp-block-image">` + match[1] + `<figcaption>` + caption + `</figcaption></figure>`
}

// galleryHTML writes [gallery ids="1,2,3"] as a gallery of these attachments, [gallery] without ids as one of the
// images attached to the post, in their order (the conversion asks for them by their IDs, see package siteimport).
func galleryHTML(converting *pageSite, attrs map[string]string, _ string) string {
	ids := attrs["ids"]
	if ids == "" && attrs["include"] != "" {
		ids = attrs["include"]
	}
	if ids == "" {
		var list []string
		for _, attached := range converting.attachedTo(converting.item.ID) {
			list = append(list, strconv.Itoa(attached))
		}
		ids = strings.Join(list, ",")
	}
	return `<figure class="wp-block-gallery" data-camus-ids="` + html.EscapeString(ids) + `"></figure>`
}

// blankLines separate the paragraphs of the classic editor.
var blankLines = regexp.MustCompile(`\n\s*\n`)

// blockStart is the beginning of a piece of the classic editor that is a block of HTML of its own, not a paragraph.
var blockStart = regexp.MustCompile(`(?i)^\s*<(?:p|div|h[1-6]|ul|ol|li|table|thead|tbody|tr|td|th|blockquote|figure|` +
	`pre|hr|dl|dt|dd|iframe|video|audio|form|section|article|header|footer|aside|nav|details|summary|address|` +
	`object|embed|script|style|figcaption)[\s>/]`)

// preBlock is a <pre> of the classic editor, whose blank lines are part of it.
var preBlock = regexp.MustCompile(`(?is)<pre[\s>].*?</pre>`)

// autop makes the paragraphs of the classic editor, as WordPress does when it shows them (wpautop, simpler): text
// between blank lines is a paragraph, a line break in it a <br>; a piece that begins with a block of HTML stays as it
// is, and so does a <pre>.
func autop(content string) string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	kept := map[string]string{}
	content = preBlock.ReplaceAllStringFunc(content, func(block string) string {
		key := "\x00pre" + strconv.Itoa(len(kept)) + "\x00"
		kept[key] = block
		return "\n\n" + key + "\n\n"
	})
	var out []string
	for _, piece := range blankLines.Split(content, -1) {
		piece = strings.TrimSpace(piece)
		switch {
		case piece == "":
		case kept[piece] != "":
			out = append(out, kept[piece])
		case blockStart.MatchString(piece):
			out = append(out, piece)
		default:
			out = append(out, "<p>"+strings.ReplaceAll(piece, "\n", "<br>\n")+"</p>")
		}
	}
	return strings.Join(out, "\n")
}
