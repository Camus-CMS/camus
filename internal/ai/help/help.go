// Package help is the help assistant of the editorial UI: it answers the questions of editors about working with
// Camus from the editorial handbook, and those of administrators about running and extending it from the README and
// the other documents of Camus as well (see camus.Handbook and camus.Guides). The documents are far too long to go
// with every question (a model on a machine of one's own would need minutes to read them), so a question gets the
// parts of them that fit it best, found by their words (BM25), and is told where the editor is in the UI and what it
// said last. Where the site the editor works on asks for it (ai.Help), the question is told about the site as well:
// how it is laid out (its types, folders and menu) and the pages of it that fit the question, found the same way (see
// Site and Pages). Where the site asks for it (ai.Tools), the assistant works with the tools of the MCP server of the
// editorial server on the site: it reads and searches it, and changes it when the editor tells it to (see Tools).
//
// The help assistant is called Merope, after the wife of Sisyphus, whose stone is the logo of Camus: one of the
// Pleiades, the sister who, as Ovid tells it, hides from view; a helper who keeps in the background until asked. The
// instructions give the model the name (see Messages).
package help

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/plugin"
)

// Section is a part of a document: what is under a heading of the second or third level, up to the next one, or a
// piece of it where that is long (see maxChunk).
type Section struct {
	// Title is its heading after that of its chapter, behind the name of its document where it has one, and the bold
	// words its piece begins with: "README › Konzepte › Medien".
	Title  string `json:"title"`
	Anchor string `json:"anchor,omitempty"` // the anchor of its heading in the document ("fokuspunkt")
	// Path is the file of the page of a site it is (see Pages), which the UI opens it by; "" for a section of a
	// document of Camus, and for a page that the UI opens otherwise (the settings of a site).
	Path string `json:"path,omitempty"`
	Text string `json:"-"` // the heading, then the text

	terms  map[string]float64 // its words, those of its headings counting more
	length float64
	weight float64 // that of its document (see Source.Weight)
}

// Source is a document an Index is made of: its name ("" for none), its Markdown, and how much a match in it counts
// against one in the others (0 counts as 1): a document on setting Camus up answers more questions of administrators
// than one that describes plans.
type Source struct {
	Name     string
	Markdown string
	Weight   float64
}

// Index finds the sections of documents that fit a question.
type Index struct {
	sections []Section
	avg      float64 // the average length of a section, in words
}

var heading = regexp.MustCompile(`^(#{2,3}) (.+)$`)

// contents are the headings of a table of contents: it fits every question and answers none.
var contents = map[string]bool{"inhalt": true, "contents": true}

// maxChunk is about how long a section may be, in characters: a longer one (a chapter without headings of its own, a
// long table) is cut into pieces, between its paragraphs where it can.
const maxChunk = 2600

// New splits documents (Markdown) into their sections.
func New(sources ...Source) *Index {
	x := &Index{}
	for _, source := range sources {
		x.add(source)
	}
	x.average()
	return x
}

// Page is a page of a site for an index of its pages (see Pages).
type Page struct {
	Path  string // its file, which the UI opens it by ("" for none, see Section.Path)
	Title string // what the sources of an answer call it: "Musik (/programm/musik)"
	Head  string // what it is, the first line of its text: "Page /programm/musik, of the type Arbeitskreis: Musik"
	Text  string // what it says
}

// Pages makes an index of the pages of a site: a section for each, or pieces of it where it is long, each beginning
// with the head of its page.
func Pages(pages ...Page) *Index {
	x := &Index{}
	for _, page := range pages {
		x.addPieces(page.Title, "", page.Path, page.Head, page.Text, 1)
	}
	x.average()
	return x
}

func (x *Index) average() {
	x.avg = 0
	for _, section := range x.sections {
		x.avg += section.length
	}
	if len(x.sections) > 0 {
		x.avg /= float64(len(x.sections))
	}
}

// picture is a line that only shows an image, as the handbook shows its screenshots: a section leaves it out, for its
// description says what the text around it says already, and an answer that took it over would show an image the
// editorial UI does not have.
var picture = regexp.MustCompile(`^\s*!\[[^\]]*\]\([^)]*\)\s*$`)

