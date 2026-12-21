package admin

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/camus-cms/camus/internal/analytics"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// The visitor statistics of the live sites (see package analytics): what the live servers counted, day by day and
// without anything about the visitors, and the goals of the sites, which are counted from it.
//
//	GET /_camus/api/analytics         ?days= (30, at most the days kept), ?site= (one site; every one who sees
//	                                  without it), ?path= (a page of the site, its file: its views day by day in
//	                                  "page"); answers {"enabled", "days", the report (see analytics.Report)}, its
//	                                  pages and addresses each with the file of the page ("file", "" where there is
//	                                  none); with ?site= also "may_set_goals", the "version" of its definition, its
//	                                  "languages", how it has the script of the statistics ("script", "" for none),
//	                                  what the question of the script says ("consent") and "script_pending" (the live
//	                                  site has them otherwise); with ?format=csv&list= one list of it, whole, as CSV
//	                                  (see analytics_csv.go)
//	PUT /_camus/api/analytics/goals   ?site=, {"goals": [{"name", "page"} or {"name", "event", "path"}], "version"}:
//	                                  the goals of the site (see site.Goal), in its definition in the site store;
//	                                  who publishes the site sets them (see site.Site.Publishes). Answers {"goals",
//	                                  "version"}; 409 where the definition changed since version.
//	PUT /_camus/api/analytics/script  ?site=, {"script", "consent", "version"}: how the site has the script of the
//	                                  statistics in its pages ("consent", "tool", "always"; "" for none, see
//	                                  site.Site.AnalyticsScript) and what its question says in each language ({"en":
//	                                  {"privacy", "question"}}), in its definition, live with the next publish of the
//	                                  site; who publishes it sets them. Answers {"script", "consent", "version"}; 409
//	                                  as for the goals.
func (a *API) registerAnalytics(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/analytics", a.need(RoleEditor, a.analyticsReport))
	mux.HandleFunc("PUT /_camus/api/analytics/goals", a.needTree(RoleEditor, a.putGoals))
	mux.HandleFunc("PUT /_camus/api/analytics/script", a.needTree(RoleEditor, a.putScript))
}

// analyticsPage is a page of the report, with the file that makes it in the working tree.
type analyticsPage struct {
	analytics.PageCount
	File string `json:"file"`
}

func (a *API) analyticsReport(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 {
		days = defaultStatsDays
	}
	if a.Analytics.KeepDays > 0 {
		days = min(days, a.Analytics.KeepDays)
	}
	from, to := statsDays(a.statsSites(who, r.URL.Query().Get("site")), days, time.Now())
	if a.Analytics.Reader == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "from": from, "to": to})
		return
	}
	name := r.URL.Query().Get("site")
	if !a.admitsSite(who, name) {
		a.fail(w, r, errUnknownSite)
		return
	}
	query := analytics.Query{From: from, To: to, Include: func(other string) bool { return a.admitsSite(who, other) }}
	if name != "" {
		query.Include = func(other string) bool { return other == name }
	}
	query.Goals = map[string][]site.Goal{}
	for _, contentSite := range a.admittedSites(who) {
		if query.Include(contentSite.Name) && len(contentSite.Goals) > 0 {
			query.Goals[contentSite.Name] = contentSite.Goals
		}
	}
	if file := r.URL.Query().Get("path"); file != "" {
		contentSite := a.sites().Site(name)
		if contentSite == nil {
			writeErr(w, http.StatusBadRequest, errWithoutSite)
			return
		}
		address, ok := contentSite.PublicPath(file)
		if !ok {
			writeErr(w, http.StatusBadRequest, errNoPage)
			return
		}
		if !contentSite.Sees(who, file) {
			a.fail(w, r, fmt.Errorf("%w: %s", resource.ErrNotFound, file))
			return
		}
		query.Site, query.Page = name, address
	}
	export := r.URL.Query().Get("format") == "csv"
	if _, known := csvLists[r.URL.Query().Get("list")]; export && !known {
		writeErr(w, http.StatusBadRequest, errNoList)
		return
	}
	query.All = export
	report, err := a.Analytics.Reader.Report(r.Context(), query)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	a.seenReport(who, report)
	if export {
		writeCSV(w, report, name, r.URL.Query().Get("list"))
		return
	}
	files := pageFiles{}
	out := analyticsAnswer{
		Enabled: true, Days: days, Report: report,
		Pages: a.filesOf(r.Context(), files, report.Pages), Entries: a.filesOf(r.Context(), files, report.Entries),
		Exits: a.filesOf(r.Context(), files, report.Exits), NotFound: a.filesOf(r.Context(), files, report.NotFound),
	}
	if contentSite := a.sites().Site(name); contentSite != nil {
		out.MaySetGoals, out.Script = contentSite.Publishes(who), contentSite.AnalyticsScript
		out.Consent, out.Languages = contentSite.AnalyticsConsent, contentSite.Languages
		if len(out.Languages) == 0 {
			out.Languages = []string{site.DefaultLanguage}
		}
		if out.Version, err = a.definitionVersion(r.Context(), name); err != nil {
			a.fail(w, r, err)
			return
		}
		live, err := a.liveDefinitions(r.Context())
		if err != nil {
			a.fail(w, r, err)
			return
		}
		var before site.Definition
		if entry, ok := live[name]; ok && entry.Definition != nil {
			before = *entry.Definition
		}
		beforeConsent, _ := site.NormalizeScript(before.AnalyticsScript, before.AnalyticsConsent, before.Languages)
		out.ScriptPending = before.AnalyticsScript != contentSite.AnalyticsScript ||
			!maps.Equal(beforeConsent, contentSite.AnalyticsConsent)
	}
	writeJSON(w, http.StatusOK, out)
}

