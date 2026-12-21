package pipeline

import (
	"context"
	"errors"
	"net/http"

	"github.com/camus-cms/camus/internal/authz"
)

// Grant opens a part of a site to whoever holds it, without signing in: a preview link of the editorial server (see
// package previewlink). The pipeline that serves it signs nobody in and asks the settings of access, as the live server
// does (Authz without roles); the grant widens and narrows that:
//
//   - what it covers (its pages, with their translations and every view of them, and all that lies in its folders) is
//     shown whatever the settings of access say, and so are the files its pages use;
//   - a page it does not cover is not shown at all: Outside answers for it (see Granted), and so it does for a file
//     that visitors who have not signed in may not see and that no page of it uses;
//   - the lists, the search and the sitemap of its pages name, besides what it covers, only pages that visitors who
//     have not signed in may see and that are live (see Authz.Shows), so that it tells nothing of what is not published
//     yet outside of it;
//   - it shows no hidden part of the site that its viewer does not see (see Viewer and Sight), even in what it covers:
//     a link would otherwise give whoever holds it, and the editor who made it, what the editor is kept out of.
type Grant interface {
	// Viewer is the person whose sight the grant shows the site in: the editor who made it. The hidden parts of the
	// site they do not see are not there for whoever holds the grant either.
	Viewer() *authz.Principal
	// Covers says whether an address lies in what the grant shows: one of its pages (the address of the page without
	// the ending of a view, that of its original for a translation), or anything in one of its folders.
	Covers(publicPath string) bool
	// Uses says whether a page the grant covers uses the file at a public path of the site.
	Uses(reqCtx *Context, publicPath string) bool
	// Live says whether a page is live: the lists of the pages it shows may name it.
	Live(ctx context.Context, resourcePath string) bool
	// Outside answers a request for what the grant does not show.
	Outside(w http.ResponseWriter, r *http.Request, publicPath string)
	// Mark marks an HTML page the grant shows (the band of a preview link).
	Mark(page []byte) []byte
}

type grantKey struct{}

// WithGrant serves a request under a grant (see Grant). Only a pipeline whose Authz asks the settings of access (no
// roles) heeds it.
func WithGrant(ctx context.Context, g Grant) context.Context {
	return context.WithValue(ctx, grantKey{}, g)
}

// GrantFrom returns the grant of a request (nil: none).
func GrantFrom(ctx context.Context) Grant {
	g, _ := ctx.Value(grantKey{}).(Grant)
	return g
}

// outsideError refuses what a grant does not show; the engine lets the grant answer it (see Grant.Outside).
type outsideError struct{ path string }

func (e *outsideError) Error() string { return "outside the grant: " + e.path }

// answeredOutside lets the grant of a request answer an error that refused what it does not show, and reports whether
// it did.
func answeredOutside(w http.ResponseWriter, r *http.Request, err error) bool {
	var outside *outsideError
	g := GrantFrom(r.Context())
	if g == nil || !errors.As(err, &outside) {
		return false
	}
	g.Outside(w, r, outside.path)
	return true
}

// covered says whether the grant covers the page at a content path: the page itself, or the original of a
// translation.
func covered(reqCtx *Context, grant Grant, contentPath string) bool {
	if grant.Covers(contentPath) {
		return true
	}
	index, err := reqCtx.Translations()
	if err != nil {
		return false
	}
	address := index.Address(contentPath)
	return address != contentPath && grant.Covers(address)
}

// ---- Phase: Granted ---------------------------------------------------------

// Granted refuses a page that the grant of the request does not cover (see Grant); without a grant it lets everything
// through. It comes after Translate, which tells a page from a file: Authz has let through the pages visitors may see,
// and those the grant covers, before it was known which address is a page.
type Granted struct{}

// Name names the phase in logs.
func (Granted) Name() string { return "granted" }

// Wrap runs the check before the phases after it.
func (g Granted) Wrap(next Handler) Handler { return pass(g.Run, next) }

// Run refuses a page outside the grant.
func (Granted) Run(reqCtx *Context) error {
	g := GrantFrom(reqCtx.R.Context())
	if g == nil || reqCtx.Kind != KindModel {
		return nil
	}
	if covered(reqCtx, g, reqCtx.ContentPath) {
		return nil
	}
	return &outsideError{path: reqCtx.ContentPath}
}
