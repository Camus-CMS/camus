package help

import (
	"strings"
	"testing"

	"github.com/camus-cms/camus/plugin"
)

// A message that tells the assistant to make something is asked for a page; a question how the editor does it is not.
func TestAnInstructionIsToldFromAQuestion(t *testing.T) {
	for text, want := range map[string]bool{
		"Erstelle einen neuen Arbeitskreis „Social Media“":            true,
		"Bitte leg eine Seite für das Sommerfest an":                  true,
		"Kannst du einen Arbeitskreis Social Media anlegen?":          true,
		"Könntest du mir eine Seite über den Chor erstellen?":         true,
		"Ich brauche einen neuen Arbeitskreis für Fotografie":         true,
		"Ok, mach eine Veranstaltung daraus":                          true,
		"Create a page about our summer party":                        true,
		"Please add an event for the concert on 12 June":              true,
		"Could you make a page for the choir?":                        true,
		"Wie lege ich eine neue Seite an?":                            false,
		"Wie kann ich einen neuen Arbeitskreis erstellen?":            false,
		"Kann ich eine Seite anlegen, ohne sie zu veröffentlichen?":   false,
		"Ich habe eine neue Seite erstellt, aber sie erscheint nicht": false,
		"Warum sehe ich meine Änderung nicht?":                        false,
		"How do I create a new page?":                                 false,
		"Can I add an image to an event?":                             false,
		"Unter welcher E-Mail-Adresse erreiche ich den Vorstand?":     false,
		"": false,
	} {
		if got := Instruction(text); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

// A message that does nothing but agree to the proposed page creates it; one that says more is a change.
func TestAYesIsToldFromAChange(t *testing.T) {
	for text, want := range map[string]bool{
		"Ja":                    true,
		"ja, bitte!":            true,
		"Ok, leg sie an":        true,
		"Sieht gut aus":         true,
		"Passt so, danke":       true,
		"Yes please":            true,
		"Go ahead":              true,
		"Create it":             true,
		"Ja, aber in Blau":      false,
		"Nein":                  false,
		"So nicht":              false,
		"Nimm lieber Rot":       false,
		"Bitte":                 false,
		"Danke":                 false,
		"Ja, und füge ein Bild": false,
		"":                      false,
	} {
		if got := Consent(text); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

// The answer of the model is read with its fields as an object or as a list, in a code block or not; a page without a
// title is none.
func TestTheProposalOfTheModel(t *testing.T) {
	proposal, err := ParseProposal("```json\n{\"create\": true, \"type\": \"group\", \"folder\": \"/program\", " +
		"\"title\": \" Social Media \", \"fields\": {\"color\": \"blue\", \"teaser\": \"We post.\"}, " +
		"\"unknown\": 1}\n```")
	if err != nil || !proposal.Create || proposal.Type != "group" || proposal.Folder != "/program" || proposal.Title != "Social Media" ||
		proposal.Fields["color"] != "blue" {
		t.Errorf("proposal: %+v %v", proposal, err)
	}
	proposal, _ = ParseProposal(`{"create": "true", "type": "page", "title": "Choir", ` +
		`"fields": [{"name": "teaser", "value": "We sing."}]}`)
	if !proposal.Create || proposal.Fields["teaser"] != "We sing." {
		t.Errorf("fields as a list: %+v", proposal)
	}
	if proposal, _ = ParseProposal(`{"create": true, "type": "page", "title": ""}`); proposal.Create {
		t.Error("a page without a title")
	}
	if proposal, _ = ParseProposal(`{"create": false, "ask": "What should the page be about?"}`); proposal.Create ||
		proposal.Ask != "What should the page be about?" {
		t.Errorf("a question: %+v", proposal)
	}
	if _, err := ParseProposal("Sure, here is the page."); err == nil {
		t.Error("an answer that is no JSON")
	}
}

// The request for a page: the types of the site with the fields the model may fill and their choices, the site, the
// proposal the message answers and the conversation; and the help assistant says that it makes pages.
func TestTheRequestForAPage(t *testing.T) {
	question := Question{
		Text:    "Nimm Blau als Farbe",
		History: []Turn{{Role: "user", Text: "Erstelle einen Arbeitskreis Social Media"}},
		Lang:    "de",
		Site:    &Site{Map: "The site k, in German.", Pages: []Section{{Text: "Page /programm/musik, of the type Arbeitskreis"}}},
	}
	messages := DraftMessages(Draft{
		Question: question,
		Types: []PageType{{
			Name: "group", Title: "Arbeitskreis", Description: "Eine Gruppe des Vereins.",
			Where: "Each is the index page of a folder of its own: /programm/musik/ (all in /programm/).",
			Fields: []PageField{
				{Name: "teaser", Label: "Kurzbeschreibung", Kind: "textarea"},
				{Name: "color", Label: "Farbe", Kind: "select", Choices: []string{"red (Rot)", "blue (Blau)"}},
			},
		}},
		Language: "de",
		Pending: &Proposal{
			Create: true, Type: "group", Folder: "/programm", Title: "Social Media",
			Fields: map[string]any{"color": "red"},
		},
	})
	system := messages[0].Parts[0].Text
	for _, want := range []string{
		"Answer with one JSON object", "your question to them, in German", "Never invent facts",
		"- group (\"Arbeitskreis\"): Eine Gruppe des Vereins. Each is the index page of a folder of its own",
		"  - color (\"Farbe\"): one of red (Rot), blue (Blau)", "  - teaser (\"Kurzbeschreibung\"): a text of a few lines",
		"About the site:\nThe site k, in German.", "Page /programm/musik",
		`The page you proposed, which the editor has not created yet:` + "\n" + `{"create":true,"fields":{"color":"red"}`,
	} {
		if !strings.Contains(system, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	if len(messages) != 3 || messages[1].Role != plugin.AIRoleUser || messages[2].Parts[0].Text != question.Text {
		t.Errorf("the conversation: %+v", messages[1:])
	}

	if strings.Contains(system, "Your last message asked") {
		t.Error("a proposal is no question")
	}
	system = DraftMessages(Draft{Question: question, Language: "de", Asked: true})[0].Parts[0].Text
	if !strings.Contains(system, "Your last message asked the editor about the page they want, and the message "+
		"answers it: propose the page now") || !strings.Contains(system, "never about a single field") {
		t.Errorf("the answer to a question:\n%s", system)
	}

	question.Creates = true
	if system := Messages(question, nil)[0].Parts[0].Text; !strings.Contains(system,
		"You make a page of the site yourself when the editor tells you to (\"Erstelle eine Seite über unser Sommerfest\")") ||
		!strings.Contains(system, "This answer makes none: never say that you proposed, created") ||
		strings.Contains(system, "You cannot do anything in the UI yourself") {
		t.Errorf("the help assistant does not say that it makes pages:\n%s", system)
	}
}
