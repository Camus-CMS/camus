package typo3

import (
	"html"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/siteimport"
)

// The content of a page: its content elements (tt_content) in their order, each by its type (CType) the running text
// and the content elements of Camus it shows. Their texts are HTML, which package siteimport converts; what TYPO3
// keeps apart from the HTML (a list a line, a table as values with a separator, the images of an element as records
// of their own) is written as HTML or as content elements here.

// maxDepth bounds how deep elements that insert others go inside each other (the element shortcut, containers): one
// that holds itself would go on forever.
const maxDepth = 5

// pageSite is the import as the conversion of a page or a news sees it (siteimport.Site).
type pageSite struct {
	*planner
	made   source
	mended map[string]string // links to anchors the pages have not → what they lead to instead (see mendAnchors)
}

// Target is what a link leads to in Camus. A link to what the import did not take becomes its text, with a note.
func (s *pageSite) Target(href string) string {
	if s.made.page != nil && strings.Contains(href, "uid=current") { // a place in the page itself
		href = strings.Replace(href, "uid=current", "uid="+strconv.Itoa(s.originalPage(s.made).UID), 1)
	}
	target := s.target(href)
	if mended, ok := s.mended[target]; ok {
		return mended
	}
	if trimmed := strings.TrimSpace(href); target == "" && trimmed != "" && !strings.HasPrefix(trimmed, "#") {
		s.Note("a link to what was not taken became its text")
	}
	return target
}

func (s *pageSite) Media(src string, id int) (string, bool) { return s.mediaRef(src, id) }

func (s *pageSite) Described(ref string) (alt, caption string) {
	if file := s.files[strings.TrimPrefix(ref, "ref:/")]; file != nil {
		return file.Alt, file.Caption
	}
	return "", ""
}

func (s *pageSite) Own(address string) bool { return s.own(address) }

func (s *pageSite) IsImageLink(href string) bool {
	if strings.TrimSpace(href) == "" {
		return true
	}
	file := s.files[strings.TrimPrefix(s.target(href), "ref:/")]
	return file != nil && siteimport.IsImage(file.Path)
}

func (s *pageSite) TitleFile(ref, title string) {
	if file := s.files[strings.TrimPrefix(ref, "ref:/")]; file != nil && file.Title == "" &&
		!siteimport.IsImage(file.Path) {
		file.Title = strings.TrimSpace(title)
	}
}

func (s *pageSite) Note(reason string) { s.note(s.made, reason) }

// The conversion asks the import through it.
var _ siteimport.Site = (*pageSite)(nil)

// ---- Pages --------------------------------------------------------------------------------------------------------

// build converts what a page of the plan is made of.
func (p *planner) build(made source, mended map[string]string) siteimport.Page {
	switch {
	case made.page != nil:
		return p.buildPage(made, mended)
	case made.news != nil:
		return p.buildNews(made, mended)
	}
	return p.buildOverview(made)
}

// filePath is the file of a page in the site: index.yaml for the home page and its translations.
func (p *planner) filePath(made source) string {
	switch {
	case made.path == "":
		return "index.yaml"
	case made.lang != 0 && made.path == p.languages[made.lang]:
		return made.path + "/index.yaml"
	}
	return made.path + ".yaml"
}

// buildPage converts a page of TYPO3 or its translation: a page with its content elements, or a redirect for a page
// that is a link.
func (p *planner) buildPage(made source, mended map[string]string) siteimport.Page {
	page, original := made.page, p.originalPage(made)
	from := p.absolute(p.oldAddress(page, made.lang))
	if doktype := original.Int("doktype"); doktype == doktypeExternal || doktype == doktypeShortcut {
		target := p.linkTarget(original, page)
		if target == "" {
			target = "ref:/"
			p.note(made, "it led to what was not taken: it leads to the home page now")
		}
		redirect := redirectPage(p.filePath(made), titleOf(page), target, http.StatusFound, from)
		if made.lang != 0 {
			redirect.Model = append(redirect.Model[:2:2], append(yaml.MapSlice{{Key: "meta", Value: yaml.MapSlice{
				{Key: "translation_of", Value: "ref:/" + p.address[original.UID]},
			}}}, redirect.Model[2:]...)...)
		}
		return redirect
	}
	site := &pageSite{planner: p, made: made, mended: mended}
	conv := siteimport.NewConverter(site)
	p.pageContent(conv, site, original.UID, made.lang)
	body, elements := conv.Fields()
	var fields yaml.MapSlice
	if teaser := siteimport.TextOnly(page.Field("abstract")); teaser != "" {
		fields = append(fields, yaml.MapItem{Key: "teaser", Value: teaser})
	}
	if made.lang == 0 { // a translation shares the image of its original
		fields = append(fields, p.coverImage(page, "media", false)...)
	}
	fields = withText(fields, body, elements)
	var meta yaml.MapSlice
	if made.lang != 0 {
		meta = append(meta, yaml.MapItem{Key: "translation_of", Value: "ref:/" + p.address[original.UID]})
	}
	meta = append(meta, p.commonMeta(made, page)...)
	return siteimport.Page{
		Path: p.filePath(made), Kind: "page", Model: pageModel("page", titleOf(page), meta, fields), From: from,
	}
}

