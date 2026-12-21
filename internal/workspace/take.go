package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/journal"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
)

// errNoTree: a workspace without a working tree to take its changes into.
var errNoTree = errors.New("the changes of a workspace cannot be taken: there is no working tree")

// TreeChangedError refuses to take changes of a workspace into the working tree where that changed the file since the
// workspace first did: it holds neither what was live then nor what the workspace has, and taking the change would
// overwrite it (see Manager.Take), unless it is merged with it (see Manager.TakeMerged).
type TreeChangedError struct{ Paths []string }

func (e *TreeChangedError) Error() string {
	return fmt.Sprintf("%d file(s) changed in the working tree since the workspace changed them; "+
		"overwrite them or leave them out", len(e.Paths))
}

// takingKey marks the context of Take with the workspace whose changes go into the working tree: an exclusive
// workspace does not hold its own changes back (see Manager.Check).
type takingKey struct{}

// taking is a change that Take brings into the working tree.
type taking struct {
	path   string
	change change
	tree   string // the hash of the file in the working tree ("" where there is none)
	data   []byte // the content of a model or metadata, which the checks of the working tree read
}

// Take brings what the workspace name changed in paths (files or folders; none: everything) into the working tree,
// without publishing it, and drops it from the workspace: the working tree has it from then on, to be published from
// there, and the workspace shows what is live again. Where the working tree changed a file since the workspace first
// did, it refuses (TreeChangedError) unless overwrite. It writes through the checks and the audit of the working tree
// (see Tree), as whoever takes them, and carries over who wrote each change from the journal of the workspace into that
// of the working tree, so the four-eyes approval tells the same authors. It returns how many changes it took.
func (m *Manager) Take(ctx context.Context, name string, paths []string, overwrite bool) (int, error) {
	if m.Tree == nil {
		return 0, errNoTree
	}
	roots, err := cleanRoots(paths)
	if err != nil {
		return 0, err
	}
	view, err := m.View(ctx, name)
	if err != nil {
		return 0, err
	}
	files, err := view.layer.snapshot(ctx)
	if err != nil {
		return 0, err
	}
	var (
		todo    []taking
		changed []string
	)
	for resourcePath, ch := range files {
		if len(roots) > 0 && !within(resourcePath, roots) {
			continue
		}
		tree, err := m.treeHash(ctx, resourcePath)
		if err != nil {
			return 0, err
		}
		if tree != ch.Base && tree != ch.Hash {
			changed = append(changed, resourcePath)
		}
		todo = append(todo, taking{path: resourcePath, change: ch, tree: tree})
	}
	sort.Strings(changed)
	sort.Slice(todo, func(i, j int) bool { return todo[i].path < todo[j].path })
	if len(changed) > 0 && !overwrite {
		return 0, &TreeChangedError{Paths: changed}
	}
	// the checks lock the manager, which locks a layer in turn: they are asked before the layer is locked
	checking := context.WithValue(ctx, takingKey{}, name)
	for k := range todo {
		if err := m.checkTake(checking, view.layer, &todo[k]); err != nil {
			return 0, err
		}
	}
	return m.bringAll(ctx, view.layer, m.Journal(name), todo)
}

// Authors returns who wrote what the workspace name changed in paths (files or folders; none: everything), from its
// journal, as the four-eyes approval would name them; complete is false where it cannot tell for every change (see
// journal.Journal.Authors).
func (m *Manager) Authors(ctx context.Context, name string, paths []string) ([]string, bool, error) {
	byPath, err := m.ChangeAuthors(ctx, name, paths)
	if err != nil {
		return nil, false, err
	}
	var authors []string
	all := true
	for _, authorship := range byPath {
		authors, all = append(authors, authorship.Users...), all && authorship.Complete
	}
	return cleanNames(authors), all, nil
}

// Authorship is who wrote a change of a workspace, from its journal; Complete is false where it cannot tell (see
// journal.Journal.Authors).
type Authorship struct {
	Users    []string
	Complete bool
}

// ChangeAuthors returns who wrote each change of the workspace name in paths (files or folders; none: everything), by
// its path.
func (m *Manager) ChangeAuthors(ctx context.Context, name string, paths []string) (map[string]Authorship, error) {
	roots, err := cleanRoots(paths)
	if err != nil {
		return nil, err
	}
	view, err := m.View(ctx, name)
	if err != nil {
		return nil, err
	}
	files, err := view.layer.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	out, now := map[string]Authorship{}, time.Now().UTC()
	for resourcePath, ch := range files {
		if len(roots) > 0 && !within(resourcePath, roots) {
			continue
		}
		users, complete, err := m.Journal(name).Authors(ctx, resourcePath, ch.Base, ch.Hash, now)
		if err != nil {
			return nil, err
		}
		out[resourcePath] = Authorship{Users: cleanNames(users), Complete: complete}
	}
	return out, nil
}

