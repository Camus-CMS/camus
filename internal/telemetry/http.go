package telemetry

import (
	"context"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

// The probes of Kubernetes (see server.registerHealth): they are neither traced, measured nor logged. The editorial and
// the audit server have them at HealthPath and ReadyPath; a live server among its functions for the visitors, below
// the prefix of a site (HealthFunction, ReadyFunction), and on every address at liveHealth and liveReady.
const (
	HealthPath     = "/_camus/healthz"
	ReadyPath      = "/_camus/readyz"
	HealthFunction = "healthz"
	ReadyFunction  = "readyz"
	// below the prefix of the functions of a request for no site, site.DefaultFunctionsPrefix
	liveHealth = "/-/" + HealthFunction
	liveReady  = "/-/" + ReadyFunction
)

// isProbe says whether a request is a probe (see HealthPath).
func isProbe(requestPath string) bool {
	switch requestPath {
	case HealthPath, ReadyPath, liveHealth, liveReady:
		return true
	}
	return false
}

// The kinds of request (Request.Kind): what the pipeline serves, and the parts of the editorial server around it.
const (
	KindPage     = "page"     // a page (a model) in any view
	KindAsset    = "asset"    // a file of the theme
	KindMedia    = "media"    // a media file as it is
	KindVariant  = "variant"  // an image variant of a media file
	KindSiteFile = "sitefile" // a file the site makes (robots.txt, sitemap.xml)
	KindNotFound = "notfound" // the page of a site for an address it does not have
	KindQuery    = "query"    // the query of the pages of a site (/-/pages.json)
	KindAPI      = "api"      // the API of the editorial UI
	KindUI       = "ui"       // the files of the editorial UI
	KindAuth     = "auth"     // signing in and out
	KindOther    = "other"    // any other address of the server
)

// The results of the cache (Request.Cache).
const (
	CacheHit  = "hit"  // the cache had it
	CacheMiss = "miss" // rendered, and kept if it may be
	CacheWait = "wait" // another request was rendering it: this one waited and took what it made
	// An image variant the release holds (see publish/variants.go); for the others hit (made before) and miss (made
	// for this request).
	CacheRelease = "release"
)

// Request is what the handlers learn about a request on its way, for the access log, the metrics, the trace and the
// header Server-Timing (see Observe): the site that answers it, the kind of what it asks for, what the cache did, who
// asks, and how long rendering took. The pipeline and the authentication fill it in, the latter only for a request
// that is signed in.
type Request struct {
	Site  string
	Kind  string
	Cache string
	User  string
	// Render: how long the pipeline rendered what it answers (zero for what came from the cache, see
	// pipeline.Render.Wrap)
	Render time.Duration
}

type requestKey struct{}

// From returns the Request of the request ctx belongs to; one that nobody reads if Observe did not see it (a test, a
// job in the background).
func From(ctx context.Context) *Request {
	if req, ok := ctx.Value(requestKey{}).(*Request); ok {
		return req
	}
	return &Request{}
}

// durationBuckets are the bounds of the histograms of durations, in seconds: from a page out of the cache to an image
// converted at the first request.
var durationBuckets = []float64{0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// DurationBuckets returns the bounds of the histograms of durations, for the instruments of other packages.
func DurationBuckets() metric.HistogramOption {
	return metric.WithExplicitBucketBoundaries(durationBuckets...)
}

var (
	tracer = otel.Tracer("github.com/camus-cms/camus/internal/telemetry")
	meter  = otel.Meter("github.com/camus-cms/camus/internal/telemetry")

	requestDuration = Must(meter.Float64Histogram("http.server.request.duration",
		metric.WithUnit("s"), metric.WithDescription("How long the server took to answer a request."),
		DurationBuckets()))
	activeRequests = Must(meter.Int64UpDownCounter("http.server.active_requests",
		metric.WithUnit("{request}"), metric.WithDescription("Requests being answered right now.")))
)

// Attributes of the server's own.
var (
	siteKey  = attribute.Key("camus.site")
	kindKey  = attribute.Key("camus.kind")
	cacheKey = attribute.Key("camus.cache")
)

// Options are what Observe does besides tracing and measuring every request.
type Options struct {
	// Access: every request gets a line in the log ("request", see config.Log.Access).
	Access bool
	// ServerTiming: every answer tells in its header Server-Timing how long the server took before it began to send it
	// (total), how long rendering took of that (render), and what the cache did (cache), which the developer tools of
	// the browsers show beside the timing of the request (see config.Log.ServerTiming).
	ServerTiming bool
}

// Observe wraps the handler of the server. Every request gets a span, which continues the trace a proxy began (W3C
// traceparent), and is measured: http.server.request.duration by method, status, site and kind, and
// http.server.active_requests. With opts.Access, it also gets a line in the log ("request"), with opts.ServerTiming its
// answer the header Server-Timing.
func Observe(log *slog.Logger, opts Options, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isProbe(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		began := time.Now()
		method := semconv.HTTPRequestMethodKey.String(methodOf(r.Method))
		ctx := otel.GetTextMapPropagator().Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, span := tracer.Start(ctx, methodOf(r.Method), trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(method, semconv.URLPath(r.URL.Path), semconv.ServerAddress(r.Host)))
		defer span.End()
		info := &Request{Kind: kindOf(r.URL.Path)}
		ctx = context.WithValue(ctx, requestKey{}, info)
		activeRequests.Add(ctx, 1, metric.WithAttributes(method))
		defer activeRequests.Add(ctx, -1, metric.WithAttributes(method))

		rec := &recorder{ResponseWriter: w}
		if opts.ServerTiming {
			rec.timing = func() string { return serverTiming(info, time.Since(began)) }
		}
		next.ServeHTTP(rec, r.WithContext(ctx))

		took := time.Since(began)
		status := rec.statusCode()
		attrs := []attribute.KeyValue{
			method, semconv.HTTPResponseStatusCode(status), kindKey.String(info.Kind), siteKey.String(info.Site),
		}
		requestDuration.Record(ctx, took.Seconds(), metric.WithAttributes(attrs...))
		span.SetName(methodOf(r.Method) + " " + info.Kind)
		span.SetAttributes(attrs...)
		span.SetAttributes(semconv.HTTPResponseBodySize(int(rec.bytes)))
		if info.Cache != "" {
			span.SetAttributes(cacheKey.String(info.Cache))
		}
		if status >= http.StatusInternalServerError {
			span.SetStatus(codes.Error, http.StatusText(status))
		}
		if opts.Access {
			log.LogAttrs(ctx, slog.LevelInfo, "request", accessAttrs(r, info, status, rec.bytes, took)...)
		}
	})
}

// serverTiming is the value of the header Server-Timing for a request whose answer begins after took: the time until
// then, the time of rendering where the pipeline rendered, and what the cache did where it was asked. The durations in
// milliseconds, as the header has them.
func serverTiming(info *Request, took time.Duration) string {
	ms := func(d time.Duration) string { return strconv.FormatFloat(float64(d.Microseconds())/1000, 'f', 1, 64) }
	timing := "total;dur=" + ms(took)
	if info.Render > 0 {
		timing += ", render;dur=" + ms(info.Render)
	}
	if info.Cache != "" {
		timing += ", cache;desc=" + info.Cache
	}
	return timing
}

// accessAttrs is what the access log says of a request. Of the client it keeps no address and no browser, only
// whether it is a program (bot) and which one (agent), and where a visitor came from (the host of a referrer of another
// site).
func accessAttrs(r *http.Request, info *Request, status int, bytes int64, took time.Duration) []slog.Attr {
	attrs := []slog.Attr{
		slog.String("method", r.Method),
		slog.String("host", r.Host),
		slog.String("path", r.URL.Path),
		slog.Int("status", status),
		slog.Float64("ms", math.Round(float64(took.Microseconds())/10)/100),
		slog.Int64("bytes", bytes),
		slog.String("kind", info.Kind),
	}
	if info.Site != "" {
		attrs = append(attrs, slog.String("site", info.Site))
	}
	if info.Cache != "" {
		attrs = append(attrs, slog.String("cache", info.Cache))
	}
	if info.User != "" {
		attrs = append(attrs, slog.String("user", info.User))
	}
	if from := referrerHost(r); from != "" {
		attrs = append(attrs, slog.String("referer", from))
	}
	if name, ok := Program(r.UserAgent()); ok {
		attrs = append(attrs, slog.Bool("bot", true), slog.String("agent", name))
	}
	return attrs
}

// methodOf is the method as the metrics name it: one of HTTP, or _OTHER (anything a client makes up would make a new
// series).
func methodOf(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
		http.MethodOptions, http.MethodConnect, http.MethodTrace:
		return method
	}
	return "_OTHER"
}

