package admin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// The tools of the MCP server that delete, move, copy and upload pages, files and folders, describe files, and bring
// back what was deleted (see mcp_tools.go). Each takes the route the UI takes:
//
//	delete          DELETE /resources/{path}      a page or a file (with its metadata), into the trash;
//	                POST /folders/delete          a folder with all it holds;
//	                POST /translations/delete     an original with its translations, or one of them becoming the
//	                                              original
//	move            POST /files/move              a page, a file or a folder, the links to it rewritten
//	copy            POST /files/copy              the same, copied
//	upload_file     PUT /sites/{s}/media/{path}   a file from an address on the internet, or sent in base64
//	set_file_meta   POST /sites/{s}/meta          values of the metadata of files (alternative text, credit …)
//	list_trash      GET /trash                    what was deleted, and how long the trash keeps it
//	restore_deleted POST /trash/{id}/restore      a deletion comes back

// ---- Deleting -----------------------------------------------------------------------------------------------------

type mcpDeleteInput struct {
	Path   string  `json:"path"              jsonschema:"the page, file or folder, as /sites/blog/posts/old.yaml"`
	Keep   *string `json:"keep,omitempty"    jsonschema:"of an original: empty, or the language whose version stays"`
	DryRun bool    `json:"dry_run,omitempty" jsonschema:"only say what would go, and what stands in the way"`
}

// mcpSingleDeletion says what deleting a single page or file does, for a dry run: the route deletes without one.
const mcpSingleDeletion = "A page goes alone, a file with its metadata, into the trash. Neither goes while other " +
	"pages refer to it: the deletion then names them."

func (c *mcpCall) deleteResource(_ context.Context, in mcpDeleteInput) (any, error) {
	resourcePath, err := c.resourcePath(in.Path)
	if err != nil {
		return nil, err
	}
	if contentSite := c.api.sites().ForResource(resourcePath); contentSite != nil && contentSite.Root == resourcePath {
		return nil, errors.New(resourcePath + " is a whole site: an administrator deletes a site in Sites, not here")
	}
	if folder, _ := c.api.folderExists(c.ctx, resourcePath); folder && !model.IsModelFile(resourcePath) {
		var plan map[string]any
		body := map[string]any{"path": resourcePath, "dry_run": in.DryRun}
		if err := c.json(http.MethodPost, "/_camus/api/folders/delete", body, &plan); err != nil {
			return nil, err
		}
		return c.deleted(plan, in.DryRun), nil
	}
	if model.IsModelFile(resourcePath) {
		versions, err := c.otherVersions(resourcePath)
		if err != nil {
			return nil, err
		}
		if len(versions) > 0 {
			return c.deleteOriginal(resourcePath, versions, in)
		}
	}
	if in.DryRun {
		return map[string]any{"path": resourcePath, "dry_run": true, "note": mcpSingleDeletion}, nil
	}
	var kept map[string]any
	if err := c.json(http.MethodDelete, apiURL("/_camus/api/resources"+resourcePath, nil), nil, &kept); err != nil {
		return nil, err
	}
	kept["path"] = resourcePath
	return c.deleted(kept, false), nil
}

// deleted is the answer of a deletion: what the route answered, with whether it was done and what follows from it.
func (c *mcpCall) deleted(answer map[string]any, dryRun bool) map[string]any {
	if dryRun {
		return answer
	}
	answer["done"] = true
	note := "It stays live until the next publish."
	if id, _ := answer["trash"].(string); id != "" {
		note += " restore_deleted with the id " + id + " brings it back from the trash."
	} else if tooLarge, _ := answer["too_large_for_trash"].(bool); tooLarge {
		note += " It was too large for the trash: it is gone for good."
	}
	answer["note"] = note
	return answer
}

// otherVersions are the versions of the original page at resourcePath in the other languages of its site, by
// language; none for a page that translates another, or that has no translations.
func (c *mcpCall) otherVersions(resourcePath string) (map[string]string, error) {
	var doc modelDoc
	if err := c.json(http.MethodGet, modelURL(resourcePath, nil), nil, &doc); err != nil {
		return nil, err
	}
	versions := map[string]string{}
	if doc.Translation == nil || doc.Translation.Original != nil {
		return versions, nil
	}
	for lang, version := range doc.Translation.Versions {
		if lang != doc.Translation.Lang && version != "" {
			versions[lang] = version
		}
	}
	return versions, nil
}

