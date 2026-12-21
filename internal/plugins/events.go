package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/alarm"
	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/translation"
	"github.com/camus-cms/camus/plugin"
)

// Follower follows the release that is live and turns what changed into the events of the plugins: whatever made it
// live (a publish, a request going live at its time, a rollback), each plugin hears of it once, compared with the
// release it heard of last: what changed on its sites (plugin.EventReleaseLive), and the pages of the types it asks
// for that were published, changed or withdrawn (see pages.go). A page whose time to go off the net comes (see
// access.Index.Offline) is withdrawn at that time, while its release stays live. A plugin that was not there when
// releases went live (it did not answer, the server was down) hears of what changed since in one event. One that is
// new hears of nothing that went live before it; but one that was there before anything went live hears of everything
// the first release holds.
type Follower struct {
	Host  *Host
	Store publish.Store
	// Alarm lets something outside wake the follower (see package alarm); nil: nothing does.
	Alarm *alarm.Clock
	// Sealer checks the seal of the activation that is live (see publish.Sealer): the plugins hear of a release only
	// with one that checks, and never of an earlier one put back (see publish.PutBack). nil: of every one.
	Sealer publish.Sealer
	// Diff compares two releases (publish.Publisher.DiffReleases with a limit): what id changed against base.
	Diff func(ctx context.Context, id, base string) (*publish.Diff, error)
	// Delay is how long an event waits after its release went live (see config.PluginDelay), unless Served says that
	// every live server serves it already.
	Delay time.Duration
	// Served says whether every live server answered that it serves a release (see livenotify.Notifier); nil:
	// nothing says so. Its events go out at once then; those that wait already the Host lets go (see Host.Served).
	Served func(release string) bool
	// Source is the source of the events: the address of the editorial server, or "camus".
	Source string
	Log    *slog.Logger

	trees *publish.TreeCache
	pages *pageReader
	once  sync.Once
	nudge chan struct{}
	heard map[string]heardOf // plugin → what it heard of last, as far as this server knows (see Check)
	// resends are the pages to send to channels once more, taken at the next look (see Resend).
	mu      sync.Mutex
	resends []resend
	// With a Sealer: live is the activation taken last, refused the one put back that was logged last.
	live, refused *publish.Activation
}

// resend asks to send a channel the pages of a site that are sent to it once more (see Follower.Resend).
type resend struct {
	plugin, site, by string
}

// Resend sends the channel plug, at its next look at the live release, every page of the site that is sent to it
// there once more, as changed (by: who asked): it notes them anew, as its program or its profile does now, which it
// does otherwise only for a page that changes. Only a channel that asks for the changes of pages hears of them.
func (f *Follower) Resend(plug, siteName, by string) {
	f.mu.Lock()
	f.resends = append(f.resends, resend{plugin: plug, site: siteName, by: by})
	f.mu.Unlock()
	f.Nudge()
}

// heardOf is what a plugin heard of last: the release, and the next time at which a page it follows in it goes off the
// net (zero: none does), when it is to hear of it.
type heardOf struct {
	release string
	next    time.Time
}

// maxPaths is how many paths of a site an event lists; with more, everything of the site counts as changed.
const maxPaths = 1000

// maxTags is how many cache tags of a site an event names; with more, it names the tag of the site.
const maxTags = 500

// Nudge makes Run look at once: a release went live.
func (f *Follower) Nudge() {
	select {
	case f.signal() <- struct{}{}:
	default:
	}
}

func (f *Follower) signal() chan struct{} {
	f.once.Do(func() { f.nudge = make(chan struct{}, 1) })
	return f.nudge
}

