package render

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/schema"
)

// venueFiles are a site with a venue page and events that name it.
var venueFiles = map[string][]byte{
	"/sites/demo/venues/hall.yaml": []byte("type: venue\ntitle: Town hall\nfields:\n  street: Markt 1\n" +
		"  postal_code: \"12345\"\n  locality: Lindenhain\n  region: NRW\n  country: DE\n  latitude: 51.9539\n" +
		"  longitude: 7.9930\n  website: https://hall.example\n"),
	"/sites/demo/venues/barn.yaml": []byte("type: venue\ntitle: Barn\nfields:\n  locality: Birkhain\n"),
	"/sites/demo/events/concert.yaml": []byte("type: event\ntitle: Concert\nfields:\n  start: \"2026-11-07T20:00\"\n" +
		"  venue: [ref:/venues/hall]\n  location: Town hall, small hall\n  image: ref:/media/a.jpg\n" +
		"  category: Concert\n  price: €12\n  ticket_url: https://tickets.example/1\n  sold_out: true\n"),
	"/sites/demo/events/reading.yaml": []byte("type: event\ntitle: Reading\nfields:\n  start: \"2026-11-08T19:00\"\n" +
		"  venue: [ref:/venues/hall]\n  location: Town hall\n  address: Back door, Markt 1\n"),
	"/sites/demo/events/hike.yaml": []byte("type: event\ntitle: Hike\nfields:\n  start: \"2026-11-09T10:00\"\n" +
		"  location: Car park\n  address: Waldweg, 12345 Lindenhain\n"),
	"/sites/demo/events/weekly.yaml": []byte("type: event\ntitle: Weekly\nfields:\n  start: \"2026-11-02T18:00\"\n" +
		"  end: \"2026-11-02T20:00\"\n  repeat: {every: week, count: 4, changes: [{date: \"2026-11-16\", cancelled: true}]}\n" +
		"  venue: [ref:/venues/barn]\n  location: Barn\n"),
	"/sites/demo/media/a.jpg":            []byte("x"),
	"/sites/demo/media/_meta/a.jpg.yaml": []byte("credit: \"Photo: Anna Berg\"\nlicense: CC BY 4.0\n"),
}

// cultureFields are fields of an event as the extension culture adds them, each mapped to schema.org.
const cultureFields = `extend:
  event:
    fields:
      - {name: category, label: Category, type: text, schema: keywords}
      - {name: price, label: Admission, type: text, schema: offers.description}
      - {name: ticket_url, label: Ticket link, type: url, schema: offers.url}
      - {name: sold_out, label: Sold out, type: boolean, schema: offers.availability, schema_values: {"true": "https://schema.org/SoldOut"}}
`

func venueEnv(t *testing.T) *Env {
	t.Helper()
	env := icsEnv(t, "https://example.org", venueFiles, at("2026-10-10T12:00"))
	env.Site.Title = "Kulturkreis"
	src, err := schema.ParseSource("extension culture", []byte(cultureFields))
	if err != nil {
		t.Fatal(err)
	}
	env.tr = &translationState{registry: schema.NewRegistry(schema.Core(), src)}
	return env
}

func loadEvent(t *testing.T, env *Env, contentPath string) map[string]any {
	t.Helper()
	pageModel, err := env.Load(contentPath)
	if err != nil {
		t.Fatal(err)
	}
	var ld map[string]any
	if err := json.Unmarshal([]byte(env.EventLD(pageModel)), &ld); err != nil {
		t.Fatalf("%s: %v", contentPath, err)
	}
	return ld
}

