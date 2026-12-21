package workspace

import (
	"context"
	"io"
	"path"

	"github.com/camus-cms/camus/internal/resource"
)

// prefixed is the part of a storage below a folder: the storage of one workspace in the storage of all of them.
type prefixed struct {
	rw     resource.ReadWriter
	prefix string // "/<name>"
}

func (s prefixed) full(p string) (string, error) {
	cleaned, err := resource.Clean(p)
	if err != nil {
		return "", err
	}
	return path.Join(s.prefix, cleaned), nil
}

func (s prefixed) Get(ctx context.Context, resourcePath string) (*resource.Resource, error) {
	full, err := s.full(resourcePath)
	if err != nil {
		return nil, err
	}
	loaded, err := s.rw.Get(ctx, full)
	if err != nil {
		return nil, err
	}
	loaded.Path = resourcePath
	return loaded, nil
}

func (s prefixed) Exists(ctx context.Context, p string) (bool, error) {
	full, err := s.full(p)
	if err != nil {
		return false, err
	}
	return s.rw.Exists(ctx, full)
}

func (s prefixed) List(ctx context.Context, dir string) ([]resource.Entry, error) {
	full, err := s.full(dir)
	if err != nil {
		return nil, err
	}
	return s.rw.List(ctx, full)
}

func (s prefixed) Put(ctx context.Context, p string, data []byte) error {
	full, err := s.full(p)
	if err != nil {
		return err
	}
	return s.rw.Put(ctx, full, data)
}

func (s prefixed) PutStream(ctx context.Context, p string, r io.Reader, sum string) error {
	full, err := s.full(p)
	if err != nil {
		return err
	}
	return resource.PutStream(ctx, s.rw, full, r, sum)
}

func (s prefixed) Open(ctx context.Context, p string) (*resource.File, error) {
	full, err := s.full(p)
	if err != nil {
		return nil, err
	}
	return resource.Open(ctx, s.rw, full)
}

func (s prefixed) Delete(ctx context.Context, p string) error {
	full, err := s.full(p)
	if err != nil {
		return err
	}
	if err := s.rw.Delete(ctx, full); err != nil {
		return err
	}
	if pruner, ok := s.rw.(resource.DirPruner); ok {
		_ = pruner.PruneEmptyDirs(ctx, path.Dir(full)) // an empty folder left over takes no room worth an error
	}
	return nil
}
