// Package resource defines the driver abstraction ("virtual file system")
// and a mount table (VFS) through which several drivers are mounted into a common
// path space.
package resource

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path"
	"strings"
	"time"
)

// Errors of the drivers.
var (
	ErrNotFound    = errors.New("resource not found")
	ErrReadOnly    = errors.New("resource driver is read-only")
	ErrInvalidPath = errors.New("invalid resource path")
	ErrExists      = errors.New("resource already exists")
	// ErrChanged is what a write answers that found the file changed beside the server since it last looked (in a
	// bucket, see objectstore.Tree): it does not overwrite it, and the next attempt knows the file as it is.
	ErrChanged = errors.New("the file was changed elsewhere meanwhile; try again to overwrite it")
	// ErrNoEmptyFolders is what MakeDir answers when the storage has no directories of its own (a folder exists there
	// only while it holds a file).
	ErrNoEmptyFolders = errors.New("this storage has no empty folders: a folder comes into being with its first page")
)

// Resource is a file in the virtual file system (usually a YAML model).
type Resource struct {
	Path    string // absolute, cleaned virtual path
	Data    []byte
	Version string // content/modification stamp of the driver (may be empty)
	ModTime time.Time
}

// Entry is a directory entry.
type Entry struct {
	Name  string
	IsDir bool
}

// Driver is read access to a resource store.
// Paths are always absolute ("/a/b.yaml"); Exists means "the file exists".
type Driver interface {
	Get(ctx context.Context, p string) (*Resource, error)
	Exists(ctx context.Context, p string) (bool, error)
	List(ctx context.Context, dir string) ([]Entry, error)
}

// Writer is optional write access (the editorial system).
type Writer interface {
	Put(ctx context.Context, p string, data []byte) error
	Delete(ctx context.Context, p string) error
}

// StreamWriter is optional write access for large files (an upload, a video): the content comes from r instead of a
// byte slice held in memory. sum is the SHA-256 of the content (hex), known beforehand: whoever records the change (the
// journal) records it before the write. Writers without it get the content read into memory (see PutStream).
type StreamWriter interface {
	PutStream(ctx context.Context, p string, r io.Reader, sum string) error
}

// PutStream writes content to resourcePath through writer: as a stream where it can (StreamWriter), else read into
// memory.
func PutStream(
	ctx context.Context,
	writer Writer,
	resourcePath string,
	content io.Reader,
	sum string,
) error {
	if sw, ok := writer.(StreamWriter); ok {
		return sw.PutStream(ctx, resourcePath, content, sum)
	}
	data, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	return writer.Put(ctx, resourcePath, data)
}

// ReadWriter kombiniert beides.
type ReadWriter interface {
	Driver
	Writer
}

// Revisioned is implemented by drivers whose content is immutably tied to
// a revision (e.g. a release). Only then may rendered output
// be cached: the revision is part of the cache key, invalidation is not needed.
type Revisioned interface {
	Revision() string
}

// LinkParams is implemented by drivers whose output only works with certain
// query parameters (audit: "release=<id>"). All
// generated internal links append these parameters so that, when clicking,
// stays in the same state.
type LinkParams interface {
	LinkQuery() string
}

// Versioned returns a cheap version of a file without reading its content
// (e.g. a content hash). With it, cache-busting URLs and
// bedingte Requests (304) bedienen.
type Versioned interface {
	Version(ctx context.Context, p string) (string, error)
}

// ContentHasher is implemented by drivers that know the SHA-256 (hex) of some of their files without reading them (a
// workspace: its own files are recorded with their hash, the others are a release's). known is false for a file it
// cannot tell: the caller hashes it itself.
type ContentHasher interface {
	ContentHash(ctx context.Context, p string) (hash string, known bool, err error)
}

// Runner is implemented by drivers that keep something up to date in the background, as long as a server uses them: a
// tree in a bucket writes the list of its hashes (see objectstore.Tree.Run). Run returns when ctx ends.
type Runner interface {
	Run(ctx context.Context)
}

