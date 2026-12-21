package publish

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// ---- Result types -------------------------------------------------------------------------

// Counts counts the changes of each kind.
type Counts struct {
	Added    int `json:"added"`
	Modified int `json:"modified"`
	Deleted  int `json:"deleted"`
	// Waiting: of these, the changes of the working tree that wait for an approval as they were submitted (see
	// Change.Pending); Scheduled: of those, the ones that need no approval any more, only their time.
	Waiting   int `json:"waiting,omitempty"`
	Scheduled int `json:"scheduled,omitempty"`
	// GoingLive: the changes of the working tree that a release being prepared takes live as they are (see
	// Change.Preparing); they are not counted as waiting.
	GoingLive int `json:"going_live,omitempty"`
}

// Total returns the number of all changes.
func (c Counts) Total() int { return c.Added + c.Modified + c.Deleted }

func (c *Counts) add(kind string) {
	switch kind {
	case "added":
		c.Added++
	case "modified":
		c.Modified++
	case "deleted":
		c.Deleted++
	}
}

// Change is a changed file.
type Change struct {
	Path string `json:"path"`
	Kind string `json:"kind"` // added | modified | deleted
	// Type: model | meta (the metadata of a file or folder) | theme | extension | language | file; Scope: site:<name> |
	// library | theme:<name> | extension:<name> | language:<code> | other
	Type  string `json:"type"`
	Scope string `json:"scope"`
	Title string `json:"title,omitempty"` // for models
	URL   string `json:"url,omitempty"`   // public path for models
	// PageType: the type of a page (for models), whose form names its fields; Fields: of a changed page, the fields
	// that differ, where a comparison asks for them (see NameFields): "title", "fields.<name>", "meta.<name>" …
	PageType string   `json:"page_type,omitempty"`
	Fields   []string `json:"fields,omitempty"`
	// Pending: the request for approval that holds the path (changes of the working tree only, see approval.go);
	// PendingChanged: the file changed since it was submitted, so the request holds another state of it. LiveAt: when
	// the request is to go live, if it has a time (see schedule.go); Scheduled: it needs no approval any more.
	Pending        string    `json:"pending,omitempty"`
	PendingChanged bool      `json:"pending_changed,omitempty"`
	LiveAt         time.Time `json:"live_at,omitzero"`
	Scheduled      bool      `json:"scheduled,omitempty"`
	// Preparing: the release being prepared to go live that takes another state of the path live than the active
	// release has (changes of the working tree only, see preparingOf); PreparingChanged: the file changed since it was
	// published, so the release takes an earlier state of it live, and this one is still to be published.
	Preparing        string `json:"preparing,omitempty"`
	PreparingChanged bool   `json:"preparing_changed,omitempty"`
	// Authors: who changed the file since the state it is compared with, from the journal, where a comparison of the
	// working tree asks for them (see NameAuthors); AuthorsUnknown: some of it nobody can be told for (a change from
	// outside Camus, or one older than the journal).
	Authors        []string `json:"authors,omitempty"`
	AuthorsUnknown bool     `json:"authors_unknown,omitempty"`

	hash   string // blob hash: the new page, for deletions the old one
	before string // blob hash of the state it is compared with ("" for a new file)
}

// Part is a sub-area of a group (first level below the site root) that can be published on its own. Title: that of
// the page, or of the page of the folder (see nameParts).
type Part struct {
	Path  string `json:"path"`
	Title string `json:"title,omitempty"`
	Counts
	Pending []string `json:"pending,omitempty"` // the requests for approval that hold changes of it
}

// Group summarizes changes of one site, one theme or the rest and proposes
// ready-made selections for a partial publish.
type Group struct {
	Scope string `json:"scope"`
	Label string `json:"label"`
	Counts
	Publish map[string]any `json:"publish"`           // body for POST /publish to publish exactly this group
	Parts   []Part         `json:"parts,omitempty"`   // a finer choice
	Pending []string       `json:"pending,omitempty"` // the requests for approval that hold changes of it
}

