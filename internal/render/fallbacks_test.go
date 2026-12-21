package render

import (
	"context"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// A site in English, German and French whose French falls back to German, then to English: the news in English, two of
// them in German, one in French; an event in English and German, with no French folder for it.
var trilingual = map[string]string{
	"/index.yaml":      "type: page\ntitle: Home\n",
	"/news/index.yaml": "type: article-list\ntitle: News\nfields: {source: /news}\n",
	"/news/one.yaml": "type: article\ntitle: One\nmeta: {date: \"2026-10-03\"}\n" +
		"fields: {teaser: The first, body: Body one, links: [a, b]}\n",
	"/news/two.yaml":    "type: article\ntitle: Two\nmeta: {date: \"2026-10-02\"}\nfields: {teaser: The second}\n",
	"/news/three.yaml":  "type: article\ntitle: Three\nmeta: {date: \"2026-10-01\"}\n",
	"/events/fest.yaml": "type: event\ntitle: Fest\nfields: {start: \"2026-11-01T20:00\"}\n",
	"/de/index.yaml":    "type: page\ntitle: Start\nmeta: {translation_of: ref:/}\n",
	"/de/neues/index.yaml": "type: article-list\ntitle: Neues\nmeta: {translation_of: ref:/news}\n" +
		"fields: {source: /news}\n",
	"/de/neues/eins.yaml": "type: article\ntitle: Eins\nmeta: {translation_of: ref:/news/one}\n" +
		"fields: {teaser: Der erste}\n",
	"/de/neues/zwei.yaml":            "type: article\ntitle: Zwei\nmeta: {translation_of: ref:/news/two}\n",
	"/de/termine/fest.yaml":          "type: event\ntitle: Fest (deutsch)\nmeta: {translation_of: ref:/events/fest}\n",
	"/de/termine/_meta/_folder.yaml": "translation_of: ref:/events\n",
	"/fr/index.yaml":                 "type: page\ntitle: Accueil\nmeta: {translation_of: ref:/}\n",
	"/fr/nouvelles/index.yaml": "type: article-list\ntitle: Nouvelles\nmeta: {translation_of: ref:/news}\n" +
		"fields: {source: /news}\n",
	"/fr/nouvelles/un.yaml": "type: article\ntitle: Un\nmeta: {translation_of: ref:/news/one}\nfields: {teaser: \"\"}\n",
}

// fallbackEnv renders the page at contentPath of the trilingual site.
func fallbackEnv(t *testing.T, contentPath string) (*Env, *model.Model) {
	t.Helper()
	files := map[string][]byte{}
	for p, data := range trilingual {
		files["/sites/f"+p] = []byte(data)
	}
	reg, err := site.NewRegistry([]site.Site{{
		Name: "f", Root: "/sites/f", Default: true, Languages: []string{"en", "de", "fr"},
		Fallbacks: map[string][]string{"fr": {"de", "en"}},
	}}, false)
	if err != nil {
		t.Fatal(err)
	}
	env := &Env{
		Ctx: context.Background(), Source: resource.NewMem(files), Site: reg.Sites()[0], r: New(nil, nil, nil),
		vol: &volatility{}, listPage: new(int), tr: &translationState{}, viewer: &viewerState{},
		search: &searchState{},
	}
	pageModel, err := env.load(contentPath)
	if err != nil {
		t.Fatal(err)
	}
	return env, env.SetPage(pageModel)
}

// A page shows a field it has no value of as the next version along its chain that has one shows it; in the page a
// text that came so says where from and stays editable, a list comes whole and is changed in the form.
func TestAPageFallsBackToTheFieldsOfOtherVersions(t *testing.T) {
	env, page := fallbackEnv(t, "/fr/nouvelles/un")
	if page.Title != "Un" || page.Fields["teaser"] != "Der erste" || page.Fields["body"] != "Body one" {
		t.Errorf("the teaser from German, the body from English: %q %+v", page.Title, page.Fields)
	}
	env.Edit = true
	if got := string(env.Field("fields.teaser", "text")); !strings.Contains(got, `data-camus-field="fields.teaser"`) ||
		!strings.Contains(got, `data-camus-fallback="de"`) {
		t.Errorf("the teaser: %s", got)
	}
	if got := string(env.Field("fields.body", "blocks")); !strings.Contains(got, `data-camus-fallback="en"`) {
		t.Errorf("the body: %s", got)
	}
	if env.Field("fields.links", "list") != "" || env.ListItem("fields.links", 0) != "" {
		t.Error("a list that comes from another version is changed in the form")
	}
	if got := string(env.Field("title", "text")); strings.Contains(got, "fallback") {
		t.Errorf("the page's own title: %s", got)
	}
	if one, _ := env.Load("/news/one"); one == nil || one.Fields["teaser"] != "Der erste" {
		t.Errorf("a page loaded elsewhere falls back as well: %+v", one)
	}

	// A language without fallbacks shows only what it has.
	_, german := fallbackEnv(t, "/de/neues/zwei")
	if _, ok := german.Fields["teaser"]; ok {
		t.Errorf("German has no fallbacks: %+v", german.Fields)
	}
}

// A list in a language that falls back shows the pages without a version in it in the first language of its chain that
// has one, at their own address; a reference leads there too. A language without fallbacks keeps to its own.
func TestAListFallsBackToThePagesOfOtherLanguages(t *testing.T) {
	env, _ := fallbackEnv(t, "/fr/nouvelles/un")
	articles, err := env.Articles("/news", 0)
	if err != nil || modelTitles(articles) != "Un,Zwei,Three" {
		t.Errorf("French, then German, then English, the newest first: %v %v", modelTitles(articles), err)
	}
	if got, _ := env.Articles("/fr/nouvelles", 2); modelTitles(got) != "Un,Zwei" {
		t.Errorf("from the French folder, with a limit: %v", modelTitles(got))
	}
	if got, _ := env.ArticlesBelow("/", 0); modelTitles(got) != "Un,Zwei,Three" {
		t.Errorf("below the whole site: %v", modelTitles(got))
	}
	pg, err := env.Events(map[string]any{"source": "/events", "phase": "all"})
	if err != nil || len(pg.Items) != 1 || pg.Items[0].Model.Title != "Fest (deutsch)" {
		t.Errorf("a folder without a French version, in German: %+v %v", pg, err)
	}
	if got, _ := env.Alphabetical(map[string]any{"source": "/news", "type": "article"}); got == nil || got.Count != 3 {
		t.Errorf("the alphabet: %+v", got)
	}
	for ref, want := range map[string]string{
		"ref:/news/one": "/fr/nouvelles/un", "ref:/news/two": "/de/neues/zwei", "ref:/news/three": "/news/three",
		"ref:/": "/fr",
	} {
		if got := env.URL(ref); got != want {
			t.Errorf("%s: %q, want %q", ref, got, want)
		}
	}
	if got := string(env.LangAttr(articles[1])); got != ` lang="de"` {
		t.Errorf("a German page in a French list: %q", got)
	}
	if got := string(env.LangAttr(articles[0])); got != "" {
		t.Errorf("a French one: %q", got)
	}

	german, _ := fallbackEnv(t, "/de/neues/zwei")
	if got, _ := german.Articles("/news", 0); modelTitles(got) != "Eins,Zwei" {
		t.Errorf("German keeps to its own: %v", modelTitles(got))
	}
	if got := german.URL("ref:/news/three"); got != "/news/three" {
		t.Errorf("a page without a German version is linked as it is: %q", got)
	}
}

// The query of the pages falls back as the lists do, and names the language of each page.
func TestAQueryFallsBackToThePagesOfOtherLanguages(t *testing.T) {
	env, _ := fallbackEnv(t, "/fr/nouvelles/un")
	env.SetRequest(at("2026-10-10T12:00"), "/-/pages.json", 1)
	for params, want := range map[string]string{
		"type=article&lang=fr":                        "Un,Zwei,Three",
		"below=/news&lang=fr":                         "Un,Zwei,Three",
		"below=/fr/nouvelles":                         "Un,Zwei,Three",
		"type=article&lang=de":                        "Eins,Zwei",
		"type=event&lang=fr&phase=all":                "Fest (deutsch)",
		"below=/news&lang=fr&depth=1":                 "Un,Zwei,Three",
		"type=article&lang=fr&sort=title":             "Three,Un,Zwei",
		"type=article&lang=fr&field.teaser=Der erste": "Un",
	} {
		if _, got := ask(t, env, params); got != want {
			t.Errorf("%s: %s, want %s", params, got, want)
		}
	}
	answer, _ := ask(t, env, "type=article&lang=fr")
	if langs := []string{answer.Items[0].Lang, answer.Items[1].Lang, answer.Items[2].Lang}; strings.Join(langs, ",") !=
		"fr,de,en" || answer.Items[1].URL != "/de/neues/zwei" {
		t.Errorf("each in its own language, at its own address: %+v", answer.Items)
	}
}

// The first element of a view of a page in another language says so, unless it does already.
func TestAViewOfAnotherLanguageSaysSo(t *testing.T) {
	for in, want := range map[string]string{
		`<article class="teaser"><h3>Zwei</h3></article>`: `<article lang="de" class="teaser"><h3>Zwei</h3></article>`,
		"<!-- a view -->\n<li>Zwei</li>":                  "<!-- a view -->\n<li lang=\"de\">Zwei</li>",
		`<div LANG="en">x</div>`:                          `<div LANG="en">x</div>`,
		`<h3>`:                                            `<h3 lang="de">`,
		"a < b, no element":                               "a < b, no element",
		"":                                                "",
	} {
		if got := withLang(in, "de"); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
