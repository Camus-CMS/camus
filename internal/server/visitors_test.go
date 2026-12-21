package server_test

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http"
	netmail "net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// mailServer takes the messages a server sends over SMTP and hands on their texts, decoded, and after the text its HTML
// where it has one.
func mailServer(t *testing.T) (port int, texts <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	out := make(chan string, 10)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			in := bufio.NewReader(conn)
			say := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
			say("220 localhost")
			for done := false; !done; {
				line, err := in.ReadString('\n')
				if err != nil {
					break
				}
				switch strings.ToUpper(strings.Fields(line + " x")[0]) {
				case "EHLO", "HELO":
					say("250 localhost")
				case "DATA":
					say("354 go ahead")
					var data strings.Builder
					for {
						part, err := in.ReadString('\n')
						if err != nil || part == ".\r\n" {
							break
						}
						data.WriteString(strings.TrimPrefix(part, ".")) // a dot at the start was doubled (RFC 5321)
					}
					out <- decoded(data.String())
					say("250 queued")
				case "QUIT":
					say("221 bye")
					done = true
				default:
					say("250 ok")
				}
			}
			conn.Close()
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, out
}

// decoded is the text of a message, and after it its HTML where it has one.
func decoded(message string) string {
	parsed, err := netmail.ReadMessage(strings.NewReader(message))
	if err != nil {
		return message
	}
	mediaType, params, _ := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if !strings.HasPrefix(mediaType, "multipart/") {
		text, _ := io.ReadAll(quotedprintable.NewReader(parsed.Body))
		return string(text)
	}
	var out strings.Builder
	parts := multipart.NewReader(parsed.Body, params["boundary"])
	for {
		part, err := parts.NextPart() // decodes the quoted-printable
		if err != nil {
			return out.String()
		}
		body, _ := io.ReadAll(part)
		out.Write(body)
		out.WriteString("\n\n")
	}
}

func asForm(r *http.Request) {
	r.Host = "demo.example"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
}

