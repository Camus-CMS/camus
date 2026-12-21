package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/catalog"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/semver"
	"github.com/camus-cms/camus/internal/theme"
)

// The catalog (see docs/CATALOG.md): what the catalogs of the configuration offer, and installing a package of one into
// the working tree, where it goes live with the next publish like any change; and removing an extension or a theme no
// site uses. Only administrators do this: the templates of a package run in the origin of the editorial UI.

// catalogMaxAge is how long an index fetched counts as fresh: the view and an installation within it ask no catalog
// again.
const catalogMaxAge = time.Minute

func (a *API) registerCatalog(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/catalog", a.needTree(RoleAdmin, a.getCatalog))
	mux.HandleFunc("GET /_camus/api/catalog/image", a.needTree(RoleAdmin, a.catalogImage))
	mux.HandleFunc("GET /_camus/api/catalog/news", a.need(RoleAdmin, a.getCatalogNews))
	mux.HandleFunc("POST /_camus/api/catalog/install", a.needTree(RoleAdmin, a.installPackage))
	mux.HandleFunc("PUT /_camus/api/catalog/switched-off", a.need(RoleAdmin, a.switchPackage))
	mux.HandleFunc("POST /_camus/api/catalog/review", a.need(RoleAdmin, a.reviewCatalogPackage))
	mux.HandleFunc("GET /_camus/api/catalog/review", a.need(RoleAdmin, a.getCatalogReview))
	mux.HandleFunc("DELETE /_camus/api/extensions/{name}", a.needTree(RoleAdmin, a.removeExtension))
	mux.HandleFunc("DELETE /_camus/api/themes/{name}", a.needTree(RoleAdmin, a.removeTheme))
}

// packageOrigin is where a package of the working tree came from, as its package.yaml says (see catalog.Provenance).
type packageOrigin struct {
	Catalog   string   `json:"catalog,omitempty"`
	Source    string   `json:"source,omitempty"`
	Version   string   `json:"version,omitempty"`
	Installed string   `json:"installed,omitempty"`
	By        string   `json:"by,omitempty"`
	Unsigned  bool     `json:"unsigned,omitempty"` // from an unsigned folder
	Changed   []string `json:"changed,omitempty"`  // the files changed by hand since
	Error     string   `json:"error,omitempty"`    // package.yaml cannot be read
	// Build is where the version was built, where its catalog said so (see catalog.Build).
	Build *catalog.IndexBuild `json:"build,omitempty"`
	// Update and Withdrawn are the news of its catalog (see catalog_news.go), in the lists of the extensions and
	// themes: a newer version to install, why the version installed was withdrawn.
	Update    string `json:"update,omitempty"`
	Withdrawn string `json:"withdrawn,omitempty"`
	// SwitchedOff is there where its catalog switched the version installed off (see catalog_switchoff.go): the sites
	// that use it are served without it, unless an administrator switched it on again (its "on").
	SwitchedOff *catalog.SwitchedOff `json:"switched_off,omitempty"`
}

// installedPackage is what the working tree has of a package.
type installedPackage struct {
	Version string         `json:"version"`
	Origin  *packageOrigin `json:"origin,omitempty"` // nil: installed by hand (uploaded, or written as files)
	// Update is a newer version its catalog offers that suits this Camus; Withdrawn the reason its catalog withdrew
	// the version installed (both in the view of the catalog).
	Update    string `json:"update,omitempty"`
	Withdrawn string `json:"withdrawn,omitempty"`
	// SwitchedOff is there where the catalog switched the version installed off (see catalog_switchoff.go).
	SwitchedOff *catalog.SwitchedOff `json:"switched_off,omitempty"`

	provenance *catalog.Provenance
}

// packageDir is the directory of a package in the working tree.
func packageDir(kind theme.Kind, name string) string { return kind.Dir(name) }

