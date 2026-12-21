package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/semver"
	"github.com/camus-cms/camus/internal/theme"
)

// BuildType is the type of the statement about where the ZIP of a version was built.
const BuildType = "camus.package.build/v1"

// maxAddress is the longest address a build names, in bytes.
const maxAddress = 2000

// revisionRe is a commit named in full: SHA-1 or SHA-256 in lowercase hex. A tag or a branch would move.
var revisionRe = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// Build is what the key of a pipeline (a builder) signs about the ZIP of a version: from which repository, at which
// revision and from which folder of it the ZIP was packed, and by which run of the pipeline. The packing gives the
// same bytes for the same files (see Pack), so whoever checks the revision out can pack the folder again and compare
// (camus package verify -from); and a catalog whose source names its builders offers only what one of them signed,
// so that the key of the catalog alone no longer makes a version that Camus installs. It names no catalog: it is
// about the ZIP, wherever that is offered.
type Build struct {
	Type       string     `json:"type"`
	Name       string     `json:"name"`
	Kind       theme.Kind `json:"kind"`
	Version    string     `json:"version"`
	SHA256     string     `json:"sha256"`         // of the ZIP, in lowercase hex
	Repository string     `json:"repository"`     // its address, of https or http
	Revision   string     `json:"revision"`       // the commit, in full
	Path       string     `json:"path,omitempty"` // the folder of the package in the repository; "": its top
	Run        string     `json:"run,omitempty"`  // the address of the run of the pipeline that built it
	Built      string     `json:"built"`          // RFC 3339 in UTC, in whole seconds
}

// NewBuild is the build of the package and its ZIP from the folder of the repository at the revision, by the run, at
// the time.
func NewBuild(pkg *theme.Package, zipData []byte, repository, revision, folder, run string, at time.Time) Build {
	sum := sha256.Sum256(zipData)
	return Build{
		Type: BuildType, Name: pkg.Name, Kind: pkg.Kind, Version: pkg.Version, SHA256: hex.EncodeToString(sum[:]),
		Repository: repository, Revision: revision, Path: folder, Run: run,
		Built: at.UTC().Truncate(time.Second).Format(time.RFC3339),
	}
}

// Check says whether the build is complete and well-formed.
func (b *Build) Check() error {
	var problems []string
	if b.Type != BuildType {
		problems = append(problems, fmt.Sprintf("type %q is not %s", b.Type, BuildType))
	}
	if !slices.Contains(theme.Kinds, b.Kind) {
		problems = append(problems, fmt.Sprintf("kind %q is no extension, theme or language", b.Kind))
	} else if !theme.ValidPackageName(b.Kind, b.Name) {
		problems = append(problems, fmt.Sprintf("invalid name %q", b.Name))
	}
	if _, err := semver.Parse(b.Version); err != nil {
		problems = append(problems, err.Error())
	}
	if !sha256Re.MatchString(b.SHA256) {
		problems = append(problems, "sha256 must be 64 digits of lowercase hex")
	}
	if !webAddress(b.Repository) {
		problems = append(problems, fmt.Sprintf("repository %q is no address of https or http", b.Repository))
	}
	if !revisionRe.MatchString(b.Revision) {
		problems = append(problems, fmt.Sprintf(
			"revision %q is no commit in full (40 or 64 digits of lowercase hex)", b.Revision))
	}
	if b.Path != "" && (!canonicalText(b.Path) || len(b.Path) > maxAddress || !fsPath(b.Path)) {
		problems = append(problems, fmt.Sprintf("path %q is no folder below the top of the repository", b.Path))
	}
	if b.Run != "" && !webAddress(b.Run) {
		problems = append(problems, fmt.Sprintf("run %q is no address of https or http", b.Run))
	}
	if t, err := time.Parse(time.RFC3339, b.Built); err != nil || t.UTC().Format(time.RFC3339) != b.Built {
		problems = append(problems, fmt.Sprintf("built %q is no time of RFC 3339 in UTC and whole seconds", b.Built))
	}
	if len(problems) > 0 {
		return errors.New("invalid build: " + strings.Join(problems, "; "))
	}
	return nil
}

// webAddress says whether s is an address of https or http with a host, without a user and a fragment, in plain
// ASCII (see plain), and not too long.
func webAddress(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil &&
		u.Fragment == "" && len(s) <= maxAddress && plain(s)
}

// fsPath says whether p is a clean relative path with slashes that stays below where it starts.
func fsPath(p string) bool {
	return path.Clean(p) == p && !path.IsAbs(p) && p != "." && p != ".." && !strings.HasPrefix(p, "../")
}

