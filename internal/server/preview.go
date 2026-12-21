package server

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/pipeline"
	"github.com/camus-cms/camus/internal/site"
)

const previewCookie = "camus_site"

// previewOverride: in the editorial UI the host normally determines the site. For several sites under one address a
// cookie remembers the site viewed last (set by openHandler for a site without a host of its own, and by the preview),
// so that plain paths (/assets/…, /media/…, /posts/…) on that address are served by the same site. If the host is
// explicitly assigned to a site, the host wins. The preview itself does not depend on it: its links carry the preview
// prefix (see previewHandler).
func previewOverride(sites site.Provider) func(*http.Request, bool) *site.Site {
	return func(r *http.Request, hostMatched bool) *site.Site {
		if st := pipeline.SiteFrom(r.Context()); st != nil {
			return st
		}
		if hostMatched {
			return nil
		}
		if c, err := r.Cookie(previewCookie); err == nil {
			return sites.Registry().Site(c.Value)
		}
		return nil
	}
}

// cookieOnHTML sets the preview cookie only for HTML responses (not for images/assets,
// so that preview images of another site do not switch the page preview); secure where the request came over HTTPS.
type cookieOnHTML struct {
	http.ResponseWriter
	name   string
	secure bool
	done   bool
}

func (c *cookieOnHTML) WriteHeader(code int) {
	if !c.done {
		c.done = true
		if strings.HasPrefix(c.Header().Get("Content-Type"), "text/html") {
			http.SetCookie(
				c.ResponseWriter,
				&http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (requestScheme)
					Name:     previewCookie,
					Value:    c.name,
					Path:     "/",
					HttpOnly: true,
					SameSite: http.SameSiteLaxMode,
					Secure:   c.secure,
				},
			)
		}
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *cookieOnHTML) Write(b []byte) (int, error) {
	if !c.done {
		c.WriteHeader(http.StatusOK)
	}
	return c.ResponseWriter.Write(b)
}

func (c *cookieOnHTML) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// previewHandler serves /_camus/preview/{site}/{path…}: the page {path} of the chosen site
// from the working tree, independent of the host. Every link the page generates (theme files, media, other pages) is
// served under /_camus/preview/{site} as well: otherwise the editorial UI on a host that belongs to another site
// (or to the default site) would load the blog's stylesheet, images and links from that other site. The files of the
// library are there as /_camus/preview/library/{path…}: delivered by the first site, as every site delivers them
// under /lib/.
func previewHandler(engine http.Handler, sites site.Provider, trustForwardedProto bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		registry := sites.Registry()
		name, filePath := r.PathValue("site"), "/"+r.PathValue("path")
		contentSite := registry.Site(name)
		if name == site.LibraryName && len(registry.Sites()) > 0 {
			contentSite, filePath = registry.Sites()[0], site.LibraryPath+filePath
		}
		if contentSite == nil {
			http.Error(w, "unknown site", http.StatusNotFound)
			return
		}
		ctx := pipeline.WithSite(r.Context(), contentSite)
		r2 := r.Clone(pipeline.WithLinkBase(ctx, "/_camus/preview/"+url.PathEscape(contentSite.Name)))
		r2.URL = &url.URL{Path: filePath, RawQuery: r.URL.RawQuery}
		r2.RequestURI = r2.URL.RequestURI()
		engine.ServeHTTP(&cookieOnHTML{
			ResponseWriter: w, name: contentSite.Name, secure: requestScheme(r, trustForwardedProto) == "https",
		}, r2)
	}
}

