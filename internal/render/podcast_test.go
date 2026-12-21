package render

import (
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/theme"
)

// podcastEnv is an environment with an extension whose overview "podcast" has a feed of its episodes.
func podcastEnv(t *testing.T, files map[string][]byte) *Env {
	t.Helper()
	source, err := schema.ParseSource("extension podcast", []byte(`types:
  podcast:
    feed: {types: [episode]}
    fields:
      - {name: source, type: directory}
  episode:
    fields:
      - {name: audio, type: url}
`))
	if err != nil {
		t.Fatal(err)
	}
	env := seoEnv(t, files, "https://example.org")
	env.Extensions = []*theme.Extension{{Name: "podcast", Source: source}}
	env.Settings = map[string]any{"site_title": "Earshot"}
	return env
}

// The feed of a podcast: its episodes, the newest first, each with its audio as the enclosure (the length of a file of
// the site, 0 for one elsewhere) and what podcast apps show of it; the show with its cover, its owner and its category.
// A page of another type in the folder is no episode, and an episode without its file has no enclosure.
func TestFeedOfAPodcast(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/podcast/index.yaml": []byte(`type: podcast
title: Earshot
fields:
  teaser: Conversations from the region.
  image: ref:/media/cover.jpg
  author: Studio Lindenhain
  email: podcast@example.org
  category: Society & Culture
  subcategory: Documentary
  show_type: episodic
  copyright: © 2026 Studio Lindenhain
`),
		"/sites/demo/podcast/episode-1.yaml": []byte(`type: episode
title: The Market
meta: {date: "2026-10-01"}
fields:
  teaser: Who sells at the market.
  audio: ref:/media/episode-1.m4a
  duration: "42:17"
  episode: 1
  season: 1
  chapters: |
    0:00 Hello
    12:34 The interview
    no time
    1:02:03 – Bye & see you soon
`),
		"/sites/demo/podcast/trailer.yaml": []byte(`type: episode
title: Trailer
meta: {date: "2026-11-01"}
fields:
  audio: https://cdn.example.org/earshot/trailer.mp3
  episode_type: trailer
  explicit: true
  image: ref:/media/trailer.png
`),
		"/sites/demo/podcast/missing.yaml": []byte("type: episode\ntitle: No file\nmeta: {date: \"2026-09-01\"}\nfields:\n  audio: ref:/media/missing.m4a\n"),
		"/sites/demo/podcast/note.yaml":    []byte("type: article\ntitle: No episode\nmeta: {date: \"2026-11-02\"}\n"),
		"/sites/demo/media/cover.jpg":      []byte("jpeg"),
		"/sites/demo/media/trailer.png":    []byte("png"),
		"/sites/demo/media/episode-1.m4a":  []byte("0123456789"),
		"/sites/demo/podcast/_meta/x.txt":  []byte("not a page"),
	}
	env := podcastEnv(t, files)
	overview := page(t, "/sites/demo/podcast/index.yaml", string(files["/sites/demo/podcast/index.yaml"]))
	if !(FeedHandler{}).Match(env, "rss", overview) {
		t.Fatal("the overview of an extension with a feed has one")
	}
	out, err := FeedHandler{}.Handle(env, "rss", overview)
	if err != nil {
		t.Fatal(err)
	}
	doc := readFeed(t, out)
	var titles []string
	for _, item := range doc.Channel.Items {
		titles = append(titles, item.Title)
	}
	if strings.Join(titles, ", ") != "Trailer, The Market, No file" {
		t.Fatalf("the episodes, the newest first: %q", titles)
	}
	feed := string(out.Body)
	for _, want := range []string{
		`xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" xmlns:psc="http://podlove.org/simple-chapters">`,
		"  <itunes:image href=\"https://example.org/media/cover.jpg",
		"  <image>\n    <url>https://example.org/media/cover.jpg",
		"  <itunes:author>Studio Lindenhain</itunes:author>\n",
		"  <itunes:owner>\n    <itunes:name>Studio Lindenhain</itunes:name>\n    <itunes:email>podcast@example.org</itunes:email>\n  </itunes:owner>\n",
		"  <itunes:category text=\"Society &amp; Culture\">\n    <itunes:category text=\"Documentary\"/>\n  </itunes:category>\n",
		"  <itunes:explicit>false</itunes:explicit>\n  <itunes:type>episodic</itunes:type>\n  <copyright>© 2026 Studio Lindenhain</copyright>\n",
		// the trailer: a file elsewhere, its length not known; its own cover, not as the enclosure
		`    <enclosure url="https://cdn.example.org/earshot/trailer.mp3" length="0" type="audio/mpeg"/>` + "\n" +
			"    <itunes:episodeType>trailer</itunes:episodeType>\n    <itunes:explicit>true</itunes:explicit>\n" +
			`    <itunes:image href="https://example.org/media/trailer.png`,
		`    <media:content url="https://example.org/media/trailer.png`,
		// the first episode: a file of the site with its length, AAC as Apple names it
		`length="10" type="audio/x-m4a"/>` + "\n    <itunes:duration>2537</itunes:duration>\n" +
			"    <itunes:episode>1</itunes:episode>\n    <itunes:season>1</itunes:season>\n",
		"    <psc:chapters version=\"1.2\">\n" +
			"      <psc:chapter start=\"00:00:00\" title=\"Hello\"/>\n" +
			"      <psc:chapter start=\"00:12:34\" title=\"The interview\"/>\n" +
			"      <psc:chapter start=\"01:02:03\" title=\"Bye &amp; see you soon\"/>\n" +
			"    </psc:chapters>\n",
	} {
		if !strings.Contains(feed, want) {
			t.Errorf("want %q in:\n%s", want, feed)
		}
	}
	if strings.Count(feed, "<enclosure") != 2 || strings.Contains(feed, "missing.m4a") {
		t.Errorf("an enclosure for each episode with its file, and none for a picture:\n%s", feed)
	}
	if got := doc.Channel.Items[1].Description; got != "Who sells at the market.\n\n0:00 Hello\n12:34 The interview\n1:02:03 Bye & see you soon" {
		t.Errorf("the text of an episode ends with its chapters, which apps make links: %q", got)
	}
	if got := env.FeedURL(overview); got != "https://example.org/podcast.rss" {
		t.Errorf("the address of the feed: %q", got)
	}
	if got := env.FeedLink(overview); got != "/podcast.rss" {
		t.Errorf("the feed on the server that shows the page: %q", got)
	}
	env.SetLinkBase("/_camus/preview/demo")
	if link, public := env.FeedLink(overview), env.FeedURL(overview); link != "/_camus/preview/demo/podcast.rss" || public != "https://example.org/podcast.rss" {
		t.Errorf("in the preview the link stays in it, the public address stays: %q, %q", link, public)
	}
	env.SetLinkBase("")
	if got := env.feedAlternate(overview); !strings.Contains(got, `href="https://example.org/podcast.rss"`) {
		t.Errorf("the head names the feed: %q", got)
	}
	episode := page(t, "/sites/demo/podcast/episode-1.yaml", string(files["/sites/demo/podcast/episode-1.yaml"]))
	if env.FeedURL(episode) != "" || env.FeedLink(episode) != "" {
		t.Error("an episode has no feed")
	}
	env.Site.BaseURL = ""
	if env.FeedURL(overview) != "" || env.FeedLink(overview) != "" {
		t.Error("without base_url there is no feed to link to")
	}
}

