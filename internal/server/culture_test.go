package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The demo site of the Kulturkreis runs on the extension Culture and its theme Stage: working groups are folders in the
// program, whose index page is the group and whose other pages are its events. The events here are written with dates
// relative to now, into groups of their own, so the test does not age with the demo content.
func TestKulturkreisProgramGroupsAndArchive(t *testing.T) {
	env, sites := shippedSites(t, "kulturkreis")
	day := func(days int) string { return time.Now().AddDate(0, 0, days).Format("2006-01-02") }
	at := func(days int) string { return day(days) + "T19:30" }
	for name, yaml := range map[string]string{
		"programm/testkreis/index.yaml": "type: group\ntitle: Testkreis\nfields:\n  color: teal\n  teaser: Ein Arbeitskreis nur für den Test.\n  email: mailto:test@example.org\n  body: Wir testen.\n",
		"programm/testkreis/bald.yaml": "type: event\ntitle: Bald\nfields:\n  start: \"" + at(2) + "\"\n  location: Festhalle\n  address: Alverskirchener Straße 14\n" +
			"  category: Konzert\n  doors: 19:00 Uhr\n  price: 12 €\n  ticket_url: https://tickets.example/bald\n  teaser: Gleich geht es los.\n  body: Text.\n",
		"programm/testkreis/ausverkauft.yaml": "type: event\ntitle: Ausverkauft\nfields:\n  start: \"" + at(3) + "\"\n  location: Festhalle\n  ticket_url: https://tickets.example/aus\n  sold_out: true\n",
		"programm/testkreis/vorbei.yaml":      "type: event\ntitle: Vorbei\nfields:\n  start: \"" + at(-40) + "\"\n  location: Rathaus\n  ticket_url: https://tickets.example/vorbei\n",
		"programm/testkunst/index.yaml":       "type: group\ntitle: Testkunst\nfields:\n  color: ochre\n",
		"programm/testkunst/laufend.yaml":     "type: event\ntitle: Laufend\nfields:\n  start: \"" + day(-1) + "\"\n  end: \"" + day(5) + "\"\n  location: Rathaus\n  category: Ausstellung\n",
		// A start page of the test's own: its highlight shows the next event of the test group, whatever the demo
		// content holds by now.
		"start.yaml": "type: landing\ntitle: Start\nfields:\n  elements:\n    - {type: event-highlight, title: Als Nächstes, source: /programm/testkreis}\n" +
			"    - {type: group-grid, title: Arbeitskreise, source: /programm}\n    - {type: callout, title: Tickets, body: Vorverkauf, link: \"ref:/tickets\", link_label: Mehr, tone: accent}\n",
	} {
		path := filepath.Join(sites, "kulturkreis", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	publish(t, env.handler("editorial"), "Kulturkreis")
	live := env.handler("live")
	site := host("kulturkreis.localtest.me")
	get := func(path string) string {
		t.Helper()
		w := do(live, "GET", path, site)
		if w.Code != 200 {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	eventually(t, "live serves the site", func() bool {
		return strings.Contains(do(live, "GET", "/programm/testkreis", site).Body.String(), "Testkreis")
	})

	// A start page: the highlight shows the next event of its folder with the facts and the ticket button; the tiles
	// count what is coming up.
	home := get("/start")
	for _, want := range []string{
		`class="el el-highlight bleed"`, `<div class="hl g-teal">`, `href="/programm/testkreis/bald">Bald</a>`, "Gleich geht es los.",
		`<dt>Eintritt</dt><dd>12 €</dd>`, `href="https://tickets.example/bald"`, "/assets/css/stage.css",
	} {
		if !strings.Contains(home, want) {
			t.Errorf("the home page lacks %q", want)
		}
	}
	// The site starts light (its setting), whatever the visitor's system prefers; the switch in the header lets them
	// choose.
	if !strings.Contains(home, `data-scheme="light"`) || !strings.Contains(home, `data-scheme-toggle`) || !strings.Contains(home, `localStorage.getItem("stage-scheme")`) {
		t.Errorf("the scheme of the page and the switch")
	}
	// The association's logo (a light version for the dark scheme) stands before its name, and the browser tab shows
	// its icon.
	for _, want := range []string{
		`<link rel="icon" href="/media/favicon.svg`, `<img class="brand-logo only-light" src="/media/logo.svg`, `<img class="brand-logo only-dark" src="/media/logo-hell.svg`,
		`<span class="brand-name">Kulturkreis Lindenhain</span>`,
	} {
		if !strings.Contains(home, want) {
			t.Errorf("the home page lacks %q", want)
		}
	}
	if tiles := textOf(do(live, "GET", "/start", site)); !strings.Contains(tiles, "Testkreis Ein Arbeitskreis nur für den Test. 2 kommende Termine") ||
		!strings.Contains(tiles, "Testkunst 1 kommender Termin") {
		t.Errorf("the tiles of the groups count their upcoming events: %s", tiles)
	}

	// Program: every group's events, by month, with the chip of the group; a running exhibition is still in it, a
	// sold-out event has no ticket button, and the groups are offered as chips.
	program := get("/programm")
	rows := strings.Split(program, `<article class="ev-row`)
	row := func(title string) string {
		for _, r := range rows {
			if strings.Contains(r, ">"+title+"</a></h3>") {
				return r
			}
		}
		t.Fatalf("the program lacks %s", title)
		return ""
	}
	if r := row("Bald"); !strings.Contains(r, ` g-teal"`) || !strings.Contains(r, `<a class="chip g-teal" href="/programm/testkreis">Testkreis</a>`) || !strings.Contains(r, `href="https://tickets.example/bald"`) {
		t.Errorf("the line of an event: %s", r)
	}
	if r := row("Ausverkauft"); !strings.Contains(r, `<span class="badge sold-out">Ausverkauft</span>`) || strings.Contains(r, "tickets.example") {
		t.Errorf("a sold-out event shows no ticket button: %s", r)
	}
	if r := row("Laufend"); !strings.Contains(r, "läuft gerade") || !strings.Contains(r, "bis ") {
		t.Errorf("a running exhibition says so and until when: %s", r)
	}
	if strings.Contains(program, ">Vorbei</a>") || !strings.Contains(program, `class="period-head"`) || !strings.Contains(program, `<nav class="group-filter"`) {
		t.Errorf("the program: no past events, headings by month, the groups as chips")
	}

	// Archive: the past events by year, newest first, here with the one of the test.
	archive := get("/archiv")
	if !strings.Contains(archive, ">Vorbei</a></h3>") || strings.Contains(archive, ">Bald</a>") || !strings.Contains(archive, `<h2 class="period-head">`+time.Now().AddDate(0, 0, -40).Format("2006")) {
		t.Errorf("the archive: %.3000s", textOf(do(live, "GET", "/archiv", site)))
	}

	// The page of a group lists its own events only: the next ones and a look back.
	group := textOf(do(live, "GET", "/programm/testkreis", site))
	for _, want := range []string{"Arbeitskreis Testkreis", "Nächste Termine", "Bald", "Ausverkauft", "Rückblick", "Vorbei", "E-Mail schreiben"} {
		if !strings.Contains(group, want) {
			t.Errorf("the group page lacks %q: %s", want, group)
		}
	}
	if strings.Contains(group, "Laufend") {
		t.Errorf("the event of another group is not on this one's page")
	}

	// The page of an event: the trail to its group, the facts, the ticket button, a route and the calendar; more from
	// the group, but not the event itself.
	page := get("/programm/testkreis/bald")
	for _, want := range []string{
		`<nav class="crumbs"`, `<a href="/programm">Programm</a>`, `<a href="/programm/testkreis">Testkreis</a>`,
		"<dt>Einlass</dt>", "19:00 Uhr", "<dt>Eintritt</dt>", `class="button block" href="https://tickets.example/bald"`,
		`href="https://www.openstreetmap.org/search?query=Festhalle%2c%20Alverskirchener%20Stra%c3%9fe%2014"`, `href="/programm/testkreis/bald.ics"`,
		"Mehr vom Arbeitskreis Testkreis", `href="/programm/testkreis/ausverkauft">Ausverkauft</a>`, `"@type":"Event"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the event page lacks %q", want)
		}
	}
	more := page[strings.Index(page, "Mehr vom Arbeitskreis"):]
	if strings.Contains(more, `href="/programm/testkreis/bald">`) {
		t.Errorf("the event is not among the others of its group")
	}
	// Once over, an event offers no tickets any more, even with a link.
	past := get("/programm/testkreis/vorbei")
	if !strings.Contains(past, "Diese Veranstaltung hat bereits stattgefunden.") || strings.Contains(past, "tickets.example/vorbei") {
		t.Errorf("a past event: %s", textOf(do(live, "GET", "/programm/testkreis/vorbei", site)))
	}
	// The demo pages of the site render, with their navigation and footer.
	for _, path := range []string{
		"/", "/arbeitskreise", "/ueber-uns", "/ueber-uns/aktuelles", "/ueber-uns/aktuelles/zukunftswerkstatt", "/ueber-uns/vorstand", "/ueber-uns/mitglied-werden",
		"/ueber-uns/mitmachen", "/ueber-uns/mitmachen/praktikum", "/tickets", "/kontakt", "/impressum", "/datenschutz", "/suche?q=Jazz", "/programm/musik", "/programm.ics", "/archiv.ics",
		"/archiv?page=3", "/programm/musik/2026/jazz-im-gewoelbe", "/programm/kinder-jugendliche/2024/der-gestiefelte-kater",
	} {
		if w := do(live, "GET", path, site); w.Code != 200 {
			t.Errorf("GET %s: %d", path, w.Code)
		}
	}
	// A link in the text says where it leads, here the ticket shop; the photo of the event names who took it, from the
	// file's metadata.
	page = get("/programm/musik/2026/jazz-im-gewoelbe")
	for _, want := range []string{
		`<a href="https://tickets.example/kulturkreis-lindenhain/jazz-im-gewoelbe">online im Ticketshop</a>`,
		`<figcaption class="credit">Foto: Steven Pisano / Flickr</figcaption>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page of the jazz concert lacks %q", want)
		}
	}
	// The open positions of the association (extension Club) and its board as a team.
	if s := textOf(do(live, "GET", "/ueber-uns/mitmachen", site)); !strings.Contains(s, "Praktikum Kulturmanagement") || !strings.Contains(s, "Technik-Team für Licht und Ton") {
		t.Errorf("the job offers: %s", s)
	}
	if s := textOf(do(live, "GET", "/ueber-uns/vorstand", site)); !strings.Contains(s, "Dr. Hanna Wilke") || !strings.Contains(s, "Schatzmeisterin") {
		t.Errorf("the board: %s", s)
	}
	if footer := get("/kontakt"); !strings.Contains(footer, `<p class="foot-head">Verein</p>`) || !strings.Contains(footer, `<a href="/impressum">Impressum</a>`) {
		t.Errorf("the footer comes from _footer.yaml")
	}
}

// The extension brings plain views of its types and elements, so a site can use it with any theme: here the demo site
// with the built-in one.
func TestCultureExtensionWorksInAnyTheme(t *testing.T) {
	env, sites := shippedSites(t, "demo")
	soon := time.Now().AddDate(0, 0, 2).Format("2006-01-02") + "T20:00"
	for name, yaml := range map[string]string{
		"demo/_site.yaml":               "type: site\ntitle: demo\nfields:\n  extensions: [club, demo, culture]\n",
		"demo/circles/music/index.yaml": "type: group\ntitle: Music\nfields:\n  teaser: Concerts.\n  contact: Anna\n",
		"demo/circles/music/jazz.yaml":  "type: event\ntitle: Jazz in the basement\nfields:\n  start: \"" + soon + "\"\n  location: Basement\n  price: 5 €\n  ticket_url: https://tickets.example/jazz\n",
		"demo/circles/index.yaml":       "type: landing\ntitle: Circles\nfields:\n  elements:\n    - {type: event-highlight, source: /circles}\n    - {type: group-grid, title: All circles, source: /circles}\n    - {type: callout, title: Join in, body: Gladly, link: \"mailto:a@example.org\", link_label: Write}\n",
	} {
		path := filepath.Join(sites, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	publish(t, env.handler("editorial"), "Culture in the built-in theme")
	live := env.handler("live")
	demo := host("demo.localtest.me")
	eventually(t, "live", func() bool { return do(live, "GET", "/circles/music", demo).Code == 200 })
	if s := textOf(do(live, "GET", "/circles/music", demo)); !strings.Contains(s, "Working group Music Concerts.") || !strings.Contains(s, "Contact: Anna") || !strings.Contains(s, "Jazz in the basement") {
		t.Errorf("the group in the built-in theme: %s", s)
	}
	landing := do(live, "GET", "/circles", demo).Body.String()
	for _, want := range []string{
		`class="el el-event-highlight"`, ">Jazz in the basement</a>", `href="https://tickets.example/jazz"`, `class="el el-group-grid"`, ">Music</a>",
		`class="el el-callout"`, `href="mailto:a@example.org"`,
	} {
		if !strings.Contains(landing, want) {
			t.Errorf("the landing page in the built-in theme lacks %q", want)
		}
	}
}

// The lists of events in the theme Stage show the image of each event: the program beside its date, here a poster set
// whole into the wide frame, and on a phone the date as a line above the title, since the image takes the room of the
// tile; the archive a small one in color, so that an event is known again by its poster. A list ticked "Without images"
// (the field without_images of the extension Culture: the event overview, its element and the page of a working group)
// shows its lines as they were before, and only its own.
func TestStageListsTheImagesOfEvents(t *testing.T) {
	css, err := os.ReadFile("../../extensions/culture/themes/stage/assets/css/stage.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range strings.Split(string(css), "}") {
		if strings.Contains(rule, ".ev-line") && strings.Contains(rule, "grayscale") {
			t.Errorf("the images of the archive are gray:%s}", rule)
		}
	}
	rowImage := []string{` has-media"`, `<div class="ev-row-media">`, "/media/poster.jpg?", "ar=3x2", "fit=contain",
		`<p class="ev-dateline"><time datetime="`, `<span class="ev-category-fact">Jazz</span>`}
	lineImage := []string{` has-media"`, `<div class="ev-line-media">`, "/media/stage.jpg?", "ar=4x3"}
	for _, ticked := range []string{"", "program", "archive", "group", "element"} {
		env := newEnv(t)
		copyTree(t, "../../extensions/culture/themes/stage", filepath.Join(env.content, "themes", "stage"))
		env.write("sites/demo/_site.yaml", "type: site\ntitle: Site\nfields:\n  theme: stage\n")
		env.write("sites/demo/media/poster.jpg", string(gradientJPEG(300, 400)))
		env.write("sites/demo/media/stage.jpg", string(gradientJPEG(600, 300)))
		// without returns the field that leaves the images out, where the list is the one ticked.
		without := func(list string) string {
			if list == ticked {
				return "  without_images: true\n"
			}
			return ""
		}
		concert := eventYAML("Concert", time.Now().AddDate(0, 0, 2), time.Time{})
		env.write("sites/demo/events/music/concert.yaml", concert+"  category: Jazz\n  image: ref:/media/poster.jpg\n")
		reading := eventYAML("Reading", time.Now().AddDate(0, 0, -20), time.Time{})
		env.write("sites/demo/events/music/reading.yaml", reading+"  image: ref:/media/stage.jpg\n")
		env.write("sites/demo/events/music/index.yaml", "type: group\ntitle: Music\nfields:\n  color: teal\n"+
			without("group"))
		env.write("sites/demo/events/index.yaml", "type: event-list\ntitle: Events\nfields:\n  phase: upcoming\n"+
			without("program"))
		env.write("sites/demo/archive.yaml", "type: event-list\ntitle: Archive\nfields:\n  phase: past\n  source: /events\n"+
			without("archive"))
		element := ""
		if ticked == "element" {
			element = ", without_images: true"
		}
		env.write("sites/demo/home.yaml", "type: page\ntitle: Home\nfields:\n  elements:\n"+
			"    - {type: event-list, source: /events, phase: upcoming, layout: list"+element+"}\n"+
			"    - {type: event-list, source: /events, phase: past, layout: list"+element+"}\n")
		plain := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_edit", Value: "0"}) }
		// article returns the first article of the class in the page at the address.
		article := func(address, class string) string {
			page := do(env.handler("editorial"), "GET", address, asEditor, plain).Body.String()
			start := strings.Index(page, `<article class="`+class)
			if start < 0 {
				t.Fatalf("%s has no %s:\n%s", address, class, page)
			}
			found := page[start:]
			return found[:strings.Index(found, "</article>")]
		}
		for _, list := range []struct{ name, address, class string }{
			{"program", "/events", "ev-row"}, {"archive", "/archive", "ev-line"}, {"group", "/events/music", "ev-row"},
			{"group", "/events/music", "ev-line"}, {"element", "/home", "ev-row"}, {"element", "/home", "ev-line"},
		} {
			line, shown := article(list.address, list.class), list.name != ticked
			wants := rowImage
			if list.class == "ev-line" {
				wants = lineImage
			}
			for _, want := range wants {
				if strings.Contains(line, want) != shown {
					t.Errorf("with %q ticked, a line of %s %s has %q: %v\n%s", ticked, list.name, list.address, want, shown, line)
				}
			}
		}
	}
}

// The lines of the program and of the archive in Stage change to their narrow layout by the width of their list, not of
// the screen: in a column beside a sidebar (the home page of a site, on a phone held across) the wide layout left the
// text a sliver. A rule for them in a query of the screen's width would bring that back.
func TestStageLinesFollowTheWidthOfTheirList(t *testing.T) {
	css, err := os.ReadFile("../../extensions/culture/themes/stage/assets/css/stage.css")
	if err != nil {
		t.Fatal(err)
	}
	style := string(css)
	for _, list := range []string{".rows", ".lines"} {
		if !strings.Contains(style, list+" {\n  display: grid;\n  container-type: inline-size;") {
			t.Errorf("the list of lines (%s) is a container", list)
		}
	}
	// block returns the rules inside the braces that open at or after start.
	block := func(start int) string {
		open := strings.Index(style[start:], "{") + start
		depth := 0
		for i := open; i < len(style); i++ {
			switch style[i] {
			case '{':
				depth++
			case '}':
				if depth--; depth == 0 {
					return style[open : i+1]
				}
			}
		}
		return style[open:]
	}
	narrow := 0
	for at := 0; ; {
		next := strings.Index(style[at:], "@")
		if next < 0 {
			break
		}
		at += next
		rules := block(at)
		switch {
		case strings.HasPrefix(style[at:], "@media (max-width") &&
			(strings.Contains(rules, ".ev-row") || strings.Contains(rules, ".ev-line")):
			t.Errorf("a rule for the lines asks the width of the screen: %.80s", style[at:])
		case strings.HasPrefix(style[at:], "@container (max-width") && strings.Contains(rules, ".ev-row"):
			narrow++
		}
		at++
	}
	if narrow != 2 {
		t.Errorf("the narrow lines, with and without an image, are in %d container queries, not 2", narrow)
	}
}

// A list of events below a highlight of the same folder (a start page) leaves out the event the highlight shows, with
// the box without_next of the extension: it stood in both. Where that one is all that is coming up, the list says that
// more will follow, with the subscription by e-mail of the folder, rather than the text for an empty program, which
// the highlight above would contradict. An archive keeps its first event.
func TestStageListLeavesOutTheNextEvent(t *testing.T) {
	env := newEnv(t)
	// the subscriptions by e-mail
	env.configure("visitors: {dir: " + t.TempDir() + "}\nmail: {from: noreply@demo.example}\n")
	copyTree(t, "../../extensions/culture/themes/stage", filepath.Join(env.content, "themes", "stage"))
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.test\n")
	env.write("sites/demo/_site.yaml", "type: site\ntitle: Site\nfields:\n  theme: stage\n")
	env.write("sites/demo/events/index.yaml", "type: event-list\ntitle: Events\nfields:\n  subscribe: true\n")
	env.write("sites/demo/events/first.yaml", eventYAML("First Concert", time.Now().AddDate(0, 0, 2), time.Time{}))
	env.write("sites/demo/events/second.yaml", eventYAML("Second Reading", time.Now().AddDate(0, 0, 5), time.Time{}))
	env.write("sites/demo/events/gone.yaml", eventYAML("Gone Show", time.Now().AddDate(0, 0, -5), time.Time{}))
	env.write("sites/demo/home.yaml", "type: page\ntitle: Home\nfields:\n  elements:\n"+
		"    - {type: event-list, source: /events, layout: list, without_next: true, empty_text: Nothing planned.}\n"+
		"    - {type: event-list, source: /events, phase: past, layout: list, without_next: true}\n")
	plain := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_edit", Value: "0"}) }
	// lists returns the lists of events of the home page.
	lists := func() []string {
		page := do(env.handler("editorial"), "GET", "/home", asEditor, plain).Body.String()
		parts := strings.Split(page, `<section class="el el-event-list"`)[1:]
		if len(parts) != 2 {
			t.Fatalf("the home page has %d lists of events:\n%s", len(parts), page)
		}
		return parts
	}
	upcoming, past := lists()[0], lists()[1]
	if strings.Contains(upcoming, "First Concert") || !strings.Contains(upcoming, "Second Reading") {
		t.Errorf("the upcoming list is not the one after the next:\n%s", upcoming)
	}
	if !strings.Contains(past, "Gone Show") {
		t.Errorf("the archive left out its first:\n%s", past)
	}

	remove := func(rel string) {
		if err := os.Remove(filepath.Join(env.content, rel)); err != nil {
			t.Fatal(err)
		}
	}
	remove("sites/demo/events/second.yaml")
	upcoming = lists()[0]
	if strings.Contains(upcoming, "First Concert") || strings.Contains(upcoming, "Nothing planned.") ||
		!strings.Contains(upcoming, `<p class="empty">More dates will follow. <a href="`) ||
		!strings.Contains(upcoming, ">Subscribe by e-mail</a>") {
		t.Errorf("the next event alone:\n%s", upcoming)
	}
	remove("sites/demo/events/first.yaml")
	if upcoming = lists()[0]; !strings.Contains(upcoming, `<p class="empty">Nothing planned.</p>`) {
		t.Errorf("nothing coming up:\n%s", upcoming)
	}
}

// The not-found page of a site in Stage shows the search below its text, the form marked for the words of the address
// (render.Env.SearchForm), and leaves it out of the header, where it showed small; every other page keeps it there,
// unmarked.
func TestStageSearchesOnTheNotFoundPage(t *testing.T) {
	env := newEnv(t)
	copyTree(t, "../../extensions/culture/themes/stage", filepath.Join(env.content, "themes", "stage"))
	env.write("sites/demo/_site.yaml", "type: site\ntitle: Site\nfields:\n  theme: stage\n")
	env.write("sites/demo/search.yaml", "type: search\ntitle: Search\n")
	env.write("sites/demo/about.yaml", "type: page\ntitle: About\n")
	plain := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_edit", Value: "0"}) }
	// halves returns the page at the address up to its main part and from there on.
	halves := func(address string, code int) (string, string) {
		w := do(env.handler("editorial"), "GET", address, asEditor, plain, browser)
		page := w.Body.String()
		at := strings.Index(page, `<main id="main">`)
		if w.Code != code || at < 0 {
			t.Fatalf("GET %s: %d\n%s", address, w.Code, page)
		}
		return page[:at], page[at:]
	}
	head, main := halves("/program/jazz-nigth", http.StatusNotFound)
	if strings.Contains(head, `<form class="search"`) {
		t.Errorf("the header of the not-found page has the search:\n%s", head)
	}
	if !strings.Contains(main, `<div class="wrap search-page not-found-search"><form class="search" role="search"`) ||
		!strings.Contains(main, ` data-search-address>`) {
		t.Errorf("the not-found page has no search for the words of the address:\n%s", main)
	}
	head, main = halves("/about", http.StatusOK)
	if !strings.Contains(head, `<form class="search" role="search"`) || strings.Contains(head, "data-search-address") ||
		strings.Contains(main, `<form class="search"`) {
		t.Errorf("a page has the search in its header only, unmarked:\n%s", head+main)
	}
}

// Stage on small screens: an entry of the menu keeps to one line, its arrow beside it (stage.js folds the menu into its
// button where the entries do not fit, see stage-script.test.js), and the name with the texts in the footer takes the
// whole width of a phone, where beside the columns of links it was a sliver of a word a line.
func TestStageFitsMenuAndFooterToSmallScreens(t *testing.T) {
	css, err := os.ReadFile("../../extensions/culture/themes/stage/assets/css/stage.css")
	if err != nil {
		t.Fatal(err)
	}
	style := string(css)
	if !strings.Contains(style, ".js .nav-item > a,\n.js .nav-label {\n  white-space: nowrap;\n}") {
		t.Error("the entries of the menu may wrap")
	}
	at := strings.Index(style, "@media (max-width: 48rem) {\n  .foot-grid {")
	if at < 0 || !strings.Contains(style[at:at+300], ".foot-brand {\n    grid-column: 1 / -1;") {
		t.Error("on a phone the name in the footer shares its row with the columns of links")
	}
	for _, rule := range []string{".is-compact .nav {\n  display: none;", ".is-compact.is-open .nav {\n  display: flex;",
		".is-measuring .nav-sub {\n  display: none;", ".site-header:not(.is-compact) .nav .search {"} {
		if !strings.Contains(style, rule) {
			t.Errorf("the folded menu lacks %q", rule)
		}
	}
}

// Stage marks an event that does not take place as planned beside its date, in the program, on its page and in the
// highlight of a start page: a cancelled or postponed one without its ticket button, a moved one with it.
func TestStageMarksAnEventThatDoesNotTakePlace(t *testing.T) {
	env := newEnv(t)
	copyTree(t, "../../extensions/culture/themes/stage", filepath.Join(env.content, "themes", "stage"))
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.test\n")
	env.write("sites/demo/_site.yaml", "type: site\ntitle: Site\nfields:\n  theme: stage\n")
	env.write("sites/demo/events/index.yaml", "type: event-list\ntitle: Events\n")
	soon := func(days int) time.Time { return time.Now().AddDate(0, 0, days) }
	env.write("sites/demo/events/concert.yaml", eventYAML("Cancelled Concert", soon(2), time.Time{})+
		"  status: cancelled\n  date_note: The singer is ill.\n  ticket_url: https://tickets.example/concert\n")
	env.write("sites/demo/events/reading.yaml", eventYAML("Postponed Reading", soon(3), time.Time{})+
		"  status: postponed\n  ticket_url: https://tickets.example/reading\n")
	env.write("sites/demo/events/talk.yaml", eventYAML("Moved Talk", soon(9), time.Time{})+
		"  moved_from: \""+soon(4).Format(time.RFC3339)+"\"\n  ticket_url: https://tickets.example/talk\n")
	env.write("sites/demo/home.yaml", "type: page\ntitle: Home\nfields:\n  elements:\n"+
		"    - {type: event-highlight, source: /events}\n    - {type: event-list, source: /events, layout: cards}\n")
	plain := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_edit", Value: "0"}) }
	get := func(path string) string {
		t.Helper()
		w := do(env.handler("editorial"), "GET", path, asEditor, plain)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}

	program := get("/events")
	for _, want := range []string{
		`<span class="date-note cancelled">Cancelled</span>: <span class="date-note-text">The singer is ill.</span>`,
		`<span class="date-note postponed">Postponed, new date to follow</span>`,
		`<span class="date-note moved">Moved from <time`, `href="https://tickets.example/talk"`,
	} {
		if !strings.Contains(program, want) {
			t.Errorf("the program lacks %q", want)
		}
	}
	// A row and a card put a dot after each of their facts: the note is one of them, with its text.
	for _, page := range []string{program, get("/home")} {
		facts := strings.Count(page, `<span class="ev-note"><span class="date-note `)
		if facts != 3 {
			t.Errorf("%d notes stand as one fact of their event, not 3:\n%s", facts, page)
		}
	}
	style, err := os.ReadFile("../../extensions/culture/themes/stage/assets/css/stage.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(style), ".ev-row.has-media .ev-meta > time {\n    display: none;") {
		t.Error("a narrow row hides its own time, which stands above the title there, not the one it moved from")
	}
	for _, page := range []string{program, get("/events/concert"), get("/events/reading"), get("/home")} {
		if strings.Contains(page, "https://tickets.example/concert") ||
			strings.Contains(page, "https://tickets.example/reading") {
			t.Errorf("tickets for an event that does not take place:\n%s", page)
		}
	}
	if page := get("/events/concert"); !strings.Contains(page, `<span class="date-note cancelled">Cancelled</span>`) {
		t.Errorf("the page of the cancelled concert:\n%s", page)
	}
	if home := get("/home"); !strings.Contains(home, `<span class="date-note cancelled">Cancelled</span>`) ||
		!strings.Contains(home, "Cancelled Concert") {
		t.Errorf("the highlight of the next event:\n%s", home)
	}
	if page := get("/events/talk"); !strings.Contains(page, `href="https://tickets.example/talk"`) {
		t.Errorf("a moved event keeps its tickets:\n%s", page)
	}
}
