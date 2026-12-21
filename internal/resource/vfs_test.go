package resource

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVFSMounts(t *testing.T) {
	ctx := context.Background()
	root := NewMem(map[string][]byte{"/a.yaml": []byte("root")})
	shop := NewMem(map[string][]byte{"/x.yaml": []byte("shop")})
	vfs := NewVFS()
	if err := vfs.Mount("/", root); err != nil {
		t.Fatal(err)
	}
	if err := vfs.Mount("/sites/shop", shop); err != nil {
		t.Fatal(err)
	}
	if err := vfs.Mount("/sites/shop", shop); err == nil {
		t.Error("duplicate mount must fail")
	}
	if r, err := vfs.Get(ctx, "/sites/shop/x.yaml"); err != nil || string(r.Data) != "shop" || r.Path != "/sites/shop/x.yaml" {
		t.Errorf("mounted get: %v %+v", err, r)
	}
	if r, err := vfs.Get(ctx, "/a.yaml"); err != nil || string(r.Data) != "root" {
		t.Errorf("root get: %v", err)
	}
	if _, err := vfs.Get(ctx, "/../../a.yaml"); err != nil {
		t.Errorf("path is cleaned, not rejected: %v", err)
	}
	entries, err := vfs.List(ctx, "/sites")
	if err != nil || len(entries) != 1 || entries[0].Name != "shop" || !entries[0].IsDir {
		t.Errorf("synthetic mount dir: %v %v", entries, err)
	}
	if err := vfs.Put(ctx, "/sites/shop/y.yaml", []byte("y")); err != nil {
		t.Errorf("put: %v", err)
	}
	if ok, _ := shop.Exists(ctx, "/y.yaml"); !ok {
		t.Error("put must land in the mounted driver")
	}
}

