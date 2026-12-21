package theme

import (
	"context"
	"path"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/resource"
)

// A catalog may switch off a version of a package it withdrew, for code that does harm where it runs (see
// catalog.SwitchedOff). A site that uses it is then served as if the package were not there: a theme switched off, or
// one an extension switched off brings, gives way to the built-in theme, and an extension switched off is left out of
// the site. That holds wherever a manager resolves the theme of a site, on the live servers, in the preview and in
// the e-mails, whatever release is served; what was switched off is matched by the kind, the name, the version and
// the catalog its package.yaml names, so a package installed by hand is never one a catalog switches off.

// Switch tells which packages their catalogs switched off (see catalog.SwitchOffWatch).
type Switch interface {
	// Off says whether the version of the package of the kind and name, installed from the catalog, is switched off.
	Off(kind Kind, name, version, catalog string) bool
	// Generation changes whenever what is switched off changes; "" while nothing is.
	Generation() string
}

// Origin is where a package came from, as the package.yaml Camus wrote beside its manifest says: the catalog and the
// version; empty for a package installed by hand.
type Origin struct {
	Catalog string `yaml:"catalog"`
	Version string `yaml:"version"`
}

// readOrigin reads the origin of the package in dir; what cannot be read is a package installed by hand.
func readOrigin(ctx context.Context, driver resource.Driver, dir string) Origin {
	loaded, err := driver.Get(ctx, path.Join(dir, PackageFile))
	if err != nil {
		return Origin{}
	}
	var origin Origin
	if err := yaml.Unmarshal(loaded.Data, &origin); err != nil {
		return Origin{}
	}
	return origin
}

// off says whether the switch switches off the package of the kind and name that came from origin.
func off(sw Switch, kind Kind, name string, origin Origin) bool {
	return sw != nil && origin.Catalog != "" && sw.Off(kind, name, origin.Version, origin.Catalog)
}
