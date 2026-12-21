package repotest

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/catalog"
	"github.com/camus-cms/camus/internal/theme"
)

var packCatalog = flag.Bool("pack", false, "pack the extensions and themes of the repository into catalog/ anew")

// The folder catalog/ is the catalog the example configuration names for development: it offers every extension and
// theme of the repository as it is now, so that what is installed from it is what the repository has, and nothing
// else. "go test ./tools/repotest -run TestTheCatalog -pack" packs them anew after a change.
func TestTheCatalogOffersThePackagesOfTheRepositoryAsTheyAre(t *testing.T) {
	ctx := context.Background()
	const folder = "catalog"
	wanted := map[string]bool{}
	for _, kind := range []theme.Kind{theme.KindExtension, theme.KindTheme} {
		dirs, err := os.ReadDir(string(kind) + "s")
		if err != nil {
			t.Fatal(err)
		}
		for _, dir := range dirs {
			if !dir.IsDir() || strings.HasPrefix(dir.Name(), ".") {
				continue
			}
			pkg, data, err := catalog.Pack(ctx, os.DirFS(filepath.Join(string(kind)+"s", dir.Name())), dir.Name())
			if err != nil {
				t.Errorf("%ss/%s: %v", kind, dir.Name(), err)
				continue
			}
			file := catalog.FileName(pkg.Name, pkg.Version)
			wanted[file] = true
			have, err := os.ReadFile(filepath.Join(folder, file))
			if err == nil && sameFiles(have, data, kind) {
				continue
			}
			if !*packCatalog {
				t.Errorf("%s/%s is not the %s %s as it is now: go test ./tools/repotest -run TestTheCatalog -pack packs it anew",
					folder, file, kind, dir.Name())
				continue
			}
			if err := os.WriteFile(filepath.Join(folder, file), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if name := entry.Name(); strings.HasSuffix(name, ".zip") && !wanted[name] {
			if !*packCatalog {
				t.Errorf("%s/%s is no package of the repository as it is now (another version, or one removed): "+
					"go test ./tools/repotest -run TestTheCatalog -pack removes it", folder, name)
			} else if err := os.Remove(filepath.Join(folder, name)); err != nil {
				t.Fatal(err)
			}
		}
	}

	// the folder is read as the server reads it, unsigned, and every page belongs to a package with its pictures there
	index, _, problems, err := catalog.BuildIndex(ctx, os.DirFS(folder), catalog.Folder{Unsigned: true})
	if err != nil || len(problems) > 0 {
		t.Fatalf("the catalog cannot be read: %v %v", err, problems)
	}
	if len(index.Packages) != len(wanted) {
		t.Errorf("the catalog offers %d packages, the repository has %d", len(index.Packages), len(wanted))
	}
}

// sameFiles says whether the two ZIPs of a package hold the same files: the same bytes, or, packed by another version
// of Go, whose compression may differ, the same content.
func sameFiles(a, b []byte, kind theme.Kind) bool {
	if bytes.Equal(a, b) {
		return true
	}
	_, filesA, errA := theme.ReadZip(a, theme.DefaultZipLimits, kind)
	_, filesB, errB := theme.ReadZip(b, theme.DefaultZipLimits, kind)
	if errA != nil || errB != nil || len(filesA) != len(filesB) {
		return false
	}
	for name, content := range filesA {
		if other, ok := filesB[name]; !ok || !bytes.Equal(content, other) {
			return false
		}
	}
	return true
}
