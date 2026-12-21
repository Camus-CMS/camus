// Package translation links the language versions of the pages of a site. A site with more than one language (see
// site.Site.Languages) has the pages of its default language in its root and those of every other language in a folder
// named by its code, each with names and folders of its own:
//
//	/sites/kulturkreis/programm/musik/konzert.yaml      the original, in the default language
//	/sites/kulturkreis/en/program/music/concert.yaml    meta: {translation_of: ref:/programm/musik/konzert}
//
// Only the translation names its original. Whoever translates writes the files of their own language only, and two
// pages cannot say different things about each other. A folder is translated by its index page, or, where it has none,
// by its metadata (_meta/_folder.yaml, the same field). Since the link is a reference, moving the original rewrites it,
// the link check reports it when it points nowhere, and the original cannot be deleted while a translation names it.
//
// An Index puts the links of a site together: for every page and folder its versions in the other languages. A
// translation takes the fields that are the same in every language from its original (see Merge).
package translation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/site"
)

// Field is the field of the metadata of a page (meta) or of a folder (_meta/_folder.yaml) that names the original of a
// translation: a reference to a page or a folder in another language.
const Field = model.TranslationField

// Problem is a link that cannot be used as it is: the file it is in (its resource path) and why. The link is left out.
type Problem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
	// Missing: the link names nothing, which the link check reports as a broken reference already.
	Missing bool `json:"-"`
}

func (p Problem) String() string { return p.Path + ": " + p.Message }

// Index holds the links between the versions of the pages and folders of one site. Paths are content paths of the site
// (/en/program, /_navigation; a folder is its own path). The methods may be called on a nil Index (a site with one
// language): then nothing has a translation.
type Index struct {
	site     *site.Site
	files    map[string]string            // content path → the resource path of its model
	original map[string]string            // content path of a translation → that of its original
	versions map[string]map[string]string // content path of an original → language → the content path of that version
	problems []Problem
}

// Original is the content path of the original of a page or folder: its own when it is no translation.
func (x *Index) Original(contentPath string) string {
	if x == nil {
		return contentPath
	}
	if original, ok := x.original[contentPath]; ok {
		return original
	}
	return contentPath
}

// Version is the content path of the version of a page or folder in a language, and whether there is one. A path that
// lies in that language already is its own version.
func (x *Index) Version(contentPath, lang string) (string, bool) {
	if x == nil {
		return "", false
	}
	if x.site.LanguageOf(contentPath) == lang {
		return contentPath, true
	}
	version, ok := x.versions[x.Original(contentPath)][lang]
	return version, ok
}

// Versions are the versions of a page or folder by language, itself among them; nil when it has none in another
// language.
func (x *Index) Versions(contentPath string) map[string]string {
	if x == nil {
		return nil
	}
	group := x.versions[x.Original(contentPath)]
	if len(group) < 2 {
		return nil
	}
	out := make(map[string]string, len(group))
	for lang, version := range group {
		out[lang] = version
	}
	return out
}

// File is the resource path of the model at a content path (the index page of a folder); "" when there is none.
func (x *Index) File(contentPath string) string {
	if x == nil {
		return ""
	}
	return x.files[contentPath]
}

// Address is a content path as the original says it: the path of the original for a translation, and for a path below
// a translated page or folder the same path below its original (/en/internal/report → /intern/report when /en/internal
// translates /intern). The rules of the server that protect a page by its path protect its translations with it. A path
// with nothing translated above it is its own address.
func (x *Index) Address(contentPath string) string {
	if x == nil {
		return contentPath
	}
	for above := contentPath; ; above = path.Dir(above) {
		if original, ok := x.original[above]; ok {
			return path.Join(original, strings.TrimPrefix(contentPath, above))
		}
		if above == "/" {
			return contentPath
		}
	}
}

// Problems are the links that were left out, in the order of the files.
func (x *Index) Problems() []Problem {
	if x == nil {
		return nil
	}
	return append([]Problem{}, x.problems...)
}

// Builder collects the links of a site file by file (see Build; the link check, which reads every file anyway, uses it
// too).
type Builder struct {
	site    *site.Site
	entries map[string]entry // by resource path: a file added again replaces what it said before
	folders map[string]bool  // content paths of the folders that hold a file
}

type entry struct {
	resourcePath string
	contentPath  string
	folder       bool   // the metadata of a folder, not a page
	link         string // what its translation_of names (a reference), "" for none
	problem      string // why the file could not be read
}

