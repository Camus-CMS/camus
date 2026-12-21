// Package app is the program camus (see Main). The command cmd/camus only runs it; a program of its own that builds
// Camus with further packages runs it the same way, after importing them: each registers what it brings in its init
// (a way of signing in with auth.RegisterProvider, a section of the configuration with config.RegisterSection, a
// recorder of the audit events with audit.Register, a subcommand with RegisterCommand), and Main finds it there.
//
// Main starts the Camus content management system in one of three modes (live, editorial or audit, chosen in the
// configuration or with -mode) and serves HTTP until it receives SIGINT or SIGTERM, then shuts down gracefully. An
// editorial server with live.listen runs a live server beside it, in the same process, on an address of its own.
//
// Three subcommands run instead of the server, and those a program registers:
//
//	camus gc       garbage collection of the release store (meant for a Kubernetes CronJob)
//	camus package  packages of extensions and themes for a catalog (keygen, pack, sign, verify)
//	camus user     user management of the built-in login (list, add, passwd, roles, disable, enable, delete)
package app

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	stdlog "log"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // Time zones inside the binary: the image (distroless/static) has no time zone database

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/certs"

	// The ways of signing in besides the password: each package registers its types (see auth.RegisterProvider), and
	// authz.providers switches them on. A binary without the import has no such type.
	_ "github.com/camus-cms/camus/internal/auth/oidc" // google, oidc (Keycloak and others)
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/leader"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/server"
	"github.com/camus-cms/camus/internal/telemetry"
	"github.com/camus-cms/camus/internal/telemetry/export"
)

// Main runs camus with the arguments of the process (os.Args) and returns its exit code: the server, or a subcommand.
func Main() int {
	if len(os.Args) > 1 {
		if run := command(os.Args[1]); run != nil {
			return run(os.Args[2:])
		}
	}
	return serve()
}

var (
	commandsMu sync.Mutex
	// commands are the subcommands: those of Camus, and those programs register (see RegisterCommand).
	commands = map[string]func(args []string) int{
		"gc":       runGC,
		"language": func(args []string) int { return runLanguage(args, os.Stdout, os.Stderr) },
		"package":  func(args []string) int { return runPackage(args, os.Stdout, os.Stderr) },
		"seed":     func(args []string) int { return runSeed(args, os.Stdout, os.Stderr) },
		"user":     func(args []string) int { return runUser(args, os.Stdin, os.Stdout, os.Stderr) },
		"wake":     func(args []string) int { return runWake(args, os.Stdout, os.Stderr) },
	}
)

// RegisterCommand makes a subcommand of camus known, usually in the init function of the package that brings it:
// "camus <name> …" runs run with the arguments after the name, and its result is the exit code. A name registered
// twice, or one of Camus (gc, language, package, seed, user, wake), is a programming error.
func RegisterCommand(name string, run func(args []string) int) {
	commandsMu.Lock()
	defer commandsMu.Unlock()
	if _, taken := commands[name]; taken || run == nil || name == "" || strings.HasPrefix(name, "-") {
		panic("app: RegisterCommand called twice, for a command of Camus or without a function: " + name)
	}
	commands[name] = run
}

// command returns the subcommand of the name; nil for none.
func command(name string) func(args []string) int {
	commandsMu.Lock()
	defer commandsMu.Unlock()
	return commands[name]
}

