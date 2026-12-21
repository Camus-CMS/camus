package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/trash"
)

// Deleting more than one file at once: a folder with everything in it, or the pages, files and folders an editor
// chose in a list.
//
//	POST /_camus/api/folders/delete   {"path": "/sites/blog/guides", "dry_run": true}
//	                                  what would be deleted? / delete it
//	POST /_camus/api/files/delete     {"paths": ["/sites/blog/old.yaml", "/sites/blog/drafts"], "dry_run": true}
//	                                  the same for several pages, files and folders
//
// The answer to a dry run says what goes, and which pages elsewhere would be left pointing at something that is gone,
// which blocks the deletion (the protection a single page has). References among what goes do not count: those pages
// go with it. Every path chosen goes into the trash as a deletion of its own, so each comes back alone as well.

// maxDeletedFiles bounds how many files one deletion may remove. A bigger folder is almost certainly a mistake.
const maxDeletedFiles = 5000

// maxChosenPaths bounds how many paths one request names.
const maxChosenPaths = 1000

// maxListedFiles bounds the list of files in an answer.
const maxListedFiles = 50

func (a *API) registerDeletion(mux *http.ServeMux) {
	mux.HandleFunc("POST /_camus/api/folders/delete", a.need(RoleEditor, a.deleteFolder))
	mux.HandleFunc("POST /_camus/api/files/delete", a.need(RoleEditor, a.deleteFiles))
}

// deletion is the answer to a deletion, as a dry run and for real: of a folder (Path), or of the paths chosen (Paths).
type deletion struct {
	Path       string     `json:"path,omitempty"`
	Paths      []string   `json:"paths,omitempty"`
	DryRun     bool       `json:"dry_run"`
	Done       bool       `json:"done"`
	TotalFiles int        `json:"total_files"`
	Pages      int        `json:"pages"`
	Media      int        `json:"media"` // everything that is not a page
	Files      []string   `json:"files"` // at most maxListedFiles
	Referrers  []referrer `json:"referrers"`
	// pages elsewhere that use a folder that goes as the source of a list (a path value, not a reference); UsesUnseen
	// counts those who asks does not see, which Uses leaves out
	Uses       []string `json:"uses"`
	UsesUnseen int      `json:"uses_unseen,omitempty"`
	Blocked    []string `json:"blocked"`
	Error      string   `json:"error,omitempty"`
	// trashed: where a single path went in the trash; that something is too large for it (the dry run says so
	// beforehand)
	trashed
	// Deleted: where each path went in the trash, in the order chosen
	Deleted []deletedPart `json:"deleted,omitempty"`
	parts   []deletionPart
	files   []string // all of them
}

// deletionPart is a path chosen with all the files that go with it: a page alone, a file with its metadata, a folder
// with everything below it.
type deletionPart struct {
	path  string
	kind  string // trash.KindPage, KindFile or KindFolder
	files []string
}

// deletedPart says where a path chosen went in the trash.
type deletedPart struct {
	Path string `json:"path"`
	trashed
}

// referrer: a file that goes which pages that stay still refer to; Unseen counts those in hidden parts of a site who
// asks does not see, which From leaves out.
type referrer struct {
	Path   string   `json:"path"`
	From   []string `json:"from"`
	Unseen int      `json:"unseen,omitempty"`
}

func (a *API) deleteFolder(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		Path   string `json:"path"`
		DryRun bool   `json:"dry_run"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	// a folder that holds what who does not see, they would delete only in part
	if !a.admits(who, in.Path) {
		a.fail(w, r, fmt.Errorf("%w: %s", resource.ErrNotFound, in.Path))
		return
	}
	if a.refuseConcealed(w, who, in.Path) {
		return
	}
	// Planning and doing happen under the lock that saves a page, so nothing is added to the folder in between.
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	folder, _, err := a.folderIn(in.Path)
	if err == nil {
		if _, listErr := a.Raw.List(r.Context(), folder); errors.Is(listErr, resource.ErrNotFound) {
			err = &relocateError{Status: http.StatusNotFound, Message: folder + " is not a folder"}
		} else {
			err = listErr
		}
	}
	var plan *deletion
	if err == nil {
		plan, err = a.planDeletion(r.Context(), who, []deletionPart{{path: folder, kind: trash.KindFolder}})
	}
	if err != nil {
		a.failDeletion(w, r, err)
		return
	}
	plan.Path = folder
	a.finishDeletion(w, r, who, plan, in.DryRun)
}

// deleteFiles deletes the pages, files and folders chosen, as one: the references among them do not hold it up.
func (a *API) deleteFiles(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	var in struct {
		Paths  []string `json:"paths"`
		DryRun bool     `json:"dry_run"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	if len(in.Paths) == 0 || len(in.Paths) > maxChosenPaths {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("name between 1 and %d paths", maxChosenPaths))
		return
	}
	for _, chosen := range in.Paths {
		// what who does not see is not there for them; a folder that holds such, they would delete only in part
		if !a.admits(who, chosen) {
			a.fail(w, r, fmt.Errorf("%w: %s", resource.ErrNotFound, chosen))
			return
		}
		if a.refuseConcealed(w, who, chosen) {
			return
		}
	}
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	parts, err := a.deletionParts(r.Context(), in.Paths)
	var plan *deletion
	if err == nil {
		plan, err = a.planDeletion(r.Context(), who, parts)
	}
	if err != nil {
		a.failDeletion(w, r, err)
		return
	}
	for _, part := range parts {
		plan.Paths = append(plan.Paths, part.path)
	}
	a.finishDeletion(w, r, who, plan, in.DryRun)
}

