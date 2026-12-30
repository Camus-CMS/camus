package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// This file implements "copy" and "move" (which also covers rename) for a page, a media file or a whole folder of a
// site.
//
// The operation is planned first (see planRelocation) and only then carried out (see carryOut). Planning does all the
// reading and checking and produces a plan that can be shown to the editor as a preview ("dry run"): which files go
// where, which other pages will be updated because they point at what moves, what would collide, what looks suspicious.
// Carrying out only writes, and undoes everything it did if a step fails halfway.
//
// What moving does about references (see pathrewrite.go): by default every other page of the site that points at
// something that moves is rewritten to the new address, so nothing breaks. The editor may turn that off, and may ask
// for a redirect page at the old address of a moved page so that bookmarks and search engines keep working.

// maxRelocatedFiles bounds how many files one operation may touch. A folder bigger than this is almost certainly a
// mistake.
const maxRelocatedFiles = 2000

// maxListedEntries bounds how many moved files a plan lists in full; the total is always reported.
const maxListedEntries = 200

// relocation is what the editor asked for.
type relocation struct {
	From, To string // resource paths: a model file, a media file or a folder
	Move     bool   // false: copy the source and keep it

	// Move only.
	UpdateReferences bool // rewrite references in other pages (default true)
	LeaveRedirect    bool // single page: replace it at the old address by a redirect page

	// Copy only.
	RetargetInsideCopy bool    // folder: references between the copied pages point at the copies
	NewTitle           *string // single page: title of the copy
}

// plannedFile is one file that is copied or moved.
type plannedFile struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"` // page | media | meta (the metadata of a file or folder, see meta_api.go) | other

	content  []byte // what the file at To will contain (already rewritten for pages)
	original []byte // what the file at From contains now
}

// plannedRewrite is another page that has to change because it points at something that moves.
type plannedRewrite struct {
	Path    string        `json:"path"`
	Changes []valueChange `json:"changes"`

	original, rewritten []byte
}

// relocationPlan is the result of planning: everything the editor needs to decide, and everything carryOut needs to do
// it.
type relocationPlan struct {
	Operation  string        `json:"operation"` // copy | move
	Files      []plannedFile `json:"files"`
	TotalFiles int           `json:"total_files"` // without the metadata of the files and folders
	Folder     bool          `json:"folder"`
	Conflicts  []string      `json:"conflicts"` // reasons why this cannot be done (target exists, ...)
	// pages that point at the source but cannot be rewritten safely
	Blocked  []string         `json:"blocked"`
	Rewrites []plannedRewrite `json:"rewrites"` // pages that will be updated
	Warnings []string         `json:"warnings"` // things that are allowed but worth knowing
	// resource path of the redirect page that will be created, if any; redirectBelow: of a moved folder, at its address
	// beside it, sending every address below on as well (see planRedirect)
	RedirectPath  string `json:"redirect"`
	redirectBelow bool
	// empty folders of a moved or copied folder, as they will be created at the target
	EmptyFolders []string `json:"empty_folders"`

	request relocation
	sources map[string]bool // every source path, for quick lookups
	// unseenReferrers counts the pages that refer to what moves that who moves it does not see (see relocator.unseen)
	unseenReferrers int
}

// relocateError is a problem with the request itself (as opposed to a conflict found while planning).
type relocateError struct {
	Status  int
	Message string
}

func (e *relocateError) Error() string { return e.Message }

func badRequest(format string, args ...any) error {
	return &relocateError{Status: http.StatusBadRequest, Message: fmt.Sprintf(format, args...)}
}

// errMetadataAlone refuses a path in a folder "_meta" (see model.InMeta) to what writes, moves, copies or deletes files
// and folders. Metadata change through the metadata of what they describe (meta_api.go), where only a publisher changes
// who may see it (see access.Guard), and go along with it; an operation on them alone would carry a setting of access
// away from what stays, or onto another folder, past that check (see access.Carry).
var errMetadataAlone = badRequest(
	"the metadata of a file or folder go with it and cannot be written, copied, moved or deleted on their own")

