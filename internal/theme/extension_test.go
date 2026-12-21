package theme_test

import (
	"context"
	"errors"
	"html/template"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/theme"
)

// club is an extension with a type of its own, its views, an element, and a theme.
func club(extra map[string]string) map[string][]byte {
	files := themeFiles(map[string]string{
		"/extensions/club/extension.yaml":                             "title: Club\nversion: 1.0.0\n",
		"/extensions/club/types.yaml":                                 "types:\n  job:\n    title: Job\n    fields:\n      - {name: location, label: Location, type: text, required: true}\nelements:\n  job-list:\n    title: Jobs\n    fields:\n      - {name: source, type: directory}\n",
		"/extensions/club/templates/job.full.gohtml":                  `<h1 class="job">{{.Model.Title}}</h1>`,
		"/extensions/club/templates/job.teaser.gohtml":                `<p class="job">{{.Model.Title}}</p>`,
		"/extensions/club/templates/element-job-list.gohtml":          `<ul class="jobs"></ul>`,
		"/extensions/club/themes/green/theme.yaml":                    "title: Green\nversion: 1.0.0\n",
		"/extensions/club/themes/green/templates/default.full.gohtml": `<h1 class="green">{{.Model.Title}}</h1>`,
	})
	for p, s := range extra {
		if s == "" {
			delete(files, p)
		} else {
			files[p] = []byte(s)
		}
	}
	return files
}

func TestAnExtensionBringsTypesViewsAndThemes(t *testing.T) {
	ctx := context.Background()
	src := resource.NewMem(club(nil))
	x, err := theme.LoadExtension(ctx, src, "club")
	if err != nil {
		t.Fatal(err)
	}
	if x.Manifest.Title != "Club" || len(x.Source.Types) != 1 || len(x.Source.Elements) != 1 || strings.Join(x.Themes, ",") != "green" || strings.Join(x.Types(), ",") != "job" {
		t.Errorf("extension: %+v %v %v", x.Manifest, x.Themes, x.Types())
	}
	if names, _ := theme.ListExtensions(ctx, src); strings.Join(names, ",") != "club" {
		t.Errorf("installed: %v", names)
	}
	// A theme is found under /themes first, then in the extensions; it knows the extension it comes with.
	green, err := theme.LoadByName(ctx, src, "green")
	if err != nil || green.Dir != "/extensions/club/themes/green" || green.Extension != "club" {
		t.Fatalf("theme of an extension: %+v %v", green, err)
	}
	plain, _ := theme.LoadByName(ctx, src, "t")
	if plain.Extension != "" {
		t.Error("a theme under /themes comes with no extension")
	}
	// The views: the theme's own, otherwise the extension's, otherwise the theme's default; elements fall back to the
	// built-in theme.
	exec := func(tpl interface{ Name() string }) string { return tpl.Name() }
	if got := exec(theme.View(plain, []*theme.Extension{x}, "job", "full")); got != "job.full.gohtml" {
		t.Errorf("the extension shows its type: %s", got)
	}
	if got := exec(theme.View(plain, nil, "job", "full")); got != "default.full.gohtml" {
		t.Errorf("without the extension the default view: %s", got)
	}
	if got := exec(theme.View(plain, []*theme.Extension{x}, "article", "full")); got != "default.full.gohtml" {
		t.Errorf("the extension has no view of the article: %s", got)
	}
	if got := exec(theme.ElementView(plain, []*theme.Extension{x}, "job-list")); got != "element-job-list.gohtml" {
		t.Errorf("an element of the extension: %s", got)
	}
	if theme.ElementView(plain, []*theme.Extension{x}, "text") == nil {
		t.Error("the core elements still come from the built-in theme")
	}
	// An extension that shows a type of the core (an event with speakers): a theme's own view comes first, but in the
	// built-in theme the extension's.
	render := func(tpl *template.Template) string {
		var out strings.Builder
		_ = tpl.Execute(&out, nil)
		return out.String()
	}
	events := resource.NewMem(club(map[string]string{
		"/extensions/club/templates/event.full.gohtml": `<p class="club-event"></p>`,
		"/themes/t/templates/event.full.gohtml":        `<p class="t-event"></p>`,
	}))
	x, err = theme.LoadExtension(ctx, events, "club")
	if err != nil {
		t.Fatal(err)
	}
	plain, _ = theme.LoadByName(ctx, events, "t")
	if got := exec(theme.View(plain, []*theme.Extension{x}, "event", "full")); got != "event.full.gohtml" ||
		!strings.Contains(render(theme.View(plain, []*theme.Extension{x}, "event", "full")), "t-event") {
		t.Errorf("the theme's own view of the event comes first: %s", got)
	}
	builtin, err := theme.BuiltinTheme()
	if err != nil {
		t.Fatal(err)
	}
	if got := render(theme.View(builtin, []*theme.Extension{x}, "event", "full")); !strings.Contains(got, "club-event") {
		t.Errorf("in the built-in theme the extension's view of the event: %s", got)
	}
	if theme.View(builtin, nil, "event", "full") == x.Template("event", "full") {
		t.Error("without the extension the built-in theme's own view")
	}
}

