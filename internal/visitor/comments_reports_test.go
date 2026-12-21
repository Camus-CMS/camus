package visitor

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/site"
)

// report posts the report of a visitor about a comment, as the script of the comments does.
func (fx *fixture) report(id, reason string, cookies ...*http.Cookie) (int, commentReply) {
	fx.t.Helper()
	return fx.write(url.Values{"do": {"report"}, "id": {id}, "reason": {reason}, "text": {"It sells watches."}},
		cookies...)
}

// Visitors report a comment that shows, each once, and the people who moderate hear of every report; the third
// visitor takes the comment back to waiting, and a decision ends its reports. A bot is answered as if its report had
// counted; a reply of the editorial team cannot be reported, nor can a comment that is not there.
func TestVisitorsReportAComment(t *testing.T) {
	fx := newFixture(t)
	fx.withComments(site.Comments{Types: []string{"article"}, Moderation: site.ModerationNone})
	demo, ctx := fx.sites["demo.example"], context.Background()
	ada, ben := fx.signedIn("ada@example.org", "Ada"), fx.signedIn("ben@example.org", "Ben")
	_, written := fx.write(url.Values{"text": {"Cheap watches at shop.example!"}}, ada)

	for range 2 {
		if code, reply := fx.report(written.ID, ReportSpam, ben); code != http.StatusOK ||
			reply.State != CommentReported || reply.Message == "" {
			t.Fatalf("a report: %d %+v", code, reply)
		}
	}
	kept, err := fx.store.Comment(ctx, "demo", commentPage, written.ID)
	if err != nil || kept.State != CommentShown || len(kept.Reports) != 1 || kept.Reports[0].Reason != ReportSpam ||
		kept.Reports[0].Text != "It sells watches." || len(kept.Reports[0].By) != 24 {
		t.Fatalf("a visitor who reports twice counts once: %+v %v", kept, err)
	}
	if told, err := fx.service.NewReports(ctx, demo); err != nil || len(told) != 1 || told[0].ID != written.ID {
		t.Fatalf("the people who moderate hear of the report: %+v %v", told, err)
	}
	if err := fx.service.ToldOfReports(ctx, demo, kept); err != nil {
		t.Fatal(err)
	}
	if code, reply := fx.write(url.Values{
		"do": {"report"}, "id": {written.ID}, "reason": {ReportRules}, "website": {"https://bot.example"},
	}); code != http.StatusOK || reply.State != CommentReported {
		t.Errorf("a bot is answered as if it counted: %d %+v", code, reply)
	}
	if code, reply := fx.write(url.Values{"do": {"report"}, "id": {written.ID}}); code !=
		http.StatusUnprocessableEntity || reply.Problems["reason"] == "" {
		t.Errorf("a report without a reason: %d %+v", code, reply)
	}

	fx.pass(15 * time.Minute) // a network reports five comments in a quarter of an hour
	cleo := fx.signedIn("cleo@example.org", "Cleo")
	fx.report(written.ID, ReportRules, cleo)
	if list := fx.shownList(); !strings.Contains(list, "Cheap watches") {
		t.Fatalf("two reports take a comment back:\n%s", list)
	}
	if code, _ := fx.report(written.ID, ReportUnlawful); code != http.StatusOK { // a guest, by the network
		t.Fatalf("the report of a guest: %d", code)
	}
	kept, _ = fx.store.Comment(ctx, "demo", commentPage, written.ID)
	if kept.State != CommentWaiting || len(kept.Reports) != 3 {
		t.Fatalf("three reports take a comment back: %+v", kept)
	}
	if list := fx.shownList(); strings.Contains(list, "Cheap watches") {
		t.Errorf("a comment taken back shows:\n%s", list)
	}
	if reported := fx.siteComments(CommentReported); len(reported) != 1 {
		t.Errorf("the reported comments: %+v", reported)
	}
	if told, _ := fx.service.NewReports(ctx, demo); len(told) != 1 {
		t.Errorf("the people who moderate hear of the reports after the first: %+v", told)
	}

	decided, err := fx.service.Moderate(moderatorRequest(), "rosa", demo, commentPage, written.ID, CommentShown, "")
	if err != nil || decided.State != CommentShown || len(decided.Reports) != 0 {
		t.Fatalf("a decision ends the reports: %+v %v", decided, err)
	}
	if reported := fx.siteComments(CommentReported); len(reported) != 0 {
		t.Errorf("a comment decided about stays reported: %+v", reported)
	}
	if told, _ := fx.service.NewReports(ctx, demo); len(told) != 0 {
		t.Errorf("the people who moderate hear of reports that ended: %+v", told)
	}

	fx.pass(15 * time.Minute)
	answer, err := fx.service.ReplyAsSite(moderatorRequest(), "rosa", "Rosa Editor", demo, commentPage, written.ID,
		"This is not allowed here.")
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := fx.report(answer.ID, ReportRules, ben); code != http.StatusOK {
		t.Errorf("the report of a reply of the editorial team: %d", code)
	}
	if kept, _ := fx.store.Comment(ctx, "demo", commentPage, answer.ID); len(kept.Reports) != 0 {
		t.Errorf("a reply of the editorial team was reported: %+v", kept)
	}
	if code, _ := fx.report("20261217T100000Z-nothing", ReportRules, ben); code != http.StatusNotFound {
		t.Errorf("the report of a comment that is not there: %d", code)
	}
	fx.addressless("visitor reports a comment")
}

