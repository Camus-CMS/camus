// Package plugins runs the plugins of a server (see package github.com/camus-cms/camus/plugin for the protocol, and
// "Setting up plugins" in docs/PLUGINS.md): it starts the programs it runs itself, reaches the others where they run,
// learns from each its manifest, and hands each what it is for. On the editorial server those are the events it wants
// (see Follower), through a queue that survives a restart, and the actions people start in the editorial UI; on the
// live servers, and in the preview of the editorial server, the functions the templates call (see functions.go); on the
// live servers the requests of visitors to its routes (see routes.go).
package plugins

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/alarm"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/sandbox"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// Host holds the plugins of a server.
type Host struct {
	// Alarm lets something outside wake the loops that hand the events to the plugins (see package alarm); nil:
	// nothing does.
	Alarm *alarm.Clock
	// Show makes a page what visitors see of it, read from the release it is in (nil: the page as its file has it).
	Show Shower
	// NoEvents: the server hands the plugins no events (a live server); Run does not deliver any.
	NoEvents bool
	// TrustForwarded: the address of a visitor is the last one of X-Forwarded-For (see config.TrustForwardedHost),
	// for the limit of the requests to the routes.
	TrustForwarded bool
	// Describe makes a page what schema.org says of it, for the plugins (plugin.Page.JSONLD; nil: nothing).
	Describe Describer
	// OnNote hears of every note of a plugin on a page that changed (nil: nobody), after it is kept: the editorial
	// server records it, and makes a task of one that asks the editors to do something (see plugin.Hint).
	OnNote func(ctx context.Context, change NoteChange)
	// OnVerdict takes what a plugin answered about a new comment (see comments.go; nil: nobody): the editorial server
	// keeps it with the comment, and refuses one the plugin found to be spam.
	OnVerdict func(ctx context.Context, verdict Verdict)
	// Rights keeps what the administrators granted the plugins (see rights.go), beside the releases; nil: nowhere, and
	// what is granted holds on this server alone.
	Rights objectstore.Bucket
	// Write has the AI service write the text to enter for an entry of a sheet of a channel (titled channel), from
	// its Value: as its Write says, else shorter, within its Max (see plugin.SheetEntry). It answers "" where the site
	// does not use the service for its channels; nil: never (a longer value is cut at a word). by is who made the
	// release live whose event the note answers ("" for none).
	Write func(ctx context.Context, siteName, address, by, channel string, entry plugin.SheetEntry) (string, error)

	plugins map[string]*Plugin
	log     *slog.Logger
	sockets string // the directory of the sockets of the programs it runs ("": none)
	// retry is the first wait after an event failed (default a minute; the tests shorten it).
	retry time.Duration
	// calls keeps the answers of the functions (see functions.go); timeouts are the function_timeout of each plugin.
	calls    *functionCalls
	timeouts map[string]time.Duration
	// routes are the limits of the requests of visitors to the routes of each plugin (see routes.go).
	routes map[string]*routeLimits
	// sent reads the pages of the live release that are sent to the channels (see SentPages).
	sent *pageReader
	// feeds keeps the feeds of the channels a live server wrote (see Feeds).
	feeds *feedCache
	// rightsMu orders the changes of the grants; rightsVersion is the version of those read last.
	rightsMu      sync.Mutex
	rightsVersion string
	// servesAPI: the server gives the plugins the API of Camus, with their stores (see api.go): the editorial server.
	servesAPI bool
}

// Shower makes a page of a site, read from src, what visitors see of it: a translation with the fields it shares with
// its original (see render.Env.SetPage).
type Shower func(
	ctx context.Context, src resource.Driver, contentSite *site.Site, pageModel *model.Model,
) (*model.Model, error)

// Describer makes a page of a site, read from src (as visitors see it, see Shower), what schema.org says of it (see
// render.Env.Describe); nil for a type it says nothing of.
type Describer func(
	ctx context.Context, src resource.Driver, contentSite *site.Site, pageModel *model.Model,
) (map[string]any, error)

// NoteChange is a note of a plugin on a page that changed (see Host.OnNote).
type NoteChange struct {
	Plugin  string // the name of the plugin
	Site    string
	Address string // of the page
	// Before and After are the note before and now; nil for none.
	Before, After *plugin.Note
	// Event is the type of the event the plugin answered with it, "" for an action; By who made the release live
	// whose event it was ("" for a page that went off the net at its time), User who started the action.
	Event, By, User string
	// Revised is the field of the sheet whose text User revised in the editorial UI ("" for none): the change is
	// Camus's, not the plugin's (see Plugin.Revise).
	Revised string
}

// describe is what schema.org says of the page, nil where nothing is to be said or it cannot be told (logged).
func (h *Host) describe(
	ctx context.Context, src resource.Driver, contentSite *site.Site, pageModel *model.Model,
) map[string]any {
	if h == nil || h.Describe == nil {
		return nil
	}
	ld, err := h.Describe(ctx, src, contentSite, pageModel)
	if err != nil {
		h.log.WarnContext(ctx, "a page for the plugins is without its structured data", "site", contentSite.Name,
			"path", pageModel.Path, "err", err)
		return nil
	}
	return ld
}

// shown is the page as visitors see it, or as its file has it where that cannot be told (logged).
func (h *Host) shown(
	ctx context.Context, src resource.Driver, contentSite *site.Site, pageModel *model.Model,
) *model.Model {
	if h == nil || h.Show == nil {
		return pageModel
	}
	shown, err := h.Show(ctx, src, contentSite, pageModel)
	if err != nil {
		h.log.WarnContext(ctx, "a page for the plugins is taken as its file has it", "site", contentSite.Name,
			"path", pageModel.Path, "err", err)
		return pageModel
	}
	return shown
}

