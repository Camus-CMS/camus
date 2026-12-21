// Package access says who may see the pages and files of a site on the live server. What is protected, the metadata
// say, in the field "access":
//
//	/sites/demo/_site.yaml                              meta: {access: [authenticated]}  the whole site
//	/sites/demo/internal/_meta/_folder.yaml             access: [authenticated]          the folder and all in it
//	/sites/demo/internal/management/_meta/_folder.yaml  access: [management]             only the role "management"
//	/sites/demo/internal/notices.yaml                   meta: {access: [public]}         this page alone: everybody
//	/sites/demo/internal/_meta/plan.pdf.yaml            access: [finance]                this file alone
//
// The nearest setting decides: that of the page or file itself, else that of the nearest folder it lies in, else that
// of the site; with none at all everybody may see it. The setting of a page holds for the page alone, in each of its
// views (.json, .ics …); that of a folder for everything below it, also for addresses that do not exist, so that an
// address does not tell whether there is something behind it. A translation is protected by its original as well (see
// translation.Index.Address).
//
// Since the settings lie in the metadata, they go along when a page, a file or a folder is moved, renamed or copied,
// and they are published, approved, restored and rolled back with the content. Only a publisher may change one (see
// Guard). Only the live server asks: on the editorial server the editors see everything, on the audit server the
// auditors.
//
// The index reads every page for that, so it also knows from when each is off the net (meta.offline_at, see
// model.OfflineField and Index.Offline), from when the pages and files of a folder are (offline_at in the metadata of
// the folder), and from when those of the whole site are (meta.offline_at of the site settings, as the folder "/"): the
// live and the audit server ask it for that as well (see pipeline.Offline).
//
//	/sites/club/_site.yaml                            meta: {offline_at: 2027-01-10}   the whole site
//	/sites/club/fair/_meta/_folder.yaml               offline_at: 2026-12-24T18:00     the folder and everything in it
//	/sites/club/fair/raffle.yaml                      meta: {offline_at: 2026-12-20}   this page alone
package access

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// Field is the field of the metadata that holds a setting.
const Field = "access"

// The words of a setting besides the names of roles.
const (
	Public        = "public"        // everybody, also without signing in
	Authenticated = "authenticated" // everybody who is signed in
)

// Who is a setting: who may see a page, a file or a folder. Public and Authenticated stand alone; anything else names
// roles, of which one is enough (an administrator has every role). nil is no setting: what lies above decides.
type Who []string

// Parse reads the value of the field as YAML or JSON decode it: nil for none (no value, an empty list).
func Parse(value any) (Who, error) {
	var items []any
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case []any:
		items = typed
	case []string:
		for _, name := range typed {
			items = append(items, name)
		}
	case Who:
		for _, name := range typed {
			items = append(items, name)
		}
	default:
		return nil, fmt.Errorf("%s must be a list, like [%s]", Field, Authenticated)
	}
	var who Who
	for _, item := range items {
		name, ok := item.(string)
		name = strings.TrimSpace(name)
		switch {
		case name == "*":
			return nil, fmt.Errorf("%s: write %s instead of *", Field, Public)
		case !ok || name == "" || strings.Contains(name, ","):
			return nil, fmt.Errorf("%s: %v is not the name of a role", Field, item)
		}
		if !slices.Contains(who, name) {
			who = append(who, name)
		}
	}
	if len(who) > 1 && (slices.Contains(who, Public) || slices.Contains(who, Authenticated)) {
		return nil, fmt.Errorf("%s: %s and %s stand alone, without roles", Field, Public, Authenticated)
	}
	return who, nil
}

// IsPublic says whether everybody may see it, also without signing in.
func (w Who) IsPublic() bool { return len(w) == 0 || len(w) == 1 && w[0] == Public }

// Allows says whether the principal (nil: nobody is signed in) may see it. An account that has to change its password
// first counts as not signed in.
func (w Who) Allows(principal *authz.Principal) bool {
	if w.IsPublic() {
		return true
	}
	if principal == nil || principal.MustChangePassword {
		return false
	}
	if w[0] == Authenticated {
		return true
	}
	for _, role := range w {
		if principal.Has(role) {
			return true
		}
	}
	return false
}

// Within says whether everybody w lets in, other lets in as well: w is as strict as other, or stricter.
func (w Who) Within(other Who) bool {
	switch {
	case other.IsPublic():
		return true
	case w.IsPublic():
		return false
	case other[0] == Authenticated:
		return true
	case w[0] == Authenticated:
		return false
	}
	for _, role := range w {
		if !slices.Contains(other, role) {
			return false
		}
	}
	return true
}

