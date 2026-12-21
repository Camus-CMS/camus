package visitor

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/site"
)

// commentPage is the article of the demo site that takes comments in the tests.
const commentPage = "/news/hello"

// withComments serves the fixture with the comments of the visitors in its store, on the demo site with the settings
// given; the article /news/hello appeared a day ago.
func (fx *fixture) withComments(settings site.Comments) {
	fx.t.Helper()
	demo := fx.sites["demo.example"]
	demo.Comments = &settings
	date := fx.cfg.Now().Add(-24 * time.Hour)
	offer := fx.cfg.Offer
	fx.cfg.Comments, fx.store.Now = fx.store, fx.cfg.Now
	fx.cfg.Offer = func(r *http.Request, st *site.Site) Offer {
		offered := offer(r, st)
		if st.Name == "demo" {
			offered.Comments = map[string]CommentPage{commentPage: {
				Path: commentPage, Lang: "en", Title: "Hello", Type: "article", Date: date,
			}}
		}
		return offered
	}
	fx.serve(fx.cfg)
	functions := http.NewServeMux()
	fx.service.Register(functions, http.NewServeMux())
	fx.service.RegisterComments(functions)
	pages := fx.service.Pages(http.NotFoundHandler(), nil)
	fx.mux = functionsFirst(fx.cfg.Site, functions, pages)
}

// commentState is what the script of the comments learns of the live server.
type commentState struct {
	Stamp      string            `json:"stamp"`
	Who        string            `json:"who"`
	SignedIn   bool              `json:"signed_in"`
	Remembered map[string]string `json:"remembered"`
	Mine       []string          `json:"mine"`
}

func (fx *fixture) commentState(cookies ...*http.Cookie) commentState {
	fx.t.Helper()
	w := fx.do("GET", "https://demo.example/-/comments/state?page="+url.QueryEscape(commentPage)+"&lang=en", nil,
		cookies...)
	var state commentState
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &state) != nil {
		fx.t.Fatalf("the state of the comments: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		fx.t.Errorf("the state of the comments may be kept: %q", w.Header().Get("Cache-Control"))
	}
	return state
}

// write posts a comment as the script does, with a stamp it got a while before and its proof.
func (fx *fixture) write(values url.Values, cookies ...*http.Cookie) (int, commentReply) {
	fx.t.Helper()
	stamp := fx.commentState(cookies...).Stamp
	fx.pass(5 * time.Second)
	form := url.Values{"form": {stamp}, "pow": {work(stamp)}, "website": {""}}
	for name, value := range values {
		form[name] = value
	}
	return fx.posted(form, cookies...)
}

// posted posts a form to the article as the script does, and reads the answer.
func (fx *fixture) posted(form url.Values, cookies ...*http.Cookie) (int, commentReply) {
	fx.t.Helper()
	w := fx.do("POST", "https://demo.example"+commentPage+"?comment", form, cookies...)
	fx.service.Wait()
	var reply commentReply
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
		fx.t.Fatalf("the answer to a comment: %d %s", w.Code, w.Body)
	}
	return w.Code, reply
}

// shownList is the list of the comments the article shows, as the live server puts it into the page.
func (fx *fixture) shownList() string {
	fx.t.Helper()
	fx.pass(2 * listFor) // what another server read is read anew
	return string(fx.service.CommentList(context.Background(), fx.sites["demo.example"], commentPage, "en", 1))
}

// commentLink is a token of the last e-mail: that of the link that confirms (comment-confirm) or deletes
// (comment-delete) a comment.
func (fx *fixture) commentLink(key string) string {
	fx.t.Helper()
	sent := fx.outbox.Sent()
	if len(sent) == 0 {
		fx.t.Fatal("no e-mail was sent")
	}
	found := regexp.MustCompile(`https://demo\.example/news/hello\?` + key + `=(\S+)#comments`).
		FindStringSubmatch(sent[len(sent)-1].Text)
	if found == nil {
		fx.t.Fatalf("no link %s in:\n%s", key, sent[len(sent)-1].Text)
	}
	token, err := url.QueryUnescape(found[1])
	if err != nil {
		fx.t.Fatal(err)
	}
	return token
}

