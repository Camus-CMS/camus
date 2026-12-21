package usersettings

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

func stores(t *testing.T) map[string]*Store {
	fs, err := resource.NewFS(filepath.Join(t.TempDir(), "user-settings"))
	if err != nil {
		t.Fatal(err)
	}
	return map[string]*Store{"mem": NewStore(resource.NewMem(nil)), "fs": NewStore(fs)}
}

func str(s string) *string { return &s }

func TestEveryUserHasSettingsOfTheirOwn(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		if got, err := store.Get(ctx, "anna"); err != nil || got != Defaults() {
			t.Fatalf("%s: nobody chose anything yet: %+v %v", name, got, err)
		}
		got, err := store.Change(ctx, "anna", Update{Theme: str(ThemeDark)})
		if err != nil || got.Theme != ThemeDark {
			t.Fatalf("%s: the change comes back: %+v %v", name, got, err)
		}
		if got, _ := store.Get(ctx, "anna"); got.Theme != ThemeDark {
			t.Fatalf("%s: and is kept: %+v", name, got)
		}
		if got, _ := store.Get(ctx, "Anna"); got.Theme != ThemeSystem {
			t.Fatalf("%s: another name is another user: %+v", name, got)
		}
		if got, err := store.Change(ctx, "anna", Update{}); err != nil || got.Theme != ThemeDark {
			t.Fatalf("%s: what an update leaves out stays: %+v %v", name, got, err)
		}
		if _, err := store.Change(ctx, "anna", Update{Theme: str("sepia")}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: an unknown scheme is refused: %v", name, err)
		}
		if got, _ := store.Get(ctx, "anna"); got.Theme != ThemeDark {
			t.Fatalf("%s: and changes nothing: %+v", name, got)
		}
		if got, _ := store.Change(ctx, "anna", Update{Theme: str(ThemeSystem)}); got.Theme != ThemeSystem {
			t.Fatalf("%s: back to the system setting: %+v", name, got)
		}
		if _, err := store.Change(ctx, "bob", Update{Theme: str(ThemeLight)}); err != nil {
			t.Fatal(err)
		}
		if err := store.Delete(ctx, "bob"); err != nil {
			t.Fatal(err)
		}
		if got, _ := store.Get(ctx, "bob"); got != Defaults() {
			t.Fatalf("%s: a deleted user's settings are gone: %+v", name, got)
		}
		if err := store.Delete(ctx, "bob"); err != nil {
			t.Fatalf("%s: deleting nothing is no error: %v", name, err)
		}
	}
}

func TestAFileThatIsNotTheUsersCountsAsNoChoice(t *testing.T) {
	ctx := context.Background()
	mem := resource.NewMem(nil)
	s := NewStore(mem)
	for _, data := range []string{`{"user": "bob", "theme": "dark"}`, `not json`, `{"user": "anna", "theme": "sepia"}`} {
		if err := mem.Put(ctx, file("anna"), []byte(data)); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Get(ctx, "anna"); err != nil || got != Defaults() {
			t.Errorf("%s: %+v %v", data, got, err)
		}
	}
}

func TestTheLanguageAndTheStartAreChosenToo(t *testing.T) {
	ctx := context.Background()
	store := NewStore(resource.NewMem(nil))
	if got, _ := store.Get(ctx, "anna"); got.Language != "" || got.StartSite != "" || got.StartView != "dashboard" {
		t.Fatalf("defaults: no language, the default site, the dashboard: %+v", got)
	}
	got, err := store.Change(ctx, "anna", Update{Language: str("de"), StartSite: str("blog"), StartView: str("content")})
	if err != nil || got.Language != "de" || got.StartSite != "blog" || got.StartView != "content" || got.Theme != ThemeSystem {
		t.Fatalf("chosen: %+v %v", got, err)
	}
	if got, _ := store.Change(ctx, "anna", Update{Language: str(""), StartSite: str("")}); got.Language != "" || got.StartSite != "" || got.StartView != "content" {
		t.Fatalf("\"\" resets the language and the start site, the rest stays: %+v", got)
	}
	for name, up := range map[string]Update{
		"no language code":               {Language: str("French")},
		"an area the UI cannot start in": {StartView: str("users")},
		"no area":                        {StartView: str("")},
	} {
		if _, err := store.Change(ctx, "anna", up); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A file written by an older server or by hand: what the UI does not know counts as no choice.
	mem := resource.NewMem(nil)
	if err := mem.Put(ctx, file("bob"), []byte(`{"user":"bob","language":"French","start_view":"users","start_site":"shop"}`)); err != nil {
		t.Fatal(err)
	}
	if got, _ := NewStore(mem).Get(ctx, "bob"); got.Language != "" || got.StartView != "dashboard" || got.StartSite != "shop" {
		t.Errorf("unknown values: %+v", got)
	}
}

func TestLeavingAnEditorAsksAboutTheDraftUnlessTheUserAlwaysKeepsIt(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		if got, _ := store.Get(ctx, "anna"); got.KeepDrafts {
			t.Fatalf("%s: by default leaving asks", name)
		}
		yes, no := true, false
		if got, err := store.Change(ctx, "anna", Update{KeepDrafts: &yes}); err != nil || !got.KeepDrafts {
			t.Fatalf("%s: always keep: %+v %v", name, got, err)
		}
		if got, _ := store.Change(ctx, "anna", Update{Theme: str(ThemeDark)}); !got.KeepDrafts {
			t.Errorf("%s: another change leaves it as it is: %+v", name, got)
		}
		if got, _ := store.Get(ctx, "anna"); !got.KeepDrafts {
			t.Errorf("%s: it is kept: %+v", name, got)
		}
		if got, _ := store.Change(ctx, "anna", Update{KeepDrafts: &no}); got.KeepDrafts {
			t.Errorf("%s: and can be turned off again: %+v", name, got)
		}
	}
}

