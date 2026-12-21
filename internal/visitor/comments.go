package visitor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/langpack"
	mailer "github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/mailhtml"
	"github.com/camus-cms/camus/internal/site"
)

// The comments of the visitors below the pages of a site (see "Comments" in docs/SITES.md and docs/COMMENTS.md). A
// site names the types whose pages take them (site.Comments); a page of such a type shows the block of its theme
// (render.Env.Comments), which the release keeps like the rest of the page, the same for everybody. The live server
// puts the comments that show into it when it serves the page (CommentList, through pipeline.Comments), after its
// cache, as it puts in the script of the statistics; what depends on the visitor comes by a request of the script of
// the comments (web/comments.js) to /-/comments/state, which no cache keeps: the stamp of the form, who writes.
//
// A comment posts to its page (?comment), as a form does, and is answered with JSON. Visitors signed in write under
// the name of their account; guests give a name and an address, which a link of an e-mail confirms first, as with a
// form with confirm: the comment waits a day for it in pending/. A guest who asked to be remembered gets a sealed
// cookie that names the confirmed address, so that the next comment from that browser needs no link. What becomes of
// a comment the moderation of the site says: it waits for the people who moderate (all), or shows at once where its
// writer had one approved before (first) or always (none); one with too many links waits in every mode, one by a
// writer on the block list is refused without a word. The editorial server tells the people who moderate of the new
// ones (see server/comments.go) and decides there (see Moderate), with the help of the AI service where the site asks
// for it (see ApplyCheck). Visitors report a comment that shows (see comments_reports.go), and whoever asked to hear of
// the replies to their comment gets an e-mail when one shows (see comments_replies.go).

// CommentPage is a page of a site that takes comments, as the content served has it (see Offer.Comments): its
// address and language, its title, its type, its own setting (its metadata comments) and its date.
type CommentPage struct {
	Path, Lang, Title, Type, Setting string
	Date                             time.Time
}

const (
	// CommentFunction is where the functions of the comments are, below the prefix of a site (/-/comments/).
	CommentFunction = "comments/"
	// CommentQuery marks the request of a page that posts a comment to it (?comment).
	CommentQuery = "comment"

	commenterCookie = "camus_commenter"
	rememberTTL     = 365 * 24 * time.Hour
	deleteLinkTTL   = 365 * 24 * time.Hour
	refusedTTL      = 30 * 24 * time.Hour

	purposeCommentConfirm = "visitor-comment-confirm:"
	purposeCommentDelete  = "visitor-comment-delete:"
	purposeCommenter      = "visitor-commenter:"

	maxCommentName  = 80
	maxCommentText  = 5000
	maxCommentLinks = 3
	// The most comments that may wait for the people who moderate, on a page and on a site, so that a flood fills no
	// disk.
	maxWaitingOnPage = 1000
	maxWaitingOnSite = 10000
	// commentThreads is how many comments with their replies a page of the list shows.
	commentThreads = 100
	// listFor is how long a server keeps the comments of a page it read.
	listFor = time.Minute

	formComment        = "comment"         // the form of a comment (camus.visitor.form)
	mailCommentConfirm = "comment-confirm" // the link that confirms the comment of a guest
)

// commentClaims are what the links to confirm and to delete a comment hold: its page and its ID.
type commentClaims struct {
	Page string `json:"p"`
	ID   string `json:"i"`
}

// commenter is what the cookie of a guest who asked to be remembered holds: the confirmed address, and their name.
type commenter struct {
	Email string `json:"m"`
	Name  string `json:"n"`
}

// commentReply is the answer to a request of the script of the comments.
type commentReply struct {
	State    string            `json:"state,omitempty"` // shown, waiting, confirm, deleted
	ID       string            `json:"id,omitempty"`
	Message  string            `json:"message,omitempty"`
	HTML     string            `json:"html,omitempty"` // a comment that shows: as the list shows it
	Problems map[string]string `json:"problems,omitempty"`
	Error    string            `json:"error,omitempty"`
}

// commentLists keeps the comments of the pages a server read, for listFor.
type commentLists struct {
	mu    sync.Mutex
	pages map[string]listed // site and page → what it shows
}

type listed struct {
	comments []Comment
	until    time.Time
}

// webAddress finds the addresses of the web in the text of a comment, which become links.
var webAddress = regexp.MustCompile(`https?://[^\s<>"]+[^\s<>".,;:!?)\]'’”]`)