// kindOf is the kind of a request by its address, before the pipeline knows better (see Request.Kind).
func kindOf(requestPath string) string {
	switch {
	case !strings.HasPrefix(requestPath, "/_camus/"):
		return KindPage
	case strings.HasPrefix(requestPath, "/_camus/api/"):
		return KindAPI
	case requestPath == "/_camus/ui" || strings.HasPrefix(requestPath, "/_camus/ui/"):
		return KindUI
	case requestPath == "/_camus/login" || strings.HasPrefix(requestPath, "/_camus/auth/"):
		return KindAuth
	}
	return KindOther
}

// referrerHost is the host of the page a visitor came from, if it is not the host of the request: a search engine,
// another site. Within a site the referrer says nothing new, and the rest of its address may say too much.
func referrerHost(r *http.Request) string {
	referrer := r.Referer()
	if referrer == "" {
		return ""
	}
	parsed, err := url.Parse(referrer)
	if err != nil || parsed.Host == "" || strings.EqualFold(parsed.Host, r.Host) {
		return ""
	}
	return strings.ToLower(parsed.Hostname())
}

// botMarks are parts of the User-Agent of programs: crawlers of search engines, previews of links, monitors, headless
// browsers, and the clients of scripts and load tests.
var botMarks = []string{
	"bot", "crawl", "spider", "slurp", "fetch", "scan", "preview", "monitor", "uptime", "headless", "lighthouse",
	"facebookexternalhit", "curl/", "wget/", "python", "go-http-client", "java/", "okhttp", "k6/",
}

