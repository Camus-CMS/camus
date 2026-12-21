package catalog

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/camus-cms/camus/internal/theme"
)

// club is an extension with a theme of its own, as a directory.
func club() fstest.MapFS {
	return fstest.MapFS{
		"extension.yaml": {Data: []byte("title: Club\nversion: 1.2.0\nlicense: MIT\ncamus: \">=1.4, <2\"\nicon: icon.svg\n")},
		"icon.svg":       {Data: []byte("<svg/>")},
		"types.yaml": {Data: []byte("types:\n  job:\n    title: Job offer\n    fields:\n" +
			"      - {name: location, label: Place, type: text}\n")},
		"templates/job.full.gohtml":                  {Data: []byte("<p>{{ .Model.Title }}</p>")},
		"themes/green/theme.yaml":                    {Data: []byte("title: Green\nversion: 1.0.0\n")},
		"themes/green/templates/default.full.gohtml": {Data: []byte("{{ .Model.Title }}")},
		".git/config":                                {Data: []byte("hidden")},
		"themes/.DS_Store":                           {Data: []byte("hidden")},
	}
}

func TestTheSameFilesMakeTheSameZip(t *testing.T) {
	ctx := context.Background()
	pkg, first, err := Pack(ctx, club(), "club")
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Kind != theme.KindExtension || pkg.Name != "club" || pkg.Version != "1.2.0" || pkg.Camus != ">=1.4, <2" ||
		len(pkg.Files) != 6 || pkg.Files[".git/config"] != nil {
		t.Errorf("the package: %s %s %s %s %d files", pkg.Kind, pkg.Name, pkg.Version, pkg.Camus, len(pkg.Files))
	}
	_, again, err := Pack(ctx, club(), "club")
	if err != nil || string(again) != string(first) {
		t.Errorf("the same files made other bytes: %v", err)
	}
	changed := club()
	changed["templates/job.full.gohtml"] = &fstest.MapFile{Data: []byte("<p>{{ .Model.Title }}!</p>")}
	if _, other, _ := Pack(ctx, changed, "club"); string(other) == string(first) {
		t.Error("other files made the same bytes")
	}
	// What an upload reads back is the package.
	kind, files, err := theme.ReadZip(first, theme.DefaultZipLimits, "")
	if err != nil || kind != theme.KindExtension || len(files) != 6 {
		t.Errorf("read back: %s %d %v", kind, len(files), err)
	}
}

func TestOnlyACompletePackageIsPacked(t *testing.T) {
	ctx := context.Background()
	for problem, change := range map[string]func(fstest.MapFS){
		"a version that is not semantic": func(m fstest.MapFS) {
			m["extension.yaml"] = &fstest.MapFile{Data: []byte("title: Club\nversion: \"1.2\"\n")}
		},
		"package.yaml": func(m fstest.MapFS) { m["package.yaml"] = &fstest.MapFile{Data: []byte("x: 1\n")} },
		"both manifests": func(m fstest.MapFS) {
			m["theme.yaml"] = &fstest.MapFile{Data: []byte("title: x\nversion: 1.0.0\n")}
		},
		"no manifest":    func(m fstest.MapFS) { delete(m, "extension.yaml") },
		"a symlink":      func(m fstest.MapFS) { m["link"] = &fstest.MapFile{Data: []byte("x"), Mode: fs.ModeSymlink} },
		"a broken view":  func(m fstest.MapFS) { m["templates/job.full.gohtml"] = &fstest.MapFile{Data: []byte("{{ if }}")} },
		"a missing icon": func(m fstest.MapFS) { delete(m, "icon.svg") },
	} {
		m := club()
		change(m)
		if _, _, err := Pack(ctx, m, "club"); !errors.Is(err, theme.ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", problem, err)
		}
	}
	if _, _, err := Pack(ctx, club(), "Club!"); !errors.Is(err, theme.ErrInvalid) {
		t.Errorf("an invalid name: %v", err)
	}
}

