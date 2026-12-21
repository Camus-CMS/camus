package analytics

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
)

// askedBucket counts what is asked of a bucket, by method.
type askedBucket struct {
	objectstore.Bucket
	mu    sync.Mutex
	asked map[string]int
}

func (b *askedBucket) ask(method string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked[method]++
}

func (b *askedBucket) count() map[string]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	counts := map[string]int{}
	for method, n := range b.asked {
		counts[method] = n
	}
	return counts
}

func (b *askedBucket) Get(ctx context.Context, key string) (*objectstore.Object, error) {
	b.ask("get")
	return b.Bucket.Get(ctx, key)
}

func (b *askedBucket) Put(ctx context.Context, key string, data []byte) error {
	b.ask("put")
	return b.Bucket.Put(ctx, key, data)
}

func (b *askedBucket) List(ctx context.Context, dir string) ([]objectstore.Entry, error) {
	b.ask("list")
	return b.Bucket.List(ctx, dir)
}

// A live server that nobody visits asks the store of the statistics nothing but at its start: a platform may stop it
// then, and a bucket bills every request.
func TestACounterNobodyVisitsAsksItsStoreNothing(t *testing.T) {
	bucket, _ := store(t)
	asked := &askedBucket{Bucket: bucket, asked: map[string]int{}}
	counter := &Counter{Store: asked, Replica: "live-1"}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		counter.Run(ctx, 5*time.Millisecond)
		close(done)
	}()
	time.Sleep(100 * time.Millisecond)
	stop()
	<-done
	if counts := asked.count(); counts["put"] != 0 || counts["list"] > 2 {
		t.Errorf("asked %v of the store while nothing was counted: the lists of the start at most", counts)
	}
}
