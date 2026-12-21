package admin

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/siteimport"
	"github.com/camus-cms/camus/internal/wordpress"
)

// Importing a site from WordPress (see "Coming from WordPress" in docs/EDITORIAL.md; package wordpress converts).
//	POST /_camus/api/sites/{site}/import/wordpress?posts=posts&media=media&drafts=true&dry_run=true
//	    the export of WordPress as the body: its file (Tools → Export, a WXR file), or a ZIP archive with that file
//	    and the folder wp-content/uploads of the old site; or, as JSON, {"address": "https://…"} of a site that is
//	    online, whose REST API is asked (with "user" and "password", an application password of WordPress, for its
//	    drafts, menus and the content as written, see wordpress.ReadREST). The answer is a stream of lines of JSON
//	    (NDJSON): {"step": "read", "kind": "posts", "count": 100}, {"step": "planned", "pages": 40, "files": 25},
//	    {"step": "files", "done": 12, "total": 25} and {"step": "pages", "done": 20, "total": 40} while it works,
//	    then {"report": {...}} and {"done": true}, or {"error": "..."} when it had to stop.
//
// The import itself is that of every system (see siteimport_api.go); a home page without content gets the list of the
// newest posts.

// importFromSite is the body of an import that asks a site of WordPress that is online, through its REST API.
type importFromSite struct {
	Address  string `json:"address"`  // the address of its home page
	User     string `json:"user"`     // with Password: an application password of WordPress
	Password string `json:"password"` // sent for this import alone, and kept nowhere
}

// importWordPress: POST /sites/{site}/import/wordpress (see the top of this file).
func (a *API) importWordPress(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	query := r.URL.Query()
	opts := wordpress.Options{Drafts: query.Get("drafts") == "true", Now: time.Now(), JPEGForHEIC: a.ConvertHEIC}
	var err error
	if opts.Posts, err = importFolder(query.Get("posts"), "posts"); err == nil {
		opts.Media, err = importFolder(query.Get("media"), "media")
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := a.mayWrite(r.Context(), who, path.Join(contentSite.Root, opts.Posts, "index.yaml")); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := context.WithoutCancel(r.Context()) // half an import helps nobody
	var source *importSource
	var stream *importStream
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var in importFromSite
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil ||
			strings.TrimSpace(in.Address) == "" {
			writeErr(w, http.StatusBadRequest, errors.New(`"address" is required: the address of the site`))
			return
		}
		stream = beginImport(w)
		restOpts := wordpress.RESTOptions{Client: a.fetchClient(), Drafts: opts.Drafts,
			Progress: func(kind string, count int) {
				stream.line(map[string]any{"step": "read", "kind": kind, "count": count})
			}}
		if in.User != "" || in.Password != "" {
			restOpts.SignIn = &wordpress.SignIn{User: in.User, Password: strings.ReplaceAll(in.Password, " ", "")}
		}
		export, err := wordpress.ReadREST(ctx, in.Address, restOpts)
		if err != nil {
			a.importStopped(ctx, contentSite, who, stream, err)
			return
		}
		source = wordPressSource(export, nil, opts)
	} else {
		uploaded, cleanup, ok := a.uploadedExport(w, r, func(body *spooled, limit int64) (*importSource, error) {
			return readWordPressExport(body, limit, opts)
		})
		if !ok {
			return
		}
		defer cleanup()
		source, stream = uploaded, beginImport(w)
	}
	a.finishImport(ctx, who, contentSite, source, query.Get("dry_run") == "true", stream)
}

// wordPressSource is an import of an export of WordPress, with the uploads in an archive sent with it (by their paths
// below wp-content/uploads).
func wordPressSource(export *wordpress.Export, uploads map[string]*zip.File, opts wordpress.Options) *importSource {
	return &importSource{
		system:  "WordPress",
		uploads: uploads,
		plan: func(missing map[string]bool) *siteimport.Plan {
			opts.Missing = missing
			return wordpress.Convert(export, opts)
		},
		listAtHome: true,
	}
}

// uploadedExport reads with read the export sent as the body of an import, or answers why it cannot. cleanup removes
// it from the disk when the import is done.
func (a *API) uploadedExport(
	w http.ResponseWriter,
	r *http.Request,
	read func(body *spooled, limit int64) (*importSource, error),
) (*importSource, func(), bool) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(60 * time.Minute))
	limit := a.maxUpload() * archiveFactor
	body, err := a.spool(http.MaxBytesReader(w, r.Body, limit))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeErr(w, http.StatusRequestEntityTooLarge, fmt.Errorf("the export exceeds %s", media.FormatSize(limit)))
		return nil, nil, false
	case err != nil:
		a.fail(w, r, err)
		return nil, nil, false
	}
	source, err := read(body, limit)
	if err != nil {
		body.remove()
		source.removeHeld()
		writeErr(w, http.StatusUnprocessableEntity, err)
		return nil, nil, false
	}
	return source, func() { body.remove(); source.removeHeld() }, true
}

