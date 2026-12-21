package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// The metadata of files and folders (see model.IsMetaFile: they lie beside them in a folder "_meta"), and the tags of a
// site.
//
//	GET  /_camus/api/sites/{site}/meta/{path...}   the metadata of a file or folder:
//	                                               {"path", "folder", "meta", "version"}, for a file also
//	                                               "embedded": what it says about itself (see media_api.go)
//	PUT  /_camus/api/sites/{site}/meta/{path...}   {"meta": {...}, "version": "..."} writes them as a whole;
//	                                               with nothing left the file goes
//	GET  /_camus/api/sites/{site}/tags             every tag of the pages, files and folders of the site:
//	                                               [{"tag", "pages", "files", "folders"}]
//	POST /_camus/api/sites/{site}/tags             {"paths": [...], "add": [...], "remove": [...]}:
//	                                               tags of many files and folders at once
//	POST /_camus/api/sites/{site}/meta             {"paths": [...], "set": {...}, "unset": [...]}: fields of
//	                                               many files at once (a credit, rights, an expiry; not the tags)
//
// Paths are site-relative, as the media list and the folder list give them ("/media/logo.png", "/media"). A page has
// its metadata in itself (its "meta"), so it has none here; neither has the root folder of a site, which its settings
// describe.

// maxTaggedPaths bounds how many files and folders one change of tags may touch.
const maxTaggedPaths = 2000

func (a *API) registerMeta(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/sites/{site}/meta/{path...}", a.need(RoleEditor, a.getMeta))
	mux.HandleFunc("PUT /_camus/api/sites/{site}/meta/{path...}", a.need(RoleEditor, a.putMeta))
	mux.HandleFunc("GET /_camus/api/sites/{site}/tags", a.need(RoleEditor, a.tagsList))
	mux.HandleFunc("POST /_camus/api/sites/{site}/tags", a.need(RoleEditor, a.changeTags))
	mux.HandleFunc("POST /_camus/api/sites/{site}/meta", a.need(RoleEditor, a.changeMeta))
}

// metaChange is what changeMeta is asked to do: give the files at the paths the values of set, and take away the
// fields of unset.
type metaChange struct {
	Paths []string       `json:"paths"`
	Set   map[string]any `json:"set"`
	Unset []string       `json:"unset"`
}

// changeMeta sets fields of the metadata of many files at once (the same credit for a whole shoot, say), and takes
// others away. A field a file's kind does not have (an image description for a PDF) is left out for that file.
// Everything is checked first; if one cannot be changed, none is.
func (a *API) changeMeta(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.filesSiteOf(w, r)
	if contentSite == nil {
		return
	}
	var in metaChange
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	ctx := r.Context()
	plan, problems, err := a.planMetaChange(ctx, who, contentSite, in)
	if err != nil {
		a.failMeta(w, r, err)
		return
	}
	if len(problems) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity,
			map[string]any{"error": strings.Join(problems, "; "), "problems": problems})
		return
	}
	if err := a.applyMetaPlan(context.WithoutCancel(ctx), plan); err != nil {
		a.fail(w, r, err)
		return
	}
	changed := map[string]any{}
	for _, planned := range plan {
		changed[planned.subject.Rel] = planned.values
	}
	a.Log.InfoContext(r.Context(), "metadata changed", "site", contentSite.Name, "paths", len(in.Paths),
		"changed", len(plan), "user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{"changed": changed})
}

