package visitor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/mailhtml"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
)

// Form pages (the page type "form", see "Forms" in docs/SITES.md): a form visitors fill in and send, such as a contact
// form. Its fields are the content elements of its area "inputs" (form-input, form-choice, form-consent, form-step),
// which the theme renders (see render.Env.Form); the form posts to the page itself (see Pages), and FormPage says what
// the page shows to a request: the state of each field, what is wrong with what was sent, or that it was taken.
// Another page may show the form in an element (see render.Env.FormOf): it posts to that page, which takes it in the
// same way, with the settings of the form page. A form that was taken is kept as an entry (see Entries) for the days
// the page says, goes by e-mail to the addresses it names, and a copy to whoever sent it where the page asks for one.
// A page may take no more than so many entries (its field limit), and may ask the address of an entry to confirm it
// first (its field confirm): the entry then waits a day for the link of an e-mail to the address, which leads to the
// page, where a button confirms it (so that a program that opens every link of an e-mail confirms nothing); only then
// is it an entry. A field for files (form-file) takes the files of the kinds it names, up to its size (see
// schema.FormFileOf): they are kept with the entry, go with the e-mail to the addresses of the page where they are not
// too large together, and the editorial UI downloads them. The protection against programs and the limits are those
// of the forms to register and to subscribe.

// TypeForm is the type of a form page.
const TypeForm = "form"

// The longest values of a field of a form, in letters: a line, and several lines.
const (
	maxFormLine  = 500
	maxFormLines = 5000
	// maxFormBody is the most a form may send, in bytes; maxUploadBody the most a form with a field for files may send
	// (see Offer.Uploads), which the server reads into memory; maxMailFiles the most the files of an entry may have
	// together to go with its e-mail.
	maxFormBody   = 64 << 10
	maxUploadMB   = 25
	maxUploadBody = maxUploadMB<<20 + maxFormBody
	maxMailFiles  = 10 << 20
	// defaultKeep is how long an entry is kept where the page does not say (its field keep), in days.
	defaultKeep = 90
	// pendingTTL is how long an entry waits for its address to confirm it, and the link that does holds.
	pendingTTL         = 24 * time.Hour
	purposeFormConfirm = "visitor-form-confirm:"
)

// pendingClaims are what the link to confirm an entry holds: the form page and the entry.
type pendingClaims struct {
	Page string `json:"p"`
	ID   string `json:"i"`
}

// FormView is what a form page shows to a request (see FormPage; render.FormView is the same for the templates).
type FormView struct {
	Sent bool // the form was taken: Notice says so
	Full bool // the form takes no more entries (its limit): Notice says so, in place of the form
	// Confirm: a link to confirm an entry was opened; Notice asks to, and Button is the form with the button that does.
	Confirm       bool
	Button        template.HTML
	Notice, Error string // what became of the form; what kept it from being taken
	// Open and Close go around the fields: the form with its stamp and its hidden fields; its button and script.
	Open, Close template.HTML
	Fields      []FieldState // by the position of their elements in the area
	Status      int
}

// FieldState is the state of a field of a form for a request.
type FieldState struct {
	ID, Name string
	Values   []string // what was sent in it
	Problem  string   // what is wrong with that
}

// formField is a field of a form page: an element of its area "inputs".
type formField struct {
	kind     string // text, email, tel, number, date, textarea; choice; consent; file; "": an element that is no field
	label    string
	required bool
	options  []string        // a choice
	multiple bool            // a choice of several
	file     schema.FormFile // what a field for files takes
}

// formFields are the fields of a form page, by the position of their elements in its area "inputs".
func formFields(inputs any) []formField {
	items, _ := inputs.([]any)
	fields := make([]formField, 0, len(items))
	for _, item := range items {
		element, _ := item.(map[string]any)
		text := func(name string) string {
			value, _ := element[name].(string)
			return strings.TrimSpace(value)
		}
		field := formField{label: text("label"), required: element["required"] == true}
		switch element["type"] {
		case "form-input":
			field.kind = text("kind")
			if !slices.Contains([]string{"email", "tel", "number", "date", "textarea"}, field.kind) {
				field.kind = "text"
			}
		case "form-choice":
			field.kind, field.options = "choice", schema.Lines(element["options"])
			field.multiple = element["multiple"] == true
		case "form-consent":
			field.kind, field.label, field.required = "consent", text("text"), true
		case "form-file":
			field.kind, field.file = "file", schema.FormFileOf(element)
		}
		fields = append(fields, field)
	}
	return fields
}

// formLayout is a hash of the fields of a form and their conditions: a form sent to a page whose fields changed since
// it was shown is shown again, since its values might belong to other fields now.
func formLayout(fields []formField, conditions []schema.FormCondition) string {
	var all strings.Builder
	for i, field := range fields {
		fmt.Fprintf(&all, "%s\x00%s\x00%s\x00%t", field.kind, field.label, strings.Join(field.options, "\x00"),
			field.multiple)
		if i < len(conditions) && conditions[i].Field >= 0 {
			fmt.Fprintf(&all, "\x00%d\x00%s\x00%s", conditions[i].Field, conditions[i].Is,
				strings.Join(conditions[i].Values, "\x00"))
		}
		all.WriteString("\n")
	}
	return hashOf(all.String(), 12)
}