// cleanRoots cleans the files and folders some changes are chosen by.
func cleanRoots(paths []string) ([]string, error) {
	roots := make([]string, 0, len(paths))
	for _, p := range paths {
		cleaned, err := resource.Clean(p)
		if err != nil {
			return nil, err
		}
		roots = append(roots, cleaned)
	}
	return roots, nil
}

// TreeSides returns the three states of a change of the workspace name that the working tree changed too since the
// workspace first changed it (see TreeChangedError), for merging them (see TakeMerged): Theirs is the version of the
// working tree. ErrNoConflict where the working tree has what was live then, or what the workspace has.
func (m *Manager) TreeSides(ctx context.Context, name, p string) (*Sides, error) {
	if m.Tree == nil {
		return nil, errNoTree
	}
	view, cleaned, ch, err := m.changeOf(ctx, name, p)
	if err != nil {
		return nil, err
	}
	tree, err := m.treeHash(ctx, cleaned)
	if err != nil {
		return nil, err
	}
	if tree == ch.Base || tree == ch.Hash {
		return nil, fmt.Errorf("%w: the working tree did not change %s", ErrNoConflict, cleaned)
	}
	return view.sides(ctx, cleaned, ch, tree, m.Tree.RW)
}

// TakeMerged brings the change of a file of the workspace name into the working tree as data, what the workspace's
// version and the working tree's were merged into (see TreeSides and package yamlmerge), and drops it from the
// workspace, as Take does. state is that of the TreeSides the merge was made from (ErrStale if either changed since).
// The journal of the working tree records the merge by whoever takes it, bringing in the work of those who wrote the
// workspace's version (journal.Entry.With), so the four-eyes approval names them as well; the audit of the working
// tree hears of it, and keeps what the merge wrote, as of any write.
func (m *Manager) TakeMerged(ctx context.Context, name, p string, data []byte, state string) error {
	if m.Tree == nil {
		return errNoTree
	}
	view, cleaned, ch, err := m.changeOf(ctx, name, p)
	if err != nil {
		return err
	}
	tree, err := m.treeHash(ctx, cleaned)
	if err != nil {
		return err
	}
	if tree == ch.Base || tree == ch.Hash || stateOf(tree, ch) != state {
		return fmt.Errorf("%w: %s", ErrStale, cleaned)
	}
	// the checks lock the manager, which locks a layer in turn: they are asked before the layer is locked
	if m.Tree.Check != nil {
		if err := m.Tree.Check(context.WithValue(ctx, takingKey{}, name), cleaned, data, false); err != nil {
			return err
		}
	}
	now := time.Now().UTC()
	with, complete, err := m.Journal(name).Authors(ctx, cleaned, ch.Base, ch.Hash, now)
	if err != nil {
		return err
	}
	if !complete {
		with = append(with, "")
	}
	lay := view.layer
	lay.mu.Lock()
	defer lay.mu.Unlock()
	if err := lay.load(ctx); err != nil {
		return err
	}
	if current, ok := lay.index.Files[cleaned]; !ok || current.Hash != ch.Hash || current.Base != ch.Base {
		return fmt.Errorf("%w: %s", ErrStale, cleaned)
	}
	if again, err := m.treeHash(ctx, cleaned); err != nil || again != tree {
		return errors.Join(err, fmt.Errorf("%w: %s", ErrStale, cleaned))
	}
	sum := sha256.Sum256(data)
	if merged := hex.EncodeToString(sum[:]); merged != tree {
		entry := journal.Entry{At: now, User: authz.UserFrom(ctx), Before: tree, After: merged, With: with}
		if err := m.Tree.Carrying(entry).Put(ctx, cleaned, data); err != nil {
			return err
		}
	}
	delete(lay.index.Files, cleaned)
	if err := lay.save(ctx); err != nil {
		return err // the working tree has it: taking it again drops it from the workspace
	}
	lay.forget(ctx, ch.Hash)
	return nil
}

// changeOf returns the view of the workspace name and its change of a file.
func (m *Manager) changeOf(ctx context.Context, name, p string) (*View, string, change, error) {
	view, err := m.View(ctx, name)
	if err != nil {
		return nil, "", change{}, err
	}
	cleaned, err := resource.Clean(p)
	if err != nil {
		return nil, "", change{}, err
	}
	ch, ok, err := view.layer.get(ctx, cleaned)
	if err != nil {
		return nil, "", change{}, err
	}
	if !ok {
		return nil, "", change{}, fmt.Errorf("%w: the workspace did not change %s", resource.ErrNotFound, cleaned)
	}
	return view, cleaned, ch, nil
}

