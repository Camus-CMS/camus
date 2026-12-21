package pipeline

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// ---- Phase 1: Authz ---------------------------------------------------------

// Authz finds out who makes the request and refuses it if they may not see what it asks for. The editorial and the
// audit server require one of their roles for everything (Roles); the live server asks the metadata of the pages and
// files (see package access).
type Authz struct {
	Policy *authz.Policy
	// Roles: one of them is required for every page and file (editorial: editor, audit: auditor); nil on the live
	// server.
	Roles []string
	// Also lets through whoever it says yes to besides Roles (nil: nobody; the preview of the releases on the
	// editorial server: whoever decides about requests).
	Also func(*authz.Principal) bool
	// SitePeople: a site with people of its own shows itself to them alone (the editorial server, see
	// site.Site.Admits); to everybody else it is not there.
	SitePeople bool
}

// Name names the phase in logs.
func (*Authz) Name() string { return "authz" }

// Wrap runs the check before the phases after it.
func (a *Authz) Wrap(next Handler) Handler { return pass(a.Run, next) }

// Run sets reqCtx.Principal and reqCtx.Public and refuses the request (or sends a browser to the login) when it is not
// allowed.
func (a *Authz) Run(reqCtx *Context) error {
	reqCtx.Principal = a.Policy.Authenticate(reqCtx.R)
	allowed := func(who *authz.Principal) bool { return who.HasAny(a.Roles...) || a.Also != nil && a.Also(who) }
	if a.Roles == nil {
		settings, err := a.settings(reqCtx)
		if err != nil {
			return err
		}
		allowed = func(who *authz.Principal) bool {
			for _, setting := range settings {
				if !setting.Allows(who) {
					return false
				}
			}
			return true
		}
	}
	reqCtx.Public = allowed(nil)
	if allowed(reqCtx.Principal) {
		if a.SitePeople && !reqCtx.Site.Admits(reqCtx.Principal) {
			return Errorf(http.StatusNotFound, "unknown site")
		}
		return nil
	}
	if g := GrantFrom(reqCtx.R.Context()); g != nil && a.Roles == nil {
		// what the grant covers and the files its pages use, whatever the settings say; nothing else (see Grant)
		_, contentPath := splitView(reqCtx.Path)
		if covered(reqCtx, g, contentPath) || g.Uses(reqCtx, reqCtx.Path) {
			return nil
		}
		return &outsideError{path: contentPath}
	}
	if reqCtx.Principal == nil || reqCtx.Principal.MustChangePassword {
		if target, ok := a.Policy.LoginRedirect(reqCtx.R); ok { // browser: to the login page instead of "401"
			e := Errorf(http.StatusFound, "login required")
			e.Header = http.Header{"Location": {target}}
			return e
		}
		return Errorf(http.StatusUnauthorized, "authentication required")
	}
	return Errorf(http.StatusForbidden, "forbidden")
}

// settings are the settings of access that decide about the address of the request. A setting protects a page under
// every address that shows it: "/intranet.json" and "/intranet.html" are "/intranet" in another view, and a
// translation of it (/en/intranet, or a page below that) is the original in another language. Theme assets and the
// files of the library are there for everybody.
func (a *Authz) settings(reqCtx *Context) ([]access.Who, error) {
	if strings.HasPrefix(reqCtx.Path, assetPrefix) || strings.HasPrefix(reqCtx.Path, site.LibraryPath+"/") {
		return nil, nil
	}
	if isQuery(reqCtx.R) {
		return nil, nil // anybody may ask; the answer holds the pages they may see (see render.Query)
	}
	index, err := reqCtx.Access()
	if err != nil {
		return nil, err
	}
	translations, err := reqCtx.Translations()
	if err != nil {
		return nil, err // without the index nothing says which settings protect a translation
	}
	_, contentPath := splitView(reqCtx.Path)
	settings := []access.Who{index.Of(reqCtx.Path).Who}
	for _, address := range []string{contentPath, translations.Address(contentPath)} {
		if address != reqCtx.Path {
			settings = append(settings, index.Of(address).Who)
		}
	}
	return settings, nil
}

