package render

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	"log/slog"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// Env is the runtime environment of a render and is available to templates as .Env:
// load models, embed teasers, list children, resolve links.
type Env struct {
	Ctx    context.Context
	Source resource.Driver
	Site   *site.Site
	Theme  *theme.Theme
	// Extensions are the extensions of the site: their views stand in where the theme has none (see theme.View).
	Extensions []*theme.Extension
	Settings   map[string]any
	// resolved: the theme of the site with its settings in every language (see theme.Resolved.SettingsIn); SetPage
	// takes those of the language of the page.
	resolved *theme.Resolved
	r        *Renderer
	depth    int
	// elementDepth counts how many lists of content elements enclose the one being rendered (columns inside columns).
	elementDepth int
	// rendering holds the content elements being rendered, by their paths, for the settings of their display (see
	// ElementAttrs).
	rendering map[string]map[string]any
	// once holds what a page has had once already (see Once), shared by the copies of the Env of its render (Under,
	// the elements of a pattern or of a form).
	once map[string]bool
	// inPattern: the elements being rendered are those of a pattern (see Pattern), which shows no other.
	inPattern bool
	// under is the level of the heading below which the views this Env renders lie (see Under), 0 where no template
	// said; heading is the level of the heading of the view being rendered (see HeadingLevel), 0 where none was said.
	under   int
	heading int

	linkQuery string // e.g. "release=<id>" in audit mode, otherwise empty
	// prefix of every generated link, e.g. "/_camus/preview/blog" in the preview of the editorial UI, otherwise empty
	linkBase string
	// hosts: the output is for the live site, with the addresses on the hosts of the languages (see SetHost); host is
	// the language whose hosts show it, "" for those of the language of the page.
	hosts bool
	host  string

	// Edit is only set in the editorial UI when the main page is being edited directly. Embedded
	// views (teasers, cards of other pages) are never editable, because their fields belong
	// to other models.
	Edit bool
	// marks: the fields and content elements of the page carry their marks, as while editing, but nothing else of the
	// editor, for the accessibility check (see MarkFields).
	marks bool
	// NotFound is set while the page of the site for an address it does not have is rendered (see NotFoundPage):
	// templates can leave out what belongs to a real address, as {{if not .Env.NotFound}}…{{end}}.
	NotFound bool
	// Lang is the language of the page being rendered (see SetPage and languages.go); templates write it into
	// <html lang="…">.
	Lang string
	tr   *translationState // shared with embedded views
	// packSet: the language packs of Source (see packs)
	packSet *langpack.Set
	// shared are the field paths of the page being rendered that come from another version (see SetPage), entryLists
	// the lists of entries that come from its original with the texts of the translation in them, fallbacks the values
	// that come from a version in a language it falls back to (by field path, with that language), and ownPage the
	// page as it is, without them (see ownPath).
	shared     map[string]bool
	entryLists map[string]schema.Entries
	fallbacks  map[string]string
	ownPage    *model.Model
	// shownPage is the page being rendered, as it is shown (see SetPage): Field writes a list of it into its mark.
	shownPage *model.Model
	// fieldsShown: the view called Fields or AddedFields, so it shows the fields an extension made in the editorial UI
	// adds to its type itself (see TemplateHandler.Handle).
	fieldsShown bool

	// Time and request (see SetRequest). Path is the public path of the page.
	Path string
	now  time.Time
	page int
	// below: the rest of the address after that of a redirect above it, for which it answers (see SetBelow).
	below string
	vol   *volatility // shared with embedded views: they make the whole page time-dependent
	// listPage is the page a list showed for the ?page= of the request (see Events; 0 while none did): the canonical
	// address of a list carries it (see Head). Shared with embedded views, like vol. listPages is how many pages that
	// list has (see Collect).
	listPage  *int
	listPages *int
	// eventFilter is what the request filters overviews of events by (see SetEventFilter); listFilter what the list
	// that pages by the request was filtered by, which the links to its other pages keep (see PageURL). listFilter is
	// shared like vol.
	eventFilter EventFilter
	listFilter  *EventFilter
	// mediaMemo holds the metadata of the media files the render looked at (see mediameta.go); shared like vol.
	mediaMemo *mediaMemo
	// useVariant hears of every image variant the render puts into an address (see Renderer.Collect); nil while nobody
	// collects.
	useVariant func(full, version string, spec media.Spec)
	// search is what the request asks the search for and what it found (see search.go); shared like vol.
	search *searchState
	// viewer is whom the lists of the render are for (see viewer.go); shared like vol.
	viewer *viewerState
	// subscribe is what the render knows of the subscriptions by e-mail (see subscribe.go); shared like vol.
	subscribe *subscribeState
	// form is the form of a page for visitors the render made for its request (see visitors.go); shared like vol.
	form *formState
	// plugins is what the render knows of the functions of the plugins (see plugins.go); shared like vol.
	plugins *pluginState
	// models keeps the models parsed, for a series of renders of the same release (see parse); nil: none.
	models *sync.Map
}