// FormPage is what a form page shows to a request (see the top of the file): its fields, empty or with what was sent
// and what is wrong with it; or, once a form sent to it was taken, that it was.
func (s *Service) FormPage(r *http.Request, st *site.Site, page PageRequest) FormView {
	form := &formPage{
		s: s, r: r, st: st, page: page, lang: s.language(page.Lang), fields: formFields(page.Fields["inputs"]),
		conditions: schema.FormConditions(page.Fields["inputs"]),
	}
	form.places = form.left()
	posted, _ := r.Context().Value(postedKey{}).(bool)
	// a link to confirm an entry leads to the form page itself, whose form has the ids "form", not to a page that
	// shows its form in an element (see confirmMail)
	if token := r.FormValue(fieldConfirm); token != "" && form.ids() == "form" {
		switch {
		case posted:
			return form.confirm(token)
		case form.places == 0:
			return form.full(http.StatusOK)
		}
		return form.button(token)
	}
	// a page may show several forms (see PageRequest.IDs): it takes the one that was sent, and shows the others afresh
	switch sent := form.sentHere(); {
	case form.places == 0 && sent:
		countForm(r.Context(), st.Name, formForm, formFull)
		return form.full(http.StatusConflict)
	case form.places == 0:
		return form.full(http.StatusOK)
	case r.Context().Value(tooLargeKey{}) != nil: // the files were too large together to be read (see formRequest)
		countForm(r.Context(), st.Name, formForm, formInvalid)
		message := s.text(form.lang, "form.files.large", "size", strconv.Itoa(maxUploadMB))
		return form.show(nil, message, http.StatusRequestEntityTooLarge)
	case sent:
		return form.take()
	}
	return form.show(nil, "", http.StatusOK)
}

type formPage struct {
	s      *Service
	r      *http.Request
	st     *site.Site
	page   PageRequest
	lang   string
	fields []formField
	// conditions say when each field shows (see schema.FormConditions); shown, once the form sent was read (values),
	// which fields showed with what was chosen.
	conditions []schema.FormCondition
	shown      []bool
	places     int      // how many entries the form still takes, -1 for any number (see left)
	uploads    []upload // the files sent, once the form sent was read (values), by their number in the entry
}

// upload is a file sent with a form, to be kept with its entry: its field, by its position, and its content.
type upload struct {
	EntryFile
	field int
	data  []byte
}

func (p *formPage) field(name string) string {
	value, _ := p.page.Fields[name].(string)
	return strings.TrimSpace(value)
}

func fieldName(index int) string { return "field-" + strconv.Itoa(index) }

// ids is how the ids of the fields of the form begin (see PageRequest.IDs).
func (p *formPage) ids() string {
	if p.page.IDs == "" {
		return "form"
	}
	return p.page.IDs
}

// sentHere says whether the form of the request is this one, and not another form of the page (see FormPage).
func (p *formPage) sentHere() bool {
	return p.r.Context().Value(postedKey{}) != nil && p.r.PostFormValue("form-id") == p.ids()
}

// show is the form with a new stamp, with the values sent (nil: none, a signed-in visitor's address in the first field
// for one) and what is wrong with them, and what kept it from being taken (error).
func (p *formPage) show(problems map[int]string, failure string, status int) FormView {
	view := FormView{Error: failure, Status: status, Fields: make([]FieldState, len(p.fields))}
	signedIn, sent := "", p.sentHere()
	if !sent {
		if account := p.s.signedIn(p.r, p.st); account != nil {
			signedIn = account.Email
		}
	}
	for i, field := range p.fields {
		state := FieldState{ID: p.ids() + "-field-" + strconv.Itoa(i), Name: fieldName(i), Problem: problems[i]}
		if sent {
			state.Values = p.r.PostForm[state.Name]
		} else if field.kind == "email" && signedIn != "" {
			state.Values, signedIn = []string{signedIn}, ""
		}
		view.Fields[i] = state
	}
	texts := p.s.visitorTexts(p.lang)
	submit := p.field("submit")
	if submit == "" {
		submit = p.s.text(p.lang, "form.submit")
	}
	left := ""
	if on, _ := p.page.Fields["show_left"].(bool); on && p.places > 0 {
		left = p.s.text(p.lang, "form.left", "count", strconv.Itoa(p.places))
	}
	data := map[string]any{
		"Action": p.page.Action, "Stamp": p.s.formStamp(p.st), "Bits": powBits, "IDs": p.ids(), "Left": left,
		"Layout": formLayout(p.fields, p.conditions), "Submit": submit, "T": texts,
		"Files":      slices.ContainsFunc(p.fields, func(field formField) bool { return field.kind == "file" }),
		"Script":     template.JS(subscribeScript),  //nolint:gosec // our own script
		"Conditions": template.JS(conditionsScript), //nolint:gosec // our own script
	}
	var open, closing bytes.Buffer
	if err := formTemplate.ExecuteTemplate(&open, "open", data); err != nil {
		p.s.cfg.Log.ErrorContext(p.r.Context(), "a form could not be rendered", "err", err)
	}
	if err := formTemplate.ExecuteTemplate(&closing, "close", data); err != nil {
		p.s.cfg.Log.ErrorContext(p.r.Context(), "a form could not be rendered", "err", err)
	}
	view.Open, view.Close = template.HTML(open.String()), template.HTML(closing.String()) //nolint:gosec // escaped
	return view
}

var formTemplate = template.Must(template.ParseFS(web, "web/form.html"))

