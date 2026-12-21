package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/cachetag"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/translation"
)

// The HTML of the pages in a release (see publish/html.go). A publish renders each page of a site that a visitor who
// has not signed in may see, in its full view and with every page of its lists, as the live server would send it to
// them, and keeps the bytes in the release: the live servers deliver them, and the audit server shows what visitors got
// at a time. A page that changes with the time (the events it lists, the rights of its images, see Env.ValidUntil) is
// rendered once for each state it takes until the end of a horizon: its versions each hold from one time to the next.
//
// A page that goes off the net at a time (meta.offline_at, or that of a folder it lies in, see Env.SetOffline) has
// versions until then, and the pages that list or link it a state of their own from then on.
//
// A page is kept only where its HTML follows from the release and the time alone: rendered by the templates of the
// theme (not a redirect, a search or a handler of a program of its own), the same for every visitor (not a page for
// visitors with its form, nor a page that shows the form of a form page, see ForRequest), not with the time of day
// (Env.Now changes a page every minute: ErrChanging), and not with what a plugin answers (Env.Plugin: ErrCallsPlugins).
// The live servers render the others for each request, as before.

// ErrChanging says that a page changes too often for a release to keep its HTML: its templates show the time of day
// (Env.Now), or it takes more than maxVersions states until the end of the horizon.
var ErrChanging = errors.New("changes too often to be kept")

// errOffline says that a page is off the net at the time of a render (see Env.SetOffline): a release keeps its HTML
// until then.
var errOffline = errors.New("the page is off the net")

// maxVersions is how many states a page of a list may take until the end of the horizon.
const maxVersions = 10000

// HTMLVersion is the HTML of a page in its full view as visitors who have not signed in get it, from From until Until.
type HTMLVersion struct {
	Page  int       // the page of its lists (?page=), 1 for the page itself
	From  time.Time // in whole seconds
	Until time.Time // in whole seconds; zero: for good
	Body  []byte
}

// Holds says whether the version holds at t.
func (v *HTMLVersion) Holds(t time.Time) bool {
	return !t.Before(v.From) && (v.Until.IsZero() || t.Before(v.Until))
}

// htmlTime is how the name of a version writes its times.
const htmlTime = "20060102T150405Z"

// Name names the times of the version, as a release keeps it (see publish/html.go): from~until in UTC, as in
// 20261106T101500Z~20261124T190000Z, without until where it holds for good.
func (v *HTMLVersion) Name() string {
	name := v.From.UTC().Format(htmlTime) + "~"
	if !v.Until.IsZero() {
		name += v.Until.UTC().Format(htmlTime)
	}
	return name
}

// ParseHTMLVersionName reads the times of a version from its name (see HTMLVersion.Name).
func ParseHTMLVersionName(name string) (from, until time.Time, err error) {
	fromText, untilText, ok := strings.Cut(name, "~")
	if !ok {
		return from, until, fmt.Errorf("%q names no version", name)
	}
	if from, err = time.Parse(htmlTime, fromText); err != nil {
		return from, until, err
	}
	if untilText != "" {
		until, err = time.Parse(htmlTime, untilText)
	}
	return from, until, err
}

// KeptHTML is a version of the HTML of a page as a release keeps it (see publish.ReleaseDriver.HTML).
type KeptHTML struct {
	HTMLVersion
	Hash string // the SHA-256 of Body (hex): its blob in the release
}

// HTMLPage is the HTML of a page (see SiteHTML.Page): its versions, by the page of its lists and then by time, and what
// their renders read of the release, for the cache tags of its responses (see package cachetag).
type HTMLPage struct {
	Versions []HTMLVersion
	Reads    *cachetag.Reads
}

// SiteHTML renders the HTML of the pages of a site (see Renderer.SiteHTML).
type SiteHTML struct {
	r       *Renderer
	ctx     context.Context
	src     resource.Driver
	site    *site.Site
	visible func(publicPath, resourcePath string) bool
	offline func(publicPath string) time.Time
	index   *translation.Index
	use     func(full, version string, spec media.Spec)
	models  sync.Map // the models the renders parsed (see Env.parse)
	// covered are the pages whose renders named every variant they show to anyone (see Covered); switched: something
	// the site uses is switched off, and the live servers render its pages themselves, with what is left.
	covered  sync.Map
	switched bool
}

