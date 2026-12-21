package server_test

import (
	"fmt"
	"testing"
	"time"
)

// calendarEntry is an entry of GET /_camus/api/calendar.
type calendarEntry struct {
	Kind      string   `json:"kind"`
	At        string   `json:"at"`
	Day       string   `json:"day"`
	Time      string   `json:"time"`
	Zone      string   `json:"zone"`
	Past      bool     `json:"past"`
	Sites     []string `json:"sites"`
	What      string   `json:"what"`
	Address   string   `json:"address"`
	File      string   `json:"file"`
	Title     string   `json:"title"`
	Published bool     `json:"published"`
	Request   *struct {
		ID    string   `json:"id"`
		State string   `json:"state"`
		By    string   `json:"by"`
		Paths []string `json:"paths"`
	} `json:"request"`
}

// The calendar names what goes off the net at a time and what goes live at a time, by the day and the time in the
// time zone of its site: the times of the live release, those of the working tree that are not published yet, the
// requests with a time; a month, the next things from now on, those of one site.
func TestTheCalendarNamesWhatHappensWhen(t *testing.T) {
	env := newEnv(t)
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	soon := time.Now().In(berlin).AddDate(0, 0, 3).Truncate(time.Minute)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\ntimezone: Europe/Berlin\n")
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A\n"+
		"meta: {offline_at: \""+soon.Format(time.RFC3339)+"\"}\nfields:\n  teaser: Teaser A\n")
	env.write("sites/demo/news/old.yaml", "type: article\ntitle: Winter party\nmeta: {offline_at: \"2020-01-31T12:00\"}\n")
	env.write("sites/demo/fair/index.yaml", "type: page\ntitle: Fair\n")
	env.write("sites/demo/fair/_meta/_folder.yaml", "offline_at: \""+soon.AddDate(0, 0, 2).Format(time.RFC3339)+"\"\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\n"+
		"meta: {offline_at: \""+soon.AddDate(0, 0, 1).Format(time.RFC3339)+"\"}\n")
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "At its time"), asAnna)
	goesLive := soon.Add(2 * time.Hour)
	w := do(editorial, "POST", "/_camus/api/publish",
		`{"sites":["demo"],"message":"at its time","live_at":"`+goesLive.Format(time.RFC3339)+`"}`, asAnna)
	if w.Code != 201 && w.Code != 202 {
		t.Fatalf("schedule: %d %s", w.Code, w.Body)
	}
	var request scheduled
	decodeJSON(t, w, &request)

	calendar := func(query string) []calendarEntry {
		t.Helper()
		w := do(editorial, "GET", "/_camus/api/calendar?"+query, asAnna)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", query, w.Code, w.Body)
		}
		var answer struct{ Entries []calendarEntry }
		decodeJSON(t, w, &answer)
		return answer.Entries
	}
	next := calendar("ahead=10")
	var got []string
	for _, entry := range next {
		got = append(got, entry.Kind+" "+entry.What+" "+entry.Address+" "+entry.Title)
	}
	want := []string{
		"offline page /news/a Article A",
		"live   ",
		"offline page /news/b Article B",
		"offline folder /fair Fair",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("the next things, the earliest first:\n%q\nwant\n%q", got, want)
	}
	first := next[0]
	if first.Day != soon.Format("2006-01-02") || first.Time != soon.Format("15:04") || first.Zone != soon.Format("MST") ||
		first.Past || !first.Published || first.File != "/sites/demo/news/a.yaml" || fmt.Sprint(first.Sites) != "[demo]" {
		t.Errorf("a time of the live release, in the time zone of the site: %+v", first)
	}
	if live := next[1]; live.Request == nil || live.Request.ID != request.ID || live.Request.State != "scheduled" ||
		live.Request.By != "anna" || fmt.Sprint(live.Sites) != "[demo]" || live.Time != goesLive.Format("15:04") {
		t.Errorf("the request with a time: %+v %+v", live, live.Request)
	}
	if next[2].Published {
		t.Errorf("a time of the working tree is not published yet: %+v", next[2])
	}
	if len(calendar("ahead=1")) != 1 {
		t.Error("ahead says how many")
	}

	month := calendar("month=" + soon.Format("2006-01"))
	if len(month) == 0 || month[0].Address != "/news/a" {
		t.Errorf("the month of the first: %+v", month)
	}
	for _, entry := range month {
		if entry.Day[:7] != soon.Format("2006-01") {
			t.Errorf("an entry of another month: %+v", entry)
		}
	}
	if past := calendar("month=2020-01"); len(past) != 1 || past[0].Address != "/news/old" || !past[0].Past ||
		past[0].Day != "2020-01-31" || past[0].Time != "12:00" || past[0].Zone != "CET" {
		t.Errorf("a month that is over shows what went off the net then: %+v", past)
	}
	if other := calendar("site=blog&ahead=10"); len(other) != 0 {
		t.Errorf("another site has nothing ahead: %+v", other)
	}
	for _, query := range []string{"month=12/2026", "ahead=no"} {
		if w := do(editorial, "GET", "/_camus/api/calendar?"+query, asAnna); w.Code != 400 {
			t.Errorf("%s: %d %s", query, w.Code, w.Body)
		}
	}
	if w := do(editorial, "GET", "/_camus/api/calendar?site=nowhere", asAnna); w.Code != 404 {
		t.Errorf("an unknown site: %d %s", w.Code, w.Body)
	}
}
