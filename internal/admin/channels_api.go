package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/plugins"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/task"
	"github.com/camus-cms/camus/plugin"
)

// Channels (see plugin.Channel and plugins/channels.go): the plugins that are channels a site uses, for the editor of a
// page or of a folder, with what the folders above choose and what the plugin noted on the page; and the overview of
// the pages sent to them in the live release, with how far each got there. What the editors choose they save as the
// metadata of the page or the folder ("channels"); it counts once it is published. A note that asks the editors to do
// something (plugin.Hint: a form to fill in by hand, a refusal, a failure) is a hint of the kind "channel" while it
// stands, and a task for whoever published, made when the plugin notes it (see ChannelNote).
//
//	GET    /_camus/api/sites/{site}/channels?path=   the channels for a page or a folder (its resource path)
//	GET    /_camus/api/sites/{site}/channels/overview   the pages sent to the channels, and those noted on
//	DELETE /_camus/api/sites/{site}/channels/{plugin}/notes?address=   drop the note of a channel (publishers)
//	POST   /_camus/api/sites/{site}/channels/{plugin}/resend   send the channel every page sent to it once more, so
//	       that it notes them anew (publishers; 202, see plugins.Follower.Resend)
//	PUT    /_camus/api/sites/{site}/channels/{plugin}/sheet?path=  {"entry", "value", "text"}   keep a revised text to
//	       enter for an entry of the sheet of the note on the page (its resource path; see reviseSheet) → {"note"}
func (a *API) registerChannels(mux *http.ServeMux) {
	mux.HandleFunc("GET /_camus/api/sites/{site}/channels", a.need(RoleEditor, a.channelsFor))
	mux.HandleFunc("GET /_camus/api/sites/{site}/channels/overview", a.need(RoleEditor, a.channelsOverview))
	mux.HandleFunc("DELETE /_camus/api/sites/{site}/channels/{plugin}/notes", a.need(RoleEditor, a.forgetChannelNote))
	mux.HandleFunc("POST /_camus/api/sites/{site}/channels/{plugin}/resend", a.need(RoleEditor, a.resendChannel))
	mux.HandleFunc("PUT /_camus/api/sites/{site}/channels/{plugin}/sheet", a.need(RoleEditor, a.reviseSheet))
}

// channelPlugin is a plugin the site uses that is a channel, with its manifest.
type channelPlugin struct {
	plug     *plugins.Plugin
	manifest *plugin.Manifest
}

// channelsOf are the plugins the site uses that are channels and told their manifest, by name.
func (a *API) channelsOf(contentSite *site.Site) []channelPlugin {
	var out []channelPlugin
	if a.Plugins == nil || contentSite == nil || contentSite.IsLibrary() {
		return out
	}
	for _, plug := range a.Plugins.Plugins() {
		manifest, ready := plug.Manifest()
		if _, uses := contentSite.UsesPlugin(plug.Name); ready && uses && manifest.Channel != nil {
			out = append(out, channelPlugin{plug: plug, manifest: manifest})
		}
	}
	return out
}

// channelNames are the names of the plugins the site uses that are channels (see channelsOf).
func (a *API) channelNames(contentSite *site.Site) []string {
	out := []string{}
	for _, channel := range a.channelsOf(contentSite) {
		out = append(out, channel.plug.Name)
	}
	return out
}

// channelView is a channel as the editor of a page or a folder offers it.
type channelView struct {
	Name         string                       `json:"name"`
	Title        string                       `json:"title"`
	Description  string                       `json:"description,omitempty"`
	Translations map[string]map[string]string `json:"translations,omitempty"`
	Fields       []plugin.Field               `json:"fields"`
	// PageTypes: the types of the pages it takes, nil for every type; Takes: the page is of one of them (a folder:
	// always, it sends those of its pages that are).
	PageTypes []string `json:"page_types,omitempty"`
	Takes     bool     `json:"takes"`
	// Inherited: what the folders above choose for it.
	Inherited plugins.Inherited `json:"inherited"`
	// Note: what the plugin noted on the page (a page only).
	Note *plugin.Note `json:"note,omitempty"`
	// Feed: where the live servers serve what is sent to it, for a channel the target fetches (plugin.Channel.Feed).
	Feed *channelFeed `json:"feed,omitempty"`
}

