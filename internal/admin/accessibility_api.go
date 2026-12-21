package admin

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/a11y"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// Accessibility: what keeps people with disabilities from using a page, as the check of package a11y finds it in the
// page as visitors get it. The editor shows it for the page being edited (with the user's drafts), the dry run of a
// publish for the pages it changes, and the hints for every page of a site (hintAccessibility). What lies in the theme
// around the content is marked as such: the editors cannot fix it, an administrator takes it to the theme.
//
//	GET /_camus/api/accessibility/{path...}        the findings of the page, as the user's drafts have it
//	GET /_camus/api/sites/{site}/accessibility     the report of a site: its pages with findings, as they are saved;
//	                                               ?format=csv as CSV, a line a finding
func (a *API) registerAccessibility(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/accessibility/{path...}", a.need(RoleEditor, a.checkAccessibility))
	mux.HandleFunc("GET /_camus/api/sites/{site}/accessibility", a.need(RoleEditor, a.accessibilityReport))
}

// accessibilityView is what the check found on a page. Checked is false where the page has no HTML of its own to
// check (a redirect, a feed).
type accessibilityView struct {
	Path     string `json:"path"`
	Checked  bool   `json:"checked"`
	Errors   int    `json:"errors"`   // in the content of the page
	Warnings int    `json:"warnings"` // in the content of the page
	*a11y.Report
}

// checkAccessibility checks a page for barriers as its editor has it: with the draft of the one who asks, else as it
// is saved.
func (a *API) checkAccessibility(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	resourcePath, contentSite, ok := a.modelPath(w, r)
	if !ok {
		return
	}
	if a.Renderer == nil {
		writeErr(w, http.StatusNotFound, errors.New("no check of accessibility here"))
		return
	}
	var src resource.Driver = a.Guarded
	if a.Drafts != nil && who.User != "" {
		src = &draft.Overlay{Driver: a.Guarded, Drafts: a.Drafts, User: who.User}
	}
	loaded, err := src.Get(r.Context(), resourcePath)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	pageModel, err := model.Parse(loaded.Path, loaded.Data)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	// the theme and the settings of the site as saved, as the preview has them (see render.Renderer.PageToCheck)
	report, err := a11y.Page(
		r.Context(), a.Renderer, a.Guarded, src, contentSite, pageModel, time.Now(), a.a11yOptions(),
	)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, viewOfReport(resourcePath, report))
}

// viewOfReport is what a report says of a page; nil: the page had nothing to check.
func viewOfReport(resourcePath string, report *a11y.Report) accessibilityView {
	if report == nil {
		return accessibilityView{Path: resourcePath, Report: &a11y.Report{Findings: []a11y.Finding{}}}
	}
	view := accessibilityView{Path: resourcePath, Checked: true, Report: report}
	view.Errors, view.Warnings = report.Counts()
	return view
}

// accessibilityReportView is the report of a site: how many pages were checked, and those with findings (in the
// content or in the theme), with their addresses and titles.
type accessibilityReportView struct {
	Site     string                    `json:"site"`
	Checked  time.Time                 `json:"checked"`
	Pages    int                       `json:"pages"`    // checked
	Errors   int                       `json:"errors"`   // in the content of the pages
	Warnings int                       `json:"warnings"` // in the content of the pages
	Theme    int                       `json:"theme"`    // what the theme writes, on every page it is found on
	Found    []accessibilityReportPage `json:"found"`
}

type accessibilityReportPage struct {
	accessibilityView
	URL   string `json:"url,omitempty"`
	Title string `json:"title,omitempty"`
}

