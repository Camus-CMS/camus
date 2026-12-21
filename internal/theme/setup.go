package theme

import (
	"context"
	"errors"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
)

// Setup is what a site is built from: its theme, its extensions, and the definitions (types, elements, meta) they give
// it.
type Setup struct {
	Theme *Theme // nil if the theme could not be loaded: then the core and the listed extensions still apply
	// Extensions in the order they apply: those _site.yaml lists, then the one the theme comes with.
	Extensions []*Extension
	Registry   *schema.Registry
	// Problems names extensions that are missing or broken and definitions that do not agree; the rest of the setup
	// still works.
	Problems []string
}

// ExtensionNames returns the extensions a site uses with this configuration and theme: those it lists, then the theme's
// own (once).
func ExtensionNames(cfg *SiteConfig, theme *Theme) []string {
	names := append([]string{}, cfg.Extensions...)
	if theme != nil && theme.Extension != "" {
		listed := false
		for _, n := range names {
			listed = listed || n == theme.Extension
		}
		if !listed {
			names = append(names, theme.Extension)
		}
	}
	return names
}

// SetupOf builds the setup of a site with its configuration and its theme (theme may be nil). The registry merges the
// core, the extensions in order and the theme's translations. An error is only returned when the store fails; a
// missing or invalid extension is a problem.
func SetupOf(ctx context.Context, driver resource.Driver, cfg *SiteConfig, theme *Theme) (*Setup, error) {
	setup := &Setup{Theme: theme}
	sources := []*schema.Source{schema.Core(), langpack.For(ctx, driver).Source()}
	for _, name := range ExtensionNames(cfg, theme) {
		x, err := LoadExtension(ctx, driver, name)
		if err != nil {
			if !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrInvalid) {
				return nil, err
			}
			setup.Problems = append(setup.Problems, err.Error())
			continue
		}
		setup.Extensions = append(setup.Extensions, x)
		sources = append(sources, x.Source)
	}
	if theme != nil {
		sources = append(sources, theme.Manifest.Source("theme "+theme.Name))
	}
	setup.Registry = schema.NewRegistry(sources...)
	setup.Problems = append(setup.Problems, setup.Registry.Problems()...)
	return setup, nil
}

// LoadSetup loads the configuration and the theme of a site and builds its setup. A configuration or theme that cannot
// be loaded comes back as themeErr, next to a setup without it (the core and the listed extensions still apply); err is
// a failure of the store.
func LoadSetup(
	ctx context.Context,
	driver resource.Driver,
	contentSite *site.Site,
) (setup *Setup, cfg *SiteConfig, themeErr, err error) {
	cfg, themeErr = LoadSiteConfig(ctx, driver, contentSite)
	if themeErr != nil {
		cfg = &SiteConfig{}
	}
	var t *Theme
	if themeErr == nil {
		t, themeErr = LoadByName(ctx, driver, cfg.ThemeName())
	}
	setup, err = SetupOf(ctx, driver, cfg, t)
	return setup, cfg, themeErr, err
}
