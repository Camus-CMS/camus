package theme

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/search"
	"github.com/camus-cms/camus/internal/site"
)

// SiteFile is the file name in the site root. It is a model of the type "site"; the underscore
// makes it non-public. As an ordinary file it is published with the rest,
// so it is versioned and can be released on its own by partial publish:
//
//	type: site
//	fields:
//	  theme: paper
//	  extensions: [club]
//	  settings: {accent: "#b00020", tagline: Notizen}
//	  translations:            # a site with more than one language: the texts of the settings in the further ones
//	    en: {tagline: Notes}
//	  synonyms:                # the words its search takes for one another, by language (see search.Synonyms)
//	    de: ["Auto, PKW, Wagen", "Obst => Apfel, Birne"]
const SiteFile = "_site.yaml"

// SiteConfig is what _site.yaml says: theme, extensions and settings of a site.
type SiteConfig struct {
	Theme      string
	Extensions []string // the extensions the site uses, in this order (the theme's own extension comes with the theme)
	Settings   map[string]any
	// Translations: the settings of the type text in the further languages of the site, language → setting → text (see
	// Manifest.CheckTranslations). A page in such a language shows them instead of those in Settings.
	Translations map[string]map[string]any
	// Meta are the metadata of the site settings: who may see the site (see package access).
	Meta map[string]any
	// Synonyms are the rules of the search of the site, as written: language → lines (see search.Synonyms).
	Synonyms map[string][]string
	// synonyms are the rules as the search uses them (see SearchSynonyms).
	synonyms *search.Synonyms
}

// SearchSynonyms returns the rules of the search of the site, without the lines that are no rule; nil for none.
func (c *SiteConfig) SearchSynonyms() *search.Synonyms {
	if c == nil {
		return nil
	}
	return c.synonyms
}

// Title is what the editorial UI calls the site: the title of its definition (see site.Site.Title), else the setting
// site_title of its theme (which feeds and e-mails name it by), else its name.
func (c *SiteConfig) Title(contentSite *site.Site) string {
	if contentSite.Title != "" {
		return contentSite.Title
	}
	if c != nil {
		if title, ok := c.Settings["site_title"].(string); ok && strings.TrimSpace(title) != "" {
			return strings.TrimSpace(title)
		}
	}
	return contentSite.Name
}

// SiteFilePath returns the resource path of the site settings.
func SiteFilePath(contentSite *site.Site) string { return path.Join(contentSite.Root, SiteFile) }

// ParseSiteConfig reads the model; error for a wrong type or structure.
func ParseSiteConfig(resourcePath string, data []byte) (*SiteConfig, error) {
	pageModel, err := model.Parse(resourcePath, data)
	if err != nil {
		return nil, err
	}
	if pageModel.Type != "site" {
		return nil, fmt.Errorf("%s: type must be \"site\", got %q", resourcePath, pageModel.Type)
	}
	cfg := &SiteConfig{Meta: pageModel.Meta}
	if t, ok := pageModel.Fields["theme"]; ok {
		s, isStr := t.(string)
		if !isStr {
			return nil, fmt.Errorf("%s: fields.theme must be a string", resourcePath)
		}
		cfg.Theme = s
	}
	switch list := pageModel.Fields["extensions"].(type) {
	case nil:
	case []any:
		for _, item := range list {
			name, isStr := item.(string)
			if !isStr || !ValidName(name) {
				return nil, fmt.Errorf("%s: fields.extensions must be a list of extension names", resourcePath)
			}
			cfg.Extensions = append(cfg.Extensions, name)
		}
	default:
		return nil, fmt.Errorf("%s: fields.extensions must be a list of extension names", resourcePath)
	}
	switch settings := pageModel.Fields["settings"].(type) {
	case nil:
	case map[string]any:
		cfg.Settings = settings
	case map[any]any:
		cfg.Settings = map[string]any{}
		for k, value := range settings {
			cfg.Settings[fmt.Sprint(k)] = value
		}
	default:
		return nil, fmt.Errorf("%s: fields.settings must be a mapping", resourcePath)
	}
	if translations, ok := pageModel.Fields["translations"]; ok && translations != nil {
		byLang, isMap := stringMap(translations)
		if !isMap {
			return nil, fmt.Errorf("%s: fields.translations must map languages to settings", resourcePath)
		}
		cfg.Translations = map[string]map[string]any{}
		for lang, values := range byLang {
			settings, isMap := stringMap(values)
			if !isMap {
				return nil, fmt.Errorf("%s: fields.translations.%s must be a mapping of settings", resourcePath, lang)
			}
			cfg.Translations[lang] = settings
		}
	}
	if synonyms, ok := pageModel.Fields["synonyms"]; ok && synonyms != nil {
		if cfg.Synonyms, ok = synonymLists(synonyms); !ok {
			return nil, fmt.Errorf("%s: fields.synonyms must map languages to lists of rules", resourcePath)
		}
		cfg.synonyms, _ = search.ParseSynonyms(cfg.Synonyms) // the editorial UI shows the lines that are no rule
	}
	return cfg, nil
}