// accessibilityReport answers the report of a site: what the check finds in every page of it the user sees, as the
// pages are saved. A statement of accessibility names the barriers known from it, and an audit takes the CSV.
func (a *API) accessibilityReport(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	if a.Renderer == nil {
		writeErr(w, http.StatusNotFound, errors.New("no check of accessibility here"))
		return
	}
	ctx := r.Context()
	now := time.Now()
	pages, err := a.pagesOf(site.WithAllSites(ctx), contentSite)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	pages = slices.DeleteFunc(pages, func(pagePath string) bool { return a.sites().Hides(who, pagePath) })
	reports, err := a.checkAll(ctx, pages, now, a.a11yOptions())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := accessibilityReportView{Site: contentSite.Name, Checked: now.UTC(), Found: []accessibilityReportPage{}}
	for i, report := range reports {
		if report == nil {
			continue
		}
		out.Pages++
		if len(report.Findings) == 0 {
			continue
		}
		found := accessibilityReportPage{accessibilityView: viewOfReport(pages[i], report)}
		found.Findings = a11y.Sorted(report.Findings)
		found.URL = publicURL(contentSite, pages[i])
		if loaded, err := a.Guarded.Get(ctx, pages[i]); err == nil {
			if pageModel, err := model.Parse(loaded.Path, loaded.Data); err == nil {
				found.Title = pageModel.Title
			}
		}
		out.Errors += found.Errors
		out.Warnings += found.Warnings
		out.Theme += len(report.Findings) - found.Errors - found.Warnings
		out.Found = append(out.Found, found)
	}
	if r.URL.Query().Get("format") == "csv" {
		writeAccessibilityCSV(w, out)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// writeAccessibilityCSV answers with the report as CSV: a line a finding, the errors of a page first. As with the
// statistics: a byte order mark, and no cell begins as a formula.
func writeAccessibilityCSV(w http.ResponseWriter, report accessibilityReportView) {
	name := "accessibility-" + report.Site + "-" + report.Checked.Format("2006-01-02") + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte{0xef, 0xbb, 0xbf}) // the byte order mark of UTF-8
	out := csv.NewWriter(w)
	_ = out.Write([]string{"page", "address", "title", "level", "rule", "wcag", "where", "field", "text"})
	for _, page := range report.Found {
		for _, finding := range page.Findings {
			where := "content"
			if finding.Theme {
				where = "theme"
			}
			field := finding.Field
			if finding.From != "" {
				field = finding.From
			}
			_ = out.Write([]string{
				page.Path, page.URL, safeCell(page.Title), string(finding.Level), finding.Rule, finding.WCAG, where,
				field, safeCell(finding.Text),
			})
		}
	}
	out.Flush()
}

// pagesOf are the pages of a site that the check renders: not those of a folder or a file starting with "_", nor
// those of a site within it.
func (a *API) pagesOf(ctx context.Context, contentSite *site.Site) ([]string, error) {
	var pages []string
	err := resource.WalkFiles(ctx, a.Guarded, contentSite.Root, func(pagePath string) error {
		if model.IsModelFile(pagePath) && !strings.HasPrefix(path.Base(pagePath), "_") &&
			a.sites().ForResource(pagePath) == contentSite {
			pages = append(pages, pagePath)
		}
		return nil
	})
	return pages, err
}

// a11yOptions are the options of the check: the vague texts of links from the language packs.
func (a *API) a11yOptions() a11y.Options { return a11y.OptionsOf(a.languages) }

// a11yMaxAge is how long the hints keep what the check found on a page that did not change: so long a change of the
// theme, or of a page that the page lists, may take to show in them.
const a11yMaxAge = 10 * time.Minute

// a11yCache keeps what the check found on the pages of the working tree for the hints, by the version of each page:
// a site of many pages is rendered once, not whenever the hints are asked for.
type a11yCache struct {
	mu      sync.Mutex
	entries map[string]a11yEntry
}

type a11yEntry struct {
	version string
	at      time.Time
	report  *a11y.Report
}

// accessibilityHints are the hints of the pages of a site in which the check finds something in the content, but an
// image without a description, which has a hint of its own.
func (a *API) accessibilityHints(ctx context.Context, contentSite *site.Site) ([]hint, error) {
	if a.Renderer == nil || contentSite.IsLibrary() {
		return nil, nil
	}
	pages, err := a.pagesOf(ctx, contentSite)
	if err != nil {
		return nil, err
	}
	reports, err := a.checkAll(ctx, pages, time.Now(), a.a11yOptions())
	if err != nil {
		return nil, err
	}
	var out []hint
	for i, report := range reports {
		if report == nil {
			continue
		}
		// an image without a description has a hint of its own, about the file (hintUndescribed)
		info := &accessibilityHint{Rules: []string{}}
		for _, finding := range report.Findings {
			if finding.Theme || finding.Rule == a11y.RuleImageDescription {
				continue
			}
			if finding.Level == a11y.Error {
				info.Errors++
			} else {
				info.Warnings++
			}
			if !slices.Contains(info.Rules, finding.Rule) {
				info.Rules = append(info.Rules, finding.Rule)
			}
		}
		if info.Errors+info.Warnings > 0 {
			out = append(out, hint{
				Kind: hintAccessibility, Key: hintAccessibility, Subject: pages[i], Accessibility: info,
			})
		}
	}
	return out, nil
}

// checkAll checks pages of the sites as they are saved (see checkSaved), as many at a time as there are processors to
// render them: a site of a few hundred pages is checked in a second or two, not in many. The reports are in the order
// of the pages, nil for a page that is gone or has no HTML of its own.
func (a *API) checkAll(
	ctx context.Context, pages []string, now time.Time, options a11y.Options,
) ([]*a11y.Report, error) {
	reports := make([]*a11y.Report, len(pages))
	failed := make([]error, len(pages))
	next := make(chan int)
	var workers sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(pages)) {
		workers.Go(func() {
			for i := range next {
				if contentSite := a.sites().ForResource(pages[i]); contentSite != nil {
					reports[i], failed[i] = a.checkSaved(ctx, contentSite, pages[i], now, options)
				}
			}
		})
	}
	for i := range pages {
		next <- i
	}
	close(next)
	workers.Wait()
	return reports, errors.Join(failed...)
}