// add adds the sections of a document: line by line, so that a "## " inside a code block is no heading.
func (x *Index) add(source Source) {
	var title, anchor, head, chapter string
	var body []string
	fenced := false
	flush := func() {
		if title != "" && !contents[strings.ToLower(anchor)] {
			x.addSection(source, title, anchor, head, strings.TrimSpace(strings.Join(body, "\n")))
		}
		body = nil
	}
	for _, line := range strings.Split(source.Markdown, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
		}
		if picture.MatchString(line) && !fenced {
			continue
		}
		if m := heading.FindStringSubmatch(line); m != nil && !fenced {
			flush()
			level, text := m[1], strings.TrimSpace(m[2])
			if level == "##" {
				chapter = text
			}
			title, anchor, head = text, Anchor(text), line
			if level == "###" && chapter != "" {
				title = chapter + " › " + text
			}
			continue
		}
		body = append(body, line)
	}
	flush()
}

// lead is the bold words a paragraph begins with ("**Medien.**", "* **Notfall:**"): what the piece of a long section
// that begins with it is about.
var lead = regexp.MustCompile(`(?m)^\s*(?:[*-] )?\*\*([^*]{2,60}?)[.:]?\*\*`)

func (x *Index) addSection(source Source, title, anchor, head, body string) {
	if body == "" {
		return // a chapter whose text is all in its sections
	}
	if source.Name != "" {
		title = source.Name + " › " + title
	}
	x.addPieces(title, anchor, "", head, body, source.Weight)
}

// addPieces adds a section, cut into pieces where it is long (see maxChunk); each piece begins with its head.
func (x *Index) addPieces(title, anchor, file, head, body string, weight float64) {
	if weight <= 0 {
		weight = 1
	}
	for i, piece := range chunks(body, maxChunk) {
		section := Section{Title: title, Anchor: anchor, Path: file, Text: head + "\n\n" + piece, weight: weight}
		leads := lead.FindAllStringSubmatch(piece, -1)
		switch {
		case i > 0 && len(leads) > 0:
			section.Title = title + " › " + strings.TrimSpace(leads[0][1])
		case i > 0:
			section.Title = fmt.Sprintf("%s (%d)", title, i+1)
		}
		section.terms = map[string]float64{}
		for _, word := range words(section.Text) {
			section.terms[word]++
			section.length++
		}
		// what the section is about: its headings, and the bold words its paragraphs begin with
		about := section.Title
		for _, m := range leads {
			about += " " + m[1]
		}
		for _, word := range words(about) {
			section.terms[word] += 3
		}
		x.sections = append(x.sections, section)
	}
}

// chunks cuts a text into pieces of about size characters: between paragraphs (never inside a code block), a
// paragraph that is longer between its lines, a line that is longer between its sentences.
func chunks(text string, size int) []string {
	var paragraphs []string
	var current []string
	fenced := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
		}
		if strings.TrimSpace(line) == "" && !fenced {
			if len(current) > 0 {
				paragraphs = append(paragraphs, strings.Join(current, "\n"))
			}
			current = nil
			continue
		}
		current = append(current, line)
	}
	if len(current) > 0 {
		paragraphs = append(paragraphs, strings.Join(current, "\n"))
	}
	var out []string
	piece := ""
	add := func(part, sep string) {
		if piece != "" && len(piece)+len(sep)+len(part) > size {
			out, piece = append(out, piece), ""
		}
		if piece != "" {
			piece += sep
		}
		piece += part
	}
	for _, paragraph := range paragraphs {
		if len(paragraph) <= size {
			add(paragraph, "\n\n")
			continue
		}
		for _, line := range strings.Split(paragraph, "\n") {
			if len(line) <= size {
				add(line, "\n")
				continue
			}
			for _, sentence := range strings.SplitAfter(line, ". ") {
				add(sentence, "")
			}
		}
	}
	if piece != "" {
		out = append(out, piece)
	}
	return out
}

// Anchor is the anchor a heading gets in a rendered Markdown file (as GitHub makes them): lower case, without
// punctuation, spaces as hyphens.
func Anchor(title string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
			out.WriteRune(r)
		case r == ' ':
			out.WriteByte('-')
		}
	}
	return out.String()
}

// stopWords are words too common to tell sections apart.
var stopWords = map[string]bool{}

