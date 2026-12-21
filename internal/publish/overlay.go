package publish

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/theme"
)

// overlay is the virtual view "the active release, but the chosen paths from the
// working tree": exactly the state that would be live after a partial publish. It is used for
// checking before anything is written (dry run and pre-check). What requests with a time hold (see holding) keeps the
// state of the release, even where it lies in a chosen path.
type overlay struct {
	base resource.Driver // the active release
	src  resource.Driver // working tree
	sel  []string        // chosen paths, without overlaps
	all  bool            // everything is chosen (a full publish)
	held []string        // paths in chosen ones that keep the state of base
}

func within(resourcePath string, paths []string) bool {
	for _, s := range paths {
		if resourcePath == s || strings.HasPrefix(resourcePath, s+"/") {
			return true
		}
	}
	return false
}

func (o *overlay) selected(resourcePath string) bool {
	return (o.all || within(resourcePath, o.sel)) && !within(resourcePath, o.held)
}

func (o *overlay) Get(ctx context.Context, resourcePath string) (*resource.Resource, error) {
	if o.selected(resourcePath) {
		return o.src.Get(ctx, resourcePath)
	}
	return o.base.Get(ctx, resourcePath)
}

func (o *overlay) Exists(ctx context.Context, resourcePath string) (bool, error) {
	if o.selected(resourcePath) {
		return o.src.Exists(ctx, resourcePath)
	}
	return o.base.Exists(ctx, resourcePath)
}

