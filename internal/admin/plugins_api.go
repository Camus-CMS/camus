package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/plugins"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The plugins of the editorial server (see package plugins): what each is and offers, for everybody who works in a
// site, as far as its rights cover it; how each runs, with the events that wait for it and those it did not take, and
// the rights it asks for and has, which they grant and withdraw one at a time (see plugins.Host.Grant), for the
// administrators. Actions are started for a site that uses the plugin (also from its views, see
// plugin_views_api.go), or for a page of it (in the editor, with what the plugin noted on the page), by whom the action
// names (who works in the site, who publishes it, an administrator). An action of a page that goes by the note of the
// page is offered, and run, only where the note names it (409 with "conflict": "note" for another).

func (a *API) registerPlugins(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/plugins", a.needTree(RoleEditor, a.listPlugins))
	mux.HandleFunc("GET /_camus/api/plugins/{plugin}/events", a.needTree(RoleAdmin, a.pluginEvents))
	mux.HandleFunc("POST /_camus/api/plugins/{plugin}/events/{id}/retry", a.needTree(RoleAdmin, a.retryPluginEvent))
	mux.HandleFunc("DELETE /_camus/api/plugins/{plugin}/events/{id}", a.needTree(RoleAdmin, a.discardPluginEvent))
	mux.HandleFunc("PUT /_camus/api/plugins/{plugin}/rights/{right}", a.needTree(RoleAdmin, a.grantPluginRight))
	mux.HandleFunc("DELETE /_camus/api/plugins/{plugin}/rights/{right}", a.needTree(RoleAdmin, a.withdrawPluginRight))
	mux.HandleFunc("POST /_camus/api/sites/{site}/plugins/{plugin}/actions/{action}",
		a.need(RoleEditor, a.runPluginAction))
	mux.HandleFunc("GET /_camus/api/sites/{site}/plugins/page", a.need(RoleEditor, a.pagePlugins))
}

