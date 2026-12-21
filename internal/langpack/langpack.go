// Package langpack reads the language packs of Camus: what Camus says itself, in one language. Camus is written in
// English; a pack holds the translations of its texts into another language, in a folder with a file for each place
// they show:
//
//	language.yaml   the pack: the code of its language ("fr", "pt-BR"), its name in that language, who made it
//	editorial.yaml  the editorial UI: its English text → the translation
//	signin.yaml     the sign-in pages of the editorial server: English text → translation
//	editors.yaml    the e-mails to the editors: key → text
//	site.yaml       what the core shows on the sites, and its page types and fields in the editorial UI:
//	                English text → translation
//	visitors.yaml   the account pages and the e-mails to visitors: key → text
//	formats.yaml    how the language writes dates, times and numbers (see Formats)
//
// Every file but language.yaml may be left out, and so may every text: what a pack lacks shows in English. A text with
// a number in it may have a form for each plural category of the language and for single numbers (see Text). A pack
// holds data only, no code: its texts are escaped wherever they show, and Load checks that each keeps the placeholders
// of its English text ("{name}").
//
// English and German are built in (builtin/, see Builtin): the English pack has the texts that go by key and the
// formats; the English texts of the other files are their keys. A pack installed for a language that is built in, or
// for one of its regions (de-CH), overlays it text by text (see NewSet).
package langpack

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/semver"
)

// Manifest is the file that describes a pack, at its root.
const Manifest = "language.yaml"

// FormatsFile holds how the language writes dates, times and numbers.
const FormatsFile = "formats.yaml"

// Part is a part of the texts of Camus, the texts of one file of a pack.
type Part string

// The parts of the texts.
const (
	Editorial Part = "editorial" // the editorial UI, by English text
	SignIn    Part = "signin"    // the sign-in pages of the editorial server, by English text
	Site      Part = "site"      // what the core shows on the sites, by English text
	Visitors  Part = "visitors"  // the account pages and the e-mails to visitors, by key
	Editors   Part = "editors"   // the e-mails to the editors, by key
)

// Parts are the parts, in the order of their files in a pack.
var Parts = []Part{Editorial, SignIn, Site, Visitors, Editors}

// File is the file of a pack that holds the texts of the part.
func (p Part) File() string { return string(p) + ".yaml" }

// Keyed says whether the texts of the part go by key, their English texts being those of the English pack; the others
// go by their English text.
func (p Part) Keyed() bool { return p == Visitors || p == Editors }

// Info is what language.yaml says of a pack.
type Info struct {
	Code        string `yaml:"code"        json:"code"`                  // the language: "fr", "pt-BR"
	Name        string `yaml:"name"        json:"name"`                  // its name in itself: "Français"
	Version     string `yaml:"version"     json:"version,omitempty"`     // of the pack, semantic ("1.2.0")
	Description string `yaml:"description" json:"description,omitempty"` // a sentence on the pack
	Author      string `yaml:"author"      json:"author,omitempty"`
	License     string `yaml:"license"     json:"license,omitempty"`  // an SPDX expression, such as "CC-BY-4.0"
	Homepage    string `yaml:"homepage"    json:"homepage,omitempty"` // an address of http or https
	Camus       string `yaml:"camus"       json:"camus,omitempty"`    // the versions of Camus it is made for (">=1.4")
}

