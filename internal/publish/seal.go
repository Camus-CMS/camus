package publish

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
)

// Sealer seals what goes live, where a program brings one (see server.RegisterSealer): the editorial server has every
// activation sealed before it writes it (see Sealed), and what serves the release that is live or builds on it (the
// live servers, the announcements to the subscribers, the plugins, the workspaces, the next release the editorial
// server builds, see Publisher.liveRelease) takes it only with a seal that checks (see ReleaseOf). Whoever can write
// the release store but cannot seal then makes no other release live, nor changes the one that is: its files and
// directories are named by their hashes, and the seal names the hashes of its trees.
type Sealer interface {
	// Seal returns the seal of an activation of the release (Activation.Seal), or an error where the program does not
	// seal it; the activation is not written then. Before it returns, it may keep the release elsewhere as well.
	Seal(ctx context.Context, activation Activation, release *Release) (string, error)
	// Check returns nil where the seal of the activation was made for it and for the release, and an error that says
	// why not otherwise.
	Check(ctx context.Context, activation Activation, release *Release) error
}

// ErrUnsealed is the error of an activation without a seal that checks (see ReleaseOf).
var ErrUnsealed = errors.New("the activation has no seal that checks")

// Sealed is the store with every activation sealed by sealer before it is written (see Sealer); the store itself
// without a sealer. In the editorial server it lies below Audited: an activation is recorded, then sealed, then
// written.
func Sealed(store Store, sealer Sealer) Store {
	if sealer == nil {
		return store
	}
	return &sealedStore{Store: store, sealer: sealer}
}

type sealedStore struct {
	Store
	sealer Sealer
}

// Activate seals the activation with the release the store holds, then writes it.
func (s *sealedStore) Activate(ctx context.Context, activation Activation) error {
	release, err := s.Store.GetRelease(ctx, activation.ReleaseID)
	if err != nil {
		return err
	}
	if activation.Seal, err = s.sealer.Seal(ctx, activation, release); err != nil {
		return fmt.Errorf("seal: %w", err)
	}
	return s.Store.Activate(ctx, activation)
}

// SetUpcoming refuses releases prepared ahead: the seal names an activation the editorial server makes (see
// upcoming.go). It removes them.
func (s *sealedStore) SetUpcoming(ctx context.Context, upcoming []Upcoming) error {
	if len(upcoming) > 0 {
		return ErrSealedAhead
	}
	return s.Store.SetUpcoming(ctx, nil)
}

// PutBlobStream streams the blob where the store can (see BlobStreamer), else reads it whole.
func (s *sealedStore) PutBlobStream(ctx context.Context, content io.Reader) (string, error) {
	if streamer, ok := s.Store.(BlobStreamer); ok {
		return streamer.PutBlobStream(ctx, content)
	}
	data, err := io.ReadAll(content)
	if err != nil {
		return "", err
	}
	return s.Store.PutBlob(ctx, data)
}

// ReleaseOf reads the release an activation makes live, and with a sealer only where the seal of the activation checks
// with it (ErrUnsealed, with the reason, otherwise). The release it returns is the one checked: whoever serves it reads
// it from there (see ReleaseDriverOf), not from the store once more.
func ReleaseOf(ctx context.Context, store Store, sealer Sealer, activation Activation) (*Release, error) {
	release, err := store.GetRelease(ctx, activation.ReleaseID)
	if err != nil || sealer == nil {
		return release, err
	}
	if err := sealer.Check(ctx, activation, release); err != nil {
		return nil, fmt.Errorf("%w: the activation of %s at %s: %w", ErrUnsealed, activation.ReleaseID,
			activation.At.UTC().Format("2006-01-02T15:04:05.999999999Z"), err)
	}
	return release, nil
}

// ErrPutBack is the error of an activation earlier than one that went live after it: one put back (see PutBack).
var ErrPutBack = errors.New("it is not later than an activation that went live after it: an earlier one was put back")

// PutBack reports whether active, the activation the store makes live, is an earlier one put back: not later than
// last, the one taken before it (or, where none was, the one LastSealed returns), and not that one. A rollback goes
// live as an activation of its own, at its time, so nothing that goes live through Camus is earlier than what went live
// before it.
func PutBack(active, last *Activation) bool {
	return last != nil && !active.Is(last) && !active.At.After(last.At)
}

// NewestFirst is optional for a Store whose history is long to read whole (see LastSealed): it hands fn its
// activations from the newest back, by their time, until fn returns false or an error.
type NewestFirst interface {
	NewestFirst(ctx context.Context, fn func(Activation) (bool, error)) error
}

// LastSealed returns the last activation of the history of the store whose seal checks with its release, and that
// release as ReleaseOf returns it; nil without a sealer, or where none does. Whatever takes what is live with a sealer
// takes no activation earlier than the one it took before, and, where it took none yet, none earlier than this one (see
// PutBack): the history holds every activation, so one put back as the one that is live is earlier than its last. Only
// whoever cuts the history short as well goes unnoticed, unless the history lies where nobody can shorten it.
func LastSealed(ctx context.Context, store Store, sealer Sealer) (*Activation, *Release, error) {
	if sealer == nil {
		return nil, nil, nil
	}
	var last *Activation
	var release *Release
	try := func(activation Activation) (bool, error) {
		read, err := ReleaseOf(ctx, store, sealer, activation)
		switch {
		case errors.Is(err, ErrUnsealed), errors.Is(err, ErrReleaseNotFound):
			return true, nil // on to the one before it
		case err != nil:
			return false, err
		}
		last, release = &activation, read
		return false, nil
	}
	if newest, ok := store.(NewestFirst); ok {
		if err := newest.NewestFirst(ctx, try); err != nil {
			return nil, nil, err
		}
		return last, release, nil
	}
	history, err := store.History(ctx)
	if err != nil {
		return nil, nil, err
	}
	slices.SortStableFunc(history, func(a, b Activation) int { return b.At.Compare(a.At) })
	for _, activation := range history {
		more, err := try(activation)
		if err != nil {
			return nil, nil, err
		}
		if !more {
			break
		}
	}
	return last, release, nil
}
