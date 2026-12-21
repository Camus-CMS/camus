package admin

import (
	"regexp"
	"strings"
	"testing"
)

func TestPathMapping(t *testing.T) {
	folder := pathMapping{from: "/posts", to: "/news", wholeTree: true}
	single := pathMapping{from: "/posts/a", to: "/posts/b"}
	for _, tc := range []struct {
		name    string
		mapping pathMapping
		in      string
		want    string
		ok      bool
	}{
		{"the folder page itself", folder, "/posts", "/news", true},
		{"a page below", folder, "/posts/a", "/news/a", true},
		{"a deeper page", folder, "/posts/2026/a", "/news/2026/a", true},
		{"media below", folder, "/posts/img/x.png", "/news/img/x.png", true},
		{"a sibling with the same prefix is NOT below", folder, "/postscript", "", false},
		{"another folder", folder, "/events/a", "", false},
		{"exactly the page", single, "/posts/a", "/posts/b", true},
		{"a single page does not drag its children along", single, "/posts/a/child", "", false},
		{"the home page never maps", folder, "/", "", false},
	} {
		got, ok := tc.mapping.apply(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: apply(%q) = %q, %v; want %q, %v", tc.name, tc.in, got, ok, tc.want, tc.ok)
		}
	}
	// values may end in one slash
	if got, ok := folder.applyToValue("/posts/"); !ok || got != "/news/" {
		t.Errorf("trailing slash: %q %v", got, ok)
	}
	if _, ok := folder.applyToValue("/"); ok {
		t.Error("the root is not a path to move")
	}
}

func TestRewriteExplicitReferences(t *testing.T) {
	folder := pathMapping{from: "/posts", to: "/news", wholeTree: true}
	text := `type: page
title: Start   # a comment stays
fields:
  # see ref:/posts/old-comment
  lead: "Read ref:/posts/a and then ref:/posts/b."
  related: ["ref:/posts/a", 'ref:/posts', "ref:/events/e"]
  image: ref:/media/hero.jpg
  trap: ref:/postscript/x
nav:
  - {label: Posts, url: "ref:/posts"}
`
	rewritten, changes, err := rewriteContentPaths(text, folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		// comments survive (and a reference inside one is kept consistent)
		"# a comment stays", "# see ref:/news/old-comment",
		// several in one string; the sentence's trailing dot is not part of the path
		`"Read ref:/news/a and then ref:/news/b."`,
		`["ref:/news/a", 'ref:/news', "ref:/events/e"]`, // quotes and neighbors untouched
		`{label: Posts, url: "ref:/news"}`,
		"image: ref:/media/hero.jpg", "trap: ref:/postscript/x", // not below /posts
	} {
		if !strings.Contains(rewritten, want) {
			t.Errorf("missing %q in\n%s", want, rewritten)
		}
	}
	if regexp.MustCompile(`ref:/posts([^a-z]|$)`).MatchString(rewritten) {
		t.Errorf("a reference was left behind:\n%s", rewritten)
	}
	if len(changes) != 4 || changes[0].From != "ref:/posts/old-comment" {
		t.Errorf("changes (each distinct rewrite once): %+v", changes)
	}
	// A page the mapping does not concern is returned byte for byte.
	other, changes, err := rewriteContentPaths("type: page\ntitle: x\nfields:\n  a: ref:/events/e\n", folder)
	if err != nil || len(changes) != 0 || other != "type: page\ntitle: x\nfields:\n  a: ref:/events/e\n" {
		t.Errorf("untouched page: %v %v", err, changes)
	}
	// Applying the same mapping again finds nothing: the operation is idempotent.
	if again, changes, err := rewriteContentPaths(rewritten, folder); err != nil || again != rewritten || len(changes) != 0 {
		t.Errorf("idempotence: %v %v", err, changes)
	}
}

func TestRewritePlainPathValues(t *testing.T) {
	folder := pathMapping{from: "/events", to: "/program", wholeTree: true}
	text := `type: page
title: Home
fields:
  events: /events          # trailing comment
  quoted: "/events/archive"
  single: '/events'
  slash: /events/
  list:
    - /events/a
    - label: x
  inline: [/events/a, "/events/b", /other]
  map: {source: /events, keep: /other}
  not_a_path: "see /events for more"
  query: /events?page=2
  similar: /eventshop
`
	rewritten, changes, err := rewriteContentPaths(text, folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"events: /program          # trailing comment", `quoted: "/program/archive"`, `single: '/program'`, "slash: /program/",
		"    - /program/a", `inline: [/program/a, "/program/b", /other]`, "map: {source: /program, keep: /other}",
		`not_a_path: "see /events for more"`, // text that merely contains a path is not a path value
		"query: /events?page=2", "similar: /eventshop",
	} {
		if !strings.Contains(rewritten, want) {
			t.Errorf("missing %q in\n%s", want, rewritten)
		}
	}
	if len(changes) == 0 || changes[0] != (valueChange{From: "/events", To: "/program"}) {
		t.Errorf("changes: %+v", changes)
	}
}

// A wrong rewrite is worse than a page that has to be fixed by hand: when the result is not exactly what the mapping
// predicts, nothing is written.
func TestRewriteRefusesWhenItCannotBeSureOfTheResult(t *testing.T) {
	folder := pathMapping{from: "/posts", to: "/news", wholeTree: true}
	// A line inside a multi-line text looks like a path value to the line-based pass, but is only text.
	text := "type: page\ntitle: x\nfields:\n  body: |\n    Our favorites:\n    - /posts\n    - /posts/a\n"
	if _, _, err := rewriteContentPaths(text, folder); err == nil {
		t.Error("a multi-line text must not be edited by guesswork")
	}
	// A path value the line-based pass cannot reach (a multi-line flow list) is detected as missed.
	missed := "type: page\ntitle: x\nfields:\n  list: [\n    /posts/a,\n    /posts/b ]\n"
	if _, _, err := rewriteContentPaths(missed, folder); err == nil {
		t.Error("a value that could not be rewritten must be reported, not skipped silently")
	}
	if _, _, err := rewriteContentPaths("type: [unclosed\n", folder); err != nil {
		// text without any reference is not parsed at all: nothing to do, nothing to fail
		t.Errorf("a page the mapping does not concern is left alone even if it is broken: %v", err)
	}
	if _, _, err := rewriteContentPaths("type: [unclosed\nfields: ref:/posts/a\n", folder); err == nil {
		t.Error("a broken page that does contain the old address cannot be verified")
	}
}