func (a *API) failDeletion(w http.ResponseWriter, r *http.Request, err error) {
	var problem *relocateError
	if errors.As(err, &problem) {
		writeErr(w, problem.Status, problem)
		return
	}
	a.fail(w, r, err)
}

// deletionParts resolves the paths chosen to what each is: a page, a file or a folder of a site. A path that lies in
// a folder chosen as well goes with it, and a path named twice counts once. The root of a site, its metadata alone and
// anything outside the sites are refused.
func (a *API) deletionParts(ctx context.Context, chosen []string) ([]deletionPart, error) {
	cleaned := make([]string, 0, len(chosen))
	for _, raw := range chosen {
		resourcePath, err := resource.Clean(raw)
		if err != nil {
			return nil, badRequest("invalid path")
		}
		if model.InMeta(resourcePath) {
			return nil, errMetadataAlone
		}
		contentSite := a.sites().ForResource(resourcePath)
		if contentSite == nil {
			return nil, badRequest("%s does not lie inside a site", resourcePath)
		}
		if resourcePath == contentSite.Root {
			return nil, badRequest("the root folder of a site cannot be deleted")
		}
		cleaned = append(cleaned, resourcePath)
	}
	sort.Strings(cleaned) // a folder comes before what lies in it
	var parts []deletionPart
	for _, resourcePath := range cleaned {
		covered := false
		for _, earlier := range parts {
			covered = covered || resourcePath == earlier.path ||
				earlier.kind == trash.KindFolder && strings.HasPrefix(resourcePath, earlier.path+"/")
		}
		if covered {
			continue
		}
		isFile, err := a.Raw.Exists(ctx, resourcePath)
		if err != nil {
			return nil, err
		}
		switch {
		case isFile && model.IsModelFile(resourcePath):
			parts = append(parts, deletionPart{path: resourcePath, kind: trash.KindPage})
		case isFile:
			parts = append(parts, deletionPart{path: resourcePath, kind: trash.KindFile})
		default:
			if _, listErr := a.Raw.List(ctx, resourcePath); listErr != nil {
				if errors.Is(listErr, resource.ErrNotFound) {
					return nil, fmt.Errorf("%w: %s", resource.ErrNotFound, resourcePath)
				}
				return nil, listErr
			}
			parts = append(parts, deletionPart{path: resourcePath, kind: trash.KindFolder})
		}
	}
	return parts, nil
}

