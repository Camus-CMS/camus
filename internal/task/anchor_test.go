package task

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestACommentOnAPassageIsATaskWithAnAnchor(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		anchor := &Anchor{Field: "fields.body", Quote: "starts at eight", Before: "The concert ", After: " in the hall."}
		created, err := store.Create(ctx, "anna", Change{
			Text:    ptr("Is it not half past seven?\nThe poster says so."),
			Subject: ptr("/sites/demo/concert.yaml"),
			Anchor:  anchor,
		})
		if err != nil {
			t.Fatal(err)
		}
		if created.Title != "Is it not half past seven?" || created.Anchor == nil || *created.Anchor != *anchor {
			t.Fatalf("%s: a comment takes its title from its first line and keeps its place: %+v", name, created)
		}
		got, err := store.Get(ctx, created.ID)
		if err != nil || got.Anchor == nil || *got.Anchor != *anchor {
			t.Fatalf("%s: the place comes back as it was stored: %+v %v", name, got, err)
		}
		// moving the page takes the comment along, on its place
		if _, err := store.MoveSubjects(ctx, "ben", "/sites/demo/concert.yaml", "/sites/demo/events/concert.yaml"); err != nil {
			t.Fatal(err)
		}
		got, _ = store.Get(ctx, created.ID)
		if got.Subject != "/sites/demo/events/concert.yaml" || got.Anchor == nil {
			t.Errorf("%s: a move keeps the place: %+v", name, got)
		}
		// resolved, and opened again: still on its place
		got, err = store.Update(ctx, created.ID, "ben", Change{State: ptr(StateDone)})
		if err == nil {
			got, err = store.Update(ctx, created.ID, "ben", Change{State: ptr(StateOpen)})
		}
		if err != nil || got.Anchor == nil {
			t.Errorf("%s: done and open again, it keeps its place: %+v %v", name, got, err)
		}
		// moved to other words, and its text changed: the title it took from its text follows
		other := &Anchor{Field: "fields.teaser", Label: "Teaser", Quote: "half past seven"}
		got, err = store.Update(ctx, created.ID, "ben", Change{Anchor: other, Text: ptr("Or at eight?")})
		if err != nil || got.Anchor == nil || *got.Anchor != *other || got.Title != "Or at eight?" {
			t.Fatalf("%s: moved, with a new text: %+v %v", name, got, err)
		}
		if last := got.Log[len(got.Log)-1]; last.Kind != KindAnchor || last.Text != "Teaser" || last.User != "ben" {
			t.Errorf("%s: the log says where it went: %+v", name, got.Log)
		}
		again, err := store.Update(ctx, created.ID, "ben", Change{Anchor: other, Title: ptr("Ask the hall")})
		if err != nil || len(again.Log) != len(got.Log)+1 || again.Title != "Ask the hall" {
			t.Errorf("%s: the same place again is no move: %+v %v", name, again.Log, err)
		}
		if again, _ = store.Update(ctx, created.ID, "ben", Change{Text: ptr("At eight")}); again.Title != "Ask the hall" {
			t.Errorf("%s: a title of its own stays: %+v", name, again)
		}
		task, _ := store.Create(ctx, "anna", Change{Title: ptr("Order chairs")})
		if _, err := store.Update(ctx, task.ID, "ben", Change{Anchor: other}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: a task about nothing has no place in a page: %v", name, err)
		}
		// about another page, it is about the whole of it
		got, err = store.Update(ctx, created.ID, "ben", Change{Subject: ptr("/sites/demo/hall.yaml")})
		if err != nil || got.Anchor != nil {
			t.Errorf("%s: another subject drops the place: %+v %v", name, got, err)
		}
	}
}

