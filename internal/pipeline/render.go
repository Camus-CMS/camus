package pipeline

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/telemetry"
)

// ---- Phase 6: Render --------------------------------------------------------

// Render produces what the dispatcher sends: a model rendered through the view and handler that fit it, the HTML a
// release keeps of it (see Kept), or the content of a theme file. It knows nothing about the cache; the Cache phase in
// front of it decides whether it runs.
type Render struct {
	Renderer *render.Renderer
	// Drafts holds the editors' drafts of pages (editorial server only; nil elsewhere): an editor sees their own.
	Drafts draft.Source
	// Saves are the states the pages were saved in (editorial server only, where the audit keeps them; nil elsewhere):
	// an editor sees a page as it was saved with ?camus-state= (see Context.State).
	Saves Saves
	// Tags names in the output what its render read (live servers with live.cache_tags; nil elsewhere).
	Tags *CacheTags
	// Kept says to whom a page is sent as the release keeps its HTML (see publish/html.go), where the release holds a
	// version of it at the time of the request: the full view, asked for without a search. KeptNobody renders every
	// page.
	Kept Kept
}

// Saves returns the content a page was saved with (see journal.Saves): resource.ErrNotFound where it was not saved so,
// or its content is not kept.
type Saves interface {
	Read(ctx context.Context, resourcePath, sum string) ([]byte, error)
}

// Kept says to whom Render sends the HTML a release keeps of a page (Render.Kept).
type Kept int

// To whom Render sends the HTML a release keeps of a page.
const (
	KeptNobody    Kept = iota // it renders every page (the editorial server)
	KeptAnonymous             // to visitors who have not signed in, for whom it was rendered (the live servers)
	KeptEverybody             // to whoever asks: what visitors got (the audit server)
)

// HTMLSource is a source that keeps the HTML of its pages as visitors who have not signed in get them (a release, see
// publish.ReleaseDriver.HTML). resource.ErrNotFound: none that holds at the time.
type HTMLSource interface {
	HTML(ctx context.Context, siteName, resourcePath string, page int, at time.Time) (*render.KeptHTML, error)
	HTMLReads(ctx context.Context, siteName, resourcePath string) (*cachetag.Reads, error)
}

// The headers of a page sent as the release keeps its HTML: the version that holds (its times, as the release names
// it), and the SHA-256 of its bytes, its blob in the release.
const (
	HeaderHTML       = "X-Camus-HTML"
	HeaderHTMLSHA256 = "X-Camus-HTML-SHA256"
)

// Name names the phase in logs.
func (*Render) Name() string { return "render" }

// Wrap renders before the phases after it, and measures how long that took (camus.render.duration).
func (rn *Render) Wrap(next Handler) Handler {
	return pass(func(reqCtx *Context) error {
		began := time.Now()
		reads, restore := rn.Tags.record(reqCtx)
		err := rn.Run(reqCtx)
		restore()
		if err != nil {
			return err
		}
		rn.Tags.tag(reqCtx, reads)
		if reqCtx.Kind != KindAsset { // a theme file is only read
			took := time.Since(began)
			telemetry.From(reqCtx.R.Context()).Render += took
			renderDuration.Record(reqCtx.R.Context(), took.Seconds(), metric.WithAttributes(
				attribute.String("camus.kind", reqCtx.kindName()), attribute.String("camus.site", reqCtx.Site.Name),
			))
		}
		return nil
	}, next)
}

