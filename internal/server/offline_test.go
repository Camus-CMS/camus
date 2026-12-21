package server_test

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A site with a page that is off the net (meta.offline_at lies in the past), one that goes in two days and one that
// stays, an English version of the first, a list, a search and a navigation that names all three.
func offlineSite(t *testing.T) (env *env, soon time.Time) {
	t.Helper()
	env = newEnv(t)
	soon = time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	env.write("site-store/demo.yaml",
		"hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\nlanguages: [de, en]\n")
	env.write("sites/demo/news/index.yaml", "type: article-list\ntitle: Meldungen\nfields: {source: /news}\n")
	env.write("sites/demo/news/alt.yaml", "type: article\ntitle: Winterfest\n"+
		"meta: {offline_at: \"2020-01-31T12:00\"}\nfields: {teaser: Das Winterfest ist vorbei.}\n")
	env.write("sites/demo/news/bald.yaml", "type: article\ntitle: Sommerfest\n"+
		"meta: {offline_at: \""+soon.Format(time.RFC3339)+"\"}\nfields: {teaser: Das Sommerfest steht bevor.}\n")
	env.write("sites/demo/en/index.yaml", "type: page\ntitle: Welcome\nmeta: {translation_of: ref:/}\n")
	env.write("sites/demo/en/news/index.yaml",
		"type: article-list\ntitle: News\nmeta: {translation_of: ref:/news}\nfields: {source: /news}\n")
	env.write("sites/demo/en/news/alt.yaml",
		"type: article\ntitle: Winter party\nmeta: {translation_of: ref:/news/alt}\nfields: {teaser: It is over.}\n")
	env.write("sites/demo/suche.yaml", "type: search\ntitle: Suche\n")
	env.write("sites/demo/_navigation.yaml", "type: navigation\ntitle: Navigation\nfields:\n  items:\n"+
		"    - {label: Zum Winterfest, url: ref:/news/alt}\n"+
		"    - {label: Zum Sommerfest, url: ref:/news/bald}\n"+
		"    - {label: Zu Artikel A, url: ref:/news/a}\n")
	return env, soon
}

// maxAgeOf is how long a response may be cached, in seconds; -1 where it does not say.
func maxAgeOf(w interface{ Header() http.Header }) int {
	found := regexp.MustCompile(`max-age=(\d+)`).FindStringSubmatch(w.Header().Get("Cache-Control"))
	if found == nil {
		return -1
	}
	seconds, _ := strconv.Atoi(found[1])
	return seconds
}

