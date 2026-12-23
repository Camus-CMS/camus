package render

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// A site in German and English: the posts and the navigation translated, one post only in German.
var bilingual = map[string]string{
	"/index.yaml":                    "type: page\ntitle: Start\n",
	"/_navigation.yaml":              "type: navigation\ntitle: Navigation\nfields: {items: [{label: Beiträge, url: ref:/posts}]}\n",
	"/posts/index.yaml":              "type: article-list\ntitle: Beiträge\nfields: {source: /posts}\n",
	"/posts/a.yaml":                  "type: article\ntitle: A\nmeta: {date: \"2026-10-02\"}\nfields: {related: [ref:/posts/b]}\n",
	"/posts/b.yaml":                  "type: article\ntitle: B\nmeta: {date: \"2026-10-01\"}\n",
	"/programm/konzert.yaml":         "type: event\ntitle: Konzert\nfields: {start: \"2026-11-01T20:00\", location: Saal}\n",
	"/en/index.yaml":                 "type: page\ntitle: Home\nmeta: {translation_of: ref:/}\n",
	"/en/_navigation.yaml":           "type: navigation\ntitle: Navigation\nmeta: {translation_of: ref:/_navigation}\nfields: {items: [{label: Posts, url: ref:/posts}]}\n",
	"/en/articles/index.yaml":        "type: article-list\ntitle: Posts\nmeta: {translation_of: ref:/posts}\nfields: {source: /posts}\n",
	"/en/articles/a.yaml":            "type: article\ntitle: A (English)\nmeta: {translation_of: ref:/posts/a, date: \"1999-01-01\"}\n",
	"/en/program/concert.yaml":       "type: event\ntitle: Concert\nmeta: {translation_of: ref:/programm/konzert}\nfields: {start: \"1999-01-01T00:00\", location: Hall}\n",
	"/en/program/_meta/_folder.yaml": "translation_of: ref:/programm\n",
}

// langEnv renders the page at contentPath of the bilingual site.
func langEnv(t *testing.T, contentPath string) (*Env, *model.Model) {
	t.Helper()
	files := map[string][]byte{}
	for p, data := range bilingual {
		files["/sites/k"+p] = []byte(data)
	}
	reg, err := site.NewRegistry([]site.Site{{
		Name: "k", Root: "/sites/k", Default: true, BaseURL: "https://example.org", Languages: []string{"de", "en"},
	}}, false)
	if err != nil {
		t.Fatal(err)
	}
	env := &Env{
		Ctx: context.Background(), Source: resource.NewMem(files), Site: reg.Sites()[0], r: New(nil, nil, nil),
		vol: &volatility{}, listPage: new(int), tr: &translationState{}, viewer: &viewerState{},
	}
	pageModel, err := env.load(contentPath)
	if err != nil {
		t.Fatal(err)
	}
	return env, env.SetPage(pageModel)
}

// On an English page a reference leads to the English version of its target, and to the target itself where that has
// none; lists show only English pages, and the navigation is the English one.
func TestReferencesLeadToTheVersionInTheLanguageOfThePage(t *testing.T) {
	env, page := langEnv(t, "/en/articles/a")
	if env.Lang != "en" || page.Title != "A (English)" {
		t.Fatalf("an English page: %q %q", env.Lang, page.Title)
	}
	for ref, want := range map[string]string{
		"ref:/posts/a": "/en/articles/a", "ref:/posts/b": "/posts/b", "ref:/": "/en", "ref:/posts#top": "/en/articles#top",
		"ref:/en/articles/a": "/en/articles/a",
	} {
		if got := env.URL(ref); got != want {
			t.Errorf("URL %s: %q, want %q", ref, got, want)
		}
	}
	if got := env.Href("/"); got != "/en" || env.Home() != "/en" {
		t.Errorf("the home page of the language: %q %q", got, env.Home())
	}
	if nav, _ := env.Find("/_navigation"); nav == nil || nav.Fields["items"].([]any)[0].(map[string]any)["label"] != "Posts" {
		t.Errorf("the English navigation: %+v", nav)
	}
	if got, _ := env.Articles("/posts", 0); modelTitles(got) != "A (English)" {
		t.Errorf("the English posts: %v", modelTitles(got))
	}
	if got, _ := env.ArticlesBelow("/", 0); modelTitles(got) != "A (English)" {
		t.Errorf("the English articles of the whole site: %v", modelTitles(got))
	}
	if got, _ := env.Children("/programm", 0); modelTitles(got) != "Concert" {
		t.Errorf("a folder translated by its metadata: %v", modelTitles(got))
	}
	if got, _ := env.Articles("/posts/b", 0); got != nil {
		t.Errorf("no list in another language: %v", modelTitles(got))
	}
	if got, _ := env.Ancestors(page); modelTitles(got) != "Home,Posts" {
		t.Errorf("above an English page come the English ones, up to its home page: %v", modelTitles(got))
	}
	pg, err := env.Events(map[string]any{"source": "/", "phase": "all"})
	if err != nil || len(pg.Items) != 1 || pg.Items[0].Model.Title != "Concert" {
		t.Errorf("the English events: %+v %v", pg, err)
	}
	want := []Language{
		{Lang: "de", URL: "/posts/a", Page: true},
		{Lang: "en", URL: "/en/articles/a", Page: true, Current: true},
	}
	if got := env.Languages(page); !reflect.DeepEqual(got, want) {
		t.Errorf("languages:\n got %+v\nwant %+v", got, want)
	}
}

