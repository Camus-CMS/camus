package search

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/daybook"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/site"
)

// The statistics of the search: what visitors of the live sites search for, and what they do not find, so that the
// editors see what is missing. They hold no personal data: per day, site and query only how often it was searched and
// how often it found nothing; no address, no account, no time of day. A query that may hold personal data (an e-mail
// address, a number of five digits or more, like a telephone or a customer number) is only counted, without its text
// (Withheld). Only the searches of a search page count, not the suggestions while typing. A day of a site keeps at most
// maxQueries different queries: one more is counted without its text as well (Beyond), so that a client that searches
// for something new again and again fills no memory.
//
// Each live server keeps the counts of the days in memory and writes them to an object of its own per day
// (<day>/<replica>.json in a directory or a bucket, see package daybook) every minute and when it stops; the editorial
// server reads the objects of every replica (ReadReport). A day is one of the time zone of its site (UTC where it has
// none). Days older than Keep are deleted.

// maxQuery is the length a query is cut to (in letters).
const maxQuery = 100

// maxQueries is how many different queries a day of a site keeps (see Beyond).
const maxQueries = 10000

// personal finds what may be personal data in a query.
var personal = regexp.MustCompile(`@|\d{5,}|\d[\d /-]{6,}\d`)

// Statistics counts the searches of a live server (see the top of this file).
type Statistics struct {
	Store   objectstore.Bucket
	Replica string // the name of the object of this server (its host name)
	Keep    int    // days to keep (0: 90)
	Now     func() time.Time

	mu   sync.Mutex
	days daybook.Book[SiteCounts]
}

// SiteCounts are the searches of a site on a day.
type SiteCounts struct {
	Queries  map[string]*Count `json:"queries"`
	Withheld Count             `json:"withheld"`
	// Beyond counts the searches of queries the day had no room for (see maxQueries).
	Beyond Count `json:"beyond"`
}

// Count is how often a query was searched, and how often it found nothing.
type Count struct {
	Searches int `json:"searches"`
	Empty    int `json:"empty"`
}

// merge adds the counts of other (written before a restart).
func (c *SiteCounts) merge(other *SiteCounts) {
	c.Withheld.Searches += other.Withheld.Searches
	c.Withheld.Empty += other.Withheld.Empty
	c.Beyond.Searches += other.Beyond.Searches
	c.Beyond.Empty += other.Beyond.Empty
	for query, count := range other.Queries {
		if count == nil {
			continue
		}
		if c.Queries[query] == nil {
			c.Queries[query] = &Count{}
		}
		c.Queries[query].Searches += count.Searches
		c.Queries[query].Empty += count.Empty
	}
}

// Normalize writes a query as the statistics keep it: in small letters, with single spaces, at most maxQuery letters;
// "" for one that is empty.
func Normalize(query string) string {
	query = strings.Join(strings.Fields(strings.ToLower(query)), " ")
	if utf8.RuneCountInString(query) > maxQuery {
		query = strings.TrimSpace(string([]rune(query)[:maxQuery]))
	}
	return query
}

// Record counts a search of a site and whether it found something, on the day it is in the time zone of the site. A
// nil Statistics counts nothing.
func (s *Statistics) Record(contentSite *site.Site, query string, found int) {
	query = Normalize(query)
	if s == nil || contentSite == nil || query == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setUpLocked()
	_, counts := s.days.Today(contentSite)
	target := &counts.Withheld
	switch {
	case personal.MatchString(query):
	case counts.Queries[query] != nil:
		target = counts.Queries[query]
	case len(counts.Queries) >= maxQueries:
		target = &counts.Beyond
	default:
		target = &Count{}
		counts.Queries[query] = target
	}
	target.Searches++
	if found == 0 {
		target.Empty++
	}
}

// setUpLocked sets up the book of the days of the statistics. s.mu is held.
func (s *Statistics) setUpLocked() {
	if s.days.Store != nil {
		return
	}
	s.days = daybook.Book[SiteCounts]{
		Store: s.Store, Replica: s.Replica, Keep: s.Keep, Now: s.Now,
		New:   func() *SiteCounts { return &SiteCounts{Queries: map[string]*Count{}} },
		Merge: (*SiteCounts).merge, What: "the search statistics",
	}
}

// Run writes the counts every interval, deletes the days past Keep (at the start and every daybook.PruneEvery), and
// writes the counts a last time when ctx ends. A day takes up, when it opens, what this server counted of it before (a
// restart, see package daybook). What did not change is not written.
func (s *Statistics) Run(ctx context.Context, interval time.Duration) {
	s.prune(ctx)
	pruned := time.Now()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			s.flush()
			return
		case <-ticker.C:
			s.flush()
			if time.Since(pruned) >= daybook.PruneEvery {
				s.prune(ctx)
				pruned = time.Now()
			}
		}
	}
}