// A publisher invites a visitor in the editorial UI; the visitor chooses a password through the link of the e-mail on
// the account page of the live site and opens its protected pages, and no longer once locked. Everything happens at
// the addresses of the site, in its look, with the texts of the page; nothing points at /_camus.
func TestAVisitorIsInvitedAndSignsInOnTheLiveSite(t *testing.T) {
	env := newEnv(t)
	port, mails := mailServer(t)
	extra := fmt.Sprintf("visitors: {dir: %s}\nmail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n",
		t.TempDir(), port)
	env.configure(extra)
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/intern/index.yaml", "type: page\ntitle: Internal area\n")
	env.write("sites/demo/intern/_meta/_folder.yaml", "access: [member]\n")
	env.write("sites/demo/account.yaml", "type: account\ntitle: My account\nfields: {signin: Members sign in here.}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial, live := env.handler("editorial"), env.handler("live")
	browser := func(r *http.Request) { r.Host = "demo.example"; r.Header.Set("Accept", "text/html") }
	eventually(t, "live up", func() bool { return do(live, "GET", "/", browser).Header().Get("X-Camus-Release") != "" })
	if w := do(live, "GET", "/intern", browser); w.Code != http.StatusFound || w.Header().Get("Location") != "/account?next=%2Fintern" {
		t.Fatalf("a protected page sends a visitor to the account page: %d %v", w.Code, w.Header())
	}
	signinPage := do(live, "GET", "/account?next=/intern", browser)
	if body := signinPage.Body.String(); signinPage.Code != 200 || !strings.Contains(body, "<h1") || !strings.Contains(body, "My account") ||
		!strings.Contains(body, "Members sign in here.") || !strings.Contains(body, `name="password"`) ||
		!strings.Contains(body, `action="/account"`) || !strings.Contains(body, `href="/account?forgot&amp;next=%2Fintern"`) ||
		strings.Contains(body, "/_camus/") {
		t.Fatalf("the account page: %d\n%s", signinPage.Code, body)
	}
	if headers := signinPage.Header(); headers.Get("Cache-Control") != "private, no-store" || headers.Get("Referrer-Policy") != "strict-origin" {
		t.Errorf("the account page may be kept or give its address away: %v", headers)
	}
	if w := do(live, "GET", "/-/account/?next=/intern", browser); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/account?next=/intern" {
		t.Errorf("the page of the server sends to the account page: %d %v", w.Code, w.Header())
	}

	invite := `{"email": "ada@example.org", "name": "Ada", "roles": ["member"]}`
	if w := do(editorial, "POST", "/_camus/api/sites/demo/visitors", `{"email": "bob@example.org", "roles": ["admin"]}`, asEditor); w.Code != 422 {
		t.Errorf("an editorial role for a visitor: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/sites/demo/visitors", invite, asBen); w.Code != http.StatusForbidden {
		t.Errorf("an editor invites: %d", w.Code)
	}
	w := do(editorial, "POST", "/_camus/api/sites/demo/visitors", invite, asEditor)
	if w.Code != http.StatusCreated {
		t.Fatalf("the invitation: %d %s", w.Code, w.Body)
	}
	id := jsonBody(t, w)["id"].(string)
	var text string
	select {
	case text = <-mails:
	case <-time.After(5 * time.Second):
		t.Fatal("no e-mail")
	}
	link := regexp.MustCompile(`https://demo\.example/account\?welcome=(\S+)`).FindStringSubmatch(text)
	if link == nil {
		t.Fatalf("no link to the account page in the e-mail:\n%s", text)
	}
	token, _ := url.QueryUnescape(link[1])
	if w := do(live, "GET", "/account?welcome="+link[1], browser); w.Code != 200 || !strings.Contains(w.Body.String(), `value="welcome"`) ||
		!strings.Contains(w.Body.String(), "ada@example.org") {
		t.Fatalf("the page of the link: %d\n%s", w.Code, w.Body)
	}
	password := url.Values{"do": {"welcome"}, "token": {token}, "password": {"a good password"}, "repeat": {"a good password"}}
	chosen := do(live, "POST", "/account", password.Encode(), asForm)
	var session, device *http.Cookie
	for _, c := range chosen.Result().Cookies() {
		switch c.Name {
		case "camus_visitor":
			session = c
		case "camus_visitor_device":
			device = c
		}
	}
	if chosen.Code != http.StatusSeeOther || session == nil {
		t.Fatalf("choosing the password: %d %v\n%s", chosen.Code, chosen.Header(), chosen.Body)
	}
	if device == nil || device.Path != "/account" {
		t.Errorf("the browser is known where it signs in again, on the account page: %+v", device)
	}
	signedIn := func(r *http.Request) { browser(r); r.AddCookie(session) }
	if w := do(live, "GET", "/intern", signedIn); w.Code != 200 || !strings.Contains(w.Body.String(), "Internal area") ||
		!strings.HasPrefix(w.Header().Get("Cache-Control"), "private") {
		t.Errorf("the protected page for the visitor: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	if w := do(live, "GET", "/account.json", signedIn); !strings.Contains(w.Body.String(), `"signed_in":true`) ||
		!strings.Contains(w.Body.String(), `"name":"Ada"`) ||
		!strings.Contains(w.Body.String(), `"account":"/account"`) {
		t.Errorf("who is signed in: %s", w.Body)
	}
	if w := do(live, "GET", "/account", signedIn); w.Code != 200 || !strings.Contains(w.Body.String(), `value="logout"`) ||
		!strings.Contains(w.Body.String(), `href="/account?export"`) {
		t.Errorf("the account: %d\n%s", w.Code, w.Body)
	}
	if w := do(live, "GET", "/account?export", signedIn); w.Code != 200 || !strings.Contains(w.Body.String(), `"email": "ada@example.org"`) {
		t.Errorf("the data of the account: %d\n%s", w.Code, w.Body)
	}

	list := jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/visitors", asEditor))
	visitors := list["visitors"].([]any)
	if len(visitors) != 1 || visitors[0].(map[string]any)["state"] != "active" ||
		!strings.Contains(fmt.Sprint(list["roles"]), "member") {
		t.Errorf("the visitors of the site: %v", list)
	}
	if w := do(editorial, "PATCH", "/_camus/api/sites/demo/visitors/"+id, `{"disabled": true}`, asEditor); w.Code != 200 {
		t.Fatalf("locking: %d %s", w.Code, w.Body)
	}
	// the live server keeps an account it read for a few seconds
	eventuallyWithin(t, 10*time.Second, "the lock reaches the live server", func() bool {
		return do(live, "GET", "/intern", signedIn).Code != http.StatusOK
	})
	signin := url.Values{"do": {"signin"}, "email": {"ada@example.org"}, "password": {"a good password"}}
	if w := do(live, "POST", "/account", signin.Encode(), asForm); w.Code != http.StatusUnauthorized ||
		!strings.Contains(w.Body.String(), "My account") || !strings.Contains(w.Body.String(), "the password is wrong") {
		t.Errorf("a locked visitor signs in: %d\n%s", w.Code, w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/api/sites/demo/visitors/"+id, asEditor); w.Code != http.StatusNoContent {
		t.Errorf("deleting: %d", w.Code)
	}
}

// The e-mails to the visitors come as text and as HTML; the HTML in the frame of the site's theme (templates/mail.gohtml)
// with the settings of the site, the CSS in the elements, the link a button that says what it does.
func TestTheEMailsOfASiteComeInTheFrameOfItsTheme(t *testing.T) {
	env := newEnv(t)
	port, mails := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\nmail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n",
		t.TempDir(), port))
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("themes/brief/theme.yaml", "title: Brief\nversion: 1.0.0\nsettings:\n"+
		"  brand: {type: color, default: \"#000000\", description: Brand}\n")
	env.write("themes/brief/templates/default.full.gohtml", "<h1>{{.Model.Title}}</h1>")
	env.write("themes/brief/templates/mail.gohtml", `<!doctype html><html lang="{{.Lang}}"><head>`+
		`<style>.button a{color:{{.Settings.brand}}} .letter{font-family:Georgia}</style></head>`+
		`<body><div class="letter"><img src="{{.Site.Assets}}logo.png" alt="{{.Site.Title}}">{{.Body}}</div></body></html>`)
	env.write("sites/demo/_site.yaml", "type: site\nfields:\n  theme: brief\n  settings: {brand: \"#0a6e4f\"}\n")
	env.write("sites/demo/account.yaml", "type: account\ntitle: My account\n")
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/sites/demo/visitors", `{"email": "ada@example.org", "name": "Ada"}`, asEditor); w.Code != http.StatusCreated {
		t.Fatalf("the invitation: %d %s", w.Code, w.Body)
	}
	var got string
	select {
	case got = <-mails:
	case <-time.After(5 * time.Second):
		t.Fatal("no e-mail")
	}
	link := regexp.MustCompile(`https://demo\.example/account\?welcome=\S+`).FindString(got)
	for _, want := range []string{
		"Hello Ada,", // the text first
		`<html lang="en">`, `<div class="letter" style="font-family:Georgia">`,
		`<img src="https://demo.example/assets/logo.png" alt="demo"/>`,
		`<a href="` + strings.ReplaceAll(link, "&", "&amp;") + `" style="color:#0a6e4f">Choose how you sign in</a>`,
	} {
		if link == "" || !strings.Contains(got, want) {
			t.Errorf("no %s in the e-mail:\n%s", want, got)
		}
	}
}

// A visitor registers on a live site that asks for approval: the link of the e-mail confirms the address, the account
// waits, the addresses to tell hear of it, a publisher approves it in the editorial UI with a role, and the visitor
// opens the protected pages.
func TestAVisitorRegistersAndIsApproved(t *testing.T) {
	env := newEnv(t)
	port, mails := mailServer(t)
	extra := fmt.Sprintf("visitors: {dir: %s}\nmail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n",
		t.TempDir(), port)
	env.configure(extra)
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n"+
		"registration: approval\nregistration_notify: [board@example.org]\n")
	env.write("sites/demo/intern/index.yaml", "type: page\ntitle: Internal area\n")
	env.write("sites/demo/intern/_meta/_folder.yaml", "access: [member]\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial, live := env.handler("editorial"), env.handler("live")
	browser := func(r *http.Request) { r.Host = "demo.example"; r.Header.Set("Accept", "text/html") }
	eventually(t, "live up", func() bool { return do(live, "GET", "/", browser).Header().Get("X-Camus-Release") != "" })
	next := func() string {
		t.Helper()
		select {
		case text := <-mails:
			return text
		case <-time.After(5 * time.Second):
			t.Fatal("no e-mail")
			return ""
		}
	}

	page := do(live, "GET", "/-/account/?register", browser)
	stamp := regexp.MustCompile(`name="form" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
	if page.Code != 200 || stamp == nil {
		t.Fatalf("the form to register: %d\n%s", page.Code, page.Body)
	}
	nonce := 0
	for ; ; nonce++ { // the proof of work of the page's script: 16 zero bits
		if sum := sha256.Sum256([]byte(stamp[1] + ":" + strconv.Itoa(nonce))); sum[0] == 0 && sum[1] == 0 {
			break
		}
	}
	time.Sleep(3100 * time.Millisecond) // a person takes a while to fill the form
	form := url.Values{"do": {"register"}, "form": {stamp[1]}, "pow": {strconv.Itoa(nonce)}, "email": {"ada@example.org"}, "name": {"Ada"}}
	if w := do(live, "POST", "/-/account/", form.Encode(), asForm); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "A link is on its way to the address you entered") {
		t.Fatalf("registering: %d\n%s", w.Code, w.Body)
	}
	link := regexp.MustCompile(`https://demo\.example/-/account/\?confirm=(\S+)`).FindStringSubmatch(next())
	if link == nil {
		t.Fatal("no link in the e-mail")
	}
	token, _ := url.QueryUnescape(link[1])
	password := url.Values{"do": {"confirm"}, "token": {token}, "password": {"a good password"}, "repeat": {"a good password"}}
	if w := do(live, "POST", "/-/account/", password.Encode(), asForm); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "now waits for approval") {
		t.Fatalf("confirming: %d\n%s", w.Code, w.Body)
	}
	if told := next(); !strings.Contains(told, "Ada <ada@example.org> registered at") {
		t.Errorf("the e-mail to the addresses to tell:\n%s", told)
	}

	list := jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/visitors", asEditor))
	visitors := list["visitors"].([]any)
	if len(visitors) != 1 || visitors[0].(map[string]any)["state"] != "pending" || list["registration"] != "approval" {
		t.Fatalf("the visitors of the site: %v", list)
	}
	id := visitors[0].(map[string]any)["id"].(string)
	if w := do(editorial, "POST", "/_camus/api/sites/demo/visitors/"+id+"/approval", `{"roles": ["member"]}`, asBen); w.Code != http.StatusForbidden {
		t.Errorf("an editor approves: %d", w.Code)
	}
	if w := do(editorial, "POST", "/_camus/api/sites/demo/visitors/"+id+"/approval", `{"roles": ["member"]}`, asEditor); w.Code != 200 ||
		jsonBody(t, w)["state"] != "active" {
		t.Fatalf("approving: %d %s", w.Code, w.Body)
	}
	if approved := next(); !strings.Contains(approved, "is approved") {
		t.Errorf("the e-mail of the approval:\n%s", approved)
	}
	if w := do(editorial, "POST", "/_camus/api/sites/demo/visitors/"+id+"/approval", `{}`, asEditor); w.Code != http.StatusConflict {
		t.Errorf("approving twice: %d %s", w.Code, w.Body)
	}
	signin := url.Values{"do": {"signin"}, "email": {"ada@example.org"}, "password": {"a good password"}, "next": {"/intern"}}
	w := do(live, "POST", "/-/account/", signin.Encode(), asForm)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/intern" {
		t.Fatalf("signing in: %d %v\n%s", w.Code, w.Header(), w.Body)
	}
	var session *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "camus_visitor" {
			session = c
		}
	}
	if w := do(live, "GET", "/intern", func(r *http.Request) { browser(r); r.AddCookie(session) }); w.Code != 200 {
		t.Errorf("the protected page: %d", w.Code)
	}
}

