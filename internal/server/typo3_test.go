package server_test

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The import from TYPO3 through the editorial API: the export with its files in it or in the folder beside it, the
// configuration of the site with its languages, the home page that replaces the empty one of a new site, and the
// translations in a language the site does not have, which wait until it has it.

// typo3Row is a record of an export of TYPO3: its table, its number and its fields ("name", "value", …).
func typo3Row(table string, uid int, fields ...string) string {
	var out strings.Builder
	fmt.Fprintf(&out, "<tablerow index=\"%s:%d\" type=\"array\"><fieldlist index=\"data\" type=\"array\">\n", table, uid)
	fmt.Fprintf(&out, "\t<field index=\"uid\">%d</field>\n", uid)
	for i := 0; i+1 < len(fields); i += 2 {
		fmt.Fprintf(&out, "\t<field index=\"%s\">%s</field>\n", fields[i], html.EscapeString(fields[i+1]))
	}
	out.WriteString("</fieldlist></tablerow>\n")
	return out.String()
}

// typo3Export is a small export of TYPO3 13 of a garden club: the home page, a page with a text and a photo, its
// German translation and a redirect. The export holds the photo where inside is true.
func typo3Export(photo []byte, inside bool) string {
	sum := sha1.Sum(photo)
	sha1Hex := hex.EncodeToString(sum[:])
	rows := []string{
		typo3Row("pages", 1, "pid", "0", "title", "Garden Club", "slug", "/", "doktype", "1", "is_siteroot", "1"),
		typo3Row("pages", 2, "pid", "1", "title", "About us", "slug", "/about-us", "doktype", "1", "sorting", "1"),
		typo3Row("pages", 3, "pid", "1", "title", "Über uns", "slug", "/ueber-uns", "doktype", "1",
			"sys_language_uid", "1", "l10n_parent", "2"),
		typo3Row("tt_content", 1, "pid", "2", "CType", "textmedia", "header", "Our garden", "colPos", "0",
			"bodytext", `<p>We grow tomatoes. Back <a href="t3://page?uid=1">home</a>.</p>`, "sys_language_uid", "0"),
		typo3Row("tt_content", 2, "pid", "2", "CType", "textmedia", "header", "Unser Garten", "colPos", "0",
			"bodytext", "<p>Wir ziehen Tomaten.</p>", "sys_language_uid", "1", "l18n_parent", "1"),
		typo3Row("sys_file", 1, "storage", "1", "identifier", "/photos/tomatoes.jpg", "name", "tomatoes.jpg",
			"sha1", sha1Hex),
		typo3Row("sys_file_metadata", 1, "file", "1", "sys_language_uid", "0",
			"alternative", "Red tomatoes on the vine"),
		typo3Row("sys_file_reference", 1, "uid_local", "1", "tablenames", "tt_content", "fieldname", "assets",
			"uid_foreign", "1"),
		typo3Row("sys_redirect", 1, "source_host", "*", "source_path", "/old-about", "target", "t3://page?uid=2"),
	}
	files := ""
	if inside {
		files = "<files_fal type=\"array\"><file index=\"0123456789abcdef0123456789abcdef\" type=\"array\">" +
			"<filename>tomatoes.jpg</filename><content base64=\"1\">" + base64.StdEncoding.EncodeToString(photo) +
			"</content><content_sha1>" + sha1Hex + "</content_sha1></file></files_fal>\n"
	}
	return `<?xml version="1.0" encoding="utf-8" standalone="yes" ?>
<T3RecordDocument>
<header type="array"><meta type="array"><TYPO3_version>13.4.20</TYPO3_version></meta></header>
<records type="array">
` + strings.Join(rows, "") + "</records>\n" + files + "</T3RecordDocument>\n"
}

// typo3Config is the configuration of the site of the garden club, whose old site is at %s.
const typo3Config = `base: '%s/'
rootPageId: 1
languages:
  - {title: English, languageId: 0, base: /, locale: en_US.UTF-8}
  - {title: Deutsch, languageId: 1, base: /de/, locale: de_DE.UTF-8}
`

