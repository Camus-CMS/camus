package visitor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/schema"
)

// contactForm is the fields of a contact form page: a name, an address, a topic, a message and the consent.
func contactForm() map[string]any {
	return map[string]any{
		"inputs": []any{
			map[string]any{"type": "form-input", "label": "Name", "required": true},
			map[string]any{"type": "form-input", "label": "E-mail", "kind": "email", "required": true},
			map[string]any{"type": "form-choice", "label": "Topic", "options": "Tickets\nMembership\n", "required": true},
			map[string]any{"type": "text", "body": "Tell us more."}, // no field
			map[string]any{"type": "form-input", "label": "Message", "kind": "textarea"},
			map[string]any{"type": "form-consent", "text": "I agree to the privacy policy."},
		},
		"to":   "office@demo.example, Board@Demo.example; office@demo.example",
		"copy": true,
		"keep": 30,
	}
}

var layoutField = regexp.MustCompile(`name="layout" value="([^"]+)"`)

// withEntries serves the fixture with the entries of the forms in its store.
func (fx *fixture) withEntries() {
	fx.t.Helper()
	fx.cfg.Entries, fx.store.Now = fx.store, fx.cfg.Now
	fx.serve(fx.cfg)
}

// formPage is what the form page /contact of demo shows to a request: shown, or with form sent to it.
func (fx *fixture) formPage(fields map[string]any, form url.Values) FormView {
	fx.t.Helper()
	r := httptest.NewRequest("GET", "https://demo.example/contact", nil)
	if form != nil {
		r = r.WithContext(context.WithValue(r.Context(), postedKey{}, true))
		r.Form, r.PostForm = form, form
	}
	view := fx.service.FormPage(r, fx.sites["demo.example"], PageRequest{
		Path: "/contact", Link: "/contact", Action: "/contact", Lang: "en", Title: "Contact", Fields: fields,
	})
	fx.service.Wait()
	return view
}

// fill is the form of the page as a person fills it in, a while after it was shown, with values by field.
func (fx *fixture) fill(fields map[string]any, values map[string][]string) url.Values {
	fx.t.Helper()
	shown := fx.formPage(fields, nil)
	stamp, layout := stampField.FindStringSubmatch(string(shown.Open)), layoutField.FindStringSubmatch(string(shown.Open))
	if stamp == nil || layout == nil {
		fx.t.Fatalf("the form has no stamp or layout:\n%s", shown.Open)
	}
	fx.pass(5 * time.Second)
	form := url.Values{
		"form": {stamp[1]}, "pow": {work(stamp[1])}, "layout": {layout[1]}, "form-id": {"form"}, "website": {""},
	}
	for name, value := range values {
		form[name] = value
	}
	return form
}

// A visitor sends a form: what is missing or wrong is shown at its field with what was sent, and nothing is kept;
// once it is right it is kept as an entry with the labels of its fields, goes to each address of the page once, with
// the answer to the sender, and a copy to the sender, and the event is counted.
func TestAVisitorSendsAForm(t *testing.T) {
	fx := newFixture(t)
	fx.withEntries()
	fields := contactForm()

	shown := fx.formPage(fields, nil)
	if shown.Sent || shown.Status != http.StatusOK || len(shown.Fields) != 6 {
		t.Fatalf("the form shown: %+v", shown)
	}
	if shown.Fields[1].ID != "form-field-1" || shown.Fields[1].Name != "field-1" {
		t.Errorf("the second field: %+v", shown.Fields[1])
	}
	if !strings.Contains(string(shown.Close), ">Send</button>") || !strings.Contains(string(shown.Open), `name="website"`) {
		t.Errorf("the form around the fields:\n%s\n%s", shown.Open, shown.Close)
	}

	wrong := fx.formPage(fields, fx.fill(fields, map[string][]string{
		"field-0": {"  "}, "field-1": {"anna@"}, "field-2": {"Parking"}, "field-4": {"Hello"},
	}))
	if wrong.Sent || wrong.Status != http.StatusUnprocessableEntity || !strings.Contains(wrong.Error, "Some fields") {
		t.Fatalf("a form with mistakes: %+v", wrong)
	}
	problems := []string{
		wrong.Fields[0].Problem, wrong.Fields[1].Problem, wrong.Fields[2].Problem, wrong.Fields[4].Problem,
		wrong.Fields[5].Problem,
	}
	want := []string{
		"Please fill in this field.", "This is no e-mail address.", "Please choose among the options.", "",
		"Please tick the box to send the form.",
	}
	if !slices.Equal(problems, want) {
		t.Errorf("the problems: %q, want %q", problems, want)
	}
	if !slices.Equal(wrong.Fields[4].Values, []string{"Hello"}) {
		t.Errorf("what was sent is not shown again: %+v", wrong.Fields[4])
	}
	if entries, _ := fx.store.FormEntries(t.Context(), "demo", "/contact"); len(entries) != 0 {
		t.Fatalf("a form with mistakes was kept: %+v", entries)
	}

	sent := fx.formPage(fields, fx.fill(fields, map[string][]string{
		"field-0": {" Anna  Berg "}, "field-1": {"Anna@Example.org"}, "field-2": {"Tickets"},
		"field-4": {"Two tickets,\r\nplease."}, "field-5": {"yes"},
	}))
	if !sent.Sent || sent.Notice != "Thank you. Your entry has arrived." || len(sent.Fields) != 0 {
		t.Fatalf("the form was not taken: %+v", sent)
	}
	entries, err := fx.store.FormEntries(t.Context(), "demo", "/contact")
	if err != nil || len(entries) != 1 {
		t.Fatalf("the entries: %+v, %v", entries, err)
	}
	entry := entries[0]
	got := make([]string, 0, len(entry.Fields))
	for _, field := range entry.Fields {
		got = append(got, field.Label+"="+field.Value)
	}
	wantFields := []string{
		"Name=Anna Berg", "E-mail=Anna@Example.org", "Topic=Tickets", "Message=Two tickets,\nplease.",
		"I agree to the privacy policy.=yes",
	}
	if !slices.Equal(got, wantFields) {
		t.Errorf("the entry: %q, want %q", got, wantFields)
	}
	if entry.Lang != "en" || entry.Until.Sub(entry.At) != 30*24*time.Hour {
		t.Errorf("the entry is kept until %v from %v, in %q", entry.Until, entry.At, entry.Lang)
	}

	mails := fx.outbox.Sent()
	var to []string
	for _, msg := range mails {
		to = append(to, msg.To)
	}
	slices.Sort(to)
	if !slices.Equal(to, []string{"anna@example.org", "board@demo.example", "office@demo.example"}) {
		t.Fatalf("the e-mails went to %q", to)
	}
	for _, msg := range mails {
		switch msg.To {
		case "anna@example.org":
			// nobody confirmed the address: the copy carries nothing of what was sent, which would else go to any
			// address the form was given
			if msg.Subject != "Your entry: Contact" || msg.Kind != mailFormCopy {
				t.Errorf("the copy: %q (%s)", msg.Subject, msg.Kind)
			}
			for _, sent := range []string{"Two tickets", "Anna Berg", "Tickets", "Message"} {
				if strings.Contains(msg.Text, sent) {
					t.Errorf("the copy to an address nobody confirmed carries %q:\n%s", sent, msg.Text)
				}
			}
			continue
		}
		if !strings.Contains(msg.Text, "Message:\nTwo tickets,\nplease.") || !strings.Contains(msg.Text, "Topic: Tickets") {
			t.Errorf("the e-mail to %s:\n%s", msg.To, msg.Text)
		}
		switch msg.To {
		default:
			if msg.Subject != "New entry: Contact" || !slices.Contains(msg.Header, [2]string{"Reply-To", "anna@example.org"}) {
				t.Errorf("the e-mail to %s: %q, %q", msg.To, msg.Subject, msg.Header)
			}
		}
	}
	if !slices.Contains(*fx.events, "demo form /contact") {
		t.Errorf("the events: %q", *fx.events)
	}
	fx.addressless("visitor sends a form")

	// the same stamp a second time is a program's
	again := fx.fill(fields, map[string][]string{
		"field-0": {"Anna"}, "field-1": {"a@example.org"},
		"field-2": {"Tickets"}, "field-5": {"yes"},
	})
	if view := fx.formPage(fields, again); !view.Sent {
		t.Fatalf("the form was not taken: %+v", view)
	}
	if view := fx.formPage(fields, again); !view.Sent {
		t.Fatalf("a stamp used twice is not answered as taken: %+v", view)
	}
	if entries, _ := fx.store.FormEntries(t.Context(), "demo", "/contact"); len(entries) != 2 {
		t.Errorf("a stamp used twice was kept: %d entries", len(entries))
	}
}

