package visitor

import (
	"strings"

	"github.com/camus-cms/camus/internal/langpack"
)

// packs are the language packs of the texts to visitors (see Config.Languages).
func (s *Service) packs() *langpack.Set {
	if s.cfg.Languages == nil {
		return langpack.Builtin()
	}
	return s.cfg.Languages()
}

// visitorTexts are what the pages and the e-mails say to visitors in a language (visitors.yaml of the language packs):
// those of its pack, English where it has none. The map is shared: it must not be changed.
func (s *Service) visitorTexts(lang string) map[string]string {
	return s.packs().Texts(lang, langpack.Visitors)
}

// language is the language of texts that fits a code of a site (de, de-AT, en …): its own, else that of its base
// language, else English.
func (s *Service) language(code string) string { return s.packs().Resolve(code) }

// text is a text in a language, with its placeholders ({title}, {email} …) filled in from pairs.
func (s *Service) text(lang, key string, pairs ...string) string {
	return fill(s.packs().String(lang, langpack.Visitors, key), pairs...)
}

// own is the text of a page (see page.go) with its placeholders filled in from pairs, or the text key of the
// language where the page has none.
func (s *Service) own(ofPage, lang, key string, pairs ...string) string {
	if strings.TrimSpace(ofPage) == "" {
		return s.text(lang, key, pairs...)
	}
	return fill(strings.TrimSpace(ofPage), pairs...)
}

// fill fills the placeholders of a text from pairs of a name and a value.
func fill(out string, pairs ...string) string {
	if len(pairs) == 0 {
		return out
	}
	replace := make([]string, len(pairs))
	for i, part := range pairs {
		if i%2 == 0 {
			part = "{" + part + "}"
		}
		replace[i] = part
	}
	return strings.NewReplacer(replace...).Replace(out)
}
