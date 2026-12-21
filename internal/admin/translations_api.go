package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/translation"
	"github.com/camus-cms/camus/internal/trash"
)

// The language versions of the pages in the editorial UI (see package translation): what the editor of a page shows
// about them.

// translationInfo is what the editor of a page of a site with more than one language shows about its versions.
type translationInfo struct {
	Lang string `json:"lang"` // the language of the page
	// Versions: the resource path of the version of the page in each language that has one, the page itself among
	// them ("" for a version that is a folder without an index page).
	Versions map[string]string `json:"versions"`
	// Original: the page this one translates; nil for an original.
	Original *translationOriginal `json:"original,omitempty"`
}

// translationOriginal is the original of a translation: where it is, and what the translation shows of it.
type translationOriginal struct {
	Path string `json:"path"` // its resource path; "" for a folder without an index page
	Lang string `json:"lang"`
	// Data: the original as the form edits a page (ordered), for showing its texts beside those of the translation.
	Data json.RawMessage `json:"data,omitempty"`
	// Shared: the fields and meta fields the translation shows as the original has them (see schema.Registry.Shared):
	// the form shows them without an input.
	Shared sharedFields `json:"shared"`
	// Base: what the texts of the original are now (translation.Base); Outdated: they are no longer what the
	// translation follows (its translation_base); Before: the original as it was then, when a release still holds that
	// state (ordered, like Data), so that the form can show what changed.
	Base     string          `json:"base,omitempty"`
	Outdated bool            `json:"outdated,omitempty"`
	Before   json.RawMessage `json:"before,omitempty"`
}

type sharedFields struct {
	Fields []string `json:"fields"`
	Meta   []string `json:"meta"`
	// Lists: the lists of entries the translation has texts of its own in, entry by entry (see schema.Entries): the
	// form shows the entries of the original, with inputs for those texts only.
	Lists map[string]schema.Entries `json:"lists,omitempty"`
}

// translationsOf is the index of the versions of the pages of a site in the working tree; nil for a site with one
// language.
func (a *API) translationsOf(ctx context.Context, contentSite *site.Site) (*translation.Index, error) {
	return a.translations.Index(ctx, a.Guarded, contentSite)
}

// translationInfoOf describes the versions of the page at resourcePath (pageModel is what the editor edits: the page,
// or the user's draft of it); nil for a site with one language and for a file that is no page of the site.
func (a *API) translationInfoOf(
	ctx context.Context, contentSite *site.Site, resourcePath string, pageModel *model.Model,
) (*translationInfo, error) {
	if !contentSite.Multilingual() || pageModel == nil {
		return nil, nil
	}
	contentPath, ok := contentSite.PublicPath(resourcePath)
	if !ok {
		return nil, nil
	}
	index, err := a.translationsOf(ctx, contentSite)
	if err != nil {
		return nil, err
	}
	info := &translationInfo{Lang: contentSite.LanguageOf(contentPath), Versions: map[string]string{}}
	for lang, version := range index.Versions(contentPath) {
		info.Versions[lang] = index.File(version)
	}
	info.Versions[info.Lang] = resourcePath
	originalPath := index.Original(contentPath)
	if originalPath == contentPath {
		return info, nil
	}
	original := &translationOriginal{
		Path: index.File(originalPath), Lang: contentSite.LanguageOf(originalPath),
		Shared: sharedFields{Fields: []string{}, Meta: []string{}},
	}
	info.Original = original
	if original.Path == "" {
		return info, nil
	}
	loaded, err := a.Guarded.Get(ctx, original.Path)
	if err != nil {
		return nil, err
	}
	if value, err := parseOrdered(string(loaded.Data)); err == nil {
		original.Data, _ = encodeJSON(value)
	}
	originalModel, err := model.Parse(original.Path, loaded.Data)
	if err != nil || originalModel.Type != pageModel.Type {
		return info, nil // a translation of another type shows nothing of its original
	}
	setup, _, _, err := theme.LoadSetup(ctx, a.Guarded, contentSite)
	if err != nil {
		return nil, err
	}
	sharing := setup.Registry.Shared(pageModel.Type)
	original.Shared.Fields = append(original.Shared.Fields, sharing.Fields...)
	original.Shared.Meta = append(original.Shared.Meta, sharing.Meta...)
	original.Shared.Lists = sharing.Lists
	original.Base = translation.Base(originalModel, sharing)
	if followed, _ := pageModel.Meta[translation.BaseField].(string); followed != "" && followed != original.Base {
		original.Outdated = true
		original.Before = a.originalAsItWas(ctx, original.Path, followed, sharing)
	}
	return info, nil
}