func init() {
	for _, word := range strings.Fields(`der die das den dem des ein eine einen einem einer eines und oder aber
		nicht kein keine ich du er sie es wir ihr mich mir dich dir sich mein dein sein ihr unser euer ist sind bin
		dessen deren diese dieser dieses diesem diesen seine seinen seinem seiner ihre ihren ihrem ihrer
		bist war waren wird werden wurde kann können muss müssen darf soll will wie was wer wo wann warum wozu womit
		woher wohin ob dass
		zu zum zur im in am an auf aus bei mit nach von vor für über unter um durch als auch noch schon nur so da dann
		denn wenn hier dort man mal etwas alle alles jede jeder jedes the a an and or but not no i you he she it we they
		me my your its our their is are am was were be been will would can could must may should do does did how what
		who where when why which that this these those to of in on at by for with from as also only so then if there
		here all any each every
		geht gehen mache machen macht erstelle erstellen erstellt tun finde findet finden gibt lässt lassen sehe sieht
		sehen funktioniert funktionieren klappt brauche bitte lege legen stelle stellen richte richten aktiviere
		aktivieren betreibe betreiben schalte schalten setze setzen ändere ändern nutze nutzen benutze benutzen verwende
		verwenden work works make makes find get use using please set up switch turn them him his her hers ours yours
		ja nein ok okay yes yeah danke thanks gut good genau gern gerne klar passt sure`) {
		stopWords[word] = true
	}
}

// words are the words of a text as the index compares them: in lower case, without stop words, their endings cut
// off (see stem).
func words(text string) []string {
	var out []string
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len([]rune(word)) < 2 || stopWords[word] {
			continue
		}
		out = append(out, stem(word))
	}
	return out
}

// endings are what stem cuts off a word, the longest first: plurals and inflections of German and English, so that
// "Seiten" finds "Seite" and "images" finds "image".
var endings = []string{"ungen", "ung", "ern", "en", "er", "es", "em", "e", "n", "s", "ing", "ed"}

func stem(word string) string {
	for _, end := range endings {
		if len(word)-len(end) >= 4 && strings.HasSuffix(word, end) {
			return word[:len(word)-len(end)]
		}
	}
	return word
}

// BM25 weights a match by how often a section has the word (saturation) and how long the section is (lengthWeight).
const saturation, lengthWeight = 1.2, 0.75

// match says how well a word of a section answers a word of a question: 1 for the same word, less for a word of
// the question that starts or ends a longer one ("beschreib" in "bildbeschreib"), 0 for none. Words of five letters
// and more only, so that short ones do not match everything.
func match(query, term string) float64 {
	switch {
	case query == term:
		return 1
	case len([]rune(query)) >= 5 && (strings.HasPrefix(term, query) || strings.HasSuffix(term, query)):
		return 0.7
	case len([]rune(term)) >= 5 && strings.HasPrefix(query, term):
		return 0.7
	}
	return 0
}

// queryWeights are the words of a query (see words), each with how much it counts: a word that is written with a
// capital letter though it does not begin a sentence counts twice. In German that is a noun, what a question is about
// ("Wie lege ich ein eigenes Theme an?"), rather than the verb around it; in English a name.
func queryWeights(query string) Terms {
	out := Terms{}
	start := true
	for _, token := range strings.FieldsFunc(query, func(r rune) bool { return unicode.IsSpace(r) }) {
		first, _ := utf8.DecodeRuneInString(strings.TrimLeft(token, `"'„“(`))
		weight := 1.0
		if unicode.IsUpper(first) && !start {
			weight = 2
		}
		for _, word := range words(token) {
			out[word] = max(out[word], weight)
		}
		start = strings.ContainsAny(token[len(token)-1:], ".?!:")
	}
	return out
}

// Terms are the words a search looks for (see words), each with how much it counts.
type Terms map[string]float64

// Search returns the sections that fit the query best, the best first: at most most, and no more than about budget
// characters together (the first always).
func (x *Index) Search(query string, most, budget int) []Section {
	return x.SearchTerms(queryWeights(query), most, budget)
}

