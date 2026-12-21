package server

import (
	"context"
	"fmt"
	"sync"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/publish"
)

// SealerFactory opens the sealer of a program (see RegisterSealer) for the configuration of a server; rec is what the
// server records into (see package audit), nil on a live server. It returns nil where the server seals and checks
// nothing.
type SealerFactory func(ctx context.Context, cfg *config.Config, rec audit.Recorder) (publish.Sealer, error)

var (
	sealerMu sync.Mutex
	sealer   SealerFactory
)

// RegisterSealer makes the sealer of a program known, usually in the init function of its package (see
// publish.Sealer): the editorial server has every activation sealed before it writes it, and the live servers, the
// announcements to the subscribers, the plugins and the workspaces take a release that went live only with a seal that
// checks. A program has one; a second is a programming error.
func RegisterSealer(open SealerFactory) {
	sealerMu.Lock()
	defer sealerMu.Unlock()
	if sealer != nil || open == nil {
		panic("server: RegisterSealer called twice or without a factory")
	}
	sealer = open
}

// openSealer opens the sealer of the program; nil where it has none, or the configuration seals nothing.
func openSealer(ctx context.Context, cfg *config.Config, rec audit.Recorder) (publish.Sealer, error) {
	sealerMu.Lock()
	open := sealer
	sealerMu.Unlock()
	if open == nil {
		return nil, nil
	}
	opened, err := open(ctx, cfg, rec)
	if err != nil {
		return nil, fmt.Errorf("the seals of the releases: %w", err)
	}
	return opened, nil
}