// deleteOriginal deletes an original page whose translations go with it or keep one of them as the new original (see
// translations_api.go). Which, the agent says: it asks its person, as the UI asks the editor.
func (c *mcpCall) deleteOriginal(resourcePath string, versions map[string]string, in mcpDeleteInput) (any, error) {
	languages := make([]string, 0, len(versions))
	for lang := range versions {
		languages = append(languages, lang)
	}
	slices.Sort(languages)
	if in.Keep == nil {
		return nil, fmt.Errorf("%s is the original of its versions in %s (%v): say with keep what becomes of them, "+
			"after you asked your person: \"\" deletes them as well, a language makes its version the original, "+
			"which the others then translate", resourcePath, strings.Join(languages, ", "), versions)
	}
	var plan map[string]any
	body := map[string]any{"path": resourcePath, "keep": *in.Keep, "dry_run": in.DryRun}
	if err := c.json(http.MethodPost, "/_camus/api/translations/delete", body, &plan); err != nil {
		return nil, err
	}
	return c.deleted(plan, in.DryRun), nil
}

// resourcePath is a path the agent names, cleaned, within the site a call is bound to.
func (c *mcpCall) resourcePath(given string) (string, error) {
	resourcePath, err := resource.Clean(strings.TrimSpace(given))
	if err != nil || resourcePath == "/" {
		return "", errors.New("name a page, a file or a folder, as /sites/blog/posts/hello.yaml")
	}
	return resourcePath, c.admitPath(resourcePath)
}

// ---- Moving and copying -------------------------------------------------------------------------------------------

type mcpMoveInput struct {
	From             string `json:"from"                        jsonschema:"the page, file or folder"`
	To               string `json:"to"                          jsonschema:"where it goes, as /sites/blog/old/a.yaml"`
	DryRun           bool   `json:"dry_run,omitempty"           jsonschema:"only say what would happen"`
	UpdateReferences *bool  `json:"update_references,omitempty" jsonschema:"rewrite the links to it (default true)"`
	LeaveRedirect    bool   `json:"leave_redirect,omitempty"    jsonschema:"leave a redirect (a folder: also below)"`
}

func (c *mcpCall) moveResource(_ context.Context, in mcpMoveInput) (any, error) {
	body, err := c.relocation(in.From, in.To, in.DryRun)
	if err != nil {
		return nil, err
	}
	body["update_references"], body["leave_redirect"] = in.UpdateReferences, in.LeaveRedirect
	var answer map[string]any
	err = c.json(http.MethodPost, "/_camus/api/files/move", body, &answer)
	return answer, err
}

type mcpCopyInput struct {
	From     string  `json:"from"                jsonschema:"the page, file or folder, as /sites/blog/posts/a.yaml"`
	To       string  `json:"to"                  jsonschema:"where the copy goes, as /sites/blog/posts/b.yaml"`
	DryRun   bool    `json:"dry_run,omitempty"   jsonschema:"only say what would happen, and what stands in the way"`
	NewTitle *string `json:"new_title,omitempty" jsonschema:"a single page: the title of the copy"`
}

func (c *mcpCall) copyResource(_ context.Context, in mcpCopyInput) (any, error) {
	body, err := c.relocation(in.From, in.To, in.DryRun)
	if err != nil {
		return nil, err
	}
	body["new_title"] = in.NewTitle
	var answer map[string]any
	err = c.json(http.MethodPost, "/_camus/api/files/copy", body, &answer)
	return answer, err
}

// relocation is the body of a move or a copy from from to to, both within the site a call is bound to.
func (c *mcpCall) relocation(from, to string, dryRun bool) (map[string]any, error) {
	source, err := c.resourcePath(from)
	if err != nil {
		return nil, err
	}
	target, err := c.resourcePath(to)
	if err != nil {
		return nil, err
	}
	return map[string]any{"source": source, "target": target, "dry_run": dryRun}, nil
}