func TestWhatAnAnchorMayHold(t *testing.T) {
	ctx := context.Background()
	store := NewStore(nil)
	for _, bad := range []struct {
		name   string
		change Change
	}{
		{"no subject", Change{Text: ptr("Check this"), Anchor: &Anchor{Field: "fields.body"}}},
		{"no text and no title", Change{Subject: ptr("/sites/demo/a.yaml"), Anchor: &Anchor{Field: "fields.body"}}},
		{"blank text", Change{Text: ptr("  \n "), Subject: ptr("/sites/demo/a.yaml"), Anchor: &Anchor{Field: "fields.body"}}},
		{"no field", Change{Text: ptr("x"), Subject: ptr("/sites/demo/a.yaml"), Anchor: &Anchor{Quote: "y"}}},
		{"title is no mapping", Change{Text: ptr("x"), Subject: ptr("/sites/demo/a.yaml"), Anchor: &Anchor{Field: "title.x"}}},
		{"entry of no list", Change{Text: ptr("x"), Subject: ptr("/sites/demo/a.yaml"),
			Anchor: &Anchor{Field: "fields.body", Entry: "abcd"}}},
		{"entry with no id", Change{Text: ptr("x"), Subject: ptr("/sites/demo/a.yaml"),
			Anchor: &Anchor{Field: "fields.team.1.role", Entry: "a b"}}},
		{"field outside the page", Change{Text: ptr("x"), Subject: ptr("/sites/demo/a.yaml"),
			Anchor: &Anchor{Field: "fields.body/../x"}}},
		{"empty passage", Change{Text: ptr("x"), Subject: ptr("/sites/demo/a.yaml"),
			Anchor: &Anchor{Field: "fields.body", Quote: " \n "}}},
		{"context without passage", Change{Text: ptr("x"), Subject: ptr("/sites/demo/a.yaml"),
			Anchor: &Anchor{Field: "fields.body", Before: "a"}}},
		{"long passage", Change{Text: ptr("x"), Subject: ptr("/sites/demo/a.yaml"),
			Anchor: &Anchor{Field: "fields.body", Quote: strings.Repeat("a", MaxQuote+1)}}},
		{"long context", Change{Text: ptr("x"), Subject: ptr("/sites/demo/a.yaml"),
			Anchor: &Anchor{Field: "fields.body", Quote: "a", After: strings.Repeat("b", MaxContext+1)}}},
	} {
		if _, err := store.Create(ctx, "anna", bad.change); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: refused, not %v", bad.name, err)
		}
	}
}

func TestAPassageIsFoundAgainAfterChanges(t *testing.T) {
	anchor := Anchor{Field: "fields.elements.1.text", Quote: "Tickets at the door", Before: "Doors open at seven. ",
		After: " from six."}
	for _, example := range []struct {
		name   string
		fields []FieldText
		field  string
		found  bool
	}{
		{"where it was", []FieldText{
			{"fields.elements.0.text", []string{"Welcome."}},
			{"fields.elements.1.text", []string{"Doors open at seven. Tickets at the door from six."}},
		}, "fields.elements.1.text", true},
		{"text added above it, and its paragraph broken anew", []FieldText{
			{"fields.elements.1.text", []string{"New: a bar.\n\nDoors open at seven.\nTickets   at the door from six."}},
		}, "fields.elements.1.text", true},
		{"its element moved up", []FieldText{
			{"fields.elements.0.text", []string{"Doors open at seven. Tickets at the door from six."}},
			{"fields.elements.1.text", []string{"Welcome."}},
		}, "fields.elements.0.text", true},
		{"the same words elsewhere, the context tells", []FieldText{
			{"fields.elements.1.text", []string{"Sold out. Tickets at the door are gone."}},
			{"fields.elements.2.text", []string{"Doors open at seven. Tickets at the door from six."}},
		}, "fields.elements.2.text", true},
		{"the same words and the same context twice: it stays", []FieldText{
			{"fields.elements.0.text", []string{"Tickets at the door"}},
			{"fields.elements.1.text", []string{"Tickets at the door"}},
		}, "fields.elements.1.text", true},
		{"found in the text as the editor shows it", []FieldText{
			{"fields.elements.1.text", []string{"**Tickets** at the door", "Tickets at the door"}},
		}, "fields.elements.1.text", true},
		{"the words changed", []FieldText{
			{"fields.elements.1.text", []string{"Doors open at seven. Tickets online only."}},
		}, "fields.elements.1.text", false},
		{"no fields", nil, "fields.elements.1.text", false},
	} {
		field, found := anchor.Locate(example.fields)
		if field != example.field || found != example.found {
			t.Errorf("%s: %s %v, want %s %v", example.name, field, found, example.field, example.found)
		}
	}
	whole := Anchor{Field: "meta.summary"}
	if field, found := whole.Locate(nil); field != "meta.summary" || !found {
		t.Errorf("a comment on a whole field is on it: %s %v", field, found)
	}
}

