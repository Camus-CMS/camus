package visitor

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/site"
)

// The reports of the visitors: below every comment that shows, the script of the comments offers Report, a short form
// (why, and a few words) with the protection of the other forms, which posts to the page (do=report). The people who
// moderate hear of every report (see admin/comments_notify.go); once reportsToTakeBack visitors reported a comment, it
// goes back to waiting until one of them decides, which ends its reports. It is the kind of notice the Digital
// Services Act of the EU asks a host to take (Article 16). Who reported a comment stays with nobody: a report keeps a
// keyed hash that tells two reporters of the same comment apart, and nothing more.

const (
	// reportsToTakeBack is how many visitors take a comment that shows back to the people who moderate.
	reportsToTakeBack = 3
	// maxReportText is how long the words of a report may be.
	maxReportText = 1000

	formReport = "comment-report" // the form of a report (camus.visitor.form)
)

// reportComment takes the report of a visitor about a comment that shows: once per visitor and comment, answered the
// same whether it counted or the visitor had reported the comment before.
func (s *Service) reportComment(r *http.Request, st *site.Site, page CommentPage, lang string) (int, commentReply) {
	ctx, now := r.Context(), s.cfg.Now().UTC()
	reason := r.PostFormValue("reason")
	if reason != ReportSpam && reason != ReportRules && reason != ReportUnlawful {
		return http.StatusUnprocessableEntity, commentReply{
			Problems: map[string]string{"reason": s.text(lang, "form.required")}, Error: s.text(lang, "form.problems"),
		}
	}
	text := cleanCommentText(r.PostFormValue("text"))
	if runes := []rune(text); len(runes) > maxReportText {
		text = strings.TrimSpace(string(runes[:maxReportText]))
	}
	ip := auth.ClientIP(r, s.cfg.TrustForwarded)
	if wait, ok := s.throttle.Check(ctx, "report|"+st.Name, ip); !ok {
		countForm(ctx, st.Name, formReport, formThrottled)
		_, message := s.problem(lang, &auth.ThrottledError{RetryAfter: wait}, "failed")
		return http.StatusTooManyRequests, commentReply{Error: message}
	}
	thanks := commentReply{State: CommentReported, Message: s.text(lang, "comments.reported")}
	err := s.human(r, st)
	if err != nil {
		countTurnedAway(ctx, st.Name, formReport, err)
	}
	switch {
	case errors.Is(err, errForm):
		return http.StatusUnprocessableEntity, commentReply{Error: s.text(lang, "register.expired")}
	case errors.Is(err, errScript):
		return http.StatusUnprocessableEntity, commentReply{Error: s.text(lang, "register.script")}
	case errors.Is(err, errBot): // answered as if it had been taken
		s.throttle.Fail(ctx, "report|"+st.Name, ip)
		return http.StatusOK, thanks
	}
	s.throttle.Fail(ctx, "report|"+st.Name, ip) // every report counts
	id := r.PostFormValue("id")
	report := CommentReport{At: now, Reason: reason, Text: text, By: s.reporter(r, st, page.Path, id, ip)}
	added := false
	comment, err := s.cfg.Comments.UpdateComment(ctx, st.Name, page.Path, id, func(comment *Comment) error {
		if comment.State != CommentShown || comment.Deleted || comment.Site != "" ||
			slices.ContainsFunc(comment.Reports, func(old CommentReport) bool { return old.By == report.By }) {
			return ErrUnchanged
		}
		comment.Reports = append(comment.Reports, report)
		if len(comment.Reports) >= reportsToTakeBack {
			comment.State = CommentWaiting
		}
		added = true
		return nil
	})
	switch {
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound, commentReply{Error: s.text(lang, "comments.missing")}
	case err != nil:
		s.cfg.Log.ErrorContext(ctx, "comments: a report could not be kept", "site", st.Name, "err", err)
		return http.StatusServiceUnavailable, commentReply{Error: s.text(lang, "failed")}
	}
	thanks.ID = comment.ID
	if !added {
		return http.StatusOK, thanks
	}
	countForm(ctx, st.Name, formReport, formAccepted)
	if err := s.cfg.Comments.AddReportEvent(ctx, st.Name, page.Path, comment.ID); err != nil {
		s.cfg.Log.WarnContext(ctx, "comments: the moderators do not hear of a report", "site", st.Name, "err", err)
	}
	if comment.State != CommentShown {
		s.forgetList(st, page.Path)
	}
	s.cfg.Log.InfoContext(ctx, "visitor reports a comment", "site", st.Name, "page", page.Path, "comment", comment.ID,
		"reason", reason, "reports", len(comment.Reports), "state", comment.State)
	return http.StatusOK, thanks
}

// reporter is CommentReport.By for a report of the request about the comment id of page: a hash of the account signed
// in, the address remembered or else the network address, keyed with the key of the sessions and bound to the
// comment.
func (s *Service) reporter(r *http.Request, st *site.Site, page, id, ip string) string {
	who := "ip:" + ip
	if account := s.signedIn(r, st); account != nil {
		who = "account:" + account.ID
	} else if remembered := s.commenter(r, st); remembered != nil {
		who = "email:" + remembered.Email
	}
	mac := hmac.New(sha256.New, s.cfg.Key)
	mac.Write([]byte("comment-report\x00" + st.Name + "\x00" + page + "\x00" + id + "\x00" + who))
	return hex.EncodeToString(mac.Sum(nil))[:24]
}