// originalPage is the page of the default language a page of the plan is (or translates).
func (p *planner) originalPage(made source) *Record {
	if made.lang == 0 {
		return made.page
	}
	parent := made.page.Int("l10n_parent")
	if made.page.Table == "pages_language_overlay" {
		parent = made.page.Int("pid")
	}
	if original := p.export.Record("pages", parent); original != nil {
		return original
	}
	return made.page
}

// pageModel is the model of a page: its type, title, metadata and fields, leaving out what is empty.
func pageModel(kind, title string, meta, fields yaml.MapSlice) yaml.MapSlice {
	model := yaml.MapSlice{{Key: "type", Value: kind}, {Key: "title", Value: title}}
	if len(meta) > 0 {
		model = append(model, yaml.MapItem{Key: "meta", Value: meta})
	}
	if len(fields) > 0 {
		model = append(model, yaml.MapItem{Key: "fields", Value: fields})
	}
	return model
}

// withText adds the running text and the content elements to the fields of a page.
func withText(fields yaml.MapSlice, body string, elements []any) yaml.MapSlice {
	if body != "" {
		fields = append(fields, yaml.MapItem{Key: "body", Value: body})
	}
	if len(elements) > 0 {
		fields = append(fields, yaml.MapItem{Key: "elements", Value: elements})
	}
	return fields
}

// commonMeta are the metadata a page and a news have alike: the description, whether search engines leave it out,
// and when it goes offline.
func (p *planner) commonMeta(made source, record *Record) yaml.MapSlice {
	var meta yaml.MapSlice
	if description := siteimport.TextOnly(record.Field("description")); description != "" {
		meta = append(meta, yaml.MapItem{Key: "description", Value: description})
	}
	if record.Int("no_index") == 1 {
		meta = append(meta, yaml.MapItem{Key: "noindex", Value: true})
	}
	if _, why := p.unseen(record); why != "" {
		p.note(made, why+": it stays offline until its time “Offline from” is removed")
		offline := siteimport.QuotedTime(p.opts.Now.In(p.opts.Location).Format("2006-01-02T15:04"))
		return append(meta, yaml.MapItem{Key: "offline_at", Value: offline})
	}
	if end := record.Int("endtime"); end > 0 {
		meta = append(meta, yaml.MapItem{Key: "offline_at", Value: siteimport.QuotedTime(p.siteTime(end))})
	}
	return meta
}

// siteTime is a moment of TYPO3 (seconds since 1970) as Camus writes a time, in the time of the site.
func (p *planner) siteTime(seconds int) string {
	return time.Unix(int64(seconds), 0).In(p.opts.Location).Format("2006-01-02T15:04")
}

// coverImage is the first image of a field of a page or a news, as the fields image and image_alt; preview prefers
// the first one a news shows in lists (showinpreview).
func (p *planner) coverImage(record *Record, field string, preview bool) yaml.MapSlice {
	references := p.references(record, field)
	if preview {
		sorted := append([]*Record(nil), references...)
		sort.SliceStable(sorted, func(i, j int) bool {
			return sorted[i].Int("showinpreview") > 0 && sorted[j].Int("showinpreview") == 0
		})
		references = sorted
	}
	for _, reference := range references {
		file := p.fileOf(reference.Int("uid_local"))
		if file == nil || !siteimport.IsImage(file.Path) {
			continue
		}
		ref, ok := p.available(file.Path)
		if !ok {
			continue
		}
		out := yaml.MapSlice{{Key: "image", Value: ref}}
		if alt := siteimport.TextOnly(reference.Field("alternative")); alt != "" && alt != file.Alt {
			out = append(out, yaml.MapItem{Key: "image_alt", Value: alt})
		}
		return out
	}
	return nil
}

// ---- News ---------------------------------------------------------------------------------------------------------

// buildNews converts a news of the extension news, or its translation, into an article: its teaser, its first image
// (the cover), its text, its further images and files, and the content elements it holds.
func (p *planner) buildNews(made source, mended map[string]string) siteimport.Page {
	news := made.news
	site := &pageSite{planner: p, made: made, mended: mended}
	conv := siteimport.NewConverter(site)
	conv.HTML(rte(news.Field("bodytext")))
	cover := p.coverImage(news, "fal_media", true)
	var rest []*Record
	for _, reference := range p.references(news, "fal_media") {
		if len(cover) > 0 && p.fileByUID[reference.Int("uid_local")] == strings.TrimPrefix(cover[0].Value.(string),
			"ref:/") {
			continue
		}
		if reference.Int("showinpreview") != 2 { // 2: shown in lists only
			rest = append(rest, reference)
		}
	}
	for _, element := range p.mediaElements(site, rest) {
		conv.Element(element)
	}
	p.addDownloads(conv, site, p.references(news, "fal_related_files"))
	for _, ref := range news.Rels["content_elements"] {
		if element := p.export.Record(ref.Table, ref.UID); element != nil && ref.Table == "tt_content" {
			p.element(conv, site, element, made.lang, 1)
		}
	}
	body, elements := conv.Fields()
	var fields yaml.MapSlice
	if teaser := siteimport.TextOnly(news.Field("teaser")); teaser != "" {
		fields = append(fields, yaml.MapItem{Key: "teaser", Value: teaser})
	}
	if made.lang == 0 {
		fields = append(fields, cover...)
	}
	fields = withText(fields, body, elements)
	var meta yaml.MapSlice
	if made.lang != 0 {
		if original, ok := p.news[news.Int("l10n_parent")]; ok {
			meta = append(meta, yaml.MapItem{Key: "translation_of", Value: "ref:/" + original})
		}
	}
	if datetime := news.Int("datetime"); datetime > 0 {
		meta = append(meta, yaml.MapItem{Key: "date", Value: siteimport.QuotedTime(p.siteTime(datetime))})
	}
	if author := siteimport.TextOnly(news.Field("author")); author != "" {
		meta = append(meta, yaml.MapItem{Key: "author", Value: author})
	}
	if tags := p.newsTags(news); len(tags) > 0 {
		meta = append(meta, yaml.MapItem{Key: "tags", Value: tags})
	}
	meta = append(meta, p.commonMeta(made, news)...)
	return siteimport.Page{Path: p.filePath(made), Kind: "article", Model: pageModel("article", titleOf(news), meta,
		fields)}
}