// ---- Uploading ----------------------------------------------------------------------------------------------------

type mcpUploadInput struct {
	Site    string         `json:"site"              jsonschema:"the name of the site, or library"`
	Path    string         `json:"path"              jsonschema:"where the file goes in the site, as /media/poster.jpg"`
	URL     string         `json:"url,omitempty"     jsonschema:"the address on the internet to fetch it from"`
	Content string         `json:"content,omitempty" jsonschema:"or the file itself in base64 (up to about 3 MB)"`
	Text    string         `json:"text,omitempty"    jsonschema:"or a text file (an SVG, a CSV, subtitles) as its text"`
	Meta    map[string]any `json:"meta,omitempty"    jsonschema:"its metadata: alt (what an image shows), credit …"`
	Replace bool           `json:"replace,omitempty" jsonschema:"take the place of a file that is there (else refused)"`
}

func (c *mcpCall) uploadFile(ctx context.Context, in mcpUploadInput) (any, error) {
	if err := c.admitSite(in.Site); err != nil {
		return nil, err
	}
	relativePath := strings.Trim(strings.TrimSpace(in.Path), "/")
	if relativePath == "" {
		return nil, errors.New("path is empty: name where the file goes in the site, as /media/poster.jpg")
	}
	if err := c.notThere(in.Site, relativePath, in.Replace); err != nil {
		return nil, err
	}
	var content io.Reader
	given := 0
	for _, source := range []string{in.URL, in.Content, in.Text} {
		if source != "" {
			given++
		}
	}
	switch {
	case given > 1:
		return nil, errors.New("give the file once: url, content or text")
	case in.Text != "":
		// a text file as the agent wrote it, an SVG it drew above all: in base64 a model would have to encode it
		// itself, which it does badly, and one wrong character spoils the file
		content = strings.NewReader(in.Text)
	case in.Content != "":
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(in.Content))
		if err != nil {
			return nil, fmt.Errorf("content is no base64: %w", err)
		}
		content = bytes.NewReader(data)
	case in.URL != "":
		fetched, err := c.fetch(ctx, in.URL)
		if err != nil {
			return nil, err
		}
		defer func() { _ = fetched.Close() }()
		content = fetched
	default:
		return nil, errors.New("give the file: the url to fetch it from, its content in base64, or the text of a " +
			"text file")
	}
	filesURL := "/_camus/api/sites/" + url.PathEscape(in.Site) + "/media/" + relativePath
	status, answer, err := c.send(http.MethodPut, apiURL(filesURL, nil), content, "application/octet-stream")
	if err != nil {
		return nil, err
	}
	if status >= http.StatusBadRequest {
		return nil, &mcpRefusal{status: status, body: answer}
	}
	var out map[string]any
	if err := json.Unmarshal(answer, &out); err != nil {
		return nil, err
	}
	stored, _ := out["path"].(string)
	out["ref"] = "ref:" + stored
	if len(in.Meta) > 0 {
		body := map[string]any{"paths": []string{stored}, "set": in.Meta}
		target := "/_camus/api/sites/" + url.PathEscape(in.Site) + "/meta"
		if err := c.json(http.MethodPost, apiURL(target, nil), body, nil); err != nil {
			out["meta_error"] = "The file is there, its metadata are not: " + err.Error()
		} else {
			described, _ := out["meta"].(map[string]any)
			if described == nil {
				described = map[string]any{}
			}
			for key, value := range in.Meta {
				described[key] = value
			}
			out["meta"] = described
		}
	}
	return out, nil
}

// filesSite is the site whose files an agent names, the library included; nil where there is none of that name.
func (c *mcpCall) filesSite(siteName string) *site.Site {
	if siteName == site.LibraryName {
		return c.api.sites().Library()
	}
	return c.api.sites().Site(siteName)
}