// On a German page the folder of the English pages is no part of the site's lists.
func TestTheDefaultLanguageLeavesTheOtherFoldersOut(t *testing.T) {
	env, page := langEnv(t, "/posts/b")
	if env.Lang != "de" {
		t.Fatalf("a German page: %q", env.Lang)
	}
	if got, _ := env.Children("/", 0); modelTitles(got) != "Beiträge" {
		t.Errorf("the root without /en (and without folders that have no index page): %v", modelTitles(got))
	}
	if got, _ := env.ArticlesBelow("/", 0); modelTitles(got) != "A,B" {
		t.Errorf("the German articles of the whole site, without /en: %v", modelTitles(got))
	}
	pg, err := env.Events(map[string]any{"source": "/", "phase": "all"})
	if err != nil || len(pg.Items) != 1 || pg.Items[0].Model.Title != "Konzert" {
		t.Errorf("the German events only: %+v %v", pg, err)
	}
	if got := env.URL("ref:/en/articles/a"); got != "/posts/a" {
		t.Errorf("a reference to an English page leads to the German version: %q", got)
	}
	want := []Language{{Lang: "de", URL: "/", Current: true}, {Lang: "en", URL: "/en"}}
	if got := env.Languages(page); !reflect.DeepEqual(got, want) {
		t.Errorf("a page without a translation leads to the home pages:\n got %+v\nwant %+v", got, want)
	}
}

// A translation shows the fields that are the same in every language as its original has them, and direct editing
// leaves them alone.
func TestATranslationShowsTheSharedFieldsOfItsOriginal(t *testing.T) {
	env, page := langEnv(t, "/en/program/concert")
	if page.Fields["start"] != "2026-11-01T20:00" || page.Fields["location"] != "Hall" {
		t.Errorf("start from the original, location its own: %+v", page.Fields)
	}
	if post, _ := env.Load("/posts/a"); post == nil || post.Meta["date"] != "2026-10-02" || post.Title != "A (English)" {
		t.Errorf("a loaded translation is merged as well: %+v", post)
	}
	env.Edit = true
	if env.Field("fields.start", "datetime") != "" || env.Field("fields.location", "text") == "" || env.Field("title", "text") == "" {
		t.Error("a shared field is edited in the original")
	}
	if env.ListItem("fields.start", 0) != "" || env.ListItem("fields.location", 1) != ` data-camus-item="fields.location.1"` {
		t.Error("the entries of a shared list are edited in the original")
	}
}

// An image a translation shows as its original has it is marked with its description, which the translation has of its
// own; the image is changed in the original.
func TestTheSharedImageOfATranslationIsMarkedWithItsDescription(t *testing.T) {
	const own = ` data-camus-field="fields.image_alt" data-camus-kind="image-alt" data-camus-image="fields.image"`
	env, page := langEnv(t, "/en/articles/a")
	env.Edit = true
	if got := env.Field("fields.image", "image", "Add an image …"); got != "" {
		t.Errorf("no image, nothing to describe: %q", got)
	}
	page.Fields["image"], page.Fields["photo"] = "ref:/media/stage.jpg", "ref:/media/stage.jpg"
	if got := env.Field("fields.image", "image"); string(got) != own {
		t.Errorf("the mark of the description:\n got %s\nwant %s", got, own)
	}
	env.shared["fields.photo"] = true
	if got := env.Field("fields.photo", "image"); got != "" {
		t.Errorf("the type has no description of it: %q", got)
	}
	env.shared["fields.image_alt"] = true
	if got := env.Field("fields.image", "image"); got != "" {
		t.Errorf("a description that is the original's as well: %q", got)
	}
	delete(env.shared, "fields.image_alt")
	env.Edit = false
	env.MarkFields()
	if got := env.Field("fields.image", "image"); got != "" {
		t.Errorf("for the accessibility check the image is the original's: %q", got)
	}

	original, page := langEnv(t, "/posts/a")
	original.Edit = true
	page.Fields["image"] = "ref:/media/stage.jpg"
	want := ` data-camus-field="fields.image" data-camus-kind="image"`
	if got := original.Field("fields.image", "image"); string(got) != want {
		t.Errorf("in the original the image itself: %q", got)
	}
}

