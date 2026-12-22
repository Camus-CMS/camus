package admin

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/ai"
	"github.com/camus-cms/camus/internal/authz"
	camusmail "github.com/camus-cms/camus/internal/mail"
	"github.com/camus-cms/camus/internal/objectstore"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/trash"
	"github.com/camus-cms/camus/internal/usersettings"
	"github.com/camus-cms/camus/internal/visitor"
	"github.com/camus-cms/camus/plugin"
)

// commentsSite is the definition of the site demo of commentsAPI.
const commentsSite = "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\ntitle: Demo\n" +
	"comments: {types: [article], notify: [desk@demo.example]}\n"

// commentsAPI is an API with the comments of the visitors of the site demo, which takes them on articles and tells
// desk@demo.example of them, and three people seen through a gateway: anna, who publishes, ben, who edits, and mia,
// who moderates.
func commentsAPI(t *testing.T) (*API, *visitor.ObjectStore, *sentMails) {
	t.Helper()
	return commentsAPIOf(t, commentsSite)
}

// commentsAPIOf is commentsAPI with another definition of the site demo.
func commentsAPIOf(t *testing.T, definition string) (*API, *visitor.ObjectStore, *sentMails) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	sites, err := site.NewWatcher(ctx, resource.NewMem(map[string][]byte{
		"/site-store/demo.yaml": []byte(definition),
	}), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := objectstore.NewDir(t.TempDir(), objectstore.Private)
	if err != nil {
		t.Fatal(err)
	}
	store := visitor.NewObjectStore(dir)
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	visitors, err := visitor.New(visitor.Config{
		Store: store, Key: key, Comments: store, Log: quiet, Mail: &sentMails{},
		Site: func(*http.Request) *site.Site { return sites.Registry().Site("demo") },
	})
	if err != nil {
		t.Fatal(err)
	}
	sent := &sentMails{}
	api := &API{
		Log: quiet, Sites: sites, Policy: &authz.Policy{UserHeader: "X-User"}, Visitors: visitors,
		UserSettings: usersettings.NewStore(resource.NewMem(nil)),
		Mail:         &camusmail.Queue{Sender: sent, PerMinute: 60000, Log: quiet},
	}
	go api.Mail.Run(ctx)
	for user, role := range map[string]string{"anna": RolePublisher, "ben": RoleEditor, "mia": RoleModerator} {
		seen := usersettings.Seen{Email: user + "@example.org", Name: user, Roles: []string{role}, At: time.Now()}
		if err := api.UserSettings.See(ctx, user, seen); err != nil {
			t.Fatal(err)
		}
	}
	return api, store, sent
}

func addComment(t *testing.T, store *visitor.ObjectStore, page, id, state, text string) visitor.Comment {
	t.Helper()
	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	comment := visitor.Comment{
		ID: "20261217T10000" + id + "Z-0000000" + id, Page: page, Name: "Ada", Text: text, Email: "ada@example.org",
		State: state, At: at,
	}
	if err := store.AddComment(context.Background(), "demo", comment, visitor.CommentLimits{}); err != nil {
		t.Fatal(err)
	}
	return comment
}

// Whoever publishes the site hears of the new comments that wait, in one e-mail of the kind comments, and so do the
// addresses the site names; editors do not, nor does anybody of a comment that showed at once. Each is told once.
func TestThePeopleWhoModerateHearOfTheCommentsThatWait(t *testing.T) {
	api, store, sent := commentsAPI(t)
	addComment(t, store, "/news/hello", "1", visitor.CommentWaiting, "Is the concert\non Friday?")
	addComment(t, store, "/news/hello", "2", visitor.CommentShown, "Shown at once.")
	addComment(t, store, "/news/other", "3", visitor.CommentWaiting, strings.Repeat("long ", 60))

	api.TellOfComments(context.Background())
	mails := waitForMails(t, sent, 3)
	time.Sleep(50 * time.Millisecond)
	if len(sent.all()) != 3 {
		t.Fatalf("%d e-mails, want one to anna, mia and the desk: %+v", len(sent.all()), sent.all())
	}
	for _, mail := range mails {
		if !strings.Contains(mail.To, "anna@example.org") && !strings.Contains(mail.To, "mia@example.org") &&
			!strings.Contains(mail.To, "desk@demo.example") {
			t.Errorf("an e-mail to %s", mail.To)
		}
		if mail.Subject != "2 comments wait on Demo" || !strings.Contains(mail.Text, "• Ada on /news/hello: Is the "+
			"concert on Friday?") || strings.Contains(mail.Text, "Shown at once.") || !strings.Contains(mail.Text, "…") {
			t.Errorf("the e-mail to %s: %s\n%s", mail.To, mail.Subject, mail.Text)
		}
	}

	api.TellOfComments(context.Background())
	time.Sleep(100 * time.Millisecond)
	if len(sent.all()) != 3 {
		t.Errorf("the same comments were told again: %+v", sent.all())
	}
}

