package plugins

import (
	"context"
	"errors"
	"fmt"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/plugin"
)

// AIProvider is the plugin the configuration names as the provider of the AI service (ai.plugin), as package ai sees
// it: what it says of itself comes from its manifest (plugin.AIProvider), and the requests go to it. Only that plugin
// gets them: naming it there is what lets it read what the editors have the service work on, and no administrator
// grants it in the editorial UI.
type AIProvider struct{ plug *Plugin }

// AI makes the plugin of that name the provider of the AI service, and returns it. Call it before Run.
func (h *Host) AI(name string) (*AIProvider, error) {
	plug := h.Plugin(name)
	if plug == nil {
		return nil, fmt.Errorf("there is no plugin %q (see plugins)", name)
	}
	plug.mu.Lock()
	plug.ai = true
	plug.mu.Unlock()
	return &AIProvider{plug: plug}, nil
}

// AI says whether the plugin is the provider of the AI service (see Host.AI).
func (p *Plugin) AI() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ai
}

// Info is what the plugin says of itself as the provider: its ID, its model, and whether it sees images; Info{} while
// it has not told its manifest, or one that makes it no provider.
func (a *AIProvider) Info() ai.Info {
	manifest, ok := a.plug.Manifest()
	if !ok || manifest.AI == nil {
		return ai.Info{}
	}
	return ai.Info{Name: manifest.ID, Model: manifest.AI.Model, Vision: manifest.AI.Vision}
}

// errNoProvider is a plugin whose manifest makes it no provider of the AI service.
var errNoProvider = errors.New("its manifest makes it no provider of the AI service (it names no ai)")

// ready says why the plugin cannot answer a request now, nil where it can.
func (a *AIProvider) ready() error {
	manifest, ok := a.plug.Manifest()
	switch {
	case !ok:
		why := a.plug.Status().Error
		if why == "" {
			why = "it is still starting"
		}
		return fmt.Errorf("the plugin %s has not told what it is: %s", a.plug.Name, why)
	case manifest.AI == nil:
		return fmt.Errorf("the plugin %s: %w", a.plug.Name, errNoProvider)
	}
	return nil
}

// Complete hands the request to the plugin.
func (a *AIProvider) Complete(ctx context.Context, req plugin.AIRequest) (*plugin.AIResponse, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.plug.client.aiComplete(ctx, req)
}

// Stream hands the request to the plugin, the answer coming back piece by piece.
func (a *AIProvider) Stream(
	ctx context.Context, req plugin.AIRequest, emit func(delta string) error,
) (*plugin.AIResponse, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.plug.client.aiStream(ctx, req, emit)
}