func TestBrokenOrMissingExtensions(t *testing.T) {
	ctx := context.Background()
	if _, err := theme.LoadExtension(ctx, resource.NewMem(club(nil)), "nope"); !errors.Is(err, theme.ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	for name, tc := range map[string]struct {
		extra map[string]string
		want  string
	}{
		"no manifest":      {map[string]string{"/extensions/club/extension.yaml": ""}, "extension.yaml is missing"},
		"no version":       {map[string]string{"/extensions/club/extension.yaml": "title: Club\n"}, "version is required"},
		"unknown key":      {map[string]string{"/extensions/club/extension.yaml": "title: Club\nversion: 1\nflavor: x\n"}, "extension.yaml"},
		"bad types.yaml":   {map[string]string{"/extensions/club/types.yaml": "types:\n  job:\n    fields:\n      - {name: a, type: swatch}\n"}, `unknown type "swatch"`},
		"unknown section":  {map[string]string{"/extensions/club/types.yaml": "settings: {}\n"}, "types.yaml"},
		"template syntax":  {map[string]string{"/extensions/club/templates/job.full.gohtml": "{{ if }}"}, "templates"},
		"bad theme name":   {map[string]string{"/extensions/club/themes/Bad Name/theme.yaml": "x"}, "invalid theme name"},
		"builtin reserved": {map[string]string{"/extensions/club/themes/camus-default/theme.yaml": "x"}, "invalid theme name"},
	} {
		_, err := theme.LoadExtension(ctx, resource.NewMem(club(tc.extra)), "club")
		if !errors.Is(err, theme.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", name, tc.want, err)
		}
	}
}

// _site.yaml lists the extensions of a site; the extension of its theme comes along. A missing one is a problem at
// publish time.
func TestASiteUsesItsExtensionsAndThoseOfItsTheme(t *testing.T) {
	ctx := context.Background()
	reg := registry(t)
	cfg, err := theme.ParseSiteConfig("/sites/b/_site.yaml", []byte("type: site\nfields:\n  theme: green\n  extensions: [club, more]\n"))
	if err != nil || cfg.Theme != "green" || strings.Join(cfg.Extensions, ",") != "club,more" {
		t.Fatalf("parsed: %+v %v", cfg, err)
	}
	if _, err := theme.ParseSiteConfig("/x", []byte("type: site\nfields:\n  extensions: club\n")); err == nil || !strings.Contains(err.Error(), "list of extension names") {
		t.Errorf("extensions must be a list: %v", err)
	}
	out, _ := cfg.Marshal(reg.Sites()[1])
	if !strings.Contains(string(out), "extensions:\n  - club\n  - more\n") {
		t.Errorf("written back: %s", out)
	}
	green, _ := theme.LoadByName(ctx, resource.NewMem(club(nil)), "green")
	if got := strings.Join(theme.ExtensionNames(&theme.SiteConfig{}, green), ","); got != "club" {
		t.Errorf("the theme brings its extension: %s", got)
	}
	if got := strings.Join(theme.ExtensionNames(&theme.SiteConfig{Extensions: []string{"club", "x"}}, green), ","); got != "club,x" {
		t.Errorf("listed once, in the listed order: %s", got)
	}
	files := club(map[string]string{"/sites/b/_site.yaml": "type: site\nfields:\n  theme: green\n  extensions: [more]\n", "/sites/b/jobs/koch.yaml": "type: job\ntitle: Koch\n"})
	setup, err := theme.SetupOf(ctx, resource.NewMem(files), &theme.SiteConfig{Extensions: []string{"more"}}, green)
	if err != nil || len(setup.Extensions) != 1 || len(setup.Problems) != 1 || !strings.Contains(setup.Problems[0], "extension more") {
		t.Fatalf("setup: %+v %v", setup, err)
	}
	if _, ok := setup.Registry.Type("job"); !ok {
		t.Error("the type of the theme's extension applies")
	}
	probs, err := theme.Check(ctx, resource.NewMem(files), reg)
	if err != nil {
		t.Fatal(err)
	}
	joined := ""
	for _, p := range probs {
		joined += p.Message + "\n"
	}
	if !strings.Contains(joined, "extension more") || !strings.Contains(joined, `"Location" is required`) {
		t.Errorf("publishing names the missing extension and checks the extension's types: %s", joined)
	}
}

// Every theme has the view "mail" of the e-mails of a newsletter: its own for the type, else its default.mail, else
// the built-in theme's. Other views have no such fallback.
func TestEveryThemeHasTheViewMail(t *testing.T) {
	ctx := context.Background()
	builtin, err := theme.BuiltinTheme()
	if err != nil {
		t.Fatal(err)
	}
	fromBuiltin := theme.View(builtin, nil, "article", theme.MailView)
	if fromBuiltin == nil || fromBuiltin.Name() != "default.mail.gohtml" {
		t.Fatalf("the built-in theme: %v", fromBuiltin)
	}
	plain, err := theme.LoadByName(ctx, resource.NewMem(themeFiles(nil)), "t")
	if err != nil {
		t.Fatal(err)
	}
	if got := theme.View(plain, nil, "article", theme.MailView); got != fromBuiltin {
		t.Errorf("a theme without the view: %v", got)
	}
	if got := theme.View(plain, nil, "article", "print"); got != nil {
		t.Errorf("another view: %v", got)
	}
	own, err := theme.LoadByName(ctx, resource.NewMem(themeFiles(map[string]string{
		"/themes/t/templates/default.mail.gohtml": `<p class="own">{{.Model.Title}}</p>`,
	})), "t")
	if err != nil {
		t.Fatal(err)
	}
	if got := theme.View(own, nil, "article", theme.MailView); got == nil || got == fromBuiltin ||
		got.Name() != "default.mail.gohtml" {
		t.Errorf("a theme with its own: %v", got)
	}
}
