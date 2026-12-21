package admin

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/usersettings"
)

// The e-mails say the same in every built-in language: every text of the English ones is there (their placeholders
// langpack.Load checks).
func TestTheTextsOfTheEMailsAreThereInEveryLanguage(t *testing.T) {
	packs := langpack.Builtin()
	english := packs.Pack("en").Texts[langpack.Editors]
	for _, lang := range packs.Languages() {
		own := packs.Pack(lang.Code).Texts[langpack.Editors]
		if !slices.Equal(slices.Sorted(maps.Keys(own)), slices.Sorted(maps.Keys(english))) {
			t.Errorf("%s has other texts than en", lang.Code)
		}
	}
}

func TestTimesInTheEMailsAreInTheLanguageAndTheTimeZone(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	at := time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)
	if got := (&API{}).notifyTime("de", at, berlin); got != "2.11.2026, 09:00 CET" {
		t.Errorf("de: %q", got)
	}
	if got := (&API{}).notifyTime("", at, time.UTC); got != "2 Nov 2026, 8 am UTC" {
		t.Errorf("without a language: %q", got)
	}
	if got := capitalize("your request"); got != "Your request" {
		t.Errorf("capitalize: %q", got)
	}
}

// Whoever signs in through a gateway gets e-mails for 30 days after they were last seen, with the roles they had then.
func TestTheEMailsReachSomebodySeenThroughAGatewayFor30Days(t *testing.T) {
	seen := &usersettings.Seen{Email: "rita@example.org", Name: "Rita Roth", Roles: []string{"editor"}, At: time.Now()}
	person, ok := seenAddressee(usersettings.Person{User: "rita", Seen: seen})
	if !ok || person.email != "rita@example.org" || person.who.Name != "Rita Roth" || !person.who.Has(RoleEditor) ||
		person.who.Source != "header" {
		t.Errorf("seen now: %v %+v %+v", ok, person, person.who)
	}
	seen.At = time.Now().Add(-seenFor - time.Hour)
	if _, ok := seenAddressee(usersettings.Person{User: "rita", Seen: seen}); ok {
		t.Error("seen 30 days ago and more")
	}
	if _, ok := seenAddressee(usersettings.Person{User: "rita"}); ok {
		t.Error("never seen")
	}
}
