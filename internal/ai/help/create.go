package help

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/plugin"
)

// Where the site the editor works on asks for it (ai.Create), the help assistant makes a page of it when the editor
// tells it to: "Erstelle einen neuen Arbeitskreis Social Media". It asks the model for the page as one JSON object (a
// Proposal), which the editorial server checks against the types of the site and the UI shows the editor; the editor
// creates it with a click, the way a new page is always created, or says what to change. Nothing is written before.
// Telling an instruction from a question costs nothing (see Instruction): only an instruction takes a request of its
// own, and where the model finds no page to make in it, the question is answered as any other.

// Instruction says whether a message may tell the assistant to make something ("Erstelle einen Arbeitskreis Social
// Media", "Kannst du eine Seite über das Sommerfest anlegen?", "Please add a page for our choir") rather than ask how
// the editor does it ("Wie lege ich eine neue Seite an?"): only such a message is asked for a page (see
// DraftMessages). It goes by the words of German and English, the languages of the UI, and lets through rather more
// than less: the model tells the rest.
func Instruction(text string) bool {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) })
	if len(words) == 0 || howWords[words[0]] {
		return false
	}
	if len(words) > 1 && asking[words[0]+" "+words[1]] {
		return false
	}
	for i, word := range words {
		switch {
		// "Erstelle …", "Bitte leg … an", "Please create …"
		case commands[word] && (i == 0 || i == 1 && courtesy[words[0]]):
			return true
		// "Kannst du … anlegen?", "Could you create …", "Ich brauche einen neuen Arbeitskreis …"
		case requests[word] && i+1 < len(words) && addressed[words[i+1]] &&
			containsAny(words[i+2:], infinitives):
			return true
		case wishes[word] && i <= 2 && (containsAny(words[i+1:], infinitives) || containsAny(words[i+1:], newWords)):
			return true
		}
	}
	return false
}

// Consent says whether a message does nothing but agree to the page the assistant proposed ("Ja", "Ok, leg sie an",
// "Go ahead"): it is created as with the button, without asking the model. A message that says more ("Ja, aber in
// Blau") is a change, and goes to the model.
func Consent(text string) bool {
	agrees := false
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		switch {
		case agreeing[word]:
			agrees = true
		case !fillers[word]:
			return false
		}
	}
	return agrees
}

func containsAny(words []string, set map[string]bool) bool {
	for _, word := range words {
		if set[word] {
			return true
		}
	}
	return false
}

func wordSet(words ...string) map[string]bool {
	set := map[string]bool{}
	for _, word := range words {
		set[word] = true
	}
	return set
}

var (
	// howWords begin a question about something: how, where, why the editor does it.
	howWords = wordSet("wie", "wo", "was", "warum", "wieso", "weshalb", "welche", "welcher", "welches", "wann",
		"woran", "womit", "how", "where", "what", "why", "which", "when")
	// asking are the beginnings of a question of the editor about what they may or must do.
	asking = wordSet("kann ich", "darf ich", "muss ich", "soll ich", "sollte ich", "can i", "may i", "must i",
		"should i", "do i")
	// commands tell to make something, at the beginning of a message (or after "bitte").
	commands = wordSet("erstelle", "erstell", "lege", "leg", "mache", "mach", "füge", "füg", "richte", "erzeuge",
		"erzeug", "baue", "bau", "create", "add", "make", "build", "set")
	courtesy = wordSet("bitte", "please", "so", "jetzt", "now", "dann", "then", "ok", "okay", "gut", "good")
	// requests ask for it ("kannst du", "could you").
	requests  = wordSet("kannst", "könntest", "würdest", "magst", "can", "could", "would", "will")
	addressed = wordSet("du", "you")
	// wishes say the editor wants it ("ich brauche", "we need").
	wishes = wordSet("brauche", "brauchen", "möchte", "möchten", "hätte", "hätten", "will", "wollen", "need", "want",
		"like")
	infinitives = wordSet("erstellen", "anlegen", "machen", "hinzufügen", "einrichten", "erzeugen", "bauen", "create",
		"add", "make", "build", "set")
	newWords = wordSet("neue", "neuen", "neuer", "neues", "new", "another")

	// agreeing say yes to a proposed page, fillers go with them ("Ja bitte", "Sieht gut aus", "Create it").
	agreeing = wordSet("ja", "jo", "jep", "jawohl", "ok", "okay", "gut", "passt", "genau", "gern", "gerne", "klar",
		"super", "prima", "perfekt", "top", "einverstanden", "anlegen", "leg", "lege", "erstellen", "erstelle",
		"erstell", "mach", "mache", "machen", "yes", "yeah", "yep", "sure", "fine", "good", "great", "perfect",
		"create", "go", "do")
	fillers = wordSet("bitte", "danke", "so", "das", "die", "sie", "es", "ihn", "an", "doch", "mal", "sieht", "aus",
		"seite", "please", "thanks", "thank", "you", "it", "that", "the", "page", "ahead", "looks", "sounds", "is",
		"this", "way")
)

