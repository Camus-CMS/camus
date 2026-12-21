// Package analytics counts the visits of the live sites for their editors: how often each page was viewed and by how
// many visitors, how many visits began and ended there, where the visitors came from, on which kind of device, which
// files they opened and which forms they sent, and which addresses they asked for in vain. It needs no cookie and no
// service of others, and no script in the pages unless a site turns its own on (see beacon.go), and it keeps nothing
// that points to a person:
//
//   - A page view is a GET of a page in its full view (not its JSON, calendar or feed) that the page answered, by a
//     browser: programs (crawlers, link previews, monitors, see telemetry.Program), programs that pose as a browser
//     by its User-Agent but lack the headers it sends when somebody opens an address (see posing), and what a browser
//     fetches ahead in case it is clicked (Sec-Purpose: prefetch) are left out.
//   - The visitors of a day are estimated from a hash of the address of the client, its User-Agent and the site, with
//     a salt that holds for that day and is deleted after it: on one day a visitor always gives the same hash, on the
//     next a different one, and once the salt is gone nobody can tell whose a hash was. Not even the hash is kept: it
//     only goes into a Sketch, which tells how many different hashes it saw, not which. A visitor who comes on three
//     days counts on each of them. The site has a sketch, and so has each page and each event.
//   - A visit begins with a view that did not come from a page of the site (no referrer, or another site's), and goes
//     on with the views that came from one: the referrer of such a view names the page the visitor went on from (on
//     the hosts of a further language, the page in its folder, see fromPage), which was thus not where the visit
//     ended. This needs nothing of a visitor between two views, and it holds just the same
//     when they reach different replicas. The visitors who went on from a page to another are a sketch of their own;
//     the others left where they came in (bounced). So are, of each page, the visitors who came to the site there and
//     those who went on from it: those of the first who are not among the second bounced there.
//   - How long a page was looked at is estimated from the time until the visitor went on from it to the next page: a
//     server keeps the hash of a visitor with the page they got last and when, in memory and for maxStay at most, and
//     a view from that page counts the time since (see Counter.Page). Nothing of it is written; the page a visit ended
//     with, and a view that reaches another replica than the one before, give no time.
//   - Where visitors came from is the host of the page that linked to the site (without "www."), or the utm_source of
//     the address; its utm_campaign is the campaign. Nothing else of the referrer or of the query is kept.
//   - The device (mobile, tablet or desktop) is told from the User-Agent, which is not kept.
//   - An event is a file of the site that a visitor opened (a download), or a form of the visitors that was taken (a
//     subscription, a registration, a sign-in; see package visitor), with the path of the file or of the page; with
//     the script of the site, also a link to another site followed (outbound), with its host and path.
//   - With the script of the site, the time a page was shown is measured in the browser, and counts instead of the
//     estimated one.
//
// A day is one of the time zone of its site (site.Site.Location, UTC where it has none): the views of a site in
// Europe/Berlin count on a new day from midnight in Berlin. Each live server keeps the counts of the days in memory and
// writes them to an object of its own per day (<day>/<replica>.json in a directory or a bucket, see package daybook)
// every minute and when it stops; the editorial server reads the objects of every replica (Reader). The salt of a day
// lies in salts/<day> for the sites in UTC and in salts/<day>.<time zone> for the others (2026-11-30.Europe.Berlin),
// for the replicas to share it; it is deleted once the day is over in its time zone, and the visitors a server keeps
// the page of (see Page) are forgotten with it. Days older than Keep are deleted.
package analytics

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/daybook"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/telemetry"
)

// The most a day of a site counts of each list; what comes later is counted in SiteCounts.Beyond.
const (
	maxPages     = 10000
	maxEvents    = 1000
	maxNotFound  = 500
	maxSources   = 500
	maxCampaigns = 200
)

// The lists of SiteCounts, as SiteCounts.Beyond names them.
const (
	listPages     = "pages"
	listEvents    = "events"
	listNotFound  = "not_found"
	listSources   = "sources"
	listCampaigns = "campaigns"
)

// The devices (SiteCounts.Devices).
const (
	DeviceDesktop = "desktop"
	DeviceMobile  = "mobile"
	DeviceTablet  = "tablet"
)

// maxName is the length a path, a source or a campaign is cut to (in letters).
const maxName = 200

// saltsDir is where the salts of the days lie.
const saltsDir = "salts"

