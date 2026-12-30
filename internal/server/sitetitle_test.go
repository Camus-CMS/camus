package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A site made with a title shows it on its pages in every theme, without its name being entered in the settings of the
// theme as well; that setting still comes first. The home page of a new site has the title of the site, which <title>
// says once.
func TestTheTitleOfASiteStandsOnItsPagesInEveryTheme(t *testing.T) {
	shipped, sites := shippedSites(t, "demo")
	store := filepath.Join(filepath.Dir(sites), "site-store")
	write := func(file, data string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	themes := []string{"camus-default", "paper", "aurora", "agora", "podium", "stage", "manual", "broadsheet", "studio"}
	settings := func(theme, more string) string {
		if theme == "camus-default" {
			return "type: site\nfields:\n" + more
		}
		return "type: site\nfields:\n  theme: " + theme + "\n" + more
	}
	for _, theme := range themes {
		name := "club-" + theme
		write(filepath.Join(store, name+".yaml"), "title: Garden Club\nhosts: ["+name+".test]\n")
		write(filepath.Join(sites, name, "index.yaml"), "type: page\ntitle: Garden Club\n")
		write(filepath.Join(sites, name, "beds.yaml"), "type: page\ntitle: Our beds\n")
		write(filepath.Join(sites, name, "_site.yaml"), settings(theme, "  settings: {}\n"))
	}
	editorial := shipped.handler("editorial")
	for _, theme := range themes {
		t.Run(theme, func(t *testing.T) {
			name := "club-" + theme
			get := func(target string) string {
				t.Helper()
				w := do(editorial, "GET", target, func(r *http.Request) { r.Host = name + ".test"; r.Header.Set("Accept", "text/html") }, asEditor)
				if w.Code != 200 {
					t.Fatalf("%s: %d %.300s", target, w.Code, w.Body)
				}
				return w.Body.String()
			}
			home, beds := get("/"), get("/beds")
			if title := titleOf(home); title != "Garden Club" {
				t.Errorf("the <title> of the home page: %q", title)
			}
			if title := titleOf(beds); !strings.HasPrefix(title, "Our beds") ||
				!strings.HasSuffix(title, "Garden Club") {
				t.Errorf("the <title> of a page: %q", title)
			}
			if body := beds[strings.Index(beds, "<body"):]; !strings.Contains(body, "Garden Club") {
				t.Error("the page does not say the title of the site")
			}
			if strings.Contains(between(beds, "<header", "</header>"), ">"+name+"<") {
				t.Error("the page says the name of the site, as its folder and its file have it")
			}
			write(filepath.Join(sites, name, "_site.yaml"),
				settings(theme, "  settings: {site_title: The Gardeners}\n"))
			if title := titleOf(get("/beds")); !strings.HasSuffix(title, "The Gardeners") {
				t.Errorf("the setting of the theme comes first: %q", title)
			}
		})
	}
}

// titleOf is the <title> of a page.
func titleOf(body string) string {
	return strings.TrimPrefix(between(body, "<title>", "</title>"), "<title>")
}