// serve runs the servers until SIGINT or SIGTERM and returns the exit code.
func serve() int {
	defaultValue := os.Getenv("CAMUS_CONFIG")
	if defaultValue == "" {
		defaultValue = "camus.yaml"
	}
	cfgPath := flag.String("config", defaultValue, "path of the configuration (env: CAMUS_CONFIG)")
	mode := flag.String("mode", os.Getenv("CAMUS_MODE"),
		"live | editorial | audit (instead of the configuration; env: CAMUS_MODE)")
	listen := flag.String("listen", os.Getenv("CAMUS_LISTEN"),
		"address to listen on (instead of the configuration; env: CAMUS_LISTEN)")
	liveListen := flag.String("live-listen", os.Getenv("CAMUS_LIVE_LISTEN"),
		"address of the live server beside the editorial server (instead of live.listen; env: CAMUS_LIVE_LISTEN)")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)) // until the configuration says how
	cfg, err := config.Load(*cfgPath, *mode)
	if err != nil {
		log.Error("load config", "err", err)
		return 1
	}
	if log, err = telemetry.NewLogger(os.Stdout, cfg.Log.Level, cfg.Log.Format); err != nil {
		slog.Error("log", "err", err)
		return 1
	}
	// The packages that log without a logger of their own (publish) use the same.
	slog.SetDefault(log)
	if *listen != "" {
		cfg.Override("listen", *listen)
	}
	if *liveListen != "" {
		cfg.Override("live.listen", *liveListen)
	}
	if err := cfg.CheckLiveListen(); err != nil {
		log.Error("load config", "err", err)
		return 1
	}

	// Before the first connection: the export of the telemetry is one.
	if err := server.UseTransportPolicy(cfg, log); err != nil {
		log.Error("load config", "err", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	stopTelemetry, err := export.Setup(ctx, cfg.Mode, log)
	if err != nil {
		log.Error("opentelemetry", "err", err)
		return 1
	}
	// Last: what the shutdown still measured goes out too.
	defer func() {
		flush, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := stopTelemetry(flush); err != nil {
			log.Warn("stopping opentelemetry", "err", err)
		}
	}()

	if cfg.Mode == config.ModeEditorial && cfg.Seed != "" {
		if err := seedAtStart(ctx, cfg, log); err != nil {
			log.Error("init server", "err", err)
			return 1
		}
	}
	if cfg.Mode == config.ModeEditorial && cfg.Editorial.Leader.Lease != "" {
		return serveElected(ctx, *cfgPath, cfg, log)
	}
	work, stopWork := context.WithCancel(ctx)
	defer stopWork()
	servers, err := start(work, *cfgPath, cfg, log)
	if err != nil {
		log.Error("init server", "err", err)
		return 1
	}
	return run(work, stopWork, servers, log)
}

// listening is a server of the process, listening on its address.
type listening struct {
	cfg     *config.Config
	log     *slog.Logger
	handler *server.Server // nil: the redirect to HTTPS (tls.redirect_listen)
	// http and listener: nil for the live server that shares the address of the editorial server
	// (config.Config.SharesListen), whose requests come in through those of the editorial server.
	http     *http.Server
	listener net.Listener
}

// start opens the servers of the process: the server of the mode and, for an editorial server with live.listen, the
// live server beside it (see liveBeside), after it, so that it finds what the editorial server made at its start (in a
// program with an audit log, the key whose seals it checks); last the redirect to HTTPS of tls.redirect_listen. Each
// listens on its address when start returns; each line of their logs then names which one wrote it (server: editorial
// or live). Where the live server shares the address of the editorial server (config.Config.SharesListen), one
// listener takes the requests of both and sends each by its host (see byHost), or, where the editorial server has no
// host of its own, by its path (see byPath). With tls.acme they share one account and its certificates, for the hosts
// each names. The servers work until ctx ends.
func start(
	ctx context.Context, cfgPath string, cfg *config.Config, log *slog.Logger,
) (servers []*listening, err error) {
	configs := []*config.Config{cfg}
	if cfg.Mode == config.ModeEditorial && cfg.Live.Listen != "" {
		live, err := liveBeside(cfgPath, cfg)
		if err != nil {
			return nil, err
		}
		configs = append(configs, live)
	}
	shared := cfg.SharesListen()
	defer func() {
		if err != nil {
			for _, s := range servers {
				if s.listener != nil {
					_ = s.listener.Close()
				}
			}
			servers = nil
		}
	}()
	var acme *certs.ACME
	if cfg.TLS.ACME.On() {
		if acme, err = certs.NewACME(cfg.TLS.ACME, log); err != nil {
			return nil, err
		}
	}
	for i, serverCfg := range configs {
		serverLog := log
		if len(configs) > 1 {
			serverLog = log.With("server", serverCfg.Mode)
		}
		handler, err := server.New(ctx, serverCfg, serverLog)
		var listener net.Listener
		if err == nil && !(shared && i > 0) {
			listener, err = listen(serverCfg, acme, serverLog)
		}
		if err != nil {
			if len(configs) > 1 {
				return servers, fmt.Errorf("%s server: %w", serverCfg.Mode, err)
			}
			return servers, err
		}
		if acme != nil {
			acme.Allow(handler.Names)
		}
		s := &listening{cfg: serverCfg, log: serverLog, handler: handler, listener: listener}
		if listener != nil {
			s.http = newHTTPServer(serverLog, handler)
		}
		servers = append(servers, s)
	}
	if shared {
		editorial, live := servers[0], servers[1]
		if cfg.SplitsByPath() {
			editorial.http.Handler = byPath(editorial.handler, live.handler, live.handler.Serves)
		} else {
			editorial.http.Handler = byHost(cfg.EditorialHost(), editorial.handler, live.handler)
		}
	}
	if cfg.TLS.RedirectListen != "" {
		redirect := toHTTPS(cfg)
		if acme != nil {
			redirect = acme.HTTPHandler(redirect)
		}
		listener, err := net.Listen("tcp", cfg.TLS.RedirectListen)
		if err != nil {
			return servers, fmt.Errorf("tls.redirect_listen: %w", err)
		}
		servers = append(servers, &listening{
			cfg: cfg, log: log, http: newHTTPServer(log, redirect), listener: listener,
		})
	}
	return servers, nil
}

// toHTTPS sends every request of tls.redirect_listen to the same path over HTTPS, for good (308): the host of
// editorial.url to the address of editorial.url, every other host to the port of HTTPS, 443, which clients reach the
// sites on (listen, or live.listen beside an editorial server; in a container, the port the host maps to it).
func toHTTPS(cfg *config.Config) http.Handler {
	var editorialHost, editorialAddress string
	if cfg.Mode == config.ModeEditorial {
		if address, err := url.Parse(cfg.Editorial.URL); err == nil && address.Host != "" {
			editorialHost, editorialAddress = strings.ToLower(address.Hostname()), address.Host
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := requestHost(r)
		if host == "" {
			http.Error(w, "HTTPS only; the request names no host", http.StatusBadRequest)
			return
		}
		target := url.URL{
			Scheme: "https", Host: host, Path: r.URL.Path, RawPath: r.URL.RawPath, RawQuery: r.URL.RawQuery,
		}
		switch {
		case host == editorialHost:
			target.Host = editorialAddress
		case strings.Contains(host, ":"): // an address of IPv6
			target.Host = "[" + host + "]"
		}
		http.Redirect(w, r, target.String(), http.StatusPermanentRedirect)
	})
}

// requestHost is the host a request names (Host), without its port, in lower case and without a dot at its end; ""
// for none.
func requestHost(r *http.Request) string {
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	return strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
}

// byPath takes the requests of the address that the editorial server and the live server beside it share without a
// host of its own for the editorial server (config.Config.SplitsByPath): what lies below /_camus/ goes to the editorial
// server, every other path to the live server, whatever the host. The live server has nothing there. Until it serves a
// site (serves), the root leads to the editorial server instead: whoever opens the address of a new installation gets
// to its setup, not to a page that is not there.
func byPath(editorial, live http.Handler, serves func() bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/_camus" || strings.HasPrefix(r.URL.Path, "/_camus/"):
			editorial.ServeHTTP(w, r)
		case r.URL.Path == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead) && !serves():
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, "/_camus/", http.StatusFound)
		default:
			live.ServeHTTP(w, r)
		}
	})
}

