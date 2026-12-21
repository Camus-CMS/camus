package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
)

// Migrations (see schema/changes.go): the pages are brought into the shape of the definitions of their types and
// elements, as the changes written down in those say.
//
// An update of an extension, from a catalog or uploaded, says first what it does to the pages of the sites that use it
// (see migrationReasons): it asks to confirm where it changes pages, and where pages would fail at publishing after it,
// which an update that is not compatible with them does. Once it is written, the pages of those sites are migrated in
// the working tree, and the drafts of them with them (see migrateSites); each page as a save of who updated. A page
// that comes into the working tree in an older shape later (restored from its history or the trash, taken from a
// workspace, written in Git) is a hint (see olderHints), which whoever may change the page clears:
//
//	POST /_camus/api/migrate {"path"}   brings the page and its drafts into shape (an editor who may write it)
//
// The pages of a workspace and the versions kept (history, trash) keep their shape until they are in the working tree.

// registerMigrate adds the route that migrates one page.
func (a *API) registerMigrate(mux *http.ServeMux) {
	mux.HandleFunc("POST /_camus/api/migrate", a.need(RoleEditor, a.migratePage))
}

// migratedPage is a page that a migration changes: what it changes, and the text it gives it.
type migratedPage struct {
	Site  string        `json:"site"`
	Path  string        `json:"path"`
	Edits []schema.Edit `json:"edits"`
	text  string
}

// migrationOf is what the definitions of registry make of a page (its text): its text migrated, the page migrated and
// the edits; none for a page in shape.
func migrationOf(
	registry *schema.Registry, resourcePath, text string,
) (string, *model.Model, []schema.Edit, error) {
	pageModel, err := model.Parse(resourcePath, []byte(text))
	if err != nil {
		return "", nil, nil, err
	}
	migrated, edits := registry.Migrate(pageModel)
	if len(edits) == 0 {
		return text, migrated, nil, nil
	}
	out, err := migrateText(text, edits)
	return out, migrated, edits, err
}

