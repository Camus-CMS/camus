package pipeline

import (
	"maps"
	"path"
	"strings"

	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/model"
)

// CacheTags names in a header what a response shows, for a CDN that empties its cache by tag (see package cachetag
// and config.CacheTags): a page, a file the site makes, its not-found page and a theme file by what its render read,
// a media file by itself and its metadata. A nil *CacheTags names nothing.
type CacheTags struct {
	Header    string // Cache-Tag, Surrogate-Key, …
	Separator string // "," or " "
	Max       int    // tags per response at most
}

// record lets the render of reqCtx note what it reads, where its source is a release; restore puts the source back.
func (t *CacheTags) record(reqCtx *Context) (reads *cachetag.Reads, restore func()) {
	source := reqCtx.Source
	recordable, ok := source.(cachetag.Recordable)
	if t == nil || !ok || reqCtx.Site == nil {
		return nil, func() {}
	}
	reads = &cachetag.Reads{}
	reqCtx.Source = recordable.Recording(reads)
	return reads, func() { reqCtx.Source = source }
}

// tag names in the output of reqCtx what its render read; a not-found page also the files that would answer the
// address: a page, or a file.
func (t *CacheTags) tag(reqCtx *Context, reads *cachetag.Reads) {
	if t == nil || reads == nil || reqCtx.Out == nil {
		return
	}
	if reqCtx.Kind == KindNotFound {
		if reqCtx.ContentPath != "" {
			for _, candidate := range reqCtx.Site.Candidates(reqCtx.ContentPath) {
				reads.File(candidate)
			}
		}
		reads.File(path.Join(reqCtx.Site.Root, reqCtx.Path))
	}
	tags := reads.Tags(reqCtx.Site.Name, t.Max)
	if reqCtx.Kind == KindQuery { // it looks at every page of the site, which it read before (see render.Query)
		tags = []string{cachetag.Site(reqCtx.Site.Name), cachetag.Every(reqCtx.Site.Name)}
	}
	out := *reqCtx.Out
	out.Headers = maps.Clone(out.Headers)
	if out.Headers == nil {
		out.Headers = map[string]string{}
	}
	out.Headers[t.Header] = strings.Join(tags, t.Separator)
	reqCtx.Out = &out
}

// media names a media file of reqCtx in its response: by itself and its metadata (its rights, its focal point).
func (t *CacheTags) media(reqCtx *Context) {
	if t == nil || reqCtx.Site == nil {
		return
	}
	reqCtx.W.Header().Set(t.Header, strings.Join([]string{
		cachetag.Site(reqCtx.Site.Name), cachetag.File(reqCtx.ResourcePath),
		cachetag.File(model.MetaFileOf(reqCtx.ResourcePath)),
	}, t.Separator))
}
