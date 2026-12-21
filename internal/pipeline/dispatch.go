package pipeline

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/telemetry"
)

// ---- Phase 4: Dispatcher ----------------------------------------------------

// Dispatcher decides what is served and answers the request. Media files are streamed straight from the source. For
// a model it chooses the view; for models and theme assets it lets the phases after it (Cache, Render) produce the
// content and sends that with the caching headers that fit.
type Dispatcher struct {
	Variants *media.Variants // may be nil; then media ignores ?w= and ?fmt=
	MaxAge   time.Duration   // Cache-Control max-age for public live responses
	// Withdraw: a media file whose rights expired (expires in its metadata, see model.Expiry) is answered with 410
	// Gone, variants too. That is the live server; editors and auditors still see the file.
	Withdraw bool
	// ReleaseOnly: a release delivers only the image variants it holds (see publish.Release.Variants); for any other
	// it serves the original, which it holds as well, instead of converting it. Otherwise what a release lacks is
	// converted when it is asked for.
	ReleaseOnly bool
	// Tags names a media file in its response (live servers with live.cache_tags; nil elsewhere).
	Tags *CacheTags

	facts factCache
}

// mediaFacts is what the metadata of a media file say about its delivery: when its rights end (zero: never) and where
// the focal point of its crops lies.
type mediaFacts struct {
	until time.Time
	focus media.Focus
}

// factCache remembers the facts of the media files of a release (a release never changes), so that a request for a
// picture does not read its metadata every time. It forgets everything once it holds too much.
type factCache struct {
	mu      sync.Mutex
	entries map[string]mediaFacts // revision + path → the facts
}

const maxFactEntries = 50_000

func (c *factCache) get(key string) (mediaFacts, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	facts, ok := c.entries[key]
	return facts, ok
}

func (c *factCache) put(key string, facts mediaFacts) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= maxFactEntries {
		c.entries = map[string]mediaFacts{}
	}
	c.entries[key] = facts
}

// variantSource is a source that holds image variants (a release, see publish.ReleaseDriver.OpenVariant).
type variantSource interface {
	OpenVariant(ctx context.Context, siteName, resourcePath, version, name string) (*resource.File, error)
}

// revisionOf is the release the source shows ("" for the working tree, which is never cached).
func revisionOf(src resource.Driver) string {
	if rv, ok := src.(resource.Revisioned); ok {
		return rv.Revision()
	}
	return ""
}

// pageParam reads ?page=N (1 to 10000; anything else counts as page 1).
func pageParam(r *http.Request) int {
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 {
		return 1
	}
	if page > 10000 {
		return 10000
	}
	return page
}

// Name names the phase in logs.
func (*Dispatcher) Name() string { return "dispatch" }

// Wrap streams media files itself and sends what the phases after it produce for models, theme assets and the files of
// a site. A page or a file asked for at another address than its own is sent there first (see canonicalPath).
func (d *Dispatcher) Wrap(next Handler) Handler {
	return func(reqCtx *Context) error {
		// an address below a redirect that sends on every one (see Translate.below) has no canonical one: it is sent on
		if reqCtx.Kind != KindAsset && reqCtx.Kind != KindNotFound && reqCtx.Kind != KindQuery && reqCtx.below == "" {
			if err := toCanonicalPath(reqCtx); err != nil {
				return err
			}
		}
		switch reqCtx.Kind {
		case KindAsset:
			return d.serveAsset(reqCtx, next)
		case KindMedia:
			return d.serveMedia(reqCtx)
		case KindSiteFile:
			reqCtx.View, reqCtx.Page = path.Base(reqCtx.Path), 1
		case KindNotFound:
			reqCtx.View, reqCtx.Page = "full", 1
		case KindQuery:
			reqCtx.View, reqCtx.Page = "query", 1
		default:
			reqCtx.View, reqCtx.Page = d.chooseView(reqCtx), pageParam(reqCtx.R)
		}
		if err := produce(reqCtx, next); err != nil {
			return err
		}
		return d.write(reqCtx)
	}
}

// viewExtensions are the endings of the addresses that choose a view (see splitView); ".html" is none of them, it is
// the page itself.
var viewExtensions = map[string]string{"api": ".json", "ics": ".ics", "rss": ".rss", "script": ".js"}

