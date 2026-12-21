package render

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// A site with articles in a folder and one below it, events (one that recurs, one in the past, one off the net) and a
// page for members.
var queryFiles = map[string]string{
	"/index.yaml":      "type: page\ntitle: Home\n",
	"/news/index.yaml": "type: article-list\ntitle: News\nfields: {source: /news}\n",
	"/news/apples.yaml": "type: article\ntitle: Apples\n" +
		"meta: {date: \"2026-10-01\", tags: [Fruit, Garden], author: Ann Lee}\n" +
		"fields: {teaser: Red ones, rating: 4, organic: true, body: \"" + strings.Repeat("Long text. ", 40) + "\"}\n",
	"/news/bananas.yaml": "type: article\ntitle: Bananas\nmeta: {date: \"2026-10-03\", tags: [fruit]}\n" +
		"fields: {teaser: Yellow ones, rating: 2, organic: false}\n",
	"/news/cherries.yaml": "type: article\ntitle: Cherries\nmeta: {date: \"2026-09-20\", tags: [Fruit, Garden]}\n" +
		"fields: {teaser: Sweet ones, rating: 5, venue: [\"ref:/places/hall\"]}\n",
	"/news/archive/dates.yaml": "type: article\ntitle: Dates\nmeta: {date: \"2025-01-05\"}\n",
	"/news/undated.yaml":       "type: article\ntitle: Undated\n",
	"/events/index.yaml":       "type: event-list\ntitle: Events\nfields: {source: /events}\n",
	"/events/talk.yaml": "type: event\ntitle: Talk\n" +
		"fields: {start: \"2026-10-12T19:00\", end: \"2026-10-12T21:00\", location: Hall}\n",
	"/events/fair.yaml": "type: event\ntitle: Fair\nfields: {start: \"2026-09-01\", end: \"2026-09-02\"}\n",
	"/events/choir.yaml": "type: event\ntitle: Choir\nfields:\n  start: \"2026-10-06T18:00\"\n  end: \"2026-10-06T20:00\"\n" +
		"  repeat: {every: week, count: 4, changes: [{date: \"2026-10-20\", cancelled: true}]}\n",
	"/events/gone.yaml":      "type: event\ntitle: Gone\nfields: {start: \"2026-11-01T10:00\"}\n",
	"/members/minutes.yaml":  "type: page\ntitle: Minutes\nmeta: {date: \"2026-10-02\"}\n",
	"/_venues/hall.yaml":     "type: venue\ntitle: Hall\n",
	"/news/_drafts/x.yaml":   "type: article\ntitle: Hidden\n",
	"/news/broken.yaml":      "type: article\ntitle: [unclosed\n",
	"/places/hall/index.yml": "type: page\ntitle: Hall page\n",
}

// queryNow is the time the queries of the tests are asked at.
var queryNow = at("2026-10-10T12:00")

// queryEnv is a render for the query of the pages of a site of the files (below the root of the site), at queryNow,
// for a visitor who may see every page but those of /members; /events/gone is off the net.
func queryEnv(t *testing.T, files map[string]string, src func(map[string][]byte) resource.Driver) *Env {
	t.Helper()
	data := map[string][]byte{}
	for p, content := range files {
		data["/sites/demo"+p] = []byte(content)
	}
	reg, err := site.NewRegistry([]site.Site{{
		Name: "demo", Root: "/sites/demo", Timezone: "Europe/Berlin", Default: true,
	}}, false)
	if err != nil {
		t.Fatal(err)
	}
	var source resource.Driver = resource.NewMem(data)
	if src != nil {
		source = src(data)
	}
	env := &Env{
		Ctx: context.Background(), Source: source, Site: reg.Sites()[0], r: New(nil, nil, nil),
		vol: &volatility{}, viewer: &viewerState{}, search: &searchState{}, tr: &translationState{},
	}
	env.SetRequest(queryNow, "/-/pages.json", 1)
	env.SetViewer(func(publicPath, _ string) bool { return !strings.HasPrefix(publicPath, "/members/") }, nil)
	env.SetOffline(func(publicPath string) time.Time {
		if publicPath == "/events/gone" {
			return at("2026-10-01T00:00")
		}
		return time.Time{}
	})
	return env
}

// answerOf is the answer of a query.
type answerOf struct {
	Items              []answerItem
	Page, Pages, Total int
	Next               string
}