// What looks like a program is answered as if it had been taken, and nothing is kept or sent; a form whose fields
// changed since it was shown is shown again; a page that names no address keeps the entry all the same.
func TestAFormOfAProgramIsNotKept(t *testing.T) {
	fx := newFixture(t)
	fx.withEntries()
	fields := contactForm()
	fields["to"] = ""
	values := map[string][]string{
		"field-0": {"Anna"}, "field-1": {"anna@example.org"}, "field-2": {"Tickets"},
		"field-5": {"yes"},
	}

	trap := fx.fill(fields, values)
	trap.Set("website", "https://spam.example")
	if view := fx.formPage(fields, trap); !view.Sent {
		t.Fatalf("the honeypot: %+v", view)
	}
	fast := fx.fill(fields, values)
	fx.pass(-4 * time.Second)
	if view := fx.formPage(fields, fast); !view.Sent {
		t.Fatalf("a form sent at once: %+v", view)
	}
	fx.pass(4 * time.Second)
	if entries, _ := fx.store.FormEntries(t.Context(), "demo", "/contact"); len(entries) != 0 {
		t.Fatalf("a program's form was kept: %+v", entries)
	}

	changed := fx.fill(fields, values)
	fields["inputs"] = append(fields["inputs"].([]any), map[string]any{"type": "form-input", "label": "Phone"})
	if view := fx.formPage(fields, changed); view.Sent || view.Status != http.StatusConflict {
		t.Fatalf("a form whose fields changed: %+v", view)
	}

	if view := fx.formPage(fields, fx.fill(fields, values)); !view.Sent {
		t.Fatalf("the form was not taken: %+v", view)
	}
	if entries, _ := fx.store.FormEntries(t.Context(), "demo", "/contact"); len(entries) != 1 {
		t.Errorf("the entries: %+v", entries)
	}
	if mails := fx.outbox.Sent(); len(mails) != 1 || mails[0].To != "anna@example.org" {
		t.Errorf("the e-mails: %+v", mails)
	}
}

// Without a store for the entries the form is not taken; the fields check what they hold.
func TestTheFieldsOfAFormCheckWhatTheyHold(t *testing.T) {
	fx := newFixture(t)
	fields := map[string]any{"inputs": []any{
		map[string]any{"type": "form-input", "label": "Phone", "kind": "tel"},
		map[string]any{"type": "form-input", "label": "Guests", "kind": "number"},
		map[string]any{"type": "form-input", "label": "Day", "kind": "date"},
		map[string]any{"type": "form-input", "label": "Note"},
		map[string]any{"type": "form-choice", "label": "Days", "options": "Fri\nSat\nSun", "multiple": true},
		map[string]any{"type": "form-choice", "label": "Meal", "options": "Fish\nVegetables"},
	}}
	if view := fx.formPage(fields, fx.fill(fields, nil)); view.Status != http.StatusServiceUnavailable {
		t.Fatalf("a form without a store: %+v", view)
	}
	fx.withEntries()
	cases := []struct {
		field, value, problem string
	}{
		{"field-0", "+49 (0)251 / 123-45", ""},
		{"field-0", "12", "This is no phone number."},
		{"field-0", "call me", "This is no phone number."},
		{"field-1", "2,5", ""},
		{"field-1", "two", "This is no number."},
		{"field-2", "2026-12-24", ""},
		{"field-2", "24.12.2026", "This is no date."},
		{"field-3", strings.Repeat("x", maxFormLine+1), "This is too long."},
	}
	for _, c := range cases {
		view := fx.formPage(fields, fx.fill(fields, map[string][]string{c.field: {c.value}}))
		index := int(c.field[len(c.field)-1] - '0')
		if c.problem == "" && !view.Sent || c.problem != "" && (view.Sent || view.Fields[index].Problem != c.problem) {
			t.Errorf("%s = %q: %+v", c.field, c.value, view)
		}
	}
	several := fx.formPage(fields, fx.fill(fields, map[string][]string{"field-4": {"Sat", "Fri", "Sat"}}))
	one := fx.formPage(fields, fx.fill(fields, map[string][]string{"field-5": {"Fish", "Vegetables"}}))
	if !several.Sent || one.Sent || one.Fields[5].Problem != "Please choose among the options." {
		t.Errorf("choosing several: %+v; one only: %+v", several, one)
	}
	entries, _ := fx.store.FormEntries(t.Context(), "demo", "/contact")
	if len(entries) == 0 || entries[0].Fields[4].Value != "Sat, Fri" {
		t.Errorf("the options chosen: %+v", entries)
	}
}