// canonicalPath is the one address of what a request asks for: a page at its public path (/posts, never /posts/,
// /posts.html or /posts/index), in the view the request chose by its ending (/posts.json; the home page has
// /index.json, since /.json would be hidden), and a file without a slash at the end; on the hosts of a further
// language, without the folder of the language (see Context.HostLanguage). "" when the request used it.
// Search engines then find each page under one address only.
func canonicalPath(reqCtx *Context) string {
	want := reqCtx.Path // cleaned: without a slash at the end
	if reqCtx.Kind == KindModel {
		publicPath, ok := reqCtx.Site.PublicPath(reqCtx.ResourcePath)
		if !ok {
			return ""
		}
		want = reqCtx.Site.OnHost(reqCtx.HostLanguage, publicPath)
		if ext := viewExtensions[reqCtx.ViewHint]; ext != "" {
			if want == "/" {
				want = "/index"
			}
			want += ext
		}
	} else {
		want = reqCtx.Site.OnHost(reqCtx.HostLanguage, want)
	}
	if want == reqCtx.R.URL.Path {
		return ""
	}
	return want
}

// toCanonicalPath sends a request that did not use the canonical address (see canonicalPath) there for good, with its
// query and under the link base of a preview. It only happens after the gates (Authz, Blocker): a redirect must not
// tell anybody that a page they may not see exists.
func toCanonicalPath(reqCtx *Context) error {
	method := reqCtx.R.Method
	if method != http.MethodGet && method != http.MethodHead {
		return nil
	}
	want := canonicalPath(reqCtx)
	if want == "" {
		return nil
	}
	target := url.URL{Path: reqCtx.LinkBase + want, RawQuery: reqCtx.R.URL.RawQuery}
	e := Errorf(http.StatusMovedPermanently, "moved permanently")
	e.Header = http.Header{"Location": {target.String()}}
	return e
}

// produce lets the phases after the dispatcher (Cache, Render) produce what it sends.
func produce(reqCtx *Context, next Handler) error {
	if err := next(reqCtx); err != nil {
		return err
	}
	if reqCtx.Out == nil {
		return errors.New("no phase after the dispatcher produced a response (is Render missing?)")
	}
	return nil
}

var viewRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

func (d *Dispatcher) chooseView(reqCtx *Context) string {
	if reqCtx.ViewHint != "" {
		return reqCtx.ViewHint
	}
	// Any (syntactically valid) views are allowed; if the theme has no
	// matching one, the result is a 404 and nothing is cached.
	if value := reqCtx.R.URL.Query().Get("view"); viewRe.MatchString(value) {
		return value
	}
	if accept := reqCtx.R.Header.Get("Accept"); strings.Contains(accept, "application/json") &&
		!strings.Contains(accept, "text/html") {
		return "api"
	}
	return "full"
}

// write sends rendered output: the content type and the handler's own headers, the revision of the release, and the
// caching headers (ETag, Cache-Control, shortened by ValidUntil for time-dependent pages). A conditional request whose
// ETag still matches is answered with 304 and no body. A page in its full view gets the script of the statistics
// where its site has it (see Visits.Script), and the comments that show where its block keeps a place for them (see
// Comments), before the ETag is made of it.
func (d *Dispatcher) write(reqCtx *Context) error {
	out, revision := reqCtx.Out, revisionOf(reqCtx.Source)
	body := withComments(reqCtx, out, withScript(reqCtx, out))
	headers := reqCtx.W.Header()
	headers.Set("Content-Type", out.ContentType)
	for k, value := range out.Headers {
		headers.Set(k, value)
	}
	headers.Add("Vary", "Accept")
	if revision != "" {
		headers.Set("X-Camus-Release", revision)
	}
	if (reqCtx.View == "api" || reqCtx.Kind == KindQuery) && reqCtx.Public && !out.Private {
		// what every visitor gets alike, as JSON, a frontend on another origin may read as well; never an answer of the
		// editorial server, which only its people may ask for (Public is false there)
		headers.Set("Access-Control-Allow-Origin", "*")
	}
	switch {
	case out.Private:
		headers.Set("Cache-Control", "private, no-store")
	case revision != "" && reqCtx.Public:
		maxAge := int(d.MaxAge.Seconds())
		if out.ValidUntil > 0 {
			// time-dependent: browsers and CDNs must not keep the page beyond the next change of state
			rem := int(out.ValidUntil - reqCtx.Now.Unix())
			if rem < 0 {
				rem = 0
			}
			if rem < maxAge {
				maxAge = rem
			}
		}
		headers.Set("Cache-Control", fmt.Sprintf("public, max-age=%d", maxAge))
	case revision != "":
		headers.Set("Cache-Control", "private, no-cache")
	default:
		headers.Set("Cache-Control", "no-store")
	}
	status := out.Status
	if reqCtx.gone && status == http.StatusNotFound {
		status = http.StatusGone // the not-found page, for a page that is off the net (see Offline)
	}
	if status == http.StatusOK && len(body) > 0 {
		checksum := sha256.Sum256(body)
		etag := `"` + hex.EncodeToString(checksum[:8]) + `"`
		headers.Set("ETag", etag)
		if reqCtx.R.Header.Get("If-None-Match") == etag {
			reqCtx.W.WriteHeader(http.StatusNotModified)
			return nil
		}
	}
	reqCtx.W.WriteHeader(status)
	if reqCtx.R.Method != http.MethodHead {
		_, _ = reqCtx.W.Write(body)
	}
	return nil
}

