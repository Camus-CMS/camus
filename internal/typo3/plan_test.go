package typo3

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/siteimport"
)

// photoContent is the content of the one file the export of the garden club holds.
const photoContent = "a photo of red tomatoes"

// gardenConfig is the configuration of the site of the garden club: English, with a German translation.
const gardenConfig = `base: 'https://garden.example.org/'
rootPageId: 1
languages:
  - {title: English, languageId: 0, base: /, locale: en_US.UTF-8}
  - {title: Deutsch, languageId: 1, base: /de/, locale: de_DE.UTF-8}
`

// gardenRows are the records of the site of a garden club: its tree of pages (with a shortcut, a link to another
// site, a hidden page, a folder of records and the trash), the content elements of its pages, two files, news, a
// German translation and redirects.
func gardenRows() []row {
	page := func(uid, pid int, sorting string, fields ...string) row {
		return row{"pages", uid, append([]string{"pid", strconv.Itoa(pid), "sorting", sorting, "doktype", "1"}, fields...), nil}
	}
	content := func(uid, pid int, sorting, ctype string, fields ...string) row {
		return row{"tt_content", uid, append([]string{
			"pid", strconv.Itoa(pid), "sorting", sorting, "CType", ctype, "colPos", "0", "sys_language_uid", "0",
		}, fields...), nil}
	}
	return []row{
		page(1, 0, "1", "title", "Garden Club", "slug", "/", "is_siteroot", "1"),
		page(2, 1, "1", "title", "About us", "slug", "/about-us", "description", "Who we are and what we grow"),
		page(3, 2, "1", "title", "Our beds", "slug", "/about-us/our-beds"),
		page(4, 1, "2", "title", "Program", "slug", "/program", "doktype", "4", "shortcut", "3"),
		page(5, 1, "3", "title", "Seed bank", "slug", "/seed-bank", "doktype", "3", "url", "https://seeds.example.org/"),
		page(6, 1, "4", "title", "Members", "slug", "/members", "hidden", "1"),
		page(7, 1, "5", "title", "Records", "doktype", "254"),
		page(8, 1, "6", "title", "News", "slug", "/news"),
		page(9, 1, "7", "title", "Recycler", "doktype", "255"),
		page(10, 9, "1", "title", "Old stuff", "slug", "/old-stuff"),
		page(11, 1, "1", "title", "Über uns", "slug", "/ueber-uns", "sys_language_uid", "1", "l10n_parent", "2"),

		content(1, 1, "1", "text", "header", "Welcome", "bodytext", `<p>We grow <strong>tomatoes</strong> together. `+
			`Read <a href="t3://page?uid=2">about us</a>, see <a href="t3://page?uid=3#c4">the beds</a> or `+
			`write to <a href="mailto:club@example.org">us</a>.</p>`),
		content(2, 1, "2", "image", "header", "Harvest", "header_layout", "100"),
		content(3, 2, "1", "bullets", "bodytext", "Tomatoes\nBeans\nPumpkins"),
		content(4, 3, "1", "table", "header", "Beds", "bodytext", "Bed|Plant\nA|Tomatoes\nB|Beans",
			"table_header_position", "1"),
		content(5, 3, "2", "uploads", "header", "Plans"),
		content(6, 2, "2", "text", "header", "Secret", "hidden", "1"),
		content(7, 2, "3", "div"),
		content(8, 2, "4", "html", "bodytext", "<p>Our old widget</p>"),
		content(9, 8, "1", "news_pi1"),
		content(10, 2, "5", "accordion", "header", "Questions"),
		content(11, 2, "1", "bullets", "sys_language_uid", "1", "l18n_parent", "3", "bodytext", "Tomaten\nBohnen"),
		content(12, 1, "3", "menu_subpages", "pages", "2"),
		{"tx_bootstrappackage_accordion_item", 1, []string{
			"tt_content", "10", "sorting", "1", "header", "When do we meet?", "bodytext", "<p>Every Saturday.</p>",
		}, nil},
		{"tx_bootstrappackage_accordion_item", 2, []string{
			"tt_content", "10", "sorting", "2", "header", "Who may join?", "bodytext", "<p>Everybody.</p>",
		}, nil},

		{"tx_news_domain_model_news", 1, []string{
			"pid", "7", "title", "First harvest", "path_segment", "first-harvest", "datetime", "1717236000",
			"teaser", "Tomatoes at last", "bodytext", "<p>The first tomatoes are ripe.</p>", "sys_language_uid", "0",
		}, nil},
		{"tx_news_domain_model_news", 2, []string{
			"pid", "7", "title", "Seed catalog", "type", "2", "externalurl", "https://seeds.example.org/catalog",
		}, nil},
		{"tx_news_domain_model_news", 3, []string{
			"pid", "7", "title", "Erste Ernte", "path_segment", "erste-ernte", "datetime", "1717236000",
			"bodytext", "<p>Die ersten Tomaten sind reif.</p>", "sys_language_uid", "1", "l10n_parent", "1",
		}, nil},

		{"sys_file_storage", 1, []string{"name", "fileadmin", "configuration", `<T3FlexForms><data><sheet index="sDEF">` +
			`<language index="lDEF"><field index="basePath"><value index="vDEF">fileadmin/</value></field>` +
			`</language></sheet></data></T3FlexForms>`}, nil},
		{"sys_file", 1, []string{
			"storage", "1", "identifier", "/photos/tomatoes.jpg", "name", "tomatoes.jpg", "sha1", sha1Of(photoContent),
		}, nil},
		{"sys_file", 2, []string{
			"storage", "1", "identifier", "/documents/bed-plan.pdf", "name", "bed-plan.pdf",
			"sha1", "0123456789abcdef0123456789abcdef01234567",
		}, nil},
		{"sys_file_metadata", 1, []string{
			"file", "1", "sys_language_uid", "0", "alternative", "Red tomatoes on the vine",
			"description", "Our first harvest",
		}, nil},
		{"sys_file_reference", 1, []string{
			"uid_local", "1", "tablenames", "tt_content", "fieldname", "image", "uid_foreign", "2",
			"sorting_foreign", "1",
		}, nil},
		{"sys_file_reference", 2, []string{
			"uid_local", "2", "tablenames", "tt_content", "fieldname", "media", "uid_foreign", "5",
			"sorting_foreign", "1", "title", "The plan of the beds",
		}, nil},

		{"sys_redirect", 1, []string{"source_host", "*", "source_path", "/old-about", "target", "t3://page?uid=2"}, nil},
		{"sys_redirect", 2, []string{"source_host", "*", "source_path", "#^/blog/(.*)#", "is_regexp", "1"}, nil},
	}
}

