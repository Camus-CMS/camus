package admin

import (
	"context"
	"slices"
	"time"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/visitor"
)

// The check of the comments by the AI service (see "Comments" in docs/SITES.md): a site that names the function
// comments among those of the AI service (ai: [comments]) has the editorial server give every new comment to the
// service, within CheckEvery of its coming in, with the address of its page, the house rules, the name and the text;
// never the address of its writer, their account or their network address. What the answer does, the site says
// (comments.check, see visitor.Service.ApplyCheck). Each site's checks count as the requests of one person against the
// daily limit of the service (ai.daily_limit), so that a flood of comments costs no more than that; a check that fails
// leaves the comment as it is, for the moderators.

// CheckEvery is how often the editorial server looks for new comments to check, on the sites that ask for it alone.
const CheckEvery = 15 * time.Second

// CheckComments has the AI service check the new comments of every site that asks for it, each once; one check at a
// time, so that the loop of the checks and that of the e-mails (TellOfComments) never ask twice about a comment.
func (a *API) CheckComments(ctx context.Context) {
	if a.Visitors == nil || a.AI == nil {
		return
	}
	a.commentChecks.Lock()
	defer a.commentChecks.Unlock()
	for _, st := range a.sites().Sites() {
		if !st.ChecksComments() || !slices.Contains(a.aiFunctions(st), ai.Comments) {
			continue
		}
		news, err := a.Visitors.NewComments(ctx, st)
		if err != nil {
			a.Log.WarnContext(ctx, "comments: the new comments could not be read", "site", st.Name, "err", err)
			continue
		}
		for _, comment := range news {
			if comment.Check == nil && comment.Site == "" && !comment.Deleted &&
				comment.State != visitor.CommentRefused {
				a.checkComment(ctx, st, comment)
			}
		}
	}
}

// checkComment asks the AI service about a comment and keeps the answer, or that there was none.
func (a *API) checkComment(ctx context.Context, st *site.Site, comment visitor.Comment) {
	use := ai.Use{User: "comments@" + st.Name, Function: ai.Comments, Site: st.Name, Path: comment.Page}
	in := ai.CommentInput{Page: comment.Page, Rules: st.Comments.Rules, Name: comment.Name, Text: comment.Text}
	check := visitor.CommentCheck{Verdict: visitor.CheckFailed, At: time.Now().UTC()}
	verdict, err := a.AI.CheckComment(ctx, use, in, st.Language())
	if err != nil {
		a.Log.WarnContext(ctx, "comments: the AI service did not check a comment", "site", st.Name,
			"page", comment.Page, "err", err)
	} else {
		check.Verdict, check.Why, check.Model = verdict.Verdict, verdict.Why, verdict.Model
	}
	if _, err := a.Visitors.ApplyCheck(ctx, st, comment.Page, comment.ID, check); err != nil {
		a.Log.WarnContext(ctx, "comments: the answer of the AI service was not kept", "site", st.Name, "err", err)
	}
}
