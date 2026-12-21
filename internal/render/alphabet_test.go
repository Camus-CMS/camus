package render

import (
	"fmt"
	"strings"
	"testing"
)

func service(title string, more ...string) []byte {
	yaml := "type: service\ntitle: " + title + "\n"
	if len(more) > 0 {
		yaml += "fields:\n" + strings.Join(more, "\n") + "\n"
	}
	return []byte(yaml)
}

// letters is a register as "A: Abfall, Anmelden | B: …", the other names marked with "→", the letters without an entry
// left out.
func letters(a *Alphabet) string {
	var parts []string
	for _, letter := range a.Letters {
		if len(letter.Items) == 0 {
			continue
		}
		var titles []string
		for _, item := range letter.Items {
			title := item.Title
			if item.Alias {
				title += "→" + item.Model.Title
			}
			titles = append(titles, title)
		}
		parts = append(parts, fmt.Sprintf("%s(%s): %s", letter.Letter, letter.ID, strings.Join(titles, ", ")))
	}
	return strings.Join(parts, " | ")
}

// A register of services: every letter of the alphabet in its order, those without an entry too; Ä under A, Ü under U
// and sorted as if without its marks, ß as ss, without regard to case; the other names of a service as entries of
// their own (a name with a comma, as registers write them, too); what begins with a digit under "#" at the front; pages
// of another type and of another folder left out.
func TestAlphabeticalListsPagesFromAToZ(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/leistungen/index.yaml":           []byte("type: page\ntitle: Leistungen\n"),
		"/sites/demo/leistungen/abfall.yaml":          service("Abfallkalender"),
		"/sites/demo/leistungen/aerztlicher.yaml":     service("Ärztlicher Notdienst"),
		"/sites/demo/leistungen/anmelden.yaml":        service("Anmeldung einer Wohnung", "  aliases: [Ummeldung, Umzug melden]"),
		"/sites/demo/leistungen/ausweis.yaml":         service("Personalausweis", "  aliases: \"Perso\\nAusweis, vorläufiger\""),
		"/sites/demo/leistungen/strasse.yaml":         service("Straßenreinigung"),
		"/sites/demo/leistungen/strassenfest.yaml":    service("Strassenfest anmelden"),
		"/sites/demo/leistungen/ueberlassung.yaml":    service("Überlassung von Räumen"),
		"/sites/demo/leistungen/umwelt/index.yaml":    service("umweltzone"),
		"/sites/demo/leistungen/zahl.yaml":            service("110 und 112"),
		"/sites/demo/leistungen/kein-titel.yaml":      service(""),
		"/sites/demo/leistungen/artikel.yaml":         []byte("type: article\ntitle: Kein Dienst\n"),
		"/sites/demo/anderswo/nicht-im-register.yaml": service("Bauantrag"),
	}
	env := testEnv(t, files, at("2027-03-17T10:00"), 1)
	register, err := env.Alphabetical(map[string]any{"source": "/leistungen", "type": "service", "aliases": "aliases"})
	if err != nil {
		t.Fatal(err)
	}
	want := "#(other): 110 und 112 | " +
		"A(a): Abfallkalender, Anmeldung einer Wohnung, Ärztlicher Notdienst, Ausweis, vorläufiger→Personalausweis | " +
		"P(p): Perso→Personalausweis, Personalausweis | " +
		"S(s): Strassenfest anmelden, Straßenreinigung | " +
		"U(u): Überlassung von Räumen, Ummeldung→Anmeldung einer Wohnung, umweltzone, Umzug melden→Anmeldung einer Wohnung"
	if got := letters(register); got != want {
		t.Errorf("the register:\n got %s\nwant %s", got, want)
	}
	if len(register.Letters) != 27 || register.Letters[1].Letter != "A" || register.Letters[26].Letter != "Z" {
		t.Errorf("every letter, those without an entry too: %d", len(register.Letters))
	}
	if register.Count != 13 {
		t.Errorf("the entries: %d", register.Count)
	}

	// another alphabet: what begins with none of its letters is under "#"
	register, err = env.Alphabetical(map[string]any{"source": "/leistungen", "type": "service", "letters": "aps"})
	if err != nil {
		t.Fatal(err)
	}
	if got := letters(register); !strings.HasPrefix(got, "#(other): 110 und 112, Überlassung von Räumen, umweltzone | A(a): ") {
		t.Errorf("another alphabet: %s", got)
	}
}