// Whoever asks to hear of replies gets an e-mail when a reply to their comment shows, once per reply however often it
// is decided about, with a link that stops these e-mails; a reply that waits tells nobody, nor does a reply of the
// writer to themselves. Every comment taken counts in the statistics.
func TestRepliesAreToldByEmail(t *testing.T) {
	fx := newFixture(t)
	fx.withComments(site.Comments{Types: []string{"article"}, Moderation: site.ModerationFirst})
	demo := fx.sites["demo.example"]
	ada, ben := fx.signedIn("ada@example.org", "Ada"), fx.signedIn("ben@example.org", "Ben")
	moderate := func(id, state, reason string) {
		t.Helper()
		if _, err := fx.service.Moderate(moderatorRequest(), "rosa", demo, commentPage, id, state, reason); err != nil {
			t.Fatal(err)
		}
		fx.service.Wait()
	}

	_, top := fx.write(url.Values{"text": {"When does it start?"}, "notify": {"1"}}, ada)
	moderate(top.ID, CommentShown, "")
	if events := strings.Join(*fx.events, ","); !strings.Contains(events, "demo comment "+commentPage) {
		t.Errorf("the events: %s", events)
	}
	before := len(fx.outbox.Sent())
	_, reply := fx.write(url.Values{"text": {"At eight."}, "parent": {top.ID}}, ben)
	if reply.State != CommentWaiting || len(fx.outbox.Sent()) != before {
		t.Fatalf("a reply that waits tells: %+v %+v", reply, fx.outbox.Sent())
	}
	moderate(reply.ID, CommentShown, "")
	sent := fx.outbox.Sent()
	if len(sent) != before+1 {
		t.Fatalf("%d e-mails after the reply showed", len(sent)-before)
	}
	told := sent[len(sent)-1]
	if told.To != "ada@example.org" || !strings.HasPrefix(told.Subject, "Ben answered your comment") ||
		!strings.Contains(told.Text, "At eight.") || !strings.Contains(told.Text, "/news/hello#comment-"+reply.ID) {
		t.Errorf("the e-mail of the reply: %s\n%s", told.Subject, told.Text)
	}
	moderate(reply.ID, CommentRefused, ReasonRules)
	moderate(reply.ID, CommentShown, "")
	if len(fx.outbox.Sent()) != before+1 {
		t.Errorf("a reply approved again tells again: %+v", fx.outbox.Sent())
	}

	fx.write(url.Values{"text": {"Thanks!"}, "parent": {top.ID}}, ada)
	if len(fx.outbox.Sent()) != before+1 {
		t.Errorf("a writer is told of their own reply: %+v", fx.outbox.Sent())
	}
	// below the reply of Ben, who did not ask to hear of replies, and below the comment of Ada, who did
	for _, id := range []string{reply.ID, top.ID} {
		if _, err := fx.service.ReplyAsSite(moderatorRequest(), "rosa", "Rosa Editor", demo, commentPage, id,
			"Doors open at half past seven."); err != nil {
			t.Fatal(err)
		}
	}
	fx.service.Wait()
	sent = fx.outbox.Sent()
	if len(sent) != before+2 || !strings.Contains(sent[len(sent)-1].Text, "Rosa Editor (Editorial team)") {
		t.Fatalf("the replies of the editorial team: %+v", sent[before:])
	}

	stop := fx.commentLink("comment-stop")
	if code, stopped := fx.posted(url.Values{"do": {"stop"}, "token": {stop}}); code != http.StatusOK ||
		stopped.State != "stopped" || stopped.Message == "" {
		t.Fatalf("the link that stops the e-mails: %d %+v", code, stopped)
	}
	if code, _ := fx.posted(url.Values{"do": {"stop"}, "token": {"forged"}}); code != http.StatusGone {
		t.Errorf("a forged link: %d", code)
	}
	fx.write(url.Values{"text": {"See you there."}, "parent": {top.ID}}, ben)
	if len(fx.outbox.Sent()) != before+2 {
		t.Errorf("e-mails after the writer stopped them: %+v", fx.outbox.Sent()[before:])
	}
}

