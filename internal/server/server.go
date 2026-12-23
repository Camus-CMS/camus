// Package server wires all components together depending on the operating mode.
package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path"
	"slices"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/a11y"
	"github.com/camus-cms/camus/internal/access"
	"github.com/camus-cms/camus/internal/admin"
	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/alarm"
	"github.com/camus-cms/camus/internal/analytics"
	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/buildinfo"
	"github.com/camus-cms/camus/internal/cache"
	"github.com/camus-cms/camus/internal/catalog"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/draft"
	"github.com/camus-cms/camus/internal/journal"
	"github.com/camus-cms/camus/internal/langpack"
	"github.com/camus-cms/camus/internal/linkcheck"
	"github.com/camus-cms/camus/internal/livenotify"
	"github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/pipeline"
	"github.com/camus-cms/camus/internal/plugins"
	"github.com/camus-cms/camus/internal/previewlink"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/search"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/task"
	"github.com/camus-cms/camus/internal/telemetry"
	"github.com/camus-cms/camus/internal/theme"
	"github.com/camus-cms/camus/internal/translation"
	"github.com/camus-cms/camus/internal/transport"
	"github.com/camus-cms/camus/internal/trash"
	"github.com/camus-cms/camus/internal/ui"
	"github.com/camus-cms/camus/internal/usersettings"
	"github.com/camus-cms/camus/internal/visitor"
	"github.com/camus-cms/camus/internal/workspace"
	"github.com/camus-cms/camus/plugin"
)

// Server answers the requests of one mode.
type Server struct {
	http.Handler
	wait    func()                 // nil: nothing writes in the background
	notices net.Addr               // see Notices
	names   func(host string) bool // see Names; nil: none
	serves  func() bool            // see Serves; nil: not a live server
	// audit hears of what changes content, rights or operation, and of the sign-ins (see package audit): on the
	// editorial and the audit server; nil on a live server, which changes none of them.
	audit audit.Recorder
}

// Notices is where a live server hears of a new release (live.notify.listen), nil where it does not.
func (s *Server) Notices() net.Addr { return s.notices }

// Names says whether host (lower case, without a port) is one the server is for by name: a host a site names in its
// hosts, on the live server as of the release it serves and on the editorial server, unless it has an address of its
// own (editorial.own_host), as of its working tree; and on the editorial server the host of editorial.url. Never one
// behind "*.", nor one only the default site takes. The certificates of ACME are got for these (see certs.ACME).
func (s *Server) Names(host string) bool { return s.names != nil && s.names(host) }

// Serves says whether a live server serves a site: false before the first release, or while no published release
// holds one, and on the editorial and the audit server.
func (s *Server) Serves() bool { return s.serves != nil && s.serves() }

// Wait returns once the work of the server in the background, which writes to the store, has stopped after the context
// of New ended: on the editorial server the preparations of releases and the requests going live at their time, on a
// live server the statistics, which write a last time what they counted. Only then may another editorial server begin
// on the same storage (see package leader), and the program end.
func (s *Server) Wait() {
	if s.wait != nil {
		s.wait()
	}
}

// Stop records that the server stops (audit.ActionServerStop), once it has stopped serving and its work in the
// background has ended (see Wait), and closes what keeps the audit events.
func (s *Server) Stop() {
	if s.audit == nil {
		return
	}
	ctx := context.Background()
	stopped := audit.Event{Action: audit.ActionServerStop, Result: audit.ResultOK}
	if err := audit.Record(ctx, s.audit, stopped); err != nil {
		slog.Default().Error("audit: the stop of the server could not be recorded", "err", err)
	}
	if closer, ok := s.audit.(io.Closer); ok {
		if err := closer.Close(); err != nil {
			slog.Default().Error("audit: closing", "err", err)
		}
	}
}

// New builds the HTTP handler. Background goroutines end with ctx. On the editorial and the audit server every action
// that changes content, rights or operation, and every sign-in, is recorded (see package audit), beginning with the
// start of the server: a server whose start cannot be recorded does not start.
func New(ctx context.Context, cfg *config.Config, log *slog.Logger) (*Server, error) {
	build := &builder{
		cfg: cfg, log: log, mux: http.NewServeMux(), stores: &stores{cfg: cfg, services: cfg.BucketServices()},
	}
	if cfg.Mode == config.ModeEditorial {
		build.alarm = &alarm.Clock{}
	}
	if cfg.Mode != config.ModeLive {
		rec, err := audit.Open(ctx, cfg, log)
		if err != nil {
			return nil, fmt.Errorf("audit: %w", err)
		}
		build.audit = rec
	}
	if cfg.Mode != config.ModeAudit { // the audit server shows any release, live or not
		sealer, err := openSealer(ctx, cfg, build.audit)
		if err != nil {
			return nil, err
		}
		build.sealer = sealer
	}
	rendering, err := newContent(ctx, cfg, log)
	if err != nil {
		return nil, err
	}
	if cfg.Mode != config.ModeAudit {
		if err := build.watchSwitchOffs(ctx, rendering.themes); err != nil {
			return nil, err
		}
	}
	if rendering.variants.Enabled() {
		webpFrom, avifFrom := media.Encoders()
		log.Info("image encoders", "webp", webpFrom, "avif", avifFrom)
	}
	if build.policy, err = openSignInPolicy(cfg); err != nil {
		return nil, err
	}
	if err := build.checkDevUser(); err != nil {
		return nil, err
	}
	authSvc, err := build.setupAuth(ctx)
	if err != nil {
		return nil, err
	}
	var mode modeSetup
	switch cfg.Mode {
	case config.ModeEditorial:
		mode, err = build.setupEditorial(ctx, authSvc, rendering)
	case config.ModeLive:
		mode, err = build.setupLive(ctx, rendering)
	case config.ModeAudit:
		mode, err = build.setupAudit(ctx)
	}
	if err != nil {
		return nil, err
	}
	if cfg.Mode == config.ModeLive { // among the functions: /-/healthz
		registerHealth(mode.functions, "/"+telemetry.HealthFunction, "/"+telemetry.ReadyFunction, mode.ready)
	} else {
		registerHealth(build.mux, telemetry.HealthPath, telemetry.ReadyPath, mode.ready)
	}
	if cfg.Mode != config.ModeLive {
		build.mux.HandleFunc("GET /robots.txt", disallowAll)
	}

	engine, err := build.newEngine(mode, rendering)
	if err != nil {
		return nil, err
	}
	var pages, query http.Handler = engine, engine.Query()
	if mode.workspaces != nil { // in the workspace the one who asks works in
		pages = enterWorkspace(mode.workspaces, &cfg.Authz, log, pages)
		query = enterWorkspace(mode.workspaces, &cfg.Authz, log, query)
	}
	if cfg.Mode != config.ModeAudit { // among the functions: /-/pages.json, answered as the lists of a page are
		if mode.functions == nil {
			mode.functions = http.NewServeMux()
		}
		mode.functions.Handle("GET /"+pipeline.QueryFunction, query)
	}
	if audit, ok := mode.sources.(*AuditSource); ok {
		// Whoever is no auditor learns nothing of the releases, not even whether one is there: the role comes before
		// the release is looked up (the pipeline asks for it again, with the rest of the access).
		pages = requireRoles(&cfg.Authz, cfg.PageRoles(), nil, audit.VisitorsElsewhere(pages))
	}
	if mode.visitors != nil { // the forms of a subscribe page and of an account page post to the page
		// the editorial server: only its people sign in as visitors, and only for them does it read what a site offers
		// its visitors, which reads every page of the site
		var guard func(http.Handler) http.Handler
		if cfg.Mode == config.ModeEditorial {
			guard = func(h http.Handler) http.Handler { return requireEditor(&cfg.Authz, h) }
		}
		build.mux.Handle("/", mode.visitors.Pages(pages, guard))
	} else {
		build.mux.Handle("/", pages)
	}
	if cfg.Mode == config.ModeEditorial {
		releases, err := build.newReleaseEngine(mode, rendering)
		if err != nil {
			return nil, err
		}
		build.registerEditorial(pages, releases, mode)
		if mode.links != nil {
			grantedMode := modeSetup{sources: mode.sources, granted: true, sight: mode.sight}
			granted, err := build.newEngine(grantedMode, rendering)
			if err != nil {
				return nil, err
			}
			links := &previewLinks{
				links: mode.links, engine: granted, sites: mode.sites, workspaces: mode.workspaces,
				person: mode.person, audit: build.audit, log: log, trustForwarded: cfg.TrustForwardedHost,
				languages: mode.languages,
			}
			links.register(build.mux)
		}
	}
	if cfg.TrustForwardedHost && len(cfg.TrustedProxies) == 0 {
		log.Warn(
			"trust_forwarded_host is on without trusted_proxies: " +
				"the X-Forwarded-* headers of every client are believed; " +
				"list the addresses of the proxies, or make sure nothing else can reach this port",
		)
	}
	var handler http.Handler = build.mux
	if mode.functions != nil {
		handler = functionsFirst(mode.siteOf, mode.functions, handler)
	}
	if mode.requested != nil {
		handler = onRequest(mode.requested, handler)
	}
	if cfg.Mode != config.ModeLive {
		handler = noIndex(handler)
	}
	handler = forwardedHeaders(cfg.TrustForwardedHost, cfg.TrustedProxyRanges(), handler)
	if err := audit.Start(ctx, build.audit); err != nil {
		return nil, fmt.Errorf("audit: %w", err)
	}
	started := audit.Event{
		Action: audit.ActionServerStart, Result: audit.ResultOK,
		Details: map[string]any{"mode": cfg.Mode, "version": buildinfo.Version()},
	}
	if details := transport.Details(); details != nil {
		started.Details["transport"] = details
	}
	if record := cfg.Record(); record.File != "" {
		started.Details["config"] = record
	}
	if err := audit.Record(ctx, build.audit, started); err != nil {
		return nil, fmt.Errorf("audit: the start cannot be recorded: %w", err)
	}
	if authSvc != nil { // the sessions that end by themselves leave the list (see auth.Service.Run)
		var sweeping sync.WaitGroup
		sweeping.Go(func() { authSvc.Run(ctx) })
		wait := mode.wait
		mode.wait = func() {
			sweeping.Wait()
			if wait != nil {
				wait()
			}
		}
	}
	observed := telemetry.Options{Access: cfg.Log.AccessLog(), ServerTiming: cfg.Log.ServerTiming}
	return &Server{
		Handler: telemetry.Observe(log, observed, handler), wait: mode.wait, notices: mode.notices,
		names: names(cfg, mode), serves: serves(mode), audit: build.audit,
	}, nil
}

