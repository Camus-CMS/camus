package theme

import (
	"reflect"
	"sync"
	"testing"
)

// Every heading gets an anchor: its own where it has one, else one from its text by the rule of the editor, unique in
// the text; paragraphs and the anchors a text gives itself stay as they are.
func TestAnchoredGivesEveryHeadingAnAnchor(t *testing.T) {
	got := anchored("## Über uns\n\nText {#t}\n\n### Example\n\n### Example\n\n## Own {#example-2}\n\n## **Bold** and [Link](https://x.example)\n\n## !!!\n\n- one")
	var ids []string
	for _, b := range got {
		id := b.Kind + ":" + b.ID
		if b.Auto {
			id += " (auto)"
		}
		ids = append(ids, id)
	}
	want := []string{
		"h2:ueber-uns (auto)", "p:t", "h3:example (auto)", "h3:example-3 (auto)", "h2:example-2",
		"h2:bold-and-link (auto)", "h2:anchor (auto)", "ul:",
	}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("anchors: %v, want %v", ids, want)
	}
	if got[0].Text != "Über uns" || got[5].Text != "**Bold** and [Link](https://x.example)" {
		t.Errorf("the text of a heading stays as written: %+v", got)
	}
	// blocks itself is unchanged: only the anchors written into the text
	if b := blocks("## Über uns"); b[0].ID != "" {
		t.Errorf("blocks gives no anchors of its own: %+v", b)
	}
}

func TestAnchorNameFollowsTheEditor(t *testing.T) {
	for in, want := range map[string]string{
		"Über uns":                   "ueber-uns",
		"  Straße   und Café":        "strasse-und-cafe",
		"1. Das Wichtigste in Kürze": "1-das-wichtigste-in-kuerze",
		"Ein sehr langer Titel, der weit über vierzig Zeichen hinausgeht": "ein-sehr-langer-titel-der-weit-ueber-vie",
		"—":        "anchor",
		"C++ & Go": "c-go",
	} {
		if got := anchorName(in); got != want {
			t.Errorf("anchorName(%q) = %q, want %q", in, got, want)
		}
	}
}

// A table is read as text: a row per line, the cells between "|", with or without the pipes at the edges of Markdown
// and its line of dashes; an escaped "|" stays in its cell.
func TestTableReadsRowsAndCells(t *testing.T) {
	got := table("| Level | Who sees it |\n|---|:--:|\n| **Draft** | only you |\n\nLive|all \\| everyone\n| a || c |\n")
	want := [][]string{{"Level", "Who sees it"}, {"**Draft**", "only you"}, {"Live", "all | everyone"}, {"a", "", "c"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("table: %q, want %q", got, want)
	}
	if table("") != nil || table(42) != nil {
		t.Errorf("no text, no rows")
	}
}

func TestLinesAreTheLinesThatSaySomething(t *testing.T) {
	if got := lines("  Open the page.\r\n\n  Click **Save**.  \n"); !reflect.DeepEqual(got, []string{"Open the page.", "Click **Save**."}) {
		t.Errorf("lines: %q", got)
	}
}

// Pages are rendered side by side (a release renders its pages in parallel): the anchors of their headings are made at
// the same time and stay right.
func TestAnchorsAreMadeSideBySide(t *testing.T) {
	const heading = "Café für Ärztinnen in São Paulo"
	want := anchorName(heading)
	if want != "cafe-fuer-aerztinnen-in-sao-paulo" {
		t.Fatalf("the anchor alone: %q", want)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 200 {
				if got := anchorName(heading); got != want {
					t.Errorf("the anchor beside others: %q", got)
					return
				}
			}
		})
	}
	wg.Wait()
}
