package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/camus-cms/camus/internal/semver"
	"github.com/camus-cms/camus/internal/theme"
)

// IndexFormat is the format of the index of a catalog.
const IndexFormat = "camus.catalog/v1"

// Index is what a catalog offers (packages.json): its packages, each with its versions and their signatures, and the
// versions it withdrew. Camus makes the statements of the versions and withdrawals from its fields and checks them
// against the keys it knows for the catalog (see Verify); the rest (the texts, the addresses) is not signed, so that a
// mirror can change the addresses. An address may be relative to that of the index.
type Index struct {
	Format   string         `json:"format"`
	Catalog  string         `json:"catalog"` // the name of the catalog, which its statements name
	Packages []IndexPackage `json:"packages"`
}

// IndexPackage is a package of a catalog.
type IndexPackage struct {
	Name        string     `json:"name"`
	Kind        theme.Kind `json:"kind"`
	Title       string     `json:"title"`
	Description string     `json:"description,omitempty"`
	// Translations: the title and the description in further languages, language → text → translated text.
	Translations map[string]map[string]string `json:"translations,omitempty"`
	Author       string                       `json:"author,omitempty"`
	License      string                       `json:"license,omitempty"`
	Homepage     string                       `json:"homepage,omitempty"`
	Page         string                       `json:"page,omitempty"`     // its page in the catalog
	Icon         string                       `json:"icon,omitempty"`     // an address of its icon
	Pictures     []string                     `json:"pictures,omitempty"` // addresses of its pictures
	Tags         []string                     `json:"tags,omitempty"`
	Versions     []IndexVersion               `json:"versions"`  // the newest first
	Withdrawn    []IndexWithdrawal            `json:"withdrawn"` // the versions withdrawn
}

// IndexVersion is a version of a package: the fields of its statement (see Statement), its signature, where its ZIP
// lies, what changed, and where it was built, where a builder says so (see Build).
type IndexVersion struct {
	Version   string      `json:"version"`
	Camus     string      `json:"camus,omitempty"`
	URL       string      `json:"url"`
	Size      int64       `json:"size"`
	SHA256    string      `json:"sha256"`
	Published string      `json:"published"`
	Key       string      `json:"key"`
	Signature string      `json:"signature"`
	Changes   string      `json:"changes,omitempty"`
	Build     *IndexBuild `json:"build,omitempty"`
}

// IndexWithdrawal is a version withdrawn: the fields of its withdrawal (see Withdrawal) and its signature.
type IndexWithdrawal struct {
	Version   string `json:"version"`
	Reason    string `json:"reason"`
	Time      string `json:"time"`
	SwitchOff bool   `json:"switch_off,omitempty"`
	Key       string `json:"key"`
	Signature string `json:"signature"`
}

// Signed is the statement of the version of the package in the catalog, with its signature.
func (p *IndexPackage) Signed(catalog string, version *IndexVersion) *Signature {
	return &Signature{
		Statement: Statement{
			Type: StatementType, Catalog: catalog, Name: p.Name, Kind: p.Kind, Version: version.Version,
			Camus: version.Camus, Size: version.Size, SHA256: version.SHA256, Published: version.Published,
		},
		Key:       version.Key,
		Signature: version.Signature,
	}
}

// signedBuild is the build of the version of the package, with its signature; nil where the index names none.
func (p *IndexPackage) signedBuild(version *IndexVersion) *SignedBuild {
	if version.Build == nil {
		return nil
	}
	return version.Build.Signed(p.Name, p.Kind, version.Version, version.SHA256)
}

// signedWithdrawal is the withdrawal of a version of the package in the catalog, with its signature.
func (p *IndexPackage) signedWithdrawal(catalog string, withdrawal *IndexWithdrawal) *SignedWithdrawal {
	return &SignedWithdrawal{
		Statement: Withdrawal{
			Type: WithdrawalType, Catalog: catalog, Name: p.Name, Version: withdrawal.Version,
			Reason: withdrawal.Reason, Time: withdrawal.Time, SwitchOff: withdrawal.SwitchOff,
		},
		Key:       withdrawal.Key,
		Signature: withdrawal.Signature,
	}
}

// Version is the version of the package, or nil.
func (p *IndexPackage) Version(version string) *IndexVersion {
	for i := range p.Versions {
		if p.Versions[i].Version == version {
			return &p.Versions[i]
		}
	}
	return nil
}

