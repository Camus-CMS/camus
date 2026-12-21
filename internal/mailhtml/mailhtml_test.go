package mailhtml

import (
	"html/template"
	"strings"
	"testing"
)

// The text becomes paragraphs: a link on a paragraph of its own that has a label is a button, any other address a link
// (without the full stop after it), the text is escaped, and below "-- " is the footer, where a link with a label is a
// link with that text; a block stands as it is given.
func TestFromTextMakesParagraphsButtonsAndLinks(t *testing.T) {
	text := "Hello Ada,\n\nconfirm it here <now> & then:\n\nhttps://example.org/c?t=1&x=2\n\n" +
		"[entries]\n\nAll of them: https://example.org/events.\n\n-- \n" +
		"You subscribed to “Events”. To end it, open:\nhttps://example.org/off?t=9\n"
	links := Links{"https://example.org/c?t=1&x=2": "Confirm", "https://example.org/off?t=9": "End the subscription"}
	body, footer := FromText(text, links, map[string]template.HTML{"[entries]": `<div class="entries">E</div>`})
	want := "<p>Hello Ada,</p>\n" +
		"<p>confirm it here &lt;now&gt; &amp; then:</p>\n" +
		`<table role="presentation" class="button" cellpadding="0" cellspacing="0" border="0"><tr><td>` +
		`<a href="https://example.org/c?t=1&amp;x=2">Confirm</a></td></tr></table>` + "\n" +
		`<div class="entries">E</div>` + "\n" +
		`<p>All of them: <a href="https://example.org/events">https://example.org/events</a>.</p>` + "\n"
	if string(body) != want {
		t.Errorf("the body:\n%s\nwant:\n%s", body, want)
	}
	wantFooter := "<p>You subscribed to “Events”. To end it, open:<br>\n" +
		`<a href="https://example.org/off?t=9">End the subscription</a></p>` + "\n"
	if string(footer) != wantFooter {
		t.Errorf("the footer:\n%s\nwant:\n%s", footer, wantFooter)
	}
	if body, footer := FromText("Just a line.", nil, nil); body != "<p>Just a line.</p>\n" || footer != "" {
		t.Errorf("a text without a footer: %q %q", body, footer)
	}
}

// The rules of the style sheet go into the elements: the higher specificity wins, of equal ones the later, the
// element's own style over a rule, !important over that; @media and :hover stay in the sheet only.
func TestInlineWritesTheRulesIntoTheElements(t *testing.T) {
	document := `<!doctype html><html><head><style>
/* the links */
a{color:red;padding:1px}
.button a{color:white}
a{padding:2px}
p{margin:0}
.keep{color:blue !important}
a:hover, .x{text-decoration:underline}
@media (max-width:600px){p{margin:4px !important}}
</style></head><body>
<p class="x"><a href="#">one</a></p>
<table class="button"><tr><td><a href="#" style="font-weight:bold">two</a></td></tr></table>
<p class="keep" style="color:green;margin:1px">three</p>
</body></html>`
	got, err := Inline(document)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<p class="x" style="margin:0;text-decoration:underline"><a href="#" style="color:red;padding:2px">one</a></p>`,
		`<a href="#" style="color:white;padding:2px;font-weight:bold">two</a>`,
		`<p class="keep" style="margin:1px;color:blue !important">three</p>`,
		"@media (max-width:600px){p{margin:4px !important}}", // the sheet stays
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
}

// The built-in frame shows the site, the body and the footer, takes the accent color of the theme where the site has
// one, and has the preview line hidden; a value that is no color does not get into the CSS.
func TestTheBuiltInFrame(t *testing.T) {
	view := View{
		Lang: "de", Kind: "announcement", Subject: "Neu: Konzert", Preview: "Konzert am Sonntag",
		Site:   Site{Title: "Kulturkreis", Link: "https://kultur.example", Assets: "https://kultur.example/assets/"},
		Body:   "<p>Hallo</p>\n" + template.HTML(Button("https://kultur.example/c", "Bestätigen")),
		Footer: "<p>Fuß</p>",
	}
	got, err := Render(Frame{Settings: map[string]any{"accent_color": "#8a1c2b"}}, view)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<html lang="de">`, "<title>Neu: Konzert</title>",
		`<a href="https://kultur.example" style="color:#8a1c2b;text-decoration:none">Kulturkreis</a>`,
		`<td style="background:#8a1c2b;border-radius:6px"><a href="https://kultur.example/c" style="color:#ffffff;` +
			`display:inline-block;padding:12px 22px;font-weight:600;text-decoration:none">Bestätigen</a></td>`,
		`<div class="preview" style="display:none;max-height:0;overflow:hidden;mso-hide:all">Konzert am Sonntag</div>`,
		"<p style=\"margin:0 0 8px\">Fuß</p>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
	got, err = Render(Frame{Settings: map[string]any{"accent_color": "red;background:url(x)"}}, view)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "url(x)") {
		t.Errorf("a value that is no color got into the CSS:\n%s", got)
	}
}