// A person who moderates hears only of the comments on pages they see: one in a hidden part of the site they are not
// one of is in no e-mail to them, as it is in no list of theirs. The addresses the site names hear of all of them.
func TestThePeopleWhoModerateHearNothingOfAHiddenPartTheyDoNotSee(t *testing.T) {
	api, store, sent := commentsAPIOf(t, commentsSite+
		"parts:\n  /board:\n    readers: {users: [anna]}\n    hidden: true\n")
	addComment(t, store, "/board/minutes", "1", visitor.CommentWaiting, "The salaries of the board.")
	addComment(t, store, "/news/hello", "2", visitor.CommentWaiting, "Is the concert on Friday?")

	api.TellOfComments(context.Background())
	waitForMails(t, sent, 3)
	time.Sleep(50 * time.Millisecond)
	if len(sent.all()) != 3 {
		t.Fatalf("%d e-mails, want one to anna, mia and the desk: %+v", len(sent.all()), sent.all())
	}
	for _, mail := range sent.all() {
		hidden := strings.Contains(mail.Text, "/board/minutes")
		switch {
		case strings.Contains(mail.To, "mia@example.org"):
			if hidden || !strings.Contains(mail.Text, "/news/hello") {
				t.Errorf("mia, who does not see /board, hears of: %s", mail.Text)
			}
		case !hidden || !strings.Contains(mail.Text, "/news/hello"):
			t.Errorf("%s, who sees /board, hears of: %s", mail.To, mail.Text)
		}
	}

	addComment(t, store, "/board/minutes", "3", visitor.CommentWaiting, "Only the board.")
	api.TellOfComments(context.Background())
	waitForMails(t, sent, 5)
	time.Sleep(50 * time.Millisecond)
	for _, mail := range sent.all() {
		if strings.Contains(mail.To, "mia@example.org") && strings.Contains(mail.Text, "Only the board.") {
			t.Errorf("mia hears of a comment on a page mia does not see: %s", mail.Text)
		}
	}
	if len(sent.all()) != 5 {
		t.Errorf("%d e-mails, want two more, to anna and the desk: %+v", len(sent.all()), sent.all())
	}
}

