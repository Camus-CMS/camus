package server_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// In Aurora's event lists a card shows the event's teaser image (with the date on it); an event without an image keeps
// the date box. The events are created here, with dates relative to now, so the test does not age with the demo
// content.
func TestAuroraEventCardsShowTheTeaserImage(t *testing.T) {
	env, sites := shippedSites(t, "blog")

	soon := func(days int) string { return time.Now().AddDate(0, 0, days).Format("2006-01-02") + "T19:00" }
	events := filepath.Join(sites, "blog", "events")
	write := func(name, yaml string) {
		if err := os.WriteFile(filepath.Join(events, name), []byte(yaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("zz-with-image.yaml", "type: event\ntitle: Test with image\nfields:\n  start: \""+soon(3)+"\"\n  location: Hall\n  teaser: An event with an image.\n  image: ref:/media/event-meetup.svg\n  image_alt: Three notes in the spotlight\n  body: |\n    Text.\n")
	write("zz-without-image.yaml", "type: event\ntitle: Test without image\nfields:\n  start: \""+soon(4)+"\"\n  location: Hall\n  teaser: An event without an image.\n  body: |\n    Text.\n")

	publish(t, env.handler("editorial"), "Demo")
	live := env.handler("live")
	blog := host("blog.localtest.me")
	eventually(t, "live serves the events", func() bool {
		return strings.Contains(do(live, "GET", "/events", blog).Body.String(), "Test with image")
	})

	list := do(live, "GET", "/events", blog).Body.String()
	cards := strings.Split(list, `<article class="card event-card`)
	var withImage, withoutImage string
	for _, card := range cards {
		switch {
		case strings.Contains(card, "Test with image"):
			withImage = card
		case strings.Contains(card, "Test without image"):
			withoutImage = card
		}
	}
	if withImage == "" || withoutImage == "" {
		t.Fatalf("both test events must be on the first page: %.600s", list)
	}
	for _, want := range []string{" has-media", `class="event-media"`, "<img", `alt=""`, `class="event-date on-image"`, "/media/event-meetup.svg"} {
		if !strings.Contains(withImage, want) {
			t.Errorf("the card of an event with an image lacks %q:\n%.900s", want, withImage)
		}
	}
	if strings.Contains(withoutImage, "event-media") || !strings.Contains(withoutImage, `<div class="event-date"`) || strings.Contains(withoutImage, "has-media") {
		t.Errorf("an event without an image keeps the plain date box:\n%.700s", withoutImage)
	}
	// On the event's own page the image has the description the editor wrote.
	page := do(live, "GET", "/events/zz-with-image", blog).Body.String()
	if !regexp.MustCompile(`<figure class="wrap cover".*alt="Three notes in the spotlight"`).MatchString(strings.ReplaceAll(page, "\n", " ")) {
		t.Errorf("the event page shows the image with its description: %.1500s", page)
	}
	// Every demo event of the blog has an image and a description, is long enough to be worth a page, and has its German
	// translation.
	shipped, err := filepath.Glob("../../content/sites/blog/events/*.yaml")
	if err != nil || len(shipped) != 17 { // fifteen events, the overview and the archive
		t.Fatalf("the events of the blog: %v %v", shipped, err)
	}
	german, _ := filepath.Glob("../../content/sites/blog/de/events/*.yaml")
	if len(german) != len(shipped) {
		t.Errorf("every event has its German translation: %v", german)
	}
	for _, file := range shipped {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(data), "type: event\n") {
			continue
		}
		for _, field := range []string{"image: ref:/media/event-", "image_alt:", "teaser:", "## Good to know"} {
			if !strings.Contains(string(data), field) {
				t.Errorf("%s lacks %q", file, field)
			}
		}
	}
}