// Diff describes what differs between two states.
type Diff struct {
	Base      string   `json:"base"`    // release compared against ("" = nothing is live)
	Against   string   `json:"against"` // "working tree" or the ID of the compared release
	Total     Counts   `json:"total"`
	Groups    []Group  `json:"groups"`
	Changes   []Change `json:"changes"`
	Truncated bool     `json:"truncated,omitempty"` // Changes is cut off at the limit, the counters are complete
	// Access are the pages and files that other people may see than before, also because they moved or a folder
	// they lie in changed (see package access).
	Access []AccessChange `json:"access"`
	// Held: the dry run of a publish names the requests with a time whose changes it leaves out (see holding).
	Held []HeldRequest `json:"held,omitempty"`
	// Unseen counts the changes left out because whoever asks does not see them (see Unseeing): a hidden part of a
	// site holds them.
	Unseen int `json:"unseen,omitempty"`
	// Checks: the dry run of a publish names what the checks of the plugins found that does not hold it (see
	// pluginchecks.go).
	Checks []CheckFinding `json:"checks,omitempty"`
}

type unseenKey struct{}

// Unseeing makes the comparisons of ctx leave out the changes at the paths unseen says, and count them (Diff.Unseen):
// what whoever asks does not see.
func Unseeing(ctx context.Context, unseen func(resourcePath string) bool) context.Context {
	return context.WithValue(ctx, unseenKey{}, unseen)
}

// unseen says whether the comparisons of ctx leave a path out (see Unseeing).
func unseen(ctx context.Context, resourcePath string) bool {
	leaves, ok := ctx.Value(unseenKey{}).(func(string) bool)
	return ok && leaves(resourcePath)
}

// HeldRequest is a request with a time whose changes a publish leaves out: they go live at its time.
type HeldRequest struct {
	ID      string    `json:"id"`
	State   string    `json:"state"` // pending (waits for an approval as well) or scheduled
	By      string    `json:"by"`
	Message string    `json:"message,omitempty"`
	LiveAt  time.Time `json:"live_at"`
	Changes int       `json:"changes"` // how many changes of the working tree it leaves out
	// Unseen: who asks does not see it (the editorial API decides): By and Message are left out.
	Unseen bool `json:"unseen,omitempty"`
}

// AccessChange is a page or file of a site that other people may see than before.
type AccessChange struct {
	Site string `json:"site"`
	access.Change
}

// ---- gemeinsame Baumsicht ---------------------------------------------------------------

type dent struct {
	name  string
	dir   bool
	hash  string
	child *dnode
}

func (e dent) key() string { return TreeEntry{Name: e.name, Dir: e.dir}.key() }

// dnode is a directory, whether it comes from the store (lazily) or freshly computed from the working tree.
type dnode struct {
	hash string
	ents []dent
	load func(ctx context.Context) ([]dent, error)
}

func (n *dnode) entries(ctx context.Context) ([]dent, error) {
	if n == nil {
		return nil, nil
	}
	if n.load != nil {
		return n.load(ctx)
	}
	return n.ents, nil
}

// storeNode: directory of a release; subdirectories are only loaded when needed.
func (p *Publisher) storeNode(hash string) *dnode {
	if hash == "" {
		return nil
	}
	return &dnode{hash: hash, load: func(ctx context.Context) ([]dent, error) {
		t, err := p.Store.GetTree(ctx, hash)
		if err != nil {
			return nil, err
		}
		out := make([]dent, 0, len(t.Entries))
		for _, e := range t.Entries {
			d := dent{name: e.Name, dir: e.Dir, hash: e.Hash}
			if e.Dir {
				d.child = p.storeNode(e.Hash)
			}
			out = append(out, d)
		}
		return out, nil
	}}
}

