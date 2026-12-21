package render

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/model"
)

func modelTitles(list []*model.Model) string {
	var out []string
	for _, m := range list {
		out = append(out, m.Title)
	}
	return strings.Join(out, ",")
}

// An article overview lists articles only: a folder page, an event or a page in the same folder is left out, before the
// limit counts.
func TestArticlesAreTheArticlesOfAFolder(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/posts/index.yaml":        []byte("type: article-list\ntitle: All\nfields:\n  source: /posts\n"),
		"/sites/demo/posts/new.yaml":          []byte("type: article\ntitle: New\nmeta:\n  date: \"2026-10-03\"\n"),
		"/sites/demo/posts/middle.yaml":       []byte("type: article\ntitle: Middle\nmeta:\n  date: \"2026-10-02\"\n"),
		"/sites/demo/posts/old.yaml":          []byte("type: article\ntitle: Old\nmeta:\n  date: \"2026-10-01\"\n"),
		"/sites/demo/posts/event.yaml":        []byte("type: event\ntitle: Event\nmeta:\n  date: \"2026-10-09\"\n"),
		"/sites/demo/posts/legal.yaml":        []byte("type: page\ntitle: Legal\nmeta:\n  date: \"2026-10-08\"\n"),
		"/sites/demo/posts/series/index.yaml": []byte("type: article-list\ntitle: Series\nmeta:\n  date: \"2026-10-07\"\n"),
	}
	env := testEnv(t, files, time.Now(), 1)
	all, _ := env.Children("/posts", 0)
	if got := modelTitles(all); got != "Event,Legal,Series,New,Middle,Old" {
		t.Errorf("children are every page, newest first: %s", got)
	}
	articles, _ := env.Articles("/posts", 2)
	if got := modelTitles(articles); got != "New,Middle" {
		t.Errorf("articles only, and the limit counts articles: %s", got)
	}
	events, _ := env.ChildrenOfType("event", "/posts", 0)
	if got := modelTitles(events); got != "Event" {
		t.Errorf("children of one type: %s", got)
	}
}

