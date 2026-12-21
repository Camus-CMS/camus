// Package render renders a model in a view ("full", "teaser", "api", …) with a handler. The dispatcher finds the
// responsible handler with Match(env, view, model). Templates come from the theme of the respective site (see package
// theme).
package render

import (
	"bytes"
	"context"
	"fmt"
	"html/template"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/search"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/translation"
)

// Output is the result of a handler (cacheable, hence serializable).
type Output struct {
	Status      int               `json:"status"`
	ContentType string            `json:"content_type"`
	Headers     map[string]string `json:"headers,omitempty"`
	Body        []byte            `json:"body"`
	// ValidUntil (Unix seconds, 0 = unlimited): until when the output may be cached at most,
	// because its content changes with the time of day (upcoming events).
	ValidUntil int64 `json:"valid_until,omitempty"`
	// Private: the output depends on who asked for it (what a search found, a list with a protected page, see
	// search.go and viewer.go); browsers and proxies must not keep it for others.
	Private bool `json:"private,omitempty"`
	// Alone: the output was made for its request alone (the form of a page for visitors, with a stamp or an account
	// of its own, see Env.ForRequest); the cache neither keeps it nor hands it to another request.
	Alone bool `json:"alone,omitempty"`
}

// Handler renders the views of models it matches (see Renderer.Lookup).
type Handler interface {
	Name() string
	Match(env *Env, view string, m *model.Model) bool
	Handle(env *Env, view string, m *model.Model) (*Output, error)
}

// Renderer renders models with the first handler that matches them.
type Renderer struct {
	Themes   *theme.Manager
	media    *media.Policy
	variants *media.Variants // may be nil (no image variants)
	handlers []Handler
	MaxDepth int
	// Translations keeps the index of the versions of the pages of each site (see package translation); nil reads it
	// for every render that needs it.
	Translations *translation.Cache
	// Search keeps the indexes of the search of the sites (see search.go); nil: the sites have no search.
	Search *search.Catalog
	// Statistics counts what visitors search for (the live server); nil counts nothing.
	Statistics *search.Statistics
	// SubscribePage finds where an overview of a site (its public address) is subscribed to by e-mail, for
	// Env.SubscribeTo: the public address of a subscribe page, and whether it names the overview (else visitors
	// choose there); "" for none. nil: the overviews offer no subscription (the server keeps none).
	SubscribePage func(ctx context.Context, src resource.Driver, st *site.Site, list string) (page string, named bool)
	// Subscribe makes what a subscribe page shows to a request (see Env.Subscription): its form, or what became of
	// it, and the status of the answer. nil: this server takes no subscriptions.
	Subscribe func(FormRequest) (template.HTML, int)
	// Account makes what an account page shows to a request (see Env.Account): the form to sign in, the account of
	// whoever is signed in, or what became of a form, and the status of the answer. nil: this server has no accounts
	// of visitors.
	Account func(FormRequest) (template.HTML, int)
	// Form makes what a form page shows to a request (see Env.Form): the state of its fields, or that it was taken.
	// nil: this server takes no forms.
	Form func(FormRequest) FormView
	// Plugins calls the functions of the plugins the templates ask for (see Env.Plugin); nil: this server runs none.
	Plugins PluginFunctions
	// VisitorsElsewhere: this server has no pages for visitors (the audit server): a link or a form to one, such as the
	// form to subscribe, goes to the live site at the public address of the site (see Env.SubscribeTo).
	VisitorsElsewhere bool

	texts   fileTexts   // the text of the files the search read (see documents_files.go)
	catalog pageCatalog // the pages of the releases the queries asked for (see query.go)
}

// New creates a renderer with the built-in handlers; variants may be nil (no image variants).
func New(themes *theme.Manager, mp *media.Policy, variants *media.Variants) *Renderer {
	if mp == nil {
		mp = media.NewPolicy(nil)
	}
	return &Renderer{
		Themes:   themes,
		media:    mp,
		variants: variants,
		MaxDepth: 4,
		handlers: []Handler{
			RedirectHandler{}, SearchHandler{}, APIHandler{}, TemplateHandler{}, ICalHandler{}, FeedHandler{},
		},
	}
}