// relocator holds what planning and carrying out need.
type relocator struct {
	// guarded validates models on every write (an invalid model is refused) and protects referenced files from
	// deletion.
	guarded resource.ReadWriter
	// raw does not protect anything. It is used to delete the originals of a move, which is only done after the
	// references were handled (or the editor chose not to update them).
	raw   resource.ReadWriter
	sites *site.Registry
	media *media.Policy
	packs *langpack.Set // for the title of a redirect (see redirectPage)
	// unseen says whether who relocates does not see a path (see site.Registry.Hides): its name is not free for them,
	// and a page there that refers to what moves they cannot change (nil: they see everything).
	unseen func(resourcePath string) bool
}

// hides says whether who relocates does not see a path (see relocator.unseen).
func (r *relocator) hides(resourcePath string) bool { return r.unseen != nil && r.unseen(resourcePath) }

// planRelocation checks a request and works out what it would do. It reads, but never writes.
func (r *relocator) planRelocation(ctx context.Context, request relocation) (*relocationPlan, error) {
	request, sourceSite, targetSite, err := r.checkRequest(ctx, request)
	if err != nil {
		return nil, err
	}
	from, target := request.From, request.To
	plan := &relocationPlan{
		Operation: map[bool]string{true: "move", false: "copy"}[request.Move],
		request:   request,
		sources:   map[string]bool{},
		Conflicts: []string{},
		Blocked:   []string{},
		Warnings:  []string{},
		Rewrites:  []plannedRewrite{},
	}

	// Find what we are dealing with: one file, or a folder and the files in it.
	sourceFiles, emptyFolders, isFolder, err := r.collectSourceFiles(ctx, from)
	if err != nil {
		return nil, err
	}
	plan.Folder = isFolder
	for _, file := range sourceFiles {
		plan.sources[file] = true
	}
	if !isFolder {
		if err := r.checkSingleFileTarget(from, target); err != nil {
			return nil, err
		}
	}
	for _, segment := range strings.Split(strings.TrimPrefix(target, "/"), "/") {
		if strings.HasPrefix(segment, ".") {
			return nil, badRequest("names starting with a dot are reserved")
		}
	}

	// How public addresses change: the basis for rewriting references.
	mapping, hasMapping := r.addressMapping(sourceSite, targetSite, from, target, isFolder)
	// Read every file, rewrite the pages among them, and look for collisions with what is already there.
	rewrite := hasMapping && (request.Move || request.RetargetInsideCopy && isFolder)
	for _, sourcePath := range sourceFiles {
		targetPath := target
		if isFolder {
			targetPath = target + strings.TrimPrefix(sourcePath, from)
		}
		if err := r.planFile(ctx, plan, sourcePath, targetPath, mapping, rewrite); err != nil {
			return nil, err
		}
	}
	if !isFolder && !model.IsModelFile(from) {
		if err := r.planCompanion(ctx, plan, from, target); err != nil {
			return nil, err
		}
		if err := r.planCaptions(ctx, plan, from, target); err != nil {
			return nil, err
		}
	}
	for _, file := range plan.Files {
		if file.Kind != "meta" { // the metadata go with what they describe, without counting as files of their own
			plan.TotalFiles++
		}
	}
	r.planEmptyFolders(ctx, plan, emptyFolders, from, target)
	r.checkAddressCollisions(ctx, plan, targetSite, target, isFolder)

	if request.Move {
		if err := r.planReferrers(ctx, plan, sourceSite, mapping, hasMapping); err != nil {
			return nil, err
		}
		if request.LeaveRedirect {
			r.planRedirect(ctx, plan, targetSite, from, target, isFolder)
		}
	} else {
		r.warnAboutBrokenReferencesInCopies(ctx, plan)
	}
	sort.Strings(plan.Conflicts)
	return plan, nil
}

