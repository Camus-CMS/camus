package server

import (
	"context"
	"fmt"
	"sync"

	"github.com/camus-cms/camus/internal/admin"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/resource"
)

// AdditionFactory makes what a program adds to the editorial API (see RegisterAddition) for the configuration of an
// editorial server, which it reads its section of (see config.RegisterSection), and its API, whose exported fields its
// routes work with. private opens a storage of the editorial server for what it keeps, as the configuration names it
// (a directory, a bucket, a database; see config.Mount). It returns nil where the configuration adds nothing, and fails
// with a sentence that names what is wrong.
type AdditionFactory func(ctx context.Context, cfg *config.Config, api *admin.API, private PrivateStorage) (
	*admin.Addition, error)

// PrivateStorage opens a storage of the editorial server that holds no content, named so in its errors; the program
// gives the mount its defaults first (see config.Mount.DefaultDir).
type PrivateStorage func(ctx context.Context, name string, mount config.Mount) (resource.ReadWriter, error)

var (
	additionsMu sync.Mutex
	additions   []AdditionFactory
)

// RegisterAddition makes what a program adds to the editorial API known, usually in the init function of its package
// (see admin.Addition): routes of its own, what its part of the UI needs to know of who asks, work of its own while the
// server runs. A program may add several; its part of the UI it adds to the UI (see ui.Register).
func RegisterAddition(open AdditionFactory) {
	additionsMu.Lock()
	defer additionsMu.Unlock()
	if open == nil {
		panic("server: RegisterAddition called without a factory")
	}
	additions = append(additions, open)
}

// openAdditions makes the additions of the program for the configuration and api, and hands them to api; running runs
// their work until ctx ends.
func (b *builder) openAdditions(ctx context.Context, api *admin.API, running *sync.WaitGroup) error {
	additionsMu.Lock()
	factories := append([]AdditionFactory(nil), additions...)
	additionsMu.Unlock()
	for _, open := range factories {
		addition, err := open(ctx, b.cfg, api, b.stores.private)
		if err != nil {
			return err
		}
		if addition == nil {
			continue
		}
		if addition.Name == "" {
			return fmt.Errorf("an addition to the editorial API without a name")
		}
		api.Additions = append(api.Additions, *addition)
		if run := addition.Run; run != nil {
			running.Go(func() { run(ctx) })
		}
	}
	return nil
}