// The latest articles below a folder are those of the folder and of every folder below it, newest first; hidden folders
// and the folders of the other languages are left out, and the limit counts the articles of every folder together.
func TestArticlesBelowAreTheArticlesOfAFolderAndItsFolders(t *testing.T) {
	art := func(title, date string) []byte {
		return fmt.Appendf(nil, "type: article\ntitle: %s\nmeta:\n  date: \"%s\"\n", title, date)
	}
	files := map[string][]byte{
		"/sites/demo/index.yaml":                 []byte("type: page\ntitle: Start\n"),
		"/sites/demo/top.yaml":                   art("Top", "2026-10-01"),
		"/sites/demo/politics/index.yaml":        []byte("type: article-list\ntitle: Politics\n"),
		"/sites/demo/politics/election.yaml":     art("Election", "2026-10-05"),
		"/sites/demo/politics/state/budget.yaml": art("Budget", "2026-10-03"),
		"/sites/demo/politics/state/event.yaml":  []byte("type: event\ntitle: Event\nmeta:\n  date: \"2026-10-09\"\n"),
		"/sites/demo/sport/final/index.yaml":     art("Final", "2026-10-04"),
		"/sites/demo/sport/final/photos.yaml":    art("Photos", "2026-10-02"),
		"/sites/demo/_draft/secret.yaml":         art("Secret", "2026-10-08"),
		"/sites/demo/.trash/gone.yaml":           art("Gone", "2026-10-07"),
		"/sites/demo/politics/_archive/old.yaml": art("Archive", "2026-10-06"),
	}
	env := testEnv(t, files, time.Now(), 1)
	all, err := env.ArticlesBelow("/", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := modelTitles(all); got != "Election,Final,Budget,Photos,Top" {
		t.Errorf("the articles of every folder, newest first: %s", got)
	}
	if got, _ := env.ArticlesBelow("/politics", 0); modelTitles(got) != "Election,Budget" {
		t.Errorf("below a section: %s", modelTitles(got))
	}
	if got, _ := env.ArticlesBelow("/", 2); modelTitles(got) != "Election,Final" {
		t.Errorf("the limit counts every folder: %s", modelTitles(got))
	}
	if got, _ := env.ArticlesBelow("/missing", 0); len(got) != 0 {
		t.Errorf("a folder that is not there has none: %s", modelTitles(got))
	}
}

// Newest first goes by the moment a page appeared: within a day by its time, a date alone being the start of its day,
// and a time with an offset by the moment it names in the time zone of the site (Europe/Berlin here), not by its text.
// A page without a date comes last.
func TestNewestFirstGoesByTheTimeOfDay(t *testing.T) {
	art := func(title, date string) []byte {
		return fmt.Appendf(nil, "type: article\ntitle: %s\nmeta:\n  date: \"%s\"\n", title, date)
	}
	files := map[string][]byte{
		"/sites/demo/posts/morning.yaml": art("Morning", "2026-10-05T07:30"),
		"/sites/demo/posts/noon.yaml":    art("Noon", "2026-10-05T12:00"),
		"/sites/demo/posts/day.yaml":     art("Day", "2026-10-05"),
		"/sites/demo/posts/evening.yaml": art("Evening", "2026-10-04T22:00"),
		"/sites/demo/posts/utc.yaml":     art("UTC", "2026-10-05T06:00Z"), // 08:00 in Berlin
		"/sites/demo/posts/undated.yaml": []byte("type: article\ntitle: Undated\n"),
	}
	env := testEnv(t, files, time.Now(), 1)
	articles, _ := env.Articles("/posts", 0)
	if got := modelTitles(articles); got != "Noon,UTC,Morning,Day,Evening,Undated" {
		t.Errorf("newest first, to the minute: %s", got)
	}
}

// An article overview pages through the articles of its folder, the newest first: the older ones are on the following
// pages. The page of the request counts unless the template names one, and a number beyond the last page shows the last.
func TestArticlePagePagesThroughTheArticles(t *testing.T) {
	files := map[string][]byte{"/sites/demo/posts/index.yaml": []byte("type: article-list\ntitle: All\nfields:\n  source: /posts\n")}
	for day := 1; day <= 5; day++ {
		files[fmt.Sprintf("/sites/demo/posts/p%d.yaml", day)] = fmt.Appendf(nil, "type: article\ntitle: P%d\nmeta:\n  date: \"2026-10-0%d\"\n", day, day)
	}
	files["/sites/demo/posts/page.yaml"] = []byte("type: page\ntitle: No news\nmeta:\n  date: \"2026-10-09\"\n")
	for _, tc := range []struct {
		request   int
		opts      map[string]any
		want      string
		page      int
		prev      int
		next      int
		listPage  int
		listPages int
	}{
		{1, map[string]any{"source": "/posts", "per_page": 2}, "P5,P4", 1, 0, 2, 1, 3},
		{2, map[string]any{"source": "/posts", "per_page": 2}, "P3,P2", 2, 1, 3, 2, 3},
		{99, map[string]any{"source": "/posts", "per_page": "2"}, "P1", 3, 2, 0, 3, 3},
		{3, map[string]any{"source": "/posts", "per_page": 2, "page": 1}, "P5,P4", 1, 0, 2, 0, 0}, // embedded: its own page
		{1, map[string]any{"source": "/posts", "per_page": 0}, "P5,P4,P3,P2,P1", 1, 0, 0, 1, 1},   // 10 per page
		{1, map[string]any{"source": "/nothing"}, "", 1, 0, 0, 1, 1},
	} {
		env := testEnv(t, files, time.Now(), tc.request)
		env.listPage, env.listPages = new(int), new(int)
		pg, err := env.ArticlePage(tc.opts)
		if err != nil {
			t.Fatal(err)
		}
		if got := modelTitles(pg.Items); got != tc.want || pg.Page != tc.page || pg.Prev != tc.prev || pg.Next != tc.next ||
			pg.HasPrev != (tc.prev > 0) || pg.HasNext != (tc.next > 0) || !pg.NewestFirst {
			t.Errorf("%v on page %d: %s, page %d prev %d next %d (%+v)", tc.opts, tc.request, got, pg.Page, pg.Prev, pg.Next, pg.Paging)
		}
		if *env.listPage != tc.listPage || *env.listPages != tc.listPages {
			t.Errorf("%v on page %d tells page %d of %d, want %d of %d", tc.opts, tc.request, *env.listPage, *env.listPages, tc.listPage, tc.listPages)
		}
	}
	if pg, _ := testEnv(t, files, time.Now(), 1).ArticlePage(map[string]any{"source": "/posts", "per_page": 2}); pg.Total != 5 || pg.Pages != 3 || pg.PerPage != 2 {
		t.Errorf("five articles, the page is no article: %+v", pg.Paging)
	}
}

// The page above a page is the one at the nearest address above it: a folder without an index page is passed over, the
// home page ends the trail, and a missing or broken page above is no error.
func TestParentAndAncestorsFollowTheAddresses(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/index.yaml":                      []byte("type: page\ntitle: Start\n"),
		"/sites/demo/program/index.yaml":              []byte("type: event-list\ntitle: Program\n"),
		"/sites/demo/program/music/index.yaml":        []byte("type: page\ntitle: Music\n"),
		"/sites/demo/program/music/concert.yaml":      []byte("type: event\ntitle: Concert\n"),
		"/sites/demo/program/music/2025/earlier.yaml": []byte("type: event\ntitle: Earlier\n"),
		"/sites/demo/program/broken/index.yaml":       []byte("title: no type\n"),
		"/sites/demo/program/broken/reading.yaml":     []byte("type: event\ntitle: Reading\n"),
		"/sites/demo/about.yaml":                      []byte("type: page\ntitle: About us\n"),
		"/sites/demo/about/board.yaml":                []byte("type: page\ntitle: Board\n"),
	}
	env := testEnv(t, files, time.Now(), 1)
	parent := func(target any) string {
		t.Helper()
		parent, err := env.Parent(target)
		if err != nil {
			t.Fatal(err)
		}
		if parent == nil {
			return "<nil>"
		}
		return parent.Title
	}
	for target, want := range map[string]string{
		"ref:/program/music/concert":      "Music",
		"ref:/program/music/2025/earlier": "Music", // the folder 2025 has no page of its own
		"ref:/program/music":              "Program",
		"ref:/program":                    "Start",
		"ref:/program/broken/reading":     "Program",  // a broken page above is passed over
		"ref:/about/board":                "About us", // the page at /about may be a file beside the folder
		"ref:/":                           "<nil>",
		"ref:/missing":                    "<nil>",
	} {
		if got := parent(target); got != want {
			t.Errorf("Parent(%s) = %s, want %s", target, got, want)
		}
	}
	concert, err := env.Load("/program/music/concert")
	if err != nil {
		t.Fatal(err)
	}
	if got := parent(concert); got != "Music" {
		t.Errorf("a model works like its reference: %s", got)
	}
	trail, err := env.Ancestors(concert)
	if err != nil {
		t.Fatal(err)
	}
	if got := modelTitles(trail); got != "Start,Program,Music" {
		t.Errorf("the ancestors run from the home page down: %s", got)
	}
	if trail, _ := env.Ancestors("ref:/"); len(trail) != 0 {
		t.Errorf("the home page has none: %s", modelTitles(trail))
	}
}

