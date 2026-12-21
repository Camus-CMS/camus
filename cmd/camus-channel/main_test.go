package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// An event as Camus sends it to a channel: its page, what schema.org says of it, and the values of the channel.
func concert() plugin.PageEvent {
	return plugin.PageEvent{
		Site: plugin.Site{Name: "demo", Title: "Lindenhain", BaseURL: "https://lindenhain.example"},
		Page: plugin.Page{
			URL: "/events/spring", Link: "https://lindenhain.example/events/spring", Type: "event",
			Title: "Spring concert", Live: true,
			JSONLD: map[string]any{
				"@type": "Event", "name": "Spring concert", "startDate": "2026-05-09T20:00:00+02:00",
				"endDate": "2026-05-09T22:30:00+02:00",
				"description": "The town orchestra plays **Dvořák** and [Grieg](https://grieg.example). " +
					strings.Repeat("Long words go on. ", 20),
				"location": map[string]any{"@type": "Place", "name": "Town hall", "address": map[string]any{
					"streetAddress": "Am Park 12", "postalCode": "12345", "addressLocality": "Lindenhain",
				}},
				"image": map[string]any{"contentUrl": "https://lindenhain.example/media/orchestra.jpg"},
			},
			Channel: map[string]string{"category": "Konzert"},
		},
	}
}

const formProfile = `
kind: form
title: Radio tips
form: https://radio.example/tips
fields:
  - {name: category, label: Category, type: select, options: [Konzert, Markt]}
sheet:
  - {label: Title, value: "{{.LD.name}}", required: true, max: 10}
  - {label: Date, value: '{{date "02.01.2006" .LD.startDate}}', required: true}
  - {label: Start, value: '{{date "15:04" .LD.startDate}}'}
  - {label: Postal code, value: '{{get .LD "location.address.postalCode"}}', required: true}
  - {label: Region, value: '{{get .LD "location.address.addressRegion"}}'}
  - {label: Category, value: "{{.Channel.category}}", map: {Konzert: Musik}, choices: [Musik, Theater]}
  - {label: Text, value: "{{plain .LD.description}}", kind: long, max: 60, write: An inviting text}
  - {label: Image, value: '{{get .LD "image.contentUrl"}}', kind: file}
  - {label: Missing, value: "{{.LD.nothing}}"}
`

