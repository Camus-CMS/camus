package admin

// Importing a site from another CMS: what the imports from WordPress (wordpress_api.go) and from TYPO3 (typo3_api.go)
// share. Each reads its source and plans the import (see package siteimport); the plan is carried out here. The files
// come from what was uploaded with the export, else from their old addresses: from the internet alone, unless
// media.import_private_addresses lets the import into private networks. Every file goes through the checks of an
// upload (its type, its size, the quota) and keeps its description and caption. A file that cannot be fetched or does
// not pass is shown on no page, and a link to it leads to its old address. Then the pages are written and the
// navigation. What lies at an address already stays as it is (but an empty home page, which a new site begins with),
// so an import can be repeated after a fix and takes only what is still missing. Pages in the folder of a language the
// site does not have are left out and named; a new site that names no language takes those of the old one first (see
// siteimport_languages.go). dry_run plans without fetching or writing anything and reports what the
// import would do. The import goes on when the editor closes the page; the log says what it did.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/siteimport"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/transport"
	"github.com/camus-cms/camus/internal/visitor"
)

const (
	// maxImportEntries: the entries of an archive with an export. The folder of the uploads of WordPress holds every
	// size it made of an image, so it has many more files than the site has media.
	maxImportEntries = 100000
	importWorkers    = 4 // files fetched at the same time
)

// unpacked counts what the exports in an archive unpack to, with the configurations beside them: together no more
// than an export sent alone may be large (see uploadedExport). A ZIP of a few kilobytes may hold gigabytes, and an
// export is read into memory whole: an archive of 300 KB with three exports of WordPress held 500 MB before, one with
// a hundred of them would have held 50 GB. The pages of an export of Camus count together in the same way: each may be
// 16 MB, and ten thousand of them would fill the store with what a few megabytes sent.
type unpacked struct {
	mu          sync.Mutex // read is called by the workers of an import at once (see keepMeta)
	limit, left int64
	over        bool // an entry was larger than what was left: what was read of it is not all of it
}

func newUnpacked(limit int64) *unpacked { return &unpacked{limit: limit, left: limit} }

// fits says whether entries that say they unpack to size bytes, together, fit into what is left; what an entry says
// may be a lie, which open and read find out.
func (u *unpacked) fits(size uint64) bool {
	return size <= uint64(u.left) //nolint:gosec // G115: left is never negative
}

// open opens an entry of the archive to be read, counted. One that says it is larger than what is left is refused at
// once; one that says less and is larger ends where nothing is left, with the error of tooLarge.
func (u *unpacked) open(entry *zip.File) (io.ReadCloser, error) {
	//nolint:gosec // G115: left is never negative
	if entry.UncompressedSize64 > uint64(u.left) {
		u.over = true
		return nil, u.tooLarge()
	}
	file, err := entry.Open()
	if err != nil {
		return nil, err
	}
	return &countedEntry{ReadCloser: file, of: u}, nil
}

// read reads a small entry of the archive whole, counted; one larger than largest is refused. Unlike open, it may be
// called by several goroutines at once.
func (u *unpacked) read(entry *zip.File, largest int64) ([]byte, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	file, err := u.open(entry)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, largest+1))
	if err == nil && int64(len(data)) > largest {
		err = errors.New("too large")
	}
	return data, err
}

func (u *unpacked) tooLarge() error {
	return fmt.Errorf("the exports in the archive unpack to more than %s", media.FormatSize(u.limit))
}

// countedEntry is an entry of an archive whose bytes count against what may be unpacked (see unpacked).
type countedEntry struct {
	io.ReadCloser
	of *unpacked
}

func (c *countedEntry) Read(buffer []byte) (int, error) {
	if c.of.left <= 0 { // nothing is left: the entry may still end here
		var probe [1]byte
		if n, err := c.ReadCloser.Read(probe[:]); n == 0 && errors.Is(err, io.EOF) {
			return 0, io.EOF
		}
		c.of.over = true
		return 0, c.of.tooLarge()
	}
	if int64(len(buffer)) > c.of.left {
		buffer = buffer[:c.of.left]
	}
	n, err := c.ReadCloser.Read(buffer)
	c.of.left -= int64(n)
	return n, err
}