// Proposal is a page as the model proposes it, and as the UI sends it back with the editor's next message, for the
// model to change.
type Proposal struct {
	// Create: the message tells to create a particular page; false for any other (a question, a request the model
	// cannot tell what page it is about: then Ask is its question to the editor).
	Create bool
	Ask    string
	Type   string         // the name of its type
	Folder string         // the address of the folder it goes in (/programm)
	Title  string         // its title
	Fields map[string]any // the values of its fields, by their names
}

// ParseProposal reads the answer of the model (see DraftMessages): one JSON object, its fields an object of names and
// values, or a list of {"name", "value"}, which models write as well.
func ParseProposal(text string) (*Proposal, error) {
	var answer map[string]any
	if err := ai.DecodeJSON(text, &answer); err != nil || answer == nil {
		return nil, &ai.ServiceError{Err: fmt.Errorf("the answer is no proposal of a page: %.100s", text)}
	}
	str := func(key string) string {
		value, _ := answer[key].(string)
		return strings.TrimSpace(value)
	}
	proposal := &Proposal{
		Ask: str("ask"), Type: str("type"), Folder: str("folder"), Title: str("title"), Fields: map[string]any{},
	}
	switch create := answer["create"].(type) {
	case bool:
		proposal.Create = create
	case string:
		proposal.Create = strings.EqualFold(create, "true")
	}
	switch fields := answer["fields"].(type) {
	case map[string]any:
		proposal.Fields = fields
	case []any:
		for _, item := range fields {
			field, _ := item.(map[string]any)
			if name, ok := field["name"].(string); ok {
				proposal.Fields[name] = field["value"]
			}
		}
	}
	if proposal.Create && proposal.Title == "" {
		proposal.Create = false
	}
	return proposal, nil
}

// PageType is a type of page of the site the model may make a page of, as the editor sees it.
type PageType struct {
	Name        string
	Title       string // as the UI shows it ("Arbeitskreis")
	Description string
	Where       string // where its pages lie, in words ("Each is the index page of a folder of its own: …")
	Fields      []PageField
}

// PageField is a field of a type of page that the model may fill.
type PageField struct {
	Name    string
	Label   string // as the UI shows it
	Kind    string // the type of the field: text, textarea, blocks, select, …
	Help    string
	Choices []string // of a select: "red (Rot)"
}

// Draft is what a request for a page is told: the message with the conversation before it (Question, and the site
// in Question.Site), the types of page the site has, the language of its content, and the proposal the message answers
// (nil for none) or whether it answers the question the assistant asked about the page (Asked).
type Draft struct {
	Question Question
	Types    []PageType
	Language string
	Pending  *Proposal
	Asked    bool
}

// kinds say what the value of a field of each type is, for the model.
var kinds = map[string]string{
	"text":     "a line of text",
	"textarea": "a text of a few lines",
	"blocks":   "a text in Markdown, of paragraphs",
	"select":   "one of",
	"tags":     "a list of words",
	"date":     "a date, as 2026-05-31",
	"datetime": "a date and a time, as 2026-05-31T19:30",
	"number":   "a number",
	"boolean":  "true or false",
	"url":      "an address: https://…, mailto:…, or a page of the site as ref:/…",
}

// Kinds are the types of field a proposed page may have values for: what is written in words, chosen or a date. An
// image, a file, a folder, content elements and references are left to the editor.
func Kinds() map[string]string { return kinds }

