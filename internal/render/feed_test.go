package render

import (
	"encoding/xml"
	"slices"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/resource"
)

// rssDoc is what the tests read back from a feed; parsing it also proves that it is well-formed XML.
type rssDoc struct {
	XMLName xml.Name `xml:"rss"`
	Channel struct {
		Title string `xml:"title"`
		// <link> and <atom:link rel="self">: the decoder tells them apart by their name space only in one list
		Links []struct {
			XMLName xml.Name
			Href    string `xml:"href,attr"`
			Text    string `xml:",chardata"`
		} `xml:"link"`
		Description string `xml:"description"`
		Items       []struct {
			Title       string   `xml:"title"`
			Link        string   `xml:"link"`
			GUID        string   `xml:"guid"`
			PubDate     string   `xml:"pubDate"`
			Creator     string   `xml:"http://purl.org/dc/elements/1.1/ creator"`
			Categories  []string `xml:"category"`
			Description string   `xml:"description"`
			Enclosure   *struct {
				URL    string `xml:"url,attr"`
				Length string `xml:"length,attr"`
				Type   string `xml:"type,attr"`
			} `xml:"enclosure"`
			Media *struct {
				URL         string `xml:"url,attr"`
				Type        string `xml:"type,attr"`
				Description string `xml:"http://search.yahoo.com/mrss/ description"`
			} `xml:"http://search.yahoo.com/mrss/ content"`
		} `xml:"item"`
	} `xml:"channel"`
}

func readFeed(t *testing.T, out *Output) rssDoc {
	t.Helper()
	if out.Status != 200 || out.ContentType != "application/rss+xml; charset=utf-8" {
		t.Fatalf("a feed: %d %s %s", out.Status, out.ContentType, out.Body)
	}
	var doc rssDoc
	if err := xml.Unmarshal(out.Body, &doc); err != nil {
		t.Fatalf("not well-formed: %v\n%s", err, out.Body)
	}
	return doc
}

// An article overview gives its articles as a feed, the newest first, each with what a post in a social network needs:
// title, address, text and a picture a service can take (a raster image, not SVG).
func TestFeedOfAnArticleOverview(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/posts/index.yaml": []byte("type: article-list\ntitle: Posts\nfields:\n  source: /posts\n  per_page: 1\n" +
			"  intro: News from the club.\n"),
		"/sites/demo/posts/old.yaml": []byte("type: article\ntitle: Old\nmeta:\n  date: \"2026-09-01\"\n" +
			"fields:\n  teaser: No picture.\n  image: ref:/media/logo.svg\n"),
		"/sites/demo/posts/new.yaml": []byte("type: article\ntitle: Rock & <Pop>\nmeta:\n  date: \"2026-10-18\"\n" +
			"  author: Editorial Team\n  tags: [Music, Summer]\nfields:\n  teaser: \"Line one\\nLine two & more\"\n" +
			"  image: ref:/media/cover.jpg\n  image_alt: A stage\n"),
		"/sites/demo/posts/middle.yaml": []byte("type: article\ntitle: Middle\nmeta:\n  date: \"2026-10-01\"\n" +
			"fields:\n  image: ref:/media/poster.png\n"),
		"/sites/demo/posts/page.yaml":  []byte("type: page\ntitle: No news\n"),
		"/sites/demo/media/cover.jpg":  []byte("jpeg"),
		"/sites/demo/media/poster.png": []byte("png"),
		"/sites/demo/media/logo.svg":   []byte("<svg/>"),
	}
	env := seoEnv(t, files, "https://example.org")
	env.Settings = map[string]any{"site_title": "Arts Club"}
	overview := page(t, "/sites/demo/posts/index.yaml", string(files["/sites/demo/posts/index.yaml"]))
	out, err := FeedHandler{}.Handle(env, "rss", overview)
	if err != nil {
		t.Fatal(err)
	}
	doc := readFeed(t, out)
	channel := doc.Channel
	links := map[string]string{}
	for _, link := range channel.Links {
		links[link.XMLName.Space] = link.Text + link.Href
	}
	if channel.Title != "Posts · Arts Club" || links[""] != "https://example.org/posts" ||
		links["http://www.w3.org/2005/Atom"] != "https://example.org/posts.rss" || channel.Description != "News from the club." {
		t.Errorf("channel: %+v", channel)
	}
	var titles []string
	for _, item := range channel.Items {
		titles = append(titles, item.Title)
	}
	if strings.Join(titles, "|") != "Rock & <Pop>|Middle|Old" {
		t.Errorf("every article, the newest first, beyond the limit of the overview and without the page: %v", titles)
	}

	newest := channel.Items[0]
	if newest.Link != "https://example.org/posts/new" || newest.GUID != pageUID(env, page(t, "/sites/demo/posts/new.yaml", "type: article\ntitle: x\n")) ||
		newest.PubDate != "Sun, 18 Oct 2026 00:00:00 +0000" || newest.Creator != "Editorial Team" ||
		strings.Join(newest.Categories, ",") != "Music,Summer" || newest.Description != "Line one\nLine two & more" {
		t.Errorf("the newest entry: %+v", newest)
	}
	if newest.Enclosure == nil || newest.Enclosure.URL != "https://example.org/media/cover.jpg" ||
		newest.Enclosure.Type != "image/jpeg" || newest.Enclosure.Length != "0" {
		t.Errorf("its picture (the original, without image variants): %+v", newest.Enclosure)
	}
	if newest.Media == nil || newest.Media.URL != newest.Enclosure.URL || newest.Media.Description != "A stage" {
		t.Errorf("the picture once more for Media RSS, with its description: %+v", newest.Media)
	}
	if middle := channel.Items[1]; middle.Enclosure == nil || middle.Enclosure.Type != "image/png" || middle.Media.Description != "" {
		t.Errorf("without image variants a PNG stays a PNG: %+v %+v", middle.Enclosure, middle.Media)
	}
	if oldest := channel.Items[2]; oldest.Enclosure != nil || oldest.Media != nil {
		t.Errorf("no picture a service cannot show (SVG): %+v", oldest)
	}
	if !strings.Contains(string(out.Body), "Line one\nLine two &amp; more") {
		t.Errorf("line breaks stay readable, & is escaped:\n%s", out.Body)
	}

	again, _ := FeedHandler{}.Handle(env, "rss", overview)
	if string(again.Body) != string(out.Body) {
		t.Error("the same content gives the same bytes (ETag, cache)")
	}
}

