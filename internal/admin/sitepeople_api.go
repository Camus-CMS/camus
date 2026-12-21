package admin

import (
	"errors"
	"net/http"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/site"
)

// The people of a site (see site.Site.Managers): its managers and its editors, in its definition in the site store.
// The administrators name both; the managers of a site with people of its own name its editors.
//
//	GET /_camus/api/sites/{site}/people   {"managers", "editors", "version", "may_change_managers",
//	                                      "may_change_editors"}
//	PUT /_camus/api/sites/{site}/people   {"managers", "editors", "version"}: null (or left out) keeps them
func (a *API) registerSitePeople(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/sites/{site}/people", a.need(RoleEditor, a.getSitePeople))
	mux.HandleFunc("PUT /_camus/api/sites/{site}/people", a.needTree(RoleEditor, a.putSitePeople))
}

// errNotSiteManager: a change of the people of a site by somebody who is neither its manager nor an administrator, or
// of its managers by somebody who is no administrator.
var errNotSiteManager = errors.New("only a manager of the site, or an administrator, changes its people")

// mayChangePeople says whether who names the editors of a site (an administrator, or a manager of a site with people
// of its own), and whether its managers as well (an administrator).
func mayChangePeople(contentSite *site.Site, who *authz.Principal) (editors, managers bool) {
	managers = who.Has(RoleAdmin)
	return managers || contentSite.Restricted() && contentSite.Managers.Includes(who), managers
}

type sitePeople struct {
	Managers authz.People `json:"managers"`
	Editors  authz.People `json:"editors"`
	Version  string       `json:"version"`
	// MayChangeManagers and MayChangeEditors: what who asks may change (see mayChangePeople)
	MayChangeManagers bool `json:"may_change_managers"`
	MayChangeEditors  bool `json:"may_change_editors"`
}

func (a *API) describePeople(r *http.Request, contentSite *site.Site, who *authz.Principal) (*sitePeople, error) {
	entries, err := site.ReadStore(r.Context(), a.Guarded)
	if err != nil {
		return nil, err
	}
	entry := storeEntry(entries, contentSite.Name)
	if entry == nil || entry.Definition == nil {
		return nil, errUnknownSite
	}
	out := &sitePeople{
		Managers: entry.Definition.Managers.Clean(), Editors: entry.Definition.Editors.Clean(), Version: entry.Version,
	}
	out.MayChangeEditors, out.MayChangeManagers = mayChangePeople(contentSite, who)
	return out, nil
}

func (a *API) getSitePeople(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	out, err := a.describePeople(r, contentSite, who)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) putSitePeople(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	var in struct {
		Managers *authz.People `json:"managers"`
		Editors  *authz.People `json:"editors"`
		Version  string        `json:"version"`
	}
	if !readBody(w, r, &in) {
		return
	}
	editors, managers := mayChangePeople(contentSite, who)
	if !editors || in.Managers != nil && !managers {
		writeErr(w, http.StatusForbidden, errNotSiteManager)
		return
	}
	stale, err := a.changePeople(r, contentSite.Name, in.Version, in.Managers, in.Editors)
	switch {
	case stale != "":
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "the site was changed by someone else in the meantime", "conflict": "changed", "version": stale,
		})
		return
	case err != nil:
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "people of the site changed", "site", contentSite.Name, "user", who.User)
	// a manager keeps the site: they change its editors alone
	out, err := a.describePeople(r, a.sites().Site(contentSite.Name), who)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// changePeople writes the people of the site named so into its definition (nil keeps them). stale is the version of
// the definition where it is no longer version ("" checks nothing).
func (a *API) changePeople(
	r *http.Request, name, version string, managers, editors *authz.People,
) (stale string, err error) {
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	entries, err := site.ReadStore(r.Context(), a.Guarded)
	if err != nil {
		return "", err
	}
	entry := storeEntry(entries, name)
	switch {
	case entry == nil || entry.Definition == nil:
		return "", errUnknownSite
	case version != "" && version != entry.Version:
		return entry.Version, nil
	}
	def := *entry.Definition
	if managers != nil {
		def.Managers = managers.Clean()
	}
	if editors != nil {
		def.Editors = editors.Clean()
	}
	return "", a.writeStore(r.Context(), map[string]*site.Definition{name: &def})
}