// maxStay is how long a server keeps the page a visitor got last (see the top of this file): a longer time until the
// next view is no longer one of looking at the page. maxStays is how many visitors it keeps so at most.
const (
	maxStay  = 30 * time.Minute
	maxStays = 100000
)

// personal finds what may be personal data in a source or a campaign (as in search.Statistics): such a one is not
// counted.
var personal = regexp.MustCompile(`@|\d{5,}|\d[\d /-]{6,}\d`)

// Counter counts the visits of the sites of a live server (see the top of this file). A nil Counter counts nothing.
type Counter struct {
	Store   objectstore.Bucket
	Replica string // the name of the object of this server (its host name)
	Keep    int    // days to keep (0: 90)
	// Client returns the address of the client of a request (behind a proxy the one it names); nil: the peer.
	Client func(r *http.Request) string
	Now    func() time.Time

	mu    sync.Mutex
	days  daybook.Book[SiteCounts]
	salts map[string][]byte // the salts of the days this server counts in, by their keys (see saltKey)
	// stays: the page each visitor (their hash on the day) got last, and when, for maxStay (see Page)
	stays map[uint64]stay
}

// stay is the page a visitor got last, when, and the key of the salt of their hash.
type stay struct {
	page string
	at   time.Time
	salt string
}

// SiteCounts are the visits of a site on a day.
type SiteCounts struct {
	Views    int     `json:"views"`
	Visits   int     `json:"visits,omitempty"` // the views that began a visit (see the top of this file)
	Visitors *Sketch `json:"visitors,omitempty"`
	// Onward: the visitors who went on from a page of the site to another (who did not bounce)
	Onward    *Sketch                 `json:"onward,omitempty"`
	Pages     map[string]*PageCounts  `json:"pages,omitempty"`     // public path → its counts
	Events    map[string]*EventCounts `json:"events,omitempty"`    // EventKey → its counts
	NotFound  map[string]int          `json:"not_found,omitempty"` // an address the site does not have → requests
	Sources   map[string]int          `json:"sources,omitempty"`   // a host that linked, or a utm_source → views
	Campaigns map[string]int          `json:"campaigns,omitempty"` // a utm_campaign → views
	Devices   map[string]int          `json:"devices,omitempty"`   // DeviceDesktop, … → views
	// Beyond: how many were counted after a list was full (listPages, …), without their name.
	Beyond map[string]int `json:"beyond,omitempty"`
}

// PageCounts are the views of a page on a day.
type PageCounts struct {
	Views   int `json:"views"`
	Entries int `json:"entries,omitempty"` // the views that began a visit
	// Onward: the views of the site whose referrer was this page, which visitors thus left on to another (or to the
	// same again, the next page of a list); its views less these are the visits that ended here.
	Onward   int     `json:"onward,omitempty"`
	Visitors *Sketch `json:"visitors,omitempty"`
	// EntryVisitors: the visitors who came to the site on this page; OnwardVisitors: those who went on from it to a
	// page of the site
	EntryVisitors  *Sketch `json:"entry_visitors,omitempty"`
	OnwardVisitors *Sketch `json:"onward_visitors,omitempty"`
	// Stayed: the seconds visitors looked at the page before they went on from it, estimated (see the top of this
	// file), of Stays views
	Stayed int `json:"stayed,omitempty"`
	Stays  int `json:"stays,omitempty"`
	// Shown: the seconds the page was shown, as the script of the site told them (see Counter.Beacon), of Shows views
	Shown int `json:"shown,omitempty"`
	Shows int `json:"shows,omitempty"`
}

// EventCounts are the events of a kind at a path on a day (see Counter.Event).
type EventCounts struct {
	Count    int     `json:"count"`
	Visitors *Sketch `json:"visitors,omitempty"`
}

// EventKey is the key of SiteCounts.Events: the kind of the event (site.EventDownload, …) and its path.
func EventKey(kind, eventPath string) string { return kind + ":" + eventPath }

// SplitEventKey is the kind and the path of an EventKey.
func SplitEventKey(key string) (kind, eventPath string) {
	kind, eventPath, _ = strings.Cut(key, ":")
	return kind, eventPath
}

// sketchOf returns the sketch at *at, which it makes if there is none.
func sketchOf(at **Sketch) *Sketch {
	if *at == nil {
		*at = &Sketch{}
	}
	return *at
}

