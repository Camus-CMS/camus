package langpack

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/goccy/go-yaml"
)

// MarshalYAML writes a text as Text.UnmarshalYAML reads it: a string, or the forms.
func (t Text) MarshalYAML() (any, error) { return t.Value(), nil }

// Texts of Camus: the English texts of each part, in the order of the files of the built-in packs (those by English
// text as the German pack has them, which its tests keep complete; those by key as the English one has them). They
// are read once: every text a translator saves is checked against them. The caller does not change the list.
func camusTexts(part Part) []string {
	textsOfCamus.once.Do(func() {
		textsOfCamus.parts = map[Part][]string{}
		for _, part := range Parts {
			textsOfCamus.parts[part] = readCamusTexts(part)
		}
	})
	return textsOfCamus.parts[part]
}

var textsOfCamus struct {
	once  sync.Once
	parts map[Part][]string
}

func readCamusTexts(part Part) []string {
	code := "de"
	if part.Keyed() {
		code = "en"
	}
	data, err := fs.ReadFile(builtinFS, "builtin/"+code+"/"+part.File())
	if err != nil {
		return nil
	}
	var entries yaml.MapSlice
	if err := yaml.Unmarshal(data, &entries); err != nil {
		return nil
	}
	keys := make([]string, 0, len(entries))
	for _, entry := range entries {
		if key, ok := entry.Key.(string); ok {
			keys = append(keys, key)
		}
	}
	return keys
}

// Coverage is how much of the texts of Camus a pack translates: per part, how many it has and how many there are.
type Coverage map[Part][2]int

// Translated and Total add the parts up.
func (c Coverage) Translated() (n int) {
	for _, counts := range c {
		n += counts[0]
	}
	return n
}

// Total is how many texts there are in all.
func (c Coverage) Total() (n int) {
	for _, counts := range c {
		n += counts[1]
	}
	return n
}

// CoverageOf counts what a pack translates of the texts of Camus (see camusTexts); texts of its own (those of what a
// program adds to the UI, say) do not count.
func CoverageOf(pack *Pack) Coverage {
	out := Coverage{}
	for _, part := range Parts {
		texts := camusTexts(part)
		translated := 0
		for _, key := range texts {
			if !pack.Texts[part][key].Empty() {
				translated++
			}
		}
		out[part] = [2]int{translated, len(texts)}
	}
	return out
}

// categories are the plural categories lang uses for whole numbers, and "other" (which a text needs), in the order of
// pluralKeys.
func categories(lang string) []string {
	seen := map[string]bool{"other": true}
	for n := 0; n <= 1000; n++ {
		seen[Category(lang, n)] = true
	}
	for _, n := range []int{10_000, 100_000, 1_000_000, 1_000_000_000} {
		seen[Category(lang, n)] = true
	}
	return slices.DeleteFunc(slices.Clone(pluralKeys), func(key string) bool { return !seen[key] })
}

