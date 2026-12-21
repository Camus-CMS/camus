package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/pipeline"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/telemetry"
)

// ActiveSource (live): keeps the active release in memory and looks at the ACTIVE pointer in the shared store when
// requests come (see LookOnRequest), and when the editorial server says another release went live (see livenotify).
// All replicas thereby converge without coordination; one snapshot is delivered per request (a consistent view).
//
// Without a sealer it serves a release prepared ahead from its time on (see publish.Upcoming): a request after it waits
// for the look that finds it (see lookIfDue), whether the editorial server runs then or not.
//
// With a sealer (see publish.Sealer) it switches only to an activation whose seal checks with the release, and never to
// one older than the one it serves (one put back); it goes on serving its release then, and logs the refusal once.
// Where it serves none yet, the last activation of the history whose seal checks stands in for it (see
// publish.LastSealed): it serves that one instead of an earlier one put back, as the live servers that ran before
// it do.
type ActiveSource struct {
	store          publish.Store
	sealer         publish.Sealer     // nil: every activation is served
	trees          *publish.TreeCache // shared across releases: unchanged directories stay cached
	cur            atomic.Pointer[releaseState]
	ready          atomic.Bool
	log            *slog.Logger
	trustForwarded bool
	// onSwitch hears of every switch from one release to another (not of the first one loaded); nil: nobody.
	onSwitch func(ctx context.Context, before, after *releaseState)
	looking  sync.Mutex          // one look at a time: one a request began and a notice of the editorial server
	refused  *publish.Activation // the activation refused last, which is logged once

	lookEvery time.Duration // a request looks when the last look is older (see LookOnRequest); 0: none does
	lastLook  atomic.Int64  // when the last look began, in nanoseconds of the clock of the day (see lookIfDue)
	lookMu    sync.Mutex
	look      chan struct{} // closed when the look that a request began has ended; nil while none runs

	// nextSwitch is when a release prepared ahead goes live, as the last look found, in nanoseconds of the clock of the
	// day; 0: none
	nextSwitch atomic.Int64
	clock      func() time.Time // the clock of the day; nil: time.Now (a test sets another)
}

// A request that comes after the live server began its last look at the release store more than twice the interval
// of the looks ago (idleLook at most) waits for the look it begins, lookWait at most: no request gets a release older
// than what was live two intervals before it (a plugin purges the cache of a CDN after three, see
// config.PluginDelay), and a server that slept (a machine that a platform suspended and resumed, a process that was
// frozen) serves what is live, not what was. Other requests go on with the release served while the look runs.
const (
	idleLook = time.Minute
	lookWait = 3 * time.Second
)

// What a live server tells about its release (see package telemetry): the checks for a new one, and which one it
// serves, so that a replica that stays behind shows.
var (
	sourceMeter = otel.Meter("github.com/camus-cms/camus/internal/server")

	releaseChecks = telemetry.Must(sourceMeter.Int64Counter("camus.release.checks",
		metric.WithUnit("{check}"),
		metric.WithDescription("Checks for a new active release (when requests come, every live.poll_interval at "+
			"most, and at a notice), by result: unchanged, switched, failed, or refused (its seal does not check, or "+
			"it is older than the one served).")))
	activeRelease = telemetry.Must(sourceMeter.Int64ObservableGauge("camus.release.active",
		metric.WithUnit("{release}"),
		metric.WithDescription("The release a live server serves: 1, with its ID (camus.release).")))
)

// releaseState is a release together with the sites its site store defines, and the activation it is live by (nil
// before anything is, and on the audit server).
type releaseState struct {
	driver     *publish.ReleaseDriver
	sites      *site.Registry
	activation *publish.Activation
}

