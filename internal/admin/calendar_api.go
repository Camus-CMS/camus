package admin

// The calendar of what happens on the live sites at a time: the requests that go live at a time (scheduled, or waiting
// for an approval with a time) and the pages, folders and sites that go off the net at a time (meta.offline_at, see
// access.Index.Times). The editors see in one place what the schedule and the times of the pages hold, a month at a
// time or the next things to come, instead of finding them in the requests and in the pages one by one.
//
//	GET /_camus/api/calendar?month=2026-12   what happens in that month, by the day in the time zone of its site
//	GET /_camus/api/calendar?ahead=5         the next things that happen from now on, at most 50
//	                        &site=demo       only what concerns that site

import (
	"context"
	"errors"
	"net/http"
	"path"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// The kinds of a calendar entry.
const (
	calendarLive    = "live"    // a request goes live
	calendarOffline = "offline" // a page, a folder or a site goes off the net
)

// maxCalendarAhead bounds how many of the next entries one request asks for; maxCalendarPaths how many paths of a
// request an entry names.
const (
	maxCalendarAhead = 50
	maxCalendarPaths = 10
)

// calendarEntry is one thing that happens at a time.
type calendarEntry struct {
	Kind string `json:"kind"` // calendarLive or calendarOffline
	At   string `json:"at"`   // RFC 3339
	// Day, Time and Zone: when it happens in the time zone of its site (of the first site of a request, of the
	// default site for a request about everything): 2006-01-02, 15:04 and the name of the zone.
	Day  string `json:"day"`
	Time string `json:"time"`
	Zone string `json:"zone"`
	Past bool   `json:"past,omitempty"` // its time has come
	// Sites are the sites it concerns; none for a request about the whole working tree.
	Sites []string `json:"sites"`
	// Request: what goes live (kind live).
	Request *calendarRequest `json:"request,omitempty"`
	// What, Address, File and Title: what goes off the net (kind offline): a page, a folder or the whole site, its
	// address (the path of the folder, "/" for the site), the file that sets the time, and its title. Published: the
	// time is in the live release; false for one set in the working tree that is not published yet, and so does not
	// hold.
	What      string `json:"what,omitempty"`
	Address   string `json:"address,omitempty"`
	File      string `json:"file,omitempty"`
	Title     string `json:"title,omitempty"`
	Published bool   `json:"published,omitempty"`

	at time.Time
}

// calendarRequest is a request as the calendar names it: the review page tells the rest.
type calendarRequest struct {
	ID        string   `json:"id"`
	State     string   `json:"state"` // scheduled, pending (waits for an approval), live or missed
	By        string   `json:"by"`
	Message   string   `json:"message,omitempty"`
	Paths     []string `json:"paths,omitempty"`      // the first of the paths whoever asks sees; none: everything
	MorePaths int      `json:"more_paths,omitempty"` // how many more there are
	Stale     bool     `json:"stale,omitempty"`      // it can no longer go live (see publish.ApprovalRequest.Stale)
}

func (a *API) registerCalendar(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/calendar", a.needDecider(a.calendar))
}

// errBadMonth: a month that cannot be read.
var errBadMonth = errors.New("month: write it as 2026-12")

func (a *API) calendar(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	query := r.URL.Query()
	only := query.Get("site")
	if only != "" && (a.sites().Site(only) == nil || !a.sites().Site(only).Admits(who)) {
		writeErr(w, http.StatusNotFound, errors.New("unknown site "+only))
		return
	}
	ahead := 0
	if given := query.Get("ahead"); given != "" {
		n, err := strconv.Atoi(given)
		if err != nil || n <= 0 {
			writeErr(w, http.StatusBadRequest, errors.New("ahead: a number of entries"))
			return
		}
		ahead = min(n, maxCalendarAhead)
	}
	month := query.Get("month")
	if month == "" && ahead == 0 {
		month = time.Now().In(a.defaultLocation()).Format("2006-01")
	}
	if _, err := time.Parse("2006-01", month); month != "" && err != nil {
		writeErr(w, http.StatusBadRequest, errBadMonth)
		return
	}
	now := time.Now()
	entries, err := a.calendarRequests(r.Context(), who, only, now)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	offline, err := a.calendarOffline(r.Context(), who, only, now)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	entries = append(entries, offline...)
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].at.Before(entries[j].at) })
	shown := []calendarEntry{}
	for _, entry := range entries {
		switch {
		case ahead > 0 && (entry.Past || len(shown) >= ahead):
		case month != "" && entry.Day[:7] != month:
		default:
			shown = append(shown, entry)
		}
	}
	out := map[string]any{"entries": shown}
	if month != "" {
		out["month"] = month
	}
	writeJSON(w, http.StatusOK, out)
}