// moderatorRequest is a request of a moderator to the editorial server.
func moderatorRequest() *http.Request {
	return httptest.NewRequest(http.MethodPatch, "https://editorial.example/_camus/api/sites/demo/comments/x", nil)
}

func (fx *fixture) siteComments(state string) []Comment {
	fx.t.Helper()
	comments, err := fx.store.SiteComments(context.Background(), "demo", state)
	if err != nil {
		fx.t.Fatal(err)
	}
	return comments
}

// A guest's comment counts once the link of the e-mail to their address confirms it, by its button; it then waits for
// the people who moderate, and shows once one approves it, with its text escaped and its addresses as links that
// search engines do not follow. Remembered in the browser, the guest's next comment needs no link.
func TestAGuestCommentsOnceTheirAddressConfirmsIt(t *testing.T) {
	fx := newFixture(t)
	fx.withComments(site.Comments{Types: []string{"article"}})
	demo := fx.sites["demo.example"]

	if state := fx.commentState(); state.Stamp == "" || state.SignedIn || state.Who != site.CommentsGuests {
		t.Fatalf("the state for a guest: %+v", state)
	}
	code, reply := fx.write(url.Values{
		"name": {"Ada Guest"}, "email": {"Ada@Example.org"}, "remember": {"1"},
		"text": {"Lovely <b>evening</b>!\r\n\r\n\r\n\r\nSee https://example.org/photos."},
	})
	if code != http.StatusOK || reply.State != "confirm" {
		t.Fatalf("a guest's comment: %d %+v", code, reply)
	}
	if got := fx.siteComments(""); len(got) != 0 {
		t.Fatalf("a comment counts before its address confirmed it: %+v", got)
	}
	sent := fx.outbox.Sent()
	if len(sent) != 1 || sent[0].To != "ada@example.org" || !strings.Contains(sent[0].Text, "Hello") {
		t.Fatalf("the e-mail to the guest: %+v", sent)
	}
	confirm := fx.commentLink("comment-confirm")

	if code, reply := fx.posted(url.Values{"do": {"confirm"}, "token": {"forged"}}); code != http.StatusGone {
		t.Errorf("a forged link: %d %+v", code, reply)
	}
	confirmed := fx.do("POST", "https://demo.example"+commentPage+"?comment",
		url.Values{"do": {"confirm"}, "token": {confirm}})
	if confirmed.Code != http.StatusOK || !strings.Contains(confirmed.Body.String(), `"state":"waiting"`) {
		t.Fatalf("confirming the comment: %d %s", confirmed.Code, confirmed.Body)
	}
	remembered := cookie(confirmed, commenterCookie)
	if remembered == nil || !remembered.HttpOnly {
		t.Fatalf("the guest who asked to be remembered is not: %+v", confirmed.Result().Cookies())
	}
	if again, reply := fx.posted(url.Values{"do": {"confirm"}, "token": {confirm}}); again != http.StatusOK ||
		reply.State != CommentWaiting {
		t.Errorf("the link pressed again: %d %+v", again, reply)
	}
	waiting := fx.siteComments(CommentWaiting)
	if len(waiting) != 1 || waiting[0].Email != "ada@example.org" || waiting[0].Name != "Ada Guest" ||
		waiting[0].Text != "Lovely <b>evening</b>!\n\nSee https://example.org/photos." {
		t.Fatalf("the comment that waits: %+v", waiting)
	}
	if list := fx.shownList(); !strings.Contains(list, "No comments yet.") {
		t.Errorf("a comment that waits shows:\n%s", list)
	}

	if _, err := fx.service.Moderate(moderatorRequest(), "rosa", demo, commentPage, waiting[0].ID, CommentShown,
		""); err != nil {
		t.Fatal(err)
	}
	list := fx.shownList()
	for _, want := range []string{
		`<span class="comment-name">Ada Guest</span>`, "Lovely &lt;b&gt;evening&lt;/b&gt;!</p><p>See ",
		`<a href="https://example.org/photos" rel="ugc nofollow noopener">https://example.org/photos</a>.`,
	} {
		if !strings.Contains(list, want) {
			t.Errorf("the list lacks %q:\n%s", want, list)
		}
	}
	if strings.Contains(list, "ada@example.org") {
		t.Errorf("the list shows the address of the guest:\n%s", list)
	}

	if state := fx.commentState(remembered); state.Remembered["email"] != "ada@example.org" ||
		len(state.Mine) != 1 {
		t.Errorf("the remembered guest: %+v", state)
	}
	before := len(fx.outbox.Sent())
	code, reply = fx.write(url.Values{"text": {"One more thing."}}, remembered)
	if code != http.StatusOK || reply.State != CommentWaiting || len(fx.outbox.Sent()) != before {
		t.Fatalf("the remembered guest's next comment: %d %+v, %d e-mails", code, reply, len(fx.outbox.Sent()))
	}
	fx.addressless("visitor writes a comment")
}

