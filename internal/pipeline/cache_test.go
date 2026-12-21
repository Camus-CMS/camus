package pipeline

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/camus-cms/camus/internal/cache"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// release is a source that shows a release; the cache only asks it for the revision.
type release struct {
	resource.Driver
	revision string
}

func (r release) Revision() string { return r.revision }

// renderer stands in for Render and counts how often it runs.
type renderer struct {
	runs int
	out  render.Output
}

func (r *renderer) next(reqCtx *Context) error {
	r.runs++
	out := r.out
	reqCtx.Out = &out
	return nil
}

var noon = time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)

func pageRequest(src resource.Driver, now time.Time) *Context {
	return &Context{
		R: httptest.NewRequest(http.MethodGet, "/a", nil), Site: &site.Site{Name: "demo"}, Source: src,
		Kind: KindModel, View: "full", Page: 1, ResourcePath: "/sites/demo/a.yaml", Now: now,
	}
}

func TestCacheServesARenderedPageAgain(t *testing.T) {
	fake := &renderer{out: render.Output{Status: 200, ContentType: "text/html", Body: []byte("page")}}
	handler := (&Cache{Store: NewStore(0), TTL: time.Minute}).Wrap(fake.next)
	src := release{revision: "r1"}

	for range 2 {
		c := pageRequest(src, noon)
		if err := handler(c); err != nil {
			t.Fatal(err)
		}
		if string(c.Out.Body) != "page" || c.Out.ContentType != "text/html" {
			t.Errorf("out = %+v", c.Out)
		}
	}
	if fake.runs != 1 {
		t.Errorf("rendered %d times, want 1: the second request must come from the cache", fake.runs)
	}

	// View, page number and release are part of the key.
	other := []*Context{pageRequest(src, noon), pageRequest(src, noon), pageRequest(release{revision: "r2"}, noon)}
	other[0].View, other[1].Page = "api", 2
	for _, c := range other {
		_ = handler(c)
	}
	if fake.runs != 4 {
		t.Errorf("rendered %d times, want 4: another view, page or release is another entry", fake.runs)
	}
}

// What a search finds or a filter of events picks is made for its request alone: visitors can type in anything.
func TestCacheLeavesSearchesAndFiltersAlone(t *testing.T) {
	fake := &renderer{out: render.Output{Status: 200, ContentType: "text/html", Body: []byte("page")}}
	handler := (&Cache{Store: NewStore(0), TTL: time.Minute}).Wrap(fake.next)
	src := release{revision: "r1"}
	for _, query := range []string{"?q=jazz", "?place=Halle", "?from=2026-12-01", "?to=2026-12-31", "?q=jazz"} {
		c := pageRequest(src, noon)
		c.R = httptest.NewRequest(http.MethodGet, "/a"+query, nil)
		if err := handler(c); err != nil {
			t.Fatal(err)
		}
	}
	if fake.runs != 5 {
		t.Errorf("rendered %d times, want 5: none of them is kept", fake.runs)
	}
}

// The cache keeps the output itself: every hit sends the same one, without decoding it. Its body is a copy of its own,
// as long as it is, not the buffer the render wrote into.
func TestCacheKeepsTheOutputItself(t *testing.T) {
	buffer := make([]byte, 4, 1024)
	copy(buffer, "page")
	handler := (&Cache{Store: NewStore(0), TTL: time.Minute}).Wrap(func(reqCtx *Context) error {
		reqCtx.Out = &render.Output{Status: 200, ContentType: "text/html", Body: buffer}
		return nil
	})
	src := release{revision: "r1"}
	_ = handler(pageRequest(src, noon))
	copy(buffer, "gone")
	first, second := pageRequest(src, noon), pageRequest(src, noon)
	_, _ = handler(first), handler(second)
	if first.Out != second.Out {
		t.Error("two hits must send the same output")
	}
	if string(first.Out.Body) != "page" || cap(first.Out.Body) >= cap(buffer) {
		t.Errorf("kept body = %q (cap %d), want its own copy of the rendered page", first.Out.Body, cap(first.Out.Body))
	}
}

func TestCacheOnlyKeepsReleases(t *testing.T) {
	for name, tc := range map[string]struct {
		store cache.Cache[*render.Output]
		ctx   func() *Context
	}{
		"working tree": {NewStore(0), func() *Context { return pageRequest(struct{ resource.Driver }{}, noon) }},
		"editing":      {NewStore(0), func() *Context { c := pageRequest(release{revision: "r1"}, noon); c.EditAvail = true; return c }},
		"no store":     {nil, func() *Context { return pageRequest(release{revision: "r1"}, noon) }},
	} {
		r := &renderer{out: render.Output{Status: 200, Body: []byte("page")}}
		h := (&Cache{Store: tc.store, TTL: time.Minute}).Wrap(r.next)
		_, _ = h(tc.ctx()), h(tc.ctx())
		if r.runs != 2 {
			t.Errorf("%s: rendered %d times, want 2 (never cached)", name, r.runs)
		}
	}
}

// A page with upcoming events is served from the cache only until its content changes.
func TestCacheKeepsTimeDependentPagesUntilTheyChange(t *testing.T) {
	fake := &renderer{out: render.Output{Status: 200, Body: []byte("events"), ValidUntil: noon.Add(10 * time.Second).Unix()}}
	handler := (&Cache{Store: NewStore(0), TTL: time.Hour}).Wrap(fake.next)
	src := release{revision: "r1"}

	for _, at := range []time.Duration{0, 9 * time.Second} {
		_ = handler(pageRequest(src, noon.Add(at)))
	}
	if fake.runs != 1 {
		t.Errorf("rendered %d times before the change, want 1", fake.runs)
	}
	_ = handler(pageRequest(src, noon.Add(10*time.Second)))
	if fake.runs != 2 {
		t.Errorf("rendered %d times, want 2: at ValidUntil the page must be rendered again", fake.runs)
	}
}

