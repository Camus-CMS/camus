package visitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/site"
)

// subscribeForm is the form to subscribe to an overview as a person sends it.
func (fx *fixture) subscribeForm(host, list, email, name string) url.Values {
	fx.t.Helper()
	page := fx.do("GET", "https://"+host+subscribePath+"?list="+url.QueryEscape(list), nil)
	found := stampField.FindStringSubmatch(page.Body.String())
	if page.Code != http.StatusOK || found == nil {
		fx.t.Fatalf("the form to subscribe: %d\n%s", page.Code, page.Body)
	}
	fx.pass(5 * time.Second)
	return url.Values{
		"form": {found[1]}, "pow": {work(found[1])}, "list": {list}, "email": {email}, "name": {name}, "website": {""},
	}
}

func (fx *fixture) subscribe(host string, form url.Values) *httptest.ResponseRecorder {
	fx.t.Helper()
	w := fx.do("POST", "https://"+host+subscribePath, form)
	fx.service.Wait()
	return w
}

// subscribed says whether an address has subscribed to an overview of demo.
func (fx *fixture) subscribed(list, email string) bool {
	fx.t.Helper()
	_, err := fx.store.Subscriber(fx.t.Context(), "demo", list, email)
	if err != nil && !errors.Is(err, ErrNotFound) {
		fx.t.Fatal(err)
	}
	return err == nil
}

var subscribeLink = regexp.MustCompile(`https://\S+/-/subscribe/confirm\?token=(\S+)`)

