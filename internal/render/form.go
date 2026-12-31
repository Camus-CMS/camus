package render

import (
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"log/slog"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/schema"
)

// Form pages (the page type "form", see "Forms" in docs/SITES.md): a form visitors fill in and send, a contact form
// say. Its fields are content elements in the area "inputs" (form-input, form-choice, form-file, form-consent), which
// the templates of the theme render like any element, so that a theme gives them its look and the editors change them
// in the page. What a request makes of them comes from the server that takes the forms (Renderer.Form), for each
// request: the values sent, what is wrong with each, the stamp against programs, what became of the form. The full
// view of the type shows it:
//
//	{{with .Env.Form}}{{.Open}}{{$.Env.Elements $.Model.Fields.inputs "fields.inputs"}}{{.Close}}{{end}}
//
// and the template of a field asks .Env.FormField for its state by its position (.Index). Any other page shows the
// form of a form page with the element "form" (see FormOf), and takes it itself.

// TypeForm is the type of a form page (visitor.TypeForm).
const TypeForm = "form"

// FormView is what a form page shows to a request (see Env.Form).
type FormView struct {
	Sent bool // the form was taken: Notice says so, and the fields are not shown again
	Full bool // the form takes no more entries (its limit): Notice says so, in place of the fields
	// Confirm: a link to confirm an entry was opened (on the form page itself): Notice asks to, in place of the fields,
	// and Button is the form with the button that does.
	Confirm bool
	Button  template.HTML
	Notice  string // what became of the form
	Error   string // what kept it from being taken, for the form as a whole
	Note    string // the form is not sent here, and why: the preview, a server without accounts of visitors
	// Open and Close go around the fields: the form with its hidden fields; its button and its script.
	Open, Close template.HTML
	Fields      []FormField // by the position of their elements in the area
	Status      int         // of the answer
}

// FormField is the state of a field of a form for a request (see Env.FormField).
type FormField struct {
	ID       string   // of its input; its note is ID-help, what is wrong ID-problem
	Name     string   // of its input
	Values   []string // what was sent, or what it begins with
	Problem  string   // what is wrong with what was sent
	Options  []string // a choice: its options (see schema.Lines)
	Disabled bool     // the form is not sent here: its input is switched off
	// Condition, for a field that shows only while another field of the form has a value that meets its condition
	// (see schema.FormConditions), marks its box with the name of that field, the comparison and the values
	// (data-show-if, data-show-is, data-show-values), by which the script of the form shows and hides it; empty for
	// one that always shows.
	Condition template.HTMLAttr
	// A field for files (see schema.FormFileOf): the endings of the names it takes, for the attribute accept; the most
	// bytes and megabytes of a file, and the most files; and what it takes, for below the field.
	Accept    string
	MaxBytes  int64
	Megabytes string
	Most      int
	Limits    string
}

// Value is what was sent in the field (the first value of a choice of several).
func (f FormField) Value() string {
	if len(f.Values) == 0 {
		return ""
	}
	return f.Values[0]
}

// Has says whether option was chosen in the field (a choice, a consent).
func (f FormField) Has(option string) bool { return slices.Contains(f.Values, option) }

// Form is what a form page (type "form") shows to the request: its fields with what was sent and what is wrong with
// it, or that it was taken. Where the form is not sent (the preview of the editorial UI, the audit server, a server
// without accounts of visitors) its fields are there all the same, switched off, with a note that says so. On any
// other page, the form of the form page an element shows while its fields are rendered (see FormOf); else nil.
func (e *Env) Form() *FormView {
	state, page := e.form, e.shownPage
	if state.view != nil {
		return state.view
	}
	if page == nil || page.Type != TypeForm {
		return nil
	}
	address, _ := e.Site.PublicPath(page.Path)
	view, made := e.formOf(page, e.href(address), formIDs)
	if made {
		state.typ, state.made, state.status = TypeForm, true, view.Status
	}
	state.view = &view
	return state.view
}