// take takes a form sent to the page: it checks what was sent, that a person sent it and the limits, keeps it as an
// entry and sends the e-mails after the answer.
func (p *formPage) take() FormView {
	ctx := p.r.Context()
	if p.s.cfg.Entries == nil {
		return p.show(nil, p.s.text(p.lang, "failed"), http.StatusServiceUnavailable)
	}
	if p.r.PostFormValue("layout") != formLayout(p.fields, p.conditions) {
		return p.show(nil, p.s.text(p.lang, "form.changed"), http.StatusConflict)
	}
	values, problems := p.values()
	if field := p.firstEmail(); p.confirming() && len(problems) == 0 && field >= 0 && p.sender(values) == "" {
		problems = map[int]string{field: p.s.text(p.lang, "form.required")} // where the link to confirm it goes
	}
	if len(problems) > 0 {
		countForm(ctx, p.st.Name, formForm, formInvalid)
		for _, file := range p.uploads { // not kept: the visitor chooses them again
			if _, wrong := problems[file.field]; !wrong {
				problems[file.field] = p.s.text(p.lang, "form.file.again")
			}
		}
		return p.show(problems, p.s.text(p.lang, "form.problems"), http.StatusUnprocessableEntity)
	}
	ip := auth.ClientIP(p.r, p.s.cfg.TrustForwarded)
	if wait, ok := p.s.throttle.Check(ctx, "form|"+p.st.Name, ip); !ok {
		countForm(ctx, p.st.Name, formForm, formThrottled)
		_, message := p.s.problem(p.lang, &auth.ThrottledError{RetryAfter: wait}, "failed")
		return p.show(nil, message, http.StatusTooManyRequests)
	}
	err := p.s.human(p.r, p.st)
	if err != nil {
		countTurnedAway(ctx, p.st.Name, formForm, err)
	}
	switch {
	case errors.Is(err, errForm):
		return p.show(nil, p.s.text(p.lang, "register.expired"), http.StatusUnprocessableEntity)
	case errors.Is(err, errScript):
		return p.show(nil, p.s.text(p.lang, "register.script"), http.StatusUnprocessableEntity)
	case errors.Is(err, errBot): // answered as if it had been taken
		p.s.throttle.Fail(ctx, "form|"+p.st.Name, ip)
		p.s.cfg.Log.WarnContext(ctx, "a form looks automated", "site", p.st.Name)
		return p.sent()
	}
	p.s.throttle.Fail(ctx, "form|"+p.st.Name, ip) // every form taken counts
	now := p.s.cfg.Now().UTC()
	entry := FormEntry{
		ID: newEntryID(now), At: now, Until: now.Add(p.keep()), Page: p.page.Path, Lang: p.page.Lang, Fields: values,
	}
	for _, file := range p.uploads { // before the entry, which names them
		if err := p.s.cfg.Entries.PutFile(ctx, p.st.Name, p.page.Path, entry.ID, file.N, file.data); err != nil {
			p.s.cfg.Log.ErrorContext(ctx, "a file of a form could not be kept", "site", p.st.Name, "err", err)
			p.dropFiles(entry.ID)
			return p.show(nil, p.s.text(p.lang, "failed"), http.StatusServiceUnavailable)
		}
	}
	sender := p.sender(values)
	var view FormView
	if p.confirming() && sender != "" {
		view = p.pending(entry, sender)
	} else {
		view = p.keepEntry(entry, sender)
	}
	if !view.Sent {
		p.dropFiles(entry.ID)
	}
	return view
}

// dropFiles takes the files kept for the entry id away, which was not kept.
func (p *formPage) dropFiles(id string) {
	if len(p.uploads) == 0 {
		return
	}
	if err := p.s.cfg.Entries.DeleteFiles(p.r.Context(), p.st.Name, p.page.Path, id); err != nil {
		p.s.cfg.Log.ErrorContext(p.r.Context(), "the files of an entry that was not kept stay until the next cleanup",
			"site", p.st.Name, "err", err)
	}
}

// keepEntry keeps an entry of the form, unless it has as many as its limit, and sends its e-mails after the answer;
// sender is the address in the form.
func (p *formPage) keepEntry(entry FormEntry, sender string) FormView {
	ctx, title := p.r.Context(), p.title()
	err := p.s.cfg.Entries.AddEntry(ctx, p.st.Name, title, entry, p.limit())
	switch {
	case errors.Is(err, ErrFull): // the last place went to someone else meanwhile
		countForm(ctx, p.st.Name, formForm, formFull)
		return p.full(http.StatusConflict)
	case errors.Is(err, ErrExists): // confirmed twice at the same moment: the other one sends the e-mails
		return p.sent()
	case err != nil:
		p.s.cfg.Log.ErrorContext(ctx, "the entry of a form could not be kept", "site", p.st.Name, "err", err)
		return p.show(nil, p.s.text(p.lang, "failed"), http.StatusServiceUnavailable)
	}
	countForm(ctx, p.st.Name, formForm, formAccepted)
	p.s.event(p.r, p.st, site.EventForm)
	p.s.cfg.Log.InfoContext(ctx, "visitor sends a form", "site", p.st.Name, "page", p.page.Path)
	p.mail(entry, title, sender)
	if on, _ := p.page.Fields["to_plugins"].(bool); on { // where the editorial server hands it to the plugins
		event := FormEvent{Title: title, Link: p.st.URL(p.page.Path), Added: p.s.cfg.Now().UTC(), Entry: entry}
		if err := p.s.cfg.Entries.AddFormEvent(ctx, p.st.Name, event); err != nil {
			p.s.cfg.Log.ErrorContext(ctx, "an entry of a form could not be kept for the plugins", "site", p.st.Name,
				"err", err)
		}
	}
	return p.sent()
}

