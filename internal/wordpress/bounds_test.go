package wordpress

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/siteimport"
)

// The exports of these tests are made to make the import do far more than they are large: content that inserts
// itself, shortcodes inside each other. Each is planned in a fraction of a second, with little memory.

// exportWith is an export of WordPress with items (see itemXML).
func exportWith(t *testing.T, items ...string) *Export {
	t.Helper()
	export, err := ReadWXR(strings.NewReader(`<?xml version="1.0" encoding="UTF-8" ?><rss version="2.0" ` +
		`xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">` +
		`<channel><title>Garden Club</title><link>https://garden.example</link><wp:wxr_version>1.2</wp:wxr_version>` +
		`<wp:base_site_url>https://garden.example</wp:base_site_url>` + strings.Join(items, "") + `</channel></rss>`))
	if err != nil {
		t.Fatal(err)
	}
	return export
}

// itemXML is a published item of an export: its number, post type, name and content.
func itemXML(id int, postType, name, content string) string {
	return fmt.Sprintf(`<item><title>%s</title><link>https://garden.example/%s/</link>`+
		`<content:encoded><![CDATA[%s]]></content:encoded><wp:post_id>%d</wp:post_id><wp:post_name>%s</wp:post_name>`+
		`<wp:status>publish</wp:status><wp:post_parent>0</wp:post_parent><wp:post_type>%s</wp:post_type></item>`,
		name, name, content, id, name, postType)
}

// planned plans an export, with the megabytes that took.
func planned(export *Export) (*siteimport.Plan, uint64) {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	imported := Convert(export, Options{Now: now})
	runtime.ReadMemStats(&after)
	return imported, (after.TotalAlloc - before.TotalAlloc) >> 20
}

// A reusable block that holds itself sixteen times was converted 16⁵ times, five deep: 1.9 GB from an export of 1 KB.
// What a page takes in from elsewhere counts: a thousand times at most.
func TestAReusableBlockThatHoldsItselfIsTakenAThousandTimesAtMost(t *testing.T) {
	block := strings.Repeat(`<!-- wp:block {"ref":30} /-->`, 16) +
		`<!-- wp:paragraph --><p>Join us on Saturdays!</p><!-- /wp:paragraph -->`
	imported, megabytes := planned(exportWith(t,
		itemXML(30, "wp_block", "join-us", block),
		itemXML(1, "post", "hello-world", `<!-- wp:block {"ref":30} /-->`)))
	if megabytes > 500 { // without the limit 1.9 GB; with it 25 MB, and 290 MB with the race detector
		t.Errorf("the plan took %d MB", megabytes)
	}
	if !strings.Contains(fmt.Sprint(pageAt(t, imported, "posts/hello-world.yaml").Model), "Join us on Saturdays!") {
		t.Error("the block is on the post")
	}
	if !hasNote(imported, "hello-world", "content inserted from elsewhere more than 1000 times was not taken") {
		t.Errorf("the notes: %v", imported.Notes)
	}
}

// Shortcodes of plugins inside each other were searched again inside each one: 2000 of them, 18 KB, held 740 MB, and
// a thousand times as many opening tags of a name as closing ones took a second for 20,000 of them, four for 40,000.
// They are read once now; deeper than 32 they stay as they are written, beyond 100,000 too.
func TestShortcodesInsideEachOtherAreReadOnce(t *testing.T) {
	nested := strings.Repeat("[box_]", 2000) + "Inside" + strings.Repeat("[/box_]", 2000)
	imported, megabytes := planned(exportWith(t, itemXML(1, "post", "nested", nested)))
	if megabytes > 50 {
		t.Errorf("2000 shortcodes inside each other: %d MB", megabytes)
	}
	if body := fmt.Sprint(pageAt(t, imported, "posts/nested.yaml").Model); !strings.Contains(body, "Inside") ||
		strings.Count(body, "\\[box_\\]") != 2000-33 {
		t.Errorf("2000 shortcodes inside each other: %.200s", body)
	}
	if !hasNote(imported, "nested", "shortcodes inside each other more than 32 deep stay as they are written") {
		t.Errorf("the notes: %v", imported.Notes)
	}

	// Planning takes about as long as finding the tags once (a fifth of a second, with the race detector four seconds);
	// it took a hundred times as long.
	opened := strings.Repeat(`[box_ color="green"]`, 80_000) + "Inside[/box_]"
	export := exportWith(t, itemXML(1, "post", "opened", opened))
	began := time.Now()
	shortcodeTag.FindAllStringSubmatchIndex(opened, -1)
	finding := time.Since(began)
	done := make(chan *siteimport.Plan, 1)
	go func() { done <- Convert(export, Options{Now: now}) }()
	select {
	case imported = <-done:
		if body := fmt.Sprint(pageAt(t, imported, "posts/opened.yaml").Model); !strings.Contains(body, "Inside") {
			t.Errorf("80,000 opening tags: %.200s", body)
		}
	case <-time.After(10 * finding):
		t.Errorf("80,000 opening tags: still planning after ten times %v, what finding the tags takes", finding)
	}

	many := strings.Repeat("[box_]", 100_010) + "Inside"
	imported, _ = planned(exportWith(t, itemXML(1, "post", "many", many)))
	if body := fmt.Sprint(pageAt(t, imported, "posts/many.yaml").Model); strings.Count(body, "\\[box_\\]") != 10 {
		t.Errorf("100,010 shortcodes: %d left as they are", strings.Count(body, "\\[box_\\]"))
	}
	if !hasNote(imported, "many", "more than 100000 shortcodes: the rest stays as it is written") {
		t.Errorf("the notes: %v", imported.Notes)
	}
}
