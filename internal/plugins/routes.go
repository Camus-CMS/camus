package plugins

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The routes of the plugins (see plugin.Route): the addresses below /-/plugins/<name>/ of a site that uses a plugin
// (below the prefix of the functions of the site, see site.Site.Functions) at which the plugin answers visitors itself,
// on the live servers. The request goes to the plugin without the cookies and the credentials of the visitor; its
// answer goes back with the headers a page may have, and a document (HTML, XML) in a sandbox, so that it runs no script
// at the address of the site. A live server takes at most
// requests_per_minute requests to the routes of a plugin from one address, and at most maxRoutesAtOnce at once; the
// body of a request may have a mebibyte.

// RouteFunction is where the routes of the plugins lie among the functions of the live server, below the prefix of a
// site (/-/plugins/).
const RouteFunction = "plugins/"

const (
	maxRouteBody    = 1 << 20
	maxRoutesAtOnce = 32
)

// routeHeaders are the headers of a request every route gets (a route names further ones, plugin.Route.Headers), and
// answerHeaders those of its answer the visitor gets.
var (
	routeHeaders  = []string{"Accept", "Accept-Language", "Content-Type", "Origin", "Referer"}
	answerHeaders = []string{
		"Cache-Control", "Content-Disposition", "Content-Language", "Content-Type", "Location", "Retry-After",
	}
)

// routeLimits are the limits of the requests to the routes of a plugin on this server.
type routeLimits struct {
	perMinute int
	busy      chan struct{} // a place for each request under way

	mu     sync.Mutex
	minute time.Time      // the minute the counts are of
	counts map[string]int // the requests of each address in it
}

func newRouteLimits(perMinute int) *routeLimits {
	return &routeLimits{perMinute: perMinute, busy: make(chan struct{}, maxRoutesAtOnce), counts: map[string]int{}}
}

// admit counts a request of the address, and says whether it is within the limit of the minute.
func (l *routeLimits) admit(address string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if minute := now.Truncate(time.Minute); !minute.Equal(l.minute) {
		l.minute, l.counts = minute, map[string]int{}
	}
	l.counts[address]++
	return l.counts[address] <= l.perMinute
}

// Routes answers the requests of visitors to the routes of the plugins (RouteFunction); siteOf is the site of a request
// (nil: none).
func (h *Host) Routes(siteOf func(*http.Request) *site.Site) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, sub, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"+RouteFunction), "/")
		sub = "/" + sub
		plug := h.Plugin(name)
		contentSite := siteOf(r)
		if plug == nil || contentSite == nil || contentSite.Disabled {
			http.NotFound(w, r)
			return
		}
		settings, uses := contentSite.Plugins[name]
		if !uses {
			http.NotFound(w, r)
			return
		}
		manifest, ok := plug.Manifest()
		if !ok {
			w.Header().Set("Retry-After", "10")
			http.Error(w, "The plugin is starting.", http.StatusServiceUnavailable)
			return
		}
		route, ok := matchRoute(manifest.Routes, sub)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if methods := routeMethodsOf(route); !containsMethod(methods, r.Method) {
			w.Header().Set("Allow", strings.Join(methods, ", "))
			http.Error(w, "Method not allowed.", http.StatusMethodNotAllowed)
			return
		}
		h.route(w, r, plug, route, plugin.RouteRequest{
			Site: SiteOf(contentSite, settings), Method: r.Method, Path: sub, Query: r.URL.RawQuery,
		})
	})
}

