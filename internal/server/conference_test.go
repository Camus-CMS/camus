package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The demo site of a conference runs on the extension Conference and its theme Podium: the home page opens with the
// dates, the venue and the button to register; the program is a grid of the rooms and the times for every day, with
// the tracks in their colors, what runs alone across all rooms and the exhibition of both days above the grid; a
// session shows its format, track, speakers and calendar; a speaker and a track list their sessions. The site is in
// English with a German translation, whose program has its own rooms and the times, formats and speakers of the
// originals.
func TestConferenceProgramSessionsSpeakersAndTracks(t *testing.T) {
	env, _ := shippedSites(t, "fachtag")
	publish(t, env.handler("editorial"), "Digital Municipalities Forum")
	live := env.handler("live")
	site := host("fachtag.localtest.me")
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
		return strings.Contains(do(live, "GET", "/", site).Body.String(), "Digital Municipalities Forum 2027")
	})

	home := get("/")
	contains("the home page", home,
		"/assets/css/podium.css", `<p class="hero-when"><span>17 and 18 March 2027</span><span>Stadthalle Lindenhain</span></p>`,
		`<a class="button button-light" href="/registration">Register</a>`, `<a class="button bar-cta" href="/registration">Register</a>`,
		`<a href="/program/wednesday/opening">The municipality as a platform</a>`, `<a class="track-card track-teal" href="/tracks/accessibility">`,
		`<a class="speaker-card" href="/speakers/aylin-demir">`, `<a href="/de" hreflang="de" lang="de">DE</a>`)
	if n := strings.Count(home, `class="speaker-card"`); n != 8 {
		t.Errorf("the home page shows %d speakers, not 8", n)
	}

	contains("the program", get("/program"),
		`<li class="track-teal"><a href="/tracks/accessibility">Accessibility and Language</a></li>`,
		`<a href="#2027-03-17" data-day-tab="2027-03-17">`, `<a href="#2027-03-18" data-day-tab="2027-03-18">`,
		`<section class="day" id="2027-03-17" data-day="2027-03-17"`,
		// the rooms in the order of the field rooms
		`<p class="grid-place" style="grid-column:2">Main Hall</p>`, `<p class="grid-place" style="grid-column:5">Birch Room</p>`,
		`<p class="grid-time" style="grid-row:2"><time datetime="2027-03-17T08:30:00&#43;01:00">8:30 am</time></p>`,
		// the opening keynote runs alone and takes all four rooms; the workshop takes two rows of talks in its room
		`class="slot track-blue fmt-keynote is-wide`, `style="grid-row:3/4;grid-column:2/6"`,
		`class="slot track-teal fmt-workshop`, `style="grid-row:5/7;grid-column:5/6"`,
		`<p class="slot-title">Coffee break</p>`, `<span class="chip chip-format">Workshop</span>`, `<span class="chip">For beginners</span>`,
		`<span class="chip">All day</span> <a href="/program/exhibition">Exhibition: digital projects from the region</a>`,
		`<p class="slot-speakers">Prof. Dr. Henrik Vogt, Tobias Reinhardt, Dr. Miriam Kessler, Rainer Thal</p>`)

	contains("the session", get("/program/wednesday/ai-panel"),
		`<p class="back"><a href="/program">← Program</a></p>`, `<span class="chip chip-format">Panel discussion</span>`,
		`<a class="chip chip-track track-violet" href="/tracks/data-and-law">Data and Law</a>`,
		`<dd><time datetime="2027-03-17T13:15:00&#43;01:00"`, "Stadthalle Lindenhain, Am Stadtpark 1",
		`/program/wednesday/ai-panel.ics">Add to calendar</a>`,
		`<p class="speaker-teaser-name"><a href="/speakers/henrik-vogt">Prof. Dr. Henrik Vogt</a></p>`, `"@type":"Event"`)
	if w := do(live, "GET", "/program/wednesday/ai-panel.ics", site); w.Code != 200 || !strings.Contains(w.Body.String(), "SUMMARY:How much AI can administration take?") {
		t.Errorf("the calendar of a session: %d %s", w.Code, w.Body)
	}

	// a speaker and a track list their sessions, and only those
	speaker := get("/speakers/selin-aydin")
	if !strings.Contains(speaker, `href="/program/wednesday/accessible-websites"`) || !strings.Contains(speaker, `href="/program/thursday/understandable"`) ||
		strings.Contains(speaker, `href="/program/wednesday/online-services"`) || !strings.Contains(speaker, `<h2 class="section-title">Sessions</h2>`) {
		t.Errorf("the speaker's sessions: %s", textOf(do(live, "GET", "/speakers/selin-aydin", site)))
	}
	track := get("/tracks/data-and-law")
	if !strings.Contains(track, `href="/program/wednesday/ai-panel"`) || strings.Contains(track, `href="/program/wednesday/online-services"`) {
		t.Errorf("the track's sessions: %s", textOf(do(live, "GET", "/tracks/data-and-law", site)))
	}

	// the German translation: its own texts and rooms, the times, formats, tracks and speakers of the originals
	contains("the German home page", get("/de"),
		`<p class="hero-when"><span>17. und 18. März 2027</span><span>Stadthalle Lindenhain</span></p>`,
		`<a class="button bar-cta" href="/de/anmeldung">Anmelden</a>`, `<a href="/de/programm/mittwoch/eroeffnung">Die Kommune als Plattform</a>`,
		`<a class="track-card track-teal" href="/de/tracks/barrierefreiheit">`, `<a class="speaker-card" href="/de/referenten/aylin-demir">`)
	contains("the German program", get("/de/programm"),
		`<p class="grid-place" style="grid-column:2">Großer Saal</p>`, `<p class="grid-place" style="grid-column:5">Raum Birke</p>`,
		`<p class="grid-time" style="grid-row:2"><time datetime="2027-03-17T08:30:00&#43;01:00">08:30</time></p>`, `class="slot track-blue fmt-keynote is-wide`, `style="grid-row:3/4;grid-column:2/6"`, `<p class="slot-title">Kaffeepause</p>`,
		`<span class="chip">Ganztägig</span> <a href="/de/programm/ausstellung">Ausstellung: Digitale Projekte aus der Region</a>`)
	contains("the German session", get("/de/programm/mittwoch/podium-ki"),
		`<p class="back"><a href="/de/programm">← Programm</a></p>`, `<span class="chip chip-format">Podiumsdiskussion</span>`,
		`<a class="chip chip-track track-violet" href="/de/tracks/daten-recht">Daten und Recht</a>`,
		`<dd><time datetime="2027-03-17T13:15:00&#43;01:00"`, `/de/programm/mittwoch/podium-ki.ics">Zum Kalender hinzufügen</a>`,
		`<p class="speaker-teaser-name"><a href="/de/referenten/henrik-vogt">Prof. Dr. Henrik Vogt</a></p>`)
	contains("the German speaker", get("/de/referenten/selin-aydin"),
		`href="/de/programm/donnerstag/verstaendlich"`, `<h2 class="section-title">Programmpunkte</h2>`, `src="/media/speakers/selin-aydin.svg`)

	// every page has its German version, every link its target, every picture its description
	if hints, _ := hintsOf(t, env.handler("editorial"), "?site=fachtag"); len(hints) != 0 {
		t.Errorf("the site has hints:\n%s", keys(hints))
	}

	for _, path := range []string{
		"/speakers", "/tracks", "/venue", "/registration", "/search?q=accessibility", "/de/suche?q=Barrierefreiheit",
		"/media/favicon.svg", "/media/speakers/selin-aydin.svg",
	} {
		if w := do(live, "GET", path, site); w.Code != 200 {
			t.Errorf("GET %s: %d", path, w.Code)
		}
	}
}

