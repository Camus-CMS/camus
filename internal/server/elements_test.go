package server_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// shippedSites copies the demo sites named, the library, the themes and the extensions into a temporary directory and
// starts the shipped configuration on it. A test names the sites it looks at: a publish renders every page of every
// site there is, which takes ten times as long for all the demo sites as for one of them. everySite names them all,
// for the tests that are about the demo content as a whole.
func shippedSites(t *testing.T, sites ...string) (*env, string) {
	t.Helper()
	if len(sites) == 0 {
		t.Fatal("shippedSites: name the demo sites the test looks at")
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "content", "site-store"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, site := range sites {
		copyTree(t, filepath.Join("../../content/sites", site), filepath.Join(root, "content", "sites", site))
		copyTree(t, filepath.Join("../../content/site-store", site+".yaml"), filepath.Join(root, "content", "site-store", site+".yaml"))
	}
	copyTree(t, "../../content/library", filepath.Join(root, "content", "library"))
	copyTree(t, "../../themes", filepath.Join(root, "themes"))
	copyTree(t, "../../extensions", filepath.Join(root, "extensions"))
	text := shippedConfigIn(t, root)
	env := &env{t: t, cfgPath: filepath.Join(root, "camus.yaml")}
	if err := os.WriteFile(env.cfgPath, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return env, filepath.Join(root, "content", "sites")
}

// everySite returns the names of the demo sites: of the files in their site store.
func everySite(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("../../content/site-store/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("the demo content has no site store: %v", err)
	}
	var sites []string
	for _, file := range files {
		sites = append(sites, strings.TrimSuffix(filepath.Base(file), ".yaml"))
	}
	return sites
}

// shippedConfigIn returns the shipped configuration with its mounts moved to root (where the caller copied the
// content, the themes and the extensions) and its storage and visitors.dir to root/data, so that the releases, the
// drafts and the accounts of one test are not those of another. Its releases take no image variants along: making those of the whole
// demo content takes minutes, and these tests look at other things (the live server converts what they ask for). A
// publish waits until its release is prepared, the HTML of its pages rendered, however slow the machine (wait: 0s, no
// limit): with the race detector on the two processors of the CI, that of a whole demo site took more than 2 minutes.
func shippedConfigIn(t *testing.T, root string) string {
	t.Helper()
	raw, err := os.ReadFile("../../configs/camus.yaml") // the example configuration must itself be valid
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"\npublish:\n", "\nstorage: ./data\n"} {
		if !strings.Contains(string(raw), line) {
			t.Fatalf("the shipped configuration has no line %q", strings.TrimSpace(line))
		}
	}
	return strings.NewReplacer("./content/sites", filepath.Join(root, "content", "sites"),
		"./content/site-store", filepath.Join(root, "content", "site-store"),
		"./content/library", filepath.Join(root, "content", "library"),
		"./themes", filepath.Join(root, "themes"), "./extensions", filepath.Join(root, "extensions"),
		"\nstorage: ./data\n", "\nstorage: "+filepath.Join(root, "data")+"\n",
		"./data/visitors", filepath.Join(root, "data", "visitors"),
		"\npublish:\n", "\npublish:\n  variants: false\n  wait: 0s\n").Replace(string(raw))
}

const elementsPage = `type: page
title: Elements
fields:
  body: Introduction
  elements:
    - {type: text, body: "## Welcome\n\nA paragraph."}
    - {type: article-list, title: Latest, source: /posts, limit: 2, layout: cards}
    - type: columns
      layout: "2:1"
      columns:
        - elements:
            - {type: text, body: "Left column"}
            - type: columns
              layout: "1:1:1"
              columns:
                - elements: [{type: text, body: "inner one"}]
                - elements: [{type: text, body: "inner two"}]
                - elements: [{type: text, body: "inner three"}]
        - elements:
            - {type: event-list, title: Events, source: /element-events, limit: 2, layout: list, empty_text: Nothing planned}
    - {type: image, image: "ref:/media/cover-hello.svg", alt: Three circles, caption: Our sign}
`

func TestContentElementsRenderResponsivelyInEveryTheme(t *testing.T) {
	env, sites := shippedSites(t, "blog", "demo")
	soon := func(days int) string { return time.Now().AddDate(0, 0, days).Format("2006-01-02") + "T19:00" }
	for name, yaml := range map[string]string{
		"blog/element-events/zz-one.yaml":   "type: event\ntitle: One\nfields:\n  start: \"" + soon(3) + "\"\n  location: Hall\n  teaser: t\n  body: x\n",
		"blog/element-events/zz-two.yaml":   "type: event\ntitle: Two\nfields:\n  start: \"" + soon(4) + "\"\n  location: Hall\n  teaser: t\n  body: x\n",
		"blog/element-events/zz-three.yaml": "type: event\ntitle: Three\nfields:\n  start: \"" + soon(5) + "\"\n  location: Hall\n  teaser: t\n  body: x\n",
		"blog/elements.yaml":                elementsPage,
		// The demo site uses the built-in theme: the core elements must work there as well, with posts from its own
		// /news folder.
		"demo/elements.yaml": strings.ReplaceAll(strings.ReplaceAll(strings.Replace(elementsPage, "ref:/media/cover-hello.svg", "ref:/media/camus.svg", 1), "/posts", "/news"), "/element-events", "/news"),
	} {
		// the events lie in a folder of their own: the demo events must not come between them
		if err := os.MkdirAll(filepath.Dir(filepath.Join(sites, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sites, name), []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	publish(t, env.handler("editorial"), "Elements")
	live := env.handler("live")
	eventually(t, "live", func() bool { return do(live, "GET", "/elements", host("blog.localtest.me")).Code == 200 })
	page := do(live, "GET", "/elements", host("blog.localtest.me")).Body.String()

	// Text: the blocks syntax is rendered as headings and paragraphs.
	if !strings.Contains(page, "<h2>Welcome</h2>") || !strings.Contains(page, "<p>A paragraph.</p>") {
		t.Errorf("the text element: %.2000s", page)
	}
	// Articles: the two newest articles of /posts as cards, under their own heading.
	posts := between(page, `class="el el-article-list"`, "</section>")
	if strings.Count(posts, `<article class="card">`) != 2 || !strings.Contains(posts, "<h2>Latest</h2>") {
		t.Errorf("the article list shows two cards: %s", posts)
	}
	if newest := strings.Index(posts, "More pictures for an event"); newest < 0 || newest > strings.Index(posts, "Publishing from the editor") {
		t.Errorf("newest first: %s", posts)
	}
	// Columns: flex with a basis per share, so they wrap by themselves, without any media query.
	outer := between(page, `class="el el-columns"`, `class="el el-image"`)
	if !strings.Contains(outer, "display:flex;flex-wrap:wrap") || !strings.Contains(outer, "flex:2 1 22rem") || !strings.Contains(outer, "flex:1 1 11rem") {
		t.Errorf("a 2:1 layout: the first column twice as wide as the second: %.1500s", outer)
	}
	if strings.Count(page, `class="el-col"`) != 5 { // 2 + 3 nested
		t.Errorf("five columns in total: %d", strings.Count(page, `class="el-col"`))
	}
	for _, inner := range []string{"inner one", "inner two", "inner three", "Left column"} {
		if !strings.Contains(page, inner) {
			t.Errorf("nested column content %q is missing", inner)
		}
	}
	if strings.Contains(page, "@media") && strings.Contains(between(page, `class="el el-columns"`, `class="el el-image"`), "@media") {
		t.Error("the columns must not depend on a media query")
	}
	// Events: only the two nearest of the three, as rows (teasers).
	events := between(page, `class="el el-event-list"`, "</section>")
	if !strings.Contains(events, "Events") || !strings.Contains(events, "One") || !strings.Contains(events, "Two") || strings.Contains(events, "Three") {
		t.Errorf("the event list honors its limit: %s", events)
	}
	// Image: through Env.Picture, with the description and the caption.
	if image := between(page, `class="el el-image"`, "</figure>"); !strings.Contains(image, `alt="Three circles"`) || !strings.Contains(image, "Our sign") {
		t.Errorf("the image element: %s", image)
	}
	// Live pages carry no editing markers at all.
	if strings.Contains(page, "data-camus-element") {
		t.Error("live output must not contain editing markers")
	}

	// The same page in the built-in theme (the core elements are a fallback for every theme).
	demo := do(live, "GET", "/elements", host("demo.localtest.me")).Body.String()
	if !strings.Contains(demo, "<h2>Welcome</h2>") || strings.Count(demo, `class="el-col"`) != 5 || !strings.Contains(demo, "flex:2 1 22rem") {
		t.Errorf("the built-in theme renders the elements too: %.1500s", demo)
	}
	if !strings.Contains(demo, `class="el el-article-list"`) || strings.Contains(between(demo, `class="el el-article-list"`, "</section>"), "<article class=\"card\">") {
		t.Error("a theme without card views falls back to teasers")
	}

	// In the editor the same page carries the markers the editing UI needs, also for elements inside columns, and for
	// the lists themselves.
	edited := do(env.handler("editorial"), "GET", "/elements", asEditor, host("blog.localtest.me")).Body.String()
	for _, want := range []string{
		`data-camus-elements="fields.elements"`, `data-camus-element="fields.elements.0" data-camus-element-type="text"`,
		`data-camus-element="fields.elements.2" data-camus-element-type="columns"`,
		`data-camus-elements="fields.elements.2.columns.0.elements"`,
		`data-camus-element="fields.elements.2.columns.0.elements.1.columns.2.elements.0"`, // the third inner column
		`data-camus-field="fields.elements.0.body" data-camus-kind="blocks"`,
		`data-camus-field="fields.elements.2.columns.0.elements.0.body" data-camus-kind="blocks"`,
	} {
		if !strings.Contains(edited, want) {
			t.Errorf("editing mode lacks %s", want)
		}
	}
}

// The elements of the core for running text and links, in the built-in theme and in a theme of an extension that has
// no views of its own for them: a video of YouTube behind a button (nothing of the service on the page before the
// click), a note, questions with their answers for search engines, buttons, downloads with their kind and size, a
// divider.
func TestTheElementsOfTheCoreForVideosNotesQuestionsButtonsAndFiles(t *testing.T) {
	env, sites := shippedSites(t, "blog", "demo")
	const page = `type: page
title: More elements
fields:
  elements:
    - {type: embed, url: "https://youtu.be/dQw4w9WgXcQ?t=90", title: The first rehearsal, caption: Filmed by Anna, ratio: "4:3"}
    - {type: embed, url: "https://example.org/film"}
    - {type: note, tone: warning, body: "Doors close at **eight**."}
    - {type: note, tone: note, body: "A plain note."}
    - {type: faq, title: Questions, body: "Before them all.\n\n## Is it free? {#free}\n\nYes, *always*.\n\n## Where?\n\nIn the hall."}
    - {type: button, label: Buy tickets, link: "ref:/", look: outline, center: true}
    - {type: button, label: Write to us, link: "mailto:info@example.org"}
    - {type: downloads, title: Forms, files: ["ref:/media/forms/sign-up.pdf", "ref:/media/forms/rules.pdf"]}
    - {type: divider, look: dots}
`
	files := map[string]string{
		"media/forms/sign-up.pdf":            "%PDF-1.4\n" + strings.Repeat("x", 2000),
		"media/forms/rules.pdf":              "%PDF-1.4\n",
		"media/forms/_meta/sign-up.pdf.yaml": "title: Sign-up form\n",
		"more-elements.yaml":                 page,
	}
	for _, site := range []string{"blog", "demo"} {
		for name, text := range files {
			file := filepath.Join(sites, site, name)
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	publish(t, env.handler("editorial"), "More elements")
	live := env.handler("live")
	for _, site := range []string{"blog", "demo"} {
		eventually(t, site, func() bool { return do(live, "GET", "/more-elements", host(site+".localtest.me")).Code == 200 })
		page := do(live, "GET", "/more-elements", host(site+".localtest.me")).Body.String()
		embed := between(page, `class="el el-embed"`, "</figure>")
		for _, want := range []string{
			`aspect-ratio:4 / 3`,
			`data-embed="https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ?autoplay=1&amp;rel=0&amp;start=90"`,
			`data-embed-title="The first rehearsal"`, "Play the video: The first rehearsal",
			"It is loaded from YouTube, which then learns of your visit.",
			`<a href="https://www.youtube.com/watch?v=dQw4w9WgXcQ&amp;t=90s">Watch on YouTube</a>`, "Filmed by Anna",
		} {
			if !strings.Contains(embed, want) {
				t.Errorf("%s: the video lacks %s: %s", site, want, embed)
			}
		}
		if strings.Contains(page, "<iframe") || strings.Count(page, `class="el el-embed"`) != 1 {
			t.Errorf("%s: no player before the click, and nothing for an address of no video service", site)
		}
		if note := between(page, `class="el el-note is-warning"`, "</aside>"); !strings.Contains(note, "#c0392b") ||
			!strings.Contains(note, ">Warning</p>") || !strings.Contains(note, "<strong>eight</strong>") {
			t.Errorf("%s: a warning: %s", site, note)
		}
		if note := between(page, `class="el el-note is-note"`, "</aside>"); !strings.Contains(note, ">Note</p>") {
			t.Errorf("%s: a note named by its kind: %s", site, note)
		}
		faq := between(page, `class="el el-faq"`, "</section>")
		for _, want := range []string{
			"<h2>Questions</h2>", "<p>Before them all.</p>", `<details id="free">`, "<summary>Is it free?</summary>",
			"<em>always</em>", "<summary>Where?</summary>", `<script type="application/ld+json">`,
			`"acceptedAnswer":{"@type":"Answer","text":"Yes, always."}`, `"@type":"FAQPage"`,
		} {
			if !strings.Contains(faq, want) {
				t.Errorf("%s: the questions lack %s: %s", site, want, faq)
			}
		}
		if button := between(page, `el el-button is-outline`, "</p>"); !strings.Contains(button, "text-align:center") ||
			!strings.Contains(button, `<a href="/" style="display:inline-block;`) || !strings.Contains(button, `background:transparent`) ||
			!strings.Contains(button, `>Buy tickets</a>`) {
			t.Errorf("%s: an outlined button to the home page: %s", site, button)
		}
		if !strings.Contains(page, `<a href="mailto:info@example.org"`) || !strings.Contains(page, `background:var(--accent-text,#1d5fa8)`) {
			t.Errorf("%s: a button that writes an e-mail", site)
		}
		downloads := between(page, `class="el el-downloads"`, "</section>")
		for _, want := range []string{
			"<h2>Forms</h2>", `download>Sign-up form</a> <small>(PDF, 2 KB)</small>`, `href="/media/forms/rules.pdf?v=`,
			`download>rules.pdf</a> <small>(PDF, 9 B)</small>`,
		} {
			if !strings.Contains(downloads, want) {
				t.Errorf("%s: the downloads lack %s: %s", site, want, downloads)
			}
		}
		if !strings.Contains(page, `class="el el-divider is-dots"`) {
			t.Errorf("%s: the divider", site)
		}
	}

	// While editing, the questions are the text as it is written, and the video no more than its button.
	edited := do(env.handler("editorial"), "GET", "/more-elements", asEditor, host("demo.localtest.me")).Body.String()
	if !strings.Contains(edited, `data-camus-field="fields.elements.4.body" data-camus-kind="blocks"`) ||
		strings.Contains(between(edited, `class="el el-faq"`, "</section>"), "<details") || strings.Contains(edited, "data-embed=") {
		t.Errorf("editing mode: %.3000s", between(edited, `class="el el-embed"`, `class="el el-button`))
	}
}

// between returns the part of s from the first occurrence of start up to (not including) the first end after it.
func between(text, start, end string) string {
	i := strings.Index(text, start)
	if i < 0 {
		return ""
	}
	j := strings.Index(text[i+len(start):], end)
	if j < 0 {
		return text[i:]
	}
	return text[i : i+len(start)+j]
}

func TestInvalidElementsAreRefusedAtPublishButTolerated(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	editorial := env.handler("editorial")
	publish(t, editorial, "first")
	write := func(yaml string) {
		if err := os.WriteFile(filepath.Join(sites, "blog", "broken.yaml"), []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct{ yaml, want string }{
		"unknown type": {"type: page\ntitle: K\nfields:\n  elements:\n    - {type: slideshow}\n", `unknown element type`},
		"limit":        {"type: page\ntitle: K\nfields:\n  elements:\n    - {type: article-list, source: /posts, limit: 500}\n", "at most 50"},
		"nested":       {"type: page\ntitle: K\nfields:\n  elements:\n    - {type: columns, layout: \"1:1\", columns: [{elements: [{type: columns, layout: \"1:1\", columns: [{elements: [{type: columns, layout: \"1:1\", columns: [{elements: []}, {elements: []}]}]}, {elements: []}]}]}, {elements: []}]}\n", "nested one level deep"},
	} {
		write(tc.yaml)
		w := do(editorial, "POST", "/_camus/api/publish", `{"message":"x"}`, asAdmin)
		if w.Code != 422 || !strings.Contains(w.Body.String(), tc.want) || !strings.Contains(w.Body.String(), "/sites/blog/broken.yaml") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	// As a draft such a page can be saved and viewed in the editor; an unknown element shows up as a note, not as a
	// crash.
	write("type: page\ntitle: K\nfields:\n  elements:\n    - {type: slideshow}\n    - {type: text, body: Onward}\n")
	draft := do(editorial, "GET", "/broken", asEditor, host("blog.localtest.me"))
	if draft.Code != 200 || !strings.Contains(draft.Body.String(), "Unknown element “slideshow”") || !strings.Contains(draft.Body.String(), "Onward") {
		t.Errorf("a draft with an unknown element still renders: %d %.800s", draft.Code, draft.Body)
	}
	// Remove the broken page and the site publishes again.
	os.Remove(filepath.Join(sites, "blog", "broken.yaml"))
	if w := do(editorial, "POST", "/_camus/api/publish", `{"message":"fixed"}`, asAdmin); w.Code != 201 && w.Code != 200 && w.Code != 409 {
		t.Errorf("after the fix: %d %s", w.Code, w.Body)
	}
}

// An element that points at a folder (source: /posts) follows when the folder is renamed, like every other path value.
func TestMovingAFolderUpdatesTheSourceOfElements(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	if err := os.WriteFile(filepath.Join(sites, "blog", "elements.yaml"), []byte(elementsPage), 0o644); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	w := do(editorial, "POST", "/_camus/api/files/move", `{"source":"/sites/blog/posts","target":"/sites/blog/journal"}`, asEditor)
	if w.Code != 200 {
		t.Fatalf("move: %d %s", w.Code, w.Body)
	}
	moved, _ := os.ReadFile(filepath.Join(sites, "blog", "elements.yaml"))
	if !regexp.MustCompile(`source: /journal, limit: 2`).Match(moved) || strings.Contains(string(moved), "source: /posts") {
		t.Errorf("the element's source follows the folder:\n%s", moved)
	}
	publish(t, editorial, "after the move")
}

// The demo page that is made of elements works as shipped: it publishes (so the check of the elements accepts it), and
// renders.
func TestTheShippedBuildingBlocksPage(t *testing.T) {
	env := newEnv(t)
	_ = env
	e2, _ := shippedSites(t, "blog")
	publish(t, e2.handler("editorial"), "Demo")
	live := e2.handler("live")
	eventually(t, "live", func() bool { return do(live, "GET", "/building-blocks", host("blog.localtest.me")).Code == 200 })
	page := do(live, "GET", "/building-blocks", host("blog.localtest.me")).Body.String()
	for _, want := range []string{"A page built from parts", "Wide and narrow", "New in the journal", "Upcoming dates", "More to read", "This is how one pictures a page made of building blocks.", "flex:2 1 22rem", "flex:1 1 11rem"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if got := strings.Count(between(page, `class="el el-article-list"`, "</section>"), "<li") + strings.Count(page, `class="card"`); got == 0 {
		t.Error("the post lists show posts")
	}
	if !strings.Contains(page, `href="/building-blocks"`) {
		t.Error("the page is in the navigation")
	}
}

// The editor gets the schemas of the core types for every site, whichever theme it uses.
func TestTheEditorGetsTheCoreSchemasForEverySite(t *testing.T) {
	e, _ := shippedSites(t, everySite(t)...)
	w := do(e.handler("editorial"), "GET", "/_camus/api/sites", asEditor)
	var sites []struct {
		Name    string `json:"name"`
		Theme   string `json:"theme"`
		Schemas map[string]struct {
			Title  string                        `json:"title"`
			Fields []struct{ Name, Type string } `json:"fields"`
		} `json:"schemas"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &sites); err != nil || len(sites) < 2 {
		t.Fatalf("%v %s", err, w.Body)
	}
	for _, entry := range sites {
		for _, typ := range []string{"article", "page", "event", "event-list"} {
			if entry.Schemas[typ].Title == "" {
				t.Errorf("site %s (theme %s) has no schema for %s", entry.Name, entry.Theme, typ)
			}
		}
		var page []string
		for _, f := range entry.Schemas["page"].Fields {
			page = append(page, f.Name+":"+f.Type)
		}
		if !strings.Contains(strings.Join(page, " "), "elements:elements") || !strings.Contains(strings.Join(page, " "), "body:blocks") {
			t.Errorf("site %s: the page schema has a body and an elements field: %v", entry.Name, page)
		}
	}
}

// A theme without types of its own used to skip the whole check at publish time, elements included.
func TestAThemeWithoutTypesStillChecksElementsAndCoreTypes(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	root := filepath.Dir(sites) // <root>/content
	themes := filepath.Join(filepath.Dir(root), "themes")
	// The smallest possible theme: no types, no elements, one template.
	if err := os.MkdirAll(filepath.Join(themes, "bare", "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themes, "bare", "theme.yaml"), []byte("title: Bare\nversion: 1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themes, "bare", "templates", "default.full.gohtml"), []byte("<h1>{{.Model.Title}}</h1>{{.Env.Elements .Model.Fields.elements \"fields.elements\"}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sites, "blog", "_site.yaml"), []byte("type: site\nfields:\n  theme: bare\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	publish(t, editorial, "bare")
	if err := os.WriteFile(filepath.Join(sites, "blog", "broken.yaml"), []byte("type: page\ntitle: K\nfields:\n  elements:\n    - {type: article-list, source: /posts, limit: 500}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := do(editorial, "POST", "/_camus/api/publish", `{"message":"x"}`, asAdmin)
	if w.Code != 422 || !strings.Contains(w.Body.String(), "at most 50") {
		t.Errorf("the elements are checked under a theme without types: %d %s", w.Code, w.Body)
	}
	os.Remove(filepath.Join(sites, "blog", "broken.yaml"))
	if err := os.WriteFile(filepath.Join(sites, "blog", "events", "no-start.yaml"), []byte("type: event\ntitle: No start\nfields:\n  location: Hall\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"message":"x"}`, asAdmin); w.Code != 422 || !strings.Contains(w.Body.String(), `\"Start\" is required`) {
		t.Errorf("the core event type is checked under a theme without types: %d %s", w.Code, w.Body)
	}
}

// In the grid of an events element the cards are narrow. An event with an image shows the image above the text
// (Aurora's card puts them side by side elsewhere, which would squeeze both here). The markup is what the test can
// check; the layout itself is a rule in aurora.css.
func TestEventCardsInAnElementStackImageAndText(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	soon := time.Now().AddDate(0, 0, 3).Format("2006-01-02") + "T19:00"
	for name, yaml := range map[string]string{
		"blog/events/zz-with-image.yaml": "type: event\ntitle: With image\nfields:\n  start: \"" + soon + "\"\n  location: Hall\n  teaser: A teaser\n  image: ref:/media/event-meetup.svg\n  image_alt: A stage\n  body: x\n",
		"blog/list.yaml":                 "type: page\ntitle: List\nfields:\n  elements:\n    - {type: event-list, source: /events, limit: 3, layout: cards}\n",
	} {
		if err := os.WriteFile(filepath.Join(sites, name), []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	publish(t, env.handler("editorial"), "x")
	live := env.handler("live")
	eventually(t, "live", func() bool { return do(live, "GET", "/list", host("blog.localtest.me")).Code == 200 })
	page := do(live, "GET", "/list", host("blog.localtest.me")).Body.String()
	grid := between(page, `class="el-grid"`, "</section>")
	// the card of the event of the test: an event of the shipped sites may come first, on the same day
	start := strings.LastIndex(grid[:max(strings.Index(grid, "With image"), 0)], `class="card event-card`)
	card := between(grid[max(start, 0):], `class="card event-card`, "</article>")
	if !strings.Contains(card, "has-media") || !strings.Contains(card, `class="event-media"`) || !strings.Contains(card, "A teaser") {
		t.Fatalf("the card of an event with an image sits in the grid of the element:\n%.1500s", grid)
	}
	if strings.Index(card, `class="event-media"`) > strings.Index(card, `class="card-body"`) {
		t.Error("the image comes before the text in the markup, so a single column puts it on top")
	}
	css, err := os.ReadFile("../../extensions/aurora/themes/aurora/assets/css/aurora.css")
	if err != nil {
		t.Fatal(err)
	}
	rule := between(string(css), ".el-grid .event-card.has-media {", "}")
	if !strings.Contains(rule, "grid-template-columns: minmax(0, 1fr)") {
		t.Errorf("in the grid of an element the card has one column, image above text: %q", rule)
	}
	if !strings.Contains(between(string(css), ".el-grid .event-card.has-media .event-media {", "}"), "aspect-ratio") {
		t.Error("the image keeps a fixed shape on top of the card")
	}
}

// Lists put the newest page first. A page without a date has no place in that order and comes last (it used to lead the
// list).
func TestAPageWithoutADateComesLastInAList(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	undated := "type: article\ntitle: No date\nfields:\n  teaser: The date is missing here\n"
	if err := os.WriteFile(filepath.Join(sites, "blog/posts/zz-no-date.yaml"), []byte(undated), 0o644); err != nil {
		t.Fatal(err)
	}
	publish(t, env.handler("editorial"), "x")
	live := env.handler("live")
	blog := host("blog.localtest.me")
	eventually(t, "live", func() bool {
		return strings.Contains(do(live, "GET", "/posts?page=12", blog).Body.String(), "No date")
	})
	// 137 posts with a date and the one without, twelve on a page: the last page holds the five oldest and then it.
	cards := strings.Split(between(do(live, "GET", "/posts?page=12", blog).Body.String(), `<main`, "</main>"), `<article class="card"`)[1:]
	if len(cards) != 6 {
		t.Fatalf("the last page: %d cards", len(cards))
	}
	if !strings.Contains(cards[len(cards)-1], "No date") {
		t.Errorf("the page without a date comes last, not first:\n%.600s", cards[0])
	}
	first := strings.Split(do(live, "GET", "/posts", blog).Body.String(), `<article class="card"`)
	if len(first) < 2 || !strings.Contains(first[1], "More pictures for an event") {
		t.Errorf("the newest dated post leads")
	}
}

// A date in meta is checked when publishing (as the dates of an event are): "2026-9-1" would sort wrongly, so it is
// refused with the place.
func TestAnInvalidMetaDateIsRefusedWhenPublishing(t *testing.T) {
	env, sites := shippedSites(t, "blog")
	editorial := env.handler("editorial")
	page := filepath.Join(sites, "blog", "posts", "wrong-date.yaml")
	if err := os.WriteFile(page, []byte("type: article\ntitle: Wrong\nmeta:\n  date: \"2026-9-1\"\n  tags: Basics\nfields:\n  teaser: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := do(editorial, "POST", "/_camus/api/publish", `{"message":"x"}`, asAdmin)
	body := w.Body.String()
	if w.Code != 422 || !strings.Contains(body, "wrong-date.yaml") || !strings.Contains(body, `must be a date and time like 2026-10-24T20:00`) || !strings.Contains(body, `meta \"Tags\"`) {
		t.Fatalf("refused, with the page and both problems: %d %s", w.Code, body)
	}
	if err := os.WriteFile(page, []byte("type: article\ntitle: Right\nmeta:\n  date: \"2026-09-01\"\n  tags: [Basics]\nfields:\n  teaser: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	publish(t, editorial, "corrected")
	// an event does not check meta
	if err := os.WriteFile(filepath.Join(sites, "blog", "events", "odd-meta.yaml"), []byte("type: event\ntitle: Odd meta\nmeta:\n  date: someday\nfields:\n  start: \"2026-12-01T19:00\"\n  location: Hall\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	publish(t, editorial, "an event with an odd meta date")
}

// The editor learns the effective meta fields: per type with a schema, and the shared ones for every other type.
func TestTheEditorGetsTheMetaFields(t *testing.T) {
	e, _ := shippedSites(t, everySite(t)...)
	w := do(e.handler("editorial"), "GET", "/_camus/api/sites", asEditor)
	type field struct{ Name, Type string }
	var sites []struct {
		Name    string  `json:"name"`
		Meta    []field `json:"meta"`
		Schemas map[string]struct {
			Meta []struct {
				Name, Type string
				Default    any
			} `json:"meta"`
		} `json:"schemas"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &sites); err != nil || len(sites) < 2 {
		t.Fatalf("%v %s", err, w.Body)
	}
	for _, entry := range sites {
		if fmt.Sprint(entry.Meta) != "[{date date} {description textarea} {noindex boolean} {offline_at datetime}]" {
			t.Errorf("site %s: the shared meta is the date and what search engines read: %v", entry.Name, entry.Meta)
		}
		var article []string
		for _, f := range entry.Schemas["article"].Meta {
			article = append(article, f.Name+":"+f.Type)
		}
		if strings.Join(article, " ") != "date:datetime description:textarea noindex:boolean offline_at:datetime author:text tags:tags comments:select" || entry.Schemas["article"].Meta[0].Default != "now" {
			t.Errorf("site %s: the effective meta of an article: %v", entry.Name, article)
		}
		if len(entry.Schemas["event"].Meta) != 0 || len(entry.Schemas["event-list"].Meta) != 0 {
			t.Errorf("site %s: events have no meta fields", entry.Name)
		}
		if len(entry.Schemas["page"].Meta) != 4 {
			t.Errorf("site %s: a page has the shared fields: %v", entry.Name, entry.Schemas["page"].Meta)
		}
	}
}

// Every shipped theme pages through an article overview: the newest first, a pager that leads to the older articles,
// and the last page for a number beyond it.
func TestEveryThemePagesThroughAnArticleOverview(t *testing.T) {
	env, sites := shippedSites(t, "demo", "kulturkreis")
	onDemo := host("demo.localtest.me")
	for name, perPage := range map[string]string{"demo/news/index.yaml": "1", "kulturkreis/ueber-uns/aktuelles/index.yaml": "4"} {
		file := filepath.Join(sites, name)
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(strings.Replace(string(raw), "per_page: 10", "per_page: "+perPage, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	publish(t, env.handler("editorial"), "x")
	live := env.handler("live")
	eventually(t, "live", func() bool { return do(live, "GET", "/news", onDemo).Code == 200 })

	// The built-in theme (demo): one article on each of two pages.
	first, second := do(live, "GET", "/news", onDemo).Body.String(), do(live, "GET", "/news?page=2", onDemo).Body.String()
	if strings.Count(first, `<article`) != 1 || !strings.Contains(first, `<a rel="next" href="/news?page=2">← Older</a>`) ||
		!strings.Contains(first, "Page 1 of 2") || strings.Contains(first, `rel="prev"`) {
		t.Errorf("built-in theme, page 1: %s", between(first, "<main", "</main>"))
	}
	if strings.Count(second, `<article`) != 1 || !strings.Contains(second, `<a rel="prev" href="/news">Newer →</a>`) || strings.Contains(second, `rel="next"`) {
		t.Errorf("built-in theme, page 2: %s", between(second, "<main", "</main>"))
	}
	if w := do(live, "GET", "/news?page=7", onDemo); w.Code != 302 || w.Header().Get("Location") != "/news?page=2" {
		t.Errorf("a number beyond the last page leads there: %d %s", w.Code, w.Header().Get("Location"))
	}

	// Stage (Kulturkreis): six articles, four on the first page.
	kultur := host("kulturkreis.localtest.me")
	page1 := do(live, "GET", "/ueber-uns/aktuelles", kultur).Body.String()
	page2 := do(live, "GET", "/ueber-uns/aktuelles?page=2", kultur).Body.String()
	if !strings.Contains(page1, `<a class="pager-link" rel="next" href="/ueber-uns/aktuelles?page=2">← Ältere</a>`) ||
		!strings.Contains(page2, `<a class="pager-link" rel="prev" href="/ueber-uns/aktuelles">Neuere →</a>`) {
		t.Errorf("Stage pages through the news: %s", between(page1, `<nav class="pager"`, "</nav>"))
	}
	cards := func(page string) int {
		return strings.Count(between(page, `class="card-grid"`, "</section>"), `<article`)
	}
	if cards(page1) != 4 || cards(page2) != 2 {
		t.Errorf("four on the first page, two on the second: %d and %d", cards(page1), cards(page2))
	}
}
