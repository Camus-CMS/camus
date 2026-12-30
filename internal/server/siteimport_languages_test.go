package server_test

import (
	"fmt"
	"strings"
	"testing"
)

// germanExport is a small export of WordPress in German: a post and a page of a library.
const germanExport = `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
	<title>Bücherei</title>
	<link>https://library.example</link>
	<language>de-DE</language>
	<wp:wxr_version>1.2</wp:wxr_version>
	<item>
		<title>Lange Lesenacht</title>
		<link>https://library.example/2026/12/05/lesenacht/</link>
		<wp:post_id>1</wp:post_id>
		<wp:post_date>2026-12-05 09:00:00</wp:post_date>
		<wp:post_name>lesenacht</wp:post_name>
		<wp:status>publish</wp:status>
		<wp:post_type>post</wp:post_type>
		<content:encoded><![CDATA[<p>Wir lesen bis Mitternacht.</p>]]></content:encoded>
	</item>
</channel>
</rss>
`

// A new site that names no language takes that of the old one, so that its pages say it, and a check says so before.
// The rest of its definition stays.
func TestANewSiteTakesTheLanguageOfTheSiteImportedIntoIt(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/blog.yaml", "title: Library\nhosts: [blog.test]\ntimezone: Europe/Berlin\n")
	editorial := env.handler("editorial")

	const target = "/_camus/api/sites/blog/import/wordpress"
	report, _ := importFrom(t, editorial, target+"?dry_run=true", germanExport, asAdmin)
	if fmtJSON(report["languages_taken"]) != `["de"]` || report["language"] != "de" || report["site_language"] != nil {
		t.Errorf("the check: %v", report)
	}
	if store := env.read("site-store/blog.yaml"); strings.Contains(store, "languages") {
		t.Errorf("a check changes nothing: %s", store)
	}

	report, _ = importFrom(t, editorial, target, germanExport, asAdmin)
	if fmtJSON(report["languages_taken"]) != `["de"]` || report["site_language"] != nil ||
		report["pages"] != float64(2) || fmtJSON(report["refused"]) != "[]" {
		t.Errorf("the import: %v", report)
	}
	store := env.read("site-store/blog.yaml")
	for _, want := range []string{"title: Library", "hosts: [blog.test]", "timezone: Europe/Berlin", "languages: [de]"} {
		if !strings.Contains(store, want) {
			t.Errorf("the definition lacks %q:\n%s", want, store)
		}
	}
	page := do(editorial, "GET", "/_camus/preview/blog/posts/lesenacht", asEditor).Body.String()
	if !strings.Contains(page, `<html lang="de"`) {
		t.Errorf("the page says its language: %.200s", page)
	}

	// Again: the site names its languages now, and nothing about them is new.
	report, _ = importFrom(t, editorial, target, germanExport, asAdmin)
	if report["languages_taken"] != nil || report["site_language"] != nil {
		t.Errorf("the same import again: %v", report)
	}
}

// The languages of a site stay as they are, and the report says that the pages come in another one, where the import
// is not by an administrator, who alone changes the definition of a site, where the site has pages already, which
// would change their language, and where it names its languages.
func TestAnImportLeavesTheLanguagesOfASiteWhereItMust(t *testing.T) {
	for name, set := range map[string]struct {
		store, page string
		who         opt
	}{
		"an editor imports":            {who: asEditor},
		"the site has pages":           {who: asAdmin, page: "sites/blog/about.yaml"},
		"the home page has content":    {who: asAdmin, page: "sites/blog/index.yaml"},
		"the site names its languages": {who: asAdmin, store: "languages: [en, fr]\n"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newEnv(t)
			env.write("site-store/blog.yaml", "hosts: [blog.test]\n"+set.store)
			if set.page != "" {
				env.write(set.page, fmt.Sprintf(pageFmt, "About us"))
			}
			before := env.read("site-store/blog.yaml")
			report, _ := importFrom(t, env.handler("editorial"), "/_camus/api/sites/blog/import/wordpress",
				germanExport, set.who)
			if report["languages_taken"] != nil || report["site_language"] != "en" || report["language"] != "de" {
				t.Errorf("the report: %v", report)
			}
			if !fileExists(env, "sites/blog/posts/lesenacht.yaml") {
				t.Error("the pages come all the same")
			}
			if after := env.read("site-store/blog.yaml"); after != before {
				t.Errorf("the definition changed:\n%s", after)
			}
		})
	}
}

// With the first language come the further ones, and the translations with them, which were left out before where the
// site did not name their languages.
func TestANewSiteTakesEveryLanguageOfTheSiteImportedIntoIt(t *testing.T) {
	env := newEnv(t)
	editorial := env.handler("editorial")
	const target = "/_camus/api/sites/blog/import/typo3?languages=0:en,1:de&address=http://127.0.0.1:1"
	export := typo3Export(smallJPEG(t), true)
	for _, query := range []string{"&dry_run=true", ""} {
		report, _ := importFrom(t, editorial, target+query, export, asAdmin)
		if fmtJSON(report["languages_taken"]) != `["en","de"]` || fmtJSON(report["languages"]) != `["de"]` ||
			report["languages_missing"] != nil || report["pages"] != float64(3) || fmtJSON(report["refused"]) != "[]" {
			t.Errorf("the report %s: %v", query, report)
		}
	}
	if german := env.read("sites/blog/de/ueber-uns.yaml"); !strings.Contains(german, "translation_of: ref:/about-us") {
		t.Errorf("the German page: %s", german)
	}
}
