// Package config loads the YAML configuration (typically provided as a ConfigMap).
package config

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/goccy/go-yaml/ast"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/objectstore"
)

// The modes the server runs in.
const (
	ModeLive      = "live"      // stateless, scalable, serves the active release
	ModeEditorial = "editorial" // editorial: working tree, admin API, publishing
	ModeAudit     = "audit"     // read-only access to arbitrary release states
)

// Mount puts a storage (a driver with its settings) at a path of the virtual file system.
type Mount struct {
	Path      string `yaml:"path"`
	Driver    string `yaml:"driver"` // fs | mem | sql | s3 | azblob | gs (a bucket: dir s3://bucket/prefix …)
	Dir       string `yaml:"dir"`
	SQLDriver string `yaml:"sql_driver"` // name of the imported database/sql driver
	DSN       string `yaml:"dsn"`
	Table     string `yaml:"table"`
	Postgres  bool   `yaml:"postgres"`
	// Rescan: a mount in a bucket is listed anew at a request where its listing is this old, so that what was written
	// beside the server shows (default 5m; "0": only when the server starts). See objectstore.Tree.LookIfDue.
	Rescan string `yaml:"rescan"`
	// Cache: a mount in a bucket keeps the content of its small files in this much memory (default 256MiB).
	Cache string `yaml:"cache"`
}

// TreeOptions are the options of a mount in a bucket (rescan, cache; validate has checked them).
func (m Mount) TreeOptions() objectstore.TreeOptions {
	options := objectstore.TreeOptions{Rescan: objectstore.DefaultTreeRescan}
	if m.Rescan != "" {
		options.Rescan, _ = time.ParseDuration(m.Rescan)
	}
	options.CacheBytes, _ = media.ParseSize(m.Cache)
	return options
}

