package admin

// Exporting a site, and importing such an export into a site (see "Export and import" in docs/EDITORIAL.md).
//
// The export is a ZIP archive of the working tree of the site, as it is in the folder of the site: its pages, its
// files with their metadata, its settings, patterns and navigation. A file camus-export.yaml at its start, stored
// without compression so that the editorial UI can read it before it sends the archive, names the site, its title and
// its languages. Drafts, tasks, the history and the definition of the site (its hosts, its people) are not in it: they
// belong to the installation, not to the content. What lies in a hidden part of the site that the person who exports
// does not see is left out.
//
// The import takes such an export into a site through the import the imports from WordPress and TYPO3 use (see
// siteimport_api.go): it plans the pages and files of the export, checks every file as an upload, writes nothing that
// is there already and names it, and can be checked first with dry_run. A site that was just made takes the home page
// and the settings of the export instead of its own (for the settings: where they hold nothing but the theme, and only
// for an administrator, who alone may write them). A file takes its metadata from the export as they are, translations
// and focal point with them. Pages in the folder of a language the site does not have are left out and named.
//
//	GET  /_camus/api/sites/{site}/export          the export of a site, as a ZIP archive (role "editor")
//	POST /_camus/api/sites/{site}/import/camus    import an export into a site (role "editor"; dry_run=true checks)

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/siteimport"
)

const (
	exportManifest = "camus-export.yaml" // the first entry of an export: what it holds
	exportFormat   = "camus-site-export/1"
	exportFolder   = "site/"  // the entries of the site lie below it
	maxExportPage  = 16 << 20 // the largest page or YAML file an import reads
)

// exportManifestData is what camus-export.yaml says of an export.
type exportManifestData struct {
	Format    string   `yaml:"format"`
	Site      string   `yaml:"site"`
	Title     string   `yaml:"title,omitempty"`
	Languages []string `yaml:"languages,omitempty"`
	Timezone  string   `yaml:"timezone,omitempty"`
	Exported  string   `yaml:"exported"`
}

func (a *API) registerSiteExport(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/sites/{site}/export", a.need(RoleEditor, a.exportSite))
	mux.HandleFunc("POST /_camus/api/sites/{site}/import/camus", a.need(RoleEditor, a.importCamus))
}

// exportSite writes the export of a site (see the top of this file) as the answer. The files are listed before the
// answer begins, so that a site that cannot be read is an error and not a broken archive.
func (a *API) exportSite(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	ctx := r.Context()
	var files []string
	err := resource.WalkFiles(ctx, a.Guarded, contentSite.Root, func(resourcePath string) error {
		relative, ok := contentSite.Rel(resourcePath)
		if !ok || hiddenName(relative) || a.sites().Unseen(who, resourcePath) {
			return nil
		}
		files = append(files, resourcePath)
		return nil
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	slices.Sort(files)
	now := time.Now().UTC()
	manifest, err := yaml.Marshal(exportManifestData{
		Format: exportFormat, Site: contentSite.Name, Title: contentSite.Title, Languages: contentSite.Languages,
		Timezone: contentSite.Timezone, Exported: now.Format(time.RFC3339),
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(60 * time.Minute))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`attachment; filename="%s-%s.zip"`, contentSite.Name, now.Format("2006-01-02")))
	archive := zip.NewWriter(w)
	err = writeExportEntry(archive, exportManifest, zip.Store, now, func(out io.Writer) error {
		_, err := out.Write(manifest)
		return err
	})
	for _, resourcePath := range files {
		if err != nil {
			break
		}
		relative, _ := contentSite.Rel(resourcePath)
		err = writeExportEntry(archive, exportFolder+strings.TrimPrefix(relative, "/"), zip.Deflate, now,
			func(out io.Writer) error { return a.copyResource(ctx, resourcePath, out) })
	}
	if err == nil {
		err = archive.Close()
	}
	if err != nil { // the answer has begun: the archive stays broken, which the browser shows as a failed download
		a.Log.WarnContext(ctx, "an export stopped", "site", contentSite.Name, "err", err, "user", who.User)
		return
	}
	a.Log.InfoContext(ctx, "exported a site", "site", contentSite.Name, "files", len(files), "user", who.User)
}

// writeExportEntry adds an entry to the archive of an export, its content written by write.
func writeExportEntry(
	archive *zip.Writer, name string, method uint16, modified time.Time, write func(io.Writer) error,
) error {
	out, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: modified})
	if err != nil {
		return err
	}
	return write(out)
}

// copyResource copies the content of a file of the store to out.
func (a *API) copyResource(ctx context.Context, resourcePath string, out io.Writer) error {
	file, err := resource.Open(ctx, a.Guarded, resourcePath)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = io.Copy(out, file)
	return err
}

// hiddenName says whether a path relative to a site has a segment that begins with "." (no content of the site).
func hiddenName(relative string) bool {
	for _, segment := range strings.Split(strings.Trim(relative, "/"), "/") {
		if strings.HasPrefix(segment, ".") {
			return true
		}
	}
	return false
}

