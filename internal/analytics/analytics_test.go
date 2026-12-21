package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/site"
)

const (
	firefox = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:132.0) Gecko/20100101 Firefox/132.0"
	iphone  = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) " +
		"Version/18.0 Mobile/15E148 Safari/604.1"
	ipad = "Mozilla/5.0 (iPad; CPU OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 " +
		"Mobile/15E148 Safari/604.1"
	galaxyTab = "Mozilla/5.0 (Linux; Android 14; SM-X710) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36"
	googlebot = "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"
)

var blog = &site.Site{
	Name: "blog", Hosts: []string{"blog.example.org", "*.blog.example.org"},
	BaseURL: "https://blog.example.org",
}

// visit is a request of a browser: from address, with agent, a referrer and a query, and the languages of its reader.
// Over HTTPS (target https://…), a browser that sends Sec-Fetch-Mode needs it set (see posing).
func visit(target, address, agent, referrer string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, target, nil)
	r.Host = "blog.example.org"
	r.RemoteAddr = address + ":51234"
	r.Header.Set("User-Agent", agent)
	r.Header.Set("Accept-Language", "en-GB,en;q=0.9,de;q=0.8")
	if referrer != "" {
		r.Header.Set("Referer", referrer)
	}
	return r
}

func store(t *testing.T) (*objectstore.Dir, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "analytics")
	bucket, err := objectstore.NewDir(dir, objectstore.Group)
	if err != nil {
		t.Fatal(err)
	}
	return bucket, dir
}

// fixSalt gives the days a salt of their own that does not change from run to run, so that the hashes of the
// visitors of a test, and how they fall into the registers of a sketch, are always the same.
func fixSalt(t *testing.T, bucket objectstore.Bucket, days ...string) {
	t.Helper()
	for _, day := range days {
		salt := []byte("a fixed salt for " + day + " ........")
		if err := bucket.Put(context.Background(), saltsDir+"/"+day, salt); err != nil {
			t.Fatal(err)
		}
	}
}

func at(day string) func() time.Time {
	return func() time.Time {
		parsed, _ := time.ParseInLocation(time.DateOnly, day, time.UTC)
		return parsed.Add(12 * time.Hour)
	}
}

// hashOf is a hash as that of a visitor: well spread (splitmix64).
func hashOf(i int) uint64 {
	x := uint64(i) + 0x9E3779B97F4A7C15
	x = (x ^ x>>30) * 0xBF58476D1CE4E5B9
	x = (x ^ x>>27) * 0x94D049BB133111EB
	return x ^ x>>31
}

func flush(c *Counter) { c.flush() }

// A sketch counts few visitors exactly, and many within a few percent; two sketches merge into the one of both.
func TestTheSketchEstimatesHowManyDifferentHashes(t *testing.T) {
	var few Sketch
	for i := range 3 {
		few.Add(hashOf(i))
		few.Add(hashOf(i)) // the same visitor again
	}
	if got := few.Estimate(); got != 3 {
		t.Errorf("3 visitors: %d", got)
	}
	var many, more Sketch
	for i := range 20000 {
		many.Add(hashOf(i))
		if i >= 10000 {
			more.Add(hashOf(i + 10000))
		}
	}
	many.Merge(&more)
	if got := many.Estimate(); math.Abs(float64(got)-30000)/30000 > 0.05 {
		t.Errorf("30000 visitors: %d", got)
	}
	data, err := json.Marshal(&many)
	if err != nil {
		t.Fatal(err)
	}
	var back Sketch
	if err := json.Unmarshal(data, &back); err != nil || back.Estimate() != many.Estimate() {
		t.Errorf("the sketch does not come back: %v", err)
	}
	if err := json.Unmarshal([]byte(`"AAAA"`), &back); err == nil {
		t.Error("a sketch of 3 registers is taken")
	}
	if (*Sketch)(nil).Estimate() != 0 {
		t.Error("no sketch, but visitors")
	}
}