// Same says whether w and other let in the same people (no setting and [public] do).
func (w Who) Same(other Who) bool { return w.Within(other) && other.Within(w) }

// Equal says whether w and other are the same setting: the same words in any order. No setting and [public] are not:
// the one leaves it to what lies above, the other makes an exception.
func (w Who) Equal(other Who) bool {
	if len(w) != len(other) {
		return false
	}
	for _, name := range w {
		if !slices.Contains(other, name) {
			return false
		}
	}
	return true
}

// Effective is the setting as it holds: [public] for none.
func (w Who) Effective() Who {
	if w.IsPublic() {
		return Who{Public}
	}
	return w
}

// String is the setting as a log reads it: public, authenticated or the roles.
func (w Who) String() string {
	if w.IsPublic() {
		return Public
	}
	return strings.Join(w, ", ")
}

// nobody is what a setting that cannot be read stands for: administrators only (they have every role).
var nobody = Who{"admin"}

// The kinds of what a setting belongs to.
const (
	KindPage   = "page"
	KindFile   = "file"
	KindFolder = "folder"
	KindSite   = "site"
	kindMedia  = "media" // a file of the site (an image, a PDF …) as an address, without its metadata
)

// Setting is a setting as the metadata hold it.
type Setting struct {
	Path string `json:"path"` // the address of the page or file, the path of the folder ("/" for the site)
	Kind string `json:"kind"` // page | file | folder | site
	Who  Who    `json:"access"`
	File string `json:"file"` // the file that holds it (its resource path)
}

// Decision is who may see an address, and which setting says so.
type Decision struct {
	Who  Who    `json:"access"`         // nil: everybody, no setting decides
	From string `json:"from,omitempty"` // the path of the setting that decides (see Setting.Path)
	Kind string `json:"kind,omitempty"` // and its kind
}

func (s Setting) decision() Decision { return Decision{Who: s.Who, From: s.Path, Kind: s.Kind} }

// Problem is a setting that cannot be read. Until it is mended, what it is about is for administrators only.
type Problem struct {
	Path    string `json:"path"` // the file (its resource path)
	Message string `json:"message"`
}

// entry is what a file of the site says, by its resource path.
type entry struct {
	kind    string // KindPage, KindFile (metadata of a file), KindFolder, KindSite or kindMedia
	address string // the address of the page or file, the path of the folder, "/" for the site
	index   bool   // a page that is the index page of its folder
	who     Who
	problem string
	offline time.Time // a page, a folder: from when it is off the net (model.OfflineAt), zero for never
}

// classify says what the file at resourcePath (rel: its path in the site) is to the index; false for a file that is
// never served and holds no setting (hidden files and folders, the drafts of a theme …).
func classify(contentSite *site.Site, rel, resourcePath string) (entry, bool) {
	if model.IsMetaFile(rel) {
		subject, folder, _ := model.MetaSubject(rel)
		if subject == "/" || hiddenPath(subject) {
			return entry{}, false // the root has no metadata: the site settings speak for it
		}
		if folder {
			return entry{kind: KindFolder, address: subject}, true
		}
		return entry{kind: KindFile, address: subject}, true
	}
	if rel == "/"+theme.SiteFile {
		return entry{kind: KindSite, address: "/"}, true
	}
	if hiddenPath(rel) {
		return entry{}, false
	}
	if model.IsModelFile(rel) {
		address, ok := contentSite.PublicPath(resourcePath)
		if !ok {
			return entry{}, false
		}
		base := path.Base(rel)
		return entry{kind: KindPage, address: address, index: base == "index.yaml" || base == "index.yml"}, true
	}
	return entry{kind: kindMedia, address: rel}, true
}