// planMetaChange works out the new metadata of every file the change concerns and checks them; an error stops it (a
// path or a field that is not allowed).
func (a *API) planMetaChange(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	change metaChange,
) (plan []plannedMeta, problems []string, err error) {
	switch {
	case len(change.Paths) == 0:
		return nil, nil, badRequest(`"paths" is required`)
	case len(change.Paths) > maxTaggedPaths:
		return nil, nil, badRequest("at most %d files at once", maxTaggedPaths)
	case len(change.Set) == 0 && len(change.Unset) == 0:
		return nil, nil, badRequest(`"set" or "unset" must name a field`)
	}
	reg, fields, err := a.metaFields(ctx, contentSite, false)
	if err != nil {
		return nil, nil, err
	}
	byName := map[string]schema.FieldDef{}
	for _, f := range fields {
		byName[f.Name] = f
	}
	for _, name := range append(slices.Collect(maps.Keys(change.Set)), change.Unset...) {
		switch _, known := byName[name]; {
		case name == "tags":
			return nil, nil, badRequest("the tags change through /tags (add, remove)")
		case !known:
			return nil, nil, badRequest("the files of this site have no field %q", name)
		}
	}
	seen := map[string]bool{}
	for _, rel := range change.Paths {
		subject, err := a.metaSubjectOf(ctx, contentSite, rel)
		switch {
		case err != nil:
			return nil, nil, err
		case subject.Folder:
			return nil, nil, badRequest("%s is a folder: only files have these fields", subject.Rel)
		case seen[subject.File]:
			continue
		}
		seen[subject.File] = true
		if err := a.mayWrite(ctx, who, subject.File); err != nil {
			return nil, nil, err
		}
		planned, fileProblems, err := a.planFileMeta(ctx, reg, contentSite, subject, change, byName, fields)
		if err != nil {
			return nil, nil, err
		}
		problems = append(problems, fileProblems...)
		if planned != nil {
			plan = append(plan, *planned)
		}
	}
	return plan, problems, nil
}

// planFileMeta works out the new metadata of one file (nil when they do not change).
func (a *API) planFileMeta(
	ctx context.Context,
	reg *schema.Registry,
	contentSite *site.Site,
	subject *metaSubject,
	change metaChange,
	byName map[string]schema.FieldDef,
	fields []schema.FieldDef,
) (*plannedMeta, []string, error) {
	current, _, err := a.readMeta(ctx, subject)
	if err != nil {
		return nil, nil, err
	}
	kind := media.KindOf(subject.Resource)
	values := map[string]any{}
	for name, value := range current {
		values[name] = value
	}
	for name, value := range change.Set {
		if byName[name].For(kind) {
			values[name] = value
		}
	}
	for _, name := range change.Unset {
		delete(values, name)
	}
	values = tidyMeta(values)
	if reflect.DeepEqual(values, tidyMeta(current)) {
		return nil, nil, nil
	}
	var problems []string
	for _, problem := range reg.CheckMeta(values, false, contentSite.Location()) {
		problems = append(problems, subject.Rel+": "+problem)
	}
	var before []byte
	if loaded, err := a.Raw.Get(ctx, subject.File); err == nil {
		before = loaded.Data
	}
	return &plannedMeta{subject: subject, values: values, fields: fields, before: before}, problems, nil
}

// metaSubject is a file or folder that has metadata, and where they lie.
type metaSubject struct {
	Rel      string // site-relative path of the file or folder
	Resource string // its resource path
	File     string // the resource path of its metadata
	Folder   bool
}