// importReport is what an import did, or with dry_run would do.
type importReport struct {
	Site     string `json:"site"`
	DryRun   bool   `json:"dry_run,omitempty"`
	Language string `json:"language,omitempty"` // the language of the old site ("de")
	// Languages are the further languages the import took translations in; LanguagesMissing those it did not take
	// them in, as the site does not have them (see the definition of a site, languages).
	Languages        []string `json:"languages,omitempty"`
	LanguagesMissing []string `json:"languages_missing,omitempty"`
	// LanguagesTaken are the languages the site got from the old one, as it named none; SiteLanguage is the language
	// the site counts as where the pages come in another one (see takeLanguages).
	LanguagesTaken []string          `json:"languages_taken,omitempty"`
	SiteLanguage   string            `json:"site_language,omitempty"`
	Pages          int               `json:"pages"`      // articles, pages and the overviews written
	Redirects      int               `json:"redirects"`  // pages at old addresses that lead to the new ones
	Files          int               `json:"files"`      // files stored (dry_run: to fetch)
	Comments       int               `json:"comments"`   // comments of the visitors kept (dry_run: to keep)
	Navigation     bool              `json:"navigation"` // the menu of the old site became the navigation
	Home           bool              `json:"home"`       // the home page got the list of the newest posts
	There          []string          `json:"there"`      // pages and files that were there already and stayed
	Missing        []importMissing   `json:"missing"`    // files that could not be fetched or stored
	Refused        []importMissing   `json:"refused"`    // pages that may not be written here
	Skipped        map[string]int    `json:"skipped"`    // what was not taken at all, counted by why
	Notes          []siteimport.Note `json:"notes"`      // what was not taken as it was

	// CommentsWaiting: of Comments, those that wait for the people who moderate, as whoever imported them does not
	// moderate the comments of the site (see importComments)
	CommentsWaiting int `json:"comments_waiting,omitempty"`
}

// importMissing is a file or a page the import did not write, and why.
type importMissing struct {
	Path   string `json:"path"`
	URL    string `json:"url,omitempty"` // the old address of a file
	Reason string `json:"reason"`
}

// importSource is what an import read: how to plan it, and the files that came with it.
type importSource struct {
	system string // the CMS it comes from, for the log ("WordPress")
	// plan plans the import; the second time without the files that could not be fetched (missing, by their paths)
	plan    func(missing map[string]bool) *siteimport.Plan
	uploads map[string]*zip.File // the name of a file in the upload (siteimport.File.Upload) → its entry in the archive
	held    map[string]string    // the name of a file in the upload → a temporary file with its content
	// metas: the path of a file → its metadata as an export of Camus holds them, written as they are (see keepMeta)
	metas map[string]*zip.File
	// yaml counts what the YAML files of an export of Camus unpack to, the pages and the metadata, together (see
	// readCamusExport)
	yaml    *unpacked
	heldDir string // the temporary folder of held, removed after the import
	// listAtHome gives an empty home page the list of the newest articles (WordPress: a blog without a home page)
	listAtHome bool
}

// importStream writes the lines of the answer of an import, each at once, and gives the import time while it works.
type importStream struct {
	w       http.ResponseWriter
	control *http.ResponseController
	broken  bool // the editor went away: the import goes on without telling
}

func (s *importStream) line(value any) {
	if s.broken {
		return
	}
	data, err := json.Marshal(value)
	if err == nil {
		_ = s.control.SetWriteDeadline(time.Now().Add(10 * time.Minute))
		_, err = s.w.Write(append(data, '\n'))
	}
	if err == nil {
		err = s.control.Flush()
	}
	s.broken = err != nil
}

// beginImport begins the answer of an import: a stream of lines of JSON.
func beginImport(w http.ResponseWriter) *importStream {
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // a proxy passes every line on at once
	w.WriteHeader(http.StatusOK)
	return &importStream{w: w, control: http.NewResponseController(w)}
}

