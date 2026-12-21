package publish

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// The checks of the plugins (see plugin.Check): before a release is taken, published or submitted for approval, the
// plugins that check the pages of a site look at those of its pages the release adds or changes, and a finding of
// theirs that holds rejects it, as an error of accessibility does in a site that requires it. What they find that does
// not hold, the dry run of the publish dialog shows (Diff.Checks). Pages that do not change are left alone.

// PluginChecks asks the plugins about the pages of a release (see package plugins, which implements it).
type PluginChecks interface {
	// Checks says whether a plugin checks pages of the site.
	Checks(contentSite *site.Site) bool
	// Check asks the plugins that check pages of the site about the pages at pagePaths, read from src (the state to
	// publish): what they found, and those that did not answer, as findings that hold.
	Check(ctx context.Context, src resource.Driver, contentSite *site.Site, pagePaths []string) ([]CheckFinding, error)
}

// CheckFinding is what a check of a plugin found in a page, or in all of those it was asked about.
type CheckFinding struct {
	Plugin string `json:"plugin"` // the name of the plugin
	Title  string `json:"title"`  // its title
	Check  string `json:"check"`  // the label of the check
	Site   string `json:"site"`
	// Path is the file of the page; "" for what concerns all of them. Address is the page as the plugin named it, where
	// that is none of them.
	Path    string `json:"path,omitempty"`
	Address string `json:"address,omitempty"`
	Message string `json:"message"`
	Link    string `json:"link,omitempty"`
	// Hold: the release does not go live while it stands. Failed: the plugin did not answer (Message says why), which
	// holds it as well.
	Hold   bool `json:"hold,omitempty"`
	Failed bool `json:"failed,omitempty"`
}

// PluginCheckError rejects a release with the findings of the plugins that hold it.
type PluginCheckError struct{ Findings []CheckFinding }

// Error names the number of findings and the first, for the log; the editorial UI shows them all.
func (e *PluginCheckError) Error() string {
	if len(e.Findings) == 0 {
		return "publish rejected by the checks of the plugins"
	}
	first := e.Findings[0]
	where := first.Path
	if where == "" {
		where = first.Site
	}
	return fmt.Sprintf("publish rejected by the checks of the plugins: %d finding(s), e.g. %s (%s): %s",
		len(e.Findings), where, first.Title, first.Message)
}

type checkNotesKey struct{}

// noting makes the checks of the plugins under ctx keep what they find that does not hold in notes (see Preview).
func noting(ctx context.Context, notes *[]CheckFinding) context.Context {
	return context.WithValue(ctx, checkNotesKey{}, notes)
}

// checkPlugins asks the plugins about the pages of cand (the state to publish) that differ from base (what is live;
// nil: nothing is), site by site. A finding that holds rejects it (PluginCheckError); the others go to the notes of
// ctx, if any (see noting).
func (p *Publisher) checkPlugins(ctx context.Context, cand, base resource.Driver) error {
	if p.Checks == nil {
		return nil
	}
	var holding []CheckFinding
	notes, _ := ctx.Value(checkNotesKey{}).(*[]CheckFinding)
	for _, contentSite := range p.sites().Sites() {
		if !p.Checks.Checks(contentSite) {
			continue
		}
		var pages []string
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
		if len(pages) == 0 {
			continue
		}
		found, err := p.Checks.Check(ctx, cand, contentSite, pages)
		if err != nil {
			return err
		}
		for _, finding := range found {
			switch {
			case finding.Hold || finding.Failed:
				holding = append(holding, finding)
			case notes != nil:
				*notes = append(*notes, finding)
			}
		}
	}
	if len(holding) > 0 {
		return &PluginCheckError{Findings: holding}
	}
	return nil
}
