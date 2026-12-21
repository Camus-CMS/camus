package admin

import (
	"errors"
	"net/http"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
)

// GET /_camus/api/areas/{path}?area=sidebar: what the pages above a page pass on of an area it inherits (see
// render/area.go), for the form: their elements, each with the page it belongs to and whether the page hides it, also
// where it takes nothing (inherit false), so that the form can offer them when that changes. The page and the pages
// above are read as the user's drafts have them (draft.Overlay), as the page itself shows them while it is edited. Its
// own elements are not in the answer: the form has them.
//
//	{"inherit": true, "entries": [{"id": "k3x9a1", "element": {…}, "hidden": false,
//	  "from": {"title": "Start", "path": "/sites/blog/index.yaml", "url": "/"}}]}

func (a *API) registerAreas(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/areas/{path...}", a.need(RoleEditor, a.inheritedArea))
}

type areaPage struct {
	Title string `json:"title"`
	Path  string `json:"path"` // its resource path, for its form
	URL   string `json:"url"`
}

type areaEntry struct {
	ID      string         `json:"id"`
	Element map[string]any `json:"element"`
	Hidden  bool           `json:"hidden"`
	From    areaPage       `json:"from"`
}

func (a *API) inheritedArea(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	resourcePath, contentSite, ok := a.modelPath(w, r)
	if !ok {
		return
	}
	name := r.URL.Query().Get("area")
	if a.Renderer == nil {
		writeErr(w, http.StatusNotFound, errors.New("no areas here"))
		return
	}
	var src resource.Driver = a.Guarded
	if a.Drafts != nil && who.User != "" {
		src = &draft.Overlay{Driver: a.Guarded, Drafts: a.Drafts, User: who.User}
	}
	loaded, err := src.Get(r.Context(), resourcePath)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	pageModel, err := model.Parse(loaded.Path, loaded.Data)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	env, err := a.Renderer.NewEnv(r.Context(), src, contentSite)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	shown := env.SetPage(pageModel)
	area, err := env.Inherited(shown, name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	settings, _ := shown.Meta[schema.InheritMeta].(map[string]any)
	hidden := map[string]bool{}
	if setting, ok := settings[name].(map[string]any); ok {
		ids, _ := setting["hide"].([]any)
		for _, id := range ids {
			if text, ok := id.(string); ok {
				hidden[text] = true
			}
		}
	}
	entries := []areaEntry{}
	for _, entry := range area {
		id, _ := entry.Element["id"].(string)
		entries = append(entries, areaEntry{
			ID:      id,
			Element: entry.Element,
			Hidden:  hidden[id],
			From:    areaPage{Title: entry.From.Title, Path: entry.From.Path, URL: env.URL(entry.From)},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"inherit": settings[name] != false, "entries": entries})
}
