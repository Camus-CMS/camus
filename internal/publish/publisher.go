package publish

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/alarm"
	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// Errors of publishing.
var (
	ErrInvalidPath      = errors.New("invalid publish path")
	ErrUnknownSite      = errors.New("unknown site")
	ErrPathNotFound     = errors.New("path exists neither in the working tree nor in the active release")
	ErrNoBaseRelease    = errors.New("partial publish needs an active release as its base; run a full publish first")
	ErrNothingToPublish = errors.New("nothing to publish: the selection is identical to the active release")
	ErrBeingPrepared    = errors.New("nothing to publish: a release that is being prepared takes it live already")
	ErrConflict         = errors.New("the active release changed during publishing; please retry")
)

// Publisher makes releases from the working tree and activates them.
type Publisher struct {
	Store Store
	// Alarm lets something outside wake the loop of the scheduled releases (see package alarm); nil: nothing does.
	Alarm *alarm.Clock
	// Sites are the sites of the working tree (the site store as it is now, see site.Watcher); nil: none.
	Sites site.Provider

	// Hasher remembers file hashes of the working tree (comparison and publish do not read unchanged
	// files again). nil = a cache in main memory only.
	Hasher *Hasher
	// Authors tells who wrote the changes of a release that is submitted for approval (see approval.go); nil: nobody
	// can be told, every change counts as one from outside.
	Authors AuthorSource
	// Pages and Variants make the image variants of a release before it is written (see variants.go); without them a
	// release has none, and the live servers convert what is asked for.
	Pages    ImagePages
	Variants *media.Variants
	// Workers make variants besides (see VariantWorkers); nil: the publisher makes them all.
	Workers VariantWorkers
	// Search reads what the search knows of the pages of a release before it is written (see search.go); nil: a
	// release has no search.
	Search SearchPages
	// HTML renders the HTML of the pages of a release before it is written (see html.go), in each state they take
	// until HTMLHorizon after the preparation (0: DefaultHTMLHorizon); nil: a release keeps none, the live servers
	// render every page.
	HTML        HTMLPages
	HTMLHorizon time.Duration
	// Accessibility checks a page for what keeps people with disabilities out, in the sites that require it (see
	// accessibility.go); nil checks only what the media say, the images without a description.
	Accessibility CheckPage
	// Checks asks the plugins that check pages before they go live (see pluginchecks.go); nil: none do.
	Checks PluginChecks
	// Access keeps the indexes of who may see the pages of the sites, which a comparison compares (see Diff.Access);
	// nil builds them for every comparison.
	Access *access.Cache
	// Now returns the time of day (default time.Now): when a request with a time goes live (see schedule.go). Tests
	// fix it.
	Now func() time.Time
	// WentLive hears of every release that a publish, an approval, a time or an emergency made live (not of a
	// rollback, see Activate); nil: nobody. The editorial server brings what a workspace published into the working
	// tree (see FastForward).
	WentLive func(ctx context.Context, release *Release)
	// Activated hears of every release that goes live, a rollback too (see Activate), once it is the active one,
	// while locks of the Publisher are held: it must not wait. nil: nobody. The editorial server tells the live
	// servers (see package livenotify), the plugins and the announcements of the subscriptions.
	Activated func(ctx context.Context, activation Activation)
	// Recorded hears of every event of the log of the approvals once it is written (see approval.go), while locks of
	// the Publisher may be held: it must not wait, nor call the Publisher back. nil: nobody. The editorial server tells
	// the people concerned by e-mail (see admin/notify.go).
	Recorded func(ctx context.Context, event ApprovalEvent)
	// Ahead: the releases of the requests with a time are prepared before it, and the live servers make them live at
	// their time themselves (see upcoming.go). The editorial server sets it where no program seals the activations.
	Ahead bool
	// UpcomingChanged hears whenever the releases prepared ahead change, with the release live now, while locks of the
	// Publisher are held: it must not wait. nil: nobody. The editorial server tells the live servers, which learn
	// their times so.
	UpcomingChanged func(ctx context.Context, live string)
	// Sealer checks the seals of the activations where a program seals them (see Sealer): a release is then built
	// only on what the live servers serve, never on what the release store holds past the seals (see liveRelease).
	// nil: no program seals them, and a release is built on the active one as the store holds it.
	Sealer Sealer

	mu         sync.Mutex // serializes publish, activation and GC within this process
	smu        sync.Mutex // serializes submissions for approval (see Submit)
	amu        sync.Mutex // serializes the changes of the upcoming releases (see upcoming.go), after mu
	hmu        sync.Mutex
	autoHasher *Hasher
	queue      preparationQueue // the releases being prepared (see prepare.go)
	schedule   scheduler        // makes the requests with a time live (see schedule.go)
	background sync.WaitGroup   // the worker of the queue and the schedule (see Stopped)
	changes    changesCache     // the files the releases of requests change (see Changes)
	renewAt    time.Time        // when to look again whether the HTML of the live release is due (see RenewHTML)

	// taken is the activation that was live when a release was last built with a Sealer, and takenRelease the release
	// built on then, as checked (see liveRelease); lmu guards both
	lmu          sync.Mutex
	taken        *Activation
	takenRelease *Release

	// aheadFailed: the requests whose release could not be prepared ahead, with the release it was to go live onto
	// (see prepareAhead); amu is held
	aheadFailed map[string]string
}