func (c *Counter) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Page counts a view of the page at publicPath of a site, which a request got. Only a browser's GET counts (see the
// top of this file). A view from the page the visitor got last on this server, within maxStay, counts the time since
// as the time they looked at that page.
func (c *Counter) Page(r *http.Request, contentSite *site.Site, publicPath string) {
	if c == nil || contentSite == nil || !byPerson(r, contentSite.Name) {
		return
	}
	device := deviceOf(r.UserAgent())
	source, campaign := sourceOf(r, contentSite), campaignOf(r)
	from, onward := fromPage(r, contentSite)
	countView(r.Context(), contentSite.Name, device, !onward)
	c.mu.Lock()
	defer c.mu.Unlock()
	counts, salt := c.todayLocked(contentSite)
	visitor := c.visitorHash(r, salt, contentSite.Name)
	now := c.now()
	counts.Views++
	sketchOf(&counts.Visitors).Add(visitor)
	page := counts.page(cut(publicPath))
	if page != nil {
		page.Views++
		sketchOf(&page.Visitors).Add(visitor)
	} else {
		counts.beyond(listPages)
	}
	if onward {
		sketchOf(&counts.Onward).Add(visitor)
		if before := counts.page(cut(from)); before != nil {
			before.Onward++
			sketchOf(&before.OnwardVisitors).Add(visitor)
			if last, ok := c.stays[visitor]; ok && last.page == cut(from) {
				if looked := now.Sub(last.at); looked >= 0 && looked <= maxStay {
					before.Stayed += int(looked.Seconds())
					before.Stays++
				}
			}
		}
	} else {
		counts.Visits++
		if page != nil {
			page.Entries++
			sketchOf(&page.EntryVisitors).Add(visitor)
		}
	}
	c.remember(visitor, stay{page: cut(publicPath), at: now, salt: salt})
	if source != "" {
		counts.add(&counts.Sources, source, maxSources, listSources)
	}
	if campaign != "" {
		counts.add(&counts.Campaigns, campaign, maxCampaigns, listCampaigns)
	}
	counts.add(&counts.Devices, device, 0, "")
}

// remember keeps the page a visitor got, and when, while fewer than maxStays visitors are kept. c.mu is held.
func (c *Counter) remember(visitor uint64, last stay) {
	if c.stays == nil {
		c.stays = map[uint64]stay{}
	}
	if _, known := c.stays[visitor]; known || len(c.stays) < maxStays {
		c.stays[visitor] = last
	}
}

// forget forgets the salts of the days that are over in their time zones, the visitors of their hashes, and the
// pages visitors got longer than maxStay ago.
func (c *Counter) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	oldest := now.Add(-maxStay)
	maps.DeleteFunc(c.salts, func(key string, _ []byte) bool { return saltOver(key, now) })
	maps.DeleteFunc(c.stays, func(_ uint64, last stay) bool {
		return last.at.Before(oldest) || c.salts[last.salt] == nil
	})
}

// Download counts a file of a site (at its public path) that a request got whole, not as a variant of an image, when
// a visitor opened it: a browser's GET of the file itself, which it shows or saves (Sec-Fetch-Dest: document, or a
// link to download), not one a page shows or plays (an image, a video, a frame) nor a part of one after its
// beginning (Range).
func (c *Counter) Download(r *http.Request, contentSite *site.Site, filePath string) {
	if c == nil || contentSite == nil || !opened(r, filePath) || !byPerson(r, contentSite.Name) {
		return
	}
	c.Event(r, contentSite, site.EventDownload, filePath)
}

// Event counts an event of a kind (site.EventDownload, …) at a path of a site (the file, the page of the form) that a
// request made, unless a program made it.
func (c *Counter) Event(r *http.Request, contentSite *site.Site, kind, eventPath string) {
	if c == nil || contentSite == nil || program(r) {
		return
	}
	countEvent(r.Context(), contentSite.Name, kind)
	c.mu.Lock()
	defer c.mu.Unlock()
	counts, salt := c.todayLocked(contentSite)
	key := EventKey(kind, cut(eventPath))
	if counts.Events == nil {
		counts.Events = map[string]*EventCounts{}
	}
	event := counts.Events[key]
	if event == nil {
		if len(counts.Events) >= maxEvents {
			counts.beyond(listEvents)
			return
		}
		event = &EventCounts{}
		counts.Events[key] = event
	}
	event.Count++
	sketchOf(&event.Visitors).Add(c.visitorHash(r, salt, contentSite.Name))
}