// checkRequest refuses what can never be done: paths outside a site, a move between sites, the root of a site, a
// target inside the source, the files that make a site what it is. It returns the request with both paths as the store
// spells them, and the sites of source and target.
func (r *relocator) checkRequest(
	ctx context.Context,
	request relocation,
) (checked relocation, sourceSite, targetSite *site.Site, err error) {
	from, err := resource.Clean(request.From)
	if err != nil {
		return request, nil, nil, badRequest("invalid source path")
	}
	target, err := resource.Clean(request.To)
	if err != nil {
		return request, nil, nil, badRequest("invalid target path")
	}
	request.From, request.To = from, target

	sourceSite, targetSite = r.sites.ForResource(from), r.sites.ForResource(target)
	switch {
	case sourceSite == nil || targetSite == nil:
		err = badRequest("only pages, media and folders inside a site can be copied or moved")
	case request.Move && sourceSite != targetSite:
		err = badRequest("a move stays inside one site; copy it to the other site and delete the original instead")
	case from == sourceSite.Root || target == targetSite.Root:
		err = badRequest("the root of a site cannot be copied or moved")
	case model.InMeta(from) || model.InMeta(target):
		err = errMetadataAlone
	case target == from || strings.HasPrefix(target, from+"/"):
		err = badRequest("the target must not be the source or inside it")
	default:
		err = refuseSpecialFiles(sourceSite, from, request.Move)
	}
	return request, sourceSite, targetSite, err
}

// planFile reads one file, rewrites the references in it (rewrite: for a page or metadata) and the title of a copied
// page, and notes a conflict when its target exists already.
func (r *relocator) planFile(
	ctx context.Context,
	plan *relocationPlan,
	sourcePath, targetPath string,
	mapping pathMapping,
	rewrite bool,
) error {
	original, err := r.raw.Get(ctx, sourcePath)
	if err != nil {
		return fmt.Errorf("read %s: %w", sourcePath, err)
	}
	file := plannedFile{
		From:     sourcePath,
		To:       targetPath,
		Kind:     r.kindOf(sourcePath),
		original: original.Data,
		content:  original.Data,
	}
	if rewrite && (file.Kind == "page" || file.Kind == "meta") {
		if rewritten, _, err := rewriteContentPaths(string(original.Data), mapping); err != nil {
			plan.Blocked = append(plan.Blocked, sourcePath+": "+err.Error())
		} else {
			file.content = []byte(rewritten)
		}
	}
	request := plan.request
	if file.Kind == "page" && !plan.Folder && !request.Move && request.NewTitle != nil {
		if titled, err := patchYAML(string(file.content), []string{"title"}, *request.NewTitle); err != nil {
			plan.Warnings = append(plan.Warnings,
				"the title of the copy could not be changed automatically; it keeps the title of the original")
		} else {
			file.content = []byte(titled)
		}
	}
	plan.Files = append(plan.Files, file)
	switch exists, _ := r.raw.Exists(ctx, targetPath); {
	case exists:
		plan.Conflicts = append(plan.Conflicts, targetPath+" already exists")
	case r.hides(targetPath): // something may be there that they do not see
		plan.Conflicts = append(plan.Conflicts, targetPath+" is not free")
	}
	return nil
}

// planCompanion takes the metadata of a single file along (a folder holds those of everything in it anyway). Metadata
// that lie at the target already belong to no file (there is none there) and are replaced.
func (r *relocator) planCompanion(ctx context.Context, plan *relocationPlan, from, target string) error {
	companion := model.MetaFileOf(from)
	loaded, err := r.raw.Get(ctx, companion)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", companion, err)
	}
	plan.Files = append(plan.Files, plannedFile{
		From:     companion,
		To:       model.MetaFileOf(target),
		Kind:     "meta",
		original: loaded.Data,
		content:  loaded.Data,
	})
	plan.sources[companion] = true
	return nil
}

// planCaptions takes the captions of a single video along (the WebVTT files beside it, see media.CaptionSuffix),
// named after it at the target: talk.en.vtt goes with talk.mp4 as interview.en.vtt with interview.mp4. They count as
// files of their own; a folder holds them anyway.
func (r *relocator) planCaptions(ctx context.Context, plan *relocationPlan, from, target string) error {
	if media.KindOf(from) != media.KindVideo {
		return nil
	}
	dir := path.Dir(from)
	entries, err := r.raw.List(ctx, dir)
	if err != nil {
		return fmt.Errorf("list %s: %w", dir, err)
	}
	targetBase := strings.TrimSuffix(target, path.Ext(target))
	for _, entry := range entries {
		suffix, ok := media.CaptionSuffix(path.Base(from), entry.Name)
		if !ok || entry.IsDir {
			continue
		}
		source := path.Join(dir, entry.Name)
		if err := r.planFile(ctx, plan, source, targetBase+suffix, pathMapping{}, false); err != nil {
			return err
		}
		plan.sources[source] = true
	}
	return nil
}