// newsTags are the categories and tags of a news, the categories first.
func (p *planner) newsTags(news *Record) []any {
	var out []any
	seen := map[string]bool{}
	categories := news.Rels["categories"]
	for _, category := range p.categories[Ref{Table: news.Table, UID: news.UID}] {
		categories = append(categories, Ref{Table: category.Table, UID: category.UID})
	}
	for _, refs := range [][]Ref{categories, news.Rels["tags"]} {
		for _, ref := range refs {
			record := p.export.Record(ref.Table, ref.UID)
			if record == nil {
				continue
			}
			name := siteimport.TextOnly(record.Field("title"))
			if name != "" && !seen[strings.ToLower(name)] {
				seen[strings.ToLower(name)] = true
				out = append(out, name)
			}
		}
	}
	return out
}

// buildOverview is the overview of the news where no page of TYPO3 lists them, or its version in a further language.
func (p *planner) buildOverview(made source) siteimport.Page {
	model := yaml.MapSlice{{Key: "type", Value: "article-list"}, {Key: "title", Value: "News"}}
	if made.lang != 0 {
		model = append(model, yaml.MapItem{Key: "meta", Value: yaml.MapSlice{
			{Key: "translation_of", Value: "ref:/" + p.newsFolder},
		}})
	}
	model = append(model, yaml.MapItem{Key: "fields", Value: yaml.MapSlice{
		{Key: "per_page", Value: 10},
		{Key: "layout", Value: "list"},
	}})
	return siteimport.Page{Path: made.path + "/index.yaml", Kind: "list", Model: model}
}

// ---- Content elements ---------------------------------------------------------------------------------------------

// pageContent converts the content elements of a page in a language: its main column first, then the others (TYPO3
// shows them beside it, in places its templates give them; Camus has one column of content).
func (p *planner) pageContent(conv *siteimport.Converter, site *pageSite, pageUID, lang int) {
	elements := append([]*Record(nil), p.content[langKey{pageUID, lang}]...)
	elements = append(elements, p.content[langKey{pageUID, -1}]...)
	sort.SliceStable(elements, func(i, j int) bool {
		left, right := elements[i].Int("colPos"), elements[j].Int("colPos")
		if (left == 0) != (right == 0) {
			return left == 0
		}
		if left != right {
			return left < right
		}
		return elements[i].Int("sorting") < elements[j].Int("sorting")
	})
	others := false
	for _, element := range elements {
		others = others || element.Int("colPos") != 0
		p.element(conv, site, element, lang, 0)
	}
	if others {
		site.Note("the content of its other columns follows its main content")
	}
}

// element converts a content element by its type (see the top of this file).
func (p *planner) element(conv *siteimport.Converter, site *pageSite, element *Record, lang, depth int) {
	if depth > 0 && !conv.Insert() { // one that another shows (see shortcut)
		return
	}
	if count, _ := p.unseen(element); count != "" {
		p.skipped[count]++
		return
	}
	ctype := element.Field("CType")
	header := p.headerHTML(element)
	switch ctype {
	case "header", "text":
		conv.HTML(header + anchored(element, rte(element.Field("bodytext")), header == "", p.linked))
	case "textpic", "textmedia", "image":
		p.textMedia(conv, site, element, header)
	case "bullets":
		conv.HTML(header + anchored(element, bulletsHTML(element), header == "", p.linked))
	case "table":
		conv.HTML(header + anchored(element, tableHTML(element), header == "", p.linked))
	case "uploads":
		conv.HTML(header)
		p.addDownloads(conv, site, p.uploads(site, element))
	case "div":
		conv.Element(yaml.MapSlice{{Key: "type", Value: "divider"}, {Key: "look", Value: "line"}})
	case "html":
		conv.HTML(element.Field("bodytext"))
		site.Note("custom HTML was taken as text: check it")
	case "shortcut":
		conv.HTML(header)
		p.shortcut(conv, site, element, lang, depth)
	case "list":
		conv.HTML(header)
		p.plugin(conv, site, element)
	default:
		p.otherElement(conv, site, element, header, lang, depth)
	}
}

