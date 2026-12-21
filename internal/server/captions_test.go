package server_test

import (
	"strings"
	"testing"
)

// The captions of a video are the WebVTT files beside it, named after it with their language: the element video gives
// them to the player as tracks, the one in the language of the page first and shown at first, then those of the
// languages of the site, then the others; in the preview and on the live server, which serves them as text/vtt.
func TestAVideoShowsTheCaptionsBesideIt(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [en, de]\n")
	env.write("sites/demo/media/talk.mp4", "\x00\x00\x00\x18ftypmp42")
	env.write("sites/demo/media/panel.mp4", "\x00\x00\x00\x18ftypmp42")
	for _, name := range []string{"talk.fr.vtt", "talk.de.vtt", "talk.en.vtt", "talks.en.vtt", "panel.vtt"} {
		env.write("sites/demo/media/"+name, "WEBVTT\n\n00:00.000 --> 00:02.000\nHello\n")
	}
	env.write("sites/demo/talks.yaml", `type: page
title: Talks
fields:
  elements:
    - {type: video, video: "ref:/media/talk.mp4", title: The opening talk}
    - {type: video, video: "ref:/media/panel.mp4"}
`)
	editorial := env.handler("editorial")
	body := do(editorial, "GET", "/_camus/preview/demo/talks", asEditor).Body.String()
	want := []string{
		`<track kind="captions" src="/_camus/preview/demo/media/talk.en.vtt" srclang="en" label="English" default>`,
		`<track kind="captions" src="/_camus/preview/demo/media/talk.de.vtt" srclang="de" label="Deutsch">`,
		`<track kind="captions" src="/_camus/preview/demo/media/talk.fr.vtt" srclang="fr" label="français">`,
		`<track kind="captions" src="/_camus/preview/demo/media/panel.vtt" srclang="en" label="English" default>`,
	}
	if got := tracksOf(body); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("tracks:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	publish(t, editorial, "Captions")
	live := env.handler("live")
	eventually(t, "live serves the page", func() bool { return do(live, "GET", "/talks").Code == 200 })
	page := do(live, "GET", "/talks").Body.String()
	if !strings.Contains(page, `<track kind="captions" src="/media/talk.en.vtt?v=`) {
		t.Errorf("the live page lacks the captions: %v", tracksOf(page))
	}
	w := do(live, "GET", "/media/talk.de.vtt")
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/vtt; charset=utf-8" {
		t.Errorf("the live server serves the captions as text/vtt: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
}

// tracksOf are the <track> elements of a page, in their order.
func tracksOf(page string) []string {
	var out []string
	for _, part := range strings.Split(page, "<track ")[1:] {
		out = append(out, "<track "+part[:strings.Index(part, ">")+1])
	}
	return out
}
