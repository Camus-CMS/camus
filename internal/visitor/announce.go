package visitor

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/alarm"
	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/mailhtml"
	"github.com/camus-cms/camus/internal/site"
)

// Announcing the new entries of the overviews to their subscribers (see subscribe.go): the active editorial server
// looks at every overview that offers the subscription or has subscribers (Check: every few minutes, and at once when
// another release went live, see Nudge) as everybody sees it on the live site, through its feed (Announcer.Feed). What
// is new in it waits, once for each rhythm a subscriber can choose (Subscriber.Weekly): once the first new entry waited
// Delay, the new entries go out in one e-mail to those who get them soon; for those who get them once a week they
// gather until Monday morning in the time zone of the site. The e-mails go through the outbox of the store, so that
// sending to many survives a restart; Deliver sends them, PerMinute at most.
//
// An entry is announced once in each rhythm: the overview keeps the IDs of those announced (the GUIDs of its feed).
// When the overview begins to offer the subscription on the live site (Overviews), before anybody subscribed, or offers
// it again after a pause, the entries present then count as announced: what goes live after that is new, for the
// subscribers who come meanwhile too. An entry taken off again before its e-mail went is not announced. An e-mail may
// go twice to an address when the server stops in the middle of sending it, never not at all.
//
// A newsletter (Feed.Newsletter) is an overview that sends each new entry whole, in an e-mail of its own, to every
// subscriber, whatever their rhythm, once it waited Delay: the e-mail shows the entry as the live site shows it in its
// view "mail" (see theme.MailView, read by Announcer.Issue when it goes into the outbox), so an entry taken off within
// Delay goes to nobody, and one changed after it went is not sent again.

const (
	announceDelay = 15 * time.Minute
	perMinute     = 60
	// keepSent is the number of the last e-mails an overview remembers (for the editorial UI).
	keepSent = 50
	// forgetAfter: an announced entry gone from the feed is forgotten after that; should it come back, it is new.
	forgetAfter = 180 * 24 * time.Hour
	// staleAfter: an announcement not sent by then is dropped; it is no news any more.
	staleAfter = 7 * 24 * time.Hour
	// maxText is the number of characters of the text of an entry in an e-mail.
	maxText = 400
	// The weekly e-mails go out on that day at that hour, in the time zone of the site.
	weeklyDay  = time.Monday
	weeklyHour = 8
)

// Entry is an entry of an overview, as its feed shows it.
type Entry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Link  string `json:"link"`
	Text  string `json:"text,omitempty"`
}

// Feed is what an overview shows everybody on the live site.
type Feed struct {
	Site    string // the title of the site
	Title   string // the title of the overview
	Link    string // its public address
	Page    string // the public address of its subscribe page (see page.go); "": the form of SubscribeFunction
	Entries []Entry
	// Newsletter: the overview sends each new entry whole, in an e-mail of its own (see the comment at the top).
	Newsletter bool
	// Footer is what every e-mail of the overview says below the link that ends the subscription: who sends it.
	Footer string
}

// Issue is an entry of a newsletter as its e-mail shows it: the HTML of the page in its view "mail", fit to be sent
// (see mailhtml.Content), and its plain text, as the live site showed it when it went into the outbox.
type Issue struct {
	HTML string `json:"html"`
	Text string `json:"text"`
}

// Announcement is an e-mail of new entries to the subscribers of an overview, in the outbox until it went to all.
type Announcement struct {
	Site      string  `json:"site"` // the name of the site
	List      string  `json:"list"`
	SiteTitle string  `json:"site_title"`
	Title     string  `json:"title"`
	Link      string  `json:"link"`
	Page      string  `json:"page,omitempty"`   // where the link to end the subscription leads (see Feed)
	Footer    string  `json:"footer,omitempty"` // see Feed
	Entries   []Entry `json:"entries"`
	Weekly    bool    `json:"weekly,omitempty"` // the weekly e-mail
	// Newsletter: the e-mail of the entry of a newsletter (the only one of Entries); Issue is the entry whole (nil:
	// the e-mail announces it, where Announcer.Issue is none).
	Newsletter bool         `json:"newsletter,omitempty"`
	Issue      *Issue       `json:"issue,omitempty"`
	To         []Subscriber `json:"to"`
	Next       int          `json:"next"`                // the first of To still to send to
	Delivered  int          `json:"delivered,omitempty"` // to so many of them it went
	Refused    int          `json:"refused,omitempty"`   // so many the mail server refused
	Failures   int          `json:"failures,omitempty"`  // the e-mail to To[Next] failed so often in a row
	Error      string       `json:"error,omitempty"`     // the last time with this error
	Retry      time.Time    `json:"retry,omitzero"`      // and is tried again then
	Created    time.Time    `json:"created"`
}