func mustProfile(t *testing.T, text string) *Profile {
	t.Helper()
	profile, err := ParseProfile([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

// A profile is checked when the plugin starts: what it lacks, what it names wrong, a key it does not know.
func TestAProfileIsChecked(t *testing.T) {
	for name, text := range map[string]string{
		"no title":       "kind: feed\n",
		"no kind":        "title: X\n",
		"no form":        "kind: form\ntitle: X\nsheet: [{label: A, value: x}]\n",
		"http form":      "kind: form\ntitle: X\nform: http://x.example\nsheet: [{label: A, value: x}]\n",
		"no sheet":       "kind: form\ntitle: X\nform: https://x.example\n",
		"bad template":   "kind: form\ntitle: X\nform: https://x.example\nsheet: [{label: A, value: '{{.LD.'}]\n",
		"bad kind":       "kind: form\ntitle: X\nform: https://x.example\nsheet: [{label: A, value: x, kind: big}]\n",
		"no label":       "kind: form\ntitle: X\nform: https://x.example\nsheet: [{value: x}]\n",
		"no url":         "kind: webhook\ntitle: X\n",
		"unknown key":    "kind: feed\ntitle: X\ncolr: red\n",
		"field twice":    "kind: feed\ntitle: X\nfields: [{name: a, label: A}, {name: a, label: B}]\n",
		"select without": "kind: feed\ntitle: X\nfields: [{name: a, label: A, type: select}]\n",
		"capital name":   "kind: feed\ntitle: X\nfields: [{name: Category, label: A}]\n",
		"setting twice":  "kind: feed\ntitle: X\nsettings: [{name: email, label: A}, {name: email, label: B}]\n",
		"setting type":   "kind: feed\ntitle: X\nsettings: [{name: email, label: A, type: email}]\n",
	} {
		if _, err := ParseProfile([]byte(text)); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	profile := mustProfile(t, "kind: feed\ntitle: City calendar\n")
	if profile.ID != "channel" || strings.Join(profile.PageTypes, ",") != "event" {
		t.Fatalf("the defaults: %+v", profile)
	}
	manifest := newManifest(profile)
	if !manifest.Channel.Feed || len(manifest.Actions) != 0 || manifest.Channel.PageTypes[0] != "event" ||
		len(manifest.Settings) != 0 {
		t.Fatalf("the manifest of a feed: %+v", manifest)
	}
	// settings a site sets once, which the templates of a sheet read
	profile = mustProfile(t, "kind: form\ntitle: X\nform: https://x.example\n"+
		"settings: [{name: contact_email, label: E-mail of the contact, required: true}]\n"+
		"fields: [{name: types, label: Types, suggest: The types of the event}]\n"+
		"sheet: [{label: E-mail, value: '{{.Site.Settings.contact_email}}', required: true}]\n")
	manifest = newManifest(profile)
	if len(manifest.Settings) != 1 || manifest.Settings[0].Name != "contact_email" || !manifest.Settings[0].Required {
		t.Fatalf("the settings of the manifest: %+v", manifest.Settings)
	}
	if fields := manifest.Channel.Fields; len(fields) != 1 || fields[0].Suggest != "The types of the event" {
		t.Fatalf("what the AI service is to suggest: %+v", fields)
	}
	sheet, missing := profile.buildSheet(sheetData{Site: plugin.Site{Settings: map[string]string{
		"contact_email": "events@example.org",
	}}})
	if missing || sheet[0].Value != "events@example.org" {
		t.Fatalf("a setting in the sheet: %+v", sheet)
	}
	if _, missing := profile.buildSheet(sheetData{}); !missing {
		t.Fatal("a site without the setting")
	}
	// the examples of docs/PLUGINS.md
	files, _ := filepath.Glob("examples/*.yaml")
	if len(files) != 4 {
		t.Fatalf("the examples: %v", files)
	}
	for _, file := range files {
		if _, err := LoadProfile(file); err != nil {
			t.Errorf("%s: %v", file, err)
		}
	}
}

// The example of a regional calendar takes the address of a venue in its parts, or as a text it splits.
func TestTheRegionalCalendarSplitsAnAddressWrittenAsAText(t *testing.T) {
	profile, err := LoadProfile("examples/regional-form.yaml")
	if err != nil {
		t.Fatal(err)
	}
	address := func(sheet []plugin.SheetEntry) (out []string) {
		for _, entry := range sheet {
			if entry.Label == "Street" || entry.Label == "Postal code" || entry.Label == "City" {
				out = append(out, entry.Value+"|"+entry.Problem)
			}
		}
		return out
	}
	for _, venue := range []struct {
		address any
		want    []string
	}{
		{"Annenplatz 1, 12345 Lindenhain", []string{"Annenplatz 1|", "12345|", "Lindenhain|"}},
		{"Kulturhaus, Mühlenweg 3, 1234 Lindenhain", []string{"Kulturhaus, Mühlenweg 3|", "1234|", "Lindenhain|"}},
		{"Lindenhain", []string{"|", "|" + probMissing, "|" + probMissing}},
		{
			map[string]any{"streetAddress": "Annenplatz 1", "postalCode": "12345", "addressLocality": "Lindenhain"},
			[]string{"Annenplatz 1|", "12345|", "Lindenhain|"},
		},
	} {
		ld := map[string]any{"location": map[string]any{"name": "St.-Annen-Kirche", "address": venue.address}}
		sheet, _ := profile.buildSheet(sheetData{LD: ld, Channel: map[string]string{}})
		if got := address(sheet); !slices.Equal(got, venue.want) {
			t.Errorf("%v: %q, want %q", venue.address, got, venue.want)
		}
	}
}

// The sheet of an event: each field of the form with its value as the form wants it, the most characters it takes,
// and what is wrong with it.
func TestTheSheetOfAnEvent(t *testing.T) {
	profile := mustProfile(t, formProfile)
	event := concert()
	sheet, missing := profile.buildSheet(sheetData{
		Page: event.Page, LD: event.Page.JSONLD, Channel: event.Page.Channel, Site: event.Site,
	})
	if missing || len(sheet) != 9 {
		t.Fatalf("the sheet: missing %v, %+v", missing, sheet)
	}
	text := "The town orchestra plays Dvořák and Grieg. " + strings.TrimSpace(strings.Repeat("Long words go on. ", 20))
	want := []struct {
		value, problem, kind string
		limit                int
	}{
		{"Spring concert", "", "", 10}, // longer than the form takes: Camus shortens it
		{"09.05.2026", "", "", 0},
		{"20:00", "", "", 0},
		{"12345", "", "", 0},
		{"", "", "", 0},
		{"Musik", "", "", 0},
		{text, "", plugin.SheetLong, 60},
		{"https://lindenhain.example/media/orchestra.jpg", "", plugin.SheetFile, 0},
		{"", "", "", 0},
	}
	for i, w := range want {
		if got := sheet[i]; got.Value != w.value || got.Problem != w.problem || got.Kind != w.kind ||
			got.Max != w.limit {
			t.Errorf("%s: %+v, want %+v", got.Label, got, w)
		}
	}
	if sheet[6].Write != "An inviting text" || sheet[0].Write != "" {
		t.Errorf("what the AI service is to write: %+v", sheet)
	}
	// a category the form does not offer, and a field the form needs without a value
	event.Page.Channel["category"] = "Markt"
	delete(event.Page.JSONLD["location"].(map[string]any)["address"].(map[string]any), "postalCode")
	sheet, missing = profile.buildSheet(sheetData{Page: event.Page, LD: event.Page.JSONLD, Channel: event.Page.Channel})
	if !missing || sheet[3].Problem != probMissing || sheet[5].Problem != probNotFound || sheet[5].Value != "Markt" {
		t.Fatalf("missing %v: %+v", missing, sheet)
	}
}

// A page sent to a form is to be entered; once entered it is there, a change of what the form holds asks again with
// the fields that changed, a change of something else does not; a page withdrawn after it was entered is to be taken
// out there, one never entered is forgotten.
func TestAFormFromEnteringToTakingOut(t *testing.T) {
	ctx := context.Background()
	profile := mustProfile(t, formProfile)
	served, err := newPlugin(profile, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	published := plugin.Event{Type: plugin.EventPagePublished, ID: "1"}
	event := concert()
	reply, err := served.OnPage(ctx, published, event)
	if err != nil || reply.Note == nil || reply.Note.State != plugin.StateTodo || reply.Note.Text != noteEnter ||
		reply.Note.Link != "https://radio.example/tips" || len(reply.Note.Sheet) != 9 {
		t.Fatalf("published: %+v, %v", reply.Note, err)
	}
	// the actions that fit as it stands: to enter, it may be marked as entered, not yet as taken out
	actions := func(note *plugin.Note) string { return strings.Join(note.Actions, ",") }
	if got := actions(reply.Note); got != actionEntered {
		t.Fatalf("the actions of a page to enter: %q", got)
	}

	// Entered: the note keeps what was entered
	page := event.Page
	page.Note = reply.Note
	result, err := served.Actions["entered"](ctx, plugin.ActionRequest{Page: &page})
	if err != nil || result.Message != msgEntered || result.Note.State != plugin.StateDone ||
		result.Note.Data["entered"] == "" || result.Note.Text != noteEntered || actions(result.Note) != actionTakenOut {
		t.Fatalf("entered: %+v, %v", result, err)
	}
	event.Page.Note = result.Note

	// a change the form does not hold: still there
	event.Page.Title = "Spring concert (new title, same name)"
	if reply, _ = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageChanged}, event); reply.Note.State != plugin.StateDone {
		t.Fatalf("a change of nothing it holds: %+v", reply.Note)
	}
	// a new time: to enter again, the fields of the time marked
	event.Page.JSONLD["startDate"] = "2026-05-09T19:30:00+02:00"
	reply, _ = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageChanged}, event)
	if reply.Note.State != plugin.StateTodo || reply.Note.Text != noteChanged || reply.Note.Data["entered"] == "" ||
		actions(reply.Note) != actionEntered+","+actionTakenOut {
		t.Fatalf("a new time: %+v", reply.Note)
	}
	var changed []string
	for _, entry := range reply.Note.Sheet {
		if entry.Changed {
			changed = append(changed, entry.Label)
		}
	}
	if strings.Join(changed, ",") != "Start" {
		t.Fatalf("changed: %v", changed)
	}

	// withdrawn after it was entered: to take out there; never entered: forgotten
	reply, _ = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageWithdrawn}, event)
	if reply.Note == nil || reply.Note.State != plugin.StateTodo || reply.Note.Text != noteGone ||
		len(reply.Note.Sheet) != 0 || actions(reply.Note) != actionTakenOut {
		t.Fatalf("withdrawn: %+v", reply)
	}
	event.Page.Note = nil
	if reply, _ = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageWithdrawn}, event); !reply.Forget {
		t.Fatalf("withdrawn, never entered: %+v", reply)
	}
	if result, _ = served.Actions["taken-out"](ctx, plugin.ActionRequest{Page: &page}); !result.Forget {
		t.Fatalf("taken out: %+v", result)
	}

	// a page that is not live is entered once it is
	page.Live = false
	if result, _ = served.Actions["entered"](ctx, plugin.ActionRequest{Page: &page}); result.Message != msgNotLive {
		t.Fatalf("not live: %+v", result)
	}
	manifest := newManifest(profile)
	if len(manifest.Actions) != 2 || !manifest.Actions[0].ByNote || !manifest.Actions[1].ByNote ||
		manifest.Translations["de"][noteEnter] != "Im Formular eintragen" ||
		manifest.Translations["de"][labelEntered] != "Als eingetragen markieren" {
		t.Fatalf("the manifest of a form: %+v", manifest)
	}
	// something the form needs is missing: nothing to mark as entered, but what was entered may be taken out
	if note := (&form{profile: profile}).noteOf(nil, true, ""); note.State != plugin.StateFailed || len(note.Actions) != 0 {
		t.Fatalf("missing, never entered: %+v", note)
	}
	if note := (&form{profile: profile}).noteOf(nil, true, "ab"); actions(note) != actionTakenOut {
		t.Fatalf("missing, entered: %+v", note)
	}
}