// analyticsAnswer is the answer of GET /_camus/api/analytics.
type analyticsAnswer struct {
	Enabled bool `json:"enabled"`
	Days    int  `json:"days"`
	*analytics.Report
	Pages    []analyticsPage `json:"pages"`
	Entries  []analyticsPage `json:"entries"`
	Exits    []analyticsPage `json:"exits"`
	NotFound []analyticsPage `json:"not_found"`
	// MaySetGoals and Version: with a site, whether who asks sets its goals (and the script), and the version of its
	// definition; Languages its languages; Script and Consent: how it has the script, and what its question says, in
	// the working tree; ScriptPending: the live site has them otherwise
	MaySetGoals   bool                    `json:"may_set_goals"`
	Version       string                  `json:"version,omitempty"`
	Languages     []string                `json:"languages,omitempty"`
	Script        string                  `json:"script"`
	Consent       map[string]site.Consent `json:"consent,omitempty"`
	ScriptPending bool                    `json:"script_pending,omitempty"`
}

// definitionVersion is the version of the definition of a site in the site store ("" for none).
func (a *API) definitionVersion(ctx context.Context, name string) (string, error) {
	entries, err := site.ReadStore(ctx, a.Guarded)
	if err != nil {
		return "", err
	}
	if entry := storeEntry(entries, name); entry != nil {
		return entry.Version, nil
	}
	return "", nil
}

// putGoals sets the goals of a site in its definition.
func (a *API) putGoals(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteToSet(w, r, who)
	if contentSite == nil {
		return
	}
	var in struct {
		Goals   []site.Goal `json:"goals"`
		Version string      `json:"version"`
	}
	if !readBody(w, r, &in) {
		return
	}
	if err := site.NormalizeGoals(in.Goals); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	changed, version := a.changeDefinition(w, r, contentSite.Name, in.Version, func(def *site.Definition) {
		def.Goals = nil
		if len(in.Goals) > 0 {
			def.Goals = in.Goals
		}
	})
	if changed == nil {
		return
	}
	a.Log.InfoContext(r.Context(), "goals of the site changed", "site", changed.Name, "user", who.User,
		"goals", len(in.Goals))
	goals := []site.Goal{}
	if changed.Goals != nil {
		goals = changed.Goals
	}
	writeJSON(w, http.StatusOK, map[string]any{"goals": goals, "version": version})
}

// putScript sets how a site has the script of the statistics, and what its question says, in its definition.
func (a *API) putScript(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteToSet(w, r, who)
	if contentSite == nil {
		return
	}
	var in struct {
		Script  string                  `json:"script"`
		Consent map[string]site.Consent `json:"consent"`
		Version string                  `json:"version"`
	}
	if !readBody(w, r, &in) {
		return
	}
	consent, err := site.NormalizeScript(in.Script, in.Consent, contentSite.Languages)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	changed, version := a.changeDefinition(w, r, contentSite.Name, in.Version, func(def *site.Definition) {
		def.AnalyticsScript, def.AnalyticsConsent = in.Script, consent
	})
	if changed == nil {
		return
	}
	a.Log.InfoContext(r.Context(), "script of the statistics of the site changed", "site", changed.Name,
		"user", who.User, "script", changed.AnalyticsScript)
	now := changed.AnalyticsConsent
	if now == nil {
		now = map[string]site.Consent{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"script": changed.AnalyticsScript, "consent": now, "version": version})
}