// loadRelease opens a release read before and reads its sites; a site whose definition cannot be used is left out and
// logged.
func loadRelease(
	ctx context.Context,
	store publish.Store,
	release *publish.Release,
	trees *publish.TreeCache,
	trustForwarded bool,
	log *slog.Logger,
) (*releaseState, error) {
	driver := publish.ReleaseDriverOf(store, release, trees)
	sites, err := site.Load(ctx, driver, trustForwarded)
	if err != nil {
		return nil, err
	}
	for _, p := range sites.Problems() {
		log.Warn("a site of the release cannot be served as it is defined", "release", release.ID, "problem",
			p.String())
	}
	return &releaseState{driver: driver, sites: sites}, nil
}

// NewActiveSource creates the source and loads the active release once (see LookOnRequest for the later looks); with a
// sealer, only activations whose seal checks (see ActiveSource).
func NewActiveSource(
	ctx context.Context, store publish.Store, sealer publish.Sealer, trustForwarded bool, log *slog.Logger,
) *ActiveSource {
	a := &ActiveSource{
		store: store, sealer: sealer, log: log, trees: publish.NewTreeCache(0), trustForwarded: trustForwarded,
	}
	a.cur.Store(&releaseState{driver: publish.EmptyReleaseDriver(store), sites: site.Build(nil, trustForwarded)})
	a.Refresh(ctx)
	return a
}

// now is the time of the clock of the day.
func (a *ActiveSource) now() time.Time {
	if a.clock != nil {
		return a.clock()
	}
	return time.Now()
}

// Refresh loads the active release if it changed: the one the store names as active, or one prepared ahead whose time
// came (see publish.Due).
func (a *ActiveSource) Refresh(ctx context.Context) {
	a.looking.Lock()
	defer a.looking.Unlock()
	now := a.now()
	a.lastLook.Store(now.UnixNano())
	result := "unchanged"
	defer func() {
		releaseChecks.Add(ctx, 1, metric.WithAttributes(attribute.String("camus.release.check", result)))
	}()
	activation, err := a.activeAt(ctx, now)
	if err != nil {
		result = "failed"
		a.log.Error("read active pointer", "err", err)
		return
	}
	if activation == nil {
		a.ready.Store(true) // an empty state is a valid state
		return
	}
	cur := a.cur.Load()
	if a.serves(cur, activation) {
		a.ready.Store(true)
		return
	}
	var release *publish.Release
	if a.sealer != nil {
		last := cur.activation
		if last == nil { // nothing served yet: the last activation of the history stands in for it
			if last, release, err = publish.LastSealed(ctx, a.store, a.sealer); err != nil {
				result = "failed"
				a.log.Error("read the history of the activations", "err", err)
				return
			}
		}
		switch {
		case publish.PutBack(activation, last):
			result = "refused"
			a.refuse(activation, publish.ErrPutBack)
			if cur.activation != nil {
				return // it serves on what it serves
			}
			activation = last // what the live servers that ran before it serve
		case last == nil || !activation.Is(last):
			release = nil
		}
	}
	if release == nil {
		release, err = publish.ReleaseOf(ctx, a.store, a.sealer, *activation)
		if errors.Is(err, publish.ErrUnsealed) {
			result = "refused"
			a.refuse(activation, err)
			return
		}
		if err != nil {
			result = "failed"
			a.log.Error("load release", "release", activation.ReleaseID, "err", err)
			return
		}
		a.refused = nil
	}
	if cur.driver.Revision() == activation.ReleaseID { // made live again: served on, by the new activation
		driver := cur.driver.LiveTimes(activation.Times)
		a.cur.Store(&releaseState{driver: driver, sites: cur.sites, activation: activation})
		a.ready.Store(true)
		return
	}
	state, err := loadRelease(ctx, a.store, release, a.trees, a.trustForwarded, a.log)
	if err != nil {
		result = "failed"
		a.log.Error("load release", "release", activation.ReleaseID, "err", err)
		return
	}
	state.driver, state.activation = state.driver.LiveTimes(activation.Times), activation
	if result != "refused" {
		result = "switched"
	}
	a.cur.Store(state)
	a.ready.Store(true)
	a.log.Info("release switched", "release", activation.ReleaseID)
	if a.onSwitch != nil && cur.driver.Revision() != "" {
		a.onSwitch(ctx, cur, state)
	}
}

