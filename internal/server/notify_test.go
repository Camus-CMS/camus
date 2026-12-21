package server_test

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// syncBuffer is a log the test reads while the server writes it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// logged is an e-mail the server wrote to its log (without mail.smtp).
type logged struct{ to, subject, text string }

var logField = regexp.MustCompile(`(\w+)=("(?:[^"\\]|\\.)*"|\S+)`)

// mailsOf reads the e-mails from the log.
func mailsOf(logs *syncBuffer) []logged {
	var out []logged
	for _, line := range strings.Split(logs.String(), "\n") {
		if !strings.Contains(line, "e-mail not sent") {
			continue
		}
		fields := map[string]string{}
		for _, m := range logField.FindAllStringSubmatch(line, -1) {
			value := m[2]
			if unquoted, err := strconv.Unquote(value); err == nil {
				value = unquoted
			}
			fields[m[1]] = value
		}
		out = append(out, logged{to: fields["to"], subject: fields["subject"], text: fields["text"]})
	}
	return out
}

// mailsTo are the e-mails to an address.
func mailsTo(all []logged, address string) []logged {
	var out []logged
	for _, m := range all {
		if strings.Contains(m.to, "<"+address+">") {
			out = append(out, m)
		}
	}
	return out
}

// notifyConfig sends the e-mails of the editorial server to the log.
const notifyConfig = "mail: {from: \"Camus <camus@example.org>\", per_minute: 60000}\n" +
	"editorial: {url: \"https://editorial.example.org\"}\n"

