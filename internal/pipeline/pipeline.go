// Package pipeline passes a request through fixed phases:
//
//	Authz → Path-Translation → Request-Blocker → Dispatcher → Cache → Render
//
// Before that, the site (Host or X-Forwarded-Host) and the source (the live release, the editorial VFS or an audit
// release) are determined. Each phase wraps the phases after it like a middleware: it can act before and after them,
// or answer the request itself without passing it on. The dispatcher sends what Cache or Render produced.
package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/telemetry"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/translation"
)

// HTTPError aborts the pipeline with an HTTP status.
type HTTPError struct {
	Status int
	Msg    string
	Header http.Header
}

func (e *HTTPError) Error() string { return fmt.Sprintf("%d %s", e.Status, e.Msg) }

// Errorf creates an HTTPError with the status and a formatted message.
func Errorf(status int, format string, a ...any) *HTTPError {
	return &HTTPError{Status: status, Msg: fmt.Sprintf(format, a...)}
}

// Context is passed from phase to phase and enriched on the way.
type Context struct {
	W   http.ResponseWriter
	R   *http.Request
	Log *slog.Logger

	Site   *site.Site
	Source resource.Driver
	// LinkBase is the prefix of every link the page generates (see WithLinkBase); usually empty.
	LinkBase string
	// LanguageHosts: the hosts of the languages that have their own count (see Engine.LanguageHosts); HostLanguage is
	// then the further language whose hosts the request came to: Path is the path of the site the request asks for
	// there, in the folder of the language (/en/about for /about), or a file the hosts share. Empty for a host of the
	// site.
	LanguageHosts bool
	HostLanguage  string

	Principal *authz.Principal
	Public    bool // the path is allowed for anonymous users (controls Cache-Control)
	// Direct editing (editorial server only, see Engine.EditMode): EditAvail = pages are delivered with the editing bar
	// for editors, Edit = the fields are editable right now. ShowSaved: the editor asked for the saved page instead of
	// their draft of it (?camus-draft=off, to compare); ShowDraft: the plain preview of the form editor asked for the
	// editor's drafts (?camus-draft=on); Marks: it asked for the marks of the fields and content elements, by which the
	// form follows the preview and finds what is clicked in it (?camus-marks=on, see render.Env.MarkFields). See
	// Render.
	EditAvail, Edit, ShowSaved, ShowDraft, Marks bool
	// State: the editor asked for the page as it was saved with the content of this SHA-256 (?camus-state=, the history
	// of a page shows it beside another state), not as it is (see Render.Saves).
	State string

	Path         string // cleaned public path
	ViewHint     string // e.g. "api" for a .json extension
	ContentPath  string // path without the extension
	ResourcePath string // resolved resource path (model file or asset file)

	// Kind distinguishes models (the default) from theme assets (/assets/…) and media.
	Kind      Kind
	Theme     *theme.Resolved // only for assets
	AssetPath string          // only for assets: path relative to assets/

	// View and Page: what the dispatcher asks Render for (models only); the cache key contains both.
	View string
	Page int
	// variant: the dispatcher answered with an image variant of the media file (see telemetry.KindVariant).
	variant bool
	// Now is the time the request is answered at; Render, Cache and the caching headers use the same one.
	Now time.Time
	// Out is what Render (or the cache) produced for the dispatcher to send. Media files are streamed without it.
	Out *render.Output

	gates []Gate // see Visible
	// gone: the page of the request is off the net (see Offline), or a redirect says it is gone (status 410, see
	// Render); the not-found page that answers it says 410 Gone, and the statistics do not count it as not found.
	gone bool
	// below: the rest of the address after that of a redirect above it that sends on every address below it too (see
	// Translate.below), which goes after its target; "" for any other request.
	below string
	// sight: the hidden parts of the site the one who asks sees, where it has any (see Sight); the cache key holds it.
	// unseen says which pages and files lie in those they do not see (nil: none), for the renders (see
	// render.Env.SetUnseen).
	sight        string
	unseen       func(resourcePath string) bool
	visits       Visits   // the statistics, which may put their script into a page (see Visits.Script)
	comments     Comments // the comments of the visitors, put into the pages that show them
	translations *translation.Cache
	index        *translation.Index // see Translations
	indexErr     error
	indexRead    bool
	accessCache  *access.Cache
	access       *access.Index // see Access
	accessErr    error
	accessRead   bool
}