// treeHash returns the hash of a file in the working tree ("" where there is none).
func (m *Manager) treeHash(ctx context.Context, resourcePath string) (string, error) {
	hash, err := m.Tree.Hash(ctx, m.Tree.RW, resourcePath)
	if errors.Is(err, resource.ErrNotFound) {
		return "", nil
	}
	return hash, err
}

// checkTake asks the checks of the working tree whether the change may be written there, as a request would write
// it: a model or metadata with its content, which it keeps for the write, any other file as a stream.
func (m *Manager) checkTake(ctx context.Context, lay *layer, item *taking) error {
	if item.tree == item.change.Hash {
		return nil // there is nothing to write
	}
	deleting := item.change.Hash == ""
	if !deleting && (model.IsModelFile(item.path) || model.IsMetaFile(item.path)) {
		stored, err := lay.store.Get(ctx, objectPath(item.change.Hash))
		if err != nil {
			return fmt.Errorf("the workspace lacks the content of %s: %w", item.path, err)
		}
		item.data = stored.Data
	}
	if m.Tree.Check == nil {
		return nil
	}
	return m.Tree.Check(ctx, item.path, item.data, deleting)
}

// bringAll brings the changes into the working tree and drops them from the workspace, those that are still as they
// were checked.
func (m *Manager) bringAll(ctx context.Context, lay *layer, changes *journal.Journal, todo []taking) (int, error) {
	lay.mu.Lock()
	defer lay.mu.Unlock()
	if err := lay.load(ctx); err != nil {
		return 0, err
	}
	var (
		gone   []string
		failed error
	)
	for _, item := range todo {
		now, ok := lay.index.Files[item.path]
		if !ok || now.Hash != item.change.Hash || now.Base != item.change.Base {
			continue // changed in the workspace meanwhile: it stays there
		}
		brought, err := m.bring(ctx, lay, changes, item)
		if err != nil {
			failed = err
			break
		}
		if brought {
			delete(lay.index.Files, item.path)
			gone = append(gone, item.change.Hash)
		}
	}
	if len(gone) == 0 {
		return 0, failed
	}
	if err := lay.save(ctx); err != nil {
		return 0, err // the working tree has them: taking them again drops them from the workspace
	}
	for _, hash := range gone {
		lay.forget(ctx, hash)
	}
	return len(gone), failed
}

// bring writes a change into the working tree, once the journal of the working tree has who wrote it: the changes
// that led to it in the workspace, and, where it overwrites what the working tree had, whoever takes it (who decided
// that). Without a complete chain in the workspace, nothing is made up: the change shows as one from outside. The
// audit of the working tree hears of it, by whoever takes it, and keeps its content (see journal.Writer.Carrying). A
// file that changed in the working tree since it was checked stays in the workspace (false).
func (m *Manager) bring(ctx context.Context, lay *layer, changes *journal.Journal, item taking) (bool, error) {
	tree, err := m.treeHash(ctx, item.path)
	if err != nil || tree != item.tree {
		return false, err
	}
	if tree == item.change.Hash { // the working tree has it already
		return true, nil
	}
	now := time.Now().UTC()
	chain, _, err := changes.Chain(ctx, item.path, item.change.Base, item.change.Hash, now)
	if err != nil {
		return false, err
	}
	var entries []journal.Entry
	if tree != item.change.Base {
		link := journal.Entry{At: now, User: authz.UserFrom(ctx), Before: tree, After: item.change.Base}
		entries = append(entries, link)
	}
	writer := m.Tree.Carrying(append(entries, chain...)...)
	switch {
	case item.change.Hash == "":
		if err := writer.Delete(ctx, item.path); err != nil && !errors.Is(err, resource.ErrNotFound) {
			return false, err
		}
		_ = m.Tree.RW.PruneEmptyDirs(ctx, item.path) // cosmetic: the folders left empty
	case item.data != nil:
		if err := writer.Put(ctx, item.path, item.data); err != nil {
			return false, err
		}
	default:
		file, err := resource.Open(ctx, lay.store, objectPath(item.change.Hash))
		if err != nil {
			return false, fmt.Errorf("the workspace lacks the content of %s: %w", item.path, err)
		}
		defer file.Close()
		if err := writer.PutStream(ctx, item.path, file, item.change.Hash); err != nil {
			return false, err
		}
	}
	return true, nil
}
