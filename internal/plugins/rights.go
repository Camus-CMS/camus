package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/plugin"
)

// The rights of the plugins (see plugin.Right and "Rights" in docs/PLUGINS.md). A plugin asks for its rights with its
// manifest (plugin.Manifest.Rights); an administrator grants them one at a time, or the configuration grants them ahead
// (config.Plugin.Rights). The rest of the server sees only the part of the manifest the rights cover (see restrict):
// the events the plugin hears of, the actions and the views the editorial UI shows, the functions the templates call,
// the routes that answer visitors, the channel the editors send pages to, the checks before publishing, the schedules,
// the store and the hosts it reaches through the proxy (see proxy.go). What an updated plugin asks for beyond its
// rights waits until it is granted as well, while what was granted goes on.
//
// The grants lie beside the releases (publish.dir, RightsKey), where the editorial server writes them and every server
// reads them, every rightsInterval: a right withdrawn holds on the live servers within seconds, whatever release they
// serve, and a rollback does not bring one back. A grant names the plugin it was made for (plugin.Manifest.ID): another
// plugin configured under the same name has none of its rights.

// RightsKey is the key of the grants in the store of the releases.
const RightsKey = "plugin-rights.json"

// rightsInterval is how often a server reads the grants anew.
const rightsInterval = 10 * time.Second

// Grant is a right an administrator granted a plugin.
type Grant struct {
	plugin.Right
	By string    `json:"by"` // who granted it
	At time.Time `json:"at"`
	// Version is the version of the plugin it was granted to.
	Version string `json:"version,omitempty"`
}

// grants are the rights administrators granted a plugin, as they are kept.
type grants struct {
	ID     string  `json:"id"` // of the plugin they were granted to (plugin.Manifest.ID)
	Rights []Grant `json:"rights"`
}

// ErrNotAsked is a right to grant that the plugin does not ask for.
var ErrNotAsked = errors.New("the plugin does not ask for that right")

// ErrConfigured is a right to withdraw that the configuration of the server grants.
var ErrConfigured = errors.New("the configuration of the server grants that right")

// ErrNotReady is a right to grant to a plugin that has not told its manifest yet.
var ErrNotReady = errors.New("the plugin has not told what it is yet")

// errNotGranted is why an event that waited did not go to the plugin.
var errNotGranted = errors.New("the plugin no longer hears of such events: its rights or its manifest changed")

// mayHear says whether the plugin hears of the event as it stands now: an event that waited while a right was withdrawn
// does not go out.
func (p *Plugin) mayHear(event plugin.Event) bool {
	manifest, ok := p.Manifest()
	if !ok {
		return false
	}
	if event.Type == plugin.EventSchedule {
		name := scheduleName(event)
		return slices.ContainsFunc(manifest.Schedules, func(s plugin.Schedule) bool { return s.Name == name })
	}
	for _, sub := range manifest.Events {
		if sub.Type != event.Type {
			continue
		}
		if !plugin.IsPageEvent(event.Type) || len(sub.PageTypes) == 0 || manifest.Channel != nil {
			return true
		}
		var data struct {
			Page struct {
				Type string `json:"type"`
			} `json:"page"`
		}
		if json.Unmarshal(event.Data, &data) == nil && slices.Contains(sub.PageTypes, data.Page.Type) {
			return true
		}
	}
	return false
}

// fullRight is the right of that name with all it can cover: what the configuration grants.
func fullRight(name string) plugin.Right {
	switch name {
	case plugin.RightActions, plugin.RightViews:
		return plugin.Right{Name: name, Scope: []string{plugin.RoleAdmin, plugin.RoleEditor, plugin.RolePublisher}}
	case plugin.RightChannel:
		return plugin.Right{Name: name, Scope: []string{plugin.ScopeAvailability, plugin.ScopeFeed}}
	}
	return plugin.Right{Name: name} // the pages of every type, every host asked for; the others have no scope
}

