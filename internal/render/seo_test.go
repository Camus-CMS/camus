package render

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// seoEnv is an environment for a site with the files, and with base_url if one is given.
func seoEnv(t *testing.T, files map[string][]byte, baseURL string) *Env {
	t.Helper()
	reg, err := site.NewRegistry([]site.Site{{Name: "demo", Root: "/sites/demo", Default: true, BaseURL: baseURL}}, false)
	if err != nil {
		t.Fatal(err)
	}
	return &Env{
		Ctx: context.Background(), Source: resource.NewMem(files), Site: reg.Sites()[0], r: New(nil, nil, nil),
		vol: &volatility{}, listPage: new(int), viewer: &viewerState{},
	}
}

func page(t *testing.T, resourcePath, yaml string) *model.Model {
	t.Helper()
	pageModel, err := model.Parse(resourcePath, []byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	return pageModel
}

// The head of a page says where it lives, what it is about and what a shared link shows, every value escaped.
func TestHeadTellsSearchEnginesAboutAPage(t *testing.T) {
	files := map[string][]byte{"/sites/demo/media/cover.jpg": []byte("jpeg"), "/sites/demo/media/logo.svg": []byte("<svg/>")}
	env := seoEnv(t, files, "https://example.org")
	article := page(t, "/sites/demo/posts/hello-world.yaml", `type: article
title: Hello "World" & more
meta:
  date: "2026-10-18"
  description: What <b>Camus</b> can do.
fields:
  teaser: Not taken.
  image: ref:/media/cover.jpg
  image_alt: A cover picture
`)
	head := string(env.Head(article, map[string]any{"site_name": "Camus Journal"}))
	for _, want := range []string{
		`<link rel="canonical" href="https://example.org/posts/hello-world">`,
		`<meta name="description" content="What &lt;b&gt;Camus&lt;/b&gt; can do.">`,
		`<meta property="og:type" content="article">`,
		`<meta property="og:site_name" content="Camus Journal">`,
		`<meta property="og:title" content="Hello &#34;World&#34; &amp; more">`,
		`<meta property="og:url" content="https://example.org/posts/hello-world">`,
		`<meta property="og:image" content="https://example.org/media/cover.jpg`,
		`<meta property="og:image:alt" content="A cover picture">`,
		`<meta property="article:published_time" content="2026-10-18">`,
		`<meta name="twitter:card" content="summary_large_image">`,
	} {
		if !strings.Contains(head, want) {
			t.Errorf("missing %s in\n%s", want, head)
		}
	}
	if strings.Contains(head, "robots") || strings.Contains(head, "Not taken") {
		t.Errorf("the description of the page wins, and the page may be listed:\n%s", head)
	}

	// a page without a description of its own: its short description; asking to be left out; a picture that services
	// cannot show (SVG) gives the theme's (here none either); a list on its second page
	other := page(t, "/sites/demo/events/index.yaml", "type: page\ntitle: Events\nmeta:\n  noindex: true\nfields:\n  teaser: "+
		strings.Repeat("Long ", 50)+"\n  image: ref:/media/logo.svg\n")
	*env.listPage = 2
	head = string(env.Head(other, map[string]any{"image": "ref:/media/logo.svg"}))
	for _, want := range []string{
		`<link rel="canonical" href="https://example.org/events?page=2">`,
		`<meta name="robots" content="noindex">`,
		`<meta property="og:type" content="website">`,
		`<meta property="og:site_name" content="demo">`,
		`<meta name="twitter:card" content="summary">`,
	} {
		if !strings.Contains(head, want) {
			t.Errorf("missing %s in\n%s", want, head)
		}
	}
	if description := Description(other); len([]rune(description)) > 161 || !strings.HasSuffix(description, "…") {
		t.Errorf("the short description, shortened: %q", description)
	}
	if strings.Contains(head, "og:image") || strings.Contains(head, "published_time") {
		t.Errorf("no picture, no date of an article:\n%s", head)
	}

	// the theme's picture stands in, without the description of the page's own; an overview is described by its
	// introduction
	overview := page(t, "/sites/demo/posts/index.yaml", "type: article-list\ntitle: Posts\nfields:\n  intro: All posts\n"+
		"  image: ref:/media/logo.svg\n  image_alt: The logo\n")
	head = string(env.Head(overview, map[string]any{"image": "ref:/media/cover.jpg"}))
	if !strings.Contains(head, `<meta property="og:image" content="https://example.org/media/cover.jpg`) ||
		strings.Contains(head, "og:image:alt") || !strings.Contains(head, `<meta name="description" content="All posts">`) {
		t.Errorf("the theme's picture, the introduction:\n%s", head)
	}

	// without base_url there is no absolute address: no canonical one, no og:url, no picture
	head = string(seoEnv(t, files, "").Head(article))
	if strings.Contains(head, "canonical") || strings.Contains(head, "og:url") || strings.Contains(head, "og:image") {
		t.Errorf("without base_url:\n%s", head)
	}
	if !strings.Contains(head, `<meta property="og:title"`) {
		t.Errorf("the rest stays:\n%s", head)
	}
}

// The sitemap lists every page anonymous visitors see, sorted, each at its one address: no hidden, shadowed, broken or
// redirecting pages, none that asks to be left out, none the server would refuse.
func TestTheSitemapListsThePublicPages(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/index.yaml":            []byte("type: page\ntitle: Start\n"),
		"/sites/demo/b.yaml":                []byte("type: page\ntitle: B\n"),
		"/sites/demo/b/index.yaml":          []byte("type: page\ntitle: B as a folder\n"),
		"/sites/demo/b/c.yaml":              []byte("type: page\ntitle: C\n"),
		"/sites/demo/posts/index.yaml":      []byte("type: article-list\ntitle: Posts\n"),
		"/sites/demo/posts/grüße & co.yaml": []byte("type: article\ntitle: Grüße\n"),
		"/sites/demo/posts/old.yaml":        []byte("type: redirect\ntitle: Old\nfields:\n  target: ref:/b\n"),
		"/sites/demo/posts/still.yaml":      []byte("type: article\ntitle: Still\nmeta:\n  noindex: true\n"),
		"/sites/demo/posts/broken.yaml":     []byte("title: [unreadable\n"),
		"/sites/demo/internal/plan.yaml":    []byte("type: page\ntitle: Plan\n"),
		"/sites/demo/_navigation.yaml":      []byte("type: navigation\ntitle: Navigation\n"),
		"/sites/demo/_shared/x.yaml":        []byte("type: page\ntitle: X\n"),
		"/sites/demo/media/logo.png":        []byte("png"),
	}
	visible := func(publicPath, resourcePath string) bool {
		return !strings.HasPrefix(publicPath, "/internal") && resourcePath != ""
	}
	env := seoEnv(t, files, "https://example.org")
	// as a release that knows since when its files are live (see publish.ReleaseDriver.LiveSince): the home page and C
	env.Source = liveMem{Mem: env.Source.(*resource.Mem), since: map[string]time.Time{
		"/sites/demo/index.yaml": time.Date(2026, 11, 2, 9, 30, 0, 0, time.UTC),
		"/sites/demo/b/c.yaml":   time.Date(2026, 11, 18, 16, 5, 7, 0, time.FixedZone("CET", 3600)),
	}}
	out, err := env.SiteFile("sitemap.xml", visible)
	if err != nil {
		t.Fatal(err)
	}
	want := `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<url><loc>https://example.org/</loc><lastmod>2026-11-02T09:30:00Z</lastmod></url>
<url><loc>https://example.org/b</loc></url>
<url><loc>https://example.org/b/c</loc><lastmod>2026-11-18T15:05:07Z</lastmod></url>
<url><loc>https://example.org/posts</loc></url>
<url><loc>https://example.org/posts/gr%C3%BC%C3%9Fe%20&amp;%20co</loc></url>
</urlset>
`
	if string(out.Body) != want || out.ContentType != "application/xml; charset=utf-8" {
		t.Errorf("sitemap (%s):\n%s", out.ContentType, out.Body)
	}
	// the working tree of the editorial server: when the file was saved
	saved, _ := seoEnv(t, files, "https://example.org").SiteFile("sitemap.xml", visible)
	if strings.Count(string(saved.Body), "<lastmod>") != 5 {
		t.Errorf("working tree:\n%s", saved.Body)
	}
	if _, err := seoEnv(t, files, "").SiteFile("sitemap.xml", visible); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("a sitemap holds absolute addresses only, so without base_url there is none: %v", err)
	}
}