// Withdrawal is the withdrawal of the version of the package, or nil.
func (p *IndexPackage) Withdrawal(version string) *IndexWithdrawal {
	for i := range p.Withdrawn {
		if p.Withdrawn[i].Version == version {
			return &p.Withdrawn[i]
		}
	}
	return nil
}

// Package is the package of the name, or nil.
func (ix *Index) Package(name string) *IndexPackage {
	for i := range ix.Packages {
		if ix.Packages[i].Name == name {
			return &ix.Packages[i]
		}
	}
	return nil
}

// ParseIndex reads an index; it must have the format IndexFormat and name a catalog. Members it does not know are
// ignored, so that a catalog can say more than this Camus reads.
func ParseIndex(data []byte) (*Index, error) {
	var ix Index
	if err := json.Unmarshal(data, &ix); err != nil {
		return nil, fmt.Errorf("the index is no JSON: %w", err)
	}
	if ix.Format != IndexFormat {
		return nil, fmt.Errorf("the index has the format %q, not %s", ix.Format, IndexFormat)
	}
	if !ValidCatalog(ix.Catalog) {
		return nil, fmt.Errorf("the index names the catalog %q, which is no host name in lowercase", ix.Catalog)
	}
	return &ix, nil
}

// Verify is the index with what the keys of its catalog vouch for: every version whose signature checks, the newest
// first, and every withdrawal whose signature checks. A package without a valid name or kind, the second of a name,
// and a version or withdrawal whose signature does not check, are left out; problems says why. The build of a version
// is checked with the builders where there are any, and a version without one they signed is left out as well;
// without builders, with the keys, and a build that does not check is left out of its version.
func (ix *Index) Verify(keys, builders []*PublicKey) (*Index, []string) {
	out := &Index{Format: ix.Format, Catalog: ix.Catalog, Packages: []IndexPackage{}}
	var problems []string
	seen := map[string]bool{}
	for _, pkg := range ix.Packages {
		switch {
		case !slices.Contains(theme.Kinds, pkg.Kind):
			problems = append(problems, fmt.Sprintf("%s: kind %q is no extension, theme or language",
				pkg.Name, pkg.Kind))
			continue
		case !theme.ValidPackageName(pkg.Kind, pkg.Name):
			problems = append(problems, fmt.Sprintf("a package has the invalid name %q", pkg.Name))
			continue
		case seen[pkg.Name]:
			problems = append(problems, fmt.Sprintf("%s: the index names the package twice", pkg.Name))
			continue
		}
		seen[pkg.Name] = true
		checked := pkg
		checked.Versions, checked.Withdrawn = []IndexVersion{}, []IndexWithdrawal{}
		versions := map[string]bool{}
		for i := range pkg.Versions {
			version := &pkg.Versions[i]
			if versions[version.Version] {
				problems = append(problems, fmt.Sprintf("%s %s: the index names the version twice",
					pkg.Name, version.Version))
				continue
			}
			if err := pkg.Signed(ix.Catalog, version).Verify(keys); err != nil {
				problems = append(problems, fmt.Sprintf("%s %s: %v", pkg.Name, version.Version, err))
				continue
			}
			kept := *version
			if err := checkBuild(pkg.signedBuild(version), keys, builders); err != nil {
				problems = append(problems, fmt.Sprintf("%s %s, the build: %v", pkg.Name, version.Version, err))
				if len(builders) > 0 {
					continue
				}
				kept.Build = nil
			}
			versions[version.Version] = true
			checked.Versions = append(checked.Versions, kept)
		}
		sortVersions(checked.Versions)
		for i := range pkg.Withdrawn {
			w := &pkg.Withdrawn[i]
			if err := pkg.signedWithdrawal(ix.Catalog, w).Verify(keys); err != nil {
				problems = append(problems, fmt.Sprintf("%s %s, the withdrawal: %v", pkg.Name, w.Version, err))
				continue
			}
			checked.Withdrawn = append(checked.Withdrawn, *w)
		}
		out.Packages = append(out.Packages, checked)
	}
	sort.Slice(out.Packages, func(i, j int) bool { return out.Packages[i].Name < out.Packages[j].Name })
	return out, problems
}