// activeAt reads the activation live at now (nil: none): without a sealer, the releases prepared ahead first, which the
// editorial server takes off only after it made those whose time came the active one, so that none goes back.
func (a *ActiveSource) activeAt(ctx context.Context, now time.Time) (*publish.Activation, error) {
	var upcoming []publish.Upcoming
	if a.sealer == nil {
		var err error
		if upcoming, err = a.store.Upcoming(ctx); err != nil {
			return nil, err
		}
	}
	activation, err := a.store.Active(ctx)
	switch {
	case errors.Is(err, publish.ErrNoActive):
		activation = nil
	case err != nil:
		return nil, err
	}
	activation, next := publish.Due(activation, upcoming, now)
	if next.IsZero() {
		a.nextSwitch.Store(0)
	} else {
		a.nextSwitch.Store(next.UnixNano())
	}
	return activation, nil
}

// serves reports whether the state is live by the activation: by the same one with a sealer, by one of the same
// release without.
func (a *ActiveSource) serves(state *releaseState, activation *publish.Activation) bool {
	if a.sealer == nil {
		return state.driver.Revision() == activation.ReleaseID
	}
	return state.activation != nil && state.activation.Is(activation)
}

// refuse logs that the activation is not served, once until another one comes; the release served stays.
func (a *ActiveSource) refuse(activation *publish.Activation, reason error) {
	if a.refused != nil && a.refused.Is(activation) {
		return
	}
	a.refused = activation
	a.log.Error("an activation is refused: the release served stays", "release", activation.ReleaseID,
		"at", activation.At, "served", a.cur.Load().driver.Revision(), "err", reason)
}

// LookOnRequest makes the requests look for a new active release, one in the background whenever the last look is
// older than every (see lookIfDue), instead of a timer: while nobody visits, the live server asks the release store
// nothing, which a platform that stops what is idle (scale to zero) needs, and which costs nothing in a bucket. A live
// server that nobody visits may stay behind meanwhile; the next request makes up for it. Call it before the requests
// come.
func (a *ActiveSource) LookOnRequest(every time.Duration) { a.lookEvery = every }

// lookIfDue begins a look for a new release in the background if the last one is older than lookEvery, unless one
// runs already; after twice that (idleLook at most, or a clock that went back) the request waits for it, lookWait at
// most. It waits as well where a release prepared ahead went live since the last look began (see Refresh): the first
// request after its time gets it.
func (a *ActiveSource) lookIfDue() {
	now, last := a.now().UnixNano(), a.lastLook.Load()
	next := a.nextSwitch.Load()
	switched := next != 0 && now >= next && last < next
	if a.lookEvery <= 0 && !switched {
		return
	}
	since := time.Duration(now - last)
	if !switched && since >= 0 && since < a.lookEvery {
		return
	}
	looked := a.beginLook()
	if !switched && since >= 0 && since < min(2*a.lookEvery, idleLook) {
		return
	}
	timer := time.NewTimer(lookWait)
	defer timer.Stop()
	select {
	case <-looked:
	case <-timer.C:
	}
}

// beginLook begins a look in the background, or returns the one that runs: closed when it has ended.
func (a *ActiveSource) beginLook() <-chan struct{} {
	a.lookMu.Lock()
	defer a.lookMu.Unlock()
	if a.look != nil {
		return a.look
	}
	looked := make(chan struct{})
	a.look = looked
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		a.Refresh(ctx)
		a.lookMu.Lock()
		a.look = nil
		a.lookMu.Unlock()
		close(looked)
	}()
	return looked
}

// Report tells which release it serves (camus.release.active) until ctx ends.
func (a *ActiveSource) Report(ctx context.Context) {
	registration, err := sourceMeter.RegisterCallback(func(_ context.Context, observer metric.Observer) error {
		if id := a.cur.Load().driver.Revision(); id != "" {
			observer.ObserveInt64(activeRelease, 1, metric.WithAttributes(attribute.String("camus.release", id)))
		}
		return nil
	}, activeRelease)
	if err != nil {
		a.log.Warn("opentelemetry", "err", err)
	} else {
		defer func() { _ = registration.Unregister() }()
	}
	<-ctx.Done()
}