// A view of a page is counted with the visitor, where they came from and their device; a program, a prefetch and
// anything but a GET are not, and neither is anything that points to a person: no address, no User-Agent, no hash.
func TestAPageViewIsCountedWithoutThePerson(t *testing.T) {
	bucket, dir := store(t)
	fixSalt(t, bucket, "2026-11-04")
	counter := &Counter{Store: bucket, Replica: "live-1", Now: at("2026-11-04")}
	counter.Page(visit("/", "203.0.113.7", firefox, "https://www.google.com/search?q=camus"), blog, "/")
	counter.Page(visit("/posts/a", "203.0.113.7", firefox, "https://blog.example.org/"), blog, "/posts/a")
	counter.Page(visit("/posts/a?utm_source=Newsletter&utm_campaign=Herbst+2026", "198.51.100.4", iphone, ""), blog,
		"/posts/a")
	counter.Page(visit("/posts/a?utm_source=max@example.org", "198.51.100.5", ipad, "https://www.blog.example.org/"),
		blog, "/posts/a")
	counter.Page(visit("/posts/b", "198.51.100.6", galaxyTab, "https://news.blog.example.org/x"), blog, "/posts/b")
	counter.NotFound(visit("/old", "198.51.100.6", galaxyTab, ""), blog, "/old")

	counter.Page(visit("/", "192.0.2.1", googlebot, ""), blog, "/")    // a program
	counter.Page(visit("/", "192.0.2.2", "curl/8.7.1", ""), blog, "/") // a program
	prefetch := visit("/posts/c", "192.0.2.3", firefox, "")            // fetched ahead
	prefetch.Header.Set("Sec-Purpose", "prefetch;prerender")
	counter.Page(prefetch, blog, "/posts/c")
	post := visit("/posts/a", "192.0.2.4", firefox, "") // a form sent
	post.Method = http.MethodPost
	counter.Page(post, blog, "/posts/a")
	counter.NotFound(visit("/wp-login.php", "192.0.2.5", googlebot, ""), blog, "/wp-login.php") // a program
	flush(counter)

	data, err := os.ReadFile(filepath.Join(dir, "2026-11-04", "live-1.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, personal := range []string{"203.0.113", "198.51.100", "Firefox", "iPhone", "example.org", "max@", "google.com/"} {
		if strings.Contains(string(data), personal) {
			t.Errorf("%q is written down: %s", personal, data)
		}
	}
	var sites map[string]*SiteCounts
	if err := json.Unmarshal(data, &sites); err != nil {
		t.Fatal(err)
	}
	got := sites["blog"]
	if got == nil || got.Views != 5 || got.Visitors.Estimate() != 4 {
		t.Fatalf("the counts: %+v", got)
	}
	// from Google and from the newsletter a visit began; the others came from pages of the site (a host of it, with
	// or without www.), and their visitors went on, but for the one from the newsletter
	if got.Visits != 2 || got.Onward.Estimate() != 3 {
		t.Errorf("%d visits, %d visitors went on", got.Visits, got.Onward.Estimate())
	}
	views, entries, onward := map[string]int{}, map[string]int{}, map[string]int{}
	for at, page := range got.Pages {
		views[at], entries[at], onward[at] = page.Views, page.Entries, page.Onward
	}
	if fmt.Sprint(entries) != "map[/:1 /posts/a:1 /posts/b:0 /x:0]" || fmt.Sprint(onward) != "map[/:2 /posts/a:0 /posts/b:0 /x:1]" ||
		got.Pages["/posts/a"].Visitors.Estimate() != 3 {
		t.Errorf("the visits of the pages: entries %v, onward %v", entries, onward)
	}
	want := map[string]map[string]int{
		"pages":     {"/": 1, "/posts/a": 3, "/posts/b": 1, "/x": 0},
		"sources":   {"google.com": 1, "newsletter": 1},
		"campaigns": {"herbst 2026": 1},
		"devices":   {DeviceDesktop: 2, DeviceMobile: 1, DeviceTablet: 2},
		"not_found": {"/old": 1},
	}
	for list, counts := range map[string]map[string]int{
		"pages": views, "sources": got.Sources, "campaigns": got.Campaigns, "devices": got.Devices,
		"not_found": got.NotFound,
	} {
		if fmt.Sprint(counts) != fmt.Sprint(want[list]) {
			t.Errorf("%s: %v, want %v", list, counts, want[list])
		}
	}
}

// A program that poses as a browser by its User-Agent alone is not counted: a request without the languages of a
// reader, or one of Chrome or Firefox over HTTPS without Sec-Fetch-Mode: navigate. Safari and the browsers of iOS need
// not send it, nor any browser over plain HTTP, nor Chrome before version 76 (the old Edge). Each request left out
// counts in camus.analytics.posing; an image a page shows is no request to leave out.
func TestProgramsPosingAsBrowsersAreNotCounted(t *testing.T) {
	const (
		chrome = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) " +
			"Chrome/131.0.0.0 Safari/537.36"
		oldEdge = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) " +
			"Chrome/70.0.3538.102 Safari/537.36 Edge/18.19041"
		chromeOnIOS = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) " +
			"CriOS/131.0.6778.73 Mobile/15E148 Safari/604.1"
		secure = "https://blog.example.org"
	)
	bucket, dir := store(t)
	fixSalt(t, bucket, "2026-11-04")
	counter := &Counter{Store: bucket, Replica: "live-1", Now: at("2026-11-04")}
	// request is a visit to target with headers (name, value, …; no value: the header is left out)
	request := func(target, agent string, headers ...string) *http.Request {
		r := visit(target, "203.0.113.7", agent, "")
		for i := 0; i+1 < len(headers); i += 2 {
			if headers[i+1] == "" {
				r.Header.Del(headers[i])
			} else {
				r.Header.Set(headers[i], headers[i+1])
			}
		}
		return r
	}
	before, _ := measured(t, "camus.analytics.posing", "camus.site", "blog")

	for _, view := range []struct {
		page    string
		request *http.Request
	}{
		{"/counted/chrome", request(secure+"/", chrome, "Sec-Fetch-Mode", "navigate")},
		{"/counted/plain-http", request("/", chrome)},
		{"/counted/safari", request(secure+"/", iphone)},
		{"/counted/chrome-on-ios", request(secure+"/", chromeOnIOS)},
		{"/counted/old-edge", request(secure+"/", oldEdge)},
		{"/posing/chrome", request(secure+"/", chrome)},
		{"/posing/firefox", request(secure+"/", firefox)},
		{"/posing/behind-a-proxy", request("/", chrome, "X-Forwarded-Proto", "https")},
		{"/posing/fetched-by-a-script", request(secure+"/", chrome, "Sec-Fetch-Mode", "cors")},
		{"/posing/no-languages", request("/", firefox, "Accept-Language", "")},
		{"/posing/no-languages-safari", request(secure+"/", iphone, "Accept-Language", "", "Sec-Fetch-Mode", "navigate")},
	} {
		counter.Page(view.request, blog, view.page)
	}
	counter.NotFound(request(secure+"/wp-login.php", chrome), blog, "/wp-login.php")
	counter.Download(request(secure+"/files/program.pdf", chrome), blog, "/files/program.pdf")
	counter.Download(request(secure+"/files/logo.png", chrome, "Sec-Fetch-Dest", "image", "Sec-Fetch-Mode", "no-cors"),
		blog, "/files/logo.png") // shown by a page: neither counted nor posing
	counter.Page(request(secure+"/", googlebot), blog, "/googlebot") // a program that says so
	flush(counter)

	data, err := os.ReadFile(filepath.Join(dir, "2026-11-04", "live-1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var sites map[string]*SiteCounts
	if err := json.Unmarshal(data, &sites); err != nil {
		t.Fatal(err)
	}
	got := sites["blog"]
	var pages []string
	for at := range got.Pages {
		pages = append(pages, at)
	}
	slices.Sort(pages)
	want := "[/counted/chrome /counted/chrome-on-ios /counted/old-edge /counted/plain-http /counted/safari]"
	if fmt.Sprint(pages) != want || got.Views != 5 || len(got.NotFound) != 0 || len(got.Events) != 0 {
		t.Errorf("counted: %v (%d views), not found %v, events %v; want %s", pages, got.Views, got.NotFound, got.Events,
			want)
	}
	if after, _ := measured(t, "camus.analytics.posing", "camus.site", "blog"); after-before != 8 {
		t.Errorf("%d requests left out as posing, want 8", after-before)
	}
}

// A replica that ends (an autoscaler takes its pod away, a rollout replaces it) writes what it counted since it last
// wrote, not only every interval.
func TestAReplicaThatEndsWritesWhatItCounted(t *testing.T) {
	bucket, _ := store(t)
	counter := &Counter{Store: bucket, Replica: "live-3", Now: at("2026-11-04")}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		counter.Run(ctx, time.Hour)
		close(ended)
	}()
	counter.Page(visit("/", "203.0.113.7", firefox, ""), blog, "/")
	cancel()
	<-ended
	report, err := (&Reader{Store: bucket}).Report(t.Context(), Query{From: "2026-11-04", To: "2026-11-04"})
	if err != nil {
		t.Fatal(err)
	}
	if report.Views != 1 {
		t.Errorf("what the replica counted before it ended: %d views", report.Views)
	}
}