// An event overview gives the events of its phase as a feed: the text says when and where, and an entry has no date of
// publication (its start is none). The feed expires when the next event starts, like the overview.
func TestFeedOfAnEventOverview(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/events/index.yaml": []byte("type: event-list\ntitle: Program\nfields:\n  source: /events\n  phase: upcoming\n"),
		"/sites/demo/events/past.yaml": []byte("type: event\ntitle: Past\nfields:\n  start: \"2026-10-01T20:00\"\n" +
			"  location: Hall\n"),
		"/sites/demo/events/market.yaml": []byte("type: event\ntitle: Autumn Market\nfields:\n  start: \"2026-10-24T10:00\"\n" +
			"  end: \"2026-10-24T18:00\"\n  location: Market Square\n  category: Market\n  teaser: Apples and music.\n"),
		"/sites/demo/events/concert.yaml": []byte("type: event\ntitle: Concert\nfields:\n  start: \"2026-11-07\"\n"),
	}
	env := seoEnv(t, files, "https://example.org")
	env.SetRequest(at("2026-10-18T12:00").UTC(), "/events.rss", 1)
	overview := page(t, "/sites/demo/events/index.yaml", string(files["/sites/demo/events/index.yaml"]))
	out, err := FeedHandler{}.Handle(env, "rss", overview)
	if err != nil {
		t.Fatal(err)
	}
	items := readFeed(t, out).Channel.Items
	if len(items) != 2 || items[0].Title != "Autumn Market" || items[1].Title != "Concert" {
		t.Fatalf("the upcoming events in the order of the overview: %+v", items)
	}
	if items[0].Description != "Sat, 24 October 2026, 10 am–6 pm · Market Square\n\nApples and music." ||
		items[1].Description != "Sat, 7 November 2026" {
		t.Errorf("when and where, then the teaser: %q / %q", items[0].Description, items[1].Description)
	}
	if items[0].PubDate != "" || strings.Join(items[0].Categories, ",") != "Market" {
		t.Errorf("no date of publication, the category of the event: %+v", items[0])
	}
	if env.ValidUntil().IsZero() {
		t.Error("the feed changes when the market starts")
	}
}

// A feed holds absolute addresses only: without base_url there is none, and the head of a page names none.
func TestFeedNeedsTheAddressOfTheSite(t *testing.T) {
	overview := page(t, "/sites/demo/index.yaml", "type: article-list\ntitle: Start\nfields:\n  source: /posts\n")
	env := seoEnv(t, map[string][]byte{}, "")
	out, err := FeedHandler{}.Handle(env, "rss", overview)
	if err != nil || out.Status != 404 || !strings.Contains(string(out.Body), "base_url") {
		t.Errorf("without base_url: %+v %v", out, err)
	}
	if head := string(env.Head(overview)); strings.Contains(head, "alternate") {
		t.Errorf("no feed in the head without base_url:\n%s", head)
	}
	if !(FeedHandler{}).Match(env, "rss", overview) || (FeedHandler{}).Match(env, "rss", page(t, "/sites/demo/a.yaml", "type: article\ntitle: A\n")) {
		t.Error("only overviews have a feed")
	}
}

