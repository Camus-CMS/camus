package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
)

// The media of a site as a small digital asset management (see docs/DAM.md): what a file says about itself (IPTC/XMP)
// fills its empty metadata, the media list says where each file is used and what it lacks, and the notices sum that up
// before publishing.
//
//	GET  /_camus/api/sites/{site}/media           every media file with its metadata, its uses and its state
//	                                              (see mediaItem; in ui_api.go)
//	POST /_camus/api/sites/{site}/embedded        {"paths": [...]}: take over what the files say into the empty
//	                                              fields of their metadata → {"changed": {path: meta}}
//	GET  /_camus/api/sites/{site}/media-notices   images shown without a description, files whose rights expired or
//	                                              expire within 30 days
//
// An upload takes over what the file says by itself (see uploadMedia), and GET …/meta/{path} returns it as "embedded".

// expiringWithin is how long ahead the media view warns that the rights of a file end.
const expiringWithin = 30 * 24 * time.Hour

func (a *API) registerMedia(mux *http.ServeMux) {
	mux.HandleFunc("POST /_camus/api/sites/{site}/embedded", a.need(RoleEditor, a.takeEmbedded))
	mux.HandleFunc("GET /_camus/api/sites/{site}/media-notices", a.need(RoleEditor, a.mediaNotices))
}

// ---- What a file says about itself ------------------------------------------------

// embeddedOf reads what a media file says about itself, as values of the fields of its metadata that the site defines
// for its kind (see schema.FieldDef.Kinds). Empty for a file that says nothing, and for a folder.
func (a *API) embeddedOf(ctx context.Context, subject *metaSubject, fields []schema.FieldDef) map[string]any {
	if subject.Folder {
		return map[string]any{}
	}
	file, err := resource.Open(ctx, a.Guarded, subject.Resource)
	if err != nil {
		return map[string]any{}
	}
	defer file.Close()
	found, err := media.ReadEmbedded(subject.Resource, file)
	if err != nil {
		a.Log.WarnContext(ctx, "the embedded metadata cannot be read", "path", subject.Resource, "err", err)
	}
	return applicable(found.Meta(), fields, media.KindOf(subject.Resource))
}

// applicable keeps of values those that are fields of the metadata of a file of the given kind.
func applicable(values map[string]any, fields []schema.FieldDef, kind string) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		if value, ok := values[f.Name]; ok && f.For(kind) {
			out[f.Name] = value
		}
	}
	return out
}

// isBlank: a value that counts as not filled in (nothing, an empty text, an empty list).
func isBlank(value any) bool {
	switch value := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(value) == ""
	case []any:
		return len(value) == 0
	}
	return false
}

// fillEmpty fills the empty fields of current with found (what a file says): it never replaces a value somebody
// entered. Tags are added to those there are. It returns the new values and the names of the fields it filled.
func fillEmpty(current, found map[string]any) (map[string]any, []string) {
	out := map[string]any{}
	for name, value := range current {
		out[name] = value
	}
	var filled []string
	for name, value := range found {
		if name == "tags" {
			before := model.Tags(current)
			list, _ := value.([]any)
			merged := model.NormalizeTags(append(anyList(before), list...))
			if len(merged) > len(before) {
				out["tags"] = anyList(merged)
				filled = append(filled, name)
			}
			continue
		}
		if isBlank(current[name]) && !isBlank(value) {
			out[name] = value
			filled = append(filled, name)
		}
	}
	sort.Strings(filled)
	return out, filled
}

// checkedFill is fillEmpty with the values checked against the fields: a field whose value from the file does not pass
// (more tags than allowed, a tag that is too long) keeps what it had.
func checkedFill(
	current, found map[string]any,
	reg *schema.Registry,
	loc *time.Location,
) (map[string]any, []string) {
	values, filled := fillEmpty(current, found)
	problems := len(reg.CheckMeta(values, false, loc))
	if problems == 0 {
		return tidyMeta(values), filled
	}
	kept := filled[:0:0]
	for _, name := range filled {
		trial := map[string]any{}
		for key, value := range values {
			trial[key] = value
		}
		if before, had := current[name]; had {
			trial[name] = before
		} else {
			delete(trial, name)
		}
		if n := len(reg.CheckMeta(trial, false, loc)); n < problems {
			values, problems = trial, n
			continue
		}
		kept = append(kept, name)
	}
	return tidyMeta(values), kept
}