func TestASiteIsImportedFromTYPO3(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	photo := smallJPEG(t)
	export := typo3Export(photo, true)

	// The export alone: the address and the languages come with the request. The site has no German yet.
	report, _ := importFrom(t, editorial,
		"/_camus/api/sites/blog/import/typo3?languages=0:en,1:de&address=http://127.0.0.1:1&dry_run=true", export)
	if report["dry_run"] != true || report["pages"] != float64(2) || fileExists(env, "sites/blog/about-us.yaml") {
		t.Fatalf("a dry run writes nothing: %v", report)
	}
	report, _ = importFrom(t, editorial,
		"/_camus/api/sites/blog/import/typo3?languages=0:en,1:de&address=http://127.0.0.1:1", export)
	if report["pages"] != float64(2) || report["redirects"] != float64(1) || report["files"] != float64(1) ||
		report["navigation"] != true || report["language"] != "en" ||
		fmtJSON(report["languages_missing"]) != `["de"]` || report["home"] != false {
		t.Fatalf("report: %v", report)
	}
	if home := env.read("sites/blog/index.yaml"); !strings.Contains(home, "title: Garden Club") {
		t.Errorf("the home page of TYPO3 replaces the empty one of the new site: %s", home)
	}
	about := env.read("sites/blog/about-us.yaml")
	for _, want := range []string{"## Our garden", "[home](ref:/)", "image: ref:/media/photos/tomatoes.jpg"} {
		if !strings.Contains(about, want) {
			t.Errorf("the page lacks %q:\n%s", want, about)
		}
	}
	if meta := env.read("sites/blog/media/photos/_meta/tomatoes.jpg.yaml"); !strings.Contains(meta,
		"alt: Red tomatoes on the vine") {
		t.Errorf("the description from TYPO3: %q", meta)
	}
	if redirect := env.read("sites/blog/old-about.yaml"); !strings.Contains(redirect, "target: ref:/about-us") {
		t.Errorf("the redirect of TYPO3: %s", redirect)
	}
	if fileExists(env, "sites/blog/de/ueber-uns.yaml") {
		t.Error("a translation in a language the site does not have is left out")
	}

	// Once the site has German, the same import takes the translations, and what is there stays.
	env.write("site-store/blog.yaml", "hosts: [blog.test]\nlanguages: [en, de]\n")
	env.write("sites/blog/about-us.yaml", "type: page\ntitle: Changed\n")
	editorial = env.handler("editorial")
	report, _ = importFrom(t, editorial,
		"/_camus/api/sites/blog/import/typo3?languages=0:en,1:de&address=http://127.0.0.1:1", export)
	if report["pages"] != float64(1) || report["files"] != float64(0) || fmtJSON(report["languages"]) != `["de"]` ||
		report["languages_missing"] != nil || !strings.Contains(fmtJSON(report["there"]), "about-us.yaml") {
		t.Errorf("the import once the site has German: %v", report)
	}
	if env.read("sites/blog/about-us.yaml") != "type: page\ntitle: Changed\n" {
		t.Error("the changed page was overwritten")
	}
	german := env.read("sites/blog/de/ueber-uns.yaml")
	if !strings.Contains(german, "translation_of: ref:/about-us") || !strings.Contains(german, "Wir ziehen Tomaten.") {
		t.Errorf("the German page: %s", german)
	}
}

func TestAnArchiveBringsTheFilesAndTheConfigurationOfTYPO3(t *testing.T) {
	env := newEnv(t)
	allowPrivateAddresses(env)
	editorial := env.handler("editorial")
	photo := smallJPEG(t)
	sum := sha1.Sum(photo)
	// The old site serves nothing: the photo comes from the folder beside the export.
	old := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(old.Close)
	archive := zipOf(map[string]string{
		"garden.xml": typo3Export(photo, false),
		"garden.xml.files/" + hex.EncodeToString(sum[:]): string(photo),
		"config/sites/garden/config.yaml":                fmt.Sprintf(typo3Config, old.URL),
	})
	report, _ := importFrom(t, editorial, "/_camus/api/sites/blog/import/typo3", archive)
	if report["files"] != float64(1) || fmtJSON(report["languages_missing"]) != `["de"]` {
		t.Errorf("the archive: %v", report)
	}
	if !fileExists(env, "sites/blog/media/photos/tomatoes.jpg") {
		t.Error("the photo of the folder beside the export")
	}

	for body, problem := range map[string]string{
		"<rss/>":                               "no export of TYPO3",
		zipOf(map[string]string{"a.txt": "x"}): "holds no export of TYPO3",
	} {
		w := do(editorial, "POST", "/_camus/api/sites/blog/import/typo3", body, asEditor)
		if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), problem) {
			t.Errorf("%d %s, want %q", w.Code, w.Body, problem)
		}
	}
	w := do(editorial, "POST", "/_camus/api/sites/blog/import/typo3?languages=german", "", asEditor)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "as in 1:de") {
		t.Errorf("a language without its number: %d %s", w.Code, w.Body)
	}
}