// finishImport carries out an import that was read and ends its stream with the report, or with why it stopped.
func (a *API) finishImport(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	source *importSource,
	dryRun bool,
	stream *importStream,
) {
	report, err := a.runImport(ctx, who, contentSite, source, dryRun, stream)
	if err != nil {
		a.importStopped(ctx, contentSite, who, stream, err)
		return
	}
	a.Log.InfoContext(ctx, "imported a site", "from", source.system, "site", contentSite.Name,
		"dry_run", report.DryRun, "pages", report.Pages, "redirects", report.Redirects, "files", report.Files,
		"there", len(report.There), "missing", len(report.Missing), "refused", len(report.Refused),
		"notes", len(report.Notes), "languages_taken", report.LanguagesTaken, "languages_missing",
		report.LanguagesMissing, "user", who.User)
	stream.line(map[string]any{"report": report})
	stream.line(map[string]bool{"done": true})
}

// removeHeld removes the temporary files of an import (importSource.held); a nil source holds none.
func (s *importSource) removeHeld() {
	if s != nil && s.heldDir != "" {
		_ = os.RemoveAll(s.heldDir)
	}
}

// importStopped says on the stream and in the log why an import had to stop.
func (a *API) importStopped(
	ctx context.Context,
	contentSite *site.Site,
	who *authz.Principal,
	stream *importStream,
	err error,
) {
	a.Log.WarnContext(ctx, "an import stopped", "site", contentSite.Name, "err", err, "user", who.User)
	stream.line(map[string]string{"error": err.Error()})
}

// fetchClient fetches the files of an import and asks a site of WordPress (see API.Fetch).
func (a *API) fetchClient() *http.Client {
	if a.Fetch != nil {
		return a.Fetch
	}
	return &http.Client{Transport: transport.PublicHTTP(), Timeout: 10 * time.Minute}
}

// importFolder checks the folder of the site that the posts or the files go to ("posts", "blog/posts").
func importFolder(value, fallback string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	cleaned, err := resource.Clean("/" + strings.Trim(strings.TrimSpace(value), "/"))
	if err != nil || cleaned == "/" || hiddenOrInternal(cleaned) {
		return "", fmt.Errorf("%q is no folder for the import: one inside the site, nothing hidden", value)
	}
	return strings.TrimPrefix(cleaned, "/"), nil
}

// runImport does the import (see the top of this file) and says how far it got on the stream.
func (a *API) runImport(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	source *importSource,
	dryRun bool,
	stream *importStream,
) (*importReport, error) {
	plan := source.plan(nil)
	report := &importReport{
		Site: contentSite.Name, DryRun: dryRun, Language: plan.Language, There: []string{},
		Missing: []importMissing{}, Refused: []importMissing{}, Skipped: plan.Skipped,
	}
	stream.line(map[string]any{"step": "planned", "pages": len(plan.Pages), "files": len(plan.Files)})
	contentSite, err := a.takeLanguages(ctx, who, contentSite, plan, report)
	if err != nil {
		return nil, err
	}
	files, missing := a.allowedFiles(plan.Files, report)
	if dryRun {
		for _, file := range files {
			if exists, _ := a.Guarded.Exists(ctx, path.Join(contentSite.Root, file.Path)); exists {
				report.There = append(report.There, file.Path)
			} else {
				report.Files++
			}
		}
	} else {
		fetched, err := a.importFiles(ctx, who, contentSite, source, files, report, stream)
		if err != nil {
			return nil, err
		}
		maps.Copy(missing, fetched)
	}
	if len(missing) > 0 { // the pages are planned anew, without the files that are not there
		plan = source.plan(missing)
	}
	report.Notes = plan.Notes
	if report.Notes == nil {
		report.Notes = []siteimport.Note{}
	}
	if err := a.importPages(ctx, who, contentSite, plan, source, report, stream); err != nil {
		return nil, err
	}
	return report, nil
}

// inSite says whether a path lies in the site, and not in another one inside its folder. The sites are compared by
// their names: the import goes on where the definition of a site changes meanwhile.
func (a *API) inSite(fullPath string, contentSite *site.Site) bool {
	owner := a.sites().ForResource(fullPath)
	return owner != nil && owner.Name == contentSite.Name
}