// A feed of entries without audio is no podcast, and an overview without a folder lists the pages of its own.
func TestFeedOfAnOverviewOfAnExtensionWithoutAudio(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/podcast/index.yaml": []byte("type: podcast\ntitle: Notes\n"),
		"/sites/demo/podcast/one.yaml":   []byte("type: episode\ntitle: One\nmeta: {date: \"2026-10-01\"}\nfields:\n  teaser: No sound yet.\n"),
	}
	env := podcastEnv(t, files)
	overview := page(t, "/sites/demo/podcast/index.yaml", string(files["/sites/demo/podcast/index.yaml"]))
	out, err := FeedHandler{}.Handle(env, "rss", overview)
	if err != nil {
		t.Fatal(err)
	}
	if doc := readFeed(t, out); len(doc.Channel.Items) != 1 || doc.Channel.Items[0].Description != "No sound yet." {
		t.Errorf("the pages of its own folder: %s", out.Body)
	}
	if strings.Contains(string(out.Body), "itunes") {
		t.Errorf("no podcast without audio:\n%s", out.Body)
	}
	if (FeedHandler{}).Match(env, "rss", &model.Model{Type: "episode"}) {
		t.Error("a type without a feed has none")
	}
}

// The chapters of a recording, one a line: a line without a time and one that does not start later are left out.
func TestChaptersOfARecording(t *testing.T) {
	env := &Env{}
	got := env.Chapters("0:00 Hello\n\n5:07  –  First\nIn between\n4:00 Back\n1:02:03 | End\n61:00 Too big\n12:3 Wrong\n")
	want := []Chapter{{0, "0:00", "Hello"}, {307, "5:07", "First"}, {3723, "1:02:03", "End"}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("chapter %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	for value, seconds := range map[any]int{"42:17": 2537, "1:00:00": 3600, "90": 90, uint64(75): 75, 12.0: 12} {
		if got, ok := clockSeconds(value); !ok || got != seconds {
			t.Errorf("%v: %d %v", value, got, ok)
		}
	}
	for _, value := range []any{"", "1:2", "a:00", "1:60", "1:2:3:4", "-5", true} {
		if _, ok := clockSeconds(value); ok {
			t.Errorf("%v is no time", value)
		}
	}
}

// The episodes of a podcast are paged like the articles of a blog.
func TestArticlePageOfAnotherType(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/podcast/one.yaml":  []byte("type: episode\ntitle: One\nmeta: {date: \"2026-10-01\"}\n"),
		"/sites/demo/podcast/two.yaml":  []byte("type: episode\ntitle: Two\nmeta: {date: \"2026-10-08\"}\n"),
		"/sites/demo/podcast/text.yaml": []byte("type: article\ntitle: Text\nmeta: {date: \"2026-10-09\"}\n"),
	}
	env := podcastEnv(t, files)
	pg, err := env.ArticlePage(map[string]any{"source": "/podcast", "type": "episode", "per_page": 1, "page": 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(pg.Items) != 1 || pg.Items[0].Title != "Two" || pg.Pages != 2 {
		t.Errorf("the newest episode on the first of two pages: %+v", pg)
	}
}

// The podcast of an episode: the overview whose feed lists it, at home on the site or in the folder of its episodes,
// which a page of another type and a page outside its folder do not have.
func TestFeedOfAnEpisode(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/index.yaml":              []byte("type: podcast\ntitle: Earshot\nfields: {source: /episodes}\n"),
		"/sites/demo/episodes/one.yaml":       []byte("type: episode\ntitle: One\n"),
		"/sites/demo/episodes/two/index.yaml": []byte("type: episode\ntitle: Two\n"),
		"/sites/demo/episodes/text.yaml":      []byte("type: article\ntitle: Text\n"),
		"/sites/demo/extra/index.yaml":        []byte("type: podcast\ntitle: Extra\n"),
		"/sites/demo/extra/bonus.yaml":        []byte("type: episode\ntitle: Bonus\n"),
		"/sites/demo/elsewhere/three.yaml":    []byte("type: episode\ntitle: Three\n"),
	}
	env := podcastEnv(t, files)
	for page, want := range map[string]string{
		"/episodes/one": "Earshot", "/episodes/two": "Earshot", "/extra/bonus": "Extra", "/episodes/text": "", "/elsewhere/three": "",
	} {
		show, err := env.FeedOf(page)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if show != nil {
			got = show.Title
		}
		if got != want {
			t.Errorf("%s: the podcast is %q, want %q", page, got, want)
		}
	}
}
