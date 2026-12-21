package journal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"slices"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/resource"
)

// maxSaved bounds what Saves.Read reads of a content: a page is far smaller.
const maxSaved = 32 << 20

// Saves are the states the files were saved in, where the audit keeps the content of every save (see
// audit.ContentKeeper): the history of a page lists them between the releases that hold it, and shows each again. They
// come from the journal of the working tree, or of the workspace a request works in. A content is read only for a save
// that journal names of the file, so nobody reads through it what was saved elsewhere.
type Saves struct {
	keeper  audit.ContentKeeper
	journal func(ctx context.Context) *Journal
}

// NewSaves returns the saves the journals name that journal returns for a request, with the contents rec keeps; nil
// where rec keeps none.
func NewSaves(rec audit.Recorder, journal func(ctx context.Context) *Journal) *Saves {
	keeper := audit.KeeperOf(rec)
	if keeper == nil {
		return nil
	}
	return &Saves{keeper: keeper, journal: journal}
}

// Of returns the saves of the file at resourcePath whose content the audit kept, the oldest first; none for nil Saves.
func (s *Saves) Of(ctx context.Context, resourcePath string) ([]Entry, error) {
	if s == nil {
		return nil, nil
	}
	entries, err := s.journal(ctx).Entries(ctx, resourcePath)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(entries, func(entry Entry) bool { return !entry.Kept }), nil
}

// Read returns the content with the SHA-256 sum (hex) that the file at resourcePath was saved with, as the audit keeps
// it, checked against its sum. resource.ErrNotFound: the journal names no such save of the file, or the audit no longer
// keeps its content.
func (s *Saves) Read(ctx context.Context, resourcePath, sum string) ([]byte, error) {
	saves, err := s.Of(ctx, resourcePath)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(saves, func(entry Entry) bool { return entry.After == sum }) {
		return nil, fmt.Errorf("%w: %s was not saved as %s", resource.ErrNotFound, resourcePath, sum)
	}
	content, err := s.keeper.Kept(ctx, sum)
	if err != nil {
		return nil, err
	}
	defer content.Close()
	data, err := io.ReadAll(io.LimitReader(content, maxSaved+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf("journal: read the content %s of %s: %w", sum, resourcePath, err)
	case len(data) > maxSaved:
		return nil, fmt.Errorf("journal: the content %s of %s is larger than %d bytes", sum, resourcePath, maxSaved)
	}
	if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != sum {
		return nil, fmt.Errorf("journal: the content %s of %s has another SHA-256 where the audit keeps it: "+
			"it was changed", sum, resourcePath)
	}
	return data, nil
}