// An event takes the address and the coordinates of its venue page, unless it gives an address of its own.
func TestAnEventTakesTheAddressOfItsVenuePage(t *testing.T) {
	env := venueEnv(t)
	concert, _ := env.Load("/events/concert")
	venue := env.Venue(concert)
	if venue == nil || venue.Name != "Town hall" || venue.Address() != "Markt 1, 12345 Lindenhain" || !venue.HasGeo {
		t.Fatalf("the venue of the concert: %+v", venue)
	}
	if got := env.Address(concert); got != "Markt 1, 12345 Lindenhain" {
		t.Errorf("the address of the venue page: %q", got)
	}
	if !strings.Contains(venue.MapURL(), "mlat=51.9539&mlon=7.993") {
		t.Errorf("the map at the coordinates: %s", venue.MapURL())
	}
	reading, _ := env.Load("/events/reading")
	if got := env.Address(reading); got != "Back door, Markt 1" {
		t.Errorf("an address of its own wins: %q", got)
	}
	hike, _ := env.Load("/events/hike")
	if env.Venue(hike) != nil || env.Address(hike) != "Waldweg, 12345 Lindenhain" {
		t.Errorf("a place without a venue page: %+v %q", env.Venue(hike), env.Address(hike))
	}
	barn, _ := env.Load("/venues/barn")
	if v := env.Venue(barn); v == nil || v.Address() != "Birkhain" || v.HasGeo ||
		v.MapURL() != "https://www.openstreetmap.org/search?query=Birkhain" {
		t.Errorf("a venue page is its own venue; without coordinates the map searches: %+v", v)
	}
	broken, _ := parseModel("type: event\ntitle: X\nfields: {start: \"2026-11-01\", venue: [ref:/venues/none]}\n")
	broken.Path = "/sites/demo/events/x.yaml"
	if env.Venue(broken) != nil || env.Address(broken) != "" {
		t.Error("a venue page that is not there gives nothing")
	}
	notVenue, _ := parseModel("type: event\ntitle: X\nfields: {start: \"2026-11-01\", venue: [ref:/events/hike]}\n")
	notVenue.Path = "/sites/demo/events/y.yaml"
	if env.Venue(notVenue) != nil {
		t.Error("a page of another type is no venue")
	}
}

// The structured data of an event name its venue as a Place with the postal address, the coordinates and the page of
// the venue, and carry what its type maps to schema.org.
func TestTheStructuredDataOfAnEventNameItsVenueAndOffers(t *testing.T) {
	env := venueEnv(t)
	ld := loadEvent(t, env, "/events/concert")
	place, _ := ld["location"].(map[string]any)
	address, _ := place["address"].(map[string]any)
	geo, _ := place["geo"].(map[string]any)
	if place["name"] != "Town hall, small hall" || place["url"] != "https://example.org/venues/hall" ||
		place["sameAs"] != "https://hall.example" || address["@type"] != "PostalAddress" ||
		address["streetAddress"] != "Markt 1" || address["postalCode"] != "12345" ||
		address["addressLocality"] != "Lindenhain" || address["addressRegion"] != "NRW" ||
		address["addressCountry"] != "DE" || geo["latitude"] != 51.9539 || geo["longitude"] != 7.993 {
		t.Errorf("the place: %v", place)
	}
	offers, _ := ld["offers"].(map[string]any)
	if offers["@type"] != "Offer" || offers["url"] != "https://tickets.example/1" || offers["description"] != "€12" ||
		offers["availability"] != "https://schema.org/SoldOut" || ld["keywords"] != "Concert" {
		t.Errorf("what the type maps to schema.org: %v / %v", offers, ld["keywords"])
	}
	if ld["image"] != "https://example.org/media/a.jpg" {
		t.Errorf("the site names the image by its address: %v", ld["image"])
	}
	for _, key := range []string{"organizer", "subEvent", "inLanguage"} {
		if _, ok := ld[key]; ok {
			t.Errorf("%s is for the channels, not for the page", key)
		}
	}
	if place := loadEvent(t, env, "/events/reading")["location"].(map[string]any); place["address"] != "Back door, Markt 1" {
		t.Errorf("an address of its own is a text: %v", place)
	}
	if offers := loadEvent(t, env, "/events/reading")["offers"]; offers != nil {
		t.Errorf("no offers without the fields: %v", offers)
	}
	concert, _ := env.Load("/events/concert")
	concert.Fields["sold_out"] = false
	var again map[string]any
	_ = json.Unmarshal([]byte(env.EventLD(concert)), &again)
	if offers, _ := again["offers"].(map[string]any); offers["availability"] != nil {
		t.Errorf("a value schema_values does not name is left out: %v", offers)
	}
}