// planDeletion finds the files of every part (see deletionPart) and what would be left pointing at them: from every
// page that stays, whoever asks, those they do not see only counted (see seenOnly).
func (a *API) planDeletion(ctx context.Context, who *authz.Principal, parts []deletionPart) (*deletion, error) {
	plan := &deletion{Files: []string{}, Referrers: []referrer{}, Uses: []string{}, Blocked: []string{}}
	for i := range parts {
		part := &parts[i]
		if err := a.collectPartFiles(ctx, part, plan); err != nil {
			return nil, err
		}
		plan.files = append(plan.files, part.files...)
		if len(plan.files) > maxDeletedFiles {
			return nil, badRequest("the deletion holds more than %d files; delete it in smaller parts", maxDeletedFiles)
		}
	}
	plan.parts = parts
	sort.Strings(plan.files)
	plan.TotalFiles = len(plan.files)
	for _, file := range plan.files {
		switch {
		case model.IsMetaFile(file): // the metadata go with what they describe
		case model.IsModelFile(file) && !hiddenSegment(file):
			plan.Pages++
		default:
			plan.Media++
		}
	}
	plan.Files = plan.files
	if len(plan.Files) > maxListedFiles {
		plan.Files = plan.Files[:maxListedFiles]
	}

	// Pages that stay and refer to something that goes (references protect a single page; they protect what goes
	// together just the same, except that references from what goes as well do not count).
	all := site.WithAllSites(ctx)
	backlinks, err := linkcheck.Backlinks(all, a.Raw, a.sites())
	if err != nil {
		return nil, err
	}
	goes := func(p string) bool {
		for _, part := range parts {
			if p == part.path || part.kind == trash.KindFolder && strings.HasPrefix(p, part.path+"/") {
				return true
			}
		}
		return false
	}
	for _, file := range plan.files {
		var staying []string
		for _, from := range backlinks[file] {
			if !goes(from) {
				staying = append(staying, from)
			}
		}
		if len(staying) > 0 {
			sort.Strings(staying)
			seen, unseen := a.seenOnly(who, staying)
			plan.Referrers = append(plan.Referrers, referrer{Path: file, From: orEmpty(seen), Unseen: unseen})
		}
	}
	var uses []string
	for _, part := range parts {
		if part.kind != trash.KindFolder {
			continue
		}
		found, err := a.pagesUsingFolderAsSource(all, a.sites().ForResource(part.path), part.path)
		if err != nil {
			return nil, err
		}
		for _, page := range found {
			if !goes(page) && !slices.Contains(uses, page) {
				uses = append(uses, page)
			}
		}
	}
	sort.Strings(uses)
	plan.Uses, plan.UsesUnseen = a.seenOnly(who, uses)
	plan.Uses = orEmpty(plan.Uses)
	return plan, nil
}

