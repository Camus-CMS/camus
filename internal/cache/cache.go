// Package cache keeps rendered output and image variants in memory. It is meant for several stateless replicas: an
// adapter for Redis or Infinispan would implement the same interface, turning the values into bytes itself. Since the
// cache key contains the release ID, no active invalidation is needed; old entries expire through the TTL or are
// evicted.
package cache

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/telemetry"
)

// What the memory caches tell (see package telemetry), each under its name (camus.cache.name: pages, variants,
// releases): how many entries they hold, their budget and how many bytes of it these take, and how many they let go
// before their time because the budget was spent (cache.max_size too small for the pages of the sites).
var (
	meter = otel.Meter("github.com/camus-cms/camus/internal/cache")

	entries = telemetry.Must(meter.Int64UpDownCounter("camus.cache.entries",
		metric.WithUnit("{entry}"), metric.WithDescription("Entries in a memory cache.")))
	bytesUsed = telemetry.Must(meter.Int64UpDownCounter("camus.cache.size",
		metric.WithUnit("By"), metric.WithDescription("Bytes of its budget a memory cache uses.")))
	budget = telemetry.Must(meter.Int64UpDownCounter("camus.cache.budget",
		metric.WithUnit("By"), metric.WithDescription("Bytes a memory cache may use (cache.max_size for the pages).")))
	evictions = telemetry.Must(meter.Int64Counter("camus.cache.evictions",
		metric.WithUnit("{entry}"),
		metric.WithDescription("Entries a memory cache let go before they expired, because its budget was spent.")))
)

const nameKey = attribute.Key("camus.cache.name")

// Cache keeps values under a key for a time (ttl).
type Cache[V any] interface {
	Get(ctx context.Context, key string) (V, bool, error)
	Set(ctx context.Context, key string, val V, ttl time.Duration) error
}
