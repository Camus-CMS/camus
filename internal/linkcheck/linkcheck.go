// Package linkcheck protects against broken internal links (ref:/…, references into the library: lib:/…, and links to
// anchors: #name, ref:/…#name):
//   - Check:  checks a complete content state (the publish gate)
//   - Guard:  driver wrapper for the editorial side; refuses to delete
//     referenced models and to save invalid models (or invalid metadata of files and folders)
//
// In addition the renderer simply leaves out missing targets (see render.Env).
package linkcheck

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/translation"
)

// Broken is a reference to something that does not exist: the model it is in and the reference.
type Broken struct {
	From string `json:"from"`
	Ref  string `json:"ref"`
}

// Invalid is a model that cannot be read, with the reason.
type Invalid struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

// Report is the result of a link check.
type Report struct {
	Checked int       `json:"checked"`
	Broken  []Broken  `json:"broken,omitempty"`
	Invalid []Invalid `json:"invalid,omitempty"`
	// Translations are the links between language versions that cannot be used (see translation.Builder.Index): a
	// page that names a page in its own language as its original, say, or two translations of one page into the same
	// language.
	Translations []translation.Problem `json:"translations,omitempty"`
}

// OK reports whether nothing is broken or invalid.
func (r *Report) OK() bool {
	return len(r.Broken) == 0 && len(r.Invalid) == 0 && len(r.Translations) == 0
}

func (r *Report) String() string {
	out := fmt.Sprintf(
		"%d broken link(s), %d invalid model(s) in %d model(s)",
		len(r.Broken),
		len(r.Invalid),
		r.Checked,
	)
	if len(r.Translations) > 0 {
		out += fmt.Sprintf(", %d translation problem(s)", len(r.Translations))
	}
	return out
}

// Index remembers only the path of each file and, for models, the references, never
// the contents. Memory use therefore grows with the number of files,
// not with their size (images, PDFs etc. are not read).
type Index struct {
	sites      *site.Registry
	paths      map[string]struct{}
	refs       map[string][]string        // model path → references
	libRefs    map[string][]string        // model path → references into the library
	anchors    map[string]map[string]bool // model path → the anchors in its running text
	anchorRefs map[string][]anchorRef     // model path → its links to anchors
	invalid    []Invalid
	models     int
	// the links between the language versions of each site with more than one language, and what the translation_of
	// of a model names (which may be a folder without an index page)
	translations    map[*site.Site]*translation.Builder
	translationRefs map[string]string
}

// NewIndex creates an empty index for the sites.
func NewIndex(sites *site.Registry) *Index {
	return &Index{
		sites:      sites,
		paths:      map[string]struct{}{},
		refs:       map[string][]string{},
		libRefs:    map[string][]string{},
		anchors:    map[string]map[string]bool{},
		anchorRefs: map[string][]anchorRef{},

		translations:    map[*site.Site]*translation.Builder{},
		translationRefs: map[string]string{},
	}
}

func hiddenDot(resourcePath string) bool {
	for _, segment := range strings.Split(resourcePath, "/") {
		if strings.HasPrefix(segment, ".") {
			return true
		}
	}
	return false
}

// WantsContent says whether Add needs the content (only models, and the metadata of files and folders, inside a site
// or the library);
// for every other file Add(p, nil) is enough, the file does not have to be read.
func (ix *Index) WantsContent(resourcePath string) bool {
	return !hiddenDot(resourcePath) && (model.IsModelFile(resourcePath) || model.IsMetaFile(resourcePath)) &&
		ix.sites.ForResource(resourcePath) != nil
}

