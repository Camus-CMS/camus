// Package cachetag names what the responses of a live server show, for a CDN that empties its cache by tag (Cache-Tag
// of Cloudflare, Surrogate-Key of Fastly, Edge-Cache-Tag of Akamai, …; see live.cache_tags). A response carries the tag
// of its site and the tags of what its render read of the release (see Reads): the files (pages, shared parts, the
// metadata of files, images, also a file it looked for and did not find), the folders it listed, and the versions of a
// page in other languages it looked up. When a release goes live, the tags of what changed are emptied (see Changed):
// every response that showed something of it, and nothing else.
//
// A tag is the same on every server and short: "camus-" and 12 hex digits of a hash of what it names. The tag of a
// site is "camus-site-<name>"; emptying it empties all of the site. A response that read too much to name it all
// carries the tag of every change of its site instead (see Every), which every release that changes the site empties.
package cachetag

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/camus-cms/camus/internal/resource"
)

// prefix starts every tag, so that the tags of Camus do not meet those of something else in the same zone.
const prefix = "camus-"

// Site is the tag every response of the site carries: emptying it empties all of the site.
func Site(siteName string) string { return prefix + "site-" + siteName }

// Every is the tag of the responses of the site that read too much to name it (an archive, the sitemap): every release
// that changes something on the site empties it.
func Every(siteName string) string { return prefix + "site-" + siteName + "-every" }

// File is the tag of a file of the release: of the responses that read it, or looked for it.
func File(resourcePath string) string { return hashed("f", resourcePath) }

// Dir is the tag of a folder of the release: of the responses that listed what lies in it.
func Dir(resourcePath string) string { return hashed("d", resourcePath) }

// Versions is the tag of the versions of a page in other languages (see package translation): of the responses that
// looked them up, by the content path of the original.
func Versions(siteName, original string) string { return hashed("v", siteName+":"+original) }

func hashed(kind, name string) string {
	sum := sha256.Sum256([]byte(kind + ":" + name))
	return prefix + hex.EncodeToString(sum[:6])
}

