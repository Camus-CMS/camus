package server_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// The export of a site and its import into another one through the editorial API: the export holds the working tree
// of the site with the description of the export first, stored as it is; the import writes what is not there yet,
// replaces the empty home page and the settings of a new site, keeps the metadata of a file as they are, and names
// what was there already. A hidden folder stays out of the export, and a ZIP archive that is no export is refused.

// exportEntries reads an export: the names of its entries in their order, and their contents.
func exportEntries(t *testing.T, archive []byte) ([]string, map[string]string, map[string]uint16) {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatalf("the export is no ZIP archive: %v", err)
	}
	var names []string
	contents, methods := map[string]string{}, map[string]uint16{}
	for _, entry := range reader.File {
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		_ = file.Close()
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, entry.Name)
		contents[entry.Name], methods[entry.Name] = string(data), entry.Method
	}
	return names, contents, methods
}

func TestASiteIsExportedAndImportedIntoAnotherSite(t *testing.T) {
	env := newEnv(t)
	photo := smallJPEG(t)
	env.write("sites/demo/media/photos/tomatoes.jpg", string(photo))
	const meta = "alt: Red tomatoes\nfocus: \"30% 60%\"\ntranslations:\n  de:\n    alt: Rote Tomaten\n"
	env.write("sites/demo/media/photos/_meta/tomatoes.jpg.yaml", meta)
	env.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  settings:\n    color: \"#336699\"\n")
	env.write("sites/demo/.notes/private.yaml", "type: page\ntitle: Not content\n")
	env.write("site-store/copy.yaml", "hosts: [copy.test]\n")
	env.write("sites/copy/index.yaml", "type: page\ntitle: copy\n") // what a new site begins with
	env.write("sites/copy/_site.yaml", "type: site\ntitle: copy\nfields:\n  theme: plain\n")
	editorial := env.handler("editorial")

	w := do(editorial, "GET", "/_camus/api/sites/demo/export", asEditor)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/zip" ||
		!strings.Contains(w.Header().Get("Content-Disposition"), `filename="demo-`) {
		t.Fatalf("export: %d %v %s", w.Code, w.Header(), w.Body)
	}
	export := w.Body.String()
	names, contents, methods := exportEntries(t, w.Body.Bytes())
	if names[0] != "camus-export.yaml" || methods[names[0]] != zip.Store ||
		!strings.Contains(contents[names[0]], "format: camus-site-export/1") ||
		!strings.Contains(contents[names[0]], "site: demo") {
		t.Fatalf("the description of the export comes first, stored as it is: %v %q", names, contents[names[0]])
	}
	for _, want := range []string{"site/index.yaml", "site/news/a.yaml", "site/_shared/x.yaml", "site/_site.yaml",
		"site/media/photos/tomatoes.jpg", "site/media/photos/_meta/tomatoes.jpg.yaml"} {
		if !slices.Contains(names, want) {
			t.Errorf("the export lacks %s: %v", want, names)
		}
	}
	if slices.Contains(names, "site/.notes/private.yaml") {
		t.Error("a hidden folder is no content of the site")
	}

	// A check writes nothing; the import writes what is not there, as an administrator also the settings.
	report, _ := importFrom(t, editorial, "/_camus/api/sites/copy/import/camus?dry_run=true", export)
	if report["dry_run"] != true || report["files"] != float64(1) || fileExists(env, "sites/copy/news/a.yaml") {
		t.Fatalf("a dry run writes nothing: %v", report)
	}
	report, _ = importFrom(t, editorial, "/_camus/api/sites/copy/import/camus", export, asAdmin)
	if report["pages"] != float64(2) || report["files"] != float64(1) || fmtJSON(report["there"]) != "[]" ||
		fmtJSON(report["refused"]) != "[]" {
		t.Fatalf("report: %v", report)
	}
	for _, file := range []string{"index.yaml", "news/a.yaml", "_shared/x.yaml", "_site.yaml",
		"media/photos/_meta/tomatoes.jpg.yaml"} {
		if got, want := env.read("sites/copy/"+file), env.read("sites/demo/"+file); got != want {
			t.Errorf("%s is not as in the export: %q, want %q", file, got, want)
		}
	}
	if env.read("sites/copy/media/photos/tomatoes.jpg") != string(photo) {
		t.Error("the photo of the export")
	}

	// Again: what is there stays and is named.
	env.write("sites/copy/news/a.yaml", "type: article\ntitle: Changed\n")
	report, _ = importFrom(t, editorial, "/_camus/api/sites/copy/import/camus", export)
	if report["pages"] != float64(0) || report["files"] != float64(0) ||
		!strings.Contains(fmtJSON(report["there"]), "news/a.yaml") {
		t.Errorf("the import once more: %v", report)
	}
	if env.read("sites/copy/news/a.yaml") != "type: article\ntitle: Changed\n" {
		t.Error("the changed page was overwritten")
	}

	// An editor may not write the settings of a site: the import names them as refused.
	env.write("site-store/third.yaml", "hosts: [third.test]\n")
	env.write("sites/third/index.yaml", "type: page\ntitle: third\n")
	editorial = env.handler("editorial")
	report, _ = importFrom(t, editorial, "/_camus/api/sites/third/import/camus", export)
	if !strings.Contains(fmtJSON(report["refused"]), "_site.yaml") || fileExists(env, "sites/third/_site.yaml") ||
		!fileExists(env, "sites/third/news/a.yaml") {
		t.Errorf("the import of an editor: %v", report)
	}

	// A ZIP archive that is no export of Camus.
	var other bytes.Buffer
	archive := zip.NewWriter(&other)
	if entry, err := archive.Create("site/index.yaml"); err == nil {
		_, _ = entry.Write([]byte("type: page\ntitle: Elsewhere\n"))
	}
	_ = archive.Close()
	w = do(editorial, "POST", "/_camus/api/sites/third/import/camus", other.String(), asEditor)
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "no export of Camus") {
		t.Errorf("an archive that is no export: %d %s", w.Code, w.Body)
	}
}

