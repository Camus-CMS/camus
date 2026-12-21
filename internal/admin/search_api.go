package admin

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/search"
	"github.com/camus-cms/camus/internal/site"
)

// The search of the editorial UI, and the statistics of the search of the live sites (see package search). The
// editorial UI looks through the working tree of every site, or of one, and finds every page, also those the search of
// a site does not show (a redirect, a page with meta.noindex: unlisted), with the path to open it in the editor; and
// the files whose text the search reads (a PDF, say: "format"), with their address in the site, to show them in the
// media view.
//
//	GET /_camus/api/search?q=…              the pages a query finds: ?site=<name> for one site, ?offset= and ?limit=
//	                                        (20, at most 100) for a page of them
//	GET /_camus/api/search/statistics       what visitors searched for: ?days= (30, at most the days kept), ?site=
//	GET /_camus/api/search/live             the search of the live release: {"release", "at", "state"} (see
//	                                        publish.LiveSearch; {} while nothing is live)
//	POST /_camus/api/search/rebuild         read the search of every site again (role "publisher", see
//	                                        publish.RebuildSearch): {"message"}; answers as a publish does
//
// The words the search of a site takes for one another: see synonyms_api.go.
func (a *API) registerSearch(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/search", a.need(RoleEditor, a.search))
	mux.HandleFunc("GET /_camus/api/search/statistics", a.need(RoleEditor, a.searchStatistics))
	mux.HandleFunc("GET /_camus/api/search/live", a.need(RoleEditor, a.liveSearch))
	mux.HandleFunc("POST /_camus/api/search/rebuild", a.need(RolePublisher, a.rebuildSearch))
	mux.HandleFunc("GET /_camus/api/sites/{site}/synonyms", a.need(RoleEditor, a.getSynonyms))
	mux.HandleFunc("PUT /_camus/api/sites/{site}/synonyms", a.need(RoleEditor, a.putSynonyms))
}

// errNoSearch: the server has no search of the working tree.
var errNoSearch = errors.New("this server has no search")

const (
	defaultSearchLimit = 20
	maxSearchLimit     = 100
	defaultStatsDays   = 30
)

// statsSites are the sites of a statistics report: the site named, else every one who sees.
func (a *API) statsSites(who *authz.Principal, name string) []*site.Site {
	if contentSite := a.sites().Site(name); contentSite != nil {
		return []*site.Site{contentSite}
	}
	return a.admittedSites(who)
}

// statsDays are the first and the last of the days of a statistics report of sites: the days up to today, where today
// is the latest day it is at now in the time zones of the sites, so that every site has its own today in it (see
// package daybook); in UTC for no site.
func statsDays(sites []*site.Site, days int, now time.Time) (from, to string) {
	to = now.UTC().Format(time.DateOnly)
	for i, contentSite := range sites {
		if day := contentSite.Day(now); i == 0 || day > to {
			to = day
		}
	}
	last, _ := time.Parse(time.DateOnly, to)
	return last.AddDate(0, 0, 1-days).Format(time.DateOnly), to
}

// searchHit is a page the search of the editorial UI found.
type searchHit struct {
	Site     string        `json:"site"`
	Path     string        `json:"path"`
	URL      string        `json:"url"`
	Lang     string        `json:"lang,omitempty"`
	Type     string        `json:"type"`
	Date     string        `json:"date,omitempty"`
	Unlisted bool          `json:"unlisted,omitempty"`
	Format   string        `json:"format,omitempty"`
	Title    search.Marked `json:"title"`
	Snippet  search.Marked `json:"snippet"`
}

func (a *API) search(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	if a.Renderer == nil || a.Renderer.Search == nil {
		writeErr(w, http.StatusNotImplemented, errNoSearch)
		return
	}
	sites := a.admittedSites(who)
	if name := r.URL.Query().Get("site"); name != "" {
		contentSite := a.sites().Site(name)
		if contentSite == nil || !contentSite.Admits(who) {
			writeErr(w, http.StatusNotFound, errors.New("unknown site "+name))
			return
		}
		sites = []*site.Site{contentSite}
	}
	began := time.Now()
	index, err := a.Renderer.Search.All(r.Context(), a.Guarded, sites)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	reg := a.sites()
	found := index.Search(search.Query{
		Text: r.URL.Query().Get("q"), All: true, Offset: offset, Limit: min(limit, maxSearchLimit),
		Shows: func(doc *search.Document) bool { return !reg.Unseen(who, doc.Path) }, // the index holds all of a site
	})
	if found.Query != "" {
		search.Observe(r.Context(), searched(sites), search.KindEditorial, found.Total, time.Since(began))
	}
	hits := make([]searchHit, 0, len(found.Hits))
	for _, hit := range found.Hits {
		doc := hit.Doc
		hits = append(hits, searchHit{
			Site: doc.Site, Path: doc.Path, URL: doc.URL, Lang: doc.Lang, Type: doc.Type, Date: doc.Date,
			Unlisted: doc.Unlisted || doc.Type == search.TypeSearch, Format: doc.Format, Title: hit.Title,
			Snippet: hit.Snippet,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"query": found.Query, "total": found.Total, "partial": found.Partial, "hits": hits,
	})
}

// searched names the site a search looked through, for the metrics: "all" for every one.
func searched(sites []*site.Site) string {
	if len(sites) != 1 {
		return "all"
	}
	return sites[0].Name
}

func (a *API) searchStatistics(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 {
		days = defaultStatsDays
	}
	if a.SearchStatistics.KeepDays > 0 {
		days = min(days, a.SearchStatistics.KeepDays)
	}
	from, to := statsDays(a.statsSites(who, r.URL.Query().Get("site")), days, time.Now())
	if a.SearchStatistics.Store == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "from": from, "to": to})
		return
	}
	name := r.URL.Query().Get("site")
	if !a.admitsSite(who, name) {
		a.fail(w, r, errUnknownSite)
		return
	}
	include := func(other string) bool { return a.admitsSite(who, other) } // of every site who sees
	if name != "" {
		include = func(other string) bool { return other == name }
	}
	report, err := search.ReadReport(r.Context(), a.SearchStatistics.Store, from, to, include)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Enabled bool `json:"enabled"`
		Days    int  `json:"days"`
		*search.Report
	}{Enabled: true, Days: days, Report: report})
}

func (a *API) liveSearch(w http.ResponseWriter, r *http.Request, _ *authz.Principal) {
	release, state, err := a.Publisher.LiveSearch(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if release == nil {
		writeJSON(w, http.StatusOK, map[string]any{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"release": release.ID, "at": release.CreatedAt, "state": state})
}

func (a *API) rebuildSearch(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	a.allowPublish(w)
	var in struct {
		Message string `json:"message"`
	}
	if !readBody(w, r, &in) {
		return
	}
	release, err := a.Publisher.RebuildSearch(r.Context(), who.User, in.Message)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	done, prepared, err := a.waitPrepared(r, release.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log.InfoContext(r.Context(), "search read again", "release", release.ID, "user", who.User, "prepared", prepared)
	if !prepared {
		writeJSON(w, http.StatusAccepted, map[string]any{"id": release.ID, "preparing": true, "activate": true})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": done.ID, "files": done.Files, "activated": true})
}