// hiddenPath says whether a path has a part that is never served: one that starts with "_" or ".".
func hiddenPath(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

// settingOf reads the setting of a file of the given kind: of a page or the site settings (in meta), or of metadata.
// readable is false for a file that cannot be read at all; problem says why the setting in it cannot be used.
func settingOf(kind, resourcePath string, data []byte) (who Who, problem string, readable bool) {
	who, _, problem, readable = metaOf(kind, resourcePath, data, nil)
	return who, problem, readable
}

// metaOf is settingOf with, for a page, a folder or the site settings, the time from when it is off the net (see
// model.OfflineAt), read in loc.
func metaOf(
	kind, resourcePath string, data []byte, loc *time.Location,
) (who Who, offline time.Time, problem string, readable bool) {
	var value any
	switch kind {
	case KindPage, KindSite:
		pageModel, err := model.Parse(resourcePath, data)
		if err != nil {
			return nil, offline, "", false
		}
		value = pageModel.Meta[Field]
		offline, _ = model.OfflineAt(pageModel.Meta, loc) // of a page, or of the site settings for the whole site
	case KindFile, KindFolder:
		values, err := model.ParseMeta(resourcePath, data)
		if err != nil {
			return nil, offline, "", false
		}
		value = values[Field]
		if kind == KindFolder {
			offline, _ = model.OfflineAt(values, loc)
		}
	default:
		return nil, offline, "", true
	}
	who, err := Parse(value)
	if err != nil {
		return nil, offline, err.Error(), true
	}
	return who, offline, "", true
}

// Index holds the settings of one site: what each page, file and folder says, and the addresses there are. The methods
// may be called on a nil Index: then everything is public.
type Index struct {
	site     *site.Site
	entries  map[string]entry     // by resource path
	own      map[string]Setting   // the address of a page or file → its own setting
	folders  map[string]Setting   // the path of a folder → its setting ("/": that of the site)
	pages    map[string]bool      // the address of every page → whether it is the index page of its folder
	files    map[string]bool      // the address of every file
	offline  map[string]time.Time // the address of a page → from when it is off the net (see Offline)
	gone     map[string]time.Time // the path of a folder → from when its pages and files are off the net ("/": site)
	ends     []time.Time          // those times, sorted
	problems []Problem
}

// Of is who may see an address of the site, and which setting says so: that of the page or file at the address, else
// that of the nearest folder (the address itself, when it is a folder or nothing at all, and what lies above).
func (x *Index) Of(address string) Decision {
	if x == nil {
		return Decision{}
	}
	address = path.Clean("/" + address)
	if setting, ok := x.own[address]; ok {
		return setting.decision()
	}
	start := address
	if index, page := x.pages[address]; page && !index || x.files[address] {
		start = path.Dir(address) // a page or a file lies in its folder; the index page of a folder is its address
	}
	for dir := start; ; dir = path.Dir(dir) {
		if setting, ok := x.folders[dir]; ok {
			return setting.decision()
		}
		if dir == "/" {
			return Decision{}
		}
	}
}

// Own is the setting of the page or file at an address, or with folder that of the folder; nil for none.
func (x *Index) Own(address string, folder bool) Who {
	if x == nil {
		return nil
	}
	address = path.Clean("/" + address)
	if folder {
		if address == "/" {
			return nil // the site's: see Of
		}
		return x.folders[address].Who
	}
	return x.own[address].Who
}

// Above is who may see an address when it has no setting of its own: what the folders say that it lies in. For a
// folder (folder), what those above it say; the index page of a folder lies in the folder.
func (x *Index) Above(address string, folder bool) Decision {
	if x == nil {
		return Decision{}
	}
	address = path.Clean("/" + address)
	start := path.Dir(address)
	if !folder && x.pages[address] {
		start = address
	}
	if address == "/" {
		if folder {
			return Decision{}
		}
		start = "/"
	}
	for dir := start; ; dir = path.Dir(dir) {
		if setting, ok := x.folders[dir]; ok {
			return setting.decision()
		}
		if dir == "/" {
			return Decision{}
		}
	}
}

// Has says whether there is a page or a file at the address.
func (x *Index) Has(address string) bool {
	if x == nil {
		return false
	}
	_, page := x.pages[address]
	return page || x.files[address]
}

// Addresses are the addresses of every page and file of the site, sorted.
func (x *Index) Addresses() []string {
	if x == nil {
		return nil
	}
	out := make([]string, 0, len(x.pages)+len(x.files))
	for address := range x.pages {
		out = append(out, address)
	}
	for address := range x.files {
		out = append(out, address)
	}
	sort.Strings(out)
	return out
}

// Settings are all settings of the site, by path (that of the site first).
func (x *Index) Settings() []Setting {
	if x == nil {
		return []Setting{}
	}
	out := make([]Setting, 0, len(x.own)+len(x.folders))
	for _, setting := range x.folders {
		out = append(out, setting)
	}
	for _, setting := range x.own {
		out = append(out, setting)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Kind == KindSite || out[i].Kind == KindFolder && out[j].Kind != KindSite
	})
	return out
}