// A field that shows only while another field of the form has a value that meets its condition is not checked while it
// does not show, and what was sent in it is not kept, nor taken for the address of the sender; a field by a field that
// does not show does not show either. A changed condition changes the form.
func TestAFieldOfAFormIsLeftOutWhileItsConditionDoesNotHold(t *testing.T) {
	fx := newFixture(t)
	fx.withEntries()
	fields := map[string]any{
		"inputs": []any{
			map[string]any{"type": "form-input", "label": "Name", "required": true},
			map[string]any{"type": "form-choice", "label": "Member?", "options": "Yes\nNo", "required": true},
			map[string]any{"type": "form-input", "label": "Number", "required": true, "when_field": "Member?",
				"when_values": "Yes"},
			map[string]any{"type": "form-input", "label": "E-mail", "kind": "email", "required": true,
				"when_field": "Member?", "when_is": "none-of", "when_values": "Yes"},
			map[string]any{"type": "form-choice", "label": "Newsletter", "options": "Monthly", "when_field": "E-mail",
				"when_is": "filled"},
			map[string]any{"type": "form-consent", "text": "Send it monthly.", "when_field": "Newsletter"},
			map[string]any{"type": "form-input", "label": "Persons", "kind": "number"},
			map[string]any{"type": "form-input", "label": "Who comes along", "required": true, "when_field": "Persons",
				"when_is": "more", "when_values": "1"},
		},
		"to":   "office@demo.example",
		"copy": true,
	}
	labels := func() []string {
		entries, _ := fx.store.FormEntries(t.Context(), "demo", "/contact")
		if len(entries) == 0 {
			return nil
		}
		var out []string
		for _, field := range entries[0].Fields {
			out = append(out, field.Label+"="+field.Value)
		}
		return out
	}

	missing := fx.formPage(fields, fx.fill(fields, map[string][]string{
		"field-0": {"Anna"}, "field-1": {"Yes"}, "field-3": {"not an address"},
	}))
	if missing.Sent || missing.Fields[2].Problem != "Please fill in this field." || missing.Fields[3].Problem != "" {
		t.Fatalf("a member without a number: %+v", missing)
	}

	// a member: the address and the newsletter, which do not show, are neither checked nor kept, nor the consent by
	// the newsletter, which does not show either
	member := fx.formPage(fields, fx.fill(fields, map[string][]string{
		"field-0": {"Anna"}, "field-1": {"Yes"}, "field-2": {"17"}, "field-3": {"anna@example.org"},
		"field-4": {"Monthly"},
	}))
	if !member.Sent {
		t.Fatalf("a member: %+v", member)
	}
	if got := labels(); !slices.Equal(got, []string{"Name=Anna", "Member?=Yes", "Number=17", "Persons="}) {
		t.Errorf("the entry of a member: %q", got)
	}
	if mails := fx.outbox.Sent(); len(mails) != 1 || mails[0].To != "office@demo.example" {
		t.Errorf("an address that did not show got a copy: %+v", mails)
	}

	// no member: the address shows and is the sender's; the consent shows while the newsletter is chosen
	consent := fx.formPage(fields, fx.fill(fields, map[string][]string{
		"field-0": {"Ben"}, "field-1": {"No"}, "field-3": {"ben@example.org"}, "field-4": {"Monthly"},
	}))
	if consent.Sent || consent.Fields[5].Problem != "Please tick the box to send the form." {
		t.Fatalf("the consent by the newsletter: %+v", consent)
	}
	guest := fx.formPage(fields, fx.fill(fields, map[string][]string{
		"field-0": {"Ben"}, "field-1": {"No"}, "field-2": {"99"}, "field-3": {"ben@example.org"},
	}))
	if !guest.Sent {
		t.Fatalf("no member: %+v", guest)
	}
	if got := labels(); !slices.Equal(got, []string{
		"Name=Ben", "Member?=No", "E-mail=ben@example.org", "Newsletter=", "Persons=",
	}) {
		t.Errorf("the entry of no member: %q", got)
	}
	if mails := fx.outbox.Sent(); len(mails) != 3 || !slices.ContainsFunc(mails, func(msg mail.Message) bool {
		return msg.To == "ben@example.org"
	}) {
		t.Errorf("the sender's copy: %+v", mails)
	}

	// more than one person: who comes along is required; one person: it is not asked, and not kept
	alone := fx.formPage(fields, fx.fill(fields, map[string][]string{
		"field-0": {"Dora"}, "field-1": {"Yes"}, "field-2": {"5"}, "field-6": {"1"}, "field-7": {"Eve"},
	}))
	if !alone.Sent {
		t.Fatalf("one person: %+v", alone)
	}
	if got := labels(); !slices.Contains(got, "Persons=1") || slices.ContainsFunc(got, func(label string) bool {
		return strings.HasPrefix(label, "Who comes along")
	}) {
		t.Errorf("the entry of one person: %q", got)
	}
	two := fx.formPage(fields, fx.fill(fields, map[string][]string{
		"field-0": {"Dora"}, "field-1": {"Yes"}, "field-2": {"5"}, "field-6": {"2"},
	}))
	if two.Sent || two.Fields[7].Problem != "Please fill in this field." {
		t.Fatalf("two persons without the other: %+v", two)
	}

	// a form shown before its condition changed is shown again
	before := fx.fill(fields, map[string][]string{"field-0": {"Cleo"}, "field-1": {"Yes"}, "field-2": {"3"}})
	fields["inputs"].([]any)[2].(map[string]any)["when_values"] = "Yes\nNo"
	if view := fx.formPage(fields, before); view.Sent || view.Status != http.StatusConflict {
		t.Errorf("a form whose condition changed: %+v", view)
	}
}