// scan condenses the working tree into the same hashes that publish would write, without
// storing anything. Unchanged files cost only a stat thanks to the hasher.
func (p *Publisher) scan(ctx context.Context, src resource.Driver, dir string) (*dnode, int, error) {
	entries, err := src.List(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		entries, err = nil, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var (
		ents  []dent
		tree  Tree
		files int
	)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name, ".") {
			continue
		}
		fp := path.Join(dir, entry.Name)
		if entry.IsDir {
			child, childFiles, err := p.scan(ctx, src, fp)
			if err != nil {
				return nil, 0, err
			}
			if childFiles == 0 {
				continue // empty directories do not exist in releases
			}
			ents = append(ents, dent{name: entry.Name, dir: true, hash: child.hash, child: child})
			tree.Entries = append(tree.Entries, TreeEntry{Name: entry.Name, Dir: true, Hash: child.hash, N: childFiles})
			files += childFiles
			continue
		}
		hash, err := p.hasher().Hash(ctx, src, fp)
		if errors.Is(err, resource.ErrNotFound) {
			continue // vanished between List and hash
		}
		if err != nil {
			return nil, 0, fmt.Errorf("hash %s: %w", fp, err)
		}
		ents = append(ents, dent{name: entry.Name, hash: hash})
		tree.Entries = append(tree.Entries, TreeEntry{Name: entry.Name, Hash: hash})
		files++
	}
	if files == 0 && dir != "/" {
		return nil, 0, nil
	}
	hash, _, err := tree.Encode()
	if err != nil {
		return nil, 0, err
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].key() < ents[j].key() })
	return &dnode{hash: hash, ents: ents}, files, nil
}

// scanAll scans the whole working tree and then tidies up the hash cache.
func (p *Publisher) scanAll(ctx context.Context, src resource.Driver) (*dnode, error) {
	hasher := p.hasher()
	hasher.BeginScan()
	n, _, err := p.scan(ctx, src, "/")
	if err != nil {
		return nil, err
	}
	hasher.EndScan()
	return n, nil
}

// ---- Comparison ------------------------------------------------------------------------

type collector struct {
	p *Publisher
	// sites are consulted in order to find the site of a path: those of the newer state, then those of the older one (a
	// site that was deleted keeps its group).
	sites  []*site.Registry
	limit  int
	diff   *Diff
	groups map[string]*Group
	parts  map[string]*Part
	filter func(path string) bool // nil = alles
	// pending tells which waiting request holds a changed file of the working tree (nil: none), and whether it holds
	// the state of the working tree (workHash, "" for a deleted file); nil: no requests are looked at.
	pending func(ctx context.Context, fp, workHash string) (request *ApprovalRequest, same bool, err error)
	// preparing tells the same of the release being prepared to go live (see preparingOf): "" where it takes the live
	// state of the file along; nil: none is being prepared, or none is looked at.
	preparing func(ctx context.Context, fp, workHash string) (release string, same bool, err error)
}

// add records the change of the kind of the file fp from the state with the hash before to the one with the hash
// after ("" for the side that does not have it).
func (c *collector) add(ctx context.Context, fp, kind, before, after string) error {
	if c.filter != nil && !c.filter(fp) {
		return nil
	}
	if unseen(ctx, fp) {
		c.diff.Unseen++
		return nil
	}
	workHash, hash := after, after
	if kind == "deleted" {
		hash = before
	}
	preparing, goingLive := "", false
	if c.preparing != nil {
		var err error
		if preparing, goingLive, err = c.preparing(ctx, fp, workHash); err != nil {
			return err
		}
	}
	var waiting *ApprovalRequest
	same := false
	if c.pending != nil && !goingLive { // what goes live closes the request that holds it (see settleLive)
		var err error
		if waiting, same, err = c.pending(ctx, fp, workHash); err != nil {
			return err
		}
	}
	request := ""
	if waiting != nil {
		request = waiting.ID
	}
	scope, label, part := c.scopeOf(fp)
	c.count(scope, label, part, kind, request, same, waiting != nil && waiting.State == StateScheduled, goingLive)
	if len(c.diff.Changes) >= c.limit {
		c.diff.Truncated = true
		return nil
	}
	change := Change{
		Path: fp, Kind: kind, Type: c.typeOf(fp), Scope: scope,
		Pending: request, PendingChanged: request != "" && !same,
		Preparing: preparing, PreparingChanged: preparing != "" && !goingLive, hash: hash, before: before,
	}
	if waiting != nil {
		change.LiveAt, change.Scheduled = waiting.LiveAt, waiting.State == StateScheduled
	}
	c.diff.Changes = append(c.diff.Changes, change)
	return nil
}