// The editorial server takes a subscription too, from its people on the host of a site: the form, the e-mail with the link
// to confirm at the public address, and the confirmation, all from the working tree, with nothing published.
func TestTheEditorialServerTakesASubscriptionOnTheHostOfASite(t *testing.T) {
	env := newEnv(t)
	port, mails := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/program.yaml", "type: event-list\ntitle: Program\nfields: {phase: upcoming, subscribe: true}\n")
	editorial := env.handler("editorial")
	browser := func(r *http.Request) { r.Host = "demo.example"; r.Header.Set("Accept", "text/html") }

	page := do(editorial, "GET", "/-/subscribe?list=/program", browser, asAdmin)
	stamp := regexp.MustCompile(`name="form" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
	if page.Code != 200 || stamp == nil {
		t.Fatalf("the form: %d\n%s", page.Code, page.Body)
	}
	nonce := 0
	for ; ; nonce++ { // the proof of work of the page's script: 16 zero bits
		if sum := sha256.Sum256([]byte(stamp[1] + ":" + strconv.Itoa(nonce))); sum[0] == 0 && sum[1] == 0 {
			break
		}
	}
	time.Sleep(3100 * time.Millisecond) // a person takes a while to fill the form
	form := url.Values{"form": {stamp[1]}, "pow": {strconv.Itoa(nonce)}, "list": {"/program"}, "email": {"bo@example.org"}}
	if w := do(editorial, "POST", "/-/subscribe", form.Encode(), asForm, asAdmin); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "A link to confirm the subscription") {
		t.Fatalf("subscribing: %d\n%s", w.Code, w.Body)
	}
	var text string
	select {
	case text = <-mails:
	case <-time.After(10 * time.Second):
		t.Fatal("no e-mail")
	}
	link := regexp.MustCompile(`https://demo\.example/-/subscribe/confirm\?token=(\S+)`).FindStringSubmatch(text)
	if link == nil {
		t.Fatalf("the link to confirm goes to the public address of the site:\n%s", text)
	}
	if w := do(editorial, "POST", "/-/subscribe/confirm", url.Values{"token": {link[1]}}.Encode(), asForm, asAdmin); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Done: bo@example.org gets an e-mail") {
		t.Fatalf("confirming: %d\n%s", w.Code, w.Body)
	}
}

