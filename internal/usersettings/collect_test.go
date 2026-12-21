package usersettings

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// A kind of e-mails comes at once, collected once a day, or not at all; the collected ones go out at the time the user
// chose, in their time zone.
func TestAKindOfEMailsComesAtOnceCollectedOrNotAtAll(t *testing.T) {
	ctx := context.Background()
	for name, store := range stores(t) {
		got, _ := store.Get(ctx, "anna")
		if got.Delivery(MailTasks) != DeliveryNow || got.DigestAt != "07:00" || got.Delivery("newsletter") != DeliveryOff {
			t.Fatalf("%s: by default: %+v", name, got)
		}
		got, err := store.Change(ctx, "anna", Update{
			MailOff: &MailKinds{Catalog: true}, MailDigest: &MailKinds{Tasks: true, Catalog: true},
			DigestAt: str("18:30"), DigestZone: str("Europe/Berlin"),
		})
		if err != nil || got.Delivery(MailTasks) != DeliveryDigest || got.Delivery(MailApprovals) != DeliveryNow ||
			got.Delivery(MailCatalog) != DeliveryOff || !got.Mails(MailTasks) || got.DigestAt != "18:30" ||
			got.DigestZone != "Europe/Berlin" {
			t.Fatalf("%s: chosen: %+v %v", name, got, err)
		}
		for _, bad := range []Update{
			{DigestAt: str("7:00")},
			{DigestAt: str("24:00")},
			{DigestZone: str("Mars/Base")},
			{DigestZone: str("Local")},
		} {
			if _, err := store.Change(ctx, "anna", bad); !errors.Is(err, ErrInvalid) {
				t.Errorf("%s: %+v: %v", name, bad, err)
			}
		}
	}

	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	settings := Defaults()
	for _, tc := range []struct {
		since, want string
		at, zone    string
	}{
		{"2026-11-20T05:59:00Z", "2026-11-20T06:00:00Z", "", ""},                      // 07:00 in Berlin, the zone of the server
		{"2026-11-20T06:00:00Z", "2026-11-21T06:00:00Z", "", ""},                      // the time itself waits for the next day
		{"2026-11-20T12:00:00Z", "2026-11-20T17:30:00Z", "18:30", ""},                 // later the same day
		{"2026-11-20T12:00:00Z", "2026-11-20T14:00:00Z", "09:00", "America/New_York"}, // the zone of the user
		{"2026-03-28T07:00:00Z", "2026-03-29T05:00:00Z", "", ""},                      // summer time begins in between
	} {
		settings.DigestAt, settings.DigestZone = cmpOr(tc.at, DefaultDigestAt), tc.zone
		since, _ := time.Parse(time.RFC3339, tc.since)
		if got := settings.Next(since, berlin).UTC().Format(time.RFC3339); got != tc.want {
			t.Errorf("since %s at %s %s: %s, want %s", tc.since, tc.at, tc.zone, got, tc.want)
		}
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// The e-mails collected for a user wait beside their settings, in order, until they went out; the store knows whom
// they wait for.
func TestCollectedEMailsWaitUntilTheyWentOut(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	for name, store := range stores(t) {
		for i, subject := range []string{"one", "two", "three"} {
			mail := Collected{Kind: MailTasks, Subject: subject, Text: "text", At: at.Add(time.Duration(i) * time.Minute)}
			if err := store.Collect(ctx, "anna", mail); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := store.Change(ctx, "anna", Update{Theme: str(ThemeDark)}); err != nil {
			t.Fatal(err)
		}
		if users, err := store.Collecting(ctx); err != nil || !slices.Equal(users, []string{"anna"}) {
			t.Errorf("%s: collecting for %v %v", name, users, err)
		}
		waiting, settings, err := store.Collected(ctx, "anna")
		if err != nil || len(waiting) != 3 || waiting[0].Subject != "one" || settings.Theme != ThemeDark {
			t.Fatalf("%s: collected %+v %+v %v", name, waiting, settings, err)
		}
		if err := store.Taken(ctx, "anna", 2); err != nil {
			t.Fatal(err)
		}
		if waiting, _, _ := store.Collected(ctx, "anna"); len(waiting) != 1 || waiting[0].Subject != "three" {
			t.Errorf("%s: after two went out: %+v", name, waiting)
		}
		_ = store.Taken(ctx, "anna", 5)
		if users, _ := store.Collecting(ctx); len(users) != 0 {
			t.Errorf("%s: nothing waits: %v", name, users)
		}
		for i := range MaxCollected + 5 {
			_ = store.Collect(ctx, "bert", Collected{Kind: MailTasks, Subject: time.Duration(i).String(), At: at})
		}
		if waiting, _, _ := store.Collected(ctx, "bert"); len(waiting) != MaxCollected || waiting[0].Subject != "5ns" {
			t.Errorf("%s: the oldest go beyond %d: %d, first %q", name, MaxCollected, len(waiting), waiting[0].Subject)
		}
	}
}