// Template is a pack to translate Camus into the language code, as a ZIP archive with the folder of the pack (named
// like the code) at its top: language.yaml to complete, and a file for each part with every text of Camus, each with
// the translation the set has already (where it has a pack of code), else an empty one, and the English and the German
// text in a comment above; formats.yaml as the set has it for code, else as English has it, to adapt. A text with a
// number in it has a form for each plural category of the language. What stays empty shows in English.
func (s *Set) Template(code string) ([]byte, error) {
	if !codeRe.MatchString(code) {
		return nil, fmt.Errorf("langpack: %q is no language code (like fr or pt-BR)", code)
	}
	own := s.Pack(code)
	files := map[string][]byte{Manifest: templateManifest(code, own)}
	for _, part := range Parts {
		files[part.File()] = s.templateTexts(code, part, own)
	}
	formats, _, err := s.FormatsOf(code)
	if err != nil {
		return nil, err
	}
	files[FormatsFile] = formats
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		entry, err := archive.CreateHeader(&zip.FileHeader{
			Name: code + "/" + name, Method: zip.Deflate, Modified: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		})
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// FormatsOf is formats.yaml of the language code as a translator starts from it: how the pack the set has for code
// writes dates, times and numbers (own), else how English writes them, with the comments that say what each pattern
// fills in, to adapt.
func (s *Set) FormatsOf(code string) (data []byte, own bool, err error) {
	if pack := s.Pack(code); pack != nil && pack.Formats != nil {
		data, err := yaml.Marshal(pack.Formats)
		if err != nil {
			return nil, false, err
		}
		head := "# How the language writes dates, times and numbers (see the English pack for what each says).\n"
		return append([]byte(head), data...), true, nil
	}
	data, err = fs.ReadFile(builtinFS, "builtin/en/"+FormatsFile)
	if err != nil {
		return nil, false, err
	}
	return append([]byte("# As English writes them: to adapt to the language.\n"), data...), false, nil
}

// templateManifest is language.yaml of a template: that of the pack the set has, else one to complete.
func templateManifest(code string, own *Pack) []byte {
	info := Info{Code: code, Version: "0.1.0"}
	if own != nil {
		info = own.Info
	}
	var out strings.Builder
	out.WriteString("# The pack: the code of its language, its name in that language as the choice of languages\n" +
		"# shows it (\"Français\"), its version, and who made it under which license.\n")
	for _, field := range []struct{ name, value string }{
		{"code", info.Code},
		{"name", info.Name},
		{"version", info.Version},
		{"description", info.Description},
		{"author", info.Author},
		{"license", info.License},
		{"homepage", info.Homepage},
		{"camus", info.Camus},
	} {
		fmt.Fprintf(&out, "%s: %s\n", field.name, quote(field.value))
	}
	return []byte(out.String())
}

// templateTexts is the file of a part in a template.
func (s *Set) templateTexts(code string, part Part, own *Pack) []byte {
	var out strings.Builder
	if part.Keyed() {
		fmt.Fprintf(&out, "# %s: each text by its key; the English and the German text stand above it.\n", part.File())
	} else {
		fmt.Fprintf(&out, "# %s: the English text → its translation; the German one stands above it.\n", part.File())
	}
	out.WriteString("# An empty translation shows in English. A text with a number in it ({n}) has a form for each\n" +
		"# plural category of the language; \"=1\" may give one of its own to a single number.\n")
	forms := categories(code)
	german := s.Pack("de")
	for _, key := range camusTexts(part) {
		out.WriteString("\n")
		source := Text{Plain: key}
		if part.Keyed() {
			source = s.Pack("en").Texts[part][key]
			fmt.Fprintf(&out, "# en: %s\n", value(source))
		}
		example := german.Texts[part][key]
		if code != "de" && !example.Empty() {
			fmt.Fprintf(&out, "# de: %s\n", value(example))
		}
		var translated Text
		if own != nil {
			translated = own.Texts[part][key]
		}
		if translated.Forms == nil && (source.Forms != nil || example.Forms != nil) {
			empty := map[string]string{}
			for _, form := range forms {
				empty[form] = ""
			}
			translated = Text{Forms: empty}
		}
		fmt.Fprintf(&out, "%s: %s\n", quote(key), value(translated))
	}
	return []byte(out.String())
}

// quote writes a string as YAML reads it in double quotes.
func quote(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

// value writes a text as a YAML value: a string in quotes, or the forms in braces, in the order of pluralKeys.
func value(text Text) string {
	if text.Forms == nil {
		return quote(text.Plain)
	}
	keys := make([]string, 0, len(text.Forms))
	for key := range text.Forms {
		keys = append(keys, key)
	}
	rank := func(key string) int { return slices.Index(pluralKeys, key) } // a single number ("=1", -1) first
	slices.SortFunc(keys, func(a, b string) int {
		if rank(a) != rank(b) {
			return rank(a) - rank(b)
		}
		return strings.Compare(a, b)
	})
	parts := make([]string, len(keys))
	for i, key := range keys {
		parts[i] = quote(key) + ": " + quote(text.Forms[key])
	}
	return "{" + strings.Join(parts, ", ") + "}"
}