// installed reads what the working tree has of the package of the kind and name; nil when it is not there.
func (a *API) installed(ctx context.Context, kind theme.Kind, name string) (*installedPackage, error) {
	dir := packageDir(kind, name)
	files := map[string][]byte{}
	err := resource.WalkFiles(ctx, a.Guarded, dir, func(resourcePath string) error {
		loaded, err := a.Guarded.Get(ctx, resourcePath)
		if err != nil {
			return err
		}
		files[strings.TrimPrefix(resourcePath, dir+"/")] = loaded.Data
		return nil
	})
	if err != nil || len(files) == 0 {
		return nil, err
	}
	var manifest struct {
		Version string `yaml:"version"`
	}
	_ = yaml.Unmarshal(files[kind.Manifest()], &manifest) // a broken manifest has no version; its list says why
	out := &installedPackage{Version: manifest.Version}
	if data, ok := files[theme.PackageFile]; ok {
		delete(files, theme.PackageFile)
		out.Origin = &packageOrigin{}
		if out.provenance, err = catalog.ParseProvenance(data); err != nil {
			out.Origin.Error = err.Error()
		} else {
			p := out.provenance
			out.Origin = &packageOrigin{
				Catalog: p.Catalog, Source: p.Source, Version: p.Version, Installed: p.Installed, By: p.InstalledBy,
				Unsigned: p.Unsigned, Changed: p.Changed(files), Build: p.Build,
			}
		}
	}
	return out, nil
}

// origin is where the package in dir came from; nil when it was installed by hand.
func (a *API) origin(ctx context.Context, kind theme.Kind, name string) (*packageOrigin, error) {
	switch ok, err := a.Guarded.Exists(ctx, path.Join(packageDir(kind, name), theme.PackageFile)); {
	case err != nil || !ok:
		return nil, err
	}
	installed, err := a.installed(ctx, kind, name)
	if err != nil || installed == nil {
		return nil, err
	}
	if news := a.newsAbout(kind, name); news != nil && installed.Origin.Error == "" {
		installed.Origin.Update, installed.Origin.Withdrawn = news.Update, news.Withdrawn
	}
	if installed.Origin.Error == "" {
		installed.Origin.SwitchedOff = a.switchedOffFor(kind, name, installed.provenance)
	}
	return installed.Origin, nil
}

type catalogView struct {
	// Camus is the version of this Camus, which decides whether a package suits it; "": not known, nothing is checked.
	Camus   string          `json:"camus"`
	Sources []catalogSource `json:"sources"`
}

type catalogSource struct {
	Address  string           `json:"address"`            // of its index, or its folder, as the configuration names it
	Unsigned bool             `json:"unsigned,omitempty"` // a folder whose packages are not signed
	Catalog  string           `json:"catalog,omitempty"`  // the name its index gives
	Fetched  string           `json:"fetched,omitempty"`
	Error    string           `json:"error,omitempty"`    // why it could not be fetched at the last try
	Problems []string         `json:"problems,omitempty"` // what of its index was left out
	Packages []catalogPackage `json:"packages"`
}

type catalogPackage struct {
	catalog.IndexPackage
	Versions []catalogVersion `json:"versions"`
	// Newest is the newest version that may be installed: a release (no pre-release) that suits this Camus, was not
	// withdrawn and has been in the catalog for its minimum age.
	Newest string `json:"newest,omitempty"`
	// Next is a newer version that would be the newest but for its minimum age, and when it has been there for it.
	Next      *nextVersion      `json:"next,omitempty"`
	Installed *installedPackage `json:"installed,omitempty"`
}

// nextVersion is a version that waits for its minimum age (see catalog.Client.AvailableAt).
type nextVersion struct {
	Version   string `json:"version"`
	Available string `json:"available"` // RFC 3339 in UTC
}

type catalogVersion struct {
	catalog.IndexVersion
	Suits     *bool  `json:"suits"`               // whether it suits this Camus; null: not known
	Withdrawn string `json:"withdrawn,omitempty"` // the reason it was withdrawn
	// Available is when it has been in the catalog for its minimum age, where that is still to come (RFC 3339 in UTC):
	// until then it is installed only by its number, after asking.
	Available string `json:"available,omitempty"`
	// Review is what the AI service found in it, where it reviewed it (see catalog_review.go).
	Review *reviewSummary `json:"review,omitempty"`
}