// serves is Server.Serves of a mode: on a live server whether its release holds a site. It is asked for a request
// (see app.byPath), and looks for a new release as a request does (see ActiveSource.LookOnRequest).
func serves(mode modeSetup) func() bool {
	active, ok := mode.sources.(*ActiveSource)
	if !ok {
		return nil
	}
	return func() bool {
		active.lookIfDue()
		_, sites, _ := active.For(nil)
		return sites != nil && len(sites.Sites()) > 0
	}
}

// names is Server.Names of a mode.
func names(cfg *config.Config, mode modeSetup) func(host string) bool {
	switch cfg.Mode {
	case config.ModeLive:
		active, ok := mode.sources.(*ActiveSource)
		if !ok {
			return nil
		}
		return func(host string) bool {
			_, sites, _ := active.For(nil)
			return sites != nil && sites.Names(host)
		}
	case config.ModeEditorial:
		own := cfg.EditorialHost()
		return func(host string) bool {
			if host == own && own != "" {
				return true
			}
			return !cfg.Editorial.OwnHost && mode.sites != nil && mode.sites.Registry().Names(host)
		}
	}
	return nil
}

// onRequest calls requested for every request but the probes and the wakes, which come when nobody works.
func onRequest(requested func(), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case telemetry.HealthPath, telemetry.ReadyPath, WakePath:
		default:
			requested()
		}
		next.ServeHTTP(w, r)
	})
}

// noIndex keeps search engines out of the editorial and the audit server, should one of them be reachable from the
// internet: every answer (pages, media, the UI, the login) says so in its header, and /robots.txt turns every crawler
// away (disallowAll). The working tree, drafts and old releases must never turn up in a search.
func noIndex(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		next.ServeHTTP(w, r)
	})
}

// disallowAll is the robots.txt of the editorial and the audit server, for every host (see noIndex).
func disallowAll(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, "User-agent: *\nDisallow: /\n")
}

// builder holds what every part of the handler is built from: the configuration, the log, the routes and the stores.
type builder struct {
	cfg    *config.Config
	log    *slog.Logger
	mux    *http.ServeMux
	stores *stores
	audit  audit.Recorder // nil on a live server (see Server.audit)
	// policy is the rule of the program about the sessions (see RegisterSignInPolicy); nil for none.
	policy auth.SignInPolicy
	// sealer seals the activations and checks their seals (see RegisterSealer); nil for none.
	sealer publish.Sealer
	// alarm rings the loops of the editorial server that work at times, when something outside wakes it (see
	// wake.go); nil on the other servers.
	alarm *alarm.Clock
	// switchOffs are the versions of packages their catalogs switched off (see watchSwitchOffs); nil on the audit
	// server, which shows a release as it was.
	switchOffs *catalog.SwitchOffWatch
}

// content is what turns models and files into responses: the themes, the policy for media, the image variants and the
// renderer built from them.
type content struct {
	themes   *theme.Manager
	media    *media.Policy
	variants *media.Variants
	renderer *render.Renderer
	offers   *offers // what the sites offer to subscribe to by e-mail; nil: the server keeps no subscriptions
}

// newContent loads the themes and starts the image variants, whose janitor runs until ctx ends.
func newContent(ctx context.Context, cfg *config.Config, log *slog.Logger) (content, error) {
	themes, err := theme.NewManager()
	if err != nil {
		return content{}, err
	}
	// the editorial UI shows theme errors; live falls back if necessary
	themes.Strict = cfg.Mode == config.ModeEditorial
	variants, err := media.NewVariants(cfg.VariantsConfig())
	if err != nil {
		return content{}, err
	}
	go variants.RunJanitor(ctx, 10*time.Minute)
	policy := media.NewPolicy(cfg.Media.Extensions)
	renderer := render.New(themes, policy, variants)
	renderer.Translations = &translation.Cache{}
	// The overviews offer subscriptions by e-mail (subscriptions.go), on the subscribe pages of the sites; the audit
	// server has no pages for visitors.
	var subscriptions *offers
	if cfg.Visitors.Dir != "" {
		subscriptions = newOffers(log)
		renderer.SubscribePage = subscriptions.page
	}
	renderer.VisitorsElsewhere = cfg.Mode == config.ModeAudit
	// The search finds what a release holds (see publish/search.go); the editorial server also the working tree.
	renderer.Search = &search.Catalog{}
	if cfg.Mode == config.ModeEditorial {
		renderer.Search.Pages, renderer.Search.View = renderer.Documents, workspace.NameFrom
	}
	return content{themes: themes, media: policy, variants: variants, renderer: renderer, offers: subscriptions}, nil
}

// checkDevUser refuses a development user on an address that other machines can reach, and drops it on a live server.
func (b *builder) checkDevUser() error {
	cfg, log := b.cfg, b.log
	if cfg.Authz.DevUser == "" {
		return nil
	}
	switch {
	case cfg.Mode == config.ModeLive:
		// A live server never needs a development user, and it could see every protected page (see package access).
		log.Warn("authz.dev_user is ignored in live mode")
		cfg.Authz.DevUser, cfg.Authz.DevRoles = "", nil
	case !isLoopbackAddress(cfg.Listen) && !cfg.Authz.DevAllowRemote:
		return fmt.Errorf(
			"authz.dev_user makes every request an administrator, but the server listens on %q, "+
				"which other machines can reach. Listen on a loopback address (127.0.0.1:8080), "+
				"comment out dev_user to use the built-in login, "+
				"or set authz.dev_allow_remote: true if you really mean it",
			cfg.Listen,
		)
	default:
		log.Warn("authz.dev_user is set: every request acts as this user with all roles. Local development only!")
	}
	return nil
}

// setupAuth starts the built-in login with its providers if it is enabled (nil otherwise), refuses providers without
// it, and warns when the editorial API has no way of signing in at all.
func (b *builder) setupAuth(ctx context.Context) (*auth.Service, error) {
	cfg := b.cfg
	if cfg.LocalAuthEnabled() {
		bucket, err := OpenAccounts(ctx, cfg, AccountsDir(cfg))
		if err != nil {
			return nil, err
		}
		return setupLocalAuth(cfg, b.log, b.mux, b.audit, b.policy, bucket)
	}
	if cfg.Mode != config.ModeLive && len(cfg.Authz.Providers) > 0 {
		return nil, fmt.Errorf(
			"authz.providers sign people in to the accounts of the built-in user management, which is off " +
				"(authz.local.enabled is false, or authz.user_header or authz.dev_user is set)",
		)
	}
	if cfg.Mode != config.ModeLive && cfg.Authz.UserHeader == "" && cfg.Authz.DevUser == "" {
		b.log.Warn(
			"no authentication is configured (authz.local.enabled is false and neither authz.user_header " +
				"nor authz.dev_user is set): every request to the editorial API is refused",
		)
	}
	return nil, nil
}

