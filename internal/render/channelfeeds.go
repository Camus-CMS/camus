package render

import (
	"cmp"
	"encoding/json"
	"slices"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

// The feeds of the channels (see plugin.Channel.Feed): what the editors send to a channel whose target fetches it, as
// the live servers serve it. The calendar holds the events that are not over, as the calendar of an overview has them;
// the list in JSON-LD every page as schema.org describes it for the channels (see Describe), the events that are over
// left out, each with the values of the fields of the channel for it ("camus:channel"). The events come first, by the
// date that runs or comes next, then the other pages by their addresses.

// ChannelItem is a page sent to a channel, with the values of the fields of the channel for it.
type ChannelItem struct {
	Model   *model.Model
	Channel map[string]string
}

// channelEntry is a page of a feed as visitors see it, with its event where it is one.
type channelEntry struct {
	shown   *model.Model
	event   *Event
	channel map[string]string
}

// channelEntries are the pages of the items as visitors see them, without the events that are over, in the order of a
// feed.
func (e *Env) channelEntries(items []ChannelItem) []channelEntry {
	var out []channelEntry
	for _, item := range items {
		shown := e.SetPage(item.Model)
		entry := channelEntry{shown: shown, channel: item.Channel}
		if shown.Type == "event" {
			event, ok := e.eventOf(shown, "start", "end")
			if !ok || event.State == "past" {
				continue
			}
			entry.event = event
		}
		out = append(out, entry)
	}
	slices.SortStableFunc(out, func(first, second channelEntry) int {
		switch {
		case first.event != nil && second.event != nil:
			return cmp.Or(first.event.Start.Compare(second.event.Start),
				cmp.Compare(first.shown.Path, second.shown.Path))
		case first.event != nil:
			return -1
		case second.event != nil:
			return 1
		}
		return cmp.Compare(first.shown.Path, second.shown.Path)
	})
	return out
}

// ChannelICS is the calendar of the events among the items that are not over, named name (RFC 5545, see buildICS).
func (e *Env) ChannelICS(name string, items []ChannelItem) []byte {
	var events []*Event
	for _, entry := range e.channelEntries(items) {
		if entry.event != nil {
			events = append(events, entry.event)
		}
	}
	return buildICS(e, name, events)
}

// ChannelJSONLD is the list of the items as schema.org describes them, an ItemList named name at address ("" for none):
// each a ListItem with the address of the page, what Describe says of it, and the values of the fields of the channel.
func (e *Env) ChannelJSONLD(name, address string, items []ChannelItem) ([]byte, error) {
	list := []any{}
	for _, entry := range e.channelEntries(items) {
		e.SetPage(entry.shown)
		described := e.Describe(entry.shown)
		if described == nil {
			continue
		}
		delete(described, "@context")
		item := map[string]any{"@type": "ListItem", "position": len(list) + 1, "item": described}
		if link := e.absPath(e.pathOf(entry.shown)); link != "" {
			item["url"] = link
		}
		if len(entry.channel) > 0 {
			item["camus:channel"] = entry.channel
		}
		list = append(list, item)
	}
	doc := map[string]any{
		"@context": "https://schema.org", "@type": "ItemList", "name": name,
		"numberOfItems": len(list), "itemListElement": list,
		"dateModified": e.clock().UTC().Format(time.RFC3339),
	}
	if address != "" {
		doc["url"] = address
	}
	return json.MarshalIndent(doc, "", "  ")
}
