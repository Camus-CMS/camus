package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The demo site of the Lindenhainer Rundschau runs on the extension Newspaper and its theme Broadsheet: a front page
// with the breaking news, the top stories it names, the latest news of all sections without them, and the sections as
// blocks; sections as article overviews; articles with kicker, byline, caption and more on the topic.
func TestRundschauFrontPageSectionsAndArticles(t *testing.T) {
	env, _ := shippedSites(t, "rundschau")
	publish(t, env.handler("editorial"), "Rundschau")
	live := env.handler("live")
	site := host("rundschau.localtest.me")
	get := func(path string) string {
		t.Helper()
		w := do(live, "GET", path, site)
		if w.Code != 200 {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	eventually(t, "live serves the site", func() bool {
		return strings.Contains(do(live, "GET", "/", site).Body.String(), "Lindenhainer Rundschau")
	})

	front := get("/")
	for _, want := range []string{
		"/assets/css/broadsheet.css", `<a class="masthead-name" href="/" aria-current="page">`, `<time data-today></time><span class="edition">Ausgabe Lindenhain</span>`,
		`<span class="breaking-label">Eilmeldung</span>`, `<a href="/politik/haushalt-2027">Haushalt 2027 beschlossen`,
		`<h2 class="lead-title"><a href="/politik/haushalt-2027">Stadtrat beschließt Haushalt mit Rekordinvestitionen</a></h2>`,
		`<h3 class="card-title"><a href="/sport/pokal-halbfinale">`, `<h2 class="latest-head" id="latest-head">Neueste Meldungen</h2>`,
		`class="el el-news-section is-opinion"`, `<a class="news-all" href="/politik">Alles aus Politik →</a>`,
		`<time class="list-date" datetime="2026-11-09T22:40:00&#43;01:00" data-day="2026-11-09" data-today-label="Heute, 22:40">09.11.2026</time>`,
	} {
		if !strings.Contains(front, want) {
			t.Errorf("the front page lacks %q", want)
		}
	}
	// The latest news are the newest articles of every section, down into the folders below them, without the top
	// stories, as many as the page says; within a day by the time they appeared (the commentary of 08:15 before that of
	// 06:45, though its title comes later).
	latest := front[strings.Index(front, `<ol class="latest-list">`):]
	latest = latest[:strings.Index(latest, "</ol>")]
	if strings.Contains(latest, "/politik/haushalt-2027") || strings.Contains(latest, "/sport/pokal-halbfinale") ||
		!strings.Contains(latest, "/lindenhain/ortsteile/oberau-dorfladen") || strings.Count(latest, "<li>") != 8 ||
		strings.Index(latest, "/meinung/mut-mit-plan") > strings.Index(latest, "/meinung/eine-bruecke-fuer-alle") {
		t.Errorf("the latest news: %s", latest)
	}
	// A section block reads its folder and the folders below it, the newest first.
	lindenhain := front[strings.Index(front, `<a href="/lindenhain">Lindenhain</a></h2>`):]
	lindenhain = lindenhain[:strings.Index(lindenhain, "</section>")]
	if !strings.Contains(lindenhain, `<div class="news-lead-main">`) || !strings.Contains(lindenhain, "/lindenhain/ortsteile/oberau-dorfladen") ||
		strings.Index(lindenhain, "neue-lindenbruecke") > strings.Index(lindenhain, "wochenmarkt-lindenplatz") {
		t.Errorf("the section Lindenhain: %s", lindenhain)
	}

	article := get("/politik/haushalt-2027")
	for _, want := range []string{
		`<a class="section-link" href="/politik">Politik</a><span class="kicker">Stadtrat</span>`, `<span class="byline-author">Von Miriam Okafor</span>`,
		`<time datetime="2026-11-10T00:25:00&#43;01:00">10. November 2026, 00:25 Uhr</time>`,
		`<meta property="article:published_time" content="2026-11-10T00:25:00+01:00">`,
		"Im Rathaus am Lindenplatz wurde bis kurz vor Mitternacht beraten.", `<span class="credit">Illustration: Lindenhainer Rundschau (Demo)</span>`,
		`<h2 class="rule-head">Mehr zum Thema</h2>`, `<a href="/meinung/mut-mit-plan">Mut zum Investieren, aber mit Plan</a>`,
		`<h2 class="rule-head"><a href="/politik">Mehr aus Politik</a></h2>`, `<li>Haushalt</li>`,
	} {
		if !strings.Contains(article, want) {
			t.Errorf("the article lacks %q", want)
		}
	}
	more := article[strings.Index(article, "Mehr aus Politik"):]
	if strings.Contains(more, `href="/politik/haushalt-2027"`) || !strings.Contains(more, `href="/politik/kreistag-busnetz"`) {
		t.Errorf("more from the section, without the article itself: %s", more)
	}

	// A section: its newest article as the lead story, the others as teasers; only the articles of its own folder.
	section := get("/lindenhain")
	if !strings.Contains(section, `<div class="section-lead">`) || !strings.Contains(section, `<h2 class="lead-title"><a href="/lindenhain/neue-lindenbruecke">`) ||
		!strings.Contains(section, `<article class="teaser has-media">`) || strings.Contains(section, "oberau-dorfladen") {
		t.Errorf("the section page: %s", textOf(do(live, "GET", "/lindenhain", site)))
	}
	// The sections bar comes from _navigation.yaml, the footer lists them with their children and the links of
	// _footer.yaml.
	if !strings.Contains(section, `<a href="/lindenhain" aria-current="page">Lindenhain</a>`) || !strings.Contains(section, `<a href="/lindenhain/ortsteile">Ortsteile</a>`) ||
		!strings.Contains(section, `<a href="/impressum">Impressum</a>`) {
		t.Errorf("the navigation and the footer")
	}
	for _, path := range []string{"/meinung", "/meinung/eine-bruecke-fuer-alle", "/lindenhain/ortsteile", "/suche?q=Br%C3%BCcke", "/ueber-uns", "/impressum", "/datenschutz", "/media/sport/pokal.svg"} {
		if w := do(live, "GET", path, site); w.Code != 200 {
			t.Errorf("GET %s: %d", path, w.Code)
		}
	}
}

// The extension brings plain views of the front page and of the section block, so a site can use it with any theme:
// here the demo site with the built-in one.
func TestNewspaperExtensionWorksInAnyTheme(t *testing.T) {
	env, sites := shippedSites(t, "demo")
	for name, yaml := range map[string]string{
		"demo/_site.yaml": "type: site\ntitle: demo\nfields:\n  extensions: [club, demo, newspaper]\n",
		"demo/paper/index.yaml": "type: front\ntitle: Paper\nfields:\n  latest_source: /paper\n  latest_limit: 1\n  elements:\n" +
			"    - {type: news-section, source: /paper/local, limit: 2}\n",
		"demo/paper/local/index.yaml": "type: article-list\ntitle: Local\n",
		"demo/paper/local/a.yaml":     "type: article\ntitle: Alpha\nmeta: {date: \"2026-10-05\"}\nfields: {kicker: Town hall}\n",
		"demo/paper/local/b.yaml":     "type: article\ntitle: Beta\nmeta: {date: \"2026-10-04\"}\n",
		"demo/paper/local/c.yaml":     "type: article\ntitle: Gamma\nmeta: {date: \"2026-10-03\"}\n",
		"demo/paper/local/d/e.yaml":   "type: article\ntitle: Delta\nmeta: {date: \"2026-10-02\"}\n",
		"demo/paper/local/f/g.yaml":   "type: article\ntitle: Epsilon\nmeta: {date: \"2026-10-01\"}\n",
	} {
		path := filepath.Join(sites, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	publish(t, env.handler("editorial"), "Newspaper in the built-in theme")
	live := env.handler("live")
	demo := host("demo.localtest.me")
	eventually(t, "live", func() bool { return do(live, "GET", "/paper", demo).Code == 200 })
	page := do(live, "GET", "/paper", demo).Body.String()
	// The top stories are the three newest, the latest news the one after them; the section block its two newest.
	latest := page[strings.Index(page, "Latest news"):]
	latest = latest[:strings.Index(latest, "</ol>")]
	if !strings.Contains(latest, ">Delta</a>") || strings.Contains(latest, ">Alpha</a>") || strings.Contains(latest, ">Epsilon</a>") {
		t.Errorf("the latest news in the built-in theme: %s", latest)
	}
	block := page[strings.Index(page, `class="el el-news-section"`):]
	if !strings.Contains(block, `<a href="/paper/local">Local</a>`) || !strings.Contains(block, ">Beta</a>") || strings.Contains(block, ">Gamma</a>") {
		t.Errorf("the section block in the built-in theme: %s", block)
	}
}