// Roles are the roles the settings name, sorted.
func (x *Index) Roles() []string {
	out := []string{}
	for _, setting := range x.Settings() {
		for _, name := range setting.Who {
			if name != Public && name != Authenticated && !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	sort.Strings(out)
	return out
}

// Problems are the settings that cannot be read, by file.
func (x *Index) Problems() []Problem {
	if x == nil {
		return []Problem{}
	}
	return append([]Problem{}, x.problems...)
}

// Moved is the index as it is once files have moved here from the index from (the same one, or that of another site),
// or, with keep, been copied: pairs of resource paths, from → to, pages, files and metadata alike, each taking what it
// says along.
func (x *Index) Moved(from *Index, pairs map[string]string, keep bool) *Index {
	builder := &Builder{site: x.site, entries: make(map[string]entry, len(x.entries))}
	for resourcePath, known := range x.entries {
		builder.entries[resourcePath] = known
	}
	if !keep && from == x {
		for source := range pairs {
			delete(builder.entries, source)
		}
	}
	for source, target := range pairs {
		known, ok := from.entries[source]
		rel, inSite := x.site.Rel(target)
		if !ok || !inSite {
			continue
		}
		moved, ok := classify(x.site, rel, target)
		if !ok {
			continue
		}
		moved.who, moved.problem, moved.offline = known.who, known.problem, known.offline
		builder.entries[target] = moved
	}
	return builder.Index()
}

// Builder collects the settings of a site file by file (see Build).
type Builder struct {
	site    *site.Site
	entries map[string]entry
}

// NewBuilder starts the index of a site.
func NewBuilder(contentSite *site.Site) *Builder {
	return &Builder{site: contentSite, entries: map[string]entry{}}
}

// Add takes a file of the site into the index: its resource path and, for a page, the site settings or metadata, its
// content. A file that cannot be read protects what it is about from everybody but administrators.
func (b *Builder) Add(resourcePath string, data []byte) {
	rel, ok := b.site.Rel(resourcePath)
	if !ok {
		return
	}
	found, ok := classify(b.site, rel, resourcePath)
	if !ok {
		return
	}
	if found.kind != kindMedia {
		who, offline, problem, readable := metaOf(found.kind, resourcePath, data, b.site.Location())
		found.offline = offline
		switch {
		case !readable:
			found.who = nobody // the link check reports what cannot be read
		case problem != "":
			found.who, found.problem = nobody, problem
		default:
			found.who = who
		}
	}
	b.entries[resourcePath] = found
}

// Index puts the settings together. Of a page and a folder page of the same name (b.yaml beside b/index.yaml), the
// one that is served counts: the page.
func (b *Builder) Index() *Index {
	x := &Index{
		site:    b.site,
		entries: b.entries,
		own:     map[string]Setting{},
		folders: map[string]Setting{},
		pages:   map[string]bool{},
		files:   map[string]bool{},
		offline: map[string]time.Time{},
		gone:    map[string]time.Time{},
	}
	paths := make([]string, 0, len(b.entries))
	for resourcePath := range b.entries {
		paths = append(paths, resourcePath)
	}
	sort.Strings(paths) // "/b.yaml" before "/b/index.yaml"
	for _, resourcePath := range paths {
		known := b.entries[resourcePath]
		if known.problem != "" {
			x.problems = append(x.problems, Problem{Path: resourcePath, Message: known.problem})
		}
		setting := Setting{Path: known.address, Kind: known.kind, Who: known.who, File: resourcePath}
		switch known.kind {
		case kindMedia:
			x.files[known.address] = true
		case KindPage:
			if _, taken := x.pages[known.address]; taken {
				continue
			}
			x.pages[known.address] = known.index
			if known.who != nil {
				x.own[known.address] = setting
			}
			if !known.offline.IsZero() {
				x.offline[known.address] = known.offline
				x.ends = append(x.ends, known.offline)
			}
		case KindFile:
			if known.who != nil {
				x.own[known.address] = setting
			}
		case KindFolder, KindSite:
			if known.who != nil {
				x.folders[known.address] = setting
			}
			if !known.offline.IsZero() {
				x.gone[known.address] = known.offline
				x.ends = append(x.ends, known.offline)
			}
		}
	}
	sort.Slice(x.ends, func(i, j int) bool { return x.ends[i].Before(x.ends[j]) })
	return x
}

// Offline is from when the page or file at an address is off the net: the time of the page itself (see
// model.OfflineField) or that of a folder it lies in, the site's too, whichever comes first; a file has no time of its
// own here (its rights end at expires, see model.Expiry), it goes with its folders. Zero for what stays, and for an
// address without a page or a file. A translation is off the net when its original is as well: ask for the address of
// that too (see translation.Index.Address).
func (x *Index) Offline(address string) time.Time {
	at, _ := x.OfflineOf(address, false)
	return at
}

// OfflineOf is Offline with the folder whose time it is ("" for the time of the page itself, "/" for that of the
// site). With folder, it is the time of the folder at the address, its own or that of a folder it lies in, whether it
// has an index page or not; the folder "/" is the site.
func (x *Index) OfflineOf(address string, folder bool) (at time.Time, from string) {
	if x == nil {
		return time.Time{}, ""
	}
	address = path.Clean("/" + address)
	start := address
	if !folder {
		index, page := x.pages[address]
		switch {
		case page:
			at = x.offline[address]
			if !index {
				start = path.Dir(address) // the index page of a folder is the folder; another page lies in its folder
			}
		case x.files[address]:
			start = path.Dir(address)
		default:
			return time.Time{}, ""
		}
	}
	for dir := start; ; dir = path.Dir(dir) {
		if gone, ok := x.gone[dir]; ok && (at.IsZero() || gone.Before(at)) {
			at, from = gone, dir
		}
		if dir == "/" {
			return at, from
		}
	}
}

// FolderTimes are the times of the folders from which their pages and files are off the net, by the path of the
// folder; "/" is the time of the whole site.
func (x *Index) FolderTimes() map[string]time.Time {
	if x == nil {
		return map[string]time.Time{}
	}
	return maps.Clone(x.gone)
}

// Time is a time from which a page, a folder or the whole site is off the net, as Times lists it.
type Time struct {
	Kind    string    // KindPage, KindFolder or KindSite
	Address string    // the address of the page, the path of the folder, "/" for the site
	File    string    // the resource path of the page, of the metadata of the folder, of the settings of the site
	At      time.Time // from when it is off the net
}

// Times are the times the pages, the folders and the site themselves say they are off the net from (not those they
// take from a folder they lie in), the earliest first: what a calendar shows. Of a page and a folder page of the same
// name, the one that is served counts, as in Index.
func (x *Index) Times() []Time {
	if x == nil {
		return nil
	}
	var out []Time
	for resourcePath, known := range x.entries {
		if known.offline.IsZero() {
			continue
		}
		switch known.kind {
		case KindPage:
			if !x.offline[known.address].Equal(known.offline) || x.servedPage(known.address) != resourcePath {
				continue
			}
		case KindFolder, KindSite:
		default:
			continue
		}
		out = append(out, Time{Kind: known.kind, Address: known.address, File: resourcePath, At: known.offline})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.Before(out[j].At)
		}
		return out[i].Address < out[j].Address
	})
	return out
}