// Run sets reqCtx.Out: the content of a theme asset, a file the site makes from its pages, or the model rendered in its
// view (with the editor's draft, if there is one).
func (rn *Render) Run(reqCtx *Context) error {
	switch reqCtx.Kind {
	case KindSiteFile:
		return rn.siteFile(reqCtx)
	case KindAsset:
		return asset(reqCtx)
	case KindNotFound:
		return rn.notFound(reqCtx)
	case KindQuery:
		return rn.query(reqCtx)
	}
	if out, err := rn.kept(reqCtx); out != nil || err != nil {
		reqCtx.Out = out
		return err
	}
	ctx := reqCtx.R.Context()
	loaded, err := reqCtx.Source.Get(ctx, reqCtx.ResourcePath)
	if errors.Is(err, resource.ErrNotFound) {
		return Errorf(http.StatusNotFound, "not found")
	}
	if err != nil {
		return err
	}
	// Editing is only offered to editors and only for the full view of a page, as it is.
	offer := reqCtx.EditAvail && reqCtx.View == "full" && reqCtx.Principal.Has("editor") && reqCtx.State == ""
	withDrafts := rn.showsDrafts(reqCtx)
	info := render.EditInfo{
		Path: reqCtx.ResourcePath, Site: reqCtx.Site.Name, Version: loaded.Version, Active: reqCtx.Edit,
	}
	// a page the people of its part or of its site keep them from changing is shown without editing, with a note
	info.Locked = offer && !reqCtx.Site.Changes(reqCtx.Principal, reqCtx.ResourcePath)
	// where the site has hidden parts they do not see, a note says that the page leaves them out
	info.Partial = reqCtx.Principal != nil && reqCtx.Site.HidesFrom(reqCtx.Principal)
	data := loaded.Data
	if reqCtx.State != "" {
		if data, err = rn.saved(reqCtx); err != nil {
			return err
		}
	}
	if withDrafts && offer {
		info.Undo, info.Redo = rn.stepsOf(reqCtx)
	}
	if withDrafts {
		if d := rn.draftOf(reqCtx); d != nil {
			info.Draft, info.Stale = true, d.Base != loaded.Version
			if reqCtx.ShowSaved {
				info.Saved = true
			} else {
				data, info.Version = []byte(d.Data), d.Version()
			}
		}
	}
	pageModel, err := model.Parse(loaded.Path, data)
	if err != nil {
		return err
	}
	if reqCtx.View == "full" && render.Gone(pageModel) {
		// a redirect that says what was there is gone: the not-found page answers, with 410
		reqCtx.gone = true
		return Errorf(http.StatusGone, "gone")
	}
	info.Type, info.Title = pageModel.Type, pageModel.Title
	info.Publishes = offer && reqCtx.Site.Publishes(reqCtx.Principal)
	env, err := rn.Renderer.NewEnv(ctx, reqCtx.Source, reqCtx.Site)
	if err != nil {
		return Errorf(http.StatusInternalServerError, "theme error: %v", err)
	}
	if withDrafts && !reqCtx.ShowSaved {
		// Their drafts of other pages too: the navigation, the teasers of the pages in a list. The theme and the
		// settings of the site were read from the saved state above.
		env.Source = &draft.Overlay{Driver: reqCtx.Source, Drafts: rn.Drafts, User: reqCtx.Principal.User}
	}
	if err := setTranslations(reqCtx, env); err != nil {
		return err
	}
	pageModel = env.SetPage(pageModel)
	env.Edit = offer && reqCtx.Edit && !info.Saved && !info.Locked // the saved page beside a draft is only to look at
	if reqCtx.View == "full" && marksFields(reqCtx) {
		env.MarkFields()
	}
	env.SetRequest(reqCtx.Now, reqCtx.Path, reqCtx.Page)
	env.SetBelow(reqCtx.below)
	env.SetLinkBase(reqCtx.LinkBase)
	setHost(reqCtx, env)
	env.SetSearch(searchRequest(reqCtx))
	env.SetEventFilter(render.ParseEventFilter(reqCtx.R.URL.Query()))
	env.SetViewer(viewer(reqCtx))
	env.SetUnseen(reqCtx.unseen)
	env.SetOffline(offlineOf(reqCtx))
	env.SetFormRequest(reqCtx.R)
	h := rn.Renderer.Lookup(env, reqCtx.View, pageModel)
	if h == nil {
		return Errorf(http.StatusNotFound, "view %q not available for type %q", reqCtx.View, pageModel.Type)
	}
	out, err := h.Handle(env, reqCtx.View, pageModel)
	if err != nil {
		return err
	}
	out.Private = env.Private()
	if status, alone := env.ForRequest(); alone { // the form of a page for visitors, or what became of it
		out.Private, out.Alone = true, true
		if status != 0 && out.Status == http.StatusOK {
			out.Status = status
		}
		// the links of the e-mails carry a key in the address, which no link of the page may give away: the links name
		// the site alone, which still tells the visitor statistics that a visitor went on from a page of it
		out.Headers = maps.Clone(out.Headers)
		if out.Headers == nil {
			out.Headers = map[string]string{}
		}
		out.Headers["Referrer-Policy"] = "strict-origin"
	}
	if last := env.LastPage(); reqCtx.Page > last && out.Status == http.StatusOK && !forItself(reqCtx) {
		out = toLastPage(reqCtx, last)
	}
	if offer && out.Status == http.StatusOK && strings.HasPrefix(out.ContentType, "text/html") {
		out.Body = render.InjectEditor(out.Body, info)
	}
	if g := GrantFrom(ctx); g != nil && strings.HasPrefix(out.ContentType, "text/html") {
		out.Body = g.Mark(out.Body) // the band of a preview link (see Grant)
	}
	if vu := env.ValidUntil(); !vu.IsZero() {
		out.ValidUntil = vu.Unix() // rounded down: better to render a second too early than too late
	}
	if publicPath, ok := reqCtx.Site.PublicPath(reqCtx.ResourcePath); ok && reqCtx.takesOffline() {
		validUntil(out, reqCtx.OfflineAt(publicPath)) // the page itself goes off the net then, in every view
	}
	reqCtx.Out = out
	return nil
}

