package server_test

import (
	"bytes"
	"image"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// An overview has a feed at its address with ".rss": the live server sends it like a page, its picture is a JPEG
// variant a service can fetch, and the head of the overview names it.
func TestOverviewsHaveAFeed(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/news/index.yaml", "type: article-list\ntitle: News\nfields:\n  source: /news\n")
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\nmeta:\n  date: \"2026-10-18\"\n"+
		"fields:\n  teaser: With an image.\n  image: ref:/media/photo.jpg\n")
	env.write("sites/demo/news/c.yaml", "type: article\ntitle: Poster\nmeta:\n  date: \"2026-10-17\"\n"+
		"fields:\n  image: ref:/media/poster.jpg\n")
	env.write("sites/demo/media/photo.jpg", string(gradientJPEG(1600, 1000)))
	env.write("sites/demo/media/poster.jpg", string(gradientJPEG(1000, 2000)))
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	site := host("demo.example")
	eventually(t, "live up", func() bool { return do(live, "GET", "/news.rss", site).Code == http.StatusOK })

	feed := do(live, "GET", "/news.rss", site)
	body := feed.Body.String()
	if feed.Header().Get("Content-Type") != "application/rss+xml; charset=utf-8" ||
		!strings.HasPrefix(feed.Header().Get("Cache-Control"), "public") || feed.Header().Get("ETag") == "" {
		t.Errorf("feed headers: %v", feed.Header())
	}
	for _, want := range []string{
		"<title>News · demo</title>", "<link>https://demo.example/news/b</link>", "<title>Article A</title>",
		"<description>With an image.</description>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the feed has %s:\n%s", want, body)
		}
	}
	enclosure := regexp.MustCompile(`<enclosure url="https://demo\.example(/media/photo\.jpg\?[^"]+)" length="0" type="image/jpeg"/>`).
		FindStringSubmatch(body)
	if enclosure == nil || !strings.Contains(enclosure[1], "fmt=jpeg") {
		t.Fatalf("the picture is a JPEG variant:\n%s", body)
	}
	picture := do(live, "GET", strings.ReplaceAll(enclosure[1], "&amp;", "&"), site)
	if picture.Code != http.StatusOK || picture.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("the service fetches the picture: %d %v", picture.Code, picture.Header())
	}
	if size, _, err := image.DecodeConfig(bytes.NewReader(picture.Body.Bytes())); err != nil || size.Width != 1280 {
		t.Errorf("about 1280 pixels wide, as services ask: %+v %v", size, err)
	}
	// A poster too narrow for Instagram is set whole into 4:5.
	poster := regexp.MustCompile(`<enclosure url="https://demo\.example(/media/poster\.jpg\?[^"]+)"`).FindStringSubmatch(body)
	if poster == nil || !strings.Contains(poster[1], "ar=4x5&amp;fit=contain") {
		t.Fatalf("the poster in 4:5:\n%s", body)
	}
	picture = do(live, "GET", strings.ReplaceAll(poster[1], "&amp;", "&"), site)
	if size, _, err := image.DecodeConfig(bytes.NewReader(picture.Body.Bytes())); picture.Code != http.StatusOK || err != nil ||
		size.Width != 1280 || size.Height != 1600 {
		t.Errorf("the poster set into 4:5 at 1280 pixels: %d %+v %v", picture.Code, size, err)
	}

	if w := do(live, "GET", "/news/index.rss", site); w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/news.rss" {
		t.Errorf("one address per feed: %d %v", w.Code, w.Header())
	}
	if w := do(live, "GET", "/news/a.rss", site); w.Code != http.StatusNotFound {
		t.Errorf("an article has no feed: %d", w.Code)
	}
	if page := do(live, "GET", "/news", site).Body.String(); !strings.Contains(page,
		`<link rel="alternate" type="application/rss+xml" title="News · demo" href="https://demo.example/news.rss">`) {
		t.Errorf("the overview names its feed:\n%s", page)
	}
	if w := do(env.handler("editorial"), "GET", "/news.rss", site, asEditor); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "<title>Article B</title>") {
		t.Errorf("the editorial server shows the feed of the working tree: %d", w.Code)
	}
}
