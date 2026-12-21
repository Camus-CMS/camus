package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// The HTML of the pages of a release (see render/html.go): each page of a site that a visitor who has not signed in may
// see, as the live server sends it to them, in each state it takes until the end of a horizon. A publish renders it
// before the release is written, as it makes the image variants and reads the search (see prepare.go), and keeps it in
// a tree of its own (Release.HTML), of ordinary blobs and trees in the same store. The live servers deliver it from
// there (see pipeline.Render), and the audit server shows the version that held at a time: what visitors got is part
// of the release, its hash under the release like that of every file.
//
// The tree holds, per site and page, the versions of each page of its lists at
// /<site>/<resource path>/<page of the list>/<from>~<until>, in UTC, as in
// /blog/sites/blog/events/index.yaml/1/20261106T101500Z~20261124T190000Z (no until: for good), and what their renders
// read, for the cache tags of their responses (see package cachetag), at /<site>/<resource path>/reads. The pages
// whose versions end before the end of the horizon are named at /<site>/timed.
//
// The versions reach until Release.HTMLUntil. A site whose pages, theme and library are those of the release before,
// rendered alike (Release.HTMLProfile), keeps its subtree from there: only its pages named in timed are rendered again,
// from where the release before ended to the new end, and lose the versions that ended. The others are rendered anew.

// renewal is how often the editorial server looks whether the HTML of the live release is to be renewed (see
// RenewHTML).
const renewal = time.Hour