// originalAsItWas is the original at resourcePath as it was when its texts were base (see translation.Base), as the
// newest release that holds that state has it; nil when none does (it was never published so).
func (a *API) originalAsItWas(
	ctx context.Context, resourcePath, base string, sharing schema.Sharing,
) json.RawMessage {
	value := a.originalThen(ctx, resourcePath, base, sharing)
	if value == nil {
		return nil
	}
	data, _ := encodeJSON(value)
	return data
}

// originalThen is originalAsItWas as the page itself (ordered, see parseOrdered); nil when no release holds it.
func (a *API) originalThen(
	ctx context.Context, resourcePath, base string, sharing schema.Sharing,
) yaml.MapSlice {
	if a.Publisher == nil {
		return nil
	}
	history, err := a.Publisher.HistoryOf(ctx, a.Guarded, resourcePath, 50)
	if err != nil {
		return nil
	}
	for _, version := range history.Versions {
		if version.Kind == "deleted" {
			continue
		}
		loaded, err := a.Publisher.FileIn(ctx, version.Release, resourcePath)
		if err != nil {
			continue
		}
		then, err := model.Parse(resourcePath, loaded.Data)
		if err != nil || translation.Base(then, sharing) != base {
			continue
		}
		value, err := parseOrdered(string(loaded.Data))
		if err != nil {
			return nil
		}
		root, _ := value.(yaml.MapSlice)
		return root
	}
	return nil
}

// ---- The versions of the pages and folders of a site, and making a translation ------------------------------------

//	GET  /_camus/api/sites/{site}/translations   the versions of the pages and folders that have some
//	POST /_camus/api/translations                make a translation: {from, lang, to, dry_run}
//	POST /_camus/api/translations/delete         delete an original: {path, keep, dry_run}

func (a *API) registerTranslations(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/sites/{site}/translations", a.need(RoleEditor, a.siteTranslations))
	mux.HandleFunc("POST /_camus/api/translations", a.need(RoleEditor, a.translate))
	mux.HandleFunc("POST /_camus/api/translations/delete", a.need(RoleEditor, a.deleteOriginal))
}

// siteTranslations lists, for every page and folder of a site that has a version in another language, its versions
// by language: those of a page as the resource paths of their models, those of a folder as resource paths of folders.
// What is not listed has none. A site with one language has an empty list.
func (a *API) siteTranslations(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	pages, folders := map[string]map[string]string{}, map[string]map[string]string{}
	index, err := a.translationsOf(r.Context(), contentSite)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if index != nil {
		for _, group := range index.Groups() {
			byFile, byFolder := map[string]string{}, map[string]string{}
			for lang, contentPath := range group {
				if file := index.File(contentPath); file != "" {
					byFile[lang] = file
				}
				byFolder[lang] = path.Join(contentSite.Root, contentPath)
			}
			for _, file := range byFile {
				pages[file] = byFile
			}
			for lang, folder := range byFolder {
				if index.File(group[lang]) == "" || path.Base(index.File(group[lang])) == "index.yaml" {
					folders[folder] = byFolder
				}
			}
		}
	}
	outdated, err := a.outdatedTranslations(r.Context(), contentSite, index)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pages": pages, "folders": folders, "outdated": outdated})
}