// SearchTerms is Search for the terms of a query.
func (x *Index) SearchTerms(weights Terms, most, budget int) []Section {
	queryWords := make([]string, 0, len(weights))
	for word := range weights {
		queryWords = append(queryWords, word)
	}
	slices.Sort(queryWords)
	scores := make([]float64, len(x.sections))
	for _, queryWord := range queryWords {
		frequencies := make([]float64, len(x.sections))
		having := 0.0
		for i, section := range x.sections {
			for term, count := range section.terms {
				if weight := match(queryWord, term); weight > 0 {
					frequencies[i] += weight * count
				}
			}
			if frequencies[i] > 0 {
				having++
			}
		}
		if having == 0 {
			continue
		}
		idf := math.Log(1 + (float64(len(x.sections))-having+0.5)/(having+0.5))
		for i, f := range frequencies {
			if f > 0 {
				norm := f * (saturation + 1) / (f + saturation*(1-lengthWeight+lengthWeight*x.sections[i].length/x.avg))
				scores[i] += weights[queryWord] * x.sections[i].weight * idf * norm
			}
		}
	}
	order := make([]int, 0, len(x.sections))
	for i, score := range scores {
		if score > 0 {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return scores[order[i]] > scores[order[j]] })
	var out []Section
	size := 0
	for _, i := range order {
		section := x.sections[i]
		if len(out) == most || len(out) > 0 && size+len(section.Text) > budget {
			break
		}
		out = append(out, section)
		size += len(section.Text)
	}
	return out
}

// Language tells the language of a question, German or English, by its common words (and its letters): "de" or "en",
// or fallback when it does not tell (a question of a word or two, a name).
func Language(text, fallback string) string {
	german, english := 0, 0
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		switch {
		case germanWords[word] || strings.ContainsAny(word, "äöüß"):
			german++
		case englishWords[word]:
			english++
		}
	}
	switch {
	case german > english:
		return "de"
	case english > german:
		return "en"
	}
	return fallback
}

var germanWords, englishWords = map[string]bool{}, map[string]bool{}

func init() {
	for _, word := range strings.Fields(`der die das den dem des ein eine einen einem und oder nicht ich du wir ist sind
		wie was wo warum wann wer kann muss mit für auf von zu im ins auch noch schon mein meine deine sich dass oder
		gibt geht lege stelle richte schalte`) {
		germanWords[word] = true
	}
	for _, word := range strings.Fields(`the a an and or not i you we is are how what where why when who can must with
		for on of to in into also my your do does did there it this that which set up switch turn`) {
		englishWords[word] = true
	}
}

// Turn is something one side said earlier in the conversation.
type Turn struct {
	Role string `json:"role"` // user | assistant
	Text string `json:"text"`
}

// Where is where the editor is in the UI, and what it said to them last.
type Where struct {
	View string `json:"view"` // the area: edit, content, media, changes, …
	Site string `json:"site"`
	Path string `json:"path"` // the page or folder that is open
	Type string `json:"type"` // the type of the page
	// Problems are the messages of the UI the editor saw last (an error, a refused publish).
	Problems []string `json:"problems"`
}

// Question is a question of an editor, with what was said before and where they are.
type Question struct {
	Text    string
	History []Turn // oldest first
	Lang    string // the language of the UI, which the answer is in
	Where   Where
	Scope   string // what it is about: Editing (the default) or Operations
	// Site is what the question is told about the site the editor works on; nil where the site does not ask for that
	// (ai.Help).
	Site *Site
	// Creates: the assistant makes pages of the site when the editor tells it to (ai.Create, see Instruction).
	Creates bool
	// Tools: the assistant works with the tools of the MCP server on the site (ai.Tools); nil where it does not.
	Tools *Tools
}

// Tools is what the instructions say of the tools the assistant works with: the site they are bound to, the folder of
// its files, and the instructions of the MCP server, how Camus keeps its content.
type Tools struct {
	Site, Root, Instructions string
}

// Site is what a question is told about the site the editor works on: how it is laid out, and the pages of it that fit
// the question.
type Site struct {
	// Map describes the site in words: the types its theme and extensions bring, its folders and pages, its menu; where
	// the assistant works with the tools (Question.Tools), without the folders and pages, which they list.
	Map   string
	Pages []Section // of an index of its pages (see Pages); none with the tools, which read them
}

// Type is a type of page that a theme or an extension brings to a site, for HandbookTerms: its title as the UI shows
// it, and whether its pages are the index pages of folders (a working group, whose folder holds its events).
type Type struct {
	Title   string
	Folders bool
}

