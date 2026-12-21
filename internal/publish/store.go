// Package publish implements publishing and traceability:
//
//   - A release is an immutable snapshot. It consists of a tree of
//     content-addressed directories (trees) and file contents (blobs) as in
//     Git; the release itself only points to the root tree. Unchanged
//     Directories are shared between releases.
//   - "Live" is only a pointer to a release. Every switch (publish,
//     rollback) is recorded in the activation log → at any time it is
//     nachvollziehbar, welches Release wann live war.
//   - An audit server can serve any release (or the state at a point in time)
//     read-only; checkout restores a release in the editorial system.
package publish

import (
	"context"
	"errors"
	"io"
	"sort"
	"time"
)

// Errors of the store.
var (
	ErrNoActive        = errors.New("no active release")
	ErrReleaseNotFound = errors.New("release not found")
	ErrBlobNotFound    = errors.New("blob not found")
	ErrTreeNotFound    = errors.New("tree not found")
)

// Release is an immutable snapshot. It no longer contains a file directory,
// only the hash of the root tree; the directories exist as
// separate tree objects in the store and are shared between releases.
type Release struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Author    string    `json:"author"`
	Message   string    `json:"message"`
	Parent    string    `json:"parent,omitempty"` // release that was active at the time of creation
	Root      string    `json:"root"`             // hash of the root tree
	Files     int       `json:"files"`            // number of files in the snapshot
	Paths     []string  `json:"paths,omitempty"`  // only for partial publish: the published paths
	// Workspace names the workspace its content came from (see package workspace); "": the working tree.
	Workspace string `json:"workspace,omitempty"`
	// Variants is the hash of the tree of the image variants the pages of the release show (see variants.go), made
	// before the release was written; empty: none. It is a root of its own beside Root, so that the content of the
	// release stays what the working tree held: comparing, restoring and the history never see it.
	Variants string `json:"variants,omitempty"`
	// VariantProfile names the configuration the variants were made with (see media.Variants.Profile).
	VariantProfile string `json:"variant_profile,omitempty"`
	// Search is the hash of the tree of what the search knows of the pages of each site (see search.go), made before
	// the release was written, a root of its own beside Root as Variants is; empty: no search.
	Search string `json:"search,omitempty"`
	// SearchVersion names the version of Camus that read them (see SearchPages.DocumentsVersion).
	SearchVersion string `json:"search_version,omitempty"`
	// HTML is the hash of the tree of the HTML of the pages, as visitors who have not signed in get them, in each state
	// they take until HTMLUntil (see html.go), made before the release was written, a root of its own beside Root as
	// Variants is; empty: none.
	HTML string `json:"html,omitempty"`
	// HTMLProfile names how the pages were rendered (see HTMLPages.HTMLProfile); HTMLUntil is where their versions
	// end. Both are set where a release has no page to keep as well.
	HTMLProfile string    `json:"html_profile,omitempty"`
	HTMLUntil   time.Time `json:"html_until,omitzero"`
}

// Roots are the hashes of the trees of the release: its content, its image variants, its search and its HTML, those it
// has.
func (r *Release) Roots() []string {
	var roots []string
	for _, root := range []string{r.Root, r.Variants, r.Search, r.HTML} {
		if root != "" {
			roots = append(roots, root)
		}
	}
	return roots
}

// ReleaseInfo is what a list of releases tells about each (Release without the root tree).
type ReleaseInfo struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Author    string    `json:"author"`
	Message   string    `json:"message"`
	Parent    string    `json:"parent,omitempty"`
	Files     int       `json:"files"`
	Paths     []string  `json:"paths,omitempty"`
	Workspace string    `json:"workspace,omitempty"`
}

// Activation records that a release went live: when, by whom and why.
type Activation struct {
	ReleaseID string    `json:"release_id"`
	At        time.Time `json:"at"`
	By        string    `json:"by"`
	Reason    string    `json:"reason,omitempty"`
	// Approval names the request whose approval made the release live (see approval.go); By is then who approved it.
	Approval string `json:"approval,omitempty"`
	// Approvers: where the request needed several approvals (see requirements.go), who gave them, in order; By gave
	// the last.
	Approvers []string `json:"approvers,omitempty"`
	// Emergency: made live without an approval beforehand, in an emergency; it is to be confirmed afterwards.
	Emergency bool `json:"emergency,omitempty"`
	// Scheduled: made live at the time a request was scheduled for (see schedule.go), which this is; At says when it
	// went live. By is who approved it, or who scheduled it where it needed no approval.
	Scheduled time.Time `json:"scheduled,omitzero"`
	// Times is the hash of the tree of the times since which the files of the release are live as they are (see
	// times.go); "": none were kept.
	Times string `json:"times,omitempty"`
	// Seal is the seal of the program that made it live, where it brings one (see Sealer): what the servers that serve
	// the release check before they do. "" without.
	Seal string `json:"seal,omitempty"`
}