// ResetHashes discards the hash cache (see Hasher.Reset).
func (p *Publisher) ResetHashes() { p.hasher().Reset() }

// HashOf returns the SHA-256 (hex) of a file of the working tree, as a release would store it; a file that did not
// change since it was last hashed is not read again.
func (p *Publisher) HashOf(ctx context.Context, src resource.Driver, resourcePath string) (string, error) {
	return p.hasher().Hash(ctx, src, resourcePath)
}

func (p *Publisher) hasher() *Hasher {
	if p.Hasher != nil {
		return p.Hasher
	}
	p.hmu.Lock()
	defer p.hmu.Unlock()
	if p.autoHasher == nil {
		p.autoHasher = NewHasher("")
	}
	return p.autoHasher
}

// Options say what a publish takes and how it records it.
type Options struct {
	Author   string
	Message  string
	Activate bool
	// Emergency: why the release goes live without an approval beforehand (see EmergencyPublish); empty for every
	// other publish.
	Emergency string

	// Partial publish: sites (names) and/or paths (directories or files in the virtual file system, e.g.
	// "/sites/demo/news"). Both empty (or the path "/") means the complete working tree.
	Sites []string
	Paths []string

	// LiveAt: when the release is to go live, for a request (see BeginSubmit and BeginSchedule); zero: as soon as it
	// may.
	LiveAt time.Time

	// Workspace names the workspace the content comes from (see package workspace; "": the working tree), which the
	// release records. Authors then tells who wrote its changes (the journal of that workspace) instead of
	// Publisher.Authors.
	Workspace string
	Authors   AuthorSource
}

// BrokenLinksError means publish is rejected as long as the state has broken
// references or invalid models.
type BrokenLinksError struct{ Report *linkcheck.Report }

func (e *BrokenLinksError) Error() string { return "publish rejected: " + e.Report.String() }

// ThemeError means publish is rejected if, for a site, the chosen theme
// is missing, does not compile or the settings do not fit the theme.
type ThemeError struct{ Problems []theme.Problem }

func (e *ThemeError) Error() string {
	if len(e.Problems) == 0 {
		return "publish rejected: invalid theme configuration"
	}
	return fmt.Sprintf("publish rejected: theme problem(s): %s: %s", e.Problems[0].Site, e.Problems[0].Message)
}

// SitesError means publish is rejected while the site store of the state to be published has definitions that cannot be
// used (a host of two sites, a second default site, a file that cannot be read …): live would leave those sites out.
type SitesError struct{ Problems []site.Problem }

func (e *SitesError) Error() string {
	if len(e.Problems) == 0 {
		return "publish rejected: invalid site definitions"
	}
	return "publish rejected: " + e.Problems[0].String()
}

// sites returns the sites of the working tree (none without a provider).
func (p *Publisher) sites() *site.Registry {
	if p.Sites == nil {
		return site.Build(nil, false)
	}
	return p.Sites.Registry()
}

// checkSites refuses a state whose site store has problems.
func checkSites(ctx context.Context, driver resource.Driver) error {
	sites, err := site.Load(ctx, driver, false)
	if err != nil {
		return err
	}
	if problems := sites.Problems(); len(problems) > 0 {
		return &SitesError{Problems: problems}
	}
	return nil
}

func skipPath(resourcePath string) bool {
	for _, segment := range strings.Split(resourcePath, "/") {
		if strings.HasPrefix(segment, ".") {
			return true
		}
	}
	return false
}

// selection translates sites/paths into a cleaned list of paths without overlaps; nil means "everything". A site is its
// root and its definition in the site store (see withDefinitions). A site deleted from the working tree is found in the
// active release, so its deletion can be published like any other change of the site.
func (p *Publisher) selection(ctx context.Context, options Options) ([]string, error) {
	var sel []string
	var live *site.Registry
	for _, name := range options.Sites {
		contentSite := p.sites().Site(name)
		if contentSite == nil {
			if live == nil {
				live = p.activeSites(ctx)
			}
			contentSite = live.Site(name)
		}
		if contentSite == nil {
			return nil, fmt.Errorf("%w: %q", ErrUnknownSite, name)
		}
		sel = append(sel, contentSite.Root, site.DefinitionPath(name))
	}
	for _, raw := range options.Paths {
		cp, err := resource.Clean(raw)
		if err != nil || skipPath(cp) {
			return nil, fmt.Errorf("%w: %q", ErrInvalidPath, raw)
		}
		sel = append(sel, cp)
	}
	sort.Strings(sel)
	var out []string
	for _, x := range sel {
		if x == "/" {
			return nil, nil
		}
		covered := false
		for _, y := range out { // descendants of an already chosen path are redundant
			if x == y || strings.HasPrefix(x, y+"/") {
				covered = true
			}
		}
		if !covered {
			out = append(out, x)
		}
	}
	return out, nil
}

// Publish freezes the working tree (completely or partly) as a new release and returns once it is prepared, and live
// if options.Activate says so (see Begin, Wait).
func (p *Publisher) Publish(ctx context.Context, src resource.Driver, options Options) (*Release, error) {
	release, err := p.Begin(ctx, src, options)
	if err != nil || options.Emergency != "" {
		return release, err
	}
	return p.Wait(ctx, release.ID)
}

