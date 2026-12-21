package search

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/telemetry"
)

// What the search tells (see package telemetry): the searches, by site, kind and result, and how long they took (the
// index of a release is built by the first search of it, which the duration shows).
var (
	meter = otel.Meter("github.com/camus-cms/camus/internal/search")

	searches = telemetry.Must(meter.Int64Counter("camus.search.requests",
		metric.WithUnit("{search}"),
		metric.WithDescription("Searches, by site, kind (page: a search page, suggest: the suggestions while typing, "+
			"editorial: the editorial UI) and result (found, none).")))
	searchDuration = telemetry.Must(meter.Float64Histogram("camus.search.duration",
		metric.WithUnit("s"),
		metric.WithDescription("How long a search took, building the index of a release the first time included."),
		metric.WithExplicitBucketBoundaries(0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5)))
)

// The kinds of search (camus.search.kind).
const (
	KindPage      = "page"
	KindSuggest   = "suggest"
	KindEditorial = "editorial"
)

// Observe records a search: of which site, of which kind, how many pages it found and how long it took.
func Observe(ctx context.Context, siteName, kind string, found int, took time.Duration) {
	result := "found"
	if found == 0 {
		result = "none"
	}
	attrs := metric.WithAttributes(
		attribute.String("camus.site", siteName),
		attribute.String("camus.search.kind", kind),
		attribute.String("camus.search.result", result),
	)
	searches.Add(ctx, 1, attrs)
	searchDuration.Record(ctx, took.Seconds(), metric.WithAttributes(
		attribute.String("camus.site", siteName), attribute.String("camus.search.kind", kind),
	))
}
