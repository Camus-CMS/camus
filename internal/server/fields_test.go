package server_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// fieldsEnv has an extension with a type of every kind of field and no view of its own, a page of it with every field
// filled in and one with most of them empty, on the site demo in English and on the site blog in German.
func fieldsEnv(t *testing.T) *env {
	t.Helper()
	site := newEnv(t)
	site.write("extensions/jobs/extension.yaml", "title: Jobs\nversion: 1.0.0\ndescription: Open positions.\n")
	site.write("extensions/jobs/types.yaml", `types:
  opening:
    title: Opening
    fields:
      - {name: location, label: Place, type: text, required: true}
      - {name: employment, label: Kind of work, type: select, options: [part-time, full-time], labels: {part-time: Part-time, full-time: Full-time}}
      - {name: deadline, label: Apply by, type: date}
      - {name: interview, label: Interviews, type: datetime}
      - {name: hours, label: Hours a week, type: number}
      - {name: heat, label: Heat of the kitchen, type: range, min: 1, max: 5}
      - {name: remote, label: Remote, type: boolean}
      - {name: skills, label: Skills, type: tags}
      - {name: starts, label: Starts at, type: time}
      - {name: days, label: Days, type: select, multiple: true, options: [mon, sat], labels: {mon: Monday, sat: Saturday}}
      - {name: contact, label: Contact, type: email}
      - {name: phone, label: Phone, type: phone}
      - {name: apron, label: Apron, type: color}
      - {name: folder, label: Folder, type: directory}
      - {name: apply, label: How to apply, type: url}
      - {name: photo, label: Photo, type: image}
      - {name: photo_alt, label: Photo description, type: text}
      - {name: teaser, label: Short description, type: textarea}
      - {name: body, label: Description, type: blocks}
      - {name: related, label: Read on, type: references, only: page}
      - {name: elements, label: Content elements, type: elements}
translations:
  de:
    "Place": "Ort"
    "Kind of work": "Art der Stelle"
    "Full-time": "Vollzeit"
    "Remote": "Aus der Ferne"
`)
	full := `type: opening
title: Cook
fields:
  location: Harbor Street 1
  employment: full-time
  deadline: "2027-03-01"
  interview: "2027-04-01T09:00"
  hours: 38.5
  heat: 4
  remote: true
  skills: [Soups, Sauces]
  starts: "07:30"
  days: [mon, sat]
  contact: jobs@example.org
  phone: +49 (30) 123-45
  apron: "#1d5fa8"
  folder: /jobs
  apply: mailto:jobs@example.org
  photo: ref:/media/logo.svg
  photo_alt: A pot on a stove
  teaser: |-
    A cook for the kitchen.
    Mornings only.
  body: "## What you do\n\nYou cook."
  related: [ref:/news/a]
  elements:
    - {type: text, body: An element below}
`
	site.write("sites/demo/media/logo.svg", `<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`)
	site.write("sites/demo/jobs/cook.yaml", full)
	site.write("sites/demo/jobs/waiter.yaml", "type: opening\ntitle: Waiter\nfields:\n  location: Market 2\n")
	site.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  extensions: [jobs]\n")
	site.write("site-store/blog.yaml", "hosts: [blog.test]\nlanguages: [de]\n")
	site.write("sites/blog/_site.yaml", "type: site\ntitle: blog\nfields:\n  extensions: [jobs]\n")
	site.write("sites/blog/news/a.yaml", "type: article\ntitle: Article A\n")
	site.write("sites/blog/media/logo.svg", `<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`)
	site.write("sites/blog/jobs/cook.yaml", full)
	return site
}

// viewing asks for a page as visitors see it, without direct editing.
func viewing(r *http.Request) { r.AddCookie(&http.Cookie{Name: "camus_edit", Value: "0"}) }

// inOrder reports whether the texts come in body in this order.
func inOrder(body string, texts ...string) bool {
	from := 0
	for _, text := range texts {
		at := strings.Index(body[from:], text)
		if at < 0 {
			return false
		}
		from += at + len(text)
	}
	return true
}