// outdatedTranslations are the translations whose original's texts changed since they followed them (see
// translation.BaseField), as resource paths: translation → original.
func (a *API) outdatedTranslations(
	ctx context.Context, contentSite *site.Site, index *translation.Index,
) (map[string]string, error) {
	out := map[string]string{}
	if index == nil {
		return out, nil
	}
	setup, _, _, err := theme.LoadSetup(ctx, a.Guarded, contentSite)
	if err != nil {
		return nil, err
	}
	read := func(file string) *model.Model {
		loaded, err := a.Guarded.Get(ctx, file)
		if err != nil {
			return nil
		}
		pageModel, _ := model.Parse(file, loaded.Data)
		return pageModel
	}
	for _, group := range index.Groups() {
		for _, contentPath := range group {
			originalFile := index.File(index.Original(contentPath))
			file := index.File(contentPath)
			if file == "" || originalFile == "" || file == originalFile {
				continue
			}
			own := read(file)
			if own == nil {
				continue
			}
			followed, _ := own.Meta[translation.BaseField].(string)
			original := read(originalFile)
			if followed == "" || original == nil || original.Type != own.Type {
				continue
			}
			if translation.Base(original, setup.Registry.Shared(own.Type)) != followed {
				out[file] = originalFile
			}
		}
	}
	return out, nil
}

// translateRequest asks for a translation of the page at Source into Lang, at the content path Target (a path in the
// folder of that language). Source may be a folder: then its version is made (or an existing folder linked), without a
// page. Without Target, a dry run proposes one: the folders that have a version in that language already, and the
// names of the original for the rest. Its keys are not "from" and "to" for the reason relocateBody gives.
type translateRequest struct {
	Source string `json:"source"`
	Lang   string `json:"lang"`
	Target string `json:"target"`
	DryRun bool   `json:"dry_run"`
}

// translatePlan is the answer: what the translation is to be (or became), and why it cannot be.
type translatePlan struct {
	From string `json:"from"`
	Lang string `json:"lang"`
	To   string `json:"to"`   // the content path of the translation
	Path string `json:"path"` // its resource path
	// Folders: the folders above the translation, from the folder of the language down, each with the folder of the
	// original it translates. State: "translated" (it is the version of that folder already), "link" (it exists and
	// becomes its version), "new" (it is made as its version).
	Folders  []translateFolder `json:"folders"`
	Problems []string          `json:"problems"`
	DryRun   bool              `json:"dry_run"`
	Done     bool              `json:"done"`
}

type translateFolder struct {
	Original string `json:"original"` // content path of the folder of the original
	Path     string `json:"path"`     // content path of its version
	State    string `json:"state"`
}