// The people who moderate hear of every new report of a comment, with its reason and words, and of a comment the
// reports took back; once.
func TestThePeopleWhoModerateHearOfTheReports(t *testing.T) {
	api, store, sent := commentsAPI(t)
	ctx := context.Background()
	comment := addComment(t, store, "/news/hello", "1", visitor.CommentShown, "Cheap watches!")
	api.TellOfComments(ctx) // shown at once: nobody hears of it
	if _, err := store.UpdateComment(ctx, "demo", "/news/hello", comment.ID, func(kept *visitor.Comment) error {
		for _, reason := range []string{visitor.ReportSpam, visitor.ReportRules, visitor.ReportSpam} {
			kept.Reports = append(kept.Reports, visitor.CommentReport{Reason: reason, Text: "It sells watches."})
		}
		kept.State = visitor.CommentWaiting
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddReportEvent(ctx, "demo", "/news/hello", comment.ID); err != nil {
		t.Fatal(err)
	}

	api.TellOfComments(ctx)
	mails := waitForMails(t, sent, 3)
	for _, mail := range mails {
		if mail.Subject != "A comment was reported on Demo" ||
			strings.Count(mail.Text, "Reported: spam or advertising: It sells watches.") != 2 ||
			!strings.Contains(mail.Text, "Reported: against the house rules") ||
			!strings.Contains(mail.Text, "it waits again until somebody decides") {
			t.Errorf("the e-mail to %s: %s\n%s", mail.To, mail.Subject, mail.Text)
		}
	}
	api.TellOfComments(ctx)
	time.Sleep(100 * time.Millisecond)
	if len(sent.all()) != 3 {
		t.Errorf("the same reports were told again: %+v", sent.all())
	}
}

// checker is an AI service that takes a comment about watches for spam, fails at one about the weather, and finds
// every other fitting.
type checker struct {
	asked atomic.Int32
}

func (c *checker) Info() ai.Info { return ai.Info{Name: "checker", Model: "m"} }

func (c *checker) Complete(_ context.Context, req plugin.AIRequest) (*plugin.AIResponse, error) {
	c.asked.Add(1)
	data := req.Messages[len(req.Messages)-1].Parts[0].Text
	switch {
	case strings.Contains(data, "weather"):
		return nil, errors.New("the model is away")
	case strings.Contains(data, "watches"):
		return &plugin.AIResponse{Text: `{"verdict": "spam", "why": "It sells watches."}`, Model: "m"}, nil
	}
	return &plugin.AIResponse{Text: `{"verdict": "fits", "why": "A question about the page."}`, Model: "m"}, nil
}

func (c *checker) Stream(
	ctx context.Context, req plugin.AIRequest, emit func(string) error,
) (*plugin.AIResponse, error) {
	return c.Complete(ctx, req)
}

// Where the AI service checks the comments of a site, it checks each new one once, before the people who moderate
// hear of them: what it takes for spam waits for nobody, what fits shows where it decides, and a comment it gave no
// answer to waits as it would without it; a site that does not ask has its comments checked by nobody.
func TestTheAIServiceChecksTheNewComments(t *testing.T) {
	api, store, sent := commentsAPIOf(t, "hosts: [demo.test]\ndefault: true\nbase_url: https://demo.example\n"+
		"title: Demo\nai: [comments]\ncomments: {types: [article], check: decide, rules: Be kind.}\n")
	service := &checker{}
	api.AI = ai.New(service, ai.Options{Log: api.Log})
	ctx := context.Background()
	spam := addComment(t, store, "/news/hello", "1", visitor.CommentWaiting, "Cheap watches!")
	fits := addComment(t, store, "/news/hello", "2", visitor.CommentWaiting, "Is the concert on Friday?")
	failed := addComment(t, store, "/news/hello", "3", visitor.CommentWaiting, "Nice weather.")

	api.CheckComments(ctx)
	api.TellOfComments(ctx)
	for id, want := range map[string]string{
		spam.ID: visitor.CommentRefused, fits.ID: visitor.CommentShown, failed.ID: visitor.CommentWaiting,
	} {
		kept, err := store.Comment(ctx, "demo", "/news/hello", id)
		if err != nil || kept.State != want || kept.Check == nil {
			t.Errorf("%s: %+v %v, want %s", id, kept, err, want)
		}
	}
	if asked := service.asked.Load(); asked != 3 {
		t.Errorf("the service was asked %d times about three comments", asked)
	}
	mails := waitForMails(t, sent, 2)
	for _, mail := range mails {
		if mail.Subject != "A comment waits on Demo" || !strings.Contains(mail.Text, "Nice weather.") ||
			strings.Contains(mail.Text, "watches") {
			t.Errorf("the e-mail to %s: %s\n%s", mail.To, mail.Subject, mail.Text)
		}
	}

	api.AI = ai.New(service, ai.Options{Log: api.Log})
	api.Sites.Registry().Site("demo").AI = nil
	addComment(t, store, "/news/other", "4", visitor.CommentWaiting, "Unchecked.")
	api.CheckComments(ctx)
	if asked := service.asked.Load(); asked != 3 {
		t.Errorf("a site that does not ask has its comments checked: %d", asked)
	}
}

// The comments of a page go with it when the trash lets it go for good.
func TestTheCommentsOfAPageGoWithItForGood(t *testing.T) {
	api, store, _ := commentsAPI(t)
	addComment(t, store, "/news/hello", "1", visitor.CommentShown, "Kept until the page goes.")
	api.TrashGone(context.Background(), &trash.Item{
		Kind: trash.KindPage, Site: "demo", Path: "/sites/demo/news/hello.yaml",
		Files: []trash.File{{Path: "/sites/demo/news/hello.yaml"}},
	})
	if left, err := store.SiteComments(context.Background(), "demo", ""); err != nil || len(left) != 0 {
		t.Errorf("the comments of a page that went for good: %+v %v", left, err)
	}
}