// The script of a form page shows a field as the server does: it compares the values of a field as
// schema.FormCondition.Holds does, case by case, and a field by a field that does not show does not show either (it
// is run in Node, where there is one).
func TestTheScriptOfAFormShowsAFieldAsTheServerDoes(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	type check struct {
		Is     string   `json:"is"`
		Values []string `json:"values"`
		Sent   []string `json:"sent"`
	}
	var checks []check
	for _, is := range schema.FormComparisons {
		for _, values := range [][]string{nil, {"Yes"}, {"18"}, {"2026-12-24"}, {"Yes", "no"}} {
			for _, sent := range [][]string{nil, {"yes"}, {"No"}, {"17,5"}, {"18"}, {"19"}, {"2026-12-25"},
				{"2026-01-01"}, {"many"}, {"Yes", "no"}} {
				checks = append(checks, check{is, values, sent})
			}
		}
	}
	var want []bool
	for _, c := range checks {
		want = append(want, schema.FormCondition{Is: c.Is, Values: c.Values}.Holds(c.Sent))
	}
	cases, _ := json.Marshal(checks)
	program := `const m = require("./web/form.js");
const checks = ` + string(cases) + `;
const fields = [
  {name: "field-2", when: "field-1", is: "one-of", values: ["Yes"]},
  {name: "field-4", when: "field-1", is: "none-of", values: ["Yes"]},
  {name: "field-5", when: "field-4", is: "filled", values: []},
];
const sent = [{"field-1": ["Yes"], "field-4": ["Monthly"]}, {"field-1": ["No"], "field-4": ["Monthly"]}, {}];
console.log(JSON.stringify({
  holds: checks.map((c) => m.holds(c.is, c.values || [], c.sent || [])),
  shown: sent.map((values) => m.shownFields(fields, (name) => values[name] || [])),
}));`
	out, err := exec.Command(node, "-e", program).Output()
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Holds []bool   `json:"holds"`
		Shown [][]bool `json:"shown"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err, string(out))
	}
	for i, c := range checks {
		if i >= len(got.Holds) || got.Holds[i] != want[i] {
			t.Errorf("%s %q with %q: the script says otherwise than the server (%v)", c.Is, c.Values, c.Sent, want[i])
		}
	}
	if fmt.Sprint(got.Shown) != "[[true false false] [false true true] [false true false]]" {
		t.Errorf("shown: %v", got.Shown)
	}
}

// An entry is kept until its time and then goes; the editors see the forms with entries and delete them, one or all.
func TestTheEntriesOfAFormGoAtTheirTime(t *testing.T) {
	fx := newFixture(t)
	fx.withEntries()
	fields := contactForm()
	fields["to"], fields["keep"] = "", 2
	values := map[string][]string{
		"field-0": {"Anna"}, "field-1": {"anna@example.org"}, "field-2": {"Tickets"},
		"field-5": {"yes"},
	}
	for day := range 3 { // one a day: the first is gone on the third
		if view := fx.formPage(fields, fx.fill(fields, values)); !view.Sent {
			t.Fatalf("the form was not taken: %+v", view)
		}
		if day < 2 {
			fx.pass(24 * time.Hour)
		}
	}
	demo := fx.sites["demo.example"]
	forms, err := fx.service.Forms(t.Context(), demo)
	if err != nil || len(forms) != 1 || forms[0].Page != "/contact" || forms[0].Title != "Contact" ||
		forms[0].Entries != 2 {
		t.Fatalf("the forms on the third day: %+v, %v", forms, err)
	}
	if gone, err := fx.service.ExpireEntries(t.Context()); err != nil || gone != 0 { // reading took it away
		t.Errorf("expired: %d, %v", gone, err)
	}
	entries, _ := fx.service.FormEntries(t.Context(), demo, "/contact")
	if len(entries) != 2 {
		t.Fatalf("the entries: %+v", entries)
	}
	if err := fx.service.DeleteFormEntries(t.Context(), "pat", demo, "/contact", entries[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := fx.service.DeleteFormEntries(t.Context(), "pat", demo, "/contact", entries[0].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting it again: %v", err)
	}
	fx.pass(48 * time.Hour)
	if gone, err := fx.service.ExpireEntries(t.Context()); err != nil || gone != 1 {
		t.Errorf("expired: %d, %v", gone, err)
	}
	if forms, _ := fx.service.Forms(t.Context(), demo); len(forms) != 0 {
		t.Errorf("a form without entries is listed: %+v", forms)
	}
	if view := fx.formPage(fields, fx.fill(fields, values)); !view.Sent {
		t.Fatalf("the form was not taken: %+v", view)
	}
	if err := fx.service.DeleteFormEntries(t.Context(), "pat", demo, "/contact", ""); err != nil {
		t.Fatal(err)
	}
	if entries, _ := fx.service.FormEntries(t.Context(), demo, "/contact"); len(entries) != 0 {
		t.Errorf("all deleted, but: %+v", entries)
	}
	if !strings.Contains(fx.logs.String(), "form entries deleted") {
		t.Errorf("the log:\n%s", fx.logs)
	}
}

// A form takes as many entries as its limit, say for the seats of an event: it shows how many places are left where
// the page asks for it, and its own text in place of the fields once it is full, also to a form sent to it then; an
// entry deleted frees its place.
func TestAFormTakesNoMoreEntriesThanItsLimit(t *testing.T) {
	fx := newFixture(t)
	fx.withEntries()
	fields := map[string]any{
		"inputs":    []any{map[string]any{"type": "form-input", "label": "Name", "required": true}},
		"limit":     2,
		"show_left": true,
		"full":      "All seats are taken.",
	}
	left := func(want string) {
		t.Helper()
		shown := fx.formPage(fields, nil)
		if shown.Full || !strings.Contains(string(shown.Open), `<p class="form-help form-left">`+want+`</p>`) {
			t.Errorf("the places left, want %q: %+v", want, shown)
		}
	}
	send := func(name string) FormView {
		t.Helper()
		return fx.formPage(fields, fx.fill(fields, map[string][]string{"field-0": {name}}))
	}

	left("Places left: 2")
	if view := send("Ada"); !view.Sent {
		t.Fatalf("the first entry: %+v", view)
	}
	left("Places left: 1")
	late := fx.fill(fields, map[string][]string{"field-0": {"Cleo"}}) // shown while a place was left
	if view := send("Ben"); !view.Sent {
		t.Fatalf("the last place: %+v", view)
	}
	full := fx.formPage(fields, nil)
	if !full.Full || full.Sent || full.Status != http.StatusOK || full.Notice != "All seats are taken." ||
		full.Open != "" || len(full.Fields) != 0 {
		t.Errorf("the full form: %+v", full)
	}
	if view := fx.formPage(fields, late); !view.Full || view.Status != http.StatusConflict {
		t.Errorf("a form sent once it is full: %+v", view)
	}
	entries, err := fx.store.FormEntries(t.Context(), "demo", "/contact")
	if err != nil || len(entries) != 2 {
		t.Fatalf("the entries: %+v, %v", entries, err)
	}

	if err := fx.service.DeleteFormEntries(t.Context(), "pat", fx.sites["demo.example"], "/contact",
		entries[0].ID); err != nil {
		t.Fatal(err)
	}
	left("Places left: 1")
	if view := send("Cleo"); !view.Sent {
		t.Fatalf("the place freed: %+v", view)
	}
	delete(fields, "full")
	delete(fields, "show_left")
	if full := fx.formPage(fields, nil); !full.Full || full.Notice != "The form takes no more entries." {
		t.Errorf("the full form without a text of its own: %+v", full)
	}
	fields["limit"] = 3
	if shown := fx.formPage(fields, nil); shown.Full || strings.Contains(string(shown.Open), "form-left") {
		t.Errorf("the places left are shown where the page does not ask for it:\n%s", shown.Open)
	}
}

var confirmLink = regexp.MustCompile(`https://demo\.example/contact\?confirm=(\S+)`)

// A form page that asks the address of an entry to confirm it: the entry waits, and the address gets a link to the
// page, where a button confirms it; only then is it an entry, with the moment of the consent, and do the e-mails go.
// A second click is fine; a link whose day is over no longer holds, and the entry that waited for it is taken away.
// A field for an e-mail address that is not required is required then.
func TestAFormEntryCountsOnceItsAddressConfirmsIt(t *testing.T) {
	fx := newFixture(t)
	fx.withEntries()
	fields := contactForm()
	fields["confirm"] = true
	values := map[string][]string{
		"field-0": {"Anna"}, "field-1": {"anna@example.org"}, "field-2": {"Tickets"}, "field-5": {"yes"},
	}
	page := func(form url.Values, query string) FormView {
		t.Helper()
		r := httptest.NewRequest("GET", "https://demo.example/contact"+query, nil)
		if form != nil {
			r = r.WithContext(context.WithValue(r.Context(), postedKey{}, true))
			r.Form, r.PostForm = form, form
		}
		view := fx.service.FormPage(r, fx.sites["demo.example"], PageRequest{
			Path: "/contact", Link: "/contact", Action: "/contact", Lang: "en", Title: "Contact", Fields: fields,
		})
		fx.service.Wait()
		return view
	}
	entries := func() []FormEntry {
		t.Helper()
		found, err := fx.store.FormEntries(t.Context(), "demo", "/contact")
		if err != nil {
			t.Fatal(err)
		}
		return found
	}

	sent := fx.formPage(fields, fx.fill(fields, values))
	if !sent.Sent || !strings.HasPrefix(sent.Notice, "Almost done: we sent you an e-mail with a link.") {
		t.Fatalf("the form sent: %+v", sent)
	}
	mails := fx.outbox.Sent()
	if len(mails) != 1 || mails[0].To != "anna@example.org" || mails[0].Kind != mailFormConfirm ||
		mails[0].Subject != "Please confirm your entry: Contact" {
		t.Fatalf("the e-mails: %+v", mails)
	}
	found := confirmLink.FindStringSubmatch(mails[0].Text)
	if found == nil || strings.Contains(mails[0].Text, "Tickets") {
		t.Fatalf("the e-mail has no link, or what was sent:\n%s", mails[0].Text)
	}
	token, _ := url.QueryUnescape(found[1])
	if len(entries()) != 0 {
		t.Error("an entry counts before it is confirmed")
	}

	button := page(nil, "?confirm="+found[1])
	if !button.Confirm || button.Notice != "Please confirm your entry: it counts once you do." ||
		!strings.Contains(string(button.Button), `<button type="submit">Confirm my entry</button>`) ||
		!strings.Contains(string(button.Button), `name="confirm" value="`) || len(entries()) != 0 {
		t.Fatalf("the link opened: %+v", button)
	}
	confirmed := page(url.Values{"confirm": {token}}, "")
	if !confirmed.Sent || confirmed.Notice != "Thank you. Your entry has arrived." {
		t.Fatalf("the entry confirmed: %+v", confirmed)
	}
	kept := entries()
	if len(kept) != 1 || kept[0].Fields[1].Value != "anna@example.org" || kept[0].Email != "" ||
		!kept[0].Confirmed.Equal(fx.service.cfg.Now().UTC()) || !kept[0].Until.After(kept[0].Confirmed.Add(29*24*time.Hour)) {
		t.Fatalf("the entry kept: %+v", kept)
	}
	var to []string
	for _, msg := range fx.outbox.Sent()[1:] {
		to = append(to, msg.To+" "+msg.Kind)
	}
	slices.Sort(to)
	if !slices.Equal(to, []string{"anna@example.org form-copy", "board@demo.example form", "office@demo.example form"}) {
		t.Errorf("the e-mails once confirmed: %q", to)
	}
	for _, msg := range fx.outbox.Sent()[1:] { // the address is confirmed: the copy carries what was sent
		if msg.Kind == mailFormCopy && !strings.Contains(msg.Text, "Topic: Tickets") {
			t.Errorf("the copy to a confirmed address:\n%s", msg.Text)
		}
	}
	if again := page(url.Values{"confirm": {token}}, ""); !again.Sent || len(entries()) != 1 || len(fx.outbox.Sent()) != 4 {
		t.Errorf("confirmed twice: %+v", again)
	}

	values["field-1"] = []string{"ben@example.org"}
	fx.formPage(fields, fx.fill(fields, values))
	late := confirmLink.FindStringSubmatch(fx.outbox.Sent()[4].Text)
	fx.pass(25 * time.Hour)
	if view := page(nil, "?confirm="+late[1]); view.Confirm || view.Status != http.StatusGone ||
		!strings.HasPrefix(view.Error, "This link no longer holds") || len(view.Fields) != 6 {
		t.Errorf("a link whose day is over, opened: %+v", view)
	}
	lateToken, _ := url.QueryUnescape(late[1])
	if view := page(url.Values{"confirm": {lateToken}}, ""); view.Sent || view.Status != http.StatusGone {
		t.Errorf("a link whose day is over, confirmed: %+v", view)
	}
	if gone, err := fx.service.ExpireEntries(t.Context()); err != nil || gone != 1 {
		t.Errorf("the entry that waited: %d gone, %v", gone, err)
	}
	if view := page(nil, "?confirm=nonsense"); view.Status != http.StatusGone {
		t.Errorf("a link that is none: %+v", view)
	}

	inputs := fields["inputs"].([]any)
	inputs[1] = map[string]any{"type": "form-input", "label": "E-mail", "kind": "email"} // not required
	delete(values, "field-1")
	wrong := fx.formPage(fields, fx.fill(fields, values))
	if wrong.Sent || wrong.Fields[1].Problem != "Please fill in this field." {
		t.Errorf("a form without the address to confirm it: %+v", wrong)
	}
}

// A form at its limit takes no more, also from several servers at the same moment; an entry whose time is over frees
// its place.
func TestTheStoreKeepsTheLimitOfAForm(t *testing.T) {
	for name, store := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx, now := t.Context(), time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
			store.Now = func() time.Time { return now }
			add := func(at time.Time) error {
				entry := FormEntry{ID: newEntryID(at), At: at, Until: at.Add(24 * time.Hour), Page: "/seats"}
				return store.AddEntry(ctx, "demo", "Seats", entry, 3)
			}
			results := make(chan error, 8)
			var wg sync.WaitGroup
			for i := range 8 {
				wg.Go(func() { results <- add(now.Add(-time.Duration(i) * time.Hour)) })
			}
			wg.Wait()
			close(results)
			taken, full := 0, 0
			for err := range results {
				switch {
				case err == nil:
					taken++
				case errors.Is(err, ErrFull):
					full++
				default:
					t.Errorf("adding: %v", err)
				}
			}
			if count, err := store.EntryCount(ctx, "demo", "/seats"); taken != 3 || full != 5 || count != 3 || err != nil {
				t.Fatalf("taken %d, refused %d, counted %d (%v)", taken, full, count, err)
			}
			if count, err := store.EntryCount(ctx, "demo", "/other"); count != 0 || err != nil {
				t.Errorf("a page without entries: %d, %v", count, err)
			}

			entries, _ := store.FormEntries(ctx, "demo", "/seats")
			now = entries[len(entries)-1].Until // the time of the oldest is over
			if err := add(now); err != nil {
				t.Errorf("the place of an entry whose time is over: %v", err)
			}
			if err := add(now.Add(time.Second)); !errors.Is(err, ErrFull) {
				t.Errorf("a fourth entry: %v", err)
			}
		})
	}
}