// releasePreviewHandler serves /_camus/preview-release/{release}/{site}/{path…}: the page {path} of the site as the
// release holds it, with the theme and the sites of that release (the history of a page shows two states side by
// side). Every link the page generates stays under the same prefix, so its theme files, its media and the pages it
// links to come from the same release.
//
// A site that is out of sight of whoever asks now (see site.Site.Admits) is so in every release as well.
func releasePreviewHandler(engine http.Handler, sites site.Provider, policy *authz.Policy) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, name := r.PathValue("release"), r.PathValue("site")
		if current := sites.Registry().Site(name); current != nil && !current.Admits(policy.Authenticate(r)) {
			http.Error(w, "unknown site", http.StatusNotFound)
			return
		}
		ctx := pipeline.WithSiteName(r.Context(), name)
		base := "/_camus/preview-release/" + url.PathEscape(id) + "/" + url.PathEscape(name)
		r2 := r.Clone(pipeline.WithLinkBase(ctx, base))
		query := r.URL.Query()
		query.Set("release", id) // the audit source reads the release from here; the prefix decides, not the query
		query.Del("at")
		r2.URL = &url.URL{Path: "/" + r.PathValue("path"), RawQuery: query.Encode()}
		r2.RequestURI = r2.URL.RequestURI()
		r2.Header.Del("X-Camus-Release")
		engine.ServeHTTP(w, r2)
	}
}

const editCookie = "camus_edit"

// editMode: on the editorial server pages are editable for editors by default, directly in
// the real view at their normal address. Whoever wants to see the plain view switches that
// off; the cookie camus_edit=0 remembers it (it also applies to links inside the page). The
// permission is checked by the pipeline: it is only offered with the role "editor".
func editMode(r *http.Request) (available, active bool) {
	if r.URL.Query().Get("camus-view") == "plain" {
		return false, false // plain preview (e.g. in the editorial UI): nothing is injected
	}
	c, err := r.Cookie(editCookie)
	return true, err != nil || c.Value != "0"
}

// safeLocal only accepts targets on the same site ("/path?x"), never "//host" or "https://…" (see auth.IsLocalPath).
func safeLocal(target string) string {
	if !auth.IsLocalPath(target) {
		return "/"
	}
	return target
}

// editSwitch serves /_camus/edit?mode=on|off&to=<local path>: it switches direct editing on or off and redirects back
// to the page. "on" is the default and only deletes the cookie.
func editSwitch(trustForwardedProto bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie := &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (requestScheme)
			Name: editCookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
			Secure: requestScheme(r, trustForwardedProto) == "https",
		}
		if r.URL.Query().Get("mode") == "off" {
			cookie.Value, cookie.MaxAge = "0", 30*24*3600
		} else {
			cookie.Value, cookie.MaxAge = "", -1
		}
		http.SetCookie(w, cookie)
		w.Header().Set("Cache-Control", "no-store")
		//nolint:gosec // G710: safeLocal keeps the target on this host
		http.Redirect(w, r, safeLocal(r.URL.Query().Get("to")), http.StatusSeeOther)
	}
}

// requireEditor only lets users with the role "editor" through.
func requireEditor(p *authz.Policy, next http.Handler) http.Handler {
	return requireEditorOr(p, nil, next)
}

// requireEditorOr lets users with the role "editor" through, and those also says yes to (nil: nobody else).
func requireEditorOr(policy *authz.Policy, also func(*authz.Principal) bool, next http.Handler) http.Handler {
	return requireRoles(policy, []string{"editor"}, also, next)
}

