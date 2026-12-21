package theme

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/resource"
)

// ZipLimits bound the unpacked sizes (protection against zip bombs).
type ZipLimits struct {
	MaxFiles int
	MaxTotal int64
	MaxFile  int64
}

// DefaultZipLimits are the limits for an uploaded package, an extension or a theme.
var DefaultZipLimits = ZipLimits{MaxFiles: 2000, MaxTotal: 50 << 20, MaxFile: 10 << 20}

// ReadZip unpacks the ZIP of a package into a map (relative path → content), and says which kind of package it is: the
// kind asked for, or with "" the one whose manifest (extension.yaml, theme.yaml, language.yaml) lies at its root.
// Rejected are: paths outside the package, symlinks, files that are too large or too many, and a package.yaml (see
// PackageFile). Hidden files (".git", ".DS_Store", "__MACOSX") are skipped.
// If everything lies in exactly one top-level directory (as with GitHub ZIPs), it is removed.
func ReadZip(data []byte, lim ZipLimits, kind Kind) (Kind, map[string][]byte, error) {
	files, err := readZip(data, lim)
	if err != nil {
		return "", nil, err
	}
	kind, files, err = stripTopDir(files, kind)
	if err != nil {
		return "", nil, err
	}
	if _, ok := files[PackageFile]; ok {
		return "", nil, fmt.Errorf("%w: %s is written by Camus when it installs a package from a catalog; "+
			"a package does not bring it", ErrInvalid, PackageFile)
	}
	return kind, files, nil
}

// readZip unpacks a ZIP within the limits, without its hidden files.
func readZip(data []byte, lim ZipLimits) (map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: not a valid zip file", ErrInvalid)
	}
	files := map[string][]byte{}
	var total int64
	for _, file := range zr.File {
		name := file.Name
		if strings.ContainsAny(name, "\\\x00") || strings.HasPrefix(name, "/") {
			return nil, fmt.Errorf("%w: illegal path %q in zip", ErrInvalid, name)
		}
		if file.FileInfo().IsDir() {
			continue
		}
		if file.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%w: symlinks are not allowed (%q)", ErrInvalid, name)
		}
		clean := path.Clean(name)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return nil, fmt.Errorf("%w: illegal path %q in zip", ErrInvalid, name)
		}
		if hiddenSegment(clean) {
			continue
		}
		if len(files) >= lim.MaxFiles {
			return nil, fmt.Errorf("%w: more than %d files", ErrInvalid, lim.MaxFiles)
		}
		if file.UncompressedSize64 > uint64(max(lim.MaxFile, 0)) {
			return nil, fmt.Errorf("%w: %q is larger than %d bytes", ErrInvalid, name, lim.MaxFile)
		}
		rc, err := file.Open()
		if err != nil {
			return nil, fmt.Errorf("%w: %q: %w", ErrInvalid, name, err)
		}
		data, err := io.ReadAll(io.LimitReader(rc, lim.MaxFile+1)) // headers can lie
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("%w: %q: %w", ErrInvalid, name, err)
		}
		if int64(len(data)) > lim.MaxFile {
			return nil, fmt.Errorf("%w: %q is larger than %d bytes", ErrInvalid, name, lim.MaxFile)
		}
		if total += int64(len(data)); total > lim.MaxTotal {
			return nil, fmt.Errorf("%w: unpacked size exceeds %d bytes", ErrInvalid, lim.MaxTotal)
		}
		files[clean] = data
	}
	return files, nil
}

func hiddenSegment(resourcePath string) bool {
	for _, segment := range strings.Split(resourcePath, "/") {
		if strings.HasPrefix(segment, ".") || segment == "__MACOSX" {
			return true
		}
	}
	return false
}

// stripTopDir finds the manifest of the kind (of either kind for "") at the root of the files, or in their single
// top-level directory, which it then removes.
func stripTopDir(files map[string][]byte, kind Kind) (Kind, map[string][]byte, error) {
	kinds := []Kind{kind}
	if kind == "" {
		kinds = Kinds
	}
	for _, k := range kinds {
		if _, ok := files[k.Manifest()]; ok {
			return k, files, nil
		}
	}
	manifests := make([]string, len(kinds))
	for i, k := range kinds {
		manifests[i] = k.Manifest()
	}
	want := strings.Join(manifests, " or ")
	top := ""
	for p := range files {
		first, _, nested := strings.Cut(p, "/")
		if !nested || (top != "" && first != top) {
			return "", nil, fmt.Errorf("%w: %s must be at the root of the zip", ErrInvalid, want)
		}
		top = first
	}
	for _, k := range kinds {
		if _, ok := files[top+"/"+k.Manifest()]; ok {
			out := make(map[string][]byte, len(files))
			for resourcePath, b := range files {
				out[strings.TrimPrefix(resourcePath, top+"/")] = b
			}
			return k, out, nil
		}
	}
	return "", nil, fmt.Errorf("%w: %s is missing", ErrInvalid, want)
}