// channelFeed is where the live servers serve the pages sent to a channel (see plugin.Channel.Feed): its addresses,
// whole where the site has a public address, and whether the live servers run the plugin (live: true), without which
// they serve nothing.
type channelFeed struct {
	ICS    string `json:"ics"`
	JSONLD string `json:"jsonld"`
	Live   bool   `json:"live"`
}

// feedOf is the feed of a channel of the site, nil for a channel without one.
func feedOf(contentSite *site.Site, channel channelPlugin) *channelFeed {
	if !channel.manifest.Channel.Feed {
		return nil
	}
	at := strings.TrimRight(contentSite.BaseURL, "/") + contentSite.FunctionPath(plugins.FeedFunction+channel.plug.Name)
	return &channelFeed{ICS: at + ".ics", JSONLD: at + ".jsonld", Live: channel.plug.Live}
}

// forgetChannelNote drops what the channel ({plugin}) noted on the page at ?address= of the site: a publisher of the
// site settles so what a channel asks for a page that is gone, which the plugin hears of no more.
func (a *API) forgetChannelNote(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	if !contentSite.Publishes(who) {
		writeErr(w, http.StatusForbidden, errors.New("only who publishes the site drops what a channel noted"))
		return
	}
	var channel *channelPlugin
	for _, c := range a.channelsOf(contentSite) {
		if c.plug.Name == r.PathValue("plugin") {
			channel = &c
			break
		}
	}
	address := r.URL.Query().Get("address")
	if channel == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("the site %s has no channel %s", contentSite.Name,
			r.PathValue("plugin")))
		return
	}
	note, err := channel.plug.NoteOn(r.Context(), contentSite.Name, address)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if note == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("the channel noted nothing on %s", address))
		return
	}
	if found, err := a.pageAt(r.Context(), contentSite, address); err != nil {
		a.fail(w, r, err)
		return
	} else if found != "" && !a.admits(who, found) {
		writeErr(w, http.StatusNotFound, fmt.Errorf("the channel noted nothing on %s", address))
		return
	}
	channel.plug.ForgetNote(r.Context(), contentSite.Name, address, who.User)
	w.WriteHeader(http.StatusNoContent)
}

// resendChannel sends the channel every page of the site sent to it in the live release once more, as changed: it
// notes them anew, as its program or its profile does now (the buttons that fit, the fields of its sheet), which it
// does otherwise only for a page that changes. It goes with the next look at the live release.
func (a *API) resendChannel(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	if !contentSite.Publishes(who) {
		writeErr(w, http.StatusForbidden, errors.New("only who publishes the site sends its pages again"))
		return
	}
	if !slices.ContainsFunc(a.channelsOf(contentSite), func(c channelPlugin) bool {
		return c.plug.Name == r.PathValue("plugin")
	}) {
		writeErr(w, http.StatusNotFound, fmt.Errorf("the site %s has no channel %s", contentSite.Name,
			r.PathValue("plugin")))
		return
	}
	if a.ResendChannel == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("the plugins hear of no release on this server"))
		return
	}
	a.ResendChannel(r.PathValue("plugin"), contentSite.Name, who.User)
	w.WriteHeader(http.StatusAccepted)
}

type reviseSheetRequest struct {
	Entry int    `json:"entry"` // the index of the entry of the sheet
	Value string `json:"value"` // the value of the entry the text was written for
	Text  string `json:"text"`  // "": back to the text of Camus or the plugin
}

// reviseSheet keeps the text an editor revised for an entry of the sheet the channel ({plugin}) noted on the page at
// ?path= of the site (its resource path; see plugins.Plugin.Revise): what to enter there from then on, as long as the
// entry keeps its value. An editor who may see the page does it; nothing of the page changes.
func (a *API) reviseSheet(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	var in reviseSheetRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("invalid request"))
		return
	}
	resourcePath, err := resource.Clean(r.URL.Query().Get("path"))
	if err != nil || !model.IsModelFile(resourcePath) || a.sites().ForResource(resourcePath) != contentSite ||
		!a.admits(who, resourcePath) {
		writeErr(w, http.StatusBadRequest, errors.New("path must name a page of the site"))
		return
	}
	address, _ := contentSite.PublicPath(resourcePath)
	var channel *channelPlugin
	for _, c := range a.channelsOf(contentSite) {
		if c.plug.Name == r.PathValue("plugin") {
			channel = &c
			break
		}
	}
	if channel == nil || address == "" {
		writeErr(w, http.StatusNotFound, fmt.Errorf("the site %s has no channel %s", contentSite.Name,
			r.PathValue("plugin")))
		return
	}
	note, err := channel.plug.Revise(r.Context(), contentSite.Name, address, in.Entry, in.Value, in.Text, who.User)
	switch {
	case errors.Is(err, plugins.ErrSheetChanged):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "conflict": "changed"})
	case errors.Is(err, plugins.ErrNoteTooLarge):
		writeErr(w, http.StatusRequestEntityTooLarge, err)
	case err != nil:
		a.fail(w, r, err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"note": note})
	}
}

