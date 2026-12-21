package server_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// clubWithForms is a page that shows the form of the form page /contact twice, in its content elements and in the
// column of another element, and an element that names a page that is no form page.
const clubWithForms = `type: page
title: Club
fields:
  elements:
    - {type: text, body: Welcome}
    - {type: form, title: Write to us, page: ["ref:/contact"], text: We answer within a week.}
    - type: columns
      layout: "1:1"
      columns:
        - elements:
            - {type: form, page: ["ref:/contact"]}
        - elements:
            - {type: form, title: Not a form, page: ["ref:/club"]}
`

const contactPage = `type: form
title: Contact
fields:
  to: office@demo.example
  sent: Thanks, we will answer soon.
  inputs:
    - {type: form-input, label: Name, required: true}
    - {type: form-input, label: E-mail, kind: email, required: true}
`

// Any page shows the form of a form page in an element: the fields of the form page, each form with ids of its own,
// sent to the page itself at the element. The page takes the one that was sent, shows there what is wrong with it or
// that it was taken, and shows the other afresh; the entry is kept with those of the form page, which sends the
// e-mail. An element that names no form page shows nothing. The preview shows the form switched off, and the page in
// the editor does not mark the fields of the form page as its own.
func TestAPageShowsAndTakesTheFormOfAFormPage(t *testing.T) {
	env := newEnv(t)
	port, mails := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/contact.yaml", contactPage)
	env.write("sites/demo/club.yaml", clubWithForms)
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	live := env.handler("live")
	browser := func(r *http.Request) { r.Host = "demo.example"; r.Header.Set("Accept", "text/html") }
	eventually(t, "live up", func() bool { return do(live, "GET", "/", browser).Header().Get("X-Camus-Release") != "" })

	page := do(live, "GET", "/club", browser)
	body := page.Body.String()
	for _, want := range []string{
		`<section class="el el-form" style="margin:0 0 2rem" id="form-1">`, "<h2>Write to us</h2>",
		"We answer within a week.", `method="post" action="/club#form-1"`, `name="form-id" value="form-1"`,
		`<label class="form-label" for="form-1-field-1">`, `id="form-1-field-1" name="field-1" type="email"`,
		`id="form-2"`, `action="/club#form-2"`, `for="form-2-field-0"`, `id="form-2-website"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Not a form") || strings.Count(body, `class="el el-form"`) != 2 {
		t.Errorf("an element without a form page shows nothing:\n%s", body)
	}
	if cc := page.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Errorf("the page with the stamps of its forms is kept: %s", cc)
	}

	time.Sleep(3100 * time.Millisecond) // a person takes a while to fill the form
	send := func(values url.Values) (int, string) {
		stamp, nonce := solveForm(t, body)
		form := url.Values{"form": {stamp}, "pow": {nonce}, "layout": {layoutOf(t, body)}, "form-id": {"form-2"}}
		for name, value := range values {
			form[name] = value
		}
		w := do(live, "POST", "/club", form.Encode(), asForm, browser)
		return w.Code, w.Body.String()
	}
	code, wrong := send(url.Values{"field-1": {"ada@"}})
	if code != http.StatusUnprocessableEntity ||
		!regexp.MustCompile(`(?s)id="form-2".*class="form-error" role="alert"`).MatchString(wrong) ||
		!strings.Contains(wrong, `id="form-2-field-0-problem"`) || !strings.Contains(wrong, `value="ada@"`) ||
		strings.Contains(wrong, `id="form-1-field-0-problem"`) {
		t.Fatalf("a form with mistakes is shown again where it was, the other one afresh: %d\n%s", code, wrong)
	}
	code, sent := send(url.Values{"field-0": {"Ada"}, "field-1": {"ada@example.org"}})
	if code != 200 || strings.Count(sent, "Thanks, we will answer soon.") != 1 ||
		!regexp.MustCompile(`(?s)id="form-2".*Thanks, we will answer soon.`).MatchString(sent) ||
		strings.Contains(sent, `id="form-2-field-0"`) || !strings.Contains(sent, `id="form-1-field-0"`) {
		t.Fatalf("the form sent says so where it was: %d\n%s", code, sent)
	}
	select {
	case text := <-mails:
		if !strings.Contains(text, "A new entry of the form “Contact”") || !strings.Contains(text, "Name: Ada") {
			t.Errorf("the e-mail:\n%s", text)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no e-mail")
	}
	if w := do(editorial, "GET", "/_camus/api/sites/demo/forms", asAdmin); !strings.Contains(w.Body.String(),
		`"page":"/contact","title":"Contact","entries":1`) {
		t.Errorf("the entry is one of the form page: %s", w.Body)
	}

	preview := do(editorial, "GET", "/_camus/preview/demo/club", browser, asAdmin).Body.String()
	if !strings.Contains(preview, "The form is sent on the live site only.") ||
		!strings.Contains(preview, `<fieldset disabled`) || !strings.Contains(preview, `for="form-1-field-0"`) {
		t.Errorf("the preview:\n%s", preview)
	}
	edited := do(editorial, "GET", "/club", asEditor).Body.String()
	if !strings.Contains(edited, `data-camus-element="fields.elements.1" data-camus-element-type="form"`) ||
		strings.Contains(edited, `data-camus-field="fields.inputs`) || strings.Contains(edited, `data-camus-element="fields.inputs`) {
		t.Errorf("the editor marks the element, not the fields of the form page:\n%s", edited)
	}
}

// A form in steps: each step begins with its title, which carries the texts of the buttons of the script, in the
// language of the page; the entry has the fields of every step, and no step is a field of it. In the editor, where its
// label leaves the focus to its text, a field is named by the label all the same.
func TestAFormInStepsIsTakenWhole(t *testing.T) {
	env := newEnv(t)
	port, _ := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/apply.yaml", `type: form
title: Apply
fields:
  inputs:
    - {type: form-step, title: About you}
    - {type: form-input, label: Name, required: true}
    - {type: form-step, title: Your message}
    - {type: form-input, label: Message, kind: textarea, required: true}
`)
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	live := env.handler("live")
	browser := func(r *http.Request) { r.Host = "demo.example"; r.Header.Set("Accept", "text/html") }
	eventually(t, "live up", func() bool { return do(live, "GET", "/", browser).Header().Get("X-Camus-Release") != "" })
	body := do(live, "GET", "/apply", browser).Body.String()
	for _, want := range []string{
		`data-form-step data-back="Back" data-next="Next" data-progress="Step {n} of {count}"><span>About you</span>`,
		`<span>Your message</span>`, `for="form-field-1"`, `for="form-field-3"`, "function steps(form)",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the form lacks %q:\n%s", want, body)
		}
	}

	edited := do(editorial, "GET", "/apply", asEditor).Body.String()
	if !strings.Contains(edited, `<span id="form-field-1-label" data-camus-field="fields.inputs.1.label"`) ||
		!strings.Contains(edited, `aria-labelledby="form-field-1-label"`) {
		t.Errorf("the field in the editor has no name:\n%s", edited)
	}

	time.Sleep(3100 * time.Millisecond) // a person takes a while to fill the form
	stamp, nonce := solveForm(t, body)
	form := url.Values{
		"form": {stamp}, "pow": {nonce}, "layout": {layoutOf(t, body)}, "form-id": {"form"}, "field-1": {"Ada"},
		"field-3": {"I would like to help."},
	}
	if w := do(live, "POST", "/apply", form.Encode(), asForm, browser); w.Code != 200 {
		t.Fatalf("sending: %d\n%s", w.Code, w.Body)
	}
	w := do(editorial, "GET", "/_camus/api/sites/demo/forms/entries?page=/apply&format=csv", asAdmin)
	if text := strings.TrimPrefix(w.Body.String(), "\ufeff"); !strings.HasPrefix(text, "time,Name,Message,language\n") ||
		!strings.Contains(text, ",Ada,I would like to help.,") {
		t.Errorf("the entry has the fields of both steps: %q", text)
	}
}

// A form page that takes no more entries shows its text in place of the form, on its page and in an element of
// another page, in the theme as the visitor gets it.
func TestAFullFormShowsItsTextInPlaceOfTheForm(t *testing.T) {
	env := newEnv(t)
	port, _ := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/contact.yaml", contactPage+"  limit: 1\n  show_left: true\n  full: All seats are taken.\n")
	env.write("sites/demo/club.yaml", clubWithForms)
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	live := env.handler("live")
	browser := func(r *http.Request) { r.Host = "demo.example"; r.Header.Set("Accept", "text/html") }
	eventually(t, "live up", func() bool { return do(live, "GET", "/", browser).Header().Get("X-Camus-Release") != "" })

	body := do(live, "GET", "/contact", browser).Body.String()
	if !strings.Contains(body, `<p class="form-help form-left">Places left: 1</p>`) {
		t.Fatalf("the form lacks the places left:\n%s", body)
	}
	time.Sleep(3100 * time.Millisecond) // a person takes a while to fill the form
	stamp, nonce := solveForm(t, body)
	form := url.Values{
		"form": {stamp}, "pow": {nonce}, "layout": {layoutOf(t, body)}, "form-id": {"form"}, "field-0": {"Ada"},
		"field-1": {"ada@example.org"},
	}
	if w := do(live, "POST", "/contact", form.Encode(), asForm, browser); w.Code != 200 {
		t.Fatalf("sending: %d\n%s", w.Code, w.Body)
	}
	for _, address := range []string{"/contact", "/club"} {
		w := do(live, "GET", address, browser)
		page := w.Body.String()
		if w.Code != 200 || !strings.Contains(page, `<p class="form-notice" role="status">All seats are taken.</p>`) ||
			strings.Contains(page, `method="post"`) {
			t.Errorf("%s shows the form full: %d\n%s", address, w.Code, page)
		}
	}
}

// A form page that asks the address of an entry to confirm it, in the theme as the visitor gets it: the link of the
// e-mail leads to the page, which shows the button that confirms it in place of the form, and then its text once sent.
func TestTheAddressOfAnEntryConfirmsItOnTheFormPage(t *testing.T) {
	env := newEnv(t)
	port, mails := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/contact.yaml", contactPage+"  confirm: true\n")
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	live := env.handler("live")
	browser := func(r *http.Request) { r.Host = "demo.example"; r.Header.Set("Accept", "text/html") }
	eventually(t, "live up", func() bool { return do(live, "GET", "/", browser).Header().Get("X-Camus-Release") != "" })

	body := do(live, "GET", "/contact", browser).Body.String()
	time.Sleep(3100 * time.Millisecond) // a person takes a while to fill the form
	stamp, nonce := solveForm(t, body)
	form := url.Values{
		"form": {stamp}, "pow": {nonce}, "layout": {layoutOf(t, body)}, "form-id": {"form"}, "field-0": {"Ada"},
		"field-1": {"ada@example.org"},
	}
	if w := do(live, "POST", "/contact", form.Encode(), asForm, browser); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Almost done: we sent you an e-mail with a link.") {
		t.Fatalf("sending: %d\n%s", w.Code, w.Body)
	}
	var link []string
	select {
	case text := <-mails:
		link = regexp.MustCompile(`https://demo\.example(/contact\?confirm=[^\s"<]+)`).FindStringSubmatch(decoded(text))
		if link == nil {
			t.Fatalf("the e-mail has no link:\n%s", decoded(text))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no e-mail")
	}

	page := do(live, "GET", link[1], browser)
	opened := page.Body.String()
	if page.Code != 200 || !strings.Contains(opened, `<p class="form-notice" role="status">Please confirm your entry`) ||
		!strings.Contains(opened, `<button type="submit">Confirm my entry</button>`) ||
		strings.Contains(opened, `id="form-field-0"`) || page.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("the link opened: %d %q\n%s", page.Code, page.Header().Get("Cache-Control"), opened)
	}
	token := regexp.MustCompile(`name="confirm" value="([^"]+)"`).FindStringSubmatch(opened)
	confirmed := do(live, "POST", "/contact", url.Values{"confirm": {html.UnescapeString(token[1])}}.Encode(), asForm,
		browser)
	if confirmed.Code != 200 || !strings.Contains(confirmed.Body.String(), "Thanks, we will answer soon.") {
		t.Fatalf("confirming: %d\n%s", confirmed.Code, confirmed.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/sites/demo/forms/entries?page=/contact", asAdmin); !strings.Contains(
		w.Body.String(), `"value":"ada@example.org"`) || !strings.Contains(w.Body.String(), `"confirmed":"`) {
		t.Errorf("the entry: %s", w.Body)
	}
}

// The entries of a form page whose entries go to the plugins come to those that hear of them, on the sites that use
// them: the live server keeps the entry, and the editorial server hands it to the plugin, with the site and its
// settings, the form page and every field; the entries of another form page do not go.
func TestTheEntriesOfAFormGoToThePluginsThatHearOfThem(t *testing.T) {
	var (
		mu    sync.Mutex
		heard []plugin.Event
	)
	crm := &plugin.Plugin{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Manifest: plugin.Manifest{
			API: plugin.APIVersion, ID: "crm", Version: "1.0.0", Title: "CRM",
			Events: []plugin.Subscription{{Type: plugin.EventFormEntry}},
		},
		OnEvent: func(_ context.Context, event plugin.Event) error {
			mu.Lock()
			defer mu.Unlock()
			heard = append(heard, event)
			return nil
		},
	}
	server := httptest.NewServer(crm.Handler("s3cret"))
	t.Cleanup(server.Close)
	t.Setenv("CAMUS_TEST_CRM_TOKEN", "s3cret")

	env := newEnv(t)
	port, _ := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n"+
		"plugins: {crm: {url: %q, rights: [forms], token_env: CAMUS_TEST_CRM_TOKEN}}\nplugin_data: {dir: %s}\n",
		t.TempDir(), port, server.URL, t.TempDir()))
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n"+
		"plugins: {crm: {list: members}}\n")
	env.write("sites/demo/contact.yaml", contactPage+"  to_plugins: true\n")
	env.write("sites/demo/other.yaml", strings.Replace(contactPage, "title: Contact", "title: Other", 1))
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	live := env.handler("live")
	browser := func(r *http.Request) { r.Host = "demo.example"; r.Header.Set("Accept", "text/html") }
	eventually(t, "live up", func() bool { return do(live, "GET", "/", browser).Header().Get("X-Camus-Release") != "" })

	send := func(address, name string) {
		t.Helper()
		body := do(live, "GET", address, browser).Body.String()
		time.Sleep(3100 * time.Millisecond) // a person takes a while to fill the form
		stamp, nonce := solveForm(t, body)
		form := url.Values{
			"form": {stamp}, "pow": {nonce}, "layout": {layoutOf(t, body)}, "form-id": {"form"}, "field-0": {name},
			"field-1": {"ada@example.org"},
		}
		if w := do(live, "POST", address, form.Encode(), asForm, browser); w.Code != 200 {
			t.Fatalf("sending %s: %d\n%s", address, w.Code, w.Body)
		}
	}
	send("/other", "Bea")
	send("/contact", "Ada")
	eventually(t, "the event of the entry", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(heard) > 0
	})
	time.Sleep(500 * time.Millisecond) // another would have come meanwhile
	mu.Lock()
	defer mu.Unlock()
	if len(heard) != 1 || heard[0].Type != plugin.EventFormEntry || heard[0].Subject != "demo:/contact" {
		t.Fatalf("the events: %+v", heard)
	}
	var entry plugin.FormEntry
	if err := heard[0].Decode(&entry); err != nil {
		t.Fatal(err)
	}
	if entry.Site.Name != "demo" || entry.Site.Settings["list"] != "members" || entry.URL != "/contact" ||
		entry.Link != "https://demo.example/contact" || entry.Title != "Contact" || entry.ID == "" ||
		len(entry.Fields) != 2 || entry.Fields[0] != (plugin.FormValue{Label: "Name", Value: "Ada"}) ||
		entry.Fields[1].Value != "ada@example.org" {
		t.Errorf("the entry: %+v", entry)
	}
}

