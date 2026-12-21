package langpack

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
)

// Translating in the editorial UI: the texts of Camus in a part, each with what a language has for it and what another
// language has as a reference; one text changed in the file of a part, checked as Load checks it; language.yaml and
// formats.yaml as a whole. The template (see Template) is the same work in a ZIP, for those who translate in a file.

// Entry is a text of Camus as a translator sees it.
type Entry struct {
	Key string `json:"key"` // the English text, or the key in a part that goes by key
	// English: the English text in a part that goes by key, a string or its forms; in the others the key is the text.
	English any `json:"english,omitempty"`
	// Plural: the text has a number in it, and its translation a form for each plural category of the language.
	Plural    bool `json:"plural,omitempty"`
	Reference any  `json:"reference,omitempty"` // the text in the language beside it, where it has one
	Text      any  `json:"text,omitempty"`      // the translation the language has now
}

// Entries are the texts of Camus in a part, in the order of the template (see camusTexts), with what the set has for
// each in lang, and in reference ("" for none). A text has forms where the English or the German pack has forms for
// it: the German pack has every text of the editorial UI, those with a number in them by their forms.
func (s *Set) Entries(lang string, part Part, reference string) []Entry {
	own, beside, german := s.Pack(lang), s.Pack(reference), s.Pack("de")
	keys := camusTexts(part)
	out := make([]Entry, 0, len(keys))
	for _, key := range keys {
		entry := Entry{Key: key}
		source := Text{Plain: key}
		if part.Keyed() {
			source = s.Pack("en").Texts[part][key]
			entry.English = source.Value()
		}
		entry.Plural = source.Forms != nil || german != nil && german.Texts[part][key].Forms != nil
		if beside != nil && reference != lang {
			if text := beside.Texts[part][key]; !text.Empty() {
				entry.Reference = text.Value()
			}
		}
		if own != nil {
			if text := own.Texts[part][key]; !text.Empty() {
				entry.Text = text.Value()
			}
		}
		out = append(out, entry)
	}
	return out
}

// Forms are the forms a text with a number in it has in lang: the plural categories of its whole numbers, "other"
// among them, in the order zero, one, two, few, many, other.
func Forms(lang string) []string { return categories(lang) }

// ErrNoText is a key that is no text of Camus in its part.
var ErrNoText = errors.New("no text of Camus")

// CheckText says what is wrong with text as the translation of key in part, as Load would leave it out: a key that is
// no text of Camus, forms that are no plural categories or lack "other", placeholders that are not those of the English
// text. An empty text is none: it takes the translation away.
func CheckText(part Part, key string, text Text) error {
	if !slices.Contains(camusTexts(part), key) {
		return fmt.Errorf("%s: %q: %w", part.File(), key, ErrNoText)
	}
	if text.Empty() {
		return nil
	}
	if problem := text.problem(); problem != "" {
		return errors.New(problem)
	}
	source := Text{Plain: key}
	if part.Keyed() {
		source = english().Texts[part][key]
	}
	if problem := keepsPlaceholders(source, text); problem != "" {
		return errors.New(problem)
	}
	return nil
}

// TextOf reads a text as the editorial UI sends it (JSON): a string, or its forms; null, a blank string and forms left
// blank are none. A form left blank is left out, so that no number shows nothing.
func TextOf(value any) (Text, error) {
	if value == nil {
		return Text{}, nil
	}
	if forms, ok := value.(map[string]any); ok {
		filled := map[string]any{}
		for key, form := range forms {
			if s, ok := form.(string); !ok || strings.TrimSpace(s) != "" {
				filled[key] = form
			}
		}
		if len(filled) == 0 {
			return Text{}, nil
		}
		value = filled
	}
	text, err := textOf(value)
	if err != nil {
		return Text{}, err
	}
	if strings.TrimSpace(text.Plain) == "" && text.Forms == nil {
		return Text{}, nil
	}
	return text, nil
}

// SetText is the file of a part (data, nil for none) with text as the translation of key, or without one where text is
// empty. The file is written anew: the texts of Camus in the order of the template, then those it has besides them
// (the texts of what a program adds to the UI), each as the template writes it; its comments are not kept, and an
// entry that is no text at all is left out.
func SetText(data []byte, part Part, key string, text Text) ([]byte, error) {
	var entries yaml.MapSlice
	if len(data) > 0 {
		if err := yaml.Unmarshal(data, &entries); err != nil {
			return nil, fmt.Errorf("langpack: %s: %w", part.File(), err)
		}
	}
	texts := map[string]Text{}
	var besides []string
	known := camusTexts(part)
	for _, entry := range entries {
		entryKey, ok := entry.Key.(string)
		if !ok {
			continue
		}
		entryText, err := textOf(plain(entry.Value))
		if err != nil || entryText.Empty() {
			continue
		}
		if _, twice := texts[entryKey]; !twice && !slices.Contains(known, entryKey) {
			besides = append(besides, entryKey)
		}
		texts[entryKey] = entryText
	}
	if text.Empty() {
		delete(texts, key)
	} else {
		texts[key] = text
	}
	var out strings.Builder
	if part.Keyed() {
		fmt.Fprintf(&out, "# %s: each text by its key (see the template of the language for the English one).\n",
			part.File())
	} else {
		fmt.Fprintf(&out, "# %s: the English text → its translation.\n", part.File())
	}
	for _, entryKey := range slices.Concat(known, besides) {
		if entryText, ok := texts[entryKey]; ok {
			fmt.Fprintf(&out, "%s: %s\n", quote(entryKey), value(entryText))
		}
	}
	return []byte(out.String()), nil
}

// CheckFormats says what is wrong with formats.yaml as data, as Load would leave it out; nil for nothing.
func CheckFormats(data []byte) []string {
	_, problems := readFormats(data)
	return problems
}

// YAML is language.yaml for the pack info describes, as the template writes it; an error says what is wrong with its
// fields.
func (i Info) YAML() ([]byte, error) {
	if problem := i.problem(); problem != "" {
		return nil, fmt.Errorf("langpack: %s: %s", Manifest, problem)
	}
	return templateManifest(i.Code, &Pack{Info: i}), nil
}
