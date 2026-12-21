package admin

import (
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/site"
)

// A report of the statistics ends with the latest day it is in the time zones of its sites, so that a site whose day
// began already has its today in it; without a site, the day in UTC.
func TestTheStatisticsEndWithTheTodayOfTheirSites(t *testing.T) {
	sites, err := site.NewRegistry([]site.Site{
		{Name: "berlin", Root: "/sites/berlin", Timezone: "Europe/Berlin"},
		{Name: "plain", Root: "/sites/plain"},
		{Name: "west", Root: "/sites/west", Timezone: "America/Los_Angeles"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	of := func(names ...string) []*site.Site {
		var out []*site.Site
		for _, name := range names {
			out = append(out, sites.Site(name))
		}
		return out
	}
	now := time.Date(2026, 11, 30, 23, 30, 0, 0, time.UTC) // 00:30 on 1 December in Berlin, 15:30 in Los Angeles
	for _, test := range []struct {
		sites    []*site.Site
		from, to string
	}{
		{of("berlin"), "2026-11-02", "2026-12-01"},
		{of("plain"), "2026-11-01", "2026-11-30"},
		{of("west"), "2026-11-01", "2026-11-30"},
		{of("west", "plain", "berlin"), "2026-11-02", "2026-12-01"},
		{nil, "2026-11-01", "2026-11-30"},
	} {
		if from, to := statsDays(test.sites, 30, now); from != test.from || to != test.to {
			t.Errorf("%d sites: %s to %s, want %s to %s", len(test.sites), from, to, test.from, test.to)
		}
	}
}