// ListItem marks an entry of a list for direct editing; outside of it nothing changes.
func TestListItemMarksAnEntryOnlyWhileEditing(t *testing.T) {
	env, _ := langEnv(t, "/posts/a")
	if got := env.ListItem("fields.related", 2); got != "" {
		t.Errorf("not while not editing: %q", got)
	}
	env.Edit = true
	if got := env.ListItem("fields.related", 2); got != ` data-camus-item="fields.related.2"` {
		t.Errorf("the path of the entry: %q", got)
	}
	for _, bad := range []string{"", "fields.re lated", `fields."x`} {
		if got := env.ListItem(bad, 0); got != "" {
			t.Errorf("no mark for %q: %q", bad, got)
		}
	}
	if got := env.ListItem("fields.related", -1); got != "" {
		t.Errorf("no mark for a negative index: %q", got)
	}
	// the mark of the list carries it, so that the editor knows it without asking
	want := ` data-camus-field="fields.related" data-camus-kind="references" data-camus-value="[&#34;ref:/posts/b&#34;]"`
	if got := env.Field("fields.related", "references"); string(got) != want {
		t.Errorf("the list in its mark:\n got %s\nwant %s", got, want)
	}
	if got := env.Field("fields.none", "references"); strings.Contains(string(got), "data-camus-value") {
		t.Errorf("no list, no value: %s", got)
	}
}

// A list of a content element (the images of a gallery), also inside columns, is carried in its mark as well: without
// it the editor gives its entries no toolbar.
func TestTheMarkOfAListInAnElementCarriesIt(t *testing.T) {
	env, _ := langEnv(t, "/posts/a")
	env.Edit = true
	gallery := map[string]any{"type": "gallery", "images": []any{"ref:/media/a.jpg", "ref:/media/b.jpg"}}
	columns := map[string]any{"type": "columns", "columns": []any{map[string]any{"elements": []any{gallery}}}}
	env.shownPage.Fields["elements"] = []any{map[string]any{"type": "text"}, gallery, columns}
	value := ` data-camus-value="[&#34;ref:/media/a.jpg&#34;,&#34;ref:/media/b.jpg&#34;]"`
	for _, path := range []string{"fields.elements.1.images", "fields.elements.2.columns.0.elements.0.images"} {
		if got := string(env.Field(path, "references")); !strings.HasSuffix(got, value) {
			t.Errorf("%s: the list in its mark: %s", path, got)
		}
	}
	for _, path := range []string{"fields.elements.7.images", "fields.elements.x.images", "fields.elements.0.images", "fields.elements.1.type"} {
		if got := string(env.Field(path, "references")); strings.Contains(got, "data-camus-value") {
			t.Errorf("%s: no list, no value: %s", path, got)
		}
	}
}