// answerItem is a page in the answer to a query, as answerOf reads it.
type answerItem struct {
	URL, Type, Title, Lang, Start, End string
	MovedFrom                          string `json:"moved_from"`
	Cancelled, Postponed               bool
	Meta, Fields                       map[string]any
}

// ask asks the render the query in the parameters of an address, and returns its answer and the titles it holds.
func ask(t *testing.T, env *Env, params string) (answerOf, string) {
	t.Helper()
	values, err := url.ParseQuery(params)
	if err != nil {
		t.Fatal(err)
	}
	query, err := ParseQuery(values)
	if err != nil {
		t.Fatalf("%s: %v", params, err)
	}
	out, err := env.Query(query, "/-/pages.json")
	if err != nil {
		t.Fatalf("%s: %v", params, err)
	}
	var answer answerOf
	if err := json.Unmarshal(out.Body, &answer); err != nil {
		t.Fatalf("%s: %v\n%s", params, err, out.Body)
	}
	titles := make([]string, 0, len(answer.Items))
	for _, item := range answer.Items {
		titles = append(titles, item.Title)
	}
	return answer, strings.Join(titles, ",")
}

// A query finds the pages of a type below a folder, the newest first and those without a date last, down to any depth
// or to the one asked for, never the page of the folder itself, nor a record, a hidden folder or a broken page.
func TestAQueryFindsThePagesBelowAFolder(t *testing.T) {
	env := queryEnv(t, queryFiles, nil)
	for params, want := range map[string]string{
		"below=/news&type=article":         "Bananas,Apples,Cherries,Dates,Undated",
		"below=/news&type=article&depth=1": "Bananas,Apples,Cherries,Undated",
		"below=/news":                      "Bananas,Apples,Cherries,Dates,Undated",
		"below=/news/":                     "Bananas,Apples,Cherries,Dates,Undated",
		"below=/places":                    "Hall page",
		"type=article-list,page&below=/":   "Hall page,Home,News", // none has a date: by title
		"below=/nowhere":                   "",
	} {
		if _, got := ask(t, env, params); got != want {
			t.Errorf("%s: %s, want %s", params, got, want)
		}
	}
	answer, _ := ask(t, env, "below=/news&type=article&per_page=1")
	item := answer.Items[0]
	if item.URL != "/news/bananas" || item.Type != "article" || item.Lang != "en" || item.Meta["date"] != "2026-10-03" ||
		item.Fields != nil || item.Start != "" {
		t.Errorf("an item: %+v", item)
	}
}

// A query narrows the pages to tags and an author, regardless of case, and to the values of fields: a text, a number,
// a yes or no, a reference by the address of its page, one of several values.
func TestAQueryNarrowsToTagsAuthorAndFields(t *testing.T) {
	env := queryEnv(t, queryFiles, nil)
	for params, want := range map[string]string{
		"tag=fruit":                          "Bananas,Apples,Cherries",
		"tag=FRUIT,garden":                   "Apples,Cherries",
		"tag=fruit&tag=garden":               "Apples,Cherries",
		"author=ann LEE":                     "Apples",
		"field.organic=true":                 "Apples",
		"field.organic=false":                "Bananas",
		"field.rating=5":                     "Cherries",
		"field.rating=4&field.rating=5":      "Apples,Cherries",
		"field.venue=/places/hall":           "Cherries",
		"field.teaser=yellow ONES":           "Bananas",
		"field.teaser=Red ones&tag=garden":   "Apples",
		"field.date=2026-10-01":              "Apples", // the metadata, where the fields have none
		"field.teaser=Red ones&tag=nothing":  "",
		"field.body=" + url.QueryEscape("x"): "",
	} {
		if _, got := ask(t, env, params); got != want {
			t.Errorf("%s: %s, want %s", params, got, want)
		}
	}
}

