package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A text the site keeps at the default of its theme shows in the language of the page, which the theme translates it
// into like its other texts: in the first language of the site as in a further one. The site's own text stays as it is.
func TestThePagesShowTheDefaultsOfTheThemeInTheirLanguage(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\nlanguages: [de, en]\n")
	env.write("themes/mini/theme.yaml", "title: Mini\nversion: 1.0.0\nsettings:\n"+
		"  tagline: {type: text, default: Written on paper}\n  motto: {type: text, default: Read on}\n"+
		"translations:\n  de:\n    Written on paper: Geschrieben auf Papier\n    Read on: Lies weiter\n")
	env.write("themes/mini/templates/default.full.gohtml",
		`<p class="tagline">{{.Settings.tagline}}</p><p class="motto">{{.Settings.motto}}</p>`)
	env.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  theme: mini\n  settings: {motto: Our motto}\n")
	env.write("sites/demo/en/index.yaml", "type: page\ntitle: Welcome\nmeta: {translation_of: ref:/}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	site := host("demo.example")
	eventually(t, "live up", func() bool { return do(live, "GET", "/", site).Header().Get("X-Camus-Release") != "" })
	for address, want := range map[string][]string{
		"/":   {`<p class="tagline">Geschrieben auf Papier</p>`, `<p class="motto">Our motto</p>`},
		"/en": {`<p class="tagline">Written on paper</p>`, `<p class="motto">Our motto</p>`},
	} {
		body := do(live, "GET", address, site).Body.String()
		for _, text := range want {
			if !strings.Contains(body, text) {
				t.Errorf("%s lacks %s: %s", address, text, body)
			}
		}
	}
}

// A site in two languages, as the live server shows it: the English pages under /en with the English navigation and a
// language switcher, the access of a German page protects its translation too, the not-found page is that of the language,
// and the sitemap names the versions of a page.
func TestTheLiveServerShowsTheLanguagesOfASite(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\nlanguages: [de, en]\n")
	env.write("sites/demo/news/index.yaml", "type: article-list\ntitle: Meldungen\nfields: {source: /news}\n")
	env.write("sites/demo/intern.yaml", "type: page\ntitle: Intern\nmeta: {access: [employee]}\n")
	env.write("sites/demo/_404.yaml", "type: page\ntitle: Nicht gefunden\n")
	env.write("sites/demo/en/index.yaml", "type: page\ntitle: Welcome\nmeta: {translation_of: ref:/}\n")
	env.write("sites/demo/en/news/index.yaml",
		"type: article-list\ntitle: News\nmeta: {translation_of: ref:/news}\nfields: {source: /news}\n")
	env.write("sites/demo/en/news/a.yaml",
		"type: article\ntitle: Article A in English\nmeta: {translation_of: ref:/news/a}\n")
	env.write("sites/demo/en/internal.yaml", "type: page\ntitle: Internal\nmeta: {translation_of: ref:/intern}\n")
	env.write("sites/demo/en/_404.yaml", "type: page\ntitle: Not found\nmeta: {translation_of: ref:/_404}\n")
	env.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  settings: {footer_text: Fußzeile}\n"+
		"  translations:\n    en: {footer_text: Footer}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	site := host("demo.example")
	eventually(t, "live up", func() bool { return do(live, "GET", "/", site).Header().Get("X-Camus-Release") != "" })

	home := do(live, "GET", "/en", site)
	body := home.Body.String()
	if home.Code != http.StatusOK || !strings.Contains(body, `<html lang="en">`) || !strings.Contains(body, "Welcome") {
		t.Fatalf("the English home page: %d %s", home.Code, body)
	}
	for _, want := range []string{
		`<a href="/" hreflang="de" lang="de">DE</a>`,                        // the switcher
		`<link rel="alternate" hreflang="de" href="https://demo.example/">`, // search engines
		`<link rel="alternate" hreflang="en" href="https://demo.example/en">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the English home page lacks %s", want)
		}
	}
	if !strings.Contains(body, "<footer>Footer</footer>") {
		t.Errorf("the English page shows the English texts of the settings: %s", body)
	}
	if body := do(live, "GET", "/", site).Body.String(); !strings.Contains(body, "<footer>Fußzeile</footer>") {
		t.Errorf("the German one the settings themselves: %s", body)
	}
	if body := do(live, "GET", "/en/news", site).Body.String(); !strings.Contains(body, "Article A in English") {
		t.Errorf("the English list shows the English article: %s", body)
	}
	if body := do(live, "GET", "/news", site).Body.String(); !strings.Contains(body, `<html lang="de">`) ||
		strings.Contains(body, "in English") {
		t.Errorf("the German list stays German: %s", body)
	}

	employee := func(r *http.Request) {
		r.Header.Set("X-Auth-Request-User", "eva")
		r.Header.Set("X-Auth-Request-Groups", "employee")
	}
	for _, address := range []string{"/intern", "/en/internal", "/en/internal.json"} {
		if w := do(live, "GET", address, site); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "Intern") {
			t.Errorf("%s without the role: want 401, got %d", address, w.Code)
		}
	}
	if w := do(live, "GET", "/en/internal", site, employee); w.Code != http.StatusOK {
		t.Errorf("/en/internal with the role: %d", w.Code)
	}

	if w := do(live, "GET", "/en/nothing", site, browser); w.Code != http.StatusNotFound ||
		!strings.Contains(w.Body.String(), "Not found") || !strings.Contains(w.Body.String(), `<html lang="en">`) {
		t.Errorf("the English not-found page: %d %s", w.Code, w.Body)
	}
	if w := do(live, "GET", "/nothing", site, browser); !strings.Contains(w.Body.String(), "Nicht gefunden") {
		t.Errorf("the German not-found page: %d %s", w.Code, w.Body)
	}

	sitemap := do(live, "GET", "/sitemap.xml", site).Body.String()
	if !regexp.MustCompile(`<url><loc>https://demo.example/en/news/a</loc>(<lastmod>[^<]+</lastmod>)?` +
		`<xhtml:link rel="alternate" hreflang="de" href="https://demo.example/news/a"/>`).MatchString(sitemap) {
		t.Errorf("the sitemap names the versions: %s", sitemap)
	}
	if strings.Contains(sitemap, "/en/internal") || strings.Contains(sitemap, "/intern<") {
		t.Errorf("the sitemap leaves out what the rule protects, in every language: %s", sitemap)
	}
}

// A link between versions that cannot be used keeps the release from going live.
func TestPublishRefusesALinkBetweenVersionsThatCannotBeUsed(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\n")
	env.write("sites/demo/en/a.yaml", "type: page\ntitle: A\nmeta: {translation_of: ref:/news/a}\n")
	env.write("sites/demo/en/b.yaml", "type: page\ntitle: B\nmeta: {translation_of: ref:/news/a}\n")
	err := env.publishAll()
	if err == nil || !strings.Contains(err.Error(), "1 translation problem(s)") ||
		!strings.Contains(err.Error(), "/en/a already translates /news/a into en") {
		t.Fatalf("want the release refused: %v", err)
	}
	env.write("sites/demo/en/b.yaml", "type: page\ntitle: B\n")
	if err := env.publishAll(); err != nil {
		t.Errorf("one translation is fine: %v", err)
	}
}

// The editor of a page learns its versions; that of a translation also its original, which fields it shares with it
// (shown, not edited) and the original's texts.
func TestTheEditorKnowsTheVersionsOfAPage(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en, fr]\n")
	env.write("sites/demo/events/konzert.yaml",
		"type: event\ntitle: Konzert\nfields: {start: \"2026-11-07T20:00\", location: Saal, image: ref:/media/x.svg}\n")
	env.write("sites/demo/en/events/concert.yaml",
		"type: event\ntitle: Concert\nmeta: {translation_of: ref:/events/konzert}\nfields: {location: Hall}\n")
	editorial := env.handler("editorial")
	var doc struct {
		Translation struct {
			Lang     string            `json:"lang"`
			Versions map[string]string `json:"versions"`
			Original *struct {
				Path   string `json:"path"`
				Lang   string `json:"lang"`
				Data   map[string]any
				Shared struct{ Fields, Meta []string }
			} `json:"original"`
		} `json:"translation"`
	}
	w := do(editorial, "GET", "/_camus/api/models/sites/demo/en/events/concert.yaml", asEditor)
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil || w.Code != 200 {
		t.Fatalf("%d %v %s", w.Code, err, w.Body)
	}
	tr := doc.Translation
	if tr.Lang != "en" || tr.Versions["de"] != "/sites/demo/events/konzert.yaml" ||
		tr.Versions["en"] != "/sites/demo/en/events/concert.yaml" || tr.Versions["fr"] != "" {
		t.Errorf("versions: %+v", tr)
	}
	if tr.Original == nil || tr.Original.Path != "/sites/demo/events/konzert.yaml" || tr.Original.Lang != "de" ||
		tr.Original.Data["title"] != "Konzert" {
		t.Fatalf("original: %+v", tr.Original)
	}
	shared := strings.Join(tr.Original.Shared.Fields, ",")
	if !strings.Contains(shared, "start") || !strings.Contains(shared, "image") || strings.Contains(shared, "location") {
		t.Errorf("shared fields: %s", shared)
	}
	w = do(editorial, "GET", "/_camus/api/models/sites/demo/events/konzert.yaml", asEditor)
	if body := w.Body.String(); !strings.Contains(body, `"versions":{"de":"/sites/demo/events/konzert.yaml","en":"/sites/demo/en/events/concert.yaml"}`) ||
		strings.Contains(body, `"original"`) {
		t.Errorf("the original knows its translation and is none: %s", body)
	}
	var sites []struct {
		Name      string
		Languages []string
	}
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/sites", asEditor).Body.Bytes(), &sites)
	languages := map[string]string{}
	for _, s := range sites {
		languages[s.Name] = strings.Join(s.Languages, ",")
	}
	if languages["demo"] != "de,en,fr" || languages["blog"] != "en" {
		t.Errorf("the sites name their languages (one that names none, the default language): %v", languages)
	}
}