// formIDs is how the ids of the fields of the form of a form page begin: form-field-0, form-field-1 …
const formIDs = "form"

// formOf is the form of the form page page for the request, sent to action (a page as the browser reaches it), with
// ids of its fields that begin with ids; made: the server that takes the forms made it for the request. Where the
// form is not sent its fields are switched off (see Form).
func (e *Env) formOf(page *model.Model, action, ids string) (view FormView, made bool) {
	address, ok := e.Site.PublicPath(page.Path)
	editable := e.Edit && ids == formIDs // the fields of another page's form are changed there (see FormOf)
	var build func(FormRequest) FormView
	if e.r != nil {
		build = e.r.Form
	}
	switch {
	case build == nil || !ok:
		view = e.switchedOff(page, e.T("Sending the form needs accounts of visitors on the server."), editable)
	case e.linkBase != "" || e.r.VisitorsElsewhere:
		view = e.switchedOff(page, e.T("The form is sent on the live site only."), editable)
	case e.form.request == nil: // a check, which renders without a request
		view = e.switchedOff(page, "", editable)
	default:
		view = build(FormRequest{
			R: e.form.request, Site: e.Site, Path: address, Link: e.href(address), Action: action,
			Lang: e.language(), Title: page.Title, Fields: page.Fields, IDs: ids,
		})
		made = true
	}
	inputs, _ := page.Fields["inputs"].([]any)
	if len(view.Fields) < len(inputs) {
		view.Fields = append(view.Fields, make([]FormField, len(inputs)-len(view.Fields))...)
	}
	conditions := schema.FormConditions(inputs)
	for i, item := range inputs {
		element, _ := item.(map[string]any)
		field := &view.Fields[i]
		field.Options = schema.Lines(element["options"])
		if field.ID == "" {
			field.ID, field.Name, field.Disabled = fmt.Sprintf("%s-field-%d", ids, i), fmt.Sprintf("field-%d", i), true
		}
		if element["type"] == "form-file" {
			file := schema.FormFileOf(element)
			field.Accept, field.MaxBytes, field.Most = strings.Join(file.Endings, ","), file.MaxBytes, file.Most
			field.Megabytes, field.Limits = file.Megabytes(), e.fileLimits(file)
		}
		if condition := conditions[i]; condition.Field >= 0 {
			values, _ := json.Marshal(append([]string{}, condition.Values...))
			marks := fmt.Sprintf(` data-show-if="field-%d" data-show-is="%s" data-show-values="%s"`, condition.Field,
				html.EscapeString(condition.Is), html.EscapeString(string(values)))
			field.Condition = template.HTMLAttr(marks) //nolint:gosec // G203: a number and escaped texts
		}
	}
	return view, made
}

// fileKinds names the kinds of files a field takes (see schema.FormFileKinds) in the language of the page, for below
// it. Each text is written out in a call of T, where the test of the translations finds it.
func (e *Env) fileKinds(kind string) string {
	switch kind {
	case "documents-images":
		return e.T("PDF, Word, OpenDocument, text or images (JPEG, PNG, GIF, WebP, HEIC)")
	case "documents":
		return e.T("PDF, Word, OpenDocument or text")
	case "pdf":
		return "PDF"
	}
	return e.T("Images (JPEG, PNG, GIF, WebP, HEIC)")
}

// fileLimits is what a field for files takes, in the language of the page: the kinds, the size, and how many.
func (e *Env) fileLimits(file schema.FormFile) string {
	kinds := e.fileKinds(file.Kind)
	if file.Most > 1 {
		return e.T("Up to {count} files: {kinds}, at most {size} MB each", "count", file.Most, "kinds", kinds,
			"size", file.Megabytes())
	}
	return e.T("{kinds}, at most {size} MB", "kinds", kinds, "size", file.Megabytes())
}