// shownByPages are the endings of the files a page shows or uses itself; a browser that does not say what it fetches
// a file for (no Sec-Fetch-Dest) opened one of the others.
var shownByPages = map[string]bool{
	".avif": true, ".gif": true, ".ico": true, ".jpeg": true, ".jpg": true, ".png": true, ".svg": true,
	".webp": true, ".css": true, ".js": true, ".mjs": true, ".woff": true, ".woff2": true, ".ttf": true, ".otf": true,
	".vtt": true, ".map": true,
}

// opened says whether a request for a file is a visitor opening it (see Download).
func opened(r *http.Request, filePath string) bool {
	if part := strings.ReplaceAll(r.Header.Get("Range"), " ", ""); part != "" && !strings.HasPrefix(part, "bytes=0-") {
		return false
	}
	switch dest, mode := r.Header.Get("Sec-Fetch-Dest"), r.Header.Get("Sec-Fetch-Mode"); {
	case dest == "document":
		return true
	case dest == "empty" && mode == "navigate": // a link with the attribute download
		return true
	case dest == "" && mode == "":
		return !shownByPages[strings.ToLower(path.Ext(filePath))]
	}
	return false
}

// NotFound counts a request of a browser for an address a site does not have (a link to correct, a redirect to set).
func (c *Counter) NotFound(r *http.Request, contentSite *site.Site, requestPath string) {
	if c == nil || contentSite == nil || !byPerson(r, contentSite.Name) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	counts, _ := c.todayLocked(contentSite)
	counts.add(&counts.NotFound, cut(requestPath), maxNotFound, listNotFound)
}

// byPerson says whether a request to a site is a browser's GET of a page that somebody is to see now: not a program's,
// neither one that says so nor one that poses as a browser, and not fetched ahead in case it is clicked. Those that
// pose as a browser count in camus.analytics.posing.
func byPerson(r *http.Request, siteName string) bool {
	if r.Method != http.MethodGet || program(r) {
		return false
	}
	for _, header := range []string{"Sec-Purpose", "Purpose", "X-Moz", "X-Purpose"} {
		if strings.Contains(strings.ToLower(r.Header.Get(header)), "prefetch") {
			return false
		}
	}
	if posing(r) {
		countPosing(r.Context(), siteName)
		return false
	}
	return true
}

// posing says whether a request with the User-Agent of a browser lacks what a browser sends when somebody opens an
// address: the languages they read (Accept-Language), which every browser sends, and how it fetches the address
// (Sec-Fetch-Mode: navigate, not cors or no-cors as for a script or an image), which Chrome sends since version 76 and
// Firefox since 90, but only over HTTPS. Many programs that fetch pages pose as one of them by the User-Agent alone.
// Safari and the browsers of iOS need not send Sec-Fetch-Mode: they began late, and not every device has the version.
func posing(r *http.Request) bool {
	if r.Header.Get("Accept-Language") == "" {
		return true
	}
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" {
		return mode != "navigate"
	}
	return secure(r) && sendsFetchMode(r.UserAgent())
}

