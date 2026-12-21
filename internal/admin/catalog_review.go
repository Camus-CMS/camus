package admin

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/theme"
)

// The AI review of the packages of the catalogs (see ai.ReviewPackage): an administrator has the AI service read the
// code of a version before installing it, and sees what it found with the lines it cites. What it found is kept by the
// hash of the ZIP beside the releases, so that every administrator sees it in the catalog, and installing a version
// the review found harm in asks first. A review that finds nothing is a hint, not a promise: it takes the place of
// neither the signature of the catalog, nor its minimum age, nor the sandbox of the plugins.

// The objects of the reviews in the store beside the releases: one per hash of a ZIP, and an index of what they found.
const (
	reviewDir      = "catalog-reviews"
	reviewIndexKey = reviewDir + "/index.json"
)

// reviewKey is the key of the review of the ZIP with the hash.
func reviewKey(hash string) string { return reviewDir + "/" + hash + ".json" }

// sha256Hex is the hash of a ZIP, as the catalogs give it.
var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// errNoReviewer: the review needs the AI service.
var errNoReviewer = errors.New("no AI service is configured (ai.plugin)")

// reviewSummary is what a review found, as the catalog shows it beside the version.
type reviewSummary struct {
	High     int    `json:"high"`
	Medium   int    `json:"medium"`
	Low      int    `json:"low"`
	Dropped  int    `json:"dropped,omitempty"` // findings whose citation the files do not hold
	Reviewed string `json:"reviewed"`          // RFC 3339 in UTC
	By       string `json:"by"`
	Model    string `json:"model,omitempty"`
}

// storedReview is a review of a version of a package of a catalog, as it is kept.
type storedReview struct {
	Kind    theme.Kind        `json:"kind"`
	Name    string            `json:"name"`
	Version string            `json:"version"`
	Catalog string            `json:"catalog"`
	SHA256  string            `json:"sha256"`
	Lang    string            `json:"lang"` // of the titles and explanations
	Summary reviewSummary     `json:"summary"`
	Review  *ai.PackageReview `json:"review"`
}

// reviewRequest is the body of POST /catalog/review: the version, as for its installation, and the language of the
// one who asks.
type reviewRequest struct {
	installRequest
	Lang string `json:"lang"`
}

// reviewCatalogPackage: POST /catalog/review {"source", "name", "version", "sha256", "lang"} has the AI service review
// the version of the package: it is downloaded and checked against its signed statement as for an installation, and
// read by the service in parts (see ai.ReviewPackage). The findings are kept, the audit records the review, and the
// answer is what it found.
func (a *API) reviewCatalogPackage(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if a.AI == nil {
		writeErr(w, http.StatusNotFound, errNoReviewer)
		return
	}
	var req reviewRequest
	if !a.readCatalogRequest(w, r, &req) {
		return
	}
	if len(req.Lang) > 8 {
		writeErr(w, http.StatusBadRequest, errors.New("invalid lang"))
		return
	}
	in := a.versionAsked(w, r, req.installRequest)
	if in == nil {
		return
	}
	ctx := r.Context()
	data, err := a.Catalog.Download(ctx, in.source, in.version)
	if err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Errorf("the package cannot be downloaded: %w", err))
		return
	}
	files, loaded, err := readCatalogPackage(ctx, in.pkg, data)
	if err == nil {
		err = in.signed().Statement.Matches(loaded, data)
	}
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity,
			fmt.Errorf("the package of the catalog cannot be reviewed: %w", err))
		return
	}
	a.allowLong(w, ai.MaxReviewParts)
	lang := cmp.Or(req.Lang, "en")
	use := ai.Use{User: who.User, Function: ai.Review, Path: in.pkg.Name + "@" + in.version.Version}
	review, err := a.AI.ReviewPackage(ctx, use, files, lang)
	if errors.Is(err, ai.ErrTooLarge) {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	if err != nil {
		a.failAI(w, r, err)
		return
	}
	stored := &storedReview{
		Kind: in.pkg.Kind, Name: in.pkg.Name, Version: in.version.Version, Catalog: in.catalog,
		SHA256: in.version.SHA256, Lang: lang, Review: review,
		Summary: reviewSummary{
			High: review.Count(ai.SeverityHigh), Medium: review.Count(ai.SeverityMedium),
			Low: review.Count(ai.SeverityLow), Dropped: review.Dropped, By: who.User, Model: review.Model,
			Reviewed: time.Now().UTC().Format(time.RFC3339),
		},
	}
	if err := a.recordReview(ctx, stored); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.keepReview(ctx, stored); err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(ctx, "package reviewed", "kind", stored.Kind, "name", stored.Name, "version", stored.Version,
		"catalog", stored.Catalog, "high", stored.Summary.High, "medium", stored.Summary.Medium,
		"low", stored.Summary.Low, "dropped", stored.Summary.Dropped, "user", who.User)
	writeJSON(w, http.StatusOK, stored)
}