// A query asks for the pages whose field lies in a range: above or below a number, after or before a time, a date
// alone by its day, or after or before a text in the order of the alphabet; a value of another kind does not compare,
// and the editorial server's switch for the drafts is no error.
func TestAQueryAsksForRangesOfFields(t *testing.T) {
	env := queryEnv(t, queryFiles, nil)
	for params, want := range map[string]string{
		"field.rating.gt=2":                    "Apples,Cherries",
		"field.rating.gte=2&field.rating.lt=5": "Bananas,Apples",
		"field.rating.lte=4":                   "Bananas,Apples",
		"field.rating.gt=3&field.rating=5":     "Cherries",
		"field.date.lt=2026-10-01":             "Cherries,Dates",
		"field.date.lte=2026-10-01":            "Apples,Cherries,Dates",
		"field.date.gte=2026-10-01T12:00":      "Bananas,Apples", // a date alone counts by its day
		"field.start.gt=2026-10-12T18:00":      "Talk",
		"field.start.lt=2026-10-12":            "Choir,Fair",
		"field.teaser.gte=s":                   "Bananas,Cherries",
		"field.rating.gt=abc":                  "",
		"field.teaser.gt=3":                    "",
		"field.rating.gt=2&camus-draft=on":     "Apples,Cherries",
	} {
		if _, got := ask(t, env, params); got != want {
			t.Errorf("%s: %s, want %s", params, got, want)
		}
	}
}

// A query sorts by the title, by a field (what has none comes last) or by the date, and pages: the address of the next
// page keeps the query; a page beyond the last one holds nothing.
func TestAQuerySortsAndPages(t *testing.T) {
	env := queryEnv(t, queryFiles, nil)
	for params, want := range map[string]string{
		"below=/news&sort=title":         "Apples,Bananas,Cherries,Dates,Undated",
		"below=/news&sort=-title":        "Undated,Dates,Cherries,Bananas,Apples",
		"below=/news&sort=-field:rating": "Cherries,Apples,Bananas,Dates,Undated",
		"below=/news&sort=field:rating":  "Bananas,Apples,Cherries,Dates,Undated",
		"below=/news&sort=date":          "Dates,Cherries,Apples,Bananas,Undated",
	} {
		if _, got := ask(t, env, params); got != want {
			t.Errorf("%s: %s, want %s", params, got, want)
		}
	}
	answer, got := ask(t, env, "below=/news&type=article&per_page=2&page=2")
	if got != "Cherries,Dates" || answer.Page != 2 || answer.Pages != 3 || answer.Total != 5 ||
		answer.Next != "/-/pages.json?below=%2Fnews&page=3&per_page=2&type=article" {
		t.Errorf("the second page: %s %+v", got, answer)
	}
	if answer, got = ask(t, env, "below=/news&type=article&per_page=2&page=3"); got != "Undated" || answer.Next != "" {
		t.Errorf("the last page: %s %+v", got, answer)
	}
	if answer, got = ask(t, env, "below=/news&type=article&per_page=2&page=9"); got != "" || answer.Pages != 3 ||
		answer.Total != 5 || answer.Items == nil {
		t.Errorf("beyond the last page: %s %+v", got, answer)
	}
}

// A query delivers the fields it names, or all of them, also those the catalog does not keep (a long text).
func TestAQueryDeliversTheFieldsItNames(t *testing.T) {
	env := queryEnv(t, queryFiles, nil)
	answer, _ := ask(t, env, "below=/news&tag=garden&fields=teaser,body")
	fields := answer.Items[0].Fields
	if len(fields) != 2 || fields["teaser"] != "Red ones" || !strings.HasPrefix(fields["body"].(string), "Long text.") {
		t.Errorf("the fields named: %v", fields)
	}
	if fields := answer.Items[1].Fields; len(fields) != 1 || fields["teaser"] != "Sweet ones" {
		t.Errorf("a page without one of them: %v", fields)
	}
	answer, _ = ask(t, env, "below=/news&tag=garden&fields=*")
	if fields := answer.Items[0].Fields; len(fields) != 4 || fields["rating"] != 4.0 || fields["organic"] != true {
		t.Errorf("every field: %v", fields)
	}
}

