package pipeline

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/cache"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/telemetry"
	"github.com/camus-cms/camus/internal/theme"
)

// ---- Phase 5: Cache ---------------------------------------------------------

// Cache keeps what Render produces, but only when the source is a release: a release never changes and its revision is
// part of the key, so invalidation is never needed. On a hit Render does not run at all. Rendered pages (and the files
// a site makes, the sitemap) are keyed by release, link parameters, link base, site, view, path, page number,
// audience (see audience) and the hidden parts of the site the one who asks sees (see Sight); a page that is being
// edited is never cached, and one that depends on the time of day only lives until its next change (see
// render.Output.ValidUntil). Theme files are kept too, up to maxCachedAsset.
//
// The store keeps the output itself, not bytes made from it (see NewStore): a hit costs no decoding, and every request
// that gets it sends the same one, so nobody may change it.
//
// A miss is rendered once per key, however many requests ask for it at the same time: the first one renders, the others
// wait and send what it produced. That matters when an entry runs out under load, and most for event lists and
// archives, which all run out together at the fixed moment an event begins or ends. The waiting is per process; several
// replicas still render once each.
type Cache struct {
	Store cache.Cache[*render.Output] // nil: nothing is cached
	TTL   time.Duration
	// Switch tells which packages their catalogs switched off (see theme.Switch; nil: none are): what is kept while
	// one set is switched off is not sent once another is, the release being the same.
	Switch theme.Switch

	mu      sync.Mutex
	flights map[string]*flight // key → the render running for it
}

// flight is a render that other requests for the same key wait for. out is set before done is closed, and only when the
// render produced output: after an error each waiting request renders for itself, because the error may be the first
// request's own (its client went away).
type flight struct {
	done chan struct{}
	out  *render.Output
}

const maxCachedAsset = 256 << 10 // larger files are not kept in the cache

// NewStore makes the memory cache of rendered output, with a budget of maxBytes; it is named pages in the metrics.
func NewStore(maxBytes int64) *cache.LRU[*render.Output] {
	return cache.NewLRU("pages", maxBytes, outputSize)
}

// outputSize is about what an output takes in the cache: its body, content type and headers, and what the cache spends
// around each entry (the output itself, the place in the list and in the map).
func outputSize(out *render.Output) int64 {
	n := 256 + len(out.Body) + len(out.ContentType)
	for k, v := range out.Headers {
		n += 64 + len(k) + len(v)
	}
	return int64(n)
}

// Name names the phase in logs.
func (*Cache) Name() string { return "cache" }

// Wrap answers from the cache when it can and keeps what the phases after it produce; requests for the same key
// wait for one render.
func (cc *Cache) Wrap(next Handler) Handler {
	if cc.Store == nil {
		return next
	}
	return func(reqCtx *Context) error {
		key := cc.key(reqCtx)
		if key == "" {
			return next(reqCtx)
		}
		if out, ok, err := cc.Store.Get(reqCtx.R.Context(), key); err == nil && ok && fresh(out, reqCtx.Now) {
			reqCtx.Out = out
			observeCache(reqCtx, telemetry.CacheHit)
			return nil
		}
		fl, first := cc.join(key)
		if !first {
			select {
			case <-fl.done:
			case <-reqCtx.R.Context().Done():
				return reqCtx.R.Context().Err()
			}
			if out := fl.out; out != nil && fresh(out, reqCtx.Now) {
				reqCtx.Out = out // the dispatcher only reads it, so all of them can send the same one
				observeCache(reqCtx, telemetry.CacheWait)
				return nil
			}
			observeCache(reqCtx, telemetry.CacheMiss)
			return next(reqCtx)
		}
		observeCache(reqCtx, telemetry.CacheMiss)
		defer cc.leave(key, fl) // deferred: a panicking render must not leave the others waiting
		if err := next(reqCtx); err != nil || reqCtx.Out == nil || reqCtx.Out.Alone {
			return err // what was made for the request alone, the others waiting make for themselves
		}
		fl.out = reqCtx.Out
		cc.store(reqCtx, key)
		return nil
	}
}