// Begin starts a publish: it checks the working tree and takes its content as the release (an error says what stands
// in the way), and leaves the image variants of the release to be made in the background (see prepare.go). It returns
// the release, which is written once its variants are, and goes live then if options.Activate says so; Wait waits for
// that. An emergency (options.Emergency) does not wait: its release is built on the active one, takes over its
// variants and goes live at once; what it lacks, the live servers convert.
//
// Full publish: the entire state of src is read. Memory use: at most one file at a time plus the entries of the
// directory being processed. A preliminary link check (reads models only) prevents that something is written for a
// rejected publish.
//
// Partial publish (Options.Sites/Paths; requires a release to build on, otherwise ErrNoBaseRelease): the new release
// is the one before it (see head) in which the chosen paths are replaced by the state of src. If a path is missing in
// src, it is removed from the release. Only the trees along the paths are written anew, everything else is shared. The
// result is checked as a whole (a deleted target that is still referenced rejects the publish). For that the new
// objects have to be written beforehand; on rejection they stay until the next GC.
func (p *Publisher) Begin(ctx context.Context, src resource.Driver, options Options) (_ *Release, err error) {
	ctx, span := tracer.Start(ctx, "publish", trace.WithAttributes(
		attribute.Bool("camus.publish.emergency", options.Emergency != ""),
		attribute.Int("camus.publish.paths", len(options.Paths)),
		attribute.Int("camus.publish.sites", len(options.Sites)),
	))
	defer func() {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		span.End()
	}()
	holds, err := p.holding(ctx, nil)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if options.Emergency != "" {
		return p.publishNow(ctx, src, options, holds)
	}
	release, err := p.snapshot(ctx, src, options, holds)
	if err != nil {
		return nil, err
	}
	reason := "publish: " + options.Message
	if len(release.Paths) > 0 {
		reason = "partial publish (" + strings.Join(release.Paths, ", ") + "): " + options.Message
	}
	preparation := &Preparation{
		Kind: KindPublish, Release: *release, Activate: options.Activate,
		Activation: Activation{By: options.Author, Reason: reason},
	}
	return release, p.enqueue(ctx, preparation)
}

// snapshot takes the content of a release from the working tree, built on the release before it (see head), and
// returns it; nothing goes live and the release is not written yet. What requests with a time hold (holds, see
// holding) keeps the state of the release before it. A release that would take live nothing but what a release being
// prepared takes live already is refused (ErrBeingPrepared): a second click on Publish while the first one is
// prepared. Where the release before it is the live one, the same content may be published anew. p.mu is held.
func (p *Publisher) snapshot(
	ctx context.Context, src resource.Driver, options Options, holds []hold,
) (*Release, error) {
	base, preparing, err := p.headOf(ctx)
	if err != nil {
		return nil, err
	}
	release, err := p.snapshotOn(ctx, src, options, base, holds)
	if preparing && (errors.Is(err, ErrNothingToPublish) || err == nil && release.Root == base.Root) {
		return nil, ErrBeingPrepared
	}
	return release, err
}

// snapshotOn takes the content of a release built on base (nil: on nothing).
func (p *Publisher) snapshotOn(
	ctx context.Context, src resource.Driver, options Options, base *Release, holds []hold,
) (*Release, error) {
	sel, err := p.selection(ctx, options)
	if err != nil {
		return nil, err
	}
	if base == nil {
		holds = nil // nothing is live that they could keep
	}
	if sel == nil {
		return p.publishFull(ctx, src, options, base, holds)
	}
	return p.publishPartial(ctx, src, options, sel, base, holds)
}

// publishNow publishes in an emergency: built on the active release, it goes live at once, with the variants of the
// active release (each of them belongs to the version of its file; those of files that changed are never delivered),
// and with what the search knows of its pages, which is read at once.
// What requests with a time hold stays as it is live (holds). p.mu is held.
func (p *Publisher) publishNow(
	ctx context.Context, src resource.Driver, options Options, holds []hold,
) (*Release, error) {
	// the upcoming releases whose time came are live (see upcoming.go)
	if err := p.confirmDue(ctx, p.now()); err != nil {
		return nil, err
	}
	base, err := p.liveRelease(ctx)
	if err != nil {
		return nil, err
	}
	baseID := ""
	if base != nil {
		baseID = base.ID
	}
	release, err := p.snapshotOn(ctx, src, options, base, holds)
	if err != nil {
		return nil, err
	}
	if base != nil && p.Variants.Enabled() && base.VariantProfile == p.Variants.Profile() {
		release.Variants, release.VariantProfile = base.Variants, base.VariantProfile
	}
	if err := p.makeSearch(ctx, release, base, func(Progress) {}); err != nil { // what is found is what goes live
		return nil, fmt.Errorf("making the search index: %w", err)
	}
	if err := p.Store.PutRelease(ctx, release); err != nil {
		return nil, err
	}
	if current, err := p.baseID(ctx); err != nil {
		return release, err
	} else if current != baseID { // the active release must not have changed in the meantime (a second process)
		return release, ErrConflict
	}
	activation := Activation{
		ReleaseID: release.ID, At: p.now().UTC(), By: options.Author, Reason: "emergency: " + options.Emergency,
		Emergency: true,
	}
	if err := p.stampTimes(ctx, &activation, release); err != nil {
		return release, err
	}
	if err := p.Store.Activate(ctx, activation); err != nil {
		return release, err
	}
	p.dropAhead(ctx)
	p.activated(ctx, activation)
	p.settle(ctx, release, options.Author)
	p.warnStale(ctx, release)
	p.wentLive(ctx, release)
	return release, nil
}