// Plugin is a plugin as the editorial server sees it.
type Plugin struct {
	Name string
	// Exec is the program the server runs itself; URL where the plugin runs otherwise.
	Exec, URL string
	// Live: the live servers run it as well, for its functions and routes (see config.Plugin).
	Live bool

	client  *client
	proc    *process      // nil: it runs elsewhere
	sandbox *SandboxState // how the sandbox holds proc (nil: it runs elsewhere)
	queue   *queue
	notes   *notes
	store   *store
	host    *Host
	log     *slog.Logger

	mu sync.Mutex
	// told is what the plugin told of itself, nil until it did; manifest the part of it its rights cover, which is
	// what the rest of the server sees (see restrict).
	told, manifest *plugin.Manifest
	// configured are the rights the configuration grants it, granted those the administrators granted (see rights.go);
	// missing names those it asks for beyond them, as logged last.
	configured []string
	granted    grants
	missing    string
	status     Status
	// ai: it is the provider of the AI service (see Host.AI).
	ai bool
}

// Status is what the server knows of a plugin right now.
type Status struct {
	Up      bool      `json:"up"`              // it answered the last time it was asked
	Error   string    `json:"error,omitempty"` // why it did not
	Checked time.Time `json:"checked,omitzero"`
}

// New builds the host of the plugins of the configuration; their events, their notes and their stores lie in store
// (nil: in memory alone, and the plugins get no API of Camus: a live server). Nothing runs before Run.
func New(cfgs map[string]config.Plugin, store resource.ReadWriter, log *slog.Logger) (*Host, error) {
	host := &Host{
		plugins: map[string]*Plugin{}, log: log, calls: newFunctionCalls(), timeouts: map[string]time.Duration{},
		routes: map[string]*routeLimits{}, sent: &pageReader{}, feeds: &feedCache{}, servesAPI: store != nil,
	}
	for _, name := range slices.Sorted(maps.Keys(cfgs)) {
		cfg := cfgs[name]
		host.timeouts[name] = cfg.PluginFunctionTimeout()
		host.routes[name] = newRouteLimits(cfg.PluginRequestsPerMinute())
		plug := &Plugin{
			Name: name, Exec: cfg.Exec, URL: cfg.URL, Live: cfg.Live, log: log, queue: newQueue(store, name, log),
			notes: newNotes(store, name), store: newStore(store, name), host: host,
			configured: slices.Clone(cfg.Rights),
		}
		var err error
		if cfg.Exec != "" {
			if plug.proc, plug.sandbox, err = host.newProcess(name, cfg, sandbox.Probe()); err != nil {
				return nil, fmt.Errorf("plugins.%s: %w", name, err)
			}
			if plug.proc.sandbox != nil {
				if plug.proc.proxy, err = newProxy(name, plug.network, cfg.Sandbox.Network, log); err != nil {
					return nil, fmt.Errorf("plugins.%s: %w", name, err)
				}
			}
			if host.servesAPI {
				plug.proc.api = filepath.Join(plug.proc.dir, "camus.sock")
			}
			plug.client, err = newClient("unix:"+plug.proc.socket, plug.proc.token, cfg.PluginTimeout())
		} else {
			var token string
			if token, err = config.Secret("token", cfg.TokenEnv, cfg.TokenFile); err != nil {
				return nil, fmt.Errorf("plugins.%s: %w", name, err)
			}
			plug.client, err = newClient(cfg.URL, token, cfg.PluginTimeout())
		}
		if err != nil {
			return nil, fmt.Errorf("plugins.%s: %w", name, err)
		}
		host.plugins[name] = plug
	}
	return host, nil
}

// newProcess makes the process that runs the program of the plugin name, in a directory of its own (its socket, and in
// a sandbox its HOME and TMPDIR), held by its sandbox as far as the system can (support), which the log says.
func (h *Host) newProcess(
	name string, cfg config.Plugin, support sandbox.Support,
) (*process, *SandboxState, error) {
	path, err := filepath.Abs(cfg.Exec)
	if err != nil {
		return nil, nil, err
	}
	if info, err := os.Stat(path); err != nil {
		return nil, nil, fmt.Errorf("the program %s cannot be run: %w", cfg.Exec, err)
	} else if info.IsDir() || info.Mode().Perm()&0o111 == 0 {
		return nil, nil, fmt.Errorf("the program %s cannot be run: it is no executable file", cfg.Exec)
	}
	checksum, err := parseChecksum(cfg.SHA256)
	if err != nil {
		return nil, nil, err
	}
	if h.sockets == "" {
		// short, since the path of a socket may be about a hundred bytes at most
		if h.sockets, err = os.MkdirTemp("", "camus-plugins-"); err != nil {
			return nil, nil, err
		}
	}
	dir := filepath.Join(h.sockets, name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, nil, err
	}
	token := make([]byte, 24)
	if _, err := rand.Read(token); err != nil {
		return nil, nil, err
	}
	proc := &process{
		name: name, path: path, checksum: checksum, env: environment(cfg.PassEnv, cfg.Env), dir: dir,
		socket: filepath.Join(dir, "sock"), token: hex.EncodeToString(token), log: h.log,
	}
	spec, state, err := sandboxFor(path, dir, proc.env, cfg.Sandbox, support)
	if err != nil {
		return nil, nil, err
	}
	if spec != nil {
		proc.sandbox, proc.env = spec, withHome(proc.env, dir, cfg.Env)
	}
	h.logSandbox(name, state, support)
	return proc, state, nil
}

