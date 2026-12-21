package site

import (
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestResolve(t *testing.T) {
	reg, err := NewRegistry([]Site{
		{Name: "a", Hosts: []string{"a.example.org"}, Root: "/sites/a", Default: true},
		{Name: "b", Hosts: []string{"*.b.example.org", "b.example.org"}, Root: "/sites/b"},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ host, xfh, want string }{
		{"a.example.org", "", "a"},
		{"B.example.org:8080", "", "b"},
		{"shop.b.example.org", "", "b"},
		{"unknown.test", "", "a"}, // Default
		{"internal", "b.example.org, proxy", "b"},
	}
	for _, tc := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = tc.host
		if tc.xfh != "" {
			r.Header.Set("X-Forwarded-Host", tc.xfh)
		}
		if got := reg.Resolve(r).Name; got != tc.want {
			t.Errorf("host=%q xfh=%q: got %s, want %s", tc.host, tc.xfh, got, tc.want)
		}
	}
	reg.TrustForwardedHost = false
	r := httptest.NewRequest("GET", "/", nil)
	r.Host = "a.example.org"
	r.Header.Set("X-Forwarded-Host", "b.example.org")
	if got := reg.Resolve(r).Name; got != "a" {
		t.Errorf("untrusted X-Forwarded-Host must be ignored, got %s", got)
	}
}

func TestPathMapping(t *testing.T) {
	site := &Site{Name: "a", Root: "/sites/a"}
	if got := site.Candidates("/"); len(got) != 1 || got[0] != "/sites/a/index.yaml" {
		t.Errorf("root candidates: %v", got)
	}
	if got := site.Candidates("/../../etc/passwd"); got[0] != "/sites/a/etc/passwd.yaml" {
		t.Errorf("traversal must be neutralized: %v", got)
	}
	for res, want := range map[string]string{
		"/sites/a/index.yaml":      "/",
		"/sites/a/news/index.yaml": "/news",
		"/sites/a/news/x.yaml":     "/news/x",
	} {
		if got, ok := site.PublicPath(res); !ok || got != want {
			t.Errorf("PublicPath(%s) = %q,%v; want %q", res, got, ok, want)
		}
	}
	if _, ok := site.PublicPath("/sites/b/x.yaml"); ok {
		t.Error("foreign resource must not map")
	}
}

func TestTimezone(t *testing.T) {
	reg, err := NewRegistry([]Site{{Name: "a", Root: "/sites/a", Default: true, Timezone: "Europe/Berlin"}, {Name: "b", Root: "/sites/b"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := reg.Sites()[0].Location().String(); got != "Europe/Berlin" {
		t.Errorf("configured zone: %s", got)
	}
	if got := reg.Sites()[1].Location().String(); got != "UTC" {
		t.Errorf("the default is UTC: %s", got)
	}
	var none *Site
	if none.Location().String() != "UTC" {
		t.Error("a missing site falls back to UTC instead of panicking")
	}
	for _, bad := range []string{"Berlin", "Europe/Berlinn", "MESZ", "+02:00"} {
		_, err := NewRegistry([]Site{{Name: "x", Root: "/sites/x", Timezone: bad}}, false)
		if err == nil || !strings.Contains(err.Error(), "invalid timezone") || !strings.Contains(err.Error(), "Europe/Berlin") {
			t.Errorf("timezone %q must be rejected with a helpful message: %v", bad, err)
		}
	}
}

func TestBaseURL(t *testing.T) {
	reg, err := NewRegistry([]Site{{Name: "a", Root: "/sites/a", Default: true, BaseURL: " https://example.org/ "}, {Name: "b", Root: "/sites/b", Hosts: []string{"localhost"}, BaseURL: "http://localhost:8080/pfad/"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := reg.Sites()[0].BaseURL; got != "https://example.org" {
		t.Errorf("trimmed, no trailing slash: %q", got)
	}
	if got := reg.Sites()[1].BaseURL; got != "http://localhost:8080/pfad" {
		t.Errorf("a path prefix is kept: %q", got)
	}
	for _, bad := range []string{"example.org", "ftp://example.org", "https://", "https://example.org?x=1", "https://example.org#a", "javascript:alert(1)", "//example.org"} {
		if _, err := NewRegistry([]Site{{Name: "x", Root: "/sites/x", BaseURL: bad}}, false); err == nil || !strings.Contains(err.Error(), "invalid base_url") {
			t.Errorf("base_url %q must be rejected: %v", bad, err)
		}
	}
}

// The host of base_url must lead to its own site: one of its hosts, a subdomain of one of its wildcards, or, for the
// default site, any host no other site has. Otherwise base_url is left out and named as a problem.
func TestTheHostOfBaseURLLeadsToItsSite(t *testing.T) {
	reg := Build([]Site{
		{Name: "a", Root: "/sites/a", Default: true, BaseURL: "https://anything.example"},
		{Name: "b", Root: "/sites/b", Hosts: []string{"*.b.example"}, BaseURL: "https://www.b.example"},
		{Name: "c", Root: "/sites/c", Hosts: []string{"c.example"}, BaseURL: "https://www.c.example"},
		{Name: "d", Root: "/sites/d", Hosts: []string{"d.example"}, BaseURL: "https://c.example"},
	}, false)
	for name, want := range map[string]string{"a": "https://anything.example", "b": "https://www.b.example", "c": "", "d": ""} {
		if got := reg.Site(name).BaseURL; got != want {
			t.Errorf("site %s: base_url %q, want %q", name, got, want)
		}
	}
	problems := fmt.Sprint(reg.Problems())
	if len(reg.Problems()) != 2 || !strings.Contains(problems, "add www.c.example to them") || !strings.Contains(problems, "site d") {
		t.Errorf("the two are named: %v", problems)
	}
}

// The library is a site of the registry without hosts: it owns the paths under /library, but it is none of the sites,
// and no site can take its name.
func TestTheLibrary(t *testing.T) {
	reg := Build([]Site{{Name: "a", Root: "/sites/a", Default: true}, {Name: "library", Root: "/sites/library"}}, false)
	library := reg.Library()
	if !library.IsLibrary() || library.Name != LibraryName || library.Root != LibraryDir {
		t.Fatalf("library: %+v", library)
	}
	if reg.ForResource("/library/media/logo.png") != library || reg.ForResource("/library") != library ||
		reg.ForResource("/libraryx/a.png") != nil || reg.ForResource("/sites/a/x.yaml") != reg.Site("a") {
		t.Error("ForResource")
	}
	if reg.Site(LibraryName) != nil || len(reg.Sites()) != 1 || reg.Site("a").IsLibrary() {
		t.Errorf("the library is none of the sites: %v", reg.Sites())
	}
	if problems := reg.Problems(); len(problems) != 1 || !strings.Contains(problems[0].String(), "reserved for the library") {
		t.Errorf("a site called library: %v", problems)
	}
	if ValidName(LibraryName) || NameProblem("blog") != "" || NameProblem("Blog") == "" {
		t.Error("names")
	}
}

// The pages of the default language lie in the root, those of every further one in a folder named by its code.
func TestLanguages(t *testing.T) {
	reg, err := NewRegistry([]Site{
		{Name: "k", Root: "/sites/k", Languages: []string{"de", "en", "pt-BR"}},
		{Name: "one", Root: "/sites/one"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	k, one := reg.Site("k"), reg.Site("one")
	if !k.Multilingual() || one.Multilingual() || k.Language() != "de" || one.Language() != DefaultLanguage {
		t.Errorf("languages: %v %v %q %q", k.Multilingual(), one.Multilingual(), k.Language(), one.Language())
	}
	for sitePath, want := range map[string]string{
		"/": "de", "/en": "en", "/en/program/x": "en", "/pt-BR/a": "pt-BR", "/english": "de", "/programm/en": "de",
		"/en.json": "de", "/en/index.yaml": "en",
	} {
		if got := k.LanguageOf(sitePath); got != want {
			t.Errorf("language of %s: %q, want %q", sitePath, got, want)
		}
	}
	if one.LanguageOf("/en/a") != DefaultLanguage || one.IsLanguageFolder("en") {
		t.Error("a site with one language has no folders of languages")
	}
	if k.LanguageRoot("en") != "/en" || k.LanguageRoot("de") != "/" || k.IsLanguageFolder("de") {
		t.Error("the default language is the root")
	}
	for _, bad := range [][]string{{"DE"}, {"deutsch"}, {"de", "de"}, {"en_US"}} {
		if _, err := NewRegistry([]Site{{Name: "x", Root: "/sites/x", Languages: bad}}, false); err == nil ||
			!strings.Contains(err.Error(), "language") {
			t.Errorf("languages %v must be rejected: %v", bad, err)
		}
	}
	def, err := ParseDefinition([]byte("languages: [de, en]\n"))
	if err != nil || !slices.Equal(def.Site("k").Languages, []string{"de", "en"}) {
		t.Fatalf("definition: %+v %v", def, err)
	}
	out, _ := DefinitionOf(k).Marshal()
	if !strings.Contains(string(out), "languages: [de, en, pt-BR]") {
		t.Errorf("written: %s", out)
	}
}

// The folders whose pages should be in every language: of the default language, written clean; only with a further
// language.
func TestExpectedTranslations(t *testing.T) {
	reg, err := NewRegistry([]Site{
		{Name: "k", Root: "/sites/k", Languages: []string{"de", "en"}, ExpectTranslations: []string{"/programm/", "/verein"}},
		{Name: "all", Root: "/sites/all", Languages: []string{"de", "en"}, ExpectTranslations: []string{"/"}},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	k, all := reg.Site("k"), reg.Site("all")
	if !slices.Equal(k.ExpectTranslations, []string{"/programm", "/verein"}) {
		t.Errorf("written clean: %v", k.ExpectTranslations)
	}
	for contentPath, want := range map[string]bool{
		"/programm": true, "/programm/musik/konzert": true, "/programmheft": false, "/": false, "/impressum": false,
		"/en/program": false,
	} {
		if got := k.ExpectsTranslations(contentPath); got != want {
			t.Errorf("%s: %v, want %v", contentPath, got, want)
		}
	}
	if !all.ExpectsTranslations("/") || !all.ExpectsTranslations("/impressum") || all.ExpectsTranslations("/en/imprint") {
		t.Error("/ is every page of the default language")
	}
	for _, bad := range []Site{
		{Name: "x", Root: "/sites/x", ExpectTranslations: []string{"/"}},
		{Name: "x", Root: "/sites/x", Languages: []string{"de", "en"}, ExpectTranslations: []string{"programm"}},
		{Name: "x", Root: "/sites/x", Languages: []string{"de", "en"}, ExpectTranslations: []string{"/en/program"}},
		{Name: "x", Root: "/sites/x", Languages: []string{"de", "en"}, ExpectTranslations: []string{"/a", "/a/"}},
	} {
		if _, err := NewRegistry([]Site{bad}, false); err == nil || !strings.Contains(err.Error(), "expect_translations") {
			t.Errorf("%v must be rejected: %v", bad.ExpectTranslations, err)
		}
	}
	out, _ := DefinitionOf(k).Marshal()
	if !strings.Contains(string(out), "expect_translations: [/programm, /verein]") {
		t.Errorf("written: %s", out)
	}
}

func TestRegistration(t *testing.T) {
	club := Site{
		Name: "club", Root: "/sites/club", Hosts: []string{"club.example"}, BaseURL: "https://club.example",
		Registration:       RegistrationApproval,
		RegistrationNotify: []string{"office@club.example"},
	}
	if _, err := NewRegistry([]Site{club, {
		Name: "shop", Root: "/sites/shop", Hosts: []string{"shop.example"},
		BaseURL: "https://shop.example", Registration: RegistrationOpen,
	}}, false); err != nil {
		t.Fatal(err)
	}
	for want, bad := range map[string]Site{
		"invalid registration":                   {Registration: "everybody", BaseURL: "https://x.example"},
		"needs the public address":               {Registration: RegistrationOpen},
		"registration_notify needs registration": {BaseURL: "https://x.example", RegistrationNotify: []string{"a@x.example"}},
		`invalid address "Office <a@x.example>"`: {Registration: RegistrationOpen, BaseURL: "https://x.example", RegistrationNotify: []string{"Office <a@x.example>"}},
	} {
		bad.Name, bad.Root, bad.Hosts = "x", "/sites/x", []string{"x.example"}
		if _, err := NewRegistry([]Site{bad}, false); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v must be rejected with %q: %v", bad, want, err)
		}
	}
	out, _ := DefinitionOf(&club).Marshal()
	def, err := ParseDefinition(out)
	if err != nil || !strings.Contains(string(out), "registration: approval\nregistration_notify: [office@club.example]") ||
		def.Site("club").Registration != RegistrationApproval {
		t.Errorf("written: %s %v", out, err)
	}
}

// A site tells what the check of accessibility finds, or requires it: hints is the default, which a definition need not
// name, and anything else is refused.
func TestTheAccessibilityOfASite(t *testing.T) {
	sites := []Site{
		{Name: "a", Root: "/sites/a", Hosts: []string{"a.example"}, Accessibility: AccessibilityRequired},
		{Name: "b", Root: "/sites/b", Hosts: []string{"b.example"}, Accessibility: AccessibilityHints},
		{Name: "c", Root: "/sites/c", Hosts: []string{"c.example"}},
	}
	reg, err := NewRegistry(sites, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reg.Site("a").RequiresAccessibility() || reg.Site("b").RequiresAccessibility() ||
		reg.Site("b").Accessibility != "" || reg.Site("c").RequiresAccessibility() {
		t.Errorf("the sites: %+v", reg.Sites())
	}
	out, _ := DefinitionOf(reg.Site("a")).Marshal()
	def, err := ParseDefinition(out)
	if err != nil {
		t.Fatal(err)
	}
	if read := def.Site("a"); !strings.Contains(string(out), "accessibility: required\n") ||
		!read.RequiresAccessibility() {
		t.Errorf("written: %s %v", out, err)
	}
	bad := Site{Name: "x", Root: "/sites/x", Hosts: []string{"x.example"}, Accessibility: "always"}
	if _, err := NewRegistry([]Site{bad}, false); err == nil || !strings.Contains(err.Error(), "invalid accessibility") {
		t.Errorf("an unknown value: %v", err)
	}
}

// The comments of a site: its settings are checked when it is read, written back as they were, and say what a page
// shows by its type, its own setting and its date.
func TestTheCommentsOfASite(t *testing.T) {
	blog := Site{
		Name: "blog", Root: "/sites/blog", Hosts: []string{"blog.example"}, BaseURL: "https://blog.example",
		Comments: &Comments{
			Types: []string{"article"}, Moderation: ModerationFirst, CloseAfter: 30,
			Notify: []string{"office@blog.example"}, Rules: "Be kind.",
		},
	}
	if _, err := NewRegistry([]Site{blog}, false); err != nil {
		t.Fatal(err)
	}
	for want, comments := range map[string]Comments{
		"needs the types":              {},
		`invalid type "Article"`:       {Types: []string{"Article"}},
		`invalid comments.who "all"`:   {Types: []string{"article"}, Who: "all"},
		`invalid comments.moderation`:  {Types: []string{"article"}, Moderation: "later"},
		"invalid comments.close_after": {Types: []string{"article"}, CloseAfter: -1},
		`invalid address "Office <a@x.example>"`: {
			Types: []string{"article"}, Notify: []string{"Office <a@x.example>"},
		},
		"longer than 2000 letters":                   {Types: []string{"article"}, Rules: strings.Repeat("a", 2001)},
		`invalid comments.check "always"`:            {Types: []string{"article"}, Check: "always"},
		"needs the AI service to check the comments": {Types: []string{"article"}, Check: CheckDecide},
	} {
		bad := Site{Name: "x", Root: "/sites/x", Hosts: []string{"x.example"}, BaseURL: "https://x.example"}
		bad.Comments = &comments
		if _, err := NewRegistry([]Site{bad}, false); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v must be rejected with %q: %v", comments, want, err)
		}
	}
	noAddress := Site{Name: "x", Root: "/sites/x", Hosts: []string{"x.example"}, Comments: &Comments{
		Types: []string{"article"},
	}}
	if _, err := NewRegistry([]Site{noAddress}, false); err == nil || !strings.Contains(err.Error(), "base_url") {
		t.Errorf("comments without base_url must be rejected: %v", err)
	}
	out, _ := DefinitionOf(&blog).Marshal()
	def, err := ParseDefinition(out)
	if err != nil || !strings.Contains(string(out), "comments:\n  types: [article]\n  moderation: first") ||
		def.Site("blog").Comments.CloseAfter != 30 {
		t.Errorf("written: %s %v", out, err)
	}
	if blog.CommentWriters() != CommentsGuests || (&Site{}).CommentModeration() != ModerationAll ||
		blog.CommentCheck() != CheckHint || blog.ChecksComments() {
		t.Error("guests, moderation of all and the check that hints are the defaults; the AI service checks nothing")
	}
	checked := blog
	checked.AI, checked.Comments = []string{"comments"}, &Comments{Types: []string{"article"}, Check: CheckDecide}
	if _, err := NewRegistry([]Site{checked}, false); err != nil || !checked.ChecksComments() ||
		checked.CommentCheck() != CheckDecide {
		t.Errorf("a site whose comments the AI service checks: %v", err)
	}

	date := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, typ, setting string
		now                time.Time
		shown, open        bool
		closes             time.Time
	}{
		{"open until close_after", "article", "", date.AddDate(0, 0, 3), true, true, date.AddDate(0, 0, 30)},
		{"closed after close_after", "article", "", date.AddDate(0, 0, 30), true, false, time.Time{}},
		{"open past close_after", "article", CommentsOpen, date.AddDate(1, 0, 0), true, true, time.Time{}},
		{"closed by the page", "article", CommentsClosed, date, true, false, time.Time{}},
		{"off by the page", "article", CommentsOff, date, false, false, time.Time{}},
		{"a type without comments", "page", "", date, false, false, time.Time{}},
	} {
		shown, open, closes := blog.CommentsOn(tc.typ, tc.setting, date, tc.now)
		if shown != tc.shown || open != tc.open || !closes.Equal(tc.closes) {
			t.Errorf("%s: shown %v open %v closes %v", tc.name, shown, open, closes)
		}
	}
	if shown, open, closes := blog.CommentsOn("article", "", time.Time{}, date); !shown || !open || !closes.IsZero() {
		t.Error("a page without a date stays open")
	}
}