// Announcer announces the new entries of the overviews (see the comment at the top). Run it on one server only.
type Announcer struct {
	Service *Service // keeps the subscriptions, makes the links to unsubscribe and sends
	// Alarm lets something outside wake the loops of the announcer (see package alarm); nil: nothing does.
	Alarm *alarm.Clock
	// Sites are the sites of the live release.
	Sites func() []*site.Site
	// Feed reads an overview as everybody sees it on the live site; ErrNotOffered when it offers no subscription.
	Feed func(ctx context.Context, st *site.Site, list string) (*Feed, error)
	// Overviews are the addresses of the overviews of a site that offer the subscription on the live site: they are
	// looked at from then on, before their first subscriber; nil: only those that have subscribers.
	Overviews func(ctx context.Context, st *site.Site) ([]string, error)
	// Issue reads an entry of a newsletter (its address) as everybody sees it on the live site in its view "mail": the
	// HTML of its content; nil: a newsletter announces its entries.
	Issue     func(ctx context.Context, st *site.Site, link string) (string, error)
	Delay     time.Duration // default 15 minutes
	PerMinute int           // e-mails at most, default 60
	// Frame is the frame of the e-mails of a site as the live site has it (see letters.go); nil: Config.MailFrame of
	// Service.
	Frame func(ctx context.Context, st *site.Site, lang string) mailhtml.Frame

	once          sync.Once
	nudges, wakes chan struct{}

	// What the gauges show (see observe.go): the subscriptions by site, soon and weekly, and the entries of newsletters
	// whose e-mail cannot be made, as of the last Check; the outbox as of the last Deliver.
	mu            sync.Mutex
	subscriptions map[string][2]int
	failedIssues  map[string]int
	measured      bool
	queued        int
	oldest        time.Time // when the oldest e-mail of the outbox went into it (zero: none)
}

func (a *Announcer) init() {
	a.once.Do(func() { a.nudges, a.wakes = make(chan struct{}, 1), make(chan struct{}, 1) })
}

func (a *Announcer) log() *slog.Logger    { return a.Service.cfg.Log }
func (a *Announcer) now() time.Time       { return a.Service.cfg.Now() }
func (a *Announcer) store() Subscriptions { return a.Service.cfg.Subscriptions }

// Waits is how long a new entry waits before it goes out: Delay, else 15 minutes.
func (a *Announcer) Waits() time.Duration {
	if a.Delay > 0 {
		return a.Delay
	}
	return announceDelay
}

// Nudge has the overviews looked at at once, for a release that went live.
func (a *Announcer) Nudge() { a.init(); signal(a.nudges) }

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// Run looks at the overviews and sends the outbox every interval, and the overviews at every Nudge, until ctx ends.
// Meanwhile it tells the subscriptions, the entries of newsletters that wait because their e-mail cannot be made, and
// the outbox (camus.subscriptions, camus.newsletter.failed, camus.announcements.*).
func (a *Announcer) Run(ctx context.Context, interval time.Duration) {
	a.init()
	registration, err := meter.RegisterCallback(a.observe, subscriptionCount, failedIssueCount, queuedCount, queuedAge)
	if err != nil {
		a.log().Warn("opentelemetry", "err", err)
	} else {
		defer func() { _ = registration.Unregister() }()
	}
	var loops sync.WaitGroup
	looking := a.Alarm.Loop("overviews of the subscriptions")
	loops.Go(func() { every(ctx, looking, interval, a.nudges, a.Check) })
	delivering := a.Alarm.Loop("announcements to the subscribers")
	loops.Go(func() { every(ctx, delivering, interval, a.wakes, a.Deliver) })
	loops.Wait()
}

// every runs work at once, every interval, on every signal of wake and when the alarm rings it (see package alarm),
// until ctx ends.
func every(
	ctx context.Context, loop *alarm.Loop, interval time.Duration, wake <-chan struct{}, work func(context.Context),
) {
	defer loop.Stop()
	for {
		work(ctx)
		if !loop.Sleep(ctx, interval, time.Time{}, wake) {
			return
		}
	}
}

// ---- Looking at the overviews ----------------------------------------------------------------------------------