// sortVersions sorts versions the newest first; they are semantic versions (see Statement.Check).
func sortVersions(versions []IndexVersion) {
	sort.SliceStable(versions, func(i, j int) bool {
		a, _ := semver.Parse(versions[i].Version)
		b, _ := semver.Parse(versions[j].Version)
		return a.Compare(b) > 0
	})
}

// UnsignedCatalog is the catalog of the packages of an unsigned folder (see Folder): this machine.
const UnsignedCatalog = "localhost"

// Folder says how BuildIndex reads a folder.
type Folder struct {
	// Keys check the signatures; without keys they are only read.
	Keys []*PublicKey
	// Builders check the builds (<zip>.build, see Build), and every ZIP needs one they signed; without them the keys
	// check a build where it is there.
	Builders []*PublicKey
	// Unsigned takes the ZIPs without signatures, for the development of packages: their statements are made from the
	// ZIPs, for the catalog UnsignedCatalog, and the signatures and withdrawals of the folder are ignored.
	Unsigned bool
	// Lenient leaves out what cannot be read, a ZIP or a page, and says why in the problems; otherwise it fails the
	// index.
	Lenient bool
}

// BuildIndex makes the index of the catalog in fsys, a folder with the ZIPs of its packages (<name>-<version>.zip, see
// Pack), each with its signature (<zip>.sig, see Sign) and where it was built (<zip>.build, see Attest), the
// withdrawals (<zip>.withdrawn, see Withdraw), and the pages of the packages (<name>.yaml, see PackagePage). Every
// signature must name the same catalog and be about its ZIP, every build be about its ZIP; with keys and builders, they
// must check with one of them (see Folder). A version that is withdrawn is not offered. The texts of a package come
// from its newest version offered, and so does its icon, which BuildIndex returns to be written beside the ZIPs
// (<name>-<version>-icon.<ending> → content). The addresses of the index are relative to it, so that the folder can be
// served from anywhere. problems are what a lenient folder left out.
func BuildIndex(ctx context.Context, fsys fs.FS, folder Folder) (ix *Index, icons map[string][]byte,
	problems []string, err error,
) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, nil, nil, err
	}
	builder := &indexBuilder{
		fsys: fsys, folder: folder, index: &Index{Format: IndexFormat, Packages: []IndexPackage{}},
		packages: map[string]*IndexPackage{}, newest: map[string]*theme.Package{}, withdrawn: map[string]bool{},
	}
	if folder.Unsigned {
		builder.index.Catalog = UnsignedCatalog
	}
	for _, entry := range entries { // the withdrawals first: a version withdrawn is not offered
		if name := entry.Name(); strings.HasSuffix(name, ".zip.withdrawn") && !folder.Unsigned {
			if err := builder.leniently(builder.addWithdrawal(name)); err != nil {
				return nil, nil, nil, err
			}
		}
	}
	for _, entry := range entries {
		if name := entry.Name(); !entry.IsDir() && strings.HasSuffix(name, ".zip") {
			if err := builder.leniently(builder.addVersion(ctx, name)); err != nil {
				return nil, nil, nil, err
			}
		}
	}
	for _, entry := range entries {
		if name := entry.Name(); !entry.IsDir() && strings.HasSuffix(name, ".yaml") {
			if err := builder.leniently(builder.addPage(name)); err != nil {
				return nil, nil, nil, err
			}
		}
	}
	return builder.finish()
}

// indexBuilder makes the index of a folder (see BuildIndex).
type indexBuilder struct {
	fsys      fs.FS
	folder    Folder
	index     *Index
	packages  map[string]*IndexPackage
	newest    map[string]*theme.Package // the newest version offered of each package, for its texts and icon
	withdrawn map[string]bool           // <name>-<version>.zip of the versions withdrawn
	problems  []string
}

// leniently takes the error of a file as a problem of a lenient folder; otherwise it returns it.
func (b *indexBuilder) leniently(err error) error {
	if err == nil || !b.folder.Lenient {
		return err
	}
	b.problems = append(b.problems, err.Error())
	return nil
}

// nameCatalog takes the catalog a file names, which must be that of the others.
func (b *indexBuilder) nameCatalog(catalog, file string) error {
	if b.index.Catalog == "" {
		b.index.Catalog = catalog
	}
	if catalog != b.index.Catalog {
		return fmt.Errorf("%s is for the catalog %s, the others for %s", file, catalog, b.index.Catalog)
	}
	return nil
}

