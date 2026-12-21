package render

import (
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
)

// FeedHandler delivers an overview as a feed (RSS 2.0, "…/posts.rss"): an article overview its articles, the newest
// first, an event overview the events of its phase, in its order, and an overview of an extension the pages its
// definition names (see schema.TypeDef.Feed), the newest first. Feed readers subscribe to it, and the services that
// post to social networks (n8n, Make, Zapier, IFTTT …) take every new entry from it: its title, its text, its address
// and its picture. RSS and not Atom, because these services read the picture of an entry from <enclosure> and
// <media:content>, which Atom does not have, and podcast apps read the audio of an episode from <enclosure> (see
// podcast.go). A feed holds absolute addresses only and so needs the base_url of the site; without one it is a 404.
type FeedHandler struct{}

// Name names the handler in logs.
func (FeedHandler) Name() string { return "feed" }

// Match takes the view "rss" of the overviews with a feed.
func (FeedHandler) Match(env *Env, view string, pageModel *model.Model) bool {
	return view == "rss" && env.hasFeed(pageModel)
}

// hasFeed says whether a page is an overview with a feed: of articles, of events, or of the type of an extension that
// names a feed in its definition (the episodes of a podcast).
func (e *Env) hasFeed(pageModel *model.Model) bool {
	if pageModel.Type == "article-list" || pageModel.Type == "event-list" {
		return true
	}
	def, ok := e.registry().Type(pageModel.Type)
	return ok && def.Feed != nil
}

// FeedURL is the public address of the feed of an overview, absolute with the base_url of the site: the one podcast
// apps and feed readers subscribe to, for a link to copy ("" for a page without a feed, and without base_url).
func (e *Env) FeedURL(target any) string {
	publicPath, ok := e.feedPublicPath(target)
	if !ok {
		return ""
	}
	return e.absPath(feedPath(publicPath))
}

// FeedLink is the address of the feed of an overview on the server that shows the page, for a link to open it: an
// editor in the editorial UI sees the feed of the working tree (in the preview under its prefix), a visitor that of the
// site. "" for a page without a feed, and without base_url, which the feed needs. With FeedURL beside it:
//
//	{{with .Env.FeedLink .Model}}<a href="{{.}}" data-copy="{{$.Env.FeedURL $.Model}}">RSS</a>{{end}}
func (e *Env) FeedLink(target any) string {
	publicPath, ok := e.feedPublicPath(target)
	if !ok {
		return ""
	}
	return e.href(feedPath(publicPath))
}

// feedPublicPath is the public path of an overview with a feed; false for any other page, and without base_url.
func (e *Env) feedPublicPath(target any) (string, bool) {
	pageModel, err := e.resolve(target)
	if err != nil || pageModel == nil || !e.hasFeed(pageModel) || e.Site.BaseURL == "" {
		return "", false
	}
	return e.Site.PublicPath(pageModel.Path)
}

const (
	feedMax         = 100 // entries of a feed at most (without paging)
	feedContentType = "application/rss+xml; charset=utf-8"
)

// Handle writes the articles or the events of the overview as a feed.
func (FeedHandler) Handle(env *Env, _ string, pageModel *model.Model) (*Output, error) {
	publicPath, ok := env.Site.PublicPath(pageModel.Path)
	if !ok || env.Site.BaseURL == "" {
		return &Output{
			Status:      404,
			ContentType: "text/plain; charset=utf-8",
			Body:        []byte("a feed needs the public address of the site (base_url)\n"),
		}, nil
	}
	var items []feedItem
	switch pageModel.Type {
	case "article-list":
		articles, err := env.Articles(optText(pageModel.Fields, "source", "/"), feedMax)
		if err != nil {
			return nil, err
		}
		for _, article := range articles {
			if item, ok := env.feedItem(article, ""); ok {
				items = append(items, item)
			}
		}
	case "event-list":
		pg, err := env.events(map[string]any{
			"source":   pageModel.Fields["source"],
			"phase":    pageModel.Fields["phase"],
			"per_page": feedMax,
			"page":     1,
		}, feedMax, false)
		if err != nil {
			return nil, err
		}
		for _, event := range pg.Items {
			if item, ok := env.feedItem(event.Model, eventLine(env, event)); ok {
				items = append(items, item)
			}
		}
	default:
		entries, err := env.feedEntries(pageModel)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if item, ok := env.feedItem(entry, ""); ok {
				items = append(items, item)
			}
		}
	}
	channel := feedChannel{
		Title:       env.feedTitle(pageModel),
		Link:        env.absPath(publicPath),
		Self:        env.absPath(feedPath(publicPath)),
		Description: summary(pageModel),
		Language:    env.language(),
	}
	if channel.Description == "" {
		channel.Description = channel.Title
	}
	if slices.ContainsFunc(items, func(item feedItem) bool { return item.Episode != nil }) {
		channel.Podcast = env.podcast(pageModel)
	}
	return &Output{Status: 200, ContentType: feedContentType, Body: buildRSS(channel, items)}, nil
}