// allowedFiles are the files of a plan of a type the installation takes (media.extensions). The others are named in
// the report before anything is fetched, in a check as well, and returned as missing: no page shows them.
func (a *API) allowedFiles(files []*siteimport.File, report *importReport) ([]*siteimport.File, map[string]bool) {
	var allowed []*siteimport.File
	refused := map[string]bool{}
	for _, file := range files {
		if a.Media.Allowed(file.Path) {
			allowed = append(allowed, file)
			continue
		}
		refused[file.Path] = true
		report.Missing = append(report.Missing, importMissing{
			Path:   file.Path,
			URL:    file.URL,
			Reason: "its type " + strings.ToLower(path.Ext(file.Path)) + " is not allowed here (media.extensions)",
		})
	}
	return allowed, refused
}

// importFiles fetches and stores the files of an import, a few at the same time. It returns the paths of those that
// are not there now.
func (a *API) importFiles(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	source *importSource,
	files []*siteimport.File,
	report *importReport,
	stream *importStream,
) (map[string]bool, error) {
	if len(files) == 0 {
		return nil, nil
	}
	reg, fields, err := a.metaFields(ctx, contentSite, false)
	if err != nil {
		return nil, err
	}
	importer := &fileImporter{
		api: a, who: who, site: contentSite, source: source, fetch: a.fetchClient(), reg: reg, fields: fields,
	}
	type outcome struct {
		file   *siteimport.File
		result fileResult
		reason string
		err    error
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan *siteimport.File)
	outcomes := make(chan outcome)
	var workers sync.WaitGroup
	for range importWorkers {
		workers.Go(func() {
			for file := range jobs {
				result, reason, err := importer.take(ctx, file)
				outcomes <- outcome{file: file, result: result, reason: reason, err: err}
			}
		})
	}
	go func() {
		defer close(jobs)
		for _, file := range files {
			select {
			case jobs <- file:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		workers.Wait()
		close(outcomes)
	}()
	missing := map[string]bool{}
	var failed error
	done := 0
	for each := range outcomes {
		done++
		switch {
		case failed != nil:
		case each.err != nil:
			failed = fmt.Errorf("%s: %w", each.file.Path, each.err)
			cancel()
		case each.result == fileStored:
			report.Files++
		case each.result == fileThere:
			report.There = append(report.There, each.file.Path)
		default:
			missing[each.file.Path] = true
			report.Missing = append(report.Missing, importMissing{
				Path: each.file.Path, URL: each.file.URL, Reason: each.reason,
			})
		}
		stream.line(map[string]any{"step": "files", "done": done, "total": len(files)})
	}
	if failed != nil {
		return nil, failed
	}
	sort.Slice(report.Missing, func(i, j int) bool { return report.Missing[i].Path < report.Missing[j].Path })
	sort.Strings(report.There)
	return missing, nil
}

// fileResult is what became of a file of an import.
type fileResult int

const (
	fileMissing fileResult = iota // it could not be fetched or stored
	fileStored
	fileThere // a file lies at its path already, and stays
)

// fileImporter stores the files of one import.
type fileImporter struct {
	api    *API
	who    *authz.Principal
	site   *site.Site
	source *importSource
	fetch  *http.Client
	reg    *schema.Registry
	fields []schema.FieldDef
}

// take stores one file: from the archive, else from its old address. reason says why it is missing; err is a
// problem of the store, which stops the import.
func (f *fileImporter) take(ctx context.Context, file *siteimport.File) (fileResult, string, error) {
	api := f.api
	relativePath, err := api.uploadTarget(file.Path)
	if err != nil {
		return fileMissing, err.Error(), nil
	}
	full := path.Join(f.site.Root, relativePath)
	if !api.inSite(full, f.site) {
		return fileMissing, "it would lie in another site", nil
	}
	if err := api.mayWrite(ctx, f.who, full); err != nil {
		return fileMissing, err.Error(), nil
	}
	if exists, err := api.Guarded.Exists(ctx, full); err != nil {
		return fileMissing, "", err
	} else if exists {
		return fileThere, "", nil
	}
	upload, reason := f.open(ctx, file)
	if upload == nil {
		return fileMissing, reason, nil
	}
	defer upload.remove()
	// planned as its JPEG (Options.JPEGForHEIC); TYPO3 names the file in its export by the hash of its content
	if (media.IsHEIC(file.Upload) || media.IsHEIC(uploadName(file))) && !media.IsHEIC(relativePath) {
		err = api.convertHEIC(upload)
	}
	if err == nil {
		_, err = api.storeUpload(ctx, f.who, f.site, relativePath, upload, twinsIgnored)
	}
	if err != nil {
		var problem *uploadProblem
		if errors.As(err, &problem) {
			return fileMissing, problem.Message, nil
		}
		return fileMissing, "", err
	}
	if meta := f.source.metas[file.Path]; meta != nil {
		return fileStored, "", f.keepMeta(ctx, full, meta)
	}
	if err := api.importMeta(ctx, f.site, relativePath, file.Meta(), f.reg, f.fields); err != nil {
		api.Log.WarnContext(ctx, "the descriptions of an imported file are lost", "site", f.site.Name,
			"path", relativePath, "err", err)
	}
	return fileStored, "", nil
}

// keepMeta writes the metadata of a stored file of an import as the export holds them (importSource.metas), in place
// of what the file said about itself.
func (f *fileImporter) keepMeta(ctx context.Context, fullPath string, meta *zip.File) error {
	data, err := f.source.yaml.read(meta, maxExportPage)
	if err != nil {
		return err
	}
	f.api.modelMu.Lock()
	defer f.api.modelMu.Unlock()
	return f.api.Guarded.Put(ctx, model.MetaFileOf(fullPath), data)
}

// uploadName is the name a file of an import had on the old site, as its address says.
func uploadName(file *siteimport.File) string {
	if parsed, err := url.Parse(file.URL); err == nil {
		return path.Base(parsed.Path)
	}
	return ""
}

// open spools the content of a file of an import, from the archive or from its old address; nil and why not when it
// cannot.
func (f *fileImporter) open(ctx context.Context, file *siteimport.File) (*spooled, string) {
	largest := f.api.maxUpload()
	tooLarge := "larger than " + media.FormatSize(largest)
	var content io.ReadCloser
	if held := f.source.held[file.Upload]; held != "" && file.Upload != "" {
		opened, err := os.Open(held)
		if err != nil {
			return nil, "it cannot be read from the export: " + err.Error()
		}
		content = opened
	} else if entry := f.source.uploads[file.Upload]; entry != nil && file.Upload != "" {
		//nolint:gosec // G115: a size of the configuration, never negative
		if entry.UncompressedSize64 > uint64(largest) {
			return nil, tooLarge
		}
		opened, err := entry.Open()
		if err != nil {
			return nil, "it cannot be read from the archive: " + err.Error()
		}
		content = opened
	} else {
		fetched, reason := f.download(ctx, file.URL, largest)
		if fetched == nil {
			return nil, reason
		}
		content = fetched
	}
	defer content.Close()
	// what the archive or the old site says about the size is not believed: no more than an upload is read
	upload, err := f.api.spool(io.LimitReader(content, largest+1))
	if err != nil {
		return nil, "it cannot be read: " + err.Error()
	}
	if upload.size > largest {
		upload.remove()
		return nil, tooLarge
	}
	return upload, ""
}

// download asks the old site for a file; nil and why not when it does not give it.
func (f *fileImporter) download(ctx context.Context, address string, largest int64) (io.ReadCloser, string) {
	parsed, err := url.Parse(address)
	if address == "" || err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, "it is not in the archive, and it has no address to fetch it from"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err.Error()
	}
	request.Header.Set("User-Agent", "Camus (import of a site)")
	response, err := f.fetch.Do(request)
	if err != nil {
		return nil, "it cannot be fetched: " + err.Error()
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Sprintf("its old address answers %d %s", response.StatusCode,
			http.StatusText(response.StatusCode))
	}
	if response.ContentLength > largest {
		response.Body.Close()
		return nil, "larger than " + media.FormatSize(largest)
	}
	return response.Body, ""
}

// importMeta gives an imported file what the old site knew about it (its description, caption, title), over what the
// file said about itself. A value that does not pass the check of the metadata (one too long) is left out.
func (a *API) importMeta(
	ctx context.Context,
	contentSite *site.Site,
	relativePath string,
	found map[string]any,
	reg *schema.Registry,
	fields []schema.FieldDef,
) error {
	if len(found) == 0 {
		return nil
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	subject, err := a.metaSubjectOf(ctx, contentSite, relativePath)
	if err != nil {
		return err
	}
	values, _, err := a.readMeta(ctx, subject)
	if err != nil {
		return err
	}
	problems := len(reg.CheckMeta(values, false, contentSite.Location()))
	names := make([]string, 0, len(found))
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		trial := map[string]any{}
		for key, value := range values {
			trial[key] = value
		}
		trial[name] = found[name]
		if n := len(reg.CheckMeta(trial, false, contentSite.Location())); n <= problems {
			values, problems = trial, n
		}
	}
	return a.writeMeta(ctx, subject, tidyMeta(values), fields)
}

// importPages writes the pages of an import, the navigation and (WordPress) the list of posts on the home page. The
// pages in the folder of a language the site does not have are left out; the report names the language.
func (a *API) importPages(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	plan *siteimport.Plan,
	source *importSource,
	report *importReport,
	stream *importStream,
) error {
	missingLanguages := map[string]bool{}
	for _, lang := range plan.Languages {
		if contentSite.Language() != lang && slices.Contains(contentSite.Languages, lang) {
			report.Languages = append(report.Languages, lang)
		} else {
			missingLanguages[lang] = true
			report.LanguagesMissing = append(report.LanguagesMissing, lang)
		}
	}
	// the home pages, which replace an empty one, and the settings, which replace those that only choose the theme
	homes := map[string]bool{"index.yaml": true, theme.SiteFile: true}
	for _, lang := range report.Languages {
		homes[lang+"/index.yaml"] = true
	}
	posts := 0
	for i, page := range plan.Pages {
		if lang, _, found := strings.Cut(page.Path, "/"); found && missingLanguages[lang] {
			continue
		}
		written, err := a.importPage(ctx, who, contentSite, page.Path, homes[page.Path], report, page.YAML)
		if err != nil {
			return err
		}
		if written {
			if err := a.importComments(ctx, who, contentSite, page, report); err != nil {
				return err
			}
		}
		switch {
		case !written:
		case page.Kind == "redirect":
			report.Redirects++
		case page.Kind == "navigation": // the navigation of a language
			report.Navigation = true
		case page.Kind == "data": // settings, patterns, the metadata of a folder: no page
		default:
			report.Pages++
			if page.Kind == "article" {
				posts++
			}
		}
		if (i+1)%20 == 0 || i == len(plan.Pages)-1 {
			stream.line(map[string]any{"step": "pages", "done": i + 1, "total": len(plan.Pages)})
		}
	}
	if plan.Navigation != nil {
		written, err := a.importPage(ctx, who, contentSite, "_navigation.yaml", false, report, plan.NavigationYAML)
		if err != nil {
			return err
		}
		report.Navigation = report.Navigation || written
	}
	if posts > 0 && source.listAtHome {
		home, err := a.listPostsAtHome(ctx, who, contentSite, plan, report.DryRun)
		if err != nil {
			return err
		}
		report.Home = home
	}
	return nil
}

// Why the comments of the pages of an import were not taken (importReport.Skipped).
const skippedNoComments = "comments where the site takes none"

// importComments keeps the comments of the visitors of a page of an import that was written with the page (see
// visitor.ImportComments), where the site takes comments on pages of its type; with dry_run it counts them. A
// comment is told apart by the old address of its page and its ID there, so that an import that comes again takes
// each once. They show only where who moderates the comments of the site; else they wait for those who do, as the
// export is what who sent and says what they like (report.CommentsWaiting).
func (a *API) importComments(
	ctx context.Context, who *authz.Principal, contentSite *site.Site, page siteimport.Page, report *importReport,
) error {
	if len(page.Comments) == 0 {
		return nil
	}
	public, ok := contentSite.PublicPath(path.Join(contentSite.Root, page.Path))
	if !ok || a.Visitors == nil || contentSite.Comments == nil ||
		!slices.Contains(contentSite.Comments.Types, page.Type()) {
		if report.Skipped == nil {
			report.Skipped = map[string]int{}
		}
		report.Skipped[skippedNoComments] += len(page.Comments)
		return nil
	}
	moderated := contentSite.Moderates(who)
	if report.DryRun {
		report.Comments += len(page.Comments)
		if !moderated {
			report.CommentsWaiting += len(page.Comments)
		}
		return nil
	}
	imported := make([]visitor.ImportedComment, len(page.Comments))
	for i, comment := range page.Comments {
		imported[i] = visitor.ImportedComment{
			Key: page.From + "#" + comment.ID, At: comment.At, Name: comment.Name, Email: comment.Email,
			Text: comment.Text,
		}
		if comment.Parent != "" {
			imported[i].Parent = page.From + "#" + comment.Parent
		}
	}
	taken, err := a.Visitors.ImportComments(ctx, contentSite, public, contentSite.LanguageOf(public), imported,
		moderated)
	report.Comments += taken
	if !moderated {
		report.CommentsWaiting += taken
	}
	return err
}

// importPage writes a page of an import to relativePath of the site, unless a page lies at its address already (then
// it is named in report.There) or it may not be written there (report.Refused). A home page (home) replaces an empty
// one, which a new site begins with. It says whether it was written, or with dry_run would be.
func (a *API) importPage(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	relativePath string,
	home bool,
	report *importReport,
	content func() ([]byte, error),
) (bool, error) {
	full := path.Join(contentSite.Root, relativePath)
	candidates := []string{full, strings.TrimSuffix(full, ".yaml") + ".yml"} // the navigation
	if public, ok := contentSite.PublicPath(full); ok && !strings.HasPrefix(path.Base(relativePath), "_") {
		candidates = contentSite.Candidates(public)
	}
	var data []byte
	for _, candidate := range candidates {
		if exists, err := a.Guarded.Exists(ctx, candidate); err != nil {
			return false, err
		} else if !exists {
			continue
		}
		replace, err := a.replacesHome(ctx, candidate, home, content)
		if err != nil {
			return false, err
		} else if replace == nil {
			report.There = append(report.There, relativePath)
			return false, nil
		}
		full, data = candidate, replace // the empty home page is replaced where it lies
		break
	}
	if !a.inSite(full, contentSite) {
		report.Refused = append(report.Refused, importMissing{Path: relativePath,
			Reason: "it would lie in another site"})
		return false, nil
	}
	if err := a.mayWrite(ctx, who, full); err != nil {
		report.Refused = append(report.Refused, importMissing{Path: relativePath, Reason: err.Error()})
		return false, nil
	}
	if data == nil {
		var err error
		if data, err = content(); err != nil {
			return false, err
		}
	}
	if report.DryRun {
		return true, nil
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	return true, a.Guarded.Put(ctx, full, data)
}

// replacesHome is what a home page of an import (home) writes over the page at fullPath: its content, where that is a
// page without fields (the home page a new site begins with, see API.scaffold) and not the same already; else nil. A
// file that cannot be read as a page is no empty one. The settings of the site (theme.SiteFile) are replaced where they
// hold nothing but the theme, as a new site begins with them.
func (a *API) replacesHome(
	ctx context.Context,
	fullPath string,
	home bool,
	content func() ([]byte, error),
) ([]byte, error) {
	if !home {
		return nil, nil
	}
	loaded, err := a.Guarded.Get(ctx, fullPath)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	page, err := model.Parse(fullPath, loaded.Data)
	switch {
	case err != nil:
		return nil, nil //nolint:nilerr // a page that cannot be read is no empty one
	case path.Base(fullPath) == theme.SiteFile:
		if _, chosen := page.Fields["theme"]; len(page.Meta) > 0 || len(page.Fields) > 1 ||
			(len(page.Fields) == 1 && !chosen) {
			return nil, nil // settings that hold more than the theme stay
		}
	case !emptyPage(page):
		return nil, nil
	}
	data, err := content()
	if err != nil || bytes.Equal(data, loaded.Data) {
		return nil, err
	}
	return data, nil
}