// Serving is the release it serves, "" while nothing is live.
func (a *ActiveSource) Serving() string { return a.cur.Load().driver.Revision() }

// Ready reports whether a release has been loaded. Until one is, asking looks for it where that is due (see
// LookOnRequest): no visitor reaches a server that is not ready, and so only its probe makes it look.
func (a *ActiveSource) Ready() bool {
	if !a.ready.Load() {
		a.lookIfDue()
	}
	return a.ready.Load()
}

// For returns the active release and its sites; a request looks for a new release where that is due (see
// LookOnRequest).
func (a *ActiveSource) For(r *http.Request) (resource.Driver, *site.Registry, error) {
	if r != nil {
		a.lookIfDue()
	}
	state := a.cur.Load()
	return state.driver, state.sites, nil
}

// pinned is a release driver that pins its links to the release, and to the time asked for (?at=), at which the pages
// are shown (see pipeline.Timed). An entry through ?at= alone is resolved to the release ID; this way all links stay
// in the same state, regardless of how one got in. A page as the release keeps its HTML (see publish/html.go) has links
// without the pin; what they ask for gets it from the page (see AuditSource.For).
type pinned struct {
	*publish.ReleaseDriver
	at time.Time
}

func (p pinned) LinkQuery() string {
	query := url.Values{"release": {p.Revision()}}
	if !p.at.IsZero() {
		query.Set("at", p.at.UTC().Format(time.RFC3339))
	}
	return query.Encode()
}

func (p pinned) At() time.Time { return p.at }

// AuditSource (audit): arbitrary states via ?release=<id>, the header X-Camus-Release or ?at=<RFC3339> ("what was live
// at this point in time?"), both shown as at that time (?release=<id>&at=…: the release at a time of its own).
type AuditSource struct {
	store          publish.Store
	trees          *publish.TreeCache
	trustForwarded bool
	log            *slog.Logger
	mu             sync.Mutex
	cache          map[string]*releaseState
}

// NewAuditSource creates the source of the audit server.
func NewAuditSource(store publish.Store, trustForwarded bool, log *slog.Logger) *AuditSource {
	return &AuditSource{
		store:          store,
		trees:          publish.NewTreeCache(0),
		trustForwarded: trustForwarded,
		log:            log,
		cache:          map[string]*releaseState{},
	}
}