type pluginView struct {
	Name string `json:"name"`
	// Ready: the plugin told its manifest; until then the rest is empty.
	Ready       bool              `json:"ready"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	Version     string            `json:"version,omitempty"`
	Settings    []plugin.Field    `json:"settings"`
	Actions     []plugin.Action   `json:"actions"`
	Views       []plugin.View     `json:"views"`
	Events      []string          `json:"events"`
	Functions   []plugin.Function `json:"functions"`
	Routes      []plugin.Route    `json:"routes"`
	// Checks, Schedules and Store: what it checks before pages go live, when it hears of its times, and what it keeps
	// in Camus, as far as its rights cover them.
	Checks    []plugin.Check    `json:"checks"`
	Schedules []plugin.Schedule `json:"schedules"`
	Store     *plugin.Store     `json:"store,omitempty"`
	// Channel: the plugin is a channel the editors send pages to (see plugin.Channel).
	Channel *plugin.Channel `json:"channel,omitempty"`
	// Live: the live servers run it as well, for its functions and its routes; what they give there is no part of a
	// release.
	Live         bool                         `json:"live"`
	Translations map[string]map[string]string `json:"translations,omitempty"`
	// Sites are the sites who sees that use it.
	Sites []string `json:"sites"`
	// AI: it is the provider of the AI service (see plugins.Host.AI), with the model it names; nil for another.
	AI *plugin.AIProvider `json:"ai,omitempty"`
	// For the administrators: where it runs (exec: the program; url: the address), whether it answers, how many events
	// wait for it and how many it did not take.
	Runs    string          `json:"runs,omitempty"`
	Where   string          `json:"where,omitempty"`
	Status  *plugins.Status `json:"status,omitempty"`
	Waiting int             `json:"waiting"`
	Failed  int             `json:"failed"`
	// Rights: what it asks for and has, for the administrators.
	Rights []plugins.RightState `json:"rights,omitempty"`
	// Sandbox: how the sandbox holds its program, for the administrators; none for one at an address.
	Sandbox *plugins.SandboxState `json:"sandbox,omitempty"`
}

func (a *API) listPlugins(w http.ResponseWriter, _ *http.Request, who *authz.Principal) {
	views := []pluginView{}
	for _, plug := range a.Plugins.Plugins() {
		view := pluginView{
			Name: plug.Name, Title: plug.Name, Settings: []plugin.Field{}, Actions: []plugin.Action{},
			Views: []plugin.View{}, Events: []string{}, Functions: []plugin.Function{}, Routes: []plugin.Route{},
			Live: plug.Live, Sites: []string{}, Checks: []plugin.Check{}, Schedules: []plugin.Schedule{},
		}
		if manifest, ok := plug.Manifest(); ok {
			view.Ready, view.Title = true, manifest.Title
			view.Description, view.Version = manifest.Description, manifest.Version
			view.Settings = append(view.Settings, manifest.Settings...)
			view.Actions = append(view.Actions, manifest.Actions...)
			view.Views = append(view.Views, manifest.Views...)
			view.Functions = append(view.Functions, manifest.Functions...)
			view.Routes = append(view.Routes, manifest.Routes...)
			view.Checks = append(view.Checks, manifest.Checks...)
			view.Schedules = append(view.Schedules, manifest.Schedules...)
			view.Store = manifest.Store
			view.Translations, view.Channel = manifest.Translations, manifest.Channel
			if plug.AI() {
				view.AI = manifest.AI
			}
			for _, s := range manifest.Events {
				view.Events = append(view.Events, s.Type)
			}
		}
		for _, contentSite := range a.sites().Sites() {
			if _, uses := contentSite.UsesPlugin(plug.Name); uses && contentSite.Admits(who) {
				view.Sites = append(view.Sites, contentSite.Name)
			}
		}
		if who.Has(RoleAdmin) {
			view.Runs, view.Where = "url", plug.URL
			if plug.Exec != "" {
				view.Runs, view.Where = "exec", plug.Exec
			}
			status := plug.Status()
			view.Status = &status
			view.Waiting, view.Failed = plug.Counts()
			view.Rights = plug.RightStates()
			view.Sandbox = plug.Sandbox()
		}
		views = append(views, view)
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugins": views})
}

// pluginsOf are the names of the plugins of the server the site uses.
func (a *API) pluginsOf(contentSite *site.Site) []string {
	out := []string{}
	if a.Plugins == nil {
		return out
	}
	for _, plug := range a.Plugins.Plugins() {
		if _, uses := contentSite.UsesPlugin(plug.Name); uses {
			out = append(out, plug.Name)
		}
	}
	return out
}

// pluginOf is the plugin the request names, nil (after answering 404) when there is none.
func (a *API) pluginOf(w http.ResponseWriter, r *http.Request) *plugins.Plugin {
	if p := a.Plugins.Plugin(r.PathValue("plugin")); p != nil {
		return p
	}
	writeErr(w, http.StatusNotFound, errors.New("there is no plugin "+r.PathValue("plugin")))
	return nil
}

func (a *API) pluginEvents(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	p := a.pluginOf(w, r)
	if p == nil {
		return
	}
	waiting, failed := p.Events()
	writeJSON(w, http.StatusOK, map[string]any{"waiting": waiting, "failed": failed})
}

func (a *API) retryPluginEvent(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	a.changePluginEvent(w, r, who, "sent again", (*plugins.Plugin).Retry)
}

func (a *API) discardPluginEvent(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	a.changePluginEvent(w, r, who, "discarded", (*plugins.Plugin).Discard)
}

func (a *API) changePluginEvent(
	w http.ResponseWriter, r *http.Request, who *authz.Principal, done string,
	change func(*plugins.Plugin, context.Context, string) error,
) {
	plug := a.pluginOf(w, r)
	if plug == nil {
		return
	}
	id := r.PathValue("id")
	switch err := change(plug, r.Context(), id); {
	case errors.Is(err, plugins.ErrNoEntry):
		writeErr(w, http.StatusNotFound, fmt.Errorf("the plugin %s has no failed event %s", plug.Name, id))
		return
	case err != nil:
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	a.Log.InfoContext(r.Context(), "a failed event of a plugin was "+done, "plugin", plug.Name, "event", id,
		"user", who.User)
	w.WriteHeader(http.StatusNoContent)
}

// grantPluginRight grants the plugin the right the request names as the plugin asks for it now (409 before it told
// what it is, 404 for a right it does not ask for), and answers with its rights.
func (a *API) grantPluginRight(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	plug := a.pluginOf(w, r)
	if plug == nil {
		return
	}
	name := r.PathValue("right")
	told, ready := plug.Told()
	asked := slices.IndexFunc(plug.RightStates(), func(state plugins.RightState) bool {
		return state.Name == name && state.Asked != nil
	})
	switch {
	case !ready:
		writeErr(w, http.StatusConflict, plugins.ErrNotReady)
		return
	case asked < 0:
		writeErr(w, http.StatusNotFound, fmt.Errorf("the plugin %s does not ask for the right %q", plug.Name, name))
		return
	}
	scope := plug.RightStates()[asked].Asked.Scope
	event := audit.Event{
		Action: audit.ActionPluginGrant, Target: map[string]string{"plugin": plug.Name, "right": name},
		Details: map[string]any{"id": told.ID, "version": told.Version, "scope": slices.Clone(scope)},
	}
	if err := audit.Record(r.Context(), a.Audit, event); err != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Errorf("audit: %w", err))
		return
	}
	if _, err := a.Plugins.Grant(r.Context(), plug, name, who.User); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	a.Log.InfoContext(r.Context(), "a right was granted to a plugin", "plugin", plug.Name, "right", name,
		"scope", scope, "user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{"rights": plug.RightStates()})
}

// withdrawPluginRight takes the right the request names away from the plugin (409 where the configuration of the
// server grants it), and answers with its rights.
func (a *API) withdrawPluginRight(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	plug := a.pluginOf(w, r)
	if plug == nil {
		return
	}
	name := r.PathValue("right")
	if !slices.Contains(plugin.RightNames, name) {
		writeErr(w, http.StatusNotFound, fmt.Errorf("there is no right %q", name))
		return
	}
	if slices.ContainsFunc(plug.RightStates(), func(state plugins.RightState) bool {
		return state.Name == name && state.Configured
	}) {
		writeErr(w, http.StatusConflict, plugins.ErrConfigured)
		return
	}
	event := audit.Event{
		Action: audit.ActionPluginWithdraw, Target: map[string]string{"plugin": plug.Name, "right": name},
	}
	if err := audit.Record(r.Context(), a.Audit, event); err != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Errorf("audit: %w", err))
		return
	}
	if err := a.Plugins.Withdraw(r.Context(), plug, name); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	a.Log.InfoContext(r.Context(), "a right of a plugin was withdrawn", "plugin", plug.Name, "right", name,
		"user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{"rights": plug.RightStates()})
}

// maxActionParams is the largest body of an action.
const maxActionParams = 64 << 10

func (a *API) runPluginAction(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	plug := a.pluginOf(w, r)
	if plug == nil {
		return
	}
	settings, uses := contentSite.UsesPlugin(plug.Name)
	if !uses {
		writeErr(w, http.StatusNotFound, fmt.Errorf("the site %s does not use the plugin %s", contentSite.Name,
			plug.Name))
		return
	}
	action, ok := plug.Action(r.PathValue("action"))
	if !ok {
		writeErr(w, http.StatusNotFound, fmt.Errorf("the plugin %s has no action %s", plug.Name,
			r.PathValue("action")))
		return
	}
	if !mayRun(action, contentSite, who) {
		writeErr(w, http.StatusForbidden, errors.New("you may not start this action for the site"))
		return
	}
	var body struct {
		Params map[string]string `json:"params"`
		// Page: the resource path of the page of an action of a page.
		Page string `json:"page"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxActionParams)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid body: %w", err))
		return
	}
	params, err := actionParams(action, body.Params)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	req := plugin.ActionRequest{
		Action: action.ID, Site: plugins.SiteOf(contentSite, settings),
		User: plugin.User{ID: who.User, Name: who.Name}, Params: params,
	}
	if action.Context == plugin.ContextPage {
		if req.Page, ok = a.actionPage(w, r, who, contentSite, plug.Name, action, body.Page); !ok {
			return
		}
	}
	result, err := plug.Act(r.Context(), req)
	if errors.Is(err, plugins.ErrDoesNotFit) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "conflict": "note"})
		return
	}
	if err != nil {
		a.Log.WarnContext(r.Context(), "an action of a plugin failed", "plugin", plug.Name, "action", action.ID,
			"site", contentSite.Name, "user", who.User, "err", err)
		writeMessage(w, http.StatusBadGateway, err.Error())
		return
	}
	a.Log.InfoContext(r.Context(), "an action of a plugin", "plugin", plug.Name, "action", action.ID,
		"site", contentSite.Name, "user", who.User)
	writeJSON(w, http.StatusOK, result)
}

