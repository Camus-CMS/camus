package plugins

import (
	"context"
	"encoding/json"
	"time"

	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The entries of forms, for the plugins that hear of them (plugin.EventFormEntry): the live servers take the forms,
// and keep the entries of a form page whose entries go to the plugins where the editorial server finds them (see
// visitor.FormEvent); the editorial server hands each to the queue of every plugin the site uses that asks for them.

// TellFormEntry gives the event of the entry to every plugin that contentSite uses and that hears of the entries of
// forms (source: the source of the events, "" for "camus"); told is how many got it. Unsure is true where the site uses
// a plugin whose manifest is not known yet, which may hear of them: the entry is to be told again later.
func (h *Host) TellFormEntry(
	ctx context.Context, contentSite *site.Site, source string, entry plugin.FormEntry,
) (told int, unsure bool, err error) {
	if source == "" {
		source = "camus"
	}
	at := entry.At
	if entry.Confirmed.After(at) {
		at = entry.Confirmed
	}
	for _, plug := range h.Plugins() {
		settings, uses := contentSite.UsesPlugin(plug.Name)
		if !uses {
			continue
		}
		if _, known := plug.Manifest(); !known {
			unsure = true
			continue
		}
		if !plug.Wants(plugin.EventFormEntry) {
			continue
		}
		entry.Site = SiteOf(contentSite, settings)
		raw, err := json.Marshal(entry)
		if err != nil {
			return told, unsure, err
		}
		plug.Add(ctx, plugin.Event{
			// the same however often it is told, so that a plugin that gets it twice can tell
			SpecVersion: "1.0", ID: "form:" + contentSite.Name + ":" + entry.ID, Source: source,
			Type: plugin.EventFormEntry, Subject: contentSite.Name + ":" + entry.URL, Time: at.UTC(),
			DataContentType: "application/json", Data: raw,
		}, time.Time{})
		told++
	}
	return told, unsure, nil
}