// otherElement converts a content element of another type: a menu, a container of others (grid), a plugin, or one
// of an extension, which is taken as far as its heading, its text and its images go.
func (p *planner) otherElement(
	conv *siteimport.Converter,
	site *pageSite,
	element *Record,
	header string,
	lang, depth int,
) {
	ctype := element.Field("CType")
	switch {
	case strings.HasPrefix(ctype, "menu_"):
		conv.HTML(header)
		p.menu(conv, site, element)
	case p.bootstrapElement(conv, site, element, header, lang, depth):
	case len(p.inside[element.UID]) > 0 || ctype == "gridelements_pi1":
		conv.HTML(header)
		p.container(conv, site, element, lang, depth)
	case newsPlugin(element) != "" || pluginTypes.MatchString(ctype):
		conv.HTML(header)
		p.plugin(conv, site, element)
	case len(p.itemsOf(element)) > 0:
		conv.HTML(header + anchored(element, rte(element.Field("bodytext")), header == "", p.linked))
		p.addItems(conv, site, element, false)
		site.Note("a content element of the type " + ctype + " was taken as far as its heading, text and images go")
	case strings.TrimSpace(element.Field("bodytext")) != "" || len(p.mediaOf(element)) > 0:
		p.textMedia(conv, site, element, header)
		site.Note("a content element of the type " + ctype + " was taken as far as its heading, text and images go")
	default:
		conv.HTML(header)
		site.Note("a content element of the type " + ctype + " was not taken")
	}
}

// pluginTypes are the types of content elements that are plugins in TYPO3 12 and later (before, they were of the
// type list): those of the extensions of TYPO3 itself, and those named as Extbase names them (extension_plugin).
var pluginTypes = regexp.MustCompile(`^(form_formframework|felogin_login|indexedsearch_.*|[a-z0-9]+_pi\d+)$`)

// headerHTML is the heading of a content element as HTML: hidden ones (header_layout 100) and empty ones are none.
// TYPO3 gives it the level its layout names (1 to 5, 0 its default, the second); Camus has two levels, the second
// and the third. It is the anchor of the element where a link leads to it (#c34).
func (p *planner) headerHTML(element *Record) string {
	header := strings.TrimSpace(element.Field("header"))
	layout := element.Field("header_layout")
	if header == "" || layout == "100" {
		return ""
	}
	tag := "h2"
	switch layout {
	case "3", "4", "5", "6":
		tag = "h3"
	}
	text := html.EscapeString(header)
	if link := strings.TrimSpace(element.Field("header_link")); link != "" {
		text = `<a href="` + html.EscapeString(link) + `">` + text + `</a>`
	}
	id := ""
	if p.linked[element.UID] {
		id = ` id="c` + strconv.Itoa(element.UID) + `"`
	}
	out := "<" + tag + id + ">" + text + "</" + tag + ">"
	if subheader := strings.TrimSpace(element.Field("subheader")); subheader != "" {
		out += "<p>" + html.EscapeString(subheader) + "</p>"
	}
	return out
}

// firstBlock is the beginning of HTML that is a paragraph or a heading.
var firstBlock = regexp.MustCompile(`(?i)^\s*<(p|h[1-6])(\s[^>]*)?>`)

// anchored gives the first paragraph or heading of an element without a heading the anchor a link leads to (#c34).
func anchored(element *Record, content string, noHeader bool, linked map[int]bool) string {
	if !noHeader || !linked[element.UID] {
		return content
	}
	match := firstBlock.FindStringSubmatchIndex(content)
	if match == nil || strings.Contains(strings.ToLower(content[match[0]:match[1]]), " id=") {
		return content
	}
	tagEnd := match[3] // after the name of the tag
	return content[:tagEnd] + ` id="c` + strconv.Itoa(element.UID) + `"` + content[tagEnd:]
}

var (
	// linkTag is a link as the editor of TYPO3 7 and before wrote it: <link 12 _blank - "Title">text</link>.
	linkTag = regexp.MustCompile(`(?is)<link\s+([^>]*)>(.*?)</link>`)
	// blockTag is the beginning of an element at the level of blocks: a text with none is lines, each a paragraph.
	blockTag = regexp.MustCompile(`(?i)<(p|h[1-6]|ul|ol|dl|table|div|blockquote|pre|figure|hr|section|address)[\s>/]`)
)

// rte is the HTML of a text of the editor of TYPO3: its old links written as links of HTML, and the lines of a text
// without paragraphs (TYPO3 kept each line apart, and a text without the editor) each a paragraph.
func rte(text string) string {
	text = linkTag.ReplaceAllStringFunc(text, func(tag string) string {
		match := linkTag.FindStringSubmatch(tag)
		return `<a href="` + html.EscapeString(typolinkTarget(html.UnescapeString(match[1]))) + `">` + match[2] +
			"</a>"
	})
	if strings.TrimSpace(text) == "" || blockTag.MatchString(text) {
		return text
	}
	var out strings.Builder
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) != "" {
			out.WriteString("<p>" + line + "</p>")
		}
	}
	return out.String()
}

// lines are the lines of a text that are not empty.
func lines(text string) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, strings.TrimSpace(line))
		}
	}
	return out
}