// logSandbox says how the sandbox holds the program of the plugin name where it holds less than it can: a warning on
// Linux, where it should hold all, else a note.
func (h *Host) logSandbox(name string, state *SandboxState, support sandbox.Support) {
	level := slog.LevelWarn
	if support.Reason == sandbox.ReasonPlatform {
		level = slog.LevelInfo
	}
	switch {
	case state.Mode == config.SandboxOff:
		h.log.Info("the plugin runs without a sandbox, as the configuration says (sandbox.mode: off)", "plugin", name)
	case len(state.Holds) == 0:
		h.log.Log(context.Background(), level, "the plugin runs without a sandbox: this system cannot hold it",
			"plugin", name, "why", whyNot(support))
	case len(state.Lacks) > 0:
		h.log.Log(context.Background(), level, "the sandbox of the plugin does not hold all on this system",
			"plugin", name, "lacks", strings.Join(state.Lacks, ", "), "landlock", state.Landlock)
	}
}

// Plugins are the plugins, in the order of their names.
func (h *Host) Plugins() []*Plugin {
	if h == nil {
		return nil
	}
	out := make([]*Plugin, 0, len(h.plugins))
	for _, name := range slices.Sorted(maps.Keys(h.plugins)) {
		out = append(out, h.plugins[name])
	}
	return out
}

// Plugin is the plugin of that name, nil when there is none.
func (h *Host) Plugin(name string) *Plugin {
	if h == nil {
		return nil
	}
	return h.plugins[name]
}

// Run starts the programs, learns the manifests, and hands the events to the plugins (unless NoEvents) until ctx
// ends; it returns once the programs have ended.
func (h *Host) Run(ctx context.Context) {
	var running sync.WaitGroup
	if h.Rights != nil {
		running.Go(func() { h.watchRights(ctx) })
	}
	for _, plug := range h.Plugins() {
		if plug.proc != nil && plug.proc.api != "" {
			serve, err := plug.serveAPI(ctx)
			if err != nil {
				h.log.Error("the plugin gets no API of Camus", "plugin", plug.Name, "err", err)
			} else {
				running.Go(serve)
			}
		}
		if plug.proc != nil {
			running.Go(func() { plug.proc.run(ctx) })
		}
		running.Go(func() { plug.watch(ctx) })
		if !h.NoEvents {
			running.Go(func() { h.deliver(ctx, plug) })
		}
	}
	running.Wait()
	if h.sockets != "" {
		_ = os.RemoveAll(h.sockets)
	}
}

// Load takes up the events that waited when the server stopped. Call it before Run.
func (h *Host) Load(ctx context.Context) error {
	for _, plug := range h.Plugins() {
		if err := plug.queue.load(ctx); err != nil {
			return fmt.Errorf("plugin %s: %w", plug.Name, err)
		}
	}
	return nil
}