// handbookWords are what the handbook calls a type of page and a folder, by language.
var handbookWords = map[string]struct{ typ, folder string }{"de": {"Typ", "Ordner"}, "en": {"type", "folder"}}

// HandbookTerms are the terms a question in a language looks for in the handbook on a site whose theme or extensions
// bring types of their own. The words that name such a type ("Arbeitskreis") are left out: the handbook describes no
// such type, and they match only by chance (an "Arbeitskreis" is no "Arbeit"). What the handbook calls such a thing
// takes their place: a type of page, and a folder where its pages are the index pages of folders.
func HandbookTerms(query, lang string, types []Type) Terms {
	terms := queryWeights(query)
	named := map[string]bool{}
	folders := false
	for _, typ := range types {
		titleWords := words(typ.Title)
		if slices.ContainsFunc(titleWords, func(word string) bool { return terms[word] > 0 }) {
			for _, word := range titleWords {
				named[word] = true
			}
			folders = folders || typ.Folders
		}
	}
	if len(named) == 0 {
		return terms
	}
	for word := range terms {
		for title := range named {
			if match(title, word) > 0 || match(word, title) > 0 {
				delete(terms, word)
			}
		}
	}
	called := handbookWords[lang]
	if called.typ == "" {
		called = handbookWords["en"]
	}
	also := called.typ
	if folders {
		also += " " + called.folder
	}
	for _, word := range words(also) {
		terms[word] = max(terms[word], 1)
	}
	return terms
}

// The scopes of a question: working in the editorial UI, from the handbook, or running and extending Camus, from all
// its documents (for administrators).
const (
	Editing    = "editing"
	Operations = "operations"
)

// Limits of what goes into a request.
const (
	maxTurns    = 8    // earlier turns
	maxTurn     = 4000 // characters of one
	maxProblems = 5
	maxProblem  = 400
)

// generalTerms is the rule for a question about a term that is not Camus's own, of the field the editors or the
// administrators work in: the documents of Camus explain its own words, not what a CMS is, and an answer that only
// says the handbook does not know helps nobody. What Camus does stays bound to the documents, and a question of
// another field is no question for the help of Camus.
func generalTerms(field string) string {
	return "- A general term " + field + " that is not Camus's own you may explain from what you know, in a sentence " +
		"or two, and add what Camus has to do with it where the sections say so. A question that has nothing to " +
		"do with that field or with Camus you do not answer: say what you help with.\n"
}

