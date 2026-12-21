package site

import (
	"fmt"
	"maps"
	"slices"
)

// The fallbacks of the languages of a site (see Site.Fallbacks): what a page lacks in its language comes from the
// languages it falls back to, one after another. A translation shows a field it has no value of as the next version
// that has one shows it, and a list in a language shows a page that has no version in it in the first language of its
// chain that has one, at its own address and in its own language. A language without fallbacks shows only what it
// has, as every language does on a site that names none.

// normalizeFallbacks checks the fallbacks of the languages: each names languages of the site, other than itself and
// each once, and a language with an empty list has none.
func (s *Site) normalizeFallbacks() error {
	if len(s.Fallbacks) > 0 && !s.Multilingual() {
		return fmt.Errorf("fallbacks needs a further language (languages)")
	}
	for _, lang := range slices.Sorted(maps.Keys(s.Fallbacks)) {
		chain := s.Fallbacks[lang]
		if !slices.Contains(s.Languages, lang) {
			return fmt.Errorf("fallbacks: %q is no language of the site (languages)", lang)
		}
		if len(chain) == 0 {
			delete(s.Fallbacks, lang)
			continue
		}
		for i, other := range chain {
			switch {
			case !slices.Contains(s.Languages, other):
				return fmt.Errorf("fallbacks.%s: %q is no language of the site (languages)", lang, other)
			case other == lang:
				return fmt.Errorf("fallbacks.%s: a language does not fall back to itself", lang)
			case slices.Contains(chain[:i], other):
				return fmt.Errorf("fallbacks.%s: %s is named twice", lang, other)
			}
		}
	}
	if len(s.Fallbacks) == 0 {
		s.Fallbacks = nil
	}
	return nil
}

// Chain is a language and the languages it falls back to, in the order they are asked (see Fallbacks): [lang] alone
// for a language without fallbacks.
func (s *Site) Chain(lang string) []string {
	if s == nil {
		return []string{lang}
	}
	return append([]string{lang}, s.Fallbacks[lang]...)
}

// cloneFallbacks is a copy of the fallbacks of a site; nil for none.
func cloneFallbacks(in map[string][]string) map[string][]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string][]string, len(in))
	for lang, chain := range in {
		out[lang] = slices.Clone(chain)
	}
	return out
}
