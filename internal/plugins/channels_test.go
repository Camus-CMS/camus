package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/plugin"
)

// What the folders and the page choose: the nearest choice to send or not, the values of the fields of all of them
// that send, the nearer ones first; an empty value takes back the one above.
func TestChannelsTheLevelsChoose(t *testing.T) {
	top := map[string]any{"regiocal": map[string]any{"category": "Concert", "region": "North"}, "tickets": true}
	folder := map[string]any{"tickets": false, "regiocal": map[string]any{"region": nil, "age": 12}}
	page := map[string]any{"regiocal": map[string]any{"category": "Talk", "free": true}, "newsletter": "yes"}
	got := chooseChannels(top, nil, folder, page)
	if len(got) != 1 || !maps.Equal(got["regiocal"], map[string]string{"category": "Talk", "age": "12", "free": "true"}) {
		t.Fatalf("chosen: %v", got)
	}
	// true sends with the values of the folders above
	if got := chooseChannels(top, map[string]any{"regiocal": true}); got["regiocal"]["region"] != "North" {
		t.Fatalf("true: %v", got)
	}
	// false, then true: sent, without the values of the folder that stopped it
	if got := chooseChannels(top, map[string]any{"regiocal": false}, map[string]any{"regiocal": true}); len(got["regiocal"]) != 0 {
		t.Fatalf("false then true: %v", got)
	}
	if got := chooseChannels(); got != nil {
		t.Fatalf("nothing: %v", got)
	}

	levels := []map[string]any{top, nil, folder}
	dirs := []string{"/s/a", "/s/a/b", "/s/a/b/c"}
	if got := InheritedChannel(levels, dirs, "regiocal"); !got.Sent || got.From != "/s/a/b/c" ||
		!maps.Equal(got.Fields, map[string]string{"category": "Concert", "region": "North", "age": "12"}) {
		t.Fatalf("inherited regiocal: %+v", got)
	}
	if got := InheritedChannel(levels, dirs, "tickets"); got.Sent || got.From != "/s/a/b/c" || got.Fields != nil {
		t.Fatalf("inherited tickets: %+v", got)
	}
	if got := InheritedChannel(levels, dirs, "other"); got.Sent || got.From != "" {
		t.Fatalf("inherited other: %+v", got)
	}
	if chain := folderChain("/s", "/s/a/b/p.yaml"); strings.Join(chain, " ") != "/s/a /s/a/b" {
		t.Fatalf("the folders of a page: %v", chain)
	}
	if chain := folderChain("/s", "/s/a/b"); strings.Join(chain, " ") != "/s/a" {
		t.Fatalf("the folders of a folder: %v", chain)
	}
}

// A channel hears of the pages sent to it of the types it takes, but of no event that is over; a page whose values
// changed changed, as its hash says.
func TestTheChannelsOfThePages(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	pages := map[string]livePage{
		"/a": {
			address: "/a", hash: "1", pageType: "event", channels: map[string]map[string]string{"cal": {"c": "x"}},
			ends: now.Add(time.Hour),
		},
		"/b": {address: "/b", hash: "2", pageType: "event"},
		"/c": {address: "/c", hash: "3", pageType: "article", channels: map[string]map[string]string{"cal": {}}},
		"/d": {
			address: "/d", hash: "4", pageType: "event", channels: map[string]map[string]string{"cal": {}},
			ends: now.Add(-time.Hour),
		},
	}
	got := forChannel(pages, "cal", pageSet{"event": true}, now)
	if len(got) != 1 || got["/a"].hash != `1|c="x"` || pages["/a"].hash != "1" {
		t.Fatalf("for the channel: %+v", got)
	}
	pages["/a"].channels["cal"]["c"] = "y"
	if again := forChannel(pages, "cal", nil, now); again["/a"].hash == got["/a"].hash || len(again) != 2 {
		t.Fatalf("after a change: %+v", again)
	}
	if later := forChannel(pages, "cal", nil, now.Add(2*time.Hour)); len(later) != 1 || later["/c"].address == "" {
		t.Fatalf("once the event is over: %+v", later)
	}

	manifest := &plugin.Manifest{Channel: &plugin.Channel{}}
	if !ChannelTakes(manifest, "anything") || ChannelPageTypes(manifest) != nil {
		t.Fatal("a channel without types and subscriptions takes every type")
	}
	manifest.Events = []plugin.Subscription{{Type: plugin.EventPagePublished, PageTypes: []string{"job"}}}
	if !ChannelTakes(manifest, "job") || ChannelTakes(manifest, "event") {
		t.Fatal("a channel takes the types of its subscriptions")
	}
	manifest.Channel.PageTypes = []string{"event", "concert"}
	if !ChannelTakes(manifest, "event") || ChannelTakes(manifest, "job") ||
		strings.Join(ChannelPageTypes(manifest), ",") != "concert,event" {
		t.Fatal("a channel takes the types it names")
	}
	if ChannelTakes(&plugin.Manifest{}, "event") {
		t.Fatal("a plugin that is no channel takes nothing")
	}
}