// modeSetup is what the mode of the server brings to the handler: where the content comes from and whether it is
// ready; on the editorial server also the drafts of direct editing and the sites of the working tree.
type modeSetup struct {
	sources pipeline.SourceProvider
	// languages: the language packs of the editorial UI (editorial only, see langpack.For)
	languages func() *langpack.Set
	ready     func() bool   // nil: always ready
	drafts    draft.Source  // editorial only
	sites     *site.Watcher // editorial only
	// saves: the states the pages were saved in (editorial only, where the audit keeps them; nil: none), for the
	// history of a page
	saves pipeline.Saves
	// releases: the store of the releases (editorial only), for the preview of a page as a release holds it
	releases publish.Store
	wait     func() // see Server.Wait; nil: nothing writes in the background
	// public: the pages as everybody sees them on a live site, with nobody signed in and nothing cached (the
	// announcements of the subscriptions on the editorial server, see subscriptions.go)
	public bool
	// workspaces: the workspaces of the editorial server; the preview shows the one whoever looks works in
	workspaces *workspace.Manager
	// decides says whether somebody decides about the requests of the four-eyes approval also without the role
	// editor (editorial only, see admin.API.Decides): they see a page as the release of a request holds it
	decides func(*authz.Principal) bool
	// alsoSee says who sees the pages besides those with the roles of the mode (nil: nobody): the preview of the
	// releases on the editorial server, to whoever decides about requests
	alsoSee func(*authz.Principal) bool
	// sight: the sites whose hidden parts the pages keep out of sight of everybody who does not see them (editorial
	// only, see pipeline.Sight; nil: nothing is hidden)
	sight site.Provider
	// visitors: the accounts of the visitors and the subscriptions (nil: none); the form of a subscribe page posts to
	// the page (see visitor.Service.SubscribePage)
	visitors *visitor.Service
	// visits counts the visits of the sites (live only, with analytics.dir; nil: nothing is counted)
	visits *analytics.Counter
	// comments puts the comments of the visitors into the pages (live only, with visitors.dir; nil: none)
	comments pipeline.Comments
	// notices: where a live server hears of a new release (live.notify.listen; nil: nowhere)
	notices net.Addr
	// functions: the functions for the visitors at their addresses below the prefix of a site (see functionsFirst):
	// all of them on a live server, the pages of the subscriptions on the editorial server; nil: none. siteOf is the
	// site of a request, and whether its host names it.
	functions *http.ServeMux
	siteOf    func(*http.Request) (contentSite *site.Site, explicit bool)
	// links: the preview links (editorial only, where they are on; see previewlinks.go), and person, somebody as the
	// editorial server knows them now, for whom a link was made by
	links  *previewlink.Store
	person func(ctx context.Context, user string) (who *authz.Principal, known bool)
	// granted: the pipeline of the preview links, which signs nobody in, caches nothing and heeds the grant of the
	// link of a request (see pipeline.Grant)
	granted bool
	// requested hears of every request but the probes and the wakes (editorial only; nil: nobody): the working tree
	// looks at its storage anew where that is due (see resource.VFS.LookIfDue)
	requested func()
}