// Config is the configuration of the server, read from YAML (see Load).
type Config struct {
	Mode               string `yaml:"mode"`
	Listen             string `yaml:"listen"`
	Log                Log    `yaml:"log"`
	TrustForwardedHost bool   `yaml:"trust_forwarded_host"`
	// TrustedProxies: the addresses (IP or CIDR) of the proxies in front of Camus. With trust_forwarded_host,
	// X-Forwarded-* headers are then only believed when the request comes from one of them; from anyone else they are
	// removed. Empty: believed from every client, which is only safe when nothing but the proxy can reach the port.
	TrustedProxies []string `yaml:"trusted_proxies"`
	// TLS: the server speaks HTTPS on listen, an editorial server on live.listen as well, with certificates from files
	// or by ACME (see TLS); without it HTTP, behind a proxy or an ingress that ends TLS.
	TLS TLS `yaml:"tls"`
	// Storage: where everything the server writes lies whose place the configuration does not name itself, a
	// directory or a bucket (s3://bucket/prefix, azblob://container/prefix, gs://bucket/prefix), each store below a
	// name of its own (see storageDefaults); the variable CAMUS_STORAGE replaces it. One setting for an image that
	// runs without a configuration of its own, on a volume or with everything in a bucket (see "Everything in one
	// place" in docs/OPERATIONS.md).
	Storage string `yaml:"storage"`
	// Mounts make up the virtual file system of the editorial server (editorial only). The sites are defined in the
	// site store, the files under /site-store (see package site); a release carries them, so the live and the audit
	// server need no mount.
	Mounts []Mount `yaml:"mounts"`
	// Seed: a folder whose folders the editorial server copies into the mounts that hold no file yet when it starts,
	// <seed>/themes into the mount /themes and so on, as "camus seed" does (see app.seed): the themes and the
	// extensions an image brings, for a working tree that starts empty. Editorial only.
	Seed string `yaml:"seed"`
	// Drafts: where direct editing keeps the editors' drafts (editorial only; default fs ./content/drafts). It is
	// configured like a mount (driver, dir, …), but has no path: it is not mounted into the virtual file system, so
	// publishing, checkout, the overview of changes and the resource API never see a draft.
	Drafts Mount `yaml:"drafts"`
	// UserSettings: where the editorial server keeps what each person chooses for the UI for themselves, such as its
	// color scheme, whatever way they sign in (editorial only; default fs ./data/user-settings). Configured like the
	// drafts, and kept apart from the content like them.
	UserSettings Mount `yaml:"user_settings"`
	// Journal: where the editorial server records who changed which file of the working tree, for the four-eyes
	// approval (editorial only; default fs ./data/journal). Configured like the drafts, and kept apart from the content
	// like them.
	Journal Mount `yaml:"journal"`
	// Tasks: where the editorial server keeps the tasks of the editors (editorial only; default fs ./data/tasks; see
	// package task). Configured like the drafts, and kept apart from the content like them: tasks are never published.
	Tasks Mount `yaml:"tasks"`
	// Workspaces: where the editorial server keeps the workspaces, parts of a site that groups of editors change apart
	// from the working tree, with their changes (editorial only; default fs ./data/workspaces; see package workspace).
	// Configured like the drafts, and kept apart from the content like them: a workspace goes live by publishing.
	//
	// These storages of the editorial server (drafts, user_settings, journal, tasks, workspaces, preview_links,
	// mail.queue) may also lie in a bucket: driver s3 with dir s3://bucket/prefix, driver azblob with dir
	// azblob://container/prefix, or
	// driver gs with dir gs://bucket/prefix (a dir of that form alone says so too; see S3, Azure, GCS and
	// objectstore.Files). The working tree (mounts) lies in a directory or a database.
	Workspaces Mount `yaml:"workspaces"`
	// PreviewLinks: where the editorial server keeps the preview links, addresses that show pages before they are
	// published to whoever has them (editorial only; default fs ./data/preview-links; see package previewlink and
	// Editorial.PreviewLinks). Configured like the drafts, also in a bucket, and kept apart from the content like them.
	PreviewLinks Mount `yaml:"preview_links"`
	// Trash: where the editorial server keeps what the editors delete, for some days, so that they can bring it back
	// (editorial only; default fs ./data/trash; see package trash and Editorial.Trash). Configured like the drafts,
	// also in a bucket, and kept apart from the content like them.
	Trash Mount `yaml:"trash"`
	// Approval: the four-eyes approval before publishing (editorial only, see Approval).
	Approval Approval `yaml:"approval"`
	Publish  struct {
		// Dir: where the releases lie, a directory (a volume the servers share, NFS) or a bucket
		// (s3://bucket/prefix, azblob://container/prefix, gs://bucket/prefix; see S3, Azure and GCS).
		Dir string `yaml:"dir"`
		// CacheSize: how much of the releases in a bucket (pages, templates, small media; never what changes) a
		// server keeps in memory ("64MB", the default), so that it asks the service once for each.
		CacheSize string `yaml:"cache_size"`
		// HashCache: the file in which the editorial server remembers the hashes of the files of the working tree
		// (editorial only; default hashcache.json in Dir where Dir is a directory, none for a bucket: then they are
		// kept in memory and read anew after a restart).
		HashCache string `yaml:"hash_cache"`
		// Variants: a release takes along the image variants its pages show, made before it goes live (editorial only,
		// default true; see publish/variants.go). false: releases hold none, and the live servers convert each one when
		// it is first asked for.
		Variants *bool `yaml:"variants"`
		// Wait: how long a publish, a submission and an approval wait for the image variants of their release to be
		// made before they answer (editorial only, default 5s); what takes longer goes on in the background, and the
		// editorial UI shows how far it came.
		Wait string `yaml:"wait"`
		// HTML: a release keeps the HTML of its pages as visitors who have not signed in get them (see PublishHTML).
		HTML PublishHTML `yaml:"html"`
	} `yaml:"publish"`
	Live struct {
		// Listen: the editorial server serves the live sites on this address as well, with a live server beside it in
		// the same process, for a small installation or a trial (see CheckLiveListen and "One process" in
		// docs/OPERATIONS.md). The address of listen itself makes the two share it (see SharesListen). Editorial only:
		// the live and the audit server pass it by, so one configuration still serves every mode.
		Listen       string `yaml:"listen"`
		PollInterval string `yaml:"poll_interval"`
		// CacheTags: the live servers name in a header what each response shows, for a CDN that empties its cache by
		// tag (see package cachetag and "Cache tags" in docs/PLUGINS.md). Off without a header.
		CacheTags CacheTags `yaml:"cache_tags"`
		// Notify: the editorial server tells the live servers when another release went live, so that they serve it
		// at once (see LiveNotify and "Live servers hear of every release" in docs/OPERATIONS.md).
		Notify LiveNotify `yaml:"notify"`
	} `yaml:"live"`
	Editorial struct {
		// URL: the address of the editorial UI as its people open it ("https://editorial.example.org"), for the links
		// of the e-mails it sends them (see Notifies); empty: the e-mails name the place in the UI without a link.
		// Editorial only.
		URL string `yaml:"url"`
		// OwnHost: the editorial server has an address of its own and is not reachable under the hosts of the sites,
		// which lead to the live servers. "Edit in the page" then stays on the address of the request and chooses the
		// site with a cookie, instead of going to a host of the site (see server.openHandler). Without it, a live
		// server beside the editorial server on the same address leaves it what lies below /_camus/ (see
		// SplitsByPath). Editorial only.
		OwnHost bool `yaml:"own_host"`
		// Leader: several replicas, of which one works and the others stand by (active/passive, see package
		// leader). In Kubernetes the Lease named decides which one, and the Service, which has no selector, leads
		// to it: both or neither. A lease in a bucket (s3://bucket/prefix …, without a service) does it on a
		// platform that starts a replica where it likes; storage in a bucket has one there by default (see
		// storageDefaults). Editorial only.
		Leader struct {
			Lease   string `yaml:"lease"`
			Service string `yaml:"service"`
		} `yaml:"leader"`
		// Wake: something outside wakes the editorial server, a timer of a platform that stops a server nobody uses
		// (POST /_camus/wake, see package alarm and "Scaled to zero" in docs/OPERATIONS.md), with the token from a
		// file or a variable of the environment (TokenFile, TokenEnv; see Secret). Without either, or with a variable
		// that is not set, nothing can. Editorial only.
		Wake struct {
			TokenFile string `yaml:"token_file"`
			TokenEnv  string `yaml:"token_env"`
		} `yaml:"wake"`
		// Workers: the replicas standing by make the image variants of the releases the leader prepares (see
		// Workers and "Replicas that work for the leader" in docs/OPERATIONS.md). Editorial only.
		Workers Workers `yaml:"workers"`
		// PreviewLinks: the editors make addresses that show pages and folders before they are published, as the
		// working tree or their workspace holds them, to whoever has the address, without signing in, for some days
		// (see package previewlink). The editorial server has to be reachable for whoever gets one. Editorial only.
		PreviewLinks struct {
			// Enabled: the editors may make them (default true).
			Enabled *bool `yaml:"enabled"`
			// MaxDays: how many days a link lasts at most (default 30, at most 365).
			MaxDays int `yaml:"max_days"`
		} `yaml:"preview_links"`
		// Trash: a page, a file or a folder an editor deletes goes into the trash first, from which whoever may
		// change its place brings it back, for some days (see package trash). Editorial only.
		Trash struct {
			// Enabled: what is deleted goes into the trash (default true); false: it is gone at once.
			Enabled *bool `yaml:"enabled"`
			// KeepDays: how many days the trash keeps a deletion (default 30, at most 365).
			KeepDays int `yaml:"keep_days"`
			// MaxSize: how much the trash holds together ("1GB", the default): the oldest deletions go to make room,
			// and one larger than that is deleted at once.
			MaxSize string `yaml:"max_size"`
		} `yaml:"trash"`
		// MCP: agents read, search, change and publish the pages through the MCP server (Model Context Protocol), at
		// /_camus/api/mcp, with an API token or through OAuth, and the rights of its account (see admin/mcp.go).
		// Editorial only.
		MCP struct {
			// Enabled: the server answers there (default true); false: it does not, and agents use the API alone.
			Enabled *bool `yaml:"enabled"`
			// OAuth: the apps of the agents connect with the account of a person through OAuth (default true, where
			// the built-in accounts have API tokens; see auth/oauth.go); false: with an API token alone.
			OAuth *bool `yaml:"oauth"`
		} `yaml:"mcp"`
	} `yaml:"editorial"`
	Cache struct {
		Type string `yaml:"type"` // memory | none  (redis/infinispan: adapters will follow)
		TTL  string `yaml:"ttl"`
		// MaxSize is the budget of the memory cache ("128MB", the default): when it is spent, the entries unused for
		// the longest time go first.
		MaxSize string `yaml:"max_size"`
		MaxAge  string `yaml:"max_age"` // Cache-Control for browsers/CDN
	} `yaml:"cache"`
	Media struct {
		// file types that are served (default: media.DefaultExtensions)
		Extensions     []string `yaml:"extensions"`
		MaxUploadBytes int64    `yaml:"max_upload_bytes"` // default 50 MiB
		// Quota: how much the media files of a site may take together ("5GB"; empty: no limit). The definition of a
		// site in the site store can set its own (quota). LibraryQuota is that of the library.
		Quota        string `yaml:"quota"`
		LibraryQuota string `yaml:"library_quota"`
		// StripLocation removes the location (GPS) from uploaded pictures, from EXIF and XMP (default true).
		StripLocation *bool `yaml:"strip_location"`
		// ConvertHEIC turns an upload of a HEIC or HEIF photo (iPhones) into a JPEG (default true); false refuses it
		// like any type that is not allowed.
		ConvertHEIC *bool `yaml:"convert_heic"`
		// UploadDir is where an upload waits while it is checked (default: the temporary folder of the system; in
		// Kubernetes an emptyDir big enough for the largest upload).
		UploadDir string `yaml:"upload_dir"`
		// ImportPrivateAddresses lets an import from WordPress fetch its files from private addresses (a site in an
		// intranet, on the same computer). Without it only addresses on the internet are asked, so that an export
		// cannot make the server read what lies behind the firewall.
		ImportPrivateAddresses bool `yaml:"import_private_addresses"`
		Variants               struct {
			// switch image variants off completely (parameters are ignored)
			Disabled bool  `yaml:"disabled"`
			Widths   []int `yaml:"widths"` // widths for page images (srcset, rounding)
			// extra widths for ?w= only (default [160]); [] switches them off
			ThumbnailWidths []int `yaml:"thumbnail_widths"`
			// allowed formats for an explicit ?fmt= (jpeg, png, webp, avif)
			Formats []string `yaml:"formats"`
			// aspect ratios of crops (?ar=16x9; default 16:9, 16:10, 3:2, 4:3, 1:1); [] switches crops off
			Ratios      []string `yaml:"ratios"`
			JPEGQuality int      `yaml:"jpeg_quality"`       // default 82
			WebPQuality int      `yaml:"webp_quality"`       // lossy WebP of photos, default 78
			AVIFQuality int      `yaml:"avif_quality"`       // default 55
			MaxPixels   int64    `yaml:"max_pixels"`         // larger originals are not converted
			Concurrency int      `yaml:"concurrency"`        // simultaneous conversions
			MemoryBytes int64    `yaml:"memory_cache_bytes"` // default 128 MiB
			Dir         string   `yaml:"dir"`                // optional directory for computed variants
			MaxDirBytes int64    `yaml:"max_dir_bytes"`      // default 2 GiB
			// ReleaseOnly: the live and the audit server deliver only the variants a release holds and serve the
			// original for any other, instead of converting it (see pipeline.Dispatcher.ReleaseOnly).
			ReleaseOnly bool `yaml:"release_only"`
		} `yaml:"variants"`
	} `yaml:"media"`
	// Search: the full-text search of the sites (see package search).
	Search struct {
		// Statistics: what visitors of the live sites search for, day by day and without personal data (see
		// search.Statistics). The live servers write it to Dir, the editorial server shows it from there: the same
		// directory on both (in Kubernetes a volume the live servers may write and the editorial server reads), or the
		// same bucket (s3://bucket/prefix, azblob://container/prefix, gs://bucket/prefix). Empty: no statistics.
		// KeepDays: how many days are kept (default 90).
		// Enabled: false keeps no statistics even where Dir or storage names a place (default true).
		Statistics struct {
			Dir      string `yaml:"dir"`
			KeepDays int    `yaml:"keep_days"`
			Enabled  *bool  `yaml:"enabled"`
		} `yaml:"statistics"`
	} `yaml:"search"`
	// Analytics: the visitor statistics of the live sites, day by day and without personal data (see package
	// analytics): the page views, the visitors (estimated), where they came from, their devices and the addresses that
	// do not exist. The live servers write them to Dir, the editorial server shows them from there, as with
	// search.statistics: the same directory on both, or the same bucket. Empty: nothing is counted. KeepDays:
	// how many days are kept (default 90). Enabled: false counts nothing even where Dir or storage names a place
	// (default true).
	Analytics struct {
		Dir      string `yaml:"dir"`
		KeepDays int    `yaml:"keep_days"`
		Enabled  *bool  `yaml:"enabled"`
	} `yaml:"analytics"`
	// Visitors: accounts of the visitors of the live sites (see package visitor). Dir is where they lie, a directory
	// the live servers and the editorial server share (in Kubernetes a volume they all may write) or a bucket
	// (s3://bucket/prefix, azblob://container/prefix, gs://bucket/prefix); empty: none.
	// SessionTTL is how long a sign-in lasts (default 168h), CookieSecure as in authz.local. The subscriptions by
	// e-mail of the overviews lie there as well: AnnounceDelay is how long new entries are gathered before they go to
	// the subscribers in one e-mail (default 15m). Providers are the services visitors may sign in through besides
	// their password, such as Google, written as those of authz.providers (without groups and accounts: roles come
	// from a publisher, and who gets an account the registration of the site says); a site offers those its definition
	// names (sign_in).
	Visitors struct {
		Dir           string                 `yaml:"dir"`
		SessionTTL    string                 `yaml:"session_ttl"`
		CookieSecure  string                 `yaml:"cookie_secure"`
		AnnounceDelay string                 `yaml:"announce_delay"`
		Providers     []authz.ProviderConfig `yaml:"providers"`
	} `yaml:"visitors"`
	// Mail: how Camus sends e-mail (the invitations of the visitors, their links for a new password, the
	// announcements of the subscriptions, and on the editorial server what its people are to hear of, see Notifies).
	// Without smtp.host the messages go to the log, which is enough for trying it out. The password of the mail server
	// comes from a file or the environment (smtp.password_file, smtp.password_env; see Secret), never from this file
	// itself; with smtp.username it is required. PerMinute: e-mails at most per
	// minute (default 60) of the announcements and of the editorial server each, so that a mail server does not take
	// many at once for spam. Queue: where the e-mails of the editorial server wait until they are sent, so that a
	// restart loses none (editorial only; default fs ./data/mail-queue; configured like the drafts, also in a bucket;
	// see mail.Queue).
	Mail struct {
		From      string `yaml:"from"`
		PerMinute int    `yaml:"per_minute"`
		Queue     Mount  `yaml:"queue"`
		SMTP      struct {
			Host         string `yaml:"host"`
			Port         int    `yaml:"port"`
			Username     string `yaml:"username"`
			PasswordFile string `yaml:"password_file"`
			PasswordEnv  string `yaml:"password_env"`
			TLS          string `yaml:"tls"` // starttls (default) | tls | none
		} `yaml:"smtp"`
	} `yaml:"mail"`
	// S3: how the server reaches S3, for the stores that lie in a bucket of it (publish.dir, visitors.dir,
	// search.statistics.dir, analytics.dir and authz.local.dir as s3://bucket/prefix, and the storages of the editorial
	// server with driver s3; see package objectstore).
	S3 S3 `yaml:"s3"`
	// Azure: how the server reaches Azure Blob Storage, for the stores that lie in a container of it
	// (azblob://container/prefix, or azblob://container@account/prefix in an account of its own, and the storages of
	// the editorial server with driver azblob).
	Azure Azure `yaml:"azure"`
	// GCS: how the server reaches Google Cloud Storage, for the stores that lie in a bucket of it (gs://bucket/prefix,
	// and the storages of the editorial server with driver gs).
	GCS GCS `yaml:"gcs"`
	// AI: the AI assistance of the editorial UI (editorial only, see AI).
	AI AI `yaml:"ai"`
	// Plugins extend Camus with what not every installation needs, by their name (see Plugin and "Setting up plugins"
	// in docs/PLUGINS.md): they hear of the releases that go live and offer actions in the UI of the editorial server;
	// those with live: true give the templates functions and answer visitors on the live servers as well.
	Plugins map[string]Plugin `yaml:"plugins"`
	// PluginData: what the plugins need kept: the events that wait until each plugin has taken them, how far each
	// plugin has heard of the releases, and what the plugins noted on the pages (editorial only; default fs
	// ./data/plugin-data; configured like the drafts, also in a bucket).
	PluginData Mount `yaml:"plugin_data"`
	// Catalog: the catalogs the editorial server installs extensions and themes from (editorial only; see Catalog and
	// docs/CATALOG.md).
	Catalog Catalog      `yaml:"catalog"`
	Authz   authz.Policy `yaml:"authz"`
	Blocker struct {
		Methods    []string `yaml:"methods"`
		MaxPathLen int      `yaml:"max_path_len"`
		Deny       []string `yaml:"deny"`
	} `yaml:"blocker"`

	// sections are the sections of packages of a program of its own (see RegisterSection), as they were read.
	sections map[string]ast.Node
	// record is what the start of a server records of the configuration (see Record).
	record Record
}