// pkg is the package of the name in the index.
func (b *indexBuilder) pkg(name string) *IndexPackage {
	p := b.packages[name]
	if p == nil {
		p = &IndexPackage{Name: name, Versions: []IndexVersion{}, Withdrawn: []IndexWithdrawal{}}
		b.packages[name] = p
	}
	return p
}

// addWithdrawal reads the withdrawal of the file (<zip>.withdrawn).
func (b *indexBuilder) addWithdrawal(file string) error {
	var signed SignedWithdrawal
	if err := readJSON(b.fsys, file, &signed); err != nil {
		return err
	}
	if err := checkSigned(signed.Statement.Check, signed.Verify, b.folder.Keys); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	withdrawal := signed.Statement
	if zip := FileName(withdrawal.Name, withdrawal.Version); zip+".withdrawn" != file {
		return fmt.Errorf("%s withdraws %s %s; its name must be %s.withdrawn",
			file, withdrawal.Name, withdrawal.Version, zip)
	}
	if err := b.nameCatalog(withdrawal.Catalog, file); err != nil {
		return err
	}
	p := b.pkg(withdrawal.Name)
	p.Withdrawn = append(p.Withdrawn, IndexWithdrawal{
		Version: withdrawal.Version, Reason: withdrawal.Reason, Time: withdrawal.Time, SwitchOff: withdrawal.SwitchOff,
		Key: signed.Key, Signature: signed.Signature,
	})
	b.withdrawn[strings.TrimSuffix(file, ".withdrawn")] = true
	return nil
}

// addVersion reads the ZIP of the file with its signature (<zip>.sig), or, in an unsigned folder, without.
func (b *indexBuilder) addVersion(ctx context.Context, file string) error {
	data, err := fs.ReadFile(b.fsys, file)
	if err != nil {
		return err
	}
	pkg, err := ReadPackage(ctx, file, data)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	signed, err := b.signature(file, pkg, data)
	if err != nil {
		return err
	}
	statement := signed.Statement
	entry := b.pkg(pkg.Name)
	if entry.Kind != "" && entry.Kind != pkg.Kind {
		return fmt.Errorf("%s is a %s, another version of %s a %s", file, pkg.Kind, pkg.Name, entry.Kind)
	}
	entry.Kind = pkg.Kind
	if b.withdrawn[file] {
		return nil
	}
	build, err := b.build(file, pkg, data)
	if err != nil && len(b.folder.Builders) > 0 {
		return err
	}
	if err != nil { // without builders a lenient folder keeps the version without its build, as Index.Verify does
		if err := b.leniently(err); err != nil {
			return err
		}
	}
	entry.Versions = append(entry.Versions, IndexVersion{
		Version: statement.Version, Camus: statement.Camus, URL: file, Size: statement.Size,
		SHA256: statement.SHA256, Published: statement.Published, Key: signed.Key, Signature: signed.Signature,
		Build: build,
	})
	if n := b.newest[pkg.Name]; n == nil || newer(pkg.Version, n.Version) {
		b.newest[pkg.Name] = pkg
	}
	return nil
}

// signature is the signed statement of the ZIP of the file: its signature (<zip>.sig), checked and about the ZIP; in
// an unsigned folder, the statement made from the ZIP, published when the file was last changed, without a key.
func (b *indexBuilder) signature(file string, pkg *theme.Package, data []byte) (*Signature, error) {
	if b.folder.Unsigned {
		info, err := fs.Stat(b.fsys, file)
		if err != nil {
			return nil, err
		}
		return &Signature{Statement: NewStatement(UnsignedCatalog, pkg, data, info.ModTime())}, nil
	}
	var signed Signature
	if err := readJSON(b.fsys, file+".sig", &signed); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s has no signature (camus package sign)", file)
		}
		return nil, err
	}
	if err := checkSigned(signed.Statement.Check, signed.Verify, b.folder.Keys); err != nil {
		return nil, fmt.Errorf("%s.sig: %w", file, err)
	}
	if err := signed.Statement.Matches(pkg, data); err != nil {
		return nil, fmt.Errorf("%s.sig: %w", file, err)
	}
	if err := b.nameCatalog(signed.Statement.Catalog, file+".sig"); err != nil {
		return nil, err
	}
	return &signed, nil
}

