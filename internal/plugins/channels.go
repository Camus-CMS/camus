package plugins

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// Channels (see plugin.Channel): the editors send a page to a plugin that is a channel in the metadata of the page, or
// every page of a folder in the metadata of the folder (<folder>/_meta/_folder.yaml), under "channels":
//
//	channels:
//	  regiocal: {category: Concert}   # sent, with the values of the fields of the channel
//	  tickets: true                   # sent, with no values of its own
//	  newsletter: false               # not sent, whatever a folder above says
//
// A page takes the choice of the nearest folder above it that makes one, and the values of the fields of all of them,
// the nearer ones first, then its own. Each language has its own, since its pages lie in a folder of their own. What
// is chosen counts once it is published: the plugin hears of the pages its channel is sent in the release that is
// live.

// ChannelsField is the key of the metadata of a page or a folder that holds the channels it is sent to.
const ChannelsField = "channels"

// chooseChannels are the channels the levels choose, from the folder nearest the root to the page itself, each with the
// values of its fields: an object sends the page and gives values, true sends it, false does not; a value of a field
// that is empty (null) takes back the one of a level above.
func chooseChannels(levels ...map[string]any) map[string]map[string]string {
	var out map[string]map[string]string
	for _, level := range levels {
		for _, name := range slices.Sorted(maps.Keys(level)) {
			switch value := level[name].(type) {
			case bool:
				if !value {
					delete(out, name)
					continue
				}
				if out == nil {
					out = map[string]map[string]string{}
				}
				if _, sent := out[name]; !sent {
					out[name] = map[string]string{}
				}
			case map[string]any:
				if out == nil {
					out = map[string]map[string]string{}
				}
				fields := maps.Clone(out[name])
				if fields == nil {
					fields = map[string]string{}
				}
				for field, v := range value {
					if text, ok := channelValue(v); ok {
						fields[field] = text
					} else {
						delete(fields, field)
					}
				}
				out[name] = fields
			}
		}
	}
	return out
}

// channelValue is the value of a field of a channel as a text (a boolean "true" or "false"); false for none.
func channelValue(v any) (string, bool) {
	switch value := v.(type) {
	case nil:
		return "", false
	case string:
		value = strings.TrimSpace(value)
		return value, value != ""
	case bool:
		return strconv.FormatBool(value), true
	case int, int64, uint64, float64:
		return fmt.Sprint(value), true
	}
	return "", false
}

// folderChain are the folders between the root of a site (not itself, whose settings describe it) and the file at
// resourcePath, from the top.
func folderChain(root, resourcePath string) []string {
	var chain []string
	for dir := path.Dir(resourcePath); dir != root && strings.HasPrefix(dir, root+"/"); dir = path.Dir(dir) {
		chain = append(chain, dir)
	}
	slices.Reverse(chain)
	return chain
}

// folderMetaFile is the file of the metadata of a folder.
func folderMetaFile(dir string) string { return model.FolderMetaFileOf(dir) }

// readFolderChannels reads the channels the metadata of a folder choose; nil for none.
func readFolderChannels(ctx context.Context, src resource.Driver, dir string) (map[string]any, error) {
	loaded, err := src.Get(ctx, folderMetaFile(dir))
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return channelsIn(loaded.Data), nil
}

// channelsIn are the channels metadata in YAML choose; nil for none, and for metadata that cannot be read.
func channelsIn(data []byte) map[string]any {
	var meta map[string]any
	if yaml.Unmarshal(data, &meta) != nil {
		return nil
	}
	chosen, _ := meta[ChannelsField].(map[string]any)
	return chosen
}

