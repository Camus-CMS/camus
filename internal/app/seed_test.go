package app

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/objectstore/s3test"
)

// camus seed copies the folders of a directory into the mounts that hold no file yet, in a directory or in a bucket,
// leaves those with content and what is hidden, and changes nothing a second time.
func TestSeedFillsTheEmptyMounts(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_REGION", "us-east-1")
	server := s3test.New(t)
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		name := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("content/sites/demo/index.yaml", "type: page\ntitle: Start\n")
	write("seed/sites/demo/index.yaml", "type: page\ntitle: From the seed\n")
	write("seed/themes/paper/theme.yaml", "name: paper\n")
	write("seed/themes/paper/.DS_Store", "hidden")
	write("seed/themes/.git/HEAD", "hidden")
	write("seed/library/media/logo.svg", "<svg/>")
	write("seed/extensions/ignored.yaml", "no mount for it\n")
	config := filepath.Join(dir, "camus.yaml")
	if err := os.WriteFile(config, []byte("mode: editorial\npublish: {dir: \""+filepath.Join(dir, "releases")+"\"}\n"+
		"mounts:\n  - {path: /sites, driver: fs, dir: \""+filepath.Join(dir, "content/sites")+"\"}\n"+
		"  - {path: /themes, dir: s3://camus/content/themes}\n"+
		"  - {path: /library, driver: fs, dir: \""+filepath.Join(dir, "content/library")+"\"}\n"+
		"s3: {endpoint: \""+server.URL+"\", path_style: true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func() string {
		t.Helper()
		var out, errs bytes.Buffer
		if code := runSeed([]string{"-config", config, filepath.Join(dir, "seed")}, &out, &errs); code != 0 {
			t.Fatalf("seed: %d %s", code, errs.String())
		}
		return out.String()
	}
	out := run()
	for _, want := range []string{
		"/sites holds content already", "/themes: 1 files copied", "/library: 1 files copied",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in %s", want, out)
		}
	}
	if keys := strings.Join(server.Keys("camus"), " "); keys != "content/themes/paper/theme.yaml" {
		t.Errorf("in the bucket: %s", keys)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "content/library/media/logo.svg")); err != nil ||
		string(data) != "<svg/>" {
		t.Errorf("the library: %q %v", data, err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "content/sites/demo/index.yaml")); !strings.Contains(string(data),
		"Start") {
		t.Errorf("the sites were overwritten: %s", data)
	}
	if again := run(); strings.Contains(again, "copied") {
		t.Errorf("a second run: %s", again)
	}
	var errs bytes.Buffer
	if code := runSeed([]string{"-config", config}, &bytes.Buffer{}, &errs); code != 2 ||
		!strings.Contains(errs.String(), "camus seed") {
		t.Errorf("without a folder: %d %s", code, errs.String())
	}
}

// An editorial server with seed fills the mounts that hold no file yet when it starts and says so in its log; a seed
// that is no folder keeps it from starting.
func TestTheEditorialServerSeedsAtItsStart(t *testing.T) {
	dir := t.TempDir()
	for rel, content := range map[string]string{
		"content/sites/demo/index.yaml":       "type: page\ntitle: Start\n",
		"seed/sites/demo/index.yaml":          "type: page\ntitle: From the seed\n",
		"seed/themes/paper/theme.yaml":        "name: paper\n",
		"seed/extensions/club/extension.yaml": "name: club\n",
	} {
		name := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "camus.yaml")
	text := strings.ReplaceAll("mode: editorial\npublish: {dir: DIR/releases}\nseed: DIR/seed\nmounts:\n"+
		"  - {path: /sites, driver: fs, dir: DIR/content/sites}\n"+
		"  - {path: /themes, driver: fs, dir: DIR/content/themes}\n"+
		"  - {path: /extensions, driver: fs, dir: DIR/content/extensions}\n", "DIR", dir)
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(file, "")
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	if err := seedAtStart(t.Context(), cfg, slog.New(slog.NewTextHandler(&logs, nil))); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{
		"content/themes/paper/theme.yaml":        "name: paper\n",
		"content/extensions/club/extension.yaml": "name: club\n",
		"content/sites/demo/index.yaml":          "type: page\ntitle: Start\n",
	} {
		if got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))); err != nil || string(got) != want {
			t.Errorf("%s: %q %v", rel, got, err)
		}
	}
	if !strings.Contains(logs.String(), "seed: /themes: 1 files copied") ||
		!strings.Contains(logs.String(), "seed: /sites holds content already") {
		t.Errorf("the log says what the seed did:\n%s", logs.String())
	}
	cfg.Seed = filepath.Join(dir, "missing")
	if err := seedAtStart(t.Context(), cfg, slog.New(slog.DiscardHandler)); err == nil ||
		!strings.Contains(err.Error(), "no folder") {
		t.Errorf("a seed that is no folder: %v", err)
	}
}