// NewBuilder starts the index of a site.
func NewBuilder(contentSite *site.Site) *Builder {
	return &Builder{site: contentSite, entries: map[string]entry{}, folders: map[string]bool{"/": true}}
}

// Add takes a file of the site into the index: its resource path and, for a model or the metadata of a folder, its
// content. Every other file only says that its folders exist.
func (b *Builder) Add(resourcePath string, data []byte) {
	rel, ok := b.site.Rel(resourcePath)
	if !ok {
		return
	}
	for dir := path.Dir(rel); dir != "/" && dir != "."; dir = path.Dir(dir) {
		if path.Base(dir) != model.MetaDir {
			b.folders[dir] = true
		}
	}
	contentPath, folder, ok := ContentPath(b.site, resourcePath)
	if !ok {
		return
	}
	added := entry{resourcePath: resourcePath, contentPath: contentPath, folder: folder}
	switch {
	case data == nil:
	case folder:
		if values, err := model.ParseMeta(resourcePath, data); err != nil {
			added.problem = err.Error()
		} else {
			added.link, _ = values[Field].(string)
		}
	default:
		if pageModel, err := model.Parse(resourcePath, data); err != nil {
			added.problem = err.Error()
		} else {
			added.link, _ = pageModel.Meta[Field].(string)
		}
	}
	b.entries[resourcePath] = added
}

// ContentPath is the content path of what a file of the site can link to its versions (see Field): of the page for a
// model, of the folder (folder is true) for the metadata of a folder. ok is false for any other file.
func ContentPath(contentSite *site.Site, resourcePath string) (contentPath string, folder, ok bool) {
	switch {
	case model.IsModelFile(resourcePath):
		contentPath, ok = contentSite.PublicPath(resourcePath)
		return contentPath, false, ok
	case path.Base(resourcePath) == model.FolderMetaFile && model.IsMetaFile(resourcePath):
		subject, _, _ := model.MetaSubject(resourcePath)
		contentPath, ok = contentSite.Rel(subject)
		return contentPath, true, ok
	}
	return "", false, false
}

// Index checks the links and puts them together. A link is left out (and reported) when it names nothing in the site,
// a page in its own language, or a translation instead of the original; of two translations of one original into the
// same language the first one (by its path) counts. A folder page links its folder before the folder's metadata do.
// The folders of the languages are versions of the root without saying so (see linkLanguageFolders).
func (b *Builder) Index() *Index {
	x := &Index{
		site:     b.site,
		files:    map[string]string{},
		original: map[string]string{},
		versions: map[string]map[string]string{},
	}
	entries := make([]entry, 0, len(b.entries))
	for _, e := range b.entries {
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].folder != entries[j].folder {
			return !entries[i].folder
		}
		return entries[i].resourcePath < entries[j].resourcePath
	})
	links := map[string]entry{} // content path of a translation → the entry that links it
	for _, file := range entries {
		if !file.folder {
			if _, taken := x.files[file.contentPath]; !taken {
				x.files[file.contentPath] = file.resourcePath
			}
		}
		if file.problem != "" || strings.TrimSpace(file.link) == "" {
			continue
		}
		if _, linked := links[file.contentPath]; !linked {
			links[file.contentPath] = file
		}
	}
	targets := map[string]string{} // content path of a translation → that of what it names
	for _, contentPath := range sortedKeys(links) {
		linking := links[contentPath]
		target, problem, missing := b.target(x, linking)
		if problem != "" {
			x.problems = append(x.problems, Problem{Path: linking.resourcePath, Message: problem, Missing: missing})
			continue
		}
		targets[contentPath] = target
	}
	for _, contentPath := range sortedKeys(targets) {
		target, linking := targets[contentPath], links[contentPath]
		if _, isTranslation := targets[target]; isTranslation {
			x.problems = append(x.problems, Problem{Path: linking.resourcePath, Message: fmt.Sprintf(
				"%s %s is itself a translation: name its original %s", Field, target, targets[target])})
			continue
		}
		lang, originalLang := b.site.LanguageOf(contentPath), b.site.LanguageOf(target)
		group := x.versions[target]
		if group == nil {
			group = map[string]string{originalLang: target}
			x.versions[target] = group
		}
		if other, taken := group[lang]; taken {
			x.problems = append(x.problems, Problem{Path: linking.resourcePath, Message: fmt.Sprintf(
				"%s already translates %s into %s", other, target, lang)})
			continue
		}
		group[lang] = contentPath
		x.original[contentPath] = target
	}
	b.linkLanguageFolders(x)
	return x
}

