package analytics

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/daybook"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/site"
)

// How many a report names in each list.
const (
	maxReportedPages    = 100
	maxReportedEntries  = 50
	maxReportedEvents   = 100
	maxReportedNotFound = 50
	maxReportedSources  = 50
)

// maxCached is how many objects of replicas a Reader keeps read.
const maxCached = 1000

// Report is what the live servers counted on the days asked for, summed over every replica (see the top of
// counter.go).
type Report struct {
	From string `json:"from"` // the first day (2026-10-01)
	To   string `json:"to"`   // the last day
	Totals
	ByDay     []Day             `json:"by_day"`    // every day from From to To, also those without a visit
	Pages     []PageCount       `json:"pages"`     // the pages viewed most
	Entries   []PageCount       `json:"entries"`   // the pages most visits began with
	Exits     []PageCount       `json:"exits"`     // the pages most visits ended with
	Events    []EventCount      `json:"events"`    // the files opened and the forms taken most
	Goals     []GoalCount       `json:"goals"`     // the goals of the sites (Query.Goals), in their order
	NotFound  []PageCount       `json:"not_found"` // the addresses asked for most that the sites do not have
	Sources   []Count           `json:"sources"`   // where visitors came from most
	Campaigns []Count           `json:"campaigns"` // the campaigns that brought visitors most
	Devices   map[string]int    `json:"devices"`   // the views by device (DeviceDesktop, …)
	Sites     map[string]Totals `json:"sites"`     // by site
	// Beyond: how many were counted without their name, after a list of a day was full (see SiteCounts.Beyond).
	Beyond map[string]int `json:"beyond,omitempty"`
	// Page: the views of the page asked for (Query.Page), day by day; nil when none was asked for.
	Page *PageReport `json:"page,omitempty"`
	// Seconds: how long visitors looked at a page, on average over the Stays views with a time, Measured by the
	// script of the site or estimated (see PageCount).
	Seconds  int  `json:"seconds"`
	Stays    int  `json:"stays"`
	Measured bool `json:"measured,omitempty"`
}

// Totals are the views, the visits and the visitors of a day, a site or a report. The visitors are counted day by
// day: one who comes on two days counts twice.
type Totals struct {
	Views    int `json:"views"`
	Visits   int `json:"visits"`
	Visitors int `json:"visitors"`
	// Bounced: the visitors who did not go on from the page they came to, to another page of the site
	Bounced int `json:"bounced"`
}

// Day is a day of a report.
type Day struct {
	Day string `json:"day"`
	Totals
}

// Count is a source or a campaign of a report.
type Count struct {
	Name  string `json:"name"`
	Views int    `json:"views"`
}

// PageCount is a page or an address of a report: its views, and of a page its visitors (summed up day by day), the
// visits that began with it and those that ended with it, the visitors who came to the site on it and those of them
// who went on to no other page (bounced), and how long visitors looked at it, on average (Seconds) over the views
// that tell it (Stays): as the script of the site measured it where it did (Measured, see beacon.go), else estimated
// from the views a visitor went on from to the next page (see the top of counter.go).
type PageCount struct {
	Site          string `json:"site"`
	Path          string `json:"path"`
	Views         int    `json:"views"`
	Visitors      int    `json:"visitors,omitempty"`
	Entries       int    `json:"entries,omitempty"`
	Exits         int    `json:"exits,omitempty"`
	EntryVisitors int    `json:"entry_visitors,omitempty"`
	Bounced       int    `json:"bounced,omitempty"`
	Seconds       int    `json:"seconds,omitempty"`
	Stays         int    `json:"stays,omitempty"`
	Measured      bool   `json:"measured,omitempty"`
}

// EventCount is an event of a report: how often it happened at its path, and to how many visitors.
type EventCount struct {
	Site     string `json:"site"`
	Kind     string `json:"kind"` // site.EventDownload, …
	Path     string `json:"path"`
	Count    int    `json:"count"`
	Visitors int    `json:"visitors"`
}