// count adds a change of the kind to the counters of the whole, its group and its part; request is the request for
// approval that holds it, same whether it holds the state of the working tree; goingLive: a release being prepared
// takes it live as it is.
func (c *collector) count(scope, label, part, kind, request string, same, scheduled, goingLive bool) {
	c.diff.Total.add(kind)
	group := c.groups[scope]
	if group == nil {
		group = &Group{Scope: scope, Label: label}
		c.groups[scope] = group
	}
	group.Counts.add(kind)
	partKey := scope + "|" + part
	inPart := c.parts[partKey]
	if inPart == nil {
		inPart = &Part{Path: part}
		c.parts[partKey] = inPart
	}
	inPart.Counts.add(kind)
	if goingLive {
		c.diff.Total.GoingLive++
		group.GoingLive++
		inPart.GoingLive++
	}
	if request != "" {
		group.Pending, inPart.Pending = addOnce(group.Pending, request), addOnce(inPart.Pending, request)
		if same {
			c.diff.Total.Waiting++
			group.Waiting++
			inPart.Waiting++
		}
		if same && scheduled {
			c.diff.Total.Scheduled++
			group.Scheduled++
			inPart.Scheduled++
		}
	}
}

// typeOf says what kind of file a changed path is: theme, extension, language (a language pack), site (its
// definition), model, meta or file.
func (c *collector) typeOf(fp string) string {
	switch {
	case strings.HasPrefix(fp, "/themes/"):
		return "theme"
	case strings.HasPrefix(fp, "/extensions/"):
		return "extension"
	case strings.HasPrefix(fp, "/languages/"):
		return "language"
	case site.NameOf(fp) != "":
		return "site"
	case model.IsModelFile(fp) && c.siteOf(fp) != nil:
		return "model"
	case model.IsMetaFile(fp) && c.siteOf(fp) != nil:
		return "meta"
	}
	return "file"
}

// addOnce appends s to list unless it holds it already.
func addOnce(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}

// siteOf returns the site a path belongs to, or nil.
func (c *collector) siteOf(fp string) *site.Site {
	for _, sites := range c.sites {
		if contentSite := sites.ForResource(fp); contentSite != nil {
			return contentSite
		}
	}
	return nil
}

// scopeOf assigns a path to a group: site, the library, theme, extension, language or "other"; part is the
// area below it that can be published on its own. The definition of a site in the site store belongs to the site.
func (c *collector) scopeOf(fp string) (scope, label, part string) {
	if name := site.NameOf(fp); name != "" {
		return "site:" + name, name, fp
	}
	if rest, ok := strings.CutPrefix(fp, site.LibraryDir+"/"); ok {
		first := strings.SplitN(rest, "/", 2)[0]
		return "library", site.LibraryName, path.Join(site.LibraryDir, first)
	}
	if contentSite := c.siteOf(fp); contentSite != nil {
		relativePath, _ := contentSite.Rel(fp)
		first := strings.SplitN(strings.TrimPrefix(relativePath, "/"), "/", 2)[0]
		return "site:" + contentSite.Name, contentSite.Name, path.Join(contentSite.Root, first)
	}
	if rest, ok := strings.CutPrefix(fp, "/themes/"); ok {
		name := strings.SplitN(rest, "/", 2)[0]
		return "theme:" + name, name, "/themes/" + name
	}
	if rest, ok := strings.CutPrefix(fp, "/extensions/"); ok {
		name := strings.SplitN(rest, "/", 2)[0]
		return "extension:" + name, name, "/extensions/" + name
	}
	if rest, ok := strings.CutPrefix(fp, "/languages/"); ok {
		code := strings.SplitN(rest, "/", 2)[0]
		return "language:" + code, code, "/languages/" + code
	}
	return "other", "other", fp
}

func (c *collector) walk(ctx context.Context, n *dnode, prefix, kind string) error {
	ents, err := n.entries(ctx)
	if err != nil {
		return err
	}
	for _, entry := range ents {
		fp := path.Join(prefix, entry.name)
		if entry.dir {
			if err := c.walk(ctx, entry.child, fp, kind); err != nil {
				return err
			}
			continue
		}
		if err := c.addOne(ctx, fp, kind, entry.hash); err != nil {
			return err
		}
	}
	return nil
}

// addOne records a file that only one side has, with its hash: a new one (kind "added") or one that is gone.
func (c *collector) addOne(ctx context.Context, fp, kind, hash string) error {
	if kind == "deleted" {
		return c.add(ctx, fp, kind, hash, "")
	}
	return c.add(ctx, fp, kind, "", hash)
}