// Run looks at once, then when nudged, every interval (for the plugins that told their manifest since), at the time a
// page that a plugin follows goes off the net, and at the times of the schedules of the plugins (see schedules.go),
// until ctx ends.
func (f *Follower) Run(ctx context.Context, interval time.Duration) {
	nudge := f.signal()
	loop := f.Alarm.Loop("events and schedules of the plugins")
	defer loop.Stop()
	for {
		wait := interval
		now := time.Now()
		next := earliest(f.Check(ctx), f.Schedules(ctx, now))
		if !next.IsZero() {
			wait = min(wait, max(time.Until(next), 0))
		}
		if !loop.Sleep(ctx, wait, next, nudge) {
			return
		}
	}
}

// Check gives every plugin the events of the release that is live, unless it heard of it already, and those of the
// pages whose time to go off the net came since it looked. next is the next such time after now (zero: none).
func (f *Follower) Check(ctx context.Context) (next time.Time) {
	if f.trees == nil {
		f.trees, f.heard = publish.NewTreeCache(0), map[string]heardOf{}
		f.pages = &pageReader{trees: f.trees}
	}
	now := time.Now()
	defer func() { next = f.next(now) }()
	activation, err := f.Store.Active(ctx)
	if errors.Is(err, publish.ErrNoActive) {
		f.nothingLive(ctx)
		return
	}
	if err != nil {
		f.Log.ErrorContext(ctx, "plugins: read the active release", "err", err)
		return
	}
	var release *publish.Release
	if f.Sealer != nil {
		last := f.live
		if last == nil { // nothing taken yet: the last activation of the history stands in for it
			if last, release, err = publish.LastSealed(ctx, f.Store, f.Sealer); err != nil {
				f.Log.ErrorContext(ctx, "plugins: read the history of the activations", "err", err)
				return
			}
		}
		if publish.PutBack(activation, last) {
			if f.refused == nil || !f.refused.Is(activation) {
				f.refused = activation
				f.Log.ErrorContext(ctx, "plugins: an activation is refused", "release", activation.ReleaseID,
					"at", activation.At, "err", publish.ErrPutBack)
			}
			activation = last // the plugins hear of what went live after it
		}
		if f.live != nil || last == nil || !activation.Is(last) {
			release = nil // the release LastSealed read is that of last alone
		}
	}
	if release == nil {
		if release, err = publish.ReleaseOf(ctx, f.Store, f.Sealer, *activation); err != nil {
			f.Log.ErrorContext(ctx, "plugins: read the active release", "release", activation.ReleaseID, "err", err)
			return
		}
	}
	f.live = activation
	look := &round{
		follower: f, activation: activation, diffs: map[string]*publish.Diff{},
		releases: map[string]*publish.ReleaseDriver{
			activation.ReleaseID: publish.ReleaseDriverOf(f.Store, release, f.trees), // the one checked
		},
		versions: map[string]map[string][]string{},
	}
	for _, plug := range f.Host.Plugins() {
		if _, ok := plug.Manifest(); !ok {
			continue // one that is not there yet hears of what changed once it is
		}
		if heard, ok := f.heard[plug.Name]; ok && heard.release == activation.ReleaseID &&
			(heard.next.IsZero() || now.Before(heard.next)) {
			continue
		}
		pageNext, err := look.tell(ctx, plug, now)
		if err != nil {
			f.Log.ErrorContext(ctx, "plugins: the events of a release", "plugin", plug.Name,
				"release", activation.ReleaseID, "err", err)
			continue
		}
		f.heard[plug.Name] = heardOf{release: activation.ReleaseID, next: pageNext}
	}
	f.mu.Lock()
	asked := f.resends
	f.resends = nil
	f.mu.Unlock()
	for _, again := range asked {
		plug := f.Host.Plugin(again.plugin)
		if plug == nil {
			continue
		}
		told, err := look.resend(ctx, plug, again.site, again.by, now)
		if err != nil {
			f.Log.ErrorContext(ctx, "plugins: send the pages again", "plugin", again.plugin, "site", again.site,
				"err", err)
			continue
		}
		f.Log.InfoContext(ctx, "the pages sent again to a channel", "plugin", again.plugin, "site", again.site,
			"pages", told, "by", again.by)
	}
	return
}