// GoalCount is a goal of a site in a report: how many visitors reached it (its conversions, summed up day by day),
// and how many views or events reached it in all.
type GoalCount struct {
	Site string `json:"site"`
	site.Goal
	Visitors int `json:"visitors"`
	Count    int `json:"count"`
}

// PageReport is how often a page was viewed (Report.Page), and by how many visitors, day by day.
type PageReport struct {
	PageCount
	ByDay []Day `json:"by_day"` // the views and the visitors of the page day by day
}

// Query is what a report is asked for.
type Query struct {
	From, To string                 // the days (2026-10-01), both included
	Include  func(site string) bool // the sites (nil: every one)
	// Site and Page: a page of a site (its public path) whose views the report tells day by day (Report.Page).
	Site, Page string
	// Goals are the goals of the sites included, by site (see site.Goal).
	Goals map[string][]site.Goal
	// All: every page, event, address, source and campaign in the lists, not only those counted most (an export).
	All bool
}

// Reader reads the reports of the counts in Store. It keeps what it read of the replicas and reads an object again
// only once it changed.
type Reader struct {
	Store objectstore.Bucket

	mu     sync.Mutex
	cached map[string]cachedDay
}

type cachedDay struct {
	modTime time.Time
	size    int64
	// settled: the object was older than settle when it was read, so a later write shows a later time
	settled bool
	sites   map[string]*SiteCounts // read only
}

// settle is how long the time an object was written can stay the same for the next write: a store counts time
// coarsely, S3 in whole seconds, Linux in ticks of a few milliseconds. An object written again within it, as long as
// before, would look unchanged; one read sooner after it was written is read again next time (as Git does with the
// files of its index that changed in the second it was written).
const settle = 2 * time.Second

// Report sums up the counts asked for. A store that holds nothing (a directory that is not there) reports nothing.
func (rd *Reader) Report(ctx context.Context, query Query) (*Report, error) {
	days, err := rd.Store.List(ctx, "")
	if err != nil {
		return nil, err
	}
	present := map[string]bool{}
	byDay := map[string]map[string]*SiteCounts{} // day → site → counts of every replica
	for _, day := range days {
		if !day.Dir || !daybook.IsDay(day.Name) {
			continue
		}
		present[day.Name] = true
		if day.Name < query.From || day.Name > query.To {
			continue
		}
		if byDay[day.Name], err = rd.readDay(ctx, day.Name, query.Include); err != nil {
			return nil, err
		}
	}
	rd.forget(present)
	return build(query, byDay), nil
}

// readDay sums up the counts of every replica on a day, of the sites include takes (nil: every one).
func (rd *Reader) readDay(ctx context.Context, day string, include func(string) bool) (map[string]*SiteCounts, error) {
	replicas, err := rd.Store.List(ctx, day)
	if err != nil {
		return nil, err
	}
	sum, owned := map[string]*SiteCounts{}, map[string]bool{}
	for _, replica := range replicas {
		if replica.Dir || !strings.HasSuffix(replica.Name, ".json") {
			continue
		}
		key := day + "/" + replica.Name
		sites, err := rd.read(ctx, key, replica)
		if err != nil {
			slog.Warn("a file of the visitor statistics cannot be read", "file", key, "err", err)
			continue
		}
		for name, counts := range sites {
			if counts == nil || include != nil && !include(name) {
				continue
			}
			switch {
			case sum[name] == nil: // as read: the report only reads it
				sum[name] = counts
			case !owned[name]: // a second replica: the sum is one of its own
				first := sum[name]
				sum[name], owned[name] = &SiteCounts{}, true
				sum[name].merge(first)
				sum[name].merge(counts)
			default:
				sum[name].merge(counts)
			}
		}
	}
	return sum, nil
}