// servedPage is the resource path of the page that is served at an address: of a page and a folder page of the same
// name, the one that sorts first ("/b.yaml" before "/b/index.yaml", see Builder.Index).
func (x *Index) servedPage(address string) string {
	served := ""
	for resourcePath, known := range x.entries {
		if known.kind == KindPage && known.address == address && (served == "" || resourcePath < served) {
			served = resourcePath
		}
	}
	return served
}

// NextOffline is the next time after now at which a page, a folder or the whole site goes off the net; zero when none
// does.
func (x *Index) NextOffline(now time.Time) time.Time {
	if x == nil {
		return time.Time{}
	}
	at := sort.Search(len(x.ends), func(i int) bool { return x.ends[i].After(now) })
	if at == len(x.ends) {
		return time.Time{}
	}
	return x.ends[at]
}

// Change is an address whose access differs between two states of a site.
type Change struct {
	Path   string `json:"path"`           // the address in the new state
	From   string `json:"from,omitempty"` // its address before, when it moved
	Before Who    `json:"before"`
	After  Who    `json:"after"`
	Looser bool   `json:"looser"` // people may see it who could not before
}

// Compare lists the addresses whose access differs between two states of a site: those there in both, and those that
// moved (moved: the address after → the address before).
func Compare(before, after *Index, moved map[string]string) []Change {
	out := []Change{}
	for _, address := range after.Addresses() {
		was, ok := moved[address]
		if !ok {
			if !before.Has(address) {
				continue // new: nobody could see it before
			}
			was = address
		}
		then, now := before.Of(was).Who, after.Of(address).Who
		if then.Same(now) {
			continue
		}
		change := Change{Path: address, Before: then.Effective(), After: now.Effective(), Looser: !now.Within(then)}
		if was != address {
			change.From = was
		}
		out = append(out, change)
	}
	return out
}
