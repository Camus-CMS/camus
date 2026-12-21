package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/catalog"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// Extensions bring page types, content elements and themes (see theme.Extension). They are directories under
// /extensions (the working tree, like themes), uploaded as a ZIP or written like any file, and chosen per site in
// _site.yaml; these endpoints list them, take an upload, and change the choice.

func (a *API) registerExtensions(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/extensions", a.need(RoleEditor, a.listExtensions))
	mux.HandleFunc("PUT /_camus/api/extensions/{name}", a.needTree(RoleAdmin, a.uploadExtension))
	mux.HandleFunc("PUT /_camus/api/sites/{site}/extensions", a.need(RoleAdmin, a.setSiteExtensions))
}

type extensionInfo struct {
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	Author      string `json:"author,omitempty"`
	theme.PackageFields
	Types           []string `json:"types"`            // the page types it defines
	Elements        []string `json:"elements"`         // the content elements it defines
	Extends         []string `json:"extends"`          // the page types of others it adds fields to
	ExtendsElements []string `json:"extends_elements"` // the content elements of others it adds fields to
	Themes          []string `json:"themes"`           // the themes it brings
	UsedBy          []string `json:"used_by"`          // the sites that use it (listed, or through their theme)
	Error           string   `json:"error,omitempty"`
	// Translations: the texts of the extension (also its title and description) in further languages, from its
	// types.yaml.
	Translations map[string]map[string]string `json:"translations,omitempty"`
	// Origin: the catalog the extension was installed from (see catalog_api.go); none for one installed by hand.
	Origin *packageOrigin `json:"origin,omitempty"`
	// Editable: made in the editorial UI, whose types an administrator changes there (see types_api.go).
	Editable bool `json:"editable,omitempty"`
}

// siteExtensions: the extensions each site of the working tree uses, by extension name. A site whose theme comes with
// an extension uses it.
func (a *API) siteExtensions(r *http.Request) (map[string][]string, error) {
	used := map[string][]string{}
	for _, contentSite := range a.admittedSites(authz.PrincipalFrom(r.Context())) {
		cfg, err := theme.LoadSiteConfig(r.Context(), a.Guarded, contentSite)
		if err != nil {
			continue // a broken _site.yaml uses nothing; the site's own view says why
		}
		names := append([]string{}, cfg.Extensions...)
		if _, ext, err := theme.FindTheme(r.Context(), a.Guarded, cfg.ThemeName()); err == nil && ext != "" {
			names = append(names, ext)
		}
		seen := map[string]bool{}
		for _, n := range names {
			if !seen[n] {
				seen[n] = true
				used[n] = append(used[n], contentSite.Name)
			}
		}
	}
	return used, nil
}

