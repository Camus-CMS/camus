package publish

import (
	"context"
	"errors"
	"fmt"
	"path"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/search"
	"github.com/camus-cms/camus/internal/site"
)

// What the search knows of the pages of a release (see package search). A publish reads it before the release is
// written, as it makes the image variants (see prepare.go), and keeps it in a tree of its own (Release.Search): per
// site a blob of its documents (search.Encode), at /<site>. A live server builds the index of a site from it, so that a
// search finds what the release holds, no more and no less. A site whose pages, theme and library are those of the
// release before keeps its blob from there, if the same version of Camus read it (Release.SearchVersion); the others
// are read again, but for the text of the files that are the same as before, which the release before hands on (see
// KnownFiles). The release keeps only the documents the search of a site shows, and its search pages (where the theme
// sends a search, see search.Index.Page).
//
// RebuildSearch reads every site again without a change: for the active release made before there was a search, or by
// another version of Camus, or when the search seems wrong.

// ErrNoSearch says the publisher reads no search (Publisher.Search is nil).
var ErrNoSearch = errors.New("this server makes no search")

// The states of the search of the live release (see LiveSearch).
const (
	SearchCurrent  = "current"  // read by this version of Camus
	SearchOutdated = "outdated" // read by another version: the next publish reads every site again
	SearchMissing  = "missing"  // none: the release was made before there was a search, or without one
)

// SearchPages reads what the search knows of the pages of a site (see render.Renderer.Documents).
type SearchPages interface {
	Documents(ctx context.Context, src resource.Driver, contentSite *site.Site) ([]search.Document, error)
	// DocumentsVersion names how Documents reads a page: the version of Camus. Where the documents of the release
	// before were read by another, every site is read again (a new version may read a page differently).
	DocumentsVersion() string
}

// KnownFiles is a SearchPages that takes over the text of the files it read for the release before (see
// search.Document.Hash), so that it reads only those that changed.
type KnownFiles interface {
	KnowFiles(docs []search.Document)
}

// searchPath is where the tree of the search keeps the documents of a site.
func searchPath(siteName string) string { return path.Join("/", siteName) }

// makeSearch makes the tree of the search of the release and sets its Search, building on base (nil: on nothing);
// progress hears how many pages were read. Without Search the release has none.
func (p *Publisher) makeSearch(ctx context.Context, release, base *Release, progress func(Progress)) error {
	if p.Search == nil {
		return nil
	}
	version := p.Search.DocumentsVersion()
	cache := NewTreeCache(0)
	candidate := newReleaseDriver(p.Store, release, cache)
	sites, err := site.Load(ctx, candidate, false)
	if err != nil {
		return err
	}
	var before *ReleaseDriver // the search of base, where it can be taken over
	affected := func(*site.Site) bool { return true }
	if base != nil && base.Search != "" && base.SearchVersion == version {
		if affected, err = p.affectedSites(ctx, newReleaseDriver(p.Store, base, cache), candidate, sites); err != nil {
			return err
		}
		before = &ReleaseDriver{store: p.Store, cache: cache, root: base.Search}
	}
	files := map[string]string{}
	read := 0
	for _, contentSite := range sites.Sites() {
		at := searchPath(contentSite.Name)
		if before != nil && !affected(contentSite) {
			if entry, err := before.file(ctx, at); err == nil {
				files[at] = entry.Hash
				continue
			}
		}
		if before != nil {
			p.knowFiles(ctx, before, at)
		}
		docs, err := p.Search.Documents(ctx, candidate, contentSite)
		if err != nil {
			return fmt.Errorf("site %s: %w", contentSite.Name, err)
		}
		read += len(docs)
		progress(Progress{Phase: PhaseSearch, Done: read})
		listed := docs[:0]
		for _, doc := range docs {
			if !doc.Unlisted || doc.Type == search.TypeSearch {
				listed = append(listed, doc)
			}
		}
		data, err := search.Encode(listed)
		if err != nil {
			return err
		}
		if files[at], err = p.Store.PutBlob(ctx, data); err != nil {
			return err
		}
	}
	root, err := p.writeTree(ctx, files, nil)
	if err != nil {
		return err
	}
	release.Search, release.SearchVersion = root, version
	return nil
}

// knowFiles hands the text of the files of a site that the release before read to the search (see KnownFiles).
func (p *Publisher) knowFiles(ctx context.Context, before *ReleaseDriver, at string) {
	known, ok := p.Search.(KnownFiles)
	if !ok {
		return
	}
	loaded, err := before.Get(ctx, at)
	if err != nil {
		return
	}
	if docs, err := search.Decode(loaded.Data); err == nil {
		known.KnowFiles(docs)
	}
}

// RebuildSearch reads what the search knows of the pages of every site again, for the content the next publish builds
// on (see head): a release of that content, built on it, whose preparation reads every site (KindSearch) and which
// goes live once prepared. It needs no approval, since what goes live is live already, or on its way. Without a
// release to build on: ErrNoBaseRelease.
func (p *Publisher) RebuildSearch(ctx context.Context, author, message string) (*Release, error) {
	if p.Search == nil {
		return nil, ErrNoSearch
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	base, err := p.head(ctx)
	if err != nil {
		return nil, err
	}
	if base == nil {
		return nil, ErrNoBaseRelease
	}
	release := newRelease(Options{Author: author, Message: message}, base.Root, base.Files, nil, base)
	preparation := &Preparation{
		Kind: KindSearch, Release: *release, Activate: true,
		Activation: Activation{By: author, Reason: "search read again: " + message},
	}
	return release, p.enqueue(ctx, preparation)
}

// LiveSearch returns the live release and the state of its search (see SearchCurrent and the others); nil while
// nothing is live.
func (p *Publisher) LiveSearch(ctx context.Context) (*Release, string, error) {
	activeID, err := p.activeID(ctx)
	if err != nil || activeID == "" {
		return nil, "", err
	}
	release, err := p.Store.GetRelease(ctx, activeID)
	if err != nil {
		return nil, "", err
	}
	switch {
	case release.Search == "":
		return release, SearchMissing, nil
	case p.Search != nil && release.SearchVersion != p.Search.DocumentsVersion():
		return release, SearchOutdated, nil
	}
	return release, SearchCurrent, nil
}