// feedEntries are the pages the feed of an overview of an extension lists: those of the types its definition names, in
// the folder of its field "source" (in its own folder without one), the newest first, at most feedMax.
func (e *Env) feedEntries(pageModel *model.Model) ([]*model.Model, error) {
	def, _ := e.registry().Type(pageModel.Type)
	if def.Feed == nil {
		return nil, nil
	}
	source := e.feedFolder(pageModel)
	var out []*model.Model
	for _, typ := range slices.Compact(slices.Sorted(slices.Values(def.Feed.Types))) {
		found, err := e.children(source, typ, 0)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	e.sortNewest(out)
	if len(out) > feedMax {
		out = out[:feedMax]
	}
	return out, nil
}

// feedFolder is the content path of the folder whose pages the feed of an overview of an extension lists: that of its
// field "source", or its own folder.
func (e *Env) feedFolder(pageModel *model.Model) string {
	if source := optText(pageModel.Fields, "source", ""); source != "" {
		return e.version(path.Clean("/" + source))
	}
	return path.Dir(strings.TrimPrefix(pageModel.Path, e.Site.Root))
}

// FeedOf is the overview of an extension whose feed lists a page, such as the podcast of an episode, for a view to show
// its cover and to lead back to it; nil if there is none. It is looked for in the folder of the page and in those above
// it, as their index page or a page directly in them:
//
//	{{with .Env.FeedOf .Model}}<a href="{{$.Env.URL .}}">{{.Title}}</a>{{end}}
func (e *Env) FeedOf(target any) (*model.Model, error) {
	pageModel, err := e.resolve(target)
	if errors.Is(err, resource.ErrNotFound) || errors.Is(err, model.ErrInvalid) || pageModel == nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	folder := path.Dir(strings.TrimPrefix(pageModel.Path, e.Site.Root))
	if name := path.Base(pageModel.Path); strings.TrimSuffix(strings.TrimSuffix(name, ".yaml"), ".yml") == "index" {
		folder = path.Dir(folder) // a page that is a folder of its own lies in the folder above
	}
	for dir := folder; ; dir = path.Dir(dir) {
		candidates, err := e.children(dir, "", 0)
		if err != nil {
			return nil, err
		}
		if index, err := e.load(dir); err == nil {
			if shown, ok := e.inList(index); ok {
				candidates = append(candidates, shown)
			}
		}
		for _, candidate := range candidates {
			def, ok := e.registry().Type(candidate.Type)
			if ok && def.Feed != nil && slices.Contains(def.Feed.Types, pageModel.Type) &&
				e.feedFolder(candidate) == folder {
				return candidate, nil
			}
		}
		if dir == "/" {
			return nil, nil
		}
	}
}

// feedPath is the address of the feed of an overview: its own with ".rss" ("/index.rss" for the home page, since
// "/.rss" would be hidden).
func feedPath(publicPath string) string {
	if publicPath == "/" {
		publicPath = "/index"
	}
	return publicPath + ".rss"
}

// feedTitle names the feed of an overview, as a feed reader lists it: its title and the name of the site
// (settings.site_title, otherwise the title of the site definition, otherwise its name).
func (e *Env) feedTitle(pageModel *model.Model) string {
	fallback := e.Site.Title
	if fallback == "" {
		fallback = e.Site.Name
	}
	siteTitle := optString(e.Settings, "site_title", fallback)
	if pageModel.Title == "" || pageModel.Title == siteTitle {
		return siteTitle
	}
	return pageModel.Title + " · " + siteTitle
}

// feedAlternate is the tag in the head of an overview by which feed readers and services find its feed; "" for any
// other page and without base_url.
func (e *Env) feedAlternate(pageModel *model.Model) string {
	publicPath, ok := e.Site.PublicPath(pageModel.Path)
	if !ok || e.NotFound || !e.hasFeed(pageModel) || e.Site.BaseURL == "" {
		return ""
	}
	return fmt.Sprintf(`<link rel="alternate" type="application/rss+xml" title="%s" href="%s">`,
		template.HTMLEscapeString(e.feedTitle(pageModel)), template.HTMLEscapeString(e.absPath(feedPath(publicPath))))
}

// eventLine says when and where an event takes place, for the text of its entry: "Sa., 24. Oktober 2026, 20:00 Uhr ·
// Stadthalle". A post in a social network shows the text of the entry, not the page.
func eventLine(env *Env, event *Event) string {
	line := env.When(event.Model.Fields["start"], event.Model.Fields["end"])
	if event.Rule != nil { // the date that runs now or comes next, and the rule
		loc := env.Site.Location()
		date := seriesDate(event.Model, event.span(), loc, "start", "end")
		line = env.When(date.Fields["start"], date.Fields["end"]) + " · " + env.Repeats(event)
	}
	if where := optText(event.Model.Fields, "location", ""); where != "" {
		line += " · " + where
	}
	return line
}

type feedChannel struct {
	Title, Link, Self, Description, Language string
	Podcast                                  *feedPodcast // a feed of episodes (see podcast.go)
}

type feedItem struct {
	Title, Link, GUID, Date, Author, Text string
	Categories                            []string
	Image, ImageType, ImageAlt            string
	Episode                               *feedEpisode // an entry with audio (see podcast.go)
}

// feedItem makes the entry of a page; lead goes before its text (the time and the place of an event). ok is false for
// a page without a public address.
func (e *Env) feedItem(pageModel *model.Model, lead string) (item feedItem, ok bool) {
	publicPath, ok := e.Site.PublicPath(pageModel.Path)
	if !ok {
		return item, false
	}
	item = feedItem{
		Title:  pageModel.Title,
		Link:   e.absPath(publicPath),
		GUID:   pageUID(e, pageModel),
		Author: optText(pageModel.Meta, "author", ""),
		Text:   summary(pageModel),
	}
	if lead != "" {
		item.Text = strings.TrimSpace(lead + "\n\n" + item.Text)
	}
	// The date the article appeared (meta.date). Events have none: their start is no date of publication, and a feed
	// reader would sort an announcement for next year above today's news.
	if moment, _, ok := model.ParseTime(pageModel.Meta["date"], e.Site.Location()); ok {
		item.Date = moment.Format(time.RFC1123Z)
	}
	if tags, ok := pageModel.Meta["tags"].([]any); ok {
		for _, tag := range tags {
			if text := strings.TrimSpace(fmt.Sprint(orEmpty(tag))); text != "" {
				item.Categories = append(item.Categories, text)
			}
		}
	}
	if category := optText(pageModel.Fields, "category", ""); category != "" {
		item.Categories = append(item.Categories, category)
	}
	item.Image, item.ImageType = e.feedImage(pageModel.Fields["image"])
	if item.Image != "" {
		item.ImageAlt = e.AltText(pageModel.Fields["image"], pageModel.Fields["image_alt"])
	}
	if item.Episode = e.episode(pageModel); item.Episode != nil {
		item.Text = strings.TrimSpace(item.Text + "\n\n" + item.Episode.chapterLines())
	}
	return item, true
}

// feedImage is the absolute address of the picture of an entry and its media type: a JPEG about 1280 pixels wide of a
// raster image of the site, since the services that post it accept JPEG everywhere (Instagram nothing else), in a
// shape all of them take (see postImageURL). Without image variants it is the original. "" for anything else (SVG,
// PDF, a missing file).
func (e *Env) feedImage(target any) (address, mediaType string) {
	sitePath, _, ok := e.mediaRef(target)
	if !ok || !media.IsRaster(sitePath) {
		return "", ""
	}
	address = e.absoluteMedia(e.postImageURL(target))
	if address == "" {
		return "", ""
	}
	mediaType = media.ContentType(sitePath)
	if parsed, err := url.Parse(address); err == nil && parsed.Query().Get("fmt") == "jpeg" {
		mediaType = "image/jpeg"
	}
	return address, mediaType
}

// postImageURL is the address of the picture of a post: a JPEG of the image about 1280 pixels wide. An image narrower
// than 4:5 or wider than 40:21, which Instagram refuses, is set whole into the nearer of the two on a blurred copy of
// itself (see media.PostRatio), so that nothing of a poster is cut away; one between them stays as it is, and so does
// every image while crops are switched off.
func (e *Env) postImageURL(target any) string {
	image, ok := e.pick(target, nil)
	if !ok {
		return e.MediaURL(target)
	}
	if shape := media.PostRatio(image.size); !shape.IsZero() {
		if allowed, ok := e.r.variants.Ratio(shape.String()); ok {
			image.ratio, image.contain, image.size = allowed, true, allowed.Contain(image.size)
		}
	}
	return e.sizedURL(target, image, ogImageWidth, "jpeg")
}

// buildRSS writes a feed (RSS 2.0). It holds no time of its own (no lastBuildDate), so the same content always gives
// the same bytes, which keeps ETag and cache stable. The enclosure of an entry is its picture, and the audio of an
// episode, which then takes its place (an entry has one); the length of a picture is 0: it is not known before the
// picture is made, and the RSS Best Practices Profile asks for 0 then.
func buildRSS(channel feedChannel, items []feedItem) []byte {
	var out strings.Builder
	elem := func(indent, tag, text string) { // tag: the name, perhaps with attributes
		if text != "" {
			name, _, _ := strings.Cut(tag, " ")
			out.WriteString(indent + "<" + tag + ">" + xmlText(text) + "</" + name + ">\n")
		}
	}
	out.WriteString(xml.Header)
	out.WriteString(`<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom"` +
		` xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:media="http://search.yahoo.com/mrss/"`)
	if channel.Podcast != nil {
		out.WriteString(` xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"` +
			` xmlns:psc="http://podlove.org/simple-chapters"`)
	}
	out.WriteString(">\n")
	out.WriteString("<channel>\n")
	elem("  ", "title", channel.Title)
	elem("  ", "link", channel.Link)
	elem("  ", "description", channel.Description)
	elem("  ", "language", channel.Language)
	out.WriteString(`  <atom:link rel="self" type="application/rss+xml" href="` + xmlAttr(channel.Self) + `"/>` + "\n")
	elem("  ", "generator", "Camus")
	if channel.Podcast != nil {
		writePodcast(&out, channel, elem)
	}
	for _, item := range items {
		out.WriteString("  <item>\n")
		elem("    ", "title", item.Title)
		elem("    ", "link", item.Link)
		out.WriteString(`    <guid isPermaLink="false">` + xmlText(item.GUID) + "</guid>\n")
		elem("    ", "pubDate", item.Date)
		elem("    ", "dc:creator", item.Author)
		for _, category := range item.Categories {
			elem("    ", "category", category)
		}
		elem("    ", "description", item.Text)
		if item.Episode != nil {
			writeEpisode(&out, item.Episode, elem)
		}
		if item.Image != "" {
			image, imageType := xmlAttr(item.Image), xmlAttr(item.ImageType)
			if item.Episode == nil {
				out.WriteString(`    <enclosure url="` + image + `" length="0" type="` + imageType + `"/>` + "\n")
			}
			out.WriteString(`    <media:content url="` + image + `" type="` + imageType + `" medium="image"`)
			if item.ImageAlt != "" {
				out.WriteString(">\n")
				elem("      ", `media:description type="plain"`, item.ImageAlt)
				out.WriteString("    </media:content>\n")
			} else {
				out.WriteString("/>\n")
			}
		}
		out.WriteString("  </item>\n")
	}
	out.WriteString("</channel>\n</rss>\n")
	return []byte(out.String())
}

// xmlText escapes the text of an element. Characters XML does not allow become U+FFFD; line breaks and tabs stay as
// they are (xml.EscapeText writes them as references, which says the same less readably).
func xmlText(text string) string {
	return xmlBreaks.Replace(xmlAttr(text))
}

var xmlBreaks = strings.NewReplacer("&#xA;", "\n", "&#x9;", "\t")

// xmlAttr escapes the value of an attribute, line breaks included.
func xmlAttr(value string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(value))
	return out.String()
}
