package publish

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"runtime"
	"strings"
	"sync"

	"github.com/camus-cms/camus/internal/a11y"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// A site can require accessibility (accessibility: required in its definition, see site.Site.Accessibility): a
// release that adds or changes a page of it, a page in whose content the check of package a11y finds an error, is
// rejected. Warnings, which a person has to judge, never hold it up, and neither does what the theme writes, which the
// editors cannot change. Pages that do not change are left alone, so that requiring it of a site with many old pages
// holds up nothing but the pages someone works on.

// CheckPage checks a page of the state to publish, read from src, for what keeps people with disabilities out (see
// a11y.Page, which renders it; the server gives the Publisher one with its renderer). nil: the page has no HTML of its
// own.
type CheckPage func(
	ctx context.Context, src resource.Driver, contentSite *site.Site, pageModel *model.Model,
) (*a11y.Report, error)

// AccessibilityError rejects a release that adds or changes pages with errors of accessibility in their content.
type AccessibilityError struct{ Pages []BarrierPage }

// BarrierPage is a page a release would add or change, with the errors of accessibility in its content.
type BarrierPage struct {
	Site     string         `json:"site"`
	Path     string         `json:"path"`
	Errors   int            `json:"errors"`
	Findings []a11y.Finding `json:"findings"`
}

// Error names the number of pages and the first barrier of the first, for the log; the editorial UI shows them all.
func (e *AccessibilityError) Error() string {
	if len(e.Pages) == 0 {
		return "publish rejected: barriers for people with disabilities"
	}
	first := e.Pages[0]
	return fmt.Sprintf("publish rejected: %d page(s) with barriers for people with disabilities, e.g. %s: %s",
		len(e.Pages), first.Path, first.Findings[0].Rule)
}

// checkAccessibility checks the pages of cand (the state to publish) that differ from base (what is live; nil:
// nothing is) in the sites that require accessibility, as many at a time as there are processors to render them.
// Without p.Accessibility only what the media say is checked: the images a page shows without a description.
func (p *Publisher) checkAccessibility(ctx context.Context, cand, base resource.Driver) error {
	var pages []string
	for _, contentSite := range p.sites().Sites() {
		if !contentSite.RequiresAccessibility() {
			continue
		}
		err := resource.WalkFiles(ctx, cand, contentSite.Root, func(pagePath string) error {
			if model.IsModelFile(pagePath) && p.sites().ForResource(pagePath) == contentSite &&
				!strings.HasPrefix(path.Base(pagePath), "_") && changedFrom(ctx, cand, base, pagePath) {
				pages = append(pages, pagePath)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	found := make([]*BarrierPage, len(pages))
	failed := make([]error, len(pages))
	next := make(chan int)
	var workers sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(pages)) {
		workers.Go(func() {
			for i := range next {
				found[i], failed[i] = p.barriers(ctx, cand, pages[i])
			}
		})
	}
	for i := range pages {
		next <- i
	}
	close(next)
	workers.Wait()
	if err := errors.Join(failed...); err != nil {
		return err
	}
	rejected := &AccessibilityError{}
	for _, page := range found {
		if page != nil {
			rejected.Pages = append(rejected.Pages, *page)
		}
	}
	if len(rejected.Pages) > 0 {
		return rejected
	}
	return nil
}

// barriers are the errors of accessibility in the content of the page at pagePath of cand; nil where there are none.
func (p *Publisher) barriers(ctx context.Context, cand resource.Driver, pagePath string) (*BarrierPage, error) {
	contentSite := p.sites().ForResource(pagePath)
	loaded, err := cand.Get(ctx, pagePath)
	if err != nil {
		return nil, nil //nolint:nilerr // gone in the meantime
	}
	pageModel, err := model.Parse(pagePath, loaded.Data)
	if err != nil {
		return nil, nil //nolint:nilerr // the link check reports pages that cannot be read
	}
	report := &a11y.Report{}
	if p.Accessibility != nil {
		if report, err = p.Accessibility(ctx, cand, contentSite, pageModel); err != nil || report == nil {
			return nil, err
		}
	} else {
		report.Findings = a11y.ImageFindings(ctx, cand, contentSite, pageModel)
	}
	page := &BarrierPage{Site: contentSite.Name, Path: pagePath, Findings: []a11y.Finding{}}
	for _, finding := range report.Findings {
		if finding.Level == a11y.Error && !finding.Theme {
			page.Findings = append(page.Findings, finding)
		}
	}
	if page.Errors = len(page.Findings); page.Errors == 0 {
		return nil, nil
	}
	return page, nil
}

// changedFrom says whether the file at resourcePath differs between cand and base (or base has none).
func changedFrom(ctx context.Context, cand, base resource.Driver, resourcePath string) bool {
	if base == nil {
		return true
	}
	before, ok := contentHash(ctx, base, resourcePath)
	if !ok {
		return true
	}
	after, _ := contentHash(ctx, cand, resourcePath)
	return before != after
}

// contentHash is the start of the SHA-256 of a file (the 16 characters a release keeps as its version), from the
// release where it is one, else from the content.
func contentHash(ctx context.Context, driver resource.Driver, resourcePath string) (string, bool) {
	if release, ok := driver.(*ReleaseDriver); ok {
		hash, err := release.Version(ctx, resourcePath)
		return hash, err == nil
	}
	loaded, err := driver.Get(ctx, resourcePath)
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(loaded.Data)
	return hex.EncodeToString(sum[:])[:16], true
}
