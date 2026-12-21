package render

import (
	"html"
	"html/template"
	"net/url"
	"strings"

	"github.com/camus-cms/camus/internal/model"
)

// The comments of the visitors below the pages (see package visitor and "Comments" in docs/SITES.md). The block a
// theme shows below a page is made here, the same for every visitor, so that a release keeps the page like any
// other: its heading, the place where the live server puts the comments that show (CommentsMarker, see
// pipeline.Comments) and, while the page takes comments, the form to write one with its script, which asks the live
// server what depends on the visitor.

// CommentsMarker begins the place the block keeps for the comments that show: <!--camus:comments <address> <lang>-->,
// the public address of the page (escaped as in a query) and its language.
const CommentsMarker = "<!--camus:comments "

// commentFunctions is where the functions of the comments are, below the prefix of a site (visitor.CommentFunction).
const commentFunctions = "comments/"

// Comments is the block of the comments of the visitors below the page shown, where its site takes comments on its
// type (site.Comments) and the page does not switch them off (its metadata comments); "" otherwise. While the page
// takes comments it holds the form, which goes to the page itself; once the days of the site are over the page
// changes (see Env.bound) and shows the comments without the form. The full view of a type shows it where the theme
// wants it, below the text:
//
//	{{.Env.Comments}}
//
// The preview of the editorial UI and the audit server show the block with a note in place of the form: comments are
// written on the live site.
func (e *Env) Comments() template.HTML {
	page := e.shownPage
	if page == nil || e.Site == nil || e.Site.Comments == nil {
		return ""
	}
	address, ok := e.Site.PublicPath(page.Path)
	if !ok {
		return ""
	}
	setting, _ := page.Meta["comments"].(string)
	date, _, _ := model.ParseTime(page.Meta["date"], e.Site.Location())
	shown, open, closes := e.Site.CommentsOn(page.Type, setting, date, e.clock())
	if !shown {
		return ""
	}
	if !closes.IsZero() {
		e.bound(closes)
	}
	esc, lang := html.EscapeString, e.language()
	functions := e.Site.FunctionPath(commentFunctions)
	elsewhere := e.linkBase != "" || e.r != nil && e.r.VisitorsElsewhere
	var out strings.Builder
	out.WriteString(`<section class="comments" id="comments" aria-labelledby="comments-title"`)
	if !elsewhere { // what the script needs: the page, its language, where it asks and where it posts
		out.WriteString(` data-comments="` + esc(address) + `" data-lang="` + esc(lang) + `" data-state="` +
			esc(functions) + `state" data-action="` + esc(e.href(address)) + `?comment"`)
	}
	out.WriteString(`>`)
	out.WriteString(`<h2 id="comments-title">` + esc(e.T("Comments")) + `</h2>`)
	out.WriteString(CommentsMarker + url.QueryEscape(address) + " " + url.QueryEscape(lang) + "-->")
	switch {
	case !open:
		out.WriteString(`<p class="comments-closed">` + esc(e.T("Comments on this page are closed.")) + `</p>`)
	case elsewhere:
		out.WriteString(`<p class="comments-note">` + esc(e.T("Comments are written on the live site.")) + `</p>`)
	default:
		e.commentForm(&out, address)
	}
	// the notices of the script: what became of a comment, the button of a link of an e-mail
	out.WriteString(`<div class="comment-notice" role="status"></div>`)
	if !elsewhere { // also where the form is closed: the links of the e-mails confirm and delete there as well
		out.WriteString(`<script src="` + esc(functions) + `comments.js" defer></script>`)
	}
	out.WriteString(`</section>`)
	return template.HTML(out.String()) //nolint:gosec // G203: made of escaped texts
}

// commentForm writes the form to write a comment: hidden until its script asked the live server who writes, and with
// the rules of the site above its button.
func (e *Env) commentForm(out *strings.Builder, address string) {
	esc := html.EscapeString
	out.WriteString(`<form class="comment-form" method="post" action="` + esc(e.href(address)) + `?comment" hidden>`)
	out.WriteString(`<h3 class="comment-form-title">` + esc(e.T("Write a comment")) + `</h3>`)
	out.WriteString(`<p class="comment-as" hidden></p>`)
	out.WriteString(`<input type="hidden" name="parent" value="">`)
	out.WriteString(`<p class="comment-field comment-guest"><label for="comment-name">` + esc(e.T("Name")) +
		`</label> <input id="comment-name" name="name" maxlength="80" autocomplete="name" required></p>`)
	out.WriteString(`<p class="comment-field comment-guest comment-email"><label for="comment-email">` +
		esc(e.T("E-mail")) + `</label> <input id="comment-email" name="email" type="email" autocomplete="email" ` +
		`aria-describedby="comment-email-help" required> <small id="comment-email-help">` +
		esc(e.T("Not shown. We send you a link to confirm your comment.")) + `</small></p>`)
	out.WriteString(`<p class="comment-field"><label for="comment-text">` + esc(e.T("Comment")) +
		`</label> <textarea id="comment-text" name="text" rows="5" maxlength="5000" required></textarea></p>`)
	out.WriteString(`<p class="comment-field comment-notify"><label><input type="checkbox" name="notify" ` +
		`value="1"> ` + esc(e.T("Tell me of replies by e-mail")) + `</label></p>`)
	out.WriteString(`<p class="comment-field comment-guest comment-remember"><label><input type="checkbox" ` +
		`name="remember" value="1"> ` +
		esc(e.T("Remember my name and address in this browser")) + `</label></p>`)
	// a field people leave empty and programs fill in (visitor.Service.human), and the proof of work
	out.WriteString(`<p class="comment-website" aria-hidden="true" hidden><label>Website <input name="website" ` +
		`tabindex="-1" autocomplete="off"></label></p><input type="hidden" name="form" value="">` +
		`<input type="hidden" name="pow" value="">`)
	if rules := strings.TrimSpace(e.Site.Comments.Rules); rules != "" {
		out.WriteString(`<p class="comment-rules">` + esc(rules) + `</p>`)
	}
	out.WriteString(`<p class="comment-problem" role="alert" hidden></p>`)
	out.WriteString(`<p class="comment-actions"><button type="submit">` + esc(e.T("Send comment")) +
		`</button></p></form>`)
}
