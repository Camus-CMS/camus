package wordpress

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/model"
	"github.com/camus-cms/camus/internal/schema"
	"github.com/camus-cms/camus/internal/siteimport"
	"github.com/camus-cms/camus/internal/theme"
)

// The export of the tests (testdata/export.xml) is that of a made-up garden club: a post of the block editor, one of
// the classic editor, a draft, a post behind a password, pages below each other, a page with a name in German, a
// reusable block, three attachments, two menus and a product of a shop.

func readExport(t *testing.T) *Export {
	t.Helper()
	file, err := os.Open("testdata/export.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	export, err := ReadWXR(file)
	if err != nil {
		t.Fatal(err)
	}
	return export
}

var now = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

func plan(t *testing.T, opts Options) *siteimport.Plan {
	t.Helper()
	opts.Now = now
	return Convert(readExport(t), opts)
}

func pageAt(t *testing.T, imported *siteimport.Plan, at string) siteimport.Page {
	t.Helper()
	for _, page := range imported.Pages {
		if page.Path == at {
			return page
		}
	}
	var paths []string
	for _, page := range imported.Pages {
		paths = append(paths, page.Path)
	}
	t.Fatalf("no page %s among %v", at, paths)
	return siteimport.Page{}
}

// value is what the model of a page holds at a path of keys and indexes ("fields", "elements", "0", "type").
func value(model yaml.MapSlice, keys ...string) any {
	var current any = model
	for _, key := range keys {
		switch typed := current.(type) {
		case yaml.MapSlice:
			current = nil
			for _, item := range typed {
				if item.Key == key {
					current = item.Value
				}
			}
		case []any:
			index := 0
			for _, r := range key {
				index = index*10 + int(r-'0')
			}
			if index >= len(typed) {
				return nil
			}
			current = typed[index]
		default:
			return nil
		}
	}
	return current
}

func elementTypes(list any) []string {
	var out []string
	elements, _ := list.([]any)
	for _, element := range elements {
		kind, _ := value(element.(yaml.MapSlice), "type").(string)
		out = append(out, kind)
	}
	return out
}

// The export is read item by item: the site, its authors with the names WordPress shows, and of every item what the
// import needs; the title of the logo of the channel is not that of the site, a name of a page is decoded, and only
// approved comments count.
func TestAnExportOfWordPressIsRead(t *testing.T) {
	export := readExport(t)
	if export.Title != "Garden Club" || export.Link != "https://garden.example" || export.Language != "en-US" ||
		export.Description != "Growing things together" {
		t.Errorf("the site: %+v", export)
	}
	if export.Authors["anna"] != "Anna Berg" || export.Authors["tom"] != "Tom Weller" {
		t.Errorf("the authors: %v", export.Authors)
	}
	if len(export.Items) != 17 {
		t.Errorf("%d items", len(export.Items))
	}
	var post, page Item
	for _, item := range export.Items {
		switch item.ID {
		case 1:
			post = item
		case 22:
			page = item
		}
	}
	if post.Type != "post" || post.Slug != "hello-world" || post.Date != "2024-05-12 14:30:00" || post.Author != "anna" ||
		!strings.HasPrefix(post.Content, "<!-- wp:paragraph -->") || post.Excerpt != "Our club has a <em>new</em> home on the web." ||
		post.Meta["_thumbnail_id"] != "10" || len(post.Replies) != 3 || post.Pings != 1 || len(post.Terms) != 4 || post.Terms[2].Name != "Tomatoes" {
		t.Errorf("the post: %+v", post)
	}
	// the approved comments, the oldest first; a time in UTC where the export has one, else that of the site
	if first, second, third := post.Replies[0], post.Replies[1], post.Replies[2]; first.ID != 1 || first.Author != "Ada Gardener" ||
		first.Email != "Ada@Example.org" || !first.At.Equal(time.Date(2024, 5, 12, 14, 0, 0, 0, time.UTC)) ||
		!strings.Contains(first.Content, "<strong>seeds</strong>") || second.ID != 2 || second.Parent != 1 ||
		!second.At.Equal(time.Date(2024, 5, 12, 18, 0, 0, 0, time.UTC)) || third.ID != 4 || third.Parent != 2 {
		t.Errorf("the comments: %+v", post.Replies)
	}
	if page.Slug != "über-uns" || page.Type != "page" {
		t.Errorf("a name of a page in German: %q", page.Slug)
	}
}

// What is no export of WordPress is refused, an RSS feed of WordPress among them, and so is XML that breaks off;
// control characters that XML does not allow, which old exports hold now and then, do not stop it.
func TestWhatIsNoExportOfWordPressIsRefused(t *testing.T) {
	for name, text := range map[string]string{
		"an RSS feed":    `<?xml version="1.0"?><rss version="2.0"><channel><title>Feed</title><item><title>A</title></item></channel></rss>`,
		"HTML":           `<!doctype html><html><body>Hello</body></html>`,
		"text":           `Hello`,
		"broken off XML": `<rss><channel><wp:wxr_version>1.2</wp:wxr_version><item><title>A`,
	} {
		if _, err := ReadWXR(strings.NewReader(text)); !errors.Is(err, ErrNotWXR) {
			t.Errorf("%s: %v", name, err)
		}
	}
	withControl := "<rss><channel><wxr_version>1.2</wxr_version><item><post_type>post</post_type><title>A\x0bB\x01" +
		"</title></item></channel></rss>"
	export, err := ReadWXR(strings.NewReader(withControl))
	if err != nil || len(export.Items) != 1 || export.Items[0].Title != "AB" {
		t.Errorf("control characters: %v %+v", err, export)
	}
}

// Posts become articles in the folder of the posts, pages pages at the addresses they had, those with pages below
// them the index of their folder; the posts get an overview where none of the pages takes its address. What is in
// the trash, a draft, behind a password, a comment or of another post type is not taken, and counted or named.
func TestPostsBecomeArticlesAndPagesPagesAtTheirAddresses(t *testing.T) {
	imported := plan(t, Options{})
	kinds := map[string]string{}
	for _, page := range imported.Pages {
		kinds[page.Path] = page.Kind
	}
	want := map[string]string{
		"posts/hello-world.yaml": "article", "posts/classic.yaml": "article", "about/index.yaml": "page",
		"about/team.yaml": "page", "ueber-uns.yaml": "page", "posts/index.yaml": "list",
		"2024/05/12/hello-world.yaml": "redirect", "2024/04/01/classic.yaml": "redirect",
	}
	if len(kinds) != len(want) {
		t.Errorf("the pages: %v", kinds)
	}
	for at, kind := range want {
		if kinds[at] != kind {
			t.Errorf("%s: %q, want %q (%v)", at, kinds[at], kind, kinds)
		}
	}
	article := pageAt(t, imported, "posts/hello-world.yaml").Model
	if value(article, "title") != "Hello & welcome" || value(article, "meta", "date") != siteimport.QuotedTime("2024-05-12T14:30") ||
		value(article, "meta", "author") != "Anna Berg" ||
		!slices.Equal(value(article, "meta", "tags").([]any), []any{"News", "Tomatoes"}) ||
		value(article, "fields", "teaser") != "Our club has a new home on the web." ||
		value(article, "fields", "image") != "ref:/media/2024/05/tomatoes.jpg" {
		t.Errorf("the article: %v", article)
	}
	if author := value(pageAt(t, imported, "posts/classic.yaml").Model, "meta", "author"); author != "Tom Weller" {
		t.Errorf("an author without a display name is named by first and last name: %v", author)
	}
	// the approved comments go with their post, as plain text, a link with its address where its text is another
	if comments := pageAt(t, imported, "posts/hello-world.yaml").Comments; len(comments) != 3 ||
		comments[0].Text != "Lovely! Will there be seeds to swap?\nSee the swap (https://seeds.example/swap) & more." ||
		comments[0].Email != "Ada@Example.org" || comments[1].Parent != "1" || comments[2].Parent != "2" ||
		comments[2].Name != "Ben" {
		t.Errorf("the comments of the post: %+v", comments)
	}
	redirect := pageAt(t, imported, "2024/05/12/hello-world.yaml").Model
	if value(redirect, "fields", "target") != "ref:/posts/hello-world" || value(redirect, "fields", "status") != 301 {
		t.Errorf("the redirect: %v", redirect)
	}
	if want := map[string]int{
		"not published (draft)": 1, "post type product": 1, "pingbacks and trackbacks": 1, "menus besides the navigation": 1,
		"redirects to addresses Camus cannot have": 1, "custom fields": 1,
	}; len(imported.Skipped) != len(want) || imported.Skipped["pingbacks and trackbacks"] != 1 || imported.Skipped["post type product"] != 1 ||
		imported.Skipped["not published (draft)"] != 1 || imported.Skipped["custom fields"] != 1 {
		t.Errorf("what was not taken: %v", imported.Skipped)
	}
	// a custom field with a value is named; what WordPress and its plugins keep for themselves (_…) and an empty
	// one are not
	if !hasNote(imported, "Hello & welcome", "its custom fields are left out: subtitle") ||
		hasNote(imported, "Hello & welcome", "empty_box") {
		t.Errorf("the custom fields of a post: %v", imported.Notes)
	}
	if listed([]string{"a", "b", "c"}, 2) != "a, b and 1 more" || listed([]string{"a"}, 2) != "a" {
		t.Error("listing the names")
	}
	if !hasNote(imported, "Members only", "protected by a password") {
		t.Errorf("a post behind a password is named: %v", imported.Notes)
	}
	if imported.Language != "en" {
		t.Errorf("the language: %q", imported.Language)
	}
}

func hasNote(imported *siteimport.Plan, item, reason string) bool {
	for _, note := range imported.Notes {
		if strings.Contains(note.Item, item) && strings.Contains(note.Reason, reason) {
			return true
		}
	}
	return false
}

// The blocks of Gutenberg become running text and content elements: paragraphs, headings with their anchors, lists
// inside lists, quotes with who said them and tables with their head and caption as text; images, galleries, videos,
// buttons, separators, columns, files and questions as elements; the latest posts as a list of the articles. The text
// up to the first element is the text of the article. Links to the old site lead to the pages and files of the import.
func TestTheBlocksOfGutenbergBecomeTextAndContentElements(t *testing.T) {
	article := pageAt(t, plan(t, Options{}), "posts/hello-world.yaml").Model
	body := "Welcome to the **Garden Club**. Read _more_ [about us](ref:/about) or see [the classic post](ref:/posts/classic). " +
		"Prices: 5 * 3 = 15, see snake_case and \\[sic\\].\n\n" +
		"### The beds {#the-beds}\n\n" +
		"- Tomatoes\n  - Cherry\n- Beans and ~~peas~~"
	if got := value(article, "fields", "body"); got != body {
		t.Errorf("the text:\n%v\nwant\n%v", got, body)
	}
	elements := value(article, "fields", "elements")
	want := []string{
		"image", "text", "gallery", "embed", "button", "divider", "text", "columns", "downloads", "faq",
		"article-list", "text",
	}
	if got := elementTypes(elements); !slices.Equal(got, want) {
		t.Fatalf("the elements: %v, want %v", got, want)
	}
	element := func(i int, keys ...string) any {
		return value(elements.([]any)[i].(yaml.MapSlice), keys...)
	}
	checks := []struct {
		name string
		got  any
		want any
	}{
		{"the image, its caption of its own", element(0, "caption"), "The first tomatoes"},
		{"the image, the description of its file", element(0, "alt"), nil},
		{"the quote", element(1, "body"), "> Gardening is cheaper than therapy.\\\n> And you get tomatoes.\\\n> — A member"},
		{"the gallery", len(element(2, "images").([]any)), 2},
		{"the second image of the gallery", element(2, "images", "1"), "ref:/media/2024/05/bohnen-ernte.jpg"},
		{"the video", element(3, "url"), "https://www.youtube.com/watch?v=dQw4w9WgXcQ"},
		{"the button", element(4, "link"), "ref:/about/team"},
		{"the button in the middle", element(4, "center"), true},
		{"the table", element(6, "body"), ": When to plant\n| Plant | Month |\n|---|---|\n| Tomatoes | May \\| June |"},
		{"the columns", element(7, "layout"), "2:1"},
		{"the right column", element(7, "columns", "1", "elements", "0", "alt"), "Green beans"},
		{"the file", element(8, "files", "0"), "ref:/media/2024/01/program.pdf"},
		{"the questions", element(9, "body"), "## When do we meet?\n\nEvery Saturday at ten.\n\n## What does it cost?\n\nNothing."},
		{"the latest posts", element(10, "limit"), 4},
		{"the text after them", element(11, "body"), "Sunny\n\n`plant(tomato)`\\\n`water(daily)`\n\n" +
			"Underlined and m^2^.\\\nNext line with\n\n[A sun](https://cdn.elsewhere.example/sun.png)\n\nin it."},
	}
	for _, check := range checks {
		if check.got != check.want {
			t.Errorf("%s: %#v, want %#v", check.name, check.got, check.want)
		}
	}
	imported := plan(t, Options{})
	for _, reason := range []string{
		"acme/weather-widget of a plugin", "lost its indentation",
		"an image of cdn.elsewhere.example became a link to it",
	} {
		if !hasNote(imported, "Hello & welcome", reason) {
			t.Errorf("not named: %s (%v)", reason, imported.Notes)
		}
	}
}

// What the classic editor wrote becomes paragraphs at its blank lines and line breaks at its single ones; its
// shortcodes become what the blocks would make ([caption], [gallery], a video's address alone on a line), those of
// plugins and page builders are taken away and named, and a bracket that only looks like one stays.
func TestTheClassicEditorAndItsShortcodes(t *testing.T) {
	imported := plan(t, Options{})
	article := pageAt(t, imported, "posts/classic.yaml").Model
	if body := value(article, "fields", "body"); body != "This was written in the classic editor.\\\nIt has a line break." {
		t.Errorf("the paragraphs: %q", body)
	}
	elements := value(article, "fields", "elements")
	if got := elementTypes(elements); !slices.Equal(got, []string{"image", "gallery", "embed", "text"}) {
		t.Fatalf("the elements: %v", got)
	}
	image := elements.([]any)[0].(yaml.MapSlice)
	if value(image, "caption") != "Tomatoes in May" || value(image, "alt") != "Tomatoes" {
		t.Errorf("[caption]: %v", image)
	}
	gallery := value(elements.([]any)[1].(yaml.MapSlice), "images")
	if !slices.Equal(gallery.([]any), []any{"ref:/media/2024/05/bohnen-ernte.jpg", "ref:/media/2024/05/tomatoes.jpg"}) {
		t.Errorf("[gallery ids]: %v", gallery)
	}
	text := value(elements.([]any)[3].(yaml.MapSlice), "body")
	want := "Text inside a page builder.\n\n" +
		"Back to [the first post](ref:/posts/hello-world), to [the news](ref:/posts) and to " +
		"[another site](https://other.example/page). A [program](ref:/media/2024/01/program.pdf) and an \\[escaped\\] code." +
		"\n\n## Second part\n\n3. three\n4. four\n\nkeep\\\nthis"
	if text != want {
		t.Errorf("the rest:\n%v\nwant\n%v", text, want)
	}
	if !hasNote(imported, "A classic post", "[contact-form-7]") || !hasNote(imported, "A classic post", "page builder") {
		t.Errorf("the shortcodes of plugins are named: %v", imported.Notes)
	}
}

// A page holds the reusable blocks it uses; media and text side by side become two columns, the image on the side
// WordPress showed it.
func TestAPageHoldsItsReusableBlocksAndColumns(t *testing.T) {
	page := pageAt(t, plan(t, Options{}), "about/index.yaml").Model
	if body := value(page, "fields", "body"); body != "We are a club of gardeners.\n\nJoin us on **Saturdays**!" {
		t.Errorf("the text with the reusable block: %q", body)
	}
	columns := value(page, "fields", "elements", "0")
	if value(columns.(yaml.MapSlice), "columns", "0", "elements", "0", "body") != "Our garden in spring." ||
		value(columns.(yaml.MapSlice), "columns", "1", "elements", "0", "image") != "ref:/media/2024/05/tomatoes.jpg" {
		t.Errorf("media and text: %v", columns)
	}
}

// The attachments become files below the folder of the media, in the folders they had below wp-content/uploads and
// with names safe for an address, with their descriptions, captions and the titles of documents; the address of a
// file is where it is fetched from, its path below the uploads where an archive holds it.
func TestTheAttachmentsBecomeFilesWithTheirDescriptions(t *testing.T) {
	imported := plan(t, Options{Media: "files"})
	want := []siteimport.File{
		{
			Path: "files/2024/01/program.pdf", URL: "https://garden.example/wp-content/uploads/2024/01/program.pdf",
			Upload: "2024/01/program.pdf", Title: "Program 2024",
		},
		{
			Path: "files/2024/05/bohnen-ernte.jpg", URL: "https://garden.example/wp-content/uploads/2024/05/Bohnen%20Ernte.JPG",
			Upload: "2024/05/Bohnen Ernte.JPG",
		},
		{
			Path: "files/2024/05/tomatoes.jpg", URL: "https://garden.example/wp-content/uploads/2024/05/tomatoes.jpg",
			Upload: "2024/05/tomatoes.jpg", Alt: "Red tomatoes on the vine", Caption: "Our first harvest",
		},
	}
	if len(imported.Files) != len(want) {
		t.Fatalf("the files: %v", imported.Files)
	}
	for i, file := range imported.Files {
		if *file != want[i] {
			t.Errorf("file %d: %+v, want %+v", i, *file, want[i])
		}
	}
	if meta := imported.Files[2].Meta(); meta["alt"] != "Red tomatoes on the vine" || meta["caption"] != "Our first harvest" ||
		len(meta) != 2 {
		t.Errorf("the metadata: %v", meta)
	}
}

// A file that could not be fetched is shown nowhere: an image element that shows it is a link to its old address, a
// gallery keeps its other images, a cover image goes, and a link to it leads to its old address.
func TestAFileThatCouldNotBeFetchedIsShownNowhere(t *testing.T) {
	imported := plan(t, Options{Missing: map[string]bool{"media/2024/05/tomatoes.jpg": true, "media/2024/01/program.pdf": true}})
	article := pageAt(t, imported, "posts/hello-world.yaml").Model
	if value(article, "fields", "image") != nil {
		t.Errorf("the cover image is still there")
	}
	out, err := pageAt(t, imported, "posts/hello-world.yaml").YAML()
	if err != nil || strings.Contains(string(out), "ref:/media/2024/05/tomatoes.jpg") ||
		strings.Contains(string(out), "ref:/media/2024/01/program.pdf") {
		t.Errorf("a missing file is still shown: %v\n%s", err, out)
	}
	classic, _ := pageAt(t, imported, "posts/classic.yaml").YAML()
	if !strings.Contains(string(classic), "[program](https://garden.example/wp-content/uploads/2024/01/program.pdf)") {
		t.Errorf("a link to a missing file leads to its old address:\n%s", classic)
	}
	if !hasNote(imported, "Hello & welcome", "could not be fetched") {
		t.Errorf("not named: %v", imported.Notes)
	}
}

// An address an old site wrote with the quotes of its attribute escaped (src=\"…\") is read without them, and what
// names no address is named without a host.
func TestAnAddressWithEscapedQuotesIsReadAsMeant(t *testing.T) {
	export := &Export{Link: "https://garden.example", Language: "en-US", Authors: map[string]string{}, Items: []Item{{
		ID: 1, Type: "post", Status: "publish", Title: "An old post", Slug: "old", Date: "2016-04-12 10:00:00",
		Link:    "https://garden.example/old/",
		Content: `<p>Before <img src=\"https://www.gravatar.com/avatar/abc?s=180\" alt="A face"> after</p><audio></audio>`,
	}}}
	imported := Convert(export, Options{Now: now})
	for _, reason := range []string{"an image of gravatar.com became a link to it", "an audio was not taken"} {
		if !hasNote(imported, "An old post", reason) {
			t.Errorf("not named: %s (%v)", reason, imported.Notes)
		}
	}
	out, err := pageAt(t, imported, "posts/old.yaml").YAML()
	if err != nil || !strings.Contains(string(out), "(https://www.gravatar.com/avatar/abc?s=180)") {
		t.Errorf("the image is no link to its address: %v\n%s", err, out)
	}
}

// A link to an anchor leads to it where the page has it: the id of a paragraph is its anchor. Where the page has
// none, which publishing refuses (a footnote of the block editor, an item of a list, an id nowhere), a link in the
// page becomes its text, a link into another page leads to that page; both are named.
func TestLinksToAnchorsLeadWhereThereIsOne(t *testing.T) {
	export := &Export{Link: "https://garden.example", Language: "en-US", Authors: map[string]string{}, Items: []Item{
		{
			ID: 1, Type: "post", Status: "publish", Title: "Footnotes", Slug: "footnotes", Date: "2022-05-24 10:00:00",
			Link: "https://garden.example/footnotes/",
			Content: `<p>Most sites<sup><a href="#footnote">1</a></sup> and a letter<sup data-fn="f1" class="fn">` +
				`<a href="#f1-uuid" id="f1-uuid-link">2</a></sup>.</p>` +
				`<h3>Best?<a href="#text">*</a></h3>` +
				`<p id="footnote" class="has-small-font-size">1 Counted in May.</p>` +
				`<ol class="wp-block-footnotes"><li id="f1-uuid">The letter. <a href="#f1-uuid-link">back</a></li></ol>` +
				`<p>See <a href="https://garden.example/beds/#part-two">part two</a> and ` +
				`<a href="https://garden.example/beds/#raised">the raised beds</a>.</p>`,
		},
		{
			ID: 2, Type: "post", Status: "publish", Title: "Beds", Slug: "beds", Date: "2022-05-20 10:00:00",
			Link: "https://garden.example/beds/", Content: `<h2 id="raised">Raised beds</h2><p>Built of larch.</p>`,
		},
	}}
	imported := Convert(export, Options{Now: now})
	out, err := pageAt(t, imported, "posts/footnotes.yaml").YAML()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"[1](#footnote)", "1 Counted in May. {#footnote .small}", "^2^", "back",
		"[part two](ref:/posts/beds)", "[the raised beds](ref:/posts/beds#raised)"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"(#f1-uuid", "(#text)", "#part-two"} {
		if strings.Contains(string(out), unwanted) {
			t.Errorf("a link to an anchor the page has not: %q\n%s", unwanted, out)
		}
	}
	for _, reason := range []string{"a link to a place in the page became its text",
		"a link to a place in another page leads to that page"} {
		if !hasNote(imported, "Footnotes", reason) {
			t.Errorf("not named: %s (%v)", reason, imported.Notes)
		}
	}
}