// S3 says how to reach S3. The credentials are not part of it: they come from the environment as for every AWS
// program (AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, a profile, the role of the pod or of the machine).
type S3 struct {
	// Region of the buckets; empty: from the environment (AWS_REGION).
	Region string `yaml:"region"`
	// Endpoint of an S3-compatible server (MinIO, Ceph, Cloudflare R2); empty: AWS.
	Endpoint string `yaml:"endpoint"`
	// PathStyle: the bucket in the path of the address rather than in the host name (MinIO and most others).
	PathStyle bool `yaml:"path_style"`
}

// Azure says how to reach Azure Blob Storage. The credentials are not part of it: the key of the account comes from the
// environment (AZURE_STORAGE_KEY), or without it the identity Azure gives the server (a workload or managed identity,
// AZURE_CLIENT_ID with AZURE_CLIENT_SECRET). A location may name an account of its own (azblob://container@account/
// prefix), which the server reaches with that identity.
type Azure struct {
	// Account is the storage account of the locations that name none.
	Account string `yaml:"account"`
	// Endpoint of the Blob service of Account; empty: https://<account>.blob.core.windows.net. Azurite, the emulator:
	// http://127.0.0.1:10000/devstoreaccount1. Another account lies at the same endpoint with its name in place of
	// that of Account (see objectstore.AzureOptions.ForAccount).
	Endpoint string `yaml:"endpoint"`
}

// GCS configures the connection to Google Cloud Storage. The credentials are those Google gives the program
// (Application Default Credentials: GOOGLE_APPLICATION_CREDENTIALS, workload identity, the metadata server, the gcloud
// CLI); with STORAGE_EMULATOR_HOST (host:port) and no endpoint, an emulator is reached without them.
type GCS struct {
	// Endpoint of the JSON API; empty: https://storage.googleapis.com.
	Endpoint string `yaml:"endpoint"`
}

// BucketServices open the buckets the configuration names (s3://…, azblob://…, gs://…), through the services as S3,
// Azure and GCS say.
func (c *Config) BucketServices() *objectstore.Services {
	return &objectstore.Services{
		S3:    objectstore.S3Options{Region: c.S3.Region, Endpoint: c.S3.Endpoint, PathStyle: c.S3.PathStyle},
		Azure: c.azureOptions(),
		GCS:   objectstore.GCSOptions{Endpoint: c.GCS.Endpoint},
	}
}

func (c *Config) azureOptions() objectstore.AzureOptions {
	return objectstore.AzureOptions{Account: c.Azure.Account, Endpoint: c.Azure.Endpoint}
}

// CheckBucket checks that the server can reach a bucket, as the configuration is checked for the stores of Camus when
// it is loaded: in Azure that the location or azure.account names the storage account, and that azure.endpoint says
// where the account lies. key is that of the location in the configuration, for the message; a program checks the
// locations of its own sections with it.
func (c *Config) CheckBucket(key string, location objectstore.Location) error {
	if location.Service != objectstore.ServiceAzure {
		return nil
	}
	if location.Account == "" && c.Azure.Account == "" {
		return fmt.Errorf("%s (%s) lies in Azure: azure.account names the storage account, or the location does "+
			"(azblob://container@account/prefix)", key, location)
	}
	if _, err := c.azureOptions().ForAccount(location.Account); err != nil {
		return fmt.Errorf("%s (%s): %w", key, location, err)
	}
	return nil
}

