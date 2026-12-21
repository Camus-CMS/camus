package site

import (
	"maps"
	"strings"
	"testing"
)

// A site has the script of the statistics in one of three ways, or not at all, and the question of the script says in
// each language of the site what the site wants it to: a privacy page of the site (with a section) and words of its
// own, written clean. An entry that says nothing is left out; the privacy page of a language without one is that of
// the default language.
func TestTheScriptOfASiteAndItsQuestion(t *testing.T) {
	check := func(s *Site) error {
		t.Helper()
		s.Name, s.Root = "lindenhain", "/sites/lindenhain"
		return s.normalize()
	}
	for _, mode := range []string{"", ScriptConsent, ScriptTool, ScriptAlways} {
		if err := check(&Site{AnalyticsScript: mode}); err != nil {
			t.Errorf("%q: %v", mode, err)
		}
	}
	if err := check(&Site{AnalyticsScript: "on"}); err == nil || !strings.Contains(err.Error(), "consent, tool, always") {
		t.Errorf("another way: %v", err)
	}

	lindenhain := &Site{
		Languages: []string{"de", "en", "fr"}, AnalyticsScript: ScriptConsent,
		AnalyticsConsent: map[string]Consent{
			"de": {Privacy: "/datenschutz/#statistik", Question: "  Dürfen wir\n  messen?  "},
			"en": {Privacy: "/en/privacy/"},
			"fr": {},
		},
	}
	if err := check(lindenhain); err != nil {
		t.Fatal(err)
	}
	if want := map[string]Consent{
		"de": {Privacy: "/datenschutz#statistik", Question: "Dürfen wir messen?"},
		"en": {Privacy: "/en/privacy"},
	}; !maps.Equal(lindenhain.AnalyticsConsent, want) {
		t.Errorf("written clean: %v", lindenhain.AnalyticsConsent)
	}
	if got := lindenhain.ConsentOf("fr"); got != (Consent{Privacy: "/datenschutz#statistik"}) {
		t.Errorf("French: %+v", got)
	}
	if got := lindenhain.ConsentOf("en"); got != (Consent{Privacy: "/en/privacy"}) {
		t.Errorf("English: %+v", got)
	}

	for name, wrong := range map[string]map[string]Consent{
		"no language of the site": {"it": {Privacy: "/privacy"}},
		"a page without a slash":  {"de": {Privacy: "datenschutz"}},
		"a query":                 {"de": {Privacy: "/datenschutz?x=1"}},
		"a space":                 {"de": {Privacy: "/daten schutz"}},
		"too long":                {"de": {Question: strings.Repeat("ä", MaxQuestion+1)}},
		"no UTF-8":                {"de": {Question: "Dürfen wir \xff?"}},
	} {
		if err := check(&Site{Languages: []string{"de", "en"}, AnalyticsConsent: wrong}); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
	if err := check(&Site{AnalyticsConsent: map[string]Consent{"en": {Privacy: "/privacy"}}}); err != nil {
		t.Errorf("a site of one language: %v", err)
	}
}

// The definition keeps the way of the script and the question as the site has them.
func TestTheDefinitionKeepsTheScript(t *testing.T) {
	def, err := ParseDefinition([]byte("analytics_script: consent\nanalytics_consent:\n  en: {privacy: /privacy, " +
		"question: May we?}\n"))
	if err != nil {
		t.Fatal(err)
	}
	blog := def.Site("blog")
	if blog.AnalyticsScript != ScriptConsent ||
		blog.AnalyticsConsent["en"] != (Consent{Privacy: "/privacy", Question: "May we?"}) {
		t.Errorf("the site: %q %v", blog.AnalyticsScript, blog.AnalyticsConsent)
	}
	blog.AnalyticsConsent["en"] = Consent{}
	if def.AnalyticsConsent["en"].Privacy != "/privacy" {
		t.Error("the site shares the question with its definition")
	}
	back, err := DefinitionOf(&blog).Marshal()
	if err != nil || !strings.Contains(string(back), "analytics_script: consent") {
		t.Errorf("written: %s %v", back, err)
	}
}