// The menu with the most entries becomes the navigation: its entries in their order, those below one as its
// children, each to the page it named, a category to the overview of the posts, another site to its address.
func TestTheMenuBecomesTheNavigation(t *testing.T) {
	out, err := plan(t, Options{}).NavigationYAML()
	want := `type: navigation
title: Navigation
fields:
  items:
  - label: About us
    url: ref:/about
    children:
    - label: The team
      url: ref:/about/team
  - label: News
    url: ref:/posts
  - label: Seeds
    url: https://seeds.example/
`
	if err != nil || string(out) != want {
		t.Errorf("the navigation:\n%s\nwant\n%s", out, want)
	}
}

// With the drafts, those not published come too, offline from the time of the import, and named; a draft without a
// name of its own takes it from its title.
func TestDraftsComeOfflineWhenAskedFor(t *testing.T) {
	imported := plan(t, Options{Drafts: true})
	draft := pageAt(t, imported, "posts/an-idea.yaml").Model
	if value(draft, "meta", "offline_at") != siteimport.QuotedTime("2026-12-03T10:00") || value(draft, "meta", "date") != nil {
		t.Errorf("the draft: %v", draft)
	}
	if !hasNote(imported, "An idea", "a draft in WordPress") || imported.Skipped["not published (draft)"] != 0 {
		t.Errorf("the draft is named: %v %v", imported.Notes, imported.Skipped)
	}
}

