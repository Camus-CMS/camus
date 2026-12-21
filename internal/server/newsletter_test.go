package server_test

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// An article overview that sends its articles whole is a newsletter: it offers no rhythm, the dry run of a publish
// names the e-mails it would send, the editor of an article learns what became of it and sees it as an e-mail (also
// in a test to themselves), and a new article goes out whole to the subscribers once live, with a link to it on the
// website and the footer of the overview. A change of it later is not sent again.
func TestANewsletterSendsANewArticleWhole(t *testing.T) {
	env := newEnv(t)
	port, mails := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s, announce_delay: 1s}\n"+
		"mail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/updates.yaml", "type: article-list\ntitle: Updates\nfields:\n  source: /updates\n  subscribe: true\n"+
		"  newsletter: true\n  mail_footer: \"Demo Club, 1 Market Street\"\n")
	env.write("sites/demo/updates/old.yaml", "type: article\ntitle: Old\nfields: {date: \"2026-11-01T10:00\", body: Old news.}\n")
	editorial := env.handler("editorial") // the one that sends
	publish := func() {
		t.Helper()
		if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
			t.Fatalf("publish: %d %s", w.Code, w.Body)
		}
	}
	publish()
	live := env.handler("live")
	browser := func(r *http.Request) { r.Host = "demo.example"; r.Header.Set("Accept", "text/html") }
	eventually(t, "live up", func() bool { return do(live, "GET", "/", browser).Header().Get("X-Camus-Release") != "" })
	next := func() string {
		t.Helper()
		select {
		case text := <-mails:
			return strings.ReplaceAll(text, "\r\n", "\n")
		case <-time.After(10 * time.Second):
			t.Fatal("no e-mail")
			return ""
		}
	}

	page := do(live, "GET", "/-/subscribe?list=/updates", browser)
	if body := page.Body.String(); page.Code != 200 || strings.Contains(body, `value="weekly"`) {
		t.Fatalf("the form of a newsletter: %d\n%s", page.Code, body)
	}
	stamp, nonce := solveForm(t, page.Body.String())
	time.Sleep(3100 * time.Millisecond) // a person takes a while to fill the form
	form := url.Values{
		"form": {stamp}, "pow": {nonce}, "list": {"/updates"}, "email": {"ada@example.org"}, "rhythm": {"weekly"},
	}
	if w := do(live, "POST", "/-/subscribe", form.Encode(), asForm); w.Code != 200 {
		t.Fatalf("subscribing: %d\n%s", w.Code, w.Body)
	}
	link := regexp.MustCompile(`https://demo\.example/-/subscribe/confirm\?token=(\S+)`).FindStringSubmatch(next())
	if link == nil {
		t.Fatal("no link in the e-mail")
	}
	if w := do(live, "POST", "/-/subscribe/confirm", url.Values{"token": {link[1]}}.Encode(), asForm); w.Code != 200 {
		t.Fatalf("confirming: %d\n%s", w.Code, w.Body)
	}
	eventuallyWithin(t, 10*time.Second, "the editorial server takes in the overview", func() bool {
		lists := jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/subscriptions", asEditor))["subscriptions"].([]any)
		return len(lists) == 1 && lists[0].(map[string]any)["title"] == "Updates"
	})
	if me := jsonBody(t, do(editorial, "GET", "/_camus/api/me", asEditor)); fmt.Sprint(me["newsletters"]) != "map[delay_minutes:1]" {
		t.Errorf("what the UI learns: %v", me["newsletters"])
	}
	states := func(page string) string {
		t.Helper()
		w := do(editorial, "GET", "/_camus/api/sites/demo/subscriptions/issue?page="+url.QueryEscape(page), asEditor)
		if w.Code != 200 {
			t.Fatalf("the state of %s: %d %s", page, w.Code, w.Body)
		}
		return fmt.Sprint(jsonBody(t, w)["newsletters"])
	}
	if got := states("/sites/demo/updates/old.yaml"); got !=
		"[map[list:/updates state:known subscribers:1 title:Updates]]" {
		t.Errorf("an article the overview showed before: %s", got)
	}
	if got := states("/sites/demo/updates.yaml"); got != "[]" {
		t.Errorf("the overview itself: %s", got)
	}

	env.write("sites/demo/updates/letter.yaml", "type: article\ntitle: A long letter\nfields:\n"+
		"  date: \"2026-11-19T10:00\"\n  teaser: In short\n  body: \"The whole text, with [more](ref:/updates/old).\"\n")
	if got := states("/sites/demo/updates/letter.yaml"); got !=
		"[map[list:/updates state:new subscribers:1 title:Updates]]" {
		t.Errorf("a new article: %s", got)
	}
	sample := jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/subscriptions/issue/sample?page=%2Fsites%2Fdemo%2Fupdates%2Fletter.yaml", asEditor))
	if text, _ := sample["text"].(string); sample["subject"] != "A long letter – demo" ||
		!strings.Contains(text, "View it on the website: https://demo.example/updates/letter\n\nA long letter\n\nIn short\n\n"+
			"The whole text, with more (https://demo.example/updates/old).") ||
		!strings.HasSuffix(text, "\n\nDemo Club, 1 Market Street\n") {
		t.Errorf("the sample: %v", sample)
	}
	if w := do(editorial, "GET", "/_camus/api/sites/demo/subscriptions/issue/sample?page=%2Fsites%2Fdemo%2Fupdates%2Fletter.yaml&as=html", asEditor); w.Code != 200 ||
		w.Header().Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") ||
		!strings.Contains(w.Body.String(), ">A long letter</h1>") {
		t.Errorf("the sample as a page: %d %v\n%.300s", w.Code, w.Header(), w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/sites/demo/subscriptions/issue/sample?page=%2Fsites%2Fdemo%2Fupdates.yaml", asEditor); w.Code != http.StatusConflict {
		t.Errorf("the sample of a page that is no entry: %d %s", w.Code, w.Body)
	}
	withAddress := func(r *http.Request) { asEditor(r); r.Header.Set("X-Auth-Request-Email", "eva@example.org") }
	do(editorial, "GET", "/_camus/api/me", withAddress) // Camus sees the address the gateway names
	if w := do(editorial, "POST", "/_camus/api/sites/demo/subscriptions/issue/sample",
		`{"page": "/sites/demo/updates/letter.yaml", "list": "/updates"}`, withAddress); w.Code != 200 {
		t.Fatalf("the test: %d %s", w.Code, w.Body)
	}
	if test := next(); !strings.Contains(test, "In short") || !strings.Contains(test, ">A long letter</h1>") {
		t.Errorf("the test e-mail:\n%s", test)
	}

	dry := jsonBody(t, do(editorial, "POST", "/_camus/api/publish", `{"dry_run": true}`, asAdmin))
	if got := fmt.Sprint(dry["mailings"]); got != "[map[list:/updates list_title:Updates page:/sites/demo/updates/letter.yaml "+
		"site:demo subscribers:1 title:A long letter]]" {
		t.Errorf("the dry run: %s", got)
	}
	publish()
	letter := next()
	for _, want := range []string{
		"View it on the website: https://demo.example/updates/letter", "In short", "Demo Club, 1 Market Street",
		`<p class="browser"`, `<h1 class="title"`, ">A long letter</h1>", `href="https://demo.example/updates/old"`,
	} {
		if !strings.Contains(letter, want) {
			t.Errorf("no %s in the e-mail:\n%s", want, letter)
		}
	}
	eventuallyWithin(t, 10*time.Second, "the editor learns it went", func() bool { // to whom: once it was delivered
		got := states("/sites/demo/updates/letter.yaml")
		return strings.Contains(got, "state:sent") && strings.Contains(got, "delivered:")
	})
	if got := states("/sites/demo/updates/letter.yaml"); !strings.Contains(got, "delivered:1") ||
		!strings.Contains(got, "entry:https://demo.example/updates/letter") {
		t.Errorf("the article went: %s", got)
	}

	env.write("sites/demo/updates/letter.yaml", "type: article\ntitle: A long letter\nfields:\n"+
		"  date: \"2026-11-19T10:00\"\n  teaser: In short, improved\n")
	if dry := jsonBody(t, do(editorial, "POST", "/_camus/api/publish", `{"dry_run": true}`, asAdmin)); fmt.Sprint(dry["mailings"]) != "[]" {
		t.Errorf("a correction is to be sent: %v", dry["mailings"])
	}
	publish()
	select {
	case again := <-mails:
		t.Errorf("a correction went again:\n%s", again)
	case <-time.After(3 * time.Second):
	}
}

