package render

import (
	"strings"
	"testing"
)

// The pages that name a page in a field: the services of an office, in a list of references or a single one, sorted by
// title as the register sorts them, or as lists of articles, the page of the folder itself too (the home page); another
// field, another type and another folder do not count.
func TestReferringFindsThePagesThatNameAPage(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/index.yaml":                    []byte("type: page\ntitle: Start\nfields:\n  offices: [ref:/aemter/standesamt]\n"),
		"/sites/demo/aemter/buergerbuero.yaml":      []byte("type: office\ntitle: Bürgerbüro\n"),
		"/sites/demo/aemter/standesamt.yaml":        []byte("type: office\ntitle: Standesamt\n"),
		"/sites/demo/leistungen/ausweis.yaml":       service("Personalausweis", "  offices: [ref:/aemter/buergerbuero]"),
		"/sites/demo/leistungen/anmelden.yaml":      service("Anmeldung einer Wohnung", "  offices: [ref:/aemter/standesamt, ref:/aemter/buergerbuero]"),
		"/sites/demo/leistungen/urkunde.yaml":       service("Ärztliche Bescheinigung", "  offices: ref:/aemter/buergerbuero"),
		"/sites/demo/leistungen/ehe.yaml":           service("Eheschließung", "  offices: [ref:/aemter/standesamt]"),
		"/sites/demo/leistungen/anders.yaml":        service("Beglaubigung", "  contacts: [ref:/aemter/buergerbuero]"),
		"/sites/demo/leistungen/artikel.yaml":       []byte("type: article\ntitle: Neu im Bürgerbüro\nfields:\n  offices: [ref:/aemter/buergerbuero]\n"),
		"/sites/demo/anderswo/nicht-im-ordner.yaml": service("Bauantrag", "  offices: [ref:/aemter/buergerbuero]"),
	}
	env := testEnv(t, files, at("2027-03-17T10:00"), 1)
	office, err := env.Find("/aemter/buergerbuero")
	if err != nil || office == nil {
		t.Fatal(office, err)
	}
	titles := func(opts map[string]any) string {
		t.Helper()
		found, err := env.Referring(opts)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range found {
			out = append(out, m.Title)
		}
		return strings.Join(out, ", ")
	}
	if got := titles(map[string]any{"to": office, "field": "offices", "source": "/leistungen", "type": "service"}); got != "Anmeldung einer Wohnung, Ärztliche Bescheinigung, Personalausweis" {
		t.Errorf("the services of the office: %s", got)
	}
	if got := titles(map[string]any{"to": "ref:/aemter/standesamt", "field": "offices"}); got != "Anmeldung einer Wohnung, Eheschließung, Start" {
		t.Errorf("by a reference, from everywhere, the home page too: %s", got)
	}
	if got := titles(map[string]any{"to": office, "field": "offices", "type": "article"}); got != "Neu im Bürgerbüro" {
		t.Errorf("of another type: %s", got)
	}
	if got := titles(map[string]any{"to": "ref:/aemter/gibt-es-nicht", "field": "offices"}); got != "" {
		t.Errorf("a page that is not there: %s", got)
	}
	if _, err := env.Referring(map[string]any{"field": "offices"}); err == nil {
		t.Error("without the page to look for, an error")
	}
}