// publishFull creates a release of the whole working tree, but what requests with a time hold (holds), which keeps the
// state of base.
func (p *Publisher) publishFull(
	ctx context.Context, src resource.Driver, options Options, base *Release, holds []hold,
) (*Release, error) {
	_, held, err := apart(nil, holds)
	if err != nil {
		return nil, err
	}
	var before resource.Driver
	if base != nil {
		before = newReleaseDriver(p.Store, base, nil)
	}
	checked := src // what goes live: the working tree, and what is held as it is live
	if len(held) > 0 {
		checked = &overlay{base: before, src: src, all: true, held: held}
	}
	if err := p.validateSelection(ctx, checked, before); err != nil {
		return nil, err
	}
	linkIndex := linkcheck.NewIndex(p.sites())
	if len(held) > 0 {
		linkIndex = nil // it would see what is held as it is in the working tree; checked has been checked
	}
	p.hasher().BeginScan()
	baseRoot := ""
	if base != nil {
		baseRoot = base.Root
	}
	root, files, err := p.snapshotDir(ctx, src, "/", linkIndex, baseRoot)
	if err != nil {
		return nil, fmt.Errorf("read working tree: %w", err)
	}
	p.hasher().EndScan()
	if linkIndex != nil {
		if rep := linkIndex.Report(); !rep.OK() {
			return nil, &BrokenLinksError{Report: rep}
		}
	}
	if len(held) > 0 {
		if root, err = p.layEntries(ctx, root, base.Root, held); err != nil {
			return nil, err
		}
		tree, err := p.Store.GetTree(ctx, root)
		if err != nil {
			return nil, err
		}
		files = tree.Files()
	}
	return newRelease(options, root, files, nil, base), nil
}

// publishPartial creates a release that is the release base with the selected paths (sel, already cleaned and free of
// overlaps) replaced by their state in src. Only the trees along the selected paths are written anew, everything else
// is shared with the base. The new state is validated as a whole before it is activated, because a deleted target that
// is still referenced would otherwise break pages outside the selection.
//
// What requests with a time hold (holds) keeps the state of the base; a selection that lies in it entirely is refused
// (HeldError).
func (p *Publisher) publishPartial(
	ctx context.Context,
	src resource.Driver,
	options Options,
	sel []string,
	baseRelease *Release,
	holds []hold,
) (*Release, error) {
	if baseRelease == nil {
		// Without a base the release would consist of the selection only; once activated the site would be practically
		// empty.
		return nil, ErrNoBaseRelease
	}
	baseRoot := baseRelease.Root
	base := newReleaseDriver(p.Store, &Release{Root: baseRoot}, nil)
	sel, err := p.withMetadata(ctx, sel, src, base)
	if err != nil {
		return nil, err
	}
	if sel, err = withDefinitions(ctx, sel, src, base); err != nil {
		return nil, err
	}
	sel, held, err := apart(sel, holds)
	if err != nil {
		return nil, err
	}

	if err := checkPaths(ctx, src, base, sel); err != nil {
		return nil, err
	}
	// Check beforehand without writing anything: active release + chosen paths from the working tree.
	if err := p.validateSelection(ctx, &overlay{base: base, src: src, sel: sel, held: held}, base); err != nil {
		return nil, err
	}

	root := baseRoot
	for _, sp := range sel {
		e, _, err := p.stage(ctx, src, base, sp)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", sp, err)
		}
		comps := strings.Split(strings.Trim(sp, "/"), "/")
		if root, _, err = p.applyEdit(ctx, root, comps, e, true); err != nil {
			return nil, err
		}
	}
	if root, err = p.layEntries(ctx, root, baseRoot, held); err != nil {
		return nil, err
	}
	if root == baseRoot {
		return nil, ErrNothingToPublish
	}

	// The result (base + changes) has to be consistent as a whole.
	cand := newReleaseDriver(p.Store, &Release{ID: "candidate", Root: root}, nil)
	if err := checkSites(ctx, cand); err != nil {
		return nil, err
	}
	rep, err := linkcheck.Check(ctx, cand, p.sites())
	if err != nil {
		return nil, err
	}
	if !rep.OK() {
		return nil, &BrokenLinksError{Report: rep}
	}
	if probs, err := theme.Check(ctx, cand, p.sites()); err != nil {
		return nil, err
	} else if len(probs) > 0 {
		return nil, &ThemeError{Problems: probs}
	}
	t, err := p.Store.GetTree(ctx, root)
	if err != nil {
		return nil, err
	}
	return newRelease(options, root, t.Files(), sel, baseRelease), nil
}