// A comment of an account needs no link; the mode first shows the comments of a writer at once once one of theirs was
// approved, the mode none every one, but one with more than three links waits in every mode, and one of a writer on
// the block list is refused with the answer of one that waits.
func TestTheModesOfModeration(t *testing.T) {
	fx := newFixture(t)
	fx.withComments(site.Comments{Types: []string{"article"}, Moderation: site.ModerationFirst})
	demo := fx.sites["demo.example"]
	session := fx.signedIn("ben@example.org", "Ben Reader")
	if state := fx.commentState(session); !state.SignedIn {
		t.Fatalf("the state for an account: %+v", state)
	}

	code, first := fx.write(url.Values{"text": {"First!"}, "name": {"Somebody Else"}}, session)
	if code != http.StatusOK || first.State != CommentWaiting {
		t.Fatalf("the first comment of an account: %d %+v", code, first)
	}
	if got := fx.siteComments(CommentWaiting); len(got) != 1 || got[0].Name != "Ben Reader" || got[0].Account == "" {
		t.Fatalf("an account writes under its own name: %+v", got)
	}
	if _, err := fx.service.Moderate(moderatorRequest(), "rosa", demo, commentPage, first.ID, CommentShown,
		""); err != nil {
		t.Fatal(err)
	}
	_, second := fx.write(url.Values{"text": {"Second."}}, session)
	if second.State != CommentShown || !strings.Contains(second.HTML, "Second.") {
		t.Fatalf("an approved writer's next comment: %+v", second)
	}
	_, links := fx.write(url.Values{"text": {"http://a.example http://b.example http://c.example http://d.example"}},
		session)
	if links.State != CommentWaiting {
		t.Errorf("a comment with four links: %+v", links)
	}

	if _, err := fx.service.SetBlockedWriters(context.Background(), "rosa", demo, []BlockedWriter{
		{Writer: "account:" + fx.account("ben@example.org").ID, Name: "Ben Reader"},
	}); err != nil {
		t.Fatal(err)
	}
	_, blocked := fx.write(url.Values{"text": {"Am I blocked?"}}, session)
	if blocked.State != CommentWaiting || blocked.ID == "" {
		t.Fatalf("a blocked writer is told: %+v", blocked)
	}
	refused, err := fx.store.Comment(context.Background(), "demo", commentPage, blocked.ID)
	if err != nil || refused.State != CommentRefused || refused.Reason != ReasonRules || refused.Until.IsZero() {
		t.Fatalf("the comment of a blocked writer: %+v %v", refused, err)
	}

	demo.Comments.Moderation = site.ModerationNone
	guest := fx.signedIn("cleo@example.org", "Cleo")
	if _, shown := fx.write(url.Values{"text": {"Right away."}}, guest); shown.State != CommentShown {
		t.Errorf("the mode none: %+v", shown)
	}
}

