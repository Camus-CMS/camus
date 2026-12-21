package catalog

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/semver"
	"github.com/camus-cms/camus/internal/theme"
)

// packTime is the time every file of a packed ZIP carries, so that the same files make the same bytes.
var packTime = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

// FileName is the name of the ZIP of a version of a package: <name>-<version>.zip.
func FileName(name, version string) string { return name + "-" + version + ".zip" }

// Pack reads the package that lies at the root of fsys (a directory with extension.yaml, theme.yaml or language.yaml),
// named name,
// checks it as an upload checks it, and makes its ZIP: its files sorted, each with the same time and mode, so that the
// same files make the same bytes. Hidden files (".git", ".DS_Store") stay out; a symlink, a package.yaml, a version
// that is not semantic, or a package beyond theme.DefaultZipLimits is refused.
func Pack(ctx context.Context, fsys fs.FS, name string) (*theme.Package, []byte, error) {
	files, err := readDir(fsys, theme.DefaultZipLimits)
	if err != nil {
		return nil, nil, err
	}
	var kind theme.Kind
	for _, k := range theme.Kinds {
		if _, ok := files[k.Manifest()]; ok {
			if kind != "" {
				return nil, nil, fmt.Errorf("%w: a package has one of extension.yaml, theme.yaml and language.yaml",
					theme.ErrInvalid)
			}
			kind = k
		}
	}
	if kind == "" {
		return nil, nil, fmt.Errorf("%w: extension.yaml, theme.yaml or language.yaml is missing", theme.ErrInvalid)
	}
	if _, ok := files[theme.PackageFile]; ok {
		return nil, nil, fmt.Errorf("%w: %s is written by Camus when it installs a package; remove it",
			theme.ErrInvalid, theme.PackageFile)
	}
	pkg, err := load(ctx, kind, name, files)
	if err != nil {
		return nil, nil, err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, relativePath := range theme.SortedPaths(files) {
		header := &zip.FileHeader{Name: relativePath, Method: zip.Deflate, Modified: packTime}
		header.SetMode(0o644)
		w, err := zw.CreateHeader(header)
		if err != nil {
			return nil, nil, err
		}
		if _, err := w.Write(files[relativePath]); err != nil {
			return nil, nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, nil, err
	}
	// What an upload or an installation takes is what counts: the ZIP must read back as the same package.
	_, again, err := theme.ReadZip(buf.Bytes(), theme.DefaultZipLimits, kind)
	switch {
	case err != nil:
		return nil, nil, fmt.Errorf("the ZIP does not read back as the package: %w", err)
	case len(again) != len(files):
		return nil, nil, fmt.Errorf("the ZIP does not read back as the package: %d files of %d", len(again), len(files))
	}
	return pkg, buf.Bytes(), nil
}

// readDir reads the files of fsys within the limits, without the hidden ones.
func readDir(fsys fs.FS, lim theme.ZipLimits) (map[string][]byte, error) {
	files := map[string][]byte{}
	var total int64
	err := fs.WalkDir(fsys, ".", func(relativePath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if relativePath != "." && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "__MACOSX") {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case entry.IsDir():
			return nil
		case !entry.Type().IsRegular():
			return fmt.Errorf("%w: %s is no regular file (a symlink?)", theme.ErrInvalid, relativePath)
		case len(files) >= lim.MaxFiles:
			return fmt.Errorf("%w: more than %d files", theme.ErrInvalid, lim.MaxFiles)
		}
		data, err := fs.ReadFile(fsys, relativePath)
		if err != nil {
			return err
		}
		if int64(len(data)) > lim.MaxFile {
			return fmt.Errorf("%w: %s is larger than %d bytes", theme.ErrInvalid, relativePath, lim.MaxFile)
		}
		if total += int64(len(data)); total > lim.MaxTotal {
			return fmt.Errorf("%w: the files are larger than %d bytes together", theme.ErrInvalid, lim.MaxTotal)
		}
		files[relativePath] = data
		return nil
	})
	return files, err
}

// load loads a package as a trial and checks that its version is semantic.
func load(ctx context.Context, kind theme.Kind, name string, files map[string][]byte) (*theme.Package, error) {
	pkg, err := theme.LoadPackage(ctx, kind, name, files)
	if err != nil {
		return nil, err
	}
	if _, err := semver.Parse(pkg.Version); err != nil {
		return nil, fmt.Errorf("%w: %s: a package needs a semantic version, such as 1.2.0: %w",
			theme.ErrInvalid, kind.Manifest(), err)
	}
	return pkg, nil
}

// ReadPackage reads the ZIP of a package as a catalog has it, named <name>-<version>.zip (see FileName): it unpacks it
// as an upload does and loads it as a trial, under the name its file gives it.
func ReadPackage(ctx context.Context, fileName string, data []byte) (*theme.Package, error) {
	kind, files, err := theme.ReadZip(data, theme.DefaultZipLimits, "")
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Version string `yaml:"version"`
	}
	_ = yaml.Unmarshal(files[kind.Manifest()], &manifest) // loading it below says what is wrong with it
	base := path.Base(fileName)
	name := strings.TrimSuffix(base, "-"+manifest.Version+".zip")
	if manifest.Version == "" || name == base || !theme.ValidPackageName(kind, name) {
		return nil, fmt.Errorf(
			"%s: the ZIP of a package is named <name>-<version>.zip, with the version of its %s (%q)",
			base, kind.Manifest(), manifest.Version)
	}
	return load(ctx, kind, name, files)
}

// NewStatement is the statement about the package and its ZIP for the catalog, published at the time.
func NewStatement(catalog string, pkg *theme.Package, zipData []byte, published time.Time) Statement {
	sum := sha256.Sum256(zipData)
	return Statement{
		Type:      StatementType,
		Catalog:   catalog,
		Name:      pkg.Name,
		Kind:      pkg.Kind,
		Version:   pkg.Version,
		Camus:     pkg.Camus,
		Size:      int64(len(zipData)),
		SHA256:    hex.EncodeToString(sum[:]),
		Published: published.UTC().Truncate(time.Second).Format(time.RFC3339),
	}
}

// Matches says whether the statement is about the package and its ZIP: the same name, kind, version and versions of
// Camus, the same size and hash.
func (s *Statement) Matches(pkg *theme.Package, zipData []byte) error {
	sum := sha256.Sum256(zipData)
	var problems []string
	for _, field := range []struct{ name, stated, actual string }{
		{"name", s.Name, pkg.Name},
		{"kind", string(s.Kind), string(pkg.Kind)},
		{"version", s.Version, pkg.Version},
		{"camus", s.Camus, pkg.Camus},
		{"size", fmt.Sprint(s.Size), fmt.Sprint(len(zipData))},
		{"sha256", s.SHA256, hex.EncodeToString(sum[:])},
	} {
		if field.stated != field.actual {
			problems = append(problems, fmt.Sprintf(
				"%s %q, the package has %q", field.name, field.stated, field.actual))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("the statement is not about this package: %s", strings.Join(problems, "; "))
	}
	return nil
}