// parse parses a model the render loaded: once per path and version where it keeps the models of a series of renders
// (the HTML of a release, see html.go, whose renders read the same models for each state of each page). Nothing changes
// a parsed model, so the renders share it.
func (e *Env) parse(loaded *resource.Resource) (*model.Model, error) {
	if e.models == nil || loaded.Version == "" {
		return model.Parse(loaded.Path, loaded.Data)
	}
	key := loaded.Path + "\x00" + loaded.Version
	if parsed, ok := e.models.Load(key); ok {
		return parsed.(*model.Model), nil
	}
	pageModel, err := model.Parse(loaded.Path, loaded.Data)
	if err == nil {
		e.models.Store(key, pageModel)
	}
	return pageModel, err
}

// Find loads the model for a site-relative path (also hidden ones such as
// "/_navigation") or returns nil if there is none. Unlike Load, a
// missing model is not an error here; templates then simply write
// {{ with .Env.Find "/_navigation" }}…{{ end }}.
func (e *Env) Find(contentPath string) (*model.Model, error) {
	pageModel, err := e.Load(contentPath)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	return pageModel, err
}

// PublicPath is the public path of a model or "ref:/…" without additions
// (no ?release=…), e.g. to recognize the current page in a navigation.
// "" if the target does not exist.
func (e *Env) PublicPath(target any) string {
	pageModel, err := e.resolve(target)
	if err != nil {
		return ""
	}
	resourcePath, _ := e.Site.PublicPath(pageModel.Path)
	return resourcePath
}

// SiteTitle is what the site is called towards its visitors, which a theme writes at the top of its pages and into
// their <title>: the setting site_title of the theme, in the language of the page, else the title of the site, else its
// name.
func (e *Env) SiteTitle() string {
	if title, ok := e.Settings["site_title"].(string); ok && strings.TrimSpace(title) != "" {
		return strings.TrimSpace(title)
	}
	return e.Site.TitleOrName()
}

// Asset returns the URL of a theme file, e.g. Asset("css/screen.css") →
// /assets/css/screen.css?v=<hash>. The hash changes with the content and
// allows unlimited browser/CDN caching.
func (e *Env) Asset(relativePath string) string {
	cp, err := resource.Clean(relativePath)
	if err != nil {
		return ""
	}
	var query []string
	if value := e.Theme.AssetVersion(e.Ctx, e.Source, cp); value != "" {
		query = append(query, "v="+value)
	}
	if e.linkQuery != "" { // Audit: load the file from the same release
		query = append(query, e.linkQuery)
	}
	u := e.linkBase + "/assets" + cp
	if len(query) > 0 {
		u += "?" + strings.Join(query, "&")
	}
	return u
}

// mediaRef checks a reference to a media file of the site ("ref:/media/x.png") or of the library ("lib:/media/x.png"):
// allowed type, file present, its rights not expired (see usable), and, of a file of the site, still on the net (its
// folder has no time to go off it that has come, see SetOffline). cp is the public path of the file (that of the site,
// or /lib/… for a file of the library, on every site), full the resource path.
func (e *Env) mediaRef(target any) (cp, full string, ok bool) {
	text, isStr := target.(string)
	if !isStr {
		return "", "", false
	}
	root, public := e.Site.Root, ""
	ref, library := model.ParseLibRef(text)
	if library {
		root, public = site.LibraryDir, site.LibraryPath
	} else if ref, ok = model.ParseRef(text); !ok {
		return "", "", false
	}
	cp, err := resource.Clean(ref)
	if err != nil || model.IsModelFile(cp) || !e.r.media.Allowed(cp) {
		return "", "", false
	}
	full = path.Join(root, cp)
	if e.unseen(full) {
		return "", "", false
	}
	if exists, err := e.Source.Exists(e.Ctx, full); err != nil || !exists {
		return "", "", false
	}
	if !e.usable(full) || !library && !e.onlineAt(cp) {
		return "", "", false
	}
	return public + cp, full, true
}