// A visitor subscribes to an overview that offers it, soon after something new or once a week: a link to confirm,
// which subscribes only once its button is pressed (a program that opens the links of an e-mail changes nothing); the
// moment is kept. Subscribing again sends nothing, with the same answer; in the other rhythm, a link that changes it.
// The link to unsubscribe works from the page and with one click from the mail program, without a page.
func TestAVisitorSubscribesAndUnsubscribes(t *testing.T) {
	fx := newFixture(t)
	if w := fx.do("GET", "https://demo.example"+subscribePath+"?list=/programm", nil); w.Code != http.StatusNotFound ||
		!strings.Contains(w.Body.String(), "Hier gibt es nichts zu abonnieren.") {
		t.Errorf("an overview that offers no subscription: %d\n%s", w.Code, w.Body)
	}
	fx.lists["demo|/programm"] = Overview{Path: "/programm", Title: "Programm"}
	page := fx.do("GET", "https://demo.example"+subscribePath+"?list=/programm&email=ada@example.org", nil)
	if body := page.Body.String(); page.Code != 200 || !strings.Contains(body, "„Programm“") ||
		!strings.Contains(body, `name="list" value="/programm"`) || !strings.Contains(body, `value="ada@example.org"`) ||
		!strings.Contains(body, `data-bits="16"`) || !strings.Contains(body, `href="/programm"`) ||
		!strings.Contains(body, `value="soon" checked`) || !strings.Contains(body, "Wöchentlich: montagmorgens") {
		t.Errorf("the form: %d\n%s", page.Code, body)
	}
	// a form from another site is refused, on a page with the title of the form
	foreign := httptest.NewRequest("POST", "https://demo.example"+subscribePath, strings.NewReader("list=%2Fprogramm"))
	foreign.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	foreign.Header.Set("Sec-Fetch-Site", "cross-site")
	refused := httptest.NewRecorder()
	fx.mux.ServeHTTP(refused, foreign)
	if body := refused.Body.String(); refused.Code != http.StatusForbidden || !strings.Contains(body, "<title>Per E-Mail abonnieren") ||
		!strings.Contains(body, "Die Anfrage kam von einer anderen Seite") {
		t.Errorf("a form from another site: %d\n%s", refused.Code, body)
	}
	for _, list := range []string{"programm", "//evil.example/x", "/-/account/", "/programm?x=1"} {
		if w := fx.do("GET", "https://demo.example"+subscribePath+"?list="+url.QueryEscape(list), nil); w.Code != 404 {
			t.Errorf("%s: %d", list, w.Code)
		}
	}

	if w := fx.subscribe("demo.example", fx.subscribeForm("demo.example", "/programm", "Ada@Example.org", "Ada")); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Ein Link zum Bestätigen des Abos ist") {
		t.Fatalf("subscribing: %d\n%s", w.Code, w.Body)
	}
	if got := strings.Join(*fx.events, ","); got != "demo subscribe "+subscribePath {
		t.Errorf("the subscription is no event of the visitor statistics: %s", got)
	}
	sent := fx.outbox.Sent()
	if len(sent) != 1 || sent[0].To != "ada@example.org" || sent[0].Subject != "Bestätigen Sie Ihr Abo von Programm bei Site demo" ||
		!strings.Contains(sent[0].Text, "Guten Tag Ada,") {
		t.Fatalf("the e-mail: %+v", sent)
	}
	found := subscribeLink.FindStringSubmatch(sent[0].Text)
	if found == nil || !strings.HasPrefix(found[0], "https://demo.example/") {
		t.Fatalf("no link: %s", sent[0].Text)
	}
	// as HTML, the link is a button that says what it does
	if button := `<a href="` + html.EscapeString(found[0]) + `" style=`; !strings.Contains(sent[0].HTML, button) ||
		!strings.Contains(sent[0].HTML, ">Abo bestätigen</a></td></tr></tbody></table>") {
		t.Errorf("no button %s in the HTML:\n%s", button, sent[0].HTML)
	}
	if fx.subscribed("/programm", "ada@example.org") {
		t.Error("subscribed before confirming")
	}
	if w := fx.do("GET", found[0], nil); w.Code != 200 || !strings.Contains(w.Body.String(), "Ja, abonnieren") ||
		fx.subscribed("/programm", "ada@example.org") {
		t.Errorf("opening the link: %d %v\n%s", w.Code, fx.subscribed("/programm", "ada@example.org"), w.Body)
	}
	if w := fx.do("POST", "https://blog.example"+subscribePath+"/confirm", url.Values{"token": {found[1]}}); w.Code != http.StatusGone {
		t.Errorf("the link on another site: %d", w.Code)
	}
	confirmed := fx.service.cfg.Now().UTC()
	if w := fx.do("POST", "https://demo.example"+subscribePath+"/confirm", url.Values{"token": {found[1]}}); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Fertig: ada@example.org bekommt eine E-Mail") {
		t.Fatalf("confirming: %d\n%s", w.Code, w.Body)
	}
	subscribers, err := fx.store.Subscribers(t.Context(), "demo", "/programm")
	if err != nil || len(subscribers) != 1 || subscribers[0].Name != "Ada" || !subscribers[0].ConfirmedAt.Equal(confirmed) ||
		subscribers[0].Weekly {
		t.Fatalf("the subscribers: %+v %v", subscribers, err)
	}
	if w := fx.do("POST", "https://demo.example"+subscribePath+"/confirm", url.Values{"token": {found[1]}}); w.Code != 200 {
		t.Errorf("confirming twice: %d", w.Code)
	}

	if w := fx.subscribe("demo.example", fx.subscribeForm("demo.example", "/programm", "ada@example.org", "")); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Ein Link zum Bestätigen des Abos ist") || len(fx.outbox.Sent()) != 1 {
		t.Errorf("subscribing again: %d, %d e-mails\n%s", w.Code, len(fx.outbox.Sent()), w.Body)
	}
	fx.pass(time.Hour) // the limit per address
	weekly := fx.subscribeForm("demo.example", "/programm", "ada@example.org", "")
	weekly.Set("rhythm", "weekly")
	if w := fx.subscribe("demo.example", weekly); w.Code != 200 || len(fx.outbox.Sent()) != 2 {
		t.Fatalf("subscribing once a week: %d, %d e-mails\n%s", w.Code, len(fx.outbox.Sent()), w.Body)
	}
	found = subscribeLink.FindStringSubmatch(fx.outbox.Sent()[1].Text)
	if w := fx.do("GET", found[0], nil); !strings.Contains(w.Body.String(), "jeden Montagmorgen eine E-Mail") {
		t.Errorf("the link once a week:\n%s", w.Body)
	}
	if w := fx.do("POST", "https://demo.example"+subscribePath+"/confirm", url.Values{"token": {found[1]}}); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Fertig: ada@example.org bekommt jeden Montagmorgen eine E-Mail") {
		t.Fatalf("confirming once a week: %d\n%s", w.Code, w.Body)
	}
	if ada, err := fx.store.Subscriber(t.Context(), "demo", "/programm", "ada@example.org"); err != nil || !ada.Weekly ||
		!ada.ConfirmedAt.Equal(confirmed) {
		t.Errorf("once a week, with the first consent: %+v %v", ada, err)
	}
	form := fx.subscribeForm("demo.example", "/programm", "bob@example.org", "")
	form.Set("website", "https://spam.example")
	if w := fx.subscribe("demo.example", form); w.Code != 200 || len(fx.outbox.Sent()) != 2 {
		t.Errorf("a program subscribing: %d, %d e-mails", w.Code, len(fx.outbox.Sent()))
	}

	off, err := fx.service.UnsubscribeLink(fx.sites["demo.example"], "", "/programm", "ada@example.org")
	if err != nil || !strings.HasPrefix(off, "https://demo.example/-/subscribe/unsubscribe?token=") {
		t.Fatalf("the link to unsubscribe: %s %v", off, err)
	}
	if w := fx.do("GET", off, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "Abo beenden") ||
		!fx.subscribed("/programm", "ada@example.org") {
		t.Errorf("opening the link to unsubscribe: %d\n%s", w.Code, w.Body)
	}
	// RFC 8058: the mail program posts to the link itself, from no page
	r := httptest.NewRequest("POST", off, strings.NewReader("List-Unsubscribe=One-Click"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	fx.mux.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "bekommt keine E-Mails mehr") || fx.subscribed("/programm", "ada@example.org") {
		t.Errorf("unsubscribing with one click: %d\n%s", w.Code, w.Body)
	}
	if w := fx.do("POST", "https://demo.example"+subscribePath+"/unsubscribe", url.Values{"token": {"forged"}}); w.Code != http.StatusGone {
		t.Errorf("a forged link: %d", w.Code)
	}
	fx.addressless("visitor subscribed")
}

