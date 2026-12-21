package analytics

import (
	"context"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/site"
)

// The instruments of the package report to the provider set first, so the tests set it once for all.
var metrics = sdkmetric.NewManualReader()

func TestMain(m *testing.M) {
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(metrics)))
	os.Exit(m.Run())
}

// measured is the value of an instrument for the attributes (name, value, …); false: it has none.
func measured(t *testing.T, name string, attributes ...string) (int64, bool) {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := metrics.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	var kv []attribute.KeyValue
	for i := 0; i+1 < len(attributes); i += 2 {
		kv = append(kv, attribute.String(attributes[i], attributes[i+1]))
	}
	want := attribute.NewSet(kv...)
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name != name {
				continue
			}
			var points []metricdata.DataPoint[int64]
			switch data := m.Data.(type) {
			case metricdata.Sum[int64]:
				points = data.DataPoints
			case metricdata.Gauge[int64]:
				points = data.DataPoints
			}
			for _, point := range points {
				if point.Attributes.Equals(&want) {
					return point.Value, true
				}
			}
		}
	}
	return 0, false
}

// The live servers count the views, the visits and the events as metrics, by site and device or event; the editorial
// server tells the visitors of today from the counts of every replica, those who bounced and those who reached a goal.
func TestTheMetricsTellTheViewsAndTheVisitorsOfToday(t *testing.T) {
	news := &site.Site{
		Name: "news", Hosts: []string{"news.example.org"}, BaseURL: "https://news.example.org",
		Goals: []site.Goal{{Name: "Read a post", Page: "/posts/*"}, {Name: "Newsletter", Event: site.EventSubscribe}},
	}
	bucket, _ := store(t)
	today := news.Day(time.Now())
	fixSalt(t, bucket, today)
	one := &Counter{Store: bucket, Replica: "live-1"}
	two := &Counter{Store: bucket, Replica: "live-2"}
	page := func(target, address, agent, referrer string) *http.Request {
		r := visit(target, address, agent, referrer)
		r.Host = "news.example.org"
		return r
	}
	counted := []struct {
		name       string
		attributes []string
		value      int64
	}{
		{"camus.analytics.views", []string{"camus.site", "news", attrDevice, DeviceDesktop}, 2},
		{"camus.analytics.views", []string{"camus.site", "news", attrDevice, DeviceMobile}, 2},
		{"camus.analytics.visits", []string{"camus.site", "news"}, 3},
		{"camus.analytics.events", []string{"camus.site", "news", attrEvent, site.EventSubscribe}, 1},
	}
	before := make([]int64, len(counted)) // the counters go on from test to test (-count)
	for i, want := range counted {
		before[i], _ = measured(t, want.name, want.attributes...)
	}
	one.Page(page("/", "203.0.113.7", firefox, ""), news, "/")
	two.Page(page("/posts/a", "203.0.113.7", firefox, "https://news.example.org/"), news, "/posts/a")
	one.Page(page("/posts/a", "198.51.100.4", iphone, "https://duckduckgo.com/"), news, "/posts/a")
	two.Page(page("/posts/a", "198.51.100.4", iphone, ""), news, "/posts/a") // again, from a bookmark
	one.Event(page("/letter", "198.51.100.4", iphone, ""), news, site.EventSubscribe, "/letter")
	flush(one)
	flush(two)

	for i, want := range counted {
		if got, _ := measured(t, want.name, want.attributes...); got-before[i] != want.value {
			t.Errorf("%s %v: %d more, want %d", want.name, want.attributes, got-before[i], want.value)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		(&Reader{Store: bucket}).Watch(ctx, time.Hour, func() []*site.Site { return []*site.Site{news} })
	}()
	defer func() { cancel(); <-stopped }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok := measured(t, "camus.analytics.visitors", "camus.site", "news"); ok || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, want := range []struct {
		name       string
		attributes []string
		value      int64
	}{
		{"camus.analytics.visitors", []string{"camus.site", "news"}, 2},
		{"camus.analytics.bounces", []string{"camus.site", "news"}, 1}, // the second went on from no page
		{"camus.analytics.goal.visitors", []string{"camus.site", "news", attrGoal, "Read a post"}, 2},
		{"camus.analytics.goal.visitors", []string{"camus.site", "news", attrGoal, "Newsletter"}, 1},
	} {
		if got, ok := measured(t, want.name, want.attributes...); !ok || got != want.value {
			t.Errorf("%s %v: %d (%v), want %d", want.name, want.attributes, got, ok, want.value)
		}
	}
}

// The visitors of today are those of the day it is in the time zone of each site: shortly before midnight in UTC, those
// of the next day for a site in Berlin, with its goals.
func TestTodayIsTheDayOfEachSite(t *testing.T) {
	sites, err := site.NewRegistry([]site.Site{{
		Name: "lindenhain", Root: "/sites/lindenhain", Hosts: []string{"lindenhain.example"}, Timezone: "Europe/Berlin",
		Goals: []site.Goal{{Name: "Home", Page: "/"}},
	}}, false)
	if err != nil {
		t.Fatal(err)
	}
	lindenhain := sites.Site("lindenhain")
	bucket, _ := store(t)
	now := time.Date(2026, 11, 4, 22, 0, 0, 0, time.UTC) // 23:00 in Berlin
	counter := &Counter{Store: bucket, Replica: "live-1", Now: func() time.Time { return now }}
	view := func(to *site.Site, address string) {
		r := visit("/", address, firefox, "")
		r.Host = site.HostOf(to.BaseURL)
		counter.Page(r, to, "/")
	}
	view(lindenhain, "203.0.113.7") // the 4th in Berlin
	view(blog, "203.0.113.7")
	now = now.Add(90 * time.Minute) // 23:30 UTC, the 5th in Berlin
	view(lindenhain, "198.51.100.4")
	view(lindenhain, "198.51.100.5")
	flush(counter)
	today, err := (&Reader{Store: bucket}).today(context.Background(), []*site.Site{lindenhain, blog}, now)
	if err != nil {
		t.Fatal(err)
	}
	if today.Sites["lindenhain"].Visitors != 2 || today.Sites["blog"].Visitors != 1 || len(today.Sites) != 2 {
		t.Errorf("today: %+v", today.Sites)
	}
	if len(today.Goals) != 1 || today.Goals[0].Site != "lindenhain" || today.Goals[0].Visitors != 2 {
		t.Errorf("the goals of today: %+v", today.Goals)
	}
}

// countingStore counts how often the statistics are listed.
type countingStore struct {
	objectstore.Bucket
	lists atomic.Int64
}

func (c *countingStore) List(ctx context.Context, dir string) ([]objectstore.Entry, error) {
	c.lists.Add(1)
	return c.Bucket.List(ctx, dir)
}

// The editorial server reads the counts of today only when the metrics are collected, at most every interval: where
// nothing collects them, it lists nothing, as a bucket bills every listing.
func TestTheCountsOfTodayAreReadOnlyForTheMetrics(t *testing.T) {
	bucket, _ := store(t)
	counted := &countingStore{Bucket: bucket}
	news := &site.Site{Name: "news"}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		(&Reader{Store: counted}).Watch(ctx, 200*time.Millisecond, func() []*site.Site { return []*site.Site{news} })
	}()
	defer func() { cancel(); <-stopped }()
	time.Sleep(time.Second) // five intervals
	if lists := counted.lists.Load(); lists != 0 {
		t.Errorf("listed %d times while nothing collected the metrics", lists)
	}
	measured(t, "camus.analytics.visitors", "camus.site", "news")
	if counted.lists.Load() == 0 {
		t.Error("a collection of the metrics reads nothing")
	}
	before := counted.lists.Load()
	measured(t, "camus.analytics.visitors", "camus.site", "news")
	if lists := counted.lists.Load() - before; lists != 0 {
		t.Errorf("a second collection within the interval listed %d times", lists)
	}
}