// zipMagic begins every ZIP archive.
var zipMagic = []byte("PK\x03\x04")

// readWordPressExport reads what an import from WordPress was sent: the file of an export, or a ZIP archive with it and
// the uploads.
func readWordPressExport(body *spooled, limit int64, opts wordpress.Options) (*importSource, error) {
	content, err := body.rewind()
	if err != nil {
		return nil, err
	}
	start := make([]byte, len(zipMagic))
	if _, err := io.ReadFull(content, start); err != nil || !bytes.Equal(start, zipMagic) {
		if content, err = body.rewind(); err != nil {
			return nil, err
		}
		export, err := wordpress.ReadWXR(content)
		if err != nil {
			return nil, notAnExport(err)
		}
		return wordPressSource(export, nil, opts), nil
	}
	archive, err := zip.NewReader(body.file, body.size)
	if err != nil {
		return nil, errors.New("the ZIP archive cannot be read: " + err.Error())
	}
	if len(archive.File) > maxImportEntries {
		return nil, fmt.Errorf("the archive holds more than %d files", maxImportEntries)
	}
	uploads := map[string]*zip.File{}
	var exports []*zip.File
	for _, entry := range archive.File {
		name := strings.TrimPrefix(strings.ReplaceAll(entry.Name, `\`, "/"), "./")
		if entry.FileInfo().IsDir() || ignoredInArchive(name) {
			continue
		}
		if strings.EqualFold(path.Ext(name), ".xml") {
			exports = append(exports, entry)
			continue
		}
		if match := uploadsEntry.FindStringSubmatch(name); match != nil {
			uploads[match[1]] = entry
		} else if _, taken := uploads[name]; !taken { // an archive of what lies inside uploads
			uploads[name] = entry
		}
	}
	var whole *wordpress.Export
	unpacked := newUnpacked(limit)
	// Tools for large sites split the export into several files: their items are taken together.
	for _, entry := range exports {
		file, err := unpacked.open(entry)
		if err != nil {
			return nil, err
		}
		export, err := wordpress.ReadWXR(file)
		file.Close()
		switch {
		case unpacked.over: // the reader of WXR may take the end of what it may read for a file that is none
			return nil, unpacked.tooLarge()
		case errors.Is(err, wordpress.ErrNotWXR):
			continue
		case err != nil:
			return nil, fmt.Errorf("%s: %w", entry.Name, notAnExport(err))
		case whole == nil:
			whole = export
		default:
			merge(whole, export)
		}
	}
	if whole == nil {
		return nil, errors.New("the archive holds no export of WordPress (the file of Tools → Export)")
	}
	return wordPressSource(whole, uploads, opts), nil
}

// uploadsEntry is a file of an archive that lies in the folder of the uploads of WordPress, and its path there.
var uploadsEntry = regexp.MustCompile(`(?i)(?:^|/)uploads/(?:sites/\d+/)?(.+)$`)

func notAnExport(err error) error {
	if errors.Is(err, wordpress.ErrNotWXR) {
		return errors.New("this is no export of WordPress (the file of Tools → Export) nor a ZIP archive with one")
	}
	return errors.New("the export cannot be read: " + err.Error())
}

// merge adds the authors and items of a part of an export to the first part.
func merge(into, part *wordpress.Export) {
	for login, name := range part.Authors {
		if _, known := into.Authors[login]; !known {
			if into.Authors == nil {
				into.Authors = map[string]string{}
			}
			into.Authors[login] = name
		}
	}
	into.Items = append(into.Items, part.Items...)
}

// listPostsAtHome gives the home page of the site a list of the newest posts, while it has no content at all: the page
// a new site begins with.
func (a *API) listPostsAtHome(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	plan *siteimport.Plan,
	dryRun bool,
) (bool, error) {
	homePath := path.Join(contentSite.Root, "index.yaml")
	if a.mayWrite(ctx, who, homePath) != nil {
		return false, nil
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	loaded, err := a.Guarded.Get(ctx, homePath)
	if errors.Is(err, resource.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	home, err := model.Parse(homePath, loaded.Data)
	if err != nil || home.Type != "page" || len(home.Fields) > 0 {
		return false, nil //nolint:nilerr // a home page that cannot be read is no empty one
	}
	source := "/posts"
	for _, page := range plan.Pages {
		if page.Kind == "list" {
			source = "/" + path.Dir(page.Path)
		}
	}
	list, err := marshalYAML(yaml.MapSlice{{Key: "fields", Value: yaml.MapSlice{{Key: "elements", Value: []any{
		yaml.MapSlice{
			{Key: "type", Value: "article-list"}, {Key: "source", Value: source}, {Key: "limit", Value: 6},
			{Key: "layout", Value: "cards"},
		},
	}}}}})
	if err != nil || dryRun {
		return err == nil, err
	}
	text := strings.TrimRight(string(loaded.Data), "\n") + "\n" + string(list)
	return true, a.Guarded.Put(ctx, homePath, []byte(text))
}