// withMetadata adds to a selection the metadata of the files in it (see model.MetaFileOf), wherever they exist (in the
// working tree, or only in the base when they were deleted): a file is published together with its metadata, and its
// deletion takes them along. A selected folder holds the metadata of everything in it anyway.
func (p *Publisher) withMetadata(ctx context.Context, sel []string, src, base resource.Driver) ([]string, error) {
	out := append([]string{}, sel...)
	chosen := map[string]bool{}
	for _, sp := range sel {
		chosen[sp] = true
	}
	for _, sp := range sel {
		if model.IsModelFile(sp) || model.IsMetaFile(sp) || p.sites().ForResource(sp) == nil {
			continue
		}
		companion := model.MetaFileOf(sp)
		if chosen[companion] {
			continue
		}
		inSrc, err := src.Exists(ctx, companion)
		if err != nil {
			return nil, err
		}
		inBase, err := base.Exists(ctx, companion)
		if err != nil {
			return nil, err
		}
		if inSrc || inBase {
			chosen[companion] = true
			out = append(out, companion)
		}
	}
	sort.Strings(out)
	return out, nil
}

// withDefinitions keeps in a selection only those definitions of sites (added by selection for a chosen site) that
// exist, in the working tree or, for a deleted site, in the base: a site whose definition lies elsewhere (or nowhere)
// is published with its content alone.
func withDefinitions(ctx context.Context, sel []string, src, base resource.Driver) ([]string, error) {
	out := sel[:0:0]
	for _, sp := range sel {
		if site.NameOf(sp) != "" {
			inSrc, err := src.Exists(ctx, sp)
			if err != nil {
				return nil, err
			}
			inBase, err := base.Exists(ctx, sp)
			if err != nil {
				return nil, err
			}
			if !inSrc && !inBase {
				continue
			}
		}
		out = append(out, sp)
	}
	return out, nil
}

// activeSites returns the sites of the active release (none if nothing is live).
func (p *Publisher) activeSites(ctx context.Context) *site.Registry {
	if live, err := p.ActiveDriver(ctx); err == nil && live != nil {
		if sites, err := site.Load(ctx, live, false); err == nil {
			return sites
		}
	}
	return site.Build(nil, false)
}

// ActiveDriver reads the active release; nil if nothing is live.
func (p *Publisher) ActiveDriver(ctx context.Context) (resource.Driver, error) {
	id, root, err := p.releaseRoot(ctx, "")
	if err != nil || id == "" {
		return nil, err
	}
	return newReleaseDriver(p.Store, &Release{ID: id, Root: root}, nil), nil
}

// newRelease is the release of a snapshot with the root tree root, built on base (nil: on nothing); paths are those of
// a partial publish.
func newRelease(options Options, root string, files int, paths []string, base *Release) *Release {
	now := time.Now().UTC()
	release := &Release{
		ID: newID(now, root), CreatedAt: now, Author: options.Author, Message: options.Message,
		Root: root, Files: files, Paths: paths, Workspace: options.Workspace,
	}
	if base != nil {
		release.Parent = base.ID
	}
	return release
}

// checkPaths refuses a chosen path that lies neither in the working tree (src) nor in the release it is laid onto
// (base).
func checkPaths(ctx context.Context, src, base resource.Driver, sel []string) error {
	for _, sp := range sel {
		inSrc, err := exists(ctx, src, sp)
		if err != nil {
			return fmt.Errorf("read %s: %w", sp, err)
		}
		if inBase, err := exists(ctx, base, sp); err != nil {
			return err
		} else if !inSrc && !inBase {
			return fmt.Errorf("%w: %s", ErrPathNotFound, sp)
		}
	}
	return nil
}

func exists(ctx context.Context, driver resource.Driver, resourcePath string) (bool, error) {
	if ok, err := driver.Exists(ctx, resourcePath); err != nil || ok {
		return ok, err
	}
	if _, err := driver.List(ctx, resourcePath); err == nil {
		return true, nil
	} else if !errors.Is(err, resource.ErrNotFound) {
		return false, err
	}
	return false, nil
}

// edit describes what is to happen at one path in the tree.
type edit struct {
	file     string // blob hash: set a file
	dir      string // tree hash: set a directory
	dirFiles int
	// everything empty: remove the path
}

// stage stores the state of sp from the working area in the store, beside the release base it is laid onto. inSrc is
// false if the path does not exist there (→ deletion).
func (p *Publisher) stage(
	ctx context.Context, src resource.Driver, base *ReleaseDriver, sp string,
) (e edit, inSrc bool, err error) {
	if ok, err := src.Exists(ctx, sp); err != nil {
		return edit{}, false, err
	} else if ok {
		hash, err := p.putBlobStream(ctx, src, sp)
		return edit{file: hash}, true, err
	}
	if _, err := src.List(ctx, sp); err != nil {
		if errors.Is(err, resource.ErrNotFound) {
			return edit{}, false, nil
		}
		return edit{}, false, err
	}
	known, _ := base.DirVersion(ctx, sp) // "" where the base has no such directory
	hash, files, err := p.snapshotDir(ctx, src, sp, nil, known)
	if err != nil {
		return edit{}, false, err
	}
	if files == 0 { // the directory exists but contains no files
		return edit{}, true, nil
	}
	return edit{dir: hash, dirFiles: files}, true, nil
}