// compare compares two directories; identical hashes skip the whole subtree,
// so only directories with changes are loaded.
func (c *collector) compare(ctx context.Context, oldDir, newDir *dnode, prefix string) error {
	if oldDir != nil && newDir != nil && oldDir.hash == newDir.hash {
		return nil
	}
	oe, err := oldDir.entries(ctx)
	if err != nil {
		return err
	}
	ne, err := newDir.entries(ctx)
	if err != nil {
		return err
	}
	i, j := 0, 0
	for i < len(oe) || j < len(ne) {
		switch {
		case j >= len(ne) || (i < len(oe) && oe[i].key() < ne[j].key()): // only old: deleted
			if err := c.one(ctx, oe[i], prefix, "deleted"); err != nil {
				return err
			}
			i++
		case i >= len(oe) || ne[j].key() < oe[i].key(): // only new: added
			if err := c.one(ctx, ne[j], prefix, "added"); err != nil {
				return err
			}
			j++
		default: // in both
			if err := c.both(ctx, oe[i], ne[j], prefix); err != nil {
				return err
			}
			i, j = i+1, j+1
		}
	}
	return nil
}

// both records what differs in an entry that both trees have: a modified file, or the changes inside a directory.
func (c *collector) both(ctx context.Context, before, after dent, prefix string) error {
	switch {
	case before.hash == after.hash:
		return nil
	case after.dir:
		return c.compare(ctx, before.child, after.child, path.Join(prefix, after.name))
	default:
		return c.add(ctx, path.Join(prefix, after.name), "modified", before.hash, after.hash)
	}
}

// one records an entry that only one tree has, as kind: a file, or everything below a directory.
func (c *collector) one(ctx context.Context, e dent, prefix, kind string) error {
	fp := path.Join(prefix, e.name)
	if e.dir {
		return c.walk(ctx, e.child, fp, kind)
	}
	return c.addOne(ctx, fp, kind, e.hash)
}

func (c *collector) finish() *Diff {
	diff := c.diff
	scopes := make([]string, 0, len(c.groups))
	for s := range c.groups {
		scopes = append(scopes, s)
	}
	sort.Strings(scopes)
	diff.Groups = make([]Group, 0, len(scopes))
	for _, scope := range scopes {
		group := *c.groups[scope]
		group.Parts = group.Parts[:0]
		for k, pt := range c.parts {
			if strings.HasPrefix(k, scope+"|") {
				group.Parts = append(group.Parts, *pt)
			}
		}
		sort.Slice(group.Parts, func(i, j int) bool { return group.Parts[i].Path < group.Parts[j].Path })
		switch {
		case strings.HasPrefix(scope, "site:"):
			group.Publish = map[string]any{"sites": []string{group.Label}}
		default:
			paths := make([]string, 0, len(group.Parts))
			for _, pt := range group.Parts {
				if len(paths) < 50 {
					paths = append(paths, pt.Path)
				}
			}
			group.Publish = map[string]any{"paths": paths}
		}
		if len(group.Parts) == 1 && group.Parts[0].Counts == group.Counts &&
			(strings.HasPrefix(scope, "theme:") || strings.HasPrefix(scope, "extension:")) {
			group.Parts = nil // a theme or an extension is one piece
		}
		diff.Groups = append(diff.Groups, group)
	}
	sort.Slice(diff.Changes, func(i, j int) bool { return diff.Changes[i].Path < diff.Changes[j].Path })
	return diff
}

func newCollector(p *Publisher, limit int, base, against string, filter func(string) bool) *collector {
	if limit <= 0 {
		limit = 1000
	}
	return &collector{
		p: p, limit: limit, filter: filter, groups: map[string]*Group{}, parts: map[string]*Part{},
		diff: &Diff{Base: base, Against: against, Changes: []Change{}},
	}
}