// withScript is the body of the output with the script of the statistics in it, before </head> (else at the end),
// where a page in its full view gets it (see Visits.Script); the body as it is otherwise. The output itself, which a
// cache may keep, stays as it is.
func withScript(reqCtx *Context, out *render.Output) []byte {
	if reqCtx.visits == nil || reqCtx.Kind != KindModel || reqCtx.View != "full" || out.Status != http.StatusOK ||
		!strings.HasPrefix(out.ContentType, "text/html") {
		return out.Body
	}
	tag := reqCtx.visits.Script(langpack.For(reqCtx.R.Context(), reqCtx.Source), reqCtx.Site, reqCtx.Path)
	if tag == "" {
		return out.Body
	}
	at := bytes.Index(bytes.ToLower(out.Body), []byte("</head>"))
	if at < 0 {
		at = len(out.Body)
	}
	return slices.Concat(out.Body[:at], []byte(tag), out.Body[at:])
}

// withComments is body with the comments that show put into the place the block of the comments keeps for them
// (render.CommentsMarker): of the page and the language the place names, the page of the list ?comments asks for.
// body stays as it is where the server puts in no comments, or the page has no such place; the output, which a cache
// may keep, stays as it is in any case.
func withComments(reqCtx *Context, out *render.Output, body []byte) []byte {
	if reqCtx.comments == nil || reqCtx.Kind != KindModel || reqCtx.View != "full" || out.Status != http.StatusOK ||
		!strings.HasPrefix(out.ContentType, "text/html") {
		return body
	}
	at := bytes.Index(body, []byte(render.CommentsMarker))
	if at < 0 {
		return body
	}
	length := bytes.Index(body[at:], []byte("-->"))
	if length < 0 {
		return body
	}
	end := at + length + len("-->")
	address, lang, _ := strings.Cut(string(body[at+len(render.CommentsMarker):at+length]), " ")
	address, errAddress := url.QueryUnescape(address)
	lang, errLang := url.QueryUnescape(lang)
	if errAddress != nil || errLang != nil || !strings.HasPrefix(address, "/") {
		return body
	}
	number, _ := strconv.Atoi(reqCtx.R.URL.Query().Get("comments"))
	list := reqCtx.comments.CommentList(reqCtx.R.Context(), reqCtx.Site, address, lang, max(number, 1))
	return slices.Concat(body[:at], list, body[end:])
}

// ---- Theme-Assets -----------------------------------------------------------

// serveAsset serves a theme file. With ?v=<current version> (see
// Env.Asset) it can be cached without limit. Conditional requests are answered from the
// version, without reading the file; otherwise Cache or Render provide its content.
func (d *Dispatcher) serveAsset(reqCtx *Context, next Handler) error {
	revision := revisionOf(reqCtx.Source)
	version := reqCtx.Theme.Theme.AssetVersion(reqCtx.R.Context(), reqCtx.Source, reqCtx.AssetPath)

	headers := reqCtx.W.Header()
	headers.Set("X-Content-Type-Options", "nosniff")
	switch {
	case revision == "":
		headers.Set("Cache-Control", "no-store")
	case !reqCtx.Public:
		headers.Set("Cache-Control", "private, no-cache")
	case version != "" && reqCtx.R.URL.Query().Get("v") == version:
		headers.Set("Cache-Control", "public, max-age=31536000, immutable")
	default:
		headers.Set("Cache-Control", fmt.Sprintf("public, max-age=%d", int(d.MaxAge.Seconds())))
	}
	if revision != "" {
		headers.Set("X-Camus-Release", revision)
	}
	etag := ""
	if version != "" {
		etag = `"` + version + `"`
		headers.Set("ETag", etag)
		if reqCtx.R.Header.Get("If-None-Match") == etag {
			reqCtx.W.WriteHeader(http.StatusNotModified)
			return nil
		}
	}

	if err := produce(reqCtx, next); err != nil {
		return err
	}
	headers.Set("Content-Type", reqCtx.Out.ContentType)
	headers.Set("Content-Length", fmt.Sprint(len(reqCtx.Out.Body)))
	reqCtx.W.WriteHeader(http.StatusOK)
	if reqCtx.R.Method != http.MethodHead {
		_, _ = reqCtx.W.Write(reqCtx.Out.Body)
	}
	return nil
}