// fakeFeed is the feed of the overviews of the tests: what entries holds, as long as the overview offers it.
type fakeFeed struct {
	mu         sync.Mutex
	entries    []Entry
	offered    bool
	newsletter bool   // it sends its entries whole
	footer     string // what its e-mails say of their sender
}

func (f *fakeFeed) set(offered bool, ids ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.offered, f.entries = offered, nil
	for _, id := range ids {
		f.entries = append(f.entries, Entry{
			ID: id, Title: "Titel " + id, Link: "https://demo.example/programm/" + id, Text: "Sa., 14. November\n\nText " + id,
		})
	}
}

func (f *fakeFeed) read(_ context.Context, _ *site.Site, list string) (*Feed, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.offered || list != "/programm" {
		return nil, ErrNotOffered
	}
	return &Feed{
		Site: "Site demo", Title: "Programm", Link: "https://demo.example/programm",
		Entries: slices.Clone(f.entries), Newsletter: f.newsletter, Footer: f.footer,
	}, nil
}

func (fx *fixture) announcer(feed *fakeFeed) *Announcer {
	sites := []*site.Site{fx.sites["demo.example"], fx.sites["blog.example"]}
	return &Announcer{
		Service: fx.service, Sites: func() []*site.Site { return sites }, Feed: feed.read, PerMinute: 60000,
	}
}

func (fx *fixture) addSubscriber(email, name string, weekly bool) {
	fx.t.Helper()
	if _, err := fx.store.AddSubscriber(fx.t.Context(), "demo", "/programm", Subscriber{
		Email: email, Name: name, ConfirmedAt: fx.service.cfg.Now(), Weekly: weekly,
	}); err != nil {
		fx.t.Fatal(err)
	}
}

func (fx *fixture) listState() *ListState {
	fx.t.Helper()
	lists, err := fx.store.Lists(fx.t.Context(), "demo")
	if err != nil || len(lists) != 1 {
		fx.t.Fatalf("the overviews: %v %v", lists, err)
	}
	return lists[0]
}

