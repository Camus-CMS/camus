package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// load loads the configuration text from a file of its own.
func load(t *testing.T, text, mode string) (*Config, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "camus.yaml")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(file, mode)
}

// The record of a configuration: the file and its hash, each section with its value; a comment, the order of the keys
// or the way of writing YAML change the hash of the file, not that of a section; a changed rule changes its section.
func TestTheRecordOfTheConfiguration(t *testing.T) {
	const first = "mode: editorial\npublish: {dir: ./data/releases}\n" +
		"mounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n" +
		"approval:\n  external_changes: deny\n  emergency_roles: [admin]\n"
	cfg, err := load(t, first, "")
	if err != nil {
		t.Fatal(err)
	}
	record := cfg.Record()
	if !filepath.IsAbs(record.File) || len(record.SHA256) != 64 || len(record.Sections) != 4 ||
		string(record.Sections["approval"].Value) != `{"emergency_roles":["admin"],"external_changes":"deny"}` ||
		string(record.Sections["mode"].Value) != `"editorial"` || record.Overrides != nil {
		t.Fatalf("the record: %+v", record)
	}

	same, err := load(t, "# the editorial server\nmode: editorial\npublish:\n  dir: ./data/releases\n"+
		"mounts: [{driver: fs, path: /sites, dir: ./content/sites}]\n"+
		"approval: {emergency_roles: [admin], external_changes: deny}  # four eyes\n", "")
	if err != nil {
		t.Fatal(err)
	}
	if same.Record().SHA256 == record.SHA256 || len(same.Record().Changes(record)) != 0 {
		t.Errorf("written otherwise: %v", same.Record().Changes(record))
	}

	changed, err := load(t, strings.Replace(first, "external_changes: deny", "external_changes: allow", 1)+
		"listen: ':9090'\n", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := changed.Record().Changes(record); !slices.Equal(got, []string{"approval", "listen"}) {
		t.Errorf("a rule changed and a section added: %v", got)
	}
	if got := record.Changes(changed.Record()); !slices.Equal(got, []string{"approval", "listen"}) {
		t.Errorf("a rule changed and a section removed: %v", got)
	}

	overridden, err := load(t, first, ModeEditorial)
	if err != nil {
		t.Fatal(err)
	}
	overridden.Override("listen", ":9443")
	overridden.Override("live.listen", ":9080")
	if got := overridden.Record().Overrides; got["mode"] != ModeEditorial || got["listen"] != ":9443" ||
		got["live.listen"] != ":9080" || overridden.Listen != ":9443" || overridden.Live.Listen != ":9080" {
		t.Errorf("the settings given instead of the file: %v", got)
	}
	if got := overridden.Record().Changes(record); !slices.Equal(got, []string{"listen", "live", "mode"}) {
		t.Errorf("the settings given instead of the file, against none: %v", got)
	}
	if got := record.Changes(overridden.Record()); !slices.Equal(got, []string{"listen", "live", "mode"}) {
		t.Errorf("no settings given instead of the file, against some: %v", got)
	}

	aliased, err := load(t, "mode: live\nlive: {poll_interval: &often 2s}\n"+
		"publish: {dir: ./data/releases, wait: *often}\n", "")
	if err != nil || string(aliased.Record().Sections["publish"].Value) != `{"dir":"./data/releases","wait":"2s"}` {
		t.Errorf("an alias of an anchor in another section: %v %+v", err, aliased.Record().Sections["publish"])
	}
}

// A secret never reaches the record: it comes from a file or the environment, and a setting of free text whose name
// says it holds one is refused.
func TestNoSecretReachesTheRecord(t *testing.T) {
	const secret = "s3cr3t-of-the-test"
	dir := t.TempDir()
	for _, name := range []string{"notify", "smtp", "jobs"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(secret+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CAMUS_TEST_SECRET", secret)
	const editorial = "mode: editorial\npublish: {dir: ./data/releases}\n" +
		"mounts:\n  - {path: /sites, driver: fs, dir: ./content/sites}\n"
	cfg, err := load(t, editorial+
		"live: {listen: ':8081', notify: {listen: ':8082', token_file: "+filepath.Join(dir, "notify")+"}}\n"+
		"mail: {smtp: {host: smtp.example, username: camus, password_file: "+filepath.Join(dir, "smtp")+"}}\n"+
		"plugins:\n"+
		"  jobs: {url: 'https://jobs.svc', token_file: "+filepath.Join(dir, "jobs")+"}\n"+
		"  feeds: {exec: /usr/local/bin/camus-feeds, env: {FEEDS_URL: 'https://feeds'}, pass_env: [FEEDS_TOKEN]}\n", "")
	if err != nil {
		t.Fatal(err)
	}
	if token, err := cfg.Live.Notify.Token(); err != nil || token != secret {
		t.Fatalf("the token: %q %v", token, err)
	}
	text, err := json.Marshal(cfg.Record())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), secret) || !strings.Contains(string(text), "token_file") {
		t.Errorf("the record: %s", text)
	}

	for yaml, want := range map[string]string{
		"plugins: {feeds: {exec: /usr/local/bin/camus-feeds, env: {FEEDS_API_KEY: " + secret + "}}}":       "plugins.feeds: env: FEEDS_API_KEY names a secret",
		"plugins: {feeds: {exec: /usr/local/bin/camus-feeds, env: {DB_Password: " + secret + "}}}":         "pass_env names the variable",
		"plugins: {openai: {exec: /usr/local/bin/camus-ai-openai, env: {OPENAI_API_KEY: " + secret + "}}}": "OPENAI_API_KEY names a secret",
	} {
		if _, err := load(t, editorial+yaml+"\n", ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got %v", yaml, want, err)
		}
	}
}
