package resource

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/unicode/norm"
)

// spellingDisk is a FS that keeps to the spellings of its disk, also where the disk tells them apart, as it does where
// the disk ignores case.
func spellingDisk(t *testing.T, files map[string]string) *FS {
	t.Helper()
	driver, err := NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		full := filepath.Join(driver.root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	driver.spellings = &listings{folders: map[string]listing{}}
	return driver
}

// A name is found as the disk lists it, and in no other spelling, so that what checks a path above the store
// (who may see a site, which file holds who may see a folder) sees the path the disk takes.
func TestTheFileDriverKeepsToTheSpellingsOfTheDisk(t *testing.T) {
	ctx := context.Background()
	cafe := norm.NFC.String("café.txt")
	driver := spellingDisk(t, map[string]string{
		"/sites/blog/index.yaml":                    "type: page\n",
		"/sites/demo/intern/_meta/_folder.yaml":     "access: [authenticated]\n",
		"/sites/demo/intern/notice.yaml":            "type: page\nmeta: {access: [public]}\n",
		"/sites/demo/media/" + cafe:                 "x",
		"/site-store/blog.yaml":                     "hosts: [blog.test]\n",
		"/sites/demo/media/_meta/" + cafe + ".yaml": "alt: x\n",
	})
	for _, found := range []string{"/sites/blog/index.yaml", "/sites/demo/intern/_meta/_folder.yaml",
		"/sites/demo/media/" + cafe, "/site-store/blog.yaml"} {
		if exists, err := driver.Exists(ctx, found); !exists || err != nil {
			t.Errorf("%s as listed: %v %v", found, exists, err)
		}
	}
	for _, otherwise := range []string{
		"/sites/BLOG/index.yaml", "/Sites/blog/index.yaml", "/site-store/BLOG.yaml", "/site-store/blog.YAML",
		"/sites/demo/intern/_META/_folder.yaml", "/sites/demo/intern/_meta/_folder.YAML",
		"/sites/demo/media/" + norm.NFD.String(cafe), "/sites/demo/media/CAFÉ.txt",
	} {
		if _, err := driver.Get(ctx, otherwise); !errors.Is(err, ErrNotFound) {
			t.Errorf("get %s: %v", otherwise, err)
		}
		if exists, err := driver.Exists(ctx, otherwise); exists || err != nil {
			t.Errorf("exists %s: %v %v", otherwise, exists, err)
		}
		if _, err := driver.Stat(ctx, otherwise); !errors.Is(err, ErrNotFound) {
			t.Errorf("stat %s: %v", otherwise, err)
		}
		if _, err := driver.Open(ctx, otherwise); !errors.Is(err, ErrNotFound) {
			t.Errorf("open %s: %v", otherwise, err)
		}
		if err := driver.Delete(ctx, otherwise); !errors.Is(err, ErrNotFound) {
			t.Errorf("delete %s: %v", otherwise, err)
		}
		if err := driver.Put(ctx, otherwise, []byte("tags: [x]\n")); !errors.Is(err, ErrExists) {
			t.Errorf("put %s: %v", otherwise, err)
		}
	}
	for _, folder := range []string{"/sites/BLOG", "/sites/demo/intern/_META"} {
		if _, err := driver.List(ctx, folder); !errors.Is(err, ErrNotFound) {
			t.Errorf("list %s: %v", folder, err)
		}
		if err := driver.MakeDir(ctx, folder+"/new"); !errors.Is(err, ErrExists) {
			t.Errorf("make %s/new: %v", folder, err)
		}
	}
	if data, err := os.ReadFile(filepath.Join(driver.root, "sites/demo/intern/_meta/_folder.yaml")); err != nil ||
		string(data) != "access: [authenticated]\n" {
		t.Errorf("the setting of the folder: %q %v", data, err)
	}

	// what is not there in any spelling is written as given, in a folder spelled as listed
	if err := driver.Put(ctx, "/sites/demo/intern/minutes.yaml", []byte("type: page\n")); err != nil {
		t.Errorf("a new page: %v", err)
	}
	if err := driver.Put(ctx, "/sites/demo/news/new/a.yaml", []byte("type: page\n")); err != nil {
		t.Errorf("a new page in new folders: %v", err)
	}
	if err := driver.MakeDir(ctx, "/sites/demo/archive"); err != nil {
		t.Errorf("a new folder: %v", err)
	}

	// a name that changes its spelling is found in the new one only
	from := filepath.Join(driver.root, "sites/demo/intern/notice.yaml")
	if err := os.Rename(from, filepath.Join(driver.root, "sites/demo/intern/Notice.yaml")); err != nil {
		t.Fatal(err)
	}
	if exists, _ := driver.Exists(ctx, "/sites/demo/intern/notice.yaml"); exists {
		t.Error("the old spelling is still found")
	}
	if exists, _ := driver.Exists(ctx, "/sites/demo/intern/Notice.yaml"); !exists {
		t.Error("the new spelling is not found")
	}
}

// Whether a disk ignores case is seen from what it holds, or from a file made for a moment, which it leaves no trace of.
func TestTheFileDriverSeesWhetherTheDiskIgnoresCase(t *testing.T) {
	probe := t.TempDir()
	if err := os.WriteFile(filepath.Join(probe, "probe"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(probe, "PROBE"))
	ignores := err == nil
	for name, files := range map[string][]string{"empty": nil, "with names": {"Media", "news"}, "digits": {"2026"}} {
		dir := t.TempDir()
		for _, file := range files {
			if err := os.WriteFile(filepath.Join(dir, file), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := ignoresCase(dir); got != ignores {
			t.Errorf("%s: %v, the disk ignores case: %v", name, got, ignores)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != len(files) {
			t.Errorf("%s: the probe was left: %v", name, entries)
		}
		driver, err := NewFS(dir)
		if err != nil {
			t.Fatal(err)
		}
		if (driver.spellings != nil) != ignores {
			t.Errorf("%s: keeps to the spellings: %v", name, driver.spellings != nil)
		}
	}
}