// keep is how long the entries of the form are kept (its field keep).
func (p *formPage) keep() time.Duration {
	days := defaultKeep
	if given, ok := number(p.page.Fields["keep"]); ok && given >= 1 {
		days = min(int(given), 3650)
	}
	return time.Duration(days) * 24 * time.Hour
}

// confirming says whether the form asks the address of an entry to confirm it first (its field confirm).
func (p *formPage) confirming() bool {
	on, _ := p.page.Fields["confirm"].(bool)
	return on
}

// firstEmail is the index of the first field for an e-mail address that shows, or -1.
func (p *formPage) firstEmail() int {
	for i, field := range p.fields {
		if field.kind == "email" && (i >= len(p.shown) || p.shown[i]) {
			return i
		}
	}
	return -1
}

// pending keeps the entry until its address confirms it, and sends the link that does to sender after the answer.
func (p *formPage) pending(entry FormEntry, sender string) FormView {
	ctx := p.r.Context()
	entry.Until, entry.Email = entry.At.Add(pendingTTL), sender
	token, err := p.s.sessions.SealValue(purposeFormConfirm+p.st.Name, pendingClaims{Page: entry.Page, ID: entry.ID},
		pendingTTL)
	if err == nil {
		err = p.s.cfg.Entries.AddPending(ctx, p.st.Name, entry)
	}
	if err != nil {
		p.s.cfg.Log.ErrorContext(ctx, "the entry of a form could not be kept", "site", p.st.Name, "err", err)
		return p.show(nil, p.s.text(p.lang, "failed"), http.StatusServiceUnavailable)
	}
	countForm(ctx, p.st.Name, formForm, formPending)
	p.s.cfg.Log.InfoContext(ctx, "visitor sends a form to be confirmed", "site", p.st.Name, "page", p.page.Path)
	key := "form|" + p.st.Name + "|" + sender
	if _, ok := p.s.throttle.CheckAccount(ctx, key); ok {
		p.s.throttle.FailAccount(ctx, key)
		p.confirmMail(sender, token)
	} else {
		p.s.limited(ctx, p.st.Name, formForm)
	}
	return FormView{Sent: true, Notice: p.s.text(p.lang, "form.pending"), Status: http.StatusOK}
}

// confirmMail sends the link that confirms an entry, which leads to the form page, after the answer.
func (p *formPage) confirmMail(to, token string) {
	ctx, siteTitle := context.WithoutCancel(p.r.Context()), p.s.cfg.Title(p.r, p.st)
	link := p.st.URL(p.page.Path) + "?" + fieldConfirm + "=" + token
	pairs := []string{"title", p.title(), "site", siteTitle, "link", link}
	button := p.s.text(p.lang, "mail.form.confirm.button")
	as := letter{lang: p.lang, title: siteTitle, links: mailhtml.Links{link: button}}
	msg := mail.Message{
		Kind: mailFormConfirm, To: to, Subject: p.s.text(p.lang, "mail.form.confirm.subj", pairs...),
		Text: p.s.text(p.lang, "mail.form.confirm.text", pairs...),
	}
	p.s.background.Go(func() {
		if err := p.s.send(ctx, p.st, as, msg); err != nil {
			p.s.cfg.Log.ErrorContext(ctx, "the link to confirm an entry of a form was not sent", "site", p.st.Name,
				"err", err)
		}
	})
}

// pendingOf is the entry a link to confirm one names, while the link holds and names an entry of this page.
func (p *formPage) pendingOf(token string) (pendingClaims, bool) {
	var claims pendingClaims
	ok := p.s.sessions.OpenValue(purposeFormConfirm+p.st.Name, token, &claims) && claims.Page == p.page.Path
	return claims, ok
}

// button is what the link to confirm an entry opens: a button that confirms it.
func (p *formPage) button(token string) FormView {
	if _, ok := p.pendingOf(token); !ok {
		return p.show(nil, p.s.text(p.lang, "form.link"), http.StatusGone)
	}
	var out bytes.Buffer
	data := map[string]any{
		"Action": p.page.Action, "Field": fieldConfirm, "Token": token,
		"Button": p.s.text(p.lang, "form.confirm.button"),
	}
	if err := formTemplate.ExecuteTemplate(&out, "confirm", data); err != nil {
		p.s.cfg.Log.ErrorContext(p.r.Context(), "a form could not be rendered", "err", err)
	}
	return FormView{
		Confirm: true, Notice: p.s.text(p.lang, "form.confirm"), Status: http.StatusOK,
		Button: template.HTML(out.String()), //nolint:gosec // the template escaped it
	}
}

// confirm makes the entry the link names an entry of the form, with the moment of the consent; one confirmed before
// is fine. Where the link no longer holds, the page shows the form again with why.
func (p *formPage) confirm(token string) FormView {
	ctx := p.r.Context()
	claims, ok := p.pendingOf(token)
	if !ok || p.s.cfg.Entries == nil {
		return p.show(nil, p.s.text(p.lang, "form.link"), http.StatusGone)
	}
	entry, err := p.s.cfg.Entries.Pending(ctx, p.st.Name, p.page.Path, claims.ID)
	if errors.Is(err, ErrNotFound) {
		if there, err := p.s.cfg.Entries.HasEntry(ctx, p.st.Name, p.page.Path, claims.ID); err == nil && there {
			return p.sent()
		}
		return p.show(nil, p.s.text(p.lang, "form.link"), http.StatusGone)
	}
	if err != nil {
		p.s.cfg.Log.ErrorContext(ctx, "the entry of a form could not be read", "site", p.st.Name, "err", err)
		return p.show(nil, p.s.text(p.lang, "failed"), http.StatusServiceUnavailable)
	}
	sender, now := entry.Email, p.s.cfg.Now().UTC()
	entry.Email, entry.Confirmed, entry.Until = "", now, now.Add(p.keep())
	view := p.keepEntry(entry, sender)
	if view.Sent { // kept, or kept before: it waits no more
		if err := p.s.cfg.Entries.DeletePending(ctx, p.st.Name, p.page.Path, entry.ID); err != nil {
			p.s.cfg.Log.ErrorContext(ctx, "a confirmed entry of a form still waits", "site", p.st.Name, "err", err)
		}
	}
	return view
}

