package admin

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/resource"
)

// Many files at once: a ZIP archive unpacked into a folder (see docs/DAM.md, stage 2).
//
//	POST /_camus/api/sites/{site}/unpack/{folder...}   the archive as the body (?duplicates=refuse as for an upload):
//	                                                   {"uploaded": [...], "skipped": [{"name", "reason"}]}
//
// Every file of the archive is uploaded on its own, with the folders it lies in, and goes through the same checks as
// an upload (see storeUpload); its name is made safe for a reference the way the UI does it ("Bühne 1.JPG" →
// "buehne-1.jpg"). What cannot be (a type that is not allowed, a hidden file, one that is too large, a duplicate that
// is refused, the quota) is skipped and named. The archive may be ten times as large as an upload.

const (
	maxArchiveFiles = 2000
	archiveFactor   = 10 // the archive may be this many uploads large
)

// unpackZip: POST /sites/{site}/unpack/{folder...} with a ZIP archive as the body.
func (a *API) unpackZip(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.filesSiteOf(w, r)
	if contentSite == nil {
		return
	}
	folder, err := resource.Clean("/" + r.PathValue("path"))
	if err != nil || hiddenOrInternal(folder) {
		writeErr(w, http.StatusBadRequest, errors.New("invalid folder"))
		return
	}
	if err := a.mayWrite(r.Context(), who, path.Join(contentSite.Root, folder, "x")); err != nil {
		a.fail(w, r, err)
		return
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(60 * time.Minute))
	limit := a.maxUpload() * archiveFactor
	archive, err := a.spool(http.MaxBytesReader(w, r.Body, limit))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeErr(w, http.StatusRequestEntityTooLarge, fmt.Errorf("the archive exceeds %s", media.FormatSize(limit)))
		return
	case err != nil:
		a.fail(w, r, err)
		return
	}
	defer archive.remove()
	reader, err := zip.NewReader(archive.file, archive.size)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("this is no ZIP archive"))
		return
	}
	if len(reader.File) > maxArchiveFiles {
		writeErr(w, http.StatusUnprocessableEntity, fmt.Errorf("the archive holds more than %d files", maxArchiveFiles))
		return
	}
	type skipped struct {
		Name   string `json:"name"`
		Reason string `json:"reason"`
	}
	out := struct {
		Uploaded []*uploaded `json:"uploaded"`
		Skipped  []skipped   `json:"skipped"`
	}{Uploaded: []*uploaded{}, Skipped: []skipped{}}
	twins := twinsAsked(r)
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() || ignoredInArchive(entry.Name) {
			continue
		}
		result, reason, err := a.unpackEntry(r, who, contentSite.Root, folder, entry, twins)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if reason != "" {
			out.Skipped = append(out.Skipped, skipped{Name: entry.Name, Reason: reason})
			continue
		}
		result.Site = contentSite.Name
		out.Uploaded = append(out.Uploaded, result)
	}
	a.Log.InfoContext(r.Context(), "archive unpacked", "site", contentSite.Name, "folder", folder,
		"files", len(out.Uploaded), "skipped", len(out.Skipped), "user", who.User)
	writeJSON(w, http.StatusCreated, out)
}

// unpackEntry uploads one file of an archive into folder; reason says why it was skipped ("" when it was not).
func (a *API) unpackEntry(
	r *http.Request,
	who *authz.Principal,
	root, folder string,
	entry *zip.File,
	twins twinCheck,
) (result *uploaded, reason string, err error) {
	target, heic := a.heicTarget(path.Join(folder, safeArchivePath(entry.Name)))
	relativePath, err := a.uploadTarget(target)
	if err != nil {
		return nil, err.Error(), nil
	}
	//nolint:gosec // G115: a size of the configuration, never negative
	if entry.UncompressedSize64 > uint64(a.maxUpload()) {
		return nil, "larger than " + media.FormatSize(a.maxUpload()), nil
	}
	content, err := entry.Open()
	if err != nil {
		return nil, "cannot be read: " + err.Error(), nil
	}
	defer content.Close()
	// what the archive says about the size is not believed: no more than an upload is read
	upload, err := a.spool(io.LimitReader(content, a.maxUpload()+1))
	if err != nil {
		return nil, "cannot be read: " + err.Error(), nil
	}
	defer upload.remove()
	if upload.size > a.maxUpload() {
		return nil, "larger than " + media.FormatSize(a.maxUpload()), nil
	}
	contentSite := a.sites().ForResource(path.Join(root, relativePath))
	if contentSite == nil {
		return nil, "outside of the site", nil
	}
	if heic {
		err = a.convertHEIC(upload)
	}
	if err == nil {
		result, err = a.storeUpload(r.Context(), who, contentSite, relativePath, upload, twins)
	}
	var problem *uploadProblem
	if errors.As(err, &problem) {
		return nil, problem.Message, nil
	}
	if result != nil && heic {
		result.Converted = "heic"
	}
	return result, "", err
}

// ignoredInArchive: what archive tools add on their own (macOS resource forks, Finder and Windows thumbnails).
func ignoredInArchive(name string) bool {
	for _, segment := range strings.Split(name, "/") {
		if strings.HasPrefix(segment, "__MACOSX") || segment == ".DS_Store" || strings.EqualFold(segment, "Thumbs.db") {
			return true
		}
	}
	return false
}

var unsafeNameChars = regexp.MustCompile(`[^a-z0-9._-]+`)

// safeArchivePath makes the path of a file in an archive safe for a reference, segment by segment, as the UI does with
// the name of an upload: lower case, umlauts written out, anything else a "-". A segment ".." or "." is dropped, so
// nothing lands outside the folder.
func safeArchivePath(name string) string {
	if !utf8.ValidString(name) {
		name = strings.ToValidUTF8(name, "-")
	}
	replacer := strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")
	var segments []string
	for _, segment := range strings.Split(strings.ReplaceAll(name, `\`, "/"), "/") {
		segment = unsafeNameChars.ReplaceAllString(replacer.Replace(strings.ToLower(segment)), "-")
		segment = strings.Trim(segment, "-")
		if segment == "" || segment == "." || segment == ".." {
			continue
		}
		segments = append(segments, segment)
	}
	return strings.Join(segments, "/")
}