// inBucket says whether a driver keeps a storage in a bucket (s3, azblob, gs).
func inBucket(driver string) bool {
	return driver == objectstore.ServiceS3 || driver == objectstore.ServiceAzure || driver == objectstore.ServiceGCS
}

// ReleaseCacheBytes is publish.cache_size in bytes.
func (c *Config) ReleaseCacheBytes() int64 {
	size, _ := media.ParseSize(c.Publish.CacheSize) // checked with the configuration
	return size
}

// CheckLiveListen checks live.listen of an editorial server: an address with a port other than that of listen, or the
// address of listen itself (see SharesListen), with editorial.url where editorial.own_host splits it by the host, and
// no replicas (editorial.leader), whose live servers belong in pods of their own. The server checks it again after
// -listen and -live-listen; the live and the audit server pass live.listen by.
func (c *Config) CheckLiveListen() error {
	if c.Mode != ModeEditorial || c.Live.Listen == "" {
		return nil
	}
	_, port, err := net.SplitHostPort(c.Live.Listen)
	if err != nil {
		return fmt.Errorf("live.listen: %w", err)
	}
	if _, own, err := net.SplitHostPort(c.Listen); err == nil && own == port && port != "0" {
		if c.Live.Listen != c.Listen {
			return fmt.Errorf("live.listen: the port %s is that of the editorial server (listen); the live server "+
				"beside it needs one of its own, or the address of listen as it is written there, to share it", port)
		}
		if c.Editorial.OwnHost && c.EditorialHost() == "" {
			return errors.New("live.listen: with editorial.own_host the live server shares the address of the " +
				"editorial server (listen) by the host of editorial.url, which goes to the editorial server, every " +
				"other to the live server: editorial.url is missing")
		}
	}
	return nil
}

// HashCacheFile is the file of the hash cache of the working tree (see Publish.HashCache); "" for none.
func (c *Config) HashCacheFile() string {
	if c.Publish.HashCache != "" || objectstore.IsBucket(c.Publish.Dir) {
		return c.Publish.HashCache
	}
	return filepath.Join(c.Publish.Dir, "hashcache.json")
}

// validateLocations checks the stores that may lie in a bucket: a well-formed s3://bucket/prefix,
// azblob://container/prefix (azblob://container@account/prefix) or gs://bucket/prefix, an endpoint that is an
// address, the account of Azure where a store lies there (see CheckBucket), and a place of its own for each store (two
// whose prefixes overlap would see each other's objects).
func (c *Config) validateLocations() error {
	locations := map[string]string{
		"publish.dir": c.Publish.Dir, "visitors.dir": c.Visitors.Dir, "search.statistics.dir": c.Search.Statistics.Dir,
		"analytics.dir": c.Analytics.Dir,
	}
	if c.LocalAuthEnabled() {
		locations["authz.local.dir"] = c.Authz.Local.Dir
	}
	if c.LeaseInBucket() {
		locations["editorial.leader.lease"] = c.Editorial.Leader.Lease
	}
	if c.Mode == ModeEditorial {
		for key, storage := range c.privateStorages() {
			if inBucket(storage.Driver) {
				locations[key+".dir"] = storage.Dir
			}
		}
		for _, mount := range c.Mounts {
			if inBucket(mount.Driver) {
				locations["mount "+mount.Path] = mount.Dir
			}
		}
	}
	seen := map[string]objectstore.Location{}
	for _, key := range slices.Sorted(maps.Keys(locations)) {
		location, err := objectstore.ParseLocation(locations[key])
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		if !location.IsBucket() {
			continue
		}
		if err := c.CheckBucket(key, location); err != nil {
			return err
		}
		account := func(l objectstore.Location) string {
			if l.Service == objectstore.ServiceAzure && l.Account == "" {
				return c.Azure.Account
			}
			return l.Account
		}
		for other, there := range seen {
			inside := func(a, b string) bool { return b == "" || a == b || strings.HasPrefix(a, b+"/") }
			same := there.Service == location.Service && there.Bucket == location.Bucket &&
				account(there) == account(location)
			if same && (inside(location.Prefix, there.Prefix) || inside(there.Prefix, location.Prefix)) {
				return fmt.Errorf("%s (%s) and %s (%s) overlap: give each a prefix of its own",
					key, location, other, there)
			}
		}
		seen[key] = location
	}
	return c.validateEndpoints()
}

// validateEndpoints checks that the endpoints of the services are addresses.
func (c *Config) validateEndpoints() error {
	for key, endpoint := range map[string]string{
		"s3.endpoint": c.S3.Endpoint, "azure.endpoint": c.Azure.Endpoint, "gcs.endpoint": c.GCS.Endpoint,
	} {
		if endpoint == "" {
			continue
		}
		parsed, err := url.Parse(endpoint)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return fmt.Errorf("%s: %q is no http(s) address", key, endpoint)
		}
	}
	return nil
}

// Log configures the log of the server, which goes to stdout. Metrics and traces (OpenTelemetry) are configured by the
// environment instead, as everywhere (see package telemetry).
type Log struct {
	// Level: debug, info (default), warn or error.
	Level string `yaml:"level"`
	// Format: json (default; for Loki, CloudWatch and the like) or text (for reading).
	Format string `yaml:"format"`
	// Access: a line for every request ("request"; default true, the probes of Kubernetes excepted). false leaves it
	// to the proxy in front, should that log the requests already.
	Access *bool `yaml:"access"`
	// ServerTiming: every answer tells in its header Server-Timing how long the server took, how long of that it
	// rendered and what the cache did (see telemetry.Options.ServerTiming); for finding what is slow in the developer
	// tools of a browser. Default false: the header tells everybody, visitors of the live sites too, what came from the
	// cache.
	ServerTiming bool `yaml:"server_timing"`
}

// AccessLog says whether every request gets a line in the log.
func (l Log) AccessLog() bool { return l.Access == nil || *l.Access }

func (l Log) validate() error {
	if !slices.Contains([]string{"debug", "info", "warn", "error"}, l.Level) {
		return fmt.Errorf("log.level: %q is none of debug, info, warn and error", l.Level)
	}
	if l.Format != "json" && l.Format != "text" {
		return fmt.Errorf("log.format: %q is neither json nor text", l.Format)
	}
	return nil
}

// Approval configures the four-eyes approval: a release goes live only once somebody approved it who neither submitted
// it nor wrote any of its changes.
type Approval struct {
	// Required: publishing needs an approval (a publish that makes a release live directly is refused, except in an
	// emergency). Without it a publisher publishes directly, and an editor can submit for approval.
	Required bool `yaml:"required"`
	// ExternalChanges: what becomes of a submission with changes the journal cannot attribute to anybody, made outside
	// of Camus (Git, the disk): allow (default; the request says so) or deny.
	ExternalChanges string `yaml:"external_changes"`
	// EmergencyRoles: who may make a release live without an approval beforehand, in an emergency, with a reason
	// (default: admin). It waits to be confirmed afterwards by somebody else.
	EmergencyRoles []string `yaml:"emergency_roles"`
}

// AI configures the AI assistance of the editorial UI (see package ai and "AI assistance" in docs/AI.md): the plugin
// that reaches the AI service, and how the server uses it. Without a plugin there is none, and nothing goes to any
// service. What a site uses it for, its definition in the site store says (ai).
type AI struct {
	// Plugin is the name of the plugin (see Plugins) that answers the requests of the AI service: one whose manifest
	// says it does (cmd/camus-ai-openai for a service with the API of OpenAI, such as Ollama). Its settings, such as
	// the model, are its environment (env, pass_env).
	Plugin string `yaml:"plugin"`
	// Functions names a plugin of its own for single functions (translate, write, describe, focus, help, create,
	// tools, channels, and review: the review of the packages of the catalogs), whose requests go to it instead of to
	// Plugin: a model that works well with tools for tools, say, the strongest at hand for review, and a cheaper one
	// for the rest. Each plugin has its own model and settings, such as the tier of a service.
	Functions map[string]string `yaml:"functions"`
	// DailyLimit: how many requests one person may make in a day (0: as many as they like).
	DailyLimit int `yaml:"daily_limit"`
	// Timeout: how long a request may take, waiting for its turn included (default 5m); the timeout of the plugin does
	// not bound it.
	Timeout string `yaml:"timeout"`
	// Concurrency: how many requests run at the same time at each plugin (default 2); the others wait for their
	// turn.
	Concurrency int `yaml:"concurrency"`
	// Library: what the files of the library use it for; only what looks at images applies to them (describe, focus).
	Library []string `yaml:"library"`
	// Help switches on the help assistant of the editorial UI for every site: it answers questions about Camus from
	// the editorial handbook. Of a site it knows the content only where the site asks for that (ai: [help]).
	Help bool `yaml:"help"`
}