// recordReview records the review in the audit.
func (a *API) recordReview(ctx context.Context, stored *storedReview) error {
	event := audit.Event{
		Action: audit.ActionPackageReview, Target: map[string]string{"kind": string(stored.Kind), "name": stored.Name},
		Details: map[string]any{
			"catalog": stored.Catalog, "version": stored.Version, "sha256": stored.SHA256,
			"model": stored.Summary.Model, "high": stored.Summary.High, "medium": stored.Summary.Medium,
			"low": stored.Summary.Low, "dropped": stored.Summary.Dropped,
		},
	}
	if err := audit.Record(ctx, a.Audit, event); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	return nil
}

// keepReview writes the review into the store beside the releases, and what it found into their index; nothing where
// there is no store.
func (a *API) keepReview(ctx context.Context, stored *storedReview) error {
	if a.CatalogReviews == nil {
		return nil
	}
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}
	if err := a.CatalogReviews.Put(ctx, reviewKey(stored.SHA256), append(data, '\n')); err != nil {
		return fmt.Errorf("the review: %w", err)
	}
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	index, err := a.reviewIndex(ctx)
	if err != nil {
		return err
	}
	index[stored.SHA256] = stored.Summary
	if data, err = json.MarshalIndent(index, "", "  "); err != nil {
		return err
	}
	if err := a.CatalogReviews.Put(ctx, reviewIndexKey, append(data, '\n')); err != nil {
		return fmt.Errorf("the reviews: %w", err)
	}
	return nil
}

// reviewIndex is what the reviews kept found, by the hash of the ZIP; empty where none are kept.
func (a *API) reviewIndex(ctx context.Context) (map[string]reviewSummary, error) {
	index := map[string]reviewSummary{}
	if a.CatalogReviews == nil {
		return index, nil
	}
	object, err := a.CatalogReviews.Get(ctx, reviewIndexKey)
	if errors.Is(err, objectstore.ErrNotFound) {
		return index, nil
	}
	if err == nil {
		err = json.Unmarshal(object.Data, &index)
	}
	if err != nil {
		return nil, fmt.Errorf("the reviews: %w", err)
	}
	return index, nil
}

// reviews is reviewIndex for a view: where it cannot be read, the view shows no reviews and the log says why.
func (a *API) reviews(ctx context.Context) map[string]reviewSummary {
	index, err := a.reviewIndex(ctx)
	if err != nil {
		a.Log.ErrorContext(ctx, "the reviews of the catalog packages cannot be read", "err", err)
		return map[string]reviewSummary{}
	}
	return index
}

// getCatalogReview: GET /catalog/review?sha256=<hash>, the review kept of the ZIP with the hash.
func (a *API) getCatalogReview(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	hash := r.URL.Query().Get("sha256")
	if !sha256Hex.MatchString(hash) {
		writeErr(w, http.StatusBadRequest, errors.New("sha256 must be the hash of a ZIP, as the catalog gives it"))
		return
	}
	if a.CatalogReviews == nil {
		writeErr(w, http.StatusNotFound, errors.New("no review of the package is kept"))
		return
	}
	object, err := a.CatalogReviews.Get(r.Context(), reviewKey(hash))
	if errors.Is(err, objectstore.ErrNotFound) {
		writeErr(w, http.StatusNotFound, errors.New("no review of the package is kept"))
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var stored storedReview
	if err := json.Unmarshal(object.Data, &stored); err != nil {
		a.fail(w, r, fmt.Errorf("the review: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, stored)
}

// harmReason says why installing the version asks first where its review found harm in it (a finding of the
// severity high); "" where it found none, or none is kept.
func (a *API) harmReason(ctx context.Context, in *installation) string {
	summary, ok := a.reviews(ctx)[in.version.SHA256]
	if !ok || summary.High == 0 {
		return ""
	}
	return fmt.Sprintf("the AI review of %s %s found %d grave findings; look at them in the catalog first", in.pkg.Name,
		in.version.Version, summary.High)
}