// gardenPlan plans the import of the garden club, with its configuration unless bare.
func gardenPlan(t *testing.T, opts Options, bare bool) *siteimport.Plan {
	t.Helper()
	export, _ := readTest(t, exportXML([]heldFile{{"tomatoes.jpg", photoContent}}, gardenRows()...))
	if !bare {
		config, err := ReadSiteConfig("garden", []byte(gardenConfig))
		if err != nil {
			t.Fatal(err)
		}
		export.Sites = append(export.Sites, config)
	}
	if opts.Location == nil {
		opts.Location = time.UTC
	}
	if opts.Now.IsZero() {
		opts.Now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	}
	return Convert(export, opts)
}

// pageOf is the YAML of the page of a plan at a path, and its kind.
func pageOf(t *testing.T, plan *siteimport.Plan, pagePath string) (string, string) {
	t.Helper()
	for _, page := range plan.Pages {
		if page.Path == pagePath {
			data, err := page.YAML()
			if err != nil {
				t.Fatal(err)
			}
			return string(data), page.Kind
		}
	}
	var paths []string
	for _, page := range plan.Pages {
		paths = append(paths, page.Path)
	}
	t.Fatalf("no page %s among %v", pagePath, paths)
	return "", ""
}

// contains fails a test for every part the text does not hold.
func contains(t *testing.T, what, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%s lacks %q:\n%s", what, part, text)
		}
	}
}

