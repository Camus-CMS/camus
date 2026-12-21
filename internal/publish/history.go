package publish

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

// The history of a file is told by the releases: every release holds the whole state, so the file has changed where
// its content differs from the release before. The states that count are those that were live, and those that wait
// for an approval (see approval.go); a release that never went live otherwise (rejected, withdrawn, replaced, or made
// without activating it) is left out. What was saved in between and replaced before the next publish only the audit
// may keep: the history of a page then lists those saves as well (see journal.Saves and admin/history_api.go).

// FileVersion is a release in which a file came, changed or went.
type FileVersion struct {
	Release   string    `json:"release"`
	CreatedAt time.Time `json:"created_at"`
	Author    string    `json:"author"`
	Message   string    `json:"message,omitempty"`
	Partial   bool      `json:"partial,omitempty"` // the release published only some paths
	Kind      string    `json:"kind"`              // added | modified | deleted
	// Version of the content in this release (as ReleaseDriver.Version reports it); empty when the file went.
	Version string `json:"version,omitempty"`
	// Live: this is the state of the file that the active release holds.
	Live bool `json:"live,omitempty"`
	// Pending: the release waits for an approval; its kind and its place say how it differs from the live state.
	Pending bool `json:"pending,omitempty"`
}

// The relation of the file in the working tree to the live one (FileHistory.Working).
const (
	WorkingSame     = "same"     // as live
	WorkingModified = "modified" // changed since it was published
	WorkingAdded    = "added"    // not live yet
	WorkingDeleted  = "deleted"  // live, but no longer in the working tree
	WorkingAbsent   = "absent"   // neither here nor live
)

// FileHistory is the history of a file and how the file in the working tree relates to the live one. Its versions
// are those that wait for an approval, then those that were live, each newest first.
type FileHistory struct {
	Path    string `json:"path"`
	Live    string `json:"live"`    // the active release; "" while nothing is live
	Working string `json:"working"` // see WorkingSame etc.
	// Submitted: the file in the working tree is as a release that waits for an approval holds it.
	Submitted bool          `json:"submitted,omitempty"`
	Versions  []FileVersion `json:"versions"`
	Truncated bool          `json:"truncated,omitempty"` // older versions are left out (limit)
}

// HistoryOf returns the history of the file at resourcePath with at most limit versions (0: all of them). src is the
// working tree.
func (p *Publisher) HistoryOf(
	ctx context.Context, src resource.Driver, resourcePath string, limit int,
) (*FileHistory, error) {
	resourcePath, err := resource.Clean(resourcePath)
	if err != nil || resourcePath == "/" {
		return nil, ErrInvalidPath
	}
	infos, err := p.Store.ListReleases(ctx) // the newest first
	if err != nil {
		return nil, err
	}
	liveID, err := p.activeID(ctx) // an upcoming release whose time came included (see upcoming.go)
	if err != nil {
		return nil, err
	}
	wasLive, pending, err := p.releaseStates(ctx)
	if err != nil {
		return nil, err
	}
	history := &FileHistory{Path: resourcePath, Live: liveID, Versions: []FileVersion{}}
	trees := NewTreeCache(0) // releases share most of their directories
	var previous, liveHash string
	liveVersion := -1
	type waiting struct {
		info ReleaseInfo
		hash string
	}
	var waits []waiting
	for _, info := range slices.Backward(infos) {
		if !wasLive[info.ID] && !pending[info.ID] {
			continue
		}
		hash, err := p.hashIn(ctx, info.ID, resourcePath, trees)
		if err != nil {
			return nil, err
		}
		if pending[info.ID] {
			waits = append(waits, waiting{info, hash})
			continue
		}
		if hash != previous {
			history.Versions = append(history.Versions, versionOf(info, previous, hash))
			previous = hash
		}
		if info.ID == liveID {
			liveHash, liveVersion = hash, len(history.Versions)-1
		}
	}
	if liveVersion >= 0 {
		history.Versions[liveVersion].Live = true
	}
	workingHash := ""
	if history.Working, workingHash, err = p.workingState(ctx, src, resourcePath, liveHash); err != nil {
		return nil, err
	}
	slices.Reverse(history.Versions)
	// What waits for an approval comes first, as it differs from the live state (what does not differ is left out).
	first := []FileVersion{} // never null: a page without versions has an empty list
	for _, wait := range slices.Backward(waits) {
		if wait.hash == liveHash {
			continue
		}
		version := versionOf(wait.info, liveHash, wait.hash)
		version.Pending = true
		first = append(first, version)
		if wait.hash == workingHash && history.Working != WorkingSame {
			history.Submitted = true
		}
	}
	history.Versions = append(first, history.Versions...)
	if limit > 0 && len(history.Versions) > limit {
		history.Versions, history.Truncated = history.Versions[:limit], true
	}
	return history, nil
}

