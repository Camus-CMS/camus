package plugins

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The feeds of the channels (see plugin.Channel.Feed): a live server that runs a plugin that is a channel whose target
// fetches what is sent to it serves, for each site that uses the plugin, the pages of its live release sent to it,
// among the functions of the live server below the prefix of the site: at /-/channels/<name>.ics (the events, as a
// calendar) and /-/channels/<name>.jsonld (every page, as schema.org describes it). The pages are those everybody may
// see and that are on the net, as the plugin would hear of them; what a feed holds is kept for feedMaxAge, so that a
// calendar that asks often costs one read a few minutes.

// FeedFunction is where the feeds of the channels lie among the functions of the live server, below the prefix of a
// site (/-/channels/, see site.Site.FunctionPath).
const FeedFunction = "channels/"

// FeedAddress is the address of the feed of a channel of a site on the net, in a format; "" for a site without
// base_url.
func FeedAddress(contentSite *site.Site, name, format string) string {
	if contentSite.BaseURL == "" {
		return ""
	}
	return strings.TrimRight(contentSite.BaseURL, "/") + contentSite.FunctionPath(FeedFunction+name+"."+format)
}

// The formats of a feed (the end of its address).
const (
	FeedICS    = "ics"
	FeedJSONLD = "jsonld"
)

// feedMaxAge is how long a feed is kept and may be cached.
const feedMaxAge = 5 * time.Minute

// Feed is what a feed of a channel holds, for a FeedWriter.
type Feed struct {
	Name   string // the plugin
	Title  string // of the channel, in the language of the site where the plugin translates it
	Format string // FeedICS or FeedJSONLD
	// Address is where the feed is on the net ("" where the site has no public address).
	Address string
	Pages   []FeedPage
}

// FeedPage is a page of the live release sent to the channel.
type FeedPage struct {
	ResourcePath string
	Address      string
	// Channel are the values of the fields of the channel for the page.
	Channel map[string]string
}

// FeedWriter writes a feed of a site, its pages read from the live release.
type FeedWriter func(
	ctx context.Context, live *publish.ReleaseDriver, contentSite *site.Site, feed Feed,
) ([]byte, error)

// feedCache keeps the feeds written, by release, site, channel and format, each until it expires.
type feedCache struct {
	mu    sync.Mutex
	feeds map[string]keptFeed
}

type keptFeed struct {
	body    []byte
	expires time.Time
}

// maxFeeds is how many feeds are kept at most; beyond, all are written again.
const maxFeeds = 200

func (c *feedCache) get(key string, now time.Time) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept, ok := c.feeds[key]
	if !ok || now.After(kept.expires) {
		return nil, false
	}
	return kept.body, true
}

func (c *feedCache) put(key string, body []byte, expires time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.feeds == nil || len(c.feeds) >= maxFeeds {
		c.feeds = map[string]keptFeed{}
	}
	c.feeds[key] = keptFeed{body: body, expires: expires}
}

// Feeds answers visitors the feeds of the channels (FeedFunction): source is the live release that serves a request,
// and its site (nil: none); write writes a feed.
func (h *Host) Feeds(
	source func(*http.Request) (*publish.ReleaseDriver, *site.Site), write FeedWriter,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed.", http.StatusMethodNotAllowed)
			return
		}
		name, format, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"+FeedFunction), ".")
		plug := h.Plugin(name)
		live, contentSite := source(r)
		if plug == nil || (format != FeedICS && format != FeedJSONLD) || live == nil || contentSite == nil ||
			contentSite.Disabled {
			http.NotFound(w, r)
			return
		}
		if _, uses := contentSite.Plugins[name]; !uses {
			http.NotFound(w, r)
			return
		}
		manifest, ok := plug.Manifest()
		if !ok {
			w.Header().Set("Retry-After", "10")
			http.Error(w, "The plugin is starting.", http.StatusServiceUnavailable)
			return
		}
		if manifest.Channel == nil || !manifest.Channel.Feed {
			http.NotFound(w, r)
			return
		}
		now := time.Now()
		key := live.Revision() + "|" + contentSite.Name + "|" + name + "|" + format
		body, ok := h.feeds.get(key, now)
		if !ok {
			var err error
			if body, err = h.writeFeed(r.Context(), live, contentSite, manifest, name, format, write); err != nil {
				h.log.ErrorContext(r.Context(), "a feed could not be written", "plugin", name,
					"site", contentSite.Name, "format", format, "err", err)
				http.Error(w, "The feed could not be written.", http.StatusInternalServerError)
				return
			}
			h.feeds.put(key, body, now.Add(feedMaxAge))
		}
		if format == FeedICS {
			w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
			w.Header().Set("Content-Disposition", `inline; filename="`+name+`.ics"`)
		} else {
			w.Header().Set("Content-Type", "application/ld+json; charset=utf-8")
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(body)
	})
}

// writeFeed writes the feed of the channel name in the format: the pages of the live release sent to it, of the types
// it takes.
func (h *Host) writeFeed(
	ctx context.Context, live *publish.ReleaseDriver, contentSite *site.Site, manifest *plugin.Manifest,
	name, format string, write FeedWriter,
) ([]byte, error) {
	sent, err := h.SentPages(ctx, live, contentSite)
	if err != nil {
		return nil, err
	}
	feed := Feed{Name: name, Title: manifest.Title, Format: format}
	if translated := manifest.Translations[contentSite.Language()][manifest.Title]; translated != "" {
		feed.Title = translated
	}
	if contentSite.BaseURL != "" {
		feed.Address = FeedAddress(contentSite, name, format)
	}
	for _, address := range slices.Sorted(maps.Keys(sent)) {
		page := sent[address]
		values, ok := page.Channels[name]
		if !ok || page.Over || !ChannelTakes(manifest, page.Type) {
			continue
		}
		feed.Pages = append(feed.Pages, FeedPage{ResourcePath: page.ResourcePath, Address: address, Channel: values})
	}
	return write(ctx, live, contentSite, feed)
}