// planMigration is what an update makes of the pages of the sites (siteNames), with the files of the update laid over
// the working tree (trial): the pages it migrates, and those that would fail at publishing after it (problems they do
// not have now, a type that is gone among them).
func (a *API) planMigration(
	ctx context.Context, trial resource.Driver, siteNames []string,
) (pages []migratedPage, failing []failingPage, err error) {
	for _, siteName := range siteNames {
		contentSite := a.sites().Site(siteName)
		if contentSite == nil {
			continue
		}
		before, err := registryWith(ctx, a.Guarded, contentSite)
		if err != nil {
			return nil, nil, err
		}
		after, err := registryWith(ctx, trial, contentSite)
		if err != nil {
			return nil, nil, err
		}
		err = resource.WalkFiles(ctx, a.Guarded, contentSite.Root, func(resourcePath string) error {
			if !model.IsModelFile(resourcePath) || a.sites().ForResource(resourcePath) != contentSite {
				return nil
			}
			loaded, err := a.Guarded.Get(ctx, resourcePath)
			if err != nil {
				return nil //nolint:nilerr // a file that cannot be read is no page to migrate
			}
			pageModel, err := model.Parse(resourcePath, loaded.Data)
			if err != nil {
				return nil //nolint:nilerr // nor is one that is no page
			}
			text, migrated, edits, err := migrationOf(after, resourcePath, string(loaded.Data))
			if err != nil {
				failing = append(failing, failingPage{Site: siteName, Path: resourcePath, Problems: []string{
					"it cannot be migrated: " + err.Error(),
				}})
				return nil
			}
			if len(edits) > 0 {
				pages = append(pages, migratedPage{Site: siteName, Path: resourcePath, Edits: edits, text: text})
			}
			if added := newProblems(before, after, pageModel, migrated, contentSite); len(added) > 0 {
				failing = append(failing, failingPage{Site: siteName, Path: resourcePath, Problems: added})
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	return pages, failing, nil
}

// newProblems are the problems a page has after an update (migrated, with the definitions after) that it does not have
// before it: among them that its type is gone.
func newProblems(
	before, after *schema.Registry, pageModel, migrated *model.Model, contentSite *site.Site,
) []string {
	if _, was := before.Type(pageModel.Type); was {
		if _, is := after.Type(migrated.Type); !is {
			return []string{fmt.Sprintf("its type %q is no longer defined", pageModel.Type)}
		}
	}
	was := before.CheckModel(pageModel, contentSite.Location())
	var added []string
	for _, problem := range after.CheckModel(migrated, contentSite.Location()) {
		if !slices.Contains(was, problem) {
			added = append(added, problem)
		}
	}
	return added
}

// migrationReasons say why an update asks first for what it does to the pages of the sites that use it (see
// planMigration): the pages it changes, and those that would fail at publishing. None for an update that is compatible
// with them.
func (a *API) migrationReasons(
	ctx context.Context, dir string, siteNames []string, files map[string][]byte,
) ([]string, error) {
	trial, err := overlaid(a.Guarded, dir, files)
	if err != nil {
		return nil, err
	}
	pages, failing, err := a.planMigration(ctx, trial, siteNames)
	if err != nil {
		return nil, err
	}
	var reasons []string
	if len(pages) > 0 {
		paths := make([]string, len(pages))
		for i, page := range pages {
			paths[i] = page.Path
		}
		reasons = append(reasons, fmt.Sprintf("%s into the shape of this version, as its changes say: %s",
			pagesDo(len(pages), "changes", "change"), listed(paths)))
	}
	if len(failing) > 0 {
		named := make([]string, len(failing))
		for i, page := range failing {
			named[i] = page.Path + " (" + page.Problems[0] + ")"
		}
		reasons = append(reasons, fmt.Sprintf("%s fail at publishing until changed: %s",
			pagesDo(len(failing), "would", "would"), listed(named)))
	}
	return reasons, nil
}

// pagesDo is a number of pages with what they do: "1 page changes", "3 pages change".
func pagesDo(count int, one, more string) string {
	if count == 1 {
		return "1 page " + one
	}
	return fmt.Sprintf("%d pages %s", count, more)
}

// listed names the first of some things, and how many more there are.
func listed(things []string) string {
	const shown = 5
	if len(things) <= shown {
		return strings.Join(things, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(things[:shown], ", "), len(things)-shown)
}

// migrateSites migrates the pages of the sites (siteNames) in the working tree, and the drafts of them, as the
// definitions of each site are now: after an update of an extension they use (because names it, for the log). It
// returns how many pages and drafts it changed.
func (a *API) migrateSites(
	ctx context.Context, who *authz.Principal, siteNames []string, because string,
) (pages, drafts int, err error) {
	ctx = site.WithAllSites(ctx)
	for _, siteName := range siteNames {
		contentSite := a.sites().Site(siteName)
		if contentSite == nil {
			continue
		}
		registry := a.registryOf(ctx, contentSite)
		var paths []string
		err := resource.WalkFiles(ctx, a.Guarded, contentSite.Root, func(resourcePath string) error {
			if model.IsModelFile(resourcePath) && a.sites().ForResource(resourcePath) == contentSite {
				paths = append(paths, resourcePath)
			}
			return nil
		})
		if err != nil {
			return pages, drafts, err
		}
		for _, resourcePath := range paths {
			changed, migratedDrafts, err := a.migrateOne(ctx, registry, resourcePath)
			if err != nil {
				a.Log.WarnContext(ctx, "a page cannot be migrated", "page", resourcePath, "error", err)
				continue
			}
			drafts += migratedDrafts
			if changed {
				pages++
			}
		}
	}
	if pages+drafts > 0 {
		a.Log.InfoContext(ctx, "pages migrated", "because", because, "pages", pages, "drafts", drafts,
			"user", who.User)
	}
	return pages, drafts, nil
}

// migrateOne migrates a page and the drafts of it with the definitions of registry, under the lock of saving: whether
// the page changed, and how many drafts did.
func (a *API) migrateOne(ctx context.Context, registry *schema.Registry, resourcePath string) (bool, int, error) {
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	loaded, err := a.Guarded.Get(ctx, resourcePath)
	if err != nil {
		return false, 0, err
	}
	before := a.versionOf(ctx, resourcePath)
	text, _, edits, err := migrationOf(registry, resourcePath, string(loaded.Data))
	if err != nil {
		return false, 0, err
	}
	if len(edits) > 0 {
		if err := a.Guarded.Put(ctx, resourcePath, []byte(text)); err != nil {
			return false, 0, err
		}
	}
	drafts, err := a.migrateDrafts(ctx, registry, resourcePath, before, a.versionOf(ctx, resourcePath))
	return len(edits) > 0, drafts, err
}

// migrateDrafts migrates the drafts of a page in the working tree (their content and the page as they began from it):
// a draft that began from the page as it was before (version before) begins from it as it is now (version now), so
// that saving it later finds no save made in the meantime.
func (a *API) migrateDrafts(
	ctx context.Context, registry *schema.Registry, resourcePath, before, now string,
) (int, error) {
	found, err := a.Drafts.List(ctx, func(kept *draft.Draft) bool {
		return kept.Path == resourcePath && kept.Workspace == ""
	})
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, kept := range found {
		data, _, edits, err := migrationOf(registry, resourcePath, kept.Data)
		if err != nil {
			return changed, err
		}
		origin, _, originEdits, err := migrationOf(registry, resourcePath, kept.Origin)
		if kept.Origin == "" || err != nil {
			origin, originEdits = kept.Origin, nil
		}
		rebased := kept.Base == before && before != now
		if len(edits)+len(originEdits) == 0 && !rebased {
			continue
		}
		kept.Data, kept.Origin = data, origin
		if rebased {
			kept.Base = now
		}
		if err := a.Drafts.Put(ctx, kept); err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
}

// migrateRequest names the page to migrate.
type migrateRequest struct {
	Path string `json:"path"`
}

// migratePage: POST /migrate {"path"} brings a page in an older shape, and its drafts, into the shape of the
// definitions of its site, for whoever may write it; it answers what changed.
func (a *API) migratePage(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in migrateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	resourcePath, err := resource.Clean(in.Path)
	if err != nil || !model.IsModelFile(resourcePath) {
		writeErr(w, http.StatusBadRequest, errors.New("path must be a .yaml page"))
		return
	}
	ctx := r.Context()
	contentSite := a.sites().ForResource(resourcePath)
	if contentSite == nil || !contentSite.Admits(who) || !contentSite.Sees(who, resourcePath) {
		a.fail(w, r, fmt.Errorf("%w: %s", resource.ErrNotFound, resourcePath))
		return
	}
	if err := a.mayWrite(ctx, who, resourcePath); err != nil {
		a.fail(w, r, err)
		return
	}
	registry := a.registryOf(ctx, contentSite)
	loaded, err := a.Guarded.Get(ctx, resourcePath)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	_, _, edits, err := migrationOf(registry, resourcePath, string(loaded.Data))
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, fmt.Errorf("the page cannot be migrated: %w", err))
		return
	}
	changed, drafts, err := a.migrateOne(ctx, registry, resourcePath)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if changed {
		a.Log.InfoContext(ctx, "page migrated", "page", resourcePath, "edits", len(edits), "drafts", drafts,
			"user", who.User)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path": resourcePath, "changed": changed, "edits": edits, "drafts": drafts,
		"version": a.versionOf(ctx, resourcePath),
	})
}

// olderHints are the pages of a site in an older shape than the definitions of the site say (see hintOlder), each with
// what migrating it changes.
func (a *API) olderHints(ctx context.Context, contentSite *site.Site) ([]hint, error) {
	registry := a.registryOf(ctx, contentSite)
	var out []hint
	err := eachPage(ctx, a.Guarded, contentSite.Root, func(resourcePath string, pageModel *model.Model) error {
		if a.sites().ForResource(resourcePath) != contentSite {
			return nil
		}
		if _, edits := registry.Migrate(pageModel); len(edits) > 0 {
			out = append(out, hint{Kind: hintOlder, Key: hintOlder, Subject: resourcePath, Edits: edits})
		}
		return nil
	})
	return out, err
}