// mediaVersion: cheap version of the file ("" if the source knows none).
func (e *Env) mediaVersion(full string) string {
	if v, ok := e.Source.(resource.Versioned); ok {
		if version, err := v.Version(e.Ctx, full); err == nil {
			return version
		}
	}
	return ""
}

// mediaQuery builds the query from parameters: empty ones are left out, and the audit parameter (release=…) always
// comes along.
func (e *Env) mediaQuery(params ...string) string {
	var query []string
	for _, resourcePath := range params {
		if resourcePath != "" {
			query = append(query, resourcePath)
		}
	}
	if e.linkQuery != "" {
		query = append(query, e.linkQuery)
	}
	if len(query) == 0 {
		return ""
	}
	return "?" + strings.Join(query, "&")
}

// MediaURL returns the URL of a media file of the site, e.g. MediaURL "ref:/media/logo.png"
// → /media/logo.png?v=<hash>. If the file is missing, its type is not served or it may no longer be shown (its rights
// expired, its folder went off the net), "" comes back; templates then leave the image out instead of linking a dead
// image.
func (e *Env) MediaURL(target any) string {
	cp, full, ok := e.mediaRef(target)
	if !ok {
		return ""
	}
	version := e.mediaVersion(full)
	if version != "" {
		version = "v=" + version
	}
	return e.fileAddress(cp) + e.mediaQuery(version)
}

// Href turns a public path into an internal link and appends
// the link parameters of the source if there are any (audit: release=<id>). A page that has a version in the language
// of the render is linked in it: {{.Env.Href "/"}} is the home page of that language.
func (e *Env) Href(publicPath string) string { return e.href(e.version(publicPath)) }

// href is Href for a path that stays as it is.
func (e *Env) href(publicPath string) string {
	if e.linkQuery == "" {
		return e.based(publicPath)
	}
	return e.based(publicPath) + "?" + e.linkQuery
}

// SetLinkBase serves the page under a path prefix: every link it generates (pages, theme files, media) starts with
// base. The preview in the editorial UI uses it so that the page and everything it links to stay on the site it shows,
// whatever site the host stands for.
func (e *Env) SetLinkBase(base string) { e.linkBase = base }

// based puts the link base in front of a path of the site ("/posts/x"); on the net, it is the address of the page on
// the hosts of its language when a language has hosts of its own (see site.Site.Address). Anything else (an external
// address) stays as it is.
func (e *Env) based(sitePath string) string {
	if !strings.HasPrefix(sitePath, "/") || strings.HasPrefix(sitePath, "//") {
		return sitePath
	}
	if e.onHosts() {
		return e.Site.Address(sitePath, e.hostLanguage())
	}
	return e.linkBase + sitePath
}

// fileAddress is based for the public path of a file (one of the site, or /lib/… of the library): a file outside the
// folders of the languages is on every host of the site (see site.Site.FileAddress).
func (e *Env) fileAddress(cp string) string {
	if e.onHosts() {
		return e.Site.FileAddress(cp, e.hostLanguage())
	}
	return e.linkBase + cp
}

// SetHost makes the output one for the live site, where a language may have hosts of its own (see
// site.Site.LanguageHosts), shown on the hosts of lang (any language whose pages they serve; "" those of the language
// of the page): its links to what they serve are paths, to everything else the addresses on the hosts that serve it.
// Without it, every link keeps the folders of the languages (the editorial and the audit server).
func (e *Env) SetHost(lang string) { e.hosts, e.host = true, lang }

// onHosts says whether the links of the render are the addresses on the hosts of the languages (see SetHost): a site
// of which a language has hosts of its own, for the live site, not in a preview under a link base.
func (e *Env) onHosts() bool { return e.hosts && e.linkBase == "" && e.Site.HasLanguageHosts() }