// linkLanguageFolders makes the folders of the languages versions of each other, and of the root, unless they say
// otherwise: /en translates /, so that a list of the root on an English page lists /en.
func (b *Builder) linkLanguageFolders(x *Index) {
	root := "/"
	if _, taken := x.original[root]; taken {
		return // the root translates something itself; nothing to add to
	}
	for _, lang := range b.site.Languages[1:] {
		folder := b.site.LanguageRoot(lang)
		if !b.folders[folder] {
			continue
		}
		if _, linked := x.original[folder]; linked {
			continue
		}
		group := x.versions[root]
		if group == nil {
			group = map[string]string{b.site.Language(): root}
			x.versions[root] = group
		}
		if _, taken := group[lang]; taken {
			continue
		}
		group[lang] = folder
		x.original[folder] = root
	}
}

// target is the content path a link names, or why it cannot be used (missing: because it names nothing).
func (b *Builder) target(x *Index, linking entry) (target, problem string, missing bool) {
	ref, ok := model.ParseRef(linking.link)
	if !ok || strings.Contains(ref, "#") {
		return "", fmt.Sprintf(
			"%s must be a reference to a page or folder, like ref:/about (not %q)", Field, linking.link), false
	}
	target = path.Clean(ref)
	_, isPage := x.files[target]
	if !isPage && !b.folders[target] {
		return "", fmt.Sprintf("%s names %s, which does not exist", Field, target), true
	}
	if lang := b.site.LanguageOf(linking.contentPath); b.site.LanguageOf(target) == lang {
		return "", fmt.Sprintf("%s names %s, a page in its own language (%s)", Field, target, lang), false
	}
	return target, "", false
}