// byHost takes the requests of the address that the editorial server and the live server beside it share
// (config.Config.SharesListen): those for the host of editorial.url go to the editorial server, every other to the
// live server, those for an address or no host at all, the probes of a load balancer say, as well.
func byHost(editorialHost string, editorial, live http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requestHost(r) == editorialHost {
			editorial.ServeHTTP(w, r)
			return
		}
		live.ServeHTTP(w, r)
	})
}

// liveBeside is the configuration of the live server beside the editorial server (live.listen): the same file read
// again in mode live, listening on live.listen. It has no development user, which a live server drops anyway, and hears
// no notices (live.notify.listen, which the live servers of their own may share the file for): it looks for a new
// release in the release store the editorial server writes when requests come, at most every live.poll_interval.
func liveBeside(cfgPath string, editorial *config.Config) (*config.Config, error) {
	live, err := config.Load(cfgPath, config.ModeLive)
	if err != nil {
		return nil, fmt.Errorf("live server: %w", err)
	}
	live.Override("listen", editorial.Live.Listen)
	live.Authz.DevUser, live.Authz.DevRoles, live.Authz.DevGroups = "", nil, nil
	live.Live.Notify.Listen = ""
	return live, nil
}

// run serves until ctx ends or a server fails, then stops them all: they take no more requests, those running get
// their time to finish, the plugins of the AI assistance end with them, and the stop of each is recorded once the work
// in the background has ended (stop ends it after a failure). It returns the exit code.
func run(ctx context.Context, stop context.CancelFunc, servers []*listening, log *slog.Logger) int {
	failed := make(chan error, len(servers))
	for _, srv := range servers {
		name := fmt.Sprintf("%s server", srv.cfg.Mode)
		if srv.handler == nil {
			name = "tls.redirect_listen"
			srv.log.Info("tls: sending plain HTTP to HTTPS", "listen", srv.cfg.TLS.RedirectListen)
		} else {
			srv.log.Info("camus starting", "mode", srv.cfg.Mode, "listen", srv.cfg.Listen, "tls", srv.cfg.TLS.On())
		}
		if srv.http == nil { // the live server on the address of the editorial server: served there
			continue
		}
		go func() {
			if err := srv.http.Serve(srv.listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				failed <- fmt.Errorf("%s: %w", name, err)
			}
		}()
	}
	code := 0
	select {
	case <-ctx.Done():
	case err := <-failed:
		log.Error("server", "err", err)
		code = 1
		stop()
	}
	var shutting sync.WaitGroup
	for _, s := range servers {
		if s.http != nil {
			shutting.Go(func() { shutDown(s.http) })
		}
	}
	shutting.Wait()
	waited := make(chan struct{})
	go func() {
		for _, s := range servers {
			if s.handler != nil {
				s.handler.Wait()
			}
		}
		close(waited)
	}()
	select {
	case <-waited:
	case <-time.After(10 * time.Second):
		log.Warn("the work of the server in the background did not stop in time")
	}
	for _, s := range servers {
		if s.handler != nil {
			s.handler.Stop()
		}
	}
	return code
}

