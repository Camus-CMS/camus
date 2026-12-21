package render

import (
	"html/template"
	"net/http"

	"github.com/camus-cms/camus/internal/site"
)

// The pages of a site for its visitors (see package visitor): a subscribe page (type "subscribe", see subscribe.go),
// an account page (type "account") and a form page (type "form", see form.go). What they show below their title is
// made by the server that keeps the subscriptions, the accounts and the entries of the forms, for each request
// (Renderer.Subscribe, Renderer.Account, Renderer.Form): their forms go to the page itself, and nothing on them points
// at the server behind the site.

// TypeAccount is the type of an account page (visitor.TypeAccount).
const TypeAccount = "account"

// FormRequest is a page for visitors rendered for a request (see Renderer.Subscribe and Renderer.Account).
type FormRequest struct {
	R    *http.Request
	Site *site.Site
	Path string // the public address of the page
	Link string // the page as the browser reaches it, for the links between its forms
	// Action is where its forms go: the page as the browser reaches it.
	Action string
	// Elsewhere: the forms are taken at the host of the site, not here (the preview): they go there with GET, which
	// shows them there again, filled in, to be sent from there.
	Elsewhere bool
	Lang      string         // the language of the page
	Title     string         // the title of the page
	Fields    map[string]any // the fields of the page: its texts, and for a subscribe page the overview it names
	// IDs is how the ids of the fields of a form begin ("form": form-field-0), and which of the forms of the page it
	// is: a page that shows the forms of form pages in elements (see Env.FormOf) takes only the one that was sent.
	IDs string
}

// formState is what a render knows of the form of a page for visitors, shared with the embedded views.
type formState struct {
	request *http.Request // the request the render answers (see SetFormRequest); nil: none, as in a check
	typ     string        // the type of the page whose form was made
	made    bool          // the form was made, for the request alone
	html    template.HTML
	status  int
	view    *FormView // the form of a form page (see Form)
	ids     string    // how the ids of its fields begin: "form" for that of a form page, form-1 … for one of FormOf
	shown   int       // the forms of form pages the page showed in an element (see FormOf), which numbers their ids
	alone   bool      // such a form was made for the request alone
}

// SetFormRequest gives the render the request it answers, for the form of a page for visitors (see Subscription and
// Account).
func (e *Env) SetFormRequest(r *http.Request) { e.form.request = r }

// Account is what an account page (type "account") shows below its title, with the texts of the page: to whoever is
// not signed in the form to sign in (and, by the query of its address, the forms to register and for a new password),
// to whoever is their account; what became of a form, and what the link of an e-mail opens (see visitor.AccountPage).
// The forms go to the page itself. The full view of the type shows it:
//
//	<h1>{{.Model.Title}}</h1>{{.Env.Account}}
//
// It is made for the request alone (see ForRequest). Nothing on a server without accounts (the audit server) and on
// any other page.
func (e *Env) Account() template.HTML {
	if e.r == nil {
		return ""
	}
	return e.visitorForm(TypeAccount, e.r.Account)
}

// visitorForm is what the page for visitors of the type typ shows to the request, made by build (see Subscription and
// Account).
func (e *Env) visitorForm(typ string, build func(FormRequest) (template.HTML, int)) template.HTML {
	state, page := e.form, e.shownPage
	if state.made {
		if state.typ == typ {
			return state.html
		}
		return ""
	}
	if build == nil || state.request == nil || page == nil || page.Type != typ {
		return ""
	}
	address, ok := e.Site.PublicPath(page.Path)
	if !ok {
		return ""
	}
	// the forms go to the page as the browser reaches it; the preview, which takes no form, sends them on to the host
	request := FormRequest{
		R: state.request, Site: e.Site, Path: address, Link: e.href(address), Action: e.href(address),
		Lang: e.language(), Fields: page.Fields,
	}
	if e.linkBase != "" || e.r.VisitorsElsewhere {
		request.Action, request.Elsewhere = e.serverAddress(address), true
	}
	state.typ, state.made = typ, true
	state.html, state.status = build(request)
	return state.html
}

// ForRequest says whether the output was made for its request alone: a page for visitors showed its form, with a
// stamp or the account of its own, or what became of what was sent (see Subscription and Account), or a page showed
// the form of a form page (see FormOf). It is neither cached nor handed to another request; status is the status of
// the answer.
func (e *Env) ForRequest() (status int, alone bool) {
	return e.form.status, e.form.made || e.form.alone
}