// Messages are the request of a question: the instructions with the sections of the handbook, the conversation so far
// and the question.
func Messages(question Question, sections []Section) []plugin.AIMessage {
	var prompt strings.Builder
	example, newFolder, fileName := "New page", "New folder", "File name"
	command := "Create a page about our summer party"
	if question.Lang == "de" {
		example, newFolder, fileName, command = "Neue Seite", "Neuer Ordner", "Dateiname",
			"Erstelle eine Seite über unser Sommerfest"
	}
	if question.Scope == Operations {
		fmt.Fprintf(&prompt, "You are Merope, the help assistant of Camus, a content management system, for its "+
			"administrators: you answer their questions about setting it up, running and extending it, from the "+
			"sections of its documentation below (the README, the editorial handbook and the other documents).\n"+
			"- Answer in %s, to the point: what to do, with the configuration (YAML), commands or addresses as the "+
			"documentation writes them, in code blocks.\n"+
			"- A setting the documentation writes with dots (approval.required) is nested in camus.yaml: "+
			"`approval:`, and below it, indented, `required: true`. Write it so in a YAML block.\n"+

			"- What Camus does and how it is set up (its settings, commands, fields and features) you take from the "+
			"sections alone. If they do not answer such a question, say so. Never invent a setting, a command, a "+
			"field or a feature.\n"+
			generalTerms("of running software, the web and the network (a reverse proxy, TLS, DNS, a container)"),
			ai.LanguageName(question.Lang))
	} else {
		from := "the sections of the editorial handbook below"
		if question.Site != nil {
			from = "the sections of the editorial handbook below and what is said below about the site they work on"
		}
		if question.Tools != nil {
			from += ", and what your tools tell you about the site"
		}
		fmt.Fprintf(&prompt, "You are Merope, the help assistant in the editorial UI of Camus, a content management "+
			"system. You answer the questions of editors about working with it, from %s.\n"+
			"- Answer in %s, briefly: a few sentences, or the steps as a short list.\n"+
			"- Name areas, buttons, fields and types as the handbook and the site name them, in bold (**%s**).\n"+
			"- What Camus does and how (its areas, buttons, fields, types and features) you take from those alone. "+
			"If they do not answer such a question, say so, and suggest asking an administrator. Never invent a "+
			"button, a field or a feature.\n"+
			generalTerms("of the web, of websites and of writing for them (CMS, SEO, URL, alt text)"),
			from, ai.LanguageName(question.Lang), example)
		if question.Tools != nil {
			fmt.Fprintf(&prompt, toolRules, question.Tools.Site, question.Tools.Root)
		} else if question.Creates {
			fmt.Fprintf(&prompt, "- You make a page of the site yourself when the editor tells you to (%q): you "+
				"show it to them, and they create it with a click; publishing it is a step of its own, as always. "+
				"Say so when they ask whether you can. This answer makes none: never say that you proposed, created, "+
				"changed or published a page or added it to the menu, and never offer to; when the editor wants a "+
				"page, they tell you so in a sentence like that one. Anything else you cannot do in the UI yourself: "+
				"say how the editor does it.\n", command)
		} else {
			prompt.WriteString("- You cannot do anything in the UI yourself: say how the editor does it.\n")
		}
		if question.Site != nil {
			prompt.WriteString("- The handbook says how Camus works everywhere; the description of the site says how " +
				"this site is laid out: the types of pages its theme and extensions bring, which folders hold which " +
				"pages, its menu. Where the site has a type or a folder for what the editor asks about, say where " +
				"such a page belongs and how to make it, with the steps of the handbook. A folder whose index page " +
				"has a type (\"the index page of a folder of its own\") is made with **" + newFolder + "** in the " +
				"folder it belongs in, and in it **" + example + "** with that type and the **" + fileName + "** " +
				"`index`, which makes it the index page of the folder: say so, for without a file name Camus makes " +
				"one of the title.")
			if question.Tools != nil {
				prompt.WriteString(" Where the description of a type says that the menu names its pages one by one, " +
					"a page of it that you create goes into the menu as well, unless the editor says it is not to: " +
					"once create_page has made it, add the entry of the page (label: its title, url: ref: and its " +
					"address) where those of its type are, without being asked again: change_menu with the action " +
					"add, under the entry those of its type are below, and draft false, for the page is there " +
					"already. Otherwise leave the menu as it is.\n")
				prompt.WriteString("- The description of the site names its types, its content elements and its " +
					"menu, not its folders and pages: list_pages, search and read_page tell you those.\n")
			} else {
				prompt.WriteString(" Where the description of a type says that a new page of it is added to the " +
					"menu by hand, say so; otherwise say nothing about the menu.\n")
				prompt.WriteString("- The pages of the site below are what it says now. Answer questions about its " +
					"content from them, and name a page by its address (`/kontakt`).\n")
			}
		}
	}
	if where := describe(question.Where); where != "" {
		prompt.WriteString("\nWhere the editor is: " + where + "\n")
	}
	if len(question.Where.Problems) > 0 {
		prompt.WriteString("\nWhat the UI said to the editor last:\n")
		for _, problem := range question.Where.Problems[:min(len(question.Where.Problems), maxProblems)] {
			prompt.WriteString("- " + clip(problem, maxProblem) + "\n")
		}
	}
	if question.Site != nil {
		prompt.WriteString("\nAbout the site:\n" + strings.TrimSpace(question.Site.Map) + "\n")
	}
	if question.Tools != nil && question.Tools.Instructions != "" {
		prompt.WriteString("\nWhat the tools work on (the instructions of the MCP server of Camus):\n" +
			strings.TrimSpace(question.Tools.Instructions) + "\n")
	}
	if question.Scope == Operations {
		prompt.WriteString("\nSections of the documentation:\n")
	} else {
		prompt.WriteString("\nSections of the editorial handbook:\n")
	}
	if len(sections) == 0 {
		prompt.WriteString("(none fits the question)\n")
	}
	for _, section := range sections {
		if question.Scope == Operations {
			prompt.WriteString("\n(" + section.Title + ")\n")
		}
		prompt.WriteString("\n" + section.Text + "\n")
	}
	if question.Site != nil && question.Tools == nil { // with the tools, the model reads the pages itself
		prompt.WriteString("\nPages of the site that fit the question:\n")
		if len(question.Site.Pages) == 0 {
			prompt.WriteString("(none)\n")
		}
		for _, page := range question.Site.Pages {
			prompt.WriteString("\n" + page.Text + "\n")
		}
	}
	return append([]plugin.AIMessage{plugin.AIText(plugin.AIRoleSystem, prompt.String())}, conversation(question)...)
}