// Access is the index of who may see the pages and files of the site (see package access), read once for the request.
func (c *Context) Access() (*access.Index, error) {
	if !c.accessRead {
		c.access, c.accessErr = c.accessCache.Index(c.R.Context(), c.Source, c.Site)
		c.accessRead = true
	}
	return c.access, c.accessErr
}

// Translations is the index of the versions of the pages of the site in its languages (see package translation), read
// once for the request; nil for a site with one language.
func (c *Context) Translations() (*translation.Index, error) {
	if !c.indexRead {
		c.index, c.indexErr = c.translations.Index(c.R.Context(), c.Source, c.Site)
		c.indexRead = true
	}
	return c.index, c.indexErr
}

// Kind is what a request asks for: a model, a theme asset, a media file or a file the site generates.
type Kind int

// The kinds of request.
const (
	KindModel Kind = iota
	KindAsset
	KindMedia    // file from the site root (image, video, PDF …)
	KindSiteFile // a file made from the pages of the site: /robots.txt, /sitemap.xml (see Translate)
	KindNotFound // the page of the site for an address it does not have (see Engine.NotFound)
	KindQuery    // the query of the pages of the site (see Engine.Query)
)

// Handler runs the rest of the pipeline.
type Handler func(reqCtx *Context) error

// Phase wraps the phases after it (next) like a middleware: it can act before and after them, or answer the request
// itself without calling next. A phase that only checks or enriches the request builds its Wrap with pass.
type Phase interface {
	Name() string
	Wrap(next Handler) Handler
}

// pass is the Wrap of a phase that only checks or enriches the request: run it, then the rest of the pipeline.
func pass(run func(reqCtx *Context) error, next Handler) Handler {
	return func(reqCtx *Context) error {
		if err := run(reqCtx); err != nil {
			return err
		}
		return next(reqCtx)
	}
}

// SourceProvider returns what a request is served from: the files and the sites defined in them (the site store, see
// package site). Both come from the same state, so a request never sees the sites of one release with the files of
// another, even if a new release is activated in parallel.
type SourceProvider interface {
	For(r *http.Request) (resource.Driver, *site.Registry, error)
}

// StaticSource serves one driver (the working tree of the editorial server) with the sites a provider has right now.
type StaticSource struct {
	D     resource.Driver
	Sites site.Provider
}

// For returns the driver and the current sites, whatever the request.
func (s StaticSource) For(*http.Request) (resource.Driver, *site.Registry, error) {
	return s.D, s.Sites.Registry(), nil
}

type siteKey struct{}

// WithSite determines which site serves a request (instead of determining it from the host).
func WithSite(ctx context.Context, contentSite *site.Site) context.Context {
	return context.WithValue(ctx, siteKey{}, contentSite)
}

// SiteFrom returns the site set with WithSite (or nil).
func SiteFrom(ctx context.Context) *site.Site {
	contentSite, _ := ctx.Value(siteKey{}).(*site.Site)
	return contentSite
}

type siteNameKey struct{}

// WithSiteName determines the site of a request by its name among the sites the source defines (the preview of a
// release: the site as that release defines it, which may differ from the site of that name today).
func WithSiteName(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, siteNameKey{}, name)
}

type linkBaseKey struct{}

// WithLinkBase serves a request under a path prefix (the preview in the editorial UI: /_camus/preview/<site>): every
// link the page generates starts with it, so that its theme files, its media and the pages it links to are requested
// under the same prefix as well, and therefore from the same site, whatever site the host stands for.
func WithLinkBase(ctx context.Context, base string) context.Context {
	return context.WithValue(ctx, linkBaseKey{}, base)
}

func linkBaseFrom(ctx context.Context) string {
	base, _ := ctx.Value(linkBaseKey{}).(string)
	return base
}

