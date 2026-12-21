package objectstore

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/camus-cms/camus/internal/resource"
)

// Files is a bucket as a storage of files for the editorial server (the drivers s3 and azblob of a storage such as the
// workspaces, see resource.ReadWriter): the file /a/b.yaml is the object a/b.yaml below the prefix. A folder exists
// only while it holds a file, as in a database. Large files go up in parts and are read in ranges.
//
// It keeps none of the guarantees of the stores of the live servers (Create, Replace, Lock): only the editorial
// server writes it, and only one of them at a time (see config.Editorial.Leader).
type Files struct{ bucket Remote }

// NewFiles makes bucket a storage of files.
func NewFiles(bucket Remote) *Files { return &Files{bucket: bucket} }

func (f *Files) String() string { return f.bucket.String() }

// key is the key of the file at resourcePath.
func key(resourcePath string) (string, error) {
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return "", err
	}
	if cleaned == "/" {
		return "", resource.ErrInvalidPath
	}
	return strings.TrimPrefix(cleaned, "/"), nil
}

// found turns the ErrNotFound of the bucket into the one of package resource.
func found(err error) error {
	if errors.Is(err, ErrNotFound) {
		return resource.ErrNotFound
	}
	return err
}

// Get reads a file.
func (f *Files) Get(ctx context.Context, resourcePath string) (*resource.Resource, error) {
	k, err := key(resourcePath)
	if err != nil {
		return nil, err
	}
	object, err := f.bucket.Get(ctx, k)
	if err != nil {
		return nil, found(err)
	}
	return &resource.Resource{
		Path: "/" + k, Data: object.Data, Version: object.Version, ModTime: object.ModTime,
	}, nil
}

// Exists says whether the file exists.
func (f *Files) Exists(ctx context.Context, resourcePath string) (bool, error) {
	k, err := key(resourcePath)
	if err != nil {
		return false, err
	}
	_, err = f.bucket.Head(ctx, k)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// Stat tells size, time and version of a file without reading it.
func (f *Files) Stat(ctx context.Context, resourcePath string) (*resource.Stat, error) {
	k, err := key(resourcePath)
	if err != nil {
		return nil, err
	}
	info, err := f.bucket.Head(ctx, k)
	if err != nil {
		return nil, found(err)
	}
	return &resource.Stat{Size: info.Size, ModTime: info.ModTime, Version: info.Version}, nil
}

// List lists a folder; one that holds no file is not there (resource.ErrNotFound), except the top.
func (f *Files) List(ctx context.Context, dir string) ([]resource.Entry, error) {
	cleaned, err := resource.Clean(dir)
	if err != nil {
		return nil, err
	}
	entries, err := f.bucket.List(ctx, strings.TrimPrefix(cleaned, "/"))
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 && cleaned != "/" {
		return nil, resource.ErrNotFound
	}
	out := make([]resource.Entry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, resource.Entry{Name: entry.Name, IsDir: entry.Dir})
	}
	return out, nil
}

// Put writes a file.
func (f *Files) Put(ctx context.Context, resourcePath string, data []byte) error {
	k, err := key(resourcePath)
	if err != nil {
		return err
	}
	return f.bucket.Put(ctx, k, data)
}

// PutStream writes a large file from content without holding it in memory: through a temporary file, from which it
// goes up in parts (see Remote.Write).
func (f *Files) PutStream(ctx context.Context, resourcePath string, content io.Reader, _ string) error {
	k, err := key(resourcePath)
	if err != nil {
		return err
	}
	spool, err := os.CreateTemp("", "camus-upload-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = spool.Close()
		_ = os.Remove(spool.Name())
	}()
	size, err := io.Copy(spool, content)
	if err != nil {
		return err
	}
	_, err = f.bucket.Write(ctx, k, spool, size, Always)
	return err
}

// Open opens a file for reading in ranges.
func (f *Files) Open(ctx context.Context, resourcePath string) (*resource.File, error) {
	k, err := key(resourcePath)
	if err != nil {
		return nil, err
	}
	reader, err := f.bucket.Open(ctx, k)
	if err != nil {
		return nil, found(err)
	}
	return &resource.File{
		ReadSeeker: reader, Size: reader.Size(), ModTime: reader.ModTime(), Version: reader.Version(), Closer: reader,
	}, nil
}

// Delete deletes a file (resource.ErrNotFound: there is none).
func (f *Files) Delete(ctx context.Context, resourcePath string) error {
	k, err := key(resourcePath)
	if err != nil {
		return err
	}
	if _, err := f.bucket.Head(ctx, k); err != nil {
		return found(err)
	}
	return f.bucket.Delete(ctx, k)
}
