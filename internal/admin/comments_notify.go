package admin

import (
	"context"
	"net/mail"
	"slices"
	"strconv"
	"strings"

	camusmail "github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/usersettings"
	"github.com/camus-cms/camus/internal/visitor"
)

// What the people who moderate the comments of the visitors hear of them (see visitor/comments.go): whoever moderates
// a site (see site.Site.Moderates) gets an e-mail of the kind usersettings.MailComments with the new comments that wait
// for them, and one with the comments visitors reported, at once or collected once a day as they chose; the addresses
// the site names (comments.notify) get them as well. The live servers note every new comment and report in the store;
// the editorial server looks for them once a minute, on the sites with comments alone, so that a server without them
// reads nothing (see Server and TellOfComments). Where the AI service checks the comments of a site, it checks the new
// ones first (see CheckComments), so that a comment it refused as spam waits for nobody, and the e-mail says what the
// service found.

// commentsShown is how many comments an e-mail names; it counts the others.
const commentsShown = 10

// TellOfComments tells of the new comments of every site with comments that wait for the people who moderate, each
// once, and of the new reports of the visitors; comments that show at once (the modes first and none) or were refused
// are noted as told without an e-mail.
func (a *API) TellOfComments(ctx context.Context) {
	if a.Visitors == nil {
		return
	}
	a.CheckComments(ctx)
	for _, st := range a.sites().Sites() {
		if st.Comments == nil {
			continue
		}
		a.tellOfNewComments(ctx, st)
		a.tellOfReports(ctx, st)
	}
}

// tellOfNewComments tells the plugins of the site that hear of comments of its new comments, and the people who
// moderate of those that wait. A comment waits for a plugin of the site that has not told its manifest yet, a few
// minutes at most (see waitsForPlugins). A plugin answers in its own time, so that a comment it refuses as spam may
// still be in the e-mail.
func (a *API) tellOfNewComments(ctx context.Context, st *site.Site) {
	news, err := a.Visitors.NewComments(ctx, st)
	if err != nil {
		a.Log.WarnContext(ctx, "comments: the new comments could not be read", "site", st.Name, "err", err)
		return
	}
	var waiting, told []visitor.Comment
	for _, comment := range news {
		if a.waitsForPlugins(ctx, st, comment) {
			continue
		}
		told = append(told, comment)
		if comment.State == visitor.CommentWaiting {
			waiting = append(waiting, comment)
		}
	}
	if len(waiting) > 0 && a.Mail != nil {
		a.tellModerators(ctx, st, waiting, "comments")
	}
	for _, comment := range told {
		if err := a.Visitors.Told(ctx, st, comment); err != nil {
			a.Log.WarnContext(ctx, "comments: a new comment stays new", "site", st.Name, "err", err)
		}
	}
}

// tellOfReports tells of the comments of a site with new reports that nobody decided about yet.
func (a *API) tellOfReports(ctx context.Context, st *site.Site) {
	reported, err := a.Visitors.NewReports(ctx, st)
	if err != nil {
		a.Log.WarnContext(ctx, "comments: the new reports could not be read", "site", st.Name, "err", err)
		return
	}
	var open []visitor.Comment
	for _, comment := range reported {
		if len(comment.Reports) > 0 {
			open = append(open, comment)
		}
	}
	if len(open) > 0 && a.Mail != nil {
		a.tellModerators(ctx, st, open, "comments.reported")
	}
	for _, comment := range reported {
		if err := a.Visitors.ToldOfReports(ctx, st, comment); err != nil {
			a.Log.WarnContext(ctx, "comments: a report stays new", "site", st.Name, "err", err)
		}
	}
}

// tellModerators sends the e-mail of comments of a site to whoever moderates it and to its addresses: those that wait
// (texts "comments"), or those reported (texts "comments.reported"), each with what the AI service found and the
// reports. A person hears only of the comments on pages they see: a page in a hidden part of the site they are not one
// of has no comments for them, as in the list of the comments (see listComments). The addresses of the site, which
// whoever defines it names, hear of all of them.
func (a *API) tellModerators(ctx context.Context, st *site.Site, comments []visitor.Comment, texts string) {
	title := siteTitle(st)
	fragment := "#/comments/" + st.Name
	if texts == "comments.reported" {
		fragment += "?show=reported"
	}
	composeOf := func(comments []visitor.Comment) func(lang string) (string, string) {
		return func(lang string) (string, string) {
			return a.composeComments(lang, title, a.link(fragment), comments, texts)
		}
	}
	for _, person := range a.addressees(ctx) {
		if !st.Moderates(person.who) {
			continue
		}
		seen := slices.DeleteFunc(slices.Clone(comments), func(comment visitor.Comment) bool {
			return !st.SeesAddress(person.who, comment.Page)
		})
		if len(seen) > 0 {
			a.tell(ctx, person, usersettings.MailComments, composeOf(seen))
		}
	}
	if st.Comments == nil || len(st.Comments.Notify) == 0 {
		return
	}
	lang := st.Language()
	if lang == "" {
		lang = "en"
	}
	subject, text := composeOf(comments)(lang)
	for _, address := range st.Comments.Notify {
		a.Mail.Add(ctx, camusmail.Message{
			To: (&mail.Address{Address: address}).String(), Subject: subject,
			Text: text + a.notifyText(lang, "comments.footer", map[string]string{"site": title}),
			Kind: mailKinds[usersettings.MailComments],
		})
	}
}

// composeComments is the subject and the text of an e-mail of comments in a language (see tellModerators), the site
// named by its title, link the address of the comments in the editorial UI.
func (a *API) composeComments(
	lang, title, link string, comments []visitor.Comment, texts string,
) (subject, text string) {
	var lines strings.Builder
	for i, comment := range comments {
		if i == commentsShown {
			lines.WriteString("\n" + a.notifyText(lang, "comments.more",
				map[string]string{"n": strconv.Itoa(len(comments) - commentsShown)}))
			break
		}
		lines.WriteString("\n" + a.notifyText(lang, "comments.item", map[string]string{
			"name": comment.Name, "page": comment.Page, "text": shortened(comment.Text, 200),
		}))
		if check := comment.Check; check != nil && check.Verdict != visitor.CheckFailed && check.Why != "" {
			lines.WriteString(a.notifyText(lang, "comments.check", map[string]string{"why": check.Why}))
		}
		for _, report := range comment.Reports {
			line := a.notifyText(lang, "comments.report."+report.Reason, nil)
			if report.Text != "" {
				line += ": " + shortened(report.Text, 200)
			}
			lines.WriteString(a.notifyText(lang, "comments.report", map[string]string{"report": line}))
		}
		if len(comment.Reports) > 0 && comment.State == visitor.CommentWaiting {
			lines.WriteString(a.notifyText(lang, "comments.takenback", nil))
		}
	}
	params := map[string]string{"site": title, "comments": lines.String(), "link": link}
	return a.notifyPlural(lang, texts+".subj", len(comments), params),
		a.notifyPlural(lang, texts+".text", len(comments), params)
}

// shortened is a text in one line of at most limit letters.
func shortened(text string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > limit {
		runes = append(runes[:limit-1], '…')
	}
	return string(runes)
}

// siteTitle is how the e-mails name a site: its title, else its name.
func siteTitle(st *site.Site) string {
	if st.Title != "" {
		return st.Title
	}
	return st.Name
}