// enrich adds title and URL to models: new states from read (working tree or blob), deleted ones from the store.
func (p *Publisher) enrich(ctx context.Context, d *Diff, src resource.Driver, siteOf func(string) *site.Site) {
	for i := range d.Changes {
		change := &d.Changes[i]
		if change.Type != "model" {
			continue
		}
		var data []byte
		if change.Kind != "deleted" && src != nil {
			if r, err := src.Get(ctx, change.Path); err == nil {
				data = r.Data
			}
		} else if change.hash != "" {
			data, _ = p.Store.GetBlob(ctx, change.hash)
		}
		if pageModel, err := model.Parse(change.Path, data); err == nil {
			change.Title, change.PageType = pageModel.Title, pageModel.Type
		}
		// the library has no pages, so nothing of it has a public address
		if contentSite := siteOf(change.Path); contentSite != nil && !contentSite.IsLibrary() {
			pub, ok := contentSite.PublicPath(change.Path)
			if ok && !strings.HasPrefix(path.Base(change.Path), "_") && !strings.Contains(pub, "/_") {
				change.URL = pub
			}
		}
	}
}

// ---- Entry points -----------------------------------------------------------------------

// Diff compares the working tree with a release (default: the active one). limit bounds
// the number of listed changes; the counters and groups are always complete.
func (p *Publisher) Diff(ctx context.Context, src resource.Driver, against string, limit int) (*Diff, error) {
	return p.diffWorking(ctx, src, against, limit, nil)
}

// DiffAt is Diff against the active release for the changes at resourcePath alone: the file, or what lies below the
// folder; the counters and groups count only them. The editor asks it whether the page it shows is live as saved.
func (p *Publisher) DiffAt(ctx context.Context, src resource.Driver, resourcePath string, limit int) (*Diff, error) {
	at, err := resource.Clean(resourcePath)
	if err != nil {
		return nil, err
	}
	return p.diffWorking(ctx, src, "", limit, func(fp string) bool {
		return at == "/" || fp == at || strings.HasPrefix(fp, at+"/")
	})
}

// diffWorking compares the working tree with a release (see Diff), the changes filter lets through (nil: all).
func (p *Publisher) diffWorking(
	ctx context.Context, src resource.Driver, against string, limit int, filter func(string) bool,
) (*Diff, error) {
	base, root, err := p.releaseRoot(ctx, against)
	if err != nil {
		return nil, err
	}
	work, err := p.scanAll(ctx, src)
	if err != nil {
		return nil, err
	}
	collect := newCollector(p, limit, base, "working tree", filter)
	if against == "" { // what waits for an approval, or is being prepared, goes live after the active release
		if collect.pending, err = p.pendingOf(ctx); err != nil {
			return nil, err
		}
		collect.preparing = p.preparingOf(base, root)
	}
	return p.diffWith(ctx, collect, p.storeNode(root), work, src)
}

// NameAuthors names who wrote each listed change of a comparison of the working tree with the active release
// (Change.Authors), from source: the journal of the working tree, or of the workspace compared (nil:
// Publisher.Authors). Without one, nobody can be told for any change. Editors see so which changes are their own, to
// publish them together, and which of them hold the work of others as well.
func (p *Publisher) NameAuthors(ctx context.Context, diff *Diff, source AuthorSource) error {
	if source == nil {
		source = p.Authors
	}
	now := p.now().UTC()
	for i := range diff.Changes {
		change := &diff.Changes[i]
		if source == nil {
			change.AuthorsUnknown = true
			continue
		}
		after := change.hash
		if change.Kind == "deleted" {
			after = ""
		}
		users, complete, err := source.Authors(ctx, change.Path, change.before, after, now)
		if err != nil {
			return err
		}
		change.Authors, change.AuthorsUnknown = users, !complete
	}
	return nil
}

// preparingOf tells which release being prepared to go live takes a changed file of the working tree live in another
// state than the active release (activeID, its root activeRoot) has, and whether that is the state of the working tree
// (workHash, "" for a deleted file): it was published, and goes live once the release is prepared (see prepare.go). The
// last release in the queue is asked, which the next publish builds on (see head). Nil while none is being prepared.
func (p *Publisher) preparingOf(
	activeID, activeRoot string,
) func(ctx context.Context, fp, workHash string) (string, bool, error) {
	head := p.preparing()
	if head == nil || head.ID == activeID || head.Root == activeRoot {
		return nil // nothing, or it went live just now, or it makes the live content anew
	}
	return func(ctx context.Context, fp, workHash string) (string, bool, error) {
		entry, err := p.fileAt(ctx, head.Root, fp)
		if err != nil {
			return "", false, err
		}
		if entry.Hash == workHash {
			return head.ID, true, nil
		}
		live, err := p.fileAt(ctx, activeRoot, fp)
		if err != nil || live.Hash == entry.Hash {
			return "", false, err // it takes the file live as it is live
		}
		return head.ID, false, nil
	}
}