// cleanCommentText is the text of a comment as it is kept: without control characters but the ends of lines,
// without spaces at the ends of its lines, at most two empty lines in a row, nothing around it.
func cleanCommentText(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	text = strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRightFunc(line, unicode.IsSpace)
	}
	text = strings.Join(lines, "\n")
	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}
	return strings.TrimSpace(text)
}

// RegisterComments attaches the functions of the comments to those of the live server: the state of the form for a
// visitor, the script, and the comments of a page as JSON (see comments_json.go).
func (s *Service) RegisterComments(functions *http.ServeMux) {
	if s.cfg.Comments == nil {
		return
	}
	base := "/" + CommentFunction
	functions.HandleFunc("GET "+base+"state", s.onSite(s.commentState))
	functions.HandleFunc("GET "+base+"comments.js", commentScript)
	functions.HandleFunc("GET /"+CommentsJSON, s.onSite(s.commentsJSON))
}

// commentScript serves the script of the comments: the proof of work of the forms (account.js) and comments.js, in
// one file.
func commentScript(w http.ResponseWriter, r *http.Request) {
	data := slices.Concat(accountScript, []byte("\n"), commentsScript)
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", `"`+hashOf(string(data), 16)+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "comments.js", time.Time{}, bytes.NewReader(data))
}

// commentsScript is the script of the block of the comments (see commentState).
var commentsScript, _ = web.ReadFile("web/comments.js")

// commentRequest takes what the script of the comments posts to a page (see Pages): a comment, the button of a link
// that confirms one, or that deletes one.
func (s *Service) commentRequest(w http.ResponseWriter, r *http.Request, st *site.Site, page CommentPage) {
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	lang := s.language(page.Lang)
	if err := r.ParseForm(); err != nil {
		commentAnswer(w, http.StatusBadRequest, commentReply{Error: s.text(lang, "failed")})
		return
	}
	if !auth.SameOrigin(r, s.cfg.TrustForwarded) {
		commentAnswer(w, http.StatusForbidden, commentReply{Error: s.text(lang, "foreign")})
		return
	}
	if s.cfg.Comments == nil {
		commentAnswer(w, http.StatusServiceUnavailable, commentReply{Error: s.text(lang, "failed")})
		return
	}
	var (
		status int
		reply  commentReply
	)
	switch r.PostFormValue("do") {
	case "confirm":
		status, reply = s.confirmComment(w, r, st, page, lang)
	case "delete":
		status, reply = s.deleteOwnComment(r, st, page, lang)
	case "report":
		status, reply = s.reportComment(r, st, page, lang)
	case "stop":
		status, reply = s.stopReplyMails(r, st, page, lang)
	default:
		status, reply = s.takeComment(r, st, page, lang)
	}
	commentAnswer(w, status, reply)
}

func commentAnswer(w http.ResponseWriter, status int, reply commentReply) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(reply)
}

// takeComment checks a comment, that a person wrote it and the limits, and keeps it: at once, or once the address of
// a guest confirms it.
func (s *Service) takeComment(r *http.Request, st *site.Site, page CommentPage, lang string) (int, commentReply) {
	ctx, now := r.Context(), s.cfg.Now().UTC()
	if _, open, _ := st.CommentsOn(page.Type, page.Setting, page.Date, now); !open {
		return http.StatusConflict, commentReply{Error: s.text(lang, "comments.closed")}
	}
	account := s.signedIn(r, st)
	if account == nil && st.CommentWriters() == site.CommentsAccounts {
		return http.StatusForbidden, commentReply{Error: s.text(lang, "comments.accounts")}
	}
	comment := Comment{
		Page: page.Path, Lang: page.Lang, Text: cleanCommentText(r.PostFormValue("text")),
		Notify: r.PostFormValue("notify") != "",
	}
	problems := map[string]string{}
	switch length := utf8.RuneCountInString(comment.Text); {
	case length == 0:
		problems["text"] = s.text(lang, "form.required")
	case length > maxCommentText:
		problems["text"] = s.text(lang, "comments.long", "count", strconv.Itoa(maxCommentText))
	}
	remembered := s.commenter(r, st)
	posted := cleanName(r.PostFormValue("name"))
	if runes := []rune(posted); len(runes) > maxCommentName {
		posted = strings.TrimSpace(string(runes[:maxCommentName]))
	}
	switch {
	case account != nil:
		comment.Account, comment.Name = account.ID, cmpOr(account.Name, posted)
	case remembered != nil && r.PostFormValue("email") == "":
		comment.Email, comment.Name = remembered.Email, cmpOr(posted, remembered.Name)
	default:
		comment.Email = NormalizeEmail(r.PostFormValue("email"))
		comment.Name = posted
		if parsed, err := mail.ParseAddress(comment.Email); err != nil || parsed.Address != comment.Email {
			problems["email"] = s.text(lang, "email.invalid")
		}
	}
	if comment.Name == "" {
		problems["name"] = s.text(lang, "form.required")
	}
	if parent := r.PostFormValue("parent"); parent != "" {
		above, err := s.cfg.Comments.Comment(ctx, st.Name, page.Path, parent)
		if err != nil || above.State != CommentShown {
			return http.StatusConflict, commentReply{Error: s.text(lang, "comments.parent")}
		}
		comment.Parent = cmpOr(above.Parent, above.ID) // replies go one level deep
		if above.Parent != "" {
			comment.Answers = above.ID // its writer hears of it
		}
	}
	if len(problems) > 0 {
		countForm(ctx, st.Name, formComment, formInvalid)
		return http.StatusUnprocessableEntity, commentReply{
			Problems: problems, Error: s.text(lang, "form.problems"),
		}
	}
	ip := auth.ClientIP(r, s.cfg.TrustForwarded)
	if wait, ok := s.throttle.Check(ctx, "comment|"+st.Name, ip); !ok {
		countForm(ctx, st.Name, formComment, formThrottled)
		_, message := s.problem(lang, &auth.ThrottledError{RetryAfter: wait}, "failed")
		return http.StatusTooManyRequests, commentReply{Error: message}
	}
	err := s.human(r, st)
	if err != nil {
		countTurnedAway(ctx, st.Name, formComment, err)
	}
	switch {
	case errors.Is(err, errForm):
		return http.StatusUnprocessableEntity, commentReply{Error: s.text(lang, "register.expired")}
	case errors.Is(err, errScript):
		return http.StatusUnprocessableEntity, commentReply{Error: s.text(lang, "register.script")}
	case errors.Is(err, errBot): // answered as if it had been taken
		s.throttle.Fail(ctx, "comment|"+st.Name, ip)
		s.cfg.Log.WarnContext(ctx, "a comment looks automated", "site", st.Name)
		return http.StatusOK, commentReply{State: CommentWaiting, Message: s.text(lang, "comments.waiting")}
	}
	s.throttle.Fail(ctx, "comment|"+st.Name, ip) // every comment taken counts, from the network and by its writer
	writer := "comment|" + st.Name + "|" + comment.Writer()
	if wait, ok := s.throttle.CheckAccount(ctx, writer); !ok {
		countForm(ctx, st.Name, formComment, formThrottled)
		_, message := s.problem(lang, &auth.ThrottledError{RetryAfter: wait}, "failed")
		return http.StatusTooManyRequests, commentReply{Error: message}
	}
	s.throttle.FailAccount(ctx, writer)
	comment.At = now
	comment.ID = newEntryID(now)
	var (
		status int
		reply  commentReply
	)
	if account == nil && (remembered == nil || remembered.Email != comment.Email) {
		status, reply = s.pendingComment(r, st, page, lang, comment)
	} else {
		status, reply = s.keepComment(r, st, lang, comment)
	}
	if status == http.StatusOK {
		s.event(r, st, site.EventComment)
	}
	return status, reply
}

func cmpOr(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// keepComment keeps a comment in the state the moderation of the site gives it; a reply that shows at once tells whom
// it answers, where they asked for it.
func (s *Service) keepComment(r *http.Request, st *site.Site, lang string, comment Comment) (int, commentReply) {
	ctx := r.Context()
	writer := comment.Writer()
	comment.State = CommentWaiting
	switch st.CommentModeration() {
	case site.ModerationNone:
		comment.State = CommentShown
	case site.ModerationFirst:
		if approved, err := s.cfg.Comments.Approved(ctx, st.Name, writer); err != nil {
			s.cfg.Log.WarnContext(ctx, "comments: whether a writer was approved could not be read", "site", st.Name,
				"err", err)
		} else if approved {
			comment.State = CommentShown
		}
	}
	if len(webAddress.FindAllString(comment.Text, -1)) > maxCommentLinks {
		comment.State = CommentWaiting
	}
	if s.blocked(ctx, st, writer) {
		comment.State, comment.Reason, comment.Until = CommentRefused, ReasonRules, comment.At.Add(refusedTTL)
	}
	limits := CommentLimits{Page: maxWaitingOnPage, Site: maxWaitingOnSite}
	notice := s.replyNotice(ctx, st, &comment)
	err := s.cfg.Comments.AddComment(ctx, st.Name, comment, limits)
	switch {
	case errors.Is(err, ErrFull):
		countForm(ctx, st.Name, formComment, formFull)
		return http.StatusServiceUnavailable, commentReply{Error: s.text(lang, "comments.full")}
	case errors.Is(err, ErrExists): // confirmed twice at the same moment
	case err != nil:
		s.cfg.Log.ErrorContext(ctx, "comments: a comment could not be kept", "site", st.Name, "err", err)
		return http.StatusServiceUnavailable, commentReply{Error: s.text(lang, "failed")}
	}
	countForm(ctx, st.Name, formComment, formAccepted)
	s.cfg.Log.InfoContext(ctx, "visitor writes a comment", "site", st.Name, "page", comment.Page,
		"state", comment.State)
	if comment.State != CommentShown { // a refused one is answered as one that waits
		return http.StatusOK, commentReply{
			State: CommentWaiting, ID: comment.ID, Message: s.text(lang, "comments.waiting"),
		}
	}
	s.forgetList(st, comment.Page)
	s.replyMail(ctx, st, s.mailTitle(r, st), comment, notice)
	var out bytes.Buffer
	s.writeComment(&out, s.listTexts(lang), comment, nil)
	return http.StatusOK, commentReply{State: CommentShown, ID: comment.ID, HTML: out.String()}
}

// blocked says whether the writer is on the block list of the site.
func (s *Service) blocked(ctx context.Context, st *site.Site, writer string) bool {
	if writer == "" {
		return false
	}
	list, err := s.cfg.Comments.Blocked(ctx, st.Name)
	if err != nil {
		s.cfg.Log.WarnContext(ctx, "comments: the block list could not be read", "site", st.Name, "err", err)
		return false
	}
	return slices.ContainsFunc(list, func(b BlockedWriter) bool { return b.Writer == writer })
}

// pendingComment keeps the comment of a guest until its address confirms it, and sends the link that does after the
// answer.
func (s *Service) pendingComment(
	r *http.Request, st *site.Site, page CommentPage, lang string, comment Comment,
) (int, commentReply) {
	ctx := r.Context()
	comment.Until = comment.At.Add(pendingTTL)
	remember := r.PostFormValue("remember") != ""
	claims := commentClaims{Page: page.Path, ID: comment.ID}
	confirm, err := s.sessions.SealValue(purposeCommentConfirm+st.Name, claims, pendingTTL)
	var drop string
	if err == nil {
		drop, err = s.sessions.SealValue(purposeCommentDelete+st.Name, claims, deleteLinkTTL)
	}
	if err == nil {
		pending := comment
		if remember {
			pending.State = "remember" // what the button of the link is to do besides
		}
		err = s.cfg.Comments.AddPendingComment(ctx, st.Name, pending)
	}
	if err != nil {
		s.cfg.Log.ErrorContext(ctx, "comments: a comment could not be kept", "site", st.Name, "err", err)
		return http.StatusServiceUnavailable, commentReply{Error: s.text(lang, "failed")}
	}
	countForm(ctx, st.Name, formComment, formPending)
	s.confirmCommentMail(r, st, page, lang, comment.Email, confirm, drop) // as often as the writer may comment
	return http.StatusOK, commentReply{State: "confirm", ID: comment.ID, Message: s.text(lang, "comments.confirm")}
}

// confirmCommentMail sends the link that confirms a comment, and the one that deletes it, after the answer.
func (s *Service) confirmCommentMail(
	r *http.Request, st *site.Site, page CommentPage, lang, to, confirm, drop string,
) {
	ctx, siteTitle := context.WithoutCancel(r.Context()), s.cfg.Title(r, st)
	link := st.URL(page.Path) + "?comment-confirm=" + url.QueryEscape(confirm) + "#comments"
	deletion := st.URL(page.Path) + "?comment-delete=" + url.QueryEscape(drop) + "#comments"
	pairs := []string{"title", page.Title, "site", siteTitle, "link", link, "delete", deletion}
	as := letter{lang: lang, title: siteTitle, links: mailhtml.Links{
		link: s.text(lang, "mail.comment.confirm.button"), deletion: s.text(lang, "mail.comment.delete.button"),
	}}
	msg := mailer.Message{
		Kind: mailCommentConfirm, To: to, Subject: s.text(lang, "mail.comment.confirm.subj", pairs...),
		Text: s.text(lang, "mail.comment.confirm.text", pairs...),
	}
	s.background.Go(func() {
		if err := s.send(ctx, st, as, msg); err != nil {
			s.cfg.Log.ErrorContext(ctx, "comments: the link to confirm a comment was not sent", "site", st.Name,
				"err", err)
		}
	})
}

// confirmComment keeps the comment the link names, once its button was pressed: in the state the moderation gives it;
// a comment confirmed before is fine. A guest who asked to be remembered gets the cookie that names the address.
func (s *Service) confirmComment(
	w http.ResponseWriter, r *http.Request, st *site.Site, page CommentPage, lang string,
) (int, commentReply) {
	ctx := r.Context()
	var claims commentClaims
	if !s.sessions.OpenValue(purposeCommentConfirm+st.Name, r.PostFormValue("token"), &claims) ||
		claims.Page != page.Path {
		return http.StatusGone, commentReply{Error: s.text(lang, "comments.link")}
	}
	pending, err := s.cfg.Comments.PendingComment(ctx, st.Name, page.Path, claims.ID)
	if errors.Is(err, ErrNotFound) {
		if kept, err := s.cfg.Comments.Comment(ctx, st.Name, page.Path, claims.ID); err == nil {
			return http.StatusOK, s.keptReply(lang, kept)
		}
		return http.StatusGone, commentReply{Error: s.text(lang, "comments.link")}
	}
	if err != nil {
		s.cfg.Log.ErrorContext(ctx, "comments: a comment could not be read", "site", st.Name, "err", err)
		return http.StatusServiceUnavailable, commentReply{Error: s.text(lang, "failed")}
	}
	remember := pending.State == "remember"
	comment := pending
	comment.State, comment.Until = "", time.Time{}
	status, reply := s.keepComment(r, st, lang, comment)
	if status != http.StatusOK {
		return status, reply
	}
	if err := s.cfg.Comments.DeletePendingComment(ctx, st.Name, page.Path, comment.ID); err != nil {
		s.cfg.Log.ErrorContext(ctx, "comments: a confirmed comment still waits", "site", st.Name, "err", err)
	}
	if remember {
		s.remember(w, r, st, commenter{Email: comment.Email, Name: comment.Name})
	}
	return status, reply
}

// keptReply is the answer to a link of a comment that was confirmed before.
func (s *Service) keptReply(lang string, kept Comment) commentReply {
	if kept.State == CommentShown {
		var out bytes.Buffer
		s.writeComment(&out, s.listTexts(lang), kept, nil)
		return commentReply{State: CommentShown, ID: kept.ID, HTML: out.String()}
	}
	return commentReply{State: CommentWaiting, ID: kept.ID, Message: s.text(lang, "comments.waiting")}
}

// remember gives the browser of a guest the cookie that names their confirmed address.
func (s *Service) remember(w http.ResponseWriter, r *http.Request, st *site.Site, who commenter) {
	sealed, err := s.sessions.SealValue(purposeCommenter+st.Name, who, rememberTTL)
	if err != nil {
		return
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure over HTTPS (Sessions.Secure)
		Name: commenterCookie, Value: sealed, Path: "/", MaxAge: int(rememberTTL.Seconds()),
		Expires: s.cfg.Now().Add(rememberTTL), HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: s.sessions.Secure(r),
	})
}

// commenter is the guest the cookie of the browser names, or nil.
func (s *Service) commenter(r *http.Request, st *site.Site) *commenter {
	cookie, err := r.Cookie(commenterCookie)
	if err != nil {
		return nil
	}
	var who commenter
	if !s.sessions.OpenValue(purposeCommenter+st.Name, cookie.Value, &who) || who.Email == "" {
		return nil
	}
	return &who
}

// deleteOwnComment deletes a comment by the link of its e-mail, or one of the visitor signed in or remembered.
func (s *Service) deleteOwnComment(r *http.Request, st *site.Site, page CommentPage, lang string) (int, commentReply) {
	ctx := r.Context()
	id := r.PostFormValue("id")
	if token := r.PostFormValue("token"); token != "" {
		var claims commentClaims
		if !s.sessions.OpenValue(purposeCommentDelete+st.Name, token, &claims) || claims.Page != page.Path {
			return http.StatusGone, commentReply{Error: s.text(lang, "comments.link")}
		}
		id = claims.ID
		// a comment that still waits for its address goes as well
		if err := s.cfg.Comments.DeletePendingComment(ctx, st.Name, page.Path, id); err != nil {
			s.cfg.Log.WarnContext(ctx, "comments: a comment that waited could not be deleted", "err", err)
		}
	} else {
		comment, err := s.cfg.Comments.Comment(ctx, st.Name, page.Path, id)
		if err != nil || !s.writes(r, st, comment) {
			return http.StatusForbidden, commentReply{Error: s.text(lang, "comments.notyours")}
		}
	}
	if err := s.DeleteComment(ctx, st, page.Path, id); err != nil {
		s.cfg.Log.ErrorContext(ctx, "comments: a comment could not be deleted", "site", st.Name, "err", err)
		return http.StatusServiceUnavailable, commentReply{Error: s.text(lang, "failed")}
	}
	s.cfg.Log.InfoContext(ctx, "visitor deletes a comment", "site", st.Name, "page", page.Path)
	return http.StatusOK, commentReply{State: "deleted", ID: id, Message: s.text(lang, "comments.deleted")}
}

// writes says whether the visitor of the request wrote the comment: signed in with its account, or remembered with
// its address.
func (s *Service) writes(r *http.Request, st *site.Site, comment Comment) bool {
	if account := s.signedIn(r, st); account != nil {
		return comment.Account != "" && comment.Account == account.ID
	}
	who := s.commenter(r, st)
	return who != nil && comment.Account == "" && comment.Email != "" && NormalizeEmail(comment.Email) == who.Email
}

// DeleteComment deletes a comment: one with replies below it stays as deleted, without its name and text, until the
// last of them goes; a reply whose comment is such a one takes it along when it is the last.
func (s *Service) DeleteComment(ctx context.Context, st *site.Site, page, id string) error {
	all, err := s.cfg.Comments.PageComments(ctx, st.Name, page)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(all, func(c Comment) bool { return c.ID == id })
	if at < 0 {
		return nil
	}
	comment := all[at]
	replies := slices.ContainsFunc(all, func(c Comment) bool { return c.Parent == id })
	defer s.forgetList(st, page)
	if replies {
		comment.Deleted, comment.Name, comment.Text, comment.Email, comment.Account = true, "", "", "", ""
		return s.cfg.Comments.PutComment(ctx, st.Name, comment)
	}
	if err := s.cfg.Comments.RemoveComment(ctx, st.Name, page, id); err != nil {
		return err
	}
	if comment.Parent == "" {
		return nil
	}
	parent := slices.IndexFunc(all, func(c Comment) bool { return c.ID == comment.Parent })
	others := slices.ContainsFunc(all, func(c Comment) bool { return c.Parent == comment.Parent && c.ID != id })
	if parent >= 0 && all[parent].Deleted && !others {
		return s.cfg.Comments.RemoveComment(ctx, st.Name, page, comment.Parent)
	}
	return nil
}

// commentState is what the script of the comments asks before a visitor writes: the stamp of the form and its proof,
// who writes (signed in, remembered, or a guest who gives a name and an address), the comments of the page the
// visitor may delete, and the texts of the script. No cache keeps it.
func (s *Service) commentState(w http.ResponseWriter, r *http.Request, st *site.Site) {
	query := r.URL.Query()
	page, lang := query.Get("page"), s.language(cmpOr(query.Get("lang"), st.Language()))
	answer := map[string]any{
		"stamp": s.formStamp(st), "bits": powBits, "who": st.CommentWriters(), "signed_in": false,
		"sign_in": st.FunctionPath(Function) + "?next=" + url.QueryEscape(page),
		"t":       s.scriptTexts(lang),
	}
	var mine []string
	account, who := s.signedIn(r, st), s.commenter(r, st)
	switch {
	case account != nil:
		answer["signed_in"], answer["name"], answer["named"] = true, account.Name, account.Name != ""
	case who != nil:
		answer["remembered"] = map[string]string{"name": who.Name, "email": who.Email}
	}
	if (account != nil || who != nil) && strings.HasPrefix(page, "/") {
		shown, err := s.cfg.Comments.ShownComments(r.Context(), st.Name, page)
		if err == nil {
			for _, comment := range shown {
				if s.writes(r, st, comment) && !comment.Deleted {
					mine = append(mine, comment.ID)
				}
			}
		}
	}
	answer["mine"] = mine
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	_ = json.NewEncoder(w).Encode(answer)
}

// scriptTexts are the texts the script of the comments shows itself, in a language.
func (s *Service) scriptTexts(lang string) map[string]string {
	texts := map[string]string{}
	for _, key := range []string{
		"comments.reply", "comments.cancel", "comments.delete", "comments.delete.ask", "comments.confirm.ask",
		"comments.confirm.button", "comments.delete.button", "comments.as", "comments.other", "comments.sending",
		"comments.waiting", "comments.failed", "comments.signin", "comments.mine", "comments.report",
		"comments.report.title", "comments.report.why", "comments.report.spam", "comments.report.rules",
		"comments.report.unlawful", "comments.report.text", "comments.report.send", "comments.stop.ask",
		"comments.stop.button",
	} {
		texts[strings.TrimPrefix(key, "comments.")] = s.text(lang, key)
	}
	return texts
}

// CommentList is the list of the comments a page shows, as HTML for the place the block of the comments keeps for it
// (see render.Env.Comments): the page of the list number (1, the newest comments), in the language lang. A server
// keeps the comments of a page it read for listFor.
func (s *Service) CommentList(ctx context.Context, st *site.Site, page, lang string, number int) []byte {
	if s.cfg.Comments == nil {
		return nil
	}
	comments, ok := s.listed(st, page)
	if !ok {
		var err error
		comments, err = s.cfg.Comments.ShownComments(ctx, st.Name, page)
		if err != nil {
			s.cfg.Log.WarnContext(ctx, "comments: the comments of a page could not be read", "site", st.Name,
				"page", page, "err", err)
			return nil
		}
		s.keepListed(st, page, comments)
	}
	var out bytes.Buffer
	s.writeList(&out, s.listTexts(s.language(lang)), comments, max(number, 1))
	return out.Bytes()
}

func (s *Service) listed(st *site.Site, page string) ([]Comment, bool) {
	s.lists.mu.Lock()
	defer s.lists.mu.Unlock()
	found, ok := s.lists.pages[st.Name+"\x00"+page]
	if !ok || s.cfg.Now().After(found.until) {
		return nil, false
	}
	return found.comments, true
}

func (s *Service) keepListed(st *site.Site, page string, comments []Comment) {
	s.lists.mu.Lock()
	defer s.lists.mu.Unlock()
	if s.lists.pages == nil || len(s.lists.pages) > 10000 {
		s.lists.pages = map[string]listed{}
	}
	s.lists.pages[st.Name+"\x00"+page] = listed{comments: comments, until: s.cfg.Now().Add(listFor)}
}

// forgetList lets the next request read the comments of a page anew (on this server; the others within listFor).
func (s *Service) forgetList(st *site.Site, page string) {
	s.lists.mu.Lock()
	defer s.lists.mu.Unlock()
	delete(s.lists.pages, st.Name+"\x00"+page)
}

// listTexts are the texts of the list of the comments, with the formats of the language for their dates.
type listTexts struct {
	t       map[string]string
	formats *langpack.Formats
}

func (s *Service) listTexts(lang string) listTexts {
	return listTexts{t: s.visitorTexts(lang), formats: s.packs().Formats(lang)}
}

// writeList writes the comments a page shows: its threads, the oldest first, those of the page number of the list
// (commentThreads each, the newest on the first), with a link to the earlier ones.
func (s *Service) writeList(out *bytes.Buffer, texts listTexts, comments []Comment, number int) {
	threads, replies := threadsOf(comments)
	if len(threads) == 0 {
		out.WriteString(`<p class="comments-none">` + template.HTMLEscapeString(texts.t["comments.none"]) + `</p>`)
		return
	}
	start, end, number := part(len(threads), number)
	out.WriteString(`<ol class="comment-list">`)
	for _, thread := range threads[start:end] {
		s.writeComment(out, texts, thread, replies[thread.ID])
	}
	out.WriteString(`</ol>`)
	if start > 0 {
		out.WriteString(`<p class="comments-earlier"><a href="?comments=` + strconv.Itoa(number+1) + `#comments">` +
			template.HTMLEscapeString(texts.t["comments.earlier"]) + `</a></p>`)
	}
	if number > 1 {
		out.WriteString(`<p class="comments-later"><a href="?comments=` + strconv.Itoa(number-1) + `#comments">` +
			template.HTMLEscapeString(texts.t["comments.later"]) + `</a></p>`)
	}
}

// threadsOf are the comments of a page that answer none, the oldest first, and the replies to each.
func threadsOf(comments []Comment) (threads []Comment, replies map[string][]Comment) {
	replies = map[string][]Comment{}
	for _, comment := range comments {
		if comment.Parent == "" {
			threads = append(threads, comment)
		} else {
			replies[comment.Parent] = append(replies[comment.Parent], comment)
		}
	}
	return threads, replies
}

// part is where the threads of the page number of the list lie among count, the oldest first (commentThreads each,
// the newest on the first), and the number of the page: the first, where there is no such page.
func part(count, number int) (start, end, shown int) {
	end = count - (max(number, 1)-1)*commentThreads
	if end <= 0 {
		end, number = min(count, commentThreads), 1
	}
	return max(0, end-commentThreads), end, max(number, 1)
}

// writeComment writes a comment with its replies, as an item of the list.
func (s *Service) writeComment(out *bytes.Buffer, texts listTexts, comment Comment, replies []Comment) {
	class := "comment"
	if comment.Parent != "" {
		class += " comment-reply"
	}
	if comment.Site != "" {
		class += " comment-site"
	}
	escape := template.HTMLEscapeString
	out.WriteString(`<li class="` + class + `" id="comment-` + escape(comment.ID) + `" data-comment="` +
		escape(comment.ID) + `"`)
	if comment.Parent != "" {
		out.WriteString(` data-parent="` + escape(comment.Parent) + `"`)
	}
	out.WriteString(`><article>`)
	if comment.Deleted {
		out.WriteString(`<p class="comment-deleted">` + escape(texts.t["comments.gone"]) + `</p>`)
	} else {
		out.WriteString(`<p class="comment-meta"><span class="comment-name">` + escape(comment.Name) + `</span>`)
		if comment.Site != "" {
			out.WriteString(` <span class="comment-mark">` + escape(texts.t["comments.site"]) + `</span>`)
		}
		date := comment.At.Format("2006-01-02")
		if texts.formats != nil {
			date = texts.formats.Date("long", comment.At)
		}
		out.WriteString(` <time datetime="` + comment.At.UTC().Format(time.RFC3339) + `">` + escape(date) +
			`</time></p><div class="comment-text">` + commentHTML(comment.Text) + `</div>`)
	}
	out.WriteString(`</article>`)
	if len(replies) > 0 {
		out.WriteString(`<ol class="comment-replies">`)
		for _, reply := range replies {
			s.writeComment(out, texts, reply, nil)
		}
		out.WriteString(`</ol>`)
	}
	out.WriteString(`</li>`)
}

// commentHTML is the text of a comment as HTML: paragraphs at empty lines, lines kept, the addresses of the web as
// links that search engines do not follow, everything else escaped.
func commentHTML(text string) string {
	var out strings.Builder
	for _, paragraph := range strings.Split(text, "\n\n") {
		out.WriteString("<p>")
		for i, line := range strings.Split(paragraph, "\n") {
			if i > 0 {
				out.WriteString("<br>")
			}
			last := 0
			for _, at := range webAddress.FindAllStringIndex(line, -1) {
				out.WriteString(template.HTMLEscapeString(line[last:at[0]]))
				address := line[at[0]:at[1]]
				out.WriteString(`<a href="` + template.HTMLEscapeString(address) +
					`" rel="ugc nofollow noopener">` + template.HTMLEscapeString(address) + `</a>`)
				last = at[1]
			}
			out.WriteString(template.HTMLEscapeString(line[last:]))
		}
		out.WriteString("</p>")
	}
	return out.String()
}