// Engine answers HTTP requests: it determines site and source and passes the request through its phases.
type Engine struct {
	// SiteOverride may replace the site determined from the host (the preview in the editorial UI).
	// hostMatched: the host was explicitly assigned to a site (not just the default site).
	SiteOverride func(r *http.Request, hostMatched bool) *site.Site
	// EditMode says for a request whether direct editing is offered and whether it is switched on right now
	// (only set on the editorial server; it never exists live).
	EditMode func(r *http.Request) (available, active bool)

	// ServeDisabled: answer for a disabled site as well (the editorial server, which shows a site that is off the net
	// to its editors).
	ServeDisabled bool
	// CanonicalHost sends a request for any other host of a site to the host of its base_url (the live server): a site
	// is found under one address only, which search engines need (see toBaseHost).
	CanonicalHost bool
	// LanguageHosts: the hosts of the languages that have their own count (see site.Site.LanguageHosts; the live
	// server): a request on them asks for the folder of the language, and the pages link to the addresses on them.
	// Without it (the editorial and the audit server) they are hosts of the site like the others, and every address
	// keeps the folders, in the preview as in direct editing.
	LanguageHosts bool
	// UI is the address of the editorial UI (the editorial server): the root of an address that no site names leads
	// there when no site answers it, rather than to "unknown site". With RootIsUI it leads there even when a site
	// would (the default site, the site of the last preview), so that the server's own address (localhost) opens the
	// UI. Every other path of such an address is answered as before. Empty: the root is answered like any other path.
	UI       string
	RootIsUI bool
	// NotFound are the phases that make the page a site shows a browser for an address it does not have (Dispatcher,
	// Cache, Render; the same ones as in Phases): a request for KindNotFound runs through them when the pipeline
	// answers 404. Without them a 404 is plain text.
	NotFound []Phase

	Sources SourceProvider
	Phases  []Phase
	Log     *slog.Logger
	// Translations keeps the index of the versions of the pages of each site in its languages (see
	// Context.Translations); nil reads it for every request that needs it.
	Translations *translation.Cache
	// Access keeps the index of who may see the pages and files of each site (see Context.Access); nil reads it for
	// every request that needs it.
	Access *access.Cache
	// Now returns the time of day (default time.Now); tests fix it.
	Now func() time.Time
	// Visits counts the pages a GET got in their full view, the files of the sites it got whole, and the addresses
	// for which it got the not-found page of the site (the live server, see package analytics); nil counts nothing.
	Visits Visits
	// Comments puts the comments of the visitors into the pages whose block of the comments keeps a place for them
	// (the live server, see render.Env.Comments); nil leaves the place empty.
	Comments Comments

	once     sync.Once
	chain    Handler
	notFound Handler // see NotFound; nil without it
	gates    []Gate
}

// Gate is a phase that refuses some pages to some visitors (Authz with the settings of access, Blocker with its
// patterns). Shows says whether it would show a page of the site of reqCtx to who (nil: an anonymous visitor): the
// sitemap lists only the pages that every gate shows to anonymous visitors, a search finds only those it shows to who
// searches.
type Gate interface {
	Shows(reqCtx *Context, who *authz.Principal, publicPath, resourcePath string) bool
}

// Visible says whether the phases would show a page to anonymous visitors (see Gate).
func (c *Context) Visible(publicPath, resourcePath string) bool {
	return c.Shows(nil, publicPath, resourcePath)
}

// Shows says whether the phases would show a page to who (nil: an anonymous visitor; see Gate). A translation is shown
// only where its original would be (see translation.Index.Address).
func (c *Context) Shows(who *authz.Principal, publicPath, resourcePath string) bool {
	index, err := c.Translations()
	if err != nil {
		return false
	}
	address := index.Address(publicPath)
	for _, g := range c.gates {
		if !g.Shows(c, who, publicPath, resourcePath) ||
			address != publicPath && !g.Shows(c, who, address, resourcePath) {
			return false
		}
	}
	return true
}

// Visible says whether the phases would show a page of a site of src to visitors who have not signed in (see
// Context.Visible), outside of a request: the HTML a release keeps of its pages lists only those (see publish/html.go).
// offline is from when a page is off the net (see Context.OfflineAt): the HTML ends there, and lists lose it then.
func (e *Engine) Visible(
	ctx context.Context, src resource.Driver, contentSite *site.Site,
) (visible func(publicPath, resourcePath string) bool, offline func(publicPath string) time.Time) {
	e.once.Do(e.build)
	r, _ := http.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	reqCtx := &Context{
		R: r, Log: e.Log, Site: contentSite, Source: src, Path: "/", Now: e.now(), gates: e.gates,
		translations: e.Translations, accessCache: e.Access,
	}
	// read once now, so that several renders may ask at the same time
	_, _ = reqCtx.Translations()
	_, _ = reqCtx.Access()
	return reqCtx.Visible, reqCtx.OfflineAt
}

// Timed is a source that shows a time past (the audit server, see server.AuditSource): the requests are answered as at
// that time, the renders too.
type Timed interface {
	At() time.Time // zero: now
}