// An overview that offers the subscription is looked at from then on, before anybody subscribed: what it shows then
// goes to nobody, and what goes live later is new, for a subscriber who came a moment before it as well.
func TestAnOverviewBeginsWhenItOffersTheSubscription(t *testing.T) {
	fx := newFixture(t)
	ctx, demo := t.Context(), fx.sites["demo.example"]
	feed := &fakeFeed{}
	feed.set(true, "old")
	announcer := fx.announcer(feed)
	announcer.Overviews = func(_ context.Context, st *site.Site) ([]string, error) {
		if st.Name == "demo" {
			return []string{"/programm"}, nil
		}
		return nil, nil
	}
	announcer.Check(ctx)
	if state := fx.listState(); !state.Started || state.Soon.Announced["old"].IsZero() || len(state.Sent) != 0 {
		t.Fatalf("before the first subscriber: %+v", state)
	}
	// the first subscriber, and before the next look a new entry
	fx.addSubscriber("ada@example.org", "Ada", false)
	feed.set(true, "new", "old")
	announcer.Check(ctx)
	if waiting := fx.listState().Soon.Waiting; len(waiting) != 1 || waiting[0].ID != "new" {
		t.Fatalf("the new entry waits: %+v", waiting)
	}
	for id, want := range map[string]string{"old": IssueKnown, "new": IssueWaiting} {
		if state, err := fx.service.IssueOf(ctx, demo, "/programm", Entry{ID: id}); err != nil || state.State != want {
			t.Errorf("%s: %+v %v", id, state, err)
		}
	}
	fx.pass(16 * time.Minute)
	announcer.Check(ctx)
	announcer.Deliver(ctx)
	if sent := fx.outbox.Sent(); len(sent) != 1 || sent[0].To != "ada@example.org" ||
		!strings.Contains(sent[0].Text, "Titel new") || strings.Contains(sent[0].Text, "Titel old") {
		t.Errorf("the e-mail: %+v", sent)
	}
}