// A note with a state the protocol knows is kept with it, an unknown state is dropped; the host hears of every note
// that changed, not of one that says the same again.
func TestNotesWithStates(t *testing.T) {
	ctx := context.Background()
	host := &Host{log: quiet}
	var heard []NoteChange
	host.OnNote = func(_ context.Context, change NoteChange) { heard = append(heard, change) }
	plug := &Plugin{Name: "cal", log: quiet, notes: newNotes(resource.NewMem(nil), "cal"), host: host}
	keep := func(note *plugin.Note, forget bool) {
		plug.keepNote(ctx, "demo", "/a", plugin.EventReply{Note: note, Forget: forget},
			NoteChange{Event: plugin.EventPagePublished, By: "ada"})
	}
	keep(&plugin.Note{State: plugin.StateTodo, Text: "by hand"}, false)
	keep(&plugin.Note{State: plugin.StateTodo, Text: "by hand"}, false) // the same again
	keep(&plugin.Note{State: "weird", Text: "odd"}, false)
	if note, _ := plug.NoteOn(ctx, "demo", "/a"); note == nil || note.State != "" || note.Text != "odd" {
		t.Fatalf("the note with an unknown state: %+v", note)
	}
	keep(nil, true)
	if len(heard) != 3 {
		t.Fatalf("heard %d changes: %+v", len(heard), heard)
	}
	first, last := heard[0], heard[2]
	if first.Plugin != "cal" || first.Site != "demo" || first.Address != "/a" || first.Before != nil ||
		first.After.State != plugin.StateTodo || first.By != "ada" || first.Event != plugin.EventPagePublished {
		t.Fatalf("the first change: %+v", first)
	}
	if last.Before == nil || last.Before.Text != "odd" || last.After != nil {
		t.Fatalf("the note forgotten: %+v", last)
	}
	for state, want := range map[string]bool{
		plugin.StateTodo: true, plugin.StateRejected: true, plugin.StateFailed: true, plugin.StateDone: false,
		plugin.StatePending: false, "": false,
	} {
		if plugin.Hint(state) != want {
			t.Errorf("Hint(%q) = %v", state, !want)
		}
	}
}

