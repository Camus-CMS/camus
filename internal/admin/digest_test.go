package admin

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	camusmail "github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/usersettings"
)

// sentMails is a mail server that keeps what it is given.
type sentMails struct {
	mu   sync.Mutex
	sent []camusmail.Message
}

func (s *sentMails) Send(_ context.Context, msg camusmail.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, msg)
	return nil
}

func (s *sentMails) all() []camusmail.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]camusmail.Message{}, s.sent...)
}

// digestAPI is an API that sends e-mails to sent, with a default site in Berlin and anna, seen through a gateway with
// an address.
func digestAPI(t *testing.T) (*API, *sentMails) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	sites, err := site.NewWatcher(ctx, resource.NewMem(map[string][]byte{
		"/site-store/demo.yaml": []byte("hosts: [demo.test]\ntimezone: Europe/Berlin\ndefault: true\n"),
	}), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	sent := &sentMails{}
	api := &API{
		Log: quiet, Sites: sites, Policy: &authz.Policy{UserHeader: "X-User"},
		UserSettings: usersettings.NewStore(resource.NewMem(nil)),
		Mail:         &camusmail.Queue{Sender: sent, PerMinute: 60000, Log: quiet},
	}
	go api.Mail.Run(ctx)
	seen := usersettings.Seen{Email: "anna@example.org", Name: "Anna Arendt", Roles: []string{RoleEditor}, At: time.Now()}
	if err := api.UserSettings.See(ctx, "anna", seen); err != nil {
		t.Fatal(err)
	}
	return api, sent
}

func waitForMails(t *testing.T, sent *sentMails, count int) []camusmail.Message {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if all := sent.all(); len(all) >= count {
			return all
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("waited for %d e-mails, got %d", count, len(sent.all()))
	return nil
}

// Whoever collects a kind of e-mails gets them together once a day at the time they chose, in the time zone of the
// default site where they named none, under their subjects in the order they came; the other kinds come at once.
func TestCollectedEMailsGoOutTogetherOnceADay(t *testing.T) {
	api, sent := digestAPI(t)
	ctx := context.Background()
	if _, err := api.UserSettings.Change(ctx, "anna", usersettings.Update{
		MailDigest: &usersettings.MailKinds{Tasks: true, Decisions: true}, Language: ptr("de"),
	}); err != nil {
		t.Fatal(err)
	}
	anna, _ := api.addresseeNamed(ctx, "anna")
	tell := func(kind, subject string) {
		api.tell(ctx, anna, kind, func(string) (string, string) { return subject, "Text von " + subject })
	}
	tell(usersettings.MailTasks, "Aufgabe: Plakat")
	tell(usersettings.MailApprovals, "Freigabe beantragt: Sommerfest")
	tell(usersettings.MailDecisions, "Freigegeben: Herbstfest")
	if got := waitForMails(t, sent, 1); len(got) != 1 || got[0].Subject != "Freigabe beantragt: Sommerfest" {
		t.Fatalf("at once only the approval: %+v", got)
	}
	waiting, next, zone := api.collectedStatus(ctx, "anna")
	collected, _, _ := api.UserSettings.Collected(ctx, "anna")
	if waiting != 2 || zone != "Europe/Berlin" || len(collected) != 2 {
		t.Fatalf("collected: %d %s %s", waiting, next, zone)
	}
	berlin, _ := time.LoadLocation("Europe/Berlin")
	if local := next.In(berlin); local.Hour() != 7 || local.Minute() != 0 || !next.After(collected[0].At) ||
		next.Sub(collected[0].At) > 24*time.Hour {
		t.Errorf("next at 07:00 in Berlin after the first: %s", local)
	}

	api.Digests(canceled()) // learns for whom e-mails wait, as at a start
	if due := api.tendDigests(ctx, next.Add(-time.Minute)); !due.Equal(next) || len(sent.all()) != 1 {
		t.Errorf("before the time: due %s, %d e-mails", due, len(sent.all()))
	}
	if due := api.tendDigests(ctx, next); !due.IsZero() {
		t.Errorf("at the time nothing waits: %s", due)
	}
	got := waitForMails(t, sent, 2)[1]
	if got.To != `"Anna Arendt" <anna@example.org>` || got.Subject != "Zusammenfassung: 2 Nachrichten der Redaktion" ||
		got.Kind != "digest" {
		t.Errorf("the e-mail a day: %+v", got)
	}
	plakat, herbst := strings.Index(got.Text, "1. Aufgabe: Plakat\n\nText von Aufgabe: Plakat"),
		strings.Index(got.Text, "2. Freigegeben: Herbstfest\n\nText von Freigegeben: Herbstfest")
	if !strings.HasPrefix(got.Text, "Was die Redaktion dir seit ") || plakat < 0 || herbst < plakat ||
		!strings.Contains(got.Text, "einmal am Tag um 07:00") || strings.Count(got.Text, "\n-- \n") != 1 {
		t.Errorf("the text:\n%s", got.Text)
	}
	if waiting, _, _ := api.collectedStatus(ctx, "anna"); waiting != 0 {
		t.Errorf("they went out: %d wait", waiting)
	}
	api.tendDigests(ctx, next)
	api.collectMu.Lock()
	defer api.collectMu.Unlock()
	if len(api.collecting) != 0 {
		t.Errorf("nobody to look at: %v", api.collecting)
	}
}

// A kind switched off since goes with the collected ones no more; whoever collects no kind any longer gets what waits
// at once; one e-mail collected is "1 message".
func TestCollectedEMailsFollowTheChoiceOfNow(t *testing.T) {
	api, sent := digestAPI(t)
	ctx := context.Background()
	if _, err := api.UserSettings.Change(ctx, "anna", usersettings.Update{
		MailDigest: &usersettings.MailKinds{Tasks: true, Overwritten: true},
		DigestAt:   ptr("18:30"), DigestZone: ptr("America/New_York"),
	}); err != nil {
		t.Fatal(err)
	}
	anna, _ := api.addresseeNamed(ctx, "anna")
	api.tell(ctx, anna, usersettings.MailTasks, func(string) (string, string) { return "Task: poster", "a task" })
	api.tell(ctx, anna, usersettings.MailOverwritten, func(string) (string, string) { return "Saved over", "a page" })
	_, next, zone := api.collectedStatus(ctx, "anna")
	newYork, _ := time.LoadLocation("America/New_York")
	if zone != "America/New_York" || next.In(newYork).Hour() != 18 {
		t.Errorf("at 18:30 in New York: %s %s", next, zone)
	}
	if _, err := api.UserSettings.Change(ctx, "anna", usersettings.Update{
		MailOff: &usersettings.MailKinds{Overwritten: true}, MailDigest: &usersettings.MailKinds{},
	}); err != nil {
		t.Fatal(err)
	}
	api.Digests(canceled())
	api.tendDigests(ctx, time.Now())
	got := waitForMails(t, sent, 1)
	if len(got) != 1 || got[0].Subject != "Summary: 1 message of the editorial UI" ||
		!strings.Contains(got[0].Text, "1. Task: poster") || strings.Contains(got[0].Text, "Saved over") ||
		!strings.Contains(got[0].Text, "once a day at 18:30") {
		t.Errorf("at once, without the kind switched off: %+v", got)
	}
}

func ptr(s string) *string { return &s }

// canceled is a context that has ended: Digests reads for whom e-mails wait and returns.
func canceled() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}