// importCamus imports an export of Camus into a site (see the top of this file).
func (a *API) importCamus(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	if err := a.mayWrite(r.Context(), who, path.Join(contentSite.Root, "index.yaml")); err != nil {
		a.fail(w, r, err)
		return
	}
	ctx := context.WithoutCancel(r.Context()) // half an import helps nobody
	source, cleanup, ok := a.uploadedExport(w, r, readCamusExport)
	if !ok {
		return
	}
	defer cleanup()
	a.finishImport(ctx, who, contentSite, source, r.URL.Query().Get("dry_run") == "true", beginImport(w))
}

// readCamusExport reads an export of Camus sent as the body of an import (see the top of this file) and plans it. Its
// YAML files, the pages and the metadata, unpack to no more than an export sent alone may be large (limit), together
// (see unpacked): an archive that says they do is refused at once, one that lies ends the import where they do.
func readCamusExport(body *spooled, limit int64) (*importSource, error) {
	archive, err := zip.NewReader(body.file, body.size)
	if err != nil {
		return nil, errors.New("this is no export of Camus: it cannot be read as a ZIP archive")
	}
	if len(archive.File) > maxImportEntries {
		return nil, fmt.Errorf("the archive holds more than %d files", maxImportEntries)
	}
	var manifest exportManifestData
	entries := map[string]*zip.File{} // the path of a file in the site → its entry
	yamlFiles := newUnpacked(limit)
	var declared uint64 // what the YAML files say they unpack to
	for _, entry := range archive.File {
		name := strings.ReplaceAll(entry.Name, `\`, "/")
		if name == exportManifest {
			data, err := yamlFiles.read(entry, 64<<10)
			if err != nil || yaml.Unmarshal(data, &manifest) != nil {
				return nil, errors.New("the description of the export (camus-export.yaml) cannot be read")
			}
			continue
		}
		relative, inSite := strings.CutPrefix(name, exportFolder)
		if !inSite || entry.FileInfo().IsDir() || ignoredInArchive(relative) || hiddenName(relative) {
			continue
		}
		cleaned, err := resource.Clean("/" + relative)
		if err != nil || cleaned == "/" || cleaned != "/"+relative {
			return nil, fmt.Errorf("the export holds a file with a name that is not allowed: %q", relative)
		}
		entries[strings.TrimPrefix(cleaned, "/")] = entry
		if isYAMLName(relative) {
			declared += entry.UncompressedSize64
			if declared < entry.UncompressedSize64 || !yamlFiles.fits(declared) { // or the sum went round
				return nil, yamlFiles.tooLarge()
			}
		}
	}
	if manifest.Format != exportFormat {
		return nil, errors.New("this is no export of Camus: camus-export.yaml is missing or of another kind")
	}
	plan, metas := planCamusExport(manifest, entries, yamlFiles)
	return &importSource{
		system:  "Camus",
		uploads: entries,
		metas:   metas,
		yaml:    yamlFiles,
		plan:    func(map[string]bool) *siteimport.Plan { return plan },
	}, nil
}

// isYAMLName says whether the name of a file of an export is that of a YAML file: a page, settings, the metadata of
// a file or a folder.
func isYAMLName(name string) bool {
	return strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
}

// planCamusExport plans the import of an export: its files as uploads, with their metadata as they are (metas, by
// the path of the file); its YAML files (pages, settings, patterns, the navigation, the metadata of folders) as pages
// written as they are, each read counted by yamlFiles.
func planCamusExport(
	manifest exportManifestData, entries map[string]*zip.File, yamlFiles *unpacked,
) (*siteimport.Plan, map[string]*zip.File) {
	plan := &siteimport.Plan{Skipped: map[string]int{}}
	metas := map[string]*zip.File{}
	if len(manifest.Languages) > 0 {
		plan.Language, plan.Languages = manifest.Languages[0], manifest.Languages[1:]
	}
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		entry := entries[name]
		isYAML := isYAMLName(name)
		if model.IsMetaFile("/"+name) && path.Base(name) != model.FolderMetaFile {
			described := path.Join(path.Dir(path.Dir(name)), strings.TrimSuffix(path.Base(name), path.Ext(name)))
			if _, there := entries[described]; there {
				continue // goes in with its file
			}
		}
		if !isYAML {
			if meta := entries[strings.TrimPrefix(model.MetaFileOf("/"+name), "/")]; meta != nil {
				metas[name] = meta
			}
			plan.Files = append(plan.Files, &siteimport.File{Path: name, Upload: name})
			continue
		}
		plan.Pages = append(plan.Pages, siteimport.Page{
			Path:    name,
			Kind:    exportedKind(name),
			Content: func() ([]byte, error) { return yamlFiles.read(entry, maxExportPage) },
		})
	}
	return plan, metas
}

// exportedKind is what a YAML file of an export is to the import (siteimport.Page.Kind): the navigation (of the site
// or of a language), something else that begins with "_" (settings, patterns, metadata of a folder), else a page.
func exportedKind(name string) string {
	base := path.Base(name)
	switch {
	case base == "_navigation.yaml" || base == "_navigation.yml":
		return "navigation"
	case strings.HasPrefix(base, "_") || slices.ContainsFunc(strings.Split(name, "/"), func(segment string) bool {
		return strings.HasPrefix(segment, "_")
	}):
		return "data"
	}
	return "page"
}
