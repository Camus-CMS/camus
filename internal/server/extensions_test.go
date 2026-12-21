package server_test

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shipped extension Club on the demo site: its types and elements publish (so the check accepts them), and its
// views show them in the built-in theme (on the station of the tour about extensions), which knows nothing about jobs or teams. Aurora on the blog is an extension
// too; the blog keeps working.
func TestTheShippedClubExtension(t *testing.T) {
	e, _ := shippedSites(t, "blog", "demo")
	onDemo := host("demo.localtest.me")
	editorial := e.handler("editorial")
	publish(t, editorial, "Club")
	live := e.handler("live")
	eventually(t, "live", func() bool { return do(live, "GET", "/jobs/treasurer", onDemo).Code == 200 })

	station := do(live, "GET", "/tour/extensions", onDemo).Body.String()
	for _, want := range []string{
		`class="el el-job-list"`, "<h2>We are looking for</h2>", "Internship in communications", "Treasurer",
		`class="el el-team-list"`, "<h2>Our team</h2>", "Anna Berger", "Chair", `/media/team-lea-hoffmann.svg`,
	} {
		if !strings.Contains(station, want) {
			t.Errorf("the station of the tour lacks %q", want)
		}
	}
	// the newest offer first; the team in alphabetical order
	if strings.Index(station, "Internship in communications") > strings.Index(station, "Treasurer") {
		t.Error("job offers: newest first")
	}
	if !(strings.Index(station, "Anna Berger") < strings.Index(station, "David Okafor") && strings.Index(station, "David Okafor") < strings.Index(station, "Lea Hoffmann")) {
		t.Error("team: alphabetical")
	}
	job := do(live, "GET", "/jobs/youth-coach", onDemo).Body.String()
	for _, want := range []string{
		`<article class="club-job"`, "<span>Sports hall by the park</span> · <span>Part-time</span> · Apply by <time datetime=\"2026-11-30\">30 November 2026</time>",
		`<a class="button" href="mailto:youth@example.org">Apply now</a>`, "<p>From January we are looking for",
	} {
		if !strings.Contains(job, want) {
			t.Errorf("the job offer lacks %q:\n%s", want, job)
		}
	}
	// The German translation shows the texts of the extension in German, and the facts it shares with its original.
	job = do(live, "GET", "/de/jobs/jugendtrainer", onDemo).Body.String()
	for _, want := range []string{
		"<span>Sporthalle am Park</span> · <span>Teilzeit</span> · Bewerbung bis <time datetime=\"2026-11-30\">30. November 2026</time>",
		`<a class="button" href="mailto:youth@example.org">Jetzt bewerben</a>`, "<p>Wir suchen ab Januar",
	} {
		if !strings.Contains(job, want) {
			t.Errorf("the German job offer lacks %q:\n%s", want, job)
		}
	}
	person := do(live, "GET", "/team/anna-berger", onDemo).Body.String()
	for _, want := range []string{`alt="Portrait of Anna Berger"`, `<a href="mailto:anna.berger@example.org">anna.berger@example.org</a>`, "Chair"} {
		if !strings.Contains(person, want) {
			t.Errorf("the team member lacks %q", want)
		}
	}
	// In the page the editor changes the facts as values (the page shows the label "Part-time", not the value
	// part-time), and empty ones invite to add them.
	edited := do(editorial, "GET", "/jobs/youth-coach", asEditor, onDemo).Body.String()
	for _, want := range []string{
		`<span data-camus-field="fields.location" data-camus-kind="text">`, `<span data-camus-field="fields.employment" data-camus-kind="select">Part-time</span>`,
		`<time datetime="2026-11-30" data-camus-field="fields.deadline" data-camus-kind="date">`, `href="mailto:youth@example.org" data-camus-field="fields.apply_url" data-camus-kind="url">Apply now</a>`,
	} {
		if !strings.Contains(edited, want) {
			t.Errorf("the job offer in the page lacks %q", want)
		}
	}
	if info := editInfoOf(t, edited); info.Type != "job" {
		t.Errorf("the editor learns the type of the page, for the definitions of its fields: %+v", info)
	}
	open := do(editorial, "GET", "/jobs/treasurer", asEditor, onDemo).Body.String()
	if !strings.Contains(open, `<span data-camus-field="fields.deadline" data-camus-kind="date" data-camus-placeholder="Add a deadline …"></span>`) {
		t.Errorf("an offer without a deadline invites to add one:\n%s", open)
	}
	if strings.Contains(do(live, "GET", "/jobs/treasurer", onDemo).Body.String(), "data-camus") {
		t.Error("live there are no markers")
	}
	person = do(editorial, "GET", "/team/anna-berger", asEditor, onDemo).Body.String()
	if !strings.Contains(person, `<a href="mailto:anna.berger@example.org" data-camus-field="fields.email" data-camus-kind="url">`) {
		t.Errorf("the e-mail address of a team member is a link to change:\n%s", person)
	}

	// The editor offers the types and elements of the extension on the demo site, and not on the blog, which does not
	// use it.
	var sites []struct {
		Name       string
		Extensions []string
		Types      []string
		Elements   map[string]struct{ Title, Origin string }
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/sites", asEditor), &sites)
	blog, demo := sites[0], sites[1] // by name: none of them is the default site
	if strings.Join(demo.Extensions, ",") != "club,demo" || !strings.Contains(strings.Join(demo.Types, ","), "job") || demo.Elements["team-list"].Origin != "extension club" ||
		demo.Elements["gallery"].Origin != "core" {
		t.Errorf("demo: %+v", demo)
	}
	if strings.Join(blog.Extensions, ",") != "aurora" || strings.Contains(strings.Join(blog.Types, ","), "job") || !strings.Contains(strings.Join(blog.Types, ","), "home") {
		t.Errorf("blog: %+v", blog)
	}
	if w := do(live, "GET", "/", host("blog.localtest.me")); w.Code != 200 || !strings.Contains(w.Body.String(), "/assets/css/aurora.css") {
		t.Errorf("the blog still runs on Aurora, now from its extension: %d", w.Code)
	}
}

// An extension is uploaded as a ZIP, as a theme is: by an administrator only, checked as a trial, and checked with the
// sites that use it, before it is saved; a new version replaces the old one in the working tree.
func TestAnExtensionIsUploadedAsAZip(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	tickets := map[string]string{
		"tickets-main/extension.yaml":               "title: Tickets\nversion: 1.0.0\nlicense: MIT\nhomepage: https://example.org/tickets\ncamus: \">=1.0\"\n",
		"tickets-main/types.yaml":                   "types:\n  ticket:\n    title: Ticket\n    fields:\n      - {name: price, label: Price, type: text}\n",
		"tickets-main/templates/ticket.full.gohtml": `<p class="ticket">{{ .Model.Title }}</p>`,
	}
	with := func(changes map[string]string) string {
		files := map[string]string{}
		for p, c := range tickets {
			files[p] = c
		}
		for p, c := range changes {
			if c == "" {
				delete(files, p)
			} else {
				files[p] = c
			}
		}
		return zipOf(files)
	}
	upload := func(name, body string, as opt) *httptest.ResponseRecorder {
		return do(editorial, "PUT", "/_camus/api/extensions/"+name, body, as)
	}

	if w := upload("tickets", zipOf(tickets), asEditor); w.Code != 403 {
		t.Errorf("the upload needs the role admin: %d", w.Code)
	}
	for problem, body := range map[string]string{
		"a broken view":         with(map[string]string{"tickets-main/templates/ticket.full.gohtml": "{{ if }}"}),
		"a theme, no extension": zipOf(paperTheme),
		"a missing icon":        with(map[string]string{"tickets-main/extension.yaml": "title: Tickets\nversion: 1.0.0\nicon: icon.svg\n"}),
		"package.yaml":          with(map[string]string{"tickets-main/package.yaml": "catalog: x\n"}),
		"not a zip":             "no zip",
	} {
		if w := upload("tickets", body, asAdmin); w.Code != 422 {
			t.Errorf("%s: want 422, got %d %s", problem, w.Code, w.Body)
		}
	}
	if w := upload("Tickets", zipOf(tickets), asAdmin); w.Code != 400 {
		t.Errorf("an invalid name: %d", w.Code)
	}
	if w := upload("tickets", zipOf(tickets), asAdmin); w.Code != 201 || !strings.Contains(w.Body.String(), `"version":"1.0.0"`) {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	list := do(editorial, "GET", "/_camus/api/extensions", asEditor).Body.String()
	for _, want := range []string{`"name":"tickets"`, `"license":"MIT"`, `"homepage":"https://example.org/tickets"`, `"camus":"\u003e=1.0"`, `"types":["ticket"]`} {
		if !strings.Contains(list, want) {
			t.Errorf("the list lacks %s: %s", want, list)
		}
	}
	if w := do(editorial, "PUT", "/_camus/api/sites/blog/extensions", `{"extensions":["tickets"]}`, asAdmin); w.Code != 200 {
		t.Fatalf("the blog takes the extension: %d %s", w.Code, w.Body)
	}

	// A version that gives the blog a problem it does not have is refused; the same under a name no site uses is taken.
	required := with(map[string]string{
		"tickets-main/types.yaml": "types:\n  article:\n    fields:\n      - {name: seats, label: Seats, type: text, required: true}\n",
	})
	if w := upload("tickets", required, asAdmin); w.Code != 422 || !strings.Contains(w.Body.String(), `"problems":["blog: `) {
		t.Errorf("a version the blog cannot use: %d %s", w.Code, w.Body)
	}
	if w := upload("unused", required, asAdmin); w.Code != 201 {
		t.Errorf("the same where no site uses it: %d %s", w.Code, w.Body)
	}

	// The themes an extension brings need names of their own.
	if w := do(editorial, "PUT", "/_camus/api/themes/stage", zipOf(paperTheme), asAdmin); w.Code != 201 {
		t.Fatalf("theme: %d %s", w.Code, w.Body)
	}
	stage := map[string]string{
		"tickets-main/themes/stage/theme.yaml":                    "title: Stage\nversion: 1.0.0\n",
		"tickets-main/themes/stage/templates/default.full.gohtml": "{{ .Model.Title }}",
	}
	if w := upload("tickets", with(stage), asAdmin); w.Code != 409 || !strings.Contains(w.Body.String(), "/themes") {
		t.Errorf("a theme of the name of one in /themes: %d %s", w.Code, w.Body)
	}

	// A new version replaces the old one: what it no longer has is gone.
	v2 := with(map[string]string{
		"tickets-main/extension.yaml":                 "title: Tickets\nversion: 1.1.0\n",
		"tickets-main/templates/ticket.full.gohtml":   "",
		"tickets-main/templates/ticket.teaser.gohtml": `<p>{{ .Model.Title }}</p>`,
	})
	if w := upload("tickets", v2, asAdmin); w.Code != 201 || !strings.Contains(w.Body.String(), `"version":"1.1.0"`) {
		t.Fatalf("the new version: %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(env.content, "extensions/tickets/templates/ticket.full.gohtml")); !os.IsNotExist(err) {
		t.Errorf("the view the new version does not have is still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(env.content, "extensions/tickets/templates/ticket.teaser.gohtml")); err != nil {
		t.Errorf("the new view: %v", err)
	}
}
