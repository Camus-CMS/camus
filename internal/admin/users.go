package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/authz"
)

// User management of the built-in login (role admin only). It is only active when Camus does the login itself, with
// the password or through providers such as Google: with a gateway login, users and roles come from the gateway.

func (a *API) registerUsers(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/users", a.needAuth(a.listUsers))
	mux.HandleFunc("POST /_camus/api/users", a.needAuth(a.createUser))
	mux.HandleFunc("PATCH /_camus/api/users/{username}", a.needAuth(a.updateUser))
	mux.HandleFunc("POST /_camus/api/users/{username}/reset-password", a.needAuth(a.resetPassword))
	mux.HandleFunc("DELETE /_camus/api/users/{username}/second-factor", a.needAuth(a.resetSecondFactor))
	mux.HandleFunc("DELETE /_camus/api/users/{username}", a.needAuth(a.deleteUser))
	mux.HandleFunc("GET /_camus/api/users/{username}/sessions", a.needAuth(a.userSessions))
	mux.HandleFunc("DELETE /_camus/api/users/{username}/sessions", a.needAuth(a.endUserSessions))
	mux.HandleFunc("DELETE /_camus/api/users/{username}/sessions/{id}", a.needAuth(a.endUserSessions))
	mux.HandleFunc("GET /_camus/api/users/{username}/tokens", a.needAuth(a.userTokens))
	mux.HandleFunc("DELETE /_camus/api/users/{username}/tokens/{id}", a.needAuth(a.revokeUserToken))
}

// needAuth: administrators only, and only when the user management is active.
func (a *API) needAuth(next handler) http.HandlerFunc {
	return a.need(RoleAdmin, func(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
		if a.Auth == nil {
			writeErr(w, http.StatusNotFound, errors.New("the built-in user management is not active"))
			return
		}
		next(w, r, who)
	})
}

