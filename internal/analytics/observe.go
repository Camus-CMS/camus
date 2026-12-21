package analytics

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/telemetry"
)

// What the statistics tell as metrics (see package telemetry), for Grafana and its alerts. What adds up is counted
// where it happens, by every live server: the views, the visits and the events. The visitors do not add up (one who
// reaches two replicas counts once), so the editorial server tells them, from the counts of every replica (Watch):
// the visitors of each site today, how many of them bounced, and how many reached each goal. Nothing in them names a
// page, a file or a source: the metrics have the sites, the devices, the kinds of events and the goals, so that their
// number stays small.
var (
	meter = otel.Meter("github.com/camus-cms/camus/internal/analytics")

	views = telemetry.Must(meter.Int64Counter("camus.analytics.views",
		metric.WithUnit("{view}"),
		metric.WithDescription("Page views as the visitor statistics count them (a browser's GET of a page, no "+
			"programs), by site and device (desktop, mobile, tablet).")))
	visits = telemetry.Must(meter.Int64Counter("camus.analytics.visits",
		metric.WithUnit("{visit}"),
		metric.WithDescription("Page views that began a visit: their referrer is no page of the site, by site.")))
	events = telemetry.Must(meter.Int64Counter("camus.analytics.events",
		metric.WithUnit("{event}"),
		metric.WithDescription("Files of a site opened through a link, and forms of the visitors taken, by site "+
			"and event (download, subscribe, register, sign-in).")))
	posingRequests = telemetry.Must(meter.Int64Counter("camus.analytics.posing",
		metric.WithUnit("{request}"),
		metric.WithDescription("Requests for pages and files left out of the statistics as programs posing as a "+
			"browser: its User-Agent, but without Accept-Language, or without Sec-Fetch-Mode: navigate where the "+
			"browser sends it, by site. If it rises as the views fall, a proxy in front of the live servers may "+
			"drop these headers.")))
	visitorsToday = telemetry.Must(meter.Int64ObservableGauge("camus.analytics.visitors",
		metric.WithUnit("{visitor}"),
		metric.WithDescription("Visitors of a site today so far, estimated from the counts of every live server; "+
			"from the editorial server, as of its last look, which a collection of the metrics begins where the last "+
			"one is a minute old. Back to 0 when a day begins.")))
	bouncesToday = telemetry.Must(meter.Int64ObservableGauge("camus.analytics.bounces",
		metric.WithUnit("{visitor}"),
		metric.WithDescription("Of the visitors of a site today, those who went on from no page to another; "+
			"divided by camus.analytics.visitors, the bounce rate.")))
	goalVisitors = telemetry.Must(meter.Int64ObservableGauge("camus.analytics.goal.visitors",
		metric.WithUnit("{visitor}"),
		metric.WithDescription("Visitors of a site today who reached one of its goals, by site and goal.")))
)

// The attributes of the metrics besides camus.site.
const (
	attrDevice = "camus.analytics.device"
	attrEvent  = "camus.analytics.event"
	attrGoal   = "camus.analytics.goal"
)

// countView counts a page view and, when it began a visit, the visit in the metrics.
func countView(ctx context.Context, siteName, device string, began bool) {
	at := attribute.String("camus.site", siteName)
	views.Add(ctx, 1, metric.WithAttributes(at, attribute.String(attrDevice, device)))
	if began {
		visits.Add(ctx, 1, metric.WithAttributes(at))
	}
}

// countPosing counts a request left out as posing as a browser in the metrics.
func countPosing(ctx context.Context, siteName string) {
	posingRequests.Add(ctx, 1, metric.WithAttributes(attribute.String("camus.site", siteName)))
}

// countEvent counts an event in the metrics.
func countEvent(ctx context.Context, siteName, kind string) {
	events.Add(ctx, 1, metric.WithAttributes(attribute.String("camus.site", siteName),
		attribute.String(attrEvent, kind)))
}

