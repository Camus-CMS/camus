package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The demo site of the handbook runs on the extension Docs and its theme Manual: the navigation is the table of contents
// beside every page, with the current page and its part marked; the headings of a page are its contents, each with an
// anchor; Previous and Next follow the navigation; the content elements note, code, table and steps; a part lists its
// pages; the pages in German are the translations of those in English.
func TestHandbookSidebarContentsAndPager(t *testing.T) {
	env, _ := shippedSites(t, "handbook")
	publish(t, env.handler("editorial"), "Handbook")
	live := env.handler("live")
	site := host("handbook.localtest.me")
	get := func(path string) string {
		t.Helper()
		w := do(live, "GET", path, site)
		if w.Code != 200 {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	eventually(t, "live serves the site", func() bool {
		return strings.Contains(do(live, "GET", "/", site).Body.String(), "Camus Handbook")
	})

	page := get("/pages/editing-pages")
	for _, want := range []string{
		"/assets/css/manual.css", `<li class="side-part is-here">`, `<a href="/pages/editing-pages" aria-current="page">Editing pages</a>`,
		`<a href="/reference/about-this-site">About this site</a>`,
		`<li><a href="/">Editorial handbook</a></li><li><a href="/pages">Pages</a></li><li><span aria-current="page">Editing pages</span></li>`,
		`<details class="contents-box"><summary>On this page</summary>`, `<ul class="contents" data-contents>`,
		`<li><a href="#the-editor">The editor</a></li>`, `<li><a href="#the-form">The form</a></li>`,
		// a heading a link leads to has its anchor in the text; the others get one from their text, marked as such
		`<h2 id="the-editor">The editor</h2>`, `<h2 id="the-form" data-camus-auto-id>The form</h2>`,
		`<a class="pager-link is-prev" rel="prev" href="/pages/finding-and-creating-pages"><span class="pager-dir">Previous</span><span class="pager-title">Finding and creating pages</span></a>`,
		`<a class="pager-link is-next" rel="next" href="/pages/content-elements"><span class="pager-dir">Next</span><span class="pager-title">Content elements</span></a>`,
		`<a href="/de/seiten/seiten-bearbeiten" hreflang="de" lang="de">DE</a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	// a link to a chapter leads to its page, one to a heading of another chapter to its anchor there
	if !strings.Contains(get("/getting-started/the-essentials"), `<a href="/working-together/publishing">chapter 12</a>`) {
		t.Errorf("the link to a chapter")
	}

	// a table of the handbook, a table without a head (its first column heads the rows), and its numbered lists as steps
	if p := get("/getting-started/the-essentials"); !strings.Contains(p, `<thead><tr><th scope="col">Stage</th>`) ||
		!strings.Contains(p, `<td><strong>Draft</strong></td>`) {
		t.Errorf("the table: %s", textOf(do(live, "GET", "/getting-started/the-essentials", site)))
	}
	if p := get("/pages/copying-moving-deleting-undoing"); strings.Contains(p, "<thead>") ||
		!strings.Contains(p, `<th scope="row"><strong>Duplicate</strong></th>`) {
		t.Errorf("the table without a head")
	}

	about := get("/reference/about-this-site")
	for _, want := range []string{
		`<aside class="el el-note is-warning">`, `<aside class="el el-note is-tip">`, `<span class="code-lang">YAML</span>`,
		`<button class="code-copy" type="button" hidden data-copy data-copied="Copied">Copy</button>`,
		`<ol class="steps"><li>Change <code>docs/HANDBOOK.md</code> and <code>docs/HANDBOOK.de.md</code>.</li>`,
		`<figcaption class="code-caption">content/sites/handbook/_navigation.yaml (an excerpt)</figcaption>`,
	} {
		if !strings.Contains(about, want) {
			t.Errorf("the page about the site lacks %q", want)
		}
	}
	if strings.Contains(about, `rel="next"`) {
		t.Errorf("the last page has no next one")
	}

	// a part lists its pages with their descriptions; the home page lists the parts
	if part := get("/pages"); !strings.Contains(part, `href="/pages/copying-moving-deleting-undoing"`) || !strings.Contains(part, "the history of a page.") {
		t.Errorf("the part: %s", textOf(do(live, "GET", "/pages", site)))
	}
	if home := get("/"); !strings.Contains(home, `href="/working-together"`) || strings.Contains(home, "DAM.md") {
		t.Errorf("the home page: %s", textOf(do(live, "GET", "/", site)))
	}

	// in German
	de := get("/de/seiten/seiten-bearbeiten")
	for _, want := range []string{
		`<html lang="de"`, `<summary>Auf dieser Seite</summary>`, `<span class="pager-dir">Zurück</span>`, `<span class="pager-dir">Weiter</span>`,
		`<a href="/de/seiten/seiten-bearbeiten" aria-current="page">Seiten bearbeiten</a>`, `<a href="/pages/editing-pages" hreflang="en" lang="en">EN</a>`,
		`<p class="updated">Stand: `,
	} {
		if !strings.Contains(de, want) {
			t.Errorf("the German page lacks %q", want)
		}
	}
	for _, path := range []string{"/search?q=workspace", "/de/suche?q=Arbeitsstand", "/de", "/de/nachschlagen/ueber-diese-site", "/media/favicon.svg"} {
		if w := do(live, "GET", path, site); w.Code != 200 {
			t.Errorf("GET %s: %d", path, w.Code)
		}
	}
}

// The extension brings plain views of its type and its elements, so a site can use it with any theme: here the demo
// site with the built-in one.
func TestDocsExtensionWorksInAnyTheme(t *testing.T) {
	env, sites := shippedSites(t, "demo")
	for name, yaml := range map[string]string{
		"demo/_site.yaml": "type: site\ntitle: demo\nfields:\n  extensions: [club, demo, docs]\n",
		"demo/guide.yaml": "type: doc\ntitle: Guide\nfields:\n  teaser: Short.\n  body: \"## First part\\n\\nText.\\n\\n## Second part {#two}\\n\\nMore.\"\n  elements:\n" +
			"    - {type: note, tone: tip, body: \"A tip.\"}\n" +
			"    - {type: code, language: Go, code: \"fmt.Println(1 < 2)\"}\n" +
			"    - {type: table, rows: \"| A | B |\\n|---|---|\\n| 1 | 2 \\\\| 3 |\"}\n" +
			"    - {type: table, rows: \"Duplicate | a copy\\nMove | another place\", head: false, side: true}\n" +
			"    - {type: steps, title: How it works, steps: \"One\\n\\nTwo\"}\n",
	} {
		path := filepath.Join(sites, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	publish(t, env.handler("editorial"), "Docs in the built-in theme")
	live := env.handler("live")
	demo := host("demo.localtest.me")
	eventually(t, "live", func() bool { return do(live, "GET", "/guide", demo).Code == 200 })
	page := do(live, "GET", "/guide", demo).Body.String()
	for _, want := range []string{
		`<a href="#first-part">First part</a>`, `<a href="#two">Second part</a>`, `<h2 id="first-part" data-camus-auto-id>First part</h2>`,
		`<h2 id="two">Second part</h2>`, `class="el el-note is-tip"`, ">Tip</p>", "fmt.Println(1 &lt; 2)",
		`>A</th>`, `>2 | 3</td>`, `<ol><li>One</li><li>Two</li></ol>`,
		`vertical-align:top">Duplicate</th><td style="padding`, // the first column heads the rows
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page in the built-in theme lacks %q", want)
		}
	}
}
