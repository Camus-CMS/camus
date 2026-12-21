package plugins

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sync"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The checks of the plugins before pages go live (see plugin.Check and publish.PluginChecks): the publisher hands the
// host the pages a release adds or changes in a site, and the host asks every plugin the site uses that has the right
// to check them (plugin.RightChecks), each check with the pages of its types that everybody may see, as visitors would
// see them, a hundred at a time. The plugins are asked side by side; a plugin that does not answer within its timeout,
// or fails, holds the release (publish.CheckFinding.Failed): what a check is for, the release must not pass unchecked.
// An administrator who takes away its right lets it pass.

// checkPattern is the name of a check.
var checkPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// checkChecks checks the checks of a manifest: a name each, a label, and types of pages.
func checkChecks(checks []plugin.Check) error {
	seen := map[string]bool{}
	for _, check := range checks {
		if !checkPattern.MatchString(check.Name) || seen[check.Name] {
			return fmt.Errorf("the check %q: no name of small letters, digits, _ and -, or one of another check",
				check.Name)
		}
		seen[check.Name] = true
		if check.Label == "" {
			return fmt.Errorf("the check %q has no label", check.Name)
		}
		if err := checkTypes(check.PageTypes); err != nil {
			return fmt.Errorf("the check %q: %w", check.Name, err)
		}
	}
	return nil
}

// checking are the plugins the site uses that check its pages, with the checks their rights cover.
func (h *Host) checking(contentSite *site.Site) []*Plugin {
	var out []*Plugin
	for _, plug := range h.Plugins() {
		if _, uses := contentSite.Plugins[plug.Name]; !uses {
			continue
		}
		if manifest, ok := plug.Manifest(); ok && len(manifest.Checks) > 0 {
			out = append(out, plug)
		}
	}
	return out
}

// Checks says whether a plugin checks pages of the site (see publish.PluginChecks).
func (h *Host) Checks(contentSite *site.Site) bool {
	return h != nil && len(h.checking(contentSite)) > 0
}

// checkedPage is a page to check: its file, and the page as the plugin sees it.
type checkedPage struct {
	resourcePath string
	page         plugin.Page
}

// Check asks the plugins that check pages of the site about the pages at pagePaths, read from src, the state to
// publish (see publish.PluginChecks): those everybody may see there, which are the ones that go to the plugins.
func (h *Host) Check(
	ctx context.Context, src resource.Driver, contentSite *site.Site, pagePaths []string,
) ([]publish.CheckFinding, error) {
	plugs := h.checking(contentSite)
	if len(plugs) == 0 {
		return nil, nil
	}
	index, err := access.Build(ctx, src, contentSite)
	if err != nil {
		return nil, err
	}
	var pages []checkedPage
	for _, pagePath := range pagePaths {
		address, ok := contentSite.PublicPath(pagePath)
		if !ok || !index.Of(address).Who.IsPublic() {
			continue
		}
		pageModel, err := readPage(ctx, src, pagePath)
		if errors.Is(err, resource.ErrNotFound) || errors.Is(err, model.ErrInvalid) {
			continue // the checks of the release reject a page that cannot be read
		}
		if err != nil {
			return nil, err
		}
		shown := h.shown(ctx, src, contentSite, pageModel)
		page := livePageOf(shown, address, contentSite, true)
		page.JSONLD = h.describe(ctx, src, contentSite, shown)
		pages = append(pages, checkedPage{resourcePath: pagePath, page: page})
	}
	if len(pages) == 0 {
		return nil, nil
	}
	found := make([][]publish.CheckFinding, len(plugs))
	var asking sync.WaitGroup
	for i, plug := range plugs {
		asking.Go(func() { found[i] = plug.checkPages(ctx, contentSite, pages) })
	}
	asking.Wait()
	return slices.Concat(found...), nil
}

// checkPages asks the plugin about the pages, check by check, each with those of its types, a hundred at a time.
func (p *Plugin) checkPages(
	ctx context.Context, contentSite *site.Site, pages []checkedPage,
) []publish.CheckFinding {
	manifest, ok := p.Manifest()
	if !ok {
		return nil
	}
	paths := map[string]string{} // the address of a page → its file
	for _, checked := range pages {
		paths[checked.page.URL] = checked.resourcePath
	}
	var out []publish.CheckFinding
	for _, check := range manifest.Checks {
		var mine []plugin.Page
		for _, checked := range pages {
			if len(check.PageTypes) == 0 || slices.Contains(check.PageTypes, checked.page.Type) {
				mine = append(mine, checked.page)
			}
		}
		finding := func(message string) publish.CheckFinding {
			return publish.CheckFinding{
				Plugin: p.Name, Title: manifest.Title, Check: check.Label, Site: contentSite.Name, Message: message,
			}
		}
		for batch := range slices.Chunk(mine, plugin.MaxCheckPages) {
			req := plugin.CheckRequest{
				Check: check.Name, Site: SiteOf(contentSite, contentSite.Plugins[p.Name]), Pages: batch,
			}
			result, err := p.client.check(ctx, req)
			countCheck(ctx, p.Name, err)
			if err != nil {
				if ctx.Err() != nil {
					err = ctx.Err()
				}
				p.log.WarnContext(ctx, "a check of a plugin did not answer; the release waits", "plugin", p.Name,
					"check", check.Name, "site", contentSite.Name, "err", err)
				failed := finding(truncate(err.Error(), plugin.MaxFindingText))
				failed.Failed = true
				out = append(out, failed)
				break // its other pages would fare no better
			}
			for _, said := range result.Findings[:min(len(result.Findings), plugin.MaxFindings)] {
				one := finding(truncate(said.Message, plugin.MaxFindingText))
				one.Link, one.Hold = said.Link, said.Hold
				if said.Page != "" {
					if one.Path = paths[said.Page]; one.Path == "" {
						one.Address = said.Page
					}
				}
				out = append(out, one)
			}
		}
	}
	return out
}