// getCatalog: GET /catalog, what the catalogs offer, as far as their keys vouch for it, and what of it is installed.
// Its news are kept (see catalog_news.go).
func (a *API) getCatalog(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	if a.Catalog == nil {
		writeJSON(w, http.StatusOK, catalogView{Sources: []catalogSource{}})
		return
	}
	view, err := a.catalogView(r.Context(), catalogMaxAge)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.keepSwitchOffs(r.Context(), view)
	a.keepNews(view)
	writeJSON(w, http.StatusOK, view)
}

// catalogView is what the catalogs offer, each asked again where what it said is older than maxAge, and what of it is
// installed.
func (a *API) catalogView(ctx context.Context, maxAge time.Duration) (*catalogView, error) {
	view := &catalogView{Camus: a.Catalog.Camus, Sources: []catalogSource{}}
	reviews := a.reviews(ctx)
	for i := range a.Catalog.Sources {
		offer := a.Catalog.Offer(ctx, &a.Catalog.Sources[i], maxAge)
		source := catalogSource{
			Address: offer.Source.Address(), Unsigned: offer.Source.Unsigned, Problems: offer.Problems,
			Packages: []catalogPackage{},
		}
		if !offer.Fetched.IsZero() {
			source.Fetched = offer.Fetched.UTC().Format(time.RFC3339)
		}
		if offer.Err != nil {
			source.Error = offer.Err.Error()
		}
		if offer.Index != nil {
			source.Catalog = offer.Index.Catalog
			for _, pkg := range offer.Index.Packages {
				p, err := a.describePackage(ctx, offer.Source, offer.Index.Catalog, pkg, reviews)
				if err != nil {
					return nil, err
				}
				source.Packages = append(source.Packages, p)
			}
		}
		view.Sources = append(view.Sources, source)
	}
	return view, nil
}

// describePackage is a package of the catalog of the source with what suits this Camus, what waits for its minimum
// age, what the reviews (by the hash of a ZIP; nil: none) found in its versions and what of it is installed.
func (a *API) describePackage(
	ctx context.Context,
	source *catalog.Source,
	catalogName string,
	pkg catalog.IndexPackage,
	reviews map[string]reviewSummary,
) (catalogPackage, error) {
	out := catalogPackage{IndexPackage: pkg, Versions: []catalogVersion{}}
	waiting := a.waiting(ctx, source, &pkg)
	for _, version := range pkg.Versions {
		cv := catalogVersion{IndexVersion: version}
		if suits, checked := catalog.Suits(version.Camus, a.Catalog.Camus); checked {
			cv.Suits = &suits
		}
		if withdrawal := pkg.Withdrawal(version.Version); withdrawal != nil {
			cv.Withdrawn = withdrawal.Reason
		}
		if available, ok := waiting[version.Version]; ok {
			cv.Available = available.UTC().Format(time.RFC3339)
		}
		if summary, ok := reviews[version.SHA256]; ok {
			cv.Review = &summary
		}
		out.Versions = append(out.Versions, cv)
	}
	out.Newest = newestInstallable(&pkg, a.Catalog.Camus, waiting)
	if next := newestInstallable(&pkg, a.Catalog.Camus, nil); next != "" && next != out.Newest {
		out.Next = &nextVersion{Version: next, Available: waiting[next].UTC().Format(time.RFC3339)}
	}
	installed, err := a.installed(ctx, pkg.Kind, pkg.Name)
	if err != nil || installed == nil {
		return out, err
	}
	out.Installed = installed
	if p := installed.provenance; p != nil && p.Catalog == catalogName {
		if withdrawal := pkg.Withdrawal(p.Version); withdrawal != nil {
			installed.Withdrawn = withdrawal.Reason
		}
		installed.SwitchedOff = a.switchedOffFor(pkg.Kind, pkg.Name, p)
		if out.Newest != "" && newerVersion(out.Newest, installed.Version) {
			installed.Update = out.Newest
		}
	}
	return out, nil
}

// newestInstallable is the newest version of the package that may be installed without asking for it by its number:
// a release (no pre-release) that suits the version of Camus, was not withdrawn and does not wait for its minimum age
// (waiting, see API.waiting); "" for none.
func newestInstallable(pkg *catalog.IndexPackage, camus string, waiting map[string]time.Time) string {
	for _, version := range pkg.Versions { // the newest first
		parsed, err := semver.Parse(version.Version)
		if err != nil || len(parsed.Pre) > 0 || pkg.Withdrawal(version.Version) != nil {
			continue
		}
		if _, waits := waiting[version.Version]; waits {
			continue
		}
		if suits, _ := catalog.Suits(version.Camus, camus); suits {
			return version.Version
		}
	}
	return ""
}