// accessibilityHint is what a hint of the check says: the errors and warnings in the content, and their rules.
type accessibilityHint struct {
	Errors   int      `json:"errors"`
	Warnings int      `json:"warnings"`
	Rules    []string `json:"rules"`
}

// checkSaved checks a page of the working tree as it is saved, from the cache where it did not change since.
func (a *API) checkSaved(
	ctx context.Context, contentSite *site.Site, pagePath string, now time.Time, options a11y.Options,
) (*a11y.Report, error) {
	loaded, err := a.Guarded.Get(ctx, pagePath)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a.a11y.mu.Lock()
	entry, ok := a.a11y.entries[pagePath]
	a.a11y.mu.Unlock()
	if ok && entry.version == loaded.Version && now.Sub(entry.at) < a11yMaxAge {
		return entry.report, nil
	}
	pageModel, err := model.Parse(loaded.Path, loaded.Data)
	if err != nil {
		return nil, nil //nolint:nilerr // the hint "invalid" names it
	}
	report, err := a11y.Page(ctx, a.Renderer, a.Guarded, a.Guarded, contentSite, pageModel, now, options)
	if err != nil {
		return nil, err
	}
	a.a11y.mu.Lock()
	if a.a11y.entries == nil {
		a.a11y.entries = map[string]a11yEntry{}
	}
	a.a11y.entries[pagePath] = a11yEntry{version: loaded.Version, at: now, report: report}
	a.a11y.mu.Unlock()
	return report, nil
}

// accessibilityOfPublish is what the check finds in the pages a publish adds or changes, as far as the dry run lists
// them: those with findings in their content.
func (a *API) accessibilityOfPublish(ctx context.Context, diff *publish.Diff) []accessibilityView {
	out := []accessibilityView{}
	if diff == nil || a.Renderer == nil {
		return out
	}
	var pages []string
	for _, change := range diff.Changes {
		if change.Type == "model" && change.Kind != "deleted" && strings.HasPrefix(change.Scope, "site:") &&
			!strings.HasPrefix(path.Base(change.Path), "_") {
			pages = append(pages, change.Path)
		}
	}
	reports, _ := a.checkAll(ctx, pages, time.Now(), a.a11yOptions()) // a page that cannot be checked is left out
	for i, report := range reports {
		if report == nil {
			continue
		}
		if view := viewOfReport(pages[i], report); view.Errors+view.Warnings > 0 {
			out = append(out, view)
		}
	}
	return out
}