func TestEveryKindOfEMailIsOnUntilTheUserSwitchesItOff(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		got, _ := store.Get(ctx, "anna")
		for _, kind := range []string{MailApprovals, MailDecisions, MailTasks, MailCatalog, MailOverwritten} {
			if !got.Mails(kind) {
				t.Fatalf("%s: %s is on by default", name, kind)
			}
		}
		if got.Mails("newsletter") {
			t.Errorf("%s: a kind there is not", name)
		}
		got, err := store.Change(ctx, "anna",
			Update{MailOff: &MailKinds{Decisions: true, Tasks: true, Catalog: true, Overwritten: true}})
		if err != nil || !got.Mails(MailApprovals) || got.Mails(MailDecisions) || got.Mails(MailTasks) ||
			got.Mails(MailCatalog) || got.Mails(MailOverwritten) {
			t.Fatalf("%s: switched off: %+v %v", name, got, err)
		}
		if got, _ := store.Change(ctx, "anna", Update{Theme: str(ThemeDark)}); got.Mails(MailTasks) {
			t.Errorf("%s: another change leaves it as it is: %+v", name, got)
		}
		if got, _ := store.Get(ctx, "anna"); got.Mails(MailDecisions) || !got.Mails(MailApprovals) {
			t.Errorf("%s: it is kept: %+v", name, got)
		}
		if got, _ := store.Change(ctx, "anna", Update{MailOff: &MailKinds{}}); !got.Mails(MailTasks) {
			t.Errorf("%s: and on again: %+v", name, got)
		}
	}
}

// What the editorial server told somebody once is kept by topic, beside their settings, until it is over.
func TestWhatWasToldOnceIsKeptByTopic(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		if told, err := store.Told(ctx, "anna", "catalog"); err != nil || len(told) != 0 {
			t.Fatalf("%s: nothing told yet: %v %v", name, told, err)
		}
		if err := store.SetTold(ctx, "anna", "catalog", []string{"extension/club@1.3.0"}); err != nil {
			t.Fatal(err)
		}
		if err := store.SetTold(ctx, "anna", "other", []string{"x"}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Change(ctx, "anna", Update{Theme: str(ThemeDark)}); err != nil {
			t.Fatal(err)
		}
		if told, _ := store.Told(ctx, "anna", "catalog"); len(told) != 1 || told[0] != "extension/club@1.3.0" {
			t.Errorf("%s: a change of the settings keeps it: %v", name, told)
		}
		if err := store.SetTold(ctx, "anna", "catalog", nil); err != nil {
			t.Fatal(err)
		}
		if told, _ := store.Told(ctx, "anna", "catalog"); len(told) != 0 {
			t.Errorf("%s: over: %v", name, told)
		}
		if told, _ := store.Told(ctx, "anna", "other"); len(told) != 1 {
			t.Errorf("%s: another topic stays: %v", name, told)
		}
		if got, _ := store.Get(ctx, "anna"); got.Theme != ThemeDark {
			t.Errorf("%s: and the settings: %+v", name, got)
		}
	}
}

// Of somebody who signs in through a gateway the store keeps how they were last seen, beside their settings.
func TestHowSomebodyWasLastSeenIsKeptBesideTheSettings(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		if people, err := store.People(ctx); err != nil || len(people) != 0 {
			t.Fatalf("%s: nobody seen yet: %v %v", name, people, err)
		}
		if _, err := store.Change(ctx, "bob", Update{Theme: str(ThemeDark)}); err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
		seen := Seen{Email: "anna@example.org", Name: "Anna", Roles: []string{"editor"}, Groups: []string{"editor"}, At: at}
		if err := store.See(ctx, "anna", seen); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Change(ctx, "anna", Update{Language: str("de")}); err != nil {
			t.Fatal(err)
		}
		person, err := store.Person(ctx, "anna")
		if err != nil || person.Seen == nil || person.Seen.Email != "anna@example.org" || !person.Seen.At.Equal(at) ||
			person.Settings.Language != "de" {
			t.Fatalf("%s: a change of the settings keeps what was seen: %+v %v", name, person, err)
		}
		people, err := store.People(ctx)
		if err != nil || len(people) != 1 || people[0].User != "anna" || people[0].Settings.Language != "de" {
			t.Errorf("%s: only who was seen: %+v %v", name, people, err)
		}
		if got, _ := store.Person(ctx, "bob"); got.Seen != nil || got.Settings.Theme != ThemeDark {
			t.Errorf("%s: bob was never seen: %+v", name, got)
		}
	}
}