// Is reports whether other is the same activation: of the same release, at the same time, with the same seal.
func (a *Activation) Is(other *Activation) bool {
	return a.ReleaseID == other.ReleaseID && a.At.Equal(other.At) && a.Seal == other.Seal
}

// ObjectKind is the kind of a stored object: blob (file content) or tree (directory).
type ObjectKind string

// The kinds of stored object.
const (
	KindBlob ObjectKind = "blobs"
	KindTree ObjectKind = "trees"
)

// Object describes a stored blob/tree (for the GC).
type Object struct {
	Hash    string
	Size    int64
	ModTime time.Time
}

// Store is the storage shared by the editorial, live and audit servers.
// FSStore keeps it on a shared volume (NFS), BucketStore in a bucket of S3 or a container of Azure.
type Store interface {
	PutBlob(ctx context.Context, data []byte) (string, error)
	GetBlob(ctx context.Context, hash string) ([]byte, error)
	// TouchBlob: does the blob exist? If so, its age is reset.
	TouchBlob(ctx context.Context, hash string) (bool, error)
	// OpenBlob opens a blob for streaming (range requests without a full read).
	OpenBlob(ctx context.Context, hash string) (io.ReadSeekCloser, int64, error)
	PutTree(ctx context.Context, t *Tree) (string, error)
	GetTree(ctx context.Context, hash string) (*Tree, error)
	// For the garbage collection:
	ListObjects(ctx context.Context, kind ObjectKind, fn func(Object) error) error
	DeleteObject(ctx context.Context, kind ObjectKind, hash string) error
	DeleteRelease(ctx context.Context, id string) error

	PutRelease(ctx context.Context, r *Release) error
	GetRelease(ctx context.Context, id string) (*Release, error)
	ListReleases(ctx context.Context) ([]ReleaseInfo, error)
	// ReleaseIDs names every release the store holds, also those whose file cannot be read (ListReleases leaves them
	// out). The garbage collection compares the two: objects of a release it cannot read would otherwise look orphaned.
	ReleaseIDs(ctx context.Context) ([]string, error)
	Activate(ctx context.Context, a Activation) error
	Active(ctx context.Context) (*Activation, error)
	History(ctx context.Context) ([]Activation, error)
	// The releases prepared to go live at their times (see upcoming.go), the earliest first: written anew whole by the
	// editorial server, read by the live servers beside Active. None removes them.
	SetUpcoming(ctx context.Context, upcoming []Upcoming) error
	Upcoming(ctx context.Context) ([]Upcoming, error)
	// The approvals (see approval.go): an append-only log of what happened to the requests, the oldest first.
	AppendApproval(ctx context.Context, e ApprovalEvent) error
	Approvals(ctx context.Context) ([]ApprovalEvent, error)
	// The releases being prepared (see prepare.go), the oldest first: written once a publish has its content, removed
	// once it is a release.
	PutPreparation(ctx context.Context, p *Preparation) error
	Preparations(ctx context.Context) ([]Preparation, error)
	DeletePreparation(ctx context.Context, id string) error
}

// BlobStreamer is optional for a Store: it stores a blob from a stream (a large media file) without holding it in
// memory, and returns its hash. Publishing uses it for every file whose content nothing reads (see snapshotFile).
type BlobStreamer interface {
	PutBlobStream(ctx context.Context, r io.Reader) (string, error)
}

// ActiveAt returns the activation that was live at time t.
func ActiveAt(history []Activation, t time.Time) *Activation {
	var best *Activation
	for i := range history {
		activation := history[i]
		if activation.At.After(t) {
			continue
		}
		if best == nil || !activation.At.Before(best.At) {
			best = &activation
		}
	}
	return best
}

// sortInfos: newest first. CreatedAt (nanoseconds) is authoritative; the ID
// only starts with the timestamp to the second.
func sortInfos(in []ReleaseInfo) {
	sort.Slice(in, func(i, j int) bool {
		if !in[i].CreatedAt.Equal(in[j].CreatedAt) {
			return in[i].CreatedAt.After(in[j].CreatedAt)
		}
		return in[i].ID > in[j].ID
	})
}