// Translating a page: a dry run proposes where (the versions of its folders, the names of the original for the rest),
// the translation links the folders it needs and holds the texts of the page, without what it shares with the original.
func TestTranslateAPage(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\n")
	env.write("sites/demo/programm/index.yaml", "type: page\ntitle: Programm\n")
	env.write("sites/demo/programm/musik/konzert.yaml", "type: event\ntitle: Konzert\nmeta: {tags: [x]}\n"+
		"fields: {start: \"2026-11-07T20:00\", location: Saal, teaser: Laut}\n")
	env.write("sites/demo/en/program/index.yaml", "type: page\ntitle: Program\nmeta: {translation_of: ref:/programm}\n")
	editorial := env.handler("editorial")
	post := func(body string) (int, map[string]any) {
		w := do(editorial, "POST", "/_camus/api/translations", body, asEditor)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	code, plan := post(`{"source": "/sites/demo/programm/musik/konzert.yaml", "lang": "en", "dry_run": true}`)
	if code != 200 || plan["to"] != "/en/program/musik/konzert" || len(plan["problems"].([]any)) != 0 {
		t.Fatalf("proposal: %d %v", code, plan)
	}
	folders, _ := json.Marshal(plan["folders"])
	if string(folders) != `[{"original":"/","path":"/en","state":"translated"},`+
		`{"original":"/programm","path":"/en/program","state":"translated"},`+
		`{"original":"/programm/musik","path":"/en/program/musik","state":"new"}]` {
		t.Errorf("folders: %s", folders)
	}
	if code, plan := post(`{"source": "/sites/demo/programm/musik/konzert.yaml", "lang": "en", "target": "/en/schedule/music/concert"}`); code != 422 ||
		!strings.Contains(fmt.Sprint(plan["problems"]), "/programm is translated into en as /en/program already") {
		t.Errorf("a folder has one version per language: %d %v", code, plan)
	}
	if code, plan := post(`{"source": "/sites/demo/programm/musik/konzert.yaml", "lang": "en", "target": "/en/program/concert"}`); code != 422 ||
		!strings.Contains(fmt.Sprint(plan["problems"]), "must lie as deep") {
		t.Errorf("as deep as the original: %d %v", code, plan)
	}
	code, plan = post(`{"source": "/sites/demo/programm/musik/konzert.yaml", "lang": "en", "target": "/en/program/music/concert"}`)
	if code != 201 || plan["path"] != "/sites/demo/en/program/music/concert.yaml" {
		t.Fatalf("made: %d %v", code, plan)
	}
	made := env.read("sites/demo/en/program/music/concert.yaml")
	for _, want := range []string{"translation_of: ref:/programm/musik/konzert", "translation_base: ", "location: Saal", "teaser: Laut", "tags:"} {
		if !strings.Contains(made, want) {
			t.Errorf("the translation lacks %q:\n%s", want, made)
		}
	}
	if strings.Contains(made, "start:") {
		t.Errorf("the start stays with the original:\n%s", made)
	}
	if meta := env.read("sites/demo/en/program/music/_meta/_folder.yaml"); !strings.Contains(meta, "translation_of: ref:/programm/musik") {
		t.Errorf("the new folder translates that of the original: %s", meta)
	}
	if code, plan := post(`{"source": "/sites/demo/programm/musik/konzert.yaml", "lang": "en", "dry_run": true}`); code != 200 ||
		!strings.Contains(fmt.Sprint(plan["problems"]), "is the translation into en already") {
		t.Errorf("once per language: %d %v", code, plan)
	}
	var listed struct{ Pages, Folders map[string]map[string]string }
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/sites/demo/translations", asEditor).Body.Bytes(), &listed)
	if listed.Pages["/sites/demo/programm/musik/konzert.yaml"]["en"] != "/sites/demo/en/program/music/concert.yaml" ||
		listed.Folders["/sites/demo/en/program/music"]["de"] != "/sites/demo/programm/musik" ||
		listed.Folders["/sites/demo"]["en"] != "/sites/demo/en" {
		t.Errorf("the versions of the site: %+v", listed)
	}
}

// A translation follows the texts of its original as they were when it was made: when they change (not a date), the
// editor says so and shows the original as it was then, and the list of the versions names it.
func TestATranslationKnowsWhenItsOriginalChanged(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\n")
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: B\nmeta: {date: \"2026-10-01\"}\nfields: {teaser: Alt}\n")
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/translations", `{"source": "/sites/demo/news/b.yaml", "lang": "en", "target": "/en/news/b"}`, asEditor); w.Code != 201 {
		t.Fatalf("translate: %d %s", w.Code, w.Body)
	}
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	original := func() map[string]any {
		var doc struct {
			Translation struct{ Original map[string]any }
		}
		_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/models/sites/demo/en/news/b.yaml", asEditor).Body.Bytes(), &doc)
		return doc.Translation.Original
	}
	if o := original(); o["outdated"] != nil {
		t.Fatalf("just made, it follows the original: %v", o)
	}
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: B\nmeta: {date: \"2026-10-02\"}\nfields: {teaser: Alt}\n")
	if o := original(); o["outdated"] != nil {
		t.Errorf("a date is the same in every language and changes nothing: %v", o)
	}
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: B\nmeta: {date: \"2026-10-02\"}\nfields: {teaser: Neu}\n")
	o := original()
	before, _ := o["before"].(map[string]any)
	fields, _ := before["fields"].(map[string]any)
	if o["outdated"] != true || fields["teaser"] != "Alt" {
		t.Errorf("a text changed: outdated, with the original as it was: %v", o)
	}
	var listed struct{ Outdated map[string]string }
	_ = json.Unmarshal(do(editorial, "GET", "/_camus/api/sites/demo/translations", asEditor).Body.Bytes(), &listed)
	if listed.Outdated["/sites/demo/en/news/b.yaml"] != "/sites/demo/news/b.yaml" {
		t.Errorf("the list of the versions names it: %v", listed.Outdated)
	}
}

