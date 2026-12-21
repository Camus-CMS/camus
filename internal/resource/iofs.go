package resource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"sort"
	"sync"
	"time"
)

// IOFS turns an io/fs.FS (e.g. embed.FS) into a read-only driver.
type IOFS struct {
	fsys fs.FS
	mu   sync.Mutex
	vers map[string]string
	mod  time.Time
}

// NewIOFS serves fsys.
func NewIOFS(fsys fs.FS) *IOFS {
	return &IOFS{fsys: fsys, vers: map[string]string{}, mod: time.Now()}
}

func (d *IOFS) name(resourcePath string) (string, string, error) {
	cp, err := Clean(resourcePath)
	if err != nil {
		return "", "", err
	}
	if cp == "/" {
		return ".", cp, nil
	}
	return cp[1:], cp, nil
}

// Get reads a file.
func (d *IOFS) Get(_ context.Context, resourcePath string) (*Resource, error) {
	name, cp, err := d.name(resourcePath)
	if err != nil {
		return nil, err
	}
	fileInfo, err := fs.Stat(d.fsys, name)
	if err != nil || fileInfo.IsDir() {
		return nil, ErrNotFound
	}
	data, err := fs.ReadFile(d.fsys, name)
	if err != nil {
		return nil, ErrNotFound
	}
	return &Resource{Path: cp, Data: data, Version: d.version(cp, data), ModTime: d.mod}, nil
}

func (d *IOFS) version(cp string, data []byte) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if v, ok := d.vers[cp]; ok {
		return v
	}
	checksum := sha256.Sum256(data)
	value := hex.EncodeToString(checksum[:8])
	d.vers[cp] = value
	return value
}

// Version returns a hash of the content of a file.
func (d *IOFS) Version(ctx context.Context, resourcePath string) (string, error) {
	r, err := d.Get(ctx, resourcePath)
	if err != nil {
		return "", err
	}
	return r.Version, nil
}

// Exists reports whether a file exists.
func (d *IOFS) Exists(_ context.Context, resourcePath string) (bool, error) {
	n, _, err := d.name(resourcePath)
	if err != nil {
		return false, err
	}
	fileInfo, err := fs.Stat(d.fsys, n)
	return err == nil && !fileInfo.IsDir(), nil
}

// List lists a directory.
func (d *IOFS) List(_ context.Context, dir string) ([]Entry, error) {
	n, _, err := d.name(dir)
	if err != nil {
		return nil, err
	}
	des, err := fs.ReadDir(d.fsys, n)
	if errors.Is(err, fs.ErrNotExist) || err != nil {
		return nil, ErrNotFound
	}
	out := make([]Entry, 0, len(des))
	for _, de := range des {
		out = append(out, Entry{Name: de.Name(), IsDir: de.IsDir()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
