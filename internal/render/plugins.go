package render

import (
	"context"
	"errors"
	"maps"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
)

// The functions of the plugins in the templates (see package plugins and plugin.Function): a template asks a plugin
// the site uses for something while the page renders, the weather at a place or the seats left for an event, and
// shows the answer:
//
//	{{ with .Env.Plugin "weather" "forecast" (dict "place" .Fields.place) }}{{ .temperature }} °C{{ end }}
//
// The answer is made for the request, not published: a release keeps no HTML of a page that calls a function of a
// plugin its site uses (ErrCallsPlugins), so the live servers render it for each request, and the audit server, which
// runs no plugins, shows it without the answers. A call of a plugin the site does not use gives nil and changes
// nothing, so that a theme can offer what a plugin shows to the sites that use it:
//
//	{{ if .Env.UsesPlugin "weather" }}…{{ end }}

// PluginFunctions calls the functions of the plugins for the renders (see Env.Plugin).
type PluginFunctions interface {
	// Call calls the function of the plugin for a page of the site in the language, with the arguments: its answer
	// (nil for none), and until when a page that shows it may be kept (zero: no bound).
	Call(ctx context.Context, st *site.Site, plugin, function, language string, args map[string]any) (any, time.Time)
	// AvailabilityOf are the functions of the plugins that tell how it stands with the tickets of the page, as src
	// holds it (see Env.Availability): one for each channel it is sent to that tells it, with the arguments for the
	// page. It calls none of them.
	AvailabilityOf(ctx context.Context, src resource.Driver, st *site.Site, pageModel *model.Model) []AvailabilityCall
}

// AvailabilityCall is a function of a plugin that tells how it stands with the tickets of a page (see
// plugin.Channel.Availability), with the arguments for the page.
type AvailabilityCall struct {
	Plugin, Function string
	Args             map[string]any
}

// ErrCallsPlugins says that a page calls a function of a plugin: a release does not keep its HTML.
var ErrCallsPlugins = errors.New("shows what a plugin answers")

// pluginState is what a render knows of the plugins; shared with embedded views, like vol.
type pluginState struct {
	// off: the render is for a release (the HTML of its pages, the image variants they show), which keeps nothing a
	// plugin answers: no function is called.
	off    bool
	called atomic.Bool // a template called a function of a plugin
}

// Plugin is what the function of a plugin answers, for the site of the page, in the language of the page: a text, a
// number, a list or a map, as the plugin gives it; nil where it gives nothing (it does not answer in time and has no
// answer from before, the site does not use the plugin, the server does not run it). A template shows it with "with",
// so that the page shows nothing in its place then:
//
//	{{ with .Env.Plugin "tickets" "seats" (dict "event" .Fields.ticket_id) }}{{ .left }} seats left{{ end }}
//
// The arguments are maps (dict), merged in their order.
func (e *Env) Plugin(name, function string, args ...map[string]any) any {
	if !e.UsesPlugin(name) {
		return nil
	}
	if e.plugins == nil {
		e.plugins = &pluginState{}
	}
	e.plugins.called.Store(true)
	if e.plugins.off || e.r == nil || e.r.Plugins == nil {
		return nil
	}
	var merged map[string]any
	for _, arg := range args {
		if merged == nil {
			merged = make(map[string]any, len(arg))
		}
		maps.Copy(merged, arg)
	}
	value, until := e.r.Plugins.Call(e.Ctx, e.Site, name, function, e.Lang, merged)
	if !until.IsZero() && e.vol != nil {
		e.vol.bound(until)
	}
	return value
}

// Availability is how it stands with the tickets of a page (an event), as a channel it is sent to tells it (a ticket
// shop, see plugin.Channel.Availability), on the servers that run that plugin: a map with sold_out (true where none
// are left), left (how many are left where the channel tells it, as when only a few are; 0 tells nothing) and url
// (where to buy them, where that is another address than the page names; "" else). nil where no channel the page is
// sent to tells anything, where none answers in time, and for an event, or a date of it, that is cancelled or
// postponed (see EventStatus). A page sent to such a channel is rendered for each request,
// as one that calls Plugin:
//
//	{{ with .Env.Availability .Model }}
//	  {{ if .sold_out }}Sold out{{ else if .left }}Only {{ .left }} left{{ end }}
//	{{ end }}
func (e *Env) Availability(target any) map[string]any {
	pageModel, err := e.resolve(target)
	if err != nil || pageModel == nil || e.r == nil || e.r.Plugins == nil || e.Source == nil {
		return nil
	}
	if status := e.EventStatus(pageModel); status == model.StatusCancelled || status == model.StatusPostponed {
		return nil // nothing to sell for a date that does not take place
	}
	if pageModel.Series != nil {
		pageModel = pageModel.Series // a date of a recurring event: the event itself is sent
	}
	calls := e.r.Plugins.AvailabilityOf(e.Ctx, e.Source, e.Site, pageModel)
	if len(calls) == 0 {
		return nil
	}
	if e.plugins == nil {
		e.plugins = &pluginState{}
	}
	e.plugins.called.Store(true)
	if e.plugins.off {
		return nil
	}
	for _, call := range calls {
		value, until := e.r.Plugins.Call(e.Ctx, e.Site, call.Plugin, call.Function, e.Lang, call.Args)
		if !until.IsZero() && e.vol != nil {
			e.vol.bound(until)
		}
		if availability := availabilityOf(value); availability != nil {
			return availability
		}
	}
	return nil
}

// availabilityOf is what a function of the availability answered (a plugin.Availability, as JSON), as a template gets
// it; nil where it tells nothing.
func availabilityOf(value any) map[string]any {
	answer, _ := value.(map[string]any)
	soldOut, _ := answer["sold_out"].(bool)
	left := 0
	if number, ok := answer["left"].(float64); ok && number > 0 && number < 1e9 {
		left = int(number)
	}
	link, _ := answer["url"].(string)
	if parsed, err := url.Parse(link); err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") ||
		parsed.Host == "" {
		link = ""
	}
	if !soldOut && left == 0 && link == "" {
		return nil
	}
	return map[string]any{"sold_out": soldOut, "left": left, "url": link}
}

// UsesPlugin says whether the site of the page uses the plugin (its definition names it, see Site.Plugins).
func (e *Env) UsesPlugin(name string) bool {
	_, uses := e.Site.UsesPlugin(name)
	return uses
}

// CallsPlugins says whether the templates of the render called a function of a plugin.
func (e *Env) CallsPlugins() bool { return e.plugins != nil && e.plugins.called.Load() }

// renderForRelease marks the render as one for a release: it calls no plugin.
func (e *Env) renderForRelease() {
	if e.plugins == nil {
		e.plugins = &pluginState{}
	}
	e.plugins.off = true
}
