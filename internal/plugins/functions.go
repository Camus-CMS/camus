package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The functions of the plugins (see plugin.Function): what the templates of a theme ask a plugin for while a page
// renders (render.Env.Plugin). An answer is kept for its max_age, for every render that asks the same (the plugin, the
// function, the site and its settings, the language, the arguments); while a plugin cannot give a new one it stands
// in for a while longer (stale). A page never waits longer than function_timeout for a plugin, and never fails
// because of one: a call that gets nothing gives the template nil. A function that failed is not called again for
// pauseAfterFailure, and not at all while the plugin does not answer, so that the pages do not wait for it each time;
// one that refused what a call asked (4xx, as for an argument it cannot use) gives that call nil for its max_age, and
// goes on answering the others.

const (
	defaultMaxAge     = time.Minute
	maxMaxAge         = 24 * time.Hour
	pauseAfterFailure = 10 * time.Second
	// maxAnswers is how many answers a server keeps, of every function of every plugin.
	maxAnswers = 10000
	// maxArgs is the size of the arguments of a call, in JSON.
	maxArgs = 16 << 10
)

// What became of a call of a function (camus.plugin.result of camus.plugin.functions).
const (
	callAnswered = "answered" // the plugin answered
	callKept     = "kept"     // the answer it gave before still held
	callStale    = "stale"    // it gave none, and the one before stood in
	callNone     = "none"     // it gave none, and there was none before
)

// answer is what a function answered, kept for the calls that ask the same.
type answer struct {
	value any
	fresh time.Time // shown until then
	stale time.Time // until then it stands in while the plugin gives no new one
}

// flight is a call of a function under way, which the calls that ask the same meanwhile wait for.
type flight struct {
	done   chan struct{}
	value  any
	until  time.Time
	result string // what became of it (callAnswered, …)
}

// functionCalls keeps the answers of the functions, the calls under way and the functions that failed.
type functionCalls struct {
	mu      sync.Mutex
	answers map[string]*answer
	flights map[string]*flight
	paused  map[string]time.Time // plugin/function → when it may be called again
	warned  map[string]time.Time // what was logged when, so that a failing function does not fill the log
}

func newFunctionCalls() *functionCalls {
	return &functionCalls{
		answers: map[string]*answer{}, flights: map[string]*flight{}, paused: map[string]time.Time{},
		warned: map[string]time.Time{},
	}
}

// Call calls the function of the plugin for a page of the site in the language with the arguments, for
// render.Env.Plugin: its answer (nil for none), and until when a page that shows it may be kept (zero: no bound).
func (h *Host) Call(
	ctx context.Context, st *site.Site, name, function, language string, args map[string]any,
) (any, time.Time) {
	now := time.Now()
	plug := h.Plugin(name)
	if plug == nil {
		h.warn(ctx, name, "a template calls a plugin this server does not run", "plugin", name, "function", function)
		return nil, time.Time{}
	}
	settings, uses := st.Plugins[name]
	if !uses {
		h.warn(ctx, name+"/"+st.Name, "a template calls a plugin its site does not use", "plugin", name,
			"function", function, "site", st.Name)
		return nil, time.Time{}
	}
	manifest, ok := plug.Manifest()
	if !ok { // it is starting, or did not answer yet: the page is rendered again soon
		return nil, now.Add(pauseAfterFailure)
	}
	fn, ok := findFunction(manifest, function)
	if !ok {
		h.warn(ctx, name+"/"+function, "a template calls a function the plugin does not offer", "plugin", name,
			"function", function)
		return nil, time.Time{}
	}
	argsJSON, err := json.Marshal(args)
	if err == nil && len(argsJSON) > maxArgs {
		err = errors.New("the arguments are too large")
	}
	if err != nil {
		h.warn(ctx, name+"/"+function, "a template calls a function with arguments that cannot be sent", "plugin",
			name, "function", function, "err", err)
		return nil, time.Time{}
	}
	settingsJSON, _ := json.Marshal(settings) // a map of texts
	key := strings.Join([]string{name, function, st.Name, string(settingsJSON), language, string(argsJSON)}, "\x00")
	req := plugin.FunctionRequest{
		Function: function, Site: SiteOf(st, settings), Language: language, Args: args,
	}
	return h.calls.call(ctx, h, plug, fn, key, req, now)
}

