package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/visitor"
)

// The visitors of a site (see package visitor): a publisher invites them, approves those who registered (where the
// site asks for approval), gives them the roles the settings of access of the site name, locks and deletes them, and
// helps them in by taking away a passkey or a service they sign in with. A publisher, because a role decides who may
// see what, as the settings of access do, which a publisher changes too.

func (a *API) registerVisitors(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/sites/{site}/visitors", a.needVisitors(a.listVisitors))
	mux.HandleFunc("POST /_camus/api/sites/{site}/visitors", a.needVisitors(a.inviteVisitor))
	mux.HandleFunc("PATCH /_camus/api/sites/{site}/visitors/{id}", a.needVisitors(a.updateVisitor))
	mux.HandleFunc("POST /_camus/api/sites/{site}/visitors/{id}/invitation", a.needVisitors(a.reinviteVisitor))
	mux.HandleFunc("POST /_camus/api/sites/{site}/visitors/{id}/approval", a.needVisitors(a.approveVisitor))
	mux.HandleFunc("DELETE /_camus/api/sites/{site}/visitors/{id}", a.needVisitors(a.deleteVisitor))
	mux.HandleFunc("DELETE /_camus/api/sites/{site}/visitors/{id}/passkeys/{passkey}",
		a.needVisitors(a.takeVisitorPasskey))
	mux.HandleFunc("DELETE /_camus/api/sites/{site}/visitors/{id}/services/{provider}",
		a.needVisitors(a.takeVisitorService))
}

// needVisitors: only who publishes the site (see site.Site.Publishes), and only when there are visitor accounts.
func (a *API) needVisitors(next handler) http.HandlerFunc {
	return a.need(RoleEditor, func(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
		if a.Visitors == nil {
			writeErr(w, http.StatusNotFound, errors.New("there are no visitor accounts (visitors.dir is not set)"))
			return
		}
		if a.publishedSite(w, r, who) == nil {
			return
		}
		next(w, r, who)
	})
}

type visitorView struct {
	ID    string   `json:"id"`
	Email string   `json:"email"`
	Name  string   `json:"name"`
	Roles []string `json:"roles"`
	// State: invited (the invitation was not taken up yet, or no way to sign in is left), pending (registered, waits
	// for approval), active or disabled.
	State string `json:"state"`
	// SignIn: the services the visitor signs in through besides the password, with what visitors know them by;
	// Password: the account has one; Links: it signs in with links by e-mail; Passkeys: the passkeys it signs in
	// with.
	SignIn    []visitorService `json:"sign_in"`
	Password  bool             `json:"password"`
	Links     bool             `json:"links"`
	Passkeys  []visitorPasskey `json:"passkeys"`
	InvitedBy string           `json:"invited_by,omitempty"`
	CreatedAt time.Time        `json:"created_at"`
	LastLogin *time.Time       `json:"last_login"`
}

// visitorPasskey is a passkey a visitor signs in with: what the visitor called it, whether it is copied to their
// other devices, when it was added and last used.
type visitorPasskey struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Synced   bool       `json:"synced"`
	Created  time.Time  `json:"created"`
	LastUsed *time.Time `json:"last_used"`
}

// visitorService is a service a visitor signs in through.
type visitorService struct {
	Provider string    `json:"provider"`
	Title    string    `json:"title"`
	Since    time.Time `json:"since"`
}

func (a *API) viewOfVisitor(account *visitor.Account) visitorView {
	view := visitorView{
		ID: account.ID, Email: account.Email, Name: account.Name, Roles: slices.Clone(account.Roles), State: "active",
		InvitedBy: account.InvitedBy, CreatedAt: account.CreatedAt, SignIn: []visitorService{},
		Password: account.PasswordHash != "", Links: account.Links, Passkeys: []visitorPasskey{},
	}
	for _, key := range account.Passkeys {
		passkey := visitorPasskey{ID: key.ID, Name: key.Name, Synced: key.Synced, Created: key.Created}
		if !key.LastUsed.IsZero() {
			used := key.LastUsed
			passkey.LastUsed = &used
		}
		view.Passkeys = append(view.Passkeys, passkey)
	}
	for _, identity := range account.Identities {
		view.SignIn = append(view.SignIn, visitorService{
			Provider: identity.Provider, Title: a.Visitors.ProviderTitle(identity.Provider), Since: identity.Since,
		})
	}
	switch {
	case account.Disabled:
		view.State = "disabled"
	case account.Pending:
		view.State = "pending"
	case !account.SignsIn():
		view.State = "invited"
	}
	if !account.LastLogin.IsZero() {
		t := account.LastLogin
		view.LastLogin = &t
	}
	return view
}