// sent is the page once the form was taken.
func (p *formPage) sent() FormView {
	return FormView{Sent: true, Notice: p.s.own(p.field("sent"), p.lang, "form.sent"), Status: http.StatusOK}
}

// full is the page once the form has as many entries as its limit: its text in place of the form.
func (p *formPage) full(status int) FormView {
	return FormView{Full: true, Notice: p.s.own(p.field("full"), p.lang, "form.full"), Status: status}
}

// limit is the most entries the form takes (its field limit), 0 for any number.
func (p *formPage) limit() int {
	if most, ok := number(p.page.Fields["limit"]); ok && most >= 1 {
		return int(min(most, 1e6))
	}
	return 0
}

// left is how many entries the form still takes, -1 for any number or where the store cannot say. Where the names of
// the entries reach the limit, it reads them, which takes those whose time is over away.
func (p *formPage) left() int {
	limit, ctx := p.limit(), p.r.Context()
	if limit == 0 || p.s.cfg.Entries == nil {
		return -1
	}
	count, err := p.s.cfg.Entries.EntryCount(ctx, p.st.Name, p.page.Path)
	if err == nil && count >= limit {
		var entries []FormEntry
		entries, err = p.s.cfg.Entries.FormEntries(ctx, p.st.Name, p.page.Path)
		count = len(entries)
	}
	if err != nil {
		p.s.cfg.Log.ErrorContext(ctx, "the entries of a form could not be counted", "site", p.st.Name, "err", err)
		return -1
	}
	return max(limit-count, 0)
}

// title is the title of the form page, for the e-mails and the editorial UI.
func (p *formPage) title() string {
	if title := strings.TrimSpace(p.page.Title); title != "" {
		return title
	}
	return p.page.Path
}

// number reads a number of a field (YAML gives an int or a float).
func number(value any) (float64, bool) {
	switch given := value.(type) {
	case int:
		return float64(given), true
	case int64:
		return float64(given), true
	case uint64:
		return float64(given), true
	case float64:
		return given, true
	}
	return 0, false
}

// telephone is what a phone number may hold: digits, spaces, + ( ) - / . and at least three digits.
var telephone = regexp.MustCompile(`^\+?[0-9 ()./-]*$`)

// sentValues are the values sent in the field at index, as its condition compares them (see schema.FormCondition):
// the options chosen of a choice, of those it offers, each once; the text of an input, trimmed, where it is not
// empty; none for an element that is no field.
func (p *formPage) sentValues(index int) []string {
	field := p.fields[index]
	var out []string
	for _, value := range p.r.PostForm[fieldName(index)] {
		value = strings.TrimSpace(value)
		offered := field.kind != "choice" || slices.Contains(field.options, value)
		if field.kind != "" && field.kind != "consent" && value != "" && offered && !slices.Contains(out, value) {
			out = append(out, value)
		}
	}
	return out
}

// values are the fields as sent, by their labels, and what is wrong with each by its position. A field whose condition
// does not hold with what was chosen (see schema.FormShown) did not show: it is not checked, and not kept.
func (p *formPage) values() ([]FormValue, map[int]string) {
	problems := map[int]string{}
	var values []FormValue
	p.shown = schema.FormShown(p.conditions, p.sentValues)
	for i, field := range p.fields {
		if field.kind == "" || !p.shown[i] {
			continue
		}
		sent := p.r.PostForm[fieldName(i)]
		var value, told string // told: what is wrong, said already
		var files []EntryFile
		problem := ""
		switch field.kind {
		case "choice":
			var chosen []string
			for _, option := range sent {
				if !slices.Contains(field.options, option) {
					problem = "form.option"
				} else if !slices.Contains(chosen, option) {
					chosen = append(chosen, option)
				}
			}
			if len(chosen) > 1 && !field.multiple {
				problem = "form.option"
			}
			value = strings.Join(chosen, ", ")
			if problem == "" && value == "" && field.required {
				problem = "form.choose"
			}
		case "consent":
			if len(sent) == 0 || sent[0] != "yes" {
				problem = "form.consent"
			}
			value = p.s.text(p.lang, "form.yes")
		case "file":
			files, told = p.files(i, field)
			names := make([]string, len(files))
			for j, file := range files {
				names[j] = file.Name
			}
			value = strings.Join(names, ", ")
		default:
			if len(sent) > 0 {
				value = sent[0]
			}
			value, problem = p.check(field, value)
		}
		switch {
		case told != "":
			problems[i] = told
		case problem != "":
			problems[i] = p.s.text(p.lang, problem)
		}
		values = append(values, FormValue{Label: field.label, Value: value, Files: files})
	}
	return values, problems
}

