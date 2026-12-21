package search

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/objectstore/s3test"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

func TestTerms(t *testing.T) {
	cases := []struct{ a, b, lang string }{
		{"Beiträge", "Beitrag", "de"},
		{"Häuser", "Haus", "de"},
		{"Straße", "STRASSE", "de"},
		{"running", "runs", "en"},
		{"Café", "cafe", "fr"},
		{"Ärger", "arger", "xx"}, // a language without rules: small letters, without umlauts
	}
	for _, c := range cases {
		if a, b := term(c.a, c.lang), term(c.b, c.lang); a != b {
			t.Errorf("%s and %s (%s): %q and %q", c.a, c.b, c.lang, a, b)
		}
	}
	var got []string
	words("E-Mail an anna@example.org, 2026!", func(word string, _, _ int) { got = append(got, word) })
	if strings.Join(got, "|") != "E|Mail|an|anna|example|org|2026" {
		t.Fatalf("words: %q", got)
	}
}

func verein() []Document {
	return []Document{
		{URL: "/", Lang: "de", Type: "page", Title: "Willkommen", Text: "Der Verein für Kultur in Lindenhain."},
		{
			URL: "/beitrag", Lang: "de", Type: "page", Title: "Mitgliedsbeitrag",
			Description: "Was die Mitgliedschaft kostet.",
			Text:        "Der Beitrag beträgt 30 Euro im Jahr.\nErmäßigt zahlen Schüler 15 Euro.",
		},
		{
			URL: "/versammlung", Lang: "de", Type: "article", Title: "Einladung", Date: "2026-03-01",
			Text: "Zur Mitgliederversammlung am 12. März laden wir alle Mitglieder ein. Es geht um den Beitrag.",
		},
		{URL: "/intern/protokoll", Lang: "de", Type: "page", Title: "Protokoll der Versammlung", Text: "Geheim."},
		{URL: "/alt", Lang: "de", Type: "redirect", Title: "Mitgliedsbeitrag (alt)", Unlisted: true},
		{URL: "/suche", Lang: "de", Type: TypeSearch, Title: "Suche"},
		{URL: "/en/fee", Lang: "en", Type: "page", Title: "Membership fee", Text: "The fee is 30 euros a year."},
		{URL: "/en/search", Lang: "en", Type: TypeSearch, Title: "Search"},
	}
}

func urls(results *Results) string {
	var out []string
	for _, hit := range results.Hits {
		out = append(out, hit.Doc.URL)
	}
	return strings.Join(out, " ")
}

func TestSearchFindsEveryFormBeginningsAndTypos(t *testing.T) {
	index := Build(verein())
	cases := []struct{ query, want string }{
		{"Mitgliedsbeitrag", "/beitrag"},                               // the title counts most; the redirect is not listed
		{"mitgliedsbeiträge", "/beitrag"},                              // another form of the word
		{"Mitgliedsbeitarg", "/beitrag"},                               // a typo
		{"Mitglied", "/versammlung /beitrag"},                          // the beginning of words
		{"Beitrag", "/beitrag /versammlung"},                           // in the text of both
		{"Wann ist die Versammlung", "/intern/protokoll /versammlung"}, // the stopwords are left out
		{"Beitrag Schüler", "/beitrag"},                                // every word
		{"fee", ""},                                                    // not in German
	}
	for _, c := range cases {
		if got := urls(index.Search(Query{Text: c.query, Lang: "de"})); got != c.want {
			t.Errorf("%q: %q, want %q", c.query, got, c.want)
		}
	}
	if got := urls(index.Search(Query{Text: "fee", Lang: "en"})); got != "/en/fee" {
		t.Errorf("in English: %q", got)
	}
	if got := urls(index.Search(Query{Text: "Mitgliedsbeitrag", All: true})); got != "/alt /beitrag" {
		t.Errorf("the editorial UI finds what the site does not list: %q", got)
	}
	if index.Page("de") != "/suche" || index.Page("en") != "/en/search" || index.Page("fr") == "" {
		t.Errorf("the search pages: %q %q %q", index.Page("de"), index.Page("en"), index.Page("fr"))
	}
}

