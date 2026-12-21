package langpack

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/resource"
)

// Dir is the folder of the installed packs, in the working tree and so in every release: a folder per pack, named by
// the code of its language (/languages/fr). The editorial server takes them from the working tree, a live server from
// the release it serves (see For).
const Dir = "/languages"

// ValidCode says whether code is a language code a pack can be for: a language and an optional region (fr, pt-BR).
func ValidCode(code string) bool { return codeRe.MatchString(code) }

// FileNames are the files a pack may hold: language.yaml, a file per part, formats.yaml, and a README and a LICENSE,
// which Camus does not read.
func FileNames() []string {
	out := []string{Manifest}
	for _, part := range Parts {
		out = append(out, part.File())
	}
	return append(out, FormatsFile, "README.md", "README.txt", "LICENSE", "LICENSE.md", "LICENSE.txt")
}

// LoadFiles reads a pack from its files (relative path → content), as an upload brings them: Load, and an error for a
// file a pack does not hold (see FileNames), a pack holds data only.
func LoadFiles(files map[string][]byte) (*Pack, error) {
	allowed := FileNames()
	for name := range files {
		if !slices.Contains(allowed, name) {
			return nil, fmt.Errorf("langpack: %s: a language pack holds only %s", name, strings.Join(allowed, ", "))
		}
	}
	return Load(filesFS(files))
}

// filesFS is the files of a pack as an fs.FS for Load, which reads them with fs.ReadFile.
type filesFS map[string][]byte

func (f filesFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
}

func (f filesFS) ReadFile(name string) ([]byte, error) {
	data, ok := f[name]
	if !ok {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrNotExist}
	}
	return data, nil
}

// storeFS is the folder of a pack in a store as an fs.FS for Load.
type storeFS struct {
	ctx   context.Context //nolint:containedctx // Load reads through fs.ReadFile, which takes none
	store resource.Driver
	dir   string
}

func (s storeFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
}

func (s storeFS) ReadFile(name string) ([]byte, error) {
	res, err := s.store.Get(s.ctx, path.Join(s.dir, name))
	if errors.Is(err, resource.ErrNotFound) {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrNotExist}
	}
	if err != nil {
		return nil, err
	}
	return res.Data, nil
}

// Folder is a folder of Dir as Installed reads it: the pack in it, or why it cannot be read.
type Folder struct {
	Name string // the name of the folder, the code of the language of its pack
	Pack *Pack
	Err  error
}

