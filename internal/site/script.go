package site

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The ways a site has the script of the visitor statistics in its pages (see Site.AnalyticsScript). Without one it has
// none.
const (
	// ScriptConsent: the script asks every visitor first, with a question at the foot of the page, and measures only
	// after a yes; it keeps the answer in the browser for a year.
	ScriptConsent = "consent"
	// ScriptTool: a consent tool of the site asks, and tells the script the answer (CamusAnalytics.consent); until then
	// it measures nothing.
	ScriptTool = "tool"
	// ScriptAlways: the script measures without asking.
	ScriptAlways = "always"
)

// ScriptModes are the ways of the script, in the order a choice shows them.
var ScriptModes = []string{ScriptConsent, ScriptTool, ScriptAlways}

// Consent is what the question of the script says in a language of the site (see Site.AnalyticsConsent).
type Consent struct {
	// Privacy is the page of the site on privacy, which the question links to (a content path such as /privacy).
	Privacy string `yaml:"privacy,omitempty"  json:"privacy"`
	// Question is the question in the site's own words; empty: that of the language packs.
	Question string `yaml:"question,omitempty" json:"question"`
}

// MaxQuestion is how long the own question of a site may be, in characters.
const MaxQuestion = 500

// ConsentOf is what the question of the script says on a page in lang: its own words where the site has them for the
// language, and the privacy page of the language, else that of the default language.
func (s *Site) ConsentOf(lang string) Consent {
	consent := s.AnalyticsConsent[lang]
	if consent.Privacy == "" {
		consent.Privacy = s.AnalyticsConsent[s.Language()].Privacy
	}
	return consent
}

// invalidInAddress is what the address of the privacy page must not hold: a query, a space, a control character.
func invalidInAddress(r rune) bool { return r == '?' || unicode.IsSpace(r) || unicode.IsControl(r) }

// normalizeScript checks the way of the script and what its question says (see NormalizeScript).
func (s *Site) normalizeScript() error {
	consent, err := NormalizeScript(s.AnalyticsScript, s.AnalyticsConsent, s.Languages)
	s.AnalyticsConsent = consent
	return err
}

// NormalizeScript checks the way of the script of a site in languages (see Site.Languages) and what its question says
// in each, and returns the question written clean: an entry that says nothing left out, nil for none.
func NormalizeScript(mode string, consent map[string]Consent, languages []string) (map[string]Consent, error) {
	if mode != "" && !slices.Contains(ScriptModes, mode) {
		return consent, fmt.Errorf("invalid analytics_script %q (%s; without it the site has none)", mode,
			strings.Join(ScriptModes, ", "))
	}
	if len(languages) == 0 {
		languages = []string{DefaultLanguage}
	}
	clean := map[string]Consent{}
	for lang, entry := range consent {
		if !slices.Contains(languages, lang) {
			return consent, fmt.Errorf("analytics_consent: %q is no language of the site (%s)", lang,
				strings.Join(languages, ", "))
		}
		if !utf8.ValidString(entry.Question) {
			return consent, fmt.Errorf("analytics_consent.%s: the question is no valid UTF-8", lang)
		}
		entry.Question = strings.Join(strings.Fields(entry.Question), " ")
		if utf8.RuneCountInString(entry.Question) > MaxQuestion {
			return consent, fmt.Errorf("analytics_consent.%s: the question is longer than %d characters", lang,
				MaxQuestion)
		}
		if entry.Privacy != "" {
			page, section, _ := strings.Cut(entry.Privacy, "#")
			if !strings.HasPrefix(page, "/") || strings.ContainsFunc(entry.Privacy, invalidInAddress) {
				return consent, fmt.Errorf("analytics_consent.%s: invalid privacy page %q "+
					"(a page of the site, such as /privacy or /privacy#statistics)", lang, entry.Privacy)
			}
			entry.Privacy = path.Clean(page)
			if section != "" {
				entry.Privacy += "#" + section
			}
		}
		if entry != (Consent{}) {
			clean[lang] = entry
		}
	}
	if len(clean) == 0 {
		return nil, nil
	}
	return clean, nil
}
