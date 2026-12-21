package resource

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// FS is the driver for the real file system. In Kubernetes typically a
// shared NFS/RWX volume. Writes are atomic (temp + rename). On a disk that ignores case it keeps to the names as the
// disk lists them (see spelling.go).
type FS struct {
	root      string
	spellings *listings // where the disk ignores case; nil where it tells them apart
}

const tmpPrefix = ".camus-tmp-"

// NewFS serves the directory dir, which it creates if it is missing.
func NewFS(dir string) (*FS, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	driver := &FS{root: resolved}
	if ignoresCase(resolved) {
		driver.spellings = &listings{folders: map[string]listing{}}
	}
	return driver, nil
}

// full is where resourcePath lies on the disk. On a disk that ignores case its names must be spelled as the folders
// list them (see spelling.go): reading finds nothing under another spelling, and writing finds the name taken.
func (f *FS) full(resourcePath string, writing bool) (string, string, error) {
	resourcePath, err := Clean(resourcePath)
	if err != nil {
		return "", "", err
	}
	if f.spellings != nil && !f.spellings.spelledAsListed(f.root, resourcePath) {
		if writing {
			return "", "", fmt.Errorf("%w: %s is there in another spelling", ErrExists, resourcePath)
		}
		return "", "", ErrNotFound
	}
	return filepath.Join(f.root, filepath.FromSlash(resourcePath)), resourcePath, nil
}

// inside makes sure that symlinks do not lead out of the root.
func (f *FS) inside(full string) error {
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return err
	}
	if resolved != f.root && !strings.HasPrefix(resolved, f.root+string(filepath.Separator)) {
		return ErrInvalidPath
	}
	return nil
}

func mapErr(err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return ErrNotFound
	}
	return err
}

// Get reads a file.
func (f *FS) Get(_ context.Context, resourcePath string) (*Resource, error) {
	full, clean, err := f.full(resourcePath, false)
	if err != nil {
		return nil, err
	}
	if err := f.inside(full); err != nil {
		return nil, mapErr(err)
	}
	fileInfo, err := os.Stat(full)
	if err != nil {
		return nil, mapErr(err)
	}
	if fileInfo.IsDir() {
		return nil, ErrNotFound
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, mapErr(err)
	}
	return &Resource{
		Path:    clean,
		Data:    data,
		Version: fmt.Sprintf("%x-%x", fileInfo.ModTime().UnixNano(), fileInfo.Size()),
		ModTime: fileInfo.ModTime(),
	}, nil
}

// Open opens a file for streaming.
func (f *FS) Open(_ context.Context, resourcePath string) (*File, error) {
	full, _, err := f.full(resourcePath, false)
	if err != nil {
		return nil, err
	}
	if err := f.inside(full); err != nil {
		return nil, mapErr(err)
	}
	fh, err := os.Open(full)
	if err != nil {
		return nil, mapErr(err)
	}
	fileInfo, err := fh.Stat()
	if err != nil || fileInfo.IsDir() {
		fh.Close()
		return nil, ErrNotFound
	}
	return &File{
		ReadSeeker: fh, Size: fileInfo.Size(), ModTime: fileInfo.ModTime(),
		Version: fmt.Sprintf("%x-%x", fileInfo.ModTime().UnixNano(), fileInfo.Size()), Closer: fh,
	}, nil
}

// Stat returns size and time of a file.
func (f *FS) Stat(_ context.Context, resourcePath string) (*Stat, error) {
	full, _, err := f.full(resourcePath, false)
	if err != nil {
		return nil, err
	}
	if err := f.inside(full); err != nil {
		return nil, mapErr(err)
	}
	fileInfo, err := os.Stat(full)
	if err != nil {
		return nil, mapErr(err)
	}
	if fileInfo.IsDir() {
		return nil, ErrNotFound
	}
	return &Stat{
		Size:    fileInfo.Size(),
		ModTime: fileInfo.ModTime(),
		Version: fmt.Sprintf("%x-%x", fileInfo.ModTime().UnixNano(), fileInfo.Size()),
	}, nil
}