func TestSearchPartialShowsAndPaging(t *testing.T) {
	index := Build(verein())
	results := index.Search(Query{Text: "Beitrag Zauberflöte", Lang: "de"})
	if !results.Partial || results.Total != 2 {
		t.Fatalf("no page holds both words: %+v", results)
	}
	hidden := func(doc *Document) bool { return !strings.HasPrefix(doc.URL, "/intern/") }
	results = index.Search(Query{Text: "Versammlung", Lang: "de", Shows: hidden})
	if urls(results) != "/versammlung" || results.Total != 1 {
		t.Fatalf("who may not see a page does not find it, nor count it: %+v", results)
	}
	results = index.Search(Query{Text: "Beitrag", Lang: "de", Offset: 1, Limit: 1})
	if urls(results) != "/versammlung" || results.Total != 2 {
		t.Fatalf("the second page of one hit each: %+v", results)
	}
	if results := index.Search(Query{Text: "  ", Lang: "de"}); results.Total != 0 || results.Hits == nil {
		t.Fatalf("an empty query finds nothing: %+v", results)
	}
}

// Words in quotes are a phrase: a page holds them one after the other, as written (in any of their forms), not in two
// fields; the other words of the query count as ever. A quote not closed makes no phrase: it is being typed.
func TestPhrases(t *testing.T) {
	index := Build(verein())
	cases := []struct{ query, want string }{
		{`"Beitrag beträgt"`, "/beitrag"},           // one after the other
		{`"beträgt Beitrag"`, ""},                   // not in this order
		{`„der Beitrag“`, "/beitrag"},               // German quotes, a stopword in the phrase counts
		{`"Mitglied"`, "/versammlung"},              // its forms (Mitglieder), not words that begin so
		{`"Mitglieder"`, "/versammlung"},            // another form
		{`"Mitgliedsbeitarg"`, ""},                  // nor a typo
		{`"30 Euro" Jahr`, "/beitrag"},              // a phrase and a word
		{`«Euro im Jahr» "Schüler 15"`, "/beitrag"}, // two phrases
		{`"Kosten Mitgliedsbeitrag"`, ""},           // the title and the description are fields apart
		{`"Mitgliederversammlung am 12. März"`, "/versammlung"},
		{`"Mitglied`, "/versammlung /beitrag"}, // not closed: words
		{`""`, ""},                             // nothing
	}
	for _, c := range cases {
		if got := urls(index.Search(Query{Text: c.query, Lang: "de"})); got != c.want {
			t.Errorf("%s: %q, want %q", c.query, got, c.want)
		}
	}
	hit := index.Search(Query{Text: `"Ermäßigt zahlen"`, Lang: "de"}).Hits[0]
	if got := string(hit.Snippet.HTML()); !strings.Contains(got, "<mark>Ermäßigt</mark> <mark>zahlen</mark>") {
		t.Errorf("the words of the phrase are marked: %q", got)
	}
}

// A file is found by its title and its text; one that lies outside the folders of the languages of a site with
// several in every one of them, its words read in its own; one whose rights expired no longer.
func TestFiles(t *testing.T) {
	docs := append(verein(),
		Document{
			URL: "/media/satzung.pdf", Path: "/sites/v/media/satzung.pdf", Lang: "de", Format: "pdf",
			Title: "satzung.pdf", Text: "Satzung des Vereins\nDie Mitglieder zahlen einen Beitrag.", AllLanguages: true,
		},
		Document{URL: "/en/media/rules.pdf", Lang: "en", Format: "pdf", Title: "rules.pdf", Text: "The rules."},
		Document{
			URL: "/media/plakat-2025.pdf", Lang: "de", Format: "pdf", Title: "Plakat 2025",
			Text: "Satzung zum Aushang", Until: "2026-01-01T00:00:00+01:00",
		},
	)
	index := Build(docs)
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct{ query, lang, want string }{
		{"Satzung", "de", "/media/satzung.pdf"},   // the poster expired
		{"Satzung", "en", "/media/satzung.pdf"},   // in every language, read in German
		{"Satzungen", "en", "/media/satzung.pdf"}, // another form, by the rules of German
		{"rules", "de", ""},                       // a file in the folder of a language: only in it
		{`"zahlen einen Beitrag"`, "de", "/media/satzung.pdf"},
	}
	for _, c := range cases {
		if got := urls(index.Search(Query{Text: c.query, Lang: c.lang, Now: now})); got != c.want {
			t.Errorf("%s (%s): %q, want %q", c.query, c.lang, got, c.want)
		}
	}
	if got := urls(index.Search(Query{Text: "Aushang", Lang: "de"})); got != "/media/plakat-2025.pdf" {
		t.Errorf("without a time every file is found: %q", got)
	}
}

