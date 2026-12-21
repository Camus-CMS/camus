package render

import (
	"context"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/search"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// What the search knows of a page: its title, its description, its keywords and its running text from the fields and
// the content elements (in columns too), without marks; a translation as it shows itself; what the search of the site
// leaves out marked; hidden pages left out.
func TestTheSearchKnowsTheWordsOfEveryPage(t *testing.T) {
	files := map[string][]byte{}
	for name, data := range map[string]string{
		"/index.yaml": "type: page\ntitle: Start\nfields:\n  teaser: Willkommen im Verein.\n" +
			"  body: \"## Über uns\\n\\nWir **spielen** Theater.\"\n  elements:\n" +
			"    - {type: text, body: Ein Text im Element.}\n" +
			"    - type: columns\n      layout: \"1:1\"\n      columns:\n" +
			"        - elements: [{type: text, body: Links in der Spalte.}]\n" +
			"        - elements: [{type: article-list, title: Neues, source: /posts}]\n",
		"/posts/a.yaml": "type: article\ntitle: Beitrag A\nmeta: {date: \"2026-10-02\", author: Ida Muster, tags: [Theater, Verein]}\n" +
			"fields: {body: Der Text von A.}\n",
		"/en/posts/a.yaml": "type: article\ntitle: Post A\nmeta: {translation_of: ref:/posts/a}\nfields: {body: The text of A.}\n",
		"/weiter.yaml":     "type: redirect\ntitle: Weiter\nfields: {target: ref:/posts/a}\n",
		"/still.yaml":      "type: page\ntitle: Still\nmeta: {noindex: true}\n",
		"/suche.yaml":      "type: search\ntitle: Suche\n",
		"/_entwurf.yaml":   "type: page\ntitle: Verborgen\n",
	} {
		files["/sites/k"+name] = []byte(data)
	}
	reg, err := site.NewRegistry([]site.Site{{Name: "k", Root: "/sites/k", Default: true, Languages: []string{"de", "en"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	themes, err := theme.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	docs, err := New(themes, nil, nil).Documents(context.Background(), resource.NewMem(files), reg.Sites()[0])
	if err != nil {
		t.Fatal(err)
	}
	byURL := map[string]search.Document{}
	for _, doc := range docs {
		byURL[doc.URL] = doc
	}
	if len(docs) != 6 {
		t.Errorf("every page but the hidden one: %+v", docs)
	}
	home := byURL["/"]
	if home.Title != "Start" || home.Description != "Willkommen im Verein." || home.Lang != "de" {
		t.Errorf("the home page: %+v", home)
	}
	for _, want := range []string{"Über uns\nWir spielen Theater.", "Ein Text im Element.", "Links in der Spalte.", "Neues"} {
		if !strings.Contains(home.Text, want) {
			t.Errorf("the text of the home page lacks %q: %q", want, home.Text)
		}
	}
	if strings.Contains(home.Text, "Willkommen") || strings.Contains(home.Text, "/posts") {
		t.Errorf("neither the description again nor the folder of a list: %q", home.Text)
	}
	if post := byURL["/posts/a"]; post.Date != "2026-10-02" || post.Text != "Der Text von A." || post.Type != "article" ||
		post.Keywords != "Ida Muster, Theater, Verein" {
		t.Errorf("an article: %+v", post)
	}
	if english := byURL["/en/posts/a"]; english.Lang != "en" || english.Title != "Post A" || english.Date != "2026-10-02" {
		t.Errorf("a translation, with the date of its original: %+v", english)
	}
	for _, unlisted := range []string{"/weiter", "/still", "/suche"} {
		if !byURL[unlisted].Unlisted {
			t.Errorf("%s is left out by the search of the site: %+v", unlisted, byURL[unlisted])
		}
	}
	if byURL["/posts/a"].Unlisted {
		t.Error("an article is listed")
	}
}
