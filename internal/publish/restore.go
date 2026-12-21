package publish

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
)

// Bring back single files or folders from a release into the working tree (instead of the whole release, like
// checkout). Planning uses the same comparison as the overview of changes:
//
//		missing   not (or no longer) present in the working tree: is restored
//		differs   different in the working tree than in the release: stays untouched unless Overwrite is set
//		equal     nothing to do
//
// Before the first write the permission (Check) and validity (Validate) of all affected
// files are checked: if one fails, nothing is written.

// ErrNotInRelease means the path does not occur in this release.
var ErrNotInRelease = errors.New("not in this release")

// RestoreOptions say how files are brought back from a release (see Publisher.Restore).
type RestoreOptions struct {
	Overwrite bool // overwrite differing files too (discards the changes in the working tree)
	DryRun    bool // only plan and check

	// Check is called for every file to be written (permission); an error aborts everything.
	Check func(path string) error
	// Validate checks the content of every file to be written for which NeedsValidation is true (e.g. models).
	NeedsValidation func(path string) bool
	Validate        func(path string, data []byte) error
}

// RestoreResult says what a restore did (or, in a dry run, would do).
type RestoreResult struct {
	Release   string   `json:"release"`
	Path      string   `json:"path"`
	DryRun    bool     `json:"dry_run"`
	Files     int      `json:"files"`     // files of the release under the path
	Restore   []string `json:"restore"`   // were missing in the working tree: are restored
	Overwrite []string `json:"overwrite"` // differed and are overwritten (only with Overwrite)
	Skipped   []string `json:"skipped"`   // differed and stay untouched (without Overwrite)
	Same      int      `json:"same"`      // unchanged
}

// RestoreProblem is a file that cannot be restored, with the reason.
type RestoreProblem struct {
	Path string
	Err  error
}

// RestoreProblemsError means at least one file is not valid; nothing was written.
type RestoreProblemsError struct{ Problems []RestoreProblem }

func (e *RestoreProblemsError) Error() string {
	return fmt.Sprintf("%d file(s) cannot be restored; nothing was written", len(e.Problems))
}

// Strings returns the problems as "path: reason" (for responses and display).
func (e *RestoreProblemsError) Strings() []string {
	out := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		out[i] = p.Path + ": " + p.Err.Error()
	}
	return out
}

func inPrefix(fp, prefix string) bool {
	return prefix == "/" || fp == prefix || strings.HasPrefix(fp, prefix+"/")
}

// compareWorking compares a release with the working tree without reading titles (unlike Diff).
// "deleted" here means: present in the release, not in the working tree.
func (p *Publisher) compareWorking(
	ctx context.Context,
	release *Release,
	src resource.Driver,
	filter func(string) bool,
) (map[string]string, error) {
	work, err := p.scanAll(ctx, src)
	if err != nil {
		return nil, err
	}
	c := newCollector(p, 1<<30, release.ID, "working tree", filter)
	if err := c.compare(ctx, p.storeNode(release.Root), work, "/"); err != nil {
		return nil, err
	}
	kinds := map[string]string{}
	for _, ch := range c.finish().Changes {
		kinds[ch.Path] = ch.Kind
	}
	return kinds, nil
}

// Restore brings prefix (a file or a folder) from the release id into the working tree work.
func (p *Publisher) Restore(
	ctx context.Context,
	id, prefix string,
	work resource.ReadWriter,
	opts RestoreOptions,
) (*RestoreResult, error) {
	release, err := p.Store.GetRelease(ctx, id)
	if err != nil {
		return nil, err
	}
	prefix, err = resource.Clean(prefix)
	if err != nil {
		return nil, ErrInvalidPath
	}
	hashes, err := p.filesUnder(ctx, release, prefix)
	if err != nil {
		return nil, err
	}
	if len(hashes) == 0 {
		return nil, fmt.Errorf("%w: %s (release %s)", ErrNotInRelease, prefix, id)
	}
	kinds, err := p.compareWorking(ctx, release, work, func(fp string) bool { return inPrefix(fp, prefix) })
	if err != nil {
		return nil, err
	}
	res := &RestoreResult{
		Release:   release.ID,
		Path:      prefix,
		DryRun:    opts.DryRun,
		Files:     len(hashes),
		Restore:   []string{},
		Overwrite: []string{},
		Skipped:   []string{},
	}
	writes := res.plan(hashes, kinds, opts.Overwrite)
	// Check everything before anything is written.
	if err := p.checkRestore(ctx, writes, hashes, opts); err != nil {
		return nil, err
	}
	if opts.DryRun {
		return res, nil
	}
	for _, fp := range writes {
		if err := p.restoreFile(ctx, work, fp, hashes[fp]); err != nil {
			return res, fmt.Errorf("restore %s: %w", fp, err)
		}
	}
	return res, nil
}

// restoreFile writes a file of a release (the blob hash) back into the working tree: a model read into memory, any
// other file (a video, say) as a stream.
func (p *Publisher) restoreFile(ctx context.Context, work resource.ReadWriter, fp, hash string) error {
	if model.IsModelFile(fp) || model.IsMetaFile(fp) {
		data, err := p.Store.GetBlob(ctx, hash)
		if err != nil {
			return err
		}
		return work.Put(ctx, fp, data)
	}
	blob, _, err := p.Store.OpenBlob(ctx, hash)
	if err != nil {
		return err
	}
	defer blob.Close()
	return resource.PutStream(ctx, work, fp, blob, hash)
}