// For chooses the release to show for a request: ?release=<id>, the header X-Camus-Release, or ?at=<RFC3339>, which
// means "the release that was live at that time", and is the time the pages are shown at. The chosen release is pinned,
// so every link on the page stays inside the same state, however the visitor got in. The sites are those of the chosen
// release: what was live then. A request without a pin that a page with one made (a link of a page as the release keeps
// it, a file the page shows) is sent to its address with the pin of that page (see toPinned).
func (a *AuditSource) For(r *http.Request) (resource.Driver, *site.Registry, error) {
	ctx := r.Context()
	query := r.URL.Query()
	id, atText := query.Get("release"), query.Get("at")
	if id == "" {
		id = r.Header.Get("X-Camus-Release")
	}
	if id == "" && atText == "" {
		if err := a.toPinned(r); err != nil {
			return nil, nil, err
		}
	}
	var at time.Time
	if atText != "" {
		parsed, err := time.Parse(time.RFC3339, atText)
		if err != nil {
			return nil, nil, pipeline.Errorf(http.StatusBadRequest, "invalid 'at' (RFC3339 expected)")
		}
		at = parsed
	}
	if id == "" && !at.IsZero() {
		h, err := a.store.History(ctx)
		if err != nil {
			return nil, nil, err
		}
		activation := publish.ActiveAt(h, at)
		if activation == nil {
			return nil, nil, pipeline.Errorf(http.StatusNotFound, "nothing was live at %s", atText)
		}
		id = activation.ReleaseID
	}
	if id == "" {
		act, err := a.store.Active(ctx)
		if err != nil {
			return nil, nil, pipeline.Errorf(http.StatusNotFound, "no active release")
		}
		id = act.ReleaseID
	}
	state, err := a.load(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return pinned{state.driver, at}, state.sites, nil
}

// Release is the content of a release, as it is now (see For).
func (a *AuditSource) Release(ctx context.Context, id string) (resource.Driver, error) {
	state, err := a.load(ctx, id)
	if err != nil {
		return nil, err
	}
	return pinned{state.driver, time.Time{}}, nil
}

// load reads a release, or takes it from the releases read last.
func (a *AuditSource) load(ctx context.Context, id string) (*releaseState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if state, ok := a.cache[id]; ok {
		return state, nil
	}
	release, err := a.store.GetRelease(ctx, id)
	if errors.Is(err, publish.ErrReleaseNotFound) {
		return nil, pipeline.Errorf(http.StatusNotFound, "release not found")
	}
	if err != nil {
		return nil, err
	}
	state, err := loadRelease(ctx, a.store, release, a.trees, a.trustForwarded, a.log)
	if err != nil {
		return nil, err
	}
	if len(a.cache) >= 8 {
		a.cache = map[string]*releaseState{}
	}
	a.cache[id] = state
	return state, nil
}

// toPinned sends a request without a pin that a page of the audit server with one made (its Referer, of the same host)
// to the same address with the pin of that page: the release, and the time. A page as the release keeps its HTML names
// no pin in its links, nor in the addresses of its styles and images, which would show the active release otherwise.
func (a *AuditSource) toPinned(r *http.Request) error {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return nil
	}
	referer, err := url.Parse(r.Header.Get("Referer"))
	if err != nil || !strings.EqualFold(referer.Host, a.requestHost(r)) {
		return nil
	}
	from, query := referer.Query(), r.URL.Query()
	pinnedTo := false
	for _, key := range []string{"release", "at"} {
		if value := from.Get(key); value != "" {
			query.Set(key, value)
			pinnedTo = true
		}
	}
	if !pinnedTo {
		return nil
	}
	target := url.URL{Path: r.URL.Path, RawQuery: query.Encode()}
	redirect := pipeline.Errorf(http.StatusFound, "found")
	redirect.Header = http.Header{"Location": {target.String()}}
	return redirect
}

// requestHost is the host the request was sent to, as the browser names it.
func (a *AuditSource) requestHost(r *http.Request) string {
	if a.trustForwarded {
		if forwarded := r.Header.Get("X-Forwarded-Host"); forwarded != "" {
			host, _, _ := strings.Cut(forwarded, ",")
			return strings.TrimSpace(host)
		}
	}
	return r.Host
}

// VisitorsElsewhere sends the requests for the functions of the live server for visitors (the form to subscribe, the
// forms of the accounts, see package visitor), which the audit server does not have, to the live site at its public
// address: those below the prefix of the site (site.Site.Functions). A page as the release keeps its HTML links to
// them as the live site shows it.
func (a *AuditSource) VisitorsElsewhere(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		unpinned := r.Clone(r.Context())
		unpinned.Header.Del("Referer") // the sites of the release of the address, without a redirect to it
		_, sites, err := a.For(unpinned)
		var contentSite *site.Site
		if err == nil && sites != nil {
			contentSite = sites.Resolve(r)
		}
		if contentSite == nil || contentSite.BaseURL == "" || !contentSite.UnderFunctions(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		query := r.URL.Query()
		query.Del("release")
		query.Del("at")
		target := strings.TrimSuffix(contentSite.BaseURL, "/") + r.URL.Path
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
		//nolint:gosec // G710: the address of the site, with the path of the request
		http.Redirect(w, r, target, http.StatusFound)
	})
}