// Canonical is the build in canonical JSON (RFC 8785).
func (b *Build) Canonical() ([]byte, error) {
	if err := b.Check(); err != nil {
		return nil, err
	}
	members := map[string]any{
		"type": b.Type, "name": b.Name, "kind": string(b.Kind), "version": b.Version, "sha256": b.SHA256,
		"repository": b.Repository, "revision": b.Revision, "built": b.Built,
	}
	if b.Path != "" {
		members["path"] = b.Path
	}
	if b.Run != "" {
		members["run"] = b.Run
	}
	return canonical(members)
}

// Matches says whether the build is about the package and its ZIP: the same name, kind and version, the same hash.
func (b *Build) Matches(pkg *theme.Package, zipData []byte) error {
	sum := sha256.Sum256(zipData)
	var problems []string
	for _, field := range []struct{ name, stated, actual string }{
		{"name", b.Name, pkg.Name},
		{"kind", string(b.Kind), string(pkg.Kind)},
		{"version", b.Version, pkg.Version},
		{"sha256", b.SHA256, hex.EncodeToString(sum[:])},
	} {
		if field.stated != field.actual {
			problems = append(problems, fmt.Sprintf(
				"%s %q, the package has %q", field.name, field.stated, field.actual))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("the build is not about this package: %s", strings.Join(problems, "; "))
	}
	return nil
}

// SignedBuild is a build with the signature of a builder over its canonical form: the content of the file
// <name>-<version>.zip.build beside the ZIP it is about.
type SignedBuild struct {
	Statement Build  `json:"statement"`
	Key       string `json:"key"`       // the ID of the key
	Signature string `json:"signature"` // Ed25519, in standard base64
}

// Attest signs the build with the key of a builder.
func Attest(build Build, key *PrivateKey) (*SignedBuild, error) {
	canonical, err := build.Canonical()
	if err != nil {
		return nil, err
	}
	return &SignedBuild{Statement: build, Key: key.ID, Signature: key.sign(canonical)}, nil
}

// Verify checks the signature with the key it names, among keys (see Signature.Verify).
func (b *SignedBuild) Verify(keys []*PublicKey) error {
	canonical, err := b.Statement.Canonical()
	if err != nil {
		return err
	}
	return verify(canonical, b.Key, b.Signature, keys)
}

// IndexBuild is the build of a version, in an index and in the provenance of a package installed: the fields of its
// statement the version does not give already, and its signature.
type IndexBuild struct {
	Repository string `json:"repository"     yaml:"repository"`
	Revision   string `json:"revision"       yaml:"revision"`
	Path       string `json:"path,omitempty" yaml:"path,omitempty"`
	Run        string `json:"run,omitempty"  yaml:"run,omitempty"`
	Built      string `json:"built"          yaml:"built"`
	Key        string `json:"key"            yaml:"key"`
	Signature  string `json:"signature"      yaml:"signature"`
}

// indexBuild is what an index keeps of the signed build.
func indexBuild(signed *SignedBuild) *IndexBuild {
	s := signed.Statement
	return &IndexBuild{
		Repository: s.Repository, Revision: s.Revision, Path: s.Path, Run: s.Run, Built: s.Built,
		Key: signed.Key, Signature: signed.Signature,
	}
}

// Signed is the build of the version of the package of the kind, whose ZIP has the hash, with its signature.
func (b *IndexBuild) Signed(name string, kind theme.Kind, version, sha256 string) *SignedBuild {
	return &SignedBuild{
		Statement: Build{
			Type: BuildType, Name: name, Kind: kind, Version: version, SHA256: sha256,
			Repository: b.Repository, Revision: b.Revision, Path: b.Path, Run: b.Run, Built: b.Built,
		},
		Key:       b.Key,
		Signature: b.Signature,
	}
}

// ErrNoBuild is a version without a build that the builders of its catalog signed.
var ErrNoBuild = errors.New("no build that a builder of the catalog signed (camus package attest)")

// checkBuild checks the build of a version: with the builders where there are any, else with the keys of the
// catalog. Where there are builders, a version needs one; elsewhere a version without a build passes.
func checkBuild(build *SignedBuild, keys, builders []*PublicKey) error {
	switch {
	case build == nil && len(builders) > 0:
		return ErrNoBuild
	case build == nil:
		return nil
	case len(builders) > 0:
		return build.Verify(builders)
	}
	return build.Verify(keys)
}