// route hands the plugin the request of a visitor to one of its routes, within the limits, and the visitor its answer.
func (h *Host) route(
	w http.ResponseWriter, r *http.Request, plug *Plugin, route plugin.Route, req plugin.RouteRequest,
) {
	limits := h.routes[plug.Name]
	if !limits.admit(auth.ClientIP(r, h.TrustForwarded), time.Now()) {
		countRequest(r.Context(), plug.Name, "limited")
		w.Header().Set("Retry-After", "60")
		http.Error(w, "Too many requests.", http.StatusTooManyRequests)
		return
	}
	select {
	case limits.busy <- struct{}{}:
		defer func() { <-limits.busy }()
	default:
		countRequest(r.Context(), plug.Name, "busy")
		w.Header().Set("Retry-After", "5")
		http.Error(w, "The plugin is busy.", http.StatusServiceUnavailable)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRouteBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "The request is too large.", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "The request could not be read.", http.StatusBadRequest)
		return
	}
	req.Body = body
	req.Headers = map[string]string{}
	for _, key := range append(slices.Clone(routeHeaders), route.Headers...) {
		key = http.CanonicalHeaderKey(key)
		if value := r.Header.Get(key); value != "" && !secretHeader(key) {
			req.Headers[key] = value
		}
	}
	resp, err := plug.client.route(r.Context(), req)
	if err == nil && resp.Status == 0 {
		resp.Status = http.StatusOK
	}
	if err == nil && (resp.Status < 200 || resp.Status > 599) {
		err = errors.New("the plugin answered with the status " + strconv.Itoa(resp.Status))
	}
	if err == nil && multipartAnswer(resp.Headers) {
		err = errors.New("the plugin answered with a body of parts (multipart), which Camus does not pass on")
	}
	if err != nil {
		countRequest(r.Context(), plug.Name, "failed")
		h.warn(r.Context(), "route/"+plug.Name, "a request of a visitor to a plugin failed", "plugin", plug.Name,
			"path", req.Path, "err", err)
		status, message := http.StatusBadGateway, "The plugin did not answer."
		if errors.Is(err, context.DeadlineExceeded) {
			status, message = http.StatusGatewayTimeout, "The plugin did not answer in time."
		}
		http.Error(w, message, status)
		return
	}
	countRequest(r.Context(), plug.Name, "answered")
	header := w.Header()
	for _, key := range answerHeaders {
		value := strings.TrimSpace(resp.Headers[key])
		if value == "" {
			value = strings.TrimSpace(resp.Headers[strings.ToLower(key)])
		}
		if value == "" || strings.ContainsAny(value, "\r\n") || (key == "Location" && !safeLocation(value)) {
			continue
		}
		header.Set(key, value)
	}
	if header.Get("Content-Type") == "" && len(resp.Body) > 0 {
		header.Set("Content-Type", "application/octet-stream")
	}
	if header.Get("Cache-Control") == "" {
		header.Set("Cache-Control", "no-store")
	}
	header.Set("X-Content-Type-Options", "nosniff")
	if activeContent(header.Get("Content-Type")) {
		// nobody approved what a plugin answers: a document of it runs no script at the address of the site, where
		// that would act with the cookies of the visitor; a form in it may still be sent
		header.Set("Content-Security-Policy", "sandbox allow-forms")
	}
	header.Set("Content-Length", strconv.Itoa(len(resp.Body)))
	w.WriteHeader(resp.Status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(resp.Body)
	}
}

// passiveTypes are the media types, besides pictures, sound, video and fonts, that a browser shows without running a
// script of them: text, styles, tables, calendars, JSON, PDF (whose viewer runs apart from the site) and what it only
// saves.
var passiveTypes = []string{
	"text/plain", "text/css", "text/csv", "text/calendar", "application/json", "application/pdf",
	"application/octet-stream", "application/zip",
}

// activeContent says whether a browser may show an answer of the media type as a document that runs scripts: every
// type but the passive ones (passiveTypes, and pictures, sound, video and fonts other than XML, such as SVG), since
// browsers render more as a document than HTML and XML (XSLT as text/xsl, say); a type it cannot read counts as one.
func activeContent(contentType string) bool {
	if contentType == "" {
		return false
	}
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil || strings.Contains(media, "xml") {
		return true
	}
	switch kind, _, _ := strings.Cut(media, "/"); kind {
	case "image", "audio", "video", "font":
		return false
	}
	return !slices.Contains(passiveTypes, media)
}

// multipartAnswer says whether the plugin answered with a body of parts (multipart/…): a browser shows each part of
// multipart/x-mixed-replace as a document of its own, which the sandbox of the answer may not reach, and an answer
// that comes whole gains nothing by its parts.
func multipartAnswer(headers map[string]string) bool {
	contentType := headers["Content-Type"]
	if contentType == "" {
		contentType = headers["content-type"]
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(contentType)), "multipart/")
}

// matchRoute is the route of the manifest that path lies in: the one with the longest path.
func matchRoute(routes []plugin.Route, path string) (plugin.Route, bool) {
	var best plugin.Route
	found := false
	for _, route := range routes {
		prefix := strings.TrimSuffix(route.Path, "/")
		if path != prefix && !strings.HasPrefix(path, prefix+"/") {
			continue
		}
		if !found || len(route.Path) > len(best.Path) {
			best, found = route, true
		}
	}
	return best, found
}

// routeMethodsOf are the methods a route takes.
func routeMethodsOf(route plugin.Route) []string {
	if len(route.Methods) == 0 {
		return []string{http.MethodGet, http.MethodHead}
	}
	return route.Methods
}

func containsMethod(methods []string, method string) bool {
	for _, m := range methods {
		if m == method || (m == http.MethodGet && method == http.MethodHead) {
			return true
		}
	}
	return false
}

// safeLocation says whether a plugin may send a visitor to the address: a path of the site, or http(s) elsewhere.
func safeLocation(location string) bool {
	if strings.HasPrefix(location, "/") {
		return !strings.HasPrefix(location, "//") && !strings.HasPrefix(location, "/\\")
	}
	parsed, err := url.Parse(location)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}