// offlineOf tells a render from when the pages are off the net (see render.Env.SetOffline): where the pipeline takes
// them off at their time, the live and the audit server; nil on the editorial server, whose editors see every page.
func offlineOf(reqCtx *Context) func(publicPath string) time.Time {
	if !reqCtx.takesOffline() {
		return nil
	}
	return reqCtx.OfflineAt
}

// validUntil lets an output be valid until at at the latest (zero: no such limit).
func validUntil(out *render.Output, at time.Time) {
	if !at.IsZero() && (out.ValidUntil == 0 || at.Unix() < out.ValidUntil) {
		out.ValidUntil = at.Unix()
	}
}

// kept is the page as the release keeps its HTML (see Render.Kept): nil where the request is not one it was rendered
// for, or the release keeps no version that holds at the time of the request; the page is rendered then. It names what
// the renders of the page read in the cache tags of the response (see CacheTags).
func (rn *Render) kept(reqCtx *Context) (*render.Output, error) {
	source, ok := reqCtx.Source.(HTMLSource)
	method := reqCtx.R.Method
	if !ok || rn.Kept == KeptNobody || rn.Kept == KeptAnonymous && reqCtx.Principal != nil ||
		reqCtx.View != "full" || method != http.MethodGet && method != http.MethodHead || forItself(reqCtx) {
		return nil, nil
	}
	if reqCtx.Site.HasLanguageHosts() && !reqCtx.LanguageHosts {
		return nil, nil // its links lead to the hosts of the languages, where here the folders count (the audit server)
	}
	if rn.switchedOff(reqCtx) {
		return nil, nil // the release keeps the HTML of the site with what its catalog switched off since
	}
	ctx := reqCtx.R.Context()
	kept, err := source.HTML(ctx, reqCtx.Site.Name, reqCtx.ResourcePath, reqCtx.Page, reqCtx.Now)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &render.Output{
		Status: http.StatusOK, ContentType: "text/html; charset=utf-8", Body: kept.Body,
		Headers: map[string]string{HeaderHTML: kept.Name(), HeaderHTMLSHA256: kept.Hash},
	}
	if !kept.Until.IsZero() {
		out.ValidUntil = kept.Until.Unix()
	}
	if rn.Tags != nil {
		if reads, err := source.HTMLReads(ctx, reqCtx.Site.Name, reqCtx.ResourcePath); err == nil {
			cachetag.ReadsOf(reqCtx.Source).Add(reads)
		}
	}
	return out, nil
}

