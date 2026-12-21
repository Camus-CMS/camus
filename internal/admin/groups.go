package admin

import (
	"errors"
	"net/http"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/authz"
)

// Groups of the built-in login: whoever is in one has its roles on top of their own. Administrators manage them;
// publishers read them, for the members of workspaces, and the managers of a workspace their names (see managers.go).
// With a gateway login, the groups come from the gateway.

func (a *API) registerGroups(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/groups", a.needTree(RoleEditor, a.listGroups))
	mux.HandleFunc("POST /_camus/api/groups", a.needAuth(a.createGroup))
	mux.HandleFunc("PATCH /_camus/api/groups/{name}", a.needAuth(a.updateGroup))
	mux.HandleFunc("DELETE /_camus/api/groups/{name}", a.needAuth(a.deleteGroup))
}

type groupView struct {
	Name        string       `json:"name"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Roles       []string     `json:"roles"`
	Members     []memberView `json:"members"`
}

// memberView is an account in a group: put in by an administrator, or by a provider (Provider, its name and title).
type memberView struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Provider    string `json:"provider,omitempty"`
	Title       string `json:"title,omitempty"`
	Counts      bool   `json:"counts"` // see claimed
}

// groupViews describes the groups with their members, sorted by name.
func (a *API) groupViews() []groupView {
	out := []groupView{}
	index := map[string]int{}
	for _, group := range a.Auth.Store.Groups() {
		index[group.Name] = len(out)
		out = append(out, groupView{
			Name: group.Name, Title: group.Title, Description: group.Description,
			Roles: append([]string{}, group.Roles...), Members: []memberView{},
		})
	}
	for _, user := range a.Auth.Store.List() {
		for _, name := range user.Groups {
			if i, ok := index[name]; ok {
				out[i].Members = append(out[i].Members,
					memberView{Username: user.Username, DisplayName: user.DisplayName, Counts: true})
			}
		}
		for _, claim := range user.Claimed {
			if i, ok := index[claim.Group]; ok {
				view := a.claimedView(claim)
				out[i].Members = append(out[i].Members, memberView{
					Username: user.Username, DisplayName: user.DisplayName,
					Provider: view.Provider, Title: view.Title, Counts: view.Counts,
				})
			}
		}
	}
	return out
}

func (a *API) groupView(name string) (groupView, bool) {
	for _, view := range a.groupViews() {
		if view.Name == name {
			return view, true
		}
	}
	return groupView{}, false
}

// listGroups answers the groups (none without the built-in user management): for a publisher with their roles and
// members, for the manager of a workspace or of a site with their names and titles only.
func (a *API) listGroups(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if !who.Has(RolePublisher) {
		manages, err := a.managesAny(r.Context(), who)
		manages = manages || a.sites().PublishesAny(who)
		if err == nil && !manages {
			err = errNeedsPublisher
		}
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	if a.Auth == nil {
		writeJSON(w, http.StatusOK, []groupView{})
		return
	}
	views := a.groupViews()
	if !who.Has(RolePublisher) {
		for i, view := range views {
			views[i] = groupView{Name: view.Name, Title: view.Title, Description: view.Description}
		}
	}
	writeJSON(w, http.StatusOK, views)
}

func (a *API) createGroup(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		Name        string   `json:"name"`
		Title       string   `json:"title"`
		Description string   `json:"description"`
		Roles       []string `json:"roles"`
		Members     []string `json:"members"`
	}
	if !readBody(w, r, &in) {
		return
	}
	group, err := a.Auth.CreateGroup(r.Context(), who.User, auth.NewGroup{
		Name: in.Name, Title: in.Title, Description: in.Description, Roles: in.Roles, Members: in.Members,
	})
	if err != nil {
		a.userFail(w, r, err)
		return
	}
	a.writeGroup(w, http.StatusCreated, group.Name)
}

func (a *API) updateGroup(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		Title       *string   `json:"title"`
		Description *string   `json:"description"`
		Roles       *[]string `json:"roles"`
		Members     *[]string `json:"members"` // those an administrator puts in it, all of them
	}
	if !readBody(w, r, &in) {
		return
	}
	group, err := a.Auth.UpdateGroup(r.Context(), who.User, r.PathValue("name"), auth.GroupUpdate{
		Title: in.Title, Description: in.Description, Roles: in.Roles, Members: in.Members,
	})
	if err != nil {
		a.userFail(w, r, err)
		return
	}
	a.writeGroup(w, http.StatusOK, group.Name)
}

func (a *API) writeGroup(w http.ResponseWriter, status int, name string) {
	view, ok := a.groupView(name)
	if !ok { // deleted meanwhile
		writeErr(w, http.StatusNotFound, errors.New("group not found"))
		return
	}
	writeJSON(w, status, view)
}

func (a *API) deleteGroup(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if err := a.Auth.DeleteGroup(r.Context(), who.User, r.PathValue("name")); err != nil {
		a.userFail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