// A sheet is kept within its limits: at most plugin.MaxSheet entries, each value cut at plugin.MaxSheetValue bytes but
// never in the middle of a character, the longest ones further until the note fits in plugin.MaxNote, and a kind the
// protocol does not know shown as a text. A note forgotten by a person names them.
func TestTheSheetOfANoteIsKeptWithinItsLimits(t *testing.T) {
	ctx := context.Background()
	host := &Host{log: quiet}
	var heard []NoteChange
	host.OnNote = func(_ context.Context, change NoteChange) { heard = append(heard, change) }
	plug := &Plugin{Name: "cal", log: quiet, notes: newNotes(resource.NewMem(nil), "cal"), host: host}
	sheet := make([]plugin.SheetEntry, plugin.MaxSheet+5)
	for i := range sheet {
		sheet[i] = plugin.SheetEntry{Label: "Field", Value: "x"}
	}
	sheet[0] = plugin.SheetEntry{Label: "Text", Value: "a" + strings.Repeat("ü", plugin.MaxSheetValue), Kind: "long"}
	sheet[1] = plugin.SheetEntry{Label: "Odd", Value: "y", Kind: "video"}
	sheet[2] = plugin.SheetEntry{Label: "Image", Value: "https://demo.test/a.jpg", Kind: plugin.SheetFile}
	for i := 3; i < 9; i++ { // together far more than a note may hold
		sheet[i].Value = strings.Repeat("Lorem ipsum ", plugin.MaxSheetValue/12)
	}
	plug.keepNote(ctx, "demo", "/a", plugin.EventReply{Note: &plugin.Note{State: plugin.StateTodo, Sheet: sheet}},
		NoteChange{Event: plugin.EventPagePublished})
	note, _ := plug.NoteOn(ctx, "demo", "/a")
	if note == nil || len(note.Sheet) != plugin.MaxSheet {
		t.Fatalf("the sheet kept: %+v", note)
	}
	if data, _ := json.Marshal(note); len(data) > plugin.MaxNote {
		t.Errorf("the note has %d bytes", len(data))
	}
	for i, entry := range note.Sheet {
		if len(entry.Value) > plugin.MaxSheetValue || !utf8.ValidString(entry.Value) ||
			!strings.HasPrefix(sheet[i].Value, entry.Value) {
			t.Errorf("the value %d: %d bytes, valid %v", i, len(entry.Value), utf8.ValidString(entry.Value))
		}
	}
	if note.Sheet[0].Value == "" || note.Sheet[0].Kind != plugin.SheetLong || note.Sheet[9].Value != "x" {
		t.Errorf("the values kept: %q, %q", note.Sheet[0].Kind, note.Sheet[9].Value)
	}
	if note.Sheet[1].Kind != "" || note.Sheet[2].Kind != plugin.SheetFile ||
		note.Sheet[2].Value != "https://demo.test/a.jpg" {
		t.Errorf("the kinds: %q %+v", note.Sheet[1].Kind, note.Sheet[2])
	}
	if len(sheet[0].Value) <= plugin.MaxSheetValue {
		t.Error("the sheet of the plugin itself was changed")
	}

	plug.ForgetNote(ctx, "demo", "/a", "ada")
	if note, _ := plug.NoteOn(ctx, "demo", "/a"); note != nil {
		t.Fatalf("the note stays: %+v", note)
	}
	if last := heard[len(heard)-1]; last.After != nil || last.User != "ada" {
		t.Fatalf("the note forgotten: %+v", last)
	}
}

// When a page is over: the end of an event, of the last date of a series that ends, in the time zone of the site;
// never for a series without an end, nor for a page that is no event.
func TestWhenAnEventIsOver(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	for name, tc := range map[string]struct {
		fields map[string]any
		want   string
	}{
		"no event":       {map[string]any{"title": "x"}, ""},
		"a day":          {map[string]any{"start": "2026-12-07T20:00"}, "2026-12-07T23:59:59+01:00"},
		"with an end":    {map[string]any{"start": "2026-12-07T20:00", "end": "2026-12-07T22:30"}, "2026-12-07T22:30:00+01:00"},
		"a series":       {map[string]any{"start": "2026-12-07T20:00", "repeat": map[string]any{"every": "week", "count": 3}}, "2026-12-21T23:59:59+01:00"},
		"without an end": {map[string]any{"start": "2026-12-07T20:00", "repeat": map[string]any{"every": "week"}}, ""},
	} {
		got := eventEnd(tc.fields, berlin)
		if (got.IsZero() && tc.want != "") || (!got.IsZero() && got.Format(time.RFC3339) != tc.want) {
			t.Errorf("%s: %v, want %q", name, got, tc.want)
		}
	}
}