// The extension brings plain views of its types and elements, so a site can use it with any theme: here the demo site
// with the built-in one, whose own view of the event gives way to the extension's.
func TestConferenceExtensionWorksInAnyTheme(t *testing.T) {
	env, sites := shippedSites(t, "demo")
	session := func(title, start, end, room string) string {
		return "type: event\ntitle: " + title + "\nfields:\n  start: \"" + start + "\"\n  end: \"" + end + "\"\n  location: " + room +
			"\n  format: workshop\n  track: [ref:/conference/tracks/data]\n  speakers: [ref:/conference/people/ada]\n  level: beginner\n"
	}
	for name, yaml := range map[string]string{
		"demo/_site.yaml":                       "type: site\ntitle: demo\nfields:\n  extensions: [club, demo, conference]\n",
		"demo/conference/index.yaml":            "type: schedule\ntitle: Program\nfields:\n  source: /conference/sessions\n  tracks: /conference/tracks\n  rooms: \"Hall B\\nHall A\"\n",
		"demo/conference/tracks/data.yaml":      "type: track\ntitle: Data\nfields:\n  color: violet\n",
		"demo/conference/people/ada.yaml":       "type: speaker\ntitle: Ada Example\nfields:\n  role: Researcher\n  organization: Institute\n",
		"demo/conference/sessions/one.yaml":     session("One", "2030-05-02T10:00", "2030-05-02T11:00", "Hall A"),
		"demo/conference/sessions/two.yaml":     session("Two", "2030-05-02T10:00", "2030-05-02T12:00", "Hall B"),
		"demo/conference/sessions/closing.yaml": session("Closing", "2030-05-02T12:00", "2030-05-02T12:30", "Hall A"),
	} {
		path := filepath.Join(sites, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	publish(t, env.handler("editorial"), "Conference in the built-in theme")
	live := env.handler("live")
	demo := host("demo.localtest.me")
	eventually(t, "live", func() bool { return do(live, "GET", "/conference", demo).Code == 200 })

	// the grid: Hall B before Hall A as the field rooms says, Two over two rows, the closing alone across both
	program := do(live, "GET", "/conference", demo).Body.String()
	for _, want := range []string{
		`grid-column:2;font-weight:700;padding:.25rem .5rem">Hall B</div>`, `grid-column:3;font-weight:700;padding:.25rem .5rem">Hall A</div>`,
		`grid-row:2/4;grid-column:2/3`, `grid-row:2/3;grid-column:3/4`, `grid-row:4/5;grid-column:2/4`,
		`<a href="/conference/tracks/data" style="border-left:4px solid #6b46c1`,
	} {
		if !strings.Contains(program, want) {
			t.Errorf("the program in the built-in theme lacks %q", want)
		}
	}
	page := do(live, "GET", "/conference/sessions/two", demo).Body.String()
	for _, want := range []string{"Workshop", `href="/conference/tracks/data"`, `<a class="speaker-card" href="/conference/people/ada"`, "For beginners"} {
		if !strings.Contains(page, want) {
			t.Errorf("the session in the built-in theme lacks %q", want)
		}
	}
	if speaker := do(live, "GET", "/conference/people/ada", demo).Body.String(); !strings.Contains(speaker, `href="/conference/sessions/closing"`) {
		t.Errorf("the speaker in the built-in theme lists the sessions: %s", textOf(do(live, "GET", "/conference/people/ada", demo)))
	}
}
