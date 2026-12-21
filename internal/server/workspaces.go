package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/workspace"
)

// liveBase returns what the workspaces stand on: the active release, read anew for every request (the active pointer
// only; its trees stay cached across releases), or an empty one while nothing is live. With a sealer, only one whose
// seal checks (see publish.ReleaseOf), and never an earlier one put back (see publish.PutBack): what a workspace
// publishes would take on what another release holds otherwise, or undo what went live after it.
func liveBase(store publish.Store, sealer publish.Sealer) func(ctx context.Context) (workspace.Base, error) {
	var mu sync.Mutex
	var current *publish.ReleaseDriver
	var live *publish.Activation // the activation current is live by
	trees := publish.NewTreeCache(0)
	return func(ctx context.Context) (workspace.Base, error) {
		activation, err := store.Active(ctx)
		if errors.Is(err, publish.ErrNoActive) {
			return publish.EmptyReleaseDriver(store), nil
		}
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		if current != nil && (live.Is(activation) || sealer == nil && live.ReleaseID == activation.ReleaseID) {
			return current, nil
		}
		var release *publish.Release
		if sealer != nil {
			last := live
			if last == nil { // nothing taken yet: the last activation of the history stands in for it
				if last, release, err = publish.LastSealed(ctx, store, sealer); err != nil {
					return nil, err
				}
			}
			switch {
			case publish.PutBack(activation, last) && current != nil:
				return current, nil // they stand on what went live after it
			case publish.PutBack(activation, last):
				activation = last
			case last == nil || !activation.Is(last):
				release = nil
			}
		}
		if release == nil {
			if release, err = publish.ReleaseOf(ctx, store, sealer, *activation); err != nil {
				return nil, err
			}
		}
		current, live = publish.ReleaseDriverOf(store, release, trees), activation
		return current, nil
	}
}

// enterWorkspace lets the pages of the editorial server (the preview, direct editing) show the workspace whoever looks
// at them works in, as the API reads and writes it (see admin.API.need).
func enterWorkspace(
	workspaces *workspace.Manager, policy *authz.Policy, log *slog.Logger, next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if who := policy.Authenticate(r); who != nil && !who.MustChangePassword {
			ctx, err := workspaces.Enter(r.Context(), who)
			if err != nil {
				log.ErrorContext(r.Context(), "the workspace cannot be read", "user", who.User, "err", err)
				http.Error(w, "the workspace you work in cannot be read", http.StatusServiceUnavailable)
				return
			}
			r = r.WithContext(ctx)
		}
		next.ServeHTTP(w, r)
	})
}