func TestTheCanonicalFormOfAStatement(t *testing.T) {
	statement := Statement{
		Type: StatementType, Catalog: "catalog.camus.io", Name: "club", Kind: theme.KindExtension, Version: "1.2.0",
		Camus: ">=1.4, <2", Size: 48213, SHA256: strings.Repeat("9f", 32), Published: "2026-12-01T10:00:00Z",
	}
	got, err := statement.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"camus":">=1.4, <2","catalog":"catalog.camus.io","kind":"extension","name":"club",` +
		`"published":"2026-12-01T10:00:00Z","sha256":"` + strings.Repeat("9f", 32) + `","size":48213,` +
		`"type":"camus.package/v1","version":"1.2.0"}`
	if string(got) != want {
		t.Errorf("canonical:\n%s\nwant\n%s", got, want)
	}
	statement.Camus = ""
	if got, _ := statement.Canonical(); strings.Contains(string(got), "camus\"") {
		t.Errorf("a statement without versions of Camus has no member camus: %s", got)
	}
	for problem, change := range map[string]func(*Statement){
		"type":              func(s *Statement) { s.Type = "camus.package/v2" },
		"catalog uppercase": func(s *Statement) { s.Catalog = "Catalog.camus.io" },
		"catalog a URL":     func(s *Statement) { s.Catalog = "https://catalog.camus.io" },
		"name":              func(s *Statement) { s.Name = "Club" },
		"kind":              func(s *Statement) { s.Kind = "plugin" },
		"version":           func(s *Statement) { s.Version = "1.2" },
		"camus":             func(s *Statement) { s.Camus = `>=1.4"` },
		"size":              func(s *Statement) { s.Size = 0 },
		"sha256":            func(s *Statement) { s.SHA256 = strings.Repeat("9F", 32) },
		"published zone":    func(s *Statement) { s.Published = "2026-12-01T11:00:00+01:00" },
		"published nanos":   func(s *Statement) { s.Published = "2026-12-01T10:00:00.5Z" },
	} {
		bad := statement
		change(&bad)
		if _, err := bad.Canonical(); err == nil {
			t.Errorf("%s: the statement was taken", problem)
		}
	}
}

func TestASignatureBindsThePackageToItsCatalog(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if _, err := GenerateKey(dir, "camus-2026"); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateKey(dir, "camus-2026"); err == nil {
		t.Error("a key was overwritten")
	}
	if info, err := os.Stat(filepath.Join(dir, "camus-2026.key")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the private key must be its owner's only: %v %v", info.Mode(), err)
	}
	private, err := ReadPrivateKey(filepath.Join(dir, "camus-2026.key"))
	if err != nil {
		t.Fatal(err)
	}
	public, err := ReadPublicKey(filepath.Join(dir, "camus-2026.pub"))
	if err != nil {
		t.Fatal(err)
	}
	if again, err := ParsePublicKey(public.ID, public.Encoded()); err != nil || !again.Key.Equal(public.Key) {
		t.Errorf("the public key as a configuration names it: %v", err)
	}
	if _, err := GenerateKey(dir, "other"); err != nil {
		t.Fatal(err)
	}
	other, _ := ReadPublicKey(filepath.Join(dir, "other.pub"))
	stranger := &PublicKey{ID: "camus-2026", Key: other.Key}

	pkg, data, err := Pack(ctx, club(), "club")
	if err != nil {
		t.Fatal(err)
	}
	published := time.Date(2026, 12, 1, 11, 0, 0, 500, time.FixedZone("CET", 3600))
	signature, err := Sign(NewStatement("catalog.camus.io", pkg, data, published), private)
	if err != nil {
		t.Fatal(err)
	}
	if signature.Statement.Published != "2026-12-01T10:00:00Z" || signature.Key != "camus-2026" {
		t.Errorf("the statement: %+v", signature)
	}
	if err := signature.Verify([]*PublicKey{other, public}); err != nil {
		t.Errorf("verify: %v", err)
	}
	read, err := ReadPackage(ctx, "/somewhere/club-1.2.0.zip", data)
	if err != nil {
		t.Fatal(err)
	}
	if err := signature.Statement.Matches(read, data); err != nil {
		t.Errorf("matches: %v", err)
	}

	if err := signature.Verify([]*PublicKey{other}); !errors.Is(err, ErrUntrusted) {
		t.Errorf("a key that is not given: %v", err)
	}
	if err := signature.Verify([]*PublicKey{stranger}); !errors.Is(err, ErrUntrusted) {
		t.Errorf("another key under the same ID: %v", err)
	}
	for field, change := range map[string]func(*Statement){
		"catalog": func(s *Statement) { s.Catalog = "catalog.example.org" },
		"name":    func(s *Statement) { s.Name = "club2" },
		"version": func(s *Statement) { s.Version = "1.3.0" },
		"sha256":  func(s *Statement) { s.SHA256 = strings.Repeat("0", 64) },
	} {
		forged := *signature
		change(&forged.Statement)
		if err := forged.Verify([]*PublicKey{public}); !errors.Is(err, ErrUntrusted) {
			t.Errorf("a statement with another %s: %v", field, err)
		}
	}
	tampered := append([]byte{}, data...)
	tampered[len(tampered)/2] ^= 0xff
	if err := signature.Statement.Matches(read, tampered); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Errorf("a changed ZIP: %v", err)
	}
}