func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	src, sites, err := e.Sources.For(r)
	if err != nil {
		e.fail(w, r, &phaseError{phase: "source", err: err})
		return
	}
	contentSite, lang, explicit := sites.ResolveLanguage(r)
	name, named := r.Context().Value(siteNameKey{}).(string)
	toUI := e.UI != "" && !explicit && !named && SiteFrom(r.Context()) == nil && r.URL.Path == "/" &&
		(r.Method == http.MethodGet || r.Method == http.MethodHead)
	if toUI && e.RootIsUI {
		http.Redirect(w, r, e.UI, http.StatusFound)
		return
	}
	if named {
		contentSite, lang, explicit = sites.Site(name), "", true
	}
	if e.SiteOverride != nil {
		if o := e.SiteOverride(r, explicit); o != nil {
			contentSite, lang = o, ""
		}
	}
	if !e.LanguageHosts {
		lang = ""
	}
	if contentSite == nil && toUI {
		http.Redirect(w, r, e.UI, http.StatusFound)
		return
	}
	if contentSite == nil {
		http.Error(w, "unknown site", http.StatusNotFound)
		return
	}
	observed := telemetry.From(r.Context())
	observed.Site = contentSite.Name
	if contentSite.Disabled && !e.ServeDisabled {
		http.Error(w, "site disabled", http.StatusNotFound)
		return
	}
	if e.CanonicalHost && toBaseHost(w, r, sites, contentSite, lang) {
		return
	}
	e.once.Do(e.build)
	now := e.now()
	if timed, ok := src.(Timed); ok && !timed.At().IsZero() {
		now = timed.At()
	}
	reqCtx := &Context{
		W: w, R: r, Log: e.Log, Site: contentSite, Source: src, LinkBase: linkBaseFrom(r.Context()),
		LanguageHosts: e.LanguageHosts, HostLanguage: lang,
		Path: hostPath(r.Context(), src, contentSite, lang, path.Clean("/"+r.URL.Path)),
		Now:  now, gates: e.gates, translations: e.Translations, accessCache: e.Access, visits: e.Visits,
		comments: e.Comments,
	}
	if e.EditMode != nil {
		reqCtx.EditAvail, reqCtx.Edit = e.EditMode(r)
		reqCtx.ShowSaved = r.URL.Query().Get("camus-draft") == "off"
		reqCtx.ShowDraft = r.URL.Query().Get("camus-draft") == "on"
		reqCtx.Marks = r.URL.Query().Get("camus-marks") == "on"
		reqCtx.State = r.URL.Query().Get("camus-state")
	}
	err = e.chain(reqCtx)
	observed.Kind = reqCtx.kindName()
	if err != nil {
		if answeredOutside(w, r, err) { // what the grant of the request does not show (see Grant)
			return
		}
		if e.notFoundPage(reqCtx, err) {
			observed.Kind = telemetry.KindNotFound
			if e.Visits != nil && r.Method == http.MethodGet && !reqCtx.gone {
				e.Visits.NotFound(r, contentSite, reqCtx.Path)
			}
			return
		}
		e.fail(w, r, err)
		return
	}
	switch {
	case e.Visits == nil:
	case viewed(reqCtx):
		e.Visits.Page(r, contentSite, reqCtx.Path)
	case reqCtx.Kind == KindMedia && !reqCtx.variant && r.Method == http.MethodGet:
		e.Visits.Download(r, contentSite, reqCtx.Path)
	}
}

// Visits counts what visitors of a site got (see Engine.Visits).
type Visits interface {
	// Page: a page in its full view, at its public path.
	Page(r *http.Request, contentSite *site.Site, publicPath string)
	// Download: a file of the site, sent whole (not a variant of an image), at its public path; whether somebody
	// opened it, Visits tells from the request.
	Download(r *http.Request, contentSite *site.Site, filePath string)
	// NotFound: the not-found page of the site, for an address it does not have.
	NotFound(r *http.Request, contentSite *site.Site, requestPath string)
	// Script: the element that loads the script of the statistics into a page in its full view, at its public path
	// (see site.Site.AnalyticsScript), with what it says to visitors from the language packs; "" for none.
	Script(packs *langpack.Set, contentSite *site.Site, publicPath string) string
}

