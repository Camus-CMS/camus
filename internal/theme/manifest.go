package theme

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
)

// SettingDef describes a setting offered by the theme. The values per site are in <site-root>/_site.yaml.
type SettingDef struct {
	Type        string   `yaml:"type"        json:"type"` // text | boolean | select | color | number | image
	Default     any      `yaml:"default"     json:"default,omitempty"`
	Options     []string `yaml:"options"     json:"options,omitempty"` // select only
	Description string   `yaml:"description" json:"description,omitempty"`
	// Contrast: color only, what the color stands with in the pages (see Contrast)
	Contrast []Contrast `yaml:"contrast" json:"contrast,omitempty"`
}

// Contrast is a color a color setting stands with in the pages of the theme, in its light scheme (a dark one the theme
// derives from it itself): text in the color on a background, or text on the color. The editorial UI shows the
// contrast of the color chosen with each and warns below what WCAG 2.1 asks of text, 4.5:1 (1.4.3), so that whoever
// chooses a color sees what it does to the people who read it.
type Contrast struct {
	// Against: the other color, "#ffffff", or the name of another color setting of the theme
	Against string `yaml:"against" json:"against"`
	// Darken: how much black, in percent, the theme mixes into the color for it (as color-mix in srgb does); 0: none
	Darken int `yaml:"darken" json:"darken,omitempty"`
	// Use: what the color is used for there, for the editorial UI ("Links and text in the accent color on the page")
	Use string `yaml:"use" json:"use,omitempty"`
}

// Manifest is the content of theme.yaml.
type Manifest struct {
	Title       string `yaml:"title"       json:"title"`
	Version     string `yaml:"version"     json:"version"`
	Description string `yaml:"description" json:"description,omitempty"`
	Author      string `yaml:"author"      json:"author,omitempty"`
	// the license, the homepage, the versions of Camus and the icon of the theme as a package
	PackageFields `yaml:",inline"`
	// fixed configuration of the theme, .Config in templates
	Config   map[string]any        `yaml:"config"   json:"config,omitempty"`
	Settings map[string]SettingDef `yaml:"settings" json:"settings,omitempty"`
	// Styles: the styles of blocks and of spans of running text the theme gives a look (see Styles)
	Styles StyleSet `yaml:"styles" json:"styles"`
	// Translations carries the texts the theme shows in the editorial UI (descriptions of its settings, placeholders of
	// its templates) in further languages: language code → text as written in this file → translated text. They overlay
	// those of the core and the extensions entry by entry; a text without a translation stays as written.
	Translations map[string]map[string]string `yaml:"translations" json:"translations,omitempty"`

	// Types, Elements, their categories, Meta and what extends them are only read to say where they belong: a theme
	// decides how things look, the types come from the core and from extensions (types.yaml of an extension, which can
	// bring the theme along).
	Types             map[string]any `yaml:"types"              json:"-"`
	Elements          map[string]any `yaml:"elements"           json:"-"`
	ElementCategories []any          `yaml:"element_categories" json:"-"`
	Meta              []any          `yaml:"meta"               json:"-"`
	Extend            map[string]any `yaml:"extend"             json:"-"`
	ExtendElements    map[string]any `yaml:"extend_elements"    json:"-"`
}

// Source returns what the theme adds to the definitions of a site: its translations, for a schema.Registry.
func (m *Manifest) Source(name string) *schema.Source {
	return &schema.Source{Name: name, Translations: m.Translations}
}

var colorRe = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// ParseManifest reads a theme.yaml and checks it.
func ParseManifest(data []byte) (*Manifest, error) {
	var m Manifest
	if err := yaml.UnmarshalWithOptions(data, &m, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("theme.yaml: %w", err)
	}
	return &m, nil
}

// Problems checks the manifest itself (required fields, types, defaults).
func (m *Manifest) Problems() []string {
	var out []string
	if strings.TrimSpace(m.Version) == "" {
		out = append(out, "theme.yaml: version is required")
	}
	for _, name := range sortedKeys(m.Settings) {
		def := m.Settings[name]
		switch def.Type {
		case "text", "boolean", "color", "number", "image":
		case "select":
			if len(def.Options) == 0 {
				out = append(out, fmt.Sprintf("setting %q: type select needs options", name))
			}
		default:
			out = append(
				out,
				fmt.Sprintf("setting %q: unknown type %q (text|boolean|select|color|number|image)", name, def.Type),
			)
			continue
		}
		if def.Default != nil {
			if err := checkValue(def, def.Default); err != nil {
				out = append(out, fmt.Sprintf("setting %q: invalid default: %v", name, err))
			}
		}
		out = append(out, m.contrastProblems(name, def)...)
	}
	if len(m.Types)+len(m.Elements)+len(m.ElementCategories)+len(m.Meta)+len(m.Extend)+len(m.ExtendElements) > 0 {
		out = append(
			out,
			"theme.yaml: types, elements, their categories, meta and what extends them belong to an extension "+
				"(types.yaml in /extensions/<name>/, which can bring the theme along), not to a theme",
		)
	}
	out = append(out, m.Styles.problems()...)
	out = append(out, m.PackageFields.Problems("theme.yaml")...)
	return append(out, m.Source("theme").Problems()...)
}

