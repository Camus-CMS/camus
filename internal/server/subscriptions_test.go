package server

import (
	"fmt"
	"log/slog"
	"testing"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/visitor"
)

// The overviews that offer a subscription are those everybody may see with the field subscribe on, under the address
// the site shows them at; the subscribe pages and the account pages those everybody may see. An overview is subscribed
// to on the page that names it, else on one in its language where visitors choose, else on one in any language; the
// forms of the accounts are on the account page of the language, else on one of any language.
func TestWhatASiteOffersToSubscribeToIsFound(t *testing.T) {
	files := map[string][]byte{}
	for file, data := range map[string]string{
		"/index.yaml":                "type: page\ntitle: Start\n",
		"/programm.yaml":             "type: event-list\ntitle: Programm\nfields: {subscribe: true, newsletter: true}\n",
		"/archiv.yaml":               "type: event-list\ntitle: Archiv\nfields: {phase: past}\n",
		"/blog/index.yaml":           "type: article-list\ntitle: Blog\nfields: {subscribe: true, newsletter: true, mail_footer: Verein}\n",
		"/seite.yaml":                "type: page\ntitle: Seite\nfields: {subscribe: true}\n",
		"/intern/_meta/_folder.yaml": "access: [authenticated]\n",
		"/intern/neues.yaml":         "type: article-list\ntitle: Intern\nfields: {subscribe: true}\n",
		"/intern/abo.yaml":           "type: subscribe\ntitle: Intern\n",
		"/doppelt.yaml":              "type: page\ntitle: Doppelt\n",
		"/doppelt/index.yaml":        "type: article-list\ntitle: Verdeckt\nfields: {subscribe: true}\n",
		"/_entwurf/liste.yaml":       "type: article-list\ntitle: Entwurf\nfields: {subscribe: true}\n",
		"/abo.yaml":                  "type: subscribe\ntitle: Abonnieren\n",
		"/programm-abo.yaml":         "type: subscribe\ntitle: Programm abonnieren\nfields: {list: \"ref:/programm\"}\n",
		"/en/subscribe.yaml":         "type: subscribe\ntitle: Subscribe\n",
		"/konto.yaml":                "type: account\ntitle: Konto\nfields: {signin: Willkommen zurück.}\n",
		"/en/account.yaml":           "type: account\ntitle: Account\n",
		"/intern/konto.yaml":         "type: account\ntitle: Intern\n",
	} {
		files["/sites/k"+file] = []byte(data)
	}
	reg, err := site.NewRegistry([]site.Site{{Name: "k", Root: "/sites/k", Languages: []string{"de", "en"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	st := reg.Sites()[0]
	offers := newOffers(slog.New(slog.DiscardHandler))
	found, err := offers.of(t.Context(), resource.NewMem(files), st)
	if err != nil {
		t.Fatal(err)
	}
	// the blog sends its articles whole; an event overview never does
	if got, want := fmt.Sprint(found.Overviews), "[{/blog Blog true Verein} {/programm Programm false }]"; got != want {
		t.Errorf("found %s, want %s", got, want)
	}
	if got, want := fmt.Sprint(found.Subscribe), "[{/abo de  map[]} {/en/subscribe en  map[]} {/programm-abo de /programm map[]}]"; got != want {
		t.Errorf("found the pages %s, want %s", got, want)
	}
	for _, want := range []struct{ list, lang, page string }{
		{"/programm", "de", "/programm-abo"},
		{"/blog", "de", "/abo"},
		{"/en/news", "en", "/en/subscribe"},
		{"/fr/nouvelles", "fr", "/abo"},
	} {
		if page, ok := found.PageFor(want.list, want.lang); !ok || page.Path != want.page {
			t.Errorf("%s is subscribed to at %s, want %s", want.list, page.Path, want.page)
		}
	}
	if got, want := fmt.Sprint(found.Account), "[{/en/account en  map[]} {/konto de  map[signin:Willkommen zurück.]}]"; got != want {
		t.Errorf("found the account pages %s, want %s", got, want)
	}
	for lang, want := range map[string]string{"de": "/konto", "en": "/en/account", "fr": "/en/account"} {
		if page, ok := found.AccountFor(lang); !ok || page.Path != want {
			t.Errorf("the account page of %s is %s, want %s", lang, page.Path, want)
		}
	}
	if _, ok := (visitor.Offer{Overviews: found.Overviews}).PageFor("/blog", "de"); ok {
		t.Error("a site without subscribe pages has a page to subscribe")
	}
}
