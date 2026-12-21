package server

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
)

// stores opens what the servers share outside the working tree: the releases, the accounts of the visitors and the
// statistics, each in a directory or in a bucket (s3://bucket/prefix, azblob://container/prefix, gs://bucket/prefix,
// see package objectstore); and the storages of the editorial server (private), and its working tree.
type stores struct {
	cfg      *config.Config
	services *objectstore.Services // see config.BucketServices
}

// remote opens the bucket of location, the store name (its key in the configuration), whose operations it measures
// (camus.store.duration).
func (s *stores) remote(ctx context.Context, name string, location objectstore.Location) (objectstore.Remote, error) {
	bucket, err := s.services.Open(ctx, location)
	if err != nil {
		return nil, err
	}
	return objectstore.ObserveRemote(bucket, name, location.Service), nil
}

// releases opens the release store of publish.dir: FSStore for a directory, BucketStore for a bucket.
func (s *stores) releases(ctx context.Context) (publish.Store, error) {
	location, err := objectstore.ParseLocation(s.cfg.Publish.Dir)
	if err != nil {
		return nil, err
	}
	if !location.IsBucket() {
		return publish.NewFSStore(location.Dir)
	}
	bucket, err := s.remote(ctx, "releases", location)
	if err != nil {
		return nil, err
	}
	return publish.NewBucketStore(bucket, s.cfg.ReleaseCacheBytes()), nil
}

// bucket opens the store name at text (visitors.dir, search.statistics.dir, analytics.dir); in a directory with files
// of perm.
func (s *stores) bucket(ctx context.Context, name, text string, perm objectstore.DirPerm) (objectstore.Bucket, error) {
	location, err := objectstore.ParseLocation(text)
	if err != nil {
		return nil, err
	}
	if !location.IsBucket() {
		dir, err := objectstore.NewDir(location.Dir, perm)
		if err != nil {
			return nil, err
		}
		return objectstore.Observe(dir, name, objectstore.ServiceDir), nil
	}
	return s.remote(ctx, name, location)
}