// next is the first time after now at which a page that a plugin follows goes off the net; zero when none does.
func (f *Follower) next(now time.Time) time.Time {
	var next time.Time
	for _, heard := range f.heard {
		if heard.next.After(now) {
			next = earliest(next, heard.next)
		}
	}
	return next
}

// round is one look at the release that is live, for every plugin: what it changed against each release a plugin
// heard of last, and its sites, each found once.
type round struct {
	follower   *Follower
	activation *publish.Activation
	diffs      map[string]*publish.Diff // by the release compared against
	sites      *site.Registry
	releases   map[string]*publish.ReleaseDriver // the releases read, by ID
	versions   map[string]map[string][]string    // by the release compared against: site → tags (see versionTags)
}

// tell gives plug the events of the release that is live against the one it heard of last, and of the pages that went
// off the net since it looked, and notes that it heard of them. next is the next time at which a page it follows goes
// off the net (zero: none does).
func (r *round) tell(ctx context.Context, plug *Plugin, now time.Time) (next time.Time, err error) {
	live := cursor{Release: r.activation.ReleaseID, At: r.activation.At, Seen: now}
	heard, ok, err := plug.queue.cursor(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if !ok { // one new hears of nothing that went live before it
		if _, next, err = r.tellPages(ctx, plug, nil, live); err != nil {
			return time.Time{}, err
		}
		return next, plug.queue.setCursor(ctx, live)
	}
	if heard.Release == live.Release { // the same release: the pages that went off the net since
		told, next, err := r.tellPages(ctx, plug, &heard, live)
		if err != nil || told == 0 {
			return next, err
		}
		return next, plug.queue.setCursor(ctx, live)
	}
	if heard.Release == "" {
		heard.Release = publish.Nothing
	}
	if err := r.tellRelease(ctx, plug, heard.Release, live); err != nil {
		return time.Time{}, err
	}
	if _, next, err = r.tellPages(ctx, plug, &heard, live); err != nil {
		return time.Time{}, err
	}
	return next, plug.queue.setCursor(ctx, live)
}

// tellRelease gives plug the event of the release that went live, if it asks for it: what changed on its sites.
func (r *round) tellRelease(ctx context.Context, plug *Plugin, base string, live cursor) error {
	if !plug.Wants(plugin.EventReleaseLive) {
		return nil
	}
	diff, err := r.diff(ctx, base)
	if err != nil {
		return err
	}
	sites, err := r.liveSites(ctx)
	if err != nil {
		return err
	}
	versions, err := r.versionTags(ctx, diff, base)
	if err != nil {
		return err
	}
	data := plugin.ReleaseLive{
		Release: live.Release, Previous: diff.Base, At: r.activation.At.UTC(), By: r.activation.By,
		Sites: siteChanges(diff, sites, plug.Name, versions),
	}
	if len(data.Sites) == 0 {
		return nil
	}
	event, err := r.follower.event(plugin.EventReleaseLive, live, "", data)
	if err != nil {
		return err
	}
	plug.Add(ctx, event, r.follower.notBefore(live, r.activation.At))
	r.follower.Log.InfoContext(ctx, "an event for a plugin", "plugin", plug.Name, "type", event.Type,
		"release", live.Release, "sites", len(data.Sites))
	return nil
}

// tellPages gives plug the events of the pages of its sites that were published, changed or withdrawn between what it
// heard of last (heard: a release, Nothing for none, and the moment it looked then) and the release that is live at
// the moment it looks now (live.Seen), as far as it asks for them; heard nil tells it of nothing (a new plugin). told
// is how many events it got, next the first time after now at which a page it follows goes off the net (zero: none
// does).
func (r *round) tellPages(
	ctx context.Context, plug *Plugin, heard *cursor, live cursor,
) (told int, next time.Time, err error) {
	manifest, _ := plug.Manifest()
	subscribed, types, ok := pageSubscriptions(manifest)
	if !ok {
		return 0, time.Time{}, nil
	}
	var sent pageSet // the types a channel takes: it hears of the pages sent to it alone
	if manifest.Channel != nil {
		sent = channelTypes(manifest, types)
	}
	sites, err := r.liveSites(ctx)
	if err != nil {
		return 0, time.Time{}, err
	}
	current, err := r.release(ctx, live.Release)
	if err != nil {
		return 0, time.Time{}, err
	}
	var old *publish.ReleaseDriver
	before := site.Build(nil, false)
	switch {
	case heard == nil:
	case heard.Release == live.Release:
		old, before = current, sites
	default:
		if old, before, err = r.before(ctx, heard.Release); err != nil {
			return 0, time.Time{}, err
		}
	}
	for _, contentSite := range sites.Sites() {
		settings, uses := contentSite.UsesPlugin(plug.Name)
		if !uses {
			continue
		}
		all, err := r.follower.pages.publicPages(ctx, current, contentSite, types)
		if err != nil {
			return 0, time.Time{}, err
		}
		if manifest.Channel != nil {
			all = forChannel(all, plug.Name, sent, live.Seen)
		}
		next = earliest(next, nextOffline(all, live.Seen))
		if heard == nil {
			continue
		}
		was, err := r.wasPages(ctx, old, before.Site(contentSite.Name), plug.Name, types)
		if err != nil {
			return 0, time.Time{}, err
		}
		if manifest.Channel != nil {
			was = forChannel(was, plug.Name, sent, live.Seen)
		}
		for _, change := range pageChanges(onlineAt(was, heard.Seen), onlineAt(all, live.Seen), old, current) {
			if set, asked := subscribed[change.eventType]; !asked || !set.has(change.page.pageType) {
				continue
			}
			when := whenOf(change, all, *heard, live)
			if err := r.tellPage(ctx, plug, change, contentSite, settings, when); err != nil {
				return 0, time.Time{}, err
			}
			told++
		}
	}
	if told > 0 {
		r.follower.Log.InfoContext(ctx, "events of pages for a plugin", "plugin", plug.Name, "release", live.Release,
			"pages", told)
	}
	return told, next, nil
}

// resend gives the channel plug the event of every page of the site sent to it in the release that is live, as
// changed, at now (by: who asked; see Follower.Resend); told is how many.
func (r *round) resend(ctx context.Context, plug *Plugin, siteName, by string, now time.Time) (told int, err error) {
	manifest, ok := plug.Manifest()
	if !ok || manifest.Channel == nil {
		return 0, nil
	}
	subscribed, types, ok := pageSubscriptions(manifest)
	changed, asked := subscribed[plugin.EventPageChanged]
	if !ok || !asked {
		return 0, nil
	}
	sites, err := r.liveSites(ctx)
	if err != nil {
		return 0, err
	}
	contentSite := sites.Site(siteName)
	if contentSite == nil {
		return 0, nil
	}
	settings, uses := contentSite.UsesPlugin(plug.Name)
	if !uses {
		return 0, nil
	}
	current, err := r.release(ctx, r.activation.ReleaseID)
	if err != nil {
		return 0, err
	}
	all, err := r.follower.pages.publicPages(ctx, current, contentSite, types)
	if err != nil {
		return 0, err
	}
	all = onlineAt(forChannel(all, plug.Name, channelTypes(manifest, types), now), now)
	when := cursor{Release: r.activation.ReleaseID, At: now}
	for _, address := range slices.Sorted(maps.Keys(all)) {
		page := all[address]
		if !changed.has(page.pageType) {
			continue
		}
		change := pageChange{eventType: plugin.EventPageChanged, page: page, from: current}
		shown, err := r.follower.Host.pageOf(ctx, change, contentSite, plug.Name)
		if err != nil {
			return told, err
		}
		data := plugin.PageEvent{
			Release: when.Release, At: now.UTC(), By: by, Site: SiteOf(contentSite, settings), Page: shown,
		}
		event, err := r.follower.event(plugin.EventPageChanged, when, contentSite.Name+":"+shown.URL, data)
		if err != nil {
			return told, err
		}
		plug.Add(ctx, event, now)
		told++
	}
	return told, nil
}

// before is the release base with its sites; none where nothing was live, or base is gone (every page counts as
// published then, and a plugin that keeps notes on its pages finds it knows them).
func (r *round) before(ctx context.Context, base string) (*publish.ReleaseDriver, *site.Registry, error) {
	none := site.Build(nil, false)
	if base == publish.Nothing {
		return nil, none, nil
	}
	old, err := r.release(ctx, base)
	if errors.Is(err, publish.ErrReleaseNotFound) {
		return nil, none, nil
	}
	if err != nil {
		return nil, nil, err
	}
	sites, err := site.Load(ctx, old, false)
	if err != nil {
		return nil, nil, err
	}
	return old, sites, nil
}

// wasPages are the public pages of the types of a site as the plugin name heard of them last: in the release old, where
// the site (earlier: as old defines it, nil for none) used the plugin; none else.
func (r *round) wasPages(
	ctx context.Context, old *publish.ReleaseDriver, earlier *site.Site, name string, types pageSet,
) (map[string]livePage, error) {
	if earlier == nil {
		return map[string]livePage{}, nil
	}
	if _, used := earlier.UsesPlugin(name); !used {
		return map[string]livePage{}, nil
	}
	return r.follower.pages.publicPages(ctx, old, earlier, types)
}

// whenOf is when a change of a page happened: as the release that is live went live, or, for a page that went off the
// net at its time while that release was live (all: the pages of its site in it), at that time.
func whenOf(change pageChange, all map[string]livePage, heard, live cursor) cursor {
	page, ok := all[change.page.address]
	if ok && change.eventType == plugin.EventPageWithdrawn && page.offline.After(heard.Seen) &&
		!live.Seen.Before(page.offline) {
		return cursor{Release: live.Release, At: page.offline}
	}
	return live
}

// tellPage gives plug the event of a page, of the release that went live (when.At is the time it went live), or of the
// time at which the page went off the net (when.At is not that time: nobody made it happen, and the live servers
// follow the clock, so the event goes out at once).
func (r *round) tellPage(
	ctx context.Context, plug *Plugin, change pageChange, contentSite *site.Site, settings map[string]string,
	when cursor,
) error {
	page, err := r.follower.Host.pageOf(ctx, change, contentSite, plug.Name)
	if err != nil {
		return err
	}
	data := plugin.PageEvent{
		Release: when.Release, At: r.activation.At.UTC(), By: r.activation.By,
		Site: SiteOf(contentSite, settings), Page: page,
	}
	notBefore := r.follower.notBefore(when, r.activation.At)
	if !when.At.Equal(r.activation.At) {
		data.At, data.By, notBefore = when.At.UTC(), "", time.Now()
	}
	event, err := r.follower.event(change.eventType, when, contentSite.Name+":"+page.URL, data)
	if err != nil {
		return err
	}
	plug.Add(ctx, event, notBefore)
	return nil
}

// notBefore is when the events of the release that went live at may go out: at once where every live server serves it
// already, else after Delay.
func (f *Follower) notBefore(live cursor, at time.Time) time.Time {
	if f.Served != nil && f.Served(live.Release) {
		return time.Now()
	}
	return at.Add(f.Delay)
}

// versionTags are the cache tags of the versions in other languages that diff changed (the release that is live
// against base), by site (see cachetag.Versions): of the originals of the pages and folders that changed, as they were
// and as they are, and of the root when the folders of the languages came or went.
func (r *round) versionTags(ctx context.Context, diff *publish.Diff, base string) (map[string][]string, error) {
	if tags, ok := r.versions[base]; ok {
		return tags, nil
	}
	linking := map[string][]string{} // site → the changed files that can link versions
	for _, change := range diff.Changes {
		siteName, ok := strings.CutPrefix(change.Scope, "site:")
		if ok && (change.Type == "model" || change.Type == "meta") {
			linking[siteName] = append(linking[siteName], change.Path)
		}
	}
	out := map[string][]string{}
	if len(linking) > 0 {
		sites, err := r.liveSites(ctx)
		if err != nil {
			return nil, err
		}
		current, err := r.release(ctx, r.activation.ReleaseID)
		if err != nil {
			return nil, err
		}
		old, before, err := r.before(ctx, base)
		if err != nil {
			return nil, err
		}
		for siteName, changed := range linking {
			now, err := linkedVersions(ctx, current, sites.Site(siteName), changed)
			if err != nil {
				return nil, err
			}
			was, err := linkedVersions(ctx, old, before.Site(siteName), changed)
			if err != nil {
				return nil, err
			}
			if !maps.Equal(now.root, was.root) {
				now.tags[cachetag.Versions(siteName, "/")] = true
			}
			maps.Copy(now.tags, was.tags)
			if len(now.tags) > 0 {
				out[siteName] = slices.Sorted(maps.Keys(now.tags))
			}
		}
	}
	r.versions[base] = out
	return out, nil
}

// versionsOf is what a release links of the versions of a site.
type versionsOf struct {
	tags map[string]bool   // the tags of the versions of the changed files
	root map[string]string // the versions of the root
}

// linkedVersions is what src (nil: nothing) links of the versions of the changed files of a site (nil: none).
func linkedVersions(
	ctx context.Context, src *publish.ReleaseDriver, contentSite *site.Site, changed []string,
) (versionsOf, error) {
	out := versionsOf{tags: map[string]bool{}}
	if src == nil || !contentSite.Multilingual() {
		return out, nil
	}
	index, err := translation.Build(ctx, src, contentSite)
	if err != nil {
		return out, err
	}
	for _, resourcePath := range changed {
		if contentPath, _, ok := translation.ContentPath(contentSite, resourcePath); ok {
			out.tags[cachetag.Versions(contentSite.Name, index.Original(contentPath))] = true
		}
	}
	out.root = index.Versions("/")
	return out, nil
}

// release reads a release, once each round.
func (r *round) release(ctx context.Context, id string) (*publish.ReleaseDriver, error) {
	if driver, ok := r.releases[id]; ok {
		return driver, nil
	}
	driver, err := publish.NewReleaseDriver(ctx, r.follower.Store, id, r.follower.trees)
	if err != nil {
		return nil, err
	}
	r.releases[id] = driver
	return driver, nil
}

// SiteOf is a site as a plugin sees it, with its settings for the plugin.
func SiteOf(contentSite *site.Site, settings map[string]string) plugin.Site {
	out := plugin.Site{
		Name: contentSite.Name, Title: contentSite.Title, BaseURL: contentSite.BaseURL,
		Hosts: slices.Clone(contentSite.Hosts), Tag: cachetag.Site(contentSite.Name), Settings: maps.Clone(settings),
	}
	if out.Settings == nil {
		out.Settings = map[string]string{}
	}
	for lang, address := range contentSite.LanguageHosts {
		if out.LanguageHosts == nil {
			out.LanguageHosts = map[string]plugin.LanguageHost{}
		}
		out.LanguageHosts[lang] = plugin.LanguageHost{BaseURL: address.BaseURL, Hosts: slices.Clone(address.Hosts)}
	}
	return out
}

func (r *round) diff(ctx context.Context, base string) (*publish.Diff, error) {
	if diff, ok := r.diffs[base]; ok {
		return diff, nil
	}
	diff, err := r.follower.Diff(ctx, r.activation.ReleaseID, base)
	if err != nil {
		return nil, err
	}
	r.diffs[base] = diff
	return diff, nil
}

func (r *round) liveSites(ctx context.Context) (*site.Registry, error) {
	if r.sites == nil {
		live, err := r.release(ctx, r.activation.ReleaseID)
		if err != nil {
			return nil, err
		}
		if r.sites, err = site.Load(ctx, live, false); err != nil {
			return nil, err
		}
	}
	return r.sites, nil
}

// nothingLive notes for every plugin that never looked that nothing was live: the first release that goes live is
// news to it from top to bottom.
func (f *Follower) nothingLive(ctx context.Context) {
	for _, plug := range f.Host.Plugins() {
		if _, ok := plug.Manifest(); !ok {
			continue
		}
		if _, ok := f.heard[plug.Name]; ok {
			continue
		}
		_, known, err := plug.queue.cursor(ctx)
		if err == nil && !known {
			err = plug.queue.setCursor(ctx, cursor{})
		}
		if err != nil {
			f.Log.ErrorContext(ctx, "plugins: note that nothing is live", "plugin", plug.Name, "err", err)
			continue
		}
		f.heard[plug.Name] = heardOf{}
	}
}

// event builds an event of the release that went live. Its ID is the same however often it is built: a plugin that
// gets it twice can tell.
func (f *Follower) event(eventType string, live cursor, subject string, data any) (plugin.Event, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return plugin.Event{}, err
	}
	source := f.Source
	if source == "" {
		source = "camus"
	}
	id := live.Release + "@" + live.At.UTC().Format("20060102T150405.000Z")
	if subject != "" {
		id += ":" + subject
	}
	return plugin.Event{
		SpecVersion: "1.0", ID: id, Source: source, Type: eventType, Subject: subject, Time: live.At.UTC(),
		DataContentType: "application/json", Data: raw,
	}, nil
}

