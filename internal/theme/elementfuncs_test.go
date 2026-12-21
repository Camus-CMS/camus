package theme

import (
	"encoding/json"
	"strings"
	"testing"
)

// The addresses of YouTube and Vimeo as people copy them from the browser give the player of the service, from
// youtube-nocookie.com or with dnt=1, with the start time; any other address gives none.
func TestTheVideoOfAnAddressOfYouTubeOrVimeo(t *testing.T) {
	const nocookie = "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ?autoplay=1&rel=0"
	for address, want := range map[string]VideoEmbed{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ":             {"YouTube", nocookie, "https://www.youtube.com/watch?v=dQw4w9WgXcQ"},
		"https://m.youtube.com/watch?v=dQw4w9WgXcQ&feature=share": {"YouTube", nocookie, "https://www.youtube.com/watch?v=dQw4w9WgXcQ"},
		" https://youtu.be/dQw4w9WgXcQ?si=abc ":                   {"YouTube", nocookie, "https://www.youtube.com/watch?v=dQw4w9WgXcQ"},
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":              {"YouTube", nocookie, "https://www.youtube.com/watch?v=dQw4w9WgXcQ"},
		"https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ":      {"YouTube", nocookie, "https://www.youtube.com/watch?v=dQw4w9WgXcQ"},
		"https://youtu.be/dQw4w9WgXcQ?t=1m30s": {
			"YouTube", nocookie + "&start=90", "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=90s",
		},
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&start=42": {
			"YouTube", nocookie + "&start=42", "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=42s",
		},
		"https://vimeo.com/76979871": {"Vimeo", "https://player.vimeo.com/video/76979871?autoplay=1&dnt=1", "https://vimeo.com/76979871"},
		"https://vimeo.com/76979871/8a7c2b1f3e": {
			"Vimeo", "https://player.vimeo.com/video/76979871?autoplay=1&dnt=1&h=8a7c2b1f3e", "https://vimeo.com/76979871/8a7c2b1f3e",
		},
		"https://player.vimeo.com/video/76979871?h=8a7c2b1f3e": {
			"Vimeo", "https://player.vimeo.com/video/76979871?autoplay=1&dnt=1&h=8a7c2b1f3e", "https://vimeo.com/76979871/8a7c2b1f3e",
		},
		"https://vimeo.com/channels/staffpicks/76979871#t=95s": {
			"Vimeo", "https://player.vimeo.com/video/76979871?autoplay=1&dnt=1#t=95s", "https://vimeo.com/76979871#t=95s",
		},
	} {
		got := videoEmbed(address)
		if got == nil || *got != want {
			t.Errorf("%s: %+v, want %+v", address, got, want)
		}
	}
	for _, address := range []any{
		"", "dQw4w9WgXcQ", "https://www.youtube.com/", "https://www.youtube.com/watch?v=short", "https://youtu.be/",
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ\"><script>", "javascript:alert(1)", "https://example.org/watch?v=dQw4w9WgXcQ",
		"https://vimeo.com/", "https://vimeo.com/about", "ftp://youtu.be/dQw4w9WgXcQ", "ref:/media/film.mp4", 42, nil,
	} {
		if got := videoEmbed(address); got != nil {
			t.Errorf("%v is no video of YouTube or Vimeo: %+v", address, got)
		}
	}
}

// A ratio of the settings ("16:9") is a ratio of CSS; anything else is auto, never text of its own in the style.
func TestTheAspectOfARatio(t *testing.T) {
	for value, want := range map[any]string{"16:9": "16 / 9", "4:3": "4 / 3", "1:1": "1 / 1", "0:9": "auto", "16/9": "auto", "": "auto", "1:1;color:red": "auto", 7: "auto"} {
		if got := string(aspect(value)); got != want {
			t.Errorf("%v: %q, want %q", value, got, want)
		}
	}
}

