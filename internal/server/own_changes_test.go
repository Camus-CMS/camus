package server_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// ownChanges is the list of the changes as the editor reads it to publish a page, or the changes of its user.
type ownChanges struct {
	Total struct {
		Added    int `json:"added"`
		Modified int `json:"modified"`
	} `json:"total"`
	Changes []struct {
		Path           string   `json:"path"`
		Kind           string   `json:"kind"`
		Authors        []string `json:"authors"`
		AuthorsUnknown bool     `json:"authors_unknown"`
	} `json:"changes"`
}

// The list of the changes names who wrote each since the live state, where it is asked for: an editor finds their own
// so, and sees where others worked on the same page. A change from outside Camus has no author anybody could name.
func TestTheChangesNameWhoWroteThem(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	for _, save := range []struct {
		path, title string
		who         func(*http.Request)
	}{
		{"sites/demo/index.yaml", "By Emil", asEmil},
		{"sites/demo/index.yaml", "By Emil and Anna", asAnna},
		{"sites/demo/news/a.yaml", "", asAnna},
	} {
		body := fmt.Sprintf(pageFmt, save.title)
		if save.title == "" {
			body = "type: article\ntitle: Article A, changed\nfields:\n  teaser: Teaser A\n"
		}
		if w := do(editorial, "PUT", "/_camus/api/resources/"+save.path, body, save.who); w.Code >= 300 {
			t.Fatalf("save %s: %d %s", save.path, w.Code, w.Body)
		}
	}
	env.write("sites/blog/index.yaml", "type: page\ntitle: Blog, changed on the disk\n")

	var list ownChanges
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes?authors=true", asEmil), &list)
	authors := map[string]string{}
	for _, change := range list.Changes {
		authors[change.Path] = strings.Join(change.Authors, ",")
		if change.AuthorsUnknown {
			authors[change.Path] += "+unknown"
		}
	}
	want := map[string]string{
		"/sites/demo/index.yaml":  "anna,emil",
		"/sites/demo/news/a.yaml": "anna",
		"/sites/blog/index.yaml":  "+unknown",
	}
	for changed, names := range want {
		if authors[changed] != names {
			t.Errorf("%s: authors %q, want %q (all: %v)", changed, authors[changed], names, authors)
		}
	}

	// Without asking, the list names nobody: the journal is read only for those who want to know.
	if w := do(editorial, "GET", "/_camus/api/changes", asEmil); strings.Contains(w.Body.String(), `"authors"`) {
		t.Errorf("the list names authors unasked: %s", w.Body)
	}
}

// The editor asks for the changes at its page alone, to say whether it is live as saved; another release than the live
// one makes no sense there.
func TestTheChangesAtOnePath(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", fmt.Sprintf(pageFmt, "Version 2"), asEmil)
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 2\n", asEmil)

	var list ownChanges
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes?path=/sites/demo/index.yaml", asEmil), &list)
	if len(list.Changes) != 1 || list.Changes[0].Path != "/sites/demo/index.yaml" || list.Total.Modified != 1 {
		t.Fatalf("the change of the page alone: %+v", list)
	}
	list = ownChanges{}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes?path=/sites/demo/news/a.yaml", asEmil), &list)
	if len(list.Changes) != 0 || list.Total.Modified != 0 {
		t.Fatalf("a page live as saved has no change: %+v", list)
	}
	list = ownChanges{}
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes?path=/sites/demo", asEmil), &list)
	if len(list.Changes) != 1 {
		t.Fatalf("a folder: the changes below it: %+v", list)
	}
	if w := do(editorial, "GET", "/_camus/api/changes?path=/sites/demo/index.yaml&against=x", asEmil); w.Code != 400 {
		t.Fatalf("a path against another release: %d %s", w.Code, w.Body)
	}
}

