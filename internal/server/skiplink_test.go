package server_test

import (
	"strings"
	"testing"
)

// A page of the built-in theme begins with a link that skips to its content, past the name of the site, the languages,
// the navigation and the search, for those who move through it with the keyboard (WCAG 2.1, 2.4.1); the content is
// the main part of the page, which the link leads to.
func TestThePageOfTheBuiltInThemeLetsTheKeyboardSkipToTheContent(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/about.yaml", "type: page\ntitle: About\n")
	body := do(env.handler("editorial"), "GET", "/_camus/preview/demo/about?camus-view=plain", asEditor).Body.String()
	skip := strings.Index(body, `<a class="skip" href="#main">Skip to content</a>`)
	if skip < 0 || skip > strings.Index(body, "<header>") || !strings.Contains(body, `<main id="main">`) {
		t.Errorf("no link to skip to the content before the header, or no main part to skip to:\n%s", body)
	}
}