// From the time its metadata name (offline_at) a page leaves the live site by itself, without a publish: its address
// answers 410 Gone, a browser gets the not-found page of the site with it, and no list, link, sitemap or search names
// it; so does its translation. A page whose time lies ahead is there, and nothing caches it, or a page that names it,
// beyond that time. Editors still see both.
func TestAPageLeavesTheSiteAtItsTime(t *testing.T) {
	env, _ := offlineSite(t)
	editorial := env.handler("editorial")
	release := publish(t, editorial, "with an end")
	live := env.handler("live")
	site := host("demo.example")
	eventually(t, "live serves the release", func() bool {
		return do(live, "GET", "/", site).Header().Get("X-Camus-Release") == release
	})
	twoDays := 48 * 3600

	for _, address := range []string{"/news/alt", "/news/alt.json", "/en/news/alt"} {
		if w := do(live, "GET", address, site); w.Code != http.StatusGone ||
			strings.Contains(w.Body.String(), "Winterfest") || strings.Contains(w.Body.String(), "Winter party") {
			t.Errorf("%s is off the net: want 410, got %d %s", address, w.Code, w.Body)
		}
	}
	if w := do(live, "GET", "/news/alt", site, browser); w.Code != http.StatusGone ||
		!strings.Contains(w.Body.String(), "<html") || strings.Contains(w.Body.String(), "Winterfest ist vorbei") {
		t.Errorf("a browser gets the not-found page of the site, as 410: %d %s", w.Code, w.Body)
	}
	if w := do(live, "GET", "/nothing", site, browser); w.Code != http.StatusNotFound {
		t.Errorf("an address the site never had stays a 404: %d", w.Code)
	}

	// the page that goes in two days
	page := do(live, "GET", "/news/bald", site)
	if age := maxAgeOf(page); page.Code != http.StatusOK || age <= 0 || age > twoDays {
		t.Errorf("a page whose time lies ahead is there, cacheable until then: %d %q", page.Code,
			page.Header().Get("Cache-Control"))
	}

	// the list, and the navigation of every page
	list := do(live, "GET", "/news", site)
	body := list.Body.String()
	if list.Code != http.StatusOK || strings.Contains(body, "Das Winterfest ist vorbei") ||
		!strings.Contains(body, "Das Sommerfest steht bevor") || !strings.Contains(body, "Teaser A") {
		t.Errorf("the list leaves out the page that is off the net, alone: %d %s", list.Code, body)
	}
	if age := maxAgeOf(list); age <= 0 || age > twoDays {
		t.Errorf("the list is cacheable until the next page goes: %q", list.Header().Get("Cache-Control"))
	}
	if strings.Contains(body, `href="/news/alt"`) || !strings.Contains(body, "Zum Winterfest") ||
		!strings.Contains(body, `<a href="/news/bald"`) || !strings.Contains(body, `<a href="/news/a"`) {
		t.Errorf("the navigation keeps the text of a link to a page that is off the net, not the link: %s", body)
	}
	if english := do(live, "GET", "/en/news", site).Body.String(); strings.Contains(english, "It is over") {
		t.Errorf("a translation goes with its original: %s", english)
	}

	// the sitemap and the search
	sitemap := do(live, "GET", "/sitemap.xml", site)
	body = sitemap.Body.String()
	if strings.Contains(body, "/news/alt") || !strings.Contains(body, "<loc>https://demo.example/news/bald</loc>") {
		t.Errorf("the sitemap leaves it out, in every language: %s", body)
	}
	if age := maxAgeOf(sitemap); age <= 0 || age > twoDays {
		t.Errorf("the sitemap is cacheable until the next page goes: %q", sitemap.Header().Get("Cache-Control"))
	}
	if found := do(live, "GET", "/suche?q=winterfest", site).Body.String(); strings.Contains(found, "/news/alt") {
		t.Errorf("the search does not find it: %s", found)
	}
	if found := do(live, "GET", "/suche?q=sommerfest", site).Body.String(); !strings.Contains(found, "/news/bald") {
		t.Errorf("the search finds the page whose time lies ahead: %s", found)
	}

	// the editors
	for _, address := range []string{"/_camus/preview/demo/news/alt", "/_camus/preview/demo/en/news/alt"} {
		if w := do(editorial, "GET", address, asEditor); w.Code != http.StatusOK {
			t.Errorf("editors still see %s: %d", address, w.Code)
		}
	}
	if preview := do(editorial, "GET", "/_camus/preview/demo/news", asEditor).Body.String(); !strings.Contains(
		preview, "Das Winterfest ist vorbei") {
		t.Errorf("and their lists name it: %s", preview)
	}
}