// envPattern is a name of a variable of the environment, or its start before a "*".
var envPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\*?$`)

// validate checks the AI assistance, if there is one; plugins are those of the server (see validatePlugins), whose
// mode is editorial when it has the AI assistance at all.
func (a AI) validate(plugins map[string]Plugin, editorial bool) error {
	if a.Plugin == "" {
		if len(a.Functions) > 0 {
			return errors.New("ai.functions: ai.plugin names no plugin for the other functions")
		}
		return nil
	}
	if _, ok := plugins[a.Plugin]; editorial && !ok {
		return fmt.Errorf("ai.plugin: there is no plugin %q under plugins (the name of one that answers the requests "+
			"of the AI service)", a.Plugin)
	}
	for function, name := range a.Functions {
		if !slices.Contains(ai.Functions, function) && !slices.Contains(ai.ServerFunctions, function) {
			return fmt.Errorf("ai.functions: %q is no function of the AI assistance (%s)", function,
				strings.Join(append(slices.Clone(ai.Functions), ai.ServerFunctions...), ", "))
		}
		if _, ok := plugins[name]; editorial && !ok {
			return fmt.Errorf("ai.functions.%s: there is no plugin %q under plugins", function, name)
		}
	}
	if a.Timeout != "" {
		if d, err := time.ParseDuration(a.Timeout); err != nil || d <= 0 {
			return fmt.Errorf("ai.timeout: invalid duration %q", a.Timeout)
		}
	}
	if a.DailyLimit < 0 || a.Concurrency < 0 {
		return errors.New("ai: daily_limit and concurrency cannot be negative")
	}
	for _, function := range a.Library {
		if !slices.Contains(ai.Seeing, function) {
			return fmt.Errorf("ai.library: %q does not apply to the files of the library (only %s do)",
				function, strings.Join(ai.Seeing, " and "))
		}
	}
	return nil
}

// Load reads the configuration at path, with the mode replaced by modeOverride if it is set, fills in the
// defaults and checks it. It keeps the record of the file for the start of a server (see Record).
func Load(path, modeOverride string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := decode(data, &cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if cfg.record, err = newRecord(path, data); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if storage := strings.TrimSpace(os.Getenv(StorageEnv)); storage != "" {
		cfg.Storage = storage
		cfg.record.override("storage", storage)
	}
	if modeOverride != "" {
		cfg.Mode = modeOverride
		cfg.record.override("mode", modeOverride)
	}
	cfg.defaults()
	if err := cfg.validate(); err != nil {
		return &cfg, err
	}
	return &cfg, cfg.check()
}

// defaults fills in everything the YAML leaves out: the listen address, the roles that apply to a
// mode, cache, live and blocker settings and so on. A value that is present is never overwritten.
func (c *Config) defaults() {
	if c.Mode == "" {
		c.Mode = ModeLive
	}
	switch c.Mode {
	case ModeEditorial:
	case ModeLive:
		// A live server runs the plugins that are to run there (live: true), for their functions and routes, and
		// passes the others by, so one configuration still serves every mode (and the live server beside the
		// editorial server, live.listen).
		maps.DeleteFunc(c.Plugins, func(_ string, p Plugin) bool { return !p.Live })
	default:
		c.Plugins = nil // the audit server shows what the releases hold, which no plugin is part of
	}
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.Log.Level == "" {
		c.Log.Level = "info"
	}
	if c.Log.Format == "" {
		c.Log.Format = "json"
	}
	if c.TLS.ACME.On() && c.TLS.ACME.Dir == "" {
		c.TLS.ACME.Dir = "./data/acme"
	}
	if c.Live.PollInterval == "" {
		c.Live.PollInterval = "2s"
	}
	c.Live.CacheTags.defaults()
	if c.Publish.Wait == "" {
		c.Publish.Wait = "5s"
	}
	if c.Cache.Type == "" {
		c.Cache.Type = "memory"
	}
	if c.Cache.TTL == "" {
		c.Cache.TTL = "10m"
	}
	if c.Cache.MaxSize == "" {
		c.Cache.MaxSize = "128MB"
	}
	if c.Cache.MaxAge == "" {
		c.Cache.MaxAge = "60s"
	}
	if c.Publish.CacheSize == "" {
		c.Publish.CacheSize = "64MB"
	}
	c.storageDefaults()
	if c.Mode == ModeEditorial {
		for i := range c.Mounts { // a mount in a bucket names its service by its dir
			if location, err := objectstore.ParseLocation(c.Mounts[i].Dir); err == nil && location.IsBucket() &&
				c.Mounts[i].Driver == "" {
				c.Mounts[i].Driver = location.Service
			}
		}
		c.Drafts.DefaultDir("./content/drafts")
		c.UserSettings.DefaultDir("./data/user-settings")
		c.Journal.DefaultDir("./data/journal")
		c.Tasks.DefaultDir("./data/tasks")
		c.Workspaces.DefaultDir("./data/workspaces")
		c.PreviewLinks.DefaultDir("./data/preview-links")
		c.Trash.DefaultDir("./data/trash")
		if c.Editorial.Trash.MaxSize == "" {
			c.Editorial.Trash.MaxSize = "1GB"
		}
		c.Mail.Queue.DefaultDir("./data/mail-queue")
		c.PluginData.DefaultDir("./data/plugin-data")
	}
	if c.Approval.ExternalChanges == "" {
		c.Approval.ExternalChanges = "allow"
	}
	if c.Approval.EmergencyRoles == nil {
		c.Approval.EmergencyRoles = []string{"admin"}
	}
	if c.Search.Statistics.KeepDays == 0 {
		c.Search.Statistics.KeepDays = 90
	}
	if c.Analytics.KeepDays == 0 {
		c.Analytics.KeepDays = 90
	}
	if c.Media.MaxUploadBytes == 0 {
		c.Media.MaxUploadBytes = 50 << 20
	}
	if len(c.Blocker.Methods) == 0 {
		c.Blocker.Methods = []string{"GET", "HEAD"}
	}
	if c.Blocker.MaxPathLen == 0 {
		c.Blocker.MaxPathLen = 2048
	}
	// Header mode has no default value: it is only active when authz.user_header is set (see authz.Policy).
	if c.Authz.UserHeader != "" && c.Authz.GroupsHeader == "" {
		c.Authz.GroupsHeader = "X-Auth-Request-Groups"
	}
	if c.Authz.UserHeader != "" && c.Authz.EmailHeader == "" {
		c.Authz.EmailHeader = "X-Auth-Request-Email"
	}
}

// validateSizes checks that the quotas of the media and the budget of the cache are sizes (see media.ParseSize).
func (c *Config) validateSizes() error {
	sizes := map[string]string{
		"media.quota": c.Media.Quota, "media.library_quota": c.Media.LibraryQuota, "cache.max_size": c.Cache.MaxSize,
		"publish.cache_size": c.Publish.CacheSize,
	}
	if c.Mode == ModeEditorial {
		sizes["editorial.trash.max_size"] = c.Editorial.Trash.MaxSize
	}
	for key, size := range sizes {
		if _, err := media.ParseSize(size); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	return nil
}

func (c *Config) validate() error {
	if err := c.validateSizes(); err != nil {
		return err
	}
	if err := c.AI.validate(c.Plugins, c.Mode == ModeEditorial); err != nil {
		return err
	}
	if err := c.Live.CacheTags.validate(); err != nil {
		return err
	}
	if err := c.TLS.validate(c); err != nil {
		return err
	}
	if err := c.Live.Notify.validate(c.Listen); err != nil {
		return err
	}
	if c.Mode == ModeEditorial {
		if err := c.Editorial.Workers.validate(c); err != nil {
			return err
		}
	}
	if err := c.CheckLiveListen(); err != nil {
		return err
	}
	if err := c.validatePlugins(); err != nil {
		return err
	}
	if err := c.Catalog.validate(); err != nil {
		return err
	}
	if err := c.Log.validate(); err != nil {
		return err
	}
	if c.Search.Statistics.KeepDays < 0 {
		return fmt.Errorf("search.statistics.keep_days: %d is less than 0", c.Search.Statistics.KeepDays)
	}
	if c.Analytics.KeepDays < 0 {
		return fmt.Errorf("analytics.keep_days: %d is less than 0", c.Analytics.KeepDays)
	}
	if err := c.validateMail(); err != nil {
		return err
	}
	if err := c.validateVisitors(); err != nil {
		return err
	}
	if err := c.validateLocations(); err != nil {
		return err
	}
	switch c.Mode {
	case ModeLive, ModeAudit:
		if c.Publish.Dir == "" {
			return fmt.Errorf("mode %q requires publish.dir", c.Mode)
		}
	case ModeEditorial:
		if c.Publish.Dir == "" {
			return fmt.Errorf("mode %q requires publish.dir", c.Mode)
		}
		if len(c.Mounts) == 0 {
			return fmt.Errorf("mode %q requires at least one mount", c.Mode)
		}
		for _, mount := range c.Mounts {
			if err := validateMount(mount); err != nil {
				return fmt.Errorf("mount %s: %w", mount.Path, err)
			}
		}
		if err := c.validatePrivate("drafts", "the drafts", c.Drafts); err != nil {
			return err
		}
		if err := c.validatePrivate("user_settings", "the user settings", c.UserSettings); err != nil {
			return err
		}
		if err := c.validatePrivate("journal", "the journal", c.Journal); err != nil {
			return err
		}
		if sameStorage(
			c.UserSettings,
			c.Drafts,
		) { // the drafts are pruned at the start: files that are not drafts of existing pages go
			return fmt.Errorf(
				"user_settings: the storage is the one of the drafts; give the user settings one of their own",
			)
		}
		for key, other := range map[string]Mount{"drafts": c.Drafts, "user_settings": c.UserSettings} {
			if sameStorage(c.Journal, other) {
				return fmt.Errorf("journal: the storage is the one of %s; give the journal one of its own", key)
			}
		}
		if err := c.validatePrivate("tasks", "the tasks", c.Tasks); err != nil {
			return err
		}
		for key, other := range map[string]Mount{
			"drafts": c.Drafts, "user_settings": c.UserSettings, "journal": c.Journal,
		} {
			if sameStorage(c.Tasks, other) {
				return fmt.Errorf("tasks: the storage is the one of %s; give the tasks one of their own", key)
			}
		}
		if err := c.validatePrivate("workspaces", "the workspaces", c.Workspaces); err != nil {
			return err
		}
		for key, other := range map[string]Mount{
			"drafts": c.Drafts, "user_settings": c.UserSettings, "journal": c.Journal, "tasks": c.Tasks,
		} {
			if sameStorage(c.Workspaces, other) {
				return fmt.Errorf("workspaces: the storage is the one of %s; give the workspaces one of their own", key)
			}
		}
		if err := c.validatePrivate("mail.queue", "the waiting e-mails", c.Mail.Queue); err != nil {
			return err
		}
		for key, other := range c.privateStorages() {
			if key != "mail.queue" && sameStorage(c.Mail.Queue, other) {
				return fmt.Errorf("mail.queue: the storage is the one of %s; give the waiting e-mails one of their own",
					key)
			}
		}
		if err := c.validatePrivate("plugin_data", "the data of the plugins", c.PluginData); err != nil {
			return err
		}
		for key, other := range c.privateStorages() {
			if key != "plugin_data" && sameStorage(c.PluginData, other) {
				return fmt.Errorf("plugin_data: the storage is the one of %s; give the data of the plugins one "+
					"of their own", key)
			}
		}
		if err := c.validatePrivate("preview_links", "the preview links", c.PreviewLinks); err != nil {
			return err
		}
		for key, other := range c.privateStorages() {
			if key != "preview_links" && sameStorage(c.PreviewLinks, other) {
				return fmt.Errorf("preview_links: the storage is the one of %s; give the preview links one of their "+
					"own", key)
			}
		}
		if days := c.Editorial.PreviewLinks.MaxDays; days < 0 || days > 365 {
			return fmt.Errorf("editorial.preview_links.max_days: %d is no number of days from 1 to 365", days)
		}
		if err := c.validatePrivate("trash", "what is deleted", c.Trash); err != nil {
			return err
		}
		for key, other := range c.privateStorages() {
			if key != "trash" && sameStorage(c.Trash, other) {
				return fmt.Errorf("trash: the storage is the one of %s; give the trash one of its own", key)
			}
		}
		if days := c.Editorial.Trash.KeepDays; days < 0 || days > 365 {
			return fmt.Errorf("editorial.trash.keep_days: %d is no number of days from 1 to 365", days)
		}
		if err := c.validateLeader(); err != nil {
			return err
		}
		wake := c.Editorial.Wake
		if err := CheckSecret("editorial.wake.token", wake.TokenEnv, wake.TokenFile, false); err != nil {
			return err
		}
		if err := validateEditorialURL(c.Editorial.URL); err != nil {
			return err
		}
		switch c.Approval.ExternalChanges {
		case "allow", "deny":
		default:
			return fmt.Errorf("approval.external_changes: %q is neither allow nor deny", c.Approval.ExternalChanges)
		}
	default:
		return fmt.Errorf("unknown mode %q (live|editorial|audit)", c.Mode)
	}
	if days := c.Publish.HTML.HorizonDays; days < 0 || days > maxHorizonDays {
		return fmt.Errorf("publish.html.horizon_days: %d, not between 1 and %d", days, maxHorizonDays)
	}
	for _, d := range []string{c.Live.PollInterval, c.Cache.TTL, c.Cache.MaxAge, c.Publish.Wait} {
		if _, err := time.ParseDuration(d); err != nil {
			return fmt.Errorf("invalid duration %q: %w", d, err)
		}
	}
	for _, proxy := range c.TrustedProxies {
		if _, err := parseProxy(proxy); err != nil {
			return fmt.Errorf("trusted_proxies: %q is neither an IP address nor a CIDR range", proxy)
		}
	}
	return nil
}

// validatePrivate makes sure a storage of the editorial server that holds no content (the drafts, the user settings)
// stays apart from what is published: it must not lie in (or around) a mount, or its files would become content and be
// published, and not in the release store, which the live servers read. key names the storage in the configuration,
// what in the messages.
func (c *Config) validatePrivate(key, what string, storage Mount) error {
	if storage.Path != "" {
		return fmt.Errorf("%s: no path, please: %s are not mounted into the virtual file system", key, what)
	}
	switch storage.Driver {
	case "fs":
		if storage.Dir == "" {
			return fmt.Errorf("%s: driver fs needs a dir", key)
		}
		if location, err := objectstore.ParseLocation(storage.Dir); err == nil && location.IsBucket() {
			return fmt.Errorf("%s: driver fs takes a directory; a bucket (%s) needs the driver %s", key, storage.Dir,
				location.Service)
		}
		for _, mount := range c.Mounts {
			if mount.Driver == "fs" && overlaps(storage.Dir, mount.Dir) {
				return fmt.Errorf(
					"%s.dir %q overlaps the mount %s (%s): %s would become content and be published; "+
						"choose a directory beside it",
					key,
					storage.Dir,
					mount.Path,
					mount.Dir,
					what,
				)
			}
		}
		if overlaps(storage.Dir, c.Publish.Dir) {
			return fmt.Errorf(
				"%s.dir %q overlaps publish.dir (%s), which holds only what is published; choose a directory beside it",
				key,
				storage.Dir,
				c.Publish.Dir,
			)
		}
	case "sql":
		for _, mount := range c.Mounts {
			if sameStorage(mount, storage) {
				return fmt.Errorf(
					"%s: the table %q is the one of the mount %s: %s would become content; "+
						"give them a table of their own",
					key,
					sqlTable(storage.Table),
					mount.Path,
					what,
				)
			}
		}
	case objectstore.ServiceS3, objectstore.ServiceAzure, objectstore.ServiceGCS:
		if location, err := objectstore.ParseLocation(storage.Dir); err != nil || location.Service != storage.Driver {
			return fmt.Errorf("%s: driver %s needs a dir %s://bucket/prefix, not %q", key, storage.Driver,
				storage.Driver, storage.Dir)
		}
	case "mem":
	default:
		return fmt.Errorf("%s: unknown driver %q (fs|mem|sql|s3|azblob|gs)", key, storage.Driver)
	}
	return nil
}

// validateMount checks a mount of the working tree in a bucket: a dir of its service, and its rescan and cache; and
// that a mount in a directory has no bucket for its dir.
func validateMount(mount Mount) error {
	location, err := objectstore.ParseLocation(mount.Dir)
	if !inBucket(mount.Driver) {
		if err == nil && location.IsBucket() {
			return fmt.Errorf("driver %s takes no bucket; %s needs the driver %s", mount.Driver, mount.Dir,
				location.Service)
		}
		if mount.Rescan != "" || mount.Cache != "" {
			return errors.New("rescan and cache are for a mount in a bucket")
		}
		return nil
	}
	if err != nil || location.Service != mount.Driver {
		return fmt.Errorf("driver %s needs a dir %s://bucket/prefix, not %q", mount.Driver, mount.Driver, mount.Dir)
	}
	if mount.Rescan != "" {
		if rescan, err := time.ParseDuration(mount.Rescan); err != nil || rescan != 0 && rescan < 10*time.Second {
			return fmt.Errorf("rescan %q: a duration of at least 10s (or 0: only at the start)", mount.Rescan)
		}
	}
	if _, err := media.ParseSize(mount.Cache); err != nil {
		return fmt.Errorf("cache: %w", err)
	}
	return nil
}

// privateStorages are the storages of the editorial server that hold no content, by their key in the configuration.
func (c *Config) privateStorages() map[string]Mount {
	return map[string]Mount{
		"drafts": c.Drafts, "user_settings": c.UserSettings, "journal": c.Journal, "tasks": c.Tasks,
		"workspaces": c.Workspaces, "mail.queue": c.Mail.Queue, "plugin_data": c.PluginData,
		"preview_links": c.PreviewLinks, "trash": c.Trash,
	}
}

// PreviewLinksEnabled says whether the editors may make preview links (editorial.preview_links.enabled, default true).
func (c *Config) PreviewLinksEnabled() bool {
	enabled := c.Editorial.PreviewLinks.Enabled
	return enabled == nil || *enabled
}

// MCPEnabled says whether the editorial server answers agents at /_camus/api/mcp (editorial.mcp.enabled, default
// true).
func (c *Config) MCPEnabled() bool {
	enabled := c.Editorial.MCP.Enabled
	return enabled == nil || *enabled
}

// MCPOAuth says whether the apps of the agents connect to the MCP server through OAuth (editorial.mcp.oauth, default
// true), where the server answers at all.
func (c *Config) MCPOAuth() bool {
	oauth := c.Editorial.MCP.OAuth
	return c.MCPEnabled() && (oauth == nil || *oauth)
}

// TrashEnabled says whether what the editors delete goes into the trash (editorial.trash.enabled, default true).
func (c *Config) TrashEnabled() bool {
	enabled := c.Editorial.Trash.Enabled
	return enabled == nil || *enabled
}

// TrashKeep is how long the trash keeps a deletion (editorial.trash.keep_days, default 30 days).
func (c *Config) TrashKeep() time.Duration {
	days := c.Editorial.Trash.KeepDays
	if days <= 0 {
		days = 30
	}
	return time.Duration(days) * 24 * time.Hour
}

// TrashMaxSize is how many bytes the trash holds together (editorial.trash.max_size, default 1GB).
func (c *Config) TrashMaxSize() int64 {
	size, _ := media.ParseSize(c.Editorial.Trash.MaxSize) // checked with the configuration
	return size
}

// PreviewLinkDays is how many days a preview link lasts at most (editorial.preview_links.max_days, default 30).
func (c *Config) PreviewLinkDays() int {
	if days := c.Editorial.PreviewLinks.MaxDays; days > 0 {
		return days
	}
	return 30
}

// DefaultDir gives a storage of the editorial server that says nothing of where it lies the directory dir, one with a
// directory the driver fs, and one with a bucket the driver of its service (s3://… s3, azblob://… azblob, gs://… gs).
// A program built on Core gives the storages of its own section their defaults so (see server.PrivateStorage).
func (m *Mount) DefaultDir(dir string) {
	if m.Driver == "" && m.Dir == "" && m.DSN == "" {
		m.Dir = dir
	}
	location, err := objectstore.ParseLocation(m.Dir)
	switch {
	case m.Driver == "" && err == nil && location.IsBucket():
		m.Driver = location.Service
	case m.Driver == "" && m.Dir != "":
		m.Driver = "fs"
	}
}

// sameStorage says whether two storages share their files: directories of which one lies in the other, or the same
// table of the same database. Two mem storages never do (each is a store of its own).
func sameStorage(a, b Mount) bool {
	switch {
	case a.Driver == "fs" && b.Driver == "fs":
		return overlaps(a.Dir, b.Dir)
	case a.Driver == "sql" && b.Driver == "sql":
		return a.SQLDriver == b.SQLDriver && a.DSN == b.DSN && sqlTable(a.Table) == sqlTable(b.Table)
	}
	return false
}

// overlaps says whether one of two directories lies in the other (or both are the same).
func overlaps(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	inside := func(x, y string) bool { return x == y || strings.HasPrefix(x, y+string(filepath.Separator)) }
	return inside(absA, absB) || inside(absB, absA)
}

// sqlTable is the table the sql driver uses when none is given (see resource.NewSQL).
func sqlTable(t string) string {
	if t == "" {
		return "camus_resources"
	}
	return t
}

// TrustedProxyRanges returns trusted_proxies as address ranges (a single address is a range of one).
func (c *Config) TrustedProxyRanges() []netip.Prefix {
	var ranges []netip.Prefix
	for _, proxy := range c.TrustedProxies {
		if prefix, err := parseProxy(proxy); err == nil {
			ranges = append(ranges, prefix)
		}
	}
	return ranges
}

func parseProxy(proxy string) (netip.Prefix, error) {
	proxy = strings.TrimSpace(proxy)
	if strings.Contains(proxy, "/") {
		prefix, err := netip.ParsePrefix(proxy)
		return prefix.Masked(), err
	}
	addr, err := netip.ParseAddr(proxy)
	if err != nil {
		return netip.Prefix{}, err
	}
	addr = addr.Unmap()
	return netip.PrefixFrom(addr, addr.BitLen()), nil
}

// VariantsConfig translates the configuration for the variants service.
func (c *Config) VariantsConfig() media.Config {
	variants := c.Media.Variants
	return media.Config{
		Disabled:        variants.Disabled,
		Widths:          variants.Widths,
		ThumbnailWidths: variants.ThumbnailWidths,
		Formats:         variants.Formats,
		Ratios:          variants.Ratios,
		JPEGQuality:     variants.JPEGQuality,
		WebPQuality:     variants.WebPQuality,
		AVIFQuality:     variants.AVIFQuality,
		MaxPixels:       variants.MaxPixels,
		Concurrency:     variants.Concurrency,
		MemoryBytes:     variants.MemoryBytes,
		Dir:             variants.Dir,
		MaxDirBytes:     variants.MaxDirBytes,
	}
}

// Duration reads a duration of the configuration ("30s"); 0 if it cannot be read.
func (c *Config) Duration(s string) time.Duration { d, _ := time.ParseDuration(s); return d }

// MediaQuotas returns the quota of every site (unless its definition sets its own) and that of the library, in bytes
// (0: no limit). validate has checked them.
func (c *Config) MediaQuotas() (sites, library int64) {
	sites, _ = media.ParseSize(c.Media.Quota)
	library, _ = media.ParseSize(c.Media.LibraryQuota)
	return sites, library
}

// CacheBytes is the budget of the memory cache in bytes (cache.max_size; validate has checked it).
func (c *Config) CacheBytes() int64 {
	size, _ := media.ParseSize(c.Cache.MaxSize)
	return size
}

// PublishVariants says whether a release takes along the image variants its pages show (publish.variants, default
// true).
func (c *Config) PublishVariants() bool { return c.Publish.Variants == nil || *c.Publish.Variants }

// PublishHTML is the section publish.html (editorial only, see publish/html.go): a release keeps the HTML of its pages
// as visitors who have not signed in get them, in each state they take until the end of the horizon (the events they
// list, the rights of their images). The live servers deliver it, and the audit server shows what visitors got at a
// time.
type PublishHTML struct {
	// Enabled: default true. false: releases keep no HTML, the live servers render every page.
	Enabled *bool `yaml:"enabled"`
	// HorizonDays: how far the versions of the pages reach after a publish, in days (default 365). The editorial
	// server renews the HTML of the live release before a quarter of it is left.
	HorizonDays int `yaml:"horizon_days"`
}

// PublishHTML says whether a release keeps the HTML of its pages (publish.html.enabled, default true).
func (c *Config) PublishHTML() bool { return c.Publish.HTML.Enabled == nil || *c.Publish.HTML.Enabled }

// HTMLHorizon is how far the HTML of a release reaches (publish.html.horizon_days, default a year).
func (c *Config) HTMLHorizon() time.Duration {
	days := c.Publish.HTML.HorizonDays
	if days == 0 {
		days = 365
	}
	return time.Duration(days) * 24 * time.Hour
}

// maxHorizonDays is how far ahead the HTML of a release may reach at most: ten years.
const maxHorizonDays = 3650

// StripLocation says whether uploads lose their location (media.strip_location, default true).
func (c *Config) StripLocation() bool { return c.Media.StripLocation == nil || *c.Media.StripLocation }

// ConvertHEIC says whether a HEIC upload becomes a JPEG (media.convert_heic, default true).
func (c *Config) ConvertHEIC() bool { return c.Media.ConvertHEIC == nil || *c.Media.ConvertHEIC }

// Mounted says whether the virtual file system holds anything at dir: a mount covers it, or lies inside it (the library
// may be mounted as a whole, or only /library/media).
func (c *Config) Mounted(dir string) bool {
	for _, m := range c.Mounts {
		mountPath := "/" + strings.Trim(m.Path, "/")
		if mountPath == "/" || mountPath == dir || strings.HasPrefix(dir, mountPath+"/") ||
			strings.HasPrefix(mountPath, dir+"/") {
			return true
		}
	}
	return false
}

// validateVisitors checks the accounts of the visitors and the mail they need: an address to send from, and a duration
// for the sessions.
func (c *Config) validateVisitors() error {
	visitors := c.Visitors
	if visitors.Dir == "" {
		if len(visitors.Providers) > 0 {
			return errors.New("visitors.providers needs the accounts of the visitors (visitors.dir)")
		}
		return nil
	}
	if visitors.SessionTTL != "" {
		if d, err := time.ParseDuration(visitors.SessionTTL); err != nil || d < time.Minute {
			return fmt.Errorf("visitors.session_ttl: %q is not a duration of at least a minute", visitors.SessionTTL)
		}
	}
	switch visitors.CookieSecure {
	case "", "auto", "always", "never":
	default:
		return fmt.Errorf("visitors.cookie_secure must be auto, always or never, got %q", visitors.CookieSecure)
	}
	if visitors.AnnounceDelay != "" {
		if d, err := time.ParseDuration(visitors.AnnounceDelay); err != nil || d <= 0 {
			return fmt.Errorf("visitors.announce_delay: %q is not a positive duration", visitors.AnnounceDelay)
		}
	}
	if c.Mail.From == "" {
		return errors.New("visitors: the invitations need an address to be sent from (mail.from)")
	}
	return nil
}

// validateMail checks the address the e-mails are sent from, where there is one, and their rate.
func (c *Config) validateMail() error {
	if c.Mail.PerMinute < 0 {
		return fmt.Errorf("mail.per_minute must not be negative, got %d", c.Mail.PerMinute)
	}
	smtp := c.Mail.SMTP
	if smtp.Username == "" && (smtp.PasswordEnv != "" || smtp.PasswordFile != "") {
		return errors.New("mail.smtp: a password without username")
	}
	// A username needs a password: without one Camus would sign in with an empty password, and the mail server would
	// refuse every e-mail.
	if err := CheckSecret("mail.smtp.password", smtp.PasswordEnv, smtp.PasswordFile, smtp.Username != ""); err != nil {
		return err
	}
	if c.Mail.From == "" {
		return nil
	}
	if _, err := mail.ParseAddress(c.Mail.From); err != nil {
		return fmt.Errorf("mail.from %q is no address: %w", c.Mail.From, err)
	}
	return nil
}

// validateEditorialURL checks the address of the editorial UI: http or https, a host, nothing after it (the UI lies at
// /_camus/ui/ of the host).
func validateEditorialURL(raw string) error {
	if raw == "" {
		return nil
	}
	address, err := url.Parse(raw)
	if err != nil || address.Scheme != "https" && address.Scheme != "http" || address.Host == "" ||
		strings.Trim(address.Path, "/") != "" || address.RawQuery != "" || address.Fragment != "" {
		return fmt.Errorf("editorial.url: %q is not the address of a host, as in https://editorial.example.org", raw)
	}
	return nil
}

// Notifies says whether the editorial server tells its people by e-mail of what they are to do or hear of (requests to
// approve, decisions, tasks; see admin/notify.go): whenever it has an address to send from (mail.from).
func (c *Config) Notifies() bool { return c.Mode == ModeEditorial && c.Mail.From != "" }

// EditorialURL is editorial.url without a slash at its end.
func (c *Config) EditorialURL() string { return strings.TrimRight(c.Editorial.URL, "/") }

// EditorialHost is the host of editorial.url, in lower case and without its port; "" without editorial.url.
func (c *Config) EditorialHost() string {
	if c.Editorial.URL == "" {
		return ""
	}
	address, err := url.Parse(c.Editorial.URL)
	if err != nil {
		return ""
	}
	return strings.ToLower(address.Hostname())
}

// SharesListen says whether the live server beside the editorial server listens on the address of the editorial
// server itself (live.listen the same as listen, never port 0): one port for both, as on a single machine with nothing
// in front of it. With editorial.own_host a request for the host of editorial.url goes to the editorial server, every
// other to the live server; without it the path decides (see SplitsByPath).
func (c *Config) SharesListen() bool {
	if c.Mode != ModeEditorial || c.Live.Listen == "" || c.Live.Listen != c.Listen {
		return false
	}
	_, port, err := net.SplitHostPort(c.Listen)
	return err == nil && port != "0"
}

// SplitsByPath says whether the editorial server and the live server beside it share one address (see SharesListen)
// without a host of its own for the editorial server: what lies below /_camus/ goes to the editorial server, every
// other path to the live server, on every host. The live server has nothing below /_camus/ (its functions lie below
// the path of the functions of each site), so the two never claim the same address: one name and one port are all a
// platform has to give, as for an installation by a click; the editorial server shows the pages of the working tree
// below /_camus/preview/ then (see server.openHandler).
func (c *Config) SplitsByPath() bool { return c.SharesListen() && !c.Editorial.OwnHost }

// PageRoles are the roles of which the server requires one for every page and file of the sites it serves: the
// editors see everything on the editorial server, the auditors on the audit server. nil on the live server, where the
// metadata of the pages and files say who may see them (see package access).
func (c *Config) PageRoles() []string {
	switch c.Mode {
	case ModeLive:
		return nil
	case ModeEditorial:
		return []string{"editor"}
	default:
		return []string{"auditor"}
	}
}

// LocalAuthEnabled says whether the built-in users (name/password) are active: explicitly through authz.local.enabled,
// otherwise automatically in editorial and audit mode as long as neither a gateway header nor a development user is
// configured. Live needs no login.
func (c *Config) LocalAuthEnabled() bool {
	if c.Mode == ModeLive {
		return false
	}
	if c.Authz.Local.Enabled != nil {
		return *c.Authz.Local.Enabled
	}
	return c.Authz.UserHeader == "" && c.Authz.DevUser == ""
}