func TestTheTreeOfPagesKeepsItsAddresses(t *testing.T) {
	plan := gardenPlan(t, Options{}, false)
	var paths []string
	for _, page := range plan.Pages {
		paths = append(paths, page.Path+" "+page.Kind)
	}
	want := []string{
		"index.yaml page", "about-us/index.yaml page", "about-us/our-beds.yaml page", "news/index.yaml page",
		"program.yaml redirect", "seed-bank.yaml redirect", "news/first-harvest.yaml article", "old-about.yaml redirect",
		"de/ueber-uns.yaml page", "de/news/index.yaml list", "de/news/erste-ernte.yaml article",
		"de/_navigation.yaml navigation",
	}
	for _, page := range want {
		if !slices.Contains(paths, page) {
			t.Errorf("no %s among %v", page, paths)
		}
	}
	if len(paths) != len(want) {
		t.Errorf("%d pages, want %d: %v", len(paths), len(want), paths)
	}
	home, _ := pageOf(t, plan, "index.yaml")
	contains(t, "the home page", home, "title: Garden Club", "## Welcome", "We grow **tomatoes** together.",
		"[about us](ref:/about-us)", "[the beds](ref:/about-us/our-beds#c4)", "[us](mailto:club@example.org)",
		"type: image\n    image: ref:/media/photos/tomatoes.jpg",
		"type: page-list\n    source: /about-us")
	if strings.Contains(home, "Harvest") {
		t.Errorf("a hidden heading (header_layout 100) is not shown:\n%s", home)
	}
	about, _ := pageOf(t, plan, "about-us/index.yaml")
	contains(t, "about us", about, "description: Who we are and what we grow", "- Tomatoes\n    - Beans\n    - Pumpkins",
		"type: divider", "Our old widget", "type: faq", "## When do we meet?", "Every Saturday.", "## Who may join?")
	if strings.Contains(about, "Secret") {
		t.Errorf("a hidden content element is not taken:\n%s", about)
	}
	beds, _ := pageOf(t, plan, "about-us/our-beds.yaml")
	contains(t, "our beds", beds, "## Beds {#c4}", "| Bed | Plant |\n    |---|---|\n    | A | Tomatoes |",
		"type: downloads\n    files:\n    - ref:/media/documents/bed-plan.pdf")
	program, _ := pageOf(t, plan, "program.yaml")
	contains(t, "the shortcut", program, "target: ref:/about-us/our-beds", "status: 302")
	seeds, _ := pageOf(t, plan, "seed-bank.yaml")
	contains(t, "the link to another site", seeds, "target: https://seeds.example.org/")
	old, _ := pageOf(t, plan, "old-about.yaml")
	contains(t, "the redirect of TYPO3", old, "target: ref:/about-us", "status: 301")

	nav, err := plan.NavigationYAML()
	if err != nil {
		t.Fatal(err)
	}
	contains(t, "the navigation", string(nav), "label: About us\n    url: ref:/about-us\n    children:\n"+
		"    - label: Our beds", "label: Program", "label: Seed bank\n    url: https://seeds.example.org/",
		"label: News\n    url: ref:/news")
	if strings.Contains(string(nav), "Members") || strings.Contains(string(nav), "Records") {
		t.Errorf("the navigation shows a hidden page or a folder of records:\n%s", nav)
	}
	for kind, count := range map[string]int{
		"hidden pages": 1, "hidden content elements": 1, "pages in the trash of TYPO3": 2,
		"folders of records (they are no pages)": 1, "news that are links to a page or an address": 1,
		"redirects by a pattern": 1,
	} {
		if plan.Skipped[kind] != count {
			t.Errorf("skipped %q: %d, want %d (%v)", kind, plan.Skipped[kind], count, plan.Skipped)
		}
	}
	if len(plan.Notes) != 1 || plan.Notes[0].Item != "page “About us”" ||
		plan.Notes[0].Reason != "custom HTML was taken as text: check it" ||
		plan.Notes[0].Link != "https://garden.example.org/about-us" {
		t.Errorf("the notes: %+v", plan.Notes)
	}
}

func TestNewsBecomeArticlesInTheFolderOfThePageThatListsThem(t *testing.T) {
	plan := gardenPlan(t, Options{Location: time.FixedZone("CEST", 2*60*60)}, false)
	article, _ := pageOf(t, plan, "news/first-harvest.yaml")
	contains(t, "the article", article, "type: article", "title: First harvest", `date: "2024-06-01T12:00"`,
		"teaser: Tomatoes at last", "body: The first tomatoes are ripe.")
	list, _ := pageOf(t, plan, "news/index.yaml")
	contains(t, "the page that listed them", list, "type: article-list\n    source: /news")

	plan = gardenPlan(t, Options{News: "garden/news"}, false)
	pageOf(t, plan, "garden/news/first-harvest.yaml")
}

func TestTranslationsGoIntoTheFoldersOfTheirLanguages(t *testing.T) {
	plan := gardenPlan(t, Options{}, false)
	if plan.Language != "en" || !slices.Equal(plan.Languages, []string{"de"}) {
		t.Errorf("the languages: %s %v", plan.Language, plan.Languages)
	}
	about, _ := pageOf(t, plan, "de/ueber-uns.yaml")
	contains(t, "the translation", about, "title: Über uns", "translation_of: ref:/about-us", "- Tomaten\n    - Bohnen")
	news, _ := pageOf(t, plan, "de/news/erste-ernte.yaml")
	contains(t, "the translated news", news, "translation_of: ref:/news/first-harvest", "Die ersten Tomaten sind reif.")
	nav, _ := pageOf(t, plan, "de/_navigation.yaml")
	contains(t, "the German navigation", nav, "translation_of: ref:/_navigation", "label: Über uns")

	// Without the configuration of the site, the import is told the address and the languages.
	bare := gardenPlan(t, Options{Address: "https://garden.example.org", Languages: map[int]string{1: "de"}}, true)
	if !slices.Equal(bare.Languages, []string{"de"}) {
		t.Errorf("the languages it was told: %v", bare.Languages)
	}
	pageOf(t, bare, "de/ueber-uns.yaml")
	// Told nothing, it takes the default language alone.
	alone := gardenPlan(t, Options{}, true)
	for _, page := range alone.Pages {
		if strings.HasPrefix(page.Path, "de/") {
			t.Errorf("a translation in a language it does not know: %s", page.Path)
		}
	}
	for _, note := range alone.Notes {
		if note.Link != "" {
			t.Errorf("a note links to the old page without the address of the old site: %+v", note)
		}
	}
}

