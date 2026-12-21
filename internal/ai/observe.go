package ai

import (
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/telemetry"
)

// What the AI assistance tells (see package telemetry): a span for each request, and how many there were, how long
// they took and how many tokens they cost, by function.
var (
	tracer = otel.Tracer("github.com/camus-cms/camus/internal/ai")
	meter  = otel.Meter("github.com/camus-cms/camus/internal/ai")

	aiRequests = telemetry.Must(meter.Int64Counter("camus.ai.requests",
		metric.WithUnit("{request}"),
		metric.WithDescription("Requests to the AI service, by function and result (ok, failed, limit).")))
	aiDuration = telemetry.Must(meter.Float64Histogram("camus.ai.duration",
		metric.WithUnit("s"),
		metric.WithDescription("How long a request to the AI service took, waiting for its turn included."),
		metric.WithExplicitBucketBoundaries(0.5, 1, 2.5, 5, 10, 20, 30, 60, 120, 300)))
	aiTokens = telemetry.Must(meter.Int64Counter("camus.ai.tokens",
		metric.WithUnit("{token}"),
		metric.WithDescription("Tokens the AI service counted, by function, model and direction (input, output).")))
)