// requireRoles lets users with one of roles through, and those also says yes to (nil: nobody else); a browser that
// has not signed in goes to the login.
func requireRoles(
	policy *authz.Policy, roles []string, also func(*authz.Principal) bool, next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, err := policy.Require(r, roles...)
		if errors.Is(err, authz.ErrForbidden) && also != nil && also(who) {
			err = nil
		}
		if err != nil {
			if errors.Is(err, authz.ErrUnauthenticated) || errors.Is(err, authz.ErrPasswordChange) {
				if target, ok := policy.LoginRedirect(r); ok { // browser: to the login page
					http.Redirect(w, r, target, http.StatusFound) //nolint:gosec // G710: the login page of the policy
					return
				}
			}
			status := http.StatusForbidden
			if errors.Is(err, authz.ErrUnauthenticated) {
				status = http.StatusUnauthorized
			}
			http.Error(w, err.Error(), status)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// openHandler serves /_camus/open/{site}/{path…}: it opens a page in its real view, at the address the page really has.
//
// A site is normally selected by the request's host name, so the real address of a page includes the site's host
// (http://blog.localtest.me:8080/posts/x). When the editor reached us on another host (typically the one of the
// editorial UI), we redirect to the first concrete host the site is configured with, keeping the scheme and the port of
// the current request. If the request already arrived on one of the site's hosts, or the site has no concrete host
// (none, or only wildcards), we redirect to the plain path and remember the site in a cookie instead (see
// previewOverride). So we do too when the editorial server has an address of its own (ownHost, editorial.own_host): the
// hosts of the sites lead to the live servers there. A page of a language with hosts of its own opens in its folder as
// well: the editorial server keeps the folders (see pipeline.Engine.LanguageHosts).
//
// Where the live server beside it shares the address and every path outside /_camus/ is its own
// (config.Config.SplitsByPath), the page opens in the preview instead, /_camus/preview/{site}/{path…}, whose links stay
// below it.
//
// A site that is out of sight of whoever asks (see site.Site.Admits) is not there.
func openHandler(provider site.Provider, cfg *config.Config) http.HandlerFunc {
	policy, trustForwardedProto, ownHost := &cfg.Authz, cfg.TrustForwardedHost, cfg.Editorial.OwnHost
	belowPreview := cfg.SplitsByPath()
	return func(w http.ResponseWriter, r *http.Request) {
		sites := provider.Registry()
		target := sites.Site(r.PathValue("site"))
		if target == nil || !target.Admits(policy.Authenticate(r)) {
			http.Error(w, "unknown site", http.StatusNotFound)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		pagePath := safeLocal(path.Clean("/" + r.PathValue("path")))
		if r.URL.RawQuery != "" { // what the page is asked for (the overview of the form to subscribe, say) goes along
			pagePath += "?" + r.URL.RawQuery
		}
		if belowPreview {
			//nolint:gosec // G710: safeLocal keeps it below the preview of this host
			http.Redirect(w, r, "/_camus/preview/"+url.PathEscape(target.Name)+pagePath, http.StatusSeeOther)
			return
		}

		// Already on one of the site's own hosts: the plain path is enough.
		if current, explicit := sites.ResolveExplicit(r); explicit && current == target {
			http.Redirect(w, r, pagePath, http.StatusSeeOther) //nolint:gosec // G710: safeLocal keeps it on this host
			return
		}
		if host := firstConcreteHost(target); host != "" && !ownHost {
			http.Redirect( //nolint:gosec // G710: a host of the site (portOf takes digits alone)
				w,
				r,
				requestScheme(r, trustForwardedProto)+"://"+host+portOf(r.Host)+pagePath,
				http.StatusSeeOther,
			)
			return
		}
		// No host to send the editor to: select the site through a cookie on the current host.
		http.SetCookie(
			w,
			&http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (requestScheme)
				Name:     previewCookie,
				Value:    target.Name,
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteLaxMode,
				Secure:   requestScheme(r, trustForwardedProto) == "https",
			},
		)
		http.Redirect(w, r, pagePath, http.StatusSeeOther) //nolint:gosec // G710: safeLocal keeps it on this host
	}
}

// firstConcreteHost returns the first host of a site that is a real name (not a "*.example.com" wildcard), or "".
func firstConcreteHost(contentSite *site.Site) string {
	for _, host := range contentSite.Hosts {
		if host != "" && !strings.HasPrefix(host, "*") {
			return host
		}
	}
	return ""
}

// requestScheme returns "https" when the request arrived over TLS, or (only when we trust the proxy in front of us)
// when the proxy says so in X-Forwarded-Proto; otherwise "http".
func requestScheme(r *http.Request, trustForwardedProto bool) string {
	if r.TLS != nil || (trustForwardedProto && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")) {
		return "https"
	}
	return "http"
}

// portOf returns ":port" for a Host header value that carries a port, or "" (default port, or a port that is no
// number: what follows it would be the host of an address made with it).
func portOf(hostHeader string) string {
	if _, port, err := net.SplitHostPort(hostHeader); err == nil && port != "" &&
		strings.Trim(port, "0123456789") == "" {
		return ":" + port
	}
	return ""
}