// Package is an unpacked package, loaded as a trial: its kind, its name and what its manifest says.
type Package struct {
	Kind        Kind
	Name        string
	Title       string
	Version     string
	Description string
	Author      string
	PackageFields
	Themes []string          // the themes an extension brings, sorted
	Files  map[string][]byte // relative path → content
	// Language is the pack a language pack holds, with what is wrong with its texts (left out, see langpack.Load).
	Language *langpack.Pack
	// Translations: the title and the description in further languages, language → text → translated text (from the
	// translations of the types of an extension, or of the manifest of a theme).
	Translations map[string]map[string]string
}

// LoadPackage loads the files of an unpacked package (see ReadZip) as a trial, in memory: a theme is compiled, an
// extension is loaded with every theme it brings. It saves nothing; an invalid package is ErrInvalid.
func LoadPackage(ctx context.Context, kind Kind, name string, files map[string][]byte) (*Package, error) {
	if kind == KindLanguage {
		return loadLanguage(name, files)
	}
	if !ValidPackageName(kind, name) {
		return nil, fmt.Errorf("%w: invalid name %q (a-z, 0-9, - and _; %q is reserved)", ErrInvalid, name, Builtin)
	}
	dir := kind.Dir(name)
	mem := map[string][]byte{}
	for relativePath, b := range files {
		mem[dir+"/"+relativePath] = b
	}
	driver := resource.NewMem(mem)
	pkg := &Package{Kind: kind, Name: name, Files: files}
	switch kind {
	case KindTheme:
		t, err := Load(ctx, driver, dir, name)
		if err != nil {
			return nil, err
		}
		m := t.Manifest
		pkg.Title, pkg.Version, pkg.Description, pkg.Author = m.Title, m.Version, m.Description, m.Author
		pkg.PackageFields = m.PackageFields
		pkg.Translations = describing(m.Translations, m.Title, m.Description)
	case KindExtension:
		x, err := LoadExtension(ctx, driver, name)
		if err != nil {
			return nil, err
		}
		for _, themeName := range x.Themes {
			if _, err := Load(ctx, driver, path.Join(dir, "themes", themeName), themeName); err != nil {
				return nil, fmt.Errorf("extension %s: %w", name, err)
			}
		}
		m := x.Manifest
		pkg.Title, pkg.Version, pkg.Description, pkg.Author = m.Title, m.Version, m.Description, m.Author
		pkg.PackageFields, pkg.Themes = m.PackageFields, x.Themes
		pkg.Translations = describing(x.Source.Translations, m.Title, m.Description)
	default:
		return nil, fmt.Errorf("%w: unknown kind of package %q", ErrInvalid, kind)
	}
	return pkg, nil
}

// loadLanguage loads a language pack (see langpack.LoadFiles): its folder is named by the code of its language.
func loadLanguage(code string, files map[string][]byte) (*Package, error) {
	if !langpack.ValidCode(code) {
		return nil, fmt.Errorf("%w: %q is no language code (like fr or pt-BR)", ErrInvalid, code)
	}
	pack, err := langpack.LoadFiles(files)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if pack.Info.Code != code {
		return nil, fmt.Errorf("%w: the pack is for %q, not for %q", ErrInvalid, pack.Info.Code, code)
	}
	info := pack.Info
	return &Package{
		Kind: KindLanguage, Name: code, Title: info.Name, Version: info.Version, Description: info.Description,
		Author: info.Author, Files: files, Language: pack,
		PackageFields: PackageFields{License: info.License, Homepage: info.Homepage, Camus: info.Camus},
	}, nil
}

// SortedPaths returns the paths of files in a stable order for writing.
func SortedPaths(files map[string][]byte) []string {
	out := make([]string, 0, len(files))
	for resourcePath := range files {
		out = append(out, resourcePath)
	}
	sort.Strings(out)
	return out
}

// describing is what translations say of the texts (a title, a description): language → text → translated text, for
// the languages that translate any of them; nil for none.
func describing(translations map[string]map[string]string, texts ...string) map[string]map[string]string {
	var out map[string]map[string]string
	for lang, translated := range translations {
		for _, text := range texts {
			if translation, ok := translated[text]; ok && text != "" && translation != "" {
				if out == nil {
					out = map[string]map[string]string{}
				}
				if out[lang] == nil {
					out[lang] = map[string]string{}
				}
				out[lang][text] = translation
			}
		}
	}
	return out
}