// mediaCacheControl: unlimited caching for releases with a matching ?v=<version>. A file whose rights expire, or whose
// folder goes off the net (until is not zero), is cacheable only until then.
func (d *Dispatcher) mediaCacheControl(reqCtx *Context, revision, version string, until time.Time) string {
	maxAge := int(d.MaxAge.Seconds())
	switch {
	case revision == "":
		return "no-store"
	case !reqCtx.Public:
		return "private, no-cache"
	case !until.IsZero():
		return fmt.Sprintf("public, max-age=%d", max(0, min(int(until.Sub(reqCtx.Now).Seconds()), 31536000)))
	case version != "" && reqCtx.R.URL.Query().Get("v") == version:
		return "public, max-age=31536000, immutable"
	}
	return fmt.Sprintf("public, max-age=%d", maxAge)
}

// mediaFacts reads what the metadata of the requested media file say about its delivery (see mediaFacts) and whether
// its rights have expired. For a release it remembers the facts; the working tree is read every time.
func (d *Dispatcher) mediaFacts(reqCtx *Context, revision string) (facts mediaFacts, expired bool) {
	key := revision + "\x00" + reqCtx.Site.Name + "\x00" + reqCtx.ResourcePath
	cached := false
	if revision != "" {
		facts, cached = d.facts.get(key)
	}
	if !cached {
		values := render.FileMeta(reqCtx.R.Context(), reqCtx.Source, reqCtx.ResourcePath)
		facts.until, _ = model.Expiry(values, reqCtx.Site.Location())
		facts.focus = media.FocusOf(values)
		if revision != "" {
			d.facts.put(key, facts)
		}
	}
	return facts, !facts.until.IsZero() && !reqCtx.Now.Before(facts.until)
}

// serveMedia serves a file from the site root. It is streamed (no full read) and supports range requests, e.g. for
// seeking in videos. As for assets, ?v=<current version> makes it cacheable without limit, and a conditional request is
// answered by the version without opening the file. Raster images also come as ?w=, ?fmt= and ?ar= variants (see
// serveVariant).
func (d *Dispatcher) serveMedia(reqCtx *Context) error {
	ctx := reqCtx.R.Context()
	revision := revisionOf(reqCtx.Source)
	version := ""
	if v, ok := reqCtx.Source.(resource.Versioned); ok {
		version, _ = v.Version(ctx, reqCtx.ResourcePath)
	}
	d.Tags.media(reqCtx)
	facts, expired := d.mediaFacts(reqCtx, revision)
	until := facts.until
	if expired && d.Withdraw {
		return Errorf(http.StatusGone, "no longer available")
	}
	if reqCtx.takesOffline() { // the file goes with its folder at its time (see Offline): no cache keeps it longer
		if rel, ok := reqCtx.Site.Rel(reqCtx.ResourcePath); ok {
			until = earliest(until, reqCtx.OfflineAt(rel))
		}
	}

	if d.Variants.Enabled() {
		req, wanted, err := d.Variants.Parse(reqCtx.R.URL.Query(), reqCtx.Path, reqCtx.R.Header.Get("Accept"))
		if err != nil {
			return Errorf(http.StatusBadRequest, "%v", err)
		}
		if wanted {
			if req.Spec.Cropped() {
				// A crop lies around the focal point of the image: it changes with it, and so does its address.
				req.Spec.Focus = facts.focus
			}
			if done, err := d.serveVariant(reqCtx, req, revision, version, until); done || err != nil {
				reqCtx.variant = done
				return err
			}
			// cannot be converted or no difference to the original: serve the original
		}
	}

	headers := reqCtx.W.Header()
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Content-Type", media.ContentType(reqCtx.Path))
	if strings.EqualFold(path.Ext(reqCtx.Path), ".svg") {
		headers.Set(
			"Content-Security-Policy",
			"default-src 'none'; style-src 'unsafe-inline'; sandbox",
		) // no active content
	}
	headers.Set("Cache-Control", d.mediaCacheControl(reqCtx, revision, version, until))
	if revision != "" {
		headers.Set("X-Camus-Release", revision)
	}
	if version != "" {
		etag := `"` + version + `"`
		headers.Set("ETag", etag)
		if reqCtx.R.Header.Get("If-None-Match") == etag {
			reqCtx.W.WriteHeader(http.StatusNotModified)
			return nil
		}
	}

	file, err := resource.Open(ctx, reqCtx.Source, reqCtx.ResourcePath)
	if errors.Is(err, resource.ErrNotFound) {
		return Errorf(http.StatusNotFound, "not found")
	}
	if err != nil {
		return err
	}
	defer file.Close()
	// Large files over slow connections: extend the write timeout for this response.
	_ = http.NewResponseController(reqCtx.W).SetWriteDeadline(time.Now().Add(15 * time.Minute))
	modTime := file.ModTime
	if version != "" {
		modTime = time.Time{} // the version (ETag) is authoritative; release timestamps would be misleading
	}
	http.ServeContent(reqCtx.W, reqCtx.R, path.Base(reqCtx.Path), modTime, file)
	return nil
}