// switchedOff says whether the site of the request is served without a package its catalog switched off (see
// theme.Switch), which the HTML the release keeps was rendered with; a site whose theme cannot be resolved counts as
// one, so that the render says why.
func (rn *Render) switchedOff(reqCtx *Context) bool {
	themes := rn.Renderer.Themes
	if themes == nil || themes.Switch == nil || themes.Switch.Generation() == "" {
		return false
	}
	resolved, err := themes.Resolve(reqCtx.R.Context(), reqCtx.Source, reqCtx.Site)
	return err != nil || len(resolved.SwitchedOff) > 0
}

// toLastPage is the answer to a request whose ?page= lies beyond the last page of the lists the page shows: a redirect
// there, or to the page without ?page= if it shows no list of more than one page. The page number is part of the cache
// key, so without it every made-up number would keep a copy of the page; the redirect is small. It is a 302, since a
// list may grow, and it lives as long as the page would (Output.ValidUntil): an event that ends may take a page away.
// The address holds only what the cache key holds too (the link base, the path with the ending of its view, a view
// chosen otherwise, the link parameters of the source), since the cache hands the redirect to every request of the key.
func toLastPage(reqCtx *Context, last int) *render.Output {
	query := url.Values{}
	if lp, ok := reqCtx.Source.(resource.LinkParams); ok {
		query, _ = url.ParseQuery(lp.LinkQuery())
	}
	if reqCtx.ViewHint == "" && reqCtx.View != "full" {
		query.Set("view", reqCtx.View)
	}
	if last > 1 {
		query.Set("page", strconv.Itoa(last))
	}
	target := url.URL{Path: reqCtx.LinkBase + reqCtx.R.URL.Path, RawQuery: query.Encode()}
	return &render.Output{
		Status: http.StatusFound, ContentType: "text/plain; charset=utf-8",
		Headers: map[string]string{"Location": target.String()},
	}
}

// forItself says whether the request asks a page for something of its own: a search (?q=), whose results depend on who
// asks, or a filter of its events (?place=, ?from=, ?to=, see render.EventFilter), of which visitors can type in any.
// Its answer is made for it alone: the cache does not keep it (see Cache), the HTML of the release is not it, and a
// page beyond the last one of its list shows none.
func forItself(reqCtx *Context) bool {
	query := reqCtx.R.URL.Query()
	return query.Has("q") || slices.ContainsFunc(render.EventFilterParams, query.Has)
}

// searchRequest is what the request asks the search for (see render.SearchRequest): the query, how many suggestions,
// and the pages the one who asks may see, as the phases would show them; the saved pages, never the drafts.
func searchRequest(reqCtx *Context) render.SearchRequest {
	query := reqCtx.R.URL.Query()
	limit, _ := strconv.Atoi(query.Get("limit"))
	return render.SearchRequest{
		Query: strings.TrimSpace(query.Get("q")), Limit: limit, Source: reqCtx.Source,
		Shows: func(publicPath, resourcePath string) bool {
			return reqCtx.Shows(reqCtx.Principal, publicPath, resourcePath)
		},
	}
}

// viewer is whom the lists of a render are for (see render.Env.SetViewer): the one who asks, as the gates would show
// them a page. Only a public page is compared with what a visitor who has not signed in may see: one that is not is
// private anyway (see Dispatcher), and on the editorial server that would cost a look at every file of the site.
func viewer(reqCtx *Context) (shows, anonymous func(publicPath, resourcePath string) bool) {
	if reqCtx.Principal == nil {
		return reqCtx.Visible, nil
	}
	shows = func(publicPath, resourcePath string) bool {
		return reqCtx.Shows(reqCtx.Principal, publicPath, resourcePath)
	}
	if reqCtx.Public {
		anonymous = reqCtx.Visible
	}
	return shows, anonymous
}