// The editorial server shows an account page as the live server does, to its people on the host of the site, where
// they may sign in as a visitor too; its preview sends the forms there, without the password.
func TestTheEditorialServerShowsAnAccountPage(t *testing.T) {
	env := newEnv(t)
	port, _ := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/account.yaml", "type: account\ntitle: My account\n")
	editorial := env.handler("editorial")
	browser := func(r *http.Request) { r.Host = "demo.example"; r.Header.Set("Accept", "text/html") }

	if w := do(editorial, "GET", "/account", browser, asAdmin); w.Code != 200 || !strings.Contains(w.Body.String(), `action="/account"`) ||
		!strings.Contains(w.Body.String(), `name="password"`) || !strings.Contains(w.Body.String(), `data-passkey="get"`) {
		t.Errorf("the account page on the host of the site: %d\n%s", w.Code, w.Body)
	}
	preview := do(editorial, "GET", "/_camus/preview/demo/account", browser, asAdmin)
	if body := preview.Body.String(); preview.Code != 200 || !strings.Contains(body, `method="get" action="/_camus/open/demo/account"`) ||
		strings.Contains(body, `name="password"`) || !strings.Contains(body, `href="/_camus/preview/demo/account?forgot"`) ||
		strings.Contains(body, "data-passkey") {
		t.Errorf("the account page in the preview: %d\n%s", preview.Code, body)
	}
	signin := url.Values{"do": {"signin"}, "email": {"ada@example.org"}, "password": {"a wrong guess"}}.Encode()
	if w := do(editorial, "POST", "/account", signin, asForm); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "My account") {
		t.Errorf("the forms on the editorial server are for its people: %d", w.Code)
	}
	if w := do(editorial, "POST", "/account", signin, asForm, asAdmin); w.Code != http.StatusUnauthorized ||
		!strings.Contains(w.Body.String(), "My account") || !strings.Contains(w.Body.String(), "the password is wrong") {
		t.Errorf("signing in on the editorial server: %d\n%s", w.Code, w.Body)
	}
}