func TestATypeWithoutAViewShowsItsFieldsByTheirKind(t *testing.T) {
	jobs := fieldsEnv(t)
	w := do(jobs.handler("editorial"), "GET", "/jobs/cook", asEditor, viewing)
	body := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, body)
	}
	for _, want := range []string{
		`<dl class="camus-facts"`,
		`>Place</dt><dd style="margin:0">Harbor Street 1</dd>`,
		`>Kind of work</dt><dd style="margin:0">Full-time</dd>`, // the label of the choice
		`<time datetime="2027-03-01">1 March 2027</time>`,
		`<time datetime="2027-04-01T09:00:00`, `1 April 2027, 9 am</time>`,
		`>Hours a week</dt><dd style="margin:0">38.5</dd>`,
		// a range with a bar of where it lies between its bounds
		`>Heat of the kitchen</dt><dd style="margin:0"><span aria-hidden="true" style="`, `width:75%;`, `</span></span>4</dd>`,
		`>Remote</dt><dd style="margin:0">Yes</dd>`,
		`>Skills</dt><dd style="margin:0">Soups, Sauces</dd>`,
		`>Starts at</dt><dd style="margin:0"><time datetime="07:30">7:30 am</time></dd>`,
		`>Days</dt><dd style="margin:0">Monday, Saturday</dd>`, // the labels of the options chosen
		// an e-mail address and a phone number link to writing and calling
		`>Contact</dt><dd style="margin:0"><a href="mailto:jobs@example.org">jobs@example.org</a></dd>`,
		`>Phone</dt><dd style="margin:0"><a href="tel:&#43;493012345">&#43;49 (30) 123-45</a></dd>`,
		// a color with a swatch of it
		`>Apron</dt><dd style="margin:0"><span aria-hidden="true" style="`, `background:#1d5fa8"></span>#1d5fa8</dd>`,
		`href="mailto:jobs@example.org"`, `>How to apply</a>`, // a link as a button with its label
		`alt="A pot on a stove"`, // the image with the description of the page
		"<p class=\"camus-field lead\" style=\"white-space:pre-line;margin:0 0 1.5rem\">A cook for the kitchen.\n" +
			"Mornings only.</p>",
		`<h2>What you do</h2>`,          // running text
		`<h2>Read on</h2>`, `Article A`, // the references as their cards
		`An element below`, // the content elements, as before
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page misses %q:\n%s", want, body)
		}
	}
	// what a visitor has no use for, and the description of the image, is not shown as a field
	for _, unwanted := range []string{"Folder", "/jobs<", "Photo description", "Content elements", "data-camus-"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("the page shows %q:\n%s", unwanted, body)
		}
	}
	// the fields come in the order of the definition, the short values together until another kind comes
	if !inOrder(body, "Place", "Kind of work", "Apply by", "Interviews", "Hours a week", "Remote", "Skills",
		"Starts at", "Days", "Contact", "Phone", "Apron", "How to apply", "A pot on a stove", "A cook for the kitchen", "What you do", "Read on", "An element below") {
		t.Errorf("the fields are not in the order of the definition:\n%s", body)
	}
	if got := strings.Count(body, `<dl class="camus-facts"`); got != 1 {
		t.Errorf("the short values that follow one another are in %d lists of facts, not one", got)
	}

	// a page without most of the fields shows what it has, nothing for the rest
	waiter := do(jobs.handler("editorial"), "GET", "/jobs/waiter", asEditor, viewing).Body.String()
	if !strings.Contains(waiter, "Market 2") || strings.Contains(waiter, "Apply by") ||
		strings.Contains(waiter, "How to apply") || strings.Contains(waiter, "Read on") {
		t.Errorf("an empty field is shown, or the one that is filled is not:\n%s", waiter)
	}
}

