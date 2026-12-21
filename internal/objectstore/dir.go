package objectstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DirPerm says who besides its owner may read what a Dir writes.
type DirPerm int

// The permissions of a Dir.
const (
	// Private: the owner only (folders 0700, files 0600): the accounts of the visitors and their key.
	Private DirPerm = iota
	// Group: the group may read (0750, 0640): the statistics of the search, which another server reads.
	Group
)

// Dir keeps the objects as files below a directory (see Bucket). The directory is made by the first write, so a server
// that only reads (the editorial server reading the statistics) needs no right to write it.
type Dir struct {
	path              string
	dirMode, fileMode os.FileMode
}

// NewDir keeps the objects below path.
func NewDir(path string, perm DirPerm) (*Dir, error) {
	if path == "" {
		return nil, errors.New("no directory")
	}
	dir := &Dir{path: path, dirMode: 0o700, fileMode: 0o600}
	if perm == Group {
		dir.dirMode, dir.fileMode = 0o750, 0o640
	}
	return dir, nil
}

// Path is the directory.
func (d *Dir) Path() string { return d.path }

func (d *Dir) file(key string) (string, error) {
	if err := checkKey(key); err != nil {
		return "", err
	}
	return filepath.Join(d.path, filepath.FromSlash(key)), nil
}

// versionOf is the version of the content of a file: a hash, since the time of a change may not tell two writes in
// the same moment apart.
func versionOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

// Get reads the file of the key.
func (d *Dir) Get(_ context.Context, key string) (*Object, error) {
	name, err := d.file(key)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, ErrNotFound
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	return &Object{Data: data, Version: versionOf(data), ModTime: info.ModTime()}, nil
}

// temp writes data to a new temporary file beside name (a hidden one, which List leaves out) and returns its name.
func (d *Dir) temp(name string, data []byte) (string, error) {
	if err := os.MkdirAll(filepath.Dir(name), d.dirMode); err != nil {
		return "", err
	}
	temp, err := os.CreateTemp(filepath.Dir(name), "."+filepath.Base(name)+".*")
	if err != nil {
		return "", err
	}
	_, err = temp.Write(data)
	if err == nil {
		err = temp.Chmod(d.fileMode)
	}
	if err == nil {
		err = temp.Sync() // on the disk before it takes the place of the file: a crash leaves the old one or this
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(temp.Name())
		return "", err
	}
	return temp.Name(), nil
}

// Put replaces the file whole: a reader sees the old content or the new one, never half of one.
func (d *Dir) Put(_ context.Context, key string, data []byte) error {
	name, err := d.file(key)
	if err != nil {
		return err
	}
	temp, err := d.temp(name, data)
	if err != nil {
		return err
	}
	if err := os.Rename(temp, name); err != nil {
		os.Remove(temp)
		return err
	}
	return nil
}

// Create makes the file through a hard link of a temporary one: the link fails where the file is, and a reader never
// sees it half written.
func (d *Dir) Create(_ context.Context, key string, data []byte) error {
	name, err := d.file(key)
	if err != nil {
		return err
	}
	temp, err := d.temp(name, data)
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	if err := os.Link(temp, name); errors.Is(err, fs.ErrExist) {
		return ErrExists
	} else if err != nil {
		return err
	}
	return nil
}

// Replace writes the file if its content is still that of version. It is not atomic by itself: the caller holds the
// lock of the key (see Bucket).
func (d *Dir) Replace(ctx context.Context, key string, data []byte, version string) error {
	current, err := d.Get(ctx, key)
	if errors.Is(err, ErrNotFound) {
		return ErrChanged
	}
	if err != nil {
		return err
	}
	if current.Version != version {
		return ErrChanged
	}
	return d.Put(ctx, key, data)
}

// Delete removes the file.
func (d *Dir) Delete(_ context.Context, key string) error {
	name, err := d.file(key)
	if err != nil {
		return err
	}
	if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// DeleteAll removes the directory dir with everything in it.
func (d *Dir) DeleteAll(_ context.Context, dir string) error {
	name, err := d.file(dir)
	if err != nil {
		return err
	}
	return os.RemoveAll(name)
}

// List reads the directory dir, without the hidden files (the temporary ones of Put and Create).
func (d *Dir) List(_ context.Context, dir string) ([]Entry, error) {
	if err := checkDir(dir); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(d.path, filepath.FromSlash(dir)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) { // removed meanwhile
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, Entry{Name: entry.Name(), Dir: entry.IsDir(), Size: info.Size(), ModTime: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Lock takes a lock file beside the file of the key (<name>.lock), made exclusively.
func (d *Dir) Lock(ctx context.Context, key string) (func(), error) {
	name, err := d.file(key)
	if err != nil {
		return nil, err
	}
	lockFile := name + ".lock"
	if err := os.MkdirAll(filepath.Dir(lockFile), d.dirMode); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(lockWait)
	for {
		out, err := os.OpenFile(lockFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, d.fileMode)
		if err == nil {
			out.Close()
			return func() { os.Remove(lockFile) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if stat, statErr := os.Stat(lockFile); statErr == nil && time.Since(stat.ModTime()) > StaleLock {
			os.Remove(lockFile)
			continue
		}
		if time.Now().After(deadline) {
			return nil, ErrLocked
		}
		if err := sleep(ctx, 20*time.Millisecond); err != nil {
			return nil, err
		}
	}
}

// sleep waits d, or until ctx ends.
func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
