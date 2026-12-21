package repotest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every theme of the repository that brings its own overview of articles or events offers the subscription by e-mail
// on it (Env.SubscribeTo): where an editor switches it on, visitors find it whatever theme the site has.
func TestEveryOverviewOfTheThemesOffersTheSubscription(t *testing.T) {
	var files []string
	for _, pattern := range []string{
		"themes/*/templates/*-list.full.gohtml",
		"extensions/*/themes/*/templates/*-list.full.gohtml",
		"internal/theme/builtin/*/templates/*-list.full.gohtml",
	} {
		found, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, found...)
	}
	overviews := 0
	for _, file := range files {
		name := filepath.Base(file)
		if name != "article-list.full.gohtml" && name != "event-list.full.gohtml" {
			continue
		}
		overviews++
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), ".Env.SubscribeTo") {
			t.Errorf("%s offers no subscription by e-mail (Env.SubscribeTo)", file)
		}
	}
	if overviews < 10 {
		t.Errorf("only %d overviews found: %v", overviews, files)
	}
}
