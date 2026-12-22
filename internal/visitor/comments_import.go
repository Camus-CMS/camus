package visitor

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/camus-cms/camus/internal/site"
)

// The comments of a page from another system, which an import of a site takes along (see internal/siteimport and
// "Coming from WordPress" in docs/EDITORIAL.md), with their names, times and the addresses of their writers, so that a
// moderator finds the comments of a writer who asks for them to go. Threads of any depth become threads of one level,
// a reply to a reply answering it (Comment.Answers). An import that comes again takes each comment once: its ID is made
// of its time and of what tells it apart on the old site.
//
// The export is what the editor who imports it sent, and an editor may write one: what the comments say, who wrote
// them and that the old site showed them. So only an import by somebody who moderates the comments of the site
// (site.Site.Moderates) decides about them: there they show, as decided by the import (ImportDecider), and nobody hears
// of them, neither the people who moderate, nor the AI service, nor the plugins. An import by anybody else brings them
// in as comments that wait, which the people who moderate hear of and decide about as of those the visitors write.

// ImportDecider is who decided about an imported comment: the import, which took it as the old site showed it.
const ImportDecider = "import"

// ImportedComment is a comment of a page from another system (see ImportComments).
type ImportedComment struct {
	Key    string // what tells it apart on the old site, the same each time the import comes
	Parent string // the Key of the comment it answers ("": none)
	At     time.Time
	Name   string
	Email  string // where the old site kept one
	Text   string // plain text
}

// ImportComments keeps the comments of the page at the address page of the site, the oldest first: taken is how many
// it kept; one that is there already, or has no text, it leaves. moderated says whether whoever imports them
// moderates the comments of the site: then they show, and a writer with an address counts as one with an approved
// comment (the mode first); else they wait for the people who moderate, and approve nobody.
func (s *Service) ImportComments(
	ctx context.Context, st *site.Site, page, lang string, comments []ImportedComment, moderated bool,
) (taken int, err error) {
	if s.cfg.Comments == nil {
		return 0, ErrNotFound
	}
	now := s.cfg.Now().UTC()
	ids, roots := map[string]string{}, map[string]string{} // the key of a comment → its ID, its thread's
	for _, imported := range comments {
		at := imported.At.UTC()
		if at.IsZero() {
			at = now
		}
		key := hashOf(st.Name+"\x00"+page+"\x00"+imported.Key, 8)
		comment := Comment{
			ID: at.Format("20060102T150405Z") + "-" + key, Page: page, Lang: lang, At: at,
			Name:  cutRunes(strings.Join(strings.Fields(imported.Name), " "), maxCommentName),
			Text:  cutRunes(cleanCommentText(imported.Text), maxCommentText),
			State: CommentWaiting,
		}
		if moderated {
			comment.State, comment.DecidedBy, comment.DecidedAt = CommentShown, ImportDecider, now
		}
		if email := NormalizeEmail(imported.Email); validEmail(email) {
			comment.Email = email
		}
		if comment.Name == "" {
			comment.Name = s.text(s.language(lang), "comments.anonymous")
		}
		if comment.Text == "" {
			continue // its replies begin threads of their own
		}
		ids[imported.Key] = comment.ID
		roots[imported.Key] = comment.ID
		if parent, ok := ids[imported.Parent]; ok && imported.Parent != "" {
			comment.Parent = roots[imported.Parent]
			roots[imported.Key] = comment.Parent
			if parent != comment.Parent {
				comment.Answers = parent
			}
		}
		switch err := s.cfg.Comments.AddComment(ctx, st.Name, comment, CommentLimits{}); {
		case errors.Is(err, ErrExists):
			continue
		case err != nil:
			return taken, err
		}
		taken++
		if writer := comment.Writer(); writer != "" && moderated {
			if err := s.cfg.Comments.Approve(ctx, st.Name, writer); err != nil {
				return taken, err
			}
		}
	}
	if taken > 0 {
		s.forgetList(st, page)
		s.cfg.Log.InfoContext(ctx, "comments imported", "site", st.Name, "page", page, "comments", taken,
			"waiting", !moderated)
	}
	return taken, nil
}

// cutRunes is text cut to at most limit characters.
func cutRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}