// applyEdit replaces (or removes) comps below treeHash and returns the
// hash of the new tree. Only the trees along the path are written anew.
func (p *Publisher) applyEdit(
	ctx context.Context,
	treeHash string,
	comps []string,
	change edit,
	isRoot bool,
) (string, int, error) {
	tree := &Tree{}
	if treeHash != "" {
		old, err := p.Store.GetTree(ctx, treeHash)
		if err != nil {
			return "", 0, err
		}
		tree.Entries = append(tree.Entries, old.Entries...)
	}
	name := comps[0]
	if len(comps) == 1 {
		tree.remove(name, false)
		tree.remove(name, true)
		switch {
		case change.file != "":
			tree.Entries = append(tree.Entries, TreeEntry{Name: name, Hash: change.file})
		case change.dir != "":
			tree.Entries = append(tree.Entries, TreeEntry{Name: name, Dir: true, Hash: change.dir, N: change.dirFiles})
		}
	} else {
		child := ""
		if ce, ok := tree.find(name, true); ok {
			child = ce.Hash
		}
		hash, files, err := p.applyEdit(ctx, child, comps[1:], change, false)
		if err != nil {
			return "", 0, err
		}
		tree.remove(name, true)
		if files > 0 {
			tree.Entries = append(tree.Entries, TreeEntry{Name: name, Dir: true, Hash: hash, N: files})
		}
	}
	files := tree.Files()
	if files == 0 && !isRoot {
		return "", 0, nil
	}
	h, err := p.Store.PutTree(ctx, tree)
	return h, files, err
}

// parallelWrites is how many files and directories a publish reads and stores at once. A store across a network (a
// bucket) answers each request only after a round trip; with many in flight, writing a site of a thousand files takes
// seconds instead of a minute. It also bounds the files held in memory at once.
const parallelWrites = 16

// snapshotDir writes a directory (recursively) to the store and returns the
// hash of its tree and the number of files it contains. Directories without
// files are not stored, as in Git (except the root directory).
// ix may be nil (then nothing is collected for the link check).
//
// known is the hash of the directory in the release the new one is built on ("" for none). What that release holds
// at the same path is in the store already, and the garbage collection keeps it with that release: it is neither
// written nor asked for again, which spares a store in S3 a request for every unchanged file and directory.
func (p *Publisher) snapshotDir(
	ctx context.Context,
	src resource.Driver,
	dir string,
	linkIndex *linkcheck.Index,
	known string,
) (string, int, error) {
	pass := &snapshot{
		p: p, src: src, linkIndex: linkIndex,
		slots: make(chan struct{}, parallelWrites), walkers: make(chan struct{}, parallelWrites),
	}
	return pass.dir(ctx, dir, known)
}

// snapshot is one pass that writes (a part of) the working tree to the store (see snapshotDir): up to parallelWrites
// reads and writes at a time, the directories walked side by side.
type snapshot struct {
	p         *Publisher
	src       resource.Driver
	linkIndex *linkcheck.Index // nil: nothing is collected for the link check
	lmu       sync.Mutex       // the link index takes one file at a time
	slots     chan struct{}    // a file or a directory being read or stored
	walkers   chan struct{}    // a directory walked in a goroutine of its own
}