// setupEditorial builds the working tree from the mounts, with the site store, the drafts and the user settings, and
// registers the admin API on mux.
func (b *builder) setupEditorial(
	ctx context.Context,
	authSvc *auth.Service,
	rendering content,
) (modeSetup, error) {
	cfg, log := b.cfg, b.log
	vfs, err := b.stores.workingTree(ctx, log)
	if err != nil {
		return modeSetup{}, err
	}
	// a mount in a bucket writes its hash list; the requests list it anew (see modeSetup.requested)
	go vfs.Run(ctx)
	// something outside wakes the loops that work at times
	if err := b.registerWake(); err != nil {
		return modeSetup{}, err
	}
	// whoever records the events may watch the working tree for changes from outside (see audit.TreeWatcher)
	audit.WatchTree(b.audit, vfs)
	store, err := b.stores.releases(ctx)
	if err != nil {
		return modeSetup{}, err
	}
	// every release written, made live or deleted, every approval recorded; every activation then sealed
	store = publish.Audited(publish.Sealed(store, b.sealer), b.audit)
	// The sites are those of the site store in the working tree: read again after every change through the API, and
	// every few seconds, since its files may be written from outside as well (see site.Watcher).
	sites, err := site.NewWatcher(ctx, vfs, cfg.TrustForwardedHost, log)
	if err != nil {
		return modeSetup{}, err
	}
	go sites.Run(ctx, cfg.Duration(cfg.Live.PollInterval))
	// The language packs of the UI, its sign-in pages and the e-mails to the editors: those of the working tree.
	languages := func() *langpack.Set { return langpack.For(context.Background(), vfs) }
	if authSvc != nil {
		authSvc.Languages = languages
	}
	if authSvc != nil { // an API token may be limited to sites its account sees (see auth.Service.Sites)
		authSvc.Sites = func(who *authz.Principal) []string {
			var names []string
			for _, contentSite := range sites.Registry().Sites() {
				if contentSite.Admits(who) {
					names = append(names, contentSite.Name)
				}
			}
			return names
		}
	}
	// The drafts of direct editing, the user settings, the journal, the tasks and the workspaces have storages of their
	// own, outside the virtual file system, in a directory, a database or a bucket (see config.Drafts,
	// config.UserSettings, config.Journal, config.Tasks and config.Workspaces).
	draftRW, err := b.stores.private(ctx, "drafts", cfg.Drafts)
	if err != nil {
		return modeSetup{}, err
	}
	settingsRW, err := b.stores.private(ctx, "user_settings", cfg.UserSettings)
	if err != nil {
		return modeSetup{}, err
	}
	journalRW, err := b.stores.private(ctx, "journal", cfg.Journal)
	if err != nil {
		return modeSetup{}, err
	}
	tasksRW, err := b.stores.private(ctx, "tasks", cfg.Tasks)
	if err != nil {
		return modeSetup{}, err
	}
	workspacesRW, err := b.stores.private(ctx, "workspaces", cfg.Workspaces)
	if err != nil {
		return modeSetup{}, err
	}
	changes := journal.New(journalRW).Witnessed(journal.WitnessOf(b.audit), "")
	publisher := &publish.Publisher{
		Alarm:   b.alarm,
		Store:   store,
		Sites:   sites,
		Hasher:  publish.NewHasher(cfg.HashCacheFile()),
		Authors: changes,
		Access:  &access.Cache{},
	}
	if cfg.PublishVariants() { // the image variants of a release are made before it is written (publish/variants.go)
		publisher.Pages, publisher.Variants = rendering.renderer, rendering.variants
		// by the replicas standing by as well (editorial.workers, see workers.go)
		pool, err := b.workerPool()
		if err != nil {
			return modeSetup{}, err
		}
		if pool != nil {
			publisher.Workers = pool
		}
	}
	publisher.Search = rendering.renderer // and what the search knows of its pages (publish/search.go)
	// and checks the pages a release changes for what keeps people out, where a site requires it (accessibility.go)
	checkOptions := a11y.OptionsOf(languages)
	publisher.Accessibility = func(
		ctx context.Context, src resource.Driver, contentSite *site.Site, pageModel *model.Model,
	) (*a11y.Report, error) {
		return a11y.Page(ctx, rendering.renderer, src, src, contentSite, pageModel, time.Now(), checkOptions)
	}
	// and the HTML of its pages as visitors get them (publish/html.go)
	if cfg.PublishHTML() {
		gates, err := b.newEngine(modeSetup{}, rendering) // the phases that decide what visitors may see
		if err != nil {
			return modeSetup{}, err
		}
		publisher.HTML = releaseHTML{
			renderer: rendering.renderer, engine: gates, profile: htmlProfile(cfg, rendering.variants),
		}
		publisher.HTMLHorizon = cfg.HTMLHorizon()
	}
	// Only who publishes the site may change who may see a page, a file or a folder of it; every write is asked (see
	// access.Guard).
	mayChangeAccess := func(ctx context.Context, contentSite *site.Site) bool {
		who := authz.PrincipalFrom(ctx)
		return who == nil || contentSite.Publishes(who) // nobody: the server itself, not a request
	}
	settings := usersettings.NewStore(settingsRW)
	// The workspaces stand on the active release, and are read and written through the same checks as the working
	// tree, each with a journal of its own (see package workspace).
	workspaces := &workspace.Manager{
		Store: workspacesRW, Sites: sites, Live: liveBase(store, b.sealer), Choices: settings, Audit: b.audit,
		Wrap: func(view *workspace.View, changes *journal.Journal) (resource.ReadWriter, resource.ReadWriter) {
			raw := &journal.Writer{
				RW: view, Journal: changes, Hash: publisher.HashOf, User: authz.UserFrom,
				Audit: b.audit, Workspace: view.Workspace().Name,
			}
			raw.Check = (&access.Guard{Src: view, Sites: sites, May: mayChangeAccess}).Check
			return &linkcheck.Guard{RW: raw, Sites: sites}, raw
		},
	}
	// Every write of the API to the working tree is recorded in the journal, with the user of the request: that is how
	// the approval knows who wrote the changes of a release. What an exclusive workspace holds is not written here.
	recorded := &journal.Writer{RW: vfs, Journal: changes, Hash: publisher.HashOf, User: authz.UserFrom, Audit: b.audit}
	accessCheck := (&access.Guard{Src: vfs, Sites: sites, May: mayChangeAccess}).Check
	recorded.Check = func(ctx context.Context, resourcePath string, data []byte, deleting bool) error {
		if err := workspaces.Check(ctx, resourcePath, data, deleting); err != nil {
			return err
		}
		return accessCheck(ctx, resourcePath, data, deleting)
	}
	workspaces.Tree = recorded // the changes of a workspace taken into the working tree are checked and recorded
	guard := &linkcheck.Guard{RW: recorded, Sites: sites}
	// What a workspace published goes into the working tree, wherever that still holds what was live before.
	publisher.WentLive = func(ctx context.Context, release *publish.Release) {
		if release.Workspace == "" {
			return
		}
		followed, err := publisher.FastForward(ctx, release, recorded)
		if err != nil {
			log.ErrorContext(ctx, "bringing what a workspace published into the working tree", "release", release.ID,
				"workspace", release.Workspace, "err", err)
			return
		}
		log.InfoContext(ctx, "the working tree follows what a workspace published", "release", release.ID,
			"workspace", release.Workspace, "files", followed)
		if err := sites.Reload(ctx); err != nil {
			log.WarnContext(ctx, "read the site store", "err", err)
		}
	}
	draftStore := draft.NewStore(draftRW)
	pruneDrafts(ctx, draftStore, vfs, workspaces, log)
	// The states the pages were saved in, where the audit keeps the content of every save: those of the working tree,
	// or of the workspace a request works in (see journal.Saves).
	journalOf := func(ctx context.Context) *journal.Journal {
		if name := workspace.NameFrom(ctx); name != "" {
			return workspaces.Journal(name)
		}
		return changes
	}
	saves := journal.NewSaves(b.audit, journalOf)
	// What a request reads and writes: the working tree, or the workspace whoever makes it works in; never a site or a
	// hidden part of one they may not see (see site.Registry.Hides), and nothing they may not change: outside the sites
	// of an API token limited to them, or in a part whose people keep them out (see site.Registry.Bars).
	hides := func(ctx context.Context, p string) bool {
		return !site.AllSites(ctx) && sites.Registry().Hides(authz.PrincipalFrom(ctx), p)
	}
	unseen := func(ctx context.Context, p string) bool {
		return !site.AllSites(ctx) && sites.Registry().Unseen(authz.PrincipalFrom(ctx), p)
	}
	bars := func(ctx context.Context, p string) error {
		if site.AllSites(ctx) {
			return nil
		}
		return sites.Registry().Bars(authz.PrincipalFrom(ctx), p)
	}
	guarded := &workspace.Switch{Default: guard, Hides: hides, Unseen: unseen, Bars: bars}
	rules, err := openApprovalRules(cfg)
	if err != nil {
		return modeSetup{}, err
	}
	api := &admin.API{
		Alarm:              b.alarm,
		Guarded:            guarded,
		Raw:                &workspace.Switch{Default: recorded, Raw: true, Hides: hides, Unseen: unseen, Bars: bars},
		Workspaces:         workspaces,
		TrustForwardedHost: cfg.TrustForwardedHost,
		Publisher:          publisher,
		PublishWait:        cfg.Duration(cfg.Publish.Wait),
		Approval: admin.ApprovalPolicy{
			Required:       cfg.Approval.Required,
			DenyExternal:   cfg.Approval.ExternalChanges == "deny",
			EmergencyRoles: cfg.Approval.EmergencyRoles,
			Rules:          rules,
		},
		Sites:         sites,
		Library:       cfg.Mounted(site.LibraryDir),
		Media:         rendering.media,
		MaxUpload:     cfg.Media.MaxUploadBytes,
		StripLocation: cfg.StripLocation(),
		ConvertHEIC:   cfg.ConvertHEIC(),
		UploadDir:     cfg.Media.UploadDir,
		Fetch:         importClient(cfg),
		Ratios:        rendering.variants.Ratios(),
		MaxPixels:     cfg.VariantsConfig().MaxPixels,
		Policy:        &cfg.Authz,
		Log:           log,
		Auth:          authSvc,
		Drafts:        draftStore,
		Saves:         saves,
		Journal:       journalOf,
		Renderer:      rendering.renderer,
		UserSettings:  settings,
		Languages:     languages,
		Tasks:         task.NewStore(tasksRW),
		Access:        publisher.Access, // the same indexes
		Audit:         b.audit,
		MCP:           cfg.MCPEnabled(),
		MCPOAuth:      cfg.MCPOAuth(),
	}
	api.Quota, api.LibraryQuota = cfg.MediaQuotas()
	sources, err := cfg.Catalog.CatalogSources()
	if err != nil {
		return modeSetup{}, err
	}
	// the versions the catalogs switched off, which it writes when it looks at them (see admin/catalog_switchoff.go)
	api.SwitchOffs = b.switchOffs
	if len(sources) > 0 { // the catalogs it installs extensions and themes from (see docs/CATALOG.md)
		api.Catalog = catalog.NewClient(sources)
		// when it first saw each version, for their minimum age, beside the releases (see catalog.SeenKey)
		api.Catalog.Seen, err = b.stores.bucket(ctx, "catalog_seen", cfg.Publish.Dir, objectstore.Group)
		if err != nil {
			return modeSetup{}, fmt.Errorf("the first sightings of the catalogs: %w", err)
		}
		// what the AI service found in their versions, for every administrator (see admin/catalog_review.go)
		api.CatalogReviews, err = b.stores.bucket(ctx, "catalog_reviews", cfg.Publish.Dir, objectstore.Group)
		if err != nil {
			return modeSetup{}, fmt.Errorf("the reviews of the catalogs: %w", err)
		}
	}
	for _, source := range sources {
		if source.Unsigned {
			log.Warn("a catalog without signatures: its packages are installed as they are; only for the development "+
				"of packages", "dir", source.Dir)
		}
	}
	// The people hear by e-mail of the requests they may decide about, of what became of theirs, and of their tasks.
	var running sync.WaitGroup
	if cfg.Notifies() {
		sender, err := mailSender(cfg, log)
		if err != nil {
			return modeSetup{}, err
		}
		queueRW, err := b.stores.private(ctx, "mail.queue", cfg.Mail.Queue)
		if err != nil {
			return modeSetup{}, err
		}
		api.Mail = &mail.Queue{
			Sender: sender, PerMinute: cfg.Mail.PerMinute, Log: log, Store: queueRW, Alarm: b.alarm,
		}
		if err := api.Mail.Load(ctx); err != nil { // what waited when the server stopped goes first
			return modeSetup{}, err
		}
		if api.EditorialURL = cfg.EditorialURL(); api.EditorialURL == "" {
			log.Warn("editorial.url is not set: the e-mails of the editorial server have no links into the UI, and " +
				"nobody can ask for a link to set a forgotten password")
		} else if authSvc != nil && cfg.Authz.Local.ResetByMail() {
			// a forgotten password: a link by e-mail, which leads to editorial.url (see auth/reset.go)
			authSvc.EnablePasswordReset(api.Mail, api.EditorialURL)
		}
		recorded, notify := api.Notifier()
		publisher.Recorded = recorded
		running.Go(func() { api.Mail.Run(ctx) })
		running.Go(func() { notify(ctx) })
		// the e-mails collected once a day (see admin/digest.go)
		running.Go(func() { api.Digests(ctx) })
		if rules != nil { // the deadlines the rules give the approvals (see admin/deadlines.go)
			running.Go(func() { api.Deadlines(ctx) })
		}
	}
	// It looks at the catalogs for new versions of what was installed from them, and for withdrawn ones; the
	// administrators hear of them where e-mail is set up (see admin/catalog_news.go).
	if every := cfg.Catalog.CheckEvery(); api.Catalog != nil && every > 0 {
		running.Go(func() { api.WatchCatalog(ctx, every) })
	}
	notifier, err := b.newNotifier()
	if err != nil {
		return modeSetup{}, err
	}
	if notifier != nil { // the live servers hear of every release that goes live (see package livenotify)
		running.Go(func() { notifier.Run(ctx) })
		api.LiveServers = notifier
	}
	// before the plugins run: the AI service, which the channels have write texts, and where what the plugins answer
	// about the new comments of the visitors goes
	withAI := func(host *plugins.Host) (err error) {
		host.OnVerdict = api.CommentVerdict
		api.AI, err = b.aiService(host)
		return err
	}
	var follower *plugins.Follower
	if len(cfg.Plugins) > 0 { // the plugins hear of the releases that go live, and offer their actions
		api.Plugins, follower, err = b.startPlugins(ctx, store, publisher, rendering.renderer, api.ChannelNote,
			api.ChannelWrite, withAI, &running)
		if err != nil {
			return modeSetup{}, err
		}
		if notifier != nil { // the events of a release go out once every live server serves it
			follower.Served = notifier.ServedRelease
			notifier.Served = api.Plugins.Served
		}
		api.ResendChannel = follower.Resend
	}
	if api.AI != nil {
		info := api.AI.Info()
		b.log.Info("AI assistance", "plugin", cfg.AI.Plugin, "provider", info.Name, "model", info.Model,
			"vision", info.Vision)
		if info.Model == "" {
			b.log.Warn("the plugin of the AI assistance has not told that it answers the requests of the AI service; "+
				"it is asked again", "plugin", cfg.AI.Plugin)
		}
		for _, function := range slices.Concat(ai.Functions, ai.ServerFunctions) {
			if name, ok := cfg.AI.Functions[function]; ok {
				info := api.AI.InfoOf(function)
				b.log.Info("AI assistance for "+function, "plugin", name, "provider", info.Name, "model", info.Model,
					"vision", info.Vision)
			}
		}
	}
	api.LibraryAI, api.AIHelp = cfg.AI.Library, cfg.AI.Help && api.AI != nil
	// Every release that goes live, a rollback too, is heard of at once rather than at the next look at the active
	// release (live.poll_interval): by the live servers, the plugins and the announcements of the subscriptions (see
	// startAnnouncer, which may not be started).
	announce := make(chan struct{}, 1)
	publisher.Activated = func(_ context.Context, activation publish.Activation) {
		if notifier != nil {
			notifier.Nudge(activation.ReleaseID)
		}
		if follower != nil {
			follower.Nudge()
		}
		select {
		case announce <- struct{}{}:
		default:
		}
	}
	// Where no program seals the activations, the releases of the requests with a time are prepared before it, and the
	// live servers make them live at their time themselves (see publish/upcoming.go): they are told of every change,
	// and learn the times so.
	publisher.Ahead = b.sealer == nil
	// Where one does, a release is built only on what the live servers serve: the release store is no longer trusted.
	publisher.Sealer = b.sealer
	publisher.UpcomingChanged = func(_ context.Context, live string) {
		if notifier != nil && live != "" {
			notifier.Nudge(live)
		}
	}
	if err := publisher.Start(ctx); err != nil { // takes up what an earlier run left to prepare
		return modeSetup{}, err
	}
	working := pipeline.StaticSource{D: guarded, Sites: sites}
	if api.Visitors, err = b.newVisitors(ctx, rendering, working, previewOverride(sites), nil, false); err != nil {
		return modeSetup{}, fmt.Errorf("visitors: %w", err)
	}
	var functions *http.ServeMux
	if api.Visitors != nil { // the link of an overview to its subscription works on the hosts of the sites here too
		editors := func(h http.Handler) http.Handler { return requireEditor(&cfg.Authz, h) }
		functions = http.NewServeMux()
		api.Visitors.RegisterSubscriptions(functions, editors)
	}
	wait := func() { publisher.Stopped(); running.Wait() }
	if api.Visitors != nil { // the entries of the forms whose time is over go, every hour
		running.Go(func() {
			every(ctx, time.Hour, nil, func(ctx context.Context) {
				if gone, err := api.Visitors.ExpireEntries(ctx); err != nil {
					b.log.Warn("forms: taking away the entries whose time is over", "err", err)
				} else if gone > 0 {
					b.log.Info("forms: took away the entries whose time is over", "entries", gone)
				}
				if gone, err := api.Visitors.ExpireComments(ctx); err != nil {
					b.log.Warn("comments: taking away the comments whose time is over", "err", err)
				} else if gone > 0 {
					b.log.Info("comments: took away the comments whose time is over", "comments", gone)
				}
			})
		})
		// the people who moderate hear of the new comments that wait, within a minute; a site without comments costs
		// no read of the store
		running.Go(func() { every(ctx, time.Minute, nil, api.TellOfComments) })
		if api.AI != nil { // the AI service checks the new comments of the sites that ask for it, within seconds
			running.Go(func() { every(ctx, admin.CheckEvery, nil, api.CheckComments) })
		}
	}
	if api.Visitors != nil && api.Plugins != nil { // the entries of the forms go to the plugins, every ten looks
		host, source := api.Plugins, cfg.EditorialURL()
		running.Go(func() {
			every(ctx, 10*cfg.Duration(cfg.Live.PollInterval), nil, func(ctx context.Context) {
				handFormEntries(ctx, sites.Registry().Sites(), api.Visitors, host, source, b.log)
			})
		})
	}
	if api.Visitors != nil { // the new entries of the overviews go to their subscribers
		announcing, announcer, err := b.startAnnouncer(ctx, api.Visitors, store, rendering, announce)
		if err != nil {
			return modeSetup{}, fmt.Errorf("subscriptions: %w", err)
		}
		api.OverviewFeed, api.LiveIssue, api.IssueDelay = announcer.Feed, announcer.Issue, announcer.Waits()
		// the newsletters as the working tree has them, as everybody would see them: what a publish would send, and
		// how an entry looks as an e-mail before it is published
		drafted, err := b.newEngine(modeSetup{sources: working, public: true}, rendering)
		if err != nil {
			return modeSetup{}, fmt.Errorf("subscriptions: %w", err)
		}
		api.Newsletters = func(ctx context.Context, st *site.Site, pages []string) (
			map[string][]visitor.NewsletterEntry, error,
		) {
			return newsletterEntries(ctx, guarded, drafted, rendering.themes, st, pages)
		}
		api.DraftIssue = func(ctx context.Context, st *site.Site, link string) (string, error) {
			return mailView(ctx, drafted, st, link)
		}
		// and as the release of a request for an approval has them: what approving it would send
		releases := NewAuditSource(store, b.cfg.TrustForwardedHost, b.log)
		submitted, err := b.newEngine(modeSetup{sources: releases, public: true}, rendering)
		if err != nil {
			return modeSetup{}, fmt.Errorf("subscriptions: %w", err)
		}
		api.RequestNewsletters = func(ctx context.Context, st *site.Site, release string, pages []string) (
			map[string][]visitor.NewsletterEntry, error,
		) {
			src, err := releases.Release(ctx, release)
			if err != nil {
				return nil, err
			}
			return newsletterEntries(ctx, src, inRelease(submitted, release), rendering.themes, st, pages)
		}
		wait = func() { publisher.Stopped(); running.Wait(); announcing() }
	}
	if stats := cfg.Search.Statistics; stats.Dir != "" {
		if api.SearchStatistics.Store, err = b.stores.bucket(ctx, "search.statistics", stats.Dir,
			objectstore.Group); err != nil {
			return modeSetup{}, fmt.Errorf("search.statistics: %w", err)
		}
		api.SearchStatistics.KeepDays = stats.KeepDays
	}
	if stats := cfg.Analytics; stats.Dir != "" {
		store, err := b.stores.bucket(ctx, "analytics", stats.Dir, objectstore.Group)
		if err != nil {
			return modeSetup{}, fmt.Errorf("analytics: %w", err)
		}
		api.Analytics.Reader, api.Analytics.KeepDays = &analytics.Reader{Store: store}, stats.KeepDays
		// the visitors of today as metrics (camus.analytics.visitors, …), with the goals and the time zones of the
		// sites as they are now
		go api.Analytics.Reader.Watch(ctx, time.Minute, func() []*site.Site { return sites.Registry().Sites() })
	}
	if cfg.PreviewLinksEnabled() { // addresses that show pages before they are published (see previewlinks.go)
		linksRW, err := b.stores.private(ctx, "preview_links", cfg.PreviewLinks)
		if err != nil {
			return modeSetup{}, err
		}
		api.PreviewLinks, api.PreviewLinkDays = previewlink.NewStore(linksRW), cfg.PreviewLinkDays()
		running.Go(func() { prunePreviewLinks(ctx, api.PreviewLinks, log) })
	}
	if cfg.TrashEnabled() { // what the editors delete, kept for some days (see admin/trash_api.go)
		trashRW, err := b.stores.private(ctx, "trash", cfg.Trash)
		if err != nil {
			return modeSetup{}, err
		}
		api.Trash = trash.New(trashRW, cfg.TrashKeep(), cfg.TrashMaxSize())
		running.Go(func() { pruneTrash(ctx, api.Trash, api.TrashGone, log) })
	}
	if err := b.openAdditions(ctx, api, &running); err != nil { // what a program adds (see RegisterAddition)
		return modeSetup{}, err
	}
	api.Register(b.mux)
	setup := modeSetup{
		requested:  vfs.LookIfDue,
		languages:  languages,
		sources:    working, // preview of the working tree (or a workspace), never cached
		drafts:     draftStore,
		sites:      sites,
		releases:   store,
		wait:       wait,
		workspaces: workspaces,
		visitors:   api.Visitors,
		functions:  functions,
		siteOf:     editorialSiteOf(sites),
		decides:    api.Decides,
		links:      api.PreviewLinks,
		person:     api.PersonOf,
		sight:      sites,
	}
	if saves != nil {
		setup.saves = saves
	}
	return setup, nil
}

