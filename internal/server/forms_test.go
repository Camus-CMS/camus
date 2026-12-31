package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// A form page on the live site: its fields as the theme renders them, made for each request; a form sent to it is kept
// as an entry and goes by e-mail to the address of the page. The publishers read the entries in the editorial UI, as
// CSV too, and delete them. The preview shows the form switched off, and the page is not in the HTML of the release.
func TestAFormPageTakesItsEntries(t *testing.T) {
	env := newEnv(t)
	port, mails := mailServer(t)
	env.configure(fmt.Sprintf("visitors: {dir: %s}\n"+
		"mail: {from: noreply@demo.example, smtp: {host: 127.0.0.1, port: %d, tls: none}}\n", t.TempDir(), port))
	env.write("site-store/demo.yaml", "hosts: [demo.test, demo.example]\ndefault: true\nbase_url: https://demo.example\n")
	env.write("sites/demo/contact.yaml", "type: form\ntitle: Contact\nfields:\n"+
		"  to: office@demo.example\n"+
		"  sent: Thanks, we will answer soon.\n"+
		"  keep: 30\n"+
		"  inputs:\n"+
		"    - {type: form-input, label: Name, required: true}\n"+
		"    - {type: form-input, label: E-mail, kind: email, required: true}\n"+
		"    - {type: form-choice, label: Topic, options: \"Tickets\\nMembership\"}\n"+
		"    - {type: form-input, label: Message, kind: textarea}\n"+
		"    - {type: form-consent, text: I agree.}\n"+
		"    - {type: form-input, label: Member number, when_field: Topic, when_values: Membership}\n")
	editorial := env.handler("editorial")
	if w := do(editorial, "POST", "/_camus/api/publish", `{}`, asAdmin); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	live := env.handler("live")
	browser := func(r *http.Request) { r.Host = "demo.example"; r.Header.Set("Accept", "text/html") }
	eventually(t, "live up", func() bool { return do(live, "GET", "/", browser).Header().Get("X-Camus-Release") != "" })

	page := do(live, "GET", "/contact", browser)
	body := page.Body.String()
	if page.Code != 200 || !strings.Contains(body, `method="post" action="/contact"`) ||
		!strings.Contains(body, `<label class="form-label" for="form-field-1">`) ||
		!strings.Contains(body, `name="field-1" type="email"`) ||
		!strings.Contains(body, `type="radio" name="field-2" value="Membership"`) ||
		!strings.Contains(body, `name="field-4" type="checkbox" value="yes" required`) ||
		// the member number shows only while the topic is membership: the script of the form hides it
		!strings.Contains(body, `data-show-if="field-2" data-show-is="one-of" data-show-values="[&#34;Membership&#34;]">`) ||
		!strings.Contains(body, "function shownFields") ||
		strings.Contains(body, "/_camus/") {
		t.Fatalf("the page: %d\n%s", page.Code, body)
	}
	if cc := page.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Errorf("the form with its stamp is kept: %s", cc)
	}
	preview := func(edits func(*http.Request)) string {
		return do(editorial, "GET", "/_camus/preview/demo/contact", browser, edits).Body.String()
	}
	notEditing := func(r *http.Request) { asEditor(r); r.AddCookie(&http.Cookie{Name: "camus_edit", Value: "0"}) }
	if shown := preview(notEditing); !strings.Contains(shown, "The form is sent on the live site only.") ||
		!strings.Contains(shown, "<fieldset disabled") {
		t.Errorf("the preview:\n%s", shown)
	}
	// while the page is edited its inputs are switched off one by one: a browser switches off every button in a set
	// that is, also the tools to add, change, move and delete a field
	editing := preview(asEditor)
	if !strings.Contains(editing, `data-camus-element="fields.inputs.0"`) ||
		strings.Contains(editing, "<fieldset disabled") {
		t.Errorf("the tools of the fields are switched off with the form:\n%s", editing)
	}
	inputs := regexp.MustCompile(`<(?:input|textarea|select) [^>]*name="field-[^>]*>`).FindAllString(editing, -1)
	if len(inputs) < 5 {
		t.Errorf("not all inputs of the form are there: %q", inputs)
	}
	for _, input := range inputs {
		if !strings.HasSuffix(input, " disabled>") {
			t.Errorf("an input of the form is on while the page is edited: %s", input)
		}
	}

	stamp, nonce := solveForm(t, body)
	layout := layoutOf(t, body)
	time.Sleep(3100 * time.Millisecond) // a person takes a while to fill the form
	form := url.Values{
		"form": {stamp}, "pow": {nonce}, "layout": {layout}, "form-id": {"form"}, "field-0": {"Ada"},
		"field-1": {"ada@example.org"}, "field-2": {"Tickets"}, "field-3": {"Two, please.\r\n=SUM(1)"}, "field-4": {"yes"},
	}
	if w := do(live, "POST", "/contact", form.Encode(), asForm, func(r *http.Request) {
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	}); w.Code != http.StatusForbidden {
		t.Errorf("a form from another site: %d", w.Code)
	}
	if w := do(live, "POST", "/contact", form.Encode(), asForm, browser); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "Thanks, we will answer soon.") || strings.Contains(w.Body.String(), "field-0") {
		t.Fatalf("sending: %d\n%s", w.Code, w.Body)
	}
	select {
	case text := <-mails:
		text = strings.ReplaceAll(text, "\r\n", "\n")
		if !strings.Contains(text, "A new entry of the form “Contact”") || !strings.Contains(text, "Name: Ada") ||
			!strings.Contains(text, "Message:\nTwo, please.\n=SUM(1)") {
			t.Errorf("the e-mail:\n%s", text)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no e-mail")
	}

	w := do(editorial, "GET", "/_camus/api/sites/demo/forms", asAdmin)
	var forms struct {
		Forms []struct {
			Page    string `json:"page"`
			Title   string `json:"title"`
			Entries int    `json:"entries"`
		} `json:"forms"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &forms); err != nil || len(forms.Forms) != 1 ||
		forms.Forms[0].Page != "/contact" || forms.Forms[0].Title != "Contact" || forms.Forms[0].Entries != 1 {
		t.Fatalf("the forms: %d %s", w.Code, w.Body)
	}
	w = do(editorial, "GET", "/_camus/api/sites/demo/forms/entries?page=/contact", asAdmin)
	var entries struct {
		Entries []struct {
			ID     string `json:"id"`
			Fields []struct{ Label, Value string }
		} `json:"entries"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &entries); err != nil || len(entries.Entries) != 1 ||
		len(entries.Entries[0].Fields) != 5 || entries.Entries[0].Fields[2].Value != "Tickets" {
		t.Fatalf("the entries: %d %s", w.Code, w.Body)
	}
	csv := do(editorial, "GET", "/_camus/api/sites/demo/forms/entries?page=/contact&format=csv", asAdmin)
	text := strings.TrimPrefix(csv.Body.String(), "\ufeff")
	if csv.Code != 200 || !strings.HasPrefix(text, "time,Name,E-mail,Topic,Message,I agree.,language\n") ||
		!strings.Contains(text, ",Ada,ada@example.org,Tickets,\"Two, please.\n=SUM(1)\",yes,") {
		t.Errorf("the CSV: %d %q", csv.Code, text)
	}
	if !strings.Contains(csv.Header().Get("Content-Disposition"), `filename="form-demo-contact.csv"`) {
		t.Errorf("the CSV is named %q", csv.Header().Get("Content-Disposition"))
	}
	if w := do(editorial, "GET", "/_camus/api/sites/demo/forms", func(r *http.Request) {
		r.Header.Set("X-Auth-Request-User", "erin")
	}); w.Code != http.StatusForbidden {
		t.Errorf("someone who does not publish the site reads the forms: %d", w.Code)
	}
	id := entries.Entries[0].ID
	if w := do(editorial, "DELETE", "/_camus/api/sites/demo/forms/entries?page=/contact&id="+id, asAdmin); w.Code != 204 {
		t.Fatalf("deleting the entry: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "DELETE", "/_camus/api/sites/demo/forms/entries?page=/contact&id="+id, asAdmin); w.Code != 404 {
		t.Errorf("deleting it again: %d %s", w.Code, w.Body)
	}
	if w := do(editorial, "GET", "/_camus/api/sites/demo/forms", asAdmin); !strings.Contains(w.Body.String(), `"forms":[]`) {
		t.Errorf("the forms at last: %s", w.Body)
	}
}

// layoutOf is the hash of the fields of the form of a page (see visitor.formLayout).
func layoutOf(t *testing.T, page string) string {
	t.Helper()
	_, rest, found := strings.Cut(page, `name="layout" value="`)
	value, _, closed := strings.Cut(rest, `"`)
	if !found || !closed {
		t.Fatalf("no layout:\n%s", page)
	}
	return value
}