func TestFSDriverContainsPaths(t *testing.T) {
	ctx := context.Background()
	disk, err := NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := disk.Put(ctx, "/../../evil.yaml", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if ok, _ := disk.Exists(ctx, "/evil.yaml"); !ok {
		t.Error("traversal must be confined to the root")
	}
	if _, err := disk.Get(ctx, "/missing.yaml"); !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

func TestOpenStreamsAndFallsBack(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	fsd, _ := NewFS(dir)
	_ = fsd.Put(ctx, "/media/clip.bin", []byte("0123456789"))
	mem := NewMem(map[string][]byte{"/m.bin": []byte("abcdefghij")})

	vfs := NewVFS()
	_ = vfs.Mount("/", fsd)
	_ = vfs.Mount("/mem", mem)

	for resourcePath, want := range map[string]string{"/media/clip.bin": "56789", "/mem/m.bin": "fghij"} {
		file, err := Open(ctx, vfs, resourcePath) // FS: real file access; Mem: fallback via Get
		if err != nil {
			t.Fatalf("%s: %v", resourcePath, err)
		}
		if file.Size != 10 {
			t.Errorf("%s size = %d", resourcePath, file.Size)
		}
		if _, err := file.Seek(5, 0); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 5)
		if n, _ := file.Read(buf); string(buf[:n]) != want {
			t.Errorf("%s after seek: %q, want %q", resourcePath, buf[:n], want)
		}
		file.Close()
	}
	if _, err := Open(ctx, vfs, "/media/missing.bin"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing file: %v", err)
	}
	if _, err := Open(ctx, vfs, "/media"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a directory is not a file: %v", err)
	}
}

// After a folder was emptied by deleting its files, PruneEmptyDirs removes it and the parents that became empty, and
// nothing else.
func TestPruneEmptyDirs(t *testing.T) {
	root := t.TempDir()
	driver, err := NewFS(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	put := func(p string) {
		if err := driver.Put(ctx, p, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	put("/site/news/img/pic.png")
	put("/site/news/a.yaml")
	put("/site/keep/b.yaml")
	exists := func(p string) bool { _, err := os.Stat(filepath.Join(root, p)); return err == nil }

	// A folder that still holds files is left alone, however it is asked.
	if err := driver.PruneEmptyDirs(ctx, "/site/news"); err != nil || !exists("site/news/a.yaml") || !exists("site/news/img/pic.png") {
		t.Fatalf("a folder with content must survive: %v", err)
	}
	// Once the files are gone, the folder, its empty subfolders and the parents that became empty go; siblings stay.
	_ = driver.Delete(ctx, "/site/news/a.yaml")
	_ = driver.Delete(ctx, "/site/news/img/pic.png")
	if err := driver.PruneEmptyDirs(ctx, "/site/news"); err != nil {
		t.Fatal(err)
	}
	if exists("site/news") || !exists("site/keep/b.yaml") || !exists("site") {
		t.Error("news (with its empty img) is removed, the site folder still holds keep/")
	}
	// Climbing stops at the root of the driver: even when everything is empty the root itself stays.
	_ = driver.Delete(ctx, "/site/keep/b.yaml")
	if err := driver.PruneEmptyDirs(ctx, "/site/keep"); err != nil {
		t.Fatal(err)
	}
	if exists("site") {
		t.Error("the parents that became empty are removed")
	}
	if _, err := os.Stat(root); err != nil {
		t.Error("the root of the driver is never removed")
	}
	// Paths that do not exist, and paths outside the root, are not an error and not a risk.
	if err := driver.PruneEmptyDirs(ctx, "/no/such/path"); err != nil {
		t.Errorf("missing: %v", err)
	}
	if err := driver.PruneEmptyDirs(ctx, "/../../etc"); err != nil {
		t.Errorf("outside: %v", err)
	}
	if err := driver.PruneEmptyDirs(ctx, "/"); err != nil {
		t.Errorf("root: %v", err)
	}
}

// PruneEmptyDirs only tidies the path of what was moved or deleted. Empty folders beside it were made on purpose (the
// editor's "New folder") and stay, also when the moved thing was a single file whose folder holds them, and also at
// the root.
func TestPruneEmptyDirsLeavesFoldersBesideThePathAlone(t *testing.T) {
	root := t.TempDir()
	driver, err := NewFS(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	exists := func(p string) bool { _, err := os.Stat(filepath.Join(root, p)); return err == nil }
	for _, dir := range []string{"site/guides/2026", "site/news/draft", "empty"} {
		if err := driver.MakeDir(ctx, "/"+dir); err != nil {
			t.Fatal(err)
		}
	}
	if err := driver.Put(ctx, "/site/news/a.yaml", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := driver.Put(ctx, "/site/b.yaml", []byte("x")); err != nil {
		t.Fatal(err)
	}

	// A single file was moved out of news: news still holds the empty folder draft, so nothing goes.
	_ = driver.Delete(ctx, "/site/news/a.yaml")
	if err := driver.PruneEmptyDirs(ctx, "/site/news/a.yaml"); err != nil {
		t.Fatal(err)
	}
	if !exists("site/news/draft") || !exists("site/guides/2026") || !exists("empty") {
		t.Error("empty folders beside the path stay")
	}
	// The same from one level up (the file was in the site folder).
	_ = driver.Delete(ctx, "/site/b.yaml")
	if err := driver.PruneEmptyDirs(ctx, "/site/b.yaml"); err != nil {
		t.Fatal(err)
	}
	if !exists("site/guides/2026") || !exists("site/news/draft") {
		t.Error("the empty folders in the site folder stay")
	}
	// Asked about the root, it does nothing at all: not the root, and nothing below it.
	if err := driver.PruneEmptyDirs(ctx, "/"); err != nil || !exists("empty") || !exists("site/guides/2026") {
		t.Errorf("the root is never tidied: %v", err)
	}
	// A folder that was moved away as a whole: what is left of it goes, with the parents it emptied; the siblings stay.
	if err := driver.PruneEmptyDirs(ctx, "/site/guides"); err != nil {
		t.Fatal(err)
	}
	if exists("site/guides") || !exists("site/news/draft") || !exists("empty") {
		t.Error("only the moved folder is removed")
	}
	// A symbolic link to a folder is not a folder to remove, neither as the path nor as a parent on the way up.
	if err := os.Symlink(filepath.Join(root, "empty"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := driver.PruneEmptyDirs(ctx, "/link"); err != nil || !exists("link") || !exists("empty") {
		t.Errorf("the link and its target stay: %v", err)
	}
	if err := driver.PruneEmptyDirs(ctx, "/link/x.yaml"); err != nil || !exists("link") || !exists("empty") {
		t.Errorf("a link on the way up stays: %v", err)
	}
}

// An empty directory can be created on the file system, also nested; it never overwrites anything, and never leaves the
// root.
func TestMakeDir(t *testing.T) {
	root := t.TempDir()
	driver, err := NewFS(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := driver.MakeDir(ctx, "/site/guides/2026"); err != nil { // the parents are created too
		t.Fatal(err)
	}
	entries, err := driver.List(ctx, "/site/guides")
	if err != nil || len(entries) != 1 || entries[0].Name != "2026" || !entries[0].IsDir {
		t.Errorf("the new folder is listed as a folder: %v %v", entries, err)
	}
	if err := driver.MakeDir(ctx, "/site/guides"); !errors.Is(err, ErrExists) {
		t.Errorf("a folder that exists: %v", err)
	}
	if err := driver.Put(ctx, "/site/a.yaml", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := driver.MakeDir(ctx, "/site/a.yaml"); !errors.Is(err, ErrExists) {
		t.Errorf("a file of that name is not replaced: %v", err)
	}
	if err := driver.MakeDir(ctx, "/"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("the root: %v", err)
	}
	// ".." is resolved before anything is created: the folder lands inside the root, and nothing appears above it
	if err := driver.MakeDir(ctx, "/site/../../out"); err != nil {
		t.Errorf("a path that tries to climb out is resolved inside the root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "out")); err == nil {
		t.Error("nothing was created above the root")
	}
	if _, err := os.Stat(filepath.Join(root, "out")); err != nil {
		t.Error("it was created inside the root instead")
	}
	// a symbolic link in the way must not lead the new folder out of the root
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip("symbolic links are not available here")
	}
	if err := driver.MakeDir(ctx, "/link/escaped"); err == nil {
		t.Error("a folder below a link that leads out of the root is refused")
	}
	if _, err := os.Stat(filepath.Join(outside, "escaped")); err == nil {
		t.Error("nothing was created outside the root")
	}

	// through the virtual file system, and for a driver that has no directories
	vfs := NewVFS()
	if err := vfs.Mount("/", driver); err != nil {
		t.Fatal(err)
	}
	if err := vfs.MakeDir(ctx, "/site/via-vfs"); err != nil {
		t.Errorf("forwarded to the file system: %v", err)
	}
	mem := NewVFS()
	if err := mem.Mount("/", NewMem(nil)); err != nil {
		t.Fatal(err)
	}
	if err := mem.MakeDir(ctx, "/site/x"); !errors.Is(err, ErrNoEmptyFolders) {
		t.Errorf("a storage without directories says so: %v", err)
	}
}

// A symbolic link in the content folder that leads out of it must not let Put create folders out there, not even when
// the write is refused afterwards.
func TestPutCreatesNothingOutsideTheRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	driver, err := NewFS(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := driver.Put(context.Background(), "/link/new/deep/a.yaml", []byte("x")); err == nil {
		t.Error("writing through the link must fail")
	}
	if _, err := os.Stat(filepath.Join(outside, "new")); !os.IsNotExist(err) {
		t.Errorf("no folder may appear outside the root: %v", err)
	}
	if err := driver.Put(context.Background(), "/inside/deep/a.yaml", []byte("x")); err != nil {
		t.Errorf("inside, missing folders are still made: %v", err)
	}
}

// Large files are written as a stream where the driver can, and read into memory where it cannot.
func TestPutStream(t *testing.T) {
	ctx := context.Background()
	disk, err := NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	vfs := NewVFS()
	_ = vfs.Mount("/disk", disk)
	_ = vfs.Mount("/mem", NewMem(nil))
	for _, p := range []string{"/disk/media/film.mp4", "/mem/media/film.mp4"} {
		if err := PutStream(ctx, vfs, p, strings.NewReader("ein Film"), ""); err != nil {
			t.Fatal(err)
		}
		if loaded, err := vfs.Get(ctx, p); err != nil || string(loaded.Data) != "ein Film" {
			t.Errorf("%s: %v", p, err)
		}
	}
}
