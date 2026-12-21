package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A page in a folder whose name starts with "_" is a record: the live server never delivers it, but the events that name
// it show its address, and the picker of a reference field finds it.
func TestAVenueInAFolderStartingWithAnUnderscoreIsDataForTheEventsThatNameIt(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.test\n")
	env.write("sites/demo/_venues/hall.yaml", "type: venue\ntitle: Town hall\n"+
		"fields: {street: Market 1, postal_code: \"12345\", locality: Lindenhain, latitude: 52.1, longitude: 7.9}\n")
	env.write("sites/demo/events/a.yaml", "type: event\ntitle: Concert A\n"+
		"fields: {start: \"2027-12-07T20:00\", location: Small hall, venue: [ref:/_venues/hall]}\n")
	ed := env.handler("editorial")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	live := env.handler("live")
	eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })

	if code := do(live, "GET", "/_venues/hall").Code; code != 404 {
		t.Errorf("the record itself is never delivered: %d", code)
	}
	page := do(live, "GET", "/events/a").Body.String()
	if !strings.Contains(page, "Market 1, 12345 Lindenhain") || !strings.Contains(page, `"streetAddress":"Market 1"`) {
		t.Errorf("the event shows the address of the record and names it in its structured data:\n%s", page)
	}
	if strings.Contains(page, "_venues") {
		t.Errorf("no link to the record, which has no page:\n%s", page)
	}

	var pages []struct {
		URL    string
		Type   string
		Record bool
	}
	decodeJSON(t, do(ed, "GET", "/_camus/api/sites/demo/pages", asEditor), &pages)
	found := false
	for _, p := range pages {
		switch p.URL {
		case "/_venues/hall":
			found = p.Record && p.Type == "venue"
		case "/events/a":
			if p.Record {
				t.Error("an event is no record")
			}
		}
	}
	if !found {
		t.Errorf("the picker of a reference field finds the record by its address: %+v", pages)
	}
}

// A new folder may start with one "_", to hold records; "_meta" stays the metadata, and a dot stays reserved.
func TestANewFolderOfRecordsStartsWithAnUnderscore(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/index.yaml", "type: page\ntitle: Home\n")
	ed := env.handler("editorial")
	// in this order: _venues/halls needs _venues
	for _, tc := range []struct {
		folder string
		want   int
	}{
		{"/sites/demo/_venues", 201},
		{"/sites/demo/_venues/halls", 201},
		{"/sites/demo/club/_people", 201},
		{"/sites/demo/_meta", 400},
		{"/sites/demo/events/_meta", 400},
		{"/sites/demo/__twice", 400},
		{"/sites/demo/_", 400},
		{"/sites/demo/.secret", 400},
	} {
		if w := do(ed, "POST", "/_camus/api/folders", `{"path":"`+tc.folder+`"}`, asEditor); w.Code != tc.want {
			t.Errorf("new folder %s: %d %s, want %d", tc.folder, w.Code, w.Body, tc.want)
		}
	}
}

