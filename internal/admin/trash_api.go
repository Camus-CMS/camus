package admin

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/translation"
	"github.com/camus-cms/camus/internal/trash"
	"github.com/camus-cms/camus/internal/workspace"
)

// The trash (see package trash): a page, a file or a folder an editor deletes goes there first, with all its files as
// they were and the drafts of its pages, and whoever may change its place again brings it back from there, for some
// days; so does a site an administrator deletes, with its definition. It is kept apart for the working tree and each
// workspace: a deletion comes back where it was deleted.
//
//	GET    /_camus/api/trash                the deletions who sees, of the working tree or the workspace they work in
//	POST   /_camus/api/trash/{id}/restore   brings one back where it was
//	DELETE /_camus/api/trash/{id}           lets one go for good: whoever deleted it, or an administrator
//
// Deleting a page or a file (DELETE /resources), a folder (POST /folders/delete), an original with its translations
// (POST /translations/delete) or a site (POST /site-store/{name}/delete) answers with the ID of the deletion in the
// trash ("trash"), or says that it was too large for it and is gone for good ("too_large_for_trash"); deleting several
// at once (POST /files/delete) answers so for each path, in "deleted".

// trashListFiles bounds the files of a deletion the list names: a folder may hold thousands.
const trashListFiles = 50

func (a *API) registerTrash(mux *http.ServeMux) {
	if a.Trash == nil {
		return
	}
	mux.HandleFunc("GET /_camus/api/trash", a.need(RoleEditor, a.listTrash))
	mux.HandleFunc("POST /_camus/api/trash/{id}/restore", a.need(RoleEditor, a.restoreTrash))
	mux.HandleFunc("DELETE /_camus/api/trash/{id}", a.need(RoleEditor, a.removeTrash))
}

// trashDays is how many days the trash keeps a deletion (0: there is no trash), for the UI.
func (a *API) trashDays() int {
	if a.Trash == nil {
		return 0
	}
	return int(a.Trash.Keep() / (24 * time.Hour))
}

// trashed is what a deletion says of the trash: the ID of the deletion in it, or that it was too large for it.
type trashed struct {
	ID       string `json:"trash,omitempty"`
	TooLarge bool   `json:"too_large_for_trash,omitempty"`
}

// toTrash keeps the files of a deletion in the trash before they go, and every user's drafts of its pages: item says
// what the editor deleted (its Kind and Path; for a site its name and title too) and what else the deletion changes
// (Relinks), files are all the files that go, in the order they go. Without a trash, or where the files are too large
// for it, they are not kept, and the answer says so. An error: they cannot be kept, so they must not go.
func (a *API) toTrash(ctx context.Context, who *authz.Principal, item trash.Item, files []string) (trashed, error) {
	if a.Trash == nil || len(files) == 0 {
		return trashed{}, nil
	}
	item.User = who.User
	if contentSite := a.sites().ForResource(item.Path); contentSite != nil && item.Site == "" {
		item.Site = contentSite.Name
	}
	if space := workspace.From(ctx); space != nil {
		item.Workspace = space.Name
	}
	if item.Kind == trash.KindPage {
		if loaded, err := a.Raw.Get(ctx, item.Path); err == nil {
			if page, err := model.Parse(item.Path, loaded.Data); err == nil {
				item.Title = page.Title
			}
		}
	}
	for _, file := range files {
		item.Files = append(item.Files, trash.File{Path: file})
	}
	drafts, err := a.keptDrafts(ctx, files)
	if err != nil {
		return trashed{}, fmt.Errorf("%w: its drafts cannot be kept in the trash, so it is not deleted", err)
	}
	item.Drafts = drafts
	kept, err := a.Trash.Put(ctx, item, a.Raw)
	switch {
	case errors.Is(err, trash.ErrTooLarge):
		a.Log.InfoContext(ctx, "too large for the trash: deleted for good", "path", item.Path, "err", err)
		return trashed{TooLarge: true}, nil
	case err != nil:
		return trashed{}, fmt.Errorf("%w: it cannot be kept in the trash, so it is not deleted", err)
	}
	return trashed{ID: kept.ID}, nil
}

// keptDrafts are every user's drafts of the pages among files, in the working tree or the workspace the request works
// in, each with whether it stands on the page as it is.
func (a *API) keptDrafts(ctx context.Context, files []string) ([]trash.Draft, error) {
	if a.Drafts == nil {
		return nil, nil
	}
	pages := map[string]bool{}
	for _, file := range files {
		if model.IsModelFile(file) {
			pages[file] = true
		}
	}
	if len(pages) == 0 {
		return nil, nil
	}
	space := workspace.NameFrom(ctx)
	drafts, err := a.Drafts.List(ctx, func(d *draft.Draft) bool { return d.Workspace == space && pages[d.Path] })
	if err != nil {
		return nil, err
	}
	out := make([]trash.Draft, 0, len(drafts))
	for _, d := range drafts {
		out = append(out, trash.Draft{Draft: *d, Current: d.Base == a.versionOf(ctx, d.Path)})
	}
	return out, nil
}