// planEmptyFolders takes the empty folders along (an editor made them on purpose): they are created at the target,
// where nothing but a folder may stand.
func (r *relocator) planEmptyFolders(
	ctx context.Context,
	plan *relocationPlan,
	emptyFolders []string,
	from, target string,
) {
	plan.EmptyFolders = []string{}
	for _, folder := range emptyFolders {
		targetFolder := target + strings.TrimPrefix(folder, from)
		plan.EmptyFolders = append(plan.EmptyFolders, targetFolder)
		switch exists, _ := r.raw.Exists(ctx, targetFolder); {
		case exists:
			plan.Conflicts = append(plan.Conflicts, targetFolder+" already exists as a file")
		case r.hides(targetFolder):
			plan.Conflicts = append(plan.Conflicts, targetFolder+" is not free")
		}
	}
}

// refuseSpecialFiles keeps the files that make a site what it is from being moved away.
func refuseSpecialFiles(contentSite *site.Site, from string, isMove bool) error {
	relative, _ := contentSite.Rel(from)
	switch relative {
	case "/_site.yaml", "/_site.yml", "/_navigation.yaml", "/_navigation.yml":
		return badRequest("the site settings and the navigation cannot be copied or moved")
	case "/index.yaml", "/index.yml":
		if isMove {
			return badRequest("the home page cannot be moved or renamed (it can be copied)")
		}
	}
	return nil
}

// collectSourceFiles returns what an operation on `from` concerns: the file itself, or every content file below a
// folder and the empty folders in it (the innermost ones; creating them creates the folders around them). A folder that
// holds nothing but empty folders, or nothing at all, can be moved too.
func (r *relocator) collectSourceFiles(
	ctx context.Context,
	from string,
) (files, emptyFolders []string, isFolder bool, err error) {
	if exists, _ := r.raw.Exists(ctx, from); exists {
		return []string{from}, nil, false, nil
	}
	if _, listErr := r.raw.List(ctx, from); listErr != nil {
		if errors.Is(listErr, resource.ErrNotFound) {
			return nil, nil, false, &relocateError{Status: http.StatusNotFound, Message: from + " does not exist"}
		}
		return nil, nil, false, listErr
	}
	var walk func(dir string) error
	walk = func(dir string) error {
		entries, err := r.raw.List(ctx, dir)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			emptyFolders = append(emptyFolders, dir)
			return nil
		}
		for _, entry := range entries {
			child := path.Join(dir, entry.Name)
			if hiddenSegment(strings.TrimPrefix(child, from)) { // .git, temporary files, ...: not content
				continue
			}
			if entry.IsDir {
				if err := walk(child); err != nil {
					return err
				}
				continue
			}
			files = append(files, child)
			if len(files) > maxRelocatedFiles {
				return badRequest("the folder holds more than %d files; move it in smaller parts", maxRelocatedFiles)
			}
		}
		return nil
	}
	if err := walk(from); err != nil {
		return nil, nil, false, err
	}
	if len(files) == 0 && len(emptyFolders) == 0 {
		return nil, nil, false, badRequest("the folder holds nothing that could be moved")
	}
	sort.Strings(files)
	sort.Strings(emptyFolders)
	return files, emptyFolders, true, nil
}

// hiddenSegment: does any path segment start with a dot?
func hiddenSegment(resourcePath string) bool {
	for _, segment := range strings.Split(resourcePath, "/") {
		if strings.HasPrefix(segment, ".") {
			return true
		}
	}
	return false
}

