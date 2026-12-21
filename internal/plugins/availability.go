package plugins

import (
	"context"
	"maps"
	"slices"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/render"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// AvailabilityOf (see render.PluginFunctions) are the functions of the plugins that tell how it stands with the
// tickets of the page (see plugin.Channel.Availability): one for each channel the page, as src holds it, is sent to
// whose plugin this server runs, the site uses and that tells it, with the page as its arguments. It calls none of
// them, so that a render for a release knows that the page shows what a plugin answers.
func (h *Host) AvailabilityOf(
	ctx context.Context, src resource.Driver, contentSite *site.Site, pageModel *model.Model,
) []render.AvailabilityCall {
	if pageModel == nil || contentSite == nil {
		return nil
	}
	address, ok := contentSite.PublicPath(pageModel.Path)
	if !ok {
		return nil
	}
	var calls []render.AvailabilityCall
	var channels map[string]map[string]string
	read := false
	for _, name := range slices.Sorted(maps.Keys(contentSite.Plugins)) {
		plug := h.Plugin(name)
		if plug == nil {
			continue
		}
		manifest, ok := plug.Manifest()
		if !ok || manifest.Channel == nil || manifest.Channel.Availability == "" ||
			!ChannelTakes(manifest, pageModel.Type) {
			continue
		}
		if !read {
			var err error
			if channels, err = ChannelsOf(ctx, src, contentSite, pageModel.Path, pageModel); err != nil {
				return nil
			}
			read = true
		}
		values, sent := channels[name]
		if !sent {
			continue
		}
		calls = append(calls, render.AvailabilityCall{
			Plugin: name, Function: manifest.Channel.Availability,
			Args: map[string]any{
				plugin.ArgURL: address, plugin.ArgLink: contentSite.URL(address), plugin.ArgType: pageModel.Type,
				plugin.ArgTitle: pageModel.Title, plugin.ArgChannel: maps.Clone(values),
			},
		})
	}
	return calls
}