// DraftMessages are the request for a page: the instructions with the types of the site, what is known of it and the
// proposal so far, the conversation so far and the message.
func DraftMessages(draft Draft) []plugin.AIMessage {
	lang := ai.LanguageName(draft.Question.Lang)
	content := ai.LanguageName(draft.Language)
	var prompt strings.Builder
	fmt.Fprintf(&prompt, "You are Merope, the help assistant in the editorial UI of Camus, a content management "+
		"system. You make pages of the site the editor works on when they tell you to: you propose the page, they "+
		"look at it and create it with a click, or tell you what to change.\n\n"+
		"Answer with one JSON object and nothing else:\n"+
		"- When the editor tells you to make a particular page now: {\"create\": true, \"type\": the name of its "+
		"type, \"folder\": the folder it goes in (an address such as /programm, or / for the top), \"title\": its "+
		"title, \"fields\": {the name of a field: its value, …}}\n"+
		"- When they want a page but you cannot tell what it is to be about, or which type it should have: "+
		"{\"create\": false, \"ask\": your question to them, in %s}\n"+
		"- Otherwise (they ask a question, how to do something themselves, or about anything else): "+
		"{\"create\": false}\n\n"+
		"Rules for a page:\n"+
		"- Choose the type that fits from the types below, and the folder where the pages of that type lie.\n"+
		"- Write the title and the texts in %s, in the manner of the pages of the site below, each as the finished "+
		"page says it to its visitors: about its subject, never about the page or to the editor (not \"Here you "+
		"can describe …\"). Keep to what the editor said; where they said little, two or three sentences that "+
		"introduce the subject are enough.\n"+
		"- Never invent facts: no names of people, dates, times, places, prices, phone numbers, e-mail or web "+
		"addresses the editor did not give. Leave such a field out.\n"+
		"- Leave out of \"fields\" every field you have nothing for, instead of a value such as \"unknown\" or "+
		"\"not assigned yet\", and the fields that describe an image or a file: the page has none yet. A field of "+
		"choices takes one of its values, the word before the parentheses.\n"+
		"- Ask only what the page is to be about or which type it should have, never about a single field: choose "+
		"a value that fits, or leave the field out, and it has its default. What the editor leaves to you (\"you "+
		"choose\"), you choose, and propose the page.\n"+
		"- When you proposed a page before (below), the message is about it: change it as the editor says and "+
		"answer with the whole page again.\n", lang, content)

	prompt.WriteString("\nThe types of page of the site:\n")
	for _, typ := range draft.Types {
		fmt.Fprintf(&prompt, "- %s (%q)", typ.Name, typ.Title)
		if typ.Description != "" {
			prompt.WriteString(": " + typ.Description)
		}
		if typ.Where != "" {
			prompt.WriteString(" " + typ.Where)
		}
		prompt.WriteString("\n  Fields:\n")
		for _, field := range typ.Fields {
			fmt.Fprintf(&prompt, "  - %s (%q): %s", field.Name, field.Label, kinds[field.Kind])
			if len(field.Choices) > 0 {
				prompt.WriteString(" " + strings.Join(field.Choices, ", "))
			}
			if field.Help != "" {
				prompt.WriteString(". " + field.Help)
			}
			prompt.WriteString("\n")
		}
	}
	if draft.Question.Site != nil {
		prompt.WriteString("\nAbout the site:\n" + strings.TrimSpace(draft.Question.Site.Map) + "\n")
		prompt.WriteString("\nPages of the site that fit the message:\n")
		if len(draft.Question.Site.Pages) == 0 {
			prompt.WriteString("(none)\n")
		}
		for _, page := range draft.Question.Site.Pages {
			prompt.WriteString("\n" + page.Text + "\n")
		}
	}
	if draft.Pending != nil {
		proposed, _ := json.Marshal(map[string]any{
			"create": true, "type": draft.Pending.Type, "folder": draft.Pending.Folder,
			"title": draft.Pending.Title, "fields": draft.Pending.Fields,
		})
		prompt.WriteString("\nThe page you proposed, which the editor has not created yet:\n" + string(proposed) + "\n")
	}
	if draft.Asked {
		prompt.WriteString("\nYour last message asked the editor about the page they want, and the message " +
			"answers it: propose the page now, unless they want none any more.\n")
	}
	system := plugin.AIText(plugin.AIRoleSystem, prompt.String())
	return append([]plugin.AIMessage{system}, conversation(draft.Question)...)
}

// conversation is what was said before a question, and the question.
func conversation(question Question) []plugin.AIMessage {
	var messages []plugin.AIMessage
	history := question.History
	if len(history) > maxTurns {
		history = history[len(history)-maxTurns:]
	}
	for _, turn := range history {
		role := plugin.AIRoleUser
		if turn.Role == plugin.AIRoleAssistant {
			role = plugin.AIRoleAssistant
		}
		messages = append(messages, plugin.AIText(role, clip(turn.Text, maxTurn)))
	}
	return append(messages, plugin.AIText(plugin.AIRoleUser, clip(question.Text, maxTurn)))
}