// Asked by time, a query takes an event by its dates, each date of a recurring one on its own (a cancelled one too,
// marked), the next first or the latest first, and bounds the answer by the next change; without, each event once, at
// the date that runs now or comes next. A page that is off the net is in no answer.
func TestAQueryAsksEventsByTheirDates(t *testing.T) {
	env := queryEnv(t, queryFiles, nil)
	answer, got := ask(t, env, "type=event&phase=upcoming")
	if got != "Talk,Choir,Choir,Choir" {
		t.Fatalf("upcoming: %s", got)
	}
	talk, cancelled := answer.Items[0], answer.Items[2]
	if talk.Start != "2026-10-12T19:00:00+02:00" || talk.End != "2026-10-12T21:00:00+02:00" || talk.URL != "/events/talk" ||
		answer.Items[1].Start != "2026-10-13T18:00:00+02:00" || answer.Items[1].Cancelled ||
		cancelled.Start != "2026-10-20T18:00:00+02:00" || !cancelled.Cancelled || cancelled.URL != "/events/choir" {
		t.Errorf("the dates: %+v", answer.Items)
	}
	if until := env.ValidUntil(); !until.Equal(at("2026-10-12T19:00")) {
		t.Errorf("valid until %v, want the start of the talk", until)
	}
	answer, got = ask(t, env, "type=event&phase=past")
	if got != "Choir,Fair" || answer.Items[0].Start != "2026-10-06T18:00:00+02:00" ||
		answer.Items[1].Start != "2026-09-01" || answer.Items[1].End != "2026-09-02" {
		t.Errorf("past: %s %+v", got, answer.Items)
	}
	if _, got = ask(t, env, "type=event&from=2026-10-13&to=2026-10-20"); got != "Choir,Choir" {
		t.Errorf("a period: %s", got)
	}
	if answer, got = ask(t, env, "type=event"); got != "Choir,Talk,Fair" ||
		answer.Items[0].Start != "2026-10-13T18:00:00+02:00" {
		t.Errorf("each event once: %s %+v", got, answer.Items)
	}
}

// Asked by time, a page that is no event counts by its date (meta.date), and one without a date drops out.
func TestAQueryAsksOtherPagesByTheirDate(t *testing.T) {
	env := queryEnv(t, queryFiles, nil)
	for params, want := range map[string]string{
		"type=article&from=2026-10-01&to=2026-10-02": "Apples",
		"type=article&from=2026-10-01":               "Bananas,Apples",
		"type=article&phase=past":                    "Bananas,Apples,Cherries,Dates",
		"type=article&phase=upcoming":                "",
	} {
		if _, got := ask(t, env, params); got != want {
			t.Errorf("%s: %s, want %s", params, got, want)
		}
	}
}

// A query names only the pages the one who asks may see; one that a visitor who has not signed in may not see makes the
// answer that of the one who asks.
func TestAQueryKeepsToWhatTheOneWhoAsksMaySee(t *testing.T) {
	env := queryEnv(t, queryFiles, nil)
	if _, got := ask(t, env, "below=/members"); got != "" || env.Private() {
		t.Errorf("a visitor: %s, private %v", got, env.Private())
	}
	member := queryEnv(t, queryFiles, nil)
	member.SetViewer(
		func(string, string) bool { return true },
		func(publicPath, _ string) bool { return !strings.HasPrefix(publicPath, "/members/") },
	)
	if _, got := ask(t, member, "below=/members"); got != "Minutes" || !member.Private() {
		t.Errorf("a member: %s, private %v", got, member.Private())
	}
	if _, got := ask(t, member, "phase=upcoming"); got != "Talk,Choir,Choir,Choir" {
		t.Errorf("off the net for everybody: %s", got)
	}
}

// A query that cannot be answered as it is asked is an error that says what is wrong.
func TestABadQueryIsAnError(t *testing.T) {
	for params, want := range map[string]string{
		"types=article":                      `unknown parameter "types"`,
		"phase=soon":                         "phase is upcoming, past or all",
		"from=tomorrow":                      "from is a day such as 2026-12-31",
		"from=2026-02-01&to=2026-01-01":      "to (2026-01-01) lies before from (2026-02-01)",
		"per_page=500":                       "per_page is a number from 1 to 100",
		"page=0":                             "page is a number from 1 to 10000",
		"below=events":                       "below is a folder of the site",
		"sort=size":                          "sort is date, -date, title",
		"field.a b=1":                        `unknown parameter "field.a b"`,
		"type=a/b":                           `type names "a/b", which is no name`,
		"author=" + strings.Repeat("x", 201): "author is longer than 200 characters",
		"tag=" + strings.Repeat("t,", 21):    "tag names at most 20",
		"field.rating.above=3":               `unknown parameter "field.rating.above"`,
		"field.a.b.gt=3":                     `unknown parameter "field.a.b.gt"`,
		"field.rating.gt=":                   "field.rating.gt needs a number, a date or a text",
		"camus-draft=maybe":                  "camus-draft is on or off",
		"field.a=1&field.b.gt=1&field.c.gt=1&field.d.lt=1&field.e.gt=1&field.f.gt=1&field.g.gt=1&field.h.gt=1&" +
			"field.i.gt=1&field.j.gt=1&field.k.gte=1": "at most 10 fields",
	} {
		values, _ := url.ParseQuery(params)
		_, err := ParseQuery(values)
		if !errors.Is(err, ErrBadQuery) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", params, err, want)
		}
	}
	env := queryEnv(t, queryFiles, nil)
	query, _ := ParseQuery(url.Values{"lang": {"fr"}})
	if _, err := env.Query(query, "/-/pages.json"); !errors.Is(err, ErrBadQuery) {
		t.Errorf("a language the site does not have: %v", err)
	}
}

