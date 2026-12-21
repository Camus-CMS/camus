package publish

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/telemetry"
)

// What publishing tells (see package telemetry): a span for taking the content of a release and one for preparing it
// in the background (linked to the request that asked for it), how many were prepared and how long that took, and how
// many wait; how many image variants were made, and by whom; how the requests with a time went when it came, and how
// late they went live (see schedule.go).
var (
	tracer = otel.Tracer("github.com/camus-cms/camus/internal/publish")
	meter  = otel.Meter("github.com/camus-cms/camus/internal/publish")

	preparationDuration = telemetry.Must(meter.Float64Histogram("camus.publish.preparation.duration",
		metric.WithUnit("s"),
		metric.WithDescription("How long preparing a release took (its image variants, writing it, making it live), "+
			"by kind (publish, submission, approval) and result (ok, failed)."),
		metric.WithExplicitBucketBoundaries(0.1, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300, 600, 1800)))
	preparations = telemetry.Must(meter.Int64Counter("camus.publish.preparations",
		metric.WithUnit("{preparation}"),
		metric.WithDescription("Releases prepared, by kind and result (ok, failed), counted from 0 when the server "+
			"starts, so that the first that fails shows.")))
	preparationsQueued = telemetry.Must(meter.Int64UpDownCounter("camus.publish.preparations.queued",
		metric.WithUnit("{preparation}"),
		metric.WithDescription("Preparations of releases waiting or running.")))
	variantsMade = telemetry.Must(meter.Int64Counter("camus.publish.variants",
		metric.WithUnit("{variant}"),
		metric.WithDescription("Image variants made for releases, by who made them (self: this server, worker: "+
			"a replica standing by, see editorial.workers).")))
	scheduledRuns = telemetry.Must(meter.Int64Counter("camus.publish.scheduled",
		metric.WithUnit("{request}"),
		metric.WithDescription("Requests with a time whose time came, by result (live: it went live, missed: "+
			"it could not, stale or refused by the checks).")))
	scheduledDelay = telemetry.Must(meter.Float64Histogram("camus.publish.scheduled.delay",
		metric.WithUnit("s"),
		metric.WithDescription("How long after its time a scheduled request went live (preparing its release, "+
			"the editorial server away)."),
		metric.WithExplicitBucketBoundaries(1, 5, 15, 30, 60, 120, 300, 900, 3600, 21600, 86400)))
)

// countFromZero starts the counters that alerts watch at 0 for every value they can take: a counter that first shows
// with 1 makes no increase for Prometheus, and the first preparation that failed after a start, or the first request
// that missed its time, would go unseen.
func countFromZero(ctx context.Context) {
	for _, kind := range []string{KindPublish, KindSubmission, KindApproval, KindScheduled, KindSearch, KindHTML} {
		for _, result := range []string{"ok", "failed"} {
			preparations.Add(ctx, 0, metric.WithAttributes(attribute.String("camus.publish.kind", kind),
				attribute.String("camus.publish.result", result)))
		}
	}
	for _, result := range []string{"live", "missed"} {
		scheduledRuns.Add(ctx, 0, metric.WithAttributes(attribute.String("camus.publish.result", result)))
	}
}