// Shows says whether the settings of access let who see a page (see Gate). The editorial and the audit server show
// every page to whom they let in at all. Under a grant the pages it covers are shown, and of the others only those that
// are live (see Grant).
func (a *Authz) Shows(reqCtx *Context, who *authz.Principal, publicPath, resourcePath string) bool {
	if a.Roles != nil && who != nil {
		return who.HasAny(a.Roles...) && (!a.SitePeople || reqCtx.Site.Admits(who))
	}
	grant := GrantFrom(reqCtx.R.Context())
	if grant != nil && a.Roles == nil && covered(reqCtx, grant, publicPath) {
		return true
	}
	index, err := reqCtx.Access()
	if err != nil || !index.Of(publicPath).Who.Allows(who) {
		return false
	}
	return grant == nil || a.Roles != nil || grant.Live(reqCtx.R.Context(), resourcePath)
}

// ---- Phase: Sight -------------------------------------------------------------

// Sight keeps the hidden parts of a site out of sight of everybody who does not see them on the editorial server (see
// site.Site.Sees), as the sites are now: what lies there answers 404 to them, and the lists of a render leave it out
// (see Gate), so that a render is kept for those who see the same parts alone (see Cache). The working tree hides it
// from them anyway (see workspace.Switch); a release, which the editorial server shows to whoever decides about a
// request, does not. It comes after Translate, which finds the page or file of the address.
type Sight struct {
	Sites site.Provider
}

// Name names the phase in logs.
func (Sight) Name() string { return "sight" }

// Wrap runs the check before the phases after it.
func (s Sight) Wrap(next Handler) Handler { return pass(s.Run, next) }

// Run refuses a page or a file who asks does not see, and notes which hidden parts of the site they see. Under a grant
// nobody is signed in, and nobody sees everything: the request sees what the viewer of the grant sees.
func (s Sight) Run(reqCtx *Context) error {
	reg := s.Sites.Registry()
	who := reqCtx.Principal
	if g := GrantFrom(reqCtx.R.Context()); g != nil {
		who = g.Viewer()
	}
	if reqCtx.ResourcePath != "" && reg.Unseen(who, reqCtx.ResourcePath) {
		return Errorf(http.StatusNotFound, "not found")
	}
	if current := reg.Site(reqCtx.Site.Name); current != nil {
		reqCtx.sight = current.SeenHidden(who)
		if current.HidesFrom(who) {
			reqCtx.unseen = func(resourcePath string) bool { return reg.Unseen(who, resourcePath) }
		}
	}
	return nil
}

// Shows says whether who sees the page (see Gate).
func (s Sight) Shows(_ *Context, who *authz.Principal, _, resourcePath string) bool {
	return resourcePath == "" || !s.Sites.Registry().Unseen(who, resourcePath)
}

// ---- Phase: Offline -----------------------------------------------------------

// Offline takes the pages off the net whose time for it has come (meta.offline_at, see model.OfflineField, or
// offline_at in the metadata of a folder they lie in, or of the settings of the site), without a publish: their
// addresses answer 410 Gone in every view, to a browser with the not-found page of the site, and the sitemap and the
// search leave them out (see Gate); the renders leave them out of their lists and links (see render.Env.SetOffline).
// The files of such a folder go with it, image variants and all, no cache keeps them beyond that time (see
// Dispatcher.serveMedia), and the pages elsewhere no longer show or link them. That is the live server, and the audit
// server at the time it shows; the editorial server has no such phase, and its editors see the page, to move its time
// or take it off. A translation goes with its original. The phase comes after Translate, which finds the page or file
// of the address.
type Offline struct{}

// Name names the phase in logs.
func (Offline) Name() string { return "offline" }

// Wrap runs the check before the phases after it.
func (o Offline) Wrap(next Handler) Handler { return pass(o.Run, next) }

// Run refuses a page or a file that is off the net at the time of the request.
func (Offline) Run(reqCtx *Context) error {
	address, ok := "", false
	switch reqCtx.Kind {
	case KindModel:
		address, ok = reqCtx.Site.PublicPath(reqCtx.ResourcePath)
	case KindMedia:
		address, ok = reqCtx.Site.Rel(reqCtx.ResourcePath)
	}
	if !ok || !reqCtx.offline(address) {
		return nil
	}
	reqCtx.gone = true
	return Errorf(http.StatusGone, "no longer available")
}

