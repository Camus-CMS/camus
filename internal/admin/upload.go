package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// Uploads (see docs/DAM.md, stage 2). An upload is never held in memory as a whole: it waits in a temporary file
// (UploadDir) while it is checked, and goes into the working tree as a stream. On its way:
//
//   - its content is checked against its name (no disguised HTML, no active SVG),
//   - a HEIC photo (iPhones) becomes a JPEG of the same name (ConvertHEIC): no browser but Safari shows HEIC,
//   - the location (GPS) is removed from a picture (StripLocation),
//   - the quota of the site (or of the library) must hold it,
//   - a file with the same content in the site or the library is named; with ?duplicates=refuse the upload stops there
//     (409), so that the editor can use the file that is there instead,
//   - what the file says about itself fills the empty fields of its metadata.
//
//	PUT  /_camus/api/sites/{site}/media/{path...}   upload a file (role "editor")
//	GET  /_camus/api/sites/{site}/storage           how much the media take, and the quota: {"used", "quota", "files"}

func (a *API) registerUploads(mux *http.ServeMux) {
	mux.HandleFunc("PUT /_camus/api/sites/{site}/media/{path...}", a.need(RoleEditor, a.uploadMedia))
	mux.HandleFunc("GET /_camus/api/sites/{site}/storage", a.need(RoleEditor, a.storage))
	mux.HandleFunc("POST /_camus/api/sites/{site}/unpack/{path...}", a.need(RoleEditor, a.unpackZip))
	mux.HandleFunc("POST /_camus/api/sites/{site}/import/wordpress", a.need(RoleEditor, a.importWordPress))
	mux.HandleFunc("POST /_camus/api/sites/{site}/import/typo3", a.need(RoleEditor, a.importTYPO3))
}

// spooled is an upload waiting in a temporary file, with its size and SHA-256.
type spooled struct {
	file *os.File
	size int64
	sum  string
}

// spool copies content into a temporary file of the upload folder, hashing it on the way.
func (a *API) spool(content io.Reader) (*spooled, error) {
	file, err := os.CreateTemp(a.UploadDir, "camus-upload-*")
	if err != nil {
		return nil, err
	}
	hasher := sha256.New()
	size, err := io.Copy(io.MultiWriter(file, hasher), content)
	if err != nil {
		file.Close()
		os.Remove(file.Name())
		return nil, err
	}
	return &spooled{file: file, size: size, sum: hex.EncodeToString(hasher.Sum(nil))}, nil
}

// remove closes the temporary file and deletes it.
func (s *spooled) remove() {
	s.file.Close()
	os.Remove(s.file.Name())
}

// rewind returns the content from its start.
func (s *spooled) rewind() (io.ReadSeeker, error) {
	_, err := s.file.Seek(0, io.SeekStart)
	return s.file, err
}

// rehash computes the SHA-256 anew, after the content changed in place.
func (s *spooled) rehash() error {
	content, err := s.rewind()
	if err != nil {
		return err
	}
	hasher := sha256.New()
	if _, err := io.Copy(hasher, content); err != nil {
		return err
	}
	s.sum = hex.EncodeToString(hasher.Sum(nil))
	return nil
}

// uploadProblem is why an upload is not stored: the status of the answer, the reason, and what goes with it (the
// duplicates, the quota).
type uploadProblem struct {
	Status  int
	Message string
	Extra   map[string]any
}

func (p *uploadProblem) Error() string { return p.Message }

// duplicate is a file with the same content as an upload.
type duplicate struct {
	Site     string `json:"site"`     // the name of its site, or "library"
	Path     string `json:"path"`     // in the site or the library
	Ref      string `json:"ref"`      // how a page refers to it: ref:/… or lib:/…
	Resource string `json:"resource"` // its resource path
}

// uploaded is what became of an upload.
type uploaded struct {
	Site            string         `json:"site"`
	Path            string         `json:"path"`
	Bytes           int64          `json:"bytes"`
	Meta            map[string]any `json:"meta"`
	Imported        []string       `json:"imported"`   // the fields of the metadata the file filled
	Duplicates      []duplicate    `json:"duplicates"` // files with the same content (kept anyway)
	LocationRemoved bool           `json:"location_removed,omitempty"`
	Converted       string         `json:"converted,omitempty"` // "heic": a HEIC photo, stored as the JPEG at Path
}

