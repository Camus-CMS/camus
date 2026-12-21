package typo3

import (
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// elementsPlan plans a site of two pages: the home page and a page with the content elements given (uids from 1, in
// their order), with the photo of the garden club as file 1 and the items of the Bootstrap Package given.
func elementsPlan(t *testing.T, elements [][]string, items ...row) (string, string) {
	t.Helper()
	rows := []row{
		{"pages", 1, []string{"pid", "0", "title", "Garden Club", "slug", "/", "doktype", "1", "is_siteroot", "1"}, nil},
		{"pages", 2, []string{"pid", "1", "title", "Tour", "slug", "/tour", "doktype", "1", "sorting", "1"}, nil},
		{"tx_news_domain_model_news", 1, []string{"pid", "1", "title", "First harvest", "path_segment", "first-harvest"},
			nil},
		{"sys_file", 1, []string{
			"storage", "1", "identifier", "/photos/tomatoes.jpg", "name", "tomatoes.jpg", "sha1", sha1Of(photoContent),
		}, nil},
		{"sys_file", 2, []string{
			"storage", "1", "identifier", "/photos/beans.jpg", "name", "beans.jpg", "sha1", sha1Of("beans"),
		}, nil},
	}
	for i, fields := range elements {
		rows = append(rows, row{"tt_content", i + 1, append([]string{
			"pid", "2", "sorting", strconv.Itoa(i + 1), "colPos", "0", "sys_language_uid", "0",
		}, fields...), nil})
	}
	rows = append(rows, items...)
	export, _ := readTest(t, exportXML([]heldFile{{"tomatoes.jpg", photoContent}, {"beans.jpg", "beans"}}, rows...))
	plan := Convert(export, Options{
		Address: "https://garden.example.org", Location: time.UTC, Now: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC),
	})
	tour, _ := pageOf(t, plan, "tour.yaml")
	var notes []string
	for _, note := range plan.Notes {
		notes = append(notes, note.Reason)
	}
	return tour, strings.Join(notes, "\n")
}

// reference is a file reference of an element or an item: the file, the record, the field.
func reference(uid, file int, table string, foreign int, field string) row {
	return row{"sys_file_reference", uid, []string{
		"uid_local", strconv.Itoa(file), "tablenames", table, "uid_foreign", strconv.Itoa(foreign), "fieldname", field,
		"sorting_foreign", strconv.Itoa(uid),
	}, nil}
}

func TestTheLinksOfTYPO3LeadToThePagesAndFilesOfTheImport(t *testing.T) {
	tour, _ := elementsPlan(t, [][]string{{"CType", "text", "header", "Links", "bodytext", `<p>` +
		`<a href="t3://page?uid=1">home</a>, ` +
		`<a href="t3://file?uid=1">the photo</a>, ` +
		`<a href="t3://record?identifier=tx_news&amp;uid=1">the news</a>, ` +
		`<a href="t3://email?email=club@example.org">mail</a>, ` +
		`<a href="t3://url?url=https://seeds.example.org/">seeds</a>, ` +
		`<a href="2#1">this element</a>, ` +
		`<a href="https://garden.example.org/tour">the old address</a>, ` +
		`<a href="https://garden.example.org/fileadmin/photos/tomatoes.jpg">the old file</a>, ` +
		`<a href="https://garden.example.org/fileadmin/_processed_/a/b/csm_tomatoes_0123456789.jpg">a size</a>, ` +
		`<a href="t3://page?uid=99">gone</a>.</p>`,
	}})
	contains(t, "the links", tour, "[home](ref:/)", "[the photo](ref:/media/photos/tomatoes.jpg)",
		"[the news](ref:/news/first-harvest)", "[mail](mailto:club@example.org)", "[seeds](https://seeds.example.org/)",
		"## Links {#c1}", "[this element](ref:/tour#c1)", "[the old address](ref:/tour)", "[the old file](ref:/media/photos/tomatoes.jpg)",
		"[a size](ref:/media/photos/tomatoes.jpg)", "gone.")
	if strings.Contains(tour, "uid=99") {
		t.Errorf("a link to what was not taken stays a link:\n%s", tour)
	}
}

func TestTextWithImagesBesideItBecomesColumns(t *testing.T) {
	tour, _ := elementsPlan(t, [][]string{{
		"CType", "textmedia", "header", "Tomatoes", "bodytext", "<p>Red and ripe.</p>", "imageorient", "25",
	}}, reference(1, 1, "tt_content", 1, "assets"))
	contains(t, "the text beside its image", tour, "type: columns", `layout: "1:1"`, "Red and ripe.",
		"image: ref:/media/photos/tomatoes.jpg")
}

