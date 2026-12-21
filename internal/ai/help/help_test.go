package help

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus"
	"github.com/camus-cms/camus/plugin"
)

// The questions find the sections of the handbook that answer them, among the first four (a question gets six).
func TestAQuestionFindsTheSectionsThatAnswerIt(t *testing.T) {
	for lang, cases := range map[string]map[string]string{
		"de": {
			"Wie lege ich eine neue Seite an?":                      "Eine neue Seite anlegen",
			"Wie setze ich den Fokuspunkt?":                         "Fokuspunkt",
			"Warum sehe ich meine Änderung nicht auf der Website?":  "Häufige Fragen",
			"Wie übersetze ich eine Seite ins Englische?":           "Eine Seite übersetzen",
			"Veröffentlichen wurde abgelehnt: ein kaputter Verweis": "Was das Veröffentlichen prüft",
			"Wie mache ich Text fett?":                              "Fließtext formatieren",
			"Wo finde ich meine Entwürfe?":                          "Entwurf, Speichern, Verwerfen",
			"Wie kann ich ein gelöschtes Bild zurückholen?":         "Gelöschtes zurückholen",
			"Wie funktioniert die Freigabe?":                        "Die Vier-Augen-Freigabe",
			"Kann ich ein Bild zuschneiden?":                        "Der Bildeditor",
			"Wie füge ich Spalten ein?":                             "Inhaltselemente",
		},
		"en": {
			"How do I create a new page?":   "Creating a page",
			"How do I set the focal point?": "Focal point",
			"Why can't I publish?":          "What publishing checks",
			"How do I translate a page?":    "Translating a page",
			"How do I make text bold?":      "Formatting running text",
			"Can I crop an image?":          "The image editor",
		},
	} {
		index := New(Source{Markdown: camus.Handbook(lang)})
		for question, want := range cases {
			var titles []string
			for _, section := range index.Search(question, 4, 1<<20) {
				titles = append(titles, section.Title)
			}
			if !strings.Contains(strings.Join(titles, " | "), want) {
				t.Errorf("%s %q: %v, want %q", lang, question, titles, want)
			}
		}
	}
}

// The search reads the first thousand characters of a question, as it reads 500 of each earlier one: each word of a
// query is matched against the words of every section, and a question of 20,000 words took four seconds.
func TestTheSearchReadsAThousandCharactersOfAQuestion(t *testing.T) {
	var question strings.Builder
	question.WriteString("How do I create a new page? ")
	for i := range 20_000 {
		fmt.Fprintf(&question, "word%dx ", i)
	}
	query := Query(Question{Text: question.String(), History: []Turn{{Role: plugin.AIRoleUser, Text: "Hello"}}})
	if !strings.HasPrefix(query, "How do I create a new page?") || !strings.HasSuffix(query, "… Hello") ||
		len([]rune(query)) > 1010 {
		t.Errorf("the query: %d characters, %.60s", len([]rune(query)), query)
	}
	index := New(Source{Markdown: camus.Handbook("en")})
	began := time.Now()
	sections := index.Search(query, 4, 1<<20)
	if took := time.Since(began); took > 3*time.Second { // 30 ms, half a second with the race detector
		t.Errorf("the search took %v", took)
	}
	var titles []string
	for _, section := range sections {
		titles = append(titles, section.Title)
	}
	if !strings.Contains(strings.Join(titles, " | "), "Creating a page") {
		t.Errorf("the sections: %v", titles)
	}
}

func TestTheSectionsOfAHandbook(t *testing.T) {
	index := New(Source{Markdown: "# Handbook\n\nIntro.\n\n## Contents\n\n1. …\n\n## 1. Pages\n\n### Creating a page\n\nClick **New page**.\n\n" +
		"## 2. Media\n\nThe media view.\n"})
	var titles []string
	for _, section := range index.sections {
		titles = append(titles, section.Title+"#"+section.Anchor)
	}
	if strings.Join(titles, ", ") != "1. Pages › Creating a page#creating-a-page, 2. Media#2-media" {
		t.Errorf("sections: %v", titles)
	}
	if got := index.Search("new page", 5, 10); len(got) != 1 || !strings.HasPrefix(got[0].Text, "### Creating a page") {
		t.Errorf("search: %+v", got)
	}
	if got := index.Search("the of and", 5, 1000); len(got) != 0 {
		t.Errorf("stop words find nothing: %+v", got)
	}
	if Anchor("8. Medien › Fokuspunkt") != "8-medien--fokuspunkt" || Anchor("Was eine Übersetzung teilt") != "was-eine-übersetzung-teilt" {
		t.Error("anchors")
	}
}