// synonymLists reads fields.synonyms: language → lines.
func synonymLists(value any) (map[string][]string, bool) {
	byLang, ok := stringMap(value)
	if !ok {
		return nil, false
	}
	out := make(map[string][]string, len(byLang))
	for lang, lines := range byLang {
		list, isList := lines.([]any)
		if !isList && lines != nil {
			return nil, false
		}
		for _, line := range list {
			text, isText := line.(string)
			if !isText {
				return nil, false
			}
			out[lang] = append(out[lang], text)
		}
	}
	return out, true
}

// SetSynonyms sets the rules of the search of the site (language → lines; a language without any is left out).
func (c *SiteConfig) SetSynonyms(lists map[string][]string) {
	c.Synonyms = nil
	for lang, lines := range lists {
		if len(lines) == 0 {
			continue
		}
		if c.Synonyms == nil {
			c.Synonyms = map[string][]string{}
		}
		c.Synonyms[lang] = lines
	}
	c.synonyms, _ = search.ParseSynonyms(c.Synonyms)
}

// stringMap reads a mapping with text keys, however the YAML library gave it.
func stringMap(value any) (map[string]any, bool) {
	switch value := value.(type) {
	case map[string]any:
		return value, true
	case map[any]any:
		out := make(map[string]any, len(value))
		for k, v := range value {
			out[fmt.Sprint(k)] = v
		}
		return out, true
	}
	return nil, false
}