// Shows says whether the page is on the net at the time of the request, for anybody (see Gate).
func (Offline) Shows(reqCtx *Context, _ *authz.Principal, publicPath, _ string) bool {
	return !reqCtx.offline(publicPath)
}

// OfflineAt is from when the page or file at an address of the site is off the net: its own time or that of a folder
// it lies in (see access.Index.Offline), for a translation also that of its original and of the folders the original
// lies in, whichever comes first; zero for what stays.
func (c *Context) OfflineAt(publicPath string) time.Time {
	index, err := c.Access()
	if err != nil || index == nil {
		return time.Time{}
	}
	at := index.Offline(publicPath)
	if translations, err := c.Translations(); err == nil {
		if original := translations.Address(publicPath); original != publicPath {
			at = earliest(at, index.Offline(original))
		}
	}
	return at
}

// earliest is the earlier of two times, where zero is none.
func earliest(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}

// takesOffline says whether the pipeline takes pages off the net at their time: it has the phase Offline.
func (c *Context) takesOffline() bool {
	for _, g := range c.gates {
		if _, ok := g.(Offline); ok {
			return true
		}
	}
	return false
}

// offline says whether the page at an address is off the net at the time of the request.
func (c *Context) offline(publicPath string) bool {
	at := c.OfflineAt(publicPath)
	return !at.IsZero() && !c.Now.Before(at)
}

// ---- Phase 2: Path-Translation ----------------------------------------------

// Translate translates host + path into a resource path:
// site root + path (+ .yaml or /index.yaml). The extensions .json/.ics/.rss/.html choose the view.
//
// Paths below /assets/ are reserved: they serve the static files of the
// themes of the site (theme directory assets/). So are the paths below /lib/: they serve the media files of the library
// (site.LibraryDir), the same on every site. /robots.txt, /sitemap.xml and its parts are made from the pages of the
// site (KindSiteFile, see render.IsSiteFile), unless the site has a file of that name itself.
type Translate struct {
	Themes *theme.Manager
	Media  *media.Policy
}

// Name names the phase in logs.
func (Translate) Name() string { return "translate" }

// Wrap translates the path before the phases after it.
func (t Translate) Wrap(next Handler) Handler { return pass(t.Run, next) }

const assetPrefix = "/assets/"

// splitView splits a public path into the view its extension chooses and the path of the content: "/a.json" → ("api",
// "/a"), "/a.ics" → ("ics", "/a"), "/a.rss" → ("rss", "/a"), "/a.js" → ("script", "/a"), "/a.html" → ("", "/a"). Authz
// and Translate split the same way, so that a rule on "/a" covers "/a.json".
func splitView(publicPath string) (viewHint, contentPath string) {
	contentPath = publicPath
	switch {
	case strings.HasSuffix(publicPath, ".json"):
		viewHint, contentPath = "api", strings.TrimSuffix(publicPath, ".json")
	case strings.HasSuffix(publicPath, ".ics"):
		viewHint, contentPath = "ics", strings.TrimSuffix(publicPath, ".ics")
	case strings.HasSuffix(publicPath, ".rss"):
		viewHint, contentPath = "rss", strings.TrimSuffix(publicPath, ".rss")
	case strings.HasSuffix(publicPath, ".js"):
		viewHint, contentPath = "script", strings.TrimSuffix(publicPath, ".js")
	case strings.HasSuffix(publicPath, ".html"):
		contentPath = strings.TrimSuffix(publicPath, ".html")
	}
	if contentPath == "" {
		contentPath = "/"
	}
	return viewHint, contentPath
}