// Looker is implemented by drivers that look at their storage anew when requests come, not by a timer, so that what
// was written beside the server shows: a tree in a bucket lists it (see objectstore.Tree.LookIfDue).
type Looker interface {
	LookIfDue()
}

// DirVersioned returns a version for a whole directory (for releases:
// the hash of the tree). Same version = same content, also across release
// switches; this is how parsed themes can be reused.
type DirVersioned interface {
	DirVersion(ctx context.Context, dir string) (string, error)
}

// File is an opened file for streaming (range requests without a full read).
type File struct {
	io.ReadSeeker
	Size    int64
	ModTime time.Time
	Version string
	Closer  io.Closer
}

// Close closes the file.
func (f *File) Close() error {
	if f.Closer != nil {
		return f.Closer.Close()
	}
	return nil
}

// Opener is implemented by drivers that can deliver files without a full read.
type Opener interface {
	Open(ctx context.Context, p string) (*File, error)
}

// Open opens a file for streaming; drivers without an Opener are served through Get.
func Open(ctx context.Context, driver Driver, resourcePath string) (*File, error) {
	if o, ok := driver.(Opener); ok {
		return o.Open(ctx, resourcePath)
	}
	loaded, err := driver.Get(ctx, resourcePath)
	if err != nil {
		return nil, err
	}
	return &File{
		ReadSeeker: bytes.NewReader(loaded.Data),
		Size:       int64(len(loaded.Data)),
		ModTime:    loaded.ModTime,
		Version:    loaded.Version,
	}, nil
}

// Stat is cheap file metadata (without reading the content).
type Stat struct {
	Size    int64
	ModTime time.Time
	Version string
}

// DirPruner is implemented by drivers that keep files in real directories (the file system driver). After a file or a
// folder was moved away or deleted, PruneEmptyDirs(p) removes what is left of p (empty directories) and every parent
// that became empty, but nothing beside that path and never the driver's root. Drivers without real directories
// (memory, SQL) do not implement it.
type DirPruner interface {
	PruneEmptyDirs(ctx context.Context, p string) error
}

// DirMaker is implemented by drivers that keep files in real directories (the file system driver): MakeDir creates an
// empty directory (and the missing parents). Drivers without real directories (memory, SQL) do not implement it: there
// a folder only exists while it holds a file.
type DirMaker interface {
	MakeDir(ctx context.Context, p string) error
}

// Stater is implemented by drivers that can deliver metadata without reading.
type Stater interface {
	Stat(ctx context.Context, p string) (*Stat, error)
}

// StatOf returns metadata; drivers without a Stater are served through Open.
func StatOf(ctx context.Context, driver Driver, resourcePath string) (*Stat, error) {
	if s, ok := driver.(Stater); ok {
		return s.Stat(ctx, resourcePath)
	}
	f, err := Open(ctx, driver, resourcePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return &Stat{Size: f.Size, ModTime: f.ModTime, Version: f.Version}, nil
}

// Clean normalizes a path to absolute form. Since it is always cleaned starting from "/",
// path traversal ("../") is not possible.
func Clean(resourcePath string) (string, error) {
	if strings.ContainsRune(resourcePath, 0) {
		return "", ErrInvalidPath
	}
	return path.Clean("/" + resourcePath), nil
}

// FlushDir writes a directory's names through to the disk, so that a file that just took its name there survives a
// crash. Best effort: not every system can do it (Windows cannot open a directory for that), and the content of the
// file is already safe.
func FlushDir(dir string) {
	if handle, err := os.Open(dir); err == nil {
		_ = Flush(handle)
		handle.Close()
	}
}

// WalkFiles calls fn for every file below dir (recursively).
func WalkFiles(ctx context.Context, driver Driver, dir string, fn func(resourcePath string) error) error {
	entries, err := driver.List(ctx, dir)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		childPath := path.Join(dir, e.Name)
		if e.IsDir {
			if err := WalkFiles(ctx, driver, childPath, fn); err != nil {
				return err
			}
			continue
		}
		if err := fn(childPath); err != nil {
			return err
		}
	}
	return nil
}