// The entries of an overview at its first look count as announced; new ones wait, a quarter of an hour from the first,
// and then go to every subscriber in one e-mail, in the order of the overview, with the links to unsubscribe in the
// text and in the header. An entry taken off before is not announced; an address unsubscribed meanwhile gets nothing;
// an overview that offers the subscription again begins afresh.
func TestNewEntriesAreAnnounced(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	feed := &fakeFeed{}
	feed.set(true, "a", "b")
	fx.addSubscriber("ada@example.org", "Ada", false)
	fx.addSubscriber("bob@example.org", "", false)
	announcer := fx.announcer(feed)
	queued := func() int {
		names, err := fx.store.Queued(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(names)
	}

	announcer.Check(ctx)
	if state := fx.listState(); !state.Started || !state.Offered || len(state.Soon.Announced) != 2 || state.Title != "Programm" ||
		queued() != 0 {
		t.Fatalf("the first look: %+v, %d queued", state, queued())
	}
	feed.set(true, "c", "a", "b")
	announcer.Check(ctx)
	fx.pass(10 * time.Minute)
	feed.set(true, "c", "d", "a", "b")
	announcer.Check(ctx)
	if state := fx.listState(); len(state.Soon.Waiting) != 2 || queued() != 0 {
		t.Fatalf("waiting: %+v, %d queued", state.Soon.Waiting, queued())
	}
	fx.pass(6 * time.Minute)
	announcer.Check(ctx)
	state := fx.listState()
	if len(state.Soon.Waiting) != 0 || len(state.Sent) != 1 || state.Sent[0].Entries != 2 || state.Sent[0].Recipients != 2 ||
		state.Sent[0].Weekly || queued() != 1 {
		t.Fatalf("after a quarter of an hour: %+v, %d queued", state, queued())
	}
	announcer.Deliver(ctx)
	sent := fx.outbox.Sent()
	if len(sent) != 2 || queued() != 0 {
		t.Fatalf("delivered: %d e-mails, %d queued", len(sent), queued())
	}
	ada := sent[0]
	if ada.To != "ada@example.org" || ada.Subject != "2 neue Einträge in „Programm“ – Site demo" ||
		!strings.Contains(ada.Text, "Guten Tag Ada,\n\nneu in „Programm“ bei Site demo:\n\n"+
			"Titel c\nSa., 14. November\nText c\nhttps://demo.example/programm/c\n\nTitel d\n") ||
		!strings.Contains(ada.Text, "Alle Einträge:\nhttps://demo.example/programm\n") {
		t.Errorf("the e-mail:\n%s\n%s", ada.Subject, ada.Text)
	}
	// as HTML: each entry with its title as a link, the overview and the link to end it with their names
	for _, want := range []string{
		`<html lang="de">`, ">Titel c · Titel d</div>", `<a href="https://demo.example/programm/c"`, ">Titel c</a></h2>",
		"Sa., 14. November<br/>Text c</p>", "Alle Einträge:<br/>", `>Programm</a></p>`, ">Abo beenden</a></p>",
	} {
		if !strings.Contains(ada.HTML, want) {
			t.Errorf("no %s in the HTML:\n%s", want, ada.HTML)
		}
	}
	header := map[string]string{}
	for _, field := range ada.Header {
		header[field[0]] = field[1]
	}
	off := strings.Trim(header["List-Unsubscribe"], "<>")
	if !strings.HasPrefix(off, "https://demo.example/-/subscribe/unsubscribe?token=") || !strings.Contains(ada.Text, off) ||
		header["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" || !strings.HasSuffix(header["List-Id"], ".demo.example>") {
		t.Errorf("the header: %v", ada.Header)
	}
	if sent[1].To != "bob@example.org" || !strings.Contains(sent[1].Text, "Guten Tag,\n") {
		t.Errorf("the second e-mail: %+v", sent[1])
	}

	announcer.Check(ctx)
	fx.pass(20 * time.Minute)
	announcer.Check(ctx)
	if queued() != 0 {
		t.Error("announced twice")
	}

	feed.set(true, "e", "f", "c", "d", "a", "b")
	announcer.Check(ctx)
	feed.set(true, "e", "c", "d", "a", "b") // f is taken off again
	if _, err := fx.store.RemoveSubscriber(ctx, "demo", "/programm", "bob@example.org"); err != nil {
		t.Fatal(err)
	}
	fx.pass(16 * time.Minute)
	announcer.Check(ctx)
	announcer.Deliver(ctx)
	sent = fx.outbox.Sent()[2:]
	if len(sent) != 1 || sent[0].To != "ada@example.org" || sent[0].Subject != "Neu: Titel e – Site demo" ||
		strings.Contains(sent[0].Text, "Titel f") {
		t.Errorf("one new entry: %+v", sent)
	}

	feed.set(false, "e", "c")
	announcer.Check(ctx)
	if state := fx.listState(); state.Offered || state.Started {
		t.Errorf("no longer offered: %+v", state)
	}
	feed.set(true, "g", "e", "c")
	announcer.Check(ctx)
	fx.pass(20 * time.Minute)
	announcer.Check(ctx)
	if queued() != 0 {
		t.Error("what came while the overview offered no subscription is announced")
	}
}

// A subscriber who chose once a week gets the new entries gathered until Monday morning in the time zone of the site,
// at the first look after it; one who chose soon gets them a quarter of an hour after they appear, as ever.
func TestWeeklySubscribersGetTheNewEntriesOnMondayMorning(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	at := func(day, hour, minute int) { // in November 2026, in UTC: the time zone of the site demo
		fx.clock.Store(time.Date(2026, time.November, day, hour, minute, 0, 0, time.UTC).UnixNano())
	}
	queued := func() int {
		names, err := fx.store.Queued(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(names)
	}
	feed := &fakeFeed{}
	feed.set(true, "a")
	fx.addSubscriber("ada@example.org", "Ada", true)
	fx.addSubscriber("bob@example.org", "Bob", false)
	announcer := fx.announcer(feed)

	at(4, 10, 0) // a Wednesday
	announcer.Check(ctx)
	feed.set(true, "b", "a")
	announcer.Check(ctx)
	at(4, 10, 16)
	announcer.Check(ctx)
	at(5, 18, 0)
	feed.set(true, "c", "b", "a")
	announcer.Check(ctx)
	at(5, 18, 16)
	announcer.Check(ctx)
	announcer.Deliver(ctx)
	if sent := fx.outbox.Sent(); len(sent) != 2 || sent[0].To != "bob@example.org" || sent[1].To != "bob@example.org" ||
		sent[0].Subject != "Neu: Titel b – Site demo" || sent[1].Subject != "Neu: Titel c – Site demo" {
		t.Fatalf("soon after: %+v", sent)
	}
	at(9, 7, 59) // Monday
	announcer.Check(ctx)
	if state := fx.listState(); len(state.Weekly.Waiting) != 2 || len(state.Soon.Waiting) != 0 || queued() != 0 {
		t.Fatalf("before Monday at 8: %+v, %d queued", state, queued())
	}
	at(9, 8, 1)
	announcer.Check(ctx)
	if state := fx.listState(); len(state.Weekly.Waiting) != 0 || queued() != 1 || !state.Sent[0].Weekly ||
		state.Sent[0].Recipients != 1 {
		t.Fatalf("Monday at 8: %+v, %d queued", state, queued())
	}
	announcer.Deliver(ctx)
	if sent := fx.outbox.Sent()[2:]; len(sent) != 1 || sent[0].To != "ada@example.org" ||
		sent[0].Subject != "2 neue Einträge in „Programm“ – Site demo" {
		t.Fatalf("the weekly e-mail: %+v", sent)
	}

	at(9, 9, 0)
	feed.set(true, "d", "c", "b", "a")
	announcer.Check(ctx)
	at(9, 9, 16)
	announcer.Check(ctx)
	announcer.Deliver(ctx)
	at(15, 23, 0)
	announcer.Check(ctx)
	if queued() != 0 || len(fx.outbox.Sent()) != 4 {
		t.Errorf("before the next Monday: %d queued, %d sent", queued(), len(fx.outbox.Sent()))
	}
	at(16, 8, 0)
	announcer.Check(ctx)
	if queued() != 1 {
		t.Error("not sent on the next Monday")
	}

	cet := time.FixedZone("CET", 3600)
	for _, moment := range []struct{ now, want time.Time }{
		{time.Date(2026, 11, 9, 6, 59, 0, 0, time.UTC), time.Date(2026, 11, 2, 7, 0, 0, 0, time.UTC)},
		{time.Date(2026, 11, 9, 7, 0, 0, 0, time.UTC), time.Date(2026, 11, 9, 7, 0, 0, 0, time.UTC)},
		{time.Date(2026, 11, 8, 23, 30, 0, 0, time.UTC), time.Date(2026, 11, 2, 7, 0, 0, 0, time.UTC)},
		{time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC), time.Date(2026, 11, 9, 7, 0, 0, 0, time.UTC)},
	} {
		if got := lastWeekly(moment.now, cet); !got.Equal(moment.want) {
			t.Errorf("lastWeekly(%s) = %s, want %s", moment.now, got.UTC(), moment.want)
		}
	}
}

// A visitor who is signed in subscribes with the address of the account, which is confirmed: with one click, on the
// form and on the page of the account, which shows the overviews to subscribe to and those subscribed to, in which
// rhythm, and changes or ends them. The subscriptions are in the data of the account, move with it to a new address
// and go with it.
func TestASignedInVisitorSubscribesWithOneClick(t *testing.T) {
	fx := newFixture(t)
	fx.lists["demo|/programm"] = Overview{Path: "/programm", Title: "Programm"}
	fx.lists["demo|/neues"] = Overview{Path: "/neues", Title: "Neues"}
	session := fx.signedIn("ada@example.org", "Ada")
	sent := len(fx.outbox.Sent())
	account := func() string {
		t.Helper()
		w := fx.do("GET", "https://demo.example/-/account/", nil, session)
		if w.Code != 200 {
			t.Fatalf("the account: %d", w.Code)
		}
		return w.Body.String()
	}
	pressed := func(body, rhythm string) int {
		return strings.Count(body, `value="`+rhythm+`" aria-pressed="true"`)
	}
	if body := account(); !strings.Contains(body, "E-Mail-Abos") || !strings.Contains(body, `href="/programm">Programm</a>`) ||
		strings.Count(body, `name="do" value="subscription"`) != 2 || pressed(body, "off") != 2 ||
		pressed(body, "soon")+pressed(body, "weekly") != 0 {
		t.Errorf("the overviews on the page of the account:\n%s", body)
	}
	form := fx.do("GET", "https://demo.example"+subscribePath+"?list=/programm&email=Ada@example.org", nil, session)
	if body := form.Body.String(); form.Code != 200 || !strings.Contains(body, "Die E-Mails gehen an ada@example.org.") ||
		!strings.Contains(body, `value="weekly"`) || !strings.Contains(body, `action="/-/account/"`) ||
		!strings.Contains(body, `name="do" value="subscription"`) ||
		strings.Contains(body, "data-pow") {
		t.Errorf("the form for a visitor signed in: %d\n%s", form.Code, body)
	}
	if other := fx.do("GET", "https://demo.example"+subscribePath+"?list=/programm&email=bob@example.org", nil, session); !strings.Contains(other.Body.String(), "data-pow") {
		t.Errorf("another address is confirmed by a link:\n%s", other.Body)
	}

	subscribe := func(list, rhythm string) *httptest.ResponseRecorder {
		return fx.act("demo.example", "subscription", url.Values{"list": {list}, "rhythm": {rhythm}},
			session)
	}
	weekly := func(list, email string) bool {
		subscriber, err := fx.store.Subscriber(t.Context(), "demo", list, email)
		if err != nil {
			t.Fatalf("%s of %s: %v", email, list, err)
		}
		return subscriber.Weekly
	}
	if w := subscribe("/programm", "weekly"); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Fertig: ada@example.org bekommt jeden Montagmorgen eine E-Mail") ||
		!fx.subscribed("/programm", "ada@example.org") || !weekly("/programm", "ada@example.org") || len(fx.outbox.Sent()) != sent {
		t.Fatalf("subscribing: %d, %d e-mails\n%s", w.Code, len(fx.outbox.Sent())-sent, w.Body)
	}
	if w := subscribe("/nothing", "soon"); w.Code != http.StatusNotFound {
		t.Errorf("an overview that offers nothing: %d", w.Code)
	}
	if w := subscribe("/neues", "often"); w.Code != http.StatusBadRequest {
		t.Errorf("no rhythm: %d", w.Code)
	}
	if w := fx.act("demo.example", "subscription", url.Values{"list": {"/neues"}, "rhythm": {"soon"}}); w.Code != http.StatusSeeOther {
		t.Errorf("without a sign-in: %d", w.Code)
	}
	if body := account(); pressed(body, "weekly") != 1 || pressed(body, "off") != 1 {
		t.Errorf("subscribed on the page of the account:\n%s", body)
	}
	if w := subscribe("/programm", "soon"); w.Code != 200 || !strings.Contains(w.Body.String(), "Fertig: ada@example.org bekommt eine E-Mail") ||
		weekly("/programm", "ada@example.org") {
		t.Errorf("soon after instead: %d\n%s", w.Code, w.Body)
	}
	var data struct {
		Subscriptions []exportedSubscription `json:"subscriptions"`
	}
	export := fx.do("GET", "https://demo.example/-/account/?export", nil, session)
	if err := json.Unmarshal(export.Body.Bytes(), &data); err != nil || len(data.Subscriptions) != 1 ||
		data.Subscriptions[0].List != "/programm" || data.Subscriptions[0].ConfirmedAt.IsZero() || data.Subscriptions[0].Weekly {
		t.Errorf("the data: %v %s", err, export.Body)
	}

	delete(fx.lists, "demo|/programm") // offered no more: it stays on the page, to end it
	if body := account(); strings.Contains(body, `href="/programm"`) || !strings.Contains(body, "Abbestellen") ||
		pressed(body, "off") != 1 {
		t.Errorf("an overview that offers no subscription any more:\n%s", body)
	}
	if w := subscribe("/programm", "off"); w.Code != 200 || !strings.Contains(w.Body.String(), "bekommt keine E-Mails mehr") ||
		fx.subscribed("/programm", "ada@example.org") {
		t.Fatalf("unsubscribing: %d\n%s", w.Code, w.Body)
	}

	subscribe("/neues", "weekly")
	if w := fx.act("demo.example", "email",
		url.Values{"email": {"ada@new.example"}, "password": {"a good password"}}, session); w.Code != 200 {
		t.Fatalf("a new address: %d", w.Code)
	}
	token := fx.token("verify")
	if w := fx.act("demo.example", "verify", url.Values{"token": {token}}); w.Code != 200 {
		t.Fatalf("confirming it: %d", w.Code)
	}
	fx.service.Wait()
	if fx.subscribed("/neues", "ada@example.org") || !fx.subscribed("/neues", "ada@new.example") ||
		!weekly("/neues", "ada@new.example") {
		t.Error("the subscription did not move to the new address, in its rhythm")
	}
	if w := fx.act("demo.example", "delete", url.Values{"password": {"a good password"}}, session); w.Code != 200 {
		t.Fatalf("deleting the account: %d", w.Code)
	}
	if fx.subscribed("/neues", "ada@new.example") {
		t.Error("the subscription stays with the account deleted")
	}
}

// flaky sends like an outbox, but fails for the addresses in fail, as often as they say (-1: it refuses them for
// good).
type flaky struct {
	mail.Outbox
	mu   sync.Mutex
	fail map[string]int
}

func (f *flaky) Send(ctx context.Context, msg mail.Message) error {
	f.mu.Lock()
	times := f.fail[msg.To]
	if times > 0 {
		f.fail[msg.To]--
	}
	f.mu.Unlock()
	switch {
	case times < 0:
		return fmt.Errorf("recipient: %w: 550 no such mailbox", mail.ErrRefused)
	case times > 0:
		return errors.New("connection refused")
	}
	return f.Outbox.Send(ctx, msg)
}

// When the mail server fails, the rest of the outbox waits and is tried again later, from where it stopped; an address
// the server refuses for good is skipped; an announcement older than a week is dropped.
func TestTheOutboxWaitsForTheMailServer(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	sender := &flaky{fail: map[string]int{"ada@example.org": 1, "bob@example.org": -1}}
	fx.service.cfg.Mail = sender
	announcer := fx.announcer(&fakeFeed{})
	item := &Announcement{
		Site: "demo", List: "/programm", SiteTitle: "Site demo", Title: "Programm", Created: fx.service.cfg.Now(),
		Entries: []Entry{{ID: "a", Title: "Titel a", Link: "https://demo.example/programm/a"}},
	}
	for _, email := range []string{"ada@example.org", "bob@example.org", "cy@example.org"} {
		fx.addSubscriber(email, "", false)
		item.To = append(item.To, Subscriber{Email: email})
	}
	if err := fx.store.Queue(ctx, item); err != nil {
		t.Fatal(err)
	}
	announcer.Deliver(ctx)
	names, _ := fx.store.Queued(ctx)
	if len(names) != 1 || len(sender.Sent()) != 0 {
		t.Fatalf("after a failure: %v, %d sent", names, len(sender.Sent()))
	}
	if got, _ := fx.store.ReadQueued(ctx, names[0]); got.Next != 0 || got.Failures != 1 || got.Retry.IsZero() {
		t.Errorf("what the outbox keeps: %+v", got)
	}
	announcer.Deliver(ctx)
	if len(sender.Sent()) != 0 {
		t.Error("tried again at once")
	}
	fx.pass(3 * time.Minute)
	announcer.Deliver(ctx)
	if sent := sender.Sent(); len(sent) != 2 || sent[0].To != "ada@example.org" || sent[1].To != "cy@example.org" {
		t.Errorf("sent: %+v", sent)
	}
	if names, _ := fx.store.Queued(ctx); len(names) != 0 {
		t.Errorf("still in the outbox: %v", names)
	}

	item.Created, item.Next = fx.service.cfg.Now().Add(-8*24*time.Hour), 0
	if err := fx.store.Queue(ctx, item); err != nil {
		t.Fatal(err)
	}
	announcer.Deliver(ctx)
	if names, _ := fx.store.Queued(ctx); len(names) != 0 || len(sender.Sent()) != 2 {
		t.Errorf("an old announcement: %v, %d sent", names, len(sender.Sent()))
	}
}

// The text of an entry is shortened at a space, a line for each paragraph.
func TestTheTextOfAnEntryIsShort(t *testing.T) {
	long := strings.Repeat("Wort ", 200)
	lines := entryLines(Entry{Title: "Titel", Link: "https://x.example/a", Text: "Sa., 14.  November\n\n" + long})
	if len(lines) != 2 || lines[0] != "Sa., 14. November" || !strings.HasSuffix(lines[1], "Wort …") ||
		len([]rune(lines[0]+lines[1])) > maxText+2 {
		t.Errorf("%q", lines)
	}
}