// An entry that waits for its address lies apart from the entries until it is taken as one, and goes at its time.
func TestTheStoreKeepsTheEntriesThatWaitApart(t *testing.T) {
	for name, store := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx, now := t.Context(), time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
			store.Now = func() time.Time { return now }
			waiting := FormEntry{
				ID: newEntryID(now), At: now, Until: now.Add(pendingTTL), Page: "/course", Email: "ada@example.org",
				Fields: []FormValue{{Label: "Name", Value: "Ada"}},
			}
			other := waiting
			other.ID = newEntryID(now.Add(time.Second))
			for _, entry := range []FormEntry{waiting, other} {
				if err := store.AddPending(ctx, "demo", entry); err != nil {
					t.Fatal(err)
				}
			}
			if forms, _ := store.Forms(ctx, "demo"); len(forms) != 0 {
				t.Errorf("a form with entries that wait only is listed: %+v", forms)
			}
			found, err := store.Pending(ctx, "demo", "/course", waiting.ID)
			if err != nil || found.Email != "ada@example.org" || found.Fields[0].Value != "Ada" {
				t.Fatalf("the entry that waits: %+v, %v", found, err)
			}
			if _, err := store.Pending(ctx, "demo", "/course", "../x"); !errors.Is(err, ErrNotFound) {
				t.Errorf("a strange id: %v", err)
			}
			found.Email, found.Confirmed, found.Until = "", now, now.Add(30*24*time.Hour)
			if err := store.AddEntry(ctx, "demo", "Course", found, 0); err != nil {
				t.Fatal(err)
			}
			if err := store.AddEntry(ctx, "demo", "Course", found, 0); !errors.Is(err, ErrExists) {
				t.Errorf("the entry taken twice: %v", err)
			}
			if err := store.DeletePending(ctx, "demo", "/course", waiting.ID); err != nil {
				t.Fatal(err)
			}
			if there, err := store.HasEntry(ctx, "demo", "/course", waiting.ID); !there || err != nil {
				t.Errorf("the entry taken: %v, %v", there, err)
			}
			if _, err := store.Pending(ctx, "demo", "/course", waiting.ID); !errors.Is(err, ErrNotFound) {
				t.Errorf("the entry taken still waits: %v", err)
			}
			now = now.Add(pendingTTL)
			if _, err := store.Pending(ctx, "demo", "/course", other.ID); !errors.Is(err, ErrNotFound) {
				t.Errorf("an entry whose time is over: %v", err)
			}
			if gone, err := store.Expire(ctx); gone != 0 || err != nil {
				t.Errorf("expired: %d, %v", gone, err)
			}
			if entries, _ := store.FormEntries(ctx, "demo", "/course"); len(entries) != 1 {
				t.Errorf("the entries: %+v", entries)
			}
		})
	}
}