// read returns the counts of an object of a replica, read before if it did not change since.
func (rd *Reader) read(ctx context.Context, key string, entry objectstore.Entry) (map[string]*SiteCounts, error) {
	rd.mu.Lock()
	known, ok := rd.cached[key]
	rd.mu.Unlock()
	if ok && known.settled && known.modTime.Equal(entry.ModTime) && known.size == entry.Size {
		return known.sites, nil
	}
	settled := !entry.ModTime.IsZero() && time.Since(entry.ModTime) > settle
	stored, err := rd.Store.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	var sites map[string]*SiteCounts
	if err := json.Unmarshal(stored.Data, &sites); err != nil {
		return nil, err
	}
	rd.mu.Lock()
	defer rd.mu.Unlock()
	if rd.cached == nil {
		rd.cached = map[string]cachedDay{}
	}
	if len(rd.cached) >= maxCached {
		clear(rd.cached)
	}
	rd.cached[key] = cachedDay{modTime: entry.ModTime, size: entry.Size, settled: settled, sites: sites}
	return sites, nil
}

// forget drops what was read of the days that are no longer stored.
func (rd *Reader) forget(present map[string]bool) {
	rd.mu.Lock()
	defer rd.mu.Unlock()
	for key := range rd.cached {
		day, _, _ := strings.Cut(key, "/")
		if !present[day] {
			delete(rd.cached, key)
		}
	}
}

// build makes the report of the counts of the days (day → site → counts), which it only reads.
func build(query Query, byDay map[string]map[string]*SiteCounts) *Report {
	report := &Report{
		From: query.From, To: query.To, ByDay: []Day{}, Pages: []PageCount{}, Entries: []PageCount{},
		Exits: []PageCount{}, Events: []EventCount{}, Goals: []GoalCount{}, NotFound: []PageCount{},
		Sources: []Count{}, Campaigns: []Count{}, Devices: map[string]int{}, Sites: map[string]Totals{},
	}
	if query.Page != "" {
		report.Page = &PageReport{PageCount: PageCount{Site: query.Site, Path: query.Page}, ByDay: []Day{}}
	}
	sums, asked := newLists(query.Goals), &pageSum{}
	for _, day := range daysBetween(query.From, query.To) {
		totals, page := Totals{}, Totals{}
		for name, counts := range byDay[day] {
			visitors := counts.Visitors.Estimate()
			own := Totals{
				Views: counts.Views, Visits: counts.Visits, Visitors: visitors,
				Bounced: max(0, visitors-counts.Onward.Estimate()),
			}
			totals.add(own)
			site := report.Sites[name]
			site.add(own)
			report.Sites[name] = site
			sums.add(report, name, counts)
			sums.reach(name, counts)
			if counts := counts.Pages[query.Page]; name == query.Site && counts != nil {
				page = Totals{Views: counts.Views, Visitors: counts.Visitors.Estimate()}
				asked.add(counts)
			}
		}
		report.add(totals)
		report.ByDay = append(report.ByDay, Day{Day: day, Totals: totals})
		if report.Page != nil {
			report.Page.ByDay = append(report.Page.ByDay, Day{Day: day, Totals: page})
		}
	}
	if report.Page != nil {
		report.Page.PageCount = asked.count(query.Site, query.Page)
	}
	sums.fill(report, query.All)
	return report
}

func (t *Totals) add(other Totals) {
	t.Views += other.Views
	t.Visits += other.Visits
	t.Visitors += other.Visitors
	t.Bounced += other.Bounced
}

// lists are the lists of a report while it is made: the pages, the events and the addresses by site and path, the
// sources and the campaigns by name, the goals by site.
type lists struct {
	pages              map[[2]string]*pageSum
	events             map[[2]string]*EventCount // site and EventKey
	notFound           map[[2]string]int
	sources, campaigns map[string]int
	goals              map[string][]GoalCount
}

// pageSum is a page of a report while it is made.
type pageSum struct {
	views, visitors, entries, onward, entryVisitors, bounced, stayed, stays, shown, shows int
}