// The audit server shows a release as visitors got it at a time: a page that went off the net in between is there
// before its time and gone after it, in the lists as well, which come from the HTML the release keeps.
func TestTheAuditServerShowsAPageUntilItsTime(t *testing.T) {
	env, soon := offlineSite(t)
	editorial := env.handler("editorial")
	publish(t, editorial, "with an end")
	audit := env.handler("audit")
	site := host("demo.example")
	at := func(moment time.Time) string { return "?at=" + url.QueryEscape(moment.Format(time.RFC3339)) }
	before, after := soon.Add(-time.Hour), soon.Add(time.Hour)

	if w := do(audit, "GET", "/news/bald"+at(before), site, asEditor); w.Code != http.StatusOK {
		t.Errorf("before its time: %d %s", w.Code, w.Body)
	}
	if w := do(audit, "GET", "/news/bald"+at(after), site, asEditor); w.Code != http.StatusGone {
		t.Errorf("after its time: want 410, got %d", w.Code)
	}
	if list := do(audit, "GET", "/news"+at(before), site, asEditor).Body.String(); !strings.Contains(
		list, "Das Sommerfest steht bevor") {
		t.Errorf("the list before its time names it: %s", list)
	}
	list := do(audit, "GET", "/news"+at(after), site, asEditor)
	if body := list.Body.String(); list.Code != http.StatusOK || strings.Contains(body, "Das Sommerfest steht bevor") ||
		strings.Contains(body, `href="/news/bald`) || !strings.Contains(body, "Teaser A") {
		t.Errorf("the list after its time leaves it out, and the navigation the link: %d %s", list.Code, body)
	}
}

