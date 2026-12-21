package admin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"reflect"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// Types made in the editorial UI (Extensions → Types). They live where types written by hand live: in the types.yaml of
// an extension, which goes live with the next publish, is checked with every site that uses it, and can be packed and
// taken to another installation. The editor writes only extensions made for it (theme.ExtensionManifest.Editable), as
// it writes their types.yaml anew on every change; an extension from a catalog, or one written by hand, is extended by
// one of these under extend. Their pages show their fields by their kind (render.Env.Fields), so a type needs no view.

// registerTypes registers the routes of the types: every editor reads them, as the form of a page needs them;
// administrators make an extension and write its types, in the working tree.
func (a *API) registerTypes(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/types", a.need(RoleEditor, a.listTypes))
	mux.HandleFunc("POST /_camus/api/extensions", a.needTree(RoleAdmin, a.createExtension))
	mux.HandleFunc("PUT /_camus/api/extensions/{name}/types", a.needTree(RoleAdmin, a.saveTypes))
}

// typesFile is the file of an extension that holds its types.
const typesFile = "types.yaml"

// editorKinds are the kinds of field the editor offers for a type: those a page shows by their kind (see
// render.Env.Fields), the other end of references among them, the content elements, which a type has in the field
// "elements", and lists of entries and objects, whose entries and fields have fields of these kinds, content elements
// under a name of their own among them.
var editorKinds = map[string]bool{
	"text": true, "textarea": true, "blocks": true, "date": true, "datetime": true, "time": true, "number": true,
	"range": true, "boolean": true, "select": true, "tags": true, "url": true, "email": true, "phone": true,
	"color": true, "image": true, "references": true, "referring": true, "elements": true, "list": true,
	"object": true,
}

// typeSource is one source of types as the view of the types lists it: the core, or an extension.
type typeSource struct {
	Name  string `json:"name"` // "core", or the name of the extension
	Title string `json:"title"`
	// Editable: an extension made in the editorial UI, whose types an administrator changes there.
	Editable bool                         `json:"editable,omitempty"`
	Types    map[string]schema.TypeDef    `json:"types"`
	Extend   map[string]additionView      `json:"extend"`
	UsedBy   []string                     `json:"used_by"`
	Version  string                       `json:"version,omitempty"` // of its types.yaml, for saving it
	Error    string                       `json:"error,omitempty"`
	Texts    map[string]map[string]string `json:"translations,omitempty"`
}

// additionView is what a source adds to a type of another source, as JSON.
type additionView struct {
	Fields []schema.FieldDef `json:"fields"`
}