// RenewHTML makes a release of the live content whose HTML reaches a full horizon again, once less than a quarter of it
// is left, or where the live release keeps none (it was made before): a release of that content, built on it, whose
// preparation renders only what is missing (KindHTML) and which goes live once prepared. It needs no approval, since
// what goes live is live already. It returns nil where none is due: nothing is live, or a preparation is on its way,
// which renews the HTML anyway. The editorial server asks every hour (see runSchedule).
func (p *Publisher) RenewHTML(ctx context.Context) (*Release, error) {
	if p.HTML == nil {
		return nil, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.queue.mu.Lock()
	busy := len(p.queue.jobs) > 0
	p.queue.mu.Unlock()
	if busy {
		return nil, nil
	}
	base, err := p.head(ctx)
	if err != nil || base == nil {
		return nil, err
	}
	if left := base.HTMLUntil.Sub(p.now()); !base.HTMLUntil.IsZero() && left > p.htmlHorizon()/4 {
		return nil, nil
	}
	const by, message = "camus", "the HTML of the pages renewed"
	release := newRelease(Options{Author: by, Message: message}, base.Root, base.Files, nil, base)
	preparation := &Preparation{
		Kind: KindHTML, Release: *release, Activate: true, Activation: Activation{By: by, Reason: message},
	}
	return release, p.enqueue(ctx, preparation)
}

// renewHTMLDue renews the HTML of the live release where it is due (see RenewHTML), once an hour at most.
func (p *Publisher) renewHTMLDue(ctx context.Context) {
	if p.HTML == nil || p.now().Before(p.renewAt) {
		return
	}
	p.renewAt = p.now().Add(renewal)
	if release, err := p.RenewHTML(ctx); err != nil && ctx.Err() == nil {
		slog.Error("renewing the HTML of the live release", "err", err)
	} else if release != nil {
		slog.Info("the HTML of the live release is renewed", "release", release.ID)
	}
}

// htmlHorizon is how far the HTML of a release reaches.
func (p *Publisher) htmlHorizon() time.Duration {
	if p.HTMLHorizon <= 0 {
		return DefaultHTMLHorizon
	}
	return p.HTMLHorizon
}

// HTMLPages renders the HTML of the pages of a site as visitors who have not signed in get it from the live servers
// (see render.Renderer.SiteHTML).
type HTMLPages interface {
	SiteHTML(
		ctx context.Context, src resource.Driver, contentSite *site.Site,
		use func(full, version string, spec media.Spec),
	) (SiteHTML, error)
	// HTMLProfile names how the pages are rendered: the version of Camus and the settings the HTML depends on. Where
	// the release before was rendered with another, every site is rendered again.
	HTMLProfile() string
}

// SiteHTML renders the HTML of the pages of a site (see render.SiteHTML).
type SiteHTML interface {
	Pages(page func(resourcePath string) bool) error
	Page(resourcePath string, from, until time.Time) (*render.HTMLPage, error)
	// Covered says whether the renders of Page named every image variant the page shows to anyone: the variants of
	// the release need not render it again (see makeVariants).
	Covered(resourcePath string) bool
}

// DefaultHTMLHorizon is how far the HTML of a release reaches without Publisher.HTMLHorizon: a year.
const DefaultHTMLHorizon = 365 * 24 * time.Hour

// The names the tree of the HTML gives to what is not a version (see the top of this file).
const (
	htmlReads = "reads"
	htmlTimed = "timed"
)

// htmlPagePath is where the tree of the HTML keeps the page at resourcePath of the site siteName.
func htmlPagePath(siteName, resourcePath string) string {
	return path.Join("/", siteName, resourcePath)
}

// readOnce is a store that keeps the blobs read of it in memory, up to readOnceBytes, for the renders of the HTML of a
// release: they read the same files for each state of each page.
type readOnce struct {
	Store
	mu    sync.Mutex
	blobs map[string][]byte
	size  int
}

// readOnceBytes is how much readOnce keeps, and readOnceBlob the largest blob it keeps.
const (
	readOnceBytes = 64 << 20
	readOnceBlob  = 1 << 20
)

func (s *readOnce) GetBlob(ctx context.Context, hash string) ([]byte, error) {
	s.mu.Lock()
	data, ok := s.blobs[hash]
	s.mu.Unlock()
	if ok {
		return data, nil
	}
	data, err := s.Store.GetBlob(ctx, hash)
	if err == nil && len(data) <= readOnceBlob {
		s.mu.Lock()
		if s.size+len(data) <= readOnceBytes {
			s.blobs[hash] = data
			s.size += len(data)
		}
		s.mu.Unlock()
	}
	return data, err
}

// usedVariant is an image variant that a render of the HTML showed.
type usedVariant struct {
	full, version string
	spec          media.Spec
}

// htmlRun is the making of the HTML of one release: where its versions start and end, and what it wrote.
type htmlRun struct {
	p           *Publisher
	from, until time.Time
	before      *ReleaseDriver // the HTML of the release built on, where it can be taken over; nil: none
	// beforeUntil is where the versions of before end (Release.HTMLUntil).
	beforeUntil time.Time
	mu          sync.Mutex // guards what follows: the pages of a site are rendered at the same time
	rendered    int
	progress    func(Progress)
	used        map[string][]usedVariant // site → the variants the renders of this run showed
	// covered is, by site, which of its pages the renders of this run covered (see SiteHTML.Covered)
	covered   map[string]func(resourcePath string) bool
	changing  []string // the pages not kept, as they change too often
	byPlugins []string // the pages not kept, as they show what a plugin answers
}

// htmlShown is what the renders of the HTML of a release showed, for its image variants (see makeVariants): the
// variants, by site, and the pages whose variants they named all, by site.
type htmlShown struct {
	used    map[string][]usedVariant
	covered map[string]func(resourcePath string) bool
}

// makeHTML makes the tree of the HTML of the pages of the release (see the top of this file) and sets its HTML,
// HTMLProfile and HTMLUntil, building on base (nil: on nothing); progress hears how many pages were rendered. It
// returns what the renders showed, which the image variants of the release take along (see makeVariants). Without
// HTML pages the release keeps none.
func (p *Publisher) makeHTML(
	ctx context.Context, release, base *Release, progress func(Progress),
) (htmlShown, error) {
	if p.HTML == nil {
		return htmlShown{}, nil
	}
	profile := p.HTML.HTMLProfile()
	cache := NewTreeCache(0)
	candidate := newReleaseDriver(&readOnce{Store: p.Store, blobs: map[string][]byte{}}, release, cache)
	sites, err := site.Load(ctx, candidate, false)
	if err != nil {
		return htmlShown{}, err
	}
	from := p.now().Truncate(time.Second)
	run := &htmlRun{
		p: p, from: from, until: from.Add(p.htmlHorizon()), progress: progress, used: map[string][]usedVariant{},
		covered: map[string]func(resourcePath string) bool{},
	}
	affected := func(*site.Site) bool { return true }
	if base != nil && base.HTML != "" && base.HTMLProfile == profile {
		if affected, err = p.affectedSites(ctx, newReleaseDriver(p.Store, base, cache), candidate, sites); err != nil {
			return htmlShown{}, err
		}
		run.before = &ReleaseDriver{store: p.Store, cache: cache, root: base.HTML}
		run.beforeUntil = base.HTMLUntil
	}
	files, kept := map[string]string{}, map[string]TreeEntry{}
	for _, contentSite := range sites.Sites() {
		if contentSite.Disabled { // the live servers show it to nobody
			continue
		}
		use := func(full, version string, spec media.Spec) {
			run.mu.Lock()
			defer run.mu.Unlock()
			run.used[contentSite.Name] = append(run.used[contentSite.Name], usedVariant{full, version, spec})
		}
		html, err := p.HTML.SiteHTML(ctx, candidate, contentSite, use)
		if err != nil {
			return htmlShown{}, fmt.Errorf("site %s: %w", contentSite.Name, err)
		}
		if run.before != nil && !affected(contentSite) {
			entry, ok, err := run.carry(ctx, html, contentSite)
			if err != nil {
				return htmlShown{}, fmt.Errorf("site %s: %w", contentSite.Name, err)
			}
			if ok {
				kept[contentSite.Name] = entry
			}
			continue
		}
		if err := run.renderSite(ctx, html, contentSite, files); err != nil {
			return htmlShown{}, fmt.Errorf("site %s: %w", contentSite.Name, err)
		}
		run.covered[contentSite.Name] = html.Covered // every page was rendered: what they show is known
	}
	if len(run.changing) > 0 {
		slices.Sort(run.changing)
		slog.Warn("the release keeps no HTML of pages that change too often; the live servers render them for "+
			"every request", "release", release.ID, "pages", len(run.changing),
			"first", run.changing[:min(len(run.changing), 5)])
	}
	if len(run.byPlugins) > 0 {
		slices.Sort(run.byPlugins)
		slog.Info("the release keeps no HTML of pages that show what a plugin answers; the live servers render them "+
			"for every request", "release", release.ID, "pages", len(run.byPlugins),
			"first", run.byPlugins[:min(len(run.byPlugins), 5)])
	}
	root, err := p.writeTree(ctx, files, kept)
	if err != nil {
		return htmlShown{}, err
	}
	release.HTML, release.HTMLProfile, release.HTMLUntil = root, profile, run.until
	return htmlShown{used: run.used, covered: run.covered}, nil
}

// renderSite renders every page of the site, as many at a time as there are processors, and puts its files into
// files.
func (run *htmlRun) renderSite(
	ctx context.Context, html SiteHTML, contentSite *site.Site, files map[string]string,
) error {
	var mu sync.Mutex
	var timed []string
	var failed error
	pages := 0
	work := make(chan string)
	var workers sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		workers.Go(func() {
			for resourcePath := range work {
				pageFiles, ends, err := run.renderPage(ctx, html, resourcePath)
				mu.Lock()
				switch {
				case err != nil && failed == nil:
					failed = err
				case err == nil && pageFiles != nil:
					dir := htmlPagePath(contentSite.Name, resourcePath)
					for at, hash := range pageFiles {
						files[dir+at] = hash
					}
					if ends {
						timed = append(timed, resourcePath)
					}
					pages++
				}
				mu.Unlock()
			}
		})
	}
	err := html.Pages(func(resourcePath string) bool {
		mu.Lock()
		stop := failed != nil
		mu.Unlock()
		if stop {
			return false
		}
		select {
		case work <- resourcePath:
			return true
		case <-ctx.Done():
			return false
		}
	})
	close(work)
	workers.Wait()
	if failed != nil {
		return failed
	}
	if err != nil {
		return err
	}
	if pages > 0 {
		hash, err := run.putTimed(ctx, timed)
		if err != nil {
			return err
		}
		files[path.Join("/", contentSite.Name, htmlTimed)] = hash
	}
	return nil
}