// An event overview offers the subscription by e-mail: a visitor subscribes on the live site and confirms the address;
// the editorial server takes the events there as announced, and announces the one published next to the subscriber,
// who unsubscribes with one click from the mail program. A publisher sees the overview and its subscribers.
func TestAnOverviewIsSubscribedAndAnnounced(t *testing.T) {
	env := newEnv(t)
	port, mails := mailServer(t)
	extra := fmt.Sprintf("visitors: {dir: %s, announce_delay: 1s}\n"+
		"mail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port)
	env.configure(extra)
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/program.yaml", "type: event-list\ntitle: Program\nfields: {phase: upcoming, subscribe: true}\n")
	env.write("sites/demo/events/concert.yaml",
		"type: event\ntitle: Concert\nfields: {start: \"2099-05-01T20:00\", location: City hall}\n")
	env.write("sites/demo/subscription.yaml", "type: page\ntitle: Subscription\nfields:\n  elements:\n"+
		"    - {type: subscribe, title: Stay informed, list: \"ref:/program\"}\n"+
		"    - {type: subscribe, title: Nothing to subscribe to, list: \"ref:/events/concert\"}\n")
	editorial := env.handler("editorial") // one editorial server: the one that announces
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
			return text
		case <-time.After(10 * time.Second):
			t.Fatal("no e-mail")
			return ""
		}
	}

	if w := do(live, "GET", "/program", browser); !strings.Contains(w.Body.String(), `href="/-/subscribe?list=`) {
		t.Errorf("the overview does not link to the subscription: %d\n%s", w.Code, w.Body)
	}
	if w := do(live, "GET", "/subscription", browser); !strings.Contains(w.Body.String(), "Stay informed") ||
		!strings.Contains(w.Body.String(), `action="/-/subscribe"`) ||
		!strings.Contains(w.Body.String(), `name="list" value="/program"`) ||
		strings.Contains(w.Body.String(), "Nothing to subscribe to") {
		t.Errorf("the element: %d\n%s", w.Code, w.Body)
	}
	// The editorial server offers the form to its people on the hosts of the sites too, behind its sign-in. Its preview
	// leads there through /_camus/open, which opens the form at the host of the site, with the overview.
	if w := do(editorial, "GET", "/program", browser, asAdmin); !strings.Contains(w.Body.String(), `href="/-/subscribe?list=%2Fprogram"`) {
		t.Errorf("the page on the editorial server links to its form: %d\n%s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/-/subscribe?list=/program", browser, asAdmin); w.Code != 200 || !strings.Contains(w.Body.String(), "“Program”") ||
		!strings.Contains(w.Body.String(), `name="form" value="`) {
		t.Errorf("the form on the editorial server: %d\n%s", w.Code, w.Body)
	}
	for _, file := range []string{"/-/account/account.css", "/-/account/account.js"} {
		if w := do(editorial, "GET", file, browser, asAdmin); w.Code != 200 || w.Body.Len() < 100 {
			t.Errorf("the form loads %s: %d", file, w.Code)
		}
	}
	if w := do(editorial, "GET", "/-/subscribe?list=/program", browser); w.Code != http.StatusUnauthorized {
		t.Errorf("the form on the editorial server is for its people: %d", w.Code)
	}
	if w := do(editorial, "GET", "/_camus/preview/demo/program", browser, asAdmin); !strings.Contains(w.Body.String(), `href="/_camus/open/demo/-/subscribe?list=%2Fprogram"`) {
		t.Errorf("the preview links to the form through /_camus/open: %d\n%s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/preview/demo/subscription", browser, asAdmin); !strings.Contains(w.Body.String(), `action="/_camus/open/demo/-/subscribe"`) {
		t.Errorf("the element in the preview sends there too: %d\n%s", w.Code, w.Body)
	}
	opened := do(editorial, "GET", "/_camus/open/demo/-/subscribe?list=%2Fprogram&email=ada%40example.org", browser, asAdmin)
	if loc := opened.Header().Get("Location"); opened.Code != http.StatusSeeOther || loc != "/-/subscribe?list=%2Fprogram&email=ada%40example.org" {
		t.Errorf("open leads to the form with the overview and the address: %d %s", opened.Code, loc)
	}
	audit := env.handler("audit")
	if w := do(audit, "GET", "/program", browser, asAdmin); !strings.Contains(w.Body.String(), `href="/-/subscribe?list=%2Fprogram"`) {
		t.Errorf("the audit server shows the page as the live site does: %d\n%.2000s", w.Code, w.Body)
	}
	if w := do(audit, "GET", "/-/subscribe?list=%2Fprogram", browser, asAdmin); w.Code != http.StatusFound ||
		w.Header().Get("Location") != "https://demo.example/-/subscribe?list=%2Fprogram" {
		t.Errorf("the audit server has no form and sends to the one of the live site: %d %v", w.Code, w.Header())
	}
	page := do(live, "GET", "/-/subscribe?list=/program", browser)
	stamp := regexp.MustCompile(`name="form" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
	if page.Code != 200 || stamp == nil || !strings.Contains(page.Body.String(), "“Program”") {
		t.Fatalf("the form to subscribe: %d\n%s", page.Code, page.Body)
	}
	if w := do(live, "GET", "/-/subscribe?list=/events/concert", browser); w.Code != http.StatusNotFound {
		t.Errorf("a page that is no overview: %d", w.Code)
	}
	nonce := 0
	for ; ; nonce++ { // the proof of work of the page's script: 16 zero bits
		if sum := sha256.Sum256([]byte(stamp[1] + ":" + strconv.Itoa(nonce))); sum[0] == 0 && sum[1] == 0 {
			break
		}
	}
	time.Sleep(3100 * time.Millisecond) // a person takes a while to fill the form
	form := url.Values{
		"form": {stamp[1]}, "pow": {strconv.Itoa(nonce)}, "list": {"/program"}, "email": {"ada@example.org"},
		"name": {"Ada"},
	}
	if w := do(live, "POST", "/-/subscribe", form.Encode(), asForm); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "A link to confirm the subscription") {
		t.Fatalf("subscribing: %d\n%s", w.Code, w.Body)
	}
	link := regexp.MustCompile(`https://demo\.example/-/subscribe/confirm\?token=(\S+)`).FindStringSubmatch(next())
	if link == nil {
		t.Fatal("no link in the e-mail")
	}
	if w := do(live, "POST", "/-/subscribe/confirm", url.Values{"token": {link[1]}}.Encode(), asForm); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Done: ada@example.org gets an e-mail") {
		t.Fatalf("confirming: %d\n%s", w.Code, w.Body)
	}

	subscriptions := func() []any {
		return jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/subscriptions", asEditor))["subscriptions"].([]any)
	}
	eventuallyWithin(t, 10*time.Second, "the editorial server takes in the overview", func() bool {
		lists := subscriptions()
		return len(lists) == 1 && lists[0].(map[string]any)["title"] == "Program"
	})
	if w := do(editorial, "GET", "/_camus/api/sites/demo/subscriptions", asBen); w.Code != http.StatusForbidden {
		t.Errorf("an editor sees the subscriptions: %d", w.Code)
	}
	env.write("sites/demo/events/reading.yaml",
		"type: event\ntitle: Reading\nfields: {start: \"2099-06-01T19:00\", location: Library, teaser: New poems}\n")
	publish()
	text := strings.ReplaceAll(next(), "\r\n", "\n")
	if !strings.Contains(text, "Hello Ada,") || !strings.Contains(text, "Reading\n") ||
		!strings.Contains(text, "New poems") || strings.Contains(text, "Concert") ||
		!strings.Contains(text, "https://demo.example/events/reading") {
		t.Fatalf("the announcement:\n%s", text)
	}
	if lists := subscriptions(); len(lists) != 1 || lists[0].(map[string]any)["subscribers"] != 1.0 ||
		len(lists[0].(map[string]any)["sent"].([]any)) != 1 {
		t.Errorf("the overview in the editorial UI: %v", lists)
	}
	subscribers := jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/subscriptions/subscribers?list=/program", asEditor))
	if got := fmt.Sprint(subscribers["subscribers"]); !strings.Contains(got, "ada@example.org") || !strings.Contains(got, "Ada") {
		t.Errorf("the subscribers: %s", got)
	}

	off := regexp.MustCompile(`https://demo\.example(/-/subscribe/unsubscribe\?token=\S+)`).FindStringSubmatch(text)
	if off == nil {
		t.Fatal("no link to unsubscribe")
	}
	// RFC 8058: the mail program posts it, from no page
	if w := do(live, "POST", off[1], "List-Unsubscribe=One-Click", func(r *http.Request) {
		r.Host = "demo.example"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}); w.Code != 200 {
		t.Errorf("unsubscribing: %d\n%s", w.Code, w.Body)
	}
	if lists := subscriptions(); len(lists) != 1 || lists[0].(map[string]any)["subscribers"] != 0.0 {
		t.Errorf("after unsubscribing: %v", lists)
	}
	if w := do(editorial, "DELETE", "/_camus/api/sites/demo/subscriptions/subscribers?list=/program&email=ada@example.org", asEditor); w.Code != http.StatusNotFound {
		t.Errorf("removing who is gone: %d %s", w.Code, w.Body)
	}

	// How the e-mails look: the next one with the newest entries of the live site, shown and sent to oneself
	if offered := fmt.Sprint(jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/subscriptions", asEditor))["offered"]); offered != "[map[path:/program title:Program]]" {
		t.Errorf("the overviews that offer the subscription: %s", offered)
	}
	sample := jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/subscriptions/sample?list=/program", asEditor))
	if html, _ := sample["html"].(string); sample["subject"] != "2 new in “Program” – demo" ||
		!strings.Contains(sample["text"].(string), "Reading\n") || !strings.Contains(html, ">Concert</a></h2>") ||
		!strings.Contains(html, ">Reading</a></h2>") {
		t.Errorf("the sample: %v", sample)
	}
	// its HTML as a page of its own, for the frame of the editorial UI: its styles and the images of the site, no scripts
	if w := do(editorial, "GET", "/_camus/api/sites/demo/subscriptions/sample?list=/program&as=html", asEditor); w.Code != 200 ||
		w.Header().Get("Content-Type") != "text/html; charset=utf-8" ||
		w.Header().Get("Content-Security-Policy") != "default-src 'none'; style-src 'unsafe-inline'; img-src http: https: data:; sandbox" ||
		!strings.Contains(w.Body.String(), ">Concert</a></h2>") || strings.Contains(w.Body.String(), `"subject"`) {
		t.Errorf("the sample as a page: %d %v\n%.300s", w.Code, w.Header(), w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/sites/demo/subscriptions/sample?list=/events/concert", asEditor); w.Code != http.StatusConflict {
		t.Errorf("the sample of what offers none: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "POST", "/_camus/api/sites/demo/subscriptions/sample", `{"list": "/program"}`, asEditor); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("a test without an address: %d %s", w.Code, w.Body)
	}
	withAddress := func(r *http.Request) { asEditor(r); r.Header.Set("X-Auth-Request-Email", "eva@example.org") }
	do(editorial, "GET", "/_camus/api/me", withAddress) // Camus sees the address the gateway names
	if w := do(editorial, "POST", "/_camus/api/sites/demo/subscriptions/sample", `{"list": "/program"}`, withAddress); w.Code != 200 ||
		jsonBody(t, w)["to"] != "eva@example.org" {
		t.Fatalf("the test: %d %s", w.Code, w.Body)
	}
	if test := next(); !strings.Contains(test, "Concert") || !strings.Contains(test, ">Reading</a></h2>") {
		t.Errorf("the test e-mail:\n%s", test)
	}
	if lists := subscriptions(); len(lists[0].(map[string]any)["sent"].([]any)) != 1 {
		t.Errorf("the test counts as an announcement: %v", lists)
	}
}

// solveForm is what the script of a form to subscribe does before it sends it: the stamp of the form in the page, and
// the proof of work for it (16 zero bits).
func solveForm(t *testing.T, page string) (stamp, nonce string) {
	t.Helper()
	found := regexp.MustCompile(`name="form" value="([^"]+)"`).FindStringSubmatch(page)
	if found == nil {
		t.Fatalf("no form:\n%s", page)
	}
	for n := 0; ; n++ {
		if sum := sha256.Sum256([]byte(found[1] + ":" + strconv.Itoa(n))); sum[0] == 0 && sum[1] == 0 {
			return found[1], strconv.Itoa(n)
		}
	}
}

// A subscribe page of the site takes the subscription at its own address, in the look of the site and with its texts:
// the overviews lead there, the form posts there, and the links of the e-mails lead there, to confirm and to end the
// subscription, also with one click from the mail program. Nothing on the way points at /_camus.
func TestASubscribePageTakesTheSubscriptionAtItsOwnAddress(t *testing.T) {
	env := newEnv(t)
	port, mails := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s, announce_delay: 1s}\n"+
		"mail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/program.yaml", "type: event-list\ntitle: Program\nfields: {phase: upcoming, subscribe: true}\n")
	env.write("sites/demo/updates.yaml",
		"type: article-list\ntitle: Updates\nfields: {source: /updates, subscribe: true}\n")
	env.write("sites/demo/events/concert.yaml",
		"type: event\ntitle: Concert\nfields: {start: \"2099-05-01T20:00\", location: City hall}\n")
	env.write("sites/demo/subscribe.yaml", "type: subscribe\ntitle: Subscribe\nfields:\n"+
		"  intro: What shall we write to you about?\n"+
		"  mail_text: \"Hello{name}, please confirm “{title}”:\"\n"+
		"  done: \"Nice, {email} now reads “{title}”.\"\n"+
		"  unsubscribed: \"Too bad, {email}.\"\n")
	env.write("sites/demo/subscribe-updates.yaml",
		"type: subscribe\ntitle: Subscribe to updates\nfields: {list: \"ref:/updates\"}\n")
	env.write("sites/demo/start.yaml", "type: page\ntitle: Start\nfields:\n  elements:\n"+
		"    - {type: subscribe, title: Stay informed, list: \"ref:/program\"}\n")
	editorial := env.handler("editorial") // the one that announces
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

	// The overviews and the element lead to the pages: the one that names the overview, else the one to choose on.
	if w := do(live, "GET", "/program", browser); !strings.Contains(w.Body.String(), `href="/subscribe?list=%2Fprogram"`) {
		t.Errorf("the overview leads to the page to choose on: %d\n%s", w.Code, w.Body)
	}
	if w := do(live, "GET", "/updates", browser); !strings.Contains(w.Body.String(), `href="/subscribe-updates"`) {
		t.Errorf("the overview leads to its own page: %d\n%s", w.Code, w.Body)
	}
	if w := do(live, "GET", "/start", browser); !strings.Contains(w.Body.String(), `action="/subscribe"`) ||
		!strings.Contains(w.Body.String(), `name="list" value="/program"`) {
		t.Errorf("the element sends to the page: %d\n%s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/preview/demo/program", browser, asAdmin); !strings.Contains(w.Body.String(), `href="/_camus/preview/demo/subscribe?list=%2Fprogram"`) {
		t.Errorf("the preview leads to the page in the preview: %d\n%s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/preview/demo/subscribe", browser, asAdmin); !strings.Contains(w.Body.String(), `method="get" action="/_camus/open/demo/subscribe"`) {
		t.Errorf("the form of the preview goes on to the host of the site: %d\n%s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/subscribe", browser, asAdmin); !strings.Contains(w.Body.String(), `method="post" action="/subscribe"`) {
		t.Errorf("the page on the editorial server takes the form itself: %d\n%s", w.Code, w.Body)
	}

	page := do(live, "GET", "/subscribe?list=/program&email=ada@example.org", browser)
	body := page.Body.String()
	if page.Code != 200 || !strings.Contains(body, "What shall we write to you about?") ||
		!strings.Contains(body, `method="post" action="/subscribe"`) ||
		!strings.Contains(body, `value="/program" required checked`) || !strings.Contains(body, "> Updates</label>") ||
		!strings.Contains(body, `value="ada@example.org"`) || strings.Contains(body, "/_camus/") {
		t.Fatalf("the page: %d\n%s", page.Code, body)
	}
	if cc := page.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Errorf("the form with its stamp is kept: %s", cc)
	}
	if again := do(live, "GET", "/subscribe?list=/program", browser).Body.String(); again == body {
		t.Error("the form came from the cache")
	}
	if w := do(live, "GET", "/subscribe-updates", browser); !strings.Contains(w.Body.String(), "“Updates”") ||
		strings.Contains(w.Body.String(), `name="list"`) {
		t.Errorf("the page of one overview: %d\n%s", w.Code, w.Body)
	}
	stamp, nonce := solveForm(t, body)
	time.Sleep(3100 * time.Millisecond) // a person takes a while to fill the form
	form := url.Values{
		"form": {stamp}, "pow": {nonce}, "list": {"/program"}, "email": {"ada@example.org"}, "name": {"Ada"},
	}
	if w := do(live, "POST", "/subscribe", form.Encode(), asForm, func(r *http.Request) {
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	}); w.Code != http.StatusForbidden {
		t.Errorf("a form from another site: %d", w.Code)
	}
	if w := do(live, "POST", "/subscribe", form.Encode(), asForm, browser); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "A link to confirm the subscription") ||
		!strings.Contains(w.Body.String(), "<h1") {
		t.Fatalf("subscribing: %d\n%s", w.Code, w.Body)
	}
	text := next()
	link := regexp.MustCompile(`https://demo\.example/subscribe\?confirm=(\S+)`).FindStringSubmatch(text)
	if !strings.HasPrefix(text, "Hello Ada, please confirm “Program”:") || link == nil {
		t.Fatalf("the e-mail to confirm says what the page says, with the link to it:\n%s", text)
	}
	if w := do(live, "GET", "/subscribe?confirm="+link[1], browser); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `name="confirm" value="`+link[1]+`"`) {
		t.Fatalf("the link to confirm: %d\n%s", w.Code, w.Body)
	}
	if w := do(live, "POST", "/subscribe", url.Values{"confirm": {link[1]}}.Encode(), asForm, browser); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Nice, ada@example.org now reads “Program”.") {
		t.Fatalf("confirming: %d\n%s", w.Code, w.Body)
	}

	env.write("sites/demo/events/reading.yaml", "type: event\ntitle: Reading\nfields: {start: \"2099-06-01T19:00\", location: Library}\n")
	eventuallyWithin(t, 10*time.Second, "the editorial server takes in the overview", func() bool {
		lists := jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/subscriptions", asEditor))["subscriptions"].([]any)
		return len(lists) == 1 && lists[0].(map[string]any)["title"] == "Program"
	})
	publish()
	text = next()
	off := regexp.MustCompile(`https://demo\.example(/subscribe\?unsubscribe=\S+)`).FindStringSubmatch(text)
	if !strings.Contains(text, "Reading") || off == nil {
		t.Fatalf("the announcement leads to the page to end the subscription:\n%s", text)
	}
	if w := do(live, "GET", off[1], browser); w.Code != 200 || !strings.Contains(w.Body.String(), `name="unsubscribe"`) {
		t.Errorf("the link to end: %d\n%s", w.Code, w.Body)
	}
	// RFC 8058: the mail program posts it, from no page
	if w := do(live, "POST", off[1], "List-Unsubscribe=One-Click", func(r *http.Request) {
		r.Host = "demo.example"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}); w.Code != 200 || !strings.Contains(w.Body.String(), "Too bad, ada@example.org.") {
		t.Errorf("unsubscribing: %d\n%s", w.Code, w.Body)
	}
	lists := jsonBody(t, do(editorial, "GET", "/_camus/api/sites/demo/subscriptions", asEditor))["subscriptions"].([]any)
	if len(lists) != 1 || lists[0].(map[string]any)["subscribers"] != 0.0 {
		t.Errorf("after unsubscribing: %v", lists)
	}
}

