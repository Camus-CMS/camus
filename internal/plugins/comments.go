package plugins

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/plugin"
)

// The comments of the visitors, for the plugins that hear of them (plugin.EventCommentPosted, EventCommentDecided):
// the editorial server tells the plugins a site uses of every new comment of the site, as it tells the people who
// moderate (see admin.TellOfComments), and of every decision about one made there. A plugin may answer the event of a
// new comment with a verdict (plugin.EventReply.Verdict), which Host.OnVerdict takes: a plugin that knows spam refuses
// it, as the AI service does.

// Verdict is what a plugin answered about a new comment (see Host.OnVerdict).
type Verdict struct {
	Plugin  string // the name of the plugin
	Site    string // the name of the site
	Page    string // the address of the page in the site
	Comment string // the ID of the comment
	Verdict string // plugin.VerdictSpam, plugin.VerdictFits
	Why     string // at most plugin.MaxVerdictWhy bytes
}

// TellComment gives an event of a comment (eventType: plugin.EventCommentPosted or EventCommentDecided) to every
// plugin that contentSite uses and that hears of comments (source: the source of the events, "" for "camus"); told is
// how many got it. A plugin whose manifest is not known yet hears of none (see Unknown). The event of a new comment
// has the same ID however often it is told, so that a plugin that gets it twice can tell; each decision is an event
// of its own.
func (h *Host) TellComment(
	ctx context.Context, contentSite *site.Site, source, eventType string, data plugin.CommentEvent,
) (told int, err error) {
	if source == "" {
		source = "camus"
	}
	at := data.Comment.At
	id := "comment:" + contentSite.Name + ":" + data.Comment.ID
	if eventType == plugin.EventCommentDecided {
		at = time.Now().UTC()
		id = "comment-decided:" + contentSite.Name + ":" + data.Comment.ID + ":" + strconv.FormatInt(at.UnixNano(), 36)
	}
	for _, plug := range h.Plugins() {
		settings, uses := contentSite.UsesPlugin(plug.Name)
		if !uses {
			continue
		}
		if !plug.Wants(eventType) {
			continue
		}
		data.Site = SiteOf(contentSite, settings)
		raw, err := json.Marshal(data)
		if err != nil {
			return told, err
		}
		plug.Add(ctx, plugin.Event{
			SpecVersion: "1.0", ID: id, Source: source, Type: eventType, Subject: contentSite.Name + ":" + data.URL,
			Time: at.UTC(), DataContentType: "application/json", Data: raw,
		}, time.Time{})
		told++
	}
	return told, nil
}

// Unknown says whether contentSite uses a plugin that has not told its manifest yet, since the editorial server
// started or the plugin was down: it may hear of what the site tells.
func (h *Host) Unknown(contentSite *site.Site) bool {
	for _, plug := range h.Plugins() {
		if _, uses := contentSite.UsesPlugin(plug.Name); uses {
			if _, known := plug.Manifest(); !known {
				return true
			}
		}
	}
	return false
}

// verdictOf is the verdict of the plugin in its reply to an event of a new comment; false where it gives none, or
// one Camus does not know.
func (p *Plugin) verdictOf(event plugin.Event, reply plugin.EventReply) (Verdict, bool) {
	if event.Type != plugin.EventCommentPosted ||
		(reply.Verdict != plugin.VerdictSpam && reply.Verdict != plugin.VerdictFits) {
		return Verdict{}, false
	}
	var data plugin.CommentEvent
	if err := json.Unmarshal(event.Data, &data); err != nil || data.Comment.ID == "" ||
		data.Comment.Writer == plugin.WriterSite {
		return Verdict{}, false
	}
	why := strings.Join(strings.Fields(cutBytes(reply.Why, plugin.MaxVerdictWhy)), " ")
	return Verdict{
		Plugin: p.Name, Site: data.Site.Name, Page: data.URL, Comment: data.Comment.ID, Verdict: reply.Verdict,
		Why: why,
	}, true
}