// private opens a storage of the editorial server that holds no content (the drafts, the workspaces …): with the
// driver s3, azblob or gs in a bucket (see objectstore.Files), else as a mount is (see privateStorage).
func (s *stores) private(ctx context.Context, name string, mount config.Mount) (resource.ReadWriter, error) {
	if mount.Driver != objectstore.ServiceS3 && mount.Driver != objectstore.ServiceAzure &&
		mount.Driver != objectstore.ServiceGCS {
		return privateStorage(ctx, name, mount)
	}
	location, err := objectstore.ParseLocation(mount.Dir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	bucket, err := s.remote(ctx, name, location)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return objectstore.NewFiles(bucket), nil
}

// inBucket says whether a storage lies in a bucket (the driver s3, azblob or gs).
func inBucket(mount config.Mount) bool {
	switch mount.Driver {
	case objectstore.ServiceS3, objectstore.ServiceAzure, objectstore.ServiceGCS:
		return true
	}
	return false
}

// workingTree builds the working tree from the mounts, each with its driver; one in a bucket is taken from those a
// replica standing by kept ready (see PrepareWorkingTree), or opened.
func (s *stores) workingTree(ctx context.Context, log *slog.Logger) (*resource.VFS, error) {
	vfs := resource.NewVFS()
	for _, mount := range s.cfg.Mounts {
		var driver resource.Driver
		var err error
		if inBucket(mount) {
			driver, err = s.tree(ctx, mount, log)
		} else {
			driver, err = buildDriver(ctx, mount)
		}
		if err != nil {
			return nil, fmt.Errorf("mount %s: %w", mount.Path, err)
		}
		if err := vfs.Mount(mount.Path, driver); err != nil {
			return nil, err
		}
	}
	return vfs, nil
}

// tree opens a mount of the working tree in a bucket: the one kept ready, listed once more, or else anew.
func (s *stores) tree(ctx context.Context, mount config.Mount, log *slog.Logger) (*objectstore.Tree, error) {
	if tree := takePrepared(mount); tree != nil {
		err := tree.Refresh(ctx)
		if err == nil {
			log.Info("the working tree in a bucket, kept ready, is listed once more", "mount", mount.Path,
				"bucket", tree.String())
			return tree, nil
		}
		log.Warn("the working tree kept ready", "mount", mount.Path, "err", err)
	}
	return s.openTree(ctx, mount, log)
}

// openTree lists a mount of the working tree in a bucket and reads its models (see objectstore.OpenTree).
func (s *stores) openTree(ctx context.Context, mount config.Mount, log *slog.Logger) (*objectstore.Tree, error) {
	location, err := objectstore.ParseLocation(mount.Dir)
	if err != nil {
		return nil, err
	}
	bucket, err := s.remote(ctx, "mount "+mount.Path, location)
	if err != nil {
		return nil, err
	}
	options := mount.TreeOptions()
	options.Log = log
	started := time.Now()
	tree, err := objectstore.OpenTree(ctx, bucket, options)
	if err != nil {
		return nil, err
	}
	log.Info("the working tree in a bucket is listed", "mount", mount.Path, "bucket", location.String(),
		"took", time.Since(started).Round(time.Millisecond))
	return tree, nil
}

// prepared are the mounts of the working tree in buckets a replica standing by keeps ready (see PrepareWorkingTree),
// by their place in the virtual file system and their location.
var prepared = struct {
	sync.Mutex
	trees map[config.Mount]*objectstore.Tree
}{trees: map[config.Mount]*objectstore.Tree{}}

// takePrepared takes the tree kept ready for a mount; nil where there is none.
func takePrepared(mount config.Mount) *objectstore.Tree {
	prepared.Lock()
	defer prepared.Unlock()
	tree := prepared.trees[mount]
	delete(prepared.trees, mount)
	return tree
}

// PrepareWorkingTree keeps the mounts of the working tree that lie in a bucket ready, for a replica that stands by
// (editorial.leader): it lists them and reads their models now, and lists them anew as the server would, until ctx
// ends. The replica that comes to lead begins with them, listing them once more, instead of reading every model (see
// objectstore.Tree.Refresh). It returns at once; a mount it could not open is logged, and the server opens it itself.
func PrepareWorkingTree(ctx context.Context, cfg *config.Config, log *slog.Logger) {
	opener := &stores{cfg: cfg, services: cfg.BucketServices()}
	for _, mount := range cfg.Mounts {
		if !inBucket(mount) {
			continue
		}
		go func() {
			tree, err := opener.openTree(ctx, mount, log)
			if err != nil {
				if ctx.Err() == nil {
					log.Warn("keeping the working tree in a bucket ready", "mount", mount.Path, "err", err)
				}
				return
			}
			prepared.Lock()
			if ctx.Err() == nil {
				prepared.trees[mount] = tree
			}
			prepared.Unlock()
			tree.KeepReady(ctx)
		}()
	}
}

// OpenReleases opens the release store of the configuration (publish.dir), for the commands that work on it without a
// server (camus gc).
func OpenReleases(ctx context.Context, cfg *config.Config) (publish.Store, error) {
	return (&stores{cfg: cfg, services: cfg.BucketServices()}).releases(ctx)
}

// Archive is where a program keeps the releases apart from the release store, such that nobody can change them (see
// RegisterArchive).
type Archive struct {
	// Releases are the releases there, to be read like a release store.
	Releases publish.Store
	// Live: the live servers serve the releases from there as well, not from the release store.
	Live bool
}

// ArchiveFactory opens the archive of a program for a configuration (see RegisterArchive). It returns nil where the
// configuration keeps none.
type ArchiveFactory func(ctx context.Context, cfg *config.Config) (*Archive, error)

var (
	archiveMu sync.Mutex
	archive   ArchiveFactory
)

// RegisterArchive makes the archive of a program known, usually in the init function of its package: where the
// configuration keeps one, the audit server shows the releases from it instead of from the release store, and the live
// servers serve them from it where it says so (Archive.Live). A program has one; a second is a programming error.
func RegisterArchive(open ArchiveFactory) {
	archiveMu.Lock()
	defer archiveMu.Unlock()
	if archive != nil || open == nil {
		panic("server: RegisterArchive called twice or without a factory")
	}
	archive = open
}

// OpenAuditReleases opens the releases the audit server shows: the archive of the program (see RegisterArchive) where
// the configuration keeps one, else the release store (publish.dir).
func OpenAuditReleases(ctx context.Context, cfg *config.Config) (publish.Store, error) {
	return (&stores{cfg: cfg, services: cfg.BucketServices()}).auditReleases(ctx)
}

// openArchive opens the archive of the program; nil where it has none, or the configuration keeps none.
func (s *stores) openArchive(ctx context.Context) (*Archive, error) {
	archiveMu.Lock()
	open := archive
	archiveMu.Unlock()
	if open == nil {
		return nil, nil
	}
	opened, err := open(ctx, s.cfg)
	if err != nil {
		return nil, fmt.Errorf("the archive of the releases: %w", err)
	}
	return opened, nil
}

// auditReleases opens the releases the audit server shows (see OpenAuditReleases).
func (s *stores) auditReleases(ctx context.Context) (publish.Store, error) {
	opened, err := s.openArchive(ctx)
	if err != nil || opened != nil {
		return archived(opened), err
	}
	return s.releases(ctx)
}

// liveReleases opens the releases the live servers serve: the archive of the program where it says so (Archive.Live),
// else the release store.
func (s *stores) liveReleases(ctx context.Context) (publish.Store, error) {
	opened, err := s.openArchive(ctx)
	if err != nil || opened != nil && opened.Live {
		return archived(opened), err
	}
	return s.releases(ctx)
}

// archived is the store of an archive; nil without one.
func archived(opened *Archive) publish.Store {
	if opened == nil {
		return nil
	}
	return opened.Releases
}

// OpenLease opens the bucket in which the replicas of the editorial server decide which one works, where
// editorial.leader.lease names one (see config.Config.LeaseInBucket and leader.InBucket).
func OpenLease(ctx context.Context, cfg *config.Config) (objectstore.Bucket, error) {
	location, err := objectstore.ParseLocation(cfg.Editorial.Leader.Lease)
	if err != nil {
		return nil, fmt.Errorf("editorial.leader.lease: %w", err)
	}
	bucket, err := (&stores{cfg: cfg, services: cfg.BucketServices()}).remote(ctx, "leader", location)
	if err != nil {
		return nil, fmt.Errorf("editorial.leader.lease: %w", err)
	}
	return bucket, nil
}