// A hidden part of a site is in the export of those who see it, and nobody else's; an import does not write into it
// for one who does not see it.
func TestTheExportOfASiteHoldsAHiddenPartOnlyForItsPeople(t *testing.T) {
	env, editorial := hiddenEnv(t, "")
	exported := func(as func(*http.Request)) []string {
		t.Helper()
		w := do(editorial, "GET", "/_camus/api/sites/demo/export", as)
		if w.Code != http.StatusOK {
			t.Fatalf("export: %d %s", w.Code, w.Body)
		}
		names, _, _ := exportEntries(t, w.Body.Bytes())
		return names
	}
	const salaries = "site/team/salaries/index.yaml"
	if names := exported(asReader); !slices.Contains(names, salaries) {
		t.Errorf("rita reads the hidden part: %v", names)
	}
	if names := exported(as("otto", "editor")); slices.Contains(names, salaries) ||
		!slices.Contains(names, "site/team/index.yaml") {
		t.Errorf("otto does not see the hidden part: %v", names)
	}
	if w := do(editorial, "GET", "/_camus/api/sites/demo/export"); w.Code == http.StatusOK {
		t.Errorf("an export without signing in: %d", w.Code)
	}

	// rita's export, imported by otto into the demo site: the hidden part is refused, and he does not learn that its
	// page is there.
	w := do(editorial, "GET", "/_camus/api/sites/demo/export", asReader)
	env.write("sites/demo/team/salaries/index.yaml", "type: page\ntitle: Salaries\n")
	report, _ := importFrom(t, editorial, "/_camus/api/sites/demo/import/camus", w.Body.String(),
		as("otto", "editor"))
	if strings.Contains(fmtJSON(report["there"]), "salaries") {
		t.Errorf("otto learns that the hidden page is there: %v", report)
	}
	if !strings.Contains(fmtJSON(report["refused"]), "team/salaries/index.yaml") {
		t.Errorf("the hidden part is refused to otto: %v", report)
	}
}