// add adds the counts of the page on a day.
func (sum *pageSum) add(page *PageCounts) {
	sum.views += page.Views
	sum.visitors += page.Visitors.Estimate()
	sum.entries += page.Entries
	sum.onward += page.Onward
	sum.stayed += page.Stayed
	sum.stays += page.Stays
	sum.shown += page.Shown
	sum.shows += page.Shows
	if page.EntryVisitors != nil {
		entered := page.EntryVisitors.Estimate()
		var both Sketch // those who came to the site here or went on from here
		both.Merge(page.EntryVisitors)
		both.Merge(page.OnwardVisitors)
		sum.entryVisitors += entered
		sum.bounced += min(entered, max(0, both.Estimate()-page.OnwardVisitors.Estimate()))
	}
}

// count is the page of the sum in a report.
func (sum *pageSum) count(siteName, at string) PageCount {
	out := PageCount{
		Site: siteName, Path: at, Views: sum.views, Visitors: sum.visitors, Entries: sum.entries,
		Exits: max(0, sum.views-sum.onward), EntryVisitors: sum.entryVisitors, Bounced: sum.bounced,
	}
	out.Seconds, out.Stays, out.Measured = averageTime(sum.shown, sum.shows, sum.stayed, sum.stays)
	return out
}

// averageTime is how long a page (or every page) was looked at on average, of how many views, and whether the script
// of the site measured it: the time the script told where it told one, else the time estimated from the next views.
func averageTime(shown, shows, stayed, stays int) (seconds, views int, measured bool) {
	switch {
	case shows > 0:
		return int(math.Round(float64(shown) / float64(shows))), shows, true
	case stays > 0:
		return int(math.Round(float64(stayed) / float64(stays))), stays, false
	}
	return 0, 0, false
}

func newLists(goals map[string][]site.Goal) *lists {
	sums := &lists{
		pages: map[[2]string]*pageSum{}, events: map[[2]string]*EventCount{}, notFound: map[[2]string]int{},
		sources: map[string]int{}, campaigns: map[string]int{}, goals: map[string][]GoalCount{},
	}
	for name, siteGoals := range goals {
		for _, goal := range siteGoals {
			sums.goals[name] = append(sums.goals[name], GoalCount{Site: name, Goal: goal})
		}
	}
	return sums
}

// add adds the counts of a site on a day to the lists, and its devices and what it counted beyond to the report.
func (l *lists) add(report *Report, siteName string, counts *SiteCounts) {
	for at, page := range counts.Pages {
		sum := l.pages[[2]string{siteName, at}]
		if sum == nil {
			sum = &pageSum{}
			l.pages[[2]string{siteName, at}] = sum
		}
		sum.add(page)
	}
	for key, event := range counts.Events {
		sum := l.events[[2]string{siteName, key}]
		if sum == nil {
			kind, at := SplitEventKey(key)
			sum = &EventCount{Site: siteName, Kind: kind, Path: at}
			l.events[[2]string{siteName, key}] = sum
		}
		sum.Count += event.Count
		sum.Visitors += event.Visitors.Estimate()
	}
	for at, n := range counts.NotFound {
		l.notFound[[2]string{siteName, at}] += n
	}
	for source, n := range counts.Sources {
		l.sources[source] += n
	}
	for campaign, n := range counts.Campaigns {
		l.campaigns[campaign] += n
	}
	for device, n := range counts.Devices {
		report.Devices[device] += n
	}
	for list, n := range counts.Beyond {
		if report.Beyond == nil {
			report.Beyond = map[string]int{}
		}
		report.Beyond[list] += n
	}
}