// mayRun says whether who may start the action for the site (whom it lets in at all, siteOf checked).
func mayRun(action plugin.Action, contentSite *site.Site, who *authz.Principal) bool {
	switch action.Role {
	case plugin.RoleEditor:
		return true
	case plugin.RoleAdmin:
		return who.Has(RoleAdmin)
	}
	return contentSite.Publishes(who)
}

// actionParams are the values of the fields of the action: each trimmed, those the action does not ask for left out,
// a required one there, a select one of its options and a boolean true or false.
func actionParams(action plugin.Action, given map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, field := range action.Params {
		value := strings.TrimSpace(given[field.Name])
		if field.Type == plugin.FieldTextarea {
			value = strings.TrimRight(given[field.Name], " \t\r\n")
		}
		if value == "" {
			value = field.Default
		}
		switch {
		case value == "" && field.Required:
			return nil, fmt.Errorf("%s is required", field.Label)
		case value == "":
			continue
		case field.Type == plugin.FieldSelect && !slices.Contains(field.Options, value):
			return nil, fmt.Errorf("%s: %q is none of the options", field.Label, value)
		case field.Type == plugin.FieldBoolean && value != "true" && value != "false":
			return nil, fmt.Errorf("%s: true or false", field.Label)
		}
		out[field.Name] = value
	}
	return out, nil
}

