package cache

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func TestLRUByteBudgetAndOrder(t *testing.T) {
	ctx := context.Background()
	lru := NewBytes("test", 100)
	val := func(n int) []byte { return bytes.Repeat([]byte{'x'}, n) }
	_ = lru.Set(ctx, "a", val(40), 0) // an entry takes its key too: 41 bytes
	_ = lru.Set(ctx, "b", val(40), 0)
	if _, ok, _ := lru.Get(ctx, "a"); !ok { // a is now the most recently used
		t.Fatal("a must be present")
	}
	_ = lru.Set(ctx, "c", val(40), 0) // budget exceeded: b (unused for the longest time) is evicted
	if _, ok, _ := lru.Get(ctx, "b"); ok {
		t.Error("least recently used entry must be evicted")
	}
	if _, ok, _ := lru.Get(ctx, "a"); !ok {
		t.Error("recently used entry must survive")
	}
	if lru.Size() != 82 {
		t.Errorf("size = %d", lru.Size())
	}
	_ = lru.Set(ctx, "huge", val(60), 0) // > half of the budget: not kept
	if _, ok, _ := lru.Get(ctx, "huge"); ok {
		t.Error("values above half of the budget must not be stored")
	}
	_ = lru.Set(ctx, "a", val(10), 0) // overwriting adjusts the size
	if lru.Size() != 52 {
		t.Errorf("size after overwrite = %d", lru.Size())
	}
	_ = lru.Set(ctx, "ttl", val(1), time.Millisecond)
	time.Sleep(5 * time.Millisecond)
	if _, ok, _ := lru.Get(ctx, "ttl"); ok {
		t.Error("expired entry must disappear")
	}
	if lru.Size() != 52 {
		t.Errorf("an expired entry must give its bytes back: size = %d", lru.Size())
	}
}

// Any value can be kept, with the size its function tells; Get hands out the value itself.
func TestLRUKeepsValuesAsTheyAre(t *testing.T) {
	ctx := context.Background()
	type page struct{ body string }
	lru := NewLRU("test", 1000, func(p *page) int64 { return int64(len(p.body)) })
	kept := &page{body: "hello"}
	_ = lru.Set(ctx, "k", kept, time.Minute)
	got, ok, _ := lru.Get(ctx, "k")
	if !ok || got != kept {
		t.Errorf("got %v, %v; want the value that was set", got, ok)
	}
	if lru.Size() != 6 {
		t.Errorf("size = %d, want key and body", lru.Size())
	}
	if _, ok, _ := lru.Get(ctx, "missing"); ok {
		t.Error("a missing key must not be found")
	}
}

// A value too large to keep drops the one its key had: that one is out of date.
func TestLRUTooLargeDropsTheOldValue(t *testing.T) {
	ctx := context.Background()
	lru := NewBytes("test", 100)
	_ = lru.Set(ctx, "k", []byte("old"), 0)
	_ = lru.Set(ctx, "k", bytes.Repeat([]byte{'x'}, 80), 0)
	if _, ok, _ := lru.Get(ctx, "k"); ok || lru.Size() != 0 {
		t.Errorf("the old value must be gone: found %v, size %d", ok, lru.Size())
	}
}