// The entries for the plugins wait in the store until the editorial server takes them, the oldest first, a day at most.
func TestTheStoreKeepsTheEntriesForThePlugins(t *testing.T) {
	for name, store := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx, now := t.Context(), time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
			store.Now = func() time.Time { return now }
			add := func(at time.Time, value string) FormEvent {
				t.Helper()
				event := FormEvent{Title: "Contact", Added: at, Entry: FormEntry{
					ID: newEntryID(at), At: at, Page: "/contact", Fields: []FormValue{{Label: "Name", Value: value}},
				}}
				if err := store.AddFormEvent(ctx, "demo", event); err != nil {
					t.Fatal(err)
				}
				return event
			}
			old := add(now.Add(-25*time.Hour), "Old")
			first := add(now.Add(-time.Hour), "Ada")
			add(now, "Ben")
			if err := store.AddFormEvent(ctx, "demo", FormEvent{Entry: FormEntry{ID: "../x"}}); err == nil {
				t.Error("an entry with a strange ID was kept")
			}
			events, err := store.FormEvents(ctx, "demo")
			if err != nil || len(events) != 2 || events[0].Entry.ID != first.Entry.ID ||
				events[1].Entry.Fields[0].Value != "Ben" {
				t.Fatalf("the entries for the plugins: %+v, %v", events, err)
			}
			if err := store.DeleteFormEvent(ctx, "demo", first.Entry.ID); err != nil {
				t.Fatal(err)
			}
			if err := store.DeleteFormEvent(ctx, "demo", old.Entry.ID); err != nil { // gone at its time
				t.Errorf("one that is not there: %v", err)
			}
			if events, _ := store.FormEvents(ctx, "demo"); len(events) != 1 {
				t.Errorf("once one was taken: %+v", events)
			}
			now = now.Add(formEventTTL)
			if gone, err := store.Expire(ctx); gone != 1 || err != nil {
				t.Errorf("expired: %d, %v", gone, err)
			}
			if events, _ := store.FormEvents(ctx, "blog"); len(events) != 0 {
				t.Errorf("another site: %+v", events)
			}
		})
	}
}

// The entries lie in a directory as in a bucket of S3: each form page with its title and entries, the newest first,
// each until its time.
func TestTheEntriesOfTheFormsAreKeptInTheStore(t *testing.T) {
	for name, store := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx, now := t.Context(), time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
			store.Now = func() time.Time { return now }
			add := func(page string, at time.Time, days int, value string) FormEntry {
				t.Helper()
				entry := FormEntry{
					ID: newEntryID(at), At: at, Until: at.Add(time.Duration(days) * 24 * time.Hour), Page: page,
					Fields: []FormValue{{Label: "Name", Value: value}},
				}
				if err := store.AddEntry(ctx, "demo", "Contact "+page, entry, 0); err != nil {
					t.Fatal(err)
				}
				return entry
			}
			first := add("/contact", now.Add(-2*time.Hour), 1, "Anna")
			add("/contact", now.Add(-time.Hour), 1, "Ben")
			add("/en/join", now, 3, "Cleo")
			if err := store.AddEntry(ctx, "demo", "x", FormEntry{ID: "../x", Page: "/contact"}, 0); err == nil {
				t.Error("an entry with a strange ID was kept")
			}
			forms, err := store.Forms(ctx, "demo")
			if err != nil || len(forms) != 2 || forms[0].Page != "/contact" || forms[0].Title != "Contact /contact" ||
				forms[0].Entries != 2 || !forms[0].Last.Equal(now.Add(-time.Hour)) || forms[1].Entries != 1 {
				t.Fatalf("the forms: %+v, %v", forms, err)
			}
			entries, err := store.FormEntries(ctx, "demo", "/contact")
			if err != nil || len(entries) != 2 || entries[0].Fields[0].Value != "Ben" || entries[1].ID != first.ID {
				t.Fatalf("the entries: %+v, %v", entries, err)
			}
			if forms, _ := store.Forms(ctx, "blog"); len(forms) != 0 {
				t.Errorf("another site has the forms: %+v", forms)
			}

			now = now.Add(22*time.Hour + 30*time.Minute)
			if gone, err := store.Expire(ctx); err != nil || gone != 1 {
				t.Errorf("expired: %d, %v", gone, err)
			}
			if deleted, err := store.DeleteEntry(ctx, "demo", "/contact", first.ID); err != nil || deleted {
				t.Errorf("an entry gone at its time was deleted: %v, %v", deleted, err)
			}
			if err := store.DeleteEntries(ctx, "demo", "/en/join"); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Hour)
			if forms, err := store.Forms(ctx, "demo"); err != nil || len(forms) != 0 {
				t.Errorf("the forms at last: %+v, %v", forms, err)
			}
		})
	}
}

// sendFiles sends the form of the page /contact of demo with files (by field: a name and a content each) as the
// browser does, through formRequest; uploads: the page takes files (see Offer.Uploads). The status is that of the
// view, or of the answer of formRequest where it shows none.
func (fx *fixture) sendFiles(fields map[string]any, form url.Values, files map[string][][2]string,
	uploads bool) (FormView, int) {
	fx.t.Helper()
	var body bytes.Buffer
	parts := multipart.NewWriter(&body)
	for name, values := range form {
		for _, value := range values {
			_ = parts.WriteField(name, value)
		}
	}
	for name, list := range files {
		for _, file := range list {
			part, _ := parts.CreateFormFile(name, file[0])
			_, _ = part.Write([]byte(file[1]))
		}
	}
	_ = parts.Close()
	r := httptest.NewRequest("POST", "https://demo.example/contact", &body)
	r.Header.Set("Content-Type", parts.FormDataContentType())
	r.Header.Set("Origin", "https://demo.example")
	var view FormView
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		view = fx.service.FormPage(r, fx.sites["demo.example"], PageRequest{
			Path: "/contact", Link: "/contact", Action: "/contact", Lang: "en", Title: "Contact", Fields: fields,
		})
	})
	answer := httptest.NewRecorder()
	fx.service.formRequest(answer, r, next, uploads)
	fx.service.Wait()
	if view.Status != 0 {
		return view, view.Status
	}
	return view, answer.Code
}

// applicationForm is the fields of a form page with fields for files: a CV, one PDF or other document of 1.5 MB at
// most, required, and photos, up to five images.
func applicationForm() map[string]any {
	return map[string]any{
		"inputs": []any{
			map[string]any{"type": "form-input", "label": "Name", "required": true},
			map[string]any{"type": "form-input", "label": "E-mail", "kind": "email"},
			map[string]any{"type": "form-file", "label": "CV", "accept": "documents", "max_size": 1.5, "required": true},
			map[string]any{"type": "form-file", "label": "Photos", "accept": "images", "multiple": true},
		},
		"to": "office@demo.example", "copy": true,
	}
}