// A value of a sheet longer than the form takes is shortened: by the AI service for the note of an event where the
// host has it, else cut at a word; what the plugin gave stays as its value. A text the service shortened stays while
// the value is the same, also through an action, which never asks the service; a new value is shortened anew.
func TestALongValueOfASheetIsShortened(t *testing.T) {
	ctx := context.Background()
	host := &Host{log: quiet}
	var asked []string
	answer := "The orchestra plays."
	host.Write = func(_ context.Context, siteName, address, by, channel string, entry plugin.SheetEntry) (string, error) {
		asked = append(asked, siteName+" "+address+" "+by+" "+channel+" "+strconv.Itoa(entry.Max))
		return answer, nil
	}
	plug := &Plugin{Name: "cal", log: quiet, notes: newNotes(resource.NewMem(nil), "cal"), host: host}
	long := strings.Repeat("The orchestra of the town plays Dvořák and Grieg. ", 4)
	note := func(value string) *plugin.Note {
		return &plugin.Note{State: plugin.StateTodo, Sheet: []plugin.SheetEntry{
			{Label: "Title", Value: "Spring", Max: 80},
			{Label: "Text", Value: value, Max: 40, Text: "from the plugin", TextBy: plugin.TextShortened},
		}}
	}
	event := func(n *plugin.Note) {
		plug.keepNote(ctx, "demo", "/a", plugin.EventReply{Note: n}, NoteChange{Event: plugin.EventPageChanged, By: "ada"})
	}
	kept := func() plugin.SheetEntry {
		t.Helper()
		got, _ := plug.NoteOn(ctx, "demo", "/a")
		if got == nil || got.Sheet[0].Text != "" || got.Sheet[0].TextBy != "" {
			t.Fatalf("the note: %+v", got)
		}
		return got.Sheet[1]
	}

	event(note(long))
	if got := kept(); got.Value != long || got.Text != answer || got.TextBy != plugin.TextShortened ||
		strings.Join(asked, ",") != "demo /a ada cal 40" {
		t.Fatalf("shortened by the service: %+v, asked %v", got, asked)
	}
	event(note(long)) // the same again
	plug.keepNote(ctx, "demo", "/a", plugin.EventReply{Note: note(long)}, NoteChange{User: "bob"})
	if got := kept(); got.Text != answer || len(asked) != 1 {
		t.Fatalf("kept: %+v, asked %v", got, asked)
	}

	changed := long + "New."
	plug.keepNote(ctx, "demo", "/a", plugin.EventReply{Note: note(changed)}, NoteChange{User: "bob"})
	if got := kept(); got.Text != "The orchestra of the town plays Dvořák…" || got.TextBy != plugin.TextCut ||
		len(asked) != 1 {
		t.Fatalf("a new value through an action: %+v, asked %v", got, asked)
	}
	answer = "" // the site does not use the service for its channels
	event(note(changed))
	if got := kept(); got.TextBy != plugin.TextCut || len(asked) != 2 {
		t.Fatalf("without the service: %+v", got)
	}
	host.Write = func(context.Context, string, string, string, string, plugin.SheetEntry) (string, error) {
		return "", errors.New("down")
	}
	event(note(long))
	if got := kept(); got.TextBy != plugin.TextCut || got.Value != long {
		t.Fatalf("the service failed: %+v", got)
	}
	host.Write = nil
	event(note(changed))
	if got := kept(); got.TextBy != plugin.TextCut {
		t.Fatalf("no service at all: %+v", got)
	}
}

// An entry of a sheet that says what to write (Write) gets the text the AI service writes from its value for the note
// of an event, also where the value fits; it stays while the value and the instruction are the same, and is written
// anew for a new instruction. Without the service the value is what to enter.
func TestTheAIServiceWritesWhatAnEntryOfASheetAsksFor(t *testing.T) {
	ctx := context.Background()
	host := &Host{log: quiet}
	var asked []plugin.SheetEntry
	host.Write = func(_ context.Context, _, _, _, _ string, entry plugin.SheetEntry) (string, error) {
		asked = append(asked, entry)
		return "An evening of Dvořák and Grieg, played by the orchestra of the town.", nil
	}
	plug := &Plugin{Name: "cal", log: quiet, notes: newNotes(resource.NewMem(nil), "cal"), host: host}
	note := func(write string) *plugin.Note {
		return &plugin.Note{State: plugin.StateTodo, Sheet: []plugin.SheetEntry{
			{
				Label: "Short text", Value: "The orchestra of the town plays Dvořák and Grieg.", Kind: plugin.SheetLong,
				Max: 50, Write: write,
			},
			{Label: "Image", Value: "https://example.org/a.jpg", Kind: plugin.SheetFile, Write: write},
		}}
	}
	event := func(n *plugin.Note) {
		plug.keepNote(ctx, "demo", "/a", plugin.EventReply{Note: n}, NoteChange{Event: plugin.EventPageChanged, By: "ada"})
	}
	kept := func() []plugin.SheetEntry {
		got, _ := plug.NoteOn(ctx, "demo", "/a")
		return got.Sheet
	}

	event(note("  An inviting text.  "))
	got := kept()
	if got[0].Text != "An evening of Dvořák and Grieg, played by the…" || got[0].TextBy != plugin.TextWritten ||
		got[0].Write != "An inviting text." || got[1].Text != "" || len(asked) != 1 ||
		asked[0].Write != "An inviting text." || asked[0].Value != note("").Sheet[0].Value {
		t.Fatalf("written: %+v, asked %+v", got, asked)
	}
	event(note("An inviting text."))
	plug.keepNote(ctx, "demo", "/a", plugin.EventReply{Note: note("An inviting text.")}, NoteChange{User: "bob"})
	if got := kept(); got[0].TextBy != plugin.TextWritten || len(asked) != 1 {
		t.Fatalf("kept: %+v, asked %d times", got, len(asked))
	}
	event(note("A text for children."))
	if got := kept(); got[0].TextBy != plugin.TextWritten || len(asked) != 2 {
		t.Fatalf("a new instruction: %+v, asked %d times", got, len(asked))
	}
	host.Write = func(context.Context, string, string, string, string, plugin.SheetEntry) (string, error) {
		return "", nil // the site does not use the service for its channels
	}
	event(note("A text for the radio."))
	if got := kept(); got[0].Text != "" || got[0].TextBy != "" {
		t.Fatalf("without the service: %+v", got)
	}
}

