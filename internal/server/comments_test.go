package server_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// commentsSite is a site that takes comments on its articles.
const commentsSite = "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n" +
	"comments: {types: [article], rules: Stay kind.}\n"

// A visitor comments below an article of the live site: the page, which a cache may keep, holds the block with the
// form; the script asks the live server for the stamp and posts the comment to the page; a guest's comment counts once
// the link of the e-mail confirms it, and waits. The editorial server lists it for whoever moderates the site, who
// approves it and replies as the site, and the live page shows both, the reply marked; a deletion takes the reply off.
func TestAVisitorCommentsBelowAnArticle(t *testing.T) {
	env := newEnv(t)
	port, mails := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/demo.yaml", commentsSite)
	env.write("sites/demo/news/hello.yaml", "type: article\ntitle: Hello\nmeta: {date: 2026-12-01}\n")
	env.write("sites/demo/news/other.yaml", "type: article\ntitle: Other\nmeta: {comments: closed}\n")
	env.write("sites/demo/about.yaml", "type: page\ntitle: About\n")
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	live := env.handler("live")
	browser := func(r *http.Request) { r.Host = "demo.example"; r.Header.Set("Accept", "text/html") }
	eventually(t, "live up", func() bool { return do(live, "GET", "/", browser).Header().Get("X-Camus-Release") != "" })

	other := do(live, "GET", "/news/other", browser)
	for _, want := range []string{
		`<section class="comments" id="comments"`, "No comments yet.", "Comments on this page are closed.",
		`<script src="/-/comments/comments.js" defer></script>`,
	} {
		if !strings.Contains(other.Body.String(), want) {
			t.Errorf("the closed article lacks %q:\n%s", want, other.Body)
		}
	}
	if cc := other.Header().Get("Cache-Control"); !strings.HasPrefix(cc, "public") {
		t.Errorf("the page with its comments is not kept: %s", cc)
	}
	if about := do(live, "GET", "/about", browser).Body.String(); strings.Contains(about, "comments") {
		t.Errorf("a page of another type shows comments:\n%s", about)
	}
	if script := do(live, "GET", "/-/comments/comments.js", browser); script.Code != 200 ||
		!strings.Contains(script.Body.String(), "camusProof") {
		t.Errorf("the script: %d", script.Code)
	}

	state := do(live, "GET", "/-/comments/state?page=%2Fnews%2Fhello&lang=en", browser)
	var stamp struct{ Stamp string }
	if err := json.Unmarshal(state.Body.Bytes(), &stamp); err != nil || stamp.Stamp == "" {
		t.Fatalf("the state: %d %s", state.Code, state.Body)
	}
	time.Sleep(3100 * time.Millisecond) // a person takes a while to write
	form := url.Values{
		"form": {stamp.Stamp}, "pow": {proof(stamp.Stamp)}, "website": {""}, "name": {"Ada"},
		"email": {"ada@example.org"}, "text": {"Is the concert on Friday?"},
	}
	posted := do(live, "POST", "/news/hello?comment", form.Encode(), asForm)
	if posted.Code != 200 || !strings.Contains(posted.Body.String(), `"state":"confirm"`) {
		t.Fatalf("posting the comment: %d %s", posted.Code, posted.Body)
	}
	var confirm string
	select {
	case text := <-mails:
		found := regexp.MustCompile(`/news/hello\?comment-confirm=(\S+)#comments`).FindStringSubmatch(text)
		if found == nil {
			t.Fatalf("the e-mail has no link:\n%s", text)
		}
		confirm, _ = url.QueryUnescape(found[1])
	case <-time.After(10 * time.Second):
		t.Fatal("no e-mail")
	}
	confirmed := do(live, "POST", "/news/hello?comment", url.Values{"do": {"confirm"}, "token": {confirm}}.Encode(),
		asForm)
	if !strings.Contains(confirmed.Body.String(), `"state":"waiting"`) {
		t.Fatalf("confirming: %d %s", confirmed.Code, confirmed.Body)
	}

	listed := do(editorial, "GET", "/_camus/api/sites/demo/comments?state=waiting", asAdmin)
	var waiting struct {
		Comments []struct {
			ID, Page, Name, Address, PageTitle string `json:",omitempty"`
		} `json:"comments"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &waiting); err != nil || len(waiting.Comments) != 1 ||
		!strings.Contains(listed.Body.String(), `"address":"ada@example.org"`) ||
		!strings.Contains(listed.Body.String(), `"page_title":"Hello"`) {
		t.Fatalf("the comments that wait: %d %s", listed.Code, listed.Body)
	}
	id := waiting.Comments[0].ID
	agent := mcpSession(t, editorial, asAdmin, "")
	byAgent, _, failed := callTool(t, agent, "list_visitor_comments", map[string]any{"site": "demo"})
	if failed || byAgent["total"] != float64(1) || !strings.Contains(asJSON(byAgent), `"name":"Ada"`) ||
		strings.Contains(asJSON(byAgent), "ada@example.org") {
		t.Errorf("the comments that wait, for an agent: %v", byAgent)
	}
	if w := do(editorial, "GET", "/_camus/api/sites/demo/comments", func(r *http.Request) {
		r.Header.Set("X-Auth-Request-User", "eve")
		r.Header.Set("X-Auth-Request-Groups", "editor")
	}); w.Code != http.StatusForbidden {
		t.Errorf("an editor who does not publish lists the comments: %d", w.Code)
	}
	// the role moderator moderates the comments, and sees nothing of the content
	asModerator := func(r *http.Request) {
		r.Header.Set("X-Auth-Request-User", "mia")
		r.Header.Set("X-Auth-Request-Groups", "moderator")
	}
	if w := do(editorial, "GET", "/_camus/api/sites/demo/comments?state=reported", asModerator); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `"comments":[]`) {
		t.Errorf("a moderator lists the comments reported: %d %s", w.Code, w.Body)
	}
	if me := do(editorial, "GET", "/_camus/api/me", asModerator).Body.String(); !strings.Contains(me,
		`"moderates":true`) || !strings.Contains(me, `"editor":false`) {
		t.Errorf("what a moderator learns of themselves: %s", me)
	}
	if sites := do(editorial, "GET", "/_camus/api/sites", asModerator); sites.Code != 200 ||
		!strings.Contains(sites.Body.String(), `"moderates":true`) {
		t.Errorf("the sites of a moderator: %d %s", sites.Code, sites.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/models/sites/demo/news/hello.yaml", asModerator); w.Code !=
		http.StatusForbidden {
		t.Errorf("a moderator reads a page: %d", w.Code)
	}
	if w := do(editorial, "PATCH", "/_camus/api/sites/demo/comments/"+id,
		`{"page": "/news/hello", "state": "shown"}`, asModerator); w.Code != 200 {
		t.Fatalf("approving: %d %s", w.Code, w.Body)
	}
	reply := do(editorial, "POST", "/_camus/api/sites/demo/comments/"+id+"/replies",
		`{"page": "/news/hello", "text": "Yes, at eight."}`, asAdmin)
	if reply.Code != http.StatusCreated {
		t.Fatalf("replying: %d %s", reply.Code, reply.Body)
	}

	page := do(live, "GET", "/news/hello", browser).Body.String()
	for _, want := range []string{
		`<span class="comment-name">Ada</span>`, "Is the concert on Friday?", "comment-reply comment-site",
		"Yes, at eight.", `<p class="comment-rules">Stay kind.</p>`, `action="/news/hello?comment"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the article lacks %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, "ada@example.org") {
		t.Errorf("the article shows the address of the guest:\n%s", page)
	}

	var answered struct{ ID string }
	_ = json.Unmarshal(reply.Body.Bytes(), &answered)
	if w := do(editorial, "DELETE", "/_camus/api/sites/demo/comments/"+answered.ID+"?page=%2Fnews%2Fhello",
		asAdmin); w.Code != http.StatusNoContent {
		t.Fatalf("deleting the reply: %d %s", w.Code, w.Body)
	}
	if shown := do(editorial, "GET", "/_camus/api/sites/demo/comments?state=shown", asAdmin).Body.String(); strings.
		Contains(shown, "Yes, at eight.") || !strings.Contains(shown, "Is the concert") {
		t.Errorf("the comments that show after the deletion: %s", shown)
	}

	refuse := map[string]any{"site": "demo", "id": id, "page": "/news/hello", "action": "refuse"}
	if _, text, failed := callTool(t, agent, "moderate_visitor_comment", refuse); !failed ||
		!strings.Contains(text, "spam") {
		t.Errorf("refusing without a reason: %s", text)
	}
	refuse["reason"] = "rules"
	if refused, text, failed := callTool(t, agent, "moderate_visitor_comment", refuse); failed ||
		refused["done"] != "refuse" || !strings.Contains(asJSON(refused), `"state":"refused"`) {
		t.Errorf("an agent refuses the comment: %v %s", refused, text)
	}
	if refused, _, _ := callTool(t, agent, "list_visitor_comments", map[string]any{
		"site": "demo", "state": "refused",
	}); refused["total"] != float64(1) {
		t.Errorf("the comments refused, for an agent: %v", refused)
	}
}

// proof is the proof of work of a stamp: the first number for which the SHA-256 of "<stamp>:<n>" begins with 16 zero
// bits.
func proof(stamp string) string {
	for n := 0; ; n++ {
		if sum := sha256.Sum256([]byte(stamp + ":" + strconv.Itoa(n))); sum[0] == 0 && sum[1] == 0 {
			return strconv.Itoa(n)
		}
	}
}
