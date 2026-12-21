//go:build uitest

package main

import (
	"context"
	"io"
	"log/slog"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/audit/audittest"
	"github.com/camus-cms/camus/internal/config"
)

// Built with the tag uitest, for the tests of the editorial UI (see internal/ui/test/harness.js), Camus keeps the
// content of every save in memory, as an audit that keeps them would (see audit.ContentKeeper): the history of a page
// shows its saves then. The events go into the log, as without the tag.
func init() {
	audit.Register(func(_ context.Context, _ *config.Config, log *slog.Logger) (audit.Recorder, error) {
		return keeper{Log: audit.Log{Logger: log}, contents: &audittest.Keeper{}}, nil
	})
}

// keeper writes the events into the log, and keeps the contents in memory.
type keeper struct {
	audit.Log
	contents *audittest.Keeper
}

func (keeper) KeepsContent() bool { return true }

func (k keeper) Keep(ctx context.Context, sum string, content io.Reader) error {
	return k.contents.Keep(ctx, sum, content)
}

func (k keeper) Kept(ctx context.Context, sum string) (io.ReadCloser, error) {
	return k.contents.Kept(ctx, sum)
}