func TestTheFieldsOfATypeWithoutAViewAreEditedInThePage(t *testing.T) {
	jobs := fieldsEnv(t)
	body := do(jobs.handler("editorial"), "GET", "/jobs/waiter", asEditor).Body.String()
	for _, want := range []string{
		// the mark is on a <div> in the <dd>, whose role the editor changes (a text box, a button)
		`<dd style="margin:0"><div data-camus-field="fields.location" data-camus-kind="text" ` +
			`data-camus-placeholder="…">Market 2</div></dd>`,
		// an empty field is there while editing, with its label and a placeholder, to be filled in place
		`>Apply by</dt><dd style="margin:0"><div data-camus-field="fields.deadline" data-camus-kind="date" ` +
			`data-camus-placeholder="…"></div></dd>`,
		`data-camus-field="fields.employment" data-camus-kind="select"`,
		`data-camus-field="fields.interview" data-camus-kind="datetime"`,
		`data-camus-field="fields.skills" data-camus-kind="value"`,
		`data-camus-field="fields.remote" data-camus-kind="value"`,
		`data-camus-field="fields.starts" data-camus-kind="value"`,
		`data-camus-field="fields.days" data-camus-kind="value"`,
		`data-camus-field="fields.contact" data-camus-kind="value"`,
		`data-camus-field="fields.phone" data-camus-kind="value"`,
		`data-camus-field="fields.apron" data-camus-kind="value"`,
		`data-camus-field="fields.apply" data-camus-kind="url" data-camus-placeholder="How to apply …"`,
		`data-camus-field="fields.photo" data-camus-kind="image" data-camus-placeholder="Photo …"`,
		`data-camus-field="fields.teaser" data-camus-kind="plain" data-camus-placeholder="Short description …"`,
		`data-camus-field="fields.body" data-camus-kind="blocks" data-camus-placeholder="Description …"`,
		`data-camus-field="fields.related" data-camus-kind="references"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page being edited misses %q:\n%s", want, body)
		}
	}
	// while editing, the button of a link leads nowhere: a click changes its address
	cook := do(jobs.handler("editorial"), "GET", "/jobs/cook", asEditor).Body.String()
	if strings.Contains(cook, `href="mailto:`) || strings.Contains(cook, `href="tel:`) ||
		!strings.Contains(cook, `data-camus-item="fields.related.0"`) {
		t.Errorf("the link leads away while editing, or a reference is not an entry of its list:\n%s", cook)
	}
}

func TestTheFieldsOfATypeWithoutAViewAreShownInTheLanguageOfThePage(t *testing.T) {
	jobs := fieldsEnv(t)
	body := do(jobs.handler("editorial"), "GET", "/jobs/cook", asEditor, viewing, host("blog.test")).Body.String()
	for _, want := range []string{
		`>Ort</dt>`, `>Art der Stelle</dt>`, `>Vollzeit</dd>`, `>Aus der Ferne</dt><dd style="margin:0">Ja</dd>`,
		`>1. März 2027</time>`, `1. April 2027, 09:00 Uhr</time>`, `<time datetime="07:30">07:30 Uhr</time>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the German page misses %q:\n%s", want, body)
		}
	}
}

func TestAThemeChangesTheLookOfAKindOfFieldAndLeavesOutWhatItShowsItself(t *testing.T) {
	jobs := fieldsEnv(t)
	jobs.write("themes/plain/theme.yaml", "title: Plain\nversion: 1.0.0\n")
	jobs.write("themes/plain/templates/default.full.gohtml",
		`<h1>{{.Model.Title}}</h1>{{.Env.Fields .Model "body" "related"}}<main>{{.Model.Fields.body}}</main>`)
	jobs.write("themes/plain/templates/field-facts.gohtml",
		`<ul class="plain-facts">{{range .Facts}}<li>{{.Label}}: {{.Text}}</li>{{end}}</ul>`)
	jobs.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  theme: plain\n  extensions: [jobs]\n")
	body := do(jobs.handler("editorial"), "GET", "/jobs/cook", asEditor, viewing).Body.String()
	for _, want := range []string{
		`<ul class="plain-facts"><li>Place: Harbor Street 1</li>`, // the theme's own template of the facts
		`>How to apply</a>`, // the built-in one of a link, which the theme has none of
		"<main>## What you do",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page misses %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `<dl class="camus-facts"`) || strings.Contains(body, "Read on") ||
		strings.Contains(body, `<h2>What you do</h2>`) {
		t.Errorf("the built-in facts are there, or a field the template leaves out:\n%s", body)
	}
}

