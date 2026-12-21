package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// channelPlugin is a plugin that is a channel for events, a calendar of the region: it keeps what it hears, and notes
// on a page it hears of first that it is to be entered by hand, and on one that changed that it is there.
type channelPlugin struct {
	feed  bool // the live servers serve what is sent to it, and its note has a sheet
	mu    sync.Mutex
	types []string
	pages []plugin.PageEvent
}

func (cp *channelPlugin) heard() ([]string, []plugin.PageEvent) {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	return slices.Clone(cp.types), slices.Clone(cp.pages)
}

func (cp *channelPlugin) serve(t *testing.T) string {
	t.Helper()
	served := &plugin.Plugin{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "regiocal", Version: "1.0.0", Title: "Regional calendar",
			Events: []plugin.Subscription{
				{Type: plugin.EventPagePublished}, {Type: plugin.EventPageChanged}, {Type: plugin.EventPageWithdrawn},
			},
			Channel: &plugin.Channel{
				PageTypes: []string{"event"}, Feed: cp.feed,
				Fields: []plugin.Field{{
					Name: "category", Label: "Category", Type: plugin.FieldSelect, Options: []string{"Concert", "Talk"},
				}},
			},
		},
		OnPage: func(_ context.Context, event plugin.Event, page plugin.PageEvent) (plugin.EventReply, error) {
			cp.mu.Lock()
			defer cp.mu.Unlock()
			cp.types, cp.pages = append(cp.types, event.Type), append(cp.pages, page)
			switch event.Type {
			case plugin.EventPagePublished:
				note := &plugin.Note{
					State: plugin.StateTodo, Text: "Enter it in the form", Link: "https://regiocal.example/form",
				}
				if cp.feed {
					note.Sheet = []plugin.SheetEntry{
						{Label: "Title", Value: page.Page.Title},
						{Label: "Text", Value: "Long", Kind: plugin.SheetLong, Changed: true},
					}
				}
				return plugin.EventReply{Note: note}, nil
			case plugin.EventPageChanged:
				return plugin.EventReply{Note: &plugin.Note{
					State: plugin.StateDone, Text: "Listed", Link: "https://regiocal.example" + page.Page.URL,
				}}, nil
			}
			return plugin.EventReply{Forget: true}, nil
		},
	}
	server := httptest.NewServer(served.Handler(""))
	t.Cleanup(server.Close)
	return server.URL
}