// waiting are the versions of the package of the source that have not been offered by it for its minimum age yet,
// each with when they will have been.
func (a *API) waiting(ctx context.Context, source *catalog.Source, pkg *catalog.IndexPackage) map[string]time.Time {
	waiting := map[string]time.Time{}
	now := time.Now()
	for i := range pkg.Versions {
		version := &pkg.Versions[i]
		if available := a.Catalog.AvailableAt(ctx, source, pkg.Name, version); available.After(now) {
			waiting[version.Version] = available
		}
	}
	return waiting
}

// newerVersion says whether a is a newer semantic version than b; a b that is none is older than every version.
func newerVersion(a, b string) bool {
	va, err := semver.Parse(a)
	if err != nil {
		return false
	}
	vb, err := semver.Parse(b)
	return err != nil || va.Compare(vb) > 0
}

type installRequest struct {
	Source  string `json:"source"`  // the address of the index or the folder, as the configuration names it
	Name    string `json:"name"`    // of the package
	Version string `json:"version"` // "": the newest that may be installed (see newestInstallable)
	// SHA256 is the hash of the ZIP of the version that was shown, which the catalog must still offer: a consent is to
	// that package, not to whatever the catalog offers under its name and number by the time it is installed. Required
	// with Confirm.
	SHA256 string `json:"sha256"`
	// Confirm replaces what asks first: an older version, files changed by hand, a package installed by hand or from
	// another catalog, a version that waits for its minimum age, one its AI review found harm in, and one that changes
	// pages or leaves pages that would fail at publishing (see migrationReasons).
	Confirm bool `json:"confirm"`
}

// installPackage: POST /catalog/install {"source", "name", "version", "sha256"} downloads the version of the package,
// checks it against its signed statement (its size, its hash, its name, kind and version), that it was not withdrawn,
// that it suits this Camus and that it is the package shown (sha256), unpacks it within the limits of an upload, loads
// it as a trial and checks it with every site that uses it; and only then writes it with its provenance (package.yaml)
// into the working tree, in place of what was there, and migrates the pages of those sites (see migrate.go). Where that
// asks first (see installRequest.Confirm), among it a version that waits for the minimum age of its catalog, one its
// AI review found harm in and one that changes pages, it answers 409 with the reasons and the hash it would install.
func (a *API) installPackage(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	in := a.installation(w, r)
	if in == nil {
		return
	}
	if status, err := a.packageNameTaken(r.Context(), in.pkg.Kind, in.pkg.Name); err != nil {
		writeErr(w, status, err)
		return
	}
	current, err := a.installed(r.Context(), in.pkg.Kind, in.pkg.Name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if current != nil && current.provenance != nil && len(current.Origin.Changed) == 0 &&
		current.provenance.Catalog == in.catalog && current.provenance.SHA256 == in.version.SHA256 {
		writeJSON(w, http.StatusOK, map[string]any{
			"name": in.pkg.Name, "kind": in.pkg.Kind, "version": in.version.Version, "catalog": in.catalog,
			"unchanged": true,
		})
		return
	}
	reasons := confirmReasons(current, in.catalog, in.version.Version)
	if young := a.youngReason(r.Context(), in); young != "" {
		reasons = append(reasons, young)
	}
	if harm := a.harmReason(r.Context(), in); harm != "" {
		reasons = append(reasons, harm)
	}
	data, err := a.Catalog.Download(r.Context(), in.source, in.version)
	if err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Errorf("the package cannot be downloaded: %w", err))
		return
	}
	files, loaded, err := readCatalogPackage(r.Context(), in.pkg, data)
	if err == nil {
		err = in.signed().Statement.Matches(loaded, data)
	}
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity,
			fmt.Errorf("the package of the catalog cannot be installed: %w", err))
		return
	}
	users, ok := a.checkUpload(w, r, loaded, files)
	if !ok {
		return
	}
	migration, err := a.migrationReasons(r.Context(), packageDir(loaded.Kind, loaded.Name), users, files)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if reasons = append(reasons, migration...); len(reasons) > 0 && !in.confirm {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "installing asks first: " + strings.Join(reasons, "; "), "code": "confirm", "reasons": reasons,
			"installed": current, "version": in.version.Version, "sha256": in.version.SHA256,
		})
		return
	}
	if err := a.writePackage(r, who, in, current, files); err != nil {
		a.fail(w, r, err)
		return
	}
	a.renewNews(r.Context(), in)
	out := map[string]any{
		"name": in.pkg.Name, "kind": in.pkg.Kind, "title": loaded.Title, "version": in.version.Version,
		"catalog": in.catalog, "sha256": in.version.SHA256, "files": len(files),
	}
	in.nameKey(out)
	if current != nil {
		out["previous"] = current.Version
	}
	a.migrated(r, who, loaded, users, out)
	writeJSON(w, http.StatusCreated, out)
}