// What is sent is checked: a comment needs its text and, from a guest, a name and an address; it has at most 5,000
// letters; it comes from a person (a stamp proven a while after it was made, the field for programs empty); five come
// from one network in a quarter of an hour; a page that closed takes none, and a site may take accounts alone.
func TestACommentIsChecked(t *testing.T) {
	fx := newFixture(t)
	fx.withComments(site.Comments{Types: []string{"article"}, Moderation: site.ModerationNone})
	demo := fx.sites["demo.example"]

	code, reply := fx.write(url.Values{"text": {" "}, "email": {"not an address"}})
	if code != http.StatusUnprocessableEntity || reply.Problems["text"] == "" || reply.Problems["name"] == "" ||
		reply.Problems["email"] == "" {
		t.Errorf("an empty comment: %d %+v", code, reply)
	}
	if code, reply := fx.write(url.Values{
		"name": {"Long"}, "email": {"long@example.org"}, "text": {strings.Repeat("a", maxCommentText+1)},
	}); code != http.StatusUnprocessableEntity || reply.Problems["text"] == "" {
		t.Errorf("a comment too long: %d %+v", code, reply)
	}
	if code, reply := fx.posted(url.Values{"name": {"Bot"}, "email": {"bot@example.org"}, "text": {"Buy!"}}); code !=
		http.StatusUnprocessableEntity {
		t.Errorf("a comment without a stamp: %d %+v", code, reply)
	}
	code, reply = fx.write(url.Values{
		"name": {"Bot"}, "email": {"bot@example.org"}, "text": {"Buy!"}, "website": {"https://spam.example"},
	})
	if code != http.StatusOK || reply.State != CommentWaiting || len(fx.siteComments("")) != 0 ||
		len(fx.outbox.Sent()) != 0 {
		t.Errorf("a program that filled in the field for programs: %d %+v", code, reply)
	}

	session := fx.signedIn("dora@example.org", "Dora")
	limited := 0
	for range 6 {
		if code, _ := fx.write(url.Values{"text": {"Again."}}, session); code == http.StatusTooManyRequests {
			limited++
		}
	}
	if limited == 0 {
		t.Error("six comments from one network in a minute were all taken")
	}

	fx.pass(time.Hour)
	demo.Comments.CloseAfter = 1 // the article appeared a day ago
	if code, reply := fx.write(url.Values{"text": {"Late."}}, session); code != http.StatusConflict {
		t.Errorf("a comment on a page that closed: %d %+v", code, reply)
	}
	demo.Comments.CloseAfter, demo.Comments.Who = 0, site.CommentsAccounts
	if code, reply := fx.write(url.Values{
		"name": {"Guest"}, "email": {"guest@example.org"}, "text": {"Hi."},
	}); code != http.StatusForbidden {
		t.Errorf("a guest on a site for accounts: %d %+v", code, reply)
	}
	if foreign := fx.do("POST", "https://demo.example"+commentPage+"?comment", nil); foreign.Code ==
		http.StatusOK {
		t.Errorf("a comment from another site: %d", foreign.Code)
	}
}