// Exists reports whether a file exists.
func (f *FS) Exists(_ context.Context, resourcePath string) (bool, error) {
	full, _, err := f.full(resourcePath, false)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := f.inside(full); err != nil {
		if errors.Is(mapErr(err), ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	fileInfo, err := os.Stat(full)
	if err != nil {
		if errors.Is(mapErr(err), ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return !fileInfo.IsDir(), nil
}

// List lists a directory.
func (f *FS) List(_ context.Context, dir string) ([]Entry, error) {
	full, _, err := f.full(dir, false)
	if err != nil {
		return nil, err
	}
	if err := f.inside(full); err != nil {
		return nil, mapErr(err)
	}
	des, err := os.ReadDir(full)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]Entry, 0, len(des))
	for _, de := range des {
		if strings.HasPrefix(de.Name(), tmpPrefix) {
			continue
		}
		out = append(out, Entry{Name: de.Name(), IsDir: de.IsDir()})
	}
	return out, nil
}

// Put writes a file.
func (f *FS) Put(_ context.Context, resourcePath string, data []byte) error {
	return f.write(resourcePath, bytes.NewReader(data))
}

// PutStream writes a large file from r without holding it in memory (see StreamWriter); sum is not needed here.
func (f *FS) PutStream(_ context.Context, resourcePath string, r io.Reader, _ string) error {
	return f.write(resourcePath, r)
}

// write writes content to resourcePath through a temporary file that takes the name once it is complete.
func (f *FS) write(resourcePath string, content io.Reader) error {
	full, _, err := f.full(resourcePath, true)
	if err != nil {
		return err
	}
	dir := filepath.Dir(full)
	// Nothing is created outside the root: the nearest folder that exists is checked before the missing ones are made
	// below it.
	if err := f.existingParentInside(full); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := f.inside(dir); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, tmpPrefix+"*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, content); err != nil {
		tmp.Close()
		return err
	}
	// Flushed before it takes the name: after a crash the page is either the old one or the new one, never an empty
	// file.
	if err := Flush(tmp); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), full); err != nil {
		return err
	}
	FlushDir(dir) // the new name, too
	return nil
}

// existingParentInside makes sure that the nearest folder above full that exists already lies inside the root (and is
// not reached through a symbolic link that leads out of it), before anything is created below it.
func (f *FS) existingParentInside(full string) error {
	for parent := filepath.Dir(full); ; parent = filepath.Dir(parent) {
		if _, statErr := os.Stat(parent); statErr == nil {
			if f.inside(parent) != nil {
				return ErrInvalidPath
			}
			return nil
		}
		if parent == f.root || parent == filepath.Dir(parent) {
			return nil
		}
	}
}

// PruneEmptyDirs tidies up after p was moved away or deleted. If p is still a directory (a folder whose files are
// gone), p and its empty subdirectories are removed; then each parent of p that became empty. Directories beside p are
// never looked into: an empty folder that an editor created next to it stays. Nothing that holds a file is removed, nor
// the root of the driver, nor a symbolic link.
func (f *FS) PruneEmptyDirs(_ context.Context, resourcePath string) error {
	full, cleaned, err := f.full(resourcePath, false)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if cleaned == "/" {
		return nil
	}
	// a symbolic link is not a directory here: it stays
	if info, statErr := os.Lstat(full); statErr == nil && info.IsDir() {
		if f.inside(full) != nil {
			return nil
		}
		removeEmptyTree(full)
	}
	for {
		full, cleaned = filepath.Dir(full), path.Dir(cleaned)
		if cleaned == "/" || cleaned == "." {
			return nil
		}
		info, statErr := os.Lstat(full)
		if statErr != nil || !info.IsDir() ||
			os.Remove(full) != nil { // a link, or the next parent still has content: done
			return nil
		}
	}
}

// MakeDir creates the directory p, and its missing parents. It fails with ErrExists if there is something at p already
// (a file or a directory), and never creates anything that would lie outside the root (a symbolic link in the way).
func (f *FS) MakeDir(_ context.Context, resourcePath string) error {
	full, cleaned, err := f.full(resourcePath, true)
	if err != nil {
		return err
	}
	if cleaned == "/" {
		return ErrInvalidPath
	}
	if _, statErr := os.Lstat(full); statErr == nil {
		return ErrExists
	}
	if err := f.existingParentInside(full); err != nil {
		return err
	}
	return mapErr(os.MkdirAll(full, 0o755))
}

// removeEmptyTree removes dir and its subdirectories bottom-up, as far as they are empty. Symbolic links are not
// followed.
func removeEmptyTree(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() && entry.Type()&fs.ModeSymlink == 0 {
			removeEmptyTree(filepath.Join(dir, entry.Name()))
		}
	}
	_ = os.Remove(dir) // fails (and is ignored) while something is left inside
}

// Delete deletes a file.
func (f *FS) Delete(_ context.Context, resourcePath string) error {
	full, _, err := f.full(resourcePath, false)
	if err != nil {
		return err
	}
	if err := f.inside(full); err != nil {
		return mapErr(err)
	}
	fileInfo, err := os.Stat(full)
	if err != nil {
		return mapErr(err)
	}
	if fileInfo.IsDir() {
		return ErrNotFound
	}
	return mapErr(os.Remove(full))
}
