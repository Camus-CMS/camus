package admin

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/plugins"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The views of the plugins (see plugin/views.go and plugins.Plugin.Show): a page of a plugin in the editorial UI, for a
// site that uses it, and its card on the dashboard, asked of the plugin whenever somebody opens them, by whom the view
// names (who works in the site, who publishes it, an administrator). The parameters of the address of the view go to
// the plugin (plugins.ViewParams). What the plugin answers comes back as far as it can be drawn and the person may
// follow it: a link to a page of the site leads to its resource path in the working tree, for the editor, where they
// may see it; the buttons and forms are those of the actions they may start (with runPluginAction, as any other).

func (a *API) registerPluginViews(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/sites/{site}/plugins/{plugin}/views/{view}", a.need(RoleEditor, a.showPluginView))
	mux.HandleFunc("GET /_camus/api/sites/{site}/plugins/{plugin}/views/{view}/card",
		a.need(RoleEditor, a.showPluginView))
}

func (a *API) showPluginView(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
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
	if _, ready := plug.Manifest(); !ready {
		writeErr(w, http.StatusServiceUnavailable, fmt.Errorf("the plugin %s does not answer yet", plug.Name))
		return
	}
	view, ok := plug.View(r.PathValue("view"))
	if !ok {
		writeErr(w, http.StatusNotFound, fmt.Errorf("the plugin %s has no view %s", plug.Name, r.PathValue("view")))
		return
	}
	if !mayView(view, contentSite, who) {
		writeErr(w, http.StatusForbidden, errors.New("you may not open this view of the plugin"))
		return
	}
	card := strings.HasSuffix(r.URL.Path, "/card")
	if card && !view.Card {
		writeErr(w, http.StatusNotFound, fmt.Errorf("the view %s of the plugin %s has no card", view.Name, plug.Name))
		return
	}
	req := plugin.ViewRequest{
		View: view.Name, Site: plugins.SiteOf(contentSite, settings),
		User: plugin.User{ID: who.User, Name: who.Name}, Language: uiLanguage(r),
		Params: plugins.ViewParams(r.URL.Query()), Card: card,
	}
	pages := map[string]string{} // the resource paths of the addresses the view links to, "" for none
	viewer := plugins.Viewer{
		MayView: func(other plugin.View) bool { return mayView(other, contentSite, who) },
		MayRun:  func(action plugin.Action) bool { return mayRun(action, contentSite, who) },
		Page: func(address string) (string, bool) {
			resourcePath, known := pages[address]
			if !known {
				found, err := a.pageAt(r.Context(), contentSite, address)
				if err == nil && found != "" && a.admits(who, found) {
					resourcePath = found
				}
				pages[address] = resourcePath
			}
			return resourcePath, resourcePath != ""
		},
	}
	result, err := plug.Show(r.Context(), req, viewer)
	if err != nil {
		a.Log.WarnContext(r.Context(), "a view of a plugin failed", "plugin", plug.Name, "view", view.Name,
			"site", contentSite.Name, "card", card, "err", err)
		writeMessage(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result) // without blocks where there are none
}

// mayView says whether who may open the view of a plugin for the site (whom it lets in at all, siteOf checked).
func mayView(view plugin.View, contentSite *site.Site, who *authz.Principal) bool {
	switch view.Role {
	case plugin.RolePublisher:
		return contentSite.Publishes(who)
	case plugin.RoleAdmin:
		return who.Has(RoleAdmin)
	}
	return true
}

// languageTag is the start of a tag of a language, as the UI sends it in Accept-Language.
var languageTag = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{1,8})*$`)

// uiLanguage is the language of the UI of the person who asks: the first of Accept-Language, as the UI sends it;
// "en" where it names none.
func uiLanguage(r *http.Request) string {
	first, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ",")
	first, _, _ = strings.Cut(first, ";")
	first = strings.TrimSpace(first)
	if !languageTag.MatchString(first) {
		return "en"
	}
	return first
}
