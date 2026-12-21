package publish

import (
	"context"
	"errors"
	"log/slog"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// The image variants of a release. Whoever publishes knows which variants the pages show: rendering them names every
// variant their srcset, their <picture> and their ratios ask for (see render.Renderer.Collect). The renders of the HTML
// of the release (see html.go) name them for most pages already; Collect renders only the others: what a visitor who
// has not signed in does not see, as it is, or as a list shows it to them, and the feeds. A publish makes them
// before the release is written (see prepare.go) and keeps them in a tree of their own (Release.Variants), of ordinary
// blobs and trees in the same store. The live servers deliver them from there and convert nothing themselves, and what
// a visitor got is part of the release: its hash lies under the release like that of every file.
//
// The tree holds, per site, the variants its pages show, at /<site>/<resource path of the original>/<version of the
// original>/<name of the variant> (see media.Spec.Name), as in
// /blog/sites/blog/media/team.jpg/3fa2c1d0e9b8a7f6/w640-16x9-40-30.avif. The version of the original in the path makes
// every entry hold only for the file it was made from. A site whose pages, media, theme and library are those of the
// release before keeps its subtree from there; the others are rendered again, and what the release before holds is
// taken over, so that only new variants are converted.

// ImagePages renders the pages of a site and names the image variants they show (see render.Renderer.Collect), but
// the full views of those covered says another render named already (nil: none).
type ImagePages interface {
	Collect(
		ctx context.Context, src resource.Driver, contentSite *site.Site, now time.Time,
		covered func(resourcePath string) bool, use func(full, version string, spec media.Spec),
	) (int, error)
}

// Progress says how far the preparation of a release has come.
type Progress struct {
	Phase string `json:"phase,omitempty"` // PhaseSearch, PhaseHTML, PhasePages, then PhaseImages
	Done  int    `json:"done"`            // pages rendered, variants there, pages read for the search
	Total int    `json:"total,omitempty"` // the variants the release needs (PhaseImages)
}

// The phases of a preparation (Progress.Phase).
const (
	PhaseSearch = "search" // reading what the search knows of the pages (see search.go)
	PhaseHTML   = "html"   // rendering the HTML of the pages (see html.go)
	PhasePages  = "pages"  // rendering the pages the HTML did not, to find the variants they show
	PhaseImages = "images" // making the variants
)

// variantPath is where the tree of the variants keeps the variant name of the file at resourcePath in the version
// version, as the site siteName shows it.
func variantPath(siteName, resourcePath, version, name string) string {
	return path.Join("/", siteName, resourcePath, version, name)
}

// neededVariant is a variant the pages of a release show: of which file, and where the tree keeps it (once per site
// that shows it); hash is its blob, "" while it is not made, or when there is none to keep (the original is served).
type neededVariant struct {
	full, version string
	spec          media.Spec
	paths         []string
	hash          string
}

// makeVariants makes the tree of the image variants of the release (see the top of this file) and sets its Variants,
// building on base (nil: on nothing); shown is what the HTML of its pages showed (see makeHTML): its variants, which it
// takes along as well, and the pages it need not render again; progress hears how far it came. Without a variants
// service, or pages to render, the release has no variants.
func (p *Publisher) makeVariants(
	ctx context.Context, release, base *Release, shown htmlShown, progress func(Progress),
) error {
	if !p.Variants.Enabled() || p.Pages == nil {
		return nil
	}
	profile := p.Variants.Profile()
	cache := NewTreeCache(0)
	candidate := newReleaseDriver(p.Store, release, cache)
	sites, err := site.Load(ctx, candidate, false)
	if err != nil {
		return err
	}
	var before *ReleaseDriver // the variants of base, where they can be taken over
	affected := func(*site.Site) bool { return true }
	if base != nil && base.Variants != "" && base.VariantProfile == profile {
		if affected, err = p.affectedSites(ctx, newReleaseDriver(p.Store, base, cache), candidate, sites); err != nil {
			return err
		}
		before = &ReleaseDriver{store: p.Store, cache: cache, root: base.Variants}
	}
	set, err := p.collectVariants(ctx, candidate, sites, affected, before, shown, progress)
	if err != nil {
		return err
	}
	if err := p.convertVariants(ctx, candidate, release.Root, set.takeOver(ctx, before), len(set.order),
		progress); err != nil {
		return err
	}
	files := set.files()
	if err := p.addToKept(ctx, files, set.kept); err != nil {
		return err
	}
	root, err := p.writeTree(ctx, files, set.kept)
	if err != nil || root == "" {
		return err
	}
	release.Variants, release.VariantProfile = root, profile
	return nil
}

// affectedSites returns which sites of candidate show something that differs from before: a site with a change in
// it, and every site after a change outside every site (the library, a theme, an extension, the site store).
func (p *Publisher) affectedSites(
	ctx context.Context, before, candidate *ReleaseDriver, sites *site.Registry,
) (func(*site.Site) bool, error) {
	changed, err := differing(ctx, before, candidate)
	if err != nil {
		return nil, err
	}
	for resourcePath := range changed {
		if !slices.ContainsFunc(sites.Sites(), func(s *site.Site) bool { return under(resourcePath, s.Root) }) {
			return func(*site.Site) bool { return true }, nil
		}
	}
	return func(contentSite *site.Site) bool {
		for resourcePath := range changed {
			if under(resourcePath, contentSite.Root) {
				return true
			}
		}
		return false
	}, nil
}

// variantSet is what the pages of a release show: the variants by file, version and name, in the order they were
// named, and the subtrees of the sites that keep theirs from the release before.
type variantSet struct {
	needed map[string]*neededVariant
	order  []string
	kept   map[string]TreeEntry // site → its subtree in the release before
}

// collectVariants renders the sites of candidate that are affected and names the variants their pages show, but of the
// pages whose HTML named them (shown.covered); the others keep their subtree of before (nil: every site is rendered).
// Every site takes along what its HTML shows (shown.used).
func (p *Publisher) collectVariants(
	ctx context.Context, candidate *ReleaseDriver, sites *site.Registry, affected func(*site.Site) bool,
	before *ReleaseDriver, shown htmlShown, progress func(Progress),
) (*variantSet, error) {
	set := &variantSet{needed: map[string]*neededVariant{}, kept: map[string]TreeEntry{}}
	pages := 0
	now := time.Now()
	for _, contentSite := range sites.Sites() {
		for _, variant := range shown.used[contentSite.Name] {
			set.add(contentSite.Name, variant.full, variant.version, variant.spec)
		}
		if before != nil && !affected(contentSite) {
			if top, err := before.dirTree(ctx, "/"); err == nil {
				if entry, ok := top.find(contentSite.Name, true); ok {
					set.kept[contentSite.Name] = entry
				}
			}
			continue
		}
		use := func(full, version string, spec media.Spec) { set.add(contentSite.Name, full, version, spec) }
		rendered, err := p.Pages.Collect(ctx, candidate, contentSite, now, shown.covered[contentSite.Name], use)
		pages += rendered
		progress(Progress{Phase: PhasePages, Done: pages})
		if err != nil {
			return nil, err
		}
	}
	return set, nil
}

// add notes a variant a page of the site shows.
func (set *variantSet) add(siteName, full, version string, spec media.Spec) {
	if version == "" {
		return
	}
	name := spec.Name()
	key := full + "|" + version + "|" + name
	variant := set.needed[key]
	if variant == nil {
		variant = &neededVariant{full: full, version: version, spec: spec}
		set.needed[key] = variant
		set.order = append(set.order, key)
	}
	if at := variantPath(siteName, full, version, name); !slices.Contains(variant.paths, at) {
		variant.paths = append(variant.paths, at)
	}
}

// takeOver takes over what the release before holds (nil: nothing) and returns the variants left to be made.
func (set *variantSet) takeOver(ctx context.Context, before *ReleaseDriver) []*neededVariant {
	var todo []*neededVariant
	for _, key := range set.order {
		variant := set.needed[key]
		if before != nil {
			for _, at := range variant.paths {
				if entry, err := before.file(ctx, at); err == nil {
					variant.hash = entry.Hash
					break
				}
			}
		}
		if variant.hash == "" {
			todo = append(todo, variant)
		}
	}
	return todo
}

// files returns where the tree keeps each variant that was made: path → blob.
func (set *variantSet) files() map[string]string {
	files := map[string]string{}
	for _, variant := range set.needed {
		if variant.hash != "" {
			for _, at := range variant.paths {
				files[at] = variant.hash
			}
		}
	}
	return files
}

// VariantWorkers are other processes that make the image variants of a release beside the publisher (see package
// workers): they read its files from the same store and keep what they make there, as the publisher would.
type VariantWorkers interface {
	// Join returns those that work now with the configuration of the variants profile (see media.Variants.Profile);
	// none: the publisher makes every variant itself.
	Join(ctx context.Context, profile string) []VariantWorker
}

// VariantWorker is one of the VariantWorkers.
type VariantWorker interface {
	// Name names it in the log.
	Name() string
	// Slots is how many variants it makes at a time.
	Slots() int
	// Make makes the variant spec of the file at resourcePath in version, as the release whose root tree is root
	// holds it, and keeps it in the store (see MakeVariant). An error says it did not: the publisher makes it itself.
	Make(ctx context.Context, root, resourcePath, version string, spec media.Spec) (VariantMade, error)
}

// VariantMade is what became of a variant.
type VariantMade struct {
	// Blob is the hash of the variant in the store; "" where there is none to keep and the original is served: it
	// cannot be converted (animated, too large, not there), or converting would change nothing.
	Blob string `json:"blob"`
	// Unconvertible says why the variant could not be made, where converting failed ("" else).
	Unconvertible string `json:"unconvertible,omitempty"`
}

// MakeVariant makes the variant spec of the file at resourcePath in version from src with variants and keeps it as a
// blob of store: what a publisher does for each variant a release needs, and a worker for it. The variant stays out of
// the memory cache of variants (see media.Variants.Make). An error says that storing it failed, or ctx ended.
func MakeVariant(
	ctx context.Context, store Store, variants *media.Variants, src resource.Driver, resourcePath, version string,
	spec media.Spec,
) (VariantMade, error) {
	made, err := variants.Make(ctx, src, resourcePath, version, spec)
	switch {
	case ctx.Err() != nil:
		return VariantMade{}, ctx.Err()
	case errors.Is(err, media.ErrUnsupported), errors.Is(err, resource.ErrNotFound):
		return VariantMade{}, nil
	case err != nil:
		return VariantMade{Unconvertible: err.Error()}, nil
	case made.Original:
		return VariantMade{}, nil
	}
	blob, err := store.PutBlob(ctx, made.Data)
	return VariantMade{Blob: blob}, err
}

// byWorker and bySelf say in the metrics who made a variant (camus.publish.by).
const (
	bySelf   = "self"
	byWorker = "worker"
)

// convertVariants makes the variants of todo from the files of src, the release whose root tree is root, and stores
// them: as many at a time as the variants service converts (media.variants.concurrency; the preview of the editors
// takes its turn between them), and as many as the workers that join make besides (see VariantWorkers). total is the
// number of variants the release needs, of which all but todo are there.
func (p *Publisher) convertVariants(
	ctx context.Context, src resource.Driver, root string, todo []*neededVariant, total int, progress func(Progress),
) error {
	var mu sync.Mutex
	done := total - len(todo)
	progress(Progress{Phase: PhaseImages, Done: done, Total: total})
	var failed error
	madeBy := map[string]int{} // how many each worker made ("": this server)
	record := func(variant *neededVariant, made VariantMade, err error, worker string) {
		if made.Unconvertible != "" {
			slog.Warn("an image variant of the release cannot be made, the original is served",
				"path", variant.full, "variant", variant.spec.Name(), "err", made.Unconvertible)
		}
		by := bySelf
		if worker != "" {
			by = byWorker
		}
		variantsMade.Add(ctx, 1, metric.WithAttributes(attribute.String("camus.publish.by", by)))
		mu.Lock()
		defer mu.Unlock()
		if err != nil && failed == nil {
			failed = err
		}
		variant.hash = made.Blob
		done++
		madeBy[worker]++
		progress(Progress{Phase: PhaseImages, Done: done, Total: total})
	}
	here := func(variant *neededVariant) {
		made, err := MakeVariant(ctx, p.Store, p.Variants, src, variant.full, variant.version, variant.spec)
		record(variant, made, err, "")
	}
	work := make(chan *neededVariant)
	var workers sync.WaitGroup
	for range max(1, p.Variants.Concurrency()) {
		workers.Go(func() {
			for variant := range work {
				here(variant)
			}
		})
	}
	var joined []VariantWorker
	if p.Workers != nil && len(todo) > 0 {
		joined = p.Workers.Join(ctx, p.Variants.Profile())
	}
	for _, worker := range joined {
		hand := handTo{worker: worker, root: root, work: work, here: here, record: record}
		hand.start(ctx, &workers)
	}
feed:
	for _, variant := range todo {
		select {
		case work <- variant:
		case <-ctx.Done():
			break feed
		}
	}
	close(work)
	workers.Wait()
	if len(joined) > 0 {
		attrs := []any{"self", madeBy[""]}
		for _, worker := range joined {
			attrs = append(attrs, worker.Name(), madeBy[worker.Name()])
		}
		slog.Info("the image variants of a release, made here and by the workers", attrs...)
	}
	if failed != nil {
		return failed
	}
	return ctx.Err()
}

// handTo hands the variants of work to worker, beside this server, and records what it made; a variant it fails to
// make is made here.
type handTo struct {
	worker VariantWorker
	root   string // the root tree of the release
	work   <-chan *neededVariant
	here   func(*neededVariant)
	record func(variant *neededVariant, made VariantMade, err error, worker string)
}

// start has the worker take as many variants at a time as it has slots, until work is closed or it fails: then it
// gets no more. The placeholders of the images (media.FormatPlaceholder) are made here: a worker still of an older
// version, during an update, would not know them.
func (h handTo) start(ctx context.Context, group *sync.WaitGroup) {
	var gone atomic.Bool
	for range max(1, h.worker.Slots()) {
		group.Go(func() {
			for !gone.Load() {
				variant, ok := <-h.work
				if !ok {
					return
				}
				if variant.spec.Format == media.FormatPlaceholder {
					h.here(variant)
					continue
				}
				made, err := h.worker.Make(ctx, h.root, variant.full, variant.version, variant.spec)
				if err != nil && ctx.Err() == nil {
					if !gone.Swap(true) {
						slog.Warn("a worker failed; the variants it was to make are made here",
							"worker", h.worker.Name(), "err", err)
					}
					h.here(variant)
					return
				}
				h.record(variant, made, err, h.worker.Name())
			}
		})
	}
}

// addToKept moves the files below a subtree that is kept (site → its entry) into that subtree: a site that keeps its
// variants of the release before gets those the HTML of its pages shows besides (see makeHTML).
func (p *Publisher) addToKept(ctx context.Context, files map[string]string, kept map[string]TreeEntry) error {
	for name, entry := range kept {
		edit := treeEdit{files: map[string]string{}}
		for at, hash := range files {
			if rest, ok := strings.CutPrefix(at, "/"+name+"/"); ok {
				edit.files["/"+rest] = hash
				delete(files, at)
			}
		}
		if len(edit.files) == 0 {
			continue
		}
		edited, _, err := p.editTree(ctx, &ReleaseDriver{store: p.Store}, entry.Hash, edit)
		if err != nil {
			return err
		}
		edited.Name = name
		kept[name] = edited
	}
	return nil
}

// writeTree writes the trees of the files (path → blob) and of the subtrees kept (name → entry, at the top) and returns
// the hash of the root; "" for nothing.
func (p *Publisher) writeTree(ctx context.Context, files map[string]string, kept map[string]TreeEntry) (string, error) {
	if len(files) == 0 && len(kept) == 0 {
		return "", nil
	}
	type dir struct {
		files map[string]string
		dirs  map[string]*dir
	}
	newDir := func() *dir { return &dir{files: map[string]string{}, dirs: map[string]*dir{}} }
	root := newDir()
	for at, hash := range files {
		parts := strings.Split(strings.Trim(at, "/"), "/")
		node := root
		for _, part := range parts[:len(parts)-1] {
			if node.dirs[part] == nil {
				node.dirs[part] = newDir()
			}
			node = node.dirs[part]
		}
		node.files[parts[len(parts)-1]] = hash
	}
	var write func(node *dir, extra map[string]TreeEntry) (string, int, error)
	write = func(node *dir, extra map[string]TreeEntry) (string, int, error) {
		tree := &Tree{}
		count := 0
		for name, hash := range node.files {
			tree.Entries = append(tree.Entries, TreeEntry{Name: name, Hash: hash})
			count++
		}
		for name, child := range node.dirs {
			hash, n, err := write(child, nil)
			if err != nil {
				return "", 0, err
			}
			tree.Entries = append(tree.Entries, TreeEntry{Name: name, Dir: true, Hash: hash, N: n})
			count += n
		}
		for name, entry := range extra {
			if node.dirs[name] == nil {
				tree.Entries = append(tree.Entries, TreeEntry{Name: name, Dir: true, Hash: entry.Hash, N: entry.N})
				count += entry.N
			}
		}
		hash, err := p.Store.PutTree(ctx, tree)
		return hash, count, err
	}
	hash, _, err := write(root, kept)
	return hash, err
}

// differing returns the files that are not the same in a and b: new, changed and deleted ones. Only directories whose
// content differs are walked (see Changed).
func differing(ctx context.Context, a, b *ReleaseDriver) (map[string]bool, error) {
	out, err := Changed(ctx, a, b)
	if err != nil {
		return nil, err
	}
	gone, err := Changed(ctx, b, a)
	if err != nil {
		return nil, err
	}
	for resourcePath := range gone {
		out[resourcePath] = true
	}
	return out, nil
}

// under reports whether resourcePath lies below dir.
func under(resourcePath, dir string) bool {
	return strings.HasPrefix(resourcePath, strings.TrimSuffix(dir, "/")+"/")
}