func (a *API) listExtensions(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	names, err := theme.ListExtensions(r.Context(), a.Guarded)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	used, err := a.siteExtensions(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := []extensionInfo{}
	for _, name := range names {
		info := extensionInfo{
			Name:            name,
			Types:           []string{},
			Elements:        []string{},
			Extends:         []string{},
			ExtendsElements: []string{},
			Themes:          []string{},
			UsedBy:          nonNil(used[name]),
		}
		if info.Origin, err = a.origin(r.Context(), theme.KindExtension, name); err != nil {
			a.fail(w, r, err)
			return
		}
		x, err := theme.LoadExtension(r.Context(), a.Guarded, name)
		if err != nil {
			if !errors.Is(err, theme.ErrInvalid) && !errors.Is(err, theme.ErrNotFound) {
				a.fail(w, r, err)
				return
			}
			info.Error = err.Error()
			out = append(out, info)
			continue
		}
		info.Title = x.Manifest.Title
		info.Version = x.Manifest.Version
		info.Description = x.Manifest.Description
		info.Author = x.Manifest.Author
		info.PackageFields = x.Manifest.PackageFields
		info.Types, info.Elements = keysOf(x.Source.Types), keysOf(x.Source.Elements)
		info.Extends, info.ExtendsElements = keysOf(x.Source.Extend), keysOf(x.Source.ExtendElements)
		info.Themes = append(info.Themes, x.Themes...)
		info.Translations = x.Source.Translations
		if info.Editable, err = a.editable(r.Context(), x); err != nil {
			a.fail(w, r, err)
			return
		}
		out = append(out, info)
	}
	writeJSON(w, http.StatusOK, out)
}

func keysOf[V any](defs map[string]V) []string {
	out := []string{}
	for name := range defs {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// setSiteExtensions: PUT {"extensions": ["club"]} chooses the extensions of a site, in this order. Every one must be
// installed and valid, and together with the core and the theme's extension their definitions must agree; otherwise
// nothing is written (422).
func (a *API) setSiteExtensions(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	var in struct {
		Extensions []string `json:"extensions"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || in.Extensions == nil {
		writeErr(w, http.StatusBadRequest, errors.New(`body must be {"extensions": ["<name>", …]}`))
		return
	}
	seen := map[string]bool{}
	for _, name := range in.Extensions {
		if !theme.ValidName(name) || seen[name] {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid or repeated extension %q", name))
			return
		}
		seen[name] = true
	}
	cfg, err := theme.LoadSiteConfig(r.Context(), a.Guarded, contentSite)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	cfg.Extensions = in.Extensions
	siteTheme, err := theme.LoadByName(r.Context(), a.Guarded, cfg.ThemeName())
	if err != nil {
		// the choice of extensions does not depend on it; the theme's own problem shows where it is chosen
		siteTheme = nil
	}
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
				"error":    "the extensions cannot be used together: " + strings.Join(setup.Problems, "; "),
				"problems": setup.Problems,
			},
		)
		return
	}
	if err := a.writeSiteConfig(r.Context(), contentSite, cfg); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "site extensions changed", "site", contentSite.Name, "extensions", in.Extensions,
		"user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{"site": contentSite.Name, "extensions": cfg.Extensions})
}

// uploadExtension: PUT /extensions/{name} with a ZIP as the body. The extension is unpacked and loaded as a trial with
// the themes it brings, which must not have the name of another theme; then it is checked with every site that uses it,
// as choosing the extensions of a site checks them. A version that would give a site a problem it does not have now is
// refused (422 with the problems); one that changes pages or leaves pages that would fail at publishing asks first
// (409, code "confirm", with the reasons; ?confirm=true agrees, see migrationReasons). Otherwise /extensions/<name> in
// the working tree is replaced, and the pages of the sites that use it are migrated. Live only changes with the next
// publish.
func (a *API) uploadExtension(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	name := r.PathValue("name")
	if !theme.ValidName(name) {
		writeErr(w, http.StatusBadRequest, errors.New("invalid extension name (a-z, 0-9, - and _)"))
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, catalog.MaxPackageSize))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	_, files, err := theme.ReadZip(data, theme.DefaultZipLimits, theme.KindExtension)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	pkg, err := theme.LoadPackage(r.Context(), theme.KindExtension, name, files)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	users, ok := a.checkUpload(w, r, pkg, files)
	if !ok || !a.confirmMigration(w, r, pkg, users, files) {
		return
	}
	if err := a.replaceDir(r.Context(), path.Join(theme.ExtensionsDir, name), files); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(),
		"extension uploaded",
		"extension", name,
		"version", pkg.Version,
		"files", len(files),
		"user", who.User,
	)
	out := map[string]any{"name": name, "title": pkg.Title, "version": pkg.Version, "files": len(files)}
	a.migrated(r, who, pkg, users, out)
	writeJSON(w, http.StatusCreated, out)
}

// confirmMigration answers an upload of a package that changes the pages of the sites that use it (users), or leaves
// pages that would fail at publishing, unless the request agrees to it (?confirm=true): 409, code "confirm", with the
// reasons (see migrationReasons). It says whether to go on.
func (a *API) confirmMigration(
	w http.ResponseWriter, r *http.Request, pkg *theme.Package, users []string, files map[string][]byte,
) bool {
	reasons, err := a.migrationReasons(r.Context(), packageDir(pkg.Kind, pkg.Name), users, files)
	if err != nil {
		a.fail(w, r, err)
		return false
	}
	if len(reasons) > 0 && r.URL.Query().Get("confirm") != "true" {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "uploading asks first: " + strings.Join(reasons, "; "), "code": "confirm", "reasons": reasons,
			"version": pkg.Version,
		})
		return false
	}
	return true
}

// themeOwner says who has a theme of the name besides the extension except: "/themes" or "the extension <name>"; ""
// for nobody.
func (a *API) themeOwner(ctx context.Context, themeName, except string) (string, error) {
	switch ok, err := a.Guarded.Exists(ctx, path.Join("/themes", themeName, "theme.yaml")); {
	case err != nil:
		return "", err
	case ok:
		return "/themes", nil
	}
	extensions, err := theme.ListExtensions(ctx, a.Guarded)
	if err != nil {
		return "", err
	}
	for _, x := range extensions {
		if x == except {
			continue
		}
		ok, err := a.Guarded.Exists(ctx, path.Join(theme.ExtensionsDir, x, "themes", themeName, "theme.yaml"))
		if err != nil {
			return "", err
		}
		if ok {
			return "the extension " + x, nil
		}
	}
	return "", nil
}

// newSiteProblems checks the sites siteNames with files in dir (a package) in place of what the working tree has: it
// answers the problems they would have that they do not have now, each with the name of its site.
func (a *API) newSiteProblems(
	r *http.Request,
	dir string,
	siteNames []string,
	files map[string][]byte,
) ([]string, error) {
	mem := map[string][]byte{}
	for relativePath, b := range files {
		mem["/"+relativePath] = b
	}
	overlay := resource.NewVFS()
	if err := overlay.Mount("/", a.Guarded); err != nil {
		return nil, err
	}
	if err := overlay.Mount(dir, resource.NewMem(mem)); err != nil {
		return nil, err
	}
	var out []string
	for _, siteName := range siteNames {
		contentSite := a.sites().Site(siteName)
		if contentSite == nil {
			continue
		}
		before, err := a.siteProblems(r.Context(), a.Guarded, contentSite)
		if err != nil {
			return nil, err
		}
		after, err := a.siteProblems(r.Context(), overlay, contentSite)
		if err != nil {
			return nil, err
		}
		for _, problem := range after {
			if !slices.Contains(before, problem) {
				out = append(out, siteName+": "+problem)
			}
		}
	}
	return out, nil
}

// siteProblems are the problems of the setup of a site as the driver has its files: its theme that cannot be loaded,
// its extensions that are missing, broken or disagree.
func (a *API) siteProblems(ctx context.Context, driver resource.Driver, contentSite *site.Site) ([]string, error) {
	cfg, err := theme.LoadSiteConfig(ctx, driver, contentSite)
	if err != nil {
		return []string{err.Error()}, nil
	}
	var problems []string
	siteTheme, err := theme.LoadByName(ctx, driver, cfg.ThemeName())
	if err != nil {
		if !errors.Is(err, theme.ErrInvalid) && !errors.Is(err, theme.ErrNotFound) {
			return nil, err
		}
		problems, siteTheme = append(problems, err.Error()), nil
	}
	setup, err := theme.SetupOf(ctx, driver, cfg, siteTheme)
	if err != nil {
		return nil, err
	}
	return append(problems, setup.Problems...), nil
}