// What the plugins hear of an event: every date ahead, the organizer, the language, and the image with its credit and
// rights of use.
func TestDescribeGivesThePluginsMoreThanThePage(t *testing.T) {
	env := venueEnv(t)
	concert, _ := env.Load("/events/concert")
	ld := env.Describe(concert)
	if ld["@context"] != "https://schema.org" || ld["@type"] != "Event" {
		t.Fatalf("an Event: %v", ld)
	}
	image, _ := ld["image"].(map[string]any)
	license, _ := image["license"].(map[string]any)
	if image["@type"] != "ImageObject" || image["url"] != "https://example.org/media/a.jpg" ||
		image["creditText"] != "Photo: Anna Berg" || license["name"] != "CC BY 4.0" {
		t.Errorf("the image with its credit and rights: %v", ld["image"])
	}
	organizer, _ := ld["organizer"].(map[string]any)
	if organizer["name"] != "Kulturkreis" || organizer["url"] != "https://example.org/" {
		t.Errorf("the site organizes it: %v", ld["organizer"])
	}
	weekly, _ := env.Load("/events/weekly")
	ld = env.Describe(weekly)
	subs, _ := ld["subEvent"].([]any)
	if len(subs) != 4 || ld["eventSchedule"] == nil {
		t.Fatalf("every date of the series ahead, with its rule: %v", ld)
	}
	third := subs[2].(map[string]any)
	if third["startDate"] != "2026-11-16T18:00:00+01:00" || third["eventStatus"] != "https://schema.org/EventCancelled" ||
		subs[0].(map[string]any)["endDate"] != "2026-11-02T20:00:00+01:00" {
		t.Errorf("the dates, the cancelled one marked: %v", subs)
	}
	venue, _ := env.Load("/venues/hall")
	if place := env.Describe(venue); place["@type"] != "Place" || place["name"] != "Town hall" ||
		place["address"].(map[string]any)["postalCode"] != "12345" {
		t.Errorf("a venue is a Place: %v", place)
	}
	article, _ := parseModel("type: article\ntitle: News\nmeta: {date: \"2026-10-01\"}\n")
	article.Path = "/sites/demo/news.yaml"
	if ld := env.Describe(article); ld["@type"] != "Article" || ld["headline"] != "News" ||
		ld["publisher"].(map[string]any)["name"] != "Kulturkreis" {
		t.Errorf("an article: %v", ld)
	}
	page, _ := parseModel("type: page\ntitle: About\n")
	if env.Describe(page) != nil {
		t.Error("nothing for a page of another type")
	}
}

// A list of events narrows to those at a venue, and the calendar names the coordinates.
func TestTheEventsAtAVenue(t *testing.T) {
	env := venueEnv(t)
	pg, err := env.Events(map[string]any{"venue": "ref:/venues/hall", "phase": "all"})
	if err != nil || titles(pg) != "Concert,Reading" {
		t.Errorf("the events at the town hall: %q %v", titles(pg), err)
	}
	if pg, _ := env.Events(map[string]any{"venue": "ref:/venues/none"}); len(pg.Items) != 0 {
		t.Errorf("none at a venue that is not there: %q", titles(pg))
	}
	concert, _ := env.Load("/events/concert")
	out, err := (ICalHandler{}).Handle(env, "ics", concert)
	if err != nil {
		t.Fatal(err)
	}
	lines := unfold(t, out.Body)
	if !has(lines, "LOCATION:Town hall\\, small hall\\, Markt 1\\, 12345 Lindenhain") || !has(lines, "GEO:51.953900;7.993000") {
		t.Errorf("the calendar names the address and where it lies: %v", lines)
	}
}