// listVisitors lists the visitors of a site, the roles its settings of access name (what a visitor may be given to
// see more), and how visitors get an account (registration: "" by invitation only, open or approval).
func (a *API) listVisitors(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	accounts, err := a.Visitors.Accounts(r.Context(), contentSite)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	views := make([]visitorView, 0, len(accounts))
	for _, account := range accounts {
		views = append(views, a.viewOfVisitor(account))
	}
	roles := []string{}
	if index, err := a.accessIndex(r.Context(), contentSite); err == nil && index != nil {
		roles = index.Roles()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"visitors": views, "roles": roles, "base_url": contentSite.BaseURL != "",
		"registration": contentSite.Registration,
	})
}

func (a *API) inviteVisitor(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	var in struct {
		Email string   `json:"email"`
		Name  string   `json:"name"`
		Roles []string `json:"roles"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	account, err := a.Visitors.Invite(r, who.User, contentSite, visitor.Invitation{
		Email: in.Email, Name: in.Name, Roles: in.Roles,
	})
	if err != nil {
		visitorError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, a.viewOfVisitor(account))
}

func (a *API) reinviteVisitor(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	account, err := a.Visitors.Reinvite(r, who.User, contentSite, r.PathValue("id"))
	if err != nil {
		visitorError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.viewOfVisitor(account))
}

// approveVisitor lets an account that registered sign in, with roles.
func (a *API) approveVisitor(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	var in struct {
		Roles []string `json:"roles"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	account, err := a.Visitors.Approve(r, who.User, contentSite, r.PathValue("id"), in.Roles)
	if err != nil {
		visitorError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.viewOfVisitor(account))
}

func (a *API) updateVisitor(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	var in struct {
		Name     *string   `json:"name"`
		Roles    *[]string `json:"roles"`
		Disabled *bool     `json:"disabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	account, err := a.Visitors.Update(r.Context(), who.User, contentSite, r.PathValue("id"), visitor.Change{
		Name: in.Name, Roles: in.Roles, Disabled: in.Disabled,
	})
	if err != nil {
		visitorError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.viewOfVisitor(account))
}

func (a *API) deleteVisitor(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	if err := a.Visitors.Delete(r.Context(), who.User, contentSite, r.PathValue("id")); err != nil {
		visitorError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// takeVisitorPasskey takes a passkey away from a visitor, whose device is lost, say: every session of the account
// ends.
func (a *API) takeVisitorPasskey(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	id, passkey := r.PathValue("id"), r.PathValue("passkey")
	account, err := a.Visitors.TakePasskey(r.Context(), who.User, contentSite, id, passkey)
	if err != nil {
		visitorError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.viewOfVisitor(account))
}

// takeVisitorService ends signing in through a service, for a person at it connected by mistake: every session of
// the account ends.
func (a *API) takeVisitorService(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	id, provider := r.PathValue("id"), r.PathValue("provider")
	account, err := a.Visitors.TakeService(r.Context(), who.User, contentSite, id, provider)
	if err != nil {
		visitorError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.viewOfVisitor(account))
}

// visitorError answers an error of the visitor accounts with a sentence the UI shows.
func visitorError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, visitor.ErrNotFound):
		writeMessage(w, http.StatusNotFound, "There is no such visitor.")
	case errors.Is(err, visitor.ErrExists):
		writeMessage(w, http.StatusConflict, "The site has a visitor with this e-mail address already.")
	case errors.Is(err, visitor.ErrEditorialRole):
		writeMessage(w, http.StatusUnprocessableEntity,
			"Visitors cannot have the roles of the editorial server (editor, publisher, auditor, admin).")
	case errors.Is(err, visitor.ErrNoBaseURL):
		writeMessage(w, http.StatusUnprocessableEntity, "The site has no public address (base_url in its definition): "+
			"the link of the invitation would lead nowhere.")
	case errors.Is(err, visitor.ErrNoWay):
		writeMessage(w, http.StatusNotFound, "The visitor does not sign in that way (any more).")
	case errors.Is(err, visitor.ErrNotPending):
		writeMessage(w, http.StatusConflict, "The visitor does not wait for approval (any more).")
	case errors.Is(err, visitor.ErrMail):
		writeMessage(w, http.StatusBadGateway, "The e-mail could not be sent. Please try again later.")
	case errors.Is(err, visitor.ErrInvalid):
		writeErr(w, http.StatusUnprocessableEntity, err)
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}
