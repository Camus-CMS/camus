package visitor

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	mailer "github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/mailhtml"
	"github.com/camus-cms/camus/internal/site"
)

// The e-mails of the replies: whoever ticked *Tell me of replies by e-mail* below their comment (Comment.Notify) gets
// an e-mail when a reply to it shows: a reply of a visitor that shows at once or once it is approved, a reply of the
// editorial team; once per reply (Comment.Mailed), however often it is taken back and approved again. It goes to the
// confirmed address of a guest or the address of an account alone, in the language of the comment, with the reply,
// a link to it, one that stops these e-mails and one that deletes the comment, as every e-mail of the comments has.
// Both links lead to the page, whose script offers their button, so that a program that opens every link of an
// e-mail changes nothing.

const (
	purposeCommentStop = "visitor-comment-stop:"
	mailCommentReply   = "comment-reply" // a reply to a comment, to its writer
	// maxMailedReply is how much of a reply its e-mail quotes.
	maxMailedReply = 1000
)

// replyNotice is whom a reply that shows tells of it: the comment it answers, and the address of its writer.
type replyNotice struct {
	answered Comment
	to       string
}

// replyNotice finds whom a reply that shows now tells, and marks the reply as told (Comment.Mailed): the writer of the
// comment it answers (Answers, else Parent), where they asked to hear of replies, their comment still shows and they
// did not write the reply themselves. nil where nobody is to be told.
func (s *Service) replyNotice(ctx context.Context, st *site.Site, reply *Comment) *replyNotice {
	if reply.Parent == "" || reply.Mailed || reply.State != CommentShown || s.cfg.Comments == nil {
		return nil
	}
	reply.Mailed = true
	answered, err := s.cfg.Comments.Comment(ctx, st.Name, reply.Page, cmpOr(reply.Answers, reply.Parent))
	if err != nil || !answered.Notify || answered.Deleted || answered.State != CommentShown ||
		(reply.Site == "" && answered.Writer() == reply.Writer()) {
		return nil
	}
	address := answered.Email
	if answered.Account != "" {
		account, err := s.cfg.Store.Get(ctx, st.Name, answered.Account)
		if err != nil || account.Disabled {
			return nil
		}
		address = account.Email
	}
	if address == "" {
		return nil
	}
	return &replyNotice{answered: answered, to: address}
}

// replyMail sends the e-mail of a notice (see replyNotice), after the reply was kept; siteTitle is what the e-mail
// calls the site.
func (s *Service) replyMail(ctx context.Context, st *site.Site, siteTitle string, reply Comment, notice *replyNotice) {
	if notice == nil || s.cfg.Mail == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	claims := commentClaims{Page: reply.Page, ID: notice.answered.ID}
	stop, err := s.sessions.SealValue(purposeCommentStop+st.Name, claims, deleteLinkTTL)
	var drop string
	if err == nil {
		drop, err = s.sessions.SealValue(purposeCommentDelete+st.Name, claims, deleteLinkTTL)
	}
	if err != nil {
		s.cfg.Log.ErrorContext(ctx, "comments: the e-mail of a reply was not sent", "site", st.Name, "err", err)
		return
	}
	lang := s.language(cmpOr(notice.answered.Lang, st.Language()))
	link := st.URL(reply.Page) + "#comment-" + reply.ID
	stopLink := st.URL(reply.Page) + "?comment-stop=" + url.QueryEscape(stop) + "#comments"
	deletion := st.URL(reply.Page) + "?comment-delete=" + url.QueryEscape(drop) + "#comments"
	text := reply.Text
	if runes := []rune(text); len(runes) > maxMailedReply {
		text = strings.TrimSpace(string(runes[:maxMailedReply-1])) + "…"
	}
	name := reply.Name
	if reply.Site != "" {
		name += " (" + s.text(lang, "comments.site") + ")"
	}
	pairs := []string{
		"name", name, "site", siteTitle, "text", text, "link", link, "stop", stopLink, "delete", deletion,
	}
	as := letter{lang: lang, title: siteTitle, links: mailhtml.Links{
		link: s.text(lang, "mail.comment.reply.button"), stopLink: s.text(lang, "mail.comment.stop.button"),
		deletion: s.text(lang, "mail.comment.delete.button"),
	}}
	msg := mailer.Message{
		Kind: mailCommentReply, To: notice.to, Subject: s.text(lang, "mail.comment.reply.subj", pairs...),
		Text: s.text(lang, "mail.comment.reply.text", pairs...),
	}
	s.background.Go(func() {
		if err := s.send(ctx, st, as, msg); err != nil {
			s.cfg.Log.ErrorContext(ctx, "comments: the e-mail of a reply was not sent", "site", st.Name, "err", err)
		}
	})
}

// stopReplyMails ends the e-mails of the replies to a comment, once the button of the link of such an e-mail was
// pressed.
func (s *Service) stopReplyMails(r *http.Request, st *site.Site, page CommentPage, lang string) (int, commentReply) {
	ctx := r.Context()
	var claims commentClaims
	if !s.sessions.OpenValue(purposeCommentStop+st.Name, r.PostFormValue("token"), &claims) ||
		claims.Page != page.Path {
		return http.StatusGone, commentReply{Error: s.text(lang, "comments.link")}
	}
	_, err := s.cfg.Comments.UpdateComment(ctx, st.Name, page.Path, claims.ID, func(comment *Comment) error {
		if !comment.Notify {
			return ErrUnchanged
		}
		comment.Notify = false
		return nil
	})
	switch {
	case errors.Is(err, ErrNotFound):
		return http.StatusGone, commentReply{Error: s.text(lang, "comments.link")}
	case err != nil:
		s.cfg.Log.ErrorContext(ctx, "comments: the e-mails of the replies go on", "site", st.Name, "err", err)
		return http.StatusServiceUnavailable, commentReply{Error: s.text(lang, "failed")}
	}
	s.cfg.Log.InfoContext(ctx, "visitor stops the e-mails of the replies", "site", st.Name, "page", page.Path)
	return http.StatusOK, commentReply{State: "stopped", ID: claims.ID, Message: s.text(lang, "comments.stopped")}
}

// mailTitle is what the e-mails of the comments call the site: as the pages do for a request, else its title in the
// definition, else its name.
func (s *Service) mailTitle(r *http.Request, st *site.Site) string {
	if r != nil && s.cfg.Title != nil {
		return s.cfg.Title(r, st)
	}
	return cmpOr(st.Title, st.Name)
}
