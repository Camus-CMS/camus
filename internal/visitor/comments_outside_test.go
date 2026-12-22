package visitor

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/site"
)

// A plugin that takes a new comment for spam refuses it, once for each plugin; one that finds it fitting changes
// nothing but what the people who moderate see. A comment somebody decided about, one that visitors reported, and a
// reply of the site stay as they are.
func TestAPluginRefusesSpam(t *testing.T) {
	fx := newFixture(t)
	fx.withComments(site.Comments{Types: []string{"article"}})
	demo := fx.sites["demo.example"]
	ctx := context.Background()
	session := fx.signedIn("ada@example.org", "Ada")
	_, spam := fx.write(url.Values{"text": {"Buy pills"}}, session)
	_, decided := fx.write(url.Values{"text": {"Fine."}}, session)

	comment, changed, err := fx.service.ApplyVerdict(ctx, demo, commentPage, spam.ID,
		PluginVerdict{Plugin: "nice", Verdict: CheckFits})
	if err != nil || changed || comment.State != CommentWaiting || len(comment.Verdicts) != 1 {
		t.Fatalf("a verdict that fits: %+v %v %v", comment, changed, err)
	}
	comment, changed, err = fx.service.ApplyVerdict(ctx, demo, commentPage, spam.ID,
		PluginVerdict{Plugin: "guard", Verdict: CheckSpam, Why: "Sells pills"})
	if err != nil || !changed || comment.State != CommentRefused || comment.Reason != ReasonSpam ||
		comment.DecidedBy != PluginDecider+"guard" || comment.Until.IsZero() || len(comment.Verdicts) != 2 ||
		comment.Verdicts[1].Why != "Sells pills" || comment.Verdicts[1].At.IsZero() {
		t.Fatalf("a verdict of spam: %+v %v %v", comment, changed, err)
	}
	if again, changed, err := fx.service.ApplyVerdict(ctx, demo, commentPage, spam.ID,
		PluginVerdict{Plugin: "guard", Verdict: CheckSpam}); err != nil || changed || len(again.Verdicts) != 2 {
		t.Errorf("the same plugin again: %+v %v %v", again, changed, err)
	}
	if _, _, err := fx.service.ApplyVerdict(ctx, demo, commentPage, spam.ID,
		PluginVerdict{Plugin: "odd", Verdict: "rules"}); err == nil {
		t.Error("a verdict Camus does not know is kept")
	}

	if _, err := fx.service.Moderate(moderatorRequest(), "rosa", demo, commentPage, decided.ID, CommentShown,
		""); err != nil {
		t.Fatal(err)
	}
	comment, changed, err = fx.service.ApplyVerdict(ctx, demo, commentPage, decided.ID,
		PluginVerdict{Plugin: "guard", Verdict: CheckSpam})
	if err != nil || changed || comment.State != CommentShown || comment.DecidedBy != "rosa" {
		t.Errorf("a comment a moderator approved: %+v %v %v", comment, changed, err)
	}
	reply, err := fx.service.ReplyAsSite(moderatorRequest(), "rosa", "Rosa", demo, commentPage, decided.ID, "Thanks!")
	if err != nil {
		t.Fatal(err)
	}
	if comment, changed, err := fx.service.ApplyVerdict(ctx, demo, commentPage, reply.ID,
		PluginVerdict{Plugin: "guard", Verdict: CheckSpam}); err != nil || changed || len(comment.Verdicts) != 0 {
		t.Errorf("a reply of the site: %+v %v %v", comment, changed, err)
	}
}

// commentsJSON is what /-/comments.json answers for the page at address.
func (fx *fixture) commentsJSON(query string) (int, http.Header, jsonComments) {
	fx.t.Helper()
	fx.pass(2 * listFor)
	w := fx.do("GET", "https://demo.example/-/comments.json?"+query, nil)
	var answer jsonComments
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
			fx.t.Fatalf("the comments as JSON: %s", w.Body)
		}
	}
	return w.Code, w.Header(), answer
}