// secure says whether the browser asked over HTTPS: to this server, or to the proxy in front of it, which says so in
// X-Forwarded-Proto. Over plain HTTP, browsers send no Sec-Fetch-* headers.
func secure(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// sendsFetchMode says whether the browser a User-Agent names sends Sec-Fetch-Mode over HTTPS: Chrome since version 76
// (and the browsers built on it, Edge, Opera, Samsung Internet and others, which name the version of Chrome they build
// on), Firefox since 90. Chrome and Firefox on iOS name themselves CriOS and FxiOS: they are Safari inside.
func sendsFetchMode(agent string) bool {
	return majorVersion(agent, "Chrome/") >= 76 || majorVersion(agent, "Firefox/") >= 90
}

// majorVersion returns the major version after a product in a User-Agent ("Chrome/130.0.0.0" → 130), or 0.
func majorVersion(agent, product string) int {
	_, rest, found := strings.Cut(agent, product)
	if !found {
		return 0
	}
	if end := strings.IndexFunc(rest, func(c rune) bool { return c < '0' || c > '9' }); end >= 0 {
		rest = rest[:end]
	}
	major, _ := strconv.Atoi(rest)
	return major
}

// program says whether a program made a request (see telemetry.Program).
func program(r *http.Request) bool {
	_, is := telemetry.Program(r.UserAgent())
	return is
}

// todayLocked returns the counts of a site today, in its time zone, and the key of the salt of the day there, which
// it takes at the first count of the day (see saltOf). c.mu is held.
func (c *Counter) todayLocked(contentSite *site.Site) (*SiteCounts, string) {
	c.setUpLocked()
	day, counts := c.days.Today(contentSite)
	key := saltKey(day, contentSite.Location())
	if c.salts[key] == nil {
		if c.salts == nil {
			c.salts = map[string][]byte{}
		}
		c.salts[key] = c.saltOf(key)
	}
	return counts, key
}

// setUpLocked sets up the book of the days of the counter. c.mu is held.
func (c *Counter) setUpLocked() {
	if c.days.Store != nil {
		return
	}
	c.days = daybook.Book[SiteCounts]{
		Store: c.Store, Replica: c.Replica, Keep: c.Keep, Now: c.Now,
		New: func() *SiteCounts { return &SiteCounts{} }, Merge: (*SiteCounts).merge, What: "the visitor statistics",
	}
}

// saltKey names the salt of a day in a time zone, in saltsDir: the day, and for a time zone other than UTC its name
// after a dot, with dots for its slashes (2026-11-30.Europe.Berlin; IANA names hold no dots).
func saltKey(day string, loc *time.Location) string {
	if zone := loc.String(); zone != "UTC" {
		return day + "." + strings.ReplaceAll(zone, "/", ".")
	}
	return day
}

// saltOver says whether the day of a salt (its saltKey) is over in its time zone, at now; where the zone is unknown
// here, once the day is over everywhere. A key that names no day is not over: it is no salt of the statistics.
func saltOver(key string, now time.Time) bool {
	day, zone, zoned := strings.Cut(key, ".")
	if !daybook.IsDay(day) {
		return false
	}
	loc := time.UTC
	if zoned {
		var err error
		if loc, err = time.LoadLocation(strings.ReplaceAll(zone, ".", "/")); err != nil {
			loc = daybook.LastZone
		}
	}
	return day < now.In(loc).Format(time.DateOnly)
}

// visitorHash is the hash of a visitor of a site today, with the salt of the day (its key, see saltKey; see the top
// of this file). c.mu is held.
func (c *Counter) visitorHash(r *http.Request, salt, siteName string) uint64 {
	client := ""
	if c.Client != nil {
		client = c.Client(r)
	} else if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		client = host
	} else {
		client = r.RemoteAddr
	}
	sum := sha256.New()
	for _, part := range []string{string(c.salts[salt]), siteName, client, r.UserAgent()} {
		sum.Write([]byte(part))
		sum.Write([]byte{0})
	}
	return binary.BigEndian.Uint64(sum.Sum(nil))
}