// On the hosts of a language with hosts of its own, a visitor signs in on the account page of the language at its
// path there, and the sign-in goes through the hosts of the site, which take the session over: the visitor is signed
// in on both, back where they began. The passkeys are for the host of the site on both.
func TestAVisitorSignsInOnTheHostsOfALanguage(t *testing.T) {
	env := newEnv(t)
	port, mails := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\nmail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n",
		t.TempDir(), port))
	env.write("site-store/demo.yaml", "hosts: [demo.example]\nbase_url: https://demo.example\nlanguages: [de, en]\n"+
		"language_hosts:\n  en: {hosts: [demo-en.example], base_url: https://demo-en.example}\n")
	env.write("sites/demo/intern/index.yaml", "type: page\ntitle: Interner Bereich\n")
	env.write("sites/demo/intern/_meta/_folder.yaml", "access: [mitglied]\n")
	env.write("sites/demo/konto.yaml", "type: account\ntitle: Mein Konto\n")
	env.write("sites/demo/en/intern/index.yaml", "type: page\ntitle: Members\nmeta: {translation_of: ref:/intern}\n")
	env.write("sites/demo/en/account.yaml", "type: account\ntitle: My account\nmeta: {translation_of: ref:/konto}\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial, live := env.handler("editorial"), env.handler("live")
	on := func(name string) opt {
		return func(r *http.Request) { r.Host = name; r.Header.Set("Accept", "text/html") }
	}
	eventually(t, "live up", func() bool { return do(live, "GET", "/", on("demo.example")).Header().Get("X-Camus-Release") != "" })
	if w := do(live, "GET", "/intern", on("demo-en.example")); w.Code != http.StatusFound || w.Header().Get("Location") != "/account?next=%2Fintern" {
		t.Fatalf("a protected page on demo-en.example sends to the account page there: %d %v", w.Code, w.Header())
	}
	if w := do(live, "GET", "/account?next=/intern", on("demo-en.example")); w.Code != 200 || !strings.Contains(w.Body.String(), "My account") ||
		!strings.Contains(w.Body.String(), `action="/account"`) {
		t.Fatalf("the account page on demo-en.example: %d\n%s", w.Code, w.Body)
	}

	if w := do(editorial, "POST", "/_camus/api/sites/demo/visitors", `{"email": "ada@example.org", "roles": ["mitglied"]}`,
		asEditor); w.Code != http.StatusCreated {
		t.Fatalf("the invitation: %d %s", w.Code, w.Body)
	}
	var text string
	select {
	case text = <-mails:
	case <-time.After(5 * time.Second):
		t.Fatal("no e-mail")
	}
	link := regexp.MustCompile(`https://demo\.example/konto\?welcome=(\S+)`).FindStringSubmatch(text)
	if link == nil {
		t.Fatalf("no link to the account page of the site in the e-mail:\n%s", text)
	}
	token, _ := url.QueryUnescape(link[1])
	form := func(name string) opt {
		return func(r *http.Request) {
			r.Host = name
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Sec-Fetch-Site", "same-origin")
		}
	}
	password := url.Values{"do": {"welcome"}, "token": {token}, "password": {"a good password"}, "repeat": {"a good password"}}
	chosen := do(live, "POST", "/konto", password.Encode(), form("demo.example"))
	carry, _ := url.Parse(chosen.Header().Get("Location"))
	if chosen.Code != http.StatusSeeOther || carry == nil || carry.Host != "demo-en.example" || carry.Path != "/-/account/carry" {
		t.Fatalf("choosing the password goes through demo-en.example: %d %v", chosen.Code, chosen.Header())
	}
	taken := do(live, "GET", carry.RequestURI(), on("demo-en.example"))
	var session *http.Cookie
	for _, c := range taken.Result().Cookies() {
		if c.Name == "camus_visitor" {
			session = c
		}
	}
	if taken.Code != http.StatusSeeOther || taken.Header().Get("Location") != "https://demo.example/" || session == nil {
		t.Fatalf("demo-en.example takes the session over: %d %v", taken.Code, taken.Header())
	}
	signedIn := func(r *http.Request) { on("demo-en.example")(r); r.AddCookie(session) }
	if w := do(live, "GET", "/intern", signedIn); w.Code != 200 || !strings.Contains(w.Body.String(), "Members") {
		t.Errorf("the protected page on demo-en.example: %d", w.Code)
	}
	if w := do(live, "GET", "/account.json", signedIn); !strings.Contains(w.Body.String(), `"signed_in":true`) ||
		!strings.Contains(w.Body.String(), `"account":"/account"`) {
		t.Errorf("who is signed in on demo-en.example: %s", w.Body)
	}

	signin := url.Values{"do": {"signin"}, "email": {"ada@example.org"}, "password": {"a good password"}, "next": {"/intern"}}
	w := do(live, "POST", "/account", signin.Encode(), form("demo-en.example"))
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "https://demo.example/-/account/carry?key=") {
		t.Fatalf("signing in on demo-en.example goes through demo.example: %d %v\n%s", w.Code, w.Header(), w.Body)
	}
	back, _ := url.Parse(w.Header().Get("Location"))
	if w := do(live, "GET", back.RequestURI(), on("demo.example")); w.Header().Get("Location") != "https://demo-en.example/intern" {
		t.Errorf("the sign-in ends where it began: %d %v", w.Code, w.Header())
	}

	// the passkeys are for demo.example on both hosts, which names demo-en.example as a related origin
	if w := do(live, "GET", "/account", on("demo-en.example")); !strings.Contains(w.Body.String(), "rpId&#34;:&#34;demo.example&#34;") {
		t.Errorf("the passkeys asked for on demo-en.example:\n%s", w.Body)
	}
	related := do(live, "GET", "/.well-known/webauthn", on("demo.example"))
	if related.Code != http.StatusOK || related.Header().Get("Content-Type") != "application/json" ||
		strings.TrimSpace(related.Body.String()) != `{"origins":["https://demo.example","https://demo-en.example"]}` {
		t.Errorf("the related origins of demo.example: %d %v\n%s", related.Code, related.Header(), related.Body)
	}
	if w := do(live, "GET", "/.well-known/webauthn", on("demo-en.example")); w.Code != http.StatusNotFound {
		t.Errorf("the related origins on demo-en.example: %d", w.Code)
	}
}
