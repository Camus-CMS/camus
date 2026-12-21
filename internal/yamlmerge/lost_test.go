package yamlmerge_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/yamlmerge"
)

func TestASaveOverTheirsLosesWhatTheyChangedAndItDoesNotKeep(t *testing.T) {
	// they changed the title, the tags and the body of the first element, and removed the body of the page; the version
	// saved over theirs began from base: it changed the teaser and, like them, the tags
	theirs := strings.NewReplacer("title: Hello", "title: Hello World", "tags: [a, b]", "tags: [a, b, c]",
		"body: One", "body: One (live)", "  body: Long\n", "").Replace(base)
	final := strings.NewReplacer("teaser: Short", "teaser: Short and sweet", "tags: [a, b]", "tags: [a, b, c]").
		Replace(base)
	lost := yamlmerge.Lost(parse(t, base), parse(t, theirs), parse(t, final))
	if !slices.Equal(lost, []string{"/title", "/fields/body", "/fields/sidebar/id=one/body"}) {
		t.Errorf("lost %q", lost)
	}

	// a version that keeps their changes loses nothing, whatever else it changed
	kept := strings.Replace(theirs, "teaser: Short", "teaser: Short and sweet", 1)
	if lost := yamlmerge.Lost(parse(t, base), parse(t, theirs), parse(t, kept)); len(lost) != 0 {
		t.Errorf("kept, but lost %q", lost)
	}
	// nothing changed by them, nothing lost
	if lost := yamlmerge.Lost(parse(t, base), parse(t, base), parse(t, final)); len(lost) != 0 {
		t.Errorf("unchanged, but lost %q", lost)
	}
}

func TestATextKeepsTheirLinesWhenBothAreMerged(t *testing.T) {
	text := func(body string) string { return "title: T\nfields:\n  body: |\n" + body }
	origin := text("    one\n    two\n    three\n")
	theirs := text("    one\n    two (live)\n    three\n")
	both := text("    one (ours)\n    two (live)\n    three\n")
	if lost := yamlmerge.Lost(parse(t, origin), parse(t, theirs), parse(t, both)); len(lost) != 0 {
		t.Errorf("their line is there, but lost %q", lost)
	}
	ours := text("    one (ours)\n    two\n    three\n")
	if lost := yamlmerge.Lost(parse(t, origin), parse(t, theirs), parse(t, ours)); !slices.Equal(lost,
		[]string{"/fields/body"}) {
		t.Errorf("their line is gone: lost %q", lost)
	}
	// a line they removed that is still there
	removed := text("    one\n    three\n")
	if lost := yamlmerge.Lost(parse(t, origin), parse(t, removed), parse(t, ours)); !slices.Equal(lost,
		[]string{"/fields/body"}) {
		t.Errorf("their removal is undone: lost %q", lost)
	}
	// the merge of a passage both changed with both lines, and with ours
	conflict := text("    one\n    two (ours)\n    three\n")
	merged := yamlmerge.Merge(parse(t, origin), parse(t, conflict), parse(t, theirs),
		map[string]yamlmerge.Choice{yamlmerge.PassagePath("/fields/body", 1): yamlmerge.Both})
	if lost := yamlmerge.Lost(parse(t, origin), parse(t, theirs), merged.Merged); len(lost) != 0 {
		t.Errorf("both lines kept, but lost %q", lost)
	}
	merged = yamlmerge.Merge(parse(t, origin), parse(t, conflict), parse(t, theirs), nil)
	if lost := yamlmerge.Lost(parse(t, origin), parse(t, theirs), merged.Merged); !slices.Equal(lost,
		[]string{"/fields/body"}) {
		t.Errorf("ours chosen: lost %q", lost)
	}
}

func TestWithoutABaseEveryDifferenceIsLost(t *testing.T) {
	lost := yamlmerge.Lost(nil, parse(t, "title: A\nfields: {x: 1, y: 2}\n"), parse(t, "title: A\nfields: {x: 1, y: 3}\n"))
	if !slices.Equal(lost, []string{"/fields/y"}) {
		t.Errorf("lost %q", lost)
	}
}