// contrastProblems checks what a setting says it stands with: only a color does, with a color or another color
// setting, and darkened by 0 to 100 percent.
func (m *Manifest) contrastProblems(name string, def SettingDef) []string {
	if len(def.Contrast) > 0 && def.Type != "color" {
		return []string{fmt.Sprintf("setting %q: only a color has a contrast", name)}
	}
	var out []string
	for i, pair := range def.Contrast {
		other, isSetting := m.Settings[pair.Against]
		switch {
		case colorRe.MatchString(pair.Against):
		case isSetting && other.Type == "color" && pair.Against != name:
		default:
			out = append(out, fmt.Sprintf("setting %q: contrast %d: against %q is neither a color like #ffffff nor "+
				"another color setting", name, i+1, pair.Against))
		}
		if pair.Darken < 0 || pair.Darken > 100 {
			out = append(out, fmt.Sprintf("setting %q: contrast %d: darken %d is not between 0 and 100 (percent)",
				name, i+1, pair.Darken))
		}
	}
	return out
}

func checkValue(def SettingDef, value any) error {
	switch def.Type {
	case "text", "image":
		if _, ok := value.(string); !ok {
			return fmt.Errorf("must be a string")
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("must be true or false")
		}
	case "number":
		switch value.(type) {
		case int, int64, uint64, float64:
		default:
			return fmt.Errorf("must be a number")
		}
	case "color":
		if s, ok := value.(string); !ok || !colorRe.MatchString(s) {
			return fmt.Errorf("must be a color like #1a1a1a")
		}
	case "select":
		s, ok := value.(string)
		if !ok {
			return fmt.Errorf("must be a string")
		}
		for _, o := range def.Options {
			if o == s {
				return nil
			}
		}
		return fmt.Errorf("must be one of %s", strings.Join(def.Options, ", "))
	}
	return nil
}

// CheckSettings checks the setting values of a site against the schema.
func (m *Manifest) CheckSettings(values map[string]any) []string {
	var out []string
	for _, k := range sortedKeys(values) {
		def, ok := m.Settings[k]
		if !ok {
			out = append(out, fmt.Sprintf("setting %q is not offered by this theme", k))
			continue
		}
		if err := checkValue(def, values[k]); err != nil {
			out = append(out, fmt.Sprintf("setting %q: %v", k, err))
		}
	}
	return out
}

// CheckTranslations checks the texts of the settings in further languages (SiteConfig.Translations): each language is
// one of the site's other than its default (whose texts are the settings themselves), and each value the text of a
// setting of the type text.
func (m *Manifest) CheckTranslations(translations map[string]map[string]any, contentSite *site.Site) []string {
	var out []string
	for _, lang := range sortedKeys(translations) {
		if !contentSite.IsLanguageFolder(lang) {
			out = append(out, fmt.Sprintf("translations: %q is no further language of the site", lang))
			continue
		}
		for _, k := range sortedKeys(translations[lang]) {
			def, ok := m.Settings[k]
			switch {
			case !ok:
				out = append(out, fmt.Sprintf("translations.%s: setting %q is not offered by this theme", lang, k))
			case def.Type != "text":
				out = append(out, fmt.Sprintf(
					"translations.%s: setting %q is no text and the same in every language", lang, k))
			default:
				if _, isText := translations[lang][k].(string); !isText {
					out = append(out, fmt.Sprintf("translations.%s: setting %q must be a text", lang, k))
				}
			}
		}
	}
	return out
}

// ResolveIn is Resolve for a page in a further language: the texts translated into it (translated, see
// SiteConfig.Translations) replace those of the settings. Values that are no text of a text setting are ignored.
func (m *Manifest) ResolveIn(values, translated map[string]any) map[string]any {
	out := m.Resolve(values)
	for k, value := range translated {
		if text, isText := value.(string); isText && text != "" && m.Settings[k].Type == "text" {
			out[k] = text
		}
	}
	return out
}

// Resolve returns defaults, overlaid by valid values of the site. Invalid
// or unknown values are ignored at runtime (at publish they are an error).
func (m *Manifest) Resolve(values map[string]any) map[string]any {
	out := map[string]any{}
	for k, d := range m.Settings {
		if d.Default != nil {
			out[k] = d.Default
		}
		if value, ok := values[k]; ok && checkValue(d, value) == nil {
			out[k] = value
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