// An editor's text for an entry of a sheet goes before the others and stays through the plugin's notes while the
// entry's value is the same; a new value drops it, as does an empty text. A text for an entry that changed meanwhile,
// or one that would make the note too large, is refused.
func TestARevisedTextOfASheetStaysWhileTheValueIsTheSame(t *testing.T) {
	ctx := context.Background()
	var heard []NoteChange
	host := &Host{log: quiet, OnNote: func(_ context.Context, change NoteChange) { heard = append(heard, change) }}
	plug := &Plugin{Name: "cal", log: quiet, notes: newNotes(resource.NewMem(nil), "cal"), host: host}
	note := func(value string) *plugin.Note {
		return &plugin.Note{State: plugin.StateTodo, Sheet: []plugin.SheetEntry{
			{Label: "Title", Value: "Spring"},
			{Label: "Text", Value: value, Kind: plugin.SheetLong, Max: 30},
			{Label: "Image", Value: "https://example.org/a.jpg", Kind: plugin.SheetFile},
		}}
	}
	event := func(n *plugin.Note) {
		plug.keepNote(ctx, "demo", "/a", plugin.EventReply{Note: n}, NoteChange{Event: plugin.EventPageChanged})
	}
	event(note("The orchestra plays."))
	heard = nil

	got, err := plug.Revise(ctx, "demo", "/a", 1, "The orchestra plays.", " The orchestra of the town plays Dvořák. ", "bob")
	if err != nil || got.Sheet[1].Revised != "The orchestra of the town…" || got.Sheet[1].RevisedBy != "bob" ||
		len(heard) != 1 || heard[0].Revised != "Text" || heard[0].User != "bob" || heard[0].Event != "" {
		t.Fatalf("revised: %+v %v, heard %+v", got, err, heard)
	}
	event(note("The orchestra plays."))
	plug.keepNote(ctx, "demo", "/a", plugin.EventReply{Note: note("The orchestra plays.")}, NoteChange{User: "ada"})
	if kept, _ := plug.NoteOn(ctx, "demo", "/a"); kept.Sheet[1].Revised != "The orchestra of the town…" {
		t.Fatalf("through the notes of the plugin: %+v", kept.Sheet[1])
	}
	for name, tc := range map[string]struct {
		index int
		value string
	}{
		"another value": {1, "The orchestra rehearses."},
		"a file":        {2, "https://example.org/a.jpg"},
		"no entry":      {5, ""},
	} {
		if _, err := plug.Revise(ctx, "demo", "/a", tc.index, tc.value, "x", "bob"); !errors.Is(err, ErrSheetChanged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	large := &plugin.Note{}
	for range 4 {
		large.Sheet = append(large.Sheet, plugin.SheetEntry{Label: "Text", Value: strings.Repeat("x", 7000)})
	}
	plug.keepNote(ctx, "demo", "/b", plugin.EventReply{Note: large}, NoteChange{Event: plugin.EventPageChanged})
	if _, err := plug.Revise(ctx, "demo", "/b", 0, large.Sheet[0].Value, strings.Repeat("y", 7000), "bob"); !errors.Is(err, ErrNoteTooLarge) {
		t.Errorf("too large: %v", err)
	}
	if got, err := plug.Revise(ctx, "demo", "/a", 1, "The orchestra plays.", "", "bob"); err != nil ||
		got.Sheet[1].Revised != "" || got.Sheet[1].RevisedBy != "" {
		t.Fatalf("dropped: %+v %v", got, err)
	}
	if _, err := plug.Revise(ctx, "demo", "/a", 1, "The orchestra plays.", "New.", "bob"); err != nil {
		t.Fatal(err)
	}
	event(note("The orchestra rehearses."))
	if kept, _ := plug.NoteOn(ctx, "demo", "/a"); kept.Sheet[1].Revised != "" {
		t.Fatalf("a new value: %+v", kept.Sheet[1])
	}
}