// files reads the files sent in the field at index, checks them by what the field takes (their number, their size,
// the endings of their names and that their content is what these say, see fileKinds) and keeps them for the entry
// (uploads); with what is wrong with them.
func (p *formPage) files(index int, field formField) ([]EntryFile, string) {
	var sent []*multipart.FileHeader
	if p.r.MultipartForm != nil {
		sent = p.r.MultipartForm.File[fieldName(index)]
	}
	switch {
	case len(sent) == 0 && field.required:
		return nil, p.s.text(p.lang, "form.file.required")
	case len(sent) > field.file.Most:
		return nil, p.s.text(p.lang, "form.file.many", "count", strconv.Itoa(field.file.Most))
	}
	tooLarge := p.s.text(p.lang, "form.file.large", "size", field.file.Megabytes())
	files := make([]EntryFile, 0, len(sent))
	for _, header := range sent {
		if header.Size > field.file.MaxBytes {
			return nil, tooLarge
		}
		data, err := readUpload(header, field.file.MaxBytes)
		if err != nil {
			return nil, tooLarge
		}
		name := fileName(header.Filename)
		kind, ok := fileKind(name, data, field.file.Endings)
		if !ok {
			return nil, p.s.text(p.lang, "form.file.kind")
		}
		file := EntryFile{N: len(p.uploads), Name: name, Type: kind, Size: int64(len(data))}
		p.uploads = append(p.uploads, upload{EntryFile: file, field: index, data: data})
		files = append(files, file)
	}
	return files, ""
}

// readUpload reads a file sent, up to most bytes (an error for more).
func readUpload(header *multipart.FileHeader, most int64) ([]byte, error) {
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, most+1))
	if err == nil && int64(len(data)) > most {
		err = errors.New("the file is too large")
	}
	return data, err
}