// fileAt is entryAt for a file: a folder of that name counts as no file.
func (p *Publisher) fileAt(ctx context.Context, root, fp string) (TreeEntry, error) {
	entry, err := p.entryAt(ctx, root, fp)
	if entry.Dir {
		entry = TreeEntry{}
	}
	return entry, err
}

func (p *Publisher) diffNodes(
	ctx context.Context,
	oldRoot, newRoot *dnode,
	base, against string,
	limit int,
	filter func(string) bool,
	src resource.Driver,
) (*Diff, error) {
	return p.diffWith(ctx, newCollector(p, limit, base, against, filter), oldRoot, newRoot, src)
}

// diffWith compares two trees with the collector (see diffNodes).
func (p *Publisher) diffWith(
	ctx context.Context, collect *collector, oldRoot, newRoot *dnode, src resource.Driver,
) (*Diff, error) {
	collect.sites = []*site.Registry{p.sites(), p.sitesOfTree(ctx, oldRoot)}
	if src == nil { // two releases: their own sites first, those of the working tree for what lies in none of them
		collect.sites = []*site.Registry{p.sitesOfTree(ctx, newRoot), p.sitesOfTree(ctx, oldRoot), p.sites()}
	}
	if err := collect.compare(ctx, oldRoot, newRoot, "/"); err != nil {
		return nil, err
	}
	diff := collect.finish()
	p.enrich(ctx, diff, src, collect.siteOf)
	if src != nil {
		p.nameParts(ctx, diff, src, collect.siteOf)
	}
	if err := p.compareAccess(ctx, diff, collect.sites[0], oldRoot, newRoot, src); err != nil {
		return nil, err
	}
	return diff, nil
}

// compareAccess finds the pages and files of the sites that changed that other people may see in the newer state
// (newRoot; src: the working tree) than in the older one: a setting changed, or they moved (a file deleted in one
// place and added with the same content in another).
func (p *Publisher) compareAccess(
	ctx context.Context, diff *Diff, newSites *site.Registry, oldRoot, newRoot *dnode, src resource.Driver,
) error {
	diff.Access = []AccessChange{}
	if oldRoot == nil || oldRoot.hash == "" {
		return nil // nothing was live: nobody could see anything
	}
	changed := map[string]bool{}
	for _, group := range diff.Groups {
		if name, ok := strings.CutPrefix(group.Scope, "site:"); ok {
			changed[name] = true
		}
	}
	oldSites := p.sitesOfTree(ctx, oldRoot)
	oldSrc, newSrc := p.treeDriver(oldRoot), src
	if newSrc == nil {
		newSrc = p.treeDriver(newRoot)
	}
	for _, contentSite := range newSites.Sites() {
		oldSite := oldSites.Site(contentSite.Name)
		if !changed[contentSite.Name] || oldSite == nil { // a new site: nobody could see it before
			continue
		}
		before, err := p.Access.Index(ctx, oldSrc, oldSite)
		if err != nil {
			return err
		}
		after, err := p.Access.Index(ctx, newSrc, contentSite)
		if err != nil {
			return err
		}
		for _, change := range access.Compare(before, after, movedAddresses(diff.Changes, oldSite, contentSite)) {
			diff.Access = append(diff.Access, AccessChange{Site: contentSite.Name, Change: change})
		}
	}
	return nil
}

// treeDriver reads a stored tree as a file system; its revision is the hash of the tree, so that what is built of it
// can be kept (see access.Cache).
func (p *Publisher) treeDriver(n *dnode) resource.Driver {
	if n == nil || n.hash == "" {
		return EmptyReleaseDriver(p.Store)
	}
	return newReleaseDriver(p.Store, &Release{ID: "tree " + n.hash, Root: n.hash}, nil)
}