// hostLanguage is the language whose hosts show the output (see SetHost and site.Site.HostLanguage).
func (e *Env) hostLanguage() string {
	if e.host != "" {
		return e.Site.HostLanguage(e.host)
	}
	return e.Site.HostLanguage(e.language())
}

func (e *Env) child() *Env {
	embedded := *e
	embedded.depth++
	embedded.Edit = false
	embedded.marks = false
	embedded.fieldsShown = false
	embedded.heading, embedded.under = 0, 0
	if e.under > 0 {
		embedded.heading = e.under + 1
	}
	return &embedded
}

// Once says whether the page being rendered has not had what name names yet, and notes that it has it now: the script
// that the elements of a kind need once per page however many of them it shows writes
// {{if .Env.Once "tabs"}}<script>…</script>{{end}}.
func (e *Env) Once(name string) bool {
	if e.once == nil {
		e.once = map[string]bool{}
	}
	if e.once[name] {
		return false
	}
	e.once[name] = true
	return true
}

// Under is the Env for the views of a list that lies below a heading of the level: the headings of those views
// (HeadingLevel) are one level lower, so that the order of the headings of the page skips none (WCAG 1.3.1). A list
// right below the title of a page renders with {{(.Env.Under 1).Render . "teaser"}}, its teasers headed h2; a list
// below a heading h2 of its own with Under 2, as a content element with a title. Levels beyond 1 to 5 count as the
// nearest of them.
func (e *Env) Under(level int) *Env {
	c := *e
	c.under = min(max(level, 1), 5)
	return &c
}

// HeadingLevel is the level of the heading of a view that another one renders (a teaser, a card): one below the heading
// its list lies under, as the template that renders the list says with Under; 3 where it says nothing, as below the
// heading h2 of a section. The template of the view writes <h{{.Env.HeadingLevel}}>…</h{{.Env.HeadingLevel}}>.
func (e *Env) HeadingLevel() int {
	if e.heading > 0 {
		return e.heading
	}
	return 3
}

// Load loads the model for a site-relative content path: its version in the language of the render, if it has one
// (see languages.go), as the page shows it.
func (e *Env) Load(contentPath string) (*model.Model, error) {
	pageModel, err := e.load(e.version(contentPath))
	if err != nil {
		return nil, err
	}
	return e.shown(pageModel), nil
}