// Deleting an original with translations: with them, or making one of them the original, which the others then
// translate. What else refers to it keeps it from going.
func TestDeleteAnOriginal(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en, fr]\n")
	write := func() {
		env.write("sites/demo/news/b.yaml", "type: article\ntitle: B\nfields: {teaser: Text}\n")
		env.write("sites/demo/en/news/b.yaml", "type: article\ntitle: B\nmeta: {translation_of: ref:/news/b, translation_base: x}\n")
		env.write("sites/demo/fr/news/b.yaml", "type: article\ntitle: B\nmeta: {translation_of: ref:/news/b}\n")
	}
	write()
	env.write("sites/demo/news/c.yaml", "type: article\ntitle: C\nfields: {related: [ref:/news/b]}\n")
	editorial := env.handler("editorial")
	post := func(body string) (int, map[string]any) {
		w := do(editorial, "POST", "/_camus/api/translations/delete", body, asEditor)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	code, plan := post(`{"path": "/sites/demo/news/b.yaml", "keep": "fr"}`)
	if code != 409 || !strings.Contains(fmt.Sprint(plan["blocked"]), "/sites/demo/news/c.yaml") {
		t.Fatalf("another page refers to it: %d %v", code, plan)
	}
	env.write("sites/demo/news/c.yaml", "type: article\ntitle: C\n")
	code, plan = post(`{"path": "/sites/demo/news/b.yaml", "keep": "fr"}`)
	if code != 200 || plan["original"] != "/sites/demo/fr/news/b.yaml" {
		t.Fatalf("fr becomes the original: %d %v", code, plan)
	}
	if fileExists(env, "sites/demo/news/b.yaml") || strings.Contains(env.read("sites/demo/fr/news/b.yaml"), "translation_of") {
		t.Error("the original is gone, and fr translates nothing")
	}
	if en := env.read("sites/demo/en/news/b.yaml"); !strings.Contains(en, "translation_of: ref:/fr/news/b") ||
		strings.Contains(en, "translation_base") {
		t.Errorf("en translates fr now, and follows nothing: %s", en)
	}
	write()
	code, plan = post(`{"path": "/sites/demo/news/b.yaml"}`)
	if code != 200 || fileExists(env, "sites/demo/news/b.yaml") || fileExists(env, "sites/demo/en/news/b.yaml") ||
		fileExists(env, "sites/demo/fr/news/b.yaml") {
		t.Errorf("deleted with its translations: %d %v", code, plan)
	}
	if code, _ := post(`{"path": "/sites/demo/en/news/b.yaml"}`); code != 400 && code != 404 {
		t.Errorf("only an original: %d", code)
	}
}