// renderPage renders a page of a site from the start of the run and stores it: the files of its tree (see put), nil
// where the release keeps none of it.
func (run *htmlRun) renderPage(
	ctx context.Context, html SiteHTML, resourcePath string,
) (map[string]string, bool, error) {
	page, err := run.page(html, resourcePath, run.from)
	if err != nil || page == nil {
		return nil, false, err
	}
	return run.put(ctx, page.Versions, page.Reads)
}

// page renders a page from from until the end of the run; nil where the release keeps none of it. A page that changes
// too often, or shows what a plugin answers, is noted, and none. Pages may be rendered at the same time.
func (run *htmlRun) page(html SiteHTML, resourcePath string, from time.Time) (*render.HTMLPage, error) {
	page, err := html.Page(resourcePath, from, run.until)
	run.mu.Lock()
	defer run.mu.Unlock()
	run.rendered++
	run.progress(Progress{Phase: PhaseHTML, Done: run.rendered})
	switch {
	case errors.Is(err, render.ErrChanging):
		run.changing = append(run.changing, resourcePath)
		return nil, nil
	case errors.Is(err, render.ErrCallsPlugins):
		run.byPlugins = append(run.byPlugins, resourcePath)
		return nil, nil
	}
	return page, err
}

// keptVersion is a version of a page as the tree of the HTML keeps it: its blob.
type keptVersion struct {
	page        int
	from, until time.Time
	hash        string
}