type userView struct {
	Username    string    `json:"username"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
	Roles       []string  `json:"roles"`
	Groups      []string  `json:"groups"`   // those an administrator put the account in
	Claimed     []claimed `json:"claimed"`  // those providers put it in
	Password    bool      `json:"password"` // the account can sign in with a password
	// SecondFactor: the account has an authenticator app, whose codes are a second factor of its password
	SecondFactor bool `json:"second_factor"`
	// Passkeys: how many passkeys it has, and how many of them are synced
	Passkeys       int `json:"passkeys"`
	SyncedPasskeys int `json:"synced_passkeys"`
	// Tokens: how many API tokens it has, the expired ones too
	Tokens int `json:"tokens"`
	// Needs: how strong a sign-in with its password has to be, by authz.local.second_factor or the policy of the
	// program (see authz.Strength.String; "one_factor" for an account without a password); one without a second factor
	// that counts sets it up at its next sign-in
	Needs              string     `json:"needs"`
	Providers          []linkView `json:"providers"`
	Disabled           bool       `json:"disabled"`
	MustChangePassword bool       `json:"must_change_password"`
	CreatedAt          time.Time  `json:"created_at"`
	LastLogin          *time.Time `json:"last_login"`
}

// claimed is a group a provider put the account in, at the last sign-in through it.
type claimed struct {
	Group    string `json:"group"`
	Provider string `json:"provider"`
	Title    string `json:"title"` // of the provider
	// Counts: the provider maps groups now (otherwise the membership counts for nothing until it does again)
	Counts bool `json:"counts"`
}

// linkView is a provider the account may sign in through.
type linkView struct {
	Name   string `json:"name"`
	Title  string `json:"title"`
	Linked bool   `json:"linked"` // false: an invitation, made at the first sign-in
	// Configured: the provider is in authz.providers (false: it was taken out, the link does nothing)
	Configured bool `json:"configured"`
}

func (a *API) viewOf(user *auth.User) userView {
	view := userView{
		Username:           user.Username,
		DisplayName:        user.DisplayName,
		Email:              user.Email,
		Roles:              append([]string{}, user.Roles...),
		Groups:             append([]string{}, user.Groups...),
		Claimed:            []claimed{},
		Password:           user.HasPassword(),
		SecondFactor:       user.SecondFactor != nil,
		Passkeys:           len(user.Passkeys),
		Tokens:             len(user.Tokens),
		Needs:              authz.OneFactor.String(),
		Providers:          []linkView{},
		Disabled:           user.Disabled,
		MustChangePassword: user.MustChangePassword,
		CreatedAt:          user.CreatedAt,
	}
	if user.HasPassword() {
		view.Needs = a.Auth.PasswordNeeds(user).String()
	}
	for _, key := range user.Passkeys {
		if key.Synced {
			view.SyncedPasskeys++
		}
	}
	for _, id := range user.Identities {
		link := linkView{Name: id.Provider, Title: id.Provider, Linked: id.Subject != ""}
		if info, ok := a.Auth.ProviderInfo(id.Provider); ok {
			link.Title, link.Configured = info.Title, true
		}
		view.Providers = append(view.Providers, link)
	}
	for _, claim := range user.Claimed {
		view.Claimed = append(view.Claimed, a.claimedView(claim))
	}
	if !user.LastLogin.IsZero() {
		t := user.LastLogin
		view.LastLogin = &t
	}
	return view
}

func (a *API) claimedView(claim auth.Claim) claimed {
	view := claimed{Group: claim.Group, Provider: claim.Provider, Title: claim.Provider}
	if info, ok := a.Auth.ProviderInfo(claim.Provider); ok {
		view.Title = info.Title
	}
	view.Counts = a.Auth.MapsGroups(claim.Provider)
	return view
}

// checkProviders makes sure the names are providers of authz.providers, those that lead to a service (neither the
// password nor the passkeys, which are no link).
func (a *API) checkProviders(w http.ResponseWriter, names ...string) bool {
	for _, name := range names {
		if info, ok := a.Auth.ProviderInfo(name); !ok || info.Kind != auth.KindRedirect {
			writeMessage(w, http.StatusUnprocessableEntity, "There is no such way of signing in.")
			return false
		}
	}
	return true
}

// userFail turns errors of the user management into answers a person can understand.
func (a *API) userFail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrNotFound):
		writeMessage(w, http.StatusNotFound, "This account does not exist.")
	case errors.Is(err, auth.ErrGroupNotFound):
		writeMessage(w, http.StatusNotFound, "This group does not exist.")
	case errors.Is(err, auth.ErrGroupExists):
		writeMessage(w, http.StatusConflict, "There is a group of this name already.")
	case errors.Is(err, auth.ErrExists):
		writeMessage(w, http.StatusConflict, "This username is already taken.")
	case errors.Is(err, auth.ErrEmailTaken):
		writeMessage(w, http.StatusConflict, "Another account has this e-mail address already.")
	case errors.Is(err, auth.ErrLastAdmin):
		writeMessage(w, http.StatusConflict, "At least one active administrator must remain.")
	case errors.Is(err, auth.ErrSelf):
		writeMessage(w, http.StatusConflict, "You cannot do that to your own account "+
			"(lock it, delete it or give up the administrator role). Please ask another administrator to do it.")
	case errors.Is(err, auth.ErrWeakPassword):
		writeMessage(w, http.StatusUnprocessableEntity, auth.PasswordMessage(err))
	case errors.Is(err, auth.ErrInvalid):
		// the reason without the prefix of ErrInvalid ("invalid user data: …")
		msg := err.Error()
		if _, reason, ok := strings.Cut(msg, ": "); ok {
			msg = reason
		}
		writeMessage(w, http.StatusUnprocessableEntity, msg)
	default:
		a.Log.ErrorContext(r.Context(), "user management failed", "err", err)
		writeErr(w, http.StatusInternalServerError, errors.New("internal server error"))
	}
}

func (a *API) listUsers(w http.ResponseWriter, _ *http.Request, _ *authz.Principal) {
	out := []userView{}
	for _, user := range a.Auth.Store.List() {
		out = append(out, a.viewOf(user))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) createUser(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		Username    string   `json:"username"`
		DisplayName string   `json:"display_name"`
		Email       string   `json:"email"`
		Roles       []string `json:"roles"`
		Groups      []string `json:"groups"`
		Password    string   `json:"password"`
		// Provider: the account signs in through it instead of with a password (an invitation by e-mail address)
		Provider string `json:"provider"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	if in.Provider == auth.PasswordProvider {
		in.Provider = ""
	}
	if in.Provider != "" && !a.checkProviders(w, in.Provider) {
		return
	}
	// An account that an administrator creates for somebody else always starts with "change password".
	user, temp, err := a.Auth.CreateUser(
		r.Context(),
		who.User,
		auth.NewUser{
			Username:    in.Username,
			DisplayName: in.DisplayName,
			Email:       in.Email,
			Roles:       in.Roles,
			Groups:      in.Groups,
			Password:    in.Password,
			MustChange:  true,
			Provider:    in.Provider,
		},
	)
	if err != nil {
		a.userFail(w, r, err)
		return
	}
	resp := map[string]any{"user": a.viewOf(user)}
	if temp != "" {
		resp["temp_password"] = temp // is shown only now and stored nowhere
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (a *API) updateUser(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		DisplayName *string   `json:"display_name"`
		Email       *string   `json:"email"`
		Roles       *[]string `json:"roles"`
		Groups      *[]string `json:"groups"`
		Disabled    *bool     `json:"disabled"`
		Providers   *[]string `json:"providers"` // the providers the account may sign in through
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	if in.Providers != nil {
		// a provider taken out of the configuration may stay linked, but none may be added that is not there
		current, found := a.Auth.Store.Get(r.PathValue("username"))
		if !found {
			a.userFail(w, r, auth.ErrNotFound)
			return
		}
		for _, name := range *in.Providers {
			if _, linked := current.Identity(name); !linked && !a.checkProviders(w, name) {
				return
			}
		}
	}
	user, err := a.Auth.UpdateUser(
		r.Context(),
		who.User,
		r.PathValue("username"),
		auth.UserUpdate{
			DisplayName: in.DisplayName,
			Email:       in.Email,
			Roles:       in.Roles,
			Groups:      in.Groups,
			Disabled:    in.Disabled,
			Providers:   in.Providers,
		},
	)
	if err != nil {
		a.userFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.viewOf(user))
}

func (a *API) resetPassword(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	temp, err := a.Auth.ResetPassword(r.Context(), who.User, r.PathValue("username"))
	if err != nil {
		a.userFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"temp_password": temp})
}

// resetSecondFactor takes the second factors of the account away, its app and its passkeys, for a phone or a key that
// was lost, and ends its sessions.
func (a *API) resetSecondFactor(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if err := a.Auth.ResetSecondFactor(r.Context(), who.User, r.PathValue("username")); err != nil {
		a.userFail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) deleteUser(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if err := a.Auth.DeleteUser(r.Context(), who.User, r.PathValue("username")); err != nil {
		a.userFail(w, r, err)
		return
	}
	if a.UserSettings != nil { // nobody can sign in as the account any more; a new one of the same name starts afresh
		if err := a.UserSettings.Delete(r.Context(), auth.NormalizeUsername(r.PathValue("username"))); err != nil {
			a.Log.ErrorContext(r.Context(), "deleting the user settings failed", "user", r.PathValue("username"),
				"err", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// userSessions answers with the sessions of the account (see auth.Service.SessionViews).
func (a *API) userSessions(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	views, err := a.Auth.SessionViews(r.PathValue("username"), who.Session)
	if err != nil {
		a.userFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, views)
}

// endUserSessions ends a session of the account, or all of them; never the one the administrator works in.
func (a *API) endUserSessions(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	id := r.PathValue("id")
	if id != "" && id == who.Session {
		writeMessage(w, http.StatusConflict, "You are working in this session: sign out to end it.")
		return
	}
	ended, err := a.Auth.EndSessions(r.Context(), r.PathValue("username"), id, who.Session)
	switch {
	case errors.Is(err, auth.ErrNoSession):
		writeMessage(w, http.StatusNotFound, "This session has ended already.")
	case err != nil:
		a.userFail(w, r, err)
	default:
		writeJSON(w, http.StatusOK, map[string]int{"ended": ended})
	}
}

// userTokens answers with the API tokens of the account (see auth.Service.TokenViews).
func (a *API) userTokens(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	views, err := a.Auth.TokenViews(r.PathValue("username"))
	if err != nil {
		a.userFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, views)
}

// revokeUserToken revokes an API token of the account.
func (a *API) revokeUserToken(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	err := a.Auth.RevokeToken(r.Context(), r.PathValue("username"), r.PathValue("id"))
	switch {
	case errors.Is(err, auth.ErrNoToken):
		writeMessage(w, http.StatusNotFound, "There is no such token.")
	case err != nil:
		a.userFail(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
