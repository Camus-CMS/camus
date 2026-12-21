package access

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// ErrNeedsPublisher refuses a write that would change a setting from whoever may not (see Guard).
var ErrNeedsPublisher = errors.New("only a publisher may change who may see a page, a file or a folder")

// ErrInvalid refuses a write that holds a setting that cannot be read.
var ErrInvalid = errors.New("invalid access setting")

// Guard is asked before a file of the working tree is written or deleted (see journal.Writer.Check). It refuses a write
// that changes a setting, or a deletion that takes the setting of a file or folder that stays, unless whoever writes
// may change settings (May); and it refuses a setting that cannot be read from everybody. What moves, copies or deletes
// things whole takes their settings along and decides itself what may happen (see Carry).
type Guard struct {
	Src   resource.Driver // the working tree as it is before the write
	Sites site.Provider
	// May says whether whoever makes the write (see authz.PrincipalFrom) may change settings in the site.
	May func(ctx context.Context, contentSite *site.Site) bool
}

// Check says whether the write of data to resourcePath (deleting: the deletion of the file) may happen.
func (g *Guard) Check(ctx context.Context, resourcePath string, data []byte, deleting bool) error {
	if carried(ctx) {
		return nil
	}
	cleaned, err := resource.Clean(resourcePath)
	if err != nil {
		return nil //nolint:nilerr // the store refuses the path itself
	}
	contentSite := g.Sites.Registry().ForResource(cleaned)
	if contentSite == nil || contentSite.IsLibrary() {
		return nil
	}
	rel, _ := contentSite.Rel(cleaned)
	found, ok := classify(contentSite, rel, cleaned)
	if !ok || found.kind == kindMedia {
		return nil
	}
	var after Who
	if !deleting {
		var problem string
		after, problem, _ = settingOf(found.kind, cleaned, data) // what cannot be read at all, the link check refuses
		if problem != "" {
			return fmt.Errorf("%w: %s", ErrInvalid, problem)
		}
	}
	var before Who
	switch old, err := g.Src.Get(ctx, cleaned); {
	case err == nil:
		var problem string
		before, problem, _ = settingOf(found.kind, cleaned, old.Data)
		if problem != "" {
			before = nobody
		}
	case !errors.Is(err, resource.ErrNotFound):
		return err
	}
	if before.Equal(after) {
		return nil
	}
	if deleting {
		stays, err := g.stays(ctx, found.kind, cleaned)
		if err != nil || !stays {
			return err // a page that goes, or a file or folder that goes with its metadata
		}
	}
	if g.May(ctx, contentSite) {
		return nil
	}
	return ErrNeedsPublisher
}

// stays says whether what the metadata at metaPath are about is still there when they are deleted: the file, or a
// folder that holds more than its metadata. A page takes its setting along when it goes.
func (g *Guard) stays(ctx context.Context, kind, metaPath string) (bool, error) {
	subject, _, ok := model.MetaSubject(metaPath)
	switch {
	case !ok:
		return false, nil
	case kind == KindFile:
		return g.Src.Exists(ctx, subject)
	case kind != KindFolder:
		return false, nil
	}
	entries, err := g.Src.List(ctx, subject)
	if errors.Is(err, resource.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, en := range entries {
		if en.Name != model.MetaDir && !strings.HasPrefix(en.Name, ".") {
			return true, nil
		}
	}
	return false, nil
}

type carryKey struct{}

// Carry marks the writes of an operation that moves, copies or deletes pages, files and folders whole: they take their
// settings along, or away with them, and the operation itself decides whether what comes of it may be (see Guard).
func Carry(ctx context.Context) context.Context { return context.WithValue(ctx, carryKey{}, true) }

func carried(ctx context.Context) bool {
	marked, _ := ctx.Value(carryKey{}).(bool)
	return marked
}

// FolderMetaLast orders the files of a folder that is deleted so that the settings of the folders go last: should the
// deletion stop halfway, what is left is protected as before.
func FolderMetaLast(files []string) []string {
	out := make([]string, 0, len(files))
	var last []string
	for _, file := range files {
		if path.Base(file) == model.FolderMetaFile && model.IsMetaFile(file) {
			last = append(last, file)
			continue
		}
		out = append(out, file)
	}
	// the deepest folder first, so that a folder keeps its setting while something below it is still there
	sort.SliceStable(last, func(i, j int) bool { return strings.Count(last[i], "/") > strings.Count(last[j], "/") })
	return append(out, last...)
}
