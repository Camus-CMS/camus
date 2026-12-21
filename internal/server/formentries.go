package server

import (
	"context"
	"log/slog"
	"slices"

	"github.com/camus-cms/camus/internal/plugins"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/visitor"
	"github.com/camus-cms/camus/plugin"
)

// handFormEntries hands the entries of the forms that go to the plugins, which the live servers kept in the store of
// the visitors (see visitor.FormEvent), to the plugins that hear of them (plugin.EventFormEntry), on the sites that
// use such a plugin: an entry is taken away once their queues have it, or where none of them hears of it after all; it
// stays while a plugin of its site has not told its manifest yet, a day at most.
func handFormEntries(
	ctx context.Context, sites []*site.Site, visitors *visitor.Service, host *plugins.Host, source string,
	log *slog.Logger,
) {
	for _, contentSite := range sites {
		if !slices.ContainsFunc(host.Plugins(), func(plug *plugins.Plugin) bool {
			_, uses := contentSite.UsesPlugin(plug.Name)
			_, known := plug.Manifest()
			return uses && (!known || plug.Wants(plugin.EventFormEntry))
		}) {
			continue // nothing to look for: its store is not read
		}
		events, err := visitors.FormEvents(ctx, contentSite)
		if err != nil {
			log.WarnContext(ctx, "forms: the entries for the plugins could not be read", "site", contentSite.Name,
				"err", err)
			continue
		}
		for _, event := range events {
			told, unsure, err := host.TellFormEntry(ctx, contentSite, source, pluginEntry(event))
			if err != nil {
				log.ErrorContext(ctx, "forms: an entry could not be handed to the plugins", "site", contentSite.Name,
					"err", err)
				continue
			}
			if unsure {
				continue
			}
			if err := visitors.DeleteFormEvent(ctx, contentSite, event.Entry.ID); err != nil {
				log.WarnContext(ctx, "forms: an entry handed to the plugins stays", "site", contentSite.Name,
					"err", err)
			}
			if told > 0 {
				log.InfoContext(ctx, "forms: an entry for the plugins", "site", contentSite.Name,
					"page", event.Entry.Page, "plugins", told)
			}
		}
	}
}

// pluginEntry is an entry of a form as the plugins get it.
func pluginEntry(event visitor.FormEvent) plugin.FormEntry {
	entry := event.Entry
	out := plugin.FormEntry{
		URL: entry.Page, Link: event.Link, Title: event.Title, Language: entry.Lang, ID: entry.ID, At: entry.At,
		Confirmed: entry.Confirmed, Fields: make([]plugin.FormValue, len(entry.Fields)),
	}
	for i, value := range entry.Fields {
		out.Fields[i] = plugin.FormValue{Label: value.Label, Value: value.Value}
	}
	return out
}