// Add takes a file into the index: its path and, for a model, the references and anchors in data.
func (ix *Index) Add(resourcePath string, data []byte) {
	if hiddenDot(resourcePath) {
		return
	}
	ix.paths[resourcePath] = struct{}{}
	wanted := data != nil && ix.WantsContent(resourcePath)
	if contentSite := ix.sites.ForResource(resourcePath); contentSite.Multilingual() {
		if ix.translations[contentSite] == nil {
			ix.translations[contentSite] = translation.NewBuilder(contentSite)
		}
		if wanted {
			ix.translations[contentSite].Add(resourcePath, data)
		} else {
			ix.translations[contentSite].Add(resourcePath, nil)
		}
	}
	if !wanted {
		return
	}
	var refs, libRefs []string
	var original any
	if model.IsMetaFile(resourcePath) {
		values, err := model.ParseMeta(resourcePath, data)
		if err != nil {
			ix.invalid = append(ix.invalid, Invalid{Path: resourcePath, Error: err.Error()})
			return
		}
		refs, libRefs, original = model.MetaRefs(values), model.MetaLibRefs(values), values[translation.Field]
	} else {
		pageModel, err := model.Parse(resourcePath, data)
		if err != nil {
			ix.invalid = append(ix.invalid, Invalid{Path: resourcePath, Error: err.Error()})
			return
		}
		refs, libRefs, original = pageModel.Refs(), pageModel.LibRefs(), pageModel.Meta[translation.Field]
		ix.addAnchors(resourcePath, pageModel)
	}
	if text, ok := original.(string); ok {
		if ref, ok := model.ParseRef(text); ok {
			ix.translationRefs[resourcePath] = ref
		}
	}
	ix.models++
	if len(refs) > 0 {
		ix.refs[resourcePath] = refs
	}
	if len(libRefs) > 0 {
		ix.libRefs[resourcePath] = libRefs
	}
}

// An anchor reference is a link to an anchor: Path is the content path of the page, "" for the page itself.
type anchorRef struct{ Path, Name string }

// A value that is a reference to an anchor of a page ("ref:/page#name", a link field).
var refWithAnchor = regexp.MustCompile(`^ref:(/[A-Za-z0-9_\-./~%]*)#([A-Za-z0-9_-]+)$`)

// addAnchors remembers the anchors of the running text of a model and its links to anchors, by the rules the page is
// shown by (the template functions blocks and inline): "{#name}" at the end of a block, and links to "#name" and
// "ref:/page#name".
func (ix *Index) addAnchors(resourcePath string, pageModel *model.Model) {
	var refs []anchorRef
	model.WalkStrings(pageModel.Fields, func(text string) {
		if m := refWithAnchor.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
			refs = append(refs, anchorRef{Path: m[1], Name: m[2]})
			return
		}
		for _, name := range theme.Anchors(text) {
			if ix.anchors[resourcePath] == nil {
				ix.anchors[resourcePath] = map[string]bool{}
			}
			ix.anchors[resourcePath][name] = true
		}
		for _, target := range theme.LinkTargets(text) {
			if name, ok := strings.CutPrefix(target, "#"); ok {
				refs = append(refs, anchorRef{Name: name})
			} else if m := refWithAnchor.FindStringSubmatch(target); m != nil {
				refs = append(refs, anchorRef{Path: m[1], Name: m[2]})
			}
		}
	})
	if len(refs) > 0 {
		ix.anchorRefs[resourcePath] = refs
	}
}

// target resolves a reference: first as a model ("/news/a" → news/a.yaml or
// news/a/index.yaml), otherwise as a file in the site root ("/media/logo.png").
func (ix *Index) target(contentSite *site.Site, ref string) (string, bool) {
	for _, cand := range contentSite.Candidates(ref) {
		if _, ok := ix.paths[cand]; ok {
			return cand, true
		}
	}
	if cp, err := resource.Clean(ref); err == nil && path.Ext(cp) != "" && !model.IsModelFile(cp) {
		file := path.Join(contentSite.Root, cp)
		if _, ok := ix.paths[file]; ok {
			return file, true
		}
	}
	return "", false
}