// flush writes the counts of the days that changed (see daybook.Book.Flush).
func (s *Statistics) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setUpLocked()
	s.days.Flush()
}

// prune deletes the days past Keep.
func (s *Statistics) prune(ctx context.Context) {
	s.mu.Lock()
	s.setUpLocked()
	s.mu.Unlock()
	s.days.Prune(ctx)
}

// Report is what visitors searched for on the days asked for, summed over every live server.
type Report struct {
	From     string         `json:"from"` // the first day (2026-10-01)
	To       string         `json:"to"`   // the last day
	Searches int            `json:"searches"`
	Empty    int            `json:"empty"`    // the searches that found nothing
	Withheld int            `json:"withheld"` // the searches counted without their query (see the top of this file)
	Beyond   int            `json:"beyond"`   // the searches of queries a day had no room for (see maxQueries)
	Top      []QueryCount   `json:"top"`      // the queries searched most
	Missing  []QueryCount   `json:"missing"`  // the queries that found nothing most often
	Sites    map[string]int `json:"sites"`    // the searches per site
}

// QueryCount is a query of a Report.
type QueryCount struct {
	Query string `json:"query"`
	Count
}

// maxReported is how many queries a report names in each list.
const maxReported = 50

// ReadReport sums up the statistics in store of the days from..to (inclusive), of the sites include takes (nil: every
// one). A store that holds nothing (a directory that is not there) reports nothing.
func ReadReport(ctx context.Context, store objectstore.Bucket, from, to string, include func(site string) bool) (
	*Report, error,
) {
	report := &Report{From: from, To: to, Top: []QueryCount{}, Missing: []QueryCount{}, Sites: map[string]int{}}
	days, err := store.List(ctx, "")
	if err != nil {
		return nil, err
	}
	sum := map[string]*Count{}
	for _, day := range days {
		if !day.Dir || !daybook.IsDay(day.Name) || day.Name < from || day.Name > to {
			continue
		}
		replicas, err := store.List(ctx, day.Name)
		if err != nil {
			return nil, err
		}
		for _, replica := range replicas {
			if replica.Dir || !strings.HasSuffix(replica.Name, ".json") {
				continue
			}
			key := day.Name + "/" + replica.Name
			if err := report.add(ctx, store, key, include, sum); err != nil {
				slog.Warn("a file of the search statistics cannot be read", "file", key, "err", err)
			}
		}
	}
	for query, count := range sum {
		report.Top = append(report.Top, QueryCount{Query: query, Count: *count})
		if count.Empty > 0 {
			report.Missing = append(report.Missing, QueryCount{Query: query, Count: *count})
		}
	}
	byCount := func(of func(QueryCount) int) func(a, b QueryCount) int {
		return func(a, b QueryCount) int {
			if c := cmp.Compare(of(b), of(a)); c != 0 {
				return c
			}
			return cmp.Compare(a.Query, b.Query)
		}
	}
	slices.SortFunc(report.Top, byCount(func(q QueryCount) int { return q.Searches }))
	slices.SortFunc(report.Missing, byCount(func(q QueryCount) int { return q.Empty }))
	report.Top = report.Top[:min(len(report.Top), maxReported)]
	report.Missing = report.Missing[:min(len(report.Missing), maxReported)]
	return report, nil
}

// add adds the counts of an object of one replica and day to the report and to sum (query → count).
func (r *Report) add(
	ctx context.Context, store objectstore.Bucket, key string, include func(string) bool, sum map[string]*Count,
) error {
	stored, err := store.Get(ctx, key)
	if err != nil {
		return err
	}
	var sites map[string]*SiteCounts
	if err := json.Unmarshal(stored.Data, &sites); err != nil {
		return err
	}
	for other, counts := range sites {
		if include != nil && !include(other) || counts == nil {
			continue
		}
		r.Withheld += counts.Withheld.Searches
		r.Beyond += counts.Beyond.Searches
		r.Searches += counts.Withheld.Searches + counts.Beyond.Searches
		r.Empty += counts.Withheld.Empty + counts.Beyond.Empty
		r.Sites[other] += counts.Withheld.Searches + counts.Beyond.Searches
		for query, count := range counts.Queries {
			if sum[query] == nil {
				sum[query] = &Count{}
			}
			sum[query].Searches += count.Searches
			sum[query].Empty += count.Empty
			r.Searches += count.Searches
			r.Empty += count.Empty
			r.Sites[other] += count.Searches
		}
	}
	return nil
}
