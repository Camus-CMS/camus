package resource

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// A disk that ignores case (macOS and Windows by default, a share over SMB such as Azure Files) reaches the folder
// "_meta" as "_META" and a site "blog" as "BLOG", and one that ignores the form of Unicode reaches "é" in either form.
// Whatever checks a path above the store (who may see a site or a part of it, which file holds who may see a folder)
// compares it as it is spelled, so another spelling would get past it. On such a disk the FS driver therefore keeps to
// the names as the disk lists them: a path whose names are there in another spelling is not found, and writing one
// finds the name taken. So it behaves like a disk that tells them apart, where nothing above has to think of spellings.

// spelling is how a folder holds a name (see listings.find).
type spelling int

const (
	absent    spelling = iota // nothing of that name in any spelling: what is created, is created as given
	listed                    // the name as the folder lists it
	otherwise                 // the name in another spelling
)

// listings remembers the names of the folders on a disk that ignores case, with the time each folder last changed:
// that changes with every name that comes into it or goes, so that a path is checked by looking at the times of its
// folders, and a folder is read again only once it changed.
type listings struct {
	mu      sync.Mutex
	folders map[string]listing
}

// listing is what a folder held at a time: its names as listed, and folded (see foldName).
type listing struct {
	changed time.Time
	names   map[string]bool
	folded  map[string]bool
}

// foldName is the name as a disk that ignores case and the form of Unicode compares it, or coarser: two names it
// gives alike are one name there, or might be.
func foldName(name string) string {
	return norm.NFD.String(cases.Fold().String(norm.NFD.String(name)))
}

// find says how the folder dir holds name.
func (l *listings) find(dir, name string) spelling {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		l.mu.Lock()
		delete(l.folders, dir)
		l.mu.Unlock()
		return absent
	}
	l.mu.Lock()
	known, ok := l.folders[dir]
	l.mu.Unlock()
	if ok && known.changed.Equal(info.ModTime()) {
		switch {
		case known.names[name]:
			return listed
		case known.folded[foldName(name)]:
			return otherwise
		}
		// what is not there, the folder is read again for: it may have come within the same tick of its clock
	}
	handle, err := os.Open(dir)
	if err != nil {
		return absent
	}
	names, err := handle.Readdirnames(-1)
	handle.Close()
	if err != nil {
		return absent
	}
	fresh := listing{changed: info.ModTime(), names: make(map[string]bool, len(names)),
		folded: make(map[string]bool, len(names))}
	for _, listedName := range names {
		fresh.names[listedName] = true
		fresh.folded[foldName(listedName)] = true
	}
	l.mu.Lock()
	l.folders[dir] = fresh
	l.mu.Unlock()
	switch {
	case fresh.names[name]:
		return listed
	case fresh.folded[foldName(name)]:
		return otherwise
	}
	return absent
}

// spelledAsListed checks the names of a clean resourcePath below root against the folders on the way: where one is
// there in another spelling, it answers false. A name that is not there at all ends the check, as nothing below it is.
func (l *listings) spelledAsListed(root, resourcePath string) bool {
	if resourcePath == "/" {
		return true
	}
	dir := root
	for _, name := range strings.Split(resourcePath[1:], "/") {
		switch l.find(dir, name) {
		case listed:
			dir = filepath.Join(dir, name)
		case otherwise:
			return false
		default:
			return true
		}
	}
	return true
}

// ignoresCase says whether the disk of dir reaches a name in another spelling: it looks for an entry of dir whose name
// changes in another case, or, where there is none, makes one for a moment. A folder it can neither read nor write in
// is taken to tell them apart; it holds nothing to reach.
func ignoresCase(dir string) bool {
	if entries, err := os.ReadDir(dir); err == nil {
		for _, entry := range entries {
			if other := otherCase(entry.Name()); other != entry.Name() {
				return sameEntry(dir, entry.Name(), other)
			}
		}
	}
	probe, err := os.CreateTemp(dir, tmpPrefix+"case-")
	if err != nil {
		return false
	}
	probe.Close()
	defer os.Remove(probe.Name())
	name := filepath.Base(probe.Name())
	return sameEntry(dir, name, strings.ToUpper(name))
}

// otherCase is name in upper case, or in lower case where it is upper case already.
func otherCase(name string) string {
	if upper := strings.ToUpper(name); upper != name {
		return upper
	}
	return strings.ToLower(name)
}

// sameEntry says whether the names one and other reach the same entry of dir.
func sameEntry(dir, one, other string) bool {
	first, err := os.Lstat(filepath.Join(dir, one))
	if err != nil {
		return false
	}
	second, err := os.Lstat(filepath.Join(dir, other))
	return err == nil && os.SameFile(first, second)
}