// checkSingleFileTarget makes sure a renamed file stays what it is: a page stays a page, a media file stays an allowed
// media file.
func (r *relocator) checkSingleFileTarget(from, target string) error {
	switch {
	case model.IsModelFile(from) && !model.IsModelFile(target):
		return badRequest("a page needs a name ending in .yaml")
	case !model.IsModelFile(from) && model.IsModelFile(target):
		return badRequest("a media file cannot become a page")
	case !model.IsModelFile(from) && !r.media.Allowed(target):
		return badRequest("this file type is not allowed for media")
	}
	return nil
}

func (r *relocator) kindOf(resourcePath string) string {
	switch {
	case model.IsModelFile(resourcePath):
		return "page"
	case model.IsMetaFile(resourcePath):
		return "meta"
	case r.media.Allowed(resourcePath):
		return "media"
	}
	return "other"
}

// addressMapping works out how public addresses change. A page's public address is its path without ".yaml"
// ("/news/a"); a media file's is its path inside the site ("/media/logo.png"); a folder's is the folder path, and
// everything below it moves along. ok=false: this operation changes no address that others could point at (for example
// a media-only copy elsewhere).
func (r *relocator) addressMapping(
	sourceSite, targetSite *site.Site,
	from, target string,
	isFolder bool,
) (pathMapping, bool) {
	if isFolder {
		oldAddress, _ := sourceSite.Rel(from)
		newAddress, _ := targetSite.Rel(target)
		return pathMapping{from: oldAddress, to: newAddress, wholeTree: true}, true
	}
	if model.IsModelFile(from) {
		oldAddress, ok1 := sourceSite.PublicPath(from)
		newAddress, ok2 := targetSite.PublicPath(target)
		return pathMapping{from: oldAddress, to: newAddress}, ok1 && ok2
	}
	oldAddress, _ := sourceSite.Rel(from)
	newAddress, _ := targetSite.Rel(target)
	return pathMapping{from: oldAddress, to: newAddress}, true
}

// checkAddressCollisions finds pages whose new address is already taken. A page "b.yaml" and a folder page
// "b/index.yaml" would both answer for "/b", and the file system alone does not notice.
func (r *relocator) checkAddressCollisions(
	ctx context.Context,
	plan *relocationPlan,
	targetSite *site.Site,
	target string,
	isFolder bool,
) {
	for _, file := range plan.Files {
		if file.Kind != "page" {
			continue
		}
		address, ok := targetSite.PublicPath(file.To)
		if !ok {
			continue
		}
		for _, candidate := range targetSite.Candidates(address) {
			if candidate == file.To || plan.sources[candidate] && plan.request.Move {
				continue
			}
			if exists, _ := r.raw.Exists(ctx, candidate); exists {
				plan.Conflicts = append(
					plan.Conflicts,
					fmt.Sprintf("the address %s is already used by %s", address, candidate),
				)
			} else if taken, _ := r.raw.Exists(site.WithAllSites(ctx), candidate); taken && r.hides(candidate) {
				plan.Conflicts = append(plan.Conflicts, fmt.Sprintf("the address %s is not free", address))
			}
		}
	}
	// A file cannot take the name of an existing folder either.
	if !isFolder {
		if _, err := r.raw.List(ctx, target); err == nil {
			plan.Conflicts = append(plan.Conflicts, target+" is an existing folder")
		}
	}
}

