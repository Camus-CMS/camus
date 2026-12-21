package config

import (
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
)

func TestTrustedProxies(t *testing.T) {
	load := func(proxies string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "mode: live\npublish: {dir: /tmp/releases}\ntrust_forwarded_host: true\ntrusted_proxies: " + proxies + "\n"
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load(`["10.0.0.0/8", " 192.168.1.5 ", "::1", "10.1.2.3/8"]`)
	if err != nil {
		t.Fatal(err)
	}
	ranges := cfg.TrustedProxyRanges()
	if len(ranges) != 4 || ranges[0].String() != "10.0.0.0/8" || ranges[1].String() != "192.168.1.5/32" || ranges[2].String() != "::1/128" ||
		ranges[3].String() != "10.0.0.0/8" {
		t.Errorf("ranges: %v", ranges)
	}
	for _, bad := range []string{`["10.0.0.0/33"]`, `["proxy.local"]`, `["10.0.0"]`} {
		if _, err := load(bad); err == nil || !strings.Contains(err.Error(), "trusted_proxies") {
			t.Errorf("%s must be refused, got %v", bad, err)
		}
	}
}

func TestTheDraftsStayApartFromWhatIsPublished(t *testing.T) {
	load := func(drafts string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "mode: editorial\npublish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" +
			"  - {path: /sites/shop, driver: sql, sql_driver: pgx, dsn: postgres://db}\n" + drafts
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("")
	if err != nil || cfg.Drafts.Driver != "fs" || cfg.Drafts.Dir != "./content/drafts" {
		t.Fatalf("default: beside the sites, as a directory: %+v %v", cfg.Drafts, err)
	}
	for drafts, ok := range map[string]bool{
		"drafts: {dir: /var/camus/drafts}": true, // fs is the driver for a directory
		"drafts: {driver: mem}":            true,
		"drafts: {driver: sql, sql_driver: pgx, dsn: postgres://db, table: drafts}": true,
		// inside a mount: the drafts would be published
		"drafts: {dir: ./content/sites/drafts}": false,
		"drafts: {dir: ./content}":              false, // around a mount
		"drafts: {dir: ./data/releases/drafts}": false, // in the release store
		// the table of the shop mount
		"drafts: {driver: sql, sql_driver: pgx, dsn: postgres://db}": false,
		"drafts: {path: /drafts, dir: ./drafts}":                     false, // not mounted
		"drafts: {driver: s3}":                                       false,
	} {
		_, err := load(drafts + "\n")
		if ok && err != nil {
			t.Errorf("%s: %v", drafts, err)
		}
		if !ok && (err == nil || !strings.Contains(err.Error(), "drafts")) {
			t.Errorf("%s must be refused, got %v", drafts, err)
		}
	}
	// live and audit know no drafts
	file := filepath.Join(t.TempDir(), "camus.yaml")
	if err := os.WriteFile(file, []byte("mode: live\npublish: {dir: /tmp/releases}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(file, ""); err != nil || cfg.Drafts.Driver != "" {
		t.Errorf("live: %+v %v", cfg.Drafts, err)
	}
}

func TestTheUserSettingsHaveAStorageOfTheirOwn(t *testing.T) {
	load := func(settings string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "mode: editorial\npublish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" +
			"  - {path: /sites/shop, driver: sql, sql_driver: pgx, dsn: postgres://db}\ndrafts: {dir: ./content/drafts}\n" + settings
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("")
	if err != nil || cfg.UserSettings.Driver != "fs" || cfg.UserSettings.Dir != "./data/user-settings" {
		t.Fatalf("default: beside the releases, as a directory: %+v %v", cfg.UserSettings, err)
	}
	for settings, ok := range map[string]bool{
		"user_settings: {dir: /var/camus/user-settings}":                                          true,
		"user_settings: {driver: mem}":                                                            true,
		"user_settings: {driver: sql, sql_driver: pgx, dsn: postgres://db, table: user_settings}": true,
		// inside a mount: they would be published
		"user_settings: {dir: ./content/sites/settings}": false,
		// in the release store
		"user_settings: {dir: ./data/releases/settings}": false,
		// the drafts' storage, which is pruned
		"user_settings: {dir: ./content/drafts}": false,
		// the table of the shop mount
		"user_settings: {driver: sql, sql_driver: pgx, dsn: postgres://db}": false,
		"user_settings: {path: /settings, dir: ./settings}":                 false, // not mounted
		"user_settings: {driver: s3}":                                       false,
	} {
		_, err := load(settings + "\n")
		if ok && err != nil {
			t.Errorf("%s: %v", settings, err)
		}
		if !ok && (err == nil || !strings.Contains(err.Error(), "user_settings")) {
			t.Errorf("%s must be refused, got %v", settings, err)
		}
	}
	// live and audit keep no user settings
	file := filepath.Join(t.TempDir(), "camus.yaml")
	if err := os.WriteFile(file, []byte("mode: live\npublish: {dir: /tmp/releases}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(file, ""); err != nil || cfg.UserSettings.Driver != "" {
		t.Errorf("live: %+v %v", cfg.UserSettings, err)
	}
}

func TestTheJournalAndTheApproval(t *testing.T) {
	load := func(extra string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "mode: editorial\npublish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" +
			"drafts: {dir: ./content/drafts}\nuser_settings: {dir: ./data/user-settings}\n" + extra
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("")
	if err != nil || cfg.Journal.Driver != "fs" || cfg.Journal.Dir != "./data/journal" {
		t.Fatalf("default: beside the releases, as a directory: %+v %v", cfg.Journal, err)
	}
	if cfg.Approval.Required || cfg.Approval.ExternalChanges != "allow" || len(cfg.Approval.EmergencyRoles) != 1 ||
		cfg.Approval.EmergencyRoles[0] != "admin" {
		t.Fatalf("default: no approval required; when it is, changes from outside pass and admins have the emergency: %+v",
			cfg.Approval)
	}
	if cfg, err := load("approval: {required: true, emergency_roles: []}\n"); err != nil || len(cfg.Approval.EmergencyRoles) != 0 {
		t.Fatalf("no emergency at all: %+v %v", cfg.Approval, err)
	}
	for extra, key := range map[string]string{
		"journal: {dir: ./content/sites/journal}": "journal", // it would be published
		"journal: {dir: ./data/releases/journal}": "journal",
		"journal: {dir: ./content/drafts}":        "journal",
		"journal: {dir: ./data/user-settings}":    "journal",
		"approval: {external_changes: sometimes}": "approval.external_changes",
	} {
		if _, err := load(extra + "\n"); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s must be refused, got %v", extra, err)
		}
	}
}

func TestTheTasksHaveAStorageOfTheirOwn(t *testing.T) {
	load := func(extra string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "mode: editorial\npublish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" +
			"drafts: {dir: ./content/drafts}\nuser_settings: {dir: ./data/user-settings}\njournal: {dir: ./data/journal}\n" + extra
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("")
	if err != nil || cfg.Tasks.Driver != "fs" || cfg.Tasks.Dir != "./data/tasks" {
		t.Fatalf("default: beside the releases, as a directory: %+v %v", cfg.Tasks, err)
	}
	if _, err := load("tasks: {driver: mem}\n"); err != nil {
		t.Errorf("in memory: %v", err)
	}
	for _, extra := range []string{
		"tasks: {dir: ./content/sites/tasks}", // they would be published
		"tasks: {dir: ./data/releases/tasks}",
		"tasks: {dir: ./content/drafts}",
		"tasks: {dir: ./data/user-settings}",
		"tasks: {dir: ./data/journal}",
	} {
		if _, err := load(extra + "\n"); err == nil || !strings.Contains(err.Error(), "tasks") {
			t.Errorf("%s must be refused, got %v", extra, err)
		}
	}
}

func TestTheWaitingEMailsHaveAStorageOfTheirOwn(t *testing.T) {
	load := func(extra string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "mode: editorial\npublish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" +
			extra
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("")
	if err != nil || cfg.Mail.Queue.Driver != "fs" || cfg.Mail.Queue.Dir != "./data/mail-queue" {
		t.Fatalf("default: beside the other data, as a directory: %+v %v", cfg.Mail.Queue, err)
	}
	cfg, err = load("mail: {queue: {dir: s3://camus/mail-queue}}\n")
	if err != nil || cfg.Mail.Queue.Driver != "s3" {
		t.Errorf("in a bucket: %+v %v", cfg.Mail.Queue, err)
	}
	for _, extra := range []string{
		"mail: {queue: {dir: ./content/sites/mail}}", // they would be published
		"mail: {queue: {dir: ./data/tasks}}",
		"mail: {queue: {dir: ./data/user-settings}}",
		"mail: {queue: {driver: s3, dir: s3://camus/w}}\nworkspaces: {driver: s3, dir: s3://camus/w/x}",
	} {
		if _, err := load(extra + "\n"); err == nil || !strings.Contains(err.Error(), "mail.queue") {
			t.Errorf("%s must be refused, got %v", extra, err)
		}
	}
}

func TestTheLeaderNeedsALeaseAndAService(t *testing.T) {
	load := func(extra string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "mode: editorial\npublish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" + extra
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("editorial: {leader: {lease: camus-editorial, service: camus-editorial}}\n")
	if err != nil || cfg.Editorial.Leader.Lease != "camus-editorial" || cfg.Editorial.Leader.Service != "camus-editorial" {
		t.Fatalf("active/passive: %+v %v", cfg.Editorial.Leader, err)
	}
	for _, extra := range []string{
		"editorial: {leader: {lease: camus-editorial}}",
		"editorial: {leader: {service: camus-editorial}}",
	} {
		if _, err := load(extra + "\n"); err == nil || !strings.Contains(err.Error(), "editorial.leader") {
			t.Errorf("%s must be refused, got %v", extra, err)
		}
	}
}

func TestMounted(t *testing.T) {
	cfg := &Config{Mounts: []Mount{{Path: "/sites"}, {Path: "/library/media"}}}
	if !cfg.Mounted("/sites") || !cfg.Mounted("/sites/blog") || !cfg.Mounted("/library") || cfg.Mounted("/themes") {
		t.Error("mounted")
	}
	if (&Config{Mounts: []Mount{{Path: "/"}}}).Mounted("/library") != true {
		t.Error("a mount of everything")
	}
}

func TestTheAIAssistanceNamesAPlugin(t *testing.T) {
	plugins := map[string]Plugin{"openai": {Exec: "/camus-ai-openai"}}
	for _, bad := range []AI{
		{Plugin: "openai", Timeout: "soon"},
		{Plugin: "openai", DailyLimit: -1},
		{Plugin: "openai", Library: []string{"translate"}},
		{Plugin: "bedrock"},
		{Plugin: "openai", Functions: map[string]string{"tool": "openai"}},
		{Plugin: "openai", Functions: map[string]string{"tools": "claude"}},
		{Functions: map[string]string{"tools": "openai"}},
	} {
		if err := bad.validate(plugins, true); err == nil || !strings.Contains(err.Error(), "ai") {
			t.Errorf("%+v must be refused, got %v", bad, err)
		}
	}
	if err := (AI{Plugin: "openai", Timeout: "10m", Library: []string{"describe", "focus"}}).validate(plugins,
		true); err != nil {
		t.Error(err)
	}
	plugins["claude"] = Plugin{Exec: "/camus-ai-bedrock"}
	if err := (AI{Plugin: "openai", Functions: map[string]string{"tools": "claude", "help": "claude",
		"review": "claude"}}).validate(plugins, true); err != nil {
		t.Errorf("a plugin of its own for the help assistant and the review of packages: %v", err)
	}
	load := func(text string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	// a live server runs no plugin but those with live: true, and has no AI assistance: the same file serves both
	const ai = "ai: {plugin: openai, help: true}\nplugins: {openai: {exec: /camus-ai-openai}}\n"
	if cfg, err := load("mode: live\npublish: {dir: /tmp/releases}\n" + ai); err != nil || !cfg.AI.Help ||
		len(cfg.Plugins) != 0 {
		t.Errorf("live: %+v %v", cfg, err)
	}
	editorial := "mode: editorial\npublish: {dir: /tmp/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: " +
		t.TempDir() + "}\n"
	if cfg, err := load(editorial + ai); err != nil || cfg.AI.Plugin != "openai" {
		t.Errorf("editorial: %+v %v", cfg, err)
	}
	if _, err := load(editorial + "ai: {plugin: /camus-ai-openai}\n"); err == nil ||
		!strings.Contains(err.Error(), "no plugin") {
		t.Errorf("a program instead of a plugin must be refused, got %v", err)
	}
}

func TestTheLog(t *testing.T) {
	load := func(log string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "mode: live\npublish: {dir: /tmp/releases}\n" + log
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Log.Level != "info" || cfg.Log.Format != "json" || !cfg.Log.AccessLog() || cfg.Log.ServerTiming {
		t.Errorf("defaults: %+v", cfg.Log)
	}
	cfg, err = load("log: {level: debug, format: text, access: false, server_timing: true}\n")
	if err != nil || cfg.Log.AccessLog() || !cfg.Log.ServerTiming {
		t.Errorf("settings: %+v, %v", cfg, err)
	}
	for _, bad := range []string{"log: {level: verbose}\n", "log: {format: logfmt}\n"} {
		if _, err := load(bad); err == nil || !strings.Contains(err.Error(), "log.") {
			t.Errorf("%q must be refused, got %v", bad, err)
		}
	}
}

func TestTheVisitorsNeedASender(t *testing.T) {
	load := func(extra string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "mode: live\npublish: {dir: ./data/releases}\n" + extra
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("visitors: {dir: ./data/visitors, session_ttl: 24h}\nmail: {from: \"Camus <noreply@example.org>\"}\n")
	if err != nil || cfg.Visitors.Dir != "./data/visitors" || cfg.Mail.From != "Camus <noreply@example.org>" {
		t.Fatalf("visitors: %+v %+v %v", cfg.Visitors, cfg.Mail, err)
	}
	for extra, want := range map[string]string{
		"visitors: {dir: ./data/visitors}":                                          "mail.from",
		"visitors: {dir: ./data/visitors}\nmail: {from: noreply}":                   "mail.from",
		"visitors: {dir: ./data/visitors, session_ttl: 10s}\nmail: {from: a@b.c}":   "visitors.session_ttl",
		"visitors: {dir: ./data/visitors, cookie_secure: yes}\nmail: {from: a@b.c}": "visitors.cookie_secure",
		"visitors: {dir: ./data/visitors, announce_delay: 0s}\nmail: {from: a@b.c}": "visitors.announce_delay",
		"visitors: {dir: ./data/visitors}\nmail: {from: a@b.c, per_minute: -1}":     "mail.per_minute",
	} {
		if _, err := load(extra + "\n"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q must be refused for %s, got %v", extra, want, err)
		}
	}
}

// The stores the live servers share may lie in a bucket of S3 or a container of Azure, each below a prefix of its own.
func TestStoresInABucket(t *testing.T) {
	load := func(text string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		if err := os.WriteFile(file, []byte("mode: live\nmail: {from: camus@example.org}\n"+text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("publish: {dir: s3://camus/live/releases, cache_size: 32MB}\n" +
		"visitors: {dir: s3://camus/live/visitors}\nsearch: {statistics: {dir: ./data/search-statistics}}\n" +
		"s3: {region: eu-central-1, endpoint: 'https://minio.example.org:9000', path_style: true}\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ReleaseCacheBytes() != 32_000_000 || cfg.HashCacheFile() != "" {
		t.Errorf("cache %d, hash cache %q", cfg.ReleaseCacheBytes(), cfg.HashCacheFile())
	}
	cfg, err = load("publish: {dir: azblob://camus/live/releases}\nanalytics: {dir: s3://camus/live/releases}\n" +
		"azure: {account: camusdata, endpoint: 'http://127.0.0.1:10000/devstoreaccount1'}\n")
	if err != nil || cfg.HashCacheFile() != "" || cfg.Azure.Account != "camusdata" {
		t.Errorf("a container of Azure beside a bucket of S3 of the same name: %v", err)
	}
	cfg, err = load("publish: {dir: gs://camus/live/releases}\nvisitors: {dir: s3://camus/live/releases}\n" +
		"gcs: {endpoint: 'http://127.0.0.1:4443'}\n")
	if err != nil || cfg.BucketServices().GCS.Endpoint != "http://127.0.0.1:4443" {
		t.Errorf("a bucket of Google beside a bucket of S3 of the same name: %v", err)
	}
	if cfg, _ := load("publish: {dir: ./data/releases}\n"); cfg.HashCacheFile() != filepath.Join("data", "releases", "hashcache.json") ||
		cfg.ReleaseCacheBytes() != 64_000_000 {
		t.Errorf("a directory keeps the hash cache: %q", cfg.HashCacheFile())
	}
	for text, problem := range map[string]string{
		"publish: {dir: 's3://'}":           "publish.dir",
		"publish: {dir: s3://camus/a/../b}": "publish.dir",
		"publish: {dir: s3://camus/live}\nvisitors: {dir: s3://camus/live/visitors}":     "overlap",
		"publish: {dir: s3://camus}\nsearch: {statistics: {dir: s3://camus/statistics}}": "overlap",
		"publish: {dir: s3://camus/releases}\ns3: {endpoint: 'minio:9000'}":              "s3.endpoint",
		"publish: {dir: s3://camus/releases, cache_size: plenty}":                        "publish.cache_size",
		"publish: {dir: azblob://camus/releases}":                                        "azure.account",
		"publish: {dir: gcs://camus/releases}":                                           "publish.dir",
		"publish: {dir: gs://camus/releases}\ngcs: {endpoint: 'storage:4443'}":           "gcs.endpoint",
		"publish: {dir: gs://camus/live}\nanalytics: {dir: gs://camus/live/analytics}":   "overlap",
		"publish: {dir: azblob://camus/releases}\nazure: {account: a, endpoint: x}":      "azure.endpoint",
		"publish: {dir: azblob://camus}\nazure: {account: a}\n" +
			"visitors: {dir: azblob://camus/visitors}": "overlap",
		"publish: {dir: azblob://camus@camusdata}\nazure: {account: camusdata}\n" +
			"visitors: {dir: azblob://camus/visitors}": "overlap",
		"publish: {dir: azblob://camus@auditstore/releases}\n" +
			"azure: {account: camusdata, endpoint: 'https://blobs.example.org'}": "does not name the storage account",
	} {
		if _, err := load(text); err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%s: want an error about %s, got %v", text, problem, err)
		}
	}
	if _, err := load("publish: {dir: s3://camus/releases}\nvisitors: {dir: s3://camus/releases-of-visitors}\n" +
		"search: {statistics: {dir: s3://other}}\n"); err != nil {
		t.Errorf("prefixes of their own: %v", err)
	}
	// a location of Azure may name an account of its own, beside azure.account or without it
	if _, err := load("publish: {dir: azblob://camus@auditstore/releases}\n"); err != nil {
		t.Errorf("an account in the location alone: %v", err)
	}
	if _, err := load("publish: {dir: azblob://camus}\nvisitors: {dir: azblob://camus@auditstore}\n" +
		"azure: {account: camusdata, endpoint: 'http://127.0.0.1:10000/camusdata'}\n"); err != nil {
		t.Errorf("a container of the same name in another account: %v", err)
	}
}

// The storages of the editorial server may lie in a bucket of S3 as well, each below a prefix of its own.
func TestStoragesOfTheEditorialServerInABucket(t *testing.T) {
	load := func(text string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		base := "mode: editorial\npublish: {dir: s3://camus/releases}\n"
		if !strings.Contains(text, "mounts:") {
			base += "mounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n"
		}
		if err := os.WriteFile(file, []byte(base+text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("workspaces: {dir: s3://camus/editorial/workspaces}\n" +
		"drafts: {driver: s3, dir: s3://camus/editorial/drafts}\njournal: {dir: ./data/journal}\n" +
		"tasks: {dir: azblob://camus/editorial/tasks}\nuser_settings: {driver: azblob, dir: azblob://camus/settings}\n" +
		"azure: {account: camusdata}\nplugin_data: {dir: gs://camus/plugins}\nmail: {queue: {driver: gs, " +
		"dir: gs://camus/mail}}\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workspaces.Driver != "s3" || cfg.Drafts.Driver != "s3" || cfg.Journal.Driver != "fs" ||
		cfg.Tasks.Driver != "azblob" || cfg.UserSettings.Driver != "azblob" || cfg.PluginData.Driver != "gs" ||
		cfg.Mail.Queue.Driver != "gs" {
		t.Errorf("the drivers: %+v %+v %+v %+v", cfg.Workspaces, cfg.Drafts, cfg.Journal, cfg.Tasks)
	}
	for text, problem := range map[string]string{
		"workspaces: {driver: fs, dir: s3://camus/workspaces}":                              "driver s3",
		"workspaces: {driver: s3, dir: ./data/workspaces}":                                  "s3://bucket/prefix",
		"workspaces: {driver: azblob, dir: s3://camus/workspaces}":                          "azblob://bucket/prefix",
		"workspaces: {driver: fs, dir: azblob://camus/workspaces}":                          "driver azblob",
		"workspaces: {dir: azblob://camus/workspaces}":                                      "azure.account",
		"workspaces: {driver: gs, dir: s3://camus/workspaces}":                              "gs://bucket/prefix",
		"workspaces: {dir: s3://camus/releases/workspaces}":                                 "overlap",
		"workspaces: {dir: s3://camus/editorial}\ntasks: {dir: s3://camus/editorial/tasks}": "overlap",
	} {
		if _, err := load(text + "\n"); err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%s: want an error about %s, got %v", text, problem, err)
		}
	}
}

// The working tree may lie in a bucket, a mount below a prefix of its own, with how often it is listed anew and how much
// of it memory keeps.
func TestTheWorkingTreeInABucket(t *testing.T) {
	load := func(text string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		base := "mode: editorial\npublish: {dir: s3://camus/releases}\n"
		if err := os.WriteFile(file, []byte(base+text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("azure: {account: camusdata}\nmounts:\n  - {path: /, dir: s3://camus/content}\n" +
		"  - {path: /library, driver: azblob, dir: azblob://library, rescan: 0, cache: 1GiB}\n" +
		"  - {path: /site-store, driver: gs, dir: gs://camus/site-store, rescan: 30s}\n")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Mounts[0].Driver != "s3" {
		t.Errorf("the driver of a bucket: %+v", cfg.Mounts[0])
	}
	for i, want := range []objectstore.TreeOptions{
		{Rescan: objectstore.DefaultTreeRescan}, {CacheBytes: 1 << 30}, {Rescan: 30 * time.Second},
	} {
		if got := cfg.Mounts[i].TreeOptions(); got.Rescan != want.Rescan || got.CacheBytes != want.CacheBytes {
			t.Errorf("the options of %s: %+v", cfg.Mounts[i].Path, got)
		}
	}
	for text, problem := range map[string]string{
		"mounts:\n  - {path: /, driver: fs, dir: s3://camus/content}":                          "driver s3",
		"mounts:\n  - {path: /, driver: s3, dir: ./content}":                                   "s3://bucket/prefix",
		"mounts:\n  - {path: /, driver: gs, dir: s3://camus/content}":                          "gs://bucket/prefix",
		"mounts:\n  - {path: /, dir: s3://camus/content, rescan: 1s}":                          "at least 10s",
		"mounts:\n  - {path: /, dir: s3://camus/content, rescan: soon}":                        "rescan",
		"mounts:\n  - {path: /, dir: s3://camus/content, cache: plenty}":                       "cache",
		"mounts:\n  - {path: /, driver: fs, dir: ./content, rescan: 1m}":                       "rescan and cache",
		"mounts:\n  - {path: /, dir: azblob://camus/content}":                                  "azure.account",
		"mounts:\n  - {path: /, dir: s3://camus/releases/content}":                             "overlap",
		"mounts:\n  - {path: /, dir: s3://camus/content}\ndrafts: {dir: s3://camus/content/d}": "overlap",
		"mounts:\n  - {path: /, dir: s3://camus}\n  - {path: /site-store, dir: s3://camus/s}":  "overlap",
	} {
		if _, err := load(text + "\n"); err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%s: want an error about %s, got %v", text, problem, err)
		}
	}
}

// The editorial server tells its people by e-mail whenever it has an address to send from; editorial.url is where the
// links of the e-mails lead.
func TestTheEditorialServerSendsEMailsWithAnAddressToSendFrom(t *testing.T) {
	load := func(mode, text string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		base := "publish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n"
		if err := os.WriteFile(file, []byte(base+text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, mode)
	}
	cfg, err := load("editorial", "editorial: {url: \"https://editorial.example.org/\"}\nmail: {from: camus@example.org}\n")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Notifies() || cfg.EditorialURL() != "https://editorial.example.org" {
		t.Errorf("notifies %v, url %q", cfg.Notifies(), cfg.EditorialURL())
	}
	if cfg, err := load("editorial", ""); err != nil || cfg.Notifies() {
		t.Errorf("without mail.from: %v %v", cfg.Notifies(), err)
	}
	if cfg, err := load("live", "mail: {from: camus@example.org}\n"); err != nil || cfg.Notifies() {
		t.Errorf("the live server: %v %v", cfg.Notifies(), err)
	}
	for _, text := range []string{
		"editorial: {url: editorial.example.org}", "editorial: {url: \"ftp://editorial.example.org\"}",
		"editorial: {url: \"https://editorial.example.org/_camus/ui/\"}", "mail: {from: \"no sender\"}",
	} {
		if _, err := load("editorial", text+"\n"); err == nil {
			t.Errorf("%s: want an error", text)
		}
	}
}

func TestTheCacheTagsOfTheLiveServers(t *testing.T) {
	load := func(cacheTags string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "mode: live\npublish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" +
			"live: {cache_tags: " + cacheTags + "}\n"
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("{}")
	if err != nil || cfg.Live.CacheTags.Enabled() {
		t.Fatalf("none by default: %+v %v", cfg.Live.CacheTags, err)
	}
	cfg, err = load("{header: surrogate-key}")
	if got := cfg.Live.CacheTags; err != nil || got.Header != "Surrogate-Key" || got.Separator != " " || got.Max != 50 {
		t.Fatalf("Fastly: %+v %v", got, err)
	}
	cfg, err = load("{header: Edge-Cache-Tag, max: 128}")
	if got := cfg.Live.CacheTags; err != nil || got.Separator != "," || got.Max != 128 {
		t.Fatalf("Akamai: %+v %v", got, err)
	}
	for _, bad := range []string{`{header: "Cache Tag"}`, `{header: Cache-Tag, separator: ";"}`, `{header: Cache-Tag, max: 1}`} {
		if _, err := load(bad); err == nil || !strings.Contains(err.Error(), "live.cache_tags") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestTheNoticesToTheLiveServers(t *testing.T) {
	load := func(mode, notify string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "publish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" +
			"live: {notify: " + notify + "}\n"
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, mode)
	}
	t.Setenv("CAMUS_TEST_NOTIFY", "s3cret")
	cfg, err := load(ModeEditorial, "{servers: [\"http://camus-live-notify:8081\"], token_env: CAMUS_TEST_NOTIFY}")
	if err != nil || cfg.Live.Notify.NotifyTimeout() != 15*time.Second {
		t.Fatalf("the editorial server: %+v %v", cfg.Live.Notify, err)
	}
	if token, err := cfg.Live.Notify.Token(); token != "s3cret" || err != nil {
		t.Fatalf("the token: %q %v", token, err)
	}
	if _, err := load(ModeLive, "{listen: \":8081\", token_env: CAMUS_TEST_NOTIFY, timeout: 5s}"); err != nil {
		t.Fatalf("a live server: %v", err)
	}
	// A command, camus user say, loads the configuration of a server without its secrets; the server reads the token
	// when it starts.
	for mode, notify := range map[string]string{
		ModeEditorial: "{servers: [\"http://x:8081\"], token_env: CAMUS_TEST_UNSET}",
		ModeLive:      "{listen: \":8081\", token_env: CAMUS_TEST_UNSET}",
	} {
		cfg, err := load(mode, notify)
		if err != nil {
			t.Fatalf("%s without the token: %v", mode, err)
		}
		if _, err := cfg.Live.Notify.Token(); err == nil || !strings.Contains(err.Error(), "CAMUS_TEST_UNSET is empty") {
			t.Errorf("%s: the token: %v", mode, err)
		}
	}
	for _, bad := range []string{
		`{listen: ":8081"}`, // no token
		`{listen: ":8080", token_env: CAMUS_TEST_NOTIFY}`,                // the port of the pages
		`{listen: "8081", token_env: CAMUS_TEST_NOTIFY}`,                 // no address
		`{servers: ["camus-live:8081"], token_env: CAMUS_TEST_NOTIFY}`,   // no scheme
		`{servers: ["http://x:8081/v1"], token_env: CAMUS_TEST_NOTIFY}`,  // a path
		`{listen: ":8081", token_env: CAMUS_TEST_NOTIFY, timeout: soon}`, // no duration
	} {
		if _, err := load(ModeLive, bad); err == nil || !strings.Contains(err.Error(), "live.notify") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

// The notices over TLS: each side shows its certificate and trusts the CA; the editorial server tells over https only.
func TestTheNoticesOverTLS(t *testing.T) {
	load := func(notify string) error {
		_, err := loadText(t, "mode: editorial\npublish: {dir: ./data/releases}\n"+
			"mounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\nlive: {notify: "+notify+"}\n")
		return err
	}
	for _, good := range []string{
		`{listen: ":8081", token_env: T, tls: {cert: /c.pem, key: /c.key}}`,
		`{listen: ":8081", token_env: T, tls: {cert: /c.pem, key: /c.key, ca: /ca.pem}}`,
		`{servers: ["https://camus-live-notify:8081"], token_env: T, tls: {ca: /ca.pem}}`,
		`{servers: ["https://camus-live-notify:8081"], token_env: T, tls: {ca: /ca.pem, cert: /c.pem, key: /c.key}}`,
		`{servers: ["https://camus-live-notify:8081"], token_env: T}`, // the roots of the system
	} {
		if err := load(good); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
	for bad, want := range map[string]string{
		`{listen: ":8081", token_env: T, tls: {cert: /c.pem}}`:                        "cert and key, both or neither",
		`{servers: ["https://x:8081"], token_env: T, tls: {key: /c.key, ca: /c.pem}}`: "cert and key, both or neither",
		`{listen: ":8081", token_env: T, tls: {ca: /ca.pem}}`:                         "only over TLS",
		`{servers: ["http://x:8081"], token_env: T, tls: {ca: /ca.pem}}`:              "goes without TLS",
	} {
		if err := load(bad); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestTheCertificatesOfTheServer(t *testing.T) {
	cfg, err := loadText(t, "mode: live\npublish: {dir: /tmp/releases}\n"+
		"tls: {certs: [{cert: /a.pem, key: /a.key}, {cert: /b.pem, key: /b.key}]}\n")
	if err != nil || !cfg.TLS.On() || len(cfg.TLS.Certs) != 2 || cfg.TLS.Certs[1].Key != "/b.key" {
		t.Fatalf("two certificates: %+v %v", cfg.TLS, err)
	}
	if cfg, err := loadText(t, "mode: live\npublish: {dir: /tmp/releases}\n"); err != nil || cfg.TLS.On() {
		t.Fatalf("none: HTTP: %v", err)
	}
	if _, err := loadText(t, "mode: live\npublish: {dir: /tmp/releases}\ntls: {certs: [{cert: /a.pem}]}\n"); err == nil ||
		!strings.Contains(err.Error(), "tls.certs[0]: a certificate needs cert and key") {
		t.Fatalf("without the key: %v", err)
	}
}

func TestCertificatesByACME(t *testing.T) {
	const live = "mode: live\nlisten: \":443\"\npublish: {dir: /tmp/releases}\n"
	cfg, err := loadText(t, live+"tls: {acme: {accept_terms: true, email: webmaster@example.org}, redirect_listen: \":80\"}\n")
	if err != nil || !cfg.TLS.On() || cfg.TLS.ACME.Dir != "./data/acme" || cfg.TLS.ACME.DirectoryURL() != LetsEncrypt ||
		cfg.TLS.RedirectListen != ":80" {
		t.Fatalf("Let's Encrypt by default, kept in ./data/acme: %+v %v", cfg.TLS, err)
	}
	cfg, err = loadText(t, live+"tls: {acme: {accept_terms: true, dir: /var/lib/camus/acme, "+
		"directory: \"https://acme.example.org/directory\", ca: /etc/camus/pki.pem, hosts: [audit.example.org], "+
		"eab: {key_id: kid-1, hmac_env: CAMUS_ACME_HMAC}}}\n")
	if err != nil || cfg.TLS.ACME.DirectoryURL() != "https://acme.example.org/directory" ||
		cfg.TLS.ACME.Dir != "/var/lib/camus/acme" || cfg.TLS.ACME.Hosts[0] != "audit.example.org" {
		t.Fatalf("a CA of the institution: %+v %v", cfg.TLS.ACME, err)
	}
	t.Setenv("CAMUS_ACME_HMAC", "")
	if _, err := cfg.TLS.ACME.EABKey(); err == nil || !strings.Contains(err.Error(), "CAMUS_ACME_HMAC is empty") {
		t.Errorf("the key of the binding, not set: %v", err)
	}
	t.Setenv("CAMUS_ACME_HMAC", "not base64!")
	if _, err := cfg.TLS.ACME.EABKey(); err == nil || !strings.Contains(err.Error(), "no base64url") {
		t.Errorf("the key of the binding, no base64url: %v", err)
	}
	t.Setenv("CAMUS_ACME_HMAC", "c2VjcmV0LWtleQ")
	if key, err := cfg.TLS.ACME.EABKey(); err != nil || string(key) != "secret-key" {
		t.Errorf("the key of the binding: %q %v", key, err)
	}
	for text, want := range map[string]string{
		live + "tls: {acme: {email: webmaster@example.org}}":                            "tls.acme.accept_terms",
		live + "tls: {acme: {accept_terms: true, directory: \"ftp://ca.example\"}}":     "tls.acme.directory",
		live + "tls: {acme: {accept_terms: true, hosts: [\"*.example.org\"]}}":          "tls.acme.hosts",
		live + "tls: {acme: {accept_terms: true, hosts: [\"10.0.0.1\"]}}":               "tls.acme.hosts",
		live + "tls: {acme: {accept_terms: true, hosts: [localhost]}}":                  "tls.acme.hosts",
		live + "tls: {acme: {accept_terms: true, hosts: [Example.org]}}":                "tls.acme.hosts",
		live + "tls: {acme: {accept_terms: true, eab: {key_id: kid-1}}}":                "tls.acme.eab.hmac: required, from a file",
		live + "tls: {acme: {accept_terms: true, eab: {key_id: k, hmac_env: \"a b\"}}}": "tls.acme.eab.hmac_env",
		live + "tls: {redirect_listen: \":80\"}":                                        "tls.redirect_listen: sends to HTTPS",
		live + "tls: {acme: {accept_terms: true}, redirect_listen: \":443\"}":           "the port 443 is that of listen",
		live + "tls: {acme: {accept_terms: true}, redirect_listen: \"80\"}":             "tls.redirect_listen",
		"mode: editorial\npublish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" +
			"editorial: {leader: {lease: camus-editorial, service: camus-editorial}}\ntls: {acme: {accept_terms: true}}": "tls.acme: an editorial server with several replicas",
		"mode: editorial\npublish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" +
			"editorial: {leader: {lease: camus-editorial, service: camus-editorial}}\n" +
			"tls: {certs: [{cert: /a.pem, key: /a.key}], redirect_listen: \":80\"}": "tls.redirect_listen: an editorial server with several replicas",
		"mode: editorial\npublish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" +
			"live: {listen: \":443\"}\ntls: {acme: {accept_terms: true}, redirect_listen: \":443\"}": "that of live.listen",
	} {
		if _, err := loadText(t, text+"\n"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got %v", text, want, err)
		}
	}
}

func TestTheHTMLOfTheReleases(t *testing.T) {
	cfg, err := loadText(t, "mode: live\npublish: {dir: /tmp/releases}\n")
	if err != nil || !cfg.PublishHTML() || cfg.HTMLHorizon() != 365*24*time.Hour {
		t.Fatalf("by default on, for a year: %v %v %s", err, cfg.PublishHTML(), cfg.HTMLHorizon())
	}
	cfg, err = loadText(t, "mode: live\npublish: {dir: /tmp/releases, html: {enabled: false, horizon_days: 30}}\n")
	if err != nil || cfg.PublishHTML() || cfg.HTMLHorizon() != 30*24*time.Hour {
		t.Fatalf("off, for 30 days: %v %v %s", err, cfg.PublishHTML(), cfg.HTMLHorizon())
	}
	for _, days := range []string{"-1", "3651"} {
		if _, err := loadText(t, "mode: live\npublish: {dir: /tmp/releases, html: {horizon_days: "+days+"}}\n"); err == nil ||
			!strings.Contains(err.Error(), "publish.html.horizon_days") {
			t.Errorf("%s days: %v", days, err)
		}
	}
}

func TestTheSourcesOfTheCatalog(t *testing.T) {
	// a public key of Ed25519 as camus package keygen prints it
	const key = "MCowBQYDK2VwAyEAGb9ECWmEzf6FQbrBZ9w7lshQhqowtrbLDFw4rXAxZuE="
	load := func(catalog string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "mode: live\npublish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" +
			"catalog: " + catalog + "\n"
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("{}")
	if sources, _ := cfg.Catalog.CatalogSources(); err != nil || len(sources) != 0 {
		t.Fatalf("none by default: %v %v", sources, err)
	}
	cfg, err = load(`{sources: [{url: "https://extensions.example.org/packages.json", keys: {example-2027: "` + key + `"}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	sources, err := cfg.Catalog.CatalogSources()
	if err != nil || len(sources) != 1 || sources[0].URL != "https://extensions.example.org/packages.json" ||
		len(sources[0].Keys) != 1 || sources[0].Keys[0].ID != "example-2027" {
		t.Errorf("a source: %+v %v", sources, err)
	}
	// the keys of the pipelines that build its packages
	cfg, err = load(`{sources: [{url: "https://extensions.example.org/packages.json", keys: {example-2027: "` + key +
		`"}, builders: {pipeline-2027: "` + key + `"}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if sources, err = cfg.Catalog.CatalogSources(); err != nil || len(sources[0].Builders) != 1 ||
		sources[0].Builders[0].ID != "pipeline-2027" || len(sources[0].Keys) != 1 {
		t.Errorf("builders: %+v %v", sources, err)
	}
	// a folder, signed or, for the development of packages, unsigned
	cfg, err = load(`{sources: [{dir: ./catalog, keys: {k: "` + key + `"}}, {dir: ./dev, unsigned: true}]}`)
	if err != nil {
		t.Fatal(err)
	}
	sources, err = cfg.Catalog.CatalogSources()
	if err != nil || len(sources) != 2 || sources[0].Dir != "./catalog" || sources[0].Unsigned ||
		len(sources[0].Keys) != 1 || sources[1].Address() != "./dev" || !sources[1].Unsigned || sources[1].Keys != nil {
		t.Errorf("folders: %+v %v", sources, err)
	}
	// a new version waits 72h at an address and nowhere in a folder, unless the source says otherwise
	cfg, err = load(`{sources: [{url: "https://a.example.org/p.json", keys: {k: "` + key + `"}}, ` +
		`{url: "https://b.example.org/p.json", keys: {k: "` + key + `"}, min_age: 0}, {dir: ./dev, unsigned: true}, ` +
		`{dir: ./catalog, keys: {k: "` + key + `"}, min_age: 24h}]}`)
	if err != nil {
		t.Fatal(err)
	}
	sources, err = cfg.Catalog.CatalogSources()
	if err != nil || len(sources) != 4 || sources[0].MinAge != 72*time.Hour || sources[1].MinAge != 0 ||
		sources[2].MinAge != 0 || sources[3].MinAge != 24*time.Hour {
		t.Errorf("minimum ages: %+v %v", sources, err)
	}
	for _, bad := range []string{
		`{sources: [{url: "ftp://example.org/p.json", keys: {k: "` + key + `"}}]}`,
		`{sources: [{url: "https://example.org/p.json", unsigned: true}]}`,
		`{sources: [{url: "https://example.org/p.json", dir: ./catalog, keys: {k: "` + key + `"}}]}`,
		`{sources: [{dir: ./catalog}]}`,
		`{sources: [{dir: ./catalog, unsigned: true, keys: {k: "` + key + `"}}]}`,
		`{sources: [{dir: ./catalog, unsigned: true, builders: {k: "` + key + `"}}]}`,
		`{sources: [{url: "https://example.org/p.json", keys: {k: "` + key + `"}, builders: {k: "bm8ga2V5"}}]}`,
		`{sources: [{dir: ./catalog, unsigned: true}, {dir: ./catalog, unsigned: true}]}`,
		`{sources: [{keys: {k: "` + key + `"}}]}`,
		`{sources: [{url: "https://user@example.org/p.json", keys: {k: "` + key + `"}}]}`,
		`{sources: [{url: "https://example.org/p.json"}]}`,
		`{sources: [{url: "https://example.org/p.json", keys: {k: "bm8ga2V5"}}]}`,
		`{sources: [{url: "https://example.org/p.json", keys: {"K!": "` + key + `"}}]}`,
		`{sources: [{url: "https://example.org/p.json", keys: {k: "` + key + `"}}, {url: "https://example.org/p.json", keys: {k: "` + key + `"}}]}`,
		`{sources: [{url: "https://example.org/p.json", keys: {k: "` + key + `"}, min_age: soon}]}`,
		`{sources: [{url: "https://example.org/p.json", keys: {k: "` + key + `"}, min_age: -1h}]}`,
	} {
		if _, err := load(bad); err == nil || !strings.Contains(err.Error(), "catalog.sources") {
			t.Errorf("%s: %v", bad, err)
		}
	}
	// how often the editorial server looks at them: once a day, unless the configuration says otherwise
	if cfg.Catalog.CheckEvery() != time.Hour {
		t.Errorf("once an hour by default: %s", cfg.Catalog.CheckEvery())
	}
	for check, every := range map[string]time.Duration{"6h": 6 * time.Hour, "0": 0} {
		if cfg, err := load(`{check: ` + check + `}`); err != nil || cfg.Catalog.CheckEvery() != every {
			t.Errorf("check %s: %v", check, err)
		}
	}
	for _, bad := range []string{"daily", "-1h"} {
		if _, err := load(`{check: ` + bad + `}`); err == nil || !strings.Contains(err.Error(), "catalog.check") {
			t.Errorf("check %s: %v", bad, err)
		}
	}
}

// The demo image (the target demo of the Dockerfile) takes deploy/demo/camus.yaml, and no test starts it: the
// configuration must load as it is, and is one an image can start with (see checkImageConfiguration).
func TestTheConfigurationOfTheDemoImage(t *testing.T) {
	cfg := checkImageConfiguration(t, "../../deploy/demo/camus.yaml")
	if cfg.Mode != ModeEditorial || cfg.Authz.DevUser == "" || cfg.Live.Listen == "" {
		t.Errorf("mode %q, development user %q, live.listen %q: the demo is the editorial server in development mode, "+
			"with the live server beside it", cfg.Mode, cfg.Authz.DevUser, cfg.Live.Listen)
	}
}

// The image starts with deploy/container/camus.yaml where no configuration is mounted over it: the editorial server and
// the live server on one port, split by the path, with the themes and the extensions of the image for the start.
func TestTheConfigurationOfTheImage(t *testing.T) {
	cfg := checkImageConfiguration(t, "../../deploy/container/camus.yaml")
	if cfg.Mode != ModeEditorial || !cfg.SplitsByPath() || cfg.Seed != "/usr/share/camus" {
		t.Errorf("mode %q, split by the path %v, seed %q: the image is the editorial server and the live server on one "+
			"port, which the path splits, seeded from the image", cfg.Mode, cfg.SplitsByPath(), cfg.Seed)
	}
	// the proxies of the platforms: Docker's, Render's and the others' in the private ranges, Cloud Run's link-local
	trusts := func(address string) bool {
		for _, proxies := range cfg.TrustedProxyRanges() {
			if proxies.Contains(netip.MustParseAddr(address)) {
				return true
			}
		}
		return false
	}
	for address, want := range map[string]bool{
		"172.17.0.1": true, "10.0.3.7": true, "169.254.169.126": true, "203.0.113.9": false, "2001:db8::1": false,
	} {
		if trusts(address) != want {
			t.Errorf("the image trusts %s as a proxy: %v, want %v", address, !want, want)
		}
	}
	t.Setenv("CAMUS_WAKE_TOKEN", "")
	token, err := cfg.WakeToken()
	if !cfg.LocalAuthEnabled() || cfg.Editorial.Wake.TokenEnv != "CAMUS_WAKE_TOKEN" || token != "" || err != nil {
		t.Errorf("the built-in login %v, the wake by %q, token %q (%v): the image has accounts of its own, and "+
			"something outside wakes it where CAMUS_WAKE_TOKEN is set", cfg.LocalAuthEnabled(),
			cfg.Editorial.Wake.TokenEnv, token, err)
	}
	// On a platform that stops it between requests, CAMUS_STORAGE puts everything into a bucket, where a lease
	// decides which of the containers works.
	t.Setenv(StorageEnv, "s3://camus-example/site")
	cfg, err = Load("../../deploy/container/camus.yaml", "")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.LeaseInBucket() || !cfg.SplitsByPath() || cfg.Mounts[0].Dir != "s3://camus-example/site/content/sites" {
		t.Errorf("in a bucket: a lease %v (%q), split by the path %v, the sites in %q", cfg.LeaseInBucket(),
			cfg.Editorial.Leader.Lease, cfg.SplitsByPath(), cfg.Mounts[0].Dir)
	}
}

// checkImageConfiguration loads the configuration of an image of the Dockerfile and checks what every image needs:
// everything the editorial server writes lies under /data, the volume of the image, which its user may write (the
// working directory of the image is /, so a default ./data/… lands there as well); the images start as that user, by
// its number, which runAsNonRoot of Kubernetes can check without runAsUser, all but the image for the platforms, which
// starts as root only to give /data to it (deploy/container/entrypoint.sh); the programs of its plugins are in the
// image.
func checkImageConfiguration(t *testing.T, file string) *Config {
	t.Helper()
	cfg, err := Load(file, "")
	if err != nil {
		t.Fatal(err)
	}
	dirs := map[string]string{
		"publish.dir": cfg.Publish.Dir, "search.statistics.dir": cfg.Search.Statistics.Dir,
		"analytics.dir": cfg.Analytics.Dir,
	}
	// without accounts of visitors or of editors, the image has no directory for them
	if cfg.Visitors.Dir != "" {
		dirs["visitors.dir"] = cfg.Visitors.Dir
	}
	if cfg.Authz.Local.Dir != "" {
		dirs["authz.local.dir"] = cfg.Authz.Local.Dir
	}
	for key, storage := range cfg.privateStorages() {
		dirs[key+".dir"] = storage.Dir
	}
	for _, mount := range cfg.Mounts {
		dirs["mounts "+mount.Path] = mount.Dir
	}
	for key, dir := range dirs {
		if !strings.HasPrefix(path.Join("/", dir), "/data/") {
			t.Errorf("%s: %q lies outside /data", key, dir)
		}
	}
	dockerfile, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	for stage, user := range dockerfileUsers(t, string(dockerfile)) {
		want := "65532:65532"
		if stage == "platform" {
			want = "0:0"
		}
		if user != want {
			t.Errorf("the stage %s of the Dockerfile starts as %q, not as %s", stage, user, want)
		}
	}
	for name, plug := range cfg.Plugins {
		if plug.Exec != "" && !strings.Contains(string(dockerfile), "/out/"+path.Base(plug.Exec)+" "+plug.Exec+"\n") {
			t.Errorf("plugins.%s: the image has no %s", name, plug.Exec)
		}
	}
	return cfg
}

// dockerfileUsers returns the user each stage of the Dockerfile that sets one starts as, by the name of the stage; a
// stage without USER of its own is left out.
func dockerfileUsers(t *testing.T, dockerfile string) map[string]string {
	t.Helper()
	users, stage := map[string]string{}, ""
	for line := range strings.Lines(dockerfile) {
		fields := strings.Fields(line)
		switch {
		case len(fields) >= 4 && fields[0] == "FROM" && strings.EqualFold(fields[len(fields)-2], "AS"):
			stage = fields[len(fields)-1]
		case len(fields) == 2 && fields[0] == "USER":
			users[stage] = fields[1]
		}
	}
	for _, stage := range []string{"static", "native", "platform"} {
		if users[stage] == "" {
			t.Errorf("the stage %s of the Dockerfile sets no USER", stage)
		}
	}
	return users
}

func TestTheLiveServerBesideTheEditorialServer(t *testing.T) {
	load := func(mode, extra string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "mode: " + mode + "\nlisten: 127.0.0.1:8080\npublish: {dir: /tmp/releases}\n" +
			"mounts: [{path: /sites, driver: fs, dir: /tmp/sites}]\n" + extra
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load(ModeEditorial, "live: {listen: \":8081\"}\n")
	if err != nil || cfg.Live.Listen != ":8081" {
		t.Fatalf("an editorial server with a live server beside it: %v", err)
	}
	// replicas that decide which one works have a live server beside each, which serves whether it works or not
	if _, err := load(ModeEditorial, "live: {listen: \":8081\"}\neditorial: {leader: {lease: camus, service: camus}}\n"); err != nil {
		t.Errorf("with replicas: %v", err)
	}
	for name, extra := range map[string]string{
		"no port":      "live: {listen: \"localhost\"}\n",
		"its own port": "live: {listen: \"0.0.0.0:8080\"}\n",
	} {
		if _, err := load(ModeEditorial, extra); err == nil || !strings.Contains(err.Error(), "live.listen") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// One configuration serves every mode: the live and the audit server pass it by, and the plugins of the
	// editorial server as well.
	for _, mode := range []string{ModeLive, ModeAudit} {
		if _, err := load(mode, "live: {listen: \"localhost\"}\n"); err != nil {
			t.Errorf("%s: %v", mode, err)
		}
		cfg, err := load(mode, "plugins: {jobs: {url: \"http://localhost:9301\", token_env: JOBS_TOKEN}}\n")
		if err != nil || len(cfg.Plugins) != 0 {
			t.Errorf("%s with plugins: %v, %v", mode, err, cfg.Plugins)
		}
	}
	cfg, err = load(ModeEditorial, "live: {listen: \":8081\"}\n"+
		"plugins: {jobs: {url: \"http://localhost:9301\", token_env: JOBS_TOKEN}}\n")
	if err != nil || len(cfg.Plugins) != 1 {
		t.Fatalf("an editorial server with plugins and a live server beside it: %v", err)
	}
	// The ports 0 of a test are no conflict: each gets a port of its own.
	cfg.Listen, cfg.Live.Listen = "127.0.0.1:0", "127.0.0.1:0"
	if err := cfg.CheckLiveListen(); err != nil || cfg.SharesListen() {
		t.Errorf("ports 0: %v, shared %v", err, cfg.SharesListen())
	}
	// The address of listen itself: the two share it, by the path, or by the host of editorial.url with
	// editorial.own_host.
	shared := "live: {listen: \"127.0.0.1:8080\"}\n"
	cfg, err = load(ModeEditorial, shared+"editorial: {url: \"https://example.org\"}\n")
	if err != nil || !cfg.SharesListen() || !cfg.SplitsByPath() {
		t.Errorf("one address without a host of its own: %v, shared %v, by the path %v", err, cfg.SharesListen(),
			cfg.SplitsByPath())
	}
	if _, err := load(ModeEditorial, shared+"editorial: {own_host: true}\n"); err == nil ||
		!strings.Contains(err.Error(), "editorial.url") {
		t.Errorf("one address without editorial.url: %v", err)
	}
	cfg, err = load(ModeEditorial, shared+"editorial: {own_host: true, url: \"https://Editorial.Example.org\"}\n")
	if err != nil || !cfg.SharesListen() || cfg.SplitsByPath() || cfg.EditorialHost() != "editorial.example.org" {
		t.Errorf("one address for both: %v, shared %v, host %q", err, cfg.SharesListen(), cfg.EditorialHost())
	}
	if _, err := load(ModeLive, shared); err != nil {
		t.Errorf("a live server passes live.listen by: %v", err)
	}
	// The same port written otherwise is not the same address: two listeners would fight over it.
	if _, err := load(ModeEditorial, "live: {listen: \":8080\"}\neditorial: {own_host: true, url: "+
		"\"https://editorial.example.org\"}\n"); err == nil || !strings.Contains(err.Error(), "as it is written") {
		t.Errorf("the port of listen at another address: %v", err)
	}
}

func TestTheTrashHasAStorageOfItsOwnAndKeepsForSomeDays(t *testing.T) {
	load := func(extra string) (*Config, error) {
		file := filepath.Join(t.TempDir(), "camus.yaml")
		text := "mode: editorial\npublish: {dir: ./data/releases}\nmounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" +
			extra
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(file, "")
	}
	cfg, err := load("")
	if err != nil || cfg.Trash.Driver != "fs" || cfg.Trash.Dir != "./data/trash" || !cfg.TrashEnabled() ||
		cfg.TrashKeep() != 30*24*time.Hour || cfg.TrashMaxSize() != 1e9 {
		t.Fatalf("default: a directory beside the releases, 30 days, 1GB: %+v %v", cfg.Trash, err)
	}
	cfg, err = load("editorial: {trash: {enabled: false, keep_days: 7, max_size: 200MiB}}\n")
	if err != nil || cfg.TrashEnabled() || cfg.TrashKeep() != 7*24*time.Hour || cfg.TrashMaxSize() != 200<<20 {
		t.Errorf("chosen: %v", err)
	}
	for _, extra := range []string{
		"trash: {dir: ./content/sites/trash}", // what is deleted would be published again
		"trash: {dir: ./data/releases/trash}",
		"trash: {dir: ./data/journal}",
		"editorial: {trash: {keep_days: 400}}",
		"editorial: {trash: {max_size: lots}}",
	} {
		if _, err := load(extra + "\n"); err == nil || !strings.Contains(err.Error(), "trash") {
			t.Errorf("%s must be refused, got %v", extra, err)
		}
	}
}