// movedAddresses finds the pages and files that moved within a site: the address after → the address before.
func movedAddresses(changes []Change, oldSite, newSite *site.Site) map[string]string {
	deleted := map[string]string{} // content hash → address before
	for _, change := range changes {
		if change.Kind == "deleted" && change.hash != "" && (change.Type == "model" || change.Type == "file") {
			if address, ok := siteAddress(oldSite, change.Path); ok {
				deleted[change.hash] = address
			}
		}
	}
	out := map[string]string{}
	for _, change := range changes {
		if change.Kind != "added" || change.hash == "" || (change.Type != "model" && change.Type != "file") {
			continue
		}
		if from, ok := deleted[change.hash]; ok {
			if address, ok := siteAddress(newSite, change.Path); ok {
				out[address] = from
			}
		}
	}
	return out
}

// siteAddress is the address of a page or file of a site.
func siteAddress(contentSite *site.Site, resourcePath string) (string, bool) {
	if model.IsModelFile(resourcePath) {
		return contentSite.PublicPath(resourcePath)
	}
	return contentSite.Rel(resourcePath)
}

// sitesOfTree returns the sites of the site store in a stored tree (none for an empty one).
func (p *Publisher) sitesOfTree(ctx context.Context, n *dnode) *site.Registry {
	if n != nil && n.hash != "" {
		if sites, err := site.Load(ctx, newReleaseDriver(p.Store, &Release{Root: n.hash}, nil), false); err == nil {
			return sites
		}
	}
	return site.Build(nil, false)
}

// Nothing as the base of DiffReleases compares a release with nothing at all: everything it holds counts as added.
const Nothing = "-"

// DiffReleases shows what a release changed compared with another one (default: its
// predecessor; Nothing: with nothing). If the predecessor no longer exists, everything counts as added.
func (p *Publisher) DiffReleases(ctx context.Context, id, base string, limit int) (*Diff, error) {
	release, err := p.Store.GetRelease(ctx, id)
	if err != nil {
		return nil, err
	}
	if base == "" {
		base = release.Parent
	}
	baseID, baseRoot := "", ""
	if base != "" && base != Nothing {
		if b, err := p.Store.GetRelease(ctx, base); err == nil {
			baseID, baseRoot = b.ID, b.Root
		} else if !errors.Is(err, ErrReleaseNotFound) {
			return nil, err
		}
	}
	return p.diffNodes(ctx, p.storeNode(baseRoot), p.storeNode(release.Root), baseID, release.ID, limit, nil, nil)
}

// releaseRoot returns ID and root hash: for id, otherwise for the active release ("" if none is active).
func (p *Publisher) releaseRoot(ctx context.Context, id string) (string, string, error) {
	if id == "" {
		live, err := p.activeID(ctx)
		if err != nil || live == "" {
			return "", "", err
		}
		id = live
	}
	release, err := p.Store.GetRelease(ctx, id)
	if err != nil {
		return "", "", err
	}
	return release.ID, release.Root, nil
}

// Text renders a diff like "git status" (for curl and consoles).
func (d *Diff) Text() string {
	var out strings.Builder
	fmt.Fprintf(
		&out,
		"%s against %s: %d added, %d modified, %d deleted\n",
		d.Against,
		orNone(d.Base),
		d.Total.Added,
		d.Total.Modified,
		d.Total.Deleted,
	)
	mark := map[string]string{"added": "A", "modified": "M", "deleted": "D"}
	for _, c := range d.Changes {
		fmt.Fprintf(&out, "%s  %s", mark[c.Kind], c.Path)
		if c.Title != "" {
			fmt.Fprintf(&out, "  (%s)", c.Title)
		}
		out.WriteByte('\n')
	}
	if d.Truncated {
		fmt.Fprintf(&out, "… more changes not listed (limit)\n")
	}
	for _, change := range d.Access { // who may see what on the live server
		fmt.Fprintf(&out, "access  %s:%s  %s → %s", change.Site, change.Path, change.Before, change.After)
		if change.Looser {
			out.WriteString("  (visible to more people)")
		}
		out.WriteByte('\n')
	}
	for _, group := range d.Groups {
		fmt.Fprintf(
			&out,
			"\n%s: %d added, %d modified, %d deleted  →  publish %v\n",
			group.Scope,
			group.Added,
			group.Modified,
			group.Deleted,
			group.Publish,
		)
	}
	return out.String()
}

func orNone(s string) string {
	if s == "" {
		return "(nothing live)"
	}
	return s
}