// planReferrers looks through the other pages of the site for references to what moves. With UpdateReferences they are
// rewritten; without it the editor only gets told how many pages will point at the old address afterwards. What moves
// in the library is referenced from every site as well (lib:/…): their pages are looked through too.
func (r *relocator) planReferrers(
	ctx context.Context,
	plan *relocationPlan,
	contentSite *site.Site,
	mapping pathMapping,
	hasMapping bool,
) error {
	if !hasMapping {
		return nil
	}
	var stale []string // pages that still point at the old address after the move
	// every page, whoever moves: those they do not see are only counted (see planReferrer)
	all := site.WithAllSites(ctx)
	walk := func(root string, rewrite func(string, pathMapping) (string, []valueChange, error)) error {
		return resource.WalkFiles(all, r.raw, root, func(file string) error {
			return r.planReferrer(all, plan, file, mapping, rewrite, &stale)
		})
	}
	if err := walk(contentSite.Root, rewriteContentPaths); err != nil {
		return err
	}
	if contentSite.IsLibrary() {
		for _, other := range r.sites.Sites() {
			if err := walk(other.Root, rewriteLibRefs); err != nil {
				return err
			}
		}
	}
	if plan.unseenReferrers > 0 {
		if plan.request.UpdateReferences { // they cannot change them: somebody who sees them moves it
			plan.Blocked = append(plan.Blocked, fmt.Sprintf(
				"%d page(s) you do not see refer to this; somebody who sees them can move it, or you move it "+
					"without updating the references", plan.unseenReferrers))
		} else {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf(
				"%d page(s) you do not see will still point at the old address", plan.unseenReferrers))
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		plan.Warnings = append(
			plan.Warnings,
			fmt.Sprintf(
				"%d page(s) will still point at the old address and be broken until you fix them "+
					"(publishing is blocked while links are broken): %s",
				len(stale),
				strings.Join(stale, ", "),
			),
		)
	}
	sort.Slice(plan.Rewrites, func(i, j int) bool { return plan.Rewrites[i].Path < plan.Rewrites[j].Path })
	return nil
}

// planReferrer looks at one page (or metadata) for references to what moves, rewritten by rewrite, and notes the
// rewrite, or the page as one that will still point at the old address (stale).
func (r *relocator) planReferrer(
	ctx context.Context,
	plan *relocationPlan,
	file string,
	mapping pathMapping,
	rewrite func(string, pathMapping) (string, []valueChange, error),
	stale *[]string,
) error {
	if !model.IsModelFile(file) && !model.IsMetaFile(file) || plan.sources[file] || hiddenSegment(file) {
		return nil
	}
	data, err := r.raw.Get(ctx, file)
	if err != nil {
		return err
	}
	rewritten, changes, err := rewrite(string(data.Data), mapping)
	switch {
	case (err != nil || len(changes) > 0) && r.hides(file): // named to nobody who does not see it
		plan.unseenReferrers++
	case err != nil:
		// The page mentions the old address but cannot be rewritten safely. If the editor wants references updated,
		// that blocks the move (a half-updated site is worse than a refused move). If not, the page is just one
		// more that may still point at the old address afterwards.
		if plan.request.UpdateReferences {
			plan.Blocked = append(plan.Blocked, file+": "+err.Error())
		} else {
			*stale = append(*stale, file)
		}
	case len(changes) == 0:
	case plan.request.UpdateReferences:
		plan.Rewrites = append(
			plan.Rewrites,
			plannedRewrite{Path: file, Changes: changes, original: data.Data, rewritten: []byte(rewritten)},
		)
	default:
		*stale = append(*stale, file)
	}
	return nil
}

// planRedirect arranges for a redirect page at the old address of a moved page, or of a moved folder: there a page at
// the address of the folder (archive.yaml beside the folder archive) that sends every address below it on as well
// (fields.below), to the same place below the folder's new address, which its index page has to give. A media file
// has no page address.
func (r *relocator) planRedirect(
	ctx context.Context, plan *relocationPlan, targetSite *site.Site, from, target string, isFolder bool,
) {
	if !isFolder {
		if !model.IsModelFile(from) {
			plan.Warnings = append(plan.Warnings,
				"a redirect can only be left for a page or a folder; none was created")
			return
		}
		if _, ok := targetSite.PublicPath(target); !ok {
			return
		}
		// carryOut overwrites the original with the redirect page instead of deleting it.
		plan.RedirectPath = from
		return
	}
	_, leadsSomewhere := targetSite.PublicPath(path.Join(target, "index.yaml"))
	if !leadsSomewhere || !plan.sources[path.Join(from, "index.yaml")] {
		plan.Warnings = append(plan.Warnings,
			"a redirect for a folder needs its index page, to lead to; none was created")
		return
	}
	at := from + ".yaml"
	if taken, err := r.raw.Exists(ctx, at); err != nil || taken {
		plan.Warnings = append(plan.Warnings, "a page lies at the address of the folder; no redirect was created")
		return
	}
	plan.RedirectPath, plan.redirectBelow = at, true
}