// listTypes: GET /types lists the types of the installation, source by source (the core first, then the
// extensions), with the fields of each, what each extension adds to the types of others, the sites that use it, and how
// many pages of the admitted sites have each type (pages).
func (a *API) listTypes(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	ctx := r.Context()
	used, err := a.siteExtensions(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	core := schema.Core()
	sources := []typeSource{{
		Name: "core", Title: "Camus", Types: core.Types, Extend: map[string]additionView{}, UsedBy: []string{},
		Texts: langpack.For(ctx, a.Guarded).Source().Translations,
	}}
	names, err := theme.ListExtensions(ctx, a.Guarded)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for _, name := range names {
		source, err := a.typeSourceOf(ctx, name)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		source.UsedBy = nonNil(used[name])
		sources = append(sources, source)
	}
	pages, err := a.pagesByType(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": sources, "pages": pages})
}

// typeSourceOf describes the extension name for the view of the types; a broken one with its error.
func (a *API) typeSourceOf(ctx context.Context, name string) (typeSource, error) {
	source := typeSource{
		Name: name, Title: name, Types: map[string]schema.TypeDef{}, Extend: map[string]additionView{},
	}
	ext, err := theme.LoadExtension(ctx, a.Guarded, name)
	if err != nil {
		if !errors.Is(err, theme.ErrInvalid) && !errors.Is(err, theme.ErrNotFound) {
			return source, err
		}
		source.Error = err.Error()
		return source, nil
	}
	if ext.Manifest.Title != "" {
		source.Title = ext.Manifest.Title
	}
	if ext.Source.Types != nil {
		source.Types = ext.Source.Types
	}
	for typeName, addition := range ext.Source.Extend {
		source.Extend[typeName] = additionView{Fields: nonNil(addition.Fields)}
	}
	source.Texts = ext.Source.Translations
	if source.Editable, err = a.editable(ctx, ext); err != nil {
		return source, err
	}
	if source.Editable {
		if source.Version, err = a.typesVersion(ctx, name); err != nil {
			return source, err
		}
	}
	return source, nil
}

// editable says whether the editor may write the types of an extension: one made for it, and not installed from a
// catalog, whose next version would replace what the editor wrote.
func (a *API) editable(ctx context.Context, ext *theme.Extension) (bool, error) {
	if !ext.Manifest.Editable {
		return false, nil
	}
	origin, err := a.origin(ctx, theme.KindExtension, ext.Name)
	return origin == nil, err
}

// typesVersion is the version of the types.yaml of an extension: the hash of its content, "" while there is none. A
// save names the version it changes, so that it does not overwrite a change it has not seen.
func (a *API) typesVersion(ctx context.Context, name string) (string, error) {
	loaded, err := a.Guarded.Get(ctx, path.Join(theme.ExtensionsDir, name, typesFile))
	if errors.Is(err, resource.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(loaded.Data)
	return hex.EncodeToString(sum[:8]), nil
}

// pagesByType counts the pages of each type in the working tree of the sites the request admits.
func (a *API) pagesByType(ctx context.Context) (map[string]int, error) {
	counts := map[string]int{}
	for _, contentSite := range a.admittedSites(authz.PrincipalFrom(ctx)) {
		err := eachPage(ctx, a.Guarded, contentSite.Root, func(_ string, pageModel *model.Model) error {
			counts[pageModel.Type]++
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return counts, nil
}

// eachPage calls visit for every page below dir that can be read and parsed.
func eachPage(
	ctx context.Context, driver resource.Driver, dir string, visit func(string, *model.Model) error,
) error {
	return resource.WalkFiles(ctx, driver, dir, func(resourcePath string) error {
		if !model.IsModelFile(resourcePath) {
			return nil
		}
		loaded, err := driver.Get(ctx, resourcePath)
		if err != nil {
			return nil //nolint:nilerr // a file that cannot be read is no page to count
		}
		pageModel, err := model.Parse(resourcePath, loaded.Data)
		if err != nil {
			return nil //nolint:nilerr // nor is one that is no page
		}
		return visit(resourcePath, pageModel)
	})
}

// createExtension: POST /extensions with {"name", "title", "description", "sites"} makes an extension for the types an
// administrator defines in the editorial UI (see Editable): /extensions/<name>/extension.yaml, without types yet, and
// adds it to the extensions of the sites named (in their _site.yaml; without types it cannot clash with others). It is
// in the working tree and goes live with the next publish, like an uploaded one. 409 if the name is taken, 404 for a
// site that does not exist.
func (a *API) createExtension(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		Name        string   `json:"name"`
		Title       string   `json:"title"`
		Description string   `json:"description"`
		Sites       []string `json:"sites"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest,
			errors.New(`body must be {"name": …, "title": …, "description": …, "sites": […]}`))
		return
	}
	var chosen []*site.Site
	for _, name := range in.Sites {
		contentSite := a.sites().Site(name)
		if contentSite == nil {
			writeErr(w, http.StatusNotFound, errors.New("unknown site "+name))
			return
		}
		chosen = append(chosen, contentSite)
	}
	in.Title, in.Description = singleLine(in.Title), singleLine(in.Description)
	if !theme.ValidName(in.Name) || in.Name == "core" {
		writeErr(w, http.StatusBadRequest, errors.New("invalid extension name (a-z, 0-9, - and _)"))
		return
	}
	if in.Title == "" {
		writeErr(w, http.StatusBadRequest, errors.New("an extension needs a title"))
		return
	}
	dir := path.Join(theme.ExtensionsDir, in.Name)
	if _, err := a.Guarded.List(r.Context(), dir); err == nil {
		writeErr(w, http.StatusConflict,
			fmt.Errorf("%w: there is an extension %s already", resource.ErrExists, in.Name))
		return
	}
	manifest := yaml.MapSlice{{Key: "title", Value: in.Title}, {Key: "version", Value: "1.0.0"}}
	if in.Description != "" {
		manifest = append(manifest, yaml.MapItem{Key: "description", Value: in.Description})
	}
	manifest = append(manifest, yaml.MapItem{Key: "editable", Value: true})
	data, err := yaml.Marshal(manifest)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	header := "# Made in the editorial UI (Extensions → Types), which writes types.yaml anew on every change.\n"
	manifestPath := path.Join(dir, "extension.yaml")
	if err := a.Guarded.Put(r.Context(), manifestPath, append([]byte(header), data...)); err != nil {
		a.fail(w, r, err)
		return
	}
	for _, contentSite := range chosen {
		cfg, err := theme.LoadSiteConfig(r.Context(), a.Guarded, contentSite)
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err)
			return
		}
		cfg.Extensions = append(cfg.Extensions, in.Name)
		if err := a.writeSiteConfig(r.Context(), contentSite, cfg); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	a.Log.InfoContext(r.Context(), "extension made", "extension", in.Name, "sites", in.Sites, "user", who.User)
	writeJSON(w, http.StatusCreated, map[string]any{"name": in.Name, "title": in.Title, "sites": nonNil(in.Sites)})
}

// typesBody is what saving the types of an extension sends: its whole types.yaml, as JSON.
type typesBody struct {
	Types        map[string]schema.TypeDef    `json:"types"`
	Extend       map[string]additionView      `json:"extend"`
	Translations map[string]map[string]string `json:"translations"`
	// Version is the version of types.yaml the change was made on (see typesVersion); "" for one that has none yet.
	Version string `json:"version"`
	// Force saves although pages of the site would then fail at publishing (see failingPages).
	Force bool `json:"force"`
}

// failingPage is a page that the change of a type would make fail at publishing, with why.
type failingPage struct {
	Site     string   `json:"site"`
	Path     string   `json:"path"`
	Problems []string `json:"problems"`
}

// maxFailingPages bounds the pages a refusal names.
const maxFailingPages = 20

// saveTypes: PUT /extensions/{name}/types writes the types.yaml of an extension made in the editorial UI. What it sends
// is checked as a types.yaml written by hand is, and against the editor's own limits (the kinds of field it offers,
// texts of one line); then the extension is loaded with it as a trial and every site that uses it checked with it (422
// with the problems, as an upload). A type that pages of these sites have cannot be removed (409, in_use); a change
// that would make pages fail at publishing (a field now required, of another kind) is saved only with force, else 409
// (failing) names them. 409 too if types.yaml changed since its version. Live only changes with the next publish.
func (a *API) saveTypes(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	ctx := r.Context()
	name := r.PathValue("name")
	ext, err := theme.LoadExtension(ctx, a.Guarded, name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	switch editable, err := a.editable(ctx, ext); {
	case err != nil:
		a.fail(w, r, err)
		return
	case !editable:
		writeErr(w, http.StatusConflict, fmt.Errorf("the extension %s is not one made in the editorial UI: its "+
			"types are changed in its files (or by another extension under extend)", name))
		return
	}
	var in typesBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("body must be the types of the extension: %w", err))
		return
	}
	switch version, err := a.typesVersion(ctx, name); {
	case err != nil:
		a.fail(w, r, err)
		return
	case version != in.Version:
		writeJSON(w, http.StatusConflict, map[string]string{
			"error": "the types of the extension were changed in the meantime: load them again", "code": "stale",
		})
		return
	}
	source := editorSource(name, in)
	if problems := editorProblems(source); len(problems) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": "the types cannot be saved: " + strings.Join(problems, "; "), "problems": problems,
		})
		return
	}
	data, err := typesYAML(source)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !a.checkTypes(w, r, ext, data, in.Force) {
		return
	}
	if err := a.Guarded.Put(ctx, path.Join(ext.Dir, typesFile), data); err != nil {
		a.fail(w, r, err)
		return
	}
	version, err := a.typesVersion(ctx, name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(ctx, "types of an extension saved", "extension", name, "types", keysOf(source.Types),
		"extends", keysOf(source.Extend), "user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "version": version})
}

// checkTypes checks a new types.yaml of ext (data) before it is written: the extension loads with it, the sites that
// use it get no new problem, no page loses its type, and no page fails at publishing unless force. It answers the
// refusal itself and reports whether to write.
func (a *API) checkTypes(w http.ResponseWriter, r *http.Request, ext *theme.Extension, data []byte, force bool) bool {
	ctx := r.Context()
	files := map[string][]byte{}
	err := resource.WalkFiles(ctx, a.Guarded, ext.Dir, func(resourcePath string) error {
		loaded, err := a.Guarded.Get(ctx, resourcePath)
		if err == nil {
			files[strings.TrimPrefix(resourcePath, ext.Dir+"/")] = loaded.Data
		}
		return err
	})
	if err != nil {
		a.fail(w, r, err)
		return false
	}
	files[typesFile] = data
	trial, err := overlaid(a.Guarded, ext.Dir, files)
	if err != nil {
		a.fail(w, r, err)
		return false
	}
	if _, err := theme.LoadExtension(ctx, trial, ext.Name); err != nil {
		a.fail(w, r, err)
		return false
	}
	used, err := a.siteExtensions(r)
	if err != nil {
		a.fail(w, r, err)
		return false
	}
	problems, err := a.newSiteProblems(r, ext.Dir, used[ext.Name], files)
	if err != nil {
		a.fail(w, r, err)
		return false
	}
	if len(problems) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": "the types would give the sites that use the extension problems: " +
				strings.Join(problems, "; "),
			"problems": problems,
		})
		return false
	}
	inUse, failing, err := a.pagesAfter(ctx, ext, trial, used[ext.Name])
	if err != nil {
		a.fail(w, r, err)
		return false
	}
	if len(inUse) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "pages have the types that would be removed: " + strings.Join(inUse, "; "), "code": "in_use",
			"in_use": inUse,
		})
		return false
	}
	if len(failing) > 0 && !force {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": fmt.Sprintf("%d pages would fail at publishing until they are changed", len(failing)),
			"code":  "failing", "count": len(failing), "pages": failing[:min(len(failing), maxFailingPages)],
		})
		return false
	}
	return true
}

// overlaid is the driver with dir holding files (relative path → content) in place of what it has.
func overlaid(driver resource.Driver, dir string, files map[string][]byte) (resource.Driver, error) {
	mem := map[string][]byte{}
	for relativePath, data := range files {
		mem["/"+relativePath] = data
	}
	overlay := resource.NewVFS()
	if err := overlay.Mount("/", driver); err != nil {
		return nil, err
	}
	if err := overlay.Mount(dir, resource.NewMem(mem)); err != nil {
		return nil, err
	}
	return overlay, nil
}

// pagesAfter looks at the pages of the sites that use ext as they would be with the trial driver: inUse names a type
// the extension no longer defines with the number of pages that have it, per site; failing are the pages of the types
// it defines or adds to that pass the checks of publishing now and would not then.
func (a *API) pagesAfter(
	ctx context.Context, ext *theme.Extension, trial resource.Driver, siteNames []string,
) (inUse []string, failing []failingPage, err error) {
	trialExt, err := theme.LoadExtension(ctx, trial, ext.Name)
	if err != nil {
		return nil, nil, err
	}
	removed := map[string]bool{}
	for typeName := range ext.Source.Types {
		if _, kept := trialExt.Source.Types[typeName]; !kept {
			removed[typeName] = true
		}
	}
	touched := func(typeName string) bool {
		_, defines := trialExt.Source.Types[typeName]
		_, adds := trialExt.Source.Extend[typeName]
		_, added := ext.Source.Extend[typeName]
		return defines || adds || added
	}
	for _, siteName := range siteNames {
		contentSite := a.sites().Site(siteName)
		if contentSite == nil {
			continue
		}
		before, err := registryWith(ctx, a.Guarded, contentSite)
		if err != nil {
			return nil, nil, err
		}
		after, err := registryWith(ctx, trial, contentSite)
		if err != nil {
			return nil, nil, err
		}
		gone := map[string]int{}
		err = eachPage(ctx, a.Guarded, contentSite.Root, func(resourcePath string, pageModel *model.Model) error {
			switch {
			case removed[pageModel.Type]:
				gone[pageModel.Type]++
			case touched(pageModel.Type):
				was := before.CheckModel(pageModel, contentSite.Location())
				var added []string
				for _, problem := range after.CheckModel(pageModel, contentSite.Location()) {
					if !slices.Contains(was, problem) {
						added = append(added, problem)
					}
				}
				if len(added) > 0 {
					failing = append(failing, failingPage{Site: siteName, Path: resourcePath, Problems: added})
				}
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
		for _, typeName := range keysOf(gone) {
			inUse = append(inUse, fmt.Sprintf("%s: %d pages of the type %s", siteName, gone[typeName], typeName))
		}
	}
	return inUse, failing, nil
}

// registryWith is the registry of the definitions of a site as the driver has its files: the core and its extensions,
// also when its theme cannot be loaded.
func registryWith(ctx context.Context, driver resource.Driver, contentSite *site.Site) (*schema.Registry, error) {
	setup, _, _, err := theme.LoadSetup(ctx, driver, contentSite)
	if err != nil {
		return nil, err
	}
	return setup.Registry, nil
}

// editorSource is the source of definitions a save sends, its texts on one line each (the editor has no others).
func editorSource(name string, in typesBody) *schema.Source {
	source := &schema.Source{
		Name: "extension " + name, Types: map[string]schema.TypeDef{}, Extend: map[string]schema.Addition{},
		Translations: map[string]map[string]string{},
	}
	for typeName, def := range in.Types {
		source.Types[typeName] = schema.TypeDef{
			Title: singleLine(def.Title), Description: singleLine(def.Description), Fields: editorFields(def.Fields),
			Groups: editorGroups(def.Groups),
		}
	}
	for typeName, addition := range in.Extend {
		source.Extend[typeName] = schema.Addition{Fields: editorFields(addition.Fields)}
	}
	for lang, texts := range in.Translations {
		for text, translated := range texts {
			text, translated = singleLine(text), singleLine(translated)
			if text == "" || translated == "" {
				continue
			}
			if source.Translations[lang] == nil {
				source.Translations[lang] = map[string]string{}
			}
			source.Translations[lang][text] = translated
		}
	}
	return source
}

// editorGroups keeps of the groups of a type (its tabs) the name, the label and the help text, on one line each.
func editorGroups(groups []schema.GroupDef) []schema.GroupDef {
	var out []schema.GroupDef
	for _, group := range groups {
		out = append(out, schema.GroupDef{
			Name: strings.TrimSpace(group.Name), Label: singleLine(group.Label), Help: singleLine(group.Help),
		})
	}
	return out
}

// editorFields keeps of fields what the editor sets: the name, the label, the kind, required, the help text, the
// options of a choice with their labels (and the colors a file written by hand gave them), the bounds and the step of a
// number or a range, what references name, the property of schema.org, a text that is the same in every language, the
// field of references a field "referring" is the other end of, and the tabs and the fields of the entries of a list
// with their number; and the layout: the group, the width, the condition, the placeholder, the length and the pattern
// of a text.
func editorFields(fields []schema.FieldDef) []schema.FieldDef {
	out := make([]schema.FieldDef, 0, len(fields))
	for _, field := range fields {
		kept := schema.FieldDef{
			Name: strings.TrimSpace(field.Name), Label: singleLine(field.Label), Type: field.Type,
			Required: field.Required, Help: singleLine(field.Help), Schema: strings.TrimSpace(field.Schema),
			Group: strings.TrimSpace(field.Group), Width: strings.TrimSpace(field.Width),
			After: strings.TrimSpace(field.After), Before: strings.TrimSpace(field.Before),
			Placeholder: singleLine(field.Placeholder), MinLength: field.MinLength, MaxLength: field.MaxLength,
			Pattern: strings.TrimSpace(field.Pattern), When: editorWhen(field.When),
		}
		if field.Translate != nil && !*field.Translate && kept.Translated() {
			kept.Translate = field.Translate
		}
		switch field.Type {
		case "select":
			kept.Multiple = field.Multiple
			for _, option := range field.Options {
				if option = singleLine(option); option != "" {
					kept.Options = append(kept.Options, option)
				}
			}
			for option, label := range field.Labels {
				if label = singleLine(label); label != "" && slices.Contains(kept.Options, option) {
					if kept.Labels == nil {
						kept.Labels = map[string]string{}
					}
					kept.Labels[option] = label
				}
			}
			for option, color := range field.Colors {
				if slices.Contains(kept.Options, option) && !kept.Multiple {
					if kept.Colors == nil {
						kept.Colors = map[string]string{}
					}
					kept.Colors[option] = strings.TrimSpace(color)
				}
			}
		case "number", "range":
			kept.Min, kept.Max, kept.Step = field.Min, field.Max, field.Step
		case "references":
			kept.Only, kept.Types, kept.Min, kept.Max = field.Only, field.Types, field.Min, field.Max
		case "referring":
			kept.Of, kept.Required = strings.TrimSpace(field.Of), false
		case "elements":
			kept.Types = field.Types
		case "list":
			kept.Min, kept.Max, kept.Groups = field.Min, field.Max, editorGroups(field.Groups)
			if len(field.Fields) > 0 {
				kept.Fields = editorFields(field.Fields)
			}
		case "object":
			if len(field.Fields) > 0 {
				kept.Fields = editorFields(field.Fields)
			}
		}
		out = append(out, kept)
	}
	return out
}

// editorWhen keeps of a condition the fields it names with what each is to have, without the spaces around the
// values; nil for none.
func editorWhen(when map[string]schema.Condition) map[string]schema.Condition {
	var out map[string]schema.Condition
	trimmed := func(values schema.Values) schema.Values {
		var kept schema.Values
		for _, value := range values {
			kept = append(kept, singleLine(value))
		}
		return kept
	}
	for name, condition := range when {
		name = strings.TrimSpace(name)
		kept := schema.Condition{
			Is: trimmed(condition.Is), Not: trimmed(condition.Not),
			More: strings.TrimSpace(condition.More), Less: strings.TrimSpace(condition.Less),
		}
		if name == "" || kept.Empty() {
			continue
		}
		if out == nil {
			out = map[string]schema.Condition{}
		}
		out[name] = kept
	}
	return out
}

// editorProblems checks a source as one written by hand is checked, and what the editor itself does not offer: a kind
// of field it does not, content elements of a page other than in the field "elements", a type named as one of the
// core. The fields of the entries of a list and of an object are checked the same way, but that content elements in
// them have names of their own (nested).
func editorProblems(source *schema.Source) []string {
	problems := source.Problems()
	core := schema.Core()
	var check func(where string, fields []schema.FieldDef, nested bool)
	check = func(where string, fields []schema.FieldDef, nested bool) {
		for _, field := range fields {
			switch {
			case !editorKinds[field.Type]:
				problems = append(problems, fmt.Sprintf("%s: field %q: the kind %q is not one the editor offers",
					where, field.Name, field.Type))
			case field.Type == "elements" && field.Name != "elements" && !nested:
				problems = append(problems, fmt.Sprintf("%s: field %q: content elements are in the field "+
					"\"elements\"", where, field.Name))
			case field.HasFields():
				check(fmt.Sprintf("%s: %s %q", where, field.Type, field.Name), field.Fields, true)
			}
		}
	}
	for _, typeName := range keysOf(source.Types) {
		if _, taken := core.Types[typeName]; taken {
			problems = append(problems, fmt.Sprintf("type %q: Camus has a type of the name", typeName))
		}
		if strings.TrimSpace(source.Types[typeName].Title) == "" {
			problems = append(problems, fmt.Sprintf("type %q: a type needs a title", typeName))
		}
		check(fmt.Sprintf("type %q", typeName), source.Types[typeName].Fields, false)
	}
	for _, typeName := range keysOf(source.Extend) {
		check(fmt.Sprintf("extend %q", typeName), source.Extend[typeName].Fields, false)
	}
	return problems
}

// typesYAML writes a source as the types.yaml of an extension made in the editorial UI: the types by name, each field
// on a line of its own as in the types.yaml written by hand, what it adds to other types, and the translations. It is
// read back and compared, so that what is written is what was sent.
func typesYAML(source *schema.Source) ([]byte, error) {
	var out bytes.Buffer
	out.WriteString("# Made in the editorial UI (Extensions → Types), which writes this file anew on every change.\n")
	writeDefs := func(section string, names []string, def func(string) (schema.TypeDef, bool)) error {
		if len(names) == 0 {
			return nil
		}
		out.WriteString(section + ":\n")
		for _, typeName := range names {
			typeDef, whole := def(typeName)
			out.WriteString("  " + typeName + ":\n")
			if whole {
				out.WriteString("    title: " + scalarYAML(typeDef.Title) + "\n")
				if typeDef.Description != "" {
					out.WriteString("    description: " + scalarYAML(typeDef.Description) + "\n")
				}
			}
			if len(typeDef.Groups) > 0 {
				out.WriteString("    groups:\n")
				for _, group := range typeDef.Groups {
					if err := writeGroup(&out, "      ", group); err != nil {
						return err
					}
				}
			}
			if len(typeDef.Fields) == 0 {
				out.WriteString("    fields: []\n")
				continue
			}
			out.WriteString("    fields:\n")
			for _, field := range typeDef.Fields {
				if err := writeField(&out, "      ", field); err != nil {
					return err
				}
			}
		}
		return nil
	}
	err := writeDefs("types", keysOf(source.Types), func(typeName string) (schema.TypeDef, bool) {
		return source.Types[typeName], true
	})
	if err == nil {
		err = writeDefs("extend", keysOf(source.Extend), func(typeName string) (schema.TypeDef, bool) {
			return schema.TypeDef{Fields: source.Extend[typeName].Fields}, false
		})
	}
	if err != nil {
		return nil, err
	}
	if langs := keysOf(source.Translations); len(langs) > 0 {
		out.WriteString("translations:\n")
		for _, lang := range langs {
			out.WriteString("  " + lang + ":\n")
			for _, text := range keysOf(source.Translations[lang]) {
				out.WriteString("    " + quotedYAML(text) + ": " + scalarYAML(source.Translations[lang][text]) + "\n")
			}
		}
	}
	readBack, err := schema.ParseSource(source.Name, out.Bytes())
	if err != nil {
		return nil, err
	}
	if !sameSource(readBack, source) {
		return nil, errors.New("types.yaml does not read back as it was written")
	}
	return out.Bytes(), nil
}

// writeGroup writes a group of a type or of the entries of a list (a tab of a form) at indent, on a line of its own.
func writeGroup(out *bytes.Buffer, indent string, group schema.GroupDef) error {
	item := yaml.MapSlice{{Key: "name", Value: group.Name}, {Key: "label", Value: group.Label}}
	if group.Help != "" {
		item = append(item, yaml.MapItem{Key: "help", Value: group.Help})
	}
	line, err := yaml.MarshalWithOptions(item, yaml.Flow(true))
	if err != nil {
		return err
	}
	out.WriteString(indent + "- " + strings.TrimSpace(string(line)) + "\n")
	return nil
}

// writeField writes a field of a type at indent as the types.yaml written by hand has it: on a line of its own, and a
// list with the tabs and the fields of its entries below it, an object with its fields, each on a line of its own
// again.
func writeField(out *bytes.Buffer, indent string, field schema.FieldDef) error {
	if !field.HasFields() {
		line, err := yaml.MarshalWithOptions(fieldMap(field), yaml.Flow(true))
		if err != nil {
			return err
		}
		out.WriteString(indent + "- " + strings.TrimSpace(string(line)) + "\n")
		return nil
	}
	for i, item := range fieldMap(field) {
		line, err := yaml.MarshalWithOptions(yaml.MapSlice{item}, yaml.Flow(true))
		if err != nil {
			return err
		}
		lead := indent + "  "
		if i == 0 {
			lead = indent + "- "
		}
		pair := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(string(line)), "{"), "}")
		out.WriteString(lead + pair + "\n")
	}
	if len(field.Groups) > 0 {
		out.WriteString(indent + "  groups:\n")
		for _, group := range field.Groups {
			if err := writeGroup(out, indent+"    ", group); err != nil {
				return err
			}
		}
	}
	out.WriteString(indent + "  fields:\n")
	for _, entryField := range field.Fields {
		if err := writeField(out, indent+"    ", entryField); err != nil {
			return err
		}
	}
	return nil
}

// fieldMap is a field with what it sets, in the order a field is written by hand; the fields of the entries of a list
// and of an object are not among it (see writeField).
func fieldMap(field schema.FieldDef) yaml.MapSlice {
	out := yaml.MapSlice{{Key: "name", Value: field.Name}}
	add := func(key string, value any, set bool) {
		if set {
			out = append(out, yaml.MapItem{Key: key, Value: value})
		}
	}
	add("label", field.Label, field.Label != "")
	add("type", field.Type, true)
	add("required", true, field.Required)
	add("help", field.Help, field.Help != "")
	add("options", field.Options, len(field.Options) > 0)
	if len(field.Labels) > 0 {
		labels := yaml.MapSlice{}
		for _, option := range field.Options {
			if label, ok := field.Labels[option]; ok {
				labels = append(labels, yaml.MapItem{Key: option, Value: label})
			}
		}
		add("labels", labels, true)
	}
	if len(field.Colors) > 0 {
		colors := yaml.MapSlice{}
		for _, option := range field.Options {
			if color, ok := field.Colors[option]; ok {
				colors = append(colors, yaml.MapItem{Key: option, Value: color})
			}
		}
		add("colors", colors, true)
	}
	add("multiple", true, field.Multiple)
	add("min", plainNumber(field.Min), field.Min != nil)
	add("max", plainNumber(field.Max), field.Max != nil)
	add("step", plainNumber(field.Step), field.Step != nil)
	add("only", field.Only, field.Only != "")
	add("types", field.Types, len(field.Types) > 0)
	add("of", field.Of, field.Of != "")
	add("schema", field.Schema, field.Schema != "")
	add("translate", false, field.Translate != nil && !*field.Translate)
	add("group", field.Group, field.Group != "")
	add("after", field.After, field.After != "")
	add("before", field.Before, field.Before != "")
	add("width", field.Width, field.Width != "")
	add("placeholder", field.Placeholder, field.Placeholder != "")
	if field.MinLength != nil {
		add("min_length", *field.MinLength, true)
	}
	if field.MaxLength != nil {
		add("max_length", *field.MaxLength, true)
	}
	add("pattern", field.Pattern, field.Pattern != "")
	if len(field.When) > 0 {
		when := yaml.MapSlice{}
		for _, name := range keysOf(field.When) {
			when = append(when, yaml.MapItem{Key: name, Value: field.When[name].YAML()})
		}
		add("when", when, true)
	}
	return out
}

// plainNumber is a bound of a field as it is written by hand: a whole number without a point (60, not 60.0).
func plainNumber(number *float64) any {
	if number == nil {
		return nil
	}
	if whole := int64(*number); float64(whole) == *number {
		return whole
	}
	return *number
}

// scalarYAML writes a text as a value of YAML, quoted where it needs to be.
func scalarYAML(text string) string {
	data, err := yaml.Marshal(text)
	if err != nil {
		return quotedYAML(text)
	}
	return strings.TrimSpace(string(data))
}

// quotedYAML writes a text in double quotes, as the keys of the translations are written.
func quotedYAML(text string) string {
	data, _ := json.Marshal(text)
	return string(data)
}

// sameSource says whether a source read back from what typesYAML wrote holds what was written: the same types,
// additions and translations.
func sameSource(readBack, written *schema.Source) bool {
	norm := func(source *schema.Source) (map[string]schema.TypeDef, map[string]schema.Addition,
		map[string]map[string]string,
	) {
		types, extend := map[string]schema.TypeDef{}, map[string]schema.Addition{}
		for typeName, def := range source.Types {
			def.Fields = nonNil(def.Fields)
			types[typeName] = def
		}
		for typeName, addition := range source.Extend {
			addition.Fields = nonNil(addition.Fields)
			extend[typeName] = addition
		}
		translations := source.Translations
		if translations == nil {
			translations = map[string]map[string]string{}
		}
		return types, extend, translations
	}
	readTypes, readExtend, readTexts := norm(readBack)
	writtenTypes, writtenExtend, writtenTexts := norm(written)
	return reflect.DeepEqual(readTypes, writtenTypes) && reflect.DeepEqual(readExtend, writtenExtend) &&
		reflect.DeepEqual(readTexts, writtenTexts)
}

// oneLine is a text of the editor on one line, without the spaces around it.
func singleLine(text string) string { return strings.Join(strings.Fields(text), " ") }