// A page published alone takes along the new image it shows: without it, the check of the publish would refuse the
// page for the broken reference. Other changes stay where they are.
func TestAPagePublishedAloneTakesItsFilesAlong(t *testing.T) {
	env := newEnv(t)
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	env.write("sites/demo/media/new.png", "a picture")
	env.write("sites/demo/media/_meta/new.png.yaml", "alt: A new picture\n")
	page := "type: page\ntitle: With a picture\nfields:\n  related: [\"ref:/news/a\", \"ref:/media/new.png\"]\n"
	if w := do(editorial, "PUT", "/_camus/api/resources/sites/demo/index.yaml", page, asAnna); w.Code >= 300 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	do(editorial, "PUT", "/_camus/api/resources/sites/blog/index.yaml", "type: page\ntitle: Blog 2\n", asAnna)

	alone := `{"paths":["/sites/demo/index.yaml"],"dry_run":true}`
	if w := do(editorial, "POST", "/_camus/api/publish", alone, asAnna); w.Code < 400 {
		t.Fatalf("the page alone would show an image that is not live: %d %s", w.Code, w.Body)
	}
	withFiles := `{"paths":["/sites/demo/index.yaml"],"with_files":true,"dry_run":true}`
	w := do(editorial, "POST", "/_camus/api/publish", withFiles, asAnna)
	if w.Code != 200 {
		t.Fatalf("dry run with its files: %d %s", w.Code, w.Body)
	}
	var dry struct {
		Diff ownChanges `json:"diff"`
	}
	decodeJSON(t, w, &dry)
	var paths []string
	for _, change := range dry.Diff.Changes {
		paths = append(paths, change.Path)
	}
	slices.Sort(paths)
	if want := []string{
		"/sites/demo/index.yaml", "/sites/demo/media/_meta/new.png.yaml", "/sites/demo/media/new.png",
	}; !slices.Equal(paths, want) {
		t.Fatalf("what would go live: %v, want %v", paths, want)
	}
	if w := do(editorial, "POST", "/_camus/api/publish", strings.Replace(withFiles, `,"dry_run":true`, "", 1), asAnna); w.Code != 201 {
		t.Fatalf("publish: %d %s", w.Code, w.Body)
	}
	var left ownChanges
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes", asAnna), &left)
	if len(left.Changes) != 1 || left.Changes[0].Path != "/sites/blog/index.yaml" {
		t.Fatalf("the other change waits: %+v", left)
	}
}

// changeWords is the list of the changes as "Changes" shows it to editors: pages by title, with the fields that
// changed, and the parts of a site by their titles.
type changeWords struct {
	Groups []struct {
		Scope string `json:"scope"`
		Parts []struct {
			Path  string `json:"path"`
			Title string `json:"title"`
		} `json:"parts"`
	} `json:"groups"`
	Changes []struct {
		Path     string   `json:"path"`
		Title    string   `json:"title"`
		PageType string   `json:"page_type"`
		Fields   []string `json:"fields"`
	} `json:"changes"`
}

// "Changes" speaks the words of the editors: a changed page says which of its fields changed (in the order of the
// form, the page's own first), and a part of a site is named by its title, a folder by that of its page.
func TestTheChangesNameTheFieldsThatChangedAndThePartsByTheirTitles(t *testing.T) {
	env := newEnv(t)
	env.write("sites/demo/news/index.yaml", "type: page\ntitle: News\n")
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B\nmeta: {date: 2026-12-01}\n"+
		"fields:\n  teaser: Teaser B\n  body: Body B\n  tags: [one]\n")
	if err := env.publishAll(); err != nil {
		t.Fatal(err)
	}
	editorial := env.handler("editorial")
	env.write("sites/demo/news/b.yaml", "type: article\ntitle: Article B, retitled\nmeta: {date: 2026-12-02}\n"+
		"fields:\n  teaser: Teaser B\n  body: Body B, rewritten\n  image: \"ref:/media/b.png\"\n")
	env.write("sites/demo/news/c.yaml", "type: article\ntitle: Article C\n") // new: nothing to compare
	env.write("sites/demo/_navigation.yaml", "items: []\n")

	var list changeWords
	decodeJSON(t, do(editorial, "GET", "/_camus/api/changes?fields=true", asEmil), &list)
	fields := map[string]string{}
	for _, change := range list.Changes {
		fields[change.Path] = change.PageType + ": " + strings.Join(change.Fields, ",")
	}
	want := map[string]string{
		"/sites/demo/news/b.yaml": "article: title,meta.date,fields.body,fields.image,fields.tags",
		"/sites/demo/news/c.yaml": "article: ",
	}
	for changed, named := range want {
		if fields[changed] != named {
			t.Errorf("%s: %q, want %q", changed, fields[changed], named)
		}
	}

	parts := map[string]string{}
	for _, group := range list.Groups {
		for _, part := range group.Parts {
			parts[part.Path] = part.Title
		}
	}
	for part, title := range map[string]string{
		"/sites/demo/news":             "News", // the folder by its page
		"/sites/demo/_navigation.yaml": "",     // the UI names it
	} {
		if got, ok := parts[part]; !ok || got != title {
			t.Errorf("part %s: title %q (listed: %v), want %q", part, got, ok, title)
		}
	}

	// Unasked, the list compares no fields: that reads every changed page twice.
	if w := do(editorial, "GET", "/_camus/api/changes", asEmil); strings.Contains(w.Body.String(), `"fields"`) {
		t.Errorf("the list names fields unasked: %s", w.Body)
	}
}