// Check looks at every overview once that offers the subscription or has subscribers.
func (a *Announcer) Check(ctx context.Context) {
	counted, failed := map[string][2]int{}, map[string]int{}
	for _, st := range a.Sites() {
		if st.Disabled {
			continue
		}
		lists, err := a.lists(ctx, st)
		if err != nil {
			a.log().ErrorContext(ctx, "the subscriptions of a site could not be read", "site", st.Name, "err", err)
			continue
		}
		for _, list := range lists {
			if ctx.Err() != nil {
				return
			}
			if err := a.check(ctx, st, list, counted, failed); err != nil {
				a.log().ErrorContext(ctx, "an overview with subscribers could not be looked at", "site", st.Name,
					"list", list, "err", err)
			}
		}
	}
	a.mu.Lock()
	a.subscriptions, a.failedIssues = counted, failed
	a.mu.Unlock()
}

// lists are the overviews of a site to look at: those known to the store (they have or had subscribers, or offered the
// subscription), and those that offer it now.
func (a *Announcer) lists(ctx context.Context, st *site.Site) ([]string, error) {
	states, err := a.store().Lists(ctx, st.Name)
	if err != nil {
		return nil, err
	}
	var lists []string
	for _, state := range states {
		lists = append(lists, state.Path)
	}
	if a.Overviews == nil {
		return lists, nil
	}
	offered, err := a.Overviews(ctx, st)
	if err != nil {
		return nil, err
	}
	for _, list := range offered {
		if !slices.Contains(lists, list) {
			lists = append(lists, list)
		}
	}
	return lists, nil
}

// check looks at an overview, and counts its subscribers into counted (by site: soon, weekly), and into failed the
// entries of a newsletter whose e-mail cannot be made.
func (a *Announcer) check(
	ctx context.Context, st *site.Site, list string, counted map[string][2]int, failed map[string]int,
) error {
	subscribers, err := a.store().Subscribers(ctx, st.Name, list)
	if err != nil {
		return err
	}
	counts := counted[st.Name]
	for _, subscriber := range subscribers {
		if subscriber.Weekly {
			counts[1]++
		} else {
			counts[0]++
		}
	}
	counted[st.Name] = counts
	feed, err := a.Feed(ctx, st, list)
	if errors.Is(err, ErrNotOffered) { // when it offers it again, it begins afresh
		_, err = a.store().UpdateList(ctx, st.Name, list, func(state *ListState) error {
			state.Offered, state.Started, state.Soon.Waiting, state.Weekly.Waiting = false, false, nil, nil
			return nil
		})
		return err
	}
	if err != nil {
		return err
	}
	var issue func(Entry) (*Issue, error)
	if a.Issue != nil {
		issue = func(entry Entry) (*Issue, error) { return a.issueOf(ctx, st, list, entry) }
	}
	queued, waiting := false, 0
	_, err = a.store().UpdateList(ctx, st.Name, list, func(state *ListState) error {
		items := a.take(ctx, state, feed, subscribers, st.Location(), issue)
		waiting = 0 // the function runs again when the state changed meanwhile
		for _, entry := range state.Soon.Waiting {
			if entry.Failed != "" {
				waiting++
			}
		}
		for _, item := range items {
			item.Site, item.List = st.Name, list
			if err := a.store().Queue(ctx, item); err != nil {
				return err
			}
			queued = true
		}
		return nil
	})
	if queued {
		signal(a.wakes)
	}
	if err == nil {
		failed[st.Name] += waiting
	}
	return err
}

