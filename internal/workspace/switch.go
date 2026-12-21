package workspace

import (
	"context"
	"fmt"
	"io"
	"path"

	"github.com/camus-cms/camus/internal/resource"
)

// Switch is what the editorial server reads and writes through: the working tree (Default), or for a request inside a
// workspace (see Manager.Enter) that workspace, through the same checks (Raw: through those that write a consistent
// whole only, see admin.API.Raw). Every call of a driver carries the context of its request, so the handlers of the API
// stay as they are.
//
// Hides keeps paths out of sight of a request: a site whoever makes it may not see, or a hidden part of a site they do
// not see (see site.Registry.Hides). What it hides is not there for the request: it cannot be read, written or
// deleted, and lists leave it out. nil hides nothing. Unseen says which of them lie in such a part: there something
// may be, in a folder the request sees, so that writing it finds its name not free (ErrNotFree) instead of not there.
// Bars keeps paths a request sees from being written, and says why: outside the sites of an API token limited to them
// (authz.ErrOutsideSites), or in a part of a site whose people keep whoever makes it out (authz.ErrPartPeople; see
// site.Registry.Bars). nil bars nothing.
type Switch struct {
	Default resource.ReadWriter
	Raw     bool
	Hides   func(ctx context.Context, p string) bool
	Unseen  func(ctx context.Context, p string) bool
	Bars    func(ctx context.Context, p string) error
}

// ErrNotFree refuses a write to a path in a hidden part of a site that whoever writes does not see (see Switch.Unseen).
var ErrNotFree = fmt.Errorf("%w: the name is not free", resource.ErrExists)

func (s *Switch) hides(ctx context.Context, p string) bool { return s.Hides != nil && s.Hides(ctx, p) }

// writes says why a request may not write a path: it does not see it (where something it does not see is there, its
// name is not free), or it is barred from it; nil where it may.
func (s *Switch) writes(ctx context.Context, resourcePath string) error {
	switch {
	case s.Unseen != nil && s.Unseen(ctx, resourcePath):
		return fmt.Errorf("%w: %s", ErrNotFree, path.Base(resourcePath))
	case s.hides(ctx, resourcePath):
		return resource.ErrNotFound
	case s.Bars != nil:
		if err := s.Bars(ctx, resourcePath); err != nil {
			return fmt.Errorf("%w: %s", err, resourcePath)
		}
	}
	return nil
}

func (s *Switch) of(ctx context.Context) resource.ReadWriter {
	if e, ok := ctx.Value(enteredKey{}).(*entered); ok {
		if s.Raw {
			return e.raw
		}
		return e.guarded
	}
	return s.Default
}

// Get reads a file.
func (s *Switch) Get(ctx context.Context, p string) (*resource.Resource, error) {
	if s.hides(ctx, p) {
		return nil, resource.ErrNotFound
	}
	return s.of(ctx).Get(ctx, p)
}

// Exists reports whether a file exists.
func (s *Switch) Exists(ctx context.Context, p string) (bool, error) {
	if s.hides(ctx, p) {
		return false, nil
	}
	return s.of(ctx).Exists(ctx, p)
}

// List lists a directory, without what it hides.
func (s *Switch) List(ctx context.Context, dir string) ([]resource.Entry, error) {
	if s.hides(ctx, dir) {
		return nil, resource.ErrNotFound
	}
	entries, err := s.of(ctx).List(ctx, dir)
	if err != nil || s.Hides == nil {
		return entries, err
	}
	out := entries[:0:0]
	for _, entry := range entries {
		if !s.hides(ctx, path.Join(dir, entry.Name)) {
			out = append(out, entry)
		}
	}
	return out, nil
}

// Put writes a file.
func (s *Switch) Put(ctx context.Context, p string, data []byte) error {
	if err := s.writes(ctx, p); err != nil {
		return err
	}
	return s.of(ctx).Put(ctx, p, data)
}

// PutStream writes a large file as a stream.
func (s *Switch) PutStream(ctx context.Context, p string, r io.Reader, sum string) error {
	if err := s.writes(ctx, p); err != nil {
		return err
	}
	return resource.PutStream(ctx, s.of(ctx), p, r, sum)
}

// Delete deletes a file; what the request does not see is not there for it.
func (s *Switch) Delete(ctx context.Context, resourcePath string) error {
	if s.hides(ctx, resourcePath) {
		return resource.ErrNotFound
	}
	if err := s.writes(ctx, resourcePath); err != nil {
		return err
	}
	return s.of(ctx).Delete(ctx, resourcePath)
}

// Open opens a file for streaming.
func (s *Switch) Open(ctx context.Context, p string) (*resource.File, error) {
	if s.hides(ctx, p) {
		return nil, resource.ErrNotFound
	}
	return resource.Open(ctx, s.of(ctx), p)
}

// Stat returns size, time and version of a file.
func (s *Switch) Stat(ctx context.Context, p string) (*resource.Stat, error) {
	if s.hides(ctx, p) {
		return nil, resource.ErrNotFound
	}
	return resource.StatOf(ctx, s.of(ctx), p)
}

// PruneEmptyDirs removes the empty directories left at a path, where the store has real ones (see resource.DirPruner).
func (s *Switch) PruneEmptyDirs(ctx context.Context, p string) error {
	if s.writes(ctx, p) != nil {
		return nil
	}
	if pruner, ok := s.of(ctx).(resource.DirPruner); ok {
		return pruner.PruneEmptyDirs(ctx, p)
	}
	return nil
}

// MakeDir creates an empty directory, where the store has real ones (see resource.DirMaker).
func (s *Switch) MakeDir(ctx context.Context, p string) error {
	if err := s.writes(ctx, p); err != nil {
		return err
	}
	if maker, ok := s.of(ctx).(resource.DirMaker); ok {
		return maker.MakeDir(ctx, p)
	}
	return resource.ErrNoEmptyFolders
}

// ContentHash returns the hash of a file of a workspace without reading it (see View.ContentHash); the working tree
// tells it where its store knows it (a tree in a bucket), and leaves it to the hash cache otherwise.
func (s *Switch) ContentHash(ctx context.Context, resourcePath string) (string, bool, error) {
	if s.hides(ctx, resourcePath) {
		return "", false, resource.ErrNotFound
	}
	if view := ViewFrom(ctx); view != nil {
		return view.ContentHash(ctx, resourcePath)
	}
	if hasher, ok := s.Default.(resource.ContentHasher); ok {
		return hasher.ContentHash(ctx, resourcePath)
	}
	return "", false, nil
}
