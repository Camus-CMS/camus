package pipeline

import (
	"errors"
	"net/http"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/camus-cms/camus/internal/telemetry"
)

// What the pipeline tells about the requests it answers (see package telemetry): a span for each phase, what the cache
// did, and the site and the kind of each request for the access log and the metrics of the server.
var (
	tracer = otel.Tracer("github.com/camus-cms/camus/internal/pipeline")
	meter  = otel.Meter("github.com/camus-cms/camus/internal/pipeline")

	cacheRequests = telemetry.Must(meter.Int64Counter("camus.cache.requests",
		metric.WithUnit("{request}"),
		metric.WithDescription("What the cache of rendered pages and theme files did: hit, miss or wait.")))
	renderDuration = telemetry.Must(meter.Float64Histogram("camus.render.duration",
		metric.WithUnit("s"),
		metric.WithDescription("How long rendering a page or a file of a site took (not what came from the cache)."),
		telemetry.DurationBuckets()))
)

// kindName names the kind of the request (see telemetry.Request.Kind).
func (c *Context) kindName() string {
	switch {
	case c.variant:
		return telemetry.KindVariant
	case c.Kind == KindAsset:
		return telemetry.KindAsset
	case c.Kind == KindMedia:
		return telemetry.KindMedia
	case c.Kind == KindSiteFile:
		return telemetry.KindSiteFile
	case c.Kind == KindNotFound:
		return telemetry.KindNotFound
	case c.Kind == KindQuery:
		return telemetry.KindQuery
	}
	return telemetry.KindPage
}

// observeCache notes what the cache did for the request.
func observeCache(reqCtx *Context, result string) {
	ctx := reqCtx.R.Context()
	telemetry.From(ctx).Cache = result
	cacheRequests.Add(ctx, 1, metric.WithAttributes(
		attribute.String("camus.cache.result", result), attribute.String("camus.kind", reqCtx.kindName()),
	))
}

// traced runs a phase in a span of its own ("phase authz" and so on). Each phase wraps the ones after it, so its span
// holds theirs, and the time of its own is what is left. A phase that fails marks its span, unless it only refused the
// request (an HTTPError below 500: a 404, a redirect).
func traced(phase string, next Handler) Handler {
	name := "phase " + phase
	return func(reqCtx *Context) error {
		r := reqCtx.R
		if r == nil { // a context without a request (tests of the phases)
			return next(reqCtx)
		}
		ctx, span := tracer.Start(r.Context(), name, trace.WithAttributes(attribute.String("camus.phase", phase)))
		defer span.End()
		reqCtx.R = r.WithContext(ctx)
		err := next(reqCtx)
		reqCtx.R = r
		var pe *phaseError
		var he *HTTPError
		switch {
		case err == nil, errors.As(err, &pe) && pe.phase != phase: // or it comes from a phase after this one
		case errors.As(err, &he) && he.Status < http.StatusInternalServerError:
			span.SetAttributes(attribute.Int("http.response.status_code", he.Status))
		default:
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		return err
	}
}