// The comments a page shows, as JSON for a frontend of its own, on any origin: the threads with their replies, the
// oldest first, by parts of 100 threads, the newest part first; neither the addresses of the writers nor what waits; a deleted comment with
// replies below it without its name and text. A page that takes no comments is not found.
func TestTheCommentsOfAPageAsJSON(t *testing.T) {
	fx := newFixture(t)
	fx.withComments(site.Comments{Types: []string{"article"}, Moderation: site.ModerationNone, CloseAfter: 30})
	demo := fx.sites["demo.example"]
	session := fx.signedIn("ada@example.org", "Ada")
	page := "page=" + url.QueryEscape(commentPage)
	if code, header, answer := fx.commentsJSON(page); code != http.StatusOK || answer.Count != 0 ||
		answer.Comments == nil || !answer.Open || answer.Closes == nil || answer.Parts != 1 ||
		header.Get("Access-Control-Allow-Origin") != "*" || !strings.Contains(header.Get("Cache-Control"), "public") {
		t.Fatalf("a page without comments yet: %d %v %+v", code, header, answer)
	}
	_, first := fx.write(url.Values{"text": {"First <b>bold</b>"}}, session)
	_, second := fx.write(url.Values{"text": {"Second."}}, session)
	_, answer := fx.write(url.Values{"text": {"An answer."}, "parent": {first.ID}}, session)
	fx.write(url.Values{"name": {"Guest"}, "email": {"guest@example.org"}, "text": {"Unconfirmed."}})
	if _, err := fx.service.ReplyAsSite(moderatorRequest(), "rosa", "Rosa", demo, commentPage, first.ID,
		"Thanks!"); err != nil {
		t.Fatal(err)
	}
	if err := fx.service.DeleteComment(context.Background(), demo, commentPage, first.ID); err != nil {
		t.Fatal(err)
	}

	code, _, got := fx.commentsJSON(page + "&part=1")
	if code != http.StatusOK || got.Page != commentPage || got.Language != "en" || got.Count != 4 ||
		len(got.Comments) != 2 || got.Comments[1].ID != second.ID || got.Comments[1].Name != "Ada" ||
		got.Closes.Location() != time.UTC {
		t.Fatalf("the comments: %d %+v", code, got)
	}
	thread := got.Comments[0]
	if thread.ID != first.ID || !thread.Deleted || thread.Name != "" || thread.Text != "" || len(thread.Replies) != 2 ||
		thread.Replies[0].ID != answer.ID || thread.Replies[0].Text != "An answer." || !thread.Replies[1].Site ||
		thread.Replies[1].Name != "Rosa" {
		t.Errorf("a deleted comment with its replies: %+v", thread)
	}
	raw := fx.do("GET", "https://demo.example/-/comments.json?"+page, nil).Body.String()
	for _, hidden := range []string{"ada@example.org", "guest@example.org", "Unconfirmed", "account"} {
		if strings.Contains(raw, hidden) {
			t.Errorf("the JSON tells %q: %s", hidden, raw)
		}
	}

	for i := range commentThreads {
		if err := fx.store.AddComment(context.Background(), "demo", Comment{
			ID: fmt.Sprintf("20200101T%06dZ-0000abcd", i), Page: commentPage, Lang: "en",
			At: time.Date(2020, 1, 1, 0, 0, i, 0, time.UTC), Name: "Old", Text: "Old.", State: CommentShown,
		}, CommentLimits{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, newest := fx.commentsJSON(page); newest.Parts != 2 || newest.Part != 1 ||
		len(newest.Comments) != commentThreads || newest.Comments[commentThreads-1].ID != second.ID ||
		newest.Comments[0].ID != "20200101T000002Z-0000abcd" {
		t.Errorf("the newest part: %d of %d, %d threads", newest.Part, newest.Parts, len(newest.Comments))
	}
	if _, _, earlier := fx.commentsJSON(page + "&part=2"); earlier.Part != 2 || len(earlier.Comments) != 2 ||
		earlier.Comments[0].ID != "20200101T000000Z-0000abcd" {
		t.Errorf("the earlier part: %d, %d threads", earlier.Part, len(earlier.Comments))
	}

	for _, query := range []string{"page=%2Fnews%2Fother", "", "page=" + url.QueryEscape(commentPage+"?x")} {
		if code, header, _ := fx.commentsJSON(query); code != http.StatusNotFound ||
			header.Get("Content-Type") != "application/json; charset=utf-8" {
			t.Errorf("%q: %d %v", query, code, header)
		}
	}
	demo.Comments.Types = []string{"event"}
	if code, _, _ := fx.commentsJSON(page); code != http.StatusNotFound {
		t.Errorf("a page whose type takes no comments: %d", code)
	}
}

// The comments of a page from another site, which its import takes along: they show, as decided by the import, in
// threads of one level, the writers with an address approved; an import that comes again takes none twice; a comment
// without a text is left, and its replies begin threads of their own.
func TestAnImportKeepsTheCommentsOfAPage(t *testing.T) {
	fx := newFixture(t)
	fx.withComments(site.Comments{Types: []string{"article"}, Moderation: site.ModerationFirst})
	demo := fx.sites["demo.example"]
	ctx := context.Background()
	at := time.Date(2024, 5, 12, 14, 0, 0, 0, time.UTC)
	imported := []ImportedComment{
		{Key: "/hello#1", At: at, Name: "  Ada \n Gardener ", Email: "Ada@Example.org", Text: "Lovely!\n\nSeeds?"},
		{Key: "/hello#2", Parent: "/hello#1", At: at.Add(time.Hour), Name: "Anna", Text: "Yes, in June."},
		{Key: "/hello#4", Parent: "/hello#2", At: at.Add(2 * time.Hour), Name: "", Text: "Me too."},
		{Key: "/hello#5", At: at.Add(3 * time.Hour), Name: "Empty", Text: "  "},
		{Key: "/hello#6", Parent: "/hello#5", At: at.Add(4 * time.Hour), Name: "Cleo", Text: "Orphan."},
	}
	taken, err := fx.service.ImportComments(ctx, demo, commentPage, "en", imported, true)
	if err != nil || taken != 4 {
		t.Fatalf("taken %d: %v", taken, err)
	}
	if again, err := fx.service.ImportComments(ctx, demo, commentPage, "en", imported, true); err != nil || again != 0 {
		t.Errorf("the same import again took %d: %v", again, err)
	}
	shown := fx.siteComments(CommentShown)
	byText := map[string]Comment{}
	for _, comment := range shown {
		byText[comment.Text] = comment
	}
	first, second, third, orphan := byText["Lovely!\n\nSeeds?"], byText["Yes, in June."], byText["Me too."],
		byText["Orphan."]
	if len(shown) != 4 || first.Name != "Ada Gardener" || first.Email != "ada@example.org" || !first.At.Equal(at) ||
		first.DecidedBy != ImportDecider || first.Parent != "" || !strings.HasPrefix(first.ID, "20240512T140000Z-") {
		t.Fatalf("the comments: %+v", shown)
	}
	if second.Parent != first.ID || second.Answers != "" || third.Parent != first.ID || third.Answers != second.ID ||
		third.Name != "Anonymous" || orphan.Parent != "" {
		t.Errorf("the threads: %+v %+v %+v", second, third, orphan)
	}
	if news, _ := fx.service.NewComments(ctx, demo); len(news) != 0 {
		t.Errorf("the people who moderate hear of imported comments: %+v", news)
	}
	if !strings.Contains(fx.shownList(), "Lovely!") {
		t.Error("the list of the page does not show them")
	}
	if approved, err := fx.store.Approved(ctx, "demo", "email:ada@example.org"); err != nil || !approved {
		t.Errorf("the writer of an imported comment is approved: %v %v", approved, err)
	}
	if approved, _ := fx.store.Approved(ctx, "demo", "email:"); approved {
		t.Error("a writer without an address is approved")
	}
}

// The comments of an import by somebody who does not moderate the comments of the site wait for those who do, who
// hear of them as of any: the export says what its sender likes, and its writers are approved by nobody.
func TestAnImportBySomebodyWhoDoesNotModerateLeavesTheCommentsWaiting(t *testing.T) {
	fx := newFixture(t)
	fx.withComments(site.Comments{Types: []string{"article"}, Moderation: site.ModerationFirst})
	demo := fx.sites["demo.example"]
	ctx := context.Background()
	at := time.Date(2024, 5, 12, 14, 0, 0, 0, time.UTC)
	imported := []ImportedComment{
		{Key: "/hello#1", At: at, Name: "Ada", Email: "ada@example.org", Text: "Lovely!"},
		{Key: "/hello#2", Parent: "/hello#1", At: at.Add(time.Hour), Name: "Anna", Text: "Yes, in June."},
	}
	taken, err := fx.service.ImportComments(ctx, demo, commentPage, "en", imported, false)
	if err != nil || taken != 2 {
		t.Fatalf("taken %d: %v", taken, err)
	}
	if shown := fx.siteComments(CommentShown); len(shown) != 0 {
		t.Errorf("imported comments show without a moderator: %+v", shown)
	}
	waiting := fx.siteComments(CommentWaiting)
	if len(waiting) != 2 || waiting[0].DecidedBy != "" || waiting[1].DecidedBy != "" {
		t.Fatalf("the comments do not wait, undecided: %+v", waiting)
	}
	if news, _ := fx.service.NewComments(ctx, demo); len(news) != 2 {
		t.Errorf("the people who moderate do not hear of them: %+v", news)
	}
	if strings.Contains(fx.shownList(), "Lovely!") {
		t.Error("the list of the page shows them")
	}
	if approved, err := fx.store.Approved(ctx, "demo", "email:ada@example.org"); err != nil || approved {
		t.Errorf("the writer of a comment that waits is approved: %v %v", approved, err)
	}
}