// showsDrafts says whether a page is rendered with the editor's drafts: in its real view (with and without editing) and
// in the preview of the form editor, which asks for them; not when the editor asked for the saved page, to compare it
// (Run decides that for the page itself), nor for a state it was saved in.
func (rn *Render) showsDrafts(reqCtx *Context) bool {
	return reqCtx.View == "full" && reqCtx.Principal.Has("editor") && (reqCtx.EditAvail || reqCtx.ShowDraft) &&
		rn.Drafts != nil && reqCtx.Principal.User != "" && reqCtx.State == ""
}

// marksFields says whether a page is rendered with the marks of its fields and content elements for the form editor
// beside its preview, which asks for them (Context.Marks): for an editor, and not for a state it was saved in, which
// the form does not show.
func marksFields(reqCtx *Context) bool {
	return reqCtx.Marks && reqCtx.Principal.Has("editor") && reqCtx.State == ""
}

// saved returns the content the page was saved with that an editor asked for (Context.State), among the other pages as
// they are.
func (rn *Render) saved(reqCtx *Context) ([]byte, error) {
	if rn.Saves == nil || !reqCtx.Principal.Has("editor") {
		return nil, Errorf(http.StatusNotFound, "no saved states")
	}
	data, err := rn.Saves.Read(reqCtx.R.Context(), reqCtx.ResourcePath, reqCtx.State)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, Errorf(http.StatusNotFound, "the page was not saved so, or its content is not kept")
	}
	return data, err
}

// notFound renders the page of the site for an address it does not have (see render.NotFoundFile): its own, or the
// editor's draft of it, or else the built-in one, in the full view of its type with the layout, with the status 404.
// Templates see Env.NotFound. The page is the same for every missing address (it is cached once per release, not once
// per address, which anybody could make up without end), so its templates see its own path, never the one asked for.
// A not-found page that is no page (a redirect, say) is an error: the address stays missing, and the plain 404
// follows.
func (rn *Render) notFound(reqCtx *Context) error {
	ctx := reqCtx.R.Context()
	withDrafts := rn.showsDrafts(reqCtx)
	var data []byte
	loaded, err := reqCtx.Source.Get(ctx, reqCtx.ResourcePath)
	switch {
	case err == nil:
		data = loaded.Data
	case !errors.Is(err, resource.ErrNotFound):
		return err
	}
	if withDrafts {
		if d := rn.draftOf(reqCtx); d != nil {
			data = []byte(d.Data)
		}
	}
	pageModel := render.NotFoundPage(langpack.For(ctx, reqCtx.Source), reqCtx.Site, reqCtx.ResourcePath)
	if data != nil {
		if pageModel, err = model.Parse(reqCtx.ResourcePath, data); err != nil {
			return err
		}
	}
	env, err := rn.Renderer.NewEnv(ctx, reqCtx.Source, reqCtx.Site)
	if err != nil {
		return fmt.Errorf("theme: %w", err)
	}
	if withDrafts {
		env.Source = &draft.Overlay{Driver: reqCtx.Source, Drafts: rn.Drafts, User: reqCtx.Principal.User}
	}
	if err := setTranslations(reqCtx, env); err != nil {
		return err
	}
	pageModel = env.SetPage(pageModel)
	env.SetSearch(render.SearchRequest{Source: reqCtx.Source}) // the form of the search, never what it finds
	env.SetViewer(viewer(reqCtx))
	env.SetUnseen(reqCtx.unseen)
	env.SetOffline(offlineOf(reqCtx))
	env.NotFound = true
	if marksFields(reqCtx) {
		env.MarkFields()
	}
	publicPath, _ := reqCtx.Site.PublicPath(reqCtx.ResourcePath)
	env.SetRequest(reqCtx.Now, publicPath, 1)
	env.SetLinkBase(reqCtx.LinkBase)
	setHost(reqCtx, env)
	h := rn.Renderer.Lookup(env, "full", pageModel)
	if h == nil {
		return fmt.Errorf("no view for the not-found page of type %q", pageModel.Type)
	}
	out, err := h.Handle(env, "full", pageModel)
	if err != nil {
		return err
	}
	if out.Status != http.StatusOK || !strings.HasPrefix(out.ContentType, "text/html") {
		return fmt.Errorf("%s is no page (%d %s)", reqCtx.ResourcePath, out.Status, out.ContentType)
	}
	out.Status = http.StatusNotFound
	if vu := env.ValidUntil(); !vu.IsZero() {
		out.ValidUntil = vu.Unix()
	}
	reqCtx.Out = out
	return nil
}