func (a *API) translate(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in translateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	ctx := r.Context()
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	plan, source, err := a.planTranslation(ctx, in)
	if err != nil {
		var problem *relocateError
		if errors.As(err, &problem) {
			writeErr(w, problem.Status, problem)
			return
		}
		a.fail(w, r, err)
		return
	}
	if in.DryRun || len(plan.Problems) > 0 {
		status := http.StatusOK
		if !in.DryRun {
			status = http.StatusUnprocessableEntity
		}
		writeJSON(w, status, plan)
		return
	}
	if err := a.mayWrite(r.Context(), who, plan.Path); err != nil {
		a.fail(w, r, err)
		return
	}
	contentSite := a.sites().ForResource(plan.Path)
	for _, folder := range plan.Folders {
		if folder.State == "translated" {
			continue
		}
		if err := a.linkFolder(ctx, path.Join(contentSite.Root, folder.Path), folder.Original); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if source != nil { // a folder alone has no page
		if err := a.Guarded.Put(ctx, plan.Path, source); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	plan.Done = true
	a.Log.InfoContext(r.Context(), "translation made", "from", plan.From, "to", plan.Path, "user", who.User)
	writeJSON(w, http.StatusCreated, plan)
}

// planTranslation checks a request and plans the translation; source is its model as it will be written. A request that
// cannot be (an unknown page, a language the site does not have) is an error, a target that does not fit a problem
// of the plan.
func (a *API) planTranslation(ctx context.Context, in translateRequest) (*translatePlan, []byte, error) {
	from, err := resource.Clean(in.Source)
	if err != nil || hiddenSegment(from) || path.Base(from) == model.MetaDir {
		return nil, nil, badRequest("from must be a page or a folder")
	}
	contentSite := a.sites().ForResource(from)
	if contentSite == nil || contentSite.IsLibrary() || !contentSite.Multilingual() {
		return nil, nil, badRequest("the page is not on a site with more than one language")
	}
	if !contentSite.IsLanguageFolder(in.Lang) && in.Lang != contentSite.Language() {
		return nil, nil, badRequest("%q is not a language of the site %s", in.Lang, contentSite.Name)
	}
	// A folder (from is no page) is translated as a folder: its version is made or linked, without a page.
	folderOnly := !model.IsModelFile(from)
	var fromPath string
	var loaded *resource.Resource
	var pageModel *model.Model
	if folderOnly {
		relative, _ := contentSite.Rel(from)
		exists, err := a.folderExists(ctx, from)
		if err != nil {
			return nil, nil, err
		}
		if !exists || relative == "/" || contentSite.LanguageRoot(contentSite.LanguageOf(relative)) == relative {
			return nil, nil, badRequest("%s is no folder that can be translated", from)
		}
		fromPath = relative
	} else {
		fromPath, _ = contentSite.PublicPath(from)
		if path.Base(fromPath) == "_site" {
			return nil, nil, badRequest("the settings of a site are not translated as a page")
		}
		if loaded, err = a.Guarded.Get(ctx, from); err != nil {
			return nil, nil, err
		}
		if pageModel, err = model.Parse(from, loaded.Data); err != nil {
			return nil, nil, badRequest("the page cannot be read: %v", err)
		}
	}
	index, err := a.translationsOf(ctx, contentSite)
	if err != nil {
		return nil, nil, err
	}
	plan := &translatePlan{
		From: from, Lang: in.Lang, Problems: []string{}, Folders: []translateFolder{}, DryRun: in.DryRun,
	}
	original := index.Original(fromPath) // a translation of a translation translates the original
	if contentSite.LanguageOf(original) == in.Lang {
		plan.Problems = append(plan.Problems, fmt.Sprintf("%s is the original, in %s", original, in.Lang))
		return plan, nil, nil
	}
	if version, ok := index.Version(original, in.Lang); ok {
		plan.Problems = append(plan.Problems, fmt.Sprintf("%s is the translation into %s already", version, in.Lang))
		return plan, nil, nil
	}
	isIndexPage := path.Base(from) == "index.yaml" || path.Base(from) == "index.yml"
	originalRoot := contentSite.LanguageRoot(contentSite.LanguageOf(original))
	targetRoot := contentSite.LanguageRoot(in.Lang)
	segments := splitBelow(original, originalRoot) // the folders and the name of the original below its language
	to := in.Target
	if to == "" { // propose: the versions the folders have, and the names of the original for the rest
		to = targetRoot
		for i, segment := range segments {
			if version, ok := index.Version(path.Join(originalRoot, path.Join(segments[:i+1]...)), in.Lang); ok &&
				i < len(segments)-1 {
				to = version
				continue
			}
			to = path.Join(to, segment)
		}
	}
	to = path.Clean("/" + to)
	plan.To = to
	targetSegments := splitBelow(to, targetRoot)
	switch {
	case contentSite.LanguageOf(to) != in.Lang ||
		(to != targetRoot && !strings.HasPrefix(to, strings.TrimSuffix(targetRoot, "/")+"/")):
		plan.Problems = append(plan.Problems, fmt.Sprintf(
			"%s is not in the folder of %s (%s)", to, in.Lang, targetRoot))
		return plan, nil, nil
	case len(targetSegments) != len(segments):
		plan.Problems = append(plan.Problems, fmt.Sprintf(
			"%s must lie as deep in the folder of %s as the original %s lies in its own", to, in.Lang, original))
		return plan, nil, nil
	}
	for _, segment := range targetSegments {
		if !validFolderName(segment) {
			plan.Problems = append(plan.Problems, fmt.Sprintf(
				"%q is not a valid name: use letters, digits, - and _", segment))
		}
	}
	// the folders above: from the folder of the language down to the one that holds the translation (the folder of an
	// index page is the page itself, which links it); a folder translated as a folder is the last of them
	levels := len(segments)
	if folderOnly {
		levels++
	}
	for depth := 0; depth < levels; depth++ {
		originalFolder := path.Join(originalRoot, path.Join(segments[:depth]...))
		targetFolder := path.Join(targetRoot, path.Join(targetSegments[:depth]...))
		folder := translateFolder{Original: originalFolder, Path: targetFolder}
		if version, ok := index.Version(originalFolder, in.Lang); ok {
			if version != targetFolder {
				plan.Problems = append(plan.Problems, fmt.Sprintf(
					"%s is translated into %s as %s already", originalFolder, in.Lang, version))
			}
			folder.State = "translated"
		} else if other := index.Original(targetFolder); other != targetFolder {
			plan.Problems = append(plan.Problems, fmt.Sprintf("%s translates %s already", targetFolder, other))
		} else if exists, err := a.folderExists(ctx, path.Join(contentSite.Root, targetFolder)); err != nil {
			return nil, nil, err
		} else if exists {
			folder.State = "link"
		} else {
			folder.State = "new"
		}
		plan.Folders = append(plan.Folders, folder)
	}
	switch {
	case folderOnly:
		plan.Path = path.Join(contentSite.Root, to)
		return plan, nil, nil
	case isIndexPage:
		plan.Path = path.Join(contentSite.Root, to, "index.yaml")
	default:
		plan.Path = path.Join(contentSite.Root, to+".yaml")
	}
	for _, cand := range contentSite.Candidates(to) {
		if exists, err := a.Guarded.Exists(ctx, cand); err != nil {
			return nil, nil, err
		} else if exists {
			plan.Problems = append(plan.Problems, fmt.Sprintf("%s exists already", cand))
		}
	}
	if len(plan.Problems) > 0 {
		return plan, nil, nil
	}
	originalModel := pageModel // the texts the translation follows (see translation.Base)
	if original != fromPath {
		originalModel = nil
		if file := index.File(original); file != "" {
			if loaded, err := a.Guarded.Get(ctx, file); err == nil {
				originalModel, _ = model.Parse(file, loaded.Data)
			}
		}
	}
	source, err := a.translationSource(ctx, contentSite, loaded.Data, pageModel, originalModel, original)
	return plan, source, err
}

// splitBelow splits a content path into its segments below a folder ("/en/a/b" below "/en": a, b).
func splitBelow(contentPath, root string) []string {
	rest := strings.Trim(strings.TrimPrefix(contentPath, root), "/")
	if rest == "" {
		return nil
	}
	return strings.Split(rest, "/")
}

// folderExists says whether a folder holds anything, or exists empty.
func (a *API) folderExists(ctx context.Context, dir string) (bool, error) {
	entries, err := a.Raw.List(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return false, nil
	}
	return err == nil && entries != nil, err
}

// translationSource is the model of a new translation of a page: the page as it is (data; comments are lost), without
// the fields it will share with its original, and with the link to the original and the base of the original's texts
// (originalModel; nil for a folder) in its metadata.
func (a *API) translationSource(
	ctx context.Context, contentSite *site.Site, data []byte, pageModel, originalModel *model.Model, original string,
) ([]byte, error) {
	setup, _, _, err := theme.LoadSetup(ctx, a.Guarded, contentSite)
	if err != nil {
		return nil, err
	}
	sharing := setup.Registry.Shared(pageModel.Type)
	value, err := parseOrdered(string(data))
	if err != nil {
		return nil, badRequest("the page cannot be read: %v", err)
	}
	root, _ := value.(yaml.MapSlice)
	link := yaml.MapSlice{{Key: translation.Field, Value: "ref:" + original}}
	if originalModel != nil {
		link = append(link, yaml.MapItem{
			Key: translation.BaseField, Value: translation.Base(originalModel, sharing),
		})
	}
	var out yaml.MapSlice
	placed := false
	for _, item := range root {
		key, _ := item.Key.(string)
		switch key {
		case "meta":
			meta, _ := item.Value.(yaml.MapSlice)
			// a translation is protected by its original (see package access): it needs no setting of its own
			item.Value = append(link, dropKeys(meta, append(append([]string{}, sharing.Meta...),
				translation.Field, translation.BaseField, access.Field))...)
			placed = true
		case "fields":
			fields, _ := item.Value.(yaml.MapSlice)
			item.Value = textsOfLists(dropKeys(fields, sharing.Fields), sharing.Lists)
		}
		out = append(out, item)
		if key == "title" && !placed && !hasKey(root, "meta") {
			out = append(out, yaml.MapItem{Key: "meta", Value: link})
			placed = true
		}
	}
	if !placed {
		out = append(out, yaml.MapItem{Key: "meta", Value: link})
	}
	return marshalYAML(out)
}

// textsOfLists is the fields of a page with its lists of entries as a translation begins with them: each entry with its
// id and its texts only (see schema.Entries.Texts), in the order the page writes them.
func textsOfLists(fields yaml.MapSlice, lists map[string]schema.Entries) yaml.MapSlice {
	out := make(yaml.MapSlice, len(fields))
	for i, item := range fields {
		if own, isList := lists[fmt.Sprint(item.Key)]; isList {
			item.Value = textsOfEntries(item.Value, own)
		}
		out[i] = item
	}
	return out
}

// textsOfEntries is the texts of a list of entries as the page writes them (see textsOfLists).
func textsOfEntries(value any, own schema.Entries) any {
	items, ok := value.([]any)
	if !ok {
		return value
	}
	out := make([]any, 0, len(items))
	for _, raw := range items {
		entry, ok := raw.(yaml.MapSlice)
		if !ok {
			continue
		}
		var texts yaml.MapSlice
		for _, item := range entry {
			name := fmt.Sprint(item.Key)
			switch nested, isList := own.Lists[name]; {
			case name == "id" || slices.Contains(own.Own, name):
				texts = append(texts, item)
			case isList:
				texts = append(texts, yaml.MapItem{Key: item.Key, Value: textsOfEntries(item.Value, nested)})
			}
		}
		out = append(out, texts)
	}
	return out
}

func dropKeys(items yaml.MapSlice, names []string) yaml.MapSlice {
	var out yaml.MapSlice
	for _, item := range items {
		if key, _ := item.Key.(string); !slices.Contains(names, key) {
			out = append(out, item)
		}
	}
	return out
}

func hasKey(items yaml.MapSlice, name string) bool {
	for _, item := range items {
		if key, _ := item.Key.(string); key == name {
			return true
		}
	}
	return false
}

// linkFolder makes the folder at dir (a resource path; it may not exist yet) the version of the folder original (a
// content path), in its metadata: _meta/_folder.yaml, keeping what else they say.
func (a *API) linkFolder(ctx context.Context, dir, original string) error {
	file := model.FolderMetaFileOf(dir)
	var values yaml.MapSlice
	if loaded, err := a.Guarded.Get(ctx, file); err == nil {
		if value, err := parseOrdered(string(loaded.Data)); err == nil {
			values, _ = value.(yaml.MapSlice)
		}
	} else if !errors.Is(err, resource.ErrNotFound) {
		return err
	}
	values = append(yaml.MapSlice{{Key: translation.Field, Value: "ref:" + original}},
		dropKeys(values, []string{translation.Field})...)
	data, err := marshalYAML(values)
	if err != nil {
		return err
	}
	return a.Guarded.Put(ctx, file, data)
}

// ---- Deleting an original -------------------------------------------------------------------------------------------

// deleteOriginalRequest deletes the page at Path, an original with translations: with them (Keep ""), or making the
// one in Keep the original, which the others then translate.
type deleteOriginalRequest struct {
	Path   string `json:"path"`
	Keep   string `json:"keep"`
	DryRun bool   `json:"dry_run"`
}

// deleteOriginalPlan is what deleting the original does (or did): the pages it deletes, the new original and the
// translations that then name it, and the pages that refer to what goes and keep it from going.
type deleteOriginalPlan struct {
	Path     string          `json:"path"`
	Keep     string          `json:"keep,omitempty"`
	Delete   []string        `json:"delete"`
	Original string          `json:"original,omitempty"`
	Repoint  []string        `json:"repoint"`
	Blocked  []blockedDelete `json:"blocked"`
	DryRun   bool            `json:"dry_run"`
	Done     bool            `json:"done"`
	trashed                  // where the pages went in the trash, or that they are too large for it
}

type blockedDelete struct {
	Path string   `json:"path"`
	From []string `json:"from"`
	// Unseen counts the pages that refer to it who asks does not see, which From leaves out (see seenOnly).
	Unseen int `json:"unseen,omitempty"`
}

func (a *API) deleteOriginal(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in deleteOriginalRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	ctx := r.Context()
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	plan, err := a.planDeleteOriginal(ctx, in)
	if err != nil {
		var problem *relocateError
		if errors.As(err, &problem) {
			writeErr(w, problem.Status, problem)
			return
		}
		a.fail(w, r, err)
		return
	}
	if in.DryRun {
		writeJSON(w, http.StatusOK, plan)
		return
	}
	if len(plan.Blocked) > 0 {
		writeJSON(w, http.StatusConflict, plan)
		return
	}
	for _, file := range append(append([]string{}, plan.Delete...), plan.Repoint...) {
		if err := a.mayWrite(r.Context(), who, file); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	// The translations that stay translate the new original now (what they followed is gone), and it is an original;
	// the trash remembers how they were linked, so that bringing the original back links them to it again.
	contentSite := a.sites().ForResource(plan.Path)
	links := map[string]string{}
	var relinks []trash.Relink
	if plan.Original != "" {
		newOriginal, _ := contentSite.PublicPath(plan.Original)
		for _, file := range plan.Repoint {
			links[file] = "ref:" + newOriginal
		}
		links[plan.Original] = ""
		for _, file := range append(slices.Clone(plan.Repoint), plan.Original) {
			relink, err := a.relinkOf(ctx, file, links[file])
			if err != nil {
				a.fail(w, r, err)
				return
			}
			relinks = append(relinks, relink)
		}
	}
	item := trash.Item{Kind: trash.KindPage, Path: plan.Path, Relinks: relinks}
	if plan.trashed, err = a.toTrash(ctx, who, item, plan.Delete); err != nil {
		a.fail(w, r, err)
		return
	}
	for index, relink := range relinks {
		set := map[string]string{}
		if relink.Now != "" {
			set[translation.Field] = relink.Now
		}
		if err := a.editMeta(ctx, relink.Path, set); err != nil {
			if index == 0 {
				a.untrash(ctx, plan.trashed)
			}
			a.fail(w, r, err)
			return
		}
	}
	for index, file := range plan.Delete { // the translations first: they refer to the original
		if err := a.Guarded.Delete(ctx, file); err != nil {
			if index == 0 && len(relinks) == 0 {
				a.untrash(ctx, plan.trashed)
			}
			a.fail(w, r, err)
			return
		}
	}
	a.dropDrafts(ctx, plan.Delete...)
	plan.Done = true
	a.Log.InfoContext(r.Context(), "original deleted", "path", plan.Path, "deleted", len(plan.Delete),
		"original", plan.Original, "user", who.User)
	writeJSON(w, http.StatusOK, plan)
}

// relinkOf is how the page at resourcePath is linked as a translation (translation_of and translation_base of its
// metadata), before a deletion links it to now ("": makes it an original).
func (a *API) relinkOf(ctx context.Context, resourcePath, now string) (trash.Relink, error) {
	loaded, err := a.Guarded.Get(ctx, resourcePath)
	if err != nil {
		return trash.Relink{}, err
	}
	page, err := model.Parse(resourcePath, loaded.Data)
	if err != nil {
		return trash.Relink{}, err
	}
	return trash.Relink{Path: resourcePath, Meta: translationLinks(page), Now: now}, nil
}

// translationLinks are the fields of the metadata of a page that link it as a translation.
func translationLinks(page *model.Model) map[string]string {
	links := map[string]string{}
	for _, key := range []string{translation.Field, translation.BaseField} {
		if value, ok := page.Meta[key]; ok && value != nil {
			links[key] = fmt.Sprint(value)
		}
	}
	return links
}

func (a *API) planDeleteOriginal(ctx context.Context, in deleteOriginalRequest) (*deleteOriginalPlan, error) {
	resourcePath, err := resource.Clean(in.Path)
	if err != nil || !model.IsModelFile(resourcePath) {
		return nil, badRequest("path must be a page")
	}
	contentSite := a.sites().ForResource(resourcePath)
	if contentSite == nil || !contentSite.Multilingual() {
		return nil, badRequest("the page is not on a site with more than one language")
	}
	contentPath, _ := contentSite.PublicPath(resourcePath)
	index, err := a.translationsOf(ctx, contentSite)
	if err != nil {
		return nil, err
	}
	if index.File(contentPath) != resourcePath || index.Original(contentPath) != contentPath {
		return nil, badRequest("%s is no original: delete it as a page", resourcePath)
	}
	plan := &deleteOriginalPlan{
		Path: resourcePath, Keep: in.Keep, Repoint: []string{}, Blocked: []blockedDelete{},
		DryRun: in.DryRun,
	}
	own := contentSite.LanguageOf(contentPath)
	for _, lang := range contentSite.Languages {
		version, ok := index.Versions(contentPath)[lang]
		file := index.File(version)
		switch {
		case !ok || file == "" || lang == own:
		case in.Keep == "":
			plan.Delete = append(plan.Delete, file)
		case lang == in.Keep:
			plan.Original = file
		default:
			plan.Repoint = append(plan.Repoint, file)
		}
	}
	if in.Keep != "" && plan.Original == "" {
		return nil, badRequest("%s has no translation into %q", resourcePath, in.Keep)
	}
	plan.Delete = append(plan.Delete, resourcePath)
	// What else refers to what goes keeps it from going; the versions of the page do not (they go, or name the new
	// original).
	backlinks, err := linkcheck.Backlinks(site.WithAllSites(ctx), a.Guarded, a.sites()) // every page refers
	if err != nil {
		return nil, err
	}
	who := authz.PrincipalFrom(ctx)
	involved := map[string]bool{plan.Original: true}
	for _, file := range append(append([]string{}, plan.Delete...), plan.Repoint...) {
		involved[file] = true
	}
	for _, file := range plan.Delete {
		var from []string
		for _, referrer := range backlinks[file] {
			// the folder of an index page stays: the folders that translate it still have their original
			folderLink := path.Base(referrer) == model.FolderMetaFile && path.Base(file) == "index.yaml"
			if !involved[referrer] && !folderLink {
				from = append(from, referrer)
			}
		}
		if len(from) > 0 {
			seen, unseen := a.seenOnly(who, from)
			plan.Blocked = append(plan.Blocked, blockedDelete{Path: file, From: orEmpty(seen), Unseen: unseen})
		}
	}
	return plan, nil
}

// editMeta sets the given fields of the metadata of the page at resourcePath and drops its link to an original that
// is not among them, together with what it followed of it (translation.BaseField), keeping the rest of the file as it
// is.
func (a *API) editMeta(ctx context.Context, resourcePath string, set map[string]string) error {
	loaded, err := a.Guarded.Get(ctx, resourcePath)
	if err != nil {
		return err
	}
	text := string(loaded.Data)
	for _, key := range []string{translation.BaseField, translation.Field} {
		if _, kept := set[key]; kept {
			continue
		}
		segs := []string{"meta", key}
		out, err := removeYAML(text, segs)
		if errors.Is(err, ErrPatchUnsafe) {
			out, err = rewriteRemoval(text, segs)
		}
		if err != nil {
			return err
		}
		text = out
	}
	for key, value := range set {
		segs := []string{"meta", key}
		out, err := patchYAML(text, segs, value)
		if errors.Is(err, ErrPatchUnsafe) {
			out, err = rewriteYAML(text, segs, value)
		}
		if err != nil {
			return err
		}
		text = out
	}
	return a.Guarded.Put(ctx, resourcePath, []byte(text))
}