// uploadTarget checks the site-relative path of an upload: a file of an allowed type, nothing hidden.
func (a *API) uploadTarget(raw string) (string, error) {
	relativePath, err := resource.Clean(raw)
	if err != nil || relativePath == "/" {
		return "", errors.New("invalid path")
	}
	if hiddenOrInternal(relativePath) {
		return "", errors.New("path segments must not start with \".\" or \"_\" (those are never public)")
	}
	if !a.Media.Allowed(relativePath) {
		return "", errors.New("file type not allowed: " + path.Ext(relativePath))
	}
	return relativePath, nil
}

// heicTarget is where an upload to name goes: a HEIC photo, while they are converted, as the JPEG of the same name
// (heic true).
func (a *API) heicTarget(name string) (target string, heic bool) {
	if a.ConvertHEIC && media.IsHEIC(name) {
		return media.JPEGName(name), true
	}
	return name, false
}

// convertHEIC turns a spooled HEIC photo into the JPEG it is stored as (see media.ConvertHEIC), in place.
func (a *API) convertHEIC(upload *spooled) error {
	content, err := upload.rewind()
	if err != nil {
		return err
	}
	data, err := media.ConvertHEIC(content, a.maxPixels())
	if err != nil {
		return &uploadProblem{
			Status:  http.StatusUnprocessableEntity,
			Message: "the HEIC photo cannot be converted: " + err.Error(),
		}
	}
	if err := upload.file.Truncate(0); err != nil {
		return err
	}
	if _, err := upload.file.WriteAt(data, 0); err != nil {
		return err
	}
	upload.size = int64(len(data))
	return upload.rehash()
}

// maxUpload is the largest upload (media.max_upload_bytes).
func (a *API) maxUpload() int64 {
	if a.MaxUpload <= 0 {
		return 50 << 20
	}
	return a.MaxUpload
}

