package render

import (
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/model"
)

// offerFiles is a folder of offers with a deadline, a date with a time, a price, or none of them, an article beside
// them, and the overview of the folder.
var offerFiles = map[string][]byte{
	"/sites/demo/offers/index.yaml": []byte("type: page\ntitle: Offers\n"),
	"/sites/demo/offers/kayak.yaml": []byte("type: offer\ntitle: Kayak\nmeta:\n  date: \"2026-09-01\"\n" +
		"fields:\n  deadline: \"2026-10-09\"\n  price: 30\n"), // its day is over
	"/sites/demo/offers/bike.yaml": []byte("type: offer\ntitle: Bike\nmeta:\n  date: \"2026-09-03\"\n" +
		"fields:\n  deadline: \"2026-10-10\"\n  price: 5\n"), // listed to the end of today
	"/sites/demo/offers/tent.yaml": []byte("type: offer\ntitle: Tent\nmeta:\n  date: \"2026-09-02\"\n" +
		"fields:\n  deadline: \"2026-10-10T15:30\"\n  price: \"12.5\"\n"), // listed until 15:30
	"/sites/demo/offers/canoe.yaml": []byte("type: offer\ntitle: canoe\nfields:\n  price: 100\n"), // no deadline
	"/sites/demo/offers/news.yaml":  []byte("type: article\ntitle: News\nmeta:\n  date: \"2026-09-05\"\n"),
}

func listTitles(pages []*model.Model) string {
	var out []string
	for _, pageModel := range pages {
		out = append(out, pageModel.Title)
	}
	return strings.Join(out, ",")
}

func TestAListOfPagesKeepsToItsFolderTypeAndOrder(t *testing.T) {
	for _, tc := range []struct {
		opts map[string]any
		want string
	}{
		{map[string]any{"source": "/offers"}, "News,Bike,Tent,Kayak,canoe"}, // the newest first, without a date last
		{map[string]any{"source": "/offers", "type": "offer"}, "Bike,Tent,Kayak,canoe"},
		{map[string]any{"source": "/offers", "type": "offer", "sort": "title"}, "Bike,canoe,Kayak,Tent"},
		// numbers as numbers, a number written as text too; a page without the field last
		{map[string]any{"source": "/offers", "sort": "field", "sort_field": "price"}, "Bike,Tent,Kayak,canoe,News"},
		{map[string]any{"source": "/offers", "sort": "field-desc", "sort_field": "price"}, "canoe,Kayak,Tent,Bike,News"},
		// dates as times, a date alone as the start of its day (as the newest first sorts them)
		{map[string]any{"source": "/offers", "type": "offer", "sort": "field", "sort_field": "deadline"},
			"Kayak,Bike,Tent,canoe"},
		// a field of the metadata
		{map[string]any{"source": "/offers", "type": "offer", "sort": "field", "sort_field": "date"},
			"Kayak,Tent,Bike,canoe"},
		{map[string]any{"source": "/offers", "type": "offer", "limit": 2}, "Bike,Tent"},
	} {
		env := testEnv(t, offerFiles, at("2026-10-10T12:00"), 1)
		pages, err := env.PageList(tc.opts)
		if err != nil {
			t.Fatal(err)
		}
		if got := listTitles(pages); got != tc.want {
			t.Errorf("%v: %s, want %s", tc.opts, got, tc.want)
		}
		if !env.ValidUntil().IsZero() {
			t.Errorf("%v: a list without until does not change with the time", tc.opts)
		}
	}
	env := testEnv(t, offerFiles, at("2026-10-10T12:00"), 1)
	if _, err := env.PageList(map[string]any{"sort": "price"}); err == nil {
		t.Error("an order that does not exist is not refused")
	}
}

func TestAListOfPagesEndsByItselfAfterTheDateOfEach(t *testing.T) {
	opts := map[string]any{"source": "/offers", "type": "offer", "until": "deadline"}
	for _, tc := range []struct {
		now, want, until string
	}{
		// the kayak's day is over; the tent goes at 15:30, the bike at the end of the day; the canoe has no deadline
		{"2026-10-10T12:00", "Bike,Tent,canoe", "2026-10-10T15:30"},
		{"2026-10-10T15:30", "Bike,canoe", "2026-10-11T00:00"},
		{"2026-10-11T00:00", "canoe", ""},
	} {
		env := testEnv(t, offerFiles, at(tc.now), 1)
		pages, err := env.PageList(opts)
		if err != nil {
			t.Fatal(err)
		}
		if got := listTitles(pages); got != tc.want {
			t.Errorf("at %s: %s, want %s", tc.now, got, tc.want)
		}
		switch until := env.ValidUntil(); {
		case tc.until == "" && !until.IsZero():
			t.Errorf("at %s: nothing more goes, yet valid until %v", tc.now, until)
		case tc.until != "" && !until.Equal(at(tc.until)):
			t.Errorf("at %s: valid until %v, want %s", tc.now, until, tc.until)
		}
	}
}

func TestAListOfPagesWithoutAFolderListsThatOfThePage(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/about.yaml":        []byte("type: page\ntitle: About\n"),
		"/sites/demo/contact.yaml":      []byte("type: page\ntitle: Contact\n"),
		"/sites/demo/offers/index.yaml": offerFiles["/sites/demo/offers/index.yaml"],
		"/sites/demo/offers/bike.yaml":  offerFiles["/sites/demo/offers/bike.yaml"],
	}
	for page, want := range map[string]string{
		"/sites/demo/offers/index.yaml": "Bike",                 // an index page stands for its folder
		"/sites/demo/about.yaml":        "About,Contact,Offers", // a folder is there with its index page
	} {
		env := testEnv(t, files, at("2026-10-10T12:00"), 1)
		env.shownPage = &model.Model{Path: page}
		pages, err := env.PageList(map[string]any{"sort": "title"})
		if err != nil {
			t.Fatal(err)
		}
		if got := listTitles(pages); got != want {
			t.Errorf("on %s: %s, want %s", page, got, want)
		}
	}
}
