package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/camus-cms/camus/internal/objectstore"
)

// StorageEnv is the variable that replaces storage, so that a platform sets the place of everything without a
// configuration of its own: the image brings one that keeps everything below /data (see deploy/container/camus.yaml).
const StorageEnv = "CAMUS_STORAGE"

// The places below storage, by store. The working tree keeps the folders of the image, below content/.
var (
	storageMounts = []struct{ path, name string }{
		{"/sites", "content/sites"},
		{"/site-store", "content/site-store"},
		{"/library", "content/library"},
		{"/themes", "content/themes"},
		{"/extensions", "content/extensions"},
		{"/languages", "content/languages"},
	}
	storagePrivate = map[string]string{
		"drafts": "content/drafts", "user_settings": "user-settings", "journal": "journal", "tasks": "tasks",
		"workspaces": "workspaces", "preview_links": "preview-links", "trash": "trash", "mail.queue": "mail-queue",
		"plugin_data": "plugin-data",
	}
)

// storageDefaults gives every store whose place the configuration leaves out one below storage, where storage is set:
// the releases, the statistics of the visits and of the search (unless their enabled is false), the accounts of the
// built-in login and, on the editorial server, the working tree (the mounts of the image, where none are configured)
// and its own storages. The accounts of the visitors are not among them: they need e-mail and the address of a site,
// and so a configuration that names their place itself. With storage in a bucket, the editorial server takes a lease
// there before it works (editorial.leader), unless one is configured: several processes may reach a bucket, a
// platform starts a second one on a deploy, and two must never work on it at once.
func (c *Config) storageDefaults() {
	if c.Analytics.Enabled != nil && !*c.Analytics.Enabled {
		c.Analytics.Dir = ""
	}
	if c.Search.Statistics.Enabled != nil && !*c.Search.Statistics.Enabled {
		c.Search.Statistics.Dir = ""
	}
	if c.Storage == "" {
		return
	}
	setDefault := func(place *string, name string) {
		if *place == "" {
			*place = c.belowStorage(name)
		}
	}
	setDefault(&c.Publish.Dir, "releases")
	setDefault(&c.Authz.Local.Dir, "auth")
	if c.Analytics.Enabled == nil || *c.Analytics.Enabled {
		setDefault(&c.Analytics.Dir, "analytics")
	}
	if c.Search.Statistics.Enabled == nil || *c.Search.Statistics.Enabled {
		setDefault(&c.Search.Statistics.Dir, "search-statistics")
	}
	if c.Mode != ModeEditorial {
		return
	}
	if len(c.Mounts) == 0 { // a bucket names its driver by the place (see defaults)
		driver := "fs"
		if objectstore.IsBucket(c.Storage) {
			driver = ""
		}
		for _, mount := range storageMounts {
			c.Mounts = append(c.Mounts, Mount{Path: mount.path, Driver: driver, Dir: c.belowStorage(mount.name)})
		}
	}
	for key, storage := range c.privateStoragePointers() {
		storage.DefaultDir(c.belowStorage(storagePrivate[key]))
	}
	if leader := &c.Editorial.Leader; leader.Lease == "" && leader.Service == "" && objectstore.IsBucket(c.Storage) {
		leader.Lease = c.belowStorage("leader")
	}
}

// belowStorage is the place of name below storage: in its directory, or below the prefix of its bucket.
func (c *Config) belowStorage(name string) string {
	if objectstore.IsBucket(c.Storage) {
		return strings.TrimRight(c.Storage, "/") + "/" + name
	}
	return filepath.Join(c.Storage, filepath.FromSlash(name))
}

// privateStoragePointers are the storages of the editorial server (see privateStorages), to be filled in.
func (c *Config) privateStoragePointers() map[string]*Mount {
	return map[string]*Mount{
		"drafts": &c.Drafts, "user_settings": &c.UserSettings, "journal": &c.Journal, "tasks": &c.Tasks,
		"workspaces": &c.Workspaces, "mail.queue": &c.Mail.Queue, "plugin_data": &c.PluginData,
		"preview_links": &c.PreviewLinks, "trash": &c.Trash,
	}
}

// WakeToken is the token that wakes the editorial server (editorial.wake): "" where none is set, and where its
// variable is not set either, so that the configuration of an image can name one that only a platform sets.
func (c *Config) WakeToken() (string, error) {
	wake := c.Editorial.Wake
	if wake.TokenEnv != "" && strings.TrimSpace(os.Getenv(wake.TokenEnv)) == "" {
		return "", nil
	}
	return Secret("editorial.wake.token", wake.TokenEnv, wake.TokenFile)
}

// LeaseInBucket says whether the replicas of the editorial server decide in a bucket which one works
// (editorial.leader.lease is a bucket), not by a Lease of Kubernetes.
func (c *Config) LeaseInBucket() bool {
	return c.Mode == ModeEditorial && objectstore.IsBucket(c.Editorial.Leader.Lease)
}

// validateLeader checks editorial.leader: a Lease of Kubernetes with the Service that leads to the leader, or a lease
// in a bucket, which needs none: there the platform leads the requests, and the replica that gets them asks for the
// lease (see package leader).
func (c *Config) validateLeader() error {
	leader := c.Editorial.Leader
	if !strings.Contains(leader.Lease, "://") {
		if (leader.Lease == "") != (leader.Service == "") {
			return errors.New("editorial.leader: a lease needs a service, and a service a lease")
		}
		return nil
	}
	location, err := objectstore.ParseLocation(leader.Lease)
	if err != nil {
		return fmt.Errorf("editorial.leader.lease: %w", err)
	}
	if !location.IsBucket() {
		return fmt.Errorf("editorial.leader.lease: %s is neither the name of a Lease nor a bucket", leader.Lease)
	}
	if leader.Service != "" {
		return errors.New("editorial.leader.service: a lease in a bucket needs no service: the platform leads the " +
			"requests to the replicas, and the one that gets them takes the lease")
	}
	return nil // checked with the other places in buckets (see validateLocations)
}