// versionOf describes the release in which the content of a file went from the hash before to the hash after (""
// where the file is missing).
func versionOf(info ReleaseInfo, before, after string) FileVersion {
	version := FileVersion{
		Release:   info.ID,
		CreatedAt: info.CreatedAt,
		Author:    info.Author,
		Message:   info.Message,
		Partial:   len(info.Paths) > 0,
		Kind:      "modified",
	}
	switch {
	case before == "":
		version.Kind = "added"
	case after == "":
		version.Kind = "deleted"
	}
	if after != "" {
		version.Version = after[:16]
	}
	return version
}

// hashIn returns the hash of the file in the release, "" if the release does not hold it.
func (p *Publisher) hashIn(ctx context.Context, id, resourcePath string, trees *TreeCache) (string, error) {
	release, err := p.Store.GetRelease(ctx, id)
	if err != nil {
		return "", err
	}
	entry, err := newReleaseDriver(p.Store, release, trees).file(ctx, resourcePath)
	if errors.Is(err, resource.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("release %s: %w", id, err)
	}
	return entry.Hash, nil
}

// releaseStates returns the releases that were ever live, and those that wait for an approval or for their time.
func (p *Publisher) releaseStates(ctx context.Context) (wasLive, pending map[string]bool, err error) {
	activations, err := p.Store.History(ctx)
	if err != nil {
		return nil, nil, err
	}
	wasLive = map[string]bool{}
	for _, activation := range activations {
		wasLive[activation.ReleaseID] = true
	}
	events, err := p.Store.Approvals(ctx)
	if err != nil {
		return nil, nil, err
	}
	pending = map[string]bool{}
	for _, request := range requestsOf(events) {
		if request.waits() {
			pending[request.ID] = true
		}
	}
	return wasLive, pending, nil
}

// workingState compares the file in the working tree with the live one (liveHash, "" if it is not live), and returns
// the hash of the file in the working tree ("" if it is missing).
func (p *Publisher) workingState(
	ctx context.Context, src resource.Driver, resourcePath, liveHash string,
) (string, string, error) {
	hash, err := p.hasher().Hash(ctx, src, resourcePath)
	switch {
	case errors.Is(err, resource.ErrNotFound) && liveHash == "":
		return WorkingAbsent, "", nil
	case errors.Is(err, resource.ErrNotFound):
		return WorkingDeleted, "", nil
	case err != nil:
		return "", "", err
	case liveHash == "":
		return WorkingAdded, hash, nil
	case hash == liveHash:
		return WorkingSame, hash, nil
	}
	return WorkingModified, hash, nil
}

// FileIn reads the file at resourcePath as the release id holds it (ErrNotInRelease if it does not).
func (p *Publisher) FileIn(ctx context.Context, id, resourcePath string) (*resource.Resource, error) {
	driver, err := NewReleaseDriver(ctx, p.Store, id, nil)
	if err != nil {
		return nil, err
	}
	loaded, err := driver.Get(ctx, resourcePath)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, fmt.Errorf("%w: %s (release %s)", ErrNotInRelease, resourcePath, id)
	}
	return loaded, err
}