// SiteHTML prepares the renders of the HTML of the pages of the site in src. visible says whether a visitor who has not
// signed in may see a page (its public and its resource path), as the live server shows them pages, and offline from
// when a page is off the net (see Env.SetOffline; nil: never); use hears of every image variant the pages show (nil:
// nobody). The pages are rendered with what their site uses, a package switched off by its catalog too: the live
// servers send this HTML only while nothing of the site is switched off (see theme.Unswitched).
func (r *Renderer) SiteHTML(
	ctx context.Context, src resource.Driver, contentSite *site.Site,
	visible func(publicPath, resourcePath string) bool, offline func(publicPath string) time.Time,
	use func(full, version string, spec media.Spec),
) (*SiteHTML, error) {
	resolved, err := r.Themes.Resolve(ctx, src, contentSite)
	if err != nil {
		return nil, err
	}
	ctx = theme.Unswitched(ctx)
	index, err := r.Translations.Index(ctx, src, contentSite)
	if err != nil {
		return nil, err
	}
	return &SiteHTML{
		r: r, ctx: ctx, src: src, site: contentSite, visible: visible, offline: offline, index: index, use: use,
		switched: len(resolved.SwitchedOff) > 0,
	}, nil
}

// Covered says whether the renders of the page at resourcePath (see Page) named every image variant it shows to
// anyone at the start of the run, as Collect would render it: the full view of every page of its lists, rendered
// with no list leaving out a page the visitor may not see. Collect need not render it again. A page the visitor may
// not see, one Page does not render (a form, an account), and every page of a site with something switched off is not
// covered.
func (s *SiteHTML) Covered(resourcePath string) bool {
	covered, _ := s.covered.Load(resourcePath)
	return covered == true && !s.switched
}

// pageCover is what the renders of a page at the start of a run showed, for Covered: the pages of its lists rendered,
// how many the first one names, and whether a list left out a page.
type pageCover struct {
	rendered map[int]bool
	pages    int
	withheld bool
}

// note notes the render of the page of the lists number in env.
func (c *pageCover) note(number int, env *Env) {
	if c.rendered == nil {
		c.rendered = map[int]bool{}
	}
	c.rendered[number] = true
	if number == 1 {
		c.pages = env.LastPage()
	}
	c.withheld = c.withheld || env.viewer.withheld
}

// complete says whether the renders showed what Collect renders of the page: each page of its lists, nothing left out.
func (c *pageCover) complete() bool {
	if c.withheld || !c.rendered[1] {
		return false
	}
	for number := 2; number <= min(c.pages, maxListPages); number++ {
		if !c.rendered[number] {
			return false
		}
	}
	return true
}

// Pages walks the pages of the site that a visitor who has not signed in may see, by their resource paths, until page
// says to stop or the context ends.
func (s *SiteHTML) Pages(page func(resourcePath string) bool) error {
	walker, err := s.r.NewEnv(s.ctx, s.src, s.site)
	if err != nil {
		return err
	}
	err = walker.walkPages(s.site.Root, func(pageModel *model.Model) bool {
		if s.ctx.Err() != nil {
			return false
		}
		publicPath, ok := s.site.PublicPath(pageModel.Path)
		if !ok || !s.visible(publicPath, pageModel.Path) {
			return true
		}
		return page(pageModel.Path)
	})
	if err == nil {
		err = s.ctx.Err()
	}
	return err
}

// Page renders the page at resourcePath in each state it takes from from until until, every page of its lists: nil
// where a release does not keep it (see the top of this file), ErrChanging where it changes too often,
// ErrCallsPlugins where it shows what a plugin answers.
func (s *SiteHTML) Page(resourcePath string, from, until time.Time) (*HTMLPage, error) {
	page := &HTMLPage{Reads: &cachetag.Reads{}}
	src := s.src
	if recordable, ok := src.(cachetag.Recordable); ok {
		src = recordable.Recording(page.Reads)
	}
	loaded, err := src.Get(s.ctx, resourcePath)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	pageModel, err := model.Parse(loaded.Path, loaded.Data)
	if err != nil || pageModel.Type == TypeAccount || pageModel.Type == TypeSubscribe || pageModel.Type == TypeForm {
		return nil, nil //nolint:nilerr // the live server answers with the error, or with the form of the page
	}
	publicPath, ok := s.site.PublicPath(resourcePath)
	if !ok {
		return nil, nil
	}
	from = from.Truncate(time.Second)
	cover := &pageCover{}
	defer func() {
		if cover.complete() {
			s.covered.Store(resourcePath, true)
		}
	}()
	last := 1
	for number := 1; number <= min(last, maxListPages); number++ {
		versions, lastOf, err := s.timeline(src, pageModel, publicPath, number, from, until, cover)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", resourcePath, err)
		}
		if versions == nil && number == 1 {
			return nil, nil
		}
		page.Versions = append(page.Versions, versions...)
		last = max(last, lastOf)
	}
	return page, nil
}

