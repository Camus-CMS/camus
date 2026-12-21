package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func packageCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := runPackage(args, &out, &errb)
	return code, out.String(), errb.String()
}

// camus package makes a key, packs an extension, signs it for a catalog and verifies it; a changed ZIP, another key and
// a ZIP in the package itself are refused.
func TestPackageCommands(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "tickets")
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(source, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("extension.yaml", "title: Tickets\nversion: 1.0.0\ncamus: \">=1.0\"\n")
	write("templates/ticket.full.gohtml", "<p>{{ .Model.Title }}</p>")
	keys, out := filepath.Join(dir, "keys"), filepath.Join(dir, "out") // pack makes the folder of -o itself
	if err := os.Mkdir(keys, 0o755); err != nil {
		t.Fatal(err)
	}

	if code, stdout, stderr := packageCLI(t, "keygen", "-dir", keys, "test-2026"); code != 0 || !strings.Contains(stdout, "test-2026: MCowBQYDK2VwAyEA") {
		t.Fatalf("keygen: %d %s %s", code, stdout, stderr)
	}
	if code, _, stderr := packageCLI(t, "keygen", "-dir", keys, "test-2026"); code != 1 || !strings.Contains(stderr, "exists already") {
		t.Errorf("a second keygen: %d %s", code, stderr)
	}
	if code, stdout, stderr := packageCLI(t, "pack", "-o", out, source); code != 0 || !strings.Contains(stdout, "extension tickets 1.0.0") {
		t.Fatalf("pack: %d %s %s", code, stdout, stderr)
	}
	zip := filepath.Join(out, "tickets-1.0.0.zip")
	if code, stdout, _ := packageCLI(t, "pack", "-o", out, source); code != 0 || !strings.Contains(stdout, "packed already") {
		t.Errorf("packing again: %d %s", code, stdout)
	}
	if code, _, stderr := packageCLI(t, "pack", "-o", source, source); code != 1 || !strings.Contains(stderr, "in the package itself") {
		t.Errorf("into the package: %d %s", code, stderr)
	}
	write("templates/ticket.full.gohtml", "<p>{{ .Model.Title }}!</p>")
	if code, _, stderr := packageCLI(t, "pack", "-o", out, source); code != 1 || !strings.Contains(stderr, "other content needs another version") {
		t.Errorf("other content, the same version: %d %s", code, stderr)
	}

	if code, _, stderr := packageCLI(t, "sign", "-key", filepath.Join(keys, "test-2026.key"), "-catalog", "Catalog", zip); code != 1 || !strings.Contains(stderr, "host name") {
		t.Errorf("an invalid catalog: %d %s", code, stderr)
	}
	if code, stdout, stderr := packageCLI(t, "sign", "-key", filepath.Join(keys, "test-2026.key"), "-catalog", "catalog.example.org", "-published", "2026-12-01T10:00:00Z", zip); code != 0 || !strings.Contains(stdout, "with the key test-2026") {
		t.Fatalf("sign: %d %s %s", code, stdout, stderr)
	}
	code, stdout, stderr := packageCLI(t, "verify", "-key", filepath.Join(keys, "test-2026.pub"), zip)
	if code != 0 || !strings.Contains(stdout, "the extension tickets 1.0.0 for Camus >=1.0, of catalog.example.org, published 2026-12-01T10:00:00Z") {
		t.Errorf("verify: %d %s %s", code, stdout, stderr)
	}

	if code, _, _ := packageCLI(t, "keygen", "-dir", keys, "other"); code != 0 {
		t.Fatal("keygen other")
	}
	if code, _, stderr := packageCLI(t, "verify", "-key", filepath.Join(keys, "other.pub"), zip); code != 1 || !strings.Contains(stderr, "not among those given") {
		t.Errorf("another key: %d %s", code, stderr)
	}
	original, _ := os.ReadFile(zip)
	data := append([]byte{}, original...)
	data[len(data)/2] ^= 0xff
	if err := os.WriteFile(zip, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := packageCLI(t, "verify", "-key", filepath.Join(keys, "test-2026.pub"), zip); code != 1 {
		t.Errorf("a changed ZIP: %d %s", code, stderr)
	}

	// The index of the folder: the version, then withdrawn.
	index := filepath.Join(dir, "packages.json")
	if err := os.WriteFile(zip, original, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, stdout, stderr := packageCLI(t, "index", "-key", filepath.Join(keys, "test-2026.pub"), "-o", index, out); code != 0 ||
		!strings.Contains(stdout, "catalog.example.org") || !strings.Contains(stdout, "1 packages, 1 versions, 0 withdrawn") {
		t.Fatalf("index: %d %s %s", code, stdout, stderr)
	}
	if code, _, stderr := packageCLI(t, "index", "-key", filepath.Join(keys, "other.pub"), "-o", index, out); code != 1 ||
		!strings.Contains(stderr, "not among those given") {
		t.Errorf("an index with another key: %d %s", code, stderr)
	}
	if code, _, stderr := packageCLI(t, "withdraw", "-key", filepath.Join(keys, "test-2026.key"), zip); code != 1 ||
		!strings.Contains(stderr, "-reason") {
		t.Errorf("a withdrawal without a reason: %d %s", code, stderr)
	}
	if code, stdout, stderr := packageCLI(t, "withdraw", "-key", filepath.Join(keys, "test-2026.key"), "-reason", "Flaw", zip); code != 0 ||
		!strings.Contains(stdout, "Withdrew the extension tickets 1.0.0 of catalog.example.org") {
		t.Fatalf("withdraw: %d %s %s", code, stdout, stderr)
	}
	if code, _, stderr := packageCLI(t, "withdraw", "-key", filepath.Join(keys, "test-2026.key"), "-reason", "again", zip); code != 1 ||
		!strings.Contains(stderr, "withdrawn") {
		t.Errorf("a second withdrawal: %d %s", code, stderr)
	}
	// a plain withdrawal is made one that switches the version off, once
	switchOff := []string{"withdraw", "-key", filepath.Join(keys, "test-2026.key"), "-reason", "Steals passwords", "-switch-off", zip}
	if code, stdout, stderr := packageCLI(t, switchOff...); code != 0 || !strings.Contains(stdout, "switched off where it is installed") {
		t.Errorf("the switch-off: %d %s %s", code, stdout, stderr)
	}
	if code, _, stderr := packageCLI(t, switchOff...); code != 1 || !strings.Contains(stderr, "withdrawn") {
		t.Errorf("a second switch-off: %d %s", code, stderr)
	}
	if code, stdout, stderr := packageCLI(t, "index", "-key", filepath.Join(keys, "test-2026.pub"), out); code != 0 ||
		!strings.Contains(stdout, "1 packages, 0 versions, 1 withdrawn") {
		t.Errorf("the index after the withdrawal: %d %s %s", code, stdout, stderr)
	}
	if written, err := os.ReadFile(filepath.Join(out, "packages.json")); err != nil || !strings.Contains(string(written), `"reason": "Steals passwords"`) ||
		!strings.Contains(string(written), `"switch_off": true`) {
		t.Errorf("packages.json in the folder: %v %s", err, written)
	}

	// A language pack holds no code to switch off.
	language := filepath.Join(dir, "pt-BR")
	if err := os.MkdirAll(language, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(language, "language.yaml"),
		[]byte("code: pt-BR\nname: Brazilian Portuguese\nversion: 1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, stdout, stderr := packageCLI(t, "pack", "-o", out, language); code != 0 {
		t.Fatalf("pack the language pack: %d %s %s", code, stdout, stderr)
	}
	languageZip := filepath.Join(out, "pt-BR-1.0.0.zip")
	if code, stdout, stderr := packageCLI(t, "sign", "-key", filepath.Join(keys, "test-2026.key"), "-catalog",
		"catalog.example.org", languageZip); code != 0 {
		t.Fatalf("sign the language pack: %d %s %s", code, stdout, stderr)
	}
	if code, _, stderr := packageCLI(t, "withdraw", "-key", filepath.Join(keys, "test-2026.key"), "-reason", "Wrong",
		"-switch-off", languageZip); code != 1 || !strings.Contains(stderr, "a language pack holds no code") {
		t.Errorf("a language pack switched off: %d %s", code, stderr)
	}

	if code, _, _ := packageCLI(t, "unpack", zip); code != 2 {
		t.Errorf("an unknown command: %d", code)
	}
	if code, _, _ := packageCLI(t, "verify", zip); code != 1 {
		t.Errorf("verify without a key: %d", code)
	}
}

// camus package attest packs the folder of the package in a checkout again and signs where the ZIP was built only
// where that gives the ZIP, with the repository, the commit and the run of the pipeline; verify checks the build with
// the key of the builder and, with -from, packs a checkout again; index carries the builds.
func TestABuildIsAttestedInAPipeline(t *testing.T) {
	for _, name := range []string{"GITHUB_ACTIONS", "GITLAB_CI"} {
		t.Setenv(name, "") // the tests may run in a pipeline themselves
	}
	dir := t.TempDir()
	checkout := filepath.Join(dir, "checkout")
	source := filepath.Join(checkout, "extensions", "tickets")
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(source, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("extension.yaml", "title: Tickets\nversion: 1.0.0\n")
	write("templates/ticket.full.gohtml", "<p>{{ .Model.Title }}</p>")
	if err := os.MkdirAll(filepath.Join(checkout, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	keys, out := filepath.Join(dir, "keys"), filepath.Join(dir, "out")
	if err := os.Mkdir(keys, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"catalog-2026", "pipeline-2026"} {
		if code, _, stderr := packageCLI(t, "keygen", "-dir", keys, id); code != 0 {
			t.Fatalf("keygen %s: %s", id, stderr)
		}
	}
	if code, _, stderr := packageCLI(t, "pack", "-o", out, source); code != 0 {
		t.Fatalf("pack: %s", stderr)
	}
	zip := filepath.Join(out, "tickets-1.0.0.zip")
	if code, _, stderr := packageCLI(t, "sign", "-key", filepath.Join(keys, "catalog-2026.key"), "-catalog",
		"catalog.example.org", zip); code != 0 {
		t.Fatalf("sign: %s", stderr)
	}
	builderKey := filepath.Join(keys, "pipeline-2026.key")
	const revision = "89abcdef0123456789abcdef0123456789abcdef"

	if code, _, stderr := packageCLI(t, "attest", "-key", builderKey, zip); code != 1 || !strings.Contains(stderr, "-from") {
		t.Errorf("attest without -from: %d %s", code, stderr)
	}
	if code, _, stderr := packageCLI(t, "attest", "-key", builderKey, "-from", source, zip); code != 1 ||
		!strings.Contains(stderr, "-repository and -revision outside of GitHub Actions and GitLab CI") {
		t.Errorf("attest outside of a pipeline, without the repository: %d %s", code, stderr)
	}
	elsewhere := filepath.Join(dir, "elsewhere", "tickets")
	if err := os.CopyFS(elsewhere, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := packageCLI(t, "attest", "-key", builderKey, "-from", elsewhere, "-repository",
		"https://git.example.org/tickets", "-revision", revision, zip); code != 1 || !strings.Contains(stderr, "no checkout") {
		t.Errorf("attest from no checkout: %d %s", code, stderr)
	}
	write("templates/ticket.full.gohtml", "<p>{{ .Model.Title }}!</p>")
	if code, _, stderr := packageCLI(t, "attest", "-key", builderKey, "-from", source, "-repository",
		"https://git.example.org/tickets", "-revision", revision, zip); code != 1 || !strings.Contains(stderr, "gives another ZIP") {
		t.Errorf("attest from a folder that holds other files: %d %s", code, stderr)
	}
	write("templates/ticket.full.gohtml", "<p>{{ .Model.Title }}</p>")

	// In GitHub Actions the pipeline names the repository, the commit and the run.
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_SERVER_URL", "https://github.example.org")
	t.Setenv("GITHUB_REPOSITORY", "packages/tickets")
	t.Setenv("GITHUB_SHA", revision)
	t.Setenv("GITHUB_RUN_ID", "42")
	code, stdout, stderr := packageCLI(t, "attest", "-key", builderKey, "-from", source, "-built", "2026-12-01T10:00:00Z", zip)
	if code != 0 || !strings.Contains(stdout, "built from https://github.example.org/packages/tickets at "+revision+
		", in extensions/tickets, by https://github.example.org/packages/tickets/actions/runs/42, 2026-12-01T10:00:00Z") {
		t.Fatalf("attest in GitHub Actions: %d %s %s", code, stdout, stderr)
	}

	catalogKey, builderPublic := filepath.Join(keys, "catalog-2026.pub"), filepath.Join(keys, "pipeline-2026.pub")
	if code, _, stderr := packageCLI(t, "verify", "-key", catalogKey, zip); code != 1 || !strings.Contains(stderr, "-builder") {
		t.Errorf("verify without the key of the builder: %d %s", code, stderr)
	}
	code, stdout, stderr = packageCLI(t, "verify", "-key", catalogKey, "-builder", builderPublic, "-from", source, zip)
	if code != 0 || !strings.Contains(stdout, "Built from https://github.example.org/packages/tickets at "+revision) ||
		!strings.Contains(stdout, "attested with the key pipeline-2026") || !strings.Contains(stdout, "byte for byte") {
		t.Errorf("verify with the builder, packed again: %d %s %s", code, stdout, stderr)
	}
	write("templates/ticket.full.gohtml", "<p>{{ .Model.Title }}?</p>")
	if code, _, stderr := packageCLI(t, "verify", "-key", catalogKey, "-builder", builderPublic, "-from", source, zip); code != 1 ||
		!strings.Contains(stderr, "gives another ZIP") {
		t.Errorf("verify from a folder that holds other files: %d %s", code, stderr)
	}
	if code, stdout, stderr := packageCLI(t, "index", "-key", catalogKey, "-builder", builderPublic, out); code != 0 ||
		!strings.Contains(stdout, "1 versions with their build") {
		t.Errorf("the index with the build: %d %s %s", code, stdout, stderr)
	}
	if err := os.Remove(zip + ".build"); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := packageCLI(t, "verify", "-key", catalogKey, "-builder", builderPublic, zip); code != 1 ||
		!strings.Contains(stderr, "no build that a builder of the catalog signed") {
		t.Errorf("verify with builders, without a build: %d %s", code, stderr)
	}
	if code, _, stderr := packageCLI(t, "index", "-key", catalogKey, "-builder", builderPublic, out); code != 1 {
		t.Errorf("an index with builders, without a build: %d %s", code, stderr)
	}
}