// aiService makes the plugin the configuration names the provider of the AI assistance (see package ai), and those it
// names for single functions theirs; nil when it names none.
func (b *builder) aiService(host *plugins.Host) (*ai.Service, error) {
	cfg := b.cfg.AI
	if cfg.Plugin == "" {
		return nil, nil
	}
	provider, err := host.AI(cfg.Plugin)
	if err != nil {
		return nil, fmt.Errorf("ai.plugin: %w", err)
	}
	providers := map[string]*plugins.AIProvider{cfg.Plugin: provider} // by the name of the plugin, each once
	functions := map[string]ai.Provider{}
	for function, name := range cfg.Functions {
		if providers[name] == nil {
			if providers[name], err = host.AI(name); err != nil {
				return nil, fmt.Errorf("ai.functions.%s: %w", function, err)
			}
		}
		functions[function] = providers[name]
	}
	return ai.New(provider, ai.Options{
		DailyLimit: cfg.DailyLimit, Timeout: b.cfg.Duration(cfg.Timeout), Concurrency: cfg.Concurrency,
		Functions: functions, Log: b.log,
	}), nil
}

// startPlugins starts the plugins of the configuration (see package plugins), and what hands them the events of the
// releases that go live and of the times of their schedules, until ctx ends; running waits for them. onNote hears of
// every note of a plugin on a page that changed (see plugins.Host.OnNote); write has the AI service write a text of
// the sheet of a channel (see plugins.Host.Write); beforeRun is given the host before the plugins run.
func (b *builder) startPlugins(
	ctx context.Context, store publish.Store, publisher *publish.Publisher, renderer *render.Renderer,
	onNote func(context.Context, plugins.NoteChange),
	write func(ctx context.Context, siteName, address, by, channel string, entry plugin.SheetEntry) (string, error),
	beforeRun func(*plugins.Host) error, running *sync.WaitGroup,
) (*plugins.Host, *plugins.Follower, error) {
	cfg := b.cfg
	data, err := b.stores.private(ctx, "plugin_data", cfg.PluginData)
	if err != nil {
		return nil, nil, err
	}
	host, err := plugins.New(cfg.Plugins, data, b.log)
	if err != nil {
		return nil, nil, err
	}
	host.Alarm = b.alarm
	if err := b.pluginRights(ctx, host); err != nil {
		return nil, nil, err
	}
	renderer.Plugins = host // the functions of the plugins, in the preview
	host.Show = func(
		ctx context.Context, src resource.Driver, contentSite *site.Site, pageModel *model.Model,
	) (*model.Model, error) {
		env, err := renderer.NewEnv(ctx, src, contentSite)
		if err != nil {
			return nil, err
		}
		return env.SetPage(pageModel), nil
	}
	host.Describe = func( // what schema.org says of a page, for the channels above all (see render.Env.Describe)
		ctx context.Context, src resource.Driver, contentSite *site.Site, pageModel *model.Model,
	) (map[string]any, error) {
		env, err := renderer.NewEnv(ctx, src, contentSite)
		if err != nil {
			return nil, err
		}
		return env.Describe(env.SetPage(pageModel)), nil
	}
	host.OnNote, host.Write = onNote, write
	// the plugins check the pages before they go live (see plugins/checks.go), and reach their stores through the API
	// of Camus (see plugins/api.go)
	publisher.Checks = host
	b.mux.Handle(plugins.APIPath, host.API())
	if err := beforeRun(host); err != nil {
		return nil, nil, err
	}
	if err := host.Load(ctx); err != nil { // what waited when the server stopped
		return nil, nil, err
	}
	running.Go(func() { host.Run(ctx) })
	host.Ready(ctx, 10*time.Second) // the first events and the UI know their manifests
	stop := host.Observe()
	go func() {
		<-ctx.Done()
		stop()
	}()
	follower := &plugins.Follower{
		Host: host, Store: store, Sealer: b.sealer, Alarm: b.alarm,
		Diff: func(ctx context.Context, id, base string) (*publish.Diff, error) {
			return publisher.DiffReleases(ctx, id, base, 10000)
		},
		Delay: cfg.PluginDelay(), Source: cfg.EditorialURL(), Log: b.log,
	}
	running.Go(func() { follower.Run(ctx, cfg.Duration(cfg.Live.PollInterval)) })
	for _, plug := range host.Plugins() {
		where := plug.URL
		if plug.Exec != "" {
			where = plug.Exec
		}
		manifest, ok := plug.Manifest()
		if !ok {
			b.log.Warn("a plugin did not tell its manifest yet; it is asked again", "plugin", plug.Name,
				"at", where, "err", plug.Status().Error)
			continue
		}
		b.log.Info("plugin", "plugin", plug.Name, "id", manifest.ID, "version", manifest.Version, "at", where)
	}
	return host, follower, nil
}