// covers says whether the right granted covers the one asked for: of the same name, with all of its scope (a grant of
// the pages without a scope covers every type, an ask of them without one only such a grant; a grant of the network
// without one, which only the configuration makes, every host).
func covers(granted, asked plugin.Right) bool {
	if granted.Name != asked.Name {
		return false
	}
	if granted.Name == plugin.RightNetwork && len(granted.Scope) == 0 {
		return true
	}
	if (granted.Name == plugin.RightPages || granted.Name == plugin.RightChecks) &&
		(len(granted.Scope) == 0 || len(asked.Scope) == 0) {
		return len(granted.Scope) == 0
	}
	for _, scope := range asked.Scope {
		if !slices.Contains(granted.Scope, scope) {
			return false
		}
	}
	return true
}

// granted is the right of that name among rights, false where there is none.
func granted(rights []plugin.Right, name string) (plugin.Right, bool) {
	i := slices.IndexFunc(rights, func(right plugin.Right) bool { return right.Name == name })
	if i < 0 {
		return plugin.Right{}, false
	}
	return rights[i], true
}

// restrict is the part of the manifest told that the rights cover: what the rest of the server sees of the plugin.
func restrict(told *plugin.Manifest, rights []plugin.Right) *plugin.Manifest {
	shown := *told
	has := func(name string) bool { _, ok := granted(rights, name); return ok }
	shown.Events = nil
	for _, sub := range told.Events {
		switch {
		case sub.Type == plugin.EventReleaseLive && has(plugin.RightRelease),
			sub.Type == plugin.EventFormEntry && has(plugin.RightForms),
			plugin.IsCommentEvent(sub.Type) && has(plugin.RightComments),
			plugin.IsPageEvent(sub.Type) && told.Channel != nil && has(plugin.RightChannel):
			shown.Events = append(shown.Events, sub)
		case plugin.IsPageEvent(sub.Type) && told.Channel == nil:
			pages, ok := granted(rights, plugin.RightPages)
			if types, some := within(sub.PageTypes, pages.Scope); ok && some {
				sub.PageTypes = types
				shown.Events = append(shown.Events, sub)
			}
		}
	}
	actions, _ := granted(rights, plugin.RightActions)
	shown.Actions = nil
	for _, action := range told.Actions {
		role := action.Role
		if role == "" {
			role = plugin.RolePublisher
		}
		if slices.Contains(actions.Scope, role) {
			shown.Actions = append(shown.Actions, action)
		}
	}
	views, _ := granted(rights, plugin.RightViews)
	shown.Views = nil
	for _, view := range told.Views {
		role := view.Role
		if role == "" {
			role = plugin.RoleEditor
		}
		if slices.Contains(views.Scope, role) {
			shown.Views = append(shown.Views, view)
		}
	}
	shown.Channel = nil
	if channel, ok := granted(rights, plugin.RightChannel); ok && told.Channel != nil {
		kept := *told.Channel
		kept.Feed = kept.Feed && slices.Contains(channel.Scope, plugin.ScopeFeed)
		if !slices.Contains(channel.Scope, plugin.ScopeAvailability) {
			kept.Availability = ""
		}
		shown.Channel = &kept
	}
	shown.Functions = nil
	for _, fn := range told.Functions {
		// the function that tells the availability of the channel comes with the channel, the others with their right
		if told.Channel != nil && fn.Name == told.Channel.Availability {
			if shown.Channel != nil && shown.Channel.Availability != "" {
				shown.Functions = append(shown.Functions, fn)
			}
		} else if has(plugin.RightFunctions) {
			shown.Functions = append(shown.Functions, fn)
		}
	}
	if !has(plugin.RightRoutes) {
		shown.Routes = nil
	}
	shown.Checks = nil
	if checks, ok := granted(rights, plugin.RightChecks); ok {
		for _, check := range told.Checks {
			if types, some := within(check.PageTypes, checks.Scope); some {
				check.PageTypes = types
				shown.Checks = append(shown.Checks, check)
			}
		}
	}
	if !has(plugin.RightSchedules) {
		shown.Schedules = nil
	}
	if !has(plugin.RightStore) {
		shown.Store = nil
	}
	shown.Network = nil
	if network, ok := granted(rights, plugin.RightNetwork); ok {
		for _, host := range told.Network {
			if len(network.Scope) == 0 || slices.Contains(network.Scope, host) {
				shown.Network = append(shown.Network, host)
			}
		}
	}
	return &shown
}