// changedSite gathers what changed on one site.
type changedSite struct {
	site       *site.Site
	settings   map[string]string
	paths      map[string]bool
	reasons    []string
	everything bool
	tags       map[string]bool // the cache tags to empty
	whole      bool            // the tag of the site instead
}

// all notes that everything of the site counts as changed: what changed cannot be told by paths.
func (c *changedSite) all(reason string) {
	c.everything = true
	if !slices.Contains(c.reasons, reason) {
		c.reasons = append(c.reasons, reason)
	}
}

// wholly notes that all of the site is to be emptied: not even the cache tags tell what changed.
func (c *changedSite) wholly(reason string) {
	c.all(reason)
	c.whole = true
}

// file notes the cache tags of a changed file of the release (see cachetag.Changed).
func (c *changedSite) file(resourcePath string) {
	for _, tag := range cachetag.Changed(resourcePath) {
		c.tags[tag] = true
	}
}

// address notes the cache tags of the responses at an address of the site: of the files that may answer it.
func (c *changedSite) address(address string) {
	c.file(path.Join(c.site.Root, address))
	for _, candidate := range c.site.Candidates(address) {
		c.file(candidate)
	}
	if c.site.Multilingual() { // the versions of a page show what the original may be seen by
		c.tags[cachetag.Versions(c.site.Name, address)] = true
	}
}