// take takes the feed of an overview into what is known of it; the announcements are what is to be sent now, one for
// each rhythm that is due and has subscribers. loc is the time zone of the site; issue makes the e-mail of an entry of
// a newsletter (nil: none, see takeIssues).
func (a *Announcer) take(ctx context.Context, state *ListState, feed *Feed, subscribers []Subscriber,
	loc *time.Location, issue func(Entry) (*Issue, error),
) []*Announcement {
	now := a.now().UTC()
	state.Title, state.Offered = feed.Title, true
	position := make(map[string]int, len(feed.Entries))
	for i, entry := range feed.Entries {
		position[entry.ID] = i
	}
	if !state.Started {
		state.Soon, state.Weekly = Queue{Announced: map[string]time.Time{}}, Queue{Announced: map[string]time.Time{}}
		for id := range position {
			state.Soon.Announced[id], state.Weekly.Announced[id] = now, now
		}
		state.Started = true
		return nil
	}
	if feed.Newsletter {
		return a.takeIssues(ctx, state, feed, subscribers, position, now, issue)
	}
	var items []*Announcement
	for _, weekly := range []bool{false, true} {
		queue := &state.Soon
		if weekly {
			queue = &state.Weekly
		}
		to := slices.DeleteFunc(slices.Clone(subscribers), func(s Subscriber) bool { return s.Weekly != weekly })
		entries := queue.take(feed, position, now, func(first time.Time) bool { return a.due(first, now, weekly, loc) })
		if len(entries) == 0 || len(to) == 0 {
			continue
		}
		items = append(items, &Announcement{
			SiteTitle: feed.Site, Title: feed.Title, Link: feed.Link, Page: feed.Page, Footer: feed.Footer,
			Entries: entries, Weekly: weekly, To: to, Created: now,
		})
		state.Sent = append([]Sent{{At: now, Entries: len(entries), Recipients: len(to), Weekly: weekly}},
			state.Sent...)
	}
	if len(state.Sent) > keepSent {
		state.Sent = state.Sent[:keepSent]
	}
	return items
}

// takeIssues takes the feed of a newsletter: each new entry goes out whole, in an e-mail of its own, to every
// subscriber, once it waited Delay; the oldest first. Nobody waits a week for it. The e-mail of each is made by issue
// before it counts as sent: one that cannot be made (a page that fails to render) waits on, with the reason (Failed),
// and is tried again at the next look, while the others go.
func (a *Announcer) takeIssues(ctx context.Context, state *ListState, feed *Feed, subscribers []Subscriber,
	position map[string]int, now time.Time, issue func(Entry) (*Issue, error),
) []*Announcement {
	queue := &state.Soon
	var due, rest []Waiting
	for _, entry := range queue.refresh(feed, position, now) {
		if now.Sub(entry.Seen) >= a.Waits() {
			due = append(due, entry)
		} else {
			rest = append(rest, entry)
		}
	}
	slices.SortFunc(due, func(x, y Waiting) int { return position[y.ID] - position[x.ID] }) // the oldest first
	state.Weekly.Waiting = nil
	if state.Weekly.Announced == nil {
		state.Weekly.Announced = map[string]time.Time{}
	}
	var items []*Announcement
	for _, entry := range due {
		var made *Issue
		if issue != nil && len(subscribers) > 0 {
			var err error
			if made, err = issue(entry.Entry); err != nil {
				if entry.Failed != err.Error() { // once for each reason, not at every look
					a.log().WarnContext(ctx, "the e-mail of an entry of a newsletter cannot be made: it waits, "+
						"and is tried again", "list", feed.Page, "entry", entry.Link, "err", err)
				}
				entry.Failed = err.Error()
				rest = append(rest, entry)
				continue
			}
		}
		queue.Announced[entry.ID], state.Weekly.Announced[entry.ID] = now, now // the latter should it announce again
		if len(subscribers) == 0 {
			continue
		}
		items = append(items, &Announcement{
			SiteTitle: feed.Site, Title: feed.Title, Link: feed.Link, Page: feed.Page, Footer: feed.Footer,
			Entries: []Entry{entry.Entry}, To: subscribers, Created: now, Newsletter: true, Issue: made,
		})
		state.Sent = append([]Sent{{
			At: now, Entries: 1, Recipients: len(subscribers), Entry: entry.Link, Title: entry.Title,
		}}, state.Sent...)
	}
	queue.Waiting = rest
	if len(state.Sent) > keepSent {
		state.Sent = state.Sent[:keepSent]
	}
	return items
}

// issueOf reads the entry of a newsletter for its e-mail, as the live site shows it now.
func (a *Announcer) issueOf(ctx context.Context, st *site.Site, list string, entry Entry) (*Issue, error) {
	fragment, err := a.Issue(ctx, st, entry.Link)
	if err != nil {
		return nil, fmt.Errorf("the e-mail of %s: %w", entry.Link, err)
	}
	content, plain, err := mailhtml.Content(fragment, entry.Link, a.Service.text(st.LanguageOf(list), "mail.issue.web"))
	if err != nil {
		return nil, fmt.Errorf("the e-mail of %s: %w", entry.Link, err)
	}
	return &Issue{HTML: string(content), Text: plain}, nil
}