// Changed are the tags to empty when the files at the resource paths changed (added, changed or deleted): the tag of
// each, and that of the folder it lies in, whose listing changed with it.
func Changed(resourcePaths ...string) []string {
	var out []string
	for _, resourcePath := range resourcePaths {
		out = append(out, File(resourcePath), Dir(path.Dir(resourcePath)))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// unnamed are the parts of the store whose files are not named in tags: a change of a theme, an extension or the
// definition of a site empties its sites whole (see Site).
var unnamed = []string{"/themes/", "/extensions/", "/site-store/"}

// Reads is what a render read of the release (see publish.ReleaseDriver.Recording). The zero value is ready to use;
// a nil *Reads notes nothing.
type Reads struct {
	mu       sync.Mutex
	files    map[string]bool
	dirs     map[string]bool
	versions map[string]bool // site and original, as Versions names them
}

// File notes a file the render read, or looked for.
func (r *Reads) File(resourcePath string) {
	if r == nil || isUnnamed(resourcePath) {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.files == nil {
		r.files = map[string]bool{}
	}
	r.files[resourcePath] = true
}

// Dir notes a folder the render listed.
func (r *Reads) Dir(resourcePath string) {
	if r == nil || isUnnamed(resourcePath+"/") {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dirs == nil {
		r.dirs = map[string]bool{}
	}
	r.dirs[resourcePath] = true
}

// Versions notes that the render looked up the versions of the original (a content path) in other languages.
func (r *Reads) Versions(siteName, original string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.versions == nil {
		r.versions = map[string]bool{}
	}
	r.versions[Versions(siteName, original)] = true
}

func isUnnamed(resourcePath string) bool {
	return slices.ContainsFunc(unnamed, func(dir string) bool { return strings.HasPrefix(resourcePath, dir) })
}

// Tags are the tags of a response of the site that read what r holds: the tag of the site first, then at most max-1
// others. Where there are more, the files of a folder are named by the folder (whose tag every change of a file in it
// empties), the fullest folders first; where that is not enough, by Every.
func (r *Reads) Tags(siteName string, maxTags int) []string {
	out := []string{Site(siteName)}
	if r == nil {
		return out
	}
	r.mu.Lock()
	files, dirs, versions := maps.Clone(r.files), maps.Clone(r.dirs), slices.Sorted(maps.Keys(r.versions))
	r.mu.Unlock()
	room := maxTags - 1
	byDir := map[string][]string{}
	for file := range files {
		byDir[path.Dir(file)] = append(byDir[path.Dir(file)], file)
	}
	count := len(files) + len(dirs) + len(versions)
	// the folders whose files to name by the folder, the fullest first, until the rest fits
	folded := map[string]bool{}
	for _, dir := range fullest(byDir) {
		if count <= room {
			break
		}
		if !dirs[dir] {
			count++ // the folder takes the place of its files
		}
		count -= len(byDir[dir])
		folded[dir] = true
	}
	if count > room {
		return append(out, Every(siteName))
	}
	tags := slices.Clone(versions)
	for dir := range dirs {
		tags = append(tags, Dir(dir))
	}
	for dir := range folded {
		tags = append(tags, Dir(dir))
	}
	for file := range files {
		if !folded[path.Dir(file)] {
			tags = append(tags, File(file))
		}
	}
	slices.Sort(tags)
	return append(out, slices.Compact(tags)...)
}

// readsJSON is how Reads are kept with the HTML of a page in a release (see publish/html.go).
type readsJSON struct {
	Files    []string `json:"files,omitempty"`
	Dirs     []string `json:"dirs,omitempty"`
	Versions []string `json:"versions,omitempty"`
}

// MarshalJSON writes what r holds, each list sorted: the same reads give the same bytes.
func (r *Reads) MarshalJSON() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return json.Marshal(readsJSON{
		Files: slices.Sorted(maps.Keys(r.files)), Dirs: slices.Sorted(maps.Keys(r.dirs)),
		Versions: slices.Sorted(maps.Keys(r.versions)),
	})
}

// UnmarshalJSON adds to r what MarshalJSON wrote.
func (r *Reads) UnmarshalJSON(data []byte) error {
	var read readsJSON
	if err := json.Unmarshal(data, &read); err != nil {
		return err
	}
	r.add(read.Files, read.Dirs, read.Versions)
	return nil
}

// Add notes in r what other holds.
func (r *Reads) Add(other *Reads) {
	if r == nil || other == nil {
		return
	}
	other.mu.Lock()
	files, dirs := slices.Collect(maps.Keys(other.files)), slices.Collect(maps.Keys(other.dirs))
	versions := slices.Collect(maps.Keys(other.versions))
	other.mu.Unlock()
	r.add(files, dirs, versions)
}

func (r *Reads) add(files, dirs, versions []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, list := range []struct {
		names []string
		into  *map[string]bool
	}{{files, &r.files}, {dirs, &r.dirs}, {versions, &r.versions}} {
		for _, name := range list.names {
			if *list.into == nil {
				*list.into = map[string]bool{}
			}
			(*list.into)[name] = true
		}
	}
}

// fullest are the folders, those with the most files first.
func fullest(byDir map[string][]string) []string {
	dirs := slices.Collect(maps.Keys(byDir))
	slices.SortFunc(dirs, func(a, b string) int {
		if len(byDir[a]) != len(byDir[b]) {
			return len(byDir[b]) - len(byDir[a])
		}
		return strings.Compare(a, b)
	})
	return dirs
}

// Recordable is a source that can note what is read of it (a release, see publish.ReleaseDriver.Recording).
type Recordable interface {
	// Recording is the same source noting in reads what is read of it.
	Recording(reads *Reads) resource.Driver
}

// Recorder is a source that notes what is read of it (publish.ReleaseDriver.Recording).
type Recorder interface {
	// CacheReads is where it notes what is read.
	CacheReads() *Reads
	// Unrecorded is the same source noting nothing.
	Unrecorded() resource.Driver
}

// ReadsOf is where src notes what is read of it, nil when it notes nothing.
func ReadsOf(src resource.Driver) *Reads {
	if recorder, ok := src.(Recorder); ok {
		return recorder.CacheReads()
	}
	return nil
}

// Unrecorded is src noting nothing: for what is read once for many renders (the index of the translations, of who may
// see what, of the search), which the renders that use it do not each read.
func Unrecorded(src resource.Driver) resource.Driver {
	if recorder, ok := src.(Recorder); ok {
		return recorder.Unrecorded()
	}
	return src
}
