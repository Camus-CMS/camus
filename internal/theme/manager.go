package theme

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sync"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
)

// Resolved is the theme that applies for a site and a request, together with its settings and the extensions the site
// uses.
type Resolved struct {
	Theme    *Theme
	Settings map[string]any // defaults of the theme, overlaid by _site.yaml
	// Localized: the settings for the pages of each further language that translates some of them (see
	// SiteConfig.Translations); a language without any shows Settings.
	Localized map[string]map[string]any
	// DefaultTexts: the text settings the site keeps at the theme's default, by name, with that text, which SettingsIn
	// gives a page in its language.
	DefaultTexts map[string]string
	// in the order they apply (see ExtensionNames); their views stand in where the theme has none
	Extensions []*Extension
	// SwitchedOff names what the site uses that its catalog switched off and that it is served without ("theme
	// paper", "extension club"; see switchoff.go).
	SwitchedOff []string
}

// Manager resolves the theme per site and caches parsed themes.
//
// The cache key is the hash of the theme directory (DirVersion): it
// only changes when the theme changes, not with every release switch.
// Sources without versions (the editorial working tree) are read again
// on every request; this way changes show up at once in the preview.
type Manager struct {
	// Strict: errors (missing/broken theme) are reported. Otherwise, in
	// live operation, it falls back to the built-in theme and logs;
	// that is a last resort, because publish rejects such states.
	Strict bool
	// Switch tells which packages their catalogs switched off, which a site is served without (see switchoff.go);
	// nil: none are.
	Switch Switch

	builtin    *Theme
	mu         sync.Mutex
	themes     map[string]*Theme
	extensions map[string]*Extension
	sites      map[string]*SiteConfig
}

// NewManager creates a manager with the built-in theme.
func NewManager() (*Manager, error) {
	b, err := BuiltinTheme()
	if err != nil {
		return nil, err
	}
	return &Manager{
		builtin:    b,
		themes:     map[string]*Theme{},
		extensions: map[string]*Extension{},
		sites:      map[string]*SiteConfig{},
	}, nil
}

// Default returns the built-in theme with its default settings.
func (m *Manager) Default() *Resolved {
	settings := m.builtin.Manifest.Resolve(nil)
	return &Resolved{Theme: m.builtin, Settings: settings, DefaultTexts: defaultTexts(m.builtin.Manifest, settings)}
}

// SettingsIn are the settings for a page in lang: those of the site in that language (see Localized), where a text
// setting the site keeps at the theme's default is that text in lang as translate gives it. A page translates it as
// render.Env.T translates (with the translations of the theme, the extensions, the language packs and the core), so a
// theme writes its defaults in English and translates them in its theme.yaml like its other texts.
func (r *Resolved) SettingsIn(lang string, translate func(lang, text string) string) map[string]any {
	settings := r.Settings
	if localized, ok := r.Localized[lang]; ok {
		settings = localized
	}
	var out map[string]any
	for name, text := range r.DefaultTexts {
		if settings[name] != text {
			continue // the site has its own text in this language
		}
		if translated := translate(lang, text); translated != text {
			if out == nil {
				out = maps.Clone(settings)
			}
			out[name] = translated
		}
	}
	if out == nil {
		return settings
	}
	return out
}

// TextSources are where the texts of a site's pages come from (see render.Env.T), in the order they overlay: the core,
// the language packs (packs), the extensions of the site and its theme (nil: none).
func TextSources(packs *schema.Source, siteTheme *Theme, extensions []*Extension) []*schema.Source {
	sources := []*schema.Source{schema.Core(), packs}
	for _, x := range extensions {
		sources = append(sources, x.Source)
	}
	if siteTheme != nil && siteTheme.Manifest != nil {
		sources = append(sources, siteTheme.Manifest.Source("theme "+siteTheme.Name))
	}
	return sources
}