func TestATypeWithoutADefinitionShowsItsFieldsByWhatTheyHold(t *testing.T) {
	jobs := newEnv(t)
	jobs.write("sites/demo/loose.yaml", `type: loose
title: Loose
fields:
  body: "## Text\n\nLast of all."
  website: https://example.org
  open: false
  rooms: 3
  teaser: First of all
  list: [one, two]
`)
	body := do(jobs.handler("editorial"), "GET", "/loose", asEditor, viewing).Body.String()
	for _, want := range []string{
		`<p class="camus-field lead"`, `>list</dt><dd style="margin:0">one, two</dd>`,
		`>open</dt><dd style="margin:0">No</dd>`, `>rooms</dt><dd style="margin:0">3</dd>`,
		`href="https://example.org"`, `<h2>Text</h2>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page misses %q:\n%s", want, body)
		}
	}
	if !inOrder(body, "First of all", "list", "open", "rooms", "example.org", "Last of all") {
		t.Errorf("not the short description first and the text last:\n%s", body)
	}
	if regexp.MustCompile(`<dl class="camus-facts"`).FindAllStringIndex(body, -1) == nil {
		t.Errorf("no facts:\n%s", body)
	}
}

// An object shows below its label as a heading, its fields as those of a page are shown (the short values as facts, a
// list in it as a list in an entry), each marked for editing in the page by its path in the object; an object in an
// entry of a list shows below its label in bold. An object without a value is not shown, but while editing.
func TestAnObjectShowsItsFieldsBelowItsLabel(t *testing.T) {
	site := newEnv(t)
	site.write("extensions/clubs/extension.yaml", "title: Clubs\nversion: 1.0.0\ndescription: Clubs.\n")
	site.write("extensions/clubs/types.yaml", `types:
  club:
    title: Club
    fields:
      - {name: name, label: Name, type: text}
      - name: office
        label: Office
        type: object
        fields:
          - {name: street, label: Street, type: text}
          - {name: open, label: Open, type: boolean}
          - {name: hours, label: Opening hours, type: text, when: {open: true}}
          - {name: rooms, label: Rooms, type: list, fields: [{name: name, label: Room, type: text}]}
      - name: teams
        label: Teams
        type: list
        fields:
          - {name: name, label: Team, type: text}
          - {name: coach, label: Coach, type: object, fields: [{name: mail, label: Mail, type: email}]}
`)
	site.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  extensions: [clubs]\n")
	site.write("sites/demo/club.yaml", `type: club
title: Club
fields:
  name: Lindenhain Club
  office:
    street: 12 Linden Road
    open: false
    hours: Tuesdays
    rooms: [{id: hall1, name: Great hall}]
  teams:
    - {id: team1, name: Juniors, coach: {mail: coach@example.org}}
`)
	site.write("sites/demo/empty.yaml", "type: club\ntitle: Empty\nfields:\n  name: Empty Club\n  office: {street: \"\"}\n")
	body := do(site.handler("editorial"), "GET", "/club", asEditor, viewing).Body.String()
	for _, want := range []string{
		`<section class="camus-field camus-object"`, `<h2>Office</h2>`,
		`>Street</dt><dd style="margin:0">12 Linden Road</dd>`, `>Open</dt><dd style="margin:0">No</dd>`,
		`<span style="font-weight:600">Rooms</span>`, `Great hall`, // the list in the object, in lines
		`<span style="font-weight:600">Coach</span>`, `href="mailto:coach@example.org"`, // the object in an entry
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page misses %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Tuesdays") || !inOrder(body, "Lindenhain Club", "Office", "Street", "Rooms", "Teams") {
		t.Errorf("the hours of an office that is not open are not shown, the fields in their order:\n%s", body)
	}
	if empty := do(site.handler("editorial"), "GET", "/empty", asEditor, viewing).Body.String(); strings.Contains(
		empty, "Office") {
		t.Errorf("an object without a value is shown:\n%s", empty)
	}

	edited := do(site.handler("editorial"), "GET", "/empty", asEditor).Body.String()
	for _, want := range []string{
		`<h2>Office</h2>`,
		`>Street</dt><dd style="margin:0"><div data-camus-field="fields.office.street" data-camus-kind="text" ` +
			`data-camus-placeholder="…"></div></dd>`,
		`data-camus-field="fields.office.rooms" data-camus-kind="list"`,
	} {
		if !strings.Contains(edited, want) {
			t.Errorf("while editing, the page misses %q:\n%s", want, edited)
		}
	}
	if strings.Contains(edited, `data-camus-field="fields.office"`) {
		t.Error("the object carries no mark of its own: its fields do")
	}
}