// page adds the public path of a page with the folders above it (their overviews), up to the home page.
func (c *changedSite) page(address string) {
	for {
		c.paths[address] = true
		if address == "/" || address == "" {
			return
		}
		address = path.Dir(address)
	}
}

// siteChanges is what diff changed on the sites that use the plugin name, as the plugin hears of it; versions are the
// cache tags of the versions in other languages that changed, by site (see round.versionTags).
func siteChanges(
	diff *publish.Diff, sites *site.Registry, name string, versions map[string][]string,
) []plugin.SiteChanges {
	changed := changedSites{}
	for _, st := range sites.Sites() {
		if settings, ok := st.UsesPlugin(name); ok {
			onSite := &changedSite{site: st, settings: settings, paths: map[string]bool{}, tags: map[string]bool{}}
			for _, tag := range versions[st.Name] {
				onSite.tags[tag] = true
			}
			changed[st.Name] = onSite
		}
	}
	for _, change := range diff.Changes {
		changed.add(change)
	}
	for _, access := range diff.Access {
		if onSite := changed[access.Site]; onSite != nil {
			onSite.access(access)
		}
	}
	if diff.Truncated {
		changed.wholly("more changes than could be listed")
	}
	var out []plugin.SiteChanges
	for _, siteName := range slices.Sorted(maps.Keys(changed)) {
		if told, ok := changed[siteName].told(); ok {
			out = append(out, told)
		}
	}
	return out
}