func TestTheFilesComeFromTheExportOrTheOldSite(t *testing.T) {
	plan := gardenPlan(t, Options{}, false)
	files := map[string]siteimport.File{}
	for _, file := range plan.Files {
		files[file.Path] = *file
	}
	if photo := files["media/photos/tomatoes.jpg"]; photo.Upload != sha1Of(photoContent) ||
		photo.URL != "https://garden.example.org/fileadmin/photos/tomatoes.jpg" ||
		photo.Alt != "Red tomatoes on the vine" || photo.Caption != "Our first harvest" {
		t.Errorf("the file the export holds: %+v", photo)
	}
	if plan := files["media/documents/bed-plan.pdf"]; plan.Upload != "" ||
		plan.URL != "https://garden.example.org/fileadmin/documents/bed-plan.pdf" || plan.Title != "The plan of the beds" {
		t.Errorf("the file the export does not hold: %+v", plan)
	}

	// The files that could not be fetched: the pages show none of them (the report of the import names them).
	missing := gardenPlan(t, Options{Missing: map[string]bool{
		"media/documents/bed-plan.pdf": true, "media/photos/tomatoes.jpg": true,
	}}, false)
	beds, _ := pageOf(t, missing, "about-us/our-beds.yaml")
	home, _ := pageOf(t, missing, "index.yaml")
	if strings.Contains(beds, "downloads") || strings.Contains(home, "type: image") {
		t.Errorf("a missing file is still shown:\n%s\n%s", beds, home)
	}
	// Without the address of the old site, a file the export does not hold has nowhere to come from.
	bare := gardenPlan(t, Options{}, true)
	for _, file := range bare.Files {
		if file.URL != "" {
			t.Errorf("an address without the address of the site: %+v", *file)
		}
	}
}

func TestHiddenPagesComeOfflineWhenAsked(t *testing.T) {
	plan := gardenPlan(t, Options{Hidden: true}, false)
	members, _ := pageOf(t, plan, "members.yaml")
	contains(t, "the hidden page", members, "title: Members", `offline_at: "2026-12-03T12:00"`)
	found := false
	for _, note := range plan.Notes {
		found = found || (note.Item == "page “Members”" &&
			note.Reason == "it was hidden in TYPO3: it stays offline until its time “Offline from” is removed")
	}
	if !found {
		t.Errorf("no note on the hidden page: %+v", plan.Notes)
	}
}

// The configuration of a site may name any page its home page, one that lies below itself too. One above the trash it
// lies in ended the process with a stack overflow, one above itself took 16 GB in 20 seconds. The home page is taken
// from below the page above it.
func TestACircleInTheTreeOfPagesEnds(t *testing.T) {
	page := func(uid, pid, doktype int, title, slug string) row {
		return row{"pages", uid, []string{
			"pid", strconv.Itoa(pid), "doktype", strconv.Itoa(doktype), "title", title, "slug", slug,
		}, nil}
	}
	for _, circle := range []struct {
		name    string
		rows    []row
		trashed int
	}{
		{"home above the trash it lies in", []row{
			page(1, 2, 1, "Garden Club", "/"), page(2, 1, 255, "Trash", "/trash"), page(3, 2, 1, "Old", "/old"),
		}, 2},
		{"home above itself", []row{page(1, 1, 1, "Garden Club", "/"), page(2, 1, 1, "Tour", "/tour")}, 0},
	} {
		export, _ := readTest(t, exportXML(nil, circle.rows...))
		config, err := ReadSiteConfig("garden", []byte("base: 'https://garden.example.org/'\nrootPageId: 1\n"))
		if err != nil {
			t.Fatal(err)
		}
		export.Sites = append(export.Sites, config)
		done := make(chan *siteimport.Plan, 1)
		go func() { done <- Convert(export, Options{Location: time.UTC, Now: time.Now()}) }()
		select {
		case plan := <-done:
			pageOf(t, plan, "index.yaml")
			if trashed := plan.Skipped["pages in the trash of TYPO3"]; trashed != circle.trashed || len(plan.Pages) !=
				len(circle.rows)-circle.trashed {
				t.Errorf("%s: %d pages, %d in the trash", circle.name, len(plan.Pages), trashed)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: still planning after three seconds", circle.name)
		}
	}
}