// fileName is the name of a file sent as an entry keeps it: without a path, without control characters, at most 120
// letters long with its ending.
func fileName(sent string) string {
	sent = sent[strings.LastIndexAny(sent, `/\`)+1:]
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return -1
		}
		return r
	}, sent))
	if runes := []rune(name); len(runes) > 120 {
		ending := []rune(path.Ext(name))
		if len(ending) > 10 {
			ending = nil
		}
		name = string(runes[:120-len(ending)]) + string(ending)
	}
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	return name
}

// fileKinds are the files a form takes by the endings of their names: their type, and how their content begins.
var fileKinds = map[string]struct {
	kind  string
	looks func([]byte) bool
}{
	".pdf":  {"application/pdf", begins("%PDF-")},
	".doc":  {"application/msword", begins("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")},
	".docx": {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", begins("PK\x03\x04")},
	".odt":  {"application/vnd.oasis.opendocument.text", begins("PK\x03\x04")},
	".rtf":  {"application/rtf", begins("{\\rtf")},
	".txt":  {"text/plain", func(data []byte) bool { return len(data) > 0 && !bytes.ContainsRune(data, 0) }},
	".jpg":  {"image/jpeg", begins("\xff\xd8\xff")},
	".jpeg": {"image/jpeg", begins("\xff\xd8\xff")},
	".png":  {"image/png", begins("\x89PNG\r\n\x1a\n")},
	".gif": {"image/gif", func(data []byte) bool {
		return bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))
	}},
	".webp": {"image/webp", func(data []byte) bool {
		return len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
	}},
	".heic": {"image/heic", func(data []byte) bool { return len(data) >= 12 && string(data[4:8]) == "ftyp" }},
}

func begins(prefix string) func([]byte) bool {
	return func(data []byte) bool { return bytes.HasPrefix(data, []byte(prefix)) }
}

// fileKind is the type of a file sent, and whether the field takes it: its ending is one of endings, and its content
// begins as that of such a file does, so that a program does not pass for a document by its name.
func fileKind(name string, data []byte, endings []string) (string, bool) {
	ending := strings.ToLower(path.Ext(name))
	known, ok := fileKinds[ending]
	if !ok || !slices.Contains(endings, ending) || !known.looks(data) {
		return "", false
	}
	return known.kind, true
}

// check checks the value of an input field and returns it as it is kept, with the key of what is wrong with it.
func (p *formPage) check(field formField, value string) (string, string) {
	if field.kind == "textarea" {
		value = strings.TrimSpace(strings.ReplaceAll(value, "\r\n", "\n"))
	} else {
		value = strings.Join(strings.Fields(value), " ")
	}
	longest := maxFormLine
	if field.kind == "textarea" {
		longest = maxFormLines
	}
	switch {
	case value == "" && field.required:
		return value, "form.required"
	case value == "":
		return value, ""
	case !utf8.ValidString(value) || utf8.RuneCountInString(value) > longest:
		return value, "form.long"
	case field.kind == "email" && !validEmail(value):
		return value, "form.email"
	case field.kind == "tel" && (!telephone.MatchString(value) || digits(value) < 3):
		return value, "form.tel"
	case field.kind == "number":
		if _, err := strconv.ParseFloat(strings.ReplaceAll(value, ",", "."), 64); err != nil {
			return value, "form.number"
		}
	case field.kind == "date":
		if _, err := time.Parse(time.DateOnly, value); err != nil {
			return value, "form.date"
		}
	}
	return value, ""
}

// digits counts the digits of a text.
func digits(text string) int {
	count := 0
	for _, r := range text {
		if r >= '0' && r <= '9' {
			count++
		}
	}
	return count
}

// formMailTo are the addresses of the field to of the page that are addresses.
func (p *formPage) formMailTo() []string {
	var to []string
	for _, address := range strings.FieldsFunc(p.field("to"), func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t'
	}) {
		if address = NormalizeEmail(address); validEmail(address) && !slices.Contains(to, address) {
			to = append(to, address)
		} else if !validEmail(address) {
			p.s.cfg.Log.WarnContext(p.r.Context(), "a form page names something that is no e-mail address",
				"site", p.st.Name, "page", p.page.Path)
		}
	}
	return to
}

// sender is the address in the first field for one, if it is one.
func (p *formPage) sender(values []FormValue) string {
	next := 0 // the value of the field: those of the elements that are no fields, or did not show, are left out
	for i, field := range p.fields {
		if field.kind == "" || i < len(p.shown) && !p.shown[i] {
			continue
		}
		value := values[next].Value
		next++
		if field.kind == "email" && value != "" {
			if email := NormalizeEmail(value); validEmail(email) {
				return email
			}
			return ""
		}
	}
	return ""
}

// confirmedAddress says whether the address an entry was sent with is confirmed: its owner confirmed the entry by
// the link sent there (confirm), or the visitor who sent it is signed in with an account of that address, which the
// account confirmed when it was made.
func (p *formPage) confirmedAddress(entry FormEntry, address string) bool {
	if !entry.Confirmed.IsZero() {
		return true
	}
	account := p.s.signedIn(p.r, p.st)
	return account != nil && NormalizeEmail(account.Email) == address
}

// entryText is an entry as the e-mails show it: each field with its label, a field of several lines below it.
func entryText(values []FormValue) string {
	var out strings.Builder
	for _, value := range values {
		shown := value.Value
		if shown == "" {
			shown = "–"
		}
		if strings.Contains(shown, "\n") {
			fmt.Fprintf(&out, "%s:\n%s\n\n", value.Label, shown)
		} else {
			fmt.Fprintf(&out, "%s: %s\n\n", value.Label, shown)
		}
	}
	return strings.TrimSpace(out.String())
}

// mail sends the entry to the addresses of the page and, where the page asks for it, a copy to whoever sent it, the
// address in the form (sender), after the answer. The answer to the addresses of the page goes to sender (Reply-To).
// The copy carries what was entered only where the address is confirmed (see confirmedAddress): else anybody could
// have the site send a text of theirs, with its links, to any address.
func (p *formPage) mail(entry FormEntry, title, sender string) {
	ctx, siteTitle := context.WithoutCancel(p.r.Context()), p.s.cfg.Title(p.r, p.st)
	to := p.formMailTo()
	copyTo := ""
	if p.page.Fields["copy"] == true && sender != "" {
		key := "form|" + p.st.Name + "|" + sender
		if _, ok := p.s.throttle.CheckAccount(ctx, key); ok {
			p.s.throttle.FailAccount(ctx, key)
			copyTo = sender
		} else {
			p.s.limited(ctx, p.st.Name, formForm)
		}
	}
	pairs := []string{"title", title, "site", siteTitle}
	as := letter{lang: p.lang, title: siteTitle}
	text := entryText(entry.Fields)
	notice := mail.Message{
		Subject: p.s.own(p.field("subject"), p.lang, "mail.form.subj", pairs...),
		Text:    p.s.text(p.lang, "mail.form.text", pairs...) + "\n\n" + text + "\n",
		Kind:    mailForm,
	}
	if files, attached := p.attachments(entry); attached {
		notice.Files = files
	} else {
		notice.Text += "\n" + p.s.text(p.lang, "mail.form.files") + "\n"
	}
	if sender != "" {
		notice.Header = [][2]string{{"Reply-To", sender}}
	}
	ownCopy := mail.Message{
		To:      copyTo,
		Subject: p.s.text(p.lang, "mail.form.copy.subj", pairs...),
		Text:    p.s.text(p.lang, "mail.form.copy.arrived", pairs...) + "\n",
		Kind:    mailFormCopy,
	}
	if copyTo != "" && p.confirmedAddress(entry, copyTo) {
		ownCopy.Text = p.s.own(p.field("copy_text"), p.lang, "mail.form.copy.text", pairs...) + "\n\n" + text + "\n"
	}
	if footer := p.field("mail_footer"); footer != "" {
		ownCopy.Text += "\n-- \n" + footer + "\n"
	}
	p.s.background.Go(func() {
		for _, address := range to {
			msg := notice
			msg.To = address
			if err := p.s.send(ctx, p.st, as, msg); err != nil {
				p.s.cfg.Log.ErrorContext(ctx, "the e-mail with an entry of a form was not sent", "site", p.st.Name,
					"err", err)
			}
		}
		if copyTo != "" {
			if err := p.s.send(ctx, p.st, as, ownCopy); err != nil {
				p.s.cfg.Log.ErrorContext(ctx, "the copy of an entry of a form was not sent", "site", p.st.Name,
					"err", err)
			}
		}
	})
}

// attachments are the files of an entry for its e-mail, and whether they go with it: not where they are too large
// together, or cannot be read.
func (p *formPage) attachments(entry FormEntry) ([]mail.File, bool) {
	var files []mail.File
	total := int64(0)
	for _, value := range entry.Fields {
		for _, file := range value.Files {
			total += file.Size
			files = append(files, mail.File{Name: file.Name, Type: file.Type})
			if total > maxMailFiles {
				return nil, false
			}
			i := slices.IndexFunc(p.uploads, func(sent upload) bool { return sent.N == file.N })
			if i >= 0 {
				files[len(files)-1].Data = p.uploads[i].data
				continue
			}
			data, err := p.s.cfg.Entries.File(p.r.Context(), p.st.Name, p.page.Path, entry.ID, file.N) // confirmed
			if err != nil {
				p.s.cfg.Log.ErrorContext(p.r.Context(), "a file of an entry could not be read for its e-mail",
					"site", p.st.Name, "err", err)
				return nil, false
			}
			files[len(files)-1].Data = data
		}
	}
	return files, true
}

// tooLargeKey marks a request whose form was too large to be read (see formRequest).
type tooLargeKey struct{}

// formRequest takes the form sent to a form page (see Pages): like that of a subscribe page, it goes on to next as a
// GET with the form it sent, and FormPage, which the page shows, takes it. A page whose form has a field for files
// (uploads) takes a form with files up to maxUploadBody, in memory, so that no file goes to the disk of the server (a
// container may have none to write to); one that is larger shows the form again with why.
func (s *Service) formRequest(w http.ResponseWriter, r *http.Request, next http.Handler, uploads bool) {
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	multi := uploads && kind == "multipart/form-data"
	limit := int64(maxFormBody)
	if multi {
		limit = maxUploadBody
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	var err error
	if multi {
		err = r.ParseMultipartForm(limit) //nolint:gosec // G120: the body is bounded above (MaxBytesReader)
		if r.MultipartForm != nil {
			defer func() { _ = r.MultipartForm.RemoveAll() }()
		}
	} else {
		err = r.ParseForm()
	}
	ctx := context.WithValue(r.Context(), postedKey{}, true)
	var tooLarge *http.MaxBytesError
	switch {
	case multi && errors.As(err, &tooLarge):
		ctx = context.WithValue(ctx, tooLargeKey{}, true)
	case err != nil:
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if !auth.SameOrigin(r, s.cfg.TrustForwarded) {
		http.Error(w, "the form comes from another site", http.StatusForbidden)
		return
	}
	get := r.Clone(ctx) // with the form it read
	get.Method, get.Body, get.ContentLength = http.MethodGet, http.NoBody, 0
	next.ServeHTTP(w, get)
}

// Forms are the form pages of a site that have entries (see Entries.Forms), for the editorial UI.
func (s *Service) Forms(ctx context.Context, st *site.Site) ([]FormInfo, error) {
	if s.cfg.Entries == nil {
		return nil, nil
	}
	return s.cfg.Entries.Forms(ctx, st.Name)
}

// FormEntries are the entries of a form page of a site, the newest first.
func (s *Service) FormEntries(ctx context.Context, st *site.Site, page string) ([]FormEntry, error) {
	if s.cfg.Entries == nil {
		return nil, nil
	}
	return s.cfg.Entries.FormEntries(ctx, st.Name, page)
}

// FormFile is the file number of the entry id of a form page of a site, with its name and type (ErrNotFound: the
// entry or the file is not there).
func (s *Service) FormFile(ctx context.Context, st *site.Site, page, id string, number int) (EntryFile, []byte,
	error) {
	if s.cfg.Entries == nil {
		return EntryFile{}, nil, ErrNotFound
	}
	entries, err := s.cfg.Entries.FormEntries(ctx, st.Name, page)
	if err != nil {
		return EntryFile{}, nil, err
	}
	for _, entry := range entries {
		if entry.ID != id {
			continue
		}
		for _, value := range entry.Fields {
			for _, file := range value.Files {
				if file.N == number {
					data, err := s.cfg.Entries.File(ctx, st.Name, page, id, number)
					return file, data, err
				}
			}
		}
	}
	return EntryFile{}, nil, ErrNotFound
}

// FormEvents are the entries of the forms of a site that go to the plugins and wait for the editorial server to hand
// them on, the oldest first (see Entries.AddFormEvent).
func (s *Service) FormEvents(ctx context.Context, st *site.Site) ([]FormEvent, error) {
	if s.cfg.Entries == nil {
		return nil, nil
	}
	return s.cfg.Entries.FormEvents(ctx, st.Name)
}

// DeleteFormEvent takes an entry that was handed to the plugins away from those that wait.
func (s *Service) DeleteFormEvent(ctx context.Context, st *site.Site, id string) error {
	if s.cfg.Entries == nil {
		return nil
	}
	return s.cfg.Entries.DeleteFormEvent(ctx, st.Name, id)
}

// DeleteFormEntries deletes an entry of a form page for actor (ErrNotFound: it is not there); an empty id deletes all
// of them.
func (s *Service) DeleteFormEntries(ctx context.Context, actor string, st *site.Site, page, id string) error {
	if s.cfg.Entries == nil {
		return ErrNotFound
	}
	if id == "" {
		if err := s.cfg.Entries.DeleteEntries(ctx, st.Name, page); err != nil {
			return err
		}
		s.cfg.Log.InfoContext(ctx, "form entries deleted", "site", st.Name, "page", page, "by", actor)
		return nil
	}
	deleted, err := s.cfg.Entries.DeleteEntry(ctx, st.Name, page, id)
	switch {
	case err != nil:
		return err
	case !deleted:
		return ErrNotFound
	}
	s.cfg.Log.InfoContext(ctx, "form entry deleted", "site", st.Name, "page", page, "entry", id, "by", actor)
	return nil
}

// ExpireEntries takes away the entries of the forms of every site whose time is over (see Entries.Expire).
func (s *Service) ExpireEntries(ctx context.Context) (int, error) {
	if s.cfg.Entries == nil {
		return 0, nil
	}
	return s.cfg.Entries.Expire(ctx)
}
