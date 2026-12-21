package resource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"sync"
	"time"
)

// Mem is an in-memory driver (tests, publish snapshots, prototyping).
type Mem struct {
	mu    sync.RWMutex
	files map[string][]byte
	mod   map[string]time.Time
}

// NewMem creates a driver in memory with the files (path → content).
func NewMem(files map[string][]byte) *Mem {
	mem := &Mem{files: map[string][]byte{}, mod: map[string]time.Time{}}
	for resourcePath, d := range files {
		cp, _ := Clean(resourcePath)
		mem.files[cp] = d
		mem.mod[cp] = time.Now()
	}
	return mem
}

// Get reads a file.
func (m *Mem) Get(_ context.Context, resourcePath string) (*Resource, error) {
	resourcePath, err := Clean(resourcePath)
	if err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	data, ok := m.files[resourcePath]
	if !ok {
		return nil, ErrNotFound
	}
	checksum := sha256.Sum256(data)
	return &Resource{
		Path:    resourcePath,
		Data:    append([]byte(nil), data...),
		Version: hex.EncodeToString(checksum[:8]),
		ModTime: m.mod[resourcePath],
	}, nil
}

// Stat returns size and time of a file.
func (m *Mem) Stat(_ context.Context, resourcePath string) (*Stat, error) {
	resourcePath, err := Clean(resourcePath)
	if err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	d, ok := m.files[resourcePath]
	if !ok {
		return nil, ErrNotFound
	}
	checksum := sha256.Sum256(d)
	return &Stat{Size: int64(len(d)), ModTime: m.mod[resourcePath], Version: hex.EncodeToString(checksum[:8])}, nil
}

// Exists reports whether a file exists.
func (m *Mem) Exists(_ context.Context, resourcePath string) (bool, error) {
	resourcePath, err := Clean(resourcePath)
	if err != nil {
		return false, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.files[resourcePath]
	return ok, nil
}

// List lists a directory.
func (m *Mem) List(_ context.Context, dir string) ([]Entry, error) {
	dir, err := Clean(dir)
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimSuffix(dir, "/") + "/"
	m.mu.RLock()
	defer m.mu.RUnlock()
	seen := map[string]Entry{}
	for resourcePath := range m.files {
		if !strings.HasPrefix(resourcePath, prefix) {
			continue
		}
		rest := resourcePath[len(prefix):]
		name, _, nested := strings.Cut(rest, "/")
		seen[name] = Entry{Name: name, IsDir: nested}
	}
	if len(seen) == 0 && dir != "/" {
		return nil, ErrNotFound
	}
	out := make([]Entry, 0, len(seen))
	for _, e := range seen {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Put writes a file.
func (m *Mem) Put(_ context.Context, resourcePath string, data []byte) error {
	resourcePath, err := Clean(resourcePath)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[resourcePath] = append([]byte(nil), data...)
	m.mod[resourcePath] = time.Now()
	return nil
}

// Delete deletes a file.
func (m *Mem) Delete(_ context.Context, resourcePath string) error {
	resourcePath, err := Clean(resourcePath)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.files[resourcePath]; !ok {
		return ErrNotFound
	}
	delete(m.files, resourcePath)
	delete(m.mod, resourcePath)
	return nil
}
