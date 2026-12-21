package visitor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/site"
)

// The moderation of the comments, on the editorial server (see admin/comments_api.go): the comments of a site in a
// state, approving and refusing them, the replies of the site, the block list, what the people who moderate hear of,
// and what the answer of the AI service about a new comment does (ApplyCheck). A decision of a moderator ends the
// reports of a comment. A comment that shows on a live server shows there within listFor of a change.

// ModeratedComment is a comment as the people who moderate see it: with who wrote it, their address, and the title of
// its page.
type ModeratedComment struct {
	Comment
	Writer    string `json:"writer"`            // see Comment.Writer
	Address   string `json:"address,omitempty"` // the confirmed address of a guest, or the address of the account
	PageTitle string `json:"page_title,omitempty"`
}

// ErrCommentState: a moderator asked for a state a comment cannot be put into.
var ErrCommentState = errors.New("a comment is shown or refused (as spam or against the rules)")

// ModerationList is the comments of the site in a state ("": all of them), the newest first, of the page at the
// address page and by the writer by where they are given.
func (s *Service) ModerationList(r *http.Request, st *site.Site, state, page, writer string) (
	[]ModeratedComment, error,
) {
	if s.cfg.Comments == nil {
		return nil, nil
	}
	ctx := r.Context()
	comments, err := s.cfg.Comments.SiteComments(ctx, st.Name, state)
	if err != nil {
		return nil, err
	}
	var titles map[string]CommentPage
	if s.cfg.Offer != nil {
		titles = s.cfg.Offer(r, st).Comments
	}
	emails := map[string]string{} // the address of each account, read once
	out := []ModeratedComment{}
	for _, comment := range comments {
		if (page != "" && comment.Page != page) || (writer != "" && comment.Writer() != writer) {
			continue
		}
		view := ModeratedComment{Comment: comment, Writer: comment.Writer(), Address: comment.Email}
		view.PageTitle = titles[comment.Page].Title
		if comment.Account != "" {
			email, ok := emails[comment.Account]
			if !ok {
				if account, err := s.cfg.Store.Get(ctx, st.Name, comment.Account); err == nil {
					email = account.Email
				}
				emails[comment.Account] = email
			}
			view.Address = email
		}
		out = append(out, view)
	}
	return out, nil
}

// Moderate puts a comment into a state for the request r of a moderator: CommentShown approves it (in the mode first
// its writer is then approved for the site), CommentRefused refuses it with a reason (ReasonSpam or ReasonRules),
// which keeps it refusedTTL. Either ends its reports; a reply approved for the first time tells whom it answers.
func (s *Service) Moderate(r *http.Request, actor string, st *site.Site, page, id, state, reason string) (
	Comment, error,
) {
	if s.cfg.Comments == nil {
		return Comment{}, ErrNotFound
	}
	ctx, now := r.Context(), s.cfg.Now().UTC()
	var notice *replyNotice
	comment, err := s.cfg.Comments.UpdateComment(ctx, st.Name, page, id, func(comment *Comment) error {
		switch {
		case comment.Deleted:
			return ErrCommentState
		case state == CommentShown:
			comment.State, comment.Reason, comment.Until = CommentShown, "", time.Time{}
		case state == CommentRefused && (reason == ReasonSpam || reason == ReasonRules):
			comment.State, comment.Reason, comment.Until = CommentRefused, reason, now.Add(refusedTTL)
		default:
			return ErrCommentState
		}
		comment.DecidedBy, comment.DecidedAt, comment.Reports = actor, now, nil
		notice = s.replyNotice(ctx, st, comment)
		return nil
	})
	if err != nil {
		return Comment{}, err
	}
	if err := s.cfg.Comments.DeleteReportEvent(ctx, st.Name, page, id); err != nil {
		s.cfg.Log.WarnContext(ctx, "comments: the moderators may hear of decided reports", "site", st.Name, "err", err)
	}
	s.replyMail(ctx, st, s.mailTitle(r, st), comment, notice)
	if comment.State == CommentShown {
		if err := s.cfg.Comments.Approve(ctx, st.Name, comment.Writer()); err != nil {
			s.cfg.Log.WarnContext(ctx, "comments: an approved writer was not noted", "site", st.Name, "err", err)
		}
	}
	s.forgetList(st, page)
	s.cfg.Log.InfoContext(ctx, "comment moderated", "site", st.Name, "page", page, "comment", id, "by", actor,
		"state", comment.State, "reason", comment.Reason)
	return comment, nil
}

