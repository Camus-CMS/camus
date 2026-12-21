// Package journal records who changed which file of the working tree: one entry per change, with the user and the hash
// of the content before and after. From it the four-eyes approval tells who wrote the changes of a release (see
// publish.AuthorSource), because nobody approves their own changes. Where the audit keeps the content of every save,
// the history of a page lists the saves it names between the releases, and shows each again (see Saves).
//
// The journal lives in a storage of its own (configured like the drafts, not mounted into the virtual file system), one
// file per path. Every write to the working tree goes through a Writer, which records the change before it is made: a
// change that cannot be recorded is not made. Changes from outside (Git, the disk, an operator) pass no Writer; they
// show as gaps in the chain of hashes, and their author counts as unknown. Where the audit vouches for what the Writers
// told it (see Witness), so does an entry written into the storage of the journal past them.
package journal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/resource"
)

// maxEntries bounds the entries kept per path: the oldest go first. Telling the authors of a change only needs the
// entries since the state that is live, which are far fewer.
const maxEntries = 1000

// Entry is a change of a file: who made it when, and the SHA-256 (hex) of its content before and after ("" where the
// file is missing).
type Entry struct {
	At     time.Time `json:"at"`
	User   string    `json:"user,omitempty"`
	Before string    `json:"before,omitempty"`
	After  string    `json:"after,omitempty"`
	// With names those whose work the change brings in besides its user's, where it merges changes made elsewhere (in
	// a workspace, say): they count as its authors too. An empty name stands for work whose authors are not all known.
	With []string `json:"with,omitempty"`
	// Kept: the audit keeps the content After (see audit.ContentKeeper), so this state can be shown again (see Saves).
	Kept bool `json:"kept,omitempty"`
}

// record is the file of a path: its entries, the oldest first.
type record struct {
	Path    string  `json:"path"`
	Entries []Entry `json:"entries"`
}

// Journal keeps the entries in a storage (a directory, memory or a table: the drivers of the mounts).
type Journal struct {
	rw resource.ReadWriter
	mu sync.Mutex
	// witness vouches for the entries of the journal of workspace (see Witnessed).
	witness   Witness
	workspace string
}

// New keeps the journal in rw.
func New(rw resource.ReadWriter) *Journal { return &Journal{rw: rw} }

// Witness is an audit that heard of every change the Writers recorded in the journals (audit.ActionContentWrite,
// ActionContentDelete and ActionJournalRecord), and vouches for their entries: an entry that was written into the
// storage of a journal past them, to tell another author, counts for nothing (see Journal.Chain).
type Witness interface {
	// Vouches reports whether the audit heard of entry as a change of the file at resourcePath in the workspace ("":
	// the working tree).
	Vouches(ctx context.Context, workspace, resourcePath string, entry Entry) (bool, error)
}

// WitnessOf returns rec as a Witness, where it is one; nil otherwise.
func WitnessOf(rec audit.Recorder) Witness {
	witness, _ := rec.(Witness)
	return witness
}

// Witnessed lets witness vouch for the entries of j, the journal of the workspace ("": the working tree), from then on;
// a nil witness vouches for every entry. It returns j, and is called before j is used.
func (j *Journal) Witnessed(witness Witness, workspace string) *Journal {
	j.witness, j.workspace = witness, workspace
	return j
}

// file names the file of a path. Paths can hold anything, so the name is a hash.
func file(resourcePath string) string {
	sum := sha256.Sum256([]byte(resourcePath))
	return "/" + hex.EncodeToString(sum[:]) + ".json"
}

// Append adds changes of the file at resourcePath as they are given (carried over from the journal of a workspace,
// say), but those that leave the content the same.
func (j *Journal) Append(ctx context.Context, resourcePath string, entries ...Entry) error {
	entries = slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool { return e.Before == e.After })
	if len(entries) == 0 {
		return nil
	}
	resourcePath, err := resource.Clean(resourcePath)
	if err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	rec, err := j.read(ctx, resourcePath)
	if err != nil {
		return err
	}
	rec.Entries = append(rec.Entries, entries...)
	if len(rec.Entries) > maxEntries {
		rec.Entries = rec.Entries[len(rec.Entries)-maxEntries:]
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return j.rw.Put(ctx, file(resourcePath), b)
}

// Entries returns the changes of the file at resourcePath, the oldest first.
func (j *Journal) Entries(ctx context.Context, resourcePath string) ([]Entry, error) {
	resourcePath, err := resource.Clean(resourcePath)
	if err != nil {
		return nil, err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	rec, err := j.read(ctx, resourcePath)
	return rec.Entries, err
}

// Authors tells who changed the file at resourcePath from the content with the hash before to the one with the hash
// after, up to the time until (see publish.AuthorSource), from the changes of Chain: their users, and those whose work
// they bring in (Entry.With). complete is false if the chain breaks off before it reaches before (a change from
// outside, or one older than the journal), or a change has no user, or brings in work whose authors are not known.
func (j *Journal) Authors(
	ctx context.Context, resourcePath, before, after string, until time.Time,
) (users []string, complete bool, err error) {
	chain, complete, err := j.Chain(ctx, resourcePath, before, after, until)
	if err != nil {
		return nil, false, err
	}
	seen := map[string]bool{}
	for _, entry := range chain {
		for _, user := range append([]string{entry.User}, entry.With...) {
			if user == "" {
				complete = false
			} else if !seen[user] {
				seen[user] = true
				users = append(users, user)
			}
		}
	}
	sort.Strings(users)
	return users, complete, nil
}

// Chain returns the changes that led the file at resourcePath from the content with the hash before to the one with
// the hash after, up to the time until, the oldest first. It follows the chain of hashes back from after: the latest
// change that led to the content it stands at, then the one that led to the content before that, until it reaches
// before. A change that led elsewhere (undone later, or a write that failed after it was recorded) is passed over, and
// so is one the witness does not vouch for (see Witnessed). complete is false if the chain breaks off before it
// reaches before.
func (j *Journal) Chain(
	ctx context.Context, resourcePath, before, after string, until time.Time,
) (chain []Entry, complete bool, err error) {
	resourcePath, err = resource.Clean(resourcePath)
	if err != nil {
		return nil, false, err
	}
	entries, err := j.Entries(ctx, resourcePath)
	if err != nil {
		return nil, false, err
	}
	current := after
	for k := len(entries) - 1; k >= 0 && current != before; k-- {
		entry := entries[k]
		if entry.At.After(until) || entry.After != current {
			continue
		}
		if j.witness != nil {
			vouched, err := j.witness.Vouches(ctx, j.workspace, resourcePath, entry)
			if err != nil {
				return nil, false, fmt.Errorf("journal: %s: %w", resourcePath, err)
			}
			if !vouched {
				continue
			}
		}
		chain = append(chain, entry)
		current = entry.Before
	}
	slices.Reverse(chain)
	return chain, current == before, nil
}

// read returns the record of a path (an empty one when there is none, or what is there cannot be read). The caller
// holds mu.
func (j *Journal) read(ctx context.Context, resourcePath string) (record, error) {
	rec := record{Path: resourcePath}
	loaded, err := j.rw.Get(ctx, file(resourcePath))
	if errors.Is(err, resource.ErrNotFound) {
		return rec, nil
	}
	if err != nil {
		return rec, err
	}
	var stored record
	if json.Unmarshal(loaded.Data, &stored) != nil || stored.Path != resourcePath {
		return rec, nil
	}
	return stored, nil
}
