package server_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"testing"
)

// The teasers of a list are headed one level below the heading the list lies under, so that the headings of a page
// skip no level (WCAG 2.1, 1.3.1) and a screen reader that moves from heading to heading finds them in their order: h2
// in the overview of a folder, below its title, and in a list element without a title of its own; h3 below the title
// of a list element. The check of the page then finds nothing wrong with its headings.
func TestTheTeasersOfAListAreHeadedOneLevelBelowTheHeadingItLiesUnder(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/news/index.yaml", "type: article-list\ntitle: News\nfields:\n  source: /news\n")
	env.write("sites/demo/about.yaml", `type: page
title: About
fields:
  elements:
    - {type: article-list, source: /news, layout: list}
    - {type: article-list, title: Latest, source: /news, layout: list}
`)
	editorial := env.handler("editorial")
	headings := regexp.MustCompile(`<h([1-6])[^>]*>(?:<a [^>]*>)?([^<]*)`)
	outline := func(page string) []string {
		t.Helper()
		body := do(editorial, "GET", "/_camus/preview/demo/"+page+"?camus-view=plain", asEditor).Body.String()
		var out []string
		for _, match := range headings.FindAllStringSubmatch(body, -1) {
			out = append(out, "h"+match[1]+" "+match[2])
		}
		return out
	}
	for _, tc := range []struct {
		page string
		want []string
	}{
		{"news", []string{"h1 News", "h2 Article A"}},
		{"about", []string{"h1 About", "h2 Article A", "h2 Latest", "h3 Article A"}},
	} {
		if got := outline(tc.page); !slices.Equal(got, tc.want) {
			t.Errorf("%s: the headings are %q, want %q", tc.page, got, tc.want)
		}
	}

	for _, page := range []string{"news/index.yaml", "about.yaml"} {
		var answer accessibilityAnswer
		w := do(editorial, "GET", "/_camus/api/accessibility/sites/demo/"+page, asEditor)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &answer) != nil {
			t.Fatalf("check of %s: %d %s", page, w.Code, w.Body)
		}
		for _, finding := range answer.Findings {
			if finding.Rule == "heading-order" {
				t.Errorf("%s: a heading skips a level: %+v", page, finding)
			}
		}
	}
}
