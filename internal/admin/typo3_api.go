package admin

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/siteimport"
	"github.com/camus-cms/camus/internal/typo3"
)

// Importing a site from TYPO3 (see "Coming from TYPO3" in docs/EDITORIAL.md; package typo3 converts).
//	POST /_camus/api/sites/{site}/import/typo3?news=news&media=media&address=https://…&languages=1:de,2:da
//	                                          &hidden=true&dry_run=true
//	    the export of the module Import/Export of TYPO3 (in the format XML) as the body: its file, with the files in
//	    it, or a ZIP archive with that file, the folder beside it that holds its files (<name>.xml.files) and the
//	    configuration of the site (config.yaml of config/sites/<site>), which names its address and its languages.
//	    address is the address of the old site, where neither names it; languages are the codes of the languages by
//	    their numbers in TYPO3, where neither names them (TYPO3 11 and before). The answer is the stream of the import
//	    from WordPress (see wordpress_api.go).
//
// The import itself is that of every system (see siteimport_api.go).

// importTYPO3: POST /sites/{site}/import/typo3 (see the top of this file).
func (a *API) importTYPO3(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	query := r.URL.Query()
	opts := typo3.Options{
		Hidden: query.Get("hidden") == "true", Location: contentSite.Location(), Now: time.Now(),
		JPEGForHEIC: a.ConvertHEIC,
	}
	var err error
	if opts.News, err = importFolder(query.Get("news"), ""); err == nil {
		opts.Media, err = importFolder(query.Get("media"), "media")
	}
	if err == nil {
		opts.Address, err = oldSiteAddress(query.Get("address"))
	}
	if err == nil {
		opts.Languages, err = typo3Languages(query.Get("languages"))
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// the home page is the first page an import of a whole site writes
	if err := a.mayWrite(r.Context(), who, path.Join(contentSite.Root, "index.yaml")); err != nil {
		a.fail(w, r, err)
		return
	}
	source, cleanup, ok := a.uploadedExport(w, r, func(body *spooled, limit int64) (*importSource, error) {
		return a.readTYPO3Export(body, limit, opts)
	})
	if !ok {
		return
	}
	defer cleanup()
	stream := beginImport(w)
	a.finishImport(context.WithoutCancel(r.Context()), who, contentSite, source, query.Get("dry_run") == "true", stream)
}

// oldSiteAddress checks the address of the old site an import was given: "" or one of http or https.
func oldSiteAddress(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%q is no address of a site", value)
	}
	return value, nil
}

// typo3Languages reads the languages of an import from TYPO3: their numbers and codes ("1:de,2:da").
func typo3Languages(value string) (map[int]string, error) {
	out := map[int]string{}
	for _, pair := range strings.Split(value, ",") {
		if pair = strings.TrimSpace(pair); pair == "" {
			continue
		}
		number, code, found := strings.Cut(pair, ":")
		id, err := strconv.Atoi(strings.TrimSpace(number))
		code = strings.TrimSpace(code)
		if !found || err != nil || id < 0 || !languageCodeShape.MatchString(code) {
			return nil, fmt.Errorf("%q is no language: its number in TYPO3 and its code, as in 1:de", pair)
		}
		out[id] = code
	}
	return out, nil
}

// languageCodeShape is a code of a language as TYPO3 and Camus name them ("de", "pt-BR", "de_CH").
var languageCodeShape = regexp.MustCompile(`^[A-Za-z]{2,3}(?:[-_][A-Za-z0-9]{2,8})*$`)

// typo3FilesEntry is a file of an archive in the folder beside an export of TYPO3 that holds its files, named by the
// SHA-1 of their content ("site.xml.files/0a1b…").
var typo3FilesEntry = regexp.MustCompile(`(?i)\.files/([0-9a-f]{40})$`)

// sha1Name is the SHA-1 of the content of a file in an export of TYPO3, by which the import keeps it.
var sha1Name = regexp.MustCompile(`^[0-9a-f]{40}$`)

// maxSiteConfig is the largest configuration of a site of TYPO3 an import reads.
const maxSiteConfig = 1 << 20