// Comments makes the list of the comments a page shows (see Engine.Comments).
type Comments interface {
	// CommentList is the list as HTML: of the page at its public address, in the language lang, the page number of
	// the list (1: the newest comments); nil for none.
	CommentList(ctx context.Context, contentSite *site.Site, publicPath, lang string, number int) []byte
}

// viewed says whether a request got a page to look at: a GET of a page in its full view that the page answered (not a
// redirect, not a form that refused what was sent), from the cache or rendered, or a 304 for one a browser had.
func viewed(reqCtx *Context) bool {
	return reqCtx.R.Method == http.MethodGet && reqCtx.Kind == KindModel && reqCtx.View == "full" &&
		reqCtx.Out != nil && reqCtx.Out.Status == http.StatusOK
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

// toBaseHost sends a request for another host of a site (www.example.org, a subdomain of a wildcard, an address of the
// default site) to the host of its base_url, with the same path and query, and reports whether it did; a request on a
// host of a further language with hosts of its own (lang, see site.Site.LanguageHosts) to the host of its base_url,
// and one for a page in the folder of such a language on a host of the site to its address on the hosts of the
// language (example.org/en/about to example.com/about). Only the host counts, never the scheme: whether a request came
// over https is the proxy's to know, and comparing it here would send every request round in a circle behind one that
// does not say so.
func toBaseHost(
	w http.ResponseWriter, r *http.Request, sites *site.Registry, contentSite *site.Site, lang string,
) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead || contentSite.BaseURL == "" {
		return false
	}
	base, address := contentSite.BaseURLOf(lang), r.URL.EscapedPath()
	served, rest := contentSite.Served(path.Clean("/" + r.URL.Path))
	if lang == "" && served != contentSite.Language() {
		base, address = contentSite.BaseURLOf(served), (&url.URL{Path: rest}).EscapedPath()
	}
	if sites.RequestHost(r) == site.HostOf(base) && address == r.URL.EscapedPath() {
		return false
	}
	target := base + address
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	//nolint:gosec // G710: the address of the site, with the path of the request
	http.Redirect(w, r, target, http.StatusMovedPermanently)
	return true
}

// hostPath is the path of the site a request on the hosts of a further language asks for (see Context.HostLanguage):
// its path in the folder of the language, but for the theme assets, the files of the library and the files of the
// root that every host has (robots.txt, sitemap.xml), and for a file outside the folders of the languages, which the
// pages of every language use (an image in /media), where the folder of the language has none of that name.
func hostPath(ctx context.Context, src resource.Driver, contentSite *site.Site, lang, requestPath string) string {
	shared := strings.HasPrefix(requestPath, assetPrefix) || strings.HasPrefix(requestPath, site.LibraryPath+"/") ||
		path.Dir(requestPath) == "/" && render.IsSiteFile(path.Base(requestPath))
	if lang == "" || shared {
		return requestPath
	}
	inFolder := contentSite.HostPath(lang, requestPath)
	if viewHint, _ := splitView(requestPath); viewHint != "" || path.Ext(requestPath) == "" ||
		path.Ext(requestPath) == ".html" || contentSite.LanguageOf(requestPath) != contentSite.Language() {
		return inFolder
	}
	if ok, _ := src.Exists(ctx, path.Join(contentSite.Root, inFolder)); ok {
		return inFolder
	}
	if ok, _ := src.Exists(ctx, path.Join(contentSite.Root, requestPath)); ok {
		return requestPath
	}
	return inFolder
}