// serveElected runs an editorial server that is one of several replicas (editorial.leader, see package leader). It
// stands by until the lease makes it the leader, making image variants for the leader meanwhile where it takes work
// (editorial.workers, see package workers) and keeping a working tree in a bucket ready, then works until SIGINT or
// SIGTERM, or until it is to hand the lease on to a replica the requests go to (a lease in a bucket, see
// leader.Elector.HandOver): it takes no more requests, lets those running finish, stops the work in the background and
// only then hands the lease on. A leader that loses the lease stops at once, finishing nothing: another replica works
// already, or is about to. A live server beside it (live.listen) serves from the start, whether it leads or not.
func serveElected(ctx context.Context, cfgPath string, cfg *config.Config, log *slog.Logger) int {
	elector, err := newElector(ctx, cfg, log)
	if err != nil {
		log.Error("editorial.leader", "err", err)
		return 1
	}
	standby := server.NewStandby()
	standby.Valid = elector.Valid
	if cfg.LeaseInBucket() { // the platform sends the requests to any replica: the one they come to asks for the lease
		standby.Wanted, standby.Hold, elector.Idle = elector.Want, 2*leader.BucketDuration, standby.Idle
	}
	liveCtx, stopLive := context.WithCancel(context.Background())
	defer stopLive()
	live, err := startLiveBeside(liveCtx, cfgPath, cfg, log)
	if err != nil {
		log.Error("init server", "err", err)
		return 1
	}
	handler := http.Handler(standby)
	switch {
	case live != nil && cfg.SplitsByPath():
		handler = byPath(standby, live.handler, live.handler.Serves)
	case live != nil && cfg.SharesListen():
		handler = byHost(cfg.EditorialHost(), standby, live.handler)
	}
	srv := newHTTPServer(log, handler)
	listener, err := listen(cfg, nil, log) // tls.acme is for a server of its own
	if err != nil {
		log.Error("server", "err", err)
		return 1
	}
	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server", "err", err)
			os.Exit(1)
		}
	}()
	log.Info("camus starting", "mode", cfg.Mode, "listen", cfg.Listen, "tls", cfg.TLS.On(),
		"lease", cfg.Editorial.Leader.Lease)
	defer stopLiveBeside(live, stopLive, log)
	// standing by, it makes image variants for the leader (editorial.workers.listen), until it leads itself
	working, stopWorking := context.WithCancel(ctx)
	defer stopWorking()
	if _, err := server.ServeWorker(working, cfg, log); err != nil {
		log.Error("editorial.workers", "err", err)
		shutDown(srv)
		return 1
	}
	// and keeps the working tree ready where it lies in a bucket, to begin at once when it leads
	server.PrepareWorkingTree(working, cfg, log)
	if err := elector.Acquire(ctx); err != nil { // stopped while standing by: nothing to hand on
		shutDown(srv)
		return 0
	}
	stopWorking()
	go func() {
		<-elector.Lost()
		os.Exit(1)
	}()
	work, stopWork := context.WithCancel(context.Background())
	defer stopWork()
	editorial, err := server.New(work, cfg, log)
	if err != nil {
		log.Error("init server", "err", err)
		stopWork()
		release(elector, log)
		return 1
	}
	standby.Serve(editorial)
	go func() { _ = elector.Announce(work) }()

	select {
	case <-ctx.Done():
	case <-elector.HandOver():
	}
	clean := shutDown(srv)
	stopWork()
	stopped := make(chan struct{})
	go func() {
		editorial.Wait()
		close(stopped)
	}()
	select {
	case <-stopped:
		editorial.Stop()
	case <-time.After(10 * time.Second):
		clean = false
	}
	if !clean {
		// It goes on renewing the lease until the process ends, and the lease runs out only after that.
		log.Warn("the editorial server did not stop in time: the lease is not handed on, it runs out")
		return 0
	}
	release(elector, log)
	return 0
}