// Run turns the public path into the resource path of a model, a media file or a theme asset (see Translate).
func (t Translate) Run(reqCtx *Context) error {
	if isQuery(reqCtx.R) {
		// no page or file of its own, it asks for many, at its address among the functions, which lies in no folder of
		// a language (see Engine.Query)
		reqCtx.Kind, reqCtx.Path = KindQuery, path.Clean(reqCtx.R.URL.Path)
		return nil
	}
	if strings.HasPrefix(reqCtx.Path, assetPrefix) {
		return t.asset(reqCtx)
	}
	if rest, ok := strings.CutPrefix(reqCtx.Path, site.LibraryPath+"/"); ok {
		return t.library(reqCtx, "/"+rest)
	}
	var resourcePath string
	reqCtx.ViewHint, resourcePath = splitView(reqCtx.Path)
	reqCtx.ContentPath = resourcePath
	for _, cand := range reqCtx.Site.Candidates(resourcePath) {
		ok, err := reqCtx.Source.Exists(reqCtx.R.Context(), cand)
		if err != nil && !errors.Is(err, resource.ErrNotFound) {
			return err
		}
		if ok {
			reqCtx.ResourcePath = cand
			return nil
		}
	}
	if found, err := t.media(reqCtx); found || err != nil {
		return err
	}
	if path.Dir(reqCtx.Path) == "/" && render.IsSiteFile(path.Base(reqCtx.Path)) {
		reqCtx.Kind, reqCtx.ResourcePath = KindSiteFile, path.Join(reqCtx.Site.Root, reqCtx.Path)
		return nil
	}
	if found, err := t.below(reqCtx, resourcePath); found || err != nil {
		return err
	}
	return Errorf(http.StatusNotFound, "not found")
}

// below finds, for an address that leads to no page or file, a redirect above it that sends on every address below
// it too (fields.below, as for a folder that moved): the nearest page above decides, so a folder that is still there
// keeps its addresses. found says whether there is one; the request is then that of the redirect, with the rest of
// the address after its own (reqCtx.below), which its target gets.
func (t Translate) below(reqCtx *Context, contentPath string) (found bool, err error) {
	if reqCtx.ViewHint != "" {
		return false, nil
	}
	ctx := reqCtx.R.Context()
	for dir := path.Dir(contentPath); dir != "/" && dir != "."; dir = path.Dir(dir) {
		for _, cand := range reqCtx.Site.Candidates(dir) {
			loaded, err := reqCtx.Source.Get(ctx, cand)
			if errors.Is(err, resource.ErrNotFound) {
				continue
			}
			if err != nil {
				return false, err
			}
			pageModel, err := model.Parse(cand, loaded.Data)
			if err != nil || pageModel.Type != render.RedirectType {
				return false, nil //nolint:nilerr // a page above that is no redirect keeps the address not found
			}
			if below, _ := pageModel.Fields["below"].(bool); !below {
				return false, nil
			}
			reqCtx.ResourcePath, reqCtx.below = cand, strings.TrimPrefix(contentPath, dir)
			return true, nil
		}
	}
	return false, nil
}

// media: if there is no model, the path is looked up as a file in the site root (found says whether it is there).
// Models (.yaml) are never served raw, and only allowed file types.
func (t Translate) media(reqCtx *Context) (found bool, err error) {
	if reqCtx.Path == "/" || model.IsModelFile(reqCtx.Path) || !t.Media.Allowed(reqCtx.Path) {
		return false, nil
	}
	full := path.Join(reqCtx.Site.Root, reqCtx.Path)
	ok, err := reqCtx.Source.Exists(reqCtx.R.Context(), full)
	if err != nil || !ok {
		return false, err
	}
	reqCtx.Kind, reqCtx.ResourcePath = KindMedia, full
	return true, nil
}

// library: a media file of the library (rel: its path in the library). Like the media of a site, only allowed file
// types and never a model.
func (t Translate) library(reqCtx *Context, rel string) error {
	if model.IsModelFile(rel) || !t.Media.Allowed(rel) {
		return Errorf(http.StatusNotFound, "not found")
	}
	full := path.Join(site.LibraryDir, rel)
	ok, err := reqCtx.Source.Exists(reqCtx.R.Context(), full)
	switch {
	case err != nil && !errors.Is(err, resource.ErrNotFound):
		return err
	case !ok:
		return Errorf(http.StatusNotFound, "not found")
	}
	reqCtx.Kind, reqCtx.ResourcePath = KindMedia, full
	return nil
}

