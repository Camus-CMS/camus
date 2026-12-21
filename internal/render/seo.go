package render

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"html/template"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/theme"
)

// What search engines read: the files a site makes from its pages (/robots.txt, /sitemap.xml and its parts), and the
// tags in the head of a page (Head). A page leaves search engines with meta.noindex: it says so in its head and in the
// header X-Robots-Tag, and the sitemap leaves it out; it stays reachable all the same.

const (
	descriptionLength = 160  // what search results show of a description, about
	ogImageWidth      = 1280 // the width of the picture of a shared link (services ask for at least 1200)
	sitemapParts      = 50   // the parts a sitemap index names at most
)

// sitemapMax is how many addresses one sitemap holds at most, as many as sitemaps.org allows (a variable for the
// tests).
var sitemapMax = 50000

// NoIndex says whether a page asks to be left out of search engines (meta.noindex: true).
func NoIndex(pageModel *model.Model) bool {
	noIndex, _ := pageModel.Meta["noindex"].(bool)
	return noIndex
}

// Description is what search results and shared links show of a page: its summary, at most about 160 characters; ""
// if it has none.
func Description(pageModel *model.Model) string {
	if text := summary(pageModel); text != "" {
		return theme.Truncate(descriptionLength, text)
	}
	return ""
}

// summary is what a page says of itself in a few sentences: meta.description, or else its short description
// (fields.teaser) or the introduction of an overview (fields.intro); "" if it has none. A feed carries it whole.
func summary(pageModel *model.Model) string {
	for _, value := range []any{pageModel.Meta["description"], pageModel.Fields["teaser"], pageModel.Fields["intro"]} {
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

// SiteFile makes one of the files of a site that search engines ask for (see IsSiteFile): "robots.txt", "sitemap.xml"
// or a part of the sitemap, "sitemap-2.xml". visible says whether a page is shown to anonymous visitors (the rules of
// the server), so that the sitemap lists only those. A sitemap needs the base_url of the site (it holds absolute
// addresses only); without one it is resource.ErrNotFound.
func (e *Env) SiteFile(name string, visible func(publicPath, resourcePath string) bool) (*Output, error) {
	switch name {
	case "robots.txt":
		return e.robots(), nil
	case "sitemap.xml":
		return e.sitemap(visible, 0)
	}
	if part, ok := sitemapPart(name); ok {
		return e.sitemap(visible, part)
	}
	return nil, resource.ErrNotFound
}

// IsSiteFile says whether a site makes a file of the name from its pages (see SiteFile).
func IsSiteFile(name string) bool {
	_, part := sitemapPart(name)
	return name == "robots.txt" || name == "sitemap.xml" || part
}

// sitemapPart is the number of the part of the sitemap of the name: sitemap-1.xml to sitemap-50.xml.
func sitemapPart(name string) (int, bool) {
	rest, prefixed := strings.CutPrefix(name, "sitemap-")
	digits, suffixed := strings.CutSuffix(rest, ".xml")
	if !prefixed || !suffixed {
		return 0, false
	}
	part, err := strconv.Atoi(digits)
	if err != nil || part < 1 || part > sitemapParts || strconv.Itoa(part) != digits {
		return 0, false
	}
	return part, true
}

// AICrawlers are the names (User-agent) of the crawlers that collect texts and images for training AI models, which a
// site that keeps them out (site.Site.BlockAICrawlers) turns away in its robots.txt. Only those that collect: the
// crawlers of search engines, and those that fetch a page because a person asked an assistant about it, stay welcome.
var AICrawlers = []string{
	"GPTBot", "ClaudeBot", "anthropic-ai", "Google-Extended", "Applebot-Extended", "CCBot", "Bytespider",
	"Meta-ExternalAgent", "cohere-training-data-crawler", "Ai2Bot-Dolma", "Diffbot", "ImagesiftBot", "Omgilibot",
	"Timpibot",
}

// robots lets every crawler read everything and names the sitemap (with base_url); a site that keeps the crawlers of AI
// models out (site.Site.BlockAICrawlers) asks them, in a group of their own before, to read nothing. A site that wants
// other rules puts a robots.txt of its own into its root, which is served instead.
func (e *Env) robots() *Output {
	text := "User-agent: *\nAllow: /\n"
	if e.Site.BlockAICrawlers {
		text = "User-agent: " + strings.Join(AICrawlers, "\nUser-agent: ") + "\nDisallow: /\n\n" + text
	}
	if e.Site.BaseURL != "" {
		text += "\nSitemap: " + e.Site.BaseURLOf(e.hostLanguage()) + "/sitemap.xml\n"
	}
	return &Output{Status: 200, ContentType: "text/plain; charset=utf-8", Body: []byte(text)}
}

// sitemap lists the public address of every page of the site (sitemaps.org 0.9) that anonymous visitors see, sorted,
// so that the same pages give the same bytes. Left out are hidden files and folders ("_", "."), redirects, pages with
// meta.noindex and pages that cannot be read; a folder page that a page of the same name shadows (b/index.yaml beside
// b.yaml) is not reachable and is left out too, and so are the pages of a language with hosts of its own on the other
// hosts of the site: its hosts have a sitemap of its own (see site.Site.LanguageHosts). The address of a page with
// versions in other languages names them (xhtml:link, hreflang), as far as a sitemap of the site lists them, and when
// the page last changed (lastmod: since when it is live as it is, see publish.ReleaseDriver.LiveSince; in the
// editorial server when its file was saved).
//
// One sitemap holds at most sitemapMax addresses. A site with more makes /sitemap.xml an index of its parts (part 0 is
// the sitemap itself, see sitemapPart), each with as many: /sitemap-1.xml, /sitemap-2.xml, and so on, at most
// sitemapParts of them.
func (e *Env) sitemap(visible func(publicPath, resourcePath string) bool, part int) (*Output, error) {
	if e.Site.BaseURL == "" {
		return nil, resource.ErrNotFound
	}
	var pages, elsewhere []sitemapPage
	seen := map[string]bool{}
	err := e.walkFiles(e.Site.Root, func(pageModel *model.Model, loaded *resource.Resource) bool {
		publicPath, ok := e.Site.PublicPath(pageModel.Path)
		if !ok || seen[publicPath] {
			return true
		}
		seen[publicPath] = true
		if pageModel.Type != "redirect" && !NoIndex(pageModel) && visible(publicPath, pageModel.Path) {
			page := sitemapPage{path: publicPath, changed: e.changedAt(loaded)}
			if served, _ := e.Site.Served(publicPath); e.onHosts() && served != e.hostLanguage() {
				elsewhere = append(elsewhere, page) // the sitemap of the hosts of its language lists it
			} else {
				pages = append(pages, page)
			}
		}
		return len(pages) < sitemapMax*sitemapParts
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].path < pages[j].path })
	var parts [][]sitemapPage
	for len(pages) > sitemapMax {
		parts, pages = append(parts, pages[:sitemapMax]), pages[sitemapMax:]
	}
	parts = append(parts, pages)
	switch {
	case len(parts) == 1 && part == 0:
		return e.urlset(parts[0], slices.Concat(parts[0], elsewhere)), nil
	case len(parts) > 1 && part == 0:
		return e.sitemapIndex(parts), nil
	case len(parts) > 1 && part <= len(parts):
		return e.urlset(parts[part-1], slices.Concat(slices.Concat(parts...), elsewhere)), nil
	}
	return nil, resource.ErrNotFound
}

// sitemapPage is a page a sitemap lists: its public address, and since when it is as it is (zero: unknown).
type sitemapPage struct {
	path    string
	changed time.Time
}

// liveSince is a source that knows since when its files are live as they are (see publish.ReleaseDriver.LiveSince).
type liveSince interface {
	LiveSince(ctx context.Context, resourcePath string) (time.Time, bool)
}

// changedAt is since when a file is as it is: since it went live so, where the source knows (zero where a release does
// not), else since it was saved.
func (e *Env) changedAt(loaded *resource.Resource) time.Time {
	if source, ok := e.Source.(liveSince); ok {
		at, _ := source.LiveSince(e.Ctx, loaded.Path)
		return at
	}
	return loaded.ModTime
}

// urlset writes a sitemap of the pages; all are the pages of every part and of the sitemaps of the hosts of the other
// languages, whose versions in other languages it names.
func (e *Env) urlset(pages, all []sitemapPage) *Output {
	listed := make(map[string]bool, len(all))
	for _, page := range all {
		listed[page.path] = true
	}
	index := e.translations()
	var body bytes.Buffer
	body.WriteString(xml.Header)
	namespaces := `xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"`
	if index != nil {
		namespaces += ` xmlns:xhtml="http://www.w3.org/1999/xhtml"`
	}
	body.WriteString(`<urlset ` + namespaces + `>` + "\n")
	for _, page := range pages {
		body.WriteString("<url><loc>")
		_ = xml.EscapeText(&body, []byte(e.absPath(page.path)))
		body.WriteString("</loc>")
		writeLastmod(&body, page.changed)
		versions := index.Versions(page.path)
		for _, lang := range e.Site.Languages { // only the versions the sitemap lists itself
			if version, ok := versions[lang]; ok && listed[version] {
				body.WriteString(`<xhtml:link rel="alternate" hreflang="` + lang + `" href="`)
				_ = xml.EscapeText(&body, []byte(e.absPath(version)))
				body.WriteString(`"/>`)
			}
		}
		body.WriteString("</url>\n")
	}
	body.WriteString("</urlset>\n")
	return &Output{Status: 200, ContentType: "application/xml; charset=utf-8", Body: body.Bytes()}
}

// sitemapIndex names the parts of the sitemap, each with the time its newest page last changed.
func (e *Env) sitemapIndex(parts [][]sitemapPage) *Output {
	var body bytes.Buffer
	body.WriteString(xml.Header)
	body.WriteString(`<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for number, pages := range parts {
		var newest time.Time
		for _, page := range pages {
			if page.changed.After(newest) {
				newest = page.changed
			}
		}
		body.WriteString("<sitemap><loc>")
		_ = xml.EscapeText(&body, []byte(e.Site.BaseURLOf(e.hostLanguage())+"/sitemap-"+strconv.Itoa(number+1)+".xml"))
		body.WriteString("</loc>")
		writeLastmod(&body, newest)
		body.WriteString("</sitemap>\n")
	}
	body.WriteString("</sitemapindex>\n")
	return &Output{Status: 200, ContentType: "application/xml; charset=utf-8", Body: body.Bytes()}
}

// writeLastmod writes the time something last changed (W3C Datetime, UTC, to the second); nothing for zero.
func writeLastmod(body *bytes.Buffer, changed time.Time) {
	if !changed.IsZero() {
		body.WriteString("<lastmod>" + changed.UTC().Format(time.RFC3339) + "</lastmod>")
	}
}

// walkPages calls page for every page below dir that can be read, the files of a folder before its subfolders (so that
// b.yaml comes before b/index.yaml), until page returns false. Hidden files and folders are left out.
func (e *Env) walkPages(dir string, page func(*model.Model) bool) error {
	return e.walkFiles(dir, func(pageModel *model.Model, _ *resource.Resource) bool { return page(pageModel) })
}

// walkFiles is walkPages that hands on the file of each page too.
func (e *Env) walkFiles(dir string, page func(*model.Model, *resource.Resource) bool) error {
	_, err := e.walk(dir, page)
	return err
}

func (e *Env) walk(dir string, page func(*model.Model, *resource.Resource) bool) (more bool, err error) {
	entries, err := e.Source.List(e.Ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	var folders []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name, "_") || strings.HasPrefix(entry.Name, ".") {
			continue
		}
		if entry.IsDir {
			folders = append(folders, path.Join(dir, entry.Name))
			continue
		}
		if !model.IsModelFile(entry.Name) || e.unseen(path.Join(dir, entry.Name)) {
			continue
		}
		loaded, err := e.Source.Get(e.Ctx, path.Join(dir, entry.Name))
		if err != nil {
			continue
		}
		if pageModel, err := model.Parse(loaded.Path, loaded.Data); err == nil && !page(pageModel, loaded) {
			return false, nil
		}
	}
	for _, folder := range folders {
		if more, err := e.walk(folder, page); !more || err != nil {
			return false, err
		}
	}
	return true, nil
}

// absPath is the absolute address of a path of the site, escaped as an address must be (base_url; "" without it).
func (e *Env) absPath(sitePath string) string {
	return e.Abs((&url.URL{Path: sitePath}).EscapedPath())
}

// Head writes what search engines and the previews of shared links read in the head of a page: its canonical address,
// its description, whether it may be listed, the address of its feed (an overview), the Open Graph tags (og:…,
// twitter:card) and the structured data of schema.org (see structuredData). Themes put it into their layout after the
// <title>:
//
//	{{.Env.Head .Model (dict "site_name" .Settings.site_title "image" .Settings.logo "logo" .Settings.logo)}}
//
// The options may be left out: site_name (og:site_name, otherwise the name of the site), image (the picture of a shared
// link for a page without one of its own in fields.image, a reference to a raster image), logo (the logo of who
// publishes the site, a reference to an image, for the structured data) and structured_data (false: Head writes none,
// see structuredData). The canonical address, og:url, og:image and the structured data are absolute addresses and need
// the base_url of the site; without it they are left out.
// The canonical address of a list carries the page it shows (?page=2); every other page has its own address. A page
// with versions in other languages names them all (hreflang), the one in the default language also as x-default.
func (e *Env) Head(pageModel *model.Model, opts ...map[string]any) template.HTML {
	var options map[string]any
	if len(opts) > 0 {
		options = opts[0]
	}
	var tags []string
	tag := func(format string, value string) {
		if value != "" {
			tags = append(tags, strings.Replace(format, "%s", template.HTMLEscapeString(value), 1))
		}
	}
	canonical := ""
	var alternates map[string]string
	publicPath, addressed := e.Site.PublicPath(pageModel.Path)
	addressed = addressed && !e.NotFound // the not-found page has no address
	if addressed {
		canonical = e.absPath(publicPath)
		// a list narrowed by a filter is the overview itself, for search engines
		filtered := e.listFilter != nil && e.listFilter.Active()
		if canonical != "" && e.listPage != nil && *e.listPage > 1 && !filtered {
			canonical += "?page=" + strconv.Itoa(*e.listPage)
		}
		alternates = e.alternates(publicPath)
	}
	description := Description(pageModel)
	tag(`<link rel="canonical" href="%s">`, canonical)
	for _, lang := range e.Site.Languages { // the versions of the page in the languages of the site
		if address := alternates[lang]; address != "" {
			tags = append(tags,
				`<link rel="alternate" hreflang="`+lang+`" href="`+template.HTMLEscapeString(address)+`">`)
		}
	}
	if address := alternates[e.Site.Language()]; address != "" {
		tag(`<link rel="alternate" hreflang="x-default" href="%s">`, address)
	}
	tag(`<meta name="description" content="%s">`, description)
	if NoIndex(pageModel) {
		tags = append(tags, `<meta name="robots" content="noindex">`)
	}
	if alternate := e.feedAlternate(pageModel); alternate != "" {
		tags = append(tags, alternate)
	}

	ogType := "website"
	if pageModel.Type == "article" {
		ogType = "article"
	}
	siteName := optString(options, "site_name", "")
	if siteName == "" {
		siteName = e.Site.Name
	}
	tag(`<meta property="og:type" content="%s">`, ogType)
	tag(`<meta property="og:site_name" content="%s">`, siteName)
	tag(`<meta property="og:title" content="%s">`, pageModel.Title)
	tag(`<meta property="og:description" content="%s">`, description)
	tag(`<meta property="og:url" content="%s">`, canonical)
	image := e.ogImage(pageModel, options, tag)
	// When the article appeared: a date alone, or with its time and the offset of the site's time zone.
	published, dateOnly, dated := model.ParseTime(pageModel.Meta["date"], e.Site.Location())
	if dated && ogType == "article" {
		value := published.Format(time.RFC3339)
		if dateOnly {
			value = published.Format(time.DateOnly)
		}
		tag(`<meta property="article:published_time" content="%s">`, value)
	}
	card := "summary"
	if image != "" {
		card = "summary_large_image"
	}
	tag(`<meta name="twitter:card" content="%s">`, card)
	if addressed && options["structured_data"] != false {
		logo, _ := options["logo"].(string)
		if script := e.structuredData(pageModel, publicPath, siteName, logo); script != "" {
			tags = append(tags, script)
		}
	}
	// the look of the styles of the core the theme leaves to it (see theme.Styles)
	if css := e.Theme.StyleSheet(); css != "" {
		tags = append(tags, "<style>"+css+"</style>")
	}
	return template.HTML(strings.Join(tags, "\n")) //nolint:gosec // G203: every value is escaped above
}

// ogImage writes the tags of the picture of a shared page (its own image, else the one of the theme in options) and
// returns its address, "" if there is none.
func (e *Env) ogImage(pageModel *model.Model, options map[string]any, tag func(format, value string)) string {
	image, size := e.shareImage(pageModel.Fields["image"], true)
	alt := ""
	if image != "" {
		// describes the page's own image, not the theme's
		alt = e.AltText(pageModel.Fields["image"], pageModel.Fields["image_alt"])
	} else {
		image, size = e.shareImage(options["image"], false)
	}
	tag(`<meta property="og:image" content="%s">`, image)
	if size != nil {
		tag(`<meta property="og:image:width" content="%s">`, strconv.Itoa(size.Width))
		tag(`<meta property="og:image:height" content="%s">`, strconv.Itoa(size.Height))
	}
	tag(`<meta property="og:image:alt" content="%s">`, strings.TrimSpace(alt))
	return image
}

// shareImage is the absolute address of the picture of a shared link: a variant about 1280 pixels wide of a raster
// image of the site (services show neither SVG nor PDF), and its size when it is known; "" for anything else, and
// without base_url. cropped: the page's own image, cut to the shape services show (media.ShareRatio, 1200 × 630)
// around its focal point, instead of theirs around the middle; the fallback of the theme (a logo, say) stays whole.
func (e *Env) shareImage(target any, cropped bool) (string, *media.Size) {
	sitePath, _, ok := e.mediaRef(target)
	if !ok || !media.IsRaster(sitePath) || e.Site.BaseURL == "" {
		return "", nil
	}
	var ratio []string
	if cropped {
		ratio = []string{media.ShareRatio.String()}
	}
	address := e.absoluteMedia(e.ImageURL(target, ogImageWidth, ratio...))
	whole := e.ImageSize(target, ratio...)
	if whole == nil {
		return address, nil
	}
	width := min(e.r.variants.SnapWidth(ogImageWidth), whole.Width) // as ImageURL chooses it
	return address, &media.Size{Width: width, Height: max(1, (whole.Height*width+whole.Width/2)/whole.Width)}
}

// absoluteMedia turns the address of a media file or of an image variant, with its query, into an absolute one: the
// path of the site, not that of a preview, or the address on the hosts the output is for (see fileAddress); "" without
// base_url.
func (e *Env) absoluteMedia(address string) string {
	if address == "" || e.Site.BaseURL == "" {
		return ""
	}
	if strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "http://") {
		return address // on the hosts of another language
	}
	filePath, query, _ := strings.Cut(strings.TrimPrefix(address, e.linkBase), "?")
	absolute := e.absPath(filePath)
	if e.onHosts() { // a path on the hosts the output is for
		absolute = e.Site.BaseURLOf(e.hostLanguage()) + (&url.URL{Path: filePath}).EscapedPath()
	}
	if query != "" {
		absolute += "?" + query
	}
	return absolute
}