// startLiveBeside starts the live server beside an editorial server that is one of several replicas (live.listen),
// which serves from now on, whether the replica leads or not: on an address of its own, or on that of the editorial
// server, whose requests it then gets through those of the editorial server (http nil). nil without live.listen.
func startLiveBeside(ctx context.Context, cfgPath string, cfg *config.Config, log *slog.Logger) (*listening, error) {
	if cfg.Live.Listen == "" {
		return nil, nil
	}
	liveCfg, err := liveBeside(cfgPath, cfg)
	if err != nil {
		return nil, err
	}
	liveLog := log.With("server", liveCfg.Mode)
	handler, err := server.New(ctx, liveCfg, liveLog)
	if err != nil {
		return nil, fmt.Errorf("live server: %w", err)
	}
	live := &listening{cfg: liveCfg, log: liveLog, handler: handler}
	if cfg.SharesListen() {
		return live, nil
	}
	if live.listener, err = listen(liveCfg, nil, liveLog); err != nil {
		return nil, fmt.Errorf("live server: %w", err)
	}
	live.http = newHTTPServer(liveLog, handler)
	go func() {
		if err := live.http.Serve(live.listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			liveLog.Error("server", "err", err)
			os.Exit(1)
		}
	}()
	liveLog.Info("camus starting", "mode", liveCfg.Mode, "listen", liveCfg.Listen, "tls", liveCfg.TLS.On())
	return live, nil
}

// stopLiveBeside stops the live server beside the editorial server, as run stops a server: it takes no more requests,
// then its work in the background ends (stop: it writes what it counted) and its stop is recorded; nil: there is none.
func stopLiveBeside(live *listening, stop context.CancelFunc, log *slog.Logger) {
	if live == nil {
		return
	}
	if live.http != nil {
		shutDown(live.http)
	}
	stop()
	stopped := make(chan struct{})
	go func() {
		live.handler.Wait()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		log.Warn("the work of the live server in the background did not stop in time")
	}
	live.handler.Stop()
}

// electionTimes are the times of the election (leader.Config.Times); zero: those of the kind of lease. Tests shorten
// them.
var electionTimes leader.Times

// newElector is the election of editorial.leader for this replica. In Kubernetes it is named by its host name, which
// Kubernetes gives the pod, and has the address the downward API puts into POD_IP (see deploy/k8s/editorial.yaml); in
// a bucket a random part follows the host name, as a platform may give every replica the same one.
func newElector(ctx context.Context, cfg *config.Config, log *slog.Logger) (*leader.Elector, error) {
	identity, err := os.Hostname()
	if err != nil {
		return nil, err
	}
	if cfg.LeaseInBucket() {
		bucket, err := server.OpenLease(ctx, cfg)
		if err != nil {
			return nil, err
		}
		random := make([]byte, 4)
		if _, err := rand.Read(random); err != nil {
			return nil, err
		}
		identity += "-" + hex.EncodeToString(random)
		return leader.InBucket(bucket, leader.Config{
			Lease: cfg.Editorial.Leader.Lease, Identity: identity, Times: electionTimes,
		}, log), nil
	}
	cluster, err := leader.InCluster()
	if err != nil {
		return nil, err
	}
	address := os.Getenv("POD_IP")
	if address == "" {
		return nil, errors.New("POD_IP is not set: give the pod its address with the downward API (status.podIP)")
	}
	_, portText, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return nil, fmt.Errorf("listen: the port %q is no number", portText)
	}
	return leader.New(cluster, leader.Config{
		Lease: cfg.Editorial.Leader.Lease, Service: cfg.Editorial.Leader.Service,
		Identity: identity, Address: address, Port: port, Times: electionTimes,
	}, log), nil
}

