package workspace

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/journal"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// Choices keeps which workspace each person works in (one of their user settings): "" for the working tree.
type Choices interface {
	Workspace(ctx context.Context, user string) (string, error)
	SetWorkspace(ctx context.Context, user, name string) error
}

// Manager keeps the workspaces in a storage of their own (configured like the drafts, not mounted into the virtual
// file system), one folder each:
//
//	/<name>/workspace.yaml   the definition (see Workspace)
//	/<name>/index.json       what the workspace changed (see View)
//	/<name>/objects/…        the content of its files, by hash
//	/<name>/journal/…        who changed which of its files (see package journal), for the four-eyes approval
//
// The editorial server runs once (active/passive), so the manager keeps what it read in memory.
type Manager struct {
	Store resource.ReadWriter
	// Sites are the sites of the working tree; a workspace names one.
	Sites site.Provider
	// Live returns the active release, which a workspace stands on.
	Live    func(ctx context.Context) (Base, error)
	Choices Choices
	// Wrap builds what a request inside a workspace reads and writes it through: guarded with the checks of the working
	// tree (see admin.API.Guarded) and raw, with every change recorded in changes, the journal of the workspace.
	Wrap func(view *View, changes *journal.Journal) (guarded, raw resource.ReadWriter)
	// Tree is the working tree as requests write it: checked, with every change recorded in its journal and told to the
	// audit. Take brings changes of a workspace into it, through it.
	Tree *journal.Writer
	// Audit hears of what the journals of the workspaces record besides the writes (see journal.Writer.Note), and,
	// where it is a journal.Witness, vouches for their entries.
	Audit audit.Recorder

	mu       sync.Mutex
	defs     map[string]*Workspace // nil until they are read
	layers   map[string]*layer
	journals map[string]*journal.Journal
	current  map[string]string // user → workspace, as Choices has it
}

const definitionFile = "/workspace.yaml"

func (m *Manager) storage(name string) prefixed { return prefixed{rw: m.Store, prefix: "/" + name} }