// metaOnUpload takes over what an uploaded file says about itself into the empty fields of its metadata. It returns
// the metadata of the file afterwards and the fields it filled. A problem here never fails the upload: it is logged,
// and the file keeps the metadata it had.
func (a *API) metaOnUpload(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	rel string,
	content io.ReadSeeker,
) (map[string]any, []string) {
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	subject, err := a.metaSubjectOf(ctx, contentSite, rel)
	if err != nil {
		return nil, nil
	}
	current, _, err := a.readMeta(ctx, subject)
	if err != nil {
		return nil, nil
	}
	reg, fields, err := a.metaFields(ctx, contentSite, false)
	if err != nil {
		a.Log.WarnContext(ctx, "the fields of the metadata cannot be loaded", "site", contentSite.Name, "err", err)
		return current, nil
	}
	embedded, err := media.ReadEmbedded(rel, content)
	if err != nil {
		a.Log.WarnContext(ctx, "the embedded metadata cannot be read", "site", contentSite.Name, "path", rel,
			"err", err)
	}
	found := applicable(embedded.Meta(), fields, media.KindOf(rel))
	if len(found) == 0 || a.mayWrite(ctx, who, subject.File) != nil {
		return current, nil
	}
	values, filled := checkedFill(current, found, reg, contentSite.Location())
	if len(filled) == 0 {
		return current, nil
	}
	if err := a.writeMeta(ctx, subject, values, fields); err != nil {
		a.Log.WarnContext(ctx, "the embedded metadata cannot be saved", "site", contentSite.Name, "path", rel,
			"err", err)
		return current, nil
	}
	return values, filled
}

