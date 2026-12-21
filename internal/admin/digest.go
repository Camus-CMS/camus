package admin

import (
	"context"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	camusmail "github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/usersettings"
)

// The e-mails collected once a day (usersettings.DeliveryDigest): whoever chose so for a kind under My account gets
// the e-mails of that kind not at once but together, in one e-mail a day at the time they chose (DigestAt, in the time
// zone of the browser in which they chose it, else that of the default site). Each waits in the file of their settings
// (usersettings.Collect), so a restart loses none; at the time the first of them came, the next DigestAt after it,
// they go out together, in the order they came. A kind switched off since goes with them no more; somebody who
// collects no kind any longer gets what waits at once; somebody without an address any longer, nothing.

// mailDigest names the e-mail a day in the metrics (see mailKinds).
const mailDigest = "digest"

// digestEvery is how often the editorial server looks whether collected e-mails are due, at least.
const digestEvery = time.Minute

// collect keeps an e-mail of a kind for a user who collects that kind, and says whether it did; one it could not keep
// goes out at once.
func (a *API) collect(ctx context.Context, user, kind, subject, text string) bool {
	if a.UserSettings == nil {
		return false
	}
	settings, err := a.UserSettings.Get(ctx, user)
	if err != nil || settings.Delivery(kind) != usersettings.DeliveryDigest {
		return false
	}
	a.collectMu.Lock()
	defer a.collectMu.Unlock()
	collected := usersettings.Collected{Kind: kind, Subject: subject, Text: text, At: time.Now().UTC()}
	if err := a.UserSettings.Collect(ctx, user, collected); err != nil {
		a.Log.ErrorContext(ctx, "an e-mail to be collected goes out at once: it could not be kept", "user", user,
			"kind", kind, "err", err)
		return false
	}
	if a.collecting == nil {
		a.collecting = map[string]bool{}
	}
	a.collecting[user] = true
	return true
}

// Digests sends the e-mails collected for each user when they are due, until ctx ends; at its start it learns for
// whom some wait.
func (a *API) Digests(ctx context.Context) {
	if a.UserSettings == nil {
		return
	}
	users, err := a.UserSettings.Collecting(ctx)
	if err != nil {
		a.Log.ErrorContext(ctx, "reading for whom e-mails are collected failed: they go out once another comes",
			"err", err)
	}
	a.collectMu.Lock()
	if a.collecting == nil {
		a.collecting = map[string]bool{}
	}
	for _, user := range users {
		a.collecting[user] = true
	}
	a.collectMu.Unlock()
	loop := a.Alarm.Loop("e-mails collected for a day")
	defer loop.Stop()
	for {
		wait := digestEvery
		next := a.tendDigests(ctx, time.Now())
		if !next.IsZero() {
			wait = min(wait, max(time.Until(next), 0))
		}
		if !loop.Sleep(ctx, wait, next, nil) {
			return
		}
	}
}

// tendDigests sends the collected e-mails that are due by now, and returns when the next are (zero: none wait).
func (a *API) tendDigests(ctx context.Context, now time.Time) (next time.Time) {
	a.collectMu.Lock()
	users := make([]string, 0, len(a.collecting))
	for user := range a.collecting {
		users = append(users, user)
	}
	a.collectMu.Unlock()
	slices.Sort(users)
	for _, user := range users {
		if due := a.tendDigest(ctx, user, now); !due.IsZero() && (next.IsZero() || due.Before(next)) {
			next = due
		}
	}
	return next
}

// tendDigest sends the e-mails collected for a user where they are due, and returns when they are (zero: none wait,
// or they went out now).
func (a *API) tendDigest(ctx context.Context, user string, now time.Time) time.Time {
	a.collectMu.Lock()
	waiting, settings, err := a.UserSettings.Collected(ctx, user)
	if err == nil && len(waiting) == 0 {
		delete(a.collecting, user) // collect, which adds them, holds collectMu as well
	}
	a.collectMu.Unlock()
	if err != nil {
		a.Log.ErrorContext(ctx, "reading the collected e-mails of a user failed", "user", user, "err", err)
		return time.Time{}
	}
	if len(waiting) == 0 {
		return time.Time{}
	}
	if due := a.digestDue(settings, waiting[0].At); now.Before(due) {
		return due
	}
	var mails []usersettings.Collected
	for _, collected := range waiting {
		if settings.Mails(collected.Kind) {
			mails = append(mails, collected)
		}
	}
	to, ok := a.addresseeNamed(ctx, user)
	switch {
	case !ok:
		a.Log.InfoContext(ctx, "the collected e-mails of a user go nowhere: no address any longer", "user", user,
			"e-mails", len(waiting))
	case len(mails) > 0 && a.Mail != nil:
		subject, text := a.digestMail(settings, mails)
		a.Mail.Add(ctx, camusmail.Message{
			To: (&mail.Address{Name: to.who.Name, Address: to.email}).String(), Subject: subject, Text: text,
			Kind: mailKinds[mailDigest],
		})
	}
	if err := a.UserSettings.Taken(ctx, user, len(waiting)); err != nil {
		a.Log.ErrorContext(ctx, "the collected e-mails of a user went out but are kept: they may go out again",
			"user", user, "err", err)
	}
	return time.Time{}
}

// digestDue is when the e-mails a user collected since a time go out: the next time they chose after it; at once
// where they collect no kind any longer.
func (a *API) digestDue(settings usersettings.Settings, since time.Time) time.Time {
	collects := slices.ContainsFunc(usersettings.MailKindNames, func(kind string) bool {
		return settings.Delivery(kind) == usersettings.DeliveryDigest
	})
	if !collects {
		return since
	}
	return settings.Next(since, a.defaultLocation())
}

// digestLocation is the time zone in which a user gets the collected e-mails.
func (a *API) digestLocation(settings usersettings.Settings) *time.Location {
	if loc, err := time.LoadLocation(settings.DigestZone); err == nil && settings.DigestZone != "" {
		return loc
	}
	return a.defaultLocation()
}

// digestMail is the e-mail with the collected ones, in the language of the user: each under its subject, in the order
// they came.
func (a *API) digestMail(settings usersettings.Settings, mails []usersettings.Collected) (subject, text string) {
	lang, loc := settings.Language, a.digestLocation(settings)
	subject = a.notifyPlural(lang, "digest.subj", len(mails), nil)
	var body strings.Builder
	since := a.notifyTime(lang, mails[0].At, loc)
	body.WriteString(a.notifyText(lang, "digest.text", map[string]string{"since": since}))
	for i, collected := range mails {
		body.WriteString("\n\n" + strings.Repeat("─", 40) + "\n")
		body.WriteString(strconv.Itoa(i+1) + ". " + collected.Subject + "\n\n" + collected.Text)
	}
	at := settings.DigestAt
	if at == "" {
		at = usersettings.DefaultDigestAt
	}
	body.WriteString(a.notifyText(lang, "digest.footer", map[string]string{"time": at}))
	return subject, body.String()
}

// collectedStatus is what GET /me says of the e-mails collected for a user: how many wait, when they go out, and the
// time zone of the time they chose ("": none waits; zone: of the default site where they chose none).
func (a *API) collectedStatus(ctx context.Context, user string) (waiting int, next time.Time, zone string) {
	if a.UserSettings == nil {
		return 0, time.Time{}, ""
	}
	collected, settings, err := a.UserSettings.Collected(ctx, user)
	if err != nil {
		return 0, time.Time{}, ""
	}
	zone = a.digestLocation(settings).String()
	if len(collected) == 0 {
		return 0, time.Time{}, zone
	}
	return len(collected), a.digestDue(settings, collected[0].At), zone
}