// The templates of the extensions name a record (a contact person, a speaker in a folder starting with "_") without a link
// to it, which would lead to the page itself, and still show it; with the views of the extension and with its theme.
func TestTheExtensionsNameARecordWithoutALink(t *testing.T) {
	type example struct {
		extension, theme string
		page, record     string // the page that names the record, and the folder of the record
		name             string // the title of the record, which the page shows
		files            map[string]string
	}
	contact := map[string]string{
		"_contacts/anna.yaml":    "type: contact\ntitle: Anna Berg\nfields: {role: Clerk}\n",
		"services/passport.yaml": "type: service\ntitle: Passport\nfields: {contacts: [ref:/_contacts/anna]}\n",
	}
	speaker := map[string]string{
		"_speakers/ben.yaml": "type: speaker\ntitle: Ben Kraus\nfields: {role: Host}\n",
		"program/opening.yaml": "type: event\ntitle: Opening\n" +
			"fields: {start: \"2030-05-01T09:00\", location: Hall, speakers: [ref:/_speakers/ben]}\n",
	}
	for _, example := range []example{
		{extension: "civic", page: "/services/passport", record: "/_contacts", name: "Anna Berg", files: contact},
		{extension: "civic", theme: "agora", page: "/services/passport", record: "/_contacts", name: "Anna Berg", files: contact},
		{extension: "conference", page: "/program/opening", record: "/_speakers", name: "Ben Kraus", files: speaker},
		{extension: "conference", theme: "podium", page: "/program/opening", record: "/_speakers", name: "Ben Kraus", files: speaker},
	} {
		t.Run(example.extension+"/"+example.theme, func(t *testing.T) {
			env := newEnv(t)
			src := filepath.Join("..", "..", "extensions", example.extension)
			err := filepath.WalkDir(src, func(file string, entry os.DirEntry, err error) error {
				if err != nil || entry.IsDir() {
					return err
				}
				data, err := os.ReadFile(file)
				rel, _ := filepath.Rel(src, file)
				env.write(filepath.Join("extensions", example.extension, rel), string(data))
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			site := "type: site\ntitle: Site\nfields:\n  extensions: [" + example.extension + "]\n"
			if example.theme != "" {
				site += "  theme: " + example.theme + "\n"
			}
			env.write("sites/demo/_site.yaml", site)
			for rel, data := range example.files {
				env.write("sites/demo/"+rel, data)
			}
			if err := env.publishAll(); err != nil {
				t.Fatal(err)
			}
			live := env.handler("live")
			eventually(t, "live up", func() bool { return do(live, "GET", "/").Header().Get("X-Camus-Release") != "" })
			w := do(live, "GET", example.page)
			page := w.Body.String()
			if w.Code != 200 || !strings.Contains(page, example.name) {
				t.Fatalf("the page shows the record it names: %d\n%s", w.Code, page)
			}
			if strings.Contains(page, `href=""`) || strings.Contains(page, example.record) {
				t.Errorf("no link to the record, which has no page:\n%s", page)
			}
		})
	}
}

// The list of the pages names the day or the minute each is about, in the time zone of the site: the start of an
// event, the date of an article, for a translation that of its original; the content list shows it and sorts by it.
func TestThePagesNameTheirDates(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\ntimezone: Europe/Berlin\n")
	env.write("sites/demo/events/concert.yaml", "type: event\ntitle: Concert\n"+
		"fields: {start: \"2027-06-12T19:00\", location: Hall}\n")
	env.write("sites/demo/events/fair.yaml", "type: event\ntitle: Fair\nfields: {start: \"2027-07-01\", location: Park}\n")
	env.write("sites/demo/news/zoned.yaml", "type: article\ntitle: Zoned\nmeta: {date: \"2027-01-05T23:30:00Z\"}\n")
	env.write("sites/demo/about.yaml", "type: page\ntitle: About\n")
	env.write("sites/demo/de/events/konzert.yaml", "type: event\ntitle: Konzert\n"+
		"meta: {translation_of: ref:/events/concert}\nfields: {location: Saal}\n")
	ed := env.handler("editorial")

	var pages []struct{ URL, Date string }
	decodeJSON(t, do(ed, "GET", "/_camus/api/sites/demo/pages", asEditor), &pages)
	dates := map[string]string{}
	for _, p := range pages {
		dates[p.URL] = p.Date
	}
	want := map[string]string{
		"/events/concert":    "2027-06-12T19:00",
		"/events/fair":       "2027-07-01",
		"/news/zoned":        "2027-01-06T00:30", // in Berlin, an hour after UTC
		"/about":             "",
		"/de/events/konzert": "2027-06-12T19:00", // a translation, with the date of its original
	}
	for url, date := range want {
		if dates[url] != date {
			t.Errorf("%s: date %q, want %q (all: %v)", url, dates[url], date, dates)
		}
	}
}