func TestTheFileOfAPackageNamesIt(t *testing.T) {
	ctx := context.Background()
	_, data, err := Pack(ctx, club(), "club")
	if err != nil {
		t.Fatal(err)
	}
	if pkg, err := ReadPackage(ctx, "club-1.2.0.zip", data); err != nil || pkg.Name != "club" {
		t.Errorf("club-1.2.0.zip: %v", err)
	}
	for _, name := range []string{"club.zip", "club-1.3.0.zip", "Club-1.2.0.zip", "-1.2.0.zip"} {
		if _, err := ReadPackage(ctx, name, data); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	pre := club()
	pre["extension.yaml"] = &fstest.MapFile{Data: []byte("title: Club\nversion: 2.0.0-rc.1\n")}
	delete(pre, "icon.svg")
	_, data, err = Pack(ctx, pre, "club")
	if err != nil {
		t.Fatal(err)
	}
	if pkg, err := ReadPackage(ctx, "club-2.0.0-rc.1.zip", data); err != nil || pkg.Name != "club" {
		t.Errorf("a pre-release: %v", err)
	}
}

// A language pack is a package like the others: named by the code of its language, packed, signed and read back as one.
func TestALanguagePackIsAPackage(t *testing.T) {
	ctx := context.Background()
	brazilian := fstest.MapFS{
		"language.yaml": {Data: []byte("code: pt-BR\nname: Português (Brasil)\nversion: 1.0.0\nlicense: CC-BY-4.0\n")},
		"site.yaml":     {Data: []byte("\"Page not found\": \"Página não encontrada\"\n")},
		"README.md":     {Data: []byte("# Português (Brasil)\n")},
	}
	pkg, data, err := Pack(ctx, brazilian, "pt-BR")
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Kind != theme.KindLanguage || pkg.Name != "pt-BR" || pkg.Title != "Português (Brasil)" ||
		pkg.Language == nil || FileName(pkg.Name, pkg.Version) != "pt-BR-1.0.0.zip" {
		t.Errorf("the package: %s %s %q %s", pkg.Kind, pkg.Name, pkg.Title, pkg.Version)
	}
	read, err := ReadPackage(ctx, "/catalog/pt-BR-1.0.0.zip", data)
	if err != nil || read.Kind != theme.KindLanguage || read.Name != "pt-BR" {
		t.Fatalf("read back: %v %v", read, err)
	}
	statement := NewStatement("catalog.camus.io", pkg, data, time.Now())
	if statement.Kind != theme.KindLanguage || statement.Matches(read, data) != nil {
		t.Errorf("the statement: %+v", statement)
	}
	for name, files := range map[string]fstest.MapFS{
		"Brazilian": brazilian,
		"pt-PT":     brazilian,
		"pt-BR": {
			"language.yaml": brazilian["language.yaml"],
			"index.js":      {Data: []byte("alert(1)")},
		},
	} {
		if _, _, err := Pack(ctx, files, name); !errors.Is(err, theme.ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
}