func TestACommentTakesItsTitleFromItsFirstLine(t *testing.T) {
	for text, want := range map[string]string{
		"  Too long?  ":             "Too long?",
		"First line\nsecond line":   "First line",
		"Spaces   in   between":     "Spaces in between",
		strings.Repeat("word ", 30): strings.TrimSpace(strings.Repeat("word ", 16)) + "…",
		strings.Repeat("x", 100):    strings.Repeat("x", 80) + "…",
	} {
		if got := TitleOf(text); got != want {
			t.Errorf("TitleOf(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestMentionsAreTheNamesAfterAnAt(t *testing.T) {
	for text, want := range map[string][]string{
		"@anna, could you look?":                       {"anna"},
		"Thanks, @anna.berg. And @ben!":                {"anna.berg", "ben"},
		"@anna and @anna again":                        {"anna"},
		"Ask @carla@example.org.":                      {"carla@example.org"},
		"Write to office@example.org, not to @office.": {"office"},
		"No one here: @ alone, a@b":                    nil,
		"(@dora)":                                      {"dora"},
		"@Ünal":                                        {"Ünal"},
	} {
		if got := Mentions(text); !slices.Equal(got, want) {
			t.Errorf("Mentions(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestACommentOnAFieldOfAnEntryFollowsTheEntry(t *testing.T) {
	ctx := context.Background()
	store := stores(t)["mem"]
	for _, good := range []Anchor{{Field: "title", Quote: "Concert"}, {Field: "fields.team.1.role", Entry: "k3a9x"}} {
		if _, err := store.Create(ctx, "anna", Change{Text: ptr("x"), Subject: ptr("/sites/demo/a.yaml"),
			Anchor: &good}); err != nil {
			t.Errorf("%+v: %v", good, err)
		}
	}
	if got := EntryKey("fields.elements.2.team", "k3a9x"); got != "fields.elements.*.team#k3a9x" {
		t.Errorf("the key of an entry leaves out the places on the way to it: %s", got)
	}
	// the entries of a page, where they lie now: the team moved, its first entry with it, inside an element too
	entries := map[string]string{
		EntryKey("fields.team", "k3a9x"):                      "fields.team.0",
		EntryKey("fields.team", "b2c4d"):                      "fields.team.1",
		EntryKey("fields.elements.3.links", "m1n2o"):          "fields.elements.3.links.4",
		EntryKey("fields.team.0.links", "p1q2r"):              "fields.team.0.links.0",
		EntryKey("fields.elements.0.columns.1.people", "s1t"): "fields.elements.0.columns.1.people.2",
	}
	for _, followed := range []struct {
		anchor Anchor
		want   string
		kept   bool
	}{
		{Anchor{Field: "fields.body"}, "fields.body", true},
		{Anchor{Field: "fields.team.1.role", Entry: "k3a9x"}, "fields.team.0.role", true},
		{Anchor{Field: "fields.elements.1.links.0.url", Entry: "m1n2o"}, "fields.elements.3.links.4.url", true},
		{Anchor{Field: "fields.team.1.links.0.url", Entry: "p1q2r"}, "fields.team.0.links.0.url", true},
		{Anchor{Field: "fields.elements.2.columns.0.people.0.name", Entry: "s1t"},
			"fields.elements.0.columns.1.people.2.name", true},
		{Anchor{Field: "fields.team.2.role", Entry: "gone1"}, "fields.team", false},
		{Anchor{Field: "fields.team.1.links.3.url", Entry: "gone1"}, "fields.team.1.links", false},
	} {
		got, kept := followed.anchor.FollowEntry(entries)
		if got != followed.want || kept != followed.kept {
			t.Errorf("%+v: %s %v, want %s %v", followed.anchor, got, kept, followed.want, followed.kept)
		}
	}
}