// notFoundPage answers a 404 of the pipeline with the page of the site for an address it does not have (see
// Engine.NotFound), and so the 410 of a page that is off the net (see Offline), which stays a 410, when a browser asks
// for a page: GET or HEAD, Accept with text/html, no other view chosen by the
// ending (.json, .ics, .rss, .js) and no theme file. It reports whether it answered; if the page cannot be made (it is
// logged), the plain 404 follows.
func (e *Engine) notFoundPage(reqCtx *Context, err error) bool {
	var he *HTTPError
	r := reqCtx.R
	if e.notFound == nil || !errors.As(err, &he) ||
		he.Status != http.StatusNotFound && (he.Status != http.StatusGone || !reqCtx.gone) ||
		r.Method != http.MethodGet && r.Method != http.MethodHead ||
		!strings.Contains(r.Header.Get("Accept"), "text/html") ||
		reqCtx.ViewHint != "" || strings.HasPrefix(reqCtx.Path, assetPrefix) {
		return false
	}
	page := &Context{
		W: reqCtx.W, R: r, Log: reqCtx.Log, Site: reqCtx.Site, Source: reqCtx.Source, LinkBase: reqCtx.LinkBase,
		LanguageHosts: reqCtx.LanguageHosts, HostLanguage: reqCtx.HostLanguage,
		Principal: reqCtx.Principal, Public: reqCtx.Public,
		EditAvail: reqCtx.EditAvail, ShowDraft: reqCtx.ShowDraft, Marks: reqCtx.Marks,
		Path: reqCtx.Path, ContentPath: reqCtx.ContentPath,
		Now: reqCtx.Now, gates: reqCtx.gates,
		translations: reqCtx.translations, index: reqCtx.index, indexErr: reqCtx.indexErr, indexRead: reqCtx.indexRead,
		accessCache: reqCtx.accessCache, access: reqCtx.access, accessErr: reqCtx.accessErr,
		accessRead: reqCtx.accessRead,
		Kind:       KindNotFound, ResourcePath: notFoundFile(reqCtx), gone: reqCtx.gone,
	}
	if err := e.notFound(page); err != nil {
		e.Log.WarnContext(r.Context(), "the not-found page cannot be shown", "site", reqCtx.Site.Name, "err", err)
		return false
	}
	return true
}

// notFoundFile is the not-found page for the address of a request: the version of the site's own in the language of
// the address, or else the site's own, or else (a site without one) the place of one in the folder of that language,
// for which the built-in page stands in in that language (see render.NotFoundPage).
func notFoundFile(reqCtx *Context) string {
	file := render.NotFoundFileOf(reqCtx.Site)
	lang := reqCtx.Site.LanguageOf(reqCtx.Path)
	if lang == reqCtx.Site.Language() {
		return file
	}
	index, err := reqCtx.Translations()
	if err != nil {
		return file
	}
	contentPath, _ := reqCtx.Site.PublicPath(file)
	if version, ok := index.Version(contentPath, lang); ok && index.File(version) != "" {
		return index.File(version)
	}
	if index.File(contentPath) != "" {
		return file
	}
	return path.Join(reqCtx.Site.Root, reqCtx.Site.LanguageRoot(lang), render.NotFoundFile)
}

// build nests the phases once: each one gets the rest of the pipeline as next, the last one a handler that does
// nothing; so are the phases of the not-found page. The phases that refuse pages to anonymous visitors are kept as the
// gates (see Gate).
func (e *Engine) build() {
	e.chain = nest(e.Phases)
	if len(e.NotFound) > 0 {
		e.notFound = nest(e.NotFound)
	}
	for _, p := range e.Phases {
		if g, ok := p.(Gate); ok {
			e.gates = append(e.gates, g)
		}
	}
}

// nest makes one handler of phases: each one gets the rest as next, the last one a handler that does nothing. Each
// runs in a span of its own (see traced).
func nest(phases []Phase) Handler {
	h := Handler(func(*Context) error { return nil })
	for i := len(phases) - 1; i >= 0; i-- {
		name := phases[i].Name()
		h = traced(name, tagged(name, phases[i].Wrap(h)))
	}
	return h
}

// phaseError remembers which phase an error comes from, so the log names it although it passed back through the outer
// phases.
type phaseError struct {
	phase string
	err   error
}

func (e *phaseError) Error() string { return e.err.Error() }
func (e *phaseError) Unwrap() error { return e.err }

// tagged marks an error with the phase that returned it first; an outer phase that only passes it on does not change
// the mark.
func tagged(phase string, h Handler) Handler {
	return func(reqCtx *Context) error {
		err := h(reqCtx)
		var pe *phaseError
		if err == nil || errors.As(err, &pe) {
			return err
		}
		return &phaseError{phase: phase, err: err}
	}
}

// fail answers a request the pipeline could not: with the status of an HTTPError, or else with 500, which the log
// records with the phase the error came from and the request (its trace ties the line to the one of the access log).
func (e *Engine) fail(w http.ResponseWriter, r *http.Request, err error) {
	var he *HTTPError
	if errors.As(err, &he) {
		for k, v := range he.Header {
			w.Header()[k] = v
		}
		http.Error(w, he.Msg, he.Status)
		return
	}
	phase := ""
	var pe *phaseError
	if errors.As(err, &pe) {
		phase = pe.phase
	}
	e.Log.ErrorContext(r.Context(), "request failed", "phase", phase, "path", r.URL.Path, "err", err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}