// Installed reads the packs installed in a store (see Dir), in the order of their folders; none where there is no
// Dir. A folder whose pack cannot be read, or whose name is not the code of its pack, has its Err.
func Installed(ctx context.Context, store resource.Driver) ([]Folder, error) {
	entries, err := store.List(ctx, Dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Folder
	for _, entry := range sortedEntries(entries) {
		if !entry.IsDir {
			continue
		}
		folder := Folder{Name: entry.Name}
		switch pack, err := Load(storeFS{ctx: ctx, store: store, dir: path.Join(Dir, entry.Name)}); {
		case err != nil:
			folder.Err = err
		case pack.Info.Code != entry.Name:
			folder.Err = fmt.Errorf("langpack: the pack of %q is in the folder %q: a folder is named by the code "+
				"of its pack", pack.Info.Code, entry.Name)
		default:
			folder.Pack = pack
		}
		out = append(out, folder)
	}
	return out, nil
}

func sortedEntries(entries []resource.Entry) []resource.Entry {
	out := slices.Clone(entries)
	slices.SortFunc(out, func(one, other resource.Entry) int { return strings.Compare(one.Name, other.Name) })
	return out
}

// lookAgain is how long For trusts its last look at a store that cannot tell the version of a folder (the working
// tree): changes by hand show after it, those through the API at once (see Forget).
const lookAgain = 2 * time.Second

var installed = struct {
	sync.Mutex
	sets   map[string]*Set          // by the content of Dir (see contentOf)
	looked map[resource.Driver]look // stores without a version of a folder: the last look
}{sets: map[string]*Set{}, looked: map[resource.Driver]look{}}

type look struct {
	at      time.Time
	content string
}

// For is the set of a store: the built-in packs and, over them, those installed in the store (see Installed); Builtin
// where it has none. A pack that cannot be read is left out and logged. Sets are kept by what Dir holds: a release
// tells it by the version of the folder, the working tree is looked at again after a moment (lookAgain).
func For(ctx context.Context, store resource.Driver) *Set {
	if store == nil {
		return Builtin()
	}
	content, err := contentOf(ctx, store)
	if err != nil {
		slog.WarnContext(ctx, "the installed language packs cannot be read", "err", err)
		return Builtin()
	}
	if content == "" {
		return Builtin()
	}
	installed.Lock()
	set, ok := installed.sets[content]
	installed.Unlock()
	if ok {
		return set
	}
	folders, err := Installed(ctx, store)
	if err != nil {
		slog.WarnContext(ctx, "the installed language packs cannot be read", "err", err)
		return Builtin()
	}
	packs := []*Pack{english(), Builtin().Pack("de")}
	for _, folder := range folders {
		if folder.Err != nil {
			slog.WarnContext(ctx, "a language pack cannot be read", "folder", path.Join(Dir, folder.Name),
				"err", folder.Err)
			continue
		}
		packs = append(packs, folder.Pack)
	}
	set = NewSet(packs...)
	installed.Lock()
	if len(installed.sets) >= 16 {
		installed.sets = map[string]*Set{}
	}
	installed.sets[content] = set
	installed.Unlock()
	return set
}

// Forget makes For look at every store again at its next call: after a pack was installed or removed.
func Forget() {
	installed.Lock()
	installed.looked = map[resource.Driver]look{}
	installed.Unlock()
}

// contentOf tells what Dir holds in a store: the version of the folder where the store has one, else a hash of the
// names, sizes and times of its files (or of their content); "" for no pack.
func contentOf(ctx context.Context, store resource.Driver) (string, error) {
	if versioned, ok := store.(resource.DirVersioned); ok {
		version, err := versioned.DirVersion(ctx, Dir)
		if errors.Is(err, resource.ErrNotFound) {
			return "", nil
		}
		if err != nil || version == "" {
			return "", err
		}
		return "folder " + version, nil
	}
	remember := reflect.TypeOf(store).Comparable()
	if remember {
		installed.Lock()
		last, ok := installed.looked[store]
		installed.Unlock()
		if ok && time.Since(last.at) < lookAgain {
			return last.content, nil
		}
	}
	content, err := filesOf(ctx, store)
	if err != nil {
		return "", err
	}
	if remember {
		installed.Lock()
		if len(installed.looked) >= 64 { // stores of a request (a draft over the working tree) come and go
			installed.looked = map[resource.Driver]look{}
		}
		installed.looked[store] = look{at: time.Now(), content: content}
		installed.Unlock()
	}
	return content, nil
}

// filesOf is a hash of the files in the folders of Dir; "" for none.
func filesOf(ctx context.Context, store resource.Driver) (string, error) {
	entries, err := store.List(ctx, Dir)
	if errors.Is(err, resource.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	hash, found := sha256.New(), false
	for _, entry := range sortedEntries(entries) {
		if !entry.IsDir {
			continue
		}
		folder := path.Join(Dir, entry.Name)
		files, err := store.List(ctx, folder)
		if err != nil {
			return "", err
		}
		found = true
		fmt.Fprintf(hash, "%s/\n", folder)
		for _, file := range sortedEntries(files) {
			if file.IsDir {
				continue
			}
			filePath := path.Join(folder, file.Name)
			if stater, ok := store.(resource.Stater); ok {
				if stat, err := stater.Stat(ctx, filePath); err == nil {
					fmt.Fprintf(hash, "%s %d %d %s\n", filePath, stat.Size, stat.ModTime.UnixNano(), stat.Version)
					continue
				}
			}
			res, err := store.Get(ctx, filePath)
			if err != nil {
				return "", err
			}
			sum := sha256.Sum256(res.Data)
			fmt.Fprintf(hash, "%s %x\n", filePath, sum)
		}
	}
	if !found {
		return "", nil
	}
	return "files " + hex.EncodeToString(hash.Sum(nil)), nil
}