// channelsFor are the channels for the page or the folder at ?path= (a resource path of the site): each with what the
// folders above it choose and, for a page, what the plugin noted on it.
func (a *API) channelsFor(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	ctx := r.Context()
	resourcePath, err := resource.Clean(r.URL.Query().Get("path"))
	if err != nil || a.sites().ForResource(resourcePath) != contentSite || !a.admits(who, resourcePath) {
		writeErr(w, http.StatusBadRequest, errors.New("path must name a page or a folder of the site"))
		return
	}
	isPage := model.IsModelFile(resourcePath)
	pageType, address := "", ""
	if isPage {
		loaded, err := a.Guarded.Get(ctx, resourcePath)
		if errors.Is(err, resource.ErrNotFound) {
			writeErr(w, http.StatusNotFound, errors.New("there is no page "+resourcePath))
			return
		}
		if err != nil {
			a.fail(w, r, err)
			return
		}
		if pageModel, err := model.Parse(resourcePath, loaded.Data); err == nil {
			pageType = pageModel.Type
		}
		address, _ = contentSite.PublicPath(resourcePath)
	}
	levels, err := plugins.FolderChannels(ctx, a.Guarded, contentSite, resourcePath)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	dirs := plugins.FolderDirs(contentSite, resourcePath)
	views := []channelView{}
	for _, channel := range a.channelsOf(contentSite) {
		m := channel.manifest
		view := channelView{
			Name: channel.plug.Name, Title: m.Title, Description: m.Description, Translations: m.Translations,
			Fields: append([]plugin.Field{}, m.Channel.Fields...), PageTypes: plugins.ChannelPageTypes(m),
			Takes:     !isPage || plugins.ChannelTakes(m, pageType),
			Inherited: plugins.InheritedChannel(levels, dirs, channel.plug.Name), Feed: feedOf(contentSite, channel),
		}
		if isPage && address != "" {
			if view.Note, err = channel.plug.NoteOn(ctx, contentSite.Name, address); err != nil {
				a.fail(w, r, err)
				return
			}
		}
		views = append(views, view)
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": views, "folder": !isPage})
}

// channelRow is a page in the overview of the channels.
type channelRow struct {
	// Path: its resource path in the working tree, "" where it is not there any more.
	Path    string `json:"path"`
	Address string `json:"address"`
	Title   string `json:"title"`
	Type    string `json:"type,omitempty"`
	// Channels: for each channel it is sent to in the live release, or that noted something on it.
	Channels map[string]channelCell `json:"channels"`
}

// channelCell is a page and a channel in the overview: whether it is sent there in the live release (with the values
// of the fields), whether it is an event that is over (which goes to no channel), and what the plugin noted on it.
type channelCell struct {
	Sent   bool              `json:"sent"`
	Over   bool              `json:"over,omitempty"`
	Fields map[string]string `json:"fields,omitempty"`
	Note   *plugin.Note      `json:"note,omitempty"`
}

// channelsOverview are the channels of the site and its pages that are sent to them in the live release, or that
// they noted something on: a page sent to a channel that does not take its type counts for none. An event that is
// over is left out, unless a note on it still asks for something (to settle it, or drop it).
func (a *API) channelsOverview(w http.ResponseWriter, r *http.Request, who *authz.Principal) {
	contentSite := a.siteOf(w, r)
	if contentSite == nil {
		return
	}
	ctx := r.Context()
	channels := a.channelsOf(contentSite)
	views := []channelView{}
	rows := map[string]*channelRow{} // by address
	if len(channels) > 0 {
		live, err := a.Publisher.ActiveDriver(ctx)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		sent, err := a.Plugins.SentPages(ctx, live, contentSite)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		for _, channel := range channels {
			manifest, name := channel.manifest, channel.plug.Name
			views = append(views, channelView{
				Name: name, Title: manifest.Title, Description: manifest.Description,
				Translations: manifest.Translations, Fields: append([]plugin.Field{}, manifest.Channel.Fields...),
				PageTypes: plugins.ChannelPageTypes(manifest), Takes: true, Feed: feedOf(contentSite, channel),
			})
			for address, page := range sent {
				fields, ok := page.Channels[name]
				if !ok || page.Over || !plugins.ChannelTakes(manifest, page.Type) {
					continue
				}
				row := rows[address]
				if row == nil {
					row = &channelRow{
						Path: page.ResourcePath, Address: address, Title: page.Title, Type: page.Type,
						Channels: map[string]channelCell{},
					}
					rows[address] = row
				}
				row.Channels[name] = channelCell{Sent: true, Fields: maps.Clone(fields)}
			}
			notes, err := channel.plug.NotesOf(ctx, contentSite.Name)
			if err != nil {
				a.fail(w, r, err)
				return
			}
			for address, note := range notes {
				over := sent[address].Over
				if over && !plugin.Hint(note.State) {
					continue // it went there, or is on its way: nothing more to do for an event that is over
				}
				row := rows[address]
				if row == nil {
					row = &channelRow{Address: address, Channels: map[string]channelCell{}}
					if page, ok := sent[address]; ok {
						row.Path, row.Title, row.Type = page.ResourcePath, page.Title, page.Type
					}
					rows[address] = row
				}
				cell := row.Channels[name]
				cell.Note, cell.Over = &note, over
				row.Channels[name] = cell
			}
		}
	}
	out := []channelRow{}
	for _, address := range slices.Sorted(maps.Keys(rows)) {
		row := rows[address]
		if row.Path == "" {
			found, err := a.pageAt(ctx, contentSite, address)
			if err != nil {
				a.fail(w, r, err)
				return
			}
			row.Path = found
			if found != "" && row.Title == "" {
				if loaded, err := a.Guarded.Get(ctx, found); err == nil {
					if pageModel, err := model.Parse(found, loaded.Data); err == nil {
						row.Title, row.Type = pageModel.Title, pageModel.Type
					}
				}
			}
		}
		if row.Path != "" && !a.admits(who, row.Path) {
			continue
		}
		out = append(out, *row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": views, "pages": out})
}

// pageAt is the resource path of the page at the address in the working tree; "" where there is none.
func (a *API) pageAt(ctx context.Context, contentSite *site.Site, address string) (string, error) {
	for _, candidate := range contentSite.Candidates(address) {
		_, err := resource.StatOf(ctx, a.Guarded, candidate)
		if err == nil {
			return candidate, nil
		}
		if !errors.Is(err, resource.ErrNotFound) {
			return "", err
		}
	}
	return "", nil
}

// channelHintInfo is what a hint of the kind channel tells of the note behind it.
type channelHintInfo struct {
	Name         string                       `json:"name"`
	Title        string                       `json:"title"`
	Translations map[string]map[string]string `json:"translations,omitempty"`
	State        string                       `json:"state"`
	Text         string                       `json:"text,omitempty"`
	Link         string                       `json:"link,omitempty"`
}

// channelHints are the hints of the notes of the channels of the site that ask the editors to do something (see
// plugin.Hint), about the pages of the working tree they are on (a note on a page that is gone says nothing).
func (a *API) channelHints(ctx context.Context, contentSite *site.Site) ([]hint, error) {
	out := []hint{}
	for _, channel := range a.channelsOf(contentSite) {
		notes, err := channel.plug.NotesOf(ctx, contentSite.Name)
		if err != nil {
			return nil, err
		}
		for _, address := range slices.Sorted(maps.Keys(notes)) {
			note := notes[address]
			if !plugin.Hint(note.State) {
				continue
			}
			subject, err := a.pageAt(ctx, contentSite, address)
			if err != nil {
				return nil, err
			}
			if subject == "" {
				continue
			}
			out = append(out, hint{
				Kind: hintChannel, Key: channelHintKey(channel.plug.Name), Subject: subject,
				Channel: &channelHintInfo{
					Name: channel.plug.Name, Title: channel.manifest.Title, Translations: channel.manifest.Translations,
					State: note.State, Text: note.Text, Link: note.Link,
				},
			})
		}
	}
	return out, nil
}

// channelHintKey is the key of the hint of a channel ("channel:regiocal").
func channelHintKey(name string) string { return hintChannel + ":" + name }

// ChannelNote hears of a note of a plugin on a page that changed (plugins.Host.OnNote): the audit records it, and a
// note of a channel that asks the editors to do something (see plugin.Hint), in answer to an event, becomes a task
// about the page for whoever made the release live (the publishers where nobody did), unless one is open already. The
// task is done by itself once the note no longer asks for anything (see settleHintTasks).
func (a *API) ChannelNote(ctx context.Context, change plugins.NoteChange) {
	contentSite := a.sites().Site(change.Site)
	if contentSite == nil {
		return
	}
	a.recordNote(ctx, change)
	if change.Event == "" || change.After == nil || !plugin.Hint(change.After.State) || a.Tasks == nil ||
		(change.Before != nil && change.Before.State == change.After.State) {
		return
	}
	var channel *channelPlugin
	for _, c := range a.channelsOf(contentSite) {
		if c.plug.Name == change.Plugin {
			channel = &c
			break
		}
	}
	if channel == nil {
		return
	}
	subject, err := a.pageAt(ctx, contentSite, change.Address)
	if err != nil || subject == "" {
		return
	}
	key := channelHintKey(change.Plugin)
	open, err := a.Tasks.List(ctx, func(t *task.Task) bool {
		return t.Subject == subject && t.Hint == key && t.State != task.StateDone
	})
	if err != nil {
		a.Log.ErrorContext(ctx, "the tasks could not be read", "err", err)
		return
	}
	if len(open) > 0 {
		return
	}
	title := channel.manifest.Title + ": " + a.pageTitle(ctx, subject)
	text := strings.TrimSpace(change.After.Text)
	if change.After.Link != "" {
		text = strings.TrimSpace(text + "\n\n" + change.After.Link)
	}
	taskChange := task.Change{Title: &title, Text: &text, Subject: &subject, Hint: &key}
	if change.By != "" && change.By != byCamus {
		taskChange.Assignee = &change.By
	} else {
		role := RolePublisher
		taskChange.Role = &role
	}
	created, err := a.Tasks.Create(ctx, byCamus, taskChange)
	if err != nil {
		a.Log.ErrorContext(ctx, "the task of a channel could not be made", "plugin", change.Plugin,
			"subject", subject, "err", err)
		return
	}
	a.Log.InfoContext(ctx, "task made of the note of a channel", "task", created.ID, "plugin", change.Plugin,
		"subject", subject, "state", change.After.State)
	a.notifyTask(ctx, byCamus, "", created)
}

// pageTitle is the title of the page at resourcePath, else its name.
func (a *API) pageTitle(ctx context.Context, resourcePath string) string {
	if loaded, err := a.Guarded.Get(ctx, resourcePath); err == nil {
		if pageModel, err := model.Parse(resourcePath, loaded.Data); err == nil && pageModel.Title != "" {
			return pageModel.Title
		}
	}
	return strings.TrimSuffix(path.Base(resourcePath), path.Ext(resourcePath))
}

// recordNote records a note of a plugin that changed in the audit (see audit.ActionPluginNote).
func (a *API) recordNote(ctx context.Context, change plugins.NoteChange) {
	event := audit.Event{
		Action: audit.ActionPluginNote, Actor: audit.Server(), Result: audit.ResultOK,
		Target:  map[string]string{"site": change.Site, "page": change.Address, "plugin": change.Plugin},
		Details: map[string]any{},
	}
	if change.User != "" { // in answer to an action: who started it, as the request names them
		event.Actor = audit.Actor{}
		event.Details["action"] = true
	}
	if change.Event != "" {
		event.Details["event"] = change.Event
	}
	if change.By != "" {
		event.Details["by"] = change.By
	}
	if change.Before != nil && change.Before.State != "" {
		event.Details["before"] = change.Before.State
	}
	switch {
	case change.After == nil:
		event.Details["forgotten"] = true
	case change.After.State != "":
		event.Details["state"] = change.After.State
	}
	if change.After != nil && change.After.Link != "" {
		event.Details["link"] = change.After.Link
	}
	if change.Revised != "" {
		event.Details["revised"] = change.Revised
	}
	if err := audit.Record(ctx, a.Audit, event); err != nil {
		a.Log.ErrorContext(ctx, "the audit could not record the note of a plugin", "plugin", change.Plugin,
			"site", change.Site, "page", change.Address, "err", err)
	}
}
