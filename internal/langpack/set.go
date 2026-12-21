package langpack

import (
	"embed"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"

	"github.com/camus-cms/camus/internal/schema"
)

//go:embed builtin
var builtinFS embed.FS

var (
	englishOnce    sync.Once
	builtinEnglish *Pack
	builtinOnce    sync.Once
	builtinSet     *Set
)

// english is the built-in English pack: the texts by key and the formats, against which Load checks the others.
func english() *Pack {
	englishOnce.Do(func() { builtinEnglish = mustBuiltin("en", nil) })
	return builtinEnglish
}

// Builtin is the set of the packs built into Camus: English and German. They are part of the binary and checked by the
// tests; a broken one panics.
func Builtin() *Set {
	builtinOnce.Do(func() { builtinSet = NewSet(english(), mustBuiltin("de", english())) })
	return builtinSet
}

// mustBuiltin loads a built-in pack, checked against english (nil: the English pack itself).
func mustBuiltin(code string, english *Pack) *Pack {
	sub, err := fs.Sub(builtinFS, "builtin/"+code)
	if err != nil {
		panic(err)
	}
	pack, err := load(sub, english)
	switch {
	case err != nil:
		panic(err)
	case pack.Info.Code != code:
		panic(fmt.Sprintf("langpack: builtin/%s is the pack of %q", code, pack.Info.Code))
	case len(pack.Problems) > 0:
		panic(fmt.Sprintf("langpack: builtin/%s: %s", code, strings.Join(pack.Problems, "; ")))
	}
	return pack
}

// Set is the packs Camus has: the built-in ones and those installed. A pack for a language the set has already
// overlays it text by text, and replaces its formats where it has its own. A Set is not changed after NewSet.
type Set struct {
	packs map[string]*Pack
	codes []string // English first, then by code

	mu       sync.Mutex
	catalogs map[string]map[string]any    // see Catalog, by language and part
	texts    map[string]map[string]string // see Texts, by language and part
	scripts  map[string][]byte            // see Script, by language and part
	source   *schema.Source
}

// Language is a language of a set, as a choice of languages shows it.
type Language struct {
	Code string `json:"code"`
	Name string `json:"name"` // in itself
}

// NewSet makes a set of packs, in the order they overlay each other; it always has English.
func NewSet(packs ...*Pack) *Set {
	set := &Set{
		packs: map[string]*Pack{"en": english()}, catalogs: map[string]map[string]any{},
		texts: map[string]map[string]string{}, scripts: map[string][]byte{},
	}
	for _, pack := range packs {
		if have, ok := set.packs[pack.Info.Code]; ok && have != pack {
			pack = overlay(have, pack)
		}
		set.packs[pack.Info.Code] = pack
	}
	for code := range set.packs {
		set.codes = append(set.codes, code)
	}
	slices.SortFunc(set.codes, func(one, other string) int {
		switch {
		case one == "en":
			return -1
		case other == "en":
			return 1
		}
		return strings.Compare(one, other)
	})
	return set
}

// overlay is a pack with the texts of over over those of base, and its formats where it has them.
func overlay(base, over *Pack) *Pack {
	out := &Pack{Info: over.Info, Texts: map[Part]map[string]Text{}, Formats: base.Formats, Problems: over.Problems}
	if over.Formats != nil {
		out.Formats = over.Formats
	}
	for _, part := range Parts {
		texts := make(map[string]Text, len(base.Texts[part])+len(over.Texts[part]))
		for key, text := range base.Texts[part] {
			texts[key] = text
		}
		for key, text := range over.Texts[part] {
			texts[key] = text
		}
		out.Texts[part] = texts
	}
	return out
}

// Pack is the pack of exactly the language code; nil for none.
func (s *Set) Pack(code string) *Pack { return s.packs[code] }

// Languages are the languages of the set, English first.
func (s *Set) Languages() []Language {
	out := make([]Language, len(s.codes))
	for i, code := range s.codes {
		out[i] = Language{Code: code, Name: s.packs[code].Info.Name}
	}
	return out
}