// FormField is the state of the field at index of the area of a form page (see Form), for its template.
func (e *Env) FormField(index int) FormField {
	if view := e.Form(); view != nil && index >= 0 && index < len(view.Fields) {
		return view.Fields[index]
	}
	ids := e.form.ids
	if ids == "" {
		ids = formIDs
	}
	return FormField{ID: fmt.Sprintf("%s-field-%d", ids, index), Name: fmt.Sprintf("field-%d", index), Disabled: true}
}

// switchedOff is the form of page where it is not sent, with the note why. While its fields are changed in the page
// (editable), the set around them stays on: a browser would switch off the tools of direct editing in it as well. The
// templates of the fields switch off each input by itself (FormField.Disabled).
func (e *Env) switchedOff(page *model.Model, note string, editable bool) FormView {
	submit, _ := page.Fields["submit"].(string)
	if submit == "" {
		submit = e.T("Send")
	}
	set := `<fieldset disabled class="form-fields" `
	if editable {
		set = `<fieldset class="form-fields" `
	}
	return FormView{
		Note: note,
		Open: template.HTML(`<form class="form" method="post" action="#">` + set + //nolint:gosec // written above
			`style="border:0;margin:0;padding:0;min-width:0">`),
		Close: template.HTML(`<p class="form-submit"><button type="submit" disabled>` + //nolint:gosec // escaped
			template.HTMLEscapeString(submit) + `</button></p></fieldset></form>`),
	}
}

// ShownForm is the form of a form page as another page shows it in an element "form" (see FormOf).
type ShownForm struct {
	FormView
	// Inputs are its fields, as the templates of their elements show them in the form page.
	Inputs template.HTML
	// ID is the id of the element in the page: the form goes to the page at it, so that the browser shows what became
	// of it there, and the ids of its fields begin with it.
	ID string
}

// FormOf is the form of the form page target (a model, "ref:/…", or a list of one, as a field "references" holds it)
// that another page shows in an element "form": its fields with what was sent and what is wrong with it, or that it
// was taken, as the form page shows them (see Form). It goes to the page that shows it, which takes it as the form
// page does (see visitor.Offer), and keeps its entry with those of the form page, which also sends the e-mails. The
// page is made for the request alone (see ForRequest). nil where target is no form page the viewer may see, and on a
// form page itself, a subscribe page and an account page, whose own forms go to them.
//
//	{{with .Env.FormOf .Element.page}}<section id="{{.ID}}">
//	  {{if .Sent}}{{.Notice}}{{else}}{{.Open}}{{.Inputs}}{{.Close}}{{end}}</section>{{end}}
//
// While editing, its fields are not marks of the page: they are changed in the form page.
func (e *Env) FormOf(target any) *ShownForm {
	if list, ok := target.([]any); ok {
		if len(list) != 1 {
			return nil
		}
		target = list[0]
	}
	shown := e.shownPage
	if shown == nil || shown.Type == TypeForm || shown.Type == TypeSubscribe || shown.Type == TypeAccount {
		return nil
	}
	page, err := e.resolve(target)
	if err != nil || page == nil || page.Type != TypeForm {
		return nil
	}
	address, ok := e.Site.PublicPath(shown.Path)
	if _, isPublic := e.Site.PublicPath(page.Path); !ok || !isPublic {
		return nil
	}
	state := e.form
	state.shown++
	ids := fmt.Sprintf("%s-%d", formIDs, state.shown)
	view, made := e.formOf(page, e.href(address)+"#"+ids, ids)
	state.alone = true // also where it is switched off, as in the render of a release, which keeps no HTML of the page
	if made {
		state.status = max(state.status, view.Status)
	}
	// its fields render with the form as their state (see FormField), and without the marks of the page
	fields := *e
	fields.Edit, fields.marks = false, false
	fields.form = &formState{request: state.request, view: &view, ids: ids}
	inputs, err := fields.Elements(page.Fields["inputs"], "fields.inputs")
	if err != nil {
		slog.Warn("the fields of a form page could not be shown", "site", e.Site.Name, "page", page.Path, "err", err)
	}
	return &ShownForm{FormView: view, Inputs: inputs, ID: ids}
}