// Replies go one level deep: a reply to a reply belongs to the comment above it. A visitor deletes their own comment;
// one with replies stays as deleted, without its words, and goes with its last reply; a guest deletes theirs by the
// link of the e-mail.
func TestRepliesAndDeletingOnesOwn(t *testing.T) {
	fx := newFixture(t)
	fx.withComments(site.Comments{Types: []string{"article"}, Moderation: site.ModerationNone})
	demo := fx.sites["demo.example"]
	ada, ben := fx.signedIn("ada@example.org", "Ada"), fx.signedIn("ben@example.org", "Ben")

	_, top := fx.write(url.Values{"text": {"A question."}}, ada)
	_, reply := fx.write(url.Values{"text": {"An answer."}, "parent": {top.ID}}, ben)
	_, deeper := fx.write(url.Values{"text": {"Thanks!"}, "parent": {reply.ID}}, ada)
	answered, err := fx.service.ReplyAsSite(moderatorRequest(), "rosa", "Rosa Editor", demo, commentPage, deeper.ID,
		"We will add it to the page.")
	if err != nil {
		t.Fatal(err)
	}
	all, _ := fx.store.PageComments(context.Background(), "demo", commentPage)
	for _, comment := range all[1:] {
		if comment.Parent != top.ID {
			t.Errorf("a reply is not below the comment: %+v", comment)
		}
	}
	list := fx.shownList()
	if strings.Count(list, `class="comment comment-reply`) != 3 || !strings.Contains(list, "comment-site") ||
		!strings.Contains(list, `<span class="comment-mark">Editorial team</span>`) {
		t.Errorf("the replies in the list:\n%s", list)
	}

	if code, _ := fx.posted(url.Values{"do": {"delete"}, "id": {top.ID}}, ben); code != http.StatusForbidden {
		t.Errorf("a visitor deletes another's comment: %d", code)
	}
	if code, gone := fx.posted(url.Values{"do": {"delete"}, "id": {top.ID}}, ada); code != http.StatusOK ||
		gone.State != "deleted" {
		t.Fatalf("a visitor deletes their comment: %d %+v", code, gone)
	}
	kept, err := fx.store.Comment(context.Background(), "demo", commentPage, top.ID)
	if err != nil || !kept.Deleted || kept.Text != "" || kept.Name != "" || kept.Account != "" {
		t.Fatalf("a deleted comment with replies: %+v %v", kept, err)
	}
	if list := fx.shownList(); !strings.Contains(list, "This comment was deleted.") ||
		strings.Contains(list, "A question.") {
		t.Errorf("the list after deleting:\n%s", list)
	}
	for _, id := range []string{reply.ID, deeper.ID, answered.ID} {
		if _, err := fx.service.RemoveComment(context.Background(), "rosa", demo, commentPage, id); err != nil {
			t.Fatal(err)
		}
	}
	if left := fx.siteComments(""); len(left) != 0 {
		t.Errorf("a deleted comment stays without replies: %+v", left)
	}

	demo.Comments.Moderation = site.ModerationAll
	fx.write(url.Values{"name": {"Guest"}, "email": {"guest@example.org"}, "text": {"Mine."}})
	drop := fx.commentLink("comment-delete")
	if code, gone := fx.posted(url.Values{"do": {"delete"}, "token": {drop}}); code != http.StatusOK ||
		gone.State != "deleted" {
		t.Fatalf("the link that deletes a comment: %d %+v", code, gone)
	}
	pending, err := fx.store.bucket.List(context.Background(),
		"sites/demo/comments/"+hashOf(commentPage, 16)+"/pending")
	if err != nil || len(pending) != 0 {
		t.Errorf("a comment deleted before it was confirmed stays: %+v %v", pending, err)
	}
}

// The export of an account holds its comments; an account deleted takes them along.
func TestAnAccountTakesItsCommentsAlong(t *testing.T) {
	fx := newFixture(t)
	fx.withComments(site.Comments{Types: []string{"article"}, Moderation: site.ModerationNone})
	session := fx.signedIn("ada@example.org", "Ada")
	fx.write(url.Values{"text": {"Exported."}}, session)

	export := fx.do("GET", "https://demo.example"+accountPath+"?"+doExport, nil, session)
	var out exported
	if err := json.Unmarshal(export.Body.Bytes(), &out); err != nil || len(out.Comments) != 1 ||
		out.Comments[0].Text != "Exported." || out.Comments[0].Page != commentPage {
		t.Fatalf("the export: %v %s", err, export.Body)
	}
	if err := fx.service.Delete(context.Background(), "rosa", fx.sites["demo.example"],
		fx.account("ada@example.org").ID); err != nil {
		t.Fatal(err)
	}
	if left := fx.siteComments(""); len(left) != 0 {
		t.Errorf("the comments of a deleted account stay: %+v", left)
	}
}