// Every page of the import is one Camus takes: its YAML reads as a page, and the check of a publish finds nothing
// wrong with it against the types of the core.
func TestEveryPageOfTheImportPassesTheCheckOfThePublish(t *testing.T) {
	registry := schema.NewRegistry(schema.Core())
	for _, opts := range []Options{{}, {Drafts: true}, {Missing: map[string]bool{"media/2024/05/tomatoes.jpg": true}}} {
		for _, page := range plan(t, opts).Pages {
			data, err := page.YAML()
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := model.Parse(page.Path, data)
			if err != nil {
				t.Errorf("%s: %v\n%s", page.Path, err, data)
				continue
			}
			if problems := registry.CheckModel(parsed, time.UTC); len(problems) > 0 {
				t.Errorf("%s: %v\n%s", page.Path, problems, data)
			}
		}
	}
}

// A line of HTML becomes a line of the block syntax that the parser of Camus reads as the same text: marks where
// they begin and end at a word, without them inside one; brackets, braces and carets escaped, stars and underscores
// between words left as they are; a paragraph that would begin another kind of block protected.
func TestALineOfHTMLReadsAsTheSameText(t *testing.T) {
	for _, tc := range []struct{ html, want string }{
		{`<p>A <strong>bold </strong>word</p>`, `A **bold** word`},
		{`<p><em>All of it</em></p>`, `_All of it_`},
		{`<p>un<b>der</b>line</p>`, `underline`},
		{`<p>CO<sub>2</sub> and m<sup>2</sup></p>`, `CO~2~ and m^2^`},
		{`<p>Use <code>a_b *c*</code> here</p>`, "Use `a_b *c*` here"},
		{`<p>5 * 3 = 15 and a_b_c</p>`, `5 * 3 = 15 and a_b_c`},
		{`<p>*really* _this_</p>`, `\*really\* \_this\_`},
		{`<p>[note] {x} a^b</p>`, `\[note\] \{x} a\^b`},
		{`<p>- not a list</p>`, `\- not a list`},
		{`<p>## not a heading</p>`, `\## not a heading`},
		{`<p>First<br>second</p>`, "First\\\nsecond"},
		{`<p><a href="https://example.org/a (b)">a link</a></p>`, `[a link](https://example.org/a%20%28b%29)`},
		{`<p><a href="javascript:alert(1)">no link</a></p>`, `no link`},
		{`<p><a href="mailto:anna@garden.example">mail</a></p>`, `[mail](mailto:anna@garden.example)`},
		{`<h4 id="x-1">Deep</h4>`, `### Deep {#x-1}`},
		{`<p class="has-text-align-center">Middle</p>`, `Middle {.center}`},
		{`<ol start="2"><li>two<ol><li>a</li></ol></li><li>three</li></ol>`, "2. two\n  1. a\n3. three"},
	} {
		planning := &planner{
			opts: Options{Posts: "posts", Media: "media"}, byID: map[int]*Item{},
			hosts: map[string]bool{"garden.example": true}, byOldPath: map[string]string{},
			files: map[string]*siteimport.File{}, fileByOld: map[string]string{}, taken: map[string]bool{},
			skipped: map[string]int{},
		}
		planning.notes = siteimport.NewNotes(planning.skipped)
		body, _ := siteimport.Convert(tc.html, &pageSite{planner: planning, item: &Item{}})
		if body != tc.want {
			t.Errorf("%s: %q, want %q", tc.html, body, tc.want)
		}
		if plain := theme.PlainText(body); strings.ContainsAny(plain, "*_~^") && !strings.ContainsAny(tc.html, "*_~^") {
			t.Errorf("%s: a mark was not read as one: %q", tc.html, plain)
		}
	}
}