// A frame of the theme gets the view and the settings; one that fails is an error.
func TestTheFrameOfATheme(t *testing.T) {
	frame := template.Must(template.New("mail.gohtml").Parse(
		`<html><head><style>.brand{color:{{.Settings.brand}}}</style></head><body>` +
			`<img src="{{.Site.Assets}}logo.png" alt="{{.Site.Title}}"><div class="brand">{{.Body}}</div>` +
			`{{with .Unsubscribe}}<a href="{{.}}">off</a>{{end}}</body></html>`))
	got, err := Render(Frame{Template: frame, Settings: map[string]any{"brand": "#00f"}}, View{
		Site: Site{Title: "Blog", Assets: "https://blog.example/assets/"}, Body: "<p>Hi</p>",
		Unsubscribe: "https://blog.example/off?t=1",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `<img src="https://blog.example/assets/logo.png" alt="Blog"/><div class="brand" style="color:#00f">` +
		`<p>Hi</p></div><a href="https://blog.example/off?t=1">off</a>`
	if !strings.Contains(got, want) {
		t.Errorf("no %s in\n%s", want, got)
	}
	broken := template.Must(template.New("mail.gohtml").Parse(`{{.Nothing.Here}}`))
	if _, err := Render(Frame{Template: broken}, View{}); err == nil {
		t.Error("a frame that fails is no error")
	}
}

// The content of a page as an e-mail: full addresses, one source for an image, a link to the page instead of a video
// and a form (one for the two side by side), nothing of scripts; its text has a paragraph for each block, items with
// "- " and links with their address.
func TestContentMakesThePageFitForAnEmail(t *testing.T) {
	fragment := `<h1 class="title">Issue <em>November</em></h1>
<p class="lead">What is new.</p>
<picture><source srcset="/media/a.jpg?w=640&fmt=avif" type="image/avif"><img src="/media/a.jpg?w=1200" srcset="x 1x" alt="A" loading="lazy" data-camus-field="image"></picture>
<div class="text"><h2 id="news">News</h2><p>Read <a href="/posts/x">the post</a>, or <a href="https://other.example/y">this</a> and <a href="#news">above</a>.</p>
<ul><li>One</li><li>Two <strong>bold</strong></li></ul><blockquote>Quoted</blockquote></div>
<div class="elements"><video src="/media/v.mp4"></video> <form action="/x"><input name="q"></form><script>alert(1)</script><!-- a note --></div>`
	got, text, err := Content(fragment, "https://blog.example/posts/issue", "Watch it on the website")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<div class="content"><h1 class="title">Issue <em>November</em></h1>`,
		`<img src="https://blog.example/media/a.jpg?w=1200" alt="A"/>`,
		`<a href="https://blog.example/posts/x">the post</a>`,
		`<a href="https://other.example/y">this</a>`,
		`<a href="https://blog.example/posts/issue#news">above</a>`,
		`<div class="elements"><p class="web-only"><a href="https://blog.example/posts/issue">Watch it on the website</a></p> </div>`,
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"source", "srcset", "loading", "data-camus", "script", "alert", "note", "<form"} {
		if strings.Contains(string(got), unwanted) {
			t.Errorf("%s is still in\n%s", unwanted, got)
		}
	}
	want := "Issue November\n\nWhat is new.\n\nNews\n\n" +
		"Read the post (https://blog.example/posts/x), or this (https://other.example/y) and above " +
		"(https://blog.example/posts/issue#news).\n\n- One\n- Two bold\n\nQuoted\n\n" +
		"Watch it on the website (https://blog.example/posts/issue)\n"
	if text != want {
		t.Errorf("the text:\n%q\nwant:\n%q", text, want)
	}
}
