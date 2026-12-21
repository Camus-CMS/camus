package publish

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"sync"
)

// Tree is a directory of a release (a Merkle tree as in Git):
// content-addressed, immutable. The hash of a tree depends only on the content
// of the directory. Unchanged subdirectories therefore have the same hash in every
// release and are shared between releases.
type Tree struct {
	Entries []TreeEntry `json:"e"` // sorted by key()
}

// TreeEntry is a file or directory in a tree.
type TreeEntry struct {
	Name string `json:"n"`
	Dir  bool   `json:"d,omitempty"` // true: the hash points to a tree, otherwise to a blob
	Hash string `json:"h"`
	N    int    `json:"c,omitempty"` // directories only: number of files below (makes Release.Files O(1))
	// At: files of a tree of times only (see times.go): since when the file is live as it is, in seconds since 1970
	// (UTC); such a file has no hash.
	At int64 `json:"t,omitempty"`
}

// key: name, then file before directory ("\x00" cannot occur in names).
func (e TreeEntry) key() string {
	if e.Dir {
		return e.Name + "\x001"
	}
	return e.Name + "\x000"
}

func (t *Tree) sort() {
	sort.Slice(t.Entries, func(i, j int) bool { return t.Entries[i].key() < t.Entries[j].key() })
}

// Encode returns the canonical encoding and the hash of the tree (SHA-256 over the
// bytes). Store and comparison use the same function so that "same content" always
// means "same hash". The entries are sorted in the process.
func (t *Tree) Encode() (hash string, data []byte, err error) {
	t.sort()
	if t.Entries == nil {
		t.Entries = []TreeEntry{} // canonical: an empty directory = "[]", never "null"
	}
	data, err = json.Marshal(t)
	if err != nil {
		return "", nil, err
	}
	checksum := sha256.Sum256(data)
	return hex.EncodeToString(checksum[:]), data, nil
}

// Files is the number of all files below this tree.
func (t *Tree) Files() int {
	files := 0
	for _, e := range t.Entries {
		if e.Dir {
			files += e.N
		} else {
			files++
		}
	}
	return files
}

func (t *Tree) remove(name string, dir bool) {
	out := t.Entries[:0]
	for _, e := range t.Entries {
		if e.Name == name && e.Dir == dir {
			continue
		}
		out = append(out, e)
	}
	t.Entries = out
}

func (t *Tree) find(name string, dir bool) (TreeEntry, bool) {
	k := TreeEntry{Name: name, Dir: dir}.key()
	i := sort.Search(len(t.Entries), func(i int) bool { return t.Entries[i].key() >= k })
	if i < len(t.Entries) && t.Entries[i].key() == k {
		return t.Entries[i], true
	}
	return TreeEntry{}, false
}

// entryHash is the hash of the entry of that name (a directory or a file); "" where t is nil or has none.
func (t *Tree) entryHash(name string, dir bool) string {
	if t == nil {
		return ""
	}
	if e, ok := t.find(name, dir); ok {
		return e.Hash
	}
	return ""
}

// TreeCache keeps the most recently read trees in memory. Since trees are immutable
// and addressed by their hash, entries stay valid across release
// switches: unchanged subtrees do not have to be read again after a publish
// are loaded.
type TreeCache struct {
	mu  sync.Mutex
	max int
	m   map[string]*Tree
}

// NewTreeCache keeps up to size directories (4096 if size is not positive).
func NewTreeCache(size int) *TreeCache {
	if size <= 0 {
		size = 4096
	}
	return &TreeCache{max: size, m: map[string]*Tree{}}
}

func (c *TreeCache) get(hash string) (*Tree, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.m[hash]
	return t, ok
}

func (c *TreeCache) put(hash string, tree *Tree) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.m) >= c.max {
		for k := range c.m { // evict an arbitrary entry
			delete(c.m, k)
			break
		}
	}
	c.m[hash] = tree
}

// WalkTree calls fn for every file of the tree (path, blob hash).
func WalkTree(ctx context.Context, s Store, root string, fn func(path, blobHash string) error) error {
	if root == "" {
		return nil
	}
	return walkTree(ctx, s, root, "", fn)
}

func walkTree(ctx context.Context, store Store, hash, prefix string, fn func(string, string) error) error {
	t, err := store.GetTree(ctx, hash)
	if err != nil {
		return err
	}
	for _, entry := range t.Entries {
		resourcePath := prefix + "/" + entry.Name
		if entry.Dir {
			if err := walkTree(ctx, store, entry.Hash, resourcePath, fn); err != nil {
				return err
			}
			continue
		}
		if err := fn(resourcePath, entry.Hash); err != nil {
			return err
		}
	}
	return nil
}
