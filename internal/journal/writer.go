package journal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/resource"
)

// Tree is what a Writer writes to: the working tree (resource.VFS) or a workspace, with the optional abilities the
// editorial server uses (streaming, metadata, directories).
type Tree interface {
	resource.ReadWriter
	resource.StreamWriter
	resource.Opener
	resource.Stater
	resource.DirPruner
	resource.DirMaker
}

// Writer is the working tree with every change recorded in the journal: it reads like the working tree and records a
// write or a deletion before it passes it on. It forwards the optional abilities of the working tree that the editorial
// server uses (streaming, metadata, directories, hashes).
type Writer struct {
	RW      Tree // the working tree, or a workspace
	Journal *Journal
	// Hash returns the SHA-256 (hex) of a file as it is now (resource.ErrNotFound if there is none); it may remember
	// hashes of files that did not change.
	Hash func(ctx context.Context, src resource.Driver, resourcePath string) (string, error)
	// User names who makes the change, from the context of the request.
	User func(ctx context.Context) string
	// Check, when set, is asked before a file is written (data; nil for a stream) or deleted (deleting), and may refuse
	// it: nothing is recorded then (see access.Guard).
	Check func(ctx context.Context, resourcePath string, data []byte, deleting bool) error
	// Audit, when set, hears of every change before the journal (audit.ActionContentWrite and ActionContentDelete),
	// and may refuse it like the journal: a change it cannot record is not made. Where it keeps the content of what is
	// written (audit.ContentKeeper), it gets the content of every write before.
	Audit audit.Recorder
	// Workspace names the workspace the Writer writes to, for the audit events; "": the working tree.
	Workspace string

	// carried are the entries the journal records in place of one of its own, where carries (see Carrying).
	carried []Entry
	carries bool
}

// Carrying returns the Writer for a change that comes into the tree with the history that led to it elsewhere (a
// change of a workspace taken into the working tree, see package workspace): its journal records entries, which tell
// who wrote it, in place of an entry of its own (none: the change shows there as one from outside), and it asks no
// Check, as the caller did. The audit hears of each entry (see Note), keeps the content and hears of it as of any
// write, by whoever makes it.
func (w *Writer) Carrying(entries ...Entry) *Writer {
	carrying := *w
	carrying.Check = nil
	carrying.carried, carrying.carries = slices.Clone(entries), true
	return &carrying
}

// Note records entries in the journal for the file at resourcePath without a write: changes it did not see, which
// tell who wrote what the file holds (whoever decided to keep a version over another, say, see package workspace). The
// audit hears of each before (audit.ActionJournalRecord), so that a Witness vouches for them.
func (w *Writer) Note(ctx context.Context, resourcePath string, entries ...Entry) error {
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return err
	}
	return w.note(ctx, cleaned, entries)
}

// note tells the audit of the entries, then records them in the journal.
func (w *Writer) note(ctx context.Context, cleaned string, entries []Entry) error {
	for _, entry := range entries {
		if entry.Before == entry.After { // the journal leaves them out
			continue
		}
		event := audit.Event{
			Action: audit.ActionJournalRecord, Target: w.target(cleaned),
			Before: audit.SHA256(entry.Before), After: audit.SHA256(entry.After), Details: map[string]any{},
		}
		if entry.User != "" {
			event.Details["user"] = entry.User
		}
		if len(entry.With) > 0 {
			event.Details["with"] = entry.With
		}
		if err := audit.Record(ctx, w.Audit, event); err != nil {
			return fmt.Errorf("audit: record %s: %w", cleaned, err)
		}
	}
	if err := w.Journal.Append(ctx, cleaned, entries...); err != nil {
		return fmt.Errorf("journal: record %s: %w", cleaned, err)
	}
	return nil
}

// target names the file at cleaned for the audit, in the workspace of the Writer.
func (w *Writer) target(cleaned string) map[string]string {
	target := map[string]string{"path": cleaned}
	if w.Workspace != "" {
		target["workspace"] = w.Workspace
	}
	return target
}

// Get reads a file of the working tree.
func (w *Writer) Get(ctx context.Context, resourcePath string) (*resource.Resource, error) {
	return w.RW.Get(ctx, resourcePath)
}

// Exists reports whether the file exists in the working tree.
func (w *Writer) Exists(ctx context.Context, resourcePath string) (bool, error) {
	return w.RW.Exists(ctx, resourcePath)
}

// List lists a directory of the working tree.
func (w *Writer) List(ctx context.Context, dir string) ([]resource.Entry, error) {
	return w.RW.List(ctx, dir)
}

// Open opens a file of the working tree for streaming.
func (w *Writer) Open(ctx context.Context, resourcePath string) (*resource.File, error) {
	return w.RW.Open(ctx, resourcePath)
}

// Stat returns size and time of a file of the working tree.
func (w *Writer) Stat(ctx context.Context, resourcePath string) (*resource.Stat, error) {
	return w.RW.Stat(ctx, resourcePath)
}