// The time of a folder (offline_at in its metadata) takes the pages in it off the net, its index page and those of the
// folders below too, as the time of a page does: their addresses answer 410 Gone, the lists and the sitemap leave them
// out, and before the time nothing caches them, or a list that names them, beyond it. The audit server shows them up
// to that time. Editors still see them.
func TestAFolderLeavesTheSiteAtItsTime(t *testing.T) {
	env := newEnv(t)
	soon := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/news/index.yaml", "type: article-list\ntitle: Reports\nfields: {source: /news}\n")
	env.write("sites/demo/campaign/_meta/_folder.yaml", "offline_at: \"2020-01-31T12:00\"\n")
	env.write("sites/demo/campaign/index.yaml", "type: page\ntitle: Campaign\n")
	env.write("sites/demo/campaign/part/page.yaml", "type: page\ntitle: Part of the campaign\n")
	env.write("sites/demo/news/_meta/_folder.yaml", "offline_at: \""+soon.Format(time.RFC3339)+"\"\n")
	editorial := env.handler("editorial")
	release := publish(t, editorial, "Folder with an end")
	live := env.handler("live")
	site := host("demo.example")
	eventually(t, "live serves the release", func() bool {
		return do(live, "GET", "/", site).Header().Get("X-Camus-Release") == release
	})

	for _, address := range []string{"/campaign", "/campaign/part/page", "/campaign/part/page.json"} {
		if w := do(live, "GET", address, site); w.Code != http.StatusGone {
			t.Errorf("%s lies in a folder that is off the net: want 410, got %d", address, w.Code)
		}
	}
	twoDays := 48 * 3600
	for _, address := range []string{"/news", "/news/a"} {
		w := do(live, "GET", address, site)
		if age := maxAgeOf(w); w.Code != http.StatusOK || age <= 0 || age > twoDays {
			t.Errorf("%s goes with its folder in two days, cacheable until then: %d %q", address, w.Code,
				w.Header().Get("Cache-Control"))
		}
	}
	if list := do(live, "GET", "/news", site).Body.String(); !strings.Contains(list, "Teaser A") {
		t.Errorf("the list names its articles until then: %s", list)
	}
	if sitemap := do(live, "GET", "/sitemap.xml", site).Body.String(); strings.Contains(sitemap, "/campaign") ||
		!strings.Contains(sitemap, "/news/a") {
		t.Errorf("the sitemap leaves out the folder that is off the net: %s", sitemap)
	}

	audit := env.handler("audit")
	at := func(moment time.Time) string { return "?at=" + url.QueryEscape(moment.Format(time.RFC3339)) }
	if w := do(audit, "GET", "/news/a"+at(soon.Add(-time.Hour)), site, asEditor); w.Code != http.StatusOK {
		t.Errorf("the audit server before the time of the folder: %d", w.Code)
	}
	if w := do(audit, "GET", "/news/a"+at(soon.Add(time.Hour)), site, asEditor); w.Code != http.StatusGone {
		t.Errorf("the audit server after the time of the folder: want 410, got %d", w.Code)
	}

	if w := do(editorial, "GET", "/_camus/preview/demo/campaign/part/page", asEditor); w.Code != http.StatusOK {
		t.Errorf("editors still see a page of the folder: %d", w.Code)
	}
	// the content view: each page with its time and the folder that sets it, the folders with theirs
	var pages []struct {
		URL         string `json:"url"`
		OfflineAt   string `json:"offline_at"`
		OfflineFrom string `json:"offline_from"`
		Offline     bool   `json:"offline"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/pages", asEditor), &pages)
	marked := map[string]string{}
	for _, page := range pages {
		marked[page.URL] = fmt.Sprintf("%s %s %v", page.OfflineAt, page.OfflineFrom, page.Offline)
	}
	if got := marked["/campaign/part/page"]; got != "2020-01-31T11:00:00Z /campaign true" &&
		got != "2020-01-31T12:00:00Z /campaign true" {
		t.Errorf("a page of a folder that is off the net: %q", got)
	}
	if got, want := marked["/news/a"], soon.Format(time.RFC3339)+" /news false"; got != want {
		t.Errorf("a page of a folder that goes in two days: %q, want %q", got, want)
	}
	if got := marked["/"]; got != "  false" {
		t.Errorf("a page without a time: %q", got)
	}
	var folder struct {
		OfflineAt   string `json:"offline_at"`
		OfflineFrom string `json:"offline_from"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/access?path=/campaign/part&folder=true", asEditor),
		&folder)
	if folder.OfflineFrom != "/campaign" || folder.OfflineAt == "" {
		t.Errorf("a folder below one with a time: %+v", folder)
	}
	var settings struct {
		Offline map[string]string `json:"offline"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/access", asEditor), &settings)
	if len(settings.Offline) != 2 || settings.Offline["/sites/demo/news"] != soon.Format(time.RFC3339) {
		t.Errorf("the times of the folders: %v", settings.Offline)
	}
}

// The time of a folder takes its files as well, and those of the folders below: a file of a folder that is off the net
// answers 410 Gone, to a browser with the not-found page, image variants and all; one of a folder that goes in two days
// is there, and no cache keeps it beyond that time, not even at the address with its version. A file outside stays as
// it is. The audit server shows a file as visitors got it at the time it is asked for; editors still see it.
func TestTheFilesOfAFolderLeaveWithIt(t *testing.T) {
	env := newEnv(t)
	soon := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/campaign/_meta/_folder.yaml", "offline_at: \"2020-01-31T12:00\"\n")
	env.write("sites/demo/campaign/poster.pdf", "%PDF-1.4\n% the poster\n")
	env.write("sites/demo/campaign/part/plan.pdf", "%PDF-1.4\n% the plan\n")
	env.write("sites/demo/news/_meta/_folder.yaml", "offline_at: \""+soon.Format(time.RFC3339)+"\"\n")
	env.write("sites/demo/news/program.pdf", "%PDF-1.4\n% the program\n")
	env.write("sites/demo/flyer.pdf", "%PDF-1.4\n% the flyer\n")
	editorial := env.handler("editorial")
	release := publish(t, editorial, "Folder with files and an end")
	live := env.handler("live")
	site := host("demo.example")
	eventually(t, "live serves the release", func() bool {
		return do(live, "GET", "/", site).Header().Get("X-Camus-Release") == release
	})

	browser := func(r *http.Request) { r.Header.Set("Accept", "text/html") }
	for _, address := range []string{"/campaign/poster.pdf", "/campaign/part/plan.pdf"} {
		if w := do(live, "GET", address, site); w.Code != http.StatusGone || strings.Contains(w.Body.String(), "%PDF") {
			t.Errorf("%s lies in a folder that is off the net: want 410, got %d", address, w.Code)
		}
	}
	if w := do(live, "GET", "/campaign/poster.pdf", site, browser); w.Code != http.StatusGone ||
		!strings.Contains(w.Header().Get("Content-Type"), "text/html") {
		t.Errorf("a browser gets the not-found page with 410: %d %s", w.Code, w.Header().Get("Content-Type"))
	}

	twoDays := 48 * 3600
	w := do(live, "GET", "/news/program.pdf", site)
	if age := maxAgeOf(w); w.Code != http.StatusOK || age <= 0 || age > twoDays {
		t.Errorf("a file goes with its folder in two days, cacheable until then: %d %q", w.Code,
			w.Header().Get("Cache-Control"))
	}
	version := strings.Trim(w.Header().Get("ETag"), `"`)
	if w := do(live, "GET", "/news/program.pdf?v="+version, site); strings.Contains(w.Header().Get("Cache-Control"),
		"immutable") || maxAgeOf(w) > twoDays {
		t.Errorf("the address with the version is cacheable until then as well: %q", w.Header().Get("Cache-Control"))
	}
	if w := do(live, "GET", "/flyer.pdf", site); w.Code != http.StatusOK || maxAgeOf(w) <= 0 {
		t.Errorf("a file outside: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}

	audit := env.handler("audit")
	at := func(moment time.Time) string { return "?at=" + url.QueryEscape(moment.Format(time.RFC3339)) }
	if w := do(audit, "GET", "/news/program.pdf"+at(soon.Add(-time.Hour)), site, asEditor); w.Code != http.StatusOK {
		t.Errorf("the audit server before the time of the folder: %d", w.Code)
	}
	if w := do(audit, "GET", "/news/program.pdf"+at(soon.Add(time.Hour)), site, asEditor); w.Code != http.StatusGone {
		t.Errorf("the audit server after the time of the folder: want 410, got %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/preview/demo/campaign/poster.pdf", asEditor); w.Code != http.StatusOK {
		t.Errorf("editors still see a file of the folder: %d", w.Code)
	}
}

// The time of the site (meta.offline_at of its settings, set by a publisher) takes every page and file of the site off
// the net, as the time of a folder does for the folder: before it nothing caches them beyond it, the audit server shows
// them up to it, and from it their addresses answer 410 Gone, a browser with the not-found page of the site, and the
// sitemap names none. The content view names the site as what sets the time.
func TestTheWholeSiteLeavesTheNetAtItsTime(t *testing.T) {
	env := newEnv(t)
	soon := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/flyer.pdf", "%PDF-1.4\n% the flyer\n")
	editorial := env.handler("editorial")
	const endpoint = "/_camus/api/sites/demo/offline"
	setTime := func(body string, who opt) *httptest.ResponseRecorder {
		return do(editorial, "PUT", endpoint, body, who)
	}
	if w := setTime(`{"offline_at":"2020-01-31T12:00"}`, asEmil); w.Code != http.StatusForbidden {
		t.Errorf("an editor who does not publish sets no time for the site: %d %s", w.Code, w.Body)
	}
	if w := setTime(`{"offline_at":"tomorrow"}`, asEditor); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("a time that cannot be read: %d %s", w.Code, w.Body)
	}
	if w := setTime(`{"offline_at":"`+soon.Format(time.RFC3339)+`"}`, asEditor); w.Code != http.StatusOK {
		t.Fatalf("setting the time of the site: %d %s", w.Code, w.Body)
	}
	var written struct {
		OfflineAt string `json:"offline_at"`
	}
	decodeJSON(t, do(editorial, "GET", endpoint, asEmil), &written)
	if written.OfflineAt != soon.Format(time.RFC3339) {
		t.Errorf("the time as written: %q", written.OfflineAt)
	}
	release := publish(t, editorial, "Site with an end")
	live := env.handler("live")
	site := host("demo.example")
	eventually(t, "live serves the release", func() bool {
		return do(live, "GET", "/", site).Header().Get("X-Camus-Release") == release
	})
	twoDays := 48 * 3600
	for _, address := range []string{"/", "/news/a", "/flyer.pdf"} {
		w := do(live, "GET", address, site)
		if age := maxAgeOf(w); w.Code != http.StatusOK || age <= 0 || age > twoDays {
			t.Errorf("%s goes with the site in two days, cacheable until then: %d %q", address, w.Code,
				w.Header().Get("Cache-Control"))
		}
	}
	audit := env.handler("audit")
	at := func(moment time.Time) string { return "?at=" + url.QueryEscape(moment.Format(time.RFC3339)) }
	for _, address := range []string{"/", "/news/a", "/flyer.pdf"} {
		if w := do(audit, "GET", address+at(soon.Add(-time.Hour)), site, asEditor); w.Code != http.StatusOK {
			t.Errorf("the audit server shows %s before the time of the site: %d", address, w.Code)
		}
		if w := do(audit, "GET", address+at(soon.Add(time.Hour)), site, asEditor); w.Code != http.StatusGone {
			t.Errorf("the audit server after the time of the site: %s want 410, got %d", address, w.Code)
		}
	}
	var pages []struct {
		URL         string `json:"url"`
		OfflineAt   string `json:"offline_at"`
		OfflineFrom string `json:"offline_from"`
		Record      bool   `json:"record"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/pages", asEditor), &pages)
	if len(pages) < 2 {
		t.Fatalf("the pages of the site: %+v", pages)
	}
	for _, page := range pages {
		if page.Record { // no address of its own: it shows only in the pages that name it, which go
			continue
		}
		if page.OfflineFrom != "/" || page.OfflineAt != soon.Format(time.RFC3339) {
			t.Errorf("every page goes with the site: %+v", page)
		}
	}
	var root struct {
		OfflineAt   string `json:"offline_at"`
		OfflineFrom string `json:"offline_from"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites/demo/access?path=/news&folder=true", asEditor), &root)
	if root.OfflineFrom != "/" || root.OfflineAt != soon.Format(time.RFC3339) {
		t.Errorf("a folder has the time of the site: %+v", root)
	}

	// the time has come
	if w := setTime(`{"offline_at":"2020-01-31T12:00"}`, asEditor); w.Code != http.StatusOK {
		t.Fatalf("moving the time of the site: %d %s", w.Code, w.Body)
	}
	publish(t, editorial, "Site off the net")
	browser := func(r *http.Request) { r.Header.Set("Accept", "text/html") }
	eventually(t, "the site is off the net", func() bool {
		return do(live, "GET", "/news/a", site).Code == http.StatusGone
	})
	for _, address := range []string{"/", "/news/a", "/news/a.json", "/flyer.pdf"} {
		if w := do(live, "GET", address, site); w.Code != http.StatusGone || strings.Contains(w.Body.String(), "Teaser A") {
			t.Errorf("%s is off the net with the site: want 410, got %d", address, w.Code)
		}
	}
	if w := do(live, "GET", "/", site, browser); w.Code != http.StatusGone || !strings.Contains(w.Body.String(), "<html") {
		t.Errorf("a browser gets the not-found page of the site, as 410: %d %s", w.Code, w.Body)
	}
	if sitemap := do(live, "GET", "/sitemap.xml", site).Body.String(); strings.Contains(sitemap, "/news/a") {
		t.Errorf("the sitemap names no page of the site: %s", sitemap)
	}
	if w := do(editorial, "GET", "/_camus/preview/demo/news/a", asEditor); w.Code != http.StatusOK {
		t.Errorf("editors still see the pages of the site: %d", w.Code)
	}

	if w := setTime(`{"offline_at":null}`, asEditor); w.Code != http.StatusOK {
		t.Fatalf("taking the time away: %d %s", w.Code, w.Body)
	}
	decodeJSON(t, do(editorial, "GET", endpoint, asEditor), &written)
	if written.OfflineAt != "" {
		t.Errorf("no time any more: %q", written.OfflineAt)
	}
	if settings := env.read("sites/demo/_site.yaml"); strings.Contains(settings, "offline_at") {
		t.Errorf("the site settings keep no time: %s", settings)
	}
}

// A page that stays loses the files of a folder that goes off the net, as it loses a page that goes: an image of the
// folder shows nothing, a link to a file of it keeps only its text. Before the time the page names them, and nothing
// caches it beyond that time; the audit server shows it as visitors got it then, and editors still see everything.
func TestAPageThatStaysLosesTheFilesOfAFolderThatWent(t *testing.T) {
	env := newEnv(t)
	soon := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	png, _ := base64.StdEncoding.DecodeString(
		"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==")
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/campaign/_meta/_folder.yaml", "offline_at: \"2020-01-31T12:00\"\n")
	env.write("sites/demo/campaign/picture.png", string(png))
	env.write("sites/demo/campaign/_meta/picture.png.yaml", "alt: The picture of the campaign\n")
	env.write("sites/demo/campaign/poster.pdf", "%PDF-1.4\n% the poster\n")
	env.write("sites/demo/festival/_meta/_folder.yaml", "offline_at: \""+soon.Format(time.RFC3339)+"\"\n")
	env.write("sites/demo/festival/photo.png", string(png))
	env.write("sites/demo/festival/_meta/photo.png.yaml", "alt: The photo of the festival\n")
	env.write("sites/demo/news/stays.yaml", "type: article\ntitle: Stays\nfields:\n"+
		"  image: ref:/campaign/picture.png\n  teaser: Stays online.\n"+
		"  body: 'The [poster of the campaign](ref:/campaign/poster.pdf) and\n"+
		"    the [photo of the festival](ref:/festival/photo.png).'\n")
	env.write("sites/demo/news/festival.yaml", "type: article\ntitle: Festival\nfields:\n"+
		"  image: ref:/festival/photo.png\n  teaser: Until the festival.\n")
	editorial := env.handler("editorial")
	if w := do(editorial, "GET", "/_camus/preview/demo/news/stays", asEditor); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "campaign/picture.png") || !strings.Contains(w.Body.String(), "campaign/poster.pdf") {
		t.Fatalf("editors still see the files of the folder: %d %s", w.Code, w.Body)
	}
	release := publish(t, editorial, "Files of a folder off the net")
	live := env.handler("live")
	site := host("demo.example")
	eventually(t, "live serves the release", func() bool {
		return do(live, "GET", "/", site).Header().Get("X-Camus-Release") == release
	})

	w := do(live, "GET", "/news/stays", site)
	body := w.Body.String()
	if w.Code != http.StatusOK || strings.Contains(body, "campaign/picture.png") || strings.Contains(body, "The picture of the campaign") {
		t.Errorf("an image of a folder that went shows nothing: %d %s", w.Code, body)
	}
	if strings.Contains(body, "campaign/poster.pdf") || !strings.Contains(body, "poster of the campaign") {
		t.Errorf("a link to a file of a folder that went keeps only its text: %s", body)
	}
	if !strings.Contains(body, "festival/photo.png") {
		t.Errorf("a file of a folder that goes in two days is linked until then: %s", body)
	}
	if age := maxAgeOf(w); age <= 0 || age > 48*3600 {
		t.Errorf("the page that names it is cacheable until then: %q", w.Header().Get("Cache-Control"))
	}
	if w := do(live, "GET", "/news/festival", site); !strings.Contains(w.Body.String(), "festival/photo.png") {
		t.Errorf("an image of a folder that goes in two days shows until then: %s", w.Body)
	}

	audit := env.handler("audit")
	later := "?at=" + url.QueryEscape(soon.Add(time.Hour).Format(time.RFC3339))
	if w := do(audit, "GET", "/news/stays"+later, site, asEditor); w.Code != http.StatusOK ||
		strings.Contains(w.Body.String(), "festival/photo.png") ||
		!strings.Contains(w.Body.String(), "photo of the festival") {
		t.Errorf("after the time the link keeps only its text: %d %s", w.Code, w.Body)
	}
	if w := do(audit, "GET", "/news/festival"+later, site, asEditor); w.Code != http.StatusOK ||
		strings.Contains(w.Body.String(), "festival/photo.png") {
		t.Errorf("after the time the image of the folder is gone from a page elsewhere: %d", w.Code)
	}
}