// Report checks all collected references against the collected paths, and the links to anchors against the anchors of
// their pages (a link to an anchor of a page that is missing counts once, as the reference to the page).
func (ix *Index) Report() *Report {
	rep := &Report{Checked: ix.models + len(ix.invalid), Invalid: ix.invalid}
	folders := ix.folders()
	for from, refs := range ix.refs {
		contentSite := ix.sites.ForResource(from)
		for _, ref := range refs {
			if _, ok := ix.target(contentSite, ref); ok {
				continue
			}
			// the original of a translated folder may be a folder without an index page
			if ref == ix.translationRefs[from] && folders[path.Join(contentSite.Root, ref)] {
				continue
			}
			rep.Broken = append(rep.Broken, Broken{From: from, Ref: ref})
		}
	}
	for _, builder := range ix.translations {
		for _, problem := range builder.Index().Problems() {
			if !problem.Missing { // a broken reference above
				rep.Translations = append(rep.Translations, problem)
			}
		}
	}
	sort.Slice(rep.Translations, func(i, j int) bool { return rep.Translations[i].Path < rep.Translations[j].Path })
	for from, refs := range ix.libRefs {
		for _, ref := range refs {
			if _, ok := ix.target(ix.sites.Library(), ref); !ok {
				rep.Broken = append(rep.Broken, Broken{From: from, Ref: model.LibPrefix + ref})
			}
		}
	}
	for from, ars := range ix.anchorRefs {
		contentSite := ix.sites.ForResource(from)
		for _, ar := range ars {
			target := from
			if ar.Path != "" {
				t, ok := ix.target(contentSite, ar.Path)
				if !ok {
					continue
				}
				target = t
			}
			if !ix.anchors[target][ar.Name] {
				rep.Broken = append(rep.Broken, Broken{From: from, Ref: ar.Path + "#" + ar.Name})
			}
		}
	}
	sort.Slice(rep.Broken, func(i, j int) bool {
		if rep.Broken[i].From != rep.Broken[j].From {
			return rep.Broken[i].From < rep.Broken[j].From
		}
		return rep.Broken[i].Ref < rep.Broken[j].Ref
	})
	sort.Slice(rep.Invalid, func(i, j int) bool { return rep.Invalid[i].Path < rep.Invalid[j].Path })
	return rep
}

// Link is a reference that leads to something in its site: the model (or metadata) it is in, the reference as written
// ("/news/a", "/media/logo.png") and the resource path of what it leads to.
type Link struct {
	From string `json:"from"`
	Ref  string `json:"ref"`
	To   string `json:"to"`
}