// The announcements look at the first release once it is live, as at every later one, also on an editorial server that
// started without any: what its overviews show then is known and goes to nobody. They had looked at the empty state
// first (every live.poll_interval) and took it for the first release; the real one was no switch from one release to
// another, and waited for their next round, a minute later.
func TestTheAnnouncementsLookAtTheFirstReleaseOnceItIsLive(t *testing.T) {
	env := newEnv(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\nmail: {from: noreply@demo.example}\n", t.TempDir()))
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/updates.yaml", "type: article-list\ntitle: Updates\nfields:\n  source: /updates\n"+
		"  subscribe: true\n  newsletter: true\n")
	env.write("sites/demo/updates/old.yaml", "type: article\ntitle: Old\nfields: {date: \"2026-11-01T10:00\"}\n")
	editorial := env.handler("editorial")
	time.Sleep(200 * time.Millisecond) // the server runs a while without a release (live.poll_interval: 20ms)
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	state := func() string {
		w := do(editorial, "GET", "/_camus/api/sites/demo/subscriptions/issue?page=/sites/demo/updates/old.yaml",
			asEditor)
		return fmt.Sprint(jsonBody(t, w)["newsletters"])
	}
	eventuallyWithin(t, 10*time.Second, "the article the overview shows known", func() bool {
		return state() == "[map[list:/updates state:known subscribers:0 title:Updates]]"
	})
}