// Search engines learn of every version of a page, in its head and in the sitemap.
func TestHeadAndSitemapNameTheVersions(t *testing.T) {
	env, page := langEnv(t, "/en/articles/a")
	head := string(env.Head(page))
	for _, want := range []string{
		`<link rel="alternate" hreflang="de" href="https://example.org/posts/a">`,
		`<link rel="alternate" hreflang="en" href="https://example.org/en/articles/a">`,
		`<link rel="alternate" hreflang="x-default" href="https://example.org/posts/a">`,
	} {
		if !strings.Contains(head, want) {
			t.Errorf("head lacks %s:\n%s", want, head)
		}
	}
	_, untranslated := langEnv(t, "/posts/b")
	if strings.Contains(string(env.Head(untranslated)), "hreflang") {
		t.Error("a page without a translation names no versions")
	}
	env.Source = liveMem{Mem: env.Source.(*resource.Mem)} // a release whose times are not known: no lastmod
	out, err := env.SiteFile("sitemap.xml", func(string, string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	sitemap := string(out.Body)
	for _, want := range []string{
		`xmlns:xhtml="http://www.w3.org/1999/xhtml"`,
		`<url><loc>https://example.org/en/articles/a</loc><xhtml:link rel="alternate" hreflang="de" href="https://example.org/posts/a"/>` +
			`<xhtml:link rel="alternate" hreflang="en" href="https://example.org/en/articles/a"/></url>`,
		`<url><loc>https://example.org/posts/b</loc></url>`,
	} {
		if !strings.Contains(sitemap, want) {
			t.Errorf("sitemap lacks %s:\n%s", want, sitemap)
		}
	}
}

// The texts of the theme and the dates follow the language of the page: English as written, German as translated.
func TestTextsAndDatesFollowTheLanguageOfThePage(t *testing.T) {
	en, _ := langEnv(t, "/en/articles/a")
	de, _ := langEnv(t, "/posts/a")
	for _, test := range []struct {
		env  *Env
		got  string
		want string
	}{
		{en, en.T("See also"), "See also"},
		{de, de.T("See also"), "Siehe auch"},
		{de, de.T("Page {page} of {pages}", "page", 2, "pages", 5), "Seite 2 von 5"},
		{en, en.T("Text without a translation"), "Text without a translation"},
		{en, en.Tn(1, "{n} event", "{n} events"), "1 event"},
		{en, en.Tn("3", "{n} event", "{n} events"), "3 events"},
		{de, de.Fmt("full", "2026-10-24T20:00"), "Sa., 24. Oktober 2026"},
		{en, en.Fmt("full", "2026-10-24T20:00"), "Sat, 24 October 2026"},
		{en, en.Fmt("long", "2026-10-24"), "24 October 2026"},
		{de, de.Fmt("clock", "2026-10-24T19:30"), "19:30 Uhr"},
		{en, en.Fmt("clock", "2026-10-24T19:30"), "7:30 pm"},
		{en, en.Fmt("clock", "2026-10-24"), ""},
		{en, en.Fmt("month", "2026-10-24"), "Oct"},
		{de, de.When("2026-11-07T20:00", "2026-11-07T23:00"), "Sa., 7. November 2026, 20:00–23:00 Uhr"},
		{en, en.When("2026-11-07T20:00", "2026-11-07T23:00"), "Sat, 7 November 2026, 8–11 pm"},
		{en, en.When("2026-11-07T11:00", "2026-11-07T14:30"), "Sat, 7 November 2026, 11 am–2:30 pm"},
		{en, en.When("2026-11-07T20:00", "2026-11-08T02:00"), "Sat, 7 November 2026, 8 pm until Sun, 8 November 2026, 2 am"},
		{de, de.When("2026-12-12", "2026-12-13"), "Sa., 12. Dezember 2026 – So., 13. Dezember 2026"},
		{en, en.When("2026-12-12", ""), "Sat, 12 December 2026"},
	} {
		if test.got != test.want {
			t.Errorf("%s: %q, want %q", test.env.Lang, test.got, test.want)
		}
	}
}

// The built-in not-found page speaks the language of the address it stands in for.
func TestTheBuiltinNotFoundPageSpeaksTheLanguageOfTheAddress(t *testing.T) {
	env, _ := langEnv(t, "/posts/a")
	german := NotFoundPage(langpack.Builtin(), env.Site, "/sites/k/_404.yaml")
	english := NotFoundPage(langpack.Builtin(), env.Site, "/sites/k/en/_404.yaml")
	if german.Title != "Seite nicht gefunden" || !strings.Contains(german.Fields["body"].(string), "[Zur Startseite](ref:/)") {
		t.Errorf("German: %+v", german)
	}
	if english.Title != "Page not found" || !strings.Contains(english.Fields["body"].(string), "[To the home page](ref:/)") ||
		english.Path != "/sites/k/en/_404.yaml" {
		t.Errorf("English: %+v", english)
	}
}

// A media file describes itself in the language of the page where it has the texts: its description, caption and
// credit; what is the same in every language stays.
func TestMediaTextsFollowTheLanguageOfThePage(t *testing.T) {
	en, _ := langEnv(t, "/en/articles/a")
	de, _ := langEnv(t, "/posts/a")
	meta := "alt: Die Bühne\ncaption: Im Sommer\ndecorative: false\ntranslations:\n  en: {alt: The stage, caption: \"\"}\n"
	for _, env := range []*Env{en, de} {
		for name, data := range map[string]string{"stage.jpg": "jpeg", "_meta/stage.jpg.yaml": meta} {
			if err := env.Source.(*resource.Mem).Put(env.Ctx, "/sites/k/media/"+name, []byte(data)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := en.AltText("ref:/media/stage.jpg", nil); got != "The stage" {
		t.Errorf("English: %q", got)
	}
	if got := en.Caption("ref:/media/stage.jpg", nil); got != "Im Sommer" {
		t.Errorf("an empty translation leaves the text as it is: %q", got)
	}
	if got := de.AltText("ref:/media/stage.jpg", nil); got != "Die Bühne" {
		t.Errorf("German: %q", got)
	}
	if _, has := en.MediaMeta("ref:/media/stage.jpg")["translations"]; has {
		t.Error("templates see the texts, not the translations")
	}
}
