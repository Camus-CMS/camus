package server_test

import (
	"reflect"
	"testing"
	"time"
)

// The content list names what it shows as its editors do: a folder by the kind and the color of its page and by the
// dates ahead in it, an internal page (a footer) by its title and type, and the editor the folders of a page by the
// titles of their pages.
func TestTheContentListNamesFoldersAndInternalPages(t *testing.T) {
	env := newEnv(t)
	env.write("site-store/demo.yaml", "hosts: [demo.test]\ndefault: true\nlanguages: [en, de]\n")
	env.write("extensions/circles/extension.yaml", "title: Circles\nversion: 1.0.0\ndescription: Groups.\n")
	env.write("extensions/circles/types.yaml", `types:
  circle:
    title: Circle
    fields:
      - name: color
        type: select
        default: red
        options: [red, teal]
        colors: {red: "#b3202c", teal: "#0e6b73"}
`)
	env.write("sites/demo/_site.yaml", "type: site\ntitle: demo\nfields:\n  extensions: [circles]\n")
	// days on the clock of the site, which has no time zone and so counts in UTC: by the local clock, yesterday would be
	// today in UTC for an hour after midnight, and still running
	ahead := func(days int) string { return time.Now().UTC().AddDate(0, 0, days).Format(time.DateOnly) }
	env.write("sites/demo/_footer.yaml", "type: navigation\ntitle: Footer\nfields:\n  items: []\n")
	env.write("sites/demo/program/index.yaml", "type: page\ntitle: Program\n")
	env.write("sites/demo/program/music/index.yaml", "type: circle\ntitle: Music\nfields: {color: teal}\n")
	env.write("sites/demo/program/music/next.yaml", "type: event\ntitle: Next\nfields: {start: \""+ahead(3)+"\"}\n")
	env.write("sites/demo/program/music/later.yaml", "type: event\ntitle: Later\nfields: {start: \""+ahead(40)+"\"}\n")
	env.write("sites/demo/program/music/gone.yaml", "type: event\ntitle: Gone\nfields: {start: \""+ahead(-3)+"\"}\n")
	// every week from yesterday, four times: three dates ahead
	env.write("sites/demo/program/music/weekly.yaml", "type: event\ntitle: Weekly\nfields:\n  start: \""+ahead(-1)+
		"\"\n  repeat: {every: week, count: 4}\n")
	env.write("sites/demo/program/theater/index.yaml", "type: circle\ntitle: Theater\n")
	env.write("sites/demo/de/program/music/index.yaml", "type: circle\ntitle: Musik\n"+
		"meta: {translation_of: ref:/program/music}\n")
	ed := env.handler("editorial")

	var pages []struct {
		URL, Color string
		Upcoming   int
	}
	decodeJSON(t, do(ed, "GET", "/_camus/api/sites/demo/pages", asEditor), &pages)
	got := map[string][2]any{}
	for _, page := range pages {
		got[page.URL] = [2]any{page.Color, page.Upcoming}
	}
	want := map[string][2]any{
		"/program/music":        {"#0e6b73", 0},
		"/program/theater":      {"#b3202c", 0}, // the default of the choice
		"/de/program/music":     {"#0e6b73", 0}, // a translation, in the color of its original
		"/program":              {"", 0},
		"/program/music/next":   {"", 1},
		"/program/music/later":  {"", 1},
		"/program/music/gone":   {"", 0},
		"/program/music/weekly": {"", 3},
	}
	for url, wanted := range want {
		if got[url] != wanted {
			t.Errorf("%s: color and dates %v, want %v", url, got[url], wanted)
		}
	}

	var entries []struct{ Name, Title, Type string }
	decodeJSON(t, do(ed, "GET", "/_camus/api/resources/sites/demo/", asEditor), &entries)
	named := map[string][2]string{}
	for _, entry := range entries {
		named[entry.Name] = [2]string{entry.Title, entry.Type}
	}
	if named["_footer.yaml"] != [2]string{"Footer", "navigation"} || named["program"] != [2]string{} {
		t.Errorf("the folder names its internal pages, and only those: %v", named)
	}

	var doc struct {
		Folders []struct{ Path, Title string }
	}
	decodeJSON(t, do(ed, "GET", "/_camus/api/models/sites/demo/program/music/next.yaml", asEditor), &doc)
	folders := []struct{ Path, Title string }{{"/program", "Program"}, {"/program/music", "Music"}}
	if !reflect.DeepEqual(doc.Folders, folders) {
		t.Errorf("the folders of a page: %v", doc.Folders)
	}
}