// build is where the ZIP of the file was built (<zip>.build), checked and about the ZIP; nil where there is no build
// and the folder has no builders, and in an unsigned folder.
func (b *indexBuilder) build(file string, pkg *theme.Package, data []byte) (*IndexBuild, error) {
	if b.folder.Unsigned {
		return nil, nil
	}
	var signed SignedBuild
	if err := readJSON(b.fsys, file+".build", &signed); err != nil {
		if errors.Is(err, fs.ErrNotExist) && len(b.folder.Builders) == 0 {
			return nil, nil
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s: %w", file, ErrNoBuild)
		}
		return nil, err
	}
	keys := b.folder.Builders
	if len(keys) == 0 {
		keys = b.folder.Keys
	}
	if err := checkSigned(signed.Statement.Check, signed.Verify, keys); err != nil {
		return nil, fmt.Errorf("%s.build: %w", file, err)
	}
	if err := signed.Statement.Matches(pkg, data); err != nil {
		return nil, fmt.Errorf("%s.build: %w", file, err)
	}
	return indexBuild(&signed), nil
}

// addPage reads the page of a package (<name>.yaml).
func (b *indexBuilder) addPage(file string) error {
	name := strings.TrimSuffix(file, ".yaml")
	entry := b.packages[name]
	if entry == nil || entry.Kind == "" {
		return fmt.Errorf("%s is the page of %s, but the folder has no ZIP of it", file, name)
	}
	data, err := fs.ReadFile(b.fsys, file)
	if err != nil {
		return err
	}
	page, err := ParsePackagePage(data)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	for _, picture := range page.Pictures {
		if _, err := fs.Stat(b.fsys, picture); err != nil {
			return fmt.Errorf("%s: the picture %s is not in the folder", file, picture)
		}
	}
	entry.Pictures, entry.Tags, entry.Page = page.Pictures, page.Tags, page.Page
	for i := range entry.Versions {
		entry.Versions[i].Changes = page.Changes[entry.Versions[i].Version]
	}
	return nil
}

// finish sorts the index and gives each package the texts and the icon of its newest version offered.
func (b *indexBuilder) finish() (*Index, map[string][]byte, []string, error) {
	if b.index.Catalog == "" && !b.folder.Lenient {
		return nil, nil, nil, errors.New("the folder holds no signed package")
	}
	icons := map[string][]byte{}
	for name, entry := range b.packages {
		if entry.Kind == "" {
			if err := b.leniently(fmt.Errorf("%s: a withdrawal without the ZIP of any version of the package",
				name)); err != nil {
				return nil, nil, nil, err
			}
			continue
		}
		sortVersions(entry.Versions)
		sort.Slice(entry.Withdrawn, func(i, j int) bool {
			return newer(entry.Withdrawn[i].Version, entry.Withdrawn[j].Version)
		})
		if pkg := b.newest[name]; pkg != nil {
			entry.Title, entry.Description, entry.Translations = pkg.Title, pkg.Description, pkg.Translations
			entry.Author, entry.License, entry.Homepage = pkg.Author, pkg.License, pkg.Homepage
			if pkg.Icon != "" {
				icon := strings.TrimSuffix(FileName(name, pkg.Version), ".zip") + "-icon" + path.Ext(pkg.Icon)
				icons[icon], entry.Icon = pkg.Files[pkg.Icon], icon
			}
		}
		if entry.Title == "" {
			entry.Title = name
		}
		b.index.Packages = append(b.index.Packages, *entry)
	}
	sort.Slice(b.index.Packages, func(i, j int) bool { return b.index.Packages[i].Name < b.index.Packages[j].Name })
	sort.Strings(b.problems)
	return b.index, icons, b.problems, nil
}

// newer says whether the semantic version a is newer than b.
func newer(a, b string) bool {
	va, _ := semver.Parse(a)
	vb, _ := semver.Parse(b)
	return va.Compare(vb) > 0
}

// checkSigned checks a statement, and its signature with verify where keys are given.
func checkSigned(check func() error, verify func([]*PublicKey) error, keys []*PublicKey) error {
	if err := check(); err != nil || len(keys) == 0 {
		return err
	}
	return verify(keys)
}

// readJSON reads the file of fsys into target, refusing members target does not have.
func readJSON(fsys fs.FS, name string, target any) error {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}