// metaSubjectOf resolves a site-relative path to the file or folder it names. It must exist, be a media file or a
// folder, and lie in this site (not in a site inside it, not in a hidden folder).
func (a *API) metaSubjectOf(ctx context.Context, contentSite *site.Site, rel string) (*metaSubject, error) {
	cleaned, err := resource.Clean("/" + strings.TrimPrefix(rel, "/"))
	if err != nil {
		return nil, badRequest("invalid path")
	}
	if cleaned == "/" {
		return nil, badRequest("the root folder of a site has no metadata of its own (its settings describe it)")
	}
	for _, segment := range strings.Split(cleaned, "/") {
		if strings.HasPrefix(segment, ".") || strings.HasPrefix(segment, "_") {
			return nil, badRequest("hidden files and folders have no metadata")
		}
	}
	resourcePath, err := resource.Clean(path.Join(contentSite.Root, cleaned))
	if err != nil || a.sites().ForResource(resourcePath) != contentSite {
		return nil, badRequest("the path must lie inside the site")
	}
	cleaned, _ = contentSite.Rel(resourcePath)
	if exists, err := a.Raw.Exists(ctx, resourcePath); err != nil {
		return nil, err
	} else if exists {
		switch {
		case model.IsModelFile(resourcePath):
			return nil, badRequest("a page has its metadata in itself (its section meta)")
		case !a.Media.Allowed(resourcePath):
			return nil, badRequest("only media files and folders have metadata here")
		}
		return &metaSubject{Rel: cleaned, Resource: resourcePath, File: model.MetaFileOf(resourcePath)}, nil
	}
	if _, err := a.Raw.List(ctx, resourcePath); err != nil {
		if errors.Is(err, resource.ErrNotFound) {
			return nil, &relocateError{Status: http.StatusNotFound, Message: cleaned + " does not exist"}
		}
		return nil, err
	}
	return &metaSubject{
		Rel:      cleaned,
		Resource: resourcePath,
		File:     model.FolderMetaFileOf(resourcePath),
		Folder:   true,
	}, nil
}

