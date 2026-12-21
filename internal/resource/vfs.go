package resource

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

type mount struct {
	prefix string
	drv    Driver
}

// VFS attaches drivers to mount points; the longest matching prefix wins.
// Example: "/" -> FS driver, "/sites/shop" -> DB driver.
type VFS struct {
	mounts []mount
}

// NewVFS creates a virtual file system without mounts.
func NewVFS() *VFS { return &VFS{} }

// Mount attaches driver at prefix; a prefix can be used once.
func (v *VFS) Mount(prefix string, driver Driver) error {
	prefix, err := Clean(prefix)
	if err != nil {
		return err
	}
	for _, mountPoint := range v.mounts {
		if mountPoint.prefix == prefix {
			return fmt.Errorf("mount point %q already in use", prefix)
		}
	}
	v.mounts = append(v.mounts, mount{prefix: prefix, drv: driver})
	sort.Slice(v.mounts, func(i, j int) bool { return len(v.mounts[i].prefix) > len(v.mounts[j].prefix) })
	return nil
}

func (v *VFS) resolve(resourcePath string) (mount, string, string, error) {
	resourcePath, err := Clean(resourcePath)
	if err != nil {
		return mount{}, "", "", err
	}
	for _, mountPoint := range v.mounts {
		switch {
		case mountPoint.prefix == "/":
			return mountPoint, resourcePath, resourcePath, nil
		case resourcePath == mountPoint.prefix:
			return mountPoint, "/", resourcePath, nil
		case strings.HasPrefix(resourcePath, mountPoint.prefix+"/"):
			return mountPoint, resourcePath[len(mountPoint.prefix):], resourcePath, nil
		}
	}
	return mount{}, "", resourcePath, ErrNotFound
}

// Get reads a file from the driver of its mount.
func (v *VFS) Get(ctx context.Context, resourcePath string) (*Resource, error) {
	mountPoint, inner, outer, err := v.resolve(resourcePath)
	if err != nil {
		return nil, err
	}
	r, err := mountPoint.drv.Get(ctx, inner)
	if err != nil {
		return nil, err
	}
	r.Path = outer
	return r, nil
}

// Open opens a file for streaming.
func (v *VFS) Open(ctx context.Context, resourcePath string) (*File, error) {
	mountPoint, inner, _, err := v.resolve(resourcePath)
	if err != nil {
		return nil, err
	}
	return Open(ctx, mountPoint.drv, inner)
}

// Stat returns size and time of a file.
func (v *VFS) Stat(ctx context.Context, resourcePath string) (*Stat, error) {
	mountPoint, inner, _, err := v.resolve(resourcePath)
	if err != nil {
		return nil, err
	}
	return StatOf(ctx, mountPoint.drv, inner)
}

// Exists reports whether a file exists.
func (v *VFS) Exists(ctx context.Context, resourcePath string) (bool, error) {
	mountPoint, inner, _, err := v.resolve(resourcePath)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return mountPoint.drv.Exists(ctx, inner)
}