// A field maps only to a path of properties of schema.org.
func TestTheSchemaOfAFieldIsChecked(t *testing.T) {
	src, err := schema.ParseSource("t", []byte("types:\n  x:\n    title: X\n    fields:\n"+
		"      - {name: a, type: text, schema: \"offers url\"}\n      - {name: b, type: text, schema_values: {x: y}}\n"+
		"      - {name: c, type: references, fill: d}\n      - {name: d, type: number}\n"+
		"      - {name: e, type: references, fill: a}\n"))
	if err != nil {
		t.Fatal(err)
	}
	problems := strings.Join(src.Problems(), "\n")
	if !strings.Contains(problems, "schema must name properties") || !strings.Contains(problems, "schema_values without schema") ||
		!strings.Contains(problems, `field "c": fill names a text field`) || strings.Contains(problems, `field "e"`) {
		t.Errorf("problems: %s", problems)
	}
}

// A venue in a folder whose name starts with "_" is a record: the events that name it take its address, its coordinates
// and its name as from a venue page, but it has no address of its own to link to.
func TestAVenueInAFolderStartingWithAnUnderscoreIsARecord(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/_venues/barn.yaml": []byte("type: venue\ntitle: Old barn\nfields:\n  street: Feldweg 2\n" +
			"  postal_code: \"12346\"\n  locality: Birkhain\n  latitude: 51.98\n  longitude: 7.78\n" +
			"  website: https://barn.example\n"),
		"/sites/demo/events/dance.yaml": []byte("type: event\ntitle: Dance\nfields:\n  start: \"2026-11-07T20:00\"\n" +
			"  venue: [ref:/_venues/barn]\n  location: Old barn\n"),
	}
	env := icsEnv(t, "https://example.org", files, at("2026-10-10T12:00"))
	env.SetViewer(func(string, string) bool { return false }, nil) // a visitor who may see no page of an address
	dance, _ := env.Load("/events/dance")
	venue := env.Venue(dance)
	if venue == nil || venue.Address() != "Feldweg 2, 12346 Birkhain" || !venue.HasGeo {
		t.Fatalf("the venue of a record: %+v", venue)
	}
	if !env.Record(venue.Model) || env.Record(dance) {
		t.Error("only the page in the folder with an underscore is a record")
	}
	if got := env.URL(venue.Model); got != "" {
		t.Errorf("a record has no address to link to: %q", got)
	}
	if got := env.URL("ref:/_venues/barn"); got != "" {
		t.Errorf("nor by its reference: %q", got)
	}
	ld := loadEvent(t, env, "/events/dance")
	place, _ := ld["location"].(map[string]any)
	address, _ := place["address"].(map[string]any)
	if address["streetAddress"] != "Feldweg 2" || place["sameAs"] != "https://barn.example" || place["geo"] == nil {
		t.Errorf("the place of a record: %v", place)
	}
	if _, ok := place["url"]; ok {
		t.Errorf("a record names no page of its own: %v", place)
	}
}

// An object with schema gives one thing of schema.org, made of its fields that name a property of it.
func TestAnObjectGivesOneThingOfSchemaOrg(t *testing.T) {
	env := venueEnv(t)
	src, err := schema.ParseSource("extension club", []byte(`types:
  club:
    title: Club
    fields:
      - name: office
        type: object
        schema: address
        fields:
          - {name: street, type: text, schema: streetAddress}
          - {name: town, type: text, schema: addressLocality}
          - {name: hours, type: text}
`))
	if err != nil {
		t.Fatal(err)
	}
	env.tr = &translationState{registry: schema.NewRegistry(schema.Core(), src)}
	ld := map[string]any{}
	env.schemaFields(ld, &model.Model{Type: "club", Fields: map[string]any{
		"office": map[string]any{"street": "12 Linden Road", "town": "Lindenhain", "hours": "Tuesdays"},
	}})
	address, _ := ld["address"].(map[string]any)
	if address["@type"] != "PostalAddress" || address["streetAddress"] != "12 Linden Road" ||
		address["addressLocality"] != "Lindenhain" || len(address) != 3 {
		t.Errorf("the address of the office: %v", ld)
	}
}