// Resolve is the language of the set the texts for lang come from: its own, else its base language (de for de-AT),
// else English.
func (s *Set) Resolve(lang string) string {
	if chain := s.chain(lang); len(chain) > 0 {
		return chain[0].Info.Code
	}
	return "en"
}

// chain is the packs the texts of lang come from, the first first: its own, then that of its base language.
func (s *Set) chain(lang string) []*Pack {
	var out []*Pack
	if pack, ok := s.packs[lang]; ok {
		out = append(out, pack)
	}
	if base, _, regional := strings.Cut(lang, "-"); regional {
		if pack, ok := s.packs[base]; ok {
			out = append(out, pack)
		}
	}
	return out
}

// Text is a text of a part in lang: its translation, else the English text (the key itself, where the part goes by
// English text).
func (s *Set) Text(lang string, part Part, key string) Text {
	for _, pack := range s.chain(lang) {
		if text, ok := pack.Texts[part][key]; ok {
			return text
		}
	}
	if part.Keyed() {
		return s.packs["en"].Texts[part][key]
	}
	return Text{Plain: key}
}

// String is Text for any number (see Text.String).
func (s *Set) String(lang string, part Part, key string) string {
	return s.Text(lang, part, key).String()
}

// Plural is Text for a number, by the plural rules of the language the text is in (English, where lang has none).
func (s *Set) Plural(lang string, part Part, key string, count int) string {
	for _, pack := range s.chain(lang) {
		if text, ok := pack.Texts[part][key]; ok {
			return text.For(pack.Info.Code, count)
		}
	}
	if part.Keyed() {
		return s.packs["en"].Texts[part][key].For("en", count)
	}
	return key
}

// Texts are the texts of a part that goes by key in lang, English where lang has none, each for any number: for the
// templates of the pages. The map is shared: it must not be changed.
func (s *Set) Texts(lang string, part Part) map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if texts, ok := s.texts[lang+" "+string(part)]; ok {
		return texts
	}
	texts := map[string]string{}
	for key := range s.packs["en"].Texts[part] {
		texts[key] = s.Text(lang, part, key).String()
	}
	s.texts[lang+" "+string(part)] = texts
	return texts
}

// Catalog are the translations of a part that goes by English text into lang, for the editorial UI: English text → a
// string, or the forms (see Text.Value). The map is shared: it must not be changed.
func (s *Set) Catalog(lang string, part Part) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	if catalog, ok := s.catalogs[lang+" "+string(part)]; ok {
		return catalog
	}
	catalog := map[string]any{}
	chain := s.chain(lang)
	for i := len(chain) - 1; i >= 0; i-- {
		for key, text := range chain[i].Texts[part] {
			catalog[key] = text.Value()
		}
	}
	s.catalogs[lang+" "+string(part)] = catalog
	return catalog
}

// Formats is how lang writes dates, times and numbers: as its pack, else its base language, else English.
func (s *Set) Formats(lang string) *Formats {
	for _, pack := range s.chain(lang) {
		if pack.Formats != nil {
			return pack.Formats
		}
	}
	return s.packs["en"].Formats
}

// Source is what the packs translate of the core on the sites (site.yaml), as a source of the definitions of a site
// (see schema.NewRegistry): it comes after the core, and the extensions and the theme may translate a text of it
// otherwise.
func (s *Set) Source() *schema.Source {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.source != nil {
		return s.source
	}
	source := &schema.Source{
		Name: "languages", Translations: map[string]map[string]string{},
		Plurals: map[string]map[string]map[string]string{},
	}
	for code, pack := range s.packs {
		for key, text := range pack.Texts[Site] {
			if source.Translations[code] == nil {
				source.Translations[code] = map[string]string{}
			}
			source.Translations[code][key] = text.String()
			if text.Forms != nil {
				if source.Plurals[code] == nil {
					source.Plurals[code] = map[string]map[string]string{}
				}
				source.Plurals[code][key] = text.Forms
			}
		}
	}
	s.source = source
	return source
}