// within are the types of pages a subscription asks for (none: every type) as far as the grant covers them (none:
// every type); false where it covers none of them.
func within(asked, grant []string) ([]string, bool) {
	switch {
	case len(grant) == 0:
		return asked, true
	case len(asked) == 0:
		return slices.Clone(grant), true
	}
	var types []string
	for _, pageType := range asked {
		if slices.Contains(grant, pageType) {
			types = append(types, pageType)
		}
	}
	return types, len(types) > 0
}

// RightState is a right of a plugin as the editorial UI shows it to the administrators.
type RightState struct {
	Name string `json:"name"`
	// Asked is the scope the plugin asks for it with now; nil where it does not ask for it.
	Asked *plugin.Right `json:"asked,omitempty"`
	// Granted is what it has of it; nil for nothing. Configured: the configuration of the server grants it.
	Granted    *Grant `json:"granted,omitempty"`
	Configured bool   `json:"configured,omitempty"`
	// Covered: what it has covers what it asks for.
	Covered bool `json:"covered"`
}

// RightStates are the rights the plugin asks for or has, in the order of plugin.RightNames.
func (p *Plugin) RightStates() []RightState {
	p.mu.Lock()
	defer p.mu.Unlock()
	var asked []plugin.Right
	if p.told != nil {
		asked = p.told.Rights()
	}
	var states []RightState
	for _, name := range plugin.RightNames {
		state := RightState{Name: name, Configured: slices.Contains(p.configured, name)}
		if right, ok := granted(asked, name); ok {
			state.Asked = &right
		}
		stored := p.stored()
		if state.Configured {
			state.Granted = &Grant{Right: fullRight(name)}
		} else if i := slices.IndexFunc(stored, func(g Grant) bool { return g.Name == name }); i >= 0 {
			grant := stored[i]
			state.Granted = &grant
		}
		if state.Asked == nil && state.Granted == nil {
			continue
		}
		state.Covered = state.Asked == nil || (state.Granted != nil && covers(state.Granted.Right, *state.Asked))
		states = append(states, state)
	}
	return states
}

// Missing are the names of the rights the plugin asks for that it does not have as it asks for them.
func (p *Plugin) Missing() []string {
	var missing []string
	for _, state := range p.RightStates() {
		if !state.Covered {
			missing = append(missing, state.Name)
		}
	}
	return missing
}

// stored are the grants of the administrators that hold for the plugin as it told what it is: none for another
// plugin than the one they were granted to. The caller holds p.mu.
func (p *Plugin) stored() []Grant {
	if p.told == nil || p.granted.ID != p.told.ID {
		return nil
	}
	return p.granted.Rights
}

// rights are the rights the plugin has: those the configuration grants, and those the administrators granted it. The
// caller holds p.mu.
func (p *Plugin) rights() []plugin.Right {
	var rights []plugin.Right
	for _, name := range p.configured {
		rights = append(rights, fullRight(name))
	}
	for _, grant := range p.stored() {
		if !slices.Contains(p.configured, grant.Name) {
			rights = append(rights, grant.Right)
		}
	}
	return rights
}

// update makes what the server sees of the plugin anew from what it told and its rights, and logs what it asks for
// beyond them where that changed. The caller holds p.mu.
func (p *Plugin) update() {
	if p.told == nil {
		p.manifest = nil
		return
	}
	rights := p.rights()
	p.manifest = restrict(p.told, rights)
	var missing []string
	for _, asked := range p.told.Rights() {
		if right, ok := granted(rights, asked.Name); !ok || !covers(right, asked) {
			missing = append(missing, asked.Name)
		}
	}
	if key := strings.Join(missing, ","); key != p.missing {
		p.missing = key
		if len(missing) > 0 {
			p.log.Warn("the plugin asks for rights it was not granted; an administrator grants them under Plugins",
				"plugin", p.Name, "rights", missing)
		}
	}
}

// setGrants takes the grants kept for the plugin.
func (p *Plugin) setGrants(kept grants) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.granted = kept
	p.update()
}

// LoadRights reads what the administrators granted the plugins (see RightsKey). Call it before Run, which reads them
// anew every rightsInterval.
func (h *Host) LoadRights(ctx context.Context) error {
	if h.Rights == nil {
		return nil
	}
	kept, version, err := h.readRights(ctx)
	if err != nil {
		return err
	}
	h.rightsMu.Lock()
	defer h.rightsMu.Unlock()
	if version != "" && version == h.rightsVersion {
		return nil
	}
	h.rightsVersion = version
	for _, plug := range h.Plugins() {
		plug.setGrants(kept[plug.Name])
	}
	return nil
}

