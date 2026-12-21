package site

import (
	"strings"
	"testing"
)

// The functions of the live server lie below /-/ on a site that names no path of its own, and below the path it names
// otherwise; a path that would hide the editorial server, the library, the files of the theme or the pages of a
// language is refused, and so is one that is no folder.
func TestTheFunctionsLieBelowTheirPrefix(t *testing.T) {
	var none *Site
	blog := &Site{Name: "blog", Root: "/sites/blog", Languages: []string{"en", "de"}}
	if err := blog.normalize(); err != nil {
		t.Fatal(err)
	}
	if none.Functions() != "/-/" || blog.FunctionPath("account/") != "/-/account/" ||
		blog.FunctionPath("/subscribe") != "/-/subscribe" || !blog.UnderFunctions("/-/analytics.js") ||
		blog.UnderFunctions("/-about") {
		t.Errorf("the default: %q %q", blog.Functions(), blog.FunctionPath("account/"))
	}

	own := &Site{Name: "blog", Root: "/sites/blog", FunctionsPrefix: "/_site/visitors/"}
	if err := own.normalize(); err != nil {
		t.Fatal(err)
	}
	if own.FunctionPath("account/") != "/_site/visitors/account/" || own.UnderFunctions("/-/account/") {
		t.Errorf("a prefix of its own: %q", own.FunctionPath("account/"))
	}
	if def := DefinitionOf(own); def.FunctionsPrefix != "/_site/visitors/" {
		t.Errorf("the definition keeps it: %+v", def)
	}
	named := &Site{Name: "blog", Root: "/sites/blog", FunctionsPrefix: "/-/"}
	if err := named.normalize(); err != nil || named.FunctionsPrefix != "" {
		t.Errorf("the default named is written as none: %q %v", named.FunctionsPrefix, err)
	}

	for prefix, problem := range map[string]string{
		"/_site":        "starts and ends with /",
		"_site/":        "starts and ends with /",
		"/":             "starts and ends with /",
		"/a b/":         "starts and ends with /",
		"/../":          "starts and ends with /",
		"/.well-known/": "starts and ends with /",
		"/_camus/":      "taken already",
		"/lib/x/":       "taken already",
		"/Assets/":      "taken already",
		"/de/":          "a language of the site",
	} {
		check := &Site{Name: "blog", Root: "/sites/blog", Languages: []string{"en", "de"}, FunctionsPrefix: prefix}
		if err := check.normalize(); err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%s: %v, want %q", prefix, err, problem)
		}
	}
}