// A folder is translated as a folder: its version is made (or an existing folder linked), without a page.
func TestTranslateAFolder(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\n")
	env.write("sites/demo/programm/2025/lesung.yaml", "type: page\ntitle: Lesung\n")
	env.write("sites/demo/en/program/note.yaml", "type: page\ntitle: Note\n")
	editorial := env.handler("editorial")
	w := do(editorial, "POST", "/_camus/api/translations", `{"source": "/sites/demo/programm/2025", "lang": "en", "target": "/en/program/2025"}`, asEditor)
	if w.Code != 201 {
		t.Fatalf("translate the folder: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(env.read("sites/demo/en/program/_meta/_folder.yaml"), "translation_of: ref:/programm") ||
		!strings.Contains(env.read("sites/demo/en/program/2025/_meta/_folder.yaml"), "translation_of: ref:/programm/2025") {
		t.Error("the existing folder is linked, the new one made and linked")
	}
	if entries, _ := os.ReadDir(filepath.Join(env.content, "sites/demo/en/program/2025")); len(entries) != 1 {
		t.Errorf("no page, only the metadata: %v", entries)
	}
	if w := do(editorial, "POST", "/_camus/api/translations", `{"source": "/sites/demo/programm/2025/lesung.yaml", "lang": "en", "dry_run": true}`, asEditor); !strings.Contains(w.Body.String(), `"to":"/en/program/2025/lesung"`) {
		t.Errorf("a page in it goes there now: %s", w.Body)
	}
}

// The metadata of a file keep its texts in other languages: what a translation has of its own (a description, a
// caption, a credit), not what is the same in every language; empty texts are left out.
func TestTheMetadataOfAFileInOtherLanguages(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [de, en]\n")
	env.write("sites/demo/media/stage.png", "png")
	editorial := env.handler("editorial")
	put := func(meta string) *httptest.ResponseRecorder {
		return do(editorial, "PUT", "/_camus/api/sites/demo/meta/media/stage.png", `{"version": "", "meta": `+meta+`}`, asEditor)
	}
	if w := put(`{"alt": "Die Bühne", "translations": {"en": {"focus": "10% 10%"}}}`); w.Code != 422 ||
		!strings.Contains(w.Body.String(), `\"focus\" is the same in every language`) {
		t.Errorf("a focal point has no language: %d %s", w.Code, w.Body)
	}
	if w := put(`{"alt": "Die Bühne", "translations": {"en": {"alt": "The stage", "caption": ""}, "fr": {"alt": ""}}}`); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	saved := env.read("sites/demo/media/_meta/stage.png.yaml")
	if !strings.Contains(saved, "translations:\n  en:\n    alt: The stage\n") || strings.Contains(saved, "fr:") ||
		strings.Contains(saved, "caption") {
		t.Errorf("saved without the empty texts:\n%s", saved)
	}
}

// A language with hosts of its own: its hosts show the pages of its folder without the folder, with links among them
// as paths and to the other languages at their hosts; a host of the site sends a page of the folder there, and each
// has its own robots.txt, sitemap and not-found page.
func TestALanguageOnHostsOfItsOwn(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.example]\nbase_url: https://demo.example\nlanguages: [de, en]\n"+
		"language_hosts:\n  en: {hosts: [demo-en.example, www.demo-en.example], base_url: https://demo-en.example}\n")
	env.write("sites/demo/news/index.yaml", "type: article-list\ntitle: Meldungen\nfields: {source: /news}\n")
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Artikel A\nfields: {image: ref:/media/x.svg}\n")
	env.write("sites/demo/media/x.svg", `<svg xmlns="http://www.w3.org/2000/svg"/>`)
	env.write("sites/demo/_404.yaml", "type: page\ntitle: Nicht gefunden\n")
	env.write("sites/demo/en/index.yaml", "type: page\ntitle: Welcome\nmeta: {translation_of: ref:/}\n")
	env.write("sites/demo/en/news/index.yaml",
		"type: article-list\ntitle: News\nmeta: {translation_of: ref:/news}\nfields: {source: /news}\n")
	env.write("sites/demo/en/news/a.yaml",
		"type: article\ntitle: Article A in English\nmeta: {translation_of: ref:/news/a}\n")
	env.write("sites/demo/en/_404.yaml", "type: page\ntitle: Not found\nmeta: {translation_of: ref:/_404}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	german, english := host("demo.example"), host("demo-en.example")
	eventually(t, "live up", func() bool { return do(live, "GET", "/", german).Header().Get("X-Camus-Release") != "" })

	home := do(live, "GET", "/", english)
	body := home.Body.String()
	if home.Code != http.StatusOK || !strings.Contains(body, `<html lang="en">`) || !strings.Contains(body, "Welcome") {
		t.Fatalf("the English home page on its host: %d %s", home.Code, body)
	}
	for _, want := range []string{
		`<a href="https://demo.example/" hreflang="de" lang="de">DE</a>`, // the switcher, to the other host
		`<link rel="alternate" hreflang="de" href="https://demo.example/">`,
		`<link rel="alternate" hreflang="en" href="https://demo-en.example/">`,
		`<link rel="canonical" href="https://demo-en.example/">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the English home page lacks %s: %s", want, body)
		}
	}
	news := do(live, "GET", "/news", english).Body.String()
	if !strings.Contains(news, "Article A in English") || !strings.Contains(news, `href="/news/a"`) {
		t.Errorf("the English list links its articles on its host: %s", news)
	}
	if german := do(live, "GET", "/news", german).Body.String(); !strings.Contains(german, `href="https://demo-en.example/news"`) ||
		!strings.Contains(german, `href="/news/a"`) {
		t.Errorf("the German list links its articles as paths, the English version at its host: %s", german)
	}
	if w := do(live, "GET", "/media/x.svg", english); w.Code != http.StatusOK {
		t.Errorf("the files of the site are on the hosts of the language too: %d", w.Code)
	}
	for address, want := range map[string]string{
		"/en/news?page=1": "https://demo-en.example/news?page=1",
		"/en":             "https://demo-en.example/",
	} {
		if w := do(live, "GET", address, german); w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != want {
			t.Errorf("%s on the host of the site: %d %q, want %s", address, w.Code, w.Header().Get("Location"), want)
		}
	}
	if w := do(live, "GET", "/news", host("www.demo-en.example")); w.Header().Get("Location") != "https://demo-en.example/news" {
		t.Errorf("another host of the language: %d %q", w.Code, w.Header().Get("Location"))
	}
	browser := func(r *http.Request) { r.Header.Set("Accept", "text/html") }
	if w := do(live, "GET", "/nothing", english, browser); w.Code != http.StatusNotFound ||
		!strings.Contains(w.Body.String(), "Not found") || !strings.Contains(w.Body.String(), `<a class="site" href="/">`) {
		t.Errorf("the English not-found page on its host: %d %s", w.Code, w.Body)
	}

	if robots := do(live, "GET", "/robots.txt", english).Body.String(); !strings.Contains(robots,
		"Sitemap: https://demo-en.example/sitemap.xml") {
		t.Errorf("robots.txt of the English host: %s", robots)
	}
	sitemap := do(live, "GET", "/sitemap.xml", english).Body.String()
	if !regexp.MustCompile(`<url><loc>https://demo-en.example/news/a</loc>(<lastmod>[^<]+</lastmod>)?`+
		`<xhtml:link rel="alternate" hreflang="de" href="https://demo.example/news/a"/>`).MatchString(sitemap) ||
		strings.Contains(sitemap, "<loc>https://demo.example") {
		t.Errorf("the sitemap of the English host: %s", sitemap)
	}
	sitemap = do(live, "GET", "/sitemap.xml", german).Body.String()
	if !strings.Contains(sitemap, `hreflang="en" href="https://demo-en.example/news/a"`) ||
		strings.Contains(sitemap, "<loc>https://demo-en.example") {
		t.Errorf("the sitemap of the German host: %s", sitemap)
	}

	// The editorial server keeps the folders: "Edit in the page" opens the English page in its folder, on a host of the
	// site, and its links stay there, as in the preview; none leads to the live site.
	editorial := env.handler("editorial")
	if w := do(editorial, "GET", "/_camus/open/demo/en/news", asEditor); w.Header().Get("Location") != "http://demo.example/en/news" {
		t.Errorf("open the English page: %d %q", w.Code, w.Header().Get("Location"))
	}
	for name, page := range map[string]*httptest.ResponseRecorder{
		"direct editing": do(editorial, "GET", "/en/news", asEditor, german),
		"preview":        do(editorial, "GET", "/_camus/preview/demo/en/news", asEditor),
	} {
		body := page.Body.String()
		base := ""
		if name == "preview" {
			base = "/_camus/preview/demo"
		}
		if page.Code != http.StatusOK || !strings.Contains(body, `href="`+base+`/en/news/a"`) ||
			!strings.Contains(body, `<a href="`+base+`/news" hreflang="de" lang="de">DE</a>`) ||
			strings.Contains(body, `<a href="https://`) {
			t.Errorf("%s: the links keep the folders: %d %s", name, page.Code, body)
		}
	}
	if body := do(editorial, "GET", "/news", asEditor, english).Body.String(); !strings.Contains(body, "Meldungen") {
		t.Errorf("on the editorial server the hosts of a language are hosts of the site: %s", body)
	}

	// The audit server too: it renders the pages anew instead of sending the HTML the release keeps for the hosts.
	audited := do(env.handler("audit"), "GET", "/en/news", asEditor, german)
	if audited.Code != http.StatusOK || audited.Header().Get("X-Camus-HTML") != "" ||
		!strings.Contains(audited.Body.String(), `href="/en/news/a?release=`) ||
		strings.Contains(audited.Body.String(), `<a href="https://`) {
		t.Errorf("the audit server keeps the folders: %d %v %s", audited.Code, audited.Header(), audited.Body)
	}
}

// A language that falls back to another, as the live server shows it: its list shows the page it has no version of in
// the other language, at its address and marked as in that language, its page the field it lacks as the other version
// has it; the other language keeps to its own. The definition keeps the chain when the dialog of the site leaves it
// out, and takes it away when the dialog sends none.
func TestALanguageFallsBackToAnother(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\n"+
		"languages: [de, en]\nfallbacks: {en: [de]}\n")
	env.write("sites/demo/news/index.yaml", "type: article-list\ntitle: Meldungen\nfields: {source: /news}\n")
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Artikel A\nmeta: {date: \"2026-10-02\"}\n"+
		"fields: {teaser: Kurz gesagt}\n")
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Artikel B\nmeta: {date: \"2026-10-01\"}\n")
	env.write("sites/demo/en/index.yaml", "type: page\ntitle: Welcome\nmeta: {translation_of: ref:/}\n")
	env.write("sites/demo/en/news/index.yaml",
		"type: article-list\ntitle: News\nmeta: {translation_of: ref:/news}\nfields: {source: /news}\n")
	env.write("sites/demo/en/news/a.yaml", "type: article\ntitle: Article A in English\nmeta: {translation_of: ref:/news/a}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	site := host("demo.example")
	eventually(t, "live up", func() bool { return do(live, "GET", "/", site).Header().Get("X-Camus-Release") != "" })

	body := do(live, "GET", "/en/news", site).Body.String()
	if !regexp.MustCompile(`<article lang="de" class="teaser">\s*<h2><a href="/news/b">Artikel B</a>`).MatchString(body) ||
		!strings.Contains(body, "Article A in English") || strings.Contains(body, ">Artikel A<") {
		t.Errorf("the English list with the German page it has no version of: %s", body)
	}
	if body := do(live, "GET", "/en/news/a", site).Body.String(); !strings.Contains(body, "Kurz gesagt") {
		t.Errorf("the English page with the German teaser: %s", body)
	}
	if body := do(live, "GET", "/news", site).Body.String(); strings.Contains(body, "in English") ||
		strings.Contains(body, `<article lang=`) {
		t.Errorf("German has no fallbacks: %s", body)
	}

	editorial := env.handler("editorial")
	change := `{"hosts":["demo.test"],"default":true,"base_url":"https://demo.example","languages":["de","en"]`
	if w := do(editorial, "PUT", "/_camus/api/site-store/demo", change+"}", asAdmin); w.Code != http.StatusOK ||
		!strings.Contains(env.read("site-store/demo.yaml"), "fallbacks: {en: [de]}") {
		t.Errorf("a change that leaves the chain out keeps it: %d %s", w.Code, env.read("site-store/demo.yaml"))
	}
	if w := do(editorial, "PUT", "/_camus/api/site-store/demo", change+`,"fallbacks":{"en":["fr"]}}`, asAdmin); w.Code < 400 {
		t.Errorf("a language the site does not have: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/site-store/demo", change+`,"fallbacks":{"en":[" "]}}`, asAdmin); w.Code != http.StatusOK ||
		strings.Contains(env.read("site-store/demo.yaml"), "fallbacks") {
		t.Errorf("an empty chain takes it away: %d %s", w.Code, env.read("site-store/demo.yaml"))
	}
}