// readTYPO3Export reads what an import from TYPO3 was sent: the file of an export, or a ZIP archive with it, the folder
// of its files and the configuration of the site. The files in the export are kept in a temporary folder.
func (a *API) readTYPO3Export(body *spooled, limit int64, opts typo3.Options) (*importSource, error) {
	heldDir, err := os.MkdirTemp(a.UploadDir, "camus-import-")
	if err != nil {
		return nil, err
	}
	source := &importSource{
		system: "TYPO3", uploads: map[string]*zip.File{}, held: map[string]string{}, heldDir: heldDir,
	}
	keep := func(sha1 string, content []byte) error {
		if !sha1Name.MatchString(sha1) { // a name that is no hash is no name of a file
			return nil
		}
		held := filepath.Join(heldDir, sha1)
		if err := os.WriteFile(held, content, 0o600); err != nil {
			return err
		}
		source.held[sha1] = held
		return nil
	}
	content, err := body.rewind()
	if err != nil {
		return source, err
	}
	start := make([]byte, len(zipMagic))
	var export *typo3.Export
	if _, err := io.ReadFull(content, start); err != nil || !bytes.Equal(start, zipMagic) {
		if content, err = body.rewind(); err != nil {
			return source, err
		}
		if export, err = typo3.ReadExport(content, keep); err != nil {
			return source, notATYPO3Export(err)
		}
	} else if export, err = readTYPO3Archive(body, limit, source, keep); err != nil {
		return source, err
	}
	source.plan = func(missing map[string]bool) *siteimport.Plan {
		opts.Missing = missing
		return typo3.Convert(export, opts)
	}
	return source, nil
}

// readTYPO3Archive reads a ZIP archive with an export of TYPO3: the export, the files in the folder beside it (into
// source.uploads) and the configurations of the sites.
func readTYPO3Archive(
	body *spooled,
	limit int64,
	source *importSource,
	keep func(sha1 string, content []byte) error,
) (*typo3.Export, error) {
	archive, err := zip.NewReader(body.file, body.size)
	if err != nil {
		return nil, errors.New("the ZIP archive cannot be read: " + err.Error())
	}
	if len(archive.File) > maxImportEntries {
		return nil, fmt.Errorf("the archive holds more than %d files", maxImportEntries)
	}
	var exports, configs []*zip.File
	for _, entry := range archive.File {
		name := strings.TrimPrefix(strings.ReplaceAll(entry.Name, `\`, "/"), "./")
		switch {
		case entry.FileInfo().IsDir() || ignoredInArchive(name):
		case typo3FilesEntry.MatchString(name):
			source.uploads[strings.ToLower(typo3FilesEntry.FindStringSubmatch(name)[1])] = entry
		case strings.EqualFold(path.Base(name), "config.yaml"):
			configs = append(configs, entry)
		case strings.EqualFold(path.Ext(name), ".xml"):
			exports = append(exports, entry)
		}
	}
	var export *typo3.Export
	unpacked := newUnpacked(limit)
	for _, entry := range exports {
		file, err := unpacked.open(entry)
		if err != nil {
			return nil, err
		}
		read, err := typo3.ReadExport(file, keep)
		file.Close()
		switch {
		case unpacked.over:
			return nil, unpacked.tooLarge()
		case errors.Is(err, typo3.ErrNotExport):
			continue
		case err != nil:
			return nil, fmt.Errorf("%s: %w", entry.Name, notATYPO3Export(err))
		case export != nil:
			return nil, errors.New("the archive holds more than one export of TYPO3: import them one by one")
		}
		export = read
	}
	if export == nil {
		return nil, errors.New("the archive holds no export of TYPO3 (a file of the module Import/Export, as XML)")
	}
	for sha1 := range source.uploads {
		export.Held[sha1] = true
	}
	for _, sha1 := range export.OnlineMedia() { // the ID of a video on YouTube or Vimeo
		if entry := source.uploads[sha1]; entry != nil {
			if id, err := unpacked.read(entry, 1<<10); err == nil {
				export.Online[sha1] = strings.TrimSpace(string(id))
			}
		}
	}
	if err := addSiteConfigs(export, configs, unpacked); err != nil {
		return nil, err
	}
	return export, nil
}

// addSiteConfigs reads the configurations of sites of TYPO3 in an archive into an export that does not hold them
// itself, each named by its folder (config/sites/<identifier>/config.yaml), counted with the export (see unpacked).
func addSiteConfigs(export *typo3.Export, configs []*zip.File, unpacked *unpacked) error {
	for _, entry := range configs {
		identifier := path.Base(path.Dir(strings.ReplaceAll(entry.Name, `\`, "/")))
		known := false
		for _, config := range export.Sites {
			known = known || config.Identifier == identifier
		}
		if known {
			continue
		}
		data, err := unpacked.read(entry, maxSiteConfig)
		if err != nil {
			return fmt.Errorf("%s: %w", entry.Name, err)
		}
		config, err := typo3.ReadSiteConfig(identifier, data)
		if errors.Is(err, typo3.ErrNotSiteConfig) {
			continue // the config.yaml of something else
		} else if err != nil {
			return fmt.Errorf("%s: %w", entry.Name, err)
		}
		export.Sites = append(export.Sites, config)
	}
	return nil
}

func notATYPO3Export(err error) error {
	if errors.Is(err, typo3.ErrNotExport) {
		return errors.New("this is no export of TYPO3 (a file of the module Import/Export, as XML) " +
			"nor a ZIP archive with one")
	}
	return errors.New("the export cannot be read: " + err.Error())
}