// readMeta returns the metadata of a subject and the version of their file ("" while there is none).
func (a *API) readMeta(ctx context.Context, subject *metaSubject) (map[string]any, string, error) {
	loaded, err := a.Raw.Get(ctx, subject.File)
	if errors.Is(err, resource.ErrNotFound) {
		return map[string]any{}, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	values, err := model.ParseMeta(subject.File, loaded.Data)
	if err != nil {
		return nil, "", badRequest("the metadata of %s cannot be read: %v", subject.Rel, err)
	}
	return values, loaded.Version, nil
}

// tidyMeta cleans metadata before they are written: empty values and "no" go, tags are trimmed and repeats that differ
// only in case dropped.
func tidyMeta(values map[string]any) map[string]any {
	out := map[string]any{}
	for name, value := range values {
		if name == model.MetaTranslations { // the texts in other languages: without the empty ones
			if byLang, ok := value.(map[string]any); ok {
				translations := map[string]any{}
				for lang, texts := range byLang {
					if values, ok := texts.(map[string]any); ok {
						if kept := tidyMeta(values); len(kept) > 0 {
							translations[lang] = kept
						}
					} else {
						translations[lang] = texts // the check says what is wrong with it
					}
				}
				if len(translations) == 0 {
					continue
				}
				value = translations
			}
		}
		switch typed := value.(type) {
		case nil:
			continue
		case bool:
			if !typed { // "no" is the same as nothing (decoration: no)
				continue
			}
		case string:
			if strings.TrimSpace(typed) == "" {
				continue
			}
		case []any:
			if name == "tags" {
				tags := model.NormalizeTags(typed)
				typed = make([]any, len(tags))
				for i, tag := range tags {
					typed[i] = tag
				}
			}
			if len(typed) == 0 {
				continue
			}
			value = typed
		}
		out[name] = value
	}
	return out
}

// encodeMeta writes metadata as YAML: the fields in the order of the schema, then any others by name.
func encodeMeta(values map[string]any, fields []schema.FieldDef) ([]byte, error) {
	var ordered yaml.MapSlice
	done := map[string]bool{}
	for _, f := range fields {
		if value, ok := values[f.Name]; ok {
			ordered = append(ordered, yaml.MapItem{Key: f.Name, Value: value})
			done[f.Name] = true
		}
	}
	var rest []string
	for name := range values {
		if !done[name] {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	for _, name := range rest {
		ordered = append(ordered, yaml.MapItem{Key: name, Value: values[name]})
	}
	return yaml.Marshal(ordered)
}

// metaFields returns the fields of the metadata of a subject in its site, and the registry that checks them.
func (a *API) metaFields(
	ctx context.Context,
	contentSite *site.Site,
	folder bool,
) (*schema.Registry, []schema.FieldDef, error) {
	setup, _, _, err := theme.LoadSetup(ctx, a.Guarded, contentSite)
	if err != nil {
		return nil, nil, err
	}
	if folder {
		return setup.Registry, setup.Registry.FolderMeta(), nil
	}
	return setup.Registry, setup.Registry.FileMeta(), nil
}

// writeMeta stores metadata (already tidied and checked); with no values left, their file is deleted.
func (a *API) writeMeta(
	ctx context.Context,
	subject *metaSubject,
	values map[string]any,
	fields []schema.FieldDef,
) error {
	if len(values) == 0 {
		if err := a.Raw.Delete(ctx, subject.File); err != nil && !errors.Is(err, resource.ErrNotFound) {
			return err
		}
		a.tidyMetaDir(ctx, path.Dir(path.Dir(subject.File)))
		return nil
	}
	data, err := encodeMeta(values, fields)
	if err != nil {
		return err
	}
	return a.Guarded.Put(ctx, subject.File, data)
}

// tidyMetaDir removes the folder "_meta" of dir once it is empty. Not if dir holds nothing else: an empty folder that
// an editor made stays.
func (a *API) tidyMetaDir(ctx context.Context, dir string) {
	pruner, ok := a.Raw.(resource.DirPruner)
	if !ok {
		return
	}
	metaDir := path.Join(dir, model.MetaDir)
	if entries, err := a.Raw.List(ctx, metaDir); err != nil || len(entries) > 0 {
		return
	}
	if entries, err := a.Raw.List(ctx, dir); err != nil || len(entries) < 2 {
		return
	}
	_ = pruner.PruneEmptyDirs(ctx, metaDir)
}

// dropMeta deletes the metadata of a file that was deleted.
func (a *API) dropMeta(ctx context.Context, resourcePath string) {
	if model.IsModelFile(resourcePath) || model.IsMetaFile(resourcePath) || a.sites().ForResource(resourcePath) == nil {
		return
	}
	if err := a.Raw.Delete(ctx, model.MetaFileOf(resourcePath)); err != nil {
		if !errors.Is(err, resource.ErrNotFound) {
			a.Log.WarnContext(ctx, "the metadata of a deleted file stay", "path", resourcePath, "err", err)
		}
		return
	}
	a.tidyMetaDir(ctx, path.Dir(resourcePath))
}

// metaOfDeleted is the file of the metadata of a file that is deleted (see dropMeta), where it has one; "" otherwise.
func (a *API) metaOfDeleted(ctx context.Context, resourcePath string) string {
	if model.IsMetaFile(resourcePath) || a.sites().ForResource(resourcePath) == nil {
		return ""
	}
	meta := model.MetaFileOf(resourcePath)
	if ok, err := a.Raw.Exists(ctx, meta); err != nil || !ok {
		return ""
	}
	return meta
}

func (a *API) failMeta(w http.ResponseWriter, r *http.Request, err error) {
	var problem *relocateError
	if errors.As(err, &problem) {
		writeErr(w, problem.Status, problem)
		return
	}
	a.fail(w, r, err)
}

func (a *API) getMeta(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.filesSiteOf(w, r)
	if contentSite == nil {
		return
	}
	subject, err := a.metaSubjectOf(r.Context(), contentSite, r.PathValue("path"))
	if err != nil {
		a.failMeta(w, r, err)
		return
	}
	values, version, err := a.readMeta(r.Context(), subject)
	if err != nil {
		a.failMeta(w, r, err)
		return
	}
	out := map[string]any{"path": subject.Rel, "folder": subject.Folder, "meta": values, "version": version}
	if !subject.Folder {
		_, fields, err := a.metaFields(r.Context(), contentSite, false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		out["embedded"] = a.embeddedOf(r.Context(), subject, fields) // what the file says about itself (IPTC/XMP)
		// what Camus or the AI service sees in it, to take over or not
		if suggestion, ok := a.suggestedFocus(r.Context(), subject.Resource); ok {
			out["suggested"] = map[string]any{
				"focus": suggestion.Focus.String(), "by": suggestion.By, "subject": suggestion.Subject,
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// putMeta writes the metadata of a file or folder as a whole. "version" is the version they were read in ("" when there
// were none): if someone changed them in the meantime, nothing is written and the answer (409) carries what is there
// now.
func (a *API) putMeta(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.filesSiteOf(w, r)
	if contentSite == nil {
		return
	}
	var in struct {
		Meta    map[string]any `json:"meta"`
		Version string         `json:"version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	ctx := r.Context()
	subject, err := a.metaSubjectOf(ctx, contentSite, r.PathValue("path"))
	if err != nil {
		a.failMeta(w, r, err)
		return
	}
	if err := a.mayWrite(r.Context(), who, subject.File); err != nil {
		a.fail(w, r, err)
		return
	}
	current, version, err := a.readMeta(ctx, subject)
	if err != nil {
		a.failMeta(w, r, err)
		return
	}
	if version != in.Version {
		writeJSON(
			w,
			http.StatusConflict,
			map[string]any{
				"error":    "the metadata were changed by someone else in the meantime",
				"conflict": "changed",
				"meta":     current,
				"version":  version,
			},
		)
		return
	}
	reg, fields, err := a.metaFields(ctx, contentSite, subject.Folder)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	values := tidyMeta(in.Meta)
	if problems := reg.CheckMeta(values, subject.Folder, contentSite.Location()); len(problems) > 0 {
		writeJSON(
			w,
			http.StatusUnprocessableEntity,
			map[string]any{"error": strings.Join(problems, "; "), "problems": problems},
		)
		return
	}
	if err := a.writeMeta(ctx, subject, values, fields); err != nil {
		a.fail(w, r, err)
		return
	}
	_, version, err = a.readMeta(ctx, subject)
	if err != nil {
		a.failMeta(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "metadata saved", "site", contentSite.Name, "path", subject.Rel, "user", who.User)
	writeJSON(
		w,
		http.StatusOK,
		map[string]any{"path": subject.Rel, "folder": subject.Folder, "meta": values, "version": version},
	)
}

// tagCount is a tag of a site and how often it is used.
type tagCount struct {
	Tag     string `json:"tag"`
	Pages   int    `json:"pages"`
	Files   int    `json:"files"`
	Folders int    `json:"folders"`

	spellings map[string]int
}

// tagsList gives every tag of the pages, files and folders of a site, for the suggestions while typing and the filter
// of the media view. Tags that differ only in case are one; it is written the way it is used most often. Sorted by
// name.
func (a *API) tagsList(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.filesSiteOf(w, r)
	if contentSite == nil {
		return
	}
	ctx := r.Context()
	tally := tagTally{}
	err := resource.WalkFiles(ctx, a.Guarded, contentSite.Root, func(resourcePath string) error {
		if tags, kind := a.tagsOf(ctx, contentSite, resourcePath); kind != "" {
			tally.count(tags, kind)
		}
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, tally.sorted())
}

// tagsOf reads the tags of a page, or those in the metadata of a file or folder, and says which of the three it is
// ("page", "file", "folder"). For anything else ("": another site, a hidden or internal path, a file that cannot be
// read) it has none.
func (a *API) tagsOf(ctx context.Context, contentSite *site.Site, resourcePath string) ([]string, string) {
	if a.sites().ForResource(resourcePath) != contentSite {
		return nil, ""
	}
	isMeta := model.IsMetaFile(resourcePath)
	subject := resourcePath
	if isMeta {
		subject, _, _ = model.MetaSubject(resourcePath)
	} else if !model.IsModelFile(resourcePath) {
		return nil, ""
	}
	if relativePath, ok := contentSite.Rel(subject); !ok || hiddenOrInternal(relativePath) {
		return nil, ""
	}
	loaded, err := a.Guarded.Get(ctx, resourcePath)
	if err != nil {
		return nil, ""
	}
	if !isMeta {
		pageModel, err := model.Parse(resourcePath, loaded.Data)
		if err != nil {
			return nil, ""
		}
		return model.Tags(pageModel.Meta), "page"
	}
	values, err := model.ParseMeta(resourcePath, loaded.Data)
	if err != nil {
		return nil, ""
	}
	if _, folder, _ := model.MetaSubject(resourcePath); folder {
		return model.Tags(values), "folder"
	}
	return model.Tags(values), "file"
}

// tagTally counts the tags: tags that differ only in case are one (the key is the tag in lower case).
type tagTally map[string]*tagCount

// count counts the tags of a page, a file or a folder (kind).
func (t tagTally) count(tags []string, kind string) {
	for _, tag := range tags {
		key := strings.ToLower(tag)
		entry := t[key]
		if entry == nil {
			entry = &tagCount{spellings: map[string]int{}}
			t[key] = entry
		}
		entry.spellings[tag]++
		switch kind {
		case "page":
			entry.Pages++
		case "file":
			entry.Files++
		case "folder":
			entry.Folders++
		}
	}
}

// sorted returns the tags sorted by name, each written the way it is used most often.
func (t tagTally) sorted() []tagCount {
	out := make([]tagCount, 0, len(t))
	for _, entry := range t {
		best := ""
		for spelling, n := range entry.spellings {
			if best == "" || n > entry.spellings[best] || n == entry.spellings[best] && spelling < best {
				best = spelling
			}
		}
		entry.Tag = best
		out = append(out, *entry)
	}
	sort.Slice(out, func(i, j int) bool {
		x, y := strings.ToLower(out[i].Tag), strings.ToLower(out[j].Tag)
		return x < y || x == y && out[i].Tag < out[j].Tag
	})
	return out
}

// hiddenOrInternal: does a site-relative path lie in a hidden or internal folder, or is it such a file ("_site.yaml",
// ".git")?
func hiddenOrInternal(relativePath string) bool {
	for _, segment := range strings.Split(relativePath, "/") {
		if strings.HasPrefix(segment, ".") || strings.HasPrefix(segment, "_") {
			return true
		}
	}
	return false
}

// changeTags adds tags to many files and folders at once and removes others (without regard to case). Everything is
// checked first; if one cannot be changed, nothing is.
func (a *API) changeTags(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.filesSiteOf(w, r)
	if contentSite == nil {
		return
	}
	change, err := readTagChange(w, r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	ctx := r.Context()
	plan, problems, err := a.planTagChange(ctx, who, contentSite, change)
	if err != nil {
		a.failMeta(w, r, err)
		return
	}
	if len(problems) > 0 {
		body := map[string]any{"error": strings.Join(problems, "; "), "problems": problems}
		writeJSON(w, http.StatusUnprocessableEntity, body)
		return
	}
	// Once begun, every change is made (or undone) even if the client goes away.
	if err := a.applyMetaPlan(context.WithoutCancel(ctx), plan); err != nil {
		a.fail(w, r, err)
		return
	}
	changed := map[string]any{}
	for _, planned := range plan {
		changed[planned.subject.Rel] = planned.values
	}
	a.Log.InfoContext(r.Context(),
		"tags changed",
		"site", contentSite.Name,
		"paths", len(change.paths),
		"changed", len(plan),
		"add", change.add,
		"user", who.User,
	)
	writeJSON(w, http.StatusOK, map[string]any{"changed": changed})
}

// tagChange is what changeTags is asked to do: to the files and folders at the site-relative paths, add tags and
// remove others (remove holds them in lower case).
type tagChange struct {
	paths  []string
	add    []string
	remove map[string]bool
}

// readTagChange reads the request of changeTags and checks that it names paths and tags.
func readTagChange(w http.ResponseWriter, r *http.Request) (tagChange, error) {
	var in struct {
		Paths  []string `json:"paths"`
		Add    []string `json:"add"`
		Remove []string `json:"remove"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		return tagChange{}, err
	}
	switch {
	case len(in.Paths) == 0:
		return tagChange{}, errors.New(`"paths" is required`)
	case len(in.Paths) > maxTaggedPaths:
		return tagChange{}, fmt.Errorf("at most %d files and folders at once", maxTaggedPaths)
	}
	change := tagChange{paths: in.Paths, add: model.NormalizeTags(anyList(in.Add)), remove: map[string]bool{}}
	for _, tag := range model.NormalizeTags(anyList(in.Remove)) {
		change.remove[strings.ToLower(tag)] = true
	}
	if len(change.add) == 0 && len(change.remove) == 0 {
		return tagChange{}, errors.New(`"add" or "remove" must name a tag`)
	}
	return change, nil
}

// apply returns the tags without those to remove and with those to add.
func (change tagChange) apply(tags []string) []string {
	var next []any
	for _, tag := range tags {
		if !change.remove[strings.ToLower(tag)] {
			next = append(next, tag)
		}
	}
	for _, tag := range change.add {
		next = append(next, tag)
	}
	return model.NormalizeTags(next)
}

// plannedMeta is the new metadata of a file or folder, with the file as it was (nil when there was none) for the
// undo.
type plannedMeta struct {
	subject *metaSubject
	values  map[string]any
	fields  []schema.FieldDef
	before  []byte
}

// planTagChange works out the new metadata of every file and folder whose tags change, and checks them against the
// schema of their kind: problems are what the schema refuses. An error stops it (a path that is not allowed, metadata
// that cannot be read).
func (a *API) planTagChange(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	change tagChange,
) (plan []plannedMeta, problems []string, err error) {
	setups := map[bool]*schema.Registry{} // per kind: folder or file
	fieldsOf := map[bool][]schema.FieldDef{}
	seen := map[string]bool{}
	for _, rel := range change.paths {
		subject, err := a.metaSubjectOf(ctx, contentSite, rel)
		if err != nil {
			return nil, nil, err
		}
		if seen[subject.File] {
			continue
		}
		seen[subject.File] = true
		if err := a.mayWrite(ctx, who, subject.File); err != nil {
			return nil, nil, err
		}
		if setups[subject.Folder] == nil {
			reg, fields, err := a.metaFields(ctx, contentSite, subject.Folder)
			if err != nil {
				return nil, nil, err
			}
			setups[subject.Folder], fieldsOf[subject.Folder] = reg, fields
		}
		values, _, err := a.readMeta(ctx, subject)
		if err != nil {
			return nil, nil, err
		}
		old := model.Tags(values)
		next := change.apply(old)
		if strings.Join(next, "\x00") == strings.Join(old, "\x00") {
			continue
		}
		values["tags"] = anyList(next)
		values = tidyMeta(values)
		for _, problem := range setups[subject.Folder].CheckMeta(values, subject.Folder, contentSite.Location()) {
			problems = append(problems, subject.Rel+": "+problem)
		}
		var before []byte
		if loaded, err := a.Raw.Get(ctx, subject.File); err == nil {
			before = loaded.Data
		}
		planned := plannedMeta{subject: subject, values: values, fields: fieldsOf[subject.Folder], before: before}
		plan = append(plan, planned)
	}
	return plan, problems, nil
}

// applyMetaPlan writes the planned metadata (of a change of tags, or of what files say about themselves). If one cannot
// be written, it puts back what it wrote before.
func (a *API) applyMetaPlan(ctx context.Context, plan []plannedMeta) error {
	for index, change := range plan {
		err := a.writeMeta(ctx, change.subject, change.values, change.fields)
		if err == nil {
			continue
		}
		for _, done := range plan[:index] {
			if done.before == nil {
				_ = a.Raw.Delete(ctx, done.subject.File)
			} else {
				_ = a.Raw.Put(ctx, done.subject.File, done.before)
			}
		}
		return fmt.Errorf("change the metadata of %s: %w (everything was undone)", change.subject.Rel, err)
	}
	return nil
}

func anyList[T any](list []T) []any {
	out := make([]any, len(list))
	for i, x := range list {
		out[i] = x
	}
	return out
}