// untrash takes a deletion out of the trash again that did not happen after all.
func (a *API) untrash(ctx context.Context, kept trashed) {
	if kept.ID == "" {
		return
	}
	if err := a.Trash.Remove(context.WithoutCancel(ctx), kept.ID); err != nil {
		a.Log.WarnContext(ctx, "a deletion that did not happen stays in the trash", "trash", kept.ID, "err", err)
	}
}

// trashEntry is a deletion as the list shows it.
type trashEntry struct {
	trash.Item
	Name      string `json:"name,omitempty"` // of who deleted it
	FileCount int    `json:"file_count"`
	// DraftCount: the drafts that come back with it (what they say is their users' alone).
	DraftCount int       `json:"draft_count"`
	Expires    time.Time `json:"expires"`
	// MayRestore: who may change every place it brings back; MayRemove: who may let it go for good.
	MayRestore bool `json:"may_restore"`
	MayRemove  bool `json:"may_remove"`
}

// listTrash: the deletions of the working tree or the workspace who works in, in the sites who sees, newest first.
func (a *API) listTrash(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	ctx := r.Context()
	items, err := a.Trash.List(ctx, func(item *trash.Item) bool { return a.seesTrash(ctx, who, item) })
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]trashEntry, 0, len(items))
	names := map[string]string{}
	for _, item := range items {
		entry := trashEntry{
			Item: item, FileCount: len(item.Files), DraftCount: len(item.Drafts), Expires: item.Expires(a.Trash.Keep()),
			MayRestore: a.mayRestoreTrash(ctx, who, &item) == nil, MayRemove: mayRemoveTrash(who, &item),
		}
		entry.Drafts, entry.Relinks = nil, nil
		if len(entry.Files) > trashListFiles {
			entry.Files = entry.Files[:trashListFiles]
		}
		if _, ok := names[item.User]; !ok {
			names[item.User] = a.displayName(ctx, item.User)
		}
		if entry.Name = names[item.User]; entry.Name == item.User {
			entry.Name = ""
		}
		out = append(out, entry)
	}
	writeJSON(w, http.StatusOK, out)
}

// seesTrash says whether who sees a deletion: it is of the working tree or the workspace they work in, and of a site
// they see; a deleted site only administrators see.
func (a *API) seesTrash(ctx context.Context, who *authz.Principal, item *trash.Item) bool {
	space := ""
	if inside := workspace.From(ctx); inside != nil {
		space = inside.Name
	}
	if item.Kind == trash.KindSite && !who.Has(RoleAdmin) {
		return false
	}
	return item.Workspace == space && a.admits(who, item.Path)
}

// visibleTrash returns the deletion of that ID where who sees it (trash.ErrNotFound otherwise).
func (a *API) visibleTrash(ctx context.Context, who *authz.Principal, id string) (*trash.Item, error) {
	item, err := a.Trash.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !a.seesTrash(ctx, who, item) {
		return nil, trash.ErrNotFound
	}
	return item, nil
}

// mayRestoreTrash says whether who may change every place a deletion brings back or links again (see mayWrite); a
// site comes back in the working tree, by an administrator.
func (a *API) mayRestoreTrash(ctx context.Context, who *authz.Principal, item *trash.Item) error {
	if item.Kind == trash.KindSite && (!who.Has(RoleAdmin) || workspace.From(ctx) != nil) {
		return fmt.Errorf("%w: a site comes back in the working tree, by an administrator", errNeedsAdmin)
	}
	for _, file := range item.Files {
		if err := a.mayWrite(ctx, who, file.Path); err != nil {
			return err
		}
	}
	for _, relink := range item.Relinks {
		if err := a.mayWrite(ctx, who, relink.Path); err != nil {
			return err
		}
	}
	return nil
}

// mayRemoveTrash says whether who may let a deletion go for good: whoever deleted it, or an administrator.
func mayRemoveTrash(who *authz.Principal, item *trash.Item) bool {
	return who.User == item.User || who.Has(RoleAdmin)
}

