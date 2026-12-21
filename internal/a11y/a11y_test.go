package a11y

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// rulesOf are the findings as "rule:text", in the order of the page.
func rulesOf(report *Report) []string {
	out := []string{}
	for _, finding := range report.Findings {
		out = append(out, finding.Rule+":"+finding.Text)
	}
	return out
}

var english = Options{VagueLinks: func(lang string) []string {
	if lang == "en" {
		return []string{"here", "read more"}
	}
	return nil
}}

func TestAGoodPageHasNoFindings(t *testing.T) {
	page := `<!doctype html><html lang="en"><head><title>Concerts</title></head><body>
<a class="skip" href="#main">Skip to content</a>
<nav aria-label="Main"><a href="/"><img src="/logo.svg" alt="Home of the club"></a></nav>
<main id="main"><h1>Concerts</h1><h2>Spring</h2><h3>March</h3><h2>Summer</h2>
<p><img src="/media/line.png" alt=""> <a href="/tickets">Buy tickets for the spring concerts</a></p>
<table><tr><th>Day</th><th>Band</th></tr><tr><td>Friday</td><td>The Lindens</td></tr></table>
<table><tr><td>A layout of one row</td></tr></table>
<form><label for="mail">E-mail</label><input id="mail" name="mail" type="email">
<label>Name <input name="name"></label><input type="hidden" name="token" value="x">
<select aria-label="Seats"><option>1</option></select><button type="submit">Send</button>
<input type="submit" value="Send"></form>
<iframe src="https://www.youtube-nocookie.com/embed/x" title="The spring concert"></iframe>
<button type="button" aria-label="Close"><svg aria-hidden="true"></svg></button>
<a href="/a" hidden></a><div aria-hidden="true"><a href="/b"></a></div>
</main></body></html>`
	if got := rulesOf(Check([]byte(page), english)); len(got) > 0 {
		t.Errorf("findings on a good page: %v", got)
	}
}

func TestTheCheckFindsWhatKeepsPeopleOut(t *testing.T) {
	page := `<html lang="en"><head></head><body>
<header><a href="/"><img src="/assets/logo.svg"></a><button><span class="icon"></span></button></header>
<main><h2 data-camus-field="title" data-camus-kind="text">Our club</h2>
<div data-camus-field="fields.body" data-camus-kind="blocks"><h4>Members</h4><p>Sign up
<a href="/join">here</a>, see https://example.org, or <a href="https://example.org">https://example.org</a>.</p>
<img src="/media/IMG_2041.jpg?w=800" alt="IMG_2041.jpg"><h3></h3></div>
<section class="el" data-camus-element="fields.elements.0" data-camus-element-type="downloads">
<a href="/media/a.pdf"><svg></svg></a><table><tr><td>a</td></tr><tr><td>b</td></tr></table></section>
<div data-camus-from-path="/sites/demo/index.yaml"><iframe src="https://maps.example.org/x"></iframe></div>
<form><input name="email" placeholder="E-mail"><textarea name="message"></textarea></form>
<a href="/news/a">Read more</a><a href="/news/b">Read more …</a>
<a href="/team/anna">Anna</a><a href="/team/anna/">Anna</a><a href="/events">Program</a><a href="/news">Program</a>
</main></body></html>`
	report := Check([]byte(page), english)
	want := []string{
		"page-title:",
		"link-name:/", "image-alt:logo.svg", "button-name:", // the logo link: neither it nor its image has a text
		"heading-order:Members", "link-text:here", "link-text:https://example.org",
		"image-alt-filename:IMG_2041.jpg", "empty-heading:",
		"link-name:/media/a.pdf", "table-headers:",
		"frame-title:https://maps.example.org/x",
		"field-label:email", "field-label:message",
		"link-text:Read more", "link-text:Read more …",
		"page-heading:", "link-same-text:Program", // not Anna, whose links lead to the same page
	}
	if got := rulesOf(report); !reflect.DeepEqual(got, want) {
		t.Errorf("findings:\n got %v\nwant %v", got, want)
	}
	byRule := map[string]Finding{}
	for _, finding := range report.Findings {
		byRule[finding.Rule] = finding
	}
	for rule, want := range map[string]Finding{
		// the logo of the theme, around the content
		"image-alt": {Rule: "image-alt", Level: Error, WCAG: "1.1.1", Text: "logo.svg", Tag: "img", Theme: true},
		// in a field of the page
		"heading-order": {
			Rule: "heading-order", Level: Warning, WCAG: "1.3.1", Text: "Members", Tag: "h4", Field: "fields.body",
			Levels: []int{2, 4},
		},
		// in a content element
		"table-headers": {Rule: "table-headers", Level: Error, WCAG: "1.3.1", Tag: "table", Element: "fields.elements.0"},
		// in an element the page inherits
		"frame-title": {
			Rule: "frame-title", Level: Error, WCAG: "4.1.2", Text: "https://maps.example.org/x", Tag: "iframe",
			From: "/sites/demo/index.yaml",
		},
		"page-title": {Rule: "page-title", Level: Error, WCAG: "2.4.2", Theme: true},
		// a link the template of an element writes, outside its fields: the editors cannot give it a text
		"link-name": {Rule: "link-name", Level: Error, WCAG: "2.4.4", Text: "/media/a.pdf", Tag: "a", Theme: true},
	} {
		if got := byRule[rule]; !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", rule, got, want)
		}
	}
	if errors, warnings := report.Counts(); errors != 3 || warnings != 4 {
		t.Errorf("in the content: %d errors and %d warnings, want 3 and 4", errors, warnings)
	}
}

