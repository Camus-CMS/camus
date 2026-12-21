package render

import (
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// The lists of other pages a render shows (Children, Articles, ChildrenOfType, Events, and with them the overviews,
// their feeds and calendars) leave out the pages the one who asks may not see: a protected page names neither its
// title nor its teaser to whom may not open it (see package access). A page in a list that a visitor who has not
// signed in may not see makes the output that of the one who asks (Private). What a template names on purpose (the
// navigation, a reference, the page above) stays: an editor chose to point at it, and a visitor who may not open it is
// sent to the login.

// viewerState is whom a render is for, shared with the embedded views.
type viewerState struct {
	shows     func(publicPath, resourcePath string) bool // the one who asks; nil: every page
	anonymous func(publicPath, resourcePath string) bool // a visitor who has not signed in; nil: the same
	personal  bool                                       // a list showed a page anonymous may not see
	withheld  bool                                       // a list left out a page the one who asks may not see
	offline   func(publicPath string) time.Time          // see SetOffline
	unseen    func(resourcePath string) bool             // see SetUnseen
}

// SetViewer says whom the render is for: shows says whether they may see a page (its public and its resource path),
// anonymous whether a visitor who has not signed in may (nil: the one who asks has not). Without it a render lists
// every page (Collect, Documents).
func (e *Env) SetViewer(shows, anonymous func(publicPath, resourcePath string) bool) {
	e.viewer.shows, e.viewer.anonymous = shows, anonymous
}

// SetOffline lets the render take the pages off the net whose time for it has come, as the live server does: at says
// from when the page or file at an address is off the net (meta.offline_at, see model.OfflineField, or that of a folder
// it lies in, or of the site; zero: never). Its lists leave the pages out, a link to one keeps only its text (URL gives
// none), and an embedded view of one is empty (Render), as for a page that is not there; a file of such a folder is
// gone as well, as one whose rights expired (see mediaRef): an image of it shows nothing, a link to it keeps only its
// text (MediaURL gives none). Until then the output is valid only up to that time (ValidUntil), so that a cached page
// loses them in time. Without it (nil: the editorial server) every page and file is there.
func (e *Env) SetOffline(at func(publicPath string) time.Time) { e.viewer.offline = at }

// SetUnseen says which pages and files are not there for the one who asks: on the editorial server, those in a hidden
// part of the site they do not see (see site.Registry.Unseen). Unlike a page they may not open (see SetViewer), such a
// page is named nowhere, neither in a list nor by a reference, the navigation or as the page above, and a file of it
// shows nothing: as if it were not there. nil: every page and file is there.
func (e *Env) SetUnseen(unseen func(resourcePath string) bool) { e.viewer.unseen = unseen }

// unseen says whether a page or a file is not there for the one who asks (see SetUnseen).
func (e *Env) unseen(resourcePath string) bool {
	return e.viewer.unseen != nil && e.viewer.unseen(resourcePath)
}

// online says whether a page is on the net at the time of the render (see SetOffline).
func (e *Env) online(pageModel *model.Model) bool {
	if e.viewer.offline == nil || pageModel == nil {
		return true
	}
	publicPath, ok := e.Site.PublicPath(pageModel.Path)
	if !ok {
		return true
	}
	return e.onlineAt(publicPath)
}

// onlineAt says whether the page or file at an address of the site is on the net at the time of the render (see
// SetOffline); until its time comes, the output is valid only up to it.
func (e *Env) onlineAt(address string) bool {
	if e.viewer.offline == nil {
		return true
	}
	at := e.viewer.offline(address)
	if at.IsZero() {
		return true
	}
	if !e.clock().Before(at) {
		return false
	}
	e.bound(at)
	return true
}

// Record says whether a page lies in a folder whose name starts with "_" (as "/_venues/hall", see model.IsRecord):
// it is data for the pages that name it in a reference (a venue, a person), never delivered itself (the request
// blocker answers 404 for such a path), so it has no address (URL gives none) and is shown to whoever sees the page
// that names it.
func (e *Env) Record(target any) bool {
	pageModel, err := e.resolve(target)
	if err != nil || pageModel == nil {
		return false
	}
	rel, ok := e.Site.Rel(pageModel.Path)
	return ok && model.IsRecord(rel)
}

// inList is a page as a list shows it (see shown), and whether it does: the one the render is for may see it (listed),
// and it is on the net (online).
func (e *Env) inList(pageModel *model.Model) (*model.Model, bool) {
	if !e.listed(pageModel) {
		return nil, false
	}
	shown := e.shown(pageModel)
	return shown, e.online(shown)
}

// listed says whether a list shows the page: whether the one the render is for may see it. A page in a hidden folder
// (Record) is shown wherever a page names it: it has no address of its own to protect.
func (e *Env) listed(pageModel *model.Model) bool {
	viewer := e.viewer
	if e.unseen(pageModel.Path) {
		return false
	}
	if viewer.shows == nil || e.Record(pageModel) {
		return true
	}
	publicPath, ok := e.Site.PublicPath(pageModel.Path)
	if !ok || !viewer.shows(publicPath, pageModel.Path) {
		viewer.withheld = true // a render without a viewer (Collect) lists it
		return false
	}
	if !viewer.personal && viewer.anonymous != nil && !viewer.anonymous(publicPath, pageModel.Path) {
		viewer.personal = true
	}
	return true
}
