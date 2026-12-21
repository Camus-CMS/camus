package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/pipeline"
	"github.com/camus-cms/camus/internal/previewlink"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/workspace"
)

// previewLinks serves the preview links of the editorial server (see package previewlink) under
// /_camus/preview-link/<token>/<path>: the pages of a site as the working tree or a workspace holds them, to whoever
// has the address, without signing in. They go through a pipeline of their own (see newEngine, modeSetup.granted),
// which signs nobody in, caches nothing, edits nothing, and heeds the grant of the link (see pipeline.Grant).
//
// A link opens nothing any longer once it has expired or was withdrawn, or once whoever made it may no longer edit the
// site (the account is gone or locked, the role editor or the site taken from them), or its workspace is gone.
type previewLinks struct {
	links      *previewlink.Store
	engine     http.Handler
	sites      site.Provider
	workspaces *workspace.Manager
	// person is somebody as the editorial server knows them now (see admin.API.PersonOf): known false where it cannot
	// tell, and the roles and groups the link was made with count.
	person func(ctx context.Context, user string) (who *authz.Principal, known bool)
	// languages are the language packs of the working tree (see langpack.For); nil: the built-in ones.
	languages func() *langpack.Set
	audit     audit.Recorder
	log       *slog.Logger
	// trustForwarded: the address of a client comes from X-Forwarded-For (see auth.ClientIP).
	trustForwarded bool
	uses           usesCache
}

// register adds the routes of the links to mux.
func (p *previewLinks) register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+previewlink.Prefix+"{token}", p.toStart)
	mux.HandleFunc("GET "+previewlink.Prefix+"{token}/{path...}", p.serve)
}

// toStart sends the address of a link without a page to the first page it shows.
func (p *previewLinks) toStart(w http.ResponseWriter, r *http.Request) {
	opened, ok := p.open(w, r)
	if !ok {
		return
	}
	// G710: the prefix of this server, a token the store knows, and a path of the link
	http.Redirect(w, r, opened.link.Base()+opened.start(), http.StatusFound) //nolint:gosec // see above
}

