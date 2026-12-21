package admin

import (
	"context"
	"errors"
	"time"

	"github.com/camus-cms/camus/internal/plugins"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/visitor"
	"github.com/camus-cms/camus/plugin"
)

// The comments of the visitors for the plugins (see plugins/comments.go): the editorial server tells the plugins a
// site uses of each new comment as it tells the people who moderate (see tellOfNewComments), of a reply of the
// editorial team when it is written, and of every decision made here, by a person or a plugin. The AI service checks
// a comment before the plugins hear of it (see CheckComments), so that what it decided comes with the new comment.
// What a plugin answers about a new comment comes back through CommentVerdict.

// pluginWait is how long a new comment waits for a plugin of its site that has not told its manifest yet, which may
// hear of it: the e-mail to the people who moderate waits with it, a few minutes after the editorial server started.
const pluginWait = 10 * time.Minute

// tellPlugins tells the plugins the site uses that hear of comments of an event of a comment.
func (a *API) tellPlugins(ctx context.Context, st *site.Site, eventType string, comment visitor.Comment) {
	if a.Plugins == nil || len(st.Plugins) == 0 {
		return
	}
	told, err := a.Plugins.TellComment(ctx, st, "", eventType, commentEvent(st, comment))
	if err != nil {
		a.Log.ErrorContext(ctx, "comments: a comment could not be handed to the plugins", "site", st.Name, "err", err)
		return
	}
	if told > 0 {
		a.Log.InfoContext(ctx, "comments: a comment for the plugins", "site", st.Name, "page", comment.Page,
			"comment", comment.ID, "event", eventType, "plugins", told)
	}
}

// waitsForPlugins says whether a new comment waits for a plugin of its site that has not told its manifest yet,
// pluginWait at most: then the plugins and the people who moderate hear of it in a later round. Else the plugins hear
// of it now, all of them once.
func (a *API) waitsForPlugins(ctx context.Context, st *site.Site, comment visitor.Comment) bool {
	if a.Plugins != nil && len(st.Plugins) > 0 && time.Since(comment.At) < pluginWait && a.Plugins.Unknown(st) {
		return true
	}
	a.tellPlugins(ctx, st, plugin.EventCommentPosted, comment)
	return false
}

// decided tells the plugins the site uses of a decision about a comment.
func (a *API) decided(ctx context.Context, st *site.Site, comment visitor.Comment) {
	if st != nil {
		a.tellPlugins(ctx, st, plugin.EventCommentDecided, comment)
	}
}

// CommentVerdict keeps what a plugin answered about a new comment (plugins.Host.OnVerdict), and tells the plugins
// where it refused the comment.
func (a *API) CommentVerdict(ctx context.Context, verdict plugins.Verdict) {
	st := a.sites().Site(verdict.Site)
	if st == nil || a.Visitors == nil {
		return
	}
	comment, changed, err := a.Visitors.ApplyVerdict(ctx, st, verdict.Page, verdict.Comment, visitor.PluginVerdict{
		Plugin: verdict.Plugin, Verdict: verdict.Verdict, Why: verdict.Why,
	})
	switch {
	case errors.Is(err, visitor.ErrNotFound):
	case err != nil:
		a.Log.WarnContext(ctx, "comments: the verdict of a plugin was not kept", "site", st.Name,
			"plugin", verdict.Plugin, "err", err)
	case changed:
		a.decided(ctx, st, comment)
	}
}

// commentEvent is a comment as the plugins hear of it: without the address and the account of its writer.
func commentEvent(st *site.Site, comment visitor.Comment) plugin.CommentEvent {
	out := plugin.VisitorComment{
		ID: comment.ID, Parent: comment.Parent, Answers: comment.Answers, At: comment.At, Name: comment.Name,
		Text: comment.Text, Writer: plugin.WriterGuest, State: comment.State, Reason: comment.Reason,
		DecidedBy: comment.DecidedBy, DecidedAt: comment.DecidedAt,
	}
	switch {
	case comment.Site != "":
		out.Writer = plugin.WriterSite
	case comment.Account != "":
		out.Writer = plugin.WriterAccount
	}
	if comment.Deleted {
		out.State, out.Name, out.Text = plugin.CommentDeleted, "", ""
	}
	link := ""
	if st.BaseURL != "" {
		link = st.URL(comment.Page)
	}
	return plugin.CommentEvent{URL: comment.Page, Link: link, Language: comment.Lang, Comment: out}
}