// Register adds a handler of its own with the highest priority.
func (r *Renderer) Register(h Handler) { r.handlers = append([]Handler{h}, r.handlers...) }

// Lookup returns the first handler that matches the view of the model, or nil.
func (r *Renderer) Lookup(env *Env, view string, pageModel *model.Model) Handler {
	for _, h := range r.handlers {
		if h.Match(env, view, pageModel) {
			return h
		}
	}
	return nil
}

// NewEnv resolves the theme of the site. In strict mode (editorial) a
// broken theme is an error, otherwise it falls back to the built-in theme.
func (r *Renderer) NewEnv(ctx context.Context, src resource.Driver, contentSite *site.Site) (*Env, error) {
	res, err := r.Themes.Resolve(ctx, src, contentSite)
	if err != nil {
		return nil, err
	}
	env := &Env{
		Ctx:        ctx,
		Source:     src,
		Site:       contentSite,
		Theme:      res.Theme,
		Extensions: res.Extensions,
		Settings:   res.Settings,
		resolved:   res,
		r:          r,
		vol:        &volatility{},
		listPage:   new(int),
		listPages:  new(int),
		listFilter: new(EventFilter),
		mediaMemo:  &mediaMemo{},
		Lang:       contentSite.Language(),
		tr:         &translationState{},
		search:     &searchState{},
		viewer:     &viewerState{},
		subscribe:  &subscribeState{},
		form:       &formState{},
		plugins:    &pluginState{},
		once:       map[string]bool{},
	}
	if lp, ok := src.(resource.LinkParams); ok {
		env.linkQuery = lp.LinkQuery()
	}
	env.Settings = env.settingsIn(env.Lang)
	return env, nil
}

// TemplateData is the data object for templates.
type TemplateData struct {
	Model    *model.Model
	Env      *Env
	Site     *site.Site
	View     string
	Theme    *theme.Manifest // metadata of the theme
	Config   map[string]any  // fixed configuration of the theme (theme.yaml: config)
	Settings map[string]any  // settings of this site (defaults + _site.yaml)
	Content  template.HTML   // only in the layout: the rendered view
}

// TemplateHandler renders with the Go templates of the theme. For the view
// "full" the layout of the theme is wrapped around it, if there is one.
type TemplateHandler struct{}

// Name names the handler in logs.
func (TemplateHandler) Name() string { return "template" }

// Match takes a view other than "api" for which the theme or an extension has a template.
func (TemplateHandler) Match(env *Env, view string, pageModel *model.Model) bool {
	return view != "api" && theme.View(env.Theme, env.Extensions, pageModel.Type, view) != nil
}

// Handle renders the model with the template of the view.
func (TemplateHandler) Handle(env *Env, view string, pageModel *model.Model) (*Output, error) {
	tmpl := theme.View(env.Theme, env.Extensions, pageModel.Type, view)
	if tmpl == nil {
		return nil, fmt.Errorf("no template for %s/%s in theme %s", pageModel.Type, view, env.Theme.Name)
	}
	data := TemplateData{
		Model: pageModel, Env: env, Site: env.Site, View: view,
		Theme: env.Theme.Manifest, Config: env.Theme.Manifest.Config, Settings: env.Settings,
	}
	var buf bytes.Buffer
	env.fieldsShown = false
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("render %s (%s, theme %s): %w", pageModel.Path, view, env.Theme.Name, err)
	}
	if view == "full" {
		buf.WriteString(env.addedAfter(pageModel))
	}
	if layout := env.Theme.Layout(); layout != nil && view == "full" {
		data.Content = template.HTML(buf.String()) //nolint:gosec // G203: comes from html/template, already escaped
		buf.Reset()
		if err := layout.Execute(&buf, data); err != nil {
			return nil, fmt.Errorf("render layout (theme %s): %w", env.Theme.Name, err)
		}
	}
	out := &Output{Status: 200, ContentType: "text/html; charset=utf-8", Body: env.resolveTextLinks(buf.Bytes())}
	// Search engines list the page itself, never a teaser or a card of it (?view=card), nor a page that asks to be left
	// out; it says so in the header, whatever its theme writes in its head.
	if view != "full" || NoIndex(pageModel) {
		out.Headers = map[string]string{"X-Robots-Tag": "noindex"}
	}
	return out, nil
}
