package server

import (
	"context"
	"log/slog"
	"time"

	"github.com/camus-cms/camus/internal/trash"
)

// pruneTrash lets the deletions go that the trash kept long enough, at the start and every hour after; gone hears of
// each (see trash.Store.Prune).
func pruneTrash(ctx context.Context, store *trash.Store, gone func(context.Context, *trash.Item), log *slog.Logger) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if n, err := store.Prune(ctx, gone); err != nil {
			log.WarnContext(ctx, "removing the expired deletions from the trash failed", "err", err)
		} else if n > 0 {
			log.InfoContext(ctx, "expired deletions removed from the trash", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