// bulletsHTML is a list of TYPO3 as HTML: a line an item; numbered (bullets_type 1), or terms and their definitions
// (2: "term|definition").
func bulletsHTML(element *Record) string {
	items := lines(element.Field("bodytext"))
	if len(items) == 0 {
		return ""
	}
	var out strings.Builder
	switch element.Int("bullets_type") {
	case 1:
		out.WriteString("<ol>")
		for _, item := range items {
			out.WriteString("<li>" + html.EscapeString(item) + "</li>")
		}
		out.WriteString("</ol>")
	case 2:
		out.WriteString("<dl>")
		for _, item := range items {
			term, definition, _ := strings.Cut(item, "|")
			out.WriteString("<dt>" + html.EscapeString(term) + "</dt><dd>" + html.EscapeString(definition) + "</dd>")
		}
		out.WriteString("</dl>")
	default:
		out.WriteString("<ul>")
		for _, item := range items {
			out.WriteString("<li>" + html.EscapeString(item) + "</li>")
		}
		out.WriteString("</ul>")
	}
	return out.String()
}

// tableHTML is a table of TYPO3 as HTML: a line a row, its cells parted by a sign (table_delimiter, the number of the
// sign; "|" where it names none) and maybe enclosed in another (table_enclosure), its first row its head where
// table_header_position says so (1), with its caption.
func tableHTML(element *Record) string {
	delimiter, enclosure := sign(element.Int("table_delimiter")), sign(element.Int("table_enclosure"))
	if delimiter == 0 {
		delimiter = '|'
	}
	rows := lines(element.Field("bodytext"))
	if len(rows) == 0 {
		return ""
	}
	var out strings.Builder
	caption := strings.TrimSpace(element.Field("table_caption"))
	if caption != "" {
		out.WriteString("<figure>")
	}
	out.WriteString("<table>")
	for i, row := range rows {
		cell := "td"
		if i == 0 && element.Int("table_header_position") == 1 {
			cell = "th"
			out.WriteString("<thead>")
		}
		out.WriteString("<tr>")
		for _, value := range splitRow(row, delimiter, enclosure) {
			out.WriteString("<" + cell + ">" + html.EscapeString(value) + "</" + cell + ">")
		}
		out.WriteString("</tr>")
		if cell == "th" {
			out.WriteString("</thead>")
		}
	}
	out.WriteString("</table>")
	if caption != "" {
		out.WriteString("<figcaption>" + html.EscapeString(caption) + "</figcaption></figure>")
	}
	return out.String()
}

// sign is a character of ASCII by its number, 0 for none (and for a number that is none).
func sign(number int) rune {
	if number <= 0 || number > 127 {
		return 0
	}
	return rune(number)
}

// splitRow parts a row of a table of TYPO3 into its cells, a cell enclosed in the sign enclosure (0: none) holding
// the delimiter as text and the enclosure written twice.
func splitRow(row string, delimiter, enclosure rune) []string {
	var cells []string
	var cell strings.Builder
	inside := false
	runes := []rune(row)
	for i := 0; i < len(runes); i++ {
		switch char := runes[i]; {
		case enclosure != 0 && char == enclosure && inside && i+1 < len(runes) && runes[i+1] == enclosure:
			cell.WriteRune(char)
			i++
		case enclosure != 0 && char == enclosure:
			inside = !inside
		case char == delimiter && !inside:
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
		default:
			cell.WriteRune(char)
		}
	}
	return append(cells, strings.TrimSpace(cell.String()))
}

// ---- Images, videos and files -------------------------------------------------------------------------------------

// mediaOf are the images, videos and files of a content element.
func (p *planner) mediaOf(element *Record) []*Record {
	var out []*Record
	for _, field := range []string{"image", "assets"} {
		out = append(out, p.references(element, field)...)
	}
	return out
}

// textMedia converts an element with a text and images (textmedia, textpic, image): the images above the text, below
// it (imageorient 8 to 10), or beside it in two columns (17, 18, 25, 26; on the left: 18 and 26).
func (p *planner) textMedia(conv *siteimport.Converter, site *pageSite, element *Record, header string) {
	text := anchored(element, rte(element.Field("bodytext")), header == "", p.linked)
	parts := p.mediaElements(site, p.mediaOf(element))
	conv.HTML(header)
	orient := element.Int("imageorient")
	switch {
	case len(parts) == 0:
		conv.HTML(text)
	case (orient == 17 || orient == 18 || orient == 25 || orient == 26) && strings.TrimSpace(text) != "" &&
		!conv.InColumn():
		mediaColumn, textColumn := conv.Column(), conv.Column()
		for _, part := range parts {
			mediaColumn.Element(part)
		}
		textColumn.HTML(text)
		columns := []any{
			yaml.MapSlice{{Key: "elements", Value: nonNil(textColumn.Elements())}},
			yaml.MapSlice{{Key: "elements", Value: nonNil(mediaColumn.Elements())}},
		}
		if orient == 18 || orient == 26 {
			columns[0], columns[1] = columns[1], columns[0]
		}
		conv.Element(yaml.MapSlice{
			{Key: "type", Value: "columns"}, {Key: "layout", Value: "1:1"}, {Key: "columns", Value: columns},
		})
	case orient >= 8 && orient <= 10:
		conv.HTML(text)
		for _, part := range parts {
			conv.Element(part)
		}
	default:
		for _, part := range parts {
			conv.Element(part)
		}
		conv.HTML(text)
	}
}