// codeRe is a language code as the sites name them: a language and an optional region.
var codeRe = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z]{2})?$`)

// Pack is a language pack as Load reads it.
type Pack struct {
	Info  Info
	Texts map[Part]map[string]Text // the texts of each part that the pack has
	// Formats: how the language writes dates, times and numbers; nil where the pack has no formats.yaml (or a broken
	// one: see Problems), and those of its base language or English apply.
	Formats *Formats
	// Problems: what is wrong with the pack, in words; the texts and formats concerned are left out.
	Problems []string
}

// Text is a text of a pack: one for every number (Plain), or a form for each plural category of the language (the
// cardinal ones of CLDR: zero, one, two, few, many, other) and for single numbers ("=1"): "other" is the one for any
// number the others leave out. The forms of a text go to the number in it, {n}:
//
//	"{n} files": {one: "{n} Datei", other: "{n} Dateien"}
//	"Every {n} days": {"=1": "Ежедневно", one: "Каждый {n} день", few: "Каждые {n} дня", other: "Каждые {n} дней"}
type Text struct {
	Plain string
	Forms map[string]string
}

// pluralKeys are the keys a form of a text may have besides "=n".
var pluralKeys = []string{"zero", "one", "two", "few", "many", "other"}

// Empty says whether the text says nothing.
func (t Text) Empty() bool { return t.Plain == "" && len(t.Forms) == 0 }

// String is the text for any number: the plain one, or the form "other".
func (t Text) String() string {
	if t.Forms != nil {
		return t.Forms["other"]
	}
	return t.Plain
}

// For is the text for a number in lang: the form for the number itself, else that of its plural category, else
// "other"; a plain text for every number.
func (t Text) For(lang string, count int) string {
	if t.Forms == nil {
		return t.Plain
	}
	if form, ok := t.Forms["="+strconv.Itoa(count)]; ok {
		return form
	}
	if form, ok := t.Forms[Category(lang, count)]; ok {
		return form
	}
	return t.Forms["other"]
}

// Value is the text as the editorial UI takes it (JSON): a string, or the forms.
func (t Text) Value() any {
	if t.Forms != nil {
		return t.Forms
	}
	return t.Plain
}

// UnmarshalYAML reads a text: a string, or a map of forms (see Text). Forms are checked by Load.
func (t *Text) UnmarshalYAML(data []byte) error {
	var value any
	if err := yaml.Unmarshal(data, &value); err != nil {
		return err
	}
	read, err := textOf(value)
	*t = read
	return err
}

// textOf reads a text from what YAML gave: a string, or a map of forms whose values are strings.
func textOf(value any) (Text, error) {
	switch typed := value.(type) {
	case nil:
		return Text{}, nil
	case string:
		return Text{Plain: typed}, nil
	case map[string]any:
		forms := make(map[string]string, len(typed))
		for key, form := range typed {
			s, ok := form.(string)
			if !ok {
				return Text{}, fmt.Errorf("the form %q is no text in quotes", key)
			}
			if s != "" { // an empty form is one not translated yet
				forms[key] = s
			}
		}
		if len(forms) == 0 {
			return Text{}, nil
		}
		return Text{Forms: forms}, nil
	}
	return Text{}, errors.New("is no text in quotes and no forms")
}

// Load reads the pack in fsys (language.yaml at its root). An error: there is no language.yaml, or it cannot be read
// or names no language; what is wrong with the texts and the formats is in Pack.Problems.
func Load(fsys fs.FS) (*Pack, error) { return load(fsys, english()) }

// load is Load, checked against the English pack (none: the English pack itself).
func load(fsys fs.FS, english *Pack) (*Pack, error) {
	data, err := fs.ReadFile(fsys, Manifest)
	if err != nil {
		return nil, fmt.Errorf("langpack: %s: %w", Manifest, err)
	}
	pack := &Pack{Texts: map[Part]map[string]Text{}}
	if err := yaml.UnmarshalWithOptions(data, &pack.Info, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("langpack: %s: %w", Manifest, err)
	}
	if problem := pack.Info.problem(); problem != "" {
		return nil, fmt.Errorf("langpack: %s: %s", Manifest, problem)
	}
	for _, part := range Parts {
		data, err := fs.ReadFile(fsys, part.File())
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("langpack: %s: %w", part.File(), err)
		}
		texts, problems := readTexts(part, data)
		pack.Texts[part], pack.Problems = texts, append(pack.Problems, problems...)
	}
	switch data, err := fs.ReadFile(fsys, FormatsFile); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("langpack: %s: %w", FormatsFile, err)
	default:
		formats, problems := readFormats(data)
		if formats != nil {
			formats.code = pack.Info.Code
		}
		pack.Formats, pack.Problems = formats, append(pack.Problems, problems...)
	}
	if english != nil {
		pack.Problems = append(pack.Problems, pack.check(english)...)
	}
	return pack, nil
}

// problem says what is wrong with the fields of language.yaml; "" for nothing.
func (i Info) problem() string {
	switch {
	case !codeRe.MatchString(i.Code):
		return fmt.Sprintf("code %q is no language code (like fr or pt-BR)", i.Code)
	case strings.TrimSpace(i.Name) == "":
		return "the name of the language is missing"
	}
	if i.Version != "" {
		if _, err := semver.Parse(i.Version); err != nil {
			return fmt.Sprintf("version: %v", err)
		}
	}
	if i.Camus != "" {
		if _, err := semver.ParseRange(i.Camus); err != nil {
			return fmt.Sprintf("camus: %v", err)
		}
	}
	if i.Homepage != "" && !strings.HasPrefix(i.Homepage, "https://") && !strings.HasPrefix(i.Homepage, "http://") {
		return fmt.Sprintf("homepage %q is no address of http or https", i.Homepage)
	}
	return ""
}

// readTexts reads the texts of a part: a map whose keys are texts (or keys) in quotes and whose values are texts (see
// Text). An entry that is not one is a problem and left out; so is a text without anything in it.
func readTexts(part Part, data []byte) (map[string]Text, []string) {
	var entries yaml.MapSlice
	if err := yaml.Unmarshal(data, &entries); err != nil {
		return nil, []string{fmt.Sprintf("%s: %v", part.File(), err)}
	}
	texts := make(map[string]Text, len(entries))
	var problems []string
	for _, entry := range entries {
		key, ok := entry.Key.(string)
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: %v: a text must be in quotes", part.File(), entry.Key))
			continue
		}
		text, err := textOf(plain(entry.Value))
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %q %v", part.File(), key, err))
			continue
		}
		if problem := text.problem(); problem != "" {
			problems = append(problems, fmt.Sprintf("%s: %q: %s", part.File(), key, problem))
			continue
		}
		if _, twice := texts[key]; twice {
			problems = append(problems, fmt.Sprintf("%s: %q appears twice", part.File(), key))
		}
		if !text.Empty() {
			texts[key] = text
		}
	}
	return texts, problems
}

// plain turns the maps YAML gives for forms (yaml.MapSlice inside a MapSlice) into map[string]any.
func plain(value any) any {
	if slice, ok := value.(yaml.MapSlice); ok {
		out := make(map[string]any, len(slice))
		for _, item := range slice {
			out[fmt.Sprint(item.Key)] = item.Value
		}
		return out
	}
	return value
}

// problem says what is wrong with the forms of a text; "" for nothing.
func (t Text) problem() string {
	if t.Forms == nil {
		return ""
	}
	if _, ok := t.Forms["other"]; !ok {
		return `the forms need one for "other"`
	}
	for key := range t.Forms {
		if !slices.Contains(pluralKeys, key) && !numberKey.MatchString(key) {
			return fmt.Sprintf(`%q is no form (zero, one, two, few, many, other, or "=1" for a number)`, key)
		}
	}
	return ""
}

// numberKey is the key of the form of a single number.
var numberKey = regexp.MustCompile(`^=\d+$`)

// check compares the texts of the pack with the English ones: a text that goes by key needs one of the English pack,
// and every text keeps the placeholders of its English text. What does not is a problem and left out.
func (p *Pack) check(english *Pack) []string {
	var problems []string
	for _, part := range Parts {
		for _, key := range sortedKeys(p.Texts[part]) {
			source := Text{Plain: key}
			if part.Keyed() {
				var ok bool
				if source, ok = english.Texts[part][key]; !ok {
					problems = append(problems, fmt.Sprintf("%s: %q is no text of Camus", part.File(), key))
					delete(p.Texts[part], key)
					continue
				}
			}
			if problem := keepsPlaceholders(source, p.Texts[part][key]); problem != "" {
				problems = append(problems, fmt.Sprintf("%s: %q: %s", part.File(), key, problem))
				delete(p.Texts[part], key)
			}
		}
	}
	return problems
}

// keepsPlaceholders says what a translation does wrong with the placeholders of its source; "" for nothing. The forms
// of a text may leave out the number ({n}), as "One file" does.
func keepsPlaceholders(source, translated Text) string {
	want := placeholders(source.String())
	forms := translated.Forms
	if forms == nil {
		forms = map[string]string{"": translated.Plain}
	}
	for key, form := range forms {
		got := placeholders(form)
		if translated.Forms != nil || source.Forms != nil {
			want, got = without(want, "{n}"), without(got, "{n}")
		}
		if !slices.Equal(want, got) {
			where := ""
			if key != "" {
				where = " (" + key + ")"
			}
			return fmt.Sprintf("the translation%s has the placeholders %v, the text %v", where, got, want)
		}
	}
	return ""
}

var placeholderRe = regexp.MustCompile(`\{\w+\}`)

// placeholders are the placeholders of a text, each once, sorted.
func placeholders(s string) []string {
	found := placeholderRe.FindAllString(s, -1)
	sort.Strings(found)
	return slices.Compact(found)
}

func without(list []string, drop string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == drop })
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