// Every replica takes the salt of the day the first one made, so that a visitor whose requests reach two of them
// counts once; a restart takes up what was counted. The salt of a day is deleted once the day is over, the days past
// Keep as well.
func TestTheReplicasShareTheSaltOfTheDay(t *testing.T) {
	bucket, dir := store(t)
	one := &Counter{Store: bucket, Replica: "live-1", Now: at("2026-11-04")}
	two := &Counter{Store: bucket, Replica: "live-2", Now: at("2026-11-04")}
	one.Page(visit("/", "203.0.113.7", firefox, ""), blog, "/")
	two.Page(visit("/posts/a", "203.0.113.7", firefox, ""), blog, "/posts/a")
	two.Page(visit("/posts/a", "203.0.113.8", firefox, ""), blog, "/posts/a")
	flush(one)
	flush(two)
	reader := &Reader{Store: bucket}
	report, err := reader.Report(context.Background(), Query{From: "2026-11-04", To: "2026-11-04"})
	if err != nil {
		t.Fatal(err)
	}
	if report.Views != 3 || report.Visitors != 2 {
		t.Errorf("two replicas: %d views by %d visitors", report.Views, report.Visitors)
	}

	again := &Counter{Store: bucket, Replica: "live-1", Now: at("2026-11-04")} // live-1 restarted
	again.Page(visit("/", "203.0.113.7", firefox, ""), blog, "/")
	flush(again)
	report, _ = reader.Report(context.Background(), Query{From: "2026-11-04", To: "2026-11-04"})
	if report.Views != 4 || report.Visitors != 2 || report.Sites["blog"].Views != 4 {
		t.Errorf("after a restart: %+v", report.Totals)
	}

	if err := os.MkdirAll(filepath.Join(dir, "2026-07-01"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2026-07-01", "live-1.json"), []byte(`{}`), 0o640); err != nil {
		t.Fatal(err)
	}
	next := &Counter{Store: bucket, Replica: "live-1", Now: at("2026-11-05"), Keep: 90}
	next.Page(visit("/", "203.0.113.7", firefox, ""), blog, "/")
	next.prune(t.Context())
	if _, err := os.Stat(filepath.Join(dir, saltsDir, "2026-11-04")); !os.IsNotExist(err) {
		t.Errorf("the salt of the day before is kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, saltsDir, "2026-11-05")); err != nil {
		t.Errorf("the salt of today is gone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "2026-07-01")); !os.IsNotExist(err) {
		t.Errorf("a day past Keep is kept: %v", err)
	}
	if !bytesDiffer(one.salts["2026-11-04"], next.salts["2026-11-05"]) {
		t.Error("two days have the same salt")
	}
}

func bytesDiffer(a, b []byte) bool { return string(a) != string(b) }

// A site counts on the day it is in its time zone, with the salt of that day there: at 23:30 UTC a site in Berlin has
// its next day already, with a salt of its own, which is deleted once the day is over in Berlin; the salt of a site in
// UTC, once it is over there. The days are those of the report.
func TestADayIsOneOfTheTimeZoneOfItsSite(t *testing.T) {
	sites, err := site.NewRegistry([]site.Site{{
		Name: "lindenhain", Root: "/sites/lindenhain", Hosts: []string{"lindenhain.example"}, Timezone: "Europe/Berlin",
	}}, false)
	if err != nil {
		t.Fatal(err)
	}
	lindenhain := sites.Site("lindenhain")
	bucket, dir := store(t)
	now := time.Date(2026, 11, 4, 23, 30, 0, 0, time.UTC) // 00:30 on the 5th in Berlin
	counter := &Counter{Store: bucket, Replica: "live-1", Now: func() time.Time { return now }}
	view := func(to *site.Site, address string) {
		r := visit("/", address, firefox, "")
		r.Host = site.HostOf(to.BaseURL)
		counter.Page(r, to, "/")
	}
	view(lindenhain, "203.0.113.7")
	view(blog, "203.0.113.7")
	now = now.Add(20 * time.Minute) // 23:50 UTC
	view(lindenhain, "203.0.113.7")
	now = now.Add(20 * time.Minute) // 00:10 UTC: the 5th in UTC as well
	view(blog, "198.51.100.4")
	view(lindenhain, "198.51.100.4")
	flush(counter)

	reader := &Reader{Store: bucket}
	for day, want := range map[string]map[string]Totals{
		"2026-11-04": {"blog": {Views: 1, Visits: 1, Visitors: 1, Bounced: 1}},
		"2026-11-05": {
			"blog":       {Views: 1, Visits: 1, Visitors: 1, Bounced: 1},
			"lindenhain": {Views: 3, Visits: 3, Visitors: 2, Bounced: 2},
		},
	} {
		report, err := reader.Report(context.Background(), Query{From: day, To: day})
		if err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(report.Sites, want) {
			t.Errorf("%s: %+v, want %+v", day, report.Sites, want)
		}
	}
	salts := func() []string {
		entries, _ := bucket.List(context.Background(), saltsDir)
		var names []string
		for _, entry := range entries {
			names = append(names, entry.Name)
		}
		return names
	}
	counter.prune(t.Context())
	if got := salts(); !slices.Equal(got, []string{"2026-11-05", "2026-11-05.Europe.Berlin"}) {
		t.Errorf("the salts at 00:10 UTC: %v", got)
	}
	now = time.Date(2026, 11, 5, 23, 30, 0, 0, time.UTC) // the 6th in Berlin, the 5th in UTC
	counter.prune(t.Context())
	counter.forget()
	if got := salts(); !slices.Equal(got, []string{"2026-11-05"}) {
		t.Errorf("the salts at 23:30 UTC: %v", got)
	}
	if _, kept := counter.salts["2026-11-05.Europe.Berlin"]; kept || len(counter.salts) != 1 {
		t.Errorf("forgotten in memory: %d salts, %v", len(counter.salts), counter.stays)
	}
	if _, err := os.Stat(filepath.Join(dir, "2026-11-04", "live-1.json")); err != nil {
		t.Errorf("the day in UTC: %v", err)
	}

	for key, want := range map[string]bool{
		"2026-11-04":                     true,
		"2026-11-05":                     false,
		"2026-11-05.Europe.Berlin":       true,
		"2026-11-05.America.Los_Angeles": false,
		"2026-11-05.Mars.Olympus_Mons":   false, // unknown: over once the day is over in UTC−12
		"2026-11-04.Mars.Olympus_Mons":   true,
		"notes":                          false,
	} {
		if got := saltOver(key, now); got != want {
			t.Errorf("salt %s over: %v", key, got)
		}
	}
	if key := saltKey("2026-11-05", lindenhain.Location()); key != "2026-11-05.Europe.Berlin" {
		t.Errorf("the key in Berlin: %s", key)
	}
}

// countingBucket counts the objects read from a bucket.
type countingBucket struct {
	objectstore.Bucket
	gets int
}

func (b *countingBucket) Get(ctx context.Context, key string) (*objectstore.Object, error) {
	b.gets++
	return b.Bucket.Get(ctx, key)
}

// A store counts time coarsely (S3 in whole seconds, Linux in ticks of a few milliseconds): a replica can write its
// counts again under the same time, as long as before. A report read soon after a write reads the object again all the
// same; one read long after it reads it once.
func TestTheReportReadsAgainWhatWasWrittenInTheSameTick(t *testing.T) {
	dirBucket, dir := store(t)
	bucket := &countingBucket{Bucket: dirBucket}
	write := func(views int, modTime time.Time) {
		t.Helper()
		data := fmt.Appendf(nil, `{"blog":{"views":%d}}`, views)
		if err := bucket.Put(context.Background(), "2026-11-04/live-1.json", data); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "2026-11-04", "live-1.json")
		if err := os.Chtimes(file, modTime, modTime); err != nil {
			t.Fatal(err)
		}
	}
	reader := &Reader{Store: bucket}
	views := func() int {
		t.Helper()
		report, err := reader.Report(context.Background(), Query{From: "2026-11-04", To: "2026-11-04"})
		if err != nil {
			t.Fatal(err)
		}
		return report.Views
	}

	second := time.Now().Truncate(time.Second)
	write(1, second)
	if got := views(); got != 1 {
		t.Fatalf("written: %d views", got)
	}
	write(2, second)
	if got := views(); got != 2 {
		t.Errorf("written again in the same second: %d views", got)
	}

	write(3, second.Add(-time.Hour))
	views()
	before := bucket.gets
	if got := views(); got != 3 || bucket.gets != before {
		t.Errorf("written an hour ago: %d views, read %d times more", got, bucket.gets-before)
	}
}

// The report sums up the days asked for: each day of them (also one without a visit), the visitors day by day, the
// pages, sources and addresses counted most, the sites it may include, and the views of one page day by day.
func TestTheReportSumsUpTheDays(t *testing.T) {
	bucket, _ := store(t)
	fixSalt(t, bucket, "2026-11-01", "2026-11-03")
	demo := &site.Site{Name: "demo", Hosts: []string{"demo.example.org"}}
	for _, day := range []string{"2026-11-01", "2026-11-03"} {
		counter := &Counter{Store: bucket, Replica: "live-1", Now: at(day)}
		counter.Page(visit("/", "203.0.113.7", firefox, "https://duckduckgo.com/"), blog, "/")
		counter.Page(visit("/posts/a", "203.0.113.7", firefox, ""), blog, "/posts/a")
		counter.Page(visit("/posts/a", "203.0.113.9", iphone, ""), blog, "/posts/a")
		counter.Page(visit("/", "203.0.113.7", firefox, ""), demo, "/")
		counter.NotFound(visit("/gone", "203.0.113.7", firefox, ""), blog, "/gone")
		flush(counter)
	}
	reader := &Reader{Store: bucket}
	report, err := reader.Report(context.Background(), Query{
		From: "2026-11-01", To: "2026-11-03", Include: func(name string) bool { return name == "blog" },
		Site: "blog", Page: "/posts/a",
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Views != 6 || report.Visitors != 4 || len(report.ByDay) != 3 || report.ByDay[1].Views != 0 ||
		report.ByDay[2].Visitors != 2 {
		t.Errorf("the days: %+v %+v", report.Totals, report.ByDay)
	}
	posts := PageCount{
		Site: "blog", Path: "/posts/a", Views: 4, Visitors: 4, Entries: 4, Exits: 4, EntryVisitors: 4, Bounced: 4,
	}
	if len(report.Pages) != 2 || report.Pages[0] != posts {
		t.Errorf("the pages: %+v", report.Pages)
	}
	if len(report.Sources) != 1 || report.Sources[0] != (Count{Name: "duckduckgo.com", Views: 2}) {
		t.Errorf("the sources: %+v", report.Sources)
	}
	if len(report.NotFound) != 1 || report.NotFound[0].Views != 2 || report.Devices[DeviceMobile] != 2 {
		t.Errorf("the addresses: %+v, the devices: %v", report.NotFound, report.Devices)
	}
	if _, ok := report.Sites["demo"]; ok {
		t.Errorf("a site left out is reported: %v", report.Sites)
	}
	page := report.Page
	if page == nil || page.PageCount != posts || len(page.ByDay) != 3 || page.ByDay[0].Views != 2 ||
		page.ByDay[0].Visitors != 2 || page.ByDay[1].Views != 0 {
		t.Errorf("the page: %+v", page)
	}
	if again, _ := reader.Report(context.Background(), Query{From: "2026-11-01", To: "2026-11-03"}); again.Views != 8 {
		t.Errorf("every site: %d views", again.Views)
	}
	nothing, _ := store(t) // a directory that is not there yet
	empty, err := (&Reader{Store: nothing}).Report(context.Background(), Query{From: "2026-11-01", To: "2026-11-02"})
	if err != nil || empty.Views != 0 || len(empty.ByDay) != 2 {
		t.Errorf("nothing stored: %+v, %v", empty, err)
	}
}

// A day keeps a limited number of pages, addresses, sources and campaigns; what comes later is counted without its
// name.
func TestAFullListCountsBeyond(t *testing.T) {
	counts := &SiteCounts{}
	for i := range maxNotFound + 3 {
		counts.add(&counts.NotFound, fmt.Sprintf("/x%d", i), maxNotFound, listNotFound)
	}
	counts.add(&counts.NotFound, "/x1", maxNotFound, listNotFound) // a known one still counts
	if len(counts.NotFound) != maxNotFound || counts.Beyond[listNotFound] != 3 || counts.NotFound["/x1"] != 2 {
		t.Errorf("%d addresses, %v beyond", len(counts.NotFound), counts.Beyond)
	}
	if got := cut(strings.Repeat("ä", maxName+10)); len([]rune(got)) != maxName {
		t.Errorf("cut to %d letters", len([]rune(got)))
	}
}

// A sketch that saw few hashes keeps only the registers they reached, and all of them once those would take more
// room; either way it counts the same, merges with the other kind, and is written and read back.
func TestASketchOfFewVisitorsIsSmall(t *testing.T) {
	var few, many Sketch
	for i := range 40 {
		few.Add(hashOf(i))
	}
	for i := range 3000 {
		many.Add(hashOf(i + 1000))
	}
	if few.dense != nil || many.dense == nil {
		t.Fatalf("sparse %v, dense %v", few.dense == nil, many.dense != nil)
	}
	data, err := json.Marshal(&few)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > 4*40+2 { // base64 of 3 bytes for each register reached, in quotes
		t.Errorf("a sketch of 40 visitors takes %d bytes", len(data))
	}
	var back Sketch
	if err := json.Unmarshal(data, &back); err != nil || back.Estimate() != few.Estimate() || few.Estimate() != 40 {
		t.Errorf("the sparse sketch: %d, back %d, %v", few.Estimate(), back.Estimate(), err)
	}
	var both Sketch
	both.Merge(&few)
	both.Merge(&few) // the same visitors again
	if both.Estimate() != 40 || both.dense != nil {
		t.Errorf("merged with itself: %d", both.Estimate())
	}
	both.Merge(&many)
	if got := both.Estimate(); math.Abs(float64(got)-3040)/3040 > 0.05 {
		t.Errorf("40 and 3000 visitors: %d", got)
	}
	var other Sketch
	other.Merge(&many)
	other.Merge(&few)
	if other.Estimate() != both.Estimate() {
		t.Errorf("the order of merging counts: %d and %d", other.Estimate(), both.Estimate())
	}
	for _, wrong := range []string{`"AAAA"`, `"AAAAAAAA"`, `"//////8="`} { // 3 bytes of rank 0, two of index 0, …
		if err := json.Unmarshal([]byte(wrong), &back); err == nil {
			t.Errorf("%s is taken", wrong)
		}
	}
	if err := json.Unmarshal([]byte(`""`), &back); err != nil || back.Estimate() != 0 {
		t.Errorf("an empty sketch: %v", err)
	}
}

// A visit begins where a visitor came from elsewhere, and ends at the page from which they went on to no other: it
// holds as well when the views of a visitor reach different replicas, which share nothing but the salt. A page counts
// the visitors who came to the site on it and went on to no other page (bounced); the time a page was looked at the
// replicas cannot tell, as each view of Ada reaches another one.
func TestVisitsBeginAndEndWithoutKeepingTheVisitor(t *testing.T) {
	bucket, _ := store(t)
	fixSalt(t, bucket, "2026-11-04")
	one := &Counter{Store: bucket, Replica: "live-1", Now: at("2026-11-04")}
	two := &Counter{Store: bucket, Replica: "live-2", Now: at("2026-11-04")}
	const site = "https://blog.example.org"
	// Ada comes from a search engine and reads two posts, each view at another replica
	one.Page(visit("/", "203.0.113.7", firefox, "https://duckduckgo.com/"), blog, "/")
	two.Page(visit("/posts/a", "203.0.113.7", firefox, site+"/"), blog, "/posts/a")
	one.Page(visit("/posts/b", "203.0.113.7", firefox, site+"/posts/a?page=2"), blog, "/posts/b")
	// Bert opens a post from a bookmark and leaves; Clara comes to the home page and leaves
	two.Page(visit("/posts/a", "198.51.100.4", iphone, ""), blog, "/posts/a")
	one.Page(visit("/", "198.51.100.5", ipad, "https://mastodon.social/@camus"), blog, "/")
	flush(one)
	flush(two)
	report, err := (&Reader{Store: bucket}).Report(context.Background(), Query{From: "2026-11-04", To: "2026-11-04"})
	if err != nil {
		t.Fatal(err)
	}
	if want := (Totals{Views: 5, Visits: 3, Visitors: 3, Bounced: 2}); report.Totals != want {
		t.Errorf("the totals: %+v, want %+v", report.Totals, want)
	}
	pages := map[string]PageCount{}
	for _, page := range report.Pages {
		pages[page.Path] = page
	}
	for at, want := range map[string]PageCount{
		"/": {
			Site: "blog", Path: "/", Views: 2, Visitors: 2, Entries: 2, Exits: 1, EntryVisitors: 2, Bounced: 1,
		},
		"/posts/a": {
			Site: "blog", Path: "/posts/a", Views: 2, Visitors: 2, Entries: 1, Exits: 1, EntryVisitors: 1, Bounced: 1,
		},
		"/posts/b": {Site: "blog", Path: "/posts/b", Views: 1, Visitors: 1, Exits: 1},
	} {
		if pages[at] != want {
			t.Errorf("%s: %+v, want %+v", at, pages[at], want)
		}
	}
	if len(report.Entries) != 2 || report.Entries[0].Path != "/" || len(report.Exits) != 3 {
		t.Errorf("the entries %+v, the exits %+v", report.Entries, report.Exits)
	}
}

// How long a page was looked at is the time until the visitor went on from it to the next page, on the same server
// and within maxStay: not from a page they got before the last one (another tab), not after a longer while, and the
// page a visit ended with tells none. A new day, and maxStay after their last view, forget the visitor.
func TestHowLongAPageIsLookedAt(t *testing.T) {
	bucket, _ := store(t)
	fixSalt(t, bucket, "2026-11-04", "2026-11-05")
	now := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	counter := &Counter{Store: bucket, Replica: "live-1", Now: func() time.Time { return now }}
	const site = "https://blog.example.org"
	view := func(after time.Duration, target, address, agent, referrer string) {
		now = now.Add(after)
		counter.Page(visit(target, address, agent, referrer), blog, target)
	}
	view(0, "/", "203.0.113.7", firefox, "https://duckduckgo.com/")           // Ada comes
	view(40*time.Second, "/posts/a", "203.0.113.7", firefox, site+"/")        // after 40 s on /
	view(20*time.Second, "/posts/a", "198.51.100.4", iphone, "")              // Bert comes
	view(10*time.Second, "/posts/b", "198.51.100.4", iphone, site+"/")        // from / in another tab: no time
	view(90*time.Second, "/posts/b", "203.0.113.7", firefox, site+"/posts/a") // after 120 s on /posts/a
	view(31*time.Minute, "/", "203.0.113.7", firefox, site+"/posts/b")        // longer than maxStay: no time
	flush(counter)
	report, err := (&Reader{Store: bucket}).Report(context.Background(), Query{
		From: "2026-11-04", To: "2026-11-04", Site: "blog", Page: "/posts/a",
	})
	if err != nil {
		t.Fatal(err)
	}
	pages := map[string]PageCount{}
	for _, page := range report.Pages {
		pages[page.Path] = page
	}
	if pages["/"].Seconds != 40 || pages["/"].Stays != 1 || pages["/posts/a"].Seconds != 120 ||
		pages["/posts/a"].Stays != 1 || pages["/posts/b"].Stays != 0 {
		t.Errorf("the times: %+v", pages)
	}
	if report.Seconds != 80 || report.Stays != 2 || report.Page.Seconds != 120 || report.Page.Stays != 1 {
		t.Errorf("on average %d s of %d views, the page %+v", report.Seconds, report.Stays, report.Page.PageCount)
	}
	if len(counter.stays) != 2 {
		t.Errorf("kept: %v", counter.stays)
	}
	now = now.Add(maxStay + time.Second)
	counter.forget()
	if len(counter.stays) != 0 {
		t.Errorf("kept after maxStay: %v", counter.stays)
	}
	view(0, "/", "203.0.113.7", firefox, "")
	now = time.Date(2026, 11, 5, 0, 0, 1, 0, time.UTC)
	counter.Page(visit("/posts/a", "203.0.113.7", firefox, site+"/"), blog, "/posts/a")
	counter.forget() // the salt of the day before is over, and the visitors of its hashes with it
	if len(counter.stays) != 1 || len(counter.salts) != 1 {
		t.Errorf("kept into the next day: %v %d salts", counter.stays, len(counter.salts))
	}
}

// On the hosts of a further language of a site (lindenhain-en.example for /en), the page a view came from is the one in the
// folder of the language: /about there is /en/about, which the visitor went on from and looked at, and those hosts
// are no source.
func TestTheHostsOfALanguageCountInItsFolder(t *testing.T) {
	bucket, _ := store(t)
	fixSalt(t, bucket, "2026-11-04")
	now := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	counter := &Counter{Store: bucket, Replica: "live-1", Now: func() time.Time { return now }}
	lindenhain := &site.Site{
		Name: "lindenhain", Hosts: []string{"lindenhain.example"}, BaseURL: "https://lindenhain.example",
		LanguageHosts: map[string]site.LanguageHost{
			"en": {Hosts: []string{"lindenhain-en.example", "www.lindenhain-en.example"}, BaseURL: "https://lindenhain-en.example"},
		},
	}
	view := func(after time.Duration, host, target, counted, referrer string) {
		now = now.Add(after)
		r := visit(target, "203.0.113.7", firefox, referrer)
		r.Host = host
		counter.Page(r, lindenhain, counted)
	}
	view(0, "lindenhain-en.example", "/", "/en", "https://duckduckgo.com/")
	view(30*time.Second, "lindenhain-en.example", "/about", "/en/about", "https://www.lindenhain-en.example/")
	view(20*time.Second, "lindenhain.example", "/ueber", "/ueber", "https://lindenhain-en.example/about") // to the other language
	flush(counter)
	report, err := (&Reader{Store: bucket}).Report(context.Background(), Query{From: "2026-11-04", To: "2026-11-04"})
	if err != nil {
		t.Fatal(err)
	}
	pages := map[string]PageCount{}
	for _, page := range report.Pages {
		pages[page.Path] = page
	}
	for at, want := range map[string]PageCount{
		"/en": {
			Site: "lindenhain", Path: "/en", Views: 1, Visitors: 1, Entries: 1, EntryVisitors: 1, Seconds: 30, Stays: 1,
		},
		"/en/about": {Site: "lindenhain", Path: "/en/about", Views: 1, Visitors: 1, Seconds: 20, Stays: 1},
		"/ueber":    {Site: "lindenhain", Path: "/ueber", Views: 1, Visitors: 1, Exits: 1},
	} {
		if pages[at] != want {
			t.Errorf("%s: %+v, want %+v", at, pages[at], want)
		}
	}
	if len(pages) != 3 || len(report.Sources) != 1 || report.Sources[0].Name != "duckduckgo.com" {
		t.Errorf("the pages %v, the sources %+v", pages, report.Sources)
	}
}

// A file that a visitor opens counts as a download, one a page shows or a part of one does not; the forms count as
// events. A goal counts the visitors who reached any of its pages or events, each once a day.
func TestEventsAndGoals(t *testing.T) {
	bucket, _ := store(t)
	fixSalt(t, bucket, "2026-11-04")
	counter := &Counter{Store: bucket, Replica: "live-1", Now: at("2026-11-04")}
	file := func(address, dest, mode, part string) *http.Request {
		r := visit("/files/program-2026.pdf", address, firefox, "https://blog.example.org/events")
		if dest != "" {
			r.Header.Set("Sec-Fetch-Dest", dest)
			r.Header.Set("Sec-Fetch-Mode", mode)
		}
		if part != "" {
			r.Header.Set("Range", part)
		}
		return r
	}
	counter.Download(file("203.0.113.7", "document", "navigate", ""), blog, "/files/program-2026.pdf")
	counter.Download(file("203.0.113.8", "empty", "navigate", ""), blog, "/files/program-2026.pdf") // download
	counter.Download(file("203.0.113.9", "", "", "bytes=0-"), blog, "/files/program-2026.pdf")      // says nothing
	counter.Download(file("203.0.113.7", "document", "navigate", "bytes=1024-"), blog, "/files/program-2026.pdf")
	counter.Download(file("203.0.113.7", "iframe", "navigate", ""), blog, "/files/program-2026.pdf") // in a page
	counter.Download(file("203.0.113.7", "", "", ""), blog, "/files/logo.png")                       // an image
	counter.Download(file("203.0.113.7", "image", "no-cors", ""), blog, "/files/program.png")
	bot := file("192.0.2.1", "", "", "")
	bot.Header.Set("User-Agent", googlebot)
	counter.Download(bot, blog, "/files/program-2026.pdf")

	subscribe := visit("/news", "203.0.113.7", firefox, "https://blog.example.org/news")
	subscribe.Method = http.MethodGet // the form, as the page answers it
	counter.Event(subscribe, blog, site.EventSubscribe, "/news")
	counter.Page(visit("/events", "203.0.113.7", firefox, ""), blog, "/events")
	counter.Page(visit("/events/concert", "203.0.113.7", firefox, ""), blog, "/events/concert")
	counter.Page(visit("/events/concert", "198.51.100.4", iphone, ""), blog, "/events/concert")
	flush(counter)

	report, err := (&Reader{Store: bucket}).Report(context.Background(), Query{
		From: "2026-11-04", To: "2026-11-04",
		Goals: map[string][]site.Goal{"blog": {
			{Name: "Events", Page: "/events/*"},
			{Name: "Program", Event: site.EventDownload, Path: "/files/program*"},
			{Name: "Newsletter", Event: site.EventSubscribe},
			{Name: "Nothing", Page: "/tickets/thanks"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	events := fmt.Sprint(report.Events)
	if events != "[{blog download /files/program-2026.pdf 3 3} {blog subscribe /news 1 1}]" {
		t.Errorf("the events: %s", events)
	}
	goals := map[string][2]int{}
	for _, goal := range report.Goals {
		goals[goal.Name] = [2]int{goal.Visitors, goal.Count}
	}
	if fmt.Sprint(goals) != "map[Events:[2 2] Newsletter:[1 1] Nothing:[0 0] Program:[3 3]]" ||
		report.Goals[0].Site != "blog" || report.Goals[3].Name != "Nothing" {
		t.Errorf("the goals: %v (%+v)", goals, report.Goals)
	}
}