// redirectPage is the redirect page at the old address of a page that moved, from and to being its files; below: one
// that sends every address below the old one on as well (a moved folder). Its title is in the language of the pages
// there: the editors read it among theirs, in the lists and in what a release publishes.
func (r *relocator) redirectPage(from, to string, below bool) []byte {
	oldSite := r.sites.ForResource(from)
	oldAddress, _ := oldSite.PublicPath(from)
	newAddress, _ := r.sites.ForResource(to).PublicPath(to)
	title := r.packs.String(oldSite.LanguageOf(oldAddress), langpack.Site, "Moved from {address}")
	return redirectModel(fillParams(title, map[string]string{"address": oldAddress}), "ref:"+newAddress,
		http.StatusMovedPermanently, below)
}

// warnAboutBrokenReferencesInCopies reports references in the copied pages that do not resolve at their new place. That
// is allowed (the original may have been fine, the copy lives in another site), but publishing is blocked until they
// are fixed, so the editor should hear about it now.
func (r *relocator) warnAboutBrokenReferencesInCopies(ctx context.Context, plan *relocationPlan) {
	index, err := linkcheck.BuildIndex(ctx, r.raw, r.sites)
	if err != nil {
		return
	}
	copied := map[string]bool{}
	for _, file := range plan.Files {
		if file.Kind == "page" {
			index.Add(file.To, file.content)
			copied[file.To] = true
		} else {
			index.Add(file.To, nil)
		}
	}
	var broken []string
	for _, problem := range index.Report().Broken {
		if copied[problem.From] {
			broken = append(broken, fmt.Sprintf("%s → %s", problem.From, problem.Ref))
		}
	}
	if len(broken) > 0 {
		sort.Strings(broken)
		if len(broken) > 10 {
			broken = append(broken[:10], fmt.Sprintf("… and %d more", len(broken)-10))
		}
		plan.Warnings = append(
			plan.Warnings,
			"references in the copy that point at nothing: "+strings.Join(broken, "; "),
		)
	}
}

// carryOut performs a plan: it writes the new files, updates the referring pages, and finally removes the originals (or
// turns the original page into a redirect). If any step fails, everything done so far is undone.
func (r *relocator) carryOut(ctx context.Context, plan *relocationPlan) (err error) {
	// Once begun, the move is carried through (or undone) even if the client goes away: a store that honors
	// cancellation (the SQL driver) would otherwise refuse every further write, and the site would be left half moved
	// with an undo that cannot run.
	ctx = context.WithoutCancel(ctx)
	var done relocationUndo
	defer func() {
		if err == nil {
			return
		}
		if problems := done.undo(ctx, r.raw); len(problems) > 0 {
			err = fmt.Errorf("%w (and the undo was incomplete: %s)", err, strings.Join(problems, "; "))
		} else {
			err = fmt.Errorf("%w (everything was undone)", err)
		}
	}()
	// 1. The new files, and the empty folders.
	if err = r.writeNewFiles(ctx, plan, &done); err != nil {
		return err
	}
	if !plan.request.Move {
		return nil
	}
	// 2. The pages that pointed at the old address.
	for _, page := range plan.Rewrites {
		if err = r.guarded.Put(ctx, page.Path, page.rewritten); err != nil {
			return fmt.Errorf("update %s: %w", page.Path, err)
		}
		done.updatedPages = append(done.updatedPages, page)
	}
	// 3. The originals disappear, or the original page becomes a redirect.
	if err = r.removeOriginals(ctx, plan, &done); err != nil {
		return err
	}
	r.pruneEmptied(ctx, plan)
	return nil
}

// relocationUndo records what carryOut did, so that it can be undone when a later step fails.
type relocationUndo struct {
	createdFiles   []string         // new files, to delete again
	updatedPages   []plannedRewrite // referring pages, to restore
	removedOrigins []plannedFile    // deleted originals, to restore
	redirected     *plannedFile     // an original that was overwritten by a redirect page
	redirectBelow  string           // the redirect page left beside a moved folder, to delete again
}