// siteToSet is the site of the request (?site=) where who publishes it (see site.Site.Publishes) and so sets its goals
// and its script; it answers the request itself where not (nil).
func (a *API) siteToSet(w http.ResponseWriter, r *http.Request, who *authz.Principal) *site.Site {
	contentSite := a.sites().Site(r.URL.Query().Get("site"))
	if contentSite == nil || !contentSite.Admits(who) {
		a.fail(w, r, errUnknownSite)
		return nil
	}
	if !contentSite.Publishes(who) {
		writeErr(w, http.StatusForbidden, errNoGoalSetter)
		return nil
	}
	return contentSite
}

// changeDefinition changes the definition of the site named so where it is still at version ("" checks nothing), and
// returns the site as it is now with the version of its definition; it answers the request itself where it cannot
// (nil).
func (a *API) changeDefinition(
	w http.ResponseWriter, r *http.Request, name, version string, change func(*site.Definition),
) (*site.Site, string) {
	stale, problems, err := a.writeDefinition(r.Context(), name, version, change)
	switch {
	case stale != "":
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "the site was changed by someone else in the meantime", "conflict": "changed", "version": stale,
		})
		return nil, ""
	case len(problems) > 0:
		writeSiteProblems(w, problems)
		return nil, ""
	case err != nil:
		a.fail(w, r, err)
		return nil, ""
	}
	now, err := a.definitionVersion(r.Context(), name)
	if err != nil {
		a.fail(w, r, err)
		return nil, ""
	}
	changed := a.sites().Site(name)
	if changed == nil {
		a.fail(w, r, errUnknownSite)
		return nil, ""
	}
	return changed, now
}

// writeDefinition changes the definition of the site named so in the site store. stale is the version of the
// definition where it is no longer version ("" checks nothing); problems are those the change would bring to the site
// store.
func (a *API) writeDefinition(
	ctx context.Context, name, version string, change func(*site.Definition),
) (stale string, problems []site.Problem, err error) {
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	entries, err := site.ReadStore(ctx, a.Guarded)
	if err != nil {
		return "", nil, err
	}
	entry := storeEntry(entries, name)
	switch {
	case entry == nil || entry.Definition == nil:
		return "", nil, errUnknownSite
	case version != "" && version != entry.Version:
		return entry.Version, nil, nil
	}
	def := *entry.Definition
	change(&def)
	changes, problems := planStore(entries, map[string]*site.Definition{name: &def})
	if len(problems) > 0 {
		return "", problems, nil
	}
	return "", nil, a.writeStore(ctx, changes)
}

// pageFiles are the files of the pages (site and path) that filesOf found ("": none), for the lists of a report,
// which name many pages twice.
type pageFiles map[[2]string]string

// filesOf adds to pages the files that make them in the working tree, where there are such: so that the UI opens a
// page viewed often in the editor, and tells an address that does not exist from one whose page was made since.
func (a *API) filesOf(ctx context.Context, known pageFiles, pages []analytics.PageCount) []analyticsPage {
	out := make([]analyticsPage, 0, len(pages))
	for _, page := range pages {
		key := [2]string{page.Site, page.Path}
		file, found := known[key]
		if contentSite := a.sites().Site(page.Site); !found && contentSite != nil {
			for _, candidate := range contentSite.Candidates(page.Path) {
				if exists, err := a.Guarded.Exists(ctx, candidate); err == nil && exists {
					file = candidate
					break
				}
			}
			known[key] = file
		}
		out = append(out, analyticsPage{PageCount: page, File: file})
	}
	return out
}

// Errors of the visitor statistics.
var (
	errWithoutSite  = errors.New("a page needs its site (?site=)")
	errNoPage       = errors.New("the path is no page of the site")
	errNoGoalSetter = errors.New("only who publishes the site sets its goals and its script")
)

// seenReport leaves out of a report the pages and files in hidden parts of their sites who does not see (see
// site.Site.SeesAddress); the sums keep their visits.
func (a *API) seenReport(who *authz.Principal, report *analytics.Report) {
	reg := a.sites()
	unseen := func(siteName, address string) bool {
		found := reg.Site(siteName)
		return found != nil && !found.SeesAddress(who, address)
	}
	for _, rows := range []*[]analytics.PageCount{&report.Pages, &report.Entries, &report.Exits} {
		*rows = slices.DeleteFunc(*rows, func(row analytics.PageCount) bool { return unseen(row.Site, row.Path) })
	}
	report.Events = slices.DeleteFunc(report.Events, func(row analytics.EventCount) bool {
		return unseen(row.Site, row.Path)
	})
}
