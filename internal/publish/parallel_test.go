package publish_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/publish"
)

// slowStore takes a moment for every blob, as a store across a network does, and counts how many are stored at once.
type slowStore struct {
	publish.Store
	inFlight, most atomic.Int64
	broken         string // content that cannot be stored
}

func (s *slowStore) PutBlob(ctx context.Context, data []byte) (string, error) {
	now := s.inFlight.Add(1)
	defer s.inFlight.Add(-1)
	for {
		most := s.most.Load()
		if now <= most || s.most.CompareAndSwap(most, now) {
			break
		}
	}
	time.Sleep(5 * time.Millisecond)
	if s.broken != "" && string(data) == s.broken {
		return "", errors.New("the disk is full")
	}
	return s.Store.PutBlob(ctx, data)
}

// A publish stores many files at once, but never more than 16; one that cannot be stored stops it, and what is live
// stays live.
func TestPublishStoresFilesSideBySide(t *testing.T) {
	ctx := context.Background()
	files := map[string][]byte{"/sites/demo/index.yaml": page("Home")}
	for d := range 8 {
		for f := range 10 {
			files[fmt.Sprintf("/sites/demo/d%d/f%d.txt", d, f)] = fmt.Appendf(nil, "file %d/%d", d, f)
		}
	}
	pub, src, _ := setup(t, files)
	slow := &slowStore{Store: pub.Store}
	pub.Store = slow
	v1, err := pub.Publish(ctx, src, publish.Options{Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	if most := slow.most.Load(); most < 2 || most > 16 {
		t.Errorf("%d blobs stored at once", most)
	}
	if v1.Files != 81 || content(t, pub, v1, "/sites/demo/d3/f7.txt") != "file 3/7" {
		t.Fatalf("release of %d files", v1.Files)
	}

	_ = src.Put(ctx, "/sites/demo/d5/new.txt", []byte("cannot be stored"))
	slow.broken = "cannot be stored"
	if _, err := pub.Publish(ctx, src, publish.Options{Activate: true}); err == nil ||
		!strings.Contains(err.Error(), "the disk is full") {
		t.Fatalf("published despite a file that could not be stored: %v", err)
	}
	if active, err := pub.Store.Active(ctx); err != nil || active.ReleaseID != v1.ID {
		t.Errorf("active: %+v %v", active, err)
	}
}