// setupLive serves the active release, which it looks for in the store when requests come. The image variants come with
// the release (see publish/variants.go); a release whose variants were made with another configuration of them is
// reported. With search.statistics it counts what visitors search for, with analytics.dir their visits.
func (b *builder) setupLive(ctx context.Context, rendering content) (modeSetup, error) {
	store, err := b.stores.liveReleases(ctx)
	if err != nil {
		return modeSetup{}, err
	}
	active := NewActiveSource(ctx, store, b.sealer, b.cfg.TrustForwardedHost, b.log)
	variants, html := rendering.variants, htmlProfile(b.cfg, rendering.variants)
	check := func(_ context.Context, _, after *releaseState) {
		profile := after.driver.VariantProfile()
		if variants.Enabled() && profile != "" && profile != variants.Profile() {
			b.log.Warn("the image variants of the release were made with another configuration (media.variants) "+
				"than this server's: the pages ask for others, which are converted here",
				"release", after.driver.Revision())
		}
		checkHTML(b.log, html, after.driver, time.Now())
	}
	check(ctx, nil, active.cur.Load())
	active.onSwitch = check
	active.LookOnRequest(b.cfg.Duration(b.cfg.Live.PollInterval))
	go active.Report(ctx)
	functions := http.NewServeMux() // the functions for the visitors, below the prefix of a site (see functionsFirst)
	var counting sync.WaitGroup     // the statistics, which write what they counted when the server stops
	var counter *analytics.Counter
	if stats := b.cfg.Analytics; stats.Dir != "" { // the visitor statistics (see package analytics)
		store, err := b.stores.bucket(ctx, "analytics", stats.Dir, objectstore.Group)
		if err != nil {
			return modeSetup{}, fmt.Errorf("analytics: %w", err)
		}
		trust := b.cfg.TrustForwardedHost
		counter = &analytics.Counter{
			Store: store, Replica: replicaName(), Keep: stats.KeepDays,
			Client: func(r *http.Request) string { return auth.ClientIP(r, trust) },
		}
		counting.Go(func() { counter.Run(ctx, time.Minute) })
		// the script of the statistics, for the sites that have it on, and what it tells (see analytics/beacon.go)
		functions.HandleFunc("GET /"+analytics.ScriptFunction, analytics.ServeScript)
		functions.HandleFunc("POST /"+analytics.BeaconFunction, func(w http.ResponseWriter, r *http.Request) {
			var contentSite *site.Site
			if _, sites, err := active.For(r); err == nil && sites != nil {
				contentSite = sites.Resolve(r)
			}
			counter.Beacon(w, r, contentSite)
		})
	}
	var formEvent func(*http.Request, *site.Site, string)
	if counter != nil { // a form of the visitors that was taken, at the page it was sent to
		formEvent = func(r *http.Request, st *site.Site, event string) {
			counter.Event(r, st, event, path.Clean("/"+site.PublicPath(r)))
		}
	}
	visitors, err := b.newVisitors(ctx, rendering, active, nil, formEvent, true)
	if err != nil {
		return modeSetup{}, fmt.Errorf("visitors: %w", err)
	}
	if visitors != nil { // visitors sign in on the site; a protected page sends them to its account page
		if err := visitors.StartProviders(); err != nil {
			return modeSetup{}, err
		}
		visitors.Register(functions, b.mux)
		visitors.RegisterComments(functions)
		b.cfg.Authz.Authenticators = append(b.cfg.Authz.Authenticators, visitors)
		b.cfg.Authz.Login = visitors.SignInAt
	}
	if stats := b.cfg.Search.Statistics; stats.Dir != "" { // what visitors search for (see search.Statistics)
		statistics, err := b.stores.bucket(ctx, "search.statistics", stats.Dir, objectstore.Group)
		if err != nil {
			return modeSetup{}, fmt.Errorf("search.statistics: %w", err)
		}
		recorder := &search.Statistics{Store: statistics, Replica: replicaName(), Keep: stats.KeepDays}
		rendering.renderer.Statistics = recorder
		counting.Go(func() { recorder.Run(ctx, time.Minute) })
	}
	if len(b.cfg.Plugins) > 0 { // the functions of the plugins with live: true, and their routes
		if err := b.startLivePlugins(ctx, rendering.renderer, active, functions); err != nil {
			return modeSetup{}, err
		}
	}
	notices, err := b.hearNotices(ctx, active)
	if err != nil {
		return modeSetup{}, err
	}
	return modeSetup{
		sources: active, ready: active.Ready, visitors: visitors, visits: counter, notices: notices,
		comments:  commentsOf(visitors),
		functions: functions, siteOf: active.siteOf, wait: counting.Wait,
	}, nil
}