// Ready waits until every plugin told its manifest, at most until timeout: the first events and the UI then know
// them. A plugin that is not there by then is asked again in the background.
func (h *Host) Ready(ctx context.Context, timeout time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for _, plug := range h.Plugins() {
		plug.awaitProgram(ctx)
		for {
			if _, ok := plug.Manifest(); ok {
				break
			}
			if plug.check(ctx) == nil {
				break
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
}

// startGrace is how long the program of a plugin may take to open its socket before it counts as one that does not
// answer.
const startGrace = 10 * time.Second

// awaitProgram waits until the program of the plugin opened its socket, at most startGrace: asked before, a plugin that
// is still starting would count as one that does not answer, and the log would say so at every start.
func (p *Plugin) awaitProgram(ctx context.Context) {
	if p.proc == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, startGrace)
	defer cancel()
	for {
		if _, err := os.Stat(p.proc.socket); err == nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// watch asks the plugin how it is, every minute; while it has not told its manifest, every five seconds.
func (p *Plugin) watch(ctx context.Context) {
	p.awaitProgram(ctx)
	for {
		_ = p.check(ctx)
		wait := time.Minute
		if _, ok := p.Manifest(); !ok {
			wait = 5 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// check asks the plugin for its manifest, which also says whether it answers, and notes the answer: a plugin that was
// updated (a sidecar, a service of its own) tells its new actions and settings within a minute, and they count as far
// as its rights cover them. A manifest Camus cannot work with leaves the one it had.
func (p *Plugin) check(ctx context.Context) error {
	told, err := p.client.manifest(ctx)
	if err == nil {
		err = checkManifest(told)
	}
	if err == nil {
		p.mu.Lock()
		before := p.told
		p.told = told
		p.update()
		p.mu.Unlock()
		if before == nil || before.Version != told.Version {
			p.log.Info("plugin ready", "plugin", p.Name, "id", told.ID, "version", told.Version)
		}
	}
	if ctx.Err() != nil {
		return err
	}
	p.note(err)
	return err
}

// note notes how the plugin answered.
func (p *Plugin) note(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	was := p.status
	p.status = Status{Up: err == nil, Checked: time.Now().UTC()}
	if err != nil {
		p.status.Error = truncate(err.Error(), 500)
		if was.Up || was.Checked.IsZero() || was.Error != p.status.Error {
			p.log.Warn("the plugin does not answer", "plugin", p.Name, "err", err)
		}
	} else if !was.Up && !was.Checked.IsZero() {
		p.log.Info("the plugin answers again", "plugin", p.Name)
	}
}

var (
	actionID     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	fieldName    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	typeName     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	functionName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	routePath    = regexp.MustCompile(`^(/[A-Za-z0-9._~-]+)*/?$`)
	headerName   = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
)

// maxRouteHeaders is how many further headers a route may name (plugin.Route.Headers).
const maxRouteHeaders = 10

// secretHeader says whether a header is one a route never gets: the cookies and the credentials of the visitor, and
// the addresses a proxy writes, which tell who the visitor is and which the server reads itself.
func secretHeader(name string) bool {
	switch name = http.CanonicalHeaderKey(name); name {
	case "Cookie", "Authorization", "Proxy-Authorization", "Forwarded", "X-Real-Ip":
		return true
	}
	return strings.HasPrefix(name, "X-Forwarded-")
}

// routeMethods are the methods of HTTP a route may take.
var routeMethods = []string{
	http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
	http.MethodOptions,
}

// checkManifest refuses a manifest Camus cannot work with.
func checkManifest(manifest *plugin.Manifest) error {
	if manifest.API != plugin.APIVersion {
		return fmt.Errorf("the plugin speaks %q, the server %s", manifest.API, plugin.APIVersion)
	}
	if manifest.ID == "" || manifest.Title == "" {
		return errors.New("the manifest of the plugin has no id or no title")
	}
	for _, field := range manifest.Settings {
		if err := checkField(field); err != nil {
			return fmt.Errorf("the setting %q: %w", field.Name, err)
		}
	}
	for _, sub := range manifest.Events {
		if err := checkTypes(sub.PageTypes); err != nil {
			return fmt.Errorf("the events %q: %w", sub.Type, err)
		}
	}
	if channel := manifest.Channel; channel != nil {
		if err := checkTypes(channel.PageTypes); err != nil {
			return fmt.Errorf("the channel: %w", err)
		}
		names := map[string]bool{}
		for _, field := range channel.Fields {
			if err := checkField(field); err != nil {
				return fmt.Errorf("the channel, its field %q: %w", field.Name, err)
			}
			if names[field.Name] {
				return fmt.Errorf("the channel names its field %q twice", field.Name)
			}
			names[field.Name] = true
		}
	}
	if err := checkFunctions(manifest.Functions); err != nil {
		return err
	}
	if err := checkRoutes(manifest.Routes); err != nil {
		return err
	}
	if err := checkChecks(manifest.Checks); err != nil {
		return err
	}
	if err := checkSchedules(manifest.Schedules); err != nil {
		return err
	}
	if err := checkStore(manifest.Store); err != nil {
		return err
	}
	if err := checkNetwork(manifest.Network); err != nil {
		return err
	}
	if err := checkViews(manifest.Views); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, action := range manifest.Actions {
		if !actionID.MatchString(action.ID) || seen[action.ID] {
			return fmt.Errorf("the action %q: no ID, or one of another action", action.ID)
		}
		seen[action.ID] = true
		if action.Context != plugin.ContextSite && action.Context != plugin.ContextPage &&
			action.Context != plugin.ContextView {
			return fmt.Errorf("the action %q: the context %q is none the server knows", action.ID, action.Context)
		}
		if err := checkTypes(action.PageTypes); err != nil {
			return fmt.Errorf("the action %q: %w", action.ID, err)
		}
		if action.ByNote && action.Context != plugin.ContextPage {
			return fmt.Errorf("the action %q: only an action of a page goes by the note of the page", action.ID)
		}
		switch action.Role {
		case "", plugin.RoleEditor, plugin.RolePublisher, plugin.RoleAdmin:
		default:
			return fmt.Errorf("the action %q: the role %q is none the server knows", action.ID, action.Role)
		}
		if action.Label == "" {
			return fmt.Errorf("the action %q has no label", action.ID)
		}
		for _, field := range action.Params {
			if err := checkField(field); err != nil {
				return fmt.Errorf("the action %q, its field %q: %w", action.ID, field.Name, err)
			}
		}
	}
	return nil
}

// checkNetwork checks the hosts a manifest names: at most plugin.MaxNetwork, each once, as plugin.ParseHost reads them.
func checkNetwork(hosts []string) error {
	if len(hosts) > plugin.MaxNetwork {
		return fmt.Errorf("the network: more than %d hosts", plugin.MaxNetwork)
	}
	for i, host := range hosts {
		if _, err := plugin.ParseHost(host); err != nil {
			return fmt.Errorf("the network: %w", err)
		}
		if slices.Contains(hosts[:i], host) {
			return fmt.Errorf("the network names %q twice", host)
		}
	}
	return nil
}

// checkFunctions checks the functions of a manifest.
func checkFunctions(functions []plugin.Function) error {
	seen := map[string]bool{}
	for _, fn := range functions {
		if !functionName.MatchString(fn.Name) || seen[fn.Name] {
			return fmt.Errorf("the function %q: no name of small letters, digits, _ and -, or one of another "+
				"function", fn.Name)
		}
		seen[fn.Name] = true
		limit := int(maxMaxAge.Seconds())
		if fn.MaxAge < 0 || fn.MaxAge > limit || fn.Stale < -1 || fn.Stale > limit {
			return fmt.Errorf("the function %q: max_age from 0 to %d seconds, stale from -1 to as many", fn.Name,
				limit)
		}
	}
	return nil
}

// checkRoutes checks the routes of a manifest.
func checkRoutes(routes []plugin.Route) error {
	for _, route := range routes {
		if route.Path == "" || !routePath.MatchString(route.Path) || strings.Contains(route.Path, "/../") ||
			strings.HasSuffix(route.Path, "/..") || strings.Contains(route.Path, "/./") {
			return fmt.Errorf("the route %q: no path beginning with /", route.Path)
		}
		for _, method := range route.Methods {
			if !slices.Contains(routeMethods, method) {
				return fmt.Errorf("the route %q: the method %q is none the server takes", route.Path, method)
			}
		}
		if len(route.Headers) > maxRouteHeaders {
			return fmt.Errorf("the route %q: more than %d headers", route.Path, maxRouteHeaders)
		}
		for _, name := range route.Headers {
			if !headerName.MatchString(name) || secretHeader(name) {
				return fmt.Errorf("the route %q: the header %q is none a route may get", route.Path, name)
			}
		}
	}
	return nil
}

// checkTypes checks the names of the types of pages a subscription or an action names.
func checkTypes(types []string) error {
	for _, pageType := range types {
		if !typeName.MatchString(pageType) {
			return fmt.Errorf("%q is no name of a type of pages", pageType)
		}
	}
	return nil
}

func checkField(field plugin.Field) error {
	if !fieldName.MatchString(field.Name) {
		return errors.New("no name of small letters, digits and _")
	}
	if field.Label == "" {
		return errors.New("no label")
	}
	switch field.Type {
	case "", plugin.FieldText, plugin.FieldTextarea, plugin.FieldBoolean:
	case plugin.FieldSelect:
		if len(field.Options) == 0 {
			return errors.New("a select without options")
		}
	default:
		return fmt.Errorf("the type %q is none the server knows", field.Type)
	}
	return nil
}

// Manifest is what the plugin told of itself as far as its rights cover it, what the server hands it and shows of it;
// ok is false while it has not told it.
func (p *Plugin) Manifest() (*plugin.Manifest, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.manifest, p.manifest != nil
}

// network are the hosts granted the plugin now, as its manifest names them (none before it told it).
func (p *Plugin) network() []string {
	if manifest, ok := p.Manifest(); ok {
		return manifest.Network
	}
	return nil
}

// Told is what the plugin told of itself, all it asks for; ok is false while it has not told it.
func (p *Plugin) Told() (*plugin.Manifest, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.told, p.told != nil
}

// Status is what the server knows of the plugin right now.
func (p *Plugin) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

// Wants says whether the plugin wants events of the kind eventType.
func (p *Plugin) Wants(eventType string) bool {
	manifest, ok := p.Manifest()
	return ok && slices.ContainsFunc(manifest.Events, func(s plugin.Subscription) bool { return s.Type == eventType })
}

// Action is the action of the plugin with that ID.
func (p *Plugin) Action(id string) (plugin.Action, bool) {
	manifest, ok := p.Manifest()
	if !ok {
		return plugin.Action{}, false
	}
	i := slices.IndexFunc(manifest.Actions, func(a plugin.Action) bool { return a.ID == id })
	if i < 0 {
		return plugin.Action{}, false
	}
	return manifest.Actions[i], true
}

// ErrDoesNotFit is an action of a page that goes by the note of the page (plugin.Action.ByNote), which does not name
// it.
var ErrDoesNotFit = errors.New("the action does not fit as the page stands at the plugin")

// FitsNote says whether the action of a page fits as the page stands at the plugin: one that goes by the note of the
// page (plugin.Action.ByNote) only where the note names it.
func FitsNote(action plugin.Action, note *plugin.Note) bool {
	return !action.ByNote || (note != nil && slices.Contains(note.Actions, action.ID))
}

// Act hands an action to the plugin and returns its answer. The page of an action of a page comes with what the plugin
// noted on it, and the answer changes the note; an action that goes by the note it does not fit is ErrDoesNotFit.
func (p *Plugin) Act(ctx context.Context, req plugin.ActionRequest) (plugin.ActionResult, error) {
	if req.Page != nil {
		note, err := p.notes.on(ctx, req.Site.Name, req.Page.URL)
		if err != nil {
			return plugin.ActionResult{}, err
		}
		if action, ok := p.Action(req.Action); ok && !FitsNote(action, note) {
			return plugin.ActionResult{}, ErrDoesNotFit
		}
		page := *req.Page
		page.Note, req.Page = note, &page
	}
	result, err := p.client.action(ctx, req)
	countAction(ctx, p.Name, req.Action, err)
	var ce *callError
	if err != nil && !errors.As(err, &ce) {
		p.note(err) // it could not be reached
	}
	if err == nil && req.Page != nil {
		p.keepNote(ctx, req.Site.Name, req.Page.URL, plugin.EventReply{Note: result.Note, Forget: result.Forget},
			NoteChange{User: req.User.ID})
	}
	return result, err
}

// NoteOn is what the plugin noted on the page at address of the site, nil when nothing.
func (p *Plugin) NoteOn(ctx context.Context, siteName, address string) (*plugin.Note, error) {
	return p.notes.on(ctx, siteName, address)
}

// NotesOf are what the plugin noted on the pages of the site, by their addresses.
func (p *Plugin) NotesOf(ctx context.Context, siteName string) (map[string]plugin.Note, error) {
	return p.notes.of(ctx, siteName)
}

// keepNote changes the note on a page as the plugin answered, and tells Host.OnNote of a change (about: what it
// answered, see NoteChange). A state the protocol does not know is dropped (logged).
func (p *Plugin) keepNote(ctx context.Context, siteName, address string, reply plugin.EventReply, about NoteChange) {
	if !reply.Forget && reply.Note == nil {
		return
	}
	before, err := p.notes.on(ctx, siteName, address)
	if err != nil {
		p.log.ErrorContext(ctx, "the note of a plugin on a page could not be read", "plugin", p.Name,
			"site", siteName, "page", address, "err", err)
		return
	}
	after := reply.Note
	if reply.Forget {
		after = nil
	}
	if after != nil && after.State != "" && !slices.Contains(plugin.NoteStates, after.State) {
		p.log.WarnContext(ctx, "a plugin noted a state on a page the server does not know; it is left out",
			"plugin", p.Name, "site", siteName, "page", address, "state", after.State)
		note := *after
		note.State, after = "", &note
	}
	switch {
	case after != nil && len(after.Sheet) > 0:
		after = p.texts(ctx, siteName, address, after, before, about)
	case after != nil:
		after = withinLimits(*after)
	}
	before, err = p.notes.update(ctx, siteName, address, func(current *plugin.Note) (*plugin.Note, error) {
		if after != nil && len(after.Sheet) > 0 {
			keepRevised(after, current) // as they are now: an editor may have revised a text while the service wrote
			if data, err := json.Marshal(after); err == nil && len(data) > plugin.MaxNote {
				keepRevised(after, nil) // too large with them: the note goes before them
			}
		}
		return after, nil
	})
	if err != nil {
		p.log.ErrorContext(ctx, "the note of a plugin on a page could not be kept", "plugin", p.Name,
			"site", siteName, "page", address, "err", err)
		return
	}
	if sameNote(before, after) || p.host == nil || p.host.OnNote == nil {
		return
	}
	about.Plugin, about.Site, about.Address, about.Before, about.After = p.Name, siteName, address, before, after
	p.host.OnNote(ctx, about)
}

// ForgetNote drops what the plugin noted on the page at address of the site, as user asked in the editorial UI (a page
// that is gone from the site, which the plugin hears of no more).
func (p *Plugin) ForgetNote(ctx context.Context, siteName, address, user string) {
	p.keepNote(ctx, siteName, address, plugin.EventReply{Forget: true}, NoteChange{User: user})
}

// texts is the note within its limits (see withinLimits), with the text to enter for each entry of its sheet that
// Camus writes (see plugin.SheetEntry): for the note of an event, the one the entry asks for (Write) by the AI
// service, and its value shorter where it is longer than the form takes (Max); else it is cut at a word. A text the
// AI service wrote for the note before stays while what it was made of is the same (an action, such as the one that
// says the sheet was entered, keeps it, and never waits for the service).
func (p *Plugin) texts(
	ctx context.Context, siteName, address string, note, before *plugin.Note, about NoteChange,
) *plugin.Note {
	given := note.Sheet // the values as the plugin gave them, for the service: not cut to the limits of a note
	note = withinLimits(*note)
	for i := range note.Sheet {
		entry := &note.Sheet[i]
		entry.Text, entry.TextBy, entry.Revised, entry.RevisedBy = "", "", "", ""
		long := entry.Max > 0 && utf8.RuneCountInString(given[i].Value) > entry.Max
		if entry.Kind == plugin.SheetFile || (entry.Write == "" && !long) {
			continue
		}
		if was := sameEntry(before, i, entry); was != nil && was.Write == entry.Write && was.Text != "" &&
			(was.TextBy == plugin.TextWritten || was.TextBy == plugin.TextShortened) {
			entry.Text, entry.TextBy = was.Text, was.TextBy
			continue
		}
		if long {
			entry.Text, entry.TextBy = ai.CutAtWord(given[i].Value, entry.Max), plugin.TextCut
		}
		if about.Event == "" || p.host == nil || p.host.Write == nil {
			continue
		}
		title := p.Name
		if manifest, ok := p.Manifest(); ok && manifest.Title != "" {
			title = manifest.Title
		}
		asked := *entry
		asked.Value = given[i].Value
		text, err := p.host.Write(ctx, siteName, address, about.By, title, asked)
		switch {
		case err != nil:
			p.log.WarnContext(ctx, "the AI service could not write the text of a field of a sheet", "plugin", p.Name,
				"site", siteName, "page", address, "field", entry.Label, "err", err)
		case text != "" && entry.Write != "":
			entry.Text, entry.TextBy = ai.CutAtWord(text, entry.Max), plugin.TextWritten
		case text != "":
			entry.Text, entry.TextBy = ai.CutAtWord(text, entry.Max), plugin.TextShortened
		}
	}
	for i := range note.Sheet {
		note.Sheet[i].Text = cutBytes(note.Sheet[i].Text, plugin.MaxSheetValue)
	}
	return withinLimits(*note) // with the texts, the note may be too large: its longest values are cut
}

// sameEntry is the entry at i of the sheet of before, where it is the field entry is, with the same value and limit;
// nil where it is not.
func sameEntry(before *plugin.Note, i int, entry *plugin.SheetEntry) *plugin.SheetEntry {
	if before == nil || i >= len(before.Sheet) {
		return nil
	}
	was := &before.Sheet[i]
	if was.Label != entry.Label || was.Value != entry.Value || was.Max != entry.Max {
		return nil
	}
	return was
}

// keepRevised gives the entries of the sheet of note the texts an editor revised in current (see
// plugin.SheetEntry.Revised), where they are the same fields with the same values.
func keepRevised(note, current *plugin.Note) {
	for i := range note.Sheet {
		entry := &note.Sheet[i]
		entry.Revised, entry.RevisedBy = "", ""
		if was := sameEntry(current, i, entry); was != nil && was.Revised != "" {
			entry.Revised, entry.RevisedBy = was.Revised, was.RevisedBy
		}
	}
}

// ErrSheetChanged means a revised text for an entry of a sheet that is not there as it was: the plugin noted the page
// anew meanwhile.
var ErrSheetChanged = errors.New("the sheet changed meanwhile: open it again")

// ErrNoteTooLarge means a revised text that would make the note larger than it may be (plugin.MaxNote).
var ErrNoteTooLarge = errors.New("the text is too long for the note")

// Revise keeps text as what to enter for the entry at index of the sheet the plugin noted on the page at address of
// the site, as user revised it in the editorial UI (see plugin.SheetEntry.Revised): while the entry is the one with
// value (else ErrSheetChanged), cut at its Max. "" drops the revised text.
func (p *Plugin) Revise(
	ctx context.Context, siteName, address string, index int, value, text, user string,
) (*plugin.Note, error) {
	var after *plugin.Note
	var label string
	before, err := p.notes.update(ctx, siteName, address, func(current *plugin.Note) (*plugin.Note, error) {
		if current == nil || index < 0 || index >= len(current.Sheet) || current.Sheet[index].Value != value ||
			current.Sheet[index].Kind == plugin.SheetFile {
			return nil, ErrSheetChanged
		}
		note := *current
		note.Sheet = slices.Clone(current.Sheet)
		entry := &note.Sheet[index]
		label, entry.Revised, entry.RevisedBy = entry.Label, "", ""
		if text = strings.TrimSpace(text); text != "" {
			entry.Revised, entry.RevisedBy = cutBytes(ai.CutAtWord(text, entry.Max), plugin.MaxSheetValue), user
		}
		if data, err := json.Marshal(note); err != nil || len(data) > plugin.MaxNote {
			return nil, ErrNoteTooLarge
		}
		after = &note
		return after, nil
	})
	if err != nil {
		return nil, err
	}
	if !sameNote(before, after) && p.host != nil && p.host.OnNote != nil {
		p.host.OnNote(ctx, NoteChange{
			Plugin: p.Name, Site: siteName, Address: address, Before: before, After: after, User: user, Revised: label,
		})
	}
	return after, nil
}

// withinLimits is the note with a sheet of at most plugin.MaxSheet entries, each value cut at plugin.MaxSheetValue
// bytes (never in the middle of a character), and a kind the protocol knows, and at most plugin.MaxNoteActions
// actions, each an ID of an action once; while the note is larger than plugin.MaxNote, its longest value is cut
// further.
func withinLimits(note plugin.Note) *plugin.Note {
	var actions []string
	for _, id := range note.Actions {
		if actionID.MatchString(id) && !slices.Contains(actions, id) && len(actions) < plugin.MaxNoteActions {
			actions = append(actions, id)
		}
	}
	note.Actions = actions
	note.Proposals = proposalsWithinLimits(note.Proposals)
	sheet := slices.Clone(note.Sheet[:min(len(note.Sheet), plugin.MaxSheet)])
	for i, entry := range sheet {
		entry.Value = cutBytes(entry.Value, plugin.MaxSheetValue)
		entry.Write = cutBytes(strings.TrimSpace(entry.Write), plugin.MaxWrite)
		entry.Max = max(entry.Max, 0)
		if entry.Kind != plugin.SheetLong && entry.Kind != plugin.SheetFile {
			entry.Kind = ""
		}
		sheet[i] = entry
	}
	note.Sheet = sheet
	for range 4 * plugin.MaxSheet {
		data, err := json.Marshal(note)
		if err != nil || len(data) <= plugin.MaxNote {
			break
		}
		longest := 0
		for i := range sheet {
			if len(sheet[i].Value) > len(sheet[longest].Value) {
				longest = i
			}
		}
		value := sheet[longest].Value
		if value == "" {
			break // what is too large is not the sheet: the note is not kept
		}
		sheet[longest].Value = cutBytes(value, max(len(value)-(len(data)-plugin.MaxNote), len(value)/2))
	}
	return &note
}

// proposalsWithinLimits are the proposals of a note the editor may offer: at most plugin.MaxProposals, each for a field
// with a name the protocol takes and once, with a value of at most plugin.MaxProposalValue bytes (a longer one, an
// address cut short, would be wrong).
func proposalsWithinLimits(proposals []plugin.Proposal) []plugin.Proposal {
	var out []plugin.Proposal
	for _, proposal := range proposals {
		proposal.Value = strings.TrimSpace(proposal.Value)
		proposal.Label = cutBytes(strings.TrimSpace(proposal.Label), 200)
		if !proposalField.MatchString(proposal.Field) || proposal.Value == "" ||
			len(proposal.Value) > plugin.MaxProposalValue || len(out) == plugin.MaxProposals ||
			slices.ContainsFunc(out, func(known plugin.Proposal) bool { return known.Field == proposal.Field }) {
			continue
		}
		out = append(out, proposal)
	}
	return out
}

// proposalField is the name of a field of a page a plugin may propose a value for (see plugin.Proposal.Field).
var proposalField = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// cutBytes is text cut at most limit bytes, never in the middle of a character.
func cutBytes(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	limit = max(limit, 0)
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}

// sameNote says whether two notes say the same.
func sameNote(a, b *plugin.Note) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Text == b.Text && a.Link == b.Link && a.State == b.State && maps.Equal(a.Data, b.Data) &&
		slices.Equal(a.Sheet, b.Sheet)
}

// withNote is an event of a page with what the plugin noted on the page by now (an event waits; the one before it may
// have changed the note), and the event's data as it was (the site, the page, who made it live).
func (p *Plugin) withNote(ctx context.Context, event plugin.Event) (plugin.Event, *plugin.PageEvent, error) {
	var data plugin.PageEvent
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return event, nil, nil //nolint:nilerr // the plugin says what it makes of it
	}
	note, err := p.notes.on(ctx, data.Site.Name, data.Page.URL)
	if err != nil {
		return event, nil, err
	}
	data.Page.Note = note
	if event.Data, err = json.Marshal(data); err != nil {
		return event, nil, err
	}
	return event, &data, nil
}

// Events are the events that wait for the plugin, and those it did not take (the newest first).
func (p *Plugin) Events() (waiting, failed []Entry) { return p.queue.entries() }

// Counts are how many events wait for the plugin and how many it did not take.
func (p *Plugin) Counts() (waiting, failed int) { return p.queue.counts() }

// Retry sends a failed event again.
func (p *Plugin) Retry(ctx context.Context, id string) error { return p.queue.retry(ctx, id) }

// Discard deletes a failed event.
func (p *Plugin) Discard(ctx context.Context, id string) error { return p.queue.discard(ctx, id) }

// Served lets the events of a release that wait for the live servers go: every one serves it now (see
// Follower.Served).
func (h *Host) Served(ctx context.Context, release string) {
	for _, plug := range h.Plugins() {
		plug.queue.due(ctx, release)
	}
}

// Add puts an event into the queue of the plugin, to go out at notBefore at the earliest.
func (p *Plugin) Add(ctx context.Context, event plugin.Event, notBefore time.Time) {
	p.queue.add(ctx, event, notBefore)
}

// deliver hands the plugin its events one after the other, until ctx ends. An event the plugin does not take is sent
// again, a minute later and then longer apart (at most an hour), and the events after it wait: they go in the order
// they came. One it refuses for good, or does not take within a day, goes to the failed ones.
func (h *Host) deliver(ctx context.Context, plug *Plugin) {
	retry := h.retry
	if retry <= 0 {
		retry = time.Minute
	}
	failures := 0
	loop := h.Alarm.Loop("events for the plugin " + plug.Name)
	defer loop.Stop()
	for {
		next, ok := plug.queue.first()
		if !ok {
			if !loop.Sleep(ctx, alarm.Forever, time.Time{}, plug.queue.wake) {
				return
			}
			continue
		}
		if wait := time.Until(next.NotBefore); wait > 0 {
			if !loop.Sleep(ctx, wait, next.NotBefore, plug.queue.wake) {
				return
			}
			continue
		}
		if _, known := plug.Manifest(); !known { // whether it may still hear of it, it tells with its manifest
			if !loop.Sleep(ctx, 5*time.Second, time.Time{}, plug.queue.wake) {
				return
			}
			continue
		}
		if !plug.mayHear(next.Event) {
			plug.queue.fail(ctx, next, errNotGranted)
			countEvent(ctx, plug.Name, next.Event.Type, resultFailed)
			continue
		}
		if time.Since(next.Since) > maxWait {
			plug.queue.fail(ctx, next, fmt.Errorf("the plugin did not take it within a day: %s", next.Error))
			countEvent(ctx, plug.Name, next.Event.Type, resultFailed)
			failures = 0
			continue
		}
		err := plug.send(ctx, next.Event)
		switch {
		case err == nil:
			plug.queue.done(ctx, next)
			countEvent(ctx, plug.Name, next.Event.Type, resultDelivered)
			if failures > 0 {
				plug.note(nil)
			}
			failures = 0
			continue
		case ctx.Err() != nil:
			return
		case permanent(err):
			plug.log.ErrorContext(ctx, "the plugin refused an event", "plugin", plug.Name, "event", next.Event.ID,
				"type", next.Event.Type, "err", err)
			plug.queue.fail(ctx, next, err)
			countEvent(ctx, plug.Name, next.Event.Type, resultFailed)
			failures = 0
			continue
		}
		failures++
		plug.queue.tried(next, err)
		countEvent(ctx, plug.Name, next.Event.Type, resultRetried)
		var ce *callError
		if !errors.As(err, &ce) {
			plug.note(err)
		}
		pause := min(retry<<min(failures-1, 6), time.Hour)
		plug.log.WarnContext(ctx, "the plugin did not take an event; it is sent again", "plugin", plug.Name,
			"event", next.Event.ID, "in", pause, "err", err)
		if !loop.Sleep(ctx, pause, time.Now().Add(pause), nil) {
			return
		}
	}
}

// send hands an event to the plugin; one of a page goes with the note on the page, and the answer changes it; the
// answer to a new comment may carry a verdict about it.
func (p *Plugin) send(ctx context.Context, event plugin.Event) error {
	var data *plugin.PageEvent
	if plugin.IsPageEvent(event.Type) {
		var err error
		if event, data, err = p.withNote(ctx, event); err != nil {
			return err
		}
	}
	reply, err := p.client.event(ctx, event)
	if err == nil && data != nil && data.Page.URL != "" {
		p.keepNote(ctx, data.Site.Name, data.Page.URL, reply, NoteChange{Event: event.Type, By: data.By})
	}
	if verdict, ok := p.verdictOf(event, reply); err == nil && ok && p.host != nil && p.host.OnVerdict != nil {
		p.host.OnVerdict(ctx, verdict)
	}
	return err
}