// notifyEnv is the built-in login with e-mails (to the log), an administrator rosa, editors with addresses, and paula,
// a publisher without the role editor; extra is more configuration.
func notifyEnv(t *testing.T, extra ...string) (http.Handler, *syncBuffer, map[string]*http.Cookie) {
	t.Helper()
	t.Setenv("CAMUS_ADMIN_USER", "rosa")
	t.Setenv("CAMUS_ADMIN_PASSWORD", "a long password")
	env := localEnv(t, localOpts)
	env.configure(notifyConfig + strings.Join(extra, ""))
	logs := &syncBuffer{}
	editorial := env.handlerLog("editorial", logs)
	rosa, _ := loginAs(t, editorial, "rosa", "a long password")
	sessions := map[string]*http.Cookie{"rosa": rosa}
	for name, roles := range map[string]string{
		"nina": `["editor"]`, "karin": `["editor"]`, "rita": `["editor"]`, "petra": `["editor", "publisher"]`,
		"paula": `["publisher"]`,
	} {
		w := do(editorial, "POST", "/_camus/api/users", `{"username":"`+name+`","roles":`+roles+
			`,"email":"`+name+`@example.org","password":"a long password"}`, withSession(rosa))
		if w.Code != 201 {
			t.Fatalf("create %s: %d %s", name, w.Code, w.Body)
		}
		first, _ := loginAs(t, editorial, name, "a long password")
		w = do(editorial, "POST", "/_camus/auth/password", `{"current":"a long password","new":"my own password"}`,
			withSession(first))
		if w.Code != 204 {
			t.Fatalf("password of %s: %d", name, w.Code)
		}
		sessions[name] = cookieOf(w)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", `{"message":"Start"}`, withSession(rosa)); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	return editorial, logs, sessions
}

// The reviewers of a workspace hear of what its members submit; whoever submitted a request, and the managers of the
// workspace, hear what became of it; who switched a kind of e-mails off gets none of it.
func TestWhoDecidesAboutARequestAndWhoSubmittedItHearOfItByEMail(t *testing.T) {
	editorial, logs, as := notifyEnv(t)
	w := do(editorial, "POST", "/_camus/api/workspaces", `{"name": "news", "title": "News", "site": "demo",
		"paths": ["/news"], "users": ["nina", "karin"], "managers": {"users": ["karin"]},
		"reviewers": {"users": ["rita"]}}`, withSession(as["rosa"]))
	if w.Code != 201 {
		t.Fatalf("workspace: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, withSession(as["nina"])); w.Code != 200 {
		t.Fatalf("enter: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PATCH", "/_camus/api/me/settings", `{"language": "de"}`, withSession(as["rita"])); w.Code != 200 {
		t.Fatalf("rita speaks German: %d %s", w.Code, w.Body)
	}
	var me struct {
		Mail struct{ Address string } `json:"mail"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", withSession(as["nina"])), &me)
	if me.Mail.Address != "nina@example.org" {
		t.Errorf("the address of nina's e-mails: %+v", me.Mail)
	}

	savePage(t, editorial, "a", "Article A (by Nina)", withSession(as["nina"]))
	submit := func() string {
		t.Helper()
		w := do(editorial, "POST", "/_camus/api/approvals", `{"message": "New articles", "sites": ["demo"]}`,
			withSession(as["nina"]))
		var request struct{ ID string }
		decodeJSON(t, w, &request)
		if w.Code != 201 || request.ID == "" {
			t.Fatalf("submit: %d %s", w.Code, w.Body)
		}
		return request.ID
	}
	id := submit()
	eventually(t, "the reviewer hears of the request", func() bool { return len(mailsOf(logs)) >= 1 })
	all := mailsOf(logs)
	asked := mailsTo(all, "rita@example.org")
	if len(all) != 1 || len(asked) != 1 || asked[0].subject != "Freigabe erbeten: New articles" ||
		!strings.Contains(asked[0].text, "nina bittet um die Freigabe von Änderungen aus dem Workspace „News“") ||
		!strings.Contains(asked[0].text, "https://editorial.example.org/_camus/ui/#/approvals/"+id) {
		t.Fatalf("only rita, its reviewer, may decide (not karin, its manager, nor petra, a publisher): %+v", all)
	}

	w = do(editorial, "POST", "/_camus/api/approvals/"+id+"/reject", `{"note": "Please name the source"}`,
		withSession(as["rita"]))
	if w.Code != 200 {
		t.Fatalf("reject: %d %s", w.Code, w.Body)
	}
	eventually(t, "the decision is told", func() bool { return len(mailsOf(logs)) >= 3 })
	all = mailsOf(logs)
	told, managed := mailsTo(all, "nina@example.org"), mailsTo(all, "karin@example.org")
	if len(all) != 3 || len(told) != 1 || told[0].subject != "Rejected: New articles" ||
		!strings.Contains(told[0].text, "rita rejected your request “New articles” from the workspace “News”.") ||
		!strings.Contains(told[0].text, "Why: Please name the source") {
		t.Fatalf("nina hears why: %+v", all)
	}
	if len(managed) != 1 || !strings.Contains(managed[0].text, "the request “New articles” of nina") {
		t.Errorf("karin, its manager, hears of it: %+v", managed)
	}

	// karin wants no more decisions; nina submits again, and rita approves
	if w := do(editorial, "PATCH", "/_camus/api/me/settings", `{"mail_off": {"decisions": true}}`,
		withSession(as["karin"])); w.Code != 200 || !strings.Contains(w.Body.String(), `"mail_off":{"approvals":false,"decisions":true,"tasks":false,"catalog":false,"overwritten":false,"comments":false}`) {
		t.Fatalf("karin switches them off: %d %s", w.Code, w.Body)
	}
	id = submit()
	eventually(t, "the second request", func() bool { return len(mailsOf(logs)) >= 4 })
	if w := do(editorial, "POST", "/_camus/api/approvals/"+id+"/approve", `{}`, withSession(as["rita"])); w.Code/100 != 2 {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	eventually(t, "the approval is told", func() bool { return len(mailsTo(mailsOf(logs), "nina@example.org")) >= 2 })
	all = mailsOf(logs)
	told = mailsTo(all, "nina@example.org")
	if told[1].subject != "Approved: New articles" || !strings.Contains(told[1].text, "It is live now.") {
		t.Errorf("nina hears it is live: %+v", told[1])
	}
	if got := mailsTo(all, "karin@example.org"); len(got) != 1 {
		t.Errorf("karin switched the decisions off: %+v", got)
	}

	// a request of the working tree goes to the publishers
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 2\n",
		withSession(as["rosa"])); w.Code != 204 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/approvals", `{"message": "Blog", "sites": ["blog"]}`,
		withSession(as["rosa"])); w.Code != 201 {
		t.Fatalf("submit the working tree: %d %s", w.Code, w.Body)
	}
	eventually(t, "the publisher hears of it", func() bool { return len(mailsTo(mailsOf(logs), "petra@example.org")) >= 1 })
	eventually(t, "so does a publisher without the role editor", func() bool {
		return len(mailsTo(mailsOf(logs), "paula@example.org")) >= 1
	})
	if got := mailsTo(mailsOf(logs), "rita@example.org"); len(got) != 2 {
		t.Errorf("rita is no publisher (she heard of the two requests of the workspace): %+v", got)
	}
}

// Whoever is given a task hears of it, and whoever created a task hears of the comments on it.
func TestWhoIsGivenATaskHearsOfItByEMail(t *testing.T) {
	editorial, logs, as := notifyEnv(t)
	w := do(editorial, "POST", "/_camus/api/tasks", `{"title": "Check the footer", "text": "The address is old.",
		"assignee": "nina", "due": "2026-12-01"}`, withSession(as["petra"]))
	var created struct{ ID string }
	decodeJSON(t, w, &created)
	if w.Code != 201 {
		t.Fatalf("task: %d %s", w.Code, w.Body)
	}
	eventually(t, "nina hears of her task", func() bool { return len(mailsOf(logs)) >= 1 })
	given := mailsTo(mailsOf(logs), "nina@example.org")
	if len(given) != 1 || given[0].subject != "A task for you: Check the footer" ||
		!strings.Contains(given[0].text, "petra gave you the task “Check the footer”, to be done by 2026-12-01.") ||
		!strings.Contains(given[0].text, "The address is old.") ||
		!strings.Contains(given[0].text, "https://editorial.example.org/_camus/ui/#/tasks?task="+created.ID) {
		t.Fatalf("the task: %+v", mailsOf(logs))
	}
	if w := do(editorial, "POST", "/_camus/api/tasks/"+created.ID+"/comments", `{"text": "I will do it tomorrow."}`,
		withSession(as["nina"])); w.Code != 200 {
		t.Fatalf("comment: %d %s", w.Code, w.Body)
	}
	eventually(t, "petra hears of the comment", func() bool { return len(mailsTo(mailsOf(logs), "petra@example.org")) >= 1 })
	commented := mailsTo(mailsOf(logs), "petra@example.org")
	if commented[0].subject != "Comment on “Check the footer”" ||
		!strings.Contains(commented[0].text, "nina wrote on the task “Check the footer”:\n\nI will do it tomorrow.") {
		t.Errorf("the comment: %+v", commented)
	}
	// given to karin by herself, nobody hears of it
	if w := do(editorial, "PATCH", "/_camus/api/tasks/"+created.ID, `{"assignee": "karin"}`, withSession(as["karin"])); w.Code != 200 {
		t.Fatalf("take it: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "PATCH", "/_camus/api/tasks/"+created.ID, `{"assignee": "rita"}`, withSession(as["karin"])); w.Code != 200 {
		t.Fatalf("give it on: %d %s", w.Code, w.Body)
	}
	eventually(t, "rita hears of it", func() bool { return len(mailsTo(mailsOf(logs), "rita@example.org")) >= 1 })
	all := mailsOf(logs)
	if len(mailsTo(all, "karin@example.org")) != 0 || len(all) != 3 ||
		!slices.ContainsFunc(all, func(m logged) bool { return strings.HasPrefix(m.text, "karin gave you the task") }) {
		t.Errorf("only rita: %+v", all)
	}
}

// Whom a comment mentions with an @ hears of it, with a link to its place in the editor; who took part in the
// conversation hears of the replies.
func TestWhoIsMentionedInACommentHearsOfIt(t *testing.T) {
	editorial, logs, as := notifyEnv(t)
	w := do(editorial, "POST", "/_camus/api/tasks", `{"text": "@nina, is this right? Not for @nobody.",
		"subject": "/sites/demo/news/a.yaml", "anchor": {"field": "fields.teaser", "quote": "Teaser A"}}`,
		withSession(as["petra"]))
	var created struct{ ID string }
	decodeJSON(t, w, &created)
	if w.Code != 201 {
		t.Fatalf("comment: %d %s", w.Code, w.Body)
	}
	eventually(t, "nina hears that she is mentioned", func() bool { return len(mailsOf(logs)) >= 1 })
	mentioned := mailsTo(mailsOf(logs), "nina@example.org")
	if len(mentioned) != 1 || mentioned[0].subject != "petra mentioned you: @nina, is this right? Not for @nobody." ||
		!strings.Contains(mentioned[0].text, "on the passage “Teaser A”:\n\n@nina, is this right?") ||
		!strings.Contains(mentioned[0].text,
			"https://editorial.example.org/_camus/ui/#/edit/sites/demo/news/a.yaml?comment="+created.ID) {
		t.Fatalf("the mention: %+v", mailsOf(logs))
	}
	reply := func(who, text string) string {
		t.Helper()
		w := do(editorial, "POST", "/_camus/api/tasks/"+created.ID+"/comments", `{"text": "`+text+`"}`,
			withSession(as[who]))
		var replied struct{ Log []struct{ ID string } }
		decodeJSON(t, w, &replied)
		if w.Code != 200 {
			t.Fatalf("reply of %s: %d %s", who, w.Code, w.Body)
		}
		return replied.Log[len(replied.Log)-1].ID
	}
	reply("nina", "Yes. @karin, @petra, please look.")
	eventually(t, "karin hears of the mention, petra of the reply", func() bool { return len(mailsOf(logs)) >= 3 })
	if got := mailsTo(mailsOf(logs), "karin@example.org"); len(got) != 1 || !strings.HasPrefix(got[0].subject, "nina mentioned you") {
		t.Errorf("karin is mentioned: %+v", got)
	}
	if got := mailsTo(mailsOf(logs), "petra@example.org"); len(got) != 1 || !strings.HasPrefix(got[0].subject, "Comment on") {
		t.Errorf("petra, who wrote the comment, hears of the reply once: %+v", got)
	}
	fine := reply("karin", "Fine with me.")
	eventually(t, "petra and nina hear of the reply", func() bool { return len(mailsOf(logs)) >= 5 })
	time.Sleep(50 * time.Millisecond)
	all := mailsOf(logs)
	if len(all) != 5 || len(mailsTo(all, "nina@example.org")) != 2 || len(mailsTo(all, "karin@example.org")) != 1 {
		t.Errorf("nina took part and hears of karin's reply; karin does not hear of her own: %+v", all)
	}

	// karin changes her reply: who is mentioned anew hears of it, nobody else
	edit := func(text string) {
		t.Helper()
		if w := do(editorial, "PATCH", "/_camus/api/tasks/"+created.ID+"/comments/"+fine, `{"text": "`+text+`"}`,
			withSession(as["karin"])); w.Code != 200 {
			t.Fatalf("change: %d %s", w.Code, w.Body)
		}
	}
	edit("Fine with me, @nina?")
	eventually(t, "nina hears that she is mentioned", func() bool { return len(mailsOf(logs)) >= 6 })
	edit("Fine with me, @nina and @petra?")
	eventually(t, "petra hears that she is mentioned", func() bool { return len(mailsOf(logs)) >= 7 })
	time.Sleep(50 * time.Millisecond)
	all = mailsOf(logs)
	if len(all) != 7 || !strings.HasPrefix(all[5].subject, "karin mentioned you") || len(mailsTo(all[5:6], "nina@example.org")) != 1 ||
		len(mailsTo(all[6:], "petra@example.org")) != 1 {
		t.Errorf("one mail to each who is mentioned anew: %+v", all[5:])
	}
}

// gate signs a request in through a gateway that also names the address and the name of the user.
func gate(user, roles, email, name string) func(*http.Request) {
	return func(r *http.Request) {
		as(user, roles)(r)
		r.Header.Set("X-Auth-Request-Email", email)
		r.Header.Set("X-Auth-Request-Name", name)
	}
}

// Whoever signs in through a gateway that names their address gets the e-mails, once Camus has seen them: with the
// roles and groups they had then.
func TestWhoSignsInThroughAGatewayGetsTheEMailsToTheAddressItNames(t *testing.T) {
	env := newEnv(t)
	cfg, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Replace(string(cfg), "groups_header: X-Auth-Request-Groups}",
		"groups_header: X-Auth-Request-Groups, name_header: X-Auth-Request-Name}", 1)
	if err := os.WriteFile(env.cfgPath, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	env.configure(notifyConfig)
	logs := &syncBuffer{}
	editorial := env.handlerLog("editorial", logs)
	if w := do(editorial, "POST", "/_camus/api/publish", `{"message":"Start"}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	w := do(editorial, "POST", "/_camus/api/workspaces", `{"name": "news", "title": "News", "site": "demo",
		"paths": ["/news"], "users": ["nina"], "managers": {"users": ["karin"]},
		"reviewers": {"users": ["rita"]}}`, asAdmin)
	if w.Code != 201 {
		t.Fatalf("workspace: %d %s", w.Code, w.Body)
	}
	nina := gate("nina", "editor", "Nina@Example.org", "Nina Neumann")
	rita := gate("rita", "editor", "rita@example.org", "Rita Roth")

	// rita was seen; karin, the manager, never was
	var me struct {
		Mail struct{ Address string } `json:"mail"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", rita), &me)
	if me.Mail.Address != "rita@example.org" {
		t.Errorf("the address of rita's e-mails: %+v", me.Mail)
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", asKarin), &me)
	if me.Mail.Address != "" {
		t.Errorf("the gateway names no address of karin: %+v", me.Mail)
	}
	if w := do(editorial, "PUT", "/_camus/api/workspace", `{"name": "news"}`, nina); w.Code != 200 {
		t.Fatalf("enter: %d %s", w.Code, w.Body)
	}
	savePage(t, editorial, "a", "Article A (by Nina)", nina)
	w = do(editorial, "POST", "/_camus/api/approvals", `{"message": "New articles", "sites": ["demo"]}`, nina)
	var request struct{ ID string }
	decodeJSON(t, w, &request)
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	eventually(t, "the reviewer hears of the request", func() bool { return len(mailsOf(logs)) >= 1 })
	asked := mailsTo(mailsOf(logs), "rita@example.org")
	if len(asked) != 1 || !strings.Contains(asked[0].to, "Rita Roth") ||
		!strings.Contains(asked[0].text, "Nina Neumann asks for the approval of changes from the workspace “News”") {
		t.Fatalf("rita hears of it: %+v", mailsOf(logs))
	}

	if w := do(editorial, "POST", "/_camus/api/approvals/"+request.ID+"/reject", `{"note": "Please name the source"}`,
		rita); w.Code != 200 {
		t.Fatalf("reject: %d %s", w.Code, w.Body)
	}
	eventually(t, "nina hears of it", func() bool { return len(mailsOf(logs)) >= 2 })
	all := mailsOf(logs)
	told := mailsTo(all, "nina@example.org")
	if len(all) != 2 || len(told) != 1 ||
		!strings.Contains(told[0].text, "Rita Roth rejected your request “New articles” from the workspace “News”.") {
		t.Errorf("nina, at the address in small letters, and not karin: %+v", all)
	}
}

// What waited in the queue of the e-mails when the editorial server stopped goes out once it starts again.
func TestTheEMailsThatWaitedWhenTheServerStoppedGoOutAfterItsStart(t *testing.T) {
	env := newEnv(t)
	queue := t.TempDir()
	waiting := `{"to": "Rita <rita@example.org>", "subject": "Approval requested: New articles", "text": "Hello",
		"kind": "request", "since": "` + time.Now().UTC().Format(time.RFC3339) + `"}`
	if err := os.WriteFile(filepath.Join(queue, "20261103T120000.000000000Z-000001.json"), []byte(waiting), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := os.ReadFile(env.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg = append(cfg, "mail: {from: \"Camus <camus@example.org>\", queue: {dir: "+queue+"}}\n"...)
	if err := os.WriteFile(env.cfgPath, cfg, 0o644); err != nil {
		t.Fatal(err)
	}
	logs := &syncBuffer{}
	env.handlerLog("editorial", logs)
	eventually(t, "the e-mail goes out", func() bool { return len(mailsTo(mailsOf(logs), "rita@example.org")) == 1 })
	if got := mailsOf(logs)[0]; got.subject != "Approval requested: New articles" || got.text != "Hello" {
		t.Errorf("as it waited: %+v", got)
	}
	eventually(t, "it is gone from the queue", func() bool {
		entries, err := os.ReadDir(queue)
		return err == nil && len(entries) == 0
	})
}

// While a request waits for an approval whose rule gives it deadlines, who may give it hears again once its reminder
// is due, and once it is overdue so does whoever the rule escalates to; each once, recorded in the log of the
// approvals. The UI shows when it is due, and that it is overdue.
func TestTheDeadlinesOfAnApprovalRemindAndEscalate(t *testing.T) {
	editorial, logs, as := notifyEnv(t, `
test_approval_rules:
  - prefix: /sites/demo/
    approvals:
      - {name: compliance, count: 1, roles: [compliance], remind: 1s, deadline: 3s, escalate: [heads]}
`)
	for name, roles := range map[string]string{"carla": `["editor", "compliance"]`, "hanna": `["heads"]`} {
		w := do(editorial, "POST", "/_camus/api/users", `{"username":"`+name+`","roles":`+roles+
			`,"email":"`+name+`@example.org","password":"a long password"}`, withSession(as["rosa"]))
		if w.Code != 201 {
			t.Fatalf("create %s: %d %s", name, w.Code, w.Body)
		}
	}
	savePage(t, editorial, "a", "Article A", withSession(as["nina"]))
	w := do(editorial, "POST", "/_camus/api/approvals", `{"message": "Zinsen", "sites": ["demo"]}`,
		withSession(as["nina"]))
	if w.Code != 201 {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	subjects := func(address string) []string {
		var out []string
		for _, m := range mailsTo(mailsOf(logs), address) {
			out = append(out, m.subject)
		}
		return out
	}
	// before its deadline, the UI says when it is due
	var listed struct {
		Open []struct {
			Required []struct {
				Name    string    `json:"name"`
				Due     time.Time `json:"due"`
				Overdue bool      `json:"overdue"`
			} `json:"required"`
			Reminded []string `json:"reminded"`
			Overdue  []string `json:"overdue"`
		} `json:"open"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/approvals", withSession(as["rosa"])), &listed)
	if len(listed.Open) != 1 || len(listed.Open[0].Required) != 1 || listed.Open[0].Required[0].Due.IsZero() ||
		listed.Open[0].Required[0].Overdue {
		t.Fatalf("before its deadline: %+v", listed)
	}

	eventuallyWithin(t, 6*time.Second, "carla is reminded", func() bool {
		return slices.Contains(subjects("carla@example.org"), "Still waiting for your approval: Zinsen")
	})
	eventuallyWithin(t, 6*time.Second, "it is overdue", func() bool {
		return slices.Contains(subjects("carla@example.org"), "Approval overdue: Zinsen") &&
			slices.Contains(subjects("hanna@example.org"), "Approval overdue: Zinsen")
	})
	time.Sleep(1500 * time.Millisecond) // nothing is told twice
	if got := subjects("carla@example.org"); fmt.Sprint(got) != "[Approval requested: Zinsen "+
		"Still waiting for your approval: Zinsen Approval overdue: Zinsen]" {
		t.Errorf("carla got %q", got)
	}
	if got := subjects("hanna@example.org"); fmt.Sprint(got) != "[Approval overdue: Zinsen]" {
		t.Errorf("hanna got %q", got)
	}
	for _, other := range []string{"nina", "petra", "paula", "rita"} {
		for _, subject := range subjects(other + "@example.org") {
			if strings.Contains(subject, "overdue") || strings.Contains(subject, "Still waiting") {
				t.Errorf("%s got %q", other, subject)
			}
		}
	}
	overdue := mailsTo(mailsOf(logs), "hanna@example.org")[0].text
	if !strings.Contains(overdue, "nina submitted changes for approval on ") ||
		!strings.Contains(overdue, "• compliance, due ") || !strings.Contains(overdue, "who may give it: carla") ||
		!strings.Contains(overdue, "https://editorial.example.org/_camus/ui/#/approvals/") {
		t.Errorf("the e-mail of the escalation:\n%s", overdue)
	}

	decodeJSON(t, do(editorial, "GET", "/_camus/api/approvals", withSession(as["rosa"])), &listed)
	request := listed.Open[0]
	if !request.Required[0].Overdue || fmt.Sprint(request.Reminded) != "[compliance]" ||
		fmt.Sprint(request.Overdue) != "[compliance]" {
		t.Errorf("overdue: %+v", request)
	}
}

// The administrators hear by e-mail of a newer version of what was installed from a catalog, of a version installed
// that its catalog withdrew, and again where it switches that version off, each once and in their language; the lists of the extensions and the menu show
// the news, and an update installed ends them.
func TestTheAdministratorsHearOfTheNewsOfTheCatalogs(t *testing.T) {
	cat := newTestCatalog(t)
	cat.add("tickets", tickets("1.0.0", nil))
	editorial, logs, as := notifyEnv(t, cat.source(), "  check: 1s\n")
	for name, language := range map[string]string{"ada": "en", "ute": "de"} {
		w := do(editorial, "POST", "/_camus/api/users", `{"username":"`+name+`","roles":["admin"],"email":"`+name+
			`@example.org","password":"a long password"}`, withSession(as["rosa"]))
		if w.Code != 201 {
			t.Fatalf("create %s: %d %s", name, w.Code, w.Body)
		}
		session, _ := loginAs(t, editorial, name, "a long password")
		if w := do(editorial, "PATCH", "/_camus/api/me/settings", `{"language":"`+language+`"}`,
			withSession(session)); w.Code != 200 {
			t.Fatalf("the language of %s: %d %s", name, w.Code, w.Body)
		}
	}
	source := cat.srv.URL + "/packages.json"
	install := func(version string) {
		t.Helper()
		body := fmt.Sprintf(`{"source":%q,"name":"tickets","version":%q}`, source, version)
		if w := do(editorial, "POST", "/_camus/api/catalog/install", body, withSession(as["rosa"])); w.Code != 201 {
			t.Fatalf("install %s: %d %s", version, w.Code, w.Body)
		}
	}
	install("1.0.0")
	mails := func(address string) []logged { return mailsTo(mailsOf(logs), address) }
	news := func() string {
		return do(editorial, "GET", "/_camus/api/catalog/news", withSession(as["rosa"])).Body.String()
	}

	cat.add("tickets", tickets("1.1.0", nil))
	eventuallyWithin(t, 6*time.Second, "ada hears of the new version", func() bool { return len(mails("ada@example.org")) == 1 })
	if m := mails("ada@example.org")[0]; m.subject != "New versions in the catalog" ||
		!strings.Contains(m.text, "• Tickets (extension): 1.0.0 → 1.1.0") ||
		!strings.Contains(m.text, "https://editorial.example.org/_camus/ui/#/extensions/catalog") {
		t.Errorf("the e-mail of the new version: %+v", m)
	}
	eventuallyWithin(t, 6*time.Second, "ute, in German", func() bool { return len(mails("ute@example.org")) == 1 })
	if m := mails("ute@example.org")[0]; m.subject != "Neue Versionen im Katalog" ||
		!strings.Contains(m.text, "• Tickets (Erweiterung): 1.0.0 → 1.1.0") {
		t.Errorf("the German e-mail: %+v", m)
	}
	if got := news(); !strings.Contains(got, `"name":"tickets"`) || !strings.Contains(got, `"update":"1.1.0"`) {
		t.Errorf("the news: %s", got)
	}
	if list := do(editorial, "GET", "/_camus/api/extensions", withSession(as["rosa"])).Body.String(); !strings.Contains(list, `"update":"1.1.0"`) {
		t.Errorf("the list of the extensions names the update: %s", list)
	}
	if w := do(editorial, "GET", "/_camus/api/catalog/news", withSession(as["nina"])); w.Code != 403 {
		t.Errorf("the news are for administrators: %d", w.Code)
	}

	cat.withdraw("tickets", "1.0.0", "breaks the form")
	eventuallyWithin(t, 6*time.Second, "ada hears of the withdrawal", func() bool { return len(mails("ada@example.org")) == 2 })
	if m := mails("ada@example.org")[1]; m.subject != "A version installed here was withdrawn" ||
		!strings.Contains(m.text, "• Tickets (extension) 1.0.0: breaks the form") ||
		strings.Contains(m.text, "1.0.0 → 1.1.0") {
		t.Errorf("the e-mail of the withdrawal, without the update told before: %+v", m)
	}
	time.Sleep(2500 * time.Millisecond) // nothing is told twice
	if got := len(mails("ada@example.org")); got != 2 {
		t.Errorf("told twice: %d e-mails", got)
	}
	for _, editor := range []string{"nina@example.org", "petra@example.org"} {
		for _, m := range mails(editor) {
			if strings.Contains(m.subject, "catalog") || strings.Contains(m.subject, "withdrawn") {
				t.Errorf("%s is no administrator: %+v", editor, m)
			}
		}
	}

	// The catalog switches the version withdrawn off as well: that is news again.
	cat.switchOff("tickets", "1.0.0", "steals passwords")
	eventuallyWithin(t, 6*time.Second, "ada hears of the switch-off", func() bool {
		return len(mails("ada@example.org")) == 3
	})
	if m := mails("ada@example.org")[2]; m.subject != "A version installed here was switched off" ||
		!strings.Contains(m.text, "• Tickets (extension) 1.0.0: steals passwords") ||
		!strings.Contains(m.text, "Switched off: the sites that use it are served without it") {
		t.Errorf("the e-mail of the switch-off: %+v", m)
	}
	eventuallyWithin(t, 6*time.Second, "ute hears of it in German", func() bool {
		got := mails("ute@example.org")
		return len(got) == 3 && got[2].subject == "Eine hier installierte Version wurde abgeschaltet"
	})
	if got := news(); !strings.Contains(got, `"switched_off":true`) {
		t.Errorf("the news name the switch-off: %s", got)
	}

	install("1.1.0")
	if got := news(); !strings.Contains(got, `"news":[]`) {
		t.Errorf("the update installed ends the news: %s", got)
	}
}

// Whoever collects a kind of e-mails gets none of it at once: /me says how many wait for the e-mail a day, and when it
// goes out; a time of day or a time zone that is none is refused.
func TestWhoCollectsTheTasksHearsOfThemOnceADay(t *testing.T) {
	editorial, logs, as := notifyEnv(t)
	for body, code := range map[string]int{
		`{"digest_at": "7"}`:                 422,
		`{"digest_zone": "Mars/Olympus"}`:    422,
		`{"mail_digest": {"tasks": "yes"}}`:  400,
		`{"mail_digest": {"weather": true}}`: 400,
	} {
		if w := do(editorial, "PATCH", "/_camus/api/me/settings", body, withSession(as["karin"])); w.Code != code {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	w := do(editorial, "PATCH", "/_camus/api/me/settings",
		`{"mail_digest": {"tasks": true}, "digest_at": "18:30", "digest_zone": "America/New_York"}`, withSession(as["karin"]))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"mail_digest":{"approvals":false,"decisions":false,"tasks":true,`) ||
		!strings.Contains(w.Body.String(), `"digest_at":"18:30","digest_zone":"America/New_York"`) {
		t.Fatalf("karin collects the tasks: %d %s", w.Code, w.Body)
	}
	for _, assignee := range []string{"karin", "nina"} { // one after the other: nina's comes after karin's would have
		if w := do(editorial, "POST", "/_camus/api/tasks", `{"title": "Plakat", "assignee": "`+assignee+`"}`,
			withSession(as["petra"])); w.Code != 201 {
			t.Fatalf("task for %s: %d %s", assignee, w.Code, w.Body)
		}
	}
	eventually(t, "nina hears of hers", func() bool { return len(mailsTo(mailsOf(logs), "nina@example.org")) >= 1 })
	if got := mailsTo(mailsOf(logs), "karin@example.org"); len(got) != 0 {
		t.Errorf("karin's waits: %+v", got)
	}
	var me struct {
		Mail struct {
			Collected  int
			Next, Zone string
		} `json:"mail"`
	}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", withSession(as["karin"])), &me)
	newYork, _ := time.LoadLocation("America/New_York")
	next, err := time.Parse(time.RFC3339, me.Mail.Next)
	if me.Mail.Collected != 1 || me.Mail.Zone != "America/New_York" || err != nil ||
		next.In(newYork).Format("15:04") != "18:30" || time.Until(next) > 24*time.Hour {
		t.Errorf("one waits until 18:30 in New York: %+v", me.Mail)
	}
	me.Mail.Collected, me.Mail.Next = -1, "unset"
	decodeJSON(t, do(editorial, "GET", "/_camus/api/me", withSession(as["nina"])), &me)
	if me.Mail.Collected != 0 || me.Mail.Next != "unset" {
		t.Errorf("nothing waits for nina: %+v", me.Mail)
	}
}
