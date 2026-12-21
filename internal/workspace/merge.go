package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/journal"
	"github.com/camus-cms/camus/internal/resource"
)

// Errors of settling a conflict.
var (
	// ErrNoConflict means the file is in no conflict (see Change.Conflict).
	ErrNoConflict = errors.New("the change is in no conflict")
	// ErrStale means the conflict is another one than it was when it was looked at: look at it again.
	ErrStale = errors.New("the conflict changed since it was looked at")
)

// Sides is a conflict of a file in its three states, for merging it (see Manager.Merge): what was live when the
// workspace first changed it (Base), the workspace's version (Ours) and what is live now (Theirs; the working tree's
// version, for Manager.TakeMerged), each nil where there is no file in that state.
type Sides struct {
	Base, Ours, Theirs []byte
	// BaseKnown says whether the content of Base is known: it is gone with the releases that held it.
	BaseKnown bool
	// State names the conflict as it was read; Merge refuses to settle another one (ErrStale).
	State string
}

// stateOf names a conflict: the other version (what is live, or the working tree's), and the change of the workspace.
func stateOf(other string, ch change) string { return other + ":" + ch.Base + ":" + ch.Hash }

// Sides returns the three states of a file in conflict.
func (v *View) Sides(ctx context.Context, p string) (*Sides, error) {
	cleaned, err := resource.Clean(p)
	if err != nil {
		return nil, err
	}
	ch, ok, err := v.layer.get(ctx, cleaned)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: the workspace did not change %s", resource.ErrNotFound, cleaned)
	}
	live, err := liveHash(ctx, v.base, cleaned)
	if err != nil {
		return nil, err
	}
	if live == ch.Base || live == ch.Hash {
		return nil, fmt.Errorf("%w: %s", ErrNoConflict, cleaned)
	}
	return v.sides(ctx, cleaned, ch, live, v.base)
}

// sides reads the three states of a change of the workspace that another version changed too: what the workspace
// stood on, its version, and the other one, with the hash other, from where.
func (v *View) sides(
	ctx context.Context, cleaned string, ch change, other string, where resource.Driver,
) (*Sides, error) {
	sides := &Sides{State: stateOf(other, ch), BaseKnown: true}
	if ch.Hash != "" {
		stored, err := v.layer.store.Get(ctx, objectPath(ch.Hash))
		if err != nil {
			return nil, fmt.Errorf("the workspace lacks the content of %s: %w", cleaned, err)
		}
		sides.Ours = stored.Data
	}
	if other != "" {
		loaded, err := where.Get(ctx, cleaned)
		if err != nil {
			return nil, err
		}
		sides.Theirs = loaded.Data
	}
	if ch.Base != "" {
		switch data, err := v.base.Blob(ctx, ch.Base); {
		case errors.Is(err, resource.ErrNotFound):
			sides.BaseKnown = false
		case err != nil:
			return nil, err
		default:
			sides.Base = data
		}
	}
	return sides, nil
}

// Resolve settles the conflict of a file of the workspace name: keep (true) keeps the workspace's version, which then
// goes live over the other one, and the journal of the workspace records that whoever keeps it decided so (see
// relink); else the workspace gives its change up and shows the live state.
func (m *Manager) Resolve(ctx context.Context, name, p string, keep bool) error {
	view, err := m.View(ctx, name)
	if err != nil {
		return err
	}
	cleaned, err := resource.Clean(p)
	if err != nil {
		return err
	}
	ch, ok, err := view.layer.get(ctx, cleaned)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: the workspace did not change %s", resource.ErrNotFound, cleaned)
	}
	live, err := liveHash(ctx, view.base, cleaned)
	if err != nil {
		return err
	}
	if keep && live != ch.Base && live != ch.Hash {
		if err := m.relink(ctx, name, cleaned, ch, live); err != nil {
			return err
		}
	}
	return view.resolve(ctx, cleaned, keep)
}

// Merge settles the conflict of a file of the workspace name with data, what the versions of the workspace and of
// the live state were merged into (see package yamlmerge): data becomes the workspace's version, written through the
// checks of the workspace, and it stands on what is live now, so publishing it overwrites nothing that is not in it.
// state is that of the Sides the merge was made from (ErrStale if the conflict is another one now). The journal of the
// workspace records who wrote it: those who wrote the workspace's version, and whoever merges (see relink).
func (m *Manager) Merge(ctx context.Context, name, p string, data []byte, state string) error {
	view, err := m.View(ctx, name)
	if err != nil {
		return err
	}
	cleaned, err := resource.Clean(p)
	if err != nil {
		return err
	}
	ch, ok, err := view.layer.get(ctx, cleaned)
	if err != nil {
		return err
	}
	live, err := liveHash(ctx, view.base, cleaned)
	if err != nil {
		return err
	}
	if !ok || live == ch.Base || live == ch.Hash || stateOf(live, ch) != state {
		return fmt.Errorf("%w: %s", ErrStale, cleaned)
	}
	changes := m.Journal(name)
	if err := m.relink(ctx, name, cleaned, ch, live); err != nil {
		return err
	}
	_, raw := m.Wrap(view, changes)
	if err := raw.Put(ctx, cleaned, data); err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	return view.standOn(ctx, cleaned, hex.EncodeToString(sum[:]), live)
}

// standOn makes the change of a file stand on live, if the workspace holds the content hash there (else somebody wrote
// it meanwhile, and its conflict stays): it is no conflict any more, and no change at all where it is what is live.
func (v *View) standOn(ctx context.Context, cleaned, hash, live string) error {
	lay := v.layer
	lay.mu.Lock()
	defer lay.mu.Unlock()
	if err := lay.load(ctx); err != nil {
		return err
	}
	ch, ok := lay.index.Files[cleaned]
	if !ok || ch.Hash != hash {
		return nil
	}
	if live == hash {
		delete(lay.index.Files, cleaned)
	} else {
		ch.Base = live
		lay.index.Files[cleaned] = ch
	}
	if err := lay.save(ctx); err != nil {
		return err
	}
	if live == hash {
		lay.forget(ctx, hash)
	}
	return nil
}

// relink lets the chain of changes that led the workspace name to its version of a file start at what is live now,
// which went live otherwise since the workspace first changed the file, where the workspace keeps its version over it
// (a conflict kept or merged): it records that chain again in its journal, after a change from what is live to what
// the workspace stood on by whoever keeps it, and the audit hears of them (see journal.Writer.Note). So the four-eyes
// approval tells, for the change over what is live, those who wrote the workspace's version and whoever decided to
// keep it over the other one. A chain that is not complete stays so.
func (m *Manager) relink(ctx context.Context, name, cleaned string, ch change, live string) error {
	changes := m.Journal(name)
	now := time.Now().UTC()
	chain, _, err := changes.Chain(ctx, cleaned, ch.Base, ch.Hash, now)
	if err != nil {
		return err
	}
	link := journal.Entry{At: now, User: authz.UserFrom(ctx), Before: live, After: ch.Base}
	noting := &journal.Writer{Journal: changes, Audit: m.Audit, Workspace: name}
	return noting.Note(ctx, cleaned, append([]journal.Entry{link}, chain...)...)
}
