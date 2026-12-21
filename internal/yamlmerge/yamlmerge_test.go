package yamlmerge_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/yamlmerge"
)

func parse(t *testing.T, text string) yaml.MapSlice {
	t.Helper()
	doc, err := yamlmerge.Parse([]byte(text))
	if err != nil {
		t.Fatalf("parse %q: %v", text, err)
	}
	return doc
}

func write(t *testing.T, doc yaml.MapSlice) string {
	t.Helper()
	out, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func paths(conflicts []yamlmerge.Conflict) []string {
	out := []string{}
	for _, c := range conflicts {
		out = append(out, c.Path)
	}
	return out
}

const base = `type: article
title: Hello
meta:
  date: "2026-09-20"
  tags: [a, b]
fields:
  teaser: Short
  body: Long
  sidebar:
    - {type: text, id: one, body: One}
    - {type: text, id: two, body: Two}
`

func TestWhatOnlyOneSideChangedIsTaken(t *testing.T) {
	ours := strings.NewReplacer("teaser: Short", "teaser: Short and sweet", "body: Two", "body: Two (ours)").Replace(base)
	theirs := strings.NewReplacer("title: Hello", "title: Hello World", "tags: [a, b]", "tags: [a, b, c]",
		"body: One", "body: One (live)").Replace(base)
	result := yamlmerge.Merge(parse(t, base), parse(t, ours), parse(t, theirs), nil)
	if len(result.Conflicts) != 0 {
		t.Fatalf("conflicts %q", paths(result.Conflicts))
	}
	want := strings.NewReplacer("title: Hello", "title: Hello World", "tags: [a, b]", "tags: [a, b, c]",
		"body: One", "body: One (live)", "teaser: Short", "teaser: Short and sweet", "body: Two", "body: Two (ours)").
		Replace(base)
	if got, wanted := write(t, result.Merged), write(t, parse(t, want)); got != wanted {
		t.Errorf("merged:\n%s\nwanted:\n%s", got, wanted)
	}
	if !slices.Equal(result.Taken, []string{"/title", "/meta/tags", "/fields/sidebar/id=one/body"}) {
		t.Errorf("taken %q", result.Taken)
	}
}

func TestBothChangingAValueIsAConflictTheChoiceDecides(t *testing.T) {
	ours := strings.Replace(base, "teaser: Short", "teaser: Our teaser", 1)
	theirs := strings.Replace(strings.Replace(base, "teaser: Short", "teaser: Live-Teaser", 1), "body: Long", "", 1)
	result := yamlmerge.Merge(parse(t, base), parse(t, ours), parse(t, theirs), nil)
	if !slices.Equal(paths(result.Conflicts), []string{"/fields/teaser"}) {
		t.Fatalf("conflicts %q", paths(result.Conflicts))
	}
	conflict := result.Conflicts[0]
	if conflict.Base.Data != "Short" || conflict.Ours.Data != "Our teaser" || conflict.Theirs.Data != "Live-Teaser" {
		t.Errorf("sides %+v", conflict)
	}
	if got := write(t, result.Merged); !strings.Contains(got, "teaser: Our teaser") || strings.Contains(got, "body: Long") {
		t.Errorf("without a choice ours stays, and what they removed is gone:\n%s", got)
	}
	chosen := yamlmerge.Merge(parse(t, base), parse(t, ours), parse(t, theirs),
		map[string]yamlmerge.Choice{"/fields/teaser": yamlmerge.Theirs})
	if got := write(t, chosen.Merged); !strings.Contains(got, "teaser: Live-Teaser") {
		t.Errorf("theirs chosen:\n%s", got)
	}

	// one side removes what the other changed
	removed := strings.Replace(base, "  teaser: Short\n", "", 1)
	result = yamlmerge.Merge(parse(t, base), parse(t, ours), parse(t, removed), nil)
	if len(result.Conflicts) != 1 || result.Conflicts[0].Theirs.Exists || !result.Conflicts[0].Ours.Exists {
		t.Errorf("a removal against a change: %+v", result.Conflicts)
	}
}

func TestContentElementsAreMergedByTheirIDs(t *testing.T) {
	// ours adds an element after the first, theirs changes the second and adds one at the end
	ours := strings.Replace(base, "    - {type: text, id: two", "    - {type: text, id: new, body: New}\n    - {type: text, id: two", 1)
	theirs := strings.Replace(base, "body: Two}", "body: Two (live)}\n    - {type: text, id: end, body: End}", 1)
	result := yamlmerge.Merge(parse(t, base), parse(t, ours), parse(t, theirs), nil)
	if len(result.Conflicts) != 0 {
		t.Fatalf("conflicts %q", paths(result.Conflicts))
	}
	var order []string
	for _, item := range result.Merged[3].Value.(yaml.MapSlice)[2].Value.([]any) {
		element := item.(yaml.MapSlice)
		order = append(order, element[1].Value.(string)+":"+element[2].Value.(string))
	}
	if !slices.Equal(order, []string{"one:One", "new:New", "two:Two (live)", "end:End"}) {
		t.Errorf("elements %q", order)
	}

	// both change the same element in the same field: the conflict names it by its id
	ours = strings.Replace(base, "body: One", "body: One (ours)", 1)
	theirs = strings.Replace(base, "body: One", "body: One (live)", 1)
	result = yamlmerge.Merge(parse(t, base), parse(t, ours), parse(t, theirs), nil)
	if !slices.Equal(paths(result.Conflicts), []string{"/fields/sidebar/id=one/body"}) {
		t.Errorf("conflicts %q", paths(result.Conflicts))
	}
	if segments := yamlmerge.Segments(result.Conflicts[0].Path); !slices.Equal(segments,
		[]string{"fields", "sidebar", "id=one", "body"}) {
		t.Errorf("segments %q", segments)
	}
}

func TestWithoutABaseWhatBothHoldDifferentlyIsAConflict(t *testing.T) {
	ours := "title: Ours\nfields: {teaser: Same, body: Only ours}\n"
	theirs := "title: Live\nfields: {teaser: Same, image: picture.png}\n"
	result := yamlmerge.Merge(nil, parse(t, ours), parse(t, theirs), nil)
	if !slices.Equal(paths(result.Conflicts), []string{"/title"}) {
		t.Errorf("conflicts %q", paths(result.Conflicts))
	}
	if got := write(t, result.Merged); !strings.Contains(got, "body: Only ours") || !strings.Contains(got, "image: picture.png") {
		t.Errorf("what one side holds alone stays:\n%s", got)
	}
	if _, err := yamlmerge.Parse([]byte("- a\n- b\n")); err == nil {
		t.Error("a list at the top is no document to merge")
	}
}

const article = `title: Text
fields:
  body: |
    First paragraph.

    Second paragraph.

    Third paragraph.

    Fourth paragraph.
`

func TestTextsAreMergedLineByLine(t *testing.T) {
	ours := strings.NewReplacer("First paragraph.", "First paragraph, ours.", "Third", "Third, new").Replace(article)
	theirs := strings.NewReplacer("Second paragraph.", "Second paragraph, live.", "    Fourth paragraph.\n",
		"    Fourth paragraph.\n\n    Fifth paragraph.\n").Replace(article)
	result := yamlmerge.Merge(parse(t, article), parse(t, ours), parse(t, theirs), nil)
	if len(result.Conflicts) != 0 || !slices.Equal(result.Combined, []string{"/fields/body"}) || len(result.Taken) != 0 {
		t.Fatalf("conflicts %q, combined %q, taken %q", paths(result.Conflicts), result.Combined, result.Taken)
	}
	want := "First paragraph, ours.\n\nSecond paragraph, live.\n\nThird, new paragraph.\n\nFourth paragraph.\n\n" +
		"Fifth paragraph.\n"
	if got := result.Merged[1].Value.(yaml.MapSlice)[0].Value; got != want {
		t.Errorf("merged %q", got)
	}

	// a text of one line is one value
	result = yamlmerge.Merge(parse(t, "t: A\n"), parse(t, "t: B\n"), parse(t, "t: C\n"), nil)
	if len(result.Conflicts) != 1 || result.Conflicts[0].Passages != nil {
		t.Errorf("one line: %+v", result.Conflicts)
	}
}

func TestLinesBothChangedAreAPassageChosenOnItsOwn(t *testing.T) {
	// ours changes the second paragraph and removes the fourth, with the empty line before it (the block ends with the
	// third then); theirs changes the first, the second and the fourth
	ours := strings.NewReplacer("Second paragraph.", "Second paragraph, ours.", "    Fourth paragraph.\n", "").
		Replace(article)
	theirs := strings.NewReplacer("First paragraph.", "First paragraph, live.",
		"Second paragraph.", "Second paragraph, live.", "Fourth paragraph.", "Fourth paragraph, live.").Replace(article)
	result := yamlmerge.Merge(parse(t, article), parse(t, ours), parse(t, theirs), nil)
	if !slices.Equal(paths(result.Conflicts), []string{"/fields/body"}) {
		t.Fatalf("conflicts %q", paths(result.Conflicts))
	}
	conflict := result.Conflicts[0]
	var cut []string
	for _, passage := range conflict.Passages {
		if passage.Conflict {
			cut = append(cut, "?"+passage.Base+"|"+passage.Ours+"|"+passage.Theirs)
		} else {
			cut = append(cut, passage.Text)
		}
	}
	if !slices.Equal(cut, []string{
		"First paragraph, live.\n\n",
		"?Second paragraph.\n|Second paragraph, ours.\n|Second paragraph, live.\n",
		"\nThird paragraph.\n",
		"?\nFourth paragraph.\n||\nFourth paragraph, live.\n",
	}) {
		t.Fatalf("passages %q", cut)
	}
	body := func(result yamlmerge.Result) any { return result.Merged[1].Value.(yaml.MapSlice)[0].Value }
	if got := body(result); got != "First paragraph, live.\n\nSecond paragraph, ours.\n\nThird paragraph.\n" {
		t.Errorf("without a choice ours stays in each passage: %q", got)
	}

	choices := map[string]yamlmerge.Choice{yamlmerge.PassagePath("/fields/body", 1): yamlmerge.Both}
	if conflict.Decided(choices) {
		t.Error("decided with one passage open")
	}
	choices[yamlmerge.PassagePath("/fields/body", 2)] = yamlmerge.Theirs
	if !conflict.Decided(choices) || !conflict.Decided(map[string]yamlmerge.Choice{"/fields/body": yamlmerge.Theirs}) {
		t.Error("not decided")
	}
	result = yamlmerge.Merge(parse(t, article), parse(t, ours), parse(t, theirs), choices)
	if got := body(result); got != "First paragraph, live.\n\nSecond paragraph, ours.\nSecond paragraph, live.\n\n"+
		"Third paragraph.\n\nFourth paragraph, live.\n" {
		t.Errorf("chosen %q", got)
	}
	if yamlmerge.PassagePath("/fields/body", 2) != "/fields/body/#2" {
		t.Errorf("passage path %q", yamlmerge.PassagePath("/fields/body", 2))
	}
}
