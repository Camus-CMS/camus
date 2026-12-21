package render

import (
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/site"
)

// commentsBlock is the block of the comments of an article of the demo site dated date, with the setting setting (its
// metadata comments), at now, for a site with comments for the days given; and until when the page is what it shows.
func commentsBlock(t *testing.T, comments *site.Comments, date, setting string, now time.Time) (string, time.Time) {
	t.Helper()
	env := testEnv(t, nil, now, 1)
	env.Site.BaseURL, env.Site.Comments = "https://demo.example", comments
	meta := map[string]any{"date": date}
	if setting != "" {
		meta["comments"] = setting
	}
	env.shownPage = &model.Model{Path: "/sites/demo/news/hello.yaml", Type: "article", Title: "Hello", Meta: meta}
	return string(env.Comments()), env.vol.until
}

// The block of the comments shows on a page of a type the site takes comments on: with the place for the comments
// that show, which names the page and its language, and the form while the page takes comments; once the days of the
// site are over it shows the comments without the form, and the page is what it shows until then. A page closes its
// comments, switches them off or keeps them open; a type the site does not name shows none.
func TestTheBlockOfTheComments(t *testing.T) {
	now := at("2026-12-17T12:00")
	days := &site.Comments{Types: []string{"article"}, CloseAfter: 30, Rules: "Be kind & stay on topic."}

	open, until := commentsBlock(t, days, "2026-12-10", "", now)
	for _, want := range []string{
		`<section class="comments" id="comments" aria-labelledby="comments-title" data-comments="/news/hello"`,
		`data-state="/-/comments/state" data-action="/news/hello?comment"`,
		`<h2 id="comments-title">Comments</h2>`, CommentsMarker + "%2Fnews%2Fhello en-->",
		`<form class="comment-form" method="post" action="/news/hello?comment" hidden>`,
		`name="website"`, `name="pow"`, `<p class="comment-rules">Be kind &amp; stay on topic.</p>`,
		`<script src="/-/comments/comments.js" defer></script>`,
	} {
		if !strings.Contains(open, want) {
			t.Errorf("the open block lacks %q:\n%s", want, open)
		}
	}
	if want := at("2027-01-09T00:00"); !until.Equal(want) {
		t.Errorf("the open page is what it shows until %v, want %v", until, want)
	}

	closed, _ := commentsBlock(t, days, "2026-11-01", "", now)
	if strings.Contains(closed, "<form") || !strings.Contains(closed, "Comments on this page are closed.") ||
		!strings.Contains(closed, CommentsMarker) || !strings.Contains(closed, "comments.js") {
		t.Errorf("the block after the days of the site:\n%s", closed)
	}
	if kept, _ := commentsBlock(t, days, "2026-11-01", site.CommentsOpen, now); !strings.Contains(kept, "<form") {
		t.Errorf("a page that keeps its comments open:\n%s", kept)
	}
	if shut, _ := commentsBlock(t, days, "2026-12-10", site.CommentsClosed, now); strings.Contains(shut, "<form") {
		t.Errorf("a page that closed its comments:\n%s", shut)
	}
	if off, _ := commentsBlock(t, days, "2026-12-10", site.CommentsOff, now); off != "" {
		t.Errorf("a page that switched its comments off:\n%s", off)
	}
	if none, _ := commentsBlock(t, &site.Comments{Types: []string{"event"}}, "2026-12-10", "", now); none != "" {
		t.Errorf("a type the site takes no comments on:\n%s", none)
	}
	if none, _ := commentsBlock(t, nil, "2026-12-10", "", now); none != "" {
		t.Errorf("a site without comments:\n%s", none)
	}
}

// The preview of the editorial UI shows the block with a note in place of the form: comments are written on the live
// site, and the script that asks the live server does not come.
func TestThePreviewShowsTheCommentsWithoutTheForm(t *testing.T) {
	env := testEnv(t, nil, at("2026-12-17T12:00"), 1)
	env.Site.BaseURL, env.Site.Comments = "https://demo.example", &site.Comments{Types: []string{"article"}}
	env.linkBase = "/_camus/preview/demo"
	env.shownPage = &model.Model{Path: "/sites/demo/news/hello.yaml", Type: "article", Title: "Hello"}
	block := string(env.Comments())
	if strings.Contains(block, "<form") || strings.Contains(block, "comments.js") ||
		strings.Contains(block, "data-state") || !strings.Contains(block, "Comments are written on the live site.") {
		t.Errorf("the block in the preview:\n%s", block)
	}
}