// notThere refuses an upload to the path of a file that is there, unless the agent says it takes its place: an upload
// replaces what it finds, and the file it replaces is in no trash.
func (c *mcpCall) notThere(siteName, relativePath string, replace bool) error {
	contentSite := c.filesSite(siteName)
	if replace || contentSite == nil {
		return nil
	}
	resourcePath := path.Join(contentSite.Root, relativePath)
	if _, err := resource.StatOf(c.ctx, c.api.Guarded, resourcePath); err == nil {
		return errors.New("a file lies at /" + relativePath + " already: name another path, or, if your person " +
			"wants it replaced, say replace")
	}
	return nil
}

// mcpReadFileInput names a text file of a site that read_file reads.
type mcpReadFileInput struct {
	Site string `json:"site" jsonschema:"the name of the site, or library"`
	Path string `json:"path" jsonschema:"the file in the site, as /media/logo.svg"`
}

// maxReadFile is the largest file read_file gives as its text: a drawing, a table or subtitles an agent changes and
// writes back, not a store of data.
const maxReadFile = 512 << 10

// readFile gives a text file of the media of a site as its text, so that an agent can change it and write it back
// with upload_file: an SVG it is asked to change above all. It reads through the API, with the rights of the person.
func (c *mcpCall) readFile(_ context.Context, in mcpReadFileInput) (any, error) {
	if err := c.admitSite(in.Site); err != nil {
		return nil, err
	}
	// cleaned as from the root of the site, so that ".." stays in it: the path is the agent's, and the route it reads
	// through knows nothing of the site a call is bound to (see mcpCall.only)
	relativePath := path.Clean("/" + strings.TrimSpace(in.Path))
	if relativePath == "/" {
		return nil, errors.New("path is empty: name the file in the site, as /media/logo.svg")
	}
	if extension := strings.ToLower(path.Ext(relativePath)); extension == ".yaml" || extension == ".yml" {
		return nil, errors.New(relativePath + " is a page or settings: read a page with read_page")
	}
	if !readableAsText(relativePath) {
		return nil, errors.New(relativePath + " is no text file: read_file reads SVGs, CSV and text files and " +
			"subtitles (VTT)")
	}
	contentSite := c.filesSite(in.Site)
	if contentSite == nil {
		return nil, fmt.Errorf("there is no site %q", in.Site)
	}
	// a site inside the site is another site
	resourcePath := path.Join(contentSite.Root, relativePath)
	if err := c.admitPath(resourcePath); err != nil {
		return nil, err
	}
	status, answer, err := c.send(http.MethodGet, apiURL("/_camus/api/resources"+resourcePath, nil), nil, "")
	if err != nil {
		return nil, err
	}
	if status >= http.StatusBadRequest {
		return nil, &mcpRefusal{status: status, body: answer}
	}
	if len(answer) > maxReadFile {
		return nil, fmt.Errorf("%s has %s, more than the %s read_file reads: too large to change as text",
			relativePath, media.FormatSize(int64(len(answer))), media.FormatSize(maxReadFile))
	}
	if !utf8.Valid(answer) {
		return nil, errors.New(relativePath + " is no text in UTF-8")
	}
	return map[string]any{
		"site": in.Site, "path": relativePath, "ref": "ref:" + relativePath, "size": len(answer),
		"text": string(answer),
	}, nil
}

// readableAsText says whether the file at name is one read_file reads: a text by its type, or an SVG.
func readableAsText(name string) bool {
	contentType := media.ContentType(name)
	return strings.HasPrefix(contentType, "text/") || strings.HasPrefix(contentType, "image/svg+xml") ||
		strings.HasPrefix(contentType, "application/json")
}

// mcpFetchTimeout bounds how long upload_file waits for the answer of the address it fetches a file from.
const mcpFetchTimeout = 5 * time.Minute