func TestCacheKeepsSmallThemeFiles(t *testing.T) {
	assetRequest := func() *Context {
		c := pageRequest(release{revision: "r1"}, noon)
		c.Kind, c.AssetPath, c.ResourcePath = KindAsset, "/css/site.css", "/themes/plain/assets/css/site.css"
		return c
	}
	for name, size := range map[string]int{"small": 100, "large": maxCachedAsset + 1} {
		body := bytes.Repeat([]byte("x"), size)
		fake := &renderer{out: render.Output{Status: 200, ContentType: media.ContentType("/css/site.css"), Body: body}}
		h := (&Cache{Store: NewStore(0), TTL: time.Minute}).Wrap(fake.next)
		_ = h(assetRequest())
		c := assetRequest()
		_ = h(c)
		if !bytes.Equal(c.Out.Body, body) || c.Out.ContentType != media.ContentType("/css/site.css") {
			t.Errorf("%s: wrong output from the cache: %d bytes, %q", name, len(c.Out.Body), c.Out.ContentType)
		}
		if want := map[string]int{"small": 1, "large": 2}[name]; fake.runs != want {
			t.Errorf("%s: loaded %d times, want %d", name, fake.runs, want)
		}
	}
}

// Requests that miss the same entry at the same time render it once: the others wait and send what the first one
// produced.
func TestCacheRendersASimultaneousMissOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Int32
		rendering := make(chan struct{})
		handler := (&Cache{Store: NewStore(0), TTL: time.Minute}).Wrap(func(reqCtx *Context) error {
			runs.Add(1)
			<-rendering
			reqCtx.Out = &render.Output{Status: 200, ContentType: "text/html", Body: []byte("page")}
			return nil
		})
		src := release{revision: "r1"}

		outs := make([]*render.Output, 10)
		var wg sync.WaitGroup
		for i := range outs {
			wg.Go(func() {
				c := pageRequest(src, noon)
				if err := handler(c); err != nil {
					t.Error(err)
				}
				outs[i] = c.Out
			})
		}
		synctest.Wait() // all of them have missed the cache: one renders, the others wait for it
		close(rendering)
		wg.Wait()

		if n := runs.Load(); n != 1 {
			t.Errorf("rendered %d times, want 1 for 10 simultaneous requests", n)
		}
		for i, out := range outs {
			if out == nil || string(out.Body) != "page" {
				t.Errorf("request %d: out = %+v", i, out)
			}
		}
	})
}

// An error is not handed on: it may belong to the first request alone, so each waiting request renders for itself. A
// request whose client goes away while it waits stops waiting.
func TestCacheWaitingRequestsRenderThemselvesAfterAnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Int32
		rendering := make(chan struct{})
		handler := (&Cache{Store: NewStore(0), TTL: time.Minute}).Wrap(func(reqCtx *Context) error {
			if runs.Add(1) == 1 {
				<-rendering
				return errors.New("client gone")
			}
			reqCtx.Out = &render.Output{Status: 200, Body: []byte("page")}
			return nil
		})
		src := release{revision: "r1"}

		errs := make([]error, 4)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() { errs[i] = handler(pageRequest(src, noon)) })
			synctest.Wait() // the first one renders before the others arrive
		}
		ctx, cancel := context.WithCancel(context.Background())
		gone := pageRequest(src, noon)
		gone.R = gone.R.WithContext(ctx)
		var goneErr error
		wg.Go(func() { goneErr = handler(gone) })
		synctest.Wait()
		cancel()
		synctest.Wait()
		if !errors.Is(goneErr, context.Canceled) {
			t.Errorf("waiting request whose client went away: err = %v, want context.Canceled", goneErr)
		}

		close(rendering)
		wg.Wait()
		if errs[0] == nil {
			t.Error("the first request must get its own error")
		}
		for i, err := range errs[1:] {
			if err != nil {
				t.Errorf("waiting request %d: %v, want its own render", i+1, err)
			}
		}
		if n := runs.Load(); n != 4 {
			t.Errorf("rendered %d times, want 4 (the failed render and one for each of the three waiting)", n)
		}
	})
}

// What the first request rendered is not handed to a request that came in after the page's next change of state.
func TestCacheWaitingRequestsSkipAnOutputThatRanOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Int32
		rendering := make(chan struct{})
		handler := (&Cache{Store: NewStore(0), TTL: time.Hour}).Wrap(func(reqCtx *Context) error {
			if runs.Add(1) == 1 {
				<-rendering
			}
			reqCtx.Out = &render.Output{Status: 200, Body: []byte("events"), ValidUntil: noon.Add(10 * time.Second).Unix()}
			return nil
		})
		src := release{revision: "r1"}

		var wg sync.WaitGroup
		wg.Go(func() { _ = handler(pageRequest(src, noon)) })
		synctest.Wait()
		late := pageRequest(src, noon.Add(10*time.Second))
		wg.Go(func() { _ = handler(late) })
		synctest.Wait()
		close(rendering)
		wg.Wait()
		if n := runs.Load(); n != 2 {
			t.Errorf("rendered %d times, want 2: the late request is past ValidUntil", n)
		}
	})
}