// serveVariant serves a converted image variant. handled=false means: not
// convertible (animated, too large, damaged) or equal to the original; the caller
// then serves the original file. The ETag is derived from the version and the parameters (and the focal point of a
// crop), so a conditional request is answered without computing anything.
func (d *Dispatcher) serveVariant(
	reqCtx *Context, req media.Request, revision, version string, until time.Time,
) (handled bool, err error) {
	ctx := reqCtx.R.Context()
	headers := reqCtx.W.Header()
	if req.Negotiated {
		headers.Add("Vary", "Accept") // the format depends on the Accept header
	}
	// the version the address of the variant carries: that of a crop includes the focal point (see media.CropVersion)
	addressed := version
	if req.Spec.Cropped() {
		addressed = media.CropVersion(version, req.Spec.Focus)
	}
	etag := ""
	if version != "" {
		etag = d.Variants.ETag(reqCtx.ResourcePath, version, req.Spec)
		if reqCtx.R.Header.Get("If-None-Match") == etag {
			headers.Set("ETag", etag)
			headers.Set("Cache-Control", d.mediaCacheControl(reqCtx, revision, addressed, until))
			reqCtx.W.WriteHeader(http.StatusNotModified)
			return true, nil
		}
	}
	if held, ok := reqCtx.Source.(variantSource); ok && revision != "" && reqCtx.Site != nil {
		file, err := held.OpenVariant(ctx, reqCtx.Site.Name, reqCtx.ResourcePath, version, req.Spec.Name())
		switch {
		case err == nil:
			defer file.Close()
			telemetry.From(ctx).Cache = telemetry.CacheRelease
			d.variantHeaders(reqCtx, req.Spec.Format, revision, addressed, until, etag)
			http.ServeContent(reqCtx.W, reqCtx.R, "", time.Time{}, file)
			return true, nil
		case !errors.Is(err, resource.ErrNotFound):
			return true, err
		case d.ReleaseOnly:
			return false, nil
		}
	}
	variant, err := d.Variants.Get(ctx, reqCtx.Source, reqCtx.ResourcePath, version, req.Spec)
	switch {
	case errors.Is(err, resource.ErrNotFound):
		return true, Errorf(http.StatusNotFound, "not found")
	case errors.Is(err, media.ErrUnsupported):
		reqCtx.Log.WarnContext(ctx, "image variant not possible, serving the original", "path", reqCtx.ResourcePath,
			"err", err)
		return false, nil
	case err != nil:
		return true, err
	case variant.Original:
		return false, nil
	case variant.Converted:
		telemetry.From(ctx).Cache = telemetry.CacheMiss
	default:
		telemetry.From(ctx).Cache = telemetry.CacheHit
	}
	d.variantHeaders(reqCtx, req.Spec.Format, revision, addressed, until, etag)
	http.ServeContent(reqCtx.W, reqCtx.R, "", time.Time{}, bytes.NewReader(variant.Data))
	return true, nil
}

// variantHeaders sets the headers of a variant in the format.
func (d *Dispatcher) variantHeaders(reqCtx *Context, format, revision, addressed string, until time.Time, etag string) {
	headers := reqCtx.W.Header()
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Content-Type", media.ContentTypeFor(format))
	headers.Set("Cache-Control", d.mediaCacheControl(reqCtx, revision, addressed, until))
	if revision != "" {
		headers.Set("X-Camus-Release", revision)
	}
	if etag != "" {
		headers.Set("ETag", etag)
	}
}