// calendarRequests are the requests with a time whoever asks sees: those that wait for it, and those whose time came.
func (a *API) calendarRequests(
	ctx context.Context, who *authz.Principal, only string, now time.Time,
) ([]calendarEntry, error) {
	requests, err := a.Publisher.Requests(ctx)
	if err != nil {
		return nil, err
	}
	reg := a.sites()
	var out []calendarEntry
	for _, request := range requests {
		at := request.LiveAt
		switch request.State {
		case publish.StateScheduled, publish.StatePending, publish.StateMissed:
		case publish.StateLive:
			if !request.WentLive.IsZero() {
				at = request.WentLive
			}
		default:
			continue
		}
		if at.IsZero() || !a.seesRequest(who, request) {
			continue
		}
		sites := requestSites(reg, request)
		if only != "" && len(sites) > 0 && !slices.Contains(sites, only) {
			continue
		}
		loc := a.defaultLocation()
		if len(sites) > 0 {
			loc = reg.Site(sites[0]).Location()
		}
		paths, _ := a.seenOnly(who, request.Paths)
		shown := &calendarRequest{
			ID: request.ID, State: request.State, By: request.By, Message: request.Message, Stale: request.Stale,
		}
		if len(paths) > maxCalendarPaths {
			shown.MorePaths = len(paths) - maxCalendarPaths
			paths = paths[:maxCalendarPaths]
		}
		shown.Paths = paths
		entry := calendarAt(calendarLive, at, loc, now)
		entry.Sites, entry.Request = sites, shown
		out = append(out, entry)
	}
	return out, nil
}

// requestSites are the names of the sites a request holds changes of; none where it is about everything.
func requestSites(reg *site.Registry, request publish.ApprovalRequest) []string {
	sites := []string{}
	for _, resourcePath := range request.Paths {
		found := reg.ForResource(resourcePath)
		if found == nil {
			found = reg.Site(siteStoreName(resourcePath))
		}
		if found != nil && !found.IsLibrary() && !slices.Contains(sites, found.Name) {
			sites = append(sites, found.Name)
		}
	}
	return sites
}

// siteStoreName is the name of the site whose definition a path of the site store is (/site-store/demo.yaml); "" for
// any other path.
func siteStoreName(resourcePath string) string {
	if path.Dir(resourcePath) != "/site-store" || path.Ext(resourcePath) != ".yaml" {
		return ""
	}
	return path.Base(resourcePath[:len(resourcePath)-len(".yaml")])
}

// calendarOffline are the times from which the pages, folders and sites whoever asks sees go off the net: those of
// the live release, which hold, and those of the working tree that differ from them, which hold once published.
func (a *API) calendarOffline(
	ctx context.Context, who *authz.Principal, only string, now time.Time,
) ([]calendarEntry, error) {
	live, err := a.Publisher.ActiveDriver(ctx)
	if err != nil {
		return nil, err
	}
	reg := a.sites()
	var out []calendarEntry
	for _, contentSite := range a.admittedSites(who) {
		if contentSite.IsLibrary() || (only != "" && contentSite.Name != only) {
			continue
		}
		held := map[string]bool{} // kind|address|time of what the live release holds
		if live != nil {
			index, err := a.Access.Index(ctx, live, contentSite)
			if err != nil {
				return nil, err
			}
			for _, listed := range index.Times() {
				held[timeKey(listed)] = true
				if !reg.Unseen(who, listed.File) {
					out = append(out, a.offlineEntry(ctx, live, contentSite, listed, true, now))
				}
			}
		}
		index, err := a.accessIndex(ctx, contentSite)
		if err != nil {
			return nil, err
		}
		for _, listed := range index.Times() {
			if !held[timeKey(listed)] && !reg.Unseen(who, listed.File) {
				out = append(out, a.offlineEntry(ctx, a.Guarded, contentSite, listed, false, now))
			}
		}
	}
	return out, nil
}

func timeKey(listed access.Time) string {
	return listed.Kind + "|" + listed.Address + "|" + listed.At.UTC().Format(time.RFC3339)
}

// offlineEntry is the entry of a time of a site, read from src (the live release or the working tree), with the title
// of what goes off the net: of the page, of the index page of the folder, of the site.
func (a *API) offlineEntry(
	ctx context.Context, src resource.Driver, contentSite *site.Site, listed access.Time, published bool, now time.Time,
) calendarEntry {
	entry := calendarAt(calendarOffline, listed.At, contentSite.Location(), now)
	entry.Sites = []string{contentSite.Name}
	entry.What, entry.Address, entry.File, entry.Published = listed.Kind, listed.Address, listed.File, published
	switch listed.Kind {
	case access.KindPage:
		entry.Title = pageTitle(ctx, src, listed.File)
	case access.KindFolder:
		entry.Title = pageTitle(ctx, src, path.Join(contentSite.Root, listed.Address, "index.yaml"))
	case access.KindSite:
		entry.Title = contentSite.Title
	}
	return entry
}

// pageTitle is the title of the page at resourcePath in src; "" where there is none.
func pageTitle(ctx context.Context, src resource.Driver, resourcePath string) string {
	title, _ := pageTitleAndType(ctx, src, resourcePath)
	return title
}

// pageTitleAndType is the title and the type of the page at the path; empty where it cannot be read.
func pageTitleAndType(ctx context.Context, src resource.Driver, resourcePath string) (title, typ string) {
	loaded, err := src.Get(ctx, resourcePath)
	if err != nil {
		return "", ""
	}
	pageModel, err := model.Parse(resourcePath, loaded.Data)
	if err != nil {
		return "", ""
	}
	return pageModel.Title, pageModel.Type
}

// calendarAt is an entry of a kind at a time, with its day, time of day and zone in loc.
func calendarAt(kind string, at time.Time, loc *time.Location, now time.Time) calendarEntry {
	local := at.In(loc)
	return calendarEntry{
		Kind: kind, At: at.Format(time.RFC3339), Day: local.Format("2006-01-02"), Time: local.Format("15:04"),
		Zone: local.Format("MST"), Past: !now.Before(at), at: at,
	}
}