func TestTheLanguageOfThePageChoosesTheVagueTexts(t *testing.T) {
	page := `<html lang="de"><head><title>Verein</title></head><body><h1>Verein</h1>
<a href="/join">here</a></body></html>`
	if got := rulesOf(Check([]byte(page), english)); len(got) > 0 {
		t.Errorf("an English vague text in a German page: %v", got)
	}
	long := strings.Repeat("Lindenhain ", 20)
	page = `<html lang="en"><head><title>Club</title></head><body><h1>` + long + `</h1><h3>` + long + `</h3></body></html>`
	report := Check([]byte(page), english)
	if len(report.Findings) != 1 || len([]rune(report.Findings[0].Text)) != maxText {
		t.Errorf("a long text is not clipped: %+v", report.Findings)
	}
	if report.Lang != "en" {
		t.Errorf("the language of the page: %q", report.Lang)
	}
	page = `<html><head><title>Club</title></head><body><h1>Club</h1><a href="/join">here</a></body></html>`
	if got := rulesOf(Check([]byte(page), english)); !reflect.DeepEqual(got, []string{"page-lang:"}) {
		t.Errorf("a page without a language: %v", got)
	}
}

func TestTheElementOfAField(t *testing.T) {
	for fieldPath, want := range map[string]string{
		"fields.image":                                 "",
		"fields.elements.2.image":                      "fields.elements.2",
		"fields.elements.3.columns.0.elements.1.image": "fields.elements.3.columns.0.elements.1",
	} {
		if got := elementOf(fieldPath); got != want {
			t.Errorf("%s: %q, want %q", fieldPath, got, want)
		}
	}
}

// The text of a link that a field of an address shows, or that a gallery writes below its images, is the template's:
// the editors cannot change it, so it is not theirs to fix.
func TestTheTextOfATemplateIsTheThemes(t *testing.T) {
	page := `<html lang="en"><head><title>Club</title></head><body><h1>Club</h1>
<p data-camus-field="fields.website" data-camus-kind="url"><a href="https://example.org">https://example.org</a></p>
<div data-camus-element="fields.elements.0"><div data-camus-field="fields.elements.0.images" data-camus-kind="image">
<a href="/media/a.jpg">Show the image large</a><a href="/media/b.jpg">Show the image large</a></div>
<p data-camus-field="fields.elements.0.caption" data-camus-kind="text"><a href="/join">here</a></p></div>
</body></html>`
	var got []string
	for _, finding := range Check([]byte(page), english).Findings {
		got = append(got, finding.Rule+":"+finding.Field+":"+strconv.FormatBool(finding.Theme))
	}
	want := []string{
		"link-text::true", "link-text:fields.elements.0.caption:false", "link-same-text::true",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findings:\n got %v\nwant %v", got, want)
	}
}

// A video with sound wants captions: a track of kind captions or subtitles. One that plays muted without controls is
// an image that moves.
func TestAVideoWantsCaptions(t *testing.T) {
	page := `<html lang="en"><head><title>Talks</title></head><body><main><h1>Talks</h1>
<figure data-camus-element="fields.elements.0"><video controls src="/media/talk.mp4?v=1#t=0.1"></video></figure>
<video controls src="/media/panel.mp4"><track kind="captions" src="/media/panel.en.vtt" srclang="en"></video>
<video controls src="/media/intro.mp4"><track kind="subtitles" src="/media/intro.de.vtt" srclang="de"></video>
<video autoplay muted loop src="/media/waves.mp4"></video>
</main></body></html>`
	report := Check([]byte(page), english)
	want := []Finding{{
		Rule: "video-captions", Level: Warning, WCAG: "1.2.2", Text: "talk.mp4", Tag: "video",
		Element: "fields.elements.0",
	}}
	if !reflect.DeepEqual(report.Findings, want) {
		t.Errorf("findings:\n got %+v\nwant %+v", report.Findings, want)
	}
}