// acquire takes a slot (see snapshot.slots); the function returned gives it back.
func (pass *snapshot) acquire(ctx context.Context) (func(), error) {
	select {
	case pass.slots <- struct{}{}:
		return func() { <-pass.slots }, nil
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// dir writes a directory (see snapshotDir): it reads the listing, writes the entries side by side and then their tree.
// A slot is held only while a request is in flight, never while waiting for the entries, so the walk cannot wait for
// itself.
func (pass *snapshot) dir(ctx context.Context, dir, known string) (string, int, error) {
	entries, before, err := pass.list(ctx, dir, known)
	if errors.Is(err, resource.ErrNotFound) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, err
	}
	if before == nil {
		known = "" // not to be trusted: everything below is stored as if it were new
	}
	children, err := pass.children(ctx, dir, entries, before)
	if err != nil {
		return "", 0, err
	}
	tree := &Tree{}
	files := 0
	for _, child := range children {
		switch {
		case child.Hash == "": // hidden, or a directory without files
			continue
		case child.Dir:
			files += child.N
		default:
			files++
		}
		tree.Entries = append(tree.Entries, child)
	}
	if files == 0 && dir != "/" {
		return "", 0, nil
	}
	if hash, _, err := tree.Encode(); err == nil && hash == known {
		return hash, files, nil
	}
	done, err := pass.acquire(ctx)
	if err != nil {
		return "", 0, err
	}
	defer done()
	h, err := pass.p.Store.PutTree(ctx, tree)
	return h, files, err
}

// list reads what is in dir, and the tree of the hash known (nil where there is none or it cannot be read).
func (pass *snapshot) list(ctx context.Context, dir, known string) ([]resource.Entry, *Tree, error) {
	done, err := pass.acquire(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer done()
	entries, err := pass.src.List(ctx, dir)
	if err != nil || known == "" {
		return entries, nil, err
	}
	before, err := pass.p.Store.GetTree(ctx, known)
	if err != nil {
		before = nil
	}
	return entries, before, nil
}

// children writes the entries of dir side by side and returns them by position, so that the tree keeps the order of
// the listing; an entry left empty is hidden or a directory without files. A subdirectory is walked in a goroutine of
// its own while there are fewer than parallelWrites, else in this one. The first error stops the rest.
func (pass *snapshot) children(
	ctx context.Context, dir string, entries []resource.Entry, before *Tree,
) ([]TreeEntry, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	children := make([]TreeEntry, len(entries))
	var wg sync.WaitGroup
	for i, entry := range entries {
		if strings.HasPrefix(entry.Name, ".") {
			continue
		}
		fp := path.Join(dir, entry.Name)
		was := before.entryHash(entry.Name, entry.IsDir)
		if entry.IsDir {
			walk := func() {
				hash, files, err := pass.dir(ctx, fp, was)
				if err != nil {
					cancel(err)
				}
				children[i] = TreeEntry{Name: entry.Name, Dir: true, Hash: hash, N: files}
			}
			select {
			case pass.walkers <- struct{}{}:
				wg.Go(func() {
					defer func() { <-pass.walkers }()
					walk()
				})
			default:
				walk()
			}
			continue
		}
		done, err := pass.acquire(ctx)
		if err != nil {
			break
		}
		wg.Go(func() {
			defer done()
			hash, err := pass.file(ctx, fp, was)
			if err != nil {
				cancel(err)
			}
			children[i] = TreeEntry{Name: entry.Name, Hash: hash}
		})
	}
	wg.Wait()
	return children, context.Cause(ctx)
}

// file writes a file to the store and returns the hash of its content. A file whose content the store holds
// already (by its remembered hash) is not read again, unless the link check wants its content. known is the hash of
// the file in the release the new one is built on (see snapshotDir).
func (pass *snapshot) file(ctx context.Context, fp, known string) (string, error) {
	wantsContent := pass.linkIndex != nil && pass.linkIndex.WantsContent(fp)
	if !wantsContent {
		if hash, ok := pass.p.storedHash(ctx, pass.src, fp, known); ok {
			pass.index(fp, nil)
			return hash, nil
		}
	}
	st, _ := resource.StatOf(ctx, pass.src, fp) // before reading (see Hasher.Remember)
	var data []byte
	var hash string
	var err error
	if wantsContent {
		data, hash, err = pass.p.putBlob(ctx, pass.src, fp, known)
	} else {
		hash, err = pass.p.putBlobStream(ctx, pass.src, fp)
	}
	if err != nil {
		return "", err
	}
	if st != nil {
		pass.p.hasher().Remember(fp, st, hash) // the next comparison does not have to read this file again
	}
	pass.index(fp, data)
	return hash, nil
}

// index takes a file into the link check, if there is one: with its content where the check wants it.
func (pass *snapshot) index(fp string, data []byte) {
	if pass.linkIndex == nil {
		return
	}
	pass.lmu.Lock()
	defer pass.lmu.Unlock()
	pass.linkIndex.Add(fp, data)
}

// putBlob reads a file of the working tree into the store and returns its content and hash; content of the hash
// known (see snapshotFile) is in the store already.
func (p *Publisher) putBlob(ctx context.Context, src resource.Driver, fp, known string) ([]byte, string, error) {
	loaded, err := src.Get(ctx, fp)
	if err != nil {
		return nil, "", err
	}
	if hash := hashOf(loaded.Data); hash == known {
		return loaded.Data, hash, nil
	}
	hash, err := p.Store.PutBlob(ctx, loaded.Data)
	return loaded.Data, hash, err
}

// putBlobStream copies a file of the working tree into the store as a stream, so that a large video is never held in
// memory, where the store can (BlobStreamer); else as putBlob.
func (p *Publisher) putBlobStream(ctx context.Context, src resource.Driver, fp string) (string, error) {
	streamer, ok := p.Store.(BlobStreamer)
	if !ok || model.IsModelFile(fp) {
		_, hash, err := p.putBlob(ctx, src, fp, "")
		return hash, err
	}
	file, err := resource.Open(ctx, src, fp)
	if err != nil {
		return "", err
	}
	defer file.Close()
	return streamer.PutBlobStream(ctx, file)
}

// storedHash returns the remembered hash of a file, if the store holds that content already: as the file known of the
// release built on (see snapshotDir), or as any other, which the store makes young again (see Store.TouchBlob).
func (p *Publisher) storedHash(ctx context.Context, src resource.Driver, fp, known string) (string, bool) {
	hash, err := p.hasher().Hash(ctx, src, fp)
	if err != nil {
		return "", false
	}
	if hash == known {
		return hash, true
	}
	ok, _ := p.Store.TouchBlob(ctx, hash)
	return hash, ok
}

// Activate switches a (possibly older) release live: this is how rollback works. It closes the requests whose content
// it made live (see settleLive).
func (p *Publisher) Activate(ctx context.Context, id, by, reason string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	// the upcoming releases whose time came are live (see upcoming.go)
	if err := p.confirmDue(ctx, p.now()); err != nil {
		return err
	}
	activation := Activation{ReleaseID: id, At: p.now().UTC(), By: by, Reason: reason}
	release, err := p.Store.GetRelease(ctx, id)
	if err != nil {
		return err
	}
	if err := p.stampTimes(ctx, &activation, release); err != nil {
		return err
	}
	if err := p.Store.Activate(ctx, activation); err != nil {
		return err
	}
	p.dropAhead(ctx)
	p.activated(ctx, activation)
	p.settle(ctx, release, by)
	p.warnStale(ctx, release)
	return nil
}

// FastForward brings into work what release changed against the release it was built on, wherever work still holds
// the state of that one: the working tree follows what a workspace published (see package workspace) and keeps what it
// changed itself. It returns how many files it wrote or deleted.
func (p *Publisher) FastForward(ctx context.Context, release *Release, work resource.ReadWriter) (int, error) {
	parentRoot := ""
	if release.Parent != "" {
		parent, err := p.release(ctx, release.Parent)
		if err != nil {
			return 0, err
		}
		parentRoot = parent.Root
	}
	followed := 0
	err := changedFiles(ctx, p.Store, parentRoot, release.Root, "/", func(fp, before, after string) error {
		current, err := p.HashOf(ctx, work, fp)
		if errors.Is(err, resource.ErrNotFound) {
			current, err = "", nil
		}
		if err != nil || current != before || current == after {
			return err
		}
		if after == "" {
			if err := work.Delete(ctx, fp); err != nil && !errors.Is(err, resource.ErrNotFound) {
				return err
			}
		} else if err := p.restoreFile(ctx, work, fp, after); err != nil {
			return err
		}
		followed++
		return nil
	})
	return followed, err
}

// activated tells Activated of a release that is the active one now. What liveRelease took before is no longer what is
// live: an earlier activation put back after this one would be taken for it otherwise.
func (p *Publisher) activated(ctx context.Context, activation Activation) {
	p.lmu.Lock()
	p.taken, p.takenRelease = nil, nil
	p.lmu.Unlock()
	if p.Activated != nil {
		p.Activated(ctx, activation)
	}
}

// wentLive tells WentLive of a release that went live.
func (p *Publisher) wentLive(ctx context.Context, release *Release) {
	if p.WentLive != nil {
		p.WentLive(ctx, release)
	}
}

// CheckoutOptions say how Checkout brings a release into the working tree.
type CheckoutOptions struct {
	Prune bool // remove the files of the working tree that the release does not hold as well
	// Check is asked about every file the checkout changes, written anew or removed, before anything is written: an
	// error refuses the whole checkout. A file the working tree holds as the release does is not asked about, so who
	// may not change a file still checks out a release that holds it as it is.
	Check func(path string) error
}

// Checkout restores a release in the editorial store. With opts.Prune, files that did not exist in the release are
// removed as well.
func (p *Publisher) Checkout(
	ctx context.Context,
	id string,
	dst resource.ReadWriter,
	opts CheckoutOptions,
) (written, deleted int, err error) {
	release, err := p.Store.GetRelease(ctx, id)
	if err != nil {
		return 0, 0, err
	}
	if err := p.checkCheckout(ctx, release, dst, opts); err != nil {
		return 0, 0, err
	}
	prune := opts.Prune
	err = WalkTree(ctx, p.Store, release.Root, func(fp, hash string) error {
		data, err := p.Store.GetBlob(ctx, hash)
		if err != nil {
			return err
		}
		if err := dst.Put(ctx, fp, data); err != nil {
			return fmt.Errorf("restore %s: %w", fp, err)
		}
		written++
		return nil
	})
	if err != nil {
		return written, deleted, err
	}
	if prune {
		in := newReleaseDriver(p.Store, release, nil)
		var extra []string
		err := resource.WalkFiles(ctx, dst, "/", func(fp string) error {
			if skipPath(fp) {
				return nil
			}
			if ok, err := in.Exists(ctx, fp); err != nil {
				return err
			} else if !ok {
				extra = append(extra, fp)
			}
			return nil
		})
		if err != nil {
			return written, deleted, err
		}
		for _, fp := range extra {
			if err := dst.Delete(ctx, fp); err != nil {
				return written, deleted, err
			}
			deleted++
		}
	}
	return written, deleted, nil
}

// checkCheckout asks opts.Check about every file a checkout of the release into dst changes: one that differs or is
// missing there, and with opts.Prune one the release does not hold. Every refusal is returned, so that the answer
// names all the files that stand in the way.
func (p *Publisher) checkCheckout(
	ctx context.Context,
	release *Release,
	dst resource.ReadWriter,
	opts CheckoutOptions,
) error {
	if opts.Check == nil {
		return nil
	}
	// "added" is in the working tree and not in the release, "deleted" the other way round (see compareWorking)
	kinds, err := p.compareWorking(ctx, release, dst, nil)
	if err != nil {
		return err
	}
	changed := make([]string, 0, len(kinds))
	for fp, kind := range kinds {
		if kind != "added" || opts.Prune {
			changed = append(changed, fp)
		}
	}
	sort.Strings(changed)
	var refused []error
	for _, fp := range changed {
		if err := opts.Check(fp); err != nil {
			refused = append(refused, err)
		}
	}
	return errors.Join(refused...)
}

// newID: sortable timestamp (microseconds, so that two publishes of the same
// contents in the same second do not collide) plus the beginning of the root hash.
func newID(t time.Time, root string) string {
	return fmt.Sprintf("%s%06dZ-%s", t.Format("20060102T150405"), t.Nanosecond()/1000, root[:8])
}