// saltOf returns the salt of a day in a time zone (its saltKey) that every replica uses: the one there is, or a new
// one. If the store cannot be reached, this server takes one of its own (its visitors may then count twice that day).
func (c *Counter) saltOf(name string) []byte {
	salt := make([]byte, 32)
	if _, err := rand.Read(salt); err != nil {
		panic(err) // crypto/rand does not fail
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	key := saltsDir + "/" + name
	err := c.Store.Create(ctx, key, salt)
	if errors.Is(err, objectstore.ErrExists) {
		var stored *objectstore.Object
		if stored, err = c.Store.Get(ctx, key); err == nil && len(stored.Data) >= 16 {
			return stored.Data
		}
		if err == nil {
			err = errors.New("the salt is too short")
		}
	}
	if err != nil {
		slog.Warn("the salt of the day for the visitor statistics cannot be shared, this server uses one of its own",
			"err", err)
	}
	return salt
}

// add counts one of name in the list *counts, which it makes if there is none; a list that has limit names counts a
// further one in Beyond[list] (limit 0: no limit).
func (s *SiteCounts) add(counts *map[string]int, name string, limit int, list string) {
	if *counts == nil {
		*counts = map[string]int{}
	}
	if _, known := (*counts)[name]; known || limit == 0 || len(*counts) < limit {
		(*counts)[name]++
		return
	}
	s.beyond(list)
}

// beyond counts one more of a list that is full.
func (s *SiteCounts) beyond(list string) {
	if s.Beyond == nil {
		s.Beyond = map[string]int{}
	}
	s.Beyond[list]++
}

// page returns the counts of the page at publicPath, which it makes while there are fewer than maxPages; nil once
// there are as many.
func (s *SiteCounts) page(publicPath string) *PageCounts {
	if s.Pages == nil {
		s.Pages = map[string]*PageCounts{}
	}
	page := s.Pages[publicPath]
	if page == nil && len(s.Pages) < maxPages {
		page = &PageCounts{}
		s.Pages[publicPath] = page
	}
	return page
}

// merge adds the counts of other (of another replica, or written before a restart). It keeps nothing of other: what
// a Reader read stays as it was.
func (s *SiteCounts) merge(other *SiteCounts) {
	if other == nil {
		return
	}
	s.Views += other.Views
	s.Visits += other.Visits
	if other.Visitors != nil {
		sketchOf(&s.Visitors).Merge(other.Visitors)
	}
	if other.Onward != nil {
		sketchOf(&s.Onward).Merge(other.Onward)
	}
	if len(other.Pages) > 0 && s.Pages == nil {
		s.Pages = map[string]*PageCounts{}
	}
	for at, page := range other.Pages {
		mine := s.Pages[at]
		if mine == nil {
			mine = &PageCounts{}
			s.Pages[at] = mine
		}
		mine.Views += page.Views
		mine.Entries += page.Entries
		mine.Onward += page.Onward
		mine.Stayed += page.Stayed
		mine.Stays += page.Stays
		mine.Shown += page.Shown
		mine.Shows += page.Shows
		for _, sketches := range [][2]**Sketch{
			{&mine.Visitors, &page.Visitors},
			{&mine.EntryVisitors, &page.EntryVisitors},
			{&mine.OnwardVisitors, &page.OnwardVisitors},
		} {
			if *sketches[1] != nil {
				sketchOf(sketches[0]).Merge(*sketches[1])
			}
		}
	}
	if len(other.Events) > 0 && s.Events == nil {
		s.Events = map[string]*EventCounts{}
	}
	for key, event := range other.Events {
		mine := s.Events[key]
		if mine == nil {
			mine = &EventCounts{}
			s.Events[key] = mine
		}
		mine.Count += event.Count
		if event.Visitors != nil {
			sketchOf(&mine.Visitors).Merge(event.Visitors)
		}
	}
	for _, lists := range [][2]*map[string]int{
		{&s.NotFound, &other.NotFound},
		{&s.Sources, &other.Sources},
		{&s.Campaigns, &other.Campaigns},
		{&s.Devices, &other.Devices},
		{&s.Beyond, &other.Beyond},
	} {
		into, from := lists[0], *lists[1]
		if len(from) > 0 && *into == nil {
			*into = map[string]int{}
		}
		for name, n := range from {
			(*into)[name] += n
		}
	}
}

// cut shortens a name to maxName letters.
func cut(name string) string {
	if utf8.RuneCountInString(name) > maxName {
		name = string([]rune(name)[:maxName])
	}
	return strings.ToValidUTF8(name, "")
}

// sourceOf is where a visitor came from: the utm_source of the address, else the host of the page that linked to the
// site (without "www."), if it is not one of the site's own; "" for neither.
func sourceOf(r *http.Request, contentSite *site.Site) string {
	if source := campaignParam(r, "utm_source"); source != "" {
		return source
	}
	referrer := r.Referer()
	if referrer == "" {
		return ""
	}
	parsed, err := url.Parse(referrer)
	if err != nil || parsed.Hostname() == "" {
		return ""
	}
	from := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	if _, own := ownHost(from, r, contentSite); own {
		return ""
	}
	return cut(strings.TrimPrefix(from, "www."))
}

// fromPage is the page of the site a view came from (the path of its referrer, as the statistics count it), and
// whether it came from one at all: a referrer at a host of the site. On the hosts of a further language of the site
// (see site.LanguageHost) the path is in the folder of the language: lindenhain-en.example/about is /en/about.
func fromPage(r *http.Request, contentSite *site.Site) (string, bool) {
	referrer := r.Referer()
	if referrer == "" {
		return "", false
	}
	parsed, err := url.Parse(referrer)
	if err != nil || parsed.Hostname() == "" {
		return "", false
	}
	lang, own := ownHost(strings.TrimSuffix(strings.ToLower(parsed.Hostname()), "."), r, contentSite)
	if !own {
		return "", false
	}
	return contentSite.HostPath(lang, path.Clean("/"+parsed.Path)), true
}

// ownHost says whether host is the site's own: the host of the request or of the base_url, or one of its hosts or of
// those of its languages (a "*.example.org" takes every subdomain), each with or without "www."; lang is the further
// language whose hosts it is one of, "" for the others.
func ownHost(host string, r *http.Request, contentSite *site.Site) (lang string, own bool) {
	bare := strings.TrimPrefix(host, "www.")
	for _, lang := range slices.Sorted(maps.Keys(contentSite.LanguageHosts)) {
		address := contentSite.LanguageHosts[lang]
		if hostAmong(bare, append([]string{site.HostOf(address.BaseURL)}, address.Hosts...)) {
			return lang, true
		}
	}
	requestHost := r.Host
	if h, _, err := net.SplitHostPort(requestHost); err == nil {
		requestHost = h
	}
	return "", hostAmong(bare, slices.Concat([]string{requestHost, contentSite.BaseHost()}, contentSite.Hosts))
}

// hostAmong says whether a host (without "www.") is one of the hosts named, each with or without "www.", where a
// "*.example.org" takes every subdomain.
func hostAmong(bare string, hosts []string) bool {
	for _, candidate := range hosts {
		candidate = strings.TrimPrefix(strings.ToLower(candidate), "www.")
		if candidate == "" {
			continue
		}
		if wildcard, ok := strings.CutPrefix(candidate, "*."); ok {
			if strings.HasSuffix(bare, "."+wildcard) || bare == wildcard {
				return true
			}
		} else if bare == candidate {
			return true
		}
	}
	return false
}

// campaignOf is the utm_campaign of the address, "" for none.
func campaignOf(r *http.Request) string { return campaignParam(r, "utm_campaign") }

// campaignParam is a parameter of the address as the statistics keep it: in small letters, with single spaces, at
// most maxName letters; "" for none, and for one that may hold personal data.
func campaignParam(r *http.Request, name string) string {
	value := strings.Join(strings.Fields(strings.ToLower(r.URL.Query().Get(name))), " ")
	if value == "" || personal.MatchString(value) {
		return ""
	}
	return cut(value)
}

// deviceOf tells the device from a User-Agent: a tablet (an iPad, an Android without "Mobile"), a mobile phone, or
// else a desktop. An iPad that asks for the pages of a desktop says it is a Mac, and counts as one.
func deviceOf(userAgent string) string {
	switch {
	case strings.Contains(userAgent, "iPad") || strings.Contains(userAgent, "Tablet") ||
		strings.Contains(userAgent, "Android") && !strings.Contains(userAgent, "Mobile"):
		return DeviceTablet
	case strings.Contains(userAgent, "Mobi") || strings.Contains(userAgent, "iPhone"):
		return DeviceMobile
	}
	return DeviceDesktop
}

// Run writes the counts every interval, forgets what is past (see forget), deletes the days past Keep and the salts of
// the days that are over (at the start and every PruneEvery), and writes the counts a last time when ctx ends. A day
// takes up, when it opens, what this server counted of it before (a restart, see package daybook). What did not change
// is not written, so a server nobody visits asks its store nothing but once in a while.
func (c *Counter) Run(ctx context.Context, interval time.Duration) {
	c.prune(ctx)
	pruned := time.Now()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			c.flush()
			return
		case <-ticker.C:
			c.flush()
			c.forget()
			if time.Since(pruned) >= daybook.PruneEvery {
				c.prune(ctx)
				pruned = time.Now()
			}
		}
	}
}

// flush writes the counts of the days that changed (see daybook.Book.Flush).
func (c *Counter) flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setUpLocked()
	c.days.Flush()
}

// prune deletes the days past Keep, and the salts of the days that are over in their time zones (see saltOver).
func (c *Counter) prune(ctx context.Context) {
	c.mu.Lock()
	c.setUpLocked()
	c.mu.Unlock()
	c.days.Prune(ctx)
	salts, err := c.Store.List(ctx, saltsDir)
	if err != nil {
		return
	}
	now := c.now()
	for _, salt := range salts {
		if !salt.Dir && saltOver(salt.Name, now) {
			if err := c.Store.Delete(ctx, saltsDir+"/"+salt.Name); err != nil {
				slog.Warn("deleting the salt of a day", "salt", salt.Name, "err", err)
			}
		}
	}
}