// Feed readers and services find the feed of an overview by its head; an article names none.
func TestHeadNamesTheFeedOfAnOverview(t *testing.T) {
	env := seoEnv(t, map[string][]byte{}, "https://example.org")
	home := page(t, "/sites/demo/index.yaml", "type: event-list\ntitle: Arts Club\nfields:\n  source: /events\n")
	if head := string(env.Head(home)); !strings.Contains(head,
		`<link rel="alternate" type="application/rss+xml" title="Arts Club · demo" href="https://example.org/index.rss">`) {
		t.Errorf("the home page names /index.rss, the name of the site serves without settings:\n%s", head)
	}
	env.Settings = map[string]any{"site_title": "Arts Club & Friends"}
	posts := page(t, "/sites/demo/posts/index.yaml", "type: article-list\ntitle: Posts\nfields:\n  source: /posts\n")
	if head := string(env.Head(posts)); !strings.Contains(head,
		`<link rel="alternate" type="application/rss+xml" title="Posts · Arts Club &amp; Friends" href="https://example.org/posts.rss">`) {
		t.Errorf("an overview names its feed:\n%s", head)
	}
	if head := string(env.Head(page(t, "/sites/demo/posts/a.yaml", "type: article\ntitle: A\n"))); strings.Contains(head, "alternate") {
		t.Errorf("an article names no feed:\n%s", head)
	}
}

// The picture of a post must have a shape every service takes (Instagram: 4:5 to 1.91:1). One that is too narrow or too
// wide, a poster say, is set whole into the nearer of them on a blurred copy of itself, so that nothing of it is cut
// away; one between them stays as it is, and so does every picture while crops are switched off.
func TestFeedPicturesHaveAShapeEveryServiceTakes(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/posts/index.yaml": []byte("type: article-list\ntitle: Posts\nfields:\n  source: /posts\n"),
		"/sites/demo/posts/poster.yaml": []byte("type: article\ntitle: Poster\nmeta:\n  date: \"2026-10-03\"\n" +
			"fields:\n  image: ref:/media/poster.jpg\n"),
		"/sites/demo/posts/photo.yaml": []byte("type: article\ntitle: Photo\nmeta:\n  date: \"2026-10-02\"\n" +
			"fields:\n  image: ref:/media/photo.jpg\n"),
		"/sites/demo/posts/band.yaml": []byte("type: article\ntitle: Band\nmeta:\n  date: \"2026-10-01\"\n" +
			"fields:\n  image: ref:/media/band.jpg\n"),
		"/sites/demo/media/poster.jpg":            encoded(t, 500, 1000, false),
		"/sites/demo/media/_meta/poster.jpg.yaml": []byte("focus: 20% 10%\n"),
		"/sites/demo/media/photo.jpg":             encoded(t, 1600, 900, false),
		"/sites/demo/media/band.jpg":              encoded(t, 600, 200, false),
	}
	env := seoEnv(t, files, "https://example.org")
	env.Source = versioned{resource.NewMem(files)}
	version := func(name string) string {
		v, _ := env.Source.(versioned).Version(env.Ctx, "/sites/demo/media/"+name)
		return v
	}
	pictures := func(config media.Config) ([]string, []media.Spec) {
		t.Helper()
		variants, err := media.NewVariants(config)
		if err != nil {
			t.Fatal(err)
		}
		env.r = New(nil, nil, variants)
		env.mediaMemo = &mediaMemo{}
		var used []media.Spec
		env.useVariant = func(_, _ string, spec media.Spec) { used = append(used, spec) }
		out, err := FeedHandler{}.Handle(env, "rss", page(t, "/sites/demo/posts/index.yaml", string(files["/sites/demo/posts/index.yaml"])))
		if err != nil {
			t.Fatal(err)
		}
		var addresses []string
		for _, item := range readFeed(t, out).Channel.Items {
			if item.Enclosure == nil || item.Enclosure.Type != "image/jpeg" {
				t.Fatalf("every entry has a JPEG: %+v", item)
			}
			addresses = append(addresses, item.Enclosure.URL)
		}
		return addresses, used
	}

	got, used := pictures(media.Config{})
	want := []string{
		"https://example.org/media/poster.jpg?ar=4x5&fit=contain&fmt=jpeg&v=" + version("poster.jpg"), // 800x1000, whatever its focal point
		"https://example.org/media/photo.jpg?w=1280&fmt=jpeg&v=" + version("photo.jpg"),
		"https://example.org/media/band.jpg?ar=40x21&fit=contain&fmt=jpeg&v=" + version("band.jpg"),
	}
	if !slices.Equal(got, want) {
		t.Errorf("the pictures of the posts:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !slices.Contains(used, media.Spec{Format: "jpeg", Ratio: media.PostTall, Contain: true}) {
		t.Errorf("a publish makes the poster in 4:5: %+v", used)
	}

	got, _ = pictures(media.Config{Ratios: []string{}})
	if strings.Contains(strings.Join(got, " "), "ar=") {
		t.Errorf("no crops, nothing set into another shape: %v", got)
	}
}