// The answer of the AI service counts once per comment. Spam is refused in every mode; where the service decides, a
// comment that fits and waits shows (unless its links keep it waiting), and in the mode none one that breaks the
// rules goes back to waiting. A comment a person decided about, a reply of the editorial team and every comment where
// the service only hints keep their state; a service that gave no answer changes nothing.
func TestTheCheckOfTheAIService(t *testing.T) {
	fx := newFixture(t)
	fx.withComments(site.Comments{Types: []string{"article"}, Moderation: site.ModerationAll})
	demo, ctx := fx.sites["demo.example"], context.Background()
	ada := fx.signedIn("ada@example.org", "Ada")
	write := func(text string) string {
		t.Helper()
		_, written := fx.write(url.Values{"text": {text}}, ada)
		return written.ID
	}
	apply := func(id, verdict string) Comment {
		t.Helper()
		comment, err := fx.service.ApplyCheck(ctx, demo, commentPage, id, CommentCheck{
			Verdict: verdict, Why: "Because.", Model: "m", At: fx.cfg.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return comment
	}

	hinted := write("Fine words.")
	if got := apply(hinted, CheckFits); got.State != CommentWaiting || got.Check == nil || got.Check.Why != "Because." {
		t.Errorf("a comment that fits where the service hints: %+v", got)
	}
	if got := apply(hinted, CheckSpam); got.State != CommentWaiting || got.Check.Verdict != CheckFits {
		t.Errorf("a second answer counts: %+v", got)
	}
	if got := apply(write("Cheap watches."), CheckSpam); got.State != CommentRefused || got.Reason != ReasonSpam ||
		got.DecidedBy != CheckDecider || got.Until.IsZero() {
		t.Errorf("spam: %+v", got)
	}

	demo.Comments.Check = site.CheckDecide
	if got := apply(write("A kind word."), CheckFits); got.State != CommentShown || got.DecidedBy != CheckDecider {
		t.Errorf("a comment that fits where the service decides: %+v", got)
	}
	if got := apply(write("http://a.example http://b.example http://c.example http://d.example"), CheckFits); got.
		State != CommentWaiting {
		t.Errorf("a comment with four links: %+v", got)
	}
	if got := apply(write("No answer."), CheckFailed); got.State != CommentWaiting || got.Check.Verdict != CheckFailed {
		t.Errorf("no answer: %+v", got)
	}
	fx.pass(15 * time.Minute) // a network writes five comments in a quarter of an hour
	decided := write("Decided by a person.")
	if _, err := fx.service.Moderate(moderatorRequest(), "rosa", demo, commentPage, decided, CommentShown,
		""); err != nil {
		t.Fatal(err)
	}
	if got := apply(decided, CheckSpam); got.State != CommentShown || got.DecidedBy != "rosa" {
		t.Errorf("a comment a person decided about: %+v", got)
	}
	answer, err := fx.service.ReplyAsSite(moderatorRequest(), "rosa", "Rosa Editor", demo, commentPage, decided,
		"Thank you.")
	if err != nil {
		t.Fatal(err)
	}
	if got := apply(answer.ID, CheckSpam); got.State != CommentShown {
		t.Errorf("a reply of the editorial team: %+v", got)
	}

	demo.Comments.Moderation = site.ModerationNone
	rude := write("Rude words.")
	if got := apply(rude, CheckRules); got.State != CommentWaiting || got.DecidedBy != "" {
		t.Errorf("a comment against the rules in the mode none: %+v", got)
	}
	if list := fx.shownList(); strings.Contains(list, "Rude words.") || !strings.Contains(list, "A kind word.") {
		t.Errorf("the list after the check:\n%s", list)
	}
}
