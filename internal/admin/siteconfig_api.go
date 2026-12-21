package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// The settings of a site (_site.yaml: its theme, its extensions and the theme's settings) are edited in the form editor
// like a page, with the home page as the preview. These endpoints give the editor what it needs: the description of any
// theme, and one save for all of it.

func (a *API) registerSiteConfig(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/themes/{name}", a.need(RoleEditor, a.getTheme))
	mux.HandleFunc("PUT /_camus/api/sites/{site}/config", a.need(RoleEditor, a.setSiteConfig))
}

// getTheme describes one theme: what the editor shows when it is chosen (its settings with their kinds, defaults and
// descriptions).
func (a *API) getTheme(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	loadedTheme, err := theme.LoadByName(r.Context(), a.Guarded, r.PathValue("name"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":            loadedTheme.Name,
		"title":           loadedTheme.Manifest.Title,
		"version":         loadedTheme.Manifest.Version,
		"description":     loadedTheme.Manifest.Description,
		"extension":       loadedTheme.Extension,
		"settings_schema": loadedTheme.Manifest.Settings,
		"translations":    a.themeTranslations(loadedTheme.Manifest),
	})
}

// themeTranslations are the texts of the settings of a theme in further languages: its own, over those of the language
// packs (site.yaml, which translates those of the built-in theme).
func (a *API) themeTranslations(m *theme.Manifest) map[string]map[string]string {
	out := map[string]map[string]string{}
	sources := []map[string]map[string]string{a.languages().Source().Translations, m.Translations}
	for _, translations := range sources {
		for lang, texts := range translations {
			if out[lang] == nil {
				out[lang] = map[string]string{}
			}
			maps.Copy(out[lang], texts)
		}
	}
	return out
}

// withoutEmptyTexts leaves out the empty texts of translated settings, and the languages that keep none: an empty text
// shows the setting as it is.
func withoutEmptyTexts(translations map[string]map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for lang, texts := range translations {
		for k, value := range texts {
			if text, isText := value.(string); isText && strings.TrimSpace(text) == "" {
				continue
			}
			if out[lang] == nil {
				out[lang] = map[string]any{}
			}
			out[lang][k] = value
		}
	}
	return out
}

// keepValidTranslations is keepValidSettings for the texts of one further language.
func keepValidTranslations(
	m *theme.Manifest, contentSite *site.Site, lang string, texts map[string]any,
) (kept map[string]any, dropped []string) {
	kept = map[string]any{}
	for k, value := range texts {
		probe := map[string]map[string]any{lang: {k: value}}
		if len(m.CheckTranslations(probe, contentSite)) == 0 {
			kept[k] = value
		} else {
			dropped = append(dropped, k)
		}
	}
	return kept, dropped
}

// keepValidSettings splits settings into those the theme accepts and the names of the others (unknown to it, or with a
// value it refuses).
func keepValidSettings(m *theme.Manifest, settings map[string]any) (kept map[string]any, dropped []string) {
	kept = map[string]any{}
	for k, value := range settings {
		if len(m.CheckSettings(map[string]any{k: value})) == 0 {
			kept[k] = value
		} else {
			dropped = append(dropped, k)
		}
	}
	sort.Strings(dropped)
	return kept, dropped
}

type siteConfigRequest struct {
	Theme string `json:"theme"` // the theme's name; "" keeps the current one
	// the extensions _site.yaml lists (the theme's own comes along anyway)
	Extensions []string       `json:"extensions"`
	Settings   map[string]any `json:"settings"` // the values that differ from the theme's defaults
	// the texts of the text settings in the further languages of the site (see theme.SiteConfig.Translations)
	Translations map[string]map[string]any `json:"translations"`
	// the version of _site.yaml the edit is based on; "" for a site without one
	Version string `json:"version"`
	Force   bool   `json:"force"` // save over a newer version (after the editor asked)
}

