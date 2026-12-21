package app

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func languageCLI(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := runLanguage(args, &out, &errb)
	return code, out.String(), errb.String()
}

// camus language writes the template of a pack, which check reads back: as it comes, it lacks the name; filled in, it
// counts its texts; a translation that loses a placeholder is a problem.
func TestLanguageCommands(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "pl.zip")
	if code, stdout, stderr := languageCLI("template", "-o", file, "pl"); code != 0 || !strings.Contains(stdout, "a pack for pl") {
		t.Fatalf("template: %d %s %s", code, stdout, stderr)
	}
	if code, _, stderr := languageCLI("template", "-o", file, "pl"); code != 1 || !strings.Contains(stderr, "exists") {
		t.Errorf("over an existing file: %d %s", code, stderr)
	}
	if code, _, _ := languageCLI("template", "-o", filepath.Join(dir, "x.zip"), "Polish"); code != 1 {
		t.Errorf("no language code: %d", code)
	}
	archive, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range archive.File {
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		var content bytes.Buffer
		_, _ = content.ReadFrom(reader)
		_ = reader.Close()
		path := filepath.Join(dir, filepath.FromSlash(entry.Name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = archive.Close()
	pack := filepath.Join(dir, "pl")

	if code, _, stderr := languageCLI("check", pack); code != 1 || !strings.Contains(stderr, "the name of the language is missing") {
		t.Errorf("check without a name: %d %s", code, stderr)
	}
	if err := os.WriteFile(filepath.Join(pack, "language.yaml"), []byte("code: pl\nname: Polski\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pack, "visitors.yaml"), []byte(`"signin.title": "Zaloguj się"`+"\n"+
		`"enter.intro": "Zalogować się?"`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := languageCLI("check", pack)
	if code != 1 || !strings.Contains(stdout, "Polski (pl)") || !strings.Contains(stdout, "visitors.yaml      1 of") ||
		!strings.Contains(stdout, `problem: visitors.yaml: "enter.intro": the translation has the placeholders [], the text [{email}]`) {
		t.Errorf("check: %d %s %s", code, stdout, stderr)
	}
	if code, _, _ := languageCLI("check"); code != 2 {
		t.Errorf("check without a folder: %d", code)
	}
	if code, _, _ := languageCLI("translate", pack); code != 2 {
		t.Errorf("an unknown command: %d", code)
	}
}
