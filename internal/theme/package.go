package theme

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/semver"
)

// Kind is what a package is: an extension, a theme or a language pack.
type Kind string

// The kinds of packages.
const (
	KindExtension Kind = "extension"
	KindTheme     Kind = "theme"
	KindLanguage  Kind = "language" // see package langpack
)

// Kinds are the kinds of packages.
var Kinds = []Kind{KindExtension, KindTheme, KindLanguage}

// Manifest is the file that describes a package of the kind, at its root: extension.yaml, theme.yaml or language.yaml.
func (k Kind) Manifest() string { return string(k) + ".yaml" }

// Dir is the folder of a package of the kind in the working tree: /extensions/<name>, /themes/<name> or
// /languages/<code>.
func (k Kind) Dir(name string) string {
	switch k {
	case KindExtension:
		return path.Join(ExtensionsDir, name)
	case KindLanguage:
		return path.Join(langpack.Dir, name)
	}
	return path.Join("/themes", name)
}

// ValidPackageName says whether name can be the name of a package of the kind: that of a theme or an extension (a-z,
// 0-9, - and _), the code of the language of a language pack (fr, pt-BR).
func ValidPackageName(kind Kind, name string) bool {
	if kind == KindLanguage {
		return langpack.ValidCode(name)
	}
	return ValidName(name) && name != Builtin
}

// PackageFields are what an extension or a theme says of itself as a package (see docs/CATALOG.md), in extension.yaml
// and theme.yaml alike: its license, its homepage, the versions of Camus it works with, and its icon. Every field is
// optional.
type PackageFields struct {
	License  string `yaml:"license"  json:"license,omitempty"`  // an SPDX expression, such as "MIT"
	Homepage string `yaml:"homepage" json:"homepage,omitempty"` // an address of http or https
	Camus    string `yaml:"camus"    json:"camus,omitempty"`    // a range of versions of Camus (see semver.ParseRange)
	Icon     string `yaml:"icon"     json:"icon,omitempty"`     // a file of the package: SVG, PNG or WebP
}

// iconTypes are the endings an icon may have.
var iconTypes = map[string]bool{".svg": true, ".png": true, ".webp": true}

// PackageFile is written by Camus beside the manifest of a package it installed from a catalog (its provenance, see
// docs/CATALOG.md); a package never brings it along.
const PackageFile = "package.yaml"

// Problems checks the fields; manifest names the file they are in, for the messages.
func (p *PackageFields) Problems(manifest string) []string {
	var out []string
	if p.Camus != "" {
		if _, err := semver.ParseRange(p.Camus); err != nil {
			out = append(out, fmt.Sprintf("%s: camus: %v", manifest, err))
		}
	}
	if p.Homepage != "" {
		u, err := url.Parse(p.Homepage)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			out = append(out, fmt.Sprintf("%s: homepage %q is no address of http or https", manifest, p.Homepage))
		}
	}
	if problem := p.iconProblem(manifest); problem != "" {
		out = append(out, problem)
	}
	return out
}

// iconProblem checks the path of the icon; "" for none or a good one.
func (p *PackageFields) iconProblem(manifest string) string {
	switch clean := path.Clean(p.Icon); {
	case p.Icon == "":
		return ""
	case clean != p.Icon || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../"):
		return fmt.Sprintf("%s: icon %q must be a path inside the package", manifest, p.Icon)
	case !iconTypes[strings.ToLower(path.Ext(clean))]:
		return fmt.Sprintf("%s: icon %q must be an SVG, PNG or WebP", manifest, p.Icon)
	}
	return ""
}

// iconProblems says whether the icon the fields name is a file of the package in dir (an icon whose path is wrong is a
// problem of Problems already).
func (p *PackageFields) iconProblems(
	ctx context.Context, driver resource.Driver, dir, manifest string,
) ([]string, error) {
	if p.Icon == "" || p.iconProblem(manifest) != "" {
		return nil, nil
	}
	ok, err := driver.Exists(ctx, path.Join(dir, p.Icon))
	if err != nil || ok {
		return nil, err
	}
	return []string{fmt.Sprintf("%s: icon %q is not in the package", manifest, p.Icon)}, nil
}