// actionPage is the page an action of a page is started for, as the plugin sees it (see plugins.LivePage); false (after
// answering) when there is none, or the action is not for its type.
func (a *API) actionPage(
	w http.ResponseWriter, r *http.Request, who *authz.Principal, contentSite *site.Site, name string,
	action plugin.Action, resourcePath string,
) (*plugin.Page, bool) {
	page, ok, err := a.pluginPage(r.Context(), who, contentSite, resourcePath, name)
	switch {
	case err != nil:
		a.fail(w, r, err)
		return nil, false
	case !ok:
		writeErr(w, http.StatusNotFound, fmt.Errorf("there is no page %s in the site %s", resourcePath,
			contentSite.Name))
		return nil, false
	case len(action.PageTypes) > 0 && !slices.Contains(action.PageTypes, page.Type):
		writeErr(w, http.StatusBadRequest, fmt.Errorf("the action %s is not for pages of the type %s", action.ID,
			page.Type))
		return nil, false
	}
	return &page, true
}

// pluginPage is the page at resourcePath of the site as the plugin name sees it: as it is live, else as the working
// tree has it; false when who may not see it, or it is no page.
func (a *API) pluginPage(
	ctx context.Context, who *authz.Principal, contentSite *site.Site, resourcePath, name string,
) (plugin.Page, bool, error) {
	resourcePath = path.Clean("/" + resourcePath)
	if a.sites().ForResource(resourcePath) != contentSite || !a.admits(who, resourcePath) {
		return plugin.Page{}, false, nil
	}
	live, err := a.Publisher.ActiveDriver(ctx)
	if err != nil {
		return plugin.Page{}, false, err
	}
	var liveDriver resource.Driver
	if live != nil {
		liveDriver = live
	}
	return a.Plugins.LivePage(ctx, liveDriver, a.Guarded, contentSite, resourcePath, name)
}

// pagePluginView is a plugin as the editor of a page shows it: what it noted on the page, and the actions for the page
// the user may start.
type pagePluginView struct {
	Name         string                       `json:"name"`
	Title        string                       `json:"title"`
	Translations map[string]map[string]string `json:"translations,omitempty"`
	Note         *plugin.Note                 `json:"note,omitempty"`
	Actions      []plugin.Action              `json:"actions"`
}

// pagePlugins are the plugins of the site that noted something on the page (?path=, its resource path) or offer an
// action for it, for the editor of the page.
func (a *API) pagePlugins(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	views := []pagePluginView{}
	page, ok, err := a.pluginPage(r.Context(), who, contentSite, r.URL.Query().Get("path"), "")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	for _, plug := range a.Plugins.Plugins() {
		manifest, ready := plug.Manifest()
		if _, uses := contentSite.UsesPlugin(plug.Name); !ready || !uses || !ok {
			continue
		}
		view := pagePluginView{
			Name: plug.Name, Title: manifest.Title, Translations: manifest.Translations, Actions: []plugin.Action{},
		}
		if view.Note, err = plug.NoteOn(r.Context(), contentSite.Name, page.URL); err != nil {
			a.fail(w, r, err)
			return
		}
		for _, action := range manifest.Actions {
			if action.Context == plugin.ContextPage && mayRun(action, contentSite, who) &&
				(len(action.PageTypes) == 0 || slices.Contains(action.PageTypes, page.Type)) &&
				plugins.FitsNote(action, view.Note) {
				view.Actions = append(view.Actions, action)
			}
		}
		if view.Note != nil || len(view.Actions) > 0 {
			views = append(views, view)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugins": views, "live": ok && page.Live})
}
