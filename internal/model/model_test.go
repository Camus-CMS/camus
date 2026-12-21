package model

import (
	"reflect"
	"strings"
	"testing"
)

func TestRefs(t *testing.T) {
	pageModel, err := Parse("/x.yaml", []byte(`
type: article
title: T
fields:
  body: "See ref:/news/a. And [Link](ref:/news/b) as well as ref:/."
  related: ["ref:/c/d", {x: "ref:/news/a"}]
  extern: https://example.org/ref
`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/", "/c/d", "/news/a", "/news/b"}
	if got := pageModel.Refs(); !reflect.DeepEqual(got, want) {
		t.Errorf("Refs() = %v, want %v", got, want)
	}
	if _, err := Parse("/y.yaml", []byte("title: x")); err == nil {
		t.Error("model without type must be rejected")
	}
}

func TestReplaceRefs(t *testing.T) {
	text := `Read ref:/news/a, then ref:/news/b. Also "ref:/news" and ref:/other/x?`
	got, count := ReplaceRefs(text, func(contentPath string) (string, bool) {
		if contentPath == "/news/b" || contentPath == "/news" {
			return "/articles" + contentPath[len("/news"):], true
		}
		return "", false
	})
	want := `Read ref:/news/a, then ref:/articles/b. Also "ref:/articles" and ref:/other/x?`
	if got != want || count != 2 {
		t.Errorf("got %q (%d), want %q (2)", got, count, want)
	}
	// The sentence's trailing dot is not part of the path, and survives the rewrite.
	if got, _ := ReplaceRefs("see ref:/a/b.", func(string) (string, bool) { return "/c", true }); got != "see ref:/c." {
		t.Errorf("trailing dot: %q", got)
	}
	// It finds exactly what Refs() finds.
	m := &Model{Title: "x", Fields: map[string]any{"a": text}}
	var found []string
	ReplaceRefs(text, func(p string) (string, bool) { found = append(found, p); return "", false })
	if len(m.Refs()) != 4 || len(found) != 4 {
		t.Errorf("Refs()=%v ReplaceRefs saw %v", m.Refs(), found)
	}
}

// Parsing a long text costs no allocation per character, as it did in go-yaml before the change in third_party.
func TestParseAllocatesLittle(t *testing.T) {
	text := strings.Repeat("A paragraph about the program, the artists and the café. ", 100)
	page := []byte("type: page\ntitle: T\nbody: |\n  " + text + "\nteaser: >-\n  " + text + "\n")
	allocs := testing.AllocsPerRun(10, func() {
		if _, err := Parse("/x.yaml", page); err != nil {
			t.Fatal(err)
		}
	})
	if allocs > 1000 {
		t.Errorf("%.0f allocations for a page of %d characters", allocs, len([]rune(string(page))))
	}
}

// A record is a page in a folder whose name starts with "_"; not a file whose own name does, nor metadata, nor what
// lies under a name with a dot.
func TestARecordIsAPageInAFolderStartingWithAnUnderscore(t *testing.T) {
	for rel, want := range map[string]bool{
		"/_venues/hall.yaml":         true,
		"/_venues/index.yaml":        true,
		"/club/_people/anna.yaml":    true,
		"/_venues/_draft.yaml":       false,
		"/_navigation.yaml":          false,
		"/_site.yaml":                false,
		"/events/a.yaml":             false,
		"/events/_meta/_folder.yaml": false,
		"/.git/_venues/hall.yaml":    false,
		"/_venues/.hidden/a.yaml":    false,
	} {
		if got := IsRecord(rel); got != want {
			t.Errorf("IsRecord(%q) = %v, want %v", rel, got, want)
		}
	}
}
