package site

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// A language falls back to the languages its entry names, in their order; one without an entry, and a language of a
// site that names none, to nothing.
func TestTheChainOfALanguage(t *testing.T) {
	trilingual := lindenhain()
	trilingual.Fallbacks = map[string][]string{"fr": {"en", "de"}, "en": {}}
	reg, err := NewRegistry([]Site{trilingual}, false)
	if err != nil {
		t.Fatal(err)
	}
	contentSite := reg.Site("lindenhain")
	for lang, want := range map[string][]string{"fr": {"fr", "en", "de"}, "en": {"en"}, "de": {"de"}} {
		if got := contentSite.Chain(lang); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", lang, got, want)
		}
	}
	if !reflect.DeepEqual(contentSite.Fallbacks, map[string][]string{"fr": {"en", "de"}}) {
		t.Errorf("an empty entry is left out: %v", contentSite.Fallbacks)
	}
	if got := (*Site)(nil).Chain("en"); !reflect.DeepEqual(got, []string{"en"}) {
		t.Errorf("without a site: %v", got)
	}
}

func TestWrongFallbacks(t *testing.T) {
	for want, fallbacks := range map[string]map[string][]string{
		`"it" is no language of the site`:   {"it": {"de"}},
		`fallbacks.fr: "it" is no language`: {"fr": {"it"}},
		"does not fall back to itself":      {"fr": {"en", "fr"}},
		"de is named twice":                 {"fr": {"de", "en", "de"}},
	} {
		wrong := lindenhain()
		wrong.Fallbacks = fallbacks
		reg := Build([]Site{wrong}, false)
		if reg.Site("lindenhain") != nil || !strings.Contains(fmt.Sprint(reg.Problems()), want) {
			t.Errorf("%s: the site is left out and the problem named: %v", want, reg.Problems())
		}
	}
	single := Site{Name: "single", Root: "/sites/single", Fallbacks: map[string][]string{"en": {"de"}}}
	if reg := Build([]Site{single}, false); !strings.Contains(fmt.Sprint(reg.Problems()), "needs a further language") {
		t.Errorf("a site with one language: %v", reg.Problems())
	}
}

func TestADefinitionKeepsTheFallbacks(t *testing.T) {
	def, err := ParseDefinition([]byte("languages: [de, en, fr]\nfallbacks: {fr: [en, de]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	contentSite := def.Site("lindenhain")
	if !reflect.DeepEqual(contentSite.Fallbacks, map[string][]string{"fr": {"en", "de"}}) {
		t.Fatalf("read: %v", contentSite.Fallbacks)
	}
	contentSite.Fallbacks["fr"][0] = "changed"
	if def.Fallbacks["fr"][0] != "en" {
		t.Error("the site has a copy of its own")
	}
	contentSite.Fallbacks["fr"][0] = "en"
	data, err := DefinitionOf(&contentSite).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "fallbacks: {fr: [en, de]}") {
		t.Errorf("written: %s", data)
	}
}
