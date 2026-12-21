package audit

import (
	"context"
	"log/slog"
	"sync"

	"github.com/camus-cms/camus/internal/config"
)

// Factory opens the Recorder of a program for the configuration of a process (see Register). It reads its section of
// the configuration (see config.RegisterSection) and fails with a sentence that names what is wrong.
type Factory func(ctx context.Context, cfg *config.Config, log *slog.Logger) (Recorder, error)

var (
	factoryMu sync.Mutex
	factory   Factory
)

// Register makes the Recorder of a program known, usually in the init function of its package: Open opens it instead of
// Log. A program has one; a second is a programming error.
func Register(open Factory) {
	factoryMu.Lock()
	defer factoryMu.Unlock()
	if factory != nil || open == nil {
		panic("audit: Register called twice or without a factory")
	}
	factory = open
}

// Open opens the Recorder of the program for the configuration cfg: the one registered, else Log, which writes the
// events into log.
func Open(ctx context.Context, cfg *config.Config, log *slog.Logger) (Recorder, error) {
	factoryMu.Lock()
	open := factory
	factoryMu.Unlock()
	if open == nil {
		return Log{Logger: log}, nil
	}
	return open(ctx, cfg, log)
}