// release hands the lease on, so that a standby begins at once instead of when it runs out.
func release(elector *leader.Elector, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := elector.Release(ctx); err != nil {
		log.Warn("handing the lease on", "err", err)
	}
}

// listen opens the address of the server (listen), over TLS with the certificates of tls.certs, which it reads first,
// and those acme gets (nil: tls.acme is off).
func listen(cfg *config.Config, acme *certs.ACME, log *slog.Logger) (net.Listener, error) {
	var secure *tls.Config
	if cfg.TLS.On() {
		var pairs []*certs.Pair
		for _, files := range cfg.TLS.Certs {
			pair, err := certs.Load(files.Cert, files.Key, log)
			if err != nil {
				return nil, fmt.Errorf("tls.certs: %w", err)
			}
			pairs = append(pairs, pair)
		}
		secure = certs.Server(acme, pairs...)
	}
	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil || secure == nil {
		return listener, err
	}
	return tls.NewListener(listener, secure), nil
}

// newHTTPServer is the HTTP server of handler, with the timeouts and the log of every mode.
func newHTTPServer(log *slog.Logger, handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          stdlog.New(serverLog{log}, "", 0),
	}
}

// serverLog is the log of an HTTP server: its complaints warn, except those of handshakes of TLS that fail, which the
// scanners of the internet cause by the thousand (a client that hangs up, asks for an unknown host or by its address
// alone); those only debug. A certificate ACME cannot get warns in the log of package certs.
type serverLog struct{ log *slog.Logger }

func (w serverLog) Write(line []byte) (int, error) {
	message := strings.TrimSuffix(string(line), "\n")
	level := slog.LevelWarn
	if strings.HasPrefix(message, "http: TLS handshake error") {
		level = slog.LevelDebug
	}
	w.log.Log(context.Background(), level, message)
	return len(line), nil
}

// shutDown takes no more requests and gives those running 15 seconds to finish; false when some did not.
func shutDown(srv *http.Server) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(ctx) == nil
}

// runGC: "camus gc", meant to run as a Kubernetes CronJob. It only needs the
// release store (publish.dir, a volume or a bucket) and runs without an editorial server. Without -apply
// it only reports what it would delete (dry run).
func runGC(args []string) int {
	fs := flag.NewFlagSet("gc", flag.ExitOnError)
	defaultValue := os.Getenv("CAMUS_CONFIG")
	if defaultValue == "" {
		defaultValue = "camus.yaml"
	}
	cfgPath := fs.String("config", defaultValue, "path of the configuration (env: CAMUS_CONFIG)")
	apply := fs.Bool("apply", false, "really delete (default: a dry run that only reports)")
	grace := fs.Duration("grace", time.Hour, "objects younger than this stay (must be longer than the longest publish)")
	keepLast := fs.Int("keep-last", 10, "the newest N releases always stay (and the active one)")
	pruneUnact := fs.Duration("prune-unactivated", 0, "delete releases that were never live and are older (0 = off)")
	pruneAct := fs.Duration("prune-activated", 0,
		"delete releases that were live once and are older (0 = off; their audit and rollback are lost)")
	_ = fs.Parse(args)

	// The mode does not matter here; "audit" only requires publish.dir.
	cfg, err := config.Load(*cfgPath, config.ModeAudit)
	if err == nil {
		err = server.UseTransportPolicyForCommand(cfg, slog.New(slog.DiscardHandler))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "load config:", err)
		return 1
	}
	ctx := context.Background()
	store, err := server.OpenReleases(ctx, cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open store:", err)
		return 1
	}
	collect := func(ctx context.Context) int {
		rep, err := publish.GC(ctx, store, publish.GCOptions{
			DryRun: !*apply, Grace: *grace, KeepLast: *keepLast,
			PruneUnactivatedOlderThan: *pruneUnact, PruneActivatedOlderThan: *pruneAct,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "gc:", err)
			return 1
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		return 0
	}
	// What it deletes is recorded (see publish.Audited); a command of the terminal has no log of its own. The audit
	// may hold releases as evidence (publish.Holder), which a dry run reports as well.
	rec, err := audit.Open(ctx, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		fmt.Fprintln(os.Stderr, "audit:", err)
		return 1
	}
	store = publish.Audited(store, rec)
	if !*apply { // a dry run changes nothing
		return collect(ctx)
	}
	details := map[string]any{
		"command": "gc", "grace": grace.String(), "keep_last": *keepLast,
		"prune_unactivated": pruneUnact.String(), "prune_activated": pruneAct.String(),
	}
	return audited(ctx, rec, details, nil, collect)
}
