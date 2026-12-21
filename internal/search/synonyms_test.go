package search

import (
	"strings"
	"testing"
)

func garage() []Document {
	return []Document{
		{URL: "/auto", Lang: "de", Type: "page", Title: "Das Auto", Text: "Parken für Autos hinter dem Haus."},
		{URL: "/pkw", Lang: "de", Type: "page", Title: "Der PKW", Text: "Parken für jeden hinter dem Haus."},
		{URL: "/obst", Lang: "de", Type: "page", Title: "Markt", Text: "Äpfel und Birnen vom Hof."},
		{URL: "/korb", Lang: "de", Type: "page", Title: "Obstkorb", Text: "Ein Korb voll Obst."},
		{URL: "/reise", Lang: "en", Type: "page", Title: "Trip", Text: "A week in New York."},
		{URL: "/nyc", Lang: "en", Type: "page", Title: "Flights", Text: "Cheap flights to NYC now."},
		{URL: "/new", Lang: "en", Type: "page", Title: "News", Text: "A new office in York."},
		{URL: "/us", Lang: "en", Type: "page", Title: "Offices", Text: "Our offices in the USA."},
		{URL: "/eu", Lang: "en", Type: "page", Title: "Offices", Text: "Our offices in Europe."},
	}
}

func TestSynonymsParse(t *testing.T) {
	synonyms, problems := ParseSynonyms(map[string][]string{
		"de": {
			"# Fahrzeuge",
			"Auto, PKW, Wagen",
			"",
			"Obst => Apfel, Birne",
			"Auto",          // one word alone
			"a => b => c",   // two arrows
			"Auto, , Wagen", // a word missing
			"=> Apfel",      // nothing on the left
			"eins zwei drei vier fünf sechs, sieben",
		},
	})
	if synonyms == nil {
		t.Fatal("no rules")
	}
	var lines []string
	for _, problem := range problems {
		if problem.Lang != "de" {
			t.Errorf("problem in %q", problem.Lang)
		}
		lines = append(lines, problem.Text)
	}
	want := "Auto|a => b => c|Auto, , Wagen|=> Apfel|eins zwei drei vier fünf sechs, sieben"
	if got := strings.Join(lines, "|"); got != want {
		t.Errorf("problems: %q, want %q", got, want)
	}
	if problems[0].Line != 5 {
		t.Errorf("the line of the first problem: %d", problems[0].Line)
	}
	if none, problems := ParseSynonyms(map[string][]string{"de": {"# nichts"}}); none != nil || problems != nil {
		t.Errorf("only a note: %v, %v", none, problems)
	}
}

func TestSynonymsFindOneAnother(t *testing.T) {
	index := Build(garage())
	synonyms, problems := ParseSynonyms(map[string][]string{
		"de": {"Auto, PKW, Wagen", "Obst => Apfel, Birne"},
		"en": {"NYC, New York", "US, USA"},
	})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	cases := []struct{ query, lang, want string }{
		{"Auto", "de", "/auto /pkw"},   // the word itself first
		{"PKW", "de", "/pkw /auto"},    // and the other way round
		{"Wagen", "de", "/auto /pkw"},  // a third word of the rule, which no page holds
		{"Wagens", "de", "/auto /pkw"}, // another form of the word
		{"Obst", "de", "/korb /obst"},  // fruit finds apples
		{"Apfel", "de", "/obst"},       // but apples no fruit
		{`"PKW"`, "de", "/pkw"},        // in quotes: the word as written
		{"NYC", "en", "/nyc /reise"},   // a synonym of two words, where they stand one after the other
		{"new york", "en", "/reise /nyc"},
		{"New York flights", "en", "/nyc"},
		{"US offices", "en", "/us"}, // a word of a rule is no stopword
	}
	for _, c := range cases {
		got := urls(index.Search(Query{Text: c.query, Lang: c.lang, Synonyms: synonyms}))
		if got != c.want {
			t.Errorf("%q: %q, want %q", c.query, got, c.want)
		}
	}
	if got := urls(index.Search(Query{Text: "Auto", Lang: "de"})); got != "/auto" {
		t.Errorf("without the rules: %q", got)
	}
	if got := index.Search(Query{Text: "US offices", Lang: "en"}); got.Total != 3 {
		t.Errorf("without the rules, US is a stopword: %q", urls(got))
	}
	if got := urls(index.Search(Query{Text: "Auto", Lang: "en", Synonyms: synonyms})); got != "" {
		t.Errorf("the rules of another language: %q", got)
	}
}

func TestSynonymsAreMarked(t *testing.T) {
	index := Build(garage())
	synonyms, _ := ParseSynonyms(map[string][]string{"de": {"Auto, PKW"}, "en": {"NYC, New York"}})
	found := index.Search(Query{Text: "Auto", Lang: "de", Synonyms: synonyms})
	for _, hit := range found.Hits {
		if hit.Doc.URL == "/pkw" && !strings.Contains(string(hit.Title.HTML()), "<mark>PKW</mark>") {
			t.Errorf("the synonym is not marked: %s", hit.Title.HTML())
		}
	}
	found = index.Search(Query{Text: "NYC", Lang: "en", Synonyms: synonyms})
	if len(found.Hits) != 2 || !strings.Contains(string(found.Hits[1].Snippet.HTML()), "<mark>New</mark> <mark>York</mark>") {
		t.Errorf("the words of a synonym of two words are not marked: %v", found.Hits)
	}
}
