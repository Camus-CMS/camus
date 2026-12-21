package visitor

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/site"
)

// fakeIssues is the view "mail" of the entries of the tests: the same page for each, with a link, a video and a
// script; failing makes every read fail, broken that of the entries it names.
type fakeIssues struct {
	mu      sync.Mutex
	failing bool
	broken  map[string]bool
	read    []string
}

func (f *fakeIssues) issue(_ context.Context, _ *site.Site, link string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.read = append(f.read, link)
	name := strings.TrimPrefix(link, "https://demo.example/programm/")
	if f.failing || f.broken[name] {
		return "", errors.New("the page cannot be read")
	}
	return `<h1 class="title">Titel ` + name + `</h1><p data-x="1">Der ganze Text von ` + name +
		`, mit <a href="/mehr">mehr</a>.</p><video src="film.mp4"></video><script>alert(1)</script>`, nil
}

func (f *fakeIssues) set(failing bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failing = failing
}

// A newsletter sends each new entry whole, in an e-mail of its own, to every subscriber whatever their rhythm, once
// it waited a quarter of an hour; the oldest first. The e-mail is the page in its view "mail" fit for an e-mail (full
// addresses, no script, a link for the video), with a link to the page above it and, below the link that ends the
// subscription, the footer of the overview. An entry taken off before goes to nobody, a changed one is not sent again,
// and while a page cannot be read nothing goes out. The overview remembers each e-mail, and how it went.
func TestANewsletterSendsEachNewEntryWhole(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	feed := &fakeFeed{newsletter: true, footer: "Kulturverein Demo e.V.\r\nAm Markt 1, 12345 Demo"}
	feed.set(true, "a", "b")
	fx.addSubscriber("ada@example.org", "Ada", false)
	fx.addSubscriber("bob@example.org", "", true) // weekly: a newsletter does not wait a week
	issues := &fakeIssues{}
	announcer := fx.announcer(feed)
	announcer.Issue = issues.issue
	st := fx.sites["demo.example"]
	queued := func() int {
		names, err := fx.store.Queued(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(names)
	}
	stateOf := func(id string) IssueState {
		t.Helper()
		state, err := fx.service.IssueOf(ctx, st, "/programm", Entry{ID: id, Link: "https://demo.example/programm/" + id})
		if err != nil {
			t.Fatal(err)
		}
		return state
	}

	announcer.Check(ctx)
	if got := stateOf("a"); got.State != IssueKnown || got.Subscribers != 2 {
		t.Errorf("an entry of the first look: %+v", got)
	}
	if got := stateOf("c"); got.State != IssueNew {
		t.Errorf("an entry not yet live: %+v", got)
	}
	feed.set(true, "c", "a", "b")
	announcer.Check(ctx)
	fx.pass(10 * time.Minute)
	feed.set(true, "d", "x", "c", "a", "b")
	announcer.Check(ctx)
	if got := stateOf("c"); got.State != IssueWaiting {
		t.Errorf("an entry that is live: %+v", got)
	}
	fx.pass(6 * time.Minute)
	feed.set(true, "d", "c", "a", "b") // x is taken off again
	announcer.Check(ctx)
	if queued() != 1 || len(issues.read) != 1 || issues.read[0] != "https://demo.example/programm/c" {
		t.Fatalf("after a quarter of an hour, only c: %d queued, read %v", queued(), issues.read)
	}
	announcer.Deliver(ctx)
	sent := fx.outbox.Sent()
	if len(sent) != 2 || sent[0].To != "ada@example.org" || sent[1].To != "bob@example.org" {
		t.Fatalf("the e-mails of c: %+v", sent)
	}
	ada := sent[0]
	if ada.Kind != "newsletter" || ada.Subject != "Titel c – Site demo" {
		t.Errorf("the e-mail: %s %q", ada.Kind, ada.Subject)
	}
	for _, want := range []string{
		"Im Browser ansehen: https://demo.example/programm/c\n\nTitel c\n\nDer ganze Text von c, mit mehr " +
			"(https://demo.example/mehr).\n\nAuf der Website ansehen (https://demo.example/programm/c)\n\n-- \n" +
			"Sie bekommen diese E-Mail, weil Sie „Programm“ bei Site demo abonniert haben.",
		"\n\nKulturverein Demo e.V.\nAm Markt 1, 12345 Demo\n",
	} {
		if !strings.Contains(ada.Text, want) {
			t.Errorf("no %q in the text:\n%s", want, ada.Text)
		}
	}
	for _, want := range []string{
		`<p class="browser"`, `href="https://demo.example/programm/c"`, ">Im Browser ansehen</a></p>",
		`<div class="content"`, ">Titel c</h1>", `href="https://demo.example/mehr"`, `<p class="web-only"`,
		">Auf der Website ansehen</a></p>", "Kulturverein Demo e.V.",
	} {
		if !strings.Contains(ada.HTML, want) {
			t.Errorf("no %s in the HTML:\n%s", want, ada.HTML)
		}
	}
	for _, unwanted := range []string{"<script", "alert(1)", "<video", "data-x"} {
		if strings.Contains(ada.HTML, unwanted) {
			t.Errorf("%s in the HTML:\n%s", unwanted, ada.HTML)
		}
	}
	header := map[string]string{}
	for _, field := range ada.Header {
		header[field[0]] = field[1]
	}
	if off := strings.Trim(header["List-Unsubscribe"], "<>"); off == "" || !strings.Contains(ada.Text, off) {
		t.Errorf("the header: %v", ada.Header)
	}
	got := stateOf("c")
	if got.State != IssueSent || got.Sent == nil || got.Sent.Title != "Titel c" || got.Sent.Recipients != 2 ||
		got.Sent.Delivered != 2 || got.Sent.Refused != 0 || got.Sent.Done.IsZero() || got.Sent.Dropped {
		t.Errorf("c went: %+v %+v", got, got.Sent)
	}
	if got := stateOf("x"); got.State != IssueNew {
		t.Errorf("an entry taken off before it went: %+v", got)
	}

	// d cannot be read: it waits, and goes once it can
	issues.set(true)
	fx.pass(10 * time.Minute)
	announcer.Check(ctx)
	if got := stateOf("d"); queued() != 0 || got.State != IssueWaiting ||
		got.Failed != "the e-mail of https://demo.example/programm/d: the page cannot be read" {
		t.Fatalf("a page that cannot be read: %d queued, %+v", queued(), got)
	}
	issues.set(false)
	feed.entries[1].Text = "Sa., 14. November\n\nverbessert" // a correction of c
	announcer.Check(ctx)
	announcer.Deliver(ctx)
	sent = fx.outbox.Sent()[2:]
	if len(sent) != 2 || sent[0].Subject != "Titel d – Site demo" || sent[1].Subject != sent[0].Subject {
		t.Fatalf("the e-mails of d: %+v", sent)
	}
	fx.pass(20 * time.Minute)
	announcer.Check(ctx)
	if queued() != 0 {
		t.Error("a correction went again")
	}
	lists, err := fx.service.Lists(ctx, st)
	if err != nil || len(lists) != 1 || len(lists[0].Sent) != 2 || lists[0].Sent[0].Entry != "https://demo.example/programm/d" {
		t.Errorf("what the overview remembers: %+v %v", lists, err)
	}
}

// An entry whose e-mail cannot be made holds up no other: the next one goes, and it waits, with the reason, until it
// can be made.
func TestAnEntryOfANewsletterThatCannotBeMadeHoldsUpNoOther(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	feed := &fakeFeed{newsletter: true}
	feed.set(true, "a")
	fx.addSubscriber("ada@example.org", "Ada", false)
	issues := &fakeIssues{broken: map[string]bool{"b": true}}
	announcer := fx.announcer(feed)
	announcer.Issue = issues.issue
	st := fx.sites["demo.example"]
	stateOf := func(id string) IssueState {
		t.Helper()
		state, err := fx.service.IssueOf(ctx, st, "/programm", Entry{ID: id, Link: "https://demo.example/programm/" + id})
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	subjects := func() (out []string) {
		for _, msg := range fx.outbox.Sent() {
			out = append(out, msg.Subject)
		}
		return out
	}

	announcer.Check(ctx)
	feed.set(true, "c", "b", "a") // b is older than c
	announcer.Check(ctx)
	fx.pass(16 * time.Minute)
	announcer.Check(ctx)
	announcer.Deliver(ctx)
	if got := subjects(); len(got) != 1 || got[0] != "Titel c – Site demo" {
		t.Fatalf("c goes without b: %v", got)
	}
	if got := stateOf("b"); got.State != IssueWaiting || !strings.Contains(got.Failed, "the page cannot be read") {
		t.Errorf("b waits, and says why: %+v", got)
	}
	if got := stateOf("c"); got.State != IssueSent {
		t.Errorf("c: %+v", got)
	}
	failed := func() int {
		announcer.mu.Lock()
		defer announcer.mu.Unlock()
		return announcer.failedIssues[st.Name]
	}
	if got := failed(); got != 1 {
		t.Errorf("the gauge counts b: %d", got)
	}

	issues.mu.Lock()
	issues.broken = nil
	issues.mu.Unlock()
	announcer.Check(ctx)
	announcer.Deliver(ctx)
	if got := subjects(); len(got) != 2 || got[1] != "Titel b – Site demo" {
		t.Fatalf("b goes once it can be made: %v", got)
	}
	if got := stateOf("b"); got.State != IssueSent || got.Failed != "" {
		t.Errorf("b: %+v", got)
	}
	if got := failed(); got != 0 {
		t.Errorf("none waits any longer: %d", got)
	}
}

// The sample of an entry of a newsletter is its e-mail from the HTML given, as a subscriber gets it.
func TestTheSampleOfANewsletterIsTheEntryWhole(t *testing.T) {
	fx := newFixture(t)
	st := fx.sites["demo.example"]
	entry := NewsletterEntry{
		List: "/programm",
		Feed: Feed{
			Site: "Site demo", Title: "Programm", Link: "https://demo.example/programm", Newsletter: true,
			Footer: "Kulturverein Demo e.V.",
		},
		Entry: Entry{ID: "c", Title: "Titel c", Link: "https://demo.example/programm/c"},
	}
	msg, err := fx.service.SampleIssue(t.Context(), st, entry, `<p>Der <img src="bild.jpg" alt="Bild"> Text</p>`,
		Subscriber{Email: "ada@example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Subject != "Titel c – Site demo" || !strings.Contains(msg.Text, "\n\nDer Text\n\n") ||
		!strings.Contains(msg.HTML, `src="https://demo.example/programm/bild.jpg"`) ||
		!strings.HasSuffix(msg.Text, "\n\nKulturverein Demo e.V.\n") {
		t.Errorf("the sample:\n%s\n%s\n%s", msg.Subject, msg.Text, msg.HTML)
	}
}

// A newsletter offers no rhythm: its form has none, and whoever asks for once a week gets each entry as it comes.
func TestANewsletterOffersNoRhythm(t *testing.T) {
	fx := newFixture(t)
	fx.lists["demo|/programm"] = Overview{Path: "/programm", Title: "Programm", Newsletter: true}
	page := fx.do("GET", "https://demo.example"+subscribePath+"?list=/programm", nil)
	if body := page.Body.String(); page.Code != 200 || strings.Contains(body, `value="weekly"`) ||
		strings.Contains(body, "Wöchentlich") {
		t.Errorf("the form: %d\n%s", page.Code, body)
	}
	weekly := fx.subscribeForm("demo.example", "/programm", "ada@example.org", "")
	weekly.Set("rhythm", "weekly")
	if w := fx.subscribe("demo.example", weekly); w.Code != 200 || len(fx.outbox.Sent()) != 1 {
		t.Fatalf("subscribing once a week: %d, %d e-mails\n%s", w.Code, len(fx.outbox.Sent()), w.Body)
	}
	found := subscribeLink.FindStringSubmatch(fx.outbox.Sent()[0].Text)
	if w := fx.do("POST", "https://demo.example"+subscribePath+"/confirm", url.Values{"token": {found[1]}}); w.Code != 200 ||
		strings.Contains(w.Body.String(), "Montagmorgen") {
		t.Errorf("confirming: %d\n%s", w.Code, w.Body)
	}
	subscriber, err := fx.store.Subscriber(t.Context(), "demo", "/programm", "ada@example.org")
	if err != nil || subscriber.Weekly {
		t.Errorf("the subscriber: %+v %v", subscriber, err)
	}
}