// A screenshot of the handbook is no part of a section: an answer that took it over would show an image the editorial
// UI does not have.
func TestASectionLeavesOutTheScreenshots(t *testing.T) {
	index := New(Source{Markdown: "# Handbook\n\n## 1. Pages\n\n### The editor\n\nThe form on the left.\n\n" +
		"![The editor of an article, with its form](images/en/editor.webp)\n\nThe preview on the right.\n"})
	got := index.Search("editor form preview", 5, 1000)
	if len(got) != 1 {
		t.Fatalf("sections found: %+v", got)
	}
	if strings.Contains(got[0].Text, "images/") || !strings.Contains(got[0].Text, "The preview on the right.") {
		t.Errorf("section: %q", got[0].Text)
	}
}

func TestTheRequestOfAQuestion(t *testing.T) {
	index := New(Source{Markdown: camus.Handbook("de")})
	question := Question{
		Text:    "Und wie lösche ich sie wieder?",
		History: []Turn{{Role: "user", Text: "Wie lege ich eine Seite an?"}, {Role: "assistant", Text: "Mit **Neue Seite**."}},
		Lang:    "de",
		Where: Where{
			View: "edit", Site: "blog", Path: "/sites/blog/posts/a.yaml", Type: "article",
			Problems: []string{"Veröffentlichen abgelehnt: kaputter Verweis"},
		},
	}
	if query := Query(question); !strings.Contains(query, "lösche") || !strings.Contains(query, "lege ich eine Seite an") {
		t.Errorf("query: %q", query)
	}
	// a message that says little takes the questions before it along, as far as they say enough
	short := Question{Text: "Ja", History: []Turn{
		{Role: "user", Text: "Erstelle einen Arbeitskreis Social Media"},
		{Role: "assistant", Text: "Welche Farbe?"},
		{Role: "user", Text: "Such du aus"},
		{Role: "assistant", Text: "Gern."},
	}}
	if query := Query(short); query != "Ja Such du aus Erstelle einen Arbeitskreis Social Media" {
		t.Errorf("query of a short message: %q", query)
	}
	messages := Messages(question, index.Search(Query(question), 6, 9000))
	system := messages[0].Parts[0].Text
	for _, want := range []string{
		"Answer in German", "**Neue Seite**", "the area edit, the page or folder /sites/blog/posts/a.yaml (of the type article), of the site blog",
		"- Veröffentlichen abgelehnt: kaputter Verweis", "### Löschen",
	} {
		if !strings.Contains(system, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	if len(messages) != 4 || messages[1].Role != plugin.AIRoleUser || messages[2].Role != plugin.AIRoleAssistant ||
		messages[3].Parts[0].Text != question.Text {
		t.Errorf("the conversation: %+v", messages[1:])
	}
}

// A question about a general term of the field ("What does CMS mean?"), which the documents of Camus do not explain,
// Merope answers from what she knows, the editors and the administrators alike; what Camus does stays bound to the
// documents, and a question of another field she does not answer.
func TestMeropeExplainsAGeneralTermFromWhatSheKnows(t *testing.T) {
	// what each scope keeps bound to the documents
	bound := map[string]string{
		Editing:    "What Camus does and how (its areas, buttons, fields, types and features) you take from those alone",
		Operations: "you take from the sections alone",
	}
	for scope, camusOwn := range bound {
		question := Question{Text: "What does CMS mean?", Lang: "en", Scope: scope}
		system := Messages(question, nil)[0].Parts[0].Text
		for _, want := range []string{
			camusOwn, "Never invent a",
			"that is not Camus's own you may explain from what you know",
			"what Camus has to do with it where the sections say so",
			"A question that has nothing to do with that field or with Camus you do not answer",
		} {
			if !strings.Contains(system, want) {
				t.Errorf("the instructions of %s lack %q:\n%s", scope, want, system)
			}
		}
		if strings.Contains(system, "and nothing else") {
			t.Errorf("the instructions of %s still answer from the documents alone:\n%s", scope, system)
		}
	}
}

// A long section is cut between its paragraphs, never inside a code block, and a piece is titled by the bold words it
// begins with; a "## " in a code block is no heading.
func TestALongSectionIsCutIntoPieces(t *testing.T) {
	long := strings.Repeat("A sentence about releases. ", 60)
	markdown := "## Concepts\n\n**Themes** are directories. " + long + "\n\n**Media.** " + long + "\n\n```yaml\n## no heading\nquota: 5GB\n```\n\n" +
		"**Quota:** " + long
	index := New(Source{Name: "README", Markdown: markdown, Weight: 2})
	var titles []string
	for _, section := range index.sections {
		titles = append(titles, section.Title)
		if len(section.Text) > maxChunk+200 {
			t.Errorf("%s has %d characters", section.Title, len(section.Text))
		}
		if !strings.HasPrefix(section.Text, "## Concepts\n\n") {
			t.Errorf("%s does not begin with its heading", section.Title)
		}
		if strings.Contains(section.Text, "```yaml") != strings.Contains(section.Text, "quota: 5GB\n```") {
			t.Errorf("%s cuts the code block", section.Title)
		}
	}
	if strings.Join(titles, " | ") != "README › Concepts | README › Concepts › Media | README › Concepts › Quota" {
		t.Errorf("titles: %q", titles)
	}
	if got := index.Search("How do I set the quota?", 1, 10000); len(got) != 1 || got[0].Title != "README › Concepts › Quota" {
		t.Errorf("search: %+v", got)
	}

	other := New(Source{Name: "A", Markdown: "## Media\n\nUpload media.\n"},
		Source{Name: "B", Markdown: "## Media\n\nUpload media.\n", Weight: 2})
	if got := other.Search("Media", 2, 10000); len(got) != 2 || got[0].Title != "B › Media" {
		t.Errorf("the weight of a document: %+v", got)
	}
}

func TestTheLanguageOfAQuestion(t *testing.T) {
	for text, want := range map[string]string{
		"Wie schalte ich die Vier-Augen-Freigabe ein?": "de",
		"How do I switch on the four-eyes approval?":   "en",
		"Fokuspunkt":           "xx",
		"Wo ist mein Entwurf?": "de",
		"Where is my draft?":   "en",
		"Übersetzen":           "de",
	} {
		if got := Language(text, "xx"); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}

// A question that names a type of the site looks in the handbook for what it says about types (and folders, where the
// pages of the type are the index pages of folders) instead of for the name, which matches only by chance there.
func TestAQuestionAboutATypeOfTheSite(t *testing.T) {
	types := []Type{{Title: "Arbeitskreis", Folders: true}, {Title: "Teammitglied"}}
	terms := HandbookTerms("Wie kann ich einen neuen Arbeitskreis erstellen?", "de", types)
	if terms["arbeitskrei"] != 0 || terms["typ"] != 1 || terms["ordn"] != 1 || terms["neue"] != 1 {
		t.Errorf("terms: %v", terms)
	}
	if terms := HandbookTerms("How do I add a team member?", "en", types); terms["folder"] != 0 || terms["type"] != 0 {
		t.Errorf("a question that names no type: %v", terms)
	}
	if terms := HandbookTerms("Wie lege ich ein Teammitglied an?", "de", types); terms["ordn"] != 0 || terms["typ"] != 1 {
		t.Errorf("a type whose pages lie in a folder: %v", terms)
	}
	var titles []string
	for _, section := range New(Source{Markdown: camus.Handbook("de")}).SearchTerms(terms, 6, 9000) {
		titles = append(titles, section.Title)
	}
	if found := strings.Join(titles, " | "); !strings.Contains(found, "Eine neue Seite anlegen") ||
		strings.Contains(found, "Gelöschtes zurückholen") {
		t.Errorf("sections: %s", found)
	}
}

// The pages of a site are found by their texts; a long one is cut into pieces, each beginning with its head.
func TestThePagesOfASite(t *testing.T) {
	index := Pages(
		Page{
			Path: "/sites/k/kontakt.yaml", Title: "Kontakt (/kontakt)", Head: "Page /kontakt, of the type Seite: Kontakt",
			Text: "Text: Den Vorstand erreichen Sie unter vorstand@example.org.",
		},
		Page{
			Path: "/sites/k/chronik.yaml", Title: "Chronik (/chronik)", Head: "Page /chronik, of the type Seite: Chronik",
			Text: strings.Repeat("Ein Jahr mit vielen Konzerten.\n\n", 200),
		},
	)
	got := index.Search("Wie erreiche ich den Vorstand?", 3, 5000)
	if len(got) == 0 || got[0].Path != "/sites/k/kontakt.yaml" || got[0].Title != "Kontakt (/kontakt)" {
		t.Fatalf("search: %+v", got)
	}
	pieces := 0
	for _, section := range index.sections {
		if section.Path == "/sites/k/chronik.yaml" {
			pieces++
			if !strings.HasPrefix(section.Text, "Page /chronik, of the type Seite: Chronik\n\n") {
				t.Errorf("a piece without its head: %.80q", section.Text)
			}
		}
	}
	if pieces < 2 {
		t.Errorf("the long page in %d pieces", pieces)
	}
}

// What a question is told about the site: its map, and the pages that fit it, with how to make a folder of a type.
func TestTheRequestKnowsTheSite(t *testing.T) {
	question := Question{Text: "Wie erreiche ich den Vorstand?", Lang: "de", Site: &Site{
		Map:   "The site k, in German.\n\nIts folders and pages (address — type: title):\n/ — Startseite: K",
		Pages: []Section{{Title: "Kontakt (/kontakt)", Text: "Page /kontakt, of the type Seite: Kontakt\n\nvorstand@example.org"}},
	}}
	system := Messages(question, nil)[0].Parts[0].Text
	for _, want := range []string{
		"what is said below about the site they work on", "made with **Neuer Ordner**", "**Neue Seite** with that type and the **Dateiname** `index`",
		"About the site:\nThe site k, in German.", "Pages of the site that fit the question:\n\nPage /kontakt",
	} {
		if !strings.Contains(system, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	question.Site, question.Lang = nil, "en"
	if system := Messages(question, nil)[0].Parts[0].Text; strings.Contains(system, "About the site") ||
		strings.Contains(system, "Pages of the site") {
		t.Errorf("without the site: %s", system)
	}
}

// Where the assistant works with the tools, the request is told how the site is laid out, but not its pages: the model
// lists, searches and reads them itself.
func TestTheRequestWithToolsLeavesThePagesToThem(t *testing.T) {
	question := Question{Text: "Which working groups are there?", Lang: "en",
		Site:  &Site{Map: "The site k, in English.\n\nIts menu (the navigation):\n- Groups → /groups"},
		Tools: &Tools{Site: "k", Root: "/sites/k"},
	}
	system := Messages(question, nil)[0].Parts[0].Text
	for _, want := range []string{"About the site:\nThe site k, in English.", "- Groups → /groups",
		"not its folders and pages: list_pages, search and read_page tell you those",
		// a picture it draws as an SVG, and uploads as text
		"you can draw yourself as an SVG", "upload_file (its text in text, what it shows in meta.alt)",
		"A photo or a painting you cannot make"} {
		if !strings.Contains(system, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	for _, unwanted := range []string{"Pages of the site that fit the question", "The pages of the site below"} {
		if strings.Contains(system, unwanted) {
			t.Errorf("the instructions hold %q", unwanted)
		}
	}
}