func TestTheElementsOfTheBootstrapPackage(t *testing.T) {
	item := func(table string, uid, element int, fields ...string) row {
		return row{table, uid, append([]string{"tt_content", strconv.Itoa(element), "sorting", strconv.Itoa(uid)},
			fields...), nil}
	}
	tour, _ := elementsPlan(t, [][]string{
		{"CType", "panel", "header", "Opening hours", "bodytext", "<p>Saturdays from ten.</p>"},
		{"CType", "quote", "bodytext", "<p>Gardening is slow.</p>", "quote_source", "A member"},
		{"CType", "card_group"},
		{"CType", "accordion"},
		{"CType", "carousel"},
	},
		item("tx_bootstrappackage_card_group_item", 1, 3, "header", "Tomatoes", "bodytext", "<p>Red.</p>",
			"link", "t3://page?uid=1", "link_title", "More"),
		item("tx_bootstrappackage_card_group_item", 2, 3, "header", "Beans", "bodytext", "<p>Green.</p>"),
		reference(1, 2, "tx_bootstrappackage_card_group_item", 2, "image"),
		item("tx_bootstrappackage_accordion_item", 1, 4, "header", "Who may join?", "bodytext", "<p>Everybody.</p>"),
		item("tx_bootstrappackage_carousel_item", 1, 5, "header", "Summer", "bodytext", "<p>The beds in June.</p>"),
		reference(2, 1, "tx_bootstrappackage_carousel_item", 1, "image"),
	)
	contains(t, "the panel", tour, "type: note", "title: Opening hours", "body: Saturdays from ten.")
	contains(t, "the quote", tour, "> Gardening is slow.", "— A member")
	contains(t, "the cards", tour, "type: columns", "### Tomatoes", "type: button", "label: More", "link: ref:/",
		"### Beans", "image: ref:/media/photos/beans.jpg")
	contains(t, "the accordion", tour, "type: faq", "## Who may join?", "Everybody.")
	contains(t, "the carousel", tour, "### Summer", "The beds in June.", "image: ref:/media/photos/tomatoes.jpg")
}

func TestWhatCamusDoesNotHaveIsNamed(t *testing.T) {
	_, notes := elementsPlan(t, [][]string{
		{"CType", "form_formframework"},
		{"CType", "felogin_login"},
		{"CType", "list", "list_type", "shop_basket"},
		{"CType", "menu_sitemap"},
		{"CType", "shortcut", "records", "tt_content_99"},
	})
	contains(t, "the notes", notes, "a form was not taken: build it again as a page of the type Form",
		"the sign-in of TYPO3 was not taken: Camus has visitor accounts of its own",
		"the plugin shop_basket was not taken",
		"the menu menu_sitemap was not taken: Camus makes such lists in other ways",
		"an inserted content element that is not in the export was not taken")
}

func TestAnInsertedElementShowsItsContent(t *testing.T) {
	tour, _ := elementsPlan(t, [][]string{
		{"CType", "text", "bodytext", "<p>Bring gloves.</p>", "colPos", "1"},
		{"CType", "shortcut", "records", "tt_content_1"},
	})
	if strings.Count(tour, "Bring gloves.") < 1 {
		t.Errorf("the inserted element is not shown:\n%s", tour)
	}
}

// An element that shows itself ten times was converted 10⁵ times, five deep: 600 MB from an export of a few
// kilobytes. What a page takes in from elsewhere counts: a thousand times at most.
func TestAnElementThatShowsItselfIsTakenAThousandTimesAtMost(t *testing.T) {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	tour, notes := elementsPlan(t, [][]string{
		{"CType", "text", "bodytext", "<p>Bring gloves.</p>"},
		{"CType", "shortcut", "records", "tt_content_1," + strings.Repeat("tt_content_2,", 10)},
	})
	runtime.ReadMemStats(&after)
	if megabytes := (after.TotalAlloc - before.TotalAlloc) >> 20; megabytes > 50 {
		t.Errorf("the plan took %d MB", megabytes)
	}
	if !strings.Contains(tour, "Bring gloves.") {
		t.Errorf("the inserted element is not shown:\n%s", tour)
	}
	if !strings.Contains(notes, "content inserted from elsewhere more than 1000 times was not taken") {
		t.Errorf("the notes:\n%s", notes)
	}
}