// put stores the versions of a page and what their renders read, and returns where the tree of the page keeps them
// (path below the page → blob), and whether a page of its lists ends before the end of the run.
func (run *htmlRun) put(
	ctx context.Context, versions []render.HTMLVersion, reads *cachetag.Reads,
) (map[string]string, bool, error) {
	kept := make([]keptVersion, 0, len(versions))
	for _, version := range versions {
		hash, err := run.p.Store.PutBlob(ctx, version.Body)
		if err != nil {
			return nil, false, err
		}
		kept = append(kept, keptVersion{page: version.Page, from: version.From, until: version.Until, hash: hash})
	}
	return run.files(ctx, kept, reads)
}

// files stores what the renders of a page read and returns the files of its tree for its versions (see put).
func (run *htmlRun) files(
	ctx context.Context, versions []keptVersion, reads *cachetag.Reads,
) (map[string]string, bool, error) {
	data, err := json.Marshal(reads)
	if err != nil {
		return nil, false, err
	}
	readsHash, err := run.p.Store.PutBlob(ctx, data)
	if err != nil {
		return nil, false, err
	}
	files := map[string]string{"/" + htmlReads: readsHash}
	last := map[int]keptVersion{}
	for _, version := range versions {
		name := (&render.HTMLVersion{From: version.from, Until: version.until}).Name()
		files["/"+strconv.Itoa(version.page)+"/"+name] = version.hash
		if version.from.After(last[version.page].from) || last[version.page].hash == "" {
			last[version.page] = version
		}
	}
	ends := false
	for _, version := range last {
		ends = ends || !version.until.IsZero()
	}
	return files, ends, nil
}

// putTimed stores the list of the pages of a site whose versions end before the end of the run.
func (run *htmlRun) putTimed(ctx context.Context, timed []string) (string, error) {
	slices.Sort(timed)
	data, err := json.Marshal(append([]string{}, timed...))
	if err != nil {
		return "", err
	}
	return run.p.Store.PutBlob(ctx, data)
}