// uploadMedia: PUT /sites/{site}/media/{path...} with the file content as the body. The file ends up at
// <site-root>/<path> and goes live with the next publish. See the top of this file for what happens on the way; the
// answer says what became of it (uploaded).
func (a *API) uploadMedia(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.filesSiteOf(w, r)
	if contentSite == nil {
		return
	}
	target, heic := a.heicTarget(r.PathValue("path"))
	relativePath, err := a.uploadTarget(target)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := a.mayWrite(r.Context(), who, path.Join(contentSite.Root, relativePath)); err != nil {
		a.fail(w, r, err)
		return
	}
	// Uploads take longer than the general server timeouts allow.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(30 * time.Minute))
	limit := a.maxUpload()
	upload, err := a.spool(http.MaxBytesReader(w, r.Body, limit))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeErr(w, http.StatusRequestEntityTooLarge, fmt.Errorf("upload exceeds %s", media.FormatSize(limit)))
		return
	case err != nil:
		a.fail(w, r, err)
		return
	}
	defer upload.remove()
	if heic {
		err = a.convertHEIC(upload)
	}
	var result *uploaded
	if err == nil {
		result, err = a.storeUpload(r.Context(), who, contentSite, relativePath, upload, twinsAsked(r))
	}
	if result != nil && heic {
		result.Converted = "heic"
	}
	var problem *uploadProblem
	if errors.As(err, &problem) {
		body := map[string]any{"error": problem.Message}
		for key, value := range problem.Extra {
			body[key] = value
		}
		writeJSON(w, problem.Status, body)
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

// twinCheck says what an upload does about files with the same content.
type twinCheck int

const (
	twinsNamed   twinCheck = iota // the answer names them, the upload is stored anyway
	twinsRefused                  // the upload is refused (?duplicates=refuse)
	// twinsIgnored: nobody looks for them. An import stores many files, and each search reads every file of the site.
	twinsIgnored
)

// twinsAsked is the twinCheck a request asks for with ?duplicates=refuse.
func twinsAsked(r *http.Request) twinCheck {
	if r.URL.Query().Get("duplicates") == "refuse" {
		return twinsRefused
	}
	return twinsNamed
}

// storeUpload checks a spooled upload and writes it to relativePath of the site (see the top of this file). An
// *uploadProblem says why it was not stored.
func (a *API) storeUpload(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	relativePath string,
	upload *spooled,
	twins twinCheck,
) (*uploaded, error) {
	if upload.size == 0 {
		return nil, &uploadProblem{Status: http.StatusBadRequest, Message: "empty file"}
	}
	if err := media.CheckUploadFile(relativePath, upload.file, upload.size); err != nil {
		return nil, &uploadProblem{Status: http.StatusUnprocessableEntity, Message: err.Error()}
	}
	result := &uploaded{Site: contentSite.Name, Path: relativePath, Bytes: upload.size}
	if a.StripLocation {
		removed, err := media.StripLocation(relativePath, upload.file, upload.size)
		if err != nil {
			return nil, err
		}
		if removed {
			result.LocationRemoved = true
			if err := upload.rehash(); err != nil {
				return nil, err
			}
		}
	}
	full := path.Join(contentSite.Root, relativePath)
	if err := a.checkQuota(ctx, contentSite, full, upload.size); err != nil {
		return nil, err
	}
	duplicates := []duplicate{}
	if twins != twinsIgnored {
		found, err := a.duplicatesOf(ctx, contentSite, full, upload.size, upload.sum)
		if err != nil {
			return nil, err
		}
		duplicates = found
	}
	result.Duplicates = duplicates
	if twins == twinsRefused && len(duplicates) > 0 {
		return nil, &uploadProblem{
			Status:  http.StatusConflict,
			Message: "this file is there already: " + duplicates[0].Ref,
			Extra:   map[string]any{"duplicates": duplicates},
		}
	}
	content, err := upload.rewind()
	if err != nil {
		return nil, err
	}
	if err := resource.PutStream(ctx, a.Guarded, full, content, upload.sum); err != nil {
		return nil, err
	}
	if content, err = upload.rewind(); err != nil {
		return nil, err
	}
	result.Meta, result.Imported = a.metaOnUpload(ctx, who, contentSite, relativePath, content)
	if result.Meta == nil {
		result.Meta = map[string]any{}
	}
	if result.Imported == nil {
		result.Imported = []string{}
	}
	a.Log.InfoContext(ctx,
		"media uploaded",
		"site", contentSite.Name,
		"path", relativePath,
		"bytes", upload.size,
		"imported", result.Imported,
		"duplicates", len(duplicates),
		"location_removed", result.LocationRemoved,
		"user", who.User,
	)
	return result, nil
}

// ---- Duplicates -----------------------------------------------------------------------------

// duplicateSources are where a file of contentSite may have a twin: the site itself and the library; for the library,
// the library and every site.
func (a *API) duplicateSources(contentSite *site.Site) []*site.Site {
	if contentSite.IsLibrary() {
		return append([]*site.Site{contentSite}, a.sites().Sites()...)
	}
	if a.Library {
		return []*site.Site{contentSite, a.sites().Library()}
	}
	return []*site.Site{contentSite}
}

// candidate is a media file that may be a twin: where it lies and how a page refers to it.
type candidate struct {
	site     *site.Site
	path     string // in the site or the library
	resource string
	size     int64
}

func (c candidate) ref() string {
	if c.site.IsLibrary() {
		return model.LibPrefix + c.path
	}
	return "ref:" + c.path
}

// eachMediaFile calls fn with every media file of the sources (what is not a page, metadata or hidden) and its size.
func (a *API) eachMediaFile(ctx context.Context, sources []*site.Site, fn func(candidate)) error {
	for _, source := range sources {
		err := resource.WalkFiles(ctx, a.Raw, source.Root, func(resourcePath string) error {
			relativePath, ok := source.Rel(resourcePath)
			if !ok || a.sites().ForResource(resourcePath) != source || model.IsModelFile(resourcePath) ||
				model.IsMetaFile(resourcePath) || hiddenOrInternal(relativePath) {
				return nil
			}
			if stat, err := resource.StatOf(ctx, a.Raw, resourcePath); err == nil {
				fn(candidate{site: source, path: relativePath, resource: resourcePath, size: stat.Size})
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// duplicatesOf finds the media files with the given size and SHA-256 (see duplicateSources), except the one at target.
// Only files of the same size are hashed, and the hasher remembers the hashes of files that did not change.
func (a *API) duplicatesOf(
	ctx context.Context,
	contentSite *site.Site,
	target string,
	size int64,
	sum string,
) ([]duplicate, error) {
	out := []duplicate{}
	err := a.eachMediaFile(ctx, a.duplicateSources(contentSite), func(file candidate) {
		if file.resource == target || file.size != size {
			return
		}
		if hash, err := a.Publisher.HashOf(ctx, a.Raw, file.resource); err == nil && hash == sum {
			twin := duplicate{Site: file.site.Name, Path: file.path, Ref: file.ref(), Resource: file.resource}
			out = append(out, twin)
		}
	})
	return out, err
}

// findTwins gives every item of a media list the files with the same content (see duplicateSources). Only files that
// share their size with another are hashed.
func (a *API) findTwins(ctx context.Context, contentSite *site.Site, items []mediaItem) error {
	bySize := map[int64][]candidate{}
	err := a.eachMediaFile(ctx, a.duplicateSources(contentSite), func(file candidate) {
		bySize[file.size] = append(bySize[file.size], file)
	})
	if err != nil {
		return err
	}
	hashes := map[string]string{}
	hashOf := func(resourcePath string) string {
		if hash, known := hashes[resourcePath]; known {
			return hash
		}
		hash, err := a.Publisher.HashOf(ctx, a.Raw, resourcePath)
		if err != nil {
			hash = "unreadable " + resourcePath // a twin of nothing
		}
		hashes[resourcePath] = hash
		return hash
	}
	for index := range items {
		item := &items[index]
		group := bySize[item.Size]
		if len(group) < 2 {
			continue
		}
		mine := hashOf(item.Resource)
		for _, other := range group {
			if other.resource != item.Resource && hashOf(other.resource) == mine {
				item.Twins = append(item.Twins, other.ref())
			}
		}
	}
	return nil
}

// ---- Quota ----------------------------------------------------------------------------------

// quotaOf is how much the media of a site may take (0: no limit): its own quota, else that of the configuration; for
// the library its own of the configuration.
func (a *API) quotaOf(contentSite *site.Site) int64 {
	switch {
	case contentSite.IsLibrary():
		return a.LibraryQuota
	case contentSite.QuotaBytes > 0:
		return contentSite.QuotaBytes
	}
	return a.Quota
}

// storageUsed adds up the sizes of the media files of a site (what is not a page or metadata), and counts them.
func (a *API) storageUsed(ctx context.Context, contentSite *site.Site) (used int64, files int, err error) {
	err = resource.WalkFiles(ctx, a.Raw, contentSite.Root, func(resourcePath string) error {
		if a.sites().ForResource(resourcePath) != contentSite || model.IsModelFile(resourcePath) ||
			model.IsMetaFile(resourcePath) || strings.HasPrefix(path.Base(resourcePath), ".") {
			return nil
		}
		if stat, err := resource.StatOf(ctx, a.Raw, resourcePath); err == nil {
			used += stat.Size
			files++
		}
		return nil
	})
	return used, files, err
}

// checkQuota refuses an upload of size bytes to target (replacing what is there) that the quota does not hold (507).
func (a *API) checkQuota(ctx context.Context, contentSite *site.Site, target string, size int64) error {
	quota := a.quotaOf(contentSite)
	if quota <= 0 {
		return nil
	}
	used, _, err := a.storageUsed(ctx, contentSite)
	if err != nil {
		return err
	}
	if stat, err := resource.StatOf(ctx, a.Raw, target); err == nil {
		used -= stat.Size // replaced
	}
	if used+size <= quota {
		return nil
	}
	return &uploadProblem{
		Status: http.StatusInsufficientStorage,
		Message: fmt.Sprintf("the quota of %s is used up: %s of %s are taken, the file has %s",
			contentSite.Name, media.FormatSize(used), media.FormatSize(quota), media.FormatSize(size)),
		Extra: map[string]any{"used": used, "quota": quota},
	}
}

// storage: GET /sites/{site}/storage — how much the media of a site (or of the library) take, and its quota (0: none).
func (a *API) storage(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.filesSiteOf(w, r)
	if contentSite == nil {
		return
	}
	used, files, err := a.storageUsed(r.Context(), contentSite)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"used": used, "quota": a.quotaOf(contentSite), "files": files})
}