// setHost lets a render write the addresses on the hosts of the languages where they count (see
// Context.LanguageHosts and render.Env.SetHost): for the hosts the request came to, those of the further language of
// Context.HostLanguage or those of the site. Elsewhere its links keep the folders.
func setHost(reqCtx *Context, env *render.Env) {
	if reqCtx.LanguageHosts {
		env.SetHost(reqCtx.Site.HostLanguage(reqCtx.HostLanguage))
	}
}

// siteFile makes the robots.txt or the sitemap of the site (see render.Env.SiteFile); the sitemap lists the pages the
// gates show to anonymous visitors.
func (rn *Render) siteFile(reqCtx *Context) error {
	env, err := rn.Renderer.NewEnv(reqCtx.R.Context(), reqCtx.Source, reqCtx.Site)
	if err != nil {
		return Errorf(http.StatusInternalServerError, "theme error: %v", err)
	}
	if err := setTranslations(reqCtx, env); err != nil {
		return err
	}
	env.SetUnseen(reqCtx.unseen)
	setHost(reqCtx, env)
	out, err := env.SiteFile(reqCtx.View, reqCtx.Visible)
	switch {
	case errors.Is(err, resource.ErrNotFound):
		return Errorf(http.StatusNotFound, "not found")
	case err != nil:
		return err
	}
	if reqCtx.takesOffline() { // the sitemap loses a page when it goes off the net
		if index, err := reqCtx.Access(); err == nil {
			validUntil(out, index.NextOffline(reqCtx.Now))
		}
	}
	reqCtx.Out = out
	return nil
}

// setTranslations gives the render the index of the versions of the pages that the request has read (see
// Context.Translations).
func setTranslations(reqCtx *Context, env *render.Env) error {
	index, err := reqCtx.Translations()
	if err != nil {
		return err
	}
	env.SetTranslations(index)
	return nil
}

// asset reads a theme file as it is.
func asset(reqCtx *Context) error {
	loaded, err := reqCtx.Theme.Theme.Asset(reqCtx.R.Context(), reqCtx.Source, reqCtx.AssetPath)
	if errors.Is(err, resource.ErrNotFound) {
		return Errorf(http.StatusNotFound, "not found")
	}
	if err != nil {
		return err
	}
	reqCtx.Out = &render.Output{
		Status: http.StatusOK, ContentType: media.ContentType(reqCtx.AssetPath), Body: loaded.Data,
	}
	return nil
}

// draftOf returns the draft the signed-in editor keeps of the page, or nil.
// stepsOf: how many changes of the editor's draft of the page can be undone and done again (see draft.Steps).
func (rn *Render) stepsOf(reqCtx *Context) (int, int) {
	store, ok := rn.Drafts.(interface {
		StepsOf(ctx context.Context, user, resourcePath string) (*draft.Steps, error)
	})
	if !ok {
		return 0, 0
	}
	steps, err := store.StepsOf(reqCtx.R.Context(), reqCtx.Principal.User, reqCtx.ResourcePath)
	if err != nil {
		return 0, 0
	}
	return len(steps.Undo), len(steps.Redo)
}

func (rn *Render) draftOf(reqCtx *Context) *draft.Draft {
	own, err := rn.Drafts.Get(reqCtx.R.Context(), reqCtx.Principal.User, reqCtx.ResourcePath)
	if err != nil {
		reqCtx.Log.WarnContext(reqCtx.R.Context(), "read draft", "path", reqCtx.ResourcePath,
			"user", reqCtx.Principal.User, "err", err)
		return nil
	}
	return own
}