// load loads the model at a content path as it is stored.
func (e *Env) load(contentPath string) (*model.Model, error) {
	for _, cand := range e.Site.Candidates(contentPath) {
		if e.unseen(cand) {
			return nil, resource.ErrNotFound
		}
		loaded, err := e.Source.Get(e.Ctx, cand)
		if errors.Is(err, resource.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		return e.parse(loaded)
	}
	return nil, resource.ErrNotFound
}

func (e *Env) resolve(target any) (*model.Model, error) {
	switch t := target.(type) {
	case *model.Model:
		return t, nil
	case string:
		resourcePath, ok := model.ParseRef(t)
		if !ok {
			return nil, resource.ErrNotFound
		}
		return e.Load(resourcePath)
	}
	return nil, fmt.Errorf("unsupported render target %T", target)
}

// Render embeds another model in a view (e.g. a teaser in a list).
// Missing targets produce empty output instead of an error (protection against broken links). A page in another
// language than the one around it (a list shows one where its language falls back to others, see gather) renders in
// its own language, and the first element of its view says so (lang="en", see withLang).
func (e *Env) Render(target any, view string) (template.HTML, error) {
	if e.depth >= e.r.MaxDepth {
		return "", fmt.Errorf("max render depth (%d) exceeded", e.r.MaxDepth)
	}
	pageModel, err := e.resolve(target)
	if errors.Is(err, resource.ErrNotFound) {
		return "", nil
	}
	if errors.Is(err, model.ErrInvalid) { // a broken linked model must not drag the page down with it
		slog.Warn("embedded model is invalid and was left out", "site", e.Site.Name, "err", err)
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !e.online(pageModel) {
		return "", nil // off the net: as if it were not there
	}
	handler := e.r.Lookup(e, view, pageModel)
	if handler == nil {
		return "", nil
	}
	embedded, lang := e.child(), e.langOf(pageModel)
	if lang != "" {
		embedded.Lang, embedded.Settings = lang, e.settingsIn(lang)
	}
	out, err := handler.Handle(embedded, view, pageModel)
	if err != nil {
		return "", err
	}
	if out.Status != 200 {
		return "", nil
	}
	body := string(out.Body)
	if lang != "" {
		body = withLang(body, lang)
	}
	return template.HTML(body), nil //nolint:gosec // G203: the output comes from html/template, already escaped
}

// URL returns the public path of a model or "ref:/…" (with its anchor: "ref:/page#name"); for a
// target that does not (or no longer) exist, or that is a record without an address of its own (see Record), "" ->
// templates leave the link out.
func (e *Env) URL(target any) string {
	anchor := ""
	if s, ok := target.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "ref:") {
		if ref, name, found := strings.Cut(s, "#"); found {
			target, anchor = ref, "#"+name
		}
	}
	pageModel, err := e.resolve(target)
	if err != nil || !e.online(pageModel) || e.Record(pageModel) {
		return ""
	}
	resourcePath, ok := e.Site.PublicPath(pageModel.Path)
	if !ok {
		return ""
	}
	return e.href(resourcePath) + anchor
}

// sortDate is the moment a page is sorted by: its meta.date, a date with or without a time (a date alone is the start
// of its day, so it comes after the pages of that day with a time), read in the time zone of the site; false when it
// has none that can be read. Newest first means a page without a date comes last.
func sortDate(pageModel *model.Model, loc *time.Location) (time.Time, bool) {
	moment, _, ok := model.ParseTime(pageModel.Meta["date"], loc)
	return moment, ok
}

// siteDir is the resource path of a folder of the site. The content path is cleaned as an address of the site first, so
// a list source such as "../blog" stays inside this site and cannot read another one (path.Join alone would climb out
// of the root).
func (e *Env) siteDir(contentPath string) string {
	return path.Join(e.Site.Root, path.Clean("/"+contentPath))
}

// Children lists the models directly below a content path
// (without index and without hidden "_"/"." entries), newest first (by meta.date; a page without a date comes last).
func (e *Env) Children(contentPath string, limit int) ([]*model.Model, error) {
	return e.children(contentPath, "", limit)
}

// Articles is Children limited to pages of the type "article": what an article overview and the element "article-list"
// show. A folder page or an event in the same folder is not an article and is left out (before the limit is applied).
func (e *Env) Articles(contentPath string, limit int) ([]*model.Model, error) {
	return e.children(contentPath, "article", limit)
}

// ArticlesBelow is Articles for a folder and every folder below it, newest first: the latest articles of a whole site
// ("/") or of a part of it, as the front page of a newspaper lists them across its sections. It reads the folders down
// to eight levels whenever it renders, so it belongs on a page or two (a front page), not in every list.
func (e *Env) ArticlesBelow(contentPath string, limit int) ([]*model.Model, error) {
	out, err := e.gather(contentPath, func(folder string, found *[]*model.Model) error {
		return e.articlesBelow(folder, 0, found)
	})
	if err != nil {
		return nil, err
	}
	e.sortNewest(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// belowDepth is how many levels of folders ArticlesBelow reads below the folder it is given.
const belowDepth = 8

// articlesBelow adds the articles of the folder at the content path, and of the folders below it, to out.
func (e *Env) articlesBelow(contentPath string, depth int, out *[]*model.Model) error {
	if err := e.listFolder(contentPath, "article", out); err != nil {
		return err
	}
	if depth == belowDepth {
		return nil
	}
	dir := e.siteDir(contentPath)
	entries, err := e.Source.List(e.Ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir || strings.HasPrefix(entry.Name, "_") || strings.HasPrefix(entry.Name, ".") ||
			dir == e.Site.Root && e.Site.IsLanguageFolder(entry.Name) {
			continue
		}
		if err := e.articlesBelow(path.Join(contentPath, entry.Name), depth+1, out); err != nil {
			return err
		}
	}
	return nil
}

// ChildrenOfType is Children limited to pages of one type, e.g. {{.Env.ChildrenOfType "team-member" "/team" 0}} in a
// template of an extension. The limit counts only pages of that type.
func (e *Env) ChildrenOfType(typ, contentPath string, limit int) ([]*model.Model, error) {
	return e.children(contentPath, typ, limit)
}

// Parent is the page at the nearest address above a page: for /programm/musik/konzert the page /programm/musik, and if
// there is none (a folder without an index page, such as /programm/musik/2025), the one above that, up to the home
// page of its language (above /en/program comes /en, never /). nil for the home page, for a target that does not
// exist, and where no page lies above. A page above that is broken is passed over like a missing one. Themes use it to
// show what a page belongs to, e.g. the working group whose folder holds an event:
//
//	{{with .Env.Parent .Model}}<a href="{{$.Env.URL .}}">{{.Title}}</a>{{end}}
func (e *Env) Parent(target any) (*model.Model, error) {
	pageModel, err := e.resolve(target)
	if errors.Is(err, resource.ErrNotFound) || errors.Is(err, model.ErrInvalid) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	publicPath, ok := e.Site.PublicPath(pageModel.Path)
	root := e.Site.LanguageRoot(e.Site.LanguageOf(publicPath)) // the home page of a language has no page above it
	for ok && publicPath != "/" && publicPath != root {
		publicPath = path.Dir(publicPath)
		parent, err := e.load(publicPath)
		if errors.Is(err, model.ErrInvalid) || errors.Is(err, resource.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		shown := e.shown(parent)
		if !e.online(shown) {
			continue // off the net: passed over like a missing one
		}
		return shown, nil
	}
	return nil, nil
}

// Ancestors are the pages above a page (see Parent), from the home page down to the nearest: the trail of a breadcrumb
// navigation.
func (e *Env) Ancestors(target any) ([]*model.Model, error) {
	var out []*model.Model
	for {
		parent, err := e.Parent(target)
		if err != nil {
			return nil, err
		}
		if parent == nil {
			break
		}
		out = append(out, parent)
		target = parent
	}
	slices.Reverse(out)
	return out, nil
}

// children are the pages directly in the folder at a content path, of one type ("" any), as a list in the language of
// the render shows them (see gather), the newest first, at most limit (0 all).
func (e *Env) children(contentPath, typ string, limit int) ([]*model.Model, error) {
	out, err := e.gather(contentPath, func(folder string, found *[]*model.Model) error {
		return e.listFolder(folder, typ, found)
	})
	if err != nil {
		return nil, err
	}
	e.sortNewest(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// listFolder adds the pages directly in the folder at a content path, of one type ("" any), to out: those a list shows
// (see inList), without the index page of the folder.
func (e *Env) listFolder(contentPath, typ string, out *[]*model.Model) error {
	dir := e.siteDir(contentPath)
	entries, err := e.Source.List(e.Ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, en := range entries {
		if strings.HasPrefix(en.Name, "_") || strings.HasPrefix(en.Name, ".") ||
			dir == e.Site.Root && e.Site.IsLanguageFolder(en.Name) {
			continue
		}
		var cand string
		switch {
		case en.IsDir:
			cand = path.Join(dir, en.Name, "index.yaml")
		case model.IsModelFile(en.Name) && strings.TrimSuffix(strings.TrimSuffix(en.Name, ".yaml"), ".yml") != "index":
			cand = path.Join(dir, en.Name)
		default:
			continue
		}
		loaded, err := e.Source.Get(e.Ctx, cand)
		if err != nil {
			continue
		}
		pageModel, err := e.parse(loaded)
		if err != nil || typ != "" && pageModel.Type != typ {
			continue
		}
		if shown, ok := e.inList(pageModel); ok {
			*out = append(*out, shown)
		}
	}
	return nil
}

// sortNewest sorts pages the newest first (by meta.date, to the minute where it has a time; a page without a date
// comes last), then by title.
func (e *Env) sortNewest(pages []*model.Model) {
	loc := e.Site.Location()
	sort.SliceStable(pages, func(i, j int) bool {
		di, iDated := sortDate(pages[i], loc)
		dj, jDated := sortDate(pages[j], loc)
		switch {
		case iDated != jDated:
			return iDated
		case iDated && !di.Equal(dj):
			return di.After(dj)
		}
		return pages[i].Title < pages[j].Title
	})
}

// Editing reports whether the page is currently being rendered for direct editing (editorial UI only).
// Templates use it for placeholders of empty fields: {{if .Env.Editing}}…{{end}}.
func (e *Env) Editing() bool { return e.Edit }

// MarkFields lets the render mark the fields and content elements of the page (Field, ElementAttrs) as while editing,
// without anything else of the editor: the page as visitors see it, in which the accessibility check tells what lies in
// the content of the page from what the theme shows around it (see package a11y). The pages it shows inside it carry no
// marks, nor do the elements it inherits, which are marked with the page they come from instead.
func (e *Env) MarkFields() { e.marks = true }

var (
	fieldPath  = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)
	fieldKinds = map[string]bool{
		"text":       true,
		"plain":      true,
		"blocks":     true,
		"image":      true,
		"select":     true,
		"date":       true,
		"datetime":   true,
		"url":        true,
		"value":      true,
		"references": true,
		"list":       true,
	}
)

// Field marks an element as directly editable: <h1{{.Env.Field "title" "text"}}>.
// path is the field path in the model ("title", "fields.body", "fields.items.0.label"), kind the type:
//
//	text        single-line text
//	plain       multi-line text without markup (line breaks are kept)
//	blocks      paragraphs, headings (##, ###), quotes (>) and lists (-) as with {{blocks}}
//	image       reference to a medium (ref:/media/…); applies to the <img> itself or a container. Its description
//	            (the field <name>_alt, or alt beside image) is edited along with it, so it needs no mark of its own;
//	            in a translation, which shows the image of its original, the mark is that of the description alone
//	select      one of the options of the field ("part-time"), whatever the element shows of it ("Teilzeit")
//	date        a date (2026-11-30), however the element shows it
//	datetime    a date with a time, or a date alone; a field that must not be before it (not_before, the end of an
//	            event) is edited along with it, so one element can show both
//	url         a link (https://…, mailto:…, tel:…, ref:/…); the element may be the link itself
//	value       the value of a field of another type, however the element shows it: a text of several lines with
//	            one entry per line as a list, tags, a text inside a sentence ("applies to {scope}"), a number
//	            ("Episode 3"), yes or no
//	references  a list of pages and files (a field "references"), however the element shows them: say a section
//	            of cards, whose links then do not lead away; its entries are marked with ListItem
//	list        a list of entries (a field "list"), however the element shows them: its entries are marked with
//	            ListItem, and the values in them with Field ("fields.members.2.role")
//
// select, date, datetime, url and value are values the page does not show as they are stored: a click opens a small
// form with the input of the field (its definition in the type of the page or of the content element), and the
// page then shows the new value as the template renders it. A list of references is edited as the content elements
// are: a toolbar on every entry, buttons at its end that add one or open the whole list in that small form; so is a
// list of entries, whose entries a small form of their fields adds and changes. Optionally a placeholder text for
// empty fields follows. Outside direct editing (that is, in particular live) Field returns nothing: the delivered HTML
// does not change; nor does it for a field a translation shows as its original has it (see SetPage), which is edited
// in the original, nor for which entries a list has there. A text of an entry of a list the translation has of its own
// is marked with its place in the translation (see ownPath).
func (e *Env) Field(path, kind string, placeholder ...string) template.HTMLAttr {
	if !(e.Edit || e.marks) || !fieldPath.MatchString(path) || !fieldKinds[kind] {
		return ""
	}
	own, editable := e.ownPath(path)
	if !editable && kind == "image" {
		return e.descriptionMark(path)
	}
	if !editable {
		return ""
	}
	attributes := ` data-camus-field="` + own + `" data-camus-kind="` + kind + `"`
	if !e.Edit {
		return template.HTMLAttr(attributes) //nolint:gosec // G203: the path matches fieldPath, the kind is known
	}
	if kind == "references" || kind == "list" {
		attributes += e.listMark(path)
	}
	if len(placeholder) > 0 && placeholder[0] != "" {
		attributes += ` data-camus-placeholder="` + html.EscapeString(placeholder[0]) + `"`
	}
	if lang := e.fallbacks[path]; lang != "" { // shown as in another language until it is translated
		attributes += ` data-camus-fallback="` + html.EscapeString(lang) + `"`
	}
	return template.HTMLAttr(attributes) //nolint:gosec // G203: the path matches fieldPath, the placeholder is escaped
}

// descriptionMark marks an image a translation shows as its original has it with the field of its description, which
// the translation has of its own ("fields.image_alt" for "fields.image"), as the kind "image-alt": a click on the image
// changes the description there, and the image in the original. The mark says where the image lies in the original
// (data-camus-image), for what the form offers to describe it with. Nothing where the page shows no image or the type
// gives it no description of its own, and nothing for the accessibility check, for which the image stays the
// original's.
func (e *Env) descriptionMark(imagePath string) template.HTMLAttr {
	steps := strings.Split(imagePath, ".")
	if !e.Edit || steps[0] != "fields" || isEmptyValue(e.shownValueAt(imagePath)) {
		return ""
	}
	names := []string{steps[len(steps)-1] + "_alt"}
	if names[0] == "image_alt" {
		names = append(names, "alt") // as model.MediaUses reads it
	}
	for _, name := range names {
		steps[len(steps)-1] = name
		own, editable := e.ownPath(strings.Join(steps, "."))
		if !editable || len(steps) == 2 && !e.hasField(name) { // ownPath knows the fields of the entries of a list only
			continue
		}
		//nolint:gosec // G203: the paths match fieldPath
		return template.HTMLAttr(` data-camus-field="` + own + `" data-camus-kind="image-alt" data-camus-image="` +
			imagePath + `"`)
	}
	return ""
}

// hasField says whether the type of the page being rendered defines a text field of that name.
func (e *Env) hasField(name string) bool {
	def, _ := e.registry().Type(e.shownPage.Type)
	return slices.ContainsFunc(def.Fields, func(field schema.FieldDef) bool {
		return field.Name == name && field.Type == "text"
	})
}

// listMark carries the list under path of the page being rendered into its mark (data-camus-value, as JSON), so that
// the editor knows it without asking the server; nothing where the page has none there.
func (e *Env) listMark(path string) string {
	list, ok := e.shownValueAt(path).([]any)
	if !ok {
		return ""
	}
	data, err := json.Marshal(list)
	if err != nil {
		return ""
	}
	return ` data-camus-value="` + html.EscapeString(string(data)) + `"`
}

// shownValueAt is the value the page being rendered shows under path, nil where it has none. The path leads to a field
// of the page ("fields.related"), of its metadata, or of one of its content elements, also inside columns
// ("fields.elements.2.images").
func (e *Env) shownValueAt(path string) any {
	if e.shownPage == nil {
		return nil
	}
	section, rest, _ := strings.Cut(path, ".")
	var node any = map[string]map[string]any{"fields": e.shownPage.Fields, "meta": e.shownPage.Meta}[section]
	for _, step := range strings.Split(rest, ".") {
		switch value := node.(type) {
		case map[string]any:
			node = value[step]
		case []any:
			index, err := strconv.Atoi(step)
			if err != nil || index < 0 || index >= len(value) {
				return nil
			}
			node = value[index]
		default:
			return nil
		}
	}
	return node
}

// ListItem marks one entry of a list that Field marks as "references" or "list", so that the editor gives it a toolbar
// of its own in the page (drag it elsewhere, move it, take it out; change the fields of an entry of a list), as it does
// for a content element:
//
//	{{range $i, $ref := .Model.Fields.related}}
//	  <div{{$.Env.ListItem "fields.related" $i}}>{{$.Env.Render $ref "card"}}</div>
//	{{end}}
//	<ul{{.Env.Field "fields.members" "list"}}>{{range $i, $member := .Model.Fields.members}}
//	  <li{{$.Env.ListItem "fields.members" $i}}>
//	    <b{{$.Env.Field (printf "fields.members.%d.name" $i) "text"}}>{{$member.name}}</b>
//	  </li>
//	{{end}}</ul>
//
// The mark belongs on an element the template writes itself around each entry, also where the entry shows nothing (a
// page that is not there): the editor counts the entries by their marks, and shows what is missing in its place.
// Outside direct editing, and for a field a translation shows as its original has it, ListItem returns nothing.
func (e *Env) ListItem(path string, index int) template.HTMLAttr {
	if !e.Edit || !fieldPath.MatchString(path) || index < 0 || e.isShared(path) {
		return ""
	}
	//nolint:gosec // G203: the path matches fieldPath
	return template.HTMLAttr(` data-camus-item="` + path + "." + strconv.Itoa(index) + `"`)
}