func nonNil(list []any) []any {
	if list == nil {
		return []any{}
	}
	return list
}

// mediaElements are the content elements that show files: the images as one image or one gallery, each video as a
// video (one on YouTube or Vimeo as an embed), the other files as downloads. A file takes the description and the
// caption of its first use where it has none of its own (a gallery shows those of its files).
func (p *planner) mediaElements(site *pageSite, references []*Record) []yaml.MapSlice {
	var images []*Record
	var out, files []yaml.MapSlice
	for _, reference := range references {
		if link := strings.TrimSpace(reference.Field("link")); link != "" {
			site.Note("the link of an image was not taken (" + link + ")")
		}
		if element, ok := p.onlineVideo(site, reference); ok {
			if element != nil {
				out = append(out, element)
			}
			continue
		}
		file := p.fileOf(reference.Int("uid_local"))
		if file == nil {
			site.Note("a file that is not in the export was not taken")
			continue
		}
		ref, ok := p.available(file.Path)
		if !ok {
			continue
		}
		describe(file, reference)
		switch {
		case siteimport.IsImage(file.Path):
			images = append(images, reference)
		case siteimport.IsVideo(file.Path):
			out = append(out, captioned(yaml.MapSlice{{Key: "type", Value: "video"}, {Key: "video", Value: ref}},
				reference))
		default:
			files = append(files, yaml.MapSlice{{Key: "ref", Value: ref}})
		}
	}
	shown := p.imageElements(images)
	shown = append(shown, out...)
	if len(files) > 0 {
		var refs []any
		for _, file := range files {
			refs = append(refs, file[0].Value)
		}
		shown = append(shown, yaml.MapSlice{{Key: "type", Value: "downloads"}, {Key: "files", Value: refs}})
	}
	return shown
}

// imageElements are images as content elements: one as an image with the description and the caption of its use
// where they differ from those of its file, several as a gallery (of at most 100).
func (p *planner) imageElements(images []*Record) []yaml.MapSlice {
	switch len(images) {
	case 0:
		return nil
	case 1:
		file := p.files[p.fileByUID[images[0].Int("uid_local")]]
		element := yaml.MapSlice{{Key: "type", Value: "image"}, {Key: "image", Value: "ref:/" + file.Path}}
		if alt := siteimport.TextOnly(images[0].Field("alternative")); alt != "" && alt != file.Alt {
			element = append(element, yaml.MapItem{Key: "alt", Value: alt})
		}
		if caption := siteimport.TextOnly(images[0].Field("description")); caption != "" && caption != file.Caption {
			element = append(element, yaml.MapItem{Key: "caption", Value: caption})
		}
		return []yaml.MapSlice{element}
	}
	var refs []any
	for _, image := range images {
		if len(refs) < 100 {
			refs = append(refs, "ref:/"+p.fileByUID[image.Int("uid_local")])
		}
	}
	return []yaml.MapSlice{{{Key: "type", Value: "gallery"}, {Key: "images", Value: refs}}}
}

// describe gives a file the description, the caption and the title of a use of it, where it has none of its own.
func describe(file *siteimport.File, reference *Record) {
	if alt := siteimport.TextOnly(reference.Field("alternative")); file.Alt == "" && alt != "" {
		file.Alt = alt
	}
	if caption := siteimport.TextOnly(reference.Field("description")); file.Caption == "" && caption != "" {
		file.Caption = caption
	}
	if title := siteimport.TextOnly(reference.Field("title")); file.Title == "" && title != "" &&
		!siteimport.IsImage(file.Path) {
		file.Title = title
	}
}

// captioned adds the caption of a use of a file to the element that shows it.
func captioned(element yaml.MapSlice, reference *Record) yaml.MapSlice {
	if caption := siteimport.TextOnly(reference.Field("description")); caption != "" {
		element = append(element, yaml.MapItem{Key: "caption", Value: caption})
	}
	return element
}

// onlineVideo is the element embed of a file of TYPO3 that stands for a video on YouTube or Vimeo; ok is false for
// any other file, the element nil for one whose ID is not known.
func (p *planner) onlineVideo(site *pageSite, reference *Record) (yaml.MapSlice, bool) {
	record := p.export.Record("sys_file", reference.Int("uid_local"))
	if record == nil || !isOnline(record.Field("name")) {
		return nil, false
	}
	id := strings.TrimSpace(p.export.Online[strings.ToLower(record.Field("sha1"))])
	if id == "" || strings.ContainsAny(id, " /?&#") {
		site.Note("a video on YouTube or Vimeo whose file is not in the export was not taken")
		return nil, true
	}
	address := "https://www.youtube.com/watch?v=" + id
	if strings.EqualFold(path.Ext(record.Field("name")), ".vimeo") {
		address = "https://vimeo.com/" + id
	}
	element := yaml.MapSlice{{Key: "type", Value: "embed"}, {Key: "url", Value: address}}
	title := siteimport.TextOnly(reference.Field("title"))
	if metadata := p.metadata[record.UID]; title == "" && metadata != nil {
		title = siteimport.TextOnly(metadata.Field("title"))
	}
	if title != "" {
		element = append(element, yaml.MapItem{Key: "title", Value: title})
	}
	return captioned(element, reference), true
}