func (t Translate) asset(reqCtx *Context) error {
	ctx := reqCtx.R.Context()
	res, err := t.Themes.Resolve(ctx, reqCtx.Source, reqCtx.Site)
	if err != nil {
		return Errorf(http.StatusInternalServerError, "theme error: %v", err)
	}
	relativePath := strings.TrimPrefix(reqCtx.Path, "/assets")
	ok, err := res.Theme.HasAsset(ctx, reqCtx.Source, relativePath)
	if err != nil {
		return err
	}
	if !ok {
		return Errorf(http.StatusNotFound, "not found")
	}
	reqCtx.Kind, reqCtx.Theme, reqCtx.AssetPath = KindAsset, res, relativePath
	reqCtx.ResourcePath = res.Theme.AssetResourcePath(relativePath)
	return nil
}

// ---- Phase 3: Request-Blocker -----------------------------------------------

// Blocker refuses requests with a method that is not allowed, a path that is too long or a resource path that a
// pattern denies.
type Blocker struct {
	Methods    []string
	MaxPathLen int
	Deny       []*regexp.Regexp // against the resource path
}

// NewBlocker creates a blocker; deny holds regular expressions for the resource paths to refuse.
func NewBlocker(methods []string, maxPathLen int, deny []string) (*Blocker, error) {
	blocker := &Blocker{Methods: methods, MaxPathLen: maxPathLen}
	for _, d := range deny {
		re, err := regexp.Compile(d)
		if err != nil {
			return nil, fmt.Errorf("blocker deny pattern %q: %w", d, err)
		}
		blocker.Deny = append(blocker.Deny, re)
	}
	return blocker, nil
}

// Name names the phase in logs.
func (*Blocker) Name() string { return "blocker" }

// Wrap runs the check before the phases after it.
func (b *Blocker) Wrap(next Handler) Handler { return pass(b.Run, next) }

func hidden(resourcePath string) bool {
	for _, segment := range strings.Split(resourcePath, "/") {
		if strings.HasPrefix(segment, ".") || strings.HasPrefix(segment, "_") {
			return true
		}
	}
	return false
}

// Run refuses the request if the method, the length of the path or the resource path is not allowed.
func (b *Blocker) Run(reqCtx *Context) error {
	allowed := false
	for _, m := range b.Methods {
		if m == reqCtx.R.Method {
			allowed = true
		}
	}
	if !allowed {
		e := Errorf(http.StatusMethodNotAllowed, "method not allowed")
		e.Header = http.Header{"Allow": {strings.Join(b.Methods, ", ")}}
		return e
	}
	if b.MaxPathLen > 0 && len(reqCtx.R.URL.Path) > b.MaxPathLen {
		return Errorf(http.StatusRequestURITooLong, "path too long")
	}
	for _, r := range reqCtx.R.URL.Path {
		if r < 0x20 || r == 0x7f {
			return Errorf(http.StatusBadRequest, "invalid characters in path")
		}
	}
	// Internal areas (_partials, .git, …) are never public; 404 instead of 403,
	// so as not to give away their existence.
	if hidden(reqCtx.Path) {
		return Errorf(http.StatusNotFound, "not found")
	}
	if reqCtx.Kind == KindModel {
		relativePath, _ := reqCtx.Site.Rel(reqCtx.ResourcePath)
		if hidden(path.Clean(relativePath)) {
			return Errorf(http.StatusNotFound, "not found")
		}
	}
	if b.denies(reqCtx.ResourcePath) {
		return Errorf(http.StatusNotFound, "not found")
	}
	return nil
}

func (b *Blocker) denies(resourcePath string) bool {
	for _, re := range b.Deny {
		if re.MatchString(resourcePath) {
			return true
		}
	}
	return false
}

// Shows says whether the blocker lets a page through, for anybody: not hidden, not denied by a pattern (see Gate).
func (b *Blocker) Shows(_ *Context, _ *authz.Principal, publicPath, resourcePath string) bool {
	return !hidden(publicPath) && !b.denies(resourcePath)
}