// changedSites are the sites that use a plugin, by name, with what changed on them.
type changedSites map[string]*changedSite

// add adds a change to the sites it changes: those of its site, of the library, a theme or an extension.
func (c changedSites) add(change publish.Change) {
	scope, label, _ := strings.Cut(change.Scope, ":")
	switch scope {
	case "site":
		if onSite := c[label]; onSite != nil {
			onSite.add(change)
		}
	case "library":
		if rest, ok := strings.CutPrefix(change.Path, site.LibraryDir+"/"); ok {
			for _, onSite := range c {
				onSite.library(change, rest)
			}
		}
	case "theme":
		c.wholly("the theme " + label)
	case "extension":
		c.wholly("the extension " + label)
	}
}

// wholly notes that all of every site is to be emptied.
func (c changedSites) wholly(reason string) {
	for _, onSite := range c {
		onSite.wholly(reason)
	}
}

// library adds a change of a file of the library (rest: its path in the library).
func (c *changedSite) library(change publish.Change, rest string) {
	c.file(change.Path)
	if change.Type == "meta" {
		c.all("the metadata of a file of the library")
	} else {
		c.paths[site.LibraryPath+"/"+rest] = true
	}
}

// access adds a page or file that other people may see than before.
func (c *changedSite) access(change publish.AccessChange) {
	c.paths[change.Path] = true
	c.address(change.Path)
	if change.From != "" {
		c.paths[change.From] = true
		c.address(change.From)
	}
}