// A form takes the files of its fields for files, of the kinds and sizes they name, with what their content is, and
// keeps them with the entry: they go with the e-mail to the addresses of the page (not with the copy to the sender),
// the editorial UI reads them, and they go with the entry. A file of another kind, too large, or one too many is
// refused at its field; a form wrong elsewhere asks for the files again and keeps none.
func TestAFormTakesFilesWithItsEntry(t *testing.T) {
	fx := newFixture(t)
	fx.withEntries()
	fields := applicationForm()
	if shown := fx.formPage(fields, nil); !strings.Contains(string(shown.Open), `enctype="multipart/form-data"`) {
		t.Fatalf("the form does not send files:\n%s", shown.Open)
	}
	if shown := fx.formPage(contactForm(), nil); strings.Contains(string(shown.Open), "multipart") {
		t.Errorf("a form without files sends them:\n%s", shown.Open)
	}
	pdf, png, jpg := "%PDF-1.7 my CV", "\x89PNG\r\n\x1a\nimage", "\xff\xd8\xff\xe0photo"
	again := "Please choose the file again: files are kept only once the whole form is right."
	problems := func(view FormView) []string {
		return []string{view.Fields[0].Problem, view.Fields[2].Problem, view.Fields[3].Problem}
	}
	cases := []struct {
		name  string
		files map[string][][2]string
		want  []string
	}{
		{"no CV", map[string][][2]string{"field-3": {{"a.png", png}}}, []string{"", "Please choose a file.", again}},
		{"a program for a CV", map[string][][2]string{"field-2": {{"cv.pdf", "MZ\x90\x00program"}}},
			[]string{"", "A file is not of a kind this field takes.", ""}},
		{"an image for a CV", map[string][][2]string{"field-2": {{"cv.png", png}}},
			[]string{"", "A file is not of a kind this field takes.", ""}},
		{"too large", map[string][][2]string{"field-2": {{"cv.pdf", pdf + strings.Repeat("x", 3<<19)}}},
			[]string{"", "A file is larger than 1.5 MB.", ""}},
		{"too many", map[string][][2]string{
			"field-2": {{"cv.pdf", pdf}},
			"field-3": {{"1.png", png}, {"2.png", png}, {"3.png", png}, {"4.png", png}, {"5.png", png}, {"6.png", png}},
		}, []string{"", again, "Please choose at most 5 files."}},
	}
	for _, test := range cases {
		view, _ := fx.sendFiles(fields, fx.fill(fields, map[string][]string{"field-0": {"Ada"}}), test.files, true)
		if view.Sent || !slices.Equal(problems(view), test.want) {
			t.Errorf("%s: %q, want %q (%+v)", test.name, problems(view), test.want, view)
		}
	}
	elsewhere, _ := fx.sendFiles(fields, fx.fill(fields, map[string][]string{"field-0": {" "}}), map[string][][2]string{
		"field-2": {{"cv.pdf", pdf}}, "field-3": {{"a.png", png}},
	}, true)
	if want := []string{"Please fill in this field.", again, again}; !slices.Equal(problems(elsewhere), want) {
		t.Errorf("a form wrong elsewhere: %q, want %q", problems(elsewhere), want)
	}
	if entries, _ := fx.store.FormEntries(t.Context(), "demo", "/contact"); len(entries) != 0 {
		t.Fatalf("a form with mistakes was kept: %+v", entries)
	}
	if forms, _ := fx.store.bucket.List(t.Context(), "sites/demo/forms"); len(forms) != 0 {
		t.Errorf("files of a form with mistakes were kept: %+v", forms)
	}

	sent, code := fx.sendFiles(fields, fx.fill(fields, map[string][]string{
		"field-0": {"Ada"}, "field-1": {"ada@example.org"},
	}), map[string][][2]string{
		"field-2": {{`C:\Users\ada\Documents\..\Lebenslauf Müller.pdf`, pdf}},
		"field-3": {{"a.png", png}, {"b.JPG", jpg}},
	}, true)
	if !sent.Sent || code != http.StatusOK {
		t.Fatalf("the form with files was not taken (%d): %+v", code, sent)
	}
	entries, err := fx.store.FormEntries(t.Context(), "demo", "/contact")
	if err != nil || len(entries) != 1 {
		t.Fatalf("the entries: %+v, %v", entries, err)
	}
	entry := entries[0]
	cv, photos := entry.Fields[2], entry.Fields[3]
	if cv.Value != "Lebenslauf Müller.pdf" || !slices.Equal(cv.Files, []EntryFile{
		{N: 0, Name: "Lebenslauf Müller.pdf", Type: "application/pdf", Size: int64(len(pdf))},
	}) {
		t.Errorf("the CV: %+v", cv)
	}
	if photos.Value != "a.png, b.JPG" || len(photos.Files) != 2 || photos.Files[1].N != 2 ||
		photos.Files[1].Type != "image/jpeg" {
		t.Errorf("the photos: %+v", photos)
	}
	file, data, err := fx.service.FormFile(t.Context(), fx.sites["demo.example"], "/contact", entry.ID, 2)
	if err != nil || string(data) != jpg || file.Name != "b.JPG" {
		t.Errorf("the editorial UI reads the photo: %+v %q %v", file, data, err)
	}
	if _, _, err := fx.service.FormFile(t.Context(), fx.sites["demo.example"], "/contact", entry.ID, 3); !errors.Is(err,
		ErrNotFound) {
		t.Errorf("a file the entry does not have: %v", err)
	}
	for _, msg := range fx.outbox.Sent() {
		var names []string
		for _, attached := range msg.Files {
			names = append(names, attached.Name+"="+string(attached.Data))
		}
		switch msg.To {
		case "office@demo.example":
			if want := []string{"Lebenslauf Müller.pdf=" + pdf, "a.png=" + png, "b.JPG=" + jpg}; !slices.Equal(names,
				want) {
				t.Errorf("the files of the e-mail: %q", names)
			}
			if !strings.Contains(msg.Text, "CV: Lebenslauf Müller.pdf") {
				t.Errorf("the e-mail does not name the files:\n%s", msg.Text)
			}
		case "ada@example.org": // an address nobody confirmed: neither the files nor their names
			if len(msg.Files) != 0 || strings.Contains(msg.Text, "a.png") {
				t.Errorf("the copy: %q\n%s", names, msg.Text)
			}
		}
	}
	if len(fx.outbox.Sent()) != 2 {
		t.Errorf("the e-mails: %d", len(fx.outbox.Sent()))
	}

	if err := fx.service.DeleteFormEntries(t.Context(), "editor", fx.sites["demo.example"], "/contact",
		entry.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.store.File(t.Context(), "demo", "/contact", entry.ID, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("the files of a deleted entry stay: %v", err)
	}
}

// A page that takes no files does not read them, and the files of a form may not be larger together than the server
// reads: the form shows again with why. Files too large together for an e-mail stay in the editorial UI, and the
// e-mail says so.
func TestTheFilesOfAFormHaveTheirLimits(t *testing.T) {
	fx := newFixture(t)
	fx.withEntries()
	fields := applicationForm()
	fields["inputs"].([]any)[2].(map[string]any)["max_size"] = 10
	pdf := "%PDF-1.7 " + strings.Repeat("x", 6<<20)
	form := func() url.Values { return fx.fill(fields, map[string][]string{"field-0": {"Ada"}}) }

	view, code := fx.sendFiles(fields, form(), map[string][][2]string{"field-2": {{"cv.pdf", "%PDF-1.7"}}}, false)
	if view.Sent || code != http.StatusOK {
		t.Errorf("a page that takes no files took them (%d): %+v", code, view)
	}
	view, code = fx.sendFiles(fields, form(), map[string][][2]string{
		"field-2": {{"cv.pdf", pdf}}, "field-3": {{"a.png", "\x89PNG\r\n\x1a\n" + strings.Repeat("x", maxUploadBody)}},
	}, true)
	if view.Sent || code != http.StatusRequestEntityTooLarge || !strings.Contains(view.Error, "at most 25 MB") {
		t.Errorf("files too large together (%d): %+v", code, view)
	}

	view, _ = fx.sendFiles(fields, form(), map[string][][2]string{
		"field-2": {{"cv.pdf", pdf}}, "field-3": {{"a.png", "\x89PNG\r\n\x1a\n" + strings.Repeat("x", 4<<20)}},
	}, true)
	if !view.Sent {
		t.Fatalf("the form was not taken: %+v", view)
	}
	sent := fx.outbox.Sent()
	if len(sent) != 1 || len(sent[0].Files) != 0 || !strings.Contains(sent[0].Text, "under Visitors → Forms") {
		t.Errorf("the e-mail with files too large for it: %+v", sent)
	}
	entries, _ := fx.store.FormEntries(t.Context(), "demo", "/contact")
	if len(entries) != 1 {
		t.Fatalf("the entries: %+v", entries)
	}
	if data, err := fx.store.File(t.Context(), "demo", "/contact", entries[0].ID, 1); err != nil || len(data) != 4<<20+8 {
		t.Errorf("the photo is kept: %d bytes, %v", len(data), err)
	}
}

// The files of an entry that waits for its address wait with it: once confirmed, they go with its e-mail, read from the
// store.
func TestTheFilesOfAnEntryWaitForItsAddress(t *testing.T) {
	fx := newFixture(t)
	fx.withEntries()
	fields := applicationForm()
	fields["confirm"] = true
	sent, _ := fx.sendFiles(fields, fx.fill(fields, map[string][]string{
		"field-0": {"Ada"}, "field-1": {"ada@example.org"},
	}), map[string][][2]string{"field-2": {{"cv.pdf", "%PDF-1.7 Ada"}}}, true)
	if !sent.Sent || len(fx.outbox.Sent()) != 1 {
		t.Fatalf("the form sent: %+v", sent)
	}
	found := confirmLink.FindStringSubmatch(fx.outbox.Sent()[0].Text)
	if found == nil {
		t.Fatalf("no link:\n%s", fx.outbox.Sent()[0].Text)
	}
	token, _ := url.QueryUnescape(found[1])
	r := httptest.NewRequest("GET", "https://demo.example/contact", nil)
	r = r.WithContext(context.WithValue(r.Context(), postedKey{}, true))
	r.Form, r.PostForm = url.Values{"confirm": {token}}, url.Values{"confirm": {token}}
	confirmed := fx.service.FormPage(r, fx.sites["demo.example"], PageRequest{
		Path: "/contact", Link: "/contact", Action: "/contact", Lang: "en", Title: "Contact", Fields: fields,
	})
	fx.service.Wait()
	if !confirmed.Sent {
		t.Fatalf("the entry confirmed: %+v", confirmed)
	}
	var files []string
	for _, msg := range fx.outbox.Sent() {
		if msg.Kind == mailForm {
			for _, file := range msg.Files {
				files = append(files, file.Name+"="+string(file.Data))
			}
		}
	}
	if !slices.Equal(files, []string{"cv.pdf=%PDF-1.7 Ada"}) {
		t.Errorf("the files of the e-mail once confirmed: %q", files)
	}
}

// The files of an entry go with it at its time, those of an entry that waited for its address only where it was not
// confirmed, and files whose entry was never kept a day later.
func TestTheStoreKeepsTheFilesOfAnEntry(t *testing.T) {
	for name, store := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx, now := t.Context(), time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
			store.Now = func() time.Time { return now }
			entry := func(at time.Time, until time.Duration) FormEntry {
				return FormEntry{
					ID: newEntryID(at), At: at, Until: at.Add(until), Page: "/apply",
					Fields: []FormValue{{Label: "CV", Value: "cv.pdf", Files: []EntryFile{{Name: "cv.pdf", Size: 3}}}},
				}
			}
			kept, confirmed, waiting, stray := entry(now, time.Hour), entry(now.Add(time.Second), pendingTTL),
				entry(now.Add(2*time.Second), pendingTTL), entry(now.Add(3*time.Second), time.Hour)
			for _, each := range []FormEntry{kept, confirmed, waiting, stray} {
				if err := store.PutFile(ctx, "demo", "/apply", each.ID, 0, []byte("PDF")); err != nil {
					t.Fatal(err)
				}
			}
			if err := store.PutFile(ctx, "demo", "/apply", "../x", 0, nil); err == nil {
				t.Error("a file of a strange entry was kept")
			}
			if err := store.AddEntry(ctx, "demo", "Apply", kept, 0); err != nil {
				t.Fatal(err)
			}
			for _, each := range []FormEntry{confirmed, waiting} {
				if err := store.AddPending(ctx, "demo", each); err != nil {
					t.Fatal(err)
				}
			}
			done := confirmed
			done.Until = now.Add(30 * 24 * time.Hour)
			if err := store.AddEntry(ctx, "demo", "Apply", done, 0); err != nil { // confirmed, still in pending/
				t.Fatal(err)
			}
			if data, err := store.File(ctx, "demo", "/apply", kept.ID, 0); err != nil || string(data) != "PDF" {
				t.Fatalf("the file: %q, %v", data, err)
			}
			now = now.Add(pendingTTL + 2*time.Hour)
			if _, err := store.Expire(ctx); err != nil {
				t.Fatal(err)
			}
			for _, test := range []struct {
				entry FormEntry
				there bool
			}{{kept, false}, {confirmed, true}, {waiting, false}, {stray, false}} {
				_, err := store.File(ctx, "demo", "/apply", test.entry.ID, 0)
				if there := err == nil; there != test.there || err != nil && !errors.Is(err, ErrNotFound) {
					t.Errorf("the file of %s is there: %v, want %v (%v)", test.entry.ID, there, test.there, err)
				}
			}
		})
	}
}