// take takes the feed into the queue; the entries are those to be announced now, as the feed has them (none: nothing is
// due). due says whether the new entries go out, the first of which was seen then.
func (q *Queue) take(feed *Feed, position map[string]int, now time.Time, due func(first time.Time) bool) []Entry {
	waiting := q.refresh(feed, position, now)
	if len(waiting) == 0 {
		return nil
	}
	if !due(slices.MinFunc(waiting, func(x, y Waiting) int { return x.Seen.Compare(y.Seen) }).Seen) {
		return nil
	}
	q.Waiting = nil
	return q.announce(waiting, position, now)
}

// announce has the entries announced now, and gives them as the feed has them.
func (q *Queue) announce(waiting []Waiting, position map[string]int, now time.Time) []Entry {
	slices.SortFunc(waiting, func(x, y Waiting) int { return position[x.ID] - position[y.ID] })
	entries := make([]Entry, 0, len(waiting))
	for _, entry := range waiting {
		entries = append(entries, entry.Entry)
		q.Announced[entry.ID] = now
	}
	return entries
}

// refresh takes the feed into what waits (q.Waiting, which it gives): an entry gone from it waits no longer, a new
// one from now on; and it forgets the announced entries long gone.
func (q *Queue) refresh(feed *Feed, position map[string]int, now time.Time) []Waiting {
	if q.Announced == nil {
		q.Announced = map[string]time.Time{}
	}
	var waiting []Waiting
	for _, entry := range q.Waiting { // as the feed shows it now; gone: not announced
		if i, ok := position[entry.ID]; ok {
			entry.Entry = feed.Entries[i]
			waiting = append(waiting, entry)
		}
	}
	for _, entry := range feed.Entries {
		_, announced := q.Announced[entry.ID]
		known := slices.ContainsFunc(waiting, func(w Waiting) bool { return w.ID == entry.ID })
		if entry.ID != "" && !announced && !known {
			waiting = append(waiting, Waiting{Entry: entry, Seen: now})
		}
	}
	q.Waiting = waiting
	for id, at := range q.Announced {
		if _, present := position[id]; !present && now.Sub(at) > forgetAfter {
			delete(q.Announced, id)
		}
	}
	return waiting
}

// due says whether the new entries go out now, the first of which was seen at first: once it waited Delay, or, once a
// week, at the first look after the weekly moment that followed it.
func (a *Announcer) due(first, now time.Time, weekly bool, loc *time.Location) bool {
	if weekly {
		return first.Before(lastWeekly(now, loc))
	}
	return now.Sub(first) >= a.Waits()
}

// lastWeekly is the last moment, at now or before, at which the weekly e-mails go out.
func lastWeekly(now time.Time, loc *time.Location) time.Time {
	local := now.In(loc)
	days := (int(local.Weekday()) - int(weeklyDay) + 7) % 7
	at := time.Date(local.Year(), local.Month(), local.Day()-days, weeklyHour, 0, 0, 0, loc)
	if at.After(now) {
		at = at.AddDate(0, 0, -7)
	}
	return at
}

// ---- Sending ------------------------------------------------------------------------------------------------

// Deliver sends what the outbox holds, the oldest first, and keeps how far it got.
func (a *Announcer) Deliver(ctx context.Context) {
	defer a.measure(ctx)
	names, err := a.store().Queued(ctx)
	if err != nil {
		a.log().ErrorContext(ctx, "the outbox of the announcements could not be read", "err", err)
		return
	}
	for _, name := range names {
		if !a.deliver(ctx, name) {
			return
		}
	}
}

