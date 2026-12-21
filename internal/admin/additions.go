package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"

	"github.com/camus-cms/camus/internal/authz"
	camusmail "github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/site"
)

// What a program built on Core adds to the editorial API (see server.RegisterAddition): routes of its own, served as
// Core serves its own, what its part of the UI needs to know of who asks (in the answer of GET /_camus/api/me), and
// work of its own while the server runs. Its handlers work with the exported fields of the API (Auth, Sites, Audit …)
// and with what it offers such a program: ChangeSite and Tell.

// Addition is what a program adds to the editorial API.
type Addition struct {
	// Name names it, in the answer of GET /_camus/api/me ("additions") and in the log.
	Name string
	// Routes are its routes.
	Routes []Route
	// Me says what its part of the UI needs to know of who asks, under "additions" and Name in the answer of GET
	// /_camus/api/me; nil for nothing.
	Me func(ctx context.Context, who *authz.Principal) any
	// Run is its work while the server runs, until ctx ends; nil for none.
	Run func(ctx context.Context)
}

// Route is a route of an Addition. Its requests go through what every request of the API goes through: whoever makes
// one has to be signed in, with Role where it names one (an administrator has every role); a request that writes has
// to come from the UI's own origin, the audit hears of it before it runs and of how it went (see audit.go), and the
// sites are read again after it. It works in the working tree, whatever workspace whoever asks works in.
type Route struct {
	// Pattern is the pattern of http.ServeMux: a method and a path below /_camus/api/, such as "GET
	// /_camus/api/reviews/{id}".
	Pattern string
	// Role is the role it requires; "": whoever is signed in, with or without a role (the handler checks for itself
	// whom it serves, and answers 403 to the others).
	Role string
	// Handle answers the request of who.
	Handle func(w http.ResponseWriter, r *http.Request, who *authz.Principal)
}

// roleSignedIn stands for a role in need and needTree: whoever is signed in, for the routes of an Addition that name
// none.
const roleSignedIn = "signed in"

// registerAdditions adds the routes of the additions to mux.
func (a *API) registerAdditions(mux *http.ServeMux) {
	for _, addition := range a.Additions {
		for _, route := range addition.Routes {
			role := route.Role
			if role == "" {
				role = roleSignedIn
			}
			mux.HandleFunc(route.Pattern, a.needTree(role, route.Handle))
		}
	}
}

// additionsStatus is what the additions say of who, by their names; nil without any that says something.
func (a *API) additionsStatus(ctx context.Context, who *authz.Principal) map[string]any {
	var out map[string]any
	for _, addition := range a.Additions {
		if addition.Me == nil {
			continue
		}
		if out == nil {
			out = map[string]any{}
		}
		out[addition.Name] = addition.Me(ctx, who)
	}
	return out
}

// ErrSiteProblems is the error of ChangeSite for a change the site store refuses: the definition would have the
// problems it names.
type ErrSiteProblems struct{ Problems []site.Problem }

func (e *ErrSiteProblems) Error() string {
	if len(e.Problems) == 0 {
		return "the site store refuses the change"
	}
	return e.Problems[0].String()
}

// ChangeSite changes the definition of the site named so in the site store, as change says, in ctx (whoever acts in
// it is who the journal records): checked as every change of the site store is (an *ErrSiteProblems for one that
// would bring problems), written, and read again. It is for an Addition, which changes a site on its own terms; the
// routes of Core check who may change what before they change it.
func (a *API) ChangeSite(ctx context.Context, name string, change func(definition *site.Definition)) error {
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	entries, err := site.ReadStore(ctx, a.Guarded)
	if err != nil {
		return err
	}
	entry := storeEntry(entries, name)
	if entry == nil || entry.Definition == nil {
		return fmt.Errorf("%w: %s", errUnknownSite, name)
	}
	data, err := entry.Definition.Marshal() // a copy of its own: the entries stay as they are, to compare with
	if err != nil {
		return err
	}
	definition, err := site.ParseDefinition(data)
	if err != nil {
		return err
	}
	change(definition)
	changes, problems := planStore(entries, map[string]*site.Definition{name: definition})
	if len(problems) > 0 {
		return &ErrSiteProblems{Problems: problems}
	}
	return a.writeStore(ctx, changes)
}

// errNoAddress: Tell found no way to write to the person.
var errNoAddress = errors.New("no e-mail address, or no e-mail set up")

// Tell sends a person of the editorial server (by their user name) an e-mail in their language, written by compose:
// what an Addition asks of them. kind names it in the metrics (camus.mail.kind). It goes where e-mail is set up and the
// person has an address (that of their account, or the one a gateway named lately), whatever e-mails they chose under
// My account → Settings: those are the e-mails of Core. An error says why it does not go.
func (a *API) Tell(ctx context.Context, user, kind string, compose func(lang string) (subject, text string)) error {
	if a.Mail == nil {
		return errNoAddress
	}
	to, ok := a.addresseeNamed(ctx, user)
	if !ok {
		return errNoAddress
	}
	lang, _ := a.mails(ctx, to, "")
	subject, text := compose(lang)
	address := (&mail.Address{Name: to.who.Name, Address: to.email}).String()
	a.Mail.Add(ctx, camusmail.Message{
		To: address, Subject: subject, Text: text + a.notifyText(lang, "footer_addition", nil), Kind: kind,
	})
	return nil
}