// watchSwitchOffs reads the versions of packages their catalogs switched off, which lie beside the releases
// (publish.dir, see catalog.SwitchedOffKey), where the editorial server writes them and every server reads them anew
// while it serves, every live.poll_interval at most, and nothing while nobody asks: the themes serve a site that uses
// one without it (see theme.Switch).
func (b *builder) watchSwitchOffs(ctx context.Context, themes *theme.Manager) error {
	store, err := b.stores.bucket(ctx, "catalog_switched_off", b.cfg.Publish.Dir, objectstore.Group)
	if err != nil {
		return fmt.Errorf("the versions switched off: %w", err)
	}
	// as often as a live server looks for the release to serve: a switch-off reaches it as fast as a release would
	b.switchOffs = &catalog.SwitchOffWatch{Store: store, Log: b.log, Interval: b.cfg.Duration(b.cfg.Live.PollInterval)}
	// A server that starts while the store is away starts all the same (it is not ready until it reads a release),
	// and reads the list again at the next request.
	if err := b.switchOffs.Load(ctx); err != nil {
		b.log.ErrorContext(ctx, "the versions switched off cannot be read yet; the server reads them again", "err", err)
	}
	themes.Switch = b.switchOffs
	return nil
}

// themeSwitch is what the caches of the pages ask about the versions switched off; nil where nothing is watched.
func (b *builder) themeSwitch() theme.Switch {
	if b.switchOffs == nil {
		return nil
	}
	return b.switchOffs
}

// pluginRights reads what the administrators granted the plugins, which lies beside the releases (publish.dir, see
// plugins.RightsKey), where the editorial server writes it and every server reads it.
func (b *builder) pluginRights(ctx context.Context, host *plugins.Host) error {
	rights, err := b.stores.bucket(ctx, "plugin_rights", b.cfg.Publish.Dir, objectstore.Group)
	if err != nil {
		return fmt.Errorf("the rights of the plugins: %w", err)
	}
	host.Rights = rights
	return host.LoadRights(ctx)
}

// startLivePlugins runs the plugins a live server runs (live: true, see config.Plugin) until ctx ends: their functions
// for the templates, and their routes for the visitors among the functions of the live server (plugins.RouteFunction).
// They hear of no events.
func (b *builder) startLivePlugins(
	ctx context.Context, renderer *render.Renderer, active *ActiveSource, functions *http.ServeMux,
) error {
	host, err := plugins.New(b.cfg.Plugins, nil, b.log)
	if err != nil {
		return err
	}
	if err := b.pluginRights(ctx, host); err != nil {
		return err
	}
	host.NoEvents, host.TrustForwarded = true, b.cfg.TrustForwardedHost
	go host.Run(ctx)
	host.Ready(ctx, 10*time.Second) // the first pages get the answers of the functions
	stop := host.Observe()
	go func() {
		<-ctx.Done()
		stop()
	}()
	renderer.Plugins = host
	functions.Handle("/"+plugins.RouteFunction, host.Routes(func(r *http.Request) *site.Site {
		_, sites, err := active.For(r)
		if err != nil || sites == nil {
			return nil
		}
		return sites.Resolve(r)
	}))
	// the feeds of the channels whose targets fetch what is sent to them (see plugin.Channel.Feed)
	functions.Handle("/"+plugins.FeedFunction, host.Feeds(func(r *http.Request) (*publish.ReleaseDriver, *site.Site) {
		src, sites, err := active.For(r)
		live, _ := src.(*publish.ReleaseDriver)
		if err != nil || sites == nil || live == nil {
			return nil, nil
		}
		return live, sites.Resolve(r)
	}, channelFeed(renderer)))
	for _, plug := range host.Plugins() {
		manifest, ok := plug.Manifest()
		if !ok {
			b.log.Warn("a plugin did not tell its manifest yet; it is asked again", "plugin", plug.Name,
				"err", plug.Status().Error)
			continue
		}
		b.log.Info("plugin", "plugin", plug.Name, "id", manifest.ID, "version", manifest.Version,
			"functions", len(manifest.Functions), "routes", len(manifest.Routes))
	}
	return nil
}

// channelFeed writes the feed of a channel (see plugins.Feeds): its pages read from the live release, as visitors see
// them, the events as a calendar or every page as schema.org describes it.
func channelFeed(renderer *render.Renderer) plugins.FeedWriter {
	return func(
		ctx context.Context, live *publish.ReleaseDriver, contentSite *site.Site, feed plugins.Feed,
	) ([]byte, error) {
		env, err := renderer.NewEnv(ctx, live, contentSite)
		if err != nil {
			return nil, err
		}
		var items []render.ChannelItem
		for _, page := range feed.Pages {
			loaded, err := live.Get(ctx, page.ResourcePath)
			if err != nil {
				return nil, err
			}
			pageModel, err := model.Parse(page.ResourcePath, loaded.Data)
			if err != nil {
				continue // a page that cannot be read is in no feed
			}
			items = append(items, render.ChannelItem{Model: pageModel, Channel: page.Channel})
		}
		name := feed.Title
		if contentSite.Title != "" {
			name += " · " + contentSite.Title
		}
		if feed.Format == plugins.FeedICS {
			return env.ChannelICS(name, items), nil
		}
		return env.ChannelJSONLD(name, feed.Address, items)
	}
}

// hearNotices opens the port where the live server hears from the editorial server that another release went live
// (live.notify.listen, see package livenotify): it looks at once then, instead of at its next look.
func (b *builder) hearNotices(ctx context.Context, active *ActiveSource) (net.Addr, error) {
	notify := b.cfg.Live.Notify
	if notify.Listen == "" {
		return nil, nil
	}
	token, err := notify.Token()
	if err != nil {
		return nil, err
	}
	handler := livenotify.Handler(token, livenotify.Live{
		Look: func(ctx context.Context) string {
			active.Refresh(ctx)
			return active.Serving()
		},
		Serving: active.Serving,
		Replica: replicaName(),
	})
	secure, err := listenTLS("live.notify.tls", notify.TLS, b.log)
	if err != nil {
		return nil, err
	}
	addr, err := livenotify.Listen(ctx, notify.Listen, secure, handler, b.log)
	if err != nil {
		return nil, fmt.Errorf("live.notify.listen: %w", err)
	}
	b.log.Info("the live server hears of new releases", "listen", addr.String(), "tls", secure != nil,
		"client_certificates", secure != nil && notify.TLS.CA != "")
	return addr, nil
}

// newNotifier is what tells the live servers that another release went live (live.notify.servers); nil without them.
func (b *builder) newNotifier() (*livenotify.Notifier, error) {
	notify := b.cfg.Live.Notify
	if len(notify.Servers) == 0 {
		return nil, nil
	}
	token, err := notify.Token()
	if err != nil {
		return nil, err
	}
	notifier := &livenotify.Notifier{Token: token, Timeout: notify.NotifyTimeout(), Log: b.log}
	if notifier.TLS, err = dialTLS("live.notify.tls", notify.TLS, b.log); err != nil {
		return nil, err
	}
	for _, server := range notify.Servers {
		address, _ := config.NotifyAddress(server) // checked with the configuration
		notifier.Servers = append(notifier.Servers, address)
	}
	b.log.Info("the editorial server tells the live servers of new releases", "servers", notify.Servers)
	return notifier, nil
}

// replicaName is the name of this server among the replicas that write a store together (the statistics): its host
// name.
func replicaName() string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return "live"
	}
	return name
}

// setupAudit serves any release the request asks for, from the archive where there is one (see RegisterArchive).
func (b *builder) setupAudit(ctx context.Context) (modeSetup, error) {
	store, err := b.stores.auditReleases(ctx)
	if err != nil {
		return modeSetup{}, err
	}
	return modeSetup{sources: NewAuditSource(store, b.cfg.TrustForwardedHost, b.log)}, nil
}