// collectPartFiles finds the files of a part: a page alone, a file with its metadata, a folder with everything below
// it (but never a Git repository inside it).
func (a *API) collectPartFiles(ctx context.Context, part *deletionPart, plan *deletion) error {
	switch part.kind {
	case trash.KindPage:
		part.files = []string{part.path}
	case trash.KindFile:
		part.files = []string{part.path}
		if meta := a.metaOfDeleted(ctx, part.path); meta != "" {
			part.files = append(part.files, meta)
		}
	default:
		err := resource.WalkFiles(ctx, a.Raw, part.path, func(file string) error {
			if strings.Contains(file+"/", "/.git/") {
				const why = ": a git repository inside the folder is not deleted from here"
				plan.Blocked = append(plan.Blocked, file+why)
			}
			part.files = append(part.files, file)
			if len(part.files) > maxDeletedFiles {
				return badRequest("the deletion holds more than %d files; delete it in smaller parts", maxDeletedFiles)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// finishDeletion answers a dry run with the plan, refuses a deletion that would leave references pointing at nothing,
// and carries out every other.
func (a *API) finishDeletion(
	w http.ResponseWriter, r *http.Request, who *authz.Principal, plan *deletion, dryRun bool,
) {
	for _, file := range plan.files {
		if err := a.mayWrite(r.Context(), who, file); err != nil {
			a.fail(w, r, err)
			return
		}
	}
	plan.DryRun = dryRun
	if dryRun {
		if a.Trash != nil {
			for _, part := range plan.parts {
				fits, err := a.Trash.Fits(r.Context(), a.Raw, part.files)
				if err != nil {
					a.fail(w, r, err)
					return
				}
				plan.TooLarge = plan.TooLarge || !fits
			}
		}
		writeJSON(w, http.StatusOK, plan)
		return
	}
	if len(plan.Blocked) > 0 || len(plan.Referrers) > 0 {
		plan.Error = "nothing can be deleted while pages that stay still refer to what would go"
		if plan.Path != "" {
			plan.Error = "the folder cannot be deleted while pages still refer to what is in it"
		}
		writeJSON(w, http.StatusConflict, plan)
		return
	}
	if err := a.carryOutDeletion(r.Context(), who, plan); err != nil {
		var halfway *halfwayError
		if errors.As(err, &halfway) {
			plan.Error = halfway.Error()
			writeJSON(w, http.StatusInternalServerError, plan)
			return
		}
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "deleted", "paths", len(plan.parts), "files", len(plan.files), "user", who.User)
	writeJSON(w, http.StatusOK, plan)
}

// halfwayError: a deletion stopped after some of its files were gone.
type halfwayError struct {
	deleted, total int
	file           string
	err            error
}

func (e *halfwayError) Error() string {
	return fmt.Sprintf("%d of %d files were deleted before %s could not be removed: %v",
		e.deleted, e.total, e.file, e.err)
}

// carryOutDeletion keeps every part in the trash first, as a deletion of its own (when one cannot be kept, nothing
// goes), and then deletes the files. Once begun, it runs to its end even if the client goes away (a store that honors
// cancellation would stop halfway). A folder takes its settings of access away with it, the settings of its folders
// last: should it stop halfway, what is left is protected as before. A file takes its metadata along.
func (a *API) carryOutDeletion(ctx context.Context, who *authz.Principal, plan *deletion) error {
	ctx = access.Carry(context.WithoutCancel(ctx))
	kept := make([]trashed, 0, len(plan.parts))
	for i := range plan.parts {
		part := &plan.parts[i]
		if part.kind == trash.KindFolder {
			part.files = access.FolderMetaLast(part.files)
		}
		where, err := a.toTrash(ctx, who, trash.Item{Kind: part.kind, Path: part.path}, part.files)
		if err != nil {
			for _, earlier := range kept {
				a.untrash(ctx, earlier)
			}
			return err
		}
		kept = append(kept, where)
	}
	deleted := 0
	for i, part := range plan.parts {
		plan.Deleted = append(plan.Deleted, deletedPart{Path: part.path, trashed: kept[i]})
		plan.TooLarge = plan.TooLarge || kept[i].TooLarge
		if part.kind == trash.KindFolder {
			for _, file := range part.files {
				if err := a.Raw.Delete(ctx, file); err != nil && !errors.Is(err, resource.ErrNotFound) {
					a.Log.ErrorContext(ctx, "deletion failed", "path", part.path, "file", file, "err", err)
					return &halfwayError{deleted: deleted, total: len(plan.files), file: file, err: err}
				}
				deleted++
			}
			if pruner, ok := a.Raw.(resource.DirPruner); ok {
				_ = pruner.PruneEmptyDirs(ctx, part.path) // cosmetic: the directories left empty
			}
			continue
		}
		if err := a.Raw.Delete(ctx, part.path); err != nil && !errors.Is(err, resource.ErrNotFound) {
			a.Log.ErrorContext(ctx, "deletion failed", "path", part.path, "err", err)
			return &halfwayError{deleted: deleted, total: len(plan.files), file: part.path, err: err}
		}
		deleted += len(part.files)
		if part.kind == trash.KindFile {
			a.dropMeta(ctx, part.path) // the metadata go with it, and an empty folder of them as well
		}
	}
	if len(plan.parts) == 1 {
		plan.trashed = kept[0]
	}
	a.dropDrafts(ctx, plan.files...)
	plan.Done = true
	return nil
}

// pagesUsingFolderAsSource finds the pages outside the folder that name it as a path value ("source: /posts"), the way
// a list element does. The link index does not know those (they are not references), and a list over a folder that is
// gone is silently empty.
func (a *API) pagesUsingFolderAsSource(ctx context.Context, contentSite *site.Site, folder string) ([]string, error) {
	public, ok := contentSite.Rel(folder)
	if !ok {
		return []string{}, nil
	}
	uses := []string{}
	err := resource.WalkFiles(ctx, a.Raw, contentSite.Root, func(file string) error {
		if !model.IsModelFile(file) || hiddenSegment(file) || file == folder || strings.HasPrefix(file, folder+"/") {
			return nil
		}
		loaded, err := a.Raw.Get(ctx, file)
		if err != nil {
			return err
		}
		pageModel, err := model.Parse(file, loaded.Data)
		if err != nil {
			return nil
		}
		if mentionsPath(pageModel.Fields, public) {
			uses = append(uses, file)
		}
		return nil
	})
	sort.Strings(uses)
	return uses, err
}

// mentionsPath: does any text in the value equal the path or lie below it? Only whole values count ("/posts",
// "/posts/2026"), so a sentence that happens to contain the word does not.
func mentionsPath(value any, folder string) bool {
	switch value := value.(type) {
	case string:
		clean := path.Clean(strings.TrimSpace(value))
		return strings.HasPrefix(value, "/") && (clean == folder || strings.HasPrefix(clean, folder+"/"))
	case map[string]any:
		for _, inner := range value {
			if mentionsPath(inner, folder) {
				return true
			}
		}
	case []any:
		for _, inner := range value {
			if mentionsPath(inner, folder) {
				return true
			}
		}
	}
	return false
}
