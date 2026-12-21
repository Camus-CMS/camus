package server_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

// What search engines see of the live server: one host and one address per page, a robots.txt with the sitemap, a
// sitemap of the public pages, the tags in the head, and no page that asks to be left out. The editorial and the
// audit server keep every search engine away.
func TestSearchEnginesSeeTheLiveSiteOnly(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test, www.demo.test]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/internal.yaml", "type: page\ntitle: Internal\nmeta: {access: [employee]}\n")
	env.write("sites/demo/still.yaml", "type: page\ntitle: Still\nmeta:\n  noindex: true\n")
	env.write("sites/demo/old.yaml", "type: redirect\ntitle: Old\nfields:\n  target: ref:/news/a\n  status: 301\n")
	env.write("sites/blog/robots.txt", "User-agent: *\nDisallow: /drafts\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool {
		return do(live, "GET", "/", host("demo.example")).Header().Get("X-Camus-Release") != ""
	})
	site := host("demo.example")

	// one host: the others of the site, and every address of the default site, lead to the host of base_url
	for _, other := range []string{"www.demo.test", "demo.test", "10.1.2.3"} {
		w := do(live, "GET", "/news/a?x=1", host(other))
		if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "https://demo.example/news/a?x=1" {
			t.Errorf("%s: want 301 to the base_url, got %d %v", other, w.Code, w.Header())
		}
	}
	if w := do(live, "GET", "/", host("blog.test")); w.Code != http.StatusOK {
		t.Errorf("a site without base_url answers on its host: %d", w.Code)
	}
	// one address per page
	if w := do(live, "GET", "/news/a/", site); w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/news/a" {
		t.Errorf("/news/a/: %d %v", w.Code, w.Header())
	}

	// robots.txt and the sitemap
	if body := do(live, "GET", "/robots.txt", site).Body.String(); body != "User-agent: *\nAllow: /\n\nSitemap: https://demo.example/sitemap.xml\n" {
		t.Errorf("robots.txt: %q", body)
	}
	sitemap := do(live, "GET", "/sitemap.xml", site)
	body := sitemap.Body.String()
	for _, want := range []string{"<loc>https://demo.example/</loc>", "<loc>https://demo.example/news/a</loc>"} {
		if !strings.Contains(body, want) {
			t.Errorf("the sitemap lists %s:\n%s", want, body)
		}
	}
	// since when each page is live as it is: the publish just now
	if lastmod := regexp.MustCompile(`<lastmod>([^<]+)</lastmod>`).FindStringSubmatch(body); lastmod == nil {
		t.Errorf("the sitemap says when the pages changed:\n%s", body)
	} else if at, err := time.Parse(time.RFC3339, lastmod[1]); err != nil || time.Since(at) > time.Minute {
		t.Errorf("lastmod %s: %v", lastmod[1], err)
	}
	for _, unwanted := range []string{"internal", "still", "old", "_shared"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("the sitemap must not list %s:\n%s", unwanted, body)
		}
	}
	if sitemap.Header().Get("Content-Type") != "application/xml; charset=utf-8" || !strings.HasPrefix(sitemap.Header().Get("Cache-Control"), "public") {
		t.Errorf("sitemap headers: %v", sitemap.Header())
	}
	if w := do(live, "GET", "/robots.txt", host("blog.test")); w.Body.String() != "User-agent: *\nDisallow: /drafts\n" {
		t.Errorf("a robots.txt of the site's own wins: %d %q", w.Code, w.Body)
	}
	if w := do(live, "GET", "/sitemap.xml", host("blog.test")); w.Code != http.StatusNotFound {
		t.Errorf("no sitemap without base_url: %d", w.Code)
	}

	// the head, and what is left out
	page := do(live, "GET", "/news/a", site)
	for _, want := range []string{
		`<link rel="canonical" href="https://demo.example/news/a">`, `<meta name="description" content="Teaser A">`,
		`<meta property="og:title" content="Article A">`, `<meta property="og:type" content="article">`,
	} {
		if !strings.Contains(page.Body.String(), want) {
			t.Errorf("the head has %s:\n%s", want, page.Body)
		}
	}
	if page.Header().Get("X-Robots-Tag") != "" {
		t.Errorf("a page may be listed: %v", page.Header())
	}
	still := do(live, "GET", "/still", site)
	if still.Header().Get("X-Robots-Tag") != "noindex" || !strings.Contains(still.Body.String(), `<meta name="robots" content="noindex">`) {
		t.Errorf("a page with meta.noindex says so: %v\n%s", still.Header(), still.Body)
	}
	if w := do(live, "GET", "/news/a?view=teaser", site); w.Code != http.StatusOK || w.Header().Get("X-Robots-Tag") != "noindex" {
		t.Errorf("a teaser is no page of its own: %d %v", w.Code, w.Header())
	}

	// the editorial and the audit server: nothing for search engines, whatever they show
	for _, mode := range []string{"editorial", "audit"} {
		server := env.handler(mode)
		if w := do(server, "GET", "/robots.txt", site); w.Body.String() != "User-agent: *\nDisallow: /\n" {
			t.Errorf("%s robots.txt: %q", mode, w.Body)
		}
		for _, address := range []string{"/news/a", "/_camus/ui/", "/_camus/healthz"} {
			if w := do(server, "GET", address, site, asEditor); w.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
				t.Errorf("%s %s: %d %v", mode, address, w.Code, w.Header())
			}
		}
		if w := do(server, "GET", "/news/a", host("www.demo.test"), asEditor); w.Code == http.StatusMovedPermanently {
			t.Errorf("%s leaves the host alone: %v", mode, w.Header())
		}
	}
}

// A site that keeps the crawlers of AI models out, as an administrator sets it, says so in the robots.txt of its live
// server after the next publish; search engines still read it.
func TestASiteKeepsTheCrawlersOfAIModelsOut(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\n")
	editorial := env.handler("editorial")
	if w := do(editorial, "PUT", "/_camus/api/site-store/demo", `{"hosts":["demo.test"],"default":true,"block_ai_crawlers":true}`, asAdmin); w.Code != http.StatusOK {
		t.Fatalf("change the site: %d %s", w.Code, w.Body)
	}
	if stored := env.read("site-store/demo.yaml"); !strings.Contains(stored, "block_ai_crawlers: true") {
		t.Errorf("the definition:\n%s", stored)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "the setting is live", func() bool {
		return strings.Contains(do(live, "GET", "/robots.txt", host("demo.test")).Body.String(), "GPTBot")
	})
	body := do(live, "GET", "/robots.txt", host("demo.test")).Body.String()
	if !strings.HasPrefix(body, "User-agent: GPTBot\n") || !strings.Contains(body, "Disallow: /\n\nUser-agent: *\nAllow: /\n") {
		t.Errorf("robots.txt:\n%s", body)
	}
}
