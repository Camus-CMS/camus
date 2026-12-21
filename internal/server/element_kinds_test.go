package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The content elements for the parts most pages are made of: a quote, an image beside a text, cards, a stage, tabs and
// an accordion, a map, a sound file, a person and figures. Each shows what its fields promise, with the links of the
// site resolved, headings that skip no level, the scripts it needs once per page, and nothing loaded from another
// service before a click; the texts of their lists are found by the search.
func TestTheElementsOfAPage(t *testing.T) {
	env, sites := shippedSites(t, "demo")
	const page = `type: page
title: About the club
fields:
  elements:
    - {type: quote, text: "The best evening of the year.", author: Mia Brandt, source: Lindenhain Gazette,
       image: "ref:/media/photos/lake.jpg"}
    - {type: media-text, image: "ref:/media/photos/hall.jpg", alt: The great hall, body: "Our home since 1970.",
       side: right, share: third}
    - type: cards
      title: What we do
      cards:
        - {id: concerts, title: Concerts, text: "Six a season, in the great hall.",
           image: "ref:/media/photos/market.jpg", link: "ref:/news"}
        - {id: readings, title: Readings, text: "Quietlywondrous evenings with books."}
    - {type: hero, image: "ref:/media/photos/house.jpg", title: Welcome to the club, text: Culture in the village.,
       label: See the program, link: "ref:/events", height: tall}
    - type: tabs
      look: tabs
      body: |
        Choose a day.

        ## Monday

        Rehearsal of the choir.

        ## Tuesday

        Open stage.
    - {type: tabs, look: accordion, body: "## Members\n\nThey pay less.\n\n## Guests\n\nThey are welcome."}
    - {type: map, title: The town hall, latitude: 52.5163, longitude: "13.3777", zoom: 17,
       address: "Main Street 1\n12345 Lindenhain"}
    - {type: map, title: The barn, latitude: 52.1, longitude: 13.1}
    - {type: audio, audio: "https://media.example.org/greeting.mp3", title: A greeting,
       transcript: "Welcome, says the chair."}
    - {type: person, name: Anna Berger, role: Chair, email: anna@example.org, phone: "+49 (0)30 123 45",
       link: "ref:/team"}
    - type: stats
      title: In figures
      figures:
        - {id: members, value: "120", label: Members}
        - {id: events, value: "40", label: Glorioustwinkling events a year}
`
	if err := os.WriteFile(filepath.Join(sites, "demo", "about-the-club.yaml"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	publish(t, env.handler("editorial"), "About the club")
	live := env.handler("live")
	demo := host("demo.localtest.me")
	eventually(t, "demo", func() bool { return do(live, "GET", "/about-the-club", demo).Code == 200 })
	shown := do(live, "GET", "/about-the-club", demo).Body.String()

	quote := between(shown, `class="el el-quote"`, "</figure>")
	if !strings.Contains(quote, "<blockquote") || !strings.Contains(quote, "The best evening of the year.") ||
		!strings.Contains(quote, "Mia Brandt") || !strings.Contains(quote, "Lindenhain Gazette") ||
		!strings.Contains(quote, `alt=""`) {
		t.Errorf("the quote with who said it and a portrait that decorates: %s", quote)
	}
	if mediaText := between(shown, `class="el el-media-text"`, "</div>\n</div>"); !strings.Contains(mediaText,
		"flex-direction:row-reverse") || !strings.Contains(mediaText, `alt="The great hall"`) ||
		!strings.Contains(mediaText, "Our home since 1970.") {
		t.Errorf("the image on the right with its description, the text beside it: %s", mediaText)
	}
	cards := between(shown, `class="el el-cards"`, "</section>")
	if !strings.Contains(cards, `<h2>What we do</h2>`) ||
		!strings.Contains(cards, `<h3 class="card-title"><a href="/news">Concerts</a></h3>`) ||
		!strings.Contains(cards, `<h3 class="card-title"><span>Readings</span></h3>`) {
		t.Errorf("the cards below the heading of the element, the one with a link leads there: %s", cards)
	}
	hero := between(shown, `class="el el-hero"`, "</section>")
	if !strings.Contains(hero, "max(30rem,75vh)") || !strings.Contains(hero, `<h2>Welcome to the club</h2>`) ||
		!strings.Contains(hero, `<a class="hero-button" href="/events">See the program</a>`) ||
		!strings.Contains(hero, `loading="eager"`) {
		t.Errorf("the stage, tall, with its heading, its button and its image loaded at once: %s", hero)
	}
	tabs := between(shown, `class="el el-tabs"`, "</section>")
	if !strings.Contains(tabs, "Choose a day.") || !strings.Contains(tabs, `data-tabs`) ||
		!strings.Contains(tabs, `<h2 class="tab-name">Monday</h2>`) ||
		!strings.Contains(tabs, "Open stage.") {
		t.Errorf("the parts below their headings, the text before them above: %s", tabs)
	}
	if strings.Count(shown, "window.camusTabs = true") != 1 {
		t.Errorf("the script of the tabs comes once")
	}
	if accordion := between(shown, `class="el el-tabs"`, "</section>\n<section class=\"el el-tabs\""); accordion == "" ||
		!strings.Contains(shown, `<summary>Members</summary>`) || !strings.Contains(shown, "They are welcome.") {
		t.Errorf("the accordion, every part a details: %s", accordion)
	}

	townHall := between(shown, `class="el el-map"`, "</figure>")
	if !strings.Contains(townHall, `data-embed="https://www.openstreetmap.org/export/embed.html?bbox=`) ||
		!strings.Contains(townHall, "marker=52.516300%2C13.377700") || !strings.Contains(townHall,
		`href="https://www.openstreetmap.org/?mlat=52.516300&amp;mlon=13.377700#map=17/52.516300/13.377700"`) ||
		!strings.Contains(townHall, "Main Street 1\n12345 Lindenhain") || strings.Contains(townHall, "<iframe") {
		t.Errorf("the map waits for a click, with a link to the place and its address: %s", townHall)
	}
	if strings.Count(shown, "window.camusEmbed = true") != 1 {
		t.Errorf("the script that loads the maps comes once")
	}
	audio := between(shown, `class="el el-audio"`, "</details>")
	if !strings.Contains(audio, `<audio controls preload="metadata"`) || !strings.Contains(audio,
		`src="https://media.example.org/greeting.mp3" aria-label="A greeting"`) ||
		!strings.Contains(audio, "Welcome, says the chair.") {
		t.Errorf("the player with its title and its transcript: %s", audio)
	}
	person := between(shown, `class="el el-person"`, "</ul>")
	if !strings.Contains(person, `<a href="mailto:anna@example.org">anna@example.org</a>`) ||
		!strings.Contains(person, `<a href="tel:&#43;493012345">&#43;49 (0)30 123 45</a>`) ||
		!strings.Contains(person, `<a href="/team">More about Anna Berger</a>`) {
		t.Errorf("the person with links that write, dial and lead to more: %s", person)
	}
	stats := between(shown, `class="el el-stats"`, "</section>")
	if !strings.Contains(stats, ">Members</dt>") || !strings.Contains(stats, ">120</dd>") {
		t.Errorf("the figures as a description list: %s", stats)
	}

	for _, word := range []string{"quietlywondrous", "glorioustwinkling"} {
		if found := do(live, "GET", "/search?q="+word, demo).Body.String(); !strings.Contains(found, "/about-the-club") {
			t.Errorf("the search finds the text of an entry of a list in an element: %s", word)
		}
	}

	// While editing, the cards and the figures are lists the editor changes in the page, and nothing leads away.
	edited := do(env.handler("editorial"), "GET", "/about-the-club", asEditor, demo).Body.String()
	if editedCards := between(edited, `class="el el-cards"`, "</section>"); !strings.Contains(editedCards,
		`data-camus-kind="list"`) || strings.Contains(editedCards, `href="/news"`) {
		t.Errorf("the cards while editing: %s", editedCards)
	}
	if editedMap := between(edited, `class="el el-map"`, "</figure>"); strings.Contains(editedMap, "data-embed=") {
		t.Errorf("the map stays a button while editing: %s", editedMap)
	}
}
