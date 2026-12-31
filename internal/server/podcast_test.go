package server_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The demo site of a podcast runs on the extension Podcast and its theme Studio: the home page is the show, with its
// cover, its hosts, its feed and the newest episode with its player; its feed is one podcast apps and directories take,
// each episode with its audio of the site, its length and type, its duration, number, kind and chapters; an episode
// leads back to its show and plays its chapters; a voice lists the show it hosts and the episodes it is a guest of; the
// audio answers a request for a part of it, as players seek.
func TestPodcastShowFeedEpisodesAndVoices(t *testing.T) {
	env, _ := shippedSites(t, "hoerweite")
	publish(t, env.handler("editorial"), "Hörweite")
	live := env.handler("live")
	site := host("hoerweite.localtest.me")
	get := func(path string) string {
		t.Helper()
		w := do(live, "GET", path, site)
		if w.Code != 200 {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	contains := func(what, page string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(page, want) {
				t.Errorf("%s lacks %q", what, want)
			}
		}
	}
	eventually(t, "live serves the site", func() bool {
		return strings.Contains(do(live, "GET", "/", site).Body.String(), "Der Podcast aus Lindenhain")
	})

	home := get("/")
	contains("the home page", home,
		"/assets/css/studio.css", `<link rel="alternate" type="application/rss+xml" title="Hörweite" href="http://hoerweite.localtest.me:8081/index.rss">`,
		`<h1 class="show-title">Hörweite</h1>`, `href="/stimmen/lena-hofmann"`, `href="/stimmen/jonas-berg"`,
		`<a class="listen-link is-feed" href="/index.rss" type="application/rss+xml" data-copy="http://hoerweite.localtest.me:8081/index.rss">`,
		`<h2 class="section-title" id="latest-title">Die neueste Folge</h2>`,
		`<h3 class="latest-title"><a href="/folgen/fahrradsommer">Der Fahrradsommer</a></h3>`,
		`data-play="/media/folgen/wochenmarkt.m4a?v=`, `<span class="kicker-number">Trailer</span>`, "data-dock hidden")
	if newest, oldest := strings.Index(home, `href="/folgen/vor-hundert-jahren"`), strings.Index(home, `href="/folgen/trailer"`); newest < 0 || newest > oldest {
		t.Errorf("the episodes are not the newest first: %d, %d", newest, oldest)
	}

	feed := do(live, "GET", "/index.rss", site)
	if feed.Code != 200 || !strings.HasPrefix(feed.Header().Get("Content-Type"), "application/rss+xml") {
		t.Fatalf("the feed: %d %s", feed.Code, feed.Header().Get("Content-Type"))
	}
	rss := feed.Body.String()
	contains("the feed", rss,
		`xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"`, `xmlns:psc="http://podlove.org/simple-chapters"`,
		`<itunes:author>Studio Lindenhain</itunes:author>`, `<itunes:email>podcast@hoerweite.example</itunes:email>`,
		"<itunes:category text=\"Society &amp; Culture\">\n    <itunes:category text=\"Documentary\"/>",
		`<itunes:explicit>false</itunes:explicit>`, `<itunes:type>episodic</itunes:type>`,
		`<itunes:image href="http://hoerweite.localtest.me:8081/media/cover.jpg`,
		`<enclosure url="http://hoerweite.localtest.me:8081/media/folgen/wochenmarkt.m4a`, `type="audio/x-m4a"`,
		`<itunes:episode>1</itunes:episode>`, `<itunes:episodeType>trailer</itunes:episodeType>`,
		`<psc:chapter start="00:00:16" title="Der Markt am frühen Morgen"/>`)
	if n := strings.Count(rss, "<item>"); n != 7 {
		t.Errorf("the feed has %d episodes, want the trailer and six", n)
	}
	if strings.Contains(rss, `length="0"`) {
		t.Error("an audio file of the site has its length in the feed")
	}

	episode := get("/folgen/wochenmarkt")
	contains("the episode", episode,
		`<p class="stage-kicker"><a href="/">Hörweite</a></p>`, `<span class="kicker-number">Folge 1</span>`,
		`<h1 class="ep-title">Der Wochenmarkt</h1>`, `<audio controls preload="metadata" src="/media/folgen/wochenmarkt.m4a?v=`,
		`data-start="44"><span class="chapter-time">0:44</span><span class="chapter-title">Was sich verändert hat</span>`,
		`href="/stimmen/marianne-kessler"`, `<summary>Transkript</summary>`, "<strong>Marianne Kessler:</strong>",
		`<h2 class="section-title" id="more-title">Weitere Folgen</h2>`)

	voice := get("/stimmen/marianne-kessler")
	contains("the guest", voice, `<h1 class="voice-name">Marianne Kessler</h1>`, "Folgen mit Marianne Kessler", `href="/folgen/wochenmarkt"`)
	contains("the host", get("/stimmen/lena-hofmann"), `<p class="voice-hosts">Moderation: <a href="/">Hörweite</a></p>`)
	contains("the voices", get("/stimmen"), `href="/stimmen/ayse-demir"`, `href="/stimmen/thomas-krueger"`)
	contains("the page about the podcast", get("/ueber"), `<div class="latest-card">`, `href="/folgen/trailer"`, `class="stage subscribe-box"`)

	part := do(live, "GET", "/media/folgen/wochenmarkt.m4a", site, func(r *http.Request) { r.Header.Set("Range", "bytes=0-99") })
	if part.Code != http.StatusPartialContent || part.Body.Len() != 100 {
		t.Errorf("a part of the audio: %d, %d bytes", part.Code, part.Body.Len())
	}
	for _, path := range []string{"/suche?q=Wasserwerk", "/impressum", "/datenschutz", "/media/cover.jpg", "/assets/js/studio.js"} {
		if w := do(live, "GET", path, site); w.Code != 200 {
			t.Errorf("GET %s: %d", path, w.Code)
		}
	}
}

// Studio puts a dot between the facts above the title of an event: the note that it is cancelled is one of them, with its
// text.
func TestStudioMarksACancelledEvent(t *testing.T) {
	env := newEnv(t)
	copyTree(t, "../../extensions/podcast/themes/studio", filepath.Join(env.content, "themes", "studio"))
	env.write("sites/demo/_site.yaml", "type: site\ntitle: Site\nfields:\n  theme: studio\n")
	env.write("sites/demo/recording.yaml", eventYAML("Live Recording", time.Now().AddDate(0, 0, 3), time.Time{})+
		"  status: cancelled\n  date_note: The host is ill.\n")
	w := do(env.handler("editorial"), "GET", "/recording", asEditor,
		func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_edit", Value: "0"}) })
	want := `<span class="kicker-note"><span class="date-note cancelled">Cancelled</span>: ` +
		`<span class="date-note-text">The host is ill.</span></span>`
	if !strings.Contains(w.Body.String(), want) {
		t.Errorf("the page lacks %q: %d %s", want, w.Code, w.Body)
	}
}