// installation is a version of a package of a catalog that a request asks to install.
type installation struct {
	source  *catalog.Source
	catalog string // its name, as its index gives it
	pkg     *catalog.IndexPackage
	version *catalog.IndexVersion
	confirm bool
}

// signed is the statement of the version, with its signature.
func (in *installation) signed() *catalog.Signature { return in.pkg.Signed(in.catalog, in.version) }

// nameKey names the key that signed the version in the details, or that it is unsigned.
func (in *installation) nameKey(details map[string]any) {
	if in.version.Key == "" {
		details["unsigned"] = true
	} else {
		details["key"] = in.version.Key
	}
}

// installation reads the request to install a package, and finds its version in the catalog: one that was not
// withdrawn and suits this Camus. Otherwise it answers, and returns nil.
func (a *API) installation(w http.ResponseWriter, r *http.Request) *installation {
	var req installRequest
	if !a.readCatalogRequest(w, r, &req) {
		return nil
	}
	return a.versionAsked(w, r, req)
}

// readCatalogRequest reads the body of a request about a version of a package of a catalog into req; where there is
// no catalog, or the body is none, it answers and returns false.
func (a *API) readCatalogRequest(w http.ResponseWriter, r *http.Request, req any) bool {
	if a.Catalog == nil || len(a.Catalog.Sources) == 0 {
		writeErr(w, http.StatusNotFound, errors.New("no catalog is configured (catalog.sources)"))
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(req); err != nil {
		writeErr(w, http.StatusBadRequest,
			errors.New(`body must be {"source": "<address>", "name": "<name>", "version": "<version>"}`))
		return false
	}
	return true
}

// versionAsked finds the version of the package the request names in its catalog: one that was not withdrawn and
// suits this Camus. Otherwise it answers, and returns nil.
func (a *API) versionAsked(w http.ResponseWriter, r *http.Request, req installRequest) *installation {
	source := a.Catalog.Source(req.Source)
	if source == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("no catalog of the address %q is configured", req.Source))
		return nil
	}
	offer := a.Catalog.Offer(r.Context(), source, catalogMaxAge)
	if offer.Err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Errorf("the catalog cannot be reached: %w", offer.Err))
		return nil
	}
	in := &installation{source: source, catalog: offer.Index.Catalog, confirm: req.Confirm}
	if in.pkg = offer.Index.Package(req.Name); in.pkg == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("the catalog %s has no package %q", in.catalog, req.Name))
		return nil
	}
	version := req.Version
	if version == "" {
		waiting := a.waiting(r.Context(), source, in.pkg)
		if version = newestInstallable(in.pkg, a.Catalog.Camus, waiting); version == "" {
			writeErr(w, http.StatusNotFound, fmt.Errorf("no version of %s suits this Camus, or each waits for the "+
				"minimum age of its catalog", in.pkg.Name))
			return nil
		}
	}
	if withdrawal := in.pkg.Withdrawal(version); withdrawal != nil {
		writeErr(w, http.StatusUnprocessableEntity, fmt.Errorf("%s %s was withdrawn: %s", in.pkg.Name, version,
			withdrawal.Reason))
		return nil
	}
	if in.version = in.pkg.Version(version); in.version == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("the catalog %s has no version %q of %s", in.catalog, version,
			in.pkg.Name))
		return nil
	}
	if suits, checked := catalog.Suits(in.version.Camus, a.Catalog.Camus); checked && !suits {
		writeErr(w, http.StatusUnprocessableEntity, fmt.Errorf("%w: %s %s is for Camus %s, this is %s",
			catalog.ErrUnsuitable, in.pkg.Name, version, in.version.Camus, a.Catalog.Camus))
		return nil
	}
	switch {
	case req.SHA256 != "" && req.SHA256 != in.version.SHA256:
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": fmt.Sprintf("the catalog %s now offers %s %s as another package than the one shown (its ZIP "+
				"has the hash %s); look at it again", in.catalog, in.pkg.Name, version, in.version.SHA256),
			"code": "changed", "sha256": in.version.SHA256,
		})
		return nil
	case req.Confirm && req.SHA256 == "":
		writeErr(w, http.StatusBadRequest, errors.New("a confirmation names the package it agrees to: "+
			`"sha256", the hash of its ZIP, as the catalog or the answer that asked first gave it`))
		return nil
	}
	return in
}