// deliver sends an announcement of the outbox to its subscribers; false: the rest waits (the mail server fails, or
// ctx ended).
func (a *Announcer) deliver(ctx context.Context, name string) bool {
	item, err := a.store().ReadQueued(ctx, name)
	if errors.Is(err, ErrNotFound) {
		return true
	}
	if err != nil {
		a.log().ErrorContext(ctx, "an announcement could not be read", "name", name, "err", err)
		return false
	}
	now := a.now()
	if now.Before(item.Retry) {
		return false
	}
	st := a.site(item.Site)
	if st == nil || st.Disabled || st.BaseURL == "" || now.Sub(item.Created) > staleAfter {
		a.log().WarnContext(ctx, "an announcement is dropped: its site is gone or off the net, or it is too old",
			"site", item.Site, "list", item.List, "created", item.Created, "sent", item.Next, "of", len(item.To))
		a.record(ctx, item, true)
		return a.done(ctx, name)
	}
	pause := time.Minute / time.Duration(a.perMinute())
	for item.Next < len(item.To) {
		to := item.To[item.Next]
		_, err := a.store().Subscriber(ctx, item.Site, item.List, to.Email)
		if err != nil && !errors.Is(err, ErrNotFound) {
			a.log().ErrorContext(ctx, "a subscription could not be read", "site", item.Site, "err", err)
			return false
		}
		sent := false
		if err == nil { // not who unsubscribed meanwhile
			switch err := a.send(ctx, st, item, to); {
			case err == nil:
				sent = true
				item.Delivered++
			case ctx.Err() != nil:
				return false
			case errors.Is(err, mail.ErrRefused) || errors.Is(err, mail.ErrMalformed): // no use trying again
				item.Refused++
				a.log().WarnContext(ctx, "the mail server refused a subscriber", "site", item.Site, "list", item.List,
					"err", err)
			default:
				item.Failures, item.Error = item.Failures+1, err.Error()
				item.Retry = a.now().Add(min(time.Minute<<item.Failures, time.Hour))
				a.log().WarnContext(ctx, "an announcement could not be sent; it is tried again", "site", item.Site,
					"list", item.List, "retry", item.Retry, "err", err)
				a.keep(ctx, name, item)
				return false
			}
		}
		item.Next, item.Failures, item.Error, item.Retry = item.Next+1, 0, "", time.Time{}
		if !a.keep(ctx, name, item) {
			return false
		}
		if sent && item.Next < len(item.To) && !wait(ctx, pause) {
			return false
		}
	}
	a.log().InfoContext(ctx, "new entries announced", "site", item.Site, "list", item.List,
		"entries", len(item.Entries), "subscribers", len(item.To), "delivered", item.Delivered,
		"refused", item.Refused, "newsletter", item.Issue != nil)
	a.record(ctx, item, false)
	return a.done(ctx, name)
}

// record notes how an e-mail went in those its overview remembers (see Sent).
func (a *Announcer) record(ctx context.Context, item *Announcement, dropped bool) {
	entry := ""
	if item.Newsletter && len(item.Entries) == 1 {
		entry = item.Entries[0].Link
	}
	_, err := a.store().UpdateList(ctx, item.Site, item.List, func(state *ListState) error {
		for i := range state.Sent {
			if sent := &state.Sent[i]; sent.At.Equal(item.Created) && sent.Weekly == item.Weekly &&
				sent.Entry == entry {
				sent.Done, sent.Delivered, sent.Refused = a.now().UTC(), item.Delivered, item.Refused
				sent.Dropped = dropped
				break
			}
		}
		return nil
	})
	if err != nil {
		a.log().ErrorContext(ctx, "how an e-mail went could not be noted", "site", item.Site, "list", item.List,
			"err", err)
	}
}

func (a *Announcer) perMinute() int {
	if a.PerMinute > 0 {
		return a.PerMinute
	}
	return perMinute
}

func (a *Announcer) site(name string) *site.Site {
	for _, st := range a.Sites() {
		if st.Name == name {
			return st
		}
	}
	return nil
}

// keep writes how far the sending of an announcement got.
func (a *Announcer) keep(ctx context.Context, name string, item *Announcement) bool {
	if err := a.store().WriteQueued(ctx, name, item); err != nil {
		a.log().ErrorContext(ctx, "an announcement could not be written", "name", name, "err", err)
		return false
	}
	return true
}

func (a *Announcer) done(ctx context.Context, name string) bool {
	if err := a.store().Done(ctx, name); err != nil {
		a.log().ErrorContext(ctx, "an announcement could not be taken out of the outbox", "name", name, "err", err)
		return false
	}
	return true
}