// List merges a directory of the base release with the same directory of the working tree: below a selected path the
// working tree wins, everywhere else the release does, and below a held path the release again. Hidden entries
// (".git", ...) are left out, as publish leaves them out.
func (o *overlay) List(ctx context.Context, dir string) ([]resource.Entry, error) {
	// from is the side the directory comes from; the paths below it (other) come from the other side.
	from, to, other := o.base, o.src, o.sel
	if o.selected(dir) {
		from, to, other = o.src, o.base, o.held
	}
	entries, err := visible(from.List(ctx, dir))
	if err != nil && !errors.Is(err, resource.ErrNotFound) {
		return nil, err
	}
	byName := map[string][]resource.Entry{}
	for _, e := range entries {
		byName[e.Name] = append(byName[e.Name], e)
	}
	found := err == nil
	prefix := strings.TrimSuffix(dir, "/") + "/"
	for _, chosen := range other {
		if !strings.HasPrefix(chosen, prefix) {
			continue
		}
		name, _, deeper := strings.Cut(strings.TrimPrefix(chosen, prefix), "/")
		found = true
		if deeper { // the path lies deeper: the directory has to be visible
			if !hasDir(byName[name]) {
				byName[name] = append(byName[name], resource.Entry{Name: name, IsDir: true})
			}
			continue
		}
		delete(byName, name) // exactly this child comes from the other side (or is dropped)
		if ok, _ := to.Exists(ctx, chosen); ok {
			byName[name] = []resource.Entry{{Name: name}}
		} else if _, err := to.List(ctx, chosen); err == nil {
			byName[name] = []resource.Entry{{Name: name, IsDir: true}}
		}
	}
	if !found {
		return nil, resource.ErrNotFound
	}
	var out []resource.Entry
	for _, es := range byName {
		out = append(out, es...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func hasDir(es []resource.Entry) bool {
	for _, e := range es {
		if e.IsDir {
			return true
		}
	}
	return false
}

// visible hides hidden entries (".git", …), as publish does too.
func visible(es []resource.Entry, err error) ([]resource.Entry, error) {
	if err != nil {
		return nil, err
	}
	out := es[:0:0]
	for _, e := range es {
		if !strings.HasPrefix(e.Name, ".") {
			out = append(out, e)
		}
	}
	return out, nil
}

// validateSelection checks a state the way publish would: site definitions that cannot be used, broken references,
// invalid models, missing or broken themes, and pages changed against base (what is live; nil: nothing) with errors
// of accessibility in their content, in a site that requires it, or with findings of the checks of the plugins that
// hold them.
func (p *Publisher) validateSelection(ctx context.Context, driver, base resource.Driver) error {
	if err := checkSites(ctx, driver); err != nil {
		return err
	}
	rep, err := linkcheck.Check(ctx, driver, p.sites())
	if err != nil {
		return err
	}
	if !rep.OK() {
		return &BrokenLinksError{Report: rep}
	}
	probs, err := theme.Check(ctx, driver, p.sites())
	if err != nil {
		return err
	}
	if len(probs) > 0 {
		return &ThemeError{Problems: probs}
	}
	if err := p.checkAccessibility(ctx, driver, base); err != nil {
		return err
	}
	return p.checkPlugins(ctx, driver, base)
}

// Preview is the dry run of publish: it returns what would change and reports
// the same errors as publish (broken references, missing theme, nothing to do, …),
// without writing anything. What requests with a time hold is left out, and named (Diff.Held). Like publish, it builds
// on the release being prepared to go live, where there is one (see head): it shows what comes in addition.
func (p *Publisher) Preview(ctx context.Context, src resource.Driver, options Options, limit int) (*Diff, error) {
	return p.PreviewReplacing(ctx, src, options, limit, nil)
}

// leavingOut is the filter of a preview: the changes in the selection (all: everything), but those that requests with
// a time hold, which it counts by request (leftOut).
func leavingOut(all bool, sel []string, holds []hold) (filter func(fp string) bool, leftOut map[string]int) {
	leftOut = map[string]int{}
	filter = func(fp string) bool {
		if !all && !within(fp, sel) {
			return false
		}
		for _, h := range holds {
			if within(fp, []string{h.path}) {
				leftOut[h.request]++
				return false
			}
		}
		return true
	}
	return filter, leftOut
}

// PreviewReplacing is Preview for a request that replaces requests with a time (replace): what they hold is taken
// along, not left out (see Replacing).
func (p *Publisher) PreviewReplacing(
	ctx context.Context, src resource.Driver, options Options, limit int, replace []string,
) (*Diff, error) {
	var notes []CheckFinding // what the checks of the plugins find that does not hold
	ctx = noting(ctx, &notes)
	sel, err := p.selection(ctx, options)
	if err != nil {
		return nil, err
	}
	// what the publish builds on: the active release, or one that is being prepared to go live (see head)
	head, preparing, err := p.headOf(ctx)
	if err != nil {
		return nil, err
	}
	base, root := "", ""
	if head != nil {
		base, root = head.ID, head.Root
	}
	holds, err := p.holding(ctx, replace)
	if err != nil {
		return nil, err
	}
	var baseDrv resource.Driver
	if base != "" {
		baseDrv = newReleaseDriver(p.Store, &Release{ID: base, Root: root}, nil)
	} else {
		holds = nil // nothing is live that they could keep
	}
	all := sel == nil
	if !all {
		if base == "" {
			return nil, ErrNoBaseRelease
		}
		if sel, err = p.withMetadata(ctx, sel, src, baseDrv); err != nil {
			return nil, err
		}
		if sel, err = withDefinitions(ctx, sel, src, baseDrv); err != nil {
			return nil, err
		}
	}
	sel, held, err := apart(sel, holds)
	if err != nil {
		return nil, err
	}
	if err := checkPaths(ctx, src, baseDrv, sel); err != nil {
		return nil, err
	}
	checked := &overlay{base: baseDrv, src: src, sel: sel, all: all, held: held}
	if all && len(held) == 0 {
		if err := p.validateSelection(ctx, src, baseDrv); err != nil {
			return nil, err
		}
	} else if err := p.validateSelection(ctx, checked, baseDrv); err != nil {
		return nil, err
	}
	work, err := p.scanAll(ctx, src)
	if err != nil {
		return nil, err
	}
	filter, leftOut := leavingOut(all, sel, holds)
	collect := newCollector(p, limit, base, "working tree", filter)
	if all { // what waits for an approval is what would go live after the active release
		if collect.pending, err = p.pendingOf(ctx); err != nil {
			return nil, err
		}
	}
	diff, err := p.diffWith(ctx, collect, p.storeNode(root), work, src)
	if err != nil {
		return nil, err
	}
	if diff.Held, err = p.heldRequests(ctx, leftOut); err != nil {
		return nil, err
	}
	diff.Checks = notes
	switch {
	case diff.Total.Total() > 0:
	case preparing:
		return nil, ErrBeingPrepared // as Begin says (see snapshot)
	case !all:
		return nil, ErrNothingToPublish
	}
	return diff, nil
}