// RemoveComment deletes a comment for a moderator (see DeleteComment), and answers it as it was.
func (s *Service) RemoveComment(ctx context.Context, actor string, st *site.Site, page, id string) (Comment, error) {
	if s.cfg.Comments == nil {
		return Comment{}, ErrNotFound
	}
	comment, err := s.cfg.Comments.Comment(ctx, st.Name, page, id)
	if err != nil {
		return Comment{}, err
	}
	if err := s.DeleteComment(ctx, st, page, id); err != nil {
		return Comment{}, err
	}
	s.cfg.Log.InfoContext(ctx, "comment deleted", "site", st.Name, "page", page, "comment", id, "by", actor)
	return comment, nil
}

// ReplyAsSite writes a reply of the editorial team below a comment that shows, for the request r of a moderator:
// under the name name, with the mark of the site; it shows at once, and tells whom it answers where they asked for
// it.
func (s *Service) ReplyAsSite(r *http.Request, actor, name string, st *site.Site, page, parent, text string) (
	Comment, error,
) {
	if s.cfg.Comments == nil {
		return Comment{}, ErrNotFound
	}
	ctx := r.Context()
	above, err := s.cfg.Comments.Comment(ctx, st.Name, page, parent)
	if err != nil {
		return Comment{}, err
	}
	if above.State != CommentShown {
		return Comment{}, fmt.Errorf("%w: only a comment that shows is answered", ErrInvalidComment)
	}
	text = cleanCommentText(text)
	if text == "" || utf8.RuneCountInString(text) > maxCommentText {
		return Comment{}, fmt.Errorf("%w: a reply has 1 to %d letters", ErrInvalidComment, maxCommentText)
	}
	name = cleanName(name)
	if runes := []rune(name); len(runes) > maxCommentName {
		name = strings.TrimSpace(string(runes[:maxCommentName]))
	}
	now := s.cfg.Now().UTC()
	reply := Comment{
		ID: newEntryID(now), Page: page, Lang: above.Lang, Parent: cmpOr(above.Parent, above.ID), At: now,
		Name: cmpOr(name, actor), Text: text, Site: actor, State: CommentShown, DecidedBy: actor, DecidedAt: now,
	}
	if above.Parent != "" {
		reply.Answers = above.ID
	}
	notice := s.replyNotice(ctx, st, &reply)
	if err := s.cfg.Comments.AddComment(ctx, st.Name, reply, CommentLimits{}); err != nil {
		return Comment{}, err
	}
	s.forgetList(st, page)
	s.replyMail(ctx, st, s.mailTitle(r, st), reply, notice)
	s.cfg.Log.InfoContext(ctx, "comment answered by the site", "site", st.Name, "page", page, "comment", parent,
		"by", actor)
	return reply, nil
}

// BlockedWriters is the block list of the site.
func (s *Service) BlockedWriters(ctx context.Context, st *site.Site) ([]BlockedWriter, error) {
	if s.cfg.Comments == nil {
		return nil, nil
	}
	return s.cfg.Comments.Blocked(ctx, st.Name)
}

// SetBlockedWriters writes the block list of the site: writers already on it keep when and by whom they were put
// there, new ones get actor and now.
func (s *Service) SetBlockedWriters(ctx context.Context, actor string, st *site.Site, blocked []BlockedWriter) (
	[]BlockedWriter, error,
) {
	if s.cfg.Comments == nil {
		return nil, ErrNotFound
	}
	before, err := s.cfg.Comments.Blocked(ctx, st.Name)
	if err != nil {
		return nil, err
	}
	now, out := s.cfg.Now().UTC(), []BlockedWriter{}
	for _, writer := range blocked {
		kind, value, _ := strings.Cut(writer.Writer, ":")
		if (kind != "account" && kind != "email") || strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("%w: a blocked writer is account:<id> or email:<address>", ErrInvalidComment)
		}
		if kind == "email" {
			writer.Writer = "email:" + NormalizeEmail(value)
		}
		if slices.ContainsFunc(out, func(b BlockedWriter) bool { return b.Writer == writer.Writer }) {
			continue
		}
		if at := slices.IndexFunc(before, func(b BlockedWriter) bool { return b.Writer == writer.Writer }); at >= 0 {
			writer.By, writer.At = before[at].By, before[at].At
		} else {
			writer.By, writer.At = actor, now
		}
		writer.Name = cleanName(writer.Name)
		out = append(out, writer)
	}
	if err := s.cfg.Comments.SetBlocked(ctx, st.Name, out); err != nil {
		return nil, err
	}
	s.cfg.Log.InfoContext(ctx, "comments: block list changed", "site", st.Name, "by", actor, "writers", len(out))
	return out, nil
}