// A query asks for the pages of one language: the default one, the one asked for, or that of the folder; a folder
// named in another language counts in its version in the language asked for, and a translation shows what it shares
// with its original.
func TestAQueryAsksForThePagesOfOneLanguage(t *testing.T) {
	env, _ := langEnv(t, "/posts/a")
	env.SetRequest(at("2026-10-10T12:00"), "/-/pages.json", 1)
	for params, want := range map[string]string{
		"type=article":                 "A,B",
		"type=article&lang=en":         "A (English)",
		"below=/posts&lang=en":         "A (English)",
		"below=/en/articles":           "A (English)",
		"type=event&lang=en":           "Concert",
		"below=/programm&lang=en":      "Concert",
		"type=event&lang=en&phase=all": "Concert",
	} {
		if _, got := ask(t, env, params); got != want {
			t.Errorf("%s: %s, want %s", params, got, want)
		}
	}
	answer, _ := ask(t, env, "type=event&lang=en")
	if item := answer.Items[0]; item.Lang != "en" || item.URL != "/en/program/concert" ||
		item.Start != "2026-11-01T20:00:00Z" { // the site names no time zone
		t.Errorf("a translation: %+v", item)
	}
}

// countingRelease is a release in memory that counts how often a page is read.
type countingRelease struct {
	*resource.Mem
	reads atomic.Int32
}

func (c *countingRelease) Revision() string { return "r1" }

func (c *countingRelease) Get(ctx context.Context, resourcePath string) (*resource.Resource, error) {
	c.reads.Add(1)
	return c.Mem.Get(ctx, resourcePath)
}

// The pages of a release are read once, by the first query; the next one reads only the fields it delivers.
func TestAQueryReadsAReleaseOnce(t *testing.T) {
	var release *countingRelease
	open := func(files map[string][]byte) resource.Driver {
		release = &countingRelease{Mem: resource.NewMem(files)}
		return release
	}
	first := queryEnv(t, queryFiles, open)
	if _, got := ask(t, first, "below=/news&type=article"); got != "Bananas,Apples,Cherries,Dates,Undated" ||
		release.reads.Load() == 0 {
		t.Fatalf("the first query: %s, %d reads", got, release.reads.Load())
	}
	release.reads.Store(0)
	second := queryEnv(t, queryFiles, nil)
	second.Source, second.r = release, first.r
	if _, got := ask(t, second, "tag=garden"); got != "Apples,Cherries" || release.reads.Load() != 0 {
		t.Errorf("the next query: %s, %d reads", got, release.reads.Load())
	}
	if _, got := ask(t, second, "tag=garden&fields=teaser"); got != "Apples,Cherries" || release.reads.Load() != 2 {
		t.Errorf("with fields: %s, %d reads", got, release.reads.Load())
	}
}

// The JSON of an event overview holds its events as its page shows them, each date of a recurring one on its own, as
// the query of the pages delivers them.
func TestTheJSONOfAnEventOverviewHoldsItsEvents(t *testing.T) {
	env := queryEnv(t, queryFiles, nil)
	page, err := env.load("/events")
	if err != nil {
		t.Fatal(err)
	}
	out, err := APIHandler{}.Handle(env, "api", env.SetPage(page))
	if err != nil {
		t.Fatal(err)
	}
	var overview answerOf
	if err := json.Unmarshal(out.Body, &overview); err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, item := range overview.Items {
		titles = append(titles, item.Title+" "+item.Start)
	}
	if got := strings.Join(titles, ", "); got != "Talk 2026-10-12T19:00:00+02:00, Choir 2026-10-13T18:00:00+02:00, "+
		"Choir 2026-10-20T18:00:00+02:00, Choir 2026-10-27T18:00:00+01:00" || overview.Total != 4 || overview.Pages != 1 {
		t.Errorf("the events of the overview: %s (%+v)", got, overview)
	}
}