// readRights reads the grants, by the names of the plugins, and their version ("" for none).
func (h *Host) readRights(ctx context.Context) (map[string]grants, string, error) {
	object, err := h.Rights.Get(ctx, RightsKey)
	if errors.Is(err, objectstore.ErrNotFound) {
		return map[string]grants{}, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("the rights of the plugins: %w", err)
	}
	kept := map[string]grants{}
	if err := json.Unmarshal(object.Data, &kept); err != nil {
		return nil, "", fmt.Errorf("the rights of the plugins: %w", err)
	}
	return kept, object.Version, nil
}

// watchRights reads the grants anew every rightsInterval, until ctx ends.
func (h *Host) watchRights(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(rightsInterval):
		}
		if err := h.LoadRights(ctx); err != nil && ctx.Err() == nil {
			h.log.WarnContext(ctx, "the rights of the plugins could not be read; those read before hold", "err", err)
		}
	}
}

// Grant grants the plugin the right of that name as it asks for it now, by who, and returns the grant: ErrNotReady
// before it told its manifest, ErrNotAsked for a right it does not ask for.
func (h *Host) Grant(ctx context.Context, plug *Plugin, name, by string) (Grant, error) {
	told, ok := plug.Told()
	if !ok {
		return Grant{}, ErrNotReady
	}
	asked, ok := granted(told.Rights(), name)
	if !ok {
		return Grant{}, ErrNotAsked
	}
	grant := Grant{Right: asked, By: by, At: time.Now().UTC(), Version: told.Version}
	err := h.changeRights(ctx, plug, func(kept *grants) {
		if kept.ID != told.ID {
			*kept = grants{ID: told.ID} // granted to another plugin of that name before
		}
		kept.Rights = slices.DeleteFunc(kept.Rights, func(g Grant) bool { return g.Name == name })
		kept.Rights = append(kept.Rights, grant)
		slices.SortFunc(kept.Rights, func(a, b Grant) int {
			return slices.Index(plugin.RightNames, a.Name) - slices.Index(plugin.RightNames, b.Name)
		})
	})
	return grant, err
}

// Withdraw takes the right of that name away from the plugin: ErrConfigured where the configuration grants it;
// nothing happens where it does not have it.
func (h *Host) Withdraw(ctx context.Context, plug *Plugin, name string) error {
	plug.mu.Lock()
	configured := slices.Contains(plug.configured, name)
	plug.mu.Unlock()
	if configured {
		return ErrConfigured
	}
	return h.changeRights(ctx, plug, func(kept *grants) {
		kept.Rights = slices.DeleteFunc(kept.Rights, func(g Grant) bool { return g.Name == name })
	})
}

// changeRights changes the grants of the plugin as change does, where every server reads them, and takes them at once.
func (h *Host) changeRights(ctx context.Context, plug *Plugin, change func(*grants)) error {
	h.rightsMu.Lock()
	defer h.rightsMu.Unlock()
	if h.Rights == nil { // nowhere to keep them (a test): this server alone has them
		plug.mu.Lock()
		kept := plug.granted
		plug.mu.Unlock()
		kept.Rights = slices.Clone(kept.Rights)
		change(&kept)
		plug.setGrants(kept)
		return nil
	}
	unlock, err := h.Rights.Lock(ctx, RightsKey)
	if err != nil {
		return fmt.Errorf("the rights of the plugins: %w", err)
	}
	defer unlock()
	all, _, err := h.readRights(ctx)
	if err != nil {
		return err
	}
	kept := all[plug.Name]
	kept.Rights = slices.Clone(kept.Rights)
	change(&kept)
	if len(kept.Rights) == 0 {
		delete(all, plug.Name)
	} else {
		all[plug.Name] = kept
	}
	data, err := json.MarshalIndent(all, "", "  ") // by the names of the plugins
	if err != nil {
		return err
	}
	if err := h.Rights.Put(ctx, RightsKey, data); err != nil {
		return fmt.Errorf("the rights of the plugins: %w", err)
	}
	h.rightsVersion = "" // read anew next time, whatever version the store gives it
	plug.setGrants(kept)
	return nil
}