// WaitingComments is how many comments of the site wait for the people who moderate.
func (s *Service) WaitingComments(ctx context.Context, st *site.Site) (int, error) {
	if s.cfg.Comments == nil {
		return 0, nil
	}
	waiting, err := s.cfg.Comments.SiteComments(ctx, st.Name, CommentWaiting)
	return len(waiting), err
}

// NewComments are the comments of the site the people who moderate have yet to hear of (see Told).
func (s *Service) NewComments(ctx context.Context, st *site.Site) ([]Comment, error) {
	if s.cfg.Comments == nil {
		return nil, nil
	}
	return s.cfg.Comments.CommentEvents(ctx, st.Name)
}

// Told notes that the people who moderate heard of a new comment.
func (s *Service) Told(ctx context.Context, st *site.Site, comment Comment) error {
	return s.cfg.Comments.DeleteCommentEvent(ctx, st.Name, comment.Page, comment.ID)
}

// NewReports are the comments of the site with reports the people who moderate have yet to hear of (see
// ToldOfReports).
func (s *Service) NewReports(ctx context.Context, st *site.Site) ([]Comment, error) {
	if s.cfg.Comments == nil {
		return nil, nil
	}
	return s.cfg.Comments.ReportEvents(ctx, st.Name)
}

// ToldOfReports notes that the people who moderate heard of the reports of a comment.
func (s *Service) ToldOfReports(ctx context.Context, st *site.Site, comment Comment) error {
	return s.cfg.Comments.DeleteReportEvent(ctx, st.Name, comment.Page, comment.ID)
}

// CheckDecider is who decided about a comment the AI service decided about (Comment.DecidedBy; see ApplyCheck): no
// name of a person, which has no colon.
const CheckDecider = "ai:check"

// ApplyCheck keeps the answer of the AI service about a new comment with it and does what the answer means for the
// site (see site.Comments.Check): a comment the model takes for spam is refused as spam; with site.CheckDecide,
// besides, in the modes all and first a comment that fits shows (unless its links make it wait), and in the mode none
// one against the rules goes back to waiting. A failed check (CheckFailed) changes nothing, nor does any where a
// moderator decided meanwhile, visitors reported the comment or it was refused. A comment is checked once.
func (s *Service) ApplyCheck(ctx context.Context, st *site.Site, page, id string, check CommentCheck) (
	Comment, error,
) {
	if s.cfg.Comments == nil {
		return Comment{}, ErrNotFound
	}
	now := s.cfg.Now().UTC()
	var (
		notice *replyNotice
		before string
	)
	comment, err := s.cfg.Comments.UpdateComment(ctx, st.Name, page, id, func(comment *Comment) error {
		if comment.Check != nil {
			return ErrUnchanged
		}
		comment.Check, before = &check, comment.State
		if comment.DecidedBy != "" || comment.Deleted || comment.Site != "" || comment.State == CommentRefused ||
			len(comment.Reports) > 0 {
			return nil
		}
		decides := st.CommentCheck() == site.CheckDecide
		moderated := st.CommentModeration() != site.ModerationNone
		switch {
		case check.Verdict == CheckSpam:
			comment.State, comment.Reason, comment.Until = CommentRefused, ReasonSpam, now.Add(refusedTTL)
			comment.DecidedBy, comment.DecidedAt = CheckDecider, now
		case !decides:
		case check.Verdict == CheckFits && comment.State == CommentWaiting && moderated &&
			len(webAddress.FindAllString(comment.Text, -1)) <= maxCommentLinks:
			comment.State, comment.DecidedBy, comment.DecidedAt = CommentShown, CheckDecider, now
		case check.Verdict == CheckRules && comment.State == CommentShown && !moderated:
			comment.State = CommentWaiting
		}
		notice = s.replyNotice(ctx, st, comment)
		return nil
	})
	if err != nil {
		return Comment{}, err
	}
	if comment.State != before {
		s.forgetList(st, page)
		s.cfg.Log.InfoContext(ctx, "comment decided by the AI check", "site", st.Name, "page", page, "comment", id,
			"verdict", check.Verdict, "state", comment.State)
	}
	s.replyMail(ctx, st, s.mailTitle(nil, st), comment, notice)
	return comment, nil
}