// Program says whether a User-Agent is that of a program rather than of a person's browser, and the program's name:
// the product that names it, without its version (Googlebot of "Mozilla/5.0 (compatible; Googlebot/2.1; …)",
// ELB-HealthChecker of "ELB-HealthChecker/2.0"), or "-" when there is none. Of a browser nothing is kept. Every browser
// of today begins with "Mozilla/", so a User-Agent that does not is a program, even one that no mark knows (the health
// checks of a load balancer, the previews of a messenger); one that does is a program when it has a mark. The access
// log and the visitor statistics (package analytics) leave programs out.
func Program(userAgent string) (string, bool) {
	if strings.HasPrefix(userAgent, "Mozilla/") && !hasBotMark(userAgent) {
		return "", false
	}
	products := slices.DeleteFunc(strings.FieldsFunc(userAgent, func(r rune) bool {
		return r == ' ' || r == ';' || r == ',' || r == '(' || r == ')'
	}), func(product string) bool { return strings.Contains(product, "://") || strings.HasPrefix(product, "+") })
	if len(products) == 0 {
		return "-", true
	}
	if i := slices.IndexFunc(products, hasBotMark); i >= 0 {
		return productName(products[i]), true
	}
	// The mark only in an address, as in "Mozilla/5.0 (compatible; YandexImages/3.0; +http://yandex.com/bots)": a
	// program that poses as a browser names itself after "compatible".
	if i := slices.Index(products, "compatible"); i >= 0 && i+1 < len(products) {
		return productName(products[i+1]), true
	}
	return productName(products[0]), true
}

func hasBotMark(s string) bool {
	s = strings.ToLower(s)
	return slices.ContainsFunc(botMarks, func(mark string) bool { return strings.Contains(s, mark) })
}

// productName is the name of a product of a User-Agent, without its version, and at most 64 bytes.
func productName(product string) string {
	name, _, _ := strings.Cut(product, "/")
	if len(name) > 64 {
		name = strings.ToValidUTF8(name[:64], "")
	}
	return name
}

// recorder notes the status and the size of a response, and puts the header Server-Timing into it (timing, where
// Observe asks for it) just before the head goes out, when the time until then is known.
type recorder struct {
	http.ResponseWriter
	status int
	bytes  int64
	timing func() string
}

func (rec *recorder) WriteHeader(code int) {
	if rec.status == 0 && code >= http.StatusOK { // an informational status (103 Early Hints) is not the answer
		rec.begin(code)
	}
	rec.ResponseWriter.WriteHeader(code)
}

func (rec *recorder) Write(b []byte) (int, error) {
	if rec.status == 0 {
		rec.begin(http.StatusOK)
	}
	n, err := rec.ResponseWriter.Write(b)
	rec.bytes += int64(n)
	return n, err
}

// begin notes the status of the answer, whose head goes out now.
func (rec *recorder) begin(code int) {
	rec.status = code
	if rec.timing != nil {
		rec.Header().Set("Server-Timing", rec.timing())
	}
}

// ReadFrom keeps the shortcut of the server for files (sendfile), which io.Copy takes.
func (rec *recorder) ReadFrom(src io.Reader) (int64, error) {
	if rec.status == 0 {
		rec.begin(http.StatusOK)
	}
	n, err := io.Copy(rec.ResponseWriter, src)
	rec.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController reach the real writer (timeouts, flushing).
func (rec *recorder) Unwrap() http.ResponseWriter { return rec.ResponseWriter }

// statusCode is the status of the response: 200 for one that wrote nothing at all.
func (rec *recorder) statusCode() int {
	if rec.status == 0 {
		return http.StatusOK
	}
	return rec.status
}