// ContentHash returns the SHA-256 of a file where the working tree knows it (see resource.ContentHasher).
func (w *Writer) ContentHash(ctx context.Context, resourcePath string) (string, bool, error) {
	if hasher, ok := w.RW.(resource.ContentHasher); ok {
		return hasher.ContentHash(ctx, resourcePath)
	}
	return "", false, nil
}

// PruneEmptyDirs removes the empty directories left at a path (see resource.DirPruner).
func (w *Writer) PruneEmptyDirs(ctx context.Context, resourcePath string) error {
	return w.RW.PruneEmptyDirs(ctx, resourcePath)
}

// MakeDir creates an empty directory (see resource.DirMaker). A directory without files is no content, so it is not
// recorded.
func (w *Writer) MakeDir(ctx context.Context, resourcePath string) error {
	return w.RW.MakeDir(ctx, resourcePath)
}

// Put records the new content of a file, then writes it.
func (w *Writer) Put(ctx context.Context, resourcePath string, data []byte) error {
	if err := w.check(ctx, resourcePath, data, false); err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	content := func() io.Reader { return bytes.NewReader(data) }
	details := map[string]any{"size": len(data)}
	if err := w.record(ctx, resourcePath, hex.EncodeToString(sum[:]), content, details); err != nil {
		return err
	}
	return w.RW.Put(ctx, resourcePath, data)
}

// PutStream records the new content of a large file by its SHA-256 (sum), then writes it as a stream. Where the audit
// keeps the content, the stream goes there, and the file is written from what it kept.
func (w *Writer) PutStream(ctx context.Context, resourcePath string, stream io.Reader, sum string) error {
	if err := w.check(ctx, resourcePath, nil, false); err != nil {
		return err
	}
	kept := false
	content := func() io.Reader {
		kept = true
		return stream
	}
	if err := w.record(ctx, resourcePath, sum, content, nil); err != nil {
		return err
	}
	if kept {
		again, err := audit.KeeperOf(w.Audit).Kept(ctx, sum)
		if err != nil {
			return fmt.Errorf("audit: read the content of %s back: %w", resourcePath, err)
		}
		defer again.Close()
		stream = again
	}
	return w.RW.PutStream(ctx, resourcePath, stream, sum)
}

// Delete records the deletion of a file, then deletes it.
func (w *Writer) Delete(ctx context.Context, resourcePath string) error {
	if err := w.check(ctx, resourcePath, nil, true); err != nil {
		return err
	}
	if err := w.record(ctx, resourcePath, "", nil, nil); err != nil {
		return err
	}
	return w.RW.Delete(ctx, resourcePath)
}

func (w *Writer) check(ctx context.Context, resourcePath string, data []byte, deleting bool) error {
	if w.Check == nil {
		return nil
	}
	return w.Check(ctx, resourcePath, data, deleting)
}

// record tells Audit of the change of a file to the content with the hash after ("" for a deletion), with details,
// then adds it to the journal (or the entries it carries, which Audit hears of as well, see Carrying): an entry of the
// journal is one the audit heard of. Where Audit keeps the content of what is written, it gets the new content first
// (content, asked for only then), and the journal notes so.
func (w *Writer) record(
	ctx context.Context, resourcePath, after string, content func() io.Reader, details map[string]any,
) error {
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return err
	}
	before, err := w.Hash(ctx, w.RW, cleaned)
	if errors.Is(err, resource.ErrNotFound) {
		before, err = "", nil
	}
	if err != nil {
		return fmt.Errorf("journal: read %s: %w", cleaned, err)
	}
	entries := []Entry{{At: time.Now().UTC(), User: w.User(ctx), Before: before, After: after}}
	if w.carries {
		entries = slices.Clone(w.carried)
	}
	if keeper := audit.KeeperOf(w.Audit); keeper != nil && after != "" && after != before {
		if err := keeper.Keep(ctx, after, content()); err != nil {
			return fmt.Errorf("audit: keep the content of %s: %w", cleaned, err)
		}
		for k := range entries {
			entries[k].Kept = entries[k].Kept || entries[k].After == after
		}
	}
	if before != after { // the same content: no change, as for the journal
		action := audit.ActionContentWrite
		if after == "" {
			action = audit.ActionContentDelete
		}
		event := audit.Event{
			Action: action, Target: w.target(cleaned), Before: audit.SHA256(before), After: audit.SHA256(after),
			Details: details,
		}
		if err := audit.Record(ctx, w.Audit, event); err != nil {
			return fmt.Errorf("audit: record %s: %w", cleaned, err)
		}
	}
	if w.carries {
		return w.note(ctx, cleaned, entries)
	}
	if err := w.Journal.Append(ctx, cleaned, entries...); err != nil {
		return fmt.Errorf("journal: record %s: %w", cleaned, err)
	}
	return nil
}
