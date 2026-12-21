package server

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/publish"
)

// The audit server reads the releases from the archive of the program where the configuration keeps one, else from
// the release store; the live servers only where the archive says so. An archive that cannot be opened stops them.
func TestTheServersReadTheArchive(t *testing.T) {
	cfg := &config.Config{}
	cfg.Publish.Dir = filepath.Join(t.TempDir(), "releases")
	kept, err := publish.NewFSStore(filepath.Join(t.TempDir(), "archive"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { archive = nil }()
	keeps := func(live bool) ArchiveFactory {
		return func(context.Context, *config.Config) (*Archive, error) {
			return &Archive{Releases: kept, Live: live}, nil
		}
	}
	for _, test := range []struct {
		open        ArchiveFactory
		audit, live bool // the archive is read
		err         string
	}{
		{open: nil},
		{open: func(context.Context, *config.Config) (*Archive, error) { return nil, nil }},
		{open: keeps(false), audit: true},
		{open: keeps(true), audit: true, live: true},
		{
			open: func(context.Context, *config.Config) (*Archive, error) {
				return nil, errors.New("the bucket is out of reach")
			},
			err: "the archive of the releases: the bucket is out of reach",
		},
	} {
		archive = test.open
		opened := &stores{cfg: cfg, services: cfg.BucketServices()}
		for _, server := range []struct {
			name     string
			open     func(context.Context) (publish.Store, error)
			archived bool
		}{{"audit", opened.auditReleases, test.audit}, {"live", opened.liveReleases, test.live}} {
			store, err := server.open(t.Context())
			switch {
			case test.err != "":
				if err == nil || !strings.Contains(err.Error(), test.err) {
					t.Errorf("%s: %v, want %s", server.name, err, test.err)
				}
			case err != nil:
				t.Fatal(err)
			case (store == kept) != server.archived:
				t.Errorf("%s: the archive is read: %v, want %v (%T)", server.name, store == kept, server.archived, store)
			}
		}
	}
}