// The people who moderate see the comments of a site by state, page and writer, with the address of the writer and
// the title of the page; one that waited for its address goes after a day, the comments of a page that moved go along
// with it, and a refused one goes after 30 days.
func TestModeratingTheCommentsOfASite(t *testing.T) {
	fx := newFixture(t)
	fx.withComments(site.Comments{Types: []string{"article"}})
	demo := fx.sites["demo.example"]
	session := fx.signedIn("ada@example.org", "Ada")
	_, first := fx.write(url.Values{"text": {"Spam?"}}, session)
	fx.write(url.Values{"text": {"Fine."}}, session)
	fx.write(url.Values{"name": {"Guest"}, "email": {"guest@example.org"}, "text": {"Unconfirmed."}})

	r := httptest.NewRequest("GET", "https://editorial.example/", nil)
	listed, err := fx.service.ModerationList(r, demo, CommentWaiting, "", "")
	if err != nil || len(listed) != 2 || listed[0].Address != "ada@example.org" || listed[0].PageTitle != "Hello" ||
		listed[0].Writer != "account:"+fx.account("ada@example.org").ID {
		t.Fatalf("the comments that wait: %+v %v", listed, err)
	}
	if _, err := fx.service.Moderate(moderatorRequest(), "rosa", demo, commentPage, first.ID, CommentRefused,
		"maybe"); !errors.Is(err, ErrCommentState) {
		t.Errorf("a refusal without a reason: %v", err)
	}
	if _, err := fx.service.Moderate(moderatorRequest(), "rosa", demo, commentPage, first.ID, CommentRefused,
		ReasonSpam); err != nil {
		t.Fatal(err)
	}
	if refused, _ := fx.service.ModerationList(r, demo, CommentRefused, commentPage, ""); len(refused) != 1 ||
		refused[0].Reason != ReasonSpam || refused[0].DecidedBy != "rosa" {
		t.Fatalf("the refused comments: %+v", refused)
	}
	if count, _ := fx.service.WaitingComments(context.Background(), demo); count != 1 {
		t.Errorf("%d comments wait, want 1", count)
	}
	if news, _ := fx.service.NewComments(context.Background(), demo); len(news) != 2 {
		t.Errorf("the new comments to tell of: %+v", news)
	}

	fx.pass(25 * time.Hour)
	if gone, err := fx.service.ExpireComments(context.Background()); err != nil || gone != 1 {
		t.Errorf("after a day %d went (%v), want the one that waited for its address", gone, err)
	}

	if err := fx.service.MoveComments(context.Background(), demo, commentPage, "/news/hello-world"); err != nil {
		t.Fatal(err)
	}
	if moved, _ := fx.service.ModerationList(r, demo, "", "/news/hello-world", ""); len(moved) != 2 {
		t.Errorf("the comments of a page that moved: %+v", moved)
	}
	if old, _ := fx.service.ModerationList(r, demo, "", commentPage, ""); len(old) != 0 {
		t.Errorf("comments stay at the old address: %+v", old)
	}

	fx.pass(30 * 24 * time.Hour)
	if gone, err := fx.service.ExpireComments(context.Background()); err != nil || gone != 1 {
		t.Errorf("after 30 days %d went (%v), want the refused one", gone, err)
	}
	if err := fx.service.DropComments(context.Background(), demo, "/news/hello-world"); err != nil {
		t.Fatal(err)
	}
	if left := fx.siteComments(""); len(left) != 0 {
		t.Errorf("comments stay after their page went: %+v", left)
	}
}

// A site takes at most so many comments that wait for the people who moderate, on a page and on the site.
func TestTheCommentsThatWaitAreBounded(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	add := func(page string, n int) error {
		return store.AddComment(ctx, "demo", Comment{
			ID: newEntryID(at.Add(time.Duration(n) * time.Second)), Page: page, Name: "Ada", Text: "Hi",
			Email: "ada@example.org", State: CommentWaiting, At: at,
		}, CommentLimits{Page: 2, Site: 3})
	}
	for n := range 2 {
		if err := add("/a", n); err != nil {
			t.Fatal(err)
		}
	}
	if err := add("/a", 3); !errors.Is(err, ErrFull) {
		t.Errorf("a third comment that waits on a page: %v", err)
	}
	if err := add("/b", 4); err != nil {
		t.Fatal(err)
	}
	if err := add("/c", 5); !errors.Is(err, ErrFull) {
		t.Errorf("a fourth comment that waits on the site: %v", err)
	}
}