// Build reads the links of the site from a store: every model and the metadata of every folder in the root. It is nil
// for a site with one language.
func Build(ctx context.Context, src resource.Driver, contentSite *site.Site) (*Index, error) {
	if !contentSite.Multilingual() {
		return nil, nil
	}
	builder := NewBuilder(contentSite)
	err := walk(ctx, src, contentSite.Root, func(resourcePath string, linking bool) error {
		if !linking {
			builder.Add(resourcePath, nil)
			return nil
		}
		loaded, err := src.Get(ctx, resourcePath)
		if errors.Is(err, resource.ErrNotFound) { // removed while being read
			return nil
		}
		if err != nil {
			return err
		}
		builder.Add(resourcePath, loaded.Data)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return builder.Index(), nil
}

// walk calls file for every file below dir; linking says whether it can hold a link (a model, or the metadata of a
// folder, which may not exist). Files and folders whose name starts with "." are left out, and of the folders "_meta"
// only the metadata of the folder itself.
func walk(
	ctx context.Context, src resource.Driver, dir string, file func(resourcePath string, linking bool) error,
) error {
	entries, err := src.List(ctx, dir)
	if errors.Is(err, resource.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, en := range entries {
		full := path.Join(dir, en.Name)
		switch {
		case strings.HasPrefix(en.Name, "."):
		case en.IsDir && en.Name == model.MetaDir:
			if err := file(path.Join(full, model.FolderMetaFile), true); err != nil {
				return err
			}
		case en.IsDir:
			if err := walk(ctx, src, full, file); err != nil {
				return err
			}
		default:
			if err := file(full, model.IsModelFile(en.Name)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Cache keeps the index of every site. The index of a release is built once (a release never changes); that of the
// working tree whenever one of its models has another version than the last time, which is found by looking at the
// files without reading them. A nil Cache builds the index every time.
type Cache struct {
	mu      sync.Mutex
	entries map[string]cached // site → its index
}

type cached struct {
	stamp string
	index *Index
}

// Index returns the index of a site in a store; nil for a site with one language.
func (c *Cache) Index(ctx context.Context, src resource.Driver, contentSite *site.Site) (*Index, error) {
	src = cachetag.Unrecorded(src) // built once for many renders, which note what they look up (see package cachetag)
	if !contentSite.Multilingual() {
		return nil, nil
	}
	if c == nil {
		return Build(ctx, src, contentSite)
	}
	stamp, err := stampOf(ctx, src, contentSite)
	if err != nil || stamp == "" {
		return Build(ctx, src, contentSite)
	}
	key := contentSite.Name + "|" + contentSite.Root
	c.mu.Lock()
	hit, ok := c.entries[key]
	c.mu.Unlock()
	if ok && hit.stamp == stamp {
		return hit.index, nil
	}
	index, err := Build(ctx, src, contentSite)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]cached{}
	}
	c.entries[key] = cached{stamp: stamp, index: index}
	c.mu.Unlock()
	return index, nil
}

// stampOf sums up what the index of a site is built from: the release, or else its files, with the versions of those
// that can hold a link. "" for a store without versions.
func stampOf(ctx context.Context, src resource.Driver, contentSite *site.Site) (string, error) {
	prefix := strings.Join(contentSite.Languages, ",") + "|"
	if rv, ok := src.(resource.Revisioned); ok && rv.Revision() != "" {
		return prefix + "release " + rv.Revision(), nil
	}
	var parts []string
	err := walk(ctx, src, contentSite.Root, func(resourcePath string, linking bool) error {
		if !linking {
			parts = append(parts, resourcePath)
			return nil
		}
		stat, err := resource.StatOf(ctx, src, resourcePath)
		switch {
		case errors.Is(err, resource.ErrNotFound):
			return nil
		case err != nil:
			return err
		case stat.Version == "":
			return errNoVersion
		}
		parts = append(parts, resourcePath+"@"+stat.Version)
		return nil
	})
	if errors.Is(err, errNoVersion) {
		return "", nil // a store without versions: build the index every time (see Index)
	}
	return prefix + strings.Join(parts, "|"), err
}

var errNoVersion = errors.New("the store has no versions")

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Merge is a translation as it is shown: its own values, with the fields that are the same in every language (fields
// and meta, see schema.Registry.Shared) as its original has them, and its lists of entries as those of the original
// with its own texts in them (see schema.Entries.Merge). A translation of another type than its original is shown as
// it is.
func Merge(own, original *model.Model, sharing schema.Sharing) *model.Model {
	if original == nil || own.Type != original.Type || len(sharing.Fields)+len(sharing.Meta)+len(sharing.Lists) == 0 {
		return own
	}
	merged := *own
	merged.Fields = withShared(own.Fields, original.Fields, sharing.Fields)
	merged.Meta = withShared(own.Meta, original.Meta, sharing.Meta)
	for name, entries := range sharing.Lists {
		if value, ok := original.Fields[name]; ok {
			merged.Fields[name] = entries.Merge(own.Fields[name], value)
		} else {
			delete(merged.Fields, name)
		}
	}
	return &merged
}

func withShared(own, original map[string]any, shared []string) map[string]any {
	out := make(map[string]any, len(own)+len(shared))
	for name, value := range own {
		out[name] = value
	}
	for _, name := range shared {
		if value, ok := original[name]; ok {
			out[name] = value
		} else {
			delete(out, name)
		}
	}
	return out
}

// BaseField is the field of the metadata of a translation that holds the Base of its original as it was when the
// translation was made or last brought up to date: the editorial UI tells when the original has changed since.
const BaseField = "translation_base"

// Base sums up the words of a page: its title and the fields and meta fields it does not share with its translations
// (see schema.Registry.Shared), of its lists of entries the texts of each entry, without the link of a translation.
// It changes when a text changes or an entry with texts comes, not when a date or an image does.
func Base(pageModel *model.Model, sharing schema.Sharing) string {
	fields := without(pageModel.Fields, sharing.Fields)
	for name, entries := range sharing.Lists {
		if value, ok := fields[name]; ok {
			fields[name] = entries.Texts(value)
		}
	}
	words := map[string]any{
		"title":  pageModel.Title,
		"fields": fields,
		"meta":   without(pageModel.Meta, append(append([]string{}, sharing.Meta...), Field, BaseField)),
	}
	data, err := json.Marshal(words)
	if err != nil {
		data = []byte(fmt.Sprint(words)) // fmt writes maps sorted by key as well
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:6])
}

func without(values map[string]any, names []string) map[string]any {
	out := make(map[string]any, len(values))
	for name, value := range values {
		out[name] = value
	}
	for _, name := range names {
		delete(out, name)
	}
	return out
}

// Groups are the pages and folders that have versions in more than one language: for each, its versions by language
// (content paths).
func (x *Index) Groups() []map[string]string {
	if x == nil {
		return nil
	}
	out := make([]map[string]string, 0, len(x.versions))
	for _, original := range sortedKeys(x.versions) {
		group := make(map[string]string, len(x.versions[original]))
		for lang, version := range x.versions[original] {
			group[lang] = version
		}
		out = append(out, group)
	}
	return out
}
