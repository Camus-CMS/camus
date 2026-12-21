package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

const (
	testRepository = "https://git.example.org/packages/club"
	testRevision   = "0123456789abcdef0123456789abcdef01234567"
)

// attest says in the folder that the ZIP of the package was built from the test repository, signed with the key.
func (f *folder) attest(name, version string, key *PrivateKey) {
	f.t.Helper()
	file := FileName(name, version)
	data := f.files[file].Data
	pkg, err := ReadPackage(context.Background(), file, data)
	if err != nil {
		f.t.Fatal(err)
	}
	build := NewBuild(pkg, data, testRepository, testRevision, "extensions/"+name,
		"https://git.example.org/packages/club/runs/7", time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	signed, err := Attest(build, key)
	if err != nil {
		f.t.Fatal(err)
	}
	f.files[file+".build"] = &fstest.MapFile{Data: marshal(f.t, signed)}
}

// A build binds the ZIP, by its hash, to the repository, the commit and the folder it was packed from, and to the run
// that packed it, in a canonical form; a build changed after it was signed does not check, and one about another ZIP
// does not match.
func TestABuildIsSignedByItsBuilder(t *testing.T) {
	ctx := context.Background()
	builder, public := testKey(t, "pipeline-2026")
	pkg, data, err := Pack(ctx, clubVersion("1.2.0"), "club")
	if err != nil {
		t.Fatal(err)
	}
	built := time.Date(2026, 12, 1, 10, 0, 0, 500, time.FixedZone("CET", 3600))
	build := NewBuild(pkg, data, testRepository, testRevision, "extensions/club", "", built)
	canonical, err := build.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"built":"2026-12-01T09:00:00Z","kind":"extension","name":"club","path":"extensions/club",` +
		`"repository":"https://git.example.org/packages/club","revision":"` + testRevision + `","sha256":"` +
		build.SHA256 + `","type":"camus.package.build/v1","version":"1.2.0"}`; string(canonical) != want {
		t.Errorf("the canonical form:\n%s\n%s", canonical, want)
	}
	signed, err := Attest(build, builder)
	if err != nil {
		t.Fatal(err)
	}
	if err := signed.Verify([]*PublicKey{public}); err != nil {
		t.Errorf("verify: %v", err)
	}
	if err := signed.Statement.Matches(pkg, data); err != nil {
		t.Errorf("matches: %v", err)
	}
	for field, change := range map[string]func(*Build){
		"repository": func(b *Build) { b.Repository = "https://git.example.org/someone/club" },
		"revision":   func(b *Build) { b.Revision = strings.Repeat("f", 40) },
		"path":       func(b *Build) { b.Path = "extensions/other" },
		"run":        func(b *Build) { b.Run = "https://git.example.org/runs/8" },
		"sha256":     func(b *Build) { b.SHA256 = strings.Repeat("0", 64) },
	} {
		forged := *signed
		change(&forged.Statement)
		if err := forged.Verify([]*PublicKey{public}); !errors.Is(err, ErrUntrusted) {
			t.Errorf("a build with another %s: %v", field, err)
		}
	}
	other, otherData, err := Pack(ctx, clubVersion("1.3.0"), "club")
	if err != nil {
		t.Fatal(err)
	}
	if err := signed.Statement.Matches(other, otherData); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Errorf("another ZIP: %v", err)
	}

	for problem, change := range map[string]func(*Build){
		"a tag for a commit":           func(b *Build) { b.Revision = "v1.2.0" },
		"a commit cut short":           func(b *Build) { b.Revision = testRevision[:12] },
		"a repository of ssh":          func(b *Build) { b.Repository = "git@git.example.org:packages/club.git" },
		"a repository with a user":     func(b *Build) { b.Repository = "https://me@git.example.org/club" },
		"a path above the repository":  func(b *Build) { b.Path = "../club" },
		"an absolute path":             func(b *Build) { b.Path = "/extensions/club" },
		"a path not clean":             func(b *Build) { b.Path = "extensions//club" },
		"a run of ftp":                 func(b *Build) { b.Run = "ftp://git.example.org/runs/7" },
		"a time with a zone":           func(b *Build) { b.Built = "2026-12-01T10:00:00+01:00" },
		"another type":                 func(b *Build) { b.Type = StatementType },
		"a name the kind does not fit": func(b *Build) { b.Name = "Club" },
	} {
		bad := build
		change(&bad)
		if _, err := Attest(bad, builder); err == nil {
			t.Errorf("%s: the build was signed", problem)
		}
	}
}

