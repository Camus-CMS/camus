package admin

// The languages of a site an import fills (see siteimport_api.go). A site that names none counts as English
// (site.DefaultLanguage): a German site imported into it would say so of its pages (lang="en"), write their dates in
// English and speak English in the words of its theme, and its translations would be left out. So a new site that names
// no language takes those of the old one, before its pages are written. They stand in the definition of the site, which
// only administrators change and which workspaces do not hold: an import by anybody else, or into a site that names its
// languages or has pages already, leaves them as they are, and its report says where the pages come in another language
// than the one the site counts as.

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/siteimport"
	"github.com/camus-cms/camus/internal/workspace"
)

// takeLanguages gives the site the languages of the old one, where it may (see the top of this file), and notes in the
// report what it did, or that the pages come in another language than the site counts as. It returns the site to go on
// with: that of the changed definition, or with dry_run one as it would be then.
func (a *API) takeLanguages(
	ctx context.Context,
	who *authz.Principal,
	contentSite *site.Site,
	plan *siteimport.Plan,
	report *importReport,
) (*site.Site, error) {
	if plan.Language == "" {
		return contentSite, nil
	}
	languages := append([]string{plan.Language}, plan.Languages...)
	takes, err := a.takesLanguages(ctx, who, contentSite, languages)
	if err != nil {
		return nil, err
	}
	if takes {
		changed, err := a.nameLanguages(ctx, who, contentSite, languages, report.DryRun)
		if err != nil {
			return nil, err
		}
		if changed != nil {
			contentSite, report.LanguagesTaken = changed, languages
		}
	}
	if baseLanguage(contentSite.Language()) != baseLanguage(plan.Language) {
		report.SiteLanguage = contentSite.Language()
	}
	return contentSite, nil
}

// takesLanguages says whether an import by who gives the site these languages: it names none, they say more than that
// it is in English, who may change its definition and works in no workspace, none works on the site, and it has no
// pages of its own yet.
func (a *API) takesLanguages(
	ctx context.Context, who *authz.Principal, contentSite *site.Site, languages []string,
) (bool, error) {
	if len(contentSite.Languages) > 0 || slices.Equal(languages, []string{site.DefaultLanguage}) ||
		!who.Has(RoleAdmin) || workspace.From(ctx) != nil {
		return false, nil
	}
	if spaces, err := a.workspacesOn(ctx, contentSite.Name); err != nil || len(spaces) > 0 {
		return false, err
	}
	filled, err := a.hasPages(ctx, contentSite)
	return !filled, err
}

// nameLanguages writes the languages into the definition of the site, and returns the site as it is with them; with
// dryRun it writes nothing. nil: the site named languages meanwhile, or may not have these (a code Camus does not
// know); then it stays as it is.
func (a *API) nameLanguages(
	ctx context.Context, who *authz.Principal, contentSite *site.Site, languages []string, dryRun bool,
) (*site.Site, error) {
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	entries, err := site.ReadStore(ctx, a.Guarded)
	if err != nil {
		return nil, err
	}
	entry := storeEntry(entries, contentSite.Name)
	if entry == nil || entry.Definition == nil || len(entry.Definition.Languages) > 0 {
		return nil, nil
	}
	definition := *entry.Definition
	definition.Languages = languages
	changes, problems := planStore(entries, map[string]*site.Definition{contentSite.Name: &definition})
	if len(problems) > 0 {
		return nil, nil
	}
	if dryRun {
		changed := *contentSite
		changed.Languages = languages
		return &changed, nil
	}
	if err := a.writeStore(ctx, changes); err != nil {
		return nil, err
	}
	a.Log.InfoContext(ctx, "site changed", "site", contentSite.Name, "languages", languages, "by", "import",
		"user", who.User)
	return a.sites().Site(contentSite.Name), nil
}

// hasPages says whether the site has a page of its own: what a new site begins with, an empty home page (see
// API.scaffold), is none, nor are its settings and its navigation.
func (a *API) hasPages(ctx context.Context, contentSite *site.Site) (bool, error) {
	found := errors.New("found")
	err := resource.WalkFiles(ctx, a.Guarded, contentSite.Root, func(file string) error {
		if !model.IsModelFile(file) || strings.HasPrefix(path.Base(file), "_") {
			return nil
		}
		if file != path.Join(contentSite.Root, "index.yaml") {
			return found
		}
		loaded, err := a.Guarded.Get(ctx, file)
		if err != nil {
			return err
		}
		if page, err := model.Parse(file, loaded.Data); err != nil || !emptyPage(page) {
			return found
		}
		return nil
	})
	if errors.Is(err, found) {
		return true, nil
	}
	return false, err
}

// emptyPage says whether a page has a title alone, as the home page a new site begins with (see API.scaffold).
func emptyPage(page *model.Model) bool { return page.Type == "page" && len(page.Fields) == 0 }

// baseLanguage is a language without its region: "pt-BR" → "pt". The imports name the languages of the old site so.
func baseLanguage(code string) string {
	base, _, _ := strings.Cut(code, "-")
	return base
}