// A plugin that is a channel hears of the pages the editors send to it alone: those of a folder that sends its pages,
// but not one that says it is not sent, nor one of a type the channel does not take, nor an event that is over; with the values of its fields
// (the folder's, the page's own) and what schema.org says of it. A page that is no longer sent is withdrawn for it, one
// whose values changed changed. A note that asks the editors to do something is a hint and a task for whoever
// published, done once the channel notes that the page is there.
func TestAChannelHearsOfThePagesSentToIt(t *testing.T) {
	cp := &channelPlugin{}
	// the concerts come in a year, whenever the test runs: one that is over goes to no channel
	nextYear := time.Now().AddDate(1, 0, 0).Format("2006-01-02")
	concertA := "fields: {start: \"" + nextYear + "T20:00\", location: Small hall, venue: [ref:/venues/hall]}\n"
	concertB := "fields: {start: \"" + nextYear + "T21:00\", location: Church}\n"
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.test\n"+
		"plugins: {regiocal: {}}\n")
	env.write("sites/demo/venues/hall.yaml", "type: venue\ntitle: Town hall\n"+
		"fields: {street: Main Street 1, postal_code: \"12345\", locality: Lindenhain, latitude: 52.1, longitude: 7.9}\n")
	env.write("sites/demo/events/_meta/_folder.yaml", "channels:\n  regiocal: {category: Concert}\n")
	env.write("sites/demo/events/a.yaml", "type: event\ntitle: Concert A\n"+
		concertA)
	env.write("sites/demo/events/b.yaml", "type: event\ntitle: Concert B\nmeta: {channels: {regiocal: false}}\n"+
		concertB)
	env.write("sites/demo/news/a.yaml", "type: article\ntitle: Article A\nmeta: {channels: {regiocal: true}}\n")
	// an event of the folder that is over goes to no channel
	env.write("sites/demo/events/2020/past.yaml", "type: event\ntitle: Concert of the past\n"+
		"fields: {start: \"2020-12-07T20:00\", location: Church}\n")
	env.configure(fmt.Sprintf("plugins: {regiocal: {url: %q, rights: [channel, actions]}}\n"+
		"plugin_data: {dir: %s}\n", cp.serve(t), t.TempDir()))
	ed := env.handler("editorial")
	publish := func() {
		t.Helper()
		if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
			t.Fatalf("publish: %d %s", w.Code, w.Body)
		}
	}

	// The site tells the UI its channels; the editor of a page shows what the folder chooses.
	var sites []struct {
		Name     string
		Channels []string
	}
	decodeJSON(t, do(ed, "GET", "/_camus/api/sites", asEditor), &sites)
	for _, s := range sites {
		if want := map[string]string{"demo": "[regiocal]", "blog": "[]"}[s.Name]; fmt.Sprint(s.Channels) != want {
			t.Errorf("the channels of the site %s: %v", s.Name, s.Channels)
		}
	}
	type channelView struct {
		Name      string
		Takes     bool
		PageTypes []string `json:"page_types"`
		Inherited struct {
			Sent   bool
			From   string
			Fields map[string]string
		}
		Note *plugin.Note
	}
	channelsOf := func(resourcePath string) []channelView {
		t.Helper()
		var got struct{ Channels []channelView }
		decodeJSON(t, do(ed, "GET", "/_camus/api/sites/demo/channels?path="+resourcePath, asEditor), &got)
		return got.Channels
	}
	got := channelsOf("/sites/demo/events/a.yaml")
	if len(got) != 1 || got[0].Name != "regiocal" || !got[0].Takes || !got[0].Inherited.Sent ||
		got[0].Inherited.From != "/sites/demo/events" || got[0].Inherited.Fields["category"] != "Concert" ||
		!slices.Equal(got[0].PageTypes, []string{"event"}) || got[0].Note != nil {
		t.Fatalf("the channels of a page: %+v", got)
	}
	if got := channelsOf("/sites/demo/news/a.yaml"); len(got) != 1 || got[0].Takes || got[0].Inherited.Sent {
		t.Fatalf("the channels of an article: %+v", got)
	}
	if got := channelsOf("/sites/demo/events"); len(got) != 1 || !got[0].Takes || got[0].Inherited.Sent {
		t.Fatalf("the channels of the folder itself: %+v", got)
	}

	// The first release: the event of the folder alone, with the category and its place.
	publish()
	eventually(t, "the event sent", func() bool { types, _ := cp.heard(); return len(types) == 1 })
	time.Sleep(200 * time.Millisecond) // nothing else follows
	types, pages := cp.heard()
	if len(types) != 1 || types[0] != plugin.EventPagePublished || pages[0].Page.URL != "/events/a" ||
		pages[0].Page.Channel["category"] != "Concert" {
		t.Fatalf("heard: %v %+v", types, pages)
	}
	ld := pages[0].Page.JSONLD
	place, _ := ld["location"].(map[string]any)
	address, _ := place["address"].(map[string]any)
	if ld["@type"] != "Event" || ld["name"] != "Concert A" || place["name"] != "Small hall" ||
		address["addressLocality"] != "Lindenhain" || place["geo"] == nil ||
		place["url"] != "https://demo.test/venues/hall" {
		t.Fatalf("what schema.org says of it: %+v", ld)
	}

	// What the channel noted: on the page, a hint, and a task for whoever published.
	eventually(t, "the note on the page", func() bool {
		got := channelsOf("/sites/demo/events/a.yaml")
		return len(got) == 1 && got[0].Note != nil && got[0].Note.State == plugin.StateTodo
	})
	type hint struct {
		Kind, Key, Subject string
		Channel            *struct{ Name, State, Link string }
		Task               *struct{ ID string }
	}
	type hintsAnswer struct {
		Hints []hint
	}
	var hints hintsAnswer
	decodeJSON(t, do(ed, "GET", "/_camus/api/hints?site=demo", asEditor), &hints)
	i := slices.IndexFunc(hints.Hints, func(h hint) bool {
		return h.Kind == "channel"
	})
	if i < 0 || hints.Hints[i].Key != "channel:regiocal" || hints.Hints[i].Subject != "/sites/demo/events/a.yaml" ||
		hints.Hints[i].Channel == nil || hints.Hints[i].Channel.State != plugin.StateTodo ||
		hints.Hints[i].Channel.Link != "https://regiocal.example/form" || hints.Hints[i].Task == nil {
		t.Fatalf("the hints: %+v", hints.Hints)
	}
	type tasksAnswer struct {
		Tasks []struct {
			ID, Title, Subject, Assignee, Hint, State string
		}
	}
	var tasks tasksAnswer
	decodeJSON(t, do(ed, "GET", "/_camus/api/tasks?state=open", asAdmin), &tasks)
	if len(tasks.Tasks) != 1 || tasks.Tasks[0].Title != "Regional calendar: Concert A" ||
		tasks.Tasks[0].Assignee != "root" || tasks.Tasks[0].Hint != "channel:regiocal" ||
		tasks.Tasks[0].Subject != "/sites/demo/events/a.yaml" {
		t.Fatalf("the tasks: %+v", tasks.Tasks)
	}

	// The overview: the page sent, with the values and the note.
	var overview struct {
		Channels []struct{ Name string }
		Pages    []struct {
			Path, Address, Title string
			Channels             map[string]struct {
				Sent   bool
				Fields map[string]string
				Note   *plugin.Note
			}
		}
	}
	decodeJSON(t, do(ed, "GET", "/_camus/api/sites/demo/channels/overview", asEditor), &overview)
	if len(overview.Channels) != 1 || len(overview.Pages) != 1 || overview.Pages[0].Address != "/events/a" ||
		overview.Pages[0].Path != "/sites/demo/events/a.yaml" || overview.Pages[0].Title != "Concert A" ||
		!overview.Pages[0].Channels["regiocal"].Sent ||
		overview.Pages[0].Channels["regiocal"].Fields["category"] != "Concert" ||
		overview.Pages[0].Channels["regiocal"].Note == nil {
		t.Fatalf("the overview: %+v", overview)
	}

	// The folder files its pages under another category, and the second event is sent as well: the first changed, the
	// second is published. The channel notes the first is there: its hint goes, and its task is done.
	env.write("sites/demo/events/_meta/_folder.yaml", "channels:\n  regiocal: {category: Talk}\n")
	env.write("sites/demo/events/b.yaml", "type: event\ntitle: Concert B\n"+
		concertB)
	publish()
	eventually(t, "the events of the second release", func() bool { types, _ := cp.heard(); return len(types) == 3 })
	types, pages = cp.heard()
	if types[1] != plugin.EventPagePublished || pages[1].Page.URL != "/events/b" ||
		pages[1].Page.Channel["category"] != "Talk" || types[2] != plugin.EventPageChanged ||
		pages[2].Page.URL != "/events/a" || pages[2].Page.Channel["category"] != "Talk" {
		t.Fatalf("heard: %v %+v", types[1:], pages[1:])
	}
	eventually(t, "the note that it is there", func() bool {
		got := channelsOf("/sites/demo/events/a.yaml")
		return len(got) == 1 && got[0].Note != nil && got[0].Note.State == plugin.StateDone
	})
	hints = hintsAnswer{}
	decodeJSON(t, do(ed, "GET", "/_camus/api/hints?site=demo", asEditor), &hints)
	for _, h := range hints.Hints {
		if h.Kind == "channel" && h.Subject == "/sites/demo/events/a.yaml" {
			t.Fatalf("the hint stays: %+v", h)
		}
	}
	tasks = tasksAnswer{}
	decodeJSON(t, do(ed, "GET", "/_camus/api/tasks?state=open", asAdmin), &tasks)
	for _, task := range tasks.Tasks {
		if task.Subject == "/sites/demo/events/a.yaml" {
			t.Fatalf("the task of the first event stays open: %+v", tasks.Tasks)
		}
	}

	// The first event is no longer sent: it is withdrawn for the channel, and its note forgotten.
	env.write("sites/demo/events/a.yaml", "type: event\ntitle: Concert A\nmeta: {channels: {regiocal: false}}\n"+
		concertA)
	publish()
	eventually(t, "the event of the third release", func() bool { types, _ := cp.heard(); return len(types) == 4 })
	types, pages = cp.heard()
	if types[3] != plugin.EventPageWithdrawn || pages[3].Page.URL != "/events/a" {
		t.Fatalf("heard: %v %+v", types[3:], pages[3:])
	}
	if _, err := os.Stat(filepath.Join(env.content, "sites/demo/events/a.yaml")); err != nil {
		t.Fatal(err) // the page itself stays
	}

	// Sent again (after the program or the profile of the channel changed, say): every page still sent hears of it
	// once more, as changed, with its note and who asked, so that the channel notes it anew; the first event is no
	// longer sent. Only who publishes the site asks for it.
	if w := do(ed, "POST", "/_camus/api/sites/demo/channels/regiocal/resend", ``, asBen); w.Code != 403 {
		t.Fatalf("resend by an editor who does not publish: %d %s", w.Code, w.Body)
	}
	if w := do(ed, "POST", "/_camus/api/sites/demo/channels/nothing/resend", ``, asAdmin); w.Code != 404 {
		t.Fatalf("resend to no channel: %d %s", w.Code, w.Body)
	}
	if w := do(ed, "POST", "/_camus/api/sites/demo/channels/regiocal/resend", ``, asAdmin); w.Code != 202 {
		t.Fatalf("resend: %d %s", w.Code, w.Body)
	}
	eventually(t, "the page sent again", func() bool { types, _ := cp.heard(); return len(types) == 5 })
	types, pages = cp.heard()
	if types[4] != plugin.EventPageChanged || pages[4].Page.URL != "/events/b" || pages[4].By != "root" ||
		pages[4].Page.Note == nil || pages[4].Page.Note.Text != "Enter it in the form" ||
		pages[4].Page.Channel["category"] != "Talk" {
		t.Fatalf("sent again: %v %+v", types[4:], pages[4:])
	}
	eventually(t, "the note anew", func() bool {
		got := channelsOf("/sites/demo/events/b.yaml")
		return len(got) == 1 && got[0].Note != nil && got[0].Note.Text == "Listed"
	})
}

