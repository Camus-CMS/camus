package cache

import (
	"container/list"
	"context"
	"sync"
	"time"

	"go.opentelemetry.io/otel/metric"
)

// LRU is an in-process cache with a byte budget: it evicts the longest-unused entries until the budget fits again. An
// entry takes the length of its key and the size of its value (sizeOf); a value of more than half the budget is not
// kept. It hands out the values it keeps as they are, without a copy: whoever reads one must not change it.
type LRU[V any] struct {
	mu     sync.Mutex
	max    int64
	used   int64
	sizeOf func(V) int64
	attrs  metric.MeasurementOption // the name of the cache, for the metrics
	ll     *list.List               // front = most recently used
	m      map[string]*list.Element
}

type lruItem[V any] struct {
	key     string
	val     V
	size    int64
	expires time.Time // zero = never expires
}

// NewLRU creates a cache with a budget of maxBytes (128 MiB if it is not positive); sizeOf tells how many bytes a value
// takes. name names it in the metrics.
func NewLRU[V any](name string, maxBytes int64, sizeOf func(V) int64) *LRU[V] {
	if maxBytes <= 0 {
		maxBytes = 128 << 20
	}
	attrs := metric.WithAttributes(nameKey.String(name))
	budget.Add(context.Background(), maxBytes, attrs)
	return &LRU[V]{max: maxBytes, sizeOf: sizeOf, attrs: attrs, ll: list.New(), m: map[string]*list.Element{}}
}

// NewBytes creates an LRU of byte slices, each taking its capacity: the memory it holds. A slice of a larger buffer
// (the Bytes of a bytes.Buffer, up to twice as large as what it holds) keeps all of it, and counted by its length the
// cache would hold more than its budget.
func NewBytes(name string, maxBytes int64) *LRU[[]byte] {
	return NewLRU(name, maxBytes, func(b []byte) int64 { return int64(cap(b)) })
}

// Get returns the value of key, if there is one that has not expired, and marks it as used.
func (c *LRU[V]) Get(ctx context.Context, key string) (V, bool, error) {
	var zero V
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.m[key]
	if !ok {
		return zero, false, nil
	}
	it := el.Value.(*lruItem[V])
	if it.expired(time.Now()) {
		c.remove(ctx, el)
		return zero, false, nil
	}
	c.ll.MoveToFront(el)
	return it.val, true, nil
}

// Set keeps val under key; ttl 0 = no expiry. A value above half of the budget is not kept (nor the one key had).
func (c *LRU[V]) Set(ctx context.Context, key string, val V, ttl time.Duration) error {
	entrySize := int64(len(key)) + c.sizeOf(val)
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.m[key]; ok {
		c.remove(ctx, el)
	}
	if entrySize > c.max/2 {
		return nil
	}
	it := &lruItem[V]{key: key, val: val, size: entrySize}
	if ttl > 0 {
		it.expires = now.Add(ttl)
	}
	c.m[key] = c.ll.PushFront(it)
	c.used += entrySize
	entries.Add(ctx, 1, c.attrs)
	bytesUsed.Add(ctx, entrySize, c.attrs)
	for c.used > c.max {
		back := c.ll.Back()
		if !back.Value.(*lruItem[V]).expired(now) {
			evictions.Add(ctx, 1, c.attrs) // let go before its time
		}
		c.remove(ctx, back)
	}
	return nil
}

func (c *LRU[V]) remove(ctx context.Context, el *list.Element) {
	it := el.Value.(*lruItem[V])
	c.ll.Remove(el)
	delete(c.m, it.key)
	c.used -= it.size
	entries.Add(ctx, -1, c.attrs)
	bytesUsed.Add(ctx, -it.size, c.attrs)
}

func (it *lruItem[V]) expired(now time.Time) bool {
	return !it.expires.IsZero() && now.After(it.expires)
}

// Size is the number of bytes of the budget currently in use.
func (c *LRU[V]) Size() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.used
}
