package render

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/camus-cms/camus/internal/media"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

// The renders of the HTML of a release name the image variants of the pages they cover, and Collect renders only the
// others: the variants of the release are those Collect named of every page, with less work. A page a visitor who has
// not signed in may not see, a list that leaves one out for them and a form are not covered: a reader who signed in
// sees what they show, and the live servers convert nothing.
func TestCollectRendersOnlyWhatTheHTMLDidNotCover(t *testing.T) {
	ctx := context.Background()
	files := map[string][]byte{
		"/themes/t/theme.yaml": []byte("title: T\nversion: 1.0.0\n"),
		"/themes/t/templates/default.full.gohtml": []byte(`<h1>{{.Model.Title}}</h1>` +
			`{{with .Model.Fields.image}}{{$.Env.Picture . (dict "width" 320)}}{{end}}` +
			`{{if .Model.Fields.list}}{{range .Env.Children .Model.Fields.list 50}}{{$.Env.Render . "teaser"}}{{end}}{{end}}`),
		"/themes/t/templates/default.teaser.gohtml": []byte(
			`{{with .Model.Fields.image}}{{$.Env.Picture . (dict "width" 320 "ratio" "1:1")}}{{end}}`),
		"/sites/demo/_site.yaml":        []byte("type: site\nfields:\n  theme: t\n"),
		"/sites/demo/index.yaml":        []byte("type: page\ntitle: Home\nfields: {image: ref:/media/home.jpg}\n"),
		"/sites/demo/team/index.yaml":   []byte("type: page\ntitle: Team\nfields: {list: /team}\n"),
		"/sites/demo/team/anna.yaml":    []byte("type: page\ntitle: Anna\nfields: {image: ref:/media/anna.jpg}\n"),
		"/sites/demo/news/index.yaml":   []byte("type: page\ntitle: News\nfields: {list: /news}\n"),
		"/sites/demo/news/open.yaml":    []byte("type: page\ntitle: Open\nfields: {image: ref:/media/open.jpg}\n"),
		"/sites/demo/news/members.yaml": []byte("type: page\ntitle: Members\nfields: {image: ref:/media/members.jpg}\n"),
		"/sites/demo/contact.yaml":      []byte("type: form\ntitle: Contact\nfields: {image: ref:/media/contact.jpg}\n"),
		"/sites/demo/media/home.jpg":    encoded(t, 400, 300, false),
		"/sites/demo/media/anna.jpg":    encoded(t, 401, 300, false),
		"/sites/demo/media/open.jpg":    encoded(t, 402, 300, false),
		"/sites/demo/media/members.jpg": encoded(t, 403, 300, false),
		"/sites/demo/media/contact.jpg": encoded(t, 404, 300, false),
	}
	src := versioned{resource.NewMem(files)}
	reg, err := site.NewRegistry(
		[]site.Site{{Name: "demo", Root: "/sites/demo", Timezone: "Europe/Berlin", Default: true}}, false)
	if err != nil {
		t.Fatal(err)
	}
	contentSite := reg.Sites()[0]
	themes, err := theme.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	variants, err := media.NewVariants(media.Config{})
	if err != nil {
		t.Fatal(err)
	}
	renderer := New(themes, nil, variants)
	named := func(into map[string]bool) func(string, string, media.Spec) {
		return func(full, _ string, spec media.Spec) { into[full+" "+spec.Name()] = true }
	}

	// a visitor who has not signed in may not see the page for members
	visible := func(_, resourcePath string) bool { return resourcePath != "/sites/demo/news/members.yaml" }
	byHTML := map[string]bool{}
	html, err := renderer.SiteHTML(ctx, src, contentSite, visible, nil, named(byHTML))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := html.Pages(func(resourcePath string) bool {
		if _, err := html.Page(resourcePath, now, now.Add(time.Hour)); err != nil {
			t.Errorf("%s: %v", resourcePath, err)
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	for resourcePath, want := range map[string]bool{
		"/sites/demo/index.yaml":        true,
		"/sites/demo/team/index.yaml":   true,
		"/sites/demo/team/anna.yaml":    true,
		"/sites/demo/news/open.yaml":    true,
		"/sites/demo/news/index.yaml":   false, // its list leaves out the page for members
		"/sites/demo/news/members.yaml": false, // not for a visitor who has not signed in
		"/sites/demo/contact.yaml":      false, // a form: the live servers render it
	} {
		if got := html.Covered(resourcePath); got != want {
			t.Errorf("%s covered: %v, want %v", resourcePath, got, want)
		}
	}

	everything := map[string]bool{}
	all, err := renderer.Collect(ctx, src, contentSite, now, nil, named(everything))
	if err != nil {
		t.Fatal(err)
	}
	rest := maps.Clone(byHTML)
	left, err := renderer.Collect(ctx, src, contentSite, now, html.Covered, named(rest))
	if err != nil {
		t.Fatal(err)
	}
	if left != 3 || all != 7 {
		t.Errorf("Collect rendered %d pages of %d, want the 3 not covered of 7", left, all)
	}
	if got, want := slices.Sorted(maps.Keys(rest)), slices.Sorted(maps.Keys(everything)); !slices.Equal(got, want) {
		t.Errorf("the variants of the HTML and the rest:\n%v\nwant those of every page:\n%v", got, want)
	}
	teasers := 0 // the list of the news shows the page for members to a reader, as a square
	for variant := range everything {
		if strings.HasPrefix(variant, "/sites/demo/media/members.jpg full-1x1") {
			teasers++
		}
	}
	if teasers == 0 {
		t.Errorf("the variants of the teaser a reader sees are missing: %v", slices.Sorted(maps.Keys(everything)))
	}
}

// A site with something switched off is not covered: the live servers render its pages themselves, with what is left,
// not as the HTML of the release keeps them.
func TestASiteWithSomethingSwitchedOffIsNotCovered(t *testing.T) {
	ctx := context.Background()
	files := map[string][]byte{
		"/themes/t/theme.yaml":                    []byte("title: T\nversion: 1.0.0\n"),
		"/themes/t/package.yaml":                  []byte("catalog: shop\nversion: 1.0.0\n"),
		"/themes/t/templates/default.full.gohtml": []byte(`<h1>{{.Model.Title}}</h1>`),
		"/sites/demo/_site.yaml":                  []byte("type: site\nfields:\n  theme: t\n"),
		"/sites/demo/index.yaml":                  []byte("type: page\ntitle: Home\n"),
	}
	reg, err := site.NewRegistry(
		[]site.Site{{Name: "demo", Root: "/sites/demo", Timezone: "Europe/Berlin", Default: true}}, false)
	if err != nil {
		t.Fatal(err)
	}
	for switched, want := range map[bool]bool{false: true, true: false} {
		themes, err := theme.NewManager()
		if err != nil {
			t.Fatal(err)
		}
		if switched {
			themes.Switch = switchedOff{}
		}
		html, err := New(themes, nil, nil).SiteHTML(ctx, resource.NewMem(files), reg.Sites()[0],
			func(string, string) bool { return true }, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		if _, err := html.Page("/sites/demo/index.yaml", now, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if got := html.Covered("/sites/demo/index.yaml"); got != want {
			t.Errorf("switched off %v: covered %v, want %v", switched, got, want)
		}
	}
}

// switchedOff switches off every package from a catalog.
type switchedOff struct{}

func (switchedOff) Off(theme.Kind, string, string, string) bool { return true }
func (switchedOff) Generation() string                          { return "1" }