// The live servers that run a channel with a feed (live: true) serve the pages sent to it, as a calendar and as a list
// of schema.org, with the values of its fields: events to come alone, the next first. The editorial UI tells where,
// and shows the sheet a channel noted. A publisher drops what a channel noted on a page; an editor who does not
// publish may not.
func TestTheLiveServersServeTheFeedOfAChannel(t *testing.T) {
	cp := &channelPlugin{feed: true}
	env := newEnv(t)
	env.write("site-store/demo.yaml", "title: Lindenhain\nhosts: [demo.test]\ndefault: true\n"+
		"base_url: https://demo.test\nplugins: {regiocal: {}}\n")
	env.write("sites/demo/events/_meta/_folder.yaml", "channels:\n  regiocal: {category: Concert}\n")
	env.write("sites/demo/events/a.yaml", "type: event\ntitle: Concert A\n"+
		"fields: {start: \"2030-12-08T20:00\", location: Church}\n")
	env.write("sites/demo/events/b.yaml", "type: event\ntitle: Concert B\nmeta: {channels: {regiocal: {category: Talk}}}\n"+
		"fields: {start: \"2030-12-07T19:30\", location: Town hall}\n")
	env.write("sites/demo/events/c.yaml", "type: event\ntitle: Concert C\nmeta: {channels: {regiocal: false}}\n"+
		"fields: {start: \"2030-12-09T20:00\", location: Church}\n")
	env.write("sites/demo/events/past.yaml", "type: event\ntitle: Concert of the past\n"+
		"fields: {start: \"2020-12-07T20:00\", location: Church}\n")
	env.configure(fmt.Sprintf("plugins: {regiocal: {url: %q, rights: [channel, actions], live: true}}\n"+
		"plugin_data: {dir: %s}\n", cp.serve(t),
		t.TempDir()))
	ed := env.handler("editorial")
	// the server of the test publishes and tells the plugin of the pages, as the one that works does (see publishAll)
	if w := do(ed, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	live := env.handler("live")

	var ics *httptest.ResponseRecorder
	eventually(t, "the calendar of the channel", func() bool {
		ics = do(live, "GET", "/-/channels/regiocal.ics", host("demo.test"))
		return ics.Code == 200
	})
	body := ics.Body.String()
	if !strings.HasPrefix(ics.Header().Get("Content-Type"), "text/calendar") ||
		!strings.Contains(body, "X-WR-CALNAME:Regional calendar · Lindenhain") ||
		strings.Index(body, "SUMMARY:Concert B") > strings.Index(body, "SUMMARY:Concert A") ||
		!strings.Contains(body, "SUMMARY:Concert A") || strings.Contains(body, "Concert C") ||
		strings.Contains(body, "of the past") || ics.Header().Get("Cache-Control") != "public, max-age=300" {
		t.Fatalf("the calendar: %v\n%s", ics.Header(), body)
	}

	w := do(live, "GET", "/-/channels/regiocal.jsonld", host("demo.test"))
	var list struct {
		Type     string `json:"@type"`
		Name     string
		Elements []struct {
			Position int
			URL      string
			Item     map[string]any
			Channel  map[string]string `json:"camus:channel"`
		} `json:"itemListElement"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != 200 ||
		w.Header().Get("Content-Type") != "application/ld+json; charset=utf-8" ||
		w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("the list: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if list.Type != "ItemList" || len(list.Elements) != 2 || list.Elements[0].URL != "https://demo.test/events/b" ||
		list.Elements[0].Position != 1 || list.Elements[0].Item["name"] != "Concert B" ||
		list.Elements[0].Item["@type"] != "Event" || list.Elements[0].Channel["category"] != "Talk" ||
		list.Elements[1].Channel["category"] != "Concert" {
		t.Fatalf("the list: %s", w.Body)
	}

	for _, target := range []struct{ method, path, host string }{
		{"GET", "/-/channels/regiocal.ics", "blog.test"}, // a site that does not use it
		{"GET", "/-/channels/other.ics", "demo.test"},
		{"GET", "/-/channels/regiocal.xml", "demo.test"},
		{"GET", "/-/channels/regiocal", "demo.test"},
	} {
		if w := do(live, target.method, target.path, host(target.host)); w.Code != 404 {
			t.Errorf("%s %s on %s: %d", target.method, target.path, target.host, w.Code)
		}
	}
	if w := do(live, "POST", "/-/channels/regiocal.ics", host("demo.test")); w.Code != 405 {
		t.Errorf("POST: %d", w.Code)
	}

	// The editorial UI: where the feed is, and the sheet of the note.
	var got struct {
		Channels []struct {
			Name string
			Feed *struct {
				ICS, JSONLD string
				Live        bool
			}
			Note *plugin.Note
		}
	}
	eventually(t, "the note with its sheet", func() bool {
		got.Channels = nil
		decodeJSON(t, do(ed, "GET", "/_camus/api/sites/demo/channels?path=/sites/demo/events/a.yaml", asEditor), &got)
		return len(got.Channels) == 1 && got.Channels[0].Note != nil
	})
	feed := got.Channels[0].Feed
	if feed == nil || feed.ICS != "https://demo.test/-/channels/regiocal.ics" ||
		feed.JSONLD != "https://demo.test/-/channels/regiocal.jsonld" || !feed.Live {
		t.Fatalf("the feed: %+v", feed)
	}
	sheet := got.Channels[0].Note.Sheet
	if len(sheet) != 2 || sheet[0].Value != "Concert A" || sheet[1].Kind != plugin.SheetLong || !sheet[1].Changed {
		t.Fatalf("the sheet: %+v", sheet)
	}

	// Dropping the note: a publisher may, an editor who does not publish may not.
	drop := "/_camus/api/sites/demo/channels/regiocal/notes?address=/events/a"
	if w := do(ed, "DELETE", drop, asBen); w.Code != 403 {
		t.Errorf("an editor who does not publish drops the note: %d %s", w.Code, w.Body)
	}
	if w := do(ed, "DELETE", "/_camus/api/sites/demo/channels/other/notes?address=/events/a", asEditor); w.Code != 404 {
		t.Errorf("the note of a channel the site does not have: %d", w.Code)
	}
	if w := do(ed, "DELETE", drop, asEditor); w.Code != 204 {
		t.Fatalf("a publisher drops the note: %d %s", w.Code, w.Body)
	}
	got.Channels = nil
	decodeJSON(t, do(ed, "GET", "/_camus/api/sites/demo/channels?path=/sites/demo/events/a.yaml", asEditor), &got)
	if len(got.Channels) != 1 || got.Channels[0].Note != nil {
		t.Fatalf("the note stays: %+v", got.Channels)
	}
	if w := do(ed, "DELETE", drop, asEditor); w.Code != 404 {
		t.Errorf("a note that is no more: %d", w.Code)
	}
	// one editorial server works: the plugin heard of the page once
	types, pages := cp.heard()
	var heard []string
	for i, page := range pages {
		if page.Page.URL == "/events/a" {
			heard = append(heard, types[i])
		}
	}
	if len(heard) != 1 {
		t.Errorf("the plugin heard of /events/a %d times: %v", len(heard), heard)
	}
}