// A webhook gets each page as JSON, signed and with its token; what it answers is noted.
func TestAWebhook(t *testing.T) {
	ctx := context.Background()
	type heard struct {
		header http.Header
		body   delivery
	}
	var got []heard
	status, answer := http.StatusOK, `{"state":"pending","message":"Waits for review","url":"https://portal.example/e/1"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if err := Verify("s3cret", r.Header.Get("X-Camus-Signature"), raw, time.Now(), 5*time.Minute); err != nil {
			t.Errorf("the signature: %v", err)
		}
		var body delivery
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Error(err)
		}
		got = append(got, heard{r.Header.Clone(), body})
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer server.Close()
	profile := mustProfile(t, "kind: webhook\ntitle: Portal\nurl: "+server.URL+"\nsecret_env: SECRET\ntoken_env: TOKEN\n")
	env := map[string]string{"SECRET": "s3cret", "TOKEN": "t0ken"}
	if _, err := newPlugin(profile, func(string) string { return "" }); err == nil {
		t.Fatal("a webhook without its secret starts")
	}
	served, err := newPlugin(profile, func(name string) string { return env[name] })
	if err != nil {
		t.Fatal(err)
	}
	reply, err := served.OnPage(ctx, plugin.Event{Type: plugin.EventPagePublished, ID: "ev-1"}, concert())
	if err != nil || reply.Note.State != plugin.StatePending || reply.Note.Text != "Waits for review" ||
		reply.Note.Link != "https://portal.example/e/1" {
		t.Fatalf("published: %+v, %v", reply.Note, err)
	}
	first := got[0]
	if first.header.Get("X-Camus-Event") != "published" || first.header.Get("X-Camus-Delivery") != "ev-1" ||
		first.header.Get("Authorization") != "Bearer t0ken" || first.body.Page.URL != "/events/spring" ||
		first.body.Channel["category"] != "Konzert" || first.body.JSONLD["name"] != "Spring concert" ||
		first.body.Site.Name != "demo" {
		t.Fatalf("what the webhook heard: %+v", first)
	}

	status, answer = http.StatusUnprocessableEntity, `{"message":"The date lies in the past"}`
	if reply, _ = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageChanged}, concert()); reply.Note.State !=
		plugin.StateRejected || reply.Note.Text != "The date lies in the past" {
		t.Fatalf("refused: %+v", reply.Note)
	}
	status, answer = http.StatusNotFound, ``
	if reply, _ = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageChanged}, concert()); reply.Note.State !=
		plugin.StateFailed || reply.Note.Text != "HTTP 404" {
		t.Fatalf("not found: %+v", reply.Note)
	}
	status = http.StatusServiceUnavailable
	if _, err = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageChanged}, concert()); err == nil ||
		plugin.IsPermanent(err) {
		t.Fatalf("unavailable: %v", err)
	}
	status, answer = http.StatusNoContent, ``
	if reply, _ = served.OnPage(ctx, plugin.Event{Type: plugin.EventPageWithdrawn}, concert()); !reply.Forget {
		t.Fatalf("withdrawn: %+v", reply)
	}
	if got[len(got)-1].header.Get("X-Camus-Event") != "withdrawn" {
		t.Fatal("the webhook heard of the withdrawal as another event")
	}

	// a signature that is old, or of another body, is refused
	sig := Sign("s3cret", time.Now().Add(-time.Hour), []byte("{}"))
	if Verify("s3cret", sig, []byte("{}"), time.Now(), 5*time.Minute) == nil {
		t.Fatal("an old signature counts")
	}
	if Verify("s3cret", Sign("s3cret", time.Now(), []byte("{}")), []byte("{ }"), time.Now(), time.Minute) == nil {
		t.Fatal("the signature of another body counts")
	}
}

// A feed notes the pages in it, and forgets those that left it.
func TestAFeed(t *testing.T) {
	served, err := newPlugin(mustProfile(t, "kind: feed\ntitle: City calendar\n"), os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	reply, _ := served.OnPage(context.Background(), plugin.Event{Type: plugin.EventPagePublished}, concert())
	if reply.Note.State != plugin.StateDone || reply.Note.Text != noteInFeed {
		t.Fatalf("published: %+v", reply.Note)
	}
	if reply, _ = served.OnPage(context.Background(), plugin.Event{Type: plugin.EventPageWithdrawn}, concert()); !reply.Forget {
		t.Fatalf("withdrawn: %+v", reply)
	}
}

// The functions of the templates.
func TestTheFunctionsOfASheet(t *testing.T) {
	if got := plainText("# Head\n\n> **Bold** and _em_ with ![a picture](x.jpg) and [a link](y)\n\n\n\nEnd"); got !=
		"Head\n\nBold and em with a picture and a link\n\nEnd" {
		t.Errorf("plain: %q", got)
	}
	if got := plainText("A ==marked== m^2^ of H~2~O, ~~gone~~\\\nnext line"); got != "A marked m2 of H2O, gone\nnext line" {
		t.Errorf("plain, the notation of Camus: %q", got)
	}
	styled := "Lead [in color]{.accent} and [a link](ref:/x){.accent target=_blank} {#top .lead}\n\nNext {.note}"
	if got := plainText(styled); got != "Lead in color and a link\n\nNext" {
		t.Errorf("styles: %q", got)
	}
	if got := plainText("Prices:\n\n| Ticket | **Price** |\n|---|--:|\n| Adult | 12 € |\n| a \\| b | [c](d) |"); got !=
		"Prices:\n\nTicket · Price\nAdult · 12 €\na | b · c" {
		t.Errorf("plainText of a table = %q", got)
	}
	if got := cut("one two three four", 9); got != "one two…" {
		t.Errorf("cut: %q", got)
	}
	if got := cut("onetwothreefour", 6); got != "onetw…" {
		t.Errorf("cut a long word: %q", got)
	}
	if got := formatDate("02.01.2006", "2026-12-24"); got != "24.12.2026" {
		t.Errorf("date of a day: %q", got)
	}
	if got := formatDate("15:04", "tomorrow"); got != "tomorrow" {
		t.Errorf("no date: %q", got)
	}
	if got := join(" / ", []any{"a", 1, nil, "c"}); got != "a / 1 / c" {
		t.Errorf("join: %q", got)
	}
	if got := getPath(map[string]any{"a": map[string]any{"b": 2.5}}, "a.b"); got != "2.5" {
		t.Errorf("get: %q", got)
	}
	if got := defaultOf("free", " "); got != "free" {
		t.Errorf("default: %v", got)
	}
	for _, tc := range []struct{ expr, value, want string }{
		{`\b\d{5}\b`, "Am Stadtpark 1, 12345 Lindenhain", "12345"},
		{`\d{5}\s+([^,]+)`, "Am Stadtpark 1, 12345 Lindenhain", "Lindenhain"},
		{`\d{5}`, "Am Stadtpark 1", ""},
	} {
		if got, err := match(tc.expr, tc.value); err != nil || got != tc.want {
			t.Errorf("match %s %q: %q %v", tc.expr, tc.value, got, err)
		}
	}
	if got, _ := replace(`\s*\d+\s*[a-z]?$`, "", "Hauptstraße 12a"); got != "Hauptstraße" {
		t.Errorf("replace: %q", got)
	}
	if got, _ := replace(`^(\w+) (\w+)$`, "$2, $1", "Ada Lovelace"); got != "Lovelace, Ada" {
		t.Errorf("replace with a group: %q", got)
	}
	if _, err := match(`(`, "x"); err == nil {
		t.Error("a regular expression that is none")
	}
	// one that is none makes a value that could not be made
	profile := mustProfile(t, "kind: form\ntitle: X\nform: https://x.example\nsheet: [{label: A, value: '{{match \"(\" .Page.Title}}'}]\n")
	if sheet, _ := profile.buildSheet(sheetData{}); sheet[0].Problem != probBroken {
		t.Errorf("a broken regular expression: %+v", sheet)
	}
}