// defaultTexts are the text settings of the manifest whose value in settings is their default text (not empty).
func defaultTexts(manifest *Manifest, settings map[string]any) map[string]string {
	var out map[string]string
	for name, def := range manifest.Settings {
		text, isText := def.Default.(string)
		if def.Type != "text" || !isText || text == "" || settings[name] != text {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[name] = text
	}
	return out
}

// Resolve returns the theme of the site with its settings. Outside strict mode a theme that cannot be loaded
// gives way to the built-in theme.
func (m *Manager) Resolve(ctx context.Context, src resource.Driver, contentSite *site.Site) (*Resolved, error) {
	res, err := m.resolve(ctx, src, contentSite)
	if err == nil {
		return res, nil
	}
	if m.Strict {
		return nil, err
	}
	slog.Error("theme could not be loaded, falling back to the built-in theme", "site", contentSite.Name, "err", err)
	return m.Default(), nil
}

func (m *Manager) resolve(ctx context.Context, src resource.Driver, contentSite *site.Site) (*Resolved, error) {
	cfg, err := m.siteConfig(ctx, src, contentSite)
	if err != nil {
		return nil, err
	}
	name := cfg.ThemeName()
	siteTheme, err := m.theme(ctx, src, name)
	if err != nil {
		return nil, err
	}
	sw := m.Switch
	if ctx.Value(unswitchedKey{}) != nil {
		sw = nil
	}
	var switchedOff []string
	themeOff, err := m.themeOff(ctx, src, sw, siteTheme)
	if err != nil {
		return nil, err
	}
	if themeOff {
		switchedOff = append(switchedOff, "theme "+name)
		siteTheme = m.builtin
	}
	res := &Resolved{Theme: siteTheme, Settings: siteTheme.Manifest.Resolve(cfg.Settings), SwitchedOff: switchedOff}
	res.DefaultTexts = defaultTexts(siteTheme.Manifest, res.Settings)
	for lang, translated := range cfg.Translations {
		if res.Localized == nil {
			res.Localized = map[string]map[string]any{}
		}
		res.Localized[lang] = siteTheme.Manifest.ResolveIn(cfg.Settings, translated)
	}
	for _, x := range ExtensionNames(cfg, siteTheme) {
		ext, err := m.extension(ctx, src, x)
		if err != nil {
			return nil, err
		}
		if off(sw, KindExtension, ext.Name, ext.Origin) {
			res.SwitchedOff = append(res.SwitchedOff, "extension "+x)
			continue
		}
		res.Extensions = append(res.Extensions, ext)
	}
	return res, nil
}

// themeOff says whether the theme is switched off: one under /themes by itself, one an extension brings with it.
func (m *Manager) themeOff(ctx context.Context, src resource.Driver, sw Switch, siteTheme *Theme) (bool, error) {
	if sw == nil || sw.Generation() == "" {
		return false, nil
	}
	if siteTheme.Extension == "" {
		return off(sw, KindTheme, siteTheme.Name, siteTheme.Origin), nil
	}
	ext, err := m.extension(ctx, src, siteTheme.Extension)
	if err != nil {
		return false, err
	}
	return off(sw, KindExtension, ext.Name, ext.Origin), nil
}

// Unswitched is ctx for a render that uses the packages switched off all the same: the HTML a release keeps, which the
// live servers send only while nothing of its site is switched off (see pipeline.Render), so that it is right again
// once the switch is lifted.
func Unswitched(ctx context.Context) context.Context {
	return context.WithValue(ctx, unswitchedKey{}, true)
}

type unswitchedKey struct{}

// SiteConfig returns the settings of a site (_site.yaml) in a store, read once per version of the file where the store
// has versions.
func (m *Manager) SiteConfig(ctx context.Context, src resource.Driver, contentSite *site.Site) (*SiteConfig, error) {
	return m.siteConfig(ctx, src, contentSite)
}

func (m *Manager) siteConfig(ctx context.Context, src resource.Driver, contentSite *site.Site) (*SiteConfig, error) {
	vs, ok := src.(resource.Versioned)
	if !ok {
		return LoadSiteConfig(ctx, src, contentSite)
	}
	version, err := vs.Version(ctx, SiteFilePath(contentSite))
	if errors.Is(err, resource.ErrNotFound) {
		return &SiteConfig{}, nil
	}
	if err != nil {
		return nil, err
	}
	key := contentSite.Root + "@" + version
	m.mu.Lock()
	cached, hit := m.sites[key]
	m.mu.Unlock()
	if hit {
		return cached, nil
	}
	if cached, err = LoadSiteConfig(ctx, src, contentSite); err != nil {
		return nil, err
	}
	m.mu.Lock()
	if len(m.sites) >= 256 {
		m.sites = map[string]*SiteConfig{}
	}
	m.sites[key] = cached
	m.mu.Unlock()
	return cached, nil
}

func (m *Manager) theme(ctx context.Context, src resource.Driver, name string) (*Theme, error) {
	if name == Builtin {
		return m.builtin, nil
	}
	if !ValidName(name) {
		return nil, fmt.Errorf("%w: invalid theme name %q", ErrInvalid, name)
	}
	dv, ok := src.(resource.DirVersioned)
	if !ok {
		return LoadByName(ctx, src, name)
	}
	dir, _, err := FindTheme(ctx, src, name)
	if err != nil {
		return nil, err
	}
	version, err := dv.DirVersion(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	if err != nil {
		return nil, err
	}
	key := dir + "@" + version
	m.mu.Lock()
	cached, hit := m.themes[key]
	m.mu.Unlock()
	if hit {
		return cached, nil
	}
	if cached, err = LoadByName(ctx, src, name); err != nil {
		return nil, err
	}
	m.mu.Lock()
	if len(m.themes) >= 64 {
		m.themes = map[string]*Theme{}
	}
	m.themes[key] = cached
	m.mu.Unlock()
	return cached, nil
}

// extension loads an extension, cached like themes by the hash of its directory (sources without versions read it every
// time).
func (m *Manager) extension(ctx context.Context, src resource.Driver, name string) (*Extension, error) {
	dv, ok := src.(resource.DirVersioned)
	if !ok {
		return LoadExtension(ctx, src, name)
	}
	version, err := dv.DirVersion(ctx, ExtensionsDir+"/"+name)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, &extensionError{ErrNotFound, fmt.Sprintf("extension %s not found", name)}
	}
	if err != nil {
		return nil, err
	}
	key := name + "@" + version
	m.mu.Lock()
	x, hit := m.extensions[key]
	m.mu.Unlock()
	if hit {
		return x, nil
	}
	if x, err = LoadExtension(ctx, src, name); err != nil {
		return nil, err
	}
	m.mu.Lock()
	if len(m.extensions) >= 64 {
		m.extensions = map[string]*Extension{}
	}
	m.extensions[key] = x
	m.mu.Unlock()
	return x, nil
}