// uploads are the files of an element uploads: its own (media), and those of its collections of files. A collection
// that is a folder is not taken: the export does not say which files lie in it.
func (p *planner) uploads(site *pageSite, element *Record) []*Record {
	references := p.references(element, "media")
	for _, ref := range element.Rels["file_collections"] {
		collection := p.export.Record(ref.Table, ref.UID)
		if collection == nil {
			continue
		}
		if kind := collection.Field("type"); kind != "static" && kind != "" {
			site.Note("a collection of the files of a folder was not taken")
			continue
		}
		references = append(references, p.references(collection, "files")...)
	}
	return references
}

// addDownloads adds files as the element downloads (at most 100), with the titles of their uses where they have none.
func (p *planner) addDownloads(conv *siteimport.Converter, site *pageSite, references []*Record) {
	var refs []any
	for _, reference := range references {
		file := p.fileOf(reference.Int("uid_local"))
		if file == nil {
			site.Note("a file that is not in the export was not taken")
			continue
		}
		if ref, ok := p.available(file.Path); ok && len(refs) < 100 {
			describe(file, reference)
			refs = append(refs, ref)
		}
	}
	if len(refs) > 0 {
		conv.Element(yaml.MapSlice{{Key: "type", Value: "downloads"}, {Key: "files", Value: refs}})
	}
}

// ---- Elements that show others ------------------------------------------------------------------------------------

// shortcut converts the element shortcut: the content elements it names (records: "tt_content_12,tt_content_13"),
// in their language, where they are.
func (p *planner) shortcut(conv *siteimport.Converter, site *pageSite, element *Record, lang, depth int) {
	if depth >= maxDepth {
		site.Note("content elements inserted into each other too deeply were not taken")
		return
	}
	refs := element.Rels["records"]
	if len(refs) == 0 { // "tt_content_12,pages_3", or "12,13" (content elements)
		for _, name := range strings.Split(element.Field("records"), ",") {
			name = strings.TrimSpace(name)
			table, cut := "tt_content", strings.LastIndex(name, "_")
			if cut > 0 {
				table = name[:cut]
			}
			if uid, err := strconv.Atoi(name[cut+1:]); err == nil {
				refs = append(refs, Ref{Table: table, UID: uid})
			}
		}
	}
	for _, ref := range refs {
		inserted := p.export.Record(ref.Table, ref.UID)
		switch {
		case inserted == nil:
			site.Note("an inserted content element that is not in the export was not taken")
		case ref.Table == "tt_content":
			p.element(conv, site, p.inLanguage(inserted, lang), lang, depth+1)
		case ref.Table == "pages":
			p.pageContentAt(conv, site, inserted.UID, lang, depth+1)
		}
	}
}

// pageContentAt converts the content elements of another page, as an element shortcut inserts them.
func (p *planner) pageContentAt(conv *siteimport.Converter, site *pageSite, pageUID, lang, depth int) {
	for _, element := range p.content[langKey{pageUID, lang}] {
		if element.Int("colPos") == 0 {
			p.element(conv, site, element, lang, depth)
		}
	}
}

// inLanguage is the translation of a content element into a language, where it has one.
func (p *planner) inLanguage(element *Record, lang int) *Record {
	if lang == 0 || element.Int("sys_language_uid") == lang {
		return element
	}
	for _, candidate := range p.content[langKey{element.Int("pid"), lang}] {
		if candidate.Int("l18n_parent") == element.UID {
			return candidate
		}
	}
	return element
}

// container converts an element that holds others (a grid of the extensions container or gridelements): its
// columns as the element columns where there are two to four, else its elements below each other.
func (p *planner) container(conv *siteimport.Converter, site *pageSite, element *Record, lang, depth int) {
	if depth >= maxDepth {
		site.Note("content elements inserted into each other too deeply were not taken")
		return
	}
	held := append([]*Record(nil), p.inside[element.UID]...)
	if parent := element.Int("l18n_parent"); parent != 0 {
		held = append(held, p.inside[parent]...)
	}
	byColumn := map[int][]*Record{}
	var columns []int
	for _, child := range held {
		if language := child.Int("sys_language_uid"); language != lang && language != -1 {
			continue
		}
		column := child.Int("colPos")
		if child.Field("tx_gridelements_columns") != "" {
			column = child.Int("tx_gridelements_columns")
		}
		if _, known := byColumn[column]; !known {
			columns = append(columns, column)
		}
		byColumn[column] = append(byColumn[column], child)
	}
	sort.Ints(columns)
	if len(columns) < 2 || len(columns) > 4 || conv.InColumn() {
		for _, column := range columns {
			for _, child := range byColumn[column] {
				p.element(conv, site, child, lang, depth+1)
			}
		}
		return
	}
	var out []any
	for _, column := range columns {
		inner := conv.Column()
		for _, child := range byColumn[column] {
			p.element(inner, site, child, lang, depth+1)
		}
		out = append(out, yaml.MapSlice{{Key: "elements", Value: nonNil(inner.Elements())}})
	}
	layout := strings.TrimSuffix(strings.Repeat("1:", len(columns)), ":")
	conv.Element(yaml.MapSlice{
		{Key: "type", Value: "columns"}, {Key: "layout", Value: layout}, {Key: "columns", Value: out},
	})
}