// youngReason says why installing the version asks first where it waits for the minimum age of its catalog; "" where
// it does not.
func (a *API) youngReason(ctx context.Context, in *installation) string {
	available := a.Catalog.AvailableAt(ctx, in.source, in.pkg.Name, in.version)
	if !available.After(time.Now()) {
		return ""
	}
	return fmt.Sprintf("%s is new in the catalog %s: it is offered as an update only from %s, after the minimum "+
		"age of the catalog, so that the catalog can withdraw it before it spreads", in.version.Version, in.catalog,
		available.UTC().Format(time.RFC3339))
}

// writePackage writes the files of the installation with its provenance in place of what the working tree has, once
// the audit has heard of it.
func (a *API) writePackage(
	r *http.Request,
	who *authz.Principal,
	in *installation,
	current *installedPackage,
	files map[string][]byte,
) error {
	provenance, err := catalog.NewProvenance(
		in.source.Address(), in.signed(), in.version.Build, files, who.User, time.Now()).Marshal()
	if err != nil {
		return err
	}
	details := map[string]any{
		"catalog": in.catalog, "source": in.source.Address(), "version": in.version.Version,
		"sha256": in.version.SHA256,
	}
	in.nameKey(details)
	if build := in.version.Build; build != nil {
		details["repository"], details["revision"], details["builder"] = build.Repository, build.Revision, build.Key
	}
	if current != nil {
		details["previous"] = current.Version
	}
	event := audit.Event{
		Action: audit.ActionPackageInstall, Target: map[string]string{"kind": string(in.pkg.Kind), "name": in.pkg.Name},
		Details: details,
	}
	if err := audit.Record(r.Context(), a.Audit, event); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	written := maps.Clone(files)
	written[theme.PackageFile] = provenance
	if err := a.replaceDir(r.Context(), packageDir(in.pkg.Kind, in.pkg.Name), written); err != nil {
		return err
	}
	langpack.Forget() // a language pack shows at once
	a.Log.InfoContext(r.Context(), "package installed", "kind", in.pkg.Kind, "name", in.pkg.Name,
		"version", in.version.Version, "catalog", in.catalog, "key", in.version.Key, "user", who.User)
	return nil
}

// readCatalogPackage unpacks the ZIP of the package of a catalog as an upload is unpacked, and loads it as a trial.
func readCatalogPackage(
	ctx context.Context,
	pkg *catalog.IndexPackage,
	data []byte,
) (map[string][]byte, *theme.Package, error) {
	_, files, err := theme.ReadZip(data, theme.DefaultZipLimits, pkg.Kind)
	if err != nil {
		return nil, nil, err
	}
	loaded, err := theme.LoadPackage(ctx, pkg.Kind, pkg.Name, files)
	return files, loaded, err
}