// Links are the references in the models and metadata of a site that lead to something in it, sorted by From and Ref;
// references into the library and those that lead nowhere (see Report) are not among them.
func (ix *Index) Links(contentSite *site.Site) []Link {
	out := []Link{}
	for from, refs := range ix.refs {
		if ix.sites.ForResource(from) != contentSite {
			continue
		}
		for _, ref := range refs {
			if to, ok := ix.target(contentSite, ref); ok && to != from {
				out = append(out, Link{From: from, Ref: ref, To: to})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		return out[i].Ref < out[j].Ref
	})
	return out
}

// folders are the folders that hold a file.
func (ix *Index) folders() map[string]bool {
	out := map[string]bool{}
	for resourcePath := range ix.paths {
		for dir := path.Dir(resourcePath); dir != "/" && !out[dir]; dir = path.Dir(dir) {
			out[dir] = true
		}
	}
	return out
}

// Backlinks maps the resource path of a target to the resource paths of the models that refer to it (references into
// the library included, from every site).
func (ix *Index) Backlinks() map[string][]string {
	out := map[string][]string{}
	add := func(contentSite *site.Site, from string, refs []string) {
		for _, ref := range refs {
			if t, ok := ix.target(contentSite, ref); ok && t != from {
				out[t] = append(out[t], from)
			}
		}
	}
	for from, refs := range ix.refs {
		add(ix.sites.ForResource(from), from, refs)
	}
	for from, refs := range ix.libRefs {
		add(ix.sites.Library(), from, refs)
	}
	return out
}

// BuildIndex walks the site roots and the library and reads models (and metadata) only.
func BuildIndex(ctx context.Context, driver resource.Driver, sites *site.Registry) (*Index, error) {
	linkIndex := NewIndex(sites)
	for _, contentSite := range append(append([]*site.Site{}, sites.Sites()...), sites.Library()) {
		err := resource.WalkFiles(ctx, driver, contentSite.Root, func(resourcePath string) error {
			if !linkIndex.WantsContent(resourcePath) {
				linkIndex.Add(resourcePath, nil)
				return nil
			}
			loaded, err := driver.Get(ctx, resourcePath)
			if err != nil {
				return err
			}
			linkIndex.Add(resourcePath, loaded.Data)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return linkIndex, nil
}

// Check examines all models for parse errors and broken references.
func Check(ctx context.Context, driver resource.Driver, sites *site.Registry) (*Report, error) {
	linkIndex, err := BuildIndex(ctx, driver, sites)
	if err != nil {
		return nil, err
	}
	return linkIndex.Report(), nil
}

// Backlinks siehe Index.Backlinks.
func Backlinks(ctx context.Context, driver resource.Driver, sites *site.Registry) (map[string][]string, error) {
	linkIndex, err := BuildIndex(ctx, driver, sites)
	if err != nil {
		return nil, err
	}
	return linkIndex.Backlinks(), nil
}

// Errors of the Guard.
var (
	ErrReferenced   = errors.New("resource is still referenced")
	ErrInvalidModel = errors.New("invalid model")
)

// ReferencedError refuses to delete Path, which the models From still refer to (it wraps ErrReferenced).
type ReferencedError struct {
	Path string
	From []string
}

func (e *ReferencedError) Error() string {
	return fmt.Sprintf("%s is still referenced by %d model(s)", e.Path, len(e.From))
}
func (e *ReferencedError) Unwrap() error { return ErrReferenced }

// Guard wraps the writable editorial store: it refuses invalid models and site definitions, and the deletion of what is
// referenced.
type Guard struct {
	RW    resource.ReadWriter
	Sites site.Provider
}

// ContentHash returns the SHA-256 of a file where the store knows it (see resource.ContentHasher).
func (g *Guard) ContentHash(ctx context.Context, resourcePath string) (string, bool, error) {
	if hasher, ok := g.RW.(resource.ContentHasher); ok {
		return hasher.ContentHash(ctx, resourcePath)
	}
	return "", false, nil
}

// Get reads a file from the store.
func (g *Guard) Get(ctx context.Context, resourcePath string) (*resource.Resource, error) {
	return g.RW.Get(ctx, resourcePath)
}

// Exists reports whether the file exists in the store.
func (g *Guard) Exists(ctx context.Context, resourcePath string) (bool, error) {
	return g.RW.Exists(ctx, resourcePath)
}

// List lists a directory of the store.
func (g *Guard) List(ctx context.Context, d string) ([]resource.Entry, error) {
	return g.RW.List(ctx, d)
}

// Open opens a file of the store for reading.
func (g *Guard) Open(ctx context.Context, resourcePath string) (*resource.File, error) {
	return resource.Open(ctx, g.RW, resourcePath)
}

// Stat returns size and time of a file of the store.
func (g *Guard) Stat(ctx context.Context, resourcePath string) (*resource.Stat, error) {
	return resource.StatOf(ctx, g.RW, resourcePath)
}

// Put writes a file, unless it is a model or site definition that cannot be read (ErrInvalidModel).
func (g *Guard) Put(ctx context.Context, resourcePath string, data []byte) error {
	if cp, err := resource.Clean(resourcePath); err == nil && site.NameOf(cp) != "" {
		if _, err := site.ParseDefinition(data); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrInvalidModel, cp, err)
		}
	} else if err == nil && g.Sites.Registry().ForResource(cp) != nil {
		switch {
		case model.IsModelFile(cp):
			if _, err := model.Parse(cp, data); err != nil {
				return fmt.Errorf("%w: %w", ErrInvalidModel, err)
			}
		case model.IsMetaFile(cp):
			if _, err := model.ParseMeta(cp, data); err != nil {
				return fmt.Errorf("%w: %w", ErrInvalidModel, err)
			}
		}
	}
	return g.RW.Put(ctx, resourcePath, data)
}

// PutStream writes a large file as a stream. What the guard checks (models, metadata, site definitions) is small and
// goes through Put.
func (g *Guard) PutStream(ctx context.Context, resourcePath string, content io.Reader, sum string) error {
	if cp, err := resource.Clean(resourcePath); err == nil &&
		(site.NameOf(cp) != "" || model.IsModelFile(cp) || model.IsMetaFile(cp)) {
		data, err := io.ReadAll(content)
		if err != nil {
			return err
		}
		return g.Put(ctx, resourcePath, data)
	}
	return resource.PutStream(ctx, g.RW, resourcePath, content, sum)
}

// Delete deletes a file, unless models still refer to it (ReferencedError).
func (g *Guard) Delete(ctx context.Context, resourcePath string) error {
	cp, err := resource.Clean(resourcePath)
	if err != nil {
		return err
	}
	// Models and media (all files of a site) can be referenced and are therefore protected.
	if sites := g.Sites.Registry(); sites.ForResource(cp) != nil {
		bl, err := Backlinks(ctx, g.RW, sites)
		if err != nil {
			return err
		}
		if from := bl[cp]; len(from) > 0 {
			sort.Strings(from)
			return &ReferencedError{Path: cp, From: from}
		}
	}
	return g.RW.Delete(ctx, cp)
}