// Where a catalog names its builders, it offers only versions with a build one of them signed: the key of the catalog
// alone does not do. Without builders, the keys of the catalog check a build, and a version keeps its offer without
// one; a build that does not check is left out of it.
func TestTheBuildersOfACatalog(t *testing.T) {
	ctx := context.Background()
	private, public := testKey(t, "camus-2026")
	builder, builderPublic := testKey(t, "pipeline-2026")
	signed := &folder{t: t, key: private, catalog: "catalog.example.org", files: fstest.MapFS{}}
	signed.add(clubVersion("1.1.0"), "club")
	signed.add(clubVersion("1.2.0"), "club")
	signed.add(clubVersion("1.3.0"), "club")
	signed.attest("club", "1.2.0", builder)
	signed.attest("club", "1.3.0", private) // the catalog vouches for it itself

	ix, _, problems, err := BuildIndex(ctx, signed.files, Folder{})
	if err != nil || len(problems) != 0 {
		t.Fatal(err, problems)
	}
	club := ix.Packages[0]
	if build := club.Version("1.2.0").Build; build == nil || build.Repository != testRepository ||
		build.Revision != testRevision || build.Path != "extensions/club" || build.Key != "pipeline-2026" ||
		club.Version("1.1.0").Build != nil {
		t.Fatalf("the builds in the index: %+v", club.Versions)
	}

	// Without builders: the keys of the catalog check the builds.
	verified, problems := ix.Verify([]*PublicKey{public}, nil)
	versions := verified.Packages[0]
	if len(versions.Versions) != 3 || versions.Version("1.3.0").Build == nil || versions.Version("1.2.0").Build != nil ||
		len(problems) != 1 || !strings.Contains(problems[0], "club 1.2.0, the build") {
		t.Errorf("without builders: %v %+v", problems, versions.Versions)
	}
	// With builders: only what one of them signed.
	verified, problems = ix.Verify([]*PublicKey{public}, []*PublicKey{builderPublic})
	versions = verified.Packages[0]
	if len(versions.Versions) != 1 || versions.Versions[0].Version != "1.2.0" || versions.Versions[0].Build == nil ||
		len(problems) != 2 {
		t.Errorf("with builders: %v %+v", problems, versions.Versions)
	}
	// A build changed after it was signed.
	ix.Packages[0].Version("1.2.0").Build.Revision = strings.Repeat("f", 40)
	if verified, problems := ix.Verify([]*PublicKey{public}, []*PublicKey{builderPublic}); len(problems) != 3 ||
		len(verified.Packages[0].Versions) != 0 {
		t.Errorf("a changed build: %v", problems)
	}

	// A folder with builders: a ZIP without a build they signed is left out, with the reason.
	ix, problems, err = buildIndexOf(ctx, signed.files, Folder{
		Keys: []*PublicKey{public}, Builders: []*PublicKey{builderPublic}, Lenient: true,
	})
	if err != nil || len(ix.Packages[0].Versions) != 1 || len(problems) != 2 ||
		!strings.Contains(strings.Join(problems, "\n"), "club-1.1.0.zip: "+ErrNoBuild.Error()) {
		t.Errorf("a folder with builders: %v %v", err, problems)
	}
	// Without builders, a lenient folder keeps a version whose build does not check, without the build.
	ix, problems, err = buildIndexOf(ctx, signed.files, Folder{Keys: []*PublicKey{public}, Lenient: true})
	if err != nil || len(ix.Packages[0].Versions) != 3 || ix.Packages[0].Version("1.2.0").Build != nil ||
		ix.Packages[0].Version("1.3.0").Build == nil || len(problems) != 1 {
		t.Errorf("a lenient folder without builders: %v %v %+v", err, problems, ix.Packages[0].Versions)
	}
	// One that is not lenient fails.
	if _, _, err := buildIndexOf(ctx, signed.files, Folder{Builders: []*PublicKey{builderPublic}}); err == nil {
		t.Error("a folder with builders, a ZIP without a build")
	}
	// A build about another ZIP.
	signed.files["club-1.1.0.zip.build"] = signed.files["club-1.2.0.zip.build"]
	if _, _, err := buildIndexOf(ctx, signed.files, Folder{}); err == nil || !strings.Contains(err.Error(),
		"club-1.1.0.zip.build: the build is not about this package") {
		t.Errorf("a build about another ZIP: %v", err)
	}
	// An unsigned folder ignores the builds, as it ignores the signatures.
	ix, problems, err = buildIndexOf(ctx, signed.files, Folder{Unsigned: true})
	if err != nil || len(problems) != 0 || ix.Packages[0].Versions[0].Build != nil {
		t.Errorf("an unsigned folder: %v %v %+v", err, problems, ix.Packages[0].Versions)
	}
}

// buildIndexOf is BuildIndex without the icons.
func buildIndexOf(ctx context.Context, files fstest.MapFS, folder Folder) (*Index, []string, error) {
	ix, _, problems, err := BuildIndex(ctx, files, folder)
	return ix, problems, err
}

// The provenance of a package installed keeps its build, whose signature checks again from package.yaml alone.
func TestTheProvenanceKeepsTheBuild(t *testing.T) {
	ctx := context.Background()
	private, _ := testKey(t, "camus-2026")
	builder, builderPublic := testKey(t, "pipeline-2026")
	pkg, data, err := Pack(ctx, clubVersion("1.2.0"), "club")
	if err != nil {
		t.Fatal(err)
	}
	signed, err := Sign(NewStatement("catalog.example.org", pkg, data, time.Now()), private)
	if err != nil {
		t.Fatal(err)
	}
	built, err := Attest(NewBuild(pkg, data, testRepository, testRevision, "", "", time.Now()), builder)
	if err != nil {
		t.Fatal(err)
	}
	out, err := NewProvenance("https://catalog.example.org/packages.json", signed, indexBuild(built), pkg.Files,
		"alice", time.Now()).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	read, err := ParseProvenance(out)
	if err != nil {
		t.Fatal(err)
	}
	if read.Build == nil || read.Build.Repository != testRepository || read.Build.Path != "" {
		t.Fatalf("the build in package.yaml:\n%s", out)
	}
	again := read.Build.Signed(read.Name, read.Kind, read.Version, read.SHA256)
	if err := again.Verify([]*PublicKey{builderPublic}); err != nil {
		t.Errorf("the build checks again from package.yaml: %v", err)
	}
}