func TestSnippetMarksWhatWasFound(t *testing.T) {
	index := Build(verein())
	hit := index.Search(Query{Text: "ermäßigt schüler", Lang: "de"}).Hits[0]
	if got := string(hit.Snippet.HTML()); got != "… Beitrag beträgt 30 Euro im Jahr. <mark>Ermäßigt</mark> zahlen <mark>Schüler</mark> 15 Euro." {
		t.Fatalf("snippet: %q", got)
	}
	hit = index.Search(Query{Text: "Mitgliedsbeitrag", Lang: "de"}).Hits[0]
	if got := string(hit.Title.HTML()); got != "<mark>Mitgliedsbeitrag</mark>" {
		t.Fatalf("title: %q", got)
	}
	if got := hit.Snippet.String(); got != "Was die Mitgliedschaft kostet." {
		t.Fatalf("found in the title alone: the description, %q", got)
	}
	escaped := Build([]Document{{URL: "/x", Title: "<b>Tom & Jerry</b>"}}).Search(Query{Text: "jerry"}).Hits[0]
	if got := string(escaped.Title.HTML()); got != "&lt;b&gt;Tom &amp; <mark>Jerry</mark>&lt;/b&gt;" {
		t.Fatalf("escaped: %q", got)
	}
}

func TestEncodeDecode(t *testing.T) {
	data, err := Encode(verein())
	if err != nil {
		t.Fatal(err)
	}
	docs, err := Decode(data)
	if err != nil || len(docs) != len(verein()) || docs[1].Text != verein()[1].Text || !docs[4].Unlisted {
		t.Fatalf("%v %+v", err, docs)
	}
	if _, err := Decode([]byte("nonsense")); err == nil {
		t.Fatal("nonsense is no documents")
	}
}

type release struct {
	resource.Driver
	id   string
	docs map[string][]byte
	read int
}

func (r *release) Revision() string { return r.id }

func (r *release) SearchDocuments(_ context.Context, siteName string) ([]byte, error) {
	r.read++
	if data, ok := r.docs[siteName]; ok {
		return data, nil
	}
	return nil, resource.ErrNotFound
}

func TestCatalog(t *testing.T) {
	ctx := context.Background()
	demo := &site.Site{Name: "demo", Root: "/sites/demo"}
	data, _ := Encode(verein())
	rel := &release{id: "r1", docs: map[string][]byte{"demo": data}}
	var catalog Catalog
	for range 2 {
		index, err := catalog.Index(ctx, rel, demo)
		if err != nil || index.Len() != len(verein()) {
			t.Fatalf("%v %v", err, index)
		}
	}
	if rel.read != 1 {
		t.Fatalf("a release is read once: %d", rel.read)
	}
	if index, err := catalog.Index(ctx, rel, &site.Site{Name: "blog", Root: "/sites/blog"}); index != nil || err != nil {
		t.Fatalf("a site the release keeps nothing of has no search: %v %v", index, err)
	}

	tree := resource.NewMem(map[string][]byte{"/sites/demo/index.yaml": []byte("type: page\ntitle: A\n")})
	built := 0
	catalog.Pages = func(ctx context.Context, src resource.Driver, contentSite *site.Site) ([]Document, error) {
		built++
		loaded, err := src.Get(ctx, contentSite.Root+"/index.yaml")
		if err != nil {
			return nil, err
		}
		return []Document{{URL: "/", Title: strings.TrimSpace(strings.TrimPrefix(
			strings.Split(string(loaded.Data), "\n")[1], "title:"))}}, nil
	}
	first, err := catalog.Index(ctx, tree, demo)
	if err != nil || first.Documents()[0].Title != "A" {
		t.Fatalf("%v %+v", err, first)
	}
	if err := tree.Put(ctx, "/sites/demo/index.yaml", []byte("type: page\ntitle: B\n")); err != nil {
		t.Fatal(err)
	}
	catalog.entry("tree||demo|/sites/demo").checked = time.Time{} // as if the time to look again had come
	second, err := catalog.Index(ctx, tree, demo)
	if err != nil || second.Documents()[0].Title != "B" || built != 2 {
		t.Fatalf("a changed page is read again: %v %+v %d", err, second, built)
	}
	all, err := catalog.All(ctx, tree, []*site.Site{demo})
	if err != nil || all.Documents()[0].Site != "demo" || built != 2 {
		t.Fatalf("every site, named: %v %+v %d", err, all, built)
	}
}