// A form page with a field for files takes them on the live site, in the theme as the visitor gets it: its form sends
// files, the field names what it takes, the entry keeps them, the e-mail carries them, and the editorial UI downloads
// them as files the browser does not show. A page whose form takes no files reads none.
func TestTheFilesOfAFormArriveWithItsEntry(t *testing.T) {
	env := newEnv(t)
	port, mails := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/contact.yaml", contactPage+"    - {type: form-file, label: CV, accept: pdf, required: true}\n")
	env.write("sites/demo/club.yaml", clubWithForms)
	env.write("sites/demo/other.yaml", "type: form\ntitle: Other\nfields:\n  inputs:\n    - {type: form-input, label: Name}\n")
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	live := env.handler("live")
	browser := func(r *http.Request) { r.Host = "demo.example"; r.Header.Set("Accept", "text/html") }
	eventually(t, "live up", func() bool { return do(live, "GET", "/", browser).Header().Get("X-Camus-Release") != "" })

	body := do(live, "GET", "/contact", browser).Body.String()
	for _, want := range []string{
		`enctype="multipart/form-data"`, `id="form-field-2" name="field-2" type="file" accept=".pdf"`,
		`data-max="5242880" data-most="1"`, `aria-describedby="form-field-2-limits"`,
		`<small class="form-help" id="form-field-2-limits">PDF, at most 5 MB</small>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the form page lacks %q:\n%s", want, body)
		}
	}
	if club := do(live, "GET", "/club", browser).Body.String(); !strings.Contains(club, `enctype="multipart/form-data"`) {
		t.Errorf("the form in an element sends no files:\n%s", club)
	}
	time.Sleep(3100 * time.Millisecond) // a person takes a while to fill the form
	multi := func(page string, files map[string]string, values url.Values) (string, func(*http.Request)) {
		stamp, nonce := solveForm(t, page)
		var out strings.Builder
		parts := multipart.NewWriter(&out)
		form := url.Values{"form": {stamp}, "pow": {nonce}, "layout": {layoutOf(t, page)}, "form-id": {"form"}}
		for name, value := range values {
			form[name] = value
		}
		for name, value := range form {
			_ = parts.WriteField(name, value[0])
		}
		for name, content := range files {
			part, _ := parts.CreateFormFile(name, "cv.pdf")
			_, _ = part.Write([]byte(content))
		}
		_ = parts.Close()
		return out.String(), func(r *http.Request) {
			asForm(r)
			r.Header.Set("Content-Type", parts.FormDataContentType())
		}
	}
	data, kind := multi(body, map[string]string{"field-2": "%PDF-1.7 Ada"}, url.Values{
		"field-0": {"Ada"}, "field-1": {"ada@example.org"},
	})
	if w := do(live, "POST", "/contact", data, kind, browser); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Thanks, we will answer soon.") {
		t.Fatalf("sending: %d\n%s", w.Code, w.Body)
	}
	select {
	case text := <-mails:
		// the parts as the test server reads them: the text and the HTML, then the file in base64
		if !strings.Contains(text, "CV: cv.pdf") || !strings.Contains(text, base64.StdEncoding.EncodeToString([]byte(
			"%PDF-1.7 Ada"))) {
			t.Errorf("the e-mail:\n%s", text)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no e-mail")
	}
	entries := do(editorial, "GET", "/_camus/api/sites/demo/forms/entries?page=/contact", asAdmin).Body.String()
	id := regexp.MustCompile(`"id":"([^"]+)"`).FindStringSubmatch(entries)
	if id == nil || !strings.Contains(entries, `"files":[{"n":0,"name":"cv.pdf","type":"application/pdf","size":12}]`) {
		t.Fatalf("the entry: %s", entries)
	}
	w := do(editorial, "GET", "/_camus/api/sites/demo/forms/file?page=/contact&id="+id[1]+"&n=0", asAdmin)
	if w.Code != 200 || w.Body.String() != "%PDF-1.7 Ada" || w.Header().Get("Content-Type") != "application/octet-stream" ||
		w.Header().Get("Content-Disposition") != "attachment; filename=cv.pdf" ||
		w.Header().Get("Content-Security-Policy") != "sandbox" {
		t.Errorf("the download: %d %v %q", w.Code, w.Header(), w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/sites/demo/forms/file?page=/contact&id="+id[1]+"&n=1",
		asAdmin); w.Code != 404 {
		t.Errorf("a file the entry does not have: %d", w.Code)
	}

	other := do(live, "GET", "/other", browser).Body.String()
	data, kind = multi(other, map[string]string{"field-1": "%PDF-1.7"}, url.Values{"field-0": {"Ada"}})
	if w := do(live, "POST", "/other", data, kind, browser); w.Code != 200 ||
		strings.Contains(w.Body.String(), "Thank you") {
		t.Errorf("a page that takes no files took a form with files: %d\n%s", w.Code, w.Body)
	}
}