// serve answers a request for an address of a link.
func (p *previewLinks) serve(w http.ResponseWriter, r *http.Request) {
	opened, ok := p.open(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if opened.link.Workspace != "" {
		inside, err := p.workspaces.EnterWorkspace(ctx, opened.link.Workspace)
		switch {
		case errors.Is(err, workspace.ErrNotFound):
			p.ended(w, r)
			return
		case err != nil:
			p.log.ErrorContext(ctx, "the workspace of a preview link cannot be read", "link", opened.link.ID,
				"workspace", opened.link.Workspace, "err", err)
			http.Error(w, "the preview cannot be shown right now", http.StatusServiceUnavailable)
			return
		}
		ctx = inside
	}
	if first, err := p.links.Touch(ctx, opened.link); err != nil {
		p.log.WarnContext(ctx, "noting that a preview link was opened failed", "link", opened.link.ID, "err", err)
	} else if first { // the audit hears when a link is opened for the first time
		p.record(r, opened.link)
	}
	ctx = pipeline.WithSite(ctx, opened.site)
	ctx = pipeline.WithLinkBase(ctx, opened.link.Base())
	ctx = pipeline.WithGrant(ctx, opened)
	r2 := r.Clone(ctx)
	r2.URL = &url.URL{Path: "/" + r.PathValue("path"), RawQuery: r.URL.RawQuery}
	r2.RequestURI = r2.URL.RequestURI()
	// nothing of whoever opens it counts: not a session of the editorial server, not one of a visitor
	r2.Header.Del("Cookie")
	r2.Header.Del("Authorization")
	p.engine.ServeHTTP(&linkWriter{ResponseWriter: w}, r2)
}

// open finds the link of a request and what it shows, or answers that it opens nothing (ok false).
func (p *previewLinks) open(w http.ResponseWriter, r *http.Request) (*openedLink, bool) {
	ctx := r.Context()
	link, err := p.links.Open(ctx, r.PathValue("token"))
	if errors.Is(err, previewlink.ErrNotFound) {
		p.ended(w, r)
		return nil, false
	}
	if err != nil {
		p.log.ErrorContext(ctx, "reading a preview link failed", "err", err)
		http.Error(w, "the preview cannot be shown right now", http.StatusServiceUnavailable)
		return nil, false
	}
	contentSite := p.sites.Registry().Site(link.Site)
	maker, known := p.person(ctx, link.CreatedBy)
	if !known {
		maker = &authz.Principal{User: link.CreatedBy, Roles: link.Roles, Groups: link.Groups}
	}
	if contentSite == nil || maker == nil || !maker.Has("editor") || !contentSite.Admits(maker) {
		p.ended(w, r)
		return nil, false
	}
	packs := p.packs()
	opened := &openedLink{
		p: p, link: link, site: contentSite, maker: maker, packs: packs, lang: viewerLanguage(packs, r, contentSite),
	}
	for _, page := range link.Pages {
		if publicPath, ok := contentSite.PublicPath(page); ok {
			opened.pages = append(opened.pages, publicPath)
		}
	}
	for _, folder := range link.Folders {
		if rel, ok := contentSite.Rel(folder); ok && rel != "/" {
			opened.folders = append(opened.folders, strings.TrimSuffix(rel, "/"))
		}
	}
	return opened, true
}

// record tells the audit that a link was opened for the first time.
func (p *previewLinks) record(r *http.Request, link *previewlink.Link) {
	event := audit.Event{
		Action: audit.ActionPreviewLinkOpen,
		Actor:  audit.Actor{Via: audit.ViaPreviewLink, IP: auth.ClientIP(r, p.trustForwarded)},
		Target: map[string]string{"site": link.Site, "preview_link": link.ID},
		Result: audit.ResultOK,
		Details: map[string]any{
			"created_by": link.CreatedBy, "pages": link.Pages, "folders": link.Folders,
		},
	}
	if link.Workspace != "" {
		event.Target["workspace"] = link.Workspace
	}
	if err := audit.Record(r.Context(), p.audit, event); err != nil {
		p.log.ErrorContext(r.Context(), "audit: a preview link was opened", "link", link.ID, "err", err)
	}
}

// ended answers for a link that opens nothing (any longer).
func (p *previewLinks) ended(w http.ResponseWriter, r *http.Request) {
	packs := p.packs()
	lang := viewerLanguage(packs, r, nil)
	notice(&linkWriter{ResponseWriter: w}, http.StatusNotFound, lang,
		packs.String(lang, langpack.Site, "This preview link does not work"),
		packs.String(lang, langpack.Site,
			"It has expired or was withdrawn. Whoever sent it to you can make a new one."))
}

// packs are the language packs of the texts of the links (see previewLinks.languages).
func (p *previewLinks) packs() *langpack.Set {
	if p.languages == nil {
		return langpack.Builtin()
	}
	return p.languages()
}

// openedLink is a link as it is opened for a request: what it shows of its site, and the grant it serves the request
// under (see pipeline.Grant).
type openedLink struct {
	p       *previewLinks
	link    *previewlink.Link
	site    *site.Site
	maker   *authz.Principal // the editor who made it, as they are now (see Viewer)
	pages   []string         // the public paths of its pages
	folders []string         // the public paths of its folders
	packs   *langpack.Set
	lang    string // the language of the texts it shows the visitor (see viewerLanguage)
}

// text is a text of the core in the language of the visitor.
func (o *openedLink) text(text string) string { return o.packs.String(o.lang, langpack.Site, text) }

// start is the address the link opens first: its first page, or else its first folder.
func (o *openedLink) start() string {
	if len(o.pages) > 0 {
		return o.pages[0]
	}
	if len(o.folders) > 0 {
		return o.folders[0] + "/"
	}
	return "/"
}

// Viewer is the editor who made the link, with the rights they have now: it shows the hidden parts of the site they
// see, and no others, also where one lies in a folder of the link or became hidden after the link was made.
func (o *openedLink) Viewer() *authz.Principal { return o.maker }

// Covers says whether the link shows the page or the file at an address.
func (o *openedLink) Covers(publicPath string) bool {
	if slices.Contains(o.pages, publicPath) {
		return true
	}
	for _, folder := range o.folders {
		if publicPath == folder || strings.HasPrefix(publicPath, folder+"/") {
			return true
		}
	}
	return false
}

// Uses says whether a page of the link refers to the file at an address (also in its running text).
func (o *openedLink) Uses(reqCtx *pipeline.Context, publicPath string) bool {
	return o.p.uses.of(reqCtx.R.Context(), reqCtx.Source, o)[publicPath]
}

// Live says whether a page is live.
func (o *openedLink) Live(ctx context.Context, resourcePath string) bool {
	if o.p.workspaces == nil || o.p.workspaces.Live == nil {
		return false
	}
	base, err := o.p.workspaces.Live(ctx)
	if err != nil {
		o.p.log.WarnContext(ctx, "the live state cannot be read for a preview link", "err", err)
		return false
	}
	ok, err := base.Exists(ctx, resourcePath)
	return err == nil && ok
}

// Outside answers for what the link does not show: a note, with the way back to the preview and, where the site has an
// address, to the page on the live site.
func (o *openedLink) Outside(w http.ResponseWriter, _ *http.Request, publicPath string) {
	links := []string{fmt.Sprintf(`<a href="%s">%s</a>`, html.EscapeString(o.link.Base()+o.start()),
		html.EscapeString(o.text("To the start of the preview")))}
	if live := o.site.URL(publicPath); live != "" {
		links = append(links, fmt.Sprintf(`<a href="%s">%s</a>`, html.EscapeString(live),
			html.EscapeString(o.text("This address on the live site"))))
	}
	notice(w, http.StatusNotFound, o.lang, o.text("Not part of this preview"),
		o.text("The preview you were sent does not show this page."), links...)
}

// Mark puts the band of the preview at the top of a page: what it is, until when the link works, and the way back to
// its start.
func (o *openedLink) Mark(page []byte) []byte {
	until := o.link.Expires.In(o.site.Location())
	text := strings.ReplaceAll(o.text("Preview, not published. This link works until {until}."),
		"{until}", formatUntil(o.packs, until, o.lang))
	band := fmt.Sprintf(
		`<div id="camus-preview-band" role="note" lang="%s" style="all:initial;display:block;position:relative;`+
			`z-index:2147483647;box-sizing:border-box;width:100%%;padding:.45em 1em;background:#1f2937;color:#fff;`+
			`font:14px/1.5 system-ui,-apple-system,'Segoe UI',sans-serif;text-align:center">%s `+
			`<a href="%s" style="all:initial;color:#fff;font:inherit;text-decoration:underline;cursor:pointer">%s</a>`+
			`</div>`,
		html.EscapeString(o.lang), html.EscapeString(text), html.EscapeString(o.link.Base()+o.start()),
		html.EscapeString(o.text("To the start of the preview")))
	lower := bytes.ToLower(page)
	at := bytes.Index(lower, []byte("<body"))
	if at < 0 {
		return append([]byte(band), page...)
	}
	end := bytes.IndexByte(page[at:], '>')
	if end < 0 {
		return page
	}
	at += end + 1
	return append(page[:at:at], append([]byte(band), page[at:]...)...)
}

// formatUntil is a time as the band names it, in the language of the visitor.
func formatUntil(packs *langpack.Set, at time.Time, lang string) string {
	formats := packs.Formats(lang)
	return formats.DayAndTime(formats.Date("medium", at), formats.Time(at))
}

// notice answers with a short page of its own, outside of any site: a title, a text and links.
func notice(w http.ResponseWriter, status int, lang, title, text string, links ...string) {
	var list string
	if len(links) > 0 {
		list = "<p>" + strings.Join(links, " · ") + "</p>"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="%s"><head><meta charset="utf-8">`+
		`<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="robots" content="noindex">`+
		`<title>%s</title><style>body{font:16px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif;max-width:36em;`+
		`margin:12vh auto;padding:0 1em;color:#1f2937;background:#fff}h1{font-size:1.5em}a{color:#1d4ed8}`+
		`@media (prefers-color-scheme:dark){body{color:#e5e7eb;background:#111827}a{color:#93c5fd}}</style></head>`+
		`<body><h1>%s</h1><p>%s</p>%s</body></html>`,
		html.EscapeString(lang), html.EscapeString(title), html.EscapeString(title), html.EscapeString(text), list)
}

// viewerLanguage is the language the texts of a link speak to whoever opens it: the first of the languages their
// browser asks for that Camus has a pack of, else the language of the site where it has one, else English.
func viewerLanguage(packs *langpack.Set, r *http.Request, contentSite *site.Site) string {
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		lang, _, _ := strings.Cut(strings.ToLower(tag), "-")
		if packs.Pack(lang) != nil {
			return lang
		}
	}
	if contentSite != nil {
		if lang := contentSite.Language(); packs.Resolve(lang) != "en" {
			return packs.Resolve(lang)
		}
	}
	return site.DefaultLanguage
}

// linkWriter answers a request of a preview link so that it stays a preview: no cache keeps it, no search engine takes
// it, and no page it links to learns the address (the token) from the Referer.
type linkWriter struct {
	http.ResponseWriter
	done bool
}

func (lw *linkWriter) WriteHeader(code int) {
	if !lw.done {
		lw.done = true
		headers := lw.Header()
		headers.Set("Cache-Control", "private, no-store")
		headers.Set("Referrer-Policy", "no-referrer")
		headers.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		headers.Del("Set-Cookie")
	}
	lw.ResponseWriter.WriteHeader(code)
}

func (lw *linkWriter) Write(b []byte) (int, error) {
	if !lw.done {
		lw.WriteHeader(http.StatusOK)
	}
	return lw.ResponseWriter.Write(b)
}

func (lw *linkWriter) Unwrap() http.ResponseWriter { return lw.ResponseWriter }

// usesCache keeps, for a short while, the files the pages of each link refer to (see openedLink.Uses): reading them
// for every image of a page would read every page of the link again.
type usesCache struct {
	mu      sync.Mutex
	entries map[string]usesEntry
}

type usesEntry struct {
	files map[string]bool
	at    time.Time
}

const (
	usesFor      = 30 * time.Second // how long the files of a link are kept
	usesMaxPages = 2000             // the pages of the folders of a link read at most
)

// of returns the files the pages of a link refer to, by their public paths.
func (c *usesCache) of(ctx context.Context, src resource.Driver, opened *openedLink) map[string]bool {
	key := opened.link.ID + "\x00" + workspace.NameFrom(ctx)
	c.mu.Lock()
	entry, ok := c.entries[key]
	c.mu.Unlock()
	if ok && time.Since(entry.at) < usesFor {
		return entry.files
	}
	files := map[string]bool{}
	read := func(resourcePath string) {
		loaded, err := src.Get(ctx, resourcePath)
		if err != nil {
			return
		}
		pageModel, err := model.Parse(resourcePath, loaded.Data)
		if err != nil {
			return
		}
		for _, ref := range pageModel.Refs() {
			files[ref] = true
		}
	}
	for _, page := range opened.link.Pages {
		read(page)
	}
	budget := usesMaxPages
	for _, folder := range opened.link.Folders {
		eachLinkPage(ctx, src, folder, &budget, read)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) > 1000 {
		c.entries = map[string]usesEntry{}
	}
	c.entries[key] = usesEntry{files: files, at: time.Now()}
	return files
}

// eachLinkPage calls fn with the pages in dir and below it, as long as budget lasts.
func eachLinkPage(ctx context.Context, src resource.Driver, dir string, budget *int, fn func(string)) {
	entries, err := src.List(ctx, dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if *budget <= 0 {
			return
		}
		full := strings.TrimSuffix(dir, "/") + "/" + entry.Name
		switch {
		case entry.IsDir:
			eachLinkPage(ctx, src, full, budget, fn)
		case model.IsModelFile(full):
			*budget--
			fn(full)
		}
	}
}

// prunePreviewLinks removes the links that have expired, at the start and every few hours, until ctx ends: an expired
// link opens nothing, and its file only takes room.
func prunePreviewLinks(ctx context.Context, links *previewlink.Store, log *slog.Logger) {
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		if n, err := links.Prune(ctx); err != nil {
			log.WarnContext(ctx, "removing the expired preview links failed", "err", err)
		} else if n > 0 {
			log.InfoContext(ctx, "expired preview links removed", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
