package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/theme"
)

// Provenance is where a package installed from a catalog came from: theme.PackageFile beside its manifest. It holds
// the statement of the version with its signature, and where the version was built with the signature of its builder
// (see Build), so that every release can show where its extensions and themes came from and the signatures can be
// checked again, and the hash of every file the package brought, which shows what was changed by hand since.
type Provenance struct {
	Source      string            `yaml:"source"` // the address of the index it was installed from
	Catalog     string            `yaml:"catalog"`
	Name        string            `yaml:"name"`
	Kind        theme.Kind        `yaml:"kind"`
	Version     string            `yaml:"version"`
	Camus       string            `yaml:"camus,omitempty"`
	Size        int64             `yaml:"size"`
	SHA256      string            `yaml:"sha256"`
	Published   string            `yaml:"published"`
	Key         string            `yaml:"key,omitempty"`
	Signature   string            `yaml:"signature,omitempty"`
	Unsigned    bool              `yaml:"unsigned,omitempty"`     // from an unsigned folder: no key, no signature
	Build       *IndexBuild       `yaml:"build,omitempty"`        // where it was built, where its catalog says so
	Installed   string            `yaml:"installed"`              // when, RFC 3339 in UTC
	InstalledBy string            `yaml:"installed_by,omitempty"` // who
	Files       map[string]string `yaml:"files"`                  // relative path → SHA-256 of the content, in hex
}

// NewProvenance is the provenance of a package installed from source with its signed statement and its build (nil:
// none), of its files, by who at the time.
func NewProvenance(source string, signed *Signature, build *IndexBuild, files map[string][]byte, by string,
	at time.Time,
) *Provenance {
	s := signed.Statement
	provenance := &Provenance{
		Source: source, Catalog: s.Catalog, Name: s.Name, Kind: s.Kind, Version: s.Version, Camus: s.Camus,
		Size: s.Size, SHA256: s.SHA256, Published: s.Published, Key: signed.Key, Signature: signed.Signature,
		Unsigned: signed.Key == "", Build: build, Installed: at.UTC().Truncate(time.Second).Format(time.RFC3339),
		InstalledBy: by, Files: map[string]string{},
	}
	for relativePath, data := range files {
		provenance.Files[relativePath] = hashOf(data)
	}
	return provenance
}

func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Signed is the statement of the version installed, with its signature.
func (p *Provenance) Signed() *Signature {
	return &Signature{
		Statement: Statement{
			Type: StatementType, Catalog: p.Catalog, Name: p.Name, Kind: p.Kind, Version: p.Version, Camus: p.Camus,
			Size: p.Size, SHA256: p.SHA256, Published: p.Published,
		},
		Key:       p.Key,
		Signature: p.Signature,
	}
}

// provenanceHeader opens the file, for whoever reads it in the working tree.
const provenanceHeader = "# Camus wrote this file when it installed the package from a catalog " +
	"(see docs/CATALOG.md):\n" +
	"# where it came from, and the SHA-256 of every file it brought. Camus reads it; do not change it.\n"

// Marshal is the content of the file.
func (p *Provenance) Marshal() ([]byte, error) {
	data, err := yaml.Marshal(p)
	if err != nil {
		return nil, err
	}
	return append([]byte(provenanceHeader), data...), nil
}

// ParseProvenance reads the file.
func ParseProvenance(data []byte) (*Provenance, error) {
	var provenance Provenance
	if err := yaml.UnmarshalWithOptions(data, &provenance, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("%s: %w", theme.PackageFile, err)
	}
	if !ValidCatalog(provenance.Catalog) || !theme.ValidPackageName(provenance.Kind, provenance.Name) ||
		provenance.Version == "" || provenance.Files == nil {
		return nil, fmt.Errorf("%s: catalog, name, version or files are missing", theme.PackageFile)
	}
	return &provenance, nil
}

// Changed are the files that differ from those the package brought, sorted: changed, added or removed. files are
// those of the package as they are now (relative path → content), without the provenance itself.
func (p *Provenance) Changed(files map[string][]byte) []string {
	var out []string
	for relativePath, data := range files {
		if p.Files[relativePath] != hashOf(data) {
			out = append(out, relativePath)
		}
	}
	for relativePath := range p.Files {
		if _, ok := files[relativePath]; !ok {
			out = append(out, relativePath)
		}
	}
	sort.Strings(out)
	return out
}