// PluginDecider is the beginning of who decided about a comment where a plugin did ("plugin:akismet"), which tells
// it apart from a person.
const PluginDecider = "plugin:"

// maxVerdicts is how many verdicts of plugins a comment keeps.
const maxVerdicts = 10

// ApplyVerdict keeps the verdict of a plugin about a new comment with it, once for each plugin, and refuses as spam
// one the plugin found to be spam (decided by PluginDecider and its name), unless somebody decided about it already,
// visitors reported it, or it was deleted. A verdict that fits changes nothing but what the people who moderate see.
// changed says whether the state of the comment changed.
func (s *Service) ApplyVerdict(ctx context.Context, st *site.Site, page, id string, verdict PluginVerdict) (
	comment Comment, changed bool, err error,
) {
	if s.cfg.Comments == nil {
		return Comment{}, false, ErrNotFound
	}
	if verdict.Verdict != CheckSpam && verdict.Verdict != CheckFits {
		return Comment{}, false, ErrInvalidComment
	}
	now := s.cfg.Now().UTC()
	verdict.At = now
	comment, err = s.cfg.Comments.UpdateComment(ctx, st.Name, page, id, func(comment *Comment) error {
		changed = false
		if comment.Site != "" || len(comment.Verdicts) >= maxVerdicts ||
			slices.ContainsFunc(comment.Verdicts, func(v PluginVerdict) bool { return v.Plugin == verdict.Plugin }) {
			return ErrUnchanged
		}
		comment.Verdicts = append(comment.Verdicts, verdict)
		if verdict.Verdict == CheckSpam && comment.DecidedBy == "" && !comment.Deleted &&
			comment.State != CommentRefused && len(comment.Reports) == 0 {
			comment.State, comment.Reason, comment.Until = CommentRefused, ReasonSpam, now.Add(refusedTTL)
			comment.DecidedBy, comment.DecidedAt = PluginDecider+verdict.Plugin, now
			changed = true
		}
		return nil
	})
	if err != nil {
		return Comment{}, false, err
	}
	if changed {
		s.forgetList(st, page)
		s.cfg.Log.InfoContext(ctx, "comment refused by a plugin", "site", st.Name, "page", page, "comment", id,
			"plugin", verdict.Plugin)
	}
	return comment, changed, nil
}

// ExpireComments takes away the refused comments and those that waited for their address whose time is over.
func (s *Service) ExpireComments(ctx context.Context) (int, error) {
	if s.cfg.Comments == nil {
		return 0, nil
	}
	return s.cfg.Comments.ExpireComments(ctx)
}

// MoveComments takes the comments of a page along to its new address (the page moved); DropComments takes them away
// (the page left the trash for good).
func (s *Service) MoveComments(ctx context.Context, st *site.Site, from, to string) error {
	if s.cfg.Comments == nil || from == to {
		return nil
	}
	if err := s.cfg.Comments.MoveComments(ctx, st.Name, from, to); err != nil {
		return err
	}
	s.forgetList(st, from)
	return nil
}

// DropComments takes every comment of a page away.
func (s *Service) DropComments(ctx context.Context, st *site.Site, page string) error {
	if s.cfg.Comments == nil {
		return nil
	}
	s.forgetList(st, page)
	return s.cfg.Comments.DropComments(ctx, st.Name, page)
}

// accountComments are the comments of an account on the site, the oldest first.
func (s *Service) accountComments(ctx context.Context, st *site.Site, account string) ([]Comment, error) {
	if s.cfg.Comments == nil {
		return nil, nil
	}
	all, err := s.cfg.Comments.SiteComments(ctx, st.Name, "")
	if err != nil {
		return nil, err
	}
	var mine []Comment
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Account == account {
			mine = append(mine, all[i])
		}
	}
	return mine, nil
}

// dropAccountComments deletes the comments of a deleted account (see DeleteComment).
func (s *Service) dropAccountComments(ctx context.Context, st *site.Site, account string) {
	comments, err := s.accountComments(ctx, st, account)
	if err == nil {
		for _, comment := range comments {
			if err = s.DeleteComment(ctx, st, comment.Page, comment.ID); err != nil {
				break
			}
		}
	}
	if err != nil {
		s.cfg.Log.ErrorContext(ctx, "comments: the comments of a deleted account stay", "site", st.Name,
			"account", account, "err", err)
	}
}
