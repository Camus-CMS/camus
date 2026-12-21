package plugins

import (
	"context"
	"errors"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The events of pages (plugin.EventPagePublished, …): for each site that uses a plugin which asks for them, the pages
// everybody may see in the release that is live now are compared with those of the release the plugin heard of last,
// at the moment it looked then, by their addresses. A page there now and not before is published (new, moved here,
// open to everybody now, its time to go off the net moved, or its site uses the plugin since this release); one there
// before and not now is withdrawn (also one whose time to go off the net came, see access.Index.Offline: the plugin
// hears of it at that time, without a release); one in both whose file changed is changed. A translation changes also
// when its original does, whose shared fields it shows, and goes off the net with it. Only pages of the types the
// plugin names are read.

// livePage is a page everybody may see in a release.
type livePage struct {
	resourcePath string
	address      string
	hash         string // of its file, and of the file of its original for a translation: whether it changed
	pageType     string
	title        string
	original     string    // the address of the original it translates, "" for none
	offline      time.Time // from when it is off the net, with its original (see access.Index.Offline); zero: never
	// ends is when it is over: the end of an event, of the last date of a series (see eventEnd); zero for a page that
	// is no event, and for a series without an end.
	ends time.Time
	// channels are the channels it is sent to (see plugin.Channel), each with the values of its fields: the page's
	// own and those of the folders above it (see chooseChannels).
	channels map[string]map[string]string
}

// pageHead is what is kept of the file of a page: its type and title, the original it translates, and the channels
// its metadata choose (meta.channels, see chooseChannels).
type pageHead struct {
	pageType, title, original string
	channels                  map[string]any
	when                      map[string]any // the fields that say when an event is (start, end, repeat)
}

// pageReader reads the pages of the releases, and keeps what it read: the type and title of the file of a page by its
// hash, and the public pages of a site in the releases it read last.
type pageReader struct {
	trees  *publish.TreeCache
	access access.Cache

	mu      sync.Mutex
	heads   map[string]pageHead            // hash of a file → its type and title
	sets    map[string]map[string]livePage // release, site and types → the public pages by address
	folders map[string]map[string]any      // hash of the metadata of a folder → the channels they choose
}

// The bounds of what a pageReader keeps.
const (
	maxHeads = 100000
	maxSets  = 16
)

// pageSet is the set of types a plugin asks for (nil: every type; empty: no events of pages at all).
type pageSet map[string]bool

func (s pageSet) has(pageType string) bool { return s == nil || s[pageType] }

func (s pageSet) key() string {
	if s == nil {
		return "*"
	}
	return strings.Join(slices.Sorted(maps.Keys(s)), ",")
}

// pageSubscriptions are the events of pages the manifest asks for, each with the types of the pages; types is the set
// of all of them (nil: every type), ok false when it asks for none.
func pageSubscriptions(manifest *plugin.Manifest) (subscribed map[string]pageSet, types pageSet, ok bool) {
	subscribed, types = map[string]pageSet{}, pageSet{}
	every := false
	for _, sub := range manifest.Events {
		if !plugin.IsPageEvent(sub.Type) {
			continue
		}
		set, seen := subscribed[sub.Type]
		switch {
		case len(sub.PageTypes) == 0:
			subscribed[sub.Type], every = nil, true
			continue
		case seen && set == nil: // every type already
			continue
		case !seen:
			set = pageSet{}
		}
		for _, pageType := range sub.PageTypes {
			set[pageType], types[pageType] = true, true
		}
		subscribed[sub.Type] = set
	}
	if every {
		types = nil
	}
	return subscribed, types, len(subscribed) > 0
}

// publicPages are the pages of the site of the types that everybody may see in the release (driver), by their
// addresses.
func (r *pageReader) publicPages(
	ctx context.Context, driver *publish.ReleaseDriver, contentSite *site.Site, types pageSet,
) (map[string]livePage, error) {
	key := driver.Revision() + "|" + contentSite.Name + "|" + contentSite.Root + "|" + types.key()
	r.mu.Lock()
	known, ok := r.sets[key]
	r.mu.Unlock()
	if ok {
		return known, nil
	}
	index, err := r.access.Index(ctx, driver, contentSite)
	if err != nil {
		return nil, err
	}
	pages := map[string]livePage{}
	seen := map[string]bool{}
	folders := map[string]map[string]any{} // folder → the channels its metadata choose
	err = walkPages(ctx, driver, contentSite.Root, func(resourcePath string) error {
		address, ok := contentSite.PublicPath(resourcePath)
		if !ok || seen[address] { // a folder page that a page of the same name shadows is not reachable
			return nil
		}
		seen[address] = true
		if !index.Of(address).Who.IsPublic() {
			return nil
		}
		hash, err := driver.Hash(ctx, resourcePath)
		if err != nil {
			return err
		}
		head, err := r.head(ctx, driver, resourcePath, hash)
		if err != nil || !types.has(head.pageType) {
			return nil //nolint:nilerr // a page that cannot be read is no page anybody sees
		}
		offline := index.Offline(address)
		if head.original != "" && head.original != address {
			offline = earliest(offline, index.Offline(head.original))
		}
		var levels []map[string]any
		for _, dir := range folderChain(contentSite.Root, resourcePath) {
			chosen, known := folders[dir]
			if !known {
				if chosen, err = r.folderChannels(ctx, driver, dir); err != nil {
					return err
				}
				folders[dir] = chosen
			}
			levels = append(levels, chosen)
		}
		pages[address] = livePage{
			resourcePath: resourcePath, address: address, hash: hash, pageType: head.pageType, title: head.title,
			original: head.original, offline: offline, channels: chooseChannels(append(levels, head.channels)...),
			ends: eventEnd(head.when, contentSite.Location()),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for address, page := range pages { // a translation shows the shared fields of its original (of the same type)
		if original, ok := pages[page.original]; ok && page.original != address {
			page.hash += "+" + original.hash
			if page.ends.IsZero() {
				page.ends = original.ends // the times of an event are its original's
			}
			pages[address] = page
		}
	}
	r.mu.Lock()
	if r.sets == nil {
		r.sets = map[string]map[string]livePage{}
	}
	if len(r.sets) >= maxSets {
		clear(r.sets) // the next rounds read them again
	}
	r.sets[key] = pages
	r.mu.Unlock()
	return pages, nil
}

// onlineAt are the pages that are on the net at a moment: those whose time to go off it lies after the moment.
func onlineAt(pages map[string]livePage, at time.Time) map[string]livePage {
	var out map[string]livePage // a copy, once a page is off the net
	for address, page := range pages {
		if page.offline.IsZero() || at.Before(page.offline) {
			continue
		}
		if out == nil {
			out = maps.Clone(pages)
		}
		delete(out, address)
	}
	if out == nil {
		return pages
	}
	return out
}

// overAt says whether the page is an event that is over at a moment.
func (p livePage) overAt(at time.Time) bool { return !p.ends.IsZero() && p.ends.Before(at) }

// eventEnd is when a page with these fields is over, in loc where its times have no offset: the end of an event (see
// model.EventSpan), of the last date of a series; zero for a page that is no event (it has no start), and for a
// series without an end.
func eventEnd(fields map[string]any, loc *time.Location) time.Time {
	span, ok := model.EventSpan(fields, "start", "end", loc)
	if !ok {
		return time.Time{}
	}
	rule, err := model.ParseRepeat(fields[model.RepeatField])
	switch {
	case err != nil || rule == nil:
		return span.End
	case !rule.Ends():
		return time.Time{}
	}
	if last, ok := rule.Last(span, loc); ok {
		return last.End
	}
	return span.End
}

// nextOffline is the first time after a moment at which one of the pages goes off the net; zero when none does.
func nextOffline(pages map[string]livePage, after time.Time) time.Time {
	var next time.Time
	for _, page := range pages {
		if page.offline.After(after) {
			next = earliest(next, page.offline)
		}
	}
	return next
}

// earliest is the earlier of two times, where zero is none.
func earliest(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}

// head is the type and title of the page in the file with hash.
func (r *pageReader) head(ctx context.Context, driver resource.Driver, resourcePath, hash string) (pageHead, error) {
	r.mu.Lock()
	head, ok := r.heads[hash]
	r.mu.Unlock()
	if ok {
		return head, nil
	}
	pageModel, err := readPage(ctx, driver, resourcePath)
	if err != nil {
		return pageHead{}, err
	}
	head = pageHead{pageType: pageModel.Type, title: pageModel.Title}
	head.channels, _ = pageModel.Meta[ChannelsField].(map[string]any)
	for _, field := range []string{"start", "end", model.RepeatField} {
		if value, ok := pageModel.Fields[field]; ok {
			if head.when == nil {
				head.when = map[string]any{}
			}
			head.when[field] = value
		}
	}
	if link, ok := pageModel.Meta[model.TranslationField].(string); ok {
		if original, ok := model.ParseRef(link); ok {
			head.original = path.Clean(original)
		}
	}
	r.mu.Lock()
	if r.heads == nil || len(r.heads) >= maxHeads {
		r.heads = map[string]pageHead{}
	}
	r.heads[hash] = head
	r.mu.Unlock()
	return head, nil
}

func readPage(ctx context.Context, driver resource.Driver, resourcePath string) (*model.Model, error) {
	loaded, err := driver.Get(ctx, resourcePath)
	if err != nil {
		return nil, err
	}
	return model.Parse(loaded.Path, loaded.Data)
}

// walkPages calls page for every page below dir, the files of a folder before its folders; files and folders whose
// names start with "_" or "." are no pages.
func walkPages(ctx context.Context, src resource.Driver, dir string, page func(resourcePath string) error) error {
	entries, err := src.List(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var folders []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name, "_") || strings.HasPrefix(entry.Name, ".") {
			continue
		}
		full := path.Join(dir, entry.Name)
		switch {
		case entry.IsDir:
			folders = append(folders, full)
		case model.IsModelFile(entry.Name):
			if err := page(full); err != nil {
				return err
			}
		}
	}
	for _, folder := range folders {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := walkPages(ctx, src, folder, page); err != nil {
			return err
		}
	}
	return nil
}

// pageChange is an event of a page: its type, and the page as the release holds it (as it was, when it is withdrawn).
type pageChange struct {
	eventType string
	page      livePage
	from      *publish.ReleaseDriver // the release that holds the page
}

// pageChanges compares the public pages of a site before and now: those withdrawn first (a page that moved is
// withdrawn at its old address before it is published at its new one), then those published, then those changed, each
// in the order of their addresses.
func pageChanges(before, now map[string]livePage, old, current *publish.ReleaseDriver) []pageChange {
	var withdrawn, published, changed []pageChange
	for _, address := range slices.Sorted(maps.Keys(before)) {
		if _, still := now[address]; !still {
			withdrawn = append(withdrawn, pageChange{plugin.EventPageWithdrawn, before[address], old})
		}
	}
	for _, address := range slices.Sorted(maps.Keys(now)) {
		page := now[address]
		was, ok := before[address]
		switch {
		case !ok:
			published = append(published, pageChange{plugin.EventPagePublished, page, current})
		case was.hash != page.hash:
			changed = append(changed, pageChange{plugin.EventPageChanged, page, current})
		}
	}
	return slices.Concat(withdrawn, published, changed)
}

// pageOf is the page of a change as the plugin name sees it, its fields read from the release that holds it.
func (h *Host) pageOf(
	ctx context.Context, change pageChange, contentSite *site.Site, name string,
) (plugin.Page, error) {
	pageModel, err := readPage(ctx, change.from, change.page.resourcePath)
	if err != nil {
		return plugin.Page{}, err
	}
	pageModel = h.shown(ctx, change.from, contentSite, pageModel)
	out := livePageOf(pageModel, change.page.address, contentSite, change.eventType != plugin.EventPageWithdrawn)
	out.JSONLD = h.describe(ctx, change.from, contentSite, pageModel)
	out.Channel = maps.Clone(change.page.channels[name])
	return out, nil
}

// livePageOf is a page, read from a release, as a plugin sees it.
func livePageOf(pageModel *model.Model, address string, contentSite *site.Site, live bool) plugin.Page {
	out := plugin.Page{
		URL: address, Type: pageModel.Type, Title: pageModel.Title, Language: contentSite.LanguageOf(address),
		Fields: pageModel.Fields, Meta: pageModel.Meta, Live: live,
	}
	out.Link = contentSite.URL(address) // "" without base_url
	return out
}

// LivePage is the page at resourcePath as the plugin name sees it in an action: as the live release (live) holds it,
// if everybody may see it there, with what schema.org says of it and the values of the fields of the channel name
// where the page is sent to it; else, with Live false, its address, type and title as current (the working tree) has
// them. ok is false when the path is no page of the site.
func (h *Host) LivePage(
	ctx context.Context, live, current resource.Driver, contentSite *site.Site, resourcePath, name string,
) (plugin.Page, bool, error) {
	address, ok := contentSite.PublicPath(resourcePath)
	if !ok {
		return plugin.Page{}, false, nil
	}
	if live != nil {
		index, err := access.Build(ctx, live, contentSite)
		if err != nil {
			return plugin.Page{}, false, err
		}
		if index.Of(address).Who.IsPublic() {
			pageModel, err := readPage(ctx, live, resourcePath)
			if err == nil {
				channels, err := ChannelsOf(ctx, live, contentSite, resourcePath, pageModel)
				if err != nil {
					return plugin.Page{}, false, err
				}
				shown := h.shown(ctx, live, contentSite, pageModel)
				page := livePageOf(shown, address, contentSite, true)
				page.JSONLD = h.describe(ctx, live, contentSite, shown)
				page.Channel = maps.Clone(channels[name])
				return page, true, nil
			}
			if !errors.Is(err, resource.ErrNotFound) && !errors.Is(err, model.ErrInvalid) {
				return plugin.Page{}, false, err
			}
		}
	}
	pageModel, err := readPage(ctx, current, resourcePath)
	if errors.Is(err, resource.ErrNotFound) || errors.Is(err, model.ErrInvalid) {
		return plugin.Page{}, false, nil
	}
	if err != nil {
		return plugin.Page{}, false, err
	}
	page := livePageOf(pageModel, address, contentSite, false)
	page.Fields, page.Meta = nil, nil
	return page, true, nil
}