// undo puts back what was changed or deleted and deletes what was created. It returns what it could not undo.
func (u *relocationUndo) undo(ctx context.Context, rw resource.ReadWriter) []string {
	var problems []string
	restore := func(resourcePath string, data []byte) {
		if err := rw.Put(ctx, resourcePath, data); err != nil {
			problems = append(problems, err.Error())
		}
	}
	for _, page := range u.updatedPages {
		restore(page.Path, page.original)
	}
	for _, file := range u.removedOrigins {
		restore(file.From, file.original)
	}
	if u.redirected != nil {
		restore(u.redirected.From, u.redirected.original)
	}
	for _, created := range append(u.createdFiles, u.redirectBelow) {
		if created == "" {
			continue
		}
		if err := rw.Delete(ctx, created); err != nil {
			problems = append(problems, err.Error())
		}
	}
	return problems
}

// writeNewFiles writes the files at their targets (the guarded writer refuses an invalid page, so a bad rewrite cannot
// reach the disk) and creates the empty folders. A store without folders of its own has none to bring along; on an
// undo the folders stay, like the folders of the new files: an empty folder is not content.
func (r *relocator) writeNewFiles(ctx context.Context, plan *relocationPlan, done *relocationUndo) error {
	for _, file := range plan.Files {
		if err := r.guarded.Put(ctx, file.To, file.content); err != nil {
			return fmt.Errorf("write %s: %w", file.To, err)
		}
		done.createdFiles = append(done.createdFiles, file.To)
	}
	maker, ok := r.raw.(resource.DirMaker)
	if !ok {
		return nil
	}
	for _, folder := range plan.EmptyFolders {
		err := maker.MakeDir(ctx, folder)
		if err != nil && !errors.Is(err, resource.ErrExists) && !errors.Is(err, resource.ErrNoEmptyFolders) {
			return fmt.Errorf("create the folder %s: %w", folder, err)
		}
	}
	return nil
}

// removeOriginals deletes the originals of a move, through the unguarded writer: whoever still pointed at them was
// either updated or left alone on purpose. The original of RedirectPath becomes a redirect page instead.
func (r *relocator) removeOriginals(ctx context.Context, plan *relocationPlan, done *relocationUndo) error {
	for index := range plan.Files {
		file := plan.Files[index]
		if plan.RedirectPath == file.From {
			if err := r.raw.Put(ctx, file.From, r.redirectPage(file.From, file.To, false)); err != nil {
				return fmt.Errorf("write the redirect at %s: %w", file.From, err)
			}
			done.redirected = &plan.Files[index]
			continue
		}
		if err := r.raw.Delete(ctx, file.From); err != nil {
			return fmt.Errorf("remove %s: %w", file.From, err)
		}
		done.removedOrigins = append(done.removedOrigins, file)
	}
	if plan.redirectBelow {
		redirect := r.redirectPage(plan.RedirectPath, path.Join(plan.request.To, "index.yaml"), true)
		if err := r.raw.Put(ctx, plan.RedirectPath, redirect); err != nil {
			return fmt.Errorf("write the redirect at %s: %w", plan.RedirectPath, err)
		}
		done.redirectBelow = plan.RedirectPath
	}
	return nil
}

// pruneEmptied removes what is left of the moved folder, and the folders the move emptied on its way up. Only that
// path: an empty folder beside it was made on purpose and stays. (Cosmetic: an empty folder left behind is harmless,
// so a failure here is not an error.)
func (r *relocator) pruneEmptied(ctx context.Context, plan *relocationPlan) {
	pruner, ok := r.raw.(resource.DirPruner)
	if !ok {
		return
	}
	for _, file := range plan.Files {
		if file.Kind == "meta" && !plan.Folder { // the folder "_meta" the metadata of a single file left
			_ = pruner.PruneEmptyDirs(ctx, file.From)
		}
	}
	_ = pruner.PruneEmptyDirs(ctx, plan.request.From)
}

// listedFiles shortens the file list for the response: at most maxListedEntries files, the total is reported
// separately.
func (plan *relocationPlan) listedFiles() []plannedFile {
	if len(plan.Files) <= maxListedEntries {
		return plan.Files
	}
	return plan.Files[:maxListedEntries]
}
