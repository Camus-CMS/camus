package config

import (
	"path/filepath"
	"strings"
	"testing"
)

// With storage, every store whose place the configuration leaves out lies below it, each in a place of its own; what
// the configuration names stays, and the accounts of the visitors are not among them.
func TestEverythingLiesBelowTheStorage(t *testing.T) {
	storage := filepath.Join(t.TempDir(), "camus")
	cfg, err := load(t, "mode: editorial\nstorage: "+storage+"\n", "")
	if err != nil {
		t.Fatal(err)
	}
	below := func(name string) string { return filepath.Join(storage, filepath.FromSlash(name)) }
	for key, place := range map[string]string{
		"releases": cfg.Publish.Dir, "auth": cfg.Authz.Local.Dir, "analytics": cfg.Analytics.Dir,
		"search-statistics": cfg.Search.Statistics.Dir, "content/drafts": cfg.Drafts.Dir,
		"user-settings": cfg.UserSettings.Dir, "journal": cfg.Journal.Dir, "tasks": cfg.Tasks.Dir,
		"workspaces": cfg.Workspaces.Dir, "preview-links": cfg.PreviewLinks.Dir, "trash": cfg.Trash.Dir,
		"mail-queue": cfg.Mail.Queue.Dir, "plugin-data": cfg.PluginData.Dir,
	} {
		if place != below(key) {
			t.Errorf("%s: %q, not below the storage", key, place)
		}
	}
	if cfg.Drafts.Driver != "fs" || cfg.Visitors.Dir != "" || cfg.Editorial.Leader.Lease != "" {
		t.Errorf("drafts %q, visitors %q, lease %q: a directory, no visitors, no lease on one machine",
			cfg.Drafts.Driver, cfg.Visitors.Dir, cfg.Editorial.Leader.Lease)
	}
	var mounts []string
	for _, mount := range cfg.Mounts {
		if mount.Driver != "fs" || mount.Dir != below("content"+mount.Path) {
			t.Errorf("mount %s: %s %q", mount.Path, mount.Driver, mount.Dir)
		}
		mounts = append(mounts, mount.Path)
	}
	if got := strings.Join(mounts, " "); got != "/sites /site-store /library /themes /extensions /languages" {
		t.Errorf("the mounts of the image, not %s", got)
	}

	// what the configuration names stays where it is; enabled: false keeps no statistics
	cfg, err = load(t, "mode: editorial\nstorage: "+storage+"\npublish: {dir: /srv/releases}\n"+
		"mounts: [{path: /sites, driver: fs, dir: /srv/sites}]\nanalytics: {enabled: false}\n"+
		"search: {statistics: {dir: /srv/statistics, enabled: false}}\n", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Publish.Dir != "/srv/releases" || len(cfg.Mounts) != 1 || cfg.Analytics.Dir != "" ||
		cfg.Search.Statistics.Dir != "" {
		t.Errorf("releases %q, %d mounts, analytics %q, search statistics %q", cfg.Publish.Dir, len(cfg.Mounts),
			cfg.Analytics.Dir, cfg.Search.Statistics.Dir)
	}
}

// CAMUS_STORAGE replaces storage, and the record of the configuration says so.
func TestTheEnvironmentNamesTheStorage(t *testing.T) {
	t.Setenv(StorageEnv, "gs://camus-example/site")
	cfg, err := load(t, "mode: live\nstorage: /data\n", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Publish.Dir != "gs://camus-example/site/releases" || cfg.record.Overrides["storage"] != "gs://camus-example/site" {
		t.Errorf("releases %q, overrides %v", cfg.Publish.Dir, cfg.record.Overrides)
	}
	if len(cfg.Mounts) != 0 || cfg.Editorial.Leader.Lease != "" || cfg.LeaseInBucket() {
		t.Errorf("a live server has no working tree and takes no lease: %v %q", cfg.Mounts, cfg.Editorial.Leader.Lease)
	}
}

// With storage in a bucket, the working tree and the storages of the editorial server lie there as well, and the
// editorial server takes a lease in it before it works; a lease in a bucket needs no service, and keeps a place of its
// own.
func TestTheStorageInABucketHasALease(t *testing.T) {
	cfg, err := load(t, "mode: editorial\nstorage: gs://camus-example/site/\n", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Editorial.Leader.Lease != "gs://camus-example/site/leader" || !cfg.LeaseInBucket() {
		t.Errorf("lease %q", cfg.Editorial.Leader.Lease)
	}
	if cfg.Drafts.Driver != "gs" || cfg.Drafts.Dir != "gs://camus-example/site/content/drafts" {
		t.Errorf("drafts %s %q", cfg.Drafts.Driver, cfg.Drafts.Dir)
	}
	for _, mount := range cfg.Mounts {
		if mount.Driver != "gs" || mount.Dir != "gs://camus-example/site/content"+mount.Path {
			t.Errorf("mount %s: %s %q", mount.Path, mount.Driver, mount.Dir)
		}
	}
	// a Lease of Kubernetes stays one
	cfg, err = load(t, "mode: editorial\nstorage: gs://camus-example/site\n"+
		"editorial: {leader: {lease: camus-editorial, service: camus-editorial}}\n", "")
	if err != nil || cfg.LeaseInBucket() {
		t.Errorf("a Lease of Kubernetes: %v", err)
	}
	if _, err := load(t, "mode: editorial\nstorage: /srv/camus\n"+
		"editorial: {leader: {lease: 's3://camus-example/leader'}}\n", ""); err != nil {
		t.Errorf("a lease in a bucket of its own: %v", err)
	}
	for text, problem := range map[string]string{
		"editorial: {leader: {lease: 's3://camus-example/leader', service: camus-editorial}}": "needs no service",
		"editorial: {leader: {lease: 'file:///srv/leader'}}":                                  "editorial.leader.lease",
		"editorial: {leader: {lease: camus-editorial}}":                                       "needs a service",
		"publish: {dir: s3://camus-example/releases}\n" +
			"editorial: {leader: {lease: 's3://camus-example/releases/leader'}}": "overlap",
	} {
		_, err := load(t, "mode: editorial\nstorage: /srv/camus\n"+text+"\n", "")
		if err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%s: want an error about %q, got %v", text, problem, err)
		}
	}
}