// The headings of running text are the questions of the element "faq", the blocks below each its answer; what stands
// before the first heading comes before all of them. Search engines get those that have an answer, in plain text.
func TestQuestionsAndAnswersOfRunningText(t *testing.T) {
	text := "All you need to know.\n\n## Is it **free**? {#free}\n\nYes, under the [Apache license](https://www.apache.org/licenses/).\n\n" +
		"- for everyone\n- forever\n\n### Where does it run?\n\nOn any server.\n\n## Not answered yet"
	got := faq(text)
	if len(got.Intro) != 1 || got.Intro[0].Text != "All you need to know." {
		t.Errorf("the text before the first question: %+v", got.Intro)
	}
	if len(got.Entries) != 3 || got.Entries[0].Question.Text != "Is it **free**?" || got.Entries[0].Question.ID != "free" ||
		len(got.Entries[0].Answer) != 2 || got.Entries[0].Answer[1].Kind != "ul" || got.Entries[1].Question.Kind != "h3" ||
		len(got.Entries[2].Answer) != 0 {
		t.Errorf("the questions and their answers: %+v", got.Entries)
	}
	var data struct {
		Context    string `json:"@context"`
		Type       string `json:"@type"`
		MainEntity []struct {
			Type   string `json:"@type"`
			Name   string `json:"name"`
			Answer struct {
				Type string `json:"@type"`
				Text string `json:"text"`
			} `json:"acceptedAnswer"`
		} `json:"mainEntity"`
	}
	if err := json.Unmarshal([]byte(faqLD(text)), &data); err != nil {
		t.Fatalf("%v: %s", err, faqLD(text))
	}
	if data.Context != "https://schema.org" || data.Type != "FAQPage" || len(data.MainEntity) != 2 ||
		data.MainEntity[0].Name != "Is it free?" || data.MainEntity[0].Answer.Text != "Yes, under the Apache license.\nfor everyone\nforever" ||
		data.MainEntity[1].Type != "Question" || data.MainEntity[1].Answer.Type != "Answer" {
		t.Errorf("the data for search engines: %+v", data)
	}
	if script := string(faqLD("## a </script><script>\n\nb </script>")); strings.Contains(script, "</script>") {
		t.Errorf("the text cannot end the script: %s", script)
	}
	if got := faqLD("No questions at all."); got != "" {
		t.Errorf("without questions no data: %s", got)
	}
	if got := blocks(got.Entries[0].Answer); len(got) != 2 {
		t.Errorf("blocks read before are taken as they are: %+v", got)
	}
}

// A place on the map: the frame shows an area around it with a marker, a link leads to it on openstreetmap.org; the
// coordinates come as YAML holds numbers or as text, the zoom stays within 5 and 19.
func TestAPlaceOnAMapOfOpenStreetMap(t *testing.T) {
	place := mapEmbed(52.5163, "13,3777", 17)
	if place == nil {
		t.Fatal("a place with a latitude, a longitude given as text with a comma, and a zoom")
	}
	if !strings.HasPrefix(place.Src, "https://www.openstreetmap.org/export/embed.html?bbox=13.") ||
		!strings.Contains(place.Src, "&marker=52.516300%2C13.377700") || !strings.Contains(place.Src, "layer=mapnik") {
		t.Errorf("the frame: %s", place.Src)
	}
	if place.Link != "https://www.openstreetmap.org/?mlat=52.516300&mlon=13.377700#map=17/52.516300/13.377700" {
		t.Errorf("the link: %s", place.Link)
	}
	wide, near := mapEmbed(52.5, 13.4, 3), mapEmbed(52.5, 13.4, 40)
	if !strings.HasSuffix(wide.Link, "#map=5/52.500000/13.400000") ||
		!strings.HasSuffix(near.Link, "#map=19/52.500000/13.400000") || len(wide.Src) == 0 {
		t.Errorf("the zoom within 5 and 19: %s, %s", wide.Link, near.Link)
	}
	if fallback := mapEmbed(52.5, 13.4, nil); !strings.HasSuffix(fallback.Link, "#map=16/52.500000/13.400000") {
		t.Errorf("no zoom: the streets: %s", fallback.Link)
	}
	for _, coordinates := range [][2]any{{nil, 13.4}, {52.5, ""}, {91, 13.4}, {52.5, 181}, {"north", 13.4}} {
		if mapEmbed(coordinates[0], coordinates[1], 16) != nil {
			t.Errorf("no place at %v", coordinates)
		}
	}
}
