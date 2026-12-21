package admin

import (
	"context"
	"path"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/workspace"
)

// What an editor publishes from the editor (see publish-page.js): the page alone, with the files it shows, or all the
// changes they wrote themselves, which the list of the changes names by their authors.

// authorSource is the journal that tells who wrote the changes of the working tree that ctx works in: that of its
// workspace, or nil for the publisher's own (the journal of the working tree, see publish.Publisher.Authors).
func (a *API) authorSource(ctx context.Context) publish.AuthorSource {
	if view := workspace.ViewFrom(ctx); view != nil && a.Workspaces != nil {
		return a.Workspaces.Journal(view.Workspace().Name)
	}
	return nil
}

// withFiles adds to the chosen paths the files that the pages among them refer to (images, downloads, files of the
// library), with their metadata, where the working tree has them. A page published alone would otherwise go live
// without the new image it shows, and the check of the publish would refuse it for the broken reference. Pages it
// links to stay out: they are pages of their own, and the check names those that are not live. A file that did not
// change comes along unchanged, which changes nothing.
func (a *API) withFiles(ctx context.Context, paths []string) []string {
	reg := a.sites()
	out := append([]string(nil), paths...)
	seen := map[string]bool{}
	for _, chosen := range paths {
		seen[chosen] = true
	}
	take := func(file string) {
		for _, candidate := range []string{file, model.MetaFileOf(file)} {
			if seen[candidate] {
				continue
			}
			seen[candidate] = true
			if found, err := a.Guarded.Exists(ctx, candidate); err == nil && found {
				out = append(out, candidate)
			}
		}
	}
	for _, chosen := range paths {
		cleaned, err := resource.Clean(chosen)
		if err != nil || !model.IsModelFile(cleaned) {
			continue
		}
		contentSite := reg.ForResource(cleaned)
		if contentSite == nil {
			continue
		}
		res, err := a.Guarded.Get(ctx, cleaned)
		if err != nil {
			continue // a page that is gone takes nothing along
		}
		pageModel, err := model.Parse(cleaned, res.Data)
		if err != nil {
			continue // the check of the publish names it
		}
		for _, file := range filesOf(contentSite, pageModel.Refs()) {
			take(file)
		}
		if library := reg.Library(); library != nil {
			for _, file := range filesOf(library, pageModel.LibRefs()) {
				take(file)
			}
		}
	}
	return out
}

// filesOf are the resource paths of the references that name a file in the root of root (a name with an extension
// that is no page), as the link check resolves them.
func filesOf(root *site.Site, refs []string) []string {
	var files []string
	for _, ref := range refs {
		cleaned, err := resource.Clean(ref)
		if err != nil || path.Ext(cleaned) == "" || model.IsModelFile(cleaned) {
			continue
		}
		files = append(files, path.Join(root.Root, cleaned))
	}
	return files
}