// A list leaves out the pages the one who asks may not see, before the limit counts; one that shows a page a visitor
// who has not signed in may not see is theirs alone.
func TestAListShowsWhatTheOneWhoAsksMaySee(t *testing.T) {
	files := map[string][]byte{
		"/sites/demo/posts/open.yaml":     []byte("type: article\ntitle: Open\nmeta:\n  date: \"2026-10-03\"\n"),
		"/sites/demo/posts/internal.yaml": []byte("type: article\ntitle: Internal\nmeta:\n  date: \"2026-10-02\"\n"),
		"/sites/demo/posts/old.yaml":      []byte("type: article\ntitle: Old\nmeta:\n  date: \"2026-10-01\"\n"),
	}
	anonymous := func(publicPath, _ string) bool { return publicPath != "/posts/internal" }
	everybody := func(string, string) bool { return true }

	visitor := testEnv(t, files, time.Now(), 1)
	visitor.SetViewer(anonymous, nil)
	if articles, _ := visitor.Articles("/posts", 2); modelTitles(articles) != "Open,Old" || visitor.Private() {
		t.Errorf("a visitor: %s, private %t", modelTitles(articles), visitor.Private())
	}
	member := testEnv(t, files, time.Now(), 1)
	member.SetViewer(everybody, anonymous)
	if articles, _ := member.Articles("/posts", 2); modelTitles(articles) != "Open,Internal" || !member.Private() {
		t.Errorf("a member: %s, private %t", modelTitles(articles), member.Private())
	}
	everything := testEnv(t, files, time.Now(), 1) // a render without a viewer, as Collect makes one
	if all, _ := everything.Children("/posts", 0); modelTitles(all) != "Open,Internal,Old" || everything.Private() {
		t.Errorf("without a viewer: %s", modelTitles(all))
	}

	events := testEnv(t, eventFiles, time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC), 1)
	events.SetViewer(func(publicPath, _ string) bool { return publicPath != "/events/festival" }, nil)
	if page, err := events.Events(map[string]any{"source": "/events", "phase": "all", "per_page": 100}); err != nil ||
		strings.Contains(titles(page), "Festival") || !strings.Contains(titles(page), "Concert") {
		t.Errorf("an event list: %s %v", titles(page), err)
	}
}