// LoadSiteConfig reads <root>/_site.yaml; if the file is missing, the configuration is empty.
func LoadSiteConfig(ctx context.Context, driver resource.Driver, contentSite *site.Site) (*SiteConfig, error) {
	resourcePath := SiteFilePath(contentSite)
	loaded, err := driver.Get(ctx, resourcePath)
	if errors.Is(err, resource.ErrNotFound) {
		return &SiteConfig{}, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseSiteConfig(resourcePath, loaded.Data)
}

// ThemeName returns the chosen theme, otherwise the built-in one.
func (c *SiteConfig) ThemeName() string {
	if c.Theme != "" {
		return c.Theme
	}
	return Builtin
}

// Marshal writes the settings as the model _site.yaml of the site.
func (c *SiteConfig) Marshal(contentSite *site.Site) ([]byte, error) {
	fields := map[string]any{}
	if c.Theme != "" {
		fields["theme"] = c.Theme
	}
	if len(c.Extensions) > 0 {
		fields["extensions"] = c.Extensions
	}
	if len(c.Settings) > 0 {
		fields["settings"] = c.Settings
	}
	if len(c.Translations) > 0 {
		fields["translations"] = c.Translations
	}
	if len(c.Synonyms) > 0 {
		fields["synonyms"] = c.Synonyms
	}
	return yaml.Marshal(&model.Model{Type: "site", Title: contentSite.Name, Meta: c.Meta, Fields: fields})
}

// ---- Check before publish -----------------------------------------------

// Problem is something that keeps a site from working with its theme (found before publishing).
type Problem struct {
	Site    string `json:"site"`
	Theme   string `json:"theme,omitempty"`
	Path    string `json:"path,omitempty"` // affected page (for schema violations), resource path
	Message string `json:"message"`
}

// Check examines, for every site: _site.yaml parsable, theme present and
// compilable, settings match the schema, extensions present and valid and
// their definitions in agreement, pages valid. This way no release with a
// broken or missing theme or extension can go live. The library is checked like a site
// (its metadata against the core).
func Check(ctx context.Context, driver resource.Driver, sites *site.Registry) ([]Problem, error) {
	var out []Problem
	loaded := map[string]*Theme{}
	failed := map[string]string{}
	for _, contentSite := range append(append([]*site.Site{}, sites.Sites()...), sites.Library()) {
		cfg, err := LoadSiteConfig(ctx, driver, contentSite)
		if err != nil { // _site.yaml is broken (not a model, wrong type, …)
			out = append(out, Problem{Site: contentSite.Name, Message: err.Error()})
			continue
		}
		name := cfg.ThemeName()
		siteTheme, ok := loaded[name]
		if !ok {
			if msg, bad := failed[name]; bad {
				out = append(out, Problem{Site: contentSite.Name, Theme: name, Message: msg})
				continue
			}
			siteTheme, err = LoadByName(ctx, driver, name)
			if err != nil {
				if !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrInvalid) {
					return nil, err
				}
				failed[name] = err.Error()
				out = append(out, Problem{Site: contentSite.Name, Theme: name, Message: err.Error()})
				continue
			}
			loaded[name] = siteTheme
		}
		for _, msg := range siteTheme.Manifest.CheckSettings(cfg.Settings) {
			out = append(out, Problem{Site: contentSite.Name, Theme: name, Message: msg})
		}
		for _, msg := range siteTheme.Manifest.CheckTranslations(cfg.Translations, contentSite) {
			out = append(out, Problem{Site: contentSite.Name, Theme: name, Message: msg})
		}
		setup, err := SetupOf(ctx, driver, cfg, siteTheme)
		if err != nil {
			return nil, err
		}
		for _, msg := range setup.Problems {
			out = append(out, Problem{Site: contentSite.Name, Theme: name, Message: msg})
		}
		probs, err := checkModels(ctx, driver, contentSite, name, setup.Registry)
		if err != nil {
			return nil, err
		}
		out = append(out, probs...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Site < out[j].Site })
	return out, nil
}

const maxModelProblems = 200

// checkModels checks all models of a site against the definitions that apply for it (the core and its theme), and the
// metadata of its files and folders against theirs. This way no page goes live whose required fields are missing or
// whose times and links are invalid (e.g. an event without a start).
func checkModels(
	ctx context.Context,
	driver resource.Driver,
	contentSite *site.Site,
	themeName string,
	reg *schema.Registry,
) ([]Problem, error) {
	var out []Problem
	err := resource.WalkFiles(ctx, driver, contentSite.Root, func(resourcePath string) error {
		isMeta := model.IsMetaFile(resourcePath)
		if !model.IsModelFile(resourcePath) && !isMeta || len(out) >= maxModelProblems {
			return nil
		}
		loaded, err := driver.Get(ctx, resourcePath)
		if err != nil {
			return nil
		}
		if isMeta {
			values, err := model.ParseMeta(resourcePath, loaded.Data)
			if err != nil { // reported by the link check
				return nil
			}
			_, folder, _ := model.MetaSubject(resourcePath)
			for _, msg := range reg.CheckMeta(values, folder, contentSite.Location()) {
				out = append(
					out,
					Problem{
						Site:    contentSite.Name,
						Theme:   themeName,
						Path:    resourcePath,
						Message: resourcePath + ": " + msg,
					},
				)
			}
			return nil
		}
		mod, err := model.Parse(resourcePath, loaded.Data)
		if err != nil { // invalid models are reported by the link check
			return nil
		}
		for _, msg := range reg.CheckModel(mod, contentSite.Location()) {
			out = append(
				out,
				Problem{
					Site:    contentSite.Name,
					Theme:   themeName,
					Path:    resourcePath,
					Message: resourcePath + ": " + msg,
				},
			)
		}
		return nil
	})
	return out, err
}