// A replica that ends (an autoscaler takes its pod away, a rollout replaces it) writes what was searched since it last
// wrote, not only every interval.
func TestAReplicaThatEndsWritesWhatWasSearched(t *testing.T) {
	store, err := objectstore.NewDir(t.TempDir(), objectstore.Group)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	stats := &Statistics{Store: store, Replica: "live-3", Now: func() time.Time { return now }}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		stats.Run(ctx, time.Hour)
		close(ended)
	}()
	stats.Record(&site.Site{Name: "demo"}, "bylaws", 1)
	cancel()
	<-ended
	report, err := ReadReport(t.Context(), store, "2026-10-30", "2026-10-30", nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.Searches != 1 {
		t.Errorf("what was searched before the replica ended: %+v", report)
	}
}

func TestStatistics(t *testing.T) {
	dir, err := objectstore.NewDir(t.TempDir(), objectstore.Group)
	if err != nil {
		t.Fatal(err)
	}
	server := s3test.New(t)
	for kind, store := range map[string]objectstore.Bucket{
		"dir": dir, "s3": server.Client(t, 0).Bucket("camus", "search-statistics"),
	} {
		t.Run(kind, func(t *testing.T) { statistics(t, store) })
	}
}

func statistics(t *testing.T, store objectstore.Bucket) {
	ctx := t.Context()
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	demo, blog := &site.Site{Name: "demo"}, &site.Site{Name: "blog"}
	stats := &Statistics{Store: store, Replica: "live-1", Keep: 30, Now: func() time.Time { return now }}
	stats.Record(demo, "  Membership  FEE ", 3)
	stats.Record(demo, "membership fee", 0)
	stats.Record(demo, "The Magic Flute", 0)
	stats.Record(demo, "anna@example.org", 0)
	stats.Record(demo, "Customer number 0251 123456", 1)
	stats.Record(blog, "camus", 2)
	stats.Record(blog, "", 0)
	stats.flush()
	other := &Statistics{Store: store, Replica: "live-2", Now: stats.Now}
	other.Record(demo, "The Magic Flute", 0)
	other.flush()

	report, err := ReadReport(ctx, store, "2026-10-01", "2026-10-30", func(s string) bool { return s == "demo" })
	if err != nil {
		t.Fatal(err)
	}
	if report.Searches != 6 || report.Empty != 4 || report.Withheld != 2 || report.Sites["demo"] != 6 {
		t.Fatalf("counts: %+v", report)
	}
	if len(report.Top) != 2 || report.Top[0].Query != "membership fee" || report.Top[0].Searches != 2 {
		t.Fatalf("the queries searched most: %+v", report.Top)
	}
	if len(report.Missing) != 2 || report.Missing[0].Query != "the magic flute" || report.Missing[0].Empty != 2 {
		t.Fatalf("what was not found: %+v", report.Missing)
	}
	stored, err := store.Get(ctx, "2026-10-30/live-1.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored.Data), "anna") || strings.Contains(string(stored.Data), "123456") {
		t.Fatalf("what may be personal data is not kept: %s", stored.Data)
	}

	again := &Statistics{Store: store, Replica: "live-1", Now: stats.Now}
	again.Record(blog, "camus", 2)
	again.flush()
	if report, _ := ReadReport(ctx, store, "2026-10-30", "2026-10-30", func(s string) bool { return s == "blog" }); report.Searches != 2 {
		t.Fatalf("a restart goes on counting: %+v", report)
	}

	if err := store.Put(ctx, "2026-09-01/live-1.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	stats.prune(ctx)
	if days, _ := store.List(ctx, ""); len(days) != 1 || days[0].Name != "2026-10-30" {
		t.Fatalf("days past Keep are deleted: %+v", days)
	}
	none, _ := objectstore.NewDir(filepath.Join(t.TempDir(), "none"), objectstore.Group)
	if report, err := ReadReport(ctx, none, "2026-10-01", "2026-10-30", nil); err != nil || report.Searches != 0 {
		t.Fatalf("no statistics yet: %v %+v", err, report)
	}
}

// A query counts at most as many phrases as words, each once: one with thousands of them, the same again and again or
// each another, is no more work than one with a few.
func TestAQueryCountsAFewPhrasesOnly(t *testing.T) {
	index := Build(verein())
	var many strings.Builder
	for i := range 20000 {
		fmt.Fprintf(&many, `"Beitrag beträgt" "Euro %d" `, i)
	}
	_, phrases := index.parse(Query{Text: many.String(), Lang: "de"})
	if len(phrases) > maxWords {
		t.Errorf("%d phrases", len(phrases))
	}
	if got := urls(index.Search(Query{Text: many.String(), Lang: "de"})); got != "" {
		t.Errorf("no page has all of them: %q", got)
	}
	// the same phrase again and again is one; what comes after the first letters of a query is not read
	same := strings.Repeat(`"Beitrag beträgt" `, 20000)
	if _, phrases := index.parse(Query{Text: same, Lang: "de"}); len(phrases) != 1 {
		t.Errorf("%d phrases", len(phrases))
	}
	if got := urls(index.Search(Query{Text: same, Lang: "de"})); got != "/beitrag" {
		t.Errorf("the phrase again and again: %q", got)
	}
	late := strings.Repeat("a ", 600) + "Mitgliederversammlung"
	if got := urls(index.Search(Query{Text: late, Lang: "de"})); got != "" {
		t.Errorf("a word after the first letters counts: %q", got)
	}
}

// A day of a site keeps a bounded number of different queries: one client that searches for something new again and
// again fills no memory, and what comes beyond is counted without its words.
func TestTheStatisticsOfADayKeepABoundedNumberOfQueries(t *testing.T) {
	store, err := objectstore.NewDir(t.TempDir(), objectstore.Group)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	stats := &Statistics{Store: store, Replica: "live-1", Now: func() time.Time { return now }}
	demo := &site.Site{Name: "demo"}
	const searched = 50000
	word := func(i int) string { // letters, which the statistics keep (a long number they would not)
		return string([]byte{'a' + byte(i%26), 'a' + byte(i/26%26), 'a' + byte(i/676%26), 'a' + byte(i/17576%26)})
	}
	for i := range searched {
		stats.Record(demo, "query "+word(i), 0)
	}
	stats.Record(demo, "query "+word(1), 1) // one kept already counts on
	stats.mu.Lock()
	_, counts := stats.days.Today(demo)
	kept := len(counts.Queries)
	stats.mu.Unlock()
	if kept != maxQueries {
		t.Errorf("%d different queries kept", kept)
	}
	stats.flush()
	report, err := ReadReport(t.Context(), store, "2026-10-30", "2026-10-30", nil)
	if err != nil || report.Searches != searched+1 || report.Empty != searched || report.Beyond != searched-maxQueries ||
		report.Sites["demo"] != searched+1 {
		t.Errorf("every search counted: %+v %v", report, err)
	}
}