// restoreTrash brings a deletion back where it was, with every file of it, and takes it out of the trash. Nothing comes
// back where a place is taken by another file in the meantime: the answer names them (409, "taken"). A file that is
// there as the trash holds it (a deletion that stopped halfway) counts as back. The drafts of its pages come back too
// (a user who began another draft of a page meanwhile keeps that one), and the translations its deletion linked to a
// new original translate it again, where they still say what the deletion made them say ("not_relinked" names the
// others). A site comes back only where its definition fits the site store as it is now (its hosts, the default).
func (a *API) restoreTrash(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	item, err := a.visibleTrash(r.Context(), who, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if item.Kind == trash.KindSite {
		a.storeMu.Lock()
		defer a.storeMu.Unlock()
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	if err := a.mayRestoreTrash(r.Context(), who, item); err != nil {
		a.fail(w, r, err)
		return
	}
	back := make([]bool, len(item.Files))
	var taken []string
	for index, file := range item.Files {
		same, err := a.holds(r.Context(), file)
		switch {
		case errors.Is(err, resource.ErrNotFound):
		case err != nil:
			a.fail(w, r, err)
			return
		case same:
			back[index] = true
		default:
			taken = append(taken, file.Path)
		}
	}
	if len(taken) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":    "other files took the place of what comes back in the meantime",
			"conflict": "taken",
			"taken":    taken,
		})
		return
	}
	if item.Kind == trash.KindSite {
		problems, err := a.siteComesBack(r.Context(), item)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if len(problems) > 0 {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": problems[0], "conflict": "site", "site_problems": problems,
			})
			return
		}
	}
	// Once begun, it runs to its end even if the client goes away. The settings of access come back as they were, the
	// settings of folders first (they went last), so that nothing is there unprotected in between.
	ctx := access.Carry(context.WithoutCancel(r.Context()))
	restored := 0
	for index := len(item.Files) - 1; index >= 0; index-- {
		if back[index] {
			continue
		}
		if err := a.restoreFile(ctx, item, index); err != nil {
			a.Log.ErrorContext(ctx, "restoring from the trash failed", "path", item.Path,
				"file", item.Files[index].Path, "restored", restored, "of", len(item.Files), "err", err)
			a.fail(w, r, err)
			return
		}
		restored++
	}
	if item.Kind == trash.KindSite {
		if err := a.Sites.Reload(ctx); err != nil {
			a.Log.ErrorContext(ctx, "the site that came back is not read yet", "site", item.Site, "err", err)
		}
	}
	drafts := a.restoreDrafts(ctx, item)
	relinked, notRelinked := a.restoreRelinks(ctx, item)
	if err := a.Trash.Remove(ctx, item.ID); err != nil {
		a.Log.WarnContext(ctx, "a deletion that was brought back stays in the trash", "trash", item.ID, "err", err)
	}
	a.Log.InfoContext(ctx, "restored from the trash", "path", item.Path, "files", restored, "drafts", drafts,
		"relinked", relinked, "not_relinked", len(notRelinked), "user", who.User)
	writeJSON(w, http.StatusOK, map[string]any{
		"path": item.Path, "kind": item.Kind, "site": item.Site, "files": restored, "drafts": drafts,
		"relinked": relinked, "not_relinked": notRelinked,
	})
}

// siteComesBack says what keeps the definition of a deleted site from coming back into the site store as it is now:
// another site took one of its hosts, or is the default now, and the like (nothing for a site that fits).
func (a *API) siteComesBack(ctx context.Context, item *trash.Item) ([]string, error) {
	index := slices.IndexFunc(item.Files, func(f trash.File) bool { return site.NameOf(f.Path) == item.Site })
	if index < 0 {
		return nil, nil
	}
	content, err := a.Trash.Open(ctx, item.ID, index)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(content)
	_ = content.Close()
	if err != nil {
		return nil, err
	}
	def, err := site.ParseDefinition(data)
	if err != nil {
		return nil, nil //nolint:nilerr // a definition that cannot be read comes back as it was, a site with a problem
	}
	entries, err := site.ReadStore(ctx, a.Guarded)
	if err != nil {
		return nil, err
	}
	before := map[string]bool{}
	for _, p := range storeProblems(entries) {
		before[p.String()] = true
	}
	back := site.Entry{Name: item.Site, Path: site.DefinitionPath(item.Site), Definition: def}
	after := append(slices.Clone(entries), back)
	var problems []string
	for _, p := range storeProblems(after) {
		if !before[p.String()] {
			problems = append(problems, p.String())
		}
	}
	return problems, nil
}