// Watch tells, until ctx ends, the visitors of each site today, those who bounced and those who reached each goal
// (camus.analytics.visitors, …). It reads the counts of today when the metrics are collected, not by a timer, and at
// most every interval (see watchedToday): where nothing collects them (no OTEL_METRICS_EXPORTER), it reads nothing, as
// a bucket bills every listing. sites are the sites with their goals and time zones, asked for at every read, as they
// change: today is the day it is in the time zone of each, as on the live servers.
func (rd *Reader) Watch(ctx context.Context, interval time.Duration, sites func() []*site.Site) {
	watched := &watchedToday{reader: rd, interval: interval, sites: sites, ctx: ctx}
	registration, err := meter.RegisterCallback(func(_ context.Context, observer metric.Observer) error {
		if report := watched.report(); report != nil {
			observeToday(observer, report)
		}
		return nil
	}, visitorsToday, bouncesToday, goalVisitors)
	if err != nil {
		slog.Warn("opentelemetry", "err", err)
		return
	}
	<-ctx.Done()
	_ = registration.Unregister()
}

// How long a collection of the metrics waits for the counts to be read, where they were read last twice the interval
// ago or never: as long as a request of a live server waits for its release after a rest.
const watchWait = 3 * time.Second

// watchedToday keeps the counts of today as read last for Watch.
type watchedToday struct {
	reader   *Reader
	interval time.Duration
	sites    func() []*site.Site
	ctx      context.Context // that of Watch: a read ends with it

	mu      sync.Mutex
	last    *Report
	readAt  time.Time     // when the last read began; zero: none did
	reading chan struct{} // the read that runs, closed when it ends; nil while none does
}

// report returns the counts as read last. Where they were read an interval ago or longer, it begins a read in the
// background, which the next collection tells; where twice that or never, it waits for the read, watchWait at most.
func (w *watchedToday) report() *Report {
	w.mu.Lock()
	since := time.Since(w.readAt)
	stale := w.readAt.IsZero() || since < 0 || since >= 2*w.interval
	done := w.reading
	if done == nil && (stale || since >= w.interval) {
		done = make(chan struct{})
		w.reading, w.readAt = done, time.Now()
		go w.read(done)
	}
	w.mu.Unlock()
	if stale && done != nil {
		timer := time.NewTimer(watchWait)
		select {
		case <-done:
		case <-timer.C:
		}
		timer.Stop()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.last
}

// read reads the counts of today and closes done.
func (w *watchedToday) read(done chan struct{}) {
	ctx, cancel := context.WithTimeout(w.ctx, time.Minute)
	defer cancel()
	report, err := w.reader.today(ctx, w.sites(), time.Now())
	if err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "the visitor statistics of today cannot be read", "err", err)
	}
	w.mu.Lock()
	if err == nil {
		w.last = report
	}
	w.reading = nil
	w.mu.Unlock()
	close(done)
}

// today reads the counts of the sites on the day it is at now in the time zone of each: a report per day that is
// today for some of them, of those, put together into one of their totals (Report.Sites) and their goals.
func (rd *Reader) today(ctx context.Context, sites []*site.Site, now time.Time) (*Report, error) {
	byDay := map[string]map[string]*site.Site{}
	for _, contentSite := range sites {
		day := contentSite.Day(now)
		if byDay[day] == nil {
			byDay[day] = map[string]*site.Site{}
		}
		byDay[day][contentSite.Name] = contentSite
	}
	today := &Report{Sites: map[string]Totals{}}
	for _, day := range slices.Sorted(maps.Keys(byDay)) {
		on := byDay[day]
		query := Query{
			From: day, To: day, Include: func(name string) bool { return on[name] != nil },
			Goals: map[string][]site.Goal{},
		}
		for name, contentSite := range on {
			if len(contentSite.Goals) > 0 {
				query.Goals[name] = contentSite.Goals
			}
		}
		report, err := rd.Report(ctx, query)
		if err != nil {
			return nil, err
		}
		maps.Copy(today.Sites, report.Sites)
		today.Goals = append(today.Goals, report.Goals...)
	}
	return today, nil
}

// observeToday tells the visitors of a report of one day.
func observeToday(observer metric.Observer, report *Report) {
	for name, totals := range report.Sites {
		at := metric.WithAttributes(attribute.String("camus.site", name))
		observer.ObserveInt64(visitorsToday, int64(totals.Visitors), at)
		observer.ObserveInt64(bouncesToday, int64(totals.Bounced), at)
	}
	for _, goal := range report.Goals {
		observer.ObserveInt64(goalVisitors, int64(goal.Visitors), metric.WithAttributes(
			attribute.String("camus.site", goal.Site), attribute.String(attrGoal, goal.Name)))
	}
}