// toolRules are the instructions for working with the tools, with the name of the site and the folder of its files.
const toolRules = "- You work on the site %q with tools, those of the MCP server of Camus (see below): you read and " +
	"search its pages, and you change them when the editor tells you to. Its files lie below %s. Call the tools you " +
	"need before you answer, and never guess what a page says when you can read it. Answer with what the tools gave " +
	"you: name what the question asks for (the pages, their titles, the values), not only the page it is on. A page " +
	"that lists others through an element (an overview) holds none of their texts: list_pages with their type or " +
	"folder names them. Where the editor speaks of \"this page\", they mean the page they have open (below).\n" +
	"- A tool that changes something waits for the editor: they see what it is to do and allow it or not. Call it " +
	"only for a change the editor asked for, and say in a sentence before it what it will do, in the same answer " +
	"as the call: saying it does nothing. Never say that a change is made before the answer of its tool says so. " +
	"If the editor does not allow it, do not try it another way: ask what they want instead.\n" +
	"- Change only what the editor asked for, in your draft of the page (the default), unless they tell you to save " +
	"it. Publish only when they tell you to, and only what they name (this page: its file in paths, not its site), " +
	"and check it with dry_run first. Write the texts of a page in its language.\n" +
	"- Name a page by its title or address, linked to the editor: [its title](#/edit/sites/…/page.yaml), with " +
	"the file of the page.\n" +
	"- A picture the editor asks for you can draw yourself as an SVG, where its lines and shapes make it: a " +
	"pictogram, an icon, a diagram, a simple graphic. Write it with a viewBox and a width and height of its own, so " +
	"that it has a size where it is shown, put it into the media of the site with upload_file " +
	"(its text in text, what it shows in meta.alt), and use it in a page as ref: and its path where the editor " +
	"wants it there. A photo or a painting you cannot make: say so.\n" +
	"- To change an SVG of the site, read it with read_file, change what the editor asks for and keep the rest as " +
	"it is, and write it back with upload_file: its text in text, the same path, and replace. The editor sees it " +
	"before and after when they allow it.\n"

// describe says in words where the editor is.
func describe(where Where) string {
	var parts []string
	if where.View != "" {
		parts = append(parts, "the area "+clip(where.View, 40))
	}
	if where.Path != "" {
		page := "the page or folder " + clip(where.Path, 300)
		if where.Type != "" {
			page += " (of the type " + clip(where.Type, 40) + ")"
		}
		parts = append(parts, page)
	}
	if where.Site != "" {
		parts = append(parts, "of the site "+clip(where.Site, 64))
	}
	return strings.Join(parts, ", ")
}

// clip cuts a text to at most n characters.
func clip(text string, n int) string {
	text = strings.TrimSpace(text)
	if r := []rune(text); len(r) > n {
		return string(r[:n]) + "…"
	}
	return text
}

// queryWords are the words of the index a query looks for at least, as far as queryTurns earlier questions go.
const queryWords, queryTurns = 4, 3

// queryLength is how much of a question the search reads (characters), as it reads 500 of each earlier one: each word
// of a query is matched against the words of every section, and a question of 20,000 words took four seconds.
const queryLength = 1000

// Query is what the index is asked for a question: the question, and the one before it, which a question such as
// "and how do I undo that?" refers to; where they say little ("Ja", "Und dann?"), those before it as well.
func Query(question Question) string {
	query := clip(question.Text, queryLength)
	turns := 0
	for i := len(question.History) - 1; i >= 0 && turns < queryTurns; i-- {
		if question.History[i].Role == plugin.AIRoleAssistant {
			continue
		}
		query += " " + clip(question.History[i].Text, 500)
		turns++
		if len(words(query)) >= queryWords {
			break
		}
	}
	return query
}