// add adds a change of the site: a page with the folders above it, a file, or what many pages show.
func (c *changedSite) add(change publish.Change) {
	relative, _ := c.site.Rel(change.Path)
	if change.Type == "site" {
		c.wholly("the definition of the site")
		return
	}
	c.file(change.Path)
	switch change.Type {
	case "model":
		if change.URL != "" {
			c.page(change.URL)
		} else {
			c.all("the shared part " + relative)
		}
	case "meta":
		// <folder>/<MetaDir>/<file>.yaml holds the metadata of <folder>/<file>
		described := path.Join(path.Dir(path.Dir(relative)), strings.TrimSuffix(path.Base(relative), ".yaml"))
		c.all("the metadata of " + described)
	default:
		if relative != "" {
			c.paths[relative] = true
		}
	}
}

// told is what the plugin hears of the site; ok is false when nothing changed there.
func (c *changedSite) told() (plugin.SiteChanges, bool) {
	if !c.everything && len(c.paths) == 0 {
		return plugin.SiteChanges{}, false
	}
	if len(c.paths) > maxPaths {
		c.all("more changes than could be listed")
	}
	out := plugin.SiteChanges{Site: SiteOf(c.site, c.settings), Everything: c.everything, Reasons: c.reasons}
	if !c.everything {
		out.Paths = slices.Sorted(maps.Keys(c.paths))
	}
	c.tags[cachetag.Every(c.site.Name)] = true // the responses that read too much to name it
	if c.whole || len(c.tags) > maxTags {
		out.Tags = []string{out.Tag}
	} else {
		out.Tags = slices.Sorted(maps.Keys(c.tags))
	}
	return out, true
}