// takeEmbedded takes over what many files say about themselves into the empty fields of their metadata. Everything is
// worked out and checked first; if one cannot be written, nothing is.
func (a *API) takeEmbedded(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.filesSiteOf(w, r)
	if contentSite == nil {
		return
	}
	var in struct {
		Paths []string `json:"paths"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	switch {
	case len(in.Paths) == 0:
		writeErr(w, http.StatusBadRequest, errors.New(`"paths" is required`))
		return
	case len(in.Paths) > maxTaggedPaths:
		writeErr(w, http.StatusBadRequest, fmt.Errorf("at most %d files at once", maxTaggedPaths))
		return
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	ctx := r.Context()
	plan, err := a.planEmbedded(ctx, who, contentSite, in.Paths)
	if err != nil {
		a.failMeta(w, r, err)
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
	a.Log.InfoContext(r.Context(),
		"embedded metadata taken over",
		"site", contentSite.Name,
		"paths", len(in.Paths),
		"changed", len(plan),
		"user", who.User,
	)
	writeJSON(w, http.StatusOK, map[string]any{"changed": changed})
}

// planEmbedded works out the new metadata of every file that says something its metadata do not have yet.
func (a *API) planEmbedded(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	paths []string,
) ([]plannedMeta, error) {
	reg, fields, err := a.metaFields(ctx, contentSite, false)
	if err != nil {
		return nil, err
	}
	var plan []plannedMeta
	seen := map[string]bool{}
	for _, rel := range paths {
		subject, err := a.metaSubjectOf(ctx, contentSite, rel)
		if err != nil {
			return nil, err
		}
		if subject.Folder {
			return nil, badRequest("%s is a folder: only files say something about themselves", subject.Rel)
		}
		if seen[subject.File] {
			continue
		}
		seen[subject.File] = true
		if err := a.mayWrite(ctx, who, subject.File); err != nil {
			return nil, err
		}
		found := a.embeddedOf(ctx, subject, fields)
		if len(found) == 0 {
			continue
		}
		current, _, err := a.readMeta(ctx, subject)
		if err != nil {
			return nil, err
		}
		values, filled := checkedFill(current, found, reg, contentSite.Location())
		if len(filled) == 0 {
			continue
		}
		var before []byte
		if loaded, err := a.Raw.Get(ctx, subject.File); err == nil {
			before = loaded.Data
		}
		plan = append(plan, plannedMeta{subject: subject, values: values, fields: fields, before: before})
	}
	return plan, nil
}

// ---- Where the media are used, and what they lack --------------------------------------

// mediaState is what the media view and the notices say about a file besides its metadata.
type mediaState struct {
	// UsedBy are the pages that refer to it (resource paths, sorted): in a field, in running text, in the settings.
	UsedBy []string `json:"used_by"`
	// Undescribed: an image that a page shows without a description, while the medium has none either and is not
	// marked as decoration.
	Undescribed bool `json:"undescribed,omitempty"`
	// ExpiresAt is when its rights end (RFC 3339; see model.Expiry), Expired says that they have, Expiring that they
	// end within 30 days.
	ExpiresAt string `json:"expires_at,omitempty"`
	Expired   bool   `json:"expired,omitempty"`
	Expiring  bool   `json:"expiring,omitempty"`
	// Twins are the files with the same content, in the site or the library (ref:/… and lib:/…; see duplicateSources).
	Twins []string `json:"twins,omitempty"`
}

// mediaUsage is how the pages of a site use its media files, by the resource path of each file.
type mediaUsage struct {
	usedBy map[string]map[string]bool // file → the pages that refer to it
	bare   map[string]bool            // file → shown by a page that gives it no description of its own
}

func newMediaUsage() *mediaUsage {
	return &mediaUsage{usedBy: map[string]map[string]bool{}, bare: map[string]bool{}}
}

// add takes in the references of a page of contentSite: to its own files (ref:) and to those of the library (lib:). The
// hidden models (the settings, the navigation) count as uses, but not as uses without a description: their theme
// describes a logo, not the page.
func (u *mediaUsage) add(contentSite *site.Site, resourcePath string, pageModel *model.Model) {
	fileOf := func(root, ref string) (string, bool) {
		cleaned, err := resource.Clean(ref)
		if err != nil || path.Ext(cleaned) == "" || model.IsModelFile(cleaned) {
			return "", false
		}
		return path.Join(root, cleaned), true
	}
	use := func(root string, refs []string) {
		for _, ref := range refs {
			if file, ok := fileOf(root, ref); ok {
				if u.usedBy[file] == nil {
					u.usedBy[file] = map[string]bool{}
				}
				u.usedBy[file][resourcePath] = true
			}
		}
	}
	use(contentSite.Root, pageModel.Refs())
	use(site.LibraryDir, pageModel.LibRefs())
	if strings.HasPrefix(path.Base(resourcePath), "_") {
		return
	}
	for _, mediaUse := range pageModel.MediaUses() {
		root := contentSite.Root
		if mediaUse.Library {
			root = site.LibraryDir
		}
		if file, ok := fileOf(root, mediaUse.Ref); ok && mediaUse.Alt == "" {
			u.bare[file] = true
		}
	}
}

// addPage reads the page at resourcePath and takes in its references (see add); a page that cannot be read has none.
func (u *mediaUsage) addPage(ctx context.Context, driver resource.Driver, contentSite *site.Site, resourcePath string) {
	if loaded, err := driver.Get(ctx, resourcePath); err == nil {
		if pageModel, err := model.Parse(resourcePath, loaded.Data); err == nil {
			u.add(contentSite, resourcePath, pageModel)
		}
	}
}

// addPages takes in the references of every page of contentSite (see add).
func (u *mediaUsage) addPages(
	ctx context.Context,
	driver resource.Driver,
	sites *site.Registry,
	contentSite *site.Site,
) error {
	return resource.WalkFiles(ctx, driver, contentSite.Root, func(resourcePath string) error {
		if model.IsModelFile(resourcePath) && sites.ForResource(resourcePath) == contentSite {
			u.addPage(ctx, driver, contentSite, resourcePath)
		}
		return nil
	})
}

// state says what the media view shows about a file: where it is used, whether an image lacks a description, and
// whether its rights end.
func (u *mediaUsage) state(resourcePath string, meta map[string]any, now time.Time, loc *time.Location) mediaState {
	out := mediaState{UsedBy: []string{}}
	for page := range u.usedBy[resourcePath] {
		out.UsedBy = append(out.UsedBy, page)
	}
	sort.Strings(out.UsedBy)
	described := !isBlank(meta["alt"]) || meta["decorative"] == true
	out.Undescribed = media.KindOf(resourcePath) == media.KindImage && !described && u.bare[resourcePath]
	if until, ok := model.Expiry(meta, loc); ok {
		out.ExpiresAt = until.Format(time.RFC3339)
		out.Expired = !now.Before(until)
		out.Expiring = !out.Expired && until.Sub(now) <= expiringWithin
	}
	return out
}

// mediaNotice is a file in the notices: its path, its state.
type mediaNotice struct {
	Path string `json:"path"`
	mediaState
}

// mediaNotices sums up what the media of a site lack, for the overview of changes: how many images are shown without a
// description, how many files expired or expire soon, and the first of them.
func (a *API) mediaNotices(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.filesSiteOf(w, r)
	if contentSite == nil {
		return
	}
	items, err := a.mediaItems(r.Context(), contentSite)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := struct {
		Undescribed int           `json:"undescribed"`
		Expired     int           `json:"expired"`
		Expiring    int           `json:"expiring"`
		Files       []mediaNotice `json:"files"`
	}{Files: []mediaNotice{}}
	for _, item := range items {
		if !item.Undescribed && !item.Expired && !item.Expiring {
			continue
		}
		if item.Undescribed {
			out.Undescribed++
		}
		if item.Expired {
			out.Expired++
		}
		if item.Expiring {
			out.Expiring++
		}
		if len(out.Files) < 100 {
			out.Files = append(out.Files, mediaNotice{Path: item.Path, mediaState: item.mediaState})
		}
	}
	writeJSON(w, http.StatusOK, out)
}