// liveMem is a source in memory that knows since when its files are live, as a release does.
type liveMem struct {
	*resource.Mem
	since map[string]time.Time
}

func (m liveMem) LiveSince(_ context.Context, resourcePath string) (time.Time, bool) {
	at, ok := m.since[resourcePath]
	return at, ok
}

// A site with more pages than one sitemap holds makes it an index of its parts, each with the newest time of its pages.
func TestALargeSitemapIsAnIndexOfItsParts(t *testing.T) {
	defer func(before int) { sitemapMax = before }(sitemapMax)
	sitemapMax = 2
	files, since := map[string][]byte{}, map[string]time.Time{}
	for i, name := range []string{"a", "b", "c", "d", "e"} {
		files["/sites/demo/"+name+".yaml"] = []byte("type: page\ntitle: " + name + "\n")
		since["/sites/demo/"+name+".yaml"] = time.Date(2026, 11, 1+i, 12, 0, 0, 0, time.UTC)
	}
	env := seoEnv(t, files, "https://example.org")
	env.Source = liveMem{Mem: env.Source.(*resource.Mem), since: since}
	all := func(string, string) bool { return true }
	index, err := env.SiteFile("sitemap.xml", all)
	if err != nil {
		t.Fatal(err)
	}
	want := `<?xml version="1.0" encoding="UTF-8"?>
<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<sitemap><loc>https://example.org/sitemap-1.xml</loc><lastmod>2026-11-02T12:00:00Z</lastmod></sitemap>
<sitemap><loc>https://example.org/sitemap-2.xml</loc><lastmod>2026-11-04T12:00:00Z</lastmod></sitemap>
<sitemap><loc>https://example.org/sitemap-3.xml</loc><lastmod>2026-11-05T12:00:00Z</lastmod></sitemap>
</sitemapindex>
`
	if string(index.Body) != want {
		t.Errorf("index:\n%s", index.Body)
	}
	second, err := env.SiteFile("sitemap-2.xml", all)
	if err != nil || !strings.Contains(string(second.Body), "<loc>https://example.org/c</loc>") ||
		!strings.Contains(string(second.Body), "<loc>https://example.org/d</loc>") || strings.Count(string(second.Body), "<url>") != 2 {
		t.Errorf("part 2: %v\n%s", err, second.Body)
	}
	for _, name := range []string{"sitemap-4.xml", "sitemap-0.xml", "sitemap-02.xml", "sitemap-51.xml"} {
		if _, err := env.SiteFile(name, all); !errors.Is(err, resource.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	sitemapMax = 5 // all in one: no parts
	if _, err := env.SiteFile("sitemap-1.xml", all); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("a sitemap without parts: %v", err)
	}
	if !IsSiteFile("sitemap-50.xml") || IsSiteFile("sitemap-51.xml") || IsSiteFile("sitemap-x.xml") ||
		IsSiteFile("1.xml") || IsSiteFile("sitemap-1") || !IsSiteFile("robots.txt") {
		t.Error("IsSiteFile")
	}
}

// robots.txt lets every crawler in and names the sitemap where there is one.
func TestRobotsNamesTheSitemap(t *testing.T) {
	out, err := seoEnv(t, nil, "https://example.org").SiteFile("robots.txt", nil)
	if err != nil || string(out.Body) != "User-agent: *\nAllow: /\n\nSitemap: https://example.org/sitemap.xml\n" {
		t.Errorf("with base_url: %v %q", err, out.Body)
	}
	out, err = seoEnv(t, nil, "").SiteFile("robots.txt", nil)
	if err != nil || string(out.Body) != "User-agent: *\nAllow: /\n" || out.ContentType != "text/plain; charset=utf-8" {
		t.Errorf("without base_url: %v %q", err, out.Body)
	}
	if _, err := seoEnv(t, nil, "").SiteFile("feed.xml", nil); !errors.Is(err, resource.ErrNotFound) {
		t.Errorf("no other file: %v", err)
	}
}

// A site that keeps the crawlers of AI models out asks them in a group of their own to read nothing, and every other
// crawler still reads everything.
func TestRobotsKeepsTheCrawlersOfAIModelsOutWhereTheSiteAsks(t *testing.T) {
	env := seoEnv(t, nil, "https://example.org")
	env.Site.BlockAICrawlers = true
	out, err := env.SiteFile("robots.txt", nil)
	if err != nil {
		t.Fatal(err)
	}
	groups := strings.Split(string(out.Body), "\n\n")
	if len(groups) != 3 || !strings.HasPrefix(groups[0], "User-agent: GPTBot\nUser-agent: ClaudeBot\n") ||
		!strings.HasSuffix(groups[0], "User-agent: Timpibot\nDisallow: /") ||
		strings.Count(groups[0], "User-agent: ") != len(AICrawlers) || groups[1] != "User-agent: *\nAllow: /" ||
		groups[2] != "Sitemap: https://example.org/sitemap.xml\n" {
		t.Errorf("robots.txt:\n%s", out.Body)
	}
}

// Head names in the structured data of schema.org the site and who publishes it on the home page, the trail to every
// other page, and an article as one.
func TestHeadWritesTheStructuredData(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/index.yaml":       []byte("type: page\ntitle: Home\n"),
		"/sites/demo/posts/index.yaml": []byte("type: article-list\ntitle: Posts\n"),
		"/sites/demo/posts/x.yaml": []byte("type: article\ntitle: \"X </script>\"\nmeta:\n  date: \"2026-11-02T09:30\"\n" +
			"  author: Ada\nfields:\n  teaser: Short.\n"),
		"/sites/demo/media/logo.svg": []byte("<svg/>"),
	}
	graph := func(t *testing.T, env *Env, resourcePath string, opts map[string]any) map[string]map[string]any {
		t.Helper()
		head := string(env.Head(page(t, resourcePath, string(files[resourcePath])), opts))
		_, script, found := strings.Cut(head, `<script type="application/ld+json">`)
		if !found {
			return nil
		}
		script, _, _ = strings.Cut(script, "</script>")
		var data struct {
			Graph []map[string]any `json:"@graph"`
		}
		if err := json.Unmarshal([]byte(script), &data); err != nil {
			t.Fatalf("%v: %s", err, script)
		}
		byType := map[string]map[string]any{}
		for _, node := range data.Graph {
			byType[node["@type"].(string)] = node
		}
		return byType
	}
	env := seoEnv(t, files, "https://example.org")
	opts := map[string]any{"site_name": "Demo", "logo": "/media/logo.svg"}

	home := graph(t, env, "/sites/demo/index.yaml", opts)
	if home["WebSite"]["url"] != "https://example.org/" || home["WebSite"]["name"] != "Demo" ||
		home["Organization"]["logo"] != "https://example.org/media/logo.svg" || home["BreadcrumbList"] != nil {
		t.Errorf("home: %v", home)
	}
	post := graph(t, env, "/sites/demo/posts/x.yaml", opts)
	trail, _ := post["BreadcrumbList"]["itemListElement"].([]any)
	if len(trail) != 3 || trail[0].(map[string]any)["name"] != "Home" || trail[1].(map[string]any)["item"] !=
		"https://example.org/posts" || trail[2].(map[string]any)["position"] != float64(3) {
		t.Errorf("trail: %v", trail)
	}
	article := post["Article"]
	if article["headline"] != "X </script>" || article["datePublished"] != "2026-11-02T09:30:00Z" ||
		article["description"] != "Short." || article["author"].(map[string]any)["name"] != "Ada" ||
		article["url"] != "https://example.org/posts/x" || post["Organization"]["name"] != "Demo" {
		t.Errorf("article: %v", post)
	}
	if head := string(env.Head(page(t, "/sites/demo/posts/x.yaml", string(files["/sites/demo/posts/x.yaml"])))); strings.Contains(head, "</script>\"") ||
		strings.Count(head, "</script>") != 1 {
		t.Errorf("the title cannot end the script:\n%s", head)
	}
	if list := graph(t, env, "/sites/demo/posts/index.yaml", opts); list["Article"] != nil || list["BreadcrumbList"] == nil {
		t.Errorf("an overview: its trail only: %v", list)
	}
	if graph(t, env, "/sites/demo/posts/x.yaml", map[string]any{"structured_data": false}) != nil ||
		graph(t, seoEnv(t, files, ""), "/sites/demo/posts/x.yaml", nil) != nil {
		t.Error("none when the theme says so, and none without base_url")
	}
}