// reach counts the goals of a site that its visitors reached on a day: the visitors of the pages and the events of a
// goal together, each once.
func (l *lists) reach(siteName string, counts *SiteCounts) {
	goals := l.goals[siteName]
	for i := range goals {
		var visitors Sketch
		for at, page := range counts.Pages {
			if goals[i].Reached("", at) {
				goals[i].Count += page.Views
				visitors.Merge(page.Visitors)
			}
		}
		for key, event := range counts.Events {
			if kind, at := SplitEventKey(key); goals[i].Reached(kind, at) {
				goals[i].Count += event.Count
				visitors.Merge(event.Visitors)
			}
		}
		goals[i].Visitors += visitors.Estimate()
	}
}

// fill puts the lists into the report: the most of each first, the goals of the sites in their order; all: every one
// of each, else those counted most.
func (l *lists) fill(report *Report, all bool) {
	limit := func(most int) int {
		if all {
			return math.MaxInt
		}
		return most
	}
	pages := make([]PageCount, 0, len(l.pages))
	var every pageSum // the times of every page
	for key, sum := range l.pages {
		every.stayed, every.stays = every.stayed+sum.stayed, every.stays+sum.stays
		every.shown, every.shows = every.shown+sum.shown, every.shows+sum.shows
		if sum.views == 0 { // a page only gone on from (the not-found page, a form)
			continue
		}
		pages = append(pages, sum.count(key[0], key[1]))
	}
	report.Seconds, report.Stays, report.Measured = averageTime(every.shown, every.shows, every.stayed, every.stays)
	report.Pages = topBy(pages, limit(maxReportedPages), func(p PageCount) int { return p.Views })
	report.Entries = topBy(pages, limit(maxReportedEntries), func(p PageCount) int { return p.Entries })
	report.Exits = topBy(pages, limit(maxReportedEntries), func(p PageCount) int { return p.Exits })
	notFound := make([]PageCount, 0, len(l.notFound))
	for key, n := range l.notFound {
		notFound = append(notFound, PageCount{Site: key[0], Path: key[1], Views: n})
	}
	report.NotFound = topBy(notFound, limit(maxReportedNotFound), func(p PageCount) int { return p.Views })
	events := make([]EventCount, 0, len(l.events))
	for _, event := range l.events {
		events = append(events, *event)
	}
	slices.SortFunc(events, func(a, b EventCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Site, b.Site), cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(a.Path, b.Path))
	})
	report.Events = events[:min(len(events), limit(maxReportedEvents))]
	report.Sources = top(l.sources, limit(maxReportedSources))
	report.Campaigns = top(l.campaigns, limit(maxReportedSources))
	for _, name := range slices.Sorted(maps.Keys(l.goals)) {
		report.Goals = append(report.Goals, l.goals[name]...)
	}
}

// daysBetween are the days from..to, both included (none if either is not a day).
func daysBetween(from, to string) []string {
	first, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return nil
	}
	last, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return nil
	}
	var days []string
	for day := first; !day.After(last) && len(days) <= 3660; day = day.AddDate(0, 0, 1) {
		days = append(days, day.Format(time.DateOnly))
	}
	return days
}

// top are the limit names counted most, the most first (the same count: by name).
func top(counts map[string]int, limit int) []Count {
	out := make([]Count, 0, len(counts))
	for name, n := range counts {
		out = append(out, Count{Name: name, Views: n})
	}
	slices.SortFunc(out, func(a, b Count) int {
		if c := cmp.Compare(b.Views, a.Views); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return out[:min(len(out), limit)]
}

// topBy are the limit pages (site and path) of which by counts most, the most first; none it counts nothing of.
func topBy(pages []PageCount, limit int, by func(PageCount) int) []PageCount {
	out := make([]PageCount, 0, min(len(pages), limit))
	for _, page := range pages {
		if by(page) > 0 {
			out = append(out, page)
		}
	}
	slices.SortFunc(out, func(first, second PageCount) int {
		return cmp.Or(cmp.Compare(by(second), by(first)), cmp.Compare(first.Site, second.Site),
			cmp.Compare(first.Path, second.Path))
	})
	return out[:min(len(out), limit)]
}