// timeline renders a page of the lists of the page from from until until, once for each state it takes: its versions,
// and the last page of its lists in any of them. A page beyond the last one of the lists has no version while it is
// (the live server sends a visitor to the last one, see pipeline.Render). No versions of the first page: the page is
// not kept. cover hears of the render of the first state.
//
// Each state is rendered at the moment it begins; its version begins at the whole second before, as a version names
// whole seconds: better a second too early than too late, as the cache of the live servers does (see Env.ValidUntil).
func (s *SiteHTML) timeline(
	src resource.Driver, pageModel *model.Model, publicPath string, number int, from, until time.Time,
	cover *pageCover,
) ([]HTMLVersion, int, error) {
	var versions []HTMLVersion
	last := 1
	for at, renders := from, 0; at.Before(until); renders++ {
		if renders == maxVersions {
			return nil, 0, fmt.Errorf("%w: more than %d states until %s", ErrChanging, maxVersions,
				until.UTC().Format(time.RFC3339))
		}
		if renders > 0 {
			cover = nil
		}
		out, env, err := s.render(src, pageModel, publicPath, number, at, cover)
		if errors.Is(err, errOffline) {
			break // the page is off the net from here on: its versions end
		}
		if err != nil || out == nil {
			return nil, 0, err
		}
		next := nextState(env.ValidUntil(), at)
		last = max(last, env.LastPage())
		if number <= env.LastPage() {
			versions = addVersion(versions, HTMLVersion{
				Page: number, From: at.Truncate(time.Second), Until: next.Truncate(time.Second), Body: out.Body,
			})
		}
		if next.IsZero() {
			break
		}
		at = next
	}
	return slices.DeleteFunc(versions, func(v HTMLVersion) bool { return !v.Until.IsZero() && !v.Until.After(v.From) }),
		last, nil
}

// addVersion adds a version to those before it: the last one goes on where it shows the same, and gives way where it
// began in the same second.
func addVersion(versions []HTMLVersion, version HTMLVersion) []HTMLVersion {
	last := len(versions) - 1
	switch {
	case last >= 0 && versions[last].Until.Equal(version.From) && bytes.Equal(versions[last].Body, version.Body):
		versions[last].Until = version.Until
	case last >= 0 && versions[last].From.Equal(version.From):
		versions[last] = version
		if last > 0 && versions[last-1].Until.Equal(version.From) && bytes.Equal(versions[last-1].Body, version.Body) {
			versions[last-1].Until = version.Until
			versions = versions[:last]
		}
	default:
		versions = append(versions, version)
	}
	return versions
}

// nextState is the moment from which a render at at may show something else, as its validUntil says (zero: it shows
// the same for good). A state that holds up to and including a moment (an event runs to its end) changes right after
// it, where validUntil is at itself.
func nextState(validUntil, at time.Time) time.Time {
	if !validUntil.IsZero() && !validUntil.After(at) {
		return at.Add(time.Nanosecond)
	}
	return validUntil
}

// render renders the full view of a page of the lists of the page at the time, as the live server renders it for a
// visitor who has not signed in; nil where a release does not keep it. cover hears of the render (nil: nobody).
func (s *SiteHTML) render(
	src resource.Driver, pageModel *model.Model, publicPath string, number int, at time.Time, cover *pageCover,
) (*Output, *Env, error) {
	env, err := s.r.NewEnv(s.ctx, src, s.site)
	if err != nil {
		return nil, nil, err
	}
	env.SetTranslations(s.index)
	shown := env.SetPage(pageModel)
	env.SetRequest(at, publicPath, number)
	env.SetSearch(SearchRequest{Source: src}) // the form of the search, never what it finds
	env.SetViewer(s.visible, nil)
	env.SetOffline(s.offline)
	env.SetHost("") // on the hosts of its language, as the live server shows it
	env.renderForRelease()
	if !env.online(shown) {
		return nil, nil, errOffline
	}
	env.useVariant = s.use
	env.models = &s.models
	h := s.r.Lookup(env, "full", shown)
	if _, ok := h.(TemplateHandler); !ok {
		return nil, nil, nil
	}
	out, err := h.Handle(env, "full", shown)
	if cover != nil {
		cover.note(number, env) // what it named counts, kept or not, as in Collect
	}
	if err != nil {
		return nil, nil, nil //nolint:nilerr // the live server answers with the same error
	}
	if env.showsClock() {
		return nil, nil, fmt.Errorf("%w: its templates show the time of day (Env.Now)", ErrChanging)
	}
	if env.CallsPlugins() {
		return nil, nil, ErrCallsPlugins
	}
	if _, alone := env.ForRequest(); alone || env.Private() || out.Status != http.StatusOK ||
		!strings.HasPrefix(out.ContentType, "text/html") || len(out.Headers) > 0 {
		return nil, nil, nil
	}
	return out, env, nil
}