// folderChannels are the channels the metadata of a folder of the release choose, kept by the hash of their file.
func (r *pageReader) folderChannels(
	ctx context.Context, driver *publish.ReleaseDriver, dir string,
) (map[string]any, error) {
	file := folderMetaFile(dir)
	hash, err := driver.Hash(ctx, file)
	if errors.Is(err, resource.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	chosen, ok := r.folders[hash]
	r.mu.Unlock()
	if ok {
		return chosen, nil
	}
	if chosen, err = readFolderChannels(ctx, driver, dir); err != nil {
		return nil, err
	}
	r.mu.Lock()
	if r.folders == nil || len(r.folders) >= maxHeads {
		r.folders = map[string]map[string]any{}
	}
	r.folders[hash] = chosen
	r.mu.Unlock()
	return chosen, nil
}

// ChannelsOf are the channels the page at resourcePath of the site (pageModel, as src holds it) is sent to, each with
// the values of its fields: those of the folders above it in src, then its own (see chooseChannels).
func ChannelsOf(
	ctx context.Context, src resource.Driver, contentSite *site.Site, resourcePath string, pageModel *model.Model,
) (map[string]map[string]string, error) {
	levels, err := FolderChannels(ctx, src, contentSite, resourcePath)
	if err != nil {
		return nil, err
	}
	var own map[string]any
	if pageModel != nil {
		own, _ = pageModel.Meta[ChannelsField].(map[string]any)
	}
	return chooseChannels(append(levels, own)...), nil
}

// FolderChannels are the channels the folders above resourcePath (a page, or a folder: then those above it) choose,
// from the top, one entry each (nil where a folder chooses none).
func FolderChannels(
	ctx context.Context, src resource.Driver, contentSite *site.Site, resourcePath string,
) ([]map[string]any, error) {
	var levels []map[string]any
	for _, dir := range folderChain(contentSite.Root, resourcePath) {
		chosen, err := readFolderChannels(ctx, src, dir)
		if err != nil {
			return nil, err
		}
		levels = append(levels, chosen)
	}
	return levels, nil
}

// Inherited is what the folders above a page or a folder choose for one channel: Sent whether they send it (From the
// nearest folder that chooses, by its resource path; "" where none does), Fields the values they give.
type Inherited struct {
	Sent   bool              `json:"sent"`
	From   string            `json:"from,omitempty"`
	Fields map[string]string `json:"fields,omitempty"`
}

// InheritedChannel is what the folders above resourcePath (from the top, as FolderChannels reads them; their folders in
// dirs) choose for the channel name.
func InheritedChannel(levels []map[string]any, dirs []string, name string) Inherited {
	var out Inherited
	for i, level := range levels {
		value, chosen := level[name]
		if !chosen {
			continue
		}
		if i < len(dirs) {
			out.From = dirs[i]
		}
		fields, sent := chooseChannels(map[string]any{name: value})[name]
		out.Sent = sent
		if !sent {
			out.Fields = nil
			continue
		}
		if out.Fields == nil {
			out.Fields = map[string]string{}
		}
		maps.Copy(out.Fields, fields)
	}
	return out
}

// FolderDirs are the folders FolderChannels reads for resourcePath, from the top.
func FolderDirs(contentSite *site.Site, resourcePath string) []string {
	return folderChain(contentSite.Root, resourcePath)
}

// channelTypes are the types of the pages a channel takes (see plugin.Channel.PageTypes): those it names, else those
// of its subscriptions of the events of pages (types; nil: every type).
func channelTypes(manifest *plugin.Manifest, types pageSet) pageSet {
	if len(manifest.Channel.PageTypes) == 0 {
		return types
	}
	out := pageSet{}
	for _, pageType := range manifest.Channel.PageTypes {
		out[pageType] = true
	}
	return out
}

// ChannelTakes says whether a plugin that is a channel takes pages of the type: the types of its channel, else those of
// its subscriptions of the events of pages, else every type.
func ChannelTakes(manifest *plugin.Manifest, pageType string) bool {
	if manifest == nil || manifest.Channel == nil {
		return false
	}
	return takenTypes(manifest).has(pageType)
}

// ChannelPageTypes are the types of the pages a plugin that is a channel takes (see ChannelTakes), sorted; nil for
// every type.
func ChannelPageTypes(manifest *plugin.Manifest) []string {
	types := takenTypes(manifest)
	if types == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(types))
}

// takenTypes are the types of the pages a channel takes (nil: every type).
func takenTypes(manifest *plugin.Manifest) pageSet {
	_, types, ok := pageSubscriptions(manifest)
	if !ok {
		types = nil
	}
	return channelTypes(manifest, types)
}

// forChannel are the pages a channel is sent at a moment, of the types it takes, each whose values of its fields
// changed counting as changed (their hash says so). An event that is over at the moment is sent to no channel: the
// channel hears nothing of it, neither when a folder sends its pages from now on nor when it ends, as both releases
// are seen at the same moment.
func forChannel(pages map[string]livePage, name string, types pageSet, at time.Time) map[string]livePage {
	out := map[string]livePage{}
	for address, page := range pages {
		fields, sent := page.channels[name]
		if !sent || !types.has(page.pageType) || page.overAt(at) {
			continue
		}
		var values []string
		for _, field := range slices.Sorted(maps.Keys(fields)) {
			values = append(values, field+"="+strconv.Quote(fields[field]))
		}
		page.hash += "|" + strings.Join(values, ",")
		out[address] = page
	}
	return out
}

// SentPage is a page everybody may see in the live release that is sent to channels (see Host.SentPages).
type SentPage struct {
	ResourcePath string
	Address      string
	Type         string
	Title        string
	// Channels are the channels it is sent to, each with the values of its fields (see chooseChannels); a channel
	// that does not take pages of its type (see ChannelTakes) is among them all the same.
	Channels map[string]map[string]string
	// Over: it is an event that is over, which goes to no channel (see forChannel).
	Over bool
}

// SentPages are the pages of the site that everybody may see in the live release (live, nil: none) at this moment and
// that are sent to a channel, by their addresses.
func (h *Host) SentPages(
	ctx context.Context, live resource.Driver, contentSite *site.Site,
) (map[string]SentPage, error) {
	driver, ok := live.(*publish.ReleaseDriver)
	if !ok || driver == nil {
		return map[string]SentPage{}, nil
	}
	pages, err := h.sent.publicPages(ctx, driver, contentSite, nil)
	if err != nil {
		return nil, err
	}
	out := map[string]SentPage{}
	now := time.Now()
	for address, page := range onlineAt(pages, now) {
		if len(page.channels) == 0 {
			continue
		}
		out[address] = SentPage{
			ResourcePath: page.resourcePath, Address: address, Type: page.pageType, Title: page.title,
			Channels: page.channels, Over: page.overAt(now),
		}
	}
	return out, nil
}