// call answers a call from what is kept, or asks the plugin: once for all the calls that ask the same meanwhile.
func (c *functionCalls) call(
	ctx context.Context, host *Host, plug *Plugin, fn plugin.Function, key string, req plugin.FunctionRequest,
	now time.Time,
) (any, time.Time) {
	c.mu.Lock()
	kept := c.answers[key]
	if kept != nil && now.Before(kept.fresh) {
		c.mu.Unlock()
		countFunction(ctx, plug.Name, fn.Name, callKept)
		return kept.value, kept.fresh
	}
	pausedKey := plug.Name + "/" + fn.Name
	if now.Before(c.paused[pausedKey]) || !plug.answers() {
		c.mu.Unlock()
		return c.without(ctx, plug.Name, fn.Name, kept, now)
	}
	if running := c.flights[key]; running != nil {
		c.mu.Unlock()
		select {
		case <-running.done:
			countFunction(ctx, plug.Name, fn.Name, running.result)
			return running.value, running.until
		case <-ctx.Done():
			return c.without(ctx, plug.Name, fn.Name, kept, now)
		}
	}
	running := &flight{done: make(chan struct{})}
	c.flights[key] = running
	c.mu.Unlock()

	// the call goes on when the request that started it ends: the others wait for it, and what it answers is kept
	callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), host.functionTimeout(plug.Name))
	result, err := plug.client.function(callCtx, req)
	cancel()
	c.mu.Lock()
	defer func() {
		delete(c.flights, key)
		close(running.done)
		c.mu.Unlock()
	}()
	if err != nil && permanent(err) {
		// it refuses what this call asks (an argument it cannot use): nothing, for as long as an answer would hold;
		// the calls that ask something else go on
		maxAge, _ := lifetime(fn, 0)
		fresh := time.Now().Add(maxAge)
		c.keep(key, &answer{fresh: fresh, stale: fresh})
		host.warnLocked(ctx, c, pausedKey+"/refused", "a function of a plugin refuses what a template asks", "plugin",
			plug.Name, "function", fn.Name, "site", req.Site.Name, "args", req.Args, "err", err)
		running.until, running.result = fresh, callNone
		countFunction(ctx, plug.Name, fn.Name, callNone)
		return nil, fresh
	}
	if err != nil {
		c.paused[pausedKey] = time.Now().Add(pauseAfterFailure)
		host.warnLocked(ctx, c, pausedKey, "a function of a plugin gives nothing", "plugin", plug.Name, "function",
			fn.Name, "err", err)
		running.value, running.until, running.result = withoutAnswer(kept, now)
		countFunction(ctx, plug.Name, fn.Name, running.result)
		return running.value, running.until
	}
	maxAge, stale := lifetime(fn, result.MaxAge)
	fresh := time.Now().Add(maxAge)
	c.keep(key, &answer{value: result.Value, fresh: fresh, stale: fresh.Add(stale)})
	running.value, running.until, running.result = result.Value, fresh, callAnswered
	countFunction(ctx, plug.Name, fn.Name, callAnswered)
	return result.Value, fresh
}

// without is what a call gets when the plugin gives no answer: the one before while it may stand in, else nil; the
// page that shows it is rendered again after pauseAfterFailure.
func (*functionCalls) without(
	ctx context.Context, name, function string, kept *answer, now time.Time,
) (any, time.Time) {
	value, until, result := withoutAnswer(kept, now)
	countFunction(ctx, name, function, result)
	return value, until
}

// withoutAnswer is without, with what became of the call, which it does not count.
func withoutAnswer(kept *answer, now time.Time) (any, time.Time, string) {
	again := now.Add(pauseAfterFailure)
	if kept != nil && now.Before(kept.stale) {
		return kept.value, again, callStale
	}
	return nil, again, callNone
}

// keep keeps an answer; with too many kept, those that may no longer stand in go first, then any.
func (c *functionCalls) keep(key string, a *answer) {
	c.answers[key] = a
	if len(c.answers) <= maxAnswers {
		return
	}
	now := time.Now()
	maps.DeleteFunc(c.answers, func(_ string, kept *answer) bool { return !now.Before(kept.stale) })
	for other := range c.answers { // the order of a map is any
		if len(c.answers) <= maxAnswers*9/10 {
			break
		}
		if other != key {
			delete(c.answers, other)
		}
	}
}

// lifetime is how long an answer is shown, and how long it stands in after that: maxAge of the answer where it names
// one, else that of the function; stale as the function says.
func lifetime(fn plugin.Function, answered int) (maxAge, stale time.Duration) {
	maxAge = defaultMaxAge
	switch {
	case answered > 0:
		maxAge = time.Duration(answered) * time.Second
	case fn.MaxAge > 0:
		maxAge = time.Duration(fn.MaxAge) * time.Second
	}
	maxAge = min(maxAge, maxMaxAge)
	switch {
	case fn.Stale < 0:
		stale = 0
	case fn.Stale > 0:
		stale = min(time.Duration(fn.Stale)*time.Second, maxMaxAge)
	default:
		stale = maxAge
	}
	return maxAge, stale
}

func findFunction(manifest *plugin.Manifest, name string) (plugin.Function, bool) {
	for _, fn := range manifest.Functions {
		if fn.Name == name {
			return fn, true
		}
	}
	return plugin.Function{}, false
}

// functionTimeout is how long a page waits for a function of the plugin.
func (h *Host) functionTimeout(name string) time.Duration {
	if d := h.timeouts[name]; d > 0 {
		return d
	}
	return 2 * time.Second
}

// warnInterval is how long a warning about the same thing is not logged again.
const warnInterval = 5 * time.Minute

// warn logs a warning about what key names, at most every warnInterval.
func (h *Host) warn(ctx context.Context, key, msg string, args ...any) {
	h.calls.mu.Lock()
	defer h.calls.mu.Unlock()
	h.warnLocked(ctx, h.calls, key, msg, args...)
}

func (h *Host) warnLocked(ctx context.Context, c *functionCalls, key, msg string, args ...any) {
	now := time.Now()
	if last, ok := c.warned[key]; ok && now.Sub(last) < warnInterval {
		return
	}
	c.warned[key] = now
	h.log.WarnContext(ctx, msg, args...)
}

// answers says whether the plugin answers: not while the last time it was asked, it did not.
func (p *Plugin) answers() bool {
	status := p.Status()
	return status.Up || status.Checked.IsZero()
}