// measure notes for the gauges how many e-mails the outbox holds, and since when the oldest.
func (a *Announcer) measure(ctx context.Context) {
	names, err := a.store().Queued(ctx)
	if err != nil {
		return
	}
	var oldest time.Time
	for _, name := range names { // the oldest first; one gone meanwhile was sent
		if item, err := a.store().ReadQueued(ctx, name); err == nil {
			oldest = item.Created
			break
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.measured, a.queued, a.oldest = true, len(names), oldest
}

// observe tells the gauges of the subscriptions and the outbox.
func (a *Announcer) observe(_ context.Context, observer metric.Observer) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for name, counts := range a.subscriptions {
		for i, rhythm := range []string{rhythmSoon, rhythmWeekly} {
			observer.ObserveInt64(subscriptionCount, int64(counts[i]), metric.WithAttributes(
				attribute.String("camus.site", name), attribute.String("camus.subscription.rhythm", rhythm)))
		}
		observer.ObserveInt64(failedIssueCount, int64(a.failedIssues[name]),
			metric.WithAttributes(attribute.String("camus.site", name)))
	}
	if a.measured {
		age := 0.0
		if !a.oldest.IsZero() {
			age = max(a.now().Sub(a.oldest).Seconds(), 0)
		}
		observer.ObserveInt64(queuedCount, int64(a.queued))
		observer.ObserveFloat64(queuedAge, age)
	}
	return nil
}

// wait waits for d; false: ctx ended first.
func wait(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// send sends an announcement to one subscriber, or the entry of a newsletter.
func (a *Announcer) send(ctx context.Context, st *site.Site, item *Announcement, to Subscriber) error {
	compose := a.Service.announcement
	if item.Issue != nil {
		compose = a.Service.issue
	}
	as, msg, err := compose(st, item, to)
	if err != nil {
		return err
	}
	as.frame = a.Frame
	return a.Service.send(ctx, st, as, msg)
}

// entriesBlock stands for the entries in the text the HTML of an announcement is made of (see letter.source).
const entriesBlock = "\x1fentries\x1f"

// announcement is the e-mail of an announcement to one subscriber, with the link that ends the subscription in the
// text and in the header, where a mail program offers it as a button (RFC 2369, and RFC 8058 for one click). Its HTML
// shows each entry with its title as a link.
func (s *Service) announcement(st *site.Site, item *Announcement, to Subscriber) (letter, mail.Message, error) {
	unsubscribe, err := s.UnsubscribeLink(st, item.Page, item.List, to.Email)
	if err != nil {
		return letter{}, mail.Message{}, err
	}
	lang := st.LanguageOf(item.List)
	subject := s.text(lang, "mail.announce.many", "count", strconv.Itoa(len(item.Entries)), "title", item.Title,
		"site", item.SiteTitle)
	if len(item.Entries) == 1 {
		subject = s.text(lang, "mail.announce.one", "entry", item.Entries[0].Title, "site", item.SiteTitle)
	}
	entries := make([]string, 0, len(item.Entries))
	titles := make([]string, 0, len(item.Entries))
	for _, entry := range item.Entries {
		entries = append(entries, strings.Join(append(append([]string{entry.Title}, entryLines(entry)...),
			entry.Link), "\n"))
		titles = append(titles, entry.Title)
	}
	params := []string{
		"name", greeting(to.Name), "title", item.Title, "site", item.SiteTitle, "link", item.Link,
		"unsubscribe", unsubscribe,
	}
	msg := mail.Message{
		Kind:    mailAnnouncement,
		To:      to.Email,
		Subject: subject,
		Text: withFooter(s.text(lang, "mail.announce.text",
			append(params, "entries", strings.Join(entries, "\n\n"))...), item.Footer),
		Header: listHeaders(st, item.List, unsubscribe),
	}
	as := letter{
		lang: lang, title: item.SiteTitle, unsubscribe: unsubscribe, preview: strings.Join(titles, " · "),
		links:  mailhtml.Links{item.Link: item.Title, unsubscribe: s.text(lang, "mail.announce.unsubscribe")},
		source: withFooter(s.text(lang, "mail.announce.text", append(params, "entries", entriesBlock)...), item.Footer),
		blocks: map[string]template.HTML{entriesBlock: entriesHTML(item.Entries)},
	}
	return as, msg, nil
}

// The parts of the text the HTML of the e-mail of a newsletter is made of: the link to the entry on the website, and
// the entry (see letter.source).
const (
	browserBlock = "\x1fbrowser\x1f"
	contentBlock = "\x1fcontent\x1f"
)

// issue is the e-mail of the entry of a newsletter to one subscriber: the entry whole, with a link to it on the website
// above it, and below it the link that ends the subscription, as in an announcement.
func (s *Service) issue(st *site.Site, item *Announcement, to Subscriber) (letter, mail.Message, error) {
	unsubscribe, err := s.UnsubscribeLink(st, item.Page, item.List, to.Email)
	if err != nil {
		return letter{}, mail.Message{}, err
	}
	lang, entry := st.LanguageOf(item.List), item.Entries[0]
	browser := s.text(lang, "mail.issue.browser")
	params := []string{"title", item.Title, "site", item.SiteTitle, "unsubscribe", unsubscribe}
	msg := mail.Message{
		Kind:    mailNewsletter,
		To:      to.Email,
		Subject: s.text(lang, "mail.issue.subj", "entry", entry.Title, "site", item.SiteTitle),
		Text: withFooter(s.text(lang, "mail.issue.text", append(params, "top", browser+": "+entry.Link,
			"content", strings.TrimSpace(item.Issue.Text))...), item.Footer),
		Header: listHeaders(st, item.List, unsubscribe),
	}
	as := letter{
		lang: lang, title: item.SiteTitle, unsubscribe: unsubscribe,
		preview: clip(strings.Join(entryLines(entry), " "), 140),
		links:   mailhtml.Links{unsubscribe: s.text(lang, "mail.announce.unsubscribe")},
		source: withFooter(s.text(lang, "mail.issue.text", append(params, "top", browserBlock,
			"content", contentBlock)...), item.Footer),
		blocks: map[string]template.HTML{
			browserBlock: template.HTML(`<p class="browser"><a href="` + //nolint:gosec // G203: escaped
				template.HTMLEscapeString(entry.Link) + `">` + template.HTMLEscapeString(browser) + `</a></p>`),
			contentBlock: template.HTML(item.Issue.HTML), //nolint:gosec // G203: made by mailhtml.Content
		},
	}
	return as, msg, nil
}

// listHeaders are the headers of an e-mail of an overview: the link that ends the subscription, which a mail program
// offers as a button (RFC 2369, and RFC 8058 for one click), and the name of the list.
func listHeaders(st *site.Site, list, unsubscribe string) [][2]string {
	var header [][2]string
	if asciiOnly(unsubscribe) {
		header = append(header, [2]string{"List-Unsubscribe", "<" + unsubscribe + ">"},
			[2]string{"List-Unsubscribe-Post", "List-Unsubscribe=One-Click"})
	}
	if address, err := url.Parse(st.BaseURL); err == nil && asciiOnly(address.Hostname()) && address.Hostname() != "" {
		header = append(header, [2]string{"List-Id", "<" + hashOf(st.Name+"|"+list, 12) + "." +
			address.Hostname() + ">"})
	}
	return header
}

// withFooter puts what the overview says of its sender (Feed.Footer) at the end of the text of an e-mail, below the
// link that ends the subscription.
func withFooter(text, footer string) string {
	if footer = strings.TrimSpace(strings.ReplaceAll(footer, "\r\n", "\n")); footer == "" {
		return text
	}
	return strings.TrimRight(text, "\n") + "\n\n" + footer + "\n"
}

// entryLines is the text of an entry in an e-mail: shortened, a line for each paragraph.
func entryLines(entry Entry) []string {
	var paragraphs []string
	for _, paragraph := range strings.Split(entry.Text, "\n\n") {
		if line := strings.Join(strings.Fields(paragraph), " "); line != "" {
			paragraphs = append(paragraphs, line)
		}
	}
	if body := clip(strings.Join(paragraphs, "\n"), maxText); body != "" {
		return strings.Split(body, "\n")
	}
	return nil
}

var entriesTemplate = template.Must(template.New("entries").Parse(`<div class="entries">` +
	`{{range .}}<div class="entry"><h2><a href="{{.Link}}">{{.Title}}</a></h2>` +
	`{{with .Lines}}<p>{{range $i, $line := .}}{{if $i}}<br>{{end}}{{$line}}{{end}}</p>{{end}}</div>{{end}}</div>`))

// entriesHTML are the entries in the HTML of an e-mail: each with its title as a link, and its text.
func entriesHTML(entries []Entry) template.HTML {
	type shown struct {
		Title, Link string
		Lines       []string
	}
	list := make([]shown, 0, len(entries))
	for _, entry := range entries {
		list = append(list, shown{Title: entry.Title, Link: entry.Link, Lines: entryLines(entry)})
	}
	var out strings.Builder
	if err := entriesTemplate.Execute(&out, list); err != nil {
		return template.HTML(template.HTMLEscapeString(err.Error())) //nolint:gosec // G203: escaped
	}
	return template.HTML(out.String()) //nolint:gosec // G203: made by html/template
}

// clip shortens a text to about max characters, at a space.
func clip(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	cut := string(runes[:limit])
	if space := strings.LastIndexAny(cut, " \n"); space > len(cut)/2 {
		cut = cut[:space]
	}
	return strings.TrimRight(cut, " \n,;:.–-") + " …"
}

func asciiOnly(text string) bool {
	for i := range len(text) {
		if text[i] < 0x20 || text[i] > 0x7e {
			return false
		}
	}
	return true
}