// carry takes over the subtree of a site of the release before: as it is where none of its pages ends before the end of
// the run, else with those pages rendered from where the release before ended. ok false: nothing is kept of the site.
func (run *htmlRun) carry(ctx context.Context, html SiteHTML, contentSite *site.Site) (TreeEntry, bool, error) {
	top, err := run.before.dirTree(ctx, "/")
	if err != nil {
		return TreeEntry{}, false, err
	}
	entry, ok := top.find(contentSite.Name, true)
	if !ok { // none of its pages was kept, nor is now: they are the same
		return TreeEntry{}, false, nil
	}
	siteDir := "/" + contentSite.Name
	timed, err := run.timed(ctx, siteDir)
	start := run.beforeUntil
	if start.Before(run.from) {
		start = run.from
	}
	if err != nil || len(timed) == 0 || !start.Before(run.until) {
		return entry, true, err
	}
	edit := treeEdit{clear: map[string]bool{}, files: map[string]string{}}
	var still []string
	for _, resourcePath := range timed {
		dir := htmlPagePath(contentSite.Name, resourcePath)
		edit.clear[strings.TrimPrefix(dir, siteDir)] = true
		pageFiles, ends, err := run.extend(ctx, html, dir, resourcePath, start)
		if err != nil {
			return TreeEntry{}, false, err
		}
		for at, hash := range pageFiles {
			edit.files[strings.TrimPrefix(dir, siteDir)+at] = hash
		}
		if ends {
			still = append(still, resourcePath)
		}
	}
	if edit.files["/"+htmlTimed], err = run.putTimed(ctx, still); err != nil {
		return TreeEntry{}, false, err
	}
	edited, ok, err := run.p.editTree(ctx, run.before, entry.Hash, edit)
	edited.Name = contentSite.Name
	return edited, ok, err
}

// timed reads the pages of a site of the release before whose versions end (see the top of this file).
func (run *htmlRun) timed(ctx context.Context, siteDir string) ([]string, error) {
	entry, err := run.before.file(ctx, path.Join(siteDir, htmlTimed))
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	data, err := run.p.Store.GetBlob(ctx, entry.Hash)
	if err != nil {
		return nil, err
	}
	var timed []string
	return timed, json.Unmarshal(data, &timed)
}

// extend renders a page of the release before from start until the end of the run and returns the files of its tree
// (see put): the versions of before that have not ended, followed by the new ones.
func (run *htmlRun) extend(
	ctx context.Context, html SiteHTML, dir, resourcePath string, start time.Time,
) (map[string]string, bool, error) {
	carried, reads, err := run.keptVersions(ctx, dir)
	if err != nil {
		return nil, false, err
	}
	page, err := run.page(html, resourcePath, start)
	if err != nil || page == nil {
		return nil, false, err // the page is no longer kept (it changes too often now): its tree goes
	}
	reads.Add(page.Reads)
	var versions []keptVersion
	for _, version := range carried {
		if version.until.IsZero() || version.until.After(run.from) { // the others have ended
			versions = append(versions, version)
		}
	}
	for _, rendered := range page.Versions {
		hash, err := run.p.Store.PutBlob(ctx, rendered.Body)
		if err != nil {
			return nil, false, err
		}
		next := keptVersion{page: rendered.Page, from: rendered.From, until: rendered.Until, hash: hash}
		// the version of before that still held at start goes on where the same one was rendered at start
		if i := slices.IndexFunc(versions, func(v keptVersion) bool {
			return v.page == next.page && v.from.Before(start) && (v.until.IsZero() || v.until.After(start))
		}); i >= 0 && next.from.Equal(start) {
			if versions[i].hash == next.hash {
				versions[i].until = next.until
				continue
			}
			versions[i].until = start
		}
		versions = append(versions, next)
	}
	return run.files(ctx, versions, reads)
}