// registerHealth adds the probes at their paths: health answers while the process runs, readiness once ready says so.
func registerHealth(mux *http.ServeMux, health, readiness string, ready func() bool) {
	mux.HandleFunc("GET "+health, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET "+readiness, func(w http.ResponseWriter, _ *http.Request) {
		if ready != nil && !ready() {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

// newEngine builds the request pipeline: Authz → Translate → Blocker → Dispatcher → Cache → Render.
func (b *builder) newEngine(mode modeSetup, rendering content) (*pipeline.Engine, error) {
	cfg := b.cfg
	var store cache.Cache[*render.Output]
	switch cfg.Cache.Type {
	case "memory":
		if !mode.public && !mode.granted {
			store = pipeline.NewStore(cfg.CacheBytes())
		}
	case "none":
	default:
		return nil, fmt.Errorf("unknown cache type %q (memory|none)", cfg.Cache.Type)
	}
	live, policy, roles := cfg.Mode == config.ModeLive || mode.public, &cfg.Authz, cfg.PageRoles()
	if mode.public || mode.granted {
		policy, roles = &authz.Policy{}, nil // signs nobody in, and the settings of access decide
	}
	blocker, err := pipeline.NewBlocker(cfg.Blocker.Methods, cfg.Blocker.MaxPathLen, cfg.Blocker.Deny)
	if err != nil {
		return nil, err
	}
	// The live servers name in a header what each response shows, for a CDN that empties its cache by tag.
	var tags *pipeline.CacheTags
	if cacheTags := cfg.Live.CacheTags; live && cacheTags.Enabled() {
		tags = &pipeline.CacheTags{Header: cacheTags.Header, Separator: cacheTags.Separator, Max: cacheTags.Max}
	}
	// The not-found page of a site goes through the same dispatcher, cache and render as every page.
	pages := []pipeline.Phase{
		&pipeline.Dispatcher{
			Variants: rendering.variants,
			MaxAge:   cfg.Duration(cfg.Cache.MaxAge),
			// a file whose rights expired leaves the site, not the editorial view
			Withdraw: live,
			// a release serves the variants it holds; the working tree of the editorial server has none
			ReleaseOnly: cfg.Media.Variants.ReleaseOnly && (cfg.Mode != config.ModeEditorial || mode.public),
			Tags:        tags,
		},
		&pipeline.Cache{Store: store, TTL: cfg.Duration(cfg.Cache.TTL), Switch: b.themeSwitch()},
		&pipeline.Render{
			Renderer: rendering.renderer,
			Drafts:   mode.drafts,
			Saves:    mode.saves,
			Tags:     tags,
			Kept:     kept(cfg.Mode),
		},
	}
	// The working tree of the editorial server shows a site with people of its own to them alone; the preview of a
	// release asks the sites as they are now (see releasePreviewHandler).
	sitePeople := cfg.Mode == config.ModeEditorial && mode.sites != nil
	gates := []pipeline.Phase{
		&pipeline.Authz{Policy: policy, Roles: roles, Also: mode.alsoSee, SitePeople: sitePeople},
		pipeline.Translate{Themes: rendering.themes, Media: rendering.media},
		blocker,
	}
	if mode.sight != nil {
		gates = append(gates, pipeline.Sight{Sites: mode.sight})
	}
	if live || cfg.Mode == config.ModeAudit {
		// a page leaves the site at its time (meta.offline_at): for visitors, and for an auditor who looks at what
		// they got at a time; the editors still see it
		gates = append(gates, pipeline.Offline{})
	}
	if mode.granted { // a preview link shows its own pages, no others (see pipeline.Grant)
		gates = append(gates, pipeline.Granted{})
	}
	engine := &pipeline.Engine{
		Sources:      mode.sources,
		Log:          b.log,
		Phases:       append(gates, pages...),
		NotFound:     pages,
		Translations: rendering.renderer.Translations,
		Access:       &access.Cache{},
	}
	if mode.sites != nil { // the working tree of the editorial server
		engine.SiteOverride = previewOverride(mode.sites)
		engine.EditMode = editMode
		// Its own address opens the UI; with an address of its own, that address shows the site chosen last, if any.
		engine.UI, engine.RootIsUI = "/_camus/ui/", !cfg.Editorial.OwnHost
	}
	if mode.granted { // the site is that of the link (see previewLinks.serve), whatever the host
		engine.SiteOverride = func(r *http.Request, _ bool) *site.Site { return pipeline.SiteFrom(r.Context()) }
	}
	if mode.visits != nil {
		engine.Visits = mode.visits
	}
	engine.Comments = mode.comments
	engine.ServeDisabled = cfg.Mode == config.ModeEditorial && !live // editors prepare a site that is off the net
	// Only the live server is what visitors and search engines see; editors and auditors use any address they have, and
	// the folders of the languages.
	engine.CanonicalHost, engine.LanguageHosts = live, live
	return engine, nil
}

// kept says to whom the pipeline sends a page as the release keeps its HTML (see pipeline.Render.Kept): a live server
// to visitors who have not signed in, the audit server to whoever asks; the editorial server renders every page.
func kept(mode string) pipeline.Kept {
	switch mode {
	case config.ModeLive:
		return pipeline.KeptAnonymous
	case config.ModeAudit:
		return pipeline.KeptEverybody
	}
	return pipeline.KeptNobody
}

// newReleaseEngine builds the pipeline that shows a page as a release holds it, with the theme and the sites of that
// release (see releasePreviewHandler): the one of the audit server, without direct editing, for the editors and for
// whoever decides about requests.
func (b *builder) newReleaseEngine(mode modeSetup, rendering content) (*pipeline.Engine, error) {
	return b.newEngine(modeSetup{
		sources: NewAuditSource(mode.releases, b.cfg.TrustForwardedHost, b.log),
		alsoSee: mode.decides,
		sight:   mode.sight,
	}, rendering)
}

// registerEditorial adds the routes of the editorial server around the pipeline: switching direct editing, opening and
// previewing a page of a site (releases shows one as a release holds it, also to whoever decides about requests without
// the role editor), and the editorial UI.
func (b *builder) registerEditorial(engine http.Handler, releases *pipeline.Engine, mode modeSetup) {
	cfg, mux, sites := b.cfg, b.mux, mode.sites
	mux.Handle("GET /_camus/edit", requireEditor(&cfg.Authz, editSwitch(cfg.TrustForwardedHost)))
	open := openHandler(sites, cfg)
	mux.Handle("GET /_camus/open/{site}/{path...}", requireEditor(&cfg.Authz, open))
	// The role check (including the redirect to the login with the original address) comes before the address is
	// rewritten.
	preview := previewHandler(engine, sites, cfg.TrustForwardedHost)
	mux.Handle("GET /_camus/preview/{site}/{path...}", requireEditor(&cfg.Authz, preview))
	mux.Handle(
		"GET /_camus/preview-release/{release}/{site}/{path...}",
		requireEditorOr(&cfg.Authz, mode.decides, releasePreviewHandler(releases, sites, &cfg.Authz)),
	)
	mux.Handle("/_camus/ui/", ui.Handler(&cfg.Authz, mode.languages))
	// /_camus/ as well: where the live server beside it has every other path of the address (config.SplitsByPath),
	// that is the address of the editorial server one types.
	toUI := func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/_camus/ui/", http.StatusFound) }
	mux.HandleFunc("GET /_camus/ui", toUI)
	mux.HandleFunc("GET /_camus/{$}", toUI)
}

// pruneDrafts drops the drafts of pages that no longer exist (deleted or moved since, in the working tree or in their
// workspace, or the workspace is gone): nobody could open them any more, and a page created later at the same address
// would otherwise show somebody's old draft.
func pruneDrafts(
	ctx context.Context, drafts *draft.Store, src resource.Driver, workspaces *workspace.Manager, log *slog.Logger,
) {
	views := map[string]resource.Driver{}
	pruned, err := drafts.Prune(ctx, func(pageDraft *draft.Draft) bool {
		in := src
		if pageDraft.Workspace != "" {
			view, seen := views[pageDraft.Workspace]
			if !seen {
				found, err := workspaces.View(ctx, pageDraft.Workspace)
				switch {
				case errors.Is(err, workspace.ErrNotFound):
				case err != nil:
					return true // it cannot be told now
				default:
					view = found
				}
				views[pageDraft.Workspace] = view
			}
			if view == nil {
				return false
			}
			in = view
		}
		ok, err := in.Exists(ctx, pageDraft.Path)
		return ok || err != nil
	})
	if err != nil {
		log.Warn("prune drafts", "err", err)
	}
	if pruned > 0 {
		log.Info("drafts of missing pages removed", "count", pruned)
	}
}

// privateStorage builds a storage that is no mount (the drafts, the user settings) in a directory or a database: it
// must be writable (in a bucket, see stores.private).
func privateStorage(ctx context.Context, name string, mount config.Mount) (resource.ReadWriter, error) {
	driver, err := buildDriver(ctx, mount)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	rw, ok := driver.(resource.ReadWriter)
	if !ok {
		return nil, fmt.Errorf("%s: the driver %q cannot write", name, mount.Driver)
	}
	return rw, nil
}

// WorkingTree is the working tree of the editorial server of the configuration: its mounts, each with its driver, in
// one tree, as the server reads and writes it. A command reads the content with it, such as the site store
// (site.ReadStore); a mount of the driver mem is empty there, and one in a bucket as it was listed when it was opened
// (see objectstore.Tree).
func WorkingTree(ctx context.Context, cfg *config.Config) (*resource.VFS, error) {
	return (&stores{cfg: cfg, services: cfg.BucketServices()}).workingTree(ctx, slog.Default())
}

func buildDriver(ctx context.Context, mount config.Mount) (resource.Driver, error) {
	switch mount.Driver {
	case "fs":
		return resource.NewFS(mount.Dir)
	case "mem":
		return resource.NewMem(nil), nil
	case "sql":
		db, err := sql.Open(mount.SQLDriver, mount.DSN)
		if err != nil {
			return nil, fmt.Errorf("%w (is the database/sql driver %q imported in main?)", err, mount.SQLDriver)
		}
		s, err := resource.NewSQL(db, mount.Table, mount.Postgres)
		if err != nil {
			return nil, err
		}
		return s, s.EnsureSchema(ctx)
	}
	return nil, fmt.Errorf("unknown driver %q (fs|mem|sql)", mount.Driver)
}

// importClient fetches the files of an import from WordPress from their old addresses: from the internet alone and
// without the proxy of the environment, unless media.import_private_addresses lets it into private networks as well
// (and through the proxy). A file may be a large video, so it has ten minutes.
func importClient(cfg *config.Config) *http.Client {
	if cfg.Media.ImportPrivateAddresses {
		return transport.HTTPClient(10 * time.Minute)
	}
	return &http.Client{Transport: transport.PublicHTTP(), Timeout: 10 * time.Minute}
}