// menu converts a menu of TYPO3: one of the pages below a page as the element page-list, one of chosen pages as a
// list of links. Menus Camus makes in other ways (the sections of the page, a sitemap, related pages) are not taken.
func (p *planner) menu(conv *siteimport.Converter, site *pageSite, element *Record) {
	var chosen []int
	for _, uid := range strings.Split(element.Field("pages"), ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(uid, "pages_"))); err == nil {
			chosen = append(chosen, n)
		}
	}
	ctype := element.Field("CType")
	switch ctype {
	case "menu_subpages", "menu_card_dir", "menu_abstract", "menu_thumbnail_dir":
		below := element.Int("pid")
		if len(chosen) > 0 {
			below = chosen[0]
		}
		folder, ok := p.address[below]
		if !ok {
			site.Note("a menu of pages that were not taken was not taken")
			return
		}
		limit := min(max(len(p.children[below]), 1), 50)
		layout := "list"
		if ctype == "menu_card_dir" || ctype == "menu_thumbnail_dir" {
			layout = "cards"
		}
		conv.Element(yaml.MapSlice{
			{Key: "type", Value: "page-list"}, {Key: "source", Value: "/" + folder}, {Key: "sort", Value: "title"},
			{Key: "limit", Value: limit}, {Key: "layout", Value: layout},
		})
	case "menu_pages", "menu_card_list", "menu_thumbnail_list":
		var items strings.Builder
		for _, uid := range chosen {
			if page := p.export.Record("pages", uid); page != nil {
				items.WriteString(`<li><a href="t3://page?uid=` + strconv.Itoa(uid) + `">` +
					html.EscapeString(titleOf(page)) + "</a></li>")
			}
		}
		if items.Len() > 0 {
			conv.HTML("<ul>" + items.String() + "</ul>")
		}
	default:
		site.Note("the menu " + ctype + " was not taken: Camus makes such lists in other ways")
	}
}

// newsPlugin says what a plugin of the extension news shows: "list" (a list of news), "detail" (one news), "other"
// (a menu of dates, a search, …); "" for an element that is none.
func newsPlugin(element *Record) string {
	name := pluginName(element)
	if !strings.HasPrefix(name, "news_") {
		return ""
	}
	switch name {
	case "news_pi1": // before news 11, the actions of the plugin are in its settings
		flexform := html.UnescapeString(element.Field("pi_flexform"))
		switch {
		case strings.Contains(flexform, "News->list"):
			return "list"
		case strings.Contains(flexform, "News->detail"):
			return "detail"
		case strings.Contains(flexform, "switchableControllerActions"):
			return "other"
		}
		return "list"
	case "news_newsliststicky", "news_newsselectedlist":
		return "list"
	case "news_newsdetail":
		return "detail"
	}
	return "other"
}

// pluginName is the name of the plugin a content element is: its type, or (TYPO3 11 and before) its list_type.
func pluginName(element *Record) string {
	if ctype := element.Field("CType"); ctype != "list" {
		return ctype
	}
	return element.Field("list_type")
}

// newsLimit is the number of news a plugin lists (settings.limit), 0 where it names none.
var newsLimit = regexp.MustCompile(`(?s)index="settings\.limit">\s*<value index="vDEF">\s*(\d+)\s*<`)

// plugin converts a plugin: a list of news as the element article-list; the others are named.
func (p *planner) plugin(conv *siteimport.Converter, site *pageSite, element *Record) {
	name := pluginName(element)
	switch newsPlugin(element) {
	case "list":
		if len(p.news) == 0 {
			site.Note("a list of news was not taken: the export holds no news")
			return
		}
		limit := 10
		if match := newsLimit.FindStringSubmatch(element.Field("pi_flexform")); match != nil {
			if n, _ := strconv.Atoi(match[1]); n > 0 {
				limit = min(n, 50)
			}
		}
		conv.Element(yaml.MapSlice{
			{Key: "type", Value: "article-list"}, {Key: "source", Value: "/" + p.newsFolder},
			{Key: "limit", Value: limit}, {Key: "layout", Value: "list"},
		})
		return
	case "detail":
		return // every news is a page of its own here
	case "other":
		site.Note("the plugin " + name + " of the extension news was not taken")
		return
	}
	switch {
	case strings.HasPrefix(name, "form_"):
		site.Note("a form was not taken: build it again as a page of the type Form")
	case strings.HasPrefix(name, "felogin"):
		site.Note("the sign-in of TYPO3 was not taken: Camus has visitor accounts of its own")
	case strings.HasPrefix(name, "indexedsearch") || strings.HasPrefix(name, "kesearch"):
		site.Note("the search of TYPO3 was not taken: make a search page in Camus")
	default:
		site.Note("the plugin " + name + " was not taken")
	}
}