// confirmReasons say why installing the version of the catalog in place of what is installed asks first; none when
// nothing is installed.
func confirmReasons(current *installedPackage, catalogName, version string) []string {
	if current == nil {
		return nil
	}
	var reasons []string
	switch provenance := current.provenance; {
	case current.Origin == nil:
		reasons = append(reasons, fmt.Sprintf("the version installed (%s) was installed by hand, not from a catalog",
			current.Version))
	case provenance == nil:
		reasons = append(reasons, "where the version installed came from cannot be read: "+current.Origin.Error)
	case provenance.Catalog != catalogName:
		reasons = append(reasons, fmt.Sprintf("the version installed (%s) came from the catalog %s", current.Version,
			provenance.Catalog))
	}
	if newerVersion(current.Version, version) {
		reasons = append(reasons, fmt.Sprintf("%s is older than the version installed, %s", version, current.Version))
	}
	if current.Origin != nil && len(current.Origin.Changed) > 0 {
		reasons = append(reasons, "files were changed by hand since it was installed: "+
			strings.Join(current.Origin.Changed, ", "))
	}
	return reasons
}

// packageNameTaken says whether the name of a package of the kind is not to be installed: the built-in theme, or a
// theme an extension brings (a name of /themes would hide it).
func (a *API) packageNameTaken(ctx context.Context, kind theme.Kind, name string) (int, error) {
	if kind != theme.KindTheme {
		return 0, nil
	}
	if name == theme.Builtin {
		return http.StatusUnprocessableEntity, fmt.Errorf("%q is the name of the built-in theme", name)
	}
	if _, ext, err := theme.FindTheme(ctx, a.Guarded, name); err == nil && ext != "" {
		return http.StatusConflict, fmt.Errorf("the extension %s brings a theme %q already", ext, name)
	}
	return 0, nil
}

// checkUpload checks a package, uploaded or from a catalog, before it is written in place of what the working tree
// has, and answers when it is not to be: the themes an extension brings must not have the name of another theme (409),
// and no site that uses the package may get a problem it does not have now (422, with the problems). It returns the
// sites that use the package.
func (a *API) checkUpload(
	w http.ResponseWriter, r *http.Request, pkg *theme.Package, files map[string][]byte,
) ([]string, bool) {
	var users []string
	switch pkg.Kind {
	case theme.KindExtension:
		for _, themeName := range pkg.Themes {
			owner, err := a.themeOwner(r.Context(), themeName, pkg.Name)
			if err != nil {
				a.fail(w, r, err)
				return nil, false
			}
			if owner != "" {
				writeErr(w, http.StatusConflict, fmt.Errorf("the extension brings the theme %q, which %s has "+
					"already; themes need names of their own", themeName, owner))
				return nil, false
			}
		}
		used, err := a.siteExtensions(r)
		if err != nil {
			a.fail(w, r, err)
			return nil, false
		}
		users = used[pkg.Name]
	case theme.KindTheme:
		for _, contentSite := range a.admittedSites(authz.PrincipalFrom(r.Context())) {
			// a broken _site.yaml uses no theme here; publishing the site says what is wrong with it
			if cfg, err := theme.LoadSiteConfig(r.Context(), a.Guarded, contentSite); err == nil &&
				cfg.ThemeName() == pkg.Name {
				users = append(users, contentSite.Name)
			}
		}
	}
	problems, err := a.newSiteProblems(r, packageDir(pkg.Kind, pkg.Name), users, files)
	if err != nil {
		a.fail(w, r, err)
		return nil, false
	}
	if len(problems) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": fmt.Sprintf("the sites that use the %s cannot use this version: %s", pkg.Kind,
				strings.Join(problems, "; ")),
			"problems": problems,
		})
		return nil, false
	}
	return users, true
}

// migrated migrates the pages of the sites that use a package (users) after it was written (see migrateSites), and
// adds to the answer out how many pages and drafts changed.
func (a *API) migrated(r *http.Request, who *authz.Principal, pkg *theme.Package, users []string, out map[string]any) {
	pages, drafts, err := a.migrateSites(r.Context(), who, users, fmt.Sprintf("%s %s %s", pkg.Kind, pkg.Name,
		pkg.Version))
	if err != nil {
		a.Log.WarnContext(r.Context(), "the pages cannot be migrated", "package", pkg.Name, "error", err)
	}
	if pages+drafts > 0 {
		out["migrated"] = map[string]int{"pages": pages, "drafts": drafts}
	}
}