// setSiteConfig: PUT {"theme", "extensions", "settings", "version"} writes _site.yaml as a whole. Changing the settings
// needs the role publisher (like PUT …/theme/settings), changing the theme or the extensions the role admin (like PUT
// …/theme and …/extensions). The theme must exist, the extensions must exist and agree, and the settings must suit the
// theme; when the theme changes, settings the new one does not accept are dropped and named. A stale version is a 409
// with the same answer as for a page.
func (a *API) setSiteConfig(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.publishedSite(w, r, who)
	if contentSite == nil {
		return
	}
	var in siteConfigRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	resourcePath := theme.SiteFilePath(contentSite)
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	if !in.Force && a.refuseStaleSiteConfig(w, r, in.Version, resourcePath) {
		return
	}
	cfg, err := theme.LoadSiteConfig(r.Context(), a.Guarded, contentSite)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	themeChanged := in.Theme != "" && in.Theme != cfg.ThemeName()
	extensionsChanged := !slices.Equal(in.Extensions, cfg.Extensions)
	if (themeChanged || extensionsChanged) && !who.Has(RoleAdmin) {
		writeErr(w, http.StatusForbidden, fmt.Errorf("%w: the theme and the extensions of a site", errNeedsAdmin))
		return
	}
	if themeChanged {
		cfg.Theme = in.Theme
	}
	siteTheme, err := theme.LoadByName(r.Context(), a.Guarded, cfg.ThemeName())
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	var dropped []string
	in.Translations = withoutEmptyTexts(in.Translations)
	if themeChanged {
		in.Settings, dropped = keepValidSettings(siteTheme.Manifest, in.Settings)
		for lang, texts := range in.Translations {
			kept, _ := keepValidTranslations(siteTheme.Manifest, contentSite, lang, texts)
			in.Translations[lang] = kept
		}
		in.Translations = withoutEmptyTexts(in.Translations)
	} else {
		problems := append(siteTheme.Manifest.CheckSettings(in.Settings),
			siteTheme.Manifest.CheckTranslations(in.Translations, contentSite)...)
		if len(problems) > 0 {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"error": "invalid settings", "problems": problems,
			})
			return
		}
	}
	cfg.Extensions, cfg.Settings, cfg.Translations = in.Extensions, in.Settings, in.Translations
	setup, err := theme.SetupOf(r.Context(), a.Guarded, cfg, siteTheme)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if len(setup.Problems) > 0 {
		writeJSON(
			w,
			http.StatusUnprocessableEntity,
			map[string]any{
				"error":    "the extensions cannot be used together: " + setup.Problems[0],
				"problems": setup.Problems,
			},
		)
		return
	}
	data, err := cfg.Marshal(contentSite)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Guarded.Put(r.Context(), resourcePath, data); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(),
		"site settings saved",
		"site", contentSite.Name,
		"theme", cfg.ThemeName(),
		"extensions", cfg.Extensions,
		"user", who.User,
	)
	writeJSON(w, http.StatusOK, a.savedSiteConfig(r.Context(), resourcePath, data, dropped))
}

// refuseStaleSiteConfig answers with a conflict, and says so, when _site.yaml changed (or went) since the version the
// edit is based on.
func (a *API) refuseStaleSiteConfig(w http.ResponseWriter, r *http.Request, version, resourcePath string) bool {
	ctx := r.Context()
	cur, err := resource.StatOf(ctx, a.Guarded, resourcePath)
	exists := err == nil
	switch {
	case err != nil && !errors.Is(err, resource.ErrNotFound):
		a.fail(w, r, err)
	case exists && cur.Version != version:
		a.changedMeanwhile(w, r, resourcePath, cur.Version)
	case !exists && version != "":
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":    "the page was deleted in the meantime",
			"conflict": "deleted",
			"by":       a.lastChange(ctx, resourcePath, nil),
		})
	default:
		return false
	}
	return true
}

// savedSiteConfig is the answer to saving the site settings: the file as YAML and as ordered JSON, its version, and the
// settings the new theme did not accept.
func (a *API) savedSiteConfig(ctx context.Context, resourcePath string, data []byte, dropped []string) map[string]any {
	out := map[string]any{"path": resourcePath, "yaml": string(data), "dropped_settings": nonNil(dropped)}
	if s, err := resource.StatOf(ctx, a.Guarded, resourcePath); err == nil {
		out["version"] = s.Version
	}
	if value, err := parseOrdered(string(data)); err == nil {
		if js, err := encodeJSON(value); err == nil {
			out["data"] = json.RawMessage(js)
		}
	}
	return out
}