// List lists a directory, with the mount points below it as directories.
func (v *VFS) List(ctx context.Context, dir string) ([]Entry, error) {
	dir, err := Clean(dir)
	if err != nil {
		return nil, err
	}
	seen := map[string]Entry{}
	found := false
	if mountPoint, inner, _, err := v.resolve(dir); err == nil {
		entries, err := mountPoint.drv.List(ctx, inner)
		switch {
		case err == nil:
			found = true
			for _, e := range entries {
				seen[e.Name] = e
			}
		case !errors.Is(err, ErrNotFound):
			return nil, err
		}
	}
	// Mount points below dir appear as synthetic directories.
	base := strings.TrimSuffix(dir, "/")
	for _, m := range v.mounts {
		if m.prefix == "/" || !strings.HasPrefix(m.prefix, base+"/") {
			continue
		}
		name := strings.SplitN(m.prefix[len(base)+1:], "/", 2)[0]
		if _, ok := seen[name]; !ok {
			seen[name] = Entry{Name: name, IsDir: true}
		}
	}
	if !found && len(seen) == 0 {
		return nil, ErrNotFound
	}
	out := make([]Entry, 0, len(seen))
	for _, e := range seen {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Put writes a file through the driver of its mount.
func (v *VFS) Put(ctx context.Context, resourcePath string, data []byte) error {
	mountPoint, inner, _, err := v.resolve(resourcePath)
	if err != nil {
		return err
	}
	w, ok := mountPoint.drv.(Writer)
	if !ok {
		return ErrReadOnly
	}
	return w.Put(ctx, inner, data)
}

// PutStream writes a large file through the driver of its mount, as a stream where it can (see StreamWriter).
func (v *VFS) PutStream(ctx context.Context, resourcePath string, content io.Reader, sum string) error {
	mountPoint, inner, _, err := v.resolve(resourcePath)
	if err != nil {
		return err
	}
	w, ok := mountPoint.drv.(Writer)
	if !ok {
		return ErrReadOnly
	}
	return PutStream(ctx, w, inner, content, sum)
}

// Delete deletes a file through the driver of its mount.
func (v *VFS) Delete(ctx context.Context, resourcePath string) error {
	mountPoint, inner, _, err := v.resolve(resourcePath)
	if err != nil {
		return err
	}
	w, ok := mountPoint.drv.(Writer)
	if !ok {
		return ErrReadOnly
	}
	return w.Delete(ctx, inner)
}

// PruneEmptyDirs forwards to the mounted driver, if that driver has real directories (see DirPruner).
func (v *VFS) PruneEmptyDirs(ctx context.Context, resourcePath string) error {
	mount, innerPath, _, err := v.resolve(resourcePath)
	if err != nil {
		return err
	}
	if pruner, ok := mount.drv.(DirPruner); ok {
		return pruner.PruneEmptyDirs(ctx, innerPath)
	}
	return nil
}

// MakeDir forwards to the mounted driver, if that driver has real directories (see DirMaker); otherwise it says so.
func (v *VFS) MakeDir(ctx context.Context, resourcePath string) error {
	mount, innerPath, _, err := v.resolve(resourcePath)
	if err != nil {
		return err
	}
	if maker, ok := mount.drv.(DirMaker); ok {
		return maker.MakeDir(ctx, innerPath)
	}
	return ErrNoEmptyFolders
}

// ContentHash forwards to the driver of the mount, where it knows the SHA-256 of its files (see ContentHasher, a tree
// in a bucket); otherwise the caller hashes the file itself.
func (v *VFS) ContentHash(ctx context.Context, resourcePath string) (string, bool, error) {
	mount, innerPath, _, err := v.resolve(resourcePath)
	if err != nil {
		return "", false, err
	}
	if hasher, ok := mount.drv.(ContentHasher); ok {
		return hasher.ContentHash(ctx, innerPath)
	}
	return "", false, nil
}

// Run runs the work in the background of every driver mounted that has some (see Runner), each on its own, until ctx
// ends.
func (v *VFS) Run(ctx context.Context) {
	for _, mountPoint := range v.mounts {
		if runner, ok := mountPoint.drv.(Runner); ok {
			go runner.Run(ctx)
		}
	}
}

// LookIfDue makes every driver mounted that looks at its storage when requests come do so where it is due (see
// Looker). The editorial server calls it for the requests of the editors.
func (v *VFS) LookIfDue() {
	for _, mountPoint := range v.mounts {
		if looker, ok := mountPoint.drv.(Looker); ok {
			looker.LookIfDue()
		}
	}
}

// Revision is only set if all mounts are revisioned.
func (v *VFS) Revision() string {
	var parts []string
	for _, mountPoint := range v.mounts {
		r, ok := mountPoint.drv.(Revisioned)
		if !ok || r.Revision() == "" {
			return ""
		}
		parts = append(parts, r.Revision())
	}
	return strings.Join(parts, ",")
}