// keptVersions reads the versions the release before keeps of the page whose tree is at dir, and what their renders
// read.
func (run *htmlRun) keptVersions(ctx context.Context, dir string) ([]keptVersion, *cachetag.Reads, error) {
	tree, err := run.before.dirTree(ctx, dir)
	if err != nil {
		return nil, nil, err
	}
	reads := &cachetag.Reads{}
	var versions []keptVersion
	for _, entry := range tree.Entries {
		if !entry.Dir {
			if entry.Name == htmlReads {
				data, err := run.p.Store.GetBlob(ctx, entry.Hash)
				if err != nil {
					return nil, nil, err
				}
				if err := json.Unmarshal(data, reads); err != nil {
					return nil, nil, err
				}
			}
			continue
		}
		number, err := strconv.Atoi(entry.Name)
		if err != nil {
			continue
		}
		pages, err := run.before.tree(ctx, entry.Hash)
		if err != nil {
			return nil, nil, err
		}
		for _, version := range pages.Entries {
			from, until, err := render.ParseHTMLVersionName(version.Name)
			if err != nil {
				return nil, nil, fmt.Errorf("%s/%s: %w", dir, entry.Name, err)
			}
			versions = append(versions, keptVersion{page: number, from: from, until: until, hash: version.Hash})
		}
	}
	return versions, reads, nil
}

// treeEdit is a change of a tree that a publish takes over from the release before (see editTree): the directories
// whose content goes, and the files it gets (path below the tree → blob).
type treeEdit struct {
	clear map[string]bool
	files map[string]string
}

// touches says whether the edit changes something at or below dir.
func (edit treeEdit) touches(dir string) bool {
	below := func(at string) bool { return at == dir || strings.HasPrefix(at, dir+"/") }
	for at := range edit.clear {
		if below(at) {
			return true
		}
	}
	for at := range edit.files {
		if below(at) {
			return true
		}
	}
	return false
}

// editTree writes the tree hash of the store, as from reads it, with the edit, and returns its entry (without a name);
// ok false where nothing is left of it. Only the directories the edit touches are read and written again.
func (p *Publisher) editTree(
	ctx context.Context, from *ReleaseDriver, hash string, edit treeEdit,
) (TreeEntry, bool, error) {
	return p.editDir(ctx, from, hash, "", edit)
}

func (p *Publisher) editDir(
	ctx context.Context, from *ReleaseDriver, hash, dir string, edit treeEdit,
) (TreeEntry, bool, error) {
	old := &Tree{}
	if hash != "" && !edit.clear[dir] {
		var err error
		if old, err = from.tree(ctx, hash); err != nil {
			return TreeEntry{}, false, err
		}
	}
	tree, count, seen := &Tree{}, 0, map[string]bool{}
	for _, entry := range old.Entries {
		at := dir + "/" + entry.Name
		switch {
		case !entry.Dir:
			if replaced, ok := edit.files[at]; ok {
				entry.Hash, seen[at] = replaced, true
			}
			tree.Entries = append(tree.Entries, entry)
			count++
		case edit.touches(at):
			seen[at] = true
			edited, ok, err := p.editDir(ctx, from, entry.Hash, at, edit)
			if err != nil {
				return TreeEntry{}, false, err
			}
			if ok {
				edited.Name = entry.Name
				tree.Entries = append(tree.Entries, edited)
				count += edited.N
			}
		default:
			tree.Entries = append(tree.Entries, entry)
			count += entry.N
		}
	}
	// what the edit adds that the tree does not hold yet
	added := map[string]bool{}
	for at := range edit.files {
		if rest, ok := strings.CutPrefix(at, dir+"/"); ok {
			name, _, _ := strings.Cut(rest, "/")
			added[name] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(added)) {
		at := dir + "/" + name
		if seen[at] {
			continue
		}
		if blob, ok := edit.files[at]; ok {
			tree.Entries = append(tree.Entries, TreeEntry{Name: name, Hash: blob})
			count++
			continue
		}
		created, ok, err := p.editDir(ctx, from, "", at, edit)
		if err != nil {
			return TreeEntry{}, false, err
		}
		if ok {
			created.Name = name
			tree.Entries = append(tree.Entries, created)
			count += created.N
		}
	}
	if len(tree.Entries) == 0 {
		return TreeEntry{}, false, nil
	}
	written, err := p.Store.PutTree(ctx, tree)
	return TreeEntry{Dir: true, Hash: written, N: count}, err == nil, err
}