// filesUnder returns the files of the release below prefix (path → hash of the content).
func (p *Publisher) filesUnder(ctx context.Context, release *Release, prefix string) (map[string]string, error) {
	hashes := map[string]string{}
	err := WalkTree(ctx, p.Store, release.Root, func(fp, hash string) error {
		if inPrefix(fp, prefix) && !skipPath(fp) {
			hashes[fp] = hash
		}
		return nil
	})
	return hashes, err
}

// plan sorts the files of the release by what a restore does with them, as kinds compares them with the working tree:
// a missing one comes back, a differing one is overwritten (with overwrite) or skipped, an equal one stays. It returns
// the files to write, in order.
func (res *RestoreResult) plan(hashes, kinds map[string]string, overwrite bool) []string {
	paths := make([]string, 0, len(hashes))
	for fp := range hashes {
		paths = append(paths, fp)
	}
	sort.Strings(paths)
	var writes []string
	for _, fp := range paths {
		switch kinds[fp] {
		case "deleted":
			res.Restore = append(res.Restore, fp)
			writes = append(writes, fp)
		case "modified":
			if overwrite {
				res.Overwrite = append(res.Overwrite, fp)
				writes = append(writes, fp)
			} else {
				res.Skipped = append(res.Skipped, fp)
			}
		default:
			res.Same++
		}
	}
	return writes
}

// checkRestore asks opts.Check about every file to write, and validates the content of those that need it: one that is
// not valid makes a RestoreProblemsError.
func (p *Publisher) checkRestore(
	ctx context.Context,
	writes []string,
	hashes map[string]string,
	opts RestoreOptions,
) error {
	if opts.Check != nil {
		for _, fp := range writes {
			if err := opts.Check(fp); err != nil {
				return err
			}
		}
	}
	if opts.Validate == nil {
		return nil
	}
	var problems []RestoreProblem
	for _, fp := range writes {
		if opts.NeedsValidation != nil && !opts.NeedsValidation(fp) {
			continue
		}
		data, err := p.Store.GetBlob(ctx, hashes[fp])
		if err != nil {
			return err
		}
		if err := opts.Validate(fp, data); err != nil {
			problems = append(problems, RestoreProblem{Path: fp, Err: err})
		}
	}
	if len(problems) > 0 {
		return &RestoreProblemsError{Problems: problems}
	}
	return nil
}

// BrowseEntry is an entry in the content of a release, with the comparison to the working tree.
type BrowseEntry struct {
	Name    string `json:"name"`
	Dir     bool   `json:"dir"`
	Status  string `json:"status,omitempty"`  // files: same | differs | missing
	Files   int    `json:"files,omitempty"`   // folder: files below it in the release
	Missing int    `json:"missing,omitempty"` // folder: of it not present in the working tree
	Differs int    `json:"differs,omitempty"` // folders: of them differing
}

// BrowseRelease lists the content of a folder in the release and compares it with the working tree.
func (p *Publisher) BrowseRelease(ctx context.Context, id, dir string, src resource.Driver) ([]BrowseEntry, error) {
	release, err := p.Store.GetRelease(ctx, id)
	if err != nil {
		return nil, err
	}
	dir, err = resource.Clean(dir)
	if err != nil {
		return nil, ErrInvalidPath
	}
	tree, err := newReleaseDriver(p.Store, release, nil).dirTree(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, fmt.Errorf("%w: %s (release %s)", ErrNotInRelease, dir, id)
	}
	if err != nil {
		return nil, err
	}
	kinds, err := p.compareWorking(ctx, release, src, func(fp string) bool { return inPrefix(fp, dir) })
	if err != nil {
		return nil, err
	}
	type agg struct{ missing, differs int }
	sub := map[string]*agg{}
	base := strings.TrimSuffix(dir, "/")
	for fp, kind := range kinds {
		rest := strings.TrimPrefix(fp, base+"/")
		segment, _, nested := strings.Cut(rest, "/")
		if !nested || (kind != "deleted" && kind != "modified") {
			continue
		}
		counts := sub[segment]
		if counts == nil {
			counts = &agg{}
			sub[segment] = counts
		}
		if kind == "deleted" {
			counts.missing++
		} else {
			counts.differs++
		}
	}
	out := make([]BrowseEntry, 0, len(tree.Entries))
	for _, entry := range tree.Entries {
		if strings.HasPrefix(entry.Name, ".") {
			continue
		}
		be := BrowseEntry{Name: entry.Name, Dir: entry.Dir}
		if entry.Dir {
			be.Files = entry.N
			if a := sub[entry.Name]; a != nil {
				be.Missing, be.Differs = a.missing, a.differs
			}
		} else {
			switch kinds[path.Join(dir, entry.Name)] {
			case "deleted":
				be.Status = "missing"
			case "modified":
				be.Status = "differs"
			default:
				be.Status = "same"
			}
		}
		out = append(out, be)
	}
	return out, nil
}