// fetch fetches a file for upload_file, with the client of the imports (see API.fetchClient): from the internet alone,
// unless media.import_private_addresses lets it into private networks. The address is the agent's, which may have
// read it in a page: it must not reach the server itself, its network or the metadata of its cloud.
func (c *mcpCall) fetch(ctx context.Context, address string) (io.ReadCloser, error) {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || parsed.Scheme != "https" && parsed.Scheme != "http" || parsed.Host == "" {
		return nil, errors.New("url is no address on the web: https://…")
	}
	ctx, cancel := context.WithTimeout(ctx, mcpFetchTimeout)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), http.NoBody)
	if err != nil {
		cancel()
		return nil, err
	}
	response, err := c.api.fetchClient().Do(request)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("fetch %s: %w", parsed.Redacted(), err)
	}
	if response.StatusCode != http.StatusOK {
		_ = response.Body.Close()
		cancel()
		return nil, fmt.Errorf("fetch %s: %s", parsed.Redacted(), response.Status)
	}
	return cancelOnClose{ReadCloser: response.Body, cancel: cancel}, nil
}

// cancelOnClose is a body that ends its request once it is closed.
type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b cancelOnClose) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

type mcpFileMetaInput struct {
	Site  string         `json:"site"            jsonschema:"the name of the site, or library"`
	Paths []string       `json:"paths"           jsonschema:"the files in the site, as /media/poster.jpg (list_media)"`
	Set   map[string]any `json:"set,omitempty"   jsonschema:"values: alt (what an image shows), caption, credit …"`
	Unset []string       `json:"unset,omitempty" jsonschema:"fields of their metadata to take away"`
}

func (c *mcpCall) setFileMeta(_ context.Context, in mcpFileMetaInput) (any, error) {
	if err := c.admitSite(in.Site); err != nil {
		return nil, err
	}
	if len(in.Paths) == 0 || len(in.Set) == 0 && len(in.Unset) == 0 {
		return nil, errors.New("name the files (paths) and what to set or take away")
	}
	var answer map[string]any
	body := map[string]any{"paths": in.Paths, "set": in.Set, "unset": in.Unset}
	target := "/_camus/api/sites/" + url.PathEscape(in.Site) + "/meta"
	err := c.json(http.MethodPost, apiURL(target, nil), body, &answer)
	return answer, err
}

// ---- The trash ----------------------------------------------------------------------------------------------------

type mcpTrashItem struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"` // page, file, folder or site
	Path       string    `json:"path"`
	Site       string    `json:"site,omitempty"`
	Title      string    `json:"title,omitempty"`
	By         string    `json:"by"`
	Deleted    time.Time `json:"deleted"`
	Expires    time.Time `json:"expires"`
	Files      int       `json:"files"`
	MayRestore bool      `json:"may_restore"`
}

// trash is what was deleted that who asks sees; for a call bound to a site, of that site.
func (c *mcpCall) trash() ([]mcpTrashItem, error) {
	var entries []trashEntry
	if err := c.json(http.MethodGet, "/_camus/api/trash", nil, &entries); err != nil {
		return nil, err
	}
	out := []mcpTrashItem{}
	for _, entry := range entries {
		if c.only != nil && entry.Site != c.only.Name {
			continue
		}
		by := entry.User
		if entry.Name != "" {
			by = entry.Name + " (" + entry.User + ")"
		}
		out = append(out, mcpTrashItem{
			ID: entry.ID, Kind: entry.Kind, Path: entry.Path, Site: entry.Site, Title: entry.Title, By: by,
			Deleted: entry.Deleted, Expires: entry.Expires, Files: entry.FileCount, MayRestore: entry.MayRestore,
		})
	}
	return out, nil
}

func (c *mcpCall) listTrash(context.Context, mcpNoInput) (any, error) {
	items, err := c.trash()
	return map[string]any{"deleted": items}, err
}

type mcpTrashInput struct {
	ID string `json:"id" jsonschema:"the deletion, as list_trash or the answer of delete names it"`
}

func (c *mcpCall) restoreDeleted(_ context.Context, in mcpTrashInput) (any, error) {
	if c.only != nil { // a deletion of another site is not there for the call
		items, err := c.trash()
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(items, func(item mcpTrashItem) bool { return item.ID == in.ID }) {
			return nil, fmt.Errorf("the site %q has no deletion %q in the trash", c.only.Name, in.ID)
		}
	}
	var answer map[string]any
	err := c.json(http.MethodPost, apiURL("/_camus/api/trash/"+url.PathEscape(in.ID)+"/restore", nil), map[string]any{},
		&answer)
	return answer, err
}
