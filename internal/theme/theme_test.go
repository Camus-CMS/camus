package theme_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/publish"
	"github.com/camus-cms/camus/internal/resource"
	"github.com/camus-cms/camus/internal/site"
	"github.com/camus-cms/camus/internal/theme"
)

const okManifest = "title: T\nversion: 1.0.0\nsettings:\n  accent: {type: color, default: '#112233'}\n  mode: {type: select, options: [a, b], default: a}\n  flag: {type: boolean, default: true}\n"

func themeFiles(extra map[string]string) map[string][]byte {
	files := map[string][]byte{
		"/themes/t/theme.yaml":                    []byte(okManifest),
		"/themes/t/templates/default.full.gohtml": []byte(`<h1>{{.Model.Title}}</h1>`),
		"/themes/t/assets/a.css":                  []byte("body{}"),
		"/sites/b/_site.yaml":                     []byte("type: site\nfields:\n  theme: t\n"), // site b uses the theme t
	}
	for p, s := range extra {
		if s == "" {
			delete(files, p)
		} else {
			files[p] = []byte(s)
		}
	}
	return files
}

func TestBuiltinTheme(t *testing.T) {
	builtin, err := theme.BuiltinTheme()
	if err != nil {
		t.Fatal(err)
	}
	if builtin.Layout() == nil || builtin.Template("article", "full") == nil {
		t.Error("builtin needs a layout and article.full")
	}
	if builtin.Template("unknown-type", "full") == nil || builtin.Template("unknown-type", "teaser") == nil {
		t.Error("types without own template fall back to default.<view>")
	}
	if builtin.Template("article", "missing") != nil {
		t.Error("unknown view must not resolve")
	}
	if v := builtin.AssetVersion(context.Background(), nil, "css/screen.css"); len(v) != 16 {
		t.Errorf("builtin assets are versioned without a source driver, got %q", v)
	}
	if ok, _ := builtin.HasAsset(context.Background(), nil, "../theme.yaml"); ok {
		t.Error("asset paths must stay inside assets/")
	}
}

func TestManifestSettings(t *testing.T) {
	manifest, err := theme.ParseManifest([]byte(okManifest))
	if err != nil || len(manifest.Problems()) != 0 {
		t.Fatalf("valid manifest: %v %v", err, manifest.Problems())
	}
	if got := manifest.Resolve(nil); got["accent"] != "#112233" || got["mode"] != "a" || got["flag"] != true {
		t.Errorf("defaults: %v", got)
	}
	if got := manifest.Resolve(map[string]any{"accent": "#fff", "mode": "broken", "unknown": 1}); got["accent"] != "#fff" || got["mode"] != "a" || got["unknown"] != nil {
		t.Errorf("runtime resolve must apply valid overrides and ignore invalid ones: %v", got)
	}
	probs := manifest.CheckSettings(map[string]any{"accent": "red", "mode": "c", "flag": "yes", "x": 1})
	if len(probs) != 4 {
		t.Errorf("want 4 problems, got %v", probs)
	}
	bad, _ := theme.ParseManifest([]byte("settings:\n  s: {type: select}\n  u: {type: ufo}\n  c: {type: color, default: blue}\n"))
	if len(bad.Problems()) != 4 { // version missing, select without options, unknown type, wrong default
		t.Errorf("manifest problems: %v", bad.Problems())
	}
	if _, err := theme.ParseManifest([]byte("titel: Typo\nversion: 1\n")); err == nil {
		t.Error("unknown keys in theme.yaml must be rejected")
	}
}