// removeExtension: DELETE /extensions/{name} removes the extension from the working tree, unless a site uses it (409,
// with the sites). Live it goes with the next publish.
func (a *API) removeExtension(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	name := r.PathValue("name")
	if !theme.ValidName(name) {
		writeErr(w, http.StatusBadRequest, errors.New("invalid extension name (a-z, 0-9, - and _)"))
		return
	}
	used, err := a.siteExtensions(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.removePackage(w, r, who, theme.KindExtension, name, used[name])
}

// removeTheme: DELETE /themes/{name} removes the theme of /themes from the working tree, unless a site uses it (409,
// with the sites). A theme an extension brings goes with the extension.
func (a *API) removeTheme(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	name := r.PathValue("name")
	if !theme.ValidName(name) || name == theme.Builtin {
		writeErr(w, http.StatusBadRequest, errors.New("invalid theme name (the built-in theme stays)"))
		return
	}
	switch ok, err := a.Guarded.Exists(r.Context(), path.Join("/themes", name, "theme.yaml")); {
	case err != nil:
		a.fail(w, r, err)
		return
	case !ok:
		if _, ext, err := theme.FindTheme(r.Context(), a.Guarded, name); err == nil && ext != "" {
			writeErr(w, http.StatusConflict, fmt.Errorf("the theme %s comes with the extension %s; it goes with it",
				name, ext))
			return
		}
	}
	used, err := a.siteThemes(r)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	a.removePackage(w, r, who, theme.KindTheme, name, used[name])
}

// removePackage removes the package of the kind and name from the working tree, unless sites use it.
func (a *API) removePackage(
	w http.ResponseWriter,
	r *http.Request,
	who *authz.Principal,
	kind theme.Kind,
	name string,
	usedBy []string,
) {
	current, err := a.installed(r.Context(), kind, name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if current == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("no %s %s is installed", kind, name))
		return
	}
	if len(usedBy) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": fmt.Sprintf("the %s %s is used by %s; choose another first", kind, name,
				strings.Join(usedBy, ", ")),
			"used_by": usedBy,
		})
		return
	}
	details := map[string]any{"version": current.Version}
	if current.provenance != nil {
		details["catalog"] = current.provenance.Catalog
	}
	event := audit.Event{
		Action: audit.ActionPackageRemove, Target: map[string]string{"kind": string(kind), "name": name},
		Details: details,
	}
	if err := audit.Record(r.Context(), a.Audit, event); err != nil {
		a.fail(w, r, fmt.Errorf("audit: %w", err))
		return
	}
	if err := a.replaceDir(r.Context(), packageDir(kind, name), nil); err != nil {
		a.fail(w, r, err)
		return
	}
	a.pruneDirs(r.Context(), packageDir(kind, name))
	langpack.Forget()
	a.setNews(string(kind)+"/"+name, packageNews{}, false)
	a.Log.InfoContext(r.Context(), "package removed", "kind", kind, "name", name, "version", current.Version,
		"user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "kind": kind, "version": current.Version})
}

// catalogImage: GET /catalog/image?source=<address>&url=<address of the picture> is a picture or an icon of a package
// the source offers, by the address its index gives it: from its folder, or fetched by the editorial server and kept
// for a while, so that the browser asks no catalog itself. Only what the index names is served.
func (a *API) catalogImage(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	if a.Catalog == nil {
		writeErr(w, http.StatusNotFound, errors.New("no catalog is configured (catalog.sources)"))
		return
	}
	query := r.URL.Query()
	source := a.Catalog.Source(query.Get("source"))
	if source == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("no catalog of the address %q is configured", query.Get("source")))
		return
	}
	data, contentType, err := a.Catalog.Image(r.Context(), source, query.Get("url"))
	switch {
	case errors.Is(err, catalog.ErrNotOffered):
		writeErr(w, http.StatusNotFound, err)
		return
	case err != nil:
		writeErr(w, http.StatusBadGateway, fmt.Errorf("the picture cannot be fetched: %w", err))
		return
	}
	header := w.Header()
	header.Set("Content-Type", contentType)
	header.Set("X-Content-Type-Options", "nosniff")
	// an SVG is a document: opened by itself, it neither runs a script nor loads anything
	header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	header.Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(data) //nolint:gosec // G705: its type, nosniff and a sandbox
}