// load reads the definitions once. The caller holds mu.
func (m *Manager) load(ctx context.Context) error {
	if m.defs != nil {
		return nil
	}
	entries, err := m.Store.List(ctx, "/")
	if err != nil && !errors.Is(err, resource.ErrNotFound) {
		return err
	}
	defs := map[string]*Workspace{}
	for _, entry := range entries {
		if !entry.IsDir || !ValidName(entry.Name) {
			continue
		}
		stored, err := m.Store.Get(ctx, "/"+entry.Name+definitionFile)
		if errors.Is(err, resource.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		var w Workspace
		if err := yaml.Unmarshal(stored.Data, &w); err != nil {
			return fmt.Errorf("workspace %s: %w", entry.Name, err)
		}
		w.Name = entry.Name
		defs[w.Name] = &w
	}
	m.defs = defs
	return nil
}

func clone(workspace *Workspace) *Workspace {
	copied := *workspace
	copied.Paths = slices.Clone(workspace.Paths)
	copied.Users = slices.Clone(workspace.Users)
	copied.Groups = slices.Clone(workspace.Groups)
	copied.Roles = slices.Clone(workspace.Roles)
	copied.Managers = workspace.Managers.clone()
	copied.Reviewers = workspace.Reviewers.clone()
	return &copied
}

// List returns the workspaces, by title.
func (m *Manager) List(ctx context.Context) ([]*Workspace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.load(ctx); err != nil {
		return nil, err
	}
	out := make([]*Workspace, 0, len(m.defs))
	for _, w := range m.defs {
		out = append(out, clone(w))
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := strings.ToLower(out[i].Title), strings.ToLower(out[j].Title); a != b {
			return a < b
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Get returns a workspace (ErrNotFound if there is none of that name).
func (m *Manager) Get(ctx context.Context, name string) (*Workspace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.load(ctx); err != nil {
		return nil, err
	}
	w := m.defs[name]
	if w == nil {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	return clone(w), nil
}

// Create defines a new workspace; by is who does. Without a name it gets one made of its title (see NameOf), with a
// number behind it while another workspace has it ("blog-2").
func (m *Manager) Create(ctx context.Context, space *Workspace, by string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.load(ctx); err != nil {
		return err
	}
	if space.Name == "" {
		base := NameOf(space.Title)
		space.Name = base
		for n := 2; m.defs[space.Name] != nil; n++ {
			space.Name = numbered(base, n)
		}
	}
	if err := space.normalize(m.Sites.Registry()); err != nil {
		return err
	}
	if m.defs[space.Name] != nil {
		return fmt.Errorf("%w: %s", ErrExists, space.Name)
	}
	space.CreatedBy, space.Created = by, time.Now().UTC().Truncate(time.Second)
	return m.write(ctx, space)
}

// Update changes the definition of a workspace. Its site stays while it has changes: they belong to that site.
func (m *Manager) Update(ctx context.Context, space *Workspace) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.load(ctx); err != nil {
		return err
	}
	old := m.defs[space.Name]
	if old == nil {
		return fmt.Errorf("%w: %s", ErrNotFound, space.Name)
	}
	if err := space.normalize(m.Sites.Registry()); err != nil {
		return err
	}
	if space.Site != old.Site {
		files, err := m.layer(space.Name).snapshot(ctx)
		if err != nil {
			return err
		}
		if len(files) > 0 {
			return fmt.Errorf("%w: the workspace has changes in the site %q; publish or discard them first", ErrInvalid,
				old.Site)
		}
	}
	space.CreatedBy, space.Created = old.CreatedBy, old.Created
	return m.write(ctx, space)
}

// write stores a definition. The caller holds mu.
func (m *Manager) write(ctx context.Context, space *Workspace) error {
	data, err := yaml.Marshal(space)
	if err != nil {
		return err
	}
	if err := m.storage(space.Name).Put(ctx, definitionFile, data); err != nil {
		return err
	}
	m.defs[space.Name] = clone(space)
	return nil
}

// Delete removes a workspace with all its changes; they are gone (what was published is live).
func (m *Manager) Delete(ctx context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.load(ctx); err != nil {
		return err
	}
	if m.defs[name] == nil {
		return fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	storage := m.storage(name)
	var files []string
	err := resource.WalkFiles(ctx, m.Store, storage.prefix, func(p string) error {
		files = append(files, p)
		return nil
	})
	if err != nil {
		return err
	}
	// the definition last: whatever stops the deletion leaves a workspace that can be deleted again
	definition := storage.prefix + definitionFile
	files = append(slices.DeleteFunc(files, func(p string) bool { return p == definition }), definition)
	for _, p := range files {
		if err := m.Store.Delete(ctx, p); err != nil && !errors.Is(err, resource.ErrNotFound) {
			return err
		}
	}
	if pruner, ok := m.Store.(resource.DirPruner); ok {
		_ = pruner.PruneEmptyDirs(ctx, storage.prefix)
	}
	delete(m.defs, name)
	delete(m.layers, name)
	delete(m.journals, name)
	return nil
}

// layer returns the changes of a workspace. The caller holds mu.
func (m *Manager) layer(name string) *layer {
	if m.layers == nil {
		m.layers = map[string]*layer{}
	}
	l := m.layers[name]
	if l == nil {
		l = &layer{store: m.storage(name)}
		m.layers[name] = l
	}
	return l
}

// Journal returns the journal of a workspace: who changed which of its files (a publish.AuthorSource).
func (m *Manager) Journal(name string) *journal.Journal {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.journals == nil {
		m.journals = map[string]*journal.Journal{}
	}
	j := m.journals[name]
	if j == nil {
		j = journal.New(prefixed{rw: m.Store, prefix: "/" + name + "/journal"})
		j.Witnessed(journal.WitnessOf(m.Audit), name)
		m.journals[name] = j
	}
	return j
}

// View returns a workspace as it is now: on the release that is live, with the changes that went live in the
// meantime dropped (see settle).
func (m *Manager) View(ctx context.Context, name string) (*View, error) {
	m.mu.Lock()
	if err := m.load(ctx); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	space := m.defs[name]
	if space == nil {
		m.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	space, lay := clone(space), m.layer(name)
	m.mu.Unlock()
	base, err := m.Live(ctx)
	if err != nil {
		return nil, fmt.Errorf("the live state, which the workspace stands on: %w", err)
	}
	if err := lay.settle(ctx, base); err != nil {
		return nil, err
	}
	return &View{workspace: space, layer: lay, base: base, sites: m.Sites.Registry()}, nil
}

// Current returns the workspace a person works in ("": the working tree), as they chose it; it may be gone since.
func (m *Manager) Current(ctx context.Context, user string) (string, error) {
	m.mu.Lock()
	name, ok := m.current[user]
	m.mu.Unlock()
	if ok || m.Choices == nil {
		return name, nil
	}
	name, err := m.Choices.Workspace(ctx, user)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	if m.current == nil {
		m.current = map[string]string{}
	}
	m.current[user] = name
	m.mu.Unlock()
	return name, nil
}

// Choose makes who work in the workspace name from now on ("": in the working tree).
func (m *Manager) Choose(ctx context.Context, who *authz.Principal, name string) error {
	if name != "" {
		w, err := m.Get(ctx, name)
		if err != nil {
			return err
		}
		if !m.MayEnter(w, who) {
			return ErrNotMember
		}
	}
	if m.Choices == nil {
		return errors.New("workspaces cannot be chosen: there are no user settings")
	}
	if err := m.Choices.SetWorkspace(ctx, who.User, name); err != nil {
		return err
	}
	m.mu.Lock()
	if m.current == nil {
		m.current = map[string]string{}
	}
	m.current[who.User] = name
	m.mu.Unlock()
	return nil
}

// Entered returns the workspace who works in, if they still may (nil: the working tree).
func (m *Manager) Entered(ctx context.Context, who *authz.Principal) (*Workspace, error) {
	if who == nil || who.User == "" {
		return nil, nil
	}
	name, err := m.Current(ctx, who.User)
	if err != nil || name == "" {
		return nil, err
	}
	space, err := m.Get(ctx, name)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil || !m.MayEnter(space, who) {
		return nil, err
	}
	return space, nil
}

// MayEnter says whether who may work in the workspace w (see Workspace.MayEnter), where they see its site: a site with
// people of its own takes nobody else in (see site.Site.Admits), and who publishes it there are its managers (see
// site.Site.Publishes).
func (m *Manager) MayEnter(w *Workspace, who *authz.Principal) bool {
	contentSite := m.Sites.Registry().Site(w.Site)
	if contentSite == nil {
		return w.MayEnter(who, who.Has(rolePublisher))
	}
	return contentSite.Admits(who) && w.MayEnter(who, contentSite.Publishes(who))
}

// Sees says whether who sees the site of the workspace w (one that is gone: yes).
func (m *Manager) Sees(w *Workspace, who *authz.Principal) bool {
	contentSite := m.Sites.Registry().Site(w.Site)
	return contentSite == nil || contentSite.Admits(who)
}

// Enter returns the context of a request of who inside the workspace they work in, if they do (see Switch, From): it
// reads and writes that workspace from then on. An error means the request cannot be served: it must not fall back to
// the working tree unnoticed.
func (m *Manager) Enter(ctx context.Context, who *authz.Principal) (context.Context, error) {
	w, err := m.Entered(ctx, who)
	if err != nil || w == nil {
		return ctx, err
	}
	return m.EnterWorkspace(ctx, w.Name)
}

// EnterWorkspace returns ctx inside the workspace name, whoever asks (the server itself, or a request already
// allowed in).
func (m *Manager) EnterWorkspace(ctx context.Context, name string) (context.Context, error) {
	view, err := m.View(ctx, name)
	if err != nil {
		return ctx, err
	}
	guarded, raw := m.Wrap(view, m.Journal(name))
	inside := &entered{workspace: view.workspace, view: view, guarded: guarded, raw: raw}
	return context.WithValue(ctx, enteredKey{}, inside), nil
}

// Check is asked before a file of the working tree is written or deleted (see journal.Writer.Check): a path that an
// exclusive workspace holds is refused (ErrLocked) to whoever asks. The server itself (nobody signed in) may: it
// brings what a workspace published into the working tree. So may an exclusive workspace whose changes are taken into
// the working tree (see Take).
func (m *Manager) Check(ctx context.Context, resourcePath string, _ []byte, _ bool) error {
	if authz.PrincipalFrom(ctx) == nil {
		return nil
	}
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return nil //nolint:nilerr // the store refuses the path itself
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.load(ctx); err != nil {
		return err
	}
	sites := m.Sites.Registry()
	taking, _ := ctx.Value(takingKey{}).(string)
	for _, w := range m.defs {
		if w.Exclusive && w.Name != taking && w.Covers(sites, cleaned) {
			return fmt.Errorf("%w (%s): %s", ErrLocked, w.Title, cleaned)
		}
	}
	return nil
}

// Change is a file a workspace changed.
type Change struct {
	Path string `json:"path"`
	// Kind against what is live now: added, modified or deleted.
	Kind string `json:"kind"`
	// Conflict: it went live in another state since the workspace first changed it; publishing would overwrite that.
	Conflict bool      `json:"conflict,omitempty"`
	At       time.Time `json:"at"`
	By       string    `json:"by,omitempty"`
}

// Changes returns what the workspace changed, by path.
func (v *View) Changes(ctx context.Context) ([]Change, error) {
	files, err := v.layer.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Change, 0, len(files))
	for resourcePath, ch := range files {
		live, err := liveHash(ctx, v.base, resourcePath)
		if err != nil {
			return nil, err
		}
		kind := "modified"
		switch {
		case ch.Hash == "":
			kind = "deleted"
		case live == "":
			kind = "added"
		}
		out = append(out, Change{
			Path: resourcePath, Kind: kind, Conflict: live != ch.Base && live != ch.Hash, At: ch.At, By: ch.By,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// Conflicts returns the files that went live in another state since the workspace first changed them.
func (v *View) Conflicts(ctx context.Context) ([]string, error) {
	changes, err := v.Changes(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, c := range changes {
		if c.Conflict {
			out = append(out, c.Path)
		}
	}
	return out, nil
}

// Discard takes back what the workspace changed in paths (files or folders; none: everything): there it shows what is
// live again. It returns how many changes it took back.
func (v *View) Discard(ctx context.Context, paths []string) (int, error) {
	var cleaned []string
	for _, p := range paths {
		c, err := resource.Clean(p)
		if err != nil {
			return 0, err
		}
		cleaned = append(cleaned, c)
	}
	lay := v.layer
	lay.mu.Lock()
	defer lay.mu.Unlock()
	if err := lay.load(ctx); err != nil {
		return 0, err
	}
	var gone []string
	for p, c := range lay.index.Files {
		if len(cleaned) == 0 || within(p, cleaned) {
			delete(lay.index.Files, p)
			gone = append(gone, c.Hash)
		}
	}
	if len(gone) == 0 {
		return 0, nil
	}
	if err := lay.save(ctx); err != nil {
		return 0, err
	}
	for _, hash := range gone {
		lay.forget(ctx, hash)
	}
	return len(gone), nil
}

// resolve settles the conflict of a file (see Manager.Resolve).
func (v *View) resolve(ctx context.Context, cleaned string, keep bool) error {
	lay := v.layer
	lay.mu.Lock()
	defer lay.mu.Unlock()
	if err := lay.load(ctx); err != nil {
		return err
	}
	ch, ok := lay.index.Files[cleaned]
	if !ok {
		return fmt.Errorf("%w: the workspace did not change %s", resource.ErrNotFound, cleaned)
	}
	live, err := liveHash(ctx, v.base, cleaned)
	if err != nil {
		return err
	}
	if keep && live != ch.Hash {
		ch.Base = live
		lay.index.Files[cleaned] = ch
	} else {
		delete(lay.index.Files, cleaned)
	}
	if err := lay.save(ctx); err != nil {
		return err
	}
	if !keep || live == ch.Hash {
		lay.forget(ctx, ch.Hash)
	}
	return nil
}

// Paths returns the files the workspace changed.
func (v *View) Paths(ctx context.Context) ([]string, error) {
	files, err := v.layer.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(files))
	for p := range files {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}