// join returns the render running for key and false, or registers a new one and returns true: the caller renders.
func (cc *Cache) join(key string) (*flight, bool) {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	if fl, ok := cc.flights[key]; ok {
		return fl, false
	}
	if cc.flights == nil {
		cc.flights = map[string]*flight{}
	}
	fl := &flight{done: make(chan struct{})}
	cc.flights[key] = fl
	return fl, true
}

// leave ends the render for key and wakes those waiting for it. Requests arriving from now on find the entry in the
// cache (or render again, if it was not kept).
func (cc *Cache) leave(key string, fl *flight) {
	cc.mu.Lock()
	delete(cc.flights, key)
	cc.mu.Unlock()
	close(fl.done)
}

// key is the cache key of the request, or "" if what is produced for it must not be cached; with what is switched off
// (see Cache.Switch).
func (cc *Cache) key(reqCtx *Context) string {
	key := cc.releaseKey(reqCtx)
	if key == "" || cc.Switch == nil {
		return key
	}
	if generation := cc.Switch.Generation(); generation != "" {
		key += "|off:" + generation
	}
	return key
}

// releaseKey is the cache key of the request within its release, or "" if what is produced for it must not be cached.
func (*Cache) releaseKey(reqCtx *Context) string {
	revision := revisionOf(reqCtx.Source)
	if revision == "" {
		return ""
	}
	switch {
	case reqCtx.Kind == KindAsset:
		return strings.Join([]string{"camus", revision, "asset", reqCtx.Site.Name, reqCtx.ResourcePath}, "|")
	case forItself(reqCtx) && reqCtx.Kind != KindSiteFile:
		return "" // what a search finds depends on who asks; a filter of events may be anything
	case reqCtx.Marks:
		return "" // the marks of the fields are for the form editor that asked, never for whoever comes next
	case reqCtx.Kind == KindModel && !reqCtx.EditAvail, reqCtx.Kind == KindSiteFile, reqCtx.Kind == KindNotFound:
		lq := ""
		if lp, ok := reqCtx.Source.(resource.LinkParams); ok {
			lq = lp.LinkQuery() // influences the generated links, and therefore the cache key too
		}
		// The page number changes the output (lists with paging) and therefore belongs in the key.
		return strings.Join(
			[]string{
				"camus",
				revision,
				lq,
				reqCtx.LinkBase,
				reqCtx.HostLanguage, // robots.txt, the sitemap and the not-found page of its hosts
				reqCtx.Site.Name,
				reqCtx.View,
				reqCtx.ResourcePath,
				reqCtx.below, // the address below a redirect that sends on every one (see Translate.below)
				"p" + strconv.Itoa(reqCtx.Page),
				audience(reqCtx.Principal),
				reqCtx.sight,
			},
			"|",
		)
	}
	return "" // media files are streamed by the dispatcher and never get here
}

// audience is whom an output was made for, as its key names it: the lists of a page show the pages the one who asks may
// see (see render.Env.SetViewer), so what visitors who signed in get is kept apart, once per set of roles; "" for those
// who have not.
func audience(principal *authz.Principal) string {
	if principal == nil {
		return ""
	}
	return fmt.Sprintf("@%t%q", principal.MustChangePassword, slices.Sorted(slices.Values(principal.Roles)))
}

// fresh says whether out may still be sent at now: a time-dependent page (upcoming events) runs out at a fixed point in
// time, even if the cache still holds it.
func fresh(out *render.Output, now time.Time) bool {
	return out.ValidUntil == 0 || now.Unix() < out.ValidUntil
}

// store keeps reqCtx.Out for at most the TTL; a time-dependent page only until it changes.
func (cc *Cache) store(reqCtx *Context, key string) {
	out, ttl := reqCtx.Out, cc.TTL
	if reqCtx.Kind == KindAsset && len(out.Body) > maxCachedAsset {
		return
	}
	if out.ValidUntil > 0 {
		if rem := time.Duration(out.ValidUntil-reqCtx.Now.Unix()) * time.Second; rem < ttl {
			ttl = rem
		}
	}
	if ttl <= 0 {
		return
	}
	kept := *out
	kept.Body = bytes.Clone(out.Body) // as long as it is: a rendered body may sit in a larger buffer
	_ = cc.Store.Set(reqCtx.R.Context(), key, &kept, ttl)
}