// A visitor signed in with an account gets the copy with what they entered at the address of the account, which the
// account confirmed; at another address they give, the copy says only that the entry arrived.
func TestTheCopyOfAFormCarriesTheEntryToTheAddressOfTheAccount(t *testing.T) {
	fx := newFixture(t)
	fx.withEntries()
	session := fx.signedIn("anna@example.org", "Anna Berg")
	fields := contactForm()
	copyTo := func(email string) string {
		t.Helper()
		form := fx.fill(fields, map[string][]string{
			"field-0": {"Anna Berg"}, "field-1": {email}, "field-2": {"Tickets"}, "field-4": {"Two, please."},
			"field-5": {"yes"},
		})
		r := httptest.NewRequest("POST", "https://demo.example/contact", nil)
		r.AddCookie(session)
		r = r.WithContext(context.WithValue(r.Context(), postedKey{}, true))
		r.Form, r.PostForm = form, form
		before := len(fx.outbox.Sent())
		if view := fx.service.FormPage(r, fx.sites["demo.example"], PageRequest{
			Path: "/contact", Link: "/contact", Action: "/contact", Lang: "en", Title: "Contact", Fields: fields,
		}); !view.Sent {
			t.Fatalf("not sent: %+v", view)
		}
		fx.service.Wait()
		for _, msg := range fx.outbox.Sent()[before:] {
			if msg.Kind == mailFormCopy && msg.To == email {
				return msg.Text
			}
		}
		t.Fatalf("no copy to %s", email)
		return ""
	}
	if text := copyTo("anna@example.org"); !strings.Contains(text, "Message: Two, please.") {
		t.Errorf("the copy to the address of the account:\n%s", text)
	}
	if text := copyTo("someone@example.org"); strings.Contains(text, "Two, please.") ||
		!strings.Contains(text, "it has arrived") {
		t.Errorf("the copy to another address:\n%s", text)
	}
}