// A color says what it stands with, for the contrast the editorial UI shows: a color or another color setting.
func TestTheContrastOfAColorSetting(t *testing.T) {
	good, err := theme.ParseManifest([]byte(`version: 1.0.0
settings:
  accent:
    type: color
    contrast:
      - {against: "#ffffff", use: White text on the accent color}
      - {against: paper, darken: 20, use: Links on the page}
  paper: {type: color}
`))
	if err != nil || len(good.Problems()) != 0 || good.Settings["accent"].Contrast[1].Darken != 20 {
		t.Fatalf("a contrast with a color and a setting: %v %v", err, good.Problems())
	}
	bad, err := theme.ParseManifest([]byte(`version: 1.0.0
settings:
  accent:
    type: color
    contrast: [{against: white}, {against: accent}, {against: title}, {against: "#000", darken: 120}]
  title: {type: text, contrast: [{against: "#fff"}]}
`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`setting "accent": contrast 1: against "white" is neither a color like #ffffff nor another color setting`,
		`setting "accent": contrast 2: against "accent" is neither a color like #ffffff nor another color setting`,
		`setting "accent": contrast 3: against "title" is neither a color like #ffffff nor another color setting`,
		`setting "accent": contrast 4: darken 120 is not between 0 and 100 (percent)`,
		`setting "title": only a color has a contrast`,
	}
	if got := bad.Problems(); !reflect.DeepEqual(got, want) {
		t.Errorf("the problems:\n got %q\nwant %q", got, want)
	}
}

func TestLoadErrors(t *testing.T) {
	ctx := context.Background()
	load := func(extra map[string]string) error {
		_, err := theme.Load(ctx, resource.NewMem(themeFiles(extra)), "/themes/t", "t")
		return err
	}
	if err := load(nil); err != nil {
		t.Fatalf("valid theme: %v", err)
	}
	if _, err := theme.Load(ctx, resource.NewMem(nil), "/themes/nope", "nope"); !errors.Is(err, theme.ErrNotFound) {
		t.Errorf("missing theme: %v", err)
	}
	cases := map[string]map[string]string{
		"no theme.yaml":        {"/themes/t/theme.yaml": ""},
		"template syntax":      {"/themes/t/templates/x.full.gohtml": "{{ if }}"},
		"unknown function":     {"/themes/t/templates/y.full.gohtml": "{{ nosuchfunc . }}"},
		"missing default.full": {"/themes/t/templates/default.full.gohtml": ""},
		"duplicate name":       {"/themes/t/templates/partials/default.full.gohtml": "x"},
		"bad manifest":         {"/themes/t/theme.yaml": "title: x\n"},
	}
	for name, extra := range cases {
		if err := load(extra); !errors.Is(err, theme.ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
}

func makeZip(_ *testing.T, files map[string]string, mod func(*zip.Writer)) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range files {
		w, _ := zw.Create(n)
		_, _ = w.Write([]byte(c))
	}
	if mod != nil {
		mod(zw)
	}
	_ = zw.Close()
	return buf.Bytes()
}

func TestReadZip(t *testing.T) {
	lim := theme.DefaultZipLimits
	kind, files, err := theme.ReadZip(makeZip(t, map[string]string{
		"paper-main/theme.yaml":            okManifest,
		"paper-main/templates/a.gohtml":    "x",
		"paper-main/.git/config":           "hidden",
		"__MACOSX/paper-main/._theme.yaml": "junk",
	}, nil), lim, theme.KindTheme)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["theme.yaml"]; !ok || len(files) != 2 || kind != theme.KindTheme {
		t.Errorf("single top dir must be stripped, hidden files skipped: %s %v", kind, files)
	}
	for name, archive := range map[string][]byte{
		"traversal":     makeZip(t, map[string]string{"../evil": "x", "theme.yaml": okManifest}, nil),
		"absolute":      makeZip(t, map[string]string{"/etc/passwd": "x"}, nil),
		"no theme.yaml": makeZip(t, map[string]string{"templates/a.gohtml": "x"}, nil),
		"an extension":  makeZip(t, map[string]string{"extension.yaml": "title: x\nversion: 1.0.0\n"}, nil),
		"two top dirs":  makeZip(t, map[string]string{"a/theme.yaml": okManifest, "b/x": "x"}, nil),
		"package.yaml":  makeZip(t, map[string]string{"theme.yaml": okManifest, "package.yaml": "name: x\n"}, nil),
		"not a zip":     []byte("no zip"),
	} {
		if _, _, err := theme.ReadZip(archive, lim, theme.KindTheme); !errors.Is(err, theme.ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
	big := makeZip(t, map[string]string{"theme.yaml": okManifest, "big.bin": strings.Repeat("x", 5000)}, nil)
	if _, _, err := theme.ReadZip(big, theme.ZipLimits{MaxFiles: 10, MaxTotal: 1 << 20, MaxFile: 1000}, theme.KindTheme); !errors.Is(err, theme.ErrInvalid) {
		t.Errorf("file size limit: %v", err)
	}
	if _, _, err := theme.ReadZip(big, theme.ZipLimits{MaxFiles: 1, MaxTotal: 1 << 20, MaxFile: 1 << 20}, theme.KindTheme); !errors.Is(err, theme.ErrInvalid) {
		t.Errorf("file count limit: %v", err)
	}
	if _, _, err := theme.ReadZip(big, theme.ZipLimits{MaxFiles: 10, MaxTotal: 3000, MaxFile: 1 << 20}, theme.KindTheme); !errors.Is(err, theme.ErrInvalid) {
		t.Errorf("total size limit: %v", err)
	}
}

// A ZIP that claims a file larger than 2^63 bytes is refused as too large, not taken for one of a negative size.
func TestAZipThatClaimsAHugeFileIsRefused(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	manifest, err := zw.Create("theme.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manifest.Write([]byte(okManifest)); err != nil {
		t.Fatal(err)
	}
	huge, err := zw.CreateRaw(&zip.FileHeader{
		Name: "huge.bin", Method: zip.Store, CompressedSize64: 1, UncompressedSize64: 1<<63 + 8,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := huge.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := theme.ReadZip(buf.Bytes(), theme.DefaultZipLimits, theme.KindTheme); !errors.Is(err, theme.ErrInvalid) ||
		!strings.Contains(err.Error(), `"huge.bin" is larger than`) {
		t.Errorf("a file of 2^63 bytes: %v", err)
	}
}

func TestAZipSaysWhichKindOfPackageItIs(t *testing.T) {
	for want, archive := range map[theme.Kind][]byte{
		theme.KindTheme:     makeZip(t, map[string]string{"paper/theme.yaml": okManifest}, nil),
		theme.KindExtension: makeZip(t, map[string]string{"club/extension.yaml": "title: Club\nversion: 1.0.0\n"}, nil),
	} {
		kind, files, err := theme.ReadZip(archive, theme.DefaultZipLimits, "")
		if err != nil || kind != want || files[want.Manifest()] == nil {
			t.Errorf("%s: %s %v %v", want, kind, files, err)
		}
	}
	if _, _, err := theme.ReadZip(makeZip(t, map[string]string{"a.txt": "x"}, nil), theme.DefaultZipLimits, ""); !errors.Is(err, theme.ErrInvalid) || !strings.Contains(err.Error(), "extension.yaml or theme.yaml") {
		t.Errorf("no manifest: %v", err)
	}
}

func TestAPackageIsLoadedAsATrialWithEverythingItBrings(t *testing.T) {
	ctx := context.Background()
	club := map[string][]byte{
		"extension.yaml": []byte("title: Club\nversion: 1.2.0\nlicense: MIT\nhomepage: https://example.org/club\n" +
			"camus: \">=1.4, <2\"\nicon: icon.svg\n"),
		"icon.svg":                []byte("<svg/>"),
		"themes/green/theme.yaml": []byte(okManifest),
		"themes/green/templates/default.full.gohtml": []byte("{{ .Model.Title }}"),
	}
	pkg, err := theme.LoadPackage(ctx, theme.KindExtension, "club", club)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Title != "Club" || pkg.Version != "1.2.0" || pkg.License != "MIT" || pkg.Camus != ">=1.4, <2" ||
		pkg.Icon != "icon.svg" || strings.Join(pkg.Themes, ",") != "green" {
		t.Errorf("the package: %+v", pkg)
	}
	broken := map[string][]byte{}
	for p, b := range club {
		broken[p] = b
	}
	broken["themes/green/templates/default.full.gohtml"] = []byte("{{ if }}")
	if _, err := theme.LoadPackage(ctx, theme.KindExtension, "club", broken); !errors.Is(err, theme.ErrInvalid) || !strings.Contains(err.Error(), "green") {
		t.Errorf("a broken theme of the extension: %v", err)
	}
	if _, err := theme.LoadPackage(ctx, theme.KindTheme, "camus-default", map[string][]byte{"theme.yaml": []byte(okManifest)}); !errors.Is(err, theme.ErrInvalid) {
		t.Errorf("the built-in name: %v", err)
	}
}

func TestThePackageFieldsAreChecked(t *testing.T) {
	ctx := context.Background()
	for manifest, want := range map[string]string{
		"camus: \"~1.4\"\n":             "camus",
		"homepage: example.org\n":       "homepage",
		"homepage: ftp://example.org\n": "homepage",
		"icon: ../icon.svg\n":           "inside the package",
		"icon: /icon.svg\n":             "inside the package",
		"icon: icon.gif\n":              "SVG, PNG or WebP",
		"icon: missing.svg\n":           "not in the package",
		"license: MIT\nhomepage: https://x.example\ncamus: \">=1\"\nicon: icon.svg\n": "",
	} {
		for _, kind := range []theme.Kind{theme.KindExtension, theme.KindTheme} {
			files := map[string][]byte{
				kind.Manifest():                 []byte("title: x\nversion: 1.0.0\n" + manifest),
				"icon.svg":                      []byte("<svg/>"),
				"templates/default.full.gohtml": []byte("x"),
			}
			_, err := theme.LoadPackage(ctx, kind, "x", files)
			switch {
			case want == "" && err != nil:
				t.Errorf("%s %q: %v", kind, manifest, err)
			case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
				t.Errorf("%s %q: want a problem with %q, got %v", kind, manifest, want, err)
			}
		}
	}
}

func registry(t *testing.T) *site.Registry {
	reg, err := site.NewRegistry([]site.Site{
		{Name: "a", Hosts: []string{"a.test"}, Root: "/sites/a", Default: true},
		{Name: "b", Hosts: []string{"b.test"}, Root: "/sites/b"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestCheck(t *testing.T) {
	ctx := context.Background()
	reg := registry(t)
	files := themeFiles(nil)
	probs, err := theme.Check(ctx, resource.NewMem(files), reg)
	if err != nil || len(probs) != 0 {
		t.Fatalf("site a: builtin, site b: theme t → no problems; got %v %v", probs, err)
	}
	files["/sites/a/_site.yaml"] = []byte("type: site\nfields:\n  theme: missing\n")
	files["/sites/b/_site.yaml"] = []byte("type: site\nfields:\n  theme: t\n  settings: {accent: red, unknown: 1}\n")
	probs, _ = theme.Check(ctx, resource.NewMem(files), reg)
	if len(probs) != 3 || probs[0].Site != "a" || !strings.Contains(probs[0].Message, "missing") {
		t.Errorf("problems: %+v", probs)
	}
	files["/sites/a/_site.yaml"] = []byte("type: page\ntitle: wrong type\n")
	if probs, _ = theme.Check(ctx, resource.NewMem(files), reg); !strings.Contains(probs[0].Message, `must be "site"`) {
		t.Errorf("wrong model type: %+v", probs)
	}
}

// Parsed themes are reused through the hash of their directory,
// also across release switches, as long as the theme does not change.
func TestManagerCachesByDirectoryHash(t *testing.T) {
	ctx := context.Background()
	reg := registry(t)
	src := resource.NewMem(themeFiles(map[string]string{"/sites/b/index.yaml": "type: page\ntitle: v1\n"}))
	store, _ := publish.NewFSStore(t.TempDir())
	pub := &publish.Publisher{Store: store, Sites: reg}
	trees := publish.NewTreeCache(0)

	releaseDriver := func() resource.Driver {
		rel, err := pub.Publish(ctx, src, publish.Options{Activate: true})
		if err != nil {
			t.Fatal(err)
		}
		d, err := publish.NewReleaseDriver(ctx, store, rel.ID, trees)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	manager, err := theme.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	blogSite := reg.Sites()[1]
	r1, err := manager.Resolve(ctx, releaseDriver(), blogSite)
	if err != nil || r1.Theme.Name != "t" {
		t.Fatalf("resolve: %v %+v", err, r1)
	}
	_ = src.Put(ctx, "/sites/b/index.yaml", []byte("type: page\ntitle: v2\n")) // only content, theme unchanged
	r2, _ := manager.Resolve(ctx, releaseDriver(), blogSite)
	if r1.Theme != r2.Theme {
		t.Error("an unchanged theme directory must be served from the cache across releases")
	}
	_ = src.Put(ctx, "/themes/t/templates/default.full.gohtml", []byte("<h2>{{.Model.Title}}</h2>"))
	r3, _ := manager.Resolve(ctx, releaseDriver(), blogSite)
	if r3.Theme == r1.Theme {
		t.Error("a changed theme must be reloaded")
	}
	// A release with a missing theme cannot come into existence at all:
	_ = src.Put(ctx, "/sites/b/_site.yaml", []byte("type: site\nfields: {theme: gone}\n"))
	var te *publish.ThemeError
	if _, err := pub.Publish(ctx, src, publish.Options{}); !errors.As(err, &te) {
		t.Errorf("publish must reject a missing theme, got %v", err)
	}

	// strict mode (editorial) reports the error, live falls back if necessary.
	manager.Strict = true
	if _, err := manager.Resolve(ctx, src, blogSite); !errors.Is(err, theme.ErrNotFound) {
		t.Errorf("strict: want ErrNotFound, got %v", err)
	}
	manager.Strict = false
	if r, err := manager.Resolve(ctx, src, blogSite); err != nil || r.Theme.Name != theme.Builtin {
		t.Errorf("non-strict must fall back to the built-in theme: %v %+v", err, r)
	}
}

// The texts of the settings in the further languages of a site: read from _site.yaml, checked (a further language, a
// text setting), and shown instead of the settings on the pages of that language.
func TestTheSettingsInFurtherLanguages(t *testing.T) {
	cfg, err := theme.ParseSiteConfig("/sites/k/_site.yaml", []byte("type: site\nfields:\n  settings: {tagline: Hallo, accent: \"#112233\"}\n"+
		"  translations:\n    en: {tagline: Hello}\n    fr: {accent: \"#000000\"}\n    de: {tagline: Hallo}\n"))
	if err != nil || cfg.Translations["en"]["tagline"] != "Hello" {
		t.Fatalf("%+v %v", cfg, err)
	}
	manifest := &theme.Manifest{Settings: map[string]theme.SettingDef{
		"tagline": {Type: "text", Default: "Default"}, "accent": {Type: "color", Default: "#ffffff"},
	}}
	reg, err := site.NewRegistry([]site.Site{{Name: "k", Root: "/sites/k", Languages: []string{"de", "en", "fr"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	problems := strings.Join(manifest.CheckTranslations(cfg.Translations, reg.Sites()[0]), "\n")
	for _, want := range []string{
		`translations: "de" is no further language of the site`,
		`translations.fr: setting "accent" is no text and the same in every language`,
	} {
		if !strings.Contains(problems, want) {
			t.Errorf("problems lack %q:\n%s", want, problems)
		}
	}
	if strings.Contains(problems, "translations.en") {
		t.Errorf("en is fine: %s", problems)
	}
	in := manifest.ResolveIn(cfg.Settings, cfg.Translations["en"])
	if in["tagline"] != "Hello" || in["accent"] != "#112233" {
		t.Errorf("in English: %v", in)
	}
	if manifest.ResolveIn(cfg.Settings, cfg.Translations["fr"])["accent"] != "#112233" {
		t.Error("a color is the same in every language")
	}
	out, _ := cfg.Marshal(reg.Sites()[0])
	if !strings.Contains(string(out), "translations:") {
		t.Errorf("written back: %s", out)
	}
}

// A text setting the site keeps at the theme's default shows on a page in the translation of that text, in the first
// language of the site as in a further one. The site's own text, and its own text in a language, win over it.
func TestADefaultTextShowsInTheLanguageOfThePage(t *testing.T) {
	ctx := context.Background()
	src := resource.NewMem(themeFiles(map[string]string{
		"/themes/t/theme.yaml": "title: T\nversion: 1.0.0\nsettings:\n" +
			"  tagline: {type: text, default: Written on paper}\n" +
			"  motto: {type: text, default: Read on}\n" +
			"  footer: {type: text, default: Made with care}\n",
		"/sites/b/_site.yaml": "type: site\nfields:\n  theme: t\n  settings: {motto: Our motto}\n" +
			"  translations:\n    en: {footer: Made in Lindenhain}\n",
	}))
	reg, err := site.NewRegistry([]site.Site{{Name: "b", Root: "/sites/b", Languages: []string{"de", "en"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	manager, err := theme.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := manager.Resolve(ctx, src, reg.Sites()[0])
	if err != nil {
		t.Fatal(err)
	}
	german := map[string]string{
		"Written on paper": "Geschrieben auf Papier", "Made with care": "Mit Sorgfalt gemacht", "Our motto": "Unser Motto",
	}
	translate := func(lang, text string) string {
		if lang == "de" && german[text] != "" {
			return german[text]
		}
		return text
	}
	for lang, want := range map[string]map[string]any{
		"de": {"tagline": "Geschrieben auf Papier", "motto": "Our motto", "footer": "Mit Sorgfalt gemacht"},
		"en": {"tagline": "Written on paper", "motto": "Our motto", "footer": "Made in Lindenhain"},
	} {
		settings := resolved.SettingsIn(lang, translate)
		for name, text := range want {
			if settings[name] != text {
				t.Errorf("%s: %s is %v, want %q", lang, name, settings[name], text)
			}
		}
	}
	if resolved.Settings["tagline"] != "Written on paper" {
		t.Errorf("the settings themselves stay as written: %v", resolved.Settings)
	}
}

// The rules of the search of a site lie in its settings, as written, and come back from them; a line that is no rule
// is left out of what the search uses, a list that is no list of lines is an error of the file.
func TestTheSiteSettingsKeepTheSynonyms(t *testing.T) {
	const file = "type: site\nfields:\n  synonyms:\n    de: [\"Auto, PKW\", \"Fest\"]\n    en: [\"car, automobile\"]\n"
	cfg, err := theme.ParseSiteConfig("/sites/k/_site.yaml", []byte(file))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(cfg.Synonyms["de"], "|") != "Auto, PKW|Fest" || len(cfg.Synonyms["en"]) != 1 || cfg.SearchSynonyms() == nil {
		t.Errorf("the rules: %+v", cfg.Synonyms)
	}
	out, err := cfg.Marshal(&site.Site{Name: "k", Root: "/sites/k"})
	if err != nil {
		t.Fatal(err)
	}
	again, err := theme.ParseSiteConfig("/sites/k/_site.yaml", out)
	if err != nil || strings.Join(again.Synonyms["de"], "|") != "Auto, PKW|Fest" {
		t.Errorf("written and read again: %v\n%s", err, out)
	}
	again.SetSynonyms(map[string][]string{"de": nil})
	if out, _ := again.Marshal(&site.Site{Name: "k", Root: "/sites/k"}); strings.Contains(string(out), "synonyms") ||
		again.SearchSynonyms() != nil {
		t.Errorf("without rules the settings name none:\n%s", out)
	}
	for _, wrong := range []string{"synonyms: [Auto]", "synonyms: {de: Auto}", "synonyms: {de: [{a: b}]}"} {
		if _, err := theme.ParseSiteConfig("/sites/k/_site.yaml", []byte("type: site\nfields:\n  "+wrong+"\n")); err == nil {
			t.Errorf("%s: no error", wrong)
		}
	}
}