// restoreDrafts puts the drafts of the pages of a deletion back, standing on the pages brought back where they stood
// on them as they were deleted; a user who began another draft of a page meanwhile keeps it. It returns how many came
// back.
func (a *API) restoreDrafts(ctx context.Context, item *trash.Item) int {
	if a.Drafts == nil {
		return 0
	}
	count := 0
	for _, kept := range item.Drafts {
		back := kept.Draft
		if kept.Current {
			back.Base = a.versionOf(ctx, back.Path)
		}
		ok, err := a.Drafts.Restore(ctx, &back)
		if err != nil {
			a.Log.WarnContext(ctx, "a draft did not come back from the trash",
				"path", back.Path, "user", back.User, "err", err)
			continue
		}
		if ok {
			count++
		}
	}
	return count
}

// restoreRelinks links the translations a deletion gave a new original to the original brought back again, and the page
// it made their original a translation again, where each still says what the deletion made it say; that page only
// where no other page translates it now. It returns how many it linked, and the pages it left as they are.
func (a *API) restoreRelinks(ctx context.Context, item *trash.Item) (int, []string) {
	linked, left := 0, []string{}
	ordered := slices.Clone(item.Relinks)
	slices.SortStableFunc(ordered, func(x, y trash.Relink) int { // the page made an original last
		return cmp.Compare(boolInt(x.Now == ""), boolInt(y.Now == ""))
	})
	for _, relink := range ordered {
		if !a.stillRelinked(ctx, relink) {
			left = append(left, relink.Path)
			continue
		}
		if err := a.editMeta(ctx, relink.Path, relink.Meta); err != nil {
			a.Log.WarnContext(ctx, "a translation was not linked to its original again",
				"path", relink.Path, "err", err)
			left = append(left, relink.Path)
			continue
		}
		linked++
	}
	return linked, left
}

// stillRelinked says whether the page of a relink says what the deletion made it say: the original it gave it, or (for
// the page it made an original) none, with no other page translating it.
func (a *API) stillRelinked(ctx context.Context, relink trash.Relink) bool {
	loaded, err := a.Guarded.Get(ctx, relink.Path)
	if err != nil {
		return false
	}
	page, err := model.Parse(relink.Path, loaded.Data)
	if err != nil || translationLinks(page)[translation.Field] != relink.Now {
		return false
	}
	if relink.Now != "" {
		return true
	}
	contentSite := a.sites().ForResource(relink.Path)
	if contentSite == nil {
		return false
	}
	contentPath, ok := contentSite.PublicPath(relink.Path)
	if !ok {
		return false
	}
	index, err := a.translationsOf(ctx, contentSite)
	return err == nil && index.Versions(contentPath) == nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// holds says whether the file of a deletion is there as the trash holds it (resource.ErrNotFound: it is not there).
func (a *API) holds(ctx context.Context, file trash.File) (bool, error) {
	there, err := resource.Open(ctx, a.Raw, file.Path)
	if err != nil {
		return false, err
	}
	defer there.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, there); err != nil {
		return false, err
	}
	return hex.EncodeToString(sum.Sum(nil)) == file.Sum, nil
}

// restoreFile writes the file at index of a deletion back where it was.
func (a *API) restoreFile(ctx context.Context, item *trash.Item, index int) error {
	content, err := a.Trash.Open(ctx, item.ID, index)
	if err != nil {
		return err
	}
	defer content.Close()
	file := item.Files[index]
	return resource.PutStream(ctx, a.Raw, file.Path, content, file.Sum)
}

// TrashGone lets go what went with a deletion that the trash let go for good (not one brought back): the comments of
// the visitors below its pages, which waited in case the pages came back.
func (a *API) TrashGone(ctx context.Context, item *trash.Item) {
	if a.Visitors == nil || item.Kind == trash.KindSite {
		return
	}
	contentSite := a.sites().Site(item.Site)
	if contentSite == nil || contentSite.Comments == nil {
		return
	}
	for _, file := range item.Files {
		address, ok := contentSite.PublicPath(file.Path)
		if !ok || !model.IsModelFile(file.Path) {
			continue
		}
		if err := a.Visitors.DropComments(ctx, contentSite, address); err != nil {
			a.Log.WarnContext(ctx, "the comments of a page that went for good stay", "page", address, "err", err)
		}
	}
}

// removeTrash lets a deletion go for good.
func (a *API) removeTrash(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	item, err := a.visibleTrash(r.Context(), who, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if !mayRemoveTrash(who, item) {
		writeErr(w, http.StatusForbidden,
			errors.New("only whoever deleted it, or an administrator, removes it for good"))
		return
	}
	if err := a.Trash.Remove(r.Context(), item.ID); err != nil {
		a.fail(w, r, err)
		return
	}
	a.TrashGone(r.Context(), item)
	a.Log.InfoContext(r.Context(), "removed from the trash for good", "path", item.Path, "user", who.User)
	w.WriteHeader(http.StatusNoContent)
}
